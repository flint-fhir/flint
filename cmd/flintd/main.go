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
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"

	"github.com/flint-fhir/flint/automq"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/hl7v2"
	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/pkg/telemetry"
	"github.com/flint-fhir/flint/pkg/txclient"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/postgres"
	"github.com/flint-fhir/flint/store/sqlite"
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

func configureTelemetry(srv *server.Server, cliOpts cliOptions, logger *slog.Logger, getenv func(string) string) error {
	endpoint := firstNonEmpty(
		cliOpts.otlpEndpoint,
		getenv("FLINT_OTLP_ENDPOINT"),
		getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"),
		getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
	)
	if endpoint == "" {
		return nil
	}
	proto := firstNonEmpty(
		cliOpts.otlpProtocol,
		getenv("FLINT_OTLP_PROTOCOL"),
		getenv("OTEL_EXPORTER_OTLP_PROTOCOL"),
	)
	svcName := firstNonEmpty(
		cliOpts.otlpServiceName,
		getenv("FLINT_OTLP_SERVICE_NAME"),
		getenv("OTEL_SERVICE_NAME"),
		"flintd",
	)
	rawRatio := firstNonEmpty(
		cliOpts.otlpSampleRatio,
		getenv("FLINT_OTLP_SAMPLE_RATIO"),
		getenv("OTEL_TRACES_SAMPLER_ARG"),
	)
	ratio, err := telemetry.ParseSampleRatio(rawRatio)
	if err != nil {
		return err
	}
	rawHeaders := firstNonEmpty(
		cliOpts.otlpHeaders,
		getenv("FLINT_OTLP_HEADERS"),
		getenv("OTEL_EXPORTER_OTLP_HEADERS"),
	)
	tr, err := telemetry.NewTracer(telemetry.Config{
		Endpoint:       endpoint,
		Protocol:       proto,
		ServiceName:    svcName,
		ServiceVersion: version,
		Headers:        telemetry.ParseHeaders(rawHeaders),
		SampleRatio:    ratio,
	})
	if err != nil {
		return fmt.Errorf("init opentelemetry tracer: %w", err)
	}
	srv.SetTracer(tr)
	logger.Info("OpenTelemetry OTLP/HTTP distributed tracing enabled", "endpoint", tr.Endpoint(), "protocol", tr.Protocol(), "service_name", svcName)
	return nil
}

func configurePatientMatcher(srv *server.Server, cliOpts cliOptions, logger *slog.Logger, getenv func(string) string) (func(), error) {
	rawMode := firstNonEmpty(cliOpts.matcherMode, getenv("FLINT_PATIENT_MATCHER_MODE"))
	mode, err := mpi.ParseMode(rawMode)
	if err != nil {
		return nil, err
	}
	tokenSource, err := buildPatientMatcherTokenSource(getenv)
	if err != nil {
		return nil, err
	}
	tenantOrgMap, err := parseOptionalTenantOrgMap(getenv("FLINT_PATIENT_MATCHER_TENANT_ORG_MAP"))
	if err != nil {
		return nil, err
	}
	endpoint := firstNonEmpty(cliOpts.matcherEndpoint, getenv("FLINT_PATIENT_MATCHER_ENDPOINT"))
	if mode == mpi.ModeBuiltin {
		if endpoint == "" {
			return nil, nil
		}
		mode = mpi.ModeConnect
	}
	timeout, err := parseOptionalDuration(firstNonEmpty(cliOpts.matcherTimeout, getenv("FLINT_PATIENT_MATCHER_TIMEOUT")), "FLINT_PATIENT_MATCHER_TIMEOUT")
	if err != nil {
		return nil, err
	}
	failOpen, err := parseOptionalBool(firstNonEmpty(cliOpts.matcherFailOpen, getenv("FLINT_PATIENT_MATCHER_FAIL_OPEN")), "FLINT_PATIENT_MATCHER_FAIL_OPEN")
	if err != nil {
		return nil, err
	}
	insecureGRPC, err := parseOptionalBool(firstNonEmpty(cliOpts.matcherInsecureGRPC, getenv("FLINT_PATIENT_MATCHER_INSECURE_GRPC")), "FLINT_PATIENT_MATCHER_INSECURE_GRPC")
	if err != nil {
		return nil, err
	}
	authHeader := firstNonEmpty(cliOpts.matcherAuthHeader, getenv("FLINT_PATIENT_MATCHER_AUTH_HEADER"))

	rm, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:         mode,
		Endpoint:     endpoint,
		Timeout:      timeout,
		AuthHeader:   authHeader,
		TokenSource:  tokenSource,
		TenantOrgMap: tenantOrgMap,
		FailOpen:     failOpen,
		InsecureGRPC: insecureGRPC,
	})
	if err != nil {
		return nil, fmt.Errorf("init remote patient matcher: %w", err)
	}
	srv.SetPatientMatcher(server.NewRemotePatientMatcherAdapter(srv, rm, server.NewBuiltinPatientMatcher(srv)))
	if logger != nil {
		logger.Info("External Patient/$match delegation configured",
			"mode", string(mode),
			"endpoint", endpoint,
			"fail_open", failOpen,
			"token_source", tokenSource != nil,
		)
	}
	return func() { _ = rm.Close() }, nil
}

