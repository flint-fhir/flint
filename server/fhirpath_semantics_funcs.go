package server

import (
	"fmt"
	"strings"
)

func checkFHIRPathFunctionSemantics(current fhirStaticCollection, scopeInput fhirStaticCollection, scope fhirStaticScope, fnName string, args []string) (fhirStaticCollection, error) {
	lowerFn := strings.ToLower(fnName)

	itemScope := scope
	itemScope.thisTypes = current.types
	itemInput := fhirStaticCollection{types: current.types, ordered: true}

	switch lowerFn {
	case "first", "last", "tail", "skip", "take":
		if !current.ordered {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: %s() cannot be invoked on an unordered collection", fnName)
		}
		if lowerFn == "skip" || lowerFn == "take" {
			for _, a := range args {
				if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
					return fhirStaticCollection{}, err
				}
			}
		}
		return fhirStaticCollection{types: current.types, ordered: true}, nil

	case "single", "distinct":
		return fhirStaticCollection{types: current.types, ordered: current.ordered}, nil

	case "children":
		var childTypes []string
		for _, t := range current.types {
			if t == "Any" || t == "Resource" {
				childTypes = appendUniqueType(childTypes, "Any")
				continue
			}
			childTypes = unionStaticTypes(childTypes, scope.reg.directChildTypes(t))
		}
		return fhirStaticCollection{types: childTypes, ordered: false}, nil

	case "descendants":
		var descTypes []string
		for _, t := range current.types {
			if t == "Any" || t == "Resource" {
				descTypes = appendUniqueType(descTypes, "Any")
				continue
			}
			descTypes = unionStaticTypes(descTypes, scope.reg.descendantTypes(t))
		}
		return fhirStaticCollection{types: descTypes, ordered: false}, nil

	case "exists", "all":
		if len(args) >= 1 {
			if _, err := checkFHIRPathExprSemantics(itemInput, itemScope, args[0]); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "empty", "alltrue", "anytrue", "allfalse", "anyfalse", "isdistinct", "not", "hasvalue":
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "subsetof", "supersetof", "comparable", "conformsto":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "count", "precision":
		return fhirStaticCollection{types: []string{"System.Integer"}, ordered: true}, nil

	case "where", "check":
		if len(args) >= 1 {
			if _, err := checkFHIRPathExprSemantics(itemInput, itemScope, args[0]); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return current, nil

	case "select":
		if len(args) == 0 {
			return current, nil
		}
		proj, err := checkFHIRPathExprSemantics(itemInput, itemScope, args[0])
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: proj.types, ordered: current.ordered}, nil

	case "repeat":
		if len(args) == 0 {
			return current, nil
		}
		accTypes := current.types
		var outTypes []string
		for iter := 0; iter < 4; iter++ {
			rScope := scope
			rScope.thisTypes = accTypes
			rInput := fhirStaticCollection{types: accTypes, ordered: true}
			stepCol, err := checkFHIRPathExprSemantics(rInput, rScope, args[0])
			if err != nil {
				return fhirStaticCollection{}, err
			}
			prevLen := len(outTypes)
			outTypes = unionStaticTypes(outTypes, stepCol.types)
			accTypes = unionStaticTypes(accTypes, stepCol.types)
			if len(outTypes) == prevLen {
				break
			}
		}
		return fhirStaticCollection{types: outTypes, ordered: false}, nil

	case "aggregate":
		if len(args) == 0 {
			return fhirStaticCollection{ordered: true}, nil
		}
		totalTypes := current.types
		if len(args) >= 2 {
			initCol, err := checkFHIRPathExprSemantics(scopeInput, scope, args[1])
			if err != nil {
				return fhirStaticCollection{}, err
			}
			if len(initCol.types) > 0 {
				totalTypes = initCol.types
			}
		}
		aggScope := itemScope
		aggScope.totalCols = totalTypes
		resCol, err := checkFHIRPathExprSemantics(itemInput, aggScope, args[0])
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: resCol.types, ordered: true}, nil

	case "union", "combine":
		if len(args) == 0 {
			return current, nil
		}
		other, err := checkFHIRPathExprSemantics(scopeInput, scope, args[0])
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{
			types:   unionStaticTypes(current.types, other.types),
			ordered: current.ordered && other.ordered,
		}, nil

	case "intersect", "exclude":
		if len(args) >= 1 {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, args[0]); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return current, nil

	case "iif":
		if len(args) < 2 {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: iif() requires at least 2 arguments")
		}
		iifScope := scope
		iifScope.thisTypes = current.types
		iifInput := fhirStaticCollection{types: current.types, ordered: true}

		critCol, err := checkFHIRPathExprSemantics(iifInput, iifScope, args[0])
		if err != nil {
			return fhirStaticCollection{}, err
		}
		if len(critCol.types) > 0 && !typeSetIncludesBoolean(critCol.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: iif() criterion must be Boolean, got %v", critCol.types)
		}

		trueScope := iifScope
		trueScope.thisTypes = narrowTypesWhenTrue(iifScope.thisTypes, args[0])
		trueInput := fhirStaticCollection{types: trueScope.thisTypes, ordered: true}
		trueCol, err := checkFHIRPathExprSemantics(trueInput, trueScope, args[1])
		if err != nil {
			return fhirStaticCollection{}, err
		}

		outTypes := trueCol.types
		if len(args) >= 3 {
			elseScope := iifScope
			elseScope.thisTypes = narrowTypesWhenFalse(iifScope.thisTypes, args[0])
			elseInput := fhirStaticCollection{types: elseScope.thisTypes, ordered: true}
			elseCol, err := checkFHIRPathExprSemantics(elseInput, elseScope, args[2])
			if err != nil {
				return fhirStaticCollection{}, err
			}
			outTypes = unionStaticTypes(outTypes, elseCol.types)
		}
		return fhirStaticCollection{types: outTypes, ordered: true}, nil

	case "coalesce":
		var outTypes []string
		for _, a := range args {
			c, err := checkFHIRPathExprSemantics(current, scope, a)
			if err != nil {
				return fhirStaticCollection{}, err
			}
			outTypes = unionStaticTypes(outTypes, c.types)
		}
		return fhirStaticCollection{types: outTypes, ordered: true}, nil

	case "type":
		return fhirStaticCollection{types: []string{"System.TypeInfo"}, ordered: true}, nil

	case "is":
		if len(args) != 1 {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: is() requires 1 type argument")
		}
		typeSpec := cleanTypeSpecifier(args[0])
		if !isKnownFHIRPathTypeName(typeSpec) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown type specifier %q in is()", typeSpec)
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "as", "oftype":
		if len(args) != 1 {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: %s() requires 1 type argument", fnName)
		}
		typeSpec := cleanTypeSpecifier(args[0])
		if !isKnownFHIRPathTypeName(typeSpec) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown type specifier %q in %s()", typeSpec, fnName)
		}
		return fhirStaticCollection{types: []string{normalizeStaticTypeSpec(args[0])}, ordered: current.ordered}, nil

	case "tostring":
		if len(current.types) > 0 && !typeSetIncludesToStringCompatible(current.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: toString() is not supported on complex type %v", current.types)
		}
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, nil

	case "convertstostring", "convertstointeger", "convertstodecimal", "convertstoboolean",
		"convertstodate", "convertstodatetime", "convertstotime", "convertstoquantity":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "tointeger":
		return fhirStaticCollection{types: []string{"System.Integer"}, ordered: true}, nil
	case "todecimal":
		return fhirStaticCollection{types: []string{"System.Decimal"}, ordered: true}, nil
	case "toboolean":
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	case "todate", "today":
		return fhirStaticCollection{types: []string{"System.Date"}, ordered: true}, nil
	case "todatetime", "now":
		return fhirStaticCollection{types: []string{"System.DateTime"}, ordered: true}, nil
	case "totime", "timeofday":
		return fhirStaticCollection{types: []string{"System.Time"}, ordered: true}, nil
	case "toquantity":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"Quantity"}, ordered: true}, nil

	case "lowboundary", "highboundary":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		if len(current.types) > 0 {
			return fhirStaticCollection{types: current.types, ordered: true}, nil
		}
		return fhirStaticCollection{types: []string{"System.Decimal"}, ordered: true}, nil

	case "startswith", "endswith", "contains", "matches", "matchesfull":
		if len(current.types) > 0 && !typeSetIncludesString(current.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: %s() requires a string receiver, got %v", fnName, current.types)
		}
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil

	case "indexof", "length":
		if len(current.types) > 0 && !typeSetIncludesString(current.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: %s() requires a string receiver, got %v", fnName, current.types)
		}
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.Integer"}, ordered: true}, nil

	case "substring", "upper", "lower", "trim", "replace", "replacematches", "tochars", "split",
		"encode", "decode", "escape", "unescape":
		if len(current.types) > 0 && !typeSetIncludesString(current.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: %s() requires a string receiver, got %v", fnName, current.types)
		}
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, nil

	case "join":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, nil

	case "abs":
		return fhirStaticCollection{types: current.types, ordered: true}, nil
	case "ceiling", "floor", "truncate":
		return fhirStaticCollection{types: []string{"System.Integer"}, ordered: true}, nil
	case "round", "sqrt", "exp", "ln", "log", "power":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		if lowerFn == "power" {
			return fhirStaticCollection{types: []string{"System.Integer", "System.Decimal"}, ordered: true}, nil
		}
		return fhirStaticCollection{types: []string{"System.Decimal"}, ordered: true}, nil

	case "sort", "sortdesc":
		for _, rawArg := range args {
			a := strings.TrimSpace(rawArg)
			if strings.EqualFold(strings.Trim(a, "'\""), "asc") || strings.EqualFold(strings.Trim(a, "'\""), "desc") {
				continue
			}
			a = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(a, "-"), "+"))
			if _, err := checkFHIRPathExprSemantics(itemInput, itemScope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: current.types, ordered: true}, nil

	case "sum", "avg":
		return fhirStaticCollection{types: []string{"System.Integer", "System.Decimal"}, ordered: true}, nil
	case "min", "max":
		return fhirStaticCollection{types: current.types, ordered: true}, nil

	case "extension":
		for _, a := range args {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, a); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return fhirStaticCollection{types: []string{"Extension"}, ordered: true}, nil

	case "resolve":
		return fhirStaticCollection{types: []string{"Resource"}, ordered: true}, nil

	case "getresourcekey", "getreferencekey":
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, nil

	case "trace", "definevariable":
		if len(args) >= 1 {
			if _, err := checkFHIRPathExprSemantics(scopeInput, scope, args[0]); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		if len(args) >= 2 {
			if _, err := checkFHIRPathExprSemantics(itemInput, itemScope, args[1]); err != nil {
				return fhirStaticCollection{}, err
			}
		}
		return current, nil
	}

	return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown function %s()", fnName)
}
