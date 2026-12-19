package server

import (
	"fmt"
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

func spidxZeroJSONColumnExpr(fhirPath, dialect string) (string, string) {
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
		return "CURRENT_DATE", "today"
	}
	if strings.EqualFold(p, "now()") {
		if dialect == "sqlite" {
			return "CURRENT_TIMESTAMP", "now"
		}
		return "NOW()", "now"
	}
	if strings.EqualFold(p, "timeofday()") {
		return "CURRENT_TIME", "timeOfDay"
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _ := spidxZeroJSONColumnExpr(cp, dialect)
			if strings.HasPrefix(ce, "'") && strings.HasSuffix(ce, "'") {
				exprs = append(exprs, ce)
			} else {
				exprs = append(exprs, fmt.Sprintf("COALESCE(%s, '')", ce))
			}
		}
		return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), "concat"
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, lSrc := spidxZeroJSONColumnExpr(lhsArith, dialect)
		rSQL, _ := spidxZeroJSONColumnExpr(rhsArith, dialect)
		switch opArith {
		case "div":
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), lSrc + ".div"
			}
			return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), lSrc + ".div"
		case "mod":
			if dialect == "sqlite" {
				return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), lSrc + ".mod"
			}
			return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), lSrc + ".mod"
		default:
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), lSrc + ".arith"
		}
	}
	if strings.HasSuffix(p, ".toDate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDate()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("DATE(%s)", colExpr), colSrc + ".toDate"
		}
		return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".toDate"
	}
	if strings.HasSuffix(p, ".toDateTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDateTime()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("DATETIME(%s)", colExpr), colSrc + ".toDateTime"
		}
		return fmt.Sprintf("CAST(%s AS TIMESTAMPTZ)", colExpr), colSrc + ".toDateTime"
	}
	if strings.HasSuffix(p, ".toTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toTime()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("TIME(%s)", colExpr), colSrc + ".toTime"
		}
		return fmt.Sprintf("CAST(%s AS TIME)", colExpr), colSrc + ".toTime"
	}
	if strings.HasSuffix(p, ".hasValue()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".hasValue()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL AND CAST(%s AS TEXT) != '')", colExpr, colExpr), colSrc + ".hasValue"
	}
	if expr, src, ok := tryCompileRootSplitCharsScalarExpr(p, dialect, false); ok {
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
				cntExpr, cntSrc := spidxZeroJSONColumnExpr(basePath+".count()", dialect)
				if initVal != "0" && initVal != "0.0" {
					return fmt.Sprintf("(%s + %s)", cntExpr, initVal), cntSrc + ".aggregate"
				}
				return cntExpr, cntSrc + ".aggregate"
			case aggNoSpace == "$total+$this" || aggNoSpace == "$this+$total":
				sumExpr, sumSrc := spidxZeroJSONColumnExpr(basePath+".sum()", dialect)
				return fmt.Sprintf("COALESCE(%s, %s)", sumExpr, initVal), sumSrc + ".aggregate"
			case strings.Contains(aggNoSpace, "$this.length()"):
				var subQ, subSrc string
				if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
					subQ, subSrc = buildModifiedSpidxSubquery(mods, dialect)
					subSrc += mods.tag
				} else {
					subQ, subSrc = spidxSubqueryForPath(basePath)
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("COALESCE((SELECT SUM(LENGTH(sub.sp_value)) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
				}
				return fmt.Sprintf("COALESCE((SELECT SUM(CHAR_LENGTH(sub.sp_value)) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
			default:
				var subQ, subSrc string
				if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
					subQ, subSrc = buildModifiedSpidxSubquery(mods, dialect)
					subSrc += mods.tag
				} else {
					subQ, subSrc = spidxSubqueryForPath(basePath)
				}
				return fmt.Sprintf("COALESCE((SELECT COUNT(*) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
			}
		}
	}
	if basePath, isHigh, precArg, okBound := parseBoundaryCall(p); okBound {
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if isTemporalFHIRPath(basePath) {
			if isHigh {
				if dialect == "sqlite" {
					return fmt.Sprintf("DATE(%s, 'start of month', '+1 month', '-1 day')", colExpr), colSrc + ".highBoundary"
				}
				return fmt.Sprintf("CAST((DATE_TRUNC('month', CAST(%s AS DATE)) + INTERVAL '1 month - 1 day') AS DATE)", colExpr), colSrc + ".highBoundary"
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("DATE(%s)", colExpr), colSrc + ".lowBoundary"
			}
			return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".lowBoundary"
		}
		halfStep := decimalBoundaryHalfStep(precArg)
		if isHigh {
			return fmt.Sprintf("(%s + %s)", colExpr, halfStep), colSrc + ".highBoundary"
		}
		return fmt.Sprintf("(%s - %s)", colExpr, halfStep), colSrc + ".lowBoundary"
	}
	if strings.HasPrefix(strings.ToLower(p), "coalesce(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("coalesce(") : len(p)-1])
		if len(args) > 0 {
			exprs := make([]string, 0, len(args))
			for _, a := range args {
				ce, _ := spidxZeroJSONColumnExpr(a, dialect)
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), "coalesce"
		}
	}
	if strings.HasPrefix(strings.ToLower(p), "iif(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("iif(") : len(p)-1])
		if len(args) == 3 {
			condSQL := spidxZeroJSONWhereExprForDialect(args[0], dialect)
			if condSQL == "" {
				condSQL = "1 = 0"
			}
			trueExpr, _ := spidxZeroJSONColumnExpr(args[1], dialect)
			falseExpr, _ := spidxZeroJSONColumnExpr(args[2], dialect)
			return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueExpr, falseExpr), "iif"
		}
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			if dialect == "sqlite" {
				return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replaceMatches"
			}
			return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s', 'g')", colExpr, pat, sub), colSrc + ".replaceMatches"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replace"
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("ABS(%s)", colExpr), colSrc + ".abs"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("CEIL(%s)", colExpr), colSrc + ".ceiling"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("FLOOR(%s)", colExpr), colSrc + ".floor"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if argStr == "" {
			return fmt.Sprintf("ROUND(%s)", colExpr), colSrc + ".round"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ROUND(%s, %d)", colExpr, prec), colSrc + ".round"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("SQRT(%s)", colExpr), colSrc + ".sqrt"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("EXP(%s)", colExpr), colSrc + ".exp"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LN(%s)", colExpr), colSrc + ".ln"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		baseExpr, _ := spidxZeroJSONColumnExpr(argStr, dialect)
		return fmt.Sprintf("LOG(%s, %s)", baseExpr, colExpr), colSrc + ".log"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		expExpr, _ := spidxZeroJSONColumnExpr(argStr, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("POW(%s, %s)", colExpr, expExpr), colSrc + ".power"
		}
		return fmt.Sprintf("POWER(%s, %s)", colExpr, expExpr), colSrc + ".power"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS INTEGER)", colExpr), colSrc + ".truncate"
		}
		return fmt.Sprintf("TRUNC(%s)", colExpr), colSrc + ".truncate"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.sp_value) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ), subSrc + mods.tag + ".isDistinct"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if isStringParam {
			return fmt.Sprintf("((SELECT COUNT(DISTINCT s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') = (SELECT COUNT(*) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'))", sp, sp), "spidx_string.isDistinct"
		}
		return fmt.Sprintf("((SELECT COUNT(DISTINCT t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') = (SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'))", sp, sp), "spidx_token.isDistinct"
	}
	if idx := strings.LastIndex(p, ".subsetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".subsetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".subsetOf(") : len(p)-1])
		lhsSub, lhsSrc := spidxSetOperandSubquery(basePath, dialect)
		rhsSub, _ := spidxSetOperandSubquery(otherPath, dialect)
		return fmt.Sprintf("NOT EXISTS (%s EXCEPT %s)", lhsSub, rhsSub), lhsSrc + ".subsetOf"
	}
	if idx := strings.LastIndex(p, ".supersetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".supersetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".supersetOf(") : len(p)-1])
		lhsSub, lhsSrc := spidxSetOperandSubquery(basePath, dialect)
		rhsSub, _ := spidxSetOperandSubquery(otherPath, dialect)
		return fmt.Sprintf("NOT EXISTS (%s EXCEPT %s)", rhsSub, lhsSub), lhsSrc + ".supersetOf"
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
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
				sqlStart := startIdx + 1
				if len(args) == 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("SUBSTR(%s, %d, %d)", colExpr, sqlStart, length), colSrc + ".substring"
					}
				}
				return fmt.Sprintf("SUBSTR(%s, %d)", colExpr, sqlStart), colSrc + ".substring"
			}
		}
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("TRIM(%s)", colExpr), colSrc + ".trim"
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(basePath); okSplit {
			escapedSplitSep := strings.ReplaceAll(rawSplitSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(splitBase, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, escapedSplitSep, escapedSep), colSrc + ".split.join"
			}
			return fmt.Sprintf("ARRAY_TO_STRING(STRING_TO_ARRAY(%s, '%s'), '%s')", colExpr, escapedSplitSep, escapedSep), colSrc + ".split.join"
		}
		for _, setSpec := range []struct {
			call   string
			sqlOp  string
			suffix string
		}{
			{".union(", "UNION", ".union.join"},
			{".combine(", "UNION ALL", ".combine.join"},
			{".intersect(", "INTERSECT", ".intersect.join"},
			{".exclude(", "EXCEPT", ".exclude.join"},
		} {
			if sIdx := strings.LastIndex(basePath, setSpec.call); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(setSpec.call):len(basePath)-1], ").") {
				lhsPath := strings.TrimSpace(basePath[:sIdx])
				rhsPath := strings.TrimSpace(basePath[sIdx+len(setSpec.call) : len(basePath)-1])
				lhsSub, lhsSrc := spidxSubqueryForPath(lhsPath)
				rhsSub, _ := spidxSubqueryForPath(rhsPath)
				if dialect == "sqlite" {
					return fmt.Sprintf("(SELECT COALESCE(group_concat(u.sp_value, '%s'), '') FROM (%s %s %s) u)", escapedSep, lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
				}
				return fmt.Sprintf("ARRAY_TO_STRING(ARRAY(SELECT u.sp_value FROM (%s %s %s) u), '%s')", lhsSub, setSpec.sqlOp, rhsSub, escapedSep), lhsSrc + setSpec.suffix
			}
		}
		mods := parseSpidxCollectionModifiers(basePath)
		basePath = mods.basePath
		if _, _, okRef := parseReferenceCollectionPath(basePath); okRef || mods.hasSubqueryMods() || isSetOpFHIRPath(basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (%s) sub)", escapedSep, subQ), subSrc + mods.tag + ".join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(sub.sp_value), '%s'), '') FROM (%s) sub)", escapedSep, subQ), subSrc + mods.tag + ".join"
		}
		if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(basePath); okSys {
			escapedSys := strings.ReplaceAll(sysVal, "'", "''")
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(t.sp_value, '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", escapedSep, spSys, escapedSys), "spidx_token.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", escapedSep, spSys, escapedSys), "spidx_token.join"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if mods.isDistinct {
			if dialect == "sqlite" {
				if isStringParam {
					return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (SELECT DISTINCT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') sub)", escapedSep, sp), "spidx_string.distinct.join"
				}
				return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (SELECT DISTINCT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') sub)", escapedSep, sp), "spidx_token.distinct.join"
			}
			if isStringParam {
				return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(DISTINCT s.sp_value), '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.distinct.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(DISTINCT t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.distinct.join"
		}
		if dialect == "sqlite" {
			if isStringParam {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(s.sp_value, '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(group_concat(t.sp_value, '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.join"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(s.sp_value), '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.join"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.join"
	}
	if strings.HasSuffix(p, ".last()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".last()")])
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("SUBSTR(%s, LENGTH(RTRIM(%s, REPLACE(%s, '%s', ''))) + 1)", colExpr, colExpr, colExpr, escapedSep), colSrc + ".split.last"
			}
			return fmt.Sprintf("(STRING_TO_ARRAY(%s, '%s'))[ARRAY_UPPER(STRING_TO_ARRAY(%s, '%s'), 1)]", colExpr, escapedSep, colExpr, escapedSep), colSrc + ".split.last"
		}
		if mods := parseSpidxCollectionModifiers(basePath); isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
			if mods.sortDir == "DESC" {
				mods.sortDir = "ASC"
			} else {
				mods.sortDir = "DESC"
			}
			mods.hasTake = true
			mods.takeLimit = 1
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".last"
		}
		if _, _, okRef := parseReferenceCollectionPath(basePath); okRef {
			mods := parseSpidxCollectionModifiers(basePath)
			if mods.sortDir == "DESC" {
				mods.sortDir = "ASC"
			} else {
				mods.sortDir = "DESC"
			}
			mods.hasTake = true
			mods.takeLimit = 1
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".last"
		}
		isDistinct := false
		hasSort := false
		sortName := "sort"
		orderDir := "DESC"
		for {
			if strings.HasSuffix(basePath, ".sort()") {
				hasSort = true
				sortName = "sort"
				orderDir = "DESC"
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".sort()")])
				continue
			}
			if strings.HasSuffix(basePath, ".sortDesc()") {
				hasSort = true
				sortName = "sortDesc"
				orderDir = "ASC"
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".sortDesc()")])
				continue
			}
			if strings.HasSuffix(basePath, ".distinct()") {
				isDistinct = true
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".distinct()")])
				continue
			}
			break
		}
		distinctKw := ""
		tag := ".last"
		if isDistinct && hasSort {
			distinctKw = "DISTINCT "
			tag = ".distinct." + sortName + ".last"
		} else if isDistinct {
			distinctKw = "DISTINCT "
			tag = ".distinct.last"
		} else if hasSort {
			tag = "." + sortName + ".last"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if isStringParam {
			return fmt.Sprintf("(SELECT %ss.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' ORDER BY s.sp_value %s LIMIT 1)", distinctKw, sp, orderDir), "spidx_string" + tag
		}
		return fmt.Sprintf("(SELECT %st.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' ORDER BY t.sp_value %s LIMIT 1)", distinctKw, sp, orderDir), "spidx_token" + tag
	}
	if strings.HasSuffix(p, ".single()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".single()")])
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			origTag := mods.tag
			if !mods.hasTake || mods.takeLimit > 1 {
				mods.hasTake = true
				mods.takeLimit = 1
			}
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + origTag + ".single"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return colExpr, colSrc + ".single"
	}
	if strings.HasSuffix(p, ".first()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".first()")])
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", colExpr, colExpr, escapedSep, colExpr, escapedSep, colExpr), colSrc + ".split.first"
			}
			return fmt.Sprintf("SPLIT_PART(%s, '%s', 1)", colExpr, escapedSep), colSrc + ".split.first"
		}
		_, _, okRef := parseReferenceCollectionPath(basePath)
		if mods := parseSpidxCollectionModifiers(basePath); okRef || mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			if _, _, okRefBase := parseReferenceCollectionPath(mods.basePath); okRef || okRefBase || isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
				if !mods.hasTake || mods.takeLimit > 1 {
					mods.hasTake = true
					mods.takeLimit = 1
				}
				subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
				return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".first"
			}
			rootPath := mods.basePath
			distinctKw := ""
			if mods.isDistinct {
				distinctKw = "DISTINCT "
			}
			sp := normalizeFHIRPathToSearchParam(rootPath)
			isStringParam := strings.HasPrefix(rootPath, "name") || rootPath == "given" || rootPath == "family" || strings.HasPrefix(rootPath, "address") || strings.HasPrefix(rootPath, "telecom")
			orderClause := ""
			if mods.sortDir != "" {
				if isStringParam {
					orderClause = fmt.Sprintf(" ORDER BY s.sp_value %s", mods.sortDir)
				} else {
					orderClause = fmt.Sprintf(" ORDER BY t.sp_value %s", mods.sortDir)
				}
			}
			offsetClause := ""
			if mods.offset > 0 {
				offsetClause = fmt.Sprintf(" OFFSET %d", mods.offset)
			}
			if isStringParam {
				return fmt.Sprintf("(SELECT %ss.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'%s LIMIT 1%s)", distinctKw, sp, orderClause, offsetClause), "spidx_string" + mods.tag + ".first"
			}
			return fmt.Sprintf("(SELECT %st.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'%s LIMIT 1%s)", distinctKw, sp, orderClause, offsetClause), "spidx_token" + mods.tag + ".first"
		}
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		if splitBase, rawSep, okSplit := parseTrailingSplitCall(basePath); okSplit {
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(splitBase, dialect)
			if dialect == "sqlite" {
				if subIdx == 0 {
					return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", colExpr, colExpr, escapedSep, colExpr, escapedSep, colExpr), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
				}
				return fmt.Sprintf("(SELECT j.value FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j LIMIT 1 OFFSET %d)", colExpr, escapedSep, subIdx), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
			}
			return fmt.Sprintf("SPLIT_PART(%s, '%s', %d)", colExpr, escapedSep, subIdx+1), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
		}
		if strings.HasSuffix(basePath, ".toChars()") {
			charBase := strings.TrimSpace(basePath[:len(basePath)-len(".toChars()")])
			colExpr, colSrc := spidxZeroJSONColumnExpr(charBase, dialect)
			return fmt.Sprintf("SUBSTR(%s, %d, 1)", colExpr, subIdx+1), fmt.Sprintf("%s.toChars[%d]", colSrc, subIdx)
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			origTag := mods.tag
			mods.offset += subIdx
			if mods.hasTake {
				if subIdx >= mods.takeLimit {
					mods.takeLimit = 0
				} else {
					mods.takeLimit = 1
				}
			} else {
				mods.hasTake = true
				mods.takeLimit = 1
			}
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), fmt.Sprintf("%s%s[%d]", subSrc, origTag, subIdx)
		}
		subQ, subSrc := spidxSubqueryForPath(basePath)
		if subIdx == 0 {
			return fmt.Sprintf("(%s LIMIT 1)", subQ), subSrc + "[0]"
		}
		return fmt.Sprintf("(%s LIMIT 1 OFFSET %d)", subQ, subIdx), subSrc + fmt.Sprintf("[%d]", subIdx)
	}
	for _, aggSpec := range []struct {
		suffix string
		sqlFn  string
		tag    string
	}{
		{".sum()", "SUM", ".sum"},
		{".avg()", "AVG", ".avg"},
		{".min()", "MIN", ".min"},
		{".max()", "MAX", ".max"},
	} {
		if strings.HasSuffix(p, aggSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(aggSpec.suffix)])
			if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
				if strings.Contains(mods.basePath, "Quantity") {
					distinctKw := ""
					if mods.isDistinct {
						distinctKw = "DISTINCT "
					}
					subQ := fmt.Sprintf("SELECT %sq.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity'", distinctKw)
					if mods.sortDir != "" {
						subQ += " ORDER BY q.sp_value " + mods.sortDir
					}
					if mods.hasTake {
						subQ += fmt.Sprintf(" LIMIT %d", mods.takeLimit)
					} else if mods.offset > 0 && dialect == "sqlite" {
						subQ += " LIMIT -1"
					}
					if mods.offset > 0 {
						subQ += fmt.Sprintf(" OFFSET %d", mods.offset)
					}
					return fmt.Sprintf("(SELECT %s(sub.sp_value) FROM (%s) sub)", aggSpec.sqlFn, subQ), "spidx_quantity" + mods.tag + aggSpec.tag
				}
				subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
				castType := "DOUBLE PRECISION"
				if dialect == "sqlite" {
					castType = "REAL"
				}
				return fmt.Sprintf("(SELECT %s(CAST(sub.sp_value AS %s)) FROM (%s) sub)", aggSpec.sqlFn, castType, subQ), subSrc + mods.tag + aggSpec.tag
			}
			if strings.Contains(basePath, "Quantity") {
				return fmt.Sprintf("(SELECT %s(q.sp_value) FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity')", aggSpec.sqlFn), "spidx_quantity" + aggSpec.tag
			}
			sp := normalizeFHIRPathToSearchParam(basePath)
			castType := "DOUBLE PRECISION"
			if dialect == "sqlite" {
				castType = "REAL"
			}
			return fmt.Sprintf("(SELECT %s(CAST(t.sp_value AS %s)) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", aggSpec.sqlFn, castType, sp), "spidx_token" + aggSpec.tag
		}
	}
	if strings.HasSuffix(p, ".count()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".count()")])
		if strings.HasSuffix(basePath, ".tail()") && !strings.Contains(basePath, ".skip(") && !strings.Contains(basePath, ".take(") {
			rootPath := strings.TrimSpace(basePath[:len(basePath)-len(".tail()")])
			subQ, subSrc := spidxSubqueryForPath(rootPath)
			if dialect == "sqlite" {
				return fmt.Sprintf("MAX((SELECT COUNT(*) FROM (%s) sub) - 1, 0)", subQ), subSrc + ".tail.count"
			}
			return fmt.Sprintf("GREATEST((SELECT COUNT(*) FROM (%s) sub) - 1, 0)", subQ), subSrc + ".tail.count"
		}
		for _, setSpec := range []struct {
			call   string
			sqlOp  string
			suffix string
		}{
			{".union(", "UNION", ".union.count"},
			{".combine(", "UNION ALL", ".combine.count"},
			{".intersect(", "INTERSECT", ".intersect.count"},
			{".exclude(", "EXCEPT", ".exclude.count"},
		} {
			if sIdx := strings.LastIndex(basePath, setSpec.call); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(setSpec.call):len(basePath)-1], ").") {
				lhsPath := strings.TrimSpace(basePath[:sIdx])
				rhsPath := strings.TrimSpace(basePath[sIdx+len(setSpec.call) : len(basePath)-1])
				lhsSub, lhsSrc := spidxSubqueryForPath(lhsPath)
				rhsSub, _ := spidxSubqueryForPath(rhsPath)
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
			}
		}
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				sepLen := len(rawSep)
				if sepLen == 0 {
					sepLen = 1
				}
				return fmt.Sprintf("(CASE WHEN %s IS NULL OR %s = '' THEN 0 ELSE CAST((LENGTH(%s) - LENGTH(REPLACE(%s, '%s', ''))) / %d + 1 AS INTEGER) END)", colExpr, colExpr, colExpr, colExpr, escapedSep, sepLen), colSrc + ".split.count"
			}
			return fmt.Sprintf("COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(%s, '%s'), 1), 0)", colExpr, escapedSep), colSrc + ".split.count"
		}
		mods := parseSpidxCollectionModifiers(basePath)
		if _, _, okRef := parseReferenceCollectionPath(mods.basePath); okRef || mods.hasSkip || mods.hasTake || mods.isTail || isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ), subSrc + mods.tag + ".count"
		}
		basePath = mods.basePath
		if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(basePath); okSys {
			escapedSys := strings.ReplaceAll(sysVal, "'", "''")
			return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token.count"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if mods.isDistinct {
			if isStringParam {
				return fmt.Sprintf("(SELECT COUNT(DISTINCT s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.distinct.count"
			}
			return fmt.Sprintf("(SELECT COUNT(DISTINCT t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.distinct.count"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.count"
		}
		return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.count"
	}
	if strings.HasSuffix(p, ".exists()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.exists"
	}
	if strings.HasSuffix(p, ".empty()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.empty"
	}
	if strings.HasSuffix(p, ".anyTrue()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.anyTrue"
	}
	if strings.HasSuffix(p, ".allTrue()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.allTrue"
	}
	if strings.HasSuffix(p, ".anyFalse()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.anyFalse"
	}
	if strings.HasSuffix(p, ".allFalse()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.allFalse"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.all"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.exists"
	}
	if strings.HasSuffix(p, ".sort()") || strings.HasSuffix(p, ".sortDesc()") || strings.HasSuffix(p, ".distinct()") || strings.HasSuffix(p, ".tail()") || (strings.Contains(p, ".skip(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".take(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".union(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".combine(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".intersect(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".exclude(") && strings.HasSuffix(p, ")")) || isTrailingElemWherePath(p) {
		return spidxZeroJSONCollectionColumnExpr(p, dialect)
	}
	if (strings.Contains(p, ".startsWith(") || strings.Contains(p, ".endsWith(") || strings.Contains(p, ".contains(") || strings.Contains(p, ".matches(") || strings.Contains(p, ".matchesFull(")) && strings.HasSuffix(p, ")") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.predicate"
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		if extTail == ".exists()" || extTail == ".empty()" {
			return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx_token[extension]"
		}
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' LIMIT 1)", escapedURL), "spidx_token[extension]"
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		if sysTail == ".exists()" || sysTail == ".empty()" {
			return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx_token[" + spSys + "]"
		}
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' LIMIT 1)", spSys, escapedSys), "spidx_token[" + spSys + "]"
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LOWER(%s)", colExpr), colSrc + ".lower"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("UPPER(%s)", colExpr), colSrc + ".upper"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LENGTH(%s)", colExpr), colSrc + ".length"
	}
	if strings.HasSuffix(p, ".toBoolean()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toBoolean()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("(LOWER(CAST(%s AS TEXT)) IN ('true', '1'))", colExpr), colSrc + ".toBoolean"
		}
		return fmt.Sprintf("CAST(%s AS BOOLEAN)", colExpr), colSrc + ".toBoolean"
	}
	for _, convSpec := range []struct {
		suffix string
		tag    string
	}{
		{".convertsToBoolean()", ".convertsToBoolean"},
		{".convertsToInteger()", ".convertsToInteger"},
		{".convertsToDecimal()", ".convertsToDecimal"},
		{".convertsToString()", ".convertsToString"},
		{".convertsToDate()", ".convertsToDate"},
		{".convertsToDateTime()", ".convertsToDateTime"},
		{".convertsToTime()", ".convertsToTime"},
	} {
		if strings.HasSuffix(p, convSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(convSpec.suffix)])
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + convSpec.tag
		}
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS INTEGER)", colExpr), colSrc + ".toInteger"
		}
		return fmt.Sprintf("CAST(%s AS BIGINT)", colExpr), colSrc + ".toInteger"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS REAL)", colExpr), colSrc + ".toDecimal"
		}
		return fmt.Sprintf("CAST(%s AS DOUBLE PRECISION)", colExpr), colSrc + ".toDecimal"
	}
	if idx := strings.LastIndex(p, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".convertsToQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".convertsToQuantity"
	}
	if idx := strings.LastIndex(p, ".toQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".toQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS REAL)", colExpr), colSrc + ".toQuantity"
		}
		return fmt.Sprintf("CAST(%s AS DOUBLE PRECISION)", colExpr), colSrc + ".toQuantity"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("CAST(%s AS TEXT)", colExpr), colSrc + ".toString"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "hex" {
			if dialect == "sqlite" {
				return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(hex)"
			}
			return fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'hex')", colExpr), colSrc + ".encode(hex)"
		}
		if dialect == "sqlite" {
			return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(base64)"
		}
		return fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'base64')", colExpr), colSrc + ".encode(base64)"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "hex" {
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", colExpr), colSrc + ".decode(hex)"
			}
			return fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'hex'), 'UTF8')", colExpr), colSrc + ".decode(hex)"
		}
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", colExpr), colSrc + ".decode(base64)"
		}
		return fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'base64'), 'UTF8')", colExpr), colSrc + ".decode(base64)"
	}
	if strings.HasSuffix(p, ".precision()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".precision()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("LENGTH(CAST(%s AS TEXT))", colExpr), colSrc + ".precision"
		}
		return fmt.Sprintf("CHAR_LENGTH(CAST(%s AS TEXT))", colExpr), colSrc + ".precision"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\', '\\\\\\\\'), '\"', '\\\\\"')", colExpr), colSrc + ".escape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&', '&amp;'), '<', '&lt;'), '>', '&gt;')", colExpr), colSrc + ".escape(html)"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\\"', '\"'), '\\\\\\\\', '\\\\')", colExpr), colSrc + ".unescape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&gt;', '>'), '&lt;', '<'), '&amp;', '&')", colExpr), colSrc + ".unescape(html)"
	}
	if idx := strings.LastIndex(p, ".comparable("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".comparable(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".comparable"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("(INSTR(%s, '%s') - 1)", colExpr, escapedSub), colSrc + ".indexOf"
		}
		return fmt.Sprintf("(STRPOS(%s, '%s') - 1)", colExpr, escapedSub), colSrc + ".indexOf"
	}
	if strings.HasSuffix(p, ".not()") || (strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")")) {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.not"
		}
	}
	if len(splitTopLevelBooleanWord(p, "implies")) == 2 || len(splitTopLevelBooleanWord(p, "xor")) == 2 || len(splitTopLevelBooleanWord(p, "or")) > 1 || len(splitTopLevelBooleanWord(p, "and")) > 1 {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.boolean"
		}
	}
	if _, _, okIn := parseTopLevelInOp(p); okIn {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.in"
		}
	}
	if _, _, okContains := parseTopLevelContainsOp(p); okContains {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.contains"
		}
	}
	if _, opComp, _, okComp := parseViewWhereComparison(p); okComp {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.comparison(" + opComp + ")"
		}
	}
	switch p {
	case "id", "getResourceKey()":
		return "r.res_id", "fhir_resource.res_id"
	case "subject.getReferenceKey('Patient')", "subject.getReferenceKey()", "patient.getReferenceKey('Patient')", "patient.getReferenceKey()":
		return "(SELECT ref.target_id FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject') LIMIT 1)", "spidx_reference"
	case "encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()":
		return "(SELECT ref.target_id FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = 'encounter' LIMIT 1)", "spidx_reference"
	case "code.coding.code.first()", "code.coding.code", "code.coding.first().code":
		return "(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' LIMIT 1)", "spidx_token"
	case "code.coding.system.first()", "code.coding.system", "code.coding.first().system":
		return "(SELECT t.sp_system FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' LIMIT 1)", "spidx_token"
	case "valueQuantity.value", "component.valueQuantity.value":
		return "(SELECT q.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' LIMIT 1)", "spidx_quantity"
	case "valueQuantity.code", "component.valueQuantity.code":
		ordCol := "q.ctid ASC"
		if dialect == "sqlite" {
			ordCol = "q.rowid ASC"
		}
		return fmt.Sprintf("(SELECT q.sp_code FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' ORDER BY %s LIMIT 1)", ordCol), "spidx_quantity"
	case "valueQuantity.unit", "component.valueQuantity.unit":
		ordCol := "q.ctid DESC"
		if dialect == "sqlite" {
			ordCol = "q.rowid DESC"
		}
		return fmt.Sprintf("(SELECT q.sp_code FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' ORDER BY %s LIMIT 1)", ordCol), "spidx_quantity"
	case "valueCodeableConcept.coding.code.first()", "valueCodeableConcept.coding.code":
		return "(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'value-concept' LIMIT 1)", "spidx_token"
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn":
		sp := "date"
		switch p {
		case "birthDate":
			sp = "birthdate"
		case "onsetDateTime":
			sp = "onset-date"
		case "authoredOn":
			sp = "authoredon"
		}
		return fmt.Sprintf("(SELECT d.sp_low FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s' LIMIT 1)", sp), "spidx_date"
	case "name.family.first()", "name.family", "family":
		return "(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'family' LIMIT 1)", "spidx_string"
	case "name.given.first()", "name.given", "given":
		return "(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' LIMIT 1)", "spidx_string"
	case "gender", "status", "active", "clinicalStatus.coding.code.first()", "verificationStatus.coding.code.first()":
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' LIMIT 1)", sp), "spidx_token"
	default:
		if _, _, okRef := parseReferenceCollectionPath(p); okRef {
			subQ, subSrc := spidxSubqueryForPath(p)
			return fmt.Sprintf("(%s LIMIT 1)", subQ), subSrc
		}
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' LIMIT 1)", sp), "spidx_string"
	}
}

