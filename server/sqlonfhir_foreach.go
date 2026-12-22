package server

import (
	"fmt"
	"strconv"
	"strings"
)

func isModifiedForEachCollectionPath(forEachPath string) bool {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(forEachPath))
	if p == "" {
		return false
	}
	normP := normalizeSplitCharsPipeUnion(stripOuterParens(p))
	if chain, ok := parseSplitOrToCharsChain(normP); ok && isRootSplitChain(chain) {
		return true
	}
	if mods := parseSpidxCollectionModifiers(p); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
		return true
	}
	if strings.HasSuffix(p, ".toChars()") {
		return true
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		return true
	}
	return false
}

func buildSpidxForEachSubquery(forEachPath, dialect string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(forEachPath))
	normP := normalizeSplitCharsPipeUnion(stripOuterParens(p))
	if chain, ok := parseSplitOrToCharsChain(normP); ok && isRootSplitChain(chain) {
		if !chain.hasMods() && isScalarRootSplitChain(chain) && dialect != "sqlite" {
			colExpr, colSrc := spidxZeroJSONColumnExpr(chain.basePath, dialect)
			if chain.isToChars {
				return fmt.Sprintf("SELECT u AS sp_value FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u", colExpr), colSrc + ".toChars"
			}
			escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
			return fmt.Sprintf("SELECT u AS sp_value FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u", colExpr, escapedSep), colSrc + ".split"
		}
		baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, false)
		tr := chain.toTransform("splitChainArray", "", 0)
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, dialect)
		return fmt.Sprintf("SELECT sub.u AS sp_value FROM (%s) sub", subQ), baseSrc + chain.baseTag()
	}
	mods := parseSpidxCollectionModifiers(p)
	return buildModifiedSpidxSubquery(mods, dialect)
}

