package server_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/sqlite"
)

func b64Test(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func signTestRS256(t *testing.T, kid string, priv *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	hdrJSON, err := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	require.NoError(t, err)
	payJSON, err := json.Marshal(claims)
	require.NoError(t, err)
	signingInput := b64Test(hdrJSON) + "." + b64Test(payJSON)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	require.NoError(t, err)
	return signingInput + "." + b64Test(sig)
}

func testRSAPublicJWK(kid string, pub *rsa.PublicKey) auth.JWK {
	return auth.JWK{
		Kty: "RSA",
		Kid: kid,
		Use: "sig",
		N:   b64Test(pub.N.Bytes()),
		E:   b64Test(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func newHardeningSQLiteServer(t *testing.T, dbPath string, policy server.SecurityPolicy, validator auth.TokenValidator) (*server.Server, store.Store, *httptest.Server) {
	t.Helper()
	ctx := context.Background()
	if dbPath == "" {
		dbPath = filepath.Join(t.TempDir(), "hardening.db")
	}
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	require.NoError(t, sqlite.RunMigrations(ctx, db, sqlite.JournalWAL))
	st := sqlite.New(db, sqlite.WithJournalMode(sqlite.JournalWAL), sqlite.WithDSN(dbPath))
	require.NoError(t, st.LoadFromDB(ctx))

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(st, logger)
	t.Cleanup(func() { _ = srv.Close() })
	server.RegisterDefaultResourceTypes(srv)
	if validator != nil {
		srv.SetTokenValidator(validator)
	}
	srv.SetSecurityPolicy(policy)

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, st, ts
}

type testHTTPResp struct {
	StatusCode int
	Header     http.Header
}

func doHardeningReq(t *testing.T, method, targetURL string, headers map[string]string, body any) (*testHTTPResp, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			reader = bytes.NewReader(b)
		case string:
			reader = strings.NewReader(b)
		default:
			raw, err := json.Marshal(b)
			require.NoError(t, err)
			reader = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequest(method, targetURL, reader)
	require.NoError(t, err)
	req.Header.Set("Accept", "application/fhir+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/fhir+json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	respBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	return &testHTTPResp{StatusCode: resp.StatusCode, Header: resp.Header}, respBytes
}

func TestSecurityHardening_FailClosedAuthAndCORS(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	noAuthSrv := server.New(nil, logger)
	defer func() { _ = noAuthSrv.Close() }()
	server.RegisterDefaultResourceTypes(noAuthSrv)
	noAuthSrv.SetSecurityPolicy(server.SecurityPolicy{RequireAuth: true})
	require.ErrorContains(t, noAuthSrv.ValidateSecurityPolicy(), "RequireAuth")

	noAuthTS := httptest.NewServer(noAuthSrv.Handler())
	defer noAuthTS.Close()
	resp, _ := doHardeningReq(t, http.MethodGet, noAuthTS.URL+"/fhir/r4/t1/Patient", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwksJSON, _ := json.Marshal(auth.JWKSet{Keys: []auth.JWK{testRSAPublicJWK("k1", &rsaKey.PublicKey)}})
	val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
		Document: auth.TrustDocument{
			Issuers: []auth.TrustIssuer{{
				Issuer:            "https://idp.azra.example",
				Audiences:         []string{"azra-fhir"},
				JWKS:              jwksJSON,
				SigningAlgorithms: []string{"RS256"},
				Claims:            auth.TrustClaims{Shape: auth.TrustClaimShapeNone},
			}},
		},
	})
	require.NoError(t, err)

	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		RequireAuth:                     true,
		RequireTenantClaim:              true,
		DisableUnauthenticatedEndpoints: true,
		AllowedOrigins:                  []string{"https://app.azra.health"},
	}, val)

	// Unauthenticated bulk/uds/health-cards endpoints fail closed with 401
	for _, path := range []string{
		"/fhir/r4/t1/$bulk-publish",
		"/fhir/r4/t1/$uds-plus-manifest",
		"/fhir/r4/t1/Patient/$health-cards-issue",
	} {
		method := http.MethodGet
		if strings.Contains(path, "$health-cards-issue") {
			method = http.MethodPost
		}
		r, _ := doHardeningReq(t, method, ts.URL+path, nil, nil)
		assert.Equal(t, http.StatusUnauthorized, r.StatusCode, "endpoint %s should require auth", path)
	}

	// Token with shape=none (no tenant claim) rejected with 403 when RequireTenantClaim=true
	now := time.Now()
	tok := signTestRS256(t, "k1", rsaKey, map[string]any{
		"iss": "https://idp.azra.example",
		"sub": "u-no-tenant",
		"aud": "azra-fhir",
		"exp": now.Add(5 * time.Minute).Unix(),
	})
	r, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/t1/Patient", map[string]string{
		"Authorization": "Bearer " + tok,
	}, nil)
	assert.Equal(t, http.StatusForbidden, r.StatusCode)

	// Restricted CORS: allowed origin succeeds, disallowed origin rejected on preflight & omits ACAO
	preflightOK, _ := doHardeningReq(t, http.MethodOptions, ts.URL+"/fhir/r4/t1/metadata", map[string]string{
		"Origin": "https://app.azra.health",
	}, nil)
	assert.Equal(t, http.StatusNoContent, preflightOK.StatusCode)
	assert.Equal(t, "https://app.azra.health", preflightOK.Header.Get("Access-Control-Allow-Origin"))
	assert.Contains(t, preflightOK.Header.Get("Access-Control-Allow-Headers"), "X-Azra-Tenant-Id")
	assert.Contains(t, preflightOK.Header.Get("Access-Control-Allow-Headers"), "Idempotency-Key")

	preflightDeny, _ := doHardeningReq(t, http.MethodOptions, ts.URL+"/fhir/r4/t1/metadata", map[string]string{
		"Origin": "https://evil.example",
	}, nil)
	assert.Equal(t, http.StatusForbidden, preflightDeny.StatusCode)
	assert.Empty(t, preflightDeny.Header.Get("Access-Control-Allow-Origin"))

	getDeny, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/t1/metadata", map[string]string{
		"Origin": "https://evil.example",
	}, nil)
	assert.Equal(t, http.StatusOK, getDeny.StatusCode)
	assert.Empty(t, getDeny.Header.Get("Access-Control-Allow-Origin"))
}

