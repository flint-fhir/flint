package validation

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ValidateJSONWithProfiles validates a raw JSON byte slice against base FHIR R4 rules,
// optional $validate operation mode ("create", "update", "delete"), and explicit or
// meta.profile-declared US Core v6.1.0 / v7.0.0 StructureDefinition profiles.
func (e *Engine) ValidateJSONWithProfiles(expectedResType string, rawJSON []byte, profiles []string, mode string) *Outcome {
	outcome := NewOutcome()
	if len(rawJSON) == 0 {
		outcome.AddError(CodeStructure, "Payload body is empty")
		return outcome
	}
	var resMap map[string]any
	if err := json.Unmarshal(rawJSON, &resMap); err != nil {
		outcome.AddError(CodeStructure, fmt.Sprintf("Malformed FHIR JSON: %v", err))
		return outcome
	}
	return e.ValidateResourceWithProfiles(expectedResType, resMap, profiles, mode)
}

// ValidateResourceWithProfiles validates an unmarshaled JSON map against base FHIR R4 rules,
// optional $validate operation mode ("create", "update", "delete"), and explicit or
// meta.profile-declared US Core v6.1.0 / v7.0.0 StructureDefinition profiles.
func (e *Engine) ValidateResourceWithProfiles(expectedResType string, resMap map[string]any, profiles []string, mode string) *Outcome {
	if expectedResType == "" && (resMap == nil || resMap["resourceType"] == nil) {
		if lmOutcome, handled := e.validateCRDLogicalModels(resMap, profiles); handled {
			return lmOutcome
		}
	}
	outcome := e.ValidateResource(expectedResType, resMap)
	resTypeStr, _ := resMap["resourceType"].(string)
	if resTypeStr == "" {
		return outcome
	}

	if trimmedMode := strings.ToLower(strings.TrimSpace(mode)); trimmedMode != "" {
		switch trimmedMode {
		case "create":
		case "update", "delete":
			if extractStringOrWrapped(resMap["id"]) == "" {
				outcome.AddError(CodeRequired,
					fmt.Sprintf("Resource id is required when $validate mode is %q", trimmedMode),
					resTypeStr+".id")
			}
		default:
			outcome.AddError(CodeValue,
				fmt.Sprintf("Unsupported $validate mode %q (expected create, update, or delete)", mode),
				resTypeStr)
		}
	}

	var allProfiles []string
	seen := make(map[string]bool)
	metaProfileSeen := make(map[string]bool)
	addProf := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			allProfiles = append(allProfiles, p)
		}
	}
	for _, p := range profiles {
		for part := range strings.SplitSeq(p, ",") {
			addProf(part)
		}
	}
	if metaMap, ok := resMap["meta"].(map[string]any); ok {
		if profArr, ok := metaMap["profile"].([]any); ok {
			for _, item := range profArr {
				rawMetaProf := strings.TrimSpace(extractStringOrWrapped(item))
				if rawMetaProf != "" {
					metaProfileSeen[rawMetaProf] = true
					addProf(rawMetaProf)
				}
			}
		}
	}

	for _, rawProf := range allProfiles {
		baseProf := rawProf
		profVer := ""
		if pipeIdx := strings.IndexByte(rawProf, '|'); pipeIdx != -1 {
			baseProf = strings.TrimSpace(rawProf[:pipeIdx])
			profVer = strings.TrimSpace(rawProf[pipeIdx+1:])
		}
		spec, known := usCoreProfileSpecs[baseProf]
		if !known {
			spec, known = resolveUSQualityCoreProfileSpec(baseProf)
		}
		if !known {
			if after, ok := strings.CutPrefix(baseProf, "http://hl7.org/fhir/StructureDefinition/"); ok {
				targetRT := strings.TrimSpace(after)
				if targetRT == "" || targetRT == "Resource" || targetRT == "DomainResource" {
					continue
				}
				if _, isBaseRT := e.schemas[targetRT]; isBaseRT {
					if targetRT != resTypeStr {
						outcome.AddError(CodeInvariant,
							fmt.Sprintf("Resource of type %q does not conform to profile %q (expected resourceType %q)", resTypeStr, rawProf, targetRT),
							resTypeStr+".resourceType")
					}
					continue
				}
			}
			if sdMap, ok := e.lookupCustomStructureDefinition(rawProf); ok {
				if !metaProfileSeen[rawProf] {
					e.validateAgainstCustomStructureDefinition(rawProf, sdMap, resTypeStr, resMap, outcome)
				}
				continue
			}
			outcome.AddWarning(CodeNotSupported,
				fmt.Sprintf("Profile %q is not registered in the US Core StructureDefinition registry; validated against base %s schema", rawProf, resTypeStr),
				resTypeStr+".meta.profile")
			continue
		}

		if spec.ResourceType != resTypeStr {
			outcome.AddError(CodeInvariant,
				fmt.Sprintf("Resource of type %q does not conform to %s profile %q", resTypeStr, spec.ResourceType, rawProf),
				resTypeStr+".resourceType")
			continue
		}

		for _, reqField := range spec.RequiredFields {
			// US Core v8.0.0 relaxed Patient.gender from mandatory (1..1) to optional (0..1) in favor of us-core-sex.
			if spec.Slug == "us-core-patient" && reqField == "gender" && strings.HasPrefix(profVer, "8.") {
				continue
			}
			if !hasUSCoreRequiredElement(resMap, reqField) {
				exprField := strings.TrimSuffix(reqField, "[x]")
				if idx := strings.IndexByte(exprField, '|'); idx != -1 {
					exprField = exprField[:idx]
				}
				outcome.AddError(CodeRequired,
					fmt.Sprintf("US Core profile %s requires element %q on %s", spec.Slug, reqField, resTypeStr),
					resTypeStr+"."+exprField)
			}
		}

		if spec.CustomCheck != nil {
			spec.CustomCheck(resTypeStr, resMap, outcome)
		}
		if sdMap, ok := e.lookupCustomStructureDefinition(rawProf); ok && !metaProfileSeen[rawProf] {
			e.validateAgainstCustomStructureDefinition(rawProf, sdMap, resTypeStr, resMap, outcome)
		}
	}

	return outcome
}

