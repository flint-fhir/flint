package store

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// IsKnownSearchParam reports whether key is a recognized FHIR R4 search or control parameter.
// Used for Prefer: handling=strict / handling=lenient conformance.
func IsKnownSearchParam(key string) bool {
	if strings.HasPrefix(key, "_has:") {
		return true
	}
	base, mod := SplitParamModifier(key)
	if strings.HasPrefix(base, "_") {
		return knownControlUnderscoreParams[base] || isSearchableUnderscoreParam(key)
	}
	if strings.Contains(key, ".") {
		ch, ok := ParseChainedParam(key, "x")
		if !ok || ch == nil {
			return false
		}
		return IsKnownSearchParam(ch.TargetParam)
	}
	if mod != "" {
		switch mod {
		case "exact", "contains", "text", "not", "missing", "in", "not-in", "below", "above", "of-type", "identifier":
		default:
			if len(mod) == 0 || mod[0] < 'A' || mod[0] > 'Z' {
				return false
			}
		}
	}
	return knownStringSearchParams.has(base) ||
		knownTokenSearchParams.has(base) ||
		knownRefSearchParams.has(base) ||
		knownDateSearchParams.has(base) ||
		knownQuantitySearchParams.has(base) ||
		knownCompositeTokenQuantityParams[base] ||
		knownCompositeTokenTokenParams[base] ||
		knownCompositeTokenDateParams[base] ||
		knownCompositeTokenStringParams[base] ||
		knownURISearchParams.has(base)
}

// isSearchableUnderscoreParam returns true for standard FHIR R4 Resource.meta search
// parameters (_profile, _tag, _security, _source, and any modifier variants such as :missing, :not, :below, :above).
func isSearchableUnderscoreParam(key string) bool {
	base, _ := SplitParamModifier(key)
	switch base {
	case "_profile", "_tag", "_security", "_source":
		return true
	default:
		return false
	}
}

// SplitParamModifier splits a search parameter key into its base parameter name
// and optional modifier (e.g. "name:exact" -> "name", "exact"; "status:not" -> "status", "not").
func SplitParamModifier(key string) (string, string) {
	if idx := strings.IndexByte(key, ':'); idx != -1 {
		return key[:idx], key[idx+1:]
	}
	return key, ""
}

