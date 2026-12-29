package server

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

type viewRunOptions struct {
	viewDef            sqlOnFHIRViewDefinition
	format             string
	dialect            string
	limit              int
	patientID          string
	groupID            string
	since              *time.Time
	includeHdrs        bool
	hasInlineResources bool
	inlineResources    []map[string]any
}

func unmarshalFHIRMapPreservingNumbers(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	normalizeJSONNumbersInMap(root)
	return root, nil
}

func normalizeJSONNumbersInMap(m map[string]any) {
	if m == nil {
		return
	}
	type decMeta struct {
		key  string
		text string
	}
	var metas []decMeta
	for k, v := range m {
		switch tv := v.(type) {
		case json.Number:
			s := tv.String()
			fv, err := tv.Float64()
			if err != nil {
				continue
			}
			m[k] = fv
			if strings.ContainsAny(s, ".eE") && !strings.HasPrefix(k, "_") {
				metas = append(metas, decMeta{key: k, text: s})
			}
		case map[string]any:
			normalizeJSONNumbersInMap(tv)
		case []any:
			normalizeJSONNumbersInSlice(tv)
		}
	}
	for _, dm := range metas {
		metaKey := "_" + dm.key
		pm, ok := m[metaKey].(map[string]any)
		if !ok || pm == nil {
			pm = make(map[string]any, 1)
			m[metaKey] = pm
		}
		pm["_decimalText"] = dm.text
	}
}

func normalizeJSONNumbersInSlice(s []any) {
	for i, v := range s {
		switch tv := v.(type) {
		case json.Number:
			if fv, err := tv.Float64(); err == nil {
				s[i] = fv
			}
		case map[string]any:
			normalizeJSONNumbersInMap(tv)
		case []any:
			normalizeJSONNumbersInSlice(tv)
		}
	}
}

