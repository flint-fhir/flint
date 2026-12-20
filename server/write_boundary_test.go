package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/flint-fhir/flint/fhirkit/stream"
	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/sqlite"
	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
)

func setupWriteBoundaryServer(t *testing.T, policy server.SecurityPolicy) (*server.Server, http.Handler) {
	t.Helper()
	st := sqlite.New(nil)
	srv := server.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	srv.SetSecurityPolicy(policy)
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.Handler()
}

func doBoundaryReq(t *testing.T, router http.Handler, method, path string, secCtx *auth.SecurityContext, body any, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		case []byte:
			buf.Write(v)
		default:
			raw, err := json.Marshal(v)
			require.NoError(t, err)
			buf.Write(raw)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if contentType == "" {
		contentType = "application/fhir+json"
	}
	req.Header.Set("Content-Type", contentType)
	if secCtx != nil {
		req = req.WithContext(auth.WithSecurityContext(req.Context(), secCtx))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func testIngestionSecCtx(tenant string, roles ...string) *auth.SecurityContext {
	return &auth.SecurityContext{
		Subject:  "worker-sub",
		TenantId: tenant,
		Roles:    roles,
		Scopes:   auth.ParseScopes("system/*.cruds"),
	}
}

func testUserSecCtx(tenant string, roles ...string) *auth.SecurityContext {
	return &auth.SecurityContext{
		Subject:  "clinician-1",
		TenantId: tenant,
		Roles:    roles,
		Scopes:   auth.ParseScopes("user/*.cruds"),
	}
}

func TestWriteBoundary_CreateUpdatePatchAndConditional(t *testing.T) {
	policy := server.SecurityPolicy{
		RequireCanonicalAPID:   true,
		TrustedIngestionRoles:  []string{"system-admin", "tenant-workload", "fhir:write"},
		AzraOwnedWritableTypes: []string{"ResearchStudy", "ResearchSubject", "Consent", "Flag"},
	}
	srv, router := setupWriteBoundaryServer(t, policy)

	// Seed a legacy Patient WITHOUT urn:azra:apid (unauthenticated write bypasses guard when RequireAuth=false).
	wNoAPID := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", nil, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-no-apid",
		"name":         []map[string]any{{"family": "Legacy"}},
	}, "")
	require.Equal(t, http.StatusCreated, wNoAPID.Code, wNoAPID.Body.String())

	ingester := testIngestionSecCtx("t1", "fhir:write")
	clinician := testUserSecCtx("t1", "tenant-admin")

	// 1. Non-trusted role cannot create Patient or EHR clinical Observation (403 Forbidden).
	wForbiddenPat := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", clinician, map[string]any{
		"resourceType": "Patient",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-1"}},
	}, "")
	assert.Equal(t, http.StatusForbidden, wForbiddenPat.Code, wForbiddenPat.Body.String())

	wForbiddenObs := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Observation", clinician, map[string]any{
		"resourceType": "Observation",
		"status":       "final",
		"code":         map[string]any{"text": "WBC"},
		"subject":      map[string]any{"reference": "Patient/pat-no-apid"},
	}, "")
	assert.Equal(t, http.StatusForbidden, wForbiddenObs.Code, wForbiddenObs.Body.String())

	// 2. Trusted role creating Patient without urn:azra:apid -> 422 Unprocessable Entity.
	wMissingAPID := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", ingester, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-bad",
		"name":         []map[string]any{{"family": "NoAPID"}},
	}, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wMissingAPID.Code, wMissingAPID.Body.String())

	// 3. Trusted role creating Patient with urn:azra:apid -> 201 Created.
	wValidPat := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", ingester, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-with-apid",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-100"}},
		"name":         []map[string]any{{"family": "Canonical"}},
	}, "")
	require.Equal(t, http.StatusCreated, wValidPat.Code, wValidPat.Body.String())

	// 4. Azra-owned ResearchStudy (non-patient-scoped) succeeds for clinician without Patient ref.
	wStudy := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/ResearchStudy", clinician, map[string]any{
		"resourceType": "ResearchStudy",
		"id":           "study-1",
		"status":       "active",
		"title":        "Oncology Trial",
	}, "")
	require.Equal(t, http.StatusCreated, wStudy.Code, wStudy.Body.String())

	// 5. Azra-owned patient-scoped types (ResearchSubject, Consent, Flag) require existing Patient with APID.
	for _, tc := range []struct {
		name       string
		resType    string
		payloadBad map[string]any
		payloadOK  map[string]any
	}{
		{
			name:    "ResearchSubject individual",
			resType: "ResearchSubject",
			payloadBad: map[string]any{
				"resourceType": "ResearchSubject",
				"status":       "on-study",
				"study":        map[string]any{"reference": "ResearchStudy/study-1"},
				"individual":   map[string]any{"reference": "Patient/pat-no-apid"},
			},
			payloadOK: map[string]any{
				"resourceType": "ResearchSubject",
				"id":           "subj-1",
				"status":       "on-study",
				"study":        map[string]any{"reference": "ResearchStudy/study-1"},
				"individual":   map[string]any{"reference": "Patient/pat-with-apid"},
			},
		},
		{
			name:    "Consent patient",
			resType: "Consent",
			payloadBad: map[string]any{
				"resourceType": "Consent",
				"status":       "active",
				"scope":        map[string]any{"text": "research"},
				"category":     []map[string]any{{"text": "research"}},
				"patient":      map[string]any{"reference": "Patient/missing-pat"},
			},
			payloadOK: map[string]any{
				"resourceType": "Consent",
				"id":           "consent-1",
				"status":       "active",
				"scope":        map[string]any{"text": "research"},
				"category":     []map[string]any{{"text": "research"}},
				"patient":      map[string]any{"reference": "Patient/pat-with-apid"},
			},
		},
		{
			name:    "Flag subject",
			resType: "Flag",
			payloadBad: map[string]any{
				"resourceType": "Flag",
				"status":       "active",
				"code":         map[string]any{"text": "Eligible"},
			},
			payloadOK: map[string]any{
				"resourceType": "Flag",
				"id":           "flag-1",
				"status":       "active",
				"code":         map[string]any{"text": "Eligible"},
				"subject":      map[string]any{"reference": "Patient/pat-with-apid"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wBad := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/"+tc.resType, clinician, tc.payloadBad, "")
			assert.Equal(t, http.StatusUnprocessableEntity, wBad.Code, wBad.Body.String())

			wOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/"+tc.resType, clinician, tc.payloadOK, "")
			assert.Equal(t, http.StatusCreated, wOK.Code, wOK.Body.String())
		})
	}

	// 6. Task (`for`) and Coverage (`beneficiary`) also enforce Patient APID.
	wTaskBad := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Task", ingester, map[string]any{
		"resourceType": "Task",
		"status":       "requested",
		"intent":       "order",
		"for":          map[string]any{"reference": "Patient/pat-no-apid"},
	}, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wTaskBad.Code, wTaskBad.Body.String())

	wTaskOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Task", ingester, map[string]any{
		"resourceType": "Task",
		"id":           "task-1",
		"status":       "requested",
		"intent":       "order",
		"for":          map[string]any{"reference": "Patient/pat-with-apid"},
	}, "")
	assert.Equal(t, http.StatusCreated, wTaskOK.Code, wTaskOK.Body.String())

	// 7. handleUpdate (PUT): non-trusted role 403 on Observation; Patient PUT without APID -> 422.
	wPutForbidden := doBoundaryReq(t, router, http.MethodPut, "/fhir/r4/t1/Observation/obs-1", clinician, map[string]any{
		"resourceType": "Observation",
		"id":           "obs-1",
		"status":       "final",
		"code":         map[string]any{"text": "BP"},
		"subject":      map[string]any{"reference": "Patient/pat-with-apid"},
	}, "")
	assert.Equal(t, http.StatusForbidden, wPutForbidden.Code)

	wPutNoAPID := doBoundaryReq(t, router, http.MethodPut, "/fhir/r4/t1/Patient/pat-with-apid", ingester, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-with-apid",
		"name":         []map[string]any{{"family": "Stripped"}},
	}, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wPutNoAPID.Code)

	// 8. handlePatch (PATCH): non-trusted 403 on Observation; JSON-Patch removing urn:azra:apid -> 422; preserving -> 200.
	wPatchForbidden := doBoundaryReq(t, router, http.MethodPatch, "/fhir/r4/t1/Observation/obs-1", clinician,
		`[{"op":"replace","path":"/status","value":"amended"}]`, "application/json-patch+json")
	assert.Equal(t, http.StatusForbidden, wPatchForbidden.Code)

	wPatchRemoveAPID := doBoundaryReq(t, router, http.MethodPatch, "/fhir/r4/t1/Patient/pat-with-apid", ingester,
		`[{"op":"remove","path":"/identifier"}]`, "application/json-patch+json")
	assert.Equal(t, http.StatusUnprocessableEntity, wPatchRemoveAPID.Code, wPatchRemoveAPID.Body.String())

	wPatchOK := doBoundaryReq(t, router, http.MethodPatch, "/fhir/r4/t1/Patient/pat-with-apid", ingester,
		`[{"op":"replace","path":"/name/0/family","value":"UpdatedCanonical"}]`, "application/json-patch+json")
	assert.Equal(t, http.StatusOK, wPatchOK.Code, wPatchOK.Body.String())

	// 9. handleConditionalUpdate & handleConditionalPatch
	wCondPutForbidden := doBoundaryReq(t, router, http.MethodPut, "/fhir/r4/t1/Observation?code=BP", clinician, map[string]any{
		"resourceType": "Observation",
		"status":       "final",
		"code":         map[string]any{"text": "BP"},
		"subject":      map[string]any{"reference": "Patient/pat-with-apid"},
	}, "")
	assert.Equal(t, http.StatusForbidden, wCondPutForbidden.Code)

	wCondPutNoAPID := doBoundaryReq(t, router, http.MethodPut, "/fhir/r4/t1/Patient?identifier=urn:azra:apid|apid-100", ingester, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "MissingAPID"}},
	}, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wCondPutNoAPID.Code)

	wCondPutObsOK := doBoundaryReq(t, router, http.MethodPut, "/fhir/r4/t1/Observation?code=BP", ingester, map[string]any{
		"resourceType": "Observation",
		"status":       "final",
		"code":         map[string]any{"coding": []map[string]any{{"code": "BP"}}},
		"subject":      map[string]any{"reference": "Patient/pat-with-apid"},
	}, "")
	assert.Equal(t, http.StatusCreated, wCondPutObsOK.Code, wCondPutObsOK.Body.String())

	wCondPatchForbidden := doBoundaryReq(t, router, http.MethodPatch, "/fhir/r4/t1/Observation?code=BP", clinician,
		`[{"op":"replace","path":"/status","value":"amended"}]`, "application/json-patch+json")
	assert.Equal(t, http.StatusForbidden, wCondPatchForbidden.Code)

	wCondPatchRemoveAPID := doBoundaryReq(t, router, http.MethodPatch, "/fhir/r4/t1/Patient?identifier=urn:azra:apid|apid-100", ingester,
		`[{"op":"remove","path":"/identifier"}]`, "application/json-patch+json")
	assert.Equal(t, http.StatusUnprocessableEntity, wCondPatchRemoveAPID.Code, wCondPatchRemoveAPID.Body.String())

	// 10. Empty TrustedIngestionRoles falls back to system/* write scope check.
	srv.SetSecurityPolicy(server.SecurityPolicy{
		RequireCanonicalAPID:   true,
		AzraOwnedWritableTypes: []string{"ResearchStudy"},
	})
	userWithPatScope := &auth.SecurityContext{
		Subject:  "human-1",
		TenantId: "t1",
		Scopes:   auth.ParseScopes("user/Patient.cruds"),
	}
	wUserNoSys := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", userWithPatScope, map[string]any{
		"resourceType": "Patient",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-200"}},
	}, "")
	assert.Equal(t, http.StatusForbidden, wUserNoSys.Code)

	sysScopeCaller := &auth.SecurityContext{
		Subject:  "sys-client",
		TenantId: "t1",
		Scopes:   auth.ParseScopes("system/Patient.cu"),
	}
	wSysOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", sysScopeCaller, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-sys-scope",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-sys-1"}},
	}, "")
	assert.Equal(t, http.StatusCreated, wSysOK.Code, wSysOK.Body.String())

	// PrincipalId match + TenantGrants role matching
	srv.SetSecurityPolicy(policy)
	principalCaller := &auth.SecurityContext{
		Subject:     "opaque-sub-2",
		PrincipalId: "tenant-workload",
		TenantId:    "t1",
		Scopes:      auth.ParseScopes("system/*.cruds"),
	}
	wPrincipalOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", principalCaller, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-principal",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-principal-1"}},
	}, "")
	assert.Equal(t, http.StatusCreated, wPrincipalOK.Code, wPrincipalOK.Body.String())

	// TenantGrants + PrincipalId role matching
	tenantGrantCaller := &auth.SecurityContext{
		Subject:  "opaque-sub",
		TenantId: "t1",
		TenantGrants: map[string]*auth.TenantGrant{
			"t1": {
				Roles:  []string{"tenant-workload"},
				Scopes: auth.ParseScopes("system/*.cruds"),
			},
		},
		Scopes: auth.ParseScopes("system/*.cruds"),
	}
	srv.SetSecurityPolicy(policy)
	wGrantOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/Patient", tenantGrantCaller, map[string]any{
		"resourceType": "Patient",
		"id":           "pat-grant",
		"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-300"}},
	}, "")
	assert.Equal(t, http.StatusCreated, wGrantOK.Code, wGrantOK.Body.String())
}

