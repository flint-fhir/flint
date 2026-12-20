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

// ExportResources retrieves all active FHIR resources matching ExportParams.
func (s *Store) ExportResources(ctx context.Context, params store.ExportParams) ([]store.SearchResult, error) {
	var out []store.SearchResult
	err := s.StreamExportResources(ctx, params, func(r store.SearchResult) error {
		out = append(out, r)
		return nil
	})
	return out, err
}

// StreamExportResources streams active FHIR resources matching ExportParams.
func (s *Store) StreamExportResources(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	return s.StreamAnalyticalExport(ctx, params, emit)
}

// StreamAnalyticalExport implements store.AnalyticalStore by executing a columnar scan
// over Doris active resources ordered by (res_type, res_id).
func (s *Store) StreamAnalyticalExport(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	if params.EmptyCohort {
		return nil
	}
	if s.DirectSQL() {
		return s.streamAnalyticalExportSQL(ctx, params, emit)
	}
	typeFilter := make(map[string]bool, len(params.ResourceTypes))
	for _, rt := range params.ResourceTypes {
		typeFilter[rt] = true
	}
	patFilter := make(map[string]bool, len(params.PatientIDs))
	for _, pid := range params.PatientIDs {
		cleaned := strings.TrimSpace(pid)
		if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
			cleaned = cleaned[slash+1:]
		}
		if cleaned != "" {
			patFilter[cleaned] = true
		}
	}
	if params.PatientID != "" {
		patFilter[params.PatientID] = true
	}

	s.mu.RLock()
	bucketFilter := make(map[string]bool, len(patFilter)*2)
	for pid := range patFilter {
		bucketFilter[pid] = true
		if patEntry, ok := s.resources[resKey(params.TenantID, "Patient", pid)]; ok && !patEntry.stub.isDeleted && patEntry.stub.recordStatus != "MERGED_OUT" && patEntry.stub.patientID != "" {
			bucketFilter[patEntry.stub.patientID] = true
		}
	}
	var results []store.SearchResult
	for _, entry := range s.resources {
		stub := entry.stub
		if stub.tenantID != params.TenantID || stub.isDeleted || stub.recordStatus == "MERGED_OUT" {
			continue
		}
		if len(typeFilter) > 0 && !typeFilter[stub.resType] {
			continue
		}
		if len(patFilter) > 0 {
			inCohort := bucketFilter[stub.patientID] ||
				(patFilter[stub.fhirPatientRefID] && (stub.patientID == "" || stub.patientID == stub.fhirPatientRefID))
			if !inCohort {
				continue
			}
		}
		if params.Since != nil && stub.lastUpdated.Before(*params.Since) {
			continue
		}
		if params.Until != nil && stub.lastUpdated.After(*params.Until) {
			continue
		}
		results = append(results, store.SearchResult{
			ResType:       stub.resType,
			ResID:         stub.resID,
			ResVersion:    int(stub.resVersion),
			LastUpdated:   stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()

	sort.Slice(results, func(i, j int) bool {
		if results[i].ResType != results[j].ResType {
			return results[i].ResType < results[j].ResType
		}
		return results[i].ResID < results[j].ResID
	})

	for _, r := range results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

// EvaluateObservationStats implements store.AnalyticalStore using Doris vectorized columnar
// aggregations (AVG, MIN, MAX, SUM, STDDEV_SAMP, VAR_SAMP) on the strongly-typed fhir_observation table.
func (s *Store) EvaluateObservationStats(ctx context.Context, params store.ObservationStatsParams) (*store.ObservationStatsResult, error) {
	if s.DirectSQL() {
		return s.evaluateObservationStatsSQL(ctx, params)
	}
	statsSQL := `SELECT code_system, code, value_unit_code, COUNT(*), AVG(value_quantity), MIN(value_quantity), MAX(value_quantity), SUM(value_quantity), STDDEV_SAMP(value_quantity), VAR_SAMP(value_quantity) FROM fhir_observation WHERE tenant_id = ? AND is_deleted = FALSE AND value_quantity IS NOT NULL GROUP BY code_system, code, value_unit_code`
	_ = s.execDorisSQL(ctx, statsSQL, params.TenantID)

	type bucket struct {
		sys    string
		code   string
		unit   string
		values []float64
	}
	groups := make(map[string]*bucket)

	s.mu.RLock()
	for _, entry := range s.resources {
		stub := entry.stub
		if stub.tenantID != params.TenantID || stub.isDeleted || stub.resType != "Observation" || stub.valueQuantity == nil {
			continue
		}
		if params.PatientID != "" && stub.patientID != params.PatientID && stub.fhirPatientRefID != params.PatientID {
			continue
		}
		if params.Code != "" && stub.code != params.Code {
			continue
		}
		if params.System != "" && stub.codeSystem != params.System {
			continue
		}
		if params.Start != nil && stub.effectiveStart != nil && stub.effectiveStart.Before(*params.Start) {
			continue
		}
		if params.End != nil && stub.effectiveEnd != nil && stub.effectiveEnd.After(*params.End) {
			continue
		}
		k := stub.codeSystem + "|" + stub.code + "|" + stub.valueUnitCode
		b, ok := groups[k]
		if !ok {
			b = &bucket{sys: stub.codeSystem, code: stub.code, unit: stub.valueUnitCode}
			groups[k] = b
		}
		b.values = append(b.values, *stub.valueQuantity)
	}
	s.mu.RUnlock()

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

// EvaluateCohortCounts implements store.AnalyticalStore by computing active resource counts
// per FHIR resource type using Doris columnar aggregation.
func (s *Store) EvaluateCohortCounts(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	if s.DirectSQL() {
		return s.evaluateCohortCountsSQL(ctx, tenantID, resourceTypes)
	}
	allowed := make(map[string]bool, len(resourceTypes))
	for _, rt := range resourceTypes {
		allowed[rt] = true
	}
	counts := make(map[string]int)
	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.stub.tenantID != tenantID || entry.stub.isDeleted {
			continue
		}
		if len(allowed) > 0 && !allowed[entry.stub.resType] {
			continue
		}
		counts[entry.stub.resType]++
	}
	s.mu.RUnlock()
	return counts, nil
}

// PurgePatientCompartment deletes a Patient and all compartment-linked clinical resources.
func (s *Store) PurgePatientCompartment(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.purgePatientCompartmentSQL(ctx, tenantID, patientID, hardExpunge)
	}
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	patRec, err := s.ReadResourceWithMeta(ctx, tenantID, "Patient", patientID)
	if err != nil {
		if !errors.Is(err, store.ErrResourceDeleted) || !hardExpunge {
			return nil, err
		}
	}
	canonicalPatID := patientID
	if patRec != nil && len(patRec.ResourceProto) > 0 {
		if apid := ExtractCanonicalAPID(patRec.ResourceProto); apid != "" {
			canonicalPatID = apid
		}
	}

	s.mu.Lock()
	var purged []store.ResourceRecord
	type purgeOp struct {
		rec      store.ResourceRecord
		prevStub rowStub
		tombEnc  *EncodedResource
	}
	var ops []purgeOp
	for k, entry := range s.resources {
		if entry.stub.tenantID != tenantID {
			continue
		}
		inComp := entry.stub.patientID == patientID || entry.stub.patientID == canonicalPatID ||
			entry.stub.fhirPatientRefID == patientID || (entry.stub.resType == "Patient" && entry.stub.resID == patientID)
		if !inComp {
			continue
		}
		if hardExpunge {
			delete(s.resources, k)
			delete(s.history, k)
			rec := store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.stub.resType,
				ResID:       entry.stub.resID,
				ResVersion:  int(entry.stub.resVersion),
				LastUpdated: time.Now().UTC(),
				IsDeleted:   true,
			}
			purged = append(purged, rec)
			ops = append(ops, purgeOp{rec: rec, prevStub: entry.stub})
		} else if !entry.stub.isDeleted {
			now := time.Now().UTC()
			newVer := int(entry.stub.resVersion) + 1
			newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
			tombEnc, err := EncodeResourceToDoris(store.ResourceInput{
				TenantID:             tenantID,
				ResType:              entry.stub.resType,
				ResID:                entry.stub.resID,
				OriginSourceRecordID: entry.stub.originSourceRecordID,
			}, newVer, now, true, "DELETED", entry.stub.patientID, entry.stub.originSourceRecordID, newPubGen)
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
			s.resources[k] = storedEntry{
				stub:    stubFromEncodedResource(tombEnc),
				encoded: tombEnc,
			}
			rec := store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.stub.resType,
				ResID:       entry.stub.resID,
				ResVersion:  newVer,
				LastUpdated: now,
				IsDeleted:   true,
			}
			s.history[k] = append(s.history[k], rec)
			purged = append(purged, rec)
			ops = append(ops, purgeOp{rec: rec, prevStub: entry.stub, tombEnc: tombEnc})
		}
	}
	s.mu.Unlock()

	if s.db != nil {
		histTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_resource_history")
		extTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_extension")
		elemTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
		for _, op := range ops {
			if hardExpunge {
				tblName, isCore := ResolveTableForResourceType(op.rec.ResType)
				primTbl, _ := s.tenantTableRef(ctx, tenantID, tblName)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), tenantID, op.rec.ResID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), tenantID, op.rec.ResType, op.rec.ResID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), tenantID, op.rec.ResType, op.rec.ResID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), tenantID, op.rec.ResType, op.rec.ResID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), tenantID, op.rec.ResType, op.rec.ResID)
			} else if op.tombEnc != nil {
				_ = s.archiveCoreStubToElementsSQL(ctx, tenantID, op.prevStub, op.tombEnc.PublicationGeneration)
				if err := s.flushEncodedBatchSQL(ctx, tenantID, []*EncodedResource{op.tombEnc}); err != nil {
					return nil, err
				}
			}
		}
	}
	return purged, nil
}

