package server

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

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

func extractFilterOp(fm map[string]any) string {
	op := strField(fm, "op")
	checkExts := func(raw any) {
		rawExt, ok := raw.([]any)
		if !ok {
			return
		}
		for _, re := range rawExt {
			em, ok := re.(map[string]any)
			if !ok {
				continue
			}
			extURL := strField(em, "url")
			if extURL == r5ExtVSFilterOp || extURL == r6ExtVSFilterOp {
				if vc := strField(em, "valueCode"); vc != "" {
					op = vc
				}
			}
		}
	}
	checkExts(fm["extension"])
	if opElem, ok := fm["_op"].(map[string]any); ok {
		checkExts(opElem["extension"])
	}
	return strings.ToLower(strings.TrimSpace(op))
}

func codeExistsInCS(concepts []terminologyConcept, target string, caseSensitive bool) (terminologyConcept, bool) {
	for _, c := range concepts {
		if caseSensitive {
			if c.Code == target {
				return c, true
			}
		} else if strings.EqualFold(c.Code, target) {
			return c, true
		}
	}
	return terminologyConcept{}, false
}

func (s *Server) evaluateComposeConceptSetStrict(ctx context.Context, tenant string, setMap map[string]any, depth int, allowFederation bool) ([]terminologyConcept, *txEvalError) {
	sys := strField(setMap, "system")
	ver := strField(setMap, "version")
	ec := txEvalContextFrom(ctx)
	sysCanon := sys
	if sys != "" && ver != "" {
		sysCanon = sys + "|" + ver
	}
	if ec != nil && sys != "" {
		if fv := ec.ForceSystemVersion[sys]; fv != "" {
			sysCanon = sys + "|" + fv
		} else if ver == "" && ec.SystemVersion[sys] != "" {
			sysCanon = sys + "|" + ec.SystemVersion[sys]
		}
	}

	if rawMod, ok := setMap["modifierExtension"].([]any); ok && len(rawMod) > 0 {
		return nil, &txEvalError{
			HTTPStatus:  http.StatusUnprocessableEntity,
			IssueCode:   "not-supported",
			TxIssueType: "vs-invalid",
			Message:     "Unrecognized modifierExtension on ValueSet compose conceptSet",
		}
	}

	var sysConcepts []terminologyConcept
	hasSysCriteria := false

	rawConcepts, hasEnum := setMap["concept"].([]any)
	rawFilters, hasFilter := setMap["filter"].([]any)

	if hasEnum && len(rawConcepts) > 0 {
		hasSysCriteria = true
		var csMeta txCodeSystemMeta
		var csAll []terminologyConcept
		var csErr *txEvalError
		if sys != "" {
			csMeta, csAll, csErr = s.resolveCodeSystemFull(ctx, tenant, "", sysCanon, nil)
		}
		isComplete := csErr == nil && (csMeta.Content == "" || csMeta.Content == "complete")
		for _, rc := range rawConcepts {
			cm, ok := rc.(map[string]any)
			if !ok {
				continue
			}
			code := strField(cm, "code")
			disp := strField(cm, "display")
			if code == "" {
				continue
			}
			if csErr == nil && isComplete {
				found, exists := codeExistsInCS(csAll, code, csMeta.isCaseSensitive())
				if !exists {
					return nil, &txEvalError{
						HTTPStatus:  http.StatusUnprocessableEntity,
						IssueCode:   "code-invalid",
						TxIssueType: "invalid-code",
						MessageID:   "VALUESET_EXPANSION_INCLUDE_UNKNOWN_CODE_ERROR",
						Message:     fmt.Sprintf("Code %q is not in CodeSystem %q", code, firstNonEmpty(csMeta.canonical(), sys)),
					}
				}
				merged := found
				if disp != "" {
					merged.Display = disp
				}
				if rawExts, ok := cm["extension"].([]any); ok {
					for _, re := range rawExts {
						em, ok := re.(map[string]any)
						if !ok {
							continue
						}
						switch strField(em, "url") {
						case "http://hl7.org/fhir/StructureDefinition/valueset-conceptOrder":
							var fVal float64
							switch v := em["valueInteger"].(type) {
							case float64:
								fVal = v
							case int:
								fVal = float64(v)
							}
							merged.TypedProps = upsertConceptProp(merged.TypedProps, txPropertyValue{Code: "order", ValueType: "valueDecimal", RawValue: fVal, StrValue: strconv.FormatFloat(fVal, 'f', -1, 64), ExpandOnly: true})
						case "http://hl7.org/fhir/StructureDefinition/valueset-label":
							if lbl := strField(em, "valueString"); lbl != "" {
								merged.TypedProps = upsertConceptProp(merged.TypedProps, txPropertyValue{Code: "label", ValueType: "valueString", RawValue: lbl, StrValue: lbl, ExpandOnly: true})
							}
						case "http://hl7.org/fhir/StructureDefinition/itemWeight":
							if wv, ok := em["valueDecimal"].(float64); ok {
								merged.TypedProps = upsertConceptProp(merged.TypedProps, txPropertyValue{Code: "weight", ValueType: "valueDecimal", RawValue: wv, StrValue: strconv.FormatFloat(wv, 'f', -1, 64), ExpandOnly: true})
							}
						case "http://hl7.org/fhir/StructureDefinition/valueset-concept-definition", "http://hl7.org/fhir/StructureDefinition/rendering-style", "http://hl7.org/fhir/StructureDefinition/rendering-xhtml":
							extURL := strField(em, "url")
							replaced := false
							for idx, existing := range merged.Extensions {
								if strField(existing, "url") == extURL {
									merged.Extensions[idx] = em
									replaced = true
									break
								}
							}
							if !replaced {
								merged.Extensions = append(merged.Extensions, em)
							}
						case "http://hl7.org/fhir/StructureDefinition/valueset-deprecated":
							merged.Extensions = append(merged.Extensions, em)
							if b, ok := em["valueBoolean"].(bool); ok && b {
								merged.DeprecatedInVS = true
							} else if strings.EqualFold(strField(em, "valueCode"), "true") {
								merged.DeprecatedInVS = true
							}
						case "http://hl7.org/fhir/StructureDefinition/structuredefinition-standards-status":
							merged.Extensions = append(merged.Extensions, em)
							if strings.EqualFold(strField(em, "valueCode"), "deprecated") {
								merged.DeprecatedInVS = true
							}
						}
					}
				}
				if rawDes, ok := cm["designation"].([]any); ok {
					for _, rd := range rawDes {
						dm, ok := rd.(map[string]any)
						if !ok {
							continue
						}
						nd := txDesignation{Language: strField(dm, "language"), Value: strField(dm, "value")}
						if u, ok := dm["use"].(map[string]any); ok {
							nd.Use = u
						}
						if rawDExt, ok := dm["extension"].([]any); ok {
							for _, rde := range rawDExt {
								if em, ok := rde.(map[string]any); ok && !strings.Contains(strField(em, "url"), "unknown-extension") {
									nd.Extensions = append(nd.Extensions, em)
								}
							}
						}
						if nd.Value != "" {
							merged.Designations = append(merged.Designations, nd)
						}
					}
				}
				sysConcepts = append(sysConcepts, merged)
			} else {
				sysConcepts = append(sysConcepts, terminologyConcept{System: sys, Code: code, Display: disp})
			}
		}
	} else if hasFilter && len(rawFilters) > 0 && sys != "" {
		hasSysCriteria = true
		csMeta, csAll, csErr := s.resolveCodeSystemFull(ctx, tenant, "", sysCanon, nil)
		if csErr != nil {
			return nil, csErr
		}
		parentsByCode := buildCodeSystemParentsMap(csAll)
		// Validate filters up-front
		compiledRegex := make([]*regexp.Regexp, len(rawFilters))
		filters := slices.Clone(rawFilters)
		for idx, rf := range rawFilters {
			fm, ok := rf.(map[string]any)
			if !ok {
				continue
			}
			if rawMod, ok := fm["modifierExtension"].([]any); ok && len(rawMod) > 0 {
				extURL := ""
				if rm, ok := rawMod[0].(map[string]any); ok {
					extURL = strField(rm, "url")
				}
				return nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "business-rule",
					TxIssueType: "vs-invalid",
					MessageID:   "VALUESET_MODIFIER_EXTENSION_UNKNOWN",
					Message:     fmt.Sprintf("Unrecognized modifierExtension %q on ValueSet filter", extURL),
					Location:    fmt.Sprintf("ValueSet.compose.include[0].filter[%d]", idx),
					Expression:  fmt.Sprintf("ValueSet.compose.include[0].filter[%d]", idx),
				}
			}
			prop := strField(fm, "property")
			op := extractFilterOp(fm)
			val := strField(fm, "value")
			switch op {
			case "=", "in", "not-in", "exists", "regex", "is-a", "descendent-of", "descendant-of", "is-not-a", "child-of", "generalizes", "descendent-leaf":
			default:
				return nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "not-supported",
					TxIssueType: "invalid-data",
					Message:     fmt.Sprintf("Unsupported ValueSet filter operator %q", op),
				}
			}
			if val == "" {
				return nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "invalid",
					TxIssueType: "vs-invalid",
					MessageID:   "UNABLE_TO_HANDLE_SYSTEM_FILTER_WITH_NO_VALUE",
					Message:     fmt.Sprintf("Unable to handle filter %s %s with no value in system %s", prop, op, sys),
					Location:    fmt.Sprintf("ValueSet.compose.include[0].filter[%d]", idx),
					Expression:  fmt.Sprintf("ValueSet.compose.include[0].filter[%d]", idx),
				}
			}
			if op == "is-a" || op == "descendent-of" || op == "descendant-of" || op == "is-not-a" || op == "child-of" || op == "generalizes" {
				stored, ok := codeExistsInCS(csAll, val, csMeta.isCaseSensitive())
				if !ok {
					return nil, &txEvalError{
						HTTPStatus:  http.StatusUnprocessableEntity,
						IssueCode:   "code-invalid",
						TxIssueType: "invalid-code",
						MessageID:   "VALUESET_EXPANSION_FILTER_UNKNOWN_CODE_ERROR",
						Message:     fmt.Sprintf("The filter %s %s %s did not match any known code in %s", prop, op, val, sys),
					}
				}
				if stored.Code != val {
					// The hierarchy is keyed by the stored code, so a filter value in another case must match it.
					withStoredCode := maps.Clone(fm)
					withStoredCode["value"] = stored.Code
					filters[idx] = withStoredCode
				}
			}
			if op == "regex" {
				// Per FHIR R4 spec, regex in ValueSet.compose.include.filter must match the entire string (^...$)
				re, err := regexp.Compile("^(?:" + val + ")$")
				if err != nil {
					return nil, &txEvalError{
						HTTPStatus:  http.StatusUnprocessableEntity,
						IssueCode:   "invalid",
						TxIssueType: "invalid-data",
						Message:     fmt.Sprintf("Invalid filter regex %q: %v", val, err),
					}
				}
				compiledRegex[idx] = re
			}
		}

		for _, c := range csAll {
			matchedAll := true
			for idx, rf := range filters {
				fm, ok := rf.(map[string]any)
				if !ok {
					continue
				}
				if !matchesRichCodeSystemFilter(csMeta, c, fm, extractFilterOp(fm), compiledRegex[idx], parentsByCode, csMeta.isCaseSensitive()) {
					matchedAll = false
					break
				}
			}
			if matchedAll {
				sysConcepts = append(sysConcepts, c)
			}
		}
	} else if sys != "" {
		hasSysCriteria = true
		_, csAll, csErr := s.resolveCodeSystemFull(ctx, tenant, "", sysCanon, nil)
		if csErr != nil {
			return nil, csErr
		}
		sysConcepts = append(sysConcepts, csAll...)
	}

	var vsConcepts []terminologyConcept
	hasVSCriteria := false
	if rawVSList, ok := setMap["valueSet"].([]any); ok && len(rawVSList) > 0 {
		for idx, rawVS := range rawVSList {
			vsCanon, _ := rawVS.(string)
			vsCanon = strings.TrimSpace(vsCanon)
			if vsCanon == "" {
				continue
			}
			_, nested, nestedErr := s.evaluateValueSetFull(ctx, tenant, "", vsCanon, nil, depth+1, allowFederation)
			if nestedErr != nil {
				if nestedErr.MessageID == "VALUESET_NOT_FOUND" {
					baseNested, reqVerNested := canonicalSplit(vsCanon)
					if reqVerNested == "" && ec != nil {
						reqVerNested = ec.DefaultValueSetVersion[baseNested]
					}
					if reqVerNested != "" {
						return nil, &txEvalError{
							HTTPStatus:  http.StatusNotFound,
							IssueCode:   "not-found",
							TxIssueType: "not-found",
							MessageID:   "VS_EXP_IMPORT_UNK_PINNED",
							Message:     fmt.Sprintf("Unable to find imported value set '%s|%s'", baseNested, reqVerNested),
						}
					}
				}
				return nil, nestedErr
			}
			if !hasVSCriteria || idx == 0 {
				vsConcepts = nested
				hasVSCriteria = true
			} else {
				vsConcepts = intersectTerminologyConcepts(vsConcepts, nested)
			}
		}
	}

	if hasSysCriteria && hasVSCriteria {
		return intersectTerminologyConcepts(sysConcepts, vsConcepts), nil
	}
	if hasSysCriteria {
		return sysConcepts, nil
	}
	return vsConcepts, nil
}

