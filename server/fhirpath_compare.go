package server

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Equality, Equivalence, Ordering & Arithmetic

func compareFloatWithScale(af float64, aDT string, bf float64, bDT string, forEquivalence bool) int {
	if forEquivalence {
		hasScaleA := aDT != "" && strings.Contains(aDT, ".")
		hasScaleB := bDT != "" && strings.Contains(bDT, ".")
		if hasScaleA || hasScaleB {
			minScale := 32
			if hasScaleA {
				sa := fracDigitsCount(aDT)
				if sa < minScale {
					minScale = sa
				}
			}
			if hasScaleB {
				sb := fracDigitsCount(bDT)
				if sb < minScale {
					minScale = sb
				}
			}
			if minScale < 32 {
				pow := math.Pow(10, float64(minScale))
				ra := math.Round(af*pow) / pow
				rb := math.Round(bf*pow) / pow
				if math.Abs(ra-rb) <= 1e-9 {
					return 0
				}
				if ra < rb {
					return -1
				}
				return 1
			}
		}
	}
	if math.Abs(af-bf) <= 1e-9 {
		return 0
	}
	if af < bf {
		return -1
	}
	return 1
}

func fhirPathEqualTri(a, b any) (bool, bool) {
	qa, okQA := extractQuantityInfo(a)
	qb, okQB := extractQuantityInfo(b)
	if okQA || okQB {
		if !okQA || !okQB {
			return false, true
		}
		cmp, ok := compareQuantitiesTri(qa, qb, false)
		if !ok {
			return false, false
		}
		return cmp == 0, true
	}

	ta, okTA := extractTemporalParts(a)
	tb, okTB := extractTemporalParts(b)
	if okTA || okTB {
		if !okTA || !okTB {
			return false, true
		}
		cmp, ok, diffKind := compareTemporalsTri(ta, tb)
		if diffKind {
			return false, true
		}
		if !ok {
			return false, false
		}
		return cmp == 0, true
	}

	af, okFA := toFloat(a)
	bf, okFB := toFloat(b)
	if okFA || okFB {
		if !okFA || !okFB {
			return false, true
		}
		return math.Abs(af-bf) <= 1e-9, true
	}

	ua := unwrapFHIRTyped(a)
	ub := unwrapFHIRTyped(b)
	if as, ok1 := ua.(string); ok1 {
		if bs, ok2 := ub.(string); ok2 {
			return as == bs, true
		}
		return false, true
	}
	if ab, ok1 := ua.(bool); ok1 {
		if bb, ok2 := ub.(bool); ok2 {
			return ab == bb, true
		}
		return false, true
	}
	ma, okMA := ua.(map[string]any)
	mb, okMB := ub.(map[string]any)
	if okMA || okMB {
		if !okMA || !okMB {
			return false, true
		}
		return mapsEqualFHIR(ma, mb, false), true
	}
	return fmt.Sprintf("%v", ua) == fmt.Sprintf("%v", ub), true
}

func mapsEqualFHIR(a, b map[string]any, equiv bool) bool {
	keysA := make([]string, 0, len(a))
	for k := range a {
		if !strings.HasPrefix(k, "_") {
			keysA = append(keysA, k)
		}
	}
	keysB := make([]string, 0, len(b))
	for k := range b {
		if !strings.HasPrefix(k, "_") {
			keysB = append(keysB, k)
		}
	}
	if len(keysA) != len(keysB) {
		return false
	}
	for _, k := range keysA {
		vb, exists := b[k]
		if !exists {
			return false
		}
		va := a[k]
		arrA, isArrA := va.([]any)
		arrB, isArrB := vb.([]any)
		if isArrA || isArrB {
			if !isArrA || !isArrB || len(arrA) != len(arrB) {
				return false
			}
			if equiv {
				if !slicesBijectiveEquivalent(arrA, arrB) {
					return false
				}
			} else {
				for i := range arrA {
					if !fhirPathEqual(arrA[i], arrB[i]) {
						return false
					}
				}
			}
			continue
		}
		if equiv {
			if !fhirPathEquivalent(va, vb) {
				return false
			}
		} else {
			if !fhirPathEqual(va, vb) {
				return false
			}
		}
	}
	return true
}

func fhirPathEqual(a, b any) bool {
	eq, ok := fhirPathEqualTri(a, b)
	return ok && eq
}