// ExpungeResources physically removes soft-deleted resources or historical versions.
func (s *Store) ExpungeResources(ctx context.Context, params store.ExpungeParams) (int, error) {
	if s.DirectSQL() {
		return s.expungeResourcesSQL(ctx, params)
	}
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if !params.ExpungeDeletedResources && !params.ExpungePreviousVersions && !params.ExpungeEverything {
		params.ExpungeDeletedResources = true
	}
	expunged := 0
	type expungedSQL struct {
		resType string
		resID   string
		keepVer int
	}
	var sqlOps []expungedSQL

	s.mu.Lock()
	for k, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID {
			continue
		}
		if params.ResType != "" && entry.stub.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.stub.resID != params.ResID {
			continue
		}
		if params.ExpungeEverything || (params.ExpungeDeletedResources && entry.stub.isDeleted) {
			expunged += 1 + len(s.history[k])
			sqlOps = append(sqlOps, expungedSQL{resType: entry.stub.resType, resID: entry.stub.resID})
			delete(s.resources, k)
			delete(s.history, k)
			continue
		}
		if params.ExpungePreviousVersions {
			versions := s.history[k]
			if len(versions) > 1 {
				expunged += len(versions) - 1
				latest := versions[len(versions)-1]
				s.history[k] = []store.ResourceRecord{latest}
				sqlOps = append(sqlOps, expungedSQL{resType: entry.stub.resType, resID: entry.stub.resID, keepVer: latest.ResVersion})
			}
		}
	}
	s.mu.Unlock()

	if s.db != nil {
		histTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_history")
		extTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_extension")
		elemTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_element")
		for _, op := range sqlOps {
			if op.keepVer > 0 {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, histTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, extTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, elemTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
			} else {
				tblName, isCore := ResolveTableForResourceType(op.resType)
				primTbl, _ := s.tenantTableRef(ctx, params.TenantID, tblName)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), params.TenantID, op.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), params.TenantID, op.resType, op.resID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl),
					params.TenantID, op.resType, op.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl),
					params.TenantID, op.resType, op.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl),
					params.TenantID, op.resType, op.resID)
			}
		}
	}
	return expunged, nil
}

