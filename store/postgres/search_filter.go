package postgres

import (
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/flint-fhir/flint/store"
)

func mapFilterOpToDatePrefix(op string) string {
	switch op {
	case "lt", "le", "gt", "ge", "sa", "eb", "ap", "ne":
		return op
	default:
		return "eq"
	}
}

func mapFilterOpToQuantityPrefix(op string) string {
	switch op {
	case "lt", "le", "gt", "ge", "sa", "eb", "ap", "ne":
		return op
	default:
		return "eq"
	}
}

func buildFilterExprCondition(expr FilterExpr, startIdx int) (string, []any) {
	switch expr.Kind {
	case "and":
		var parts []string
		var args []any
		for _, ch := range expr.Children {
			cCond, cArgs := buildFilterExprCondition(ch, startIdx+len(args))
			if cCond != "" {
				parts = append(parts, cCond)
				args = append(args, cArgs...)
			}
		}
		if len(parts) == 0 {
			return "", nil
		}
		if len(parts) == 1 {
			return parts[0], args
		}
		return "(" + strings.Join(parts, " AND ") + ")", args

	case "or":
		var parts []string
		var args []any
		for _, ch := range expr.Children {
			cCond, cArgs := buildFilterExprCondition(ch, startIdx+len(args))
			if cCond != "" {
				parts = append(parts, cCond)
				args = append(args, cArgs...)
			}
		}
		if len(parts) == 0 {
			return "", nil
		}
		if len(parts) == 1 {
			return parts[0], args
		}
		return "(" + strings.Join(parts, " OR ") + ")", args

	case "not":
		if len(expr.Children) == 0 {
			return "", nil
		}
		cCond, cArgs := buildFilterExprCondition(expr.Children[0], startIdx)
		if cCond == "" {
			return "", nil
		}
		return "NOT (" + cCond + ")", cArgs

	case "param":
		return buildFilterLeafCondition(expr, startIdx)
	default:
		return "", nil
	}
}

func buildFilterLeafCondition(expr FilterExpr, startIdx int) (string, []any) {
	return buildFilterLeafConditionWithAlias(expr, "r.res_type", "r.res_id", startIdx)
}

