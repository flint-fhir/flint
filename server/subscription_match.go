package server

import (
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func subscriptionMatchesResourceWithMeta(criteria, resType, resID string, lastUpdated time.Time, idx *store.SearchIndexes) bool {
	criteria = strings.TrimSpace(criteria)
	if criteria == "" {
		return false
	}
	targetType := criteria
	queryPart := ""
	if qIdx := strings.IndexByte(criteria, '?'); qIdx != -1 {
		targetType = strings.TrimSpace(criteria[:qIdx])
		queryPart = criteria[qIdx+1:]
	}
	if !strings.EqualFold(targetType, resType) {
		return false
	}
	if queryPart == "" {
		return true
	}
	vals, err := url.ParseQuery(queryPart)
	if err != nil {
		return false
	}
	sp := store.BuildSearchParamsFromQuery("", resType, vals)

	if sp.ID != "" {
		matchedID := false
		for part := range strings.SplitSeq(sp.ID, ",") {
			trimmed := strings.TrimSpace(part)
			if sIdx := strings.LastIndexByte(trimmed, '/'); sIdx != -1 {
				trimmed = trimmed[sIdx+1:]
			}
			if trimmed == resID {
				matchedID = true
				break
			}
		}
		if !matchedID {
			return false
		}
	}

	if len(sp.LastUpdated) > 0 && !lastUpdated.IsZero() {
		for _, luOp := range sp.LastUpdated {
			if !matchSubscriptionDateOp(lastUpdated, lastUpdated, luOp) {
				return false
			}
		}
	}

	if idx == nil {
		idx = &store.SearchIndexes{}
	}

	// 1. Missing (:missing=true/false)
	for spName, wantMissing := range sp.Missing {
		present := subscriptionIdxHasParam(idx, spName)
		if wantMissing && present {
			return false
		}
		if !wantMissing && !present {
			return false
		}
	}

	// 2. Token filters (supports system|code, |code, system|, :not, multipleOr, multipleAnd)
	tokenFilters := sp.TokenFilters
	if len(tokenFilters) == 0 && len(sp.Tokens) > 0 {
		tokenFilters = make(map[string][]string, len(sp.Tokens))
		for k, v := range sp.Tokens {
			tokenFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range tokenFilters {
		baseName, modifier := splitSubParamModifier(spKey)
		for _, rawVal := range filterVals {
			orMatched := false
			for part := range strings.SplitSeq(rawVal, ",") {
				want := strings.TrimSpace(part)
				if want == "" {
					continue
				}
				if matchSubscriptionToken(idx.Tokens, baseName, want) {
					orMatched = true
					break
				}
			}
			if modifier == "not" {
				if orMatched {
					return false
				}
			} else if !orMatched {
				return false
			}
		}
	}

	// 3. String filters (supports default prefix, :exact, :contains, multipleOr, multipleAnd)
	stringFilters := sp.StringFilters
	if len(stringFilters) == 0 && len(sp.Strings) > 0 {
		stringFilters = make(map[string][]string, len(sp.Strings))
		for k, v := range sp.Strings {
			stringFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range stringFilters {
		baseName, modifier := splitSubParamModifier(spKey)
		for _, rawVal := range filterVals {
			orMatched := false
			for part := range strings.SplitSeq(rawVal, ",") {
				want := strings.ToLower(strings.TrimSpace(part))
				if want == "" {
					continue
				}
				for _, st := range idx.Strings {
					if !strings.EqualFold(st.SpName, baseName) {
						continue
					}
					cand := strings.ToLower(st.SpValue)
					switch modifier {
					case "exact":
						if cand == want {
							orMatched = true
						}
					case "contains":
						if strings.Contains(cand, want) {
							orMatched = true
						}
					default:
						if strings.HasPrefix(cand, want) {
							orMatched = true
						}
					}
					if orMatched {
						break
					}
				}
				if orMatched {
					break
				}
			}
			if !orMatched {
				return false
			}
		}
	}

	// 4. Reference filters (supports TargetType/id, :TargetType modifier, and bare id)
	referenceFilters := sp.ReferenceFilters
	if len(referenceFilters) == 0 && len(sp.References) > 0 {
		referenceFilters = make(map[string][]string, len(sp.References))
		for k, v := range sp.References {
			referenceFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range referenceFilters {
		baseName, modType := splitSubParamModifier(spKey)
		for _, rawVal := range filterVals {
			orMatched := false
			for part := range strings.SplitSeq(rawVal, ",") {
				want := strings.TrimSpace(part)
				if want == "" {
					continue
				}
				wantType := modType
				wantID := want
				if parts := strings.SplitN(want, "/", 2); len(parts) == 2 {
					wantType = parts[0]
					wantID = parts[1]
				}
				for _, rf := range idx.References {
					if !strings.EqualFold(rf.SpName, baseName) {
						continue
					}
					if rf.TargetID != wantID {
						continue
					}
					if wantType != "" && rf.TargetType != "" && !strings.EqualFold(rf.TargetType, wantType) {
						continue
					}
					orMatched = true
					break
				}
				if orMatched {
					break
				}
			}
			if !orMatched {
				return false
			}
		}
	}

	// 5. Date filters (supports eq, ne, lt, eb, le, gt, sa, ge, ap and multi-bound ranges)
	dateFilters := sp.DateFilters
	if len(dateFilters) == 0 && len(sp.Dates) > 0 {
		dateFilters = make(map[string][]store.DateOp, len(sp.Dates))
		for k, v := range sp.Dates {
			dateFilters[k] = []store.DateOp{v}
		}
	}
	for spName, ops := range dateFilters {
		if len(ops) == 0 {
			continue
		}
		matchedRow := false
		for _, dt := range idx.Dates {
			if !strings.EqualFold(dt.SpName, spName) {
				continue
			}
			allBoundsOK := true
			for _, op := range ops {
				if !matchSubscriptionDateOp(dt.SpLow, dt.SpHigh, op) {
					allBoundsOK = false
					break
				}
			}
			if allBoundsOK {
				matchedRow = true
				break
			}
		}
		if !matchedRow {
			return false
		}
	}

	// 6. Quantity filters (supports eq, ne, lt, le, gt, ge + system/code and multi-bound ranges)
	quantityFilters := sp.QuantityFilters
	if len(quantityFilters) == 0 && len(sp.Quantities) > 0 {
		quantityFilters = make(map[string][]store.QuantityOp, len(sp.Quantities))
		for k, v := range sp.Quantities {
			quantityFilters[k] = []store.QuantityOp{v}
		}
	}
	for spName, ops := range quantityFilters {
		if len(ops) == 0 {
			continue
		}
		matchedRow := false
		for _, qt := range idx.Quantities {
			if !strings.EqualFold(qt.SpName, spName) {
				continue
			}
			allBoundsOK := true
			for _, op := range ops {
				if !matchSubscriptionQuantityOp(qt, op) {
					allBoundsOK = false
					break
				}
			}
			if allBoundsOK {
				matchedRow = true
				break
			}
		}
		if !matchedRow {
			return false
		}
	}

	// 7. URI filters (supports exact, :below, :above across spidx_uri and spidx_token)
	uriFilters := sp.URIFilters
	if len(uriFilters) == 0 && len(sp.URIs) > 0 {
		uriFilters = make(map[string][]string, len(sp.URIs))
		for k, v := range sp.URIs {
			uriFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range uriFilters {
		baseName, modifier := splitSubParamModifier(spKey)
		var candidates []string
		for _, u := range idx.URIs {
			if strings.EqualFold(u.SpName, baseName) {
				candidates = append(candidates, u.SpValue)
			}
		}
		for _, t := range idx.Tokens {
			if strings.EqualFold(t.SpName, baseName) {
				candidates = append(candidates, t.SpValue)
			}
		}
		for _, rawVal := range filterVals {
			orMatched := false
			for part := range strings.SplitSeq(rawVal, ",") {
				v := strings.TrimSpace(part)
				if v == "" {
					continue
				}
				for _, cand := range candidates {
					switch modifier {
					case "below":
						baseURI := strings.TrimSuffix(v, "/")
						if cand == v || cand == baseURI || strings.HasPrefix(cand, baseURI+"/") {
							orMatched = true
						}
					case "above":
						baseCand := strings.TrimSuffix(cand, "/")
						baseV := strings.TrimSuffix(v, "/")
						if cand == v || baseCand == baseV || strings.HasPrefix(baseV, baseCand+"/") {
							orMatched = true
						}
					default:
						if cand == v {
							orMatched = true
						}
					}
					if orMatched {
						break
					}
				}
				if orMatched {
					break
				}
			}
			if !orMatched {
				return false
			}
		}
	}

	// 8. Composite token$quantity filters (code-value-quantity, component-code-value-quantity, combo-code-value-quantity)
	for _, orGroup := range sp.CompositeTokenQuantities {
		groupMatched := false
		for _, cp := range orGroup {
			if matchSubscriptionCompositeTokenQuantity(idx, cp) {
				groupMatched = true
				break
			}
		}
		if len(orGroup) > 0 && !groupMatched {
			return false
		}
	}

	return true
}

func splitSubParamModifier(spKey string) (string, string) {
	if cIdx := strings.IndexByte(spKey, ':'); cIdx != -1 {
		return spKey[:cIdx], spKey[cIdx+1:]
	}
	return spKey, ""
}

func subscriptionIdxHasParam(idx *store.SearchIndexes, spName string) bool {
	if idx == nil {
		return false
	}
	for _, t := range idx.Tokens {
		if strings.EqualFold(t.SpName, spName) {
			return true
		}
	}
	for _, s := range idx.Strings {
		if strings.EqualFold(s.SpName, spName) {
			return true
		}
	}
	for _, d := range idx.Dates {
		if strings.EqualFold(d.SpName, spName) {
			return true
		}
	}
	for _, q := range idx.Quantities {
		if strings.EqualFold(q.SpName, spName) {
			return true
		}
	}
	for _, r := range idx.References {
		if strings.EqualFold(r.SpName, spName) {
			return true
		}
	}
	for _, u := range idx.URIs {
		if strings.EqualFold(u.SpName, spName) {
			return true
		}
	}
	return false
}

func matchSubscriptionToken(tokens []store.SpidxToken, baseName, want string) bool {
	wantSys := ""
	wantCode := want
	hasPipe := false
	if p := strings.SplitN(want, "|", 2); len(p) == 2 {
		wantSys = p[0]
		wantCode = p[1]
		hasPipe = true
	}
	normWantCode := strings.ToLower(strings.ReplaceAll(wantCode, "_", "-"))
	for _, tok := range tokens {
		if !strings.EqualFold(tok.SpName, baseName) {
			continue
		}
		normTokVal := strings.ToLower(strings.ReplaceAll(tok.SpValue, "_", "-"))
		if hasPipe {
			if wantSys == "" {
				if tok.SpSystem == "" && (strings.EqualFold(tok.SpValue, wantCode) || normTokVal == normWantCode) {
					return true
				}
			} else if wantCode == "" {
				if tok.SpSystem == wantSys {
					return true
				}
			} else if (tok.SpSystem == wantSys || tok.SpSystem == "") && (strings.EqualFold(tok.SpValue, wantCode) || normTokVal == normWantCode) {
				return true
			}
		} else if strings.EqualFold(tok.SpValue, wantCode) || normTokVal == normWantCode {
			return true
		}
	}
	return false
}

func matchSubscriptionDateOp(spLow, spHigh time.Time, op store.DateOp) bool {
	low := op.Value
	high := op.High
	if high.IsZero() || !high.After(low) {
		high = low
	}
	if spHigh.IsZero() || spHigh.Before(spLow) {
		spHigh = spLow
	}
	hasInterval := high.After(low)
	switch op.Prefix {
	case "lt", "eb":
		return spLow.Before(low)
	case "le":
		if hasInterval {
			return spLow.Before(high)
		}
		return !spLow.After(low)
	case "gt", "sa":
		if hasInterval {
			return !spHigh.Before(high)
		}
		return spHigh.After(low)
	case "ge":
		return !spHigh.Before(low)
	case "ne":
		if hasInterval {
			return spLow.Before(low) || !spLow.Before(high) || spHigh.After(high)
		}
		return spLow.Before(low) || spHigh.After(low)
	case "ap":
		approxLow := low.Add(-24 * time.Hour)
		approxHigh := high.Add(24 * time.Hour)
		return !spLow.After(approxHigh) && !spHigh.Before(approxLow)
	default: // "eq"
		if hasInterval {
			return !spLow.Before(low) && spLow.Before(high) && !spHigh.After(high)
		}
		return !spLow.Before(low) && !spHigh.After(low)
	}
}

func matchSubscriptionQuantityOp(qt store.SpidxQuantity, op store.QuantityOp) bool {
	if op.System != "" && qt.SpSystem != op.System {
		return false
	}
	if op.Code != "" && !strings.EqualFold(qt.SpCode, op.Code) {
		return false
	}
	switch op.Prefix {
	case "ne":
		return math.Abs(qt.SpValue-op.Value) > 1e-6
	case "lt":
		return qt.SpValue < op.Value
	case "le":
		return qt.SpValue <= op.Value
	case "gt":
		return qt.SpValue > op.Value
	case "ge":
		return qt.SpValue >= op.Value
	default: // "eq"
		return math.Abs(qt.SpValue-op.Value) <= 1e-6
	}
}

func matchSubscriptionCompositeTokenQuantity(idx *store.SearchIndexes, cp store.CompositeTokenQuantityParam) bool {
	matchComp := func() bool {
		compKey := "comp-cvq:" + cp.TokenCode
		if cp.TokenSystem != "" {
			compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
		}
		for _, qt := range idx.Quantities {
			matchedName := strings.EqualFold(qt.SpName, compKey)
			if !matchedName && cp.TokenSystem == "" && strings.HasPrefix(qt.SpName, "comp-cvq:") && strings.HasSuffix(strings.ToLower(qt.SpName), "|"+strings.ToLower(cp.TokenCode)) {
				matchedName = true
			}
			if matchedName && matchSubscriptionQuantityOp(qt, cp.Quantity) {
				return true
			}
		}
		return false
	}
	matchTop := func() bool {
		wantTok := cp.TokenCode
		if cp.TokenSystem != "" {
			wantTok = cp.TokenSystem + "|" + cp.TokenCode
		}
		if !matchSubscriptionToken(idx.Tokens, "code", wantTok) {
			return false
		}
		for _, qt := range idx.Quantities {
			if strings.EqualFold(qt.SpName, "value-quantity") && matchSubscriptionQuantityOp(qt, cp.Quantity) {
				return true
			}
		}
		return false
	}
	switch cp.ParamName {
	case "component-code-value-quantity":
		return matchComp()
	case "combo-code-value-quantity":
		return matchComp() || matchTop()
	default:
		return matchTop()
	}
}
