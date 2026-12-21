package doris

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

const dorisWriteChunkSize = 200

type rowStub struct {
	resType               string
	resID                 string
	tenantID              string
	patientID             string
	fhirPatientRefID      string
	resVersion            int32
	isDeleted             bool
	recordStatus          string
	originSourceRecordID  string
	publicationGeneration int64
	lastUpdated           time.Time
	idempotencyKey        string
	hasExtensions         bool
	hasOverflowElements   bool
	hasChildRows          bool
	encounterID           string
	codeSystem            string
	code                  string
	effectiveStart        *time.Time
	effectiveEnd          *time.Time
	valueQuantity         *float64
	valueUnitSys          string
	valueUnitCode         string
	stringTokens          []string
	codeTokens            []string
	referenceTokens       []string
	uriTokens             []string

	coreRow  CoreRow
	indexRow *dorisschema.FhirResourceIndexRowDoris
}

func rowStubFromCore(resType string, coreRow CoreRow) rowStub {
	meta := extractCoreRowMetadata(coreRow)
	return rowStub{
		resType:               resType,
		resID:                 meta.ResID,
		tenantID:              meta.TenantID,
		patientID:             meta.PatientID,
		fhirPatientRefID:      meta.FhirPatientRefID,
		resVersion:            meta.ResVersion,
		isDeleted:             meta.IsDeleted,
		recordStatus:          meta.RecordStatus,
		originSourceRecordID:  meta.OriginSourceRecordID,
		publicationGeneration: meta.PublicationGeneration,
		lastUpdated:           meta.LastUpdated,
		idempotencyKey:        meta.IdempotencyKey,
		hasExtensions:         meta.HasExtensions,
		hasOverflowElements:   meta.HasOverflowElements,
		hasChildRows:          meta.HasChildRows,
		encounterID:           meta.EncounterID,
		codeSystem:            meta.CodeSystem,
		code:                  meta.Code,
		effectiveStart:        meta.EffectiveStart,
		effectiveEnd:          meta.EffectiveEnd,
		valueQuantity:         meta.ValueQuantity,
		valueUnitSys:          meta.ValueUnitSys,
		valueUnitCode:         meta.ValueUnitCode,
		stringTokens:          meta.StringTokens,
		codeTokens:            meta.CodeTokens,
		referenceTokens:       meta.ReferenceTokens,
		uriTokens:             meta.URITokens,
		coreRow:               coreRow,
	}
}

func rowStubFromIndex(idxRow *dorisschema.FhirResourceIndexRowDoris) rowStub {
	stub := rowStub{
		resType:               idxRow.ResType,
		resID:                 idxRow.ResID,
		tenantID:              idxRow.TenantID,
		patientID:             idxRow.PatientID,
		fhirPatientRefID:      idxRow.FhirPatientRefID,
		resVersion:            idxRow.ResVersion,
		isDeleted:             idxRow.IsDeleted,
		recordStatus:          idxRow.RecordStatus,
		originSourceRecordID:  idxRow.OriginSourceRecordID,
		publicationGeneration: idxRow.PublicationGeneration,
		lastUpdated:           idxRow.LastUpdated,
		hasExtensions:         idxRow.HasExtensions,
		hasOverflowElements:   true,
		effectiveStart:        idxRow.PrimaryDateLow,
		effectiveEnd:          idxRow.PrimaryDateHigh,
		valueQuantity:         idxRow.PrimaryQuantity,
		stringTokens:          []string(idxRow.StringTokens),
		codeTokens:            []string(idxRow.CodeTokens),
		referenceTokens:       []string(idxRow.ReferenceTokens),
		uriTokens:             []string(idxRow.URITokens),
		indexRow:              idxRow,
	}
	if idxRow.IdempotencyKey != nil {
		stub.idempotencyKey = *idxRow.IdempotencyKey
	}
	if idxRow.EncounterID != nil {
		stub.encounterID = *idxRow.EncounterID
	}
	if idxRow.PrimaryCodeSys != nil {
		stub.codeSystem = *idxRow.PrimaryCodeSys
	}
	if idxRow.PrimaryCode != nil {
		stub.code = *idxRow.PrimaryCode
	}
	if idxRow.PrimaryUnitSys != nil {
		stub.valueUnitSys = *idxRow.PrimaryUnitSys
	}
	if idxRow.PrimaryUnitCode != nil {
		stub.valueUnitCode = *idxRow.PrimaryUnitCode
	}
	return stub
}

