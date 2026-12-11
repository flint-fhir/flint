package mpi

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
)

func generateTestMachineKey(t *testing.T, pkcs8 bool, exp time.Time) (string, *rsa.PrivateKey) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	var pemBytes []byte
	if pkcs8 {
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		require.NoError(t, err)
		pemBytes = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	} else {
		pemBytes = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	}

	payload := map[string]any{
		"type":   "serviceaccount",
		"keyId":  "key-123",
		"userId": "user-svc-1",
		"key":    string(pemBytes),
	}
	if !exp.IsZero() {
		payload["expirationDate"] = exp.UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return string(raw), priv
}

func makeUnsignedTestJWT(exp time.Time) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	cBytes, _ := json.Marshal(map[string]any{"sub": "user-svc-1", "exp": exp.Unix()})
	c := base64.RawURLEncoding.EncodeToString(cBytes)
	return h + "." + c + ".sig"
}

func verifyRS256Assertion(t *testing.T, assertion string, pub *rsa.PublicKey, expectedUser, expectedIss string) {
	t.Helper()
	parts := splitDot3(t, assertion)

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	require.NoError(t, err)
	var hdr map[string]string
	require.NoError(t, json.Unmarshal(hdrBytes, &hdr))
	assert.Equal(t, "RS256", hdr["alg"])
	assert.Equal(t, "key-123", hdr["kid"])
	assert.Equal(t, "JWT", hdr["typ"])

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims struct {
		Iss string `json:"iss"`
		Sub string `json:"sub"`
		Aud string `json:"aud"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	require.NoError(t, json.Unmarshal(claimsBytes, &claims))
	assert.Equal(t, expectedUser, claims.Iss)
	assert.Equal(t, expectedUser, claims.Sub)
	assert.Equal(t, expectedIss, claims.Aud)
	assert.Equal(t, int64(60), claims.Exp-claims.Iat)

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	require.NoError(t, rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig))
}

func splitDot3(t *testing.T, tok string) [3]string {
	t.Helper()
	var out [3]string
	idx1 := -1
	idx2 := -1
	for i := 0; i < len(tok); i++ {
		if tok[i] == '.' {
			if idx1 == -1 {
				idx1 = i
			} else if idx2 == -1 {
				idx2 = i
			} else {
				t.Fatalf("expected 3 JWT parts in %q", tok)
			}
		}
	}
	require.True(t, idx1 > 0 && idx2 > idx1+1 && idx2 < len(tok)-1, "expected 3 JWT parts in %q", tok)
	out[0] = tok[:idx1]
	out[1] = tok[idx1+1 : idx2]
	out[2] = tok[idx2+1:]
	return out
}

func TestZitadelTokenSource_MintCacheAndEarlyRefresh(t *testing.T) {
	keyJSON, priv := generateTestMachineKey(t, true, time.Time{})
	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var nowMu sync.Mutex
	curNow := now
	getNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		curNow = curNow.Add(d)
		nowMu.Unlock()
	}

	var calls atomic.Int32
	var seenPaths []string
	var seenScopes []string
	var issURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, r.ParseForm())
		assert.Equal(t, jwtBearerGrantType, r.Form.Get("grant_type"))
		verifyRS256Assertion(t, r.Form.Get("assertion"), &priv.PublicKey, "user-svc-1", issURL)

		mu.Lock()
		seenPaths = append(seenPaths, r.URL.Path)
		seenScopes = append(seenScopes, r.Form.Get("scope"))
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": makeUnsignedTestJWT(getNow().Add(120*time.Second)) + "-" + string(rune('0'+n)),
			"expires_in":   120,
			"token_type":   "Bearer",
		})
	}))
	defer srv.Close()
	issURL = srv.URL

	ts, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     srv.URL + "/",
		Audience:   "387152372670922838",
		KeyJSON:    keyJSON,
		HTTPClient: srv.Client(),
	})
	require.NoError(t, err)
	ts.now = getNow

	// First mint for org-a
	tok1, err := ts.TenantToken(context.Background(), "org-a", 30*time.Second)
	require.NoError(t, err)
	assert.Contains(t, tok1, ".sig-1")
	assert.Equal(t, int32(1), calls.Load())

	// Second call within TTL + early-refresh margin (120s - 10s = 110s > 30s+15s=45s) hits cache
	advance(10 * time.Second)
	tok2, err := ts.TenantToken(context.Background(), "org-a", 30*time.Second)
	require.NoError(t, err)
	assert.Equal(t, tok1, tok2)
	assert.Equal(t, int32(1), calls.Load())

	// Different tenant org-b mints separately
	tokB, err := ts.TenantToken(context.Background(), "org-b", 30*time.Second)
	require.NoError(t, err)
	assert.Contains(t, tokB, ".sig-2")
	assert.Equal(t, int32(2), calls.Load())

	// Advance past early-refresh window for org-a: total elapsed 80s -> remaining 40s <= 30s+15s=45s
	advance(70 * time.Second)
	tok3, err := ts.TenantToken(context.Background(), "org-a", 30*time.Second)
	require.NoError(t, err)
	assert.NotEqual(t, tok1, tok3)
	assert.Contains(t, tok3, ".sig-3")
	assert.Equal(t, int32(3), calls.Load())

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"/oauth/v2/token", "/oauth/v2/token", "/oauth/v2/token"}, seenPaths)
	assert.Equal(t, []string{
		"openid urn:zitadel:iam:org:project:id:387152372670922838:aud urn:zitadel:iam:org:projects:roles urn:zitadel:iam:org:roles:id:org-a",
		"openid urn:zitadel:iam:org:project:id:387152372670922838:aud urn:zitadel:iam:org:projects:roles urn:zitadel:iam:org:roles:id:org-b",
		"openid urn:zitadel:iam:org:project:id:387152372670922838:aud urn:zitadel:iam:org:projects:roles urn:zitadel:iam:org:roles:id:org-a",
	}, seenScopes)
}

func TestZitadelTokenSource_ConcurrentInflightDeduplication(t *testing.T) {
	keyJSON, _ := generateTestMachineKey(t, false, time.Time{})
	var calls atomic.Int32
	gate := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-gate
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "shared-tok",
			"expires_in":   300,
		})
	}))
	defer srv.Close()

	ts, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     srv.URL,
		Audience:   "aud-1",
		KeyJSON:    keyJSON,
		HTTPClient: srv.Client(),
	})
	require.NoError(t, err)

	const workers = 10
	var wg sync.WaitGroup
	results := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = ts.TenantToken(context.Background(), "org-shared", 30*time.Second)
		}(i)
	}
	// Let goroutines queue on inflight call, then release
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	assert.Equal(t, int32(1), calls.Load())
	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		assert.Equal(t, "shared-tok", results[i])
	}
}

func TestZitadelTokenSource_ErrorsAndValidation(t *testing.T) {
	validJSON, _ := generateTestMachineKey(t, false, time.Time{})
	expiredJSON, _ := generateTestMachineKey(t, false, time.Now().Add(-time.Hour))

	// EC key rejected
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ecDER, err := x509.MarshalPKCS8PrivateKey(ecKey)
	require.NoError(t, err)
	ecJSONBytes, _ := json.Marshal(map[string]string{
		"type":   "serviceaccount",
		"keyId":  "ec-1",
		"userId": "u-1",
		"key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ecDER})),
	})

	// Small 1024-bit RSA key rejected
	smallRSA, err := rsa.GenerateKey(rand.Reader, 1024)
	require.NoError(t, err)
	smallJSONBytes, _ := json.Marshal(map[string]string{
		"type":   "serviceaccount",
		"keyId":  "small-1",
		"userId": "u-1",
		"key":    string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(smallRSA)})),
	})

	badConfigs := []ZitadelTokenSourceConfig{
		{Issuer: "", Audience: "a", KeyJSON: validJSON},
		{Issuer: "ftp://bad", Audience: "a", KeyJSON: validJSON},
		{Issuer: "https://id.example", Audience: "", KeyJSON: validJSON},
		{Issuer: "https://id.example", Audience: "bad aud", KeyJSON: validJSON},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: ""},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: "{bad-json"},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: `{"type":"client_credentials","keyId":"k","userId":"u","key":"x"}`},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: `{"keyId":"","userId":"u","key":"x"}`},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: `{"keyId":"k","userId":"u","key":"not-pem"}`},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: string(ecJSONBytes)},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: string(smallJSONBytes)},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: expiredJSON},
		{Issuer: "https://id.example", Audience: "a", KeyJSON: validJSON, TokenEndpoint: "ftp://bad"},
	}
	for i, cfg := range badConfigs {
		_, err := NewZitadelTokenSource(cfg)
		require.Error(t, err, "config[%d] should fail", i)
	}

	// Nil receiver
	var nilTS *ZitadelTokenSource
	_, err = nilTS.TenantToken(context.Background(), "org-1", 0)
	require.Error(t, err)

	// HTTP 400 OAuth error response
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"unknown org"}`))
	}))
	defer errSrv.Close()

	tsErr, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     errSrv.URL,
		Audience:   "aud-1",
		KeyJSON:    validJSON,
		HTTPClient: errSrv.Client(),
	})
	require.NoError(t, err)
	_, err = tsErr.TenantToken(context.Background(), "", 0)
	require.Error(t, err)
	_, err = tsErr.TenantToken(context.Background(), "org-1", -time.Second)
	require.Error(t, err)
	_, err = tsErr.TenantToken(context.Background(), "org-1", 10*time.Second)
	require.ErrorContains(t, err, "invalid_grant")

	// Malformed JSON / empty token / short TTL / timeout
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer badJSONSrv.Close()
	tsBadJSON, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     badJSONSrv.URL,
		Audience:   "aud-1",
		KeyJSON:    validJSON,
		HTTPClient: badJSONSrv.Client(),
	})
	require.NoError(t, err)
	_, err = tsBadJSON.TenantToken(context.Background(), "org-1", 0)
	require.ErrorContains(t, err, "not valid JSON")

	shortSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok-short",
			"expires_in":   5,
		})
	}))
	defer shortSrv.Close()
	tsShort, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:             shortSrv.URL,
		Audience:           "aud-1",
		KeyJSON:            validJSON,
		EarlyRefreshMargin: -1,
		HTTPClient:         shortSrv.Client(),
	})
	require.NoError(t, err)
	_, err = tsShort.TenantToken(context.Background(), "org-1", 30*time.Second)
	require.ErrorContains(t, err, "shorter than required minTTL")

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()
	tsSlow, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     slowSrv.URL,
		Audience:   "aud-1",
		KeyJSON:    validJSON,
		HTTPClient: &http.Client{Timeout: 20 * time.Millisecond},
	})
	require.NoError(t, err)
	_, err = tsSlow.TenantToken(context.Background(), "org-1", 0)
	require.Error(t, err)
}

