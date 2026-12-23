package server

import (
	"fmt"
	"strconv"
	"strings"
)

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
