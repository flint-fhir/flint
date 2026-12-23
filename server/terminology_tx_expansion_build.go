package server

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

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
