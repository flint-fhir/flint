package validation

import (
	"encoding/json"
	"fmt"
	"strings"
)

// validateR4CoreInvariants enforces high-value HL7 FHIR R4 cross-element invariants:
//   - obs-6: dataAbsentReason SHALL only be present if Observation.value[x] is not present
//   - obs-7: If Observation.code is the same as an Observation.component.code then Observation.value[x] SHALL NOT be present
//   - pat-1: Patient.contact SHALL at least contain a contact's details (name, telecom, address) or a reference to an organization
//   - dom-3: Contained resources SHALL be referenced from elsewhere in the resource or refer to the containing resource (#)
//   - bdl-3: Bundle.entry.request is prohibited for document, message, searchset, and collection bundles
func (e *Engine) validateR4CoreInvariants(resTypeStr string, resMap map[string]any, outcome *Outcome) {
	// dom-3 applies to any DomainResource with contained[]
	if containedArr, ok := resMap["contained"].([]any); ok && len(containedArr) > 0 {
		for i, item := range containedArr {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			cid := strings.TrimSpace(extractStringOrWrapped(cm["id"]))
			if cid == "" {
				continue
			}
			targetRef := "#" + cid
			referencedInOuter := containsReferenceStringOutsideContainedID(resMap, targetRef, i)
			refersToContainer := containsReferenceString(cm, "#")
			if !referencedInOuter && !refersToContainer {
				outcome.AddError(CodeInvariant,
					fmt.Sprintf("%s violated invariant dom-3: contained resource %s is neither referenced from elsewhere in the resource nor refers to the containing resource", resTypeStr, targetRef),
					fmt.Sprintf("%s.contained[%d]", resTypeStr, i))
			}
		}
	}

	switch resTypeStr {
	case "Observation":
		hasRootValue := hasAnyValueX(resMap)
		if resMap["dataAbsentReason"] != nil && hasRootValue {
			outcome.AddError(CodeInvariant,
				"Observation violated invariant obs-6: dataAbsentReason SHALL only be present if Observation.value[x] is not present",
				"Observation")
		}
		rootCodings := extractCodingPairsFromElement(resMap["code"])
		if comps, ok := resMap["component"].([]any); ok {
			obs7Triggered := false
			for i, compItem := range comps {
				compMap, ok := compItem.(map[string]any)
				if !ok {
					continue
				}
				if compMap["dataAbsentReason"] != nil && hasAnyValueX(compMap) {
					outcome.AddError(CodeInvariant,
						"Observation.component violated invariant obs-6: dataAbsentReason SHALL only be present if Observation.component.value[x] is not present",
						fmt.Sprintf("Observation.component[%d]", i))
				}
				if hasRootValue && !obs7Triggered && len(rootCodings) > 0 {
					compCodings := extractCodingPairsFromElement(compMap["code"])
					if codingPairsOverlap(rootCodings, compCodings) {
						obs7Triggered = true
						outcome.AddError(CodeInvariant,
							"Observation violated invariant obs-7: If Observation.code is the same as an Observation.component.code then Observation.value[x] SHALL NOT be present",
							"Observation")
					}
				}
			}
		}

	case "Patient":
		if contacts, ok := resMap["contact"].([]any); ok {
			for i, item := range contacts {
				cMap, ok := item.(map[string]any)
				if !ok {
					continue
				}
				hasDetails := hasUSCoreRequiredElement(cMap, "name") ||
					hasUSCoreRequiredElement(cMap, "telecom") ||
					hasUSCoreRequiredElement(cMap, "address") ||
					hasUSCoreRequiredElement(cMap, "organization")
				if !hasDetails {
					outcome.AddError(CodeInvariant,
						"Patient.contact violated invariant pat-1: SHALL at least contain a contact's details (name, telecom, or address) or a reference to an organization",
						fmt.Sprintf("Patient.contact[%d]", i))
				}
			}
		}

	case "Bundle":
		bType := strings.TrimSpace(extractStringOrWrapped(resMap["type"]))
		switch bType {
		case "document", "message", "searchset", "collection":
			if entries, ok := resMap["entry"].([]any); ok {
				for i, item := range entries {
					eMap, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if eMap["request"] != nil {
						outcome.AddError(CodeInvariant,
							fmt.Sprintf("Bundle violated invariant bdl-3: entry.request is prohibited when Bundle.type is %q", bType),
							fmt.Sprintf("Bundle.entry[%d].request", i))
					}
				}
			}
		}
	}
}

func hasAnyValueX(m map[string]any) bool {
	for k, v := range m {
		if strings.HasPrefix(k, "value") && len(k) > len("value") && v != nil {
			return true
		}
	}
	return false
}

