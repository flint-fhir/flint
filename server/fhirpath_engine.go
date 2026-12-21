package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type fhirPathContext struct {
	root        map[string]any
	thisItem    any
	index       int
	total       int
	rowIndex    int
	aggTotal    []any
	hasAggTotal bool
	execErr     *error
}

func (c fhirPathContext) setExecErr(msg string) {
	if c.execErr != nil && *c.execErr == nil {
		*c.execErr = fmt.Errorf("FHIRPath execution error: %s", msg)
	}
}

// fhirTypedValue preserves FHIR choice/primitive type metadata, exact decimal scale,
// and JSON "_element" primitive extensions during intermediate FHIRPath evaluation.
type fhirTypedValue struct {
	val      any
	fhirType string
	decText  string
	primMeta map[string]any
}

// FHIRPathValue represents a typed evaluation result from EvalFHIRPathTyped.
type FHIRPathValue struct {
	Value    any
	FHIRType string
	DecText  string
}

func unwrapFHIRTyped(v any) any {
	for {
		tv, ok := v.(fhirTypedValue)
		if !ok {
			return v
		}
		v = tv.val
	}
}

func unwrapFHIRSlice(items []any) []any {
	if len(items) == 0 {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, it := range items {
		u := unwrapFHIRTyped(it)
		if u != nil {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isEscapedAt(s string, pos int) bool {
	bs := 0
	for j := pos - 1; j >= 0 && s[j] == '\\'; j-- {
		bs++
	}
	return bs%2 == 1
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func unescapeFHIRPathString(raw string) (string, error) {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			b.WriteByte(raw[i])
			continue
		}
		if i+1 >= len(raw) {
			return "", fmt.Errorf("trailing backslash in string literal")
		}
		i++
		switch raw[i] {
		case '\'', '"', '`', '\\', '/':
			b.WriteByte(raw[i])
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 >= len(raw) || !isHexDigit(raw[i+1]) || !isHexDigit(raw[i+2]) || !isHexDigit(raw[i+3]) || !isHexDigit(raw[i+4]) {
				return "", fmt.Errorf("invalid unicode escape in string literal")
			}
			cp, err := strconv.ParseUint(raw[i+1:i+5], 16, 32)
			if err != nil || !utf8.ValidRune(rune(cp)) {
				return "", fmt.Errorf("invalid unicode code point in string literal")
			}
			b.WriteRune(rune(cp))
			i += 4
		default:
			b.WriteByte(raw[i])
		}
	}
	return b.String(), nil
}

func unwrapBacktickIdent(seg string) string {
	s := strings.TrimSpace(seg)
	if len(s) >= 2 && s[0] == '`' && s[len(s)-1] == '`' {
		if unescaped, err := unescapeFHIRPathString(s[1 : len(s)-1]); err == nil {
			return unescaped
		}
		return s[1 : len(s)-1]
	}
	return s
}

func validateAndCleanFHIRPath(expr string) (string, error) {
	var out strings.Builder
	out.Grow(len(expr))
	inQuote := byte(0)
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0

	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			out.WriteByte(ch)
			if ch == '\\' && (inQuote == '\'' || inQuote == '`') {
				if i+1 >= len(expr) {
					return "", fmt.Errorf("unterminated escape sequence")
				}
				if expr[i+1] == 'u' {
					if i+5 >= len(expr) || !isHexDigit(expr[i+2]) || !isHexDigit(expr[i+3]) || !isHexDigit(expr[i+4]) || !isHexDigit(expr[i+5]) {
						return "", fmt.Errorf("invalid \\uXXXX escape sequence")
					}
				}
			}
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			out.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(expr) && expr[i+1] == '/' {
			i += 2
			for i < len(expr) && expr[i] != '\n' {
				i++
			}
			out.WriteByte(' ')
			continue
		}
		if ch == '/' && i+1 < len(expr) && expr[i+1] == '*' {
			end := strings.Index(expr[i+2:], "*/")
			if end == -1 {
				return "", fmt.Errorf("unclosed block comment")
			}
			i += 2 + end + 1
			out.WriteByte(' ')
			continue
		}
		switch ch {
		case '(':
			parenDepth++
		case ')':
			parenDepth--
			if parenDepth < 0 {
				return "", fmt.Errorf("unmatched ')'")
			}
		case '[':
			bracketDepth++
		case ']':
			bracketDepth--
			if bracketDepth < 0 {
				return "", fmt.Errorf("unmatched ']'")
			}
		case '{':
			braceDepth++
		case '}':
			braceDepth--
			if braceDepth < 0 {
				return "", fmt.Errorf("unmatched '}'")
			}
		case ';', '?':
			return "", fmt.Errorf("unexpected character %q in FHIRPath expression", ch)
		}
		out.WriteByte(ch)
	}
	if inQuote != 0 {
		return "", fmt.Errorf("unterminated literal %q", inQuote)
	}
	if parenDepth != 0 || bracketDepth != 0 || braceDepth != 0 {
		return "", fmt.Errorf("unbalanced delimiters in FHIRPath expression")
	}

	cleaned := strings.TrimSpace(out.String())
	if cleaned == "" {
		return "", fmt.Errorf("empty FHIRPath expression")
	}
	if strings.HasPrefix(cleaned, ".") || strings.HasSuffix(cleaned, ".") {
		return "", fmt.Errorf("leading or trailing '.' in FHIRPath expression")
	}
	if strings.HasPrefix(cleaned, "@@") {
		return "", fmt.Errorf("invalid '@' literal in FHIRPath expression")
	}
	switch cleaned[0] {
	case '*', '/', '=', '!', '~', '<', '>', '|', '&', ',':
		return "", fmt.Errorf("unexpected leading operator %q", cleaned[0])
	}
	if isOperatorTrailing(cleaned) {
		return "", fmt.Errorf("trailing operator in FHIRPath expression")
	}
	lowerCleaned := strings.ToLower(cleaned)
	for _, kw := range []string{" is", " as"} {
		if strings.HasSuffix(lowerCleaned, kw) {
			return "", fmt.Errorf("trailing type operator in FHIRPath expression")
		}
	}
	inQ := byte(0)
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if inQ != 0 {
			if c == inQ && !isEscapedAt(cleaned, i) {
				inQ = 0
			}
			continue
		}
		if c == '\'' || c == '"' || c == '`' {
			inQ = c
			continue
		}
		if c == '.' && i+1 < len(cleaned) && cleaned[i+1] == '.' {
			return "", fmt.Errorf("invalid '..' in FHIRPath expression")
		}
		if c == '/' && i+1 < len(cleaned) && cleaned[i+1] == '*' {
			return "", fmt.Errorf("invalid '/*' sequence")
		}
		if c == '*' && i+1 < len(cleaned) && cleaned[i+1] == '/' {
			return "", fmt.Errorf("unmatched '*/' comment close")
		}
	}
	return cleaned, nil
}

// UnmarshalFHIRJSONPreservingNumbers decodes a FHIR JSON object into a map[string]any
// while preserving exact decimal/exponent lexical representations (e.g. 9.5e2, 1.500)
// in companion "_<field>._decimalText" metadata for FHIRPath precision/boundary operations.
func UnmarshalFHIRJSONPreservingNumbers(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return nil, err
	}
	m, ok := normalizeFHIRJSONValue(decoded).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected JSON object at root")
	}
	return m, nil
}

func normalizeFHIRJSONValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			if jn, isNum := elem.(json.Number); isNum {
				rawText := jn.String()
				fv, err := jn.Float64()
				if err == nil {
					out[k] = fv
					if strings.ContainsAny(rawText, ".eE") && !strings.HasPrefix(k, "_") {
						metaKey := "_" + k
						pm, okPM := val[metaKey].(map[string]any)
						var newPM map[string]any
						if okPM {
							if normPM, okN := normalizeFHIRJSONValue(pm).(map[string]any); okN {
								newPM = normPM
							}
						}
						if newPM == nil {
							newPM = map[string]any{}
						}
						newPM["_decimalText"] = rawText
						out[metaKey] = newPM
					}
					continue
				}
			}
			if strings.HasPrefix(k, "_") {
				if existing, already := out[k].(map[string]any); already {
					if normPM, okN := normalizeFHIRJSONValue(elem).(map[string]any); okN {
						for mk, mv := range normPM {
							if _, exists := existing[mk]; !exists {
								existing[mk] = mv
							}
						}
					}
					continue
				}
			}
			out[k] = normalizeFHIRJSONValue(elem)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			if jn, isNum := elem.(json.Number); isNum {
				if fv, err := jn.Float64(); err == nil {
					out[i] = fv
					continue
				}
			}
			out[i] = normalizeFHIRJSONValue(elem)
		}
		return out
	default:
		return v
	}
}

