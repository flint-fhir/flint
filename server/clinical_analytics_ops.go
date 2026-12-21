package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// handleMeasureCollectData handles GET/POST /fhir/r4/{tenant}/Measure/$collect-data
// and GET/POST /fhir/r4/{tenant}/Measure/{id}/$collect-data per HL7 FHIR R4 §12.17.4.2
// (OperationDefinition/Measure-collect-data) and HL7 Da Vinci DEQM.
func (s *Server) handleMeasureCollectData(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	defID := strings.TrimSpace(r.PathValue("id"))
	canonical := ""
	subject := ""
	periodStart := strings.TrimSpace(r.URL.Query().Get("periodStart"))
	periodEnd := strings.TrimSpace(r.URL.Query().Get("periodEnd"))

	for _, k := range []string{"id", "measure"} {
		if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
			if strings.Contains(v, "/") && strings.HasPrefix(v, "http") {
				canonical = v
			} else if defID == "" {
				defID = cleanID(v)
			}
		}
	}
	if u := strings.TrimSpace(r.URL.Query().Get("url")); u != "" && canonical == "" {
		canonical = u
	}
	for _, k := range []string{"subject", "patient"} {
		if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" && subject == "" {
			subject = v
		}
	}

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			raw, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Measure/$collect-data")
				return
			}
			if params, ok := raw["parameter"].([]any); ok {
				for _, p := range params {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					val := extractParamString(pm)
					switch name {
					case "id":
						if defID == "" {
							defID = cleanID(val)
						}
					case "measure", "url":
						if strings.HasPrefix(val, "http") {
							if canonical == "" {
								canonical = val
							}
						} else if defID == "" {
							defID = cleanID(val)
						}
					case "subject", "patient":
						if subject == "" {
							subject = val
						}
					case "periodStart":
						if periodStart == "" {
							periodStart = val
						}
					case "periodEnd":
						if periodEnd == "" {
							periodEnd = val
						}
					}
				}
			}
		}
	}

	if defID == "" && canonical == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"Measure/$collect-data requires a Measure {id} or measure/url canonical parameter")
		return
	}
	if periodStart == "" {
		periodStart = "2026-01-01"
	}
	if periodEnd == "" {
		periodEnd = "2026-12-31"
	}

	_, patID := normalizeTargetRef("Patient", subject)
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, "Measure", auth.ActionRead) && !auth.Allows(secCtx, "Measure", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Measure for $collect-data")
			return
		}
		if !auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Patient data for $collect-data")
			return
		}
		if auth.IsPatientRestricted(secCtx) {
			if patID == "" || cleanID(secCtx.GetPatientId()) != cleanID(patID) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot invoke Measure/$collect-data outside own patient compartment",
						secCtx.GetPatientId()))
				return
			}
		}
	}

	// Verify Measure exists via data-requirements resolution
	if _, err := s.resolveDataRequirementsLibrary(r.Context(), tenant, "Measure", defID, canonical, periodStart, periodEnd); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			target := defID
			if target == "" {
				target = canonical
			}
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Measure %q not found", target))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Measure/%s has been deleted", defID))
			return
		}
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to resolve Measure for $collect-data")
		return
	}

	measureKey := defID
	if measureKey == "" && canonical != "" {
		if slash := strings.LastIndexByte(canonical, '/'); slash != -1 {
			measureKey = canonical[slash+1:]
		} else {
			measureKey = canonical
		}
	}
	measureURL := canonical
	if measureURL == "" {
		measureURL = "http://flint.fhir.org/Measure/" + measureKey
	}

	var patIDs []string
	if patID != "" {
		patIDs = []string{patID}
	} else {
		sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID: tenant,
			ResType:  "Patient",
			Count:    50,
		})
		if err == nil && sr != nil {
			for _, m := range sr.Matches {
				patIDs = append(patIDs, m.ResID)
			}
		}
	}

	var collectedResources []map[string]any
	var evaluatedRefs []any
	seenRes := make(map[string]bool)

	for _, pid := range patIDs {
		pe, err := s.store.PatientEverything(r.Context(), store.PatientEverythingParams{
			TenantID:  tenant,
			PatientID: pid,
			Count:     200,
		})
		if err != nil {
			if patID != "" {
				if errors.Is(err, store.ErrNotFound) {
					writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patID))
					return
				}
				if errors.Is(err, store.ErrResourceDeleted) {
					writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Patient/%s has been deleted", patID))
					return
				}
			}
			continue
		}
		for _, rm := range s.decodeCompartmentMaps(pe) {
			rt, _ := rm["resourceType"].(string)
			rid, _ := rm["id"].(string)
			if rt == "" || rid == "" {
				continue
			}
			switch rt {
			case "Patient", "Condition", "Observation", "MedicationRequest", "Encounter", "Procedure":
			default:
				continue
			}
			refKey := rt + "/" + rid
			if seenRes[refKey] {
				continue
			}
			seenRes[refKey] = true
			collectedResources = append(collectedResources, rm)
			evaluatedRefs = append(evaluatedRefs, map[string]any{
				"reference": refKey,
			})
		}
	}

	mrID := "collect-data-" + measureKey
	if patID != "" {
		mrID += "-" + patID
	}
	measureReport := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"status":       "complete",
		"type":         "data-collection",
		"measure":      measureURL,
		"date":         time.Now().UTC().Format(time.RFC3339),
		"period": map[string]any{
			"start": periodStart,
			"end":   periodEnd,
		},
	}
	if patID != "" {
		measureReport["subject"] = map[string]any{
			"reference": "Patient/" + patID,
		}
	}
	if len(evaluatedRefs) > 0 {
		measureReport["evaluatedResource"] = evaluatedRefs
	}

	paramsOut := make([]map[string]any, 0, 1+len(collectedResources))
	paramsOut = append(paramsOut, map[string]any{
		"name":     "measureReport",
		"resource": measureReport,
	})
	for _, rm := range collectedResources {
		paramsOut = append(paramsOut, map[string]any{
			"name":     "resource",
			"resource": rm,
		})
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    paramsOut,
	})
}

