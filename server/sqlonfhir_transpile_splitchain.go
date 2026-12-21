package server

import (
	"fmt"
	"strconv"
	"strings"
)

type spidxElemTransform struct {
	kind              string
	arg1              string
	arg2              string
	aggInit           string
	int1              int
	int2              int
	hasInt2           bool
	isToChars         bool
	isDistinct        bool
	sortDir           string
	offset            int
	takeLimit         int
	hasTake           bool
	whereCrit         string
	selectProj        string
	isNumProj         bool
	isBoolProj        bool
	selectBeforeWhere bool
	setOp             string
	lhsChain          *splitCharsModChain
	rhsChain          *splitCharsModChain
	setOther          *splitCharsModChain
	overrideExpr      string
	overrideCollExpr  string
}

func hasSplitOrToCharsCall(s string) bool {
	return strings.Contains(s, ".split(") || strings.Contains(s, ".toChars()")
}

func normalizeSplitCharsPipeUnion(expr string) string {
	s := strings.TrimSpace(expr)
	if !strings.Contains(s, "|") || !hasSplitOrToCharsCall(s) {
		return s
	}
	if lhs, rhs, ok := splitTopLevelPipeUnion(s); ok && hasSplitOrToCharsCall(lhs) && hasSplitOrToCharsCall(rhs) {
		return fmt.Sprintf("%s.union(%s)", stripOuterParens(normalizeSplitCharsPipeUnion(lhs)), stripOuterParens(normalizeSplitCharsPipeUnion(rhs)))
	}
	if len(s) >= 4 && s[0] == '(' {
		closeIdx := findMatchingCloseParen(s, 0)
		if closeIdx > 1 {
			inner := stripOuterParens(strings.TrimSpace(s[1:closeIdx]))
			if lhs, rhs, ok := splitTopLevelPipeUnion(inner); ok && hasSplitOrToCharsCall(lhs) && hasSplitOrToCharsCall(rhs) {
				return fmt.Sprintf("%s.union(%s)%s", stripOuterParens(normalizeSplitCharsPipeUnion(lhs)), stripOuterParens(normalizeSplitCharsPipeUnion(rhs)), s[closeIdx+1:])
			}
			normInner := normalizeSplitCharsPipeUnion(inner)
			if normInner != inner {
				return normInner + s[closeIdx+1:]
			}
		}
	}
	return s
}

func extractAggregateStringJoinSep(aggExpr string) string {
	s := strings.TrimSpace(aggExpr)
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "iif(") && strings.HasSuffix(s, ")") {
		args := splitTopLevelCommaArgs(s[4 : len(s)-1])
		if len(args) == 3 {
			s = strings.TrimSpace(args[2])
		}
	}
	for _, pt := range splitTopLevelConcatOp(s) {
		pt = strings.TrimSpace(pt)
		if len(pt) >= 2 && pt[0] == '\'' && pt[len(pt)-1] == '\'' {
			return strings.ReplaceAll(pt[1:len(pt)-1], `\'`, `'`)
		}
	}
	return ""
}

type splitCharsModChain struct {
	basePath          string
	isToChars         bool
	splitSep          string
	isDistinct        bool
	sortDir           string
	offset            int
	hasSkip           bool
	isTail            bool
	hasTake           bool
	takeLimit         int
	whereCrit         string
	selectProj        string
	isNumProj         bool
	isBoolProj        bool
	selectBeforeWhere bool
	setOp             string
	lhsChain          *splitCharsModChain
	rhsChain          *splitCharsModChain
	setOther          *splitCharsModChain
	overrideExpr      string
	overrideCollExpr  string
	tagMiddle         string
}

func (c splitCharsModChain) hasMods() bool {
	return c.isDistinct || c.sortDir != "" || c.hasSkip || c.isTail || c.hasTake || c.whereCrit != "" || c.selectProj != "" || c.setOp != ""
}

