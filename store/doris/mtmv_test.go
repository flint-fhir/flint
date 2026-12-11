package doris_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/sqlite"
)

type mtmvMockDriverState struct {
	mu      sync.Mutex
	execLog []string
	failOn  map[string]error
}

type mtmvMockDriver struct {
	state *mtmvMockDriverState
}

func (d *mtmvMockDriver) Open(_ string) (driver.Conn, error) {
	return &mtmvMockConn{state: d.state}, nil
}

type mtmvMockConn struct {
	state *mtmvMockDriverState
}

func (c *mtmvMockConn) Prepare(_ string) (driver.Stmt, error) { return nil, errors.New("unsupported") }
func (c *mtmvMockConn) Close() error                          { return nil }
func (c *mtmvMockConn) Begin() (driver.Tx, error)             { return nil, errors.New("unsupported") }

func (c *mtmvMockConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.execLog = append(c.state.execLog, query)
	if err, ok := c.state.failOn[query]; ok {
		return nil, err
	}
	return driver.RowsAffected(0), nil
}

var mtmvMockDriverSeq atomic.Int64

func openMTMVMockDB(t *testing.T) (*sql.DB, *mtmvMockDriverState) {
	t.Helper()
	state := &mtmvMockDriverState{
		failOn: make(map[string]error),
	}
	name := "doris_mtmv_mock_" + time.Now().Format("150405.000000000") + "_" + string(rune('a'+mtmvMockDriverSeq.Add(1)%26))
	sql.Register(name, &mtmvMockDriver{state: state})
	db, err := sql.Open(name, "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, state
}

func TestDorisMTMV_RefreshDAGOrderAndSubset(t *testing.T) {
	ctx := context.Background()

	t.Run("shared isolation refreshes all in DAG order and respects subset ordering", func(t *testing.T) {
		ds := doris.New(
			nil,
			doris.WithDatabase("azra_analytics"),
			doris.WithAnalyticsRefreshCooldown(0),
		)

		resAll, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
		require.NoError(t, err)
		assert.False(t, resAll.SkippedDebounced)
		assert.Equal(t, []string{
			"mv_fhir_enriched_conditions",
			"mv_fhir_enriched_observations",
			"mv_fhir_patient_clinical_summary",
		}, resAll.RefreshedViews)
		assert.Equal(t, []string{
			"REFRESH MATERIALIZED VIEW `azra_analytics`.`mv_fhir_enriched_conditions` AUTO",
			"REFRESH MATERIALIZED VIEW `azra_analytics`.`mv_fhir_enriched_observations` AUTO",
			"REFRESH MATERIALIZED VIEW `azra_analytics`.`mv_fhir_patient_clinical_summary` AUTO",
		}, ds.ExecutedStatements())

		// Out-of-order + duplicate subset must deduplicate and execute in DAG order.
		start := len(ds.ExecutedStatements())
		resSubset, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", []string{
			"mv_fhir_patient_clinical_summary",
			"mv_fhir_enriched_conditions",
			"mv_fhir_patient_clinical_summary",
		}, false)
		require.NoError(t, err)
		assert.False(t, resSubset.SkippedDebounced)
		assert.Equal(t, []string{
			"mv_fhir_enriched_conditions",
			"mv_fhir_patient_clinical_summary",
		}, resSubset.RefreshedViews)
		assert.Equal(t, []string{
			"REFRESH MATERIALIZED VIEW `azra_analytics`.`mv_fhir_enriched_conditions` AUTO",
			"REFRESH MATERIALIZED VIEW `azra_analytics`.`mv_fhir_patient_clinical_summary` AUTO",
		}, ds.ExecutedStatements()[start:])
	})

	t.Run("database isolation qualifies statements with tenant_<slug>", func(t *testing.T) {
		ds := doris.New(
			nil,
			doris.WithTenantIsolation(doris.TenantIsolationDatabase),
			doris.WithAnalyticsRefreshCooldown(0),
		)

		res, err := ds.RefreshAnalyticsMTMVs(ctx, "Mayo-Clinic", []string{"mv_fhir_enriched_observations"}, false)
		require.NoError(t, err)
		assert.Equal(t, []string{"mv_fhir_enriched_observations"}, res.RefreshedViews)
		assert.Equal(t, []string{
			"REFRESH MATERIALIZED VIEW `tenant_mayo_clinic`.`mv_fhir_enriched_observations` AUTO",
		}, ds.ExecutedStatements())
	})
}

func TestDorisMTMV_AllowlistRejectsInvalidViewAndBadTenant(t *testing.T) {
	ctx := context.Background()
	ds := doris.New(
		nil,
		doris.WithTenantIsolation(doris.TenantIsolationDatabase),
	)

	badViews := []string{
		"unknown_view",
		"mv_fhir_enriched_conditions; DROP TABLE fhir_patient",
		"mv_fhir_enriched_conditions` AUTO; --",
		"",
		"MV_FHIR_ENRICHED_CONDITIONS",
	}
	for _, bv := range badViews {
		res, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", []string{bv}, true)
		require.Error(t, err, "view %q must be rejected", bv)
		assert.ErrorIs(t, err, store.ErrInvalidAnalyticsView)
		assert.Nil(t, res)
	}
	assert.Empty(t, ds.ExecutedStatements(), "rejected view names must never emit SQL")

	_, err := ds.RefreshAnalyticsMTMVs(ctx, "  ", nil, false)
	assert.ErrorIs(t, err, store.ErrNoTenant)

	_, err = ds.RefreshAnalyticsMTMVs(ctx, "bad;tenant", nil, false)
	assert.ErrorIs(t, err, store.ErrInvalidTenantSlug)
}

