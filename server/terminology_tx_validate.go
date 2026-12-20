package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// buildValidationOutcome builds a Parameters OperationOutcome issue entry with tx-issue-type coding.
func makeValidationIssue(severity, code, txCode, msgID, text, expr string) map[string]any {
	issue := map[string]any{
		"severity": severity,
		"code":     code,
	}
	if msgID != "" {
		issue["extension"] = []map[string]any{
			{"url": txOperationOutcomeMessageIDExt, "valueString": msgID},
		}
	}
	details := map[string]any{"text": text}
	if txCode != "" {
		details["coding"] = []map[string]any{
			{"system": txIssueTypeSystem, "code": txCode},
		}
	}
	issue["details"] = details
	if expr != "" {
		issue["location"] = []string{expr}
		issue["expression"] = []string{expr}
	}
	return issue
}

// evaluateValidateCode performs spec-compliant ValueSet/$validate-code or CodeSystem/$validate-code.
func (s *Server) evaluateValidateCode(ctx context.Context, tenant, mode, resID, resURL string, inlineRes map[string]any, req txRequestParams) (map[string]any, *txEvalError) {
	ec := txEvalContextFrom(ctx)
	if ec == nil {
		ec = req.evalContext()
		ctx = withTxEvalContext(ctx, ec)
	}

	// Build candidate codings from codeableConcept, coding, or scalar code/system/version/display
	type candidateCoding struct {
		System   string
		Version  string
		Code     string
		Display  string
		BaseExpr string // "", "Coding", or "CodeableConcept.coding[i]"
	}
	exprFor := func(base, field string) string {
		if base == "" {
			if field == "" {
				return "code"
			}
			return field
		}
		if field == "" {
			return base
		}
		return base + "." + field
	}
	var candidates []candidateCoding
	hasCC := req.CodeableConcept != nil
	if hasCC {
		if rawCodings, ok := req.CodeableConcept["coding"].([]any); ok {
			for idx, rc := range rawCodings {
				cm, ok := rc.(map[string]any)
				if !ok {
					continue
				}
				candidates = append(candidates, candidateCoding{
					System:   strField(cm, "system"),
					Version:  strField(cm, "version"),
					Code:     strField(cm, "code"),
					Display:  strField(cm, "display"),
					BaseExpr: fmt.Sprintf("CodeableConcept.coding[%d]", idx),
				})
			}
		}
	} else if req.Coding != nil {
		candidates = append(candidates, candidateCoding{
			System:   strField(req.Coding, "system"),
			Version:  strField(req.Coding, "version"),
			Code:     strField(req.Coding, "code"),
			Display:  strField(req.Coding, "display"),
			BaseExpr: "Coding",
		})
	} else {
		code := req.Values["code"]
		sys := req.Values["system"]
		if mode == "CodeSystem" && sys == "" {
			sys = firstNonEmpty(req.Values["url"], resURL)
		}
		if code != "" {
			candidates = append(candidates, candidateCoding{
				System:   sys,
				Version:  firstNonEmpty(req.Values["systemVersion"], req.Values["version"]),
				Code:     code,
				Display:  req.Values["display"],
				BaseExpr: "",
			})
		}
	}

	if len(candidates) == 0 {
		if hasCC {
			// CodeableConcept with text only and no codings
			return map[string]any{
				"resourceType": "Parameters",
				"parameter": []map[string]any{
					{"name": "codeableConcept", "valueCodeableConcept": req.CodeableConcept},
					{"name": "issues", "resource": map[string]any{
						"resourceType": "OperationOutcome",
						"issue":        []map[string]any{makeValidationIssue("error", "code-invalid", "not-in-vs", "", "No coding provided", "CodeableConcept")},
					}},
					{"name": "message", "valueString": "No coding provided in CodeableConcept"},
					{"name": "result", "valueBoolean": false},
				},
			}, nil
		}
		return nil, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "invalid",
			TxIssueType: "invalid-data",
			Message:     "Unable to find code to validate (looked for coding | codeableConcept | code+system | code+inferSystem in parameters",
		}
	}

	allowAbstract := !strings.EqualFold(req.Values["abstract"], "false")
	activeOnly := strings.EqualFold(req.Values["activeOnly"], "true")
	lenientDisplay := strings.EqualFold(req.Values["lenient-display-validation"], "true")
	dispLang := ec.DisplayLanguage

	// Emit status-check issues (MSG_DEPRECATED, MSG_WITHDRAWN, MSG_EXPERIMENTAL, MSG_DRAFT_SRC_STATUS) if ec recorded warnings
	appendStatusCheckIssues := func(dst []map[string]any) []map[string]any {
		if ec == nil {
			return dst
		}
		for _, u := range ec.WarningDeprecated {
			dst = append(dst, makeValidationIssue("information", "business-rule", "status-check", "MSG_DEPRECATED", fmt.Sprintf("Reference to deprecated resource %s", u), ""))
		}
		for _, u := range ec.WarningWithdrawn {
			dst = append(dst, makeValidationIssue("information", "business-rule", "status-check", "MSG_WITHDRAWN", fmt.Sprintf("Reference to withdrawn resource %s", u), ""))
		}
		for _, u := range ec.WarningExperimental {
			dst = append(dst, makeValidationIssue("information", "business-rule", "status-check", "MSG_EXPERIMENTAL", fmt.Sprintf("Reference to experimental resource %s", u), ""))
		}
		for _, u := range ec.WarningDraft {
			dst = append(dst, makeValidationIssue("information", "business-rule", "status-check", "MSG_DRAFT_SRC_STATUS", fmt.Sprintf("Reference to draft resource %s", u), ""))
		}
		return dst
	}

	// Evaluate CodeSystem/$validate-code
	if mode == "CodeSystem" {
		cand := candidates[0]
		targetURL := firstNonEmpty(resURL, req.Values["url"], cand.System)
		targetVer := firstNonEmpty(req.Values["version"], req.Values["systemVersion"], cand.Version)
		if targetVer != "" && targetURL != "" && !strings.Contains(targetURL, "|") {
			targetURL = targetURL + "|" + targetVer
		}
		if resID == "" && targetURL == "" && inlineRes == nil {
			return nil, &txEvalError{
				HTTPStatus:  http.StatusBadRequest,
				IssueCode:   "required",
				TxIssueType: "invalid-data",
				Message:     "CodeSystem/$validate-code requires 'url' (or 'system'), instance id, or inline CodeSystem",
			}
		}

		csMeta, csConcepts, csErr := s.resolveCodeSystemFull(ctx, tenant, resID, targetURL, inlineRes)
		if csErr != nil {
			// Preserve txClient federation when configured
			if s.txClient != nil && resID == "" && inlineRes == nil && len(ec.TxResources) == 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", targetURL) {
				txParams, txErr := s.txClient.ValidateCodeSystemCode(ctx, req.Values, nil)
				if txErr == nil && txParams != nil {
					return txParams, nil
				}
			}
			// HL7 txTests expects 200 Parameters result=false + issues + x-caused-by-unknown-system when CodeSystem is unknown
			baseSys, _ := canonicalSplit(firstNonEmpty(cand.System, targetURL))
			issues := []map[string]any{makeValidationIssue("error", "not-found", "not-found", csErr.MessageID, csErr.Message, exprFor(cand.BaseExpr, "system"))}
			outP := []map[string]any{
				{"name": "code", "valueCode": cand.Code},
				{"name": "issues", "resource": map[string]any{"resourceType": "OperationOutcome", "issue": issues}},
				{"name": "message", "valueString": csErr.Message},
				{"name": "result", "valueBoolean": false},
			}
			if baseSys != "" {
				outP = append(outP, map[string]any{"name": "system", "valueUri": baseSys})
			}
			if targetVer != "" {
				outP = append(outP, map[string]any{"name": "version", "valueString": targetVer})
			}
			if baseSys != "" {
				outP = append(outP, map[string]any{"name": "x-caused-by-unknown-system", "valueCanonical": targetURL})
			}
			sortValidateParams(outP)
			return map[string]any{"resourceType": "Parameters", "parameter": outP}, nil
		}

		matched, ok := codeExistsInCS(csConcepts, cand.Code, csMeta.isCaseSensitive())
		if !ok && s.txClient != nil && resID == "" && inlineRes == nil && len(ec.TxResources) == 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", targetURL) {
			if txParams, txErr := s.txClient.ValidateCodeSystemCode(ctx, req.Values, nil); txErr == nil && txParams != nil {
				return txParams, nil
			}
		}

		extra := appendStatusCheckIssues(nil)
		return buildSingleValidateResult(matched, ok, cand.Code, csMeta.URL, csMeta.Version, firstNonEmpty(csMeta.Language, "en"), cand.Display, "", dispLang, cand.BaseExpr, csMeta.isCaseSensitive(), allowAbstract, activeOnly, lenientDisplay, extra), nil
	}

	// Evaluate ValueSet/$validate-code
	vsMeta, vsConcepts, vsErr := s.evaluateValueSetFull(ctx, tenant, resID, resURL, inlineRes, 0, false)
	if vsErr != nil {
		// Preserve txClient federation when configured
		if s.txClient != nil && len(ec.TxResources) == 0 {
			localVSMap, needsExt := s.valueSetNeedsExternalFederation(ctx, tenant, resID, resURL, inlineRes)
			if needsExt || vsErr.HTTPStatus == http.StatusNotFound {
				if txParams, txErr := s.validateValueSetViaTxClient(ctx, req.Values, resURL, inlineRes, localVSMap); txErr == nil && txParams != nil {
					return txParams, nil
				}
			}
		}
		if vsErr.MessageID == "UNABLE_TO_HANDLE_SYSTEM_FILTER_WITH_NO_VALUE" || vsErr.MessageID == "VALUESET_CIRCULAR_REFERENCE" || vsErr.MessageID == "VALUESET_SUPPLEMENT_MISSING" || vsErr.IssueCode == "not-supported" {
			return nil, vsErr
		}
		if len(candidates) > 0 && candidates[0].System == "" && vsErr.MessageID == "UNKNOWN_CODESYSTEM" {
			return nil, &txEvalError{
				HTTPStatus:  http.StatusUnprocessableEntity,
				IssueCode:   "not-found",
				TxIssueType: "not-found",
				MessageID:   "UNABLE_TO_INFER_CODESYSTEM_UNKNOWN_SYSTEM",
				Message:     vsErr.Message,
			}
		}
	}

	// Evaluate each candidate coding
	var issues []map[string]any
	if vsErr != nil && (vsErr.MessageID == "VS_EXP_IMPORT_UNK_PINNED" || vsErr.MessageID == "VALUESET_NOT_FOUND") {
		issues = append(issues, makeValidationIssue("error", "not-found", "not-found", "Unable_to_resolve_value_Set_", vsErr.Message, ""))
		if vsErr.MessageID == "VS_EXP_IMPORT_UNK_PINNED" && len(candidates) == 1 {
			cand := candidates[0]
			outP := []map[string]any{
				{"name": "code", "valueCode": cand.Code},
				{"name": "issues", "resource": map[string]any{"resourceType": "OperationOutcome", "issue": issues}},
				{"name": "message", "valueString": vsErr.Message},
				{"name": "result", "valueBoolean": false},
			}
			if cand.System != "" {
				outP = append(outP, map[string]any{"name": "system", "valueUri": cand.System})
				if csMeta, csConcepts, cErr := s.resolveCodeSystemFull(ctx, tenant, "", cand.System, nil); cErr == nil {
					if fc, ok := codeExistsInCS(csConcepts, cand.Code, csMeta.isCaseSensitive()); ok {
						if disp := selectDisplayForLanguage(fc, dispLang); disp != "" {
							outP = append(outP, map[string]any{"name": "display", "valueString": disp})
						}
					}
					if csMeta.Version != "" {
						outP = append(outP, map[string]any{"name": "version", "valueString": csMeta.Version})
					}
				}
			}
			sortValidateParams(outP)
			return map[string]any{"resourceType": "Parameters", "parameter": outP}, nil
		}
	}
	var lastCSMeta txCodeSystemMeta
	var lastFoundCS terminologyConcept
	var lastInCS bool
	var lastCSErr *txEvalError

	for candIdx, cand := range candidates {
		// Handle missing system (inferSystem or ValueSet system inference)
		var matchedVS *terminologyConcept
		var multipleSys []string
		if cand.System == "" {
			matches := findAllConceptMatchesInSlice(vsConcepts, cand.Code, true)
			if len(matches) == 0 {
				// Retry case-insensitively across inferred systems
				matches = findAllConceptMatchesInSlice(vsConcepts, cand.Code, false)
			}
			if len(matches) > 1 {
				seenSys := make(map[string]bool)
				for _, m := range matches {
					if m.System != "" && !seenSys[m.System] {
						seenSys[m.System] = true
						multipleSys = append(multipleSys, m.System)
					}
				}
			}
			if len(multipleSys) == 1 && len(matches) > 0 {
				matchedVS = &matches[0]
			} else if len(matches) == 1 {
				matchedVS = &matches[0]
			}
		} else {
			matchedVS = findConceptMatchInSlice(vsConcepts, cand.System, cand.Code, true)
		}

		// Inspect the CodeSystem directly if known (for caseSensitive, abstract, inactive, status, designations, version)
		var csMeta txCodeSystemMeta
		var csConcepts []terminologyConcept
		var csErr *txEvalError
		sysToCheck := cand.System
		if cand.Version != "" && sysToCheck != "" && !strings.Contains(sysToCheck, "|") {
			sysToCheck = sysToCheck + "|" + cand.Version
		}
		if sysToCheck == "" && matchedVS != nil {
			sysToCheck = matchedVS.System
		}
		if sysToCheck != "" {
			csMeta, csConcepts, csErr = s.resolveCodeSystemFull(ctx, tenant, "", sysToCheck, nil)
		}

		if len(multipleSys) > 1 {
			vsRef := firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL)
			notInVS := fmt.Sprintf("The provided code '%s' was not found in the value set '%s'", cand.Code, vsRef)
			issues = append(issues, makeValidationIssue("error", "code-invalid", "not-in-vs", "None_of_the_provided_codes_are_in_the_value_set_one", notInVS, exprFor(cand.BaseExpr, "code")))
			multiMsg := fmt.Sprintf("Unable to resolve system for code '%s' in value set '%s': multiple matches (%s)", cand.Code, vsRef, strings.Join(multipleSys, ", "))
			issues = append(issues, makeValidationIssue("error", "not-found", "cannot-infer", "Unable_to_resolve_system__value_set_has_multiple_matches", multiMsg, exprFor(cand.BaseExpr, "code")))
			continue
		}

		if csErr != nil {
			if csErr.MessageID == "VALUESET_SUPPLEMENT_MISSING" {
				return nil, csErr
			}
			lastCSErr = csErr
			causedByUnknown := true
			// Emit not-in-vs if the requested system does not match the ValueSet's own unknown system
			if vsErr == nil || !strings.Contains(vsErr.Message, firstNonEmpty(cand.System, sysToCheck)) {
				causedByUnknown = false
				notInVS := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", firstNonEmpty(cand.System, sysToCheck), cand.Code, firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL))
				issues = append(issues, makeValidationIssue("error", "code-invalid", "not-in-vs", "None_of_the_provided_codes_are_in_the_value_set_one", notInVS, exprFor(cand.BaseExpr, "code")))
			}
			issues = append(issues, makeValidationIssue("error", "not-found", "not-found", csErr.MessageID, csErr.Message, exprFor(cand.BaseExpr, "system")))
			if len(candidates) == 1 {
				var msgTexts []string
				for _, iss := range issues {
					if det, ok := iss["details"].(map[string]any); ok {
						if t := strField(det, "text"); t != "" {
							msgTexts = append(msgTexts, t)
						}
					}
				}
				outP := []map[string]any{
					{"name": "code", "valueCode": cand.Code},
					{"name": "issues", "resource": map[string]any{"resourceType": "OperationOutcome", "issue": issues}},
					{"name": "message", "valueString": strings.Join(msgTexts, "; ")},
					{"name": "result", "valueBoolean": false},
				}
				if cand.System != "" {
					outP = append(outP, map[string]any{"name": "system", "valueUri": cand.System})
				}
				if cand.Version != "" {
					outP = append(outP, map[string]any{"name": "version", "valueString": cand.Version})
				}
				if cand.System != "" {
					paramName := "x-caused-by-unknown-system"
					if !causedByUnknown {
						paramName = "x-unknown-system"
					}
					baseCandSys, _ := canonicalSplit(cand.System)
					outP = append(outP, map[string]any{"name": paramName, "valueCanonical": baseCandSys})
				}
				sortValidateParams(outP)
				return map[string]any{"resourceType": "Parameters", "parameter": outP}, nil
			}
			continue
		}

		caseSens := true
		var foundCS terminologyConcept
		inCS := false
		if csErr == nil && sysToCheck != "" {
			caseSens = csMeta.isCaseSensitive()
			foundCS, inCS = codeExistsInCS(csConcepts, cand.Code, caseSens)
		}
		lastCSMeta = csMeta
		lastFoundCS = foundCS
		lastInCS = inCS
		if matchedVS == nil && !caseSens {
			matchedVS = findConceptMatchInSlice(vsConcepts, cand.System, cand.Code, false)
		}

		if matchedVS != nil && (sysToCheck == "" || inCS || !isCompleteCSMeta(csMeta)) {
			c := *matchedVS
			var fragIssues []map[string]any
			if inCS {
				// Enrich with full CS concept metadata
				if c.Version == "" {
					c.Version = csMeta.Version
				}
				if len(foundCS.Designations) > 0 && len(c.Designations) == 0 {
					c.Designations = foundCS.Designations
				}
				c.Abstract = c.Abstract || foundCS.Abstract
				c.Inactive = c.Inactive || foundCS.Inactive
				if c.Status == "" {
					c.Status = foundCS.Status
				}
				if c.Display == "" {
					c.Display = foundCS.Display
				}
			} else if csMeta.Content == "fragment" && sysToCheck != "" {
				fragMsg := fmt.Sprintf("Unknown code '%s' in the CodeSystem '%s' (fragment)", cand.Code, firstNonEmpty(csMeta.canonical(), sysToCheck))
				fragIssues = append(fragIssues, makeValidationIssue("warning", "code-invalid", "invalid-code", "UNKNOWN_CODE_IN_FRAGMENT", fragMsg, exprFor(cand.BaseExpr, "code")))
			}
			fragIssues = appendStatusCheckIssues(fragIssues)
			if c.DeprecatedInVS {
				vsRef := firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL)
				depMsg := fmt.Sprintf("The presence of the concept '%s' in the system '%s' in the value set %s is marked with a status of deprecated and its use should be reviewed", c.Code, firstNonEmpty(c.System, csMeta.URL, cand.System), vsRef)
				fragIssues = append(fragIssues, makeValidationIssue("warning", "business-rule", "code-comment", "CONCEPT_DEPRECATED_IN_VALUESET", depMsg, exprFor(cand.BaseExpr, "code")))
			}
			res := buildSingleValidateResult(c, true, cand.Code, firstNonEmpty(c.System, csMeta.URL, cand.System), firstNonEmpty(c.Version, csMeta.Version), firstNonEmpty(csMeta.Language, "en"), cand.Display, firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL), dispLang, cand.BaseExpr, caseSens, allowAbstract, activeOnly, lenientDisplay, fragIssues)
			if isValidResultParams(res) {
				if hasCC {
					extraIssues := append([]map[string]any(nil), issues...)
					var extraMsgs []string
					// Evaluate remaining codings in CodeableConcept to record this-code-not-in-vs / inactive warnings
					for otherIdx := candIdx + 1; otherIdx < len(candidates); otherIdx++ {
						oc := candidates[otherIdx]
						otherVS := findConceptMatchInSlice(vsConcepts, oc.System, oc.Code, true)
						if otherVS == nil {
							msg := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", firstNonEmpty(oc.System, cand.System), oc.Code, firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL))
							extraIssues = append(extraIssues, makeValidationIssue("information", "code-invalid", "this-code-not-in-vs", "None_of_the_provided_codes_are_in_the_value_set_one", msg, exprFor(oc.BaseExpr, "code")))
						} else if otherVS.Inactive {
							inactMsg := fmt.Sprintf("The concept '%s' has a status of %s and its use should be reviewed", otherVS.Code, firstNonEmpty(otherVS.Status, "inactive"))
							extraIssues = append(extraIssues, makeValidationIssue("warning", "business-rule", "code-comment", "INACTIVE_CONCEPT_FOUND", inactMsg, oc.BaseExpr))
							extraMsgs = append(extraMsgs, inactMsg)
						}
					}
					appendIssuesToParams(res, extraIssues)
					if len(extraMsgs) > 0 {
						pSlice := res["parameter"].([]map[string]any)
						mergedMsg := strings.Join(extraMsgs, "; ")
						hasMsg := false
						for idx := range pSlice {
							if pSlice[idx]["name"] == "message" {
								if prev, ok := pSlice[idx]["valueString"].(string); ok && prev != "" {
									pSlice[idx]["valueString"] = prev + "; " + mergedMsg
								} else {
									pSlice[idx]["valueString"] = mergedMsg
								}
								hasMsg = true
								break
							}
						}
						if !hasMsg {
							pSlice = append(pSlice, map[string]any{"name": "message", "valueString": mergedMsg})
						}
						res["parameter"] = pSlice
					}
					res["parameter"] = append(res["parameter"].([]map[string]any), map[string]any{"name": "codeableConcept", "valueCodeableConcept": req.CodeableConcept})
					sortValidateParams(res["parameter"].([]map[string]any))
				}
				return res, nil
			}
			// Extract issues from this coding failure
			if hasResIssues := extractIssuesFromParams(res); len(hasResIssues) > 0 {
				issues = append(issues, hasResIssues...)
			}
			if len(candidates) == 1 {
				return res, nil
			}
			continue
		}

		// Coding is not in ValueSet (or not in CodeSystem)
		vsDispURL := firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL)
		if !inCS && sysToCheck != "" && csErr == nil {
			if csMeta.Content == "fragment" && vsErr == nil && len(vsConcepts) > 0 {
				// Whole fragment CodeSystem included in ValueSet or non-excluded fragment check: check if ValueSet included the whole system
				fragMsg := fmt.Sprintf("Unknown code '%s' in the CodeSystem '%s' (fragment)", cand.Code, firstNonEmpty(csMeta.canonical(), sysToCheck))
				issues = append(issues, makeValidationIssue("warning", "code-invalid", "invalid-code", "UNKNOWN_CODE_IN_FRAGMENT", fragMsg, exprFor(cand.BaseExpr, "code")))
				outP := []map[string]any{
					{"name": "result", "valueBoolean": true},
					{"name": "issues", "resource": map[string]any{"resourceType": "OperationOutcome", "issue": issues}},
				}
				if hasCC {
					outP = append(outP, map[string]any{"name": "codeableConcept", "valueCodeableConcept": req.CodeableConcept})
				} else {
					outP = append(outP, map[string]any{"name": "code", "valueCode": cand.Code})
				}
				if sysToCheck != "" {
					outP = append(outP, map[string]any{"name": "system", "valueUri": firstNonEmpty(csMeta.URL, cand.System)})
				}
				if csMeta.Version != "" {
					outP = append(outP, map[string]any{"name": "version", "valueString": csMeta.Version})
				}
				sortValidateParams(outP)
				return map[string]any{"resourceType": "Parameters", "parameter": outP}, nil
			}
			notInVS := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", firstNonEmpty(cand.System, sysToCheck), cand.Code, vsDispURL)
			sev := "error"
			txCode := "not-in-vs"
			if hasCC {
				sev = "information"
				txCode = "this-code-not-in-vs"
			}
			issues = append(issues, makeValidationIssue(sev, "code-invalid", txCode, "None_of_the_provided_codes_are_in_the_value_set_one", notInVS, exprFor(cand.BaseExpr, "code")))
			unkID := "Unknown_Code_in"
			if csMeta.Version != "" {
				unkID = "Unknown_Code_in_Version"
			}
			msg := fmt.Sprintf("Unknown code '%s' in the CodeSystem '%s'", cand.Code, firstNonEmpty(csMeta.canonical(), sysToCheck))
			issues = append(issues, makeValidationIssue("error", "code-invalid", "invalid-code", unkID, msg, exprFor(cand.BaseExpr, "code")))
		} else {
			if foundCS.Inactive && !hasCC && (activeOnly || vsExcludesInactive(vsMeta)) {
				statusMsg := fmt.Sprintf("Code '%s' has a status that is excluded from the value set", foundCS.Code)
				issues = append(issues, makeValidationIssue("error", "business-rule", "code-rule", "STATUS_CODE_WARNING_CODE", statusMsg, exprFor(cand.BaseExpr, "code")))
			}
			notInVS := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", firstNonEmpty(cand.System, sysToCheck), cand.Code, vsDispURL)
			sev := "error"
			txCode := "not-in-vs"
			if hasCC {
				sev = "information"
				txCode = "this-code-not-in-vs"
			}
			issues = append(issues, makeValidationIssue(sev, "code-invalid", txCode, "None_of_the_provided_codes_are_in_the_value_set_one", notInVS, exprFor(cand.BaseExpr, "code")))
			if foundCS.Inactive && !hasCC {
				inactMsg := fmt.Sprintf("The concept '%s' has a status of %s and its use should be reviewed", foundCS.Code, firstNonEmpty(foundCS.Status, "inactive"))
				issues = append(issues, makeValidationIssue("warning", "business-rule", "code-comment", "INACTIVE_CONCEPT_FOUND", inactMsg, exprFor(cand.BaseExpr, "")))
			} else if !hasCC && (strings.EqualFold(foundCS.Status, "deprecated") || (foundCS.ExplicitDeprecated != nil && *foundCS.ExplicitDeprecated)) {
				deprMsg := fmt.Sprintf("The concept '%s' has a status of deprecated and its use should be reviewed", foundCS.Code)
				issues = append(issues, makeValidationIssue("warning", "business-rule", "code-comment", "DEPRECATED_CONCEPT_FOUND", deprMsg, ""))
			}
			if !hasCC && cand.Display != "" && !displayMatchesConcept(foundCS, cand.Display, dispLang, lenientDisplay) {
				dispSev := "error"
				if lenientDisplay {
					dispSev = "warning"
				}
				csLang := firstNonEmpty(csMeta.Language, "en")
				lang := firstNonEmpty(dispLang, csLang, "en")
				var validChoices []string
				if foundCS.Display != "" {
					validChoices = append(validChoices, fmt.Sprintf("'%s' (%s)", foundCS.Display, firstNonEmpty(foundCS.Language, csLang, "en")))
				}
				for _, d := range foundCS.Designations {
					if d.Value != "" {
						validChoices = appendUniqueString(validChoices, fmt.Sprintf("'%s' (%s)", d.Value, firstNonEmpty(d.Language, foundCS.Language, csLang, "en")))
					}
				}
				validList := fmt.Sprintf("'%s' (%s)", selectDisplayForLanguage(foundCS, dispLang), lang)
				if len(validChoices) > 0 {
					validList = strings.Join(validChoices, " or ")
				}
				dispMsg := fmt.Sprintf("Wrong Display Name '%s' for %s#%s. Valid display is %s", cand.Display, firstNonEmpty(csMeta.URL, cand.System, sysToCheck), foundCS.Code, validList)
				issues = append(issues, makeValidationIssue(dispSev, "invalid", "invalid-display", "Display_Name_for__should_be_one_of__instead_of", dispMsg, exprFor(cand.BaseExpr, "display")))
			}
		}
	}

	if vsErr != nil && (vsErr.MessageID == "VALUESET_EXPANSION_INCLUDE_UNKNOWN_CODE_ERROR" || vsErr.MessageID == "VALUESET_EXPANSION_FILTER_UNKNOWN_CODE_ERROR" || vsErr.HTTPStatus == http.StatusUnprocessableEntity) {
		issues = append(issues, makeValidationIssue("error", "invalid", "vs-invalid", "VALUESET_INVALID_FOR_VALIDATION", fmt.Sprintf("ValueSet '%s' is invalid for validation: %s", firstNonEmpty(vsMeta.URL, resURL), vsErr.Message), ""))
	}

	if vsErr == nil && s.txClient != nil && len(ec.TxResources) == 0 {
		localVSMap, needsExt := s.valueSetNeedsExternalFederation(ctx, tenant, resID, resURL, inlineRes)
		if needsExt {
			if txParams, txErr := s.validateValueSetViaTxClient(ctx, req.Values, resURL, inlineRes, localVSMap); txErr == nil && txParams != nil {
				return txParams, nil
			}
		}
	}

	// Build failing response for single/multi-coding
	if hasCC {
		vsDispURL := firstNonEmpty(vsMeta.canonical(), vsMeta.URL, resURL)
		ccErrMsg := fmt.Sprintf("None of the codings provided are in the value set '%s'", vsDispURL)
		ccErrIssue := makeValidationIssue("error", "code-invalid", "not-in-vs", "TX_GENERAL_CC_ERROR_MESSAGE", ccErrMsg, "")
		issues = append([]map[string]any{ccErrIssue}, issues...)
	}
	var msgs []string
	for _, iss := range issues {
		sev := strField(iss, "severity")
		if sev == "information" {
			continue
		}
		if det, ok := iss["details"].(map[string]any); ok {
			if t := strField(det, "text"); t != "" {
				msgs = append(msgs, t)
			}
		}
	}
	outP := []map[string]any{
		{"name": "result", "valueBoolean": false},
	}
	if len(candidates) == 1 && !hasCC {
		outP = append(outP, map[string]any{"name": "code", "valueCode": candidates[0].Code})
		if candidates[0].System != "" {
			outP = append(outP, map[string]any{"name": "system", "valueUri": candidates[0].System})
		}
		if lastInCS {
			if disp := selectDisplayForLanguage(lastFoundCS, dispLang); disp != "" {
				outP = append(outP, map[string]any{"name": "display", "valueString": disp})
			}
			if lastFoundCS.Inactive {
				outP = append(outP, map[string]any{"name": "inactive", "valueBoolean": true})
			}
			if !lastFoundCS.Inactive && (strings.EqualFold(lastFoundCS.Status, "deprecated") || (lastFoundCS.ExplicitDeprecated != nil && *lastFoundCS.ExplicitDeprecated)) {
				outP = append(outP, map[string]any{"name": "status", "valueCode": "deprecated"})
			}
		}
		// A code that the code system does not define has no version to report.
		if lastCSErr == nil && lastInCS && lastCSMeta.Version != "" {
			outP = append(outP, map[string]any{"name": "version", "valueString": lastCSMeta.Version})
		} else if candidates[0].Version != "" {
			outP = append(outP, map[string]any{"name": "version", "valueString": candidates[0].Version})
		}
	}
	if hasCC {
		outP = append(outP, map[string]any{"name": "codeableConcept", "valueCodeableConcept": req.CodeableConcept})
		if len(candidates) == 1 && lastInCS {
			if disp := selectDisplayForLanguage(lastFoundCS, dispLang); disp != "" {
				outP = append(outP, map[string]any{"name": "display", "valueString": disp})
			}
		}
	}
	if len(issues) > 0 {
		outP = append(outP, map[string]any{
			"name": "issues",
			"resource": map[string]any{
				"resourceType": "OperationOutcome",
				"issue":        issues,
			},
		})
	}
	if len(msgs) > 0 {
		outP = append(outP, map[string]any{"name": "message", "valueString": strings.Join(msgs, "; ")})
	}
	sortValidateParams(outP)
	return map[string]any{"resourceType": "Parameters", "parameter": outP}, nil
}

