package server

import "strings"

type fhirStaticCollection struct {
	types   []string
	ordered bool
}

type fhirStaticScope struct {
	reg       *fhirModelRegistry
	rootType  string
	ctxTypes  []string
	thisTypes []string
	totalCols []string
}

func appendUniqueType(list []string, t string) []string {
	if t == "" {
		return list
	}
	for _, existing := range list {
		if existing == t {
			return list
		}
	}
	return append(list, t)
}

func unionStaticTypes(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	for _, t := range a {
		out = appendUniqueType(out, t)
	}
	for _, t := range b {
		out = appendUniqueType(out, t)
	}
	return out
}

func intersectStaticTypes(a, b []string) []string {
	var out []string
	for _, t := range a {
		for _, u := range b {
			if t == u {
				out = appendUniqueType(out, t)
				break
			}
		}
	}
	return out
}

func normalizeStaticTypeSpec(raw string) string {
	spec := cleanTypeSpecifier(raw)
	if strings.HasPrefix(spec, "FHIR.") {
		return strings.TrimPrefix(spec, "FHIR.")
	}
	if strings.HasPrefix(spec, "System.") {
		if spec == "System.Quantity" {
			return "Quantity"
		}
		return spec
	}
	switch spec {
	case "Boolean", "String", "Integer", "Decimal", "Date", "DateTime", "Time":
		return "System." + spec
	default:
		return spec
	}
}

func staticTypeMatchesIs(actual, rawTarget string) bool {
	if actual == "Any" {
		return true
	}
	spec := cleanTypeSpecifier(rawTarget)
	if spec == "Any" || spec == "System.Any" {
		return true
	}
	isActualSystem := strings.HasPrefix(actual, "System.")
	actualBare := strings.TrimPrefix(actual, "System.")

	if dot := strings.IndexByte(spec, '.'); dot != -1 {
		ns := spec[:dot]
		reqName := spec[dot+1:]
		if ns == "System" {
			if !isActualSystem {
				if reqName == "Quantity" && isFHIRSubtypeOf(actual, "Quantity") {
					return true
				}
				return false
			}
			return actualBare == reqName || reqName == "Any"
		}
		if ns == "FHIR" {
			if isActualSystem {
				return false
			}
			return isFHIRSubtypeOf(actual, reqName) || (strings.Contains(actual, ".") && isFHIRSubtypeOf("BackboneElement", reqName))
		}
		return false
	}

	if isActualSystem {
		return actualBare == spec
	}
	if strings.Contains(actual, ".") {
		return actual == spec || isFHIRSubtypeOf("BackboneElement", spec)
	}
	return isFHIRSubtypeOf(actual, spec)
}

func NarrowStaticTypesForIs(types []string, rawTarget string) []string {
	var out []string
	normTarget := normalizeStaticTypeSpec(rawTarget)
	for _, t := range types {
		if staticTypeMatchesIs(t, rawTarget) {
			out = appendUniqueType(out, t)
		} else if t == "Any" || t == "Base" || t == "Element" || t == "Resource" || t == "DomainResource" {
			if staticTypeMatchesIs(normTarget, t) {
				out = appendUniqueType(out, normTarget)
			}
		}
	}
	return out
}

func NarrowStaticTypesForIsNot(types []string, rawTarget string) []string {
	var out []string
	for _, t := range types {
		if !staticTypeMatchesIs(t, rawTarget) {
			out = appendUniqueType(out, t)
		}
	}
	return out
}

func narrowTypesWhenTrue(types []string, guardExpr string) []string {
	g := strings.TrimSpace(guardExpr)
	for hasOuterParens(g) {
		g = strings.TrimSpace(g[1 : len(g)-1])
	}
	if g == "" {
		return types
	}
	if _, _, _, ok := splitTopLevelKeywordOp(g, []string{"implies"}); ok {
		return types
	}
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(g, []string{"or", "xor"}); ok {
		if op == "xor" {
			return types
		}
		return unionStaticTypes(narrowTypesWhenTrue(types, lhs), narrowTypesWhenTrue(types, rhs))
	}
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(g, []string{"and"}); ok {
		return intersectStaticTypes(narrowTypesWhenTrue(types, lhs), narrowTypesWhenTrue(types, rhs))
	}
	if _, _, _, ok := splitTopLevelKeywordOp(g, []string{"in", "contains"}); ok {
		return types
	}
	if _, _, _, ok := splitTopLevelSymbolOp(g, []string{"!=", "!~", "=", "~", ">=", "<=", ">", "<", "|"}); ok {
		return types
	}
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(g, []string{"is", "as"}); ok {
		if op == "is" {
			lClean := strings.TrimSpace(lhs)
			for hasOuterParens(lClean) {
				lClean = strings.TrimSpace(lClean[1 : len(lClean)-1])
			}
			if lClean == "$this" {
				return NarrowStaticTypesForIs(types, rhs)
			}
		}
		return types
	}
	segs := splitFHIRPathSegments(g)
	if len(segs) >= 2 && strings.EqualFold(strings.TrimSpace(segs[len(segs)-1]), "not()") {
		inner := strings.Join(segs[:len(segs)-1], ".")
		return narrowTypesWhenFalse(types, inner)
	}
	if len(segs) == 2 {
		first := strings.TrimSpace(segs[0])
		for hasOuterParens(first) {
			first = strings.TrimSpace(first[1 : len(first)-1])
		}
		if first == "$this" {
			if fnName, args, isFn := parseFunctionCall(segs[1]); isFn && strings.EqualFold(fnName, "is") && len(args) == 1 {
				return NarrowStaticTypesForIs(types, args[0])
			}
		}
	}
	return types
}

