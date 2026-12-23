package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// handleSystemExport handles GET/POST /fhir/r4/{tenant}/$export (System-level FHIR Bulk Data Access).
func (s *Server) handleSystemExport(w http.ResponseWriter, r *http.Request) {
	s.executeBulkExport(w, r, false, "", "")
}

// handlePatientGroupExport handles GET/POST /fhir/r4/{tenant}/Patient/$export (Patient-level FHIR Bulk Data Access).
func (s *Server) handlePatientGroupExport(w http.ResponseWriter, r *http.Request) {
	s.executeBulkExport(w, r, true, "", "")
}

// handleSinglePatientExport handles GET/POST /fhir/r4/{tenant}/{resourceType}/{id}/$export
// Supports Patient/{id}/$export (Single-Patient Compartment Bulk Export) and
// Group/{id}/$export (ONC (g)(10) Group Cohort Bulk Export).
func (s *Server) handleSinglePatientExport(w http.ResponseWriter, r *http.Request) {
	resType := r.PathValue("resourceType")
	if resType == "Group" {
		groupID := strings.TrimSpace(r.PathValue("id"))
		s.executeBulkExport(w, r, true, "", groupID)
		return
	}
	if resType != "" && resType != "Patient" {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("$export is not supported on %s instances", resType))
		return
	}
	patientID := strings.TrimSpace(r.PathValue("id"))
	s.executeBulkExport(w, r, true, patientID, "")
}

type exportTypeFilter struct {
	resType string
	params  store.SearchParams
}

type parsedExportRequest struct {
	outputFormat string
	typeRaw      string
	sinceRaw     string
	untilRaw     string
	elements     []string
	typeFilters  []string
	patientRefs  []string
	asyncParam   string
	formatParam  string
}

func parseExportRequest(r *http.Request) (parsedExportRequest, error) {
	q := mergedSearchQuery(r)
	req := parsedExportRequest{
		outputFormat: q.Get("_outputFormat"),
		typeRaw:      strings.Join(q["_type"], ","),
		sinceRaw:     q.Get("_since"),
		untilRaw:     q.Get("_until"),
		asyncParam:   q.Get("_async"),
		formatParam:  q.Get("_format"),
	}
	for _, el := range q["_elements"] {
		for part := range strings.SplitSeq(el, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				req.elements = append(req.elements, trimmed)
			}
		}
	}
	for _, tf := range q["_typeFilter"] {
		for part := range strings.SplitSeq(tf, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				req.typeFilters = append(req.typeFilters, trimmed)
			}
		}
	}
	for _, pat := range q["patient"] {
		for part := range strings.SplitSeq(pat, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				req.patientRefs = append(req.patientRefs, trimmed)
			}
		}
	}

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if !strings.Contains(ct, "application/x-www-form-urlencoded") {
			body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
			if err != nil {
				return req, fmt.Errorf("failed to read $export request body")
			}
			if strings.TrimSpace(string(body)) != "" {
				var raw map[string]any
				if err := json.Unmarshal(body, &raw); err != nil {
					return req, fmt.Errorf("invalid JSON in $export request: %w", err)
				}
				if rt, _ := raw["resourceType"].(string); rt != "Parameters" {
					return req, fmt.Errorf("$export POST body must be a Parameters resource (got %q)", rt)
				}
				var bodyTypes []string
				if paramsArr, ok := raw["parameter"].([]any); ok {
					for _, p := range paramsArr {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						val := ""
						for _, k := range []string{"valueString", "valueCode", "valueUri", "valueCanonical", "valueInstant", "valueDateTime", "valueDate"} {
							if sVal, ok := pm[k].(string); ok && strings.TrimSpace(sVal) != "" {
								val = strings.TrimSpace(sVal)
								break
							}
						}
						if val == "" {
							if refMap, ok := pm["valueReference"].(map[string]any); ok {
								if refStr, ok := refMap["reference"].(string); ok && strings.TrimSpace(refStr) != "" {
									val = strings.TrimSpace(refStr)
								}
							}
						}
						if val == "" {
							if bVal, ok := pm["valueBoolean"].(bool); ok {
								if bVal {
									val = "true"
								} else {
									val = "false"
								}
							}
						}
						if val == "" {
							continue
						}
						switch name {
						case "_outputFormat":
							if req.outputFormat == "" {
								req.outputFormat = val
							}
						case "_type":
							bodyTypes = append(bodyTypes, val)
						case "_since":
							if req.sinceRaw == "" {
								req.sinceRaw = val
							}
						case "_until":
							if req.untilRaw == "" {
								req.untilRaw = val
							}
						case "_elements":
							for part := range strings.SplitSeq(val, ",") {
								if trimmed := strings.TrimSpace(part); trimmed != "" {
									req.elements = append(req.elements, trimmed)
								}
							}
						case "_typeFilter":
							for part := range strings.SplitSeq(val, ",") {
								if trimmed := strings.TrimSpace(part); trimmed != "" {
									req.typeFilters = append(req.typeFilters, trimmed)
								}
							}
						case "patient":
							for part := range strings.SplitSeq(val, ",") {
								if trimmed := strings.TrimSpace(part); trimmed != "" {
									req.patientRefs = append(req.patientRefs, trimmed)
								}
							}
						case "_async":
							if req.asyncParam == "" {
								req.asyncParam = val
							}
						case "_format":
							if req.formatParam == "" {
								req.formatParam = val
							}
						}
					}
				}
				if len(bodyTypes) > 0 && req.typeRaw == "" {
					req.typeRaw = strings.Join(bodyTypes, ",")
				}
			}
		}
	}
	return req, nil
}

