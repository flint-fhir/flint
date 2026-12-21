package server

import (
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/store"
)

func (s *Server) dispatchInstanceOpsCore(w http.ResponseWriter, r *http.Request, parts []string, isGetOrHead bool) bool {
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$sdoh-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientSDOHSummary(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Consent") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleConsentEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Group") && parts[5] == "$davinci-data-export" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleDaVinciDataExport(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && (parts[5] == "$transfer" || parts[5] == "$discharge") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		r.SetPathValue("op", parts[5])
		s.handleEncounterADTOps(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationRequest") && parts[5] == "$dispense" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleMedicationRequestDispense(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ihe-pix" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientIHEPix(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ServiceRequest") && parts[5] == "$collect-specimen" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleServiceRequestCollectSpecimen(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DiagnosticReport") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleDiagnosticReportEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Group") && (parts[5] == "$member-add" || parts[5] == "$member-remove" || parts[5] == "$confirm-attribution-list") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		r.SetPathValue("op", parts[5])
		s.handleGroupATRMember(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[5] == "$lookup" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "MedicationKnowledge")
		r.SetPathValue("id", parts[4])
		s.handleMedicationKnowledgeAndInteractions(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationRequest") && parts[5] == "$check-interactions" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "MedicationRequest")
		r.SetPathValue("id", parts[4])
		s.handleMedicationKnowledgeAndInteractions(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ChargeItem") && parts[5] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleChargeItemApply(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "StructureMap") && parts[5] == "$transform" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleStructureMapTransform(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[5] == "$hold" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleAppointmentHold(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Appointment") && parts[5] == "$book" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleAppointmentBook(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "StructureDefinition") && parts[5] == "$snapshot" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleStructureDefinitionSnapshot(w, r)
		return true
	}
	if parts[5] == "$everything" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handlePatientEverything(w, r)
		return true
	}
	if r.Method == http.MethodPost && parts[5] == "$reindex" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleReindex(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "PlanDefinition") && parts[5] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePlanDefinitionApply(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ActivityDefinition") && parts[5] == "$apply" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleActivityDefinitionApply(w, r)
		return true
	}
	if parts[5] == "$validate" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleValidate(w, r)
		return true
	}
	if parts[5] == "$diff" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleDiff(w, r)
		return true
	}
	if parts[5] == "$graph" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleResourceGraph(w, r)
		return true
	}
	if r.Method == http.MethodPost && parts[5] == "$expunge" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleExpunge(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$purge" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Patient")
		r.SetPathValue("id", parts[4])
		s.handlePatientPurge(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && parts[5] == "$status" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		r.SetPathValue("id", parts[4])
		s.handleSubscriptionStatus(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && parts[5] == "$events" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		r.SetPathValue("id", parts[4])
		s.handleSubscriptionEvents(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Subscription") && (parts[5] == "$bind-ws" || parts[5] == "$get-ws-binding-token") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", "Subscription")
		r.SetPathValue("id", parts[4])
		s.handleSubscriptionBindWS(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[5] == "$data-requirements" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleDataRequirements(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[5] == "$submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCoverageEligibilitySubmit(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[5] == "$submit-attachment" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCDexSubmitAttachment(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Library") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleLibraryEvaluate(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards-issue" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientHealthCardsIssue(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$shlink" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientSHLinkIssue(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$shlink-revoke" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientSHLinkRevoke(w, r)
		return true
	}
	if isGetOrHead && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards.smart-health-card" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientSmartHealthCardDownload(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pathology-exchange-bundle" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientPathologyExchangeBundle(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$home-lab-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientHomeLabReport(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$pcde" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientPCDE(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ResearchStudy") && parts[5] == "$evaluate-eligibility" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleResearchStudyEvaluateEligibility(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[5] == "$predetermine" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleClaimPredetermine(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[5] == "$evaluate-risk-condition-category" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleMeasureEvaluateRiskConditionCategory(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Schedule") && parts[5] == "$find" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleScheduleFind(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[5] == "$crd" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleOrderCRD(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "AdverseEvent") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleAdverseEventEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CarePlan") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCarePlanEvaluate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$immds-forecast" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientImmDSForecast(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$gfe" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleGFESubmit(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "RiskAssessment") && parts[5] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleRiskAssessmentEvaluate(w, r)
		return true
	}
	if parts[5] == "$fhirpath" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleFHIRPath(w, r)
		return true
	}
	if r.Method == http.MethodGet && parts[5] == "$provenance" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		r.SetPathValue("id", parts[4])
		s.handleResourceProvenance(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientSummary(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[5] == "$ccda" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handlePatientCCDA(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[5] == "$document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCompositionDocument(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$populate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleQuestionnairePopulate(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$package" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleQuestionnairePackage(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$questionnaire-package" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleDTRQuestionnairePackageOp(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$next-question" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleDTRNextQuestion(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$log-questionnaire-errors" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleDTRLogQuestionnaireErrors(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Claim") && parts[5] == "$inquire" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleClaimInquire(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[5] == "$extract" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleQuestionnaireResponseExtract(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[5] == "$evaluate-measure" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleEvaluateMeasure(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[5] == "$collect-data" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleMeasureCollectData(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Measure") && parts[5] == "$submit-data" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleMeasureSubmitData(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Group") && parts[5] == "$add" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleGroupAdd(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Group") && parts[5] == "$remove" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleGroupRemove(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[5] == "$care-gaps" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCareGaps(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$expand" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleValueSetExpand(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$validate-code" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleValueSetValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ValueSet") && parts[5] == "$batch-validate-code" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleValueSetBatchValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$lookup" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCodeSystemLookup(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$validate-code" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCodeSystemValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$batch-validate-code" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCodeSystemBatchValidateCode(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$subsumes" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCodeSystemSubsumes(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "CodeSystem") && parts[5] == "$find-matches" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleCodeSystemFindMatches(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ConceptMap") && parts[5] == "$translate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("id", parts[4])
		s.handleConceptMapTranslate(w, r)
		return true
	}
	if isGetOrHead && parts[3] == "$export-file" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("jobId", parts[4])
		r.SetPathValue("fileName", parts[5])
		s.handleExportFile(w, r)
		return true
	}
	if parts[3] == "cds-services" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("serviceId", parts[4])
		switch parts[5] {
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
	if isGetOrHead && store.IsCompartmentType(parts[3]) && !strings.HasPrefix(parts[5], "$") && parts[5] != "_history" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("compartmentType", store.CanonicalCompartmentType(parts[3]))
		r.SetPathValue("compartmentId", parts[4])
		r.SetPathValue("patientId", parts[4])
		r.SetPathValue("resourceType", parts[5])
		s.handleCompartmentSearch(w, r)
		return true
	}
	return false
}
