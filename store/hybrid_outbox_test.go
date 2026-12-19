package store_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/sqlite"
)

type failingReplicaStore struct {
	store.Store
	failWrite  atomic.Bool
	failDelete atomic.Bool
	failBatch  atomic.Bool
}

func (f *failingReplicaStore) WriteResourceWithMeta(ctx context.Context, in store.ResourceInput) (*store.ResourceRecord, error) {
	if f.failWrite.Load() {
		return nil, errors.New("replica write unavailable")
	}
	return f.Store.WriteResourceWithMeta(ctx, in)
}

func (f *failingReplicaStore) WriteBatch(ctx context.Context, inputs []store.ResourceInput) error {
	if f.failBatch.Load() {
		return errors.New("replica batch unavailable")
	}
	return f.Store.WriteBatch(ctx, inputs)
}

func (f *failingReplicaStore) DeleteResource(ctx context.Context, tenantID, resType, resID string) error {
	if f.failDelete.Load() {
		return errors.New("replica delete unavailable")
	}
	return f.Store.DeleteResource(ctx, tenantID, resType, resID)
}

func (f *failingReplicaStore) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	if f.failDelete.Load() {
		return nil, errors.New("replica delete unavailable")
	}
	return f.Store.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
}

func TestHybridStore_OutboxCoalesceAndReplay(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	repBase := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &failingReplicaStore{Store: repBase}
	hyb := store.NewHybridStore(primary, replica)

	replica.failWrite.Store(true)
	v1 := buildHybridPatientProto(t, "ob-p1", "FirstFamily")
	v2 := buildHybridPatientProto(t, "ob-p1", "SecondFamily")

	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-p1",
		ResourceProto: v1,
	}))
	cnt, err := hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 1, cnt)

	// Update to v2 while replica is still down: entry coalesces to 1 row.
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-p1",
		ResourceProto: v2,
	}))
	cnt, err = hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 1, cnt)

	// Replica still does not have ob-p1.
	_, err = repBase.ReadResource(ctx, "t-ob", "Patient", "ob-p1")
	require.ErrorIs(t, err, store.ErrNotFound)

	// Recover replica and replay: authoritative v2 is synced.
	replica.failWrite.Store(false)
	replayed, remaining, rErr := hyb.ReplayReplicationOutbox(ctx, "")
	require.NoError(t, rErr)
	assert.Equal(t, 1, replayed)
	assert.Equal(t, 0, remaining)
	assert.Equal(t, uint64(1), hyb.ReplayedOutboxEntries())

	cnt, err = hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 0, cnt)

	got, err := repBase.ReadResource(ctx, "t-ob", "Patient", "ob-p1")
	require.NoError(t, err)
	assert.Equal(t, v2, got)
}

func TestHybridStore_OutboxDeleteReplay(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	repBase := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &failingReplicaStore{Store: repBase}
	hyb := store.NewHybridStore(primary, replica)

	pat := buildHybridPatientProto(t, "ob-del-1", "DeleteMe")
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-del-1",
		ResourceProto: pat,
	}))

	// Fail delete replication; outbox records it.
	replica.failDelete.Store(true)
	_, err := hyb.DeleteResourceWithMeta(ctx, "t-ob", "Patient", "ob-del-1")
	require.NoError(t, err)
	cnt, err := hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 1, cnt)

	// Also queue a delete for a resource absent on replica to test ErrNotFound idempotency.
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-del-2",
		ResourceProto: buildHybridPatientProto(t, "ob-del-2", "AbsentOnRep"),
	}))
	require.NoError(t, repBase.DeleteResource(ctx, "t-ob", "Patient", "ob-del-2"))
	require.NoError(t, hyb.DeleteResource(ctx, "t-ob", "Patient", "ob-del-2"))

	// Recover replica and replay both deletes.
	replica.failDelete.Store(false)
	replayed, remaining, rErr := hyb.ReplayReplicationOutbox(ctx, "")
	require.NoError(t, rErr)
	assert.Equal(t, 2, replayed)
	assert.Equal(t, 0, remaining)

	_, err = repBase.ReadResource(ctx, "t-ob", "Patient", "ob-del-1")
	assert.ErrorIs(t, err, store.ErrResourceDeleted)
	cnt, err = hyb.PendingOutboxCount(ctx, "")
	require.NoError(t, err)
	assert.Equal(t, 0, cnt)
}

