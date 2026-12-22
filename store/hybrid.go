package store

import (
	"context"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Compile-time interface assertions.
var (
	_ Store             = (*HybridStore)(nil)
	_ AnalyticalStore   = (*HybridStore)(nil)
	_ PatientReassigner = (*HybridStore)(nil)
)

// HybridStore combines a transactional OLTP primary Store (e.g. *postgres.Store) with a
// columnar/analytical replica Store (e.g. *doris.Store or *sqlite.Store).
//
// All committed operational mutations on the primary store (creates, updates, conditional
// writes, transaction bundles, deletes, purges, expunges, reindexes, and audit events)
// are automatically replicated to the analytical store with extracted search indexes,
// while transactional point reads and OLTP searches execute against the primary store
// and analytical workloads (Observation/$stats, Bulk $export, cohort counts) execute
// against the analytical replica.
const defaultMaxTrackedReplicationVersions = 65536

type HybridStore struct {
	primary               Store
	replica               Store
	analytical            AnalyticalStore
	extractors            map[string]IndexExtractorFunc
	repStripes            [64]sync.Mutex
	repVerMu              sync.Mutex
	lastRepVer            map[string]int
	repVerOrder           []string
	maxRepVerEntries      int
	replicatedWrites      atomic.Uint64
	replicatedDeletes     atomic.Uint64
	replicationErrors     atomic.Uint64
	syncedResources       atomic.Uint64
	lastSyncUnixNano      atomic.Int64
	hasPendingOutbox      atomic.Bool
	replayedOutboxEntries atomic.Uint64
}

// NewHybridStore creates a new HybridStore backed by primary (OLTP) and replica (OLAP).
func NewHybridStore(primary Store, replica Store) *HybridStore {
	var analytical AnalyticalStore
	if as, ok := replica.(AnalyticalStore); ok && !IsNil(as) {
		analytical = as
	}
	return &HybridStore{
		primary:    primary,
		replica:    replica,
		analytical: analytical,
		extractors: DefaultIndexExtractors(),
		lastRepVer: make(map[string]int),
	}
}

// Primary returns the underlying transactional OLTP primary store.
func (h *HybridStore) Primary() Store {
	return h.primary
}

// Replica returns the underlying analytical replica store.
func (h *HybridStore) Replica() Store {
	return h.replica
}

// ReplicatedWrites returns the total number of resource writes replicated to the analytical store.
func (h *HybridStore) ReplicatedWrites() uint64 {
	return h.replicatedWrites.Load()
}

// ReplicatedDeletes returns the total number of resource deletes/purges replicated to the analytical store.
func (h *HybridStore) ReplicatedDeletes() uint64 {
	return h.replicatedDeletes.Load()
}

// ReplicationErrors returns the total number of replication errors encountered on the analytical store.
func (h *HybridStore) ReplicationErrors() uint64 {
	return h.replicationErrors.Load()
}

// SyncedResources returns the cumulative number of resources backfilled via SyncTenant.
func (h *HybridStore) SyncedResources() uint64 {
	return h.syncedResources.Load()
}

// LastSyncTime returns the UTC timestamp of the most recent completed SyncTenant run, or zero time.
func (h *HybridStore) LastSyncTime() time.Time {
	ns := h.lastSyncUnixNano.Load()
	if ns <= 0 {
		return time.Time{}
	}
	return time.Unix(0, ns).UTC()
}

// SyncTenant backfills all active resources for tenantID from the primary operational store
// into the analytical replica store in multi-row batches, extracting search indexes automatically.
func (h *HybridStore) SyncTenant(ctx context.Context, tenantID string) (int, error) {
	if h == nil || IsNil(h.primary) || IsNil(h.replica) {
		return 0, nil
	}
	const batchSize = 250
	var batch []ResourceInput
	synced := 0

	flushBatch := func() error {
		if len(batch) == 0 {
			return nil
		}
		wErr := h.replica.WriteBatch(ctx, batch)
		h.recordWriteReplication(wErr, uint64(len(batch)))
		if wErr != nil {
			return wErr
		}
		synced += len(batch)
		h.syncedResources.Add(uint64(len(batch)))
		batch = batch[:0]
		return nil
	}

	err := h.primary.StreamExportResources(ctx, ExportParams{TenantID: tenantID}, func(sr SearchResult) error {
		repIn := h.ensureSearchIndexes(ResourceInput{
			TenantID:      tenantID,
			ResType:       sr.ResType,
			ResID:         sr.ResID,
			ResourceProto: sr.ResourceProto,
			CreateOnly:    false,
		})
		batch = append(batch, repIn)
		if len(batch) >= batchSize {
			return flushBatch()
		}
		return nil
	})
	if err != nil {
		return synced, err
	}
	if err := flushBatch(); err != nil {
		return synced, err
	}
	h.lastSyncUnixNano.Store(time.Now().UTC().UnixNano())
	return synced, nil
}

func (h *HybridStore) recordWriteReplication(err error, count uint64) {
	if err != nil {
		h.replicationErrors.Add(1)
		return
	}
	h.replicatedWrites.Add(count)
}

func (h *HybridStore) recordDeleteReplication(err error, count uint64) {
	if err != nil {
		h.replicationErrors.Add(1)
		return
	}
	h.replicatedDeletes.Add(count)
}

func (h *HybridStore) ensureSearchIndexes(in ResourceInput) ResourceInput {
	if in.SearchIndexes == nil && len(in.ResourceProto) > 0 && h.extractors != nil {
		if ext, ok := h.extractors[in.ResType]; ok {
			if idx, err := ext(in.TenantID, in.ResID, in.ResourceProto); err == nil {
				in.SearchIndexes = idx
			}
		}
	}
	return in
}

func (h *HybridStore) stripeIndex(key string) int {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(key))
	return int(hasher.Sum32() % uint32(len(h.repStripes)))
}

