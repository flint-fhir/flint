package server

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

func evalFHIRPathStringAndConvertFunc(current []any, scopeInput []any, ctx fhirPathContext, fnName string, args []string) ([]any, bool) {
	handled := true
	res := func() []any {
		switch strings.ToLower(fnName) {
		case "tostring":
			if len(current) != 1 {
				return nil
			}
			if s, ok := toStringConv(current[0]); ok {
				return []any{s}
			}
			return nil

		case "convertstostring":
			if len(current) != 1 {
				return nil
			}
			_, ok := toStringConv(current[0])
			return []any{ok}

		case "tointeger":
			if len(current) != 1 {
				return nil
			}
			if iv, ok := toIntegerConv(current[0]); ok {
				return []any{iv}
			}
			return nil

		case "convertstointeger":
			if len(current) != 1 {
				return nil
			}
			_, ok := toIntegerConv(current[0])
			return []any{ok}

		case "todecimal":
			if len(current) != 1 {
				return nil
			}
			if tv, ok := toDecimalTypedConv(current[0]); ok {
				return []any{tv}
			}
			return nil

		case "convertstodecimal":
			if len(current) != 1 {
				return nil
			}
			_, ok := toDecimalTypedConv(current[0])
			return []any{ok}

		case "toboolean":
			if len(current) != 1 {
				return nil
			}
			if bv, ok := toBooleanConv(current[0]); ok {
				return []any{bv}
			}
			return nil

		case "convertstoboolean":
			if len(current) != 1 {
				return nil
			}
			_, ok := toBooleanConv(current[0])
			return []any{ok}

		case "todate":
			if len(current) != 1 {
				return nil
			}
			if tv, ok := toDateConv(current[0]); ok {
				return []any{tv}
			}
			return nil

		case "convertstodate":
			if len(current) != 1 {
				return nil
			}
			_, ok := toDateConv(current[0])
			return []any{ok}

		case "todatetime":
			if len(current) != 1 {
				return nil
			}
			if tv, ok := toDateTimeConv(current[0]); ok {
				return []any{tv}
			}
			return nil

		case "convertstodatetime":
			if len(current) != 1 {
				return nil
			}
			_, ok := toDateTimeConv(current[0])
			return []any{ok}

		case "totime":
			if len(current) != 1 {
				return nil
			}
			if tv, ok := toTimeConv(current[0]); ok {
				return []any{tv}
			}
			return nil

		case "convertstotime":
			if len(current) != 1 {
				return nil
			}
			_, ok := toTimeConv(current[0])
			return []any{ok}

		case "toquantity":
			if len(current) != 1 {
				return nil
			}
			var targetUnit string
			if len(args) == 1 {
				uVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
				if len(uVals) == 1 {
					targetUnit, _ = unwrapFHIRTyped(uVals[0]).(string)
				}
			}
			if qv, ok := toQuantityConv(current[0], targetUnit); ok {
				return []any{qv}
			}
			return nil

		case "convertstoquantity":
			if len(current) != 1 {
				return nil
			}
			var targetUnit string
			if len(args) == 1 {
				uVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
				if len(uVals) == 1 {
					targetUnit, _ = unwrapFHIRTyped(uVals[0]).(string)
				}
			}
			_, ok := toQuantityConv(current[0], targetUnit)
			return []any{ok}

		case "precision":
			if len(current) != 1 {
				return nil
			}
			if p, ok := evalPrecision(current[0]); ok {
				return []any{p}
			}
			return nil

		case "lowboundary", "highboundary":
			if len(current) != 1 {
				return nil
			}
			hasPrec := false
			prec := -1
			if len(args) >= 1 {
				pVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
				if len(pVals) != 1 {
					return nil
				}
				p, ok := toInt(pVals[0])
				if !ok {
					return nil
				}
				hasPrec = true
				prec = p
			}
			if bv, ok := evalBoundary(current[0], strings.EqualFold(fnName, "lowboundary"), hasPrec, prec); ok {
				return []any{bv}
			}
			return nil

		case "comparable":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			oVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(oVals) != 1 {
				return nil
			}
			if okComp, valid := quantitiesComparable(current[0], oVals[0]); valid {
				return []any{okComp}
			}
			_, isQ1 := extractQuantityInfo(current[0])
			_, isQ2 := extractQuantityInfo(oVals[0])
			if isQ1 || isQ2 {
				return []any{false}
			}
			if tv1, ok1 := current[0].(fhirTypedValue); ok1 && isTemporalFHIRType(tv1.fhirType) {
				if tv2, ok2 := oVals[0].(fhirTypedValue); ok2 && isTemporalFHIRType(tv2.fhirType) {
					return []any{tv1.fhirType == tv2.fhirType}
				}
				return []any{false}
			}
			if tv2, ok2 := oVals[0].(fhirTypedValue); ok2 && isTemporalFHIRType(tv2.fhirType) {
				return []any{false}
			}
			u1 := unwrapFHIRTyped(current[0])
			u2 := unwrapFHIRTyped(oVals[0])
			switch v1 := u1.(type) {
			case string:
				v2, ok := u2.(string)
				return []any{ok && v1 != "" && v2 != ""}
			case int, int64, float64:
				switch u2.(type) {
				case int, int64, float64:
					return []any{true}
				default:
					return []any{false}
				}
			case bool:
				_, ok := u2.(bool)
				return []any{ok}
			default:
				return []any{false}
			}

		// String Functions
		case "indexof":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			s, okS := unwrapFHIRTyped(current[0]).(string)
			if !okS {
				return nil
			}
			subVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(subVals) != 1 {
				return nil
			}
			sub, ok := unwrapFHIRTyped(subVals[0]).(string)
			if !ok {
				return nil
			}
			if sub == "" {
				return []any{0}
			}
			byteIdx := strings.Index(s, sub)
			if byteIdx < 0 {
				return []any{-1}
			}
			return []any{utf8.RuneCountInString(s[:byteIdx])}

		case "substring":
			if len(current) != 1 || len(args) < 1 {
				return nil
			}
			s, okS := unwrapFHIRTyped(current[0]).(string)
			if !okS {
				return nil
			}
			startVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(startVals) != 1 {
				return nil
			}
			start, ok := toInt(startVals[0])
			if !ok || start < 0 {
				return nil
			}
			runes := []rune(s)
			if start >= len(runes) {
				return nil
			}
			if len(args) >= 2 {
				lenVals := evalFHIRPathExpr(scopeInput, ctx, args[1])
				if len(lenVals) == 0 {
					return []any{string(runes[start:])}
				}
				if len(lenVals) > 1 {
					return nil
				}
				l, okL := toInt(lenVals[0])
				if !okL {
					return nil
				}
				if l <= 0 {
					return []any{""}
				}
				end := len(runes)
				if l < end-start {
					end = start + l
				}
				return []any{string(runes[start:end])}
			}
			return []any{string(runes[start:])}

		case "startswith":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			s, ok := unwrapFHIRTyped(current[0]).(string)
			if !ok {
				return nil
			}
			pVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(pVals) != 1 {
				return nil
			}
			p, ok := unwrapFHIRTyped(pVals[0]).(string)
			if !ok {
				return nil
			}
			return []any{strings.HasPrefix(s, p)}

		case "endswith":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			s, ok := unwrapFHIRTyped(current[0]).(string)
			if !ok {
				return nil
			}
			sVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(sVals) != 1 {
				return nil
			}
			suf, ok := unwrapFHIRTyped(sVals[0]).(string)
			if !ok {
				return nil
			}
			return []any{strings.HasSuffix(s, suf)}

		case "contains":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			s, ok := unwrapFHIRTyped(current[0]).(string)
			if !ok {
				return nil
			}
			cVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(cVals) != 1 {
				return nil
			}
			sub, ok := unwrapFHIRTyped(cVals[0]).(string)
			if !ok {
				return nil
			}
			return []any{strings.Contains(s, sub)}

		case "upper":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					out = append(out, strings.ToUpper(s))
				}
			}
			return out

		case "lower":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					out = append(out, strings.ToLower(s))
				}
			}
			return out

		case "trim":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					out = append(out, strings.TrimSpace(s))
				}
			}
			return out

		case "replace":
			if len(current) == 0 || len(args) != 2 {
				return nil
			}
			pVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			rVals := evalFHIRPathExpr(scopeInput, ctx, args[1])
			if len(pVals) != 1 || len(rVals) != 1 {
				return nil
			}
			pat, ok1 := unwrapFHIRTyped(pVals[0]).(string)
			rep, ok2 := unwrapFHIRTyped(rVals[0]).(string)
			if !ok1 || !ok2 {
				return nil
			}
			const maxReplaceOutBytes = 1 << 20
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					if pat != "" {
						if count := strings.Count(s, pat); count > 0 {
							est := len(s) + count*(len(rep)-len(pat))
							if est > maxReplaceOutBytes {
								return nil
							}
						}
					} else if len(s)+len(rep)*(len(s)+1) > maxReplaceOutBytes {
						return nil
					}
					replaced := strings.ReplaceAll(s, pat, rep)
					if len(replaced) > maxReplaceOutBytes {
						return nil
					}
					out = append(out, replaced)
				}
			}
			return out

		case "matches", "matchesfull":
			if len(current) != 1 || len(args) != 1 {
				return nil
			}
			s, ok := unwrapFHIRTyped(current[0]).(string)
			if !ok {
				return nil
			}
			rVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(rVals) != 1 {
				return nil
			}
			pat, ok := unwrapFHIRTyped(rVals[0]).(string)
			if !ok {
				return nil
			}
			if strings.EqualFold(fnName, "matchesfull") {
				pat = "(?s)^(?:" + pat + ")$"
			} else {
				pat = "(?s)" + pat
			}
			re, err := regexp.Compile(pat)
			if err != nil {
				return nil
			}
			return []any{re.MatchString(s)}

		case "replacematches":
			if len(current) == 0 || len(args) != 2 {
				return nil
			}
			pVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			rVals := evalFHIRPathExpr(scopeInput, ctx, args[1])
			if len(pVals) != 1 || len(rVals) != 1 {
				return nil
			}
			pat, ok1 := unwrapFHIRTyped(pVals[0]).(string)
			rep, ok2 := unwrapFHIRTyped(rVals[0]).(string)
			if !ok1 || !ok2 {
				return nil
			}
			if pat == "" {
				var out []any
				for _, item := range current {
					if s, ok := unwrapFHIRTyped(item).(string); ok {
						out = append(out, s)
					}
				}
				return out
			}
			re, err := regexp.Compile("(?s)" + pat)
			if err != nil {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					out = append(out, re.ReplaceAllString(s, rep))
				}
			}
			return out

		case "length":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					out = append(out, len([]rune(s)))
				}
			}
			return out

		case "tochars":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					for _, r := range s {
						out = append(out, string(r))
					}
				}
			}
			return out

		case "split":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			sepVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(sepVals) != 1 {
				return nil
			}
			sep, ok := unwrapFHIRTyped(sepVals[0]).(string)
			if !ok {
				return nil
			}
			var out []any
			for _, item := range current {
				if s, ok := unwrapFHIRTyped(item).(string); ok {
					for _, p := range strings.Split(s, sep) {
						out = append(out, p)
					}
				}
			}
			return out

		case "join":
			if len(current) == 0 {
				return nil
			}
			sep := ""
			if len(args) == 1 {
				sepVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
				if len(sepVals) == 1 {
					if sv, ok := unwrapFHIRTyped(sepVals[0]).(string); ok {
						sep = sv
					}
				}
			}
			var strs []string
			for _, it := range current {
				if s, ok := unwrapFHIRTyped(it).(string); ok {
					strs = append(strs, s)
				} else if s, ok := toStringConv(it); ok {
					strs = append(strs, s)
				}
			}
			if len(strs) == 0 {
				return nil
			}
			return []any{strings.Join(strs, sep)}

		// Math Functions
		default:
			handled = false
			return nil
		}
	}()
	return res, handled
}
