package store

import (
	"fmt"
	"strings"
)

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
	case targetMod == "text" || knownStringSearchParams.has(targetParam):
		paramType = "string"
	case knownDateSearchParams.has(targetParam):
		paramType = "date"
	case knownQuantitySearchParams.has(targetParam):
		paramType = "quantity"
	case knownRefSearchParams.has(targetParam):
		paramType = "reference"
	case knownURISearchParams.has(targetParam) || ((targetMod == "below" || targetMod == "above") && !knownTokenSearchParams.has(targetParam) && !strings.Contains(value, "|")):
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
	case searchMod == "text" || knownStringSearchParams.has(searchBase):
		paramType = "string"
	case knownDateSearchParams.has(searchBase):
		paramType = "date"
		if _, err := ParseDateOp(value); err != nil {
			return nil, true, fmt.Errorf("invalid _has date value %s=%q: %w", key, value, err)
		}
	case knownQuantitySearchParams.has(searchBase):
		paramType = "quantity"
		if _, err := ParseQuantityOp(value); err != nil {
			return nil, true, fmt.Errorf("invalid _has quantity value %s=%q: %w", key, value, err)
		}
	case knownRefSearchParams.has(searchBase):
		paramType = "reference"
	case knownURISearchParams.has(searchBase):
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