func (h *HybridStore) lockReplicationStripe(tenantID, resType, resID string) (string, func()) {
	key := tenantID + "|" + resType + "|" + resID
	idx := h.stripeIndex(key)
	h.repStripes[idx].Lock()
	return key, h.repStripes[idx].Unlock
}

func (h *HybridStore) lockReplicationStripes(keys []string) func() {
	if len(keys) == 0 {
		return func() {}
	}
	seen := make(map[int]struct{}, len(keys))
	indices := make([]int, 0, len(keys))
	for _, k := range keys {
		idx := h.stripeIndex(k)
		if _, ok := seen[idx]; !ok {
			seen[idx] = struct{}{}
			indices = append(indices, idx)
		}
	}
	sort.Ints(indices)
	for _, idx := range indices {
		h.repStripes[idx].Lock()
	}
	return func() {
		for i := len(indices) - 1; i >= 0; i-- {
			h.repStripes[indices[i]].Unlock()
		}
	}
}

func (h *HybridStore) canApplyReplicatedVersion(key string, ver int) bool {
	if ver <= 0 {
		return true
	}
	h.repVerMu.Lock()
	defer h.repVerMu.Unlock()
	if h.lastRepVer == nil {
		return true
	}
	return ver >= h.lastRepVer[key]
}

func (h *HybridStore) recordReplicatedVersion(key string, ver int) {
	if ver <= 0 {
		return
	}
	h.repVerMu.Lock()
	defer h.repVerMu.Unlock()
	if h.lastRepVer == nil {
		h.lastRepVer = make(map[string]int)
	}
	if prev, exists := h.lastRepVer[key]; exists {
		if ver > prev {
			h.lastRepVer[key] = ver
		}
		return
	}
	capEntries := h.maxRepVerEntries
	if capEntries <= 0 {
		capEntries = defaultMaxTrackedReplicationVersions
	}
	for len(h.lastRepVer) >= capEntries && len(h.repVerOrder) > 0 {
		evict := h.repVerOrder[0]
		h.repVerOrder = h.repVerOrder[1:]
		delete(h.lastRepVer, evict)
	}
	if len(h.lastRepVer) >= capEntries {
		clear(h.lastRepVer)
		h.repVerOrder = nil
	}
	h.lastRepVer[key] = ver
	h.repVerOrder = append(h.repVerOrder, key)
}

