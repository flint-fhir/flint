package server

import (
	"fmt"
	"strconv"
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

func dorisZeroJSONColumnExpr(fhirPath string, isCore bool) (string, string) {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "{}" || strings.EqualFold(p, "null") {
		return "NULL", "null"
	}
	if strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") {
		return p, "constant"
	}
	if _, err := strconv.ParseFloat(p, 64); err == nil {
		return p, "constant"
	}
	if strings.EqualFold(p, "today()") {
		return "CURRENT_DATE()", "today"
	}
	if strings.EqualFold(p, "now()") {
		return "NOW()", "now"
	}
	if strings.EqualFold(p, "timeofday()") {
		return "CURTIME()", "timeOfDay"
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _ := dorisZeroJSONColumnExpr(cp, isCore)
			exprs = append(exprs, ce)
		}
		return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), "concat"
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, lSrc := dorisZeroJSONColumnExpr(lhsArith, isCore)
		rSQL, _ := dorisZeroJSONColumnExpr(rhsArith, isCore)
		switch opArith {
		case "div":
			return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), lSrc + ".div"
		case "mod":
			return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), lSrc + ".mod"
		default:
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), lSrc + ".arith"
		}
	}
	if strings.HasSuffix(p, ".toDate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDate()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".toDate"
	}
	if strings.HasSuffix(p, ".toDateTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDateTime()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DATETIME)", colExpr), colSrc + ".toDateTime"
	}
	if strings.HasSuffix(p, ".toTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toTime()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS TIME)", colExpr), colSrc + ".toTime"
	}
	if strings.HasSuffix(p, ".hasValue()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".hasValue()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(%s IS NOT NULL AND CAST(%s AS STRING) != '')", colExpr, colExpr), colSrc + ".hasValue"
	}
	if expr, src, ok := tryCompileRootSplitCharsScalarExpr(p, "doris", isCore); ok {
		return expr, src
	}
	if idx := strings.LastIndex(p, ".aggregate("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".aggregate(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".aggregate(") : len(p)-1])
		if len(args) >= 1 {
			aggNoSpace := strings.ReplaceAll(strings.TrimSpace(args[0]), " ", "")
			initVal := "0"
			if len(args) >= 2 {
				initVal = strings.TrimSpace(args[1])
			}
			switch {
			case aggNoSpace == "$total+1" || aggNoSpace == "1+$total":
				cntExpr, cntSrc := dorisZeroJSONColumnExpr(basePath+".count()", isCore)
				if initVal != "0" && initVal != "0.0" {
					return fmt.Sprintf("(%s + %s)", cntExpr, initVal), cntSrc + ".aggregate"
				}
				return cntExpr, cntSrc + ".aggregate"
			case aggNoSpace == "$total+$this" || aggNoSpace == "$this+$total":
				sumExpr, sumSrc := dorisZeroJSONColumnExpr(basePath+".sum()", isCore)
				return fmt.Sprintf("COALESCE(%s, %s)", sumExpr, initVal), sumSrc + ".aggregate"
			case strings.Contains(aggNoSpace, "$this.length()"):
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				return fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), %s)), %s)", collExpr, initVal), strings.TrimSuffix(collSrc, "[]") + ".aggregate"
			default:
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				return fmt.Sprintf("COALESCE(ARRAY_SIZE(%s), %s)", collExpr, initVal), strings.TrimSuffix(collSrc, "[]") + ".aggregate"
			}
		}
	}
	if basePath, isHigh, precArg, okBound := parseBoundaryCall(p); okBound {
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if isTemporalFHIRPath(basePath) {
			if isHigh {
				return fmt.Sprintf("LAST_DAY(CAST(%s AS DATE))", colExpr), colSrc + ".highBoundary"
			}
			return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".lowBoundary"
		}
		halfStep := decimalBoundaryHalfStep(precArg)
		if isHigh {
			return fmt.Sprintf("(%s + %s)", colExpr, halfStep), colSrc + ".highBoundary"
		}
		return fmt.Sprintf("(%s - %s)", colExpr, halfStep), colSrc + ".lowBoundary"
	}
	if strings.HasPrefix(strings.ToLower(p), "iif(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("iif(") : len(p)-1])
		if len(args) >= 2 {
			condSQL := dorisZeroJSONWhereExpr(args[0], isCore)
			if condSQL == "" {
				condSQL, _ = dorisZeroJSONColumnExpr(args[0], isCore)
			}
			trueExpr, _ := dorisZeroJSONColumnExpr(args[1], isCore)
			falseExpr := "NULL"
			if len(args) >= 3 {
				falseExpr, _ = dorisZeroJSONColumnExpr(args[2], isCore)
			}
			return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueExpr, falseExpr), "iif"
		}
	}
	if strings.HasPrefix(strings.ToLower(p), "coalesce(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("coalesce(") : len(p)-1])
		if len(args) > 0 {
			exprs := make([]string, 0, len(args))
			for _, a := range args {
				ce, _ := dorisZeroJSONColumnExpr(a, isCore)
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), "coalesce"
		}
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replaceMatches"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replace"
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("ABS(%s)", colExpr), colSrc + ".abs"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CEIL(%s)", colExpr), colSrc + ".ceiling"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("FLOOR(%s)", colExpr), colSrc + ".floor"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if argStr == "" {
			return fmt.Sprintf("ROUND(%s)", colExpr), colSrc + ".round"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ROUND(%s, %d)", colExpr, prec), colSrc + ".round"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SQRT(%s)", colExpr), colSrc + ".sqrt"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("EXP(%s)", colExpr), colSrc + ".exp"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("LN(%s)", colExpr), colSrc + ".ln"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		baseExpr, _ := dorisZeroJSONColumnExpr(argStr, isCore)
		return fmt.Sprintf("LOG(%s, %s)", baseExpr, colExpr), colSrc + ".log"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		expExpr, _ := dorisZeroJSONColumnExpr(argStr, isCore)
		return fmt.Sprintf("POW(%s, %s)", colExpr, expExpr), colSrc + ".power"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("TRUNCATE(%s, 0)", colExpr), colSrc + ".truncate"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", collExpr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".isDistinct"
	}
	if idx := strings.LastIndex(p, ".subsetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".subsetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".subsetOf(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".subsetOf"
	}
	if idx := strings.LastIndex(p, ".supersetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".supersetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".supersetOf(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", rhsColl, lhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".supersetOf"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
				if len(args) >= 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("SUBSTR(%s, %d, %d)", colExpr, startIdx+1, length), colSrc + ".substring"
					}
				}
				return fmt.Sprintf("SUBSTR(%s, %d)", colExpr, startIdx+1), colSrc + ".substring"
			}
		}
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("TRIM(%s)", colExpr), colSrc + ".trim"
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", collExpr, escapedSep), strings.TrimSuffix(collSrc, "[]") + ".join"
	}
	if strings.HasSuffix(p, ".last()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".last()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, -1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".last"
	}
	if strings.HasSuffix(p, ".single()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".single()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".single"
	}
	if strings.HasSuffix(p, ".first()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".first()")])
		_, _, okRef := parseReferenceCollectionPath(basePath)
		if mods := parseSpidxCollectionModifiers(basePath); okRef || mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) || strings.Contains(basePath, ".split(") || strings.Contains(basePath, ".toChars()") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".first"
		}
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, %d)", collExpr, subIdx+1), strings.TrimSuffix(collSrc, "[]") + fmt.Sprintf("[%d]", subIdx)
	}
	for _, aggSpec := range []struct {
		suffix  string
		dorisFn string
		tag     string
	}{
		{".sum()", "ARRAY_SUM", ".sum"},
		{".avg()", "ARRAY_AVG", ".avg"},
		{".min()", "ARRAY_MIN", ".min"},
		{".max()", "ARRAY_MAX", ".max"},
	} {
		if strings.HasSuffix(p, aggSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(aggSpec.suffix)])
			if mods := parseSpidxCollectionModifiers(basePath); !mods.hasAnyMods() && !isSetOpFHIRPath(mods.basePath) && strings.Contains(basePath, "Quantity") {
				return fmt.Sprintf("%s(ARRAY_MAP(x -> CAST(SPLIT_PART(x, '|', 2) AS DOUBLE), ARRAY_FILTER(x -> x LIKE 'value-quantity=|%%', r.code_tokens)))", aggSpec.dorisFn), "code_tokens[value-quantity]" + aggSpec.tag
			}
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("%s(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s))", aggSpec.dorisFn, collExpr), strings.TrimSuffix(collSrc, "[]") + aggSpec.tag
		}
	}
	if strings.HasSuffix(p, ".count()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".count()")])
		if strings.HasSuffix(basePath, ".tail()") {
			rootPath := strings.TrimSpace(basePath[:len(basePath)-len(".tail()")])
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("GREATEST(ARRAY_SIZE(%s) - 1, 0)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".tail.count"
		}
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SIZE(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".count"
	}
	if strings.HasSuffix(p, ".exists()") {
		return dorisZeroJSONWhereExpr(p, isCore), "exists"
	}
	if strings.HasSuffix(p, ".empty()") {
		return dorisZeroJSONWhereExpr(p, isCore), "empty"
	}
	if strings.HasSuffix(p, ".anyTrue()") {
		return dorisZeroJSONWhereExpr(p, isCore), "anyTrue"
	}
	if strings.HasSuffix(p, ".allTrue()") {
		return dorisZeroJSONWhereExpr(p, isCore), "allTrue"
	}
	if strings.HasSuffix(p, ".anyFalse()") {
		return dorisZeroJSONWhereExpr(p, isCore), "anyFalse"
	}
	if strings.HasSuffix(p, ".allFalse()") {
		return dorisZeroJSONWhereExpr(p, isCore), "allFalse"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		return dorisZeroJSONWhereExpr(p, isCore), "all"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		return dorisZeroJSONWhereExpr(p, isCore), "exists"
	}
	if strings.HasSuffix(p, ".sort()") || strings.HasSuffix(p, ".sortDesc()") || strings.HasSuffix(p, ".distinct()") || strings.HasSuffix(p, ".tail()") || (strings.Contains(p, ".skip(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".take(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".union(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".combine(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".intersect(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".exclude(") && strings.HasSuffix(p, ")")) || isTrailingElemWherePath(p) {
		return dorisZeroJSONCollectionColumnExprWithCore(p, isCore)
	}
	if (strings.Contains(p, ".startsWith(") || strings.Contains(p, ".endsWith(") || strings.Contains(p, ".contains(") || strings.Contains(p, ".matches(") || strings.Contains(p, ".matchesFull(")) && strings.HasSuffix(p, ")") {
		return dorisZeroJSONWhereExpr(p, isCore), "predicate"
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		if extTail == ".exists()" || extTail == ".empty()" {
			return dorisZeroJSONWhereExpr(p, isCore), "extension"
		}
		extKey := normalizeExtensionKey(extURL)
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'ext:%s=|%%', r.code_tokens)), 1)", extKey), "code_tokens[ext:" + extKey + "]"
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		if sysTail == ".exists()" || sysTail == ".empty()" {
			return dorisZeroJSONWhereExpr(p, isCore), "code_tokens[" + spSys + "|" + sysVal + "]"
		}
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE '%s=%s|%%', r.code_tokens)), 1)", spSys, escapedSys), "code_tokens[" + spSys + "|" + sysVal + "]"
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("LOWER(%s)", colExpr), colSrc + ".lower"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("UPPER(%s)", colExpr), colSrc + ".upper"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CHAR_LENGTH(%s)", colExpr), colSrc + ".length"
	}
	if strings.HasSuffix(p, ".toBoolean()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toBoolean()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS BOOLEAN)", colExpr), colSrc + ".toBoolean"
	}
	for _, convSpec := range []struct {
		suffix   string
		castType string
		tag      string
	}{
		{".convertsToBoolean()", "BOOLEAN", ".convertsToBoolean"},
		{".convertsToInteger()", "BIGINT", ".convertsToInteger"},
		{".convertsToDecimal()", "DOUBLE", ".convertsToDecimal"},
		{".convertsToString()", "STRING", ".convertsToString"},
		{".convertsToDate()", "DATE", ".convertsToDate"},
		{".convertsToDateTime()", "DATETIME", ".convertsToDateTime"},
		{".convertsToTime()", "TIME", ".convertsToTime"},
	} {
		if strings.HasSuffix(p, convSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(convSpec.suffix)])
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("(CAST(%s AS %s) IS NOT NULL)", colExpr, convSpec.castType), colSrc + convSpec.tag
		}
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS BIGINT)", colExpr), colSrc + ".toInteger"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DOUBLE)", colExpr), colSrc + ".toDecimal"
	}
	if idx := strings.LastIndex(p, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".convertsToQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(CAST(%s AS DOUBLE) IS NOT NULL)", colExpr), colSrc + ".convertsToQuantity"
	}
	if idx := strings.LastIndex(p, ".toQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".toQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DOUBLE)", colExpr), colSrc + ".toQuantity"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS STRING)", colExpr), colSrc + ".toString"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "hex" {
			return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(hex)"
		}
		return fmt.Sprintf("TO_BASE64(%s)", colExpr), colSrc + ".encode(base64)"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "hex" {
			return fmt.Sprintf("UNHEX(%s)", colExpr), colSrc + ".decode(hex)"
		}
		return fmt.Sprintf("FROM_BASE64(%s)", colExpr), colSrc + ".decode(base64)"
	}
	if strings.HasSuffix(p, ".precision()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".precision()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CHAR_LENGTH(CAST(%s AS STRING))", colExpr), colSrc + ".precision"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\', '\\\\\\\\'), '\"', '\\\\\"')", colExpr), colSrc + ".escape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&', '&amp;'), '<', '&lt;'), '>', '&gt;')", colExpr), colSrc + ".escape(html)"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\\"', '\"'), '\\\\\\\\', '\\\\')", colExpr), colSrc + ".unescape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&gt;', '>'), '&lt;', '<'), '&amp;', '&')", colExpr), colSrc + ".unescape(html)"
	}
	if idx := strings.LastIndex(p, ".comparable("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".comparable(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".comparable"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(LOCATE('%s', %s) - 1)", escapedSub, colExpr), colSrc + ".indexOf"
	}
	if strings.HasSuffix(p, ".not()") || (strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")")) {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "not"
		}
	}
	if len(splitTopLevelBooleanWord(p, "implies")) == 2 || len(splitTopLevelBooleanWord(p, "xor")) == 2 || len(splitTopLevelBooleanWord(p, "or")) > 1 || len(splitTopLevelBooleanWord(p, "and")) > 1 {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "boolean"
		}
	}
	if _, _, okIn := parseTopLevelInOp(p); okIn {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "in"
		}
	}
	if _, _, okContains := parseTopLevelContainsOp(p); okContains {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "contains"
		}
	}
	if _, opComp, _, okComp := parseViewWhereComparison(p); okComp {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "comparison(" + opComp + ")"
		}
	}
	codeCol := "r.primary_code"
	codeSysCol := "r.primary_code_sys"
	qtyCol := "r.primary_quantity"
	unitCodeCol := "r.primary_unit_code"
	unitSysCol := "r.primary_unit_sys"
	dateLowCol := "r.primary_date_low"
	dateHighCol := "r.primary_date_high"
	if isCore {
		codeCol = "r.code"
		codeSysCol = "r.code_system"
		qtyCol = "r.value_quantity"
		unitCodeCol = "r.value_unit_code"
		unitSysCol = "r.value_unit_sys"
		dateLowCol = "r.effective_start"
		dateHighCol = "r.effective_end"
	}

	switch p {
	case "id", "getResourceKey()":
		return "r.res_id", "res_id"
	case "subject.getReferenceKey('Patient')", "subject.getReferenceKey()", "patient.getReferenceKey('Patient')", "patient.getReferenceKey()":
		return "r.patient_id", "patient_id"
	case "encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()", "context.getReferenceKey('Encounter')":
		return "r.encounter_id", "encounter_id"
	case "code.coding.code.first()", "code.coding.code", "code.coding.first().code":
		return codeCol, strings.TrimPrefix(codeCol, "r.")
	case "code.coding.system.first()", "code.coding.system", "code.coding.first().system":
		return codeSysCol, strings.TrimPrefix(codeSysCol, "r.")
	case "valueQuantity.value", "component.valueQuantity.value":
		return qtyCol, strings.TrimPrefix(qtyCol, "r.")
	case "valueQuantity.code", "valueQuantity.unit", "component.valueQuantity.code", "component.valueQuantity.unit":
		return unitCodeCol, strings.TrimPrefix(unitCodeCol, "r.")
	case "valueQuantity.system", "component.valueQuantity.system":
		return unitSysCol, strings.TrimPrefix(unitSysCol, "r.")
	case "valueCodeableConcept.coding.code.first()", "valueCodeableConcept.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'value-concept=|%', r.code_tokens)), 1)", "code_tokens[value-concept]"
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		return dateLowCol, strings.TrimPrefix(dateLowCol, "r.")
	case "effectivePeriod.end", "abatementDateTime":
		return dateHighCol, strings.TrimPrefix(dateHighCol, "r.")
	case "name.family.first()", "name.family", "family":
		return "element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE 'family=%', r.string_tokens)), 1)", "string_tokens[family]"
	case "name.given.first()", "name.given", "given":
		return "element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE 'given=%', r.string_tokens)), 1)", "string_tokens[given]"
	case "gender":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'gender=|%', r.code_tokens)), 1)", "code_tokens[gender]"
	case "status":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'status=|%', r.code_tokens)), 1)", "code_tokens[status]"
	case "active":
		return "array_contains(r.code_tokens, 'active=|true')", "code_tokens[active]"
	case "clinicalStatus.coding.code.first()", "clinicalStatus.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'clinical-status=|%', r.code_tokens)), 1)", "code_tokens[clinical-status]"
	case "verificationStatus.coding.code.first()", "verificationStatus.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'verification-status=|%', r.code_tokens)), 1)", "code_tokens[verification-status]"
	default:
		if _, _, okRef := parseReferenceCollectionPath(p); okRef {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(p)
			return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]")
		}
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE '%s=%%', r.string_tokens)), 1)", sp), "string_tokens[" + sp + "]"
	}
}

