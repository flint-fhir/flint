package validation

import (
	"encoding/json"
	"fmt"
	"strings"
)

type sdDiscriminator struct {
	discType string // value, pattern, type, profile, exists
	path     string
}

type sdSlicingSpec struct {
	discriminators []sdDiscriminator
	rules          string // open, closed, openAtEnd
	ordered        bool
}

type sdSliceDef struct {
	name     string
	basePath string
	rootElem map[string]any
	children map[string]map[string]any // relative path under basePath -> ElementDefinition
}

type sdChoiceInstance struct {
	jsonKey  string
	fhirType string
	value    any
}

func (e *Engine) validateElementConstraintsOnContainer(rawProf string, baseExprPath string, relPath string, elemMap map[string]any, container any, outcome *Outcome) {
	containers, leafSeg := resolveParentContainersFromAny(container, relPath)
	if len(containers) == 0 {
		return
	}

	minCard := extractMinCardinality(elemMap["min"])
	maxCard, hasMax := parseMaxCardinality(elemMap["max"])
	fixedKey, fixedVal, hasFixed := extractFixedConstraint(elemMap)
	patKey, patVal, hasPat := extractPatternConstraint(elemMap)
	reqBindingVS := extractRequiredBindingValueSet(elemMap)
	exprField := strings.TrimSuffix(relPath, "[x]")

	var vsCheck func(vsCanonical, system, code string) (bool, bool)
	if reqBindingVS != "" && e != nil && e.opts.EnforceValueSets {
		e.customMu.RLock()
		vsCheck = e.valueSetValidator
		e.customMu.RUnlock()
	}

	for _, parent := range containers {
		vals := stepContainerField(parent, leafSeg)
		count := len(vals)

		if minCard >= 1 && count < minCard {
			outcome.AddError(CodeRequired,
				fmt.Sprintf("Profile %q requires element %q (min=%d, got=%d)", rawProf, exprField, minCard, count),
				baseExprPath+"."+exprField)
		}
		if hasMax && count > maxCard {
			if maxCard == 0 {
				outcome.AddError(CodeStructure,
					fmt.Sprintf("Profile %q prohibits element %q (max=0)", rawProf, exprField),
					baseExprPath+"."+exprField)
			} else {
				outcome.AddError(CodeStructure,
					fmt.Sprintf("Profile %q allows at most %d item(s) for %q (got %d)", rawProf, maxCard, exprField, count),
					baseExprPath+"."+exprField)
			}
		}
		if hasFixed {
			for _, v := range vals {
				if !equalFHIRFixed(v, fixedVal) {
					outcome.AddError(CodeValue,
						formatConstraintValueError(rawProf, baseExprPath+"."+exprField, fixedKey, fixedVal),
						baseExprPath+"."+exprField)
				}
			}
		}
		if hasPat {
			for _, v := range vals {
				if !matchesFHIRPattern(v, patVal) {
					outcome.AddError(CodeValue,
						formatConstraintValueError(rawProf, baseExprPath+"."+exprField, patKey, patVal),
						baseExprPath+"."+exprField)
				}
			}
		}
		if vsCheck != nil {
			for _, v := range vals {
				validateElementRequiredBinding(rawProf, baseExprPath+"."+exprField, reqBindingVS, v, vsCheck, outcome)
			}
		}
	}
}

func extractRequiredBindingValueSet(elemMap map[string]any) string {
	bMap, ok := elemMap["binding"].(map[string]any)
	if !ok {
		return ""
	}
	strength := strings.ToLower(strings.TrimSpace(extractStringOrWrapped(bMap["strength"])))
	if strength != "required" {
		return ""
	}
	return strings.TrimSpace(extractStringOrWrapped(bMap["valueSet"]))
}