func matchesRichCodeSystemFilter(csMeta txCodeSystemMeta, c terminologyConcept, fm map[string]any, op string, re *regexp.Regexp, parentsByCode map[string][]string, caseSensitive bool) bool {
	prop := strField(fm, "property")
	val := strField(fm, "value")
	propCanon := csMeta.canonicalPropName(prop)
	propLow := strings.ToLower(prop)

	// Collect all values for this property on the concept (handling multi-valued properties like "dup")
	var targetVals []string
	switch propCanon {
	case "", "code", "concept":
		targetVals = []string{c.Code}
	case "display":
		targetVals = []string{c.Display}
	case "inactive":
		targetVals = []string{strconv.FormatBool(c.Inactive)}
	case "deprecated":
		isDepr := (c.ExplicitDeprecated != nil && *c.ExplicitDeprecated) || strings.EqualFold(c.Status, "deprecated")
		targetVals = []string{strconv.FormatBool(isDepr)}
	case "notSelectable", "abstract":
		if c.ExplicitNotSelectable != nil {
			targetVals = []string{strconv.FormatBool(*c.ExplicitNotSelectable)}
		}
	case "status":
		effStatus := firstNonEmpty(c.ExplicitStatus, c.Status)
		if effStatus != "" {
			targetVals = []string{effStatus}
		}
	default:
		matchCode := prop
		if strings.HasPrefix(propCanon, "custom:") {
			matchCode = strings.TrimPrefix(propCanon, "custom:")
		}
		for _, tp := range c.TypedProps {
			if strings.EqualFold(tp.Code, matchCode) {
				targetVals = append(targetVals, tp.StrValue)
			}
		}
	}

	eqVal := func(a, b string) bool {
		if propLow == "code" || propLow == "concept" {
			if caseSensitive {
				return a == b
			}
			return strings.EqualFold(a, b)
		}
		return a == b
	}

	switch op {
	case "=":
		for _, tv := range targetVals {
			if eqVal(tv, val) {
				return true
			}
		}
		return false
	case "in":
		parts := strings.Split(val, ",")
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			for _, tv := range targetVals {
				if eqVal(tv, trimmed) {
					return true
				}
			}
		}
		return false
	case "not-in":
		parts := strings.Split(val, ",")
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			for _, tv := range targetVals {
				if eqVal(tv, trimmed) {
					return false
				}
			}
		}
		return true
	case "is-a":
		return codeIsAncestorOrEqual(val, c.Code, parentsByCode, true)
	case "descendent-of", "descendant-of":
		return codeIsAncestorOrEqual(val, c.Code, parentsByCode, false)
	case "is-not-a":
		return !codeIsAncestorOrEqual(val, c.Code, parentsByCode, true)
	case "child-of":
		for _, p := range parentsByCode[c.Code] {
			if eqVal(p, val) {
				return true
			}
		}
		return false
	case "generalizes":
		return codeIsAncestorOrEqual(c.Code, val, parentsByCode, true)
	case "descendent-leaf":
		return codeIsAncestorOrEqual(val, c.Code, parentsByCode, false) && len(c.ChildCodes) == 0
	case "regex":
		if re == nil {
			return false
		}
		for _, tv := range targetVals {
			if re.MatchString(tv) {
				return true
			}
		}
		return false
	case "exists":
		wantExists := strings.EqualFold(strings.TrimSpace(val), "true")
		hasVal := false
		for _, tv := range targetVals {
			if strings.TrimSpace(tv) != "" {
				hasVal = true
				break
			}
		}
		return wantExists == hasVal
	default:
		return false
	}
}

