package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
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

// mergedSearchQuery returns URL query parameters combined with application/x-www-form-urlencoded
// body parameters when r.Method == POST (FHIR R4 §3.1.1.3 POST _search).
func mergedSearchQuery(r *http.Request) url.Values {
	q := make(url.Values)
	for k, vals := range r.URL.Query() {
		q[k] = append(q[k], vals...)
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		for k, vals := range r.PostForm {
			q[k] = append(q[k], vals...)
		}
	}
	return q
}

func (s *Server) resourceSatisfiesScopeConstraints(tenant, resType, resID string, protoBytes []byte, constraints url.Values) bool {
	if len(constraints) == 0 {
		return true
	}
	extractor, ok := s.extractors[resType]
	if !ok || len(protoBytes) == 0 {
		return true
	}
	idx, err := extractor(tenant, resID, protoBytes)
	if err != nil || idx == nil {
		return false
	}
	for paramKey, allowedVals := range constraints {
		if len(allowedVals) == 0 {
			continue
		}
		allowedCSV := allowedVals[0]
		matched := false
		for _, tok := range idx.Tokens {
			if !strings.EqualFold(tok.SpName, paramKey) {
				continue
			}
			cand := tok.SpValue
			if tok.SpSystem != "" {
				cand = tok.SpSystem + "|" + tok.SpValue
			}
			if auth.TokenValueMatchesConstraint(cand, allowedCSV) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// handleCompartmentSearch handles GET/HEAD /{tenant}/{compartmentType}/{compartmentId}/{resourceType}
// and POST /{tenant}/{compartmentType}/{compartmentId}/{resourceType}/_search
// across all 5 FHIR R4 compartments (Patient, Encounter, Practitioner, RelatedPerson, Device),
// including wildcard multi-type compartment search (/{compartmentType}/{compartmentId}/*).
func (s *Server) handleCompartmentSearch(w http.ResponseWriter, r *http.Request) {
	compType := store.CanonicalCompartmentType(r.PathValue("compartmentType"))
	if compType == "" {
		compType = "Patient"
	}
	compID := cleanID(r.PathValue("compartmentId"))
	if compID == "" {
		compID = cleanID(r.PathValue("patientId"))
	}
	resType := r.PathValue("resourceType")

	if resType == "AuditEvent" && compType == "Patient" {
		q := r.URL.Query()
		q.Set("patient", compID)
		r.URL.RawQuery = q.Encode()
		s.handleSearchAuditEvents(w, r)
		return
	}

	if resType == "*" {
		r.SetPathValue("compartmentType", compType)
		r.SetPathValue("compartmentId", compID)
		s.handleSystemSearch(w, r)
		return
	}

	if _, ok := s.protoRegistry[resType]; !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}

	if compType == "Patient" {
		q := r.URL.Query()
		if strings.EqualFold(resType, "Patient") {
			q.Set("_id", compID)
		} else {
			q.Set("patient", "Patient/"+compID)
		}
		r.URL.RawQuery = q.Encode()
		s.handleSearch(w, r)
		return
	}

	r.SetPathValue("compartmentType", compType)
	r.SetPathValue("compartmentId", compID)
	s.handleSearch(w, r)
}

// handleSearch handles GET /{resourceType}?{params} and POST /{resourceType}/_search — search resources.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")

	q := mergedSearchQuery(r)
	ignoredParams, ok := evaluateSearchPreferHandling(w, r, q)
	if !ok {
		return
	}

	if err := store.ValidateSearchQuery(q); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	params := store.BuildSearchParamsFromQuery(tenant, resType, q)
	if compType := store.CanonicalCompartmentType(r.PathValue("compartmentType")); compType != "" && compType != "Patient" {
		params.CompartmentType = compType
		params.CompartmentID = cleanID(r.PathValue("compartmentId"))
	}
	if err := s.expandTerminologySearchParams(r.Context(), tenant, &params); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx {
		// Enforce SMART scopes on explicit _include target types, _revinclude source types, and _has source types
		for _, inc := range params.Includes {
			if inc.TargetType != "" && inc.TargetType != "*" && !auth.Allows(secCtx, inc.TargetType, auth.ActionRead) && !auth.Allows(secCtx, inc.TargetType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for _include target %s", inc.TargetType))
				return
			}
		}
		for _, rev := range params.RevIncludes {
			if rev.SourceType != "" && rev.SourceType != "*" && !auth.Allows(secCtx, rev.SourceType, auth.ActionRead) && !auth.Allows(secCtx, rev.SourceType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for _revinclude source %s", rev.SourceType))
				return
			}
		}
		for _, hp := range params.Has {
			for cur := &hp; cur != nil; cur = cur.Child {
				if cur.SourceType != "" && !auth.Allows(secCtx, cur.SourceType, auth.ActionRead) && !auth.Allows(secCtx, cur.SourceType, auth.ActionSearch) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for _has source %s", cur.SourceType))
					return
				}
			}
		}
		for _, ch := range params.Chained {
			hops := ch.Hops
			if len(hops) == 0 && ch.TargetType != "" {
				hops = []store.ChainedHop{{RefParam: ch.RefParam, TargetType: ch.TargetType}}
			}
			for _, hop := range hops {
				if hop.TargetType != "" && !auth.Allows(secCtx, hop.TargetType, auth.ActionRead) && !auth.Allows(secCtx, hop.TargetType, auth.ActionSearch) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for chained search target %s", hop.TargetType))
					return
				}
			}
		}
		for _, f := range params.Filters {
			if unauthType := checkFilterExprChainedScopes(secCtx, f); unauthType != "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for chained search target %s", unauthType))
				return
			}
		}
		if len(params.List) > 0 && !auth.Allows(secCtx, "List", auth.ActionRead) && !auth.Allows(secCtx, "List", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for _list cohort search (requires List read/search scope)")
			return
		}

		// Enforce SMART v2 granular sub-resource scope constraints (e.g. patient/Observation.rs?category=laboratory)
		if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionSearch); constrained {
			if params.Tokens == nil {
				params.Tokens = make(map[string]string)
			}
			if params.TokenFilters == nil {
				params.TokenFilters = make(map[string][]string)
			}
			for paramKey, allowedVals := range constraints {
				if len(allowedVals) == 0 {
					continue
				}
				allowedCSV := allowedVals[0]
				if reqVals, exists := q[paramKey]; exists && len(reqVals) > 0 {
					for _, rawReq := range reqVals {
						for reqPart := range strings.SplitSeq(rawReq, ",") {
							if trimmed := strings.TrimSpace(reqPart); trimmed != "" && !auth.TokenValueMatchesConstraint(trimmed, allowedCSV) {
								writeOperationOutcome(w, http.StatusForbidden, "forbidden",
									fmt.Sprintf("insufficient granular SMART v2 scope for %s=%s (allowed: %s)", paramKey, trimmed, allowedCSV))
								return
							}
						}
					}
				} else {
					params.Tokens[paramKey] = allowedCSV
					params.TokenFilters[paramKey] = append(params.TokenFilters[paramKey], allowedCSV)
				}
			}
		}

		// Enforce patient compartment scoping on searches when using a patient-restricted SMART token
		if auth.IsPatientRestricted(secCtx) {
			allowedPatientID := cleanID(secCtx.GetPatientId())
			if strings.EqualFold(resType, "Patient") {
				if params.ID != "" {
					for part := range strings.SplitSeq(params.ID, ",") {
						if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
							writeOperationOutcome(w, http.StatusForbidden, "forbidden",
								fmt.Sprintf("patient-scoped token (%s) cannot search patient %s",
									secCtx.GetPatientId(), trimmed))
							return
						}
					}
				}
				params.ID = allowedPatientID
			} else if store.IsPatientCompartmentResourceType(resType) {
				if params.References == nil {
					params.References = make(map[string]string)
				}
				if params.ReferenceFilters == nil {
					params.ReferenceFilters = make(map[string][]string)
				}
				params.References["patient"] = "Patient/" + allowedPatientID
				params.ReferenceFilters["patient"] = []string{"Patient/" + allowedPatientID}
				if params.References["subject"] != "" {
					params.References["subject"] = "Patient/" + allowedPatientID
					params.ReferenceFilters["subject"] = []string{"Patient/" + allowedPatientID}
				}
			}
		}
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	sr, err := s.store.Search(r.Context(), params)
	if err != nil {
		s.logger.Error("search", "error", err, "type", resType)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "search error")
		return
	}

	if hasSecCtx && len(sr.Includes) > 0 {
		sr.Includes = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Includes)
	}

	s.writeSearchSetBundleWithOpts(w, r, sr, params, ignoredParams...)
}

