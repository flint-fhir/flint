package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/flint-fhir/flint/store"
)

type queryExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Search executes a FHIR search query using the covering spidx_* tables.
// It performs an intersection (AND) of all provided search parameters,
// and resolves any requested _include or _revinclude resources.
func (s *Store) Search(ctx context.Context, params SearchParams) (*SearchResults, error) {
	var res *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		var txErr error
		res, txErr = s.searchWithExecutor(ctx, tx, params)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Store) searchWithExecutor(ctx context.Context, exec queryExecer, params SearchParams) (*SearchResults, error) {
	if params.Count <= 0 {
		params.Count = 20
	}
	if params.Count > MaxSearchCount {
		params.Count = MaxSearchCount
	}
	if params.Offset < 0 {
		params.Offset = 0
	}

	var resTypeCond string
	var resTypeArg any
	switch {
	case params.ResType != "":
		resTypeCond = "r.res_type = $2"
		resTypeArg = params.ResType
	case len(params.ResTypes) > 0:
		resTypeCond = "r.res_type = ANY($2)"
		resTypeArg = pq.Array(params.ResTypes)
	default:
		resTypeCond = "($2 = '' OR r.res_type = $2)"
		resTypeArg = ""
	}

	args := []any{params.TenantID, resTypeArg}
	joins := []string{}
	var whereExtraBuf strings.Builder
	joinIdx := 0

	if params.ResType != "" && len(params.ResTypes) > 0 {
		fmt.Fprintf(&whereExtraBuf, " AND r.res_type = ANY($%d)", len(args)+1)
		args = append(args, pq.Array(params.ResTypes))
	}

	if params.CompartmentType != "" && params.CompartmentID != "" {
		compType := CanonicalCompartmentType(params.CompartmentType)
		compID := strings.TrimSpace(params.CompartmentID)
		if idx := strings.LastIndex(compID, "/"); idx != -1 {
			compID = compID[idx+1:]
		}
		if compType != "" && compID != "" {
			ctIdx := len(args) + 1
			cidIdx := len(args) + 2
			args = append(args, compType, compID)
			fmt.Fprintf(&whereExtraBuf,
				` AND ((r.res_type = $%d AND r.res_id = $%d) OR EXISTS (SELECT 1 FROM spidx_reference crf WHERE crf.tenant_id = r.tenant_id AND crf.res_type = r.res_type AND crf.res_id = r.res_id AND crf.target_id = $%d AND (crf.target_type = $%d OR crf.target_type = '')) OR (r.res_type = 'Provenance' AND EXISTS (SELECT 1 FROM spidx_reference rf_prov JOIN spidx_reference rf_comp ON rf_comp.tenant_id = rf_prov.tenant_id AND rf_comp.res_type = rf_prov.target_type AND rf_comp.res_id = rf_prov.target_id WHERE rf_prov.tenant_id = r.tenant_id AND rf_prov.res_type = 'Provenance' AND rf_prov.res_id = r.res_id AND rf_prov.sp_name = 'target' AND rf_comp.target_id = $%d AND (rf_comp.target_type = $%d OR rf_comp.target_type = ''))))`,
				ctIdx, cidIdx, cidIdx, ctIdx, cidIdx, ctIdx,
			)
		}
	}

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
			var orConds []string
			joinIdx++
			alias := fmt.Sprintf("s%d", joinIdx)
			var spNameCond string
			if modifier == "text" {
				p1 := len(args) + 1
				p2 := len(args) + 2
				args = append(args, baseName+":text", baseName)
				spNameCond = fmt.Sprintf("(%s.sp_name = $%d OR %s.sp_name = $%d)", alias, p1, alias, p2)
			} else {
				spIdx := len(args) + 1
				args = append(args, baseName)
				spNameCond = fmt.Sprintf("%s.sp_name = $%d", alias, spIdx)
			}
			for _, part := range store.SplitSearchORValues(rawVal) {
				v := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(part)))
				if v == "" {
					continue
				}
				switch modifier {
				case "exact":
					orConds = append(orConds, fmt.Sprintf("%s.sp_value = $%d", alias, len(args)+1))
					args = append(args, v)
				case "contains", "text":
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, alias, len(args)+1))
					args = append(args, "%"+escapeLikePattern(v)+"%")
				default:
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, alias, len(args)+1))
					args = append(args, escapeLikePattern(v)+"%")
				}
			}
			if len(orConds) > 0 {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_string %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s AND (%s)",
					alias, alias, alias, alias, spNameCond, strings.Join(orConds, " OR "),
				))
			}
		}
	}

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
			joinIdx++
			alias := fmt.Sprintf("t%d", joinIdx)
			spIdx := len(args) + 1
			args = append(args, spColName)
			var orConds []string
			for part := range strings.SplitSeq(rawVal, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if modifier == "of-type" {
					if cond, otArgs := buildOfTypeTokenOrCond(alias, item, len(args)); cond != "" {
						orConds = append(orConds, cond)
						args = append(args, otArgs...)
					}
					continue
				}
				if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
					sys := parts[0]
					code := parts[1]
					if sys == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", alias, alias, len(args)+1))
						args = append(args, code)
					} else if code == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d)", alias, len(args)+1))
						args = append(args, sys)
					} else if store.IsEnumTokenParam(baseName) {
						normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
						upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
						orConds = append(orConds, fmt.Sprintf("((%s.sp_system = $%d OR %s.sp_system = '') AND %s.sp_value IN ($%d, $%d, $%d))",
							alias, len(args)+1, alias, alias, len(args)+2, len(args)+3, len(args)+4))
						args = append(args, sys, code, normVal, upperVal)
					} else {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(args)+1, alias, len(args)+2))
						args = append(args, sys, code)
					}
				} else if store.IsEnumTokenParam(baseName) {
					normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
					upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value IN ($%d, $%d, $%d))", alias, len(args)+1, len(args)+2, len(args)+3))
					args = append(args, item, normVal, upperVal)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value = $%d)", alias, len(args)+1))
					args = append(args, item)
				}
			}
			if len(orConds) == 0 {
				continue
			}
			if modifier == "not" {
				fmt.Fprintf(&whereExtraBuf,
					" AND NOT EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s))",
					alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
				)
			} else {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_token %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)",
					alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		}
	}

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
		joinIdx++
		alias := fmt.Sprintf("d%d", joinIdx)
		spIdx := len(args) + 1
		args = append(args, spName)
		condParts := make([]string, 0, len(ops))
		for _, dateOp := range ops {
			cond, dateArgs := buildDateCondition(alias, dateOp, len(args))
			condParts = append(condParts, cond)
			args = append(args, dateArgs...)
		}
		joins = append(joins, fmt.Sprintf(
			"JOIN spidx_date %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND %s",
			alias, alias, alias, alias, alias, spIdx, strings.Join(condParts, " AND "),
		))
	}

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
		joinIdx++
		alias := fmt.Sprintf("q%d", joinIdx)
		spIdx := len(args) + 1
		args = append(args, spName)
		condParts := make([]string, 0, len(ops))
		for _, qOp := range ops {
			cond, qArgs := buildQuantityCondition(alias, qOp, len(args))
			condParts = append(condParts, cond)
			args = append(args, qArgs...)
		}
		joins = append(joins, fmt.Sprintf(
			"JOIN spidx_quantity %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND %s",
			alias, alias, alias, alias, alias, spIdx, strings.Join(condParts, " AND "),
		))
	}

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
				joinIdx++
				rfAlias := fmt.Sprintf("rf%d", joinIdx)
				rtAlias := fmt.Sprintf("rt%d", joinIdx)
				ltAlias := fmt.Sprintf("lt%d", joinIdx)
				baseIdx := len(args) + 1
				logicalIdx := len(args) + 2
				args = append(args, baseName, baseName+":identifier")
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
							cIdx := len(args) + 1
							args = append(args, code)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", rtAlias, rtAlias, cIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", ltAlias, ltAlias, cIdx))
						} else if code == "" {
							sIdx := len(args) + 1
							args = append(args, sys)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = $%d)", rtAlias, sIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = $%d)", ltAlias, sIdx))
						} else {
							sIdx := len(args) + 1
							cIdx := len(args) + 2
							args = append(args, sys, code)
							rtConds = append(rtConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", rtAlias, sIdx, rtAlias, cIdx))
							ltConds = append(ltConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", ltAlias, sIdx, ltAlias, cIdx))
						}
					} else {
						cIdx := len(args) + 1
						args = append(args, item)
						rtConds = append(rtConds, fmt.Sprintf("(%s.sp_value = $%d)", rtAlias, cIdx))
						ltConds = append(ltConds, fmt.Sprintf("(%s.sp_value = $%d)", ltAlias, cIdx))
					}
				}
				if len(rtConds) > 0 {
					fmt.Fprintf(&whereExtraBuf,
						" AND (EXISTS (SELECT 1 FROM spidx_reference %s JOIN spidx_token %s ON %s.tenant_id = %s.tenant_id AND (%s.res_type = %s.target_type OR %s.target_type = '') AND %s.res_id = %s.target_id AND %s.sp_name = 'identifier' WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)))",
						rfAlias, rtAlias, rtAlias, rfAlias, rtAlias, rfAlias, rfAlias, rtAlias, rfAlias, rtAlias,
						rfAlias, rfAlias, rfAlias, rfAlias, baseIdx, strings.Join(rtConds, " OR "),
						ltAlias, ltAlias, ltAlias, ltAlias, ltAlias, logicalIdx, strings.Join(ltConds, " OR "),
					)
				}
			}
			continue
		}
		for _, rawVal := range filterVals {
			joinIdx++
			alias := fmt.Sprintf("rf%d", joinIdx)
			spIdx := len(args) + 1
			args = append(args, baseName)
			var orConds []string
			for part := range strings.SplitSeq(rawVal, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				parts := strings.SplitN(item, "/", 2)
				if len(parts) == 2 {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", alias, len(args)+1, alias, len(args)+2))
					args = append(args, parts[0], parts[1])
				} else if modType != "" {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", alias, len(args)+1, alias, len(args)+2))
					args = append(args, modType, item)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.target_id = $%d)", alias, len(args)+1))
					args = append(args, item)
				}
			}
			if len(orConds) > 0 {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)",
					alias, alias, alias, alias, alias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		}
	}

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
			joinIdx++
			uAlias := fmt.Sprintf("u%d", joinIdx)
			utAlias := fmt.Sprintf("ut%d", joinIdx)
			spIdx := len(args) + 1
			args = append(args, baseName)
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
					p1 := len(args) + 1
					p2 := len(args) + 2
					p3 := len(args) + 3
					args = append(args, v, baseURI, escapeLikePattern(baseURI)+"/%")
					uConds = append(uConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, uAlias, p1, uAlias, p2, uAlias, p3))
					utConds = append(utConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, utAlias, p1, utAlias, p2, utAlias, p3))
				case "above":
					ancestors := uriHierarchyAncestors(v)
					p1 := len(args) + 1
					args = append(args, pq.Array(ancestors))
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", uAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", utAlias, p1))
				default:
					p1 := len(args) + 1
					args = append(args, v)
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = $%d)", uAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = $%d)", utAlias, p1))
				}
			}
			if len(uConds) > 0 {
				fmt.Fprintf(&whereExtraBuf,
					" AND (EXISTS (SELECT 1 FROM spidx_uri %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = $%d AND (%s)))",
					uAlias, uAlias, uAlias, uAlias, uAlias, spIdx, strings.Join(uConds, " OR "),
					utAlias, utAlias, utAlias, utAlias, utAlias, spIdx, strings.Join(utConds, " OR "),
				)
			}
		}
	}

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
			joinIdx++
			hopAlias := fmt.Sprintf("crf%d", joinIdx)
			if hop.TargetType != "" {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '')",
					hopAlias, hopAlias, hopAlias, prevTypeExpr, hopAlias, prevIDExpr, hopAlias, len(args)+1, hopAlias, len(args)+2, hopAlias,
				))
				args = append(args, hop.RefParam, hop.TargetType)
				prevTypeExpr = fmt.Sprintf("$%d", len(args))
			} else {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d",
					hopAlias, hopAlias, hopAlias, prevTypeExpr, hopAlias, prevIDExpr, hopAlias, len(args)+1,
				))
				args = append(args, hop.RefParam)
				prevTypeExpr = hopAlias + ".target_type"
			}
			prevIDExpr = hopAlias + ".target_id"
		}

		lastHop := hops[len(hops)-1]
		joinIdx++
		refAlias := fmt.Sprintf("crf%d", joinIdx)
		targetAlias := fmt.Sprintf("ctg%d", joinIdx)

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
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '') AND %s.target_id = ANY($%d)",
					refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(args)+1, refAlias, len(args)+2, refAlias, refAlias, len(args)+3,
				))
				args = append(args, lastHop.RefParam, lastHop.TargetType, pq.Array(targetIDs))
			} else {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND %s.target_id = ANY($%d)",
					refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(args)+1, refAlias, len(args)+2,
				))
				args = append(args, lastHop.RefParam, pq.Array(targetIDs))
			}
			continue
		}

		var targetTypeCond string
		if lastHop.TargetType != "" {
			joins = append(joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d AND (%s.target_type = $%d OR %s.target_type = '')",
				refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(args)+1, refAlias, len(args)+2, refAlias,
			))
			args = append(args, lastHop.RefParam, lastHop.TargetType)
			targetTypeCond = fmt.Sprintf("%s.res_type = $%d", targetAlias, len(args))
		} else {
			joins = append(joins, fmt.Sprintf(
				"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = %s AND %s.res_id = %s AND %s.sp_name = $%d",
				refAlias, refAlias, refAlias, prevTypeExpr, refAlias, prevIDExpr, refAlias, len(args)+1,
			))
			args = append(args, lastHop.RefParam)
			targetTypeCond = fmt.Sprintf("%s.res_type = %s.target_type", targetAlias, refAlias)
		}

		switch paramType {
		case "token":
			spColName := targetParam
			if targetMod == "of-type" {
				spColName = targetParam + ":of-type"
			}
			spIdx := len(args) + 1
			args = append(args, spColName)
			var orConds []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if targetMod == "of-type" {
					if cond, otArgs := buildOfTypeTokenOrCond(targetAlias, item, len(args)); cond != "" {
						orConds = append(orConds, cond)
						args = append(args, otArgs...)
					}
					continue
				}
				if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
					sys, code := parts[0], parts[1]
					if sys == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = '' AND %s.sp_value = $%d)", targetAlias, targetAlias, len(args)+1))
						args = append(args, code)
					} else if code == "" {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d)", targetAlias, len(args)+1))
						args = append(args, sys)
					} else {
						orConds = append(orConds, fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", targetAlias, len(args)+1, targetAlias, len(args)+2))
						args = append(args, sys, code)
					}
				} else if store.IsEnumTokenParam(targetParam) {
					normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
					upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value IN ($%d, $%d, $%d))", targetAlias, len(args)+1, len(args)+2, len(args)+3))
					args = append(args, item, normVal, upperVal)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.sp_value = $%d)", targetAlias, len(args)+1))
					args = append(args, item)
				}
			}
			if len(orConds) == 0 {
				continue
			}
			if targetMod == "not" {
				fmt.Fprintf(&whereExtraBuf,
					" AND NOT EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s))",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
				)
			} else {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_token %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		case "date":
			if dOp, err := ParseDateOp(chained.Value); err == nil {
				spIdx := len(args) + 1
				args = append(args, targetParam)
				cond, dateArgs := buildDateCondition(targetAlias, dOp, len(args))
				args = append(args, dateArgs...)
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_date %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND %s",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, cond,
				))
			}
		case "quantity":
			if qOp, err := ParseQuantityOp(chained.Value); err == nil {
				spIdx := len(args) + 1
				args = append(args, targetParam)
				cond, qArgs := buildQuantityCondition(targetAlias, qOp, len(args))
				args = append(args, qArgs...)
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_quantity %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND %s",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, cond,
				))
			}
		case "reference":
			spIdx := len(args) + 1
			args = append(args, targetParam)
			var orConds []string
			for part := range strings.SplitSeq(chained.Value, ",") {
				item := strings.TrimSpace(part)
				if item == "" {
					continue
				}
				if parts := strings.SplitN(item, "/", 2); len(parts) == 2 {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", targetAlias, len(args)+1, targetAlias, len(args)+2))
					args = append(args, parts[0], parts[1])
				} else if targetMod != "" {
					orConds = append(orConds, fmt.Sprintf("(%s.target_type = $%d AND %s.target_id = $%d)", targetAlias, len(args)+1, targetAlias, len(args)+2))
					args = append(args, targetMod, item)
				} else {
					orConds = append(orConds, fmt.Sprintf("(%s.target_id = $%d)", targetAlias, len(args)+1))
					args = append(args, item)
				}
			}
			if len(orConds) > 0 {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(orConds, " OR "),
				))
			}
		case "uri":
			spIdx := len(args) + 1
			args = append(args, targetParam)
			utAlias := fmt.Sprintf("ctgu%d", joinIdx)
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
					p1 := len(args) + 1
					p2 := len(args) + 2
					p3 := len(args) + 3
					args = append(args, v, baseURI, escapeLikePattern(baseURI)+"/%")
					uConds = append(uConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, targetAlias, p1, targetAlias, p2, targetAlias, p3))
					utConds = append(utConds, fmt.Sprintf(`(%s.sp_value = $%d OR %s.sp_value = $%d OR %s.sp_value LIKE $%d ESCAPE '\')`, utAlias, p1, utAlias, p2, utAlias, p3))
				case "above":
					ancestors := uriHierarchyAncestors(v)
					p1 := len(args) + 1
					args = append(args, pq.Array(ancestors))
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", targetAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = ANY($%d))", utAlias, p1))
				default:
					p1 := len(args) + 1
					args = append(args, v)
					uConds = append(uConds, fmt.Sprintf("(%s.sp_value = $%d)", targetAlias, p1))
					utConds = append(utConds, fmt.Sprintf("(%s.sp_value = $%d)", utAlias, p1))
				}
			}
			if len(uConds) > 0 {
				fmt.Fprintf(&whereExtraBuf,
					" AND (EXISTS (SELECT 1 FROM spidx_uri %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)) OR EXISTS (SELECT 1 FROM spidx_token %s WHERE %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s.sp_name = $%d AND (%s)))",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, targetAlias, spIdx, strings.Join(uConds, " OR "),
					utAlias, utAlias, utTargetTypeCond, utAlias, refAlias, utAlias, spIdx, strings.Join(utConds, " OR "),
				)
			}
		default: // string
			var spNameCond string
			if targetMod == "text" {
				p1 := len(args) + 1
				p2 := len(args) + 2
				args = append(args, targetParam+":text", targetParam)
				spNameCond = fmt.Sprintf("(%s.sp_name = $%d OR %s.sp_name = $%d)", targetAlias, p1, targetAlias, p2)
			} else {
				spIdx := len(args) + 1
				args = append(args, targetParam)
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
					orConds = append(orConds, fmt.Sprintf("%s.sp_value = $%d", targetAlias, len(args)+1))
					args = append(args, v)
				case "contains", "text":
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, targetAlias, len(args)+1))
					args = append(args, "%"+escapeLikePattern(v)+"%")
				default:
					orConds = append(orConds, fmt.Sprintf(`%s.sp_value LIKE $%d ESCAPE '\'`, targetAlias, len(args)+1))
					args = append(args, escapeLikePattern(v)+"%")
				}
			}
			if len(orConds) > 0 {
				joins = append(joins, fmt.Sprintf(
					"JOIN spidx_string %s ON %s.tenant_id = r.tenant_id AND %s AND %s.res_id = %s.target_id AND %s AND (%s)",
					targetAlias, targetAlias, targetTypeCond, targetAlias, refAlias, spNameCond, strings.Join(orConds, " OR "),
				))
			}
		}
	}

	// 6b. Reverse chained search parameters (_has:<SourceType>:<RefParam>:<SearchParam>=<Value>)
	for _, hp := range params.Has {
		cond, hasArgs := buildHasExistsCondition(hp, len(args))
		if cond != "" {
			whereExtraBuf.WriteString(" AND ")
			whereExtraBuf.WriteString(cond)
			args = append(args, hasArgs...)
		}
	}

	// 6c. Cohort membership search (_list=<listId>)
	for _, rawListVal := range params.List {
		var listIDs []string
		for part := range strings.SplitSeq(rawListVal, ",") {
			lid := strings.TrimSpace(part)
			if lid == "" {
				continue
			}
			if slashIdx := strings.LastIndex(lid, "/"); slashIdx != -1 {
				lid = lid[slashIdx+1:]
			}
			listIDs = append(listIDs, lid)
		}
		if len(listIDs) == 0 {
			continue
		}
		listIdx := len(args) + 1
		args = append(args, pq.Array(listIDs))
		fmt.Fprintf(&whereExtraBuf,
			" AND EXISTS (SELECT 1 FROM spidx_reference lrf JOIN fhir_resource lr ON lr.tenant_id = lrf.tenant_id AND lr.res_type = lrf.res_type AND lr.res_id = lrf.res_id AND lr.is_deleted = FALSE WHERE lrf.tenant_id = r.tenant_id AND lrf.res_type IN ('List', 'Group') AND lrf.res_id = ANY($%d) AND lrf.sp_name IN ('item', 'member', 'entity') AND lrf.target_id = r.res_id AND (lrf.target_type = r.res_type OR lrf.target_type = ''))",
			listIdx,
		)
	}

	// 6d. Composite token$quantity search parameters (code-value-quantity, component-code-value-quantity, combo-code-value-quantity)
	for _, orGroup := range params.CompositeTokenQuantities {
		var orParts []string
		for _, cp := range orGroup {
			switch cp.ParamName {
			case "component-code-value-quantity":
				compKey := "comp-cvq:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spIdx := len(args) + 1
				args = append(args, compKey)
				qCond, qArgs := buildQuantityCondition("cq", cp.Quantity, len(args))
				args = append(args, qArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_quantity cq WHERE cq.tenant_id = r.tenant_id AND cq.res_type = r.res_type AND cq.res_id = r.res_id AND cq.sp_name = $%d AND %s)",
					spIdx, qCond,
				))
			case "combo-code-value-quantity":
				compKey := "comp-cvq:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spCompIdx := len(args) + 1
				args = append(args, compKey)
				qCompCond, qCompArgs := buildQuantityCondition("cq1", cp.Quantity, len(args))
				args = append(args, qCompArgs...)

				var tokCond string
				if cp.TokenSystem != "" {
					tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(args)+1, len(args)+2)
					args = append(args, cp.TokenSystem, cp.TokenCode)
				} else {
					tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(args)+1)
					args = append(args, cp.TokenCode)
				}
				qTopCond, qTopArgs := buildQuantityCondition("cq2", cp.Quantity, len(args))
				args = append(args, qTopArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"(EXISTS (SELECT 1 FROM spidx_quantity cq1 WHERE cq1.tenant_id = r.tenant_id AND cq1.res_type = r.res_type AND cq1.res_id = r.res_id AND cq1.sp_name = $%d AND %s) OR EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_quantity cq2 ON cq2.tenant_id = ct.tenant_id AND cq2.res_type = ct.res_type AND cq2.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cq2.sp_name = 'value-quantity' AND %s))",
					spCompIdx, qCompCond, tokCond, qTopCond,
				))
			default: // code-value-quantity
				var tokCond string
				if cp.TokenSystem != "" {
					tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(args)+1, len(args)+2)
					args = append(args, cp.TokenSystem, cp.TokenCode)
				} else {
					tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(args)+1)
					args = append(args, cp.TokenCode)
				}
				qCond, qArgs := buildQuantityCondition("cq", cp.Quantity, len(args))
				args = append(args, qArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_quantity cq ON cq.tenant_id = ct.tenant_id AND cq.res_type = ct.res_type AND cq.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cq.sp_name = 'value-quantity' AND %s)",
					tokCond, qCond,
				))
			}
		}
		if len(orParts) > 0 {
			whereExtraBuf.WriteString(" AND (")
			whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			whereExtraBuf.WriteByte(')')
		}
	}

	// 6e. Composite token$token, token$date, and token$string search parameters
	for _, orGroup := range params.CompositeTokenTokens {
		var orParts []string
		for _, cp := range orGroup {
			buildValTokCond := func(alias string) string {
				if cp.ValueSystem != "" {
					cond := fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(args)+1, alias, len(args)+2)
					args = append(args, cp.ValueSystem, cp.ValueCode)
					return cond
				}
				cond := fmt.Sprintf("(%s.sp_value = $%d)", alias, len(args)+1)
				args = append(args, cp.ValueCode)
				return cond
			}
			buildCodeTokCond := func(alias string) string {
				if cp.TokenSystem != "" {
					cond := fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(args)+1, alias, len(args)+2)
					args = append(args, cp.TokenSystem, cp.TokenCode)
					return cond
				}
				cond := fmt.Sprintf("(%s.sp_value = $%d)", alias, len(args)+1)
				args = append(args, cp.TokenCode)
				return cond
			}
			switch cp.ParamName {
			case "component-code-value-concept":
				compKey := "comp-cvc:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvc:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spIdx := len(args) + 1
				args = append(args, compKey)
				valCond := buildValTokCond("cvc")
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token cvc WHERE cvc.tenant_id = r.tenant_id AND cvc.res_type = r.res_type AND cvc.res_id = r.res_id AND cvc.sp_name = $%d AND %s)",
					spIdx, valCond,
				))
			case "combo-code-value-concept":
				compKey := "comp-cvc:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvc:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spCompIdx := len(args) + 1
				args = append(args, compKey)
				compValCond := buildValTokCond("cvc1")
				codeCond := buildCodeTokCond("ct")
				topValCond := buildValTokCond("cvc2")
				orParts = append(orParts, fmt.Sprintf(
					"(EXISTS (SELECT 1 FROM spidx_token cvc1 WHERE cvc1.tenant_id = r.tenant_id AND cvc1.res_type = r.res_type AND cvc1.res_id = r.res_id AND cvc1.sp_name = $%d AND %s) OR EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_token cvc2 ON cvc2.tenant_id = ct.tenant_id AND cvc2.res_type = ct.res_type AND cvc2.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cvc2.sp_name = 'value-concept' AND %s))",
					spCompIdx, compValCond, codeCond, topValCond,
				))
			default: // code-value-concept
				codeCond := buildCodeTokCond("ct")
				valCond := buildValTokCond("cvc")
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_token cvc ON cvc.tenant_id = ct.tenant_id AND cvc.res_type = ct.res_type AND cvc.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cvc.sp_name = 'value-concept' AND %s)",
					codeCond, valCond,
				))
			}
		}
		if len(orParts) > 0 {
			whereExtraBuf.WriteString(" AND (")
			whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			whereExtraBuf.WriteByte(')')
		}
	}

	for _, orGroup := range params.CompositeTokenDates {
		var orParts []string
		for _, cp := range orGroup {
			var tokCond string
			if cp.TokenSystem != "" {
				tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(args)+1, len(args)+2)
				args = append(args, cp.TokenSystem, cp.TokenCode)
			} else {
				tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(args)+1)
				args = append(args, cp.TokenCode)
			}
			dCond, dArgs := buildDateCondition("cd", cp.Date, len(args))
			args = append(args, dArgs...)
			orParts = append(orParts, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_date cd ON cd.tenant_id = ct.tenant_id AND cd.res_type = ct.res_type AND cd.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cd.sp_name = 'value-date' AND %s)",
				tokCond, dCond,
			))
		}
		if len(orParts) > 0 {
			whereExtraBuf.WriteString(" AND (")
			whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			whereExtraBuf.WriteByte(')')
		}
	}

	for _, orGroup := range params.CompositeTokenStrings {
		var orParts []string
		for _, cp := range orGroup {
			var tokCond string
			if cp.TokenSystem != "" {
				tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(args)+1, len(args)+2)
				args = append(args, cp.TokenSystem, cp.TokenCode)
			} else {
				tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(args)+1)
				args = append(args, cp.TokenCode)
			}
			valIdx := len(args) + 1
			args = append(args, escapeLikePattern(strings.ToLower(strings.TrimSpace(cp.Value)))+"%")
			orParts = append(orParts, fmt.Sprintf(
				`EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_string cs ON cs.tenant_id = ct.tenant_id AND cs.res_type = ct.res_type AND cs.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cs.sp_name = 'value-string' AND cs.sp_value LIKE $%d ESCAPE '\')`,
				tokCond, valIdx,
			))
		}
		if len(orParts) > 0 {
			whereExtraBuf.WriteString(" AND (")
			whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			whereExtraBuf.WriteByte(')')
		}
	}

	joinClause := strings.Join(joins, "\n")

	if params.ID != "" {
		var ids []string
		for part := range strings.SplitSeq(params.ID, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if idx := strings.LastIndex(trimmed, "/"); idx != -1 {
				trimmed = trimmed[idx+1:]
			}
			ids = append(ids, trimmed)
		}
		if len(ids) == 1 {
			fmt.Fprintf(&whereExtraBuf, " AND r.res_id = $%d", len(args)+1)
			args = append(args, ids[0])
		} else if len(ids) > 1 {
			fmt.Fprintf(&whereExtraBuf, " AND r.res_id = ANY($%d)", len(args)+1)
			args = append(args, pq.Array(ids))
		}
	}
	for spName, isMissing := range params.Missing {
		tables := missingTablesForParam(spName)
		spIdx := len(args) + 1
		args = append(args, spName)
		existsParts := make([]string, 0, len(tables))
		for _, tbl := range tables {
			existsParts = append(existsParts, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM %s m WHERE m.tenant_id = r.tenant_id AND m.res_type = r.res_type AND m.res_id = r.res_id AND m.sp_name = $%d)",
				tbl, spIdx,
			))
		}
		combinedExists := "(" + strings.Join(existsParts, " OR ") + ")"
		if isMissing {
			whereExtraBuf.WriteString(" AND NOT ")
			whereExtraBuf.WriteString(combinedExists)
		} else {
			whereExtraBuf.WriteString(" AND ")
			whereExtraBuf.WriteString(combinedExists)
		}
	}
	for _, luOp := range params.LastUpdated {
		cond, luArgs := buildTimestampColumnCondition("r.last_updated", luOp, len(args))
		whereExtraBuf.WriteString(" AND ")
		whereExtraBuf.WriteString(cond)
		args = append(args, luArgs...)
	}
	for _, contentVal := range params.Content {
		if cond, cArgs := buildContentCondition(contentVal, len(args)); cond != "" {
			whereExtraBuf.WriteString(" AND ")
			whereExtraBuf.WriteString(cond)
			args = append(args, cArgs...)
		}
	}
	for _, textVal := range params.Text {
		if cond, tArgs := buildTextCondition(textVal, len(args)); cond != "" {
			whereExtraBuf.WriteString(" AND ")
			whereExtraBuf.WriteString(cond)
			args = append(args, tArgs...)
		}
	}
	for _, filterExpr := range params.Filters {
		if cond, fArgs := buildFilterExprCondition(filterExpr, len(args)); cond != "" {
			whereExtraBuf.WriteString(" AND ")
			whereExtraBuf.WriteString(cond)
			args = append(args, fArgs...)
		}
	}
	whereExtra := whereExtraBuf.String()

	// Count query
	var total int
	if params.TotalMode != "none" || params.Summary == "count" {
		countSQL := fmt.Sprintf(
			"SELECT COUNT(DISTINCT (r.res_type, r.res_id)) FROM fhir_resource r %s WHERE r.tenant_id = $1 AND %s AND r.is_deleted = FALSE%s",
			joinClause, resTypeCond, whereExtra,
		)
		if err := exec.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
			return nil, fmt.Errorf("count query: %w", err)
		}
	}
	if params.Summary == "count" {
		return &SearchResults{
			Total: total,
		}, nil
	}

	// Data query with sorting and pagination
	var dataSQL string
	if len(params.Sort) == 0 {
		dataSQL = fmt.Sprintf(
			"SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r %s WHERE r.tenant_id = $1 AND %s AND r.is_deleted = FALSE%s ORDER BY r.res_type, r.res_id LIMIT $%d OFFSET $%d",
			joinClause, resTypeCond, whereExtra, len(args)+1, len(args)+2,
		)
	} else {
		orderClause, sortArgs := buildSortOrderClause(params.Sort, len(args))
		args = append(args, sortArgs...)
		dataSQL = fmt.Sprintf(
			"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r %s WHERE r.tenant_id = $1 AND %s AND r.is_deleted = FALSE%s GROUP BY r.tenant_id, r.res_type, r.res_id ORDER BY %s LIMIT $%d OFFSET $%d",
			joinClause, resTypeCond, whereExtra, orderClause, len(args)+1, len(args)+2,
		)
	}
	args = append(args, params.Count, params.Offset)

	rows, err := exec.QueryContext(ctx, dataSQL, args...)
	if err != nil {
		return nil, fmt.Errorf("search query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var matches []SearchResult
	for rows.Next() {
		var r SearchResult
		if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		matches = append(matches, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}

	// 7. Resolve _include and _revinclude resources
	var includes []SearchResult
	if len(params.Includes) > 0 || len(params.RevIncludes) > 0 {
		includes, err = s.resolveIncludesWithExecutor(ctx, exec, params.TenantID, matches, params.Includes, params.RevIncludes)
		if err != nil {
			return nil, fmt.Errorf("resolve includes: %w", err)
		}
	}

	return &SearchResults{
		Matches:  matches,
		Includes: includes,
		Total:    total,
	}, nil
}

func buildSortOrderClause(sorts []SortSpec, startIdx int) (string, []any) {
	var parts []string
	var args []any
	for _, s := range sorts {
		dir := "ASC"
		agg := "MIN"
		if s.Desc {
			dir = "DESC"
			agg = "MAX"
		}
		cat := store.SearchParamCategory(s.Param)
		switch {
		case s.Param == "_id":
			parts = append(parts, "r.res_id "+dir)
		case s.Param == "_lastUpdated":
			parts = append(parts, "r.last_updated "+dir)
		case cat == "date":
			col := "sp_low"
			if s.Desc {
				col = "sp_high"
			}
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(sd.%s) FROM spidx_date sd WHERE sd.tenant_id = r.tenant_id AND sd.res_type = r.res_type AND sd.res_id = r.res_id AND sd.sp_name = $%d) %s NULLS LAST",
				agg, col, idx, dir,
			))
		case cat == "quantity":
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(sq.sp_value) FROM spidx_quantity sq WHERE sq.tenant_id = r.tenant_id AND sq.res_type = r.res_type AND sq.res_id = r.res_id AND sq.sp_name = $%d) %s NULLS LAST",
				agg, idx, dir,
			))
		case cat == "string":
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(ss.sp_value) FROM spidx_string ss WHERE ss.tenant_id = r.tenant_id AND ss.res_type = r.res_type AND ss.res_id = r.res_id AND ss.sp_name = $%d) %s NULLS LAST",
				agg, idx, dir,
			))
		case cat == "reference":
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(sr.target_id) FROM spidx_reference sr WHERE sr.tenant_id = r.tenant_id AND sr.res_type = r.res_type AND sr.res_id = r.res_id AND sr.sp_name = $%d) %s NULLS LAST",
				agg, idx, dir,
			))
		case cat == "uri":
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(su.sp_value) FROM spidx_uri su WHERE su.tenant_id = r.tenant_id AND su.res_type = r.res_type AND su.res_id = r.res_id AND su.sp_name = $%d) %s NULLS LAST",
				agg, idx, dir,
			))
		default:
			idx := startIdx + len(args) + 1
			args = append(args, s.Param)
			parts = append(parts, fmt.Sprintf(
				"(SELECT %s(st.sp_value) FROM spidx_token st WHERE st.tenant_id = r.tenant_id AND st.res_type = r.res_type AND st.res_id = r.res_id AND st.sp_name = $%d) %s NULLS LAST",
				agg, idx, dir,
			))
		}
	}
	parts = append(parts, "r.res_id ASC")
	return strings.Join(parts, ", "), args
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