func dorisZeroJSONWhereExpr(fhirPath string, isCore bool) string {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[4 : len(p)-1])
		if sub := dorisZeroJSONWhereExpr(inner, isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if strings.HasSuffix(p, ".not()") {
		inner := strings.TrimSpace(p[:len(p)-len(".not()")])
		if sub := dorisZeroJSONWhereExpr(inner, isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if impParts := splitTopLevelBooleanWord(p, "implies"); len(impParts) == 2 {
		lhsSub := dorisZeroJSONWhereExpr(impParts[0], isCore)
		rhsSub := dorisZeroJSONWhereExpr(impParts[1], isCore)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub)
		}
	}
	if orParts := splitTopLevelBooleanWord(p, "or"); len(orParts) > 1 {
		var compiled []string
		for _, part := range orParts {
			if sub := dorisZeroJSONWhereExpr(part, isCore); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return "(" + strings.Join(compiled, " OR ") + ")"
		}
	}
	if xorParts := splitTopLevelBooleanWord(p, "xor"); len(xorParts) == 2 {
		lhsSub := dorisZeroJSONWhereExpr(xorParts[0], isCore)
		rhsSub := dorisZeroJSONWhereExpr(xorParts[1], isCore)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub)
		}
	}
	if andParts := splitTopLevelBooleanWord(p, "and"); len(andParts) > 1 {
		var compiled []string
		for _, part := range andParts {
			if sub := dorisZeroJSONWhereExpr(part, isCore); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return strings.Join(compiled, " AND ")
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(p); okIn {
		colExpr, _ := dorisZeroJSONColumnExpr(inLHS, isCore)
		quotedVals := make([]string, 0, len(inVals))
		for _, v := range inVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(p); okContains {
		colExpr, _ := dorisZeroJSONColumnExpr(contRHS, isCore)
		quotedVals := make([]string, 0, len(contVals))
		for _, v := range contVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if isRootSplitCharsBooleanExpr(p) {
		if expr, _, ok := tryCompileRootSplitCharsScalarExpr(p, "doris", isCore); ok {
			return expr
		}
	}

	codeCol := "r.primary_code"
	qtyCol := "r.primary_quantity"
	dateLowCol := "r.primary_date_low"
	if isCore {
		codeCol = "r.code"
		qtyCol = "r.value_quantity"
		dateLowCol = "r.effective_start"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", collExpr, collExpr)
	}
	if (strings.Contains(p, ".subsetOf(") || strings.Contains(p, ".supersetOf(")) && strings.HasSuffix(p, ")") {
		expr, _ := dorisZeroJSONColumnExpr(p, isCore)
		return expr
	}
	if strings.HasSuffix(p, ".anyTrue()") || strings.HasSuffix(p, ".allTrue()") || strings.HasSuffix(p, ".anyFalse()") || strings.HasSuffix(p, ".allFalse()") {
		fn := ""
		switch {
		case strings.HasSuffix(p, ".anyTrue()"):
			fn = "anyTrue"
		case strings.HasSuffix(p, ".allTrue()"):
			fn = "allTrue"
		case strings.HasSuffix(p, ".anyFalse()"):
			fn = "anyFalse"
		case strings.HasSuffix(p, ".allFalse()"):
			fn = "allFalse"
		}
		basePath := strings.TrimSpace(p[:len(p)-len("."+fn+"()")])
		if selBase, selCrit, ok := parseCollectionCriteriaCall(basePath, ".select("); ok {
			switch fn {
			case "anyTrue":
				return dorisZeroJSONWhereExpr(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), isCore)
			case "allTrue":
				return dorisZeroJSONWhereExpr(fmt.Sprintf("%s.all(%s)", selBase, selCrit), isCore)
			case "anyFalse":
				if sub := dorisZeroJSONWhereExpr(fmt.Sprintf("%s.all(%s)", selBase, selCrit), isCore); sub != "" {
					return "NOT (" + sub + ")"
				}
			case "allFalse":
				if sub := dorisZeroJSONWhereExpr(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), isCore); sub != "" {
					return "NOT (" + sub + ")"
				}
			}
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			switch fn {
			case "anyTrue":
				return fmt.Sprintf("ARRAY_CONTAINS(%s, 'true')", collExpr)
			case "allTrue":
				return fmt.Sprintf("NOT ARRAY_CONTAINS(%s, 'false')", collExpr)
			case "anyFalse":
				return fmt.Sprintf("ARRAY_CONTAINS(%s, 'false')", collExpr)
			case "allFalse":
				return fmt.Sprintf("NOT ARRAY_CONTAINS(%s, 'true')", collExpr)
			}
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		switch fn {
		case "anyTrue":
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|true')", sp)
		case "allTrue":
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|false')", sp)
		case "anyFalse":
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|false')", sp)
		case "allFalse":
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|true')", sp)
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x = '', %s)", collExpr)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				negOp := negateComparisonOp(cOp)
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("NOT ARRAY_EXISTS(x -> CHAR_LENGTH(x) %s %s, %s)", negOp, trimmedRHS, collExpr)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x %s %s, %s)", negOp, strings.TrimSpace(cRHS), collExpr)
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x %s '%s', %s)", negOp, escapedVal, collExpr)
			}
		}
		if strings.HasSuffix(criteria, ".exists()") {
			subField := strings.TrimSpace(criteria[:len(criteria)-len(".exists()")])
			fullPath := basePath
			if subField != "" && subField != "$this" {
				fullPath = basePath + "." + subField
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) = '', r.string_tokens)", sp)
			}
			return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) = '', r.code_tokens)", sp)
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			negOp := negateComparisonOp(cOp)
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND CHAR_LENGTH(SPLIT_PART(x, '=', 2)) %s %s, r.string_tokens)", sp, negOp, trimmedRHS)
				}
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND CHAR_LENGTH(SPLIT_PART(x, '|', 2)) %s %s, r.code_tokens)", sp, negOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) %s '%s', r.string_tokens)", sp, negOp, escapedVal)
			}
			return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) %s '%s', r.code_tokens)", sp, negOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (%s), %s)", pred, collExpr)
			}
		}
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		extKey := normalizeExtensionKey(extURL)
		if extTail == ".exists()" || extTail == "" {
			return fmt.Sprintf("array_exists(x -> x LIKE 'ext:%s=|%%', r.code_tokens)", extKey)
		}
		if extTail == ".empty()" {
			return fmt.Sprintf("NOT (array_exists(x -> x LIKE 'ext:%s=|%%', r.code_tokens))", extKey)
		}
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if sysTail == ".exists()" || sysTail == "" {
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s|%%', r.code_tokens)", spSys, escapedSys)
		}
		if sysTail == ".empty()" {
			return fmt.Sprintf("NOT (array_exists(x -> x LIKE '%s=%s|%%', r.code_tokens))", spSys, escapedSys)
		}
	}
	if strings.HasSuffix(p, ".toBoolean()") || strings.HasSuffix(p, ".hasValue()") || (strings.Contains(p, ".convertsTo") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".comparable(") && strings.HasSuffix(p, ")")) {
		colExpr, _ := dorisZeroJSONColumnExpr(p, isCore)
		return colExpr
	}
	if strings.HasSuffix(p, ".exists()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".exists()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 1)", collExpr)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(fieldPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 0)", collExpr)
		}
		switch fieldPath {
		case "valueQuantity", "valueQuantity.value":
			return fmt.Sprintf("%s IS NOT NULL", qtyCol)
		case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
			return fmt.Sprintf("%s IS NOT NULL", dateLowCol)
		case "subject", "patient":
			return "(r.patient_id IS NOT NULL AND r.patient_id <> '')"
		case "encounter", "context":
			return "(r.encounter_id IS NOT NULL AND r.encounter_id <> '')"
		case "code", "code.coding", "code.coding.code":
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", codeCol, codeCol)
		case "name", "name.family", "family", "name.given", "given", "address":
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%', r.string_tokens)", sp)
		default:
			if spRef, refTail, okRef := parseReferenceCollectionPath(fieldPath); okRef {
				if targetType, rest, okRefKey := parseForEachGetReferenceKey(strings.TrimPrefix(refTail, ".")); okRefKey && rest == "" && targetType != "" {
					escapedType := strings.ReplaceAll(targetType, "'", "''")
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s/%%', r.ref_tokens)", spRef, escapedType)
				}
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%', r.ref_tokens)", spRef)
			}
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%', r.code_tokens)", sp)
		}
	}
	if strings.HasSuffix(p, ".empty()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".empty()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) <= 1)", collExpr)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(fieldPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) = 0)", collExpr)
		}
		if sub := dorisZeroJSONWhereExpr(fieldPath+".exists()", isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if idx := strings.LastIndex(p, ".matchesFull("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matchesFull(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matchesFull("):len(p)-1]), "'\"")
		rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
		return fmt.Sprintf("REGEXP(%s, '^%s$')", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".matches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matches(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matches("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
		return fmt.Sprintf("REGEXP(%s, '%s')", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".startsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".startsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".startsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%s%%'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%s%%'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s%%', r.string_tokens)", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".contains("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".contains(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".contains("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%%%s%%'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%%%s%%'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%%s%%', r.string_tokens)", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".endsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".endsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".endsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%%%s'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%%%s'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%%s', r.string_tokens)", sp, escapedArg)
	}
	if strings.HasPrefix(p, "code.coding.exists(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[len("code.coding.exists(") : len(p)-1])
		if idx := strings.Index(inner, "code"); idx != -1 {
			if q1 := strings.IndexByte(inner[idx:], '\''); q1 != -1 {
				rest := inner[idx+q1+1:]
				if q2 := strings.IndexByte(rest, '\''); q2 != -1 {
					codeVal := strings.ReplaceAll(rest[:q2], "'", "''")
					return fmt.Sprintf("(%s = '%s' OR array_contains(r.code_tokens, 'code=|%s'))", codeCol, codeVal, codeVal)
				}
			}
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("ARRAY_EXISTS(x -> x <> '', %s)", collExpr)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("ARRAY_EXISTS(x -> CHAR_LENGTH(x) %s %s, %s)", sqlOp, trimmedRHS, collExpr)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("ARRAY_EXISTS(x -> x %s %s, %s)", sqlOp, strings.TrimSpace(cRHS), collExpr)
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("ARRAY_EXISTS(x -> x %s '%s', %s)", sqlOp, escapedVal, collExpr)
			}
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%' AND CHAR_LENGTH(SPLIT_PART(x, '=', 2)) %s %s, r.string_tokens)", sp, sqlOp, trimmedRHS)
				}
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%' AND CHAR_LENGTH(SPLIT_PART(x, '|', 2)) %s %s, r.code_tokens)", sp, sqlOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				if cOp == "!=" || cOp == "<>" {
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) <> '%s', r.string_tokens)", sp, escapedVal)
				}
				return fmt.Sprintf("array_exists(x -> x = '%s=%s', r.string_tokens)", sp, escapedVal)
			}
			if cOp == "!=" || cOp == "<>" {
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) <> '%s', r.code_tokens)", sp, escapedVal)
			}
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|%s')", sp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("ARRAY_EXISTS(x -> %s, %s)", pred, collExpr)
			}
		}
	}
	if p == "active" || p == "deceasedBoolean" {
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("array_contains(r.code_tokens, '%s=|true')", sp)
	}
	lhs, op, rhs, ok := parseViewWhereComparison(p)
	if !ok {
		return ""
	}
	trimmedRHS := strings.Trim(strings.TrimSpace(rhs), "'\"")
	escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
	if op == "~" || op == "!~" {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		cmpOp := "="
		if op == "!~" {
			cmpOp = "<>"
		}
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsExpr, cmpOp, trimmedRHS)
		}
		return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsExpr, cmpOp, escapedRHS)
	}
	if extURL, _, okExt := parseExtensionFilterPath(lhs); okExt {
		extKey := normalizeExtensionKey(extURL)
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT array_contains(r.code_tokens, 'ext:%s=|%s')", extKey, escapedRHS)
		}
		return fmt.Sprintf("array_contains(r.code_tokens, 'ext:%s=|%s')", extKey, escapedRHS)
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(lhs); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=%s|%s')", spSys, escapedSys, escapedRHS)
		}
		return fmt.Sprintf("array_contains(r.code_tokens, '%s=%s|%s')", spSys, escapedSys, escapedRHS)
	}
	_, _, _, isArithLHS := splitTopLevelArithmeticOp(lhs)

	if !strings.HasPrefix(strings.TrimSpace(rhs), "'") && (isArithLHS || strings.HasSuffix(lhs, ".count()") || strings.HasSuffix(lhs, ".sum()") || strings.HasSuffix(lhs, ".avg()") || strings.HasSuffix(lhs, ".min()") || strings.HasSuffix(lhs, ".max()") || strings.HasSuffix(lhs, ".length()") || strings.HasSuffix(lhs, ".precision()") || strings.HasSuffix(lhs, ".toInteger()") || strings.HasSuffix(lhs, ".toDecimal()") || strings.Contains(lhs, ".toQuantity(") || strings.Contains(lhs, ".indexOf(") || strings.HasSuffix(lhs, ".abs()") || strings.HasSuffix(lhs, ".ceiling()") || strings.HasSuffix(lhs, ".floor()") || strings.Contains(lhs, ".round(") || strings.HasSuffix(lhs, ".sqrt()") || strings.HasSuffix(lhs, ".exp()") || strings.HasSuffix(lhs, ".ln()") || strings.Contains(lhs, ".log(") || strings.Contains(lhs, ".power(") || strings.HasSuffix(lhs, ".truncate()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".select(") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(")) {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, trimmedRHS)
		}
	}
	_, _, hasSubLHS := parseTrailingSubscriptIndex(lhs)
	if hasSubLHS || len(splitTopLevelConcatOp(lhs)) > 1 || strings.HasPrefix(strings.ToLower(lhs), "coalesce(") || strings.HasPrefix(strings.ToLower(lhs), "iif(") || strings.Contains(lhs, ".join(") || strings.HasSuffix(lhs, ".last()") || strings.HasSuffix(lhs, ".single()") || strings.Contains(lhs, ".sort(") || strings.Contains(lhs, ".sortDesc(") || strings.Contains(lhs, ".distinct()") || strings.Contains(lhs, ".skip(") || strings.Contains(lhs, ".take(") || strings.Contains(lhs, ".tail()") || strings.Contains(lhs, ".split(") || strings.Contains(lhs, ".toChars()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".union(") || strings.Contains(lhs, ".combine(") || strings.Contains(lhs, ".intersect(") || strings.Contains(lhs, ".exclude(") || strings.Contains(lhs, ".lower(") || strings.Contains(lhs, ".upper(") || strings.Contains(lhs, ".trim(") || strings.HasSuffix(lhs, ".toString()") || strings.Contains(lhs, ".replace(") || strings.Contains(lhs, ".replaceMatches(") || strings.Contains(lhs, ".substring(") || strings.Contains(lhs, ".encode(") || strings.Contains(lhs, ".decode(") || strings.Contains(lhs, ".escape(") || strings.Contains(lhs, ".unescape(") || strings.Contains(lhs, ".where(") || strings.Contains(lhs, ".select(") {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", lhsExpr, sqlOp, escapedRHS)
	}
	if strings.HasSuffix(lhs, ".toDate()") || strings.HasSuffix(lhs, ".toDateTime()") || strings.HasSuffix(lhs, ".toTime()") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(") || strings.EqualFold(trimmedRHS, "today()") || strings.EqualFold(trimmedRHS, "now()") || strings.EqualFold(trimmedRHS, "timeOfDay()") {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		rhsExpr := fmt.Sprintf("'%s'", escapedRHS)
		if strings.EqualFold(trimmedRHS, "today()") {
			rhsExpr = "CURRENT_DATE()"
		} else if strings.EqualFold(trimmedRHS, "now()") {
			rhsExpr = "NOW()"
		} else if strings.EqualFold(trimmedRHS, "timeOfDay()") {
			rhsExpr = "CURTIME()"
		}
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, rhsExpr)
	}
	if lhs == "valueQuantity.value" {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", qtyCol, sqlOp, trimmedRHS)
		}
	}
	switch lhs {
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", dateLowCol, sqlOp, escapedRHS)
	}

	sp := normalizeFHIRPathToSearchParam(lhs)
	if op == "!=" || op == "<>" {
		return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|%s')", sp, escapedRHS)
	}
	return fmt.Sprintf("array_contains(r.code_tokens, '%s=|%s')", sp, escapedRHS)
}