func narrowTypesWhenFalse(types []string, guardExpr string) []string {
	g := strings.TrimSpace(guardExpr)
	for hasOuterParens(g) {
		g = strings.TrimSpace(g[1 : len(g)-1])
	}
	if g == "" {
		return types
	}
	if _, _, _, ok := splitTopLevelKeywordOp(g, []string{"implies"}); ok {
		return types
	}
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(g, []string{"or", "xor"}); ok {
		if op == "xor" {
			return types
		}
		return intersectStaticTypes(narrowTypesWhenFalse(types, lhs), narrowTypesWhenFalse(types, rhs))
	}
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(g, []string{"and"}); ok {
		return unionStaticTypes(narrowTypesWhenFalse(types, lhs), narrowTypesWhenFalse(types, rhs))
	}
	if _, _, _, ok := splitTopLevelKeywordOp(g, []string{"in", "contains"}); ok {
		return types
	}
	if _, _, _, ok := splitTopLevelSymbolOp(g, []string{"!=", "!~", "=", "~", ">=", "<=", ">", "<", "|"}); ok {
		return types
	}
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(g, []string{"is", "as"}); ok {
		if op == "is" {
			lClean := strings.TrimSpace(lhs)
			for hasOuterParens(lClean) {
				lClean = strings.TrimSpace(lClean[1 : len(lClean)-1])
			}
			if lClean == "$this" {
				return NarrowStaticTypesForIsNot(types, rhs)
			}
		}
		return types
	}
	segs := splitFHIRPathSegments(g)
	if len(segs) >= 2 && strings.EqualFold(strings.TrimSpace(segs[len(segs)-1]), "not()") {
		inner := strings.Join(segs[:len(segs)-1], ".")
		return narrowTypesWhenTrue(types, inner)
	}
	if len(segs) == 2 {
		first := strings.TrimSpace(segs[0])
		for hasOuterParens(first) {
			first = strings.TrimSpace(first[1 : len(first)-1])
		}
		if first == "$this" {
			if fnName, args, isFn := parseFunctionCall(segs[1]); isFn && strings.EqualFold(fnName, "is") && len(args) == 1 {
				return NarrowStaticTypesForIsNot(types, args[0])
			}
		}
	}
	return types
}

func isStaticBooleanType(t string) bool {
	return t == "Any" || t == "System.Boolean" || t == "Boolean" || t == "boolean"
}

func typeSetIncludesBoolean(types []string) bool {
	for _, t := range types {
		if isStaticBooleanType(t) {
			return true
		}
	}
	return false
}

func isStaticStringCompatible(t string) bool {
	if t == "Any" || t == "System.String" || t == "String" || t == "string" {
		return true
	}
	switch t {
	case "code", "id", "markdown", "uri", "url", "canonical", "oid", "uuid", "xhtml", "base64Binary":
		return true
	}
	return false
}

func typeSetIncludesString(types []string) bool {
	for _, t := range types {
		if isStaticStringCompatible(t) {
			return true
		}
	}
	return false
}

func isStaticToStringCompatible(t string) bool {
	if t == "Any" {
		return true
	}
	if strings.HasPrefix(t, "System.") {
		return t != "System.TypeInfo"
	}
	if knownSystemTypes[t] {
		return true
	}
	if _, isPrim := knownFHIRPrimitiveTypes[t]; isPrim {
		return true
	}
	return isFHIRSubtypeOf(t, "Quantity")
}

func typeSetIncludesToStringCompatible(types []string) bool {
	for _, t := range types {
		if isStaticToStringCompatible(t) {
			return true
		}
	}
	return false
}

func isStaticTemporalType(t string) bool {
	switch t {
	case "System.Date", "Date", "date",
		"System.DateTime", "DateTime", "dateTime", "instant",
		"System.Time", "Time", "time":
		return true
	}
	return false
}

func allStaticTypesTemporal(types []string) bool {
	if len(types) == 0 {
		return false
	}
	for _, t := range types {
		if !isStaticTemporalType(t) {
			return false
		}
	}
	return true
}

func isStaticQuantityType(t string) bool {
	if t == "Any" || t == "System.Quantity" || t == "Quantity" {
		return true
	}
	return isFHIRSubtypeOf(t, "Quantity")
}

func typeSetIncludesQuantity(types []string) bool {
	for _, t := range types {
		if isStaticQuantityType(t) {
			return true
		}
	}
	return false
}
