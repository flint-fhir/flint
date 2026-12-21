package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DateOp represents a parsed date search operation.
// Per FHIR R4 §3.1.1.4.5, a date parameter represents an implicit interval [Value, High)
// based on the precision of the input string (YYYY, YYYY-MM, YYYY-MM-DD, or timestamp).
type DateOp struct {
	Prefix string    // eq, ne, lt, le, gt, ge, sa, eb, ap
	Value  time.Time // Normalized UTC start timestamp (inclusive lower bound)
	High   time.Time // Normalized UTC end timestamp (exclusive upper bound for date/month/year precision, or equal to Value for timestamp precision)
}

// QuantityOp represents a parsed quantity search operation.
type QuantityOp struct {
	Prefix string  // eq, ne, lt, le, gt, ge
	Value  float64 // Numeric quantity value
	System string  // Coding system URI (optional)
	Code   string  // Unit code (optional)
}

// IncludeParam represents an _include or _revinclude parameter.
// Example: "Observation:patient" or "Observation:patient:Patient"
type IncludeParam struct {
	SourceType string // e.g. "Observation"
	ParamName  string // e.g. "patient"
	TargetType string // e.g. "Patient" (optional)
	Iterate    bool   // true when requested via _include:iterate or _revinclude:iterate
}

// ChainedHop represents a single reference traversal hop in a chained search parameter
// (e.g. "subject:Patient" or "organization").
type ChainedHop struct {
	RefParam   string // e.g. "patient", "subject", "organization"
	TargetType string // Inferred or explicit target type, e.g. "Patient", "Organization" (empty when polymorphic without :TargetType)
}

// ChainedParam represents a chained parameter like "patient.name=Smith",
// "subject:Patient.name:exact=Smith", or multi-hop "patient.organization.name=Acme".
type ChainedParam struct {
	RefParam       string       // First hop reference param (e.g. "patient" or "subject")
	TargetType     string       // Final hop inferred or explicit target type (empty when polymorphic without :TargetType)
	Hops           []ChainedHop // Ordered reference hops (len >= 1); Hops[len(Hops)-1] leads to TargetParam
	TargetParam    string       // Base target search parameter, e.g. "name", "family", "gender", "organization", "url"
	TargetModifier string       // Optional modifier on targetParam, e.g. "exact", "contains", "not", "below", "above"
	ParamType      string       // "id", "string", "token", "date", "quantity", "reference", "uri"
	Value          string       // Search value
}

// HasParam represents a FHIR R4 reverse-chaining parameter (_has:SourceType:refParam:searchParam=value).
// Example: _has:Observation:patient:code=8867-4 on a Patient search, or multi-hop
// _has:Encounter:patient:_has:Observation:encounter:code=8867-4.
type HasParam struct {
	SourceType  string    // e.g. "Observation"
	RefParam    string    // e.g. "patient" or "subject"
	SearchParam string    // e.g. "code", "date", "value-quantity", or nested "_has:..."
	ParamType   string    // "id", "string", "token", "date", "quantity", "reference", "uri", "has"
	Value       string    // Search value
	Child       *HasParam // Optional nested _has hop when SearchParam starts with "_has:"
}

// SortSpec represents a single sort directive parsed from _sort.
type SortSpec struct {
	Param string // e.g. "_lastUpdated", "_id", "date", "family"
	Desc  bool   // true when descending (-param or param:desc)
}

// CompositeTokenQuantityParam represents a FHIR R4 token$quantity composite search parameter
// (e.g., code-value-quantity=http://loinc.org|8867-4$gt70 or component-code-value-quantity=http://loinc.org|8480-6$lt140).
type CompositeTokenQuantityParam struct {
	ParamName   string     // "code-value-quantity", "component-code-value-quantity", or "combo-code-value-quantity"
	TokenSystem string     // Optional coding system before '|'
	TokenCode   string     // Coding code
	Quantity    QuantityOp // Parsed quantity operation after '$'
}

