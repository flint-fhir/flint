package server

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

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
