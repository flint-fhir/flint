package server

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func hasOuterParens(expr string) bool {
	if len(expr) < 2 || expr[0] != '(' || expr[len(expr)-1] != ')' {
		return false
	}
	depth := 0
	inQuote := byte(0)
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i < len(expr)-1 {
				return false
			}
		}
	}
	return depth == 0
}

func isWordBoundaryChar(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '(' || b == ')' || b == '[' || b == ']' || b == '\'' || b == '"' || b == '`'
}

func splitTopLevelKeywordOp(expr string, keywords []string) (string, string, string, bool) {
	depth := 0
	inQuote := byte(0)
	lastPos := -1
	lastKW := ""

	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && i > 0 {
				for _, kw := range keywords {
					if i+len(kw) < len(expr) && strings.EqualFold(expr[i:i+len(kw)], kw) {
						prev := expr[i-1]
						next := expr[i+len(kw)]
						prevSpace := prev == ' ' || prev == '\t' || prev == '\n' || prev == '\r' || prev == ')'
						nextSpace := next == ' ' || next == '\t' || next == '\n' || next == '\r' || (next == '(' && kw != "contains" && kw != "in")
						if prevSpace && nextSpace && isWordBoundaryChar(prev) && isWordBoundaryChar(next) {
							trimmedLeft := strings.TrimSpace(expr[:i])
							if trimmedLeft != "" && !strings.HasSuffix(trimmedLeft, ".") {
								lastPos = i
								lastKW = strings.ToLower(kw)
							}
						}
					}
				}
			}
		}
	}
	if lastPos != -1 {
		return strings.TrimSpace(expr[:lastPos]), lastKW, strings.TrimSpace(expr[lastPos+len(lastKW):]), true
	}
	return "", "", "", false
}

func splitTopLevelSymbolOp(expr string, ops []string) (string, string, string, bool) {
	depth := 0
	inQuote := byte(0)
	lastPos := -1
	lastOp := ""

	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && i > 0 {
				if (ch == '=' || ch == '~') && (expr[i-1] == '!' || expr[i-1] == '<' || expr[i-1] == '>') {
					continue
				}
				if (ch == '<' || ch == '>') && i+1 < len(expr) && expr[i+1] == '=' {
					matched := false
					for _, op := range ops {
						if op == expr[i:i+2] {
							matched = true
							break
						}
					}
					if !matched {
						i++
						continue
					}
				}
				for _, op := range ops {
					if strings.HasPrefix(expr[i:], op) {
						lhs := strings.TrimSpace(expr[:i])
						rhs := strings.TrimSpace(expr[i+len(op):])
						if lhs != "" && rhs != "" {
							lastPos = i
							lastOp = op
							i += len(op) - 1
							break
						}
					}
				}
			}
		}
	}
	if lastPos != -1 {
		return strings.TrimSpace(expr[:lastPos]), lastOp, strings.TrimSpace(expr[lastPos+len(lastOp):]), true
	}
	return "", "", "", false
}

func isOperatorTrailing(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	last := s[len(s)-1]
	switch last {
	case '=', '!', '<', '>', '+', '-', '*', '/', '&', '|', '(', '[', ',', '~':
		return true
	}
	lower := strings.ToLower(s)
	for _, kw := range []string{" and", " or", " xor", " implies", " div", " mod", " in", " contains", " is", " as"} {
		if strings.HasSuffix(lower, kw) {
			return true
		}
	}
	return false
}

func isInsideAtTemporalLiteral(expr string, pos int) bool {
	if pos <= 0 || pos+1 >= len(expr) {
		return false
	}
	if expr[pos+1] < '0' || expr[pos+1] > '9' {
		return false
	}
	j := pos - 1
	for j >= 0 {
		b := expr[j]
		if (b >= '0' && b <= '9') || b == 'T' || b == ':' || b == '.' || b == '-' {
			j--
			continue
		}
		break
	}
	return j >= 0 && expr[j] == '@'
}

func splitTopLevelAdditiveOp(expr string) (string, string, string, bool) {
	depth := 0
	inQuote := byte(0)
	lastPos := -1
	lastOp := ""

	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '+', '-', '&':
			if depth == 0 && i > 0 && i < len(expr)-1 {
				lhs := expr[:i]
				rhs := strings.TrimSpace(expr[i+1:])
				if rhs == "" || isOperatorTrailing(lhs) {
					continue
				}
				if (ch == '+' || ch == '-') && isInsideAtTemporalLiteral(expr, i) {
					continue
				}
				lastPos = i
				lastOp = string(ch)
			}
		}
	}
	if lastPos != -1 {
		return strings.TrimSpace(expr[:lastPos]), lastOp, strings.TrimSpace(expr[lastPos+1:]), true
	}
	return "", "", "", false
}

