package sqlite

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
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

// StreamAnalyticalExport implements store.AnalyticalStore for SQLite.
func (s *Store) StreamAnalyticalExport(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	if params.EmptyCohort {
		return nil
	}
	s.syncIfStale(ctx)
	_ = s.execSQLite(ctx, `SELECT res_type, res_id, res_version, last_updated, resource_proto FROM fhir_resource WHERE tenant_id = ? AND is_deleted = 0 ORDER BY res_type ASC, res_id ASC`, params.TenantID)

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
	var results []store.SearchResult
	for _, entry := range s.resources {
		if entry.tenantID != params.TenantID || entry.isDeleted {
			continue
		}
		if len(typeFilter) > 0 && !typeFilter[entry.resType] {
			continue
		}
		if len(patFilter) > 0 && !patFilter[entry.patientID] {
			continue
		}
		if params.Since != nil && entry.lastUpdated.Before(*params.Since) {
			continue
		}
		if params.Until != nil && entry.lastUpdated.After(*params.Until) {
			continue
		}
		results = append(results, store.SearchResult{
			ResType:       entry.resType,
			ResID:         entry.resID,
			ResVersion:    entry.resVersion,
			LastUpdated:   entry.lastUpdated,
			ResourceProto: append([]byte(nil), entry.resourceProto...),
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

// EvaluateObservationStats implements store.AnalyticalStore over SQLite spidx_quantity B-tree indexes.
func (s *Store) EvaluateObservationStats(ctx context.Context, params store.ObservationStatsParams) (*store.ObservationStatsResult, error) {
	s.syncIfStale(ctx)
	_ = s.execSQLite(ctx, `SELECT sp_system, sp_code, COUNT(*), AVG(sp_value), MIN(sp_value), MAX(sp_value), SUM(sp_value) FROM spidx_quantity WHERE tenant_id = ? AND res_type = 'Observation' GROUP BY sp_system, sp_code`, params.TenantID)

	type bucket struct {
		sys    string
		code   string
		unit   string
		values []float64
	}
	groups := make(map[string]*bucket)

	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.tenantID != params.TenantID || entry.isDeleted || entry.resType != "Observation" || entry.indexes == nil {
			continue
		}
		if params.PatientID != "" && entry.patientID != params.PatientID {
			continue
		}
		var codeSys, codeVal string
		for _, tk := range entry.indexes.Tokens {
			if tk.SpName == "code" {
				codeSys = tk.SpSystem
				codeVal = tk.SpValue
				break
			}
		}
		if params.Code != "" && codeVal != params.Code {
			continue
		}
		if params.System != "" && codeSys != params.System {
			continue
		}
		for _, qt := range entry.indexes.Quantities {
			if qt.SpName != "value-quantity" {
				continue
			}
			k := codeSys + "|" + codeVal + "|" + qt.SpCode
			b, ok := groups[k]
			if !ok {
				b = &bucket{sys: codeSys, code: codeVal, unit: qt.SpCode}
				groups[k] = b
			}
			b.values = append(b.values, qt.SpValue)
		}
	}
	s.mu.RUnlock()

	var series []store.ObservationStatsMetrics
	for _, b := range groups {
		slices.Sort(b.values)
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

// EvaluateCohortCounts implements store.AnalyticalStore for SQLite.
func (s *Store) EvaluateCohortCounts(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	s.syncIfStale(ctx)
	_ = s.execSQLite(ctx, `SELECT res_type, COUNT(*) FROM fhir_resource WHERE tenant_id = ? AND is_deleted = 0 GROUP BY res_type`, tenantID)
	allowed := make(map[string]bool, len(resourceTypes))
	for _, rt := range resourceTypes {
		allowed[rt] = true
	}
	counts := make(map[string]int)
	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.tenantID != tenantID || entry.isDeleted {
			continue
		}
		if len(allowed) > 0 && !allowed[entry.resType] {
			continue
		}
		counts[entry.resType]++
	}
	s.mu.RUnlock()
	return counts, nil
}

// PurgePatientCompartment deletes a Patient and all compartment-linked clinical resources.
func (s *Store) PurgePatientCompartment(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]store.ResourceRecord, error) {
	if _, err := s.ReadResourceWithMeta(ctx, tenantID, "Patient", patientID); err != nil {
		if !errors.Is(err, store.ErrResourceDeleted) || !hardExpunge {
			return nil, err
		}
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	type sqlMutation struct {
		resType string
		resID   string
		version int
		lastUpd time.Time
	}
	var sqlMutated []sqlMutation

	s.mu.Lock()
	var purged []store.ResourceRecord
	for k, entry := range s.resources {
		if entry.tenantID != tenantID || entry.patientID != patientID {
			continue
		}
		if hardExpunge {
			delete(s.resources, k)
			delete(s.history, k)
			now := time.Now().UTC()
			purged = append(purged, store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.resType,
				ResID:       entry.resID,
				ResVersion:  entry.resVersion,
				LastUpdated: now,
				IsDeleted:   true,
			})
			sqlMutated = append(sqlMutated, sqlMutation{resType: entry.resType, resID: entry.resID})
		} else if !entry.isDeleted {
			entry.isDeleted = true
			entry.resVersion++
			entry.lastUpdated = time.Now().UTC()
			entry.resourceProto = nil
			entry.indexes = nil
			s.resources[k] = entry
			rec := store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.resType,
				ResID:       entry.resID,
				ResVersion:  entry.resVersion,
				LastUpdated: entry.lastUpdated,
				IsDeleted:   true,
			}
			s.history[k] = append(s.history[k], rec)
			purged = append(purged, rec)
			sqlMutated = append(sqlMutated, sqlMutation{
				resType: entry.resType,
				resID:   entry.resID,
				version: entry.resVersion,
				lastUpd: entry.lastUpdated,
			})
		}
	}
	s.mu.Unlock()

	for _, mut := range sqlMutated {
		if hardExpunge {
			_ = s.execSQLite(ctx, `DELETE FROM fhir_resource WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, tenantID, mut.resType, mut.resID)
			_ = s.execSQLite(ctx, `DELETE FROM fhir_resource_history WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, tenantID, mut.resType, mut.resID)
		} else {
			_ = s.execSQLite(ctx, `UPDATE fhir_resource SET res_version = ?, is_deleted = 1, last_updated = ?, resource_proto = X'' WHERE tenant_id = ? AND res_type = ? AND res_id = ?`,
				mut.version, mut.lastUpd.Format(time.RFC3339Nano), tenantID, mut.resType, mut.resID)
			_ = s.execSQLite(ctx, `INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, is_deleted, last_updated, resource_proto) VALUES (?, ?, ?, ?, 1, ?, NULL)`,
				tenantID, mut.resType, mut.resID, mut.version, mut.lastUpd.Format(time.RFC3339Nano))
		}
		for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
			_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
				tenantID, mut.resType, mut.resID)
		}
	}
	if len(sqlMutated) > 0 {
		s.bumpEpochLocked(ctx)
	}
	return purged, nil
}

