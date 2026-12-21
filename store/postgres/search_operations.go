package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/lib/pq"
)

// PatientEverything implements the HL7 FHIR R4 Patient/$everything operation,
// returning the target Patient resource plus all compartment-linked resources
// (Encounter, Condition, Observation, Practitioner, etc.) via spidx_reference.
func (s *Store) PatientEverything(ctx context.Context, params PatientEverythingParams) (*SearchResults, error) {
	if params.Count <= 0 {
		params.Count = 100
	}
	if params.Count > 1000 {
		params.Count = 1000
	}
	offset := max(params.Offset, 0)

	var out *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		patRec, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, "Patient", params.PatientID)
		if err != nil {
			return err
		}

		includePatient := true
		if len(params.ResourceTypes) > 0 {
			includePatient = false
			for _, rt := range params.ResourceTypes {
				if strings.EqualFold(rt, "Patient") {
					includePatient = true
					break
				}
			}
		}
		if params.Since != nil && patRec.LastUpdated.Before(*params.Since) {
			includePatient = false
		}
		if params.Until != nil && patRec.LastUpdated.After(*params.Until) {
			includePatient = false
		}

		var matches []SearchResult
		if includePatient {
			matches = append(matches, SearchResult{
				ResType:       "Patient",
				ResID:         params.PatientID,
				ResVersion:    patRec.ResVersion,
				LastUpdated:   patRec.LastUpdated,
				ResourceProto: patRec.ResourceProto,
			})
		}

		// Build compartment query against spidx_reference:
		// 1. Resources referencing this Patient (e.g., Condition, Encounter, Observation)
		// 2. Resources directly referenced by this Patient (e.g., generalPractitioner, managingOrganization)
		// 3. Resources referenced by clinical resources in this Patient's compartment (e.g., Encounter participant Practitioner)
		whereConds := []string{
			"r.tenant_id = $1",
			"r.is_deleted = FALSE",
			"r.res_type NOT IN ('Patient', 'Group')",
			`(
				EXISTS (
					SELECT 1 FROM spidx_reference rf
					WHERE rf.tenant_id = r.tenant_id
					  AND rf.res_type = r.res_type
					  AND rf.res_id = r.res_id
					  AND rf.target_id = $2
					  AND (rf.target_type = 'Patient' OR rf.target_type = '')
				)
				OR EXISTS (
					SELECT 1 FROM spidx_reference rf
					WHERE rf.tenant_id = r.tenant_id
					  AND rf.res_type = 'Patient'
					  AND rf.res_id = $2
					  AND rf.target_type = r.res_type
					  AND rf.target_id = r.res_id
				)
				OR (
					r.res_type IN ('Organization', 'Practitioner', 'PractitionerRole', 'Location', 'Medication', 'HealthcareService', 'Endpoint', 'Substance')
					AND EXISTS (
						SELECT 1 FROM spidx_reference rf_clin
						JOIN spidx_reference rf_pat
						  ON rf_pat.tenant_id = rf_clin.tenant_id
						 AND rf_pat.res_type = rf_clin.res_type
						 AND rf_pat.res_id = rf_clin.res_id
						WHERE rf_clin.tenant_id = r.tenant_id
						  AND rf_clin.res_type != 'Group'
						  AND rf_clin.target_type = r.res_type
						  AND rf_clin.target_id = r.res_id
						  AND rf_pat.target_id = $2
						  AND (rf_pat.target_type = 'Patient' OR rf_pat.target_type = '')
					)
				)
				OR (
					r.res_type = 'Provenance'
					AND EXISTS (
						SELECT 1 FROM spidx_reference rf_prov
						JOIN spidx_reference rf_pat
						  ON rf_pat.tenant_id = rf_prov.tenant_id
						 AND rf_pat.res_type = rf_prov.target_type
						 AND rf_pat.res_id = rf_prov.target_id
						WHERE rf_prov.tenant_id = r.tenant_id
						  AND rf_prov.res_type = 'Provenance'
						  AND rf_prov.res_id = r.res_id
						  AND rf_prov.sp_name = 'target'
						  AND rf_pat.res_type != 'Group'
						  AND rf_pat.target_id = $2
						  AND (rf_pat.target_type = 'Patient' OR rf_pat.target_type = '')
					)
				)
			)`,
		}
		args := []any{params.TenantID, params.PatientID}

		if len(params.ResourceTypes) > 0 {
			whereConds = append(whereConds, fmt.Sprintf("r.res_type = ANY($%d)", len(args)+1))
			args = append(args, pq.Array(params.ResourceTypes))
		}
		if params.Since != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated >= $%d", len(args)+1))
			args = append(args, *params.Since)
		}
		if params.Until != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated <= $%d", len(args)+1))
			args = append(args, *params.Until)
		}
		if dateCond, dateArgs := buildEverythingClinicalDateCond(params.Start, params.End, len(args)); dateCond != "" {
			whereConds = append(whereConds, dateCond)
			args = append(args, dateArgs...)
		}

		whereClause := strings.Join(whereConds, " AND ")

		var compTotal int
		countSQL := "SELECT COUNT(*) FROM fhir_resource r WHERE " + whereClause
		if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&compTotal); err != nil {
			return fmt.Errorf("patient everything count: %w", err)
		}

		dataSQL := fmt.Sprintf(
			"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r WHERE %s ORDER BY r.res_type ASC, r.res_id ASC LIMIT $%d OFFSET $%d",
			whereClause, len(args)+1, len(args)+2,
		)
		args = append(args, params.Count, offset)

		rows, err := tx.QueryContext(ctx, dataSQL, args...)
		if err != nil {
			return fmt.Errorf("patient everything query: %w", err)
		}
		defer func() { _ = rows.Close() }()

		var includes []SearchResult
		for rows.Next() {
			var r SearchResult
			if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
				return fmt.Errorf("scan patient everything row: %w", err)
			}
			includes = append(includes, r)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("patient everything rows: %w", err)
		}

		out = &SearchResults{
			Matches:  matches,
			Includes: includes,
			Total:    len(matches) + compTotal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EncounterEverything implements the HL7 FHIR R4 Encounter/$everything operation,
// returning the target Encounter resource plus all compartment-linked resources
// (Observation, Condition, Procedure, DiagnosticReport, Patient, Practitioner, Location, etc.)
// via spidx_reference.
func (s *Store) EncounterEverything(ctx context.Context, params EncounterEverythingParams) (*SearchResults, error) {
	if params.Count <= 0 {
		params.Count = 100
	}
	if params.Count > 1000 {
		params.Count = 1000
	}
	offset := max(params.Offset, 0)

	var out *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		encRec, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, "Encounter", params.EncounterID)
		if err != nil {
			return err
		}

		includeEncounter := true
		if len(params.ResourceTypes) > 0 {
			includeEncounter = false
			for _, rt := range params.ResourceTypes {
				if strings.EqualFold(rt, "Encounter") {
					includeEncounter = true
					break
				}
			}
		}
		if params.Since != nil && encRec.LastUpdated.Before(*params.Since) {
			includeEncounter = false
		}
		if params.Until != nil && encRec.LastUpdated.After(*params.Until) {
			includeEncounter = false
		}

		var matches []SearchResult
		if includeEncounter {
			matches = append(matches, SearchResult{
				ResType:       "Encounter",
				ResID:         params.EncounterID,
				ResVersion:    encRec.ResVersion,
				LastUpdated:   encRec.LastUpdated,
				ResourceProto: encRec.ResourceProto,
			})
		}

		// Build Encounter compartment query against spidx_reference:
		// 1. Resources referencing this Encounter (e.g., Observation, Condition, Procedure, DiagnosticReport, MedicationRequest)
		// 2. Resources directly referenced by this Encounter (e.g., Patient, Practitioner, Location, Organization)
		// 3. Shared clinical target resources referenced by clinical resources in this Encounter's compartment
		// 4. Provenance targeting this Encounter or any resource in this Encounter's compartment
		whereConds := []string{
			"r.tenant_id = $1",
			"r.is_deleted = FALSE",
			"NOT (r.res_type = 'Encounter' AND r.res_id = $2)",
			`(
				EXISTS (
					SELECT 1 FROM spidx_reference rf
					WHERE rf.tenant_id = r.tenant_id
					  AND rf.res_type = r.res_type
					  AND rf.res_id = r.res_id
					  AND rf.target_id = $2
					  AND (rf.target_type = 'Encounter' OR rf.target_type = '')
				)
				OR EXISTS (
					SELECT 1 FROM spidx_reference rf
					WHERE rf.tenant_id = r.tenant_id
					  AND rf.res_type = 'Encounter'
					  AND rf.res_id = $2
					  AND rf.target_type = r.res_type
					  AND rf.target_id = r.res_id
				)
				OR (
					r.res_type IN ('Organization', 'Practitioner', 'PractitionerRole', 'Location', 'Medication', 'HealthcareService', 'Endpoint', 'Substance', 'Device', 'Specimen')
					AND EXISTS (
						SELECT 1 FROM spidx_reference rf_clin
						JOIN spidx_reference rf_enc
						  ON rf_enc.tenant_id = rf_clin.tenant_id
						 AND rf_enc.res_type = rf_clin.res_type
						 AND rf_enc.res_id = rf_clin.res_id
						WHERE rf_clin.tenant_id = r.tenant_id
						  AND rf_clin.target_type = r.res_type
						  AND rf_clin.target_id = r.res_id
						  AND rf_enc.target_id = $2
						  AND (rf_enc.target_type = 'Encounter' OR rf_enc.target_type = '')
					)
				)
				OR (
					r.res_type = 'Provenance'
					AND EXISTS (
						SELECT 1 FROM spidx_reference rf_prov
						JOIN spidx_reference rf_enc
						  ON rf_enc.tenant_id = rf_prov.tenant_id
						 AND rf_enc.res_type = rf_prov.target_type
						 AND rf_enc.res_id = rf_prov.target_id
						WHERE rf_prov.tenant_id = r.tenant_id
						  AND rf_prov.res_type = 'Provenance'
						  AND rf_prov.res_id = r.res_id
						  AND rf_prov.sp_name = 'target'
						  AND rf_enc.target_id = $2
						  AND (rf_enc.target_type = 'Encounter' OR rf_enc.target_type = '')
					)
				)
			)`,
		}
		args := []any{params.TenantID, params.EncounterID}

		if len(params.ResourceTypes) > 0 {
			whereConds = append(whereConds, fmt.Sprintf("r.res_type = ANY($%d)", len(args)+1))
			args = append(args, pq.Array(params.ResourceTypes))
		}
		if params.Since != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated >= $%d", len(args)+1))
			args = append(args, *params.Since)
		}
		if params.Until != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated <= $%d", len(args)+1))
			args = append(args, *params.Until)
		}
		if dateCond, dateArgs := buildEverythingClinicalDateCond(params.Start, params.End, len(args)); dateCond != "" {
			whereConds = append(whereConds, dateCond)
			args = append(args, dateArgs...)
		}

		whereClause := strings.Join(whereConds, " AND ")

		var compTotal int
		countSQL := "SELECT COUNT(*) FROM fhir_resource r WHERE " + whereClause
		if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&compTotal); err != nil {
			return fmt.Errorf("encounter everything count: %w", err)
		}

		dataSQL := fmt.Sprintf(
			"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r WHERE %s ORDER BY r.res_type ASC, r.res_id ASC LIMIT $%d OFFSET $%d",
			whereClause, len(args)+1, len(args)+2,
		)
		args = append(args, params.Count, offset)

		rows, err := tx.QueryContext(ctx, dataSQL, args...)
		if err != nil {
			return fmt.Errorf("encounter everything query: %w", err)
		}
		defer func() { _ = rows.Close() }()

		var includes []SearchResult
		for rows.Next() {
			var r SearchResult
			if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
				return fmt.Errorf("scan encounter everything row: %w", err)
			}
			includes = append(includes, r)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("encounter everything rows: %w", err)
		}

		out = &SearchResults{
			Matches:  matches,
			Includes: includes,
			Total:    len(matches) + compTotal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GroupEverything implements the HL7 FHIR R4 Group/$everything cohort operation,
// returning the focal Group resource (if stored) plus all active Patient members and
// their compartment-linked resources via spidx_reference.
func (s *Store) GroupEverything(ctx context.Context, params GroupEverythingParams) (*SearchResults, error) {
	if params.Count <= 0 {
		params.Count = 100
	}
	if params.Count > 1000 {
		params.Count = 1000
	}
	offset := max(params.Offset, 0)

	var out *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		grpRec, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, "Group", params.GroupID)
		if err != nil {
			if errors.Is(err, ErrNotFound) && params.AllPatients {
				grpRec = nil
			} else {
				return err
			}
		}

		var matches []SearchResult
		if grpRec != nil {
			includeGroup := true
			if len(params.ResourceTypes) > 0 {
				includeGroup = false
				for _, rt := range params.ResourceTypes {
					if strings.EqualFold(rt, "Group") {
						includeGroup = true
						break
					}
				}
			}
			if params.Since != nil && grpRec.LastUpdated.Before(*params.Since) {
				includeGroup = false
			}
			if params.Until != nil && grpRec.LastUpdated.After(*params.Until) {
				includeGroup = false
			}
			if includeGroup {
				matches = append(matches, SearchResult{
					ResType:       "Group",
					ResID:         params.GroupID,
					ResVersion:    grpRec.ResVersion,
					LastUpdated:   grpRec.LastUpdated,
					ResourceProto: grpRec.ResourceProto,
				})
			}
		}

		if params.EmptyCohort && !params.AllPatients {
			out = &SearchResults{
				Matches: matches,
				Total:   len(matches),
			}
			return nil
		}

		whereConds := []string{
			"r.tenant_id = $1",
			"r.is_deleted = FALSE",
			"r.res_type != 'Group'",
		}
		args := []any{params.TenantID}

		if !params.AllPatients {
			cleanCohort := make([]string, 0, len(params.PatientIDs))
			seen := make(map[string]bool, len(params.PatientIDs))
			for _, pid := range params.PatientIDs {
				pid = strings.TrimSpace(pid)
				if slash := strings.LastIndexByte(pid, '/'); slash != -1 {
					pid = pid[slash+1:]
				}
				if pid != "" && !seen[pid] {
					seen[pid] = true
					cleanCohort = append(cleanCohort, pid)
				}
			}
			if len(cleanCohort) == 0 {
				out = &SearchResults{
					Matches: matches,
					Total:   len(matches),
				}
				return nil
			}
			patIdx := len(args) + 1
			args = append(args, pq.Array(cleanCohort))
			whereConds = append(whereConds, fmt.Sprintf(`(
				(r.res_type = 'Patient' AND r.res_id = ANY($%[1]d))
				OR (
					r.res_type NOT IN ('Patient', 'Group')
					AND (
						EXISTS (
							SELECT 1 FROM spidx_reference rf
							JOIN fhir_resource p
							  ON p.tenant_id = rf.tenant_id
							 AND p.res_type = 'Patient'
							 AND p.res_id = rf.target_id
							 AND p.is_deleted = FALSE
							WHERE rf.tenant_id = r.tenant_id
							  AND rf.res_type = r.res_type
							  AND rf.res_id = r.res_id
							  AND rf.target_id = ANY($%[1]d)
							  AND (rf.target_type = 'Patient' OR rf.target_type = '')
						)
						OR EXISTS (
							SELECT 1 FROM spidx_reference rf
							JOIN fhir_resource p
							  ON p.tenant_id = rf.tenant_id
							 AND p.res_type = 'Patient'
							 AND p.res_id = rf.res_id
							 AND p.is_deleted = FALSE
							WHERE rf.tenant_id = r.tenant_id
							  AND rf.res_type = 'Patient'
							  AND rf.res_id = ANY($%[1]d)
							  AND rf.target_type = r.res_type
							  AND rf.target_id = r.res_id
						)
						OR (
							r.res_type IN ('Organization', 'Practitioner', 'PractitionerRole', 'Location', 'Medication', 'HealthcareService', 'Endpoint', 'Substance')
							AND EXISTS (
								SELECT 1 FROM spidx_reference rf_clin
								JOIN spidx_reference rf_pat
								  ON rf_pat.tenant_id = rf_clin.tenant_id
								 AND rf_pat.res_type = rf_clin.res_type
								 AND rf_pat.res_id = rf_clin.res_id
								JOIN fhir_resource p
								  ON p.tenant_id = rf_pat.tenant_id
								 AND p.res_type = 'Patient'
								 AND p.res_id = rf_pat.target_id
								 AND p.is_deleted = FALSE
								WHERE rf_clin.tenant_id = r.tenant_id
								  AND rf_clin.res_type != 'Group'
								  AND rf_clin.target_type = r.res_type
								  AND rf_clin.target_id = r.res_id
								  AND rf_pat.target_id = ANY($%[1]d)
								  AND (rf_pat.target_type = 'Patient' OR rf_pat.target_type = '')
							)
						)
						OR (
							r.res_type = 'Provenance'
							AND EXISTS (
								SELECT 1 FROM spidx_reference rf_prov
								JOIN spidx_reference rf_pat
								  ON rf_pat.tenant_id = rf_prov.tenant_id
								 AND rf_pat.res_type = rf_prov.target_type
								 AND rf_pat.res_id = rf_prov.target_id
								JOIN fhir_resource p
								  ON p.tenant_id = rf_pat.tenant_id
								 AND p.res_type = 'Patient'
								 AND p.res_id = rf_pat.target_id
								 AND p.is_deleted = FALSE
								WHERE rf_prov.tenant_id = r.tenant_id
								  AND rf_prov.res_type = 'Provenance'
								  AND rf_prov.res_id = r.res_id
								  AND rf_prov.sp_name = 'target'
								  AND rf_pat.res_type != 'Group'
								  AND rf_pat.target_id = ANY($%[1]d)
								  AND (rf_pat.target_type = 'Patient' OR rf_pat.target_type = '')
							)
						)
					)
				)
			)`, patIdx))
		}

		if len(params.ResourceTypes) > 0 {
			whereConds = append(whereConds, fmt.Sprintf("r.res_type = ANY($%d)", len(args)+1))
			args = append(args, pq.Array(params.ResourceTypes))
		}
		if params.Since != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated >= $%d", len(args)+1))
			args = append(args, *params.Since)
		}
		if params.Until != nil {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated <= $%d", len(args)+1))
			args = append(args, *params.Until)
		}
		if dateCond, dateArgs := buildEverythingClinicalDateCond(params.Start, params.End, len(args)); dateCond != "" {
			whereConds = append(whereConds, dateCond)
			args = append(args, dateArgs...)
		}

		whereClause := strings.Join(whereConds, " AND ")

		var compTotal int
		countSQL := "SELECT COUNT(*) FROM fhir_resource r WHERE " + whereClause
		if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&compTotal); err != nil {
			return fmt.Errorf("group everything count: %w", err)
		}

		dataSQL := fmt.Sprintf(
			"SELECT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto FROM fhir_resource r WHERE %s ORDER BY r.res_type ASC, r.res_id ASC LIMIT $%d OFFSET $%d",
			whereClause, len(args)+1, len(args)+2,
		)
		args = append(args, params.Count, offset)

		rows, err := tx.QueryContext(ctx, dataSQL, args...)
		if err != nil {
			return fmt.Errorf("group everything query: %w", err)
		}
		defer func() { _ = rows.Close() }()

		var includes []SearchResult
		for rows.Next() {
			var r SearchResult
			if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
				return fmt.Errorf("scan group everything row: %w", err)
			}
			includes = append(includes, r)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("group everything rows: %w", err)
		}

		out = &SearchResults{
			Matches:  matches,
			Includes: includes,
			Total:    len(matches) + compTotal,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func buildEverythingClinicalDateCond(start, end *time.Time, startArgIdx int) (string, []any) {
	if start == nil && end == nil {
		return "", nil
	}
	var sdConds []string
	var args []any
	if start != nil {
		args = append(args, *start)
		sdConds = append(sdConds, fmt.Sprintf("sd.sp_high >= $%d", startArgIdx+len(args)))
	}
	if end != nil {
		args = append(args, *end)
		sdConds = append(sdConds, fmt.Sprintf("sd.sp_low <= $%d", startArgIdx+len(args)))
	}
	cond := fmt.Sprintf(`(
		r.res_type IN ('Patient', 'Group', 'Organization', 'Practitioner', 'PractitionerRole', 'Location', 'Medication', 'HealthcareService', 'Endpoint', 'Substance', 'Device', 'RelatedPerson')
		OR EXISTS (
			SELECT 1 FROM spidx_date sd
			WHERE sd.tenant_id = r.tenant_id
			  AND sd.res_type = r.res_type
			  AND sd.res_id = r.res_id
			  AND sd.sp_name != 'birthdate'
			  AND %s
		)
	)`, strings.Join(sdConds, " AND "))
	return cond, args
}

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

// ResourceGraph executes a FHIR R4 Resource/$graph traversal starting at (ResourceType, ResourceID)
// and following forward and reverse GraphDefinition links across spidx_reference and search indexes.
func (s *Store) ResourceGraph(ctx context.Context, params ResourceGraphParams) (*SearchResults, error) {
	links := params.Links
	if len(links) == 0 {
		links = DefaultGraphLinksForResource(params.ResourceType)
	}

	var out *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		focalRec, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, params.ResourceType, params.ResourceID)
		if err != nil {
			return err
		}

		focalMatch := SearchResult{
			ResType:       focalRec.ResType,
			ResID:         focalRec.ResID,
			ResVersion:    focalRec.ResVersion,
			LastUpdated:   focalRec.LastUpdated,
			ResourceProto: focalRec.ResourceProto,
		}
		seen := map[string]bool{
			focalMatch.ResType + "/" + focalMatch.ResID: true,
		}
		results := []SearchResult{focalMatch}

		if err := s.traverseGraphLinks(ctx, tx, params.TenantID, []SearchResult{focalMatch}, links, seen, &results, 0); err != nil {
			return err
		}

		out = &SearchResults{
			Matches: results,
			Total:   len(results),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) traverseGraphLinks(
	ctx context.Context,
	tx *sql.Tx,
	tenantID string,
	sources []SearchResult,
	links []GraphLink,
	seen map[string]bool,
	results *[]SearchResult,
	depth int,
) error {
	if depth >= 5 || len(sources) == 0 || len(links) == 0 {
		return nil
	}

	idsByType := make(map[string][]string)
	var sourceTypes []string
	for _, src := range sources {
		if src.ResType == "" || src.ResID == "" {
			continue
		}
		if _, ok := idsByType[src.ResType]; !ok {
			sourceTypes = append(sourceTypes, src.ResType)
		}
		idsByType[src.ResType] = append(idsByType[src.ResType], src.ResID)
	}

	for _, link := range links {
		spNames := mapGraphPathToSpNames(link.Path)
		targets := link.Target
		if len(targets) == 0 {
			targets = []GraphTarget{{}}
		}

		for _, target := range targets {
			var targetMatches []SearchResult
			targetSeen := make(map[string]bool)
			addTargetMatch := func(r SearchResult) {
				key := r.ResType + "/" + r.ResID
				if !targetSeen[key] {
					targetSeen[key] = true
					targetMatches = append(targetMatches, r)
				}
				if !seen[key] {
					seen[key] = true
					*results = append(*results, r)
				}
			}

			rawParams := strings.TrimSpace(target.Params)
			if rawParams == "*={ref}" {
				for _, sType := range sourceTypes {
					sIDs := idsByType[sType]
					query := `
						SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
						FROM spidx_reference rf
						JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND r.res_type = rf.res_type AND r.res_id = rf.res_id AND r.is_deleted = FALSE
						WHERE rf.tenant_id = $1 AND rf.target_id = ANY($2) AND (rf.target_type = $3 OR rf.target_type = '')
					`
					qArgs := []any{tenantID, pq.Array(sIDs), sType}
					if target.Type != "" {
						query += " AND r.res_type = $4"
						qArgs = append(qArgs, target.Type)
					}
					query += " ORDER BY r.res_type, r.res_id LIMIT 1000"
					if err := func() error {
						rows, err := tx.QueryContext(ctx, query, qArgs...)
						if err != nil {
							return fmt.Errorf("graph reverse wildcard query: %w", err)
						}
						defer func() { _ = rows.Close() }()
						for rows.Next() {
							var r SearchResult
							if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
								return err
							}
							addTargetMatch(r)
						}
						return rows.Err()
					}(); err != nil {
						return err
					}
				}
			} else if rawParams != "" {
				for _, src := range sources {
					refVal := src.ResType + "/" + src.ResID
					expanded := strings.ReplaceAll(rawParams, "{ref}", refVal)
					if !strings.Contains(expanded, "=") {
						expanded = expanded + "=" + refVal
					}
					q, err := url.ParseQuery(expanded)
					if err != nil {
						continue
					}
					sp := BuildSearchParamsFromQuery(tenantID, target.Type, q)
					sp.Count = MaxSearchCount
					sr, err := s.searchWithExecutor(ctx, tx, sp)
					if err != nil {
						return fmt.Errorf("graph target search (%s?%s): %w", target.Type, expanded, err)
					}
					for _, m := range sr.Matches {
						addTargetMatch(m)
					}
				}
			} else {
				for _, sType := range sourceTypes {
					sIDs := idsByType[sType]
					query := `
						SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
						FROM spidx_reference rf
						JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND (r.res_type = rf.target_type OR rf.target_type = '') AND r.res_id = rf.target_id AND r.is_deleted = FALSE
						WHERE rf.tenant_id = $1 AND rf.res_type = $2 AND rf.res_id = ANY($3)
					`
					qArgs := []any{tenantID, sType, pq.Array(sIDs)}
					if len(spNames) > 0 {
						query += fmt.Sprintf(" AND rf.sp_name = ANY($%d)", len(qArgs)+1)
						qArgs = append(qArgs, pq.Array(spNames))
					}
					if target.Type != "" {
						query += fmt.Sprintf(" AND r.res_type = $%d", len(qArgs)+1)
						qArgs = append(qArgs, target.Type)
					}
					query += " ORDER BY r.res_type, r.res_id LIMIT 1000"
					if err := func() error {
						rows, err := tx.QueryContext(ctx, query, qArgs...)
						if err != nil {
							return fmt.Errorf("graph forward reference query: %w", err)
						}
						defer func() { _ = rows.Close() }()
						for rows.Next() {
							var r SearchResult
							if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
								return err
							}
							addTargetMatch(r)
						}
						return rows.Err()
					}(); err != nil {
						return err
					}
				}
			}

			if len(target.Link) > 0 && len(targetMatches) > 0 {
				if err := s.traverseGraphLinks(ctx, tx, tenantID, targetMatches, target.Link, seen, results, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func mapGraphPathToSpNames(rawPath string) []string {
	p := strings.TrimSpace(rawPath)
	if p == "" || p == "*" {
		return nil
	}
	if dotIdx := strings.IndexByte(p, '.'); dotIdx != -1 {
		first := p[:dotIdx]
		if len(first) > 0 && unicode.IsUpper(rune(first[0])) {
			p = p[dotIdx+1:]
		}
	}
	p = strings.TrimSuffix(p, "[x]")

	switch p {
	case "managingOrganization", "serviceProvider", "custodian", "organization", "service-provider":
		return []string{"organization", "service-provider", "custodian"}
	case "generalPractitioner", "general-practitioner":
		return []string{"general-practitioner", "practitioner"}
	case "participant.individual", "participant.actor", "participant.member", "participant", "practitioner":
		return []string{"practitioner", "participant"}
	case "subject", "patient", "beneficiary":
		return []string{"patient", "subject", "beneficiary"}
	case "encounter", "context":
		return []string{"encounter"}
	case "performer", "performer.actor":
		return []string{"performer", "practitioner"}
	case "location", "location.location":
		return []string{"location"}
	case "result":
		return []string{"result"}
	case "specimen":
		return []string{"specimen"}
	case "basedOn", "based-on":
		return []string{"based-on"}
	case "partOf", "part-of", "partof":
		return []string{"partof", "part-of"}
	case "reasonReference", "reason-reference":
		return []string{"reason-reference"}
	case "medication", "medicationReference":
		return []string{"medication"}
	case "requester":
		return []string{"requester"}
	case "author":
		return []string{"author"}
	case "item", "entry.item", "member", "entity":
		return []string{"item", "member", "entity"}
	default:
		if dotIdx := strings.LastIndexByte(p, '.'); dotIdx != -1 {
			p = p[dotIdx+1:]
		}
		kebab := camelToKebab(p)
		if kebab == p {
			return []string{p}
		}
		return []string{kebab, p}
	}
}

func camelToKebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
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
