package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/flint-fhir/flint/store"
)

type zeroJSONTranspiledSQL struct {
	dialect      string
	storageModel string
	targetTable  string
	sql          string
	columnMaps   []map[string]any
}

// handleViewDefinitionSQL handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$sql,
// /fhir/r4/{tenant}/ViewDefinition/{id}/$sql, and /fhir/r4/{tenant}/$sql.
// It transpiles an HL7 SQL-on-FHIR v2 ViewDefinition directly into Zero-JSON SQL
// targeting either Apache Doris Unique Key Merge-on-Write columnar tables
// (fhir_patient, fhir_observation, fhir_condition, fhir_resource) or PostgreSQL/SQLite
// covering spidx_* tables (with zero JSONB / VARIANT / json_extract).
func (s *Server) handleViewDefinitionSQL(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	opts, status, err := s.parseViewRunRequest(r, "application/fhir+json")
	if err != nil {
		if status == http.StatusNotFound {
			writeValidateErrorOutcome(w, r, status, "not-found", err.Error())
		} else {
			writeValidateErrorOutcome(w, r, status, "invalid", err.Error())
		}
		return
	}

	targetType := strings.TrimSpace(opts.viewDef.Resource)
	if _, ok := s.protoRegistry[targetType]; !ok {
		writeValidateErrorOutcome(w, r, http.StatusUnprocessableEntity, "not-supported", fmt.Sprintf("unsupported ViewDefinition target resource type %q", targetType))
		return
	}

	res, err := s.transpileViewDefinitionToZeroJSONSQL(tenant, opts)
	if err != nil {
		writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	w.Header().Set("X-Flint-Storage-Model", res.storageModel)
	if s.analyticalStore != nil {
		if b := strings.TrimSpace(s.analyticalStore.BackendName()); b != "" {
			w.Header().Set("X-Flint-Analytical-Backend", b)
		}
	}

	fmtLower := strings.ToLower(strings.TrimSpace(opts.format))
	acceptLower := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	if strings.Contains(fmtLower, "sql") || strings.Contains(fmtLower, "text/plain") || strings.Contains(acceptLower, "application/sql") {
		w.Header().Set("Content-Type", "application/sql; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(res.sql + "\n"))
		return
	}

	viewName := opts.viewDef.Name
	if viewName == "" {
		viewName = opts.viewDef.ID
	}
	params := []map[string]any{
		{"name": "viewName", "valueString": viewName},
		{"name": "resource", "valueCode": targetType},
		{"name": "dialect", "valueCode": res.dialect},
		{"name": "storageModel", "valueString": res.storageModel},
		{"name": "targetTable", "valueString": res.targetTable},
		{"name": "sql", "valueString": res.sql},
	}
	params = append(params, res.columnMaps...)

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}

func (s *Server) transpileViewDefinitionToZeroJSONSQL(tenant string, opts viewRunOptions) (zeroJSONTranspiledSQL, error) {
	dialect := strings.ToLower(strings.TrimSpace(opts.dialect))
	if dialect == "" {
		if s.analyticalStore != nil {
			b := strings.ToLower(strings.TrimSpace(s.analyticalStore.BackendName()))
			switch {
			case strings.Contains(b, "doris"):
				dialect = "doris"
			case strings.Contains(b, "sqlite"):
				dialect = "sqlite"
			default:
				dialect = "postgres"
			}
		} else {
			dialect = "postgres"
		}
	}
	switch dialect {
	case "doris", "postgres", "postgresql", "sqlite":
		if dialect == "postgresql" {
			dialect = "postgres"
		}
	default:
		return zeroJSONTranspiledSQL{}, fmt.Errorf("unsupported SQL dialect %q (valid: doris, postgres, sqlite)", dialect)
	}

	constMap := buildViewSQLConstantReplacements(opts.viewDef.Constant)
	forEachSpecs, columns, rootSelectWherePaths := extractViewForEachSpecsAndColumns(opts.viewDef.Select)
	for i := range forEachSpecs {
		forEachSpecs[i].forEachPath = substituteViewConstants(strings.TrimSpace(forEachSpecs[i].forEachPath), constMap)
	}
	branchSpecs := extractViewUnionBranchSpecs(opts.viewDef.Select)
	rawForEachPath, forEachOuter := extractViewForEachSpec(opts.viewDef.Select)
	forEachPath := substituteViewConstants(strings.TrimSpace(rawForEachPath), constMap)
	if len(forEachSpecs) > 0 && forEachPath == "" {
		forEachPath = forEachSpecs[0].forEachPath
		forEachOuter = forEachSpecs[0].isOuter
	}
	resType := strings.TrimSpace(opts.viewDef.Resource)
	escapedTenant := strings.ReplaceAll(tenant, "'", "''")

	resolveColForEach := func(col sqlOnFHIRColumn, exprPath string) (string, int) {
		if col.forEachIdx > 0 {
			return substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap), col.forEachIdx
		}
		if len(forEachSpecs) == 1 && !isRootScopedColumnPath(exprPath) {
			return forEachSpecs[0].forEachPath, forEachSpecs[0].aliasIdx
		}
		if forEachPath != "" && len(forEachSpecs) == 0 && !isRootScopedColumnPath(exprPath) {
			return forEachPath, 1
		}
		for _, bs := range branchSpecs {
			for _, feSpec := range bs.forEachSpecs {
				bFE := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
				if bFE != "" && (exprPath == bFE || strings.HasPrefix(exprPath, bFE+".")) {
					return bFE, feSpec.aliasIdx
				}
			}
			bFE := substituteViewConstants(strings.TrimSpace(bs.forEachPath), constMap)
			if bFE != "" && (exprPath == bFE || strings.HasPrefix(exprPath, bFE+".")) {
				return bFE, 1
			}
		}
		return "", 0
	}

	if dialect == "doris" {
		coreTable, isCore := store.CoreResourceTableName(resType)
		targetTable := "fhir_resource_index"
		if isCore {
			targetTable = coreTable
		}

		colMaps := make([]map[string]any, 0, len(columns))
		for _, col := range columns {
			exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
			colFE, colAliasIdx := resolveColForEach(col, exprPath)
			var sqlExpr, sourceCol string
			if col.Collection {
				sqlExpr, sourceCol = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
			} else {
				sqlExpr, sourceCol = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
			}
			colMaps = append(colMaps, map[string]any{
				"name": "column",
				"part": []map[string]any{
					{"name": "name", "valueString": col.Name},
					{"name": "fhirpath", "valueString": exprPath},
					{"name": "storageColumn", "valueString": sourceCol},
					{"name": "sqlExpression", "valueString": sqlExpr},
				},
			})
		}

		var whereConds []string
		whereConds = append(whereConds, fmt.Sprintf("r.tenant_id = '%s'", escapedTenant))
		if !isCore {
			whereConds = append(whereConds, fmt.Sprintf("r.res_type = '%s'", strings.ReplaceAll(resType, "'", "''")))
		}
		whereConds = append(whereConds, "r.is_deleted = FALSE")
		if opts.patientID != "" {
			patID := opts.patientID
			if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
				patID = patID[slash+1:]
			}
			whereConds = append(whereConds, fmt.Sprintf("r.patient_id = '%s'", strings.ReplaceAll(patID, "'", "''")))
		}
		if opts.since != nil && !opts.since.IsZero() {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated >= '%s'", opts.since.UTC().Format("2006-01-02 15:04:05")))
		}
		for _, w := range opts.viewDef.Where {
			wPath := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
			if forEachPath != "" && len(branchSpecs) <= 1 && strings.Contains(wPath, "$this") {
				valExpr, sysExpr := dorisForEachTokenExprsWithAlias(forEachPath, 1)
				if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, valExpr, sysExpr, "doris"); ok {
					whereConds = append(whereConds, feSQL)
					continue
				}
			}
			if wSQL := dorisZeroJSONWhereExpr(wPath, isCore); wSQL != "" {
				whereConds = append(whereConds, wSQL)
			} else if forEachPath != "" && len(branchSpecs) <= 1 {
				valExpr, sysExpr := dorisForEachTokenExprsWithAlias(forEachPath, 1)
				if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, valExpr, sysExpr, "doris"); ok {
					whereConds = append(whereConds, feSQL)
				}
			}
		}

		var sqlQuery string
		if len(branchSpecs) > 1 {
			branchQueries := make([]string, 0, len(branchSpecs))
			for _, bSpec := range branchSpecs {
				bFE := substituteViewConstants(strings.TrimSpace(bSpec.forEachPath), constMap)
				var bLateral strings.Builder
				bWhereConds := append([]string(nil), whereConds...)
				if len(bSpec.forEachSpecs) > 0 {
					for _, feSpec := range bSpec.forEachSpecs {
						fePath := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
						bLateral.WriteString(buildDorisForEachLateralClauseWithAlias(fePath, feSpec.isOuter, feSpec.aliasIdx))
						valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fePath, feSpec.aliasIdx)
						for _, sw := range feSpec.wherePaths {
							swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
							if feSQL, ok := forEachElemWhereSQL(swPath, fePath, valExpr, sysExpr, "doris"); ok {
								bWhereConds = append(bWhereConds, feSQL)
								continue
							}
							if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
								bWhereConds = append(bWhereConds, wSQL)
							}
						}
					}
				} else {
					bLateral.WriteString(buildDorisForEachLateralClause(bFE, bSpec.isOuter))
				}
				for _, sw := range bSpec.wherePaths {
					swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
					if bFE != "" && len(bSpec.forEachSpecs) == 0 {
						valExpr, sysExpr := dorisForEachTokenExprsWithAlias(bFE, 1)
						if feSQL, ok := forEachElemWhereSQL(swPath, bFE, valExpr, sysExpr, "doris"); ok {
							bWhereConds = append(bWhereConds, feSQL)
							continue
						}
					}
					if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
						bWhereConds = append(bWhereConds, wSQL)
					}
				}
				selectExprs := make([]string, 0, len(bSpec.columns))
				for _, col := range bSpec.columns {
					exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
					colFE := substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap)
					colAliasIdx := col.forEachIdx
					if colAliasIdx == 0 && len(bSpec.forEachSpecs) <= 1 && bFE != "" && !isRootScopedColumnPath(exprPath) {
						colFE = bFE
						colAliasIdx = 1
					}
					var sqlExpr string
					if col.Collection {
						sqlExpr, _ = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
					} else {
						sqlExpr, _ = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
					}
					selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
				}
				branchQueries = append(branchQueries, fmt.Sprintf("SELECT %s FROM %s r%s WHERE %s",
					strings.Join(selectExprs, ", "),
					targetTable,
					bLateral.String(),
					strings.Join(bWhereConds, " AND "),
				))
			}
			sqlQuery = strings.Join(branchQueries, " UNION ALL ")
		} else {
			var lateralClauses strings.Builder
			if len(forEachSpecs) > 0 {
				for _, feSpec := range forEachSpecs {
					lateralClauses.WriteString(buildDorisForEachLateralClauseWithAlias(feSpec.forEachPath, feSpec.isOuter, feSpec.aliasIdx))
					valExpr, sysExpr := dorisForEachTokenExprsWithAlias(feSpec.forEachPath, feSpec.aliasIdx)
					for _, sw := range feSpec.wherePaths {
						swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
						if feSQL, ok := forEachElemWhereSQL(swPath, feSpec.forEachPath, valExpr, sysExpr, "doris"); ok {
							whereConds = append(whereConds, feSQL)
							continue
						}
						if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
							whereConds = append(whereConds, wSQL)
						}
					}
				}
			} else {
				lateralClauses.WriteString(buildDorisForEachLateralClause(forEachPath, forEachOuter))
			}
			for _, sw := range rootSelectWherePaths {
				swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
				if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
					whereConds = append(whereConds, wSQL)
				}
			}
			whereClause := strings.Join(whereConds, " AND ")
			selectExprs := make([]string, 0, len(columns))
			for _, col := range columns {
				exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
				colFE, colAliasIdx := resolveColForEach(col, exprPath)
				var sqlExpr string
				if col.Collection {
					sqlExpr, _ = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
				} else {
					sqlExpr, _ = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
				}
				selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
			}
			sqlQuery = fmt.Sprintf("SELECT %s FROM %s r%s WHERE %s ORDER BY r.res_id ASC",
				strings.Join(selectExprs, ", "),
				targetTable,
				lateralClauses.String(),
				whereClause,
			)
		}
		if opts.limit > 0 {
			sqlQuery += fmt.Sprintf(" LIMIT %d", opts.limit)
		}

		return zeroJSONTranspiledSQL{
			dialect:      "doris",
			storageModel: "zero-json-proto3-doris-mow",
			targetTable:  targetTable,
			sql:          sqlQuery,
			columnMaps:   colMaps,
		}, nil
	}

	// PostgreSQL / SQLite Zero-JSONB spidx_* covering index transpilation
	colMaps := make([]map[string]any, 0, len(columns))
	for _, col := range columns {
		exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
		colFE, colAliasIdx := resolveColForEach(col, exprPath)
		var sqlExpr, sourceTbl string
		if col.Collection {
			sqlExpr, sourceTbl = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
		} else {
			sqlExpr, sourceTbl = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
		}
		colMaps = append(colMaps, map[string]any{
			"name": "column",
			"part": []map[string]any{
				{"name": "name", "valueString": col.Name},
				{"name": "fhirpath", "valueString": exprPath},
				{"name": "storageTable", "valueString": sourceTbl},
				{"name": "sqlExpression", "valueString": sqlExpr},
			},
		})
	}

	var whereConds []string
	whereConds = append(whereConds, fmt.Sprintf("r.tenant_id = '%s'", escapedTenant))
	whereConds = append(whereConds, fmt.Sprintf("r.res_type = '%s'", strings.ReplaceAll(resType, "'", "''")))
	if dialect == "sqlite" {
		whereConds = append(whereConds, "r.is_deleted = 0")
	} else {
		whereConds = append(whereConds, "r.is_deleted = FALSE")
	}
	if opts.patientID != "" {
		patID := opts.patientID
		if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
			patID = patID[slash+1:]
		}
		escapedPat := strings.ReplaceAll(patID, "'", "''")
		if strings.EqualFold(resType, "Patient") {
			whereConds = append(whereConds, fmt.Sprintf("r.res_id = '%s'", escapedPat))
		} else {
			whereConds = append(whereConds, fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject') AND ref.target_id = '%s')", escapedPat))
		}
	}
	feValExpr, feSysExpr := spidxForEachTokenExprsWithAlias(forEachPath, dialect, 1)
	for _, w := range opts.viewDef.Where {
		wPath := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
		if forEachPath != "" && len(branchSpecs) <= 1 && strings.Contains(wPath, "$this") {
			if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, feValExpr, feSysExpr, dialect); ok {
				whereConds = append(whereConds, feSQL)
				continue
			}
		}
		if wSQL := spidxZeroJSONWhereExprForDialect(wPath, dialect); wSQL != "" {
			whereConds = append(whereConds, wSQL)
		} else if forEachPath != "" && len(branchSpecs) <= 1 {
			if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, feValExpr, feSysExpr, dialect); ok {
				whereConds = append(whereConds, feSQL)
			}
		}
	}

	var sqlQuery string
	if len(branchSpecs) > 1 {
		branchQueries := make([]string, 0, len(branchSpecs))
		for _, bSpec := range branchSpecs {
			bFE := substituteViewConstants(strings.TrimSpace(bSpec.forEachPath), constMap)
			var bJoin strings.Builder
			bWhereConds := append([]string(nil), whereConds...)
			if len(bSpec.forEachSpecs) > 0 {
				for _, feSpec := range bSpec.forEachSpecs {
					fePath := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
					bJoin.WriteString(buildSpidxForEachJoinClauseWithAlias(fePath, feSpec.isOuter, dialect, feSpec.aliasIdx))
					specValExpr, specSysExpr := spidxForEachTokenExprsWithAlias(fePath, dialect, feSpec.aliasIdx)
					for _, sw := range feSpec.wherePaths {
						swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
						if feSQL, ok := forEachElemWhereSQL(swPath, fePath, specValExpr, specSysExpr, dialect); ok {
							bWhereConds = append(bWhereConds, feSQL)
							continue
						}
						if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
							bWhereConds = append(bWhereConds, wSQL)
						}
					}
				}
			} else {
				bJoin.WriteString(buildSpidxForEachJoinClause(bFE, bSpec.isOuter, dialect))
			}
			bValExpr, bSysExpr := spidxForEachTokenExprsWithAlias(bFE, dialect, 1)
			for _, sw := range bSpec.wherePaths {
				swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
				if bFE != "" && len(bSpec.forEachSpecs) == 0 {
					if feSQL, ok := forEachElemWhereSQL(swPath, bFE, bValExpr, bSysExpr, dialect); ok {
						bWhereConds = append(bWhereConds, feSQL)
						continue
					}
				}
				if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
					bWhereConds = append(bWhereConds, wSQL)
				}
			}
			selectExprs := make([]string, 0, len(bSpec.columns))
			for _, col := range bSpec.columns {
				exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
				colFE := substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap)
				colAliasIdx := col.forEachIdx
				if colAliasIdx == 0 && len(bSpec.forEachSpecs) <= 1 && bFE != "" && !isRootScopedColumnPath(exprPath) {
					colFE = bFE
					colAliasIdx = 1
				}
				var sqlExpr string
				if col.Collection {
					sqlExpr, _ = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
				} else {
					sqlExpr, _ = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
				}
				selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
			}
			branchQueries = append(branchQueries, fmt.Sprintf("SELECT %s FROM fhir_resource r%s WHERE %s",
				strings.Join(selectExprs, ", "),
				bJoin.String(),
				strings.Join(bWhereConds, " AND "),
			))
		}
		sqlQuery = strings.Join(branchQueries, " UNION ALL ")
	} else {
		var joinClauses strings.Builder
		if len(forEachSpecs) > 0 {
			for _, feSpec := range forEachSpecs {
				joinClauses.WriteString(buildSpidxForEachJoinClauseWithAlias(feSpec.forEachPath, feSpec.isOuter, dialect, feSpec.aliasIdx))
				specValExpr, specSysExpr := spidxForEachTokenExprsWithAlias(feSpec.forEachPath, dialect, feSpec.aliasIdx)
				for _, sw := range feSpec.wherePaths {
					swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
					if feSQL, ok := forEachElemWhereSQL(swPath, feSpec.forEachPath, specValExpr, specSysExpr, dialect); ok {
						whereConds = append(whereConds, feSQL)
						continue
					}
					if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
						whereConds = append(whereConds, wSQL)
					}
				}
			}
		} else {
			joinClauses.WriteString(buildSpidxForEachJoinClause(forEachPath, forEachOuter, dialect))
		}
		for _, sw := range rootSelectWherePaths {
			swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
			if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
				whereConds = append(whereConds, wSQL)
			}
		}
		whereClause := strings.Join(whereConds, " AND ")
		selectExprs := make([]string, 0, len(columns))
		for _, col := range columns {
			exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
			colFE, colAliasIdx := resolveColForEach(col, exprPath)
			var sqlExpr string
			if col.Collection {
				sqlExpr, _ = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
			} else {
				sqlExpr, _ = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
			}
			selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
		}
		sqlQuery = fmt.Sprintf("SELECT %s FROM fhir_resource r%s WHERE %s ORDER BY r.res_id ASC",
			strings.Join(selectExprs, ", "),
			joinClauses.String(),
			whereClause,
		)
	}
	if opts.limit > 0 {
		sqlQuery += fmt.Sprintf(" LIMIT %d", opts.limit)
	}

	return zeroJSONTranspiledSQL{
		dialect:      dialect,
		storageModel: "zero-jsonb-proto3-spidx",
		targetTable:  "fhir_resource",
		sql:          sqlQuery,
		columnMaps:   colMaps,
	}, nil
}