func replaceForEachFieldRefsWithThis(expr string) string {
	var b strings.Builder
	inQuote := false
	i := 0
	isIdentChar := func(ch byte) bool {
		return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '$'
	}
	for i < len(expr) {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			b.WriteByte(ch)
			i++
			continue
		}
		if inQuote {
			b.WriteByte(ch)
			i++
			continue
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			prevOK := i == 0 || !isIdentChar(expr[i-1])
			j := i
			for j < len(expr) && isIdentChar(expr[j]) {
				j++
			}
			word := expr[i:j]
			if prevOK && (word == "value" || word == "family" || word == "given" || word == "code" || word == "text" || word == "display") {
				b.WriteString("$this")
				i = j
				continue
			}
			b.WriteString(word)
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isReferenceForEachPath(forEachPath string) (string, bool) {
	fe := strings.TrimSpace(forEachPath)
	switch fe {
	case "generalPractitioner", "general-practitioner":
		return "general-practitioner", true
	case "performer":
		return "performer", true
	case "participant", "participant.individual", "participant.actor":
		return "participant", true
	case "author":
		return "author", true
	case "careTeam", "care-team":
		return "care-team", true
	case "basedOn", "based-on":
		return "based-on", true
	case "partOf", "part-of":
		return "part-of", true
	case "requester":
		return "requester", true
	case "location":
		return "location", true
	case "result":
		return "result", true
	case "specimen":
		return "specimen", true
	case "payor":
		return "payor", true
	case "beneficiary":
		return "beneficiary", true
	case "actor":
		return "actor", true
	case "link", "link.other":
		return "link", true
	}
	return "", false
}

func parseReferenceCollectionPath(base string) (spName string, refTail string, ok bool) {
	b := strings.TrimSpace(base)
	for _, prefix := range []string{
		"generalPractitioner", "general-practitioner",
		"participant.individual", "participant.actor", "participant",
		"performer", "author", "careTeam", "care-team",
		"basedOn", "based-on", "partOf", "part-of",
		"requester", "location", "result", "specimen", "payor", "beneficiary", "actor",
		"link.other", "link",
	} {
		if b == prefix || strings.HasPrefix(b, prefix+".") {
			sp, _ := isReferenceForEachPath(prefix)
			tail := ""
			if len(b) > len(prefix) {
				tail = strings.Replace(b[len(prefix):], ".first()", "", 1)
			}
			tailTrim := strings.TrimPrefix(tail, ".")
			if tail == "" || tailTrim == "reference" || tailTrim == "type" {
				return sp, tail, true
			}
			if _, rest, okKey := parseForEachGetReferenceKey(tailTrim); okKey && rest == "" {
				return sp, tail, true
			}
			return "", "", false
		}
	}
	return "", "", false
}

func forEachRefFullExpr(valExpr, sysExpr, dialect string) string {
	if dialect == "doris" && strings.HasPrefix(valExpr, "SPLIT_PART(") && strings.HasSuffix(valExpr, ", '/', 2)") {
		tokName := strings.TrimSuffix(strings.TrimPrefix(valExpr, "SPLIT_PART("), ", '/', 2)")
		return fmt.Sprintf("SPLIT_PART(%s, '=', 2)", tokName)
	}
	return fmt.Sprintf("(%s || '/' || %s)", sysExpr, valExpr)
}

func isForEachRefTargetValExpr(valExpr string) bool {
	return strings.HasSuffix(valExpr, ".target_id") || (strings.HasPrefix(valExpr, "SPLIT_PART(") && strings.HasSuffix(valExpr, ", '/', 2)"))
}

func parseForEachGetReferenceKey(t string) (targetType string, rest string, ok bool) {
	s := strings.TrimSpace(t)
	for _, pfx := range []string{"$this.", "reference."} {
		if strings.HasPrefix(s, pfx) {
			s = strings.TrimSpace(s[len(pfx):])
		}
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "getreferencekey(") {
		return "", "", false
	}
	closeIdx := findMatchingCloseParen(s, len("getReferenceKey"))
	if closeIdx < 0 {
		return "", "", false
	}
	arg := strings.TrimSpace(s[len("getReferenceKey")+1 : closeIdx])
	if len(arg) >= 2 && arg[0] == '\'' && arg[len(arg)-1] == '\'' {
		arg = arg[1 : len(arg)-1]
	}
	after := strings.TrimSpace(s[closeIdx+1:])
	return arg, after, true
}

func isAlreadyNumericForEachSQL(sqlExpr string) bool {
	s := strings.TrimSpace(sqlExpr)
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	upper := strings.ToUpper(s)
	for _, pfx := range []string{
		"CAST(", "CHAR_LENGTH(", "LENGTH(", "ABS(", "CEIL(", "FLOOR(",
		"TRUNC(", "TRUNCATE(", "ROUND(", "SQRT(", "EXP(", "LN(", "LOG(",
		"POWER(", "POW(", "MOD(", "(LOCATE(", "(STRPOS(", "(INSTR(",
		"ARRAY_SIZE(", "ARRAY_SUM(", "ARRAY_AVG(", "ARRAY_MIN(", "ARRAY_MAX(", "COALESCE(ARRAY_SUM(",
		"COALESCE(ARRAY_LENGTH(", "GREATEST(", "MAX(", "(SELECT COUNT(", "(SELECT COALESCE(SUM(",
		"(SELECT AVG(", "(SELECT MIN(", "(SELECT MAX(", "(CASE WHEN ",
		"R.VALUE_QUANTITY", "R.PRIMARY_QUANTITY", "(SELECT Q.SP_VALUE",
	} {
		if strings.HasPrefix(upper, pfx) {
			return true
		}
	}
	if strings.HasPrefix(s, "(") && (strings.Contains(s, " + ") || strings.Contains(s, " - ") || strings.Contains(s, " * ") || strings.Contains(s, " / ")) {
		return true
	}
	return false
}

func forEachElemSelectSQL(tail, valExpr, sysExpr, dialect string) (string, bool) {
	t := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(tail))))
	if strings.HasPrefix(t, "split(") || strings.HasPrefix(t, "toChars()") {
		t = "$this." + t
	}
	if t == "" || t == "$this" || t == "value" || t == "family" || t == "given" || t == "code" || t == "text" || t == "display" {
		return valExpr, true
	}
	if t == "{}" || strings.EqualFold(t, "null") {
		return "NULL", true
	}
	if strings.HasPrefix(t, "'") && strings.HasSuffix(t, "'") {
		return t, true
	}
	if _, err := strconv.ParseFloat(t, 64); err == nil {
		return t, true
	}
	if isPureRootResourceExpr(t) {
		rootTail, _ := stripRootResourceEnvPrefix(t)
		if dialect == "doris" {
			sqlExpr, _ := dorisZeroJSONColumnExpr(rootTail, true)
			return sqlExpr, true
		}
		sqlExpr, _ := spidxZeroJSONColumnExpr(rootTail, dialect)
		return sqlExpr, true
	}
	lowerT := strings.ToLower(t)
	if strings.HasPrefix(lowerT, "iif(") && strings.HasSuffix(t, ")") && findMatchingCloseParen(t, 3) == len(t)-1 {
		args := splitTopLevelCommaArgs(t[4 : len(t)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := forEachElemWhereSQL(args[0], "", valExpr, sysExpr, dialect)
			trueSQL, okTrue := forEachElemSelectSQL(args[1], valExpr, sysExpr, dialect)
			falseSQL := "NULL"
			okFalse := true
			if len(args) == 3 {
				falseSQL, okFalse = forEachElemSelectSQL(args[2], valExpr, sysExpr, dialect)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueSQL, falseSQL), true
			}
		}
	}
	if strings.HasPrefix(lowerT, "coalesce(") && strings.HasSuffix(t, ")") && findMatchingCloseParen(t, 8) == len(t)-1 {
		args := splitTopLevelCommaArgs(t[9 : len(t)-1])
		if len(args) >= 2 {
			exprs := make([]string, 0, len(args))
			allOK := true
			for _, a := range args {
				ce, okA := forEachElemSelectSQL(a, valExpr, sysExpr, dialect)
				if !okA {
					allOK = false
					break
				}
				if !strings.HasPrefix(strings.TrimSpace(a), "'") && ce != "NULL" {
					ce = fmt.Sprintf("NULLIF(%s, '')", ce)
				}
				exprs = append(exprs, ce)
			}
			if allOK {
				return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), true
			}
		}
	}
	if concatParts := splitTopLevelConcatOp(t); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		allOK := true
		for _, cp := range concatParts {
			ce, okC := forEachElemSelectSQL(cp, valExpr, sysExpr, dialect)
			if !okC {
				allOK = false
				break
			}
			if !strings.HasPrefix(strings.TrimSpace(cp), "'") {
				ce = fmt.Sprintf("COALESCE(%s, '')", ce)
			}
			exprs = append(exprs, ce)
		}
		if allOK {
			if dialect == "doris" {
				return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), true
			}
			return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), true
		}
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(t); ok {
		lSQL, okL := forEachElemSelectSQL(lhsArith, valExpr, sysExpr, dialect)
		rSQL, okR := forEachElemSelectSQL(rhsArith, valExpr, sysExpr, dialect)
		if okL && okR {
			switch opArith {
			case "div":
				if dialect == "doris" {
					return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), true
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), true
				}
				return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), true
			case "mod":
				if dialect == "doris" {
					return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), true
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), true
				}
				return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), true
			default:
				castType := "DOUBLE PRECISION"
				switch dialect {
				case "doris":
					castType = "DOUBLE"
				case "sqlite":
					castType = "REAL"
				}
				if !isAlreadyNumericForEachSQL(lSQL) {
					lSQL = fmt.Sprintf("CAST(%s AS %s)", lSQL, castType)
				}
				if !isAlreadyNumericForEachSQL(rSQL) {
					rSQL = fmt.Sprintf("CAST(%s AS %s)", rSQL, castType)
				}
				return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), true
			}
		}
	}
	if baseExpr, transforms, okChain := splitTrailingElemMethodChain(t); okChain {
		if baseSQL, okB := forEachElemSelectSQL(baseExpr, valExpr, sysExpr, dialect); okB {
			return applySpidxElemTransforms(baseSQL, transforms, dialect), true
		}
	}
	if targetType, rest, okRefKey := parseForEachGetReferenceKey(t); okRefKey {
		baseKeyExpr := valExpr
		if targetType != "" {
			escapedType := strings.ReplaceAll(targetType, "'", "''")
			baseKeyExpr = fmt.Sprintf("CASE WHEN %s = '%s' THEN %s ELSE NULL END", sysExpr, escapedType, valExpr)
		}
		if rest == "" {
			return baseKeyExpr, true
		}
		if strings.HasPrefix(rest, ".") {
			if sqlExpr, _, ok := buildElemSelectExprSQL("$this"+rest, baseKeyExpr, dialect); ok {
				return sqlExpr, true
			}
		}
	}
	if t == "reference" {
		if isForEachRefTargetValExpr(valExpr) {
			return forEachRefFullExpr(valExpr, sysExpr, dialect), true
		}
		return valExpr, true
	}
	if strings.HasPrefix(t, "reference.") {
		refExpr := valExpr
		if isForEachRefTargetValExpr(valExpr) {
			refExpr = forEachRefFullExpr(valExpr, sysExpr, dialect)
		}
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("reference."):], refExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if t == "system" || t == "type" {
		return sysExpr, true
	}
	if strings.HasPrefix(t, "system.") {
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("system."):], sysExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if strings.HasPrefix(t, "type.") {
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("type."):], sysExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	for _, fp := range []string{"value.", "family.", "given.", "code.", "text.", "display."} {
		if strings.HasPrefix(t, fp) {
			if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len(fp):], valExpr, dialect); ok {
				return sqlExpr, true
			}
		}
	}
	if sqlExpr, _, ok := buildElemSelectExprSQL(t, valExpr, dialect); ok {
		return sqlExpr, true
	}
	if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t, valExpr, dialect); ok {
		return sqlExpr, true
	}
	if norm := replaceForEachFieldRefsWithThis(t); norm != t {
		if sqlExpr, _, ok := buildElemSelectExprSQL(norm, valExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if predSQL, okPred := forEachElemWhereSQL(t, "", valExpr, sysExpr, dialect); okPred {
		return predSQL, true
	}
	return "", false
}

func dorisForEachTokenExprsWithAlias(forEachPath string, aliasIdx int) (valExpr, sysExpr string) {
	fe := strings.TrimSpace(forEachPath)
	_, tokAlias := forEachDorisAliases(aliasIdx)
	valExpr = fmt.Sprintf("SPLIT_PART(%s, '|', 2)", tokAlias)
	sysExpr = fmt.Sprintf("SPLIT_PART(SPLIT_PART(%s, '=', 2), '|', 1)", tokAlias)
	if isModifiedForEachCollectionPath(fe) {
		valExpr = tokAlias
	} else if _, okRef := isReferenceForEachPath(fe); okRef {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '/', 2)", tokAlias)
		sysExpr = fmt.Sprintf("SPLIT_PART(SPLIT_PART(%s, '=', 2), '/', 1)", tokAlias)
	} else if _, _, _, okSys := parseSystemFilteredTokenPath(fe); okSys {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '|', 2)", tokAlias)
	} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") || strings.HasPrefix(fe, "telecom") {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '=', 2)", tokAlias)
	}
	return valExpr, sysExpr
}