func spidxZeroJSONWhereExprForDialect(fhirPath, dialect string) string {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[4 : len(p)-1])
		if sub := spidxZeroJSONWhereExprForDialect(inner, dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if strings.HasSuffix(p, ".not()") {
		inner := strings.TrimSpace(p[:len(p)-len(".not()")])
		if sub := spidxZeroJSONWhereExprForDialect(inner, dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if impParts := splitTopLevelBooleanWord(p, "implies"); len(impParts) == 2 {
		lhsSub := spidxZeroJSONWhereExprForDialect(impParts[0], dialect)
		rhsSub := spidxZeroJSONWhereExprForDialect(impParts[1], dialect)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub)
		}
	}
	if orParts := splitTopLevelBooleanWord(p, "or"); len(orParts) > 1 {
		var compiled []string
		for _, part := range orParts {
			if sub := spidxZeroJSONWhereExprForDialect(part, dialect); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return "(" + strings.Join(compiled, " OR ") + ")"
		}
	}
	if xorParts := splitTopLevelBooleanWord(p, "xor"); len(xorParts) == 2 {
		lhsSub := spidxZeroJSONWhereExprForDialect(xorParts[0], dialect)
		rhsSub := spidxZeroJSONWhereExprForDialect(xorParts[1], dialect)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub)
		}
	}
	if andParts := splitTopLevelBooleanWord(p, "and"); len(andParts) > 1 {
		var compiled []string
		for _, part := range andParts {
			if sub := spidxZeroJSONWhereExprForDialect(part, dialect); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return strings.Join(compiled, " AND ")
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(p); okIn {
		colExpr, _ := spidxZeroJSONColumnExpr(inLHS, dialect)
		quotedVals := make([]string, 0, len(inVals))
		for _, v := range inVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(p); okContains {
		colExpr, _ := spidxZeroJSONColumnExpr(contRHS, dialect)
		quotedVals := make([]string, 0, len(contVals))
		for _, v := range contVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if isRootSplitCharsBooleanExpr(p) {
		if expr, _, ok := tryCompileRootSplitCharsScalarExpr(p, dialect, false); ok {
			return expr
		}
	}

	if strings.HasSuffix(p, ".isDistinct()") {
		expr, _ := spidxZeroJSONColumnExpr(p, dialect)
		return expr
	}
	if (strings.Contains(p, ".subsetOf(") || strings.Contains(p, ".supersetOf(")) && strings.HasSuffix(p, ")") {
		expr, _ := spidxZeroJSONColumnExpr(p, dialect)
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
				return spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), dialect)
			case "allTrue":
				return spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.all(%s)", selBase, selCrit), dialect)
			case "anyFalse":
				if sub := spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.all(%s)", selBase, selCrit), dialect); sub != "" {
					return "NOT (" + sub + ")"
				}
			case "allFalse":
				if sub := spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), dialect); sub != "" {
					return "NOT (" + sub + ")"
				}
			}
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			switch fn {
			case "anyTrue":
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'true')", subQ)
			case "allTrue":
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'false')", subQ)
			case "anyFalse":
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'false')", subQ)
			case "allFalse":
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'true')", subQ)
			}
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		switch fn {
		case "anyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
		case "allTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'false')", sp)
		case "anyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'false')", sp)
		case "allFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value IS NULL OR sub.sp_value = '')", subQ)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				negOp := negateComparisonOp(cOp)
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					lenFn := "CHAR_LENGTH"
					if dialect == "sqlite" {
						lenFn = "LENGTH"
					}
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s(sub.sp_value) %s %s)", subQ, lenFn, negOp, trimmedRHS)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s %s)", subQ, negOp, strings.TrimSpace(cRHS))
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s '%s')", subQ, negOp, escapedVal)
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
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND (s.sp_value IS NULL OR s.sp_value = ''))", sp)
			}
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND (t.sp_value IS NULL OR t.sp_value = ''))", sp)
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
				lenFn := "CHAR_LENGTH"
				if dialect == "sqlite" {
					lenFn = "LENGTH"
				}
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND %s(s.sp_value) %s %s)", sp, lenFn, negOp, trimmedRHS)
				}
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND %s(t.sp_value) %s %s)", sp, lenFn, negOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value %s '%s')", sp, negOp, escapedVal)
			}
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value %s '%s')", sp, negOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			mods := parseSpidxCollectionModifiers(basePath)
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "sub.sp_value", dialect, mods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, pred)
			}
		}
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		if extTail == ".exists()" || extTail == "" {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s')", escapedURL)
		}
		if extTail == ".empty()" {
			return fmt.Sprintf("NOT (EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s'))", escapedURL)
		}
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if sysTail == ".exists()" || sysTail == "" {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys)
		}
		if sysTail == ".empty()" {
			return fmt.Sprintf("NOT (EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s'))", spSys, escapedSys)
		}
	}
	if strings.HasSuffix(p, ".toBoolean()") || strings.HasSuffix(p, ".hasValue()") || (strings.Contains(p, ".convertsTo") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".comparable(") && strings.HasSuffix(p, ")")) {
		colExpr, _ := spidxZeroJSONColumnExpr(p, dialect)
		return colExpr
	}
	if strings.HasSuffix(p, ".exists()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".exists()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			subQ, _ := spidxSubqueryForPath(rootPath)
			return fmt.Sprintf("EXISTS (%s LIMIT 1 OFFSET 1)", subQ)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("EXISTS (%s)", subQ)
		}
		switch fieldPath {
		case "valueQuantity", "valueQuantity.value":
			return "EXISTS (SELECT 1 FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity')"
		case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
			sp := "date"
			switch fieldPath {
			case "birthDate":
				sp = "birthdate"
			case "onsetDateTime":
				sp = "onset-date"
			case "authoredOn":
				sp = "authoredon"
			}
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s')", sp)
		case "subject", "patient":
			return "EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject'))"
		case "encounter", "context":
			return "EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = 'encounter')"
		case "name", "name.family", "family", "name.given", "given", "address":
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp)
		default:
			if spRef, refTail, okRef := parseReferenceCollectionPath(fieldPath); okRef {
				if targetType, rest, okRefKey := parseForEachGetReferenceKey(strings.TrimPrefix(refTail, ".")); okRefKey && rest == "" && targetType != "" {
					escapedType := strings.ReplaceAll(targetType, "'", "''")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s' AND ref.target_type = '%s')", spRef, escapedType)
				}
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s')", spRef)
			}
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp)
		}
	}
	if strings.HasSuffix(p, ".empty()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".empty()")])
		if sub := spidxZeroJSONWhereExprForDialect(fieldPath+".exists()", dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if idx := strings.LastIndex(p, ".matchesFull("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matchesFull(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matchesFull("):len(p)-1]), "'\"")
		rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("%s REGEXP '^%s$'", colExpr, escapedArg)
		}
		return fmt.Sprintf("%s ~ '^%s$'", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".matches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matches(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matches("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("%s REGEXP '%s'", colExpr, escapedArg)
		}
		return fmt.Sprintf("%s ~ '%s'", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".startsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".startsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".startsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%s%%'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%s%%')", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".contains("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".contains(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".contains("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%%%s%%'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%%%s%%')", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".endsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".endsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".endsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%%%s'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%%%s')", sp, escapedArg)
	}
	if strings.HasPrefix(p, "code.coding.exists(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[len("code.coding.exists(") : len(p)-1])
		if idx := strings.Index(inner, "code"); idx != -1 {
			if q1 := strings.IndexByte(inner[idx:], '\''); q1 != -1 {
				rest := inner[idx+q1+1:]
				if q2 := strings.IndexByte(rest, '\''); q2 != -1 {
					codeVal := strings.ReplaceAll(rest[:q2], "'", "''")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' AND t.sp_value = '%s')", codeVal)
				}
			}
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value IS NOT NULL AND sub.sp_value <> '')", subQ)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					lenFn := "CHAR_LENGTH"
					if dialect == "sqlite" {
						lenFn = "LENGTH"
					}
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s(sub.sp_value) %s %s)", subQ, lenFn, sqlOp, trimmedRHS)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s %s)", subQ, sqlOp, strings.TrimSpace(cRHS))
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s '%s')", subQ, sqlOp, escapedVal)
			}
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			sqlOp := cOp
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				lenFn := "CHAR_LENGTH"
				if dialect == "sqlite" {
					lenFn = "LENGTH"
				}
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND %s(s.sp_value) %s %s)", sp, lenFn, sqlOp, trimmedRHS)
				}
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND %s(t.sp_value) %s %s)", sp, lenFn, sqlOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value %s '%s')", sp, sqlOp, escapedVal)
			}
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value %s '%s')", sp, sqlOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			mods := parseSpidxCollectionModifiers(basePath)
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "sub.sp_value", dialect, mods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, pred)
			}
		}
	}
	if p == "active" || p == "deceasedBoolean" {
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
	}
	lhs, op, rhs, ok := parseViewWhereComparison(p)
	if !ok {
		return ""
	}
	trimmedRHS := strings.Trim(strings.TrimSpace(rhs), "'\"")
	escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
	if op == "~" || op == "!~" {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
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
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' AND t.sp_value = '%s')", escapedURL, escapedRHS)
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' AND t.sp_value = '%s')", escapedURL, escapedRHS)
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(lhs); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' AND t.sp_value = '%s')", spSys, escapedSys, escapedRHS)
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' AND t.sp_value = '%s')", spSys, escapedSys, escapedRHS)
	}
	_, _, _, isArithLHS := splitTopLevelArithmeticOp(lhs)

	if !strings.HasPrefix(strings.TrimSpace(rhs), "'") && (isArithLHS || strings.HasSuffix(lhs, ".count()") || strings.HasSuffix(lhs, ".sum()") || strings.HasSuffix(lhs, ".avg()") || strings.HasSuffix(lhs, ".min()") || strings.HasSuffix(lhs, ".max()") || strings.HasSuffix(lhs, ".length()") || strings.HasSuffix(lhs, ".precision()") || strings.HasSuffix(lhs, ".toInteger()") || strings.HasSuffix(lhs, ".toDecimal()") || strings.Contains(lhs, ".toQuantity(") || strings.Contains(lhs, ".indexOf(") || strings.HasSuffix(lhs, ".abs()") || strings.HasSuffix(lhs, ".ceiling()") || strings.HasSuffix(lhs, ".floor()") || strings.Contains(lhs, ".round(") || strings.HasSuffix(lhs, ".sqrt()") || strings.HasSuffix(lhs, ".exp()") || strings.HasSuffix(lhs, ".ln()") || strings.Contains(lhs, ".log(") || strings.Contains(lhs, ".power(") || strings.HasSuffix(lhs, ".truncate()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".select(") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(")) {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, trimmedRHS)
		}
	}
	_, _, hasSubLHS := parseTrailingSubscriptIndex(lhs)
	if hasSubLHS || len(splitTopLevelConcatOp(lhs)) > 1 || strings.HasPrefix(strings.ToLower(lhs), "coalesce(") || strings.HasPrefix(strings.ToLower(lhs), "iif(") || strings.Contains(lhs, ".join(") || strings.HasSuffix(lhs, ".last()") || strings.HasSuffix(lhs, ".single()") || strings.Contains(lhs, ".sort(") || strings.Contains(lhs, ".sortDesc(") || strings.Contains(lhs, ".distinct()") || strings.Contains(lhs, ".skip(") || strings.Contains(lhs, ".take(") || strings.Contains(lhs, ".tail()") || strings.Contains(lhs, ".split(") || strings.Contains(lhs, ".toChars()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".union(") || strings.Contains(lhs, ".combine(") || strings.Contains(lhs, ".intersect(") || strings.Contains(lhs, ".exclude(") || strings.Contains(lhs, ".lower(") || strings.Contains(lhs, ".upper(") || strings.Contains(lhs, ".trim(") || strings.HasSuffix(lhs, ".toString()") || strings.Contains(lhs, ".replace(") || strings.Contains(lhs, ".replaceMatches(") || strings.Contains(lhs, ".substring(") || strings.Contains(lhs, ".encode(") || strings.Contains(lhs, ".decode(") || strings.Contains(lhs, ".escape(") || strings.Contains(lhs, ".unescape(") || strings.Contains(lhs, ".where(") || strings.Contains(lhs, ".select(") {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", lhsExpr, sqlOp, escapedRHS)
	}
	if strings.HasSuffix(lhs, ".toDate()") || strings.HasSuffix(lhs, ".toDateTime()") || strings.HasSuffix(lhs, ".toTime()") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(") || strings.EqualFold(trimmedRHS, "today()") || strings.EqualFold(trimmedRHS, "now()") || strings.EqualFold(trimmedRHS, "timeOfDay()") {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
		rhsExpr := fmt.Sprintf("'%s'", escapedRHS)
		if strings.EqualFold(trimmedRHS, "today()") {
			rhsExpr = "CURRENT_DATE"
		} else if strings.EqualFold(trimmedRHS, "now()") {
			if dialect == "sqlite" {
				rhsExpr = "CURRENT_TIMESTAMP"
			} else {
				rhsExpr = "NOW()"
			}
		} else if strings.EqualFold(trimmedRHS, "timeOfDay()") {
			rhsExpr = "CURRENT_TIME"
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
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' AND q.sp_value %s %s)", sqlOp, trimmedRHS)
		}
	}
	switch lhs {
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		sp := "date"
		switch lhs {
		case "birthDate":
			sp = "birthdate"
		case "onsetDateTime":
			sp = "onset-date"
		case "authoredOn":
			sp = "authoredon"
		}
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s' AND d.sp_low %s '%s')", sp, sqlOp, escapedRHS)
	}

	sp := normalizeFHIRPathToSearchParam(lhs)
	if op == "!=" || op == "<>" {
		return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = '%s')", sp, escapedRHS)
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = '%s')", sp, escapedRHS)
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
