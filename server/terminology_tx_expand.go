package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/txclient"
	"github.com/flint-fhir/flint/store"
)

// resolveValueSetMeta resolves ValueSet resource map and metadata from inline, #contained, tx-resource, store, or IG.
func (s *Server) resolveValueSetMeta(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any) (map[string]any, txValueSetMeta, string, *txEvalError) {
	ec := txEvalContextFrom(ctx)
	trimmedURL := strings.TrimSpace(vsURL)

	// 1. Contained ValueSet reference (#id)
	if strings.HasPrefix(trimmedURL, "#") && ec != nil {
		refID := strings.TrimPrefix(trimmedURL, "#")
		if cm, ok := ec.ContainedVS[refID]; ok {
			return cm, extractValueSetMeta(cm, trimmedURL), trimmedURL, nil
		}
		return nil, txValueSetMeta{}, trimmedURL, &txEvalError{
			HTTPStatus:  http.StatusNotFound,
			IssueCode:   "not-found",
			TxIssueType: "not-found",
			MessageID:   "VALUESET_NOT_FOUND",
			Message:     fmt.Sprintf("Contained ValueSet %q not found", trimmedURL),
		}
	}

	// 2. Explicit inline ValueSet
	if inlineVS != nil {
		return inlineVS, extractValueSetMeta(inlineVS, trimmedURL), trimmedURL, nil
	}

	baseURL, reqVersion := canonicalSplit(trimmedURL)
	if reqVersion == "" && ec != nil {
		if ec.ValueSetVersion != "" {
			reqVersion = ec.ValueSetVersion
		} else if dv := ec.DefaultValueSetVersion[baseURL]; dv != "" {
			reqVersion = dv
		}
	}

	// 3. Request-scoped tx-resources
	if ec != nil && len(ec.TxResources) > 0 {
		if m := findValueSetInList(ec.TxResources, vsID, baseURL, reqVersion); m != nil {
			meta := extractValueSetMeta(m, firstNonEmpty(baseURL, trimmedURL))
			return m, meta, meta.canonical(), nil
		}
	}

	// 4. Tenant store by ID
	if vsID != "" && s.store != nil {
		rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "ValueSet", vsID)
		if err == nil {
			if m, mErr := s.protoToFHIRMapWithMeta("ValueSet", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil {
				meta := extractValueSetMeta(m, trimmedURL)
				return m, meta, firstNonEmpty(meta.canonical(), trimmedURL), nil
			}
		} else if igVS := s.lookupIGValueSet(vsID, vsURL); igVS != nil {
			meta := extractValueSetMeta(igVS, trimmedURL)
			return igVS, meta, firstNonEmpty(meta.canonical(), trimmedURL), nil
		} else {
			for _, candURL := range []string{"http://hl7.org/fhir/ValueSet/" + vsID, "http://hl7.org/fhir/us/core/ValueSet/" + vsID} {
				if _, ok := builtInValueSetToCodeSystem[candURL]; ok {
					return nil, txValueSetMeta{URL: candURL, Status: "active"}, candURL, nil
				}
			}
			if trimmedURL == "" {
				return nil, txValueSetMeta{}, "", &txEvalError{
					HTTPStatus:  http.StatusNotFound,
					IssueCode:   "not-found",
					TxIssueType: "not-found",
					Message:     err.Error(),
				}
			}
		}
	}

	// 5. Tenant store by canonical URL (+ version)
	if baseURL != "" && s.store != nil {
		sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "ValueSet",
			URIs:     map[string]string{"url": baseURL},
			Count:    20,
		})
		if err != nil || len(sr.Matches) == 0 {
			sr, err = s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  "ValueSet",
				Tokens:   map[string]string{"url": baseURL},
				Count:    20,
			})
		}
		if err == nil && len(sr.Matches) > 0 {
			for _, res := range sr.Matches {
				if m, convErr := s.protoToFHIRMapWithMeta("ValueSet", res.ResourceProto, res.ResVersion, res.LastUpdated); convErr == nil {
					mv := strField(m, "version")
					if reqVersion == "" || mv == reqVersion {
						meta := extractValueSetMeta(m, baseURL)
						return m, meta, firstNonEmpty(meta.canonical(), trimmedURL), nil
					}
				}
			}
		}
	}

	// 6. IG package ValueSets
	if igVS := s.lookupIGValueSet(vsID, vsURL); igVS != nil {
		igVer := strField(igVS, "version")
		if reqVersion == "" || igVer == reqVersion {
			meta := extractValueSetMeta(igVS, baseURL)
			return igVS, meta, firstNonEmpty(meta.canonical(), trimmedURL), nil
		}
	}

	// 7. Built-in ValueSets
	if _, ok := builtInValueSetToCodeSystem[baseURL]; ok {
		return nil, txValueSetMeta{URL: baseURL, Version: reqVersion, Status: "active"}, trimmedURL, nil
	}
	if _, ok := builtInCodeSystems[baseURL]; ok {
		return nil, txValueSetMeta{URL: baseURL, Version: reqVersion, Status: "active"}, trimmedURL, nil
	}

	missingRef := firstNonEmpty(trimmedURL, vsID)
	if reqVersion != "" && baseURL != "" && !strings.Contains(missingRef, "|") {
		missingRef = baseURL + "|" + reqVersion
	}
	return nil, txValueSetMeta{}, missingRef, nil
}