type usCoreProfileSpec struct {
	Slug           string
	ResourceType   string
	RequiredFields []string
	CustomCheck    func(resType string, resMap map[string]any, outcome *Outcome)
}

func hasUSCoreRequiredElement(resMap map[string]any, fieldSpec string) bool {
	for candidate := range strings.SplitSeq(fieldSpec, "|") {
		candidate = strings.TrimSpace(candidate)
		switch candidate {
		case "effective[x]":
			for _, k := range []string{"effectiveDateTime", "effectivePeriod", "effectiveTiming", "effectiveInstant"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "value[x]":
			for _, k := range []string{
				"valueQuantity", "valueCodeableConcept", "valueString", "valueBoolean",
				"valueInteger", "valueRange", "valueRatio", "valueSampledData",
				"valueTime", "valueDateTime", "valuePeriod",
			} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "medication[x]":
			for _, k := range []string{"medicationCodeableConcept", "medicationReference"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "code[x]":
			for _, k := range []string{"codeCodeableConcept", "codeReference"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "occurrence[x]":
			for _, k := range []string{"occurrenceDateTime", "occurrencePeriod", "occurrenceString"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "performed[x]":
			for _, k := range []string{"performedDateTime", "performedPeriod", "performedString", "performedAge", "performedRange"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		case "class":
			for _, k := range []string{"class", "classValue"} {
				if v, ok := resMap[k]; ok && v != nil && !isEmptyValue(v) {
					return true
				}
			}
		default:
			if v, ok := resMap[candidate]; ok && v != nil && !isEmptyValue(v) {
				return true
			}
		}
	}
	return false
}

func extractCodesFromElement(v any) []string {
	switch val := v.(type) {
	case string:
		if val != "" {
			return []string{val}
		}
	case map[string]any:
		var out []string
		if s := extractStringOrWrapped(val["code"]); s != "" {
			out = append(out, s)
		} else if s := extractStringOrWrapped(val["value"]); s != "" {
			out = append(out, s)
		}
		if codings, ok := val["coding"].([]any); ok {
			for _, item := range codings {
				if cm, ok := item.(map[string]any); ok {
					if c := extractStringOrWrapped(cm["code"]); c != "" {
						out = append(out, c)
					}
				}
			}
		}
		return out
	}
	return nil
}

func categoryContainsCode(resMap map[string]any, wantCode string) bool {
	cats, ok := resMap["category"].([]any)
	if !ok {
		return false
	}
	for _, item := range cats {
		cc, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, code := range extractCodesFromElement(cc) {
			if strings.EqualFold(code, wantCode) {
				return true
			}
		}
	}
	return false
}

func verificationStatusIsEnteredInError(resMap map[string]any) bool {
	vs, ok := resMap["verificationStatus"]
	if !ok || vs == nil {
		return false
	}
	for _, c := range extractCodesFromElement(vs) {
		if strings.EqualFold(c, "entered-in-error") {
			return true
		}
	}
	return false
}

func resolveUSQualityCoreProfileSpec(baseProf string) (usCoreProfileSpec, bool) {
	var slug string
	if s, ok := strings.CutPrefix(baseProf, "http://fhir.org/guides/onc/us-quality-core/StructureDefinition/"); ok {
		slug = strings.TrimSpace(s)
	} else if s, ok := strings.CutPrefix(baseProf, "http://hl7.org/fhir/us/quality-core/StructureDefinition/"); ok {
		slug = strings.TrimSpace(s)
	} else {
		return usCoreProfileSpec{}, false
	}
	switch slug {
	case "us-quality-core-adverseevent":
		return usCoreProfileSpec{Slug: slug, ResourceType: "AdverseEvent", RequiredFields: []string{"actuality", "event", "subject"}}, true
	case "us-quality-core-allergyintolerance":
		return usCoreProfileSpec{Slug: slug, ResourceType: "AllergyIntolerance", RequiredFields: []string{"code", "patient"}}, true
	case "us-quality-core-careplan":
		return usCoreProfileSpec{Slug: slug, ResourceType: "CarePlan", RequiredFields: []string{"text", "status", "intent", "category", "subject"}}, true
	case "us-quality-core-careteam":
		return usCoreProfileSpec{Slug: slug, ResourceType: "CareTeam", RequiredFields: []string{"status", "subject", "participant"}}, true
	case "us-quality-core-communication", "us-quality-core-communicationdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Communication", RequiredFields: []string{"status", "subject"}}, true
	case "us-quality-core-communicationnotdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Communication", RequiredFields: []string{"status", "statusReason", "subject"}}, true
	case "us-quality-core-condition-encounter-diagnosis", "us-quality-core-condition-problems-health-concerns":
		return conditionProfileSpec(slug), true
	case "us-quality-core-coverage":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Coverage", RequiredFields: []string{"status", "beneficiary", "payor"}}, true
	case "us-quality-core-devicerequest", "us-quality-core-devicerequested", "us-quality-core-devicenotrequested", "us-quality-core-deviceprohibited":
		return usCoreProfileSpec{Slug: slug, ResourceType: "DeviceRequest", RequiredFields: []string{"intent", "code[x]", "subject"}}, true
	case "us-quality-core-diagnosticreport-lab", "us-quality-core-diagnosticreport-note":
		return usCoreProfileSpec{Slug: slug, ResourceType: "DiagnosticReport", RequiredFields: []string{"status", "category", "code", "subject"}}, true
	case "us-quality-core-encounter":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Encounter", RequiredFields: []string{"status", "class", "type", "subject"}}, true
	case "us-quality-core-familymemberhistory":
		return usCoreProfileSpec{Slug: slug, ResourceType: "FamilyMemberHistory", RequiredFields: []string{"status", "patient", "relationship"}}, true
	case "us-quality-core-goal":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Goal", RequiredFields: []string{"lifecycleStatus", "description", "subject"}}, true
	case "us-quality-core-imagingstudy":
		return usCoreProfileSpec{Slug: slug, ResourceType: "ImagingStudy", RequiredFields: []string{"status", "subject", "series"}}, true
	case "us-quality-core-immunization", "us-quality-core-immunizationdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Immunization", RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"}}, true
	case "us-quality-core-immunizationnotdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Immunization", RequiredFields: []string{"status", "statusReason", "vaccineCode", "patient"}}, true
	case "us-quality-core-location":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Location", RequiredFields: []string{"name"}}, true
	case "us-quality-core-medicationadministration", "us-quality-core-medicationadministrationdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "MedicationAdministration", RequiredFields: []string{"status", "medication[x]", "subject", "effective[x]"}}, true
	case "us-quality-core-medicationadministrationnotdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "MedicationAdministration", RequiredFields: []string{"status", "statusReason", "medication[x]", "subject", "effective[x]"}}, true
	case "us-quality-core-medicationdispense", "us-quality-core-medicationdispensedone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "MedicationDispense", RequiredFields: []string{"status", "medication[x]", "subject"}}, true
	case "us-quality-core-medicationdispensedeclined":
		return usCoreProfileSpec{Slug: slug, ResourceType: "MedicationDispense", RequiredFields: []string{"status", "medication[x]", "subject"}}, true
	case "us-quality-core-medicationrequest", "us-quality-core-medicationrequested", "us-quality-core-medicationnotrequested", "us-quality-core-medicationprohibited":
		return usCoreProfileSpec{Slug: slug, ResourceType: "MedicationRequest", RequiredFields: []string{"status", "intent", "medication[x]", "subject"}}, true
	case "us-quality-core-nutritionorder":
		return usCoreProfileSpec{Slug: slug, ResourceType: "NutritionOrder", RequiredFields: []string{"status", "intent", "patient", "dateTime"}}, true
	case "us-quality-core-observation-clinical-result", "us-quality-core-observation-lab", "us-quality-core-observation-screening-assessment", "us-quality-core-simple-observation":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Observation", RequiredFields: []string{"status", "category", "code", "subject"}}, true
	case "us-quality-core-observationcancelled":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Observation", RequiredFields: []string{"status", "code", "subject"}}, true
	case "us-quality-core-organization":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Organization", RequiredFields: []string{"active", "name"}}, true
	case "us-quality-core-patient":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Patient", RequiredFields: []string{"identifier", "name"}}, true
	case "us-quality-core-practitioner":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Practitioner", RequiredFields: []string{"identifier", "name"}}, true
	case "us-quality-core-practitionerrole":
		return usCoreProfileSpec{Slug: slug, ResourceType: "PractitionerRole", RequiredFields: []string{"practitioner|organization|code|specialty"}}, true
	case "us-quality-core-procedure", "us-quality-core-proceduredone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Procedure", RequiredFields: []string{"status", "code", "subject", "performed[x]"}}, true
	case "us-quality-core-procedurenotdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Procedure", RequiredFields: []string{"status", "statusReason", "code", "subject"}}, true
	case "us-quality-core-questionnaireresponse":
		return usCoreProfileSpec{Slug: slug, ResourceType: "QuestionnaireResponse", RequiredFields: []string{"status", "questionnaire", "subject"}}, true
	case "us-quality-core-relatedperson":
		return usCoreProfileSpec{Slug: slug, ResourceType: "RelatedPerson", RequiredFields: []string{"patient", "relationship", "name"}}, true
	case "us-quality-core-servicerequest", "us-quality-core-servicerequested", "us-quality-core-servicenotrequested", "us-quality-core-serviceprohibited":
		return usCoreProfileSpec{Slug: slug, ResourceType: "ServiceRequest", RequiredFields: []string{"status", "intent", "code", "subject"}}, true
	case "us-quality-core-task", "us-quality-core-taskdone":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Task", RequiredFields: []string{"status", "intent", "code"}}, true
	case "us-quality-core-taskrejected":
		return usCoreProfileSpec{Slug: slug, ResourceType: "Task", RequiredFields: []string{"status", "statusReason", "intent", "code"}}, true
	default:
		return usCoreProfileSpec{}, false
	}
}

