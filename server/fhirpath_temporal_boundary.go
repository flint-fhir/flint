package server

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

func evalPrecision(v any) (int, bool) {
	if tp, okT := extractTemporalParts(v); okT {
		raw := tp.rawText
		if !tp.isTime {
			if strings.HasSuffix(raw, "Z") {
				raw = raw[:len(raw)-1]
			} else if len(raw) >= 6 && (raw[len(raw)-6] == '+' || raw[len(raw)-6] == '-') && raw[len(raw)-3] == ':' {
				raw = raw[:len(raw)-6]
			}
		}
		digits := 0
		for i := 0; i < len(raw); i++ {
			if raw[i] >= '0' && raw[i] <= '9' {
				digits++
			}
		}
		return digits, true
	}
	if tv, isTV := v.(fhirTypedValue); isTV && (tv.fhirType == "System.Decimal" || tv.fhirType == "decimal") {
		if tv.decText != "" {
			return fracDigitsCount(tv.decText), true
		}
	}
	if _, okF := toFloat(v); okF {
		if _, okI := toIntStrict(v); okI {
			return 0, true
		}
		s := fmt.Sprintf("%v", unwrapFHIRTyped(v))
		return fracDigitsCount(s), true
	}
	return 0, false
}

func evalBoundary(v any, isLow bool, hasPrec bool, prec int) (any, bool) {
	if q, okQ := extractQuantityInfo(v); okQ {
		dt := q.decText
		if dt == "" {
			dt = strconv.FormatFloat(q.val, 'f', -1, 64)
		}
		outStr, outFloat, okB := computeNumericBoundary(dt, isLow, hasPrec, prec)
		if !okB {
			return nil, false
		}
		tvOrig, _ := v.(fhirTypedValue)
		origMap, _ := unwrapFHIRTyped(v).(map[string]any)
		cloned := make(map[string]any, len(origMap)+2)
		for k, mv := range origMap {
			cloned[k] = mv
		}
		cloned["value"] = outFloat
		cloned["_decText"] = outStr
		ft := tvOrig.fhirType
		if ft == "" {
			ft = "Quantity"
		}
		resTV := fhirTypedValue{val: cloned, fhirType: ft}
		if qStr, okS := formatQuantityString(resTV); okS {
			resTV.decText = qStr
		}
		return resTV, true
	}

	if tp, okT := extractTemporalParts(v); okT {
		tvOrig, _ := v.(fhirTypedValue)
		return computeTemporalBoundary(tp, tvOrig, isLow, hasPrec, prec)
	}

	var numStr string
	if tv, isTV := v.(fhirTypedValue); isTV {
		if tv.decText != "" {
			numStr = tv.decText
		} else if fv, ok := toFloat(tv.val); ok {
			numStr = strconv.FormatFloat(fv, 'f', -1, 64)
		} else {
			return nil, false
		}
	} else if iv, okI := toIntStrict(v); okI {
		numStr = strconv.Itoa(iv)
	} else if fv, okF := v.(float64); okF {
		numStr = strconv.FormatFloat(fv, 'f', -1, 64)
	} else {
		return nil, false
	}

	outStr, outFloat, okB := computeNumericBoundary(numStr, isLow, hasPrec, prec)
	if !okB {
		return nil, false
	}
	if hasPrec && prec == 0 && !strings.Contains(outStr, ".") {
		if iv, err := strconv.Atoi(outStr); err == nil {
			return fhirTypedValue{val: float64(iv), fhirType: "System.Decimal", decText: outStr}, true
		}
	}
	return fhirTypedValue{val: outFloat, fhirType: "System.Decimal", decText: outStr}, true
}

func computeNumericBoundary(raw string, isLow bool, hasPrec bool, prec int) (string, float64, bool) {
	if !hasPrec {
		prec = 8
	}
	if prec < 0 || prec > 31 {
		return "", 0, false
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, false
	}
	isNeg := false
	switch s[0] {
	case '-':
		isNeg = true
		s = s[1:]
	case '+':
		s = s[1:]
	}

	exp := 0
	if eIdx := strings.IndexAny(s, "eE"); eIdx != -1 {
		eVal, err := strconv.Atoi(s[eIdx+1:])
		if err != nil || eVal > 1000 || eVal < -1000 {
			return "", 0, false
		}
		exp = eVal
		s = s[:eIdx]
	}

	fracDigits := 0
	digitsOnly := s
	if dot := strings.IndexByte(s, '.'); dot != -1 {
		fracDigits = len(s) - dot - 1
		digitsOnly = s[:dot] + s[dot+1:]
	}
	// effectiveScale S: value = digitsInt * 10^(-S), halfULP = 5 * 10^(-(S+1))
	S := fracDigits - exp
	digitsInt, ok := new(big.Int).SetString(digitsOnly, 10)
	if !ok {
		return "", 0, false
	}
	ten := big.NewInt(10)

	// Express |x| at scale (S + 1): magScaled = digitsInt * 10
	magScaled := new(big.Int).Mul(digitsInt, ten)
	five := big.NewInt(5)

	// Determine whether boundary moves magnitude UP (+5, round half-up) or DOWN (-5, truncate)
	// lowBoundary: if x >= 0 -> mag - 5 (truncate); if x < 0 -> mag + 5 (round half-up)
	// highBoundary: if x >= 0 -> mag + 5 (round half-up); if x < 0 -> mag - 5 (truncate)
	moveMagUp := (isLow && isNeg) || (!isLow && !isNeg)
	var exactScaled *big.Int // represents magnitude * 10^(S+1)
	if moveMagUp {
		exactScaled = new(big.Int).Add(magScaled, five)
	} else {
		exactScaled = new(big.Int).Sub(magScaled, five)
		if exactScaled.Sign() < 0 {
			// Crossed zero (e.g. 0.0 - 0.05 = -0.05)
			exactScaled.Neg(exactScaled)
			isNeg = !isNeg
			moveMagUp = true
		}
	}

	exactScale := S + 1 // exact value = exactScaled * 10^(-exactScale)
	var targetScaled *big.Int
	if prec >= exactScale {
		shift := prec - exactScale
		pow := new(big.Int).Exp(ten, big.NewInt(int64(shift)), nil)
		targetScaled = new(big.Int).Mul(exactScaled, pow)
	} else {
		drop := exactScale - prec
		div := new(big.Int).Exp(ten, big.NewInt(int64(drop)), nil)
		q, r := new(big.Int).QuoRem(exactScaled, div, new(big.Int))
		if moveMagUp {
			halfDiv := new(big.Int).Quo(div, big.NewInt(2))
			if r.Cmp(halfDiv) >= 0 {
				q.Add(q, big.NewInt(1))
			}
		}
		targetScaled = q
	}

	strMag := formatBigIntWithScale(targetScaled, prec)
	outStr := strMag
	if isNeg && (targetScaled.Sign() > 0 || isLow) {
		outStr = "-" + strMag
	}
	fv, _ := strconv.ParseFloat(outStr, 64)
	return outStr, fv, true
}

