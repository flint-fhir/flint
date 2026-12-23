package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/flint-fhir/flint/ingest/workflow"
)

type Config struct {
	Target         string        // "http", "store", "temporal"
	Backend        string        // "postgres", "sqlite", "doris", "postgres+doris", "sqlite+doris" (for store target)
	Wire           string        // "json" or "proto" (for http target)
	URL            string        // e.g. "http://localhost:8080/fhir/r4/loadtest"
	Rate           int           // target bundles/sec (0 = unthrottled benchmark)
	Duration       time.Duration // test duration
	Workers        int           // number of concurrent workers
	BundleSize     int           // number of entries per bundle (1-5)
	Tenant         string        // tenant ID
	PGDSN          string        // Postgres DSN (for store target)
	SQLitePath     string        // SQLite path (for sqlite / sqlite+doris store target)
	DorisDSN       string        // Apache Doris MySQL DSN (for doris / *+doris store target)
	DBDriver       string        // SQL driver name override (for testing)
	TemporalAddr   string        // Temporal host:port (for temporal target)
	WorkflowRunner func(ctx context.Context, bundleID string, input workflow.IngestInput) error
}

type Metrics struct {
	totalBundles   atomic.Int64
	totalResources atomic.Int64
	status2xx      atomic.Int64
	status4xx      atomic.Int64
	status5xx      atomic.Int64
	totalErrors    atomic.Int64

	mu        sync.Mutex
	latencies []time.Duration
}

func (m *Metrics) recordLatency(d time.Duration) {
	m.mu.Lock()
	if len(m.latencies) < 500000 { // cap in-memory sample size
		m.latencies = append(m.latencies, d)
	}
	m.mu.Unlock()
}

func parseLoadConfig(args []string) (Config, error) {
	cfg := Config{}
	fs := flag.NewFlagSet("loadtest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.Target, "target", "http", "Target mode: http, store, temporal")
	fs.StringVar(&cfg.Backend, "backend", "postgres", "Storage backend for -target=store: postgres, sqlite, doris, postgres+doris, sqlite+doris")
	fs.StringVar(&cfg.Wire, "wire", "json", "HTTP wire format for -target=http: json or proto (application/x-protobuf)")
	fs.StringVar(&cfg.URL, "url", "http://localhost:8082/fhir/r4/loadtest", "Flint HTTP server bundle URL")
	fs.IntVar(&cfg.Rate, "rate", 1000, "Target bundles/second (0 for maximum uncapped throughput)")
	fs.DurationVar(&cfg.Duration, "duration", 30*time.Second, "Test run duration (e.g. 30s, 5m, 1h)")
	fs.IntVar(&cfg.Workers, "workers", 50, "Number of concurrent workers")
	fs.IntVar(&cfg.BundleSize, "bundle-size", 5, "Number of Big 5 resources per Bundle (1-5)")
	fs.StringVar(&cfg.Tenant, "tenant", "loadtest", "Tenant ID")
	fs.StringVar(&cfg.PGDSN, "pg-dsn", "postgres://flint:flint@localhost:5432/flint?sslmode=disable", "Postgres DSN")
	fs.StringVar(&cfg.SQLitePath, "sqlite-path", ":memory:", "SQLite database path (for -backend=sqlite or sqlite+doris)")
	fs.StringVar(&cfg.DorisDSN, "doris-dsn", "root@tcp(127.0.0.1:9030)/flint?parseTime=true", "Apache Doris MySQL DSN (for -backend=doris or *+doris)")
	fs.StringVar(&cfg.TemporalAddr, "temporal-addr", "localhost:7233", "Temporal service address")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func executeLoadTest(ctx context.Context, cfg Config) (*Metrics, time.Duration, error) {
	fmt.Println("==================================================")
	fmt.Println("⚡ Flint High-Throughput Load Testing Harness")
	fmt.Printf("   Target:      %s\n", cfg.Target)
	if cfg.Target == "http" {
		fmt.Printf("   Endpoint:    %s\n", cfg.URL)
	}
	fmt.Printf("   Target Rate: %d bundles/sec\n", cfg.Rate)
	fmt.Printf("   Duration:    %s\n", cfg.Duration)
	fmt.Printf("   Workers:     %d\n", cfg.Workers)
	fmt.Printf("   Bundle Size: %d resources/bundle\n", cfg.BundleSize)
	fmt.Println("==================================================")

	ctx, runCancel := context.WithTimeout(ctx, cfg.Duration)
	defer runCancel()

	metrics := &Metrics{
		latencies: make([]time.Duration, 0, 100000),
	}

	start := time.Now()

	switch cfg.Target {
	case "http":
		runHTTPLoad(ctx, cfg, metrics)
	case "store":
		runStoreLoad(ctx, cfg, metrics)
	case "temporal":
		runTemporalLoad(ctx, cfg, metrics)
	default:
		return nil, 0, fmt.Errorf("unknown target mode: %s", cfg.Target)
	}

	elapsed := time.Since(start)
	printReport(cfg, metrics, elapsed)
	return metrics, elapsed, nil
}

func main() {
	cfg, err := parseLoadConfig(os.Args[1:])
	if err != nil {
		os.Exit(2)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	_, _, err = executeLoadTest(ctx, cfg)
	cancel()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func printReport(cfg Config, m *Metrics, elapsed time.Duration) {
	total := m.totalBundles.Load()
	resTotal := m.totalResources.Load()
	secs := elapsed.Seconds()
	avgBps := float64(total) / secs
	avgRps := float64(resTotal) / secs

	m.mu.Lock()
	lats := make([]time.Duration, len(m.latencies))
	copy(lats, m.latencies)
	m.mu.Unlock()

	sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })

	var p50, p90, p95, p99, minLat, maxLat time.Duration
	if len(lats) > 0 {
		minLat = lats[0]
		maxLat = lats[len(lats)-1]
		p50 = lats[len(lats)*50/100]
		p90 = lats[len(lats)*90/100]
		p95 = lats[len(lats)*95/100]
		p99 = lats[len(lats)*99/100]
	}

	fmt.Println("\n==================================================")
	fmt.Println("📊 Flint Load Test Summary Report")
	fmt.Println("==================================================")
	fmt.Printf("Duration:         %s\n", elapsed.Round(time.Millisecond))
	fmt.Printf("Total Bundles:    %d\n", total)
	fmt.Printf("Total Resources:  %d\n", resTotal)
	fmt.Printf("Avg Throughput:   %.1f bundles/sec (%.1f resources/sec)\n", avgBps, avgRps)
	fmt.Printf("Success (2xx):    %d (%.2f%%)\n", m.status2xx.Load(), ratio(m.status2xx.Load(), total))
	fmt.Printf("Client Err (4xx): %d\n", m.status4xx.Load())
	fmt.Printf("Server Err (5xx): %d\n", m.status5xx.Load())
	fmt.Printf("Transport Errors: %d\n", m.totalErrors.Load())
	fmt.Println("--------------------------------------------------")
	fmt.Println("Latency Distribution:")
	fmt.Printf("  Min:   %s\n", minLat)
	fmt.Printf("  p50:   %s\n", p50)
	fmt.Printf("  p90:   %s\n", p90)
	fmt.Printf("  p95:   %s\n", p95)
	fmt.Printf("  p99:   %s\n", p99)
	fmt.Printf("  Max:   %s\n", maxLat)
	fmt.Println("==================================================")
}

func ratio(num, den int64) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den) * 100
}