func sortValidateParams(params []map[string]any) {
	sort.SliceStable(params, func(i, j int) bool {
		ni, _ := params[i]["name"].(string)
		nj, _ := params[j]["name"].(string)
		return ni < nj
	})
}

func appendIssuesToParams(res map[string]any, extra []map[string]any) {
	if len(extra) == 0 || res == nil {
		return
	}
	params, _ := res["parameter"].([]map[string]any)
	for _, p := range params {
		if p["name"] == "issues" {
			if oo, ok := p["resource"].(map[string]any); ok {
				existing, _ := oo["issue"].([]map[string]any)
				oo["issue"] = append(existing, extra...)
				return
			}
		}
	}
	params = append(params, map[string]any{
		"name": "issues",
		"resource": map[string]any{
			"resourceType": "OperationOutcome",
			"issue":        extra,
		},
	})
	res["parameter"] = params
}

func findAllConceptMatchesInSlice(concepts []terminologyConcept, code string, caseSensitive bool) []terminologyConcept {
	var out []terminologyConcept
	for _, c := range concepts {
		if caseSensitive {
			if c.Code == code {
				out = append(out, c)
			}
		} else if strings.EqualFold(c.Code, code) {
			out = append(out, c)
		}
	}
	return out
}

func isCompleteCSMeta(meta txCodeSystemMeta) bool {
	return meta.Content == "" || meta.Content == "complete"
}