func buildFilterLeafConditionWithAlias(expr FilterExpr, resTypeExpr, resIDExpr string, startIdx int) (string, []any) {
	op := strings.ToLower(strings.TrimSpace(expr.Op))
	val := strings.TrimSpace(expr.Value)
	baseName, modifier := store.SplitParamModifier(expr.Param)

	if op == "pr" {
		present := strings.EqualFold(val, "true")
		if baseName == "_id" || baseName == "_lastUpdated" {
			if present {
				return "TRUE", nil
			}
			return "FALSE", nil
		}
		tables := missingTablesForParam(baseName)
		spIdx := startIdx + 1
		var existsParts []string
		for _, tbl := range tables {
			existsParts = append(existsParts, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM %s fm WHERE fm.tenant_id = r.tenant_id AND fm.res_type = %s AND fm.res_id = %s AND fm.sp_name = $%d)",
				tbl, resTypeExpr, resIDExpr, spIdx,
			))
		}
		combined := "(" + strings.Join(existsParts, " OR ") + ")"
		if present {
			return combined, []any{baseName}
		}
		return "NOT " + combined, []any{baseName}
	}

	if strings.Contains(expr.Param, ".") {
		ch, ok := ParseChainedParam(expr.Param, val)
		if !ok || ch == nil || len(ch.Hops) == 0 {
			return "", nil
		}
		return buildFilterChainedCondition(*ch, op, resTypeExpr, resIDExpr, 0, startIdx)
	}

	switch baseName {
	case "_id":
		cleanVal := val
		if idx := strings.LastIndex(cleanVal, "/"); idx != -1 {
			cleanVal = cleanVal[idx+1:]
		}
		switch op {
		case "ne":
			return fmt.Sprintf("%s != $%d", resIDExpr, startIdx+1), []any{cleanVal}
		case "co":
			return fmt.Sprintf(`LOWER(%s) LIKE $%d ESCAPE '\'`, resIDExpr, startIdx+1), []any{"%" + escapeLikePattern(strings.ToLower(cleanVal)) + "%"}
		case "sw":
			return fmt.Sprintf(`LOWER(%s) LIKE $%d ESCAPE '\'`, resIDExpr, startIdx+1), []any{escapeLikePattern(strings.ToLower(cleanVal)) + "%"}
		case "ew":
			return fmt.Sprintf(`LOWER(%s) LIKE $%d ESCAPE '\'`, resIDExpr, startIdx+1), []any{"%" + escapeLikePattern(strings.ToLower(cleanVal))}
		default:
			return fmt.Sprintf("%s = $%d", resIDExpr, startIdx+1), []any{cleanVal}
		}

	case "_lastUpdated":
		dOp, err := ParseDateOp(val)
		if err != nil {
			return "", nil
		}
		dOp.Prefix = mapFilterOpToDatePrefix(op)
		return buildTimestampColumnCondition("r.last_updated", dOp, startIdx)

	case "_content":
		cond, cArgs := buildContentCondition(val, startIdx)
		if op == "ne" && cond != "" {
			return "NOT (" + cond + ")", cArgs
		}
		return cond, cArgs

	case "_text":
		cond, tArgs := buildTextCondition(val, startIdx)
		if op == "ne" && cond != "" {
			return "NOT (" + cond + ")", tArgs
		}
		return cond, tArgs
	}

	baseCat := store.SearchParamCategory(baseName)
	if baseCat == "date" {
		dOp, err := ParseDateOp(val)
		if err != nil {
			return "", nil
		}
		spIdx := startIdx + 1
		if op == "ne" {
			dOp.Prefix = "eq"
			dCond, dArgs := buildDateCondition("fd", dOp, spIdx)
			args := append([]any{baseName}, dArgs...)
			return fmt.Sprintf(
				"NOT EXISTS (SELECT 1 FROM spidx_date fd WHERE fd.tenant_id = r.tenant_id AND fd.res_type = %s AND fd.res_id = %s AND fd.sp_name = $%d AND %s)",
				resTypeExpr, resIDExpr, spIdx, dCond,
			), args
		}
		dOp.Prefix = mapFilterOpToDatePrefix(op)
		dCond, dArgs := buildDateCondition("fd", dOp, spIdx)
		args := append([]any{baseName}, dArgs...)
		return fmt.Sprintf(
			"EXISTS (SELECT 1 FROM spidx_date fd WHERE fd.tenant_id = r.tenant_id AND fd.res_type = %s AND fd.res_id = %s AND fd.sp_name = $%d AND %s)",
			resTypeExpr, resIDExpr, spIdx, dCond,
		), args
	}

	if baseCat == "quantity" {
		qOp, err := ParseQuantityOp(val)
		if err != nil {
			return "", nil
		}
		spIdx := startIdx + 1
		if op == "ne" {
			qOp.Prefix = "eq"
			qCond, qArgs := buildQuantityCondition("fq", qOp, spIdx)
			args := append([]any{baseName}, qArgs...)
			return fmt.Sprintf(
				"NOT EXISTS (SELECT 1 FROM spidx_quantity fq WHERE fq.tenant_id = r.tenant_id AND fq.res_type = %s AND fq.res_id = %s AND fq.sp_name = $%d AND %s)",
				resTypeExpr, resIDExpr, spIdx, qCond,
			), args
		}
		qOp.Prefix = mapFilterOpToQuantityPrefix(op)
		qCond, qArgs := buildQuantityCondition("fq", qOp, spIdx)
		args := append([]any{baseName}, qArgs...)
		return fmt.Sprintf(
			"EXISTS (SELECT 1 FROM spidx_quantity fq WHERE fq.tenant_id = r.tenant_id AND fq.res_type = %s AND fq.res_id = %s AND fq.sp_name = $%d AND %s)",
			resTypeExpr, resIDExpr, spIdx, qCond,
		), args
	}

	if baseCat == "string" || modifier == "text" {
		var args []any
		var spNameCond string
		if modifier == "text" {
			p1 := startIdx + 1
			p2 := startIdx + 2
			args = append(args, baseName+":text", baseName)
			spNameCond = fmt.Sprintf("(fs.sp_name = $%d OR fs.sp_name = $%d)", p1, p2)
		} else {
			p1 := startIdx + 1
			args = append(args, baseName)
			spNameCond = fmt.Sprintf("fs.sp_name = $%d", p1)
		}
		normVal := strings.ToLower(val)
		valIdx := startIdx + len(args) + 1
		var valCond string
		switch op {
		case "co":
			args = append(args, "%"+escapeLikePattern(normVal)+"%")
			valCond = fmt.Sprintf(`fs.sp_value LIKE $%d ESCAPE '\'`, valIdx)
		case "sw":
			args = append(args, escapeLikePattern(normVal)+"%")
			valCond = fmt.Sprintf(`fs.sp_value LIKE $%d ESCAPE '\'`, valIdx)
		case "ew":
			args = append(args, "%"+escapeLikePattern(normVal))
			valCond = fmt.Sprintf(`fs.sp_value LIKE $%d ESCAPE '\'`, valIdx)
		case "gt":
			args = append(args, normVal)
			valCond = fmt.Sprintf("fs.sp_value > $%d", valIdx)
		case "ge":
			args = append(args, normVal)
			valCond = fmt.Sprintf("fs.sp_value >= $%d", valIdx)
		case "lt":
			args = append(args, normVal)
			valCond = fmt.Sprintf("fs.sp_value < $%d", valIdx)
		case "le":
			args = append(args, normVal)
			valCond = fmt.Sprintf("fs.sp_value <= $%d", valIdx)
		default: // eq, ne
			args = append(args, normVal)
			valCond = fmt.Sprintf("fs.sp_value = $%d", valIdx)
		}
		existsSQL := fmt.Sprintf(
			"EXISTS (SELECT 1 FROM spidx_string fs WHERE fs.tenant_id = r.tenant_id AND fs.res_type = %s AND fs.res_id = %s AND %s AND %s)",
			resTypeExpr, resIDExpr, spNameCond, valCond,
		)
		if op == "ne" {
			return "NOT " + existsSQL, args
		}
		return existsSQL, args
	}

	if baseCat == "reference" {
		spIdx := startIdx + 1
		args := []any{baseName}
		var orConds []string
		for part := range strings.SplitSeq(val, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			if parts := strings.SplitN(item, "/", 2); len(parts) == 2 {
				orConds = append(orConds, fmt.Sprintf("(frf.target_type = $%d AND frf.target_id = $%d)", startIdx+len(args)+1, startIdx+len(args)+2))
				args = append(args, parts[0], parts[1])
			} else if modifier != "" && modifier != "not" {
				orConds = append(orConds, fmt.Sprintf("(frf.target_type = $%d AND frf.target_id = $%d)", startIdx+len(args)+1, startIdx+len(args)+2))
				args = append(args, modifier, item)
			} else {
				orConds = append(orConds, fmt.Sprintf("(frf.target_id = $%d)", startIdx+len(args)+1))
				args = append(args, item)
			}
		}
		if len(orConds) == 0 {
			return "", nil
		}
		existsSQL := fmt.Sprintf(
			"EXISTS (SELECT 1 FROM spidx_reference frf WHERE frf.tenant_id = r.tenant_id AND frf.res_type = %s AND frf.res_id = %s AND frf.sp_name = $%d AND (%s))",
			resTypeExpr, resIDExpr, spIdx, strings.Join(orConds, " OR "),
		)
		if op == "ne" || modifier == "not" {
			return "NOT " + existsSQL, args
		}
		return existsSQL, args
	}

	if baseCat == "uri" {
		spIdx := startIdx + 1
		args := []any{baseName}
		var uConds []string
		var utConds []string
		effMod := modifier
		switch op {
		case "sb":
			effMod = "below"
		case "ss":
			effMod = "above"
		}
		for part := range strings.SplitSeq(val, ",") {
			v := strings.TrimSpace(part)
			if v == "" {
				continue
			}
			switch effMod {
			case "below":
				baseURI := strings.TrimSuffix(v, "/")
				p1 := startIdx + len(args) + 1
				p2 := startIdx + len(args) + 2
				p3 := startIdx + len(args) + 3
				args = append(args, v, baseURI, escapeLikePattern(baseURI)+"/%")
				uConds = append(uConds, fmt.Sprintf(`(fu.sp_value = $%d OR fu.sp_value = $%d OR fu.sp_value LIKE $%d ESCAPE '\')`, p1, p2, p3))
				utConds = append(utConds, fmt.Sprintf(`(fut.sp_value = $%d OR fut.sp_value = $%d OR fut.sp_value LIKE $%d ESCAPE '\')`, p1, p2, p3))
			case "above":
				ancestors := uriHierarchyAncestors(v)
				p1 := startIdx + len(args) + 1
				args = append(args, pq.Array(ancestors))
				uConds = append(uConds, fmt.Sprintf("(fu.sp_value = ANY($%d))", p1))
				utConds = append(utConds, fmt.Sprintf("(fut.sp_value = ANY($%d))", p1))
			default:
				p1 := startIdx + len(args) + 1
				switch op {
				case "co":
					args = append(args, "%"+escapeLikePattern(v)+"%")
					uConds = append(uConds, fmt.Sprintf(`(fu.sp_value LIKE $%d ESCAPE '\')`, p1))
					utConds = append(utConds, fmt.Sprintf(`(fut.sp_value LIKE $%d ESCAPE '\')`, p1))
				case "sw":
					args = append(args, escapeLikePattern(v)+"%")
					uConds = append(uConds, fmt.Sprintf(`(fu.sp_value LIKE $%d ESCAPE '\')`, p1))
					utConds = append(utConds, fmt.Sprintf(`(fut.sp_value LIKE $%d ESCAPE '\')`, p1))
				case "ew":
					args = append(args, "%"+escapeLikePattern(v))
					uConds = append(uConds, fmt.Sprintf(`(fu.sp_value LIKE $%d ESCAPE '\')`, p1))
					utConds = append(utConds, fmt.Sprintf(`(fut.sp_value LIKE $%d ESCAPE '\')`, p1))
				default:
					args = append(args, v)
					uConds = append(uConds, fmt.Sprintf("(fu.sp_value = $%d)", p1))
					utConds = append(utConds, fmt.Sprintf("(fut.sp_value = $%d)", p1))
				}
			}
		}
		if len(uConds) == 0 {
			return "", nil
		}
		combined := fmt.Sprintf(
			"(EXISTS (SELECT 1 FROM spidx_uri fu WHERE fu.tenant_id = r.tenant_id AND fu.res_type = %s AND fu.res_id = %s AND fu.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token fut WHERE fut.tenant_id = r.tenant_id AND fut.res_type = %s AND fut.res_id = %s AND fut.sp_name = $%d AND (%s)))",
			resTypeExpr, resIDExpr, spIdx, strings.Join(uConds, " OR "),
			resTypeExpr, resIDExpr, spIdx, strings.Join(utConds, " OR "),
		)
		if op == "ne" || modifier == "not" {
			return "NOT " + combined, args
		}
		return combined, args
	}

	// Default: Token search parameter (spidx_token)
	spColName := baseName
	if modifier == "of-type" {
		spColName = baseName + ":of-type"
	}
	spIdx := startIdx + 1
	args := []any{spColName}
	var orConds []string
	for part := range strings.SplitSeq(val, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		currIdx := startIdx + len(args)
		if modifier == "of-type" {
			if cond, otArgs := buildOfTypeTokenOrCond("ft", item, currIdx); cond != "" {
				orConds = append(orConds, cond)
				args = append(args, otArgs...)
			}
			continue
		}
		switch op {
		case "co":
			orConds = append(orConds, fmt.Sprintf(`(LOWER(ft.sp_value) LIKE $%d ESCAPE '\')`, currIdx+1))
			args = append(args, "%"+escapeLikePattern(strings.ToLower(item))+"%")
			continue
		case "sw":
			orConds = append(orConds, fmt.Sprintf(`(LOWER(ft.sp_value) LIKE $%d ESCAPE '\')`, currIdx+1))
			args = append(args, escapeLikePattern(strings.ToLower(item))+"%")
			continue
		case "ew":
			orConds = append(orConds, fmt.Sprintf(`(LOWER(ft.sp_value) LIKE $%d ESCAPE '\')`, currIdx+1))
			args = append(args, "%"+escapeLikePattern(strings.ToLower(item)))
			continue
		}
		if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
			sys, code := parts[0], parts[1]
			if sys == "" {
				orConds = append(orConds, fmt.Sprintf("(ft.sp_system = '' AND ft.sp_value = $%d)", currIdx+1))
				args = append(args, code)
			} else if code == "" {
				orConds = append(orConds, fmt.Sprintf("(ft.sp_system = $%d)", currIdx+1))
				args = append(args, sys)
			} else if store.IsEnumTokenParam(baseName) {
				normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
				upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
				orConds = append(orConds, fmt.Sprintf("((ft.sp_system = $%d OR ft.sp_system = '') AND ft.sp_value IN ($%d, $%d, $%d))",
					currIdx+1, currIdx+2, currIdx+3, currIdx+4))
				args = append(args, sys, code, normVal, upperVal)
			} else {
				orConds = append(orConds, fmt.Sprintf("(ft.sp_system = $%d AND ft.sp_value = $%d)", currIdx+1, currIdx+2))
				args = append(args, sys, code)
			}
		} else if store.IsEnumTokenParam(baseName) {
			normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
			upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
			orConds = append(orConds, fmt.Sprintf("(ft.sp_value IN ($%d, $%d, $%d))", currIdx+1, currIdx+2, currIdx+3))
			args = append(args, item, normVal, upperVal)
		} else {
			orConds = append(orConds, fmt.Sprintf("(ft.sp_value = $%d)", currIdx+1))
			args = append(args, item)
		}
	}
	if len(orConds) == 0 {
		return "", nil
	}
	existsSQL := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM spidx_token ft WHERE ft.tenant_id = r.tenant_id AND ft.res_type = %s AND ft.res_id = %s AND ft.sp_name = $%d AND (%s))",
		resTypeExpr, resIDExpr, spIdx, strings.Join(orConds, " OR "),
	)
	if op == "ne" || op == "ni" || modifier == "not" {
		return "NOT " + existsSQL, args
	}
	return existsSQL, args
}

