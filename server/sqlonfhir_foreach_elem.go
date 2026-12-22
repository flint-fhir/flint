package server

import (
	"fmt"
	"strconv"
	"strings"
)

func buildElemSelectExprSQL(proj, colExpr, dialect string) (string, bool, bool) {
	p := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(proj))))
	if p == "" {
		return "", false, false
	}
	lowerP := strings.ToLower(p)
	if strings.HasPrefix(lowerP, "iif(") && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, 3) == len(p)-1 {
		args := splitTopLevelCommaArgs(p[4 : len(p)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := buildElemWherePredicateSQL(args[0], colExpr, dialect, false)
			trueSQL, trueIsNum, okTrue := buildElemSelectExprSQL(args[1], colExpr, dialect)
			falseSQL := "NULL"
			falseIsNum := false
			okFalse := true
			if len(args) == 3 {
				falseSQL, falseIsNum, okFalse = buildElemSelectExprSQL(args[2], colExpr, dialect)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueSQL, falseSQL), trueIsNum || falseIsNum, true
			}
		}
	}
	if strings.HasPrefix(lowerP, "coalesce(") && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, 8) == len(p)-1 {
		args := splitTopLevelCommaArgs(p[9 : len(p)-1])
		if len(args) >= 2 {
			exprs := make([]string, 0, len(args))
			allNum := true
			for _, a := range args {
				ce, isNum, okA := buildElemSelectExprSQL(a, colExpr, dialect)
				if !okA {
					return "", false, false
				}
				if !isNum {
					allNum = false
					if !strings.HasPrefix(strings.TrimSpace(a), "'") && ce != "NULL" {
						ce = fmt.Sprintf("NULLIF(%s, '')", ce)
					}
				}
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), allNum, true
		}
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _, ok := buildElemSelectExprSQL(cp, colExpr, dialect)
			if !ok {
				return "", false, false
			}
			if !strings.HasPrefix(strings.TrimSpace(cp), "'") {
				ce = fmt.Sprintf("COALESCE(%s, '')", ce)
			}
			exprs = append(exprs, ce)
		}
		if dialect == "doris" {
			return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), false, true
		}
		return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), false, true
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, _, okL := buildElemSelectExprSQL(lhsArith, colExpr, dialect)
		rSQL, _, okR := buildElemSelectExprSQL(rhsArith, colExpr, dialect)
		if !okL || !okR {
			return "", false, false
		}
		switch opArith {
		case "div":
			if dialect == "doris" {
				return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), true, true
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), true, true
			}
			return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), true, true
		case "mod":
			if dialect == "doris" {
				return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), true, true
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), true, true
			}
			return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), true, true
		default:
			castType := "DOUBLE PRECISION"
			switch dialect {
			case "doris":
				castType = "DOUBLE"
			case "sqlite":
				castType = "REAL"
			}
			if _, err := strconv.ParseFloat(strings.TrimSpace(lhsArith), 64); err != nil {
				lSQL = fmt.Sprintf("CAST(%s AS %s)", lSQL, castType)
			}
			if _, err := strconv.ParseFloat(strings.TrimSpace(rhsArith), 64); err != nil {
				rSQL = fmt.Sprintf("CAST(%s AS %s)", rSQL, castType)
			}
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), true, true
		}
	}
	if p == "{}" || strings.EqualFold(p, "null") {
		return "NULL", false, true
	}
	if strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") {
		return p, false, true
	}
	if _, err := strconv.ParseFloat(p, 64); err == nil {
		return p, true, true
	}
	if p == "$this" {
		return colExpr, false, true
	}
	if strings.EqualFold(p, "today()") {
		if dialect == "doris" {
			return "CURRENT_DATE()", false, true
		}
		return "CURRENT_DATE", false, true
	}
	if strings.EqualFold(p, "now()") {
		if dialect == "sqlite" {
			return "CURRENT_TIMESTAMP", false, true
		}
		return "NOW()", false, true
	}
	if strings.EqualFold(p, "timeofday()") {
		if dialect == "doris" {
			return "CURTIME()", false, true
		}
		return "CURRENT_TIME", false, true
	}
	for _, fnPrefix := range []string{"today().", "now().", "timeofday()."} {
		if strings.HasPrefix(lowerP, fnPrefix) {
			fnName := p[:len(fnPrefix)-1]
			if baseSQL, _, okB := buildElemSelectExprSQL(fnName, colExpr, dialect); okB {
				mods := parseSpidxCollectionModifiers("x" + p[len(fnPrefix)-1:])
				if mods.basePath == "x" && len(mods.elemTransforms) > 0 {
					mapped := applySpidxElemTransforms(baseSQL, mods.elemTransforms, dialect)
					return mapped, mods.isNumericElemTransform(), true
				}
			}
		}
	}
	if strings.HasPrefix(p, "$this.") {
		mods := parseSpidxCollectionModifiers("x" + p[len("$this"):])
		if mods.basePath == "x" && len(mods.elemTransforms) > 0 {
			mapped := applySpidxElemTransforms(colExpr, mods.elemTransforms, dialect)
			return mapped, mods.isNumericElemTransform(), true
		}
	}
	if baseExpr, transforms, okChain := splitTrailingElemMethodChain(p); okChain {
		if baseSQL, _, okB := buildElemSelectExprSQL(baseExpr, colExpr, dialect); okB {
			mapped := applySpidxElemTransforms(baseSQL, transforms, dialect)
			m := spidxCollectionModifiers{elemTransforms: transforms}
			return mapped, m.isNumericElemTransform(), true
		}
	}
	return "", false, false
}

