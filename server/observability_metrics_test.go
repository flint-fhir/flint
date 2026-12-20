package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/postgres"
	"github.com/flint-fhir/flint/store/sqlite"
)

func openMemorySQLiteStore(t *testing.T) *sqlite.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	require.NoError(t, sqlite.RunMigrations(t.Context(), db, sqlite.JournalMemory))
	return sqlite.New(db, sqlite.WithJournalMode(sqlite.JournalMemory), sqlite.WithDSN(":memory:"))
}

func TestObservabilityMetrics_HistogramsRuntimeAndDBPools(t *testing.T) {
	primary := openMemorySQLiteStore(t)
	replica := openMemorySQLiteStore(t)

	srv := server.New(primary, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetAnalyticalStore(replica)
	server.RegisterDefaultResourceTypes(srv)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	doReq := func(method, path, ct, body string) {
		t.Helper()
		var bodyReader io.Reader
		if body != "" {
			bodyReader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ts.URL+path, bodyReader)
		require.NoError(t, err)
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Less(t, resp.StatusCode, 500, "%s %s returned unexpected 5xx", method, path)
	}

	doReq(http.MethodGet, "/healthz", "", "")
	doReq(http.MethodGet, "/readyz", "", "")
	doReq(http.MethodGet, "/fhir/r4/demo/metadata", "", "")
	doReq(http.MethodPost, "/fhir/r4/demo", "application/fhir+json", `{"resourceType":"Bundle","type":"transaction","entry":[{"resource":{"resourceType":"Patient","name":[{"family":"Metrics"}]},"request":{"method":"POST","url":"Patient"}}]}`)
	doReq(http.MethodGet, "/fhir/r4/demo/Patient", "", "")
	doReq(http.MethodPost, "/fhir/r4/demo/Patient/$validate", "application/fhir+json", `{"resourceType":"Patient","name":[{"family":"Valid"}]}`)

	resp, err := ts.Client().Get(ts.URL + "/metrics")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	body := string(raw)

	// 1. Histogram family + cumulative monotonic buckets + no probe pollution.
	require.Contains(t, body, "# TYPE flint_http_request_duration_seconds histogram\n")
	require.NotContains(t, body, `flint_http_request_duration_seconds_bucket{method="GET",operation="probe"`)

	expectedOps := []struct {
		method string
		op     string
	}{
		{http.MethodGet, "metadata"},
		{http.MethodPost, "bundle"},
		{http.MethodGet, "search"},
		{http.MethodPost, "$validate"},
	}
	for _, want := range expectedOps {
		prefix := `flint_http_request_duration_seconds_bucket{method="` + want.method + `",operation="` + want.op + `",`
		var prev uint64
		var infCount uint64
		sawInf := false
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			fields := strings.Fields(line)
			require.Len(t, fields, 2, line)
			val, parseErr := strconv.ParseUint(fields[1], 10, 64)
			require.NoError(t, parseErr, line)
			require.GreaterOrEqual(t, val, prev, "bucket count decreased on %s", line)
			prev = val
			if strings.Contains(line, `,le="+Inf"}`) {
				sawInf = true
				infCount = val
			}
		}
		require.True(t, sawInf, "missing +Inf bucket for %s %s", want.method, want.op)
		require.Equal(t, uint64(1), infCount, "expected +Inf count=1 for %s %s", want.method, want.op)

		countLine := `flint_http_request_duration_seconds_count{method="` + want.method + `",operation="` + want.op + `"} 1`
		require.Contains(t, body, countLine)
		sumPattern := regexp.MustCompile(`flint_http_request_duration_seconds_sum\{method="` + regexp.QuoteMeta(want.method) + `",operation="` + regexp.QuoteMeta(want.op) + `"\} ([0-9.]+)`)
		m := sumPattern.FindStringSubmatch(body)
		require.Len(t, m, 2, "missing _sum for %s %s", want.method, want.op)
		sumVal, parseErr := strconv.ParseFloat(m[1], 64)
		require.NoError(t, parseErr)
		require.GreaterOrEqual(t, sumVal, 0.0)
	}

	// 2. Backwards-compatible request counters, per-op counters, and in-flight gauge.
	require.Contains(t, body, "flint_http_requests_in_flight 0\n")
	require.Contains(t, body, `flint_http_requests_total{method="GET",status="200"}`)
	require.Contains(t, body, `flint_http_requests_by_operation_total{method="POST",operation="bundle",status_class="2xx"} 1`)
	require.Contains(t, body, `flint_http_requests_by_operation_total{method="GET",operation="probe",status_class="2xx"} 2`)

	// 3. Go runtime metrics.
	for _, metricName := range []string{
		"flint_go_goroutines",
		"flint_go_memstats_alloc_bytes",
		"flint_go_memstats_heap_inuse_bytes",
		"flint_go_memstats_sys_bytes",
		"flint_go_gc_cycles_total",
		"flint_go_gc_pause_seconds_total",
	} {
		require.Contains(t, body, "# TYPE "+metricName+" ")
		require.Contains(t, body, metricName+" ")
	}

	// 4. SQL DB pool metrics for both primary and analytics roles.
	for _, metricName := range []string{
		"flint_db_connections_max_open",
		"flint_db_connections_open",
		"flint_db_connections_in_use",
		"flint_db_connections_idle",
		"flint_db_wait_count_total",
		"flint_db_wait_duration_seconds_total",
	} {
		require.Contains(t, body, metricName+`{role="primary",backend="sqlite"} `)
		require.Contains(t, body, metricName+`{role="analytics",backend="sqlite"} `)
	}
}