func findConceptMatchInSlice(concepts []terminologyConcept, system, code string, caseSensitive bool) *terminologyConcept {
	for i := range concepts {
		c := &concepts[i]
		if system != "" && c.System != "" && !strings.EqualFold(c.System, system) {
			continue
		}
		if caseSensitive {
			if c.Code == code {
				return c
			}
		} else if strings.EqualFold(c.Code, code) {
			return c
		}
	}
	return nil
}

func isValidResultParams(p map[string]any) bool {
	params, _ := p["parameter"].([]map[string]any)
	for _, item := range params {
		if item["name"] == "result" {
			b, _ := item["valueBoolean"].(bool)
			return b
		}
	}
	return false
}

func extractIssuesFromParams(p map[string]any) []map[string]any {
	params, _ := p["parameter"].([]map[string]any)
	for _, item := range params {
		if item["name"] == "issues" {
			if res, ok := item["resource"].(map[string]any); ok {
				if is, ok := res["issue"].([]map[string]any); ok {
					return is
				}
			}
		}
	}
	return nil
}

func displayMatchesConcept(c terminologyConcept, reqDisplay, dispLang string, lenient bool) bool {
	if reqDisplay == "" {
		return true
	}
	cmp := func(a, b string) bool {
		if lenient {
			return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
		}
		return strings.EqualFold(a, b)
	}
	if dispLang == "" && c.Display != "" && cmp(reqDisplay, c.Display) {
		return true
	}
	langDisp := selectDisplayForLanguage(c, dispLang)
	if langDisp != "" && cmp(reqDisplay, langDisp) {
		return true
	}
	if c.Display != "" && dispLang == "" && cmp(reqDisplay, c.Display) {
		return true
	}
	for _, d := range c.Designations {
		if dispLang == "" || strings.EqualFold(d.Language, dispLang) || strings.HasPrefix(strings.ToLower(d.Language), strings.ToLower(dispLang)+"-") {
			if cmp(reqDisplay, d.Value) {
				return true
			}
		}
	}
	return false
}

