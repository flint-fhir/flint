package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// corsMiddleware emits CORS headers for SMART App Launch STU2.2 browser-based
// clients and answers generic OPTIONS preflight requests cleanly.
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		path := strings.Trim(r.URL.Path, "/")
		isDiscovery := strings.Contains(path, ".well-known/") || strings.HasSuffix(path, "/metadata") || path == "metadata"
		allowed, restricted, echoOrigin := s.checkCORSOrigin(origin)

		allowHeaders := "Authorization, Content-Type, Accept, Origin, If-Match, If-None-Exist, If-None-Match, Prefer, Idempotency-Key, X-Idempotency-Key, X-Request-Id, X-Purpose-Of-Use, X-TEFCA-Exchange-Purpose, " + DefaultTenantHeaderName
		if customHdr := s.effectiveTenantHeaderName(); customHdr != "" && customHdr != DefaultTenantHeaderName {
			allowHeaders += ", " + customHdr
		}

		if restricted {
			w.Header().Add("Vary", "Origin")
			if origin != "" {
				if !allowed {
					if r.Method == http.MethodOptions && !strings.HasPrefix(path, "shlink/") {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				if w.Header().Get("Access-Control-Allow-Origin") == "" {
					w.Header().Set("Access-Control-Allow-Origin", echoOrigin)
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
				if r.Method == http.MethodOptions && !strings.HasPrefix(path, "shlink/") {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}

		if origin != "" || isDiscovery {
			if w.Header().Get("Access-Control-Allow-Origin") == "" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
			if r.Method == http.MethodOptions && !strings.HasPrefix(path, "shlink/") {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// authMiddleware enforces SMART on FHIR bearer token authentication,
// scope checking, and patient compartment isolation.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(r.URL.Path, "/")
		parts := strings.Split(path, "/")

		// Enforce CDS Hooks 2.0 RFC 7515 Client JWS verification (with SMART bearer coexistence)
		if isCDSHooksEndpoint(parts) {
			if s.handleCDSHooksAuthMiddleware(w, r, parts, next) {
				return
			}
		}

		// Gate built-in OAuth2 mutation/introspection endpoints when an external TokenValidator is active
		// unless EnableBuiltInOAuthServer is explicitly enabled.
		policy := s.SecurityPolicy()
		if tv := s.getTokenValidator(); isBuiltInOAuthAdminEndpoint(parts) && tv != nil && tv != s.getDevAuth() && !policy.EnableBuiltInOAuthServer {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "built-in OAuth2 endpoint is disabled when an external token validator is configured")
			return
		}

		// Allow public endpoints (discovery, metadata, OAuth2 authorize/token/introspect, JWKS)
		if isPublicEndpoint(r.Method, parts) {
			next.ServeHTTP(w, r)
			return
		}

		authHeader := r.Header.Get("Authorization")
		secCtx, hasExistingSecCtx := auth.FromContext(r.Context())
		if !hasExistingSecCtx || authHeader != "" {
			validator := s.getTokenValidator()
			if validator == nil {
				if policy.RequireAuth {
					writeOperationOutcome(w, http.StatusUnauthorized, "login", "authentication required")
					return
				}
				// If no external token validator is configured and no Authorization header is supplied,
				// server operates in unauthenticated dev mode. When an Authorization header IS supplied
				// (e.g. SMART App Launch / HL7 Inferno conformance tests), validate and enforce scopes via devAuth.
				if authHeader == "" {
					if deniedType := deniedResourceTypeFromParts(parts); deniedType != "" && s.isResourceTypeDenied(deniedType) {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("resource type %s is disabled by server security policy", deniedType))
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				validator = s.getDevAuth()
			}

			// Allow RFC 6455 WebSocket upgrade requests without an HTTP Authorization header
			// so browser WebSocket clients can authenticate post-upgrade via R5 Backport bind-with-token.
			if authHeader == "" && isSubscriptionsWSUpgrade(r, parts) {
				next.ServeHTTP(w, r)
				return
			}

			// Allow unauthenticated public bulk-publish, UDS+ manifest/stream, and SMART Health Cards endpoints
			// when no Authorization header is supplied (unless explicitly disabled by security policy).
			if authHeader == "" && !policy.DisableUnauthenticatedEndpoints && isUnauthenticatedAllowedEndpoint(r, parts) {
				next.ServeHTTP(w, r)
				return
			}

			// Extract Bearer token
			if authHeader == "" || !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
				writeOperationOutcome(w, http.StatusUnauthorized, "login", "missing or malformed Authorization header")
				return
			}
			rawToken := strings.TrimSpace(authHeader[7:])

			if s.isTokenRevoked(rawToken) {
				writeOperationOutcome(w, http.StatusUnauthorized, "login", "token has been revoked")
				return
			}

			// Validate token using configured TokenValidator (OIDC/Zitadel/TrustDoc/Mock)
			var err error
			secCtx, err = validator.ValidateToken(r.Context(), rawToken)
			if err != nil {
				s.logger.Warn("token validation failed", "error", err, "path", r.URL.Path)
				writeOperationOutcome(w, http.StatusUnauthorized, "login", err.Error())
				return
			}
		}

		if deniedType := deniedResourceTypeFromParts(parts); deniedType != "" && s.isResourceTypeDenied(deniedType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("resource type %s is disabled by server security policy", deniedType))
			return
		}

		if holder, ok := r.Context().Value(auditActorKey).(*auditActorHolder); ok && holder != nil {
			holder.actorSubject = secCtx.GetSubject()
			holder.agentIssuer = secCtx.GetIssuer()
			holder.delegatedActorSubject = secCtx.GetActorSubject()
			holder.delegatedActorIssuer = secCtx.GetActorIssuer()
			holder.operatorCrossTenant = secCtx.GetOperatorCrossTenant()
			holder.patientID = cleanID(secCtx.GetPatientId())
		}

		// Ensure path is /fhir/r4/{tenant}/...
		if len(parts) < 3 || parts[0] != "fhir" || parts[1] != "r4" {
			ctx := auth.WithSecurityContext(r.Context(), secCtx)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// System-level operations without explicit tenant segment: /fhir/r4/$install-ig, /fhir/r4/$load-ig, /fhir/r4/$igs
		if len(parts) == 3 && (parts[2] == "$install-ig" || parts[2] == "$load-ig" || parts[2] == "$igs") {
			if policy.RequireTenantClaim && secCtx.GetTenantId() == "" && len(secCtx.GetTenantGrants()) == 0 && !secCtx.GetOperatorCrossTenant() {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "token is missing required tenant claim")
				return
			}
			if len(secCtx.GetTenantGrants()) > 0 || (secCtx.GetTenantId() != "" && secCtx.GetTenantId() != "default") {
				resolvedSecCtx, tenantErr := resolveRequestTenantSecurityContext(r.Context(), secCtx, "default")
				if tenantErr != nil {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("token tenant %s cannot access system-level operation %s", secCtx.GetTenantId(), parts[2]))
					return
				}
				secCtx = resolvedSecCtx
			}
			if parts[2] == "$igs" {
				if !isAdminIGReadAllowed(secCtx) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient SMART scope for $igs")
					return
				}
			} else {
				if !isAdminIGWriteAllowed(secCtx) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						"insufficient SMART scope for $install-ig (requires system or user ImplementationGuide write scope)")
					return
				}
			}
			ctx := auth.WithSecurityContext(r.Context(), secCtx)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if len(parts) == 3 && parts[2] == "$subscriptions-ws" {
			if policy.RequireTenantClaim && secCtx.GetTenantId() == "" && len(secCtx.GetTenantGrants()) == 0 && !secCtx.GetOperatorCrossTenant() {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "token is missing required tenant claim")
				return
			}
			targetTenant := strings.TrimSpace(r.URL.Query().Get("tenant"))
			if targetTenant == "" {
				targetTenant = "default"
			}
			if len(secCtx.GetTenantGrants()) > 0 || (secCtx.GetTenantId() != "" && secCtx.GetTenantId() != "default") {
				resolvedSecCtx, tenantErr := resolveRequestTenantSecurityContext(r.Context(), secCtx, targetTenant)
				if tenantErr != nil {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("token cannot access $subscriptions-ws for tenant %s: %v", targetTenant, tenantErr))
					return
				}
				secCtx = resolvedSecCtx
			} else if targetTenant != "default" && secCtx.GetTenantId() != "" && secCtx.GetTenantId() != targetTenant && !secCtx.GetOperatorCrossTenant() {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("token tenant %s cannot access $subscriptions-ws for tenant %s", secCtx.GetTenantId(), targetTenant))
				return
			}
			if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for $subscriptions-ws")
				return
			}
			ctx := auth.WithSecurityContext(r.Context(), secCtx)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		reqTenant := parts[2]

		if policy.RequireTenantClaim && secCtx.GetTenantId() == "" && len(secCtx.GetTenantGrants()) == 0 && !secCtx.GetOperatorCrossTenant() {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "token is missing required tenant claim")
			return
		}

		// Enforce tenant boundary and isolate per-tenant grants when present
		resolvedSecCtx, tenantErr := resolveRequestTenantSecurityContext(r.Context(), secCtx, reqTenant)
		if tenantErr != nil {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", tenantErr.Error())
			return
		}
		secCtx = resolvedSecCtx
		if holder, ok := r.Context().Value(auditActorKey).(*auditActorHolder); ok && holder != nil {
			holder.operatorCrossTenant = secCtx.GetOperatorCrossTenant()
		}

		isValidateReq := (len(parts) >= 4 && parts[3] == "$validate") ||
			(len(parts) >= 5 && parts[4] == "$validate") ||
			(len(parts) >= 6 && parts[5] == "$validate")
		if auth.IsPatientRestricted(secCtx) && !isValidateReq && cleanID(secCtx.GetPatientId()) == "" {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token is missing required patient_id claim")
			return
		}

		// Check SMART scopes based on request shape
		if len(parts) == 3 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			if len(secCtx.GetScopes()) == 0 {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for system search")
				return
			}
		}
		if len(parts) >= 4 && !s.authorizeFHIRTenantRequest(w, r, secCtx, reqTenant, parts) {
			return
		}

		// Attach verified SecurityContext to request
		ctx := auth.WithSecurityContext(r.Context(), secCtx)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) enforceSearchScopeAndCompartment(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, resType string) bool {
	if !auth.Allows(secCtx, resType, auth.ActionSearch) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("insufficient scope for search on %s", resType))
		return false
	}

	if auth.IsPatientRestricted(secCtx) {
		allowedPatientID := cleanID(secCtx.GetPatientId())
		q := mergedSearchQuery(r)
		if strings.EqualFold(resType, "Patient") {
			for _, rawVal := range q["_id"] {
				for part := range strings.SplitSeq(rawVal, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("patient-scoped token (%s) cannot search patient %s",
								secCtx.GetPatientId(), trimmed))
						return false
					}
				}
			}
		}

		// For clinical resources, reject any mismatched patient/subject/beneficiary filters across all query values
		for _, key := range []string{"patient", "patient._id"} {
			for _, rawVal := range q[key] {
				for part := range strings.SplitSeq(rawVal, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("cannot query records of patient %s with token restricted to %s",
								trimmed, secCtx.GetPatientId()))
						return false
					}
				}
			}
		}
		for _, key := range []string{"subject", "subject._id"} {
			for _, rawVal := range q[key] {
				for part := range strings.SplitSeq(rawVal, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("cannot query records of subject %s with token restricted to %s",
								trimmed, secCtx.GetPatientId()))
						return false
					}
				}
			}
		}
	}
	return true
}

