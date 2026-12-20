package postgres

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func buildTimestampColumnCondition(colExpr string, op DateOp, startIdx int) (string, []any) {
	low := op.Value
	high := op.High
	if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
		high = low.Add(24 * time.Hour)
	}
	switch op.Prefix {
	case "lt", "eb":
		return fmt.Sprintf("%s < $%d", colExpr, startIdx+1), []any{low}
	case "le":
		if high.After(low) {
			return fmt.Sprintf("%s < $%d", colExpr, startIdx+1), []any{high}
		}
		return fmt.Sprintf("%s <= $%d", colExpr, startIdx+1), []any{low}
	case "gt", "sa":
		if high.After(low) {
			return fmt.Sprintf("%s >= $%d", colExpr, startIdx+1), []any{high}
		}
		return fmt.Sprintf("%s > $%d", colExpr, startIdx+1), []any{low}
	case "ge":
		return fmt.Sprintf("%s >= $%d", colExpr, startIdx+1), []any{low}
	case "ne":
		if high.After(low) {
			return fmt.Sprintf("(%s < $%d OR %s >= $%d)", colExpr, startIdx+1, colExpr, startIdx+2), []any{low, high}
		}
		return fmt.Sprintf("%s != $%d", colExpr, startIdx+1), []any{low}
	case "ap":
		apLow, apHigh := approximateDateBounds(low, high)
		return fmt.Sprintf("(%s >= $%d AND %s <= $%d)", colExpr, startIdx+1, colExpr, startIdx+2), []any{apLow, apHigh}
	default: // "eq"
		if high.After(low) {
			return fmt.Sprintf("(%s >= $%d AND %s < $%d)", colExpr, startIdx+1, colExpr, startIdx+2), []any{low, high}
		}
		return fmt.Sprintf("%s = $%d", colExpr, startIdx+1), []any{low}
	}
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

func buildDateCondition(alias string, op DateOp, startIdx int) (string, []any) {
	// spidx_date has columns: sp_low, sp_high (TIMESTAMPTZ)
	low := op.Value
	high := op.High
	switch op.Prefix {
	case "lt", "eb": // less than / ends before
		return fmt.Sprintf("%s.sp_high < $%d", alias, startIdx+1), []any{low}
	case "le": // less or equal
		if high.After(low) {
			return fmt.Sprintf("%s.sp_low < $%d", alias, startIdx+1), []any{high}
		}
		return fmt.Sprintf("%s.sp_low <= $%d", alias, startIdx+1), []any{low}
	case "gt": // greater than
		if high.After(low) {
			return fmt.Sprintf("%s.sp_high >= $%d", alias, startIdx+1), []any{high}
		}
		return fmt.Sprintf("%s.sp_high > $%d", alias, startIdx+1), []any{low}
	case "sa": // starts after
		if high.After(low) {
			return fmt.Sprintf("%s.sp_low >= $%d", alias, startIdx+1), []any{high}
		}
		return fmt.Sprintf("%s.sp_low > $%d", alias, startIdx+1), []any{low}
	case "ge": // greater or equal
		return fmt.Sprintf("%s.sp_high >= $%d", alias, startIdx+1), []any{low}
	case "ne": // not equal (negation of eq containment)
		if high.After(low) {
			return fmt.Sprintf("(%s.sp_low < $%d OR %s.sp_low >= $%d OR %s.sp_high > $%d)", alias, startIdx+1, alias, startIdx+2, alias, startIdx+2), []any{low, high}
		}
		return fmt.Sprintf("(%s.sp_low < $%d OR %s.sp_high > $%d)", alias, startIdx+1, alias, startIdx+1), []any{low}
	case "ap": // approximately
		apLow, apHigh := approximateDateBounds(low, high)
		return fmt.Sprintf("%s.sp_low <= $%d AND %s.sp_high >= $%d", alias, startIdx+1, alias, startIdx+2), []any{apHigh, apLow}
	default: // "eq" (or unspecified) — search interval fully contains target interval [sp_low, sp_high]
		if high.After(low) {
			return fmt.Sprintf("%s.sp_low >= $%d AND %s.sp_low < $%d AND %s.sp_high <= $%d", alias, startIdx+1, alias, startIdx+2, alias, startIdx+2), []any{low, high}
		}
		return fmt.Sprintf("%s.sp_low >= $%d AND %s.sp_high <= $%d", alias, startIdx+1, alias, startIdx+1), []any{low}
	}
}

type ucumUnitConversion struct {
	code  string
	scale float64
}

