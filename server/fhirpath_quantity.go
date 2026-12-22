package server

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type quantityInfo struct {
	val     float64
	decText string
	unit    string
	code    string
	isCal   bool
	hasUnit bool
}

var calendarUnitToUCUM = map[string]string{
	"year":         "a",
	"years":        "a",
	"month":        "mo",
	"months":       "mo",
	"week":         "wk",
	"weeks":        "wk",
	"day":          "d",
	"days":         "d",
	"hour":         "h",
	"hours":        "h",
	"minute":       "min",
	"minutes":      "min",
	"second":       "s",
	"seconds":      "s",
	"millisecond":  "ms",
	"milliseconds": "ms",
}

type ucumUnitDef struct {
	dim    string
	factor float64
}

var ucumCanonicalTable = map[string]ucumUnitDef{
	"1":       {dim: "dimless", factor: 1},
	"g":       {dim: "mass", factor: 1},
	"kg":      {dim: "mass", factor: 1000},
	"mg":      {dim: "mass", factor: 0.001},
	"ug":      {dim: "mass", factor: 1e-6},
	"[lb_av]": {dim: "mass", factor: 453.59237},
	"lbs":     {dim: "mass", factor: 453.59237},
	"[oz_av]": {dim: "mass", factor: 28.349523125},
	"m":       {dim: "length", factor: 1},
	"cm":      {dim: "length", factor: 0.01},
	"mm":      {dim: "length", factor: 0.001},
	"km":      {dim: "length", factor: 1000},
	"[in_i]":  {dim: "length", factor: 0.0254},
	"[ft_i]":  {dim: "length", factor: 0.3048},
	"m2":      {dim: "area", factor: 1},
	"cm2":     {dim: "area", factor: 0.0001},
	"L":       {dim: "volume", factor: 1},
	"l":       {dim: "volume", factor: 1},
	"mL":      {dim: "volume", factor: 0.001},
	"ml":      {dim: "volume", factor: 0.001},
	"s":       {dim: "time", factor: 1},
	"[s]":     {dim: "time", factor: 1},
	"ms":      {dim: "time", factor: 0.001},
	"min":     {dim: "time", factor: 60},
	"h":       {dim: "time", factor: 3600},
	"d":       {dim: "time", factor: 86400},
	"wk":      {dim: "time", factor: 604800},
	"mo":      {dim: "time", factor: 2629800},
	"a":       {dim: "time", factor: 31557600},
	"g/m":     {dim: "g/m", factor: 1},
}