// handleMeasureSubmitData handles POST /fhir/r4/{tenant}/Measure/$submit-data
// and POST /fhir/r4/{tenant}/Measure/{id}/$submit-data per HL7 FHIR R4 §12.17.4.3
// (OperationDefinition/Measure-submit-data) and HL7 Da Vinci DEQM.
func (s *Server) handleMeasureSubmitData(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, "MeasureReport", auth.ActionCreate) &&
			!auth.Allows(secCtx, "MeasureReport", auth.ActionUpdate) &&
			!auth.Allows(secCtx, "Measure", auth.ActionCreate) &&
			!auth.Allows(secCtx, "Measure", auth.ActionUpdate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Measure/$submit-data (requires MeasureReport or Measure create/update scope)")
			return
		}
	}

	if r.Body == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Measure/$submit-data requires a Parameters request body")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 5*1024*1024))
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Measure/$submit-data requires a non-empty Parameters request body")
		return
	}
	raw, err := s.decodeOperationBodyMap(r, body, "Parameters")
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Measure/$submit-data")
		return
	}
	if rt, _ := raw["resourceType"].(string); rt != "Parameters" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Measure/$submit-data body must be a FHIR Parameters resource")
		return
	}

	var mrMap map[string]any
	var clinicalMaps []map[string]any
	if params, ok := raw["parameter"].([]any); ok {
		for _, p := range params {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			name, _ := pm["name"].(string)
			resObj, hasRes := pm["resource"].(map[string]any)
			if !hasRes || resObj == nil {
				continue
			}
			switch name {
			case "measureReport":
				mrMap = resObj
			case "resource":
				clinicalMaps = append(clinicalMaps, resObj)
			}
		}
	}
	if mrMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Measure/$submit-data requires a measureReport parameter")
		return
	}
	if rt, _ := mrMap["resourceType"].(string); rt != "MeasureReport" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "measureReport parameter must contain a MeasureReport resource")
		return
	}

	toPersist := make([]map[string]any, 0, 1+len(clinicalMaps))
	toPersist = append(toPersist, mrMap)
	toPersist = append(toPersist, clinicalMaps...)

	entries := make([]map[string]any, 0, len(toPersist))
	for _, rm := range toPersist {
		rt, rid, vid, savedMap, uErr := s.upsertResourceMap(r.Context(), tenant, rm)
		if uErr != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", uErr.Error())
			return
		}
		entries = append(entries, map[string]any{
			"fullUrl":  fmt.Sprintf("%s/%s", rt, rid),
			"resource": savedMap,
			"response": map[string]any{
				"status":   "200 OK",
				"location": fmt.Sprintf("%s/%s/_history/%d", rt, rid, vid),
				"etag":     store.FormatETag(vid),
			},
		})
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction-response",
		"entry":        entries,
	})
}