func buildSingleValidateResult(c terminologyConcept, found bool, reqCode, sys, ver, csLang, reqDisplay, vsURL, dispLang, baseExpr string, caseSensitive, allowAbstract, activeOnly, lenientDisplay bool, extraIssues []map[string]any) map[string]any {
	issues := append([]map[string]any(nil), extraIssues...)
	var msgs []string
	result := found

	fieldExpr := func(field string) string {
		if baseExpr == "" {
			if field == "" {
				return "code"
			}
			return field
		}
		if field == "" {
			return baseExpr
		}
		return baseExpr + "." + field
	}

	outCode := reqCode
	normalizedCode := ""
	canonicalDisplay := ""
	if found {
		canonicalCode := c.Code
		if !caseSensitive && reqCode != "" && reqCode != canonicalCode {
			outCode = reqCode
			normalizedCode = canonicalCode
			m := fmt.Sprintf("Code '%s' differs in case from canonical code '%s' in %s|%s (insensitive)", reqCode, canonicalCode, sys, ver)
			issues = append(issues, makeValidationIssue("information", "business-rule", "code-rule", "CODE_CASE_DIFFERENCE", m, fieldExpr("code")))
		} else {
			outCode = canonicalCode
		}
		canonicalDisplay = selectDisplayForLanguage(c, dispLang)

		if !allowAbstract && c.Abstract {
			result = false
			m := fmt.Sprintf("The code '%s#%s' is abstract and cannot be used here", sys, c.Code)
			msgs = append(msgs, m)
			issues = append(issues, makeValidationIssue("error", "business-rule", "code-rule", "ABSTRACT_CODE_NOT_ALLOWED", m, fieldExpr("code")))
			if vsURL != "" {
				m2 := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", sys, c.Code, vsURL)
				msgs = append(msgs, m2)
				issues = append(issues, makeValidationIssue("error", "code-invalid", "not-in-vs", "None_of_the_provided_codes_are_in_the_value_set_one", m2, fieldExpr("code")))
			}
		}
		if c.Inactive {
			if activeOnly {
				result = false
				statusMsg := fmt.Sprintf("Code '%s' has a status that is excluded from the value set", c.Code)
				msgs = append(msgs, statusMsg)
				issues = append(issues, makeValidationIssue("error", "business-rule", "code-rule", "STATUS_CODE_WARNING_CODE", statusMsg, fieldExpr("code")))
				if vsURL != "" {
					notInMsg := fmt.Sprintf("The provided code '%s#%s' was not found in the value set '%s'", sys, c.Code, vsURL)
					msgs = append(msgs, notInMsg)
					issues = append(issues, makeValidationIssue("error", "code-invalid", "not-in-vs", "None_of_the_provided_codes_are_in_the_value_set_one", notInMsg, fieldExpr("code")))
				}
				inactMsg := fmt.Sprintf("The concept '%s' has a status of %s and its use should be reviewed", c.Code, firstNonEmpty(c.Status, "inactive"))
				msgs = append(msgs, inactMsg)
				issues = append(issues, makeValidationIssue("warning", "business-rule", "code-comment", "INACTIVE_CONCEPT_FOUND", inactMsg, fieldExpr("")))
			} else {
				m := fmt.Sprintf("The concept '%s' has a status of %s and its use should be reviewed", c.Code, firstNonEmpty(c.Status, "inactive"))
				msgs = append(msgs, m)
				issues = append(issues, makeValidationIssue("warning", "business-rule", "code-comment", "INACTIVE_CONCEPT_FOUND", m, fieldExpr("")))
			}
		} else if strings.EqualFold(c.Status, "deprecated") {
			m := fmt.Sprintf("The concept '%s' is deprecated", c.Code)
			msgs = append(msgs, m)
			issues = append(issues, makeValidationIssue("warning", "business-rule", "code-comment", "DEPRECATED_CONCEPT_FOUND", m, ""))
		}
		if reqDisplay != "" && canonicalDisplay != "" && !displayMatchesConcept(c, reqDisplay, dispLang, lenientDisplay) {
			sev := "error"
			if lenientDisplay {
				sev = "warning"
			} else {
				result = false
			}
			lang := firstNonEmpty(dispLang, csLang, "en")
			var validChoices []string
			if c.Display != "" {
				validChoices = append(validChoices, fmt.Sprintf("'%s' (%s)", c.Display, firstNonEmpty(c.Language, csLang, "en")))
			}
			for _, d := range c.Designations {
				if d.Value != "" {
					validChoices = appendUniqueString(validChoices, fmt.Sprintf("'%s' (%s)", d.Value, firstNonEmpty(d.Language, c.Language, csLang, "en")))
				}
			}
			validList := fmt.Sprintf("'%s' (%s)", canonicalDisplay, lang)
			if len(validChoices) > 0 {
				validList = strings.Join(validChoices, " or ")
			}
			m := fmt.Sprintf("Wrong Display Name '%s' for %s#%s. Valid display is %s", reqDisplay, sys, canonicalCode, validList)
			msgs = append(msgs, m)
			issues = append(issues, makeValidationIssue(sev, "invalid", "invalid-display", "Display_Name_for__should_be_one_of__instead_of", m, fieldExpr("display")))
		}
	} else {
		unkID := "Unknown_Code_in"
		csRef := firstNonEmpty(sys, vsURL)
		if ver != "" {
			unkID = "Unknown_Code_in_Version"
			if sys != "" && !strings.Contains(sys, "|") {
				csRef = sys + "|" + ver
			}
		}
		msg := fmt.Sprintf("Unknown code '%s' in the CodeSystem '%s'", reqCode, csRef)
		msgs = append(msgs, msg)
		issues = append(issues, makeValidationIssue("error", "code-invalid", "invalid-code", unkID, msg, fieldExpr("code")))
	}

	outP := []map[string]any{
		{"name": "code", "valueCode": outCode},
	}
	if canonicalDisplay != "" {
		outP = append(outP, map[string]any{"name": "display", "valueString": canonicalDisplay})
	}
	if found && c.Inactive {
		outP = append(outP, map[string]any{"name": "inactive", "valueBoolean": true})
	}
	if len(issues) > 0 {
		outP = append(outP, map[string]any{
			"name": "issues",
			"resource": map[string]any{
				"resourceType": "OperationOutcome",
				"issue":        issues,
			},
		})
	}
	if len(msgs) > 0 {
		outP = append(outP, map[string]any{"name": "message", "valueString": strings.Join(msgs, "; ")})
	}
	if normalizedCode != "" {
		outP = append(outP, map[string]any{"name": "normalized-code", "valueCode": normalizedCode})
	}
	outP = append(outP, map[string]any{"name": "result", "valueBoolean": result})
	if found && c.Status != "" && !strings.EqualFold(c.Status, "inactive") && (c.Inactive || strings.EqualFold(c.Status, "deprecated")) {
		outP = append(outP, map[string]any{"name": "status", "valueCode": c.Status})
	}
	if sys != "" {
		outP = append(outP, map[string]any{"name": "system", "valueUri": sys})
	}
	if ver != "" {
		outP = append(outP, map[string]any{"name": "version", "valueString": ver})
	}
	sortValidateParams(outP)
	return map[string]any{
		"resourceType": "Parameters",
		"parameter":    outP,
	}
}

