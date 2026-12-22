// Command flintd runs the storage-agnostic Flint FHIR R4 API server over a
// pluggable persistence backend (--store=postgres|sqlite|doris) and optional
// analytical pushdown replica (--analytics-store=doris|sqlite|none).
//
// Usage:
//
//	# Zero-dependency embedded SQLite WAL mode:
//	go run ./cmd/flintd --store=sqlite --sqlite-dsn=flint.db
//
//	# Production PostgreSQL OLTP mode:
//	FLINT_POSTGRES_DSN="postgres://flint:flint@localhost:5432/flint?sslmode=disable" \
//	  go run ./cmd/flintd
package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"

	"github.com/flint-fhir/flint/automq"
	"github.com/flint-fhir/flint/pkg/hl7v2"
	"github.com/flint-fhir/flint/pkg/telemetry"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/postgres"
)

const (
	defaultHTTPReadHeaderTimeout = 15 * time.Second
	defaultHTTPIdleTimeout       = 120 * time.Second
	defaultShutdownTimeout       = 15 * time.Second
)

var (
	version      = server.Version
	serveTLSFunc = listenAndServeTLS
)

type stringListFlag []string

func (f *stringListFlag) String() string {
	if f == nil {
		return ""
	}
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(val string) error {
	for part := range strings.SplitSeq(val, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*f = append(*f, trimmed)
		}
	}
	return nil
}

type cliOptions struct {
	showVersion          bool
	tenantIsolation      string
	storeBackend         string
	analyticsBackend     string
	sqliteDSN            string
	referentialIntegrity string
	igPackages           stringListFlag
	igLoadExamples       bool
	txServerURL          string
	txTimeout            string
	txCacheTTL           string
	txCacheMaxEntries    int
	txAuthHeader         string
	txFailOpen           string
	otlpEndpoint         string
	otlpProtocol         string
	otlpServiceName      string
	otlpSampleRatio      string
	otlpHeaders          string
	mllpAddr             string
	mllpTenant           string
	tlsCertFile          string
	tlsKeyFile           string
	matcherMode          string
	matcherEndpoint      string
	matcherTimeout       string
	matcherAuthHeader    string
	matcherFailOpen      string
	matcherInsecureGRPC  string
	exportArtifactDir    string
}