// ExpungeResources physically removes soft-deleted resources or historical versions.
func (s *Store) ExpungeResources(ctx context.Context, params store.ExpungeParams) (int, error) {
	if !params.ExpungeDeletedResources && !params.ExpungePreviousVersions && !params.ExpungeEverything {
		params.ExpungeDeletedResources = true
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	type expungeTarget struct {
		resType     string
		resID       string
		fullDelete  bool
		keepVersion int
	}
	var sqlTargets []expungeTarget

	expunged := 0
	s.mu.Lock()
	for k, entry := range s.resources {
		if entry.tenantID != params.TenantID {
			continue
		}
		if params.ResType != "" && entry.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.resID != params.ResID {
			continue
		}
		if params.ExpungeEverything || (params.ExpungeDeletedResources && entry.isDeleted) {
			expunged += 1 + len(s.history[k])
			delete(s.resources, k)
			delete(s.history, k)
			sqlTargets = append(sqlTargets, expungeTarget{
				resType:    entry.resType,
				resID:      entry.resID,
				fullDelete: true,
			})
			continue
		}
		if params.ExpungePreviousVersions {
			versions := s.history[k]
			if len(versions) > 1 {
				expunged += len(versions) - 1
				latest := versions[len(versions)-1]
				s.history[k] = []store.ResourceRecord{latest}
				sqlTargets = append(sqlTargets, expungeTarget{
					resType:     entry.resType,
					resID:       entry.resID,
					keepVersion: latest.ResVersion,
				})
			}
		}
	}
	s.mu.Unlock()

	for _, tgt := range sqlTargets {
		if tgt.fullDelete {
			_ = s.execSQLite(ctx, `DELETE FROM fhir_resource WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, params.TenantID, tgt.resType, tgt.resID)
			_ = s.execSQLite(ctx, `DELETE FROM fhir_resource_history WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, params.TenantID, tgt.resType, tgt.resID)
			for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
				_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
					params.TenantID, tgt.resType, tgt.resID)
			}
		} else if tgt.keepVersion > 0 {
			_ = s.execSQLite(ctx, `DELETE FROM fhir_resource_history WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`,
				params.TenantID, tgt.resType, tgt.resID, tgt.keepVersion)
		}
	}
	if len(sqlTargets) > 0 {
		s.bumpEpochLocked(ctx)
	}
	return expunged, nil
}