// handleSystemSearch handles GET /fhir/r4/{tenant}?_type=Patient,Observation&... and POST /fhir/r4/{tenant}/_search
// per FHIR R4 §3.1.1.4.2 (system-level multi-type search).
func (s *Server) handleSystemSearch(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	q := mergedSearchQuery(r)
	ignoredParams, ok := evaluateSearchPreferHandling(w, r, q)
	if !ok {
		return
	}

	if err := store.ValidateSearchQuery(q); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	params := store.BuildSearchParamsFromQuery(tenant, "", q)
	if compType := store.CanonicalCompartmentType(r.PathValue("compartmentType")); compType != "" {
		params.CompartmentType = compType
		params.CompartmentID = cleanID(r.PathValue("compartmentId"))
	}
	if len(params.ResTypes) > 0 {
		seen := make(map[string]bool, len(params.ResTypes))
		deduped := make([]string, 0, len(params.ResTypes))
		for _, rt := range params.ResTypes {
			if _, ok := s.protoRegistry[rt]; !ok && rt != "AuditEvent" {
				writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
					fmt.Sprintf("unknown or unsupported resource type %q in _type parameter", rt))
				return
			}
			if !seen[rt] {
				seen[rt] = true
				deduped = append(deduped, rt)
			}
		}
		params.ResTypes = deduped
	}

	if err := s.expandTerminologySearchParams(r.Context(), tenant, &params); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx {
		if len(params.ResTypes) > 0 {
			for _, rt := range params.ResTypes {
				if !auth.Allows(secCtx, rt, auth.ActionSearch) && !auth.Allows(secCtx, rt, auth.ActionRead) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for system search on %s", rt))
					return
				}
				if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(rt, "Patient") && !store.IsPatientCompartmentResourceType(rt) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot search non-compartment resource %s",
							secCtx.GetPatientId(), rt))
					return
				}
			}
		} else if !auth.Allows(secCtx, "*", auth.ActionSearch) && !auth.Allows(secCtx, "*", auth.ActionRead) {
			var allowedTypes []string
			for _, rt := range fhirutil.AllR4ResourceTypes() {
				if _, ok := s.protoRegistry[rt]; !ok {
					continue
				}
				if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(rt, "Patient") && !store.IsPatientCompartmentResourceType(rt) {
					continue
				}
				if auth.Allows(secCtx, rt, auth.ActionSearch) || auth.Allows(secCtx, rt, auth.ActionRead) {
					allowedTypes = append(allowedTypes, rt)
				}
			}
			if len(allowedTypes) == 0 {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for system search")
				return
			}
			params.ResTypes = allowedTypes
		}

		for _, inc := range params.Includes {
			if inc.TargetType != "" && inc.TargetType != "*" && !auth.Allows(secCtx, inc.TargetType, auth.ActionRead) && !auth.Allows(secCtx, inc.TargetType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for _include target %s", inc.TargetType))
				return
			}
		}
		for _, rev := range params.RevIncludes {
			if rev.SourceType != "" && rev.SourceType != "*" && !auth.Allows(secCtx, rev.SourceType, auth.ActionRead) && !auth.Allows(secCtx, rev.SourceType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for _revinclude source %s", rev.SourceType))
				return
			}
		}
		for _, hp := range params.Has {
			for cur := &hp; cur != nil; cur = cur.Child {
				if cur.SourceType != "" && !auth.Allows(secCtx, cur.SourceType, auth.ActionRead) && !auth.Allows(secCtx, cur.SourceType, auth.ActionSearch) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for _has source %s", cur.SourceType))
					return
				}
			}
		}
		for _, ch := range params.Chained {
			for _, hop := range ch.Hops {
				if hop.TargetType != "" && !auth.Allows(secCtx, hop.TargetType, auth.ActionRead) && !auth.Allows(secCtx, hop.TargetType, auth.ActionSearch) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient scope for chained search target %s", hop.TargetType))
					return
				}
			}
		}
		for _, f := range params.Filters {
			if unauthType := checkFilterExprChainedScopes(secCtx, f); unauthType != "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for chained search target %s", unauthType))
				return
			}
		}
		if len(params.List) > 0 && !auth.Allows(secCtx, "List", auth.ActionRead) && !auth.Allows(secCtx, "List", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for _list cohort search (requires List read/search scope)")
			return
		}

		if auth.IsPatientRestricted(secCtx) {
			allowedPatientID := cleanID(secCtx.GetPatientId())
			for _, refKey := range []string{"patient", "subject"} {
				for _, rawRef := range params.ReferenceFilters[refKey] {
					for part := range strings.SplitSeq(rawRef, ",") {
						if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
							writeOperationOutcome(w, http.StatusForbidden, "forbidden",
								fmt.Sprintf("patient-scoped token (%s) cannot search %s %s",
									secCtx.GetPatientId(), refKey, trimmed))
							return
						}
					}
				}
			}
		}
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	sr, err := s.store.Search(r.Context(), params)
	if err != nil {
		s.logger.Error("system search", "error", err, "types", params.ResTypes)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "search error")
		return
	}

	if hasSecCtx {
		if len(sr.Matches) > 0 {
			before := len(sr.Matches)
			sr.Matches = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Matches)
			if removed := before - len(sr.Matches); removed > 0 {
				sr.Total = max(len(sr.Matches), sr.Total-removed)
			}
		}
		if len(sr.Includes) > 0 {
			sr.Includes = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Includes)
		}
	}

	s.writeSearchSetBundleWithOpts(w, r, sr, params, ignoredParams...)
}

