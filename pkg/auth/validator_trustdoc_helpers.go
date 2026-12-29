package auth

import (
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	authv1 "github.com/flint-fhir/flint/gen/go/flint/auth/v1"
)

func loadIssuerCACertPool(path string) (*x509.CertPool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: stat caCertFile %q: %w", ErrTrustDocInvalid, path, err)
	}
	if info.Size() > maxTrustDocBytes {
		return nil, fmt.Errorf("%w: caCertFile %q exceeds %d bytes", ErrTrustDocInvalid, path, maxTrustDocBytes)
	}
	pemBytes, err := os.ReadFile(path) // #nosec G304 -- trusted CA certificate path supplied by operator in identity trust document
	if err != nil {
		return nil, fmt.Errorf("%w: read caCertFile %q: %w", ErrTrustDocInvalid, path, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("%w: caCertFile %q contains no valid PEM certificates", ErrTrustDocInvalid, path)
	}
	return pool, nil
}

func httpClientWithRootCAs(base *http.Client, roots *x509.CertPool) (*http.Client, error) {
	var client http.Client
	if base != nil {
		client = *base
	} else {
		client = http.Client{Timeout: 10 * time.Second}
	}
	var tr *http.Transport
	if client.Transport != nil {
		orig, ok := client.Transport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("%w: caCertFile requires *http.Transport", ErrTrustDocInvalid)
		}
		tr = orig.Clone()
	} else {
		def, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("%w: caCertFile requires *http.Transport", ErrTrustDocInvalid)
		}
		tr = def.Clone()
	}
	var tlsCfg *tls.Config
	if tr.TLSClientConfig != nil {
		tlsCfg = tr.TLSClientConfig.Clone()
	} else {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if tlsCfg.MinVersion < tls.VersionTLS12 {
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	tlsCfg.RootCAs = roots
	tr.TLSClientConfig = tlsCfg
	client.Transport = tr
	return &client, nil
}

func parseValidatedPublicJWKS(raw json.RawMessage) (*JWKSet, error) {
	var rawObjects struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(raw, &rawObjects); err != nil {
		return nil, fmt.Errorf("invalid JWKS JSON: %w", err)
	}
	for i, obj := range rawObjects.Keys {
		for _, privField := range []string{"d", "p", "q", "dp", "dq", "qi", "k", "oth"} {
			if _, present := obj[privField]; present {
				return nil, fmt.Errorf("key #%d contains private key parameter %q", i, privField)
			}
		}
	}

	var set JWKSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("decode JWKS: %w", err)
	}
	if len(set.Keys) == 0 {
		return nil, errors.New("JWKS contains no keys")
	}
	for i := range set.Keys {
		k := &set.Keys[i]
		if k.Use != "" && k.Use != "sig" {
			return nil, fmt.Errorf("key #%d has unsupported use %q", i, k.Use)
		}
		pub, err := k.PublicKey()
		if err != nil {
			return nil, fmt.Errorf("key #%d: %w", i, err)
		}
		if rsaPub, ok := pub.(*rsa.PublicKey); ok && rsaPub.N.BitLen() < minTrustRSABits {
			return nil, fmt.Errorf("key #%d RSA key is %d bits (minimum %d)", i, rsaPub.N.BitLen(), minTrustRSABits)
		}
	}
	return &set, nil
}

func validateHTTPURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return errors.New("is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}

func extractActorClaim(extra map[string]any, claimName string) (subject, issuer string, err error) {
	raw, present := extra[claimName]
	if !present {
		return "", "", nil
	}
	act, ok := raw.(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("%w: claim %q must be an object", ErrClaimsShape, claimName)
	}
	sub, _ := act["sub"].(string)
	if sub == "" {
		return "", "", fmt.Errorf("%w: claim %q requires non-empty sub", ErrClaimsShape, claimName)
	}
	iss, _ := act["iss"].(string)
	return sub, iss, nil
}

func applyGrantMapClaims(
	extra map[string]any,
	cfg TrustClaims,
	roleToScopes map[string]string,
	baseScopes []*authv1.SmartScope,
	secCtx *authv1.SecurityContext,
) error {
	rolesByTenant := make(map[string][]string)
	allowed := make([]string, 0, 4)

	if raw, present := extra[cfg.GrantsClaim]; present {
		grantsMap, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("%w: grants claim %q must be a map", ErrClaimsShape, cfg.GrantsClaim)
		}
		for roleName, byTenantRaw := range grantsMap {
			byTenant, ok := byTenantRaw.(map[string]any)
			if !ok {
				continue
			}
			for tenantID := range byTenant {
				if tenantID == "" {
					continue
				}
				if _, seen := rolesByTenant[tenantID]; !seen {
					allowed = append(allowed, tenantID)
				}
				rolesByTenant[tenantID] = append(rolesByTenant[tenantID], roleName)
			}
		}
	}

	if len(allowed) == 0 && cfg.HomeTenantClaim != "" {
		if home, ok := extra[cfg.HomeTenantClaim].(string); ok && home != "" {
			allowed = append(allowed, home)
			rolesByTenant[home] = nil
		}
	}

	sort.Strings(allowed)
	secCtx.TenantGrants = make(map[string]*authv1.TenantGrant, len(allowed))
	for _, tenantID := range allowed {
		roles := rolesByTenant[tenantID]
		sort.Strings(roles)
		secCtx.TenantGrants[tenantID] = &authv1.TenantGrant{
			Roles:  roles,
			Scopes: mergeSmartScopes(baseScopes, mapRolesToScopes(roles, roleToScopes)),
		}
	}

	active, err := optionalStringClaim(extra, cfg.ActiveTenantClaim)
	if err != nil {
		return err
	}
	resolved := active
	if resolved == "" && len(allowed) == 1 {
		resolved = allowed[0]
	}

	if cfg.OperatorRole != "" && cfg.PlatformTenant != "" {
		secCtx.PlatformTenant = cfg.PlatformTenant
		if platformGrant, ok := secCtx.TenantGrants[cfg.PlatformTenant]; ok && slices.Contains(platformGrant.Roles, cfg.OperatorRole) {
			secCtx.OperatorCrossTenant = true
		}
	}

	if resolved != "" {
		if grant, ok := secCtx.TenantGrants[resolved]; ok {
			secCtx.TenantId = resolved
			secCtx.Roles = slices.Clone(grant.Roles)
			secCtx.Scopes = cloneScopes(grant.Scopes)
		} else if secCtx.OperatorCrossTenant {
			secCtx.TenantId = resolved
			if platformGrant, ok := secCtx.TenantGrants[cfg.PlatformTenant]; ok {
				secCtx.Roles = slices.Clone(platformGrant.Roles)
				secCtx.Scopes = cloneScopes(platformGrant.Scopes)
			}
		} else {
			// Active tenant is not present in grantsClaim (or grantsClaim is empty): fail closed.
			secCtx.TenantId = ""
			secCtx.Roles = nil
			secCtx.Scopes = nil
		}
	} else {
		if len(secCtx.TenantGrants) > 0 {
			secCtx.Scopes = baseScopes
		} else {
			secCtx.Scopes = nil
		}
		if secCtx.OperatorCrossTenant {
			if platformGrant, ok := secCtx.TenantGrants[cfg.PlatformTenant]; ok {
				secCtx.Roles = slices.Clone(platformGrant.Roles)
				secCtx.Scopes = cloneScopes(platformGrant.Scopes)
			}
		}
	}

	return nil
}