func fhirPathEquivalent(a, b any) bool {
	qa, okQA := extractQuantityInfo(a)
	qb, okQB := extractQuantityInfo(b)
	if okQA || okQB {
		if !okQA || !okQB {
			return false
		}
		cmp, ok := compareQuantitiesTri(qa, qb, true)
		return ok && cmp == 0
	}

	ta, okTA := extractTemporalParts(a)
	tb, okTB := extractTemporalParts(b)
	if okTA || okTB {
		if !okTA || !okTB {
			return false
		}
		cmp, ok, _ := compareTemporalsTri(ta, tb)
		return ok && cmp == 0
	}

	af, okFA := toFloat(a)
	bf, okFB := toFloat(b)
	if okFA || okFB {
		if !okFA || !okFB {
			return false
		}
		var dtA, dtB string
		if tvA, ok := a.(fhirTypedValue); ok {
			dtA = tvA.decText
		}
		if tvB, ok := b.(fhirTypedValue); ok {
			dtB = tvB.decText
		}
		return compareFloatWithScale(af, dtA, bf, dtB, true) == 0
	}

	ua := unwrapFHIRTyped(a)
	ub := unwrapFHIRTyped(b)
	if as, ok1 := ua.(string); ok1 {
		if bs, ok2 := ub.(string); ok2 {
			normA := strings.Join(strings.Fields(strings.ToLower(as)), " ")
			normB := strings.Join(strings.Fields(strings.ToLower(bs)), " ")
			return normA == normB
		}
		return false
	}
	ma, okMA := ua.(map[string]any)
	mb, okMB := ub.(map[string]any)
	if okMA || okMB {
		if !okMA || !okMB {
			return false
		}
		return mapsEqualFHIR(ma, mb, true)
	}
	return fhirPathEqual(a, b)
}