func spidxForEachTokenExprsWithAlias(forEachPath, dialect string, aliasIdx int) (valExpr, sysExpr string) {
	fe := strings.TrimSpace(forEachPath)
	alias := forEachSpidxAlias(aliasIdx)
	if _, okRef := isReferenceForEachPath(fe); okRef {
		return alias + ".target_id", alias + ".target_type"
	}
	return alias + ".sp_value", alias + ".sp_system"
}

func buildDorisForEachLateralClause(forEachPath string, forEachOuter bool) string {
	return buildDorisForEachLateralClauseWithAlias(forEachPath, forEachOuter, 1)
}

func buildDorisForEachLateralClauseWithAlias(forEachPath string, forEachOuter bool, aliasIdx int) string {
	fe := strings.TrimSpace(forEachPath)
	if fe == "" {
		return ""
	}
	tblAlias, tokAlias := forEachDorisAliases(aliasIdx)
	explodeFunc := "EXPLODE"
	if forEachOuter {
		explodeFunc = "OUTER EXPLODE"
	}
	if isModifiedForEachCollectionPath(fe) {
		collExpr, _ := dorisZeroJSONCollectionColumnExpr(fe)
		return fmt.Sprintf(" LATERAL VIEW %s(%s) %s AS %s", explodeFunc, collExpr, tblAlias, tokAlias)
	}
	if spRef, okRef := isReferenceForEachPath(fe); okRef {
		return fmt.Sprintf(" LATERAL VIEW %s(ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens)) %s AS %s", explodeFunc, spRef, tblAlias, tokAlias)
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(fe); okSys && (sysTail == "" || sysTail == ".value") {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf(" LATERAL VIEW %s(ARRAY_FILTER(x -> x LIKE '%s=%s|%%', r.code_tokens)) %s AS %s", explodeFunc, spSys, escapedSys, tblAlias, tokAlias)
	}
	arrCol := "r.code_tokens"
	if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") || strings.HasPrefix(fe, "telecom") {
		arrCol = "r.string_tokens"
	}
	return fmt.Sprintf(" LATERAL VIEW %s(%s) %s AS %s", explodeFunc, arrCol, tblAlias, tokAlias)
}

