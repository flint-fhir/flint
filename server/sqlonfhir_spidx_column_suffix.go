package server

import (
	"fmt"
	"strings"
)

func spidxZeroJSONColumnExprSuffix(p, dialect string) (string, string) {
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