// ValidateSearchQuery validates that all date, quantity, pagination, chained, and include
// query parameters in q are syntactically well-formed.
func ValidateSearchQuery(q url.Values) error {
	for _, v := range q["_count"] {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			n, err := strconv.Atoi(trimmed)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid _count parameter %q: must be a positive integer", v)
			}
		}
	}
	for _, v := range q["_offset"] {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			n, err := strconv.Atoi(trimmed)
			if err != nil || n < 0 {
				return fmt.Errorf("invalid _offset parameter %q: must be a non-negative integer", v)
			}
		}
	}
	for _, listVal := range q["_list"] {
		hasNonEmpty := false
		for part := range strings.SplitSeq(listVal, ",") {
			if strings.TrimSpace(part) != "" {
				hasNonEmpty = true
				break
			}
		}
		if !hasNonEmpty {
			return fmt.Errorf("invalid _list parameter %q: empty value", listVal)
		}
	}
	for _, k := range []string{"_include", "_include:iterate", "_include:recurse"} {
		for _, incVal := range q[k] {
			if _, err := ParseInclude(incVal); err != nil {
				return err
			}
		}
	}
	for _, k := range []string{"_revinclude", "_revinclude:iterate", "_revinclude:recurse"} {
		for _, revVal := range q[k] {
			if _, err := ParseInclude(revVal); err != nil {
				return err
			}
		}
	}
	for _, sortVal := range q["_sort"] {
		if _, err := ParseSortSpecs(sortVal); err != nil {
			return err
		}
	}
	for _, sumVal := range q["_summary"] {
		switch strings.ToLower(strings.TrimSpace(sumVal)) {
		case "", "true", "false", "text", "data", "count":
		default:
			return fmt.Errorf("invalid _summary parameter %q: expected true, false, text, data, or count", sumVal)
		}
	}
	for _, totVal := range q["_total"] {
		switch strings.ToLower(strings.TrimSpace(totVal)) {
		case "", "none", "estimate", "accurate":
		default:
			return fmt.Errorf("invalid _total parameter %q: expected none, estimate, or accurate", totVal)
		}
	}
	for _, luVal := range q["_lastUpdated"] {
		for part := range strings.SplitSeq(luVal, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				if _, err := ParseDateOp(trimmed); err != nil {
					return fmt.Errorf("invalid _lastUpdated parameter %q: %w", luVal, err)
				}
			}
		}
	}
	for _, fVal := range q["_filter"] {
		if _, err := ParseFilterExpr(fVal); err != nil {
			return err
		}
	}
	for _, cVal := range q["_content"] {
		if strings.TrimSpace(cVal) == "" {
			return fmt.Errorf("invalid _content parameter %q: empty value", cVal)
		}
	}
	for _, tVal := range q["_text"] {
		if strings.TrimSpace(tVal) == "" {
			return fmt.Errorf("invalid _text parameter %q: empty value", tVal)
		}
	}
	for key, values := range q {
		if strings.HasPrefix(key, "_has:") {
			for _, val := range values {
				if _, _, err := ParseHasParam(key, val); err != nil {
					return err
				}
			}
			continue
		}
		if (strings.HasPrefix(key, "_") && !isSearchableUnderscoreParam(key)) || len(values) == 0 {
			continue
		}
		baseKey, mod := SplitParamModifier(key)
		for _, val := range values {
			if mod == "missing" {
				lower := strings.ToLower(strings.TrimSpace(val))
				if lower != "true" && lower != "false" {
					return fmt.Errorf("invalid :missing modifier value %s=%q: expected true or false", key, val)
				}
				continue
			}
			if mod == "of-type" {
				for part := range strings.SplitSeq(val, ",") {
					if err := validateOfTypeValue(key, part); err != nil {
						return err
					}
				}
				continue
			}
			if chained, ok := ParseChainedParam(key, val); ok {
				if chained.TargetModifier == "of-type" {
					for part := range strings.SplitSeq(chained.Value, ",") {
						if err := validateOfTypeValue(key, part); err != nil {
							return err
						}
					}
				}
				switch chained.ParamType {
				case "date":
					if _, err := ParseDateOp(chained.Value); err != nil {
						return fmt.Errorf("invalid chained date parameter %s=%q: %w", key, val, err)
					}
				case "quantity":
					if _, err := ParseQuantityOp(chained.Value); err != nil {
						return fmt.Errorf("invalid chained quantity parameter %s=%q: %w", key, val, err)
					}
				}
				continue
			}
			if knownCompositeTokenQuantityParams[baseKey] {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseCompositeTokenQuantity(baseKey, part); err != nil {
						return err
					}
				}
				continue
			}
			if knownCompositeTokenTokenParams[baseKey] {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseCompositeTokenToken(baseKey, part); err != nil {
						return err
					}
				}
				continue
			}
			if knownCompositeTokenDateParams[baseKey] {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseCompositeTokenDate(baseKey, part); err != nil {
						return err
					}
				}
				continue
			}
			if knownCompositeTokenStringParams[baseKey] {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseCompositeTokenString(baseKey, part); err != nil {
						return err
					}
				}
				continue
			}
			if knownDateSearchParams.has(baseKey) {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseDateOp(part); err != nil {
						return fmt.Errorf("invalid date parameter %s=%q: %w", key, val, err)
					}
				}
			} else if knownQuantitySearchParams.has(baseKey) {
				for part := range strings.SplitSeq(val, ",") {
					if _, err := ParseQuantityOp(part); err != nil {
						return fmt.Errorf("invalid quantity parameter %s=%q: %w", key, val, err)
					}
				}
			}
		}
	}
	return nil
}

