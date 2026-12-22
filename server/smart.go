package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
	"github.com/google/uuid"
)

// SMARTConfig holds the SMART App Launch configuration.
// See: https://hl7.org/fhir/smart-app-launch/conformance.html
type SMARTConfig struct {
	// AuthorizationEndpoint is the OAuth2 authorize URL (from IdP)
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	// TokenEndpoint is the OAuth2 token URL (from IdP)
	TokenEndpoint string `json:"token_endpoint"`
	// IntrospectionEndpoint is the OAuth2 RFC 7662 token introspection URL
	IntrospectionEndpoint string `json:"introspection_endpoint,omitempty"`
	// RevocationEndpoint is the OAuth2 RFC 7009 token revocation URL
	RevocationEndpoint string `json:"revocation_endpoint,omitempty"`
	// RegistrationEndpoint is the OAuth2 RFC 7591 dynamic client registration URL
	RegistrationEndpoint string `json:"registration_endpoint,omitempty"`
	// JWKSURI is the JSON Web Key Set URL
	JWKSURI string `json:"jwks_uri,omitempty"`
	// Issuer is the FHIR server base URL
	Issuer string `json:"issuer"`
}

const maxOAuthEntries = 4096

// authCodeEntry stores an ephemeral OAuth2 authorization code and PKCE challenge.
type authCodeEntry struct {
	ClientID            string
	RedirectURI         string
	Scope               string
	CodeChallenge       string
	CodeChallengeMethod string
	PatientID           string
	EncounterID         string
	Tenant              string
	Nonce               string
	ExpiresAt           time.Time
}

// refreshTokenEntry stores an issued OAuth2 refresh token and its original grant context.
type refreshTokenEntry struct {
	GrantID     string
	Subject     string
	ClientID    string
	PatientID   string
	EncounterID string
	Tenant      string
	Nonce       string
	Scope       string
	ExpiresAt   time.Time
}

// launchContextEntry stores an ephemeral EHR launch session context (patient, encounter, tenant).
type launchContextEntry struct {
	PatientID   string
	EncounterID string
	Tenant      string
	ExpiresAt   time.Time
}

// RegisterOAuthClientJWK registers a trusted public JWK for a SMART client_id.
func (s *Server) RegisterOAuthClientJWK(clientID string, jwk auth.JWK) {
	cid := strings.TrimSpace(clientID)
	if cid == "" {
		return
	}
	if s.store != nil {
		if b, err := json.Marshal(jwk); err == nil {
			_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
				Namespace: "oauth_client_jwk",
				Key:       cid,
				Value:     b,
			})
		}
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.clientJWKs == nil {
		s.clientJWKs = make(map[string]auth.JWK)
	}
	s.clientJWKs[cid] = jwk
}

// RegisterOAuthClientJWKSet registers a trusted RFC 7517 JWKSet (containing one or more
// RSA/EC public signing keys) for a SMART client_id.
func (s *Server) RegisterOAuthClientJWKSet(clientID string, jwks auth.JWKSet) {
	cid := strings.TrimSpace(clientID)
	if cid == "" {
		return
	}
	if s.store != nil {
		if b, err := json.Marshal(jwks); err == nil {
			_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
				Namespace: "oauth_client_jwks",
				Key:       cid,
				Value:     b,
			})
		}
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.clientJWKSets == nil {
		s.clientJWKSets = make(map[string]auth.JWKSet)
	}
	s.clientJWKSets[cid] = jwks
}

// RegisterOAuthClientSecret registers a shared secret for a confidential symmetric OAuth2 client.
func (s *Server) RegisterOAuthClientSecret(clientID, clientSecret string) {
	cid := strings.TrimSpace(clientID)
	if cid == "" {
		return
	}
	if s.store != nil {
		_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
			Namespace: "oauth_client_secret",
			Key:       cid,
			Value:     []byte(clientSecret),
		})
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.clientSecrets == nil {
		s.clientSecrets = make(map[string]string)
	}
	s.clientSecrets[cid] = clientSecret
}

func (s *Server) lookupOAuthClientJWKSet(clientID string) (auth.JWKSet, bool) {
	s.oauthMu.Lock()
	set, ok := s.clientJWKSets[clientID]
	s.oauthMu.Unlock()
	if ok {
		return set, true
	}
	if s.store != nil {
		if rec, found, err := s.store.GetClusterState(context.Background(), "oauth_client_jwks", clientID); err == nil && found && rec != nil {
			var parsed auth.JWKSet
			if json.Unmarshal(rec.Value, &parsed) == nil {
				return parsed, true
			}
		}
	}
	return auth.JWKSet{}, false
}

func (s *Server) lookupOAuthClientJWK(clientID string) (auth.JWK, bool) {
	s.oauthMu.Lock()
	jwk, ok := s.clientJWKs[clientID]
	s.oauthMu.Unlock()
	if ok {
		return jwk, true
	}
	if s.store != nil {
		if rec, found, err := s.store.GetClusterState(context.Background(), "oauth_client_jwk", clientID); err == nil && found && rec != nil {
			var parsed auth.JWK
			if json.Unmarshal(rec.Value, &parsed) == nil {
				return parsed, true
			}
		}
	}
	return auth.JWK{}, false
}

