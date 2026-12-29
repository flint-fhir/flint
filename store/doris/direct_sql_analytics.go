package doris

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func (s *Store) streamAnalyticalExportSQL(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	targets := resolveSearchTableTargets("", params.ResourceTypes)
	var patIDs []string
	for _, pid := range params.PatientIDs {
		cleaned := strings.TrimSpace(pid)
		if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
			cleaned = cleaned[slash+1:]
		}
		if cleaned != "" {
			patIDs = append(patIDs, cleaned)
		}
	}
	if params.PatientID != "" {
		patIDs = append(patIDs, params.PatientID)
	}

	bucketPatIDs := s.resolveExportBucketPatientIDsSQL(ctx, params.TenantID, patIDs)

	var allStubs []rowStub
	for _, tgt := range targets {
		if len(patIDs) > 0 && tgt.isCore && !IsPatientScopedCore(tgt.resType) {
			// Directory tables do not have patient_id/fhir_patient_ref_id and never match patient filters.
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return err
		}
		conds := []string{"tenant_id = ?", "is_deleted = FALSE", "record_status != 'MERGED_OUT'"}
		args := []any{params.TenantID}
		if !tgt.isCore && len(tgt.resTypes) > 0 {
			ph := make([]string, len(tgt.resTypes))
			for i, rt := range tgt.resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
		if len(patIDs) > 0 {
			bPH := make([]string, len(bucketPatIDs))
			bArgs := make([]any, len(bucketPatIDs))
			for i, pid := range bucketPatIDs {
				bPH[i] = "?"
				bArgs[i] = pid
			}
			fPH := make([]string, len(patIDs))
			fArgs := make([]any, len(patIDs))
			for i, pid := range patIDs {
				fPH[i] = "?"
				fArgs[i] = pid
			}
			// Match canonical patient_id or legacy fhir_patient_ref_id when not explicitly bucketed elsewhere.
			conds = append(conds, fmt.Sprintf(
				"(patient_id IN (%s) OR (fhir_patient_ref_id IN (%s) AND (patient_id = '' OR patient_id = fhir_patient_ref_id)))",
				strings.Join(bPH, ", "), strings.Join(fPH, ", "),
			))
			args = append(args, bArgs...)
			args = append(args, fArgs...)
		}
		if params.Since != nil {
			conds = append(conds, "last_updated >= ?")
			args = append(args, params.Since.UTC())
		}
		if params.Until != nil {
			conds = append(conds, "last_updated <= ?")
			args = append(args, params.Until.UTC())
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, params.TenantID, tblRef, tgt.resType,
			strings.Join(conds, " AND "), args, "ORDER BY res_id ASC",
		)
		if err != nil {
			return err
		}
		allStubs = append(allStubs, stubs...)
	}

	sort.Slice(allStubs, func(i, j int) bool {
		if allStubs[i].resType != allStubs[j].resType {
			return allStubs[i].resType < allStubs[j].resType
		}
		return allStubs[i].resID < allStubs[j].resID
	})

	for start := 0; start < len(allStubs); start += dorisWriteChunkSize {
		chunk := allStubs[start:min(start+dorisWriteChunkSize, len(allStubs))]
		entries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, chunk, nil)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := emit(store.SearchResult{
				ResType:       e.stub.resType,
				ResID:         e.stub.resID,
				ResVersion:    int(e.stub.resVersion),
				LastUpdated:   e.stub.lastUpdated,
				ResourceProto: e.rawProto,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) resolveExportBucketPatientIDsSQL(ctx context.Context, tenantID string, patIDs []string) []string {
	seen := make(map[string]bool, len(patIDs)*2)
	out := make([]string, 0, len(patIDs)*2)
	for _, pid := range patIDs {
		if pid != "" && !seen[pid] {
			seen[pid] = true
			out = append(out, pid)
		}
	}
	if len(out) == 0 {
		return out
	}
	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return out
	}
	for start := 0; start < len(patIDs); start += dorisWriteChunkSize {
		chunk := patIDs[start:min(start+dorisWriteChunkSize, len(patIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(
			`SELECT patient_id FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND record_status != 'MERGED_OUT' AND res_id IN (%s)`,
			patTbl, ph,
		)
		func() {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var apid string
				if err := rows.Scan(&apid); err == nil {
					apid = strings.TrimSpace(apid)
					if apid != "" && !seen[apid] {
						seen[apid] = true
						out = append(out, apid)
					}
				}
			}
			_ = rows.Err()
		}()
	}
	return out
}

func (s *Store) evaluateObservationStatsSQL(ctx context.Context, params store.ObservationStatsParams) (*store.ObservationStatsResult, error) {
	obsTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_observation")
	if err != nil {
		return nil, err
	}
	conds := []string{"tenant_id = ?", "is_deleted = FALSE", "value_quantity IS NOT NULL"}
	args := []any{params.TenantID}
	if params.PatientID != "" {
		bucketPatID := params.PatientID
		if resolvedBucket, _, _, bErr := s.resolvePatientCompartmentBucketSQL(ctx, params.TenantID, params.PatientID); bErr == nil && resolvedBucket != "" {
			bucketPatID = resolvedBucket
		}
		conds = append(conds, "patient_id = ?")
		args = append(args, bucketPatID)
	}
	if params.Code != "" {
		conds = append(conds, "code = ?")
		args = append(args, params.Code)
	}
	if params.System != "" {
		conds = append(conds, "code_system = ?")
		args = append(args, params.System)
	}
	if params.Start != nil {
		conds = append(conds, "(effective_start IS NOT NULL AND effective_start >= ?)")
		args = append(args, params.Start.UTC())
	}
	if params.End != nil {
		conds = append(conds, "(effective_end IS NOT NULL AND effective_end <= ?)")
		args = append(args, params.End.UTC())
	}

	statsSQL := fmt.Sprintf(
		`SELECT COALESCE(code_system, ''), COALESCE(code, ''), COALESCE(value_unit_code, ''), value_quantity FROM %s WHERE %s`,
		obsTbl, strings.Join(conds, " AND "),
	)
	rows, err := s.queryDorisSQL(ctx, statsSQL, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	type bucket struct {
		sys    string
		code   string
		unit   string
		values []float64
	}
	groups := make(map[string]*bucket)
	for rows.Next() {
		var sys, code, unit string
		var val float64
		if err := rows.Scan(&sys, &code, &unit, &val); err != nil {
			return nil, err
		}
		k := sys + "|" + code + "|" + unit
		b, ok := groups[k]
		if !ok {
			b = &bucket{sys: sys, code: code, unit: unit}
			groups[k] = b
		}
		b.values = append(b.values, val)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var series []store.ObservationStatsMetrics
	for _, b := range groups {
		sort.Float64s(b.values)
		n := len(b.values)
		sum := 0.0
		for _, v := range b.values {
			sum += v
		}
		avg := sum / float64(n)
		var sqDiff float64
		for _, v := range b.values {
			d := v - avg
			sqDiff += d * d
		}
		variance := 0.0
		if n > 1 {
			variance = sqDiff / float64(n-1)
		}
		median := b.values[n/2]
		if n%2 == 0 {
			median = (b.values[n/2-1] + b.values[n/2]) / 2.0
		}
		series = append(series, store.ObservationStatsMetrics{
			Code:       b.code,
			System:     b.sys,
			Unit:       b.unit,
			Count:      n,
			TotalCount: n,
			Average:    avg,
			Min:        b.values[0],
			Max:        b.values[n-1],
			Sum:        sum,
			Median:     median,
			StdDev:     math.Sqrt(variance),
			Variance:   variance,
		})
	}
	sort.Slice(series, func(i, j int) bool {
		return series[i].Code < series[j].Code
	})
	return &store.ObservationStatsResult{Series: series}, nil
}

func (s *Store) evaluateCohortCountsSQL(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	counts := make(map[string]int)
	targets := resolveSearchTableTargets("", resourceTypes)
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, tenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		if tgt.isCore {
			q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE tenant_id = ? AND is_deleted = FALSE`, tblRef)
			var cnt int
			if err := func() error {
				rows, err := s.queryDorisSQL(ctx, q, tenantID)
				if err != nil {
					return err
				}
				defer func() { _ = rows.Close() }()
				if rows.Next() {
					if err := rows.Scan(&cnt); err != nil {
						return err
					}
				}
				return rows.Err()
			}(); err != nil {
				return nil, err
			}
			if cnt > 0 {
				counts[tgt.resType] = cnt
			}
			continue
		}

		conds := []string{"tenant_id = ?", "is_deleted = FALSE"}
		args := []any{tenantID}
		if len(tgt.resTypes) > 0 {
			ph := make([]string, len(tgt.resTypes))
			for i, rt := range tgt.resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
		q := fmt.Sprintf(`SELECT res_type, COUNT(*) FROM %s WHERE %s GROUP BY res_type`, tblRef, strings.Join(conds, " AND "))
		if err := func() error {
			rows, err := s.queryDorisSQL(ctx, q, args...)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var rt string
				var cnt int
				if err := rows.Scan(&rt, &cnt); err != nil {
					return err
				}
				if cnt > 0 {
					counts[rt] = cnt
				}
			}
			return rows.Err()
		}(); err != nil {
			return nil, err
		}
	}
	return counts, nil
}

func (s *Store) purgePatientCompartmentSQL(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	bucketPatID, fhirPatID, _, err := s.resolvePatientCompartmentBucketSQL(ctx, tenantID, patientID)
	if err != nil {
		if !errors.Is(err, store.ErrResourceDeleted) || !hardExpunge {
			return nil, err
		}
	}
	if bucketPatID == "" {
		bucketPatID = patientID
	}
	if fhirPatID == "" {
		fhirPatID = patientID
	}

	histTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_history")
	if err != nil {
		return nil, err
	}
	extTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_extension")
	if err != nil {
		return nil, err
	}
	elemTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
	if err != nil {
		return nil, err
	}
	patIDTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient_identifier")
	if err != nil {
		return nil, err
	}
	obsCompTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_observation_component")
	if err != nil {
		return nil, err
	}

	// Hard expunge must include MERGED_OUT tombstones (which still carry PHI columns).
	// Scope by patient_id = ? so unmerged clinical resources keeping an old fhir_patient_ref_id are never destroyed.
	scanWhere := "tenant_id = ? AND record_status != 'MERGED_OUT' AND patient_id = ?"
	if hardExpunge {
		scanWhere = "tenant_id = ? AND patient_id = ?"
	}
	var allStubs []rowStub
	for _, spec := range AllCoreTableSpecs() {
		if !spec.PatientScoped {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, spec.TableName)
		if err != nil {
			return nil, err
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, tenantID, tblRef, spec.ResType,
			scanWhere,
			[]any{tenantID, bucketPatID}, "",
		)
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}
	idxTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_index")
	if err != nil {
		return nil, err
	}
	idxStubs, err := s.scanRowStubsFromTableSQL(
		ctx, tenantID, idxTbl, "",
		scanWhere,
		[]any{tenantID, bucketPatID}, "",
	)
	if err != nil {
		return nil, err
	}
	for _, st := range idxStubs {
		// Never purge shared non-compartment resources (e.g. Group) referencing the patient.
		if !store.IsPatientCompartmentResourceType(st.resType) && !strings.EqualFold(st.resType, "Patient") {
			continue
		}
		allStubs = append(allStubs, st)
	}
	_ = fhirPatID

	now := time.Now().UTC()
	var purged []store.ResourceRecord
	var tombstones []*EncodedResource
	for _, st := range allStubs {
		if hardExpunge {
			tblName, isCore := ResolveTableForResourceType(st.resType)
			primTbl, tErr := s.tenantTableRef(ctx, tenantID, tblName)
			if tErr != nil {
				return purged, tErr
			}
			if isCore {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_id = ?`, primTbl), tenantID, st.patientID, st.resID); dErr != nil {
					return purged, dErr
				}
			} else {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_type = ? AND res_id = ?`, primTbl), tenantID, st.patientID, st.resType, st.resID); dErr != nil {
					return purged, dErr
				}
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_type = ? AND res_id = ?`, histTbl), tenantID, st.patientID, st.resType, st.resID); dErr != nil {
				return purged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_type = ? AND res_id = ?`, extTbl), tenantID, st.patientID, st.resType, st.resID); dErr != nil {
				return purged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_type = ? AND res_id = ?`, elemTbl), tenantID, st.patientID, st.resType, st.resID); dErr != nil {
				return purged, dErr
			}
			if strings.EqualFold(st.resType, "Patient") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_id = ?`, patIDTbl), tenantID, st.patientID, st.resID); dErr != nil {
					return purged, dErr
				}
			} else if strings.EqualFold(st.resType, "Observation") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND patient_id = ? AND res_id = ?`, obsCompTbl), tenantID, st.patientID, st.resID); dErr != nil {
					return purged, dErr
				}
			}
			purged = append(purged, store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     st.resType,
				ResID:       st.resID,
				ResVersion:  int(st.resVersion),
				LastUpdated: now,
				IsDeleted:   true,
			})
		} else if !st.isDeleted {
			newVer := st.resVersion + 1
			newPubGen := ComputePublicationGeneration(0, st.publicationGeneration, now)
			if err := s.archiveCoreStubToElementsSQL(ctx, tenantID, st, newPubGen); err != nil {
				return nil, err
			}
			tombEnc, err := EncodeResourceToDoris(store.ResourceInput{
				TenantID:             tenantID,
				ResType:              st.resType,
				ResID:                st.resID,
				OriginSourceRecordID: st.originSourceRecordID,
			}, int(newVer), now, true, "DELETED", st.patientID, st.originSourceRecordID, newPubGen)
			if err != nil {
				return nil, err
			}
			tombstones = append(tombstones, tombEnc)
			purged = append(purged, store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     st.resType,
				ResID:       st.resID,
				ResVersion:  int(newVer),
				LastUpdated: now,
				IsDeleted:   true,
			})
		}
	}
	if !hardExpunge && len(tombstones) > 0 {
		if err := s.flushEncodedBatchSQL(ctx, tenantID, tombstones); err != nil {
			return nil, err
		}
	}
	return purged, nil
}