// CompositeTokenTokenParam represents a FHIR R4 token$token composite search parameter
// (e.g., code-value-concept=http://loinc.org|72166-2$http://snomed.info/sct|449868002).
type CompositeTokenTokenParam struct {
	ParamName   string // "code-value-concept", "component-code-value-concept", or "combo-code-value-concept"
	TokenSystem string // Optional coding system before '|' on the first token
	TokenCode   string // Coding code on the first token
	ValueSystem string // Optional coding system before '|' on the second token
	ValueCode   string // Coding code on the second token
}

// CompositeTokenDateParam represents a FHIR R4 token$date composite search parameter
// (e.g., code-value-date=http://loinc.org|11778-8$ge2026-01-01).
type CompositeTokenDateParam struct {
	ParamName   string // "code-value-date"
	TokenSystem string // Optional coding system before '|'
	TokenCode   string // Coding code
	Date        DateOp // Parsed date operation after '$'
}

// CompositeTokenStringParam represents a FHIR R4 token$string composite search parameter
// (e.g., code-value-string=http://loinc.org|95541-9$digital).
type CompositeTokenStringParam struct {
	ParamName   string // "code-value-string"
	TokenSystem string // Optional coding system before '|'
	TokenCode   string // Coding code
	Value       string // Normalized string prefix/value after '$'
}

var knownDatePrefixes = map[string]bool{
	"eq": true, "ne": true, "lt": true, "le": true,
	"gt": true, "ge": true, "sa": true, "eb": true, "ap": true,
}

var knownQuantityPrefixes = map[string]bool{
	"eq": true, "ne": true, "lt": true, "le": true,
	"gt": true, "ge": true, "sa": true, "eb": true, "ap": true,
}

// FilterExpr represents a node in a parsed FHIR R4 _filter boolean expression AST (§3.1.1.3.1).
type FilterExpr struct {
	Kind     string       // "and", "or", "not", "param"
	Children []FilterExpr // Child expressions for "and", "or", "not"
	Param    string       // Search parameter path for Kind == "param" (e.g. "code", "status", "patient.name")
	Op       string       // Comparison operator: eq, ne, co, sw, ew, gt, lt, ge, le, sa, eb, ap, pr, po, ss, sb, in, ni, re
	Value    string       // Comparison value (unquoted)
}

var knownFilterOps = map[string]bool{
	"eq": true, "ne": true, "co": true, "sw": true, "ew": true,
	"gt": true, "lt": true, "ge": true, "le": true,
	"sa": true, "eb": true, "ap": true, "pr": true, "po": true,
	"ss": true, "sb": true, "in": true, "ni": true, "re": true,
}

var dateLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02",
	"2006-01",
	"2006",
}

// ParseDateOp parses a FHIR date query parameter value into a DateOp.
// Format: [prefix][date] (e.g., "ge2023-01-01", "lt1990-05-12T00:00:00Z", "1980-01-01")
func ParseDateOp(raw string) (DateOp, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 {
		return DateOp{}, fmt.Errorf("empty date string")
	}

	prefix := "eq"
	datePart := raw

	if len(raw) > 2 {
		potentialPrefix := raw[:2]
		if knownDatePrefixes[potentialPrefix] {
			prefix = potentialPrefix
			datePart = raw[2:]
		}
	}

	var parsedTime time.Time
	var highTime time.Time
	var parseErr error

	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, datePart); err == nil {
			parsedTime = t.UTC()
			switch layout {
			case "2006":
				highTime = parsedTime.AddDate(1, 0, 0)
			case "2006-01":
				highTime = parsedTime.AddDate(0, 1, 0)
			case "2006-01-02":
				highTime = parsedTime.AddDate(0, 0, 1)
			default:
				highTime = parsedTime.Add(timestampPrecisionSpan(datePart))
			}
			parseErr = nil
			break
		} else {
			parseErr = err
		}
	}

	if parseErr != nil {
		return DateOp{}, fmt.Errorf("invalid date format %q: %w", datePart, parseErr)
	}

	return DateOp{
		Prefix: prefix,
		Value:  parsedTime,
		High:   highTime,
	}, nil
}