func configureExportArtifactStore(srv *server.Server, cliOpts cliOptions, logger *slog.Logger, getenv func(string) string) error {
	dir := firstNonEmpty(cliOpts.exportArtifactDir, getenv("FLINT_EXPORT_ARTIFACT_DIR"))
	if dir == "" {
		return nil
	}
	as, err := server.NewFileExportArtifactStore(dir)
	if err != nil {
		return fmt.Errorf("init export artifact store: %w", err)
	}
	srv.SetExportArtifactStore(as)
	if logger != nil {
		logger.Info("Streaming Bulk $export file artifact store enabled", "dir", dir)
	}
	return nil
}

func buildPatientMatcherTokenSource(getenv func(string) string) (mpi.TenantTokenSource, error) {
	issuer := firstNonEmpty(getenv("FLINT_PATIENT_MATCHER_TOKEN_ISSUER"), getenv("PLATFORM_TENANT_TOKEN_ISSUER"))
	audience := firstNonEmpty(getenv("FLINT_PATIENT_MATCHER_TOKEN_AUDIENCE"), getenv("PLATFORM_TENANT_TOKEN_AUDIENCE"))
	keyJSON := firstNonEmpty(getenv("FLINT_PATIENT_MATCHER_TOKEN_KEY"), getenv("PLATFORM_TENANT_TOKEN_KEY"))
	if issuer == "" && audience == "" && keyJSON == "" {
		return nil, nil
	}
	var missing []string
	if issuer == "" {
		missing = append(missing, "PLATFORM_TENANT_TOKEN_ISSUER / FLINT_PATIENT_MATCHER_TOKEN_ISSUER")
	}
	if audience == "" {
		missing = append(missing, "PLATFORM_TENANT_TOKEN_AUDIENCE / FLINT_PATIENT_MATCHER_TOKEN_AUDIENCE")
	}
	if keyJSON == "" {
		missing = append(missing, "PLATFORM_TENANT_TOKEN_KEY / FLINT_PATIENT_MATCHER_TOKEN_KEY")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("incomplete patient matcher token configuration: missing %s", strings.Join(missing, ", "))
	}
	ts, err := mpi.NewZitadelTokenSource(mpi.ZitadelTokenSourceConfig{
		Issuer:   issuer,
		Audience: audience,
		KeyJSON:  keyJSON,
	})
	if err != nil {
		return nil, fmt.Errorf("init patient matcher token source: %w", err)
	}
	return ts, nil
}

func parseOptionalTenantOrgMap(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return nil, fmt.Errorf("invalid FLINT_PATIENT_MATCHER_TENANT_ORG_MAP: %w", err)
	}
	out := make(map[string]string, len(parsed))
	for k, v := range parsed {
		tk := strings.TrimSpace(k)
		tv := strings.TrimSpace(v)
		if tk == "" || tv == "" {
			return nil, fmt.Errorf("invalid FLINT_PATIENT_MATCHER_TENANT_ORG_MAP: entries must have non-empty key and org_id")
		}
		out[tk] = tv
	}
	return out, nil
}

func configureTerminologyClient(srv *server.Server, cliOpts cliOptions, logger *slog.Logger, getenv func(string) string) error {
	rawBaseURL := strings.TrimSpace(cliOpts.txServerURL)
	if rawBaseURL == "" {
		rawBaseURL = strings.TrimSpace(getenv("FLINT_TX_SERVER_URL"))
	}
	if rawBaseURL == "" {
		return nil
	}

	var timeout time.Duration
	rawTimeout := strings.TrimSpace(cliOpts.txTimeout)
	if rawTimeout == "" {
		rawTimeout = strings.TrimSpace(getenv("FLINT_TX_TIMEOUT"))
	}
	if rawTimeout != "" {
		d, err := time.ParseDuration(rawTimeout)
		if err != nil {
			return fmt.Errorf("invalid terminology timeout %q: %w", rawTimeout, err)
		}
		timeout = d
	}

	var cacheTTL time.Duration
	rawTTL := strings.TrimSpace(cliOpts.txCacheTTL)
	if rawTTL == "" {
		rawTTL = strings.TrimSpace(getenv("FLINT_TX_CACHE_TTL"))
	}
	if rawTTL != "" {
		d, err := time.ParseDuration(rawTTL)
		if err != nil {
			return fmt.Errorf("invalid terminology cache TTL %q: %w", rawTTL, err)
		}
		cacheTTL = d
	}

	maxEntries := cliOpts.txCacheMaxEntries
	if maxEntries == 0 {
		if rawMax := strings.TrimSpace(getenv("FLINT_TX_CACHE_MAX_ENTRIES")); rawMax != "" {
			n, err := strconv.Atoi(rawMax)
			if err != nil {
				return fmt.Errorf("invalid terminology cache max entries %q: %w", rawMax, err)
			}
			maxEntries = n
		}
	}

	authHeader := strings.TrimSpace(cliOpts.txAuthHeader)
	if authHeader == "" {
		authHeader = strings.TrimSpace(getenv("FLINT_TX_AUTH_HEADER"))
	}

	var failOpen *bool
	rawFailOpen := strings.TrimSpace(cliOpts.txFailOpen)
	if rawFailOpen == "" {
		rawFailOpen = strings.TrimSpace(getenv("FLINT_TX_FAIL_OPEN"))
	}
	if rawFailOpen != "" {
		b, err := strconv.ParseBool(rawFailOpen)
		if err != nil {
			return fmt.Errorf("invalid terminology fail-open %q: %w", rawFailOpen, err)
		}
		failOpen = txclient.BoolPtr(b)
	}

	cli, err := txclient.New(txclient.Config{
		BaseURL:         rawBaseURL,
		Timeout:         timeout,
		CacheTTL:        cacheTTL,
		CacheMaxEntries: maxEntries,
		AuthHeader:      authHeader,
		FailOpen:        failOpen,
	})
	if err != nil {
		return fmt.Errorf("init federated terminology client: %w", err)
	}
	srv.SetTerminologyClient(cli)
	logger.Info("federated FHIR R4 terminology client enabled", "base_url", cli.BaseURL(), "timeout", cli.Timeout().String(), "fail_open", cli.FailOpen())
	return nil
}

