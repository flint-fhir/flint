package doris

import (
	"context"
	"fmt"
	"strings"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// hydrateRowStubsSQL batch-fetches all needed sidecar rows (fhir_extension,
// fhir_resource_element, fhir_patient_identifier, fhir_observation_component)
// across all stubs in at most one chunked query per needed sidecar table (zero N+1)
// and reconstructs 100% lossless ResourceProto bytes for every active resource.
func (s *Store) hydrateRowStubsSQL(ctx context.Context, tenantID string, stubs []rowStub, extractors map[string]store.IndexExtractorFunc) ([]storedEntry, error) {
	if len(stubs) == 0 {
		return nil, nil
	}
	if extractors == nil {
		extractors = store.DefaultIndexExtractors()
	}

	type verKey struct {
		patientID string
		resType   string
		resID     string
		resVer    int32
	}

	var extIDs, elemIDs, patIDs, obsIDs []string
	seenExt := make(map[string]struct{})
	seenElem := make(map[string]struct{})
	seenPat := make(map[string]struct{})
	seenObs := make(map[string]struct{})

	for _, st := range stubs {
		if st.isDeleted {
			continue
		}
		if st.hasExtensions {
			if _, ok := seenExt[st.resID]; !ok {
				seenExt[st.resID] = struct{}{}
				extIDs = append(extIDs, st.resID)
			}
		}
		if st.indexRow != nil || st.hasOverflowElements {
			if _, ok := seenElem[st.resID]; !ok {
				seenElem[st.resID] = struct{}{}
				elemIDs = append(elemIDs, st.resID)
			}
		}
		if st.hasChildRows && strings.EqualFold(st.resType, "Patient") {
			if _, ok := seenPat[st.resID]; !ok {
				seenPat[st.resID] = struct{}{}
				patIDs = append(patIDs, st.resID)
			}
		}
		if st.hasChildRows && strings.EqualFold(st.resType, "Observation") {
			if _, ok := seenObs[st.resID]; !ok {
				seenObs[st.resID] = struct{}{}
				obsIDs = append(obsIDs, st.resID)
			}
		}
	}

	extsByKey := make(map[verKey][]dorisschema.FhirExtensionRowDoris)
	if len(extIDs) > 0 {
		if err := s.fetchExtensionsBatchSQL(ctx, tenantID, extIDs, func(r dorisschema.FhirExtensionRowDoris) {
			k := verKey{r.PatientID, r.ResType, r.ResID, r.ResVersion}
			extsByKey[k] = append(extsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	elemsByKey := make(map[verKey][]dorisschema.FhirResourceElementRowDoris)
	if len(elemIDs) > 0 {
		if err := s.fetchElementsBatchSQL(ctx, tenantID, elemIDs, func(r dorisschema.FhirResourceElementRowDoris) {
			k := verKey{r.PatientID, r.ResType, r.ResID, r.ResVersion}
			elemsByKey[k] = append(elemsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	patIDsByKey := make(map[verKey][]dorisschema.FhirPatientIdentifierRowDoris)
	if len(patIDs) > 0 {
		if err := s.fetchPatientIdentifiersBatchSQL(ctx, tenantID, patIDs, func(r dorisschema.FhirPatientIdentifierRowDoris) {
			k := verKey{r.PatientID, "Patient", r.ResID, r.ResVersion}
			patIDsByKey[k] = append(patIDsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	obsCompsByKey := make(map[verKey][]dorisschema.FhirObservationComponentRowDoris)
	if len(obsIDs) > 0 {
		if err := s.fetchObservationComponentsBatchSQL(ctx, tenantID, obsIDs, func(r dorisschema.FhirObservationComponentRowDoris) {
			k := verKey{r.PatientID, "Observation", r.ResID, r.ResVersion}
			obsCompsByKey[k] = append(obsCompsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	entries := make([]storedEntry, 0, len(stubs))
	for _, st := range stubs {
		k := verKey{st.patientID, st.resType, st.resID, st.resVersion}
		var protoBytes []byte
		if !st.isDeleted {
			var err error
			protoBytes, err = DecodeResourceFromDoris(
				st.resType,
				st.coreRow,
				st.indexRow,
				obsCompsByKey[k],
				patIDsByKey[k],
				extsByKey[k],
				elemsByKey[k],
			)
			if err != nil {
				return nil, err
			}
		}
		tblName, isCore := ResolveTableForResourceType(st.resType)
		idx := buildSearchIndexesFromStub(st, protoBytes, extractors)
		enc := &EncodedResource{
			TenantID:              st.tenantID,
			ResType:               st.resType,
			ResID:                 st.resID,
			PatientID:             st.patientID,
			FhirPatientRefID:      st.fhirPatientRefID,
			OriginSourceRecordID:  st.originSourceRecordID,
			PublicationGeneration: st.publicationGeneration,
			ResVersion:            st.resVersion,
			LastUpdated:           st.lastUpdated,
			IsDeleted:             st.isDeleted,
			RecordStatus:          st.recordStatus,
			IdempotencyKey:        st.idempotencyKey,
			IsCore:                isCore && st.coreRow != nil,
			TableName:             tblName,
			CoreRow:               st.coreRow,
			IndexRow:              st.indexRow,
			ObsComponents:         obsCompsByKey[k],
			PatientIdentifiers:    patIDsByKey[k],
			Extensions:            extsByKey[k],
			Elements:              elemsByKey[k],
			SearchIndexes:         idx,
			RawProto:              protoBytes,
		}
		entries = append(entries, storedEntry{
			stub:     st,
			encoded:  enc,
			indexes:  idx,
			rawProto: protoBytes,
		})
	}
	return entries, nil
}

func (s *Store) fetchExtensionsBatchSQL(ctx context.Context, tenantID string, resIDs []string, onRow func(dorisschema.FhirExtensionRowDoris)) error {
	tblRef, err := s.tenantTableRef(ctx, tenantID, "fhir_extension")
	if err != nil {
		return err
	}
	var sample dorisschema.FhirExtensionRowDoris
	cols := formatDorisSelectList(sample.Columns(), sample.Values())
	for start := 0; start < len(resIDs); start += dorisWriteChunkSize {
		chunk := resIDs[start:min(start+dorisWriteChunkSize, len(resIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND res_id IN (%s)`, cols, tblRef, ph)
		if err := func() error {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var r dorisschema.FhirExtensionRowDoris
				if err := r.ScanRow(rows); err != nil {
					return err
				}
				onRow(r)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) fetchElementsBatchSQL(ctx context.Context, tenantID string, resIDs []string, onRow func(dorisschema.FhirResourceElementRowDoris)) error {
	tblRef, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
	if err != nil {
		return err
	}
	var sample dorisschema.FhirResourceElementRowDoris
	cols := formatDorisSelectList(sample.Columns(), sample.Values())
	for start := 0; start < len(resIDs); start += dorisWriteChunkSize {
		chunk := resIDs[start:min(start+dorisWriteChunkSize, len(resIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND res_id IN (%s)`, cols, tblRef, ph)
		if err := func() error {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var r dorisschema.FhirResourceElementRowDoris
				if err := r.ScanRow(rows); err != nil {
					return err
				}
				onRow(r)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) fetchPatientIdentifiersBatchSQL(ctx context.Context, tenantID string, resIDs []string, onRow func(dorisschema.FhirPatientIdentifierRowDoris)) error {
	tblRef, err := s.tenantTableRef(ctx, tenantID, "fhir_patient_identifier")
	if err != nil {
		return err
	}
	var sample dorisschema.FhirPatientIdentifierRowDoris
	cols := formatDorisSelectList(sample.Columns(), sample.Values())
	for start := 0; start < len(resIDs); start += dorisWriteChunkSize {
		chunk := resIDs[start:min(start+dorisWriteChunkSize, len(resIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND res_id IN (%s)`, cols, tblRef, ph)
		if err := func() error {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var r dorisschema.FhirPatientIdentifierRowDoris
				if err := r.ScanRow(rows); err != nil {
					return err
				}
				onRow(r)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) fetchObservationComponentsBatchSQL(ctx context.Context, tenantID string, resIDs []string, onRow func(dorisschema.FhirObservationComponentRowDoris)) error {
	tblRef, err := s.tenantTableRef(ctx, tenantID, "fhir_observation_component")
	if err != nil {
		return err
	}
	var sample dorisschema.FhirObservationComponentRowDoris
	cols := formatDorisSelectList(sample.Columns(), sample.Values())
	for start := 0; start < len(resIDs); start += dorisWriteChunkSize {
		chunk := resIDs[start:min(start+dorisWriteChunkSize, len(resIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND res_id IN (%s)`, cols, tblRef, ph)
		if err := func() error {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var r dorisschema.FhirObservationComponentRowDoris
				if err := r.ScanRow(rows); err != nil {
					return err
				}
				onRow(r)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
	}
	return nil
}

func buildInPlaceholders(tenantID string, ids []string) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, 0, 1+len(ids))
	args = append(args, tenantID)
	for i, id := range ids {
		ph[i] = "?"
		args = append(args, id)
	}
	return strings.Join(ph, ", "), args
}

func (s *Store) resolveCanonicalPatientIDForInputSQL(
	ctx context.Context,
	tenantID, resType, resID string,
	protoBytes []byte,
	idx *store.SearchIndexes,
) (canonicalAPID string, fhirPatRefID string, err error) {
	if strings.EqualFold(resType, "Patient") {
		apid := ExtractCanonicalAPID(protoBytes)
		if apid == "" {
			apid = resID
		}
		return apid, resID, nil
	}

	var pm protoreflect.Message
	if len(protoBytes) > 0 {
		if md := fhirutil.AllR4ResourceDescriptors()[resType]; md != nil {
			dyn := dynamicpb.NewMessage(md)
			if uErr := proto.Unmarshal(protoBytes, dyn); uErr == nil {
				pm = dyn.ProtoReflect()
			}
		}
	}
	fhirPatRefID, _ = extractPrimaryRefs(resType, resID, idx, pm)
	if fhirPatRefID == "" {
		return "", "", nil
	}

	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return "", "", err
	}
	q := fmt.Sprintf(
		`SELECT patient_id FROM %s WHERE tenant_id = ? AND res_id = ? AND record_status != 'MERGED_OUT' ORDER BY publication_generation DESC, res_version DESC LIMIT 1`,
		patTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, fhirPatRefID)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = rows.Close() }()
	var apid string
	if rows.Next() {
		if scanErr := rows.Scan(&apid); scanErr != nil {
			return "", "", scanErr
		}
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(apid) != "" {
		return strings.TrimSpace(apid), fhirPatRefID, nil
	}
	return fhirPatRefID, fhirPatRefID, nil
}

// resolvePatientCompartmentBucketSQL resolves BOTH the canonical Azra patient_id
// and the FHIR Patient.id for any Patient/$everything or compartment query.
func (s *Store) resolvePatientCompartmentBucketSQL(ctx context.Context, tenantID, patIDOrAPID string) (bucketPatientID, fhirPatientID string, patEntry *storedEntry, err error) {
	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return "", "", nil, err
	}
	stubs, err := s.scanRowStubsFromTableSQL(
		ctx, tenantID, patTbl, "Patient",
		"tenant_id = ? AND (res_id = ? OR patient_id = ?) AND record_status != 'MERGED_OUT'",
		[]any{tenantID, patIDOrAPID, patIDOrAPID},
		"ORDER BY publication_generation DESC, res_version DESC LIMIT 1",
	)
	if err != nil {
		return "", "", nil, err
	}
	if len(stubs) == 0 {
		return "", "", nil, store.ErrNotFound
	}
	st := stubs[0]
	if st.isDeleted {
		return st.patientID, st.resID, nil, store.ErrResourceDeleted
	}
	entries, err := s.hydrateRowStubsSQL(ctx, tenantID, []rowStub{st}, store.DefaultIndexExtractors())
	if err != nil {
		return "", "", nil, err
	}
	if len(entries) == 0 {
		return "", "", nil, store.ErrNotFound
	}
	e := entries[0]
	return st.patientID, st.resID, &e, nil
}
