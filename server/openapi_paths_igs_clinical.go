package server

func addOpenAPIIGClinicalPaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/Patient/{id}/$adi-record": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Consent", "Observation", "Composition"},
				"summary":     "Record a patient-authored Advance Directive (HL7 PACIO ADI v1.0.0 Consent, Care Experience Preference Observation, and Composition)",
				"operationId": "patientADIRecordPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing PADI-Consent, Care Experience Preference Observation (LOINC 75773-2), and PADI-PACComposition (LOINC 42348-3)"},
				},
			},
		},
		"/Composition/$adi-document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "Assemble an HL7 PACIO Advance Directive Interoperability (ADI v1.0.0) document Bundle (LOINC 42348-3)",
				"operationId": "compositionADIDocumentGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (PADI-AdvanceDirectiveBundle)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "Assemble an HL7 PACIO Advance Directive Interoperability (ADI v1.0.0) document Bundle (POST)",
				"operationId": "compositionADIDocumentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (PADI-AdvanceDirectiveBundle)"},
				},
			},
		},
		"/Patient/{id}/$ra-coding-gaps": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "DetectedIssue"},
				"summary":     "Evaluate CMS-HCC V28 suspect and historic coding gaps for Patient/{id} (HL7 Da Vinci Risk Adjustment v2.0.0)",
				"operationId": "patientRACodingGapsGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle (ra-bundle) containing ra-measurereport and DetectedIssue"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "DetectedIssue"},
				"summary":     "Evaluate CMS-HCC V28 suspect and historic coding gaps for Patient/{id} (POST)",
				"operationId": "patientRACodingGapsPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle (ra-bundle) containing ra-measurereport and DetectedIssue"},
				},
			},
		},
		"/MeasureReport/{id}/$ra-remediate": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MeasureReport", "Condition"},
				"summary":     "Remediate (confirm or refute) a Da Vinci Risk Adjustment HCC coding gap on MeasureReport/{id}",
				"operationId": "measureReportRARemediatePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing remediationStatus, confirmedCondition, and updated MeasureReport"},
				},
			},
		},
		"/Composition/$eicr-document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Electronic Initial Case Report (eICR v2.1.1, LOINC 55751-2) document Bundle",
				"operationId": "compositionEICRDocumentGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (eicr-document-bundle)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Electronic Initial Case Report (eICR v2.1.1) document Bundle (POST)",
				"operationId": "compositionEICRDocumentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (eicr-document-bundle)"},
				},
			},
		},
		"/Communication/$rr-process": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Communication", "DetectedIssue"},
				"summary":     "Process an HL7 Public Health Reportability Response (RR, LOINC 88085-6) and persist rr-communication & DetectedIssue",
				"operationId": "communicationRRProcessPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing reportabilityStatus, rr-communication, and DetectedIssue"},
				},
			},
		},
		"/Patient/{id}/$pdex-WriteData": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Provenance"},
				"summary":     "Ingest payer-to-payer clinical/administrative data for Patient/{id} with US Core / Da Vinci PDex Provenance lineage",
				"operationId": "patientPDexWriteDataPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing persistedCount, pdex-provenance, and OperationOutcome"},
				},
			},
		},
		"/MedicationKnowledge/$formulary-alternatives": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Evaluate preferred lower-tier therapeutic formulary alternatives (HL7 Da Vinci US Drug Formulary v2.0.1)",
				"operationId": "medicationKnowledgeFormularyAlternativesGet",
				"parameters": []map[string]any{
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of preferred tier-1 usdf-FormularyDrug MedicationKnowledge resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Evaluate preferred lower-tier therapeutic formulary alternatives (POST)",
				"operationId": "medicationKnowledgeFormularyAlternativesPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of preferred tier-1 usdf-FormularyDrug MedicationKnowledge resources"},
				},
			},
		},
		"/Patient/{id}/$record-occupation": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Observation"},
				"summary":     "Record structured NIOSH/CDC Occupational Data for Health (ODH v1.3.0) PastOrPresentJob, EmploymentStatus, and CombatZonePeriod Observations",
				"operationId": "patientRecordOccupationPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing jobObservation (LOINC 11341-5), employmentStatus (LOINC 74165-2), and militaryService (LOINC 87511-2)"},
				},
			},
		},
		"/Patient/{id}/$odh-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Observation"},
				"summary":     "Assemble an HL7 Occupational Data for Health (ODH v1.3.0) and Military Service History summary Bundle for Patient/{id}",
				"operationId": "patientODHSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of ODH Observations (LOINC 11341-5, 74165-2, 87511-2)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Observation"},
				"summary":     "Assemble an HL7 Occupational Data for Health (ODH v1.3.0) and Military Service History summary Bundle (POST)",
				"operationId": "patientODHSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of ODH Observations (LOINC 11341-5, 74165-2, 87511-2)"},
				},
			},
		},
		"/Patient/{id}/$cancer-registry-report": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Composition", "Condition", "Bundle"},
				"summary":     "Assemble an HL7 Central Cancer Registry Reporting (CCRR v1.0.0, LOINC 72134-0) document Bundle for Patient/{id}",
				"operationId": "patientCancerRegistryReportGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (ccrr-content-bundle)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Composition", "Condition", "Bundle"},
				"summary":     "Assemble an HL7 Central Cancer Registry Reporting (CCRR v1.0.0) document Bundle (POST)",
				"operationId": "patientCancerRegistryReportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (ccrr-content-bundle)"},
				},
			},
		},
		"/PlanDefinition/$medmorph-kar": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PlanDefinition", "ValueSet", "Bundle"},
				"summary":     "Retrieve an HL7 MedMorph Knowledge Artifact Repository (KAR v1.0.0) specification Bundle",
				"operationId": "planDefinitionMedMorphKARGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle (us-ph-specification-bundle) containing us-ph-plandefinition and trigger ValueSets"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"PlanDefinition", "ValueSet", "Bundle"},
				"summary":     "Retrieve an HL7 MedMorph Knowledge Artifact Repository (KAR v1.0.0) specification Bundle (POST)",
				"operationId": "planDefinitionMedMorphKARPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle (us-ph-specification-bundle)"},
				},
			},
		},
		"/MeasureReport/$vbpr-performance": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MeasureReport"},
				"summary":     "Generate a Da Vinci Value-Based Performance Report (VBPR v1.0.0 vbp-measurereport)",
				"operationId": "measureReportVBPRPerformanceGet",
				"parameters": []map[string]any{
					{"name": "organization", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted Da Vinci VBPR MeasureReport (vbp-measurereport)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MeasureReport"},
				"summary":     "Generate a Da Vinci Value-Based Performance Report (POST)",
				"operationId": "measureReportVBPRPerformancePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted Da Vinci VBPR MeasureReport (vbp-measurereport)"},
				},
			},
		},
		"/MeasureReport/{id}/$vbpr-attest": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MeasureReport", "Provenance"},
				"summary":     "Record a provider/payer contract attestation on Da Vinci VBPR MeasureReport/{id}",
				"operationId": "measureReportVBPRAttestPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing attestationStatus, vbp-measurereport, and Provenance"},
				},
			},
		},
		"/Patient/{id}/$pacio-cognitive-assess": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "QuestionnaireResponse", "Observation"},
				"summary":     "Record a standardized CMS BIMS Post-Acute Cognitive Status assessment (HL7 PACIO CS v1.0.0)",
				"operationId": "patientPACIOCognitiveAssessPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing cognitiveStatus, pacio-cs-QuestionnaireResponse, and pacio-cs-Observation (LOINC 52491-8)"},
				},
			},
		},
		"/Patient/{id}/$pacio-cognitive-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Observation", "QuestionnaireResponse"},
				"summary":     "Assemble a longitudinal HL7 PACIO Cognitive Status (PACIO CS v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientPACIOCognitiveSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO Cognitive Status Observations and QuestionnaireResponses"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Observation", "QuestionnaireResponse"},
				"summary":     "Assemble a longitudinal HL7 PACIO Cognitive Status summary Bundle (POST)",
				"operationId": "patientPACIOCognitiveSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO Cognitive Status Observations and QuestionnaireResponses"},
				},
			},
		},
		"/Claim/$rtpbc-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "ClaimResponse"},
				"summary":     "Submit a Real-Time Pharmacy Benefit Check (CARIN RTPBC v2.0.0) and receive patient-pay adjudication and formulary alternatives",
				"operationId": "claimRTPBCSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing patientPayAmount, formularyAlternative, and rtpbc-response-claimresponse"},
				},
			},
		},
		"/ClaimResponse/$rtpbc-coverage": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ClaimResponse", "Bundle"},
				"summary":     "Query CARIN Real-Time Pharmacy Benefit Check (CARIN RTPBC v2.0.0) ClaimResponse determinations",
				"operationId": "claimResponseRTPBCCoverageGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of rtpbc-response-claimresponse resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ClaimResponse", "Bundle"},
				"summary":     "Query CARIN Real-Time Pharmacy Benefit Check ClaimResponse determinations (POST)",
				"operationId": "claimResponseRTPBCCoveragePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of rtpbc-response-claimresponse resources"},
				},
			},
		},
		"/Patient/$idi-match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Bundle"},
				"summary":     "Execute NIST SP 800-63-3 IAL2/AAL2 weighted demographic patient matching (HL7 FAST Identity v2.0.0)",
				"operationId": "patientIDIMatchPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of IDI-Patient candidates with search.score"},
				},
			},
		},
		"/Person/{id}/$verify-identity": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Person", "VerificationResult"},
				"summary":     "Verify digital identity credentials for Person/{id} against NIST SP 800-63-3 IAL2 proofing criteria (HL7 FAST Identity v2.0.0)",
				"operationId": "personVerifyIdentityPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing assuranceLevel, Person, and VerificationResult"},
				},
			},
		},
		"/Encounter/{id}/$pacio-timepoint": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter", "ClinicalImpression"},
				"summary":     "Record a Post-Acute Care Re-Assessment Timepoint Encounter and ClinicalImpression (HL7 PACIO RT v1.0.0)",
				"operationId": "encounterPACIOTimepointPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing timepointEncounter and clinicalImpression"},
				},
			},
		},
		"/Encounter/{id}/$pacio-timepoints": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Encounter", "ClinicalImpression", "Bundle"},
				"summary":     "Assemble a searchset Bundle of Post-Acute Re-Assessment Timepoint Encounters and ClinicalImpressions (HL7 PACIO RT v1.0.0)",
				"operationId": "encounterPACIOTimepointsGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO Re-Assessment Timepoints"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Encounter", "ClinicalImpression", "Bundle"},
				"summary":     "Assemble a searchset Bundle of Post-Acute Re-Assessment Timepoint Encounters and ClinicalImpressions (POST)",
				"operationId": "encounterPACIOTimepointsPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO Re-Assessment Timepoints"},
				},
			},
		},
		"/Composition/$vrdr-document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition", "Patient", "Condition", "Observation", "Bundle"},
				"summary":     "Assemble an NCHS Vital Records Death Reporting (VRDR v2.2.0, LOINC 64297-5) death certificate document Bundle",
				"operationId": "compositionVRDRDocumentGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (vrdr-death-certificate-document)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition", "Patient", "Condition", "Observation", "Bundle"},
				"summary":     "Assemble an NCHS Vital Records Death Reporting (VRDR v2.2.0) death certificate document Bundle (POST)",
				"operationId": "compositionVRDRDocumentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (vrdr-death-certificate-document)"},
				},
			},
		},
		"/Bundle/$vrdr-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "MessageHeader", "Condition"},
				"summary":     "Submit a Vital Records Death Record to NCHS/STEVE and receive TRX/MRE coded cause-of-death response (VRDR v2.2.0)",
				"operationId": "bundleVRDRSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Message Bundle (vrdr-cause-of-death-coded-bundle)"},
				},
			},
		},
		"/Task/$cdex-request": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task", "Provenance"},
				"summary":     "Create and fulfill a Da Vinci CDex v2.0.0 Task-based clinical data request (cdex-task-data-request)",
				"operationId": "taskCDexRequestPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted Da Vinci CDex Task (cdex-task-data-request)"},
				},
			},
		},
		"/Task/{id}/$cdex-poll": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Task", "Provenance", "Bundle"},
				"summary":     "Poll a Da Vinci CDex v2.0.0 Task-based data request and retrieve HRex Provenance and fulfilled clinical data",
				"operationId": "taskCDexPollGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing cdex-task-data-request and hrex-provenance"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Task", "Provenance", "Bundle"},
				"summary":     "Poll a Da Vinci CDex v2.0.0 Task-based data request (POST)",
				"operationId": "taskCDexPollPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing cdex-task-data-request and hrex-provenance"},
				},
			},
		},
		"/Patient/{id}/$pacio-pfe-record": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Observation", "Goal"},
				"summary":     "Record an ICF-coded Personal Functioning and Engagement observation and functional Goal (HL7 PACIO PFE v1.0.0)",
				"operationId": "patientPACIOPFERecordPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing pfeObservation and pfeGoal"},
				},
			},
		},
		"/Patient/{id}/$pacio-pfe-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Observation", "Goal", "Bundle"},
				"summary":     "Assemble a longitudinal HL7 PACIO Personal Functioning and Engagement (PACIO PFE v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientPACIOPFESummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO PFE Observations and Goals"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Observation", "Goal", "Bundle"},
				"summary":     "Assemble a longitudinal HL7 PACIO Personal Functioning and Engagement summary Bundle (POST)",
				"operationId": "patientPACIOPFESummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of PACIO PFE Observations and Goals"},
				},
			},
		},
		"/Composition/$bfdr-document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition", "Patient", "Observation", "Bundle"},
				"summary":     "Assemble an NCHS Vital Records Birth and Fetal Death Reporting (BFDR v1.1.0, LOINC 68998-4) live birth certificate document Bundle",
				"operationId": "compositionBFDRDocumentGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (Bundle-document-live-birth-report)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition", "Patient", "Observation", "Bundle"},
				"summary":     "Assemble an NCHS Vital Records Birth and Fetal Death Reporting (BFDR v1.1.0) live birth certificate document Bundle (POST)",
				"operationId": "compositionBFDRDocumentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (Bundle-document-live-birth-report)"},
				},
			},
		},
		"/Bundle/$bfdr-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "MessageHeader", "Observation"},
				"summary":     "Submit a Vital Records Live Birth Record to NCHS/STEVE and receive BFDR acknowledgment message Bundle (BFDR v1.1.0)",
				"operationId": "bundleBFDRSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Message Bundle (Bundle-ack-live-birth)"},
				},
			},
		},
		"/Communication/$cdex-submit-attachment": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Communication", "Parameters"},
				"summary":     "Submit a Da Vinci CDex v2.0.0 clinical attachment Communication (cdex-attachment-communication)",
				"operationId": "communicationCDexSubmitAttachmentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, trackingId, and persisted Communication"},
				},
			},
		},
		"/Task/$cdex-questionnaire-request": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task", "QuestionnaireResponse"},
				"summary":     "Create and fulfill a Da Vinci CDex v2.0.0 Questionnaire Task data request (cdex-task-data-request / cdex-sdc-questionnaireresponse)",
				"operationId": "taskCDexQuestionnaireRequestPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Completed Task with QuestionnaireResponse output"},
				},
			},
		},
		"/Procedure/$mcode-radiotherapy-record": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Procedure", "Condition"},
				"summary":     "Record an HL7 CodeX / mCODE v3.0.0 Radiotherapy Course Summary Procedure (mcode-radiotherapy-course-summary)",
				"operationId": "procedureMCODERadiotherapyRecordPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted mcode-radiotherapy-course-summary Procedure"},
				},
			},
		},
		"/Patient/{id}/$mcode-radiotherapy-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Procedure", "Condition", "Bundle"},
				"summary":     "Assemble an HL7 CodeX / mCODE v3.0.0 Radiotherapy Course Summary Bundle for Patient/{id}",
				"operationId": "patientMCODERadiotherapySummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of mCODE Radiotherapy Procedures and Primary Cancer Conditions"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Procedure", "Condition", "Bundle"},
				"summary":     "Assemble an HL7 CodeX / mCODE v3.0.0 Radiotherapy Course Summary Bundle (POST)",
				"operationId": "patientMCODERadiotherapySummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of mCODE Radiotherapy Procedures and Primary Cancer Conditions"},
				},
			},
		},
		"/Immunization/$iis-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Immunization", "ImmunizationEvaluation", "ImmunizationRecommendation"},
				"summary":     "Submit an administered Immunization to an Immunization Information System (IIS / HL7 ImmDS v2.0.0) and evaluate dose validity",
				"operationId": "immunizationIISSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing accepted status, Immunization, ImmunizationEvaluation, and ImmunizationRecommendation"},
				},
			},
		},
		"/Patient/{id}/$iis-history": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationEvaluation", "ImmunizationRecommendation", "Bundle"},
				"summary":     "Query longitudinal Immunization Information System (IIS / HL7 ImmDS v2.0.0) history and evaluated forecast for Patient/{id}",
				"operationId": "patientIISHistoryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Immunizations, ImmunizationEvaluations, and ImmunizationRecommendations"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationEvaluation", "ImmunizationRecommendation", "Bundle"},
				"summary":     "Query longitudinal Immunization Information System (IIS) history and forecast (POST)",
				"operationId": "patientIISHistoryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Immunizations, ImmunizationEvaluations, and ImmunizationRecommendations"},
				},
			},
		},
		"/Bundle/$cdex-sign": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "Provenance"},
				"summary":     "Digitally sign a clinical data Bundle per HL7 Da Vinci CDex v2.0.0 Digital Signatures (cdex-signature-bundle)",
				"operationId": "bundleCDexSignPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Signed cdex-signature-bundle with JWS Bundle.signature and HRex Provenance"},
				},
			},
		},
		"/Bundle/$cdex-verify-signature": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "Parameters", "OperationOutcome"},
				"summary":     "Verify a cryptographic JWS digital signature on a Da Vinci CDex v2.0.0 signed Bundle",
				"operationId": "bundleCDexVerifySignaturePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing verified boolean, signatureType, signer, and OperationOutcome"},
				},
			},
		},
		"/DiagnosticReport/$mcode-genomics-report": map[string]any{
			"post": map[string]any{
				"tags":        []string{"DiagnosticReport", "Observation"},
				"summary":     "Record an HL7 CodeX / mCODE v3.0.0 Cancer Genomics Report (mcode-cancer-genomics-report, LOINC 81247-9) with genomic variant and tumor marker",
				"operationId": "diagnosticReportMCODEGenomicsReportPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted mcode-cancer-genomics-report DiagnosticReport"},
				},
			},
		},
		"/Patient/{id}/$mcode-genomics-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Observation", "Bundle"},
				"summary":     "Assemble an HL7 CodeX / mCODE v3.0.0 Cancer Genomics and Tumor Marker Summary Bundle for Patient/{id}",
				"operationId": "patientMCODEGenomicsSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of mCODE Cancer Genomics Reports, Genomic Variants, and Tumor Markers"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Observation", "Bundle"},
				"summary":     "Assemble an HL7 CodeX / mCODE v3.0.0 Cancer Genomics and Tumor Marker Summary Bundle (POST)",
				"operationId": "patientMCODEGenomicsSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of mCODE Cancer Genomics Reports, Genomic Variants, and Tumor Markers"},
				},
			},
		},
		"/DiagnosticReport/$nbs-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"DiagnosticReport", "Specimen", "Observation"},
				"summary":     "Submit an HL7 Public Health Newborn Screening (NBS / EHDI v1.0.0, LOINC 54089-8) panel with dried blood spot Specimen and screening Observation",
				"operationId": "diagnosticReportNBSSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing accepted status, DiagnosticReport, Specimen, and Observation"},
				},
			},
		},
		"/Patient/{id}/$nbs-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Specimen", "Observation", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Newborn Screening (NBS / EHDI v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientNBSSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Newborn Screening DiagnosticReports, Specimens, and Observations"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Specimen", "Observation", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Newborn Screening summary Bundle (POST)",
				"operationId": "patientNBSSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Newborn Screening DiagnosticReports, Specimens, and Observations"},
				},
			},
		},
		"/ExplanationOfBenefit/$pct-aeob-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ExplanationOfBenefit", "Bundle"},
				"summary":     "Assemble a Da Vinci Patient Cost Transparency (PCT v2.0.0) Advanced Explanation of Benefits packet Bundle (davinci-pct-aeob-packet)",
				"operationId": "eobPCTAEOBSummaryGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (davinci-pct-aeob-packet) containing davinci-pct-aeob"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ExplanationOfBenefit", "Bundle"},
				"summary":     "Assemble a Da Vinci Patient Cost Transparency Advanced Explanation of Benefits packet Bundle (POST)",
				"operationId": "eobPCTAEOBSummaryPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (davinci-pct-aeob-packet) containing davinci-pct-aeob"},
				},
			},
		},
		"/Task/$pct-gfe-coordination": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task"},
				"summary":     "Create and fulfill a Da Vinci Patient Cost Transparency (PCT v2.0.0) multi-provider Good Faith Estimate coordination Task (davinci-pct-gfe-coordination-task)",
				"operationId": "taskPCTGFEoordinationPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Completed davinci-pct-gfe-coordination-task"},
				},
			},
		},
		"/AdverseEvent/$vulcan-icsr-report": map[string]any{
			"post": map[string]any{
				"tags":        []string{"AdverseEvent", "Composition", "Bundle"},
				"summary":     "Generate an FDA / ICH E2B(R3) Individual Case Safety Report (ICSR, LOINC 85893-6) document Bundle from an HL7 Vulcan clinical research AdverseEvent",
				"operationId": "adverseEventVulcanICSRReportPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (icsr-bundle) containing icsr-composition and vulcan-adverse-event-clinical-research"},
				},
			},
		},
		"/ResearchSubject/{id}/$vulcan-soa-timeline": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ResearchSubject", "CarePlan", "Encounter", "Bundle"},
				"summary":     "Assemble an HL7 Vulcan Schedule of Activities (SOA v1.0.0) study visit timeline Bundle for ResearchSubject/{id}",
				"operationId": "researchSubjectVulcanSOATimelineGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing vulcan-soa-study-visit-plan CarePlan and vulcan-soa-encounter"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ResearchSubject", "CarePlan", "Encounter", "Bundle"},
				"summary":     "Assemble an HL7 Vulcan Schedule of Activities study visit timeline Bundle (POST)",
				"operationId": "researchSubjectVulcanSOATimelinePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing vulcan-soa-study-visit-plan CarePlan and vulcan-soa-encounter"},
				},
			},
		},
		"/Bundle/$ecr-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "Composition", "Communication", "Parameters"},
				"summary":     "Submit an HL7 Public Health Electronic Initial Case Report (eICR v2.1.2, LOINC 55751-2) Bundle and receive a Reportability Response (RR, LOINC 88085-6)",
				"operationId": "bundleECRSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, eicrBundle, reportabilityResponse Composition, and rr-communication"},
				},
			},
		},
		"/Patient/{id}/$ecr-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Composition", "Communication", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Electronic Case Reporting (eCR v2.1.2) summary Bundle for Patient/{id}",
				"operationId": "patientECRSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing eICR Composition, Reportability Response Composition, and Communication"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Composition", "Communication", "Bundle"},
				"summary":     "Assemble an HL7 Public Health eCR summary Bundle (POST)",
				"operationId": "patientECRSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing eICR Composition, Reportability Response Composition, and Communication"},
				},
			},
		},
	})
}
