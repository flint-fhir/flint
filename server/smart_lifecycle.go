package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/google/uuid"
)

// handleOAuthIntrospect implements POST /oauth2/introspect (RFC 7662 + SMART App Launch STU2).
func (s *Server) handleOAuthIntrospect(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()

	// Validate resource server / client credentials if supplied (Basic, client_secret_post, private_key_jwt, or Bearer).
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		rsToken := strings.TrimSpace(authHeader[7:])
		validator := s.tokenValidator
		if validator == nil {
			validator = s.getDevAuth()
		}
		if rsToken == "" || s.isTokenRevoked(rsToken) || validator == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Flint OAuth2"`)
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "invalid bearer token for introspection")
			return
		}
		if _, err := validator.ValidateToken(r.Context(), rsToken); err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Flint OAuth2"`)
			writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "invalid bearer token for introspection")
			return
		}
	} else if authHeader != "" || r.FormValue("client_assertion") != "" || r.FormValue("client_assertion_type") != "" || len(r.Form["client_secret"]) > 0 {
		if _, ok := s.authenticateOAuthClient(w, r); !ok {
			return
		}
	}

	rawToken := strings.TrimSpace(r.FormValue("token"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if rawToken == "" || s.isTokenRevoked(rawToken) {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"active": false})
		return
	}

	validator := s.tokenValidator
	if validator == nil {
		validator = s.getDevAuth()
	}
	if validator == nil {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"active": false})
		return
	}

	secCtx, err := validator.ValidateToken(r.Context(), rawToken)
	if err != nil || secCtx == nil {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"active": false})
		return
	}

	resp := map[string]any{
		"active":     true,
		"sub":        secCtx.GetSubject(),
		"token_type": "Bearer",
	}

	if parsed, parseErr := auth.ParseJWT(rawToken); parseErr == nil && parsed != nil {
		if parsed.Payload.Scope != "" {
			resp["scope"] = parsed.Payload.Scope
		}
		if parsed.Payload.ExpiresAt > 0 {
			resp["exp"] = parsed.Payload.ExpiresAt
		}
		if parsed.Payload.IssuedAt > 0 {
			resp["iat"] = parsed.Payload.IssuedAt
		}
		if parsed.Payload.Issuer != "" {
			resp["iss"] = parsed.Payload.Issuer
		}
		if parsed.Payload.Patient != "" {
			resp["patient"] = parsed.Payload.Patient
		}
		if parsed.Payload.Encounter != "" {
			resp["encounter"] = parsed.Payload.Encounter
		}
		if cid, ok := parsed.Payload.Extra["client_id"].(string); ok && cid != "" {
			resp["client_id"] = cid
		} else if parsed.Payload.Subject != "" {
			resp["client_id"] = parsed.Payload.Subject
		}
		if fu, ok := parsed.Payload.Extra["fhirUser"].(string); ok && fu != "" {
			resp["fhirUser"] = fu
		}
	} else {
		var rawScopes []string
		for _, sc := range secCtx.GetScopes() {
			rawScopes = append(rawScopes, sc.GetRaw())
		}
		resp["scope"] = strings.Join(rawScopes, " ")
		if secCtx.GetPatientId() != "" {
			resp["patient"] = secCtx.GetPatientId()
		}
		if secCtx.GetEncounterId() != "" {
			resp["encounter"] = secCtx.GetEncounterId()
		}
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// handleOAuthRevoke implements POST /oauth2/revoke (RFC 7009 OAuth 2.0 Token Revocation).
func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if r.Header.Get("Authorization") != "" || r.FormValue("client_assertion") != "" || r.FormValue("client_assertion_type") != "" || len(r.Form["client_secret"]) > 0 {
		if _, ok := s.authenticateOAuthClient(w, r); !ok {
			return
		}
	}
	rawToken := strings.TrimSpace(r.FormValue("token"))
	if rawToken != "" {
		var cascadeGrantID string
		if s.store != nil {
			if peeked, ok, err := s.store.PeekRefreshToken(r.Context(), rawToken); err == nil && ok && peeked.GrantID != "" {
				cascadeGrantID = peeked.GrantID
			}
		}
		if cascadeGrantID == "" {
			s.oauthMu.Lock()
			if s.refreshTokens != nil {
				if rt, ok := s.refreshTokens[rawToken]; ok && rt.GrantID != "" {
					cascadeGrantID = rt.GrantID
				}
			}
			s.oauthMu.Unlock()
		}
		if cascadeGrantID == "" && strings.Contains(rawToken, ".") {
			if parsed, err := auth.ParseJWT(rawToken); err == nil && parsed != nil {
				if gid, ok := parsed.Payload.Extra["grant_id"].(string); ok && gid != "" {
					cascadeGrantID = gid
				}
			}
		}
		s.revokeTokenInternal(r.Context(), rawToken, 24*time.Hour)
		if cascadeGrantID != "" {
			var siblingRTs []string
			s.oauthMu.Lock()
			for rtKey, rtVal := range s.refreshTokens {
				if rtVal.GrantID == cascadeGrantID {
					siblingRTs = append(siblingRTs, rtKey)
					delete(s.refreshTokens, rtKey)
				}
			}
			s.oauthMu.Unlock()
			s.revokeTokenInternal(r.Context(), "grant:"+cascadeGrantID, 24*time.Hour)
			for _, rtKey := range siblingRTs {
				s.revokeTokenInternal(r.Context(), rtKey, 24*time.Hour)
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func (s *Server) claimReplayNonce(ctx context.Context, nonceKey string, ttl time.Duration) bool {
	if nonceKey == "" {
		return false
	}
	if s.store != nil {
		claimed, err := s.store.ClaimNonce(ctx, nonceKey, ttl)
		return err == nil && claimed
	}
	if s.isTokenRevoked("nonce:" + nonceKey) {
		return false
	}
	s.revokeTokenInternal(ctx, "nonce:"+nonceKey, ttl)
	return true
}

func (s *Server) revokeTokenInternal(ctx context.Context, rawToken string, ttl time.Duration) {
	if s.store != nil {
		_ = s.store.RevokeToken(ctx, rawToken, ttl)
	}
	now := time.Now()
	s.oauthMu.Lock()
	if s.revokedTokens == nil {
		s.revokedTokens = make(map[string]time.Time)
	}
	if s.refreshTokens != nil {
		delete(s.refreshTokens, rawToken)
	}
	for k, ts := range s.revokedTokens {
		if now.Sub(ts) > 24*time.Hour {
			delete(s.revokedTokens, k)
		}
	}
	if len(s.revokedTokens) >= maxOAuthEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, ts := range s.revokedTokens {
			if oldestKey == "" || ts.Before(oldestTime) {
				oldestKey = k
				oldestTime = ts
			}
		}
		if oldestKey != "" {
			delete(s.revokedTokens, oldestKey)
		}
	}
	s.revokedTokens[rawToken] = now
	s.oauthMu.Unlock()
}

func (s *Server) isTokenRevoked(rawToken string) bool {
	if rawToken == "" {
		return false
	}
	s.oauthMu.Lock()
	_, revoked := s.revokedTokens[rawToken]
	s.oauthMu.Unlock()
	if revoked {
		return true
	}
	if s.store != nil {
		if dbRevoked, err := s.store.IsTokenRevoked(context.Background(), rawToken); err == nil && dbRevoked {
			return true
		}
	}
	if strings.Contains(rawToken, ".") {
		if parsed, err := auth.ParseJWT(rawToken); err == nil && parsed != nil {
			if gid, ok := parsed.Payload.Extra["grant_id"].(string); ok && gid != "" {
				grantKey := "grant:" + gid
				s.oauthMu.Lock()
				_, gRevoked := s.revokedTokens[grantKey]
				s.oauthMu.Unlock()
				if gRevoked {
					return true
				}
				if s.store != nil {
					if dbRevoked, err := s.store.IsTokenRevoked(context.Background(), grantKey); err == nil && dbRevoked {
						return true
					}
				}
			}
		}
	}
	return false
}

func writeOAuthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":             code,
		"error_description": desc,
	})
}