func TestDorisMTMV_PerTenantDebounceForceAndClock(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	now := time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	ds := doris.New(
		nil,
		doris.WithTenantIsolation(doris.TenantIsolationDatabase),
		doris.WithAnalyticsRefreshCooldown(15*time.Second),
		doris.WithAnalyticsRefreshClock(clock),
	)

	// Initial refresh for t1 succeeds.
	res1, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.False(t, res1.SkippedDebounced)
	assert.Len(t, res1.RefreshedViews, 3)
	assert.Len(t, ds.ExecutedStatements(), 3)

	// Within 15s cooldown (t+10s): t1 is debounced and emits no SQL.
	advance(10 * time.Second)
	res2, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.True(t, res2.SkippedDebounced)
	assert.Empty(t, res2.RefreshedViews)
	assert.Len(t, ds.ExecutedStatements(), 3)

	// Tenant isolation: t2 is NOT debounced by t1's refresh.
	resT2, err := ds.RefreshAnalyticsMTMVs(ctx, "t2", []string{"mv_fhir_enriched_conditions"}, false)
	require.NoError(t, err)
	assert.False(t, resT2.SkippedDebounced)
	assert.Equal(t, []string{"mv_fhir_enriched_conditions"}, resT2.RefreshedViews)
	assert.Len(t, ds.ExecutedStatements(), 4)

	// force=true bypasses t1 cooldown and updates t1's lastRefresh timestamp to t+10s.
	resForce, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", []string{"mv_fhir_patient_clinical_summary"}, true)
	require.NoError(t, err)
	assert.False(t, resForce.SkippedDebounced)
	assert.Equal(t, []string{"mv_fhir_patient_clinical_summary"}, resForce.RefreshedViews)
	assert.Len(t, ds.ExecutedStatements(), 5)

	// At t+20s (10s after forced refresh): t1 is debounced again.
	advance(10 * time.Second)
	resDebouncedAgain, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.True(t, resDebouncedAgain.SkippedDebounced)
	assert.Empty(t, resDebouncedAgain.RefreshedViews)
	assert.Len(t, ds.ExecutedStatements(), 5)

	// At t+25s (15s after forced refresh): cooldown expired, t1 refreshes again.
	advance(5 * time.Second)
	resAfterCooldown, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.False(t, resAfterCooldown.SkippedDebounced)
	assert.Len(t, resAfterCooldown.RefreshedViews, 3)
	assert.Len(t, ds.ExecutedStatements(), 8)
}

func TestDorisMTMV_FailedRefreshDoesNotTriggerCooldownAndSerializesPerTenant(t *testing.T) {
	ctx := context.Background()
	db, state := openMTMVMockDB(t)
	failTarget := "REFRESH MATERIALIZED VIEW `tenant_t1`.`mv_fhir_enriched_observations` AUTO"
	state.failOn[failTarget] = errors.New("doris transient error")

	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	ds := doris.New(
		db,
		doris.WithTenantIsolation(doris.TenantIsolationDatabase),
		doris.WithAnalyticsRefreshCooldown(15*time.Second),
		doris.WithAnalyticsRefreshClock(func() time.Time { return now }),
	)

	_, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.Error(t, err)

	// Clear error and retry immediately: failure must NOT have recorded cooldown timestamp.
	state.mu.Lock()
	delete(state.failOn, failTarget)
	state.mu.Unlock()

	res, err := ds.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.False(t, res.SkippedDebounced)
	assert.Len(t, res.RefreshedViews, 3)

	// Concurrent refreshes for the same tenant must be serialized and race-free,
	// with exactly one succeeding and the others debounced.
	var wg sync.WaitGroup
	var refreshedCount atomic.Int32
	var debouncedCount atomic.Int32
	now = now.Add(20 * time.Second)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, rErr := ds.RefreshAnalyticsMTMVs(ctx, "t-conc", nil, false)
			require.NoError(t, rErr)
			if r.SkippedDebounced {
				debouncedCount.Add(1)
			} else {
				refreshedCount.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), refreshedCount.Load())
	assert.Equal(t, int32(5), debouncedCount.Load())
}

func TestHybridAndSQLite_RefreshAnalyticsMTMVs(t *testing.T) {
	ctx := context.Background()

	// Non-Doris store returns empty non-error no-op.
	sq := sqlite.New(nil)
	sqRes, err := sq.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.NotNil(t, sqRes)
	assert.Empty(t, sqRes.RefreshedViews)
	assert.False(t, sqRes.SkippedDebounced)

	// HybridStore with Doris replica delegates to Doris.
	ds := doris.New(nil, doris.WithTenantIsolation(doris.TenantIsolationDatabase))
	hybDoris := store.NewHybridStore(sq, ds)
	hybRes, err := hybDoris.RefreshAnalyticsMTMVs(ctx, "t1", []string{"mv_fhir_enriched_conditions"}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"mv_fhir_enriched_conditions"}, hybRes.RefreshedViews)
	assert.Equal(t, []string{
		"REFRESH MATERIALIZED VIEW `tenant_t1`.`mv_fhir_enriched_conditions` AUTO",
	}, ds.ExecutedStatements())

	// HybridStore without Doris replica returns empty non-error no-op.
	hybSQLite := store.NewHybridStore(sq, sqlite.New(nil))
	hybNoop, err := hybSQLite.RefreshAnalyticsMTMVs(ctx, "t1", nil, false)
	require.NoError(t, err)
	assert.NotNil(t, hybNoop)
	assert.Empty(t, hybNoop.RefreshedViews)
	assert.False(t, hybNoop.SkippedDebounced)
}
