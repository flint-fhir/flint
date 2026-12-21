package server

func addOpenAPIIGAnalyticsPaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/QuestionnaireResponse/$sdoh-assess": map[string]any{
			"post": map[string]any{
				"tags":        []string{"QuestionnaireResponse", "Observation", "Condition", "Goal", "Parameters"},
				"summary":     "Evaluate an HL7 Gravity Project SDOH v2.2.0 screening QuestionnaireResponse and extract SDOHCC Observation, Condition, and Goal",
				"operationId": "questionnaireResponseSDOHAssessPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, SDOHCC-ObservationScreeningResponse, SDOHCC-Condition, and SDOHCC-Goal"},
				},
			},
		},
		"/Task/$sdoh-fulfill": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task", "Procedure", "Parameters"},
				"summary":     "Fulfill an HL7 Gravity Project SDOH v2.2.0 CBO referral Task (SDOHCC-TaskForReferralManagement) and persist delivered SDOHCC-Procedure",
				"operationId": "taskSDOHFulfillPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, completed Task, and SDOHCC-Procedure"},
				},
			},
		},
		"/ResearchSubject/$vulcan-esource-extract": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ResearchSubject", "QuestionnaireResponse", "Provenance", "Parameters"},
				"summary":     "Extract EHR clinical data for a ResearchSubject into an HL7 Vulcan eSource Case Report Form (vulcan-esource-crf-response) with Provenance lineage",
				"operationId": "researchSubjectVulcanESourceExtractPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, ResearchSubject, vulcan-esource-crf-response QuestionnaireResponse, and Provenance"},
				},
			},
		},
		"/ResearchStudy/{id}/$vulcan-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "QuestionnaireResponse", "CarePlan", "AdverseEvent", "Bundle"},
				"summary":     "Assemble an HL7 Vulcan Real-World Data (RWD) & eSource study summary Bundle for ResearchStudy/{id}",
				"operationId": "researchStudyVulcanSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing ResearchStudy, enrolled ResearchSubjects, eSource CRFs, SOA CarePlans, and AdverseEvents"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "QuestionnaireResponse", "CarePlan", "AdverseEvent", "Bundle"},
				"summary":     "Assemble an HL7 Vulcan RWD & eSource study summary Bundle (POST)",
				"operationId": "researchStudyVulcanSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing ResearchStudy, enrolled ResearchSubjects, eSource CRFs, SOA CarePlans, and AdverseEvents"},
				},
			},
		},
		"/Patient/{id}/$elr-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Observation", "Specimen", "Bundle"},
				"summary":     "Assemble an HL7 Public Health Electronic Laboratory Reporting (ELR v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientELRSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (us-ph-reportable-lab-bundle) containing reportable DiagnosticReport, Observation, and Specimen"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "DiagnosticReport", "Observation", "Specimen", "Bundle"},
				"summary":     "Assemble an HL7 Public Health ELR summary Bundle (POST)",
				"operationId": "patientELRSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (us-ph-reportable-lab-bundle) containing reportable DiagnosticReport, Observation, and Specimen"},
				},
			},
		},
		"/Bundle/$cancer-registry-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Bundle", "Composition", "Condition", "Communication", "Parameters"},
				"summary":     "Submit an HL7 Central Cancer Registry Reporting (CCRR v1.0.0, LOINC 72134-0) Bundle and persist ccrr-composition and mcode-primary-cancer-condition",
				"operationId": "bundleCancerRegistrySubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, ccrr-content-bundle, ccrr-composition, mcode-primary-cancer-condition, and Communication"},
				},
			},
		},
		"/ExplanationOfBenefit/$carin-bb-claims": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ExplanationOfBenefit", "Bundle"},
				"summary":     "Assemble an HL7 CARIN Blue Button v2.0.0 Oral & Vision ExplanationOfBenefit claims Bundle",
				"operationId": "explanationOfBenefitCARINBBClaimsGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing C4BB-ExplanationOfBenefit-Oral and C4BB-ExplanationOfBenefit-Vision"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ExplanationOfBenefit", "Bundle"},
				"summary":     "Assemble an HL7 CARIN Blue Button v2.0.0 Oral & Vision ExplanationOfBenefit claims Bundle (POST)",
				"operationId": "explanationOfBenefitCARINBBClaimsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing C4BB-ExplanationOfBenefit-Oral and C4BB-ExplanationOfBenefit-Vision"},
				},
			},
		},
		"/Patient/{id}/$rtpbc-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Claim", "ClaimResponse", "Bundle"},
				"summary":     "Assemble an HL7 CARIN Real-Time Pharmacy Benefit Check (RTPBC v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientRTPBCSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing rtpbc-claim-response and rtpbc-claim"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Claim", "ClaimResponse", "Bundle"},
				"summary":     "Assemble an HL7 CARIN RTPBC summary Bundle (POST)",
				"operationId": "patientRTPBCSummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing rtpbc-claim-response and rtpbc-claim"},
				},
			},
		},
		"/Composition/$pacio-toc-bundle": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Composition", "Bundle"},
				"summary":     "Generate and persist an HL7 PACIO Post-Acute Care Transitions of Care (TOC v1.0.0, LOINC 18842-5) discharge summary document Bundle",
				"operationId": "compositionPACIOTOCBundlePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle (pacio-toc-bundle) containing pacio-toc-composition"},
				},
			},
		},
		"/Consent/$adi-verify": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Consent", "Provenance", "Parameters"},
				"summary":     "Verify and attest an HL7 PACIO Advance Directives Interoperability (ADI v1.0.0, LOINC 42348-3) Consent with Provenance signature",
				"operationId": "consentADIVerifyPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, verified, PADI-ParticipantConsent, and Provenance"},
				},
			},
		},
		"/MeasureReport/$nhsn-aur-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MeasureReport", "MedicationAdministration", "Parameters"},
				"summary":     "Submit a CDC NHSN Antimicrobial Use and Resistance (AUR / ACH v1.0.0) digital quality MeasureReport and persist antimicrobial MedicationAdministration",
				"operationId": "measureReportNHSNAURSubmitPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, nhsn-aur-measure-report, and ach-daily-medicationadministration"},
				},
			},
		},
		"/Patient/{id}/$nhsn-hai-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "Encounter", "MedicationAdministration", "Bundle"},
				"summary":     "Assemble a CDC NHSN HAI & AUR acute care surveillance Bundle for Patient/{id}",
				"operationId": "patientNHSNHAISummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing nhsn-aur-measure-report, ach-daily-encounter, and ach-daily-medicationadministration"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "Encounter", "MedicationAdministration", "Bundle"},
				"summary":     "Assemble a CDC NHSN HAI & AUR acute care surveillance Bundle (POST)",
				"operationId": "patientNHSNHAISummaryPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle containing nhsn-aur-measure-report, ach-daily-encounter, and ach-daily-medicationadministration"},
				},
			},
		},
		"/Patient/$mcode-trial-match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "ResearchStudy", "Bundle"},
				"summary":     "Match an HL7 mCODE oncology Patient against clinical trials (CodeX Clinical Trial Matching v1.0.0)",
				"operationId": "patientMCODETrialMatchPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (codex-clinical-trial-match-bundle) of matched ResearchStudy resources"},
				},
			},
		},
		"/Observation/$mcode-disease-status": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Observation", "Parameters"},
				"summary":     "Record and persist an HL7 mCODE v3.0.0 Cancer Disease Status Observation (LOINC 97509-4)",
				"operationId": "observationMCODEDiseaseStatusPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status and mcode-cancer-disease-status Observation"},
				},
			},
		},
		"/OrganizationAffiliation/$fast-network-query": map[string]any{
			"get": map[string]any{
				"tags":        []string{"OrganizationAffiliation", "Organization", "Endpoint", "Bundle"},
				"summary":     "Query ONC FAST National Directory (NDH v1.0.0) & Da Vinci Plan-Net v1.1.0 OrganizationAffiliation and payer network directory",
				"operationId": "organizationAffiliationFASTNetworkQueryGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of ndh-OrganizationAffiliation, plannet-Network Organization, and ndh-Endpoint"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"OrganizationAffiliation", "Organization", "Endpoint", "Bundle"},
				"summary":     "Query ONC FAST NDH & Da Vinci Plan-Net OrganizationAffiliation and payer network directory (POST)",
				"operationId": "organizationAffiliationFASTNetworkQueryPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of ndh-OrganizationAffiliation, plannet-Network Organization, and ndh-Endpoint"},
				},
			},
		},
		"/HealthcareService/$fast-attest": map[string]any{
			"post": map[string]any{
				"tags":        []string{"HealthcareService", "VerificationResult", "Parameters"},
				"summary":     "Attest and verify an ONC FAST National Directory (NDH v1.0.0) HealthcareService and persist VerificationResult",
				"operationId": "healthcareServiceFASTAttestPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, ndh-HealthcareService, and ndh-Verification VerificationResult"},
				},
			},
		},
		"/MeasureReport/$ra-evaluate-risk": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MeasureReport", "DetectedIssue", "Condition", "Parameters"},
				"summary":     "Evaluate CMS-HCC Risk Adjustment coding gaps per HL7 Da Vinci Risk Adjustment (RA v2.0.0) and persist ra-measurereport and DetectedIssue",
				"operationId": "measureReportRAEvaluateRiskPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing measureReport, detectedIssue, and condition"},
				},
			},
		},
		"/Patient/{id}/$ra-coding-gap-report": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "DetectedIssue", "Condition", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci Risk Adjustment (RA v2.0.0) coding gap report Bundle for Patient/{id}",
				"operationId": "patientRACodingGapReportGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (ra-condition-gap-bundle) containing MeasureReport, DetectedIssue, and Condition"},
				},
			},
		},
		"/Task/$cdex-submit-attachment": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Task", "Communication", "DocumentReference", "Parameters"},
				"summary":     "Fulfill a Da Vinci CDex v2.0.0 Task attachment request and persist cdex-task-attachment-request, Communication, and DocumentReference",
				"operationId": "taskCDexSubmitAttachmentPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, task, communication, and documentReference"},
				},
			},
		},
		"/Measure/$nhsn-dqm-evaluate": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Measure", "MeasureReport", "Encounter", "MedicationAdministration"},
				"summary":     "Evaluate a CDC NHSN Digital Quality Measure (dQM v1.0.0) Acute Care Hospital cohort and persist subject-list MeasureReport",
				"operationId": "measureNHSNDQMEvaluatePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted subject-list MeasureReport"},
				},
			},
		},
		"/Patient/{id}/$nhsn-ach-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "MeasureReport", "Encounter", "MedicationAdministration", "Bundle"},
				"summary":     "Assemble a CDC NHSN Acute Care Hospital (ACH dQM v1.0.0) daily initial population Bundle for Patient/{id}",
				"operationId": "patientNHSNACHSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (ach-daily-initial-population-bundle)"},
				},
			},
		},
		"/Questionnaire/$questionnaire-package": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "QuestionnaireResponse", "Library", "ValueSet", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci Documentation Templates and Rules (DTR v2.0.1 / v2.2.0) Questionnaire Package Bundle",
				"operationId": "questionnairePackagePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing packagebundle (dtr-questionnairepackage-bundle)"},
				},
			},
		},
		"/Questionnaire/{id}/$questionnaire-package": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "QuestionnaireResponse", "Library", "ValueSet", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci DTR Questionnaire Package Bundle for Questionnaire/{id}",
				"operationId": "questionnaireInstancePackagePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing packagebundle (dtr-questionnairepackage-bundle)"},
				},
			},
		},
		"/Questionnaire/$next-question": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "QuestionnaireResponse"},
				"summary":     "Advance an adaptive QuestionnaireResponse per HL7 SDC / Da Vinci DTR $next-question",
				"operationId": "questionnaireNextQuestionPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated adaptive QuestionnaireResponse"},
				},
			},
		},
		"/Questionnaire/{id}/$next-question": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "QuestionnaireResponse"},
				"summary":     "Advance an adaptive QuestionnaireResponse for Questionnaire/{id} per HL7 SDC / Da Vinci DTR $next-question",
				"operationId": "questionnaireInstanceNextQuestionPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated adaptive QuestionnaireResponse"},
				},
			},
		},
		"/Questionnaire/$log-questionnaire-errors": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "OperationOutcome"},
				"summary":     "Record Questionnaire / CQL execution diagnostics per HL7 Da Vinci DTR $log-questionnaire-errors",
				"operationId": "questionnaireLogErrorsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Informational OperationOutcome acknowledging logged error diagnostics"},
				},
			},
		},
		"/Questionnaire/{id}/$log-questionnaire-errors": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "OperationOutcome"},
				"summary":     "Record Questionnaire / CQL execution diagnostics for Questionnaire/{id} per HL7 Da Vinci DTR $log-questionnaire-errors",
				"operationId": "questionnaireInstanceLogErrorsPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Informational OperationOutcome acknowledging logged error diagnostics"},
				},
			},
		},
		"/Questionnaire/$dtr-questionnaire-package": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Questionnaire", "QuestionnaireResponse", "Library", "ValueSet", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci Documentation Templates and Rules (DTR v2.0.1) Questionnaire Package Bundle",
				"operationId": "questionnaireDTRPackagePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing packagebundle (DTR-QPackageBundle)"},
				},
			},
		},
		"/Claim/$pas-inquire": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "ClaimResponse", "Bundle"},
				"summary":     "Inquire prior authorization status per HL7 Da Vinci Prior Authorization Support (PAS v2.0.1)",
				"operationId": "claimPASInquirePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing responseBundle (profile-pas-inquiry-response-bundle)"},
				},
			},
		},
		"/Patient/{id}/$burden-reduction-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "QuestionnaireResponse", "Claim", "ClaimResponse", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci Burden Reduction (CRD / DTR / PAS) summary Bundle for Patient/{id}",
				"operationId": "patientBurdenReductionSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (burden-reduction-summary-bundle)"},
				},
			},
		},
		"/Patient/{id}/$mcode-trial-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "ResearchStudy", "ResearchSubject", "Condition", "Observation", "Bundle"},
				"summary":     "Assemble an HL7 CodeX Clinical Trial Matching (v1.0.0) & mCODE v3.0.0 summary Bundle for Patient/{id}",
				"operationId": "patientMCODETrialSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (codex-clinical-trial-match-bundle)"},
				},
			},
		},
		"/VerificationResult/$ndh-verify": map[string]any{
			"post": map[string]any{
				"tags":        []string{"VerificationResult", "Organization", "PractitionerRole", "Endpoint"},
				"summary":     "Attest and verify provider/organization directory records per ONC FAST National Directory (NDH v1.0.0)",
				"operationId": "verificationResultNDHVerifyPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted ndh-Verification VerificationResult"},
				},
			},
		},
		"/Organization/{id}/$ndh-directory-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Organization", "PractitionerRole", "Endpoint", "VerificationResult", "Bundle"},
				"summary":     "Assemble an ONC FAST National Directory (NDH v1.0.0) exchange Bundle for Organization/{id}",
				"operationId": "organizationNDHDirectorySummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (ndh-ExchangeBundle)"},
				},
			},
		},
		"/Group/{id}/$atr-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Group", "Patient", "Coverage", "Bundle"},
				"summary":     "Assemble an HL7 Da Vinci Member Attribution (ATR v2.0.0) roster summary Bundle for Group/{id}",
				"operationId": "groupATRSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (atr-bundle) containing atr-group, atr-patient, and atr-coverage"},
				},
			},
		},
		"/Observation/$pacio-splasch-record": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Observation", "DiagnosticReport"},
				"summary":     "Record Speech, Language, Swallowing, Cognitive-Communication, and Hearing (HL7 PACIO SPLASCH v1.0.0) observations and DiagnosticReport",
				"operationId": "observationPACIOSPLASCHRecordPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted splasch-DiagnosticReport"},
				},
			},
		},
		"/Patient/{id}/$pacio-splasch-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Observation", "DiagnosticReport", "Bundle"},
				"summary":     "Assemble an HL7 PACIO SPLASCH (v1.0.0) speech, language, and swallowing summary Bundle for Patient/{id}",
				"operationId": "patientPACIOSPLASCHSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (splasch-Bundle)"},
				},
			},
		},
		"/ResearchStudy/$vulcan-rwd-cohort": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ResearchStudy", "Group", "MedicationDispense", "MedicationAdministration", "Parameters"},
				"summary":     "Evaluate an HL7 Vulcan Real World Data (RWD v1.0.0) pharmacoepidemiology study cohort and persist ResearchStudy, Group, MedicationDispense, and MedicationAdministration",
				"operationId": "researchStudyVulcanRWDCohortPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing study, cohortGroup, medicationDispense, and eligibleCount"},
				},
			},
		},
		"/Patient/{id}/$vulcan-rwd-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "ResearchStudy", "Group", "MedicationDispense", "MedicationAdministration", "Bundle"},
				"summary":     "Assemble an HL7 Vulcan Real World Data (RWD v1.0.0) pharmacoepidemiology summary Bundle for Patient/{id}",
				"operationId": "patientVulcanRWDSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (vulcan-rwd-bundle)"},
				},
			},
		},
		"/MeasureReport/$saner-report-capacity": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MeasureReport", "Measure", "Location"},
				"summary":     "Report hospital bed, ICU, and ventilator capacity per HL7 Situational Awareness for Novel Epidemic Response (SANER v1.0.1)",
				"operationId": "measureReportSANERReportCapacityPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted PublicHealthMeasureReport"},
				},
			},
		},
		"/Location/{id}/$saner-capacity-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Location", "Measure", "MeasureReport", "Bundle"},
				"summary":     "Assemble an HL7 SANER v1.0.1 situational awareness hospital capacity Bundle for Location/{id}",
				"operationId": "locationSANERCapacitySummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (PublicHealthBundle) containing PublicHealthLocation, PublicHealthMeasure, and PublicHealthMeasureReport"},
				},
			},
		},
		"/ServiceRequest/$codex-rttd-plan": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ServiceRequest", "BodyStructure", "Procedure"},
				"summary":     "Record an HL7 CodeX Radiation Therapy Treatment Data (RTTD v1.0.0) planned course ServiceRequest, target BodyStructure, and treated phase Procedure",
				"operationId": "serviceRequestCodeXRTTDPlanPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted codexrt-radiotherapy-planned-course ServiceRequest"},
				},
			},
		},
		"/Patient/{id}/$codex-rttd-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "ServiceRequest", "BodyStructure", "Procedure", "Bundle"},
				"summary":     "Assemble an HL7 CodeX Radiation Therapy Treatment Data (RTTD v1.0.0) summary Bundle for Patient/{id}",
				"operationId": "patientCodeXRTTDSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (codexrt-summary-bundle)"},
				},
			},
		},
		"/Consent/$sdoh-consent-record": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Consent", "Condition", "Goal"},
				"summary":     "Record an HL7 Gravity Project SDOH Clinical Care (v2.2.0) closed-loop Consent (LOINC 59284-0), Food Insecurity Condition, and Goal",
				"operationId": "consentSDOHConsentRecordPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted SDOHCC-Consent"},
				},
			},
		},
		"/Patient/{id}/$sdoh-care-bundle": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Consent", "Condition", "Goal", "Bundle"},
				"summary":     "Assemble an HL7 Gravity Project SDOH Clinical Care (v2.2.0) closed-loop Consent, Condition, and Goal Bundle for Patient/{id}",
				"operationId": "patientSDOHCareBundleGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (SDOHCC-Bundle)"},
				},
			},
		},
		"/.well-known/udap": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Security", "UDAP"},
				"summary":     "HL7 FAST Security / UDAP v1.0.0 Discovery Metadata (udap_dcr, udap_authn, udap_authz, udap_to, hl7-b2b)",
				"operationId": "wellKnownUDAPGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "UDAP discovery metadata JSON"},
				},
			},
		},
		"/Organization/$udap-register": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Organization", "Endpoint", "Provenance", "Parameters"},
				"summary":     "Register a trusted B2B client per HL7 FAST Security / UDAP Dynamic Client Registration (v1.0.0) and persist Organization, Endpoint, and Provenance",
				"operationId": "organizationUDAPRegisterPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing clientId, udapProfile, organization, endpoint, and provenance"},
				},
			},
		},
		"/Organization/{id}/$udap-trust-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Organization", "Endpoint", "Provenance", "Bundle"},
				"summary":     "Assemble an HL7 FAST Security / UDAP v1.0.0 trust community summary Bundle for Organization/{id}",
				"operationId": "organizationUDAPTrustSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (udap-trust-bundle)"},
				},
			},
		},
		"/Group/$pdex-provider-member-match": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Group", "Patient", "Consent"},
				"summary":     "Execute CMS-0057-F & HL7 Da Vinci PDex v2.1.0 Provider Access multi-member treatment relationship matching with opt-out Consent verification",
				"operationId": "groupPDexProviderMemberMatchPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted pdex-member-match-group Group"},
				},
			},
		},
		"/Patient/{id}/$pdex-provider-everything": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Condition", "ExplanationOfBenefit", "ClaimResponse", "Provenance", "Bundle"},
				"summary":     "Assemble a CMS-0057-F & HL7 Da Vinci PDex v2.1.0 Provider Access longitudinal clinical, claims, and prior authorization Bundle for Patient/{id}",
				"operationId": "patientPDexProviderEverythingGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (pdex-provider-access-bundle)"},
				},
			},
		},
		"/Patient/$pdex-payer-exchange": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Consent", "Coverage", "Condition", "ExplanationOfBenefit", "Provenance", "Parameters"},
				"summary":     "Execute CMS-0057-F & HL7 Da Vinci PDex v2.1.0 Payer-to-Payer data exchange with member opt-in Consent verification",
				"operationId": "patientPDexPayerExchangePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, consent, coverage, explanationOfBenefit, and provenance"},
				},
			},
		},
		"/Patient/{id}/$pdex-payer-summary": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Consent", "Coverage", "Condition", "ExplanationOfBenefit", "Provenance", "Bundle"},
				"summary":     "Assemble a CMS-0057-F & HL7 Da Vinci PDex v2.1.0 Payer-to-Payer longitudinal Bundle for Patient/{id}",
				"operationId": "patientPDexPayerSummaryGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle (pdex-payer-exchange-bundle)"},
				},
			},
		},
		"/$run": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ViewDefinition", "System"},
				"summary":     "Execute an inline HL7 SQL-on-FHIR v2 ViewDefinition and return flat tabular rows (JSON, NDJSON, or CSV)",
				"operationId": "systemViewDefinitionRunPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular rows projected by the SQL-on-FHIR v2 ViewDefinition"},
				},
			},
		},
		"/$sync-analytics": map[string]any{
			"get": map[string]any{
				"tags":        []string{"System"},
				"summary":     "Synchronize and backfill current-version resources into the analytical replica store",
				"operationId": "systemSyncAnalyticsGet",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, tenant, backend, and syncedResources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"System"},
				"summary":     "Synchronize and backfill current-version resources into the analytical replica store",
				"operationId": "systemSyncAnalyticsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, tenant, backend, and syncedResources"},
				},
			},
		},
		"/ViewDefinition/$run": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Execute an inline HL7 SQL-on-FHIR v2 ViewDefinition and return flat tabular rows (JSON, NDJSON, or CSV)",
				"operationId": "viewDefinitionRunPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular rows projected by the SQL-on-FHIR v2 ViewDefinition"},
				},
			},
		},
		"/ViewDefinition/{id}/$run": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Execute stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} and return flat tabular rows (JSON, NDJSON, or CSV)",
				"operationId": "viewDefinitionInstanceRunGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular rows projected by ViewDefinition/{id}"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Execute stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} and return flat tabular rows (JSON, NDJSON, or CSV)",
				"operationId": "viewDefinitionInstanceRunPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular rows projected by ViewDefinition/{id}"},
				},
			},
		},
		"/ViewDefinition/$export": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Export an inline HL7 SQL-on-FHIR v2 ViewDefinition as NDJSON or CSV",
				"operationId": "viewDefinitionExportPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular export (NDJSON or CSV)"},
				},
			},
		},
		"/ViewDefinition/{id}/$export": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Export stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} as NDJSON or CSV",
				"operationId": "viewDefinitionInstanceExportGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular export (NDJSON or CSV)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Export stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} as NDJSON or CSV",
				"operationId": "viewDefinitionInstanceExportPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Tabular export (NDJSON or CSV)"},
				},
			},
		},
		"/$sql": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ViewDefinition", "System"},
				"summary":     "Transpile an HL7 SQL-on-FHIR v2 ViewDefinition into Zero-JSON SQL for Doris, PostgreSQL, or SQLite",
				"operationId": "systemViewDefinitionSQLPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters or application/sql containing the Zero-JSON SQL query"},
				},
			},
		},
		"/ViewDefinition/$sql": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Transpile an inline HL7 SQL-on-FHIR v2 ViewDefinition into Zero-JSON SQL for Doris, PostgreSQL, or SQLite",
				"operationId": "viewDefinitionSQLPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters or application/sql containing the Zero-JSON SQL query"},
				},
			},
		},
		"/ViewDefinition/{id}/$sql": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Transpile stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} into Zero-JSON SQL for Doris, PostgreSQL, or SQLite",
				"operationId": "viewDefinitionInstanceSQLGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters or application/sql containing the Zero-JSON SQL query"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ViewDefinition"},
				"summary":     "Transpile stored or built-in HL7 SQL-on-FHIR v2 ViewDefinition/{id} into Zero-JSON SQL for Doris, PostgreSQL, or SQLite",
				"operationId": "viewDefinitionInstanceSQLPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters or application/sql containing the Zero-JSON SQL query"},
				},
			},
		},
	})
}
