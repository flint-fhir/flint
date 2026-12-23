package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handlePatientEverything handles GET/POST /{tenant}/{resourceType}/{id}/$everything — assemble full Patient, Encounter, or Group compartment Bundle.
func (s *Server) handlePatientEverything(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	if resType == "" {
		resType = "Patient"
	}
	if !strings.EqualFold(resType, "Patient") && !strings.EqualFold(resType, "Encounter") && !strings.EqualFold(resType, "Group") {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("$everything is only supported on Patient, Encounter, and Group (got %s)", resType))
		return
	}
	resID := strings.TrimSpace(r.PathValue("id"))
	q := mergedSearchQuery(r)
	if resID == "" {
		for _, k := range []string{"id", "_id", "encounter", "patient", "subject", "group"} {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				resID = cleanID(v)
				break
			}
		}
	}

	typeRaw := strings.TrimSpace(q.Get("_type"))
	sinceRaw := strings.TrimSpace(q.Get("_since"))
	untilRaw := strings.TrimSpace(q.Get("_until"))
	startRaw := strings.TrimSpace(q.Get("start"))
	endRaw := strings.TrimSpace(q.Get("end"))
	countRaw := strings.TrimSpace(q.Get("_count"))
	offsetRaw := strings.TrimSpace(q.Get("_offset"))
	var elements []string
	for _, el := range q["_elements"] {
		for part := range strings.SplitSeq(el, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				elements = append(elements, trimmed)
			}
		}
	}
	var typeFilters []string
	for _, tf := range q["_typeFilter"] {
		for part := range strings.SplitSeq(tf, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				typeFilters = append(typeFilters, trimmed)
			}
		}
	}

	if r.Method == http.MethodPost && r.ContentLength != 0 {
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if !strings.Contains(ct, "application/x-www-form-urlencoded") {
			body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
				return
			}
			if len(bytes.TrimSpace(body)) > 0 {
				var raw map[string]any
				if isProtoContentType(r) {
					raw, err = s.protoToFHIRMapWithMeta("Parameters", body, 0, time.Time{})
					if err != nil {
						writeOperationOutcome(w, http.StatusBadRequest, "invalid",
							fmt.Sprintf("invalid Protobuf Parameters in $everything request: %v", err))
						return
					}
				} else if err := json.Unmarshal(body, &raw); err != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid",
						fmt.Sprintf("invalid JSON in $everything request: %v", err))
					return
				}
				if rt, _ := raw["resourceType"].(string); rt != "" && rt != "Parameters" {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid",
						fmt.Sprintf("$everything POST body must be a Parameters resource (got %q)", rt))
					return
				}
				if paramsArr, ok := raw["parameter"].([]any); ok {
					for _, p := range paramsArr {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						val := ""
						for _, k := range []string{"valueString", "valueCode", "valueUri", "valueInstant", "valueDateTime", "valueDate"} {
							if sVal, ok := pm[k].(string); ok && strings.TrimSpace(sVal) != "" {
								val = strings.TrimSpace(sVal)
								break
							}
						}
						if val == "" {
							for _, k := range []string{"valueInteger", "valuePositiveInt", "valueUnsignedInt"} {
								switch iv := pm[k].(type) {
								case float64:
									val = strconv.Itoa(int(iv))
								case int:
									val = strconv.Itoa(iv)
								case int64:
									val = strconv.FormatInt(iv, 10)
								}
								if val != "" {
									break
								}
							}
						}
						switch name {
						case "id", "_id", "encounter", "patient", "subject", "group":
							if val == "" {
								if sVal, ok := pm["valueId"].(string); ok && strings.TrimSpace(sVal) != "" {
									val = strings.TrimSpace(sVal)
								} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
									if refStr, _ := refMap["reference"].(string); strings.TrimSpace(refStr) != "" {
										val = strings.TrimSpace(refStr)
									}
								}
							}
							if val != "" && resID == "" {
								resID = cleanID(val)
							}
						case "_type":
							if val != "" && typeRaw == "" {
								typeRaw = val
							}
						case "_since":
							if val != "" && sinceRaw == "" {
								sinceRaw = val
							}
						case "_until":
							if val != "" && untilRaw == "" {
								untilRaw = val
							}
						case "start":
							if val != "" && startRaw == "" {
								startRaw = val
							}
						case "end":
							if val != "" && endRaw == "" {
								endRaw = val
							}
						case "_count":
							if val != "" && countRaw == "" {
								countRaw = val
							}
						case "_offset":
							if val != "" && offsetRaw == "" {
								offsetRaw = val
							}
						case "_elements":
							for part := range strings.SplitSeq(val, ",") {
								if trimmed := strings.TrimSpace(part); trimmed != "" {
									elements = append(elements, trimmed)
								}
							}
						case "_typeFilter":
							for part := range strings.SplitSeq(val, ",") {
								if trimmed := strings.TrimSpace(part); trimmed != "" {
									typeFilters = append(typeFilters, trimmed)
								}
							}
						}
					}
				}
			}
		}
	}

	var parsedTypeFilters []exportTypeFilter
	for _, tf := range typeFilters {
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

	var resourceTypes []string
	if typeRaw != "" {
		for part := range strings.SplitSeq(typeRaw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				if _, ok := s.protoRegistry[trimmed]; !ok {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid",
						fmt.Sprintf("unknown or unsupported resource type %q in _type parameter", trimmed))
					return
				}
				resourceTypes = append(resourceTypes, trimmed)
			}
		}
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if resID == "" && hasSecCtx && secCtx != nil && strings.EqualFold(resType, "Patient") && secCtx.GetPatientId() != "" {
		resID = cleanID(secCtx.GetPatientId())
	}
	if resID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			fmt.Sprintf("%s/$everything requires a resource {id} in the path or an 'id' parameter", resType))
		return
	}
	if hasSecCtx {
		if strings.EqualFold(resType, "Group") {
			if auth.IsPatientRestricted(secCtx) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"patient-scoped token cannot invoke multi-patient Group/$everything; use /Patient/{id}/$everything")
				return
			}
			if !auth.Allows(secCtx, "Group", auth.ActionRead) && !auth.Allows(secCtx, "Group", auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"insufficient scope for Group/$everything")
				return
			}
		} else {
			if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for %s/$everything", resType))
				return
			}
			if auth.IsPatientRestricted(secCtx) && strings.EqualFold(resType, "Patient") && cleanID(secCtx.GetPatientId()) != cleanID(resID) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot invoke Patient/$everything for Patient/%s",
						secCtx.GetPatientId(), resID))
				return
			}
		}
		for _, rt := range resourceTypes {
			if !auth.Allows(secCtx, rt, auth.ActionRead) && !auth.Allows(secCtx, rt, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for $everything _type %s", rt))
				return
			}
		}
	}

	for _, el := range elements {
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

	var sinceTime *time.Time
	if sinceRaw != "" {
		dOp, err := store.ParseDateOp(sinceRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _since parameter %q: %v", sinceRaw, err))
			return
		}
		t := dOp.Value
		sinceTime = &t
	}

	var untilTime *time.Time
	if untilRaw != "" {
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
		untilTime = &t
	}
	if sinceTime != nil && untilTime != nil && untilTime.Before(*sinceTime) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("_until (%s) must not be earlier than _since (%s)", untilRaw, sinceRaw))
		return
	}

	var startTime *time.Time
	if startRaw != "" {
		dOp, err := store.ParseDateOp(startRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid start parameter %q: %v", startRaw, err))
			return
		}
		t := dOp.Value
		startTime = &t
	}

	var endTime *time.Time
	if endRaw != "" {
		dOp, err := store.ParseDateOp(endRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid end parameter %q: %v", endRaw, err))
			return
		}
		t := dOp.Value
		if dOp.High.After(dOp.Value) {
			t = dOp.High.Add(-time.Microsecond)
		}
		endTime = &t
	}
	if startTime != nil && endTime != nil && endTime.Before(*startTime) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("end (%s) must not be earlier than start (%s)", endRaw, startRaw))
		return
	}

	count := 100
	if countRaw != "" {
		n, err := strconv.Atoi(countRaw)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _count parameter %q: must be a positive integer", countRaw))
			return
		}
		count = n
	}
	offset := 0
	if offsetRaw != "" {
		n, err := strconv.Atoi(offsetRaw)
		if err != nil || n < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _offset parameter %q: must be a non-negative integer", offsetRaw))
			return
		}
		offset = n
	}

	var sr *store.SearchResults
	var err error
	targetLabel := "Patient"
	if strings.EqualFold(resType, "Group") {
		targetLabel = "Group"
		groupPatIDs, isBuiltinAll, gErr := s.resolveExportGroupCohort(r.Context(), tenant, resID, 0, make(map[string]bool))
		if errors.Is(gErr, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("Group/%s not found", resID))
			return
		}
		if errors.Is(gErr, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted",
				fmt.Sprintf("Group/%s has been deleted", resID))
			return
		}
		if gErr != nil {
			s.logger.Error("Group/$everything cohort resolution failed", "error", gErr, "group", resID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to assemble Group/$everything")
			return
		}
		sr, err = s.store.GroupEverything(r.Context(), store.GroupEverythingParams{
			TenantID:      tenant,
			GroupID:       resID,
			PatientIDs:    groupPatIDs,
			AllPatients:   isBuiltinAll,
			EmptyCohort:   !isBuiltinAll && len(groupPatIDs) == 0,
			ResourceTypes: resourceTypes,
			Since:         sinceTime,
			Until:         untilTime,
			Start:         startTime,
			End:           endTime,
			Count:         count,
			Offset:        offset,
		})
	} else if strings.EqualFold(resType, "Encounter") {
		targetLabel = "Encounter"
		sr, err = s.store.EncounterEverything(r.Context(), store.EncounterEverythingParams{
			TenantID:      tenant,
			EncounterID:   resID,
			ResourceTypes: resourceTypes,
			Since:         sinceTime,
			Until:         untilTime,
			Start:         startTime,
			End:           endTime,
			Count:         count,
			Offset:        offset,
		})
	} else {
		sr, err = s.store.PatientEverything(r.Context(), store.PatientEverythingParams{
			TenantID:      tenant,
			PatientID:     resID,
			ResourceTypes: resourceTypes,
			Since:         sinceTime,
			Until:         untilTime,
			Start:         startTime,
			End:           endTime,
			Count:         count,
			Offset:        offset,
		})
	}
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s not found", targetLabel, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s has been deleted", targetLabel, resID))
		return
	}
	if err != nil {
		s.logger.Error("$everything failed", "error", err, "type", targetLabel, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception",
			fmt.Sprintf("failed to assemble %s/$everything", targetLabel))
		return
	}

	if len(parsedTypeFilters) > 0 {
		typeFilterAllowed, tfErr := s.resolveExportTypeFilterAllowedIDs(r.Context(), parsedTypeFilters)
		if tfErr != nil {
			s.logger.Error("$everything _typeFilter evaluation failed", "error", tfErr, "tenant", tenant)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to evaluate _typeFilter criteria")
			return
		}
		removed := 0
		if len(sr.Matches) > 0 {
			filteredMatches := make([]store.SearchResult, 0, len(sr.Matches))
			for _, m := range sr.Matches {
				if matchesExportTypeFilter(typeFilterAllowed, m.ResType, m.ResID) {
					filteredMatches = append(filteredMatches, m)
				} else {
					removed++
				}
			}
			sr.Matches = filteredMatches
		}
		if len(sr.Includes) > 0 {
			filteredIncludes := make([]store.SearchResult, 0, len(sr.Includes))
			for _, inc := range sr.Includes {
				if matchesExportTypeFilter(typeFilterAllowed, inc.ResType, inc.ResID) {
					filteredIncludes = append(filteredIncludes, inc)
				} else {
					removed++
				}
			}
			sr.Includes = filteredIncludes
		}
		if removed > 0 {
			sr.Total = max(len(sr.Matches)+len(sr.Includes), sr.Total-removed)
		}
	}

	if hasSecCtx && len(sr.Includes) > 0 {
		beforeInc := len(sr.Includes)
		sr.Includes = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Includes)
		if removed := beforeInc - len(sr.Includes); removed > 0 {
			sr.Total = max(len(sr.Matches)+len(sr.Includes), sr.Total-removed)
		}
	}

	s.writeSearchSetBundleWithOpts(w, r, sr, store.SearchParams{
		TenantID: tenant,
		Count:    count,
		Offset:   offset,
		ResType:  "$everything",
		Elements: elements,
	})
}
