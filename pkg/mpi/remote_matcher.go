// Package mpi provides remote Master Patient Index (MPI) delegation clients
// for FHIR R4 Patient/$match over ConnectRPC and gRPC.
package mpi

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/telemetry"
)

const (
	// ConnectMatchProcedurePath is the ConnectRPC / gRPC HTTP/2 procedure path for MatchPatients.
	ConnectMatchProcedurePath = "/flint.mpi.v1.PatientMatcherService/MatchPatients"

	// DefaultTimeout is the per-request timeout applied when Config.Timeout <= 0.
	DefaultTimeout = 3 * time.Second

	maxMPIResponseBytes = 4 * 1024 * 1024
)

// Mode selects the Patient/$match transport implementation.
type Mode string

const (
	ModeBuiltin Mode = "builtin"
	ModeConnect Mode = "connect"
	ModeGRPC    Mode = "grpc"
)

// ParseMode parses a Patient/$match matcher mode string.
func ParseMode(raw string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "builtin", "local":
		return ModeBuiltin, nil
	case "connect", "connectrpc", "http":
		return ModeConnect, nil
	case "grpc":
		return ModeGRPC, nil
	default:
		return "", fmt.Errorf("invalid patient matcher mode %q (valid: builtin, connect, grpc)", raw)
	}
}

// Config configures a RemoteMatcher client.
type Config struct {
	Mode         Mode
	Endpoint     string
	Timeout      time.Duration
	AuthHeader   string
	HTTPClient   *http.Client
	InsecureGRPC bool
	FailOpen     bool
}

// RemoteMatcher delegates Patient/$match requests to an external MPI service over
// ConnectRPC (HTTP protobuf) or native gRPC.
type RemoteMatcher struct {
	cfg        Config
	httpClient *http.Client
	endpoint   string
	grpcConn   *grpc.ClientConn
	grpcClient mpiv1.PatientMatcherServiceClient
}

// NewRemoteMatcher constructs a RemoteMatcher from cfg.
func NewRemoteMatcher(cfg Config) (*RemoteMatcher, error) {
	if cfg.Mode == "" {
		cfg.Mode = ModeConnect
	}
	if cfg.Mode != ModeConnect && cfg.Mode != ModeGRPC {
		return nil, fmt.Errorf("mpi: remote matcher mode must be connect or grpc, got %q", cfg.Mode)
	}
	ep := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if ep == "" {
		return nil, errors.New("mpi: remote matcher requires non-empty Endpoint")
	}
	if strings.ContainsAny(cfg.AuthHeader, "\r\n") {
		return nil, errors.New("mpi: invalid AuthHeader (must not contain CR/LF)")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}

	rm := &RemoteMatcher{
		cfg:      cfg,
		endpoint: ep,
	}
	if cfg.Mode == ModeConnect {
		hc := cfg.HTTPClient
		if hc == nil {
			hc = &http.Client{Timeout: cfg.Timeout}
		}
		rm.httpClient = hc
		return rm, nil
	}

	target, usePlaintext := normalizeGRPCTarget(ep, cfg.InsecureGRPC)
	dialOpt := grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}))
	if usePlaintext {
		dialOpt = grpc.WithTransportCredentials(insecure.NewCredentials())
	}
	conn, err := grpc.NewClient(target, dialOpt)
	if err != nil {
		return nil, fmt.Errorf("mpi: create gRPC client for %q: %w", target, err)
	}
	rm.grpcConn = conn
	rm.grpcClient = mpiv1.NewPatientMatcherServiceClient(conn)
	return rm, nil
}

// FailOpen reports whether transient remote failures may fall back to Flint's built-in matcher.
func (m *RemoteMatcher) FailOpen() bool {
	return m != nil && m.cfg.FailOpen
}

// Close releases underlying client connections (e.g. gRPC ClientConn).
func (m *RemoteMatcher) Close() error {
	if m == nil || m.grpcConn == nil {
		return nil
	}
	return m.grpcConn.Close()
}

