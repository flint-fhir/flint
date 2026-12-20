package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/sqlite"
)

func buildHybridPatientProto(t *testing.T, id, family string) []byte {
	t.Helper()
	p := &patpb.Patient{
		Id: &dtpb.Id{Value: id},
		Name: []*dtpb.HumanName{
			{
				Family: &dtpb.String{Value: family},
				Given:  []*dtpb.String{{Value: "HybridGiven"}},
			},
		},
	}
	b, err := proto.Marshal(p)
	require.NoError(t, err)
	return b
}

func TestHybridStore_ReplicationAndAnalyticalPushdown(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := doris.New(nil)

	hyb := store.NewHybridStore(primary, replica)
	assert.Equal(t, primary, hyb.Primary())
	assert.Equal(t, replica, hyb.Replica())
	assert.Equal(t, "doris", hyb.BackendName())
	require.NoError(t, hyb.Ping(ctx))

	// 1. WriteResource replicates automatically to Doris with auto-extracted SearchIndexes
	patBytes := buildHybridPatientProto(t, "hyb-p1", "HybridSmith")
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-hyb",
		ResType:       "Patient",
		ResID:         "hyb-p1",
		ResourceProto: patBytes,
	}))

	// Verify primary AND replica both have the resource and search index
	gotPrimary, err := hyb.ReadResource(ctx, "t-hyb", "Patient", "hyb-p1")
	require.NoError(t, err)
	assert.Equal(t, patBytes, gotPrimary)

	gotReplica, err := replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p1")
	require.NoError(t, err)
	assert.Equal(t, 1, gotReplica.ResVersion)

	srReplica, err := replica.Search(ctx, store.SearchParams{
		TenantID: "t-hyb",
		ResType:  "Patient",
		Strings:  map[string]string{"family": "HybridSmith"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, srReplica.Total)

	// 2. WriteResourceWithMeta update replicates version 2 to Doris
	recV2, err := hyb.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:        "t-hyb",
		ResType:         "Patient",
		ResID:           "hyb-p1",
		ResourceProto:   patBytes,
		ExpectedVersion: 1,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, recV2.ResVersion)

	gotReplicaV2, err := replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p1")
	require.NoError(t, err)
	assert.Equal(t, 2, gotReplicaV2.ResVersion)

	// ReadResourceVersion & History from primary
	ver1, err := hyb.ReadResourceVersion(ctx, "t-hyb", "Patient", "hyb-p1", 1)
	require.NoError(t, err)
	assert.Equal(t, 1, ver1.ResVersion)
	hist, totalHist, err := hyb.ListResourceHistory(ctx, "t-hyb", "Patient", "hyb-p1", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, totalHist)
	assert.Len(t, hist, 2)
	_, _, err = hyb.ListHistory(ctx, "t-hyb", "Patient", "hyb-p1", nil, 10, 0)
	require.NoError(t, err)
	_, _, err = hyb.ListHistoryWithParams(ctx, store.HistoryParams{TenantID: "t-hyb", ResType: "Patient", ResID: "hyb-p1"})
	require.NoError(t, err)

	// 3. WriteBatch replicates batch
	pat2 := buildHybridPatientProto(t, "hyb-p2", "BatchFamily")
	require.NoError(t, hyb.WriteBatch(ctx, []store.ResourceInput{
		{
			TenantID:      "t-hyb",
			ResType:       "Patient",
			ResID:         "hyb-p2",
			ResourceProto: pat2,
		},
	}))
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p2")
	require.NoError(t, err)

	// 4. ConditionalCreateResource, ConditionalUpdateResource, ConditionalDeleteResource, ConditionalDeleteResources
	pat3 := buildHybridPatientProto(t, "hyb-p3", "CondCreate")
	condRec, created, err := hyb.ConditionalCreateResource(ctx, store.ResourceInput{
		TenantID:      "t-hyb",
		ResType:       "Patient",
		ResID:         "hyb-p3",
		ResourceProto: pat3,
	}, store.SearchParams{
		TenantID: "t-hyb",
		ResType:  "Patient",
		Strings:  map[string]string{"family": "CondCreate"},
	})
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "hyb-p3", condRec.ResID)
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p3")
	require.NoError(t, err)

	updRec, err := hyb.ConditionalUpdateResource(ctx, "t-hyb", "Patient", store.SearchParams{
		TenantID: "t-hyb",
		ResType:  "Patient",
		ID:       "hyb-p3",
	}, func(matchedID string, isExisting bool) (store.ResourceInput, error) {
		return store.ResourceInput{
			TenantID:      "t-hyb",
			ResType:       "Patient",
			ResID:         matchedID,
			ResourceProto: pat3,
		}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 2, updRec.ResVersion)

	delCondRec, err := hyb.ConditionalDeleteResource(ctx, "t-hyb", "Patient", store.SearchParams{
		TenantID: "t-hyb",
		ResType:  "Patient",
		ID:       "hyb-p3",
	}, nil)
	require.NoError(t, err)
	assert.True(t, delCondRec.IsDeleted)
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p3")
	assert.ErrorIs(t, err, store.ErrResourceDeleted)

	// Re-create hyb-p3 and test ConditionalDeleteResources
	_, err = hyb.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-hyb",
		ResType:       "Patient",
		ResID:         "hyb-p3",
		ResourceProto: pat3,
	})
	require.NoError(t, err)
	delRecs, err := hyb.ConditionalDeleteResources(ctx, "t-hyb", "Patient", store.SearchParams{
		TenantID: "t-hyb",
		ResType:  "Patient",
		ID:       "hyb-p3",
	}, 10, nil)
	require.NoError(t, err)
	assert.Len(t, delRecs, 1)

	// 5. ExecuteTransactionBundle commit & rollback
	pat4 := buildHybridPatientProto(t, "hyb-p4", "TxCommit")
	txRes, err := hyb.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-hyb",
				ResType:       "Patient",
				ResID:         "hyb-p4",
				ResourceProto: pat4,
			},
		},
		{
			OpType: store.BundleOpDelete,
			Method: "DELETE",
			Input: store.ResourceInput{
				TenantID: "t-hyb",
				ResType:  "Patient",
				ResID:    "hyb-p2",
			},
		},
	})
	require.NoError(t, err)
	assert.Len(t, txRes, 2)
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p4")
	require.NoError(t, err)
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p2")
	assert.ErrorIs(t, err, store.ErrResourceDeleted)

	// 6. DeleteResource, DeleteResourceWithMeta, DeleteResourceWithExpectedVersion, Purge, Expunge, Reindex
	_, err = hyb.Reindex(ctx, store.ReindexParams{TenantID: "t-hyb", ResType: "Patient"})
	require.NoError(t, err)

	_, err = hyb.DeleteResourceWithExpectedVersion(ctx, "t-hyb", "Patient", "hyb-p4", 1)
	require.NoError(t, err)
	_, err = replica.ReadResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p4")
	assert.ErrorIs(t, err, store.ErrResourceDeleted)

	// Re-write hyb-p4 and test DeleteResource & DeleteResourceWithMeta
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-hyb",
		ResType:       "Patient",
		ResID:         "hyb-p4",
		ResourceProto: pat4,
	}))
	require.NoError(t, hyb.DeleteResource(ctx, "t-hyb", "Patient", "hyb-p4"))
	require.NoError(t, hyb.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-hyb",
		ResType:       "Patient",
		ResID:         "hyb-p4",
		ResourceProto: pat4,
	}))
	_, err = hyb.DeleteResourceWithMeta(ctx, "t-hyb", "Patient", "hyb-p4")
	require.NoError(t, err)

	// Expunge deleted versions
	expCount, err := hyb.ExpungeResources(ctx, store.ExpungeParams{
		TenantID:                "t-hyb",
		ResType:                 "Patient",
		ResID:                   "hyb-p4",
		ExpungeDeletedResources: true,
		ExpungePreviousVersions: true,
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, expCount, 1)

	// PurgePatientCompartment
	purged, err := hyb.PurgePatientCompartment(ctx, "t-hyb", "hyb-p1", false)
	require.NoError(t, err)
	assert.NotEmpty(t, purged)

	// 7. Read/Search/Analytical delegation methods
	_, err = hyb.Search(ctx, store.SearchParams{TenantID: "t-hyb", ResType: "Patient"})
	require.NoError(t, err)
	_, _ = hyb.PatientEverything(ctx, store.PatientEverythingParams{TenantID: "t-hyb", PatientID: "hyb-p1"})
	_, _ = hyb.EncounterEverything(ctx, store.EncounterEverythingParams{TenantID: "t-hyb", EncounterID: "e1"})
	_, _ = hyb.GroupEverything(ctx, store.GroupEverythingParams{TenantID: "t-hyb", GroupID: "g1", EmptyCohort: true})
	_, _ = hyb.BelongsToPatientCompartment(ctx, "t-hyb", "Patient", "hyb-p1", "hyb-p1")
	_, _ = hyb.SearchPatientMatchCandidates(ctx, store.PatientMatchCandidateParams{TenantID: "t-hyb"})
	_, _ = hyb.ResourceGraph(ctx, store.ResourceGraphParams{TenantID: "t-hyb", ResourceType: "Patient", ResourceID: "hyb-p1"})
	_, _ = hyb.AggregateMeta(ctx, "t-hyb", "Patient")

	// Export, Stats, CohortCounts
	_, err = hyb.ExportResources(ctx, store.ExportParams{TenantID: "t-hyb"})
	require.NoError(t, err)
	require.NoError(t, hyb.StreamExportResources(ctx, store.ExportParams{TenantID: "t-hyb"}, func(sr store.SearchResult) error { return nil }))
	require.NoError(t, hyb.StreamAnalyticalExport(ctx, store.ExportParams{TenantID: "t-hyb"}, func(sr store.SearchResult) error { return nil }))
	_, err = hyb.EvaluateObservationStats(ctx, store.ObservationStatsParams{TenantID: "t-hyb", Code: "8867-4"})
	require.NoError(t, err)
	_, err = hyb.EvaluateCohortCounts(ctx, "t-hyb", []string{"Patient"})
	require.NoError(t, err)

	// ExportJob, AuditEvent, OAuth2
	require.NoError(t, hyb.SaveExportJob(ctx, store.ExportJobRecord{ID: "j1", TenantID: "t-hyb"}))
	_, err = hyb.GetExportJob(ctx, "t-hyb", "j1")
	require.NoError(t, err)
	_, err = hyb.DeleteExportJob(ctx, "t-hyb", "j1")
	require.NoError(t, err)

	require.NoError(t, hyb.WriteAuditEvent(ctx, store.AuditRecord{AuditID: "a1", TenantID: "t-hyb", Action: "R", SubtypeCode: "read"}))
	_, err = hyb.ReadAuditEvent(ctx, "t-hyb", "a1")
	require.NoError(t, err)
	_, _, err = hyb.QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t-hyb"})
	require.NoError(t, err)

	require.NoError(t, hyb.SaveAuthCode(ctx, "c1", store.OAuthAuthCodeRecord{ClientID: "cli", ExpiresAt: time.Now().Add(time.Minute)}))
	_, _, err = hyb.ConsumeAuthCode(ctx, "c1")
	require.NoError(t, err)
	require.NoError(t, hyb.SaveRefreshToken(ctx, "r1", store.OAuthRefreshTokenRecord{Subject: "practitioner-1", ExpiresAt: time.Now().Add(time.Minute)}))
	_, _, err = hyb.ConsumeRefreshToken(ctx, "r1")
	require.NoError(t, err)
	require.NoError(t, hyb.RevokeToken(ctx, "tok1", time.Minute))
	_, err = hyb.IsTokenRevoked(ctx, "tok1")
	require.NoError(t, err)

	assert.GreaterOrEqual(t, hyb.ReplicatedWrites(), uint64(5))
	assert.GreaterOrEqual(t, hyb.ReplicatedDeletes(), uint64(5))
	assert.Equal(t, uint64(0), hyb.ReplicationErrors())

	// 8. SyncTenant backfills pre-existing primary resources into a fresh analytical replica
	freshReplica := doris.New(nil)
	backfillHyb := store.NewHybridStore(primary, freshReplica)
	require.NoError(t, primary.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-backfill",
		ResType:       "Patient",
		ResID:         "bf-p1",
		ResourceProto: buildHybridPatientProto(t, "bf-p1", "BackfillFamily"),
	}))
	syncedCount, err := backfillHyb.SyncTenant(ctx, "t-backfill")
	require.NoError(t, err)
	assert.Equal(t, 1, syncedCount)
	assert.Equal(t, uint64(1), backfillHyb.SyncedResources())
	assert.False(t, backfillHyb.LastSyncTime().IsZero())

	bfSearch, err := freshReplica.Search(ctx, store.SearchParams{
		TenantID: "t-backfill",
		ResType:  "Patient",
		Strings:  map[string]string{"family": "BackfillFamily"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, bfSearch.Total)

	var nilHyb *store.HybridStore
	n, err := nilHyb.SyncTenant(ctx, "t-backfill")
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	// 9. PatientReassigner delegation: unsupported primary/replica returns ErrNotImplemented;
	//    Doris primary or replica delegates cleanly.
	unsupportedHyb := store.NewHybridStore(primary, sqlite.New(nil))
	_, err = unsupportedHyb.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:      "t-hyb",
		FromPatientID: "apid-1",
		ToPatientID:   "apid-2",
	})
	require.ErrorIs(t, err, store.ErrNotImplemented)

	dorisPrimary := doris.New(nil)
	dorisReplica := doris.New(nil)
	dorisHyb := store.NewHybridStore(dorisPrimary, dorisReplica)
	_, err = dorisHyb.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-hyb-r",
		ResType:       "Patient",
		ResID:         "p1",
		ResourceProto: buildHybridPatientProto(t, "p1", "HybridMerge"),
	})
	require.NoError(t, err)
	hybReassignRes, err := dorisHyb.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              "t-hyb-r",
		FromPatientID:         "p1",
		ToPatientID:           "apid-target",
		PublicationGeneration: 42,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), hybReassignRes.MovedResources)
	assert.GreaterOrEqual(t, hybReassignRes.MovedRows, int64(1))
}

