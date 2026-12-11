package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/sqlite"
	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
)

func setupReassignServer(t *testing.T, st store.Store, policy server.SecurityPolicy) (*server.Server, http.Handler) {
	t.Helper()
	srv := server.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	srv.SetSecurityPolicy(policy)
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.Handler()
}

func seedReassignFixtures(t *testing.T, st store.Store, tenant string) {
	t.Helper()
	ctx := context.Background()

	seedPat := func(id, apid, origin string) {
		p := &patpb.Patient{
			Id: &dtpb.Id{Value: id},
			Identifier: []*dtpb.Identifier{
				{System: &dtpb.Uri{Value: doris.AzraAPIDSystem}, Value: &dtpb.String{Value: apid}},
			},
			Name: []*dtpb.HumanName{{Family: &dtpb.String{Value: "Family-" + id}}},
		}
		b, err := proto.Marshal(p)
		require.NoError(t, err)
		_, err = st.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:             tenant,
			ResType:              "Patient",
			ResID:                id,
			OriginSourceRecordID: origin,
			ResourceProto:        b,
		})
		require.NoError(t, err)
	}

	seedObs := func(id, patID, origin string) {
		o := &obspb.Observation{
			Id: &dtpb.Id{Value: id},
			Subject: &dtpb.Reference{
				Reference: &dtpb.Reference_PatientId{PatientId: &dtpb.ReferenceId{Value: patID}},
			},
			Code: &dtpb.CodeableConcept{
				Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8867-4"}}},
			},
		}
		b, err := proto.Marshal(o)
		require.NoError(t, err)
		_, err = st.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:             tenant,
			ResType:              "Observation",
			ResID:                id,
			OriginSourceRecordID: origin,
			ResourceProto:        b,
		})
		require.NoError(t, err)
	}

	seedPat("pat-1", "apid-from", "src-1")
	seedObs("obs-1", "pat-1", "src-1")
	seedObs("obs-2", "pat-1", "src-2")
	seedPat("pat-2", "apid-to", "src-dest")
}

