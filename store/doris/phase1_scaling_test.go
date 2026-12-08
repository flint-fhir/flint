package doris_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
)

type hookRowLocker struct {
	inner     doris.RowLocker
	onAcquire func(ctx context.Context, key string)
}

func (l *hookRowLocker) Acquire(ctx context.Context, lockKey string, ttl time.Duration) (func(context.Context) error, error) {
	if l.onAcquire != nil {
		l.onAcquire(ctx, lockKey)
	}
	return l.inner.Acquire(ctx, lockKey, ttl)
}

func TestDorisPhase1_PerTenantTxMuDoesNotBlockOtherTenants(t *testing.T) {
	ctx := context.Background()
	tenantALocked := make(chan struct{})
	releaseTenantA := make(chan struct{})
	var closeOnce sync.Once

	locker := &hookRowLocker{
		inner: doris.NewMemoryRowLocker(),
		onAcquire: func(_ context.Context, key string) {
			if key == "tx:tenant-alpha" {
				closeOnce.Do(func() { close(tenantALocked) })
				<-releaseTenantA
			}
		},
	}

	ds := doris.New(nil, doris.WithRowLocker(locker))
	t.Cleanup(func() { _ = ds.Close() })

	patientProto := marshalValidTestProto(t, "Patient", "pat-1")
	bundleErrCh := make(chan error, 1)
	go func() {
		_, err := ds.ExecuteTransactionBundle(ctx, []store.BundleOperation{
			{
				Method: "POST",
				Input: store.ResourceInput{
					TenantID:      "tenant-alpha",
					ResType:       "Patient",
					ResID:         "pat-1",
					ResourceProto: patientProto,
				},
			},
		})
		bundleErrCh <- err
	}()

	select {
	case <-tenantALocked:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for tenant-alpha ExecuteTransactionBundle lock acquisition")
	}

	writeDone := make(chan error, 1)
	go func() {
		writeDone <- ds.WriteResource(ctx, store.ResourceInput{
			TenantID:      "tenant-beta",
			ResType:       "Patient",
			ResID:         "pat-2",
			ResourceProto: marshalValidTestProto(t, "Patient", "pat-2"),
		})
	}()

	select {
	case err := <-writeDone:
		require.NoError(t, err, "tenant-beta write must not block on tenant-alpha ExecuteTransactionBundle")
	case <-time.After(2 * time.Second):
		close(releaseTenantA)
		t.Fatal("tenant-beta write blocked on tenant-alpha ExecuteTransactionBundle lock")
	}

	close(releaseTenantA)
	require.NoError(t, <-bundleErrCh)
}