func (s *Server) upsertResourceMap(ctx context.Context, tenant string, rm map[string]any) (string, string, int, map[string]any, error) {
	rt, _ := rm["resourceType"].(string)
	rt = strings.TrimSpace(rt)
	if rt == "" {
		return "", "", 0, nil, fmt.Errorf("submitted resource is missing resourceType")
	}
	md, ok := s.protoRegistry[rt]
	if !ok {
		return "", "", 0, nil, fmt.Errorf("unsupported resourceType %q", rt)
	}
	rid, _ := rm["id"].(string)
	rid = strings.TrimSpace(rid)
	if rid == "" {
		rid = generateID()
		rm["id"] = rid
	}
	rawJSON, err := json.Marshal(rm)
	if err != nil {
		return "", "", 0, nil, err
	}
	normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return "", "", 0, nil, fmt.Errorf("invalid %s JSON: %w", rt, err)
	}
	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normJSON, msg); err != nil {
		return "", "", 0, nil, fmt.Errorf("invalid %s structure: %w", rt, err)
	}
	setProtoResourceID(msg, rid)
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		return "", "", 0, nil, err
	}
	var idx *store.SearchIndexes
	if extractor, hasExt := s.extractors[rt]; hasExt {
		idx, _ = extractor(tenant, rid, protoBytes)
	}
	if s.store == nil {
		return rt, rid, 1, rm, nil
	}
	rec, err := s.store.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      tenant,
		ResType:       rt,
		ResID:         rid,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
		CreateOnly:    false,
	})
	if err != nil {
		return "", "", 0, nil, err
	}
	s.dispatchSubscriptions(ctx, tenant, rt, rid, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
	savedMap, _ := s.protoToFHIRMapWithMeta(rt, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if savedMap == nil {
		savedMap = rm
	}
	return rt, rid, rec.ResVersion, savedMap, nil
}

// handleGroupAdd handles POST /fhir/r4/{tenant}/Group/{id}/$add, atomically adding
// member references to a Group cohort resource.
func (s *Server) handleGroupAdd(w http.ResponseWriter, r *http.Request) {
	s.handleGroupMemberMutate(w, r, true)
}

// handleGroupRemove handles POST /fhir/r4/{tenant}/Group/{id}/$remove, atomically removing
// member references from a Group cohort resource.
func (s *Server) handleGroupRemove(w http.ResponseWriter, r *http.Request) {
	s.handleGroupMemberMutate(w, r, false)
}

func (s *Server) handleGroupMemberMutate(w http.ResponseWriter, r *http.Request, isAdd bool) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	groupID := strings.TrimSpace(r.PathValue("id"))
	if groupID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Group cohort operation requires a Group {id}")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot modify Group cohort membership")
			return
		}
		if !auth.Allows(secCtx, "Group", auth.ActionUpdate) && !auth.Allows(secCtx, "Group", auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to modify Group membership")
			return
		}
	}

	var memberRefs []string
	for _, qv := range r.URL.Query()["member"] {
		for part := range strings.SplitSeq(qv, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				memberRefs = append(memberRefs, trimmed)
			}
		}
	}
	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			raw, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Group operation")
				return
			}
			if params, ok := raw["parameter"].([]any); ok {
				for _, p := range params {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					pName, _ := pm["name"].(string)
					switch strings.ToLower(strings.TrimSpace(pName)) {
					case "member", "members", "memberid", "patient", "subject", "entity", "":
						if v := firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)); v != "" {
							memberRefs = append(memberRefs, v)
						}
						if parts, ok := pm["part"].([]any); ok {
							for _, pt := range parts {
								if ptm, ok := pt.(map[string]any); ok {
									if v := firstNonEmptyStr(extractParamStringOrRef(ptm), extractParamString(ptm)); v != "" {
										memberRefs = append(memberRefs, v)
									}
								}
							}
						}
					}
				}
			}
		}
	}

	if len(memberRefs) == 0 {
		opName := "$remove"
		if isAdd {
			opName = "$add"
		}
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			fmt.Sprintf("Group/%s/%s requires at least one member reference parameter", groupID, opName))
		return
	}

	normalizedRefs := make([]string, 0, len(memberRefs))
	for _, mr := range memberRefs {
		ref, _ := normalizeTargetRef("Patient", mr)
		if ref != "" {
			normalizedRefs = append(normalizedRefs, ref)
		}
	}

	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Group", groupID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Group/%s not found", groupID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Group/%s has been deleted", groupID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Group")
		return
	}

	groupMap, err := s.protoToFHIRMapWithMeta("Group", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to decode Group")
		return
	}

	existingMembers, _ := groupMap["member"].([]any)
	if isAdd {
		existingSet := make(map[string]int, len(existingMembers))
		for idx, em := range existingMembers {
			if emMap, ok := em.(map[string]any); ok {
				if ent, ok := emMap["entity"].(map[string]any); ok {
					if refStr, _ := ent["reference"].(string); refStr != "" {
						existingSet[strings.ToLower(strings.TrimSpace(refStr))] = idx
					}
				}
			}
		}
		for _, wantRef := range normalizedRefs {
			key := strings.ToLower(wantRef)
			if idx, exists := existingSet[key]; exists {
				if emMap, ok := existingMembers[idx].(map[string]any); ok {
					delete(emMap, "inactive")
				}
			} else {
				existingSet[key] = len(existingMembers)
				existingMembers = append(existingMembers, map[string]any{
					"entity": map[string]any{
						"reference": wantRef,
					},
				})
			}
		}
	} else {
		removeSet := make(map[string]bool, len(normalizedRefs))
		for _, wantRef := range normalizedRefs {
			removeSet[strings.ToLower(wantRef)] = true
		}
		filtered := make([]any, 0, len(existingMembers))
		for _, em := range existingMembers {
			emMap, ok := em.(map[string]any)
			if !ok {
				continue
			}
			ent, _ := emMap["entity"].(map[string]any)
			refStr, _ := ent["reference"].(string)
			if removeSet[strings.ToLower(strings.TrimSpace(refStr))] {
				continue
			}
			filtered = append(filtered, em)
		}
		existingMembers = filtered
	}

	if len(existingMembers) > 0 {
		groupMap["member"] = existingMembers
	} else {
		delete(groupMap, "member")
	}
	activeCount := 0
	for _, em := range existingMembers {
		if emMap, ok := em.(map[string]any); ok {
			if inact, _ := emMap["inactive"].(bool); !inact {
				activeCount++
			}
		}
	}
	groupMap["quantity"] = activeCount

	_, _, vid, savedMap, uErr := s.upsertResourceMap(r.Context(), tenant, groupMap)
	if uErr != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", fmt.Sprintf("failed to update Group/%s: %v", groupID, uErr))
		return
	}

	w.Header().Set("ETag", store.FormatETag(vid))
	s.writeOperationResponse(w, r, http.StatusOK, "Group", savedMap)
}