func stubFromEncodedResource(enc *EncodedResource) rowStub {
	if enc == nil {
		return rowStub{}
	}
	if enc.CoreRow != nil {
		return rowStubFromCore(enc.ResType, enc.CoreRow)
	}
	if enc.IndexRow != nil {
		return rowStubFromIndex(enc.IndexRow)
	}
	return rowStub{
		resType:               enc.ResType,
		resID:                 enc.ResID,
		tenantID:              enc.TenantID,
		patientID:             enc.PatientID,
		fhirPatientRefID:      enc.FhirPatientRefID,
		resVersion:            enc.ResVersion,
		isDeleted:             enc.IsDeleted,
		recordStatus:          enc.RecordStatus,
		originSourceRecordID:  enc.OriginSourceRecordID,
		publicationGeneration: enc.PublicationGeneration,
		lastUpdated:           enc.LastUpdated,
		idempotencyKey:        enc.IdempotencyKey,
	}
}

func buildSearchIndexesFromStub(stub rowStub, protoBytes []byte, extractors map[string]store.IndexExtractorFunc) *store.SearchIndexes {
	idx := &store.SearchIndexes{}
	if len(protoBytes) > 0 && extractors != nil {
		if ext := extractors[stub.resType]; ext != nil {
			if computed, err := ext(stub.tenantID, stub.resID, protoBytes); err == nil && computed != nil {
				idx = computed
			}
		}
	}
	synth := &store.SearchIndexes{
		Strings:    make([]store.SpidxString, 0, len(stub.stringTokens)),
		Tokens:     make([]store.SpidxToken, 0, len(stub.codeTokens)),
		References: make([]store.SpidxReference, 0, len(stub.referenceTokens)),
		URIs:       make([]store.SpidxURI, 0, len(stub.uriTokens)),
	}
	for _, tok := range stub.stringTokens {
		if spName, val, ok := strings.Cut(tok, "="); ok && val != "" {
			synth.Strings = append(synth.Strings, store.SpidxString{SpName: spName, SpValue: val})
		}
	}
	for _, tok := range stub.codeTokens {
		if spName, rest, ok := strings.Cut(tok, "="); ok {
			sys, code, hasPipe := strings.Cut(rest, "|")
			if hasPipe {
				synth.Tokens = append(synth.Tokens, store.SpidxToken{SpName: spName, SpSystem: sys, SpValue: code})
			}
		}
	}
	for _, tok := range stub.referenceTokens {
		if spName, ref, ok := strings.Cut(tok, "="); ok {
			tType, tID, hasSlash := strings.Cut(ref, "/")
			if hasSlash {
				synth.References = append(synth.References, store.SpidxReference{SpName: spName, TargetType: tType, TargetID: tID})
			} else {
				synth.References = append(synth.References, store.SpidxReference{SpName: spName, TargetID: ref})
			}
		}
	}
	for _, tok := range stub.uriTokens {
		if spName, uriVal, ok := strings.Cut(tok, "="); ok && uriVal != "" {
			synth.URIs = append(synth.URIs, store.SpidxURI{SpName: spName, SpValue: uriVal})
		}
	}
	if stub.effectiveStart != nil || stub.effectiveEnd != nil {
		low := time.Time{}
		high := time.Time{}
		if stub.effectiveStart != nil {
			low = *stub.effectiveStart
		}
		if stub.effectiveEnd != nil {
			high = *stub.effectiveEnd
		}
		synth.Dates = append(synth.Dates, store.SpidxDate{SpName: "date", SpLow: low, SpHigh: high})
	}
	if stub.valueQuantity != nil {
		synth.Quantities = append(synth.Quantities, store.SpidxQuantity{
			SpName:   "value-quantity",
			SpValue:  *stub.valueQuantity,
			SpSystem: stub.valueUnitSys,
			SpCode:   stub.valueUnitCode,
		})
	}
	mergeSearchIndexes(idx, synth)
	return idx
}

