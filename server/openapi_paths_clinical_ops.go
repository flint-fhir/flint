package server

func addOpenAPIClinicalOpsPaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/Patient/{id}/$everything": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Assemble full Patient compartment longitudinal Bundle ($everything)",
				"operationId": "patientEverything",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "description": "Comma-separated resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters (e.g. Observation?category=vital-signs)", "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Patient and compartment resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "Assemble full Patient compartment longitudinal Bundle ($everything, POST Parameters)",
				"operationId": "patientEverythingPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Patient and compartment resources"},
				},
			},
		},
		"/Encounter/{id}/$everything": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "Assemble full Encounter compartment Bundle ($everything)",
				"operationId": "encounterEverything",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "description": "Comma-separated resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters (e.g. Observation?category=vital-signs)", "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Encounter, clinical resources, and referenced participants/locations"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "Assemble full Encounter compartment Bundle ($everything, POST Parameters)",
				"operationId": "encounterEverythingPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Encounter, clinical resources, and referenced participants/locations"},
				},
			},
		},
		"/Group/{id}/$everything": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Assemble full Group cohort longitudinal Bundle across all active Patient members ($everything)",
				"operationId": "groupEverything",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "description": "Comma-separated resource types", "schema": map[string]any{"type": "string"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 timestamp lower bound", "schema": map[string]any{"type": "string"}},
					{"name": "_until", "in": "query", "description": "ISO-8601 timestamp upper bound", "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "description": "Clinical care-date lower bound (FHIR R4 $everything start)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "description": "Clinical care-date upper bound (FHIR R4 $everything end)", "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated FHIR elements or ResourceType.element tokens to project", "schema": map[string]any{"type": "string"}},
					{"name": "_typeFilter", "in": "query", "description": "Comma-separated FHIR search criteria filters", "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Group, active cohort Patients, and compartment resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Assemble full Group cohort longitudinal Bundle ($everything, POST Parameters)",
				"operationId": "groupEverythingPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) containing Group, active cohort Patients, and compartment resources"},
				},
			},
		},
		"/AuditEvent": map[string]any{
			"get": map[string]any{
				"tags":        []string{"AuditEvent"},
				"summary":     "Search HIPAA / ONC Security AuditEvent Records",
				"operationId": "searchAuditEvents",
				"parameters": []map[string]any{
					{"name": "action", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "subtype", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "outcome", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "agent", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "entity-type", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "entity-id", "in": "query", "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle of FHIR AuditEvent resources"},
				},
			},
		},
		"/AuditEvent/_search": map[string]any{
			"post": map[string]any{
				"tags":        []string{"AuditEvent"},
				"summary":     "Search HIPAA / ONC Security AuditEvent Records (POST _search)",
				"operationId": "postSearchAuditEvents",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle of FHIR AuditEvent resources"},
				},
			},
		},
		"/AuditEvent/{id}": map[string]any{
			"get": map[string]any{
				"tags":        []string{"AuditEvent"},
				"summary":     "Read a single HIPAA / ONC AuditEvent by ID",
				"operationId": "readAuditEvent",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR AuditEvent resource"},
				},
			},
		},
		"/$versions": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 Terminology Service Versions ($versions)",
				"operationId": "terminologyVersionsGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters listing supported FHIR terminology versions"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 Terminology Service Versions ($versions)",
				"operationId": "terminologyVersionsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters listing supported FHIR terminology versions"},
				},
			},
		},
		"/$closure": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "FHIR R4 Terminology Subsumption Closure Table Maintenance ($closure)",
				"operationId": "conceptMapClosure",
				"responses": map[string]any{
					"200": map[string]any{"description": "ConceptMap containing incremental or resynchronized subsumption relations"},
				},
			},
		},
		"/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ClinicalReasoning"},
				"summary":     "HL7 Clinical Reasoning $data-requirements operation returning a module-definition Library",
				"operationId": "dataRequirementsGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 Library (type: module-definition) with dataRequirement entries"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ClinicalReasoning"},
				"summary":     "HL7 Clinical Reasoning $data-requirements operation (POST Parameters)",
				"operationId": "dataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 Library (type: module-definition) with dataRequirement entries"},
				},
			},
		},
		"/$fhirpath": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ClinicalReasoning"},
				"summary":     "Evaluate a FHIRPath R4 expression against a FHIR resource ($fhirpath)",
				"operationId": "fhirpathEvalGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing evaluated FHIRPath results"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ClinicalReasoning"},
				"summary":     "Evaluate a FHIRPath R4 expression against an inline or stored FHIR resource ($fhirpath)",
				"operationId": "fhirpathEvalPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing evaluated FHIRPath results"},
				},
			},
		},
		"/Subscription/{id}/$events": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "HL7 Subscriptions R5 Backport Subscription/{id}/$events notification replay",
				"operationId": "subscriptionEventsGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "eventsSinceNumber", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					{"name": "eventsUntilNumber", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					{"name": "content", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"empty", "id-only", "full-resource"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: history) starting with SubscriptionStatus Parameters (event-notification)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Subscription"},
				"summary":     "HL7 Subscriptions R5 Backport Subscription/{id}/$events notification replay (POST Parameters)",
				"operationId": "subscriptionEventsPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: history) starting with SubscriptionStatus Parameters (event-notification)"},
				},
			},
		},
		"/Measure/$collect-data": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "HL7 Da Vinci DEQM / Clinical Reasoning Measure/$collect-data operation",
				"operationId": "measureCollectDataGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing data-collection MeasureReport and clinical resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "HL7 Da Vinci DEQM / Clinical Reasoning Measure/$collect-data operation (POST Parameters)",
				"operationId": "measureCollectDataPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing data-collection MeasureReport and clinical resources"},
				},
			},
		},
		"/Measure/$submit-data": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "HL7 Da Vinci DEQM / Clinical Reasoning Measure/$submit-data operation persisting MeasureReport and clinical resources",
				"operationId": "measureSubmitDataPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: transaction-response)"},
				},
			},
		},
		"/Group/{id}/$add": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Atomically add member references to Group/{id} cohort ($add)",
				"operationId": "groupAddPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated FHIR R4 Group resource"},
				},
			},
		},
		"/Group/{id}/$remove": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Atomically remove member references from Group/{id} cohort ($remove)",
				"operationId": "groupRemovePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated FHIR R4 Group resource"},
				},
			},
		},
		"/Observation/$lastn": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "HL7 FHIR R4 / US Core Observation/$lastn operation returning the most recent N observations per distinct code",
				"operationId": "observationLastNGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "category", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "max", "in": "query", "required": false, "description": "Maximum observations per distinct code (default 1)", "schema": map[string]any{"type": "integer"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of latest N Observations per distinct code"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "HL7 FHIR R4 / US Core Observation/$lastn operation (POST Parameters)",
				"operationId": "observationLastNPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of latest N Observations per distinct code"},
				},
			},
		},
		"/Observation/$stats": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "HL7 FHIR R4 Observation/$stats operation computing clinical summary statistics (average, max, min, count, median, std-dev, sum, variance)",
				"operationId": "observationStatsGet",
				"parameters": []map[string]any{
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "statistic", "in": "query", "required": true, "description": "One or more statistic codes (average, max, min, count, totalcount, median, std-dev, sum, variance)", "schema": map[string]any{"type": "string"}},
					{"name": "duration", "in": "query", "required": false, "schema": map[string]any{"type": "number"}},
					{"name": "start", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
					{"name": "end", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing synthesized statistic Observation resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "HL7 FHIR R4 Observation/$stats operation (POST Parameters)",
				"operationId": "observationStatsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing synthesized statistic Observation resources"},
				},
			},
		},
		"/Patient/$merge": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "FHIR R4 Master Patient Index survivorship & clinical compartment re-linking (Patient/$merge)",
				"operationId": "patientMergePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing outcome OperationOutcome, surviving Patient result, and completed merge Task"},
					"422": map[string]any{"description": "Invalid or identical source/target patients"},
				},
			},
		},
		"/Appointment/$find": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Appointment"},
				"summary":     "HL7 FHIR R4 / Argonaut Scheduling Appointment/$find searching free Slots and synthesizing proposed Appointments",
				"operationId": "appointmentFindGet",
				"parameters": []map[string]any{
					{"name": "start", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date-time"}},
					{"name": "end", "in": "query", "required": false, "schema": map[string]any{"type": "string", "format": "date-time"}},
					{"name": "specialty", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "visit-type", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "practitioner", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "location", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of proposed Appointments and free Slots"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Appointment"},
				"summary":     "HL7 FHIR R4 / Argonaut Scheduling Appointment/$find (POST Parameters)",
				"operationId": "appointmentFindPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of proposed Appointments and free Slots"},
				},
			},
		},
		"/Appointment/$hold": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Appointment"},
				"summary":     "HL7 FHIR R4 / Argonaut Scheduling Appointment/$hold tentatively reserving Slot(s) (status: pending / busy-tentative)",
				"operationId": "appointmentHoldPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle containing pending Appointment and OperationOutcome"},
					"422": map[string]any{"description": "Slot conflict (busy)"},
				},
			},
		},
		"/Appointment/$book": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Appointment"},
				"summary":     "HL7 FHIR R4 / Argonaut Scheduling Appointment/$book atomically booking Slot(s) (status: booked / busy)",
				"operationId": "appointmentBookPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle containing booked Appointment and OperationOutcome"},
					"422": map[string]any{"description": "Slot conflict (busy)"},
				},
			},
		},
		"/CapabilityStatement/$subset": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "HL7 FHIR R4 CapabilityStatement/$subset returning a pruned CapabilityStatement for requested resource types",
				"operationId": "capabilityStatementSubsetGet",
				"parameters": []map[string]any{
					{"name": "resource", "in": "query", "required": false, "description": "Comma-separated or repeated FHIR resource type names", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Subsetted FHIR R4 CapabilityStatement"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "HL7 FHIR R4 CapabilityStatement/$subset (POST Parameters)",
				"operationId": "capabilityStatementSubsetPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Subsetted FHIR R4 CapabilityStatement"},
				},
			},
		},
		"/CapabilityStatement/$implements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "HL7 FHIR R4 CapabilityStatement/$implements conformance test verifying server satisfaction of a client/IG CapabilityStatement",
				"operationId": "capabilityStatementImplementsGet",
				"parameters": []map[string]any{
					{"name": "canonical", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing result (boolean) and issues (OperationOutcome)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "HL7 FHIR R4 CapabilityStatement/$implements conformance test (POST Parameters or CapabilityStatement)",
				"operationId": "capabilityStatementImplementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing result (boolean) and issues (OperationOutcome)"},
				},
			},
		},
		"/StructureDefinition/$snapshot": map[string]any{
			"get": map[string]any{
				"tags":        []string{"StructureDefinition"},
				"summary":     "HL7 FHIR R4 StructureDefinition/$snapshot generating a complete snapshot.element table from Protobuf descriptors and differential rules",
				"operationId": "structureDefinitionSnapshotGet",
				"parameters": []map[string]any{
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "StructureDefinition with populated snapshot.element"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"StructureDefinition"},
				"summary":     "HL7 FHIR R4 StructureDefinition/$snapshot (POST StructureDefinition or Parameters)",
				"operationId": "structureDefinitionSnapshotPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "StructureDefinition with populated snapshot.element"},
				},
			},
		},
		"/$process-message": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MessageHeader"},
				"summary":     "HL7 FHIR R4 Messaging Framework $process-message ingesting a message Bundle (MessageHeader + focus resources) and returning an acknowledgment Bundle",
				"operationId": "processMessagePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Acknowledgment Bundle (type: message) with response MessageHeader (code: ok)"},
					"202": map[string]any{"description": "Async message accepted"},
				},
			},
		},
		"/MessageHeader/$process-message": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MessageHeader"},
				"summary":     "HL7 FHIR R4 MessageHeader/$process-message operation",
				"operationId": "messageHeaderProcessMessagePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Acknowledgment Bundle (type: message) with response MessageHeader (code: ok)"},
					"202": map[string]any{"description": "Async message accepted"},
				},
			},
		},
		"/StructureMap/$transform": map[string]any{
			"post": map[string]any{
				"tags":        []string{"StructureMap"},
				"summary":     "HL7 FHIR R4 StructureMap/$transform executing declarative StructureMap group/rule transformations on a source FHIR resource",
				"operationId": "structureMapTransformPost",
				"parameters": []map[string]any{
					{"name": "source", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Transformed target FHIR R4 resource"},
				},
			},
		},
		"/NamingSystem/$preferred-id": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 NamingSystem/$preferred-id translating between uri, oid, uuid, and v2csmnemonic identifier representations",
				"operationId": "namingSystemPreferredIdGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "type", "in": "query", "required": true, "schema": map[string]any{"type": "string", "enum": []string{"oid", "uri", "uuid", "v2csmnemonic"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing resolved preferred identifier string"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 NamingSystem/$preferred-id (POST Parameters)",
				"operationId": "namingSystemPreferredIdPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing resolved preferred identifier string"},
				},
			},
		},
		"/Claim/$inquire": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Claim"},
				"summary":     "HL7 Da Vinci PAS Claim/$inquire querying Prior Authorization adjudication status",
				"operationId": "claimInquireGet",
				"parameters": []map[string]any{
					{"name": "claim", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "preAuthRef", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) containing adjudicated ClaimResponse and Claim"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Claim"},
				"summary":     "HL7 Da Vinci PAS Claim/$inquire (POST Parameters, Bundle, or Claim)",
				"operationId": "claimInquirePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) containing adjudicated ClaimResponse and Claim"},
				},
			},
		},
		"/Questionnaire/$package": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci DTR Questionnaire/$package bundling Questionnaire, Library, and ValueSet dependencies",
				"operationId": "questionnairePackageGet",
				"parameters": []map[string]any{
					{"name": "questionnaire", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) containing Questionnaire, Library, and ValueSet resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 Da Vinci DTR Questionnaire/$package (POST Parameters or Questionnaire)",
				"operationId": "questionnairePackagePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) containing Questionnaire, Library, and ValueSet resources"},
				},
			},
		},
		"/CodeSystem/$find-matches": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 CodeSystem/$find-matches property-based concept matching",
				"operationId": "codeSystemFindMatchesGet",
				"parameters": []map[string]any{
					{"name": "system", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "property", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "exact", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing matching Coding entries"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Terminology"},
				"summary":     "HL7 FHIR R4 CodeSystem/$find-matches (POST Parameters)",
				"operationId": "codeSystemFindMatchesPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing matching Coding entries"},
				},
			},
		},
		"/$convert": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Discovery & Docs"},
				"summary":     "HL7 FHIR R4 Resource/$convert canonicalizing or converting between FHIR R4 JSON and google.fhir.r4.core ProtoJSON",
				"operationId": "resourceConvertPost",
				"parameters": []map[string]any{
					{"name": "format", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"fhir+json", "proto+json"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Converted FHIR R4 resource"},
				},
			},
		},
		"/List/$find": map[string]any{
			"get": map[string]any{
				"tags":        []string{"List"},
				"summary":     "HL7 FHIR R4 List/$find retrieving or synthesizing functional clinical lists (current-medications, current-problems, current-allergies, current-immunizations)",
				"operationId": "listFindGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "name", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 List resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"List"},
				"summary":     "HL7 FHIR R4 List/$find (POST Parameters)",
				"operationId": "listFindPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 List resource"},
				},
			},
		},
		"/ChargeItem/$apply": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ChargeItem"},
				"summary":     "HL7 FHIR R4 ChargeItem/$apply evaluating ChargeItemDefinition priceComponent rules to compute priceOverride",
				"operationId": "chargeItemApplyPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Priced FHIR R4 ChargeItem resource"},
				},
			},
		},
		"/CoverageEligibilityRequest/$submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"CoverageEligibilityRequest"},
				"summary":     "HL7 FHIR R4 / Da Vinci Real-Time Eligibility Check evaluating patient Coverage and returning an adjudicated CoverageEligibilityResponse",
				"operationId": "coverageEligibilitySubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Adjudicated FHIR R4 CoverageEligibilityResponse resource"},
				},
			},
		},
		"/ActivityDefinition/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "HL7 FHIR R4 ActivityDefinition/$data-requirements returning a module-definition Library of required clinical resources, ValueSets, and Libraries",
				"operationId": "activityDefinitionDataRequirementsGet",
				"parameters": []map[string]any{
					{"name": "target", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ActivityDefinition"},
				"summary":     "HL7 FHIR R4 ActivityDefinition/$data-requirements (POST Parameters or ActivityDefinition)",
				"operationId": "activityDefinitionDataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
		},
		"/Library/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Library"},
				"summary":     "HL7 FHIR R4 Library/$data-requirements returning a module-definition Library of required clinical resources, ValueSets, and Libraries",
				"operationId": "libraryDataRequirementsGet",
				"parameters": []map[string]any{
					{"name": "target", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Library"},
				"summary":     "HL7 FHIR R4 Library/$data-requirements (POST Parameters or Library)",
				"operationId": "libraryDataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
		},
		"/Measure/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "HL7 FHIR R4 Measure/$data-requirements returning a module-definition Library of required clinical resources, ValueSets, and Libraries",
				"operationId": "measureDataRequirementsGet",
				"parameters": []map[string]any{
					{"name": "target", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "HL7 FHIR R4 Measure/$data-requirements (POST Parameters or Measure)",
				"operationId": "measureDataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
		},
		"/PlanDefinition/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "HL7 FHIR R4 PlanDefinition/$data-requirements returning a module-definition Library of required clinical resources, ValueSets, and Libraries",
				"operationId": "planDefinitionDataRequirementsGet",
				"parameters": []map[string]any{
					{"name": "target", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "HL7 FHIR R4 PlanDefinition/$data-requirements (POST Parameters or PlanDefinition)",
				"operationId": "planDefinitionDataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
		},
		"/ConceptMap/$closure": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ConceptMap", "Terminology Services"},
				"summary":     "HL7 FHIR R4 ConceptMap/$closure maintaining transitive subsumption closure tables across SNOMED CT / ICD-10-CM concepts",
				"operationId": "conceptMapClosurePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 ConceptMap containing transitive subsumption equivalences"},
				},
			},
		},
		"/Questionnaire/$data-requirements": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 FHIR R4 Questionnaire/$data-requirements analyzing Questionnaire items, answerValueSet bindings, and cqf-library extensions into a module-definition Library",
				"operationId": "questionnaireDataRequirementsGet",
				"parameters": []map[string]any{
					{"name": "target", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "url", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Questionnaire"},
				"summary":     "HL7 FHIR R4 Questionnaire/$data-requirements (POST Parameters or Questionnaire)",
				"operationId": "questionnaireDataRequirementsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR R4 module-definition Library resource"},
				},
			},
		},
		"/GraphDefinition/$graph": map[string]any{
			"get": map[string]any{
				"tags":        []string{"GraphDefinition"},
				"summary":     "HL7 FHIR R4 GraphDefinition/$graph assembling a connected clinical resource Bundle from a start resource reference",
				"operationId": "graphDefinitionGraphGet",
				"parameters": []map[string]any{
					{"name": "graph", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing the start resource and all GraphDefinition-linked resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"GraphDefinition"},
				"summary":     "HL7 FHIR R4 GraphDefinition/$graph (POST Parameters with start and graph)",
				"operationId": "graphDefinitionGraphPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing the start resource and all GraphDefinition-linked resources"},
				},
			},
		},
		"/$submit-attachment": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "Task", "DocumentReference"},
				"summary":     "HL7 Da Vinci CDex $submit-attachment persisting clinical attachments for a Claim or PreAuthorization and completing matching CDex Tasks",
				"operationId": "cdexSubmitAttachmentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome confirming persisted clinical attachments"},
				},
			},
		},
		"/Task/$submit-attachment": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task", "DocumentReference"},
				"summary":     "HL7 Da Vinci CDex Task/$submit-attachment operation",
				"operationId": "taskSubmitAttachmentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome confirming persisted clinical attachments and Task completion"},
				},
			},
		},
		"/Library/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Library"},
				"summary":     "HL7 FHIR R4 / CPG Library/$evaluate evaluating clinical logic, FHIRPath expressions, and dataRequirements against a subject Patient",
				"operationId": "libraryEvaluateGet",
				"parameters": []map[string]any{
					{"name": "library", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "expression", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing evaluated expression values and matching clinical resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Library"},
				"summary":     "HL7 FHIR R4 / CPG Library/$evaluate (POST Parameters or Library)",
				"operationId": "libraryEvaluatePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing evaluated expression values and matching clinical resources"},
				},
			},
		},
		"/Encounter/$everything": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 FHIR R4 Encounter/$everything assembling all clinical resources in an Encounter compartment",
				"operationId": "encounterEverythingTypeGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_type", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Encounter and compartment resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 FHIR R4 Encounter/$everything (POST Parameters)",
				"operationId": "encounterEverythingTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Encounter and compartment resources"},
				},
			},
		},
	})
}
