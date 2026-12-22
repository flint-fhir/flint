package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// BelongsToPatientCompartment checks whether an existing resource in Postgres belongs
// to the given patientID's compartment. If the resource does not exist in fhir_resource,
// it returns (true, nil) so the caller can proceed to normal 404 or create-on-update handling.
func (s *Store) BelongsToPatientCompartment(ctx context.Context, tenantID, resType, resID, patientID string) (bool, error) {
	if strings.EqualFold(resType, "Patient") {
		return resID == patientID, nil
	}
	if !IsPatientCompartmentResourceType(resType) {
		return true, nil
	}

	var inCompartment bool
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		var isDeleted bool
		err := tx.QueryRowContext(ctx, `
			SELECT is_deleted FROM fhir_resource
			WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3
		`, tenantID, resType, resID).Scan(&isDeleted)
		if errors.Is(err, sql.ErrNoRows) {
			inCompartment = false
			return nil
		}
		if err != nil {
			return err
		}

		return tx.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM spidx_reference
				WHERE tenant_id = $1
				  AND res_type = $2
				  AND res_id = $3
				  AND target_id = $4
				  AND (target_type = 'Patient' OR target_type = '')
			) OR (
				$2 = 'Provenance'
				AND EXISTS (
					SELECT 1 FROM spidx_reference rf_prov
					JOIN spidx_reference rf_pat
					  ON rf_pat.tenant_id = rf_prov.tenant_id
					 AND rf_pat.res_type = rf_prov.target_type
					 AND rf_pat.res_id = rf_prov.target_id
					WHERE rf_prov.tenant_id = $1
					  AND rf_prov.res_type = 'Provenance'
					  AND rf_prov.res_id = $3
					  AND rf_prov.sp_name = 'target'
					  AND rf_pat.target_id = $4
					  AND (rf_pat.target_type = 'Patient' OR rf_pat.target_type = '')
				)
			)
		`, tenantID, resType, resID, patientID).Scan(&inCompartment)
	})
	if err != nil {
		return false, err
	}
	return inCompartment, nil
}

// SearchPatientMatchCandidates pre-filters Patient resources in SQL using spidx_token (identifier),
// spidx_string (family, given), and spidx_date (birthdate) before scoring in Go.
func (s *Store) SearchPatientMatchCandidates(ctx context.Context, params PatientMatchCandidateParams) ([]SearchResult, error) {
	limit := params.Limit
	if limit <= 0 || limit > MaxSearchCount {
		limit = 500
	}

	whereConds := []string{
		"r.tenant_id = $1",
		"r.res_type = 'Patient'",
		"r.is_deleted = FALSE",
	}
	args := []any{params.TenantID}

	if params.RestrictedPatientID != "" {
		args = append(args, params.RestrictedPatientID)
		whereConds = append(whereConds, fmt.Sprintf("r.res_id = $%d", len(args)))
	}

	var orPreds []string
	if len(params.ExtraCandidateIDs) > 0 {
		args = append(args, pq.Array(params.ExtraCandidateIDs))
		orPreds = append(orPreds, fmt.Sprintf("r.res_id = ANY($%d)", len(args)))
	}
	if len(params.Identifiers) > 0 {
		lowerIDs := make([]string, 0, len(params.Identifiers))
		for _, id := range params.Identifiers {
			if trimmed := strings.ToLower(strings.TrimSpace(id)); trimmed != "" {
				lowerIDs = append(lowerIDs, trimmed)
			}
		}
		if len(lowerIDs) > 0 {
			args = append(args, pq.Array(lowerIDs))
			orPreds = append(orPreds, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM spidx_token st WHERE st.tenant_id = r.tenant_id AND st.res_type = 'Patient' AND st.res_id = r.res_id AND st.sp_name = 'identifier' AND LOWER(st.sp_value) = ANY($%d))",
				len(args),
			))
		}
	}
	if len(params.Families) > 0 {
		lowerFams := make([]string, 0, len(params.Families))
		for _, fam := range params.Families {
			if trimmed := strings.ToLower(strings.TrimSpace(fam)); trimmed != "" {
				lowerFams = append(lowerFams, trimmed)
			}
		}
		if len(lowerFams) > 0 {
			args = append(args, pq.Array(lowerFams))
			orPreds = append(orPreds, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM spidx_string sf WHERE sf.tenant_id = r.tenant_id AND sf.res_type = 'Patient' AND sf.res_id = r.res_id AND sf.sp_name = 'family' AND sf.sp_value = ANY($%d))",
				len(args),
			))
		}
	}
	for _, giv := range params.Givens {
		trimmed := strings.ToLower(strings.TrimSpace(giv))
		if trimmed == "" {
			continue
		}
		p1 := len(args) + 1
		p2 := len(args) + 2
		args = append(args, escapeLikePattern(trimmed)+"%", trimmed)
		orPreds = append(orPreds, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM spidx_string sg WHERE sg.tenant_id = r.tenant_id AND sg.res_type = 'Patient' AND sg.res_id = r.res_id AND sg.sp_name = 'given' AND (sg.sp_value LIKE $%d ESCAPE '\' OR $%d LIKE sg.sp_value || '%%'))`,
			p1, p2,
		))
	}
	if params.BirthDate != "" {
		if dOp, err := ParseDateOp(params.BirthDate); err == nil {
			cond, dArgs := buildDateCondition("sd", dOp, len(args))
			args = append(args, dArgs...)
			orPreds = append(orPreds, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM spidx_date sd WHERE sd.tenant_id = r.tenant_id AND sd.res_type = 'Patient' AND sd.res_id = r.res_id AND sd.sp_name = 'birthdate' AND %s)",
				cond,
			))
		}
	}

	if len(orPreds) > 0 {
		whereConds = append(whereConds, "("+strings.Join(orPreds, " OR ")+")")
	}

	args = append(args, limit)
	querySQL := fmt.Sprintf(
		"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r WHERE %s ORDER BY r.res_id ASC LIMIT $%d",
		strings.Join(whereConds, " AND "), len(args),
	)

	var matches []SearchResult
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, querySQL, args...)
		if err != nil {
			return fmt.Errorf("patient match candidate query: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			var r SearchResult
			if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
				return fmt.Errorf("scan patient match candidate: %w", err)
			}
			matches = append(matches, r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return matches, nil
}

// AggregateMeta queries distinct _profile, _tag, and _security entries across all active
// resources in the tenant (when resType == "") or for a specific resource type.
func (s *Store) AggregateMeta(ctx context.Context, tenantID, resType string) (*AggregatedMeta, error) {
	out := &AggregatedMeta{}
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		profSQL := `
			SELECT DISTINCT u.sp_value
			FROM spidx_uri u
			JOIN fhir_resource r ON r.tenant_id = u.tenant_id AND r.res_type = u.res_type AND r.res_id = u.res_id AND r.is_deleted = FALSE
			WHERE u.tenant_id = $1 AND ($2 = '' OR u.res_type = $2) AND u.sp_name = '_profile' AND u.sp_value != ''
			ORDER BY u.sp_value
		`
		if err := func() error {
			pRows, err := tx.QueryContext(ctx, profSQL, tenantID, resType)
			if err != nil {
				return fmt.Errorf("aggregate _profile: %w", err)
			}
			defer func() { _ = pRows.Close() }()
			for pRows.Next() {
				var p string
				if err := pRows.Scan(&p); err != nil {
					return err
				}
				out.Profiles = append(out.Profiles, p)
			}
			return pRows.Err()
		}(); err != nil {
			return err
		}

		tokSQL := `
			SELECT DISTINCT t.sp_name, t.sp_system, t.sp_value
			FROM spidx_token t
			JOIN fhir_resource r ON r.tenant_id = t.tenant_id AND r.res_type = t.res_type AND r.res_id = t.res_id AND r.is_deleted = FALSE
			WHERE t.tenant_id = $1 AND ($2 = '' OR t.res_type = $2) AND t.sp_name IN ('_tag', '_security')
			ORDER BY t.sp_name, t.sp_system, t.sp_value
		`
		if err := func() error {
			tRows, err := tx.QueryContext(ctx, tokSQL, tenantID, resType)
			if err != nil {
				return fmt.Errorf("aggregate _tag/_security: %w", err)
			}
			defer func() { _ = tRows.Close() }()
			for tRows.Next() {
				var spName, sys, code string
				if err := tRows.Scan(&spName, &sys, &code); err != nil {
					return err
				}
				pair := MetaCodingPair{System: sys, Code: code}
				if spName == "_security" {
					out.Security = append(out.Security, pair)
				} else {
					out.Tags = append(out.Tags, pair)
				}
			}
			return tRows.Err()
		}(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
