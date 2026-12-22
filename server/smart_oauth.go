package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/google/uuid"
)

func validateOAuthRedirectURI(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return nil, errors.New("redirect_uri must not contain control characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return nil, errors.New("malformed redirect_uri")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, errors.New("redirect_uri must not contain a fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "javascript", "data", "vbscript", "file", "blob", "about":
		return nil, errors.New("disallowed redirect_uri scheme")
	case "http", "https":
		if u.Host == "" {
			return nil, errors.New("http/https redirect_uri requires a host")
		}
		if u.User != nil {
			return nil, errors.New("redirect_uri must not contain userinfo")
		}
	}
	return u, nil
}

// handleOAuthAuthorize implements GET/POST /oauth2/authorize for SMART App Launch v2.0.0 with PKCE S256.
func (s *Server) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	responseType := strings.TrimSpace(r.FormValue("response_type"))
	clientID := strings.TrimSpace(r.FormValue("client_id"))
	redirectURI := strings.TrimSpace(r.FormValue("redirect_uri"))
	scope := strings.TrimSpace(r.FormValue("scope"))
	if grantedScope := strings.TrimSpace(r.FormValue("granted_scope")); grantedScope != "" {
		scope = grantedScope
	}
	state := r.FormValue("state")
	nonce := r.FormValue("nonce")
	rawAud := strings.TrimSpace(r.FormValue("aud"))
	codeChallenge := strings.TrimSpace(r.FormValue("code_challenge"))
	codeChallengeMethod := strings.TrimSpace(r.FormValue("code_challenge_method"))
	patientID := cleanID(strings.TrimSpace(r.FormValue("patient")))
	encounterID := cleanID(strings.TrimSpace(r.FormValue("encounter")))
	launchParam := strings.TrimSpace(r.FormValue("launch"))

	if redirectURI == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "missing redirect_uri")
		return
	}
	u, err := validateOAuthRedirectURI(redirectURI)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if responseType != "" && responseType != "code" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_response_type", "only response_type=code is supported")
		return
	}

	tenant, audOK := s.extractTenantFromAud(rawAud)
	if !audOK {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid SMART aud parameter")
		return
	}
	if tenant == "" {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}

	udapCli, isUDAP := s.lookupUDAPClient(clientID)
	if isUDAP {
		if !udapCli.supportsGrant("authorization_code") {
			writeOAuthError(w, http.StatusBadRequest, "unauthorized_client", "UDAP client is not registered for authorization_code")
			return
		}
		if !slices.Contains(udapCli.RedirectURIs, redirectURI) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "unregistered redirect_uri for UDAP client")
			return
		}
	}

	// SMART App Launch STU2 requires PKCE S256; reject plain or missing code_challenge_method whenever
	// code_challenge is supplied, and require PKCE whenever aud is supplied or strict PKCE is enabled
	// (unless the client is an HL7 UDAP X.509 client whose Authorization Code flow omits PKCE).
	if codeChallenge != "" && !strings.EqualFold(codeChallengeMethod, "S256") {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "SMART v2 requires code_challenge_method=S256")
		return
	}
	if codeChallenge == "" && !isUDAP && (s.isPKCERequired() || rawAud != "") {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "SMART v2 requires PKCE code_challenge with code_challenge_method=S256")
		return
	}

	if launchParam != "" {
		if lc, ok := s.resolveLaunchContext(launchParam); ok {
			if patientID == "" && lc.PatientID != "" {
				patientID = lc.PatientID
			}
			if encounterID == "" && lc.EncounterID != "" {
				encounterID = lc.EncounterID
			}
			if tenant == "" && lc.Tenant != "" {
				tenant = lc.Tenant
			}
		} else if patientID == "" && s.store != nil {
			lookupTenant := tenant
			if lookupTenant == "" {
				lookupTenant = "default"
			}
			if _, err := s.store.ReadResourceWithMeta(r.Context(), lookupTenant, "Patient", launchParam); err == nil {
				patientID = launchParam
			}
		}
	}
	if patientID == "" {
		patientID = "pat-alice-001"
	}
	if encounterID == "" {
		encounterID = "enc-alice-001"
	}

	code := "flint-code-" + uuid.NewString()
	s.storeAuthCode(code, authCodeEntry{
		ClientID:            clientID,
		RedirectURI:         redirectURI,
		Scope:               scope,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeChallengeMethod,
		PatientID:           patientID,
		EncounterID:         encounterID,
		Tenant:              tenant,
		Nonce:               nonce,
		ExpiresAt:           time.Now().Add(5 * time.Minute),
	})

	q := u.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// authenticateOAuthClient authenticates a SMART OAuth2 client at /oauth2/token,