func evaluateSearchPreferHandling(w http.ResponseWriter, r *http.Request, q url.Values) ([]string, bool) {
	if r == nil {
		return nil, true
	}
	var handling string
	for _, rawPrefer := range r.Header.Values("Prefer") {
		for part := range strings.SplitSeq(rawPrefer, ",") {
			for sub := range strings.SplitSeq(part, ";") {
				kv := strings.SplitN(strings.TrimSpace(sub), "=", 2)
				if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "handling") {
					handling = strings.ToLower(strings.Trim(strings.TrimSpace(kv[1]), `"`))
				}
			}
		}
	}
	if handling != "strict" && handling != "lenient" {
		return nil, true
	}
	var unknownKeys []string
	for k := range q {
		if !store.IsKnownSearchParam(k) {
			unknownKeys = append(unknownKeys, k)
		}
	}
	sort.Strings(unknownKeys)
	if handling == "strict" {
		w.Header().Set("Preference-Applied", "handling=strict")
		if len(unknownKeys) > 0 {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, "not-supported",
				fmt.Sprintf("unknown or unsupported search parameter(s): %s", strings.Join(unknownKeys, ", ")))
			return nil, false
		}
		return nil, true
	}
	w.Header().Set("Preference-Applied", "handling=lenient")
	for _, k := range unknownKeys {
		delete(q, k)
	}
	return unknownKeys, true
}

