package doris

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

var _ store.PatientReassigner = (*Store)(nil)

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

func (s *Store) lockTenantPatientPair(tenantID, a, b string) func() {
	idxA := s.stripeIndex(tenantID, "patient:"+a)
	idxB := s.stripeIndex(tenantID, "patient:"+b)
	if idxA == idxB {
		s.stripes[idxA].Lock()
		return s.stripes[idxA].Unlock
	}
	if idxA > idxB {
		idxA, idxB = idxB, idxA
	}
	s.stripes[idxA].Lock()
	s.stripes[idxB].Lock()
	return func() {
		s.stripes[idxB].Unlock()
		s.stripes[idxA].Unlock()
	}
}

// ReassignPatientRecords performs an atomic, lossless patient compartment merge
// (when OriginSourceRecordIDs is empty) or selective unmerge (when non-empty)
// across all 30 Apache Doris azra_patient_group tables.
//
// Writes are staged in strict order matching flushEncodedBatchSQL:
//  1. Sidecars (fhir_patient_identifier, fhir_observation_component, fhir_extension, fhir_resource_element) copied to ToPatientID
//  2. Primary tables (24 patient-scoped core tables + fhir_resource_index) copied to ToPatientID
//  3. fhir_resource_history (all history versions for moved resources excluding MERGED_OUT, including deleted versions) copied to ToPatientID
//  4. Tombstones (is_deleted=true, record_status='MERGED_OUT' where applicable) on FromPatientID across moved rows.
func (s *Store) ReassignPatientRecords(ctx context.Context, params store.PatientReassignParams) (store.PatientReassignResult, error) {
	tenantID := strings.TrimSpace(params.TenantID)
	if tenantID == "" {
		return store.PatientReassignResult{}, store.ErrNoTenant
	}
	fromPatientID := strings.TrimSpace(params.FromPatientID)
	toPatientID := strings.TrimSpace(params.ToPatientID)
	if fromPatientID == "" || toPatientID == "" {
		return store.PatientReassignResult{}, fmt.Errorf("doris reassign: fromPatientID and toPatientID must be non-empty")
	}
	if fromPatientID == toPatientID {
		return store.PatientReassignResult{}, fmt.Errorf("doris reassign: fromPatientID and toPatientID must differ (%q)", fromPatientID)
	}

	seenOrigins := make(map[string]bool, len(params.OriginSourceRecordIDs))
	origins := make([]string, 0, len(params.OriginSourceRecordIDs))
	for _, oid := range params.OriginSourceRecordIDs {
		if trimmed := strings.TrimSpace(oid); trimmed != "" && !seenOrigins[trimmed] {
			seenOrigins[trimmed] = true
			origins = append(origins, trimmed)
		}
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()

	unlockPair := s.lockTenantPatientPair(tenantID, fromPatientID, toPatientID)
	defer unlockPair()

	pair := []string{fromPatientID, toPatientID}
	sort.Strings(pair)
	rel0, err := s.acquireRowLock(ctx, "reassign:"+tenantID+":"+pair[0])
	if err != nil {
		return store.PatientReassignResult{}, err
	}
	defer rel0()
	rel1, err := s.acquireRowLock(ctx, "reassign:"+tenantID+":"+pair[1])
	if err != nil {
		return store.PatientReassignResult{}, err
	}
	defer rel1()

	effectivePubGen := ComputePublicationGeneration(params.PublicationGeneration, 0, time.Now().UTC())
	var inMemResult store.PatientReassignResult

	// Always update in-memory mirror when DirectSQL is inactive (unit tests / hybrid mode).
	if !s.DirectSQL() {
		s.mu.Lock()
		for k, entry := range s.resources {
			if entry.stub.tenantID != tenantID || entry.stub.patientID != fromPatientID || entry.stub.isDeleted || entry.stub.recordStatus == "MERGED_OUT" {
				continue
			}
			if len(origins) > 0 && !seenOrigins[entry.stub.originSourceRecordID] {
				continue
			}

			nextPubGen := ComputePublicationGeneration(effectivePubGen, entry.stub.publicationGeneration, time.Now().UTC())
			isPatient := strings.EqualFold(entry.stub.resType, "Patient")
			isRare := entry.encoded != nil && entry.encoded.IndexRow != nil

			entry.stub.patientID = toPatientID
			entry.stub.publicationGeneration = nextPubGen
			if isPatient || isRare {
				entry.stub.codeTokens = rewriteAPIDCodeTokens(entry.stub.codeTokens, fromPatientID, toPatientID, isPatient)
			}
			if entry.indexes != nil {
				entry.indexes = rewriteSearchIndexesAPID(entry.indexes, fromPatientID, toPatientID)
			}
			if len(entry.rawProto) > 0 {
				entry.rawProto = rewriteProtoAPID(entry.stub.resType, entry.rawProto, fromPatientID, toPatientID)
			}

			var rowCount int64 = 1 // primary row
			if entry.encoded != nil {
				entry.encoded.PatientID = toPatientID
				entry.encoded.PublicationGeneration = nextPubGen
				entry.encoded.HistoryRow.PatientID = toPatientID
				entry.encoded.HistoryRow.PublicationGeneration = nextPubGen
				if entry.encoded.CoreRow != nil {
					setCorePatientIDAndGen(entry.encoded.CoreRow, toPatientID, nextPubGen)
					if patRow, ok := entry.encoded.CoreRow.(*dorisschema.FhirPatientRowDoris); ok {
						rewritePatientCoreRowAPID(patRow, fromPatientID, toPatientID)
					}
				}
				if entry.encoded.IndexRow != nil {
					entry.encoded.IndexRow.PatientID = toPatientID
					entry.encoded.IndexRow.PublicationGeneration = nextPubGen
					entry.encoded.IndexRow.CodeTokens = dorisschema.DorisStringArray(
						rewriteAPIDCodeTokens([]string(entry.encoded.IndexRow.CodeTokens), fromPatientID, toPatientID, false),
					)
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
					if entry.encoded.PatientIdentifiers[i].System != nil &&
						*entry.encoded.PatientIdentifiers[i].System == AzraAPIDSystem &&
						entry.encoded.PatientIdentifiers[i].Value != nil &&
						*entry.encoded.PatientIdentifiers[i].Value == fromPatientID {
						toVal := toPatientID
						entry.encoded.PatientIdentifiers[i].Value = &toVal
					}
				}
				for i := range entry.encoded.ObsComponents {
					entry.encoded.ObsComponents[i].PatientID = toPatientID
					entry.encoded.ObsComponents[i].PublicationGeneration = nextPubGen
				}
				entry.encoded.SearchIndexes = entry.indexes
				rowCount += int64(len(entry.encoded.Extensions) + len(entry.encoded.Elements) + len(entry.encoded.PatientIdentifiers) + len(entry.encoded.ObsComponents))
			}

			if histSlice := s.history[k]; len(histSlice) > 0 {
				for hi := range histSlice {
					if !histSlice[hi].IsDeleted && len(histSlice[hi].ResourceProto) > 0 {
						histSlice[hi].ResourceProto = rewriteProtoAPID(entry.stub.resType, histSlice[hi].ResourceProto, fromPatientID, toPatientID)
					}
				}
				s.history[k] = histSlice
				rowCount += int64(len(histSlice))
			} else if entry.encoded != nil && entry.encoded.HistoryRow.ResID != "" {
				rowCount++
			}

			s.resources[k] = entry
			inMemResult.MovedResources++
			inMemResult.MovedRows += rowCount
		}
		s.mu.Unlock()
		if s.db == nil {
			return inMemResult, nil
		}
	}

	if s.db == nil {
		return inMemResult, nil
	}

	sqlRes, err := s.reassignPatientRecordsSQL(ctx, tenantID, fromPatientID, toPatientID, origins, effectivePubGen)
	if err != nil {
		return store.PatientReassignResult{}, err
	}
	if sqlRes.MovedRows > 0 || sqlRes.MovedResources > 0 {
		return sqlRes, nil
	}
	return inMemResult, nil
}

type stagedTableWrites struct {
	tableName string
	tableRef  string
	cols      []string
	movedRows [][]any
	tombRows  [][]any
}

func (s *Store) reassignPatientRecordsSQL(
	ctx context.Context,
	tenantID, fromPatientID, toPatientID string,
	origins []string,
	effectivePubGen int64,
) (store.PatientReassignResult, error) {
	primaryTables := append(PatientScopedCoreTableNames(), "fhir_resource_index")
	sidecarTables := []string{
		"fhir_patient_identifier",
		"fhir_observation_component",
		"fhir_extension",
		"fhir_resource_element",
	}

	movedResSet := make(map[string]bool)
	movedResIDs := make(map[string]bool)
	var primaryWrites []*stagedTableWrites

	// Step A: Select active rows from all 24 patient-scoped core tables + fhir_resource_index.
	for _, tblName := range primaryTables {
		sample, ok := newPatientGroupRow(tblName)
		if !ok {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
		if err != nil {
			return store.PatientReassignResult{}, err
		}

		cols := sample.Columns()
		selectCols := formatDorisSelectList(cols, sample.Values())
		patIdx, genIdx, delIdx, statusIdx := findReassignColIndices(cols)

		scannedRows, err := s.queryPatientGroupRowsSQL(
			ctx, tblName, tblRef, selectCols, tenantID, fromPatientID, origins, false, nil,
		)
		if err != nil {
			return store.PatientReassignResult{}, err
		}
		if len(scannedRows) == 0 {
			continue
		}

		st := &stagedTableWrites{
			tableName: tblName,
			tableRef:  tblRef,
			cols:      cols,
			movedRows: make([][]any, 0, len(scannedRows)),
			tombRows:  make([][]any, 0, len(scannedRows)),
		}
		now := time.Now().UTC()
		for _, r := range scannedRows {
			rt, rid := extractRowTypeAndID(tblName, r)
			if rt != "" && rid != "" {
				movedResSet[rt+"|"+rid] = true
				movedResIDs[rid] = true
			}

			curGen := extractRowPubGen(r)
			rowPubGen := ComputePublicationGeneration(effectivePubGen, curGen, now)

			tb := append([]any(nil), r.Values()...)
			applyTombstoneValues(tb, fromPatientID, rowPubGen, patIdx, genIdx, delIdx, statusIdx)
			st.tombRows = append(st.tombRows, tb)

			rewriteMovedRow(r, fromPatientID, toPatientID, rowPubGen)
			mv := append([]any(nil), r.Values()...)
			if patIdx >= 0 {
				mv[patIdx] = toPatientID
			}
			if genIdx >= 0 {
				mv[genIdx] = rowPubGen
			}
			st.movedRows = append(st.movedRows, mv)
		}
		primaryWrites = append(primaryWrites, st)
	}

	if len(movedResSet) == 0 {
		return store.PatientReassignResult{}, nil
	}

	movedIDList := make([]string, 0, len(movedResIDs))
	for rid := range movedResIDs {
		movedIDList = append(movedIDList, rid)
	}
	sort.Strings(movedIDList)

	// Step B: Select active sidecar rows for moved resources.
	var sidecarWrites []*stagedTableWrites
	for _, tblName := range sidecarTables {
		sample, ok := newPatientGroupRow(tblName)
		if !ok {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
		if err != nil {
			return store.PatientReassignResult{}, err
		}

		cols := sample.Columns()
		selectCols := formatDorisSelectList(cols, sample.Values())
		patIdx, genIdx, delIdx, statusIdx := findReassignColIndices(cols)

		scannedRows, err := s.queryPatientGroupRowsSQL(
			ctx, tblName, tblRef, selectCols, tenantID, fromPatientID, origins, false, movedIDList,
		)
		if err != nil {
			return store.PatientReassignResult{}, err
		}
		if len(scannedRows) == 0 {
			continue
		}

		st := &stagedTableWrites{
			tableName: tblName,
			tableRef:  tblRef,
			cols:      cols,
		}
		now := time.Now().UTC()
		for _, r := range scannedRows {
			rt, rid := extractRowTypeAndID(tblName, r)
			if !movedResSet[rt+"|"+rid] {
				continue
			}

			curGen := extractRowPubGen(r)
			rowPubGen := ComputePublicationGeneration(effectivePubGen, curGen, now)

			tb := append([]any(nil), r.Values()...)
			applyTombstoneValues(tb, fromPatientID, rowPubGen, patIdx, genIdx, delIdx, statusIdx)
			st.tombRows = append(st.tombRows, tb)

			rewriteMovedRow(r, fromPatientID, toPatientID, rowPubGen)
			mv := append([]any(nil), r.Values()...)
			if patIdx >= 0 {
				mv[patIdx] = toPatientID
			}
			if genIdx >= 0 {
				mv[genIdx] = rowPubGen
			}
			st.movedRows = append(st.movedRows, mv)
		}
		if len(st.movedRows) > 0 {
			sidecarWrites = append(sidecarWrites, st)
		}
	}

	// Step C: Select ALL history versions (including deleted historical versions, excluding MERGED_OUT)
	// for moved (tenant_id, res_type, res_id) pairs.
	var historyWrite *stagedTableWrites
	{
		const tblName = "fhir_resource_history"
		sample, _ := newPatientGroupRow(tblName)
		tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
		if err != nil {
			return store.PatientReassignResult{}, err
		}
		cols := sample.Columns()
		selectCols := formatDorisSelectList(cols, sample.Values())
		patIdx, genIdx, delIdx, statusIdx := findReassignColIndices(cols)

		scannedRows, err := s.queryPatientGroupRowsSQL(
			ctx, tblName, tblRef, selectCols, tenantID, fromPatientID, nil, true, movedIDList,
		)
		if err != nil {
			return store.PatientReassignResult{}, err
		}
		if len(scannedRows) > 0 {
			st := &stagedTableWrites{
				tableName: tblName,
				tableRef:  tblRef,
				cols:      cols,
			}
			now := time.Now().UTC()
			for _, r := range scannedRows {
				rt, rid := extractRowTypeAndID(tblName, r)
				if !movedResSet[rt+"|"+rid] {
					continue
				}

				curGen := extractRowPubGen(r)
				rowPubGen := ComputePublicationGeneration(effectivePubGen, curGen, now)

				tb := append([]any(nil), r.Values()...)
				applyTombstoneValues(tb, fromPatientID, rowPubGen, patIdx, genIdx, delIdx, statusIdx)
				st.tombRows = append(st.tombRows, tb)

				rewriteMovedRow(r, fromPatientID, toPatientID, rowPubGen)
				mv := append([]any(nil), r.Values()...)
				if patIdx >= 0 {
					mv[patIdx] = toPatientID
				}
				if genIdx >= 0 {
					mv[genIdx] = rowPubGen
				}
				st.movedRows = append(st.movedRows, mv)
			}
			if len(st.movedRows) > 0 {
				historyWrite = st
			}
		}
	}

	// Step D: Execute writes in strict 4-stage order matching flushEncodedBatchSQL.
	var totalRows int64

	// Stage 1: Sidecars copied to ToPatientID
	var stage1Tasks []func(context.Context) error
	for _, st := range sidecarWrites {
		totalRows += int64(len(st.movedRows))
		stage1Tasks = append(stage1Tasks, s.makeChunkedInsertTask(st.tableName, st.tableRef, st.cols, st.movedRows, "copy"))
	}
	if err := runFlushTasks(ctx, stage1Tasks); err != nil {
		return store.PatientReassignResult{}, err
	}

	// Stage 2: Primary tables (24 core + fhir_resource_index) copied to ToPatientID
	var stage2Tasks []func(context.Context) error
	for _, st := range primaryWrites {
		totalRows += int64(len(st.movedRows))
		stage2Tasks = append(stage2Tasks, s.makeChunkedInsertTask(st.tableName, st.tableRef, st.cols, st.movedRows, "copy"))
	}
	if err := runFlushTasks(ctx, stage2Tasks); err != nil {
		return store.PatientReassignResult{}, err
	}

	// Stage 3: fhir_resource_history copied to ToPatientID
	if historyWrite != nil {
		totalRows += int64(len(historyWrite.movedRows))
		if err := s.makeChunkedInsertTask(historyWrite.tableName, historyWrite.tableRef, historyWrite.cols, historyWrite.movedRows, "copy")(ctx); err != nil {
			return store.PatientReassignResult{}, err
		}
	}

	// Stage 4: Tombstones (is_deleted=true, record_status='MERGED_OUT') on FromPatientID across moved rows
	var tombPrimaryTasks []func(context.Context) error
	for _, st := range primaryWrites {
		tombPrimaryTasks = append(tombPrimaryTasks, s.makeChunkedInsertTask(st.tableName, st.tableRef, st.cols, st.tombRows, "tombstone"))
	}
	if historyWrite != nil {
		tombPrimaryTasks = append(tombPrimaryTasks, s.makeChunkedInsertTask(historyWrite.tableName, historyWrite.tableRef, historyWrite.cols, historyWrite.tombRows, "tombstone"))
	}
	if err := runFlushTasks(ctx, tombPrimaryTasks); err != nil {
		return store.PatientReassignResult{}, err
	}

	var tombSidecarTasks []func(context.Context) error
	for _, st := range sidecarWrites {
		tombSidecarTasks = append(tombSidecarTasks, s.makeChunkedInsertTask(st.tableName, st.tableRef, st.cols, st.tombRows, "tombstone"))
	}
	if err := runFlushTasks(ctx, tombSidecarTasks); err != nil {
		return store.PatientReassignResult{}, err
	}

	return store.PatientReassignResult{
		MovedResources: int64(len(movedResSet)),
		MovedRows:      totalRows,
	}, nil
}

func (s *Store) makeChunkedInsertTask(tblName, tblRef string, cols []string, rows [][]any, opLabel string) func(context.Context) error {
	return func(taskCtx context.Context) error {
		if err := s.execChunkedInsertsSQL(taskCtx, tblRef, cols, rows); err != nil {
			return fmt.Errorf("doris reassign %s %s: %w", opLabel, tblName, err)
		}
		return nil
	}
}

func (s *Store) queryPatientGroupRowsSQL(
	ctx context.Context,
	tblName, tblRef, selectCols, tenantID, fromPatientID string,
	origins []string,
	includeDeletedHistory bool,
	resIDs []string,
) ([]CoreRow, error) {
	baseConds := []string{"tenant_id = ?", "patient_id = ?"}
	if includeDeletedHistory {
		baseConds = append(baseConds, "record_status != 'MERGED_OUT'")
	} else {
		baseConds = append(baseConds, "is_deleted = FALSE")
		if hasRecordStatusColumn(tblName) {
			baseConds = append(baseConds, "record_status != 'MERGED_OUT'")
		}
	}

	idChunks := [][]string{nil}
	if len(resIDs) > 0 {
		idChunks = idChunks[:0]
		for start := 0; start < len(resIDs); start += dorisWriteChunkSize {
			idChunks = append(idChunks, resIDs[start:min(start+dorisWriteChunkSize, len(resIDs))])
		}
	}
	originChunks := [][]string{nil}
	if len(origins) > 0 {
		originChunks = originChunks[:0]
		for start := 0; start < len(origins); start += dorisWriteChunkSize {
			originChunks = append(originChunks, origins[start:min(start+dorisWriteChunkSize, len(origins))])
		}
	}

	var out []CoreRow
	for _, idChunk := range idChunks {
		for _, originChunk := range originChunks {
			conds := append([]string(nil), baseConds...)
			args := make([]any, 0, 2+len(idChunk)+len(originChunk))
			args = append(args, tenantID, fromPatientID)
			if len(idChunk) > 0 {
				ph := make([]string, len(idChunk))
				for i, rid := range idChunk {
					ph[i] = "?"
					args = append(args, rid)
				}
				conds = append(conds, "res_id IN ("+strings.Join(ph, ", ")+")")
			}
			if len(originChunk) > 0 {
				ph := make([]string, len(originChunk))
				for i, oid := range originChunk {
					ph[i] = "?"
					args = append(args, oid)
				}
				conds = append(conds, "origin_source_record_id IN ("+strings.Join(ph, ", ")+")")
			}

			q := fmt.Sprintf(`SELECT %s FROM %s WHERE %s`, selectCols, tblRef, strings.Join(conds, " AND "))
			if err := func() error {
				rows, err := s.queryDorisSQL(ctx, q, args...)
				if err != nil {
					return fmt.Errorf("doris reassign select %s: %w", tblName, err)
				}
				defer func() { _ = rows.Close() }()
				for rows.Next() {
					r, _ := newPatientGroupRow(tblName)
					if err := r.ScanRow(rows); err != nil {
						return fmt.Errorf("doris reassign scan %s: %w", tblName, err)
					}
					out = append(out, r)
				}
				if err := rows.Err(); err != nil {
					return fmt.Errorf("doris reassign iterate %s: %w", tblName, err)
				}
				return nil
			}(); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func hasRecordStatusColumn(tblName string) bool {
	switch tblName {
	case "fhir_patient_identifier", "fhir_observation_component", "fhir_extension", "fhir_resource_element":
		return false
	default:
		return true
	}
}

func findReassignColIndices(cols []string) (patIdx, genIdx, delIdx, statusIdx int) {
	patIdx, genIdx, delIdx, statusIdx = -1, -1, -1, -1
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
	return patIdx, genIdx, delIdx, statusIdx
}

func applyTombstoneValues(tb []any, fromPatientID string, rowPubGen int64, patIdx, genIdx, delIdx, statusIdx int) {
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
}

func extractRowTypeAndID(tblName string, row CoreRow) (string, string) {
	switch r := row.(type) {
	case *dorisschema.FhirResourceIndexRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirResourceHistoryRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirExtensionRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirResourceElementRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirPatientIdentifierRowDoris:
		return "Patient", r.ResID
	case *dorisschema.FhirObservationComponentRowDoris:
		return "Observation", r.ResID
	default:
		meta := extractCoreRowMetadata(row)
		for _, spec := range AllCoreTableSpecs() {
			if spec.TableName == tblName {
				return spec.ResType, meta.ResID
			}
		}
		return "", meta.ResID
	}
}

func extractRowPubGen(row CoreRow) int64 {
	switch r := row.(type) {
	case *dorisschema.FhirPatientIdentifierRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirObservationComponentRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirExtensionRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceElementRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceIndexRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceHistoryRowDoris:
		return r.PublicationGeneration
	default:
		return extractCoreRowMetadata(row).PublicationGeneration
	}
}

func rewriteMovedRow(row CoreRow, fromPatientID, toPatientID string, pubGen int64) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientIdentifierRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		if r.System != nil && *r.System == AzraAPIDSystem && r.Value != nil && *r.Value == fromPatientID {
			toVal := toPatientID
			r.Value = &toVal
		}
	case *dorisschema.FhirPatientRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		rewritePatientCoreRowAPID(r, fromPatientID, toPatientID)
	case *dorisschema.FhirResourceIndexRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		r.CodeTokens = dorisschema.DorisStringArray(
			rewriteAPIDCodeTokens([]string(r.CodeTokens), fromPatientID, toPatientID, false),
		)
	case *dorisschema.FhirObservationComponentRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirExtensionRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirResourceElementRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirResourceHistoryRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	default:
		setCorePatientIDAndGen(row, toPatientID, pubGen)
	}
}

func rewritePatientCoreRowAPID(r *dorisschema.FhirPatientRowDoris, fromPatientID, toPatientID string) {
	if r == nil {
		return
	}
	r.CodeTokens = dorisschema.DorisStringArray(
		rewriteAPIDCodeTokens([]string(r.CodeTokens), fromPatientID, toPatientID, true),
	)
	if r.PrimaryMrn != nil && *r.PrimaryMrn == fromPatientID {
		toMRN := toPatientID
		r.PrimaryMrn = &toMRN
	}
	if len(r.AllMrns) > 0 {
		updated := make(dorisschema.DorisStringArray, len(r.AllMrns))
		for i, mrn := range r.AllMrns {
			if mrn == fromPatientID {
				updated[i] = toPatientID
			} else {
				updated[i] = mrn
			}
		}
		r.AllMrns = updated
	}
}

func rewriteAPIDCodeTokens(tokens []string, fromPatientID, toPatientID string, includeBare bool) []string {
	if len(tokens) == 0 {
		return tokens
	}
	oldFull := "identifier=" + AzraAPIDSystem + "|" + fromPatientID
	newFull := "identifier=" + AzraAPIDSystem + "|" + toPatientID
	oldBare := "identifier=|" + fromPatientID
	newBare := "identifier=|" + toPatientID

	hasOldFull := slices.Contains(tokens, oldFull)
	if !includeBare && !hasOldFull {
		return tokens
	}

	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		replaced := tok
		switch tok {
		case oldFull:
			replaced = newFull
		case oldBare:
			if includeBare || hasOldFull {
				replaced = newBare
			}
		}
		if !seen[replaced] {
			seen[replaced] = true
			out = append(out, replaced)
		}
	}
	sort.Strings(out)
	return out
}

func rewriteSearchIndexesAPID(idx *store.SearchIndexes, fromPatientID, toPatientID string) *store.SearchIndexes {
	if idx == nil {
		return nil
	}
	cloned := cloneSearchIndexes(idx)
	for i := range cloned.Tokens {
		t := &cloned.Tokens[i]
		if t.SpName == "identifier" && t.SpSystem == AzraAPIDSystem && t.SpValue == fromPatientID {
			t.SpValue = toPatientID
		}
	}
	return cloned
}

func rewriteProtoAPID(resType string, protoBytes []byte, fromID, toID string) []byte {
	if len(protoBytes) == 0 {
		return protoBytes
	}
	md := fhirutil.AllR4ResourceDescriptors()[resType]
	if md == nil {
		return protoBytes
	}
	dyn := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, dyn); err != nil {
		return protoBytes
	}
	idFD := md.Fields().ByName("identifier")
	if idFD == nil || !idFD.IsList() || !dyn.Has(idFD) {
		return protoBytes
	}
	list := dyn.Mutable(idFD).List()
	changed := false
	for i := 0; i < list.Len(); i++ {
		item := list.Get(i).Message()
		if readPrimString(item, "system") == AzraAPIDSystem && readPrimString(item, "value") == fromID {
			valFD := item.Descriptor().Fields().ByName("value")
			if valFD != nil && valFD.Kind() == protoreflect.MessageKind {
				valMsg := item.Mutable(valFD).Message()
				if innerFD := valMsg.Descriptor().Fields().ByName("value"); innerFD != nil && innerFD.Kind() == protoreflect.StringKind {
					valMsg.Set(innerFD, protoreflect.ValueOfString(toID))
					changed = true
				}
			}
		}
	}
	if !changed {
		return protoBytes
	}
	out, err := proto.Marshal(dyn)
	if err != nil {
		return protoBytes
	}
	return out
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
