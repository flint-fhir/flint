package doris

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

// ReadResourceWithMeta reads a single resource and its version metadata using Doris row-store point lookup.
func (s *Store) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.readResourceWithMetaSQL(ctx, tenantID, resType, resID)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	rec := &store.ResourceRecord{
		TenantID:      entry.stub.tenantID,
		ResType:       entry.stub.resType,
		ResID:         entry.stub.resID,
		ResVersion:    int(entry.stub.resVersion),
		LastUpdated:   entry.stub.lastUpdated,
		ResourceProto: entry.protoBytes(),
		IsDeleted:     entry.stub.isDeleted,
	}
	if rec.IsDeleted {
		return rec, store.ErrResourceDeleted
	}
	return rec, nil
}

// ReadResourceVersion reads a specific historical version of a resource (FHIR vread).
func (s *Store) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.readResourceVersionSQL(ctx, tenantID, resType, resID, version)
	}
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
	if s.DirectSQL() {
		return s.listHistoryWithParamsSQL(ctx, params)
	}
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
	end := min(offset+limit, total)
	return matched[offset:end], total, nil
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
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "res:"+resKey(tenantID, resType, resID))
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.deleteUnlocked(ctx, tenantID, resType, resID, expectedVersion)
}

func (s *Store) deleteUnlocked(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.deleteUnlockedSQL(ctx, tenantID, resType, resID, expectedVersion, nil)
	}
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
	if expectedVersion > 0 && (existing.stub.isDeleted || int(existing.stub.resVersion) != expectedVersion) {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, existing.stub.resVersion)
	}
	if existing.stub.isDeleted {
		rec := store.ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  int(existing.stub.resVersion),
			LastUpdated: existing.stub.lastUpdated,
			IsDeleted:   true,
		}
		s.mu.Unlock()
		return &rec, nil
	}

	newVersion := int(existing.stub.resVersion) + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(0, existing.stub.publicationGeneration, now)
	tombEnc, err := EncodeResourceToDoris(
		store.ResourceInput{
			TenantID:             tenantID,
			ResType:              resType,
			ResID:                resID,
			OriginSourceRecordID: existing.stub.originSourceRecordID,
		},
		newVersion,
		now,
		true,
		"DELETED",
		existing.stub.patientID,
		existing.stub.originSourceRecordID,
		newPubGen,
	)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	tombstoneRec := store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  newVersion,
		LastUpdated: now,
		IsDeleted:   true,
	}
	s.resources[key] = storedEntry{
		stub:    stubFromEncodedResource(tombEnc),
		encoded: tombEnc,
	}
	s.history[key] = append(s.history[key], tombstoneRec)
	s.mu.Unlock()

	if s.db != nil {
		_ = s.archiveCoreStubToElementsSQL(ctx, tenantID, existing.stub, newPubGen)
		if err := s.flushEncodedBatchSQL(ctx, tenantID, []*EncodedResource{tombEnc}); err != nil {
			return nil, fmt.Errorf("doris tombstone upsert: %w", err)
		}
	}

	return &tombstoneRec, nil
}

// Reindex rebuilds inverted-index token arrays for matching active resources in Doris.
func (s *Store) Reindex(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	if s.DirectSQL() {
		return s.reindexSQL(ctx, params)
	}
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}
	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted {
			continue
		}
		if params.ResType != "" && entry.stub.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.stub.resID != params.ResID {
			continue
		}
		extractor := params.Extractors[entry.stub.resType]
		if extractor == nil {
			continue
		}
		protoBytes := entry.protoBytes()
		idx, err := extractor(params.TenantID, entry.stub.resID, protoBytes)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
		canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(params.TenantID, entry.stub.resType, entry.stub.resID, protoBytes, idx)
		enc, err := EncodeResourceToDoris(store.ResourceInput{
			TenantID:             params.TenantID,
			ResType:              entry.stub.resType,
			ResID:                entry.stub.resID,
			IdempotencyKey:       entry.stub.idempotencyKey,
			OriginSourceRecordID: entry.stub.originSourceRecordID,
			ResourceProto:        protoBytes,
			SearchIndexes:        idx,
		}, int(entry.stub.resVersion), entry.stub.lastUpdated, false, "ACTIVE", canonicalAPID, entry.stub.originSourceRecordID, newPubGen)
		if err != nil {
			return nil, err
		}
		enc.RawProto = nil
		entry.stub = stubFromEncodedResource(enc)
		entry.encoded = enc
		entry.indexes = idx
		s.resources[k] = entry
		out.ReindexedResources++
		out.ByResourceType[entry.stub.resType]++
	}
	return out, nil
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