func TestSecurityHardening_TrustDocMultiIssuerIsolationAndAudit(t *testing.T) {
	userKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	workKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	userJWKS, _ := json.Marshal(auth.JWKSet{Keys: []auth.JWK{testRSAPublicJWK("u1", &userKey.PublicKey)}})
	workJWKS, _ := json.Marshal(auth.JWKSet{Keys: []auth.JWK{testRSAPublicJWK("w1", &workKey.PublicKey)}})

	val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
		Document: auth.TrustDocument{
			Issuers: []auth.TrustIssuer{
				{
					Issuer:            "https://zitadel.azra.example",
					Audiences:         []string{"azra-fhir"},
					JWKS:              userJWKS,
					SigningAlgorithms: []string{"RS256"},
					Claims: auth.TrustClaims{
						Shape:             auth.TrustClaimShapeGrantMap,
						GrantsClaim:       "urn:zitadel:iam:org:project:roles",
						ActiveTenantClaim: "active_tenant",
						OperatorRole:      "azra-operator",
						PlatformTenant:    "azra-platform",
						ActorClaim:        "act",
					},
				},
				{
					Issuer:            "https://workload.azra.internal",
					Audiences:         []string{"azra-fhir"},
					JWKS:              workJWKS,
					SigningAlgorithms: []string{"RS256"},
					Claims: auth.TrustClaims{
						Shape:      auth.TrustClaimShapeNone,
						ActorClaim: "act",
					},
				},
			},
		},
		Principals: []auth.TrustPrincipal{
			{
				ID:               "fhir-gateway",
				Issuer:           "https://workload.azra.internal",
				Subject:          "spiffe://azra/gateway",
				Scopes:           "system/Patient.crus",
				AllowCrossTenant: true,
			},
		},
		RoleToScopes: map[string]string{
			"viewer":        "user/Patient.rs",
			"tenant-admin":  "system/*.*",
			"azra-operator": "system/Patient.crs",
		},
	})
	require.NoError(t, err)

	_, st, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		RequireAuth:        true,
		RequireTenantClaim: true,
	}, val)

	now := time.Now()
	// Alice is viewer in hosp-a, tenant-admin ONLY in hosp-b
	aliceTok := signTestRS256(t, "u1", userKey, map[string]any{
		"iss": "https://zitadel.azra.example",
		"sub": "alice",
		"aud": "azra-fhir",
		"exp": now.Add(5 * time.Minute).Unix(),
		"urn:zitadel:iam:org:project:roles": map[string]any{
			"viewer":       map[string]any{"hosp-a": true},
			"tenant-admin": map[string]any{"hosp-b": true},
		},
	})

	// Allowed read in hosp-a
	r, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + aliceTok,
		server.DefaultTenantHeaderName: "hosp-a",
	}, nil)
	assert.Equal(t, http.StatusOK, r.StatusCode)

	// Forbidden write in hosp-a (tenant-admin in hosp-b MUST NOT escalate hosp-a!)
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + aliceTok,
		server.DefaultTenantHeaderName: "hosp-a",
	}, map[string]any{"resourceType": "Patient"})
	assert.Equal(t, http.StatusForbidden, r.StatusCode)

	// Allowed write in hosp-b
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + aliceTok,
		server.DefaultTenantHeaderName: "hosp-b",
	}, map[string]any{"resourceType": "Patient"})
	assert.Equal(t, http.StatusCreated, r.StatusCode)

	// Forbidden in ungranted hosp-c
	r, _ = doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + aliceTok,
		server.DefaultTenantHeaderName: "hosp-c",
	}, nil)
	assert.Equal(t, http.StatusForbidden, r.StatusCode)

	// Operator acts cross-tenant in hosp-c with X-Request-Id
	opTok := signTestRS256(t, "u1", userKey, map[string]any{
		"iss": "https://zitadel.azra.example",
		"sub": "operator-bob",
		"aud": "azra-fhir",
		"exp": now.Add(5 * time.Minute).Unix(),
		"urn:zitadel:iam:org:project:roles": map[string]any{
			"azra-operator": map[string]any{"azra-platform": true},
		},
	})
	r, _ = doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + opTok,
		server.DefaultTenantHeaderName: "hosp-c",
		"X-Request-Id":                 "req-op-99",
	}, nil)
	assert.Equal(t, http.StatusOK, r.StatusCode)

	auds, _, err := st.QueryAuditEvents(context.Background(), store.AuditQueryParams{
		TenantID:     "hosp-c",
		AgentSubject: "operator-bob",
	})
	require.NoError(t, err)
	require.NotEmpty(t, auds)
	assert.True(t, auds[0].OperatorCrossTenant)
	assert.Equal(t, "https://zitadel.azra.example", auds[0].AgentIssuer)
	assert.Equal(t, "req-op-99", auds[0].RequestID)

	// Delegated workload token carrying RFC 8693 act claim writes full provenance
	workTok := signTestRS256(t, "w1", workKey, map[string]any{
		"iss": "https://workload.azra.internal",
		"sub": "spiffe://azra/gateway",
		"aud": "azra-fhir",
		"exp": now.Add(5 * time.Minute).Unix(),
		"act": map[string]any{
			"sub": "dr-jane",
			"iss": "https://zitadel.azra.example",
		},
	})
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + workTok,
		server.DefaultTenantHeaderName: "hosp-d",
		"X-Request-Id":                 "req-act-1",
	}, map[string]any{"resourceType": "Patient"})
	assert.Equal(t, http.StatusCreated, r.StatusCode)

	workAuds, _, err := st.QueryAuditEvents(context.Background(), store.AuditQueryParams{
		TenantID:     "hosp-d",
		AgentSubject: "spiffe://azra/gateway",
	})
	require.NoError(t, err)
	require.NotEmpty(t, workAuds)
	assert.Equal(t, "https://workload.azra.internal", workAuds[0].AgentIssuer)
	assert.Equal(t, "dr-jane", workAuds[0].ActorSubject)
	assert.Equal(t, "https://zitadel.azra.example", workAuds[0].ActorIssuer)
	assert.Equal(t, "req-act-1", workAuds[0].RequestID)
}

func TestSecurityHardening_TenantHeaderRoutingAndSlugResolver(t *testing.T) {
	uuidToSlug := map[string]string{
		"00000000-0000-0000-0000-0000000000aa": "hospital-alpha",
	}
	_, st, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		RequireTenantHeader: true,
		TenantSlugResolver: func(_ context.Context, raw string) (string, error) {
			if slug, ok := uuidToSlug[raw]; ok {
				return slug, nil
			}
			return raw, nil
		},
	}, nil)

	// Operational healthz & FHIR metadata bypass RequireTenantHeader
	r, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/healthz", nil, nil)
	assert.Equal(t, http.StatusOK, r.StatusCode)
	r, _ = doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/metadata", map[string]string{
		server.DefaultTenantHeaderName: "00000000-0000-0000-0000-0000000000aa",
	}, nil)
	assert.Equal(t, http.StatusOK, r.StatusCode)

	// Missing required tenant header -> 400
	r, _ = doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", nil, nil)
	assert.Equal(t, http.StatusBadRequest, r.StatusCode)

	// Conflicting path vs header tenant -> 400
	r, _ = doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/hospital-alpha/Patient", map[string]string{
		server.DefaultTenantHeaderName: "hospital-beta",
	}, nil)
	assert.Equal(t, http.StatusBadRequest, r.StatusCode)

	// Flat create preserves flat Location header and resolves UUID -> hospital-alpha
	r, createdBytes := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		server.DefaultTenantHeaderName: "00000000-0000-0000-0000-0000000000aa",
	}, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "Ada"}},
	})
	require.Equal(t, http.StatusCreated, r.StatusCode)
	loc := r.Header.Get("Location")
	assert.True(t, strings.HasPrefix(loc, "/fhir/r4/Patient/"), "expected flat Location header, got %q", loc)
	var createdPat map[string]any
	require.NoError(t, json.Unmarshal(createdBytes, &createdPat))
	patID := createdPat["id"].(string)

	// Stored under canonical resolved tenant hospital-alpha
	rec, err := st.ReadResourceWithMeta(context.Background(), "hospital-alpha", "Patient", patID)
	require.NoError(t, err)
	assert.NotNil(t, rec)

	// Flat search preserves flat Bundle.link URLs
	r, searchBytes := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient?family=Ada", map[string]string{
		server.DefaultTenantHeaderName: "00000000-0000-0000-0000-0000000000aa",
	}, nil)
	require.Equal(t, http.StatusOK, r.StatusCode)
	var searchBundle map[string]any
	require.NoError(t, json.Unmarshal(searchBytes, &searchBundle))
	assert.Equal(t, float64(1), searchBundle["total"])
	links := searchBundle["link"].([]any)
	selfLink := links[0].(map[string]any)["url"].(string)
	assert.Contains(t, selfLink, "/fhir/r4/Patient?family=Ada")
	assert.NotContains(t, selfLink, "/hospital-alpha/")
}

