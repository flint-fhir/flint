package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/store"
)

// resolveCodeSystemFull finds a CodeSystem from inline, tx-resource, store, IG, or built-ins,
// enforces check/force version constraints, applies supplements, and returns rich metadata & concepts.
func (s *Server) resolveCodeSystemFull(ctx context.Context, tenant, csID, csURL string, inlineCS map[string]any) (txCodeSystemMeta, []terminologyConcept, *txEvalError) {
	ec := txEvalContextFrom(ctx)
	baseURL, reqVersion := canonicalSplit(csURL)

	// Apply force-system-version / system-version overrides
	if ec != nil && baseURL != "" {
		if fv := ec.ForceSystemVersion[baseURL]; fv != "" {
			reqVersion = fv
		} else if reqVersion == "" && ec.SystemVersion[baseURL] != "" {
			reqVersion = ec.SystemVersion[baseURL]
		}
	}

	var csMap map[string]any
	systemKnownOtherVer := false
	if inlineCS != nil && inlineCS["resourceType"] == "CodeSystem" {
		csMap = inlineCS
	}

	// Map well-known ID aliases whenever an explicit instance ID is given
	if csID != "" {
		builtInByID := map[string]string{
			"administrative-gender":       "http://hl7.org/fhir/administrative-gender",
			"loinc":                       "http://loinc.org",
			"snomed-ct":                   "http://snomed.info/sct",
			"sct":                         "http://snomed.info/sct",
			"snomed":                      "http://snomed.info/sct",
			"rxnorm":                      "http://www.nlm.nih.gov/research/umls/rxnorm",
			"observation-status":          "http://hl7.org/fhir/observation-status",
			"publication-status":          "http://hl7.org/fhir/publication-status",
			"condition-clinical":          "http://terminology.hl7.org/CodeSystem/condition-clinical",
			"allergyintolerance-clinical": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical",
			"observation-category":        "http://terminology.hl7.org/CodeSystem/observation-category",
		}
		if bURL, ok := builtInByID[strings.ToLower(strings.TrimSpace(csID))]; ok {
			baseURL = bURL
		}
	}

	// Search request-scoped tx-resources
	if csMap == nil && ec != nil && len(ec.TxResources) > 0 {
		csMap = findCodeSystemInList(ec.TxResources, csID, baseURL, reqVersion)
		if csMap == nil && reqVersion != "" && baseURL != "" {
			if findCodeSystemInList(ec.TxResources, csID, baseURL, "") != nil {
				systemKnownOtherVer = true
			}
		}
	}

	// Search tenant store by explicit instance ID first
	if csMap == nil && csID != "" && s.store != nil {
		if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "CodeSystem", csID); err == nil {
			if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil {
				csMap = m
			}
		}
	}
	// Search IG repository (by instance ID first when csID is set)
	if csMap == nil && csID != "" {
		if igCS := s.lookupIGCodeSystem(csID, ""); igCS != nil {
			csMap = igCS
		}
	}
	if csMap == nil && baseURL != "" && s.store != nil {
		csMap = s.searchCodeSystemInStore(ctx, tenant, baseURL, reqVersion)
		if csMap == nil && reqVersion != "" {
			if s.searchCodeSystemInStore(ctx, tenant, baseURL, "") != nil {
				systemKnownOtherVer = true
			}
		}
	}

	// Search IG repository by canonical URL
	if csMap == nil && csURL != "" {
		if igCS := s.lookupIGCodeSystem("", csURL); igCS != nil {
			igVer := strField(igCS, "version")
			if reqVersion == "" || igVer == reqVersion {
				csMap = igCS
			} else {
				systemKnownOtherVer = true
			}
		}
	}

	if csMap != nil {
		meta, concepts := parseCodeSystemMap(csMap, baseURL)
		// Validate check-system-version if specified
		if ec != nil && meta.URL != "" {
			if chkVer := ec.CheckSystemVersion[meta.URL]; chkVer != "" && meta.Version != "" && meta.Version != chkVer {
				return txCodeSystemMeta{}, nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "invalid",
					TxIssueType: "version-error",
					MessageID:   "MSG_VERSION_NO_MATCH",
					Message:     fmt.Sprintf("CodeSystem %s version %q does not match required check-system-version %q", meta.URL, meta.Version, chkVer),
				}
			}
		}
		// If a specific CodeSystem version was requested and the resolved map doesn't match
		if reqVersion != "" && meta.Version != "" && meta.Version != reqVersion {
			return txCodeSystemMeta{}, nil, &txEvalError{
				HTTPStatus:  http.StatusNotFound,
				IssueCode:   "not-found",
				TxIssueType: "not-found",
				MessageID:   "UNKNOWN_CODESYSTEM_VERSION",
				Message:     fmt.Sprintf("A definition for CodeSystem '%s' version '%s' could not be found", firstNonEmpty(meta.URL, baseURL), reqVersion),
			}
		}
		// Apply any requested CodeSystem supplements
		if ec != nil && meta.URL != "" && meta.Content != "supplement" && len(ec.RequestedSupplements) > 0 {
			var suppErr *txEvalError
			concepts, suppErr = s.applyCodeSystemSupplements(ctx, ec, meta, concepts)
			if suppErr != nil {
				return txCodeSystemMeta{}, nil, suppErr
			}
		}
		if ec != nil && meta.URL != "" {
			ec.recordUsedCodeSystem(meta.canonical())
			ec.recordDeclaredProps(meta.DeclaredProps)
			ec.recordStatusWarnings(meta.canonical(), meta.Status, meta.StandardsStatus, meta.Experimental)
			if meta.Content == "fragment" {
				ec.UsedFragments = appendUniqueString(ec.UsedFragments, meta.canonical())
			}
		}
		return meta, concepts, nil
	}

	if csDef, ok := builtInCodeSystems[baseURL]; ok {
		ver := firstNonEmpty(reqVersion, "4.0.1")
		meta := txCodeSystemMeta{
			URL:     csDef.URL,
			Version: ver,
			Name:    csDef.Name,
			Status:  "active",
			Content: "complete",
		}
		if ec != nil {
			ec.recordUsedCodeSystem(meta.canonical())
		}
		return meta, csDef.Concepts, nil
	}

	if reqVersion != "" && baseURL != "" && systemKnownOtherVer {
		return txCodeSystemMeta{}, nil, &txEvalError{
			HTTPStatus:  http.StatusNotFound,
			IssueCode:   "not-found",
			TxIssueType: "not-found",
			MessageID:   "UNKNOWN_CODESYSTEM_VERSION",
			Message:     fmt.Sprintf("A definition for CodeSystem '%s' version '%s' could not be found", baseURL, reqVersion),
		}
	}

	return txCodeSystemMeta{}, nil, &txEvalError{
		HTTPStatus:  http.StatusNotFound,
		IssueCode:   "not-found",
		TxIssueType: "not-found",
		MessageID:   "UNKNOWN_CODESYSTEM",
		Message:     fmt.Sprintf("A definition for CodeSystem '%s' could not be found, so the code cannot be validated", firstNonEmpty(csURL, csID)),
	}
}