func buildStoreOptions(isolationMode postgres.TenantIsolationMode, getenv func(string) string) []postgres.Option {
	storeOpts := []postgres.Option{
		postgres.WithTenantIsolation(isolationMode),
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_TENANT_ROLE_SWITCH")), "true") {
		storeOpts = append(storeOpts, postgres.WithTenantRoleSwitch(true))
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_TENANT_AUTO_PROVISION")), "false") {
		storeOpts = append(storeOpts, postgres.WithAutoProvision(false))
	}
	return storeOpts
}

func configureCDSHooksAuth(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	if rawReq := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_REQUIRE_JWT")); rawReq != "" {
		req, err := strconv.ParseBool(rawReq)
		if err != nil {
			return fmt.Errorf("invalid FLINT_CDS_HOOKS_REQUIRE_JWT %q: %w", rawReq, err)
		}
		srv.SetCDSHooksRequireJWT(req)
		if req {
			logger.Info("CDS Hooks 2.0 strict RFC 7515 Client JWS enforcement enabled")
		}
	}

	if rawAllow := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_JKU_ALLOWLIST")); rawAllow != "" {
		var prefixes []string
		for part := range strings.SplitSeq(rawAllow, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				prefixes = append(prefixes, trimmed)
			}
		}
		if len(prefixes) > 0 {
			srv.SetCDSHooksAllowedJKUPrefixes(prefixes)
			logger.Info("CDS Hooks 2.0 JKU allowlist configured", "count", len(prefixes))
		}
	}

	if rawJWKS := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_JWKS_JSON")); rawJWKS != "" {
		var single struct {
			Issuer string     `json:"issuer"`
			Keys   []auth.JWK `json:"keys"`
		}
		if err := json.Unmarshal([]byte(rawJWKS), &single); err == nil && strings.TrimSpace(single.Issuer) != "" && len(single.Keys) > 0 {
			srv.RegisterCDSClientJWKS(single.Issuer, auth.JWKSet{Keys: single.Keys})
			logger.Info("CDS Hooks 2.0 static client JWKS registered", "issuer", single.Issuer)
			return nil
		}

		var multi map[string]auth.JWKSet
		if err := json.Unmarshal([]byte(rawJWKS), &multi); err != nil {
			return fmt.Errorf("invalid FLINT_CDS_HOOKS_JWKS_JSON: %w", err)
		}
		for iss, set := range multi {
			if strings.TrimSpace(iss) == "" || len(set.Keys) == 0 {
				return fmt.Errorf("invalid FLINT_CDS_HOOKS_JWKS_JSON entry for issuer %q: non-empty issuer and keys required", iss)
			}
			srv.RegisterCDSClientJWKS(iss, set)
		}
		logger.Info("CDS Hooks 2.0 static client JWKS map registered", "issuers", len(multi))
	}
	return nil
}

