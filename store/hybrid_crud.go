package store

import (
	"context"
	"strings"
	"time"
)

// WriteResource writes to the primary store and replicates the committed state to the analytical store.
func (h *HybridStore) WriteResource(ctx context.Context, input ResourceInput) error {
	rec, err := h.primary.WriteResourceWithMeta(ctx, input)
	if err != nil {
		return err
	}
	h.replicateRecord(ctx, input, rec)
	return nil
}

// WriteResourceWithMeta writes to the primary store and replicates the committed state to the analytical store.
func (h *HybridStore) WriteResourceWithMeta(ctx context.Context, input ResourceInput) (*ResourceRecord, error) {
	rec, err := h.primary.WriteResourceWithMeta(ctx, input)
	if err != nil {
		return nil, err
	}
	h.replicateRecord(ctx, input, rec)
	return rec, nil
}

// WriteBatch writes a batch of resources to the primary store and replicates to the analytical store.
func (h *HybridStore) WriteBatch(ctx context.Context, inputs []ResourceInput) error {
	if err := h.primary.WriteBatch(ctx, inputs); err != nil {
		return err
	}
	if !IsNil(h.replica) && len(inputs) > 0 {
		repInputs := make([]ResourceInput, len(inputs))
		for i, in := range inputs {
			in.CreateOnly = false
			in.ExpectedVersion = 0
			repInputs[i] = h.ensureSearchIndexes(in)
		}
		err := h.replica.WriteBatch(ctx, repInputs)
		h.recordWriteReplication(err, uint64(len(repInputs)))
		if err != nil {
			for _, in := range repInputs {
				h.enqueueReplicationOutbox(ctx, "write", in.TenantID, in.ResType, in.ResID, 0)
			}
		} else if h.hasPendingOutbox.Load() {
			for _, in := range repInputs {
				h.clearReplicationOutboxEntry(ctx, in.TenantID+"|"+in.ResType+"|"+in.ResID)
			}
		}
	}
	return nil
}

// ConditionalCreateResource executes conditional create on the primary store and replicates if created.
func (h *HybridStore) ConditionalCreateResource(ctx context.Context, input ResourceInput, condParams SearchParams) (*ResourceRecord, bool, error) {
	rec, created, err := h.primary.ConditionalCreateResource(ctx, input, condParams)
	if err != nil {
		return nil, false, err
	}
	if created && rec != nil {
		h.replicateRecord(ctx, input, rec)
	}
	return rec, created, nil
}

// ConditionalUpdateResource executes conditional update on the primary store and replicates the updated record.
func (h *HybridStore) ConditionalUpdateResource(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	buildInput func(matchedID string, isExisting bool) (ResourceInput, error),
) (*ResourceRecord, error) {
	var capturedInput ResourceInput
	rec, err := h.primary.ConditionalUpdateResource(ctx, tenantID, resType, condParams, func(matchedID string, isExisting bool) (ResourceInput, error) {
		in, bErr := buildInput(matchedID, isExisting)
		if bErr == nil {
			capturedInput = in
		}
		return in, bErr
	})
	if err != nil {
		return nil, err
	}
	h.replicateRecord(ctx, capturedInput, rec)
	return rec, nil
}

// ConditionalDeleteResource executes conditional delete on the primary store and replicates the soft-delete.
func (h *HybridStore) ConditionalDeleteResource(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	verifyMatch func(matchedID string) error,
) (*ResourceRecord, error) {
	rec, err := h.primary.ConditionalDeleteResource(ctx, tenantID, resType, condParams, verifyMatch)
	if err != nil {
		return nil, err
	}
	if !IsNil(h.replica) && rec != nil && rec.ResID != "" {
		h.replicateDeleteWithMeta(ctx, tenantID, resType, rec.ResID, rec.ResVersion)
	}
	return rec, nil
}

// ConditionalDeleteResources executes multi-resource conditional delete on the primary store and replicates to the replica.
func (h *HybridStore) ConditionalDeleteResources(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	maxCount int,
	verifyMatch func(matchedID string) error,
) ([]ResourceRecord, error) {
	recs, err := h.primary.ConditionalDeleteResources(ctx, tenantID, resType, condParams, maxCount, verifyMatch)
	if err != nil {
		return nil, err
	}
	if !IsNil(h.replica) {
		for _, rec := range recs {
			if rec.ResID != "" {
				h.replicateDeleteWithMeta(ctx, tenantID, resType, rec.ResID, rec.ResVersion)
			}
		}
	}
	return recs, nil
}