type codingPair struct {
	system string
	code   string
}

func extractCodingPairsFromElement(val any) []codingPair {
	m, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	codings, ok := m["coding"].([]any)
	if !ok {
		return nil
	}
	var out []codingPair
	for _, item := range codings {
		cm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		code := strings.TrimSpace(extractStringOrWrapped(cm["code"]))
		if code == "" {
			continue
		}
		sys := strings.TrimSpace(extractStringOrWrapped(cm["system"]))
		out = append(out, codingPair{system: sys, code: code})
	}
	return out
}

func codingPairsOverlap(a, b []codingPair) bool {
	for _, pa := range a {
		for _, pb := range b {
			if pa.code == pb.code && (pa.system == pb.system || pa.system == "" || pb.system == "") {
				return true
			}
		}
	}
	return false
}

func containsReferenceStringOutsideContainedID(root map[string]any, targetRef string, containedIdx int) bool {
	for k, v := range root {
		if k == "contained" {
			if arr, ok := v.([]any); ok {
				for idx, item := range arr {
					if idx == containedIdx {
						continue
					}
					if containsReferenceString(item, targetRef) {
						return true
					}
				}
			}
			continue
		}
		if containsReferenceString(v, targetRef) {
			return true
		}
	}
	return false
}

func containsReferenceString(v any, targetRef string) bool {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val) == targetRef || strings.Contains(val, targetRef)
	case map[string]any:
		for k, child := range val {
			if k == "reference" || k == "url" || k == "valueUri" || k == "valueCanonical" {
				if s := strings.TrimSpace(extractStringOrWrapped(child)); s == targetRef {
					return true
				}
			}
			if containsReferenceString(child, targetRef) {
				return true
			}
		}
	case []any:
		for _, item := range val {
			if containsReferenceString(item, targetRef) {
				return true
			}
		}
	}
	return false
}

var ignoredBaseConstraintKeys = map[string]bool{
	"ele-1": true,
	"ext-1": true,
	"dom-1": true,
	"dom-2": true,
	"dom-3": true,
	"dom-4": true,
	"dom-5": true,
	"dom-6": true,
	"rng-2": true,
}

// validateAgainstCustomStructureDefinition validates a resource against a dynamically
// registered FHIR R4 StructureDefinition (snapshot/differential elements & FHIRPath constraints).
func (e *Engine) validateAgainstCustomStructureDefinition(rawProf string, sdMap map[string]any, resTypeStr string, resMap map[string]any, outcome *Outcome) {
	sdType := strings.TrimSpace(extractStringOrWrapped(sdMap["type"]))
	if sdType != "" && sdType != "Resource" && sdType != "DomainResource" && sdType != resTypeStr {
		outcome.AddError(CodeInvariant,
			fmt.Sprintf("Resource of type %q does not conform to profile %q (expected resourceType %q)", resTypeStr, rawProf, sdType),
			resTypeStr+".resourceType")
		return
	}

	var elements []map[string]any
	appendElements := func(containerKey string) {
		if container, ok := sdMap[containerKey].(map[string]any); ok {
			if arr, ok := container["element"].([]any); ok {
				for _, item := range arr {
					if em, ok := item.(map[string]any); ok {
						elements = append(elements, em)
					}
				}
			}
		}
	}
	// Prefer differential elements if present; also include snapshot elements if differential is absent.
	appendElements("differential")
	if len(elements) == 0 {
		appendElements("snapshot")
	}

	e.evaluateStructureDefinitionElements(rawProf, resTypeStr, resMap, elements, outcome)
}

func extractMinCardinality(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case int64:
		return int(val)
	case json.Number:
		if n, err := val.Int64(); err == nil {
			return int(n)
		}
	}
	return 0
}

func fhirPathResultTruthy(results []any) bool {
	if len(results) == 0 {
		return false
	}
	if len(results) == 1 {
		if b, ok := results[0].(bool); ok {
			return b
		}
	}
	return true
}

func extractExtensionSliceURL(elemMap map[string]any) string {
	if u := strings.TrimSpace(extractStringOrWrapped(elemMap["fixedUri"])); u != "" {
		return u
	}
	if types, ok := elemMap["type"].([]any); ok {
		for _, tItem := range types {
			tm, ok := tItem.(map[string]any)
			if !ok {
				continue
			}
			if profs, ok := tm["profile"].([]any); ok {
				for _, p := range profs {
					if u := strings.TrimSpace(extractStringOrWrapped(p)); u != "" {
						return u
					}
				}
			}
		}
	}
	return ""
}