func doReassignConnectReq(
	t *testing.T,
	router http.Handler,
	secCtx *auth.SecurityContext,
	contentType string,
	body []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/flint.mpi.v1.PatientReassignmentService/ReassignPatientRecords", bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if secCtx != nil {
		req = req.WithContext(auth.WithSecurityContext(req.Context(), secCtx))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestPatientReassign_AuthAndTenantIsolation(t *testing.T) {
	ds := doris.New(nil)
	seedReassignFixtures(t, ds, "t1")

	// Intentionally keep RequireCanonicalAPID=false to confirm fail-closed auth never bypasses.
	policy := server.SecurityPolicy{
		RequireCanonicalAPID:  false,
		RequireTenantClaim:    true,
		TrustedIngestionRoles: []string{"system-admin", "tenant-workload"},
	}
	_, router := setupReassignServer(t, ds, policy)

	connectJSONBody, err := protojson.Marshal(&mpiv1.ReassignPatientRecordsRequest{
		TenantId:      "t1",
		FromPatientId: "apid-from",
		ToPatientId:   "apid-to",
	})
	require.NoError(t, err)

	fhirParamsBody, err := json.Marshal(map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "fromPatientId", "valueString": "apid-from"},
			{"name": "toPatientId", "valueString": "apid-to"},
		},
	})
	require.NoError(t, err)

	// 1. 401 Unauthenticated on both endpoints (even with RequireCanonicalAPID=false & RequireAuth=false).
	wUnauthConnect := doReassignConnectReq(t, router, nil, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusUnauthorized, wUnauthConnect.Code, wUnauthConnect.Body.String())

	wUnauthFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", nil, fhirParamsBody, "application/fhir+json")
	assert.Equal(t, http.StatusUnauthorized, wUnauthFHIR.Code, wUnauthFHIR.Body.String())

	// 2. 403 Forbidden for non-trusted role (clinician with user/* or system/*.cruds).
	clinician := &auth.SecurityContext{
		Subject:  "clinician-1",
		TenantId: "t1",
		Roles:    []string{"clinician"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}
	wClinConnect := doReassignConnectReq(t, router, clinician, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wClinConnect.Code, wClinConnect.Body.String())

	wClinFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", clinician, fhirParamsBody, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wClinFHIR.Code, wClinFHIR.Body.String())

	// 3. 403 Forbidden for patient-restricted token even if it carries system-admin role.
	patientRestricted := &auth.SecurityContext{
		Subject:   "patient-sub",
		TenantId:  "t1",
		PatientId: "pat-1",
		Roles:     []string{"system-admin"},
		Scopes:    auth.ParseScopes("patient/*.cruds"),
	}
	wPatConnect := doReassignConnectReq(t, router, patientRestricted, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wPatConnect.Code, wPatConnect.Body.String())

	wPatFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", patientRestricted, fhirParamsBody, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wPatFHIR.Code, wPatFHIR.Body.String())

	// 4. 403 Forbidden for cross-tenant mismatch.
	otherTenantAdmin := &auth.SecurityContext{
		Subject:  "worker-t2",
		TenantId: "t2",
		Roles:    []string{"tenant-workload"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}
	wCrossConnect := doReassignConnectReq(t, router, otherTenantAdmin, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wCrossConnect.Code, wCrossConnect.Body.String())

	wCrossFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", otherTenantAdmin, fhirParamsBody, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wCrossFHIR.Code, wCrossFHIR.Body.String())

	// 5. 403 Forbidden when RequireTenantClaim=true and token has no tenant_id or tenant_grants.
	noTenantAdmin := &auth.SecurityContext{
		Subject: "worker-no-tenant",
		Roles:   []string{"system-admin"},
		Scopes:  auth.ParseScopes("system/*.cruds"),
	}
	wNoTenConnect := doReassignConnectReq(t, router, noTenantAdmin, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wNoTenConnect.Code, wNoTenConnect.Body.String())

	wNoTenFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", noTenantAdmin, fhirParamsBody, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wNoTenFHIR.Code, wNoTenFHIR.Body.String())
}

func TestPatientReassign_EmptyTrustedRolesFallbackAndOperatorCrossTenant(t *testing.T) {
	ds := doris.New(nil)
	seedReassignFixtures(t, ds, "t1")
	seedReassignFixtures(t, ds, "t2")

	// Empty TrustedIngestionRoles falls back to system-admin / tenant-workload or system/Patient write scope.
	srv, router := setupReassignServer(t, ds, server.SecurityPolicy{
		RequireCanonicalAPID: false,
		RequireTenantClaim:   true,
	})

	// 1. ConnectRPC application/proto with tenant-workload role on t1 (selective unmerge src-1).
	pbReq := &mpiv1.ReassignPatientRecordsRequest{
		TenantId:              "t1",
		FromPatientId:         "apid-from",
		ToPatientId:           "apid-to",
		OriginSourceRecordIds: []string{"src-1"},
		PublicationGeneration: 300,
	}
	protoBody, err := proto.Marshal(pbReq)
	require.NoError(t, err)

	workloadCtx := &auth.SecurityContext{
		Subject:  "mpi-worker",
		TenantId: "t1",
		Roles:    []string{"tenant-workload"},
	}
	wProto := doReassignConnectReq(t, router, workloadCtx, "application/proto", protoBody)
	require.Equal(t, http.StatusOK, wProto.Code, wProto.Body.String())
	assert.Equal(t, "application/proto", wProto.Header().Get("Content-Type"))

	var pbResp mpiv1.ReassignPatientRecordsResponse
	require.NoError(t, proto.Unmarshal(wProto.Body.Bytes(), &pbResp))
	assert.Equal(t, int64(2), pbResp.GetMovedResources()) // pat-1 + obs-1
	assert.GreaterOrEqual(t, pbResp.GetMovedRows(), int64(2))

	// 2. ConnectRPC application/json with OperatorCrossTenant + PlatformTenant grant moving remaining src-2 on t1.
	jsonBody, err := protojson.Marshal(&mpiv1.ReassignPatientRecordsRequest{
		TenantId:              "t1",
		FromPatientId:         "apid-from",
		ToPatientId:           "apid-to",
		OriginSourceRecordIds: []string{"src-2"},
		PublicationGeneration: 301,
	})
	require.NoError(t, err)

	crossTenantAdmin := &auth.SecurityContext{
		Subject:             "platform-ops",
		PlatformTenant:      "platform",
		OperatorCrossTenant: true,
		TenantGrants: map[string]*auth.TenantGrant{
			"platform": {
				Roles:  []string{"system-admin"},
				Scopes: auth.ParseScopes("system/*.cruds"),
			},
		},
	}
	wJSON := doReassignConnectReq(t, router, crossTenantAdmin, "application/json", jsonBody)
	require.Equal(t, http.StatusOK, wJSON.Code, wJSON.Body.String())
	assert.Equal(t, "application/json", wJSON.Header().Get("Content-Type"))

	var jsonResp mpiv1.ReassignPatientRecordsResponse
	require.NoError(t, protojson.Unmarshal(wJSON.Body.Bytes(), &jsonResp))
	assert.Equal(t, int64(1), jsonResp.GetMovedResources()) // obs-2

	// 3. FHIR POST /fhir/r4/t2/Patient/$reassign-patient using system-admin + OperatorCrossTenant.
	fhirBody, err := json.Marshal(map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "fromPatientId", "valueString": "apid-from"},
			{"name": "toPatientId", "valueString": "apid-to"},
			{"name": "originSourceRecordId", "valueString": "src-1"},
			{"name": "originSourceRecordId", "valueString": "src-2"},
			{"name": "publicationGeneration", "valueInteger": 400},
		},
	})
	require.NoError(t, err)

	wFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t2/Patient/$reassign-patient", crossTenantAdmin, fhirBody, "application/fhir+json")
	require.Equal(t, http.StatusOK, wFHIR.Code, wFHIR.Body.String())

	var outParams map[string]any
	require.NoError(t, json.Unmarshal(wFHIR.Body.Bytes(), &outParams))
	assert.Equal(t, "Parameters", outParams["resourceType"])
	paramsList, _ := outParams["parameter"].([]any)
	paramMap := make(map[string]any, len(paramsList))
	for _, rawP := range paramsList {
		if pm, ok := rawP.(map[string]any); ok {
			if name, ok := pm["name"].(string); ok {
				paramMap[name] = pm
			}
		}
	}
	movedResParam, _ := paramMap["movedResources"].(map[string]any)
	assert.Equal(t, float64(3), movedResParam["valueInteger"])

	// 4. Verify AuditEvents recorded for both t1 (ConnectRPC) and t2 (FHIR).
	ctx := context.Background()
	t1Audits, _, err := srv.Store().QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t1", SubtypeCode: "reassign-patient"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(t1Audits), 2)
	assert.Equal(t, "apid-to", t1Audits[0].AgentPatient)

	t2Audits, _, err := srv.Store().QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t2", SubtypeCode: "reassign-patient"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(t2Audits), 1)
	assert.True(t, t2Audits[0].OperatorCrossTenant)

	// 5. Validation errors: same from/to -> 400.
	badReqBody, _ := protojson.Marshal(&mpiv1.ReassignPatientRecordsRequest{
		TenantId:      "t1",
		FromPatientId: "apid-same",
		ToPatientId:   "apid-same",
	})
	wBad := doReassignConnectReq(t, router, workloadCtx, "application/json", badReqBody)
	assert.Equal(t, http.StatusBadRequest, wBad.Code)
}