func dorisZeroJSONCollectionColumnExpr(fhirPath string) (string, string) {
	return dorisZeroJSONCollectionColumnExprWithCore(fhirPath, true)
}

func dorisZeroJSONCollectionColumnExprWithCore(fhirPath string, isCore bool) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	if expr, src, ok := tryCompileRootSplitCharsCollectionExpr(p, "doris", isCore); ok {
		return expr, src
	}
	if strings.HasSuffix(p, ".sort()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sort()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SORT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sort[]"
	}
	if strings.HasSuffix(p, ".sortDesc()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sortDesc()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_REVERSE_SORT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sortDesc[]"
	}
	if strings.HasSuffix(p, ".distinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".distinct()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_DISTINCT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".distinct[]"
	}
	if strings.HasSuffix(p, ".tail()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".tail()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SLICE(%s, 2)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".tail[]"
	}
	if idx := strings.LastIndex(p, ".union("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".union("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".union(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_UNION(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".union[]"
	}
	if idx := strings.LastIndex(p, ".combine("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".combine("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".combine(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_CONCAT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".combine[]"
	}
	if idx := strings.LastIndex(p, ".intersect("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".intersect("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".intersect(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_INTERSECT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".intersect[]"
	}
	if idx := strings.LastIndex(p, ".exclude("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".exclude("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".exclude(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_EXCEPT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".exclude[]"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, false)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, true)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	if idx := strings.LastIndex(p, ".skip("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".skip("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		if n, err := strconv.Atoi(strings.TrimSpace(p[idx+len(".skip(") : len(p)-1])); err == nil && n >= 0 {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_SLICE(%s, %d)", collExpr, n+1), strings.TrimSuffix(collSrc, "[]") + ".skip[]"
		}
	}
	if idx := strings.LastIndex(p, ".take("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".take("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		if n, err := strconv.Atoi(strings.TrimSpace(p[idx+len(".take(") : len(p)-1])); err == nil && n >= 0 {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_SLICE(%s, 1, %d)", collExpr, n), strings.TrimSuffix(collSrc, "[]") + ".take[]"
		}
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LOWER(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".lower[]"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> UPPER(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".upper[]"
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> TRIM(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".trim[]"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CHAR_LENGTH(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".length[]"
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS BIGINT), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toInteger[]"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toDecimal[]"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS STRING), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toString[]"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> (LOCATE('%s', x) - 1), %s)", escapedSub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".indexOf[]"
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_MAP(x -> REGEXP_REPLACE(x, '%s', '%s'), %s)", pat, sub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".replaceMatches[]"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(x, '%s', '%s'), %s)", pat, sub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".replace[]"
		}
	}
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				if len(args) >= 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("ARRAY_MAP(x -> SUBSTR(x, %d, %d), %s)", startIdx+1, length, collExpr), strings.TrimSuffix(collSrc, "[]") + ".substring[]"
					}
				}
				return fmt.Sprintf("ARRAY_MAP(x -> SUBSTR(x, %d), %s)", startIdx+1, collExpr), strings.TrimSuffix(collSrc, "[]") + ".substring[]"
			}
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> ABS(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".abs[]"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CEIL(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".ceiling[]"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> FLOOR(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".floor[]"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> TRUNCATE(x, 0), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".truncate[]"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if argStr == "" {
			return fmt.Sprintf("ARRAY_MAP(x -> ROUND(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".round[]"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ARRAY_MAP(x -> ROUND(x, %d), %s)", prec, collExpr), strings.TrimSuffix(collSrc, "[]") + ".round[]"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> SQRT(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sqrt[]"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> EXP(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".exp[]"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LN(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".ln[]"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LOG(%s, x), %s)", argStr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".log[]"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> POW(x, %s), %s)", argStr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".power[]"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "hex" {
			return fmt.Sprintf("ARRAY_MAP(x -> HEX(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".encode(hex)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> TO_BASE64(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".encode(base64)[]"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "hex" {
			return fmt.Sprintf("ARRAY_MAP(x -> UNHEX(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".decode(hex)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> FROM_BASE64(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".decode(base64)[]"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "json" {
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(x, '\\\\', '\\\\\\\\'), '\"', '\\\\\"'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".escape(json)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(REPLACE(x, '&', '&amp;'), '<', '&lt;'), '>', '&gt;'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".escape(html)[]"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "json" {
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(x, '\\\\\"', '\"'), '\\\\\\\\', '\\\\'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".unescape(json)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(REPLACE(x, '&gt;', '>'), '&lt;', '<'), '&amp;', '&'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".unescape(html)[]"
	}
	if idx := strings.LastIndex(p, ".select("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".select(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		proj := strings.TrimSpace(p[idx+len(".select(") : len(p)-1])
		if strings.Contains(proj, "$this") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			if projSQL, _, okProj := buildElemSelectExprSQL(proj, "x", "doris"); okProj {
				return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", projSQL, collExpr), strings.TrimSuffix(collSrc, "[]") + ".select[]"
			}
		}
	}
	if idx := strings.LastIndex(p, ".where("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".where(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		crit := strings.TrimSpace(p[idx+len(".where(") : len(p)-1])
		if strings.Contains(crit, "$this") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if predSQL, okPred := buildElemWherePredicateSQL(crit, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, collExpr), strings.TrimSuffix(collSrc, "[]") + ".where[]"
			}
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE '%s=%s|%%', r.code_tokens))", spSys, escapedSys), "code_tokens[" + spSys + "|" + sysVal + "][]"
	}
	if spRef, refTail, okRef := parseReferenceCollectionPath(p); okRef {
		tailTrim := strings.TrimPrefix(refTail, ".")
		if targetType, rest, okRefKey := parseForEachGetReferenceKey(tailTrim); okRefKey && rest == "" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '/', 2), ARRAY_FILTER(x -> x LIKE '%s=%s/%%', r.ref_tokens))", spRef, escapedType), "ref_tokens[" + spRef + ":" + targetType + "][]"
			}
			return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '/', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + "][]"
		}
		if tailTrim == "type" {
			return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(SPLIT_PART(x, '=', 2), '/', 1), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + ".type][]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '=', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + "][]"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	if strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom") {
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '=', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.string_tokens))", sp), "string_tokens[" + sp + "][]"
	}
	return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE '%s=|%%', r.code_tokens))", sp), "code_tokens[" + sp + "][]"
}

