package postgres

import (
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/flint-fhir/flint/store"
)

func (b *searchQueryBuilder) appendStringFilters(params SearchParams) {
	// 1. String search parameters (spidx_string) — supports :exact, :contains, :text, multipleOr (comma), and multipleAnd
	stringFilters := params.StringFilters
	if len(stringFilters) == 0 && len(params.Strings) > 0 {
		stringFilters = make(map[string][]string, len(params.Strings))
		for k, v := range params.Strings {
			stringFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range stringFilters {
		baseName, modifier := store.SplitParamModifier(spKey)
		for _, rawVal := range filterVals {
			savedArgsLen := len(b.args)
			var orConds []string
			b.joinIdx++
			alias := fmt.Sprintf("s%d", b.joinIdx)
			var spNameCond string
			if modifier == "text" {
				p1 := len(b.args) + 1
				p2 := len(b.args) + 2
				b.args = append(b.args, baseName+":text", baseName)
				spNameCond = fmt.Sprintf("(%s.sp_name = $%d OR %s.sp_name = $%d)", alias, p1, alias, p2)
			} else {
				spIdx := len(b.args) + 1
				b.args = append(b.args, baseName)
				spNameCond = fmt.Sprintf("%s.sp_name = $%d", alias, spIdx)
			}
			for _, part := range store.SplitSearchORValues(rawVal) {
				v := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(part)))
				if v == "" {
					continue
				}
				switch modifier {
				case "exact":
					orConds = append(orConds, fmt.Sprintf("%s.sp_value = $%d", alias, len(b.args)+1))
					b.args = append(b.args, v)
				case "contains", "text":
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, alias, len(b.args)+1))
					b.args = append(b.args, "%"+escapeLikePattern(v)+"%")
				default:
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, alias, len(b.args)+1))
					b.args = append(b.args, escapeLikePattern(v)+"%")
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_string %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s AND (%s)",
				alias, alias, alias, alias, spNameCond, strings.Join(orConds, " OR "),
			))
		}
	}
}

func (b *searchQueryBuilder) appendTokenFilters(params SearchParams) {
	// 2. Token search parameters (spidx_token) — supports system|code, :not, multipleOr (comma), and multipleAnd
	tokenFilters := params.TokenFilters
	if len(tokenFilters) == 0 && len(params.Tokens) > 0 {
		tokenFilters = make(map[string][]string, len(params.Tokens))
		for k, v := range params.Tokens {
			tokenFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range tokenFilters {
		baseName, modifier := store.SplitParamModifier(spKey)
		spColName := baseName
		if modifier == "of-type" {
			spColName = baseName + ":of-type"
		}
		for _, rawVal := range filterVals {
			savedArgsLen := len(b.args)
			b.joinIdx++
			alias := fmt.Sprintf("t%d", b.joinIdx)
			spIdx := len(b.args) + 1
			b.args = append(b.args, spColName)
			var orConds []string
			for part := range strings.SplitSeq(rawVal, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if modifier == "of-type" {
					if cond, otArgs := buildOfTypeTokenOrCond(alias, item, len(b.args)); cond != "" {
						orConds = append(orConds, cond)
						b.args = append(b.args, otArgs...)
					}
					continue
				}
				if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
					sys := parts[0]
					code := parts[1]
					if sys == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", alias, alias, len(b.args)+1))
						b.args = append(b.args, code)
					} else if code == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d)", alias, len(b.args)+1))
						b.args = append(b.args, sys)
					} else if store.IsEnumTokenParam(baseName) {
						normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
						upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
						orConds = append(orConds, fmt.Sprintf("((%s.sp_system = $%d OR %s.sp_system = '') AND %s.sp_value IN ($%d, $%d, $%d))",
							alias, len(b.args)+1, alias, alias, len(b.args)+2, len(b.args)+3, len(b.args)+4))
						b.args = append(b.args, sys, code, normVal, upperVal)
					} else {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(b.args)+1, alias, len(b.args)+2))
						b.args = append(b.args, sys, code)
					}
				} else if store.IsEnumTokenParam(baseName) {
					normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
					upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value IN ($%d, $%d, $%d))", alias, len(b.args)+1, len(b.args)+2, len(b.args)+3))
					b.args = append(b.args, item, normVal, upperVal)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value = $%d)", alias, len(b.args)+1))
					b.args = append(b.args, item)
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			if modifier == "not" {
				fmt.Fprintf(&b.whereExtraBuf,
					" AND NOT EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s))",
					alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
				)
			} else {
				b.joins = append(b.joins, fmt.Sprintf(
					"JOIN spidx_token %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)",
					alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		}
	}
}