func configureAuth(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	if err := configureCDSHooksAuth(srv, logger, getenv); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_SMART_REQUIRE_CLIENT_JWK")), "true") {
		srv.SetRequireRegisteredClientJWK(true)
	}
	requirePKCE, err := parseOptionalBool(getenv("FLINT_SMART_REQUIRE_PKCE"), "FLINT_SMART_REQUIRE_PKCE")
	if err != nil {
		return err
	}
	if requirePKCE {
		srv.SetRequirePKCE(true)
	}

	roleToScopes, err := auth.ParseRoleToScopesMap(getenv("FLINT_OIDC_ROLE_TO_SCOPES"))
	if err != nil {
		return fmt.Errorf("invalid FLINT_OIDC_ROLE_TO_SCOPES: %w", err)
	}
	signingAlgs := splitCommaTrimmed(getenv("FLINT_OIDC_SIGNING_ALGS"))
	jwksURL := strings.TrimSpace(getenv("FLINT_OIDC_JWKS_URL"))

	if trustFile := firstNonEmpty(strings.TrimSpace(getenv("FLINT_IDENTITY_TRUST_FILE")), strings.TrimSpace(getenv("PLATFORM_IDENTITY_TRUST_FILE"))); trustFile != "" {
		doc, err := auth.LoadTrustDocFile(trustFile)
		if err != nil {
			return fmt.Errorf("load identity trust file: %w", err)
		}
		var principals []auth.TrustPrincipal
		if rawPrincipals := strings.TrimSpace(getenv("FLINT_TRUST_PRINCIPALS_JSON")); rawPrincipals != "" {
			if err := json.Unmarshal([]byte(rawPrincipals), &principals); err != nil {
				return fmt.Errorf("invalid FLINT_TRUST_PRINCIPALS_JSON: %w", err)
			}
		}
		allowHTTPJWKS, err := parseOptionalBool(getenv("FLINT_TRUST_ALLOW_HTTP_JWKS"), "FLINT_TRUST_ALLOW_HTTP_JWKS")
		if err != nil {
			return err
		}
		val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
			Document:               doc,
			Principals:             principals,
			RoleToScopes:           roleToScopes,
			AllowPlaintextHTTPJWKS: allowHTTPJWKS,
		})
		if err != nil {
			return fmt.Errorf("init trust doc validator: %w", err)
		}
		srv.SetTokenValidator(val)
		if logger != nil {
			logger.Info("Multi-issuer trust document auth enabled", "issuers", len(doc.Issuers), "principals", len(principals))
		}
		authURL := getenv("FLINT_SMART_AUTH_URL")
		tokenURL := getenv("FLINT_SMART_TOKEN_URL")
		smartIssuer := firstNonEmpty(strings.TrimSpace(getenv("FLINT_OIDC_ISSUER")), doc.Issuers[0].Issuer)
		if authURL != "" && tokenURL != "" {
			srv.SetSMARTConfig(server.SMARTConfig{
				Issuer:                smartIssuer,
				AuthorizationEndpoint: authURL,
				TokenEndpoint:         tokenURL,
			})
		}
		return nil
	}

	oidcIssuer := strings.TrimSpace(getenv("FLINT_OIDC_ISSUER"))
	if oidcIssuer == "" {
		if strings.EqualFold(strings.TrimSpace(getenv("FLINT_SMART_ENFORCE_DEV_AUTH")), "true") {
			srv.EnableDevTokenEnforcement()
			logger.Info("Built-in SMART v2 OAuth2 bearer enforcement enabled")
		}
		return nil
	}
	oidcAudience := getenv("FLINT_OIDC_AUDIENCE")
	idpProvider := getenv("FLINT_AUTH_PROVIDER") // "zitadel" or "oidc"

	var validator auth.TokenValidator
	if idpProvider == "zitadel" {
		zitadelVal, err := auth.NewZitadelValidator(auth.ZitadelConfig{
			OIDCConfig: auth.OIDCConfig{
				Issuer:            oidcIssuer,
				Audience:          oidcAudience,
				JWKSURL:           jwksURL,
				SigningAlgorithms: signingAlgs,
			},
			RoleToScopes:        roleToScopes,
			TenantFromOrgDomain: getenv("FLINT_ZITADEL_TENANT_FROM_DOMAIN") == "true",
		})
		if err != nil {
			return fmt.Errorf("init zitadel validator: %w", err)
		}
		validator = zitadelVal
		logger.Info("SMART on FHIR auth enabled (provider: zitadel)", "issuer", oidcIssuer)
	} else {
		oidcVal, err := auth.NewOIDCValidator(auth.OIDCConfig{
			Issuer:            oidcIssuer,
			Audience:          oidcAudience,
			JWKSURL:           jwksURL,
			SigningAlgorithms: signingAlgs,
		})
		if err != nil {
			return fmt.Errorf("init oidc validator: %w", err)
		}
		validator = oidcVal
		logger.Info("SMART on FHIR auth enabled (provider: oidc)", "issuer", oidcIssuer)
	}

	srv.SetTokenValidator(validator)

	authURL := getenv("FLINT_SMART_AUTH_URL")
	tokenURL := getenv("FLINT_SMART_TOKEN_URL")
	if authURL != "" && tokenURL != "" {
		srv.SetSMARTConfig(server.SMARTConfig{
			Issuer:                oidcIssuer,
			AuthorizationEndpoint: authURL,
			TokenEndpoint:         tokenURL,
		})
	}
	return nil
}

