package doris

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

func newPatientGroupRow(tableName string) (CoreRow, bool) {
	for _, spec := range AllCoreTableSpecs() {
		if spec.PatientScoped && spec.TableName == tableName {
			return spec.NewRow(), true
		}
	}
	switch tableName {
	case "fhir_observation_component":
		return &dorisschema.FhirObservationComponentRowDoris{}, true
	case "fhir_patient_identifier":
		return &dorisschema.FhirPatientIdentifierRowDoris{}, true
	case "fhir_extension":
		return &dorisschema.FhirExtensionRowDoris{}, true
	case "fhir_resource_index":
		return &dorisschema.FhirResourceIndexRowDoris{}, true
	case "fhir_resource_element":
		return &dorisschema.FhirResourceElementRowDoris{}, true
	case "fhir_resource_history":
		return &dorisschema.FhirResourceHistoryRowDoris{}, true
	default:
		return nil, false
	}
}

// ReassignPatientRecords performs a lossless Azra unmerge across all 30 Apache Doris
// azra_patient_group tables. Every active row belonging to fromPatientID whose
// origin_source_record_id matches originSourceRecordIDs is copied under toPatientID
// with bumped publication_generation and tombstoned under fromPatientID with
// is_deleted=true (and record_status='MERGED_OUT' where applicable).
func (s *Store) ReassignPatientRecords(
	ctx context.Context,
	tenantID string,
	fromPatientID string,
	toPatientID string,
	originSourceRecordIDs []string,
	pubGen int64,
) (int64, error) {
	if strings.TrimSpace(tenantID) == "" {
		return 0, store.ErrNoTenant
	}
	fromPatientID = strings.TrimSpace(fromPatientID)
	toPatientID = strings.TrimSpace(toPatientID)
	if fromPatientID == "" || toPatientID == "" {
		return 0, fmt.Errorf("doris unmerge: fromPatientID and toPatientID must be non-empty")
	}
	if fromPatientID == toPatientID {
		return 0, fmt.Errorf("doris unmerge: fromPatientID and toPatientID must differ (%q)", fromPatientID)
	}

	seenOrigins := make(map[string]bool, len(originSourceRecordIDs))
	origins := make([]string, 0, len(originSourceRecordIDs))
	for _, oid := range originSourceRecordIDs {
		if trimmed := strings.TrimSpace(oid); trimmed != "" && !seenOrigins[trimmed] {
			seenOrigins[trimmed] = true
			origins = append(origins, trimmed)
		}
	}
	if len(origins) == 0 {
		return 0, fmt.Errorf("doris unmerge: originSourceRecordIDs must not be empty")
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	rel, err := s.acquireRowLock(ctx, "unmerge:"+tenantID+":"+fromPatientID)
	if err != nil {
		return 0, err
	}
	defer rel()

	effectivePubGen := ComputePublicationGeneration(pubGen, 0, time.Now().UTC())
	var reassignedCount int64

	// Always update in-memory mirror when DirectSQL is inactive (unit tests / hybrid mode).
	if !s.DirectSQL() {
		s.mu.Lock()
		for k, entry := range s.resources {
			if entry.stub.tenantID != tenantID || entry.stub.patientID != fromPatientID || entry.stub.isDeleted {
				continue
			}
			if !seenOrigins[entry.stub.originSourceRecordID] {
				continue
			}
			nextPubGen := ComputePublicationGeneration(effectivePubGen, entry.stub.publicationGeneration, time.Now().UTC())
			entry.stub.patientID = toPatientID
			entry.stub.publicationGeneration = nextPubGen
			if entry.encoded != nil {
				entry.encoded.PatientID = toPatientID
				entry.encoded.PublicationGeneration = nextPubGen
				if entry.encoded.CoreRow != nil {
					setCorePatientIDAndGen(entry.encoded.CoreRow, toPatientID, nextPubGen)
				}
				if entry.encoded.IndexRow != nil {
					entry.encoded.IndexRow.PatientID = toPatientID
					entry.encoded.IndexRow.PublicationGeneration = nextPubGen
				}
				for i := range entry.encoded.Extensions {
					entry.encoded.Extensions[i].PatientID = toPatientID
					entry.encoded.Extensions[i].PublicationGeneration = nextPubGen
				}
				for i := range entry.encoded.Elements {
					entry.encoded.Elements[i].PatientID = toPatientID
					entry.encoded.Elements[i].PublicationGeneration = nextPubGen
				}
				for i := range entry.encoded.PatientIdentifiers {
					entry.encoded.PatientIdentifiers[i].PatientID = toPatientID
					entry.encoded.PatientIdentifiers[i].PublicationGeneration = nextPubGen
				}
				for i := range entry.encoded.ObsComponents {
					entry.encoded.ObsComponents[i].PatientID = toPatientID
					entry.encoded.ObsComponents[i].PublicationGeneration = nextPubGen
				}
			}
			s.resources[k] = entry
			reassignedCount++
		}
		s.mu.Unlock()
		if s.db == nil {
			return reassignedCount, nil
		}
	}

	if s.db == nil {
		return reassignedCount, nil
	}

	var totalSQLMoved int64
	for _, tblName := range AllPatientGroupTableNames() {
		sample, ok := newPatientGroupRow(tblName)
		if !ok {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
		if err != nil {
			return totalSQLMoved, err
		}

		cols := sample.Columns()
		selectCols := formatDorisSelectList(cols, sample.Values())
		patIdx, genIdx, delIdx, statusIdx := -1, -1, -1, -1
		for idx, c := range cols {
			switch c {
			case "patient_id":
				patIdx = idx
			case "publication_generation":
				genIdx = idx
			case "is_deleted":
				delIdx = idx
			case "record_status":
				statusIdx = idx
			}
		}

		var fetched [][]any
		for start := 0; start < len(origins); start += dorisWriteChunkSize {
			chunk := origins[start:min(start+dorisWriteChunkSize, len(origins))]
			ph := make([]string, len(chunk))
			args := make([]any, 0, 2+len(chunk))
			args = append(args, tenantID, fromPatientID)
			for i, oid := range chunk {
				ph[i] = "?"
				args = append(args, oid)
			}
			q := fmt.Sprintf(
				`SELECT %s FROM %s WHERE tenant_id = ? AND patient_id = ? AND is_deleted = FALSE AND origin_source_record_id IN (%s)`,
				selectCols, tblRef, strings.Join(ph, ", "),
			)
			if err := func() error {
				rows, err := s.queryDorisSQL(ctx, q, args...)
				if err != nil {
					return fmt.Errorf("doris unmerge select %s: %w", tblName, err)
				}
				defer rows.Close()
				for rows.Next() {
					r, _ := newPatientGroupRow(tblName)
					if err := r.ScanRow(rows); err != nil {
						return fmt.Errorf("doris unmerge scan %s: %w", tblName, err)
					}
					fetched = append(fetched, r.Values())
				}
				if err := rows.Err(); err != nil {
					return fmt.Errorf("doris unmerge iterate %s: %w", tblName, err)
				}
				return nil
			}(); err != nil {
				return totalSQLMoved, err
			}
		}

		if len(fetched) == 0 {
			continue
		}

		movedRows := make([][]any, 0, len(fetched))
		tombRows := make([][]any, 0, len(fetched))
		for _, vals := range fetched {
			var curGen int64
			if genIdx >= 0 {
				if g, ok := vals[genIdx].(int64); ok {
					curGen = g
				}
			}
			rowPubGen := ComputePublicationGeneration(effectivePubGen, curGen, time.Now().UTC())

			mv := append([]any(nil), vals...)
			if patIdx >= 0 {
				mv[patIdx] = toPatientID
			}
			if genIdx >= 0 {
				mv[genIdx] = rowPubGen
			}
			movedRows = append(movedRows, mv)

			tb := append([]any(nil), vals...)
			if patIdx >= 0 {
				tb[patIdx] = fromPatientID
			}
			if genIdx >= 0 {
				tb[genIdx] = rowPubGen
			}
			if delIdx >= 0 {
				tb[delIdx] = true
			}
			if statusIdx >= 0 {
				tb[statusIdx] = "MERGED_OUT"
			}
			tombRows = append(tombRows, tb)
		}

		if err := s.execChunkedInsertsSQL(ctx, tblRef, cols, movedRows); err != nil {
			return totalSQLMoved, fmt.Errorf("doris unmerge copy %s: %w", tblName, err)
		}
		if err := s.execChunkedInsertsSQL(ctx, tblRef, cols, tombRows); err != nil {
			return totalSQLMoved, fmt.Errorf("doris unmerge tombstone %s: %w", tblName, err)
		}
		totalSQLMoved += int64(len(fetched))
	}

	if totalSQLMoved > 0 {
		return totalSQLMoved, nil
	}
	return reassignedCount, nil
}

func setCorePatientIDAndGen(row CoreRow, patientID string, pubGen int64) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirEncounterRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirConditionRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirObservationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationRequestRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirDiagnosticReportRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirProcedureRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirImmunizationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirDocumentReferenceRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCarePlanRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirServiceRequestRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirAppointmentRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirSpecimenRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationDispenseRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationStatementRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCoverageRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirConsentRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirTaskRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirImagingStudyRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirResearchSubjectRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCommunicationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	}
}