func (s *Server) parseViewRunRequest(r *http.Request, defaultFormat string) (viewRunOptions, int, error) {
	tenant := r.PathValue("tenant")
	instanceID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()

	opts := viewRunOptions{
		format:      strings.TrimSpace(q.Get("_format")),
		dialect:     strings.ToLower(strings.TrimSpace(q.Get("dialect"))),
		patientID:   strings.TrimSpace(q.Get("patient")),
		groupID:     strings.TrimSpace(q.Get("group")),
		includeHdrs: true,
	}
	if hdrParam := strings.TrimSpace(q.Get("header")); strings.EqualFold(hdrParam, "false") || hdrParam == "0" {
		opts.includeHdrs = false
	}
	if limStr := strings.TrimSpace(q.Get("_limit")); limStr != "" {
		if n, err := strconv.Atoi(limStr); err == nil && n > 0 {
			opts.limit = n
		}
	}
	if sinceStr := strings.TrimSpace(q.Get("_since")); sinceStr != "" {
		if t, err := time.Parse(time.RFC3339, sinceStr); err == nil {
			opts.since = &t
		}
	}
	viewRef := strings.TrimSpace(q.Get("view"))
	if viewRef == "" {
		viewRef = strings.TrimSpace(q.Get("viewReference"))
	}

	var parsedVD *sqlOnFHIRViewDefinition
	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			return opts, http.StatusBadRequest, fmt.Errorf("failed to read request body")
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			if isProtoContentType(r) {
				if pm, pErr := s.protoToFHIRMap("Parameters", trimmed); pErr == nil && pm != nil {
					if jb, jErr := json.Marshal(pm); jErr == nil {
						trimmed = jb
					}
				}
			}
			var probe struct {
				ResourceType string `json:"resourceType"`
			}
			if err := json.Unmarshal(trimmed, &probe); err != nil {
				return opts, http.StatusBadRequest, fmt.Errorf("invalid JSON payload: %w", err)
			}
			switch probe.ResourceType {
			case "ViewDefinition", "":
				var vd sqlOnFHIRViewDefinition
				if err := json.Unmarshal(trimmed, &vd); err != nil {
					return opts, http.StatusBadRequest, fmt.Errorf("invalid ViewDefinition JSON: %w", err)
				}
				if probe.ResourceType == "ViewDefinition" || vd.Resource != "" || len(vd.Select) > 0 || len(vd.Where) > 0 || len(vd.Constant) > 0 || (instanceID == "" && viewRef == "") {
					parsedVD = &vd
				}
			case "Parameters":
				var params struct {
					Parameter []struct {
						Name           string `json:"name"`
						ValueString    string `json:"valueString"`
						ValueCode      string `json:"valueCode"`
						ValueInteger   *int   `json:"valueInteger"`
						ValueBoolean   *bool  `json:"valueBoolean"`
						ValueInstant   string `json:"valueInstant"`
						ValueDateTime  string `json:"valueDateTime"`
						ValueReference *struct {
							Reference string `json:"reference"`
						} `json:"valueReference"`
						Resource json.RawMessage `json:"resource"`
					} `json:"parameter"`
				}
				if err := json.Unmarshal(trimmed, &params); err != nil {
					return opts, http.StatusBadRequest, fmt.Errorf("invalid Parameters JSON: %w", err)
				}
				for _, p := range params.Parameter {
					switch p.Name {
					case "viewResource", "view", "viewDefinitionJson", "viewJson":
						if len(p.Resource) > 0 {
							var vd sqlOnFHIRViewDefinition
							if err := json.Unmarshal(p.Resource, &vd); err != nil {
								return opts, http.StatusBadRequest, fmt.Errorf("invalid viewResource parameter: %w", err)
							}
							parsedVD = &vd
						} else if p.ValueString != "" {
							trimmedVal := strings.TrimSpace(p.ValueString)
							if strings.HasPrefix(trimmedVal, "{") {
								var vd sqlOnFHIRViewDefinition
								if err := json.Unmarshal([]byte(trimmedVal), &vd); err != nil {
									return opts, http.StatusBadRequest, fmt.Errorf("invalid inline ViewDefinition JSON in %s: %w", p.Name, err)
								}
								if vd.Resource == "" {
									return opts, http.StatusBadRequest, fmt.Errorf("invalid inline ViewDefinition JSON in %s: missing resource", p.Name)
								}
								parsedVD = &vd
							} else {
								viewRef = trimmedVal
							}
						}
					case "viewReference":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							viewRef = p.ValueReference.Reference
						} else if p.ValueString != "" {
							viewRef = p.ValueString
						}
					case "_format", "format":
						if p.ValueCode != "" {
							opts.format = p.ValueCode
						} else if p.ValueString != "" {
							opts.format = p.ValueString
						}
					case "dialect":
						if p.ValueCode != "" {
							opts.dialect = strings.ToLower(strings.TrimSpace(p.ValueCode))
						} else if p.ValueString != "" {
							opts.dialect = strings.ToLower(strings.TrimSpace(p.ValueString))
						}
					case "_limit", "limit":
						if p.ValueInteger != nil && *p.ValueInteger > 0 {
							opts.limit = *p.ValueInteger
						}
					case "patient":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							opts.patientID = p.ValueReference.Reference
						} else if p.ValueString != "" {
							opts.patientID = p.ValueString
						}
					case "group":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							opts.groupID = p.ValueReference.Reference
						} else if p.ValueString != "" {
							opts.groupID = p.ValueString
						}
					case "_since", "since":
						rawSince := p.ValueInstant
						if rawSince == "" {
							rawSince = p.ValueDateTime
						}
						if rawSince == "" {
							rawSince = p.ValueString
						}
						if t, err := time.Parse(time.RFC3339, strings.TrimSpace(rawSince)); err == nil {
							opts.since = &t
						}
					case "header":
						if p.ValueBoolean != nil {
							opts.includeHdrs = *p.ValueBoolean
						}
					case "resource":
						if len(p.Resource) > 0 {
							opts.hasInlineResources = true
							rm, uErr := unmarshalFHIRMapPreservingNumbers(p.Resource)
							if uErr != nil {
								return opts, http.StatusBadRequest, fmt.Errorf("invalid inline resource parameter: %w", uErr)
							}
							opts.inlineResources = append(opts.inlineResources, rm)
						}
					}
				}
			default:
				return opts, http.StatusBadRequest, fmt.Errorf("expected ViewDefinition or Parameters resource, got %q", probe.ResourceType)
			}
		}
	}

	if parsedVD != nil {
		opts.viewDef = *parsedVD
	} else {
		lookupID := instanceID
		if lookupID == "" {
			lookupID = viewRef
		}
		if lookupID == "" {
			return opts, http.StatusBadRequest, fmt.Errorf("ViewDefinition is required (provide instance ID, 'view' query parameter, or inline ViewDefinition / Parameters body)")
		}
		vd, ok := s.resolveViewDefinitionByID(r.Context(), tenant, lookupID)
		if !ok {
			return opts, http.StatusNotFound, fmt.Errorf("ViewDefinition/%s not found", lookupID)
		}
		opts.viewDef = vd
	}

	if err := validateViewDefinition(opts.viewDef); err != nil {
		return opts, http.StatusUnprocessableEntity, err
	}

	if opts.format == "" {
		accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
		switch {
		case strings.Contains(accept, "x-protobuf") || strings.Contains(accept, "fhir+protobuf") || strings.Contains(accept, "application/protobuf"):
			opts.format = "application/x-protobuf"
		case strings.Contains(accept, "text/tab-separated-values") || strings.Contains(accept, "text/tsv"):
			opts.format = "text/tab-separated-values"
		case strings.Contains(accept, "text/csv"):
			opts.format = "text/csv"
		case strings.Contains(accept, "ndjson"):
			opts.format = "application/ndjson"
		case strings.Contains(accept, "json"):
			opts.format = "application/json"
		default:
			opts.format = defaultFormat
		}
	}
	return opts, http.StatusOK, nil
}

