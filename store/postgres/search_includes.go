package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
)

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
