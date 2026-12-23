package txclient

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

var expandAllowedParams = []string{
	"url",
	"valueSetVersion",
	"context",
	"contextDirection",
	"filter",
	"date",
	"offset",
	"count",
	"includeDesignations",
	"designation",
	"includeDefinition",
	"activeOnly",
	"excludeNested",
	"excludeNotForUI",
	"excludePostCoordinated",
	"displayLanguage",
	"exclude-system",
	"system-version",
	"check-system-version",
	"force-system-version",
}

// ExpandValueSet invokes ValueSet/$expand on the upstream terminology server.
func (c *Client) ExpandValueSet(ctx context.Context, params map[string]string, inlineVS map[string]any) (map[string]any, error) {
	q := pickQueryParams(params, expandAllowedParams)
	if inlineVS != nil {
		bodyParams := buildParametersResource(q, "valueSet", inlineVS, expandBooleanParams, expandIntegerParams)
		return c.executeCachedPOST(ctx, "ValueSet/$expand", bodyParams, "ValueSet")
	}
	return c.executeCachedGET(ctx, "ValueSet/$expand", q, "ValueSet")
}

var validateVSAllowedParams = []string{
	"url",
	"context",
	"valueSetVersion",
	"code",
	"system",
	"systemVersion",
	"display",
	"date",
	"abstract",
	"displayLanguage",
}

// ValidateValueSetCode invokes ValueSet/$validate-code on the upstream terminology server.
func (c *Client) ValidateValueSetCode(ctx context.Context, params map[string]string, inlineVS map[string]any) (map[string]any, error) {
	q := pickQueryParams(params, validateVSAllowedParams)
	if inlineVS != nil {
		bodyParams := buildParametersResource(q, "valueSet", inlineVS, validateBooleanParams, nil)
		return c.executeCachedPOST(ctx, "ValueSet/$validate-code", bodyParams, "Parameters")
	}
	return c.executeCachedGET(ctx, "ValueSet/$validate-code", q, "Parameters")
}

var lookupAllowedParams = []string{
	"code",
	"system",
	"version",
	"date",
	"displayLanguage",
	"property",
}

// LookupCode invokes CodeSystem/$lookup on the upstream terminology server.
func (c *Client) LookupCode(ctx context.Context, params map[string]string) (map[string]any, error) {
	q := pickQueryParams(params, lookupAllowedParams)
	return c.executeCachedGET(ctx, "CodeSystem/$lookup", q, "Parameters")
}

var validateCSAllowedParams = []string{
	"url",
	"code",
	"version",
	"display",
	"date",
	"abstract",
	"displayLanguage",
}

// ValidateCodeSystemCode invokes CodeSystem/$validate-code on the upstream terminology server.
func (c *Client) ValidateCodeSystemCode(ctx context.Context, params map[string]string, inlineCS map[string]any) (map[string]any, error) {
	normalized := make(map[string]string, len(params))
	for k, v := range params {
		normalized[k] = v
	}
	if strings.TrimSpace(normalized["url"]) == "" && strings.TrimSpace(normalized["system"]) != "" {
		normalized["url"] = strings.TrimSpace(normalized["system"])
	}
	if strings.TrimSpace(normalized["version"]) == "" && strings.TrimSpace(normalized["systemVersion"]) != "" {
		normalized["version"] = strings.TrimSpace(normalized["systemVersion"])
	}
	q := pickQueryParams(normalized, validateCSAllowedParams)
	if inlineCS != nil {
		bodyParams := buildParametersResource(q, "codeSystem", inlineCS, validateBooleanParams, nil)
		return c.executeCachedPOST(ctx, "CodeSystem/$validate-code", bodyParams, "Parameters")
	}
	return c.executeCachedGET(ctx, "CodeSystem/$validate-code", q, "Parameters")
}

var subsumesAllowedParams = []string{
	"codeA",
	"codeB",
	"system",
	"version",
}

// Subsumes invokes CodeSystem/$subsumes on the upstream terminology server.
func (c *Client) Subsumes(ctx context.Context, params map[string]string, inlineCS map[string]any) (map[string]any, error) {
	normalized := make(map[string]string, len(params))
	for k, v := range params {
		normalized[k] = v
	}
	if strings.TrimSpace(normalized["system"]) == "" && strings.TrimSpace(normalized["url"]) != "" {
		normalized["system"] = strings.TrimSpace(normalized["url"])
	}
	q := pickQueryParams(normalized, subsumesAllowedParams)
	if inlineCS != nil {
		bodyParams := buildParametersResource(q, "codeSystem", inlineCS, nil, nil)
		return c.executeCachedPOST(ctx, "CodeSystem/$subsumes", bodyParams, "Parameters")
	}
	return c.executeCachedGET(ctx, "CodeSystem/$subsumes", q, "Parameters")
}