func TestPatientReassign_NotImplementedOnSQLiteBackend(t *testing.T) {
	st := sqlite.New(nil)
	_, router := setupReassignServer(t, st, server.SecurityPolicy{
		TrustedIngestionRoles: []string{"system-admin"},
	})

	adminCtx := &auth.SecurityContext{
		Subject:  "admin-1",
		TenantId: "t1",
		Roles:    []string{"system-admin"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}

	connectBody, err := protojson.Marshal(&mpiv1.ReassignPatientRecordsRequest{
		TenantId:      "t1",
		FromPatientId: "apid-a",
		ToPatientId:   "apid-b",
	})
	require.NoError(t, err)

	wConnect := doReassignConnectReq(t, router, adminCtx, "application/json", connectBody)
	assert.Equal(t, http.StatusNotImplemented, wConnect.Code, wConnect.Body.String())

	fhirBody, err := json.Marshal(map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "fromPatientId", "valueString": "apid-a"},
			{"name": "toPatientId", "valueString": "apid-b"},
		},
	})
	require.NoError(t, err)

	wFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient/$reassign-patient", adminCtx, fhirBody, "application/fhir+json")
	assert.Equal(t, http.StatusNotImplemented, wFHIR.Code, wFHIR.Body.String())
}

func doRefreshConnectReq(
	t *testing.T,
	router http.Handler,
	secCtx *auth.SecurityContext,
	contentType string,
	body []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/flint.mpi.v1.PatientReassignmentService/RefreshAnalyticsViews", bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if secCtx != nil {
		req = req.WithContext(auth.WithSecurityContext(req.Context(), secCtx))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRefreshAnalyticsViews_AuthAndTenantIsolation(t *testing.T) {
	ds := doris.New(nil)

	// Intentionally keep RequireCanonicalAPID=false to confirm fail-closed auth never bypasses.
	policy := server.SecurityPolicy{
		RequireCanonicalAPID:  false,
		RequireTenantClaim:    true,
		TrustedIngestionRoles: []string{"system-admin", "tenant-workload"},
	}
	_, router := setupReassignServer(t, ds, policy)

	connectJSONBody, err := protojson.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
	})
	require.NoError(t, err)

	// 1. 401 Unauthenticated on both endpoints.
	wUnauthConnect := doRefreshConnectReq(t, router, nil, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusUnauthorized, wUnauthConnect.Code, wUnauthConnect.Body.String())

	wUnauthFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", nil, nil, "application/fhir+json")
	assert.Equal(t, http.StatusUnauthorized, wUnauthFHIR.Code, wUnauthFHIR.Body.String())

	// 2. 403 Forbidden for non-trusted role (clinician with system/*.cruds).
	clinician := &auth.SecurityContext{
		Subject:  "clinician-1",
		TenantId: "t1",
		Roles:    []string{"clinician"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}
	wClinConnect := doRefreshConnectReq(t, router, clinician, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wClinConnect.Code, wClinConnect.Body.String())

	wClinFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", clinician, nil, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wClinFHIR.Code, wClinFHIR.Body.String())

	// 3. 403 Forbidden for patient-restricted token even if it carries system-admin role.
	patientRestricted := &auth.SecurityContext{
		Subject:   "patient-sub",
		TenantId:  "t1",
		PatientId: "pat-1",
		Roles:     []string{"system-admin"},
		Scopes:    auth.ParseScopes("patient/*.cruds"),
	}
	wPatConnect := doRefreshConnectReq(t, router, patientRestricted, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wPatConnect.Code, wPatConnect.Body.String())

	wPatFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", patientRestricted, nil, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wPatFHIR.Code, wPatFHIR.Body.String())

	// 4. 403 Forbidden for cross-tenant mismatch.
	otherTenantAdmin := &auth.SecurityContext{
		Subject:  "worker-t2",
		TenantId: "t2",
		Roles:    []string{"tenant-workload"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}
	wCrossConnect := doRefreshConnectReq(t, router, otherTenantAdmin, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wCrossConnect.Code, wCrossConnect.Body.String())

	wCrossFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", otherTenantAdmin, nil, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wCrossFHIR.Code, wCrossFHIR.Body.String())

	// 5. 403 Forbidden when RequireTenantClaim=true and token has no tenant_id or tenant_grants.
	noTenantAdmin := &auth.SecurityContext{
		Subject: "worker-no-tenant",
		Roles:   []string{"system-admin"},
		Scopes:  auth.ParseScopes("system/*.cruds"),
	}
	wNoTenConnect := doRefreshConnectReq(t, router, noTenantAdmin, "application/json", connectJSONBody)
	assert.Equal(t, http.StatusForbidden, wNoTenConnect.Code, wNoTenConnect.Body.String())

	wNoTenFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", noTenantAdmin, nil, "application/fhir+json")
	assert.Equal(t, http.StatusForbidden, wNoTenFHIR.Code, wNoTenFHIR.Body.String())
}

func TestRefreshAnalyticsViews_ConnectAndFHIROperations(t *testing.T) {
	var clockMu sync.Mutex
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	ds := doris.New(
		nil,
		doris.WithTenantIsolation(doris.TenantIsolationDatabase),
		doris.WithAnalyticsRefreshCooldown(15*time.Second),
		doris.WithAnalyticsRefreshClock(clock),
	)

	srv, router := setupReassignServer(t, ds, server.SecurityPolicy{
		RequireCanonicalAPID: false,
		RequireTenantClaim:   true,
	})

	workloadT1 := &auth.SecurityContext{
		Subject:  "mpi-worker",
		TenantId: "t1",
		Roles:    []string{"tenant-workload"},
	}

	// 1. ConnectRPC application/proto with out-of-order subset -> returned and executed in DAG order.
	pbReqBytes, err := proto.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
		Views:    []string{"mv_fhir_patient_clinical_summary", "mv_fhir_enriched_conditions"},
	})
	require.NoError(t, err)

	wProto := doRefreshConnectReq(t, router, workloadT1, "application/proto", pbReqBytes)
	require.Equal(t, http.StatusOK, wProto.Code, wProto.Body.String())
	assert.Equal(t, "application/proto", wProto.Header().Get("Content-Type"))

	var pbResp mpiv1.RefreshAnalyticsViewsResponse
	require.NoError(t, proto.Unmarshal(wProto.Body.Bytes(), &pbResp))
	assert.False(t, pbResp.GetSkippedDebounced())
	assert.Equal(t, []string{"mv_fhir_enriched_conditions", "mv_fhir_patient_clinical_summary"}, pbResp.GetRefreshedViews())
	var refreshStmts []string
	for _, st := range ds.ExecutedStatements() {
		if strings.HasPrefix(st, "REFRESH MATERIALIZED VIEW ") {
			refreshStmts = append(refreshStmts, st)
		}
	}
	assert.Equal(t, []string{
		"REFRESH MATERIALIZED VIEW `tenant_t1`.`mv_fhir_enriched_conditions` AUTO",
		"REFRESH MATERIALIZED VIEW `tenant_t1`.`mv_fhir_patient_clinical_summary` AUTO",
	}, refreshStmts)

	// 2. ConnectRPC application/x-protobuf within cooldown -> debounced.
	advance(5 * time.Second)
	wDebounced := doRefreshConnectReq(t, router, workloadT1, "application/x-protobuf", pbReqBytes)
	require.Equal(t, http.StatusOK, wDebounced.Code, wDebounced.Body.String())
	var debResp mpiv1.RefreshAnalyticsViewsResponse
	require.NoError(t, proto.Unmarshal(wDebounced.Body.Bytes(), &debResp))
	assert.True(t, debResp.GetSkippedDebounced())
	assert.Empty(t, debResp.GetRefreshedViews())

	// 3. ConnectRPC application/json with force=true bypasses cooldown and refreshes all 3 in DAG order.
	jsonForceBody, err := protojson.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
		Force:    true,
	})
	require.NoError(t, err)
	wForceJSON := doRefreshConnectReq(t, router, workloadT1, "application/json", jsonForceBody)
	require.Equal(t, http.StatusOK, wForceJSON.Code, wForceJSON.Body.String())
	assert.Equal(t, "application/json", wForceJSON.Header().Get("Content-Type"))

	var jsonResp mpiv1.RefreshAnalyticsViewsResponse
	require.NoError(t, protojson.Unmarshal(wForceJSON.Body.Bytes(), &jsonResp))
	assert.False(t, jsonResp.GetSkippedDebounced())
	assert.Equal(t, []string{
		"mv_fhir_enriched_conditions",
		"mv_fhir_enriched_observations",
		"mv_fhir_patient_clinical_summary",
	}, jsonResp.GetRefreshedViews())

	// 4. Invalid view name -> 400 on ConnectRPC & FHIR.
	badConnectBody, _ := protojson.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
		Views:    []string{"mv_nonexistent; DROP TABLE x"},
		Force:    true,
	})
	wBadConnect := doRefreshConnectReq(t, router, workloadT1, "application/json", badConnectBody)
	assert.Equal(t, http.StatusBadRequest, wBadConnect.Code, wBadConnect.Body.String())

	badFHIRBody, _ := json.Marshal(map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "view", "valueString": "invalid_view"},
			{"name": "force", "valueBoolean": true},
		},
	})
	wBadFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", workloadT1, badFHIRBody, "application/fhir+json")
	assert.Equal(t, http.StatusBadRequest, wBadFHIR.Code, wBadFHIR.Body.String())

	badResourceBody, _ := json.Marshal(map[string]any{"resourceType": "Patient"})
	wBadResource := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", workloadT1, badResourceBody, "application/fhir+json")
	assert.Equal(t, http.StatusBadRequest, wBadResource.Code, wBadResource.Body.String())

	// 5. FHIR POST /fhir/r4/t2/$refresh-analytics-views with empty body using OperatorCrossTenant.
	crossTenantAdmin := &auth.SecurityContext{
		Subject:             "platform-ops",
		PlatformTenant:      "platform",
		OperatorCrossTenant: true,
		TenantGrants: map[string]*auth.TenantGrant{
			"platform": {
				Roles:  []string{"system-admin"},
				Scopes: auth.ParseScopes("system/*.cruds"),
			},
		},
	}
	wFHIREmpty := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t2/$refresh-analytics-views", crossTenantAdmin, nil, "application/fhir+json")
	require.Equal(t, http.StatusOK, wFHIREmpty.Code, wFHIREmpty.Body.String())

	var outParams map[string]any
	require.NoError(t, json.Unmarshal(wFHIREmpty.Body.Bytes(), &outParams))
	assert.Equal(t, "Parameters", outParams["resourceType"])
	var gotViews []string
	var gotSkipped *bool
	for _, rawP := range outParams["parameter"].([]any) {
		pm := rawP.(map[string]any)
		switch pm["name"] {
		case "refreshedView":
			gotViews = append(gotViews, pm["valueString"].(string))
		case "skippedDebounced":
			b := pm["valueBoolean"].(bool)
			gotSkipped = &b
		}
	}
	assert.Equal(t, []string{
		"mv_fhir_enriched_conditions",
		"mv_fhir_enriched_observations",
		"mv_fhir_patient_clinical_summary",
	}, gotViews)
	require.NotNil(t, gotSkipped)
	assert.False(t, *gotSkipped)

	// 6. FHIR POST /fhir/r4/t2/$refresh-analytics-views within cooldown -> debounced Parameters response.
	wFHIRDebounced := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t2/$refresh-analytics-views", crossTenantAdmin, nil, "application/fhir+json")
	require.Equal(t, http.StatusOK, wFHIRDebounced.Code, wFHIRDebounced.Body.String())
	var outDebounced map[string]any
	require.NoError(t, json.Unmarshal(wFHIRDebounced.Body.Bytes(), &outDebounced))
	debParams := outDebounced["parameter"].([]any)
	require.Len(t, debParams, 1)
	assert.Equal(t, "skippedDebounced", debParams[0].(map[string]any)["name"])
	assert.Equal(t, true, debParams[0].(map[string]any)["valueBoolean"])

	// 7. FHIR POST with Parameters view + force=true bypasses cooldown on t2.
	fhirForceBody, _ := json.Marshal(map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "view", "valueString": "mv_fhir_enriched_observations"},
			{"name": "force", "valueBoolean": true},
		},
	})
	wFHIRForce := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t2/$refresh-analytics-views", crossTenantAdmin, fhirForceBody, "application/fhir+json")
	require.Equal(t, http.StatusOK, wFHIRForce.Code, wFHIRForce.Body.String())
	var outForce map[string]any
	require.NoError(t, json.Unmarshal(wFHIRForce.Body.Bytes(), &outForce))
	forceParams := outForce["parameter"].([]any)
	require.Len(t, forceParams, 2)
	assert.Equal(t, "mv_fhir_enriched_observations", forceParams[0].(map[string]any)["valueString"])
	assert.Equal(t, false, forceParams[1].(map[string]any)["valueBoolean"])

	// 8. Verify AuditEvents recorded with SubtypeCode "refresh-analytics-views" for both ConnectRPC (t1) and FHIR (t2).
	ctx := context.Background()
	t1Audits, _, err := srv.Store().QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t1", SubtypeCode: "refresh-analytics-views"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(t1Audits), 3)

	t2Audits, _, err := srv.Store().QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t2", SubtypeCode: "refresh-analytics-views"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(t2Audits), 3)
	assert.True(t, t2Audits[0].OperatorCrossTenant)
}

