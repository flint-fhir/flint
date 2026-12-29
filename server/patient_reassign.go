package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

const (
	connectReassignProcedurePath         = "/flint.mpi.v1.PatientReassignmentService/ReassignPatientRecords"
	connectRefreshAnalyticsProcedurePath = "/flint.mpi.v1.PatientReassignmentService/RefreshAnalyticsViews"
)

var defaultPatientReassignTrustedRoles = map[string]struct{}{
	"system-admin":    {},
	"tenant-workload": {},
}

func (s *Server) hasPatientReassignAuthority(secCtx *auth.SecurityContext, tenant string) bool {
	if secCtx == nil || auth.IsPatientRestricted(secCtx) {
		return false
	}
	cp, _ := s.getCompiledPolicy()
	// Fail-closed: never bypass role/scope checks even when RequireCanonicalAPID is false.
	if len(cp.trustedIngestionRoles) > 0 {
		return hasTrustedIngestionRole(secCtx, tenant, cp.trustedIngestionRoles)
	}
	if hasTrustedIngestionRole(secCtx, tenant, defaultPatientReassignTrustedRoles) {
		return true
	}
	return hasSystemWriteScope(secCtx, "Patient")
}

func (s *Server) authorizePatientReassign(
	ctx context.Context,
	secCtx *auth.SecurityContext,
	hasSecCtx bool,
	rawTenant string,
) (*auth.SecurityContext, string, int, string) {
	if !hasSecCtx || secCtx == nil {
		return nil, "", http.StatusUnauthorized, "authentication required for patient record reassignment"
	}

	cp, _ := s.getCompiledPolicy()
	if cp.policy.RequireTenantClaim && secCtx.GetTenantId() == "" && len(secCtx.GetTenantGrants()) == 0 && !secCtx.GetOperatorCrossTenant() {
		return nil, "", http.StatusForbidden, "token is missing required tenant claim"
	}

	if auth.IsPatientRestricted(secCtx) {
		return nil, "", http.StatusForbidden, "patient-scoped token cannot invoke patient record reassignment"
	}

	rawTenant = strings.TrimSpace(rawTenant)
	if rawTenant == "" {
		return nil, "", http.StatusBadRequest, "tenant_id is required"
	}

	canonicalTenant, err := s.resolveTenantIdentifier(ctx, rawTenant)
	if err != nil {
		return nil, "", http.StatusBadRequest, err.Error()
	}

	authCtx := ctx
	if _, ok := tenantRouteFromContext(authCtx); !ok && canonicalTenant != rawTenant {
		authCtx = context.WithValue(authCtx, tenantRouteContextKey, tenantRouteContext{
			flatMode:        false,
			originalPath:    connectReassignProcedurePath,
			rawTenant:       rawTenant,
			canonicalTenant: canonicalTenant,
		})
	}

	resolvedSecCtx, tenantErr := resolveRequestTenantSecurityContext(authCtx, secCtx, canonicalTenant)
	if tenantErr != nil {
		return nil, "", http.StatusForbidden, tenantErr.Error()
	}

	if !s.hasPatientReassignAuthority(resolvedSecCtx, canonicalTenant) {
		return nil, "", http.StatusForbidden, "caller lacks trusted ingestion role or system Patient write scope"
	}

	return resolvedSecCtx, canonicalTenant, 0, ""
}