type countingReplicaStore struct {
	store.Store
	mu             sync.Mutex
	failNextWrite  bool
	writeCalls     atomic.Int32
	writeBatchCall atomic.Int32
	lastBatchSize  int
	opsOrder       []string
}

func (c *countingReplicaStore) WriteResourceWithMeta(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	c.writeCalls.Add(1)
	c.mu.Lock()
	shouldFail := c.failNextWrite
	c.failNextWrite = false
	c.opsOrder = append(c.opsOrder, "write:"+input.ResID)
	c.mu.Unlock()
	if shouldFail {
		return nil, errors.New("transient replica failure")
	}
	return c.Store.WriteResourceWithMeta(ctx, input)
}

func (c *countingReplicaStore) WriteBatch(ctx context.Context, inputs []store.ResourceInput) error {
	c.writeBatchCall.Add(1)
	c.mu.Lock()
	c.lastBatchSize = len(inputs)
	c.opsOrder = append(c.opsOrder, "batch:"+inputs[0].ResID)
	c.mu.Unlock()
	return c.Store.WriteBatch(ctx, inputs)
}

func (c *countingReplicaStore) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	c.mu.Lock()
	c.opsOrder = append(c.opsOrder, "delete:"+resID)
	c.mu.Unlock()
	return c.Store.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
}