func TestWriteBoundary_BundleTransactionAndBatch(t *testing.T) {
	policy := server.SecurityPolicy{
		RequireCanonicalAPID:   true,
		TrustedIngestionRoles:  []string{"tenant-workload"},
		AzraOwnedWritableTypes: []string{"ResearchStudy", "ResearchSubject", "Consent", "Flag"},
	}
	_, router := setupWriteBoundaryServer(t, policy)
	ingester := testIngestionSecCtx("t1", "tenant-workload")
	clinician := testUserSecCtx("t1", "tenant-admin")

	// 1. Transaction Bundle: POST Patient (with urn:azra:apid) + POST Observation referencing urn:uuid:... -> 200 OK.
	txValid := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"fullUrl": "urn:uuid:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
				"resource": map[string]any{
					"resourceType": "Patient",
					"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-tx-1"}},
					"name":         []map[string]any{{"family": "TxPat"}},
				},
				"request": map[string]any{"method": "POST", "url": "Patient"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "Glucose"},
					"subject":      map[string]any{"reference": "urn:uuid:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
		},
	}
	wTxOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", ingester, txValid, "")
	require.Equal(t, http.StatusOK, wTxOK.Code, wTxOK.Body.String())

	// 2. Transaction Bundle: PUT Patient/tx-pat-2 (with urn:azra:apid) + POST Flag referencing Patient/tx-pat-2 -> 200 OK.
	txPutFirst := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"resource": map[string]any{
					"resourceType": "Patient",
					"id":           "tx-pat-2",
					"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-tx-2"}},
				},
				"request": map[string]any{"method": "PUT", "url": "Patient/tx-pat-2"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Flag",
					"status":       "active",
					"code":         map[string]any{"text": "Watch"},
					"subject":      map[string]any{"reference": "Patient/tx-pat-2"},
				},
				"request": map[string]any{"method": "POST", "url": "Flag"},
			},
		},
	}
	wTxPut := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", ingester, txPutFirst, "")
	require.Equal(t, http.StatusOK, wTxPut.Code, wTxPut.Body.String())

	// 3. Transaction Bundle: Patient WITHOUT urn:azra:apid -> 422 Unprocessable Entity.
	txNoAPID := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"fullUrl": "urn:uuid:bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
				"resource": map[string]any{
					"resourceType": "Patient",
					"name":         []map[string]any{{"family": "NoAPID"}},
				},
				"request": map[string]any{"method": "POST", "url": "Patient"},
			},
		},
	}
	wTxNoAPID := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", ingester, txNoAPID, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wTxNoAPID.Code, wTxNoAPID.Body.String())

	// 4. Transaction Bundle: Observation referencing missing Patient -> 422.
	txMissingPat := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "WBC"},
					"subject":      map[string]any{"reference": "Patient/does-not-exist"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
		},
	}
	wTxMissing := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", ingester, txMissingPat, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wTxMissing.Code, wTxMissing.Body.String())

	// 5. Transaction Bundle: clinician writing Observation -> 403 Forbidden.
	wTxForbidden := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", clinician, txMissingPat, "")
	assert.Equal(t, http.StatusForbidden, wTxForbidden.Code, wTxForbidden.Body.String())

	// 5b. Transaction Bundle: DELETE Patient in same transaction invalidates Observation referencing that Patient -> 422.
	txDeletePat := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"request": map[string]any{"method": "DELETE", "url": "Patient/tx-pat-2"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "WBC"},
					"subject":      map[string]any{"reference": "Patient/tx-pat-2"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
		},
	}
	wTxDelPat := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", ingester, txDeletePat, "")
	assert.Equal(t, http.StatusUnprocessableEntity, wTxDelPat.Code, wTxDelPat.Body.String())

	// 6. Batch Bundle: mixed entry outcomes (ResearchStudy 201, Observation by clinician 403, Flag missing Patient 422).
	batch := map[string]any{
		"resourceType": "Bundle",
		"type":         "batch",
		"entry": []map[string]any{
			{
				"resource": map[string]any{
					"resourceType": "ResearchStudy",
					"status":       "active",
					"title":        "Batch Trial",
				},
				"request": map[string]any{"method": "POST", "url": "ResearchStudy"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "HR"},
					"subject":      map[string]any{"reference": "Patient/tx-pat-2"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Flag",
					"status":       "active",
					"code":         map[string]any{"text": "Alert"},
					"subject":      map[string]any{"reference": "Patient/missing-batch"},
				},
				"request": map[string]any{"method": "POST", "url": "Flag"},
			},
		},
	}
	wBatch := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1", clinician, batch, "")
	require.Equal(t, http.StatusOK, wBatch.Code, wBatch.Body.String())
	var batchResp map[string]any
	require.NoError(t, json.Unmarshal(wBatch.Body.Bytes(), &batchResp))
	entries := batchResp["entry"].([]any)
	require.Len(t, entries, 3)
	assert.Equal(t, "201 Created", entries[0].(map[string]any)["response"].(map[string]any)["status"])
	assert.Contains(t, entries[1].(map[string]any)["response"].(map[string]any)["status"], "403")
	assert.Contains(t, entries[2].(map[string]any)["response"].(map[string]any)["status"], "422")
}

