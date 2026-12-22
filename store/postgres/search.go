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

type searchQueryBuilder struct {
	args          []any
	joins         []string
	whereExtraBuf strings.Builder
	joinIdx       int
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

	b := &searchQueryBuilder{
		args: []any{params.TenantID, resTypeArg},
	}

	b.appendCompartmentFilter(params)
	b.appendStringFilters(params)
	b.appendTokenFilters(params)
	b.appendDateFilters(params)
	b.appendQuantityFilters(params)
	b.appendReferenceFilters(params)
	b.appendURIFilters(params)
	b.appendChainedFilters(params)
	b.appendHasFilters(params)
	b.appendListFilters(params)
	b.appendCompositeFilters(params)
	b.appendMetaFilters(params)

	joinClause := strings.Join(b.joins, "\n")
	whereExtra := b.whereExtraBuf.String()

	// Count query
	var total int
	if params.TotalMode != "none" || params.Summary == "count" {
		countSQL := fmt.Sprintf(
			"SELECT COUNT(DISTINCT (r.res_type, r.res_id)) FROM fhir_resource r %s WHERE r.tenant_id = $1 AND %s AND r.is_deleted = FALSE%s",
			joinClause, resTypeCond, whereExtra,
		)
		if err := exec.QueryRowContext(ctx, countSQL, b.args...).Scan(&total); err != nil {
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
			joinClause, resTypeCond, whereExtra, len(b.args)+1, len(b.args)+2,
		)
	} else {
		orderClause, sortArgs := buildSortOrderClause(params.Sort, len(b.args))
		b.args = append(b.args, sortArgs...)
		dataSQL = fmt.Sprintf(
			"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r %s WHERE r.tenant_id = $1 AND %s AND r.is_deleted = FALSE%s GROUP BY r.tenant_id, r.res_type, r.res_id ORDER BY %s LIMIT $%d OFFSET $%d",
			joinClause, resTypeCond, whereExtra, orderClause, len(b.args)+1, len(b.args)+2,
		)
	}
	b.args = append(b.args, params.Count, params.Offset)

	rows, err := exec.QueryContext(ctx, dataSQL, b.args...)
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

func (b *searchQueryBuilder) appendCompartmentFilter(params SearchParams) {
	if params.ResType != "" && len(params.ResTypes) > 0 {
		fmt.Fprintf(&b.whereExtraBuf, " AND r.res_type = ANY($%d)", len(b.args)+1)
		b.args = append(b.args, pq.Array(params.ResTypes))
	}

	if params.CompartmentType != "" && params.CompartmentID != "" {
		compType := CanonicalCompartmentType(params.CompartmentType)
		compID := strings.TrimSpace(params.CompartmentID)
		if idx := strings.LastIndex(compID, "/"); idx != -1 {
			compID = compID[idx+1:]
		}
		if compType != "" && compID != "" {
			ctIdx := len(b.args) + 1
			cidIdx := len(b.args) + 2
			b.args = append(b.args, compType, compID)
			fmt.Fprintf(&b.whereExtraBuf,
				` AND ((r.res_type = $%d AND r.res_id = $%d) OR EXISTS (SELECT 1 FROM spidx_reference crf WHERE crf.tenant_id = r.tenant_id AND crf.res_type = r.res_type AND crf.res_id = r.res_id AND crf.target_id = $%d AND (crf.target_type = $%d OR crf.target_type = '')) OR (r.res_type = 'Provenance' AND EXISTS (SELECT 1 FROM spidx_reference rf_prov JOIN spidx_reference rf_comp ON rf_comp.tenant_id = rf_prov.tenant_id AND rf_comp.res_type = rf_prov.target_type AND rf_comp.res_id = rf_prov.target_id WHERE rf_prov.tenant_id = r.tenant_id AND rf_prov.res_type = 'Provenance' AND rf_prov.res_id = r.res_id AND rf_prov.sp_name = 'target' AND rf_comp.target_id = $%d AND (rf_comp.target_type = $%d OR rf_comp.target_type = ''))))`,
				ctIdx, cidIdx, cidIdx, ctIdx, cidIdx, ctIdx,
			)
		}
	}
}

func (b *searchQueryBuilder) appendListFilters(params SearchParams) {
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
		listIdx := len(b.args) + 1
		b.args = append(b.args, pq.Array(listIDs))
		fmt.Fprintf(&b.whereExtraBuf,
			" AND EXISTS (SELECT 1 FROM spidx_reference lrf JOIN fhir_resource lr ON lr.tenant_id = lrf.tenant_id AND lr.res_type = lrf.res_type AND lr.res_id = lrf.res_id AND lr.is_deleted = FALSE WHERE lrf.tenant_id = r.tenant_id AND lrf.res_type IN ('List', 'Group') AND lrf.res_id = ANY($%d) AND lrf.sp_name IN ('item', 'member', 'entity') AND lrf.target_id = r.res_id AND (lrf.target_type = r.res_type OR lrf.target_type = ''))",
			listIdx,
		)
	}
}

func (b *searchQueryBuilder) appendMetaFilters(params SearchParams) {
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
			fmt.Fprintf(&b.whereExtraBuf, " AND r.res_id = $%d", len(b.args)+1)
			b.args = append(b.args, ids[0])
		} else if len(ids) > 1 {
			fmt.Fprintf(&b.whereExtraBuf, " AND r.res_id = ANY($%d)", len(b.args)+1)
			b.args = append(b.args, pq.Array(ids))
		}
	}
	for spName, isMissing := range params.Missing {
		tables := missingTablesForParam(spName)
		spIdx := len(b.args) + 1
		b.args = append(b.args, spName)
		existsParts := make([]string, 0, len(tables))
		for _, tbl := range tables {
			existsParts = append(existsParts, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM %s m WHERE m.tenant_id = r.tenant_id AND m.res_type = r.res_type AND m.res_id = r.res_id AND m.sp_name = $%d)",
				tbl, spIdx,
			))
		}
		combinedExists := "(" + strings.Join(existsParts, " OR ") + ")"
		if isMissing {
			b.whereExtraBuf.WriteString(" AND NOT ")
			b.whereExtraBuf.WriteString(combinedExists)
		} else {
			b.whereExtraBuf.WriteString(" AND ")
			b.whereExtraBuf.WriteString(combinedExists)
		}
	}
	for _, luOp := range params.LastUpdated {
		cond, luArgs := buildTimestampColumnCondition("r.last_updated", luOp, len(b.args))
		b.whereExtraBuf.WriteString(" AND ")
		b.whereExtraBuf.WriteString(cond)
		b.args = append(b.args, luArgs...)
	}
	for _, contentVal := range params.Content {
		if cond, cArgs := buildContentCondition(contentVal, len(b.args)); cond != "" {
			b.whereExtraBuf.WriteString(" AND ")
			b.whereExtraBuf.WriteString(cond)
			b.args = append(b.args, cArgs...)
		}
	}
	for _, textVal := range params.Text {
		if cond, tArgs := buildTextCondition(textVal, len(b.args)); cond != "" {
			b.whereExtraBuf.WriteString(" AND ")
			b.whereExtraBuf.WriteString(cond)
			b.args = append(b.args, tArgs...)
		}
	}
	for _, filterExpr := range params.Filters {
		if cond, fArgs := buildFilterExprCondition(filterExpr, len(b.args)); cond != "" {
			b.whereExtraBuf.WriteString(" AND ")
			b.whereExtraBuf.WriteString(cond)
			b.args = append(b.args, fArgs...)
		}
	}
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

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
