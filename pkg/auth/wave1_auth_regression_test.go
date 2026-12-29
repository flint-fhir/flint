package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	authv1 "github.com/flint-fhir/flint/gen/go/flint/auth/v1"
)

func TestWave1TokenValueMatchesConstraintRejectsSystemlessForPinnedSystem(t *testing.T) {
	if TokenValueMatchesConstraint("laboratory", "http://terminology.hl7.org/CodeSystem/observation-category|laboratory") {
		t.Fatal("expected system-less candidate to fail system-pinned constraint")
	}
	if !TokenValueMatchesConstraint("http://terminology.hl7.org/CodeSystem/observation-category|laboratory", "http://terminology.hl7.org/CodeSystem/observation-category|laboratory") {
		t.Fatal("expected matching system|code to pass")
	}
	if !TokenValueMatchesConstraint("laboratory", "laboratory") {
		t.Fatal("expected unpinned constraint to match system-less candidate")
	}
}

func TestWave1JWKAlgKeyOpsEvenExponentAndExpiry(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	evenKey := JWK{
		Kty: "RSA",
		Kid: "even",
		N:   base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(4).Bytes()),
	}
	if _, err := evenKey.PublicKey(); err == nil {
		t.Fatal("expected even RSA exponent to be rejected")
	}

	set := JWKSet{
		Keys: []JWK{
			{Kty: "RSA", Kid: "k1", Alg: "RS256", KeyOps: []string{"encrypt"}, N: evenKey.N, E: base64.RawURLEncoding.EncodeToString(big.NewInt(65537).Bytes())},
			{Kty: "RSA", Kid: "k2", Alg: "RS256", KeyOps: []string{"verify"}, N: evenKey.N, E: base64.RawURLEncoding.EncodeToString(big.NewInt(65537).Bytes())},
		},
	}
	if _, err := set.FindKeyForAlg("k1", "RS256"); err == nil {
		t.Fatal("expected encrypt-only key_ops JWK to be rejected")
	}
	if _, err := set.FindKeyForAlg("k2", "PS256"); err == nil {
		t.Fatal("expected mismatched alg JWK to be rejected")
	}
	if _, err := set.FindKeyForAlg("k2", "RS256"); err != nil {
		t.Fatalf("expected matching verify/RS256 JWK to succeed: %v", err)
	}

	now := time.Unix(1000, 0)
	tok := &ParsedToken{Payload: JWTPayload{ExpiresAt: 1000}}
	if err := tok.VerifyClaimsAudiences("", nil, now); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected now==exp to be expired, got %v", err)
	}
}

func TestWave1TrustDocEmptyClaimsFailClosedAndRolePrecedence(t *testing.T) {
	secCtx := &authv1.SecurityContext{}
	err := applyListClaims(
		map[string]any{
			"tenants":            []any{},
			"roles":              []any{"clinician"},
			"active_tenant":      "victim",
			"active_tenant_slug": "victim-slug",
		},
		TrustClaims{
			Shape:                 "list",
			TenantsClaim:          "tenants",
			RolesClaim:            "roles",
			ActiveTenantClaim:     "active_tenant",
			ActiveTenantSlugClaim: "active_tenant_slug",
		},
		map[string]string{"clinician": "user/*.rs"},
		nil,
		secCtx,
	)
	if err != nil {
		t.Fatalf("applyListClaims: %v", err)
	}
	if secCtx.GetTenantId() != "" || len(secCtx.GetTenantGrants()) != 0 || len(secCtx.GetScopes()) != 0 {
		t.Fatalf("expected empty tenantsClaim to fail closed, got tenant=%q grants=%v scopes=%v",
			secCtx.GetTenantId(), secCtx.GetTenantGrants(), secCtx.GetScopes())
	}

	gmCtx := &authv1.SecurityContext{}
	err = applyGrantMapClaims(
		map[string]any{
			"grants":        map[string]any{},
			"active_tenant": "victim",
		},
		TrustClaims{
			Shape:             "grantMap",
			GrantsClaim:       "grants",
			ActiveTenantClaim: "active_tenant",
		},
		map[string]string{"admin": "system/*.*"},
		ParseScopes("user/Patient.rs"),
		gmCtx,
	)
	if err != nil {
		t.Fatalf("applyGrantMapClaims: %v", err)
	}
	if gmCtx.GetTenantId() != "" || len(gmCtx.GetScopes()) != 0 {
		t.Fatalf("expected empty grantsClaim with active_tenant to fail closed, got tenant=%q scopes=%v",
			gmCtx.GetTenantId(), gmCtx.GetScopes())
	}

	// Verify runtime RoleToScopes overrides static document RoleToScopes
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	jwksJSON, _ := json.Marshal(JWKSet{Keys: []JWK{rsaPublicJWK("k-prec", &priv.PublicKey)}})
	doc, err := ParseTrustDoc([]byte(`{
		"version": 1,
		"issuers": [{
			"issuer": "https://idp.example",
			"audiences": ["flint"],
			"jwks": ` + string(jwksJSON) + `,
			"signingAlgorithms": ["RS256"],
			"claims": {"shape": "list", "tenantsClaim": "tenants", "rolesClaim": "roles"}
		}],
		"roleToScopes": {"clinician": "user/*.*"}
	}`))
	if err != nil {
		t.Fatalf("ParseTrustDoc: %v", err)
	}
	val, err := NewTrustDocValidator(TrustDocConfig{
		Document:     doc,
		RoleToScopes: map[string]string{"clinician": "user/Patient.r"},
	})
	if err != nil {
		t.Fatalf("NewTrustDocValidator: %v", err)
	}
	tok := signRSAJWT(t, "RS256", "k-prec", priv, map[string]any{
		"iss":     "https://idp.example",
		"aud":     "flint",
		"sub":     "u1",
		"exp":     time.Now().Add(time.Minute).Unix(),
		"tenants": []string{"t1"},
		"roles":   []string{"clinician"},
	})
	got, err := val.ValidateToken(context.Background(), tok)
	if err != nil {
		t.Fatalf("ValidateToken: %v", err)
	}
	if Allows(got, "Observation", ActionDelete) {
		t.Fatalf("expected runtime RoleToScopes override to restrict clinician to Patient.r, got %v", got.GetScopes())
	}
}

func TestWave1OIDCValidatorRefusesJWKSRedirectAndDefaultsMinRSABits(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("JWKS fetch must not follow redirects")
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redir.Close()

	v, err := NewOIDCValidator(OIDCConfig{
		Issuer:  "https://idp.example",
		JWKSURL: redir.URL,
	})
	if err != nil {
		t.Fatalf("NewOIDCValidator: %v", err)
	}
	if v.cfg.MinRSABits != 2048 {
		t.Fatalf("expected default MinRSABits=2048, got %d", v.cfg.MinRSABits)
	}
	if _, err := v.fetchJWKS(context.Background()); err == nil {
		t.Fatal("expected JWKS redirect to fail")
	}
}