func (s *Server) reassignPatientRecords(
	ctx context.Context,
	tenantID string,
	params store.PatientReassignParams,
) (store.PatientReassignResult, int, string, error) {
	params.TenantID = strings.TrimSpace(tenantID)
	params.FromPatientID = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(params.FromPatientID), "Patient/"))
	params.ToPatientID = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(params.ToPatientID), "Patient/"))

	if params.TenantID == "" {
		return store.PatientReassignResult{}, http.StatusBadRequest, "required", errors.New("tenant_id is required")
	}
	if params.FromPatientID == "" || params.ToPatientID == "" {
		return store.PatientReassignResult{}, http.StatusBadRequest, "required", errors.New("fromPatientId and toPatientId are required")
	}
	if params.FromPatientID == params.ToPatientID {
		return store.PatientReassignResult{}, http.StatusBadRequest, "invariant", fmt.Errorf("fromPatientId and toPatientId must differ (%q)", params.FromPatientID)
	}

	if s.store == nil {
		return store.PatientReassignResult{}, http.StatusNotImplemented, "not-supported", errors.New("operational store is not configured")
	}
	reassigner, ok := s.store.(store.PatientReassigner)
	if !ok || store.IsNil(reassigner) {
		return store.PatientReassignResult{}, http.StatusNotImplemented, "not-supported", errors.New("patient reassignment is not supported by active store backend")
	}

	res, err := reassigner.ReassignPatientRecords(ctx, params)
	if err != nil {
		if errors.Is(err, store.ErrNotImplemented) {
			return store.PatientReassignResult{}, http.StatusNotImplemented, "not-supported", err
		}
		return store.PatientReassignResult{}, http.StatusInternalServerError, "exception", err
	}
	return res, http.StatusOK, "", nil
}

func (s *Server) refreshAnalyticsViews(
	ctx context.Context,
	tenantID string,
	views []string,
	force bool,
) (*store.RefreshAnalyticsViewsResult, int, string, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return nil, http.StatusBadRequest, "required", errors.New("tenant_id is required")
	}
	if _, err := store.ResolveAnalyticsMTMVs(views); err != nil {
		return nil, http.StatusBadRequest, "invalid", err
	}
	if s.store == nil {
		return nil, http.StatusNotImplemented, "not-supported", errors.New("operational store is not configured")
	}

	res, err := s.store.RefreshAnalyticsMTMVs(ctx, tenantID, views, force)
	if err != nil {
		if errors.Is(err, store.ErrInvalidAnalyticsView) || errors.Is(err, store.ErrInvalidTenantSlug) || errors.Is(err, store.ErrNoTenant) {
			return nil, http.StatusBadRequest, "invalid", err
		}
		if errors.Is(err, store.ErrNotImplemented) {
			return nil, http.StatusNotImplemented, "not-supported", err
		}
		return nil, http.StatusInternalServerError, "exception", err
	}
	if res == nil {
		res = &store.RefreshAnalyticsViewsResult{}
	}
	return res, http.StatusOK, "", nil
}

func (s *Server) decodeConnectRequest(
	w http.ResponseWriter,
	r *http.Request,
	pbReq proto.Message,
	subtypeCode string,
	defaultURI string,
	unauthMsg string,
) (*auth.SecurityContext, bool, bool) {
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if !hasSecCtx || secCtx == nil {
		s.recordS2SOperationAudit(r.Context(), r, "", nil, subtypeCode, defaultURI, "System", "", http.StatusUnauthorized, "authentication required")
		writeConnectError(w, http.StatusUnauthorized, "unauthenticated", unauthMsg)
		return nil, false, false
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if semi := strings.IndexByte(ct, ';'); semi != -1 {
		ct = strings.TrimSpace(ct[:semi])
	}
	isProtoReq := ct == "application/proto" || ct == "application/x-protobuf"
	isJSONReq := ct == "" || ct == "application/json"
	if !isProtoReq && !isJSONReq {
		s.recordS2SOperationAudit(r.Context(), r, secCtx.GetTenantId(), secCtx, subtypeCode, defaultURI, "System", "", http.StatusUnsupportedMediaType, "unsupported content-type")
		writeConnectError(w, http.StatusUnsupportedMediaType, "invalid_argument", fmt.Sprintf("unsupported Content-Type %q; expected application/proto or application/json", ct))
		return nil, false, false
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
	if err != nil || len(body) == 0 {
		s.recordS2SOperationAudit(r.Context(), r, secCtx.GetTenantId(), secCtx, subtypeCode, defaultURI, "System", "", http.StatusBadRequest, "empty request body")
		writeConnectError(w, http.StatusBadRequest, "invalid_argument", "request body must not be empty")
		return nil, false, false
	}

	if isProtoReq {
		if err := proto.Unmarshal(body, pbReq); err != nil {
			s.recordS2SOperationAudit(r.Context(), r, secCtx.GetTenantId(), secCtx, subtypeCode, defaultURI, "System", "", http.StatusBadRequest, "invalid protobuf payload")
			writeConnectError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("invalid protobuf request: %v", err))
			return nil, false, false
		}
	} else {
		if err := protojson.Unmarshal(body, pbReq); err != nil {
			s.recordS2SOperationAudit(r.Context(), r, secCtx.GetTenantId(), secCtx, subtypeCode, defaultURI, "System", "", http.StatusBadRequest, "invalid json payload")
			writeConnectError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("invalid JSON request: %v", err))
			return nil, false, false
		}
	}

	return secCtx, isProtoReq, true
}