var reQuantityUCUM = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?)\s+'([^']+)'$`)
var reQuantityCal = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?)\s+([a-zA-Z]+)$`)

func parseQuantityLiteral(seg string) (fhirTypedValue, bool) {
	seg = strings.TrimSpace(seg)
	if m := reQuantityUCUM.FindStringSubmatch(seg); m != nil {
		fv, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return fhirTypedValue{}, false
		}
		u := m[2]
		return fhirTypedValue{
			val: map[string]any{
				"value":    fv,
				"unit":     u,
				"code":     u,
				"system":   "http://unitsofmeasure.org",
				"_calUnit": false,
				"_decText": m[1],
			},
			fhirType: "System.Quantity",
			decText:  m[1] + " '" + u + "'",
		}, true
	}
	if m := reQuantityCal.FindStringSubmatch(seg); m != nil {
		calWord := strings.ToLower(m[2])
		ucum, ok := calendarUnitToUCUM[calWord]
		if !ok {
			return fhirTypedValue{}, false
		}
		fv, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return fhirTypedValue{}, false
		}
		return fhirTypedValue{
			val: map[string]any{
				"value":    fv,
				"unit":     m[2],
				"code":     ucum,
				"system":   "http://unitsofmeasure.org",
				"_calUnit": true,
				"_decText": m[1],
			},
			fhirType: "System.Quantity",
			decText:  m[1] + " " + m[2],
		}, true
	}
	return fhirTypedValue{}, false
}

func extractQuantityInfo(v any) (quantityInfo, bool) {
	u := unwrapFHIRTyped(v)
	m, ok := u.(map[string]any)
	if !ok {
		return quantityInfo{}, false
	}
	rawVal, hasVal := m["value"]
	if !hasVal {
		return quantityInfo{}, false
	}
	if tv, isTV := v.(fhirTypedValue); isTV {
		tName := strings.TrimPrefix(tv.fhirType, "System.")
		if tName != "" && !isFHIRSubtypeOf(tName, "Quantity") {
			return quantityInfo{}, false
		}
	}
	fv, okF := toFloat(rawVal)
	if !okF {
		if s, okS := rawVal.(string); okS {
			parsed, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return quantityInfo{}, false
			}
			fv = parsed
		} else {
			return quantityInfo{}, false
		}
	}
	unit, _ := m["unit"].(string)
	code, _ := m["code"].(string)
	isCal, _ := m["_calUnit"].(bool)
	dt, _ := m["_decText"].(string)
	if dt == "" {
		if pm, okPM := m["_value"].(map[string]any); okPM {
			dt, _ = pm["_decimalText"].(string)
		}
	}
	hasUnit := unit != "" || code != ""
	return quantityInfo{
		val:     fv,
		decText: dt,
		unit:    unit,
		code:    code,
		isCal:   isCal,
		hasUnit: hasUnit,
	}, true
}

func formatQuantityString(v any) (string, bool) {
	q, ok := extractQuantityInfo(v)
	if !ok {
		return "", false
	}
	numStr := q.decText
	if numStr == "" {
		numStr = strconv.FormatFloat(q.val, 'f', -1, 64)
	}
	if q.isCal {
		return numStr + " " + q.unit, true
	}
	u := q.code
	if u == "" {
		u = q.unit
	}
	if u == "" {
		return numStr, true
	}
	return numStr + " '" + u + "'", true
}

func toQuantityConv(v any, targetUnit string) (fhirTypedValue, bool) {
	if q, ok := extractQuantityInfo(v); ok {
		if targetUnit == "" || q.code == targetUnit || q.unit == targetUnit {
			if tv, isTV := v.(fhirTypedValue); isTV {
				return tv, true
			}
			return fhirTypedValue{val: unwrapFHIRTyped(v), fhirType: "Quantity"}, true
		}
		return fhirTypedValue{}, false
	}
	if tv, isTV := v.(fhirTypedValue); isTV && isTemporalFHIRType(tv.fhirType) {
		return fhirTypedValue{}, false
	}
	u := unwrapFHIRTyped(v)
	switch val := u.(type) {
	case int:
		s := strconv.Itoa(val)
		return parseQuantityLiteral(s + " '1'")
	case int64:
		s := strconv.FormatInt(val, 10)
		return parseQuantityLiteral(s + " '1'")
	case float64:
		dt := strconv.FormatFloat(val, 'f', -1, 64)
		if tv, isTV := v.(fhirTypedValue); isTV && tv.decText != "" {
			dt = tv.decText
		}
		return parseQuantityLiteral(dt + " '1'")
	case bool:
		if val {
			return parseQuantityLiteral("1.0 '1'")
		}
		return parseQuantityLiteral("0.0 '1'")
	case string:
		s := strings.TrimSpace(val)
		if qv, okQ := parseQuantityLiteral(s); okQ {
			return qv, true
		}
		if dtv, okD := toDecimalTypedConv(s); okD {
			return parseQuantityLiteral(dtv.decText + " '1'")
		}
	}
	return fhirTypedValue{}, false
}

func effectiveQuantityCode(q quantityInfo) string {
	if q.code != "" {
		return q.code
	}
	return q.unit
}

func isAboveDayCalendarQuantity(q quantityInfo) bool {
	return q.isCal && (q.code == "a" || q.code == "mo")
}

func quantitiesComparable(a, b any) (bool, bool) {
	qa, okA := extractQuantityInfo(a)
	qb, okB := extractQuantityInfo(b)
	if !okA || !okB {
		return false, false
	}
	ca := effectiveQuantityCode(qa)
	cb := effectiveQuantityCode(qb)
	if ca == cb {
		return true, true
	}
	da, okDA := ucumCanonicalTable[ca]
	db, okDB := ucumCanonicalTable[cb]
	if okDA && okDB {
		return da.dim == db.dim, true
	}
	return false, true
}

func compareQuantitiesTri(qa, qb quantityInfo, forEquivalence bool) (int, bool) {
	if !qa.hasUnit && !qb.hasUnit {
		return compareFloatWithScale(qa.val, qa.decText, qb.val, qb.decText, forEquivalence), true
	}
	if qa.hasUnit != qb.hasUnit {
		return 0, false
	}
	ca := effectiveQuantityCode(qa)
	cb := effectiveQuantityCode(qb)

	if !forEquivalence && (isAboveDayCalendarQuantity(qa) || isAboveDayCalendarQuantity(qb)) {
		if qa.isCal && qb.isCal && ca == cb {
			return compareFloatWithScale(qa.val, qa.decText, qb.val, qb.decText, false), true
		}
		return 0, false
	}

	if ca == cb {
		return compareFloatWithScale(qa.val, qa.decText, qb.val, qb.decText, forEquivalence), true
	}

	da, okDA := ucumCanonicalTable[ca]
	db, okDB := ucumCanonicalTable[cb]
	if !okDA || !okDB || da.dim != db.dim {
		return 0, false
	}
	va := qa.val * da.factor
	vb := qb.val * db.factor
	if forEquivalence {
		minMag := math.Min(da.factor, db.factor)
		tol := 0.5 * math.Max(da.factor, db.factor)
		if qa.decText != "" && strings.Contains(qa.decText, ".") {
			tol = math.Min(tol, 0.5*math.Pow(10, -float64(fracDigitsCount(qa.decText)))*da.factor)
		}
		if minMag > 0 && math.Abs(va-vb) <= tol+1e-9 {
			return 0, true
		}
	}
	if math.Abs(va-vb) <= 1e-9 {
		return 0, true
	}
	if va < vb {
		return -1, true
	}
	return 1, true
}

func multiplyQuantities(qa, qb quantityInfo) (fhirTypedValue, bool) {
	ca := effectiveQuantityCode(qa)
	cb := effectiveQuantityCode(qb)
	da, okDA := ucumCanonicalTable[ca]
	db, okDB := ucumCanonicalTable[cb]
	if okDA && okDB && da.dim == "length" && db.dim == "length" {
		m2Val := (qa.val * da.factor) * (qb.val * db.factor)
		dt := strconv.FormatFloat(m2Val, 'f', -1, 64)
		return parseQuantityLiteral(dt + " 'm2'")
	}
	u := ca + "." + cb
	if ca == "1" {
		u = cb
	} else if cb == "1" {
		u = ca
	}
	prod := qa.val * qb.val
	return parseQuantityLiteral(strconv.FormatFloat(prod, 'f', -1, 64) + " '" + u + "'")
}

func divideQuantities(qa, qb quantityInfo) (fhirTypedValue, bool) {
	if qb.val == 0 {
		return fhirTypedValue{}, false
	}
	ca := effectiveQuantityCode(qa)
	cb := effectiveQuantityCode(qb)
	if ca == cb {
		quot := qa.val / qb.val
		return parseQuantityLiteral(strconv.FormatFloat(quot, 'f', -1, 64) + " '1'")
	}
	da, okDA := ucumCanonicalTable[ca]
	db, okDB := ucumCanonicalTable[cb]
	if okDA && okDB && da.dim == db.dim {
		quot := (qa.val * da.factor) / (qb.val * db.factor)
		return parseQuantityLiteral(strconv.FormatFloat(quot, 'f', -1, 64) + " '1'")
	}
	quot := qa.val / qb.val
	u := ca + "/" + cb
	return parseQuantityLiteral(strconv.FormatFloat(quot, 'f', -1, 64) + " '" + u + "'")
}