func isPublicEndpoint(method string, parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	if parts[0] == "oauth2" || parts[0] == "shlink" {
		return true
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		return false
	}
	if parts[0] == "healthz" || parts[0] == "readyz" || parts[0] == "metrics" {
		return true
	}
	if len(parts) == 1 && parts[0] == "cds-services" {
		return true
	}
	for _, p := range parts {
		if strings.HasPrefix(p, ".well-known") {
			return true
		}
	}
	if len(parts) < 3 {
		return false
	}
	if len(parts) == 3 && (parts[2] == "metadata" || parts[2] == "openapi.json" || parts[2] == "$docs" || parts[2] == "cds-services" || parts[2] == "healthz" || parts[2] == "readyz" || parts[2] == "metrics") {
		return true
	}
	if len(parts) == 4 && parts[3] == "cds-services" {
		return true
	}
	if len(parts) == 4 && (parts[3] == "metadata" || parts[3] == "openapi.json" || parts[3] == "$docs" || parts[3] == "healthz" || parts[3] == "readyz" || parts[3] == "metrics") {
		return true
	}
	if len(parts) > 4 && (parts[3] == "openapi.json" || parts[3] == "$docs" || parts[3] == "healthz" || parts[3] == "readyz" || parts[3] == "metrics") {
		return true
	}
	return false
}