func findValueSetInList(list []map[string]any, vsID, baseURL, reqVersion string) map[string]any {
	var fallback map[string]any
	for _, res := range list {
		if res == nil || res["resourceType"] != "ValueSet" {
			continue
		}
		rURL := strField(res, "url")
		rID := strField(res, "id")
		rVer := strField(res, "version")
		if vsID != "" && rID == vsID && baseURL == "" {
			return res
		}
		if baseURL != "" && rURL == baseURL {
			if reqVersion != "" {
				if rVer == reqVersion {
					return res
				}
				continue
			}
			fallback = res
		}
	}
	return fallback
}

func extractValueSetMeta(vsMap map[string]any, fallbackURL string) txValueSetMeta {
	meta := txValueSetMeta{
		ID:              strField(vsMap, "id"),
		URL:             firstNonEmpty(strField(vsMap, "url"), fallbackURL),
		Version:         strField(vsMap, "version"),
		Name:            strField(vsMap, "name"),
		Title:           strField(vsMap, "title"),
		Status:          strField(vsMap, "status"),
		StandardsStatus: extractStandardsStatusExt(vsMap),
		Date:            strField(vsMap, "date"),
		Publisher:       strField(vsMap, "publisher"),
	}
	if exp, ok := vsMap["experimental"].(bool); ok {
		meta.Experimental = &exp
	}
	if exts, ok := vsMap["extension"].([]any); ok {
		meta.Extensions = exts
	}
	if c, ok := vsMap["compose"].(map[string]any); ok {
		meta.Compose = c
	}
	if ct, ok := vsMap["contained"].([]any); ok {
		meta.Contained = ct
	}
	return meta
}

func collectContainedValueSets(vsMap map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any)
	rawContained, _ := vsMap["contained"].([]any)
	for _, rc := range rawContained {
		cm, ok := rc.(map[string]any)
		if !ok {
			continue
		}
		if cm["resourceType"] == "ValueSet" {
			if id := strField(cm, "id"); id != "" {
				out[id] = cm
			}
		}
	}
	return out
}

