package server

import (
	"fmt"
	"strings"
)

func findMatchingCloseParen(s string, openIdx int) int {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '(' {
		return -1
	}
	inQuote := false
	depth := 0
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func stripDiagnosticFHIRPathCalls(s string) string {
	for _, diagCall := range []string{".trace(", ".check(", ".defineVariable("} {
		for {
			idx := strings.Index(s, diagCall)
			if idx == -1 {
				break
			}
			openIdx := idx + len(diagCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			s = s[:idx] + s[closeIdx+1:]
		}
	}
	return s
}

func normalizePolymorphicFHIRPath(expr string) string {
	s := expr
	if stripped, ok := stripRootResourceEnvPrefix(s); ok {
		s = stripped
	}
	s = strings.ReplaceAll(s, "%resource.", "")
	s = strings.ReplaceAll(s, "%rootResource.", "")
	s = strings.ReplaceAll(s, "%context.", "")
	s = strings.ReplaceAll(s, ".children()", "")
	s = strings.ReplaceAll(s, ".descendants()", "")
	s = strings.TrimPrefix(s, "children().")
	s = strings.TrimPrefix(s, "descendants().")
	for strings.HasPrefix(s, "repeat(") {
		closeIdx := findMatchingCloseParen(s, len("repeat(")-1)
		if closeIdx == -1 {
			break
		}
		inner := strings.TrimPrefix(strings.TrimSpace(s[len("repeat("):closeIdx]), "$this.")
		tail := s[closeIdx+1:]
		if inner == "" || inner == "$this" {
			s = strings.TrimPrefix(tail, ".")
		} else {
			s = inner + tail
		}
	}
	for _, diagCall := range []string{".trace(", ".check(", ".defineVariable("} {
		for {
			idx := strings.Index(s, diagCall)
			if idx == -1 {
				break
			}
			openIdx := idx + len(diagCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			s = s[:idx] + s[closeIdx+1:]
		}
	}
	for _, unwrapCall := range []string{".select(", ".repeat("} {
		selectFrom := 0
		for selectFrom < len(s) {
			relIdx := strings.Index(s[selectFrom:], unwrapCall)
			if relIdx == -1 {
				break
			}
			idx := selectFrom + relIdx
			openIdx := idx + len(unwrapCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
			lowerInner := strings.ToLower(inner)
			_, _, _, hasArith := splitTopLevelArithmeticOp(inner)
			if _, _, _, hasComp := parseViewWhereComparison(inner); hasComp || hasArith || len(splitTopLevelConcatOp(inner)) > 1 || strings.HasPrefix(lowerInner, "iif(") || strings.HasPrefix(lowerInner, "coalesce(") || strings.Contains(s[:idx], ".split(") || strings.Contains(s[:idx], ".toChars()") {
				selectFrom = closeIdx + 1
				continue
			}
			inner = strings.TrimPrefix(inner, "$this.")
			if inner == "" || inner == "$this" {
				s = s[:idx] + s[closeIdx+1:]
			} else {
				s = s[:idx] + "." + inner + s[closeIdx+1:]
			}
		}
	}
	for _, spec := range []struct {
		call   string
		isPred bool
	}{
		{".ofType(", false},
		{".as(", false},
		{".is(", true},
	} {
		for {
			idx := strings.Index(s, spec.call)
			if idx == -1 {
				break
			}
			rest := s[idx+len(spec.call):]
			closeIdx := strings.IndexByte(rest, ')')
			if closeIdx == -1 {
				break
			}
			typeArg := strings.Trim(strings.TrimSpace(rest[:closeIdx]), "'\"")
			if typeArg == "" {
				break
			}
			capType := strings.ToUpper(typeArg[:1]) + typeArg[1:]
			replacement := capType
			if spec.isPred {
				replacement = capType + ".exists()"
			}
			s = s[:idx] + replacement + rest[closeIdx+1:]
		}
	}
	searchFrom := 0
	for searchFrom < len(s) {
		relIdx := strings.Index(s[searchFrom:], ".where(")
		if relIdx == -1 {
			break
		}
		idx := searchFrom + relIdx
		prefix := strings.TrimSpace(s[:idx])
		openIdx := idx + len(".where(") - 1
		closeIdx := findMatchingCloseParen(s, openIdx)
		if closeIdx == -1 {
			break
		}
		inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
		tail := strings.TrimSpace(s[closeIdx+1:])
		lhs, op, _, okComp := parseViewWhereComparison(inner)
		if prefix == "extension" || (okComp && lhs == "system" && op == "=") || strings.Contains(inner, "$this") {
			searchFrom = closeIdx + 1
			continue
		}
		if tail == ".exists()" {
			s = prefix + ".exists(" + inner + ")"
			break
		}
		if strings.HasPrefix(tail, ".") && tail != ".empty()" {
			s = prefix + tail
			continue
		}
		searchFrom = closeIdx + 1
	}
	s = normalizeSplitCharsPipeUnion(s)
	if strings.HasPrefix(s, "(") {
		if closeIdx := findMatchingCloseParen(s, 0); closeIdx != -1 {
			inner := s[1:closeIdx]
			tail := s[closeIdx+1:]
			if l, r, okUnion := splitTopLevelPipeUnion(inner); okUnion {
				s = fmt.Sprintf("%s.union(%s)%s", l, r, tail)
			}
		}
	}
	if l, r, okUnion := splitTopLevelPipeUnion(s); okUnion {
		s = fmt.Sprintf("%s.union(%s)", l, r)
	}
	return s
}

func splitTopLevelPipeUnion(expr string) (lhs, rhs string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	if len(splitTopLevelBooleanWord(s, "in")) > 1 || len(splitTopLevelBooleanWord(s, "contains")) > 1 {
		return "", "", false
	}
	inQuote := false
	parenDepth := 0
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
		if parenDepth == 0 && ch == '|' {
			l := strings.TrimSpace(s[:i])
			r := strings.TrimSpace(s[i+1:])
			if l != "" && r != "" && !strings.HasPrefix(l, "'") && !strings.HasPrefix(r, "'") {
				return l, r, true
			}
		}
	}
	return "", "", false
}