// handleObservationLastN handles GET/POST /fhir/r4/{tenant}/Observation/$lastn
// per HL7 FHIR R4 §10.1.12.1 (OperationDefinition/Observation-lastn), returning the
// most recent N (default 1) Observations per distinct Observation.code in a searchset Bundle.
func (s *Server) handleObservationLastN(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	q := mergedSearchQuery(r)
	maxPerCode := 1
	if maxStr := strings.TrimSpace(q.Get("max")); maxStr != "" {
		n, err := strconv.Atoi(maxStr)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "value", "Observation/$lastn max parameter must be a positive integer")
			return
		}
		maxPerCode = n
	}

	subject := strings.TrimSpace(q.Get("patient"))
	if subject == "" {
		subject = strings.TrimSpace(q.Get("subject"))
	}
	category := strings.TrimSpace(q.Get("category"))
	codeFilter := strings.TrimSpace(q.Get("code"))

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			raw, _ := s.decodeOperationBodyMap(r, body, "Parameters")
			if raw != nil {
				if params, ok := raw["parameter"].([]any); ok {
					for _, p := range params {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						switch name {
						case "max":
							if f, ok := pm["valueInteger"].(float64); ok && int(f) > 0 {
								maxPerCode = int(f)
							} else if f, ok := pm["valuePositiveInt"].(float64); ok && int(f) > 0 {
								maxPerCode = int(f)
							} else if sVal := extractParamString(pm); sVal != "" {
								if n, nErr := strconv.Atoi(sVal); nErr == nil && n > 0 {
									maxPerCode = n
								}
							}
						case "patient", "subject":
							if subject == "" {
								subject = extractParamString(pm)
							}
						case "category":
							if category == "" {
								category = extractParamString(pm)
							}
						case "code":
							if codeFilter == "" {
								codeFilter = extractParamString(pm)
							}
						}
					}
				}
			}
		}
	}

	_, patID := normalizeTargetRef("Patient", subject)
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, "Observation", auth.ActionRead) && !auth.Allows(secCtx, "Observation", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Observation/$lastn")
			return
		}
		if auth.IsPatientRestricted(secCtx) {
			allowedPat := cleanID(secCtx.GetPatientId())
			if patID != "" && cleanID(patID) != allowedPat {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot invoke Observation/$lastn for Patient/%s",
						secCtx.GetPatientId(), patID))
				return
			}
			patID = allowedPat
		}
	}

	sp := store.SearchParams{
		TenantID:   tenant,
		ResType:    "Observation",
		Tokens:     make(map[string]string),
		References: make(map[string]string),
		Count:      500,
	}
	if patID != "" {
		sp.References["patient"] = "Patient/" + patID
	}
	if category != "" {
		sp.Tokens["category"] = category
	}
	if codeFilter != "" {
		sp.Tokens["code"] = codeFilter
	}

	sr, err := s.store.Search(r.Context(), sp)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to search Observations for $lastn")
		return
	}

	type obsCandidate struct {
		resID       string
		effectiveAt time.Time
		resMap      map[string]any
	}
	groups := make(map[string][]obsCandidate)
	var groupOrder []string

	for _, m := range sr.Matches {
		rm, err := s.protoToFHIRMapWithMeta("Observation", m.ResourceProto, m.ResVersion, m.LastUpdated)
		if err != nil {
			continue
		}
		codeKey := extractObservationCodeKey(rm)
		if codeKey == "" {
			codeKey = "_uncoded"
		}
		effTime := extractObservationEffectiveTime(rm, m.LastUpdated)
		if _, seen := groups[codeKey]; !seen {
			groupOrder = append(groupOrder, codeKey)
		}
		groups[codeKey] = append(groups[codeKey], obsCandidate{
			resID:       m.ResID,
			effectiveAt: effTime,
			resMap:      rm,
		})
	}

	var entries []map[string]any
	for _, codeKey := range groupOrder {
		cands := groups[codeKey]
		sort.Slice(cands, func(i, j int) bool {
			if !cands[i].effectiveAt.Equal(cands[j].effectiveAt) {
				return cands[i].effectiveAt.After(cands[j].effectiveAt)
			}
			return cands[i].resID > cands[j].resID
		})
		limit := min(len(cands), maxPerCode)
		for i := range limit {
			entries = append(entries, map[string]any{
				"fullUrl":  "Observation/" + cands[i].resID,
				"resource": cands[i].resMap,
				"search": map[string]any{
					"mode": "match",
				},
			})
		}
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        len(entries),
		"entry":        entries,
	})
}