func (s *Server) resourceAllowedByGranularScope(secCtx *auth.SecurityContext, tenant, resType, resID string, protoBytes []byte) bool {
	if secCtx == nil {
		return true
	}
	if auth.Allows(secCtx, resType, auth.ActionRead) {
		constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionRead)
		if !constrained || s.resourceSatisfiesScopeConstraints(tenant, resType, resID, protoBytes, constraints) {
			return true
		}
	}
	if auth.Allows(secCtx, resType, auth.ActionSearch) {
		constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionSearch)
		if !constrained || s.resourceSatisfiesScopeConstraints(tenant, resType, resID, protoBytes, constraints) {
			return true
		}
	}
	return false
}

func (s *Server) filterAuthorizedIncludes(r *http.Request, tenant string, secCtx *auth.SecurityContext, includes []store.SearchResult) []store.SearchResult {
	if secCtx == nil || len(includes) == 0 {
		return includes
	}
	patientRestricted := auth.IsPatientRestricted(secCtx)
	allowedPatientID := cleanID(secCtx.GetPatientId())
	filtered := make([]store.SearchResult, 0, len(includes))

	for _, inc := range includes {
		if !s.resourceAllowedByGranularScope(secCtx, tenant, inc.ResType, inc.ResID, inc.ResourceProto) {
			continue
		}
		if patientRestricted {
			if strings.EqualFold(inc.ResType, "Patient") {
				if cleanID(inc.ResID) != allowedPatientID {
					continue
				}
			} else if store.IsPatientCompartmentResourceType(inc.ResType) {
				if extractor, ok := s.extractors[inc.ResType]; ok && len(inc.ResourceProto) > 0 {
					idx, err := extractor(tenant, inc.ResID, inc.ResourceProto)
					if err != nil || !store.IndexesBelongToPatientCompartment(inc.ResType, inc.ResID, idx, allowedPatientID) {
						if inc.ResType == "Provenance" && s.store != nil {
							belongs, bErr := s.store.BelongsToPatientCompartment(r.Context(), tenant, inc.ResType, inc.ResID, allowedPatientID)
							if bErr != nil || !belongs {
								continue
							}
						} else {
							continue
						}
					}
				} else if s.store != nil {
					belongs, err := s.store.BelongsToPatientCompartment(r.Context(), tenant, inc.ResType, inc.ResID, allowedPatientID)
					if err != nil || !belongs {
						continue
					}
				}
			}
		}
		filtered = append(filtered, inc)
	}
	return filtered
}

