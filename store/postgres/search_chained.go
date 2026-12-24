package postgres

import (
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/flint-fhir/flint/store"
)

func (b *searchQueryBuilder) appendChainedFilters(params SearchParams) {
	// 6. Chained search parameters (e.g. Observation?patient.name=Smith, Observation?subject:Patient.name:exact=Smith, Observation?patient.organization.name=Acme)
	for _, chained := range params.Chained {
		hops := chained.Hops
		if len(hops) == 0 {
			hops = []ChainedHop{{RefParam: chained.RefParam, TargetType: chained.TargetType}}
		}

		targetParam, targetMod := store.SplitParamModifier(chained.TargetParam)
		if chained.TargetModifier != "" {
			targetMod = chained.TargetModifier
		}

		paramType := chained.ParamType
		if paramType == "" {
			cat := store.SearchParamCategory(targetParam)
			switch {
			case targetParam == "_id":
				paramType = "id"
			case cat == "string":
				paramType = "string"
			case cat == "date":
				paramType = "date"
			case cat == "quantity":
				paramType = "quantity"
			case cat == "reference":
				paramType = "reference"
			case cat == "uri" || ((targetMod == "below" || targetMod == "above") && cat != "token" && !strings.Contains(chained.Value, "|")):
				paramType = "uri"
			default:
				paramType = "token"
			}
		}

		prevTypeExpr := "r.res_type"
		prevIDExpr := "r.res_id"

		// Join intermediate hops (when len(hops) > 1)
		for _, hop := range hops[:len(hops)-1] {
			b.joinIdx++
			hopAlias := fmt.Sprintf("crf%d", b.joinIdx)
			if hop.TargetType != "" {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '')",
					hopAlias, hopAlias, hopAlias, prevTypeExpr, hopAlias, prevIDExpr, hopAlias, len(b.args)+1, hopAlias, len(b.args)+2, hopAlias,
				))
				b.args = append(b.args, hop.RefParam, hop.TargetType)
				prevTypeExpr = fmt.Sprintf("$%d", len(b.args))
			} else {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d",
					hopAlias, hopAlias, hopAlias, prevTypeExpr, hopAlias, prevIDExpr, hopAlias, len(b.args)+1,
				))
				b.args = append(b.args, hop.RefParam)
				prevTypeExpr = hopAlias + ".target_type"
			}
			prevIDExpr = hopAlias + ".target_id"
		}

		lastHop := hops[len(hops)-1]
		b.joinIdx++
		refAlias := fmt.Sprintf("crf%d", b.joinIdx)
		targetAlias := fmt.Sprintf("ctg%d", b.joinIdx)

		if paramType == "id" {
			var targetIDs []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				tid := strings.TrimSpace(part)
				if tid == "" {
					continue
				}
				if slashIdx := strings.LastIndex(tid, "/"); slashIdx != -1 {
					tid = tid[slashIdx+1:]
				}
				targetIDs = append(targetIDs, tid)
			}
			if len(targetIDs) == 0 {
				continue
			}
			if lastHop.TargetType != "" {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '') AND %s.target_id = ANY($%d)",
					refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(b.args)+1, refAlias, len(b.args)+2, refAlias, refAlias, len(b.args)+3,
				))
				b.args = append(b.args, lastHop.RefParam, lastHop.TargetType, pq.Array(targetIDs))
			} else {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND %s.target_id = ANY($%d)",
					refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(b.args)+1, refAlias, len(b.args)+2,
				))
				b.args = append(b.args, lastHop.RefParam, pq.Array(targetIDs))
			}
			continue
		}

		var targetTypeCond string
		if lastHop.TargetType != "" {
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '')",
				refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(b.args)+1, refAlias, len(b.args)+2, refAlias,
			))
			b.args = append(b.args, lastHop.RefParam, lastHop.TargetType)
			targetTypeCond = fmt.Sprintf("%s.res_type = $%d", targetAlias, len(b.args))
		} else {
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d",
				refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(b.args)+1,
			))
			b.args = append(b.args, lastHop.RefParam)
			targetTypeCond = fmt.Sprintf("%s.res_type = %s.target_type", targetAlias, refAlias)
		}

		switch paramType {
		case "token":
			savedArgsLen := len(b.args)
			spColName := targetParam
			if targetMod == "of-type" {
				spColName = targetParam + ":of-type"
			}
			spIdx := len(b.args) + 1
			b.args = append(b.args, spColName)
			var orConds []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if targetMod == "of-type" {
					if cond, otArgs := buildOfTypeTokenOrCond(targetAlias, item, len(b.args)); cond != "" {
						orConds = append(orConds, cond)
						b.args = append(b.args, otArgs...)
					}
					continue
				}
				if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
					sys, code := parts[0], parts[1]
					if sys == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", targetAlias, targetAlias, len(b.args)+1))
						b.args = append(b.args, code)
					} else if code == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d)", targetAlias, len(b.args)+1))
						b.args = append(b.args, sys)
					} else {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", targetAlias, len(b.args)+1, targetAlias, len(b.args)+2))
						b.args = append(b.args, sys, code)
					}
				} else if store.IsEnumTokenParam(targetParam) {
					normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
					upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value IN ($%d, $%d, $%d))", targetAlias, len(b.args)+1, len(b.args)+2, len(b.args)+3))
					b.args = append(b.args, item, normVal, upperVal)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value = $%d)", targetAlias, len(b.args)+1))
					b.args = append(b.args, item)
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			if targetMod == "not" {
				fmt.Fprintf(&b.whereExtraBuf,
					" AND NOT EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s))",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
				)
			} else {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_token %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		case "date":
			if dOp, err := ParseDateOp(chained.Value); err == nil {
				spIdx := len(b.args) + 1
				b.args = append(b.args, targetParam)
				cond, dateArgs := buildDateCondition(targetAlias, dOp, len(b.args))
				b.args = append(b.args, dateArgs...)
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_date %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND %s",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, cond,
				))
			}
		case "quantity":
			if qOp, err := ParseQuantityOp(chained.Value); err == nil {
				spIdx := len(b.args) + 1
				b.args = append(b.args, targetParam)
				cond, qArgs := buildQuantityCondition(targetAlias, qOp, len(b.args))
				b.args = append(b.args, qArgs...)
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_quantity %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND %s",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, cond,
				))
			}
		case "reference":
			savedArgsLen := len(b.args)
			spIdx := len(b.args) + 1
			b.args = append(b.args, targetParam)
			var orConds []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if parts := strings.SplitN(item, "/", 2); len(parts) == 2 {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", targetAlias, len(b.args)+1, targetAlias, len(b.args)+2))
					b.args = append(b.args, parts[0], parts[1])
				} else if targetMod != "" {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", targetAlias, len(b.args)+1, targetAlias, len(b.args)+2))
					b.args = append(b.args, targetMod, item)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.target_id = $%d)", targetAlias, len(b.args)+1))
					b.args = append(b.args, item)
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)",
				targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
			))
		case "uri":
			savedArgsLen := len(b.args)
			spIdx := len(b.args) + 1
			b.args = append(b.args, targetParam)
			utAlias := fmt.Sprintf("ctgu%d", b.joinIdx)
			utTargetTypeCond := strings.ReplaceAll(targetTypeCond, targetAlias+".", utAlias+".")
			var uConds []string
			var utConds []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				v := strings.TrimSpace(part)
				if v == "" {
					continue
				}
				switch targetMod {
				case "below":
					baseURI := strings.TrimSuffix(v, "/")
					p1 := len(b.args) + 1
					p2 := len(b.args) + 2
					p3 := len(b.args) + 3
					b.args = append(b.args, v, baseURI, escapeLikePattern(baseURI)+"/%")
					uConds = append(uConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, targetAlias, p1, targetAlias, p2, targetAlias, p3))
					utConds = append(utConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, utAlias, p1, utAlias, p2, utAlias, p3))
				case "above":
					ancestors := uriHierarchyAncestors(v)
					p1 := len(b.args) + 1
					b.args = append(b.args, pq.Array(ancestors))
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", targetAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", utAlias, p1))
				default:
					p1 := len(b.args) + 1
					b.args = append(b.args, v)
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = $%d)", targetAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = $%d)", utAlias, p1))
				}
			}
			if len(uConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			fmt.Fprintf(&b.whereExtraBuf,
				" AND (EXISTS (SELECT 1 FROM spidx_uri %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)))",
				targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(uConds, " OR "),
				utAlias, utAlias, utTargetTypeCond, utAlias, refAlias, utAlias, spIdx, strings.Join(utConds, " OR "),
			)
		default: // string
			savedArgsLen := len(b.args)
			var spNameCond string
			if targetMod == "text" {
				p1 := len(b.args) + 1
				p2 := len(b.args) + 2
				b.args = append(b.args, targetParam+":text", targetParam)
				spNameCond = fmt.Sprintf("(%s.sp_name = $%d OR %s.sp_name = $%d)", targetAlias, p1, targetAlias, p2)
			} else {
				spIdx := len(b.args) + 1
				b.args = append(b.args, targetParam)
				spNameCond = fmt.Sprintf("%s.sp_name = $%d", targetAlias, spIdx)
			}
			var orConds []string
			for _, part := range store.SplitSearchORValues(chained.Value) {
				v := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(part)))
				if v == "" {
					continue
				}
				switch targetMod {
				case "exact":
					orConds = append(orConds, fmt.Sprintf("%s.sp_value = $%d", targetAlias, len(b.args)+1))
					b.args = append(b.args, v)
				case "contains", "text":
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, targetAlias, len(b.args)+1))
					b.args = append(b.args, "%"+escapeLikePattern(v)+"%")
				default:
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, targetAlias, len(b.args)+1))
					b.args = append(b.args, escapeLikePattern(v)+"%")
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_string %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s AND (%s)",
				targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, spNameCond, strings.Join(orConds, " OR "),
			))
		}
	}
}

