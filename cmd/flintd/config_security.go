package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/postgres"
)

func buildStoreOptions(isolationMode postgres.TenantIsolationMode, getenv func(string) string) []postgres.Option {
	storeOpts := []postgres.Option{
		postgres.WithTenantIsolation(isolationMode),
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_TENANT_ROLE_SWITCH")), "true") {
		storeOpts = append(storeOpts, postgres.WithTenantRoleSwitch(true))
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_TENANT_AUTO_PROVISION")), "false") {
		storeOpts = append(storeOpts, postgres.WithAutoProvision(false))
	}
	return storeOpts
}

func configureCDSHooksAuth(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	if rawReq := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_REQUIRE_JWT")); rawReq != "" {
		req, err := strconv.ParseBool(rawReq)
		if err != nil {
			return fmt.Errorf("invalid FLINT_CDS_HOOKS_REQUIRE_JWT %q: %w", rawReq, err)
		}
		srv.SetCDSHooksRequireJWT(req)
		if req {
			logger.Info("CDS Hooks 2.0 strict RFC 7515 Client JWS enforcement enabled")
		}
	}

	if rawAllow := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_JKU_ALLOWLIST")); rawAllow != "" {
		var prefixes []string
		for part := range strings.SplitSeq(rawAllow, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				prefixes = append(prefixes, trimmed)
			}
		}
		if len(prefixes) > 0 {
			srv.SetCDSHooksAllowedJKUPrefixes(prefixes)
			logger.Info("CDS Hooks 2.0 JKU allowlist configured", "count", len(prefixes))
		}
	}

	if rawJWKS := strings.TrimSpace(getenv("FLINT_CDS_HOOKS_JWKS_JSON")); rawJWKS != "" {
		var single struct {
			Issuer string     `json:"issuer"`
			Keys   []auth.JWK `json:"keys"`
		}
		if err := json.Unmarshal([]byte(rawJWKS), &single); err == nil && strings.TrimSpace(single.Issuer) != "" && len(single.Keys) > 0 {
			srv.RegisterCDSClientJWKS(single.Issuer, auth.JWKSet{Keys: single.Keys})
			logger.Info("CDS Hooks 2.0 static client JWKS registered", "issuer", single.Issuer)
			return nil
		}

		var multi map[string]auth.JWKSet
		if err := json.Unmarshal([]byte(rawJWKS), &multi); err != nil {
			return fmt.Errorf("invalid FLINT_CDS_HOOKS_JWKS_JSON: %w", err)
		}
		for iss, set := range multi {
			if strings.TrimSpace(iss) == "" || len(set.Keys) == 0 {
				return fmt.Errorf("invalid FLINT_CDS_HOOKS_JWKS_JSON entry for issuer %q: non-empty issuer and keys required", iss)
			}
			srv.RegisterCDSClientJWKS(iss, set)
		}
		logger.Info("CDS Hooks 2.0 static client JWKS map registered", "issuers", len(multi))
	}
	return nil
}

