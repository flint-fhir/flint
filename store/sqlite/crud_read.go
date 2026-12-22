package sqlite

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

// ReadResource reads the raw proto bytes of an active resource.
func (s *Store) ReadResource(ctx context.Context, tenantID, resType, resID string) ([]byte, error) {
	rec, err := s.ReadResourceWithMeta(ctx, tenantID, resType, resID)
	if err != nil {
		return nil, err
	}
	return rec.ResourceProto, nil
}

// ReadResourceWithMeta reads a single resource and its version metadata using WITHOUT ROWID primary key lookup.
func (s *Store) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	s.syncIfStale(ctx)
	return s.readResourceWithMetaSynced(tenantID, resType, resID)
}

func (s *Store) readResourceWithMetaSynced(tenantID, resType, resID string) (*store.ResourceRecord, error) {
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	rec := &store.ResourceRecord{
		TenantID:      entry.tenantID,
		ResType:       entry.resType,
		ResID:         entry.resID,
		ResVersion:    entry.resVersion,
		LastUpdated:   entry.lastUpdated,
		ResourceProto: append([]byte(nil), entry.resourceProto...),
		IsDeleted:     entry.isDeleted,
	}
	if rec.IsDeleted {
		return rec, store.ErrResourceDeleted
	}
	return rec, nil
}

// ReadResourceVersion reads a specific historical version of a resource (FHIR vread).
func (s *Store) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*store.ResourceRecord, error) {
	s.syncIfStale(ctx)
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	versions := s.history[key]
	s.mu.RUnlock()
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].ResVersion == version {
			rec := versions[i]
			rec.ResourceProto = append([]byte(nil), rec.ResourceProto...)
			if rec.IsDeleted {
				return &rec, store.ErrResourceDeleted
			}
			return &rec, nil
		}
	}
	return nil, store.ErrNotFound
}

// ListResourceHistory returns version history ordered by version descending.
func (s *Store) ListResourceHistory(ctx context.Context, tenantID, resType, resID string, limit, offset int) ([]store.ResourceRecord, int, error) {
	return s.ListHistory(ctx, tenantID, resType, resID, nil, limit, offset)
}

// ListHistory returns version history at the instance, type, or system level.
func (s *Store) ListHistory(ctx context.Context, tenantID, resType, resID string, since *time.Time, limit, offset int) ([]store.ResourceRecord, int, error) {
	return s.ListHistoryWithParams(ctx, store.HistoryParams{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
		Since:    since,
		Limit:    limit,
		Offset:   offset,
	})
}

// ListHistoryWithParams returns version history records filtered by HistoryParams.
func (s *Store) ListHistoryWithParams(ctx context.Context, params store.HistoryParams) ([]store.ResourceRecord, int, error) {
	s.syncIfStale(ctx)
	limit := params.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > store.MaxSearchCount {
		limit = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	s.mu.RLock()
	var matched []store.ResourceRecord
	for _, versions := range s.history {
		for _, rec := range versions {
			if rec.TenantID != params.TenantID {
				continue
			}
			if params.ResType != "" && rec.ResType != params.ResType {
				continue
			}
			if params.ResID != "" && rec.ResID != params.ResID {
				continue
			}
			if params.Since != nil && !params.Since.IsZero() && rec.LastUpdated.Before(*params.Since) {
				continue
			}
			matched = append(matched, rec)
		}
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if params.ResType != "" && params.ResID != "" {
			return matched[i].ResVersion > matched[j].ResVersion
		}
		if !matched[i].LastUpdated.Equal(matched[j].LastUpdated) {
			return matched[i].LastUpdated.After(matched[j].LastUpdated)
		}
		return matched[i].ResVersion > matched[j].ResVersion
	})

	total := len(matched)
	if offset >= total {
		return []store.ResourceRecord{}, total, nil
	}
	return matched[offset:min(offset+limit, total)], total, nil
}

// DeleteResource soft-deletes a resource.
func (s *Store) DeleteResource(ctx context.Context, tenantID, resType, resID string) error {
	_, err := s.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// DeleteResourceWithMeta soft-deletes a resource and returns the tombstone version record.
func (s *Store) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	return s.DeleteResourceWithExpectedVersion(ctx, tenantID, resType, resID, 0)
}

// DeleteResourceWithExpectedVersion soft-deletes a resource while enforcing If-Match when expectedVersion > 0.
func (s *Store) DeleteResourceWithExpectedVersion(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	return s.deleteUnlocked(ctx, tenantID, resType, resID, expectedVersion)
}