var ucumLinearDimensions = [][]ucumUnitConversion{
	// Mass (canonical base: g)
	{
		{code: "kg", scale: 1000.0},
		{code: "g", scale: 1.0},
		{code: "mg", scale: 1e-3},
		{code: "ug", scale: 1e-6},
		{code: "mcg", scale: 1e-6},
		{code: "ng", scale: 1e-9},
		{code: "pg", scale: 1e-12},
		{code: "[lb_av]", scale: 453.59237},
		{code: "lb", scale: 453.59237},
		{code: "lbs", scale: 453.59237},
		{code: "[oz_av]", scale: 28.349523125},
		{code: "oz", scale: 28.349523125},
	},
	// Length / Height (canonical base: m)
	{
		{code: "km", scale: 1000.0},
		{code: "m", scale: 1.0},
		{code: "cm", scale: 0.01},
		{code: "mm", scale: 1e-3},
		{code: "um", scale: 1e-6},
		{code: "nm", scale: 1e-9},
		{code: "[in_i]", scale: 0.0254},
		{code: "in", scale: 0.0254},
		{code: "[ft_i]", scale: 0.3048},
		{code: "ft", scale: 0.3048},
		{code: "[yd_i]", scale: 0.9144},
		{code: "[mi_i]", scale: 1609.344},
	},
	// Volume (canonical base: L)
	{
		{code: "L", scale: 1.0},
		{code: "l", scale: 1.0},
		{code: "dL", scale: 0.1},
		{code: "dl", scale: 0.1},
		{code: "cL", scale: 0.01},
		{code: "cl", scale: 0.01},
		{code: "mL", scale: 1e-3},
		{code: "ml", scale: 1e-3},
		{code: "cm3", scale: 1e-3},
		{code: "uL", scale: 1e-6},
		{code: "ul", scale: 1e-6},
		{code: "[foz_us]", scale: 0.0295735295625},
		{code: "[gal_us]", scale: 3.785411784},
	},
	// Time / Duration (canonical base: s)
	{
		{code: "s", scale: 1.0},
		{code: "ms", scale: 1e-3},
		{code: "min", scale: 60.0},
		{code: "h", scale: 3600.0},
		{code: "hr", scale: 3600.0},
		{code: "d", scale: 86400.0},
		{code: "wk", scale: 604800.0},
		{code: "mo", scale: 2629800.0},
		{code: "a", scale: 31557600.0},
		{code: "yr", scale: 31557600.0},
	},
	// Pressure (canonical base: Pa)
	{
		{code: "Pa", scale: 1.0},
		{code: "kPa", scale: 1000.0},
		{code: "mm[Hg]", scale: 133.322387415},
		{code: "mmHg", scale: 133.322387415},
	},
	// Mass concentration (canonical base: g/L)
	{
		{code: "g/L", scale: 1.0},
		{code: "g/l", scale: 1.0},
		{code: "mg/mL", scale: 1.0},
		{code: "g/dL", scale: 10.0},
		{code: "g/dl", scale: 10.0},
		{code: "mg/dL", scale: 0.01},
		{code: "mg/dl", scale: 0.01},
		{code: "mg/L", scale: 1e-3},
		{code: "mg/l", scale: 1e-3},
		{code: "ug/mL", scale: 1e-3},
		{code: "ug/dL", scale: 1e-5},
		{code: "ug/L", scale: 1e-6},
		{code: "ng/mL", scale: 1e-6},
	},
	// Substance amount (canonical base: mol)
	{
		{code: "mol", scale: 1.0},
		{code: "mmol", scale: 1e-3},
		{code: "umol", scale: 1e-6},
		{code: "nmol", scale: 1e-9},
		{code: "pmol", scale: 1e-12},
	},
	// Substance concentration (canonical base: mol/L)
	{
		{code: "mol/L", scale: 1.0},
		{code: "mmol/L", scale: 1e-3},
		{code: "umol/L", scale: 1e-6},
		{code: "nmol/L", scale: 1e-9},
		{code: "pmol/L", scale: 1e-12},
	},
}

type ucumEquivVal struct {
	code string
	val  float64
}

func ucumEquivalentQuantities(system, code string, val float64) []ucumEquivVal {
	if code == "" {
		return nil
	}
	if system != "" && system != "http://unitsofmeasure.org" {
		return []ucumEquivVal{{code: code, val: val}}
	}

	// Temperature affine conversions (Cel <-> [degF] <-> K)
	switch code {
	case "Cel", "C", "°C", "[degF]", "F", "°F", "K":
		var kelvin float64
		switch code {
		case "Cel", "C", "°C":
			kelvin = val + 273.15
		case "[degF]", "F", "°F":
			kelvin = (val-32.0)*5.0/9.0 + 273.15
		default:
			kelvin = val
		}
		cel := kelvin - 273.15
		degF := (kelvin-273.15)*9.0/5.0 + 32.0
		candidates := []ucumEquivVal{
			{code: code, val: val},
			{code: "Cel", val: cel},
			{code: "C", val: cel},
			{code: "°C", val: cel},
			{code: "[degF]", val: degF},
			{code: "F", val: degF},
			{code: "°F", val: degF},
			{code: "K", val: kelvin},
		}
		seen := make(map[string]bool, len(candidates))
		out := make([]ucumEquivVal, 0, len(candidates))
		for _, c := range candidates {
			if !seen[c.code] {
				seen[c.code] = true
				out = append(out, c)
			}
		}
		return out
	}

	for _, dim := range ucumLinearDimensions {
		var srcScale float64
		found := false
		for _, u := range dim {
			if u.code == code {
				srcScale = u.scale
				found = true
				break
			}
		}
		if !found {
			continue
		}
		canonicalVal := val * srcScale
		out := make([]ucumEquivVal, 0, len(dim))
		out = append(out, ucumEquivVal{code: code, val: val})
		for _, u := range dim {
			if u.code == code {
				continue
			}
			out = append(out, ucumEquivVal{
				code: u.code,
				val:  canonicalVal / u.scale,
			})
		}
		return out
	}

	return []ucumEquivVal{{code: code, val: val}}
}