func (c splitCharsModChain) toTransform(kind, arg2 string, int1 int) spidxElemTransform {
	return spidxElemTransform{
		kind:              kind,
		arg1:              c.splitSep,
		arg2:              arg2,
		int1:              int1,
		isToChars:         c.isToChars,
		isDistinct:        c.isDistinct,
		sortDir:           c.sortDir,
		offset:            c.offset,
		takeLimit:         c.takeLimit,
		hasTake:           c.hasTake,
		whereCrit:         c.whereCrit,
		selectProj:        c.selectProj,
		isNumProj:         c.isNumProj,
		isBoolProj:        c.isBoolProj,
		selectBeforeWhere: c.selectBeforeWhere,
		setOp:             c.setOp,
		lhsChain:          c.lhsChain,
		rhsChain:          c.rhsChain,
		setOther:          c.setOther,
		overrideExpr:      c.overrideExpr,
		overrideCollExpr:  c.overrideCollExpr,
	}
}

func (c splitCharsModChain) baseTag() string {
	if c.setOp != "" && c.lhsChain != nil {
		return c.lhsChain.baseTag() + c.tagMiddle
	}
	if c.isToChars {
		return ".toChars" + c.tagMiddle
	}
	return ".split" + c.tagMiddle
}

func parseCompatSplitOrToCharsChain(rhsStr, expectedBasePath string) (splitCharsModChain, bool) {
	rhsStr = normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(rhsStr)))
	if rhsChain, ok := parseSplitOrToCharsChain(rhsStr); ok {
		if rhsChain.basePath == expectedBasePath || (isRootSplitBasePath(expectedBasePath) && isRootSplitChain(rhsChain)) {
			return rhsChain, true
		}
	}
	norm := replaceForEachFieldRefsWithThis(strings.TrimSpace(rhsStr))
	for _, pfx := range []string{"$this.reference.", "reference.", "$this.system.", "system.", "$this.type.", "type."} {
		if strings.HasPrefix(norm, pfx) && expectedBasePath != "$this" {
			norm = expectedBasePath + "." + norm[len(pfx):]
			break
		}
	}
	if _, rest, okKey := parseForEachGetReferenceKey(norm); okKey && strings.HasPrefix(rest, ".") && expectedBasePath != "$this" {
		norm = expectedBasePath + rest
	}
	if strings.HasPrefix(norm, "$this.") && expectedBasePath != "$this" {
		norm = expectedBasePath + norm[len("$this"):]
	}
	if rhsChain, ok := parseSplitOrToCharsChain(norm); ok && rhsChain.basePath == expectedBasePath {
		return rhsChain, true
	}
	return splitCharsModChain{}, false
}

