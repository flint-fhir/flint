package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/store"
)

func r5ToR4Equivalence(eq string) string {
	switch strings.ToLower(strings.TrimSpace(eq)) {
	case "", "related-to":
		return "relatedto"
	case "source-is-narrower-than-target":
		return "wider"
	case "source-is-broader-than-target":
		return "narrower"
	case "not-related-to":
		return "disjoint"
	default:
		return strings.ToLower(strings.TrimSpace(eq))
	}
}

func invertEquivalence(eq string) string {
	switch strings.ToLower(strings.TrimSpace(eq)) {
	case "wider":
		return "narrower"
	case "narrower":
		return "wider"
	case "subsumes":
		return "specializes"
	case "specializes":
		return "subsumes"
	default:
		return strings.ToLower(strings.TrimSpace(eq))
	}
}

func cmCanonical(cmMap map[string]any) string {
	u := strField(cmMap, "url")
	v := strField(cmMap, "version")
	if u != "" && v != "" {
		return u + "|" + v
	}
	return u
}

func conceptMapMatchesURLVer(cmMap map[string]any, baseURL, reqVer string) bool {
	if baseURL == "" {
		return true
	}
	u := strField(cmMap, "url")
	v := strField(cmMap, "version")
	if !strings.EqualFold(u, baseURL) {
		return false
	}
	if reqVer != "" && v != "" && v != reqVer {
		return false
	}
	return true
}

