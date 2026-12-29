package server

import (
	"net/http"
	"net/http/httptest"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/certify"
)

// handleCertify handles GET/POST /fhir/r4/{tenant}/$certify — executes the automated
// FHIR R4 / US Core v6.1.0 / ONC (g)(10) certification test suite against an in-process
// loopback test server in an isolated tenant namespace and returns a FHIR R4 TestReport.
func (s *Server) handleCertify(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if tenant == "" {
		tenant = "certify"
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if auth.IsPatientRestricted(secCtx) || (!auth.Allows(secCtx, "*", auth.ActionRead) && !auth.Allows(secCtx, "*", auth.ActionSearch)) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for system-level $certify operation")
			return
		}
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception",
			"$certify requires an active Postgres operational store")
		return
	}

	loopback := httptest.NewServer(s.Handler())
	defer loopback.Close()

	rep, err := certify.Run(r.Context(), certify.Config{
		BaseURL:     loopback.URL,
		Tenant:      tenant,
		BearerToken: extractBearerHeader(r),
		HTTPClient:  loopback.Client(),
	})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", err.Error())
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "TestReport", rep.ToFHIRTestReport())
}

func extractBearerHeader(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && (h[:7] == "Bearer " || h[:7] == "bearer ") {
		return h[7:]
	}
	return ""
}