func parseSplitOrToCharsChain(prefix string) (splitCharsModChain, bool) {
	cur := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(prefix)))
	var chain splitCharsModChain
	var midTags []string
	for {
		if strings.HasSuffix(cur, ".distinct()") {
			chain.isDistinct = true
			midTags = append([]string{".distinct"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".distinct()")])
			continue
		}
		if strings.HasSuffix(cur, ".sort()") {
			chain.sortDir = "ASC"
			midTags = append([]string{".sort"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sort()")])
			continue
		}
		if strings.HasSuffix(cur, ".sortDesc()") {
			chain.sortDir = "DESC"
			midTags = append([]string{".sortDesc"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sortDesc()")])
			continue
		}
		if strings.HasSuffix(cur, ".tail()") {
			chain.isTail = true
			chain.offset++
			midTags = append([]string{".tail"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".tail()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".skip("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".skip("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".skip(") : len(cur)-1])); err == nil && n >= 0 {
				chain.hasSkip = true
				chain.offset += n
				midTags = append([]string{".skip"}, midTags...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".take("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".take("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".take(") : len(cur)-1])); err == nil && n >= 0 {
				if !chain.hasTake || n < chain.takeLimit {
					chain.takeLimit = n
				}
				chain.hasTake = true
				midTags = append([]string{".take"}, midTags...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".select("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".select(")-1) == len(cur)-1 {
			proj := strings.TrimSpace(cur[idx+len(".select(") : len(cur)-1])
			if strings.Contains(proj, "$this") {
				if _, isNum, okProj := buildElemSelectExprSQL(proj, "x", "postgres"); okProj {
					chain.selectProj = proj
					chain.isNumProj = isNum
					chain.isBoolProj = strings.HasSuffix(proj, ".toBoolean()") || strings.HasSuffix(proj, ".isDistinct()") || strings.Contains(proj, ".convertsTo") || strings.Contains(proj, ".comparable(")
					if chain.whereCrit != "" {
						chain.selectBeforeWhere = true
					}
					midTags = append([]string{".select"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
				if _, okPred := buildElemWherePredicateSQL(proj, "x", "postgres", false); okPred {
					chain.selectProj = proj
					chain.isNumProj = false
					chain.isBoolProj = true
					if chain.whereCrit != "" {
						chain.selectBeforeWhere = true
					}
					midTags = append([]string{".select"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".where("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".where(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".where(") : len(cur)-1])
			if strings.Contains(crit, "$this") {
				if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", false); okPred {
					chain.whereCrit = crit
					midTags = append([]string{".where"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		break
	}
	cur = normalizeSplitCharsPipeUnion(stripOuterParens(cur))
	for _, setSpec := range []struct {
		call string
		op   string
		tag  string
	}{
		{".union(", "union", ".union"},
		{".combine(", "combine", ".combine"},
		{".intersect(", "intersect", ".intersect"},
		{".exclude(", "exclude", ".exclude"},
	} {
		if idx := strings.LastIndex(cur, setSpec.call); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(setSpec.call)-1) == len(cur)-1 {
			lhsStr := strings.TrimSpace(cur[:idx])
			rhsStr := strings.TrimSpace(cur[idx+len(setSpec.call) : len(cur)-1])
			if lhsChain, okL := parseSplitOrToCharsChain(lhsStr); okL {
				if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR {
					chain.basePath = lhsChain.basePath
					chain.setOp = setSpec.op
					chain.lhsChain = &lhsChain
					chain.rhsChain = &rhsChain
					chain.tagMiddle = setSpec.tag + strings.Join(midTags, "")
					return chain, true
				}
			}
		}
	}
	chain.tagMiddle = strings.Join(midTags, "")
	if splitBase, rawSep, okSplit := parseTrailingSplitCall(cur); okSplit {
		chain.basePath = splitBase
		chain.splitSep = rawSep
		return chain, true
	}
	if strings.HasSuffix(cur, ".toChars()") {
		chain.basePath = strings.TrimSpace(cur[:len(cur)-len(".toChars()")])
		chain.isToChars = true
		return chain, true
	}
	return splitCharsModChain{}, false
}

func buildDorisSplitChainArray(expr string, tr spidxElemTransform) string {
	if tr.overrideExpr != "" {
		expr = tr.overrideExpr
	}
	var arrExpr string
	if tr.setOp != "" && tr.lhsChain != nil && tr.rhsChain != nil {
		lhsArr := buildDorisSplitChainArray(expr, tr.lhsChain.toTransform("", "", 0))
		rhsArr := buildDorisSplitChainArray(expr, tr.rhsChain.toTransform("", "", 0))
		switch tr.setOp {
		case "union":
			arrExpr = fmt.Sprintf("ARRAY_UNION(%s, %s)", lhsArr, rhsArr)
		case "combine":
			arrExpr = fmt.Sprintf("ARRAY_CONCAT(%s, %s)", lhsArr, rhsArr)
		case "intersect":
			arrExpr = fmt.Sprintf("ARRAY_INTERSECT(%s, %s)", lhsArr, rhsArr)
		case "exclude":
			arrExpr = fmt.Sprintf("ARRAY_EXCEPT(%s, %s)", lhsArr, rhsArr)
		}
	} else {
		escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
		if tr.overrideCollExpr != "" {
			arrExpr = fmt.Sprintf("ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '%s'), %s))", escapedSep, tr.overrideCollExpr)
			if tr.isToChars {
				arrExpr = fmt.Sprintf("ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, ''), %s))", tr.overrideCollExpr)
			}
		} else {
			arrExpr = fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", expr, escapedSep)
			if tr.isToChars {
				arrExpr = fmt.Sprintf("SPLIT_BY_STRING(%s, '')", expr)
			}
		}
	}
	applySelect := func(inArr string) string {
		if tr.selectProj == "" {
			return inArr
		}
		if tr.isBoolProj {
			if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "x", "doris", false); ok {
				return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", predSQL, inArr)
			}
		} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "x", "doris"); ok {
			return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", projSQL, inArr)
		}
		return inArr
	}
	if tr.selectBeforeWhere {
		arrExpr = applySelect(arrExpr)
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, "x", "doris", tr.isNumProj); ok {
				arrExpr = fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, arrExpr)
			}
		}
	} else {
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, "x", "doris", false); ok {
				arrExpr = fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, arrExpr)
			}
		}
		arrExpr = applySelect(arrExpr)
	}
	if tr.isDistinct {
		arrExpr = fmt.Sprintf("ARRAY_DISTINCT(%s)", arrExpr)
	}
	switch tr.sortDir {
	case "ASC":
		arrExpr = fmt.Sprintf("ARRAY_SORT(%s)", arrExpr)
	case "DESC":
		arrExpr = fmt.Sprintf("ARRAY_REVERSE_SORT(%s)", arrExpr)
	}
	if tr.offset > 0 && tr.hasTake {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, %d, %d)", arrExpr, tr.offset+1, tr.takeLimit)
	} else if tr.offset > 0 {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, %d)", arrExpr, tr.offset+1)
	} else if tr.hasTake {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, 1, %d)", arrExpr, tr.takeLimit)
	}
	return arrExpr
}

func buildSpidxSplitChainSubquery(expr string, tr spidxElemTransform, dialect string) (fromClause, orderExpr, orderClause, subQ string) {
	if tr.overrideExpr != "" {
		expr = tr.overrideExpr
	}
	escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
	distinctKw := ""
	if tr.isDistinct {
		distinctKw = "DISTINCT "
	}
	if tr.setOp != "" && tr.lhsChain != nil && tr.rhsChain != nil {
		_, _, _, lhsSub := buildSpidxSplitChainSubquery(expr, tr.lhsChain.toTransform("", "", 0), dialect)
		_, _, _, rhsSub := buildSpidxSplitChainSubquery(expr, tr.rhsChain.toTransform("", "", 0), dialect)
		sqlSetOp := "UNION"
		switch tr.setOp {
		case "combine":
			sqlSetOp = "UNION ALL"
		case "intersect":
			sqlSetOp = "INTERSECT"
		case "exclude":
			sqlSetOp = "EXCEPT"
		}
		lhsHasOrderOrLimit := tr.lhsChain.sortDir != "" || tr.lhsChain.hasTake || tr.lhsChain.offset > 0
		rhsHasOrderOrLimit := tr.rhsChain.sortDir != "" || tr.rhsChain.hasTake || tr.rhsChain.offset > 0
		var setCore string
		if lhsHasOrderOrLimit || rhsHasOrderOrLimit {
			setCore = fmt.Sprintf("SELECT s1.u FROM (%s) s1 %s SELECT s2.u FROM (%s) s2", lhsSub, sqlSetOp, rhsSub)
		} else {
			setCore = fmt.Sprintf("%s %s %s", lhsSub, sqlSetOp, rhsSub)
		}
		orderExpr = "u"
		if tr.isDistinct || tr.whereCrit != "" || tr.selectProj != "" {
			uSel := "u"
			if tr.selectProj != "" {
				if tr.isBoolProj {
					if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "u", dialect, false); ok {
						uSel = predSQL + " AS u"
						orderExpr = predSQL
					}
				} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "u", dialect); ok {
					uSel = projSQL + " AS u"
					orderExpr = projSQL
				}
			}
			whereTarget := "u"
			whereIsNum := false
			if tr.selectBeforeWhere {
				whereTarget = orderExpr
				whereIsNum = tr.isNumProj
			}
			whereClause := ""
			if tr.whereCrit != "" {
				if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, dialect, whereIsNum); ok {
					whereClause = " WHERE " + predSQL
				}
			}
			fromClause = fmt.Sprintf("SELECT %s%s FROM (%s) u%s", distinctKw, uSel, setCore, whereClause)
		} else {
			fromClause = setCore
		}
		if tr.sortDir != "" {
			if dialect == "sqlite" {
				orderClause = " ORDER BY u " + tr.sortDir
			} else {
				orderClause = " ORDER BY " + orderExpr + " " + tr.sortDir
			}
		}
		limitOffset := ""
		if dialect == "sqlite" {
			if tr.hasTake && tr.offset > 0 {
				limitOffset = fmt.Sprintf(" LIMIT %d OFFSET %d", tr.takeLimit, tr.offset)
			} else if tr.hasTake {
				limitOffset = fmt.Sprintf(" LIMIT %d", tr.takeLimit)
			} else if tr.offset > 0 {
				limitOffset = fmt.Sprintf(" LIMIT -1 OFFSET %d", tr.offset)
			}
		} else {
			if tr.hasTake {
				limitOffset += fmt.Sprintf(" LIMIT %d", tr.takeLimit)
			}
			if tr.offset > 0 {
				limitOffset += fmt.Sprintf(" OFFSET %d", tr.offset)
			}
		}
		subQ = fromClause + orderClause + limitOffset
		return fromClause, orderExpr, orderClause, subQ
	}
	if dialect == "sqlite" {
		elemSrc := expr
		if tr.overrideCollExpr != "" {
			elemSrc = "base_el.sp_value"
		}
		rawElem := "j.value"
		if tr.isToChars {
			rawElem = fmt.Sprintf("SUBSTR(%s, j.value, 1)", elemSrc)
		}
		uExpr := rawElem
		if tr.selectProj != "" {
			if tr.isBoolProj {
				if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, rawElem, "sqlite", false); ok {
					uExpr = predSQL
				}
			} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, rawElem, "sqlite"); ok {
				uExpr = projSQL
			}
		}
		whereTarget := rawElem
		whereIsNum := false
		if tr.selectBeforeWhere {
			whereTarget = uExpr
			whereIsNum = tr.isNumProj
		}
		whereSQL := ""
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, "sqlite", whereIsNum); ok {
				whereSQL = predSQL
			}
		}
		if tr.overrideCollExpr != "" {
			fromClause = fmt.Sprintf("SELECT %s%s AS u FROM (%s) base_el, json_each('[\"' || REPLACE(base_el.sp_value, '%s', '\",\"') || '\"]') j", distinctKw, uExpr, tr.overrideCollExpr, escapedSep)
			if whereSQL != "" {
				fromClause += " WHERE " + whereSQL
			}
			if tr.isToChars {
				fromClause = fmt.Sprintf("SELECT %s%s AS u FROM (%s) base_el, json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(base_el.sp_value)", distinctKw, uExpr, tr.overrideCollExpr)
				if whereSQL != "" {
					fromClause += " AND " + whereSQL
				}
			}
		} else {
			fromClause = fmt.Sprintf("SELECT %s%s AS u FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j", distinctKw, uExpr, expr, escapedSep)
			if whereSQL != "" {
				fromClause += " WHERE " + whereSQL
			}
			if tr.isToChars {
				fromClause = fmt.Sprintf("SELECT %s%s AS u FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s)", distinctKw, uExpr, expr)
				if whereSQL != "" {
					fromClause += " AND " + whereSQL
				}
			}
		}
		orderExpr = "u"
		if tr.sortDir != "" {
			orderClause = " ORDER BY u " + tr.sortDir
		}
		limitOffset := ""
		if tr.hasTake && tr.offset > 0 {
			limitOffset = fmt.Sprintf(" LIMIT %d OFFSET %d", tr.takeLimit, tr.offset)
		} else if tr.hasTake {
			limitOffset = fmt.Sprintf(" LIMIT %d", tr.takeLimit)
		} else if tr.offset > 0 {
			limitOffset = fmt.Sprintf(" LIMIT -1 OFFSET %d", tr.offset)
		}
		subQ = fromClause + orderClause + limitOffset
		return fromClause, orderExpr, orderClause, subQ
	}
	elemSrc := expr
	if tr.overrideCollExpr != "" {
		elemSrc = "base_el.sp_value"
	}
	unnestArr := fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", elemSrc, escapedSep)
	if tr.isToChars {
		unnestArr = fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", elemSrc)
	}
	uSel := "u"
	orderExpr = "u"
	if tr.selectProj != "" {
		if tr.isBoolProj {
			if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "u", "postgres", false); ok {
				uSel = predSQL + " AS u"
				orderExpr = predSQL
			}
		} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "u", "postgres"); ok {
			uSel = projSQL + " AS u"
			orderExpr = projSQL
		}
	}
	whereTarget := "u"
	whereIsNum := false
	if tr.selectBeforeWhere {
		whereTarget = orderExpr
		whereIsNum = tr.isNumProj
	}
	whereClause := ""
	if tr.whereCrit != "" {
		if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, "postgres", whereIsNum); ok {
			whereClause = " WHERE " + predSQL
		}
	}
	if tr.overrideCollExpr != "" {
		fromClause = fmt.Sprintf("SELECT %s%s FROM (%s) base_el, LATERAL UNNEST(%s) AS u%s", distinctKw, uSel, tr.overrideCollExpr, unnestArr, whereClause)
	} else {
		fromClause = fmt.Sprintf("SELECT %s%s FROM UNNEST(%s) AS u%s", distinctKw, uSel, unnestArr, whereClause)
	}
	if tr.sortDir != "" {
		orderClause = " ORDER BY " + orderExpr + " " + tr.sortDir
	}
	limitOffset := ""
	if tr.hasTake {
		limitOffset += fmt.Sprintf(" LIMIT %d", tr.takeLimit)
	}
	if tr.offset > 0 {
		limitOffset += fmt.Sprintf(" OFFSET %d", tr.offset)
	}
	subQ = fromClause + orderClause + limitOffset
	return fromClause, orderExpr, orderClause, subQ
}

