package server

import (
	"fmt"
	"strings"
)

func isScalarRootSplitBasePath(basePath string) bool {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(basePath)))
	if p == "" || p == "$this" || strings.HasPrefix(p, "$this.") {
		return false
	}
	if (strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'")) || (strings.HasPrefix(p, "\"") && strings.HasSuffix(p, "\"")) {
		return true
	}
	if len(splitTopLevelConcatOp(p)) > 1 {
		return true
	}
	lowerP := strings.ToLower(p)
	if (strings.HasPrefix(lowerP, "iif(") || strings.HasPrefix(lowerP, "coalesce(")) && strings.HasSuffix(p, ")") {
		return true
	}
	if strings.HasSuffix(p, ".first()") || strings.HasSuffix(p, ".last()") || strings.HasSuffix(p, ".single()") {
		return true
	}
	if _, _, okSub := parseTrailingSubscriptIndex(p); okSub {
		return true
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		return true
	}
	for _, suf := range []string{".lower()", ".upper()", ".trim()", ".toString()"} {
		if strings.HasSuffix(p, suf) {
			return isScalarRootSplitBasePath(strings.TrimSpace(p[:len(p)-len(suf)]))
		}
	}
	for _, call := range []string{".replace(", ".replaceMatches(", ".substring(", ".encode(", ".decode(", ".escape(", ".unescape("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(call)-1) == len(p)-1 {
			return isScalarRootSplitBasePath(strings.TrimSpace(p[:idx]))
		}
	}
	switch p {
	case "id", "getResourceKey()",
		"birthDate", "effectiveDateTime", "effectivePeriod.start", "effectivePeriod.end", "onsetDateTime", "abatementDateTime", "authoredOn", "issued",
		"gender", "status", "intent", "priority", "actuality",
		"code.coding.code", "code.coding.system",
		"valueQuantity.unit", "valueQuantity.code", "valueQuantity.system",
		"component.valueQuantity.unit", "component.valueQuantity.code", "component.valueQuantity.system",
		"subject.getReferenceKey('Patient')", "subject.getReferenceKey()",
		"patient.getReferenceKey('Patient')", "patient.getReferenceKey()",
		"encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()",
		"context.getReferenceKey('Encounter')", "context.getReferenceKey()":
		return true
	}
	return strings.EqualFold(p, "today()") || strings.EqualFold(p, "now()") || strings.EqualFold(p, "timeofday()")
}

func isScalarRootSplitChain(c splitCharsModChain) bool {
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		return isScalarRootSplitChain(*c.lhsChain) && isScalarRootSplitChain(*c.rhsChain)
	}
	return isScalarRootSplitBasePath(c.basePath)
}

func isRootSplitBasePath(basePath string) bool {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(basePath)))
	if p == "" || p == "$this" || strings.HasPrefix(p, "$this.") || p == "x" || strings.HasPrefix(p, "x.") {
		return false
	}
	switch p {
	case "value", "system", "reference", "type", "text", "display":
		return false
	}
	return true
}

func isRootSplitChain(c splitCharsModChain) bool {
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		return isRootSplitChain(*c.lhsChain) && isRootSplitChain(*c.rhsChain)
	}
	return isRootSplitBasePath(c.basePath)
}

func bindRootSplitChainBaseExprs(c *splitCharsModChain, dialect string, isCore bool) (string, string) {
	if c == nil {
		return "", ""
	}
	if c.setOther != nil {
		bindRootSplitChainBaseExprs(c.setOther, dialect, isCore)
	}
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		lhsSQL, lhsSrc := bindRootSplitChainBaseExprs(c.lhsChain, dialect, isCore)
		bindRootSplitChainBaseExprs(c.rhsChain, dialect, isCore)
		return lhsSQL, lhsSrc
	}
	if isScalarRootSplitBasePath(c.basePath) {
		var sqlExpr, srcTag string
		if dialect == "doris" {
			sqlExpr, srcTag = dorisZeroJSONColumnExpr(c.basePath, isCore)
		} else {
			sqlExpr, srcTag = spidxZeroJSONColumnExpr(c.basePath, dialect)
		}
		c.overrideExpr = sqlExpr
		return sqlExpr, srcTag
	}
	if dialect == "doris" {
		collSQL, collSrc := dorisZeroJSONCollectionColumnExprWithCore(c.basePath, isCore)
		c.overrideCollExpr = collSQL
		return collSQL, strings.TrimSuffix(collSrc, "[]")
	}
	subSQL, subSrc := spidxSetOperandSubquery(c.basePath, dialect)
	c.overrideCollExpr = subSQL
	return subSQL, subSrc
}