func TestSecurityHardening_IdempotencyMultiReplicaAndConflict(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cluster-idem.db")
	_, stA, tsA := newHardeningSQLiteServer(t, dbPath, server.SecurityPolicy{}, nil)
	_, _, tsB := newHardeningSQLiteServer(t, dbPath, server.SecurityPolicy{}, nil)

	patBody := map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "Idempotent"}},
	}

	// 1. POST Create on Node A with Idempotency-Key
	respA, bodyA := doHardeningReq(t, http.MethodPost, tsA.URL+"/fhir/r4/Patient", map[string]string{
		server.DefaultTenantHeaderName: "tenant-a",
		"Idempotency-Key":              "key-pat-1",
	}, patBody)
	require.Equal(t, http.StatusCreated, respA.StatusCode)
	assert.Empty(t, respA.Header.Get("X-Idempotency-Replayed"))
	locA := respA.Header.Get("Location")

	// 2. Replay identical request to Node B with X-Idempotency-Key
	respB, bodyB := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4/Patient", map[string]string{
		server.DefaultTenantHeaderName: "tenant-a",
		"X-Idempotency-Key":            "key-pat-1",
	}, patBody)
	require.Equal(t, http.StatusCreated, respB.StatusCode)
	assert.Equal(t, "true", respB.Header.Get("X-Idempotency-Replayed"))
	assert.Equal(t, locA, respB.Header.Get("Location"))
	assert.Equal(t, bodyA, bodyB)

	// Confirm only 1 Patient was created
	sr, err := stA.Search(context.Background(), store.SearchParams{TenantID: "tenant-a", ResType: "Patient"})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)

	// 3. Reusing same key in tenant-a with different payload -> 409 Conflict
	respConflict, _ := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4/Patient", map[string]string{
		server.DefaultTenantHeaderName: "tenant-a",
		"Idempotency-Key":              "key-pat-1",
	}, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "Different"}},
	})
	assert.Equal(t, http.StatusConflict, respConflict.StatusCode)

	// 4. Reusing same key in tenant-b is isolated and succeeds
	respTenantB, _ := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4/Patient", map[string]string{
		server.DefaultTenantHeaderName: "tenant-b",
		"Idempotency-Key":              "key-pat-1",
	}, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "Different"}},
	})
	assert.Equal(t, http.StatusCreated, respTenantB.StatusCode)

	// 5. Flat POST /fhir/r4 transaction Bundle idempotency
	bundleBody := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{{
			"fullUrl": "urn:uuid:11111111-1111-1111-1111-111111111111",
			"resource": map[string]any{
				"resourceType": "Patient",
				"name":         []map[string]any{{"family": "BundlePat"}},
			},
			"request": map[string]any{"method": "POST", "url": "Patient"},
		}},
	}
	b1, bBytes1 := doHardeningReq(t, http.MethodPost, tsA.URL+"/fhir/r4", map[string]string{
		server.DefaultTenantHeaderName: "tenant-a",
		"Idempotency-Key":              "key-tx-1",
	}, bundleBody)
	require.Equal(t, http.StatusOK, b1.StatusCode)

	b2, bBytes2 := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4", map[string]string{
		server.DefaultTenantHeaderName: "tenant-a",
		"Idempotency-Key":              "key-tx-1",
	}, bundleBody)
	require.Equal(t, http.StatusOK, b2.StatusCode)
	assert.Equal(t, "true", b2.Header.Get("X-Idempotency-Replayed"))
	assert.Equal(t, bBytes1, bBytes2)
}

func TestSecurityHardening_RefLockLocalRefsLimitsDeniedAndRateLimit(t *testing.T) {
	srv, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		LockReferentialIntegrity:   true,
		EnforceLocalReferencesOnly: true,
		MaxBundleBytes:             4096,
		MaxBundleEntries:           2,
		DeniedResourceTypes:        []string{"MedicationKnowledge"},
		RateLimitPerSecond:         2,
		RateLimitBurst:             2,
	}, nil)
	srv.SetReferentialIntegrity(server.ReferentialIntegrityStrict)

	// Denied resource type returns 403 directly and inside Bundle (use tenant-denied so rate limiter bucket stays separate)
	r, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/tenant-denied/MedicationKnowledge", nil, nil)
	assert.Equal(t, http.StatusForbidden, r.StatusCode)

	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-denied", nil, map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{{
			"resource": map[string]any{"resourceType": "MedicationKnowledge", "status": "active"},
			"request":  map[string]any{"method": "POST", "url": "MedicationKnowledge"},
		}},
	})
	assert.Equal(t, http.StatusForbidden, r.StatusCode)

	// LockReferentialIntegrity ignores X-Flint-Referential-Integrity: lenient override
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-ref/Observation", map[string]string{
		"X-Flint-Referential-Integrity": "lenient",
	}, map[string]any{
		"resourceType": "Observation",
		"status":       "final",
		"code":         map[string]any{"text": "HR"},
		"subject":      map[string]any{"reference": "Patient/missing-pat"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, r.StatusCode)

	// EnforceLocalReferencesOnly rejects external https:// and unresolved urn: references -> 422
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-ref2/Observation", nil, map[string]any{
		"resourceType": "Observation",
		"status":       "final",
		"code":         map[string]any{"text": "HR"},
		"subject":      map[string]any{"reference": "https://external.attacker.example/fhir/Patient/1"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, r.StatusCode)

	// Intra-bundle urn:uuid: resolution rewrites before local-ref check so transaction Bundle succeeds!
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-tx", nil, map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"fullUrl":  "urn:uuid:22222222-2222-2222-2222-222222222222",
				"resource": map[string]any{"resourceType": "Patient", "name": []map[string]any{{"family": "Tx"}}},
				"request":  map[string]any{"method": "POST", "url": "Patient"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "HR"},
					"subject":      map[string]any{"reference": "urn:uuid:22222222-2222-2222-2222-222222222222"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
		},
	})
	assert.Equal(t, http.StatusOK, r.StatusCode)

	// MaxBundleEntries (> 2 entries) -> 413 Request Entity Too Large
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-limits", nil, map[string]any{
		"resourceType": "Bundle",
		"type":         "batch",
		"entry": []map[string]any{
			{"request": map[string]any{"method": "GET", "url": "Patient"}},
			{"request": map[string]any{"method": "GET", "url": "Patient"}},
			{"request": map[string]any{"method": "GET", "url": "Patient"}},
		},
	})
	assert.Equal(t, http.StatusRequestEntityTooLarge, r.StatusCode)

	// MaxBundleBytes (> 4096 bytes) -> 413 Request Entity Too Large
	hugeComment := strings.Repeat("x", 5000)
	r, _ = doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-big", nil, map[string]any{
		"resourceType": "Bundle",
		"type":         "batch",
		"entry": []map[string]any{{
			"resource": map[string]any{"resourceType": "Patient", "id": "p-big", "text": map[string]any{"status": "generated", "div": "<div>" + hugeComment + "</div>"}},
			"request":  map[string]any{"method": "PUT", "url": "Patient/p-big"},
		}},
	})
	assert.Equal(t, http.StatusRequestEntityTooLarge, r.StatusCode)

	// Per-tenant RateLimitPerSecond=2, Burst=2: 3rd request in tenant-rl -> 429; tenant-other still 200
	r1, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/tenant-rl/Patient", nil, nil)
	r2, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/tenant-rl/Patient", nil, nil)
	r3, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/tenant-rl/Patient", nil, nil)
	rOther, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/tenant-other/Patient", nil, nil)
	assert.Equal(t, http.StatusOK, r1.StatusCode)
	assert.Equal(t, http.StatusOK, r2.StatusCode)
	assert.Equal(t, http.StatusTooManyRequests, r3.StatusCode)
	assert.NotEmpty(t, r3.Header.Get("Retry-After"))
	assert.Equal(t, http.StatusOK, rOther.StatusCode)
}

