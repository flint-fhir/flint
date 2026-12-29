package mpi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	jwtBearerGrantType         = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	defaultTokenEndpointPath   = "/oauth/v2/token"
	defaultEarlyRefreshMargin  = 15 * time.Second
	defaultTokenHTTPTimeout    = 10 * time.Second
	defaultAssertionLifetime   = 60 * time.Second
	defaultFallbackTokenTTL    = 5 * time.Minute
	minRSAKeyBits              = 2048
	maxTokenResponseBytes      = 1 << 20
	maxCachedTenantTokens      = 1024
	maxErrorDescriptionSnippet = 200
)

// TenantTokenSource mints short-lived tenant-scoped Bearer access tokens.
type TenantTokenSource interface {
	TenantToken(ctx context.Context, tenantID string, minTTL time.Duration) (string, error)
}

// ZitadelTokenSourceConfig configures a stdlib-only OAuth2 JWT-Bearer TenantTokenSource
// compatible with Zitadel's /oauth/v2/token endpoint.
type ZitadelTokenSourceConfig struct {
	Issuer             string
	Audience           string
	KeyJSON            string
	TokenEndpoint      string        // Optional; defaults to <Issuer>/oauth/v2/token
	EarlyRefreshMargin time.Duration // Optional safety window added on top of minTTL (default 15s; <0 disables)
	HTTPClient         *http.Client
}

type zitadelMachineKeyJSON struct {
	Type           string `json:"type"`
	KeyID          string `json:"keyId"`
	Key            string `json:"key"`
	UserID         string `json:"userId"`
	ExpirationDate string `json:"expirationDate,omitempty"`
}

type cachedTenantToken struct {
	token    string
	expiry   time.Time
	lifetime time.Duration
}

type inflightTokenCall struct {
	done  chan struct{}
	entry cachedTenantToken
	err   error
}

// ZitadelTokenSource exchanges a Zitadel RS256 machine-key JWT-bearer assertion for
// tenant-scoped access tokens and caches them per tenantID with early-refresh and
// concurrent in-flight request deduplication.
type ZitadelTokenSource struct {
	issuer        string
	audience      string
	tokenEndpoint string
	keyID         string
	userID        string
	privateKey    *rsa.PrivateKey
	keyExpiration time.Time
	earlyRefresh  time.Duration
	httpClient    *http.Client
	now           func() time.Time

	mu       sync.Mutex
	cache    map[string]cachedTenantToken
	inflight map[string]*inflightTokenCall
}

// NewZitadelTokenSource parses and validates the Zitadel machine-key JSON and constructs
// a stdlib-only TenantTokenSource.
func NewZitadelTokenSource(cfg ZitadelTokenSourceConfig) (*ZitadelTokenSource, error) {
	issuer := strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	if err := validateHTTPOrHTTPSURL("issuer", issuer); err != nil {
		return nil, err
	}
	audience := strings.TrimSpace(cfg.Audience)
	if err := validateNoWhitespaceOrControl("audience", audience); err != nil {
		return nil, err
	}

	tokenEndpoint := strings.TrimSpace(cfg.TokenEndpoint)
	if tokenEndpoint == "" {
		tokenEndpoint = issuer + defaultTokenEndpointPath
	} else if err := validateHTTPOrHTTPSURL("token endpoint", tokenEndpoint); err != nil {
		return nil, err
	}

	if strings.TrimSpace(cfg.KeyJSON) == "" {
		return nil, errors.New("mpi: zitadel token key JSON is required")
	}
	var keyFile zitadelMachineKeyJSON
	if err := json.Unmarshal([]byte(cfg.KeyJSON), &keyFile); err != nil {
		return nil, errors.New("mpi: zitadel token key JSON is invalid")
	}
	if keyFile.Type != "" && keyFile.Type != "serviceaccount" {
		return nil, fmt.Errorf("mpi: unsupported zitadel key type %q", keyFile.Type)
	}
	keyID := strings.TrimSpace(keyFile.KeyID)
	userID := strings.TrimSpace(keyFile.UserID)
	if keyID == "" || userID == "" || strings.TrimSpace(keyFile.Key) == "" {
		return nil, errors.New("mpi: zitadel token key JSON must carry keyId, userId, and key")
	}

	privKey, err := parseRSAPrivateKeyPEM(keyFile.Key)
	if err != nil {
		return nil, err
	}

	var keyExp time.Time
	if expStr := strings.TrimSpace(keyFile.ExpirationDate); expStr != "" {
		parsedExp, err := time.Parse(time.RFC3339, expStr)
		if err != nil {
			return nil, errors.New("mpi: zitadel token key expirationDate is not RFC 3339")
		}
		if !time.Now().Before(parsedExp) {
			return nil, fmt.Errorf("mpi: zitadel token key %s expired at %s", keyID, parsedExp.UTC().Format(time.RFC3339))
		}
		keyExp = parsedExp
	}

	earlyRefresh := cfg.EarlyRefreshMargin
	if earlyRefresh == 0 {
		earlyRefresh = defaultEarlyRefreshMargin
	} else if earlyRefresh < 0 {
		earlyRefresh = 0
	}

	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultTokenHTTPTimeout}
	}

	return &ZitadelTokenSource{
		issuer:        issuer,
		audience:      audience,
		tokenEndpoint: tokenEndpoint,
		keyID:         keyID,
		userID:        userID,
		privateKey:    privKey,
		keyExpiration: keyExp,
		earlyRefresh:  earlyRefresh,
		httpClient:    hc,
		now:           time.Now,
		cache:         make(map[string]cachedTenantToken),
		inflight:      make(map[string]*inflightTokenCall),
	}, nil
}