// handleOAuthRegister implements RFC 7591 OAuth 2.0 Dynamic Client Registration
// (POST /oauth2/register) for registering SMART public, symmetric, and asymmetric clients.
func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "failed to read client registration request")
		return
	}
	var rawMap map[string]any
	if err := json.Unmarshal(bodyBytes, &rawMap); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "malformed JSON client registration request")
		return
	}
	if _, hasSS := rawMap["software_statement"]; hasSS {
		s.handleUDAPClientRegistration(w, r, rawMap)
		return
	}
	if _, hasUDAP := rawMap["udap"]; hasUDAP {
		s.handleUDAPClientRegistration(w, r, rawMap)
		return
	}

	var req struct {
		ClientID                string      `json:"client_id"`
		ClientSecret            string      `json:"client_secret"`
		ClientName              string      `json:"client_name"`
		TokenEndpointAuthMethod string      `json:"token_endpoint_auth_method"`
		GrantTypes              []string    `json:"grant_types"`
		RedirectURIs            []string    `json:"redirect_uris"`
		Scope                   string      `json:"scope"`
		JWKS                    auth.JWKSet `json:"jwks"`
	}
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "malformed JSON client registration request")
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = "flint-client-" + uuid.NewString()
	}
	if len(req.JWKS.Keys) > 0 {
		for i := range req.JWKS.Keys {
			if _, err := req.JWKS.Keys[i].PublicKey(); err != nil {
				writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "invalid JWK in jwks.keys: "+err.Error())
				return
			}
		}
		s.RegisterOAuthClientJWKSet(clientID, req.JWKS)
	}
	authMethod := strings.TrimSpace(req.TokenEndpointAuthMethod)
	if authMethod == "" {
		if req.ClientSecret != "" {
			authMethod = "client_secret_basic"
		} else if len(req.JWKS.Keys) > 0 {
			authMethod = "private_key_jwt"
		} else {
			authMethod = "none"
		}
	}
	clientSecret := req.ClientSecret
	if (authMethod == "client_secret_basic" || authMethod == "client_secret_post") && clientSecret == "" {
		clientSecret = "flint-secret-" + uuid.NewString()
	}
	if clientSecret != "" {
		s.RegisterOAuthClientSecret(clientID, clientSecret)
	}
	grantTypes := req.GrantTypes
	if len(grantTypes) == 0 {
		grantTypes = []string{"client_credentials", "authorization_code", "refresh_token"}
	}
	resp := map[string]any{
		"client_id":                  clientID,
		"client_id_issued_at":        time.Now().Unix(),
		"client_name":                req.ClientName,
		"token_endpoint_auth_method": authMethod,
		"grant_types":                grantTypes,
		"scope":                      req.Scope,
	}
	if len(req.JWKS.Keys) > 0 {
		resp["jwks"] = req.JWKS
	}
	if len(req.RedirectURIs) > 0 {
		resp["redirect_uris"] = req.RedirectURIs
	}
	if clientSecret != "" {
		resp["client_secret"] = clientSecret
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}