func TestWriteBoundary_ImportPaths(t *testing.T) {
	policy := server.SecurityPolicy{
		RequireCanonicalAPID:   true,
		TrustedIngestionRoles:  []string{"tenant-workload"},
		AzraOwnedWritableTypes: []string{"ResearchStudy"},
	}
	_, router := setupWriteBoundaryServer(t, policy)
	ingester := testIngestionSecCtx("t1", "tenant-workload")
	clinician := testUserSecCtx("t1", "tenant-admin")

	// NDJSON $import: inline content runs synchronously; errors return 400 OperationOutcome, success returns 200/202.
	ndjsonPatientNoAPID := `{"resourceType":"Patient","id":"imp-no-apid","name":[{"family":"Imp"}]}`
	postInlineImport := func(secCtx *auth.SecurityContext, resType, ndjson string) *httptest.ResponseRecorder {
		return doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$import", secCtx, map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "inputFormat", "valueCode": "application/fhir+ndjson"},
				{
					"name": "input",
					"part": []map[string]any{
						{"name": "type", "valueCode": resType},
						{"name": "content", "valueString": ndjson},
					},
				},
			},
		}, "")
	}

	// Non-trusted role fails Patient import
	wImp1 := postInlineImport(clinician, "Patient", ndjsonPatientNoAPID)
	assert.Equal(t, http.StatusBadRequest, wImp1.Code, wImp1.Body.String())
	assert.Contains(t, wImp1.Body.String(), "write boundary")

	// Trusted role fails Patient without APID
	wImp2 := postInlineImport(ingester, "Patient", ndjsonPatientNoAPID)
	assert.Equal(t, http.StatusBadRequest, wImp2.Code, wImp2.Body.String())
	assert.Contains(t, wImp2.Body.String(), "urn:azra:apid")

	// Trusted role succeeds with Patient carrying APID + Observation referencing it
	ndjsonValidPat := `{"resourceType":"Patient","id":"imp-pat-1","identifier":[{"system":"urn:azra:apid","value":"apid-imp-1"}]}`
	wImp3 := postInlineImport(ingester, "Patient", ndjsonValidPat)
	require.Contains(t, []int{http.StatusOK, http.StatusAccepted}, wImp3.Code, wImp3.Body.String())

	ndjsonValidObs := `{"resourceType":"Observation","id":"imp-obs-1","status":"final","code":{"text":"HR"},"subject":{"reference":"Patient/imp-pat-1"}}`
	wImp4 := postInlineImport(ingester, "Observation", ndjsonValidObs)
	require.Contains(t, []int{http.StatusOK, http.StatusAccepted}, wImp4.Code, wImp4.Body.String())

	// Proto3 delimited $import path (`importSingleProtoResource`)
	var badDelimBuf bytes.Buffer
	pwBad := stream.NewProtoDelimWriter(&badDelimBuf)
	require.NoError(t, pwBad.WriteResource("Patient", &patpb.Patient{
		Id: &dtpb.Id{Value: "proto-no-apid"},
	}))

	wProtoBad := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$import", ingester, badDelimBuf.Bytes(), stream.ContentTypeProtoDelimited)
	assert.Equal(t, http.StatusBadRequest, wProtoBad.Code, wProtoBad.Body.String())
	assert.Contains(t, wProtoBad.Body.String(), "urn:azra:apid")

	// Non-trusted role on proto3 delimited $import also fails
	wProtoForbidden := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$import", clinician, badDelimBuf.Bytes(), stream.ContentTypeProtoDelimited)
	assert.Equal(t, http.StatusBadRequest, wProtoForbidden.Code, wProtoForbidden.Body.String())
	assert.Contains(t, wProtoForbidden.Body.String(), "write boundary")

	// Trusted role with valid APID on proto3 delimited $import succeeds
	var okDelimBuf bytes.Buffer
	pwOK := stream.NewProtoDelimWriter(&okDelimBuf)
	require.NoError(t, pwOK.WriteResource("Patient", &patpb.Patient{
		Id: &dtpb.Id{Value: "proto-with-apid"},
		Identifier: []*dtpb.Identifier{{
			System: &dtpb.Uri{Value: "urn:azra:apid"},
			Value:  &dtpb.String{Value: "apid-proto-1"},
		}},
	}))

	wProtoOK := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/t1/$import", ingester, okDelimBuf.Bytes(), stream.ContentTypeProtoDelimited)
	require.Equal(t, http.StatusOK, wProtoOK.Code, wProtoOK.Body.String())
	assert.Contains(t, wProtoOK.Body.String(), "Successfully imported 1 FHIR resource(s)")
}

