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
				if parts[2] == "cds-services" {
					r.SetPathValue("serviceId", parts[3])
					switch parts[4] {
					case "$dsi-attributes":
						s.handleCDSServiceDSIAttributes(w, r)
						return
					case "feedback":
						if r.Method == http.MethodPost {
							s.handleCDSServiceFeedback(w, r)
							return
						}
					}
				}
				if isGetOrHead && parts[4] == "_history" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handleInstanceHistory(w, r)
					return
				}
				if isGetOrHead && parts[4] == "$meta" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handleMeta(w, r)
					return
				}
				if r.Method == http.MethodPost && parts[3] == "cds-services" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("serviceId", parts[4])
					s.handleCDSServiceInvoke(w, r)
					return
				}
				if strings.EqualFold(parts[3], "AuditEvent") && parts[4] == "$verify-integrity" {
					r.SetPathValue("tenant", parts[2])
					s.handleAuditVerifyIntegrity(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$member-match" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientMemberMatch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$merge" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientMerge(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[4] == "$lastn" {
					r.SetPathValue("tenant", parts[2])
					s.handleObservationLastN(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[4] == "$stats" {
					r.SetPathValue("tenant", parts[2])
					s.handleObservationStats(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$run" {
					r.SetPathValue("tenant", parts[2])
					s.handleViewDefinitionRun(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$export" {
					r.SetPathValue("tenant", parts[2])
					s.handleViewDefinitionExport(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$sql" {
					r.SetPathValue("tenant", parts[2])
					s.handleViewDefinitionSQL(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$submit" {
					r.SetPathValue("tenant", parts[2])
					s.handleClaimSubmit(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Claim") && parts[4] == "$inquire" {
					r.SetPathValue("tenant", parts[2])
					s.handleClaimInquire(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$evaluate-measure" {
					r.SetPathValue("tenant", parts[2])
					s.handleEvaluateMeasure(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$care-gaps" {
					r.SetPathValue("tenant", parts[2])
					s.handleCareGaps(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$collect-data" {
					r.SetPathValue("tenant", parts[2])
					s.handleMeasureCollectData(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Measure") && parts[4] == "$submit-data" {
					r.SetPathValue("tenant", parts[2])
					s.handleMeasureSubmitData(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$expand" {
					r.SetPathValue("tenant", parts[2])
					s.handleValueSetExpand(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$validate-code" {
					r.SetPathValue("tenant", parts[2])
					s.handleValueSetValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$batch-validate-code" {
					r.SetPathValue("tenant", parts[2])
					s.handleValueSetBatchValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$lookup" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeSystemLookup(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$validate-code" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeSystemValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$batch-validate-code" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeSystemBatchValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$subsumes" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeSystemSubsumes(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$find-matches" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeSystemFindMatches(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$translate" {
					r.SetPathValue("tenant", parts[2])
					s.handleConceptMapTranslate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$docref" {
					r.SetPathValue("tenant", parts[2])
					s.handleDocumentReferenceDocref(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientSummary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ccda" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientCCDA(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$populate" {
					r.SetPathValue("tenant", parts[2])
					s.handleQuestionnairePopulate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$package" {
					r.SetPathValue("tenant", parts[2])
					s.handleQuestionnairePackage(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$questionnaire-package" {
					r.SetPathValue("tenant", parts[2])
					s.handleDTRQuestionnairePackageOp(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$next-question" {
					r.SetPathValue("tenant", parts[2])
					s.handleDTRNextQuestion(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$log-questionnaire-errors" {
					r.SetPathValue("tenant", parts[2])
					s.handleDTRLogQuestionnaireErrors(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$extract" {
					r.SetPathValue("tenant", parts[2])
					s.handleQuestionnaireResponseExtract(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && parts[4] == "$status" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					s.handleSubscriptionStatus(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && parts[4] == "$events" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					s.handleSubscriptionEvents(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && (parts[4] == "$bind-ws" || parts[4] == "$get-ws-binding-token") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					s.handleSubscriptionBindWS(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$closure" {
					r.SetPathValue("tenant", parts[2])
					s.handleClosure(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[4] == "$data-requirements" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handleDataRequirements(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[4] == "$submit" {
					r.SetPathValue("tenant", parts[2])
					s.handleCoverageEligibilitySubmit(w, r)
					return
				}
				if strings.EqualFold(parts[3], "GraphDefinition") && parts[4] == "$graph" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "GraphDefinition")
					s.handleResourceGraph(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					s.handleCDexSubmitAttachment(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Library") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleLibraryEvaluate(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$health-cards-issue" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientHealthCardsIssue(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$shlink" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientSHLinkIssue(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pathology-exchange-bundle" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientPathologyExchangeBundle(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$home-lab-report" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientHomeLabReport(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pcde" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientPCDE(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$evaluate-eligibility" {
					r.SetPathValue("tenant", parts[2])
					s.handleResearchStudyEvaluateEligibility(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$predetermine" {
					r.SetPathValue("tenant", parts[2])
					s.handleClaimPredetermine(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$evaluate-risk-condition-category" {
					r.SetPathValue("tenant", parts[2])
					s.handleMeasureEvaluateRiskConditionCategory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Schedule") && parts[4] == "$find" {
					r.SetPathValue("tenant", parts[2])
					s.handleScheduleFind(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[4] == "$crd" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handleOrderCRD(w, r)
					return
				}
				if strings.EqualFold(parts[3], "AdverseEvent") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleAdverseEventEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CarePlan") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleCarePlanEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$immds-forecast" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientImmDSForecast(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "Claim") && parts[4] == "$gfe-submit") || (strings.EqualFold(parts[3], "Patient") && parts[4] == "$gfe") {
					r.SetPathValue("tenant", parts[2])
					s.handleGFESubmit(w, r)
					return
				}
				if strings.EqualFold(parts[3], "RiskAssessment") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleRiskAssessmentEvaluate(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "Patient") || strings.EqualFold(parts[3], "Encounter") || strings.EqualFold(parts[3], "Group")) && parts[4] == "$everything" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handlePatientEverything(w, r)
					return
				}
				if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					s.handlePlanDefinitionApply(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ActivityDefinition") && parts[4] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					s.handleActivityDefinitionApply(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Appointment") && parts[4] == "$find" {
					r.SetPathValue("tenant", parts[2])
					s.handleAppointmentFind(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[4] == "$hold" {
					r.SetPathValue("tenant", parts[2])
					s.handleAppointmentHold(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[4] == "$book" {
					r.SetPathValue("tenant", parts[2])
					s.handleAppointmentBook(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "CapabilityStatement") || strings.EqualFold(parts[3], "metadata")) && parts[4] == "$subset" {
					r.SetPathValue("tenant", parts[2])
					s.handleCapabilityStatementSubset(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "CapabilityStatement") || strings.EqualFold(parts[3], "metadata")) && parts[4] == "$implements" {
					r.SetPathValue("tenant", parts[2])
					s.handleCapabilityStatementImplements(w, r)
					return
				}
				if strings.EqualFold(parts[3], "StructureDefinition") && parts[4] == "$snapshot" {
					r.SetPathValue("tenant", parts[2])
					s.handleStructureDefinitionSnapshot(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MessageHeader") && parts[4] == "$process-message" {
					r.SetPathValue("tenant", parts[2])
					s.handleProcessMessage(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "StructureMap") && parts[4] == "$transform" {
					r.SetPathValue("tenant", parts[2])
					s.handleStructureMapTransform(w, r)
					return
				}
				if strings.EqualFold(parts[3], "NamingSystem") && parts[4] == "$preferred-id" {
					r.SetPathValue("tenant", parts[2])
					s.handleNamingSystemPreferredID(w, r)
					return
				}
				if strings.EqualFold(parts[3], "List") && parts[4] == "$find" {
					r.SetPathValue("tenant", parts[2])
					s.handleListFind(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ChargeItem") && parts[4] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					s.handleChargeItemApply(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$document" {
					r.SetPathValue("tenant", parts[2])
					s.handleCompositionDocumentType(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$lookup" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "MedicationKnowledge")
					s.handleMedicationKnowledgeAndInteractions(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationRequest") && parts[4] == "$check-interactions" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "MedicationRequest")
					s.handleMedicationKnowledgeAndInteractions(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MessageHeader") && parts[4] == "$process-notification" {
					r.SetPathValue("tenant", parts[2])
					s.handleProcessNotification(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ihe-pix" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientIHEPix(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$collect-specimen" {
					r.SetPathValue("tenant", parts[2])
					s.handleServiceRequestCollectSpecimen(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleDiagnosticReportEvaluate(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$bulk-member-match" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientBulkMemberMatch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$admit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$admit")
					s.handleEncounterADTOps(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationRequest") && parts[4] == "$dispense" {
					r.SetPathValue("tenant", parts[2])
					s.handleMedicationRequestDispense(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "PractitionerRole") && parts[4] == "$find-providers") || (strings.EqualFold(parts[3], "HealthcareService") && parts[4] == "$find-services") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handlePlanNetDirectory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$sdoh-referral" {
					r.SetPathValue("tenant", parts[2])
					s.handleGravitySDOHReferral(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$sdoh-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientSDOHSummary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleConsentEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$carin-bb" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$carin-bb")
					s.handleCarinBlueButton(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$carin-bb-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$carin-bb-summary")
					s.handleCarinBlueButton(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$ecr-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ecr-report")
					s.handlePublicHealthECR(w, r)
					return
				}
				if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$ersd-lookup" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ersd-lookup")
					s.handlePublicHealthECR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$decease" {
					r.SetPathValue("tenant", parts[2])
					s.handlePatientVRDRDecease(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$mcode-summary")
					s.handleMCODEOncology(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Condition") && parts[4] == "$stage-cancer" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$stage-cancer")
					s.handleMCODEOncology(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$formulary-lookup" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$formulary-lookup")
					s.handleDaVinciDrugFormulary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Coverage") && parts[4] == "$formulary-coverage" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$formulary-coverage")
					s.handleDaVinciDrugFormulary(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$iti-65" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$iti-65")
					s.handleIHEMHDExchange(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$iti-67" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$iti-67")
					s.handleIHEMHDExchange(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && (parts[4] == "$find-subject-variants" || parts[4] == "$find-subject-tx-implications") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", parts[4])
					s.handleClinicalGenomics(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-summary")
					s.handlePACIOPostAcute(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$pacio-assess" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-assess")
					s.handlePACIOPostAcute(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$nhsn-hai-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$nhsn-hai-report")
					s.handleNHSNHAISurveillance(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$nhsn-acute-care" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$nhsn-acute-care")
					s.handleNHSNHAISurveillance(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$rwd-cohort" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$rwd-cohort")
					s.handleVulcanClinicalResearch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$enroll" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$enroll")
					s.handleVulcanClinicalResearch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$birth-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$birth-report")
					s.handleVitalRecordsBFDR(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$bfdr-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$bfdr-summary")
					s.handleVitalRecordsBFDR(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ihe-pdqm" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ihe-pdqm")
					s.handleIHEPDQmAndITI68(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$ihe-iti-68" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ihe-iti-68")
					s.handleIHEPDQmAndITI68(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Endpoint") && parts[4] == "$fast-endpoint-query" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$fast-endpoint-query")
					s.handleFASTNationalDirectory(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Organization") && parts[4] == "$fast-verify" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$fast-verify")
					s.handleFASTNationalDirectory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$physical-activity-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$physical-activity-summary")
					s.handlePhysicalActivityIG(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$physical-activity-referral" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$physical-activity-referral")
					s.handlePhysicalActivityIG(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "MedicinalProduct") || strings.EqualFold(parts[3], "MedicinalProductDefinition")) && parts[4] == "$epi-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$epi-document")
					s.handleVulcanEPIAndRegulatory(w, r)
					return
				}
				if r.Method == http.MethodPost && (strings.EqualFold(parts[3], "MedicinalProductAuthorization") || strings.EqualFold(parts[3], "RegulatedAuthorization")) && parts[4] == "$evaluate-authorization" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$evaluate-authorization")
					s.handleVulcanEPIAndRegulatory(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$elr-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$elr-submit")
					s.handlePublicHealthELR(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[4] == "$reportable-labs" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$reportable-labs")
					s.handlePublicHealthELR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$adi-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$adi-record")
					s.handlePACIOAdvanceDirectives(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$adi-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$adi-document")
					s.handlePACIOAdvanceDirectives(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ra-coding-gaps" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ra-coding-gaps")
					s.handleDaVinciRiskAdjustmentWave37(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$ra-remediate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$ra-remediate")
					s.handleDaVinciRiskAdjustmentWave37(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$eicr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$eicr-document")
					s.handlePublicHealthEICRAndRR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[4] == "$rr-process" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$rr-process")
					s.handlePublicHealthEICRAndRR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-WriteData" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pdex-WriteData")
					s.handleDaVinciPDexAndFormularyWave38(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$formulary-alternatives" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$formulary-alternatives")
					s.handleDaVinciPDexAndFormularyWave38(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$record-occupation" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$record-occupation")
					s.handleODHOccupationalHealth(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$odh-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$odh-summary")
					s.handleODHOccupationalHealth(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$cancer-registry-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$cancer-registry-report")
					s.handlePublicHealthCCRRAndMedMorph(w, r)
					return
				}
				if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$medmorph-kar" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$medmorph-kar")
					s.handlePublicHealthCCRRAndMedMorph(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$vbpr-performance" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vbpr-performance")
					s.handleDaVinciVBPR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$vbpr-attest" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vbpr-attest")
					s.handleDaVinciVBPR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-cognitive-assess" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-cognitive-assess")
					s.handlePACIOCognitiveStatus(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-cognitive-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-cognitive-summary")
					s.handlePACIOCognitiveStatus(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$rtpbc-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$rtpbc-submit")
					s.handleCarinRTPBC(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ClaimResponse") && parts[4] == "$rtpbc-coverage" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$rtpbc-coverage")
					s.handleCarinRTPBC(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$idi-match" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$idi-match")
					s.handleFASTDigitalIdentity(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Person") && parts[4] == "$verify-identity" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$verify-identity")
					s.handleFASTDigitalIdentity(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$pacio-timepoint" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-timepoint")
					s.handlePACIOReassessmentTimepoints(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Encounter") && parts[4] == "$pacio-timepoints" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-timepoints")
					s.handlePACIOReassessmentTimepoints(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$vrdr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vrdr-document")
					s.handlePublicHealthVRDRWave41(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$vrdr-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vrdr-submit")
					s.handlePublicHealthVRDRWave41(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-request" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$cdex-request")
					s.handleDaVinciCDexTaskRequestAndPoll(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-poll" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$cdex-poll")
					s.handleDaVinciCDexTaskRequestAndPoll(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-pfe-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-pfe-record")
					s.handlePACIOPFE(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-pfe-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pacio-pfe-summary")
					s.handlePACIOPFE(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$bfdr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$bfdr-document")
					s.handlePublicHealthBFDRWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$bfdr-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$bfdr-submit")
					s.handlePublicHealthBFDRWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[4] == "$cdex-submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$cdex-submit-attachment")
					s.handleDaVinciCDexWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-questionnaire-request" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$cdex-questionnaire-request")
					s.handleDaVinciCDexWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Procedure") && parts[4] == "$mcode-radiotherapy-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$mcode-radiotherapy-record")
					s.handleMCODERadiotherapyWave42(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-radiotherapy-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$mcode-radiotherapy-summary")
					s.handleMCODERadiotherapyWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Immunization") && parts[4] == "$iis-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$iis-submit")
					s.handlePublicHealthIISWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$iis-history" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$iis-history")
					s.handlePublicHealthIISWave43(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && (parts[4] == "$cdex-sign" || parts[4] == "$cdex-verify-signature") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", parts[4])
					s.handleDaVinciCDexSignatureWave43(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$mcode-genomics-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$mcode-genomics-report")
					s.handleMCODEGenomicsWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-genomics-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$mcode-genomics-summary")
					s.handleMCODEGenomicsWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$nbs-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$nbs-submit")
					s.handlePublicHealthNBSWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nbs-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$nbs-summary")
					s.handlePublicHealthNBSWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$pct-aeob-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pct-aeob-summary")
					s.handleDaVinciPCTWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[4] == "$pct-gfe-coordination" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$pct-gfe-coordination")
					s.handleDaVinciPCTWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "AdverseEvent") && parts[4] == "$vulcan-icsr-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vulcan-icsr-report")
					s.handleVulcanICSRAndSOAWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$vulcan-soa-timeline" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("op", "$vulcan-soa-timeline")
					s.handleVulcanICSRAndSOAWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Bundle") && parts[4] == "$ecr-submit" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthECRWave45(w, r, "ecr-submit")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ecr-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthECRWave45(w, r, "ecr-summary")
					return
				}
				if strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$sdoh-assess" {
					r.SetPathValue("tenant", parts[2])
					s.handleGravitySDOHWave45(w, r, "sdoh-assess")
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[4] == "$sdoh-fulfill" {
					r.SetPathValue("tenant", parts[2])
					s.handleGravitySDOHWave45(w, r, "sdoh-fulfill")
					return
				}
				if strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$vulcan-esource-extract" {
					r.SetPathValue("tenant", parts[2])
					s.handleVulcanESourceWave45(w, r, "vulcan-esource-extract")
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$vulcan-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleVulcanESourceWave45(w, r, "vulcan-summary")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$elr-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthELRAndCCRRWave46(w, r, "elr-summary")
					return
				}
				if strings.EqualFold(parts[3], "Bundle") && parts[4] == "$cancer-registry-submit" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthELRAndCCRRWave46(w, r, "cancer-registry-submit")
					return
				}
				if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$carin-bb-claims" {
					r.SetPathValue("tenant", parts[2])
					s.handleCARINBBAndRTPBCWave46(w, r, "carin-bb-claims")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$rtpbc-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleCARINBBAndRTPBCWave46(w, r, "rtpbc-summary")
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[4] == "$pacio-toc-bundle" {
					r.SetPathValue("tenant", parts[2])
					s.handlePACIOTOCAndADIWave46(w, r, "pacio-toc-bundle")
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[4] == "$adi-verify" {
					r.SetPathValue("tenant", parts[2])
					s.handlePACIOTOCAndADIWave46(w, r, "adi-verify")
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$nhsn-aur-submit" {
					r.SetPathValue("tenant", parts[2])
					s.handleNHSNHAIAURWave47(w, r, "nhsn-aur-submit")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nhsn-hai-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleNHSNHAIAURWave47(w, r, "nhsn-hai-summary")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-trial-match" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeXMCODEWave47(w, r, "mcode-trial-match")
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[4] == "$mcode-disease-status" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeXMCODEWave47(w, r, "mcode-disease-status")
					return
				}
				if strings.EqualFold(parts[3], "OrganizationAffiliation") && parts[4] == "$fast-network-query" {
					r.SetPathValue("tenant", parts[2])
					s.handleFASTNDHNetworkWave47(w, r, "fast-network-query")
					return
				}
				if strings.EqualFold(parts[3], "HealthcareService") && parts[4] == "$fast-attest" {
					r.SetPathValue("tenant", parts[2])
					s.handleFASTNDHNetworkWave47(w, r, "fast-attest")
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$ra-evaluate-risk" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciRAAndCDexWave49(w, r, "ra-evaluate-risk")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ra-coding-gap-report" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciRAAndCDexWave49(w, r, "ra-coding-gap-report")
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciRAAndCDexWave49(w, r, "cdex-submit-attachment")
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[4] == "$nhsn-dqm-evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleNHSNDQMWave49(w, r, "nhsn-dqm-evaluate")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nhsn-ach-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleNHSNDQMWave49(w, r, "nhsn-ach-summary")
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$dtr-questionnaire-package" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciBurdenReductionWave50(w, r, "dtr-questionnaire-package")
					return
				}
				if strings.EqualFold(parts[3], "Claim") && parts[4] == "$pas-inquire" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciBurdenReductionWave50(w, r, "pas-inquire")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$burden-reduction-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciBurdenReductionWave50(w, r, "burden-reduction-summary")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-trial-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeXMCODEWave47(w, r, "mcode-trial-summary")
					return
				}
				if strings.EqualFold(parts[3], "VerificationResult") && parts[4] == "$ndh-verify" {
					r.SetPathValue("tenant", parts[2])
					s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-verify")
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[4] == "$ndh-directory-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-directory-summary")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[4] == "$confirm-attribution-list" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciATRWave51(w, r, "confirm-attribution-list")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[4] == "$atr-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciATRWave51(w, r, "atr-summary")
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[4] == "$pacio-splasch-record" {
					r.SetPathValue("tenant", parts[2])
					s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-record")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-splasch-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-summary")
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$vulcan-rwd-cohort" {
					r.SetPathValue("tenant", parts[2])
					s.handleVulcanRWDWave51(w, r, "vulcan-rwd-cohort")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$vulcan-rwd-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleVulcanRWDWave51(w, r, "vulcan-rwd-summary")
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$saner-report-capacity" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthSANERWave52(w, r, "saner-report-capacity")
					return
				}
				if strings.EqualFold(parts[3], "Location") && parts[4] == "$saner-capacity-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handlePublicHealthSANERWave52(w, r, "saner-capacity-summary")
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$codex-rttd-plan" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeXRTTDWave52(w, r, "codex-rttd-plan")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$codex-rttd-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleCodeXRTTDWave52(w, r, "codex-rttd-summary")
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[4] == "$sdoh-consent-record" {
					r.SetPathValue("tenant", parts[2])
					s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-consent-record")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$sdoh-care-bundle" {
					r.SetPathValue("tenant", parts[2])
					s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-care-bundle")
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[4] == "$udap-register" {
					r.SetPathValue("tenant", parts[2])
					s.handleUDAPSecurityWave54(w, r, "udap-register")
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[4] == "$udap-trust-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleUDAPSecurityWave54(w, r, "udap-trust-summary")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[4] == "$pdex-provider-member-match" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-member-match")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-provider-everything" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-everything")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-payer-exchange" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-exchange")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-payer-summary" {
					r.SetPathValue("tenant", parts[2])
					s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-summary")
					return
				}
				if strings.EqualFold(parts[3], "TestScript") && parts[4] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					s.handleTestScriptEvaluate(w, r)
					return
				}
				if r.Method == http.MethodPost && parts[4] == "$convert" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					s.handleResourceConvert(w, r)
					return
				}
			}
			if len(parts) == 6 && parts[0] == "fhir" && parts[1] == "r4" {
				if strings.EqualFold(parts[3], "TestScript") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleTestScriptEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[5] == "$udap-register" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleUDAPSecurityWave54(w, r, "udap-register")
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[5] == "$udap-trust-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleUDAPSecurityWave54(w, r, "udap-trust-summary")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[5] == "$pdex-provider-member-match" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-member-match")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pdex-provider-everything" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-everything")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pdex-payer-exchange" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-exchange")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pdex-payer-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-summary")
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$saner-report-capacity" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthSANERWave52(w, r, "saner-report-capacity")
					return
				}
				if strings.EqualFold(parts[3], "Location") && parts[5] == "$saner-capacity-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthSANERWave52(w, r, "saner-capacity-summary")
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[5] == "$codex-rttd-plan" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeXRTTDWave52(w, r, "codex-rttd-plan")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$codex-rttd-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeXRTTDWave52(w, r, "codex-rttd-summary")
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[5] == "$sdoh-consent-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-consent-record")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$sdoh-care-bundle" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-care-bundle")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[5] == "$confirm-attribution-list" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$confirm-attribution-list")
					s.handleDaVinciATRWave51(w, r, "confirm-attribution-list")
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[5] == "$atr-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciATRWave51(w, r, "atr-summary")
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[5] == "$pacio-splasch-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-record")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-splasch-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-summary")
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[5] == "$vulcan-rwd-cohort" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleVulcanRWDWave51(w, r, "vulcan-rwd-cohort")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$vulcan-rwd-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleVulcanRWDWave51(w, r, "vulcan-rwd-summary")
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$dtr-questionnaire-package" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciBurdenReductionWave50(w, r, "dtr-questionnaire-package")
					return
				}
				if strings.EqualFold(parts[3], "Claim") && parts[5] == "$pas-inquire" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciBurdenReductionWave50(w, r, "pas-inquire")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$burden-reduction-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciBurdenReductionWave50(w, r, "burden-reduction-summary")
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[5] == "$run" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleViewDefinitionRun(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[5] == "$export" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleViewDefinitionExport(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ViewDefinition") && parts[5] == "$sql" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleViewDefinitionSQL(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$mcode-trial-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeXMCODEWave47(w, r, "mcode-trial-summary")
					return
				}
				if strings.EqualFold(parts[3], "VerificationResult") && parts[5] == "$ndh-verify" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-verify")
					return
				}
				if strings.EqualFold(parts[3], "Organization") && parts[5] == "$ndh-directory-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-directory-summary")
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$ra-evaluate-risk" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciRAAndCDexWave49(w, r, "ra-evaluate-risk")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ra-coding-gap-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciRAAndCDexWave49(w, r, "ra-coding-gap-report")
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[5] == "$cdex-submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciRAAndCDexWave49(w, r, "cdex-submit-attachment")
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[5] == "$nhsn-dqm-evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleNHSNDQMWave49(w, r, "nhsn-dqm-evaluate")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$nhsn-ach-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleNHSNDQMWave49(w, r, "nhsn-ach-summary")
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[5] == "$sdoh-referral" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGravitySDOHReferral(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$nhsn-aur-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleNHSNHAIAURWave47(w, r, "nhsn-aur-submit")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$nhsn-hai-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleNHSNHAIAURWave47(w, r, "nhsn-hai-summary")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$mcode-trial-match" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeXMCODEWave47(w, r, "mcode-trial-match")
					return
				}
				if strings.EqualFold(parts[3], "Observation") && parts[5] == "$mcode-disease-status" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeXMCODEWave47(w, r, "mcode-disease-status")
					return
				}
				if strings.EqualFold(parts[3], "OrganizationAffiliation") && parts[5] == "$fast-network-query" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleFASTNDHNetworkWave47(w, r, "fast-network-query")
					return
				}
				if strings.EqualFold(parts[3], "HealthcareService") && parts[5] == "$fast-attest" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleFASTNDHNetworkWave47(w, r, "fast-attest")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$elr-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthELRAndCCRRWave46(w, r, "elr-summary")
					return
				}
				if strings.EqualFold(parts[3], "Bundle") && parts[5] == "$cancer-registry-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthELRAndCCRRWave46(w, r, "cancer-registry-submit")
					return
				}
				if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[5] == "$carin-bb-claims" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCARINBBAndRTPBCWave46(w, r, "carin-bb-claims")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$rtpbc-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCARINBBAndRTPBCWave46(w, r, "rtpbc-summary")
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[5] == "$pacio-toc-bundle" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePACIOTOCAndADIWave46(w, r, "pacio-toc-bundle")
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[5] == "$adi-verify" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePACIOTOCAndADIWave46(w, r, "adi-verify")
					return
				}
				if strings.EqualFold(parts[3], "Bundle") && parts[5] == "$ecr-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthECRWave45(w, r, "ecr-submit")
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ecr-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePublicHealthECRWave45(w, r, "ecr-summary")
					return
				}
				if strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[5] == "$sdoh-assess" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGravitySDOHWave45(w, r, "sdoh-assess")
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[5] == "$sdoh-fulfill" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGravitySDOHWave45(w, r, "sdoh-fulfill")
					return
				}
				if strings.EqualFold(parts[3], "ResearchSubject") && parts[5] == "$vulcan-esource-extract" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleVulcanESourceWave45(w, r, "vulcan-esource-extract")
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[5] == "$vulcan-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleVulcanESourceWave45(w, r, "vulcan-summary")
					return
				}
				if strings.EqualFold(parts[3], "DiagnosticReport") && parts[5] == "$nbs-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$nbs-submit")
					s.handlePublicHealthNBSWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$nbs-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$nbs-summary")
					s.handlePublicHealthNBSWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[5] == "$pct-aeob-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pct-aeob-summary")
					s.handleDaVinciPCTWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[5] == "$pct-gfe-coordination" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pct-gfe-coordination")
					s.handleDaVinciPCTWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "AdverseEvent") && parts[5] == "$vulcan-icsr-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$vulcan-icsr-report")
					s.handleVulcanICSRAndSOAWave44(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchSubject") && parts[5] == "$vulcan-soa-timeline" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$vulcan-soa-timeline")
					s.handleVulcanICSRAndSOAWave44(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Immunization") && parts[5] == "$iis-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$iis-submit")
					s.handlePublicHealthIISWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$iis-history" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$iis-history")
					s.handlePublicHealthIISWave43(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && (parts[5] == "$cdex-sign" || parts[5] == "$cdex-verify-signature") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", parts[5])
					s.handleDaVinciCDexSignatureWave43(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[5] == "$mcode-genomics-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$mcode-genomics-report")
					s.handleMCODEGenomicsWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$mcode-genomics-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$mcode-genomics-summary")
					s.handleMCODEGenomicsWave43(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[5] == "$bfdr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$bfdr-document")
					s.handlePublicHealthBFDRWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[5] == "$cdex-submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$cdex-submit-attachment")
					s.handleDaVinciCDexWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[5] == "$cdex-questionnaire-request" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$cdex-questionnaire-request")
					s.handleDaVinciCDexWave42(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Procedure") && parts[5] == "$mcode-radiotherapy-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$mcode-radiotherapy-record")
					s.handleMCODERadiotherapyWave42(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$mcode-radiotherapy-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$mcode-radiotherapy-summary")
					s.handleMCODERadiotherapyWave42(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[5] == "$vrdr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$vrdr-document")
					s.handlePublicHealthVRDRWave41(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[5] == "$cdex-request" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$cdex-request")
					s.handleDaVinciCDexTaskRequestAndPoll(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Task") && parts[5] == "$cdex-poll" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$cdex-poll")
					s.handleDaVinciCDexTaskRequestAndPoll(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-pfe-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-pfe-record")
					s.handlePACIOPFE(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-pfe-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-pfe-summary")
					s.handlePACIOPFE(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[5] == "$rtpbc-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$rtpbc-submit")
					s.handleCarinRTPBC(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ClaimResponse") && parts[5] == "$rtpbc-coverage" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$rtpbc-coverage")
					s.handleCarinRTPBC(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Person") && parts[5] == "$verify-identity" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$verify-identity")
					s.handleFASTDigitalIdentity(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[5] == "$pacio-timepoint" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-timepoint")
					s.handlePACIOReassessmentTimepoints(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Encounter") && parts[5] == "$pacio-timepoints" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-timepoints")
					s.handlePACIOReassessmentTimepoints(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$cancer-registry-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$cancer-registry-report")
					s.handlePublicHealthCCRRAndMedMorph(w, r)
					return
				}
				if strings.EqualFold(parts[3], "PlanDefinition") && parts[5] == "$medmorph-kar" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$medmorph-kar")
					s.handlePublicHealthCCRRAndMedMorph(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$vbpr-performance" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$vbpr-performance")
					s.handleDaVinciVBPR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$vbpr-attest" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$vbpr-attest")
					s.handleDaVinciVBPR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-cognitive-assess" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-cognitive-assess")
					s.handlePACIOCognitiveStatus(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-cognitive-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-cognitive-summary")
					s.handlePACIOCognitiveStatus(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[5] == "$eicr-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$eicr-document")
					s.handlePublicHealthEICRAndRR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[5] == "$rr-process" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$rr-process")
					s.handlePublicHealthEICRAndRR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$pdex-WriteData" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pdex-WriteData")
					s.handleDaVinciPDexAndFormularyWave38(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[5] == "$formulary-alternatives" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$formulary-alternatives")
					s.handleDaVinciPDexAndFormularyWave38(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$record-occupation" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$record-occupation")
					s.handleODHOccupationalHealth(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$odh-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$odh-summary")
					s.handleODHOccupationalHealth(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[5] == "$elr-submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$elr-submit")
					s.handlePublicHealthELR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$adi-record" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$adi-record")
					s.handlePACIOAdvanceDirectives(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ra-coding-gaps" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$ra-coding-gaps")
					s.handleDaVinciRiskAdjustmentWave37(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[5] == "$ra-remediate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$ra-remediate")
					s.handleDaVinciRiskAdjustmentWave37(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Organization") && parts[5] == "$fast-verify" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$fast-verify")
					s.handleFASTNationalDirectory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$physical-activity-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$physical-activity-summary")
					s.handlePhysicalActivityIG(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "MedicinalProduct") || strings.EqualFold(parts[3], "MedicinalProductDefinition")) && parts[5] == "$epi-document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$epi-document")
					s.handleVulcanEPIAndRegulatory(w, r)
					return
				}
				if r.Method == http.MethodPost && (strings.EqualFold(parts[3], "MedicinalProductAuthorization") || strings.EqualFold(parts[3], "RegulatedAuthorization")) && parts[5] == "$evaluate-authorization" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$evaluate-authorization")
					s.handleVulcanEPIAndRegulatory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[5] == "$rwd-cohort" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$rwd-cohort")
					s.handleVulcanClinicalResearch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ResearchSubject") && parts[5] == "$enroll" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$enroll")
					s.handleVulcanClinicalResearch(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$birth-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$birth-report")
					s.handleVitalRecordsBFDR(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DocumentReference") && parts[5] == "$ihe-iti-68" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$ihe-iti-68")
					s.handleIHEPDQmAndITI68(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && (parts[5] == "$find-subject-variants" || parts[5] == "$find-subject-tx-implications") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", parts[5])
					s.handleClinicalGenomics(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pacio-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-summary")
					s.handlePACIOPostAcute(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[5] == "$pacio-assess" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$pacio-assess")
					s.handlePACIOPostAcute(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[5] == "$nhsn-hai-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$nhsn-hai-report")
					s.handleNHSNHAISurveillance(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$mcode-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$mcode-summary")
					s.handleMCODEOncology(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Condition") && parts[5] == "$stage-cancer" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$stage-cancer")
					s.handleMCODEOncology(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Coverage") && parts[5] == "$formulary-coverage" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$formulary-coverage")
					s.handleDaVinciDrugFormulary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$carin-bb" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$carin-bb")
					s.handleCarinBlueButton(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[5] == "$ecr-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", "$ecr-report")
					s.handlePublicHealthECR(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$decease" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientVRDRDecease(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$sdoh-summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientSDOHSummary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Consent") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleConsentEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Group") && parts[5] == "$davinci-data-export" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDaVinciDataExport(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && (parts[5] == "$transfer" || parts[5] == "$discharge") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", parts[5])
					s.handleEncounterADTOps(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationRequest") && parts[5] == "$dispense" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleMedicationRequestDispense(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ihe-pix" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientIHEPix(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ServiceRequest") && parts[5] == "$collect-specimen" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleServiceRequestCollectSpecimen(w, r)
					return
				}
				if strings.EqualFold(parts[3], "DiagnosticReport") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDiagnosticReportEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Group") && (parts[5] == "$member-add" || parts[5] == "$member-remove" || parts[5] == "$confirm-attribution-list") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					r.SetPathValue("op", parts[5])
					s.handleGroupATRMember(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[5] == "$lookup" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "MedicationKnowledge")
					r.SetPathValue("id", parts[4])
					s.handleMedicationKnowledgeAndInteractions(w, r)
					return
				}
				if strings.EqualFold(parts[3], "MedicationRequest") && parts[5] == "$check-interactions" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "MedicationRequest")
					r.SetPathValue("id", parts[4])
					s.handleMedicationKnowledgeAndInteractions(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ChargeItem") && parts[5] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleChargeItemApply(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "StructureMap") && parts[5] == "$transform" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleStructureMapTransform(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[5] == "$hold" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleAppointmentHold(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[5] == "$book" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleAppointmentBook(w, r)
					return
				}
				if strings.EqualFold(parts[3], "StructureDefinition") && parts[5] == "$snapshot" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleStructureDefinitionSnapshot(w, r)
					return
				}
				if parts[5] == "$everything" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handlePatientEverything(w, r)
					return
				}
				if r.Method == http.MethodPost && parts[5] == "$reindex" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleReindex(w, r)
					return
				}
				if strings.EqualFold(parts[3], "PlanDefinition") && parts[5] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePlanDefinitionApply(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ActivityDefinition") && parts[5] == "$apply" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleActivityDefinitionApply(w, r)
					return
				}
				if parts[5] == "$validate" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleValidate(w, r)
					return
				}
				if parts[5] == "$diff" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleDiff(w, r)
					return
				}
				if parts[5] == "$graph" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleResourceGraph(w, r)
					return
				}
				if r.Method == http.MethodPost && parts[5] == "$expunge" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleExpunge(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$purge" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Patient")
					r.SetPathValue("id", parts[4])
					s.handlePatientPurge(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && parts[5] == "$status" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					r.SetPathValue("id", parts[4])
					s.handleSubscriptionStatus(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && parts[5] == "$events" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					r.SetPathValue("id", parts[4])
					s.handleSubscriptionEvents(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Subscription") && (parts[5] == "$bind-ws" || parts[5] == "$get-ws-binding-token") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", "Subscription")
					r.SetPathValue("id", parts[4])
					s.handleSubscriptionBindWS(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[5] == "$data-requirements" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleDataRequirements(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[5] == "$submit" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCoverageEligibilitySubmit(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[5] == "$submit-attachment" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCDexSubmitAttachment(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Library") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleLibraryEvaluate(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards-issue" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientHealthCardsIssue(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$shlink" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientSHLinkIssue(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$shlink-revoke" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientSHLinkRevoke(w, r)
					return
				}
				if isGetOrHead && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards.smart-health-card" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientSmartHealthCardDownload(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pathology-exchange-bundle" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientPathologyExchangeBundle(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$home-lab-report" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientHomeLabReport(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pcde" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientPCDE(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ResearchStudy") && parts[5] == "$evaluate-eligibility" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleResearchStudyEvaluateEligibility(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[5] == "$predetermine" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleClaimPredetermine(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[5] == "$evaluate-risk-condition-category" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleMeasureEvaluateRiskConditionCategory(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Schedule") && parts[5] == "$find" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleScheduleFind(w, r)
					return
				}
				if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[5] == "$crd" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleOrderCRD(w, r)
					return
				}
				if strings.EqualFold(parts[3], "AdverseEvent") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleAdverseEventEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CarePlan") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCarePlanEvaluate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$immds-forecast" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientImmDSForecast(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$gfe" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGFESubmit(w, r)
					return
				}
				if strings.EqualFold(parts[3], "RiskAssessment") && parts[5] == "$evaluate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleRiskAssessmentEvaluate(w, r)
					return
				}
				if parts[5] == "$fhirpath" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleFHIRPath(w, r)
					return
				}
				if r.Method == http.MethodGet && parts[5] == "$provenance" && !strings.HasPrefix(parts[3], "$") {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("resourceType", parts[3])
					r.SetPathValue("id", parts[4])
					s.handleResourceProvenance(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$summary" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientSummary(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ccda" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handlePatientCCDA(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Composition") && parts[5] == "$document" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCompositionDocument(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$populate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleQuestionnairePopulate(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$package" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleQuestionnairePackage(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$questionnaire-package" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDTRQuestionnairePackageOp(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$next-question" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDTRNextQuestion(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$log-questionnaire-errors" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleDTRLogQuestionnaireErrors(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Claim") && parts[5] == "$inquire" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleClaimInquire(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[5] == "$extract" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleQuestionnaireResponseExtract(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[5] == "$evaluate-measure" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleEvaluateMeasure(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[5] == "$collect-data" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleMeasureCollectData(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Measure") && parts[5] == "$submit-data" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleMeasureSubmitData(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Group") && parts[5] == "$add" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGroupAdd(w, r)
					return
				}
				if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Group") && parts[5] == "$remove" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleGroupRemove(w, r)
					return
				}
				if strings.EqualFold(parts[3], "Measure") && parts[5] == "$care-gaps" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCareGaps(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$expand" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleValueSetExpand(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$validate-code" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleValueSetValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$batch-validate-code" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleValueSetBatchValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$lookup" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeSystemLookup(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$validate-code" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeSystemValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$batch-validate-code" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeSystemBatchValidateCode(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$subsumes" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeSystemSubsumes(w, r)
					return
				}
				if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$find-matches" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleCodeSystemFindMatches(w, r)
					return
				}
				if strings.EqualFold(parts[3], "ConceptMap") && parts[5] == "$translate" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("id", parts[4])
					s.handleConceptMapTranslate(w, r)
					return
				}
				if isGetOrHead && parts[3] == "$export-file" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("jobId", parts[4])
					r.SetPathValue("fileName", parts[5])
					s.handleExportFile(w, r)
					return
				}
				if parts[3] == "cds-services" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("serviceId", parts[4])
					switch parts[5] {
					case "$dsi-attributes":
						s.handleCDSServiceDSIAttributes(w, r)
						return
					case "feedback":
						if r.Method == http.MethodPost {
							s.handleCDSServiceFeedback(w, r)
							return
						}
					}
				}
				if isGetOrHead && store.IsCompartmentType(parts[3]) && !strings.HasPrefix(parts[5], "$") && parts[5] != "_history" {
					r.SetPathValue("tenant", parts[2])
					r.SetPathValue("compartmentType", store.CanonicalCompartmentType(parts[3]))
					r.SetPathValue("compartmentId", parts[4])
					r.SetPathValue("patientId", parts[4])
					r.SetPathValue("resourceType", parts[5])
					s.handleCompartmentSearch(w, r)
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