func formatBigIntWithScale(v *big.Int, scale int) string {
	s := v.Text(10)
	if scale <= 0 {
		return s
	}
	if len(s) <= scale {
		s = strings.Repeat("0", scale-len(s)+1) + s
	}
	cut := len(s) - scale
	return s[:cut] + "." + s[cut:]
}

func computeTemporalBoundary(tp temporalParts, orig fhirTypedValue, isLow bool, hasPrec bool, prec int) (any, bool) {
	if tp.isTime {
		if !hasPrec {
			prec = 9
		}
		if prec != 2 && prec != 4 && prec != 6 && prec != 9 {
			if prec < 2 || prec > 9 {
				return nil, false
			}
		}
		h, m, s, ms := tp.hour, tp.minute, tp.second, tp.nanos/1_000_000
		if tp.prec < 5 {
			if isLow {
				m = 0
			} else {
				m = 59
			}
		}
		if tp.prec < 6 {
			if isLow {
				s = 0
			} else {
				s = 59
			}
		}
		if !strings.Contains(tp.rawText, ".") {
			if isLow {
				ms = 0
			} else {
				ms = 999
			}
		}
		var out string
		switch {
		case prec <= 2:
			out = fmt.Sprintf("%02d", h)
		case prec <= 4:
			out = fmt.Sprintf("%02d:%02d", h, m)
		case prec <= 6:
			out = fmt.Sprintf("%02d:%02d:%02d", h, m, s)
		default:
			out = fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
		}
		return fhirTypedValue{val: out, fhirType: orig.fhirType, decText: "T" + out}, true
	}

	isDateOnly := orig.fhirType == "System.Date" || orig.fhirType == "date"
	if !hasPrec {
		if isDateOnly {
			prec = 8
		} else {
			prec = 17
		}
	}
	if prec < 4 || prec > 17 {
		return nil, false
	}

	y, mo, d, h, mi, s, ms := tp.year, tp.month, tp.day, tp.hour, tp.minute, tp.second, tp.nanos/1_000_000
	if tp.prec < 2 {
		if isLow {
			mo = 1
		} else {
			mo = 12
		}
	}
	if tp.prec < 3 {
		if isLow {
			d = 1
		} else {
			d = daysInMonth(y, mo)
		}
	}
	if tp.prec < 4 {
		if isLow {
			h = 0
		} else {
			h = 23
		}
	}
	// Note HL7 test suite rule (HighBoundaryDateTimeMillisecond1): T08 is normalized to T08:00 internally first!
	if tp.prec == 4 {
		mi = 0
	} else if tp.prec < 5 {
		if isLow {
			mi = 0
		} else {
			mi = 59
		}
	}
	if tp.prec < 6 {
		if isLow {
			s = 0
		} else {
			s = 59
		}
	}
	if !strings.Contains(tp.rawText, ".") {
		if isLow {
			ms = 0
		} else {
			ms = 999
		}
	}

	tzStr := ""
	if tp.hasTZ {
		raw := tp.rawText
		if strings.HasSuffix(raw, "Z") {
			tzStr = "Z"
		} else if len(raw) >= 6 {
			tzStr = raw[len(raw)-6:]
		}
	} else if prec >= 10 {
		if isLow {
			tzStr = "+14:00"
		} else {
			tzStr = "-12:00"
		}
	}

	var out string
	outType := orig.fhirType
	switch {
	case prec <= 4:
		out = fmt.Sprintf("%04d", y)
	case prec <= 6:
		out = fmt.Sprintf("%04d-%02d", y, mo)
	case prec <= 8:
		out = fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
	case prec <= 10:
		out = fmt.Sprintf("%04d-%02d-%02dT%02d%s", y, mo, d, h, tzStr)
		if isDateOnly {
			outType = "System.DateTime"
		}
	case prec <= 12:
		out = fmt.Sprintf("%04d-%02d-%02dT%02d:%02d%s", y, mo, d, h, mi, tzStr)
		if isDateOnly {
			outType = "System.DateTime"
		}
	case prec <= 14:
		out = fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d%s", y, mo, d, h, mi, s, tzStr)
		if isDateOnly {
			outType = "System.DateTime"
		}
	default:
		out = fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d.%03d%s", y, mo, d, h, mi, s, ms, tzStr)
		if isDateOnly {
			outType = "System.DateTime"
		}
	}
	return fhirTypedValue{val: out, fhirType: outType, decText: out}, true
}