func configureSecurityPolicy(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	requireAuth, err := parseOptionalBool(getenv("FLINT_REQUIRE_AUTH"), "FLINT_REQUIRE_AUTH")
	if err != nil {
		return err
	}
	requireTenantClaim, err := parseOptionalBool(getenv("FLINT_REQUIRE_TENANT_CLAIM"), "FLINT_REQUIRE_TENANT_CLAIM")
	if err != nil {
		return err
	}
	disableUnauth, err := parseOptionalBool(getenv("FLINT_DISABLE_UNAUTH_ENDPOINTS"), "FLINT_DISABLE_UNAUTH_ENDPOINTS")
	if err != nil {
		return err
	}
	requireTenantHeader, err := parseOptionalBool(getenv("FLINT_REQUIRE_TENANT_HEADER"), "FLINT_REQUIRE_TENANT_HEADER")
	if err != nil {
		return err
	}
	lockRefIntegrity, err := parseOptionalBool(getenv("FLINT_LOCK_REFERENTIAL_INTEGRITY"), "FLINT_LOCK_REFERENTIAL_INTEGRITY")
	if err != nil {
		return err
	}
	localRefsOnly, err := parseOptionalBool(getenv("FLINT_LOCAL_REFERENCES_ONLY"), "FLINT_LOCAL_REFERENCES_ONLY")
	if err != nil {
		return err
	}
	maxBundleBytes, err := parseOptionalInt64(getenv("FLINT_MAX_BUNDLE_BYTES"), "FLINT_MAX_BUNDLE_BYTES")
	if err != nil {
		return err
	}
	maxBundleEntries, err := parseOptionalInt(getenv("FLINT_MAX_BUNDLE_ENTRIES"), "FLINT_MAX_BUNDLE_ENTRIES")
	if err != nil {
		return err
	}
	rateRPS, err := parseOptionalFloat(getenv("FLINT_RATE_LIMIT_RPS"), "FLINT_RATE_LIMIT_RPS")
	if err != nil {
		return err
	}
	rateBurst, err := parseOptionalInt(getenv("FLINT_RATE_LIMIT_BURST"), "FLINT_RATE_LIMIT_BURST")
	if err != nil {
		return err
	}
	idemTTL, err := parseOptionalDuration(getenv("FLINT_IDEMPOTENCY_TTL"), "FLINT_IDEMPOTENCY_TTL")
	if err != nil {
		return err
	}
	disallowPrivateWebhooks, err := parseOptionalBool(getenv("FLINT_DISALLOW_PRIVATE_WEBHOOKS"), "FLINT_DISALLOW_PRIVATE_WEBHOOKS")
	if err != nil {
		return err
	}
	maxWSConns, err := parseOptionalInt(getenv("FLINT_MAX_WS_CONNS"), "FLINT_MAX_WS_CONNS")
	if err != nil {
		return err
	}
	if maxWSConns < 0 {
		return fmt.Errorf("invalid FLINT_MAX_WS_CONNS %d: must be >= 0", maxWSConns)
	}
	requireCanonicalAPID, err := parseOptionalBool(getenv("FLINT_REQUIRE_CANONICAL_APID"), "FLINT_REQUIRE_CANONICAL_APID")
	if err != nil {
		return err
	}

	policy := server.SecurityPolicy{
		RequireAuth:                     requireAuth,
		RequireTenantClaim:              requireTenantClaim,
		DisableUnauthenticatedEndpoints: disableUnauth,
		AllowedOrigins:                  splitCommaTrimmed(getenv("FLINT_ALLOWED_ORIGINS")),
		TenantHeaderName:                strings.TrimSpace(getenv("FLINT_TENANT_HEADER")),
		RequireTenantHeader:             requireTenantHeader,
		LockReferentialIntegrity:        lockRefIntegrity,
		EnforceLocalReferencesOnly:      localRefsOnly,
		MaxBundleBytes:                  maxBundleBytes,
		MaxBundleEntries:                maxBundleEntries,
		DeniedResourceTypes:             splitCommaTrimmed(getenv("FLINT_DENIED_RESOURCE_TYPES")),
		RateLimitPerSecond:              rateRPS,
		RateLimitBurst:                  rateBurst,
		IdempotencyTTL:                  idemTTL,
		RequireCanonicalAPID:            requireCanonicalAPID,
		TrustedIngestionRoles:           splitCommaTrimmed(getenv("FLINT_TRUSTED_INGESTION_ROLES")),
		AzraOwnedWritableTypes:          splitCommaTrimmed(getenv("FLINT_AZRA_OWNED_WRITABLE_TYPES")),
	}
	srv.SetSecurityPolicy(policy)
	if disallowPrivateWebhooks {
		srv.SetDisallowPrivateWebhooks(true)
	}
	if maxWSConns > 0 {
		srv.SetMaxWebSocketConns(maxWSConns)
	}
	if err := srv.ValidateSecurityPolicy(); err != nil {
		return err
	}
	if logger != nil && (policy.RequireAuth || policy.EnforceLocalReferencesOnly || policy.LockReferentialIntegrity || policy.RateLimitPerSecond > 0 || disallowPrivateWebhooks || maxWSConns > 0 || policy.RequireCanonicalAPID) {
		logger.Info("Security policy hardened",
			"require_auth", policy.RequireAuth,
			"require_tenant_claim", policy.RequireTenantClaim,
			"local_references_only", policy.EnforceLocalReferencesOnly,
			"lock_referential_integrity", policy.LockReferentialIntegrity,
			"rate_limit_rps", policy.RateLimitPerSecond,
			"disallow_private_webhooks", disallowPrivateWebhooks,
			"max_ws_conns", srv.MaxWebSocketConns(),
			"require_canonical_apid", policy.RequireCanonicalAPID,
		)
	}
	return nil
}