func (s *Store) expungeResourcesSQL(ctx context.Context, params store.ExpungeParams) (int, error) {
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if !params.ExpungeDeletedResources && !params.ExpungePreviousVersions && !params.ExpungeEverything {
		params.ExpungeDeletedResources = true
	}
	histTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_history")
	if err != nil {
		return 0, err
	}
	extTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_extension")
	if err != nil {
		return 0, err
	}
	elemTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_element")
	if err != nil {
		return 0, err
	}
	patIDTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_patient_identifier")
	if err != nil {
		return 0, err
	}
	obsCompTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_observation_component")
	if err != nil {
		return 0, err
	}

	targets := resolveSearchTableTargets(params.ResType, nil)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return 0, err
		}
		conds := []string{"tenant_id = ?"}
		if !params.ExpungeEverything && !params.ExpungeDeletedResources {
			conds = append(conds, "record_status != 'MERGED_OUT'")
		}
		args := []any{params.TenantID}
		if !tgt.isCore && params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		}
		if params.ResID != "" {
			conds = append(conds, "res_id = ?")
			args = append(args, params.ResID)
		}
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, strings.Join(conds, " AND "), args, "")
		if err != nil {
			return 0, err
		}
		allStubs = append(allStubs, stubs...)
	}

	expunged := 0
	for _, st := range allStubs {
		histCountQ := fmt.Sprintf(`SELECT COUNT(*), COALESCE(MAX(res_version), 0) FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl)
		var hCount, maxVer int
		if err := func() error {
			cRows, err := s.queryDorisSQL(ctx, histCountQ, params.TenantID, st.resType, st.resID)
			if err != nil {
				return err
			}
			defer func() { _ = cRows.Close() }()
			if cRows.Next() {
				_ = cRows.Scan(&hCount, &maxVer)
			}
			return cRows.Err()
		}(); err != nil {
			return expunged, err
		}

		if params.ExpungeEverything || (params.ExpungeDeletedResources && st.isDeleted) {
			expunged += 1 + hCount
			tblName, isCore := ResolveTableForResourceType(st.resType)
			primTbl, tErr := s.tenantTableRef(ctx, params.TenantID, tblName)
			if tErr != nil {
				return expunged, tErr
			}
			if isCore {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), params.TenantID, st.resID); dErr != nil {
					return expunged, dErr
				}
			} else {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), params.TenantID, st.resType, st.resID); dErr != nil {
					return expunged, dErr
				}
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), params.TenantID, st.resType, st.resID); dErr != nil {
				return expunged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), params.TenantID, st.resType, st.resID); dErr != nil {
				return expunged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), params.TenantID, st.resType, st.resID); dErr != nil {
				return expunged, dErr
			}
			if strings.EqualFold(st.resType, "Patient") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, patIDTbl), params.TenantID, st.resID); dErr != nil {
					return expunged, dErr
				}
			} else if strings.EqualFold(st.resType, "Observation") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, obsCompTbl), params.TenantID, st.resID); dErr != nil {
					return expunged, dErr
				}
			}
			continue
		}
		if params.ExpungePreviousVersions && hCount > 1 {
			expunged += hCount - 1
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, histTbl), params.TenantID, st.resType, st.resID, maxVer); dErr != nil {
				return expunged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, extTbl), params.TenantID, st.resType, st.resID, maxVer); dErr != nil {
				return expunged, dErr
			}
			if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, elemTbl), params.TenantID, st.resType, st.resID, maxVer); dErr != nil {
				return expunged, dErr
			}
			if strings.EqualFold(st.resType, "Patient") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ? AND res_version < ?`, patIDTbl), params.TenantID, st.resID, maxVer); dErr != nil {
					return expunged, dErr
				}
			} else if strings.EqualFold(st.resType, "Observation") {
				if dErr := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ? AND res_version < ?`, obsCompTbl), params.TenantID, st.resID, maxVer); dErr != nil {
					return expunged, dErr
				}
			}
		}
	}
	return expunged, nil
}

func (s *Store) reindexSQL(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.readResourceWithMetaSQL(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}

	targets := resolveSearchTableTargets(params.ResType, nil)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		conds := []string{"tenant_id = ?", "is_deleted = FALSE"}
		args := []any{params.TenantID}
		if !tgt.isCore && params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		}
		if params.ResID != "" {
			conds = append(conds, "res_id = ?")
			args = append(args, params.ResID)
		}
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, strings.Join(conds, " AND "), args, "")
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}

	entries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, allStubs, store.DefaultIndexExtractors())
	if err != nil {
		return nil, err
	}

	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}
	now := time.Now().UTC()
	var updatedBatch []*EncodedResource
	for _, entry := range entries {
		extractor := params.Extractors[entry.stub.resType]
		if extractor == nil {
			continue
		}
		idx, err := extractor(params.TenantID, entry.stub.resID, entry.rawProto)
		if err != nil {
			return nil, err
		}
		newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
		canonicalAPID, _, apidErr := s.resolveCanonicalPatientIDForInputSQL(ctx, params.TenantID, entry.stub.resType, entry.stub.resID, entry.rawProto, idx)
		if apidErr != nil {
			return nil, apidErr
		}
		enc, err := EncodeResourceToDoris(store.ResourceInput{
			TenantID:             params.TenantID,
			ResType:              entry.stub.resType,
			ResID:                entry.stub.resID,
			IdempotencyKey:       entry.stub.idempotencyKey,
			OriginSourceRecordID: entry.stub.originSourceRecordID,
			ResourceProto:        entry.rawProto,
			SearchIndexes:        idx,
		}, int(entry.stub.resVersion), entry.stub.lastUpdated, false, "ACTIVE", canonicalAPID, entry.stub.originSourceRecordID, newPubGen)
		if err != nil {
			return nil, err
		}
		updatedBatch = append(updatedBatch, enc)
		out.ReindexedResources++
		out.ByResourceType[entry.stub.resType]++
	}
	if len(updatedBatch) > 0 {
		if err := s.flushEncodedBatchSQL(ctx, params.TenantID, updatedBatch); err != nil {
			return nil, err
		}
	}
	return out, nil
}