func writeConnectResponse(w http.ResponseWriter, r *http.Request, isProtoReq bool, pbResp proto.Message) {
	accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	wantJSON := !isProtoReq || (strings.Contains(accept, "application/json") && !strings.Contains(accept, "application/proto"))
	if wantJSON {
		outBytes, mErr := (protojson.MarshalOptions{EmitUnpopulated: true}).Marshal(pbResp)
		if mErr != nil {
			writeConnectError(w, http.StatusInternalServerError, "internal", "failed to marshal JSON response")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(outBytes)
		return
	}

	outBytes, mErr := proto.Marshal(pbResp)
	if mErr != nil {
		writeConnectError(w, http.StatusInternalServerError, "internal", "failed to marshal protobuf response")
		return
	}
	w.Header().Set("Content-Type", "application/proto")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(outBytes)
}

// handleReassignPatientRecordsConnect serves the internal S2S ConnectRPC unary RPC:
// POST /flint.mpi.v1.PatientReassignmentService/ReassignPatientRecords
func (s *Server) handleReassignPatientRecordsConnect(w http.ResponseWriter, r *http.Request) {
	pbReq := &mpiv1.ReassignPatientRecordsRequest{}
	secCtx, isProtoReq, ok := s.decodeConnectRequest(
		w,
		r,
		pbReq,
		"reassign-patient",
		connectReassignProcedurePath,
		"authentication required for patient record reassignment",
	)
	if !ok {
		return
	}

	resolvedSecCtx, tenantID, authStatus, authMsg := s.authorizePatientReassign(r.Context(), secCtx, true, pbReq.GetTenantId())
	if authStatus != 0 {
		auditTenant := strings.TrimSpace(pbReq.GetTenantId())
		if auditTenant == "" {
			auditTenant = secCtx.GetTenantId()
		}
		s.recordPatientReassignAudit(r.Context(), r, auditTenant, secCtx, pbReq.GetToPatientId(), authStatus, authMsg)
		writeConnectError(w, authStatus, connectCodeForHTTPStatus(authStatus), authMsg)
		return
	}

	res, statusCode, _, err := s.reassignPatientRecords(r.Context(), tenantID, store.PatientReassignParams{
		TenantID:              tenantID,
		FromPatientID:         pbReq.GetFromPatientId(),
		ToPatientID:           pbReq.GetToPatientId(),
		OriginSourceRecordIDs: pbReq.GetOriginSourceRecordIds(),
		PublicationGeneration: pbReq.GetPublicationGeneration(),
	})
	if err != nil {
		s.recordPatientReassignAudit(r.Context(), r, tenantID, resolvedSecCtx, pbReq.GetToPatientId(), statusCode, err.Error())
		writeConnectError(w, statusCode, connectCodeForHTTPStatus(statusCode), err.Error())
		return
	}

	if res.MovedRows > 0 {
		// Best-effort refresh so Doris MTMVs reflect the reassigned patient compartment.
		_, _, _, _ = s.refreshAnalyticsViews(r.Context(), tenantID, nil, false)
	}

	s.recordPatientReassignAudit(
		r.Context(),
		r,
		tenantID,
		resolvedSecCtx,
		pbReq.GetToPatientId(),
		http.StatusOK,
		fmt.Sprintf("reassigned %d resource(s), %d row(s) from %s to %s", res.MovedResources, res.MovedRows, pbReq.GetFromPatientId(), pbReq.GetToPatientId()),
	)

	pbResp := &mpiv1.ReassignPatientRecordsResponse{
		MovedResources: res.MovedResources,
		MovedRows:      res.MovedRows,
	}
	writeConnectResponse(w, r, isProtoReq, pbResp)
}

// handleRefreshAnalyticsViewsConnect serves the internal S2S ConnectRPC unary RPC:
// POST /flint.mpi.v1.PatientReassignmentService/RefreshAnalyticsViews
func (s *Server) handleRefreshAnalyticsViewsConnect(w http.ResponseWriter, r *http.Request) {
	pbReq := &mpiv1.RefreshAnalyticsViewsRequest{}
	secCtx, isProtoReq, ok := s.decodeConnectRequest(
		w,
		r,
		pbReq,
		"refresh-analytics-views",
		connectRefreshAnalyticsProcedurePath,
		"authentication required for analytics view refresh",
	)
	if !ok {
		return
	}

	resolvedSecCtx, tenantID, authStatus, authMsg := s.authorizePatientReassign(r.Context(), secCtx, true, pbReq.GetTenantId())
	if authStatus != 0 {
		auditTenant := strings.TrimSpace(pbReq.GetTenantId())
		if auditTenant == "" {
			auditTenant = secCtx.GetTenantId()
		}
		s.recordS2SOperationAudit(r.Context(), r, auditTenant, secCtx, "refresh-analytics-views", connectRefreshAnalyticsProcedurePath, "System", "", authStatus, authMsg)
		writeConnectError(w, authStatus, connectCodeForHTTPStatus(authStatus), authMsg)
		return
	}

	res, statusCode, _, err := s.refreshAnalyticsViews(r.Context(), tenantID, pbReq.GetViews(), pbReq.GetForce())
	if err != nil {
		s.recordS2SOperationAudit(r.Context(), r, tenantID, resolvedSecCtx, "refresh-analytics-views", connectRefreshAnalyticsProcedurePath, "System", "", statusCode, err.Error())
		writeConnectError(w, statusCode, connectCodeForHTTPStatus(statusCode), err.Error())
		return
	}

	s.recordS2SOperationAudit(
		r.Context(),
		r,
		tenantID,
		resolvedSecCtx,
		"refresh-analytics-views",
		connectRefreshAnalyticsProcedurePath,
		"System",
		"",
		http.StatusOK,
		fmt.Sprintf("refreshed %d analytics view(s) (skipped_debounced=%t)", len(res.RefreshedViews), res.SkippedDebounced),
	)

	pbResp := &mpiv1.RefreshAnalyticsViewsResponse{
		RefreshedViews:   res.RefreshedViews,
		SkippedDebounced: res.SkippedDebounced,
	}
	writeConnectResponse(w, r, isProtoReq, pbResp)
}

// handlePatientReassignOperation serves the FHIR R4 operation endpoint:
// POST /fhir/r4/{tenant}/Patient/$reassign-patient
func (s *Server) handlePatientReassignOperation(w http.ResponseWriter, r *http.Request) {
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	rawTenant := r.PathValue("tenant")
	_, tenantID, authStatus, authMsg := s.authorizePatientReassign(r.Context(), secCtx, hasSecCtx, rawTenant)
	if authStatus != 0 {
		writeOperationOutcome(w, authStatus, outcomeIssueForStatus(authStatus), authMsg)
		return
	}

	if r.Body == nil || r.ContentLength == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Patient/$reassign-patient requires a FHIR Parameters body")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
	if err != nil || len(strings.TrimSpace(string(body))) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Patient/$reassign-patient requires a non-empty FHIR Parameters body")
		return
	}

	payload, err := s.decodeOperationBodyMap(r, body, "Parameters")
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "structure", "invalid FHIR Parameters body for Patient/$reassign-patient")
		return
	}
	if rt, _ := payload["resourceType"].(string); rt != "" && rt != "Parameters" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Patient/$reassign-patient body must be a FHIR Parameters resource")
		return
	}

	var (
		fromPatientID string
		toPatientID   string
		originIDs     []string
		pubGen        int64
	)
	if rawParams, ok := payload["parameter"].([]any); ok {
		for _, item := range rawParams {
			pm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := pm["name"].(string)
			switch name {
			case "fromPatientId":
				if v := extractParamString(pm); v != "" {
					fromPatientID = v
				}
			case "toPatientId":
				if v := extractParamString(pm); v != "" {
					toPatientID = v
				}
			case "originSourceRecordId":
				if v := extractParamString(pm); v != "" {
					originIDs = append(originIDs, v)
				}
			case "publicationGeneration":
				if v, ok := extractParamInt64(pm); ok {
					pubGen = v
				}
			}
		}
	}

	setAuditPatientID(r.Context(), strings.TrimPrefix(strings.TrimSpace(toPatientID), "Patient/"))

	res, statusCode, issueCode, err := s.reassignPatientRecords(r.Context(), tenantID, store.PatientReassignParams{
		TenantID:              tenantID,
		FromPatientID:         fromPatientID,
		ToPatientID:           toPatientID,
		OriginSourceRecordIDs: originIDs,
		PublicationGeneration: pubGen,
	})
	if err != nil {
		writeOperationOutcome(w, statusCode, issueCode, err.Error())
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "movedResources",
				"valueInteger": res.MovedResources,
			},
			{
				"name":         "movedRows",
				"valueInteger": res.MovedRows,
			},
			{
				"name":        "fromPatientId",
				"valueString": strings.TrimSpace(fromPatientID),
			},
			{
				"name":        "toPatientId",
				"valueString": strings.TrimSpace(toPatientID),
			},
		},
	})
}

