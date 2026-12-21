package server

import (
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/store"
)

func (s *Server) fhirRouter() http.Handler {
	s.routerOnce.Do(func() {
		s.internalRouter = s.buildFHIRRouter()
	})
	return s.internalRouter
}

func (s *Server) buildFHIRRouter() http.Handler {
	mux := http.NewServeMux()

	// Operational Liveness, Readiness & Prometheus Metrics endpoints
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /fhir/r4/healthz", s.handleHealthz)
	mux.HandleFunc("GET /fhir/r4/readyz", s.handleReadyz)
	mux.HandleFunc("GET /fhir/r4/metrics", s.handleMetrics)
	mux.HandleFunc("GET /fhir/r4/{tenant}/healthz", s.handleHealthz)
	mux.HandleFunc("GET /fhir/r4/{tenant}/readyz", s.handleReadyz)
	mux.HandleFunc("GET /fhir/r4/{tenant}/metrics", s.handleMetrics)

	// Built-in SMART on FHIR v2.0.0 OAuth2 & OIDC Discovery endpoints
	mux.HandleFunc("GET /oauth2/authorize", s.handleOAuthAuthorize)
	mux.HandleFunc("POST /oauth2/authorize", s.handleOAuthAuthorize)
	mux.HandleFunc("POST /oauth2/launch", s.handleOAuthLaunch)
	mux.HandleFunc("POST /oauth2/token", s.handleOAuthToken)
	mux.HandleFunc("POST /oauth2/introspect", s.handleOAuthIntrospect)
	mux.HandleFunc("POST /oauth2/revoke", s.handleOAuthRevoke)
	mux.HandleFunc("POST /oauth2/register", s.handleOAuthRegister)
	mux.HandleFunc("GET /oauth2/udap-ca.pem", s.handleUDAPRootCA)
	mux.HandleFunc("GET /oauth2/udap.crl", s.handleUDAPCRL)
	mux.HandleFunc("POST /oauth2/udap-trust-anchor", s.handleUDAPTrustAnchorRegister)
	mux.HandleFunc("GET /oauth2/smart-style.json", s.handleSMARTStyle)
	mux.HandleFunc("GET /.well-known/jwks.json", s.handleJWKS)
	mux.HandleFunc("GET /.well-known/openid-configuration", s.handleOIDCConfig)
	mux.HandleFunc("GET /.well-known/udap", s.handleUDAPDiscoveryWave54)
	mux.HandleFunc("GET /.well-known/service-base-urls", s.handleServiceBaseURLs)
	mux.HandleFunc("GET /.well-known/smart-brands.json", s.handleSMARTBrands)

	// HL7 SMART Health Links (SHLinks) public recipient manifest & A256GCM JWE content endpoints
	mux.HandleFunc("POST /shlink/{id}/manifest", s.handleSHLinkManifest)
	mux.HandleFunc("OPTIONS /shlink/{id}/manifest", s.handleSHLinkManifest)
	mux.HandleFunc("GET /shlink/{id}/content/{item}", s.handleSHLinkContent)
	mux.HandleFunc("OPTIONS /shlink/{id}/content/{item}", s.handleSHLinkContent)

	// Discovery & OpenAPI 3.1 / Interactive Explorer / CDS Hooks v2.0 endpoints
	mux.HandleFunc("GET /fhir/r4/openapi.json", s.handleOpenAPI)
	mux.HandleFunc("GET /fhir/r4/$docs", s.handleDocsUI)
	mux.HandleFunc("GET /fhir/r4/{tenant}/openapi.json", s.handleOpenAPI)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$docs", s.handleDocsUI)
	mux.HandleFunc("GET /cds-services", s.handleCDSServicesDiscovery)
	mux.HandleFunc("POST /cds-services/{serviceId}", s.handleCDSServiceInvoke)
	mux.HandleFunc("GET /cds-services/{serviceId}/$dsi-attributes", s.handleCDSServiceDSIAttributes)
	mux.HandleFunc("POST /cds-services/{serviceId}/$dsi-attributes", s.handleCDSServiceDSIAttributes)
	mux.HandleFunc("POST /cds-services/{serviceId}/feedback", s.handleCDSServiceFeedback)
	mux.HandleFunc("GET /fhir/r4/cds-services", s.handleCDSServicesDiscovery)
	mux.HandleFunc("GET /fhir/r4/{tenant}/cds-services", s.handleCDSServicesDiscovery)

	// FHIR Bulk Data Access ($export — ONC (g)(10)) & Automated Conformance Certification ($certify)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$export", s.handleSystemExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$export", s.handleSystemExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/Patient/$export", s.handlePatientGroupExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/Patient/$export", s.handlePatientGroupExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}/$export", s.handleSinglePatientExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/{id}/$export", s.handleSinglePatientExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$export-poll/{jobId}", s.handleExportPoll)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/$export-poll/{jobId}", s.handleExportCancel)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$import", s.handleBulkImport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$import-poll/{jobId}", s.handleImportPoll)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/$import-poll/{jobId}", s.handleImportCancel)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$expunge", s.handleExpunge)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/$expunge", s.handleExpunge)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$reindex", s.handleReindex)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/$reindex", s.handleReindex)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$diff", s.handleDiff)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/$diff", s.handleDiff)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$closure", s.handleClosure)
	mux.HandleFunc("GET /fhir/r4/$versions", s.handleVersions)
	mux.HandleFunc("POST /fhir/r4/$versions", s.handleVersions)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$versions", s.handleVersions)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$versions", s.handleVersions)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$data-requirements", s.handleDataRequirements)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$data-requirements", s.handleDataRequirements)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$fhirpath", s.handleFHIRPath)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$fhirpath", s.handleFHIRPath)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$process-message", s.handleProcessMessage)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$process-notification", s.handleProcessNotification)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$davinci-data-export", s.handleDaVinciDataExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$davinci-data-export", s.handleDaVinciDataExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$bulk-publish", s.handleSMARTBulkPublishManifest)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$bulk-publish-file/{file}", s.handleSMARTBulkPublishFile)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$uds-plus-manifest", s.handleUDSPlusManifest)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$uds-plus-ndjson/{stream}", s.handleUDSPlusNDJSON)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$uds-plus-resource/{slug}", s.handleUDSPlusSingleResource)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$submit-attachment", s.handleCDexSubmitAttachment)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$convert", s.handleResourceConvert)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/$convert", s.handleResourceConvert)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$ingest-hl7v2", s.handleIngestHL7v2)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$import-ccda", s.handleImportCCDA)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$certify", s.handleCertify)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$certify", s.handleCertify)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$sync-analytics", s.handleSyncAnalytics)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$sync-analytics", s.handleSyncAnalytics)
	mux.HandleFunc("GET /fhir/r4/$install-ig", s.handleInstallIG)
	mux.HandleFunc("POST /fhir/r4/$install-ig", s.handleInstallIG)
	mux.HandleFunc("GET /fhir/r4/$subscriptions-ws", s.handleSubscriptionsWS)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$subscriptions-ws", s.handleSubscriptionsWS)
	mux.HandleFunc("GET /fhir/r4/$load-ig", s.handleInstallIG)
	mux.HandleFunc("POST /fhir/r4/$load-ig", s.handleInstallIG)
	mux.HandleFunc("GET /fhir/r4/$igs", s.handleListIGs)
	mux.HandleFunc("POST /fhir/r4/$igs", s.handleListIGs)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$install-ig", s.handleInstallIG)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$install-ig", s.handleInstallIG)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$load-ig", s.handleInstallIG)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$load-ig", s.handleInstallIG)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$igs", s.handleListIGs)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$igs", s.handleListIGs)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$sql", s.handleViewDefinitionSQL)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$sql", s.handleViewDefinitionSQL)

	// SMART-on-FHIR v2 Authorized Model Context Protocol (MCP) Streamable HTTP endpoints
	mux.HandleFunc("GET /fhir/r4/{tenant}/$mcp", s.handleMCP)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$mcp", s.handleMCP)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/$mcp", s.handleMCP)

	// HL7 SQL-on-FHIR v2 ViewDefinition CRUD, $run, $export, and Zero-JSON $sql endpoints
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/{id}/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/{id}/$run", s.handleViewDefinitionRun)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/$export", s.handleViewDefinitionExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/$export", s.handleViewDefinitionExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/{id}/$export", s.handleViewDefinitionExport)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/{id}/$export", s.handleViewDefinitionExport)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/$sql", s.handleViewDefinitionSQL)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/$sql", s.handleViewDefinitionSQL)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/{id}/$sql", s.handleViewDefinitionSQL)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition/{id}/$sql", s.handleViewDefinitionSQL)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition/{id}", s.handleViewDefinitionCRUD)
	mux.HandleFunc("PUT /fhir/r4/{tenant}/ViewDefinition/{id}", s.handleViewDefinitionCRUD)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/ViewDefinition/{id}", s.handleViewDefinitionCRUD)
	mux.HandleFunc("GET /fhir/r4/{tenant}/ViewDefinition", s.handleViewDefinitionCRUD)
	mux.HandleFunc("POST /fhir/r4/{tenant}/ViewDefinition", s.handleViewDefinitionCRUD)

	// Internal S2S ConnectRPC endpoints
	mux.HandleFunc("POST /flint.mpi.v1.PatientReassignmentService/ReassignPatientRecords", s.handleReassignPatientRecordsConnect)
	mux.HandleFunc("POST /flint.mpi.v1.PatientReassignmentService/RefreshAnalyticsViews", s.handleRefreshAnalyticsViewsConnect)

	// FHIR REST endpoints
	mux.HandleFunc("GET /fhir/r4/{tenant}/AuditEvent/{id}", s.handleReadAuditEvent)
	mux.HandleFunc("GET /fhir/r4/{tenant}/AuditEvent", s.handleSearchAuditEvents)
	mux.HandleFunc("POST /fhir/r4/{tenant}/AuditEvent/_search", s.handleSearchAuditEvents)
	mux.HandleFunc("POST /fhir/r4/{tenant}/Patient/$match", s.handlePatientMatch)
	mux.HandleFunc("POST /fhir/r4/{tenant}/Patient/$reassign-patient", s.handlePatientReassignOperation)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$refresh-analytics-views", s.handleRefreshAnalyticsViewsOperation)
	mux.HandleFunc("GET /fhir/r4/{tenant}/$meta", s.handleMeta)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}/$meta", s.handleMeta)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/{id}/$meta-add", s.handleMetaAdd)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/{id}/$meta-delete", s.handleMetaDelete)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}/$everything", s.handlePatientEverything)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}/_history/{vid}", s.handleVRead)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}/_history", s.handleInstanceHistory)
	mux.HandleFunc("GET /fhir/r4/{tenant}/_history", s.handleInstanceHistory)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/_search", s.handleSearch)
	mux.HandleFunc("POST /fhir/r4/{tenant}/_search", s.handleSystemSearch)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}/{id}", s.handleRead)
	mux.HandleFunc("PUT /fhir/r4/{tenant}/{resourceType}/{id}", s.handleUpdate)
	mux.HandleFunc("PATCH /fhir/r4/{tenant}/{resourceType}/{id}", s.handlePatch)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/{resourceType}/{id}", s.handleDelete)
	mux.HandleFunc("GET /fhir/r4/{tenant}/{resourceType}", s.handleSearch)
	mux.HandleFunc("GET /fhir/r4/{tenant}", s.handleSystemSearch)
	mux.HandleFunc("PUT /fhir/r4/{tenant}/{resourceType}", s.handleConditionalUpdate)
	mux.HandleFunc("PATCH /fhir/r4/{tenant}/{resourceType}", s.handleConditionalPatch)
	mux.HandleFunc("DELETE /fhir/r4/{tenant}/{resourceType}", s.handleConditionalDelete)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}/$validate", s.handleValidate)
	mux.HandleFunc("POST /fhir/r4/{tenant}/$validate", s.handleValidate)
	mux.HandleFunc("POST /fhir/r4/{tenant}/{resourceType}", s.handleCreate)
	mux.HandleFunc("POST /fhir/r4/{tenant}", s.handleBundle)
	mux.HandleFunc("GET /fhir/r4/metadata", s.handleMetadata)
	mux.HandleFunc("GET /fhir/r4/.well-known/smart-configuration", s.handleSMARTConfig)
	mux.HandleFunc("GET /fhir/r4/.well-known/openid-configuration", s.handleOIDCConfig)
	mux.HandleFunc("GET /fhir/r4/.well-known/jwks.json", s.handleJWKS)
	mux.HandleFunc("GET /fhir/r4/.well-known/udap", s.handleUDAPDiscoveryWave54)
	mux.HandleFunc("GET /fhir/r4/.well-known/service-base-urls", s.handleServiceBaseURLs)
	mux.HandleFunc("GET /fhir/r4/.well-known/smart-brands.json", s.handleSMARTBrands)
	mux.HandleFunc("GET /fhir/r4/{tenant}/metadata", s.handleMetadata)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/smart-configuration", s.handleSMARTConfig)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/openid-configuration", s.handleOIDCConfig)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/jwks.json", s.handleJWKS)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/udap", s.handleUDAPDiscoveryWave54)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/service-base-urls", s.handleServiceBaseURLs)
	mux.HandleFunc("GET /fhir/r4/{tenant}/.well-known/smart-brands.json", s.handleSMARTBrands)

	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isGetOrHead := r.Method == http.MethodGet || r.Method == http.MethodHead
		if isGetOrHead || r.Method == http.MethodPost {
			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			if len(parts) == 4 && parts[0] == "fhir" && parts[1] == "r4" && parts[2] == "cds-services" && r.Method == http.MethodPost {
				r.SetPathValue("serviceId", parts[3])
				s.handleCDSServiceInvoke(w, r)
				return
			}
			if len(parts) == 4 && parts[0] == "fhir" && parts[1] == "r4" && parts[3] == "$iti-65" && r.Method == http.MethodPost {
				r.SetPathValue("tenant", parts[2])
				r.SetPathValue("op", "$iti-65")
				s.handleIHEMHDExchange(w, r)
				return
			}
			if len(parts) == 5 && parts[0] == "fhir" && parts[1] == "r4" {
				if s.dispatchTypeOpsCore(w, r, parts, isGetOrHead) || s.dispatchTypeOpsIGs(w, r, parts) {
					return
				}
			}
			if len(parts) == 6 && parts[0] == "fhir" && parts[1] == "r4" {
				if s.dispatchInstanceOpsIGs(w, r, parts) || s.dispatchInstanceOpsCore(w, r, parts, isGetOrHead) {
					return
				}
			}
			if len(parts) == 7 && parts[0] == "fhir" && parts[1] == "r4" {
				if r.Method == http.MethodPost && store.IsCompartmentType(parts[3]) && !strings.HasPrefix(parts[5], "$") && parts[5] != "_history" && parts[6] == "_search" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("compartmentType", store.CanonicalCompartmentType(parts[3]))
					r.SetPathValue("compartmentId", parts[4])
					r.SetPathValue("patientId", parts[4])
					r.SetPathValue("resourceType", parts[5])
					s.handleCompartmentSearch(w, r)
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})

	return router
}