func buildSingleQuantityValueCond(alias, prefix string, val float64, isConverted bool, startIdx int) (string, []any) {
	switch prefix {
	case "lt", "eb":
		return fmt.Sprintf("%s.sp_value < $%d", alias, startIdx+1), []any{val}
	case "le":
		return fmt.Sprintf("%s.sp_value <= $%d", alias, startIdx+1), []any{val}
	case "gt", "sa":
		return fmt.Sprintf("%s.sp_value > $%d", alias, startIdx+1), []any{val}
	case "ge":
		return fmt.Sprintf("%s.sp_value >= $%d", alias, startIdx+1), []any{val}
	case "ap":
		margin := math.Abs(val) * 0.1
		if margin == 0 {
			margin = 0.1
		}
		return fmt.Sprintf("(%s.sp_value >= $%d AND %s.sp_value <= $%d)", alias, startIdx+1, alias, startIdx+2),
			[]any{val - margin, val + margin}
	case "ne":
		if isConverted {
			tol := math.Max(math.Abs(val)*1e-4, 1e-6)
			return fmt.Sprintf("(%s.sp_value < $%d OR %s.sp_value > $%d)", alias, startIdx+1, alias, startIdx+2),
				[]any{val - tol, val + tol}
		}
		return fmt.Sprintf("%s.sp_value != $%d", alias, startIdx+1), []any{val}
	default: // "eq"
		if isConverted {
			tol := math.Max(math.Abs(val)*1e-4, 1e-6)
			return fmt.Sprintf("(%s.sp_value >= $%d AND %s.sp_value <= $%d)", alias, startIdx+1, alias, startIdx+2),
				[]any{val - tol, val + tol}
		}
		return fmt.Sprintf("%s.sp_value = $%d", alias, startIdx+1), []any{val}
	}
}

func buildQuantityCondition(alias string, op QuantityOp, startIdx int) (string, []any) {
	var conds []string
	var args []any

	if op.Code == "" {
		vCond, vArgs := buildSingleQuantityValueCond(alias, op.Prefix, op.Value, false, startIdx+len(args))
		conds = append(conds, vCond)
		args = append(args, vArgs...)
		if op.System != "" {
			conds = append(conds, fmt.Sprintf("%s.sp_system = $%d", alias, startIdx+len(args)+1))
			args = append(args, op.System)
		}
		return strings.Join(conds, " AND "), args
	}

	equivs := ucumEquivalentQuantities(op.System, op.Code, op.Value)
	var unitBranches []string
	for _, eqv := range equivs {
		isConverted := eqv.code != op.Code
		vCond, vArgs := buildSingleQuantityValueCond(alias, op.Prefix, eqv.val, isConverted, startIdx+len(args))
		args = append(args, vArgs...)
		codeIdx := startIdx + len(args) + 1
		args = append(args, eqv.code)
		unitBranches = append(unitBranches, fmt.Sprintf("(%s AND %s.sp_code = $%d)", vCond, alias, codeIdx))
	}
	if len(unitBranches) == 1 {
		conds = append(conds, unitBranches[0])
	} else if len(unitBranches) > 1 {
		conds = append(conds, "("+strings.Join(unitBranches, " OR ")+")")
	}

	if op.System != "" {
		sysIdx := startIdx + len(args) + 1
		args = append(args, op.System)
		if op.System == "http://unitsofmeasure.org" && len(equivs) > 1 {
			conds = append(conds, fmt.Sprintf("(%s.sp_system = $%d OR %s.sp_system = '')", alias, sysIdx, alias))
		} else {
			conds = append(conds, fmt.Sprintf("%s.sp_system = $%d", alias, sysIdx))
		}
	}

	return strings.Join(conds, " AND "), args
}