func TestSecurityHardening_OpenBaoWorkloadSubjectClaimAndTenantHeader(t *testing.T) {
	workKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	tlsJWKS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(auth.JWKSet{Keys: []auth.JWK{testRSAPublicJWK("bao-1", &workKey.PublicKey)}})
	}))
	defer tlsJWKS.Close()

	caPath := filepath.Join(t.TempDir(), "openbao-ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsJWKS.Certificate().Raw})
	require.NoError(t, os.WriteFile(caPath, caPEM, 0o600))

	openbaoIssuer := "https://openbao.openbao-system:8200/v1/identity/oidc"
	val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
		Document: auth.TrustDocument{
			Issuers: []auth.TrustIssuer{{
				Issuer:            openbaoIssuer,
				Audiences:         []string{"azra-fhir"},
				JWKSURL:           tlsJWKS.URL,
				CACertFile:        caPath,
				SigningAlgorithms: []string{"RS256"},
				Claims: auth.TrustClaims{
					Shape:        auth.TrustClaimShapeNone,
					SubjectClaim: "workload",
				},
				Principals: []auth.TrustPrincipal{{
					ID:               "fhir-ingest-worker",
					Subject:          "fhir-ingest-worker",
					Scopes:           "system/*.*",
					AllowCrossTenant: true,
				}},
			}},
		},
	})
	require.NoError(t, err)

	srv, st, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		RequireAuth:                     true,
		RequireTenantClaim:              true,
		RequireTenantHeader:             true,
		TenantHeaderName:                server.DefaultTenantHeaderName,
		DisableUnauthenticatedEndpoints: true,
		LockReferentialIntegrity:        true,
		EnforceLocalReferencesOnly:      true,
	}, val)
	srv.SetReferentialIntegrity(server.ReferentialIntegrityStrict)

	now := time.Now()
	entityUUID := "a1b2c3d4-0000-4000-8000-000000000001"
	workerTok := signTestRS256(t, "bao-1", workKey, map[string]any{
		"iss":         openbaoIssuer,
		"sub":         entityUUID,
		"workload":    "fhir-ingest-worker",
		"permissions": []string{"automation:write"},
		"aud":         "azra-fhir",
		"exp":         now.Add(5 * time.Minute).Unix(),
	})

	// Unscoped GET /fhir/r4/metadata (unauth and with worker Bearer token, no X-Azra-Tenant-Id) returns CapabilityStatement
	for _, hdrs := range []map[string]string{nil, {"Authorization": "Bearer " + workerTok}} {
		rMeta, metaBody := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/metadata", hdrs, nil)
		require.Equal(t, http.StatusOK, rMeta.StatusCode)
		var capStmt map[string]any
		require.NoError(t, json.Unmarshal(metaBody, &capStmt))
		assert.Equal(t, "CapabilityStatement", capStmt["resourceType"])
		assert.Equal(t, "4.0.1", capStmt["fhirVersion"])
		restList, _ := capStmt["rest"].([]any)
		require.NotEmpty(t, restList)
		rest0, _ := restList[0].(map[string]any)
		interactions, _ := rest0["interaction"].([]any)
		var hasTransaction bool
		for _, item := range interactions {
			if m, ok := item.(map[string]any); ok && m["code"] == "transaction" {
				hasTransaction = true
			}
		}
		assert.True(t, hasTransaction, "CapabilityStatement must advertise transaction interaction")
	}

	// Unscoped GET /fhir/r4/.well-known/smart-configuration succeeds without X-Azra-Tenant-Id
	rSMART, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/.well-known/smart-configuration", nil, nil)
	assert.Equal(t, http.StatusOK, rSMART.StatusCode)

	// Reserved discovery & operational segments reject POST both unauthenticated and authenticated (even with tenant header)
	dummyBundle := map[string]any{"resourceType": "Bundle", "type": "transaction", "entry": []any{}}
	for _, reservedPath := range []string{"/fhir/r4/metadata", "/fhir/r4/healthz"} {
		rUnauthPost, _ := doHardeningReq(t, http.MethodPost, ts.URL+reservedPath, nil, dummyBundle)
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusUnauthorized}, rUnauthPost.StatusCode, "unauth POST %s", reservedPath)

		rAuthPostNoHdr, _ := doHardeningReq(t, http.MethodPost, ts.URL+reservedPath, map[string]string{
			"Authorization": "Bearer " + workerTok,
		}, dummyBundle)
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusMethodNotAllowed}, rAuthPostNoHdr.StatusCode, "auth POST %s without header", reservedPath)

		rAuthPostWithHdr, _ := doHardeningReq(t, http.MethodPost, ts.URL+reservedPath, map[string]string{
			"Authorization":                "Bearer " + workerTok,
			server.DefaultTenantHeaderName: "acme-clinic",
		}, dummyBundle)
		assert.Contains(t, []int{http.StatusBadRequest, http.StatusMethodNotAllowed}, rAuthPostWithHdr.StatusCode, "auth POST %s with tenant header", reservedPath)
	}

	// Missing X-Azra-Tenant-Id is rejected even with valid cross-tenant workload token
	rNoTenant, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization": "Bearer " + workerTok,
	}, nil)
	assert.Equal(t, http.StatusBadRequest, rNoTenant.StatusCode)

	// Unlisted workload caller is rejected with 401
	rogueTok := signTestRS256(t, "bao-1", workKey, map[string]any{
		"iss":      openbaoIssuer,
		"sub":      entityUUID,
		"workload": "rogue-worker",
		"aud":      "azra-fhir",
		"exp":      now.Add(5 * time.Minute).Unix(),
	})
	rRogue, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + rogueTok,
		server.DefaultTenantHeaderName: "acme-clinic",
	}, nil)
	assert.Equal(t, http.StatusUnauthorized, rRogue.StatusCode)

	// Authorized worker creates and reads a Patient in X-Azra-Tenant-Id: acme-clinic
	rCreate, createdBody := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + workerTok,
		server.DefaultTenantHeaderName: "acme-clinic",
	}, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "OpenBaoWorker"}},
	})
	require.Equal(t, http.StatusCreated, rCreate.StatusCode)

	var createdPat map[string]any
	require.NoError(t, json.Unmarshal(createdBody, &createdPat))
	patID, _ := createdPat["id"].(string)
	require.NotEmpty(t, patID)

	rGet, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient/"+patID, map[string]string{
		"Authorization":                "Bearer " + workerTok,
		server.DefaultTenantHeaderName: "acme-clinic",
	}, nil)
	require.Equal(t, http.StatusOK, rGet.StatusCode)

	// Flat transaction Bundle with urn:uuid: references under strict RI + local-ref + Idempotency-Key replay
	txBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry": []map[string]any{
			{
				"fullUrl": "urn:uuid:11111111-1111-1111-1111-111111111111",
				"resource": map[string]any{
					"resourceType": "Patient",
					"name":         []map[string]any{{"family": "OpenBaoBundle"}},
				},
				"request": map[string]any{"method": "POST", "url": "Patient"},
			},
			{
				"resource": map[string]any{
					"resourceType": "Observation",
					"status":       "final",
					"code":         map[string]any{"text": "Heart rate"},
					"subject":      map[string]any{"reference": "urn:uuid:11111111-1111-1111-1111-111111111111"},
				},
				"request": map[string]any{"method": "POST", "url": "Observation"},
			},
		},
	}
	txHeaders := map[string]string{
		"Authorization":                "Bearer " + workerTok,
		server.DefaultTenantHeaderName: "acme-clinic",
		"Idempotency-Key":              "tx-openbao-1",
	}
	rTx1, txBody1 := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4", txHeaders, txBundle)
	require.Equal(t, http.StatusOK, rTx1.StatusCode, "tx response: %s", string(txBody1))
	var txResp1 map[string]any
	require.NoError(t, json.Unmarshal(txBody1, &txResp1))
	assert.Equal(t, "Bundle", txResp1["resourceType"])
	assert.Equal(t, "transaction-response", txResp1["type"])

	rTx2, txBody2 := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4", txHeaders, txBundle)
	require.Equal(t, http.StatusOK, rTx2.StatusCode)
	assert.Equal(t, string(txBody1), string(txBody2))

	auds, _, err := st.QueryAuditEvents(context.Background(), store.AuditQueryParams{
		TenantID:     "acme-clinic",
		AgentSubject: entityUUID,
	})
	require.NoError(t, err)
	require.NotEmpty(t, auds)
	assert.True(t, auds[0].OperatorCrossTenant)
	assert.Equal(t, openbaoIssuer, auds[0].AgentIssuer)
}

