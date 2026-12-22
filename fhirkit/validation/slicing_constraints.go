package validation

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

func extractFixedConstraint(elemMap map[string]any) (string, any, bool) {
	for k, v := range elemMap {
		if strings.HasPrefix(k, "fixed") && len(k) > len("fixed") {
			c := k[len("fixed")]
			if c >= 'A' && c <= 'Z' && v != nil {
				return k, v, true
			}
		}
	}
	return "", nil, false
}

func extractPatternConstraint(elemMap map[string]any) (string, any, bool) {
	for k, v := range elemMap {
		if strings.HasPrefix(k, "pattern") && len(k) > len("pattern") {
			c := k[len("pattern")]
			if c >= 'A' && c <= 'Z' && v != nil {
				return k, v, true
			}
		}
	}
	return "", nil, false
}

func toFloat64Comparable(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// equalFHIRFixed evaluates deep equality for ElementDefinition.fixed[x].
func equalFHIRFixed(actual, expected any) bool {
	if cw, ok := actual.(sdChoiceInstance); ok {
		actual = cw.value
	}
	if actual == nil || expected == nil {
		return actual == expected
	}
	if f1, ok1 := toFloat64Comparable(actual); ok1 {
		if f2, ok2 := toFloat64Comparable(expected); ok2 {
			return math.Abs(f1-f2) < 1e-9
		}
		return false
	}
	switch exp := expected.(type) {
	case bool:
		actB, ok := actual.(bool)
		return ok && actB == exp
	case string:
		actS := extractStringOrWrapped(actual)
		return actS == exp
	case map[string]any:
		actMap, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		// Every key in expected must match actual, and actual cannot have extra non-metadata keys
		for k, ev := range exp {
			av, exists := actMap[k]
			if !exists || !equalFHIRFixed(av, ev) {
				return false
			}
		}
		for k := range actMap {
			if _, exists := exp[k]; !exists {
				return false
			}
		}
		return true
	case []any:
		actArr, ok := actual.([]any)
		if !ok || len(actArr) != len(exp) {
			return false
		}
		for i := range exp {
			if !equalFHIRFixed(actArr[i], exp[i]) {
				return false
			}
		}
		return true
	}
	return false
}

// matchesFHIRPattern evaluates HL7 FHIR R4 subset/containment matching for ElementDefinition.pattern[x]:
//   - Map fields in pattern must exist and match in actual (extra fields in actual are permitted).
//   - Array items in pattern must each match at least one item in actual (extra items in actual are permitted).
//   - Scalars must be equal.
func matchesFHIRPattern(actual, pattern any) bool {
	if cw, ok := actual.(sdChoiceInstance); ok {
		actual = cw.value
	}
	if pattern == nil {
		return true
	}
	if actual == nil {
		return false
	}
	if f1, ok1 := toFloat64Comparable(actual); ok1 {
		if f2, ok2 := toFloat64Comparable(pattern); ok2 {
			return math.Abs(f1-f2) < 1e-9
		}
		return false
	}
	switch pat := pattern.(type) {
	case bool:
		actB, ok := actual.(bool)
		return ok && actB == pat
	case string:
		return extractStringOrWrapped(actual) == pat
	case map[string]any:
		actMap, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for k, pv := range pat {
			av, exists := actMap[k]
			if !exists || !matchesFHIRPattern(av, pv) {
				return false
			}
		}
		return true
	case []any:
		actArr, ok := actual.([]any)
		if !ok {
			actArr = []any{actual}
		}
		for _, pItem := range pat {
			matchedAny := false
			for _, aItem := range actArr {
				if matchesFHIRPattern(aItem, pItem) {
					matchedAny = true
					break
				}
			}
			if !matchedAny {
				return false
			}
		}
		return true
	}
	return false
}

func parseMaxCardinality(v any) (int, bool) {
	s := strings.TrimSpace(extractStringOrWrapped(v))
	if s == "" || s == "*" {
		return -1, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return -1, false
	}
	return n, true
}

func normalizeChoiceSuffixToFHIRType(suffix string) string {
	switch suffix {
	case "Boolean":
		return "boolean"
	case "Integer":
		return "integer"
	case "Integer64":
		return "integer64"
	case "Decimal":
		return "decimal"
	case "String":
		return "string"
	case "Uri":
		return "uri"
	case "Url":
		return "url"
	case "Canonical":
		return "canonical"
	case "Base64Binary":
		return "base64Binary"
	case "Instant":
		return "instant"
	case "Date":
		return "date"
	case "DateTime":
		return "dateTime"
	case "Time":
		return "time"
	case "Code":
		return "code"
	case "Oid":
		return "oid"
	case "Id":
		return "id"
	case "Markdown":
		return "markdown"
	case "UnsignedInt":
		return "unsignedInt"
	case "PositiveInt":
		return "positiveInt"
	case "Uuid":
		return "uuid"
	default:
		return suffix
	}
}

func stepContainerField(container any, seg string) []any {
	if cw, ok := container.(sdChoiceInstance); ok {
		container = cw.value
	}
	m, ok := container.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	if strings.HasSuffix(seg, "[x]") {
		prefix := strings.TrimSuffix(seg, "[x]")
		var out []any
		for k, v := range m {
			if strings.HasPrefix(k, prefix) && len(k) > len(prefix) && v != nil && !isEmptyValue(v) {
				c := k[len(prefix)]
				if c >= 'A' && c <= 'Z' {
					suffix := k[len(prefix):]
					out = append(out, sdChoiceInstance{
						jsonKey:  k,
						fhirType: normalizeChoiceSuffixToFHIRType(suffix),
						value:    v,
					})
				}
			}
		}
		return out
	}
	// Also handle FHIRPath-style choice access (e.g., discriminator path "value" matching "valueQuantity")
	if val, exists := m[seg]; exists && val != nil && !isEmptyValue(val) {
		if arr, isArr := val.([]any); isArr {
			var nonNil []any
			for _, it := range arr {
				if it != nil && !isEmptyValue(it) {
					nonNil = append(nonNil, it)
				}
			}
			return nonNil
		}
		return []any{val}
	}
	var choiceOut []any
	for k, v := range m {
		if strings.HasPrefix(k, seg) && len(k) > len(seg) && v != nil && !isEmptyValue(v) {
			c := k[len(seg)]
			if c >= 'A' && c <= 'Z' {
				suffix := k[len(seg):]
				choiceOut = append(choiceOut, sdChoiceInstance{
					jsonKey:  k,
					fhirType: normalizeChoiceSuffixToFHIRType(suffix),
					value:    v,
				})
			}
		}
	}
	return choiceOut
}

func resolveParentContainers(root map[string]any, relPath string) ([]any, string) {
	parts := strings.Split(relPath, ".")
	if len(parts) == 1 {
		return []any{root}, parts[0]
	}
	containers := []any{root}
	for _, seg := range parts[:len(parts)-1] {
		var next []any
		for _, c := range containers {
			next = append(next, stepContainerField(c, seg)...)
		}
		containers = next
		if len(containers) == 0 {
			break
		}
	}
	return containers, parts[len(parts)-1]
}

func resolveRelativeValues(item any, relPath string) ([]any, string) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" || relPath == "$this" {
		return []any{item}, ""
	}
	// Handle resolve() or ofType(TypeName) segments used in FHIR R4 discriminator paths
	segs := splitDiscriminatorPath(relPath)
	current := []any{item}
	filterType := ""
	for _, seg := range segs {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "$this" {
			continue
		}
		if seg == "resolve()" {
			continue
		}
		if strings.HasPrefix(seg, "ofType(") && strings.HasSuffix(seg, ")") {
			filterType = strings.TrimSpace(seg[len("ofType(") : len(seg)-1])
			var filtered []any
			for _, it := range current {
				if itemMatchesFHIRType(it, filterType) {
					filtered = append(filtered, it)
				}
			}
			current = filtered
			continue
		}
		var next []any
		for _, c := range current {
			next = append(next, stepContainerField(c, seg)...)
		}
		current = next
		if len(current) == 0 {
			break
		}
	}
	return current, filterType
}

