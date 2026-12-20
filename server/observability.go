package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flint-fhir/flint/store"
)

var httpDurationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

func (s *Server) storageBackendLabel() string {
	if s.store == nil {
		return "none"
	}
	if hyb := s.hybridStore(); hyb != nil {
		return "hybrid(" + hyb.BackendName() + ")"
	}
	if as, ok := s.store.(store.AnalyticalStore); ok && !store.IsNil(as) {
		return as.BackendName()
	}
	return string(store.BackendPostgres)
}

func (s *Server) attachStorageTopology(payload map[string]any) {
	payload["storageBackend"] = s.storageBackendLabel()
	if s.analyticalStore != nil && !store.IsNil(s.analyticalStore) {
		payload["analyticalBackend"] = s.analyticalStore.BackendName()
	}
	if hyb := s.hybridStore(); hyb != nil {
		repMap := map[string]any{
			"replicatedWrites":     hyb.ReplicatedWrites(),
			"replicatedDeletes":    hyb.ReplicatedDeletes(),
			"replicationErrors":    hyb.ReplicationErrors(),
			"totalSyncedResources": hyb.SyncedResources(),
		}
		if lastSync := hyb.LastSyncTime(); !lastSync.IsZero() {
			repMap["lastSyncTime"] = lastSync.Format(time.RFC3339)
		}
		payload["hybridReplication"] = repMap
	}
}

type durationHistogram struct {
	buckets    [12]uint64 // 11 finite bounds in httpDurationBuckets + 1 (+Inf)
	sumSeconds float64
	count      uint64
}

func (h *durationHistogram) observe(durSeconds float64) {
	if durSeconds < 0 {
		durSeconds = 0
	}
	idx := len(httpDurationBuckets)
	for i, bound := range httpDurationBuckets {
		if durSeconds <= bound {
			idx = i
			break
		}
	}
	h.buckets[idx]++
	h.sumSeconds += durSeconds
	h.count++
}

type serverMetrics struct {
	mu                              sync.Mutex
	requestsByMethodStatus          map[string]uint64
	requestsByOpStatus              map[string]uint64
	durationHistByOp                map[string]*durationHistogram
	requestsInFlight                atomic.Int64
	requestCountTotal               atomic.Uint64
	durationMicrosTotal             atomic.Uint64
	cdcPublishedTotal               atomic.Uint64
	cdcPublishErrorsTotal           atomic.Uint64
	subscriptionsDeliveredTotal     atomic.Uint64
	subscriptionDeliveryErrorsTotal atomic.Uint64
	sqlOnFHIRRunsTotal              atomic.Uint64
	hl7v2IngestedTotal              atomic.Uint64
	hl7v2ErrorsTotal                atomic.Uint64
	hl7v2MLLPIngestedTotal          atomic.Uint64
	ccdaImportedTotal               atomic.Uint64
	ccdaExportedTotal               atomic.Uint64
	ccdaErrorsTotal                 atomic.Uint64
}

func newServerMetrics() *serverMetrics {
	return &serverMetrics{
		requestsByMethodStatus: make(map[string]uint64),
		requestsByOpStatus:     make(map[string]uint64),
		durationHistByOp:       make(map[string]*durationHistogram),
	}
}

func statusClassLabel(status int) string {
	switch {
	case status >= 200 && status < 300:
		return "2xx"
	case status >= 300 && status < 400:
		return "3xx"
	case status >= 400 && status < 500:
		return "4xx"
	case status >= 500 && status < 600:
		return "5xx"
	default:
		return "other"
	}
}

func classifyDollarOp(seg string) string {
	switch seg {
	case "$export", "$everything", "$validate", "$certify", "$sql", "$run", "$mcp", "$ingest-hl7v2", "$import-ccda", "$ccda":
		return seg
	default:
		return "$operation"
	}
}