func splitTopLevelMultiplicativeOp(expr string) (string, string, string, bool) {
	depth := 0
	inQuote := byte(0)
	lastPos := -1
	lastOp := ""

	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '*', '/':
			if depth == 0 && i > 0 && i < len(expr)-1 {
				lhs := expr[:i]
				rhs := strings.TrimSpace(expr[i+1:])
				if rhs != "" && !isOperatorTrailing(lhs) {
					lastPos = i
					lastOp = string(ch)
				}
			}
		default:
			if depth == 0 && i > 0 {
				for _, kw := range []string{"div", "mod"} {
					if i+len(kw) < len(expr) && strings.EqualFold(expr[i:i+len(kw)], kw) {
						prev := expr[i-1]
						next := expr[i+len(kw)]
						if (prev == ' ' || prev == '\t' || prev == '\n' || prev == '\r' || prev == ')') &&
							(next == ' ' || next == '\t' || next == '\n' || next == '\r' || next == '(') {
							trimmedLeft := strings.TrimSpace(expr[:i])
							if trimmedLeft != "" && !strings.HasSuffix(trimmedLeft, ".") {
								lastPos = i
								lastOp = strings.ToLower(kw)
							}
						}
					}
				}
			}
		}
	}
	if lastPos != -1 {
		return strings.TrimSpace(expr[:lastPos]), lastOp, strings.TrimSpace(expr[lastPos+len(lastOp):]), true
	}
	return "", "", "", false
}

func evalFHIRPathChain(input []any, ctx fhirPathContext, expr string) []any {
	segs := splitFHIRPathSegments(expr)
	if len(segs) == 0 {
		return nil
	}

	current := input
	for idx, rawSeg := range segs {
		baseSeg, indexExprs := splitSegmentIndexers(rawSeg)
		if idx == 0 {
			if litVals, isLit := evalFHIRPathPrimaryLiteral(baseSeg, input, ctx); isLit {
				current = litVals
				for _, ie := range indexExprs {
					current = applyFHIRPathIndexer(current, input, ctx, ie)
				}
				continue
			}
			unwrappedFirst := unwrapBacktickIdent(baseSeg)
			if rt, _ := ctx.root["resourceType"].(string); rt != "" && unwrappedFirst == rt {
				for _, ie := range indexExprs {
					current = applyFHIRPathIndexer(current, input, ctx, ie)
				}
				continue
			}
		}

		if baseSeg != "" {
			current = evalFHIRPathStep(current, input, ctx, baseSeg)
		}
		for _, ie := range indexExprs {
			current = applyFHIRPathIndexer(current, input, ctx, ie)
		}
	}
	return current
}

func splitSegmentIndexers(seg string) (string, []string) {
	seg = strings.TrimSpace(seg)
	depthParens := 0
	inQuote := byte(0)
	bracketStart := -1
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(seg, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(':
			depthParens++
		case ')':
			if depthParens > 0 {
				depthParens--
			}
		case '[':
			if depthParens == 0 {
				bracketStart = i
				goto foundBracket
			}
		}
	}
foundBracket:
	if bracketStart == -1 {
		return seg, nil
	}
	base := strings.TrimSpace(seg[:bracketStart])
	rest := seg[bracketStart:]
	var idxExprs []string
	for len(rest) > 0 {
		rest = strings.TrimSpace(rest)
		if !strings.HasPrefix(rest, "[") {
			break
		}
		d := 0
		q := byte(0)
		endIdx := -1
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			if q != 0 {
				if c == q && !isEscapedAt(rest, i) {
					q = 0
				}
				continue
			}
			if c == '\'' || c == '"' || c == '`' {
				q = c
				continue
			}
			if c == '[' {
				d++
			} else if c == ']' {
				d--
				if d == 0 {
					endIdx = i
					break
				}
			}
		}
		if endIdx == -1 {
			break
		}
		idxExprs = append(idxExprs, strings.TrimSpace(rest[1:endIdx]))
		rest = rest[endIdx+1:]
	}
	return base, idxExprs
}

func applyFHIRPathIndexer(current []any, scopeInput []any, ctx fhirPathContext, idxExpr string) []any {
	idxVals := evalFHIRPathExpr(scopeInput, ctx, idxExpr)
	if len(idxVals) != 1 {
		return nil
	}
	idx, ok := toInt(idxVals[0])
	if !ok || idx < 0 || idx >= len(current) {
		return nil
	}
	return []any{current[idx]}
}

var reValidTimeLiteral = regexp.MustCompile(`^T\d{2}(:\d{2}(:\d{2}(\.\d+)?)?)?$`)

