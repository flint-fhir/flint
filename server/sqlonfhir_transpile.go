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
