package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// SetSMARTConfig configures the SMART App Launch endpoints.
// In production, these point to your IdP (Keycloak/Zitadel).
func (s *Server) SetSMARTConfig(cfg SMARTConfig) {
	s.smartConfig = &cfg
}

func (s *Server) resolveSMARTConfig(r *http.Request) SMARTConfig {
	return s.resolveSMARTConfigForTenant(r, r.PathValue("tenant"))
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r != nil && (r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	host := ""
	if r != nil {
		host = r.Host
	}
	if host == "" {
		host = "localhost:8080"
	}
	return scheme + "://" + host
}

func (s *Server) resolveSMARTConfigForTenant(r *http.Request, explicitTenant string) SMARTConfig {
	tenant := strings.TrimSpace(explicitTenant)
	if tenant == "" && r != nil {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}
	if tenant == "" {
		tenant = "default"
	}
	baseOrigin := requestOrigin(r)
	defaultCfg := SMARTConfig{
		Issuer:                baseOrigin + "/fhir/r4/" + tenant,
		AuthorizationEndpoint: baseOrigin + "/oauth2/authorize",
		TokenEndpoint:         baseOrigin + "/oauth2/token",
		IntrospectionEndpoint: baseOrigin + "/oauth2/introspect",
		RevocationEndpoint:    baseOrigin + "/oauth2/revoke",
		RegistrationEndpoint:  baseOrigin + "/oauth2/register",
		JWKSURI:               baseOrigin + "/fhir/r4/" + tenant + "/.well-known/jwks.json",
	}
	if s.smartConfig == nil {
		return defaultCfg
	}
	out := *s.smartConfig
	if out.Issuer == "" {
		out.Issuer = defaultCfg.Issuer
	}
	if out.AuthorizationEndpoint == "" {
		out.AuthorizationEndpoint = defaultCfg.AuthorizationEndpoint
	}
	if out.TokenEndpoint == "" {
		out.TokenEndpoint = defaultCfg.TokenEndpoint
	}
	if out.IntrospectionEndpoint == "" {
		out.IntrospectionEndpoint = defaultCfg.IntrospectionEndpoint
	}
	if out.RevocationEndpoint == "" {
		out.RevocationEndpoint = defaultCfg.RevocationEndpoint
	}
	if out.RegistrationEndpoint == "" {
		out.RegistrationEndpoint = defaultCfg.RegistrationEndpoint
	}
	if out.JWKSURI == "" {
		out.JWKSURI = defaultCfg.JWKSURI
	}
	return out
}

func (s *Server) extractTenantFromAud(rawAud string) (string, bool) {
	trimmed := strings.TrimSpace(rawAud)
	if trimmed == "" {
		return "", true
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	if s.smartConfig != nil && s.smartConfig.Issuer != "" &&
		strings.EqualFold(strings.TrimRight(trimmed, "/"), strings.TrimRight(s.smartConfig.Issuer, "/")) {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i := 0; i+2 < len(parts); i++ {
			if parts[i] == "fhir" && parts[i+1] == "r4" && parts[i+2] != "" {
				return parts[i+2], true
			}
		}
		return "default", true
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "fhir" && parts[i+1] == "r4" {
			if i+2 < len(parts) && parts[i+2] != "" {
				return parts[i+2], true
			}
			return "default", true
		}
	}
	return "", false
}

// handleSMARTConfig serves /.well-known/smart-configuration.
// This is the discovery document that SMART apps and ONC (g)(10) test kits use to find auth endpoints.
func (s *Server) handleSMARTConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.resolveSMARTConfig(r)

	config := map[string]any{
		"issuer":                 cfg.Issuer,
		"jwks_uri":               cfg.JWKSURI,
		"authorization_endpoint": cfg.AuthorizationEndpoint,
		"token_endpoint":         cfg.TokenEndpoint,
		"introspection_endpoint": cfg.IntrospectionEndpoint,
		"revocation_endpoint":    cfg.RevocationEndpoint,
		"registration_endpoint":  cfg.RegistrationEndpoint,
		"token_endpoint_auth_methods_supported": []string{
			"client_secret_basic",
			"client_secret_post",
			"private_key_jwt",
		},
		"token_endpoint_auth_signing_alg_values_supported": []string{
			"RS256",
			"RS384",
			"ES256",
			"ES384",
		},
		"grant_types_supported": []string{
			"authorization_code",
			"client_credentials",
			"refresh_token",
		},
		"scopes_supported": []string{
			// SMART v2 granular scopes
			"patient/Patient.rs",
			"patient/Observation.rs",
			"patient/Condition.rs",
			"patient/Encounter.rs",
			"patient/MedicationRequest.rs",
			"patient/AllergyIntolerance.rs",
			"patient/Procedure.rs",
			"patient/DiagnosticReport.rs",
			"patient/Immunization.rs",
			"patient/Practitioner.rs",
			"patient/Organization.rs",
			"patient/*.rs",
			"user/*.cruds",
			"system/*.rs",
			// SMART v1 scopes
			"patient/Patient.read",
			"patient/Patient.write",
			"patient/Observation.read",
			"patient/Condition.read",
			"patient/Encounter.read",
			"patient/MedicationRequest.read",
			"patient/AllergyIntolerance.read",
			"patient/Procedure.read",
			"patient/DiagnosticReport.read",
			"patient/Immunization.read",
			"patient/ExplanationOfBenefit.read",
			"patient/Coverage.read",
			"patient/Organization.read",
			"patient/Practitioner.read",
			"patient/PractitionerRole.read",
			"patient/RelatedPerson.read",
			"patient/Location.read",
			"user/Patient.read",
			"user/Patient.write",
			"user/ExplanationOfBenefit.read",
			"user/Coverage.read",
			"user/Organization.read",
			"user/Practitioner.read",
			"user/PractitionerRole.read",
			"user/RelatedPerson.read",
			"user/Location.read",
			"user/*.read",
			"user/*.write",
			"system/Patient.read",
			"system/*.read",
			// Launch
			"launch",
			"launch/patient",
			"launch/encounter",
			// OpenID Connect
			"openid",
			"fhirUser",
			"profile",
			"offline_access",
		},
		"response_types_supported": []string{"code"},
		"code_challenge_methods_supported": []string{
			"S256", // PKCE required by SMART 2.0
		},
		"capabilities": []string{
			"launch-ehr",
			"launch-standalone",
			"client-public",
			"client-confidential-symmetric",
			"client-confidential-asymmetric",
			"context-ehr-patient",
			"context-ehr-encounter",
			"context-standalone-patient",
			"context-banner",
			"context-style",
			"permission-offline",
			"permission-patient",
			"permission-user",
			"permission-v1",
			"permission-v2",
			"authorize-post",
			"sso-openid-connect",
			"health-cards",
		},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(config)
}

// handleOIDCConfig serves /.well-known/openid-configuration for SMART sso-openid-connect conformance.
func (s *Server) handleOIDCConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.resolveSMARTConfig(r)
	doc := map[string]any{
		"issuer":                                           cfg.Issuer,
		"authorization_endpoint":                           cfg.AuthorizationEndpoint,
		"token_endpoint":                                   cfg.TokenEndpoint,
		"introspection_endpoint":                           cfg.IntrospectionEndpoint,
		"jwks_uri":                                         cfg.JWKSURI,
		"response_types_supported":                         []string{"code"},
		"grant_types_supported":                            []string{"authorization_code", "client_credentials", "refresh_token"},
		"subject_types_supported":                          []string{"public"},
		"id_token_signing_alg_values_supported":            []string{"RS256"},
		"scopes_supported":                                 []string{"openid", "profile", "fhirUser", "launch", "launch/patient", "offline_access"},
		"token_endpoint_auth_methods_supported":            []string{"client_secret_basic", "client_secret_post", "private_key_jwt"},
		"token_endpoint_auth_signing_alg_values_supported": []string{"RS256", "RS384", "ES256", "ES384"},
		"claims_supported":                                 []string{"sub", "iss", "aud", "exp", "iat", "fhirUser", "patient", "encounter"},
		"code_challenge_methods_supported":                 []string{"S256"},
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(doc)
}

// handleJWKS serves /.well-known/jwks.json containing the server's public signing keys.
func (s *Server) handleJWKS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if da := s.getDevAuth(); da != nil {
		_ = json.NewEncoder(w).Encode(da.JWKS())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{}})
}

// handleSMARTStyle serves /oauth2/smart-style.json for SMART App Launch context-style conformance.
func (s *Server) handleSMARTStyle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"color_background":     "#edeae3",
		"color_error":          "#9e2d2d",
		"color_highlight":      "#69b5ce",
		"color_modal_backdrop": "",
		"color_success":        "#498e49",
		"color_text":           "#303030",
		"dim_border_radius":    "6px",
		"dim_font_size":        "13px",
		"dim_spacing_size":     "20px",
		"font_family_body":     "Georgia, Times, 'Times New Roman', serif",
		"font_family_heading":  "'HelveticaNeue-Light', Helvetica, Arial, 'Lucida Grande', sans-serif",
	})
}

func smartStyleURLFromConfig(cfg SMARTConfig) string {
	if tokURL := strings.TrimRight(strings.TrimSpace(cfg.TokenEndpoint), "/"); strings.HasSuffix(tokURL, "/oauth2/token") {
		return strings.TrimSuffix(tokURL, "/token") + "/smart-style.json"
	}
	return "http://localhost:8080/oauth2/smart-style.json"
}