func classifyMetricOperation(method, rawPath string) string {
	trimmed := strings.Trim(rawPath, "/")
	if trimmed == "" {
		return "other"
	}
	parts := strings.Split(trimmed, "/")
	switch parts[0] {
	case "healthz", "readyz", "metrics":
		return "probe"
	case ".well-known", "oauth2":
		return "smart"
	case "cds-services":
		return "cds"
	}
	if len(parts) < 2 || parts[0] != "fhir" || parts[1] != "r4" {
		return "other"
	}
	tail := parts[2:]
	if len(tail) == 0 {
		if method == http.MethodPost {
			return "bundle"
		}
		return "other"
	}
	// Strip optional {tenant} segment (tenant slugs are lowercase; resource types begin with uppercase ASCII).
	first := tail[0]
	isFHIRType := len(first) > 0 && first[0] >= 'A' && first[0] <= 'Z'
	if !isFHIRType && !strings.HasPrefix(first, "$") && first != "metadata" && first != "healthz" && first != "readyz" && first != "metrics" && first != ".well-known" && first != "cds-services" && first != "_history" && first != "openapi.json" {
		tail = tail[1:]
		if len(tail) == 0 {
			if method == http.MethodPost {
				return "bundle"
			}
			return "other"
		}
	}
	if len(tail) == 1 && (tail[0] == "healthz" || tail[0] == "readyz" || tail[0] == "metrics") {
		return "probe"
	}
	if tail[0] == "metadata" || tail[0] == "openapi.json" {
		return "metadata"
	}
	if tail[0] == ".well-known" {
		return "smart"
	}
	if tail[0] == "cds-services" {
		return "cds"
	}
	for i := len(tail) - 1; i >= 0; i-- {
		if strings.HasPrefix(tail[i], "$") {
			return classifyDollarOp(tail[i])
		}
	}
	if slices.Contains(tail, "_history") {
		return "history"
	}
	if method == http.MethodPost && tail[len(tail)-1] == "_search" {
		return "search"
	}
	if method == http.MethodGet && len(tail) == 1 {
		return "search"
	}
	if method == http.MethodGet || method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete {
		return "crud"
	}
	return "other"
}

func (m *serverMetrics) recordRequestWithOp(method, op string, status int, dur time.Duration) {
	if m == nil {
		return
	}
	if op == "" {
		op = "other"
	}
	m.requestCountTotal.Add(1)
	if micros := dur.Microseconds(); micros > 0 {
		m.durationMicrosTotal.Add(uint64(micros))
	}
	statusKey := method + ":" + strconv.Itoa(status)
	opStatusKey := method + "|" + op + "|" + statusClassLabel(status)
	opHistKey := method + "|" + op

	m.mu.Lock()
	m.requestsByMethodStatus[statusKey]++
	if m.requestsByOpStatus == nil {
		m.requestsByOpStatus = make(map[string]uint64)
	}
	m.requestsByOpStatus[opStatusKey]++
	if op != "probe" {
		if m.durationHistByOp == nil {
			m.durationHistByOp = make(map[string]*durationHistogram)
		}
		h, ok := m.durationHistByOp[opHistKey]
		if !ok {
			h = &durationHistogram{}
			m.durationHistByOp[opHistKey] = h
		}
		h.observe(dur.Seconds())
	}
	m.mu.Unlock()
}

// metricsMiddleware instruments HTTP requests with Prometheus-compatible request counters, latency histograms, and in-flight concurrency.
func (s *Server) metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op := classifyMetricOperation(r.Method, r.URL.Path)
		if s.metrics != nil && op != "probe" {
			s.metrics.requestsInFlight.Add(1)
			defer s.metrics.requestsInFlight.Add(-1)
		}
		start := time.Now()
		mrw := &auditResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(mrw, r)
		if s.metrics != nil {
			s.metrics.recordRequestWithOp(r.Method, op, mrw.statusCode, time.Since(start))
		}
	})
}

// handleHealthz serves GET /healthz and GET /fhir/r4/{tenant}/healthz liveness probes.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	payload := map[string]any{
		"status":      "ok",
		"service":     "flintd",
		"fhirVersion": "4.0.1",
	}
	s.attachStorageTopology(payload)
	_ = json.NewEncoder(w).Encode(payload)
}