func validateElementRequiredBinding(
	rawProf, fullPath, vsCanonical string,
	rawVal any,
	vsCheck func(vsCanonical, system, code string) (bool, bool),
	outcome *Outcome,
) {
	if cw, ok := rawVal.(sdChoiceInstance); ok {
		rawVal = cw.value
	}
	switch v := rawVal.(type) {
	case string:
		code := strings.TrimSpace(v)
		if code == "" {
			return
		}
		if known, valid := vsCheck(vsCanonical, "", code); known && !valid {
			outcome.AddError(CodeInvalid,
				fmt.Sprintf("Profile %q requires %s code %q to belong to ValueSet %q", rawProf, fullPath, code, vsCanonical),
				fullPath)
		}
	case map[string]any:
		// Check CodeableConcept (coding[]) vs single Coding (system + code)
		if codings, hasCodings := v["coding"].([]any); hasCodings {
			anyKnown := false
			anyValid := false
			var badCode string
			for _, item := range codings {
				cm, ok := item.(map[string]any)
				if !ok {
					continue
				}
				sys := strings.TrimSpace(extractStringOrWrapped(cm["system"]))
				code := strings.TrimSpace(extractStringOrWrapped(cm["code"]))
				if code == "" {
					continue
				}
				known, valid := vsCheck(vsCanonical, sys, code)
				if known {
					anyKnown = true
					if valid {
						anyValid = true
						break
					}
					if badCode == "" {
						badCode = code
					}
				}
			}
			if anyKnown && !anyValid {
				outcome.AddError(CodeInvalid,
					fmt.Sprintf("Profile %q requires %s coding (%q) to belong to ValueSet %q", rawProf, fullPath, badCode, vsCanonical),
					fullPath)
			}
			return
		}
		code := strings.TrimSpace(extractStringOrWrapped(v["code"]))
		if code == "" {
			return
		}
		sys := strings.TrimSpace(extractStringOrWrapped(v["system"]))
		if known, valid := vsCheck(vsCanonical, sys, code); known && !valid {
			outcome.AddError(CodeInvalid,
				fmt.Sprintf("Profile %q requires %s coding %q to belong to ValueSet %q", rawProf, fullPath, code, vsCanonical),
				fullPath)
		}
	}
}

func resolveParentContainersFromAny(root any, relPath string) ([]any, string) {
	if cw, ok := root.(sdChoiceInstance); ok {
		root = cw.value
	}
	m, ok := root.(map[string]any)
	if !ok {
		return nil, relPath
	}
	return resolveParentContainers(m, relPath)
}

func formatConstraintValueError(rawProf, fullPath, key string, expected any) string {
	switch v := expected.(type) {
	case string:
		return fmt.Sprintf("Profile %q requires %s to match %s (%q)", rawProf, fullPath, key, v)
	case bool, int, int64, float64, json.Number:
		return fmt.Sprintf("Profile %q requires %s to match %s (%v)", rawProf, fullPath, key, v)
	default:
		return fmt.Sprintf("Profile %q requires %s to match %s", rawProf, fullPath, key)
	}
}

func isExtensionSlicePath(basePath string) bool {
	return strings.HasSuffix(basePath, ".extension") || strings.HasSuffix(basePath, ".modifierExtension")
}

