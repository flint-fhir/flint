package server

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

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