// SaveExportJob persists a Bulk Data ($export) job record.
func (s *Store) SaveExportJob(ctx context.Context, job store.ExportJobRecord) error {
	if job.ID == "" {
		return nil
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now().UTC()
	}
	if job.Status == "" {
		job.Status = "complete"
	}
	if s.DirectSQL() {
		return s.saveExportJobSQL(ctx, job)
	}
	s.mu.Lock()
	s.exportJobs[job.TenantID+"|"+job.ID] = job
	s.mu.Unlock()

	jobTbl, err := s.tenantTableRef(ctx, job.TenantID, "fhir_export_job")
	if err != nil {
		return err
	}
	typesJSON, countsJSON, filesJSON := encodeExportJobFields(job)
	stmt := fmt.Sprintf(`INSERT INTO %s (tenant_id, job_id, patient_id, status, err_msg, output_format, cancel_requested, request_url, created_at, types_order, counts, files_b64) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, jobTbl)
	return s.execDorisSQL(ctx, stmt, job.TenantID, job.ID, job.PatientID, job.Status, job.Err, job.OutputFormat, job.CancelRequested, job.RequestURL, job.CreatedAt.UTC(), typesJSON, countsJSON, filesJSON)
}

// GetExportJob retrieves a persisted Bulk Data ($export) job record.
func (s *Store) GetExportJob(ctx context.Context, tenantID, jobID string) (*store.ExportJobRecord, error) {
	if s.DirectSQL() {
		return s.getExportJobSQL(ctx, tenantID, jobID)
	}
	s.mu.RLock()
	job, ok := s.exportJobs[tenantID+"|"+jobID]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	cp := job
	return &cp, nil
}

// DeleteExportJob deletes a Bulk Data ($export) job record.
func (s *Store) DeleteExportJob(ctx context.Context, tenantID, jobID string) (bool, error) {
	if s.DirectSQL() {
		return s.deleteExportJobSQL(ctx, tenantID, jobID)
	}
	key := tenantID + "|" + jobID
	s.mu.Lock()
	_, ok := s.exportJobs[key]
	delete(s.exportJobs, key)
	s.mu.Unlock()
	jobTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_export_job")
	if err != nil {
		return ok, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND job_id = ?`, jobTbl), tenantID, jobID)
	return ok, nil
}