func configureAuth(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	if err := configureCDSHooksAuth(srv, logger, getenv); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(getenv("FLINT_SMART_REQUIRE_CLIENT_JWK")), "true") {
		srv.SetRequireRegisteredClientJWK(true)
	}
	requirePKCE, err := parseOptionalBool(getenv("FLINT_SMART_REQUIRE_PKCE"), "FLINT_SMART_REQUIRE_PKCE")
	if err != nil {
		return err
	}
	if requirePKCE {
		srv.SetRequirePKCE(true)
	}

	roleToScopes, err := auth.ParseRoleToScopesMap(getenv("FLINT_OIDC_ROLE_TO_SCOPES"))
	if err != nil {
		return fmt.Errorf("invalid FLINT_OIDC_ROLE_TO_SCOPES: %w", err)
	}
	signingAlgs := splitCommaTrimmed(getenv("FLINT_OIDC_SIGNING_ALGS"))
	jwksURL := strings.TrimSpace(getenv("FLINT_OIDC_JWKS_URL"))

	if trustFile := firstNonEmpty(strings.TrimSpace(getenv("FLINT_IDENTITY_TRUST_FILE")), strings.TrimSpace(getenv("PLATFORM_IDENTITY_TRUST_FILE"))); trustFile != "" {
		doc, err := auth.LoadTrustDocFile(trustFile)
		if err != nil {
			return fmt.Errorf("load identity trust file: %w", err)
		}
		var principals []auth.TrustPrincipal
		if rawPrincipals := strings.TrimSpace(getenv("FLINT_TRUST_PRINCIPALS_JSON")); rawPrincipals != "" {
			if err := json.Unmarshal([]byte(rawPrincipals), &principals); err != nil {
				return fmt.Errorf("invalid FLINT_TRUST_PRINCIPALS_JSON: %w", err)
			}
		}
		allowHTTPJWKS, err := parseOptionalBool(getenv("FLINT_TRUST_ALLOW_HTTP_JWKS"), "FLINT_TRUST_ALLOW_HTTP_JWKS")
		if err != nil {
			return err
		}
		val, err := auth.NewTrustDocValidator(auth.TrustDocConfig{
			Document:               doc,
			Principals:             principals,
			RoleToScopes:           roleToScopes,
			AllowPlaintextHTTPJWKS: allowHTTPJWKS,
		})
		if err != nil {
			return fmt.Errorf("init trust doc validator: %w", err)
		}
		srv.SetTokenValidator(val)
		if logger != nil {
			logger.Info("Multi-issuer trust document auth enabled", "issuers", len(doc.Issuers), "principals", len(principals))
		}
		authURL := getenv("FLINT_SMART_AUTH_URL")
		tokenURL := getenv("FLINT_SMART_TOKEN_URL")
		smartIssuer := firstNonEmpty(strings.TrimSpace(getenv("FLINT_OIDC_ISSUER")), doc.Issuers[0].Issuer)
		if authURL != "" && tokenURL != "" {
			srv.SetSMARTConfig(server.SMARTConfig{
				Issuer:                smartIssuer,
				AuthorizationEndpoint: authURL,
				TokenEndpoint:         tokenURL,
			})
		}
		return nil
	}

	oidcIssuer := strings.TrimSpace(getenv("FLINT_OIDC_ISSUER"))
	if oidcIssuer == "" {
		if strings.EqualFold(strings.TrimSpace(getenv("FLINT_SMART_ENFORCE_DEV_AUTH")), "true") {
			srv.EnableDevTokenEnforcement()
			logger.Info("Built-in SMART v2 OAuth2 bearer enforcement enabled")
		}
		return nil
	}
	oidcAudience := getenv("FLINT_OIDC_AUDIENCE")
	idpProvider := getenv("FLINT_AUTH_PROVIDER") // "zitadel" or "oidc"

	var validator auth.TokenValidator
	if idpProvider == "zitadel" {
		zitadelVal, err := auth.NewZitadelValidator(auth.ZitadelConfig{
			OIDCConfig: auth.OIDCConfig{
				Issuer:            oidcIssuer,
				Audience:          oidcAudience,
				JWKSURL:           jwksURL,
				SigningAlgorithms: signingAlgs,
			},
			RoleToScopes:        roleToScopes,
			TenantFromOrgDomain: getenv("FLINT_ZITADEL_TENANT_FROM_DOMAIN") == "true",
		})
		if err != nil {
			return fmt.Errorf("init zitadel validator: %w", err)
		}
		validator = zitadelVal
		logger.Info("SMART on FHIR auth enabled (provider: zitadel)", "issuer", oidcIssuer)
	} else {
		oidcVal, err := auth.NewOIDCValidator(auth.OIDCConfig{
			Issuer:            oidcIssuer,
			Audience:          oidcAudience,
			JWKSURL:           jwksURL,
			SigningAlgorithms: signingAlgs,
		})
		if err != nil {
			return fmt.Errorf("init oidc validator: %w", err)
		}
		validator = oidcVal
		logger.Info("SMART on FHIR auth enabled (provider: oidc)", "issuer", oidcIssuer)
	}

	srv.SetTokenValidator(validator)

	authURL := getenv("FLINT_SMART_AUTH_URL")
	tokenURL := getenv("FLINT_SMART_TOKEN_URL")
	if authURL != "" && tokenURL != "" {
		srv.SetSMARTConfig(server.SMARTConfig{
			Issuer:                oidcIssuer,
			AuthorizationEndpoint: authURL,
			TokenEndpoint:         tokenURL,
		})
	}
	return nil
}