func (s *Server) handleBatchValidateCodeImpl(w http.ResponseWriter, r *http.Request, defaultResType string) {
	tenant := r.PathValue("tenant")
	resID := r.PathValue("id")
	topReq := s.extractTerminologyRequest(r, defaultResType)
	if len(topReq.Validations) == 0 {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "required",
			TxIssueType: "invalid-data",
			Message:     "$batch-validate-code requires one or more 'validation' Parameters",
		})
		return
	}

	topCtx := withTxEvalContext(r.Context(), topReq.evalContext())
	outParams := make([]map[string]any, 0, len(topReq.Validations))
	for _, valRes := range topReq.Validations {
		subReq := newTxRequestParams()
		mergeRootIntoTxRequest(&subReq, valRes)
		// Inherit top-level url / system / tx-resource / flags if omitted in item
		for k, v := range topReq.Values {
			if subReq.Values[k] == "" {
				subReq.Values[k] = v
			}
		}
		subReq.TxResources = append(append([]map[string]any(nil), subReq.TxResources...), topReq.TxResources...)
		if subReq.InlineResource == nil {
			subReq.InlineResource = topReq.InlineResource
		}
		targetURL := subReq.Values["url"]
		if defaultResType == "CodeSystem" && targetURL == "" {
			targetURL = subReq.Values["system"]
		}
		subCtx := withTxEvalContext(topCtx, subReq.evalContext())
		resParams, evalErr := s.evaluateValidateCode(subCtx, tenant, defaultResType, resID, targetURL, subReq.InlineResource, subReq)
		if evalErr != nil {
			resParams = evalErr.toOperationOutcome()
		}
		outParams = append(outParams, map[string]any{
			"name":     "validation",
			"resource": resParams,
		})
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    outParams,
	})
}

