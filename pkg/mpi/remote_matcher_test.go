package mpi_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/pkg/telemetry"
)

type stubGRPCMatcherServer struct {
	mpiv1.UnimplementedPatientMatcherServiceServer
	fn func(context.Context, *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error)
}

func (s *stubGRPCMatcherServer) MatchPatients(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
	return s.fn(ctx, req)
}

func tracedContext() context.Context {
	sc, ok := telemetry.ParseTraceParent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	if !ok {
		return context.Background()
	}
	return telemetry.ContextWithSpanContext(context.Background(), sc)
}

func TestRemoteMatcher_ConnectRPC(t *testing.T) {
	var (
		gotPath        string
		gotTenant      string
		gotAuth        string
		gotTraceParent string
		gotProtoVer    string
		gotReq         mpiv1.MatchPatientsRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTenant = r.Header.Get("X-Azra-Tenant-Id")
		gotAuth = r.Header.Get("Authorization")
		gotTraceParent = r.Header.Get("Traceparent")
		gotProtoVer = r.Header.Get("Connect-Protocol-Version")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := proto.Unmarshal(raw, &gotReq); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		respBytes, err := proto.Marshal(&mpiv1.MatchPatientsResponse{
			Candidates: []*mpiv1.MatchCandidate{
				{PatientId: "pat-1", Apid: "apid-1", Score: 0.97, MatchGrade: "certain", Source: "azra-mpi"},
			},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(respBytes)
	}))
	defer srv.Close()

	rm, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:       mpi.ModeConnect,
		Endpoint:   srv.URL,
		Timeout:    2 * time.Second,
		AuthHeader: "Bearer test-secret",
	})
	require.NoError(t, err)
	defer func() { _ = rm.Close() }()

	resp, err := rm.MatchPatients(tracedContext(), &mpiv1.MatchPatientsRequest{
		TenantId: "acme",
		Count:    5,
		Demographics: &mpiv1.PatientDemographics{
			FamilyNames: []string{"doe"},
			BirthDate:   "1980-01-02",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, mpi.ConnectMatchProcedurePath, gotPath)
	assert.Equal(t, "acme", gotTenant)
	assert.Equal(t, "Bearer test-secret", gotAuth)
	assert.Contains(t, gotTraceParent, "4bf92f3577b34da6a3ce929d0e0e4736")
	assert.Equal(t, "1", gotProtoVer)
	assert.Equal(t, int32(5), gotReq.GetCount())
	require.Len(t, resp.GetCandidates(), 1)
	assert.Equal(t, "apid-1", resp.GetCandidates()[0].GetApid())
	assert.InDelta(t, 0.97, resp.GetCandidates()[0].GetScore(), 1e-6)
}

func TestRemoteMatcher_ConnectRPCErrorsAndTimeout(t *testing.T) {
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadGateway)
	}))
	defer errSrv.Close()

	rmErr, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:     mpi.ModeConnect,
		Endpoint: errSrv.URL,
		Timeout:  time.Second,
	})
	require.NoError(t, err)
	_, err = rmErr.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 502")
	assert.False(t, rmErr.FailOpen())

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	rmSlow, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:     mpi.ModeConnect,
		Endpoint: slowSrv.URL,
		Timeout:  25 * time.Millisecond,
	})
	require.NoError(t, err)
	_, err = rmSlow.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.Error(t, err)
}