// ExecuteTransactionBundle executes an atomic transaction bundle on the primary store and replicates all committed operations.
func (h *HybridStore) ExecuteTransactionBundle(ctx context.Context, ops []BundleOperation) ([]BundleOpResult, error) {
	results, err := h.primary.ExecuteTransactionBundle(ctx, ops)
	if err != nil {
		return nil, err
	}
	if !IsNil(h.replica) {
		type repBatchMeta struct {
			key string
			ver int
		}
		var batch []ResourceInput
		var batchMeta []repBatchMeta
		batchKeys := make(map[string]struct{})

		flushBatch := func() {
			if len(batch) == 0 {
				return
			}
			keys := make([]string, len(batchMeta))
			for i, m := range batchMeta {
				keys[i] = m.key
			}
			unlock := h.lockReplicationStripes(keys)
			toWrite := make([]ResourceInput, 0, len(batch))
			toRecord := make([]repBatchMeta, 0, len(batchMeta))
			for i, m := range batchMeta {
				if h.canApplyReplicatedVersion(m.key, m.ver) {
					toWrite = append(toWrite, batch[i])
					toRecord = append(toRecord, m)
				}
			}
			if len(toWrite) > 0 {
				wErr := h.replica.WriteBatch(ctx, toWrite)
				h.recordWriteReplication(wErr, uint64(len(toWrite)))
				if wErr == nil {
					for _, m := range toRecord {
						h.recordReplicatedVersion(m.key, m.ver)
						h.clearReplicationOutboxEntry(ctx, m.key)
					}
				} else {
					for i, in := range toWrite {
						h.enqueueReplicationOutbox(ctx, "write", in.TenantID, in.ResType, in.ResID, toRecord[i].ver)
					}
				}
			}
			unlock()
			batch = batch[:0]
			batchMeta = batchMeta[:0]
			clear(batchKeys)
		}

		for i, op := range ops {
			if op.OpType == BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
				flushBatch()
				resID := op.Input.ResID
				ver := 0
				if i < len(results) {
					if results[i].ResID != "" {
						resID = results[i].ResID
					}
					ver = results[i].ResVersion
				}
				if resID != "" {
					h.replicateDeleteWithMeta(ctx, op.Input.TenantID, op.Input.ResType, resID, ver)
				}
				continue
			}
			if i < len(results) && results[i].Record != nil {
				if op.IfNoneExist != nil && !results[i].Created {
					// Primary kept the existing resource (no-op conditional create); avoid rewriting the replica.
					continue
				}
				base := op.Input
				if op.ConditionalParams != nil && results[i].Record.ResID != op.Input.ResID {
					// Conditional update resolved to a matched stored ID; re-extract indexes from the committed record.
					base.SearchIndexes = nil
				}
				repIn := h.buildReplicaInput(base, results[i].Record)
				key := repIn.TenantID + "|" + repIn.ResType + "|" + repIn.ResID
				if _, dup := batchKeys[key]; dup {
					flushBatch()
				}
				batch = append(batch, repIn)
				batchMeta = append(batchMeta, repBatchMeta{key: key, ver: results[i].Record.ResVersion})
				batchKeys[key] = struct{}{}
			}
		}
		flushBatch()
	}
	return results, nil
}

// ReadResource reads from the primary operational store.
func (h *HybridStore) ReadResource(ctx context.Context, tenantID, resType, resID string) ([]byte, error) {
	return h.primary.ReadResource(ctx, tenantID, resType, resID)
}

// ReadResourceWithMeta reads from the primary operational store.
func (h *HybridStore) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*ResourceRecord, error) {
	return h.primary.ReadResourceWithMeta(ctx, tenantID, resType, resID)
}

// ReadResourceVersion reads a specific historical version from the primary operational store.
func (h *HybridStore) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*ResourceRecord, error) {
	return h.primary.ReadResourceVersion(ctx, tenantID, resType, resID, version)
}