func buildElemWherePredicateSQL(crit, colExpr, dialect string, isNumeric bool) (string, bool) {
	c := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(crit))))
	if c == "" {
		return "", false
	}
	if strings.EqualFold(c, "true") {
		return "(1 = 1)", true
	}
	if strings.EqualFold(c, "false") {
		return "(1 = 0)", true
	}
	lowerC := strings.ToLower(c)
	if strings.HasPrefix(lowerC, "iif(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		args := splitTopLevelCommaArgs(c[4 : len(c)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := buildElemWherePredicateSQL(args[0], colExpr, dialect, isNumeric)
			trueSQL, okTrue := buildElemWherePredicateSQL(args[1], colExpr, dialect, isNumeric)
			falseSQL := "(1 = 0)"
			okFalse := true
			if len(args) == 3 {
				falseSQL, okFalse = buildElemWherePredicateSQL(args[2], colExpr, dialect, isNumeric)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("(CASE WHEN %s THEN %s ELSE %s END)", condSQL, trueSQL, falseSQL), true
			}
		}
	}
	if strings.HasPrefix(c, "not(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		inner := strings.TrimSpace(c[4 : len(c)-1])
		if sub, ok := buildElemWherePredicateSQL(inner, colExpr, dialect, isNumeric); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if strings.HasSuffix(c, ".not()") {
		inner := strings.TrimSpace(c[:len(c)-len(".not()")])
		if sub, ok := buildElemWherePredicateSQL(inner, colExpr, dialect, isNumeric); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if impParts := splitTopLevelBooleanWord(c, "implies"); len(impParts) == 2 {
		lhsSub, okL := buildElemWherePredicateSQL(impParts[0], colExpr, dialect, isNumeric)
		rhsSub, okR := buildElemWherePredicateSQL(impParts[1], colExpr, dialect, isNumeric)
		if okL && okR {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub), true
		}
	}
	if orParts := splitTopLevelBooleanWord(c, "or"); len(orParts) > 1 {
		compiled := make([]string, 0, len(orParts))
		for _, part := range orParts {
			sub, ok := buildElemWherePredicateSQL(part, colExpr, dialect, isNumeric)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " OR ") + ")", true
	}
	if xorParts := splitTopLevelBooleanWord(c, "xor"); len(xorParts) == 2 {
		lhsSub, okL := buildElemWherePredicateSQL(xorParts[0], colExpr, dialect, isNumeric)
		rhsSub, okR := buildElemWherePredicateSQL(xorParts[1], colExpr, dialect, isNumeric)
		if okL && okR {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub), true
		}
	}
	if andParts := splitTopLevelBooleanWord(c, "and"); len(andParts) > 1 {
		compiled := make([]string, 0, len(andParts))
		for _, part := range andParts {
			sub, ok := buildElemWherePredicateSQL(part, colExpr, dialect, isNumeric)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " AND ") + ")", true
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(c); okIn {
		if lhsSQL, _, okL := buildElemSelectExprSQL(inLHS, colExpr, dialect); okL {
			quotedVals := make([]string, 0, len(inVals))
			for _, v := range inVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", lhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(c); okContains {
		if rhsSQL, _, okR := buildElemSelectExprSQL(contRHS, colExpr, dialect); okR {
			quotedVals := make([]string, 0, len(contVals))
			for _, v := range contVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", rhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if c == "$this.hasValue()" || c == "$this.exists()" {
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", colExpr, colExpr), true
	}
	if c == "$this.empty()" {
		return fmt.Sprintf("(%s IS NULL OR %s = '')", colExpr, colExpr), true
	}
	if isSplitOrToCharsBoolChainExpr(c) {
		if lhsSQL, _, okL := buildElemSelectExprSQL(c, colExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	for _, exSuf := range []string{".exists()", ".hasValue()"} {
		if strings.HasSuffix(c, exSuf) {
			if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:len(c)-len(exSuf)]), colExpr, dialect); okL {
				return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", lhsSQL, lhsSQL), true
			}
		}
	}
	if strings.HasSuffix(c, ".empty()") {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:len(c)-len(".empty()")]), colExpr, dialect); okL {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", lhsSQL, lhsSQL), true
		}
	}
	if strings.HasSuffix(c, ".toBoolean()") || strings.HasSuffix(c, ".isDistinct()") || (strings.Contains(c, ".convertsTo") && strings.HasSuffix(c, ")")) || (strings.Contains(c, ".comparable(") && strings.HasSuffix(c, ")")) {
		if lhsSQL, _, okL := buildElemSelectExprSQL(c, colExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	if idx := strings.LastIndex(c, ".startsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".startsWith(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".startsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".endsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".endsWith(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".endsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".contains("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".contains(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".contains("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".matchesFull("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matchesFull(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matchesFull("):len(c)-1]), "'\"")
			rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '^%s$')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '^%s$'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '^%s$'", lhsSQL, escapedArg), true
			}
		}
	}
	if idx := strings.LastIndex(c, ".matches("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matches(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matches("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '%s')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '%s'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '%s'", lhsSQL, escapedArg), true
			}
		}
	}
	if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(c); okComp {
		trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
		escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
		if cOp == "~" || cOp == "!~" {
			if lhsSQL, lhsIsNum, okL := buildElemSelectExprSQL(cLHS, colExpr, dialect); okL {
				cmpOp := "="
				if cOp == "!~" {
					cmpOp = "<>"
				}
				if isNumeric || lhsIsNum || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
						return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsSQL, cmpOp, trimmedRHS), true
					}
				}
				return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsSQL, cmpOp, escapedRHS), true
			}
		}
		sqlOp := cOp
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		if cLHS == "$this.length()" {
			lenFn := "CHAR_LENGTH"
			if dialect == "sqlite" {
				lenFn = "LENGTH"
			}
			return fmt.Sprintf("%s(%s) %s %s", lenFn, colExpr, sqlOp, trimmedRHS), true
		}
		if cLHS == "$this" {
			if isNumeric || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", colExpr, sqlOp, trimmedRHS), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", colExpr, sqlOp, escapedRHS), true
		}
		if lhsSQL, lhsIsNum, okL := buildElemSelectExprSQL(cLHS, colExpr, dialect); okL {
			if lhsIsNum || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, trimmedRHS), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", lhsSQL, sqlOp, escapedRHS), true
		}
	}
	return "", false
}