// BuildSearchParamsFromQuery converts URL query values into a typed SearchParams struct.
func BuildSearchParamsFromQuery(tenant, resType string, q url.Values) SearchParams {
	params := SearchParams{
		TenantID:         tenant,
		ResType:          resType,
		Strings:          make(map[string]string),
		StringFilters:    make(map[string][]string),
		Tokens:           make(map[string]string),
		TokenFilters:     make(map[string][]string),
		Dates:            make(map[string]DateOp),
		DateFilters:      make(map[string][]DateOp),
		Quantities:       make(map[string]QuantityOp),
		QuantityFilters:  make(map[string][]QuantityOp),
		References:       make(map[string]string),
		ReferenceFilters: make(map[string][]string),
		URIs:             make(map[string]string),
		URIFilters:       make(map[string][]string),
		Missing:          make(map[string]bool),
		Summary:          strings.ToLower(strings.TrimSpace(q.Get("_summary"))),
		TotalMode:        strings.ToLower(strings.TrimSpace(q.Get("_total"))),
	}

	for _, typeRaw := range q["_type"] {
		for part := range strings.SplitSeq(typeRaw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				params.ResTypes = append(params.ResTypes, trimmed)
			}
		}
	}
	for _, listRaw := range q["_list"] {
		if trimmed := strings.TrimSpace(listRaw); trimmed != "" {
			params.List = append(params.List, trimmed)
		}
	}
	for _, contentRaw := range q["_content"] {
		if trimmed := strings.TrimSpace(contentRaw); trimmed != "" {
			params.Content = append(params.Content, trimmed)
		}
	}
	for _, textRaw := range q["_text"] {
		if trimmed := strings.TrimSpace(textRaw); trimmed != "" {
			params.Text = append(params.Text, trimmed)
		}
	}
	for _, filterRaw := range q["_filter"] {
		if expr, err := ParseFilterExpr(filterRaw); err == nil {
			params.Filters = append(params.Filters, expr)
		}
	}
	for _, elRaw := range q["_elements"] {
		for part := range strings.SplitSeq(elRaw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				params.Elements = append(params.Elements, trimmed)
			}
		}
	}
	for _, sortVal := range q["_sort"] {
		if specs, err := ParseSortSpecs(sortVal); err == nil {
			params.Sort = append(params.Sort, specs...)
		}
	}

	if idVals := q["_id"]; len(idVals) > 0 {
		var cleanedIDs []string
		for _, rawID := range idVals {
			for part := range strings.SplitSeq(rawID, ",") {
				idVal := strings.TrimSpace(part)
				if idVal == "" {
					continue
				}
				if idx := strings.LastIndex(idVal, "/"); idx != -1 {
					idVal = idVal[idx+1:]
				}
				cleanedIDs = append(cleanedIDs, idVal)
			}
		}
		params.ID = strings.Join(cleanedIDs, ",")
	}
	for _, luVal := range q["_lastUpdated"] {
		for part := range strings.SplitSeq(luVal, ",") {
			if dOp, err := ParseDateOp(part); err == nil {
				params.LastUpdated = append(params.LastUpdated, dOp)
			}
		}
	}
	if v := q.Get("_count"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			params.Count = n
		}
	}
	if v := q.Get("_offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			params.Offset = n
		}
	}

	for _, incVal := range q["_include"] {
		if inc, err := ParseInclude(incVal); err == nil {
			params.Includes = append(params.Includes, inc)
		}
	}
	for _, k := range []string{"_include:iterate", "_include:recurse"} {
		for _, incVal := range q[k] {
			if inc, err := ParseInclude(incVal); err == nil {
				inc.Iterate = true
				params.Includes = append(params.Includes, inc)
			}
		}
	}
	for _, revVal := range q["_revinclude"] {
		if rev, err := ParseInclude(revVal); err == nil {
			params.RevIncludes = append(params.RevIncludes, rev)
		}
	}
	for _, k := range []string{"_revinclude:iterate", "_revinclude:recurse"} {
		for _, revVal := range q[k] {
			if rev, err := ParseInclude(revVal); err == nil {
				rev.Iterate = true
				params.RevIncludes = append(params.RevIncludes, rev)
			}
		}
	}

	for key, values := range q {
		if strings.HasPrefix(key, "_has:") {
			for _, rawVal := range values {
				if hp, ok, err := ParseHasParam(key, rawVal); ok && err == nil && hp != nil {
					params.Has = append(params.Has, *hp)
				}
			}
			continue
		}
		if (strings.HasPrefix(key, "_") && !isSearchableUnderscoreParam(key)) || len(values) == 0 {
			continue
		}
		value := values[0]

		if _, ok := ParseChainedParam(key, value); ok {
			for _, rawVal := range values {
				if ch, ok := ParseChainedParam(key, rawVal); ok {
					params.Chained = append(params.Chained, *ch)
				}
			}
			continue
		}

		baseKey, mod := SplitParamModifier(key)
		if mod == "missing" {
			params.Missing[baseKey] = strings.EqualFold(strings.TrimSpace(value), "true")
			continue
		}

		switch {
		case mod == "text":
			params.Strings[key] = value
			params.StringFilters[key] = append(params.StringFilters[key], values...)
		case knownCompositeTokenQuantityParams[baseKey]:
			for _, rawVal := range values {
				var orGroup []CompositeTokenQuantityParam
				for part := range strings.SplitSeq(rawVal, ",") {
					if cp, err := ParseCompositeTokenQuantity(baseKey, part); err == nil {
						orGroup = append(orGroup, cp)
					}
				}
				if len(orGroup) > 0 {
					params.CompositeTokenQuantities = append(params.CompositeTokenQuantities, orGroup)
				}
			}
		case knownCompositeTokenTokenParams[baseKey]:
			for _, rawVal := range values {
				var orGroup []CompositeTokenTokenParam
				for part := range strings.SplitSeq(rawVal, ",") {
					if cp, err := ParseCompositeTokenToken(baseKey, part); err == nil {
						orGroup = append(orGroup, cp)
					}
				}
				if len(orGroup) > 0 {
					params.CompositeTokenTokens = append(params.CompositeTokenTokens, orGroup)
				}
			}
		case knownCompositeTokenDateParams[baseKey]:
			for _, rawVal := range values {
				var orGroup []CompositeTokenDateParam
				for part := range strings.SplitSeq(rawVal, ",") {
					if cp, err := ParseCompositeTokenDate(baseKey, part); err == nil {
						orGroup = append(orGroup, cp)
					}
				}
				if len(orGroup) > 0 {
					params.CompositeTokenDates = append(params.CompositeTokenDates, orGroup)
				}
			}
		case knownCompositeTokenStringParams[baseKey]:
			for _, rawVal := range values {
				var orGroup []CompositeTokenStringParam
				for part := range strings.SplitSeq(rawVal, ",") {
					if cp, err := ParseCompositeTokenString(baseKey, part); err == nil {
						orGroup = append(orGroup, cp)
					}
				}
				if len(orGroup) > 0 {
					params.CompositeTokenStrings = append(params.CompositeTokenStrings, orGroup)
				}
			}
		case knownURISearchParams.has(baseKey):
			params.URIs[key] = value
			params.URIFilters[key] = append(params.URIFilters[key], values...)
		case knownStringSearchParams.has(baseKey):
			params.Strings[key] = value
			params.StringFilters[key] = append(params.StringFilters[key], values...)
		case knownTokenSearchParams.has(baseKey):
			params.Tokens[key] = value
			params.TokenFilters[key] = append(params.TokenFilters[key], values...)
		case knownRefSearchParams.has(baseKey):
			params.References[key] = value
			params.ReferenceFilters[key] = append(params.ReferenceFilters[key], values...)
		case (mod == "below" || mod == "above") && !strings.Contains(value, "|"):
			params.URIs[key] = value
			params.URIFilters[key] = append(params.URIFilters[key], values...)
		case knownDateSearchParams.has(baseKey):
			for _, rawVal := range values {
				for part := range strings.SplitSeq(rawVal, ",") {
					if dOp, err := ParseDateOp(part); err == nil {
						if _, exists := params.Dates[baseKey]; !exists {
							params.Dates[baseKey] = dOp
						}
						params.DateFilters[baseKey] = append(params.DateFilters[baseKey], dOp)
					}
				}
			}
		case knownQuantitySearchParams.has(baseKey):
			for _, rawVal := range values {
				for part := range strings.SplitSeq(rawVal, ",") {
					if qOp, err := ParseQuantityOp(part); err == nil {
						if _, exists := params.Quantities[baseKey]; !exists {
							params.Quantities[baseKey] = qOp
						}
						params.QuantityFilters[baseKey] = append(params.QuantityFilters[baseKey], qOp)
					}
				}
			}
		default:
			params.Tokens[key] = value
			params.TokenFilters[key] = append(params.TokenFilters[key], values...)
		}
	}

	return params
}

