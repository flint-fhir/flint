package server

import (
	"fmt"
	"strconv"
	"strings"
)

func forEachElemWhereSQL(rawExpr, forEachPath, valExpr, sysExpr, dialect string) (string, bool) {
	c := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(rawExpr))))
	if c == "" {
		return "", false
	}
	if strings.HasPrefix(c, "not(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		inner := strings.TrimSpace(c[4 : len(c)-1])
		if sub, ok := forEachElemWhereSQL(inner, forEachPath, valExpr, sysExpr, dialect); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if strings.HasSuffix(c, ".not()") {
		inner := strings.TrimSpace(c[:len(c)-len(".not()")])
		if sub, ok := forEachElemWhereSQL(inner, forEachPath, valExpr, sysExpr, dialect); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if impParts := splitTopLevelBooleanWord(c, "implies"); len(impParts) == 2 {
		lSub, okL := forEachElemWhereSQL(impParts[0], forEachPath, valExpr, sysExpr, dialect)
		rSub, okR := forEachElemWhereSQL(impParts[1], forEachPath, valExpr, sysExpr, dialect)
		if okL && okR {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lSub, rSub), true
		}
	}
	if orParts := splitTopLevelBooleanWord(c, "or"); len(orParts) > 1 {
		compiled := make([]string, 0, len(orParts))
		for _, part := range orParts {
			sub, ok := forEachElemWhereSQL(part, forEachPath, valExpr, sysExpr, dialect)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " OR ") + ")", true
	}
	if xorParts := splitTopLevelBooleanWord(c, "xor"); len(xorParts) == 2 {
		lSub, okL := forEachElemWhereSQL(xorParts[0], forEachPath, valExpr, sysExpr, dialect)
		rSub, okR := forEachElemWhereSQL(xorParts[1], forEachPath, valExpr, sysExpr, dialect)
		if okL && okR {
			return fmt.Sprintf("((%s) <> (%s))", lSub, rSub), true
		}
	}
	if andParts := splitTopLevelBooleanWord(c, "and"); len(andParts) > 1 {
		compiled := make([]string, 0, len(andParts))
		for _, part := range andParts {
			sub, ok := forEachElemWhereSQL(part, forEachPath, valExpr, sysExpr, dialect)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " AND ") + ")", true
	}

	if rootPred, okRoot := stripRootResourceEnvPrefix(c); okRoot && isPureRootWhereExpr(c) {
		if dialect == "doris" {
			if wSQL := dorisZeroJSONWhereExpr(rootPred, true); wSQL != "" {
				return wSQL, true
			}
		} else {
			if wSQL := spidxZeroJSONWhereExprForDialect(rootPred, dialect); wSQL != "" {
				return wSQL, true
			}
		}
	}

	fe := strings.TrimSpace(forEachPath)
	if fe != "" {
		if strings.HasPrefix(c, fe+".") {
			c = strings.TrimSpace(c[len(fe)+1:])
		} else if c == fe {
			c = "$this"
		} else if strings.HasPrefix(c, fe+" ") {
			c = "$this" + c[len(fe):]
		}
	}
	if strings.HasPrefix(c, "split(") || strings.HasPrefix(c, "toChars()") {
		c = "$this." + c
	}

	if targetType, rest, okRefKey := parseForEachGetReferenceKey(c); okRefKey {
		keyExpr := valExpr
		if targetType != "" {
			escapedType := strings.ReplaceAll(targetType, "'", "''")
			keyExpr = fmt.Sprintf("CASE WHEN %s = '%s' THEN %s ELSE NULL END", sysExpr, escapedType, valExpr)
		}
		if rest == ".exists()" || rest == ".hasValue()" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("(%s = '%s' AND %s IS NOT NULL AND %s <> '')", sysExpr, escapedType, valExpr, valExpr), true
			}
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
		}
		if rest == ".empty()" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("(%s IS NULL OR %s <> '%s' OR %s IS NULL OR %s = '')", sysExpr, sysExpr, escapedType, valExpr, valExpr), true
			}
			return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
		}
		refKeyPred := "$this" + rest
		if rest != "" && rest[0] != '.' && rest[0] != '=' && rest[0] != '!' && rest[0] != '~' {
			refKeyPred = "$this " + rest
		}
		if sqlPred, ok := buildElemWherePredicateSQL(refKeyPred, keyExpr, dialect, false); ok {
			return sqlPred, true
		}
	}

	if c == "system.exists()" || c == "system.hasValue()" || c == "type.exists()" || c == "type.hasValue()" {
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", sysExpr, sysExpr), true
	}
	if c == "system.empty()" || c == "type.empty()" {
		return fmt.Sprintf("(%s IS NULL OR %s = '')", sysExpr, sysExpr), true
	}
	for _, sysField := range []string{"system", "type"} {
		if strings.HasPrefix(c, sysField) && (len(c) == len(sysField) || c[len(sysField)] == '.' || c[len(sysField)] == ' ' || c[len(sysField)] == '=' || c[len(sysField)] == '!' || c[len(sysField)] == '~') {
			sysPred := "$this" + c[len(sysField):]
			if sqlPred, ok := buildElemWherePredicateSQL(sysPred, sysExpr, dialect, false); ok {
				return sqlPred, true
			}
		}
	}
	if strings.HasPrefix(c, "reference") && (len(c) == len("reference") || c[len("reference")] == '.' || c[len("reference")] == ' ' || c[len("reference")] == '=' || c[len("reference")] == '!' || c[len("reference")] == '~') {
		refExpr := valExpr
		if isForEachRefTargetValExpr(valExpr) {
			refExpr = forEachRefFullExpr(valExpr, sysExpr, dialect)
		}
		if c == "reference.exists()" || c == "reference.hasValue()" {
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
		}
		if c == "reference.empty()" {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
		}
		refPred := "$this" + c[len("reference"):]
		if sqlPred, ok := buildElemWherePredicateSQL(refPred, refExpr, dialect, false); ok {
			return sqlPred, true
		}
	}

	switch c {
	case "$this.exists()", "$this.hasValue()", "value.exists()", "value.hasValue()", "code.exists()", "code.hasValue()", "family.exists()", "family.hasValue()", "given.exists()", "given.hasValue()", "text.exists()", "display.exists()":
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
	case "$this.empty()", "value.empty()", "code.empty()", "family.empty()", "given.empty()", "text.empty()", "display.empty()":
		return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
	}

	norm := replaceForEachFieldRefsWithThis(c)
	if sqlPred, ok := buildElemWherePredicateSQL(norm, valExpr, dialect, false); ok {
		return sqlPred, true
	}
	if sqlPred, ok := buildForEachCompositeWhereSQL(c, valExpr, sysExpr, dialect); ok {
		return sqlPred, true
	}
	return "", false
}

