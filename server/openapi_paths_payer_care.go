package server

func addOpenAPIPayerCarePaths(paths map[string]any) {
	mergeOpenAPIPaths(paths, map[string]any{
		"/Patient/{id}/$health-cards-issue": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Immunization"},
				"summary":     "HL7 SMART Health Cards Patient/{id}/$health-cards-issue credential issuance returning signed JWS verifiableCredential and minimized SHC Bundle",
				"operationId": "patientHealthCardsIssueInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing verifiableCredential (JWS) and resource (SHC Bundle)"},
				},
			},
		},
		"/Patient/$health-cards-issue": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Patient", "Immunization"},
				"summary":     "HL7 SMART Health Cards Patient/$health-cards-issue credential issuance",
				"operationId": "patientHealthCardsIssueTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing verifiableCredential (JWS) and resource (SHC Bundle)"},
				},
			},
		},
		"/Patient/{id}/$pcde": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Coverage", "CarePlan", "Claim"},
				"summary":     "HL7 Da Vinci Payer Coverage Decision Exchange (PCDE) Patient/{id}/$pcde assembling continuity-of-coverage document Bundle",
				"operationId": "patientPCDEInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle anchored by a PCDE Composition (LOINC 11503-0) with active CarePlans, Coverage, and prior authorizations"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Coverage", "CarePlan", "Claim"},
				"summary":     "HL7 Da Vinci Payer Coverage Decision Exchange (PCDE) Patient/{id}/$pcde (POST Parameters)",
				"operationId": "patientPCDEInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle anchored by a PCDE Composition (LOINC 11503-0)"},
				},
			},
		},
		"/Patient/$pcde": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Coverage", "CarePlan", "Claim"},
				"summary":     "HL7 Da Vinci Payer Coverage Decision Exchange (PCDE) Patient/$pcde",
				"operationId": "patientPCDETypeGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle anchored by a PCDE Composition (LOINC 11503-0)"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Coverage", "CarePlan", "Claim"},
				"summary":     "HL7 Da Vinci Payer Coverage Decision Exchange (PCDE) Patient/$pcde (POST Parameters)",
				"operationId": "patientPCDETypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle anchored by a PCDE Composition (LOINC 11503-0)"},
				},
			},
		},
		"/ResearchStudy/{id}/$evaluate-eligibility": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "Group"},
				"summary":     "Evaluate clinical trial eligibility criteria on ResearchStudy/{id} and its enrollment Group for a target Patient",
				"operationId": "researchStudyEvaluateEligibilityInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing eligible boolean, reason, and candidate ResearchSubject"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "Group"},
				"summary":     "Evaluate clinical trial eligibility criteria on ResearchStudy/{id} (POST Parameters)",
				"operationId": "researchStudyEvaluateEligibilityInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing eligible boolean, reason, and candidate ResearchSubject"},
				},
			},
		},
		"/ResearchStudy/$evaluate-eligibility": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "Group"},
				"summary":     "Evaluate clinical trial eligibility criteria on ResearchStudy/$evaluate-eligibility",
				"operationId": "researchStudyEvaluateEligibilityTypeGet",
				"parameters": []map[string]any{
					{"name": "study", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing eligible boolean, reason, and candidate ResearchSubject"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ResearchStudy", "ResearchSubject", "Group"},
				"summary":     "Evaluate clinical trial eligibility criteria on ResearchStudy/$evaluate-eligibility (POST Parameters)",
				"operationId": "researchStudyEvaluateEligibilityTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing eligible boolean, reason, and candidate ResearchSubject"},
				},
			},
		},
		"/Claim/$predetermine": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "ClaimResponse"},
				"summary":     "HL7 FHIR R4 Claim/$predetermine evaluating pre-determination benefit and copay estimations and returning an adjudicated ClaimResponse",
				"operationId": "claimPredetermineTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Adjudicated ClaimResponse (use: predetermination)"},
				},
			},
		},
		"/Claim/{id}/$predetermine": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "ClaimResponse"},
				"summary":     "HL7 FHIR R4 Claim/{id}/$predetermine evaluating pre-determination benefit and copay estimations",
				"operationId": "claimPredetermineInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Adjudicated ClaimResponse (use: predetermination)"},
				},
			},
		},
		"/Measure/$evaluate-risk-condition-category": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Measure", "MeasureReport"},
				"summary":     "HL7 Da Vinci Risk Adjustment Measure/$evaluate-risk-condition-category evaluating HCC suspect/confirmed coding gaps",
				"operationId": "measureEvaluateRiskConditionCategoryTypeGet",
				"parameters": []map[string]any{
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "periodStart", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "periodEnd", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing Risk Adjustment MeasureReport and clinical evidence"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Measure", "MeasureReport"},
				"summary":     "HL7 Da Vinci Risk Adjustment Measure/$evaluate-risk-condition-category (POST Parameters)",
				"operationId": "measureEvaluateRiskConditionCategoryTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing Risk Adjustment MeasureReport and clinical evidence"},
				},
			},
		},
		"/Measure/{id}/$evaluate-risk-condition-category": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Measure", "MeasureReport"},
				"summary":     "HL7 Da Vinci Risk Adjustment Measure/{id}/$evaluate-risk-condition-category evaluating HCC suspect/confirmed coding gaps",
				"operationId": "measureEvaluateRiskConditionCategoryInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing Risk Adjustment MeasureReport and clinical evidence"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Measure", "MeasureReport"},
				"summary":     "HL7 Da Vinci Risk Adjustment Measure/{id}/$evaluate-risk-condition-category (POST Parameters)",
				"operationId": "measureEvaluateRiskConditionCategoryInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing Risk Adjustment MeasureReport and clinical evidence"},
				},
			},
		},
		"/Schedule/$find": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Schedule", "Slot"},
				"summary":     "Discover matching Schedules and free Slots across actor, specialty, service-type, and start/end windows",
				"operationId": "scheduleFindTypeGet",
				"parameters": []map[string]any{
					{"name": "actor", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "specialty", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "service-type", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "end", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of matching Schedules and free Slots"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Schedule", "Slot"},
				"summary":     "Discover matching Schedules and free Slots (POST Parameters)",
				"operationId": "scheduleFindTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of matching Schedules and free Slots"},
				},
			},
		},
		"/Schedule/{id}/$find": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Schedule", "Slot"},
				"summary":     "Discover free Slots for Schedule/{id} across start/end windows",
				"operationId": "scheduleFindInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "start", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "end", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Schedule/{id} and free Slots"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Schedule", "Slot"},
				"summary":     "Discover free Slots for Schedule/{id} (POST Parameters)",
				"operationId": "scheduleFindInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Schedule/{id} and free Slots"},
				},
			},
		},
		"/ServiceRequest/$crd": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ServiceRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) evaluating prior-authorization and documentation requirements for a ServiceRequest",
				"operationId": "serviceRequestCRDTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
		},
		"/ServiceRequest/{id}/$crd": map[string]any{
			"get": map[string]any{
				"tags":        []string{"ServiceRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) for ServiceRequest/{id}",
				"operationId": "serviceRequestCRDInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"ServiceRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) for ServiceRequest/{id} (POST Parameters)",
				"operationId": "serviceRequestCRDInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
		},
		"/MedicationRequest/$crd": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MedicationRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) evaluating prior-authorization and documentation requirements for a MedicationRequest",
				"operationId": "medicationRequestCRDTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
		},
		"/MedicationRequest/{id}/$crd": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) for MedicationRequest/{id}",
				"operationId": "medicationRequestCRDInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationRequest", "Coverage"},
				"summary":     "HL7 Da Vinci Coverage Requirements Discovery (CRD) for MedicationRequest/{id} (POST Parameters)",
				"operationId": "medicationRequestCRDInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with priorAuthRequired, documentationRequired, questionnaireCanonical, and ext-coverage-information"},
				},
			},
		},
		"/AdverseEvent/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"AdverseEvent", "DetectedIssue"},
				"summary":     "Evaluate pharmacovigilance WHO-UMC / Naranjo causality for an AdverseEvent",
				"operationId": "adverseEventEvaluateTypeGet",
				"parameters": []map[string]any{
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with causalityAssessment, suspectEntityCount, and DetectedIssue"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"AdverseEvent", "DetectedIssue"},
				"summary":     "Evaluate pharmacovigilance WHO-UMC / Naranjo causality for an AdverseEvent (POST)",
				"operationId": "adverseEventEvaluateTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with causalityAssessment, suspectEntityCount, and DetectedIssue"},
				},
			},
		},
		"/AdverseEvent/{id}/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"AdverseEvent", "DetectedIssue"},
				"summary":     "Evaluate pharmacovigilance WHO-UMC / Naranjo causality for AdverseEvent/{id}",
				"operationId": "adverseEventEvaluateInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with causalityAssessment, suspectEntityCount, and DetectedIssue"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"AdverseEvent", "DetectedIssue"},
				"summary":     "Evaluate pharmacovigilance WHO-UMC / Naranjo causality for AdverseEvent/{id} (POST)",
				"operationId": "adverseEventEvaluateInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with causalityAssessment, suspectEntityCount, and DetectedIssue"},
				},
			},
		},
		"/CarePlan/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"CarePlan", "Goal"},
				"summary":     "Evaluate CarePlan Goal targets and activity adherence against patient Observations",
				"operationId": "carePlanEvaluateTypeGet",
				"parameters": []map[string]any{
					{"name": "subject", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with goalsMet, goalsTotal, achievementStatus, and collection Bundle"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"CarePlan", "Goal"},
				"summary":     "Evaluate CarePlan Goal targets and activity adherence (POST)",
				"operationId": "carePlanEvaluateTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with goalsMet, goalsTotal, achievementStatus, and collection Bundle"},
				},
			},
		},
		"/CarePlan/{id}/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"CarePlan", "Goal"},
				"summary":     "Evaluate CarePlan/{id} Goal targets and activity adherence against patient Observations",
				"operationId": "carePlanEvaluateInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with goalsMet, goalsTotal, achievementStatus, and collection Bundle"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"CarePlan", "Goal"},
				"summary":     "Evaluate CarePlan/{id} Goal targets and activity adherence (POST)",
				"operationId": "carePlanEvaluateInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters with goalsMet, goalsTotal, achievementStatus, and collection Bundle"},
				},
			},
		},
		"/Patient/{id}/$immds-forecast": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationRecommendation"},
				"summary":     "HL7 Immunization Decision Support Forecast (ImmDS) evaluating vaccine history and ACIP/CDC forecast recommendations for Patient/{id}",
				"operationId": "patientImmDSForecastInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "assessmentDate", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing ImmunizationEvaluation and ImmunizationRecommendation resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationRecommendation"},
				"summary":     "HL7 Immunization Decision Support Forecast (ImmDS) for Patient/{id} (POST Parameters)",
				"operationId": "patientImmDSForecastInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing ImmunizationEvaluation and ImmunizationRecommendation resources"},
				},
			},
		},
		"/Patient/$immds-forecast": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationRecommendation"},
				"summary":     "HL7 Immunization Decision Support Forecast (ImmDS)",
				"operationId": "patientImmDSForecastTypeGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing ImmunizationEvaluation and ImmunizationRecommendation resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Immunization", "ImmunizationRecommendation"},
				"summary":     "HL7 Immunization Decision Support Forecast (ImmDS) (POST Parameters)",
				"operationId": "patientImmDSForecastTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing ImmunizationEvaluation and ImmunizationRecommendation resources"},
				},
			},
		},
		"/Claim/$gfe-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Claim", "ExplanationOfBenefit"},
				"summary":     "HL7 Da Vinci Patient Cost Transparency (PCT) Good Faith Estimate submission returning an Advanced Explanation of Benefits (AEOB) Bundle",
				"operationId": "claimGFESubmitTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing ExplanationOfBenefit (AEOB) and GFE Claim"},
				},
			},
		},
		"/Patient/{id}/$gfe": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient", "Claim", "ExplanationOfBenefit"},
				"summary":     "HL7 Da Vinci Patient Cost Transparency (PCT) Good Faith Estimate & AEOB for Patient/{id}",
				"operationId": "patientGFEInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing ExplanationOfBenefit (AEOB) and GFE Claim"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient", "Claim", "ExplanationOfBenefit"},
				"summary":     "HL7 Da Vinci Patient Cost Transparency (PCT) Good Faith Estimate & AEOB for Patient/{id} (POST)",
				"operationId": "patientGFEInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing ExplanationOfBenefit (AEOB) and GFE Claim"},
				},
			},
		},
		"/RiskAssessment/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"RiskAssessment"},
				"summary":     "Evaluate clinical ASCVD & LACE 30-day readmission RiskAssessment for a subject Patient",
				"operationId": "riskAssessmentEvaluateTypeGet",
				"parameters": []map[string]any{
					{"name": "subject", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "RiskAssessment resource with prediction probabilityDecimal and qualitativeRisk"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"RiskAssessment"},
				"summary":     "Evaluate clinical ASCVD & LACE 30-day readmission RiskAssessment (POST)",
				"operationId": "riskAssessmentEvaluateTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "RiskAssessment resource with prediction probabilityDecimal and qualitativeRisk"},
				},
			},
		},
		"/RiskAssessment/{id}/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"RiskAssessment"},
				"summary":     "Evaluate clinical ASCVD & LACE 30-day readmission RiskAssessment/{id}",
				"operationId": "riskAssessmentEvaluateInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "RiskAssessment resource with prediction probabilityDecimal and qualitativeRisk"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"RiskAssessment"},
				"summary":     "Evaluate clinical ASCVD & LACE 30-day readmission RiskAssessment/{id} (POST)",
				"operationId": "riskAssessmentEvaluateInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "RiskAssessment resource with prediction probabilityDecimal and qualitativeRisk"},
				},
			},
		},
		"/Composition/$document": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Composition"},
				"summary":     "Generate a FHIR Document Bundle (type: document) from a Composition by id (HL7 FHIR R4 Composition/$document)",
				"operationId": "compositionDocumentTypeGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "persist", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle with Composition as entry[0] and referenced clinical resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Composition"},
				"summary":     "Generate a FHIR Document Bundle (type: document) from an inline Composition or Parameters (POST)",
				"operationId": "compositionDocumentTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Document Bundle with Composition as entry[0] and referenced clinical resources"},
				},
			},
		},
		"/Group/{id}/$member-add": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Add an attributed member (Patient) with attributionPeriod to a Da Vinci Member Attribution (ATR) Group roster",
				"operationId": "groupATRMemberAddPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated Da Vinci ATR Group resource"},
				},
			},
		},
		"/Group/{id}/$member-remove": map[string]any{
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Mark an attributed member (Patient) inactive on a Da Vinci Member Attribution (ATR) Group roster",
				"operationId": "groupATRMemberRemovePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated Da Vinci ATR Group resource"},
				},
			},
		},
		"/Group/{id}/$confirm-attribution-list": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Confirm a Da Vinci Member Attribution (ATR) Group roster and return active/inactive member summary Parameters",
				"operationId": "groupATRConfirmAttributionListGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status=confirmed, activeMemberCount, inactiveMemberCount, and Group resource"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Group"},
				"summary":     "Confirm a Da Vinci Member Attribution (ATR) Group roster (POST)",
				"operationId": "groupATRConfirmAttributionListPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status=confirmed, activeMemberCount, inactiveMemberCount, and Group resource"},
				},
			},
		},
		"/MedicationKnowledge/$lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Look up Da Vinci PDex US Drug Formulary tier & copay details by RxNorm code",
				"operationId": "medicationKnowledgeLookupTypeGet",
				"parameters": []map[string]any{
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "MedicationKnowledge resource conforming to usdf-FormularyDrug profile"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Look up Da Vinci PDex US Drug Formulary tier & copay details (POST)",
				"operationId": "medicationKnowledgeLookupTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "MedicationKnowledge resource conforming to usdf-FormularyDrug profile"},
				},
			},
		},
		"/MedicationKnowledge/{id}/$lookup": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Look up Da Vinci PDex US Drug Formulary MedicationKnowledge/{id}",
				"operationId": "medicationKnowledgeLookupInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "MedicationKnowledge resource conforming to usdf-FormularyDrug profile"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationKnowledge"},
				"summary":     "Look up Da Vinci PDex US Drug Formulary MedicationKnowledge/{id} (POST)",
				"operationId": "medicationKnowledgeLookupInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "MedicationKnowledge resource conforming to usdf-FormularyDrug profile"},
				},
			},
		},
		"/MedicationRequest/$check-interactions": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationRequest"},
				"summary":     "Evaluate candidate RxNorm medication against patient AllergyIntolerance records and emit DetectedIssue (DALG) alerts",
				"operationId": "medicationRequestCheckInteractionsTypeGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "code", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing outcome, interactionCount, and DetectedIssue resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationRequest"},
				"summary":     "Evaluate candidate MedicationRequest against patient AllergyIntolerance records (POST)",
				"operationId": "medicationRequestCheckInteractionsTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing outcome, interactionCount, and DetectedIssue resources"},
				},
			},
		},
		"/MedicationRequest/{id}/$check-interactions": map[string]any{
			"get": map[string]any{
				"tags":        []string{"MedicationRequest"},
				"summary":     "Evaluate stored MedicationRequest/{id} against patient AllergyIntolerance records",
				"operationId": "medicationRequestCheckInteractionsInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing outcome, interactionCount, and DetectedIssue resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"MedicationRequest"},
				"summary":     "Evaluate stored MedicationRequest/{id} against patient AllergyIntolerance records (POST)",
				"operationId": "medicationRequestCheckInteractionsInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing outcome, interactionCount, and DetectedIssue resources"},
				},
			},
		},
		"/$process-notification": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MessageHeader", "Bundle"},
				"summary":     "Process an HL7 Da Vinci Unsolicited Notification Bundle (admit, discharge, transfer, order)",
				"operationId": "processNotificationSystemPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Acknowledgment Bundle (type: message) with response MessageHeader (code: ok)"},
				},
			},
		},
		"/MessageHeader/$process-notification": map[string]any{
			"post": map[string]any{
				"tags":        []string{"MessageHeader"},
				"summary":     "Process an HL7 Da Vinci Unsolicited Notification Bundle on MessageHeader (POST)",
				"operationId": "processNotificationTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Acknowledgment Bundle (type: message) with response MessageHeader (code: ok)"},
				},
			},
		},
		"/Patient/$ihe-pix": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "IHE PIXm (ITI-83) Patient Identifier Cross-Reference Lookup by sourceIdentifier and optional targetSystem",
				"operationId": "patientIHEPixTypeGet",
				"parameters": []map[string]any{
					{"name": "sourceIdentifier", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "targetSystem", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing targetId (Patient reference) and targetIdentifier entries"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "IHE PIXm (ITI-83) Patient Identifier Cross-Reference Lookup (POST)",
				"operationId": "patientIHEPixTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing targetId (Patient reference) and targetIdentifier entries"},
				},
			},
		},
		"/Patient/{id}/$ihe-pix": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "IHE PIXm (ITI-83) Patient Identifier Cross-Reference Lookup for Patient/{id}",
				"operationId": "patientIHEPixInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "targetSystem", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing targetId (Patient reference) and targetIdentifier entries"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Patient"},
				"summary":     "IHE PIXm (ITI-83) Patient Identifier Cross-Reference Lookup for Patient/{id} (POST)",
				"operationId": "patientIHEPixInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing targetId (Patient reference) and targetIdentifier entries"},
				},
			},
		},
		"/ServiceRequest/{id}/$collect-specimen": map[string]any{
			"post": map[string]any{
				"tags":        []string{"ServiceRequest", "Specimen"},
				"summary":     "Accession and persist a US Core Specimen linked to laboratory order ServiceRequest/{id}",
				"operationId": "serviceRequestCollectSpecimenPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Persisted US Core Specimen resource with accessionIdentifier"},
				},
			},
		},
		"/DiagnosticReport/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"DiagnosticReport"},
				"summary":     "Evaluate a DiagnosticReport and its linked Observation results for abnormal and critical panic values",
				"operationId": "diagnosticReportEvaluateTypeGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, abnormalCount, criticalCount, and DetectedIssue alerts"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"DiagnosticReport"},
				"summary":     "Evaluate a DiagnosticReport and its linked Observation results (POST)",
				"operationId": "diagnosticReportEvaluateTypePost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, abnormalCount, criticalCount, and DetectedIssue alerts"},
				},
			},
		},
		"/DiagnosticReport/{id}/$evaluate": map[string]any{
			"get": map[string]any{
				"tags":        []string{"DiagnosticReport"},
				"summary":     "Evaluate stored DiagnosticReport/{id} and its linked Observation results for abnormal and critical panic values",
				"operationId": "diagnosticReportEvaluateInstanceGet",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, abnormalCount, criticalCount, and DetectedIssue alerts"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"DiagnosticReport"},
				"summary":     "Evaluate stored DiagnosticReport/{id} and its linked Observation results (POST)",
				"operationId": "diagnosticReportEvaluateInstancePost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing status, abnormalCount, criticalCount, and DetectedIssue alerts"},
				},
			},
		},
		"/DiagnosticReport/{id}/$elr-submit": map[string]any{
			"post": map[string]any{
				"tags":        []string{"DiagnosticReport", "MessageHeader", "Bundle"},
				"summary":     "Submit a reportable laboratory DiagnosticReport as an HL7 Public Health Electronic Laboratory Reporting (ELR v1.0.0) message Bundle",
				"operationId": "diagnosticReportELRSubmitPost",
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Parameters containing reportable, elr-MessageHeader, and elr-message-bundle"},
				},
			},
		},
		"/Observation/$reportable-labs": map[string]any{
			"get": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "Query reportable laboratory Observations (HL7 Public Health ELR v1.0.0 / RCTC LOINC)",
				"operationId": "observationReportableLabsGet",
				"parameters": []map[string]any{
					{"name": "patient", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of reportable US Core Laboratory Result Observations"},
				},
			},
			"post": map[string]any{
				"tags":        []string{"Observation"},
				"summary":     "Query reportable laboratory Observations (POST Parameters)",
				"operationId": "observationReportableLabsPost",
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of reportable US Core Laboratory Result Observations"},
				},
			},
		},
	})
}