func (e *Engine) validateCRDLogicalModels(resMap map[string]any, profiles []string) (*Outcome, bool) {
	var matched []string
	for _, rawP := range profiles {
		for p := range strings.SplitSeq(rawP, ",") {
			p = strings.TrimSpace(p)
			if pipeIdx := strings.IndexByte(p, '|'); pipeIdx != -1 {
				p = strings.TrimSpace(p[:pipeIdx])
			}
			if strings.HasPrefix(p, "http://hl7.org/fhir/us/davinci-crd/StructureDefinition/CRDHooks") {
				matched = append(matched, p)
			}
		}
	}
	if len(matched) == 0 {
		return nil, false
	}
	outcome := NewOutcome()
	if resMap == nil {
		outcome.AddError(CodeRequired, "CRD Logical Model payload must be a JSON object")
		return outcome, true
	}
	for _, prof := range matched {
		slug := strings.TrimPrefix(prof, "http://hl7.org/fhir/us/davinci-crd/StructureDefinition/")
		switch slug {
		case "CRDHooksRequest":
			for _, reqKey := range []string{"hook", "hookInstance", "context"} {
				if v, ok := resMap[reqKey]; !ok || v == nil || isEmptyValue(v) {
					outcome.AddError(CodeRequired, fmt.Sprintf("CRDHooksRequest requires %q", reqKey), "CRDHooksRequest."+reqKey)
				}
			}
		case "CRDHooksResponseBase":
			_, hasCards := resMap["cards"].([]any)
			_, hasActions := resMap["systemActions"].([]any)
			if !hasCards && !hasActions {
				outcome.AddError(CodeRequired, "CRDHooksResponseBase requires \"cards\" or \"systemActions\" array", slug+".cards")
			}
		case "CRDHooksResponse-additionalOrders",
			"CRDHooksResponse-adjustCoverage",
			"CRDHooksResponse-alternateRequest",
			"CRDHooksResponse-externalReference",
			"CRDHooksResponse-formCompletion",
			"CRDHooksResponse-instructions",
			"CRDHooksResponse-launchSMART":
			if _, ok := resMap["cards"].([]any); !ok {
				outcome.AddError(CodeRequired, fmt.Sprintf("%s requires \"cards\" array", slug), slug+".cards")
			}
		case "CRDHooksResponse-coverageInformation":
			if rawCards, hasCards := resMap["cards"]; hasCards {
				if _, ok := rawCards.([]any); !ok {
					outcome.AddError(CodeRequired, "CRDHooksResponse-coverageInformation \"cards\" must be an array", slug+".cards")
				}
			}
			if v, ok := resMap["systemActions"]; !ok || v == nil || isEmptyValue(v) {
				outcome.AddError(CodeRequired, "CRDHooksResponse-coverageInformation requires non-empty \"systemActions\"", slug+".systemActions")
			}
		default:
			outcome.AddWarning(CodeNotSupported, fmt.Sprintf("Unrecognized CRD Logical Model %q", prof), slug)
		}
	}
	return outcome, true
}