// EvalFHIRPathPredicate evaluates a FHIRPath R4 expression as a boolean predicate
// using FHIRPath Singleton Evaluation of Collections (§6.1):
// empty -> false, single boolean -> value, single non-boolean -> true, >1 items -> error.
func EvalFHIRPathPredicate(root map[string]any, focus []any, expr string) (bool, error) {
	vals, err := EvalFHIRPathTypedWithFocus(root, focus, expr)
	if err != nil {
		return false, err
	}
	if len(vals) == 0 {
		return false, nil
	}
	if len(vals) > 1 {
		return false, fmt.Errorf("predicate expression returned %d items (singleton expected)", len(vals))
	}
	if b, ok := vals[0].Value.(bool); ok {
		return b, nil
	}
	return true, nil
}

// EvalFHIRPathTyped evaluates a FHIRPath R4 expression and returns typed results
// (preserving primitive choice types, temporal types, Quantities, and exact decimal scale).
func EvalFHIRPathTyped(root map[string]any, expr string) ([]FHIRPathValue, error) {
	return EvalFHIRPathTypedWithFocus(root, nil, expr)
}

// EvalFHIRPathTypedWithContextExpr evaluates contextExpr (if non-empty) against root to obtain
// the initial typed focus collection, and then evaluates expr against that focus.
func EvalFHIRPathTypedWithContextExpr(root map[string]any, contextExpr, expr string) ([]FHIRPathValue, error) {
	if strings.TrimSpace(contextExpr) == "" {
		return EvalFHIRPathTypedWithFocus(root, nil, expr)
	}
	cleanedCtx, err := validateAndCleanFHIRPath(contextExpr)
	if err != nil {
		return nil, err
	}
	if root == nil {
		root = map[string]any{}
	}
	var ctxExecErr error
	baseCtx := fhirPathContext{root: root, thisItem: root, index: 0, total: 1, execErr: &ctxExecErr}
	focus := evalFHIRPathExpr([]any{root}, baseCtx, cleanedCtx)
	if ctxExecErr != nil {
		return nil, ctxExecErr
	}
	if len(focus) == 0 {
		cleaned, err := validateAndCleanFHIRPath(expr)
		if err != nil {
			return nil, err
		}
		_ = cleaned
		return nil, nil
	}
	return EvalFHIRPathTypedWithFocus(root, focus, expr)
}