func TestDorisPhase1_FlushEncodedBatchSidecarsBeforePrimary(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "phase1_parallel_flush")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(
		db,
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithRowLocker(doris.NewMemoryRowLocker()),
	)
	defer func() { _ = ds.Close() }()

	patProto, err := proto.Marshal(&patpb.Patient{
		Id: &dtpb.Id{Value: "p1"},
		Identifier: []*dtpb.Identifier{
			{System: &dtpb.Uri{Value: "http://hospital.example.org/mrn"}, Value: &dtpb.String{Value: "MRN-1"}},
		},
		Extension: []*dtpb.Extension{
			{
				Url: &dtpb.Uri{Value: "http://example.org/ext/cohort-flag"},
				Value: &dtpb.Extension_ValueX{
					Choice: &dtpb.Extension_ValueX_StringValue{StringValue: &dtpb.String{Value: "enrolled"}},
				},
			},
		},
	})
	require.NoError(t, err)

	obsProto, err := proto.Marshal(&obspb.Observation{
		Id: &dtpb.Id{Value: "o1"},
		Component: []*obspb.Observation_Component{
			{
				Code: &dtpb.CodeableConcept{
					Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8480-6"}}},
				},
				Value: &obspb.Observation_Component_ValueX{
					Choice: &obspb.Observation_Component_ValueX_Quantity{
						Quantity: &dtpb.Quantity{Value: &dtpb.Decimal{Value: "120"}, Unit: &dtpb.String{Value: "mmHg"}},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	err = ds.WriteBatch(ctx, []store.ResourceInput{
		{
			TenantID:      "t-batch",
			ResType:       "Patient",
			ResID:         "p1",
			ResourceProto: patProto,
			SearchIndexes: &store.SearchIndexes{
				Tokens: []store.SpidxToken{{SpName: "identifier", SpSystem: "http://mrn", SpValue: "MRN-1"}},
			},
		},
		{
			TenantID:      "t-batch",
			ResType:       "Observation",
			ResID:         "o1",
			ResourceProto: obsProto,
		},
	})
	require.NoError(t, err)

	stmts := ds.ExecutedStatements()
	lastSidecar := -1
	firstPrimary := -1
	lastPrimary := -1
	historyIdx := -1
	for i, s := range stmts {
		if strings.Contains(s, "INSERT INTO fhir_patient_identifier") ||
			strings.Contains(s, "INSERT INTO fhir_observation_component") ||
			strings.Contains(s, "INSERT INTO fhir_extension") ||
			strings.Contains(s, "INSERT INTO fhir_resource_element") {
			lastSidecar = i
		}
		if strings.Contains(s, "INSERT INTO fhir_patient ") ||
			strings.Contains(s, "INSERT INTO fhir_patient(") ||
			strings.Contains(s, "INSERT INTO fhir_observation ") ||
			strings.Contains(s, "INSERT INTO fhir_observation(") {
			if firstPrimary == -1 {
				firstPrimary = i
			}
			lastPrimary = i
		}
		if strings.Contains(s, "INSERT INTO fhir_resource_history") {
			historyIdx = i
		}
	}
	require.NotEqual(t, -1, lastSidecar, "expected sidecar INSERT statement")
	require.NotEqual(t, -1, firstPrimary, "expected primary INSERT statement")
	require.NotEqual(t, -1, historyIdx, "expected fhir_resource_history INSERT statement")
	assert.Less(t, lastSidecar, firstPrimary, "all sidecar inserts must complete before primary inserts")
	assert.Less(t, lastPrimary, historyIdx, "fhir_resource_history must write after all primary inserts")

	patRec, err := ds.ReadResourceWithMeta(ctx, "t-batch", "Patient", "p1")
	require.NoError(t, err)
	assert.Equal(t, 1, patRec.ResVersion)
}

func TestDorisPhase1_AuditBufferBatchesReadsAndCloses(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "phase1_audit_buffer")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(
		db,
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithAuditBuffer(doris.AuditBufferConfig{
			Enabled:       true,
			FlushInterval: time.Hour, // rely on explicit flush-on-read & Close
			MaxBatchSize:  500,
			MaxQueueSize:  3,
		}),
	)

	for i := range 5 {
		require.NoError(t, ds.WriteAuditEvent(ctx, store.AuditRecord{
			TenantID:     "t-audit",
			AuditID:      fmt.Sprintf("a-%d", i),
			Action:       "R",
			Outcome:      "0",
			HTTPMethod:   "GET",
			HTTPStatus:   200,
			AgentSubject: "clinician-1",
		}))
	}

	stats, ok := ds.AuditBufferStats()
	require.True(t, ok)
	assert.Equal(t, 3, stats.Queued)
	assert.Equal(t, uint64(2), stats.Dropped)
	assert.Equal(t, uint64(0), stats.Flushed)
	assert.Equal(t, 0, countStatementsWithPrefix(ds.ExecutedStatements(), "INSERT INTO fhir_audit_event"))

	// ReadAuditEvent synchronously flushes the buffered batch first.
	rec, err := ds.ReadAuditEvent(ctx, "t-audit", "a-1")
	require.NoError(t, err)
	assert.Equal(t, "a-1", rec.AuditID)
	assert.Equal(t, 1, countStatementsWithPrefix(ds.ExecutedStatements(), "INSERT INTO fhir_audit_event"), "3 events must coalesce into a single multi-row INSERT")

	stats, ok = ds.AuditBufferStats()
	require.True(t, ok)
	assert.Equal(t, 0, stats.Queued)
	assert.Equal(t, uint64(3), stats.Flushed)

	// Queue another event and verify Close() drains it before returning.
	require.NoError(t, ds.WriteAuditEvent(ctx, store.AuditRecord{
		TenantID: "t-audit",
		AuditID:  "a-final",
		Action:   "C",
		Outcome:  "0",
	}))
	require.NoError(t, ds.Close())

	stats, ok = ds.AuditBufferStats()
	require.True(t, ok)
	assert.Equal(t, 0, stats.Queued)
	assert.Equal(t, uint64(4), stats.Flushed)
	assert.Equal(t, 2, countStatementsWithPrefix(ds.ExecutedStatements(), "INSERT INTO fhir_audit_event"))
}

type simPGClusterRow struct {
	namespace    string
	stateKey     string
	tenantID     string
	secondaryKey string
	valueBytes   []byte
	version      int64
	expiresAt    *time.Time
	updatedAt    time.Time
}

type simPGClusterDriver struct {
	mu     sync.Mutex
	tables map[string]bool
	rows   map[string]simPGClusterRow
}

type simPGClusterConn struct {
	drv *simPGClusterDriver
}

type simPGClusterRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *simPGClusterRows) Columns() []string { return r.cols }
func (r *simPGClusterRows) Close() error      { return nil }
func (r *simPGClusterRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

func (d *simPGClusterDriver) Open(_ string) (driver.Conn, error) {
	return &simPGClusterConn{drv: d}, nil
}

func (c *simPGClusterConn) Prepare(_ string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c *simPGClusterConn) Close() error              { return nil }
func (c *simPGClusterConn) Begin() (driver.Tx, error) { return &simPGClusterTx{}, nil }

type simPGClusterTx struct{}

func (t *simPGClusterTx) Commit() error   { return nil }
func (t *simPGClusterTx) Rollback() error { return nil }

func toNullableTime(v any) *time.Time {
	if v == nil {
		return nil
	}
	if t, ok := v.(time.Time); ok && !t.IsZero() {
		u := t.UTC()
		return &u
	}
	return nil
}

func fromNullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func (c *simPGClusterConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	q := strings.ToUpper(strings.TrimSpace(query))
	c.drv.mu.Lock()
	defer c.drv.mu.Unlock()

	if strings.HasPrefix(q, "CREATE TABLE IF NOT EXISTS") {
		c.drv.tables["cluster_state"] = true
		return driver.RowsAffected(0), nil
	}
	if strings.HasPrefix(q, "DELETE FROM") {
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		k := ns + "|" + key
		if _, ok := c.drv.rows[k]; ok {
			delete(c.drv.rows, k)
			return driver.RowsAffected(1), nil
		}
		return driver.RowsAffected(0), nil
	}
	return nil, fmt.Errorf("unexpected ExecContext query: %s", query)
}

func (c *simPGClusterConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	q := strings.ToUpper(strings.TrimSpace(query))
	c.drv.mu.Lock()
	defer c.drv.mu.Unlock()
	now := time.Now().UTC()

	switch {
	case strings.HasPrefix(q, "INSERT INTO") && strings.Contains(q, "WHERE") && strings.Contains(q, "EXPIRES_AT <="):
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		k := ns + "|" + key
		cur, exists := c.drv.rows[k]
		if exists && (cur.expiresAt == nil || cur.expiresAt.After(now)) {
			return &simPGClusterRows{cols: []string{"version", "updated_at"}}, nil
		}
		upd := args[6].Value.(time.Time).UTC()
		c.drv.rows[k] = simPGClusterRow{
			namespace:    ns,
			stateKey:     key,
			tenantID:     args[2].Value.(string),
			secondaryKey: args[3].Value.(string),
			valueBytes:   append([]byte(nil), args[4].Value.([]byte)...),
			version:      1,
			expiresAt:    toNullableTime(args[5].Value),
			updatedAt:    upd,
		}
		return &simPGClusterRows{
			cols: []string{"version", "updated_at"},
			data: [][]driver.Value{{int64(1), upd}},
		}, nil

	case strings.HasPrefix(q, "INSERT INTO"):
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		k := ns + "|" + key
		ver := int64(1)
		if cur, ok := c.drv.rows[k]; ok {
			ver = cur.version + 1
		}
		upd := args[6].Value.(time.Time).UTC()
		c.drv.rows[k] = simPGClusterRow{
			namespace:    ns,
			stateKey:     key,
			tenantID:     args[2].Value.(string),
			secondaryKey: args[3].Value.(string),
			valueBytes:   append([]byte(nil), args[4].Value.([]byte)...),
			version:      ver,
			expiresAt:    toNullableTime(args[5].Value),
			updatedAt:    upd,
		}
		return &simPGClusterRows{
			cols: []string{"version", "updated_at"},
			data: [][]driver.Value{{ver, upd}},
		}, nil

	case strings.HasPrefix(q, "UPDATE "):
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		expectedVer := args[8].Value.(int64)
		k := ns + "|" + key
		cur, exists := c.drv.rows[k]
		if !exists || cur.version != expectedVer || (cur.expiresAt != nil && !cur.expiresAt.After(now)) {
			return &simPGClusterRows{cols: []string{"version", "updated_at"}}, nil
		}
		newVer := args[5].Value.(int64)
		upd := args[7].Value.(time.Time).UTC()
		c.drv.rows[k] = simPGClusterRow{
			namespace:    ns,
			stateKey:     key,
			tenantID:     args[2].Value.(string),
			secondaryKey: args[3].Value.(string),
			valueBytes:   append([]byte(nil), args[4].Value.([]byte)...),
			version:      newVer,
			expiresAt:    toNullableTime(args[6].Value),
			updatedAt:    upd,
		}
		return &simPGClusterRows{
			cols: []string{"version", "updated_at"},
			data: [][]driver.Value{{newVer, upd}},
		}, nil

	case strings.HasPrefix(q, "DELETE FROM") && strings.Contains(q, "RETURNING"):
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		k := ns + "|" + key
		cur, exists := c.drv.rows[k]
		if !exists {
			return &simPGClusterRows{cols: []string{"tenant_id", "secondary_key", "value_bytes", "version", "expires_at", "updated_at"}}, nil
		}
		delete(c.drv.rows, k)
		return &simPGClusterRows{
			cols: []string{"tenant_id", "secondary_key", "value_bytes", "version", "expires_at", "updated_at"},
			data: [][]driver.Value{{cur.tenantID, cur.secondaryKey, append([]byte(nil), cur.valueBytes...), cur.version, fromNullableTime(cur.expiresAt), cur.updatedAt}},
		}, nil

	case strings.HasPrefix(q, "SELECT TENANT_ID, SECONDARY_KEY"):
		ns := args[0].Value.(string)
		key := args[1].Value.(string)
		cur, exists := c.drv.rows[ns+"|"+key]
		if !exists || (cur.expiresAt != nil && !cur.expiresAt.After(now)) {
			return &simPGClusterRows{cols: []string{"tenant_id", "secondary_key", "value_bytes", "version", "expires_at", "updated_at"}}, nil
		}
		return &simPGClusterRows{
			cols: []string{"tenant_id", "secondary_key", "value_bytes", "version", "expires_at", "updated_at"},
			data: [][]driver.Value{{cur.tenantID, cur.secondaryKey, append([]byte(nil), cur.valueBytes...), cur.version, fromNullableTime(cur.expiresAt), cur.updatedAt}},
		}, nil

	case strings.HasPrefix(q, "SELECT STATE_KEY, TENANT_ID, VALUE_BYTES"):
		ns := args[0].Value.(string)
		sec := args[1].Value.(string)
		var matches []simPGClusterRow
		for _, r := range c.drv.rows {
			if r.namespace == ns && r.secondaryKey == sec && (r.expiresAt == nil || r.expiresAt.After(now)) {
				matches = append(matches, r)
			}
		}
		sort.Slice(matches, func(i, j int) bool {
			if !matches[i].updatedAt.Equal(matches[j].updatedAt) {
				return matches[i].updatedAt.After(matches[j].updatedAt)
			}
			return matches[i].stateKey < matches[j].stateKey
		})
		var data [][]driver.Value
		if len(matches) > 0 {
			m := matches[0]
			data = append(data, []driver.Value{m.stateKey, m.tenantID, append([]byte(nil), m.valueBytes...), m.version, fromNullableTime(m.expiresAt), m.updatedAt})
		}
		return &simPGClusterRows{
			cols: []string{"state_key", "tenant_id", "value_bytes", "version", "expires_at", "updated_at"},
			data: data,
		}, nil

	case strings.HasPrefix(q, "SELECT STATE_KEY, TENANT_ID, SECONDARY_KEY"):
		ns := args[0].Value.(string)
		tenantFilter := ""
		if len(args) > 1 {
			tenantFilter = args[1].Value.(string)
		}
		var matches []simPGClusterRow
		for _, r := range c.drv.rows {
			if r.namespace != ns || (r.expiresAt != nil && !r.expiresAt.After(now)) {
				continue
			}
			if tenantFilter != "" && r.tenantID != tenantFilter {
				continue
			}
			matches = append(matches, r)
		}
		sort.Slice(matches, func(i, j int) bool { return matches[i].stateKey < matches[j].stateKey })
		data := make([][]driver.Value, 0, len(matches))
		for _, m := range matches {
			data = append(data, []driver.Value{m.stateKey, m.tenantID, m.secondaryKey, append([]byte(nil), m.valueBytes...), m.version, fromNullableTime(m.expiresAt), m.updatedAt})
		}
		return &simPGClusterRows{
			cols: []string{"state_key", "tenant_id", "secondary_key", "value_bytes", "version", "expires_at", "updated_at"},
			data: data,
		}, nil
	}
	return nil, fmt.Errorf("unexpected QueryContext query: %s", query)
}

var (
	regPGClusterOnce sync.Once
	sharedPGCluster  = &simPGClusterDriver{
		tables: make(map[string]bool),
		rows:   make(map[string]simPGClusterRow),
	}
)

func openTestPGClusterBackend(t *testing.T) *doris.PostgresClusterStateBackend {
	t.Helper()
	regPGClusterOnce.Do(func() {
		sql.Register("sim_pg_cluster_state", sharedPGCluster)
	})
	sharedPGCluster.mu.Lock()
	sharedPGCluster.tables = make(map[string]bool)
	sharedPGCluster.rows = make(map[string]simPGClusterRow)
	sharedPGCluster.mu.Unlock()

	pgDB, err := sql.Open("sim_pg_cluster_state", "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pgDB.Close() })

	backend, err := doris.NewPostgresClusterStateBackend(pgDB)
	require.NoError(t, err)
	require.NoError(t, backend.EnsureTable(context.Background()))
	return backend
}

func TestDorisPhase1_PostgresClusterStateBackendAndStoreDelegation(t *testing.T) {
	ctx := context.Background()
	dorisDB, _ := openTestDorisSQLiteDB(t, "phase1_pg_cluster_state")
	defer dorisDB.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, dorisDB, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	pgBackend := openTestPGClusterBackend(t)
	ds := doris.New(
		dorisDB,
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithClusterStateBackend(pgBackend),
	)
	defer func() { _ = ds.Close() }()

	stmtStart := len(ds.ExecutedStatements())

	// Put + version increment + Get
	put1, err := ds.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace:    "sub-ws",
		Key:          "k1",
		TenantID:     "t1",
		SecondaryKey: "sec-1",
		Value:        []byte("v1"),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), put1.Version)

	put2, err := ds.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace:    "sub-ws",
		Key:          "k1",
		TenantID:     "t1",
		SecondaryKey: "sec-1",
		Value:        []byte("v2"),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), put2.Version)

	got, ok, err := ds.GetClusterState(ctx, "sub-ws", "k1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []byte("v2"), got.Value)

	gotSec, ok, err := ds.GetClusterStateBySecondary(ctx, "sub-ws", "sec-1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "k1", gotSec.Key)

	list, err := ds.ListClusterStates(ctx, "sub-ws", "t1")
	require.NoError(t, err)
	require.Len(t, list, 1)

	// CAS create + conflict + update
	cas1, swapped, err := ds.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: "cas-ns",
		Key:       "c1",
		Value:     []byte("initial"),
	})
	require.NoError(t, err)
	require.True(t, swapped)
	assert.Equal(t, int64(1), cas1.Version)

	_, swapped, err = ds.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: "cas-ns",
		Key:       "c1",
		Value:     []byte("dup"),
	})
	require.NoError(t, err)
	assert.False(t, swapped)

	cas2, swapped, err := ds.CompareAndSwapClusterState(ctx, 1, store.ClusterStateRecord{
		Namespace: "cas-ns",
		Key:       "c1",
		Value:     []byte("updated"),
	})
	require.NoError(t, err)
	require.True(t, swapped)
	assert.Equal(t, int64(2), cas2.Version)

	// Expired CAS takeover
	past := time.Now().UTC().Add(-time.Minute)
	_, err = ds.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: "cas-ns",
		Key:       "exp-key",
		Value:     []byte("stale"),
		ExpiresAt: &past,
	})
	require.NoError(t, err)
	future := time.Now().UTC().Add(time.Minute)
	casExp, swapped, err := ds.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: "cas-ns",
		Key:       "exp-key",
		Value:     []byte("fresh"),
		ExpiresAt: &future,
	})
	require.NoError(t, err)
	require.True(t, swapped)
	assert.Equal(t, []byte("fresh"), casExp.Value)

	// OAuth2 grants, refresh tokens, revocations, nonces must all route to Postgres (0 Doris SQL calls)
	require.NoError(t, ds.SaveAuthCode(ctx, "auth-1", store.OAuthAuthCodeRecord{
		ClientID:  "cli",
		TenantID:  "t1",
		FhirUser:  "Practitioner/user-1",
		ExpiresAt: future,
	}))
	codeRec, ok, err := ds.ConsumeAuthCode(ctx, "auth-1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Practitioner/user-1", codeRec.FhirUser)
	_, ok, err = ds.ConsumeAuthCode(ctx, "auth-1")
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, ds.SaveRefreshToken(ctx, "ref-1", store.OAuthRefreshTokenRecord{
		ClientID:  "cli",
		TenantID:  "t1",
		Subject:   "user-1",
		ExpiresAt: future,
	}))
	peekRec, ok, err := ds.PeekRefreshToken(ctx, "ref-1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "cli", peekRec.ClientID)
	require.NoError(t, ds.RevokeToken(ctx, "ref-1", time.Minute))
	revoked, err := ds.IsTokenRevoked(ctx, "ref-1")
	require.NoError(t, err)
	assert.True(t, revoked)

	claimed, err := ds.ClaimNonce(ctx, "nonce-1", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed)
	claimedAgain, err := ds.ClaimNonce(ctx, "nonce-1", time.Minute)
	require.NoError(t, err)
	assert.False(t, claimedAgain)

	// Zero SQL statements should have hit Doris for any cluster_state / OAuth / nonce call
	assert.Empty(t, ds.ExecutedStatements()[stmtStart:], "all cluster state, OAuth, and nonce ops must bypass Doris")
}