// /oauth2/introspect, or /oauth2/revoke supporting private_key_jwt, client_secret_basic,
// client_secret_post, and public clients.
func (s *Server) authenticateOAuthClient(w http.ResponseWriter, r *http.Request) (string, bool) {
	assertionType := strings.TrimSpace(r.FormValue("client_assertion_type"))
	assertion := strings.TrimSpace(r.FormValue("client_assertion"))
	if assertionType != "" || assertion != "" {
		if assertionType != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" || assertion == "" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion_type must be urn:ietf:params:oauth:client-assertion-type:jwt-bearer with a non-empty client_assertion")
			return "", false
		}
		parsed, err := auth.ParseJWT(assertion)
		if err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "malformed client_assertion JWT: "+err.Error())
			return "", false
		}
		switch parsed.Header.Alg {
		case "RS256", "RS384", "ES256", "ES384":
		default:
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "unsupported client_assertion signing algorithm: "+parsed.Header.Alg)
			return "", false
		}
		iss := strings.TrimSpace(parsed.Payload.Issuer)
		sub := strings.TrimSpace(parsed.Payload.Subject)
		if iss == "" || sub == "" || iss != sub {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion iss and sub must be non-empty and identical")
			return "", false
		}
		if formClientID := strings.TrimSpace(r.FormValue("client_id")); formClientID != "" && formClientID != iss {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_id does not match client_assertion iss")
			return "", false
		}
		cfg := s.resolveSMARTConfig(r)
		audValid := false
		for _, aud := range parsed.Payload.Audience {
			trimmedAud := strings.TrimRight(strings.TrimSpace(aud), "/")
			if trimmedAud != "" && (trimmedAud == strings.TrimRight(cfg.TokenEndpoint, "/") ||
				trimmedAud == strings.TrimRight(cfg.IntrospectionEndpoint, "/") ||
				trimmedAud == strings.TrimRight(cfg.RevocationEndpoint, "/") ||
				trimmedAud == strings.TrimRight(cfg.Issuer, "/") ||
				strings.HasSuffix(trimmedAud, "/oauth2/token") ||
				strings.HasSuffix(trimmedAud, "/oauth2/introspect") ||
				strings.HasSuffix(trimmedAud, "/oauth2/revoke")) {
				audValid = true
				break
			}
		}
		if !audValid {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion aud must identify the OAuth2 endpoint")
			return "", false
		}
		jti := strings.TrimSpace(parsed.Payload.JTI)
		if jti == "" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion missing required jti claim")
			return "", false
		}
		nowUnix := time.Now().Unix()
		if parsed.Payload.ExpiresAt <= nowUnix {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion has expired")
			return "", false
		}
		if parsed.Payload.ExpiresAt-nowUnix > 300 {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion exp must not exceed 5 minutes in the future")
			return "", false
		}
		if parsed.Payload.NotBefore != 0 && parsed.Payload.NotBefore > nowUnix+60 {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion nbf is in the future")
			return "", false
		}
		if len(parsed.RawSignature) < 64 {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "invalid client_assertion signature")
			return "", false
		}

		if _, isUDAP := s.lookupUDAPClient(iss); isUDAP || len(parsed.Header.X5c) > 0 || strings.TrimSpace(r.FormValue("udap")) == "1" {
			return s.authenticateUDAPClientAssertion(w, r, parsed, iss, jti)
		}

		regJWKSet, hasRegJWKSet := s.lookupOAuthClientJWKSet(iss)
		regJWK, hasRegJWK := s.lookupOAuthClientJWK(iss)
		s.oauthMu.Lock()
		requireReg := s.requireRegisteredClientJWK
		s.oauthMu.Unlock()

		if hasRegJWKSet {
			verified := false
			if jwk, err := regJWKSet.FindKey(parsed.Header.Kid); err == nil {
				if pubKey, pkErr := jwk.PublicKey(); pkErr == nil && parsed.VerifySignature(pubKey) == nil {
					verified = true
				}
			} else if parsed.Header.Kid == "" {
				for i := range regJWKSet.Keys {
					if pubKey, pkErr := regJWKSet.Keys[i].PublicKey(); pkErr == nil && parsed.VerifySignature(pubKey) == nil {
						verified = true
						break
					}
				}
			}
			if !verified {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion signature verification failed against registered client JWKS")
				return "", false
			}
		} else if hasRegJWK {
			pubKey, err := regJWK.PublicKey()
			if err != nil {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client", "invalid registered JWK for client: "+err.Error())
				return "", false
			}
			if err := parsed.VerifySignature(pubKey); err != nil {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion signature verification failed against registered client JWK")
				return "", false
			}
		} else if requireReg {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_id has no registered public key JWK")
			return "", false
		} else if parsed.Header.Jwk != nil {
			pubKey, err := parsed.Header.Jwk.PublicKey()
			if err != nil {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client", "invalid JWK in client_assertion header: "+err.Error())
				return "", false
			}
			if err := parsed.VerifySignature(pubKey); err != nil {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion signature verification failed")
				return "", false
			}
		} else if da := s.getDevAuth(); da != nil {
			if jwk, err := da.JWKS().FindKey(parsed.Header.Kid); err == nil {
				if pubKey, err := jwk.PublicKey(); err == nil {
					if err := parsed.VerifySignature(pubKey); err != nil {
						writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_assertion signature verification failed")
						return "", false
					}
				}
			}
		}

		if !s.claimReplayNonce(r.Context(), "oauth-jti:"+iss+":"+jti, 10*time.Minute) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "client_assertion jti has already been used (replay detected)")
			return "", false
		}
		return iss, true
	}

	if basicUser, basicPass, hasBasic := r.BasicAuth(); hasBasic {
		clientID := strings.TrimSpace(basicUser)
		if clientID == "" || basicPass == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "invalid HTTP Basic client credentials")
			return "", false
		}
		if formClientID := strings.TrimSpace(r.FormValue("client_id")); formClientID != "" && formClientID != clientID {
			w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "Basic auth client_id does not match form client_id")
			return "", false
		}
		regSecret, hasSecret := s.lookupOAuthClientSecret(clientID)
		if hasSecret && subtle.ConstantTimeCompare([]byte(basicPass), []byte(regSecret)) != 1 {
			if decPass, err := url.QueryUnescape(basicPass); err != nil || subtle.ConstantTimeCompare([]byte(decPass), []byte(regSecret)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
				writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "invalid client_secret")
				return "", false
			}
		}
		return clientID, true
	}

	formClientID := strings.TrimSpace(r.FormValue("client_id"))
	formSecret, hasFormSecret := r.Form["client_secret"]
	if hasFormSecret {
		secretVal := ""
		if len(formSecret) > 0 {
			secretVal = formSecret[0]
		}
		if formClientID == "" || secretVal == "" {
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "client_secret_post requires non-empty client_id and client_secret")
			return "", false
		}
		regSecret, hasSecret := s.lookupOAuthClientSecret(formClientID)
		if hasSecret && subtle.ConstantTimeCompare([]byte(secretVal), []byte(regSecret)) != 1 {
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "invalid client_secret")
			return "", false
		}
		return formClientID, true
	}

	if formClientID != "" {
		regSecret, hasSecret := s.lookupOAuthClientSecret(formClientID)
		if hasSecret && regSecret != "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "confidential client requires client_secret authentication")
			return "", false
		}
	}

	return formClientID, true
}