func (h *HybridStore) clearReplicatedVersions(tenantID, resType, resID string) {
	h.repVerMu.Lock()
	defer h.repVerMu.Unlock()
	if len(h.lastRepVer) == 0 {
		h.repVerOrder = nil
		return
	}
	if tenantID != "" && resType != "" && resID != "" {
		target := tenantID + "|" + resType + "|" + resID
		delete(h.lastRepVer, target)
		filtered := h.repVerOrder[:0]
		for _, k := range h.repVerOrder {
			if k != target {
				filtered = append(filtered, k)
			}
		}
		h.repVerOrder = filtered
		return
	}
	if tenantID == "" {
		clear(h.lastRepVer)
		h.repVerOrder = nil
		return
	}
	prefix := tenantID + "|"
	if resType != "" {
		prefix = tenantID + "|" + resType + "|"
	}
	for k := range h.lastRepVer {
		if strings.HasPrefix(k, prefix) {
			delete(h.lastRepVer, k)
		}
	}
	filtered := h.repVerOrder[:0]
	for _, k := range h.repVerOrder {
		if !strings.HasPrefix(k, prefix) {
			filtered = append(filtered, k)
		}
	}
	h.repVerOrder = filtered
}

func (h *HybridStore) buildReplicaInput(baseInput ResourceInput, rec *ResourceRecord) ResourceInput {
	repIn := ResourceInput{
		TenantID:      rec.TenantID,
		ResType:       rec.ResType,
		ResID:         rec.ResID,
		ResourceProto: rec.ResourceProto,
		SearchIndexes: baseInput.SearchIndexes,
		CreateOnly:    false,
	}
	if repIn.TenantID == "" {
		repIn.TenantID = baseInput.TenantID
	}
	if repIn.ResType == "" {
		repIn.ResType = baseInput.ResType
	}
	if repIn.ResID == "" {
		repIn.ResID = baseInput.ResID
	}
	if len(repIn.ResourceProto) == 0 {
		repIn.ResourceProto = baseInput.ResourceProto
	}
	return h.ensureSearchIndexes(repIn)
}

func (h *HybridStore) replicateRecord(ctx context.Context, baseInput ResourceInput, rec *ResourceRecord) {
	if IsNil(h.replica) || rec == nil {
		return
	}
	repIn := h.buildReplicaInput(baseInput, rec)

	key, unlock := h.lockReplicationStripe(repIn.TenantID, repIn.ResType, repIn.ResID)
	defer unlock()
	if !h.canApplyReplicatedVersion(key, rec.ResVersion) {
		return
	}
	_, err := h.replica.WriteResourceWithMeta(ctx, repIn)
	h.recordWriteReplication(err, 1)
	if err == nil {
		h.recordReplicatedVersion(key, rec.ResVersion)
		h.clearReplicationOutboxEntry(ctx, key)
	} else {
		h.enqueueReplicationOutbox(ctx, "write", repIn.TenantID, repIn.ResType, repIn.ResID, rec.ResVersion)
	}
}

func (h *HybridStore) replicateDeleteWithMeta(ctx context.Context, tenantID, resType, resID string, ver int) {
	if IsNil(h.replica) || resID == "" {
		return
	}
	key, unlock := h.lockReplicationStripe(tenantID, resType, resID)
	defer unlock()
	if !h.canApplyReplicatedVersion(key, ver) {
		return
	}
	_, rErr := h.replica.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
	h.recordDeleteReplication(rErr, 1)
	if rErr == nil {
		h.recordReplicatedVersion(key, ver)
		h.clearReplicationOutboxEntry(ctx, key)
	} else {
		h.enqueueReplicationOutbox(ctx, "delete", tenantID, resType, resID, ver)
	}
}

// Ping checks connectivity to both the primary store and the analytical replica.
func (h *HybridStore) Ping(ctx context.Context) error {
	if err := h.primary.Ping(ctx); err != nil {
		return err
	}
	if !IsNil(h.replica) {
		return h.replica.Ping(ctx)
	}
	return nil
}
