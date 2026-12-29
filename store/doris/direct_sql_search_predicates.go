package doris

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func appendUniqueString(dst []string, vals ...string) []string {
	for _, v := range vals {
		if v == "" || slices.Contains(dst, v) {
			continue
		}
		dst = append(dst, v)
	}
	return dst
}

func mergeSearchFilterValues(multi map[string][]string, single map[string]string) map[string][]string {
	if len(multi) == 0 && len(single) == 0 {
		return nil
	}
	out := make(map[string][]string, len(multi)+len(single))
	for k, vals := range multi {
		for _, v := range vals {
			if v != "" {
				out[k] = appendUniqueString(out[k], v)
			}
		}
	}
	for k, v := range single {
		if v != "" {
			out[k] = appendUniqueString(out[k], v)
		}
	}
	return out
}

func approximateDateBounds(low, high time.Time) (time.Time, time.Time) {
	effHigh := high
	if !effHigh.After(low) {
		effHigh = low
	}
	span := effHigh.Sub(low)
	distFromNow := time.Since(low).Abs()
	margin := max(span/10, distFromNow/10, 30*24*time.Hour)
	return low.Add(-margin), effHigh.Add(margin)
}

func buildDorisTimestampCondition(colExpr string, op store.DateOp) (string, []any) {
	low := op.Value.UTC()
	high := op.High.UTC()
	if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
		high = low.Add(24 * time.Hour)
	}
	switch op.Prefix {
	case "lt", "eb":
		return colExpr + " < ?", []any{low}
	case "le":
		if high.After(low) {
			return colExpr + " < ?", []any{high}
		}
		return colExpr + " <= ?", []any{low}
	case "gt", "sa":
		if high.After(low) {
			return colExpr + " >= ?", []any{high}
		}
		return colExpr + " > ?", []any{low}
	case "ge":
		return colExpr + " >= ?", []any{low}
	case "ne":
		if high.After(low) {
			return fmt.Sprintf("(%s < ? OR %s >= ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " != ?", []any{low}
	case "ap":
		apLow, apHigh := approximateDateBounds(low, high)
		return fmt.Sprintf("(%s >= ? AND %s <= ?)", colExpr, colExpr), []any{apLow, apHigh}
	default: // "", "eq"
		if high.After(low) {
			return fmt.Sprintf("(%s >= ? AND %s < ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " = ?", []any{low}
	}
}

func appendDorisOfTypeTokenCondition(conds []string, args []any, spKey, rawVal string) ([]string, []any) {
	var orParts []string
	var orArgs []any
	for item := range strings.SplitSeq(rawVal, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.SplitN(item, "|", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return conds, args
		}
		orParts = append(orParts, "array_contains(code_tokens, ?)")
		orArgs = append(orArgs, spKey+"="+parts[0]+"|"+parts[1]+"|"+parts[2])
	}
	if len(orParts) > 0 {
		conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
		args = append(args, orArgs...)
	}
	return conds, args
}

func dorisTokenCandidatesForItem(spName, item string) ([]string, bool) {
	isEnum := store.IsEnumTokenParam(spName)
	if sys, code, hasPipe := strings.Cut(item, "|"); hasPipe {
		// System-only queries ("sys|") are not indexed as bare system tokens; let Go evaluate them.
		if code == "" {
			return nil, false
		}
		codes := appendUniqueString(nil, code)
		if isEnum {
			normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
			upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
			codes = appendUniqueString(codes, normVal, upperVal)
		}
		var out []string
		for _, c := range codes {
			if sys != "" {
				out = appendUniqueString(out, spName+"="+sys+"|"+c)
			}
			// Include bare token form to preserve enum system-optional fallback semantics.
			if sys == "" || isEnum {
				out = appendUniqueString(out, spName+"=|"+c)
			}
		}
		return out, true
	}

	vals := appendUniqueString(nil, item, strings.ToLower(item), strings.ToUpper(item))
	if isEnum {
		normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
		upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
		vals = appendUniqueString(vals, normVal, upperVal)
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = appendUniqueString(out, spName+"=|"+v)
	}
	return out, true
}

func appendDorisTokenConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.TokenFilters, params.Tokens)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if strings.HasSuffix(spKey, ":of-type") {
			for _, rawVal := range merged[spKey] {
				conds, args = appendDorisOfTypeTokenCondition(conds, args, spKey, rawVal)
			}
			continue
		}
		if strings.Contains(spKey, ":") {
			continue
		}
		for _, rawVal := range merged[spKey] {
			var orParts []string
			var orArgs []any
			canPush := true
			for item := range strings.SplitSeq(rawVal, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				cands, ok := dorisTokenCandidatesForItem(spKey, item)
				if !ok {
					canPush = false
					break
				}
				for _, tok := range cands {
					orParts = append(orParts, "array_contains(code_tokens, ?)")
					orArgs = append(orArgs, tok)
				}
			}
			if canPush && len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisReferenceConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.ContainsAny(spName, ":.") {
			continue
		}
		for _, rawRef := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawRef, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				orParts = append(orParts, "array_contains(reference_tokens, ?)")
				orArgs = append(orArgs, spName+"="+item)
				if slash := strings.LastIndexByte(item, '/'); slash != -1 {
					orParts = append(orParts, "array_contains(reference_tokens, ?)")
					orArgs = append(orArgs, spName+"="+item[slash+1:])
				}
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisURIConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.URIFilters, params.URIs)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.Contains(spName, ":") {
			continue
		}
		for _, rawURI := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawURI, ",") {
				want := strings.TrimSpace(item)
				if want == "" {
					continue
				}
				orParts = append(orParts, "array_contains(uri_tokens, ?)")
				orArgs = append(orArgs, spName+"="+want)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisExactStringConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.StringFilters, params.Strings)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if !strings.HasSuffix(spKey, ":exact") {
			continue
		}
		baseName := strings.TrimSuffix(spKey, ":exact")
		if strings.Contains(baseName, ":") {
			continue
		}
		for _, rawStr := range merged[spKey] {
			var orParts []string
			var orArgs []any
			for _, item := range store.SplitSearchORValues(rawStr) {
				// string_tokens is lowercased, so lowercase here as a superset pre-filter;
				// exact case sensitivity is enforced in Go by store.MatchIndexString.
				needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
				if needle == "" {
					continue
				}
				orParts = append(orParts, "array_contains(string_tokens, ?)")
				orArgs = append(orArgs, baseName+"="+needle)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}