// ResolveIncludes fetches referenced resources for _include and referring resources for _revinclude.
func (s *Store) ResolveIncludes(ctx context.Context, tenantID string, matches []SearchResult, includes []IncludeParam, revIncludes []IncludeParam) ([]SearchResult, error) {
	var res []SearchResult
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		var txErr error
		res, txErr = s.resolveIncludesWithExecutor(ctx, tx, tenantID, matches, includes, revIncludes)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Store) resolveIncludesWithExecutor(ctx context.Context, exec queryExecer, tenantID string, matches []SearchResult, includes []IncludeParam, revIncludes []IncludeParam) ([]SearchResult, error) {
	if len(matches) == 0 || (len(includes) == 0 && len(revIncludes) == 0) {
		return nil, nil
	}

	matchedSet := make(map[string]bool, len(matches))
	for _, m := range matches {
		matchedSet[m.ResType+"/"+m.ResID] = true
	}

	var includedResults []SearchResult
	frontier := matches

	const maxIncludePasses = 4
	for pass := 0; pass < maxIncludePasses && len(frontier) > 0; pass++ {
		var nextFrontier []SearchResult

		// Group frontier IDs by resource type
		idsByType := make(map[string][]string)
		var allFrontierIDs []string
		var frontierTypes []string
		for _, m := range frontier {
			allFrontierIDs = append(allFrontierIDs, m.ResID)
			if m.ResType != "" {
				if _, ok := idsByType[m.ResType]; !ok {
					frontierTypes = append(frontierTypes, m.ResType)
				}
				idsByType[m.ResType] = append(idsByType[m.ResType], m.ResID)
			}
		}

		// Handle _include (Source:param[:Target] or *)
		for _, inc := range includes {
			if pass > 0 && !inc.Iterate {
				continue
			}
			sourceIDs := idsByType[inc.SourceType]
			if inc.SourceType == "*" {
				sourceIDs = allFrontierIDs
			}
			if len(sourceIDs) == 0 {
				continue
			}
			query := `
				SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
				FROM spidx_reference rf
				JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND r.res_type = rf.target_type AND r.res_id = rf.target_id AND r.is_deleted = FALSE
				WHERE rf.tenant_id = $1 AND rf.res_id = ANY($2)
			`
			args := []any{tenantID, pq.Array(sourceIDs)}
			if inc.SourceType != "*" {
				query += fmt.Sprintf(" AND rf.res_type = $%d", len(args)+1)
				args = append(args, inc.SourceType)
			} else if len(frontierTypes) > 0 {
				query += fmt.Sprintf(" AND rf.res_type = ANY($%d)", len(args)+1)
				args = append(args, pq.Array(frontierTypes))
			}
			if inc.ParamName != "*" {
				query += fmt.Sprintf(" AND rf.sp_name = $%d", len(args)+1)
				args = append(args, inc.ParamName)
			}
			if inc.TargetType != "" && inc.TargetType != "*" {
				query += fmt.Sprintf(" AND rf.target_type = $%d", len(args)+1)
				args = append(args, inc.TargetType)
			}

			if err := func() error {
				rows, err := exec.QueryContext(ctx, query, args...)
				if err != nil {
					return fmt.Errorf("query include %s:%s: %w", inc.SourceType, inc.ParamName, err)
				}
				defer func() { _ = rows.Close() }()
				for rows.Next() {
					var r SearchResult
					if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
						return err
					}
					key := r.ResType + "/" + r.ResID
					if !matchedSet[key] {
						matchedSet[key] = true
						includedResults = append(includedResults, r)
						nextFrontier = append(nextFrontier, r)
					}
				}
				return rows.Err()
			}(); err != nil {
				return nil, err
			}
		}

		// Handle _revinclude (Source:param[:Target] or *)
		for _, rev := range revIncludes {
			if pass > 0 && !rev.Iterate {
				continue
			}
			targetIDs := allFrontierIDs
			if rev.TargetType != "" && rev.TargetType != "*" {
				targetIDs = idsByType[rev.TargetType]
			}
			if len(targetIDs) == 0 {
				continue
			}
			query := `
				SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
				FROM spidx_reference rf
				JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND r.res_type = rf.res_type AND r.res_id = rf.res_id AND r.is_deleted = FALSE
				WHERE rf.tenant_id = $1 AND rf.target_id = ANY($2)
			`
			args := []any{tenantID, pq.Array(targetIDs)}
			if rev.SourceType != "*" {
				query += fmt.Sprintf(" AND rf.res_type = $%d", len(args)+1)
				args = append(args, rev.SourceType)
			}
			if rev.ParamName != "*" {
				query += fmt.Sprintf(" AND rf.sp_name = $%d", len(args)+1)
				args = append(args, rev.ParamName)
			}
			if rev.TargetType != "" && rev.TargetType != "*" {
				query += fmt.Sprintf(" AND (rf.target_type = $%d OR rf.target_type = '')", len(args)+1)
				args = append(args, rev.TargetType)
			} else if len(frontierTypes) > 0 {
				query += fmt.Sprintf(" AND (rf.target_type = ANY($%d) OR rf.target_type = '')", len(args)+1)
				args = append(args, pq.Array(frontierTypes))
			}
			if err := func() error {
				rows, err := exec.QueryContext(ctx, query, args...)
				if err != nil {
					return fmt.Errorf("query revinclude %s:%s: %w", rev.SourceType, rev.ParamName, err)
				}
				defer func() { _ = rows.Close() }()
				for rows.Next() {
					var r SearchResult
					if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
						return err
					}
					key := r.ResType + "/" + r.ResID
					if !matchedSet[key] {
						matchedSet[key] = true
						includedResults = append(includedResults, r)
						nextFrontier = append(nextFrontier, r)
					}
				}
				return rows.Err()
			}(); err != nil {
				return nil, err
			}
		}

		frontier = nextFrontier
	}

	return includedResults, nil
}

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