func TestRemoteMatcher_GRPC(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = lis.Close() }()

	var (
		gotTenant      string
		gotAuth        string
		gotTraceParent string
	)
	gs := grpc.NewServer()
	mpiv1.RegisterPatientMatcherServiceServer(gs, &stubGRPCMatcherServer{
		fn: func(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
			if md, ok := metadata.FromIncomingContext(ctx); ok {
				if vals := md.Get("x-azra-tenant-id"); len(vals) > 0 {
					gotTenant = vals[0]
				}
				if vals := md.Get("authorization"); len(vals) > 0 {
					gotAuth = vals[0]
				}
				if vals := md.Get("traceparent"); len(vals) > 0 {
					gotTraceParent = vals[0]
				}
			}
			if req.GetTenantId() == "fail" {
				return nil, status.Error(codes.Unavailable, "mpi down")
			}
			return &mpiv1.MatchPatientsResponse{
				Candidates: []*mpiv1.MatchCandidate{
					{Apid: "apid-grpc-1", Score: 0.91, MatchGrade: "certain", Source: "patient-identity-service"},
				},
			}, nil
		},
	})
	go func() { _ = gs.Serve(lis) }()
	defer gs.Stop()

	rm, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:         mpi.ModeGRPC,
		Endpoint:     lis.Addr().String(),
		InsecureGRPC: true,
		AuthHeader:   "Bearer grpc-tok",
		Timeout:      2 * time.Second,
	})
	require.NoError(t, err)
	defer func() { _ = rm.Close() }()

	resp, err := rm.MatchPatients(tracedContext(), &mpiv1.MatchPatientsRequest{TenantId: "beta"})
	require.NoError(t, err)
	assert.Equal(t, "beta", gotTenant)
	assert.Equal(t, "Bearer grpc-tok", gotAuth)
	assert.Contains(t, gotTraceParent, "4bf92f3577b34da6a3ce929d0e0e4736")
	require.Len(t, resp.GetCandidates(), 1)
	assert.Equal(t, "apid-grpc-1", resp.GetCandidates()[0].GetApid())

	_, err = rm.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "fail"})
	require.Error(t, err)
}

func TestParseMode(t *testing.T) {
	cases := []struct {
		raw  string
		want mpi.Mode
	}{
		{raw: "", want: mpi.ModeBuiltin},
		{raw: "builtin", want: mpi.ModeBuiltin},
		{raw: "local", want: mpi.ModeBuiltin},
		{raw: "connect", want: mpi.ModeConnect},
		{raw: "connectrpc", want: mpi.ModeConnect},
		{raw: "http", want: mpi.ModeConnect},
		{raw: "grpc", want: mpi.ModeGRPC},
		{raw: "  GRPC  ", want: mpi.ModeGRPC},
	}
	for _, tc := range cases {
		got, err := mpi.ParseMode(tc.raw)
		require.NoError(t, err, "raw=%q", tc.raw)
		assert.Equal(t, tc.want, got, "raw=%q", tc.raw)
	}

	_, err := mpi.ParseMode("soap")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid patient matcher mode")
}

func TestNewRemoteMatcher_ValidationAndTargets(t *testing.T) {
	// Default mode -> connect, default timeout, FailOpen true
	rmDefault, err := mpi.NewRemoteMatcher(mpi.Config{
		Endpoint: "https://mpi.example.com/",
		FailOpen: true,
	})
	require.NoError(t, err)
	assert.True(t, rmDefault.FailOpen())
	assert.NoError(t, rmDefault.Close())

	// Nil receiver Close is a no-op
	var nilRM *mpi.RemoteMatcher
	assert.NoError(t, nilRM.Close())
	assert.False(t, nilRM.FailOpen())

	// Builtin mode rejected for RemoteMatcher
	_, err = mpi.NewRemoteMatcher(mpi.Config{
		Mode:     mpi.ModeBuiltin,
		Endpoint: "https://mpi.example.com",
	})
	require.Error(t, err)

	// Empty endpoint rejected
	_, err = mpi.NewRemoteMatcher(mpi.Config{
		Mode: mpi.ModeConnect,
	})
	require.Error(t, err)

	// gRPC endpoint normalization across schemes and TLS/plaintext settings
	grpcTargets := []struct {
		endpoint string
		insecure bool
	}{
		{endpoint: "http://127.0.0.1:9090", insecure: false},
		{endpoint: "h2c://127.0.0.1:9090", insecure: false},
		{endpoint: "grpc://127.0.0.1:9090", insecure: false},
		{endpoint: "https://mpi.example.com:443", insecure: false},
		{endpoint: "mpi.example.com:443", insecure: false},
		{endpoint: "127.0.0.1:9090", insecure: true},
	}
	for _, tc := range grpcTargets {
		rm, err := mpi.NewRemoteMatcher(mpi.Config{
			Mode:         mpi.ModeGRPC,
			Endpoint:     tc.endpoint,
			InsecureGRPC: tc.insecure,
		})
		require.NoError(t, err, "endpoint=%q", tc.endpoint)
		require.NoError(t, rm.Close(), "endpoint=%q", tc.endpoint)
	}
}

