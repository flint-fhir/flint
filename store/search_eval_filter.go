package store

import "strings"

// MatchFilterExpr evaluates a RFC-style FHIR _filter boolean AST expression against view.
func MatchFilterExpr(
	view IndexedResourceView,
	expr FilterExpr,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	switch expr.Kind {
	case "and":
		for _, ch := range expr.Children {
			if !MatchFilterExpr(view, ch, lookup, listTenant) {
				return false
			}
		}
		return true
	case "or":
		for _, ch := range expr.Children {
			if MatchFilterExpr(view, ch, lookup, listTenant) {
				return true
			}
		}
		return false
	case "not":
		if len(expr.Children) == 0 {
			return true
		}
		return !MatchFilterExpr(view, expr.Children[0], lookup, listTenant)
	case "param":
		return matchFilterAtom(view, expr, lookup, listTenant)
	default:
		return true
	}
}

func matchFilterAtom(
	view IndexedResourceView,
	expr FilterExpr,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	param := strings.TrimSpace(expr.Param)
	op := strings.ToLower(strings.TrimSpace(expr.Op))
	val := strings.TrimSpace(expr.Value)

	if strings.Contains(param, ".") {
		if ch, ok := ParseChainedParam(param, mapFilterOpToValue(op, val)); ok && ch != nil {
			if op == "ne" {
				return !MatchChainedParam(view.TenantID, view.Indexes, *ch, lookup, listTenant)
			}
			return MatchChainedParam(view.TenantID, view.Indexes, *ch, lookup, listTenant)
		}
	}

	if op == "pr" {
		wantPresent := strings.EqualFold(val, "true")
		return MatchMissing(view.ResType, view.Indexes, param, !wantPresent)
	}

	if param == "_id" {
		matched := matchIDCSV(view.ResID, val)
		if op == "ne" {
			return !matched
		}
		return matched
	}
	if param == "_lastUpdated" {
		dOp, err := ParseDateOp(mapDateFilterPrefix(op) + val)
		if err != nil {
			return false
		}
		return MatchTimestampOp(view.LastUpdated, dOp)
	}

	cat := SearchParamCategory(param)
	switch cat {
	case "date":
		dOp, err := ParseDateOp(mapDateFilterPrefix(op) + val)
		if err != nil {
			return false
		}
		return MatchDateParam(view.Indexes, param, dOp)
	case "quantity":
		qOp, err := ParseQuantityOp(mapQuantityFilterPrefix(op) + val)
		if err != nil {
			return false
		}
		return MatchQuantityParam(view.Indexes, param, qOp)
	case "string":
		return matchFilterStringOp(view.Indexes, param, op, val)
	case "token":
		if op == "ne" {
			return MatchIndexToken(view.Indexes, param+":not", val)
		}
		if op == "co" {
			return MatchIndexString(view.Indexes, param+":text", val)
		}
		return MatchIndexToken(view.Indexes, param, val)
	case "reference":
		matched := MatchIndexReference(view.TenantID, view.Indexes, param, val, lookup, listTenant)
		if op == "ne" {
			return !matched
		}
		return matched
	case "uri":
		spKey := param
		switch op {
		case "sb":
			spKey = param + ":below"
		case "ss":
			spKey = param + ":above"
		}
		matched := MatchIndexURI(view.Indexes, spKey, val)
		if op == "ne" {
			return !matched
		}
		return matched
	default:
		if op == "ne" {
			return !MatchIndexString(view.Indexes, param, val) && MatchIndexToken(view.Indexes, param+":not", val)
		}
		return matchFilterStringOp(view.Indexes, param, op, val) || MatchIndexToken(view.Indexes, param, val)
	}
}

func mapFilterOpToValue(op, val string) string {
	switch op {
	case "gt", "lt", "ge", "le", "sa", "eb", "ap", "ne":
		return op + val
	default:
		return val
	}
}

func mapDateFilterPrefix(op string) string {
	switch op {
	case "eq", "ne", "gt", "lt", "ge", "le", "sa", "eb", "ap":
		return op
	default:
		return "eq"
	}
}

func mapQuantityFilterPrefix(op string) string {
	switch op {
	case "eq", "ne", "gt", "lt", "ge", "le", "ap":
		return op
	default:
		return "eq"
	}
}

func matchFilterStringOp(idx *SearchIndexes, spName, op, val string) bool {
	if idx == nil {
		return op == "ne"
	}
	needle := strings.ToLower(strings.TrimSpace(val))
	for _, st := range idx.Strings {
		if st.SpName != spName {
			continue
		}
		cand := strings.ToLower(strings.TrimSpace(st.SpValue))
		switch op {
		case "eq":
			if cand == needle || strings.HasPrefix(cand, needle) {
				return true
			}
		case "ne":
			if cand == needle || strings.HasPrefix(cand, needle) {
				return false
			}
		case "co":
			if strings.Contains(cand, needle) {
				return true
			}
		case "sw":
			if strings.HasPrefix(cand, needle) {
				return true
			}
		case "ew":
			if strings.HasSuffix(cand, needle) {
				return true
			}
		}
	}
	return op == "ne"
}