// ListResourceHistory lists instance history from the primary operational store.
func (h *HybridStore) ListResourceHistory(ctx context.Context, tenantID, resType, resID string, limit, offset int) ([]ResourceRecord, int, error) {
	return h.primary.ListResourceHistory(ctx, tenantID, resType, resID, limit, offset)
}

// ListHistory lists history from the primary operational store.
func (h *HybridStore) ListHistory(ctx context.Context, tenantID, resType, resID string, since *time.Time, limit, offset int) ([]ResourceRecord, int, error) {
	return h.primary.ListHistory(ctx, tenantID, resType, resID, since, limit, offset)
}

// ListHistoryWithParams lists history with filter parameters from the primary operational store.
func (h *HybridStore) ListHistoryWithParams(ctx context.Context, params HistoryParams) ([]ResourceRecord, int, error) {
	return h.primary.ListHistoryWithParams(ctx, params)
}

// DeleteResource soft-deletes a resource on the primary store and replicates to the analytical store.
func (h *HybridStore) DeleteResource(ctx context.Context, tenantID, resType, resID string) error {
	if err := h.primary.DeleteResource(ctx, tenantID, resType, resID); err != nil {
		return err
	}
	if !IsNil(h.replica) {
		key, unlock := h.lockReplicationStripe(tenantID, resType, resID)
		defer unlock()
		rErr := h.replica.DeleteResource(ctx, tenantID, resType, resID)
		h.recordDeleteReplication(rErr, 1)
		if rErr != nil {
			h.enqueueReplicationOutbox(ctx, "delete", tenantID, resType, resID, 0)
		} else {
			h.clearReplicationOutboxEntry(ctx, key)
		}
	}
	return nil
}

// DeleteResourceWithMeta soft-deletes a resource on the primary store and replicates to the analytical store.
func (h *HybridStore) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*ResourceRecord, error) {
	rec, err := h.primary.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
	if err != nil {
		return nil, err
	}
	ver := 0
	if rec != nil {
		ver = rec.ResVersion
	}
	h.replicateDeleteWithMeta(ctx, tenantID, resType, resID, ver)
	return rec, nil
}

// DeleteResourceWithExpectedVersion performs version-checked delete on the primary store and replicates to the analytical store.
func (h *HybridStore) DeleteResourceWithExpectedVersion(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*ResourceRecord, error) {
	rec, err := h.primary.DeleteResourceWithExpectedVersion(ctx, tenantID, resType, resID, expectedVersion)
	if err != nil {
		return nil, err
	}
	ver := 0
	if rec != nil {
		ver = rec.ResVersion
	}
	h.replicateDeleteWithMeta(ctx, tenantID, resType, resID, ver)
	return rec, nil
}

// PurgePatientCompartment purges a patient compartment on both the primary and analytical stores.
func (h *HybridStore) PurgePatientCompartment(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]ResourceRecord, error) {
	recs, err := h.primary.PurgePatientCompartment(ctx, tenantID, patientID, hardExpunge)
	if err != nil {
		return nil, err
	}
	if hardExpunge {
		for _, rec := range recs {
			h.clearReplicatedVersions(tenantID, rec.ResType, rec.ResID)
		}
	}
	if !IsNil(h.replica) {
		_, rErr := h.replica.PurgePatientCompartment(ctx, tenantID, patientID, hardExpunge)
		h.recordDeleteReplication(rErr, uint64(len(recs)))
	}
	return recs, nil
}

// ExpungeResources hard-deletes resources on both the primary and analytical stores.
func (h *HybridStore) ExpungeResources(ctx context.Context, params ExpungeParams) (int, error) {
	n, err := h.primary.ExpungeResources(ctx, params)
	if err != nil {
		return 0, err
	}
	h.clearReplicatedVersions(params.TenantID, params.ResType, params.ResID)
	if !IsNil(h.replica) {
		_, rErr := h.replica.ExpungeResources(ctx, params)
		h.recordDeleteReplication(rErr, uint64(n))
	}
	return n, nil
}

// Reindex re-extracts search indexes on both the primary and analytical stores.
func (h *HybridStore) Reindex(ctx context.Context, params ReindexParams) (*ReindexResult, error) {
	res, err := h.primary.Reindex(ctx, params)
	if err != nil {
		return nil, err
	}
	if !IsNil(h.replica) {
		_, _ = h.replica.Reindex(ctx, params)
	}
	return res, nil
}