func main() {
	logger := slog.New(telemetry.WrapSlogHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := runWithContext(
		ctx,
		os.Args[1:],
		os.Getenv,
		os.Stdout,
		logger,
		sql.Open,
		http.ListenAndServe,
	)
	stop()
	if err != nil {
		logger.Error("flintd failed", "error", err)
		os.Exit(1)
	}
}

func parseCLIOptions(args []string, errOut io.Writer) (cliOptions, error) {
	var opts cliOptions
	fs := flag.NewFlagSet("flintd", flag.ContinueOnError)
	if errOut != nil {
		fs.SetOutput(errOut)
	} else {
		fs.SetOutput(io.Discard)
	}
	fs.BoolVar(&opts.showVersion, "version", false, "Print flintd version and exit")
	fs.StringVar(&opts.tenantIsolation, "tenant-isolation", "", "Multi-tenant PostgreSQL isolation mode: 'schema' (default, schema-per-tenant) or 'shared' (shared public tables)")
	fs.StringVar(&opts.storeBackend, "store", "", "Primary operational store backend: 'postgres' (default), 'doris' (Apache Doris MoW), or 'sqlite' (embedded SQLite WAL)")
	fs.StringVar(&opts.analyticsBackend, "analytics-store", "", "Optional analytical store backend: 'doris', 'sqlite', or 'none' (enables hybrid OLTP + OLAP mode)")
	fs.StringVar(&opts.sqliteDSN, "sqlite-dsn", "", "SQLite file path or URI when --store=sqlite (e.g. 'flint.db' or ':memory:')")
	fs.StringVar(&opts.referentialIntegrity, "referential-integrity", "", "Referential integrity policy: 'lenient' (default) or 'strict' (enforces target existence on write and inbound reference conflict on delete)")
	fs.Var(&opts.igPackages, "ig-package", "Path to an HL7 FHIR R4 NPM (.tgz) archive, unpacked IG directory, or directory of .tgz packages (repeatable or comma-separated)")
	fs.BoolVar(&opts.igLoadExamples, "ig-load-examples", false, "Also load and persist clinical example resources from --ig-package archives")
	fs.StringVar(&opts.txServerURL, "tx-server-url", "", "Optional upstream FHIR R4 terminology server base URL (e.g. 'https://tx.fhir.org/r4')")
	fs.StringVar(&opts.txTimeout, "tx-timeout", "", "Per-request timeout for federated terminology calls (e.g. '5s')")
	fs.StringVar(&opts.txCacheTTL, "tx-cache-ttl", "", "In-memory LRU cache TTL for federated terminology responses (e.g. '15m', '-1s' to disable)")
	fs.IntVar(&opts.txCacheMaxEntries, "tx-cache-max-entries", 0, "Maximum cached federated terminology entries (default 4096)")
	fs.StringVar(&opts.txAuthHeader, "tx-auth-header", "", "Optional auth header for federated terminology calls (e.g. 'Bearer <token>' or 'X-Api-Key: <key>')")
	fs.StringVar(&opts.txFailOpen, "tx-fail-open", "", "Fail-open ('true', default) or fail-closed ('false') when upstream terminology server is unreachable")
	fs.StringVar(&opts.otlpEndpoint, "otlp-endpoint", "", "Optional OpenTelemetry OTLP/HTTP collector endpoint (e.g. 'http://otel-collector:4318')")
	fs.StringVar(&opts.otlpProtocol, "otlp-protocol", "", "OpenTelemetry OTLP/HTTP wire protocol: 'http/protobuf' (default) or 'http/json'")
	fs.StringVar(&opts.otlpServiceName, "otlp-service-name", "", "OpenTelemetry service.name attribute (default 'flintd')")
	fs.StringVar(&opts.otlpSampleRatio, "otlp-sample-ratio", "", "OpenTelemetry parent-based root trace sample ratio in [0.0, 1.0] (default '1.0')")
	fs.StringVar(&opts.otlpHeaders, "otlp-headers", "", "Comma-separated OpenTelemetry OTLP HTTP headers (e.g. 'Authorization=Bearer xyz')")
	fs.StringVar(&opts.mllpAddr, "mllp-addr", "", "Optional HL7 v2 MLLP v1 TCP listener address (e.g. ':2575'; disabled when empty)")
	fs.StringVar(&opts.mllpTenant, "mllp-tenant", "", "Target FHIR tenant ID for incoming MLLP connections (default 'default')")
	fs.StringVar(&opts.tlsCertFile, "tls-cert-file", "", "Optional PEM TLS certificate file to serve HTTPS (enforces TLS 1.2+)")
	fs.StringVar(&opts.tlsKeyFile, "tls-key-file", "", "Optional PEM TLS private key file to serve HTTPS (requires --tls-cert-file)")
	fs.StringVar(&opts.matcherMode, "patient-matcher-mode", "", "Patient/$match backend mode: 'builtin' (default), 'connect' (ConnectRPC), or 'grpc'")
	fs.StringVar(&opts.matcherEndpoint, "patient-matcher-endpoint", "", "External Patient/$match MPI service base URL / gRPC target")
	fs.StringVar(&opts.matcherTimeout, "patient-matcher-timeout", "", "Per-request timeout for external Patient/$match calls (e.g. '3s')")
	fs.StringVar(&opts.matcherAuthHeader, "patient-matcher-auth-header", "", "Optional auth header for external Patient/$match calls (e.g. 'Bearer <token>')")
	fs.StringVar(&opts.matcherFailOpen, "patient-matcher-fail-open", "", "Fail-open ('true') vs fail-closed ('false', default) when external Patient/$match is unavailable")
	fs.StringVar(&opts.matcherInsecureGRPC, "patient-matcher-insecure-grpc", "", "Allow plaintext gRPC transport ('true'/'false') for external Patient/$match")
	fs.StringVar(&opts.exportArtifactDir, "export-artifact-dir", "", "Directory for streaming Bulk Data $export output artifacts (env: FLINT_EXPORT_ARTIFACT_DIR)")
	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	return opts, nil
}

func parseFlags(args []string, errOut io.Writer) (showVersion bool, tenantIsolationFlag string, err error) {
	opts, err := parseCLIOptions(args, errOut)
	if err != nil {
		return false, "", err
	}
	return opts.showVersion, opts.tenantIsolation, nil
}

func parseBrokers(rawBrokers string) []string {
	var brokers []string
	for b := range strings.SplitSeq(strings.TrimSpace(rawBrokers), ",") {
		if trimmed := strings.TrimSpace(b); trimmed != "" {
			brokers = append(brokers, trimmed)
		}
	}
	return brokers
}

func resolveIGConfig(cliOpts cliOptions, getenv func(string) string) ([]string, bool) {
	paths := append([]string(nil), cliOpts.igPackages...)
	if envPaths := strings.TrimSpace(getenv("FLINT_IG_PACKAGES")); envPaths != "" {
		for p := range strings.SplitSeq(envPaths, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				paths = append(paths, trimmed)
			}
		}
	}
	loadExamples := cliOpts.igLoadExamples || strings.EqualFold(strings.TrimSpace(getenv("FLINT_IG_LOAD_EXAMPLES")), "true")
	return paths, loadExamples
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func run(
	args []string,
	getenv func(string) string,
	out io.Writer,
	logger *slog.Logger,
	openDB func(driverName, dsn string) (*sql.DB, error),
	serve func(addr string, handler http.Handler) error,
) error {
	return runWithContext(context.Background(), args, getenv, out, logger, openDB, serve)
}

func runWithContext(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	out io.Writer,
	logger *slog.Logger,
	openDB func(driverName, dsn string) (*sql.DB, error),
	serve func(addr string, handler http.Handler) error,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cliOpts, err := parseCLIOptions(args, out)
	if err != nil {
		return err
	}
	if cliOpts.showVersion {
		_, _ = fmt.Fprintf(out, "flintd %s\n", version)
		return nil
	}

	rawStore := strings.TrimSpace(cliOpts.storeBackend)
	if rawStore == "" {
		rawStore = strings.TrimSpace(getenv("FLINT_STORE_BACKEND"))
	}
	storeBackend, err := store.ParseBackendType(rawStore)
	if err != nil {
		return fmt.Errorf("invalid store backend: %w", err)
	}

	rawAnalytics := strings.TrimSpace(cliOpts.analyticsBackend)
	if rawAnalytics == "" {
		rawAnalytics = strings.TrimSpace(getenv("FLINT_ANALYTICS_BACKEND"))
	}
	analyticsBackend, err := store.ParseOptionalBackendType(rawAnalytics)
	if err != nil {
		return fmt.Errorf("invalid analytics backend: %w", err)
	}

	rawRefIntegrity := strings.TrimSpace(cliOpts.referentialIntegrity)
	if rawRefIntegrity == "" {
		rawRefIntegrity = strings.TrimSpace(getenv("FLINT_REFERENTIAL_INTEGRITY"))
	}
	refIntegrityMode, err := server.ParseReferentialIntegrityMode(rawRefIntegrity)
	if err != nil {
		return fmt.Errorf("invalid referential integrity mode: %w", err)
	}

	hybridOutboxInterval, err := parseHybridOutboxInterval(getenv)
	if err != nil {
		return err
	}

	var primaryStore store.Store
	var analyticalStore store.AnalyticalStore

	switch storeBackend {
	case store.BackendDoris:
		ds, cleanupDoris, err := openDorisStore(getenv, openDB)
		if err != nil {
			return err
		}
		if cleanupDoris != nil {
			defer cleanupDoris()
		}
		primaryStore = ds
		analyticalStore = ds
		logger.Info("Zero-JSON Apache Doris store initialized",
			"group_commit", string(ds.GroupCommit()),
			"database", ds.Database(),
			"tenant_isolation", string(ds.TenantIsolation()),
		)
	case store.BackendSQLite:
		ss, sqliteDB, err := openSQLiteStore(cliOpts.sqliteDSN, getenv, openDB)
		if err != nil {
			return err
		}
		if sqliteDB != nil {
			defer func() { _ = sqliteDB.Close() }()
		}
		primaryStore = ss
		analyticalStore = ss
		logger.Info("Embedded Zero-JSON SQLite WAL store initialized", "journal_mode", string(ss.JournalMode()), "dsn", ss.DSN())
	default:
		rawIsolation := strings.TrimSpace(cliOpts.tenantIsolation)
		if rawIsolation == "" {
			rawIsolation = strings.TrimSpace(getenv("FLINT_TENANT_ISOLATION"))
		}
		isolationMode, err := postgres.ParseTenantIsolationMode(rawIsolation)
		if err != nil {
			return fmt.Errorf("invalid tenant isolation mode: %w", err)
		}

		dsn := getenv("FLINT_POSTGRES_DSN")
		if dsn == "" {
			dsn = "postgres://flint:flint@localhost:5432/flint?sslmode=disable"
		}

		pgPoolCfg, err := parsePostgresPoolConfig(getenv)
		if err != nil {
			return err
		}

		db, err := openDB("postgres", dsn)
		if err != nil {
			return fmt.Errorf("open db: %w", err)
		}
		defer func() { _ = db.Close() }()
		postgres.ConfigurePool(db, pgPoolCfg)

		if err := pingDBWithTimeout(db, 15*time.Second); err != nil {
			return fmt.Errorf("ping db: %w", err)
		}

		if err := postgres.RunMigrations(context.Background(), db); err != nil {
			return fmt.Errorf("run migrations: %w", err)
		}

		storeOpts := buildStoreOptions(isolationMode, getenv)
		pgStore := postgres.New(db, storeOpts...)
		primaryStore = pgStore
		logger.Info("PostgreSQL store initialized", "tenant_isolation", string(isolationMode))

		switch analyticsBackend {
		case store.BackendDoris:
			ds, cleanupDoris, err := openDorisStore(getenv, openDB)
			if err != nil {
				return err
			}
			if cleanupDoris != nil {
				defer cleanupDoris()
			}
			analyticalStore = ds
			logger.Info("Hybrid OLTP+OLAP mode enabled: Apache Doris analytical store attached",
				"group_commit", string(ds.GroupCommit()),
				"tenant_isolation", string(ds.TenantIsolation()),
			)
		case store.BackendSQLite:
			ss, sqliteDB, err := openSQLiteStore(cliOpts.sqliteDSN, getenv, openDB)
			if err != nil {
				return err
			}
			if sqliteDB != nil {
				defer func() { _ = sqliteDB.Close() }()
			}
			analyticalStore = ss
			logger.Info("Hybrid OLTP+OLAP mode enabled: SQLite analytical store attached", "journal_mode", string(ss.JournalMode()), "dsn", ss.DSN())
		}
	}

	srv := server.New(primaryStore, logger)
	defer func() { _ = srv.Close() }()
	srv.SetReferentialIntegrity(refIntegrityMode)
	if analyticalStore != nil {
		srv.SetAnalyticalStore(analyticalStore)
		if hybridOutboxInterval > 0 {
			stopOutbox := srv.StartHybridOutboxWorker(hybridOutboxInterval)
			defer stopOutbox()
			logger.Info("Hybrid replication outbox replay worker enabled", "interval", hybridOutboxInterval.String())
		}
	}
	if err := configureTelemetry(srv, cliOpts, logger, getenv); err != nil {
		return err
	}

	// Register all supported US Core / USCDI v3 FHIR R4 resource types
	server.RegisterDefaultResourceTypes(srv)

	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_ALLOW_LOCAL_IG_PATH_INSTALL")), "true") {
		srv.SetAllowLocalIGPathInstall(true)
	}

	if igPaths, loadExamples := resolveIGConfig(cliOpts, getenv); len(igPaths) > 0 {
		igTenant := strings.TrimSpace(getenv("FLINT_IG_TENANT"))
		if igTenant == "" {
			igTenant = "default"
		}
		summaries, err := srv.LoadIGPaths(context.Background(), igPaths, server.InstallIGOptions{
			Tenant:       igTenant,
			Persist:      !store.IsNil(primaryStore),
			LoadExamples: loadExamples,
		})
		if err != nil {
			return fmt.Errorf("load ig packages: %w", err)
		}
		logger.Info("startup FHIR Implementation Guide packages loaded", "count", len(summaries), "tenant", igTenant)
	}

	if err := configureTerminologyClient(srv, cliOpts, logger, getenv); err != nil {
		return err
	}
	if err := configureExportArtifactStore(srv, cliOpts, logger, getenv); err != nil {
		return err
	}
	if cleanupMatcher, err := configurePatientMatcher(srv, cliOpts, logger, getenv); err != nil {
		return err
	} else if cleanupMatcher != nil {
		defer cleanupMatcher()
	}

	// Optional AutoMQ / Kafka CDC producer configuration
	if brokers := parseBrokers(getenv("FLINT_AUTOMQ_BROKERS")); len(brokers) > 0 {
		schemaRegistryURL := strings.TrimSpace(getenv("FLINT_SCHEMA_REGISTRY_URL"))
		cdcProducer, err := automq.NewProducer(automq.Config{
			Brokers:           brokers,
			TopicPrefix:       "fhir.",
			SchemaRegistryURL: schemaRegistryURL,
			Logger:            logger,
		})
		if err != nil {
			return fmt.Errorf("init automq cdc producer: %w", err)
		}
		defer cdcProducer.Close()
		srv.SetCDCPublisher(cdcProducer)
		logger.Info("AutoMQ CDC streaming enabled", "brokers", brokers, "schemaRegistryURL", schemaRegistryURL)
	}

	// Optional SMART on FHIR Auth & OIDC/Zitadel/TrustDoc configuration
	if err := configureAuth(srv, logger, getenv); err != nil {
		return err
	}
	if err := configureSecurityPolicy(srv, logger, getenv); err != nil {
		return err
	}

	tlsCertFile, tlsKeyFile, err := resolveTLSConfig(cliOpts, getenv)
	if err != nil {
		return err
	}

	shutdownTimeout, err := parseShutdownTimeout(getenv)
	if err != nil {
		return err
	}

	mllpSrv, err := startMLLPServerIfConfigured(srv, cliOpts, logger, getenv)
	if err != nil {
		return err
	}
	if mllpSrv != nil {
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer cancel()
			_ = mllpSrv.Shutdown(shutCtx)
		}()
	}

	addr := getenv("FLINT_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	isDefaultServe := serve == nil || reflect.ValueOf(serve).Pointer() == reflect.ValueOf(http.ListenAndServe).Pointer()
	if tlsCertFile != "" {
		logger.Info("starting flint with TLS", "addr", addr, "min_version", "1.2")
		if isDefaultServe {
			if reflect.ValueOf(serveTLSFunc).Pointer() != reflect.ValueOf(listenAndServeTLS).Pointer() {
				if err := serveTLSFunc(addr, tlsCertFile, tlsKeyFile, srv.Handler()); err != nil {
					return fmt.Errorf("tls server: %w", err)
				}
				return nil
			}
			if err := serveHTTPWithGracefulShutdown(ctx, newTLSServer(addr, srv.Handler()), tlsCertFile, tlsKeyFile, shutdownTimeout, logger); err != nil {
				return fmt.Errorf("tls server: %w", err)
			}
			return nil
		}
	} else {
		logger.Info("starting flint", "addr", addr)
		if isDefaultServe {
			if err := serveHTTPWithGracefulShutdown(ctx, newHTTPServer(addr, srv.Handler()), "", "", shutdownTimeout, logger); err != nil {
				return fmt.Errorf("server: %w", err)
			}
			return nil
		}
	}
	if err := serve(addr, srv.Handler()); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

func resolveTLSConfig(cliOpts cliOptions, getenv func(string) string) (string, string, error) {
	certFile := strings.TrimSpace(firstNonEmpty(cliOpts.tlsCertFile, getenv("FLINT_TLS_CERT_FILE")))
	keyFile := strings.TrimSpace(firstNonEmpty(cliOpts.tlsKeyFile, getenv("FLINT_TLS_KEY_FILE")))
	if certFile == "" && keyFile == "" {
		return "", "", nil
	}
	if certFile == "" || keyFile == "" {
		return "", "", fmt.Errorf("both --tls-cert-file/FLINT_TLS_CERT_FILE and --tls-key-file/FLINT_TLS_KEY_FILE must be set together")
	}
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
		return "", "", fmt.Errorf("load tls keypair: %w", err)
	}
	return certFile, keyFile, nil
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: defaultHTTPReadHeaderTimeout,
		IdleTimeout:       defaultHTTPIdleTimeout,
	}
}

