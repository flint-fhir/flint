package server

func addOpenAPICorePaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/healthz": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observability & Operations"},
				"summary":     "Liveness probe (HTTP 200 OK)",
				"operationId": "getHealthz",
				"responses": map[string]any{
					"200": map[string]any{"description": "Server process is alive"},
				},
			},
		},
		"/readyz": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observability & Operations"},
				"summary":     "Readiness probe verifying PostgreSQL operational store connectivity",
				"operationId": "getReadyz",
				"responses": map[string]any{
					"200": map[string]any{"description": "Server and PostgreSQL store are ready"},
					"503": map[string]any{"description": "Database connectivity check failed"},
				},
			},
		},
		"/metrics": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observability & Operations"},
				"summary":     "Prometheus exposition format operational metrics",
				"operationId": "getPrometheusMetrics",
				"responses": map[string]any{
					"200": map[string]any{"description": "Prometheus text/plain 0.0.4 metrics"},
				},
			},
		},
		"/metadata": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get FHIR R4 CapabilityStatement",
				"operationId": "getCapabilityStatement",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR CapabilityStatement"},
				},
			},
		},
		"/.well-known/smart-configuration": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get SMART on FHIR v2 Configuration",
				"operationId": "getSMARTConfiguration",
				"responses": map[string]any{
					"200": map[string]any{"description": "SMART 2.0 Discovery Document"},
				},
			},
		},
		"/.well-known/openid-configuration": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get OpenID Connect 1.0 Discovery Configuration",
				"operationId": "getOIDCConfiguration",
				"responses": map[string]any{
					"200": map[string]any{"description": "OIDC Discovery Document"},
				},
			},
		},
		"/.well-known/jwks.json": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get JSON Web Key Set (JWKS) for SMART JWT verification",
				"operationId": "getJWKS",
				"responses": map[string]any{
					"200": map[string]any{"description": "RFC 7517 JWKS Document"},
				},
			},
		},
		"/.well-known/service-base-urls": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get ONC HTI-1 Service Base URL Publication Bundle",
				"operationId": "getServiceBaseURLs",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 Bundle (collection) of active Endpoint and Organization resources"},
				},
			},
		},
		"/.well-known/smart-brands.json": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get HL7 SMART App Launch STU2.2 User-Access Brands Bundle",
				"operationId": "getSMARTBrands",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 User Access Brand Bundle of Organization and Endpoint resources"},
				},
			},
		},
		"/openapi.json": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Get OpenAPI 3.1.0 Specification",
				"operationId": "getOpenAPISpec",
				"responses": map[string]any{
					"200": map[string]any{"description": "OpenAPI 3.1.0 JSON Document"},
				},
			},
		},
		"/$docs": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "Interactive OpenAPI 3.1 & Conformance Explorer UI",
				"operationId": "getDocsExplorer",
				"responses": map[string]any{
					"200": map[string]any{"description": "Interactive HTML Explorer"},
				},
			},
		},
		"/": map[string]any{
			"get": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "System-level multi-type FHIR search across resource types (supports _type, _id, _lastUpdated, patient, code, _include, _revinclude)",
				"operationId": "systemSearchGet",
				"parameters": []map[string]any{
					{"name": "_type", "in": "query", "required": false, "description": "Comma-separated FHIR resource types (e.g. Patient,Observation,Condition)", "schema": map[string]any{"type": "string"}},
					{"name": "_id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "_lastUpdated", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle across requested FHIR resource types"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Execute ACID Transaction or Batch Bundle",
				"operationId": "executeBundle",
				"responses": map[string]any{
					"200": map[string]any{"description": "Transaction or Batch response Bundle"},
					"400": map[string]any{"description": "Validation failure OperationOutcome"},
					"412": map[string]any{"description": "If-Match / If-None-Exist precondition failure"},
				},
			},
		},
		"/_search": map[string]any{
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "System-level multi-type FHIR search via POST form body or query parameters (_type=Patient,Observation,Condition)",
				"operationId": "systemSearchPost",
				"parameters": []map[string]any{
					{"name": "_type", "in": "query", "required": false, "description": "Comma-separated FHIR resource types (e.g. Patient,Observation,Condition)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle across requested FHIR resource types"},
				},
			},
		},
		"/_history": map[string]any{
			"get": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "System-level version history Bundle across all FHIR resource types (supports _since, _at, _list, _summary, _elements)",
				"operationId": "systemHistory",
				"parameters": []map[string]any{
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 lower bound timestamp", "schema": map[string]any{"type": "string"}},
					{"name": "_at", "in": "query", "description": "Point-in-time or period currency filter (with optional comparator prefix eq, lt, le, gt, ge)", "schema": map[string]any{"type": "string"}},
					{"name": "_list", "in": "query", "description": "Cohort List or Group ID filter", "schema": map[string]any{"type": "string"}},
					{"name": "_summary", "in": "query", "description": "Summary projection mode (true, text, data, count, false)", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated top-level elements to project", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "History Bundle (type: history)"},
				},
			},
		},
		"/$validate": map[string]any{
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Validate any FHIR R4 resource against StructureDefinition & ValueSets",
				"operationId": "validateSystemResource",
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome validation result"},
				},
			},
		},
		"/$meta": map[string]any{
			"get": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "System-level summary of profiles, tags, and security labels across the server ($meta)",
				"operationId": "getSystemMeta",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (return.valueMeta)"},
				},
			},
		},
		"/$certify": map[string]any{
			"get": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Run 50-check automated FHIR R4, US Core v6.1.0 & v7.0.0, CQM, CDS Hooks, SDC, IPS, Da Vinci, and ONC (g)(10) certification suite",
				"operationId": "runCertificationSuiteGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Run 50-check automated FHIR R4, US Core v6.1.0 & v7.0.0, CQM, CDS Hooks, SDC, IPS, Da Vinci, and ONC (g)(10) certification suite",
				"operationId": "runCertificationSuitePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport resource"},
				},
			},
		},
		"/Measure/$evaluate-measure": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Evaluate a Clinical Quality Measure (e.g. CMS165, CMS122) across a cohort or individual patient",
				"operationId": "evaluateMeasureGet",
				"parameters": []map[string]any{
					{"name": "measure", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "periodStart", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "periodEnd", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "reportType", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"individual", "summary", "subject-list"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 MeasureReport resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Evaluate a Clinical Quality Measure via FHIR Parameters POST body",
				"operationId": "evaluateMeasurePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 MeasureReport resource"},
				},
			},
		},
		"/Measure/{id}/$evaluate-measure": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Evaluate a Clinical Quality Measure by Measure ID (supports single/multi-component stratifiers, sde-* supplemental data, and individual/subject-list/summary reports)",
				"operationId": "evaluateMeasureByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "periodStart", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "periodEnd", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "reportType", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"individual", "summary", "subject-list"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 MeasureReport resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Evaluate a Clinical Quality Measure by Measure ID via Parameters POST body",
				"operationId": "evaluateMeasureByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 MeasureReport resource"},
				},
			},
		},
		"/Measure/$care-gaps": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Generate HL7 Da Vinci DEQM Gaps-in-Care document Bundle ($care-gaps)",
				"operationId": "careGapsGet",
				"parameters": []map[string]any{
					{"name": "periodStart", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "periodEnd", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "status", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"open-gap", "closed-gap", "not-in-population"}}},
					{"name": "measureId", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 Da Vinci DEQM Gaps in Care Bundle (type: document)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Generate HL7 Da Vinci DEQM Gaps-in-Care document Bundle via Parameters POST body",
				"operationId": "careGapsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 Da Vinci DEQM Gaps in Care Bundle (type: document)"},
				},
			},
		},
		"/Measure/{id}/$care-gaps": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Generate HL7 Da Vinci DEQM Gaps-in-Care document Bundle for Measure/{id}",
				"operationId": "careGapsByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "periodStart", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "periodEnd", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "status", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"open-gap", "closed-gap", "not-in-population"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 Da Vinci DEQM Gaps in Care Bundle (type: document)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Clinical Quality Measures (eCQM)"},
				"summary":     "Generate HL7 Da Vinci DEQM Gaps-in-Care document Bundle for Measure/{id} (POST)",
				"operationId": "careGapsByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 Da Vinci DEQM Gaps in Care Bundle (type: document)"},
				},
			},
		},
		"/cds-services": map[string]any{
			"get": map[string]any{
				"tags":        []string{"CDS Hooks v2.0"},
				"summary":     "Discover built-in HL7 CDS Hooks v2.0 Clinical Decision Support services (supports RFC 7515 ES256/ES384/RS256 CDS Client JWS)",
				"operationId": "discoverCDSServices",
				"responses": map[string]any{
					"200": map[string]any{"description": "CDS Hooks v2.0 Service Discovery List"},
					"401": map[string]any{"description": "Missing or invalid CDS Hooks 2.0 Client Bearer JWS"},
				},
			},
		},
		"/cds-services/{serviceId}": map[string]any{
			"post": map[string]any{
				"tags":        []string{"CDS Hooks v2.0"},
				"summary":     "Invoke an HL7 CDS Hooks v2.0 service (patient-view, order-select) with automatic prefetch hydration and RFC 7515 Client JWS verification",
				"operationId": "invokeCDSService",
				"parameters": []map[string]any{
					{"name": "serviceId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "CDS Hooks v2.0 Cards response"},
					"401": map[string]any{"description": "Missing, expired, replayed (jti), or untrusted CDS Hooks 2.0 Client Bearer JWS"},
				},
			},
		},
		"/ValueSet/$expand": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Expand a FHIR R4 ValueSet by canonical URL and optional text filter",
				"operationId": "expandValueSetGet",
				"parameters": []map[string]any{
					{"name": "url", "in": "query", "required": false, "description": "Canonical ValueSet URL (e.g. http://hl7.org/fhir/ValueSet/administrative-gender)", "schema": map[string]any{"type": "string"}},
					{"name": "filter", "in": "query", "required": false, "description": "Case-insensitive code or display substring filter", "schema": map[string]any{"type": "string"}},
					{"name": "count", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					{"name": "offset", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Expanded FHIR R4 ValueSet resource"},
					"404": map[string]any{"description": "ValueSet not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Expand a FHIR R4 ValueSet via Parameters or ValueSet POST body",
				"operationId": "expandValueSetPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Expanded FHIR R4 ValueSet resource"},
				},
			},
		},
		"/ValueSet/{id}/$expand": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Expand a FHIR R4 ValueSet by logical ID",
				"operationId": "expandValueSetByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "filter", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "count", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					{"name": "offset", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Expanded FHIR R4 ValueSet resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Expand a FHIR R4 ValueSet by logical ID (POST)",
				"operationId": "expandValueSetByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Expanded FHIR R4 ValueSet resource"},
				},
			},
		},
		"/ValueSet/$validate-code": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept is a member of a FHIR R4 ValueSet",
				"operationId": "validateCodeValueSetGet",
				"parameters": []map[string]any{
					{"name": "url", "in": "query", "required": false, "description": "Canonical ValueSet URL", "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "description": "Code to validate", "schema": map[string]any{"type": "string"}},
					{"name": "system", "in": "query", "required": false, "description": "CodeSystem URI", "schema": map[string]any{"type": "string"}},
					{"name": "display", "in": "query", "required": false, "description": "Expected display string", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept is a member of a FHIR R4 ValueSet (POST Parameters)",
				"operationId": "validateCodeValueSetPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
		},
		"/ValueSet/{id}/$validate-code": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to ValueSet/{id}",
				"operationId": "validateCodeValueSetByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "system", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "display", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to ValueSet/{id} (POST Parameters)",
				"operationId": "validateCodeValueSetByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
		},
		"/ValueSet/$batch-validate-code": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Batch validate coded concepts against a FHIR R4 ValueSet (POST Parameters)",
				"operationId": "batchValidateCodeValueSetPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing per-coding validation results"},
				},
			},
		},
		"/ValueSet/{id}/$batch-validate-code": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Batch validate coded concepts against ValueSet/{id} (POST Parameters)",
				"operationId": "batchValidateCodeValueSetByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing per-coding validation results"},
				},
			},
		},
		"/CodeSystem/$lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Look up concept display, definition, and designations in a FHIR R4 CodeSystem",
				"operationId": "lookupCodeSystemGet",
				"parameters": []map[string]any{
					{"name": "system", "in": "query", "required": false, "description": "Canonical CodeSystem URL (e.g. http://loinc.org)", "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "description": "Concept code to look up", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (name, display, designation)"},
					"404": map[string]any{"description": "Concept or CodeSystem not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Look up concept in a FHIR R4 CodeSystem (POST Parameters)",
				"operationId": "lookupCodeSystemPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (name, display, designation)"},
				},
			},
		},
		"/CodeSystem/{id}/$lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Look up concept in CodeSystem/{id}",
				"operationId": "lookupCodeSystemByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (name, display, designation)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Look up concept in CodeSystem/{id} (POST Parameters)",
				"operationId": "lookupCodeSystemByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (name, display, designation)"},
				},
			},
		},
		"/CodeSystem/$validate-code": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to a FHIR R4 CodeSystem ($validate-code)",
				"operationId": "validateCodeCodeSystemGet",
				"parameters": []map[string]any{
					{"name": "url", "in": "query", "required": false, "description": "Canonical CodeSystem URL (e.g. http://snomed.info/sct)", "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "description": "Concept code to validate", "schema": map[string]any{"type": "string"}},
					{"name": "display", "in": "query", "required": false, "description": "Expected display text", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to a FHIR R4 CodeSystem (POST Parameters)",
				"operationId": "validateCodeCodeSystemPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
		},
		"/CodeSystem/{id}/$validate-code": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to CodeSystem/{id} ($validate-code)",
				"operationId": "validateCodeCodeSystemByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "display", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Validate that a coded concept belongs to CodeSystem/{id} (POST Parameters)",
				"operationId": "validateCodeCodeSystemByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, display)"},
				},
			},
		},
		"/CodeSystem/$batch-validate-code": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Batch validate coded concepts against a FHIR R4 CodeSystem (POST Parameters)",
				"operationId": "batchValidateCodeCodeSystemPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing per-coding validation results"},
				},
			},
		},
		"/CodeSystem/{id}/$batch-validate-code": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Batch validate coded concepts against CodeSystem/{id} (POST Parameters)",
				"operationId": "batchValidateCodeCodeSystemByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing per-coding validation results"},
				},
			},
		},
		"/CodeSystem/$subsumes": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Test the subsumption relationship between codeA and codeB in a CodeSystem ($subsumes)",
				"operationId": "subsumesCodeSystemGet",
				"parameters": []map[string]any{
					{"name": "system", "in": "query", "required": true, "description": "Canonical CodeSystem URL (e.g. http://snomed.info/sct)", "schema": map[string]any{"type": "string"}},
					{"name": "codeA", "in": "query", "required": true, "description": "First concept code", "schema": map[string]any{"type": "string"}},
					{"name": "codeB", "in": "query", "required": true, "description": "Second concept code", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (outcome = equivalent | subsumes | subsumed-by | not-subsumed)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Test the subsumption relationship between codeA/codingA and codeB/codingB (POST Parameters)",
				"operationId": "subsumesCodeSystemPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (outcome = equivalent | subsumes | subsumed-by | not-subsumed)"},
				},
			},
		},
		"/CodeSystem/{id}/$subsumes": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Test the subsumption relationship between codeA and codeB in CodeSystem/{id} ($subsumes)",
				"operationId": "subsumesCodeSystemByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "codeA", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "codeB", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (outcome = equivalent | subsumes | subsumed-by | not-subsumed)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Test the subsumption relationship between codeA/codingA and codeB/codingB in CodeSystem/{id} (POST Parameters)",
				"operationId": "subsumesCodeSystemByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (outcome = equivalent | subsumes | subsumed-by | not-subsumed)"},
				},
			},
		},
		"/ConceptMap/$translate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Translate a coded concept across terminology systems (e.g. SNOMED CT <-> ICD-10-CM, LOINC <-> SNOMED CT)",
				"operationId": "translateConceptMapGet",
				"parameters": []map[string]any{
					{"name": "url", "in": "query", "required": false, "description": "Canonical ConceptMap URL", "schema": map[string]any{"type": "string"}},
					{"name": "system", "in": "query", "required": false, "description": "Source CodeSystem URI", "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "description": "Source concept code", "schema": map[string]any{"type": "string"}},
					{"name": "targetsystem", "in": "query", "required": false, "description": "Target CodeSystem URI", "schema": map[string]any{"type": "string"}},
					{"name": "reverse", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, match)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Translate a coded concept across terminology systems (POST Parameters)",
				"operationId": "translateConceptMapPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, match)"},
				},
			},
		},
		"/ConceptMap/{id}/$translate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Translate a coded concept using ConceptMap/{id}",
				"operationId": "translateConceptMapByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "system", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "reverse", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, match)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology Services"},
				"summary":     "Translate a coded concept using ConceptMap/{id} (POST Parameters)",
				"operationId": "translateConceptMapByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (result, message, match)"},
				},
			},
		},
	})
}
