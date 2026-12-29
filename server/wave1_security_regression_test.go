package server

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

	authv1 "github.com/flint-fhir/flint/gen/go/flint/auth/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store/sqlite"
)

type wave1MapValidator map[string]*authv1.SecurityContext

func (m wave1MapValidator) ValidateToken(_ context.Context, tok string) (*authv1.SecurityContext, error) {
	if sc, ok := m[tok]; ok {
		return sc, nil
	}
	return nil, errors.New("unknown token")
}

func TestWave1SecurityRegressions(t *testing.T) {
	st := sqlite.New(nil)
	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	RegisterDefaultResourceTypes(srv)
	t.Cleanup(func() { _ = srv.Close() })

	mockAuth := wave1MapValidator{}
	srv.SetTokenValidator(mockAuth)

	seed := func(tenant, resType, body string) string {
		t.Helper()
		srv.SetTokenValidator(nil)
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/"+resType, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		srv.SetTokenValidator(mockAuth)
		if w.Code != http.StatusCreated && w.Code != http.StatusOK {
			t.Fatalf("seed %s/%s failed: %d %s", tenant, resType, w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		id, _ := m["id"].(string)
		return id
	}

	_ = seed("tenant-b", "Patient", `{"resourceType":"Patient","name":[{"family":"Secret"}]}`)
	_ = seed("tenant-a", "Patient", `{"resourceType":"Patient","id":"alice","name":[{"family":"Alice"}]}`)
	_ = seed("tenant-a", "Patient", `{"resourceType":"Patient","id":"bob","name":[{"family":"Bob"}]}`)
	obsBobID := seed("tenant-a", "Observation", `{"resourceType":"Observation","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"29463-7"}]},"subject":{"reference":"Patient/bob"}}`)
	_ = seed("tenant-a", "ViewDefinition", `{"resourceType":"ViewDefinition","id":"vd-pat","name":"pat","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"}]}]}`)

	mockAuth["tok-alice-pat"] = &authv1.SecurityContext{
		Issuer:       "https://idp.example",
		Subject:      "alice",
		TenantId:     "tenant-a",
		PatientId:    "alice",
		TenantGrants: map[string]*authv1.TenantGrant{"tenant-a": {Scopes: auth.ParseScopes("patient/Patient.rs patient/Observation.rs")}},
		Scopes:       auth.ParseScopes("patient/Patient.rs patient/Observation.rs"),
	}
	mockAuth["tok-tenant-a-user"] = &authv1.SecurityContext{
		Issuer:       "https://idp.example",
		Subject:      "user-a",
		TenantId:     "tenant-a",
		TenantGrants: map[string]*authv1.TenantGrant{"tenant-a": {Scopes: auth.ParseScopes("user/Patient.rs user/Condition.rs user/Observation.rs user/ViewDefinition.rs")}},
		Scopes:       auth.ParseScopes("user/Patient.rs user/Condition.rs user/Observation.rs user/ViewDefinition.rs"),
	}
	mockAuth["tok-multi-grant"] = &authv1.SecurityContext{
		Issuer:       "https://idp.example",
		Subject:      "multi",
		TenantId:     "",
		TenantGrants: map[string]*authv1.TenantGrant{"tenant-a": {Scopes: auth.ParseScopes("user/Subscription.rs")}},
		Scopes:       auth.ParseScopes("user/Subscription.rs"),
	}

	// 1. Built-in /oauth2/revoke disabled when external validator is active.
	{
		req := httptest.NewRequest(http.MethodPost, "/oauth2/revoke", bytes.NewBufferString("token=tok-tenant-a-user"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected /oauth2/revoke 403 with external validator, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 2. Cross-tenant CDS Hooks invocation blocked.
	{
		body := `{"hook":"patient-view","hookInstance":"h1","fhirServer":"https://x/fhir/r4/tenant-b","context":{"patientId":"1"}}`
		req := httptest.NewRequest(http.MethodPost, "/cds-services/flint-hypertension-care-gap", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer tok-tenant-a-user")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected cross-tenant /cds-services 403, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 3. Cross-tenant $subscriptions-ws?tenant=tenant-b blocked.
	{
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/$subscriptions-ws?tenant=tenant-b", nil)
		req.Header.Set("Authorization", "Bearer tok-multi-grant")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected cross-tenant $subscriptions-ws 403, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 4. $fhirpath cross-patient Observation read blocked.
	{
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/tenant-a/Observation/"+obsBobID+"/$fhirpath?expression=%25resource", nil)
		req.Header.Set("Authorization", "Bearer tok-alice-pat")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected cross-patient $fhirpath 403, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 5. SQL-on-FHIR $run with missing ?group= must return 404 (not dump whole tenant).
	{
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/tenant-a/ViewDefinition/vd-pat/$run?group=missing-grp", nil)
		req.Header.Set("Authorization", "Bearer tok-tenant-a-user")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("expected missing ?group= $run 404, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 6. $process-notification blocked for read-only user token.
	{
		body := `{"resourceType":"Bundle","type":"message","entry":[{"resource":{"resourceType":"MessageHeader","eventCoding":{"code":"notification-admit"}}},{"resource":{"resourceType":"Patient","id":"evil","name":[{"family":"Injected"}]}}]}`
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/tenant-a/$process-notification", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer tok-tenant-a-user")
		req.Header.Set("Content-Type", "application/fhir+json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected read-only $process-notification 403, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 7. FHIRPath repeat() and extreme lowBoundary() exponent terminate quickly without OOM.
	{
		start := time.Now()
		res, err := EvalFHIRPathTyped(map[string]any{"resourceType": "Patient"}, "(1).repeat($this + 1)")
		if err != nil {
			t.Fatalf("repeat() returned unexpected error: %v", err)
		}
		if len(res) > 10000 || time.Since(start) > 15*time.Second {
			t.Fatalf("repeat() did not terminate cleanly: len=%d elapsed=%s", len(res), time.Since(start))
		}
		if _, _, ok := computeNumericBoundary("0e999999999", true, false, 0); ok {
			t.Fatal("expected extreme exponent in computeNumericBoundary to be rejected")
		}
	}

	// 8. Idempotency caller key separates users with identical keys and payload.
	{
		alice := &authv1.SecurityContext{Issuer: "https://idp.example", Subject: "alice", PatientId: "alice", Scopes: auth.ParseScopes("patient/Patient.rs")}
		bob := &authv1.SecurityContext{Issuer: "https://idp.example", Subject: "bob", PatientId: "bob", Scopes: auth.ParseScopes("patient/Patient.rs")}
		if computeIdempotencyCallerKey(alice) == computeIdempotencyCallerKey(bob) {
			t.Fatal("expected distinct idempotency caller keys for alice and bob")
		}
		now := time.Now().UTC()
		ver, _, claimed, err := srv.claimIdempotencyLease(context.Background(), "tenant-a", "k-lease", "h1", "tok-1", now)
		if err != nil || !claimed {
			t.Fatalf("claim lease failed: claimed=%v err=%v", claimed, err)
		}
		srv.releaseIdempotencyLease(context.Background(), "tenant-a", "k-lease", ver, "wrong-tok")
		if _, found, err := srv.loadIdempotencyRecord(context.Background(), "tenant-a", "k-lease", now); err != nil || !found {
			t.Fatalf("expected wrong lease token not to release active record: found=%v err=%v", found, err)
		}
	}

	// 9. Read-only DTR backend token seeds server-generated ValueSets via $questionnaire-package
	// so ValueSet/$expand succeeds, while direct ValueSet write remains forbidden.
	{
		roToken := "tok-tenant-a-dtr-ro"
		mockAuth[roToken] = &authv1.SecurityContext{
			Issuer:   "https://idp.example",
			Subject:  "dtr-client",
			TenantId: "tenant-a",
			Scopes:   auth.ParseScopes("system/Questionnaire.rs system/ValueSet.rs"),
		}

		qpBody := `{"resourceType":"Parameters","parameter":[` +
			`{"name":"coverage","resource":{"resourceType":"Coverage","id":"cov-1","status":"active","beneficiary":{"reference":"Patient/pat-1"},"payor":[{"display":"Payer"}]}},` +
			`{"name":"questionnaire","valueCanonical":"http://flint.health/fhir/Questionnaire/dtr-home-oxygen|2.2.0"}` +
			`]}`
		qpReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/tenant-a/Questionnaire/$questionnaire-package", bytes.NewBufferString(qpBody))
		qpReq.Header.Set("Authorization", "Bearer "+roToken)
		qpReq.Header.Set("Content-Type", "application/fhir+json")
		qpW := httptest.NewRecorder()
		srv.Handler().ServeHTTP(qpW, qpReq)
		if qpW.Code != http.StatusOK {
			t.Fatalf("expected read-only $questionnaire-package 200, got %d: %s", qpW.Code, qpW.Body.String())
		}

		expBody := `{"resourceType":"Parameters","parameter":[{"name":"url","valueUri":"http://flint.health/fhir/ValueSet/dtr-large-vs|2.2.0"}]}`
		expReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/tenant-a/ValueSet/$expand", bytes.NewBufferString(expBody))
		expReq.Header.Set("Authorization", "Bearer "+roToken)
		expReq.Header.Set("Content-Type", "application/fhir+json")
		expW := httptest.NewRecorder()
		srv.Handler().ServeHTTP(expW, expReq)
		if expW.Code != http.StatusOK {
			t.Fatalf("expected ValueSet/$expand 200, got %d: %s", expW.Code, expW.Body.String())
		}
		var expanded map[string]any
		if err := json.Unmarshal(expW.Body.Bytes(), &expanded); err != nil {
			t.Fatalf("decode ValueSet/$expand response: %v", err)
		}
		if expanded["resourceType"] != "ValueSet" {
			t.Fatalf("expected resourceType ValueSet, got %v", expanded["resourceType"])
		}
		expObj, _ := expanded["expansion"].(map[string]any)
		contains, _ := expObj["contains"].([]any)
		if len(contains) == 0 {
			t.Fatalf("expected non-empty expansion.contains, got %v", expanded["expansion"])
		}

		createVSReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/tenant-a/ValueSet", bytes.NewBufferString(`{"resourceType":"ValueSet","id":"vs-blocked","status":"active"}`))
		createVSReq.Header.Set("Authorization", "Bearer "+roToken)
		createVSReq.Header.Set("Content-Type", "application/fhir+json")
		createVSW := httptest.NewRecorder()
		srv.Handler().ServeHTTP(createVSW, createVSReq)
		if createVSW.Code != http.StatusForbidden {
			t.Fatalf("expected direct read-only ValueSet POST 403, got %d: %s", createVSW.Code, createVSW.Body.String())
		}
	}
}