func newTLSServer(addr string, handler http.Handler) *http.Server {
	srv := newHTTPServer(addr, handler)
	srv.TLSConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
	}
	return srv
}

func serveWithGracefulShutdown(ctx context.Context, httpSrv *http.Server, serveFn func() error, shutdownTimeout time.Duration, logger *slog.Logger) error {
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- serveFn()
	}()
	select {
	case err := <-errCh:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		if logger != nil {
			logger.Info("received shutdown signal, draining in-flight HTTP requests", "timeout", shutdownTimeout.String())
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		shutErr := httpSrv.Shutdown(shutCtx)
		if serveErr := <-errCh; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && shutErr == nil {
			return serveErr
		}
		return shutErr
	}
}

func serveHTTPWithGracefulShutdown(ctx context.Context, httpSrv *http.Server, tlsCertFile, tlsKeyFile string, shutdownTimeout time.Duration, logger *slog.Logger) error {
	serveFn := httpSrv.ListenAndServe
	if tlsCertFile != "" {
		serveFn = func() error {
			return httpSrv.ListenAndServeTLS(tlsCertFile, tlsKeyFile)
		}
	}
	return serveWithGracefulShutdown(ctx, httpSrv, serveFn, shutdownTimeout, logger)
}

func listenAndServeTLS(addr, certFile, keyFile string, handler http.Handler) error {
	return newTLSServer(addr, handler).ListenAndServeTLS(certFile, keyFile)
}