// evaluateValueSetFull resolves a ValueSet including tx-resource, contained, filters, excludes, and cycle checks.
func (s *Server) evaluateValueSetFull(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any, depth int, allowFederation bool) (txValueSetMeta, []terminologyConcept, *txEvalError) {
	if depth > 10 {
		return txValueSetMeta{}, nil, &txEvalError{
			HTTPStatus:  http.StatusUnprocessableEntity,
			IssueCode:   "processing",
			TxIssueType: "vs-invalid",
			MessageID:   "VALUESET_CIRCULAR_REFERENCE",
			Message:     "ValueSet circular reference detected (nesting depth exceeded)",
		}
	}

	ec := txEvalContextFrom(ctx)
	if ec == nil {
		ec = &txEvalContext{
			ContainedVS: make(map[string]map[string]any),
			VisitedVS:   make(map[string]bool),
		}
		ctx = withTxEvalContext(ctx, ec)
	}

	cycleKey := firstNonEmpty(strings.TrimSpace(vsURL), vsID)
	if cycleKey != "" && ec.VisitedVS[cycleKey] {
		return txValueSetMeta{}, nil, &txEvalError{
			HTTPStatus:  http.StatusUnprocessableEntity,
			IssueCode:   "processing",
			TxIssueType: "vs-invalid",
			MessageID:   "VALUESET_CIRCULAR_REFERENCE",
			Message:     fmt.Sprintf("The value set %q has a circular reference to itself", cycleKey),
		}
	}
	if cycleKey != "" {
		ec.VisitedVS[cycleKey] = true
		defer func() { delete(ec.VisitedVS, cycleKey) }()
	}

	vsMap, meta, resolvedCanon, evalErr := s.resolveValueSetMeta(ctx, tenant, vsID, vsURL, inlineVS)
	if evalErr != nil {
		return txValueSetMeta{}, nil, evalErr
	}

	if vsMap != nil {
		if depth > 0 && meta.canonical() != "" && !strings.HasPrefix(strings.TrimSpace(vsURL), "#") {
			ec.recordUsedValueSet(meta.canonical())
		}
		if meta.canonical() != "" && !strings.HasPrefix(strings.TrimSpace(vsURL), "#") {
			ec.recordStatusWarnings(meta.canonical(), "", meta.StandardsStatus, meta.Experimental)
		}
		if rawVSExt, ok := vsMap["extension"].([]any); ok {
			prevSupps := ec.RequestedSupplements
			var addedSupps []string
			for _, re := range rawVSExt {
				em, ok := re.(map[string]any)
				if !ok {
					continue
				}
				if strField(em, "url") == "http://hl7.org/fhir/StructureDefinition/valueset-supplement" {
					if sc := firstNonEmpty(strField(em, "valueCanonical"), strField(em, "valueUri")); sc != "" {
						addedSupps = append(addedSupps, sc)
					}
				}
			}
			if len(addedSupps) > 0 {
				nextSupps := make([]string, len(prevSupps), len(prevSupps)+len(addedSupps))
				copy(nextSupps, prevSupps)
				for _, sc := range addedSupps {
					nextSupps = appendUniqueString(nextSupps, sc)
				}
				ec.RequestedSupplements = nextSupps
				defer func() { ec.RequestedSupplements = prevSupps }()
			}
		}
		if canonicalKey := meta.canonical(); canonicalKey != "" && canonicalKey != cycleKey {
			if ec.VisitedVS[canonicalKey] {
				return txValueSetMeta{}, nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "processing",
					TxIssueType: "vs-invalid",
					MessageID:   "VALUESET_CIRCULAR_REFERENCE",
					Message:     fmt.Sprintf("The value set %q has a circular reference to itself", canonicalKey),
				}
			}
			ec.VisitedVS[canonicalKey] = true
			defer func() { delete(ec.VisitedVS, canonicalKey) }()
		}

		// Register contained resources from this ValueSet on the shared eval context (saving/restoring ContainedVS)
		if contained := collectContainedValueSets(vsMap); len(contained) > 0 {
			prevContained := ec.ContainedVS
			merged := make(map[string]map[string]any, len(prevContained)+len(contained))
			for k, v := range prevContained {
				merged[k] = v
			}
			for k, v := range contained {
				merged[k] = v
			}
			ec.ContainedVS = merged
			defer func() { ec.ContainedVS = prevContained }()
		}

		concepts := extractConceptsFromValueSetMap(vsMap)
		if len(concepts) == 0 {
			if allowFederation && s.txClient != nil && s.valueSetMapNeedsExternalFederation(ctx, tenant, vsMap, depth) {
				if txVS, txErr := s.expandValueSetViaTxClient(ctx, map[string]string{"url": firstNonEmpty(meta.URL, resolvedCanon)}, vsID, meta.URL, inlineVS, vsMap); txErr == nil {
					if txConcepts := extractConceptsFromValueSetMap(txVS); len(txConcepts) > 0 {
						return meta, deduplicateTerminologyConcepts(txConcepts), nil
					}
				} else if ue, ok := txclient.AsUpstreamError(txErr); ok && ue.IsTransient() && !s.txClient.FailOpen() {
					return txValueSetMeta{}, nil, &txEvalError{
						HTTPStatus:  http.StatusBadGateway,
						IssueCode:   "exception",
						TxIssueType: "exception",
						Message:     txErr.Error(),
					}
				}
			}
			if compose, ok := vsMap["compose"].(map[string]any); ok {
				includeInactive := true
				if b, ok := compose["inactive"].(bool); ok && !b {
					includeInactive = false
				}
				if includes, ok := compose["include"].([]any); ok {
					for _, inc := range includes {
						incMap, ok := inc.(map[string]any)
						if !ok {
							continue
						}
						incConcepts, incErr := s.evaluateComposeConceptSetStrict(ctx, tenant, incMap, depth, allowFederation)
						if incErr != nil {
							return meta, nil, incErr
						}
						for _, c := range incConcepts {
							if !includeInactive && c.Inactive {
								continue
							}
							concepts = append(concepts, c)
						}
					}
				}
				if excludes, ok := compose["exclude"].([]any); ok && len(excludes) > 0 {
					var excluded []terminologyConcept
					for _, exc := range excludes {
						excMap, ok := exc.(map[string]any)
						if !ok {
							continue
						}
						excConcepts, excErr := s.evaluateComposeConceptSetStrict(ctx, tenant, excMap, depth, allowFederation)
						if excErr != nil {
							return meta, nil, excErr
						}
						excluded = append(excluded, excConcepts...)
					}
					if len(excluded) > 0 {
						kept := make([]terminologyConcept, 0, len(concepts))
						for _, c := range concepts {
							isExcl := false
							for _, ex := range excluded {
								if ex.Code == c.Code && (ex.System == "" || c.System == "" || strings.EqualFold(ex.System, c.System)) {
									isExcl = true
									break
								}
							}
							if !isExcl {
								kept = append(kept, c)
							}
						}
						concepts = kept
					}
				}
			}
		}
		return meta, deduplicateTerminologyConcepts(concepts), nil
	}

	// Built-in ValueSet / CodeSystem URL fallback
	baseVSURL := stripCanonicalVersion(firstNonEmpty(resolvedCanon, vsURL))
	targetCS := builtInValueSetToCodeSystem[baseVSURL]
	if targetCS == "" {
		targetCS = baseVSURL
	}
	if csDef, ok := builtInCodeSystems[targetCS]; ok {
		ec.recordUsedCodeSystem(csDef.URL + "|4.0.1")
		if depth > 0 {
			if _, isBuiltInVS := builtInValueSetToCodeSystem[baseVSURL]; isBuiltInVS {
				ec.recordUsedValueSet(baseVSURL + "|4.0.1")
			}
		}
		if allowFederation && s.txClient != nil && partialBuiltInCodeSystems[targetCS] && vsURL != "" {
			if txVS, txErr := s.txClient.ExpandValueSet(ctx, map[string]string{"url": vsURL}, nil); txErr == nil {
				txMeta := extractValueSetMeta(txVS, vsURL)
				if txMeta.Name == "" {
					txMeta.Name = csDef.Name
				}
				return txMeta, deduplicateTerminologyConcepts(extractConceptsFromValueSetMap(txVS)), nil
			} else if ue, ok := txclient.AsUpstreamError(txErr); ok && ue.IsTransient() && !s.txClient.FailOpen() {
				return txValueSetMeta{}, nil, &txEvalError{
					HTTPStatus: http.StatusBadGateway,
					IssueCode:  "exception",
					Message:    txErr.Error(),
				}
			}
		}
		return txValueSetMeta{URL: firstNonEmpty(vsURL, targetCS), Version: "4.0.1", Name: csDef.Name, Status: "active"}, csDef.Concepts, nil
	}

	if allowFederation && s.txClient != nil && vsURL != "" {
		txVS, txErr := s.txClient.ExpandValueSet(ctx, map[string]string{"url": vsURL}, nil)
		if txErr == nil {
			txMeta := extractValueSetMeta(txVS, vsURL)
			return txMeta, deduplicateTerminologyConcepts(extractConceptsFromValueSetMap(txVS)), nil
		}
		return txValueSetMeta{}, nil, &txEvalError{HTTPStatus: http.StatusNotFound, IssueCode: "not-found", Message: txErr.Error()}
	}

	return txValueSetMeta{}, nil, &txEvalError{
		HTTPStatus:  http.StatusNotFound,
		IssueCode:   "not-found",
		TxIssueType: "not-found",
		MessageID:   "VALUESET_NOT_FOUND",
		Message:     fmt.Sprintf("ValueSet %q not found", firstNonEmpty(resolvedCanon, vsURL, vsID)),
	}
}
