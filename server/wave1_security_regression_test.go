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
		if len(res) > 10000 || time.Since(start) > 2*time.Second {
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
}