func startMLLPServerIfConfigured(srv *server.Server, cliOpts cliOptions, logger *slog.Logger, getenv func(string) string) (*hl7v2.MLLPServer, error) {
	mllpAddr := firstNonEmpty(cliOpts.mllpAddr, getenv("FLINT_MLLP_ADDR"))
	if mllpAddr == "" {
		return nil, nil
	}
	mllpTenant := firstNonEmpty(cliOpts.mllpTenant, getenv("FLINT_MLLP_TENANT"), "default")
	maxConns, err := parseOptionalInt(getenv("FLINT_MLLP_MAX_CONNS"), "FLINT_MLLP_MAX_CONNS")
	if err != nil {
		return nil, err
	}
	if maxConns < 0 {
		return nil, fmt.Errorf("invalid FLINT_MLLP_MAX_CONNS %d: must be >= 0", maxConns)
	}
	mllpSrv := srv.NewMLLPServerWithConfig(mllpAddr, mllpTenant, hl7v2.MLLPConfig{MaxConns: maxConns})
	if err := mllpSrv.Start(); err != nil {
		return nil, fmt.Errorf("start hl7v2 mllp listener on %q: %w", mllpAddr, err)
	}
	if logger != nil {
		logger.Info("HL7 v2 MLLP TCP ingestion listener started", "addr", mllpSrv.Addr(), "tenant", mllpTenant, "max_conns", mllpSrv.MaxConns())
	}
	return mllpSrv, nil
}