func splitDiscriminatorPath(p string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	for i := 0; i < len(p); i++ {
		ch := p[i]
		switch ch {
		case '(':
			depth++
			cur.WriteByte(ch)
		case ')':
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
		case '.':
			if depth == 0 {
				out = append(out, cur.String())
				cur.Reset()
				continue
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func inferRuntimeFHIRItemType(item any) string {
	if cw, ok := item.(sdChoiceInstance); ok && cw.fhirType != "" {
		return cw.fhirType
	}
	switch v := item.(type) {
	case bool:
		return "boolean"
	case int, int64:
		return "integer"
	case float64, json.Number:
		return "decimal"
	case string:
		return "string"
	case map[string]any:
		if rt := strings.TrimSpace(extractStringOrWrapped(v["resourceType"])); rt != "" {
			return rt
		}
		if _, ok := v["coding"]; ok {
			return "CodeableConcept"
		}
		if _, ok := v["reference"]; ok {
			return "Reference"
		}
		if _, ok := v["low"]; ok {
			return "Range"
		}
		if _, ok := v["numerator"]; ok {
			return "Ratio"
		}
		if _, ok := v["start"]; ok {
			return "Period"
		}
		if _, ok := v["end"]; ok {
			return "Period"
		}
		if _, ok := v["family"]; ok {
			return "HumanName"
		}
		if _, ok := v["given"]; ok {
			return "HumanName"
		}
		if _, ok := v["url"]; ok {
			return "Extension"
		}
		if _, hasVal := v["value"]; hasVal {
			if _, hasU := v["unit"]; hasU {
				return "Quantity"
			}
			if _, hasC := v["code"]; hasC {
				return "Quantity"
			}
			if _, hasSys := v["system"]; hasSys {
				return "Identifier"
			}
		}
		if _, hasCode := v["code"]; hasCode {
			if _, hasSys := v["system"]; hasSys {
				return "Coding"
			}
		}
	}
	return ""
}

func itemMatchesFHIRType(item any, expectedType string) bool {
	expectedType = strings.TrimSpace(expectedType)
	if expectedType == "" {
		return true
	}
	actual := inferRuntimeFHIRItemType(item)
	if actual == expectedType {
		return true
	}
	switch expectedType {
	case "Quantity", "SimpleQuantity", "Age", "Distance", "Duration", "Count", "MoneyQuantity":
		return actual == "Quantity" || actual == expectedType
	case "uri", "url", "canonical", "oid", "uuid", "code", "id", "markdown", "string", "date", "dateTime", "instant", "time":
		return actual == "string" || actual == expectedType
	case "unsignedInt", "positiveInt", "integer":
		return actual == "integer" || actual == "decimal" || actual == expectedType
	case "decimal":
		return actual == "decimal" || actual == "integer"
	}
	return false
}

func extractAllowedElementTypes(elemMap map[string]any) []string {
	var out []string
	typesArr, ok := elemMap["type"].([]any)
	if !ok {
		return nil
	}
	for _, tItem := range typesArr {
		tm, ok := tItem.(map[string]any)
		if !ok {
			continue
		}
		if code := strings.TrimSpace(extractStringOrWrapped(tm["code"])); code != "" {
			out = append(out, code)
		}
	}
	return out
}

func extractAllowedElementProfiles(elemMap map[string]any) []string {
	var out []string
	typesArr, ok := elemMap["type"].([]any)
	if !ok {
		return nil
	}
	for _, tItem := range typesArr {
		tm, ok := tItem.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"profile", "targetProfile"} {
			if profs, okP := tm[key].([]any); okP {
				for _, p := range profs {
					if u := strings.TrimSpace(extractStringOrWrapped(p)); u != "" {
						out = append(out, u)
					}
				}
			} else if u := strings.TrimSpace(extractStringOrWrapped(tm[key])); u != "" {
				out = append(out, u)
			}
		}
	}
	return out
}