func (s *Server) writeSearchSetBundleWithOpts(w http.ResponseWriter, r *http.Request, sr *store.SearchResults, params store.SearchParams, ignoredParams ...string) {
	needsProjection := (params.Summary != "" && params.Summary != "false" && params.Summary != "count") || len(params.Elements) > 0
	if okProto, protoCT := wantsProtoResponse(r); okProto && !needsProjection && len(ignoredParams) == 0 {
		var links []map[string]string
		if r != nil {
			links = s.buildSearchBundleLinks(r, sr, params)
		}
		if protoBundleBytes, err := s.buildProtoSearchSetBundle(sr, params, links); err == nil {
			w.Header().Set("Content-Type", protoCT)
			w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
			w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
			w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
			w.WriteHeader(http.StatusOK)
			if r == nil || r.Method != http.MethodHead {
				_, _ = w.Write(protoBundleBytes)
			}
			return
		}
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
	}

	if params.TotalMode != "none" || params.Summary == "count" {
		bundle["total"] = sr.Total
	}

	if r != nil {
		bundle["link"] = s.buildSearchBundleLinks(r, sr, params)
	}

	if params.Summary != "count" {
		entries := make([]any, 0, len(sr.Matches)+len(sr.Includes)+1)

		// 1. Primary search matches
		for _, res := range sr.Matches {
			resource, err := s.protoToFHIRMapWithMeta(res.ResType, res.ResourceProto, res.ResVersion, res.LastUpdated)
			if err != nil {
				s.logger.Error("proto to map in search", "error", err, "type", res.ResType, "id", res.ResID)
				continue
			}
			if needsProjection {
				resource = applySummaryOrElements(resource, params.Summary, params.Elements)
			}

			entries = append(entries, map[string]any{
				"fullUrl":  s.bundleEntryFullURL(r, params.TenantID, res.ResType, res.ResID),
				"resource": resource,
				"search": map[string]any{
					"mode": "match",
				},
			})
		}

		// 2. Included resources (_include, _revinclude, and $everything compartment resources)
		for _, inc := range sr.Includes {
			resource, err := s.protoToFHIRMapWithMeta(inc.ResType, inc.ResourceProto, inc.ResVersion, inc.LastUpdated)
			if err != nil {
				s.logger.Error("proto to map for included resource", "error", err, "type", inc.ResType, "id", inc.ResID)
				continue
			}
			if needsProjection && params.ResType == "$everything" {
				resource = applySummaryOrElements(resource, params.Summary, params.Elements)
			}

			entries = append(entries, map[string]any{
				"fullUrl":  s.bundleEntryFullURL(r, params.TenantID, inc.ResType, inc.ResID),
				"resource": resource,
				"search": map[string]any{
					"mode": "include",
				},
			})
		}

		// 3. Optional search outcome warning entry (e.g. Prefer: handling=lenient ignored parameters)
		if len(ignoredParams) > 0 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "OperationOutcome",
					"issue": []any{
						map[string]any{
							"severity":    "warning",
							"code":        "not-supported",
							"diagnostics": fmt.Sprintf("ignored unsupported search parameter(s): %s", strings.Join(ignoredParams, ", ")),
						},
					},
				},
				"search": map[string]any{
					"mode": "outcome",
				},
			})
		}

		bundle["entry"] = entries
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

