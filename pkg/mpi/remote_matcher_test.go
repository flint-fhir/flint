package mpi_test

import (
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
