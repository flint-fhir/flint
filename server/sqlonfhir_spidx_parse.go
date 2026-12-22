package server

import (
	"strconv"
	"strings"
)

func negateComparisonOp(op string) string {
	switch strings.TrimSpace(op) {
	case "=":
		return "<>"
	case "!=", "<>":
		return "="
	case ">":
		return "<="
	case ">=":
		return "<"
	case "<":
		return ">="
	case "<=":
		return ">"
	default:
		return "<>"
	}
}

func splitTopLevelBooleanWord(expr, keyword string) []string {
	kw := " " + strings.ToLower(keyword) + " "
	lower := strings.ToLower(expr)
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && i+len(kw) <= len(expr) && lower[i:i+len(kw)] == kw {
			part := strings.TrimSpace(expr[start:i])
			if part != "" {
				out = append(out, part)
			}
			i += len(kw) - 1
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil
	}
	if tail := strings.TrimSpace(expr[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func parseViewWhereComparison(expr string) (lhs, op, rhs string, ok bool) {
	if len(splitTopLevelBooleanWord(expr, "or")) > 1 || len(splitTopLevelBooleanWord(expr, "and")) > 1 || len(splitTopLevelBooleanWord(expr, "xor")) > 1 || len(splitTopLevelBooleanWord(expr, "implies")) > 1 || len(splitTopLevelBooleanWord(expr, "in")) > 1 || strings.HasSuffix(strings.TrimSpace(expr), ".not()") {
		return "", "", "", false
	}
	inQuote := false
	parenDepth := 0
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth > 0 {
			continue
		}
		if i+2 <= len(expr) {
			two := expr[i : i+2]
			if two == ">=" || two == "<=" || two == "!=" || two == "<>" || two == "!~" {
				return strings.TrimSpace(expr[:i]), two, strings.TrimSpace(expr[i+2:]), true
			}
		}
		if ch == '=' || ch == '>' || ch == '<' || ch == '~' {
			return strings.TrimSpace(expr[:i]), string(ch), strings.TrimSpace(expr[i+1:]), true
		}
	}
	return "", "", "", false
}

func parseTopLevelInOp(expr string) (lhs string, values []string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	parts := splitTopLevelBooleanWord(s, "in")
	if len(parts) != 2 {
		return "", nil, false
	}
	lhs = strings.TrimSpace(parts[0])
	rhs := stripOuterParens(strings.TrimSpace(parts[1]))
	if lhs == "" || rhs == "" {
		return "", nil, false
	}
	inQuote := false
	start := 0
	for i := 0; i < len(rhs); i++ {
		ch := rhs[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '|' || ch == ',') {
			tok := strings.Trim(strings.TrimSpace(rhs[start:i]), "'\"")
			if tok != "" {
				values = append(values, tok)
			}
			start = i + 1
		}
	}
	if tail := strings.Trim(strings.TrimSpace(rhs[start:]), "'\""); tail != "" {
		values = append(values, tail)
	}
	if len(values) == 0 {
		return "", nil, false
	}
	return lhs, values, true
}

func parseTopLevelContainsOp(expr string) (rhs string, values []string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	parts := splitTopLevelBooleanWord(s, "contains")
	if len(parts) != 2 {
		return "", nil, false
	}
	rawLHS := strings.TrimSpace(parts[0])
	rhs = strings.TrimSpace(parts[1])
	if rawLHS == "" || rhs == "" {
		return "", nil, false
	}
	if !strings.HasPrefix(rawLHS, "(") && !strings.HasPrefix(rawLHS, "'") && !strings.Contains(rawLHS, "|") {
		return "", nil, false
	}
	lhs := stripOuterParens(rawLHS)
	inQuote := false
	start := 0
	for i := 0; i < len(lhs); i++ {
		ch := lhs[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '|' || ch == ',') {
			tok := strings.Trim(strings.TrimSpace(lhs[start:i]), "'\"")
			if tok != "" {
				values = append(values, tok)
			}
			start = i + 1
		}
	}
	if tail := strings.Trim(strings.TrimSpace(lhs[start:]), "'\""); tail != "" {
		values = append(values, tail)
	}
	if len(values) == 0 {
		return "", nil, false
	}
	return rhs, values, true
}

func parseTrailingSubscriptIndex(expr string) (basePath string, idx int, ok bool) {
	s := strings.TrimSpace(expr)
	if !strings.HasSuffix(s, "]") {
		return "", 0, false
	}
	openIdx := strings.LastIndexByte(s, '[')
	if openIdx <= 0 {
		return "", 0, false
	}
	basePath = strings.TrimSpace(s[:openIdx])
	idxStr := strings.TrimSpace(s[openIdx+1 : len(s)-1])
	if basePath == "" || idxStr == "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(idxStr)
	if err != nil || n < 0 {
		return "", 0, false
	}
	return basePath, n, true
}

func normalizeFHIRPathToSearchParam(path string) string {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(path))
	switch {
	case strings.HasPrefix(p, "clinicalStatus"):
		return "clinical-status"
	case strings.HasPrefix(p, "verificationStatus"):
		return "verification-status"
	case strings.HasPrefix(p, "valueCodeableConcept"):
		return "value-concept"
	case strings.HasPrefix(p, "valueQuantity") || strings.HasPrefix(p, "component.valueQuantity"):
		return "value-quantity"
	case strings.HasPrefix(p, "valueString"):
		return "value-string"
	case strings.HasPrefix(p, "deceased"):
		return "deceased"
	case strings.HasPrefix(p, "name.family"):
		return "family"
	case strings.HasPrefix(p, "name.given"):
		return "given"
	default:
		if dot := strings.IndexByte(p, '.'); dot != -1 {
			p = p[:dot]
		}
		return strings.ToLower(strings.ReplaceAll(p, "'", ""))
	}
}

func stripOuterParens(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		inQuote := false
		depth := 0
		matchesOuter := true
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch == '\'' {
				inQuote = !inQuote
				continue
			}
			if inQuote {
				continue
			}
			if ch == '(' {
				depth++
			} else if ch == ')' {
				depth--
				if depth == 0 && i < len(s)-1 {
					matchesOuter = false
					break
				}
			}
		}
		if !matchesOuter || depth != 0 {
			break
		}
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func splitTopLevelConcatOp(expr string) []string {
	s := stripOuterParens(expr)
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && ch == '&' {
			part := strings.TrimSpace(s[start:i])
			if part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func splitTopLevelArithmeticOp(expr string) (lhs, op, rhs string, ok bool) {
	s := stripOuterParens(expr)
	lower := strings.ToLower(s)
	for _, passOps := range [][]string{{" + ", " - "}, {" * ", " / ", " div ", " mod "}} {
		inQuote := false
		parenDepth := 0
		lastIdx := -1
		lastOp := ""
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch == '\'' {
				inQuote = !inQuote
				continue
			}
			if inQuote {
				continue
			}
			if ch == '(' {
				parenDepth++
				continue
			}
			if ch == ')' && parenDepth > 0 {
				parenDepth--
				continue
			}
			if parenDepth == 0 {
				for _, tok := range passOps {
					if i+len(tok) <= len(s) && lower[i:i+len(tok)] == tok {
						lastIdx = i
						lastOp = tok
					}
				}
			}
		}
		if lastIdx != -1 {
			l := strings.TrimSpace(s[:lastIdx])
			r := strings.TrimSpace(s[lastIdx+len(lastOp):])
			if l != "" && r != "" {
				return l, strings.TrimSpace(lastOp), r, true
			}
		}
	}
	return "", "", "", false
}

func isTrailingElemWherePath(p string) bool {
	if idx := strings.LastIndex(p, ".where("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".where(")-1) == len(p)-1 {
		crit := strings.TrimSpace(p[idx+len(".where(") : len(p)-1])
		return strings.Contains(crit, "$this")
	}
	if idx := strings.LastIndex(p, ".select("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".select(")-1) == len(p)-1 {
		crit := strings.TrimSpace(p[idx+len(".select(") : len(p)-1])
		return strings.Contains(crit, "$this")
	}
	return false
}