// handleRefreshAnalyticsViewsOperation serves the FHIR R4 system operation endpoint:
// POST /fhir/r4/{tenant}/$refresh-analytics-views
func (s *Server) handleRefreshAnalyticsViewsOperation(w http.ResponseWriter, r *http.Request) {
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	rawTenant := r.PathValue("tenant")
	_, tenantID, authStatus, authMsg := s.authorizePatientReassign(r.Context(), secCtx, hasSecCtx, rawTenant)
	if authStatus != 0 {
		writeOperationOutcome(w, authStatus, outcomeIssueForStatus(authStatus), authMsg)
		return
	}

	var (
		views []string
		force bool
	)
	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $refresh-analytics-views request body")
			return
		}
		if len(strings.TrimSpace(string(body))) > 0 {
			payload, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", "invalid FHIR Parameters body for $refresh-analytics-views")
				return
			}
			if rt, _ := payload["resourceType"].(string); rt != "" && rt != "Parameters" {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "$refresh-analytics-views body must be a FHIR Parameters resource")
				return
			}
			if rawParams, ok := payload["parameter"].([]any); ok {
				for _, item := range rawParams {
					pm, ok := item.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "view":
						views = append(views, extractParamString(pm))
					case "force":
						v, ok := extractParamBool(pm)
						if !ok {
							writeOperationOutcome(w, http.StatusBadRequest, "invalid", "parameter 'force' must be a boolean")
							return
						}
						force = v
					}
				}
			}
		}
	}

	res, statusCode, issueCode, err := s.refreshAnalyticsViews(r.Context(), tenantID, views, force)
	if err != nil {
		writeOperationOutcome(w, statusCode, issueCode, err.Error())
		return
	}

	paramsOut := make([]map[string]any, 0, len(res.RefreshedViews)+1)
	for _, view := range res.RefreshedViews {
		paramsOut = append(paramsOut, map[string]any{
			"name":        "refreshedView",
			"valueString": view,
		})
	}
	paramsOut = append(paramsOut, map[string]any{
		"name":         "skippedDebounced",
		"valueBoolean": res.SkippedDebounced,
	})
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    paramsOut,
	})
}