// ParseIfNoneExist parses an HTTP If-None-Exist header (or Bundle entry request.ifNoneExist)
// into a SearchParams query for conditional create evaluation.
func ParseIfNoneExist(tenant, resType, rawHeader string) (SearchParams, error) {
	s := strings.TrimSpace(rawHeader)
	if s == "" {
		return SearchParams{}, fmt.Errorf("empty If-None-Exist value")
	}

	// Support optional resource type prefix (e.g., "Patient?identifier=123" or "?identifier=123")
	if qIdx := strings.IndexByte(s, '?'); qIdx != -1 {
		prefix := strings.TrimSpace(s[:qIdx])
		if prefix != "" && !strings.EqualFold(prefix, resType) {
			return SearchParams{}, fmt.Errorf("If-None-Exist resource prefix %q does not match %q", prefix, resType)
		}
		s = s[qIdx+1:]
	}

	q, err := url.ParseQuery(s)
	if err != nil {
		return SearchParams{}, fmt.Errorf("invalid If-None-Exist query %q: %w", rawHeader, err)
	}
	if len(q) == 0 {
		return SearchParams{}, fmt.Errorf("If-None-Exist query %q contains no search parameters", rawHeader)
	}
	for k, vals := range q {
		if strings.TrimSpace(k) == "" || len(vals) == 0 {
			return SearchParams{}, fmt.Errorf("If-None-Exist query %q contains empty parameter key or value", rawHeader)
		}
		if k == "_include" || k == "_revinclude" {
			return SearchParams{}, fmt.Errorf("If-None-Exist query %q cannot contain %s", rawHeader, k)
		}
		for _, v := range vals {
			if strings.TrimSpace(v) == "" {
				return SearchParams{}, fmt.Errorf("If-None-Exist query %q contains empty parameter value for %q", rawHeader, k)
			}
		}
		if len(vals) > 1 && k != "_lastUpdated" && !knownDateSearchParams.has(k) && !knownQuantitySearchParams.has(k) && !knownCompositeTokenQuantityParams[k] {
			if ch, ok := ParseChainedParam(k, vals[0]); !ok || (ch.ParamType != "date" && ch.ParamType != "quantity") {
				return SearchParams{}, fmt.Errorf("If-None-Exist query %q contains multiple values for non-range parameter %q", rawHeader, k)
			}
		}
		if (k == "_id" || knownRefSearchParams.has(k)) && strings.Contains(vals[0], ",") {
			return SearchParams{}, fmt.Errorf("If-None-Exist query %q cannot contain comma-separated values for %q", rawHeader, k)
		}
	}
	if err := ValidateSearchQuery(q); err != nil {
		return SearchParams{}, fmt.Errorf("invalid If-None-Exist query %q: %w", rawHeader, err)
	}

	params := BuildSearchParamsFromQuery(tenant, resType, q)
	params.Count = 2
	params.Offset = 0
	return params, nil
}