func vitalSignsSpec(slug string, extra func(resType string, resMap map[string]any, outcome *Outcome)) usCoreProfileSpec {
	return usCoreProfileSpec{
		Slug:           slug,
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]", "value[x]|dataAbsentReason|component"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if _, ok := resMap["category"]; ok && !categoryContainsCode(resMap, "vital-signs") {
				outcome.AddError(CodeInvalid,
					fmt.Sprintf("US Core profile %s requires category code 'vital-signs'", slug),
					"Observation.category")
			}
			if extra != nil {
				extra(resType, resMap, outcome)
			}
		},
	}
}

func checkBloodPressureComponents(resType string, resMap map[string]any, outcome *Outcome) {
	comps, ok := resMap["component"].([]any)
	if !ok || len(comps) == 0 {
		outcome.AddError(CodeRequired,
			"US Core blood pressure profile requires systolic (8480-6) and diastolic (8462-4) components",
			"Observation.component")
		return
	}
	hasSystolic := false
	hasDiastolic := false
	for _, c := range comps {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for _, code := range extractCodesFromElement(cm["code"]) {
			switch code {
			case "8480-6":
				hasSystolic = true
			case "8462-4":
				hasDiastolic = true
			}
		}
	}
	if !hasSystolic || !hasDiastolic {
		outcome.AddError(CodeRequired,
			"US Core blood pressure profile requires both systolic (8480-6) and diastolic (8462-4) components",
			"Observation.component")
	}
}