// handleReadyz serves GET /readyz and GET /fhir/r4/{tenant}/readyz readiness probes.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if s.store != nil {
		if err := s.store.Ping(r.Context()); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "not_ready",
				"store":  "error",
				"error":  err.Error(),
			})
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	payload := map[string]any{
		"status":                  "ready",
		"store":                   "ok",
		"registeredResourceTypes": len(s.protoRegistry),
	}
	s.attachStorageTopology(payload)
	_ = json.NewEncoder(w).Encode(payload)
}

type durationHistogramSnapshot struct {
	buckets    [12]uint64
	sumSeconds float64
	count      uint64
}

type dbPoolMetricSample struct {
	role    string
	backend string
	stats   store.DBPoolStats
}

func unwrapBaseStore(v any) any {
	for v != nil {
		u, ok := v.(interface{ Unwrap() store.Store })
		if !ok {
			break
		}
		next := u.Unwrap()
		if next == nil || any(next) == v {
			break
		}
		v = next
	}
	return v
}

func storeBackendName(raw any) string {
	if ab, ok := raw.(interface{ BackendName() string }); ok && !store.IsNil(raw) {
		return ab.BackendName()
	}
	return string(store.BackendPostgres)
}

func (s *Server) resolveDBPoolSamples() []dbPoolMetricSample {
	if s == nil {
		return nil
	}
	var primRaw, anaRaw any
	if hyb := s.hybridStore(); hyb != nil {
		primRaw = unwrapBaseStore(hyb.Primary())
		anaRaw = unwrapBaseStore(hyb.Replica())
	} else {
		primRaw = unwrapBaseStore(s.store)
		anaRaw = unwrapBaseStore(s.analyticalStore)
	}

	var samples []dbPoolMetricSample
	if primRaw != nil && !store.IsNil(primRaw) {
		if dp, ok := primRaw.(store.DBStatsProvider); ok {
			if st, active := dp.DBStats(); active {
				samples = append(samples, dbPoolMetricSample{
					role:    "primary",
					backend: storeBackendName(primRaw),
					stats:   st,
				})
			}
		}
	}
	if anaRaw != nil && !store.IsNil(anaRaw) && anaRaw != primRaw {
		if dp, ok := anaRaw.(store.DBStatsProvider); ok {
			if st, active := dp.DBStats(); active {
				samples = append(samples, dbPoolMetricSample{
					role:    "analytics",
					backend: storeBackendName(anaRaw),
					stats:   st,
				})
			}
		}
	}
	return samples
}

func writeGoRuntimeMetrics(b *strings.Builder) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	goroutines := runtime.NumGoroutine()

	runtimeMetrics := []struct {
		name  string
		mtype string
		help  string
		val   string
	}{
		{"flint_go_goroutines", "gauge", "Current number of active goroutines.", strconv.Itoa(goroutines)},
		{"flint_go_memstats_alloc_bytes", "gauge", "Number of bytes allocated and still in use.", strconv.FormatUint(ms.Alloc, 10)},
		{"flint_go_memstats_heap_inuse_bytes", "gauge", "Number of bytes in in-use heap spans.", strconv.FormatUint(ms.HeapInuse, 10)},
		{"flint_go_memstats_sys_bytes", "gauge", "Total bytes of memory obtained from the OS.", strconv.FormatUint(ms.Sys, 10)},
		{"flint_go_gc_cycles_total", "counter", "Total number of completed garbage collection cycles.", strconv.FormatUint(uint64(ms.NumGC), 10)},
		{"flint_go_gc_pause_seconds_total", "counter", "Cumulative garbage collection stop-the-world pause duration in seconds.", fmt.Sprintf("%.6f", float64(ms.PauseTotalNs)/1e9)},
	}
	for _, rm := range runtimeMetrics {
		fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n%s %s\n", rm.name, rm.help, rm.name, rm.mtype, rm.name, rm.val)
	}
}

