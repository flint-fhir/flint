package doris_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
)

type capturedStreamLoadReq struct {
	Method        string
	Path          string
	Authorization string
	Expect        string
	ContentType   string
	Format        string
	ReadByLine    string
	Columns       string
	MaxFilter     string
	GroupCommit   string
	Label         string
	Body          string
}

func startTestStreamLoadFEBE(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body string)) (*httptest.Server, *httptest.Server) {
	t.Helper()
	be := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		handler(w, r, string(rawBody))
	}))
	fe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, be.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(func() {
		fe.Close()
		be.Close()
	})
	return fe, be
}

func TestDorisPhase2_StreamLoadRedirectAuthAndNDJSON(t *testing.T) {
	bg := t.Context()

	db, _ := openTestDorisSQLiteDB(t, "phase2_sl_redirect")
	defer db.Close()
	require.NoError(t, doris.RunMigrationsWithOptions(bg, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	var mu sync.Mutex
	var captured []capturedStreamLoadReq
	fe, _ := startTestStreamLoadFEBE(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mu.Lock()
		captured = append(captured, capturedStreamLoadReq{
			Method:        r.Method,
			Path:          r.URL.Path,
			Authorization: r.Header.Get("Authorization"),
			Expect:        r.Header.Get("Expect"),
			ContentType:   r.Header.Get("Content-Type"),
			Format:        r.Header.Get("format"),
			ReadByLine:    r.Header.Get("read_json_by_line"),
			Columns:       r.Header.Get("columns"),
			MaxFilter:     r.Header.Get("max_filter_ratio"),
			GroupCommit:   r.Header.Get("group_commit"),
			Label:         r.Header.Get("label"),
			Body:          body,
		})
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Status":"Success","NumberLoadedRows":1,"NumberFilteredRows":0}`))
	})

	ds := doris.New(
		db,
		doris.WithDatabase("flint_sl"),
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitSync),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithStreamLoad(doris.StreamLoadConfig{
			HTTPAddr:       fe.URL,
			User:           "fhir_server",
			Password:       "s3cr3t",
			BatchThreshold: 10,
		}),
	)
	defer func() { _ = ds.Close() }()
	require.True(t, ds.StreamLoadEnabled())

	patProto, err := proto.Marshal(&patpb.Patient{
		Id: &dtpb.Id{Value: "p-sl-1"},
		Identifier: []*dtpb.Identifier{
			{System: &dtpb.Uri{Value: "http://hospital.example.org/mrn"}, Value: &dtpb.String{Value: "MRN-99"}},
		},
		Name: []*dtpb.HumanName{
			{Family: &dtpb.String{Value: "Hopper"}, Given: []*dtpb.String{{Value: "Grace"}}},
		},
	})
	require.NoError(t, err)

	require.NoError(t, ds.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-sl",
		ResType:       "Patient",
		ResID:         "p-sl-1",
		ResourceProto: patProto,
	}))

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, captured, 4, "expected Stream Load requests for fhir_resource_element, fhir_patient_identifier, fhir_patient, and fhir_resource_history")

	byPath := make(map[string]capturedStreamLoadReq, len(captured))
	for _, req := range captured {
		assert.Equal(t, http.MethodPut, req.Method)
		assert.NotEmpty(t, req.Authorization, "Basic Auth must survive FE 307 -> BE redirect")
		assert.Contains(t, req.Authorization, "Basic ")
		assert.Equal(t, "100-continue", req.Expect)
		assert.Equal(t, "application/x-ndjson", req.ContentType)
		assert.Equal(t, "json", req.Format)
		assert.Equal(t, "true", req.ReadByLine)
		assert.Equal(t, "0", req.MaxFilter)
		assert.Equal(t, "sync_mode", req.GroupCommit)
		assert.Empty(t, req.Label, "group_commit mode must not set label header")
		byPath[req.Path] = req
	}

	idReq, ok := byPath["/api/flint_sl/fhir_patient_identifier/_stream_load"]
	require.True(t, ok, "missing Stream Load for fhir_patient_identifier")
	assert.Contains(t, idReq.Columns, "`system`", "reserved columns in columns header must stay formatted")

	patReq, ok := byPath["/api/flint_sl/fhir_patient/_stream_load"]
	require.True(t, ok, "missing Stream Load for fhir_patient")
	lines := strings.Split(strings.TrimSpace(patReq.Body), "\n")
	require.Len(t, lines, 1)

	var rowObj map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &rowObj))
	assert.Equal(t, "p-sl-1", rowObj["res_id"])
	assert.Equal(t, "t-sl", rowObj["tenant_id"])
	assert.Equal(t, false, rowObj["is_deleted"])
	assert.Equal(t, []any{}, rowObj["meta_profiles"], "nil DorisStringArray must encode as [] rather than null")
	assert.Equal(t, []any{"Grace"}, rowObj["given_names"])
	assert.Nil(t, rowObj["effective_start"], "unset sql.NullTime must encode as JSON null, not struct")
	assert.Nil(t, rowObj["effective_end"], "unset sql.NullTime must encode as JSON null, not struct")
	assert.Nil(t, rowObj["deceased_datetime"], "unset sql.NullTime must encode as JSON null, not struct")
	lastUpdated, ok := rowObj["last_updated"].(string)
	require.True(t, ok)
	_, err = time.Parse("2006-01-02 15:04:05.000000", lastUpdated)
	require.NoError(t, err, "last_updated must use Doris DATETIMEV2(6) UTC format")

	_, ok = byPath["/api/flint_sl/fhir_resource_element/_stream_load"]
	require.True(t, ok, "missing Stream Load for fhir_resource_element")
	_, ok = byPath["/api/flint_sl/fhir_resource_history/_stream_load"]
	require.True(t, ok, "missing Stream Load for fhir_resource_history")

	stats := ds.StreamLoadStats()
	assert.Equal(t, uint64(4), stats.Requests)
	assert.Equal(t, uint64(5), stats.RowsLoaded)
	assert.Equal(t, uint64(4), stats.GroupCommitSync)
	assert.Equal(t, uint64(4), stats.Redirects)
	assert.Equal(t, uint64(0), stats.Errors)
}

