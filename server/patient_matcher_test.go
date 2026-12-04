package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/sqlite"
)

type stubPatientMatcher struct {
	called bool
	last   server.PatientMatchRequest
	resp   []server.PatientMatchCandidate
	err    error
}

func (m *stubPatientMatcher) MatchPatients(_ context.Context, req server.PatientMatchRequest) ([]server.PatientMatchCandidate, error) {
	m.called = true
	m.last = req
	if m.err != nil {
		return nil, m.err
	}
	return m.resp, nil
}

func setupPatientMatchTestServer(t *testing.T) (*server.Server, http.Handler) {
	t.Helper()
	st := sqlite.New(nil)
	srv := server.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	t.Cleanup(func() { _ = srv.Close() })

	router := srv.Handler()

	patients := []string{
		`{"resourceType":"Patient","id":"pat-1","identifier":[{"system":"urn:azra:apid","value":"apid-101"},{"system":"http://hospital.example.org/mrn","value":"MRN-101"}],"name":[{"family":"Vance","given":["Elena"]}],"gender":"female","birthDate":"1984-05-12"}`,
		`{"resourceType":"Patient","id":"pat-2","identifier":[{"system":"urn:azra:apid","value":"apid-202"},{"system":"http://hospital.example.org/mrn","value":"MRN-202"}],"name":[{"family":"Vance","given":["Marcus"]}],"gender":"male","birthDate":"1979-11-03"}`,
	}
	for _, p := range patients {
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/t1/Patient", bytes.NewBufferString(p))
		req.Header.Set("Content-Type", "application/fhir+json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	}
	return srv, router
}

func postPatientMatch(t *testing.T, router http.Handler, body string, ctx context.Context) *httptest.ResponseRecorder {
	t.Helper()
	if ctx == nil {
		ctx = context.Background()
	}
	req := httptest.NewRequest(http.MethodPost, "/fhir/r4/t1/Patient/$match", bytes.NewBufferString(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/fhir+json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestPatientMatcher_BuiltinAndCustomDelegation(t *testing.T) {
	srv, router := setupPatientMatchTestServer(t)

	// 1. Default BuiltinPatientMatcher works without SetPatientMatcher.
	matchBody := `{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Vance","given":["Elena"]}],"birthDate":"1984-05-12"}},{"name":"count","valueInteger":5}]}`
	w := postPatientMatch(t, router, matchBody, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var builtinBundle map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &builtinBundle))
	assert.Equal(t, float64(1), builtinBundle["total"])

	// 2. Pluggable custom matcher resolving via APID + external score.
	stub := &stubPatientMatcher{
		resp: []server.PatientMatchCandidate{
			{APID: "apid-202", Score: 0.96, MatchGrade: "certain", Source: "azra-mpi"},
		},
	}
	srv.SetPatientMatcher(stub)

	w2 := postPatientMatch(t, router, matchBody, nil)
	require.Equal(t, http.StatusOK, w2.Code, w2.Body.String())
	assert.True(t, stub.called)
	assert.Equal(t, "t1", stub.last.TenantID)

	var delegatedBundle map[string]any
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &delegatedBundle))
	require.Equal(t, float64(1), delegatedBundle["total"])
	entries := delegatedBundle["entry"].([]any)
	entry0 := entries[0].(map[string]any)
	assert.Equal(t, "Patient/pat-2", entry0["fullUrl"])
	search0 := entry0["search"].(map[string]any)
	assert.InDelta(t, 0.96, search0["score"], 1e-6)
}

func TestPatientMatcher_SMARTDefenseInDepthAndFailClosed(t *testing.T) {
	srv, router := setupPatientMatchTestServer(t)

	// Even if a remote matcher ignores RestrictedPatientID and returns both patients,
	// Flint's handlePatientMatch must enforce SMART patient compartment defense-in-depth.
	srv.SetPatientMatcher(&stubPatientMatcher{
		resp: []server.PatientMatchCandidate{
			{PatientID: "pat-1", Score: 0.99, MatchGrade: "certain"},
			{PatientID: "pat-2", Score: 0.95, MatchGrade: "certain"},
		},
	})
	secCtx := auth.WithSecurityContext(context.Background(), &auth.SecurityContext{
		TenantId:  "t1",
		PatientId: "pat-1",
		Scopes:    auth.ParseScopes("patient/Patient.rs"),
	})
	matchBody := `{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Vance"}]}}]}`
	w := postPatientMatch(t, router, matchBody, secCtx)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var b map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &b))
	require.Equal(t, float64(1), b["total"])
	entry0 := b["entry"].([]any)[0].(map[string]any)
	assert.Equal(t, "Patient/pat-1", entry0["fullUrl"])

	// Remote fail-closed error -> HTTP 502 Bad Gateway OperationOutcome.
	srv.SetPatientMatcher(&stubPatientMatcher{
		err: errors.New("boom"),
	})
	srv.SetPatientMatcher(server.NewRemotePatientMatcherAdapter(srv, func() *mpi.RemoteMatcher {
		rm, err := mpi.NewRemoteMatcher(mpi.Config{
			Mode:     mpi.ModeConnect,
			Endpoint: "http://127.0.0.1:1",
			Timeout:  50 * time.Millisecond,
			FailOpen: false,
		})
		require.NoError(t, err)
		return rm
	}(), server.NewBuiltinPatientMatcher(srv)))

	wErr := postPatientMatch(t, router, matchBody, nil)
	assert.Equal(t, http.StatusBadGateway, wErr.Code, wErr.Body.String())
}

func TestPatientMatcher_ConnectRPCFailOpenFallback(t *testing.T) {
	srv, router := setupPatientMatchTestServer(t)

	// ConnectRPC server serving remote MPI responses over HTTP protobuf.
	mpiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req mpiv1.MatchPatientsRequest
		require.NoError(t, proto.Unmarshal(raw, &req))
		if req.GetCount() == 99 {
			http.Error(w, "temporary outage", http.StatusServiceUnavailable)
			return
		}
		out, _ := proto.Marshal(&mpiv1.MatchPatientsResponse{
			Candidates: []*mpiv1.MatchCandidate{
				{PatientId: "pat-1", Score: 0.92, MatchGrade: "certain", Source: "azra-connect"},
			},
		})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(out)
	}))
	defer mpiSrv.Close()

	rm, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:     mpi.ModeConnect,
		Endpoint: mpiSrv.URL,
		Timeout:  time.Second,
		FailOpen: true,
	})
	require.NoError(t, err)
	defer func() { _ = rm.Close() }()

	srv.SetPatientMatcher(server.NewRemotePatientMatcherAdapter(srv, rm, server.NewBuiltinPatientMatcher(srv)))

	// Normal remote ConnectRPC hit.
	matchBody := `{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Vance","given":["Elena"]}],"birthDate":"1984-05-12"}},{"name":"count","valueInteger":3}]}`
	w := postPatientMatch(t, router, matchBody, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var b map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &b))
	assert.Equal(t, float64(1), b["total"])

	// Remote HTTP 503 with FailOpen=true falls back seamlessly to BuiltinPatientMatcher.
	failOpenBody := `{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Vance","given":["Elena"]}],"birthDate":"1984-05-12"}},{"name":"count","valueInteger":99}]}`
	wFB := postPatientMatch(t, router, failOpenBody, nil)
	require.Equal(t, http.StatusOK, wFB.Code, wFB.Body.String())
	var bFB map[string]any
	require.NoError(t, json.Unmarshal(wFB.Body.Bytes(), &bFB))
	assert.Equal(t, float64(1), bFB["total"])
}
