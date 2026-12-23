package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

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