func parseCollectionCriteriaCall(expr, callPrefix string) (basePath, criteria string, ok bool) {
	s := strings.TrimSpace(expr)
	if !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	idx := strings.LastIndex(s, callPrefix)
	if idx <= 0 {
		return "", "", false
	}
	if findMatchingCloseParen(s, idx+len(callPrefix)-1) != len(s)-1 {
		return "", "", false
	}
	base := strings.TrimSpace(s[:idx])
	crit := strings.TrimSpace(s[idx+len(callPrefix) : len(s)-1])
	if base == "" || crit == "" {
		return "", "", false
	}
	return base, crit, true
}

func parseSystemFilteredTokenPath(expr string) (spName, sysVal, tail string, ok bool) {
	s := strings.TrimSpace(expr)
	idx := strings.Index(s, ".where(")
	if idx <= 0 {
		return "", "", "", false
	}
	prefix := strings.TrimSpace(s[:idx])
	if prefix == "" || prefix == "extension" {
		return "", "", "", false
	}
	openIdx := idx + len(".where(") - 1
	closeIdx := findMatchingCloseParen(s, openIdx)
	if closeIdx == -1 {
		return "", "", "", false
	}
	inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
	lhs, op, rhs, okComp := parseViewWhereComparison(inner)
	if !okComp || lhs != "system" || op != "=" {
		return "", "", "", false
	}
	u := strings.Trim(strings.TrimSpace(rhs), "'\"")
	if u == "" {
		return "", "", "", false
	}
	sp := normalizeFHIRPathToSearchParam(prefix)
	if prefix == "code.coding" || prefix == "coding" {
		sp = "code"
	}
	return sp, u, strings.TrimSpace(s[closeIdx+1:]), true
}