// handleViewDefinitionRun handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$run
// and /fhir/r4/{tenant}/ViewDefinition/{id}/$run per the HL7 SQL-on-FHIR v2 specification.
func (s *Server) handleViewDefinitionRun(w http.ResponseWriter, r *http.Request) {
	s.executeViewDefinition(w, r, "application/json")
}

// handleViewDefinitionExport handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$export
// and /fhir/r4/{tenant}/ViewDefinition/{id}/$export per the HL7 SQL-on-FHIR v2 specification.
func (s *Server) handleViewDefinitionExport(w http.ResponseWriter, r *http.Request) {
	s.executeViewDefinition(w, r, "application/ndjson")
}

func (s *Server) executeViewDefinition(w http.ResponseWriter, r *http.Request, defaultFormat string) {
	tenant := r.PathValue("tenant")
	opts, status, err := s.parseViewRunRequest(r, defaultFormat)
	if err != nil {
		if status == http.StatusNotFound {
			writeValidateErrorOutcome(w, r, status, "not-found", err.Error())
		} else {
			writeValidateErrorOutcome(w, r, status, "invalid", err.Error())
		}
		return
	}

	targetType := strings.TrimSpace(opts.viewDef.Resource)
	_, inProtoRegistry := s.protoRegistry[targetType]
	if !opts.hasInlineResources && !inProtoRegistry {
		writeValidateErrorOutcome(w, r, http.StatusUnprocessableEntity, "not-supported", fmt.Sprintf("unsupported ViewDefinition target resource type %q", targetType))
		return
	}

	// Enforce security policy, SMART scopes, and patient compartment restrictions on SQL-on-FHIR execution.
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && secCtx != nil {
		if s.isResourceTypeDenied(targetType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("resource type %s is disabled by server security policy", targetType))
			return
		}
		if !auth.Allows(secCtx, targetType, auth.ActionRead) && !auth.Allows(secCtx, targetType, auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope to execute ViewDefinition on %s", targetType))
			return
		}
		if auth.IsPatientRestricted(secCtx) {
			allowedPat := cleanID(secCtx.GetPatientId())
			if allowedPat == "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token missing patient_id")
				return
			}
			if !strings.EqualFold(targetType, "Patient") && !store.IsPatientCompartmentResourceType(targetType) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token cannot execute ViewDefinition on non-compartment resource %s", targetType))
				return
			}
			if opts.patientID != "" && cleanID(opts.patientID) != allowedPat {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot query Patient/%s", secCtx.GetPatientId(), opts.patientID))
				return
			}
			opts.patientID = allowedPat
			opts.groupID = ""
		}
	}

	constMap := buildViewConstantReplacements(opts.viewDef.Constant)
	columns := collectViewDefinitionColumns(opts.viewDef.Select)

	if s.metrics != nil {
		s.metrics.sqlOnFHIRRunsTotal.Add(1)
	}

	var rows []map[string]any
	if opts.hasInlineResources {
		for _, root := range opts.inlineResources {
			if opts.limit > 0 && len(rows) >= opts.limit {
				break
			}
			rt, _ := root["resourceType"].(string)
			if rt != targetType {
				continue
			}
			resRows, evalErr := evaluateViewDefinitionOnResource(root, opts.viewDef, constMap)
			if evalErr != nil {
				writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule", evalErr.Error())
				return
			}
			for _, row := range resRows {
				rows = append(rows, row)
				if opts.limit > 0 && len(rows) >= opts.limit {
					break
				}
			}
		}
	} else {
		exportParams := store.ExportParams{
			TenantID:      tenant,
			ResourceTypes: []string{targetType},
			Since:         opts.since,
		}
		if opts.patientID != "" {
			patID := opts.patientID
			if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
				patID = patID[slash+1:]
			}
			exportParams.PatientID = patID
		}
		if opts.groupID != "" {
			grpID := opts.groupID
			if slash := strings.LastIndexByte(grpID, '/'); slash != -1 {
				grpID = grpID[slash+1:]
			}
			grpRes, gErr := s.store.GroupEverything(r.Context(), store.GroupEverythingParams{
				TenantID: tenant,
				GroupID:  grpID,
			})
			if gErr != nil {
				if errors.Is(gErr, store.ErrNotFound) {
					writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Group/%s not found", grpID))
					return
				}
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to resolve Group for ViewDefinition")
				return
			}
			var patIDs []string
			if grpRes != nil {
				for _, m := range grpRes.Matches {
					if m.ResType == "Patient" {
						patIDs = append(patIDs, m.ResID)
					}
				}
			}
			if len(patIDs) == 0 {
				exportParams.EmptyCohort = true
			} else {
				exportParams.PatientIDs = patIDs
			}
		}

		err = s.streamExportResources(r.Context(), exportParams, func(sr store.SearchResult) error {
			if opts.limit > 0 && len(rows) >= opts.limit {
				return nil
			}
			if hasSecCtx && secCtx != nil && !s.resourceAllowedByGranularScope(secCtx, tenant, sr.ResType, sr.ResID, sr.ResourceProto) {
				return nil
			}
			root, pErr := s.protoToFHIRMapWithMeta(sr.ResType, sr.ResourceProto, sr.ResVersion, sr.LastUpdated)
			if pErr != nil {
				return nil
			}
			resRows, evalErr := evaluateViewDefinitionOnResource(root, opts.viewDef, constMap)
			if evalErr != nil {
				return evalErr
			}
			for _, row := range resRows {
				rows = append(rows, row)
				if opts.limit > 0 && len(rows) >= opts.limit {
					break
				}
			}
			return nil
		})
		if err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule", err.Error())
			return
		}
	}

	w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
	w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
	if s.analyticalStore != nil {
		if backend := strings.TrimSpace(s.analyticalStore.BackendName()); backend != "" {
			w.Header().Set("X-Flint-Analytical-Backend", backend)
		}
	}
	if inProtoRegistry {
		if sqlRes, sqlErr := s.transpileViewDefinitionToZeroJSONSQL(tenant, opts); sqlErr == nil && sqlRes.sql != "" {
			w.Header().Set("X-Flint-Generated-SQL", strings.Join(strings.Fields(sqlRes.sql), " "))
		}
	}

	fmtLower := strings.ToLower(strings.TrimSpace(opts.format))
	switch {
	case strings.Contains(fmtLower, "protobuf") || isProtoFormatRequested(r):
		viewName := opts.viewDef.Name
		if viewName == "" {
			viewName = opts.viewDef.ID
		}
		paramList := []any{
			map[string]any{"name": "viewName", "valueString": viewName},
			map[string]any{"name": "resource", "valueCode": opts.viewDef.Resource},
			map[string]any{"name": "storageModel", "valueString": "zero-json-proto3"},
			map[string]any{"name": "rowCount", "valueInteger": len(rows)},
		}
		for _, row := range rows {
			var parts []any
			for _, c := range columns {
				val := row[c.Name]
				if val == nil {
					continue
				}
				switch v := val.(type) {
				case bool:
					parts = append(parts, map[string]any{"name": c.Name, "valueBoolean": v})
				case int:
					parts = append(parts, map[string]any{"name": c.Name, "valueInteger": v})
				case int64:
					parts = append(parts, map[string]any{"name": c.Name, "valueInteger": int(v)})
				default:
					parts = append(parts, map[string]any{"name": c.Name, "valueString": formatCSVCellValue(v)})
				}
			}
			paramList = append(paramList, map[string]any{
				"name": "row",
				"part": parts,
			})
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
			"resourceType": "Parameters",
			"parameter":    paramList,
		})

	case strings.Contains(fmtLower, "tab-separated-values") || strings.Contains(fmtLower, "tsv"):
		w.Header().Set("Content-Type", "text/tab-separated-values; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		cw := csv.NewWriter(w)
		cw.Comma = '\t'
		if opts.includeHdrs {
			hdr := make([]string, len(columns))
			for i, c := range columns {
				hdr[i] = c.Name
			}
			_ = cw.Write(hdr)
		}
		for _, row := range rows {
			rec := make([]string, len(columns))
			for i, c := range columns {
				rec[i] = formatCSVCellValue(row[c.Name])
			}
			_ = cw.Write(rec)
		}
		cw.Flush()

	case strings.Contains(fmtLower, "csv"):
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		cw := csv.NewWriter(w)
		if opts.includeHdrs {
			hdr := make([]string, len(columns))
			for i, c := range columns {
				hdr[i] = c.Name
			}
			_ = cw.Write(hdr)
		}
		for _, row := range rows {
			rec := make([]string, len(columns))
			for i, c := range columns {
				rec[i] = formatCSVCellValue(row[c.Name])
			}
			_ = cw.Write(rec)
		}
		cw.Flush()

	case strings.Contains(fmtLower, "ndjson"):
		w.Header().Set("Content-Type", "application/ndjson; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		for _, row := range rows {
			line, _ := marshalOrderedViewRow(row, columns)
			_, _ = w.Write(line)
			_, _ = w.Write([]byte("\n"))
		}

	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, row := range rows {
			if i > 0 {
				buf.WriteByte(',')
			}
			b, _ := marshalOrderedViewRow(row, columns)
			buf.Write(b)
		}
		buf.WriteByte(']')
		_, _ = w.Write(buf.Bytes())
	}
}