func TestHybridStore_OutboxTransactionBundleReplay(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	repBase := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &failingReplicaStore{Store: repBase}
	hyb := store.NewHybridStore(primary, replica)

	replica.failBatch.Store(true)
	ops := []store.BundleOperation{
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-ob",
				ResType:       "Patient",
				ResID:         "ob-tx-1",
				ResourceProto: buildHybridPatientProto(t, "ob-tx-1", "TxOne"),
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-ob",
				ResType:       "Patient",
				ResID:         "ob-tx-2",
				ResourceProto: buildHybridPatientProto(t, "ob-tx-2", "TxTwo"),
			},
		},
	}
	_, err := hyb.ExecuteTransactionBundle(ctx, ops)
	require.NoError(t, err)

	cnt, err := hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 2, cnt)

	replica.failBatch.Store(false)
	replayed, remaining, rErr := hyb.ReplayReplicationOutbox(ctx, "t-ob")
	require.NoError(t, rErr)
	assert.Equal(t, 2, replayed)
	assert.Equal(t, 0, remaining)

	for _, id := range []string{"ob-tx-1", "ob-tx-2"} {
		_, err := repBase.ReadResource(ctx, "t-ob", "Patient", id)
		require.NoError(t, err, "expected %s replicated after replay", id)
	}
}

func TestHybridStore_LiveWriteClearsPendingOutbox(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	repBase := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &failingReplicaStore{Store: repBase}
	hyb := store.NewHybridStore(primary, replica)

	replica.failWrite.Store(true)
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-live-1",
		ResourceProto: buildHybridPatientProto(t, "ob-live-1", "FailV1"),
	}))
	cnt, err := hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 1, cnt)

	replica.failWrite.Store(false)
	v2 := buildHybridPatientProto(t, "ob-live-1", "LiveV2")
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-live-1",
		ResourceProto: v2,
	}))

	cnt, err = hyb.PendingOutboxCount(ctx, "t-ob")
	require.NoError(t, err)
	assert.Equal(t, 0, cnt)
}

func TestHybridStore_OutboxReplayWorkerAndCorruptEntry(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	repBase := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &failingReplicaStore{Store: repBase}
	hyb := store.NewHybridStore(primary, replica)

	// Seed a corrupt entry directly to verify self-healing cleanup.
	_, err := primary.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: "hybrid_replication_outbox",
		Key:       "t-ob|Patient|corrupt",
		TenantID:  "t-ob",
		Value:     []byte("{not-json"),
	})
	require.NoError(t, err)

	replica.failWrite.Store(true)
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-ob",
		ResType:       "Patient",
		ResID:         "ob-bg-1",
		ResourceProto: buildHybridPatientProto(t, "ob-bg-1", "WorkerPatient"),
	}))

	stop := hyb.StartOutboxReplayWorker(ctx, 20*time.Millisecond)
	defer func() {
		stop()
		stop() // idempotent
	}()

	// Once replica recovers, worker drains automatically.
	replica.failWrite.Store(false)
	require.Eventually(t, func() bool {
		cnt, pErr := hyb.PendingOutboxCount(ctx, "")
		return pErr == nil && cnt == 0
	}, 2*time.Second, 15*time.Millisecond)

	_, err = repBase.ReadResource(ctx, "t-ob", "Patient", "ob-bg-1")
	require.NoError(t, err)
	assert.Equal(t, uint64(1), hyb.ReplayedOutboxEntries())
}