// HasSearchCriteria returns true if SearchParams contains at least one filter criterion.
func HasSearchCriteria(p SearchParams) bool {
	return p.ID != "" ||
		(p.CompartmentType != "" && p.CompartmentID != "") ||
		len(p.ResTypes) > 0 ||
		len(p.LastUpdated) > 0 ||
		len(p.Strings) > 0 ||
		len(p.StringFilters) > 0 ||
		len(p.Tokens) > 0 ||
		len(p.TokenFilters) > 0 ||
		len(p.Dates) > 0 ||
		len(p.DateFilters) > 0 ||
		len(p.Quantities) > 0 ||
		len(p.QuantityFilters) > 0 ||
		len(p.References) > 0 ||
		len(p.ReferenceFilters) > 0 ||
		len(p.URIs) > 0 ||
		len(p.URIFilters) > 0 ||
		len(p.Missing) > 0 ||
		len(p.Chained) > 0 ||
		len(p.Has) > 0 ||
		len(p.List) > 0 ||
		len(p.Content) > 0 ||
		len(p.Text) > 0 ||
		len(p.Filters) > 0 ||
		len(p.CompositeTokenQuantities) > 0 ||
		len(p.CompositeTokenTokens) > 0 ||
		len(p.CompositeTokenDates) > 0 ||
		len(p.CompositeTokenStrings) > 0
}