func applyListClaims(
	extra map[string]any,
	cfg TrustClaims,
	roleToScopes map[string]string,
	baseScopes []*authv1.SmartScope,
	secCtx *authv1.SecurityContext,
) error {
	allowed, err := stringListClaim(extra, cfg.TenantsClaim, true)
	if err != nil {
		return err
	}
	roles, err := stringListClaim(extra, cfg.RolesClaim, false)
	if err != nil {
		return err
	}
	active, err := optionalStringClaim(extra, cfg.ActiveTenantClaim)
	if err != nil {
		return err
	}
	activeSlug, err := optionalStringClaim(extra, cfg.ActiveTenantSlugClaim)
	if err != nil {
		return err
	}

	mergedScopes := mergeSmartScopes(baseScopes, mapRolesToScopes(roles, roleToScopes))
	secCtx.TenantGrants = make(map[string]*authv1.TenantGrant, len(allowed)+1)
	for _, tenantID := range allowed {
		secCtx.TenantGrants[tenantID] = &authv1.TenantGrant{
			Roles:  slices.Clone(roles),
			Scopes: cloneScopes(mergedScopes),
		}
	}
	activeAuthorized := active != "" && slices.Contains(allowed, active)
	activeSlugAuthorized := activeSlug != "" && (activeAuthorized || (active == "" && slices.Contains(allowed, activeSlug)))
	if activeSlugAuthorized {
		secCtx.TenantGrants[activeSlug] = &authv1.TenantGrant{
			Roles:  slices.Clone(roles),
			Scopes: cloneScopes(mergedScopes),
		}
	}

	if len(allowed) == 0 {
		// Fail closed: no tenants in tenantsClaim.
		secCtx.TenantId = ""
		secCtx.Roles = nil
		secCtx.Scopes = nil
		return nil
	}

	resolved := ""
	switch {
	case activeSlugAuthorized:
		resolved = activeSlug
	case activeAuthorized:
		resolved = active
	case active == "" && activeSlug == "" && len(allowed) == 1:
		resolved = allowed[0]
	}

	if resolved == "" && (active != "" || activeSlug != "") {
		// Explicit active tenant/slug was not authorized by tenantsClaim: fail closed.
		secCtx.TenantId = ""
		secCtx.Roles = nil
		secCtx.Scopes = nil
		return nil
	}

	secCtx.TenantId = resolved
	secCtx.Roles = roles
	secCtx.Scopes = mergedScopes
	return nil
}

func optionalStringClaim(extra map[string]any, claimName string) (string, error) {
	if claimName == "" {
		return "", nil
	}
	raw, present := extra[claimName]
	if !present || raw == nil {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: claim %q must be a string", ErrClaimsShape, claimName)
	}
	return s, nil
}

func stringListClaim(extra map[string]any, claimName string, requireValidShape bool) ([]string, error) {
	if claimName == "" {
		return nil, nil
	}
	raw, present := extra[claimName]
	if !present || raw == nil {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var out []string
	switch v := raw.(type) {
	case string:
		if v != "" {
			out = append(out, v)
		}
	case []any:
		for _, elem := range v {
			s, ok := elem.(string)
			if !ok {
				if requireValidShape {
					return nil, fmt.Errorf("%w: claim %q array elements must be strings", ErrClaimsShape, claimName)
				}
				return nil, nil
			}
			if s == "" {
				continue
			}
			if _, dup := seen[s]; dup {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, s)
		}
	default:
		if requireValidShape {
			return nil, fmt.Errorf("%w: claim %q must be a string or array of strings", ErrClaimsShape, claimName)
		}
		return nil, nil
	}
	sort.Strings(out)
	return out, nil
}

func mergeStringMaps(maps ...map[string]string) map[string]string {
	out := make(map[string]string)
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