func applySpidxElemTransformsAndFilters(colExpr string, transforms []spidxElemTransform, dialect string) (string, []string) {
	expr := colExpr
	isNum := false
	var wherePreds []string
	for _, tr := range transforms {
		if tr.kind == "where" {
			if pred, ok := buildElemWherePredicateSQL(tr.arg1, expr, dialect, isNum); ok {
				wherePreds = append(wherePreds, pred)
			}
			continue
		}
		expr = applySpidxElemTransforms(expr, []spidxElemTransform{tr}, dialect)
		isNum = isNumericTransformKind(tr.kind)
	}
	return expr, wherePreds
}

func buildModifiedSpidxSubquery(mods spidxCollectionModifiers, dialect string) (string, string) {
	subQ, subSrc := spidxSubqueryForPath(mods.basePath)
	if len(mods.elemTransforms) > 0 {
		distinctKw := ""
		if mods.isDistinct {
			distinctKw = "DISTINCT "
		}
		if strings.Contains(subQ, " UNION ") || strings.Contains(subQ, " INTERSECT ") || strings.Contains(subQ, " EXCEPT ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("u.sp_value", mods.elemTransforms, dialect)
			whereClause := ""
			if len(wherePreds) > 0 {
				whereClause = " WHERE " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM (%s) u%s", distinctKw, mapped, subQ, whereClause)
		} else if strings.HasPrefix(subQ, "SELECT s.sp_value FROM ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("s.sp_value", mods.elemTransforms, dialect)
			whereSuffix := ""
			if len(wherePreds) > 0 {
				whereSuffix = " AND " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM %s%s", distinctKw, mapped, subQ[len("SELECT s.sp_value FROM "):], whereSuffix)
		} else if strings.HasPrefix(subQ, "SELECT t.sp_value FROM ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("t.sp_value", mods.elemTransforms, dialect)
			whereSuffix := ""
			if len(wherePreds) > 0 {
				whereSuffix = " AND " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM %s%s", distinctKw, mapped, subQ[len("SELECT t.sp_value FROM "):], whereSuffix)
		} else {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("u.sp_value", mods.elemTransforms, dialect)
			whereClause := ""
			if len(wherePreds) > 0 {
				whereClause = " WHERE " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM (%s) u%s", distinctKw, mapped, subQ, whereClause)
		}
	} else if mods.isDistinct {
		if strings.Contains(subQ, " UNION ALL ") {
			subQ = strings.ReplaceAll(subQ, " UNION ALL ", " UNION ")
		} else if !strings.Contains(subQ, " UNION ") && !strings.Contains(subQ, " INTERSECT ") && !strings.Contains(subQ, " EXCEPT ") {
			subQ = strings.Replace(subQ, "SELECT ", "SELECT DISTINCT ", 1)
		}
	}
	if mods.sortDir != "" {
		subQ += " ORDER BY sp_value " + mods.sortDir
	}
	if mods.hasTake {
		subQ += fmt.Sprintf(" LIMIT %d", mods.takeLimit)
	} else if mods.offset > 0 && dialect == "sqlite" {
		subQ += " LIMIT -1"
	}
	if mods.offset > 0 {
		subQ += fmt.Sprintf(" OFFSET %d", mods.offset)
	}
	return subQ, subSrc
}

func spidxSetOperandSubquery(fhirPath, dialect string) (string, string) {
	mods := parseSpidxCollectionModifiers(fhirPath)
	subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
	if mods.hasSubqueryMods() {
		return fmt.Sprintf("SELECT sub.sp_value FROM (%s) sub", subQ), subSrc + mods.tag
	}
	return subQ, subSrc + mods.tag
}

func spidxZeroJSONCollectionColumnExpr(fhirPath, dialect string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	if expr, src, ok := tryCompileRootSplitCharsCollectionExpr(p, dialect, false); ok {
		return expr, src
	}
	if mods := parseSpidxCollectionModifiers(p); mods.hasAnyMods() {
		if _, _, okRef := parseReferenceCollectionPath(mods.basePath); okRef || mods.hasSubqueryMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (%s) sub)", subQ), subSrc + mods.tag + "[]"
			}
			emptyArr := "ARRAY[]::text[]"
			for i := len(mods.elemTransforms) - 1; i >= 0; i-- {
				if mods.elemTransforms[i].kind == "where" {
					continue
				}
				switch mods.elemTransforms[i].kind {
				case "length", "indexOf", "precision", "splitCount", "toCharsCount", "splitDistinctCount", "toCharsDistinctCount", "splitTailCount", "toCharsTailCount", "splitChainCount":
					emptyArr = "ARRAY[]::int[]"
				case "toInteger":
					emptyArr = "ARRAY[]::bigint[]"
				case "toDecimal", "toQuantity", "lowBoundary", "highBoundary", "abs", "ceiling", "floor", "truncate", "round", "sqrt", "exp", "ln", "log", "power", "selectNumeric", "splitChainSum", "splitChainAvg":
					emptyArr = "ARRAY[]::double precision[]"
				}
				break
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.sp_value), %s) FROM (%s) sub)", emptyArr, subQ), subSrc + mods.tag + "[]"
		}
		basePath := mods.basePath
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if dialect == "sqlite" {
			if isStringParam {
				return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (SELECT DISTINCT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') sub)", sp), "spidx_string.distinct[]"
			}
			return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (SELECT DISTINCT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') sub)", sp), "spidx_token.distinct[]"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(DISTINCT s.sp_value), ARRAY[]::text[]) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.distinct[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(DISTINCT t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.distinct[]"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("json_array(%s)", colExpr), colSrc + ".split[]"
		}
		return fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("json_array(%s)", colExpr), colSrc + ".toChars[]"
		}
		return fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	for _, setSpec := range []struct {
		call   string
		sqlOp  string
		suffix string
	}{
		{".union(", "UNION", ".union[]"},
		{".combine(", "UNION ALL", ".combine[]"},
		{".intersect(", "INTERSECT", ".intersect[]"},
		{".exclude(", "EXCEPT", ".exclude[]"},
	} {
		if idx := strings.LastIndex(p, setSpec.call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(setSpec.call):len(p)-1], ").") {
			basePath := strings.TrimSpace(p[:idx])
			otherPath := strings.TrimSpace(p[idx+len(setSpec.call) : len(p)-1])
			lhsSub, lhsSrc := spidxSubqueryForPath(basePath)
			rhsSub, _ := spidxSubqueryForPath(otherPath)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT json_group_array(u.sp_value) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(u.sp_value), ARRAY[]::text[]) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if dialect == "sqlite" {
			return fmt.Sprintf("(SELECT json_group_array(t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token[" + spSys + "][]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token[" + spSys + "][]"
	}
	if _, _, okRef := parseReferenceCollectionPath(p); okRef {
		subQ, subSrc := spidxSubqueryForPath(p)
		if dialect == "sqlite" {
			return fmt.Sprintf("(SELECT json_group_array(u.sp_value) FROM (%s) u)", subQ), subSrc + "[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(u.sp_value), ARRAY[]::text[]) FROM (%s) u)", subQ), subSrc + "[]"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	isStringParam := strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom")
	if dialect == "sqlite" {
		if isStringParam {
			return fmt.Sprintf("(SELECT json_group_array(s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string[]"
		}
		return fmt.Sprintf("(SELECT json_group_array(t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token[]"
	}
	if isStringParam {
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(s.sp_value), ARRAY[]::text[]) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string[]"
	}
	return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token[]"
}