func (s *Server) lookupOAuthClientSecret(clientID string) (string, bool) {
	s.oauthMu.Lock()
	sec, ok := s.clientSecrets[clientID]
	s.oauthMu.Unlock()
	if ok {
		return sec, true
	}
	if s.store != nil {
		if rec, found, err := s.store.GetClusterState(context.Background(), "oauth_client_secret", clientID); err == nil && found && rec != nil {
			return string(rec.Value), true
		}
	}
	return "", false
}

// SetRequireRegisteredClientJWK configures whether private_key_jwt assertions
// must match a key pre-registered via RegisterOAuthClientJWK / RegisterOAuthClientJWKSet.
func (s *Server) SetRequireRegisteredClientJWK(require bool) {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	s.requireRegisteredClientJWK = require
}

// SetRequirePKCE configures whether /oauth2/authorize requires a PKCE S256 code_challenge
// on all authorization requests (even when the SMART aud parameter is omitted).
func (s *Server) SetRequirePKCE(require bool) {
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	s.requirePKCE = require
}

func (s *Server) isPKCERequired() bool {
	s.oauthMu.Lock()
	req := s.requirePKCE
	s.oauthMu.Unlock()
	if req {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("FLINT_SMART_REQUIRE_PKCE")), "true")
}

// RegisterLaunchContext registers an EHR launch token mapped to a specific patient, encounter, and tenant.
func (s *Server) RegisterLaunchContext(launchID, patientID, encounterID, tenant string) {
	id := strings.TrimSpace(launchID)
	if id == "" {
		return
	}
	s.storeLaunchContext(id, launchContextEntry{
		PatientID:   strings.TrimSpace(patientID),
		EncounterID: strings.TrimSpace(encounterID),
		Tenant:      strings.TrimSpace(tenant),
		ExpiresAt:   time.Now().Add(15 * time.Minute),
	})
}

func (s *Server) storeLaunchContext(launchID string, entry launchContextEntry) {
	if s.store != nil {
		if b, err := json.Marshal(entry); err == nil {
			exp := entry.ExpiresAt.UTC()
			_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
				Namespace: "oauth_launch",
				Key:       launchID,
				TenantID:  entry.Tenant,
				Value:     b,
				ExpiresAt: &exp,
			})
			return
		}
	}
	now := time.Now()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.launchContexts == nil {
		s.launchContexts = make(map[string]launchContextEntry)
	}
	for k, v := range s.launchContexts {
		if now.After(v.ExpiresAt) {
			delete(s.launchContexts, k)
		}
	}
	if len(s.launchContexts) >= maxOAuthEntries {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.launchContexts {
			if oldestKey == "" || v.ExpiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.launchContexts, oldestKey)
		}
	}
	s.launchContexts[launchID] = entry
}

func (s *Server) resolveLaunchContext(launchID string) (launchContextEntry, bool) {
	if launchID == "" {
		return launchContextEntry{}, false
	}
	if s.store != nil {
		rec, found, err := s.store.GetClusterState(context.Background(), "oauth_launch", launchID)
		if err != nil || !found || rec == nil {
			return launchContextEntry{}, false
		}
		var entry launchContextEntry
		if json.Unmarshal(rec.Value, &entry) != nil {
			return launchContextEntry{}, false
		}
		if !entry.ExpiresAt.IsZero() && time.Now().After(entry.ExpiresAt) {
			return launchContextEntry{}, false
		}
		return entry, true
	}
	now := time.Now()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.launchContexts == nil {
		return launchContextEntry{}, false
	}
	entry, ok := s.launchContexts[launchID]
	if !ok {
		return launchContextEntry{}, false
	}
	if now.After(entry.ExpiresAt) {
		delete(s.launchContexts, launchID)
		return launchContextEntry{}, false
	}
	return entry, true
}

