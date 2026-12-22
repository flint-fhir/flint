package validation

import (
	"strings"
)

func parseSlicingSpec(elemMap map[string]any) (sdSlicingSpec, bool) {
	sMap, ok := elemMap["slicing"].(map[string]any)
	if !ok || sMap == nil {
		return sdSlicingSpec{}, false
	}
	rules := strings.TrimSpace(extractStringOrWrapped(sMap["rules"]))
	if rules == "" {
		rules = "open"
	}
	ordered, _ := sMap["ordered"].(bool)
	var discs []sdDiscriminator
	if dArr, ok := sMap["discriminator"].([]any); ok {
		for _, dItem := range dArr {
			dm, ok := dItem.(map[string]any)
			if !ok {
				continue
			}
			dt := strings.TrimSpace(extractStringOrWrapped(dm["type"]))
			dp := strings.TrimSpace(extractStringOrWrapped(dm["path"]))
			if dt != "" {
				discs = append(discs, sdDiscriminator{discType: dt, path: dp})
			}
		}
	}
	return sdSlicingSpec{
		discriminators: discs,
		rules:          rules,
		ordered:        ordered,
	}, true
}

func elementMatchesSingleConstraintMap(vals []any, cElem map[string]any) bool {
	if _, fixedVal, hasFixed := extractFixedConstraint(cElem); hasFixed {
		for _, v := range vals {
			if equalFHIRFixed(v, fixedVal) {
				return true
			}
		}
		return false
	}
	if _, patVal, hasPat := extractPatternConstraint(cElem); hasPat {
		for _, v := range vals {
			if matchesFHIRPattern(v, patVal) {
				return true
			}
		}
		return false
	}
	return true
}