// MatchPatients sends a MatchPatientsRequest to the configured ConnectRPC or gRPC MPI endpoint.
func (m *RemoteMatcher) MatchPatients(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
	if m == nil {
		return nil, errors.New("mpi: RemoteMatcher is nil")
	}
	if req == nil {
		req = &mpiv1.MatchPatientsRequest{}
	}
	timeout := m.cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if m.cfg.Mode == ModeGRPC {
		return m.matchGRPC(callCtx, req)
	}
	return m.matchConnect(callCtx, req)
}

func (m *RemoteMatcher) matchConnect(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
	wireReq, err := proto.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("mpi connect: marshal request: %w", err)
	}
	targetURL := m.endpoint + ConnectMatchProcedurePath
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(wireReq))
	if err != nil {
		return nil, fmt.Errorf("mpi connect: build HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/proto")
	httpReq.Header.Set("Accept", "application/proto, application/json")
	httpReq.Header.Set("Connect-Protocol-Version", "1")
	if req.GetTenantId() != "" {
		httpReq.Header.Set("X-Azra-Tenant-Id", req.GetTenantId())
	}
	telemetry.InjectHTTP(ctx, httpReq.Header)
	if hName, hVal, ok := parseAuthHeader(m.cfg.AuthHeader); ok {
		httpReq.Header.Set(hName, hVal)
	}

	resp, err := m.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("mpi connect: request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxMPIResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("mpi connect: read response: %w", err)
	}
	if len(respBody) > maxMPIResponseBytes {
		return nil, fmt.Errorf("mpi connect: response exceeds %d byte limit", maxMPIResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mpi connect: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	out := &mpiv1.MatchPatientsResponse{}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "json") {
		if err := protojson.Unmarshal(respBody, out); err != nil {
			return nil, fmt.Errorf("mpi connect: decode JSON response: %w", err)
		}
		return out, nil
	}
	if err := proto.Unmarshal(respBody, out); err != nil {
		return nil, fmt.Errorf("mpi connect: decode protobuf response: %w", err)
	}
	return out, nil
}

func (m *RemoteMatcher) matchGRPC(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
	if m.grpcClient == nil {
		return nil, errors.New("mpi grpc: client not initialized")
	}
	mdPairs := make([]string, 0, 8)
	if req.GetTenantId() != "" {
		mdPairs = append(mdPairs, "x-azra-tenant-id", req.GetTenantId())
	}
	if sc, ok := telemetry.SpanContextFromContext(ctx); ok {
		mdPairs = append(mdPairs, "traceparent", telemetry.FormatTraceParent(sc))
		if sc.TraceState != "" {
			mdPairs = append(mdPairs, "tracestate", sc.TraceState)
		}
	}
	if hName, hVal, ok := parseAuthHeader(m.cfg.AuthHeader); ok {
		mdPairs = append(mdPairs, strings.ToLower(hName), hVal)
	}
	if len(mdPairs) > 0 {
		ctx = metadata.AppendToOutgoingContext(ctx, mdPairs...)
	}
	resp, err := m.grpcClient.MatchPatients(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("mpi grpc: MatchPatients failed: %w", err)
	}
	return resp, nil
}

func parseAuthHeader(raw string) (name, value string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n") {
		return "", "", false
	}
	if k, v, hasColon := strings.Cut(trimmed, ":"); hasColon && !strings.HasPrefix(strings.ToLower(trimmed), "bearer ") {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			return k, v, true
		}
	}
	return "Authorization", trimmed, true
}

func normalizeGRPCTarget(endpoint string, forceInsecure bool) (target string, usePlaintext bool) {
	usePlaintext = forceInsecure
	if strings.Contains(endpoint, "://") {
		if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
			switch strings.ToLower(u.Scheme) {
			case "http", "h2c", "grpc":
				usePlaintext = true
			}
			return u.Host, usePlaintext
		}
	}
	return endpoint, usePlaintext
}