func checkAverageBloodPressureComponents(resType string, resMap map[string]any, outcome *Outcome) {
	comps, ok := resMap["component"].([]any)
	if !ok || len(comps) == 0 {
		outcome.AddError(CodeRequired,
			"US Core average blood pressure profile requires mean systolic (96608-5) and mean diastolic (96609-3) components",
			"Observation.component")
		return
	}
	hasMeanSystolic := false
	hasMeanDiastolic := false
	for _, c := range comps {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for _, code := range extractCodesFromElement(cm["code"]) {
			switch code {
			case "96608-5":
				hasMeanSystolic = true
			case "96609-3":
				hasMeanDiastolic = true
			}
		}
	}
	if !hasMeanSystolic || !hasMeanDiastolic {
		outcome.AddError(CodeRequired,
			"US Core average blood pressure profile requires both mean systolic (96608-5) and mean diastolic (96609-3) components",
			"Observation.component")
	}
}

func conditionV311ProfileSpec(slug string) usCoreProfileSpec {
	return usCoreProfileSpec{
		Slug:           slug,
		ResourceType:   "Condition",
		RequiredFields: []string{"code", "subject"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if !verificationStatusIsEnteredInError(resMap) && !hasUSCoreRequiredElement(resMap, "clinicalStatus") {
				outcome.AddError(CodeRequired,
					fmt.Sprintf("US Core profile %s requires element \"clinicalStatus\" unless verificationStatus is entered-in-error", slug),
					"Condition.clinicalStatus")
			}
		},
	}
}