func isBuiltInOAuthAdminEndpoint(parts []string) bool {
	if len(parts) < 2 || parts[0] != "oauth2" {
		return false
	}
	switch parts[1] {
	case "register", "udap-trust-anchor", "revoke", "introspect":
		return true
	default:
		return false
	}
}

func cleanID(id string) string {
	if idx := strings.LastIndex(id, "/"); idx != -1 {
		return id[idx+1:]
	}
	return id
}

func deniedResourceTypeFromParts(parts []string) string {
	if len(parts) < 4 || parts[0] != "fhir" || parts[1] != "r4" {
		return ""
	}
	seg := parts[3]
	if seg == "" || strings.HasPrefix(seg, "$") || strings.HasPrefix(seg, "_") ||
		seg == "metadata" || seg == "cds-services" || strings.HasPrefix(seg, ".well-known") {
		return ""
	}
	return seg
}

func resolveRequestTenantSecurityContext(ctx context.Context, secCtx *auth.SecurityContext, reqTenant string) (*auth.SecurityContext, error) {
	resolved, err := auth.ResolveTenantContext(secCtx, reqTenant)
	if err == nil {
		return resolved, nil
	}
	if rc, ok := tenantRouteFromContext(ctx); ok && rc.rawTenant != "" && rc.rawTenant != reqTenant {
		if byRaw, errRaw := auth.ResolveTenantContext(secCtx, rc.rawTenant); errRaw == nil {
			byRaw.TenantId = reqTenant
			return byRaw, nil
		}
	}
	return nil, err
}