// handleConceptMapTranslateFull handles HL7 R4/R5-parameter ConceptMap/$translate with
// tx-resource overlays, source/target comments, noMap, unmapped fixed/other-map chaining,
// sourceScope membership checks, targetcode lookup, and reverse translation.
func (s *Server) handleConceptMapTranslateFull(w http.ResponseWriter, r *http.Request, tenant, cmID string, req txRequestParams) {
	ctx := withTxEvalContext(r.Context(), req.evalContext())
	params := req.Values
	cmURL := firstNonEmpty(params["url"])
	baseCMURL, reqCMVer := canonicalSplit(cmURL)
	if reqCMVer == "" {
		reqCMVer = params["conceptMapVersion"]
	}

	reverse := strings.EqualFold(params["reverse"], "true")
	targetCode := firstNonEmpty(params["targetcode"], params["targetCode"])
	targetSystem := firstNonEmpty(params["targetsystem"], params["targetSystem"])

	type translateCoding struct {
		System  string
		Version string
		Code    string
		Display string
	}
	var srcCodings []translateCoding
	if req.CodeableConcept != nil {
		if rawCodings, ok := req.CodeableConcept["coding"].([]any); ok {
			for _, rc := range rawCodings {
				if cm, ok := rc.(map[string]any); ok {
					c := strField(cm, "code")
					if c != "" {
						srcCodings = append(srcCodings, translateCoding{
							System:  strField(cm, "system"),
							Version: strField(cm, "version"),
							Code:    c,
							Display: strField(cm, "display"),
						})
					}
				}
			}
		}
	} else if req.Coding != nil {
		c := strField(req.Coding, "code")
		if c != "" {
			srcCodings = append(srcCodings, translateCoding{
				System:  strField(req.Coding, "system"),
				Version: strField(req.Coding, "version"),
				Code:    c,
				Display: strField(req.Coding, "display"),
			})
		}
	} else if params["code"] != "" {
		srcCodings = append(srcCodings, translateCoding{
			System:  params["system"],
			Version: params["version"],
			Code:    params["code"],
			Display: params["display"],
		})
	}

	if len(srcCodings) == 0 && targetCode == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "ConceptMap/$translate requires 'code' (or 'coding') parameter")
		return
	}

	// Collect candidate ConceptMap maps
	var cmMaps []map[string]any
	explicitSource := false
	if req.InlineResource != nil && req.InlineResource["resourceType"] == "ConceptMap" {
		cmMaps = append(cmMaps, req.InlineResource)
		explicitSource = true
	} else if len(req.TxResources) > 0 {
		for _, txRes := range req.TxResources {
			if txRes != nil && txRes["resourceType"] == "ConceptMap" {
				if cmURL == "" || conceptMapMatchesURLVer(txRes, baseCMURL, reqCMVer) {
					cmMaps = append(cmMaps, txRes)
					explicitSource = true
				}
			}
		}
	}

	if !explicitSource && cmID != "" {
		if s.store != nil {
			if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "ConceptMap", cmID); err == nil {
				if cmMap, mErr := s.protoToFHIRMapWithMeta("ConceptMap", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil {
					cmMaps = append(cmMaps, cmMap)
					explicitSource = true
				}
			}
		}
		if !explicitSource {
			if igMaps, explicit := s.lookupIGConceptMaps(cmID, ""); explicit && len(igMaps) > 0 {
				cmMaps = append(cmMaps, igMaps...)
				explicitSource = true
			}
		}
		if !explicitSource {
			builtInCMByID := map[string]string{
				"loinc-to-snomed":    "http://hl7.org/fhir/ConceptMap/cm-loinc-to-snomed",
				"cm-loinc-to-snomed": "http://hl7.org/fhir/ConceptMap/cm-loinc-to-snomed",
				"snomed-to-icd10":    "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
				"cm-snomed-to-icd10": "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
			}
			if bURL, ok := builtInCMByID[strings.ToLower(strings.TrimSpace(cmID))]; ok {
				cmURL = bURL
				baseCMURL = bURL
			} else {
				writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("ConceptMap/%s not found", cmID))
				return
			}
		}
	}

	if !explicitSource && cmURL != "" {
		if s.store != nil {
			sr, err := s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  "ConceptMap",
				URIs:     map[string]string{"url": baseCMURL},
				Count:    10,
			})
			if err != nil || len(sr.Matches) == 0 {
				sr, err = s.store.Search(ctx, store.SearchParams{
					TenantID: tenant,
					ResType:  "ConceptMap",
					Tokens:   map[string]string{"url": baseCMURL},
					Count:    10,
				})
			}
			if err == nil && len(sr.Matches) > 0 {
				for _, m := range sr.Matches {
					if cmMap, mErr := s.protoToFHIRMapWithMeta("ConceptMap", m.ResourceProto, m.ResVersion, m.LastUpdated); mErr == nil {
						if conceptMapMatchesURLVer(cmMap, baseCMURL, reqCMVer) {
							cmMaps = append(cmMaps, cmMap)
							explicitSource = true
						}
					}
				}
			}
		}
		if !explicitSource {
			if igMaps, explicit := s.lookupIGConceptMaps("", cmURL); explicit && len(igMaps) > 0 {
				cmMaps = append(cmMaps, igMaps...)
				explicitSource = true
			}
		}
	}

	if !explicitSource && cmURL == "" && cmID == "" {
		if igMaps, _ := s.lookupIGConceptMaps("", ""); len(igMaps) > 0 {
			cmMaps = append(cmMaps, igMaps...)
		}
		if s.store != nil {
			if sr, err := s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  "ConceptMap",
				Count:    100,
			}); err == nil && sr != nil {
				for _, m := range sr.Matches {
					if cmMap, mErr := s.protoToFHIRMapWithMeta("ConceptMap", m.ResourceProto, m.ResVersion, m.LastUpdated); mErr == nil {
						cmMaps = append(cmMaps, cmMap)
					}
				}
			}
		}
	}

	// Build full pool of all available ConceptMaps (needed for unmapped other-map resolution)
	allMapsByURL := make(map[string]map[string]any)
	registerPoolMap := func(m map[string]any) {
		if m == nil {
			return
		}
		if u := strField(m, "url"); u != "" {
			allMapsByURL[u] = m
			if c := cmCanonical(m); c != "" {
				allMapsByURL[c] = m
			}
		}
	}
	for _, txRes := range req.TxResources {
		if txRes != nil && txRes["resourceType"] == "ConceptMap" {
			registerPoolMap(txRes)
		}
	}
	for _, m := range cmMaps {
		registerPoolMap(m)
	}

	// Identify ConceptMaps referenced as secondary other-map targets when url is omitted
	secondaryURLs := make(map[string]bool)
	if cmURL == "" && cmID == "" && len(cmMaps) > 1 {
		for _, m := range cmMaps {
			groups, _ := m["group"].([]any)
			for _, rawG := range groups {
				if gm, ok := rawG.(map[string]any); ok {
					if unm, ok := gm["unmapped"].(map[string]any); ok && strings.EqualFold(strField(unm, "mode"), "other-map") {
						otherRef := firstNonEmpty(strField(unm, "url"), strField(unm, "otherMap"))
						otherBase, _ := canonicalSplit(otherRef)
						if otherBase != "" {
							secondaryURLs[otherBase] = true
						}
					}
				}
			}
		}
	}

	var errorMsgs []string
	errorSeen := make(map[string]bool)
	addErrorMsg := func(msg string) {
		if msg != "" && !errorSeen[msg] {
			errorSeen[msg] = true
			errorMsgs = append(errorMsgs, msg)
		}
	}
	var usedConceptMaps []string
	addUsedCM := func(c string) {
		if c != "" {
			usedConceptMaps = appendUniqueString(usedConceptMaps, c)
		}
	}

	validateTargetInCS := func(tgtSys, tgtCode string, currentDisp string) string {
		if tgtSys == "" || tgtCode == "" {
			return currentDisp
		}
		csMeta, csConcepts, csErr := s.resolveCodeSystemFull(ctx, tenant, "", tgtSys, nil)
		if csErr != nil {
			return currentDisp
		}
		foundCS, ok := codeExistsInCS(csConcepts, tgtCode, csMeta.isCaseSensitive())
		if !ok {
			addErrorMsg(fmt.Sprintf("Target code '%s' is not in CodeSystem '%s'", tgtCode, tgtSys))
			return currentDisp
		}
		if currentDisp == "" && foundCS.Display != "" {
			return foundCS.Display
		}
		return currentDisp
	}

	var matchParts []map[string]any
	hasPositiveMatch := false

	appendMatch := func(originCanon, grpSrc, srcCode, srcDisp, srcComment, grpTgt, tgtCode, tgtDisp, tgtComment, eqR4 string, isNoMap, isReverse bool) {
		if isNoMap || eqR4 == "unmatched" {
			parts := []map[string]any{
				{"name": "noMap", "valueBoolean": true},
			}
			if originCanon != "" {
				parts = append(parts,
					map[string]any{"name": "originMap", "valueCanonical": originCanon},
					map[string]any{"name": "source", "valueCanonical": originCanon},
				)
			}
			if srcComment != "" {
				parts = append(parts, map[string]any{"name": "sourceComment", "valueString": srcComment})
			}
			srcConcept := map[string]any{"code": srcCode}
			if grpSrc != "" {
				srcConcept["system"] = grpSrc
			}
			parts = append(parts, map[string]any{"name": "sourceConcept", "valueCoding": srcConcept})
			matchParts = append(matchParts, map[string]any{"name": "match", "part": parts})
			return
		}

		if isReverse {
			// Emit target concept and sourceConcept per HL7 txTests R4 reverse expectations
			tgtConcept := map[string]any{"code": tgtCode}
			if grpTgt != "" {
				tgtConcept["system"] = grpTgt
			}
			if tgtDisp != "" {
				tgtConcept["display"] = tgtDisp
			}
			parts := []map[string]any{
				{"name": "concept", "valueCoding": tgtConcept},
				{"name": "equivalence", "valueCode": invertEquivalence(eqR4)},
			}
			if originCanon != "" {
				parts = append(parts,
					map[string]any{"name": "originMap", "valueCanonical": originCanon},
					map[string]any{"name": "source", "valueCanonical": originCanon},
				)
			}
			if srcComment != "" {
				parts = append(parts, map[string]any{"name": "sourceComment", "valueString": srcComment})
			}
			srcConcept := map[string]any{"code": srcCode}
			if grpSrc != "" {
				srcConcept["system"] = grpSrc
			}
			parts = append(parts, map[string]any{"name": "sourceConcept", "valueCoding": srcConcept})
			if tgtComment != "" {
				parts = append(parts, map[string]any{"name": "targetComment", "valueString": tgtComment})
			}
			matchParts = append(matchParts, map[string]any{"name": "match", "part": parts})
			if eqR4 != "disjoint" && eqR4 != "unmatched" {
				hasPositiveMatch = true
			}
			return
		}

		disp := validateTargetInCS(grpTgt, tgtCode, tgtDisp)
		tgtConcept := map[string]any{"code": tgtCode}
		if grpTgt != "" {
			tgtConcept["system"] = grpTgt
		}
		if disp != "" {
			tgtConcept["display"] = disp
		}
		parts := []map[string]any{
			{"name": "concept", "valueCoding": tgtConcept},
			{"name": "equivalence", "valueCode": eqR4},
		}
		if originCanon != "" {
			parts = append(parts,
				map[string]any{"name": "originMap", "valueCanonical": originCanon},
				map[string]any{"name": "source", "valueCanonical": originCanon},
			)
		}
		if srcComment != "" {
			parts = append(parts, map[string]any{"name": "sourceComment", "valueString": srcComment})
		}
		srcConcept := map[string]any{"code": srcCode}
		if grpSrc != "" {
			srcConcept["system"] = grpSrc
		}
		parts = append(parts, map[string]any{"name": "sourceConcept", "valueCoding": srcConcept})
		if tgtComment != "" {
			parts = append(parts, map[string]any{"name": "targetComment", "valueString": tgtComment})
		}
		matchParts = append(matchParts, map[string]any{"name": "match", "part": parts})
		if eqR4 != "disjoint" && eqR4 != "unmatched" {
			hasPositiveMatch = true
		}
	}

	isCodeInSourceScope := func(cmMap map[string]any, sys, code string) bool {
		srcScope := firstNonEmpty(strField(cmMap, "sourceUri"), strField(cmMap, "sourceCanonical"), strField(cmMap, "sourceScopeUri"), strField(cmMap, "sourceScopeCanonical"))
		if srcScope == "" {
			return true
		}
		_, vsConcepts, vsErr := s.evaluateValueSetFull(ctx, tenant, "", srcScope, nil, 0, false)
		if vsErr != nil {
			return true
		}
		return findConceptMatchInSlice(vsConcepts, sys, code, true) != nil
	}

	var translateWithMap func(cmMap map[string]any, originCanon string, depth int, isChained bool)
	translateWithMap = func(cmMap map[string]any, originCanon string, depth int, isChained bool) {
		if cmMap == nil || depth > 4 {
			return
		}
		thisCanon := cmCanonical(cmMap)
		if originCanon == "" {
			originCanon = thisCanon
		}
		if isChained && thisCanon != "" {
			addUsedCM(thisCanon)
		}
		groups, _ := cmMap["group"].([]any)
		for _, rawG := range groups {
			gm, ok := rawG.(map[string]any)
			if !ok {
				continue
			}
			grpSrc := strField(gm, "source")
			grpTgt := strField(gm, "target")
			elements, _ := gm["element"].([]any)

			// 1. targetcode lookup mode (reverse=false with targetcode)
			if targetCode != "" && len(srcCodings) == 0 && !reverse {
				reqSys := params["system"]
				if reqSys != "" && grpSrc != "" && !strings.EqualFold(reqSys, grpSrc) {
					continue
				}
				if targetSystem != "" && grpTgt != "" && !strings.EqualFold(targetSystem, grpTgt) {
					continue
				}
				for _, rawEl := range elements {
					elm, ok := rawEl.(map[string]any)
					if !ok {
						continue
					}
					elCode := strField(elm, "code")
					elDisp := strField(elm, "display")
					srcComment := extractElementComment(elm)
					targets, _ := elm["target"].([]any)
					for _, rawTgt := range targets {
						tm, ok := rawTgt.(map[string]any)
						if !ok {
							continue
						}
						tCode := strField(tm, "code")
						if !strings.EqualFold(tCode, targetCode) {
							continue
						}
						eqR4 := r5ToR4Equivalence(firstNonEmpty(strField(tm, "equivalence"), strField(tm, "relationship"), "equivalent"))
						appendMatch(originCanon, grpSrc, elCode, elDisp, srcComment, grpTgt, tCode, strField(tm, "display"), strField(tm, "comment"), eqR4, false, false)
					}
				}
				continue
			}

			for _, cand := range srcCodings {
				if reverse {
					// Reverse translates from cand.System (target) -> targetSystem (source)
					if cand.System != "" && grpTgt != "" && !strings.EqualFold(cand.System, grpTgt) {
						continue
					}
					if targetSystem != "" && grpSrc != "" && !strings.EqualFold(targetSystem, grpSrc) {
						continue
					}
					for _, rawEl := range elements {
						elm, ok := rawEl.(map[string]any)
						if !ok {
							continue
						}
						elCode := strField(elm, "code")
						elDisp := strField(elm, "display")
						srcComment := extractElementComment(elm)
						targets, _ := elm["target"].([]any)
						for _, rawTgt := range targets {
							tm, ok := rawTgt.(map[string]any)
							if !ok {
								continue
							}
							tCode := strField(tm, "code")
							if !strings.EqualFold(tCode, cand.Code) {
								continue
							}
							eqR4 := r5ToR4Equivalence(firstNonEmpty(strField(tm, "equivalence"), strField(tm, "relationship"), "equivalent"))
							appendMatch(originCanon, grpSrc, elCode, elDisp, srcComment, grpTgt, tCode, strField(tm, "display"), strField(tm, "comment"), eqR4, false, true)
						}
					}
					continue
				}

				// Forward mode
				if cand.System != "" && grpSrc != "" && !strings.EqualFold(cand.System, grpSrc) {
					continue
				}
				if targetSystem != "" && grpTgt != "" && !strings.EqualFold(targetSystem, grpTgt) {
					continue
				}
				matchedElement := false
				for _, rawEl := range elements {
					elm, ok := rawEl.(map[string]any)
					if !ok {
						continue
					}
					elCode := strField(elm, "code")
					if !strings.EqualFold(elCode, cand.Code) {
						continue
					}
					matchedElement = true
					elDisp := strField(elm, "display")
					srcComment := extractElementComment(elm)
					isNoMap, _ := elm["noMap"].(bool)
					targets, _ := elm["target"].([]any)
					if isNoMap || len(targets) == 0 {
						appendMatch(originCanon, grpSrc, elCode, elDisp, srcComment, grpTgt, "", "", "", "unmatched", true, false)
						continue
					}
					for _, rawTgt := range targets {
						tm, ok := rawTgt.(map[string]any)
						if !ok {
							continue
						}
						tCode := strField(tm, "code")
						eqR4 := r5ToR4Equivalence(firstNonEmpty(strField(tm, "equivalence"), strField(tm, "relationship"), "equivalent"))
						appendMatch(originCanon, grpSrc, elCode, elDisp, srcComment, grpTgt, tCode, strField(tm, "display"), strField(tm, "comment"), eqR4, eqR4 == "unmatched" || tCode == "", false)
					}
				}

				if !matchedElement {
					if unm, ok := gm["unmapped"].(map[string]any); ok {
						if !isCodeInSourceScope(cmMap, grpSrc, cand.Code) {
							continue
						}
						mode := strings.ToLower(strField(unm, "mode"))
						switch mode {
						case "fixed":
							uCode := strField(unm, "code")
							uDisp := strField(unm, "display")
							uEqRaw := firstNonEmpty(extractUnmappedRelExt(unm), strField(unm, "equivalence"), strField(unm, "relationship"), "relatedto")
							uEqR4 := r5ToR4Equivalence(uEqRaw)
							if uCode != "" {
								appendMatch(originCanon, grpSrc, cand.Code, cand.Display, "", grpTgt, uCode, uDisp, "", uEqR4, false, false)
							}
						case "other-map":
							otherRef := firstNonEmpty(strField(unm, "url"), strField(unm, "otherMap"))
							otherBase, _ := canonicalSplit(otherRef)
							if nextMap := allMapsByURL[otherRef]; nextMap != nil {
								translateWithMap(nextMap, originCanon, depth+1, true)
							} else if nextMap := allMapsByURL[otherBase]; nextMap != nil {
								translateWithMap(nextMap, originCanon, depth+1, true)
							}
						}
					}
				}
			}
		}
	}

	for _, cmMap := range cmMaps {
		if cmURL == "" && cmID == "" && secondaryURLs[strField(cmMap, "url")] {
			continue
		}
		translateWithMap(cmMap, cmCanonical(cmMap), 0, false)
	}

	// Fallback to built-in ConceptMap entries if no dynamic ConceptMap resource matched
	if len(matchParts) == 0 && len(cmMaps) == 0 {
		for _, cand := range srcCodings {
			for _, entry := range builtInConceptMaps {
				if cmURL != "" && !strings.EqualFold(entry.MapURL, baseCMURL) {
					continue
				}
				srcSys, srcCode := entry.SourceSystem, entry.SourceCode
				tgtSys, tgtCode, tgtDisp := entry.TargetSystem, entry.TargetCode, entry.TargetDisp
				if reverse {
					srcSys, srcCode = entry.TargetSystem, entry.TargetCode
					tgtSys, tgtCode, tgtDisp = entry.SourceSystem, entry.SourceCode, entry.SourceDisp
				}
				if !strings.EqualFold(srcCode, cand.Code) {
					continue
				}
				if cand.System != "" && srcSys != "" && !strings.EqualFold(cand.System, srcSys) {
					continue
				}
				if targetSystem != "" && tgtSys != "" && !strings.EqualFold(tgtSys, targetSystem) {
					continue
				}
				eq := entry.Equivalence
				if reverse {
					eq = invertEquivalence(eq)
				}
				conceptCoding := map[string]any{"code": tgtCode}
				if tgtSys != "" {
					conceptCoding["system"] = tgtSys
				}
				if tgtDisp != "" {
					conceptCoding["display"] = tgtDisp
				}
				parts := []map[string]any{
					{"name": "concept", "valueCoding": conceptCoding},
					{"name": "equivalence", "valueCode": eq},
				}
				if entry.MapURL != "" {
					parts = append(parts,
						map[string]any{"name": "originMap", "valueCanonical": entry.MapURL},
						map[string]any{"name": "source", "valueCanonical": entry.MapURL},
					)
				}
				if !reverse {
					sc := map[string]any{"code": srcCode}
					if srcSys != "" {
						sc["system"] = srcSys
					}
					parts = append(parts, map[string]any{"name": "sourceConcept", "valueCoding": sc})
				}
				matchParts = append(matchParts, map[string]any{"name": "match", "part": parts})
				hasPositiveMatch = true
			}
		}
	}

	var outParams []map[string]any
	for _, em := range errorMsgs {
		outParams = append(outParams, map[string]any{"name": "error", "valueString": em})
	}
	outParams = append(outParams, matchParts...)
	if len(matchParts) == 0 {
		dispCode := targetCode
		dispSys := params["system"]
		if len(srcCodings) > 0 {
			dispCode = srcCodings[0].Code
			dispSys = srcCodings[0].System
		}
		msg := fmt.Sprintf("No translation found for code '%s' from '%s' to '%s'", dispCode, firstNonEmpty(dispSys, "unknown"), firstNonEmpty(targetSystem, "unknown"))
		outParams = append(outParams, map[string]any{"name": "message", "valueString": msg})
	}
	outParams = append(outParams, map[string]any{"name": "result", "valueBoolean": hasPositiveMatch})
	for _, u := range usedConceptMaps {
		outParams = append(outParams, map[string]any{"name": "used-conceptmap", "valueUri": u})
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    outParams,
	})
}

func extractElementComment(elm map[string]any) string {
	rawExt, ok := elm["extension"].([]any)
	if !ok {
		return ""
	}
	for _, re := range rawExt {
		if em, ok := re.(map[string]any); ok {
			if strings.HasSuffix(strField(em, "url"), "ConceptMap.group.element.comment") {
				if v := strField(em, "valueString"); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func extractUnmappedRelExt(unm map[string]any) string {
	rawExt, ok := unm["extension"].([]any)
	if !ok {
		return ""
	}
	for _, re := range rawExt {
		if em, ok := re.(map[string]any); ok {
			if strings.HasSuffix(strField(em, "url"), "ConceptMap.group.unmapped.relationship") {
				if v := strField(em, "valueCode"); v != "" {
					return v
				}
			}
		}
	}
	return ""
}