func (s *Store) scanRowStubsFromTableSQL(ctx context.Context, tenantID, tableRef, resTypeOverride, whereClause string, args []any, orderLimit string) ([]rowStub, error) {
	spec, isCore := LookupCoreTable(resTypeOverride)
	var sample CoreRow
	if isCore {
		sample = spec.NewRow()
	} else {
		sample = &dorisschema.FhirResourceIndexRowDoris{}
	}
	cols := formatDorisSelectList(sample.Columns(), sample.Values())
	q := fmt.Sprintf("SELECT %s FROM %s WHERE %s", cols, tableRef, whereClause)
	if orderLimit != "" {
		q += " " + orderLimit
	}
	rows, err := s.queryDorisSQL(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []rowStub
	for rows.Next() {
		if isCore {
			cr := spec.NewRow()
			if err := cr.ScanRow(rows); err != nil {
				return nil, err
			}
			out = append(out, rowStubFromCore(spec.ResType, cr))
		} else {
			var ir dorisschema.FhirResourceIndexRowDoris
			if err := ir.ScanRow(rows); err != nil {
				return nil, err
			}
			out = append(out, rowStubFromIndex(&ir))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) readCurrentRowStubSQL(ctx context.Context, tenantID, resType, resID string) (*rowStub, error) {
	tblName, isCore := ResolveTableForResourceType(resType)
	tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
	if err != nil {
		return nil, err
	}
	where := "tenant_id = ? AND res_id = ? AND record_status != 'MERGED_OUT'"
	args := []any{tenantID, resID}
	if !isCore {
		where = "tenant_id = ? AND res_type = ? AND res_id = ? AND record_status != 'MERGED_OUT'"
		args = []any{tenantID, resType, resID}
	}
	stubs, err := s.scanRowStubsFromTableSQL(
		ctx, tenantID, tblRef, resType, where, args,
		"ORDER BY publication_generation DESC, res_version DESC LIMIT 1",
	)
	if err != nil {
		return nil, err
	}
	if len(stubs) == 0 {
		return nil, store.ErrNotFound
	}
	return &stubs[0], nil
}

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
		resType string
		resID   string
		resVer  int32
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
			k := verKey{r.ResType, r.ResID, r.ResVersion}
			extsByKey[k] = append(extsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	elemsByKey := make(map[verKey][]dorisschema.FhirResourceElementRowDoris)
	if len(elemIDs) > 0 {
		if err := s.fetchElementsBatchSQL(ctx, tenantID, elemIDs, func(r dorisschema.FhirResourceElementRowDoris) {
			k := verKey{r.ResType, r.ResID, r.ResVersion}
			elemsByKey[k] = append(elemsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	patIDsByKey := make(map[verKey][]dorisschema.FhirPatientIdentifierRowDoris)
	if len(patIDs) > 0 {
		if err := s.fetchPatientIdentifiersBatchSQL(ctx, tenantID, patIDs, func(r dorisschema.FhirPatientIdentifierRowDoris) {
			k := verKey{"Patient", r.ResID, r.ResVersion}
			patIDsByKey[k] = append(patIDsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	obsCompsByKey := make(map[verKey][]dorisschema.FhirObservationComponentRowDoris)
	if len(obsIDs) > 0 {
		if err := s.fetchObservationComponentsBatchSQL(ctx, tenantID, obsIDs, func(r dorisschema.FhirObservationComponentRowDoris) {
			k := verKey{"Observation", r.ResID, r.ResVersion}
			obsCompsByKey[k] = append(obsCompsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	entries := make([]storedEntry, 0, len(stubs))
	for _, st := range stubs {
		k := verKey{st.resType, st.resID, st.resVersion}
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
) (canonicalAPID string, fhirPatRefID string) {
	if strings.EqualFold(resType, "Patient") {
		apid := ExtractCanonicalAPID(protoBytes)
		if apid == "" {
			apid = resID
		}
		return apid, resID
	}

	var pm protoreflect.Message
	if len(protoBytes) > 0 {
		if md := fhirutil.AllR4ResourceDescriptors()[resType]; md != nil {
			dyn := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(protoBytes, dyn); err == nil {
				pm = dyn.ProtoReflect()
			}
		}
	}
	fhirPatRefID, _ = extractPrimaryRefs(resType, resID, idx, pm)
	if fhirPatRefID == "" {
		return "", ""
	}

	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return fhirPatRefID, fhirPatRefID
	}
	q := fmt.Sprintf(
		`SELECT patient_id FROM %s WHERE tenant_id = ? AND res_id = ? AND record_status != 'MERGED_OUT' ORDER BY publication_generation DESC, res_version DESC LIMIT 1`,
		patTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, fhirPatRefID)
	if err != nil {
		return fhirPatRefID, fhirPatRefID
	}
	defer func() { _ = rows.Close() }()
	var apid string
	if rows.Next() {
		if err := rows.Scan(&apid); err != nil {
			return fhirPatRefID, fhirPatRefID
		}
	}
	if err := rows.Err(); err == nil && strings.TrimSpace(apid) != "" {
		return strings.TrimSpace(apid), fhirPatRefID
	}
	return fhirPatRefID, fhirPatRefID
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

func (s *Store) archiveCoreStubToElementsSQL(ctx context.Context, tenantID string, prevStub rowStub, pubGen int64) error {
	if prevStub.isDeleted || prevStub.coreRow == nil || prevStub.resVersion <= 0 {
		return nil
	}
	var prevComps []dorisschema.FhirObservationComponentRowDoris
	var prevPatIDs []dorisschema.FhirPatientIdentifierRowDoris
	if prevStub.hasChildRows && strings.EqualFold(prevStub.resType, "Patient") {
		if err := s.fetchPatientIdentifiersBatchSQL(ctx, tenantID, []string{prevStub.resID}, func(r dorisschema.FhirPatientIdentifierRowDoris) {
			if r.ResVersion == prevStub.resVersion {
				prevPatIDs = append(prevPatIDs, r)
			}
		}); err != nil {
			return err
		}
	}
	if prevStub.hasChildRows && strings.EqualFold(prevStub.resType, "Observation") {
		if err := s.fetchObservationComponentsBatchSQL(ctx, tenantID, []string{prevStub.resID}, func(r dorisschema.FhirObservationComponentRowDoris) {
			if r.ResVersion == prevStub.resVersion {
				prevComps = append(prevComps, r)
			}
		}); err != nil {
			return err
		}
	}
	archElems, err := EncodeCoreRowForHistoryArchive(prevStub.resType, prevStub.coreRow, prevComps, prevPatIDs, pubGen)
	if err != nil || len(archElems) == 0 {
		return err
	}
	elemTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
	if err != nil {
		return err
	}
	var cols []string
	rows := make([][]any, 0, len(archElems))
	for _, el := range archElems {
		el.ResVersion = prevStub.resVersion
		if len(cols) == 0 {
			cols = el.Columns()
		}
		rows = append(rows, el.Values())
	}
	return s.execChunkedInsertsSQL(ctx, elemTbl, cols, rows)
}

func (s *Store) execTableRowsSQL(ctx context.Context, tableRef string, cols []string, rows [][]any, asyncAudit bool) error {
	if len(rows) == 0 || len(cols) == 0 {
		return nil
	}
	if s.streamLoadInitErr != nil {
		return s.streamLoadInitErr
	}
	if s.streamLoader != nil {
		if dbName, tblName, ok := parseTableRef(tableRef, s.database); ok {
			var mode streamLoadMode
			switch {
			case asyncAudit:
				if s.groupCommit != GroupCommitOff {
					mode = streamLoadModeGroupCommitAsync
				} else {
					mode = streamLoadModeLabeled
				}
			case len(rows) < s.streamLoader.batchThreshold && s.groupCommit != GroupCommitOff:
				if s.groupCommit == GroupCommitAsync {
					mode = streamLoadModeGroupCommitAsync
				} else {
					mode = streamLoadModeGroupCommitSync
				}
			default:
				mode = streamLoadModeLabeled
			}
			s.recordSQL(fmt.Sprintf("STREAM LOAD %s (%s) [%d rows, mode=%s]", tableRef, formatDorisIdentList(cols), len(rows), mode))
			return s.streamLoader.load(ctx, dbName, tblName, cols, rows, mode, s.writeMaxAttempts, s.writeRetryBaseDelay)
		}
	}
	for start := 0; start < len(rows); start += dorisWriteChunkSize {
		chunk := rows[start:min(start+dorisWriteChunkSize, len(rows))]
		stmt, args := buildDorisMultiRowInsertSQL(tableRef, cols, chunk)
		if stmt == "" {
			continue
		}
		if err := s.execDorisSQL(ctx, stmt, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) execChunkedInsertsSQL(ctx context.Context, tableRef string, cols []string, rows [][]any) error {
	return s.execTableRowsSQL(ctx, tableRef, cols, rows, false)
}

func runFlushTasks(ctx context.Context, tasks []func(context.Context) error) error {
	switch len(tasks) {
	case 0:
		return nil
	case 1:
		return tasks[0](ctx)
	default:
		g, gCtx := errgroup.WithContext(ctx)
		for _, fn := range tasks {
			task := fn
			g.Go(func() error {
				return task(gCtx)
			})
		}
		return g.Wait()
	}
}

// flushEncodedBatchSQL writes encoded zero-blob resources (core tables or fhir_resource_index,
// fhir_patient_identifier, fhir_observation_component, fhir_extension, fhir_resource_element,
// and metadata-only fhir_resource_history) in three stages of chunked multi-row INSERTs:
// Stage 1: version-scoped sidecar tables (in parallel),
// Stage 2: primary core and rare-index tables (in parallel, after sidecars),
// Stage 3: metadata history table (after primary tables commit).
func (s *Store) flushEncodedBatchSQL(ctx context.Context, tenantID string, encoded []*EncodedResource) error {
	if len(encoded) == 0 {
		return nil
	}

	coreByTbl := make(map[string][]CoreRow)
	var coreOrder []string
	var indexRows [][]any
	var indexCols []string
	var patIDRows [][]any
	var patIDCols []string
	var obsCompRows [][]any
	var obsCompCols []string
	var extRows [][]any
	var extCols []string
	var elemRows [][]any
	var elemCols []string
	var histRows [][]any
	var histCols []string

	for _, e := range encoded {
		if e.CoreRow != nil {
			tbl := e.TableName
			if _, seen := coreByTbl[tbl]; !seen {
				coreOrder = append(coreOrder, tbl)
			}
			coreByTbl[tbl] = append(coreByTbl[tbl], e.CoreRow)
		} else if e.IndexRow != nil {
			if len(indexCols) == 0 {
				indexCols = e.IndexRow.Columns()
			}
			indexRows = append(indexRows, e.IndexRow.Values())
		}
		for i := range e.PatientIdentifiers {
			if len(patIDCols) == 0 {
				patIDCols = e.PatientIdentifiers[i].Columns()
			}
			patIDRows = append(patIDRows, e.PatientIdentifiers[i].Values())
		}
		for i := range e.ObsComponents {
			if len(obsCompCols) == 0 {
				obsCompCols = e.ObsComponents[i].Columns()
			}
			obsCompRows = append(obsCompRows, e.ObsComponents[i].Values())
		}
		for i := range e.Extensions {
			if len(extCols) == 0 {
				extCols = e.Extensions[i].Columns()
			}
			extRows = append(extRows, e.Extensions[i].Values())
		}
		for i := range e.Elements {
			if len(elemCols) == 0 {
				elemCols = e.Elements[i].Columns()
			}
			elemRows = append(elemRows, e.Elements[i].Values())
		}
		if len(histCols) == 0 {
			histCols = e.HistoryRow.Columns()
		}
		histRows = append(histRows, e.HistoryRow.Values())
	}

	// Stage 1: Write version-scoped sidecar rows FIRST (in parallel across independent tables)
	// so readers hydrating via curStub.resVersion never observe a new version on the primary
	// core/index table with missing sidecars.
	var sidecarTasks []func(context.Context) error
	addStageTask := func(dst *[]func(context.Context) error, baseTbl string, cols []string, rows [][]any) error {
		if len(rows) == 0 {
			return nil
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, baseTbl)
		if err != nil {
			return err
		}
		*dst = append(*dst, func(taskCtx context.Context) error {
			if err := s.execChunkedInsertsSQL(taskCtx, tblRef, cols, rows); err != nil {
				return fmt.Errorf("doris upsert %s: %w", baseTbl, err)
			}
			return nil
		})
		return nil
	}

	if err := addStageTask(&sidecarTasks, "fhir_patient_identifier", patIDCols, patIDRows); err != nil {
		return err
	}
	if err := addStageTask(&sidecarTasks, "fhir_observation_component", obsCompCols, obsCompRows); err != nil {
		return err
	}
	if err := addStageTask(&sidecarTasks, "fhir_extension", extCols, extRows); err != nil {
		return err
	}
	if err := addStageTask(&sidecarTasks, "fhir_resource_element", elemCols, elemRows); err != nil {
		return err
	}
	if err := runFlushTasks(ctx, sidecarTasks); err != nil {
		return err
	}

	// Stage 2: Write primary core and rare-index tables in parallel after sidecars commit.
	sort.Strings(coreOrder)
	var primaryTasks []func(context.Context) error
	for _, tblName := range coreOrder {
		cRows := coreByTbl[tblName]
		cols := cRows[0].Columns()
		vals := make([][]any, 0, len(cRows))
		for _, cr := range cRows {
			vals = append(vals, cr.Values())
		}
		if err := addStageTask(&primaryTasks, tblName, cols, vals); err != nil {
			return err
		}
	}
	if err := addStageTask(&primaryTasks, "fhir_resource_index", indexCols, indexRows); err != nil {
		return err
	}
	if err := runFlushTasks(ctx, primaryTasks); err != nil {
		return err
	}

	// Stage 3: Write metadata-only history after primary commit succeeds.
	var historyTasks []func(context.Context) error
	if err := addStageTask(&historyTasks, "fhir_resource_history", histCols, histRows); err != nil {
		return err
	}
	return runFlushTasks(ctx, historyTasks)
}

// persistPatientAPIDTombstoneSQL tombstones the old (prevPatientID, resID) MoW row
// when a Patient's canonical urn:azra:apid changes on update, setting record_status='MERGED_OUT'.
func (s *Store) persistPatientAPIDTombstoneSQL(ctx context.Context, tenantID, prevPatientID, resID, prevOrigin string, newVer int32, now time.Time, pubGen int64) error {
	if prevPatientID == "" {
		return nil
	}
	tomb, err := EncodeResourceToDoris(
		store.ResourceInput{
			TenantID:             tenantID,
			ResType:              "Patient",
			ResID:                resID,
			OriginSourceRecordID: prevOrigin,
		},
		int(newVer),
		now,
		true,
		"MERGED_OUT",
		prevPatientID,
		prevOrigin,
		pubGen,
	)
	if err != nil || tomb.CoreRow == nil {
		return err
	}
	tblRef, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return err
	}
	return s.execChunkedInsertsSQL(ctx, tblRef, tomb.CoreRow.Columns(), [][]any{tomb.CoreRow.Values()})
}

// reconstructHistoricalVersionSQL reconstructs a specific historical version from
// fhir_resource_history metadata + version-scoped fhir_resource_element + fhir_extension
// (+ hot child rows for active versions), with zero blobs.
func (s *Store) reconstructHistoricalVersionSQL(
	ctx context.Context,
	tenantID, resType, resID string,
	version int32,
	isDeleted bool,
	lastUpdated time.Time,
) (store.ResourceRecord, error) {
	rec := store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  int(version),
		LastUpdated: lastUpdated,
		IsDeleted:   isDeleted,
	}
	if isDeleted {
		return rec, nil
	}

	// Fast path: if version matches the current active core/index row, hydrate directly.
	curStub, err := s.readCurrentRowStubSQL(ctx, tenantID, resType, resID)
	if err == nil && curStub != nil && curStub.resVersion == version && !curStub.isDeleted {
		entries, hErr := s.hydrateRowStubsSQL(ctx, tenantID, []rowStub{*curStub}, store.DefaultIndexExtractors())
		if hErr != nil {
			return rec, hErr
		}
		if len(entries) > 0 {
			rec.ResourceProto = entries[0].rawProto
			return rec, nil
		}
	}

	// Historical path: reconstruct purely from version-scoped fhir_resource_element + fhir_extension.
	var exts []dorisschema.FhirExtensionRowDoris
	if err := s.fetchExtensionsBatchSQL(ctx, tenantID, []string{resID}, func(r dorisschema.FhirExtensionRowDoris) {
		if r.ResType == resType && r.ResVersion == version {
			exts = append(exts, r)
		}
	}); err != nil {
		return rec, err
	}
	var elems []dorisschema.FhirResourceElementRowDoris
	if err := s.fetchElementsBatchSQL(ctx, tenantID, []string{resID}, func(r dorisschema.FhirResourceElementRowDoris) {
		if r.ResType == resType && r.ResVersion == version {
			elems = append(elems, r)
		}
	}); err != nil {
		return rec, err
	}

	idxStub := &dorisschema.FhirResourceIndexRowDoris{
		ResType: resType,
		ResID:   resID,
	}
	protoBytes, err := DecodeResourceFromDoris(resType, nil, idxStub, nil, nil, exts, elems)
	if err != nil {
		return rec, err
	}
	rec.ResourceProto = protoBytes
	return rec, nil
}