// MatchCompositeParams evaluates all 4 composite search parameter families against idx.
func MatchCompositeParams(idx *SearchIndexes, params SearchParams) bool {
	if len(params.CompositeTokenQuantities) == 0 &&
		len(params.CompositeTokenTokens) == 0 &&
		len(params.CompositeTokenDates) == 0 &&
		len(params.CompositeTokenStrings) == 0 {
		return true
	}
	if idx == nil {
		return false
	}

	for _, orGroup := range params.CompositeTokenQuantities {
		groupMatched := false
		for _, cp := range orGroup {
			if matchCompositeTokenQuantityItem(idx, cp) {
				groupMatched = true
				break
			}
		}
		if !groupMatched {
			return false
		}
	}

	for _, orGroup := range params.CompositeTokenTokens {
		groupMatched := false
		for _, cp := range orGroup {
			if matchCompositeTokenTokenItem(idx, cp) {
				groupMatched = true
				break
			}
		}
		if !groupMatched {
			return false
		}
	}

	for _, orGroup := range params.CompositeTokenDates {
		groupMatched := false
		for _, cp := range orGroup {
			if MatchIndexToken(idx, "code", formatSysCode(cp.TokenSystem, cp.TokenCode)) &&
				MatchDateParam(idx, "value-date", cp.Date) {
				groupMatched = true
				break
			}
		}
		if !groupMatched {
			return false
		}
	}

	for _, orGroup := range params.CompositeTokenStrings {
		groupMatched := false
		for _, cp := range orGroup {
			if MatchIndexToken(idx, "code", formatSysCode(cp.TokenSystem, cp.TokenCode)) &&
				MatchIndexString(idx, "value-string", cp.Value) {
				groupMatched = true
				break
			}
		}
		if !groupMatched {
			return false
		}
	}

	return true
}

func matchCompositeTokenQuantityItem(idx *SearchIndexes, cp CompositeTokenQuantityParam) bool {
	compKey := "comp-cvq:" + cp.TokenCode
	if cp.TokenSystem != "" {
		compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
	}
	matchComponent := func() bool {
		if MatchQuantityParam(idx, compKey, cp.Quantity) {
			return true
		}
		if cp.TokenSystem == "" {
			suffix := "|" + cp.TokenCode
			for _, q := range idx.Quantities {
				if strings.HasPrefix(q.SpName, "comp-cvq:") &&
					(q.SpName == "comp-cvq:"+cp.TokenCode || strings.HasSuffix(q.SpName, suffix)) &&
					MatchSingleQuantity(q, cp.Quantity) {
					return true
				}
			}
		}
		return false
	}
	matchTopLevel := func() bool {
		return MatchIndexToken(idx, "code", formatSysCode(cp.TokenSystem, cp.TokenCode)) &&
			MatchQuantityParam(idx, "value-quantity", cp.Quantity)
	}
	switch cp.ParamName {
	case "component-code-value-quantity":
		return matchComponent()
	case "combo-code-value-quantity":
		return matchComponent() || matchTopLevel()
	default:
		return matchTopLevel()
	}
}

func matchCompositeTokenTokenItem(idx *SearchIndexes, cp CompositeTokenTokenParam) bool {
	compKey := "comp-cvc:" + cp.TokenCode
	if cp.TokenSystem != "" {
		compKey = "comp-cvc:" + cp.TokenSystem + "|" + cp.TokenCode
	}
	valToken := formatSysCode(cp.ValueSystem, cp.ValueCode)
	matchComponent := func() bool {
		if MatchIndexToken(idx, compKey, valToken) {
			return true
		}
		if cp.TokenSystem == "" {
			suffix := "|" + cp.TokenCode
			for _, t := range idx.Tokens {
				if strings.HasPrefix(t.SpName, "comp-cvc:") &&
					(t.SpName == "comp-cvc:"+cp.TokenCode || strings.HasSuffix(t.SpName, suffix)) &&
					matchSingleTokenRow(t, cp.ValueSystem, cp.ValueCode) {
					return true
				}
			}
		}
		return false
	}
	matchTopLevel := func() bool {
		return MatchIndexToken(idx, "code", formatSysCode(cp.TokenSystem, cp.TokenCode)) &&
			MatchIndexToken(idx, "value-concept", valToken)
	}
	switch cp.ParamName {
	case "component-code-value-concept":
		return matchComponent()
	case "combo-code-value-concept":
		return matchComponent() || matchTopLevel()
	default:
		return matchTopLevel()
	}
}

func matchSingleTokenRow(t SpidxToken, sys, code string) bool {
	if sys != "" && t.SpSystem != sys {
		return false
	}
	return strings.EqualFold(t.SpValue, code)
}

func formatSysCode(sys, code string) string {
	if sys != "" {
		return sys + "|" + code
	}
	return code
}