func splitTopLevelCommaArgs(inner string) []string {
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && ch == ',' {
			if part := strings.TrimSpace(inner[start:i]); part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if tail := strings.TrimSpace(inner[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func isSetOpFHIRPath(p string) bool {
	for _, call := range []string{".union(", ".combine(", ".intersect(", ".exclude("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(call):len(p)-1], ").") {
			return true
		}
	}
	return false
}

func spidxSubqueryForPath(fhirPath string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	for _, setSpec := range []struct {
		call   string
		sqlOp  string
		suffix string
	}{
		{".union(", "UNION", ".union"},
		{".combine(", "UNION ALL", ".combine"},
		{".intersect(", "INTERSECT", ".intersect"},
		{".exclude(", "EXCEPT", ".exclude"},
	} {
		if idx := strings.LastIndex(p, setSpec.call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(setSpec.call):len(p)-1], ").") {
			basePath := strings.TrimSpace(p[:idx])
			otherPath := strings.TrimSpace(p[idx+len(setSpec.call) : len(p)-1])
			lhsSub, lhsSrc := spidxSubqueryForPath(basePath)
			rhsSub, _ := spidxSubqueryForPath(otherPath)
			return fmt.Sprintf("%s %s %s", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s'", spSys, escapedSys), "spidx_token"
	}
	if spRef, refTail, okRef := parseReferenceCollectionPath(p); okRef {
		tailTrim := strings.TrimPrefix(refTail, ".")
		if targetType, rest, okRefKey := parseForEachGetReferenceKey(tailTrim); okRefKey && rest == "" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("SELECT ref.target_id AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s' AND ref.target_type = '%s'", spRef, escapedType), "spidx_reference"
			}
			return fmt.Sprintf("SELECT ref.target_id AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
		}
		if tailTrim == "type" {
			return fmt.Sprintf("SELECT ref.target_type AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
		}
		return fmt.Sprintf("SELECT (ref.target_type || '/' || ref.target_id) AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	isStringParam := strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom")
	if isStringParam {
		return fmt.Sprintf("SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'", sp), "spidx_string"
	}
	return fmt.Sprintf("SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'", sp), "spidx_token"
}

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

type spidxCollectionModifiers struct {
	basePath       string
	isDistinct     bool
	sortDir        string
	sortName       string
	isTail         bool
	hasSkip        bool
	hasTake        bool
	offset         int
	takeLimit      int
	elemTransforms []spidxElemTransform
	tag            string
}

func (m spidxCollectionModifiers) hasSubqueryMods() bool {
	return m.sortDir != "" || m.isTail || m.hasSkip || m.hasTake || len(m.elemTransforms) > 0
}

func (m spidxCollectionModifiers) hasAnyMods() bool {
	return m.isDistinct || m.hasSubqueryMods()
}

func isNumericTransformKind(kind string) bool {
	switch kind {
	case "length", "indexOf", "precision", "splitCount", "toCharsCount", "splitDistinctCount", "toCharsDistinctCount", "splitTailCount", "toCharsTailCount", "splitChainCount", "splitChainSum", "splitChainAvg", "splitChainAggregate", "lowBoundary", "highBoundary", "toInteger", "toDecimal", "toQuantity", "abs", "ceiling", "floor", "truncate", "round", "sqrt", "exp", "ln", "log", "power", "selectNumeric":
		return true
	default:
		return false
	}
}

func parseTrailingSplitCall(s string) (string, string, bool) {
	trimmed := strings.TrimSpace(s)
	idx := strings.LastIndex(trimmed, ".split(")
	if idx == -1 || !strings.HasSuffix(trimmed, ")") || findMatchingCloseParen(trimmed, idx+len(".split(")-1) != len(trimmed)-1 {
		return "", "", false
	}
	rawSep := strings.Trim(strings.TrimSpace(trimmed[idx+len(".split("):len(trimmed)-1]), "'\"")
	return strings.TrimSpace(trimmed[:idx]), rawSep, true
}

func (m spidxCollectionModifiers) isNumericElemTransform() bool {
	for i := len(m.elemTransforms) - 1; i >= 0; i-- {
		tr := m.elemTransforms[i]
		if tr.kind == "where" {
			continue
		}
		if tr.kind == "splitChainAggregate" {
			return !strings.HasPrefix(strings.TrimSpace(tr.aggInit), "'")
		}
		if tr.isNumProj && (tr.kind == "splitChainMin" || tr.kind == "splitChainMax" || tr.kind == "splitChainElem" || tr.kind == "splitChainLast") {
			return true
		}
		return isNumericTransformKind(tr.kind)
	}
	return false
}

func parseSpidxCollectionModifiers(fhirPath string) spidxCollectionModifiers {
	cur := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	var mods spidxCollectionModifiers
	var tagParts []string
	for {
		if strings.HasSuffix(cur, ".distinct()") {
			mods.isDistinct = true
			tagParts = append([]string{".distinct"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".distinct()")])
			continue
		}
		if strings.HasSuffix(cur, ".sort()") {
			mods.sortDir = "ASC"
			mods.sortName = "sort"
			tagParts = append([]string{".sort"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sort()")])
			continue
		}
		if strings.HasSuffix(cur, ".sortDesc()") {
			mods.sortDir = "DESC"
			mods.sortName = "sortDesc"
			tagParts = append([]string{".sortDesc"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sortDesc()")])
			continue
		}
		if strings.HasSuffix(cur, ".tail()") {
			mods.isTail = true
			mods.offset++
			tagParts = append([]string{".tail"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".tail()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".skip("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".skip("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".skip(") : len(cur)-1])); err == nil && n >= 0 {
				mods.hasSkip = true
				mods.offset += n
				tagParts = append([]string{".skip"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".take("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".take("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".take(") : len(cur)-1])); err == nil && n >= 0 {
				if !mods.hasTake || n < mods.takeLimit {
					mods.takeLimit = n
				}
				mods.hasTake = true
				tagParts = append([]string{".take"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if strings.HasSuffix(cur, ".lower()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "lower"}}, mods.elemTransforms...)
			tagParts = append([]string{".lower"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".lower()")])
			continue
		}
		if strings.HasSuffix(cur, ".upper()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "upper"}}, mods.elemTransforms...)
			tagParts = append([]string{".upper"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".upper()")])
			continue
		}
		if strings.HasSuffix(cur, ".trim()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "trim"}}, mods.elemTransforms...)
			tagParts = append([]string{".trim"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".trim()")])
			continue
		}
		if strings.HasSuffix(cur, ".length()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "length"}}, mods.elemTransforms...)
			tagParts = append([]string{".length"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".length()")])
			continue
		}
		if strings.HasSuffix(cur, ".toInteger()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toInteger"}}, mods.elemTransforms...)
			tagParts = append([]string{".toInteger"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toInteger()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDecimal()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDecimal"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDecimal"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDecimal()")])
			continue
		}
		if strings.HasSuffix(cur, ".toString()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toString"}}, mods.elemTransforms...)
			tagParts = append([]string{".toString"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toString()")])
			continue
		}
		if strings.HasSuffix(cur, ".toBoolean()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toBoolean"}}, mods.elemTransforms...)
			tagParts = append([]string{".toBoolean"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toBoolean()")])
			continue
		}
		if strings.HasSuffix(cur, ".precision()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "precision"}}, mods.elemTransforms...)
			tagParts = append([]string{".precision"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".precision()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDate()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDate"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDate"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDate()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDateTime()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDateTime"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDateTime"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDateTime()")])
			continue
		}
		if strings.HasSuffix(cur, ".toTime()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toTime"}}, mods.elemTransforms...)
			tagParts = append([]string{".toTime"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toTime()")])
			continue
		}
		if bBase, isHigh, precArg, okBound := parseBoundaryCall(cur); okBound {
			kind := "lowBoundary"
			tag := ".lowBoundary"
			if isHigh {
				kind = "highBoundary"
				tag = ".highBoundary"
			}
			mods.elemTransforms = append([]spidxElemTransform{{kind: kind, arg1: precArg}}, mods.elemTransforms...)
			tagParts = append([]string{tag}, tagParts...)
			cur = bBase
			continue
		}
		if idx := strings.LastIndex(cur, ".comparable("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".comparable(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".comparable("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "comparable", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".comparable"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".toQuantity("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".toQuantity(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".toQuantity("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toQuantity", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".toQuantity"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".convertsToQuantity(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".convertsToQuantity("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "convertsToQuantity", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".convertsToQuantity"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		matchedConv := false
		for _, convSpec := range []struct {
			suffix string
			kind   string
			tag    string
		}{
			{".convertsToBoolean()", "convertsToBoolean", ".convertsToBoolean"},
			{".convertsToInteger()", "convertsToInteger", ".convertsToInteger"},
			{".convertsToDecimal()", "convertsToDecimal", ".convertsToDecimal"},
			{".convertsToString()", "convertsToString", ".convertsToString"},
			{".convertsToDate()", "convertsToDate", ".convertsToDate"},
			{".convertsToDateTime()", "convertsToDateTime", ".convertsToDateTime"},
			{".convertsToTime()", "convertsToTime", ".convertsToTime"},
		} {
			if strings.HasSuffix(cur, convSpec.suffix) {
				mods.elemTransforms = append([]spidxElemTransform{{kind: convSpec.kind}}, mods.elemTransforms...)
				tagParts = append([]string{convSpec.tag}, tagParts...)
				cur = strings.TrimSpace(cur[:len(cur)-len(convSpec.suffix)])
				matchedConv = true
				break
			}
		}
		if matchedConv {
			continue
		}
		if subBase, subIdx, okSub := parseTrailingSubscriptIndex(cur); okSub {
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(subBase); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIndex", arg1: rawSep, int1: subIdx}}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf(".split[%d]", subIdx)}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(subBase, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIndex", int1: subIdx}}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf(".toChars[%d]", subIdx)}, tagParts...)
				cur = strings.TrimSpace(subBase[:len(subBase)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(subBase); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", subIdx)}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf("%s[%d]", chain.baseTag(), subIdx)}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".single()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".single()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitFirst", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.single"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsFirst"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.single"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".single"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".isDistinct()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".isDistinct()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIsDistinct", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.isDistinct"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIsDistinct"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.isDistinct"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainIsDistinct", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".isDistinct"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".first()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".first()")])
			if strings.HasSuffix(prefix, ".tail()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".tail()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIndex", arg1: rawSep, int1: 1}}, mods.elemTransforms...)
					tagParts = append([]string{".split.tail.first"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIndex", int1: 1}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.tail.first"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitFirst", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.first"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsFirst"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.first"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".first"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".last()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".last()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitLast", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.last"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsLast"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.last"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainLast", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".last"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".count()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".count()")])
			if strings.HasSuffix(prefix, ".distinct()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".distinct()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitDistinctCount", arg1: rawSep}}, mods.elemTransforms...)
					tagParts = append([]string{".split.distinct.count"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsDistinctCount"}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.distinct.count"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if strings.HasSuffix(prefix, ".tail()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".tail()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitTailCount", arg1: rawSep}}, mods.elemTransforms...)
					tagParts = append([]string{".split.tail.count"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsTailCount"}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.tail.count"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitCount", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.count"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsCount"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.count"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainCount", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".count"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if jIdx := strings.LastIndex(cur, ".join("); jIdx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, jIdx+len(".join(")-1) == len(cur)-1 {
			prefix := strings.TrimSpace(cur[:jIdx])
			rawJoinSep := strings.Trim(strings.TrimSpace(cur[jIdx+len(".join("):len(cur)-1]), "'\"")
			for _, subMod := range []struct {
				suffix    string
				splitKind string
				splitTag  string
				charsKind string
				charsTag  string
			}{
				{".distinct()", "splitDistinctJoin", ".split.distinct.join", "toCharsDistinctJoin", ".toChars.distinct.join"},
				{".sort()", "splitSortJoin", ".split.sort.join", "toCharsSortJoin", ".toChars.sort.join"},
				{".sortDesc()", "splitSortDescJoin", ".split.sortDesc.join", "toCharsSortDescJoin", ".toChars.sortDesc.join"},
				{".tail()", "splitTailJoin", ".split.tail.join", "toCharsTailJoin", ".toChars.tail.join"},
			} {
				if strings.HasSuffix(prefix, subMod.suffix) {
					subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(subMod.suffix)])
					if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
						mods.elemTransforms = append([]spidxElemTransform{{kind: subMod.splitKind, arg1: rawSplitSep, arg2: rawJoinSep}}, mods.elemTransforms...)
						tagParts = append([]string{subMod.splitTag}, tagParts...)
						cur = splitBase
						prefix = ""
						break
					}
					if strings.HasSuffix(subPrefix, ".toChars()") {
						mods.elemTransforms = append([]spidxElemTransform{{kind: subMod.charsKind, arg1: rawJoinSep}}, mods.elemTransforms...)
						tagParts = append([]string{subMod.charsTag}, tagParts...)
						cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
						prefix = ""
						break
					}
				}
			}
			if prefix == "" {
				continue
			}
			if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitJoin", arg1: rawSplitSep, arg2: rawJoinSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.join"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsJoin", arg1: rawJoinSep}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.join"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainJoin", rawJoinSep, 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".join"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		matchedChainTerm := false
		for _, chainTerm := range []struct {
			suffix string
			kind   string
			tag    string
		}{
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
			if strings.HasSuffix(cur, chainTerm.suffix) {
				prefix := strings.TrimSpace(cur[:len(cur)-len(chainTerm.suffix)])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					mods.elemTransforms = append([]spidxElemTransform{chain.toTransform(chainTerm.kind, "", 0)}, mods.elemTransforms...)
					tagParts = append([]string{chain.baseTag() + chainTerm.tag}, tagParts...)
					cur = chain.basePath
					matchedChainTerm = true
					break
				}
			}
		}
		if matchedChainTerm {
			continue
		}
		for _, relSpec := range []struct {
			call string
			kind string
			tag  string
		}{
			{".subsetOf(", "splitChainSubsetOf", ".subsetOf"},
			{".supersetOf(", "splitChainSupersetOf", ".supersetOf"},
		} {
			if idx := strings.LastIndex(cur, relSpec.call); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(relSpec.call)-1) == len(cur)-1 {
				lhsStr := strings.TrimSpace(cur[:idx])
				rhsStr := strings.TrimSpace(cur[idx+len(relSpec.call) : len(cur)-1])
				if lhsChain, okL := parseSplitOrToCharsChain(lhsStr); okL {
					if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR {
						tr := lhsChain.toTransform(relSpec.kind, "", 0)
						tr.setOther = &rhsChain
						mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
						tagParts = append([]string{lhsChain.baseTag() + relSpec.tag}, tagParts...)
						cur = lhsChain.basePath
						matchedChainTerm = true
						break
					}
				}
			}
		}
		if matchedChainTerm {
			continue
		}
		if idx := strings.LastIndex(cur, ".exists("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".exists(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".exists(") : len(cur)-1])
			if crit != "" && strings.Contains(crit, "$this") {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
						mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainExistsCrit", crit, 0)}, mods.elemTransforms...)
						tagParts = append([]string{chain.baseTag() + ".exists"}, tagParts...)
						cur = chain.basePath
						continue
					}
				}
			}
		}
		if idx := strings.LastIndex(cur, ".all("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".all(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".all(") : len(cur)-1])
			if crit != "" && strings.Contains(crit, "$this") {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
						mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainAll", crit, 0)}, mods.elemTransforms...)
						tagParts = append([]string{chain.baseTag() + ".all"}, tagParts...)
						cur = chain.basePath
						continue
					}
				}
			}
		}
		if idx := strings.LastIndex(cur, ".aggregate("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".aggregate(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".aggregate(") : len(cur)-1])
			if len(args) >= 1 {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					aggExpr := strings.TrimSpace(args[0])
					initVal := "0"
					if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
						initVal = strings.TrimSpace(args[1])
					}
					tr := chain.toTransform("splitChainAggregate", aggExpr, 0)
					tr.aggInit = initVal
					mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
					tagParts = append([]string{chain.baseTag() + ".aggregate"}, tagParts...)
					cur = chain.basePath
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".indexOf("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".indexOf(")-1) == len(cur)-1 {
			rawSub := strings.Trim(strings.TrimSpace(cur[idx+len(".indexOf("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "indexOf", arg1: rawSub}}, mods.elemTransforms...)
			tagParts = append([]string{".indexOf"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".replaceMatches("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".replaceMatches(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".replaceMatches(") : len(cur)-1])
			if len(args) == 2 {
				pat := strings.Trim(strings.TrimSpace(args[0]), "'\"")
				sub := strings.Trim(strings.TrimSpace(args[1]), "'\"")
				mods.elemTransforms = append([]spidxElemTransform{{kind: "replaceMatches", arg1: pat, arg2: sub}}, mods.elemTransforms...)
				tagParts = append([]string{".replaceMatches"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".replace("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".replace(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".replace(") : len(cur)-1])
			if len(args) == 2 {
				pat := strings.Trim(strings.TrimSpace(args[0]), "'\"")
				sub := strings.Trim(strings.TrimSpace(args[1]), "'\"")
				mods.elemTransforms = append([]spidxElemTransform{{kind: "replace", arg1: pat, arg2: sub}}, mods.elemTransforms...)
				tagParts = append([]string{".replace"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".substring("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".substring(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".substring(") : len(cur)-1])
			if len(args) >= 1 {
				if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
					tr := spidxElemTransform{kind: "substring", int1: startIdx}
					if len(args) >= 2 {
						if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
							tr.int2 = length
							tr.hasInt2 = true
						}
					}
					mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
					tagParts = append([]string{".substring"}, tagParts...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if strings.HasSuffix(cur, ".abs()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "abs"}}, mods.elemTransforms...)
			tagParts = append([]string{".abs"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".abs()")])
			continue
		}
		if strings.HasSuffix(cur, ".ceiling()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "ceiling"}}, mods.elemTransforms...)
			tagParts = append([]string{".ceiling"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".ceiling()")])
			continue
		}
		if strings.HasSuffix(cur, ".floor()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "floor"}}, mods.elemTransforms...)
			tagParts = append([]string{".floor"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".floor()")])
			continue
		}
		if strings.HasSuffix(cur, ".truncate()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "truncate"}}, mods.elemTransforms...)
			tagParts = append([]string{".truncate"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".truncate()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".round("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".round(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".round(") : len(cur)-1])
			if argStr == "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "round"}}, mods.elemTransforms...)
				tagParts = append([]string{".round"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
			if prec, err := strconv.Atoi(argStr); err == nil {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "round", int1: prec, hasInt2: true}}, mods.elemTransforms...)
				tagParts = append([]string{".round"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if strings.HasSuffix(cur, ".sqrt()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "sqrt"}}, mods.elemTransforms...)
			tagParts = append([]string{".sqrt"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sqrt()")])
			continue
		}
		if strings.HasSuffix(cur, ".exp()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "exp"}}, mods.elemTransforms...)
			tagParts = append([]string{".exp"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".exp()")])
			continue
		}
		if strings.HasSuffix(cur, ".ln()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "ln"}}, mods.elemTransforms...)
			tagParts = append([]string{".ln"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".ln()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".log("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".log(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".log(") : len(cur)-1])
			if argStr != "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "log", arg1: argStr}}, mods.elemTransforms...)
				tagParts = append([]string{".log"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".power("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".power(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".power(") : len(cur)-1])
			if argStr != "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "power", arg1: argStr}}, mods.elemTransforms...)
				tagParts = append([]string{".power"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".encode("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".encode(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".encode("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "encode", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".encode"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".decode("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".decode(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".decode("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "decode", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".decode"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".escape("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".escape(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".escape("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "escape", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".escape"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".unescape("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".unescape(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".unescape("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "unescape", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".unescape"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".select("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".select(")-1) == len(cur)-1 {
			proj := strings.TrimSpace(cur[idx+len(".select(") : len(cur)-1])
			if strings.Contains(proj, "$this") {
				if _, isNum, okProj := buildElemSelectExprSQL(proj, "x", "postgres"); okProj {
					kind := "select"
					if isNum {
						kind = "selectNumeric"
					}
					mods.elemTransforms = append([]spidxElemTransform{{kind: kind, arg1: proj}}, mods.elemTransforms...)
					tagParts = append([]string{".select"}, tagParts...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".where("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".where(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".where(") : len(cur)-1])
			if strings.Contains(crit, "$this") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "where", arg1: crit}}, mods.elemTransforms...)
				tagParts = append([]string{".where"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		break
	}
	mods.basePath = cur
	mods.tag = strings.Join(tagParts, "")
	return mods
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
