package store

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const hybridOutboxNamespace = "hybrid_replication_outbox"

type replicationOutboxEntry struct {
	Op         string    `json:"op"` // "write" or "delete"
	TenantID   string    `json:"tenantId"`
	ResType    string    `json:"resType"`
	ResID      string    `json:"resId"`
	Version    int       `json:"version,omitempty"`
	EnqueuedAt time.Time `json:"enqueuedAt"`
}

// ReplayedOutboxEntries returns the cumulative number of replication outbox
// entries drained successfully to the analytical replica.
func (h *HybridStore) ReplayedOutboxEntries() uint64 {
	return h.replayedOutboxEntries.Load()
}

func (h *HybridStore) enqueueReplicationOutbox(ctx context.Context, op, tenantID, resType, resID string, ver int) {
	if h == nil || IsNil(h.primary) || resType == "" || resID == "" {
		return
	}
	now := time.Now().UTC()
	entry := replicationOutboxEntry{
		Op:         op,
		TenantID:   tenantID,
		ResType:    resType,
		ResID:      resID,
		Version:    ver,
		EnqueuedAt: now,
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	outboxCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err = h.primary.PutClusterState(outboxCtx, ClusterStateRecord{
		Namespace:    hybridOutboxNamespace,
		Key:          tenantID + "|" + resType + "|" + resID,
		TenantID:     tenantID,
		SecondaryKey: resType + "/" + resID,
		Value:        raw,
		UpdatedAt:    now,
	})
	if err == nil {
		h.hasPendingOutbox.Store(true)
	}
}

func (h *HybridStore) clearReplicationOutboxEntry(ctx context.Context, key string) {
	if h == nil || IsNil(h.primary) || !h.hasPendingOutbox.Load() || key == "" {
		return
	}
	outboxCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = h.primary.DeleteClusterState(outboxCtx, hybridOutboxNamespace, key)
}

// PendingOutboxCount returns the number of durable replication retry entries
// currently waiting in the primary store's outbox (scoped to tenantID when non-empty).
func (h *HybridStore) PendingOutboxCount(ctx context.Context, tenantID string) (int, error) {
	if h == nil || IsNil(h.primary) {
		return 0, nil
	}
	states, err := h.primary.ListClusterStates(ctx, hybridOutboxNamespace, tenantID)
	if err != nil {
		return 0, err
	}
	return len(states), nil
}

// ReplayReplicationOutbox drains durable replication retry entries from the
// primary store into the analytical replica by reading each resource's current
// authoritative state from the primary store.
func (h *HybridStore) ReplayReplicationOutbox(ctx context.Context, tenantID string) (replayed int, remaining int, err error) {
	if h == nil || IsNil(h.primary) || IsNil(h.replica) {
		return 0, 0, nil
	}
	states, lErr := h.primary.ListClusterStates(ctx, hybridOutboxNamespace, tenantID)
	if lErr != nil {
		return 0, 0, lErr
	}
	if len(states) == 0 {
		if tenantID == "" {
			h.hasPendingOutbox.Store(false)
		}
		return 0, 0, nil
	}

	var firstErr error
	for idx, st := range states {
		if cErr := ctx.Err(); cErr != nil {
			remaining += len(states) - idx
			if firstErr == nil {
				firstErr = cErr
			}
			break
		}
		var entry replicationOutboxEntry
		if uErr := json.Unmarshal(st.Value, &entry); uErr != nil {
			// Drop corrupt entries so they never permanently poison the outbox.
			_, _ = h.primary.DeleteClusterState(ctx, hybridOutboxNamespace, st.Key)
			continue
		}
		rec, rErr := h.primary.ReadResourceWithMeta(ctx, entry.TenantID, entry.ResType, entry.ResID)
		switch {
		case errors.Is(rErr, ErrNotFound) || errors.Is(rErr, ErrResourceDeleted) || (rErr == nil && rec != nil && rec.IsDeleted):
			ver := entry.Version
			if rec != nil && rec.ResVersion > ver {
				ver = rec.ResVersion
			}
			key, unlock := h.lockReplicationStripe(entry.TenantID, entry.ResType, entry.ResID)
			var dErr error
			if h.canApplyReplicatedVersion(key, ver) {
				_, dErr = h.replica.DeleteResourceWithMeta(ctx, entry.TenantID, entry.ResType, entry.ResID)
				if errors.Is(dErr, ErrNotFound) || errors.Is(dErr, ErrResourceDeleted) {
					dErr = nil
				}
				if dErr == nil {
					h.replicatedDeletes.Add(1)
					h.recordReplicatedVersion(key, ver)
				} else {
					h.replicationErrors.Add(1)
				}
			}
			unlock()
			if dErr != nil {
				remaining++
				if firstErr == nil {
					firstErr = dErr
				}
				continue
			}
			_, _ = h.primary.DeleteClusterState(ctx, hybridOutboxNamespace, st.Key)
			replayed++
			h.replayedOutboxEntries.Add(1)
		case rErr != nil:
			remaining++
			if firstErr == nil {
				firstErr = rErr
			}
		case rec != nil:
			repIn := h.buildReplicaInput(ResourceInput{
				TenantID: entry.TenantID,
				ResType:  entry.ResType,
				ResID:    entry.ResID,
			}, rec)
			key, unlock := h.lockReplicationStripe(repIn.TenantID, repIn.ResType, repIn.ResID)
			var wErr error
			if h.canApplyReplicatedVersion(key, rec.ResVersion) {
				_, wErr = h.replica.WriteResourceWithMeta(ctx, repIn)
				if wErr == nil {
					h.replicatedWrites.Add(1)
					h.recordReplicatedVersion(key, rec.ResVersion)
				} else {
					h.replicationErrors.Add(1)
				}
			}
			unlock()
			if wErr != nil {
				remaining++
				if firstErr == nil {
					firstErr = wErr
				}
				continue
			}
			_, _ = h.primary.DeleteClusterState(ctx, hybridOutboxNamespace, st.Key)
			replayed++
			h.replayedOutboxEntries.Add(1)
		}
	}

	if tenantID == "" && remaining == 0 {
		h.hasPendingOutbox.Store(false)
	}
	return replayed, remaining, firstErr
}

// StartOutboxReplayWorker starts a background goroutine that drains any
// pre-existing durable outbox entries immediately and then periodically retries
// pending entries whenever replication failures have occurred. The returned
// stop function is idempotent and waits for the worker goroutine to exit.
func (h *HybridStore) StartOutboxReplayWorker(ctx context.Context, interval time.Duration) func() {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = h.ReplayReplicationOutbox(wCtx, "")
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-wCtx.Done():
				return
			case <-ticker.C:
				if h.hasPendingOutbox.Load() {
					_, _, _ = h.ReplayReplicationOutbox(wCtx, "")
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}