// TenantToken returns a cached or freshly minted Bearer token scoped to tenantID
// with at least minTTL remaining before expiration.
func (s *ZitadelTokenSource) TenantToken(ctx context.Context, tenantID string, minTTL time.Duration) (string, error) {
	if s == nil {
		return "", errors.New("mpi: token source is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	tenantID = strings.TrimSpace(tenantID)
	if err := validateNoWhitespaceOrControl("tenantID", tenantID); err != nil {
		return "", err
	}
	if minTTL < 0 {
		return "", errors.New("mpi: minTTL must not be negative")
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	now := s.now()
	s.mu.Lock()
	if entry, ok := s.cache[tenantID]; ok && s.isCacheEntryValid(entry, minTTL, now) {
		s.mu.Unlock()
		return entry.token, nil
	}

	if existing, ok := s.inflight[tenantID]; ok {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-existing.done:
		}
		if existing.err != nil {
			return "", existing.err
		}
		now := s.now()
		if s.isCacheEntryValid(existing.entry, minTTL, now) {
			return existing.entry.token, nil
		}
		if existing.entry.expiry.Sub(now) <= 0 {
			return "", errors.New("mpi: issued tenant token is already expired")
		}
		if minTTL > 0 && existing.entry.expiry.Sub(now) < minTTL {
			return "", fmt.Errorf("mpi: issued tenant token lifetime (%s) is shorter than required minTTL (%s)",
				existing.entry.expiry.Sub(now).Truncate(time.Second), minTTL)
		}
		return existing.entry.token, nil
	}

	call := &inflightTokenCall{done: make(chan struct{})}
	s.inflight[tenantID] = call
	s.mu.Unlock()

	// Run mint in a goroutine so the leader honors caller ctx cancellation/timeout
	// (e.g. RemoteMatcher's 3s deadline) while shared mint completes bounded in the background.
	go func() {
		mintCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.requestTimeout())
		entry, err := s.mint(mintCtx, tenantID)
		cancel()

		s.mu.Lock()
		delete(s.inflight, tenantID)
		if err == nil {
			s.rememberLocked(tenantID, entry)
		}
		call.entry = entry
		call.err = err
		close(call.done)
		s.mu.Unlock()
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-call.done:
	}

	if call.err != nil {
		return "", call.err
	}
	now = s.now()
	if call.entry.expiry.Sub(now) <= 0 {
		return "", errors.New("mpi: issued tenant token is already expired")
	}
	if minTTL > 0 && call.entry.expiry.Sub(now) < minTTL {
		return "", fmt.Errorf("mpi: issued tenant token lifetime (%s) is shorter than required minTTL (%s)",
			call.entry.expiry.Sub(now).Truncate(time.Second), minTTL)
	}
	return call.entry.token, nil
}

func (s *ZitadelTokenSource) isCacheEntryValid(entry cachedTenantToken, minTTL time.Duration, now time.Time) bool {
	if entry.token == "" {
		return false
	}
	remaining := entry.expiry.Sub(now)
	if remaining <= 0 {
		return false
	}
	safety := s.earlyRefresh
	if entry.lifetime > 0 && safety > entry.lifetime/4 {
		safety = entry.lifetime / 4
	}
	return remaining > minTTL+safety
}

func (s *ZitadelTokenSource) rememberLocked(tenantID string, entry cachedTenantToken) {
	if len(s.cache) >= maxCachedTenantTokens {
		now := s.now()
		for k, v := range s.cache {
			if !v.expiry.After(now) {
				delete(s.cache, k)
			}
		}
	}
	if len(s.cache) >= maxCachedTenantTokens {
		clear(s.cache)
	}
	s.cache[tenantID] = entry
}

func (s *ZitadelTokenSource) requestTimeout() time.Duration {
	if s.httpClient != nil && s.httpClient.Timeout > 0 {
		return s.httpClient.Timeout
	}
	return defaultTokenHTTPTimeout
}

func (s *ZitadelTokenSource) mint(ctx context.Context, tenantID string) (cachedTenantToken, error) {
	started := s.now()
	if !s.keyExpiration.IsZero() && !started.Before(s.keyExpiration) {
		return cachedTenantToken{}, fmt.Errorf("mpi: zitadel token key %s expired at %s",
			s.keyID, s.keyExpiration.UTC().Format(time.RFC3339))
	}

	assertion, err := s.signAssertion(started)
	if err != nil {
		return cachedTenantToken{}, err
	}

	form := url.Values{
		"grant_type": {jwtBearerGrantType},
		"assertion":  {assertion},
		"scope":      {zitadelTenantScope(s.audience, tenantID)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return cachedTenantToken{}, fmt.Errorf("mpi: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return cachedTenantToken{}, fmt.Errorf("mpi: token exchange request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponseBytes))
	if err != nil {
		return cachedTenantToken{}, fmt.Errorf("mpi: read token response: %w", err)
	}

	var tokenResp struct {
		AccessToken      string `json:"access_token"`
		ExpiresIn        int64  `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	decodeErr := json.Unmarshal(body, &tokenResp)
	clear(body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if decodeErr == nil && tokenResp.Error != "" {
			return cachedTenantToken{}, fmt.Errorf("mpi: token endpoint refused grant (%d): %s: %s",
				resp.StatusCode,
				truncateText(tokenResp.Error, maxErrorDescriptionSnippet),
				truncateText(tokenResp.ErrorDescription, maxErrorDescriptionSnippet))
		}
		return cachedTenantToken{}, fmt.Errorf("mpi: token endpoint returned HTTP %d", resp.StatusCode)
	}
	if decodeErr != nil {
		return cachedTenantToken{}, errors.New("mpi: token response is not valid JSON")
	}
	accessToken := strings.TrimSpace(tokenResp.AccessToken)
	if accessToken == "" {
		return cachedTenantToken{}, errors.New("mpi: token response carries empty access_token")
	}

	expiry := resolveTokenExpiry(accessToken, tokenResp.ExpiresIn, started)
	if !expiry.After(s.now()) {
		return cachedTenantToken{}, errors.New("mpi: issued access token is already expired")
	}
	return cachedTenantToken{
		token:    accessToken,
		expiry:   expiry,
		lifetime: expiry.Sub(started),
	}, nil
}

func (s *ZitadelTokenSource) signAssertion(now time.Time) (string, error) {
	headerBytes, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}{
		Alg: "RS256",
		Kid: s.keyID,
		Typ: "JWT",
	})
	if err != nil {
		return "", errors.New("mpi: encode assertion header")
	}

	claimsBytes, err := json.Marshal(struct {
		Iss string `json:"iss"`
		Sub string `json:"sub"`
		Aud string `json:"aud"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}{
		Iss: s.userID,
		Sub: s.userID,
		Aud: s.issuer,
		Iat: now.Unix(),
		Exp: now.Add(defaultAssertionLifetime).Unix(),
	})
	if err != nil {
		return "", errors.New("mpi: encode assertion claims")
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(claimsBytes)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", errors.New("mpi: sign RS256 assertion")
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func zitadelTenantScope(audience, tenantID string) string {
	return "openid urn:zitadel:iam:org:project:id:" + audience + ":aud urn:zitadel:iam:org:projects:roles urn:zitadel:iam:org:roles:id:" + tenantID
}

func resolveTokenExpiry(accessToken string, expiresIn int64, started time.Time) time.Time {
	var exp time.Time
	if jwtExp, ok := extractJWTExp(accessToken); ok {
		exp = jwtExp
	}
	if expiresIn > 0 {
		byLifetime := started.Add(time.Duration(expiresIn) * time.Second)
		if exp.IsZero() || byLifetime.Before(exp) {
			exp = byLifetime
		}
	}
	if exp.IsZero() {
		return started.Add(defaultFallbackTokenTTL)
	}
	return exp
}

func extractJWTExp(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0), true
}

func parseRSAPrivateKeyPEM(rawPEM string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(rawPEM))
	if block == nil {
		return nil, errors.New("mpi: zitadel token key is not valid PEM")
	}
	defer clear(block.Bytes)

	var privKey *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New("mpi: zitadel token key could not be parsed as PKCS#1 RSA private key")
		}
		privKey = parsed
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New("mpi: zitadel token key could not be parsed as PKCS#8 private key")
		}
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("mpi: zitadel token key must be an RSA private key")
		}
		privKey = rsaKey
	default:
		return nil, fmt.Errorf("mpi: unsupported PEM block type %q for zitadel token key", block.Type)
	}

	if privKey.N == nil || privKey.N.BitLen() < minRSAKeyBits {
		return nil, fmt.Errorf("mpi: zitadel RSA key must be at least %d bits", minRSAKeyBits)
	}
	return privKey, nil
}

func validateHTTPOrHTTPSURL(label, raw string) error {
	if raw == "" {
		return fmt.Errorf("mpi: %s is required", label)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("mpi: %s %q must be an absolute http or https URL", label, raw)
	}
	return nil
}

func validateNoWhitespaceOrControl(label, val string) error {
	if val == "" {
		return fmt.Errorf("mpi: %s is required", label)
	}
	for _, r := range val {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("mpi: %s must not contain whitespace or control characters", label)
		}
	}
	return nil
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