func TestRefreshAnalyticsViews_NoOpOnSQLiteBackend(t *testing.T) {
	st := sqlite.New(nil)
	_, router := setupReassignServer(t, st, server.SecurityPolicy{
		TrustedIngestionRoles: []string{"system-admin"},
	})

	adminCtx := &auth.SecurityContext{
		Subject:  "admin-1",
		TenantId: "t1",
		Roles:    []string{"system-admin"},
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}

	connectBody, err := protojson.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
	})
	require.NoError(t, err)

	wConnect := doRefreshConnectReq(t, router, adminCtx, "application/json", connectBody)
	require.Equal(t, http.StatusOK, wConnect.Code, wConnect.Body.String())
	var jsonResp mpiv1.RefreshAnalyticsViewsResponse
	require.NoError(t, protojson.Unmarshal(wConnect.Body.Bytes(), &jsonResp))
	assert.Empty(t, jsonResp.GetRefreshedViews())
	assert.False(t, jsonResp.GetSkippedDebounced())

	wFHIR := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$refresh-analytics-views", adminCtx, nil, "application/fhir+json")
	require.Equal(t, http.StatusOK, wFHIR.Code, wFHIR.Body.String())

	// Even on SQLite, invalid view names must be rejected with 400.
	badBody, _ := protojson.Marshal(&mpiv1.RefreshAnalyticsViewsRequest{
		TenantId: "t1",
		Views:    []string{"bad_view"},
	})
	wBad := doRefreshConnectReq(t, router, adminCtx, "application/json", badBody)
	assert.Equal(t, http.StatusBadRequest, wBad.Code, wBad.Body.String())
}