func writeDBPoolMetrics(b *strings.Builder, samples []dbPoolMetricSample) {
	if len(samples) == 0 {
		return
	}
	specs := []struct {
		name  string
		mtype string
		help  string
		val   func(store.DBPoolStats) string
	}{
		{"flint_db_connections_max_open", "gauge", "Maximum number of open connections configured on the SQL pool.", func(st store.DBPoolStats) string { return strconv.Itoa(st.MaxOpenConnections) }},
		{"flint_db_connections_open", "gauge", "Current number of established connections (in-use + idle).", func(st store.DBPoolStats) string { return strconv.Itoa(st.OpenConnections) }},
		{"flint_db_connections_in_use", "gauge", "Current number of SQL connections currently in use.", func(st store.DBPoolStats) string { return strconv.Itoa(st.InUse) }},
		{"flint_db_connections_idle", "gauge", "Current number of idle SQL connections in the pool.", func(st store.DBPoolStats) string { return strconv.Itoa(st.Idle) }},
		{"flint_db_wait_count_total", "counter", "Total number of connections waited for on the SQL pool.", func(st store.DBPoolStats) string { return strconv.FormatInt(st.WaitCount, 10) }},
		{"flint_db_wait_duration_seconds_total", "counter", "Total time blocked waiting for a new SQL connection in seconds.", func(st store.DBPoolStats) string { return fmt.Sprintf("%.6f", st.WaitDuration.Seconds()) }},
	}
	for _, sp := range specs {
		fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n", sp.name, sp.help, sp.name, sp.mtype)
		for _, sample := range samples {
			fmt.Fprintf(b, "%s{role=%q,backend=%q} %s\n", sp.name, sample.role, sample.backend, sp.val(sample.stats))
		}
	}
}

