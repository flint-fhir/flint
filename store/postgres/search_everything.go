package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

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
