package doris

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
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