// ParseValidateCodeResult extracts result, display, system, and message from a FHIR R4 $validate-code Parameters map.
func ParseValidateCodeResult(paramsMap map[string]any) (valid bool, display string, system string, message string, ok bool) {
	rawList, exists := paramsMap["parameter"].([]any)
	if !exists {
		if typedList, okTyped := paramsMap["parameter"].([]map[string]any); okTyped {
			rawList = make([]any, len(typedList))
			for i := range typedList {
				rawList[i] = typedList[i]
			}
		} else {
			return false, "", "", "", false
		}
	}
	hasResult := false
	for _, item := range rawList {
		pm, isMap := item.(map[string]any)
		if !isMap {
			continue
		}
		name, _ := pm["name"].(string)
		switch name {
		case "result":
			if b, isBool := pm["valueBoolean"].(bool); isBool {
				valid = b
				hasResult = true
			}
		case "display":
			if s, isStr := pm["valueString"].(string); isStr {
				display = s
			}
		case "system":
			if s, isStr := pm["valueUri"].(string); isStr {
				system = s
			} else if s, isStr := pm["valueString"].(string); isStr {
				system = s
			}
		case "message":
			if s, isStr := pm["valueString"].(string); isStr {
				message = s
			}
		}
	}
	return valid, display, system, message, hasResult
}

// ParseSubsumesOutcome extracts the "outcome" code ("equivalent", "subsumes", "subsumed-by", "not-subsumed")
// from a FHIR R4 CodeSystem/$subsumes Parameters response.
func ParseSubsumesOutcome(paramsMap map[string]any) (string, bool) {
	rawList, exists := paramsMap["parameter"].([]any)
	if !exists {
		return "", false
	}
	for _, item := range rawList {
		pm, isMap := item.(map[string]any)
		if !isMap {
			continue
		}
		name, _ := pm["name"].(string)
		if name == "outcome" {
			if code, ok := pm["valueCode"].(string); ok && code != "" {
				return code, true
			}
			if code, ok := pm["valueString"].(string); ok && code != "" {
				return code, true
			}
		}
	}
	return "", false
}

var expandBooleanParams = map[string]bool{
	"includeDesignations":    true,
	"includeDefinition":      true,
	"activeOnly":             true,
	"excludeNested":          true,
	"excludeNotForUI":        true,
	"excludePostCoordinated": true,
}

var expandIntegerParams = map[string]bool{
	"offset": true,
	"count":  true,
}

var validateBooleanParams = map[string]bool{
	"abstract": true,
}

func pickQueryParams(in map[string]string, allowed []string) url.Values {
	q := url.Values{}
	if len(in) == 0 {
		return q
	}
	for _, key := range allowed {
		if val := strings.TrimSpace(in[key]); val != "" {
			q.Set(key, val)
		}
	}
	if key := "url"; q.Get(key) != "" {
		rawURL := q.Get(key)
		if pipe := strings.IndexByte(rawURL, '|'); pipe != -1 {
			ver := strings.TrimSpace(rawURL[pipe+1:])
			base := strings.TrimSpace(rawURL[:pipe])
			q.Set("url", base)
			if ver != "" {
				for _, ak := range allowed {
					if ak == "valueSetVersion" && q.Get("valueSetVersion") == "" {
						q.Set("valueSetVersion", ver)
					}
					if ak == "version" && q.Get("version") == "" {
						q.Set("version", ver)
					}
				}
			}
		}
	}
	return q
}

func buildParametersResource(q url.Values, resParamName string, inlineRes map[string]any, boolKeys, intKeys map[string]bool) map[string]any {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var params []map[string]any
	if inlineRes != nil {
		params = append(params, map[string]any{
			"name":     resParamName,
			"resource": inlineRes,
		})
	}
	for _, k := range keys {
		val := q.Get(k)
		if val == "" {
			continue
		}
		if boolKeys[k] {
			if b, err := strconv.ParseBool(val); err == nil {
				params = append(params, map[string]any{"name": k, "valueBoolean": b})
				continue
			}
		}
		if intKeys[k] {
			if n, err := strconv.Atoi(val); err == nil {
				params = append(params, map[string]any{"name": k, "valueInteger": n})
				continue
			}
		}
		switch k {
		case "url", "system", "context":
			params = append(params, map[string]any{"name": k, "valueUri": val})
		case "code", "codeA", "codeB", "displayLanguage":
			params = append(params, map[string]any{"name": k, "valueCode": val})
		default:
			params = append(params, map[string]any{"name": k, "valueString": val})
		}
	}
	return map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	}
}
