package server

import (
	"fmt"
	"strings"
)

// ValidateFHIRPathSemantics performs static compile-time semantic type-checking of a
// FHIRPath R4 expression against the compiled FHIR R4 model descriptors, optional
// context expression, and optional union contextType (e.g. "Period|Timing").
func ValidateFHIRPathSemantics(root map[string]any, contextExpr, contextType, rawExpr string) error {
	expr, err := validateAndCleanFHIRPath(rawExpr)
	if err != nil {
		return err
	}
	reg := getFHIRModelRegistry()

	rootType := "Resource"
	if root != nil {
		if rt, ok := root["resourceType"].(string); ok && strings.TrimSpace(rt) != "" {
			rootType = strings.TrimSpace(rt)
		}
	}

	focus := fhirStaticCollection{
		types:   []string{rootType},
		ordered: true,
	}

	if ctxClean := strings.TrimSpace(contextExpr); ctxClean != "" {
		cleanedCtx, errCtx := validateAndCleanFHIRPath(ctxClean)
		if errCtx != nil {
			return errCtx
		}
		ctxScope := fhirStaticScope{
			reg:       reg,
			rootType:  rootType,
			ctxTypes:  focus.types,
			thisTypes: focus.types,
		}
		derivedFocus, errFocus := checkFHIRPathExprSemantics(focus, ctxScope, cleanedCtx)
		if errFocus != nil {
			return errFocus
		}
		focus = derivedFocus
	}

	if ctRaw := strings.TrimSpace(contextType); ctRaw != "" {
		var parsed []string
		for _, part := range strings.Split(ctRaw, "|") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if !isKnownFHIRPathTypeName(cleanTypeSpecifier(p)) {
				return fmt.Errorf("FHIRPath semantic error: unknown contextType %q", p)
			}
			parsed = appendUniqueType(parsed, normalizeStaticTypeSpec(p))
		}
		focus = fhirStaticCollection{
			types:   parsed,
			ordered: true,
		}
	}

	scope := fhirStaticScope{
		reg:       reg,
		rootType:  rootType,
		ctxTypes:  focus.types,
		thisTypes: focus.types,
	}
	_, err = checkFHIRPathExprSemantics(focus, scope, expr)
	return err
}

// EvalFHIRPathStrict validates static FHIRPath R4 semantics first and then evaluates
// the expression at runtime.
func EvalFHIRPathStrict(root map[string]any, contextExpr, contextType, rawExpr string) ([]FHIRPathValue, error) {
	if err := ValidateFHIRPathSemantics(root, contextExpr, contextType, rawExpr); err != nil {
		return nil, err
	}
	return EvalFHIRPathTypedWithContextExpr(root, contextExpr, rawExpr)
}