func upsertConceptProp(props []txPropertyValue, np txPropertyValue) []txPropertyValue {
	for i := range props {
		if strings.EqualFold(props[i].Code, np.Code) {
			props[i] = np
			return props
		}
	}
	return append(props, np)
}

func formatLookupOutput(csMeta txCodeSystemMeta, c terminologyConcept, requestedProps []string, dispLang string, concepts []terminologyConcept, usedSupplements []string) map[string]any {
	byCode := make(map[string]terminologyConcept, len(concepts))
	for _, item := range concepts {
		byCode[item.Code] = item
	}

	hasExplicitProp := func(code string) bool {
		for _, rp := range requestedProps {
			if strings.EqualFold(rp, code) {
				return true
			}
		}
		return false
	}
	hasDeclaredPropCS := func(code string) bool {
		for _, dp := range csMeta.DeclaredProps {
			if strings.EqualFold(dp.Code, code) {
				return true
			}
		}
		return false
	}
	wantProp := func(code string) bool {
		if len(requestedProps) == 0 {
			return true
		}
		for _, rp := range requestedProps {
			if rp == "*" || strings.EqualFold(rp, code) {
				return true
			}
		}
		return false
	}

	out := []map[string]any{
		{"name": "name", "valueString": firstNonEmpty(csMeta.Title, csMeta.Name, csMeta.URL)},
	}
	if csMeta.Version != "" {
		out = append(out, map[string]any{"name": "version", "valueString": csMeta.Version})
	}
	if disp := selectDisplayForLanguage(c, dispLang); disp != "" {
		out = append(out, map[string]any{"name": "display", "valueString": disp})
	}
	if c.Definition != "" && wantProp("definition") {
		out = append(out, map[string]any{"name": "definition", "valueString": c.Definition})
	}
	if c.Abstract || hasExplicitProp("abstract") || (hasExplicitProp("*") && hasDeclaredPropCS("notSelectable")) {
		out = append(out, map[string]any{"name": "abstract", "valueBoolean": c.Abstract})
	}
	if c.System != "" {
		out = append(out, map[string]any{"name": "system", "valueUri": c.System})
	}
	out = append(out, map[string]any{"name": "code", "valueCode": c.Code})
	for _, us := range usedSupplements {
		out = append(out, map[string]any{"name": "used-supplement", "valueCanonical": us})
	}

	if dispLang != "" {
		langLow := strings.ToLower(strings.TrimSpace(dispLang))
		baseLang, _, _ := strings.Cut(langLow, "-")
		matchedLang := csMeta.Language != "" && (strings.EqualFold(csMeta.Language, langLow) || strings.EqualFold(csMeta.Language, baseLang))
		if !matchedLang {
			for _, d := range c.Designations {
				dl := strings.ToLower(strings.TrimSpace(d.Language))
				if dl != "" && (dl == langLow || dl == baseLang || strings.HasPrefix(dl, langLow+"-")) {
					matchedLang = true
					break
				}
			}
		}
		if !matchedLang {
			out = append(out, map[string]any{"name": "warning", "valueString": fmt.Sprintf("Unable to find display for language '%s'", dispLang)})
		}
	}

	// Designations (unless property filter explicitly excludes designation)
	if len(requestedProps) == 0 || wantProp("designation") {
		desigs := append([]txDesignation(nil), c.Designations...)
		if csMeta.Language != "" && c.Display != "" {
			hasPrimary := false
			for _, d := range desigs {
				if strings.EqualFold(firstNonEmpty(d.Language, csMeta.Language), csMeta.Language) && d.Value == c.Display {
					hasPrimary = true
					break
				}
			}
			if !hasPrimary {
				desigs = append(desigs, txDesignation{
					Language: csMeta.Language,
					Value:    c.Display,
				})
			}
		}
		for _, d := range desigs {
			parts := []map[string]any{}
			if d.Language != "" {
				parts = append(parts, map[string]any{"name": "language", "valueCode": d.Language})
			} else if csMeta.Language != "" {
				parts = append(parts, map[string]any{"name": "language", "valueCode": csMeta.Language})
			}
			if len(d.Use) > 0 {
				parts = append(parts, map[string]any{"name": "use", "valueCoding": d.Use})
			}
			if d.Source != "" {
				parts = append(parts, map[string]any{"name": "source", "valueCanonical": d.Source})
			}
			parts = append(parts, map[string]any{"name": "value", "valueString": d.Value})
			out = append(out, map[string]any{"name": "designation", "part": parts})
		}
	}

	// Standard inactive & notSelectable properties (if not overridden by TypedProps)
	emittedInactive := false
	emittedNotSelectable := false
	emittedParent := make(map[string]bool)
	emittedChild := make(map[string]bool)

	for _, tp := range c.TypedProps {
		if tp.ExpandOnly && !hasExplicitProp(tp.Code) {
			continue
		}
		if strings.EqualFold(tp.Code, "inactive") {
			emittedInactive = true
		}
		if strings.EqualFold(tp.Code, "notSelectable") {
			emittedNotSelectable = true
		}
		if strings.EqualFold(tp.Code, "parent") {
			emittedParent[tp.StrValue] = true
		}
		if strings.EqualFold(tp.Code, "child") {
			emittedChild[tp.StrValue] = true
		}
		wantThis := wantProp(tp.Code)
		if !wantThis && (strings.EqualFold(tp.Code, "inactive") || strings.EqualFold(tp.Code, "notSelectable")) {
			if b, ok := tp.RawValue.(bool); ok && b {
				wantThis = true
			}
		}
		if !wantThis {
			continue
		}
		part := []map[string]any{
			{"name": "code", "valueCode": tp.Code},
			{"name": "value", tp.ValueType: tp.RawValue},
		}
		if target, ok := byCode[tp.StrValue]; ok && target.Display != "" && (strings.EqualFold(tp.Code, "parent") || strings.EqualFold(tp.Code, "child")) {
			part = append(part, map[string]any{"name": "description", "valueString": target.Display})
		}
		out = append(out, map[string]any{"name": "property", "part": part})
	}
	for _, ch := range c.ChildCodes {
		if !emittedChild[ch] && wantProp("child") {
			part := []map[string]any{
				{"name": "code", "valueCode": "child"},
				{"name": "value", "valueCode": ch},
			}
			if tc, ok := byCode[ch]; ok && tc.Display != "" {
				part = append(part, map[string]any{"name": "description", "valueString": tc.Display})
			}
			out = append(out, map[string]any{"name": "property", "part": part})
		}
	}
	for _, pa := range c.Parents {
		if !emittedParent[pa] && wantProp("parent") {
			part := []map[string]any{
				{"name": "code", "valueCode": "parent"},
				{"name": "value", "valueCode": pa},
			}
			if tc, ok := byCode[pa]; ok && tc.Display != "" {
				part = append(part, map[string]any{"name": "description", "valueString": tc.Display})
			}
			out = append(out, map[string]any{"name": "property", "part": part})
		}
	}
	if !emittedInactive && wantProp("inactive") {
		out = append(out, map[string]any{
			"name": "property",
			"part": []map[string]any{
				{"name": "code", "valueCode": "inactive"},
				{"name": "value", "valueBoolean": c.Inactive},
			},
		})
	}
	if !emittedNotSelectable && (c.Abstract || hasExplicitProp("notSelectable") || (hasExplicitProp("*") && hasDeclaredPropCS("notSelectable"))) {
		out = append(out, map[string]any{
			"name": "property",
			"part": []map[string]any{
				{"name": "code", "valueCode": "notSelectable"},
				{"name": "value", "valueBoolean": c.Abstract},
			},
		})
	}

	sortValidateParams(out)
	return map[string]any{
		"resourceType": "Parameters",
		"parameter":    out,
	}
}
