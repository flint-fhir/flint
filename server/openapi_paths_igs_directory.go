package server

func addOpenAPIIGDirectoryPaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/PractitionerRole/$find-providers": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PractitionerRole"},
				"summary":     "HL7 Da Vinci PDex Plan-Net v1.1.0 PractitionerRole/$find-providers provider directory search",
				"operationId": "practitionerRoleFindProvidersGet",
				"parameters": []map[string]any{
					{"name": "specialty", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "organization", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "location", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of Plan-Net PractitionerRole and included Practitioner/Organization/Location entries"},
				},
			},
		},
		"/HealthcareService/$find-services": map[string]any{
			"get": map[string]any{
				"tags":        []string{"HealthcareService"},
				"summary":     "HL7 Da Vinci PDex Plan-Net v1.1.0 HealthcareService/$find-services directory search",
				"operationId": "healthcareServiceFindServicesGet",
				"parameters": []map[string]any{
					{"name": "category", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "specialty", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: searchset) of Plan-Net HealthcareService entries"},
				},
			},
		},
		"/ServiceRequest/$sdoh-referral": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ServiceRequest"},
				"summary":     "HL7 Gravity SDOH Clinical Care v2.1.0 ServiceRequest/$sdoh-referral closed-loop community referral & Task creation",
				"operationId": "serviceRequestSDOHReferral",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing SDOHCC-ServiceRequest and SDOHCC-TaskForReferralManagement"},
				},
			},
		},
		"/Patient/{id}/$sdoh-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Gravity SDOH Clinical Care v2.1.0 Patient/{id}/$sdoh-summary social determinants summary Bundle",
				"operationId": "patientSDOHSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Bundle (type: collection) of SDOH clinical screenings, health concerns, goals, and referrals"},
				},
			},
		},
		"/Consent/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Consent"},
				"summary":     "HL7 FHIR R4 Consent/$evaluate privacy directive & confidentiality security label evaluation",
				"operationId": "consentEvaluateGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "actor", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "purpose", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing decision (permit|deny), securityLabel, and matchedConsent"},
				},
			},
		},
		"/Patient/{id}/$carin-bb": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 CARIN Blue Button v2.0.0 Patient/{id}/$carin-bb Consumer-Directed Payer Data Exchange Bundle",
				"operationId": "patientCarinBBGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "C4BB Bundle (type: searchset) of Patient, Coverage, and ExplanationOfBenefit resources"},
				},
			},
		},
		"/ExplanationOfBenefit/$carin-bb-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ExplanationOfBenefit"},
				"summary":     "HL7 CARIN Blue Button v2.0.0 ExplanationOfBenefit/$carin-bb-summary financial benefit utilization summary",
				"operationId": "eobCarinBBSummaryGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing claimCount, totalSubmitted, totalBenefitPaid, totalMemberLiability, and latestExplanationOfBenefit"},
				},
			},
		},
		"/Encounter/{id}/$ecr-report": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "HL7 Electronic Case Reporting (eCR v2.1.1) Encounter/{id}/$ecr-report eICR & Reportability Response generation",
				"operationId": "encounterECRReportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing eicrBundle (LOINC 55751-2) and reportabilityResponse Communication (LOINC 88085-6)"},
				},
			},
		},
		"/PlanDefinition/$ersd-lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"PlanDefinition"},
				"summary":     "HL7 eCR v2.1.1 PlanDefinition/$ersd-lookup Electronic Reporting and Surveillance Distribution (eRSD) RCTC trigger lookup",
				"operationId": "planDefinitionERSDLookupGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "US Public Health eRSD PlanDefinition resource"},
				},
			},
		},
		"/Patient/{id}/$decease": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Vital Records Death Reporting (VRDR v2.2.0) Patient/{id}/$decease death registration & certificate synthesis",
				"operationId": "patientVRDRDeceasePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing updated Patient, VRDR Death Certificate Composition (LOINC 64297-5), and Cause of Death Observation (LOINC 69453-9)"},
				},
			},
		},
		"/Patient/{id}/$mcode-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 mCODE v3.0.0 Patient/{id}/$mcode-summary Oncology Patient Summary Bundle",
				"operationId": "patientMCODESummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "mCODE Patient Bundle (collection) containing mcode-cancer-patient, mcode-primary-cancer-condition, and mcode-tnm-clinical-stage-group resources"},
				},
			},
		},
		"/Condition/{id}/$stage-cancer": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Condition"},
				"summary":     "HL7 mCODE v3.0.0 Condition/{id}/$stage-cancer AJCC TNM clinical cancer staging operation",
				"operationId": "conditionStageCancerPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing staged Condition and mcode-tnm-clinical-stage-group Observation (LOINC 21908-9)"},
				},
			},
		},
		"/MedicationKnowledge/$formulary-lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "HL7 Da Vinci PDex US Drug Formulary v2.0.1 MedicationKnowledge/$formulary-lookup drug tier & copay lookup",
				"operationId": "medicationKnowledgeFormularyLookupGet",
				"parameters": []map[string]any{
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "planId", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing drugTier, priorAuthorization, stepTherapyLimit, quantityLimit, copay, and usdf-FormularyDrug"},
				},
			},
		},
		"/Coverage/{id}/$formulary-coverage": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Coverage"},
				"summary":     "HL7 Da Vinci PDex US Drug Formulary v2.0.1 Coverage/{id}/$formulary-coverage member benefit evaluation",
				"operationId": "coverageFormularyCoverageGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing covered status, drugTier, copay, and utilization management flags"},
				},
			},
		},
		"/Bundle/$iti-65": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle"},
				"summary":     "IHE MHD v4.2.1 ITI-65 Provide Document Bundle transaction",
				"operationId": "bundleIHEMHDITI65Post",
				"responses": map[string]any{
					"200": map[string]any{"description": "IHE.MHD.Minimal.ProvideBundleResponse transaction-response Bundle"},
				},
			},
		},
		"/DocumentReference/$iti-67": map[string]any{
			"get": map[string]any{
				"tags":        []string{"DocumentReference"},
				"summary":     "IHE MHD v4.2.1 ITI-67 Find Document References query",
				"operationId": "documentReferenceIHEMHDITI67Get",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "status", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "IHE.MHD.FindDocumentReferencesComprehensiveResponseMessage searchset Bundle"},
				},
			},
		},
		"/Patient/{id}/$find-subject-variants": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Clinical Genomics v3.0.0 Patient/{id}/$find-subject-variants genomic variant discovery",
				"operationId": "patientFindSubjectVariantsGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "genes", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing presence (boolean) and variants (LOINC 69548-6)"},
				},
			},
		},
		"/Patient/{id}/$find-subject-tx-implications": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 Clinical Genomics v3.0.0 Patient/{id}/$find-subject-tx-implications pharmacogenomic & oncology therapeutic implications",
				"operationId": "patientFindSubjectTxImplicationsGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "treatments", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing implications (therapeutic-implication Observation, LOINC 51963-7)"},
				},
			},
		},
		"/Patient/{id}/$pacio-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "HL7 PACIO v2.0.0 Patient/{id}/$pacio-summary Functional & Cognitive Status Bundle",
				"operationId": "patientPACIOSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "PACIO Bundle (pacio-fs-bundle) containing Section GG functional mobility (83254-3) and BIMS cognitive status (52491-8) Observations"},
				},
			},
		},
		"/QuestionnaireResponse/{id}/$pacio-assess": map[string]any{
			"post": map[string]any{
				"tags":        []string{"QuestionnaireResponse"},
				"summary":     "HL7 PACIO v2.0.0 QuestionnaireResponse/{id}/$pacio-assess post-acute functional & BIMS cognitive assessment",
				"operationId": "questionnaireResponsePACIOAssessPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing bimsScore, functionalObservation, and cognitiveObservation"},
				},
			},
		},
		"/Encounter/{id}/$nhsn-hai-report": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Encounter"},
				"summary":     "CDC NHSN HAI / dQM v1.1.0 Encounter/{id}/$nhsn-hai-report Healthcare-Associated Infection & AUR reporting",
				"operationId": "encounterNHSNHAIReportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing haiDetected and NHSN DEQM MeasureReport"},
				},
			},
		},
		"/Measure/$nhsn-acute-care": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Measure"},
				"summary":     "CDC NHSN v1.1.0 Measure/$nhsn-acute-care Acute Care Hospital HAI & AUR dQM Measure",
				"operationId": "measureNHSNAcuteCareGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "CDC NHSN HAI & AUR Measure resource (nhsn-hai-aur-measure)"},
				},
			},
		},
		"/ResearchStudy/{id}/$rwd-cohort": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ResearchStudy", "Group"},
				"summary":     "HL7 Vulcan Real-World Data v1.0.0 ResearchStudy/{id}/$rwd-cohort EHR clinical trial cohort extraction",
				"operationId": "researchStudyRWDCohortGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing matchedCount, researchStudy, and Vulcan RWD cohortGroup (Group)"},
				},
			},
		},
		"/ResearchSubject/{id}/$enroll": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ResearchSubject", "CarePlan"},
				"summary":     "HL7 Vulcan Schedule of Activities v1.0.0 ResearchSubject/{id}/$enroll subject enrollment & SoA CarePlan synthesis",
				"operationId": "researchSubjectEnrollPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing enrolled ResearchSubject (status: on-study) and Vulcan Schedule of Activities CarePlan"},
				},
			},
		},
		"/Patient/{id}/$birth-report": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Composition", "Observation"},
				"summary":     "HL7 Vital Records Birth and Fetal Death Reporting (BFDR v1.1.0) Patient/{id}/$birth-report live birth certificate & neonatal observations",
				"operationId": "patientBirthReportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing newborn Patient, birthWeight Observation (8339-4), apgarScore Observation (9274-2), and liveBirthCertificate Composition (68998-4)"},
				},
			},
		},
		"/Composition/$bfdr-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "HL7 BFDR v1.1.0 Composition/$bfdr-summary Live Birth Certificate Document Bundle",
				"operationId": "compositionBFDRSummaryGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "BFDR Live Birth Document Bundle (Bundle-document-live-birth-report, type: document)"},
				},
			},
		},
		"/Patient/$ihe-pdqm": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "IHE PDQm v3.0.0 ITI-78 Mobile Patient Demographics Query",
				"operationId": "patientIHEPDQmGet",
				"parameters": []map[string]any{
					{"name": "family", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "given", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "gender", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "IHE.PDQm.QueryPatientResourceResponseMessage searchset Bundle"},
				},
			},
		},
		"/DocumentReference/{id}/$ihe-iti-68": map[string]any{
			"get": map[string]any{
				"tags":        []string{"DocumentReference", "Binary"},
				"summary":     "IHE MHD v4.2.1 ITI-68 Retrieve Document operation",
				"operationId": "documentReferenceIHEITI68Get",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing contentType, DocumentReference, and Binary document payload"},
				},
			},
		},
		"/Endpoint/$fast-endpoint-query": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Endpoint"},
				"summary":     "HL7 FAST National Healthcare Directory (NDH v1.0.0) Endpoint/$fast-endpoint-query discovery",
				"operationId": "endpointFASTEndpointQueryGet",
				"parameters": []map[string]any{
					{"name": "connectionType", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of ndh-Endpoint resources"},
				},
			},
		},
		"/Organization/{id}/$fast-verify": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Organization", "VerificationResult"},
				"summary":     "HL7 FAST National Healthcare Directory (NDH v1.0.0) Organization/{id}/$fast-verify attestation & primary source verification",
				"operationId": "organizationFASTVerifyPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing verified (boolean), Organization, and ndh-VerificationResult (status: attested)"},
				},
			},
		},
		"/Patient/{id}/$physical-activity-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Observation", "Goal"},
				"summary":     "HL7 Physical Activity v1.0.0 Patient/{id}/$physical-activity-summary Exercise Vital Sign (EVS) & Goal Bundle",
				"operationId": "patientPhysicalActivitySummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing Patient, EVS Observations (89555-7, 68516-4, 82290-8), and physical activity Goal"},
				},
			},
		},
		"/ServiceRequest/$physical-activity-referral": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ServiceRequest", "Task"},
				"summary":     "HL7 Physical Activity v1.0.0 ServiceRequest/$physical-activity-referral closed-loop exercise referral & Task synthesis",
				"operationId": "serviceRequestPhysicalActivityReferralPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing pa-servicerequest (SNOMED 390893007) and pa-task-for-referral-management"},
				},
			},
		},
		"/MedicinalProduct/$epi-document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicinalProduct", "Composition", "Bundle"},
				"summary":     "HL7 Vulcan Electronic Medicinal Product Information (ePI v1.0.0) MedicinalProduct/$epi-document package leaflet Document Bundle",
				"operationId": "medicinalProductEPIDocumentGet",
				"parameters": []map[string]any{
					{"name": "name", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "ePI Document Bundle (Bundle-uv-epi, type: document) with SPL Composition (69719-3) and MedicinalProduct"},
				},
			},
		},
		"/MedicinalProductAuthorization/$evaluate-authorization": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MedicinalProductAuthorization"},
				"summary":     "HL7 Vulcan ePI / BR&R v1.0.0 MedicinalProductAuthorization/$evaluate-authorization regulatory marketing authorization check",
				"operationId": "medicinalProductAuthorizationEvaluatePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing authorized (boolean), jurisdiction, and RegulatedAuthorization-uv-epi"},
				},
			},
		},
	})
}