func extractObservationCodeKey(rm map[string]any) string {
	cc, ok := rm["code"].(map[string]any)
	if !ok {
		return ""
	}
	if codings, ok := cc["coding"].([]any); ok {
		for _, c := range codings {
			if cm, ok := c.(map[string]any); ok {
				sys, _ := cm["system"].(string)
				code, _ := cm["code"].(string)
				if strings.TrimSpace(code) != "" {
					return strings.ToLower(strings.TrimSpace(sys)) + "|" + strings.ToLower(strings.TrimSpace(code))
				}
			}
		}
	}
	if txt, _ := cc["text"].(string); strings.TrimSpace(txt) != "" {
		return "text|" + strings.ToLower(strings.TrimSpace(txt))
	}
	return ""
}

func extractObservationEffectiveTime(rm map[string]any, fallback time.Time) time.Time {
	for _, k := range []string{"effectiveDateTime", "effectiveInstant", "issued"} {
		if s, _ := rm[k].(string); strings.TrimSpace(s) != "" {
			if dOp, err := store.ParseDateOp(strings.TrimSpace(s)); err == nil && !dOp.Value.IsZero() {
				return dOp.Value
			}
		}
	}
	if ep, ok := rm["effectivePeriod"].(map[string]any); ok {
		for _, k := range []string{"end", "start"} {
			if s, _ := ep[k].(string); strings.TrimSpace(s) != "" {
				if dOp, err := store.ParseDateOp(strings.TrimSpace(s)); err == nil && !dOp.Value.IsZero() {
					return dOp.Value
				}
			}
		}
	}
	return fallback
}

