package server

import (
	"encoding/base64"
	"encoding/hex"
	"html"
	"math"
	"strconv"
	"strings"
	"time"
)

func evalFHIRPathMathAndFHIRFunc(current []any, scopeInput []any, ctx fhirPathContext, fnName string, args []string) ([]any, bool) {
	handled := true
	res := func() []any {
		switch strings.ToLower(fnName) {
		case "abs":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if av, ok := absFHIRPathValue(item); ok {
					out = append(out, av)
				}
			}
			return out

		case "ceiling":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok {
					out = append(out, int(math.Ceil(fv)))
				}
			}
			return out

		case "floor":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok {
					out = append(out, int(math.Floor(fv)))
				}
			}
			return out

		case "truncate":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok {
					out = append(out, int(math.Trunc(fv)))
				}
			}
			return out

		case "round":
			if len(current) == 0 {
				return nil
			}
			precision := 0
			if len(args) == 1 {
				pVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
				if len(pVals) != 1 {
					return nil
				}
				p, ok := toInt(pVals[0])
				if !ok || p < 0 {
					return nil
				}
				precision = p
			}
			var out []any
			for _, item := range current {
				fv, ok := toFloat(item)
				if !ok {
					continue
				}
				pow := math.Pow(10, float64(precision))
				rounded := math.Round(fv*pow) / pow
				out = append(out, fhirTypedValue{
					val:      rounded,
					fhirType: "System.Decimal",
					decText:  strconv.FormatFloat(rounded, 'f', precision, 64),
				})
			}
			return out

		case "sqrt":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok && fv >= 0 {
					res := math.Sqrt(fv)
					out = append(out, fhirTypedValue{val: res, fhirType: "System.Decimal"})
				}
			}
			return out

		case "exp":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok {
					out = append(out, fhirTypedValue{val: math.Exp(fv), fhirType: "System.Decimal"})
				}
			}
			return out

		case "ln":
			if len(current) == 0 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok && fv > 0 {
					out = append(out, fhirTypedValue{val: math.Log(fv), fhirType: "System.Decimal"})
				}
			}
			return out

		case "log":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			bVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(bVals) != 1 {
				return nil
			}
			base, ok := toFloat(bVals[0])
			if !ok || base <= 0 || base == 1 {
				return nil
			}
			var out []any
			for _, item := range current {
				if fv, ok := toFloat(item); ok && fv > 0 {
					out = append(out, fhirTypedValue{val: math.Log(fv) / math.Log(base), fhirType: "System.Decimal"})
				}
			}
			return out

		case "power":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			eVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(eVals) != 1 {
				return nil
			}
			expVal, ok := toFloat(eVals[0])
			if !ok {
				return nil
			}
			expInt, isInt2 := toIntStrict(eVals[0])
			var out []any
			for _, item := range current {
				fv, ok := toFloat(item)
				if !ok {
					continue
				}
				res := math.Pow(fv, expVal)
				if math.IsNaN(res) || math.IsInf(res, 0) {
					continue
				}
				if _, isInt1 := toIntStrict(item); isInt1 && isInt2 && expInt >= 0 {
					out = append(out, int(math.Round(res)))
				} else {
					out = append(out, fhirTypedValue{val: res, fhirType: "System.Decimal"})
				}
			}
			return out

		case "encode":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			fVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			format := strings.ToLower(strings.Trim(args[0], "'\""))
			if len(fVals) == 1 {
				if fs, ok := unwrapFHIRTyped(fVals[0]).(string); ok {
					format = strings.ToLower(fs)
				}
			}
			var out []any
			for _, item := range current {
				s, ok := unwrapFHIRTyped(item).(string)
				if !ok {
					continue
				}
				switch format {
				case "hex":
					out = append(out, hex.EncodeToString([]byte(s)))
				case "urlbase64":
					out = append(out, base64.URLEncoding.EncodeToString([]byte(s)))
				default:
					out = append(out, base64.StdEncoding.EncodeToString([]byte(s)))
				}
			}
			return out

		case "decode":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			fVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			format := strings.ToLower(strings.Trim(args[0], "'\""))
			if len(fVals) == 1 {
				if fs, ok := unwrapFHIRTyped(fVals[0]).(string); ok {
					format = strings.ToLower(fs)
				}
			}
			var out []any
			for _, item := range current {
				s, ok := unwrapFHIRTyped(item).(string)
				if !ok {
					continue
				}
				switch format {
				case "hex":
					if b, err := hex.DecodeString(s); err == nil {
						out = append(out, string(b))
					}
				case "urlbase64":
					if b, err := base64.URLEncoding.DecodeString(s); err == nil {
						out = append(out, string(b))
					}
				default:
					if b, err := base64.StdEncoding.DecodeString(s); err == nil {
						out = append(out, string(b))
					}
				}
			}
			return out

		case "escape":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			fVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			format := strings.ToLower(strings.Trim(args[0], "'\""))
			if len(fVals) == 1 {
				if fs, ok := unwrapFHIRTyped(fVals[0]).(string); ok {
					format = strings.ToLower(fs)
				}
			}
			var out []any
			for _, item := range current {
				s, ok := unwrapFHIRTyped(item).(string)
				if !ok {
					continue
				}
				switch format {
				case "json":
					escaped := strings.ReplaceAll(s, `\`, `\\`)
					escaped = strings.ReplaceAll(escaped, `"`, `\"`)
					out = append(out, escaped)
				default:
					escHTML := strings.ReplaceAll(html.EscapeString(s), "&#34;", "&quot;")
					escHTML = strings.ReplaceAll(escHTML, "&#39;", "&apos;")
					out = append(out, escHTML)
				}
			}
			return out

		case "unescape":
			if len(current) == 0 || len(args) != 1 {
				return nil
			}
			fVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			format := strings.ToLower(strings.Trim(args[0], "'\""))
			if len(fVals) == 1 {
				if fs, ok := unwrapFHIRTyped(fVals[0]).(string); ok {
					format = strings.ToLower(fs)
				}
			}
			var out []any
			for _, item := range current {
				s, ok := unwrapFHIRTyped(item).(string)
				if !ok {
					continue
				}
				switch format {
				case "json":
					out = append(out, unescapeJSONFragment(s))
				default:
					out = append(out, html.UnescapeString(s))
				}
			}
			return out

		case "sort", "sortdesc":
			if len(current) <= 1 {
				return current
			}
			return evalSortCollection(current, ctx, fnName, args)

		case "sum":
			if len(current) == 0 {
				return []any{0}
			}
			sum := 0.0
			allInt := true
			for _, item := range current {
				if _, isI := toIntStrict(item); !isI {
					allInt = false
				}
				if fv, ok := toFloat(item); ok {
					sum += fv
				}
			}
			if allInt {
				return []any{int(math.Round(sum))}
			}
			return []any{sum}

		case "avg":
			if len(current) == 0 {
				return nil
			}
			sum := 0.0
			count := 0
			for _, item := range current {
				if fv, ok := toFloat(item); ok {
					sum += fv
					count++
				}
			}
			if count == 0 {
				return nil
			}
			return []any{sum / float64(count)}

		case "min":
			if len(current) == 0 {
				return nil
			}
			best := current[0]
			for _, item := range current[1:] {
				if compareScalarForSort(item, best) < 0 {
					best = item
				}
			}
			return []any{best}

		case "max":
			if len(current) == 0 {
				return nil
			}
			best := current[0]
			for _, item := range current[1:] {
				if compareScalarForSort(item, best) > 0 {
					best = item
				}
			}
			return []any{best}

		case "aggregate":
			if len(args) == 0 {
				return nil
			}
			var total []any
			if len(args) >= 2 {
				total = evalFHIRPathExpr(scopeInput, ctx, args[1])
			}
			for i, it := range current {
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = i
				subCtx.total = len(current)
				subCtx.aggTotal = total
				subCtx.hasAggTotal = true
				total = evalFHIRPathExpr([]any{it}, subCtx, args[0])
			}
			return total

		// FHIR R4 Specific Functions
		case "extension":
			if len(args) != 1 {
				return nil
			}
			uVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			extURL := strings.Trim(args[0], "'\"")
			if len(uVals) == 1 {
				if s, ok := unwrapFHIRTyped(uVals[0]).(string); ok {
					extURL = s
				}
			}
			var matched []any
			for _, it := range current {
				var extSlice []any
				if tv, isTV := it.(fhirTypedValue); isTV {
					if tv.primMeta != nil {
						extSlice, _ = tv.primMeta["extension"].([]any)
					}
					if len(extSlice) == 0 {
						if m, okM := tv.val.(map[string]any); okM {
							extSlice, _ = m["extension"].([]any)
						}
					}
				} else if m, ok := it.(map[string]any); ok {
					extSlice, _ = m["extension"].([]any)
				}
				for _, e := range extSlice {
					if em, ok := e.(map[string]any); ok {
						if u, _ := em["url"].(string); u == extURL {
							matched = append(matched, em)
						}
					}
				}
			}
			return matched

		case "resolve":
			var resolved []any
			for _, it := range current {
				refStr := ""
				switch v := unwrapFHIRTyped(it).(type) {
				case string:
					refStr = v
				case map[string]any:
					refStr, _ = v["reference"].(string)
				}
				if refStr == "" {
					continue
				}
				if strings.HasPrefix(refStr, "#") && ctx.root != nil {
					targetID := strings.TrimPrefix(refStr, "#")
					if contained, ok := ctx.root["contained"].([]any); ok {
						for _, c := range contained {
							if cm, ok := c.(map[string]any); ok {
								if cid, _ := cm["id"].(string); cid == targetID {
									resolved = append(resolved, cm)
								}
							}
						}
					}
				} else {
					resolved = append(resolved, refStr)
				}
			}
			return resolved

		case "getresourcekey":
			items := current
			if len(items) == 0 && ctx.root != nil {
				items = []any{ctx.root}
			}
			var keys []any
			for _, it := range items {
				if m, ok := unwrapFHIRTyped(it).(map[string]any); ok {
					if id, ok := m["id"].(string); ok && strings.TrimSpace(id) != "" {
						keys = append(keys, strings.TrimSpace(id))
					}
				}
			}
			if len(keys) == 0 && ctx.root != nil {
				if id, ok := ctx.root["id"].(string); ok && strings.TrimSpace(id) != "" {
					keys = append(keys, strings.TrimSpace(id))
				}
			}
			return keys

		case "getreferencekey":
			targetType := ""
			if len(args) >= 1 {
				targetType = strings.Trim(strings.TrimSpace(args[0]), "'\"")
			}
			var keys []any
			for _, it := range current {
				refStr := ""
				refType := ""
				switch v := unwrapFHIRTyped(it).(type) {
				case string:
					refStr = strings.TrimSpace(v)
				case map[string]any:
					refStr, _ = v["reference"].(string)
					refStr = strings.TrimSpace(refStr)
					refType, _ = v["type"].(string)
				}
				if refStr == "" {
					continue
				}
				if strings.HasPrefix(refStr, "urn:uuid:") {
					if targetType == "" || strings.EqualFold(refType, targetType) {
						keys = append(keys, strings.TrimPrefix(refStr, "urn:uuid:"))
					}
					continue
				}
				parts := strings.Split(refStr, "/")
				if len(parts) >= 2 {
					actualType := parts[len(parts)-2]
					actualID := parts[len(parts)-1]
					if (targetType == "" || strings.EqualFold(actualType, targetType)) && actualID != "" {
						keys = append(keys, actualID)
					}
				} else if len(parts) == 1 && (targetType == "" || strings.EqualFold(refType, targetType)) {
					keys = append(keys, parts[0])
				}
			}
			return keys

		case "today":
			return []any{fhirTypedValue{val: time.Now().UTC().Format("2006-01-02"), fhirType: "System.Date"}}

		case "now":
			return []any{fhirTypedValue{val: time.Now().UTC().Format(time.RFC3339), fhirType: "System.DateTime"}}

		case "timeofday":
			tStr := time.Now().UTC().Format("15:04:05")
			return []any{fhirTypedValue{val: tStr, fhirType: "System.Time", decText: "T" + tStr}}

		case "trace", "definevariable":
			return current

		case "check":
			if len(args) >= 1 {
				subCtx := ctx
				if len(current) == 1 {
					subCtx.thisItem = current[0]
				}
				if b, ok := fhirPathSingletonBool(evalFHIRPathExpr(current, subCtx, args[0])); !ok || !b {
					return nil
				}
			}
			return current
		default:
			handled = false
			return nil
		}
	}()
	return res, handled
}