func tryCompileRootSplitCharsCollectionExpr(fhirPath, dialect string, isCore bool) (string, string, bool) {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	chain, ok := parseSplitOrToCharsChain(p)
	if !ok || !isRootSplitChain(chain) || (!chain.hasMods() && isScalarRootSplitChain(chain)) {
		return "", "", false
	}
	baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
	tr := chain.toTransform("splitChainArray", "", 0)
	switch dialect {
	case "doris":
		return buildDorisSplitChainArray(baseSQL, tr), baseSrc + chain.baseTag() + "[]", true
	case "sqlite":
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "sqlite")
		return fmt.Sprintf("(SELECT json_group_array(sub.u) FROM (%s) sub)", subQ), baseSrc + chain.baseTag() + "[]", true
	default:
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "postgres")
		emptyArr := "ARRAY[]::text[]"
		if chain.isNumProj {
			emptyArr = "ARRAY[]::double precision[]"
		} else if chain.isBoolProj {
			emptyArr = "ARRAY[]::boolean[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.u), %s) FROM (%s) sub)", emptyArr, subQ), baseSrc + chain.baseTag() + "[]", true
	}
}

func isRootSplitCharsBooleanExpr(fhirPath string) bool {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	if !hasSplitOrToCharsCall(p) {
		return false
	}
	for _, suf := range []string{".isDistinct()", ".exists()", ".empty()", ".allTrue()", ".anyTrue()", ".allFalse()", ".anyFalse()"} {
		if strings.HasSuffix(p, suf) {
			return true
		}
	}
	for _, call := range []string{".subsetOf(", ".supersetOf("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(call)-1) == len(p)-1 {
			return true
		}
	}
	if _, crit, ok := parseCollectionCriteriaCall(p, ".exists("); ok && strings.Contains(crit, "$this") {
		return true
	}
	if _, crit, ok := parseCollectionCriteriaCall(p, ".all("); ok && strings.Contains(crit, "$this") {
		return true
	}
	for _, suf := range []string{".first()", ".last()", ".single()"} {
		if strings.HasSuffix(p, suf) {
			prefix := strings.TrimSpace(p[:len(p)-len(suf)])
			if chain, ok := parseSplitOrToCharsChain(prefix); ok && chain.isBoolProj && isRootSplitChain(chain) {
				return true
			}
		}
	}
	if basePath, _, okSub := parseTrailingSubscriptIndex(p); okSub {
		if chain, ok := parseSplitOrToCharsChain(basePath); ok && chain.isBoolProj && isRootSplitChain(chain) {
			return true
		}
	}
	return false
}