// checkExistingResourceCompartment verifies whether an existing resource (active or in history)
// belongs to the restricted patient compartment.
// Returns (exists, allowed, err).
func (s *Server) checkExistingResourceCompartment(ctx context.Context, tenant, resType, resID, patientID string) (bool, bool, error) {
	patientID = cleanID(patientID)
	if strings.EqualFold(resType, "Patient") {
		return true, cleanID(resID) == patientID, nil
	}
	if !store.IsPatientCompartmentResourceType(resType) {
		return true, true, nil
	}
	if s.store == nil {
		return false, false, nil
	}
	belongs, err := s.store.BelongsToPatientCompartment(ctx, tenant, resType, resID, patientID)
	if err != nil {
		return false, false, err
	}
	if belongs {
		return true, true, nil
	}
	rec, err := s.store.ReadResourceWithMeta(ctx, tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		return false, false, nil
	}
	if err != nil && !errors.Is(err, store.ErrResourceDeleted) {
		return false, false, err
	}
	if rec != nil && !rec.IsDeleted {
		return true, false, nil
	}
	history, _, err := s.store.ListResourceHistory(ctx, tenant, resType, resID, 10, 0)
	if err != nil {
		return true, false, err
	}
	if extractor, hasExtractor := s.extractors[resType]; hasExtractor {
		for _, h := range history {
			if len(h.ResourceProto) > 0 {
				if idx, err := extractor(tenant, resID, h.ResourceProto); err == nil {
					if store.IndexesBelongToPatientCompartment(resType, resID, idx, patientID) {
						return true, true, nil
					}
					return true, false, nil
				}
			}
		}
	}
	return true, false, nil
}