func selectDisplayForLanguage(c terminologyConcept, lang string) string {
	if lang == "" {
		return c.Display
	}
	langLow := strings.ToLower(strings.TrimSpace(lang))
	baseLang, _, _ := strings.Cut(langLow, "-")
	// Prefer exact language match with preferredForLanguage designation
	for _, d := range c.Designations {
		dl := strings.ToLower(d.Language)
		if dl == langLow && strField(d.Use, "code") == "preferredForLanguage" {
			return d.Value
		}
	}
	// Exact language match
	for _, d := range c.Designations {
		if strings.ToLower(d.Language) == langLow {
			return d.Value
		}
	}
	// Prefix base language match (e.g. "de" matches "de-AT" or vice-versa)
	for _, d := range c.Designations {
		dl := strings.ToLower(d.Language)
		dlBase, _, _ := strings.Cut(dl, "-")
		if dl == baseLang || dlBase == langLow || (baseLang != "" && dlBase == baseLang) {
			return d.Value
		}
	}
	return c.Display
}

func collectComposeProperties(vsMeta txValueSetMeta) []string {
	var props []string
	if vsMeta.Compose == nil {
		return nil
	}
	if rawExt, ok := vsMeta.Compose["extension"].([]any); ok {
		for _, re := range rawExt {
			em, ok := re.(map[string]any)
			if !ok {
				continue
			}
			if strField(em, "url") == r5ExtVSComposeProperty {
				if vc := strField(em, "valueCode"); vc != "" {
					props = appendUniqueString(props, vc)
				} else if vs := strField(em, "valueString"); vs != "" {
					props = appendUniqueString(props, vs)
				}
			}
		}
	}
	return props
}