type stubTenantTokenSource struct {
	mu      sync.Mutex
	tenants []string
	token   string
	err     error
}

func (s *stubTenantTokenSource) TenantToken(_ context.Context, tenantID string, _ time.Duration) (string, error) {
	s.mu.Lock()
	s.tenants = append(s.tenants, tenantID)
	s.mu.Unlock()
	if s.err != nil {
		return "", s.err
	}
	return s.token, nil
}

type grpcTestServer struct {
	mpiv1.UnimplementedPatientMatcherServiceServer
	fn func(context.Context, *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error)
}

func (s *grpcTestServer) MatchPatients(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
	return s.fn(ctx, req)
}

func TestRemoteMatcher_TokenSourceAndTenantOrgMap(t *testing.T) {
	var (
		gotAuth       string
		gotTenantID   string
		gotTenantSlug string
		gotBodyTenant string
	)
	mpiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotTenantID = r.Header.Get("X-Azra-Tenant-Id")
		gotTenantSlug = r.Header.Get("X-Azra-Tenant-Slug")
		var req mpiv1.MatchPatientsRequest
		raw, _ := ioReadAll(r)
		require.NoError(t, proto.Unmarshal(raw, &req))
		gotBodyTenant = req.GetTenantId()

		respBytes, _ := proto.Marshal(&mpiv1.MatchPatientsResponse{
			Candidates: []*mpiv1.MatchCandidate{{Apid: "apid-1", Score: 0.99, MatchGrade: "certain"}},
		})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(respBytes)
	}))
	defer mpiSrv.Close()

	ts := &stubTenantTokenSource{token: "minted-jwt-1"}
	rm, err := NewRemoteMatcher(Config{
		Mode:         ModeConnect,
		Endpoint:     mpiSrv.URL,
		AuthHeader:   "Bearer fallback-ignored",
		TokenSource:  ts,
		TenantOrgMap: map[string]string{"acme-health": "387022926668431446"},
	})
	require.NoError(t, err)

	origReq := &mpiv1.MatchPatientsRequest{TenantId: "acme-health"}
	resp, err := rm.MatchPatients(context.Background(), origReq)
	require.NoError(t, err)
	require.Len(t, resp.GetCandidates(), 1)

	assert.Equal(t, "acme-health", origReq.GetTenantId(), "caller request must not be mutated")
	assert.Equal(t, []string{"387022926668431446"}, ts.tenants)
	assert.Equal(t, "Bearer minted-jwt-1", gotAuth)
	assert.Equal(t, "387022926668431446", gotTenantID)
	assert.Equal(t, "387022926668431446", gotBodyTenant)
	assert.Empty(t, gotTenantSlug, "X-Azra-Tenant-Slug must NOT be sent")

	// Empty tenant with TokenSource fails closed
	_, err = rm.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{})
	require.ErrorContains(t, err, "tenant ID is required")

	// TokenSource error fails closed
	ts.err = context.DeadlineExceeded
	_, err = rm.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "acme-health"})
	require.ErrorContains(t, err, "mint tenant token")

	// gRPC propagation with TokenSource + TenantOrgMap
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = lis.Close() }()

	var grpcAuth, grpcTenant string
	gs := grpc.NewServer()
	mpiv1.RegisterPatientMatcherServiceServer(gs, &grpcTestServer{
		fn: func(ctx context.Context, req *mpiv1.MatchPatientsRequest) (*mpiv1.MatchPatientsResponse, error) {
			if md, ok := metadata.FromIncomingContext(ctx); ok {
				if vals := md.Get("authorization"); len(vals) > 0 {
					grpcAuth = vals[0]
				}
				if vals := md.Get("x-azra-tenant-id"); len(vals) > 0 {
					grpcTenant = vals[0]
				}
			}
			return &mpiv1.MatchPatientsResponse{}, nil
		},
	})
	go func() { _ = gs.Serve(lis) }()
	defer gs.Stop()

	ts2 := &stubTenantTokenSource{token: "grpc-minted-tok"}
	rmGRPC, err := NewRemoteMatcher(Config{
		Mode:         ModeGRPC,
		Endpoint:     lis.Addr().String(),
		InsecureGRPC: true,
		TokenSource:  ts2,
		TenantOrgMap: map[string]string{"beta-health": "387022926668439999"},
	})
	require.NoError(t, err)
	defer func() { _ = rmGRPC.Close() }()

	_, err = rmGRPC.MatchPatients(context.Background(), &mpiv1.MatchPatientsRequest{TenantId: "beta-health"})
	require.NoError(t, err)
	assert.Equal(t, "Bearer grpc-minted-tok", grpcAuth)
	assert.Equal(t, "387022926668439999", grpcTenant)
}

func ioReadAll(r *http.Request) ([]byte, error) {
	defer func() { _ = r.Body.Close() }()
	var buf []byte
	tmp := make([]byte, 4096)
	for {
		n, err := r.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			if err.Error() == "EOF" {
				return buf, nil
			}
			return buf, err
		}
	}
}