func (b *searchQueryBuilder) appendDateFilters(params SearchParams) {
	// 3. Date search parameters (spidx_date) — supports multi-bound ranges on the same row
	dateFilters := params.DateFilters
	if len(dateFilters) == 0 && len(params.Dates) > 0 {
		dateFilters = make(map[string][]DateOp, len(params.Dates))
		for k, v := range params.Dates {
			dateFilters[k] = []DateOp{v}
		}
	}
	for spName, ops := range dateFilters {
		if len(ops) == 0 {
			continue
		}
		b.joinIdx++
		alias := fmt.Sprintf("d%d", b.joinIdx)
		spIdx := len(b.args) + 1
		b.args = append(b.args, spName)
		condParts := make([]string, 0, len(ops))
		for _, dateOp := range ops {
			cond, dateArgs := buildDateCondition(alias, dateOp, len(b.args))
			condParts = append(condParts, cond)
			b.args = append(b.args, dateArgs...)
		}
		b.joins = append(b.joins, fmt.Sprintf(
			"JOIN spidx_date %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND %s",
			alias, alias, alias, alias, alias, spIdx, strings.Join(condParts, " AND "),
		))
	}
}

func (b *searchQueryBuilder) appendQuantityFilters(params SearchParams) {
	// 4. Quantity search parameters (spidx_quantity) — supports multi-bound ranges on the same row
	quantityFilters := params.QuantityFilters
	if len(quantityFilters) == 0 && len(params.Quantities) > 0 {
		quantityFilters = make(map[string][]QuantityOp, len(params.Quantities))
		for k, v := range params.Quantities {
			quantityFilters[k] = []QuantityOp{v}
		}
	}
	for spName, ops := range quantityFilters {
		if len(ops) == 0 {
			continue
		}
		b.joinIdx++
		alias := fmt.Sprintf("q%d", b.joinIdx)
		spIdx := len(b.args) + 1
		b.args = append(b.args, spName)
		condParts := make([]string, 0, len(ops))
		for _, qOp := range ops {
			cond, qArgs := buildQuantityCondition(alias, qOp, len(b.args))
			condParts = append(condParts, cond)
			b.args = append(b.args, qArgs...)
		}
		b.joins = append(b.joins, fmt.Sprintf(
			"JOIN spidx_quantity %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND %s",
			alias, alias, alias, alias, alias, spIdx, strings.Join(condParts, " AND "),
		))
	}
}

func (b *searchQueryBuilder) appendReferenceFilters(params SearchParams) {
	// 5. Reference search parameters (spidx_reference) — supports TargetType/id, :TargetType modifier, :identifier modifier, and multipleOr
	referenceFilters := params.ReferenceFilters
	if len(referenceFilters) == 0 && len(params.References) > 0 {
		referenceFilters = make(map[string][]string, len(params.References))
		for k, v := range params.References {
			referenceFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range referenceFilters {
		baseName, modType := store.SplitParamModifier(spKey)
		if strings.EqualFold(modType, "identifier") {
			for _, rawVal := range filterVals {
				savedArgsLen := len(b.args)
				b.joinIdx++
				rfAlias := fmt.Sprintf("rf%d", b.joinIdx)
				rtAlias := fmt.Sprintf("rt%d", b.joinIdx)
				ltAlias := fmt.Sprintf("lt%d", b.joinIdx)
				baseIdx := len(b.args) + 1
				logicalIdx := len(b.args) + 2
				b.args = append(b.args, baseName, baseName+":identifier")
				var rtConds []string
				var ltConds []string
				for part := range strings.SplitSeq(rawVal, ",") {
					item := strings.TrimSpace(part)
					if item == "" {
						continue
					}
					if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
						sys, code := parts[0], parts[1]
						if sys == "" {
							cIdx := len(b.args) + 1
							b.args = append(b.args, code)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", rtAlias, rtAlias, cIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", ltAlias, ltAlias, cIdx))
						} else if code == "" {
							sIdx := len(b.args) + 1
							b.args = append(b.args, sys)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = $%d)", rtAlias, sIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = $%d)", ltAlias, sIdx))
						} else {
							sIdx := len(b.args) + 1
							cIdx := len(b.args) + 2
							b.args = append(b.args, sys, code)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", rtAlias, sIdx, rtAlias, cIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", ltAlias, sIdx, ltAlias, cIdx))
						}
					} else {
						cIdx := len(b.args) + 1
						b.args = append(b.args, item)
						rtConds = append(rtConds, fmt.Sprintf("(%s.sp_value = $%d)", rtAlias, cIdx))
						ltConds = append(ltConds, fmt.Sprintf("(%s.sp_value = $%d)", ltAlias, cIdx))
					}
				}
				if len(rtConds) == 0 {
					b.args = b.args[:savedArgsLen]
					continue
				}
				fmt.Fprintf(&b.whereExtraBuf,
					" AND (EXISTS (SELECT 1 FROM spidx_reference %s JOIN spidx_token %s ON %s.tenant_id = %s.tenant_id AND (%s.res_type = %s.target_type OR %s.target_type = '') AND %s.res_id = %s.target_id AND %s.sp_name = 'identifier' WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)))",
					rfAlias, rtAlias, rtAlias, rfAlias, rtAlias, rfAlias, rfAlias, rtAlias, rfAlias, rtAlias,
					rfAlias, rfAlias, rfAlias, rfAlias, baseIdx, strings.Join(rtConds, " OR "),
					ltAlias, ltAlias, ltAlias, ltAlias, ltAlias, logicalIdx, strings.Join(ltConds, " OR "),
				)
			}
			continue
		}
		for _, rawVal := range filterVals {
			savedArgsLen := len(b.args)
			b.joinIdx++
			alias := fmt.Sprintf("rf%d", b.joinIdx)
			spIdx := len(b.args) + 1
			b.args = append(b.args, baseName)
			var orConds []string
			for part := range strings.SplitSeq(rawVal, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				parts := strings.SplitN(item, "/", 2)
				if len(parts) == 2 {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", alias, len(b.args)+1, alias, len(b.args)+2))
					b.args = append(b.args, parts[0], parts[1])
				} else if modType != "" {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", alias, len(b.args)+1, alias, len(b.args)+2))
					b.args = append(b.args, modType, item)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.target_id = $%d)", alias, len(b.args)+1))
					b.args = append(b.args, item)
				}
			}
			if len(orConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			b.joins = append(b.joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)",
				alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
			))
		}
	}
}