// timestampPrecisionSpan returns the implicit interval width [t, t+span) for a
// FHIR R4 dateTime/instant search parameter (§3.1.1.4.4) based on the number of
// fractional second digits present in datePart.
func timestampPrecisionSpan(datePart string) time.Duration {
	dotIdx := strings.IndexByte(datePart, '.')
	if dotIdx == -1 {
		return time.Second
	}
	digits := 0
	for i := dotIdx + 1; i < len(datePart); i++ {
		c := datePart[i]
		if c < '0' || c > '9' {
			break
		}
		digits++
	}
	switch digits {
	case 0:
		return time.Second
	case 1:
		return 100 * time.Millisecond
	case 2:
		return 10 * time.Millisecond
	case 3:
		return time.Millisecond
	case 4:
		return 100 * time.Microsecond
	case 5:
		return 10 * time.Microsecond
	case 6:
		return time.Microsecond
	default:
		return 0
	}
}

// SplitSearchORValues splits a FHIR R4 search parameter value into OR-clauses on
// unescaped commas (',' not preceded by an odd number of '\') per FHIR R4 §3.1.1.3.3.
func SplitSearchORValues(raw string) []string {
	if !strings.Contains(raw, `\`) {
		return strings.Split(raw, ",")
	}
	var out []string
	start := 0
	backslashes := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\\':
			backslashes++
		case ',':
			if backslashes%2 == 0 {
				out = append(out, raw[start:i])
				start = i + 1
			}
			backslashes = 0
		default:
			backslashes = 0
		}
	}
	out = append(out, raw[start:])
	return out
}

// UnescapeFHIRSearchString unescapes FHIR R4 §3.1.1.3.3 search parameter escape
// sequences (\, -> , | \$ -> $ | \| -> | | \\ -> \).
func UnescapeFHIRSearchString(raw string) string {
	if !strings.Contains(raw, `\`) {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			if next == ',' || next == '$' || next == '|' || next == '\\' {
				b.WriteByte(next)
				i++
				continue
			}
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

// ParseQuantityOp parses a FHIR quantity query parameter.
// Format: [prefix][number]|[system]|[code] (e.g., "gt120|http://unitsofmeasure.org|mm[Hg]", "5.4")
func ParseQuantityOp(raw string) (QuantityOp, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 {
		return QuantityOp{}, fmt.Errorf("empty quantity string")
	}

	prefix := "eq"
	remainder := raw

	if len(raw) > 2 {
		potentialPrefix := raw[:2]
		if knownQuantityPrefixes[potentialPrefix] {
			prefix = potentialPrefix
			remainder = raw[2:]
		}
	}

	parts := strings.Split(remainder, "|")
	numVal, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return QuantityOp{}, fmt.Errorf("invalid quantity number %q: %w", parts[0], err)
	}

	op := QuantityOp{
		Prefix: prefix,
		Value:  numVal,
	}

	if len(parts) > 1 {
		op.System = parts[1]
	}
	if len(parts) > 2 {
		op.Code = parts[2]
	}

	return op, nil
}

// ParseInclude parses an _include or _revinclude parameter.
// Format: "*", "Source:param", or "Source:param:Target" (where Source or param may be "*").
func ParseInclude(raw string) (IncludeParam, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "*" {
		return IncludeParam{
			SourceType: "*",
			ParamName:  "*",
		}, nil
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return IncludeParam{}, fmt.Errorf("invalid include format %q (expected Source:param or *)", raw)
	}

	param := IncludeParam{
		SourceType: strings.TrimSpace(parts[0]),
		ParamName:  strings.TrimSpace(parts[1]),
	}
	if len(parts) >= 3 {
		param.TargetType = strings.TrimSpace(parts[2])
	}

	return param, nil
}

// ParseChainedParam checks if a query parameter key represents a chained search.
// Supports single-hop ("refParam.targetParam", "refParam:TargetType.targetParam:modifier")
// and multi-hop ("patient.organization.name", "subject:Patient.general-practitioner:Practitioner.identifier") chains.
func ParseChainedParam(key, value string) (*ChainedParam, bool) {
	if !strings.Contains(key, ".") {
		return nil, false
	}

	segments := strings.Split(key, ".")
	if len(segments) < 2 {
		return nil, false
	}

	targetParamRaw := strings.TrimSpace(segments[len(segments)-1])
	if targetParamRaw == "" {
		return nil, false
	}
	targetParam, targetMod := SplitParamModifier(targetParamRaw)
	if strings.TrimSpace(targetParam) == "" {
		return nil, false
	}

	hops := make([]ChainedHop, 0, len(segments)-1)
	for _, seg := range segments[:len(segments)-1] {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return nil, false
		}
		refParam := seg
		targetType := ""
		if colonIdx := strings.IndexByte(seg, ':'); colonIdx != -1 {
			refParam = strings.TrimSpace(seg[:colonIdx])
			targetType = strings.TrimSpace(seg[colonIdx+1:])
		}
		if refParam == "" {
			return nil, false
		}
		if targetType == "" {
			targetType = inferChainedTargetType(refParam)
		}
		hops = append(hops, ChainedHop{
			RefParam:   refParam,
			TargetType: targetType,
		})
	}

	paramType := "token"
	switch {
	case targetParam == "_id":
		paramType = "id"
	case targetMod == "text" || knownStringSearchParams[targetParam]:
		paramType = "string"
	case knownDateSearchParams[targetParam]:
		paramType = "date"
	case knownQuantitySearchParams[targetParam]:
		paramType = "quantity"
	case knownRefSearchParams[targetParam]:
		paramType = "reference"
	case knownURISearchParams[targetParam] || ((targetMod == "below" || targetMod == "above") && !knownTokenSearchParams[targetParam] && !strings.Contains(value, "|")):
		paramType = "uri"
	}

	return &ChainedParam{
		RefParam:       hops[0].RefParam,
		TargetType:     hops[len(hops)-1].TargetType,
		Hops:           hops,
		TargetParam:    targetParam,
		TargetModifier: targetMod,
		ParamType:      paramType,
		Value:          value,
	}, true
}

func inferChainedTargetType(refParam string) string {
	switch refParam {
	case "patient", "subject", "beneficiary", "subscriber":
		return "Patient"
	case "encounter":
		return "Encounter"
	case "performer", "general-practitioner", "requester", "asserter", "recorder", "results-interpreter", "collector", "practitioner", "author", "agent", "individual", "participant":
		return "Practitioner"
	case "organization", "manufacturer", "intended-dispenser", "payor", "insurer", "custodian", "service-provider",
		"administered-by", "owned-by", "primary-organization", "participating-organization", "network":
		return "Organization"
	case "coverage":
		return "Coverage"
	case "location", "coverage-area", "facility":
		return "Location"
	case "endpoint":
		return "Endpoint"
	case "service", "healthcare-service":
		return "HealthcareService"
	case "formulary", "formulary-coverage":
		return "InsurancePlan"
	case "medication":
		return "Medication"
	case "device":
		return "Device"
	case "questionnaire":
		return "Questionnaire"
	default:
		return ""
	}
}

// ParseHasParam parses a FHIR R4 reverse-chaining parameter (_has:SourceType:refParam:searchParam=value),
// including multi-hop recursive chains (_has:Encounter:patient:_has:Observation:encounter:code=8867-4).
func ParseHasParam(key, value string) (*HasParam, bool, error) {
	if !strings.HasPrefix(key, "_has:") {
		return nil, false, nil
	}
	rest := strings.TrimSpace(key[len("_has:"):])
	parts := strings.SplitN(rest, ":", 3)
	if len(parts) != 3 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
		return nil, true, fmt.Errorf("invalid _has parameter %q: expected _has:{SourceType}:{refParam}:{searchParam}", key)
	}
	if strings.TrimSpace(value) == "" {
		return nil, true, fmt.Errorf("invalid _has parameter %q: empty value", key)
	}
	sourceType := strings.TrimSpace(parts[0])
	refParam := strings.TrimSpace(parts[1])
	searchParam := strings.TrimSpace(parts[2])

	if strings.HasPrefix(searchParam, "_has:") {
		child, ok, err := ParseHasParam(searchParam, value)
		if err != nil {
			return nil, true, err
		}
		if !ok || child == nil {
			return nil, true, fmt.Errorf("invalid nested _has parameter %q", key)
		}
		return &HasParam{
			SourceType:  sourceType,
			RefParam:    refParam,
			SearchParam: searchParam,
			ParamType:   "has",
			Value:       value,
			Child:       child,
		}, true, nil
	}

	searchBase, searchMod := SplitParamModifier(searchParam)
	if searchMod == "of-type" {
		for part := range strings.SplitSeq(value, ",") {
			if err := validateOfTypeValue(key, part); err != nil {
				return nil, true, err
			}
		}
	}

	paramType := "token"
	switch {
	case searchBase == "_id":
		paramType = "id"
	case searchMod == "text" || knownStringSearchParams[searchBase]:
		paramType = "string"
	case knownDateSearchParams[searchBase]:
		paramType = "date"
		if _, err := ParseDateOp(value); err != nil {
			return nil, true, fmt.Errorf("invalid _has date value %s=%q: %w", key, value, err)
		}
	case knownQuantitySearchParams[searchBase]:
		paramType = "quantity"
		if _, err := ParseQuantityOp(value); err != nil {
			return nil, true, fmt.Errorf("invalid _has quantity value %s=%q: %w", key, value, err)
		}
	case knownRefSearchParams[searchBase]:
		paramType = "reference"
	case knownURISearchParams[searchBase]:
		paramType = "uri"
	}

	return &HasParam{
		SourceType:  sourceType,
		RefParam:    refParam,
		SearchParam: searchParam,
		ParamType:   paramType,
		Value:       value,
	}, true, nil
}

func validateOfTypeValue(paramName, raw string) error {
	s := strings.TrimSpace(raw)
	parts := strings.SplitN(s, "|", 3)
	if len(parts) != 3 || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
		return fmt.Errorf("invalid :of-type parameter %s=%q: expected [system]|[code]|[value]", paramName, raw)
	}
	return nil
}

// ParseSortSpecs parses comma-separated _sort directives (e.g. "-date,family,_lastUpdated:desc").
func ParseSortSpecs(raw string) ([]SortSpec, error) {
	var out []SortSpec
	for part := range strings.SplitSeq(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		desc := false
		if strings.HasPrefix(s, "-") {
			desc = true
			s = strings.TrimSpace(s[1:])
		} else if strings.HasPrefix(s, "+") {
			s = strings.TrimSpace(s[1:])
		}
		if colonIdx := strings.IndexByte(s, ':'); colonIdx != -1 {
			dir := strings.ToLower(strings.TrimSpace(s[colonIdx+1:]))
			s = strings.TrimSpace(s[:colonIdx])
			switch dir {
			case "desc":
				desc = true
			case "asc":
				desc = false
			default:
				return nil, fmt.Errorf("invalid _sort direction %q in %q (expected :asc or :desc)", dir, part)
			}
		}
		if s == "" {
			return nil, fmt.Errorf("invalid empty _sort field in %q", raw)
		}
		if strings.EqualFold(s, "birthdate") {
			s = "birthdate"
		}
		out = append(out, SortSpec{Param: s, Desc: desc})
	}
	return out, nil
}

// ParseCompositeTokenQuantity parses a single FHIR R4 token$quantity composite search parameter item.
func ParseCompositeTokenQuantity(paramName, raw string) (CompositeTokenQuantityParam, error) {
	s := strings.TrimSpace(raw)
	parts := strings.SplitN(s, "$", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return CompositeTokenQuantityParam{}, fmt.Errorf("invalid composite parameter %s=%q: expected <token>$<quantity>", paramName, raw)
	}
	tokenPart := strings.TrimSpace(parts[0])
	qtyPart := strings.TrimSpace(parts[1])

	var sys, code string
	if tParts := strings.SplitN(tokenPart, "|", 2); len(tParts) == 2 {
		sys = strings.TrimSpace(tParts[0])
		code = strings.TrimSpace(tParts[1])
	} else {
		code = tokenPart
	}
	if code == "" {
		return CompositeTokenQuantityParam{}, fmt.Errorf("invalid composite parameter %s=%q: missing token code", paramName, raw)
	}
	qOp, err := ParseQuantityOp(qtyPart)
	if err != nil {
		return CompositeTokenQuantityParam{}, fmt.Errorf("invalid composite quantity in %s=%q: %w", paramName, raw, err)
	}
	return CompositeTokenQuantityParam{
		ParamName:   paramName,
		TokenSystem: sys,
		TokenCode:   code,
		Quantity:    qOp,
	}, nil
}

// ParseCompositeTokenToken parses a single FHIR R4 token$token composite search parameter item.
func ParseCompositeTokenToken(paramName, raw string) (CompositeTokenTokenParam, error) {
	s := strings.TrimSpace(raw)
	parts := strings.SplitN(s, "$", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return CompositeTokenTokenParam{}, fmt.Errorf("invalid composite parameter %s=%q: expected <token>$<token>", paramName, raw)
	}
	parseTok := func(p string) (string, string) {
		if tParts := strings.SplitN(p, "|", 2); len(tParts) == 2 {
			return strings.TrimSpace(tParts[0]), strings.TrimSpace(tParts[1])
		}
		return "", strings.TrimSpace(p)
	}
	tSys, tCode := parseTok(parts[0])
	vSys, vCode := parseTok(parts[1])
	if tCode == "" || vCode == "" {
		return CompositeTokenTokenParam{}, fmt.Errorf("invalid composite parameter %s=%q: missing token code", paramName, raw)
	}
	return CompositeTokenTokenParam{
		ParamName:   paramName,
		TokenSystem: tSys,
		TokenCode:   tCode,
		ValueSystem: vSys,
		ValueCode:   vCode,
	}, nil
}

// ParseCompositeTokenDate parses a single FHIR R4 token$date composite search parameter item.
func ParseCompositeTokenDate(paramName, raw string) (CompositeTokenDateParam, error) {
	s := strings.TrimSpace(raw)
	parts := strings.SplitN(s, "$", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return CompositeTokenDateParam{}, fmt.Errorf("invalid composite parameter %s=%q: expected <token>$<date>", paramName, raw)
	}
	var tSys, tCode string
	if tParts := strings.SplitN(strings.TrimSpace(parts[0]), "|", 2); len(tParts) == 2 {
		tSys = strings.TrimSpace(tParts[0])
		tCode = strings.TrimSpace(tParts[1])
	} else {
		tCode = strings.TrimSpace(parts[0])
	}
	if tCode == "" {
		return CompositeTokenDateParam{}, fmt.Errorf("invalid composite parameter %s=%q: missing token code", paramName, raw)
	}
	dOp, err := ParseDateOp(parts[1])
	if err != nil {
		return CompositeTokenDateParam{}, fmt.Errorf("invalid composite date in %s=%q: %w", paramName, raw, err)
	}
	return CompositeTokenDateParam{
		ParamName:   paramName,
		TokenSystem: tSys,
		TokenCode:   tCode,
		Date:        dOp,
	}, nil
}

// ParseCompositeTokenString parses a single FHIR R4 token$string composite search parameter item.
func ParseCompositeTokenString(paramName, raw string) (CompositeTokenStringParam, error) {
	s := strings.TrimSpace(raw)
	parts := strings.SplitN(s, "$", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return CompositeTokenStringParam{}, fmt.Errorf("invalid composite parameter %s=%q: expected <token>$<string>", paramName, raw)
	}
	var tSys, tCode string
	if tParts := strings.SplitN(strings.TrimSpace(parts[0]), "|", 2); len(tParts) == 2 {
		tSys = strings.TrimSpace(tParts[0])
		tCode = strings.TrimSpace(tParts[1])
	} else {
		tCode = strings.TrimSpace(parts[0])
	}
	valStr := strings.TrimSpace(parts[1])
	if tCode == "" || valStr == "" {
		return CompositeTokenStringParam{}, fmt.Errorf("invalid composite parameter %s=%q: missing token code or string value", paramName, raw)
	}
	return CompositeTokenStringParam{
		ParamName:   paramName,
		TokenSystem: tSys,
		TokenCode:   tCode,
		Value:       valStr,
	}, nil
}