func buildTextCondition(rawVal string, startIdx int) (string, []any) {
	var orParts []string
	var args []any
	for part := range strings.SplitSeq(rawVal, ",") {
		words := strings.Fields(strings.ToLower(strings.TrimSpace(part)))
		if len(words) == 0 {
			continue
		}
		var wordConds []string
		for _, w := range words {
			idx := startIdx + len(args) + 1
			args = append(args, "%"+escapeLikePattern(w)+"%")
			wordConds = append(wordConds, fmt.Sprintf(`stx.sp_value LIKE $%d ESCAPE '\'`, idx))
		}
		orParts = append(orParts, "("+strings.Join(wordConds, " AND ")+")")
	}
	if len(orParts) == 0 {
		return "", nil
	}
	return fmt.Sprintf(
		"EXISTS (SELECT 1 FROM spidx_string stx WHERE stx.tenant_id = r.tenant_id AND stx.res_type = r.res_type AND stx.res_id = r.res_id AND stx.sp_name = '_text' AND (%s))",
		strings.Join(orParts, " OR "),
	), args
}

func buildContentCondition(rawVal string, startIdx int) (string, []any) {
	var orParts []string
	var args []any
	for part := range strings.SplitSeq(rawVal, ",") {
		words := strings.Fields(strings.ToLower(strings.TrimSpace(part)))
		if len(words) == 0 {
			continue
		}
		var wordConds []string
		for _, w := range words {
			idx := startIdx + len(args) + 1
			args = append(args, "%"+escapeLikePattern(w)+"%")
			wordConds = append(wordConds, fmt.Sprintf(
				`(LOWER(r.res_id) LIKE $%[1]d ESCAPE '\' OR EXISTS (SELECT 1 FROM spidx_string scs WHERE scs.tenant_id = r.tenant_id AND scs.res_type = r.res_type AND scs.res_id = r.res_id AND scs.sp_value LIKE $%[1]d ESCAPE '\') OR EXISTS (SELECT 1 FROM spidx_token sct WHERE sct.tenant_id = r.tenant_id AND sct.res_type = r.res_type AND sct.res_id = r.res_id AND LOWER(sct.sp_value) LIKE $%[1]d ESCAPE '\'))`,
				idx,
			))
		}
		orParts = append(orParts, "("+strings.Join(wordConds, " AND ")+")")
	}
	if len(orParts) == 0 {
		return "", nil
	}
	return "(" + strings.Join(orParts, " OR ") + ")", args
}

// uriHierarchyAncestors computes all hierarchical ancestor URI strings for the FHIR :above modifier.
// For example, "http://example.org/fhir/ValueSet/vs-1" returns:
//   - "http://example.org/fhir/ValueSet/vs-1"
//   - "http://example.org/fhir/ValueSet/"
//   - "http://example.org/fhir/ValueSet"
//   - "http://example.org/fhir/"
//   - "http://example.org/fhir"
//   - "http://example.org/"
//   - "http://example.org"
func uriHierarchyAncestors(rawURI string) []string {
	u := strings.TrimSpace(rawURI)
	if u == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(u)
	add(strings.TrimSuffix(u, "/"))

	schemeEnd := 0
	if idx := strings.Index(u, "://"); idx != -1 {
		schemeEnd = idx + 3
	}
	curr := strings.TrimSuffix(u, "/")
	for {
		slashIdx := strings.LastIndexByte(curr, '/')
		if slashIdx == -1 || slashIdx < schemeEnd {
			break
		}
		prefix := curr[:slashIdx]
		add(prefix + "/")
		add(prefix)
		curr = prefix
	}
	return out
}

// missingTablesForParam returns the covering spidx_* table(s) where spName may be indexed.
// Choice-type [x] and multi-representation parameters check across all candidate tables so
// :missing=true only matches resources where the parameter is absent from every candidate index.
func missingTablesForParam(spName string) []string {
	switch spName {
	case "deceased", "onset", "abatement", "effective", "performed", "occurrence":
		return []string{"spidx_token", "spidx_date", "spidx_string", "spidx_quantity"}
	case "value":
		return []string{"spidx_quantity", "spidx_token", "spidx_string", "spidx_date"}
	case "medication", "code":
		return []string{"spidx_token", "spidx_reference"}
	case "questionnaire", "instantiates-canonical":
		return []string{"spidx_reference", "spidx_uri", "spidx_token"}
	}
	switch store.SearchParamCategory(spName) {
	case "uri":
		return []string{"spidx_uri", "spidx_token"}
	case "string":
		return []string{"spidx_string"}
	case "date":
		return []string{"spidx_date"}
	case "quantity":
		return []string{"spidx_quantity"}
	case "reference":
		return []string{"spidx_reference"}
	case "token":
		return []string{"spidx_token"}
	default:
		return []string{"spidx_token", "spidx_string", "spidx_date", "spidx_quantity", "spidx_reference", "spidx_uri"}
	}
}