func slicesBijectiveEquivalent(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, ai := range a {
		matched := false
		for j, bj := range b {
			if !used[j] && fhirPathEquivalent(ai, bj) {
				used[j] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func evalFHIRPathComparison(ctx fhirPathContext, lVals []any, op string, rVals []any) []any {
	switch op {
	case "=":
		if len(lVals) == 0 || len(rVals) == 0 {
			return nil
		}
		if len(lVals) != len(rVals) {
			return []any{false}
		}
		uncertain := false
		for i := range lVals {
			eq, ok := fhirPathEqualTri(lVals[i], rVals[i])
			if !ok {
				uncertain = true
				continue
			}
			if !eq {
				return []any{false}
			}
		}
		if uncertain {
			return nil
		}
		return []any{true}

	case "!=":
		eqRes := evalFHIRPathComparison(ctx, lVals, "=", rVals)
		if len(eqRes) == 0 {
			return nil
		}
		if b, ok := eqRes[0].(bool); ok {
			return []any{!b}
		}
		return nil

	case "~":
		if len(lVals) == 0 && len(rVals) == 0 {
			return []any{true}
		}
		return []any{slicesBijectiveEquivalent(lVals, rVals)}

	case "!~":
		eq := evalFHIRPathComparison(ctx, lVals, "~", rVals)
		if b, ok := singletonBool(eq); ok {
			return []any{!b}
		}
		return []any{true}

	case ">", ">=", "<", "<=":
		if len(lVals) > 1 || len(rVals) > 1 {
			ctx.setExecErr("ordering comparison requires singleton operands")
			return nil
		}
		if len(lVals) != 1 || len(rVals) != 1 {
			return nil
		}
		cmp, ok, incompat := compareOrderedItems(lVals[0], rVals[0])
		if incompat {
			ctx.setExecErr(fmt.Sprintf("incompatible operand types for %q ordering comparison", op))
			return nil
		}
		if !ok {
			return nil
		}
		switch op {
		case "<":
			return []any{cmp < 0}
		case "<=":
			return []any{cmp <= 0}
		case ">":
			return []any{cmp > 0}
		case ">=":
			return []any{cmp >= 0}
		}
	}
	return nil
}

func compareOrderedItems(a, b any) (int, bool, bool) {
	qa, okQA := extractQuantityInfo(a)
	qb, okQB := extractQuantityInfo(b)
	if okQA || okQB {
		if !okQA || !okQB {
			return 0, false, true
		}
		cmp, ok := compareQuantitiesTri(qa, qb, false)
		return cmp, ok, false
	}

	ta, okTA := extractTemporalParts(a)
	tb, okTB := extractTemporalParts(b)
	if okTA || okTB {
		if !okTA || !okTB {
			return 0, false, true
		}
		cmp, ok, diffKind := compareTemporalsTri(ta, tb)
		if diffKind {
			return 0, false, true
		}
		return cmp, ok, false
	}

	af, okFA := toFloat(a)
	bf, okFB := toFloat(b)
	if okFA || okFB {
		if !okFA || !okFB {
			return 0, false, true
		}
		if math.Abs(af-bf) <= 1e-9 {
			return 0, true, false
		}
		if af < bf {
			return -1, true, false
		}
		return 1, true, false
	}

	ua := unwrapFHIRTyped(a)
	ub := unwrapFHIRTyped(b)
	as, okSA := ua.(string)
	bs, okSB := ub.(string)
	if okSA && okSB {
		if as < bs {
			return -1, true, false
		}
		if as > bs {
			return 1, true, false
		}
		return 0, true, false
	}
	return 0, false, true
}

func evalFHIRPathAdditive(ctx fhirPathContext, lVals []any, op string, rVals []any) []any {
	if op == "&" {
		if len(lVals) > 1 || len(rVals) > 1 {
			ctx.setExecErr("'&' string concatenation requires singleton or empty operands")
			return nil
		}
		ls := ""
		if len(lVals) == 1 {
			if s, ok := unwrapFHIRTyped(lVals[0]).(string); ok {
				ls = s
			} else if s, ok := toStringConv(lVals[0]); ok {
				ls = s
			} else {
				ctx.setExecErr("'&' operand cannot be converted to string")
				return nil
			}
		}
		rs := ""
		if len(rVals) == 1 {
			if s, ok := unwrapFHIRTyped(rVals[0]).(string); ok {
				rs = s
			} else if s, ok := toStringConv(rVals[0]); ok {
				rs = s
			} else {
				ctx.setExecErr("'&' operand cannot be converted to string")
				return nil
			}
		}
		return []any{ls + rs}
	}

	if len(lVals) > 1 || len(rVals) > 1 {
		ctx.setExecErr(fmt.Sprintf("additive operator %q requires singleton operands", op))
		return nil
	}
	if len(lVals) != 1 || len(rVals) != 1 {
		return nil
	}

	if res, handled, invalidDur := evalTemporalDurationOp(lVals[0], op, rVals[0]); handled {
		if invalidDur {
			ctx.setExecErr(fmt.Sprintf("invalid temporal duration arithmetic for operator %q", op))
		}
		return res
	}

	if ls, ok1 := unwrapFHIRTyped(lVals[0]).(string); ok1 {
		if rs, ok2 := unwrapFHIRTyped(rVals[0]).(string); ok2 {
			if !isTemporalVal(lVals[0]) && !isTemporalVal(rVals[0]) {
				if op == "+" {
					return []any{ls + rs}
				}
				ctx.setExecErr("'-' subtraction is not valid on string operands")
				return nil
			}
		}
	}

	qa, okQA := extractQuantityInfo(lVals[0])
	qb, okQB := extractQuantityInfo(rVals[0])
	if okQA && okQB {
		ca := effectiveQuantityCode(qa)
		cb := effectiveQuantityCode(qb)
		if ca == cb {
			res := qa.val + qb.val
			if op == "-" {
				res = qa.val - qb.val
			}
			if qv, ok := parseQuantityLiteral(strconv.FormatFloat(res, 'f', -1, 64) + " '" + ca + "'"); ok {
				return []any{qv}
			}
		}
		return nil
	}

	li, lokInt := toIntStrict(lVals[0])
	ri, rokInt := toIntStrict(rVals[0])
	if lokInt && rokInt {
		if op == "+" {
			return []any{li + ri}
		}
		return []any{li - ri}
	}
	lf, lok := toFloat(lVals[0])
	rf, rok := toFloat(rVals[0])
	if lok && rok {
		res := lf + rf
		if op == "-" {
			res = lf - rf
		}
		res = math.Round(res*1e12) / 1e12
		return []any{fhirTypedValue{val: res, fhirType: "System.Decimal"}}
	}
	return nil
}

func isTemporalVal(v any) bool {
	if tv, ok := v.(fhirTypedValue); ok {
		return isTemporalFHIRType(tv.fhirType)
	}
	return false
}

func evalFHIRPathMultiplicative(lVals []any, op string, rVals []any) []any {
	if len(lVals) != 1 || len(rVals) != 1 {
		return nil
	}
	qa, okQA := extractQuantityInfo(lVals[0])
	qb, okQB := extractQuantityInfo(rVals[0])
	if okQA && okQB {
		switch op {
		case "*":
			if qv, ok := multiplyQuantities(qa, qb); ok {
				return []any{qv}
			}
		case "/":
			if qv, ok := divideQuantities(qa, qb); ok {
				return []any{qv}
			}
		}
		return nil
	}

	li, lokInt := toIntStrict(lVals[0])
	ri, rokInt := toIntStrict(rVals[0])
	lf, lok := toFloat(lVals[0])
	rf, rok := toFloat(rVals[0])
	if !lok || !rok {
		return nil
	}
	switch op {
	case "*":
		if lokInt && rokInt {
			return []any{li * ri}
		}
		res := math.Round((lf*rf)*1e12) / 1e12
		return []any{fhirTypedValue{val: res, fhirType: "System.Decimal"}}
	case "/":
		if rf == 0 {
			return nil
		}
		return []any{fhirTypedValue{val: lf / rf, fhirType: "System.Decimal"}}
	case "div":
		if rf == 0 {
			return nil
		}
		return []any{int(math.Trunc(lf / rf))}
	case "mod":
		if rf == 0 {
			return nil
		}
		if lokInt && rokInt {
			return []any{li % ri}
		}
		rem := math.Mod(lf, rf)
		rem = math.Round(rem*1e12) / 1e12
		return []any{fhirTypedValue{val: rem, fhirType: "System.Decimal"}}
	}
	return nil
}

func fhirPathDistinct(items []any) []any {
	var out []any
	for _, it := range items {
		seen := false
		for _, ex := range out {
			if fhirPathEqual(ex, it) {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, it)
		}
	}
	return out
}
