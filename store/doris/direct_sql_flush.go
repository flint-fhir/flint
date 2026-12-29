package doris

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
	"golang.org/x/sync/errgroup"
)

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

// persistAPIDChangeTombstoneSQL tombstones the old (prevStub.patientID, resID) MoW row
// across Patient and all patient-scoped clinical tables (plus old sidecars) after a new
// canonical urn:azra:apid bucket row has been flushed.
func (s *Store) persistAPIDChangeTombstoneSQL(ctx context.Context, tenantID string, prevStub rowStub, newVer int32, now time.Time, pubGen int64) error {
	if prevStub.patientID == "" {
		return nil
	}
	tomb, err := EncodeResourceToDoris(
		store.ResourceInput{
			TenantID:             tenantID,
			ResType:              prevStub.resType,
			ResID:                prevStub.resID,
			OriginSourceRecordID: prevStub.originSourceRecordID,
		},
		int(newVer),
		now,
		true,
		"MERGED_OUT",
		prevStub.patientID,
		prevStub.originSourceRecordID,
		pubGen,
	)
	if err != nil {
		return err
	}
	tblName, isCore := ResolveTableForResourceType(prevStub.resType)
	tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
	if err != nil {
		return err
	}
	if isCore && tomb.CoreRow != nil {
		if err := s.execChunkedInsertsSQL(ctx, tblRef, tomb.CoreRow.Columns(), [][]any{tomb.CoreRow.Values()}); err != nil {
			return err
		}
	} else if !isCore && tomb.IndexRow != nil {
		if err := s.execChunkedInsertsSQL(ctx, tblRef, tomb.IndexRow.Columns(), [][]any{tomb.IndexRow.Values()}); err != nil {
			return err
		}
	}
	// Mark previous patient_id sidecars deleted so unscoped historical queries cannot resurrect them.
	for _, scTblName := range []string{"fhir_extension", "fhir_resource_element"} {
		scRef, tErr := s.tenantTableRef(ctx, tenantID, scTblName)
		if tErr != nil {
			return tErr
		}
		if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_type = ? AND res_id = ?`, scRef), tenantID, prevStub.patientID, prevStub.resType, prevStub.resID); dErr != nil {
			return dErr
		}
	}
	if strings.EqualFold(prevStub.resType, "Patient") {
		patIDTbl, tErr := s.tenantTableRef(ctx, tenantID, "fhir_patient_identifier")
		if tErr != nil {
			return tErr
		}
		if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_id = ?`, patIDTbl), tenantID, prevStub.patientID, prevStub.resID); dErr != nil {
			return dErr
		}
	} else if strings.EqualFold(prevStub.resType, "Observation") {
		obsCompTbl, tErr := s.tenantTableRef(ctx, tenantID, "fhir_observation_component")
		if tErr != nil {
			return tErr
		}
		if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_id = ?`, obsCompTbl), tenantID, prevStub.patientID, prevStub.resID); dErr != nil {
			return dErr
		}
	}
	return nil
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
