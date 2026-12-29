package server

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/store"
	"github.com/google/uuid"
)

type auditActorKeyType struct{}

var auditActorKey = auditActorKeyType{}

// auditActorHolder captures authenticated actor metadata inside authMiddleware
// even if authMiddleware subsequently aborts the request with 403 Forbidden.
type auditActorHolder struct {
	actorSubject          string
	agentIssuer           string
	delegatedActorSubject string
	delegatedActorIssuer  string
	operatorCrossTenant   bool
	patientID             string
	purposeOfUse          string
	outcomeDesc           string
	subtypeCode           string
}

type auditResponseWriter struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (w *auditResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.statusCode = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *auditResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.statusCode = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(b)
}

func (w *auditResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *auditResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *auditResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		conn, bufrw, err := hj.Hijack()
		if err == nil && !w.wroteHeader {
			w.statusCode = http.StatusSwitchingProtocols
			w.wroteHeader = true
		}
		return conn, bufrw, err
	}
	rc := http.NewResponseController(w.ResponseWriter)
	conn, bufrw, err := rc.Hijack()
	if err == nil && !w.wroteHeader {
		w.statusCode = http.StatusSwitchingProtocols
		w.wroteHeader = true
	}
	return conn, bufrw, err
}

// auditMiddleware records an immutable HL7 FHIR R4 / US Core AuditEvent for every
// clinical interaction and security rejection (401/403), and enforces TEFCA PurposeOfUse headers.
func (s *Server) auditMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPurpose := strings.TrimSpace(r.Header.Get("X-Purpose-Of-Use"))
		if rawPurpose == "" {
			rawPurpose = strings.TrimSpace(r.Header.Get("X-TEFCA-Exchange-Purpose"))
		}
		var normalizedPurpose string
		if rawPurpose != "" {
			code, _, ok := audit.ValidatePurposeOfUse(rawPurpose)
			if !ok {
				writeOperationOutcome(w, http.StatusBadRequest, "code-invalid",
					fmt.Sprintf("invalid TEFCA / HL7 PurposeOfUse header %q; expected one of TREAT, PAYMT, OPERATIONS, IAS, PUBHLTH, HRESCH, ETREAT, COC, COVERAGE, GOV", rawPurpose))
				return
			}
			normalizedPurpose = code
			w.Header().Set("X-TEFCA-Exchange-Purpose", normalizedPurpose)
		}

		if s.auditRecorder == nil {
			next.ServeHTTP(w, r)
			return
		}

		path := strings.Trim(r.URL.Path, "/")
		parts := strings.Split(path, "/")

		// Audit FHIR tenant endpoints and /cds-services/* invocations, skipping public discovery endpoints.
		isCDSInvoke := len(parts) >= 2 && parts[0] == "cds-services" && r.Method == http.MethodPost
		isFHIR := len(parts) >= 3 && parts[0] == "fhir" && parts[1] == "r4"
		if (!isFHIR && !isCDSInvoke) || isPublicEndpoint(r.Method, parts) {
			next.ServeHTTP(w, r)
			return
		}

		holder := &auditActorHolder{purposeOfUse: normalizedPurpose}
		ctx := context.WithValue(r.Context(), auditActorKey, holder)
		arw := &auditResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		next.ServeHTTP(arw, r.WithContext(ctx))

		tenantID := "default"
		if isFHIR && len(parts) >= 3 && !strings.HasPrefix(parts[2], "$") && parts[2] != "cds-services" {
			tenantID = parts[2]
		}
		actionCode, subtypeCode, entityType, entityID, entityVersion := audit.ClassifyHTTPInteraction(
			r.Method,
			parts,
			arw.statusCode,
		)

		// Skip recording successful GET/HEAD/POST reads/searches/$verify-integrity on AuditEvent itself to prevent
		// self-referential audit log inflation while still auditing 401/403 attempts.
		if entityType == "AuditEvent" && arw.statusCode < 400 &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead || subtypeCode == "verify-integrity") {
			return
		}

		// On successful POST Create (201/200) or Conditional PUT/DELETE, extract resource ID from Location header:
		// Location: /fhir/r4/{tenant}/{resourceType}/{id} or flat /fhir/r4/{resourceType}/{id}
		if entityID == "" && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete) && arw.statusCode < 400 {
			if loc := arw.Header().Get("Location"); loc != "" {
				locParts := strings.Split(strings.Trim(loc, "/"), "/")
				if len(locParts) >= 5 && locParts[0] == "fhir" && locParts[1] == "r4" {
					entityID = locParts[4]
				} else if len(locParts) == 4 && locParts[0] == "fhir" && locParts[1] == "r4" {
					entityID = locParts[3]
				}
			}
		}

		if entityVersion == "" {
			if etag := arw.Header().Get("ETag"); etag != "" {
				if v, err := store.ParseETagVersion(etag); err == nil && v > 0 {
					entityVersion = strconv.Itoa(v)
				}
			}
		}

		actorSubject := holder.actorSubject
		if actorSubject == "" {
			actorSubject = "anonymous"
		}

		requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if requestID == "" {
			requestID = strings.TrimSpace(r.Header.Get("X-Correlation-Id"))
		}

		patientID := holder.patientID
		if patientID == "" && strings.EqualFold(entityType, "Patient") && entityID != "" {
			patientID = cleanID(entityID)
		}
		if patientID == "" {
			q := r.URL.Query()
			if p := q.Get("patient"); p != "" {
				patientID = cleanID(p)
			} else if sub := q.Get("subject"); sub != "" {
				patientID = cleanID(sub)
			}
		}
		auditCtx := r.Context()
		if arw.statusCode == http.StatusSwitchingProtocols {
			auditCtx = context.WithoutCancel(auditCtx)
		}
		if patientID == "" && store.IsPatientCompartmentResourceType(entityType) && entityID != "" {
			patientID = s.resolveClinicalResourcePatientID(auditCtx, tenantID, entityType, entityID)
		}

		outcomeCode, outcomeDesc := audit.ClassifyHTTPOutcome(arw.statusCode)
		if holder.outcomeDesc != "" {
			outcomeDesc = holder.outcomeDesc
		}
		if holder.subtypeCode != "" {
			subtypeCode = holder.subtypeCode
		}

		rec := store.AuditRecord{
			TenantID:            tenantID,
			AuditID:             uuid.NewString(),
			Recorded:            time.Now().UTC(),
			Action:              actionCode,
			SubtypeCode:         subtypeCode,
			Outcome:             outcomeCode,
			OutcomeDesc:         outcomeDesc,
			HTTPMethod:          r.Method,
			HTTPStatus:          arw.statusCode,
			RequestURI:          r.URL.RequestURI(),
			AgentSubject:        actorSubject,
			AgentIssuer:         holder.agentIssuer,
			ActorSubject:        holder.delegatedActorSubject,
			ActorIssuer:         holder.delegatedActorIssuer,
			OperatorCrossTenant: holder.operatorCrossTenant,
			AgentPatient:        patientID,
			ClientIP:            extractClientIP(r),
			EntityType:          entityType,
			EntityID:            entityID,
			EntityVersion:       entityVersion,
			PurposeOfUse:        holder.purposeOfUse,
			RequestID:           requestID,
		}

		if err := s.auditRecorder.Record(auditCtx, rec); err != nil {
			s.logger.Warn("failed to record audit event", "error", err, "path", r.URL.Path)
		}
	})
}