// EvalFHIRPathTypedWithFocus evaluates a FHIRPath R4 expression with an optional explicit focus collection.
func EvalFHIRPathTypedWithFocus(root map[string]any, focus []any, expr string) ([]FHIRPathValue, error) {
	cleaned, err := validateAndCleanFHIRPath(expr)
	if err != nil {
		return nil, err
	}
	if root == nil {
		root = map[string]any{}
	}
	startInput := focus
	var thisItem any = root
	if len(startInput) == 0 {
		startInput = []any{root}
	} else {
		thisItem = startInput[0]
	}
	var execErr error
	ctx := fhirPathContext{
		root:     root,
		thisItem: thisItem,
		index:    0,
		total:    len(startInput),
		execErr:  &execErr,
	}
	raw := evalFHIRPathExpr(startInput, ctx, cleaned)
	if execErr != nil {
		return nil, execErr
	}
	var out []FHIRPathValue
	for _, it := range raw {
		if tv, ok := it.(fhirTypedValue); ok {
			u := unwrapFHIRTyped(tv.val)
			if u == nil {
				continue
			}
			ft := normalizeExportedFHIRType(tv.fhirType, u)
			dt := tv.decText
			if ft == "Quantity" {
				if qStr, okQ := formatQuantityString(it); okQ && dt == "" {
					dt = qStr
				}
			}
			out = append(out, FHIRPathValue{
				Value:    u,
				FHIRType: ft,
				DecText:  dt,
			})
			continue
		}
		if it == nil {
			continue
		}
		out = append(out, FHIRPathValue{
			Value:    it,
			FHIRType: inferGoValueFHIRType(it),
		})
	}
	return out, nil
}

// evalFHIRPath evaluates a full HL7 FHIRPath R4 expression against a root FHIR resource map.
func evalFHIRPath(root map[string]any, expr string) []any {
	cleaned, err := validateAndCleanFHIRPath(expr)
	if err != nil || cleaned == "" || root == nil {
		return nil
	}
	ctx := fhirPathContext{
		root:     root,
		thisItem: root,
		index:    0,
		total:    1,
	}
	return unwrapFHIRSlice(evalFHIRPathExpr([]any{root}, ctx, cleaned))
}