func cloneExportJobRecord(job store.ExportJobRecord) store.ExportJobRecord {
	cp := job
	if job.TypesOrder != nil {
		cp.TypesOrder = append([]string(nil), job.TypesOrder...)
	}
	if job.Counts != nil {
		cp.Counts = make(map[string]int, len(job.Counts))
		for k, v := range job.Counts {
			cp.Counts[k] = v
		}
	}
	if job.Files != nil {
		cp.Files = make(map[string][]byte, len(job.Files))
		for k, v := range job.Files {
			cp.Files[k] = append([]byte(nil), v...)
		}
	}
	if job.Combined != nil {
		cp.Combined = append([]byte(nil), job.Combined...)
	}
	return cp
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	stored := cloneExportJobRecord(job)
	s.mu.Lock()
	s.exportJobs[stored.TenantID+"|"+stored.ID] = stored
	s.mu.Unlock()

	typesJSON, _ := json.Marshal(stored.TypesOrder)
	countsJSON, _ := json.Marshal(stored.Counts)
	encodedFiles := make(map[string]string, len(stored.Files))
	for k, v := range stored.Files {
		encodedFiles[k] = base64.StdEncoding.EncodeToString(v)
	}
	filesJSON, _ := json.Marshal(encodedFiles)
	cancelInt := 0
	if stored.CancelRequested {
		cancelInt = 1
	}

	stmt := `INSERT INTO fhir_export_job (tenant_id, job_id, patient_id, status, err_msg, output_format, cancel_requested, request_url, created_at, types_order, counts, files_b64, combined) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, job_id) DO UPDATE SET patient_id = excluded.patient_id, status = excluded.status, err_msg = excluded.err_msg, output_format = excluded.output_format, cancel_requested = excluded.cancel_requested, request_url = excluded.request_url, created_at = excluded.created_at, types_order = excluded.types_order, counts = excluded.counts, files_b64 = excluded.files_b64, combined = excluded.combined`
	if err := s.execSQLite(ctx, stmt,
		stored.TenantID, stored.ID, stored.PatientID, stored.Status, stored.Err, stored.OutputFormat, cancelInt,
		stored.RequestURL, stored.CreatedAt.UTC().Format(time.RFC3339Nano),
		string(typesJSON), string(countsJSON), string(filesJSON), stored.Combined,
	); err != nil {
		return err
	}
	s.bumpEpochLocked(ctx)
	return nil
}

// GetExportJob retrieves a persisted Bulk Data ($export) job record.
func (s *Store) GetExportJob(ctx context.Context, tenantID, jobID string) (*store.ExportJobRecord, error) {
	s.syncIfStale(ctx)
	s.mu.RLock()
	job, ok := s.exportJobs[tenantID+"|"+jobID]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	cp := cloneExportJobRecord(job)
	return &cp, nil
}

// DeleteExportJob deletes a Bulk Data ($export) job record.
func (s *Store) DeleteExportJob(ctx context.Context, tenantID, jobID string) (bool, error) {
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	key := tenantID + "|" + jobID
	s.mu.Lock()
	_, ok := s.exportJobs[key]
	delete(s.exportJobs, key)
	s.mu.Unlock()
	_ = s.execSQLite(ctx, `DELETE FROM fhir_export_job WHERE tenant_id = ? AND job_id = ?`, tenantID, jobID)
	if ok {
		s.bumpEpochLocked(ctx)
	}
	return ok, nil
}