func TestRemotePatientMatcher_ResolveMatcherTenantIDAndTokenSource(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	keyJSON, err := json.Marshal(map[string]string{
		"type":   "serviceaccount",
		"keyId":  "flint-k1",
		"userId": "flint-sa",
		"key":    string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})),
	})
	require.NoError(t, err)

	var (
		mu             sync.Mutex
		seenScopes     []string
		seenHTTPAuth   []string
		seenHTTPTenant []string
		seenHTTPSlug   []string
		seenBodyTenant []string
	)
	zitadelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		mu.Lock()
		seenScopes = append(seenScopes, r.Form.Get("scope"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "zitadel-tok-" + r.Form.Get("scope")[len(r.Form.Get("scope"))-4:],
			"expires_in":   300,
		})
	}))
	defer zitadelSrv.Close()

	mpiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req mpiv1.MatchPatientsRequest
		require.NoError(t, proto.Unmarshal(raw, &req))
		mu.Lock()
		seenHTTPAuth = append(seenHTTPAuth, r.Header.Get("Authorization"))
		seenHTTPTenant = append(seenHTTPTenant, r.Header.Get("X-Azra-Tenant-Id"))
		seenHTTPSlug = append(seenHTTPSlug, r.Header.Get("X-Azra-Tenant-Slug"))
		seenBodyTenant = append(seenBodyTenant, req.GetTenantId())
		mu.Unlock()

		out, _ := proto.Marshal(&mpiv1.MatchPatientsResponse{
			Candidates: []*mpiv1.MatchCandidate{
				{PatientId: "pat-1", Score: 0.98, MatchGrade: "certain", Source: "azra-mpi"},
			},
		})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(out)
	}))
	defer mpiSrv.Close()

	ts, err := mpi.NewZitadelTokenSource(mpi.ZitadelTokenSourceConfig{
		Issuer:     zitadelSrv.URL,
		Audience:   "387152372670922838",
		KeyJSON:    string(keyJSON),
		HTTPClient: zitadelSrv.Client(),
	})
	require.NoError(t, err)

	rm, err := mpi.NewRemoteMatcher(mpi.Config{
		Mode:        mpi.ModeConnect,
		Endpoint:    mpiSrv.URL,
		TokenSource: ts,
		TenantOrgMap: map[string]string{
			"slug-mapped": "org-from-map",
		},
	})
	require.NoError(t, err)

	st := sqlite.New(nil)
	srv := server.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	srv.SetSecurityPolicy(server.SecurityPolicy{
		TenantSlugResolver: func(_ context.Context, raw string) (string, error) {
			if raw == "org-raw-1" {
				return "slug-one", nil
			}
			return raw, nil
		},
	})
	srv.SetPatientMatcher(server.NewRemotePatientMatcherAdapter(srv, rm, server.NewBuiltinPatientMatcher(srv)))
	t.Cleanup(func() { _ = srv.Close() })
	router := srv.Handler()

	// Seed matching patient in each local tenant DB used below
	for _, tenant := range []string{"slug-one", "t-active", "t-org", "t-ro", "t-grant", "slug-mapped"} {
		wSeed := doBoundaryReq(t, router, http.MethodPost, "/fhir/r4/"+tenant+"/Patient", nil, map[string]any{
			"resourceType": "Patient",
			"id":           "pat-1",
			"identifier":   []map[string]any{{"system": "urn:azra:apid", "value": "apid-1"}},
			"name":         []map[string]any{{"family": "Doe"}},
		}, "")
		require.Equal(t, http.StatusCreated, wSeed.Code)
	}

	matchBody := `{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Doe"}]}}]}`

	// Case 1: TenantSlugResolver mapped raw org-raw-1 -> slug-one (uses rc.rawTenant)
	req1 := httptest.NewRequest(http.MethodPost, "/fhir/r4/Patient/$match", bytes.NewBufferString(matchBody))
	req1.Header.Set("Content-Type", "application/fhir+json")
	req1.Header.Set(server.DefaultTenantHeaderName, "org-raw-1")
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)
	require.Equal(t, http.StatusOK, w1.Code, w1.Body.String())

	// Case 2: SecurityContext claims["active_tenant"]
	w2 := postPatientMatchTo(t, router, "/fhir/r4/t-active/Patient/$match", matchBody, &auth.SecurityContext{
		TenantId: "t-active",
		Claims:   map[string]string{"active_tenant": "org-active", auth.ZitadelClaimOrgID: "org-ignored"},
		Scopes:   auth.ParseScopes("user/Patient.rs"),
	})
	require.Equal(t, http.StatusOK, w2.Code, w2.Body.String())

	// Case 3: SecurityContext claims["urn:zitadel:iam:org:id"]
	w3 := postPatientMatchTo(t, router, "/fhir/r4/t-org/Patient/$match", matchBody, &auth.SecurityContext{
		TenantId: "t-org",
		Claims:   map[string]string{auth.ZitadelClaimOrgID: "org-claim"},
		Scopes:   auth.ParseScopes("user/Patient.rs"),
	})
	require.Equal(t, http.StatusOK, w3.Code, w3.Body.String())

	// Case 4: SecurityContext claims["urn:zitadel:iam:user:resourceowner:id"] when TenantGrants empty or matching
	w4 := postPatientMatchTo(t, router, "/fhir/r4/t-ro/Patient/$match", matchBody, &auth.SecurityContext{
		TenantId: "t-ro",
		Claims:   map[string]string{"urn:zitadel:iam:user:resourceowner:id": "org-owner"},
		Scopes:   auth.ParseScopes("user/Patient.rs"),
	})
	require.Equal(t, http.StatusOK, w4.Code, w4.Body.String())

	// Case 5: Single TenantGrants key
	w5 := postPatientMatchTo(t, router, "/fhir/r4/t-grant/Patient/$match", matchBody, &auth.SecurityContext{
		TenantId: "t-grant",
		TenantGrants: map[string]*auth.TenantGrant{
			"org-sole": {
				Roles:  []string{"clinician"},
				Scopes: auth.ParseScopes("user/Patient.rs"),
			},
		},
		OperatorCrossTenant: true,
		Scopes:              auth.ParseScopes("user/Patient.rs"),
	})
	require.Equal(t, http.StatusOK, w5.Code, w5.Body.String())

	// Case 6: Fallback to req.TenantID ("slug-mapped") -> TenantOrgMap maps to "org-from-map"
	w6 := postPatientMatchTo(t, router, "/fhir/r4/slug-mapped/Patient/$match", matchBody, nil)
	require.Equal(t, http.StatusOK, w6.Code, w6.Body.String())

	mu.Lock()
	defer mu.Unlock()
	expectedOrgs := []string{"org-raw-1", "org-active", "org-claim", "org-owner", "org-sole", "org-from-map"}
	assert.Equal(t, expectedOrgs, seenHTTPTenant)
	assert.Equal(t, expectedOrgs, seenBodyTenant)
	assert.Equal(t, []string{"", "", "", "", "", ""}, seenHTTPSlug)
	for i, org := range expectedOrgs {
		assert.Contains(t, seenScopes[i], "urn:zitadel:iam:org:roles:id:"+org)
		assert.Contains(t, seenHTTPAuth[i], "Bearer zitadel-tok-")
	}
}

func postPatientMatchTo(t *testing.T, router http.Handler, path, body string, sc *auth.SecurityContext) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/fhir+json")
	if sc != nil {
		req = req.WithContext(auth.WithSecurityContext(req.Context(), sc))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