func TestSecurityHardening_OpenBaoPerIssuerRoleToScopesIsolation(t *testing.T) {
	sharedKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwksRaw, err := json.Marshal(auth.JWKSet{Keys: []auth.JWK{testRSAPublicJWK("iso-1", &sharedKey.PublicKey)}})
	require.NoError(t, err)

	openbaoIssuer := "https://openbao.openbao-system:8200/v1/identity/oidc"
	humanIssuer := "https://id.dev.azra-ai.com"

	val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
		RoleToScopes: map[string]string{
			"tenant-admin": "system/*.*",
			"clinician":    "user/Patient.rs",
		},
		Document: auth.TrustDocument{
			Issuers: []auth.TrustIssuer{
				{
					Issuer:            openbaoIssuer,
					Audiences:         []string{"azra-fhir"},
					JWKS:              jwksRaw,
					SigningAlgorithms: []string{"RS256"},
					Claims: auth.TrustClaims{
						Shape:        auth.TrustClaimShapeList,
						SubjectClaim: "workload",
						TenantsClaim: "tenants",
						RolesClaim:   "permissions",
					},
					RoleToScopes: map[string]string{
						"fhir:write": "system/*.cruds",
					},
				},
				{
					Issuer:            humanIssuer,
					Audiences:         []string{"flint"},
					JWKS:              jwksRaw,
					SigningAlgorithms: []string{"RS256"},
					Claims: auth.TrustClaims{
						Shape:        auth.TrustClaimShapeList,
						TenantsClaim: "tenants",
						RolesClaim:   "roles",
					},
					RoleToScopes: nil,
				},
			},
		},
	})
	require.NoError(t, err)

	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		RequireAuth:                     true,
		RequireTenantClaim:              true,
		RequireTenantHeader:             true,
		TenantHeaderName:                server.DefaultTenantHeaderName,
		DisableUnauthenticatedEndpoints: true,
	}, val)

	now := time.Now()
	baoValidTok := signTestRS256(t, "iso-1", sharedKey, map[string]any{
		"iss":         openbaoIssuer,
		"sub":         "00000000-0000-0000-0000-000000000099",
		"workload":    "first-fhir-worker",
		"tenants":     []string{"dev"},
		"permissions": []string{"fhir:write"},
		"aud":         "azra-fhir",
		"exp":         now.Add(5 * time.Minute).Unix(),
	})
	rBaoCreate, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + baoValidTok,
		server.DefaultTenantHeaderName: "dev",
	}, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "IsolatedBao"}},
	})
	assert.Equal(t, http.StatusCreated, rBaoCreate.StatusCode)

	// OpenBao token carrying global "tenant-admin" role must fail closed (403) because explicit roleToScopes isolates it
	baoLeakTok := signTestRS256(t, "iso-1", sharedKey, map[string]any{
		"iss":         openbaoIssuer,
		"sub":         "00000000-0000-0000-0000-000000000099",
		"workload":    "first-fhir-worker",
		"tenants":     []string{"dev"},
		"permissions": []string{"tenant-admin"},
		"aud":         "azra-fhir",
		"exp":         now.Add(5 * time.Minute).Unix(),
	})
	rBaoLeak, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + baoLeakTok,
		server.DefaultTenantHeaderName: "dev",
	}, nil)
	assert.Equal(t, http.StatusForbidden, rBaoLeak.StatusCode)

	// Human IdP with omitted roleToScopes still inherits global "tenant-admin" -> 200 OK
	humanTok := signTestRS256(t, "iso-1", sharedKey, map[string]any{
		"iss":     humanIssuer,
		"sub":     "human-admin-1",
		"tenants": []string{"dev"},
		"roles":   []string{"tenant-admin"},
		"aud":     "flint",
		"exp":     now.Add(5 * time.Minute).Unix(),
	})
	rHuman, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/Patient", map[string]string{
		"Authorization":                "Bearer " + humanTok,
		server.DefaultTenantHeaderName: "dev",
	}, nil)
	assert.Equal(t, http.StatusOK, rHuman.StatusCode)
}

