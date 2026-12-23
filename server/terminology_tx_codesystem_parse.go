package server

import (
	"strconv"
	"strings"
)

// parseCodeSystemMap extracts rich metadata and hierarchical concepts from a FHIR CodeSystem resource map.
func parseCodeSystemMap(csMap map[string]any, fallbackURL string) (txCodeSystemMeta, []terminologyConcept) {
	meta := txCodeSystemMeta{
		ID:               strField(csMap, "id"),
		URL:              firstNonEmpty(strField(csMap, "url"), fallbackURL),
		Version:          strField(csMap, "version"),
		Name:             strField(csMap, "name"),
		Title:            strField(csMap, "title"),
		Status:           strField(csMap, "status"),
		StandardsStatus:  extractStandardsStatusExt(csMap),
		Language:         strField(csMap, "language"),
		Content:          strings.ToLower(strings.TrimSpace(strField(csMap, "content"))),
		HierarchyMeaning: strField(csMap, "hierarchyMeaning"),
		Supplements:      strField(csMap, "supplements"),
	}
	if expVal, ok := csMap["experimental"].(bool); ok {
		meta.Experimental = &expVal
	}
	if meta.Name == "" {
		meta.Name = meta.Title
	}
	if csVal, ok := csMap["caseSensitive"].(bool); ok {
		meta.CaseSensitive = &csVal
	}
	if rawDeclared, ok := csMap["property"].([]any); ok {
		for _, rp := range rawDeclared {
			pm, ok := rp.(map[string]any)
			if !ok {
				continue
			}
			meta.DeclaredProps = append(meta.DeclaredProps, txDeclaredProp{
				Code:        strField(pm, "code"),
				URI:         strField(pm, "uri"),
				Description: strField(pm, "description"),
				Type:        strField(pm, "type"),
			})
		}
	}

	var concepts []terminologyConcept
	childToParents := make(map[string][]string)
	parentToChildren := make(map[string][]string)

	var walk func(list []any, parentCode string)
	walk = func(list []any, parentCode string) {
		for _, item := range list {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			code := strField(cm, "code")
			disp := strField(cm, "display")
			def := strField(cm, "definition")

			var parents []string
			if parentCode != "" {
				parents = append(parents, parentCode)
				parentToChildren[parentCode] = append(parentToChildren[parentCode], code)
			}

			var designations []txDesignation
			if rawDesig, ok := cm["designation"].([]any); ok {
				for _, rd := range rawDesig {
					dm, ok := rd.(map[string]any)
					if !ok {
						continue
					}
					d := txDesignation{
						Language: strField(dm, "language"),
						Value:    strField(dm, "value"),
					}
					if u, ok := dm["use"].(map[string]any); ok {
						d.Use = u
					}
					if rawDExt, ok := dm["extension"].([]any); ok {
						for _, rde := range rawDExt {
							if em, ok := rde.(map[string]any); ok {
								if !strings.Contains(strField(em, "url"), "unknown-extension") {
									d.Extensions = append(d.Extensions, em)
								}
							}
						}
					}
					if d.Value != "" {
						designations = append(designations, d)
					}
				}
			}

			var props map[string]string
			var typedProps []txPropertyValue
			var abstract, inactive bool
			var explicitNS, explicitInact, explicitDepr *bool
			var status, explicitStatus string

			if rawProps, ok := cm["property"].([]any); ok {
				for _, rp := range rawProps {
					pm, ok := rp.(map[string]any)
					if !ok {
						continue
					}
					pCode := strField(pm, "code")
					valType, rawVal, strVal := extractTypedPropertyValue(pm)
					if pCode != "" && valType != "" {
						if props == nil {
							props = make(map[string]string)
						}
						props[pCode] = strVal
						typedProps = append(typedProps, txPropertyValue{
							Code:      pCode,
							ValueType: valType,
							RawValue:  rawVal,
							StrValue:  strVal,
						})
						declURI := meta.propURI(pCode)
						pLow := strings.ToLower(pCode)
						switch {
						case pLow == "parent" || pLow == "subsumedby" || declURI == fhirConceptPropsBase+"parent":
							if strVal != "" {
								parents = appendUniqueString(parents, strVal)
								parentToChildren[strVal] = appendUniqueString(parentToChildren[strVal], code)
							}
						case pLow == "child" || declURI == fhirConceptPropsBase+"child":
							if code != "" && strVal != "" {
								childToParents[strVal] = appendUniqueString(childToParents[strVal], code)
								parentToChildren[code] = appendUniqueString(parentToChildren[code], strVal)
							}
						case declURI == fhirConceptPropsBase+"notSelectable" || (declURI == "" && (pLow == "notselectable" || pLow == "abstract")):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitNS = &bv
								if b {
									abstract = true
								}
							}
						case declURI == fhirConceptPropsBase+"inactive" || (declURI == "" && pLow == "inactive"):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitInact = &bv
								if b {
									inactive = true
								}
							}
						case declURI == fhirConceptPropsBase+"deprecated" || (declURI == "" && pLow == "deprecated"):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitDepr = &bv
							}
						case declURI == fhirConceptPropsBase+"status" || (declURI == "" && pLow == "status"):
							status = strVal
							explicitStatus = strVal
							low := strings.ToLower(strVal)
							if low == "retired" || low == "inactive" {
								inactive = true
							}
						}
					}
				}
			}

			var conceptExts []map[string]any
			if rawExts, ok := cm["extension"].([]any); ok {
				for _, re := range rawExts {
					em, ok := re.(map[string]any)
					if !ok {
						continue
					}
					switch strField(em, "url") {
					case "http://hl7.org/fhir/StructureDefinition/codesystem-conceptOrder", "http://hl7.org/fhir/StructureDefinition/valueset-conceptOrder":
						var fVal float64
						switch v := em["valueInteger"].(type) {
						case float64:
							fVal = v
						case int:
							fVal = float64(v)
						}
						typedProps = append(typedProps, txPropertyValue{Code: "order", ValueType: "valueDecimal", RawValue: fVal, StrValue: strconv.FormatFloat(fVal, 'f', -1, 64), ExpandOnly: true})
					case "http://hl7.org/fhir/StructureDefinition/codesystem-label", "http://hl7.org/fhir/StructureDefinition/valueset-label":
						if lbl := strField(em, "valueString"); lbl != "" {
							typedProps = append(typedProps, txPropertyValue{Code: "label", ValueType: "valueString", RawValue: lbl, StrValue: lbl, ExpandOnly: true})
						}
					case "http://hl7.org/fhir/StructureDefinition/itemWeight":
						if wv, ok := em["valueDecimal"].(float64); ok {
							typedProps = append(typedProps, txPropertyValue{Code: "weight", ValueType: "valueDecimal", RawValue: wv, StrValue: strconv.FormatFloat(wv, 'f', -1, 64), ExpandOnly: true})
						}
					case "http://hl7.org/fhir/StructureDefinition/structuredefinition-standards-status":
						if sv := strField(em, "valueCode"); sv != "" {
							status = sv
						}
					case "http://hl7.org/fhir/StructureDefinition/rendering-style", "http://hl7.org/fhir/StructureDefinition/rendering-xhtml":
						conceptExts = append(conceptExts, em)
					}
				}
			}

			if status == "" {
				if explicitInact != nil && *explicitInact {
					status = "inactive"
					explicitStatus = "inactive"
				} else if explicitDepr != nil && *explicitDepr {
					status = "deprecated"
					explicitStatus = "deprecated"
				}
			}
			if explicitStatus == "" && status != "" {
				explicitStatus = status
			}

			if code != "" {
				concepts = append(concepts, terminologyConcept{
					System:                meta.URL,
					Version:               meta.Version,
					Code:                  code,
					Display:               disp,
					Language:              meta.Language,
					Definition:            def,
					Abstract:              abstract,
					Inactive:              inactive,
					Status:                status,
					ExplicitNotSelectable: explicitNS,
					ExplicitInactive:      explicitInact,
					ExplicitDeprecated:    explicitDepr,
					ExplicitStatus:        explicitStatus,
					TreeParent:            parentCode,
					Parents:               parents,
					Properties:            props,
					TypedProps:            typedProps,
					Designations:          designations,
					Extensions:            conceptExts,
				})
			}
			if children, ok := cm["concept"].([]any); ok {
				walk(children, code)
			}
		}
	}
	if rootConcepts, ok := csMap["concept"].([]any); ok {
		walk(rootConcepts, "")
	}
	for i := range concepts {
		if extraP, ok := childToParents[concepts[i].Code]; ok {
			for _, p := range extraP {
				concepts[i].Parents = appendUniqueString(concepts[i].Parents, p)
			}
		}
		if children, ok := parentToChildren[concepts[i].Code]; ok {
			concepts[i].ChildCodes = appendUniqueStrings(concepts[i].ChildCodes, children)
		}
	}
	return meta, concepts
}

func appendUniqueStrings(dst, items []string) []string {
	for _, it := range items {
		dst = appendUniqueString(dst, it)
	}
	return dst
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func extractTypedPropertyValue(pm map[string]any) (string, any, string) {
	for _, vk := range []string{"valueCode", "valueString", "valueUri", "valueDateTime"} {
		if sVal, ok := pm[vk].(string); ok {
			return vk, sVal, sVal
		}
	}
	if bVal, ok := pm["valueBoolean"].(bool); ok {
		return "valueBoolean", bVal, strconv.FormatBool(bVal)
	}
	switch nVal := pm["valueInteger"].(type) {
	case float64:
		return "valueInteger", int(nVal), strconv.Itoa(int(nVal))
	case int:
		return "valueInteger", nVal, strconv.Itoa(nVal)
	}
	if fVal, ok := pm["valueDecimal"].(float64); ok {
		return "valueDecimal", fVal, strconv.FormatFloat(fVal, 'f', -1, 64)
	}
	if cVal, ok := pm["valueCoding"].(map[string]any); ok {
		code := strField(cVal, "code")
		return "valueCoding", cVal, code
	}
	return "", nil, ""
}