func evalFHIRPathExpr(input []any, ctx fhirPathContext, expr string) []any {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	if hasOuterParens(expr) {
		return evalFHIRPathExpr(input, ctx, expr[1:len(expr)-1])
	}

	// 1. implies (lowest precedence)
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(expr, []string{"implies"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		lBool, lHas := fhirPathSingletonBool(lVals)
		if lHas && !lBool {
			return []any{true}
		}
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		rBool, rHas := fhirPathSingletonBool(rVals)
		if lHas {
			if rHas {
				return []any{rBool}
			}
			return nil
		}
		if rHas && rBool {
			return []any{true}
		}
		return nil
	}

	// 2. or, xor (three-valued logic per FHIRPath R4 §6.5)
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(expr, []string{"or", "xor"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		lBool, lHas := fhirPathSingletonBool(lVals)
		if op == "or" && lHas && lBool {
			return []any{true}
		}
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		rBool, rHas := fhirPathSingletonBool(rVals)
		if op == "or" {
			if (lHas && lBool) || (rHas && rBool) {
				return []any{true}
			}
			if lHas && rHas && !lBool && !rBool {
				return []any{false}
			}
			return nil
		}
		if lHas && rHas {
			return []any{lBool != rBool}
		}
		return nil
	}

	// 3. and (three-valued logic per FHIRPath R4 §6.5)
	if lhs, _, rhs, ok := splitTopLevelKeywordOp(expr, []string{"and"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		lBool, lHas := fhirPathSingletonBool(lVals)
		if lHas && !lBool {
			return []any{false}
		}
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		rBool, rHas := fhirPathSingletonBool(rVals)
		if (lHas && !lBool) || (rHas && !rBool) {
			return []any{false}
		}
		if lHas && rHas && lBool && rBool {
			return []any{true}
		}
		return nil
	}

	// 4. Membership: in, contains
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(expr, []string{"in", "contains"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		if op == "in" {
			if len(lVals) != 1 {
				return nil
			}
			if len(rVals) == 0 {
				return []any{false}
			}
			for _, rv := range rVals {
				if eq, okEq := fhirPathEqualTri(lVals[0], rv); okEq && eq {
					return []any{true}
				}
			}
			return []any{false}
		}
		if len(rVals) != 1 {
			return nil
		}
		if len(lVals) == 0 {
			return []any{false}
		}
		for _, lv := range lVals {
			if eq, okEq := fhirPathEqualTri(lv, rVals[0]); okEq && eq {
				return []any{true}
			}
		}
		return []any{false}
	}

	// 5. Equality / Equivalence: !=, !~, =, ~ (looser than <, <=, >, >= per FHIRPath R4 §6.1)
	if lhs, op, rhs, ok := splitTopLevelSymbolOp(expr, []string{"!=", "!~", "=", "~"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		return evalFHIRPathComparison(ctx, lVals, op, rVals)
	}

	// 6. Ordering Comparison: >=, <=, >, <
	if lhs, op, rhs, ok := splitTopLevelSymbolOp(expr, []string{">=", "<=", ">", "<"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		return evalFHIRPathComparison(ctx, lVals, op, rVals)
	}

	// 7. Union operator: |
	if lhs, _, rhs, ok := splitTopLevelSymbolOp(expr, []string{"|"}); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		return fhirPathDistinct(append(append([]any{}, lVals...), rVals...))
	}

	// 8. Type operators: is, as (tighter than |, looser than +/-/& per FHIRPath R4 §6.1)
	if lhs, op, rhs, ok := splitTopLevelKeywordOp(expr, []string{"is", "as"}); ok {
		typeSpec := cleanTypeSpecifier(rhs)
		if !isKnownFHIRPathTypeName(typeSpec) {
			ctx.setExecErr(fmt.Sprintf("unknown type specifier %q in %q operator", typeSpec, op))
			return nil
		}
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		if len(lVals) > 1 {
			ctx.setExecErr(fmt.Sprintf("%q operator requires singleton input collection", op))
			return nil
		}
		if op == "is" {
			if len(lVals) == 0 {
				return nil
			}
			return []any{fhirPathMatchesType(lVals[0], typeSpec)}
		}
		if len(lVals) == 1 && fhirPathMatchesExactOrResourceType(lVals[0], typeSpec) {
			return lVals
		}
		return nil
	}

	// 9. Additive operators: +, -, &
	if lhs, op, rhs, ok := splitTopLevelAdditiveOp(expr); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		return evalFHIRPathAdditive(ctx, lVals, op, rVals)
	}

	// 10. Multiplicative operators: *, /, div, mod
	if lhs, op, rhs, ok := splitTopLevelMultiplicativeOp(expr); ok {
		lVals := evalFHIRPathExpr(input, ctx, lhs)
		rVals := evalFHIRPathExpr(input, ctx, rhs)
		return evalFHIRPathMultiplicative(lVals, op, rVals)
	}

	// 11. Unary - / +
	if strings.HasPrefix(expr, "-") && len(expr) > 1 {
		sub := evalFHIRPathExpr(input, ctx, expr[1:])
		if len(sub) > 1 {
			ctx.setExecErr("unary '-' requires a singleton numeric operand")
			return nil
		}
		if len(sub) == 1 {
			res := negateFHIRPathValue(sub[0])
			if res == nil {
				ctx.setExecErr("unary '-' is not valid for non-numeric operand")
			}
			return res
		}
		return nil
	}
	if strings.HasPrefix(expr, "+") && len(expr) > 1 {
		sub := evalFHIRPathExpr(input, ctx, expr[1:])
		if len(sub) > 1 {
			ctx.setExecErr("unary '+' requires a singleton numeric operand")
			return nil
		}
		if len(sub) == 1 {
			if _, okF := toFloat(sub[0]); !okF {
				if _, okQ := extractQuantityInfo(sub[0]); !okQ {
					ctx.setExecErr("unary '+' is not valid for non-numeric operand")
					return nil
				}
			}
			return sub
		}
		return nil
	}

	// 12. Path / Function / Literal chain
	return evalFHIRPathChain(input, ctx, expr)
}