func TestObservabilityMetrics_StandaloneStoreDeduplicatesPoolRole(t *testing.T) {
	sqStore := openMemorySQLiteStore(t)
	srv := server.New(sqStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetAnalyticalStore(sqStore)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := ts.Client().Get(ts.URL + "/metrics")
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	body := string(raw)

	require.Contains(t, body, `flint_db_connections_max_open{role="primary",backend="sqlite"} 1`)
	require.NotContains(t, body, `role="analytics"`)
}

func TestStoreDBStats_NilSafety(t *testing.T) {
	var pgNil *postgres.Store
	_, ok := pgNil.DBStats()
	require.False(t, ok)
	_, ok = postgres.New(nil).DBStats()
	require.False(t, ok)

	var sqNil *sqlite.Store
	_, ok = sqNil.DBStats()
	require.False(t, ok)
	_, ok = sqlite.New(nil).DBStats()
	require.False(t, ok)

	var dorNil *doris.Store
	_, ok = dorNil.DBStats()
	require.False(t, ok)
	_, ok = doris.New(nil).DBStats()
	require.False(t, ok)
}

type toggleFailAnalyticalStore struct {
	*sqlite.Store
	failWrite atomic.Bool
}

func (f *toggleFailAnalyticalStore) WriteResourceWithMeta(ctx context.Context, in store.ResourceInput) (*store.ResourceRecord, error) {
	if f.failWrite.Load() {
		return nil, errors.New("replica unavailable")
	}
	return f.Store.WriteResourceWithMeta(ctx, in)
}

func getMetricsBody(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	resp, err := ts.Client().Get(ts.URL + "/metrics")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(raw)
}

func postPatientJSON(t *testing.T, ts *httptest.Server, tenant, family string) {
	t.Helper()
	payload := `{"resourceType":"Patient","name":[{"family":"` + family + `"}]}`
	resp, err := ts.Client().Post(ts.URL+"/fhir/r4/"+tenant+"/Patient", "application/fhir+json", strings.NewReader(payload))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusCreated, resp.StatusCode)
}

func TestObservabilityMetrics_HybridOutboxWorkerAndSyncAnalytics(t *testing.T) {
	// Standalone server and closed server return safely from StartHybridOutboxWorker.
	standalone := server.New(openMemorySQLiteStore(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	stopNoop := standalone.StartHybridOutboxWorker(20 * time.Millisecond)
	stopNoop()
	require.NoError(t, standalone.Close())

	primary := openMemorySQLiteStore(t)
	repBase := openMemorySQLiteStore(t)
	replica := &toggleFailAnalyticalStore{Store: repBase}

	srv := server.New(primary, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetAnalyticalStore(replica)
	server.RegisterDefaultResourceTypes(srv)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Fail replication so an entry lands in the durable outbox.
	replica.failWrite.Store(true)
	postPatientJSON(t, ts, "default", "OutboxSync")

	body := getMetricsBody(t, ts)
	require.Contains(t, body, "# TYPE flint_hybrid_outbox_pending gauge\n")
	require.Contains(t, body, "flint_hybrid_outbox_pending 1\n")
	require.Contains(t, body, "# TYPE flint_hybrid_outbox_replayed_total counter\n")
	require.Contains(t, body, "flint_hybrid_outbox_replayed_total 0\n")

	// Recover replica and trigger $sync-analytics; it should replay the outbox first.
	replica.failWrite.Store(false)
	syncResp, err := ts.Client().Post(ts.URL+"/fhir/r4/default/$sync-analytics", "application/fhir+json", strings.NewReader(`{"resourceType":"Parameters"}`))
	require.NoError(t, err)
	defer syncResp.Body.Close()
	require.Equal(t, http.StatusOK, syncResp.StatusCode)
	syncRaw, err := io.ReadAll(syncResp.Body)
	require.NoError(t, err)

	var syncParams struct {
		Parameter []struct {
			Name         string `json:"name"`
			ValueInteger *int   `json:"valueInteger"`
		} `json:"parameter"`
	}
	require.NoError(t, json.Unmarshal(syncRaw, &syncParams))
	paramInts := make(map[string]int)
	for _, p := range syncParams.Parameter {
		if p.ValueInteger != nil {
			paramInts[p.Name] = *p.ValueInteger
		}
	}
	require.GreaterOrEqual(t, paramInts["outboxReplayed"], 1)
	require.Equal(t, 0, paramInts["outboxPending"])

	body = getMetricsBody(t, ts)
	require.Contains(t, body, "flint_hybrid_outbox_pending 0\n")
	require.Contains(t, body, "flint_hybrid_outbox_replayed_total 1\n")

	// Start the background outbox worker, enqueue a second failure, then recover.
	stopWorker := srv.StartHybridOutboxWorker(20 * time.Millisecond)
	defer stopWorker()

	replica.failWrite.Store(true)
	postPatientJSON(t, ts, "default", "OutboxWorker")
	body = getMetricsBody(t, ts)
	require.Contains(t, body, "flint_hybrid_outbox_pending 1\n")

	replica.failWrite.Store(false)
	require.Eventually(t, func() bool {
		m := getMetricsBody(t, ts)
		return strings.Contains(m, "flint_hybrid_outbox_pending 0\n") &&
			strings.Contains(m, "flint_hybrid_outbox_replayed_total 2\n")
	}, 2*time.Second, 20*time.Millisecond)

	// Explicit stop and Close must be idempotent and clean.
	stopWorker()
	stopWorker()
	require.NoError(t, srv.Close())
	stopAfterClose := srv.StartHybridOutboxWorker(20 * time.Millisecond)
	stopAfterClose()
}