func (s *Store) deleteUnlocked(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
	key := resKey(tenantID, resType, resID)
	s.mu.Lock()
	existing, exists := s.resources[key]
	if !exists {
		s.mu.Unlock()
		if expectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, expectedVersion)
		}
		return nil, store.ErrNotFound
	}
	if expectedVersion > 0 && (existing.isDeleted || existing.resVersion != expectedVersion) {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, existing.resVersion)
	}
	if existing.isDeleted {
		rec := store.ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  existing.resVersion,
			LastUpdated: existing.lastUpdated,
			IsDeleted:   true,
		}
		s.mu.Unlock()
		return &rec, nil
	}

	newVersion := existing.resVersion + 1
	now := time.Now().UTC()
	existing.resVersion = newVersion
	existing.isDeleted = true
	existing.lastUpdated = now
	existing.resourceProto = nil
	existing.indexes = nil

	tombstoneRec := store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  newVersion,
		LastUpdated: now,
		IsDeleted:   true,
	}
	s.resources[key] = existing
	s.history[key] = append(s.history[key], tombstoneRec)
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `UPDATE fhir_resource SET res_version = ?, is_deleted = 1, last_updated = ?, resource_proto = X'' WHERE tenant_id = ? AND res_type = ? AND res_id = ?`,
		newVersion, now.Format(time.RFC3339Nano), tenantID, resType, resID)
	_ = s.execSQLite(ctx, `INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, is_deleted, last_updated, resource_proto) VALUES (?, ?, ?, ?, 1, ?, NULL)`,
		tenantID, resType, resID, newVersion, now.Format(time.RFC3339Nano))
	for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
		_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
			tenantID, resType, resID)
	}
	s.bumpEpochLocked(ctx)

	return &tombstoneRec, nil
}

// Reindex rebuilds spidx_* B-tree index rows for matching active resources in SQLite.
func (s *Store) Reindex(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}

	var updatedEntries []sqliteEntry
	s.mu.Lock()
	for k, entry := range s.resources {
		if entry.tenantID != params.TenantID || entry.isDeleted {
			continue
		}
		if params.ResType != "" && entry.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.resID != params.ResID {
			continue
		}
		extractor := params.Extractors[entry.resType]
		if extractor == nil {
			continue
		}
		idx, err := extractor(params.TenantID, entry.resID, entry.resourceProto)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		entry.indexes = cloneSearchIndexes(idx)
		entry.patientID, entry.encounterID = extractCompartmentLinks(entry.resType, entry.resID, idx)
		s.resources[k] = entry
		updatedEntries = append(updatedEntries, entry)
		out.ReindexedResources++
		out.ByResourceType[entry.resType]++
	}
	s.mu.Unlock()

	for _, entry := range updatedEntries {
		for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
			_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
				entry.tenantID, entry.resType, entry.resID)
		}
		if entry.indexes == nil {
			continue
		}
		for _, st := range entry.indexes.Strings {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_string (tenant_id, res_type, res_id, sp_name, sp_value, sp_value_lower) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, st.SpName, st.SpValue, strings.ToLower(st.SpValue))
		}
		for _, tk := range entry.indexes.Tokens {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_token (tenant_id, res_type, res_id, sp_name, sp_system, sp_value) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, tk.SpName, tk.SpSystem, tk.SpValue)
		}
		for _, dt := range entry.indexes.Dates {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_date (tenant_id, res_type, res_id, sp_name, sp_low, sp_high) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, dt.SpName, dt.SpLow.UTC().Format(time.RFC3339Nano), dt.SpHigh.UTC().Format(time.RFC3339Nano))
		}
		for _, rf := range entry.indexes.References {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_reference (tenant_id, res_type, res_id, sp_name, target_type, target_id) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, rf.SpName, rf.TargetType, rf.TargetID)
		}
		for _, qt := range entry.indexes.Quantities {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_quantity (tenant_id, res_type, res_id, sp_name, sp_system, sp_code, sp_value) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, qt.SpName, qt.SpSystem, qt.SpCode, qt.SpValue)
		}
		for _, u := range entry.indexes.URIs {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_uri (tenant_id, res_type, res_id, sp_name, sp_value) VALUES (?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, u.SpName, u.SpValue)
		}
	}
	if len(updatedEntries) > 0 {
		s.bumpEpochLocked(ctx)
	}
	return out, nil
}

// RefreshAnalyticsMTMVs is a no-op on SQLite since Doris asynchronous MTMVs are only maintained on Apache Doris.
func (s *Store) RefreshAnalyticsMTMVs(_ context.Context, _ string, _ []string, _ bool) (*store.RefreshAnalyticsViewsResult, error) {
	return &store.RefreshAnalyticsViewsResult{}, nil
}

func cloneSearchIndexes(idx *store.SearchIndexes) *store.SearchIndexes {
	if idx == nil {
		return nil
	}
	cp := *idx
	cp.Strings = append([]store.SpidxString(nil), idx.Strings...)
	cp.Tokens = append([]store.SpidxToken(nil), idx.Tokens...)
	cp.Dates = append([]store.SpidxDate(nil), idx.Dates...)
	cp.References = append([]store.SpidxReference(nil), idx.References...)
	cp.Quantities = append([]store.SpidxQuantity(nil), idx.Quantities...)
	cp.URIs = append([]store.SpidxURI(nil), idx.URIs...)
	return &cp
}