func evalFHIRPathPrimaryLiteral(seg string, input []any, ctx fhirPathContext) ([]any, bool) {
	seg = strings.TrimSpace(seg)
	if seg == "{}" || strings.EqualFold(seg, "null") {
		return nil, true
	}
	if hasOuterParens(seg) {
		return evalFHIRPathExpr(input, ctx, seg[1:len(seg)-1]), true
	}
	if seg == "true" {
		return []any{true}, true
	}
	if seg == "false" {
		return []any{false}, true
	}
	if (strings.HasPrefix(seg, "'") && strings.HasSuffix(seg, "'")) ||
		(strings.HasPrefix(seg, "\"") && strings.HasSuffix(seg, "\"")) {
		if len(seg) >= 2 {
			unquoted, err := unescapeFHIRPathString(seg[1 : len(seg)-1])
			if err != nil {
				return nil, true
			}
			return []any{unquoted}, true
		}
	}
	if strings.HasPrefix(seg, "@") && len(seg) > 1 {
		body := strings.TrimPrefix(seg, "@")
		if strings.HasPrefix(body, "T") {
			if !reValidTimeLiteral.MatchString(body) {
				ctx.setExecErr(fmt.Sprintf("invalid FHIRPath Time literal %q (timezone offset not allowed on Time)", seg))
				return nil, true
			}
			tStr := strings.TrimPrefix(body, "T")
			return []any{fhirTypedValue{val: tStr, fhirType: "System.Time", decText: body}}, true
		}
		if strings.Contains(body, "T") {
			norm := strings.TrimSuffix(body, "T")
			return []any{fhirTypedValue{val: norm, fhirType: "System.DateTime", decText: body}}, true
		}
		return []any{fhirTypedValue{val: body, fhirType: "System.Date", decText: body}}, true
	}
	switch seg {
	case "$this":
		if ctx.thisItem != nil {
			return []any{ctx.thisItem}, true
		}
		return input, true
	case "$index":
		return []any{ctx.index}, true
	case "$total":
		if ctx.hasAggTotal {
			return ctx.aggTotal, true
		}
		return []any{ctx.total}, true
	case "%resource", "%rootResource", "%context":
		if ctx.root != nil {
			return []any{ctx.root}, true
		}
		return nil, true
	case "%rowIndex":
		return []any{ctx.rowIndex}, true
	case "%ucum":
		return []any{"http://unitsofmeasure.org"}, true
	case "%sct":
		return []any{"http://snomed.info/sct"}, true
	case "%loinc":
		return []any{"http://loinc.org"}, true
	}
	if strings.HasPrefix(seg, "%") && len(seg) > 1 {
		envName := unwrapBacktickIdent(seg[1:])
		if strings.HasPrefix(envName, "vs-") {
			return []any{"http://hl7.org/fhir/ValueSet/" + strings.TrimPrefix(envName, "vs-")}, true
		}
		if strings.HasPrefix(envName, "ext-") {
			return []any{"http://hl7.org/fhir/StructureDefinition/" + strings.TrimPrefix(envName, "ext-")}, true
		}
	}
	if qv, okQ := parseQuantityLiteral(seg); okQ {
		return []any{qv}, true
	}
	if !strings.ContainsAny(seg, ".eE ") {
		if iv, err := strconv.ParseInt(seg, 10, 64); err == nil {
			return []any{int(iv)}, true
		}
	}
	if strings.Contains(seg, ".") && !strings.ContainsAny(seg, " \t'") {
		if fv, err := strconv.ParseFloat(seg, 64); err == nil {
			return []any{fhirTypedValue{val: fv, fhirType: "System.Decimal", decText: seg}}, true
		}
	}
	return nil, false
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func parseFunctionCall(seg string) (string, []string, bool) {
	seg = strings.TrimSpace(seg)
	openIdx := strings.IndexByte(seg, '(')
	if openIdx <= 0 || !strings.HasSuffix(seg, ")") {
		return "", nil, false
	}
	fnName := strings.TrimSpace(seg[:openIdx])
	for i := 0; i < len(fnName); i++ {
		if !isIdentChar(fnName[i]) {
			return "", nil, false
		}
	}
	inner := strings.TrimSpace(seg[openIdx+1 : len(seg)-1])
	if inner == "" {
		return fnName, nil, true
	}
	var args []string
	var cur strings.Builder
	depth := 0
	inQuote := byte(0)
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if inQuote != 0 {
			cur.WriteByte(ch)
			if ch == inQuote && !isEscapedAt(inner, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
			cur.WriteByte(ch)
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	args = append(args, strings.TrimSpace(cur.String()))
	return fnName, args, true
}

func evalFHIRPathStep(current []any, scopeInput []any, ctx fhirPathContext, seg string) []any {
	if fnName, args, isFn := parseFunctionCall(seg); isFn {
		return evalFHIRPathFunction(current, scopeInput, ctx, fnName, args)
	}

	field := unwrapBacktickIdent(seg)
	var next []any
	for _, it := range current {
		if tv, isTV := it.(fhirTypedValue); isTV {
			if (field == "extension" || field == "id") && tv.primMeta != nil {
				if mv, ok := tv.primMeta[field]; ok && mv != nil {
					if arr, isArr := mv.([]any); isArr {
						next = append(next, arr...)
					} else if field == "id" {
						next = append(next, fhirTypedValue{val: mv, fhirType: "id"})
					} else {
						next = append(next, mv)
					}
					continue
				}
			}
			if m, okM := tv.val.(map[string]any); okM {
				next = append(next, stepMapField(m, field)...)
			}
			continue
		}
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		next = append(next, stepMapField(m, field)...)
	}
	return next
}