func (s *Server) executeBulkExport(w http.ResponseWriter, r *http.Request, isPatientExport bool, patientID string, groupID string) {
	tenant := r.PathValue("tenant")
	reqParams, err := parseExportRequest(r)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	if !isValidNDJSONFormat(reqParams.outputFormat) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("unsupported _outputFormat %q: only application/fhir+ndjson is supported", reqParams.outputFormat))
		return
	}

	var requestedTypes []string
	if typeRaw := strings.TrimSpace(reqParams.typeRaw); typeRaw != "" {
		seen := make(map[string]bool)
		for part := range strings.SplitSeq(typeRaw, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if _, ok := s.protoRegistry[trimmed]; !ok {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("unsupported resource type %q in _type parameter", trimmed))
				return
			}
			if !seen[trimmed] {
				seen[trimmed] = true
				requestedTypes = append(requestedTypes, trimmed)
			}
		}
	}

	var since *time.Time
	if sinceRaw := strings.TrimSpace(reqParams.sinceRaw); sinceRaw != "" {
		dOp, err := store.ParseDateOp(sinceRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _since parameter %q: %v", sinceRaw, err))
			return
		}
		t := dOp.Value
		since = &t
	}

	var until *time.Time
	if untilRaw := strings.TrimSpace(reqParams.untilRaw); untilRaw != "" {
		dOp, err := store.ParseDateOp(untilRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _until parameter %q: %v", untilRaw, err))
			return
		}
		t := dOp.Value
		if dOp.High.After(dOp.Value) {
			t = dOp.High.Add(-time.Microsecond)
		}
		until = &t
	}
	if since != nil && until != nil && until.Before(*since) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("_until (%s) must not be earlier than _since (%s)", reqParams.untilRaw, reqParams.sinceRaw))
		return
	}

	for _, el := range reqParams.elements {
		if idx := strings.IndexByte(el, '.'); idx != -1 {
			rt := strings.TrimSpace(el[:idx])
			field := strings.TrimSpace(el[idx+1:])
			if rt == "" || field == "" || strings.Contains(field, ".") {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("invalid _elements token %q", el))
				return
			}
			if _, ok := s.protoRegistry[rt]; !ok {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("unsupported resource type %q in _elements token %q", rt, el))
				return
			}
		}
	}

	var parsedTypeFilters []exportTypeFilter
	for _, tf := range reqParams.typeFilters {
		parts := strings.SplitN(tf, "?", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _typeFilter %q: must be formatted as ResourceType?param=value", tf))
			return
		}
		rt := strings.TrimSpace(parts[0])
		if _, ok := s.protoRegistry[rt]; !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("unsupported resource type %q in _typeFilter %q", rt, tf))
			return
		}
		qVals, err := url.ParseQuery(strings.TrimSpace(parts[1]))
		if err != nil || len(qVals) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid query in _typeFilter %q", tf))
			return
		}
		if err := store.ValidateSearchQuery(qVals); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _typeFilter %q: %v", tf, err))
			return
		}
		sp := store.BuildSearchParamsFromQuery(tenant, rt, qVals)
		sp.Count = 10000
		parsedTypeFilters = append(parsedTypeFilters, exportTypeFilter{
			resType: rt,
			params:  sp,
		})
	}

	if len(reqParams.patientRefs) > 0 && (!isPatientExport || patientID != "") {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			"the patient parameter is only supported on Patient/$export and Group/{id}/$export")
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx {
		if auth.IsPatientRestricted(secCtx) {
			allowedPat := cleanID(secCtx.GetPatientId())
			if allowedPat == "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"patient-scoped token is missing required patient_id claim")
				return
			}
			if !isPatientExport || patientID == "" || groupID != "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"patient-scoped token cannot invoke system-level or multi-patient $export; use /Patient/{id}/$export")
				return
			}
			if cleanID(patientID) != allowedPat {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot export patient %s", secCtx.GetPatientId(), patientID))
				return
			}
			patientID = allowedPat
		}

		if len(requestedTypes) > 0 {
			for _, rt := range requestedTypes {
				if !auth.Allows(secCtx, rt, auth.ActionRead) && !auth.Allows(secCtx, rt, auth.ActionSearch) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for $export _type %s", rt))
					return
				}
			}
		} else {
			authorized := s.authorizedExportResourceTypes(secCtx)
			if len(authorized) == 0 {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"insufficient scope for $export")
				return
			}
			requestedTypes = authorized
		}
	}

	if patientID != "" {
		setAuditPatientID(r.Context(), patientID)
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	// Verify target Patient exists upfront for single-patient compartment export
	if patientID != "" {
		_, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patientID)
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("Patient/%s not found", patientID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted",
				fmt.Sprintf("Patient/%s has been deleted", patientID))
			return
		}
		if err != nil {
			s.logger.Error("bulk export patient lookup failed", "error", err, "tenant", tenant, "patient", patientID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute bulk export")
			return
		}
	}

	var cohortPatientIDs []string
	var emptyCohort bool

	if groupID != "" {
		groupPatIDs, isBuiltinAll, err := s.resolveExportGroupCohort(r.Context(), tenant, groupID, 0, make(map[string]bool))
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("Group/%s not found", groupID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted",
				fmt.Sprintf("Group/%s has been deleted", groupID))
			return
		}
		if err != nil {
			s.logger.Error("bulk export group lookup failed", "error", err, "tenant", tenant, "group", groupID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute bulk export")
			return
		}
		if !isBuiltinAll {
			cohortPatientIDs = groupPatIDs
			if len(cohortPatientIDs) == 0 {
				emptyCohort = true
			}
		}
	}

	if len(reqParams.patientRefs) > 0 {
		var requestedPatIDs []string
		seenReq := make(map[string]bool)
		for _, ref := range reqParams.patientRefs {
			cid := cleanExportPatientRef(ref)
			if cid != "" && !seenReq[cid] {
				seenReq[cid] = true
				requestedPatIDs = append(requestedPatIDs, cid)
			}
		}
		if emptyCohort {
			// Group already has 0 active patients
		} else if len(cohortPatientIDs) > 0 {
			groupSet := make(map[string]bool, len(cohortPatientIDs))
			for _, pid := range cohortPatientIDs {
				groupSet[pid] = true
			}
			var intersected []string
			for _, pid := range requestedPatIDs {
				if groupSet[pid] {
					intersected = append(intersected, pid)
				}
			}
			cohortPatientIDs = intersected
			if len(cohortPatientIDs) == 0 {
				emptyCohort = true
			}
		} else {
			cohortPatientIDs = requestedPatIDs
			if len(cohortPatientIDs) == 0 {
				emptyCohort = true
			}
		}
	}

	typeFilterAllowed, err := s.resolveExportTypeFilterAllowedIDs(r.Context(), parsedTypeFilters)
	if err != nil {
		s.logger.Error("bulk export _typeFilter evaluation failed", "error", err, "tenant", tenant)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to evaluate _typeFilter criteria")
		return
	}

	exportParams := store.ExportParams{
		TenantID:           tenant,
		PatientID:          patientID,
		PatientIDs:         cohortPatientIDs,
		EmptyCohort:        emptyCohort,
		PatientCompartment: isPatientExport && patientID == "" && len(cohortPatientIDs) == 0 && !emptyCohort,
		ResourceTypes:      requestedTypes,
		Since:              since,
		Until:              until,
	}

	prefer := strings.ToLower(r.Header.Get("Prefer"))
	isAsync := strings.Contains(prefer, "respond-async") || strings.EqualFold(reqParams.asyncParam, "true")
	accept := strings.ToLower(r.Header.Get("Accept"))
	wantsManifest := (strings.Contains(accept, "application/json") || strings.Contains(accept, "application/fhir+json")) &&
		!strings.Contains(accept, "ndjson") || strings.EqualFold(reqParams.formatParam, "manifest")

	okProtoOut, protoOutCT := isProtoExportFormat(reqParams.outputFormat)
	okProtoReq, protoReqCT := wantsProtoResponse(r)
	if !isAsync && (okProtoOut || okProtoReq) {
		outCT := protoOutCT
		if outCT == "" {
			outCT = protoReqCT
		}
		if bundleDesc := fhirutil.BundleDescriptor(); bundleDesc != nil {
			bundleMsg := dynamicpb.NewMessage(bundleDesc)
			setProtoEnumWrapper(bundleMsg, "type", "COLLECTION")
			entryFD := bundleDesc.Fields().ByName("entry")
			var entryList protoreflect.List
			if entryFD != nil && entryFD.IsList() {
				entryList = bundleMsg.Mutable(entryFD).List()
			}
			patientRestricted := hasSecCtx && auth.IsPatientRestricted(secCtx)
			allowedPat := ""
			if patientRestricted {
				allowedPat = cleanID(secCtx.GetPatientId())
			}
			total := 0
			_ = s.streamExportResources(r.Context(), exportParams, func(res store.SearchResult) error {
				if !matchesExportTypeFilter(typeFilterAllowed, res.ResType, res.ResID) {
					return nil
				}
				if hasSecCtx {
					if patientRestricted && patientID != "" && strings.EqualFold(res.ResType, "Patient") && cleanID(res.ResID) != allowedPat {
						return nil
					}
					if !s.resourceAllowedByGranularScope(secCtx, tenant, res.ResType, res.ResID, res.ResourceProto) {
						return nil
					}
				}
				if entryList != nil && len(res.ResourceProto) > 0 {
					entryMsg := entryList.NewElement().Message()
					setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", res.ResType, res.ResID))
					if s.setBundleEntryProtoResource(entryMsg, res.ResType, res.ResID, res.ResourceProto, res.ResVersion, res.LastUpdated) {
						entryList.Append(protoreflect.ValueOfMessage(entryMsg))
						total++
					}
				}
				return nil
			})
			setProtoUint32Wrapper(bundleMsg, "total", uint32(total))
			if protoWire, mErr := proto.Marshal(bundleMsg); mErr == nil {
				w.Header().Set("Content-Type", outCT)
				w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
				w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
				w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(protoWire)
				return
			}
		}
	}

	// Fast path for direct NDJSON streaming (neither async nor manifest requested):
	// stream each resource line directly to the response writer in paginated DB batches
	// without buffering the entire export in memory or writing a job row to Postgres.
	if !isAsync && !wantsManifest {
		w.Header().Set("Content-Type", "application/fhir+ndjson; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		patientRestricted := hasSecCtx && auth.IsPatientRestricted(secCtx)
		allowedPat := ""
		if patientRestricted {
			allowedPat = cleanID(secCtx.GetPatientId())
		}
		_ = s.streamExportResources(r.Context(), exportParams, func(res store.SearchResult) error {
			if !matchesExportTypeFilter(typeFilterAllowed, res.ResType, res.ResID) {
				return nil
			}
			if hasSecCtx {
				if patientRestricted && patientID != "" && strings.EqualFold(res.ResType, "Patient") && cleanID(res.ResID) != allowedPat {
					return nil
				}
				if !s.resourceAllowedByGranularScope(secCtx, tenant, res.ResType, res.ResID, res.ResourceProto) {
					return nil
				}
			}
			line, ok := s.formatExportNDJSONLine(res, reqParams.elements)
			if ok {
				_, _ = w.Write(line)
			}
			return nil
		})
		return
	}

	jobID := uuid.NewString()
	jobPatientID := ""
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		jobPatientID = cleanID(secCtx.GetPatientId())
	} else if patientID != "" {
		jobPatientID = cleanID(patientID)
	}

	base := requestBaseURL(r)
	pollLocation := fmt.Sprintf("%s/fhir/r4/%s/$export-poll/%s", base, tenant, jobID)
	w.Header().Set("Content-Location", pollLocation)

	if isAsync {
		asyncCtx, cancel := s.deriveBackgroundContext(r.Context())
		job := &exportJob{
			ID:         jobID,
			TenantID:   tenant,
			PatientID:  jobPatientID,
			CreatedAt:  time.Now().UTC(),
			RequestURL: base + r.URL.RequestURI(),
			Status:     "in-progress",
			done:       make(chan struct{}),
			cancel:     cancel,
		}
		s.storeExportJob(job)

		if !s.startBackgroundWorker(func() {
			defer cancel()
			s.populateExportJob(asyncCtx, job, exportParams, typeFilterAllowed, reqParams.elements, hasSecCtx, secCtx, patientID)
		}) {
			cancel()
			close(job.done)
		}

		w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": fmt.Sprintf("Bulk export job %s accepted; poll %s", jobID, pollLocation),
				},
			},
		})
		return
	}

	// Synchronous manifest mode
	job := &exportJob{
		ID:         jobID,
		TenantID:   tenant,
		PatientID:  jobPatientID,
		CreatedAt:  time.Now().UTC(),
		RequestURL: base + r.URL.RequestURI(),
		Status:     "in-progress",
		done:       make(chan struct{}),
	}
	s.populateExportJob(r.Context(), job, exportParams, typeFilterAllowed, reqParams.elements, hasSecCtx, secCtx, patientID)
	if job.Err != "" {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute bulk export")
		return
	}
	s.writeExportManifest(w, r, job)
}