func tryCompileRootSplitCharsScalarExpr(fhirPath, dialect string, isCore bool) (string, string, bool) {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	if !hasSplitOrToCharsCall(p) {
		return "", "", false
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		if chain, ok := parseSplitOrToCharsChain(basePath); ok && (chain.hasMods() || !isScalarRootSplitChain(chain)) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			tr := chain.toTransform("splitChainElem", "", subIdx)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), fmt.Sprintf("%s%s[%d]", baseSrc, chain.baseTag(), subIdx), true
		}
	}
	if strings.HasSuffix(p, ".first()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".first()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				return fmt.Sprintf("SUBSTR(%s, 1, 1)", baseSQL), baseSrc + ".toChars.first", true
			}
			tr := chain.toTransform("splitChainElem", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".first", true
		}
	}
	if strings.HasSuffix(p, ".single()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".single()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || dialect != "doris") && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) {
				if chain.isToChars {
					return fmt.Sprintf("SUBSTR(%s, 1, 1)", baseSQL), baseSrc + ".toChars.single", true
				}
				escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
				if dialect == "sqlite" {
					return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", baseSQL, baseSQL, escapedSep, baseSQL, escapedSep, baseSQL), baseSrc + ".split.single", true
				}
				return fmt.Sprintf("SPLIT_PART(%s, '%s', 1)", baseSQL, escapedSep), baseSrc + ".split.single", true
			}
			tr := chain.toTransform("splitChainElem", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".single", true
		}
	}
	if strings.HasSuffix(p, ".last()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".last()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				if dialect == "sqlite" {
					return fmt.Sprintf("SUBSTR(%s, -1, 1)", baseSQL), baseSrc + ".toChars.last", true
				}
				return fmt.Sprintf("RIGHT(%s, 1)", baseSQL), baseSrc + ".toChars.last", true
			}
			tr := chain.toTransform("splitChainLast", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".last", true
		}
	}
	if strings.HasSuffix(p, ".count()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".count()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				if dialect == "sqlite" {
					return fmt.Sprintf("COALESCE(LENGTH(%s), 0)", baseSQL), baseSrc + ".toChars.count", true
				}
				return fmt.Sprintf("COALESCE(CHAR_LENGTH(%s), 0)", baseSQL), baseSrc + ".toChars.count", true
			}
			tr := chain.toTransform("splitChainCount", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".count", true
		}
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		prefix := strings.TrimSpace(p[:idx])
		joinSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			tr := chain.toTransform("splitChainJoin", joinSep, 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".join", true
		}
	}
	for _, spec := range []struct {
		suffix string
		kind   string
		tag    string
	}{
		{".isDistinct()", "splitChainIsDistinct", ".isDistinct"},
		{".exists()", "splitChainExists", ".exists"},
		{".empty()", "splitChainEmpty", ".empty"},
		{".allTrue()", "splitChainAllTrue", ".allTrue"},
		{".anyTrue()", "splitChainAnyTrue", ".anyTrue"},
		{".allFalse()", "splitChainAllFalse", ".allFalse"},
		{".anyFalse()", "splitChainAnyFalse", ".anyFalse"},
		{".sum()", "splitChainSum", ".sum"},
		{".avg()", "splitChainAvg", ".avg"},
		{".min()", "splitChainMin", ".min"},
		{".max()", "splitChainMax", ".max"},
	} {
		if strings.HasSuffix(p, spec.suffix) {
			prefix := strings.TrimSpace(p[:len(p)-len(spec.suffix)])
			if chain, ok := parseSplitOrToCharsChain(prefix); ok && isRootSplitChain(chain) {
				baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
				tr := chain.toTransform(spec.kind, "", 0)
				return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + spec.tag, true
			}
		}
	}
	for _, subSpec := range []struct {
		call string
		kind string
		tag  string
	}{
		{".subsetOf(", "splitChainSubsetOf", ".subsetOf"},
		{".supersetOf(", "splitChainSupersetOf", ".supersetOf"},
	} {
		if idx := strings.LastIndex(p, subSpec.call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(subSpec.call)-1) == len(p)-1 {
			lhsPrefix := strings.TrimSpace(p[:idx])
			rhsStr := strings.TrimSpace(p[idx+len(subSpec.call) : len(p)-1])
			if lhsChain, okL := parseSplitOrToCharsChain(lhsPrefix); okL && isRootSplitChain(lhsChain) {
				if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR && isRootSplitChain(rhsChain) {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&lhsChain, dialect, isCore)
					bindRootSplitChainBaseExprs(&rhsChain, dialect, isCore)
					lhsChain.setOther = &rhsChain
					tr := lhsChain.toTransform(subSpec.kind, "", 0)
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + lhsChain.baseTag() + subSpec.tag, true
				}
			}
		}
	}
	for _, critSpec := range []struct {
		call string
		kind string
		tag  string
	}{
		{".exists(", "splitChainExistsCrit", ".exists"},
		{".all(", "splitChainAll", ".all"},
	} {
		if prefix, crit, ok := parseCollectionCriteriaCall(p, critSpec.call); ok && strings.Contains(crit, "$this") {
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && isRootSplitChain(chain) {
				if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
					tr := chain.toTransform(critSpec.kind, crit, 0)
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + critSpec.tag, true
				}
			}
		}
	}
	if idx := strings.LastIndex(p, ".aggregate("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".aggregate(")-1) == len(p)-1 {
		prefix := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".aggregate(") : len(p)-1])
		if len(args) >= 1 && len(args) <= 2 {
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && isRootSplitChain(chain) {
				aggExpr := strings.TrimSpace(args[0])
				initVal := "0"
				if len(args) == 2 {
					initVal = strings.TrimSpace(args[1])
				}
				aggNorm := strings.ReplaceAll(aggExpr, " ", "")
				isSupportedAgg := aggNorm == "$total+1" || aggNorm == "1+$total" ||
					aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" ||
					aggNorm == "$total+$this" || aggNorm == "$this+$total" ||
					(strings.HasPrefix(initVal, "'") && strings.Contains(aggExpr, "$total") && strings.Contains(aggExpr, "$this"))
				if isSupportedAgg {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
					tr := chain.toTransform("splitChainAggregate", aggExpr, 0)
					tr.aggInit = initVal
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".aggregate", true
				}
			}
		}
	}
	return "", "", false
}