func findCodeSystemInList(list []map[string]any, csID, baseURL, reqVersion string) map[string]any {
	var bestNoVer map[string]any
	for _, res := range list {
		if res == nil || res["resourceType"] != "CodeSystem" {
			continue
		}
		content := strings.ToLower(strField(res, "content"))
		rURL := strField(res, "url")
		rID := strField(res, "id")
		rVer := strField(res, "version")

		if content == "supplement" && csID == "" {
			continue
		}
		if csID != "" && rID == csID && baseURL == "" {
			return res
		}
		if baseURL != "" && rURL == baseURL {
			if reqVersion != "" {
				if rVer == reqVersion {
					return res
				}
				continue
			}
			bestNoVer = res
		}
	}
	return bestNoVer
}

func (s *Server) searchCodeSystemInStore(ctx context.Context, tenant, baseURL, reqVersion string) map[string]any {
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "CodeSystem",
		URIs:     map[string]string{"url": baseURL},
		Count:    20,
	})
	if err != nil || len(sr.Matches) == 0 {
		sr, err = s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "CodeSystem",
			Tokens:   map[string]string{"url": baseURL},
			Count:    20,
		})
	}
	if err != nil || len(sr.Matches) == 0 {
		return nil
	}
	var fallback map[string]any
	for _, res := range sr.Matches {
		m, convErr := s.protoToFHIRMapWithMeta("CodeSystem", res.ResourceProto, res.ResVersion, res.LastUpdated)
		if convErr != nil {
			continue
		}
		if strings.EqualFold(strField(m, "content"), "supplement") {
			continue
		}
		mv := strField(m, "version")
		if reqVersion != "" {
			if mv == reqVersion {
				return m
			}
			continue
		}
		if fallback == nil {
			fallback = m
		}
	}
	return fallback
}