func buildSpidxForEachJoinClause(forEachPath string, forEachOuter bool, dialect string) string {
	return buildSpidxForEachJoinClauseWithAlias(forEachPath, forEachOuter, dialect, 1)
}

func buildSpidxForEachJoinClauseWithAlias(forEachPath string, forEachOuter bool, dialect string, aliasIdx int) string {
	fe := strings.TrimSpace(forEachPath)
	if fe == "" {
		return ""
	}
	alias := forEachSpidxAlias(aliasIdx)
	joinType := "INNER JOIN"
	if forEachOuter {
		joinType = "LEFT JOIN"
	}
	if isModifiedForEachCollectionPath(fe) {
		subQ, _ := buildSpidxForEachSubquery(fe, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf(" %s (%s) %s ON 1=1", joinType, subQ, alias)
		}
		return fmt.Sprintf(" %s LATERAL (%s) %s ON TRUE", joinType, subQ, alias)
	}
	if spRef, okRef := isReferenceForEachPath(fe); okRef {
		return fmt.Sprintf(" %s spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = '%s'", joinType, alias, alias, alias, alias, alias, spRef)
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(fe); okSys && (sysTail == "" || sysTail == ".value") {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf(" %s spidx_token %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = '%s' AND %s.sp_system = '%s'", joinType, alias, alias, alias, alias, alias, spSys, alias, escapedSys)
	}
	feTable := "spidx_token"
	feSpCond := fmt.Sprintf("%s.sp_name = '%s'", alias, normalizeFHIRPathToSearchParam(fe))
	if fe == "name" {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name IN ('family', 'given', 'name')", alias)
	} else if strings.HasPrefix(fe, "name.") || fe == "given" || fe == "family" {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name = '%s'", alias, normalizeFHIRPathToSearchParam(fe))
	} else if strings.HasPrefix(fe, "address") {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name = 'address'", alias)
	}
	return fmt.Sprintf(" %s %s %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s", joinType, feTable, alias, alias, alias, alias, feSpCond)
}