func c4bbEOBProfileSpec(slug, matchType, matchSubType string) usCoreProfileSpec {
	return usCoreProfileSpec{
		Slug:           slug,
		ResourceType:   "ExplanationOfBenefit",
		RequiredFields: []string{"identifier", "status", "type", "use", "patient", "created", "insurer", "outcome", "insurance"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if use := extractStringOrWrapped(resMap["use"]); use != "" && use != "claim" {
				outcome.AddError(CodeInvalid, fmt.Sprintf("C4BB profile %s requires ExplanationOfBenefit.use = 'claim'", slug), "ExplanationOfBenefit.use")
			}
			if out := extractStringOrWrapped(resMap["outcome"]); out != "" && out != "complete" {
				outcome.AddError(CodeInvalid, fmt.Sprintf("C4BB profile %s requires ExplanationOfBenefit.outcome = 'complete'", slug), "ExplanationOfBenefit.outcome")
			}
			if matchType == "" {
				return
			}
			hasType := false
			for _, c := range extractCodesFromElement(resMap["type"]) {
				if strings.EqualFold(c, matchType) || (matchType == "professional" && strings.EqualFold(c, "vision")) {
					hasType = true
					break
				}
			}
			if !hasType {
				return
			}
			if matchSubType != "" {
				hasSub := false
				for _, sc := range extractCodesFromElement(resMap["subType"]) {
					if strings.EqualFold(sc, matchSubType) {
						hasSub = true
						break
					}
				}
				if !hasSub {
					return
				}
			}
			if matchType == "institutional" && !hasUSCoreRequiredElement(resMap, "diagnosis") {
				outcome.AddError(CodeRequired, fmt.Sprintf("C4BB profile %s requires diagnosis", slug), "ExplanationOfBenefit.diagnosis")
			}
		},
	}
}

func pasBundleProfileSpec(slug string, requireIdentifier bool) usCoreProfileSpec {
	reqs := []string{"type", "timestamp", "entry"}
	if requireIdentifier {
		reqs = append([]string{"identifier"}, reqs...)
	}
	return usCoreProfileSpec{
		Slug:           slug,
		ResourceType:   "Bundle",
		RequiredFields: reqs,
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if bType := extractStringOrWrapped(resMap["type"]); bType != "collection" {
				outcome.AddError(CodeInvalid, fmt.Sprintf("PAS Bundle profile %s requires Bundle.type = 'collection'", slug), "Bundle.type")
			}
		},
	}
}

func conditionProfileSpec(slug string) usCoreProfileSpec {
	return usCoreProfileSpec{
		Slug:           slug,
		ResourceType:   "Condition",
		RequiredFields: []string{"category", "code", "subject"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if !verificationStatusIsEnteredInError(resMap) && !hasUSCoreRequiredElement(resMap, "clinicalStatus") {
				outcome.AddError(CodeRequired,
					fmt.Sprintf("US Core profile %s requires element \"clinicalStatus\" unless verificationStatus is entered-in-error", slug),
					"Condition.clinicalStatus")
			}
		},
	}
}