func normalizeDiscriminatorElemPath(dPath string) string {
	segs := splitDiscriminatorPath(strings.TrimSpace(dPath))
	var kept []string
	for _, s := range segs {
		s = strings.TrimSpace(s)
		if s == "" || s == "$this" || s == "resolve()" {
			continue
		}
		if strings.HasPrefix(s, "ofType(") && strings.HasSuffix(s, ")") {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) == 0 {
		return "$this"
	}
	return strings.Join(kept, ".")
}

func lookupSliceTargetElement(slice *sdSliceDef, dPath string) map[string]any {
	if dPath != "$this" {
		if ce, ok := slice.children[dPath]; ok {
			return ce
		}
	}
	norm := normalizeDiscriminatorElemPath(dPath)
	if norm == "$this" {
		return slice.rootElem
	}
	if ce, ok := slice.children[norm]; ok {
		return ce
	}
	if ce, ok := slice.children[norm+"[x]"]; ok {
		return ce
	}
	return slice.rootElem
}

func (e *Engine) itemMatchesDiscriminator(item any, slice *sdSliceDef, disc sdDiscriminator) bool {
	dPath := strings.TrimSpace(disc.path)
	if dPath == "" {
		dPath = "$this"
	}

	switch disc.discType {
	case "value", "pattern":
		elemLookupPath := normalizeDiscriminatorElemPath(dPath)
		if elemLookupPath == "$this" {
			if !elementMatchesSingleConstraintMap([]any{item}, slice.rootElem) {
				return false
			}
			// Also check any child fixed/pattern elements defined under slice
			for childRel, childElem := range slice.children {
				_, _, hasF := extractFixedConstraint(childElem)
				_, _, hasP := extractPatternConstraint(childElem)
				if !hasF && !hasP {
					continue
				}
				vals, _ := resolveRelativeValues(item, childRel)
				if len(vals) == 0 || !elementMatchesSingleConstraintMap(vals, childElem) {
					return false
				}
			}
			return true
		}

		// Case 1: Exact child element at dPath/elemLookupPath has fixed[x] or pattern[x]
		matchedConstraint := false
		if childElem, ok := slice.children[elemLookupPath]; ok {
			_, _, hasF := extractFixedConstraint(childElem)
			_, _, hasP := extractPatternConstraint(childElem)
			if hasF || hasP {
				matchedConstraint = true
				vals, _ := resolveRelativeValues(item, dPath)
				if len(vals) == 0 || !elementMatchesSingleConstraintMap(vals, childElem) {
					return false
				}
			}
		}

		// Case 2: Child elements nested beneath elemLookupPath (e.g. dPath="coding", children have "coding.system" & "coding.code")
		prefix := elemLookupPath + "."
		for childRel, childElem := range slice.children {
			if strings.HasPrefix(childRel, prefix) {
				_, _, hasF := extractFixedConstraint(childElem)
				_, _, hasP := extractPatternConstraint(childElem)
				if !hasF && !hasP {
					continue
				}
				matchedConstraint = true
				vals, _ := resolveRelativeValues(item, childRel)
				if len(vals) == 0 || !elementMatchesSingleConstraintMap(vals, childElem) {
					return false
				}
			}
		}

		// Case 3: Ancestor (including slice.rootElem itself!) holds pattern[x]/fixed[x] covering elemLookupPath
		if !matchedConstraint {
			// Check ancestor child paths from longest to shortest, then rootElem
			parts := strings.Split(elemLookupPath, ".")
			for idx := len(parts) - 1; idx >= 1; idx-- {
				ancPath := strings.Join(parts[:idx], ".")
				if ancElem, ok := slice.children[ancPath]; ok {
					_, _, hasF := extractFixedConstraint(ancElem)
					_, _, hasP := extractPatternConstraint(ancElem)
					if hasF || hasP {
						matchedConstraint = true
						vals, _ := resolveRelativeValues(item, ancPath)
						if len(vals) == 0 || !elementMatchesSingleConstraintMap(vals, ancElem) {
							return false
						}
						break
					}
				}
			}
		}
		if !matchedConstraint {
			// Extension shortcut: slice on extension with fixedUri or type.profile when discriminator is url
			if elemLookupPath == "url" {
				if extURL := extractExtensionSliceURL(slice.rootElem); extURL != "" {
					vals, _ := resolveRelativeValues(item, "url")
					if len(vals) == 0 {
						return false
					}
					return strings.TrimSpace(extractStringOrWrapped(vals[0])) == extURL
				}
			}
			_, _, hasRootF := extractFixedConstraint(slice.rootElem)
			_, _, hasRootP := extractPatternConstraint(slice.rootElem)
			if hasRootF || hasRootP {
				return elementMatchesSingleConstraintMap([]any{item}, slice.rootElem)
			}
		}
		return matchedConstraint

	case "type":
		targetElem := lookupSliceTargetElement(slice, dPath)
		vals, ofTypeFilter := resolveRelativeValues(item, dPath)
		if len(vals) == 0 {
			return false
		}
		allowedTypes := extractAllowedElementTypes(targetElem)
		if len(allowedTypes) == 0 && ofTypeFilter != "" {
			allowedTypes = []string{ofTypeFilter}
		}
		if len(allowedTypes) == 0 {
			return false
		}
		for _, v := range vals {
			for _, at := range allowedTypes {
				if itemMatchesFHIRType(v, at) {
					return true
				}
			}
		}
		return false

	case "profile":
		targetElem := lookupSliceTargetElement(slice, dPath)
		vals, _ := resolveRelativeValues(item, dPath)
		if len(vals) == 0 {
			return false
		}
		profs := extractAllowedElementProfiles(targetElem)
		if len(profs) == 0 {
			return false
		}
		for _, v := range vals {
			rawV := v
			if cw, ok := v.(sdChoiceInstance); ok {
				rawV = cw.value
			}
			vm, ok := rawV.(map[string]any)
			if !ok {
				continue
			}
			// Extension profile match via Extension.url
			if extURL := strings.TrimSpace(extractStringOrWrapped(vm["url"])); extURL != "" {
				for _, p := range profs {
					if p == extURL {
						return true
					}
				}
			}
			// Resource meta.profile match or custom StructureDefinition validation
			if meta, okM := vm["meta"].(map[string]any); okM {
				if mpArr, okP := meta["profile"].([]any); okP {
					for _, mp := range mpArr {
						mps := strings.TrimSpace(extractStringOrWrapped(mp))
						for _, p := range profs {
							if mps == p {
								return true
							}
						}
					}
				}
			}
			for _, p := range profs {
				if sd, hasSD := e.lookupCustomStructureDefinition(p); hasSD {
					subOut := &Outcome{}
					rt := strings.TrimSpace(extractStringOrWrapped(vm["resourceType"]))
					e.validateAgainstCustomStructureDefinition(p, sd, rt, vm, subOut)
					if subOut.IsValid() {
						return true
					}
				}
			}
		}
		return false

	case "exists":
		targetElem := lookupSliceTargetElement(slice, dPath)
		vals, _ := resolveRelativeValues(item, dPath)
		maxCard := strings.TrimSpace(extractStringOrWrapped(targetElem["max"]))
		if maxCard == "0" {
			return len(vals) == 0
		}
		return len(vals) > 0
	}

	return false
}

func inferImplicitDiscriminators(slice *sdSliceDef) []sdDiscriminator {
	if extURL := extractExtensionSliceURL(slice.rootElem); extURL != "" {
		return []sdDiscriminator{{discType: "value", path: "url"}}
	}
	if _, _, hasF := extractFixedConstraint(slice.rootElem); hasF {
		return []sdDiscriminator{{discType: "value", path: "$this"}}
	}
	if _, _, hasP := extractPatternConstraint(slice.rootElem); hasP {
		return []sdDiscriminator{{discType: "pattern", path: "$this"}}
	}
	if types := extractAllowedElementTypes(slice.rootElem); len(types) > 0 {
		return []sdDiscriminator{{discType: "type", path: "$this"}}
	}
	var inferred []sdDiscriminator
	for childRel, childElem := range slice.children {
		if _, _, hasF := extractFixedConstraint(childElem); hasF {
			inferred = append(inferred, sdDiscriminator{discType: "value", path: childRel})
		} else if _, _, hasP := extractPatternConstraint(childElem); hasP {
			inferred = append(inferred, sdDiscriminator{discType: "pattern", path: childRel})
		}
	}
	return inferred
}

func (e *Engine) itemMatchesSlice(item any, slice *sdSliceDef, spec sdSlicingSpec) bool {
	discs := spec.discriminators
	if len(discs) == 0 {
		discs = inferImplicitDiscriminators(slice)
	}
	if len(discs) == 0 {
		return false
	}
	for _, d := range discs {
		if !e.itemMatchesDiscriminator(item, slice, d) {
			return false
		}
	}
	return true
}