type blockingIdempotencyStore struct {
	store.Store
	entered  chan struct{}
	release  chan struct{}
	calls    atomic.Int32
	casErr   error
	saveErr  error
	putCalls atomic.Int32
}

func (b *blockingIdempotencyStore) WriteResourceWithMeta(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if b.calls.Add(1) == 1 && b.entered != nil {
		close(b.entered)
		<-b.release
	}
	return b.Store.WriteResourceWithMeta(ctx, input)
}

func (b *blockingIdempotencyStore) CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	if b.casErr != nil {
		return store.ClusterStateRecord{}, false, b.casErr
	}
	if b.saveErr != nil && expectedVersion > 0 {
		return store.ClusterStateRecord{}, false, b.saveErr
	}
	return b.Store.CompareAndSwapClusterState(ctx, expectedVersion, rec)
}

func (b *blockingIdempotencyStore) PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	b.putCalls.Add(1)
	if b.saveErr != nil {
		return store.ClusterStateRecord{}, b.saveErr
	}
	return b.Store.PutClusterState(ctx, rec)
}

func TestSecurityHardening_IdempotencyDistributedLeaseAndNilLogger(t *testing.T) {
	t.Run("concurrent multi-replica retries return 409 in-progress then replay", func(t *testing.T) {
		ctx := context.Background()
		dbPath := filepath.Join(t.TempDir(), "idem-race.db")
		db, err := sql.Open("sqlite", dbPath)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		require.NoError(t, sqlite.RunMigrations(ctx, db, sqlite.JournalWAL))
		base := sqlite.New(db, sqlite.WithJournalMode(sqlite.JournalWAL), sqlite.WithDSN(dbPath))
		require.NoError(t, base.LoadFromDB(ctx))

		wrapped := &blockingIdempotencyStore{
			Store:   base,
			entered: make(chan struct{}),
			release: make(chan struct{}),
		}
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		srvA := server.New(wrapped, logger)
		t.Cleanup(func() { _ = srvA.Close() })
		server.RegisterDefaultResourceTypes(srvA)
		tsA := httptest.NewServer(srvA.Handler())
		t.Cleanup(tsA.Close)

		srvB := server.New(wrapped, logger)
		t.Cleanup(func() { _ = srvB.Close() })
		server.RegisterDefaultResourceTypes(srvB)
		tsB := httptest.NewServer(srvB.Handler())
		t.Cleanup(tsB.Close)

		patBody := map[string]any{
			"resourceType": "Patient",
			"name":         []map[string]any{{"family": "ConcurrentIdem"}},
		}
		headers := map[string]string{
			server.DefaultTenantHeaderName: "tenant-race",
			"Idempotency-Key":              "race-key-1",
		}

		type res struct {
			resp *testHTTPResp
			body []byte
		}
		doneA := make(chan res, 1)
		go func() {
			r, b := doHardeningReq(t, http.MethodPost, tsA.URL+"/fhir/r4/Patient", headers, patBody)
			doneA <- res{resp: r, body: b}
		}()

		<-wrapped.entered

		// Node B arrives while Node A still holds the in-progress lease.
		respInFlight, _ := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4/Patient", headers, patBody)
		assert.Equal(t, http.StatusConflict, respInFlight.StatusCode)
		assert.Equal(t, "1", respInFlight.Header.Get("Retry-After"))
		assert.Equal(t, int32(1), wrapped.calls.Load(), "in-flight duplicate must not enter WriteResourceWithMeta")

		// Release Node A and verify completion.
		close(wrapped.release)
		resA := <-doneA
		require.Equal(t, http.StatusCreated, resA.resp.StatusCode)

		// Node B retries after completion and receives the replayed response.
		respReplay, bodyReplay := doHardeningReq(t, http.MethodPost, tsB.URL+"/fhir/r4/Patient", headers, patBody)
		require.Equal(t, http.StatusCreated, respReplay.StatusCode)
		assert.Equal(t, "true", respReplay.Header.Get("X-Idempotency-Replayed"))
		assert.Equal(t, resA.resp.Header.Get("Location"), respReplay.Header.Get("Location"))
		assert.Equal(t, resA.body, bodyReplay)

		sr, err := base.Search(ctx, store.SearchParams{TenantID: "tenant-race", ResType: "Patient"})
		require.NoError(t, err)
		assert.Equal(t, 1, sr.Total)
	})

	t.Run("non-2xx releases lease so key can be retried", func(t *testing.T) {
		_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)
		headers := map[string]string{
			server.DefaultTenantHeaderName: "tenant-release",
			"Idempotency-Key":              "release-key-1",
		}
		badResp, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", headers, "{invalid-json")
		assert.GreaterOrEqual(t, badResp.StatusCode, 400)

		okResp, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/Patient", headers, map[string]any{
			"resourceType": "Patient",
			"name":         []map[string]any{{"family": "Recovered"}},
		})
		assert.Equal(t, http.StatusCreated, okResp.StatusCode)
	})

	t.Run("nil logger never panics on idempotency store failure or storeless replay", func(t *testing.T) {
		failStore := &blockingIdempotencyStore{
			Store:  sqlite.New(nil),
			casErr: errors.New("cluster state unavailable"),
		}
		srvFail := server.New(failStore, nil)
		t.Cleanup(func() { _ = srvFail.Close() })
		server.RegisterDefaultResourceTypes(srvFail)
		tsFail := httptest.NewServer(srvFail.Handler())
		t.Cleanup(tsFail.Close)

		respFail, _ := doHardeningReq(t, http.MethodPost, tsFail.URL+"/fhir/r4/t1/Patient", map[string]string{
			"Idempotency-Key": "nil-logger-fail",
		}, map[string]any{"resourceType": "Patient"})
		assert.Equal(t, http.StatusServiceUnavailable, respFail.StatusCode)

		// Save failure after 2xx write with nil logger must not panic (original line 137 bug).
		saveFailStore := &blockingIdempotencyStore{
			Store:   sqlite.New(nil),
			saveErr: errors.New("persist idempotency failed"),
		}
		srvSaveFail := server.New(saveFailStore, nil)
		t.Cleanup(func() { _ = srvSaveFail.Close() })
		server.RegisterDefaultResourceTypes(srvSaveFail)
		tsSaveFail := httptest.NewServer(srvSaveFail.Handler())
		t.Cleanup(tsSaveFail.Close)

		respSaveFail, _ := doHardeningReq(t, http.MethodPost, tsSaveFail.URL+"/fhir/r4/t1/Patient", map[string]string{
			"Idempotency-Key": "nil-logger-save-fail",
		}, map[string]any{"resourceType": "Patient"})
		assert.Equal(t, http.StatusCreated, respSaveFail.StatusCode)
		// Lost CAS during completion must NOT fall back to an unconditional PutClusterState overwrite.
		assert.Equal(t, int32(0), saveFailStore.putCalls.Load())

		// Storeless server with nil logger handles in-memory lease claim and release without panic.
		srvMem := server.New(nil, nil)
		t.Cleanup(func() { _ = srvMem.Close() })
		server.RegisterDefaultResourceTypes(srvMem)
		tsMem := httptest.NewServer(srvMem.Handler())
		t.Cleanup(tsMem.Close)

		respMem, _ := doHardeningReq(t, http.MethodPost, tsMem.URL+"/fhir/r4/t1/Patient", map[string]string{
			"Idempotency-Key": "nil-logger-mem",
		}, "{invalid-json")
		assert.Equal(t, http.StatusBadRequest, respMem.StatusCode)

		// Storeless server with nil logger returns 503 cleanly on valid create instead of panicking.
		respMemValid, _ := doHardeningReq(t, http.MethodPost, tsMem.URL+"/fhir/r4/t1/Patient", map[string]string{
			"Idempotency-Key": "nil-logger-mem-valid",
		}, map[string]any{"resourceType": "Patient"})
		assert.Equal(t, http.StatusServiceUnavailable, respMemValid.StatusCode)
	})
}