func buildFilterChainedCondition(ch ChainedParam, op, parentTypeExpr, parentIDExpr string, hopIdx, startIdx int) (string, []any) {
	if hopIdx >= len(ch.Hops) {
		return "", nil
	}
	hop := ch.Hops[hopIdx]
	rfAlias := fmt.Sprintf("fcrf%d", hopIdx)
	var args []any
	refSpIdx := startIdx + 1
	args = append(args, hop.RefParam)

	var targetTypeCond string
	var nextTypeExpr string
	if hop.TargetType != "" {
		tTypeIdx := startIdx + 2
		args = append(args, hop.TargetType)
		targetTypeCond = fmt.Sprintf("AND (%s.target_type = $%d OR %s.target_type = '')", rfAlias, tTypeIdx, rfAlias)
		nextTypeExpr = fmt.Sprintf("$%d", tTypeIdx)
	} else {
		nextTypeExpr = rfAlias + ".target_type"
	}
	nextIDExpr := rfAlias + ".target_id"

	var innerCond string
	var innerArgs []any
	if hopIdx+1 < len(ch.Hops) {
		innerCond, innerArgs = buildFilterChainedCondition(ch, op, nextTypeExpr, nextIDExpr, hopIdx+1, startIdx+len(args))
	} else {
		leafParam := ch.TargetParam
		if ch.TargetModifier != "" {
			leafParam = ch.TargetParam + ":" + ch.TargetModifier
		}
		leafOp := op
		if op == "ne" {
			leafOp = "eq"
		}
		innerCond, innerArgs = buildFilterLeafConditionWithAlias(FilterExpr{
			Kind:  "param",
			Param: leafParam,
			Op:    leafOp,
			Value: ch.Value,
		}, nextTypeExpr, nextIDExpr, startIdx+len(args))
	}
	if innerCond == "" {
		return "", nil
	}
	args = append(args, innerArgs...)
	existsSQL := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM spidx_reference %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d %s AND %s)",
		rfAlias, rfAlias, rfAlias, parentTypeExpr, rfAlias, parentIDExpr, rfAlias, refSpIdx, targetTypeCond, innerCond,
	)
	if hopIdx == 0 && op == "ne" {
		return "NOT " + existsSQL, args
	}
	return existsSQL, args
}