func (s *Server) applyCodeSystemSupplements(ctx context.Context, ec *txEvalContext, baseMeta txCodeSystemMeta, baseConcepts []terminologyConcept) ([]terminologyConcept, *txEvalError) {
	out := make([]terminologyConcept, len(baseConcepts))
	copy(out, baseConcepts)
	idxByCode := make(map[string]int, len(out))
	for i, c := range out {
		key := c.Code
		if !baseMeta.isCaseSensitive() {
			key = strings.ToLower(key)
		}
		idxByCode[key] = i
	}

	findSupplementResource := func(canonRef string) map[string]any {
		reqURL, reqVer := canonicalSplit(canonRef)
		var fallback map[string]any
		for _, res := range ec.TxResources {
			if res == nil || res["resourceType"] != "CodeSystem" {
				continue
			}
			if !strings.EqualFold(strField(res, "content"), "supplement") {
				continue
			}
			rURL := strField(res, "url")
			rVer := strField(res, "version")
			if rURL != reqURL {
				continue
			}
			if reqVer != "" {
				if rVer == reqVer {
					return res
				}
				continue
			}
			fallback = res
		}
		if fallback != nil {
			return fallback
		}
		if s.store != nil && reqURL != "" {
			sr, err := s.store.Search(ctx, store.SearchParams{TenantID: "default", ResType: "CodeSystem", URIs: map[string]string{"url": reqURL}, Count: 10})
			if err == nil {
				for _, match := range sr.Matches {
					if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", match.ResourceProto, match.ResVersion, match.LastUpdated); mErr == nil {
						if strings.EqualFold(strField(m, "content"), "supplement") && (reqVer == "" || strField(m, "version") == reqVer) {
							return m
						}
					}
				}
			}
		}
		return nil
	}

	applied := make(map[string]bool)
	for _, reqSupp := range ec.RequestedSupplements {
		res := findSupplementResource(reqSupp)
		if res == nil {
			return nil, &txEvalError{
				HTTPStatus:  http.StatusNotFound,
				IssueCode:   "not-found",
				TxIssueType: "not-found",
				MessageID:   "VALUESET_SUPPLEMENT_MISSING",
				Message:     fmt.Sprintf("Required supplement not found: %s", reqSupp),
			}
		}
		suppTargetURL, suppTargetVer := canonicalSplit(strField(res, "supplements"))
		if suppTargetURL != baseMeta.URL {
			continue
		}
		if suppTargetVer != "" && baseMeta.Version != "" && suppTargetVer != baseMeta.Version {
			continue
		}
		suppMeta, suppConcepts := parseCodeSystemMap(res, baseMeta.URL)
		suppCanon := suppMeta.canonical()
		if applied[suppCanon] {
			continue
		}
		applied[suppCanon] = true
		ec.UsedSupplements = appendUniqueString(ec.UsedSupplements, suppCanon)
		ec.recordDeclaredProps(suppMeta.DeclaredProps)
		for _, sc := range suppConcepts {
			key := sc.Code
			if !baseMeta.isCaseSensitive() {
				key = strings.ToLower(key)
			}
			i, exists := idxByCode[key]
			if !exists {
				continue
			}
			if sc.Display != "" && out[i].Display == "" {
				out[i].Display = sc.Display
			}
			if len(sc.Designations) > 0 {
				for _, sd := range sc.Designations {
					sdCopy := sd
					sdCopy.Source = suppCanon
					out[i].Designations = append(out[i].Designations, sdCopy)
				}
			}
			if len(sc.Extensions) > 0 {
				for _, se := range sc.Extensions {
					sURL := strField(se, "url")
					replaced := false
					for idx, existing := range out[i].Extensions {
						if strField(existing, "url") == sURL {
							out[i].Extensions[idx] = se
							replaced = true
							break
						}
					}
					if !replaced {
						out[i].Extensions = append(out[i].Extensions, se)
					}
				}
			}
			if len(sc.TypedProps) > 0 {
				for _, stp := range sc.TypedProps {
					replaced := false
					for idx, etp := range out[i].TypedProps {
						if strings.EqualFold(etp.Code, stp.Code) && (stp.Code == "order" || stp.Code == "label" || stp.Code == "weight") {
							out[i].TypedProps[idx] = stp
							replaced = true
							break
						}
					}
					if !replaced {
						out[i].TypedProps = append(out[i].TypedProps, stp)
					}
				}
				if out[i].Properties == nil {
					out[i].Properties = make(map[string]string)
				}
				for k, v := range sc.Properties {
					out[i].Properties[k] = v
				}
			}
		}
	}
	return out, nil
}