func configureSecurityPolicy(srv *server.Server, logger *slog.Logger, getenv func(string) string) error {
	requireAuth, err := parseOptionalBool(getenv("FLINT_REQUIRE_AUTH"), "FLINT_REQUIRE_AUTH")
	if err != nil {
		return err
	}
	requireTenantClaim, err := parseOptionalBool(getenv("FLINT_REQUIRE_TENANT_CLAIM"), "FLINT_REQUIRE_TENANT_CLAIM")
	if err != nil {
		return err
	}
	rawDisableUnauth := strings.TrimSpace(getenv("FLINT_DISABLE_UNAUTH_ENDPOINTS"))
	disableUnauth, err := parseOptionalBool(rawDisableUnauth, "FLINT_DISABLE_UNAUTH_ENDPOINTS")
	if err != nil {
		return err
	}
	// Fail closed by default: when FLINT_REQUIRE_AUTH=true and FLINT_DISABLE_UNAUTH_ENDPOINTS
	// is not explicitly configured, disable anonymous access to bulk-publish/UDS+/Health Cards.
	if requireAuth && rawDisableUnauth == "" {
		disableUnauth = true
	}
	requireTenantHeader, err := parseOptionalBool(getenv("FLINT_REQUIRE_TENANT_HEADER"), "FLINT_REQUIRE_TENANT_HEADER")
	if err != nil {
		return err
	}
	lockRefIntegrity, err := parseOptionalBool(getenv("FLINT_LOCK_REFERENTIAL_INTEGRITY"), "FLINT_LOCK_REFERENTIAL_INTEGRITY")
	if err != nil {
		return err
	}
	localRefsOnly, err := parseOptionalBool(getenv("FLINT_LOCAL_REFERENCES_ONLY"), "FLINT_LOCAL_REFERENCES_ONLY")
	if err != nil {
		return err
	}
	maxBundleBytes, err := parseOptionalInt64(getenv("FLINT_MAX_BUNDLE_BYTES"), "FLINT_MAX_BUNDLE_BYTES")
	if err != nil {
		return err
	}
	maxBundleEntries, err := parseOptionalInt(getenv("FLINT_MAX_BUNDLE_ENTRIES"), "FLINT_MAX_BUNDLE_ENTRIES")
	if err != nil {
		return err
	}
	rateRPS, err := parseOptionalFloat(getenv("FLINT_RATE_LIMIT_RPS"), "FLINT_RATE_LIMIT_RPS")
	if err != nil {
		return err
	}
	rateBurst, err := parseOptionalInt(getenv("FLINT_RATE_LIMIT_BURST"), "FLINT_RATE_LIMIT_BURST")
	if err != nil {
		return err
	}
	idemTTL, err := parseOptionalDuration(getenv("FLINT_IDEMPOTENCY_TTL"), "FLINT_IDEMPOTENCY_TTL")
	if err != nil {
		return err
	}
	disallowPrivateWebhooks, err := parseOptionalBool(getenv("FLINT_DISALLOW_PRIVATE_WEBHOOKS"), "FLINT_DISALLOW_PRIVATE_WEBHOOKS")
	if err != nil {
		return err
	}
	maxWSConns, err := parseOptionalInt(getenv("FLINT_MAX_WS_CONNS"), "FLINT_MAX_WS_CONNS")
	if err != nil {
		return err
	}
	if maxWSConns < 0 {
		return fmt.Errorf("invalid FLINT_MAX_WS_CONNS %d: must be >= 0", maxWSConns)
	}
	requireCanonicalAPID, err := parseOptionalBool(getenv("FLINT_REQUIRE_CANONICAL_APID"), "FLINT_REQUIRE_CANONICAL_APID")
	if err != nil {
		return err
	}

	policy := server.SecurityPolicy{
		RequireAuth:                     requireAuth,
		RequireTenantClaim:              requireTenantClaim,
		DisableUnauthenticatedEndpoints: disableUnauth,
		AllowedOrigins:                  splitCommaTrimmed(getenv("FLINT_ALLOWED_ORIGINS")),
		TenantHeaderName:                strings.TrimSpace(getenv("FLINT_TENANT_HEADER")),
		RequireTenantHeader:             requireTenantHeader,
		LockReferentialIntegrity:        lockRefIntegrity,
		EnforceLocalReferencesOnly:      localRefsOnly,
		MaxBundleBytes:                  maxBundleBytes,
		MaxBundleEntries:                maxBundleEntries,
		DeniedResourceTypes:             splitCommaTrimmed(getenv("FLINT_DENIED_RESOURCE_TYPES")),
		RateLimitPerSecond:              rateRPS,
		RateLimitBurst:                  rateBurst,
		IdempotencyTTL:                  idemTTL,
		RequireCanonicalAPID:            requireCanonicalAPID,
		TrustedIngestionRoles:           splitCommaTrimmed(getenv("FLINT_TRUSTED_INGESTION_ROLES")),
		AzraOwnedWritableTypes:          splitCommaTrimmed(getenv("FLINT_AZRA_OWNED_WRITABLE_TYPES")),
	}
	srv.SetSecurityPolicy(policy)
	if disallowPrivateWebhooks {
		srv.SetDisallowPrivateWebhooks(true)
	}
	if maxWSConns > 0 {
		srv.SetMaxWebSocketConns(maxWSConns)
	}
	if err := srv.ValidateSecurityPolicy(); err != nil {
		return err
	}
	if logger != nil && (policy.RequireAuth || policy.EnforceLocalReferencesOnly || policy.LockReferentialIntegrity || policy.RateLimitPerSecond > 0 || disallowPrivateWebhooks || maxWSConns > 0 || policy.RequireCanonicalAPID) {
		logger.Info("Security policy hardened",
			"require_auth", policy.RequireAuth,
			"require_tenant_claim", policy.RequireTenantClaim,
			"local_references_only", policy.EnforceLocalReferencesOnly,
			"lock_referential_integrity", policy.LockReferentialIntegrity,
			"rate_limit_rps", policy.RateLimitPerSecond,
			"disallow_private_webhooks", disallowPrivateWebhooks,
			"max_ws_conns", srv.MaxWebSocketConns(),
			"require_canonical_apid", policy.RequireCanonicalAPID,
		)
	}
	return nil
}

func splitCommaTrimmed(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseOptionalBool(raw, name string) (bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false, nil
	}
	v, err := strconv.ParseBool(trimmed)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalInt(raw, name string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalInt64(raw, name string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalFloat(raw, name string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseOptionalDuration(raw, name string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	v, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	return v, nil
}

func parseShutdownTimeout(getenv func(string) string) (time.Duration, error) {
	d, err := parseOptionalDuration(getenv("FLINT_SHUTDOWN_TIMEOUT"), "FLINT_SHUTDOWN_TIMEOUT")
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid FLINT_SHUTDOWN_TIMEOUT %v: must be >= 0", d)
	}
	if d == 0 {
		return defaultShutdownTimeout, nil
	}
	return d, nil
}