func splitCommaTrimmed(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseOptionalBool(raw, name string) (bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false, nil
	}
	v, err := strconv.ParseBool(trimmed)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalInt(raw, name string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalInt64(raw, name string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalFloat(raw, name string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalDuration(raw, name string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseShutdownTimeout(getenv func(string) string) (time.Duration, error) {
	d, err := parseOptionalDuration(getenv("FLINT_SHUTDOWN_TIMEOUT"), "FLINT_SHUTDOWN_TIMEOUT")
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid FLINT_SHUTDOWN_TIMEOUT %v: must be >= 0", d)
	}
	if d == 0 {
		return defaultShutdownTimeout, nil
	}
	return d, nil
}

func parsePostgresPoolConfig(getenv func(string) string) (postgres.PoolConfig, error) {
	return postgres.ParsePoolConfigFromEnv(getenv)
}

func openDorisStore(getenv func(string) string, openDB func(driverName, dsn string) (*sql.DB, error)) (*doris.Store, func(), error) {
	groupCommit, err := doris.ParseGroupCommitMode(getenv("FLINT_DORIS_GROUP_COMMIT"))
	if err != nil {
		return nil, nil, err
	}
	rawIsolation := strings.TrimSpace(getenv("FLINT_DORIS_TENANT_ISOLATION"))
	if rawIsolation == "" {
		rawIsolation = strings.TrimSpace(getenv("FLINT_TENANT_ISOLATION"))
	}
	isolation, err := doris.ParseTenantIsolationMode(rawIsolation)
	if err != nil {
		return nil, nil, err
	}
	autoProvision := isolation == doris.TenantIsolationDatabase
	if rawAuto := strings.TrimSpace(getenv("FLINT_DORIS_AUTO_PROVISION")); rawAuto != "" {
		autoProvision, err = parseOptionalBool(rawAuto, "FLINT_DORIS_AUTO_PROVISION")
		if err != nil {
			return nil, nil, err
		}
	}
	repNum := 1
	if rawRep := strings.TrimSpace(getenv("FLINT_DORIS_REPLICATION_NUM")); rawRep != "" {
		repNum, err = parseOptionalInt(rawRep, "FLINT_DORIS_REPLICATION_NUM")
		if err != nil {
			return nil, nil, err
		}
		if repNum < 1 {
			return nil, nil, fmt.Errorf("invalid FLINT_DORIS_REPLICATION_NUM %q: must be >= 1", rawRep)
		}
	}
	tenantBuckets := doris.DefaultTenantBuckets
	if rawBuckets := strings.TrimSpace(getenv("FLINT_DORIS_TENANT_BUCKETS")); rawBuckets != "" {
		tenantBuckets, err = parseOptionalInt(rawBuckets, "FLINT_DORIS_TENANT_BUCKETS")
		if err != nil {
			return nil, nil, err
		}
		if tenantBuckets < 1 {
			return nil, nil, fmt.Errorf("invalid FLINT_DORIS_TENANT_BUCKETS %q: must be >= 1", rawBuckets)
		}
	}
	colocateGroup := strings.TrimSpace(getenv("FLINT_DORIS_COLOCATE_GROUP"))
	if colocateGroup == "" {
		colocateGroup = doris.DefaultColocateGroup
	}
	storageVault := strings.TrimSpace(getenv("FLINT_DORIS_STORAGE_VAULT"))
	groupCommitIntervalMs, err := parseOptionalInt(getenv("FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS"), "FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS")
	if err != nil {
		return nil, nil, err
	}
	if groupCommitIntervalMs < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS %d: must be >= 0", groupCommitIntervalMs)
	}
	requireNonRoot, err := parseOptionalBool(getenv("FLINT_DORIS_REQUIRE_NON_ROOT"), "FLINT_DORIS_REQUIRE_NON_ROOT")
	if err != nil {
		return nil, nil, err
	}
	execMemLimit, err := parseOptionalInt64(getenv("FLINT_DORIS_EXEC_MEM_LIMIT"), "FLINT_DORIS_EXEC_MEM_LIMIT")
	if err != nil {
		return nil, nil, err
	}
	cpuThreads, err := parseOptionalInt(getenv("FLINT_DORIS_CPU_THREADS"), "FLINT_DORIS_CPU_THREADS")
	if err != nil {
		return nil, nil, err
	}
	queryTimeout, err := parseOptionalInt(getenv("FLINT_DORIS_QUERY_TIMEOUT"), "FLINT_DORIS_QUERY_TIMEOUT")
	if err != nil {
		return nil, nil, err
	}
	limits := doris.ResourceLimits{
		WorkloadGroup:   strings.TrimSpace(getenv("FLINT_DORIS_WORKLOAD_GROUP")),
		ComputeGroup:    strings.TrimSpace(getenv("FLINT_DORIS_COMPUTE_GROUP")),
		ExecMemLimit:    execMemLimit,
		CPUThreads:      cpuThreads,
		QueryTimeoutSec: queryTimeout,
	}
	if err := limits.Validate(); err != nil {
		return nil, nil, err
	}

	auditBufferEnabled := false
	hasAuditBufferEnv := false
	if rawAuditBuf := strings.TrimSpace(getenv("FLINT_DORIS_AUDIT_BUFFER")); rawAuditBuf != "" {
		hasAuditBufferEnv = true
		auditBufferEnabled, err = parseOptionalBool(rawAuditBuf, "FLINT_DORIS_AUDIT_BUFFER")
		if err != nil {
			return nil, nil, err
		}
	}
	auditFlushInterval, err := parseOptionalDuration(getenv("FLINT_DORIS_AUDIT_FLUSH_INTERVAL"), "FLINT_DORIS_AUDIT_FLUSH_INTERVAL")
	if err != nil {
		return nil, nil, err
	}
	if auditFlushInterval < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_FLUSH_INTERVAL %v: must be >= 0", auditFlushInterval)
	}
	auditBatchSize, err := parseOptionalInt(getenv("FLINT_DORIS_AUDIT_BATCH_SIZE"), "FLINT_DORIS_AUDIT_BATCH_SIZE")
	if err != nil {
		return nil, nil, err
	}
	if auditBatchSize < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_BATCH_SIZE %d: must be >= 0", auditBatchSize)
	}
	auditQueueSize, err := parseOptionalInt(getenv("FLINT_DORIS_AUDIT_QUEUE_SIZE"), "FLINT_DORIS_AUDIT_QUEUE_SIZE")
	if err != nil {
		return nil, nil, err
	}
	if auditQueueSize < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_QUEUE_SIZE %d: must be >= 0", auditQueueSize)
	}

	streamLoadAddr := strings.TrimSpace(getenv("FLINT_DORIS_HTTP_ADDR"))
	streamLoadTimeout, err := parseOptionalDuration(getenv("FLINT_DORIS_STREAM_LOAD_TIMEOUT"), "FLINT_DORIS_STREAM_LOAD_TIMEOUT")
	if err != nil {
		return nil, nil, err
	}
	if streamLoadTimeout < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_STREAM_LOAD_TIMEOUT %v: must be >= 0", streamLoadTimeout)
	}
	streamLoadBatchThreshold, err := parseOptionalInt(getenv("FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD"), "FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD")
	if err != nil {
		return nil, nil, err
	}
	if streamLoadBatchThreshold < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD %d: must be >= 0", streamLoadBatchThreshold)
	}
	streamLoadCfg := doris.StreamLoadConfig{
		HTTPAddr:       streamLoadAddr,
		Timeout:        streamLoadTimeout,
		BatchThreshold: streamLoadBatchThreshold,
	}
	if err := doris.ValidateStreamLoadConfig(streamLoadCfg); err != nil {
		return nil, nil, err
	}

	dbName := strings.TrimSpace(getenv("FLINT_DORIS_DATABASE"))
	var (
		dorisDB                *sql.DB
		lockDB                 *sql.DB
		ds                     *doris.Store
		sessionGroupConfigured bool
	)
	closeDBs := func() {
		if ds != nil {
			_ = ds.Close()
		}
		if lockDB != nil {
			_ = lockDB.Close()
		}
		if dorisDB != nil {
			_ = dorisDB.Close()
		}
	}

	dorisDSN := strings.TrimSpace(getenv("FLINT_DORIS_DSN"))
	if dorisDSN != "" {
		normalizedDSN, err := doris.NormalizeDSN(dorisDSN, doris.DSNOptions{
			DefaultDatabase:              dbName,
			GroupCommit:                  groupCommit,
			RequireNonRoot:               requireNonRoot,
			EnableUniqueKeyPartialUpdate: true,
		})
		if err != nil {
			return nil, nil, err
		}
		dorisDB, err = openDB("mysql", normalizedDSN)
		if err != nil {
			return nil, nil, fmt.Errorf("open doris db: %w", err)
		}
		doris.ConfigurePool(dorisDB, 0, 0, 0, 0)
		if err := pingDBWithTimeout(dorisDB, 15*time.Second); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ping doris db: %w", err)
		}
		if err := doris.RunMigrationsWithOptions(context.Background(), dorisDB, doris.MigrationOptions{
			Database:              dbName,
			TenantIsolation:       isolation,
			ReplicationNum:        repNum,
			TenantBuckets:         tenantBuckets,
			ColocateGroup:         colocateGroup,
			StorageVaultName:      storageVault,
			GroupCommitIntervalMs: groupCommitIntervalMs,
		}); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("run doris migrations: %w", err)
		}
		sessionGroupConfigured = true
	}

	if !hasAuditBufferEnv {
		auditBufferEnabled = dorisDB != nil
	}

	opts := []doris.Option{
		doris.WithGroupCommit(groupCommit),
		doris.WithDatabase(dbName),
		doris.WithTenantIsolation(isolation),
		doris.WithAutoProvision(autoProvision),
		doris.WithReplicationNum(repNum),
		doris.WithTenantBuckets(tenantBuckets),
		doris.WithColocateGroup(colocateGroup),
		doris.WithStorageVaultName(storageVault),
		doris.WithGroupCommitIntervalMs(groupCommitIntervalMs),
		doris.WithResourceLimits(limits),
		doris.WithSessionGroupCommitConfigured(sessionGroupConfigured),
		doris.WithAuditBuffer(doris.AuditBufferConfig{
			Enabled:       auditBufferEnabled,
			FlushInterval: auditFlushInterval,
			MaxBatchSize:  auditBatchSize,
			MaxQueueSize:  auditQueueSize,
		}),
	}
	if streamLoadAddr != "" {
		if dorisDSN != "" {
			slUser, slPass, err := doris.ParseDSNCredentials(dorisDSN)
			if err != nil {
				closeDBs()
				return nil, nil, err
			}
			streamLoadCfg.User = slUser
			streamLoadCfg.Password = slPass
		}
		opts = append(opts, doris.WithStreamLoad(streamLoadCfg))
	}

	if lockPGDSN := strings.TrimSpace(getenv("FLINT_DORIS_LOCK_POSTGRES_DSN")); lockPGDSN != "" {
		pgPoolCfg, err := parsePostgresPoolConfig(getenv)
		if err != nil {
			closeDBs()
			return nil, nil, err
		}
		lockDB, err = openDB("postgres", lockPGDSN)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("open doris lock postgres db: %w", err)
		}
		postgres.ConfigurePool(lockDB, pgPoolCfg)
		if err := pingDBWithTimeout(lockDB, 15*time.Second); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ping doris lock postgres db: %w", err)
		}
		locker, err := doris.NewPostgresRowLocker(lockDB)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("create doris row locker: %w", err)
		}
		if err := locker.EnsureTable(context.Background()); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ensure doris row lock table: %w", err)
		}
		pgState, err := doris.NewPostgresClusterStateBackend(lockDB)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("create doris postgres cluster state backend: %w", err)
		}
		if err := pgState.EnsureTable(context.Background()); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ensure doris postgres cluster state table: %w", err)
		}
		opts = append(opts, doris.WithRowLocker(locker), doris.WithClusterStateBackend(pgState))
	}

	ds = doris.New(dorisDB, opts...)
	return ds, closeDBs, nil
}