func checkFHIRPathExprSemantics(input fhirStaticCollection, scope fhirStaticScope, expr string) (fhirStaticCollection, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return fhirStaticCollection{ordered: true}, nil
	}

	for hasOuterParens(expr) {
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	if expr == "" || expr == "{}" {
		return fhirStaticCollection{ordered: true}, nil
	}

	// 1. implies (guards RHS assuming LHS is true)
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(expr, []string{"implies"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		rhsScope := scope
		rhsScope.thisTypes = narrowTypesWhenTrue(scope.thisTypes, lhs)
		rhsInput := input
		if slicesEqual(input.types, scope.thisTypes) {
			rhsInput.types = rhsScope.thisTypes
		}
		if _, err := checkFHIRPathExprSemantics(rhsInput, rhsScope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 2. or, xor ('or' guards RHS assuming LHS is false; 'xor' does NOT narrow)
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(expr, []string{"or", "xor"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		rhsScope := scope
		rhsInput := input
		if op == "or" {
			rhsScope.thisTypes = narrowTypesWhenFalse(scope.thisTypes, lhs)
			if slicesEqual(input.types, scope.thisTypes) {
				rhsInput.types = rhsScope.thisTypes
			}
		}
		if _, err := checkFHIRPathExprSemantics(rhsInput, rhsScope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 3. and (guards RHS assuming LHS is true)
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(expr, []string{"and"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		rhsScope := scope
		rhsScope.thisTypes = narrowTypesWhenTrue(scope.thisTypes, lhs)
		rhsInput := input
		if slicesEqual(input.types, scope.thisTypes) {
			rhsInput.types = rhsScope.thisTypes
		}
		if _, err := checkFHIRPathExprSemantics(rhsInput, rhsScope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 4. Membership: in, contains
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(expr, []string{"in", "contains"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		if _, err := checkFHIRPathExprSemantics(input, scope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 5. Equality / Equivalence
	if lhs, _, rhs, ok := splitTopLevelSymbolOp(expr, []string{"!=", "!~", "=", "~"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		if _, err := checkFHIRPathExprSemantics(input, scope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 6. Ordering Comparison
	if lhs, _, rhs, ok := splitTopLevelSymbolOp(expr, []string{">=", "<=", ">", "<"}); ok {
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		if _, err := checkFHIRPathExprSemantics(input, scope, rhs); err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
	}

	// 7. Union operator: |
	if lhs, _, rhs, ok := splitTopLevelSymbolOp(expr, []string{"|"}); ok {
		lCol, err := checkFHIRPathExprSemantics(input, scope, lhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		rCol, err := checkFHIRPathExprSemantics(input, scope, rhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{
			types:   unionStaticTypes(lCol.types, rCol.types),
			ordered: lCol.ordered && rCol.ordered,
		}, nil
	}

	// 8. Type operators: is, as
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(expr, []string{"is", "as"}); ok {
		typeSpec := cleanTypeSpecifier(rhs)
		if !isKnownFHIRPathTypeName(typeSpec) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown type specifier %q in %q operator", typeSpec, op)
		}
		if _, err := checkFHIRPathExprSemantics(input, scope, lhs); err != nil {
			return fhirStaticCollection{}, err
		}
		if op == "is" {
			return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, nil
		}
		return fhirStaticCollection{types: []string{normalizeStaticTypeSpec(rhs)}, ordered: true}, nil
	}

	// 9. Additive operators: +, -, &
	if lhs, op, rhs, ok := splitTopLevelAdditiveOp(expr); ok {
		lCol, err := checkFHIRPathExprSemantics(input, scope, lhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		rCol, err := checkFHIRPathExprSemantics(input, scope, rhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		if op == "&" {
			return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, nil
		}
		if len(lCol.types) > 0 && len(rCol.types) > 0 && allStaticTypesTemporal(lCol.types) && !typeSetIncludesQuantity(rCol.types) {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: operator %q on temporal operand %v requires a Quantity duration, got %v", op, lCol.types, rCol.types)
		}
		return fhirStaticCollection{
			types:   inferAdditiveStaticTypes(lCol.types, op, rCol.types),
			ordered: true,
		}, nil
	}

	// 10. Multiplicative operators: *, /, div, mod
	if lhs, op, rhs, ok := splitTopLevelMultiplicativeOp(expr); ok {
		lCol, err := checkFHIRPathExprSemantics(input, scope, lhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		rCol, err := checkFHIRPathExprSemantics(input, scope, rhs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return fhirStaticCollection{
			types:   inferMultiplicativeStaticTypes(lCol.types, op, rCol.types),
			ordered: true,
		}, nil
	}

	// 11. Unary - / +
	if (strings.HasPrefix(expr, "-") || strings.HasPrefix(expr, "+")) && len(expr) > 1 {
		sub, err := checkFHIRPathExprSemantics(input, scope, expr[1:])
		if err != nil {
			return fhirStaticCollection{}, err
		}
		return sub, nil
	}

	// 12. Chain of segments
	return checkFHIRPathChainSemantics(input, scope, expr)
}

func inferAdditiveStaticTypes(lTypes []string, op string, rTypes []string) []string {
	if len(lTypes) == 0 || len(rTypes) == 0 {
		return unionStaticTypes(lTypes, rTypes)
	}
	if allStaticTypesTemporal(lTypes) {
		return lTypes
	}
	if op == "+" && typeSetIncludesString(lTypes) && typeSetIncludesString(rTypes) {
		return []string{"System.String"}
	}
	if typeSetIncludesQuantity(lTypes) || typeSetIncludesQuantity(rTypes) {
		return []string{"Quantity"}
	}
	for _, t := range append(append([]string{}, lTypes...), rTypes...) {
		if t == "System.Decimal" || t == "decimal" {
			return []string{"System.Decimal"}
		}
	}
	return []string{"System.Integer"}
}

func inferMultiplicativeStaticTypes(lTypes []string, op string, rTypes []string) []string {
	if op == "div" {
		return []string{"System.Integer"}
	}
	if typeSetIncludesQuantity(lTypes) || typeSetIncludesQuantity(rTypes) {
		return []string{"Quantity"}
	}
	if op == "/" {
		return []string{"System.Decimal"}
	}
	for _, t := range append(append([]string{}, lTypes...), rTypes...) {
		if t == "System.Decimal" || t == "decimal" {
			return []string{"System.Decimal"}
		}
	}
	return []string{"System.Integer"}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func checkFHIRPathChainSemantics(input fhirStaticCollection, scope fhirStaticScope, expr string) (fhirStaticCollection, error) {
	segs := splitFHIRPathSegments(expr)
	if len(segs) == 0 {
		return fhirStaticCollection{ordered: true}, nil
	}

	current := input
	for idx, rawSeg := range segs {
		baseSeg, indexExprs := splitSegmentIndexers(rawSeg)
		if idx == 0 {
			if litCol, isLit, errLit := checkFHIRPathPrimaryLiteralSemantics(baseSeg, input, scope); isLit {
				if errLit != nil {
					return fhirStaticCollection{}, errLit
				}
				current = litCol
				var err error
				current, err = checkFHIRPathIndexersSemantics(current, input, scope, indexExprs)
				if err != nil {
					return fhirStaticCollection{}, err
				}
				continue
			}

			if _, _, isFn := parseFunctionCall(baseSeg); !isFn {
				unwrappedFirst := unwrapBacktickIdent(baseSeg)
				if knownFHIRResourceTypes[unwrappedFirst] {
					if !resourceContextCompatible(unwrappedFirst, scope.rootType, current.types) {
						return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: root resource specifier %q does not match context resource type %q", unwrappedFirst, scope.rootType)
					}
					current = fhirStaticCollection{types: []string{unwrappedFirst}, ordered: true}
					var err error
					current, err = checkFHIRPathIndexersSemantics(current, input, scope, indexExprs)
					if err != nil {
						return fhirStaticCollection{}, err
					}
					continue
				}
			}
		}

		if baseSeg != "" {
			var err error
			current, err = checkFHIRPathStepSemantics(current, input, scope, baseSeg)
			if err != nil {
				return fhirStaticCollection{}, err
			}
		}
		var err error
		current, err = checkFHIRPathIndexersSemantics(current, input, scope, indexExprs)
		if err != nil {
			return fhirStaticCollection{}, err
		}
	}
	return current, nil
}

func resourceContextCompatible(specifier, rootType string, focusTypes []string) bool {
	if specifier == rootType || rootType == "Resource" || rootType == "DomainResource" {
		return true
	}
	for _, ft := range focusTypes {
		if ft == specifier || ft == "Resource" || ft == "DomainResource" || ft == "Any" {
			return true
		}
	}
	return false
}

func checkFHIRPathIndexersSemantics(current fhirStaticCollection, scopeInput fhirStaticCollection, scope fhirStaticScope, indexExprs []string) (fhirStaticCollection, error) {
	for _, ie := range indexExprs {
		if !current.ordered {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: indexer [%s] cannot be applied to an unordered collection", ie)
		}
		idxCol, err := checkFHIRPathExprSemantics(scopeInput, scope, ie)
		if err != nil {
			return fhirStaticCollection{}, err
		}
		if len(idxCol.types) > 0 {
			hasInt := false
			for _, t := range idxCol.types {
				if t == "Any" || t == "System.Integer" || t == "Integer" || t == "integer" || t == "positiveInt" || t == "unsignedInt" {
					hasInt = true
					break
				}
			}
			if !hasInt {
				return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: indexer [%s] must evaluate to Integer, got %v", ie, idxCol.types)
			}
		}
	}
	return current, nil
}

func checkFHIRPathPrimaryLiteralSemantics(seg string, input fhirStaticCollection, scope fhirStaticScope) (fhirStaticCollection, bool, error) {
	seg = strings.TrimSpace(seg)
	if seg == "{}" || strings.EqualFold(seg, "null") {
		return fhirStaticCollection{ordered: true}, true, nil
	}
	if hasOuterParens(seg) {
		col, err := checkFHIRPathExprSemantics(input, scope, seg[1:len(seg)-1])
		return col, true, err
	}
	if seg == "true" || seg == "false" {
		return fhirStaticCollection{types: []string{"System.Boolean"}, ordered: true}, true, nil
	}
	if (strings.HasPrefix(seg, "'") && strings.HasSuffix(seg, "'")) ||
		(strings.HasPrefix(seg, "\"") && strings.HasSuffix(seg, "\"")) {
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, true, nil
	}
	if strings.HasPrefix(seg, "@") && len(seg) > 1 {
		body := strings.TrimPrefix(seg, "@")
		if strings.HasPrefix(body, "T") {
			return fhirStaticCollection{types: []string{"System.Time"}, ordered: true}, true, nil
		}
		if strings.Contains(body, "T") {
			return fhirStaticCollection{types: []string{"System.DateTime"}, ordered: true}, true, nil
		}
		return fhirStaticCollection{types: []string{"System.Date"}, ordered: true}, true, nil
	}
	switch seg {
	case "$this":
		return fhirStaticCollection{types: scope.thisTypes, ordered: true}, true, nil
	case "$index", "%rowIndex":
		return fhirStaticCollection{types: []string{"System.Integer"}, ordered: true}, true, nil
	case "$total":
		if len(scope.totalCols) > 0 {
			return fhirStaticCollection{types: scope.totalCols, ordered: true}, true, nil
		}
		return fhirStaticCollection{types: []string{"Any"}, ordered: true}, true, nil
	case "%resource", "%rootResource":
		return fhirStaticCollection{types: []string{scope.rootType}, ordered: true}, true, nil
	case "%context":
		if len(scope.ctxTypes) > 0 {
			return fhirStaticCollection{types: scope.ctxTypes, ordered: true}, true, nil
		}
		return fhirStaticCollection{types: []string{scope.rootType}, ordered: true}, true, nil
	case "%ucum", "%sct", "%loinc":
		return fhirStaticCollection{types: []string{"System.String"}, ordered: true}, true, nil
	}
	if strings.HasPrefix(seg, "%") && len(seg) > 1 {
		return fhirStaticCollection{types: []string{"Any"}, ordered: true}, true, nil
	}
	if _, okQ := parseQuantityLiteral(seg); okQ {
		return fhirStaticCollection{types: []string{"Quantity"}, ordered: true}, true, nil
	}
	var dummyCtx fhirPathContext
	if litVals, isLit := evalFHIRPathPrimaryLiteral(seg, nil, dummyCtx); isLit {
		if len(litVals) == 1 {
			ns, name := fhirPathTypeInfo(litVals[0])
			if ns == "System" && name != "" {
				return fhirStaticCollection{types: []string{"System." + name}, ordered: true}, true, nil
			}
			if name != "" {
				return fhirStaticCollection{types: []string{name}, ordered: true}, true, nil
			}
		}
		return fhirStaticCollection{ordered: true}, true, nil
	}
	return fhirStaticCollection{}, false, nil
}

func checkFHIRPathStepSemantics(current fhirStaticCollection, scopeInput fhirStaticCollection, scope fhirStaticScope, seg string) (fhirStaticCollection, error) {
	if fnName, args, isFn := parseFunctionCall(seg); isFn {
		return checkFHIRPathFunctionSemantics(current, scopeInput, scope, fnName, args)
	}

	field := unwrapBacktickIdent(seg)
	if len(current.types) == 0 {
		return fhirStaticCollection{ordered: current.ordered}, nil
	}

	var outTypes []string
	var disallowedBase string
	hasWildcard := false
	for _, t := range current.types {
		if t == "Any" || t == "Resource" || t == "DomainResource" {
			if ft, _, ok := scope.reg.lookupFieldOnType(t, field); ok {
				outTypes = unionStaticTypes(outTypes, ft)
				continue
			}
			hasWildcard = true
			continue
		}
		ft, badBase, ok := scope.reg.lookupFieldOnType(t, field)
		if ok {
			outTypes = unionStaticTypes(outTypes, ft)
		} else if badBase != "" && disallowedBase == "" {
			disallowedBase = badBase
		}
	}

	if len(outTypes) == 0 && hasWildcard {
		if wt, ok := scope.reg.lookupFieldWildcard(field); ok {
			outTypes = wt
		} else {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown property %q", field)
		}
	}

	if len(outTypes) == 0 {
		if disallowedBase != "" {
			return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: polymorphic property %q is invalid in strict FHIRPath; use %q instead", field, disallowedBase)
		}
		return fhirStaticCollection{}, fmt.Errorf("FHIRPath semantic error: unknown property %q on %v", field, current.types)
	}

	return fhirStaticCollection{
		types:   outTypes,
		ordered: current.ordered,
	}, nil
}
