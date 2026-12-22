package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/pkg/telemetry"
	"github.com/flint-fhir/flint/pkg/txclient"
	"github.com/flint-fhir/flint/server"
)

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