func (b *searchQueryBuilder) appendURIFilters(params SearchParams) {
	// 5b. URI search parameters (spidx_uri with spidx_token fallback) — supports exact match, :below, :above, multipleOr, and multipleAnd
	uriFilters := params.URIFilters
	if len(uriFilters) == 0 && len(params.URIs) > 0 {
		uriFilters = make(map[string][]string, len(params.URIs))
		for k, v := range params.URIs {
			uriFilters[k] = []string{v}
		}
	}
	for spKey, filterVals := range uriFilters {
		baseName, modifier := store.SplitParamModifier(spKey)
		for _, rawVal := range filterVals {
			savedArgsLen := len(b.args)
			b.joinIdx++
			uAlias := fmt.Sprintf("u%d", b.joinIdx)
			utAlias := fmt.Sprintf("ut%d", b.joinIdx)
			spIdx := len(b.args) + 1
			b.args = append(b.args, baseName)
			var uConds []string
			var utConds []string
			for part := range strings.SplitSeq(rawVal, ",") {
				v := strings.TrimSpace(part)
				if v == "" {
					continue
				}
				switch modifier {
				case "below":
					baseURI := strings.TrimSuffix(v, "/")
					p1 := len(b.args) + 1
					p2 := len(b.args) + 2
					p3 := len(b.args) + 3
					b.args = append(b.args, v, baseURI, escapeLikePattern(baseURI)+"/%")
					uConds = append(uConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, uAlias, p1, uAlias, p2, uAlias, p3))
					utConds = append(utConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, utAlias, p1, utAlias, p2, utAlias, p3))
				case "above":
					ancestors := uriHierarchyAncestors(v)
					p1 := len(b.args) + 1
					b.args = append(b.args, pq.Array(ancestors))
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", uAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", utAlias, p1))
				default:
					p1 := len(b.args) + 1
					b.args = append(b.args, v)
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = $%d)", uAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = $%d)", utAlias, p1))
				}
			}
			if len(uConds) == 0 {
				b.args = b.args[:savedArgsLen]
				continue
			}
			fmt.Fprintf(&b.whereExtraBuf,
				" AND (EXISTS (SELECT 1 FROM spidx_uri %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)))",
				uAlias, uAlias, uAlias, uAlias, uAlias, spIdx, strings.Join(uConds, " OR "),
				utAlias, utAlias, utAlias, utAlias, utAlias, spIdx, strings.Join(utConds, " OR "),
			)
		}
	}
}

func buildOfTypeTokenOrCond(alias, item string, startIdx int) (string, []any) {
	parts := strings.SplitN(item, "|", 3)
	if len(parts) != 3 {
		return "", nil
	}
	typeSys := strings.TrimSpace(parts[0])
	typeCode := strings.TrimSpace(parts[1])
	idVal := strings.TrimSpace(parts[2])
	if typeCode == "" || idVal == "" {
		return "", nil
	}
	if typeSys != "" {
		return fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, startIdx+1, alias, startIdx+2),
			[]any{typeSys + "|" + typeCode, idVal}
	}
	return fmt.Sprintf(`((%s.sp_system = $%d OR %s.sp_system LIKE $%d ESCAPE '\') AND %s.sp_value = $%d)`, alias, startIdx+1, alias, startIdx+2, alias, startIdx+3),
		[]any{"|" + typeCode, "%|" + escapeLikePattern(typeCode), idVal}
}