func (b *searchQueryBuilder) appendHasFilters(params SearchParams) {
	// 6b. Reverse chained search parameters (_has:<SourceType>:<RefParam>:<SearchParam>=<Value>)
	for _, hp := range params.Has {
		cond, hasArgs := buildHasExistsCondition(hp, len(b.args))
		if cond != "" {
			b.whereExtraBuf.WriteString(" AND ")
			b.whereExtraBuf.WriteString(cond)
			b.args = append(b.args, hasArgs...)
		}
	}
}

func buildHasExistsCondition(hp HasParam, startIdx int) (string, []any) {
	return buildHasExistsConditionWithAlias(hp, "r", 0, startIdx)
}

func buildHasExistsConditionWithAlias(hp HasParam, parentAlias string, depth int, startIdx int) (string, []any) {
	hrfAlias := fmt.Sprintf("hrf%d", depth)
	hrAlias := fmt.Sprintf("hr%d", depth)
	hspAlias := fmt.Sprintf("hsp%d", depth)

	args := []any{hp.SourceType, hp.RefParam}
	srcIdx := startIdx + 1
	refIdx := startIdx + 2

	if hp.Child != nil {
		childCond, childArgs := buildHasExistsConditionWithAlias(*hp.Child, hrAlias, depth+1, startIdx+len(args))
		if childCond == "" {
			return "", nil
		}
		args = append(args, childArgs...)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = '') AND %s)`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias, childCond,
		), args
	}

	paramType := hp.ParamType
	if paramType == "" {
		hpCat := store.SearchParamCategory(hp.SearchParam)
		switch {
		case hp.SearchParam == "_id":
			paramType = "id"
		case hpCat == "string":
			paramType = "string"
		case hpCat == "date":
			paramType = "date"
		case hpCat == "quantity":
			paramType = "quantity"
		case hpCat == "reference":
			paramType = "reference"
		default:
			paramType = "token"
		}
	}

	if paramType == "id" {
		idVal := strings.TrimSpace(hp.Value)
		if slashIdx := strings.LastIndex(idVal, "/"); slashIdx != -1 {
			idVal = idVal[slashIdx+1:]
		}
		args = append(args, idVal)
		idIdx := startIdx + len(args)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.res_id = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, idIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	}

	searchBase, searchMod := store.SplitParamModifier(hp.SearchParam)
	spIdx := startIdx + 3
	spColVal := searchBase
	if searchMod == "text" && store.SearchParamCategory(searchBase) != "string" {
		spColVal = searchBase + ":text"
	} else if searchMod == "of-type" {
		spColVal = searchBase + ":of-type"
	}
	args = append(args, spColVal)

	switch paramType {
	case "string":
		unescapedHP := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(hp.Value)))
		likePattern := escapeLikePattern(unescapedHP) + "%"
		if searchMod == "contains" || searchMod == "text" {
			likePattern = "%" + escapeLikePattern(unescapedHP) + "%"
		}
		args = append(args, likePattern)
		valIdx := startIdx + len(args)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_string %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s.sp_value LIKE $%d ESCAPE '\' WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, hspAlias, valIdx,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	case "date":
		dOp, err := ParseDateOp(hp.Value)
		if err != nil {
			return "", nil
		}
		cond, dArgs := buildDateCondition(hspAlias, dOp, startIdx+len(args))
		args = append(args, dArgs...)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_date %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, cond,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	case "quantity":
		qOp, err := ParseQuantityOp(hp.Value)
		if err != nil {
			return "", nil
		}
		cond, qArgs := buildQuantityCondition(hspAlias, qOp, startIdx+len(args))
		args = append(args, qArgs...)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_quantity %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, cond,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	case "reference":
		refVal := strings.TrimSpace(hp.Value)
		if parts := strings.SplitN(refVal, "/", 2); len(parts) == 2 {
			args = append(args, parts[0], parts[1])
			tTypeIdx := startIdx + len(args) - 1
			tIDIdx := startIdx + len(args)
			return fmt.Sprintf(
				`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_reference %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s.target_type = $%d AND %s.target_id = $%d WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
				hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
				hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, hspAlias, tTypeIdx, hspAlias, tIDIdx,
				hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
			), args
		}
		args = append(args, refVal)
		tIDIdx := startIdx + len(args)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_reference %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s.target_id = $%d WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, hspAlias, tIDIdx,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	case "uri":
		args = append(args, strings.TrimSpace(hp.Value))
		valIdx := startIdx + len(args)
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_uri %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND %s.sp_value = $%d WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, hspAlias, valIdx,
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	default: // token
		var orConds []string
		for part := range strings.SplitSeq(hp.Value, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			currIdx := startIdx + len(args)
			if searchMod == "of-type" {
				if cond, otArgs := buildOfTypeTokenOrCond(hspAlias, item, currIdx); cond != "" {
					orConds = append(orConds, cond)
					args = append(args, otArgs...)
				}
				continue
			}
			if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
				sys, code := parts[0], parts[1]
				if sys == "" {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", hspAlias, hspAlias, currIdx+1))
					args = append(args, code)
				} else if code == "" {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d)", hspAlias, currIdx+1))
					args = append(args, sys)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", hspAlias, currIdx+1, hspAlias, currIdx+2))
					args = append(args, sys, code)
				}
			} else if store.IsEnumTokenParam(searchBase) {
				normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
				upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
				orConds = append(orConds, fmt.Sprintf("(%s.sp_value IN ($%d, $%d, $%d))", hspAlias, currIdx+1, currIdx+2, currIdx+3))
				args = append(args, item, normVal, upperVal)
			} else {
				orConds = append(orConds, fmt.Sprintf("(%s.sp_value = $%d)", hspAlias, currIdx+1))
				args = append(args, item)
			}
		}
		if len(orConds) == 0 {
			return "", nil
		}
		return fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_reference %s JOIN fhir_resource %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.is_deleted = FALSE JOIN spidx_token %s ON %s.tenant_id = %s.tenant_id AND %s.res_type = %s.res_type AND %s.res_id = %s.res_id AND %s.sp_name = $%d AND (%s) WHERE %s.tenant_id = %s.tenant_id AND %s.res_type = $%d AND %s.sp_name = $%d AND %s.target_id = %s.res_id AND (%s.target_type = %s.res_type OR %s.target_type = ''))`,
			hrfAlias, hrAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias, hrfAlias, hrAlias,
			hspAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, hrfAlias, hspAlias, spIdx, strings.Join(orConds, " OR "),
			hrfAlias, parentAlias, hrfAlias, srcIdx, hrfAlias, refIdx, hrfAlias, parentAlias, hrfAlias, parentAlias, hrfAlias,
		), args
	}
}