// handleOAuthLaunch implements POST /oauth2/launch for minting EHR launch context tokens
// used by SMART App Launch STU2 EHR launch sequences.
func (s *Server) handleOAuthLaunch(w http.ResponseWriter, r *http.Request) {
	var reqBody struct {
		Launch    string `json:"launch"`
		Patient   string `json:"patient"`
		Encounter string `json:"encounter"`
		Tenant    string `json:"tenant"`
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "json") {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&reqBody); err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "malformed JSON launch context request")
			return
		}
	} else {
		_ = r.ParseForm()
		reqBody.Launch = r.FormValue("launch")
		reqBody.Patient = r.FormValue("patient")
		reqBody.Encounter = r.FormValue("encounter")
		reqBody.Tenant = r.FormValue("tenant")
	}

	launchID := strings.TrimSpace(reqBody.Launch)
	if launchID == "" {
		launchID = "flint-launch-" + uuid.NewString()
	}
	patientID := cleanID(strings.TrimSpace(reqBody.Patient))
	if patientID == "" {
		patientID = "pat-alice-001"
	}
	encounterID := cleanID(strings.TrimSpace(reqBody.Encounter))
	if encounterID == "" {
		encounterID = "enc-alice-001"
	}
	tenant := strings.TrimSpace(reqBody.Tenant)

	s.RegisterLaunchContext(launchID, patientID, encounterID, tenant)

	resp := map[string]any{
		"launch":    launchID,
		"patient":   patientID,
		"encounter": encounterID,
	}
	if tenant != "" {
		resp["tenant"] = tenant
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) storeAuthCode(code string, entry authCodeEntry) {
	if s.store != nil {
		_ = s.store.SaveAuthCode(context.Background(), code, store.OAuthAuthCodeRecord{
			ClientID:            entry.ClientID,
			RedirectURI:         entry.RedirectURI,
			Scope:               entry.Scope,
			CodeChallenge:       entry.CodeChallenge,
			CodeChallengeMethod: entry.CodeChallengeMethod,
			PatientID:           entry.PatientID,
			EncounterID:         entry.EncounterID,
			TenantID:            entry.Tenant,
			Nonce:               entry.Nonce,
			ExpiresAt:           entry.ExpiresAt,
		})
		return
	}
	now := time.Now()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.oauthCodes == nil {
		s.oauthCodes = make(map[string]authCodeEntry)
	}
	for k, v := range s.oauthCodes {
		if now.After(v.ExpiresAt) {
			delete(s.oauthCodes, k)
		}
	}
	if len(s.oauthCodes) >= maxOAuthEntries {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.oauthCodes {
			if oldestKey == "" || v.ExpiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.oauthCodes, oldestKey)
		}
	}
	s.oauthCodes[code] = entry
}

func (s *Server) consumeAuthCode(code string) (authCodeEntry, bool) {
	if s.store != nil {
		rec, ok, err := s.store.ConsumeAuthCode(context.Background(), code)
		if err != nil || !ok {
			return authCodeEntry{}, false
		}
		return authCodeEntry{
			ClientID:            rec.ClientID,
			RedirectURI:         rec.RedirectURI,
			Scope:               rec.Scope,
			CodeChallenge:       rec.CodeChallenge,
			CodeChallengeMethod: rec.CodeChallengeMethod,
			PatientID:           rec.PatientID,
			EncounterID:         rec.EncounterID,
			Tenant:              rec.TenantID,
			Nonce:               rec.Nonce,
			ExpiresAt:           rec.ExpiresAt,
		}, true
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.oauthCodes == nil {
		return authCodeEntry{}, false
	}
	entry, ok := s.oauthCodes[code]
	if ok {
		delete(s.oauthCodes, code)
	}
	return entry, ok
}

func (s *Server) storeRefreshToken(token string, entry refreshTokenEntry) {
	if s.store != nil {
		_ = s.store.SaveRefreshToken(context.Background(), token, store.OAuthRefreshTokenRecord{
			Subject:     entry.Subject,
			GrantID:     entry.GrantID,
			ClientID:    entry.ClientID,
			TenantID:    entry.Tenant,
			PatientID:   entry.PatientID,
			EncounterID: entry.EncounterID,
			Scope:       entry.Scope,
			Nonce:       entry.Nonce,
			ExpiresAt:   entry.ExpiresAt,
		})
		return
	}
	now := time.Now()
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.refreshTokens == nil {
		s.refreshTokens = make(map[string]refreshTokenEntry)
	}
	for k, v := range s.refreshTokens {
		if now.After(v.ExpiresAt) {
			delete(s.refreshTokens, k)
		}
	}
	if len(s.refreshTokens) >= maxOAuthEntries {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.refreshTokens {
			if oldestKey == "" || v.ExpiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.refreshTokens, oldestKey)
		}
	}
	s.refreshTokens[token] = entry
}

func (s *Server) consumeRefreshToken(token string) (refreshTokenEntry, bool) {
	if s.store != nil {
		rec, ok, err := s.store.ConsumeRefreshToken(context.Background(), token)
		if err != nil || !ok {
			return refreshTokenEntry{}, false
		}
		return refreshTokenEntry{
			GrantID:     rec.GrantID,
			Subject:     rec.Subject,
			ClientID:    rec.ClientID,
			PatientID:   rec.PatientID,
			EncounterID: rec.EncounterID,
			Tenant:      rec.TenantID,
			Nonce:       rec.Nonce,
			Scope:       rec.Scope,
			ExpiresAt:   rec.ExpiresAt,
		}, true
	}
	s.oauthMu.Lock()
	defer s.oauthMu.Unlock()
	if s.refreshTokens == nil {
		return refreshTokenEntry{}, false
	}
	entry, ok := s.refreshTokens[token]
	if ok {
		delete(s.refreshTokens, token)
	}
	return entry, ok
}

func isScopeSubset(requested, granted string) bool {
	allowed := make(map[string]bool)
	for tok := range strings.FieldsSeq(granted) {
		allowed[tok] = true
	}
	for req := range strings.FieldsSeq(requested) {
		if !allowed[req] {
			return false
		}
	}
	return true
}