func TestHybridStore_TransientFailureDoesNotPoisonVersionAndBundlesBatch(t *testing.T) {
	ctx := context.Background()
	primary := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	rawReplica := sqlite.New(nil, sqlite.WithDSN(":memory:"))
	replica := &countingReplicaStore{Store: rawReplica}
	hyb := store.NewHybridStore(primary, replica)

	patBytes := buildHybridPatientProto(t, "retry-p1", "RetryFamily")

	// First write fails on replica; second attempt with same or newer version must not be skipped.
	replica.mu.Lock()
	replica.failNextWrite = true
	replica.mu.Unlock()

	rec1, err := hyb.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "retry-p1",
		ResourceProto: patBytes,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, rec1.ResVersion)
	assert.Equal(t, uint64(1), hyb.ReplicationErrors())

	_, err = rawReplica.ReadResourceWithMeta(ctx, "t-retry", "Patient", "retry-p1")
	require.Error(t, err)

	// Re-syncing backfills the failed resource cleanly.
	synced, err := hyb.SyncTenant(ctx, "t-retry")
	require.NoError(t, err)
	assert.Equal(t, 1, synced)
	got, err := rawReplica.ReadResourceWithMeta(ctx, "t-retry", "Patient", "retry-p1")
	require.NoError(t, err)
	assert.Equal(t, patBytes, got.ResourceProto)

	// Bundle with 3 distinct creates batches into a single WriteBatch call with 0 single writes.
	replica.writeCalls.Store(0)
	replica.writeBatchCall.Store(0)
	replica.mu.Lock()
	replica.opsOrder = nil
	replica.mu.Unlock()

	var ops []store.BundleOperation
	for _, id := range []string{"bat-p1", "bat-p2", "bat-p3"} {
		ops = append(ops, store.BundleOperation{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-bat",
				ResType:       "Patient",
				ResID:         id,
				ResourceProto: buildHybridPatientProto(t, id, "BatchFam"),
			},
		})
	}
	res, err := hyb.ExecuteTransactionBundle(ctx, ops)
	require.NoError(t, err)
	require.Len(t, res, 3)
	assert.Equal(t, int32(1), replica.writeBatchCall.Load())
	assert.Equal(t, int32(0), replica.writeCalls.Load())
	replica.mu.Lock()
	assert.Equal(t, 3, replica.lastBatchSize)
	replica.mu.Unlock()

	for _, id := range []string{"bat-p1", "bat-p2", "bat-p3"} {
		_, rErr := rawReplica.ReadResourceWithMeta(ctx, "t-bat", "Patient", id)
		require.NoError(t, rErr)
	}

	// Bundle with [POST A, DELETE B, POST C] flushes batch before delete to preserve causal order.
	replica.mu.Lock()
	replica.opsOrder = nil
	replica.mu.Unlock()

	_, err = hyb.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-bat",
				ResType:       "Patient",
				ResID:         "ord-a",
				ResourceProto: buildHybridPatientProto(t, "ord-a", "OrdA"),
			},
		},
		{
			OpType: store.BundleOpDelete,
			Method: "DELETE",
			Input: store.ResourceInput{
				TenantID: "t-bat",
				ResType:  "Patient",
				ResID:    "bat-p2",
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-bat",
				ResType:       "Patient",
				ResID:         "ord-c",
				ResourceProto: buildHybridPatientProto(t, "ord-c", "OrdC"),
			},
		},
	})
	require.NoError(t, err)
	replica.mu.Lock()
	assert.Equal(t, []string{"batch:ord-a", "delete:bat-p2", "batch:ord-c"}, replica.opsOrder)
	replica.mu.Unlock()
}