func applySplitCharsChainTransform(expr string, tr spidxElemTransform, dialect string) string {
	escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
	switch dialect {
	case "doris":
		arrExpr := buildDorisSplitChainArray(expr, tr)
		switch tr.kind {
		case "splitChainElem":
			return fmt.Sprintf("element_at(%s, %d)", arrExpr, tr.int1+1)
		case "splitChainLast":
			return fmt.Sprintf("element_at(%s, -1)", arrExpr)
		case "splitChainCount":
			return fmt.Sprintf("ARRAY_SIZE(%s)", arrExpr)
		case "splitChainJoin":
			return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", arrExpr, escapedJoinSep)
		case "splitChainIsDistinct":
			return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", arrExpr, arrExpr)
		case "splitChainExists":
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 0)", arrExpr)
		case "splitChainEmpty":
			return fmt.Sprintf("(ARRAY_SIZE(%s) = 0)", arrExpr)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "x", "doris", tr.isNumProj); ok {
				return fmt.Sprintf("ARRAY_EXISTS(x -> %s, %s)", predSQL, arrExpr)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "x", "doris", tr.isNumProj); ok {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (%s), %s)", predSQL, arrExpr)
			}
		case "splitChainAllTrue":
			if tr.isBoolProj {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (x), %s)", arrExpr)
			}
			return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (CAST(x AS BOOLEAN)), %s)", arrExpr)
		case "splitChainAnyTrue":
			if tr.isBoolProj {
				return fmt.Sprintf("ARRAY_EXISTS(x -> x, %s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_EXISTS(x -> CAST(x AS BOOLEAN), %s)", arrExpr)
		case "splitChainAllFalse":
			if tr.isBoolProj {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x, %s)", arrExpr)
			}
			return fmt.Sprintf("NOT ARRAY_EXISTS(x -> CAST(x AS BOOLEAN), %s)", arrExpr)
		case "splitChainAnyFalse":
			if tr.isBoolProj {
				return fmt.Sprintf("ARRAY_EXISTS(x -> NOT (x), %s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_EXISTS(x -> NOT (CAST(x AS BOOLEAN)), %s)", arrExpr)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				rhsArr := buildDorisSplitChainArray(expr, tr.setOther.toTransform("", "", 0))
				return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", arrExpr, rhsArr)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				rhsArr := buildDorisSplitChainArray(expr, tr.setOther.toTransform("", "", 0))
				return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", rhsArr, arrExpr)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("COALESCE(ARRAY_SUM(%s), 0)", arrExpr)
			}
			return fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)), 0)", arrExpr)
		case "splitChainAvg":
			if tr.isNumProj {
				return fmt.Sprintf("ARRAY_AVG(%s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_AVG(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s))", arrExpr)
		case "splitChainMin":
			return fmt.Sprintf("ARRAY_MIN(%s)", arrExpr)
		case "splitChainMax":
			return fmt.Sprintf("ARRAY_MAX(%s)", arrExpr)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("(ARRAY_SIZE(%s) + %s)", arrExpr, initVal)
				}
				return fmt.Sprintf("ARRAY_SIZE(%s)", arrExpr)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), %s)), 0)", arrExpr)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", arrExpr, joinSep)
			}
			sumExpr := fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)), 0)", arrExpr)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("COALESCE(ARRAY_SUM(%s), 0)", arrExpr)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	case "sqlite":
		fromClause, _, orderClause, subQ := buildSpidxSplitChainSubquery(expr, tr, "sqlite")
		boolCond := "(LOWER(CAST(sub.u AS TEXT)) IN ('true', '1'))"
		if tr.isBoolProj {
			boolCond = "sub.u"
		}
		switch tr.kind {
		case "splitChainElem":
			if !tr.hasTake || tr.int1 < tr.takeLimit {
				totalOff := tr.offset + tr.int1
				offSQL := ""
				if totalOff > 0 {
					offSQL = fmt.Sprintf(" OFFSET %d", totalOff)
				}
				return fmt.Sprintf("(%s%s LIMIT 1%s)", fromClause, orderClause, offSQL)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (%s) sub LIMIT 1 OFFSET %d)", subQ, tr.int1)
		case "splitChainLast":
			if tr.sortDir != "" && !tr.hasTake && tr.offset == 0 {
				revDir := "DESC"
				if tr.sortDir == "DESC" {
					revDir = "ASC"
				}
				return fmt.Sprintf("(%s ORDER BY u %s LIMIT 1)", fromClause, revDir)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (SELECT sub0.u, ROW_NUMBER() OVER () AS rn FROM (%s) sub0) sub ORDER BY sub.rn DESC LIMIT 1)", subQ)
		case "splitChainCount":
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
		case "splitChainJoin":
			return fmt.Sprintf("(SELECT COALESCE(GROUP_CONCAT(sub.u, '%s'), '') FROM (%s) sub)", escapedJoinSep, subQ)
		case "splitChainIsDistinct":
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.u) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ)
		case "splitChainExists":
			return fmt.Sprintf("EXISTS (%s)", subQ)
		case "splitChainEmpty":
			return fmt.Sprintf("NOT EXISTS (%s)", subQ)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "sqlite", tr.isNumProj); ok {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, predSQL)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "sqlite", tr.isNumProj); ok {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, predSQL)
			}
		case "splitChainAllTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainAnyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAllFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAnyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "sqlite")
				return fmt.Sprintf("NOT EXISTS (SELECT sub.u FROM (%s) sub EXCEPT SELECT rhs.u FROM (%s) rhs)", subQ, rhsSubQ)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "sqlite")
				return fmt.Sprintf("NOT EXISTS (SELECT rhs.u FROM (%s) rhs EXCEPT SELECT sub.u FROM (%s) sub)", rhsSubQ, subQ)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			return fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS REAL)), 0) FROM (%s) sub)", subQ)
		case "splitChainAvg":
			return fmt.Sprintf("(SELECT AVG(CAST(sub.u AS REAL)) FROM (%s) sub)", subQ)
		case "splitChainMin":
			return fmt.Sprintf("(SELECT MIN(sub.u) FROM (%s) sub)", subQ)
		case "splitChainMax":
			return fmt.Sprintf("(SELECT MAX(sub.u) FROM (%s) sub)", subQ)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("((SELECT COUNT(*) FROM (%s) sub) + %s)", subQ, initVal)
				}
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(LENGTH(sub.u)), 0) FROM (%s) sub)", subQ)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("(SELECT COALESCE(GROUP_CONCAT(sub.u, '%s'), '') FROM (%s) sub)", joinSep, subQ)
			}
			sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS REAL)), 0) FROM (%s) sub)", subQ)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	default:
		fromClause, orderExpr, orderClause, subQ := buildSpidxSplitChainSubquery(expr, tr, "postgres")
		boolCond := "CAST(sub.u AS BOOLEAN)"
		if tr.isBoolProj {
			boolCond = "sub.u"
		}
		switch tr.kind {
		case "splitChainElem":
			if !tr.hasTake || tr.int1 < tr.takeLimit {
				totalOff := tr.offset + tr.int1
				offSQL := ""
				if totalOff > 0 {
					offSQL = fmt.Sprintf(" OFFSET %d", totalOff)
				}
				return fmt.Sprintf("(%s%s LIMIT 1%s)", fromClause, orderClause, offSQL)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (%s) sub LIMIT 1 OFFSET %d)", subQ, tr.int1)
		case "splitChainLast":
			if tr.sortDir != "" && !tr.hasTake && tr.offset == 0 {
				revDir := "DESC"
				if tr.sortDir == "DESC" {
					revDir = "ASC"
				}
				return fmt.Sprintf("(%s ORDER BY %s %s LIMIT 1)", fromClause, orderExpr, revDir)
			}
			return fmt.Sprintf("(ARRAY(%s))[ARRAY_UPPER(ARRAY(%s), 1)]", subQ, subQ)
		case "splitChainCount":
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
		case "splitChainJoin":
			return fmt.Sprintf("(SELECT COALESCE(STRING_AGG(sub.u, '%s'), '') FROM (%s) sub)", escapedJoinSep, subQ)
		case "splitChainIsDistinct":
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.u) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ)
		case "splitChainExists":
			return fmt.Sprintf("EXISTS (%s)", subQ)
		case "splitChainEmpty":
			return fmt.Sprintf("NOT EXISTS (%s)", subQ)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "postgres", tr.isNumProj); ok {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, predSQL)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "postgres", tr.isNumProj); ok {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, predSQL)
			}
		case "splitChainAllTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainAnyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAllFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAnyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "postgres")
				return fmt.Sprintf("NOT EXISTS (SELECT sub.u FROM (%s) sub EXCEPT SELECT rhs.u FROM (%s) rhs)", subQ, rhsSubQ)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "postgres")
				return fmt.Sprintf("NOT EXISTS (SELECT rhs.u FROM (%s) rhs EXCEPT SELECT sub.u FROM (%s) sub)", rhsSubQ, subQ)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			return fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS DOUBLE PRECISION)), 0) FROM (%s) sub)", subQ)
		case "splitChainAvg":
			return fmt.Sprintf("(SELECT AVG(CAST(sub.u AS DOUBLE PRECISION)) FROM (%s) sub)", subQ)
		case "splitChainMin":
			return fmt.Sprintf("(SELECT MIN(sub.u) FROM (%s) sub)", subQ)
		case "splitChainMax":
			return fmt.Sprintf("(SELECT MAX(sub.u) FROM (%s) sub)", subQ)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("((SELECT COUNT(*) FROM (%s) sub) + %s)", subQ, initVal)
				}
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CHAR_LENGTH(sub.u)), 0) FROM (%s) sub)", subQ)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("(SELECT COALESCE(STRING_AGG(sub.u, '%s'), '') FROM (%s) sub)", joinSep, subQ)
			}
			sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS DOUBLE PRECISION)), 0) FROM (%s) sub)", subQ)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	}
	return expr
}
