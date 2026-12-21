package server

import (
	"net/http"
	"strings"
)

func (s *Server) dispatchTypeOpsCore(w http.ResponseWriter, r *http.Request, parts []string, isGetOrHead bool) bool {
	if parts[2] == "cds-services" {
		r.SetPathValue("serviceId", parts[3])
		switch parts[4] {
		case "$dsi-attributes":
			s.handleCDSServiceDSIAttributes(w, r)
			return true
		case "feedback":
			if r.Method == http.MethodPost {
				s.handleCDSServiceFeedback(w, r)
				return true
			}
		}
	}
	if isGetOrHead && parts[4] == "_history" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handleInstanceHistory(w, r)
		return true
	}
	if isGetOrHead && parts[4] == "$meta" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handleMeta(w, r)
		return true
	}
	if r.Method == http.MethodPost && parts[3] == "cds-services" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("serviceId", parts[4])
		s.handleCDSServiceInvoke(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "AuditEvent") && parts[4] == "$verify-integrity" {
		r.SetPathValue("tenant", parts[2])
		s.handleAuditVerifyIntegrity(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$member-match" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientMemberMatch(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$merge" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientMerge(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Observation") && parts[4] == "$lastn" {
		r.SetPathValue("tenant", parts[2])
		s.handleObservationLastN(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Observation") && parts[4] == "$stats" {
		r.SetPathValue("tenant", parts[2])
		s.handleObservationStats(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$run" {
		r.SetPathValue("tenant", parts[2])
		s.handleViewDefinitionRun(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$export" {
		r.SetPathValue("tenant", parts[2])
		s.handleViewDefinitionExport(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ViewDefinition") && parts[4] == "$sql" {
		r.SetPathValue("tenant", parts[2])
		s.handleViewDefinitionSQL(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$submit" {
		r.SetPathValue("tenant", parts[2])
		s.handleClaimSubmit(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Claim") && parts[4] == "$inquire" {
		r.SetPathValue("tenant", parts[2])
		s.handleClaimInquire(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$evaluate-measure" {
		r.SetPathValue("tenant", parts[2])
		s.handleEvaluateMeasure(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$care-gaps" {
		r.SetPathValue("tenant", parts[2])
		s.handleCareGaps(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$collect-data" {
		r.SetPathValue("tenant", parts[2])
		s.handleMeasureCollectData(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Measure") && parts[4] == "$submit-data" {
		r.SetPathValue("tenant", parts[2])
		s.handleMeasureSubmitData(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$expand" {
		r.SetPathValue("tenant", parts[2])
		s.handleValueSetExpand(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$validate-code" {
		r.SetPathValue("tenant", parts[2])
		s.handleValueSetValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[4] == "$batch-validate-code" {
		r.SetPathValue("tenant", parts[2])
		s.handleValueSetBatchValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$lookup" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeSystemLookup(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$validate-code" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeSystemValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$batch-validate-code" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeSystemBatchValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$subsumes" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeSystemSubsumes(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[4] == "$find-matches" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeSystemFindMatches(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$translate" {
		r.SetPathValue("tenant", parts[2])
		s.handleConceptMapTranslate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$docref" {
		r.SetPathValue("tenant", parts[2])
		s.handleDocumentReferenceDocref(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientSummary(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ccda" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientCCDA(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$populate" {
		r.SetPathValue("tenant", parts[2])
		s.handleQuestionnairePopulate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$package" {
		r.SetPathValue("tenant", parts[2])
		s.handleQuestionnairePackage(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$questionnaire-package" {
		r.SetPathValue("tenant", parts[2])
		s.handleDTRQuestionnairePackageOp(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$next-question" {
		r.SetPathValue("tenant", parts[2])
		s.handleDTRNextQuestion(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$log-questionnaire-errors" {
		r.SetPathValue("tenant", parts[2])
		s.handleDTRLogQuestionnaireErrors(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$extract" {
		r.SetPathValue("tenant", parts[2])
		s.handleQuestionnaireResponseExtract(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && parts[4] == "$status" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		s.handleSubscriptionStatus(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && parts[4] == "$events" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		s.handleSubscriptionEvents(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && (parts[4] == "$bind-ws" || parts[4] == "$get-ws-binding-token") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		s.handleSubscriptionBindWS(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$closure" {
		r.SetPathValue("tenant", parts[2])
		s.handleClosure(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[4] == "$data-requirements" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handleDataRequirements(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[4] == "$submit" {
		r.SetPathValue("tenant", parts[2])
		s.handleCoverageEligibilitySubmit(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "GraphDefinition") && parts[4] == "$graph" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "GraphDefinition")
		s.handleResourceGraph(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$submit-attachment" {
		r.SetPathValue("tenant", parts[2])
		s.handleCDexSubmitAttachment(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Library") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleLibraryEvaluate(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$health-cards-issue" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientHealthCardsIssue(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$shlink" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientSHLinkIssue(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pathology-exchange-bundle" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientPathologyExchangeBundle(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$home-lab-report" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientHomeLabReport(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pcde" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientPCDE(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$evaluate-eligibility" {
		r.SetPathValue("tenant", parts[2])
		s.handleResearchStudyEvaluateEligibility(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$predetermine" {
		r.SetPathValue("tenant", parts[2])
		s.handleClaimPredetermine(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$evaluate-risk-condition-category" {
		r.SetPathValue("tenant", parts[2])
		s.handleMeasureEvaluateRiskConditionCategory(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Schedule") && parts[4] == "$find" {
		r.SetPathValue("tenant", parts[2])
		s.handleScheduleFind(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[4] == "$crd" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handleOrderCRD(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "AdverseEvent") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleAdverseEventEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CarePlan") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleCarePlanEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$immds-forecast" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientImmDSForecast(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "Claim") && parts[4] == "$gfe-submit") || (strings.EqualFold(parts[3], "Patient") && parts[4] == "$gfe") {
		r.SetPathValue("tenant", parts[2])
		s.handleGFESubmit(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "RiskAssessment") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleRiskAssessmentEvaluate(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "Patient") || strings.EqualFold(parts[3], "Encounter") || strings.EqualFold(parts[3], "Group")) && parts[4] == "$everything" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handlePatientEverything(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		s.handlePlanDefinitionApply(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ActivityDefinition") && parts[4] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		s.handleActivityDefinitionApply(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Appointment") && parts[4] == "$find" {
		r.SetPathValue("tenant", parts[2])
		s.handleAppointmentFind(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[4] == "$hold" {
		r.SetPathValue("tenant", parts[2])
		s.handleAppointmentHold(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[4] == "$book" {
		r.SetPathValue("tenant", parts[2])
		s.handleAppointmentBook(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "CapabilityStatement") || strings.EqualFold(parts[3], "metadata")) && parts[4] == "$subset" {
		r.SetPathValue("tenant", parts[2])
		s.handleCapabilityStatementSubset(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "CapabilityStatement") || strings.EqualFold(parts[3], "metadata")) && parts[4] == "$implements" {
		r.SetPathValue("tenant", parts[2])
		s.handleCapabilityStatementImplements(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "StructureDefinition") && parts[4] == "$snapshot" {
		r.SetPathValue("tenant", parts[2])
		s.handleStructureDefinitionSnapshot(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MessageHeader") && parts[4] == "$process-message" {
		r.SetPathValue("tenant", parts[2])
		s.handleProcessMessage(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "StructureMap") && parts[4] == "$transform" {
		r.SetPathValue("tenant", parts[2])
		s.handleStructureMapTransform(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "NamingSystem") && parts[4] == "$preferred-id" {
		r.SetPathValue("tenant", parts[2])
		s.handleNamingSystemPreferredID(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "List") && parts[4] == "$find" {
		r.SetPathValue("tenant", parts[2])
		s.handleListFind(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ChargeItem") && parts[4] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		s.handleChargeItemApply(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$document" {
		r.SetPathValue("tenant", parts[2])
		s.handleCompositionDocumentType(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$lookup" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "MedicationKnowledge")
		s.handleMedicationKnowledgeAndInteractions(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationRequest") && parts[4] == "$check-interactions" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "MedicationRequest")
		s.handleMedicationKnowledgeAndInteractions(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MessageHeader") && parts[4] == "$process-notification" {
		r.SetPathValue("tenant", parts[2])
		s.handleProcessNotification(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ihe-pix" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientIHEPix(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$collect-specimen" {
		r.SetPathValue("tenant", parts[2])
		s.handleServiceRequestCollectSpecimen(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleDiagnosticReportEvaluate(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$bulk-member-match" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientBulkMemberMatch(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$admit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$admit")
		s.handleEncounterADTOps(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationRequest") && parts[4] == "$dispense" {
		r.SetPathValue("tenant", parts[2])
		s.handleMedicationRequestDispense(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "PractitionerRole") && parts[4] == "$find-providers") || (strings.EqualFold(parts[3], "HealthcareService") && parts[4] == "$find-services") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handlePlanNetDirectory(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$sdoh-referral" {
		r.SetPathValue("tenant", parts[2])
		s.handleGravitySDOHReferral(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$sdoh-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientSDOHSummary(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Consent") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleConsentEvaluate(w, r)
		return true
	}
	return false
}
