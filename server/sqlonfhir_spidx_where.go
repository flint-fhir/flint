package server

import (
	"fmt"
	"strconv"
	"strings"
)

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
