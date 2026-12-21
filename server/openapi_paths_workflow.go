package server

func addOpenAPIWorkflowPaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/$export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "System-level FHIR Bulk Data Export (ONC (g)(10) NDJSON)",
				"operationId": "systemBulkExport",
				"parameters": []map[string]any{
					{"name": "_type", "in": "query", "description": "Comma-separated FHIR resource types (e.g. Patient,Observation)", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "Only include resources updated at or after this ISO-8601 timestamp", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "Only include resources updated at or before this ISO-8601 timestamp", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project (adds SUBSETTED tag)", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters (e.g. Observation?category=vital-signs)", "schema": map[string]any{"type": "string"}},
					{"name": "_outputFormat", "in": "query", "description": "NDJSON output format (default application/fhir+ndjson)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON (application/fhir+ndjson) or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "System-level FHIR Bulk Data Export via POST Parameters kick-off",
				"operationId": "systemBulkExportPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
				},
			},
		},
		"/Patient/$export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Patient-level Cohort Bulk Data Export (ONC (g)(10) NDJSON)",
				"operationId": "patientGroupBulkExport",
				"parameters": []map[string]any{
					{"name": "_type", "in": "query", "description": "Comma-separated FHIR resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters", "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "description": "Optional patient cohort filter (e.g. Patient/pat-1,Patient/pat-2)", "schema": map[string]any{"type": "string"}},
					{"name": "_outputFormat", "in": "query", "description": "NDJSON output format (application/fhir+ndjson)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON (application/fhir+ndjson)"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Patient-level Cohort Bulk Data Export via POST Parameters kick-off",
				"operationId": "patientGroupBulkExportPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
				},
			},
		},
		"/Group/{id}/$export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)", "Group"},
				"summary":     "ONC (g)(10) Group Cohort Bulk Data Export resolving active Group.member Patients",
				"operationId": "groupBulkExport",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "description": "Comma-separated FHIR resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters", "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "description": "Optional patient subset filter within the Group cohort", "schema": map[string]any{"type": "string"}},
					{"name": "_outputFormat", "in": "query", "description": "NDJSON output format (application/fhir+ndjson)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON (application/fhir+ndjson) or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
					"404": map[string]any{"description": "Group not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Bulk Data ($export)", "Group"},
				"summary":     "ONC (g)(10) Group Cohort Bulk Data Export via POST Parameters kick-off",
				"operationId": "groupBulkExportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted (Content-Location polling URL)"},
				},
			},
		},
		"/Patient/{id}/$export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Single-Patient Compartment Bulk Data Export (NDJSON)",
				"operationId": "singlePatientBulkExport",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "description": "Comma-separated FHIR resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON (application/fhir+ndjson)"},
					"202": map[string]any{"description": "Async job accepted"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Single-Patient Compartment Bulk Data Export via POST Parameters kick-off",
				"operationId": "singlePatientBulkExportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Newline-delimited FHIR JSON or BulkExportManifest"},
					"202": map[string]any{"description": "Async job accepted"},
				},
			},
		},
		"/Subscription/$status": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Query FHIR R4 Subscription status and delivery telemetry across active subscriptions ($status)",
				"operationId": "subscriptionStatusAllGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "description": "Optional Subscription ID", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle of FHIR Parameters subscription status reports (or single Parameters if id specified)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Query FHIR R4 Subscription status via POST Parameters ($status)",
				"operationId": "subscriptionStatusAllPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle of FHIR Parameters subscription status reports"},
				},
			},
		},
		"/Subscription/{id}/$status": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Query FHIR R4 Subscription/{id} status, events-since-subscription-start, and error diagnostics ($status)",
				"operationId": "subscriptionStatusGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters subscription status report"},
					"404": map[string]any{"description": "Subscription not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Query FHIR R4 Subscription/{id} status ($status, POST)",
				"operationId": "subscriptionStatusPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters subscription status report"},
				},
			},
		},
		"/$subscriptions-ws": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "RFC 6455 WebSocket stream for FHIR R4 & R5 Backport Subscription notifications",
				"operationId": "subscriptionsWebSocket",
				"responses": map[string]any{
					"101": map[string]any{"description": "Switching Protocols (RFC 6455 WebSocket stream)"},
				},
			},
		},
		"/Subscription/$bind-ws": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for active Subscription(s) ($bind-ws, GET)",
				"operationId": "subscriptionBindWSGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for active Subscription(s) ($bind-ws, POST)",
				"operationId": "subscriptionBindWSPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
		},
		"/Subscription/{id}/$bind-ws": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for Subscription/{id} ($bind-ws, GET)",
				"operationId": "subscriptionInstanceBindWSGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for Subscription/{id} ($bind-ws, POST)",
				"operationId": "subscriptionInstanceBindWSPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
		},
		"/Subscription/$get-ws-binding-token": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for active Subscription(s) ($get-ws-binding-token, GET)",
				"operationId": "subscriptionGetWSBindingTokenGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for active Subscription(s) ($get-ws-binding-token, POST)",
				"operationId": "subscriptionGetWSBindingTokenPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
		},
		"/Subscription/{id}/$get-ws-binding-token": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for Subscription/{id} ($get-ws-binding-token, GET)",
				"operationId": "subscriptionInstanceGetWSBindingTokenGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "Mint short-lived WebSocket binding token for Subscription/{id} ($get-ws-binding-token, POST)",
				"operationId": "subscriptionInstanceGetWSBindingTokenPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters with token, expiration, websocket-url, and subscription"},
				},
			},
		},
		"/$export-poll/{jobId}": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Poll Bulk Data Export Job Manifest",
				"operationId": "pollBulkExportJob",
				"parameters": []map[string]any{
					{"name": "jobId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "BulkExportManifest JSON"},
				},
			},
			"delete": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Cancel / Delete Bulk Data Export Job",
				"operationId": "cancelBulkExportJob",
				"parameters": []map[string]any{
					{"name": "jobId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"202": map[string]any{"description": "Export job deleted"},
				},
			},
		},
		"/$export-file/{jobId}/{fileName}": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Download Bulk Data Export NDJSON File",
				"operationId": "downloadBulkExportFile",
				"parameters": []map[string]any{
					{"name": "jobId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "fileName", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "application/fhir+ndjson stream"},
				},
			},
		},
		"/$import": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "HL7 Bulk Data Access NDJSON Import ($import — synchronous OperationOutcome or Prefer: respond-async 202 job)",
				"operationId": "systemBulkImport",
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing imported FHIR resources"},
					"202": map[string]any{"description": "Async import job accepted (Content-Location polling URL)"},
				},
			},
		},
		"/$import-poll/{jobId}": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Poll Bulk Data Import Job Status & Manifest",
				"operationId": "pollBulkImportJob",
				"parameters": []map[string]any{
					{"name": "jobId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "BulkImportManifest JSON"},
				},
			},
			"delete": map[string]any{
				"tags":        []string{"Bulk Data ($export)"},
				"summary":     "Cancel / Delete Bulk Data Import Job",
				"operationId": "cancelBulkImportJob",
				"parameters": []map[string]any{
					{"name": "jobId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"202": map[string]any{"description": "Import job deleted"},
				},
			},
		},
		"/Patient/{id}/$purge": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Purge a Patient and all clinical resources in their Patient compartment ($purge)",
				"operationId": "patientPurge",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "expunge", "in": "query", "required": false, "description": "Physically remove resources, history, and indexes when true", "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing purged compartment resources"},
					"404": map[string]any{"description": "Patient not found"},
				},
			},
		},
		"/$expunge": map[string]any{
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Physically expunge soft-deleted resources and/or historical versions across the tenant ($expunge)",
				"operationId": "systemExpunge",
				"parameters": []map[string]any{
					{"name": "expungeDeletedResources", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
					{"name": "expungePreviousVersions", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
					{"name": "expungeEverything", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing expunged records"},
				},
			},
		},
		"/$reindex": map[string]any{
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Rebuild spidx_* covering search indexes across all active tenant resources ($reindex)",
				"operationId": "systemReindex",
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing reindexed resources"},
				},
			},
		},
		"/PlanDefinition/$apply": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "Apply a clinical PlanDefinition protocol to a Patient and synthesize a CarePlan ($apply)",
				"operationId": "planDefinitionApplyGet",
				"parameters": []map[string]any{
					{"name": "planDefinition", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "encounter", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "practitioner", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "organization", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Personalized FHIR R4 CarePlan (or Bundle)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "Apply a clinical PlanDefinition protocol to a Patient via POST Parameters ($apply)",
				"operationId": "planDefinitionApplyPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Personalized FHIR R4 CarePlan (or Bundle)"},
				},
			},
		},
		"/PlanDefinition/{id}/$apply": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "Apply PlanDefinition/{id} to a Patient and synthesize a CarePlan ($apply)",
				"operationId": "planDefinitionApplyByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Personalized FHIR R4 CarePlan (or Bundle)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "Apply PlanDefinition/{id} to a Patient ($apply, POST Parameters)",
				"operationId": "planDefinitionApplyByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Personalized FHIR R4 CarePlan (or Bundle)"},
				},
			},
		},
		"/ActivityDefinition/$apply": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "Apply a clinical ActivityDefinition to a Patient and synthesize a ServiceRequest or MedicationRequest ($apply)",
				"operationId": "activityDefinitionApplyGet",
				"parameters": []map[string]any{
					{"name": "activityDefinition", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Synthesized FHIR R4 ServiceRequest or MedicationRequest"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "Apply a clinical ActivityDefinition to a Patient ($apply, POST Parameters)",
				"operationId": "activityDefinitionApplyPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Synthesized FHIR R4 ServiceRequest or MedicationRequest"},
				},
			},
		},
		"/ActivityDefinition/{id}/$apply": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "Apply ActivityDefinition/{id} to a Patient ($apply)",
				"operationId": "activityDefinitionApplyByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Synthesized FHIR R4 ServiceRequest or MedicationRequest"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "Apply ActivityDefinition/{id} to a Patient ($apply, POST Parameters)",
				"operationId": "activityDefinitionApplyByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Synthesized FHIR R4 ServiceRequest or MedicationRequest"},
				},
			},
		},
		"/$diff": map[string]any{
			"post": map[string]any{
				"tags":        []string{"System Operations"},
				"summary":     "Compute structural FHIR Parameters diff between two inline FHIR resources ($diff)",
				"operationId": "systemDiff",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters patch document"},
				},
			},
		},
		"/AuditEvent/$verify-integrity": map[string]any{
			"get": map[string]any{
				"tags":        []string{"AuditEvent"},
				"summary":     "Verify HIPAA 45 CFR §164.312(b) / ONC §170.315(d)(2) SHA-256 tamper-evident AuditEvent hash chain ($verify-integrity)",
				"operationId": "auditEventVerifyIntegrityGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing SHA-256 hash chain verification status and head digest"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"AuditEvent"},
				"summary":     "Verify HIPAA 45 CFR §164.312(b) / ONC §170.315(d)(2) SHA-256 tamper-evident AuditEvent hash chain ($verify-integrity, POST)",
				"operationId": "auditEventVerifyIntegrityPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters containing SHA-256 hash chain verification status and head digest"},
				},
			},
		},
		"/cds-services/{serviceId}/$dsi-attributes": map[string]any{
			"get": map[string]any{
				"tags":        []string{"CDS Hooks"},
				"summary":     "Retrieve ONC HTI-1 45 CFR §170.315(b)(11) Decision Support Intervention (DSI) source attributes",
				"operationId": "cdsServiceDSIAttributesGet",
				"parameters": []map[string]any{
					{"name": "serviceId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "ONC HTI-1 (b)(11) DSI source attribute metadata"},
					"401": map[string]any{"description": "Missing or invalid CDS Hooks 2.0 Client Bearer JWS"},
				},
			},
		},
		"/cds-services/{serviceId}/feedback": map[string]any{
			"post": map[string]any{
				"tags":        []string{"CDS Hooks"},
				"summary":     "Record HL7 CDS Hooks v2.0 & ONC HTI-1 §170.315(b)(11) clinician acceptance or override reason feedback",
				"operationId": "cdsServiceFeedbackPost",
				"parameters": []map[string]any{
					{"name": "serviceId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Feedback recorded confirmation"},
					"401": map[string]any{"description": "Missing or invalid CDS Hooks 2.0 Client Bearer JWS"},
				},
			},
		},
		"/TestScript/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"TestScript"},
				"summary":     "Execute a stored HL7 FHIR R4 TestScript by id or url ($evaluate) and return a TestReport",
				"operationId": "testScriptEvaluateGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport detailing setup, test, and teardown results"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"TestScript"},
				"summary":     "Execute an inline HL7 FHIR R4 TestScript or Parameters payload ($evaluate) and return a TestReport",
				"operationId": "testScriptEvaluatePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport detailing setup, test, and teardown results"},
				},
			},
		},
		"/TestScript/{id}/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"TestScript"},
				"summary":     "Execute stored TestScript/{id} ($evaluate) and return an HL7 FHIR R4 TestReport",
				"operationId": "testScriptEvaluateByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport detailing setup, test, and teardown results"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"TestScript"},
				"summary":     "Execute stored TestScript/{id} ($evaluate, POST) and return an HL7 FHIR R4 TestReport",
				"operationId": "testScriptEvaluateByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "HL7 FHIR R4 TestReport detailing setup, test, and teardown results"},
				},
			},
		},
		"/Patient/$match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Master Patient Index (MPI) probabilistic & deterministic patient matching ($match)",
				"operationId": "patientMatch",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) with match-grade and score"},
					"400": map[string]any{"description": "Invalid Parameters input"},
				},
			},
		},
		"/Patient/$member-match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Da Vinci HRex $member-match operation matching MemberPatient, CoverageToMatch, optional CoverageToLink, and optional Consent",
				"operationId": "patientMemberMatch",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing matched MemberIdentifier, Patient reference, and optional persisted CoverageToLink / Consent references"},
					"400": map[string]any{"description": "Invalid Parameters cardinality or malformed resource structure"},
					"422": map[string]any{"description": "Zero matches, multiple ambiguous member matches, or inactive/denied/expired HRex Consent"},
				},
			},
		},
		"/Patient/{id}/$summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Generate HL7 International Patient Summary (IPS) document Bundle ($summary, LOINC 60591-5)",
				"operationId": "patientSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: document) starting with IPS Composition"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Generate HL7 International Patient Summary (IPS) document Bundle ($summary, POST)",
				"operationId": "patientSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: document) starting with IPS Composition"},
				},
			},
		},
		"/DocumentReference/$docref": map[string]any{
			"get": map[string]any{
				"tags":        []string{"DocumentReference"},
				"summary":     "US Core / Argonaut Clinical Notes $docref operation returning matching DocumentReferences and optional on-demand IPS summary",
				"operationId": "documentReferenceDocrefGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "type", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "on-demand", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
					{"name": "_count", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of DocumentReference resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"DocumentReference"},
				"summary":     "US Core / Argonaut Clinical Notes $docref operation (POST Parameters)",
				"operationId": "documentReferenceDocrefPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of DocumentReference resources"},
				},
			},
		},
		"/Composition/{id}/$document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition"},
				"summary":     "Generate FHIR R4 clinical document Bundle ($document) from a Composition and its referenced resources",
				"operationId": "compositionDocumentGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "persist", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: document) starting with Composition"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition"},
				"summary":     "Generate FHIR R4 clinical document Bundle ($document, POST)",
				"operationId": "compositionDocumentPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: document) starting with Composition"},
				},
			},
		},
		"/Questionnaire/$populate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci SDC / DTR Questionnaire/$populate pre-populating a QuestionnaireResponse from patient context",
				"operationId": "questionnairePopulateGet",
				"parameters": []map[string]any{
					{"name": "identifier", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Pre-populated FHIR R4 QuestionnaireResponse"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci SDC / DTR Questionnaire/$populate (POST Parameters)",
				"operationId": "questionnairePopulatePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Pre-populated FHIR R4 QuestionnaireResponse"},
				},
			},
		},
		"/Questionnaire/{id}/$populate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci SDC / DTR Questionnaire/{id}/$populate",
				"operationId": "questionnairePopulateByIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Pre-populated FHIR R4 QuestionnaireResponse"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci SDC / DTR Questionnaire/{id}/$populate (POST Parameters)",
				"operationId": "questionnairePopulateByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Pre-populated FHIR R4 QuestionnaireResponse"},
				},
			},
		},
		"/QuestionnaireResponse/$extract": map[string]any{
			"post": map[string]any{
				"tags":        []string{"QuestionnaireResponse"},
				"summary":     "HL7 SDC QuestionnaireResponse/$extract converting coded answers into FHIR Observation / Condition / Provenance transaction Bundle",
				"operationId": "questionnaireResponseExtractPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Extracted FHIR R4 Bundle (type: transaction)"},
				},
			},
		},
		"/QuestionnaireResponse/{id}/$extract": map[string]any{
			"post": map[string]any{
				"tags":        []string{"QuestionnaireResponse"},
				"summary":     "HL7 SDC QuestionnaireResponse/{id}/$extract",
				"operationId": "questionnaireResponseExtractByIdPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Extracted FHIR R4 Bundle (type: transaction)"},
				},
			},
		},
		"/Claim/$submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim"},
				"summary":     "HL7 Da Vinci PAS / FHIR R4 Claim/$submit real-time claim & prior authorization adjudication",
				"operationId": "claimSubmit",
				"responses": map[string]any{
					"200": map[string]any{"description": "Adjudicated FHIR R4 ClaimResponse resource"},
					"400": map[string]any{"description": "Validation error OperationOutcome"},
				},
			},
		},
		"/Patient/$bulk-member-match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Da Vinci PDex v2.0.0 Patient/$bulk-member-match multi-member cohort matching and Group persistence",
				"operationId": "patientBulkMemberMatch",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing MatchedMembers Group reference, MatchedGroup, and NonMatchedMembers"},
				},
			},
		},
		"/Group/{id}/$davinci-data-export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "HL7 Da Vinci PDex v2.0.0 Group/{id}/$davinci-data-export payer-to-payer clinical cohort Bundle export",
				"operationId": "groupDaVinciDataExportGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) of US Core clinical resources for matched Group members"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "HL7 Da Vinci PDex v2.0.0 Group/{id}/$davinci-data-export (POST)",
				"operationId": "groupDaVinciDataExportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) of US Core clinical resources for matched Group members"},
				},
			},
		},
		"/Encounter/$admit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 FHIR R4 Encounter/$admit inpatient admission workflow",
				"operationId": "encounterAdmit",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted active inpatient Encounter resource"},
				},
			},
		},
		"/Encounter/{id}/$transfer": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 FHIR R4 Encounter/{id}/$transfer inpatient bed/location transfer workflow",
				"operationId": "encounterTransfer",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated Encounter resource with location transfer history"},
				},
			},
		},
		"/Encounter/{id}/$discharge": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 FHIR R4 Encounter/{id}/$discharge inpatient discharge & LOINC 18842-5 Discharge Summary Composition synthesis",
				"operationId": "encounterDischarge",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing finished Encounter and LOINC 18842-5 Discharge Summary Composition"},
				},
			},
		},
		"/MedicationRequest/{id}/$dispense": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MedicationRequest"},
				"summary":     "Fulfill a MedicationRequest by synthesizing and persisting a US Core MedicationDispense ($dispense)",
				"operationId": "medicationRequestDispense",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted US Core MedicationDispense resource"},
				},
			},
		},
	})
}