func extractParamBool(pm map[string]any) (bool, bool) {
	if raw, exists := pm["valueBoolean"]; exists && raw != nil {
		if b, ok := raw.(bool); ok {
			return b, true
		}
	}
	if raw, exists := pm["valueString"]; exists && raw != nil {
		if s, ok := raw.(string); ok {
			if parsed, err := strconv.ParseBool(strings.TrimSpace(s)); err == nil {
				return parsed, true
			}
		}
	}
	return false, false
}

func extractParamInt64(pm map[string]any) (int64, bool) {
	for _, key := range []string{"valueInteger64", "valueInteger", "valueDecimal", "valueString"} {
		raw, exists := pm[key]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case float64:
			return int64(v), true
		case int64:
			return v, true
		case int:
			return int64(v), true
		case string:
			if parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}

func (s *Server) recordPatientReassignAudit(
	ctx context.Context,
	r *http.Request,
	tenantID string,
	secCtx *auth.SecurityContext,
	patientID string,
	statusCode int,
	desc string,
) {
	s.recordS2SOperationAudit(
		ctx,
		r,
		tenantID,
		secCtx,
		"reassign-patient",
		connectReassignProcedurePath,
		"Patient",
		patientID,
		statusCode,
		desc,
	)
}

func (s *Server) recordS2SOperationAudit(
	ctx context.Context,
	r *http.Request,
	tenantID string,
	secCtx *auth.SecurityContext,
	subtypeCode string,
	defaultURI string,
	entityType string,
	patientID string,
	statusCode int,
	desc string,
) {
	if s.auditRecorder == nil {
		return
	}
	tenant := strings.TrimSpace(tenantID)
	if tenant == "" {
		tenant = "default"
	}
	subject := "anonymous"
	var issuer, actorSubject, actorIssuer string
	var crossTenant bool
	if secCtx != nil {
		if sub := strings.TrimSpace(secCtx.GetSubject()); sub != "" {
			subject = sub
		}
		issuer = secCtx.GetIssuer()
		actorSubject = secCtx.GetActorSubject()
		actorIssuer = secCtx.GetActorIssuer()
		crossTenant = secCtx.GetOperatorCrossTenant()
	}
	outcomeCode, defaultDesc := audit.ClassifyHTTPOutcome(statusCode)
	if desc == "" {
		desc = defaultDesc
	}
	reqID := ""
	method := http.MethodPost
	reqURI := defaultURI
	clientIP := ""
	if r != nil {
		reqID = strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if reqID == "" {
			reqID = strings.TrimSpace(r.Header.Get("X-Correlation-Id"))
		}
		method = r.Method
		reqURI = r.URL.RequestURI()
		clientIP = extractClientIP(r)
	}
	cleanPat := strings.TrimPrefix(strings.TrimSpace(patientID), "Patient/")
	_ = s.auditRecorder.Record(context.WithoutCancel(ctx), store.AuditRecord{
		TenantID:            tenant,
		AuditID:             uuid.NewString(),
		Recorded:            time.Now().UTC(),
		Action:              audit.ActionExecute,
		SubtypeCode:         subtypeCode,
		Outcome:             outcomeCode,
		OutcomeDesc:         desc,
		HTTPMethod:          method,
		HTTPStatus:          statusCode,
		RequestURI:          reqURI,
		AgentSubject:        subject,
		AgentIssuer:         issuer,
		ActorSubject:        actorSubject,
		ActorIssuer:         actorIssuer,
		OperatorCrossTenant: crossTenant,
		AgentPatient:        cleanPat,
		ClientIP:            clientIP,
		EntityType:          entityType,
		EntityID:            cleanPat,
		RequestID:           reqID,
	})
}

func connectCodeForHTTPStatus(statusCode int) string {
	switch statusCode {
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusBadRequest, http.StatusUnsupportedMediaType:
		return "invalid_argument"
	case http.StatusNotImplemented:
		return "unimplemented"
	default:
		return "internal"
	}
}

func outcomeIssueForStatus(statusCode int) string {
	switch statusCode {
	case http.StatusUnauthorized:
		return "login"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusBadRequest:
		return "invalid"
	case http.StatusNotImplemented:
		return "not-supported"
	default:
		return "exception"
	}
}

func writeConnectError(w http.ResponseWriter, statusCode int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"code":    code,
		"message": message,
	})
}