func parseExtensionFilterPath(expr string) (extURL, tail string, ok bool) {
	s := strings.TrimSpace(expr)
	if strings.HasPrefix(s, "extension(") {
		closeIdx := strings.IndexByte(s, ')')
		if closeIdx > len("extension(") {
			u := strings.Trim(strings.TrimSpace(s[len("extension("):closeIdx]), "'\"")
			if u != "" {
				return u, strings.TrimSpace(s[closeIdx+1:]), true
			}
		}
	}
	if strings.HasPrefix(s, "extension.where(") {
		closeIdx := strings.IndexByte(s, ')')
		if closeIdx > len("extension.where(") {
			inner := strings.TrimSpace(s[len("extension.where("):closeIdx])
			if lhs, op, rhs, okComp := parseViewWhereComparison(inner); okComp && lhs == "url" && op == "=" {
				u := strings.Trim(strings.TrimSpace(rhs), "'\"")
				if u != "" {
					return u, strings.TrimSpace(s[closeIdx+1:]), true
				}
			}
		}
	}
	return "", "", false
}

func normalizeExtensionKey(extURL string) string {
	u := strings.TrimSpace(extURL)
	if slash := strings.LastIndexByte(u, '/'); slash != -1 && slash+1 < len(u) {
		u = u[slash+1:]
	}
	return strings.ToLower(strings.ReplaceAll(u, "'", "''"))
}

func parseBoundaryCall(p string) (basePath string, isHigh bool, precArg string, ok bool) {
	for _, spec := range []struct {
		call   string
		isHigh bool
	}{
		{".lowBoundary(", false},
		{".highBoundary(", true},
	} {
		if idx := strings.LastIndex(p, spec.call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(spec.call)-1) == len(p)-1 {
			return strings.TrimSpace(p[:idx]), spec.isHigh, strings.TrimSpace(p[idx+len(spec.call) : len(p)-1]), true
		}
	}
	return "", false, "", false
}

func isTemporalFHIRPath(basePath string) bool {
	lower := strings.ToLower(basePath)
	return strings.Contains(lower, "date") || strings.Contains(lower, "time") || strings.Contains(lower, "effective") || strings.Contains(lower, "issued") || strings.Contains(lower, "authored")
}

func isComputedStringFHIRPath(fieldPath string) bool {
	s := strings.TrimSpace(fieldPath)
	if _, _, okRef := parseReferenceCollectionPath(s); okRef {
		return true
	}
	return strings.HasSuffix(s, ")") || strings.HasSuffix(s, "]") || len(splitTopLevelConcatOp(s)) > 1
}

func decimalBoundaryHalfStep(precArg string) string {
	prec := 2
	if precArg != "" {
		if n, err := strconv.Atoi(precArg); err == nil && n >= 0 && n <= 8 {
			prec = n
		}
	}
	if prec == 0 {
		return "0.5"
	}
	return "0." + strings.Repeat("0", prec) + "5"
}