// handleSyncAnalytics handles POST/GET /fhir/r4/{tenant}/$sync-analytics to backfill or verify
// synchronization between the primary transactional store and the analytical replica store.
func (s *Server) handleSyncAnalytics(w http.ResponseWriter, r *http.Request) {
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if auth.IsPatientRestricted(secCtx) || (!auth.Allows(secCtx, "*", auth.ActionRead) && !auth.Allows(secCtx, "*", auth.ActionSearch)) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for system-level $sync-analytics operation")
			return
		}
	}
	tenant := r.PathValue("tenant")
	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			if isProtoContentType(r) {
				if _, err := s.protoToFHIRMap("Parameters", trimmed); err != nil {
					writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid Protobuf Parameters payload: %v", err))
					return
				}
			} else {
				var probe struct {
					ResourceType string `json:"resourceType"`
				}
				if err := json.Unmarshal(trimmed, &probe); err != nil || (probe.ResourceType != "" && probe.ResourceType != "Parameters") {
					writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", "invalid Parameters payload")
					return
				}
			}
		}
	}

	storageBackend := string(store.BackendPostgres)
	analyticalBackend := "none"

	if s.analyticalStore != nil {
		if b := strings.TrimSpace(s.analyticalStore.BackendName()); b != "" {
			analyticalBackend = b
			w.Header().Set("X-Flint-Analytical-Backend", b)
		}
	}
	if as, ok := s.primaryStore.(store.AnalyticalStore); ok && !store.IsNil(as) {
		if b := strings.TrimSpace(as.BackendName()); b != "" {
			storageBackend = b
		}
	}

	synced := 0
	outboxReplayed := 0
	outboxPending := 0
	var repWrites, repDeletes, repErrors, totalSynced uint64
	var lastSyncTime string

	if hyb := s.hybridStore(); hyb != nil {
		outboxReplayed, outboxPending, _ = hyb.ReplayReplicationOutbox(r.Context(), tenant)
		n, err := hyb.SyncTenant(r.Context(), tenant)
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", fmt.Sprintf("analytical sync failed: %v", err))
			return
		}
		synced = n
		if pending, pErr := hyb.PendingOutboxCount(r.Context(), tenant); pErr == nil {
			outboxPending = pending
		}
		repWrites = hyb.ReplicatedWrites()
		repDeletes = hyb.ReplicatedDeletes()
		repErrors = hyb.ReplicationErrors()
		totalSynced = hyb.SyncedResources()
		if ts := hyb.LastSyncTime(); !ts.IsZero() {
			lastSyncTime = ts.Format(time.RFC3339)
		}
	} else if s.store != nil {
		_ = s.streamExportResources(r.Context(), store.ExportParams{TenantID: tenant}, func(_ store.SearchResult) error {
			synced++
			return nil
		})
		totalSynced = uint64(synced)
	}

	params := []map[string]any{
		{"name": "tenant", "valueString": tenant},
		{"name": "storageBackend", "valueCode": storageBackend},
		{"name": "analyticalBackend", "valueCode": analyticalBackend},
		{"name": "syncedResources", "valueInteger": synced},
		{"name": "totalSyncedResources", "valueInteger": int(totalSynced)},
		{"name": "replicatedWrites", "valueInteger": int(repWrites)},
		{"name": "replicatedDeletes", "valueInteger": int(repDeletes)},
		{"name": "replicationErrors", "valueInteger": int(repErrors)},
		{"name": "outboxReplayed", "valueInteger": outboxReplayed},
		{"name": "outboxPending", "valueInteger": outboxPending},
	}
	if lastSyncTime != "" {
		params = append(params, map[string]any{"name": "lastSyncTime", "valueDateTime": lastSyncTime})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}