// handleMetrics serves GET /metrics and GET /fhir/r4/{tenant}/metrics in Prometheus exposition format.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder

	b.WriteString("# HELP flint_up Whether the Flint FHIR R4 server is up (1 = up).\n")
	b.WriteString("# TYPE flint_up gauge\n")
	b.WriteString("flint_up 1\n")

	b.WriteString("# HELP flint_registered_resource_types Total number of registered FHIR R4 Protobuf resource types.\n")
	b.WriteString("# TYPE flint_registered_resource_types gauge\n")
	fmt.Fprintf(&b, "flint_registered_resource_types %d\n", len(s.protoRegistry))

	s.exportMu.RLock()
	inMemJobs := len(s.exportJobs)
	s.exportMu.RUnlock()
	b.WriteString("# HELP flint_bulk_export_jobs_in_memory Number of Bulk Data ($export) jobs cached in memory.\n")
	b.WriteString("# TYPE flint_bulk_export_jobs_in_memory gauge\n")
	fmt.Fprintf(&b, "flint_bulk_export_jobs_in_memory %d\n", inMemJobs)

	var (
		inFlight       int64
		cdcPub         uint64
		cdcErr         uint64
		subDelivered   uint64
		subDeliveryErr uint64
		methodStatuses []string
		countsByKey    map[string]uint64
		opStatusKeys   []string
		opStatusCounts map[string]uint64
		histKeys       []string
		histSnapshots  map[string]durationHistogramSnapshot
	)
	if s.metrics != nil {
		inFlight = s.metrics.requestsInFlight.Load()
		cdcPub = s.metrics.cdcPublishedTotal.Load()
		cdcErr = s.metrics.cdcPublishErrorsTotal.Load()
		subDelivered = s.metrics.subscriptionsDeliveredTotal.Load()
		subDeliveryErr = s.metrics.subscriptionDeliveryErrorsTotal.Load()

		s.metrics.mu.Lock()
		countsByKey = make(map[string]uint64, len(s.metrics.requestsByMethodStatus))
		for k, v := range s.metrics.requestsByMethodStatus {
			countsByKey[k] = v
			methodStatuses = append(methodStatuses, k)
		}
		opStatusCounts = make(map[string]uint64, len(s.metrics.requestsByOpStatus))
		for k, v := range s.metrics.requestsByOpStatus {
			opStatusCounts[k] = v
			opStatusKeys = append(opStatusKeys, k)
		}
		histSnapshots = make(map[string]durationHistogramSnapshot, len(s.metrics.durationHistByOp))
		for k, h := range s.metrics.durationHistByOp {
			histSnapshots[k] = durationHistogramSnapshot{
				buckets:    h.buckets,
				sumSeconds: h.sumSeconds,
				count:      h.count,
			}
			histKeys = append(histKeys, k)
		}
		s.metrics.mu.Unlock()
		sort.Strings(methodStatuses)
		sort.Strings(opStatusKeys)
		sort.Strings(histKeys)
	}

	b.WriteString("# HELP flint_http_requests_in_flight Current number of in-flight FHIR API HTTP requests.\n")
	b.WriteString("# TYPE flint_http_requests_in_flight gauge\n")
	fmt.Fprintf(&b, "flint_http_requests_in_flight %d\n", inFlight)

	b.WriteString("# HELP flint_http_requests_total Total number of HTTP requests processed by method and status.\n")
	b.WriteString("# TYPE flint_http_requests_total counter\n")
	for _, k := range methodStatuses {
		parts := strings.SplitN(k, ":", 2)
		if len(parts) == 2 {
			fmt.Fprintf(&b, "flint_http_requests_total{method=%q,status=%q} %d\n", parts[0], parts[1], countsByKey[k])
		}
	}

	b.WriteString("# HELP flint_http_requests_by_operation_total Total number of HTTP requests processed by method, FHIR operation, and status class.\n")
	b.WriteString("# TYPE flint_http_requests_by_operation_total counter\n")
	for _, k := range opStatusKeys {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) == 3 {
			fmt.Fprintf(&b, "flint_http_requests_by_operation_total{method=%q,operation=%q,status_class=%q} %d\n", parts[0], parts[1], parts[2], opStatusCounts[k])
		}
	}

	b.WriteString("# HELP flint_http_request_duration_seconds HTTP request latency distribution for FHIR API requests (excluding operational probes).\n")
	b.WriteString("# TYPE flint_http_request_duration_seconds histogram\n")
	for _, k := range histKeys {
		parts := strings.SplitN(k, "|", 2)
		if len(parts) != 2 {
			continue
		}
		snap := histSnapshots[k]
		var cumulative uint64
		for bi, bound := range httpDurationBuckets {
			cumulative += snap.buckets[bi]
			le := strconv.FormatFloat(bound, 'g', -1, 64)
			fmt.Fprintf(&b, "flint_http_request_duration_seconds_bucket{method=%q,operation=%q,le=%q} %d\n", parts[0], parts[1], le, cumulative)
		}
		cumulative += snap.buckets[len(httpDurationBuckets)]
		fmt.Fprintf(&b, "flint_http_request_duration_seconds_bucket{method=%q,operation=%q,le=\"+Inf\"} %d\n", parts[0], parts[1], cumulative)
		fmt.Fprintf(&b, "flint_http_request_duration_seconds_sum{method=%q,operation=%q} %.6f\n", parts[0], parts[1], snap.sumSeconds)
		fmt.Fprintf(&b, "flint_http_request_duration_seconds_count{method=%q,operation=%q} %d\n", parts[0], parts[1], snap.count)
	}

	b.WriteString("# HELP flint_cdc_events_published_total Total number of FHIR CDC events published to AutoMQ.\n")
	b.WriteString("# TYPE flint_cdc_events_published_total counter\n")
	fmt.Fprintf(&b, "flint_cdc_events_published_total %d\n", cdcPub)

	b.WriteString("# HELP flint_cdc_publish_errors_total Total number of AutoMQ CDC publish errors.\n")
	b.WriteString("# TYPE flint_cdc_publish_errors_total counter\n")
	fmt.Fprintf(&b, "flint_cdc_publish_errors_total %d\n", cdcErr)

	b.WriteString("# HELP flint_subscriptions_delivered_total Total number of FHIR Subscription rest-hook notifications delivered.\n")
	b.WriteString("# TYPE flint_subscriptions_delivered_total counter\n")
	fmt.Fprintf(&b, "flint_subscriptions_delivered_total %d\n", subDelivered)

	b.WriteString("# HELP flint_subscription_delivery_errors_total Total number of FHIR Subscription rest-hook delivery errors.\n")
	b.WriteString("# TYPE flint_subscription_delivery_errors_total counter\n")
	fmt.Fprintf(&b, "flint_subscription_delivery_errors_total %d\n", subDeliveryErr)

	var hybWrites, hybDeletes, hybErrors, hybSynced, hybOutboxReplayed uint64
	var hybOutboxPending int
	if hyb := s.hybridStore(); hyb != nil {
		hybWrites = hyb.ReplicatedWrites()
		hybDeletes = hyb.ReplicatedDeletes()
		hybErrors = hyb.ReplicationErrors()
		hybSynced = hyb.SyncedResources()
		hybOutboxReplayed = hyb.ReplayedOutboxEntries()
		outboxCtx := context.Background()
		if r != nil {
			outboxCtx = r.Context()
		}
		outboxCtx, cancelOutbox := context.WithTimeout(outboxCtx, 2*time.Second)
		if pending, err := hyb.PendingOutboxCount(outboxCtx, ""); err == nil {
			hybOutboxPending = pending
		}
		cancelOutbox()
	}
	var sqlRuns uint64
	if s.metrics != nil {
		sqlRuns = s.metrics.sqlOnFHIRRunsTotal.Load()
	}
	analyticalLabel := "none"
	if s.analyticalStore != nil && !store.IsNil(s.analyticalStore) {
		analyticalLabel = s.analyticalStore.BackendName()
	}
	b.WriteString("# HELP flint_storage_backend_info Configured Flint storage and analytical backend topology.\n")
	b.WriteString("# TYPE flint_storage_backend_info gauge\n")
	fmt.Fprintf(&b, "flint_storage_backend_info{backend=%q,analytical_backend=%q} 1\n", s.storageBackendLabel(), analyticalLabel)

	b.WriteString("# HELP flint_hybrid_replicated_writes_total Total number of FHIR resource writes replicated to the analytical store in hybrid mode.\n")
	b.WriteString("# TYPE flint_hybrid_replicated_writes_total counter\n")
	fmt.Fprintf(&b, "flint_hybrid_replicated_writes_total %d\n", hybWrites)

	b.WriteString("# HELP flint_hybrid_replicated_deletes_total Total number of FHIR resource deletes replicated to the analytical store in hybrid mode.\n")
	b.WriteString("# TYPE flint_hybrid_replicated_deletes_total counter\n")
	fmt.Fprintf(&b, "flint_hybrid_replicated_deletes_total %d\n", hybDeletes)

	b.WriteString("# HELP flint_hybrid_replication_errors_total Total number of hybrid OLTP-to-OLAP replication errors.\n")
	b.WriteString("# TYPE flint_hybrid_replication_errors_total counter\n")
	fmt.Fprintf(&b, "flint_hybrid_replication_errors_total %d\n", hybErrors)

	b.WriteString("# HELP flint_hybrid_synced_resources_total Total number of FHIR resources backfilled via $sync-analytics.\n")
	b.WriteString("# TYPE flint_hybrid_synced_resources_total counter\n")
	fmt.Fprintf(&b, "flint_hybrid_synced_resources_total %d\n", hybSynced)

	b.WriteString("# HELP flint_hybrid_outbox_replayed_total Total number of durable hybrid replication outbox entries successfully replayed.\n")
	b.WriteString("# TYPE flint_hybrid_outbox_replayed_total counter\n")
	fmt.Fprintf(&b, "flint_hybrid_outbox_replayed_total %d\n", hybOutboxReplayed)

	b.WriteString("# HELP flint_hybrid_outbox_pending Number of pending durable hybrid replication outbox entries awaiting retry.\n")
	b.WriteString("# TYPE flint_hybrid_outbox_pending gauge\n")
	fmt.Fprintf(&b, "flint_hybrid_outbox_pending %d\n", hybOutboxPending)

	b.WriteString("# HELP flint_sqlonfhir_runs_total Total number of HL7 SQL-on-FHIR v2 ViewDefinition executions.\n")
	b.WriteString("# TYPE flint_sqlonfhir_runs_total counter\n")
	fmt.Fprintf(&b, "flint_sqlonfhir_runs_total %d\n", sqlRuns)

	var otlpExported, otlpErrors, otlpDropped uint64
	if s.tracer != nil {
		otlpExported = s.tracer.ExportedSpans()
		otlpErrors = s.tracer.ExportErrors()
		otlpDropped = s.tracer.DroppedSpans()
	}
	b.WriteString("# HELP flint_otlp_spans_exported_total Total number of OpenTelemetry spans exported via OTLP/HTTP.\n")
	b.WriteString("# TYPE flint_otlp_spans_exported_total counter\n")
	fmt.Fprintf(&b, "flint_otlp_spans_exported_total %d\n", otlpExported)

	b.WriteString("# HELP flint_otlp_export_errors_total Total number of OpenTelemetry OTLP/HTTP export errors.\n")
	b.WriteString("# TYPE flint_otlp_export_errors_total counter\n")
	fmt.Fprintf(&b, "flint_otlp_export_errors_total %d\n", otlpErrors)

	b.WriteString("# HELP flint_otlp_spans_dropped_total Total number of OpenTelemetry spans dropped due to full queue.\n")
	b.WriteString("# TYPE flint_otlp_spans_dropped_total counter\n")
	fmt.Fprintf(&b, "flint_otlp_spans_dropped_total %d\n", otlpDropped)

	var v2Ingested, v2Err, v2MLLP, ccdaIn, ccdaOut, ccdaErr uint64
	if s.metrics != nil {
		v2Ingested = s.metrics.hl7v2IngestedTotal.Load()
		v2Err = s.metrics.hl7v2ErrorsTotal.Load()
		v2MLLP = s.metrics.hl7v2MLLPIngestedTotal.Load()
		ccdaIn = s.metrics.ccdaImportedTotal.Load()
		ccdaOut = s.metrics.ccdaExportedTotal.Load()
		ccdaErr = s.metrics.ccdaErrorsTotal.Load()
	}
	b.WriteString("# HELP flint_hl7v2_messages_ingested_total Total number of HL7 v2.x messages ingested via HTTP or MLLP.\n")
	b.WriteString("# TYPE flint_hl7v2_messages_ingested_total counter\n")
	fmt.Fprintf(&b, "flint_hl7v2_messages_ingested_total %d\n", v2Ingested)

	b.WriteString("# HELP flint_hl7v2_messages_errors_total Total number of HL7 v2.x ingestion errors.\n")
	b.WriteString("# TYPE flint_hl7v2_messages_errors_total counter\n")
	fmt.Fprintf(&b, "flint_hl7v2_messages_errors_total %d\n", v2Err)

	b.WriteString("# HELP flint_hl7v2_mllp_messages_total Total number of HL7 v2.x messages ingested over MLLP TCP.\n")
	b.WriteString("# TYPE flint_hl7v2_mllp_messages_total counter\n")
	fmt.Fprintf(&b, "flint_hl7v2_mllp_messages_total %d\n", v2MLLP)

	b.WriteString("# HELP flint_ccda_documents_imported_total Total number of C-CDA R2.1 documents imported via $import-ccda.\n")
	b.WriteString("# TYPE flint_ccda_documents_imported_total counter\n")
	fmt.Fprintf(&b, "flint_ccda_documents_imported_total %d\n", ccdaIn)

	b.WriteString("# HELP flint_ccda_documents_exported_total Total number of C-CDA R2.1 documents generated via $ccda.\n")
	b.WriteString("# TYPE flint_ccda_documents_exported_total counter\n")
	fmt.Fprintf(&b, "flint_ccda_documents_exported_total %d\n", ccdaOut)

	b.WriteString("# HELP flint_ccda_operations_errors_total Total number of C-CDA R2.1 import/export errors.\n")
	b.WriteString("# TYPE flint_ccda_operations_errors_total counter\n")
	fmt.Fprintf(&b, "flint_ccda_operations_errors_total %d\n", ccdaErr)

	writeGoRuntimeMetrics(&b)
	writeDBPoolMetrics(&b, s.resolveDBPoolSamples())

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