func TestDorisPhase2_StreamLoadRoutingSmallBatchAndAudit(t *testing.T) {
	bg := t.Context()
	db, _ := openTestDorisSQLiteDB(t, "phase2_sl_routing")
	defer db.Close()
	require.NoError(t, doris.RunMigrationsWithOptions(bg, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	var mu sync.Mutex
	var captured []capturedStreamLoadReq
	fe, _ := startTestStreamLoadFEBE(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mu.Lock()
		captured = append(captured, capturedStreamLoadReq{
			Path:        r.URL.Path,
			GroupCommit: r.Header.Get("group_commit"),
			Label:       r.Header.Get("label"),
			Body:        body,
		})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Status":"Success","NumberLoadedRows":1,"NumberFilteredRows":0}`))
	})

	ds := doris.New(
		db,
		doris.WithDatabase("flint_route"),
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitSync),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithAuditBuffer(doris.AuditBufferConfig{
			Enabled:       true,
			FlushInterval: time.Hour,
			MaxBatchSize:  500,
			MaxQueueSize:  1000,
		}),
		doris.WithStreamLoad(doris.StreamLoadConfig{
			HTTPAddr:       fe.URL,
			User:           "fhir_server",
			Password:       "pw",
			BatchThreshold: 50,
		}),
	)
	defer func() { _ = ds.Close() }()

	// 1. Batch >= BatchThreshold (105 > 100 chunk ceiling) sends 1 labeled Stream Load per table.
	batch := make([]store.ResourceInput, 0, 105)
	for i := range 105 {
		id := time.Now().UTC().Add(time.Duration(i) * time.Millisecond).Format("p-20060102150405.000000000")
		raw, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: id}})
		require.NoError(t, err)
		batch = append(batch, store.ResourceInput{
			TenantID:      "t-route",
			ResType:       "Patient",
			ResID:         id,
			ResourceProto: raw,
		})
	}
	require.NoError(t, ds.WriteBatch(bg, batch))

	// 2. Buffered audit flush uses group_commit=async_mode.
	require.NoError(t, ds.WriteAuditEvent(bg, store.AuditRecord{
		TenantID:   "t-route",
		AuditID:    "aud-sl-1",
		Recorded:   time.Now().UTC(),
		Action:     "C",
		HTTPMethod: "POST",
		HTTPStatus: 201,
		RequestURI: "/fhir/r4/t-route/Patient",
	}))
	require.NoError(t, ds.FlushAuditBuffer(bg))

	mu.Lock()
	var patBatchReq, auditReq *capturedStreamLoadReq
	patReqs := 0
	for i := range captured {
		switch captured[i].Path {
		case "/api/flint_route/fhir_patient/_stream_load":
			patReqs++
			patBatchReq = &captured[i]
		case "/api/flint_route/fhir_audit_event/_stream_load":
			auditReq = &captured[i]
		}
	}
	mu.Unlock()

	assert.Equal(t, 1, patReqs, "105 rows must coalesce into 1 labeled Stream Load without 100-row MySQL chunking")
	require.NotNil(t, patBatchReq)
	assert.Empty(t, patBatchReq.GroupCommit)
	assert.NotEmpty(t, patBatchReq.Label)
	assert.Len(t, strings.Split(strings.TrimSpace(patBatchReq.Body), "\n"), 105)

	require.NotNil(t, auditReq)
	assert.Equal(t, "async_mode", auditReq.GroupCommit)
	assert.Empty(t, auditReq.Label)

	stats := ds.StreamLoadStats()
	assert.Equal(t, uint64(2), stats.Labeled) // fhir_patient + fhir_resource_history
	assert.Equal(t, uint64(1), stats.GroupCommitAsync)
	assert.Equal(t, uint64(211), stats.RowsLoaded)

	// 3. GroupCommitOff forces labeled mode even for small writes and audit flushes.
	mu.Lock()
	captured = nil
	mu.Unlock()

	dsOff := doris.New(
		db,
		doris.WithDatabase("flint_route"),
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithAuditBuffer(doris.AuditBufferConfig{
			Enabled:       true,
			FlushInterval: time.Hour,
			MaxBatchSize:  500,
			MaxQueueSize:  1000,
		}),
		doris.WithStreamLoad(doris.StreamLoadConfig{
			HTTPAddr:       fe.URL,
			User:           "fhir_server",
			Password:       "pw",
			BatchThreshold: 50,
		}),
	)
	defer func() { _ = dsOff.Close() }()

	smallPat, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "p-off-1"}})
	require.NoError(t, err)
	require.NoError(t, dsOff.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-route",
		ResType:       "Patient",
		ResID:         "p-off-1",
		ResourceProto: smallPat,
	}))
	require.NoError(t, dsOff.WriteAuditEvent(bg, store.AuditRecord{
		TenantID: "t-route",
		AuditID:  "aud-sl-off",
		Recorded: time.Now().UTC(),
		Action:   "R",
	}))
	require.NoError(t, dsOff.FlushAuditBuffer(bg))

	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, len(captured), 3)
	for _, req := range captured {
		assert.Empty(t, req.GroupCommit, "GroupCommitOff must never send group_commit header")
		assert.NotEmpty(t, req.Label, "GroupCommitOff must use labeled Stream Load")
	}
}