func TestSecurityHardening_DocsUIRejectsXSS(t *testing.T) {
	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	for _, bad := range []string{
		`";</script><script>alert(1)</script>`,
		`../etc`,
		`-leading-dash`,
	} {
		resp, err := ts.Client().Get(ts.URL + "/fhir/r4/$docs?tenant=" + url.QueryEscape(bad))
		require.NoError(t, err)
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, readErr)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "tenant=%q", bad)
		assert.NotContains(t, string(body), "<script>alert(1)</script>")
	}

	resp, err := ts.Client().Get(ts.URL + "/fhir/r4/$docs?tenant=acme-clinic_1")
	require.NoError(t, err)
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, readErr)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	assert.Contains(t, string(body), `const tenant = "acme-clinic_1";`)
	assert.Contains(t, string(body), `/fhir/r4/acme-clinic_1/openapi.json`)

	respDef, err := ts.Client().Get(ts.URL + "/fhir/r4/$docs")
	require.NoError(t, err)
	bodyDef, readErr := io.ReadAll(respDef.Body)
	_ = respDef.Body.Close()
	require.NoError(t, readErr)
	assert.Equal(t, http.StatusOK, respDef.StatusCode)
	assert.Contains(t, string(bodyDef), `const tenant = "demo";`)
}

func TestSecurityHardening_BundleGetEntryTenantConfinement(t *testing.T) {
	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	respA, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-a/Patient", nil, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "FamilyA"}},
	})
	require.Equal(t, http.StatusCreated, respA.StatusCode)

	respB, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-b/Patient", nil, map[string]any{
		"resourceType": "Patient",
		"name":         []map[string]any{{"family": "FamilyB"}},
	})
	require.Equal(t, http.StatusCreated, respB.StatusCode)

	batch := map[string]any{
		"resourceType": "Bundle",
		"type":         "batch",
		"entry": []map[string]any{
			{"request": map[string]any{"method": "GET", "url": "Patient"}},
			{"request": map[string]any{"method": "GET", "url": "fhir/r4/tenant-b/Patient"}},
			{"request": map[string]any{"method": "GET", "url": "../tenant-b/Patient"}},
			{"request": map[string]any{"method": "GET", "url": "..%2Ftenant-b%2FPatient"}},
			{"request": map[string]any{"method": "GET", "url": "https://evil.example/fhir/r4/tenant-a/Patient"}},
		},
	}

	respBatch, rawBatch := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/tenant-a", nil, batch)
	require.Equal(t, http.StatusOK, respBatch.StatusCode)

	var out struct {
		Entry []struct {
			Resource json.RawMessage `json:"resource"`
			Response struct {
				Status string `json:"status"`
			} `json:"response"`
		} `json:"entry"`
	}
	require.NoError(t, json.Unmarshal(rawBatch, &out))
	require.Len(t, out.Entry, 5)

	assert.True(t, strings.HasPrefix(out.Entry[0].Response.Status, "200"), out.Entry[0].Response.Status)
	assert.Contains(t, string(out.Entry[0].Resource), "FamilyA")
	assert.NotContains(t, string(out.Entry[0].Resource), "FamilyB")

	assert.True(t, strings.HasPrefix(out.Entry[1].Response.Status, "403"), out.Entry[1].Response.Status)
	assert.True(t, strings.HasPrefix(out.Entry[2].Response.Status, "400"), out.Entry[2].Response.Status)
	assert.True(t, strings.HasPrefix(out.Entry[3].Response.Status, "400"), out.Entry[3].Response.Status)
	assert.True(t, strings.HasPrefix(out.Entry[4].Response.Status, "400"), out.Entry[4].Response.Status)
}

func TestSecurityHardening_OAuthAuthorizeRedirectURIValidation(t *testing.T) {
	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)
	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, bad := range []string{
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"https://app.example/cb#frag",
		"https://good@evil.example/cb",
		"https:///nohost",
	} {
		reqURL := ts.URL + "/oauth2/authorize?response_type=code&client_id=test-app&redirect_uri=" + url.QueryEscape(bad)
		resp, err := noRedirect.Get(reqURL)
		require.NoError(t, err, bad)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "bad redirect_uri=%q", bad)
	}

	for _, good := range []string{
		"https://app.example/cb",
		"http://127.0.0.1:8080/cb",
		"myapp://callback",
	} {
		reqURL := ts.URL + "/oauth2/authorize?response_type=code&client_id=test-app&redirect_uri=" + url.QueryEscape(good)
		resp, err := noRedirect.Get(reqURL)
		require.NoError(t, err, good)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusFound, resp.StatusCode, "good redirect_uri=%q", good)
	}
}