func (s *Server) bundleEntryFullURL(r *http.Request, tenant, resType, resID string) string {
	if r != nil {
		if base := strings.TrimRight(requestBaseURL(r), "/"); base != "" {
			if rc, ok := tenantRouteFromContext(r.Context()); ok && rc.flatMode {
				return fmt.Sprintf("%s/fhir/r4/%s/%s", base, resType, resID)
			}
			if tenant != "" {
				return fmt.Sprintf("%s/fhir/r4/%s/%s/%s", base, tenant, resType, resID)
			}
			return fmt.Sprintf("%s/fhir/r4/%s/%s", base, resType, resID)
		}
	}
	return fmt.Sprintf("urn:fhir:%s:%s", resType, resID)
}

func (s *Server) buildSearchBundleLinks(r *http.Request, sr *store.SearchResults, params store.SearchParams) []map[string]string {
	basePath := strings.TrimSuffix(s.externalRequestPath(r), "/_search")
	baseURL := requestBaseURL(r) + basePath
	q := mergedSearchQuery(r)

	makeURL := func(vals url.Values) string {
		enc := vals.Encode()
		if enc == "" {
			return baseURL
		}
		return baseURL + "?" + enc
	}

	links := []map[string]string{
		{
			"relation": "self",
			"url":      makeURL(q),
		},
	}

	if params.Summary == "count" {
		return links
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	offset := max(params.Offset, 0)

	pageItems := len(sr.Matches)
	if params.ResType == "$everything" {
		pageItems = len(sr.Matches) + len(sr.Includes)
	}

	if pageItems > 0 && (params.TotalMode == "none" && pageItems == count || offset+pageItems < sr.Total) {
		nextQ := cloneURLValues(q)
		nextQ.Set("_count", strconv.Itoa(count))
		nextQ.Set("_offset", strconv.Itoa(offset+count))
		links = append(links, map[string]string{
			"relation": "next",
			"url":      makeURL(nextQ),
		})
	}

	if offset > 0 {
		prevQ := cloneURLValues(q)
		prevQ.Set("_count", strconv.Itoa(count))
		prevQ.Set("_offset", strconv.Itoa(max(0, offset-count)))
		links = append(links, map[string]string{
			"relation": "previous",
			"url":      makeURL(prevQ),
		})
	}

	return links
}

func cloneURLValues(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

var fhirSummaryElements = map[string]bool{
	"resourceType":              true,
	"id":                        true,
	"meta":                      true,
	"identifier":                true,
	"active":                    true,
	"name":                      true,
	"telecom":                   true,
	"gender":                    true,
	"birthDate":                 true,
	"deceasedBoolean":           true,
	"deceasedDateTime":          true,
	"address":                   true,
	"managingOrganization":      true,
	"link":                      true,
	"status":                    true,
	"category":                  true,
	"code":                      true,
	"subject":                   true,
	"patient":                   true,
	"encounter":                 true,
	"effectiveDateTime":         true,
	"effectivePeriod":           true,
	"effectiveInstant":          true,
	"issued":                    true,
	"performer":                 true,
	"valueQuantity":             true,
	"valueCodeableConcept":      true,
	"valueString":               true,
	"valueBoolean":              true,
	"valueInteger":              true,
	"clinicalStatus":            true,
	"verificationStatus":        true,
	"onsetDateTime":             true,
	"recordedDate":              true,
	"class":                     true,
	"type":                      true,
	"period":                    true,
	"serviceProvider":           true,
	"medicationCodeableConcept": true,
	"medicationReference":       true,
	"authoredOn":                true,
	"requester":                 true,
	"vaccineCode":               true,
	"occurrenceDateTime":        true,
}

func checkFilterExprChainedScopes(secCtx *auth.SecurityContext, expr store.FilterExpr) string {
	switch expr.Kind {
	case "and", "or", "not":
		for _, child := range expr.Children {
			if t := checkFilterExprChainedScopes(secCtx, child); t != "" {
				return t
			}
		}
	case "param":
		if strings.Contains(expr.Param, ".") {
			if ch, ok := store.ParseChainedParam(expr.Param, expr.Value); ok {
				for _, hop := range ch.Hops {
					if hop.TargetType != "" && !auth.Allows(secCtx, hop.TargetType, auth.ActionRead) && !auth.Allows(secCtx, hop.TargetType, auth.ActionSearch) {
						return hop.TargetType
					}
				}
			}
		}
	}
	return ""
}

func applySummaryOrElements(resource map[string]any, summary string, elements []string) map[string]any {
	if resource == nil {
		return nil
	}
	out := make(map[string]any, len(resource))

	switch {
	case len(elements) > 0:
		resType, _ := resource["resourceType"].(string)
		keep := map[string]bool{
			"resourceType": true,
			"id":           true,
			"meta":         true,
		}
		var prefixes []string
		hasMatchedForType := false
		hasUnqualified := false
		for _, el := range elements {
			if idx := strings.IndexByte(el, '.'); idx != -1 {
				rt := strings.TrimSpace(el[:idx])
				field := strings.TrimSpace(el[idx+1:])
				if strings.EqualFold(rt, resType) && field != "" {
					keep[field] = true
					prefixes = append(prefixes, field)
					hasMatchedForType = true
				}
			} else {
				keep[el] = true
				prefixes = append(prefixes, el)
				hasUnqualified = true
			}
		}
		if !hasUnqualified && !hasMatchedForType {
			return resource
		}
		for k, v := range resource {
			if keep[k] {
				out[k] = v
				continue
			}
			for _, p := range prefixes {
				if strings.HasPrefix(k, p) && len(k) > len(p) && k[len(p)] >= 'A' && k[len(p)] <= 'Z' {
					out[k] = v
					break
				}
			}
		}
		addSubsettedTag(out)
		return out

	case summary == "text":
		for _, k := range []string{"resourceType", "id", "meta", "text", "status"} {
			if v, ok := resource[k]; ok {
				out[k] = v
			}
		}
		addSubsettedTag(out)
		return out

	case summary == "data":
		for k, v := range resource {
			if k == "text" {
				continue
			}
			out[k] = v
		}
		addSubsettedTag(out)
		return out

	case summary == "true":
		for k, v := range resource {
			if fhirSummaryElements[k] {
				out[k] = v
			}
		}
		addSubsettedTag(out)
		return out

	default:
		return resource
	}
}

func addSubsettedTag(resource map[string]any) {
	meta, _ := resource["meta"].(map[string]any)
	if meta == nil {
		meta = make(map[string]any)
		resource["meta"] = meta
	}
	tags, _ := meta["tag"].([]any)
	for _, t := range tags {
		if tm, ok := t.(map[string]any); ok && tm["code"] == "SUBSETTED" {
			return
		}
	}
	tags = append(tags, map[string]any{
		"system":  "http://terminology.hl7.org/CodeSystem/v3-ObservationValue",
		"code":    "SUBSETTED",
		"display": "Resource encoded in summary mode",
	})
	meta["tag"] = tags
}