func TestDorisPhase2_StreamLoadRetryAndIdempotentLabel(t *testing.T) {
	bg := t.Context()
	db, _ := openTestDorisSQLiteDB(t, "phase2_sl_retry")
	defer db.Close()
	require.NoError(t, doris.RunMigrationsWithOptions(bg, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	// Scenario 1: HTTP 503 on first labeled attempt, then Label Already Exists + VISIBLE with identical label.
	var patAttempt atomic.Int32
	var seenLabelsMu sync.Mutex
	var patLabels []string
	var failFiltered atomic.Bool

	fe, _ := startTestStreamLoadFEBE(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		if failFiltered.Load() && strings.Contains(r.URL.Path, "fhir_patient/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Status":"Fail","Message":"too many filtered rows","NumberFilteredRows":1,"ErrorURL":"http://be:8040/err/1"}`))
			return
		}
		if strings.Contains(r.URL.Path, "fhir_patient/") {
			n := patAttempt.Add(1)
			seenLabelsMu.Lock()
			patLabels = append(patLabels, r.Header.Get("label"))
			seenLabelsMu.Unlock()
			switch n {
			case 1:
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("temporary overload"))
				return
			case 2:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"Status":"Label Already Exists","ExistingJobStatus":"VISIBLE","Message":"already committed"}`))
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Status":"Success","NumberLoadedRows":1,"NumberFilteredRows":0}`))
	})

	ds := doris.New(
		db,
		doris.WithDatabase("flint_retry"),
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitSync),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithWriteRetry(4, time.Millisecond),
		doris.WithStreamLoad(doris.StreamLoadConfig{
			HTTPAddr:       fe.URL,
			User:           "fhir_server",
			Password:       "pw",
			BatchThreshold: 1, // force labeled mode so idempotent label reuse is exercised
		}),
	)
	defer func() { _ = ds.Close() }()

	pat1, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "p-r-1"}})
	require.NoError(t, err)
	require.NoError(t, ds.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "p-r-1",
		ResourceProto: pat1,
	}))

	seenLabelsMu.Lock()
	require.Len(t, patLabels, 2)
	assert.NotEmpty(t, patLabels[0])
	assert.Equal(t, patLabels[0], patLabels[1], "503 retry must reuse identical label for idempotent Label Already Exists recovery")
	seenLabelsMu.Unlock()
	assert.Equal(t, uint64(1), ds.StreamLoadStats().Retries)

	// Scenario 2: Retryable -235 in Status=Fail recovers cleanly, then non-retryable filtered fail errors immediately.
	var err235Attempt atomic.Int32
	fe2, _ := startTestStreamLoadFEBE(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		w.Header().Set("Content-Type", "application/json")
		if failFiltered.Load() && strings.Contains(r.URL.Path, "fhir_patient/") {
			_, _ = w.Write([]byte(`{"Status":"Fail","Message":"schema mismatch","NumberFilteredRows":1,"ErrorURL":"http://be:8040/err/2"}`))
			return
		}
		if strings.Contains(r.URL.Path, "fhir_patient/") && err235Attempt.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"Status":"Fail","Message":"failed to initialize storage reader, err=-235, too many versions"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Status":"Success","NumberLoadedRows":1,"NumberFilteredRows":0}`))
	})

	ds2 := doris.New(
		db,
		doris.WithDatabase("flint_retry"),
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitSync),
		doris.WithSessionGroupCommitConfigured(true),
		doris.WithWriteRetry(4, time.Millisecond),
		doris.WithStreamLoad(doris.StreamLoadConfig{
			HTTPAddr:       fe2.URL,
			User:           "fhir_server",
			Password:       "pw",
			BatchThreshold: 1,
		}),
	)
	defer func() { _ = ds2.Close() }()

	pat2, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "p-r-2"}})
	require.NoError(t, err)
	require.NoError(t, ds2.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "p-r-2",
		ResourceProto: pat2,
	}))
	assert.Equal(t, int32(2), err235Attempt.Load())
	assert.Equal(t, uint64(1), ds2.StreamLoadStats().Retries)

	failFiltered.Store(true)
	err = ds2.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "p-r-3",
		ResourceProto: pat2,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "schema mismatch")
	assert.Equal(t, uint64(1), ds2.StreamLoadStats().Errors)
	assert.Equal(t, uint64(1), ds2.StreamLoadStats().Retries, "non-retryable error must not increment retry count")
}