func pingDBWithTimeout(db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return db.PingContext(ctx)
}

func openSQLiteStore(cliDSN string, getenv func(string) string, openDB func(driverName, dsn string) (*sql.DB, error)) (*sqlite.Store, *sql.DB, error) {
	journalMode, err := sqlite.ParseJournalMode(getenv("FLINT_SQLITE_JOURNAL_MODE"))
	if err != nil {
		return nil, nil, err
	}
	sqliteDSN := strings.TrimSpace(cliDSN)
	if sqliteDSN == "" {
		sqliteDSN = strings.TrimSpace(getenv("FLINT_SQLITE_DSN"))
	}
	var sqliteDB *sql.DB
	if sqliteDSN != "" && sqliteDSN != ":memory:" {
		sqliteDB, err = openDB("sqlite", sqliteDSN)
		if err != nil {
			return nil, nil, fmt.Errorf("open sqlite db: %w", err)
		}
		sqliteDB.SetMaxOpenConns(1)
		if err := pingDBWithTimeout(sqliteDB, 15*time.Second); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("ping sqlite db: %w", err)
		}
		if err := sqlite.RunMigrations(context.Background(), sqliteDB, journalMode); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("run sqlite migrations: %w", err)
		}
	}
	ss := sqlite.New(
		sqliteDB,
		sqlite.WithJournalMode(journalMode),
		sqlite.WithDSN(sqliteDSN),
	)
	if sqliteDB != nil {
		if err := ss.LoadFromDB(context.Background()); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("load sqlite state from db: %w", err)
		}
	}
	return ss, sqliteDB, nil
}

func parseHybridOutboxInterval(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv("FLINT_HYBRID_OUTBOX_INTERVAL"))
	if raw == "" {
		return 5 * time.Second, nil
	}
	switch strings.ToLower(raw) {
	case "0", "off", "false", "disabled":
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid FLINT_HYBRID_OUTBOX_INTERVAL %q: must be a non-negative duration (e.g. 5s) or 0/off to disable", raw)
	}
	if d == 0 {
		return 0, nil
	}
	return d, nil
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