func TestRemoteMatcher_EdgeCases(t *testing.T) {
	var nilRM *mpi.RemoteMatcher
	_, err := nilRM.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.Error(t, err)

	// ConnectRPC with JSON response, custom AuthHeader, and nil request
	var (
		gotCustomHdr string
		gotAuthHdr   string
	)
	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCustomHdr = r.Header.Get("X-Api-Key")
		gotAuthHdr = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"patientId":"pat-json-1","apid":"apid-json-1","score":0.88,"matchGrade":"probable","source":"azra-mpi"}]}`))
	}))
	defer jsonSrv.Close()

	rmJSON, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:       mpi.ModeConnect,
		Endpoint:   jsonSrv.URL,
		AuthHeader: "X-Api-Key: custom-val",
	})
	require.NoError(t, err)
	resp, err := rmJSON.MatchPatients(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, "custom-val", gotCustomHdr)
	assert.Empty(t, gotAuthHdr)
	require.Len(t, resp.GetCandidates(), 1)
	assert.Equal(t, "pat-json-1", resp.GetCandidates()[0].GetPatientId())

	// Invalid JSON response
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{invalid-json`))
	}))
	defer badJSONSrv.Close()
	rmBadJSON, err := mpi.NewRemoteMatcher(mpi.Config{Mode: mpi.ModeConnect, Endpoint: badJSONSrv.URL})
	require.NoError(t, err)
	_, err = rmBadJSON.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode JSON response")

	// Invalid protobuf response
	badProtoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write([]byte(`not-proto`))
	}))
	defer badProtoSrv.Close()
	rmBadProto, err := mpi.NewRemoteMatcher(mpi.Config{Mode: mpi.ModeConnect, Endpoint: badProtoSrv.URL})
	require.NoError(t, err)
	_, err = rmBadProto.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode protobuf response")

	// gRPC TraceState forwarding + custom AuthHeader metadata
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = lis.Close() }()

	var (
		gotTraceState string
		gotGRPCApiKey string
	)
	gs := grpc.NewServer()
	mpiv1.RegisterPatientMatcherServiceServer(gs, &stubGRPCMatcherServer{
		fn: func(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
			if md, ok := metadata.FromIncomingContext(ctx); ok {
				if vals := md.Get("tracestate"); len(vals) > 0 {
					gotTraceState = vals[0]
				}
				if vals := md.Get("x-api-key"); len(vals) > 0 {
					gotGRPCApiKey = vals[0]
				}
			}
			return &mpiv1.MatchPatientsResponse{}, nil
		},
	})
	go func() { _ = gs.Serve(lis) }()
	defer gs.Stop()

	rmGRPC, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:         mpi.ModeGRPC,
		Endpoint:     lis.Addr().String(),
		InsecureGRPC: true,
		AuthHeader:   "X-Api-Key: grpc-key",
	})
	require.NoError(t, err)
	defer func() { _ = rmGRPC.Close() }()

	sc, ok := telemetry.ParseTraceParent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	require.True(t, ok)
	sc.TraceState = "rojo=00f067aa0ba902b7"
	ctxWithState := telemetry.ContextWithSpanContext(context.Background(), sc)

	_, err = rmGRPC.MatchPatients(ctxWithState, &mpiv1.MatchPatientsRequest{TenantId: "delta"})
	require.NoError(t, err)
	assert.Equal(t, "rojo=00f067aa0ba902b7", gotTraceState)
	assert.Equal(t, "grpc-key", gotGRPCApiKey)
}

func TestRemoteMatcher_AuthHeaderCRLFAndOversizeResponse(t *testing.T) {
	_, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:       mpi.ModeConnect,
		Endpoint:   "http://127.0.0.1:9090",
		AuthHeader: "Bearer tok\r\nX-Injected: 1",
	})
	require.ErrorContains(t, err, "CR/LF")

	bigBody := bytes.Repeat([]byte("a"), 4*1024*1024+16)
	bigSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(bigBody)
	}))
	defer bigSrv.Close()

	rmBig, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:     mpi.ModeConnect,
		Endpoint: bigSrv.URL,
	})
	require.NoError(t, err)
	_, err = rmBig.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme"})
	require.ErrorContains(t, err, "byte limit")
}