// handleObservationStats handles GET/POST /fhir/r4/{tenant}/Observation/$stats
// per HL7 FHIR R4 §10.1.12.2 (OperationDefinition/Observation-stats), computing
// requested statistical aggregates (average, max, min, count, totalcount, median,
// std-dev, sum, variance) over Observation/component valueQuantity values.
func (s *Server) handleObservationStats(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	q := r.URL.Query()
	subject := strings.TrimSpace(q.Get("subject"))
	if subject == "" {
		subject = strings.TrimSpace(q.Get("patient"))
	}
	var codes []string
	for _, cv := range q["code"] {
		for part := range strings.SplitSeq(cv, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				codes = append(codes, trimmed)
			}
		}
	}
	for _, cv := range q["coding"] {
		for part := range strings.SplitSeq(cv, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				codes = append(codes, trimmed)
			}
		}
	}
	var statsWanted []string
	for _, sv := range q["statistic"] {
		for part := range strings.SplitSeq(sv, ",") {
			if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
				statsWanted = append(statsWanted, trimmed)
			}
		}
	}

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			raw, _ := s.decodeOperationBodyMap(r, body, "Parameters")
			if raw != nil {
				if params, ok := raw["parameter"].([]any); ok {
					for _, p := range params {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						switch name {
						case "subject", "patient":
							if subject == "" {
								subject = extractParamString(pm)
							}
						case "code", "coding":
							if cMap, ok := pm["valueCoding"].(map[string]any); ok {
								sys, _ := cMap["system"].(string)
								c, _ := cMap["code"].(string)
								if sys != "" && c != "" {
									codes = append(codes, sys+"|"+c)
								} else if c != "" {
									codes = append(codes, c)
								}
							} else if sVal := extractParamString(pm); sVal != "" {
								codes = append(codes, sVal)
							}
						case "statistic":
							if sVal := strings.ToLower(extractParamString(pm)); sVal != "" {
								statsWanted = append(statsWanted, sVal)
							}
						}
					}
				}
			}
		}
	}

	if subject == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Observation/$stats requires a subject or patient parameter")
		return
	}
	if len(codes) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Observation/$stats requires at least one code or coding parameter")
		return
	}
	if len(statsWanted) == 0 {
		statsWanted = []string{"average", "min", "max", "count"}
	}

	subjectRef, patID := normalizeTargetRef("Patient", subject)
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, "Observation", auth.ActionRead) && !auth.Allows(secCtx, "Observation", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Observation/$stats")
			return
		}
		if auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot invoke Observation/$stats for Patient/%s",
					secCtx.GetPatientId(), patID))
			return
		}
	}

	sr, err := s.store.Search(r.Context(), store.SearchParams{
		TenantID:   tenant,
		ResType:    "Observation",
		References: map[string]string{"patient": "Patient/" + patID},
		Count:      500,
	})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to search Observations for $stats")
		return
	}

	obsMaps := make([]map[string]any, 0, len(sr.Matches))
	for _, m := range sr.Matches {
		if rm, jErr := s.protoToFHIRMapWithMeta("Observation", m.ResourceProto, m.ResVersion, m.LastUpdated); jErr == nil {
			obsMaps = append(obsMaps, rm)
		}
	}

	var paramOut []map[string]any
	for _, rawCode := range codes {
		wantSys := "http://loinc.org"
		wantCode := rawCode
		if idx := strings.IndexByte(rawCode, '|'); idx != -1 {
			if strings.TrimSpace(rawCode[:idx]) != "" {
				wantSys = strings.TrimSpace(rawCode[:idx])
			}
			wantCode = strings.TrimSpace(rawCode[idx+1:])
		}
		var vals []float64
		unit := ""
		uSystem := "http://unitsofmeasure.org"
		uCode := ""

		for _, rm := range obsMaps {
			if cc, ok := rm["code"].(map[string]any); ok && codeableConceptMatchesLiterals(cc, []string{wantCode}) {
				if vq, ok := rm["valueQuantity"].(map[string]any); ok {
					if v, ok := vq["value"].(float64); ok {
						vals = append(vals, v)
						if unit == "" {
							unit, _ = vq["unit"].(string)
							uCode, _ = vq["code"].(string)
							if sStr, _ := vq["system"].(string); sStr != "" {
								uSystem = sStr
							}
						}
					}
				}
			}
			if comps, ok := rm["component"].([]any); ok {
				for _, comp := range comps {
					cm, ok := comp.(map[string]any)
					if !ok {
						continue
					}
					if cc, ok := cm["code"].(map[string]any); ok && codeableConceptMatchesLiterals(cc, []string{wantCode}) {
						if vq, ok := cm["valueQuantity"].(map[string]any); ok {
							if v, ok := vq["value"].(float64); ok {
								vals = append(vals, v)
								if unit == "" {
									unit, _ = vq["unit"].(string)
									uCode, _ = vq["code"].(string)
									if sStr, _ := vq["system"].(string); sStr != "" {
										uSystem = sStr
									}
								}
							}
						}
					}
				}
			}
		}

		var statComps []any
		if s.analyticalStore != nil {
			w.Header().Set("X-Flint-Analytical-Backend", s.analyticalStore.BackendName())
			aRes, aErr := s.analyticalStore.EvaluateObservationStats(r.Context(), store.ObservationStatsParams{
				TenantID:  tenant,
				PatientID: patID,
				Code:      wantCode,
				System:    wantSys,
			})
			if len(vals) == 0 && aErr == nil && aRes != nil && len(aRes.Series) > 0 && aRes.Series[0].Count > 0 {
				m := aRes.Series[0]
				if unit == "" && m.Unit != "" {
					unit = m.Unit
					uCode = m.Unit
				}
				statComps = buildStatisticComponentsFromMetrics(m, statsWanted, unit, uSystem, uCode)
			}
		}
		if statComps == nil {
			statComps = buildStatisticComponents(vals, statsWanted, unit, uSystem, uCode)
		}
		statObs := map[string]any{
			"resourceType": "Observation",
			"id":           "stats-" + wantCode + "-" + patID,
			"status":       "final",
			"subject": map[string]any{
				"reference": subjectRef,
			},
			"code": map[string]any{
				"coding": []any{
					map[string]any{
						"system": wantSys,
						"code":   wantCode,
					},
				},
			},
			"effectiveDateTime": time.Now().UTC().Format(time.RFC3339),
			"component":         statComps,
		}
		paramOut = append(paramOut, map[string]any{
			"name":     "statistic",
			"resource": statObs,
		})
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    paramOut,
	})
}