// handleOAuthToken implements POST /oauth2/token for SMART App Launch v2.0.0 and Backend Services.
func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	da := s.getDevAuth()
	if da == nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "OAuth signer not initialized")
		return
	}
	_ = r.ParseForm()
	grantType := r.FormValue("grant_type")

	switch grantType {
	case "authorization_code":
		reqClientID, ok := s.authenticateOAuthClient(w, r)
		if !ok {
			return
		}

		code := r.FormValue("code")
		codeVerifier := r.FormValue("code_verifier")

		entry, ok := s.consumeAuthCode(code)
		if !ok || time.Now().After(entry.ExpiresAt) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "invalid or expired authorization code")
			return
		}

		// RFC 6749 §4.1.3: enforce redirect_uri and client_id binding when provided
		if reqRedirectURI := strings.TrimSpace(r.FormValue("redirect_uri")); reqRedirectURI != "" && entry.RedirectURI != "" && reqRedirectURI != entry.RedirectURI {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "redirect_uri does not match authorization request")
			return
		}
		if entry.ClientID != "" {
			regSecret, hasSecret := s.lookupOAuthClientSecret(entry.ClientID)
			if hasSecret && regSecret != "" && reqClientID == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
				writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "confidential client requires client_secret authentication")
				return
			}
		}
		if reqClientID != "" && entry.ClientID != "" && reqClientID != entry.ClientID {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "client_id does not match authorization request")
			return
		}

		// Verify PKCE S256 if code_challenge was provided during authorize
		if entry.CodeChallenge != "" {
			if codeVerifier == "" {
				writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "missing PKCE code_verifier")
				return
			}
			sum := sha256.Sum256([]byte(codeVerifier))
			computed := base64.RawURLEncoding.EncodeToString(sum[:])
			if computed != entry.CodeChallenge {
				writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "PKCE S256 code_verifier mismatch")
				return
			}
		}

		scope := entry.Scope
		if scope == "" {
			scope = "patient/Patient.rs patient/Observation.rs openid fhirUser"
		}
		sub := "Practitioner/prac-cardiology-1"
		if strings.Contains(scope, "patient/") {
			sub = "Patient/" + entry.PatientID
		}

		audClientID := entry.ClientID
		if audClientID == "" {
			audClientID = reqClientID
		}
		if audClientID == "" {
			audClientID = "flint-smart-client"
		}

		cfg := s.resolveSMARTConfigForTenant(r, entry.Tenant)
		grantID := uuid.NewString()
		extra := map[string]any{
			"iss":       cfg.Issuer,
			"client_id": audClientID,
			"fhirUser":  sub,
			"encounter": entry.EncounterID,
			"jti":       uuid.NewString(),
			"grant_id":  grantID,
		}
		if entry.Tenant != "" {
			extra["tenant_id"] = entry.Tenant
		}
		accessToken, err := da.IssueToken(sub, scope, entry.PatientID, time.Hour, extra)
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", err.Error())
			return
		}

		idTokenExtra := map[string]any{
			"iss":      cfg.Issuer,
			"aud":      []string{audClientID},
			"fhirUser": sub,
			"profile":  sub,
			"jti":      uuid.NewString(),
		}
		if entry.Nonce != "" {
			idTokenExtra["nonce"] = entry.Nonce
		}
		idToken, err := da.IssueToken(sub, scope, entry.PatientID, time.Hour, idTokenExtra)
		if err != nil {
			idToken = accessToken
		}

		refreshToken := "flint-rt-" + uuid.NewString()
		s.storeRefreshToken(refreshToken, refreshTokenEntry{
			GrantID:     grantID,
			Subject:     sub,
			ClientID:    audClientID,
			PatientID:   entry.PatientID,
			EncounterID: entry.EncounterID,
			Tenant:      entry.Tenant,
			Nonce:       entry.Nonce,
			Scope:       scope,
			ExpiresAt:   time.Now().Add(24 * time.Hour),
		})

		resp := map[string]any{
			"access_token":        accessToken,
			"token_type":          "Bearer",
			"expires_in":          3600,
			"scope":               scope,
			"patient":             entry.PatientID,
			"encounter":           entry.EncounterID,
			"need_patient_banner": true,
			"smart_style_url":     smartStyleURLFromConfig(cfg),
			"id_token":            idToken,
			"refresh_token":       refreshToken,
		}
		if _, isUDAP := s.lookupUDAPClient(audClientID); isUDAP {
			resp["fhirContext"] = []map[string]any{
				{"reference": "Organization/org-flint-health"},
			}
			resp["intent"] = "summary"
			tenantCtx := strings.TrimSpace(entry.Tenant)
			if tenantCtx == "" {
				tenantCtx = "demo"
			}
			resp["tenant"] = tenantCtx
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)

	case "client_credentials":
		reqClientID, ok := s.authenticateOAuthClient(w, r)
		if !ok {
			return
		}
		subject := reqClientID
		if subject == "" {
			subject = "system-bulk-client"
		}

		scope := r.FormValue("scope")
		if udapCli, isUDAP := s.lookupUDAPClient(reqClientID); isUDAP {
			if !udapCli.supportsGrant("client_credentials") {
				writeOAuthError(w, http.StatusBadRequest, "unauthorized_client", "UDAP client is not registered for client_credentials")
				return
			}
			if scope == "" {
				scope = udapCli.Scope
			}
		}
		if scope == "" {
			scope = "system/*.rs"
		}
		patientID := strings.TrimSpace(r.FormValue("patient"))
		cfg := s.resolveSMARTConfig(r)
		accessToken, err := da.IssueToken(subject, scope, patientID, time.Hour, map[string]any{
			"iss":       cfg.Issuer,
			"client_id": subject,
			"jti":       uuid.NewString(),
		})
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", err.Error())
			return
		}
		resp := map[string]any{
			"access_token": accessToken,
			"token_type":   "Bearer",
			"expires_in":   3600,
			"scope":        scope,
		}
		if patientID != "" {
			resp["patient"] = patientID
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)

	case "refresh_token":
		reqClientID, ok := s.authenticateOAuthClient(w, r)
		if !ok {
			return
		}
		rawRT := strings.TrimSpace(r.FormValue("refresh_token"))
		if rawRT == "" || s.isTokenRevoked(rawRT) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "missing or revoked refresh_token")
			return
		}
		rtEntry, ok := s.consumeRefreshToken(rawRT)
		if !ok || time.Now().After(rtEntry.ExpiresAt) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "invalid or expired refresh_token")
			return
		}
		if rtEntry.ClientID != "" {
			regSecret, hasSecret := s.lookupOAuthClientSecret(rtEntry.ClientID)
			if hasSecret && regSecret != "" && reqClientID == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="Flint OAuth2"`)
				writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "confidential client requires client_secret authentication")
				return
			}
		}
		if reqClientID != "" && rtEntry.ClientID != "" && reqClientID != rtEntry.ClientID {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "client_id does not match refresh_token grant")
			return
		}

		reqScope := strings.TrimSpace(r.FormValue("scope"))
		effectiveScope := rtEntry.Scope
		if reqScope != "" {
			if !isScopeSubset(reqScope, rtEntry.Scope) {
				writeOAuthError(w, http.StatusBadRequest, "invalid_scope", "requested scope exceeds original grant")
				return
			}
			effectiveScope = reqScope
		}

		audClientID := rtEntry.ClientID
		if audClientID == "" {
			audClientID = reqClientID
		}
		if audClientID == "" {
			audClientID = "flint-smart-client"
		}

		cfg := s.resolveSMARTConfigForTenant(r, rtEntry.Tenant)
		grantID := rtEntry.GrantID
		if grantID == "" {
			grantID = uuid.NewString()
		}
		if s.isTokenRevoked("grant:" + grantID) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "refresh_token grant has been revoked")
			return
		}
		extra := map[string]any{
			"iss":       cfg.Issuer,
			"client_id": audClientID,
			"fhirUser":  rtEntry.Subject,
			"encounter": rtEntry.EncounterID,
			"jti":       uuid.NewString(),
			"grant_id":  grantID,
		}
		if rtEntry.Tenant != "" {
			extra["tenant_id"] = rtEntry.Tenant
		}
		accessToken, err := da.IssueToken(rtEntry.Subject, effectiveScope, rtEntry.PatientID, time.Hour, extra)
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", err.Error())
			return
		}

		idTokenExtra := map[string]any{
			"iss":      cfg.Issuer,
			"aud":      []string{audClientID},
			"fhirUser": rtEntry.Subject,
			"profile":  rtEntry.Subject,
			"jti":      uuid.NewString(),
		}
		if rtEntry.Nonce != "" {
			idTokenExtra["nonce"] = rtEntry.Nonce
		}
		idToken, err := da.IssueToken(rtEntry.Subject, effectiveScope, rtEntry.PatientID, time.Hour, idTokenExtra)
		if err != nil {
			idToken = accessToken
		}

		nextRefreshToken := "flint-rt-" + uuid.NewString()
		s.storeRefreshToken(nextRefreshToken, refreshTokenEntry{
			GrantID:     grantID,
			Subject:     rtEntry.Subject,
			ClientID:    audClientID,
			PatientID:   rtEntry.PatientID,
			EncounterID: rtEntry.EncounterID,
			Tenant:      rtEntry.Tenant,
			Nonce:       rtEntry.Nonce,
			Scope:       rtEntry.Scope,
			ExpiresAt:   time.Now().Add(24 * time.Hour),
		})
		resp := map[string]any{
			"access_token":        accessToken,
			"token_type":          "Bearer",
			"expires_in":          3600,
			"scope":               effectiveScope,
			"patient":             rtEntry.PatientID,
			"encounter":           rtEntry.EncounterID,
			"need_patient_banner": true,
			"smart_style_url":     smartStyleURLFromConfig(cfg),
			"id_token":            idToken,
			"refresh_token":       nextRefreshToken,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)

	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "supported grant_types: authorization_code, client_credentials, refresh_token")
	}
}