func TestSecurityHardening_BinaryRawResponseXSSDefense(t *testing.T) {
	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	putHTMLResp, _ := doHardeningReq(t, http.MethodPut, ts.URL+"/fhir/r4/t1/Binary/bin-html", nil, map[string]any{
		"resourceType": "Binary",
		"id":           "bin-html",
		"contentType":  "text/html",
		"data":         base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>")),
	})
	require.Equal(t, http.StatusCreated, putHTMLResp.StatusCode)

	putPlainResp, _ := doHardeningReq(t, http.MethodPut, ts.URL+"/fhir/r4/t1/Binary/bin-plain", nil, map[string]any{
		"resourceType":    "Binary",
		"id":              "bin-plain",
		"contentType":     "text/plain",
		"data":            base64.StdEncoding.EncodeToString([]byte("hello clinical note")),
		"securityContext": map[string]any{"reference": "DocumentReference/doc-1"},
	})
	require.Equal(t, http.StatusCreated, putPlainResp.StatusCode)

	for _, path := range []string{
		"/fhir/r4/t1/Binary/bin-html",
		"/fhir/r4/t1/Binary/bin-html/_history/1",
	} {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		require.NoError(t, err)
		req.Header.Set("Accept", "text/html")
		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode, path)
		assert.Equal(t, "text/html", resp.Header.Get("Content-Type"), path)
		assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), path)
		assert.Equal(t, "default-src 'none'; sandbox", resp.Header.Get("Content-Security-Policy"), path)
		assert.Equal(t, "attachment", resp.Header.Get("Content-Disposition"), path)
	}

	plainReq, err := http.NewRequest(http.MethodGet, ts.URL+"/fhir/r4/t1/Binary/bin-plain", nil)
	require.NoError(t, err)
	plainReq.Header.Set("Accept", "text/plain")
	plainResp, err := ts.Client().Do(plainReq)
	require.NoError(t, err)
	plainBody, readErr := io.ReadAll(plainResp.Body)
	_ = plainResp.Body.Close()
	require.NoError(t, readErr)

	assert.Equal(t, http.StatusOK, plainResp.StatusCode)
	assert.Equal(t, "text/plain", plainResp.Header.Get("Content-Type"))
	assert.Equal(t, "DocumentReference/doc-1", plainResp.Header.Get("X-Security-Context"))
	assert.Equal(t, "hello clinical note", string(plainBody))
	assert.Equal(t, "nosniff", plainResp.Header.Get("X-Content-Type-Options"))
	assert.Equal(t, "default-src 'none'; sandbox", plainResp.Header.Get("Content-Security-Policy"))
	assert.Empty(t, plainResp.Header.Get("Content-Disposition"))
}

func TestSecurityHardening_GlobalSecurityHeaders(t *testing.T) {
	_, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	for _, tc := range []struct {
		path       string
		wantStatus int
	}{
		{"/healthz", http.StatusOK},
		{"/fhir/r4/t1/metadata", http.StatusOK},
		{"/fhir/r4/t1/Patient/does-not-exist", http.StatusNotFound},
	} {
		resp, err := ts.Client().Get(ts.URL + tc.path)
		require.NoError(t, err, tc.path)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		assert.Equal(t, tc.wantStatus, resp.StatusCode, tc.path)
		assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), tc.path)
		assert.Equal(t, "no-referrer", resp.Header.Get("Referrer-Policy"), tc.path)
	}
}

func TestSecurityHardening_NoUnboundedRequestBodyReads(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	var offenders []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, readErr := os.ReadFile(f)
		require.NoError(t, readErr, f)
		for idx, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "io.ReadAll(r.Body)") {
				offenders = append(offenders, f)
				t.Errorf("unbounded io.ReadAll(r.Body) in %s:%d: %s", f, idx+1, strings.TrimSpace(line))
			}
		}
	}
	assert.Empty(t, offenders)
}

func TestSecurityHardening_BulkImportSSRFRedirectAndPrivateBlocked(t *testing.T) {
	srv, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	var ndjsonHits atomic.Int32
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect-meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/ndjson":
			ndjsonHits.Add(1)
			w.Header().Set("Content-Type", "application/fhir+ndjson")
			_, _ = w.Write([]byte(`{"resourceType":"Patient","id":"ssrf-pat-1"}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(redirSrv.Close)

	makeImportBody := func(targetURL string) map[string]any {
		return map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "inputFormat", "valueString": "application/fhir+ndjson"},
				{
					"name": "input",
					"part": []map[string]any{
						{"name": "type", "valueString": "Patient"},
						{"name": "url", "valueUrl": targetURL},
					},
				},
			},
		}
	}

	// 1. Redirect to link-local metadata IP is always blocked by SSRF policy.
	respRedir, rawRedir := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/t1/$import", nil, makeImportBody(redirSrv.URL+"/redirect-meta"))
	assert.GreaterOrEqual(t, respRedir.StatusCode, 400)
	assert.Contains(t, string(rawRedir), "SSRF")

	// 2. When disallowPrivateWebhooks is enabled, loopback/private URLs are rejected without dialing.
	srv.SetDisallowPrivateWebhooks(true)
	respPriv, rawPriv := doHardeningReq(t, http.MethodPost, ts.URL+"/fhir/r4/t1/$import", nil, makeImportBody(redirSrv.URL+"/ndjson"))
	assert.GreaterOrEqual(t, respPriv.StatusCode, 400)
	assert.Contains(t, string(rawPriv), "SSRF")
	assert.Equal(t, int32(0), ndjsonHits.Load())
}

func TestSecurityHardening_CRDFhirServerSSRFBlocked(t *testing.T) {
	srv, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)
	srv.SetDisallowPrivateWebhooks(true)

	var ehrHits atomic.Int32
	ehrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ehrHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(ehrSrv.Close)

	body := map[string]any{
		"hook":              "order-dispatch",
		"hookInstance":      "inst-ssrf-1",
		"fhirServer":        ehrSrv.URL,
		"fhirAuthorization": map[string]any{"access_token": "tok"},
		"context": map[string]any{
			"patientId": "pat-1",
			"order":     "ServiceRequest/sr-1",
		},
	}

	resp, _ := doHardeningReq(t, http.MethodPost, ts.URL+"/cds-services/crd-order-dispatch", nil, body)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, int32(0), ehrHits.Load())
}

func TestSecurityHardening_WebSocketOriginAndMaxConns(t *testing.T) {
	srv, _, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{
		AllowedOrigins: []string{"https://trusted.example"},
	}, nil)
	srv.SetMaxWebSocketConns(1)

	// Disallowed Origin is rejected before upgrade (CSWSH defense).
	_, badStatus, _ := dialTestWS(t, ts.URL, "/fhir/r4/t1/$subscriptions-ws", map[string]string{
		"Origin": "https://evil.example",
	})
	assert.Equal(t, http.StatusForbidden, badStatus)

	// Allowed Origin succeeds and occupies the single permitted slot.
	ws1, okStatus, _ := dialTestWS(t, ts.URL, "/fhir/r4/t1/$subscriptions-ws", map[string]string{
		"Origin": "https://trusted.example",
	})
	require.Equal(t, http.StatusSwitchingProtocols, okStatus)
	require.NotNil(t, ws1)

	// Second concurrent connection receives 503 Service Unavailable.
	_, fullStatus, _ := dialTestWS(t, ts.URL, "/fhir/r4/t1/$subscriptions-ws", map[string]string{
		"Origin": "https://trusted.example",
	})
	assert.Equal(t, http.StatusServiceUnavailable, fullStatus)

	// Closing ws1 frees the slot for a subsequent upgrade.
	_ = ws1.conn.Close()
	require.Eventually(t, func() bool {
		ws2, st, _ := dialTestWS(t, ts.URL, "/fhir/r4/t1/$subscriptions-ws", map[string]string{
			"Origin": "https://trusted.example",
		})
		if st == http.StatusSwitchingProtocols && ws2 != nil {
			_ = ws2.conn.Close()
			return true
		}
		return false
	}, 2*time.Second, 20*time.Millisecond)
}