func buildStatisticComponents(vals []float64, statsWanted []string, unit, uSystem, uCode string) []any {
	sorted := make([]float64, len(vals))
	copy(sorted, vals)
	sort.Float64s(sorted)

	count := float64(len(sorted))
	var sum, minVal, maxVal, avg, median, variance, stdDev float64
	if len(sorted) > 0 {
		minVal = sorted[0]
		maxVal = sorted[len(sorted)-1]
		for _, v := range sorted {
			sum += v
		}
		avg = sum / count
		mid := len(sorted) / 2
		if len(sorted)%2 == 1 {
			median = sorted[mid]
		} else {
			median = (sorted[mid-1] + sorted[mid]) / 2.0
		}
		if len(sorted) > 1 {
			var sqDiff float64
			for _, v := range sorted {
				d := v - avg
				sqDiff += d * d
			}
			variance = sqDiff / float64(len(sorted)-1)
			stdDev = math.Sqrt(variance)
		}
	}

	var comps []any
	for _, st := range statsWanted {
		var val float64
		isCount := false
		switch st {
		case "average", "mean":
			val = avg
		case "max", "maximum":
			val = maxVal
		case "min", "minimum":
			val = minVal
		case "sum":
			val = sum
		case "median":
			val = median
		case "variance":
			val = variance
		case "std-dev", "stddev":
			val = stdDev
		case "count", "totalcount":
			val = count
			isCount = true
		default:
			continue
		}
		vq := map[string]any{
			"value": math.Round(val*1000) / 1000,
		}
		if isCount {
			vq["unit"] = "1"
			vq["system"] = "http://unitsofmeasure.org"
			vq["code"] = "1"
		} else {
			if unit != "" {
				vq["unit"] = unit
			}
			if uSystem != "" {
				vq["system"] = uSystem
			}
			if uCode != "" {
				vq["code"] = uCode
			}
		}
		comps = append(comps, map[string]any{
			"code": map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/observation-statistics",
						"code":   st,
					},
				},
			},
			"valueQuantity": vq,
		})
	}
	return comps
}

func buildStatisticComponentsFromMetrics(m store.ObservationStatsMetrics, statsWanted []string, unit, uSystem, uCode string) []any {
	var comps []any
	for _, st := range statsWanted {
		var val float64
		isCount := false
		switch st {
		case "average", "mean":
			val = m.Average
		case "max", "maximum":
			val = m.Max
		case "min", "minimum":
			val = m.Min
		case "sum":
			val = m.Sum
		case "median":
			val = m.Median
		case "variance":
			val = m.Variance
		case "std-dev", "stddev":
			val = m.StdDev
		case "count", "totalcount":
			val = float64(m.Count)
			isCount = true
		default:
			continue
		}
		vq := map[string]any{
			"value": math.Round(val*1000) / 1000,
		}
		if isCount {
			vq["unit"] = "1"
			vq["system"] = "http://unitsofmeasure.org"
			vq["code"] = "1"
		} else {
			if unit != "" {
				vq["unit"] = unit
			}
			if uSystem != "" {
				vq["system"] = uSystem
			}
			if uCode != "" {
				vq["code"] = uCode
			}
		}
		comps = append(comps, map[string]any{
			"code": map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/observation-statistics",
						"code":   st,
					},
				},
			},
			"valueQuantity": vq,
		})
	}
	return comps
}