func (e *Engine) evaluateStructureDefinitionElements(rawProf string, resTypeStr string, resMap map[string]any, elements []map[string]any, outcome *Outcome) {
	slicingSpecs := make(map[string]sdSlicingSpec)
	sliceOrder := make(map[string][]*sdSliceDef)
	sliceLookup := make(map[string]*sdSliceDef) // basePath + ":" + sliceName

	var unslicedElements []map[string]any
	seenConstraints := make(map[string]bool)

	var activeSlice *sdSliceDef

	for _, elemMap := range elements {
		elemPath := strings.TrimSpace(extractStringOrWrapped(elemMap["path"]))
		if elemPath == "" {
			elemPath = resTypeStr
		}
		elemID := strings.TrimSpace(extractStringOrWrapped(elemMap["id"]))
		sliceName := strings.TrimSpace(extractStringOrWrapped(elemMap["sliceName"]))

		if spec, hasSlicing := parseSlicingSpec(elemMap); hasSlicing {
			slicingSpecs[elemPath] = spec
			activeSlice = nil
		}

		// Check if this element starts a named slice
		if sliceName != "" {
			key := elemPath + ":" + sliceName
			sd, exists := sliceLookup[key]
			if !exists {
				sd = &sdSliceDef{
					name:     sliceName,
					basePath: elemPath,
					rootElem: elemMap,
					children: make(map[string]map[string]any),
				}
				sliceLookup[key] = sd
				sliceOrder[elemPath] = append(sliceOrder[elemPath], sd)
				if _, hasSpec := slicingSpecs[elemPath]; !hasSpec {
					slicingSpecs[elemPath] = sdSlicingSpec{rules: "open"}
				}
			}
			activeSlice = sd
			continue
		}

		// Check if this element belongs to a slice via ElementDefinition.id (e.g. "Observation.component:systolic.code")
		matchedByID := false
		if colonIdx := strings.IndexByte(elemID, ':'); colonIdx != -1 {
			baseP := elemID[:colonIdx]
			rest := elemID[colonIdx+1:]
			dotIdx := strings.IndexByte(rest, '.')
			if dotIdx != -1 {
				sName := rest[:dotIdx]
				subRel := rest[dotIdx+1:]
				// Strip any nested slice names in subRel if present
				if !strings.Contains(sName, ".") {
					key := baseP + ":" + sName
					if sd, ok := sliceLookup[key]; ok && subRel != "" {
						sd.children[subRel] = elemMap
						matchedByID = true
					}
				}
			}
		}
		if matchedByID {
			continue
		}

		// Or positional child immediately following an active slice root
		if activeSlice != nil {
			if subRel, ok := strings.CutPrefix(elemPath, activeSlice.basePath+"."); ok && subRel != "" {
				activeSlice.children[subRel] = elemMap
				continue
			}
			activeSlice = nil
		}

		// Top-level / unsliced element: evaluate FHIRPath constraints first
		if constraints, ok := elemMap["constraint"].([]any); ok && e.fhirPathEval != nil {
			for _, cItem := range constraints {
				cMap, ok := cItem.(map[string]any)
				if !ok {
					continue
				}
				key := strings.TrimSpace(extractStringOrWrapped(cMap["key"]))
				if ignoredBaseConstraintKeys[key] {
					continue
				}
				expr := strings.TrimSpace(extractStringOrWrapped(cMap["expression"]))
				if expr == "" {
					continue
				}
				dedupKey := elemPath + "|" + key + "|" + expr
				if seenConstraints[dedupKey] {
					continue
				}
				seenConstraints[dedupKey] = true

				human := strings.TrimSpace(extractStringOrWrapped(cMap["human"]))
				if human == "" {
					human = fmt.Sprintf("FHIRPath constraint %q (%s) failed", key, expr)
				}
				severity := strings.ToLower(strings.TrimSpace(extractStringOrWrapped(cMap["severity"])))

				if after, ok := strings.CutPrefix(elemPath, resTypeStr+"."); ok && after != "" {
					vals, _ := resolveRelativeValues(resMap, after)
					if len(vals) == 0 {
						continue
					}
				}
				results := e.fhirPathEval(resMap, expr)
				if !fhirPathResultTruthy(results) {
					msg := fmt.Sprintf("Profile %s constraint %s failed: %s (expression: %s)", rawProf, key, human, expr)
					if severity == "warning" {
						outcome.AddWarning(CodeInvariant, msg, elemPath)
					} else {
						outcome.AddError(CodeInvariant, msg, elemPath)
					}
				}
			}
		}

		unslicedElements = append(unslicedElements, elemMap)
	}

	// 1. Validate all unsliced element constraints (root children & nested dotted paths)
	for _, elemMap := range unslicedElements {
		elemPath := strings.TrimSpace(extractStringOrWrapped(elemMap["path"]))
		relPath, isChild := strings.CutPrefix(elemPath, resTypeStr+".")
		if !isChild || relPath == "" {
			continue
		}
		e.validateElementConstraintsOnContainer(rawProf, resTypeStr, relPath, elemMap, resMap, outcome)
	}

	// 2. Validate all sliced elements (discriminators, slice min/max, slice children, closed/openAtEnd/ordered rules)
	for basePath, slices := range sliceOrder {
		relBasePath, isChild := strings.CutPrefix(basePath, resTypeStr+".")
		if !isChild || relBasePath == "" {
			continue
		}
		spec := slicingSpecs[basePath]
		parentContainers, leafSeg := resolveParentContainers(resMap, relBasePath)

		// If parent container itself is absent, still enforce slice min >= 1 if parent is root
		if len(parentContainers) == 0 {
			continue
		}

		for _, parent := range parentContainers {
			items := stepContainerField(parent, leafSeg)
			sliceCounts := make([]int, len(slices))
			itemMatchedSliceIdx := make([]int, len(items))
			for i := range items {
				itemMatchedSliceIdx[i] = -1
			}

			for itemIdx, item := range items {
				for sIdx, sd := range slices {
					if e.itemMatchesSlice(item, sd, spec) {
						if itemMatchedSliceIdx[itemIdx] == -1 {
							itemMatchedSliceIdx[itemIdx] = sIdx
						}
						sliceCounts[sIdx]++

						// Validate all child constraints of matched slice against this item
						sliceExprPrefix := fmt.Sprintf("%s:%s", strings.TrimSuffix(basePath, "[x]"), sd.name)
						if fixedKey, fixedVal, hasF := extractFixedConstraint(sd.rootElem); hasF && (fixedKey != "fixedUri" || !isExtensionSlicePath(basePath)) {
							if !equalFHIRFixed(item, fixedVal) {
								outcome.AddError(CodeValue,
									fmt.Sprintf("Profile %q slice %q value mismatch", rawProf, sd.name),
									sliceExprPrefix)
							}
						}
						if _, patVal, hasP := extractPatternConstraint(sd.rootElem); hasP {
							if !matchesFHIRPattern(item, patVal) {
								outcome.AddError(CodeValue,
									fmt.Sprintf("Profile %q slice %q pattern mismatch", rawProf, sd.name),
									sliceExprPrefix)
							}
						}
						for childRel, childElem := range sd.children {
							e.validateElementConstraintsOnContainer(rawProf, sliceExprPrefix, childRel, childElem, item, outcome)
						}
					}
				}
			}

			// Check slice min / max cardinalities
			for sIdx, sd := range slices {
				minC := extractMinCardinality(sd.rootElem["min"])
				maxC, hasMaxC := parseMaxCardinality(sd.rootElem["max"])
				sliceExpr := fmt.Sprintf("%s:%s", strings.TrimSuffix(basePath, "[x]"), sd.name)

				if minC >= 1 && sliceCounts[sIdx] < minC {
					outcome.AddError(CodeRequired,
						fmt.Sprintf("Profile %q requires slice %q on %s (min=%d, matched=%d)", rawProf, sd.name, basePath, minC, sliceCounts[sIdx]),
						sliceExpr)
				}
				if hasMaxC && sliceCounts[sIdx] > maxC {
					outcome.AddError(CodeStructure,
						fmt.Sprintf("Profile %q slice %q on %s allows at most %d item(s) (matched=%d)", rawProf, sd.name, basePath, maxC, sliceCounts[sIdx]),
						sliceExpr)
				}
			}

			// Enforce slicing.rules ("closed", "openAtEnd") and slicing.ordered
			switch spec.rules {
			case "closed":
				for itemIdx, matchedIdx := range itemMatchedSliceIdx {
					if matchedIdx == -1 {
						outcome.AddError(CodeStructure,
							fmt.Sprintf("Profile %q closed slicing on %s rejected unmatched element at index %d", rawProf, basePath, itemIdx),
							fmt.Sprintf("%s[%d]", strings.TrimSuffix(basePath, "[x]"), itemIdx))
					}
				}
			case "openAtEnd":
				seenUnmatched := false
				for itemIdx, matchedIdx := range itemMatchedSliceIdx {
					if matchedIdx == -1 {
						seenUnmatched = true
					} else if seenUnmatched {
						outcome.AddError(CodeStructure,
							fmt.Sprintf("Profile %q openAtEnd slicing on %s prohibits matched slice %q at index %d after unmatched element", rawProf, basePath, slices[matchedIdx].name, itemIdx),
							fmt.Sprintf("%s[%d]", strings.TrimSuffix(basePath, "[x]"), itemIdx))
					}
				}
			}

			if spec.ordered {
				maxSliceSeen := -1
				for itemIdx, matchedIdx := range itemMatchedSliceIdx {
					if matchedIdx == -1 {
						continue
					}
					if matchedIdx < maxSliceSeen {
						outcome.AddError(CodeStructure,
							fmt.Sprintf("Profile %q ordered slicing on %s violated at index %d (slice %q appeared out of order)", rawProf, basePath, itemIdx, slices[matchedIdx].name),
							fmt.Sprintf("%s[%d]", strings.TrimSuffix(basePath, "[x]"), itemIdx))
					} else {
						maxSliceSeen = matchedIdx
					}
				}
			}
		}
	}
}
