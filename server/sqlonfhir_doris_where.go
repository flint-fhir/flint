package server

import (
	"fmt"
	"strconv"
	"strings"
)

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