func TestDorisPhase2_StreamLoadFallbackWhenUnset(t *testing.T) {
	bg := t.Context()
	db, _ := openTestDorisSQLiteDB(t, "phase2_sl_fallback")
	defer db.Close()
	require.NoError(t, doris.RunMigrationsWithOptions(bg, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(
		db,
		doris.WithTenantIsolation(doris.TenantIsolationShared),
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithSessionGroupCommitConfigured(true),
	)
	defer func() { _ = ds.Close() }()

	require.False(t, ds.StreamLoadEnabled())
	assert.Equal(t, doris.StreamLoadStats{}, ds.StreamLoadStats())

	patProto, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "p-fb-1"}})
	require.NoError(t, err)
	require.NoError(t, ds.WriteResource(bg, store.ResourceInput{
		TenantID:      "t-fb",
		ResType:       "Patient",
		ResID:         "p-fb-1",
		ResourceProto: patProto,
	}))

	stmts := ds.ExecutedStatements()
	hasSQLInsert := false
	for _, st := range stmts {
		if strings.HasPrefix(st, "INSERT INTO fhir_patient") {
			hasSQLInsert = true
		}
		assert.NotContains(t, st, "STREAM LOAD")
	}
	assert.True(t, hasSQLInsert, "expected SQL INSERT fallback when FLINT_DORIS_HTTP_ADDR is unset")
}