func isSplitOrToCharsBoolChainExpr(c string) bool {
	if !strings.Contains(c, ".split(") && !strings.Contains(c, ".toChars()") {
		return false
	}
	for _, suf := range []string{".exists()", ".empty()", ".allTrue()", ".anyTrue()", ".allFalse()", ".anyFalse()"} {
		if strings.HasSuffix(c, suf) {
			return true
		}
	}
	for _, call := range []string{".exists(", ".all(", ".subsetOf(", ".supersetOf("} {
		if strings.Contains(c, call) && strings.HasSuffix(c, ")") {
			return true
		}
	}
	return false
}

func buildForEachCompositeWhereSQL(c, valExpr, sysExpr, dialect string) (string, bool) {
	if isSplitOrToCharsBoolChainExpr(c) {
		if baseExpr, transforms, okChain := splitTrailingElemMethodChain(c); okChain {
			if baseSQL, okB := forEachElemSelectSQL(baseExpr, valExpr, sysExpr, dialect); okB {
				return applySpidxElemTransforms(baseSQL, transforms, dialect), true
			}
		}
	}
	for _, exSuf := range []string{".exists()", ".hasValue()"} {
		if strings.HasSuffix(c, exSuf) {
			if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:len(c)-len(exSuf)]), valExpr, sysExpr, dialect); okL {
				return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", lhsSQL, lhsSQL), true
			}
		}
	}
	if strings.HasSuffix(c, ".empty()") {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:len(c)-len(".empty()")]), valExpr, sysExpr, dialect); okL {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", lhsSQL, lhsSQL), true
		}
	}
	if strings.HasSuffix(c, ".toBoolean()") || strings.HasSuffix(c, ".isDistinct()") || (strings.Contains(c, ".convertsTo") && strings.HasSuffix(c, ")")) || (strings.Contains(c, ".comparable(") && strings.HasSuffix(c, ")")) {
		if lhsSQL, okL := forEachElemSelectSQL(c, valExpr, sysExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(c); okIn {
		if lhsSQL, okL := forEachElemSelectSQL(inLHS, valExpr, sysExpr, dialect); okL {
			quotedVals := make([]string, 0, len(inVals))
			for _, v := range inVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", lhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(c); okContains {
		if rhsSQL, okR := forEachElemSelectSQL(contRHS, valExpr, sysExpr, dialect); okR {
			quotedVals := make([]string, 0, len(contVals))
			for _, v := range contVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", rhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if idx := strings.LastIndex(c, ".startsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".startsWith(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".startsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".endsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".endsWith(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".endsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".contains("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".contains(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".contains("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".matchesFull("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matchesFull(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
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
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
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
		if lhsSQL, okL := forEachElemSelectSQL(cLHS, valExpr, sysExpr, dialect); okL {
			trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
			escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
			if cOp == "~" || cOp == "!~" {
				cmpOp := "="
				if cOp == "!~" {
					cmpOp = "<>"
				}
				if !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
						return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsSQL, cmpOp, trimmedRHS), true
					}
				}
				return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsSQL, cmpOp, escapedRHS), true
			}
			sqlOp := cOp
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			if !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, trimmedRHS), true
				}
				if rhsSQL, okR := forEachElemSelectSQL(cRHS, valExpr, sysExpr, dialect); okR {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, rhsSQL), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", lhsSQL, sqlOp, escapedRHS), true
		}
	}
	return "", false
}

func dorisZeroJSONForEachColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, isCore bool) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 && (p == fe || strings.HasPrefix(p, fe+".")) {
		_, tokAlias := forEachDorisAliases(aliasIdx)
		valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fe, aliasIdx)
		tail := "$this"
		if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemSelectSQL(tail, valExpr, sysExpr, "doris"); ok {
			return sqlExpr, tokAlias
		}
		return valExpr, tokAlias
	}
	return dorisZeroJSONColumnExpr(fhirPath, isCore)
}

func spidxZeroJSONForEachColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, dialect string) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 && (p == fe || strings.HasPrefix(p, fe+".")) {
		feTable := "spidx_token"
		if isModifiedForEachCollectionPath(fe) {
			_, feTable = buildSpidxForEachSubquery(fe, dialect)
		} else if _, okRef := isReferenceForEachPath(fe); okRef {
			feTable = "spidx_reference"
		} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") {
			feTable = "spidx_string"
		}
		valExpr, sysExpr := spidxForEachTokenExprsWithAlias(fe, dialect, aliasIdx)
		tail := "$this"
		if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemSelectSQL(tail, valExpr, sysExpr, dialect); ok {
			return sqlExpr, feTable
		}
		return valExpr, feTable
	}
	return spidxZeroJSONColumnExpr(fhirPath, dialect)
}

func forEachElemCollectionSQL(tail, valExpr, sysExpr, dialect string) (string, bool) {
	t := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(tail))))
	if t == "" {
		return "", false
	}
	if strings.HasPrefix(t, "split(") || strings.HasPrefix(t, "toChars()") {
		t = "$this." + t
	}
	if isPureRootResourceExpr(t) {
		rootTail, _ := stripRootResourceEnvPrefix(t)
		if dialect == "doris" {
			sqlExpr, _ := dorisZeroJSONCollectionColumnExpr(rootTail)
			return sqlExpr, true
		}
		sqlExpr, _ := spidxZeroJSONCollectionColumnExpr(rootTail, dialect)
		return sqlExpr, true
	}
	if chain, okChain := parseSplitOrToCharsChain(t); okChain {
		if baseSQL, okB := forEachElemSelectSQL(chain.basePath, valExpr, sysExpr, dialect); okB {
			tr := chain.toTransform("splitChainArray", "", 0)
			switch dialect {
			case "doris":
				return buildDorisSplitChainArray(baseSQL, tr), true
			case "sqlite":
				_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "sqlite")
				return fmt.Sprintf("(SELECT json_group_array(sub.u) FROM (%s) sub)", subQ), true
			default:
				if !chain.hasMods() {
					if chain.isToChars {
						return fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", baseSQL), true
					}
					escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
					return fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", baseSQL, escapedSep), true
				}
				_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "postgres")
				emptyArr := "ARRAY[]::text[]"
				if chain.isNumProj {
					emptyArr = "ARRAY[]::double precision[]"
				} else if chain.isBoolProj {
					emptyArr = "ARRAY[]::boolean[]"
				}
				return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.u), %s) FROM (%s) sub)", emptyArr, subQ), true
			}
		}
	}
	return "", false
}

func dorisZeroJSONForEachCollectionColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, isCore bool) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 {
		_, tokAlias := forEachDorisAliases(aliasIdx)
		valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fe, aliasIdx)
		tail := p
		if p == fe {
			tail = "$this"
		} else if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemCollectionSQL(tail, valExpr, sysExpr, "doris"); ok {
			return sqlExpr, tokAlias + "[]"
		}
	}
	return dorisZeroJSONCollectionColumnExprWithCore(fhirPath, isCore)
}

func spidxZeroJSONForEachCollectionColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, dialect string) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 {
		feTable := "spidx_token"
		if isModifiedForEachCollectionPath(fe) {
			_, feTable = buildSpidxForEachSubquery(fe, dialect)
		} else if _, okRef := isReferenceForEachPath(fe); okRef {
			feTable = "spidx_reference"
		} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") {
			feTable = "spidx_string"
		}
		valExpr, sysExpr := spidxForEachTokenExprsWithAlias(fe, dialect, aliasIdx)
		tail := p
		if p == fe {
			tail = "$this"
		} else if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemCollectionSQL(tail, valExpr, sysExpr, dialect); ok {
			return sqlExpr, feTable + "[]"
		}
	}
	return spidxZeroJSONCollectionColumnExpr(fhirPath, dialect)
}