func hasValueSetImport(vsMeta txValueSetMeta) bool {
	if vsMeta.Compose == nil {
		return false
	}
	if includes, ok := vsMeta.Compose["include"].([]any); ok {
		for _, inc := range includes {
			if im, ok := inc.(map[string]any); ok {
				if vs, ok := im["valueSet"].([]any); ok && len(vs) > 0 {
					return true
				}
			}
		}
	}
	return false
}

func vsExcludesInactive(vsMeta txValueSetMeta) bool {
	if vsMeta.Compose == nil {
		return false
	}
	b, ok := vsMeta.Compose["inactive"].(bool)
	return ok && !b
}

func hasEnumeratedInclude(vsMeta txValueSetMeta) bool {
	if vsMeta.Compose == nil {
		return false
	}
	if includes, ok := vsMeta.Compose["include"].([]any); ok {
		for _, inc := range includes {
			if im, ok := inc.(map[string]any); ok {
				if cs, ok := im["concept"].([]any); ok && len(cs) > 0 {
					return true
				}
			}
		}
	}
	return false
}

// buildExpansionFromEvaluation constructs a FHIR R4 ValueSet expansion response with R5->R4 property extensions.
func buildExpansionFromEvaluation(vsMeta txValueSetMeta, ec *txEvalContext, concepts []terminologyConcept, req txRequestParams) map[string]any {
	activeOnly := strings.EqualFold(req.Values["activeOnly"], "true")
	excludeNotForUI := strings.EqualFold(req.Values["excludeNotForUI"], "true")
	excludeNested := !strings.EqualFold(req.Values["excludeNested"], "false")
	if !req.Explicit["excludeNested"] {
		excludeNested = false
	}
	includeDef := strings.EqualFold(req.Values["includeDefinition"], "true")
	includeDesignations := strings.EqualFold(req.Values["includeDesignations"], "true")
	rawFilter := strings.TrimSpace(req.Values["filter"])
	filter := strings.ToLower(rawFilter)

	dispLang := ec.DisplayLanguage

	// Requested properties for expansion output
	var requestedProps []string
	for _, p := range req.Multi["property"] {
		for part := range strings.SplitSeq(p, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				requestedProps = appendUniqueString(requestedProps, trimmed)
			}
		}
	}
	for _, cp := range collectComposeProperties(vsMeta) {
		requestedProps = appendUniqueString(requestedProps, cp)
	}

	// Filter concepts by activeOnly, excludeNotForUI & text filter
	filtered := make([]terminologyConcept, 0, len(concepts))
	for _, c := range concepts {
		if activeOnly && c.Inactive {
			continue
		}
		if excludeNotForUI && (c.Abstract || (c.ExplicitNotSelectable != nil && *c.ExplicitNotSelectable)) {
			continue
		}
		disp := selectDisplayForLanguage(c, dispLang)
		if filter != "" {
			if !strings.Contains(strings.ToLower(c.Code), filter) && !strings.Contains(strings.ToLower(disp), filter) {
				continue
			}
		}
		filtered = append(filtered, c)
	}

	// Sort or preserve CodeSystem tree when nested
	total := len(filtered)
	offset := 0
	if req.Values["offset"] != "" {
		if n, err := strconv.Atoi(req.Values["offset"]); err == nil && n >= 0 {
			offset = n
		}
	}
	count := 1000
	if req.Values["count"] != "" {
		if n, err := strconv.Atoi(req.Values["count"]); err == nil && n >= 0 {
			count = n
		}
	}

	// Build expansion parameters
	var expParams []map[string]any
	if req.Explicit["excludeNested"] {
		expParams = append(expParams, map[string]any{"name": "excludeNested", "valueBoolean": excludeNested})
	}
	if req.Explicit["activeOnly"] {
		expParams = append(expParams, map[string]any{"name": "activeOnly", "valueBoolean": activeOnly})
	}
	if req.Explicit["excludeNotForUI"] {
		expParams = append(expParams, map[string]any{"name": "excludeNotForUI", "valueBoolean": excludeNotForUI})
	}
	if includeDef {
		expParams = append(expParams, map[string]any{"name": "includeDefinition", "valueBoolean": true})
	}
	if rawFilter != "" {
		expParams = append(expParams, map[string]any{"name": "filter", "valueString": rawFilter})
	}
	if req.Explicit["count"] {
		expParams = append(expParams, map[string]any{"name": "count", "valueInteger": count})
	}
	if req.Explicit["offset"] {
		expParams = append(expParams, map[string]any{"name": "offset", "valueInteger": offset})
	}
	if dispLang != "" {
		expParams = append(expParams, map[string]any{"name": "displayLanguage", "valueCode": dispLang})
	}
	if includeDesignations {
		expParams = append(expParams, map[string]any{"name": "includeDesignations", "valueBoolean": true})
	}
	for _, dv := range req.Multi["default-valueset-version"] {
		if strings.TrimSpace(dv) != "" {
			expParams = append(expParams, map[string]any{"name": "default-valueset-version", "valueUri": strings.TrimSpace(dv)})
		}
	}
	for _, usedCS := range ec.UsedCodeSystems {
		expParams = append(expParams, map[string]any{"name": "used-codesystem", "valueUri": usedCS})
	}
	for _, usedVS := range ec.UsedValueSets {
		expParams = append(expParams, map[string]any{"name": "used-valueset", "valueUri": usedVS})
	}
	for _, usedSupp := range ec.UsedSupplements {
		expParams = append(expParams, map[string]any{"name": "used-supplement", "valueUri": usedSupp})
	}
	for _, usedFrag := range ec.UsedFragments {
		expParams = append(expParams, map[string]any{"name": "used-fragment", "valueUri": usedFrag})
	}
	for _, wd := range ec.WarningDeprecated {
		expParams = append(expParams, map[string]any{"name": "warning-deprecated", "valueUri": wd})
	}
	for _, ww := range ec.WarningWithdrawn {
		expParams = append(expParams, map[string]any{"name": "warning-withdrawn", "valueUri": ww})
	}
	for _, we := range ec.WarningExperimental {
		expParams = append(expParams, map[string]any{"name": "warning-experimental", "valueUri": we})
	}
	for _, wdr := range ec.WarningDraft {
		expParams = append(expParams, map[string]any{"name": "warning-draft", "valueUri": wdr})
	}

	declaredPropsUsed := make(map[string]string) // code -> uri
	wildcardProps := false
	explicitDefProp := false
	for _, rp := range requestedProps {
		if rp == "*" {
			wildcardProps = true
		}
		if strings.EqualFold(rp, "definition") {
			explicitDefProp = true
		}
	}

	buildContainsItem := func(c terminologyConcept) map[string]any {
		item := map[string]any{
			"system": c.System,
			"code":   c.Code,
		}
		if c.Abstract {
			item["abstract"] = true
		}
		if c.Inactive {
			item["inactive"] = true
		}
		if disp := selectDisplayForLanguage(c, dispLang); disp != "" {
			item["display"] = disp
		}
		if includeDesignations && len(c.Designations) > 0 {
			desigs := make([]map[string]any, 0, len(c.Designations))
			for _, d := range c.Designations {
				dm := map[string]any{"value": d.Value}
				lang := firstNonEmpty(d.Language, c.Language)
				if lang != "" {
					dm["language"] = lang
				}
				if len(d.Use) > 0 {
					dm["use"] = d.Use
				}
				if len(d.Extensions) > 0 {
					dm["extension"] = d.Extensions
				}
				desigs = append(desigs, dm)
			}
			item["designation"] = desigs
		}
		// Add R5-backport property extensions on contains (always emit status/order/label/weight, plus requested/wildcard properties)
		var propExts []map[string]any
		emitProp := func(code, valType string, val any) {
			if code == "" || valType == "" {
				return
			}
			if _, seen := declaredPropsUsed[code]; !seen {
				uri := ""
				if ec != nil {
					if dp, ok := ec.DeclaredProps[code]; ok {
						uri = dp.URI
					} else if code == "weight" {
						uri = fhirConceptPropsBase + "itemWeight"
					} else if code == "status" || code == "inactive" || code == "notSelectable" || code == "parent" || code == "child" || code == "deprecated" || code == "retired" || code == "synonym" || code == "definition" || code == "order" || code == "label" {
						uri = fhirConceptPropsBase + code
					}
				} else if code == "weight" {
					uri = fhirConceptPropsBase + "itemWeight"
				} else if code == "status" || code == "inactive" || code == "notSelectable" || code == "parent" || code == "child" || code == "definition" || code == "order" || code == "label" {
					uri = fhirConceptPropsBase + code
				}
				declaredPropsUsed[code] = uri
			}
			propExts = append(propExts, map[string]any{
				"url": r5ExtVSExpansionContainsProp,
				"extension": []map[string]any{
					{"url": "code", "valueCode": code},
					{"url": "value", valType: val},
				},
			})
		}
		emittedStatus := false
		for _, tp := range c.TypedProps {
			isStatus := strings.EqualFold(tp.Code, "status")
			want := (isStatus && c.Status != "" && !strings.EqualFold(c.Status, "active")) || tp.Code == "order" || tp.Code == "label" || tp.Code == "weight"
			if wildcardProps {
				want = true
			} else {
				for _, rp := range requestedProps {
					if strings.EqualFold(rp, tp.Code) {
						want = true
						break
					}
				}
			}
			if want {
				emitProp(tp.Code, tp.ValueType, tp.RawValue)
				if isStatus {
					emittedStatus = true
				}
			}
		}
		if !emittedStatus && c.Status != "" && !strings.EqualFold(c.Status, "active") {
			emitProp("status", "valueCode", c.Status)
		}
		if explicitDefProp && c.Definition != "" {
			emitProp("definition", "valueString", c.Definition)
		}
		if len(c.Extensions) > 0 || len(propExts) > 0 {
			allExts := make([]map[string]any, 0, len(c.Extensions)+len(propExts))
			allExts = append(allExts, c.Extensions...)
			allExts = append(allExts, propExts...)
			item["extension"] = allExts
		}
		return item
	}

	var contains []map[string]any
	if count > 0 {
		start := min(offset, total)
		end := min(start+count, total)
		page := filtered[start:end]

		if !excludeNested && filter == "" && offset == 0 && count >= total && !hasEnumeratedInclude(vsMeta) && (!hasValueSetImport(vsMeta) || req.Explicit["excludeNested"]) {
			// Preserve tree structure when all concepts fit
			nodeByCode := make(map[string]map[string]any, len(page))
			var roots []map[string]any
			inPage := make(map[string]bool, len(page))
			for _, c := range page {
				inPage[c.Code] = true
				nodeByCode[c.Code] = buildContainsItem(c)
			}
			for _, c := range page {
				node := nodeByCode[c.Code]
				if c.TreeParent != "" && inPage[c.TreeParent] {
					pNode := nodeByCode[c.TreeParent]
					kids, _ := pNode["contains"].([]map[string]any)
					pNode["contains"] = append(kids, node)
				} else {
					roots = append(roots, node)
				}
			}
			contains = roots
		} else {
			contains = make([]map[string]any, 0, len(page))
			for _, c := range page {
				contains = append(contains, buildContainsItem(c))
			}
		}
	}

	expansion := map[string]any{
		"identifier": "urn:uuid:" + uuid.NewString(),
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"total":      total,
	}
	if req.Explicit["offset"] || offset > 0 {
		expansion["offset"] = offset
	}
	if len(expParams) > 0 {
		expansion["parameter"] = expParams
	}
	var expExts []map[string]any
	if len(ec.UsedFragments) > 0 {
		expExts = append(expExts, map[string]any{
			"url":          "http://hl7.org/fhir/StructureDefinition/valueset-unclosed",
			"valueBoolean": true,
		})
		expExts = append(expExts, map[string]any{
			"url":         "http://hl7.org/fhir/StructureDefinition/valueset-unclosed-reason",
			"valueString": fmt.Sprintf("Expansion truncated / incomplete due to fragment CodeSystem(s): %s", strings.Join(ec.UsedFragments, ", ")),
		})
	}
	if len(declaredPropsUsed) > 0 {
		propCodes := make([]string, 0, len(declaredPropsUsed))
		for k := range declaredPropsUsed {
			propCodes = append(propCodes, k)
		}
		sort.SliceStable(propCodes, func(i, j int) bool {
			ci, cj := propCodes[i], propCodes[j]
			ui, uj := declaredPropsUsed[ci], declaredPropsUsed[cj]
			// Order: empty-URI properties first (alphabetical), then "status", then properties with URIs (alphabetical).
			rank := func(c, u string) int {
				if u == "" {
					return 0
				}
				if c == "status" {
					return 1
				}
				return 2
			}
			ri, rj := rank(ci, ui), rank(cj, uj)
			if ri != rj {
				return ri < rj
			}
			return ci < cj
		})
		for _, code := range propCodes {
			subExts := []map[string]any{
				{"url": "code", "valueCode": code},
			}
			if uri := declaredPropsUsed[code]; uri != "" {
				subExts = append(subExts, map[string]any{"url": "uri", "valueUri": uri})
			}
			expExts = append(expExts, map[string]any{
				"url":       r5ExtVSExpansionProperty,
				"extension": subExts,
			})
		}
	}
	if len(expExts) > 0 {
		expansion["extension"] = expExts
	}
	if len(contains) > 0 {
		expansion["contains"] = contains
	}

	out := map[string]any{
		"resourceType": "ValueSet",
		"status":       firstNonEmpty(vsMeta.Status, "unknown"),
		"expansion":    expansion,
	}
	if vsMeta.ID != "" {
		out["id"] = vsMeta.ID
	}
	if vsMeta.URL != "" {
		out["url"] = vsMeta.URL
	}
	if vsMeta.Version != "" {
		out["version"] = vsMeta.Version
	}
	if vsMeta.Name != "" {
		out["name"] = vsMeta.Name
	}
	if vsMeta.Title != "" {
		out["title"] = vsMeta.Title
	}
	if vsMeta.Experimental != nil {
		out["experimental"] = *vsMeta.Experimental
	}
	if vsMeta.Date != "" {
		out["date"] = vsMeta.Date
	}
	if vsMeta.Publisher != "" {
		out["publisher"] = vsMeta.Publisher
	}
	if includeDef && len(vsMeta.Extensions) > 0 {
		out["extension"] = vsMeta.Extensions
	}
	if includeDef && vsMeta.Compose != nil {
		out["compose"] = vsMeta.Compose
	}
	return out
}