// handlePatientMerge handles POST /fhir/r4/{tenant}/Patient/$merge per HL7 FHIR
// Patient-merge OperationDefinition, merging source-patient into target-patient,
// re-linking all clinical compartment resources referencing source-patient to
// target-patient, and marking source-patient inactive with a replaced-by link.
func (s *Server) handlePatientMerge(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot invoke Patient/$merge")
			return
		}
		if !auth.Allows(secCtx, "Patient", auth.ActionUpdate) && !auth.Allows(secCtx, "Patient", auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Patient/$merge (requires Patient update or create scope)")
			return
		}
	}

	sourceRef := strings.TrimSpace(r.URL.Query().Get("source-patient"))
	targetRef := strings.TrimSpace(r.URL.Query().Get("target-patient"))
	preview := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("preview")), "true")
	var resultPatientOverride map[string]any

	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			raw, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Patient/$merge")
				return
			}
			if params, ok := raw["parameter"].([]any); ok {
				for _, p := range params {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "source-patient", "sourcePatient":
						if v := extractParamString(pm); v != "" {
							sourceRef = v
						} else if rm, ok := pm["resource"].(map[string]any); ok {
							if rid, _ := rm["id"].(string); rid != "" {
								sourceRef = "Patient/" + rid
							}
						}
					case "target-patient", "targetPatient":
						if v := extractParamString(pm); v != "" {
							targetRef = v
						} else if rm, ok := pm["resource"].(map[string]any); ok {
							if rid, _ := rm["id"].(string); rid != "" {
								targetRef = "Patient/" + rid
							}
						}
					case "result-patient", "resultPatient":
						if rm, ok := pm["resource"].(map[string]any); ok {
							resultPatientOverride = rm
						}
					case "preview":
						if b, ok := pm["valueBoolean"].(bool); ok {
							preview = b
						} else if strings.EqualFold(extractParamString(pm), "true") {
							preview = true
						}
					}
				}
			}
		}
	}

	_, sourceID := normalizeTargetRef("Patient", sourceRef)
	_, targetID := normalizeTargetRef("Patient", targetRef)
	if sourceID == "" || targetID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"Patient/$merge requires both source-patient and target-patient parameters")
		return
	}
	if sourceID == targetID {
		writeOperationOutcome(w, http.StatusUnprocessableEntity, "invariant",
			"source-patient and target-patient cannot reference the same Patient")
		return
	}

	srcRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", sourceID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("source Patient/%s not found", sourceID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("source Patient/%s has been deleted", sourceID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read source Patient")
		return
	}

	tgtRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", targetID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("target Patient/%s not found", targetID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("target Patient/%s has been deleted", targetID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read target Patient")
		return
	}

	srcMap, _ := s.protoToFHIRMapWithMeta("Patient", srcRec.ResourceProto, srcRec.ResVersion, srcRec.LastUpdated)
	tgtMap, _ := s.protoToFHIRMapWithMeta("Patient", tgtRec.ResourceProto, tgtRec.ResVersion, tgtRec.LastUpdated)
	if srcMap == nil {
		srcMap = map[string]any{"resourceType": "Patient", "id": sourceID}
	}
	if tgtMap == nil {
		tgtMap = map[string]any{"resourceType": "Patient", "id": targetID}
	}
	if resultPatientOverride != nil {
		tgtMap = resultPatientOverride
		tgtMap["resourceType"] = "Patient"
		tgtMap["id"] = targetID
	}

	// Discover all clinical compartment resources referencing Patient/{sourceID}
	pe, _ := s.store.PatientEverything(r.Context(), store.PatientEverythingParams{
		TenantID:  tenant,
		PatientID: sourceID,
		Count:     500,
	})
	var relinkedRefs []string
	oldRef := "Patient/" + sourceID
	newRef := "Patient/" + targetID

	for _, rm := range s.decodeCompartmentMaps(pe) {
		rt, _ := rm["resourceType"].(string)
		rid, _ := rm["id"].(string)
		if rt == "" || rid == "" || strings.EqualFold(rt, "Patient") {
			continue
		}
		if rewritePatientReferenceInMap(rm, oldRef, newRef) {
			relinkedRefs = append(relinkedRefs, rt+"/"+rid)
			if !preview {
				_, _, _, _, _ = s.upsertResourceMap(r.Context(), tenant, rm)
			}
		}
	}

	srcMap["active"] = false
	srcLinks, _ := srcMap["link"].([]any)
	srcLinks = append(srcLinks, map[string]any{
		"other": map[string]any{"reference": newRef},
		"type":  "replaced-by",
	})
	srcMap["link"] = srcLinks

	tgtLinks, _ := tgtMap["link"].([]any)
	tgtLinks = append(tgtLinks, map[string]any{
		"other": map[string]any{"reference": oldRef},
		"type":  "replaces",
	})
	tgtMap["link"] = tgtLinks

	if !preview {
		_, _, _, _, _ = s.upsertResourceMap(r.Context(), tenant, srcMap)
		if _, _, _, savedTgt, uErr := s.upsertResourceMap(r.Context(), tenant, tgtMap); uErr == nil && savedTgt != nil {
			tgtMap = savedTgt
		}
	}

	diagMsg := fmt.Sprintf("Merged Patient/%s into Patient/%s and re-linked %d compartment resource(s)", sourceID, targetID, len(relinkedRefs))
	if preview {
		diagMsg = "[Preview] " + diagMsg
	}

	outParams := []map[string]any{
		{
			"name": "outcome",
			"resource": map[string]any{
				"resourceType": "OperationOutcome",
				"issue": []any{
					map[string]any{
						"severity":    "information",
						"code":        "informational",
						"diagnostics": diagMsg,
					},
				},
			},
		},
		{
			"name":     "result",
			"resource": tgtMap,
		},
		{
			"name": "task",
			"resource": map[string]any{
				"resourceType": "Task",
				"id":           "merge-" + sourceID + "-into-" + targetID,
				"status":       "completed",
				"intent":       "order",
				"for":          map[string]any{"reference": newRef},
				"description":  diagMsg,
			},
		},
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    outParams,
	})
}

func rewritePatientReferenceInMap(m map[string]any, oldRef, newRef string) bool {
	changed := false
	for k, v := range m {
		switch tv := v.(type) {
		case map[string]any:
			if ref, ok := tv["reference"].(string); ok && strings.EqualFold(strings.TrimSpace(ref), oldRef) {
				tv["reference"] = newRef
				changed = true
			} else if rewritePatientReferenceInMap(tv, oldRef, newRef) {
				changed = true
			}
		case []any:
			for _, elem := range tv {
				if em, ok := elem.(map[string]any); ok {
					if ref, ok := em["reference"].(string); ok && strings.EqualFold(strings.TrimSpace(ref), oldRef) {
						em["reference"] = newRef
						changed = true
					} else if rewritePatientReferenceInMap(em, oldRef, newRef) {
						changed = true
					}
				}
			}
		case string:
			if k == "reference" && strings.EqualFold(strings.TrimSpace(tv), oldRef) {
				m[k] = newRef
				changed = true
			}
		}
	}
	return changed
}