func setAuditPatientID(ctx context.Context, patientID string) {
	if patientID == "" {
		return
	}
	if holder, ok := ctx.Value(auditActorKey).(*auditActorHolder); ok && holder != nil && holder.patientID == "" {
		holder.patientID = cleanID(patientID)
	}
}

func extractPatientIDFromIndexes(resType, resID string, idx *store.SearchIndexes) string {
	if strings.EqualFold(resType, "Patient") {
		return cleanID(resID)
	}
	if idx == nil {
		return ""
	}
	for _, ref := range idx.References {
		if (ref.SpName == "subject" || ref.SpName == "patient") && strings.EqualFold(ref.TargetType, "Patient") && ref.TargetID != "" {
			return cleanID(ref.TargetID)
		}
	}
	return ""
}

func (s *Server) resolveClinicalResourcePatientID(ctx context.Context, tenant, resType, resID string) string {
	if s.store == nil || !store.IsPatientCompartmentResourceType(resType) {
		return ""
	}
	extractor, hasExtractor := s.extractors[resType]
	if !hasExtractor {
		return ""
	}
	rec, err := s.store.ReadResourceWithMeta(ctx, tenant, resType, resID)
	if err == nil && rec != nil && len(rec.ResourceProto) > 0 {
		if idx, err := extractor(tenant, resID, rec.ResourceProto); err == nil {
			if pid := extractPatientIDFromIndexes(resType, resID, idx); pid != "" {
				return pid
			}
		}
	}
	history, _, err := s.store.ListResourceHistory(ctx, tenant, resType, resID, 5, 0)
	if err == nil {
		for _, h := range history {
			if len(h.ResourceProto) > 0 {
				if idx, err := extractor(tenant, resID, h.ResourceProto); err == nil {
					if pid := extractPatientIDFromIndexes(resType, resID, idx); pid != "" {
						return pid
					}
				}
			}
		}
	}
	return ""
}

func extractClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
