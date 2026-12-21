package server

import (
	"net/http"
	"strings"
)

func (s *Server) dispatchTypeOpsIGs(w http.ResponseWriter, r *http.Request, parts []string) bool {
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$carin-bb" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$carin-bb")
		s.handleCarinBlueButton(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$carin-bb-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$carin-bb-summary")
		s.handleCarinBlueButton(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$ecr-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ecr-report")
		s.handlePublicHealthECR(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$ersd-lookup" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ersd-lookup")
		s.handlePublicHealthECR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$decease" {
		r.SetPathValue("tenant", parts[2])
		s.handlePatientVRDRDecease(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$mcode-summary")
		s.handleMCODEOncology(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Condition") && parts[4] == "$stage-cancer" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$stage-cancer")
		s.handleMCODEOncology(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$formulary-lookup" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$formulary-lookup")
		s.handleDaVinciDrugFormulary(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Coverage") && parts[4] == "$formulary-coverage" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$formulary-coverage")
		s.handleDaVinciDrugFormulary(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$iti-65" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$iti-65")
		s.handleIHEMHDExchange(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$iti-67" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$iti-67")
		s.handleIHEMHDExchange(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && (parts[4] == "$find-subject-variants" || parts[4] == "$find-subject-tx-implications") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", parts[4])
		s.handleClinicalGenomics(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-summary")
		s.handlePACIOPostAcute(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$pacio-assess" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-assess")
		s.handlePACIOPostAcute(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$nhsn-hai-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$nhsn-hai-report")
		s.handleNHSNHAISurveillance(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$nhsn-acute-care" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$nhsn-acute-care")
		s.handleNHSNHAISurveillance(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$rwd-cohort" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$rwd-cohort")
		s.handleVulcanClinicalResearch(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$enroll" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$enroll")
		s.handleVulcanClinicalResearch(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$birth-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$birth-report")
		s.handleVitalRecordsBFDR(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$bfdr-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$bfdr-summary")
		s.handleVitalRecordsBFDR(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ihe-pdqm" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ihe-pdqm")
		s.handleIHEPDQmAndITI68(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$ihe-iti-68" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ihe-iti-68")
		s.handleIHEPDQmAndITI68(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Endpoint") && parts[4] == "$fast-endpoint-query" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$fast-endpoint-query")
		s.handleFASTNationalDirectory(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Organization") && parts[4] == "$fast-verify" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$fast-verify")
		s.handleFASTNationalDirectory(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$physical-activity-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$physical-activity-summary")
		s.handlePhysicalActivityIG(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$physical-activity-referral" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$physical-activity-referral")
		s.handlePhysicalActivityIG(w, r)
		return true
	}
	if (strings.EqualFold(parts[3], "MedicinalProduct") || strings.EqualFold(parts[3], "MedicinalProductDefinition")) && parts[4] == "$epi-document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$epi-document")
		s.handleVulcanEPIAndRegulatory(w, r)
		return true
	}
	if r.Method == http.MethodPost && (strings.EqualFold(parts[3], "MedicinalProductAuthorization") || strings.EqualFold(parts[3], "RegulatedAuthorization")) && parts[4] == "$evaluate-authorization" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$evaluate-authorization")
		s.handleVulcanEPIAndRegulatory(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$elr-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$elr-submit")
		s.handlePublicHealthELR(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Observation") && parts[4] == "$reportable-labs" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$reportable-labs")
		s.handlePublicHealthELR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$adi-record" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$adi-record")
		s.handlePACIOAdvanceDirectives(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$adi-document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$adi-document")
		s.handlePACIOAdvanceDirectives(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ra-coding-gaps" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ra-coding-gaps")
		s.handleDaVinciRiskAdjustmentWave37(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$ra-remediate" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$ra-remediate")
		s.handleDaVinciRiskAdjustmentWave37(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$eicr-document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$eicr-document")
		s.handlePublicHealthEICRAndRR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[4] == "$rr-process" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$rr-process")
		s.handlePublicHealthEICRAndRR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-WriteData" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pdex-WriteData")
		s.handleDaVinciPDexAndFormularyWave38(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[4] == "$formulary-alternatives" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$formulary-alternatives")
		s.handleDaVinciPDexAndFormularyWave38(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$record-occupation" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$record-occupation")
		s.handleODHOccupationalHealth(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$odh-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$odh-summary")
		s.handleODHOccupationalHealth(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$cancer-registry-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$cancer-registry-report")
		s.handlePublicHealthCCRRAndMedMorph(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "PlanDefinition") && parts[4] == "$medmorph-kar" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$medmorph-kar")
		s.handlePublicHealthCCRRAndMedMorph(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$vbpr-performance" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vbpr-performance")
		s.handleDaVinciVBPR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$vbpr-attest" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vbpr-attest")
		s.handleDaVinciVBPR(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-cognitive-assess" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-cognitive-assess")
		s.handlePACIOCognitiveStatus(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-cognitive-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-cognitive-summary")
		s.handlePACIOCognitiveStatus(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Claim") && parts[4] == "$rtpbc-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$rtpbc-submit")
		s.handleCarinRTPBC(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ClaimResponse") && parts[4] == "$rtpbc-coverage" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$rtpbc-coverage")
		s.handleCarinRTPBC(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$idi-match" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$idi-match")
		s.handleFASTDigitalIdentity(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Person") && parts[4] == "$verify-identity" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$verify-identity")
		s.handleFASTDigitalIdentity(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Encounter") && parts[4] == "$pacio-timepoint" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-timepoint")
		s.handlePACIOReassessmentTimepoints(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Encounter") && parts[4] == "$pacio-timepoints" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-timepoints")
		s.handlePACIOReassessmentTimepoints(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$vrdr-document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vrdr-document")
		s.handlePublicHealthVRDRWave41(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$vrdr-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vrdr-submit")
		s.handlePublicHealthVRDRWave41(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-request" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$cdex-request")
		s.handleDaVinciCDexTaskRequestAndPoll(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-poll" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$cdex-poll")
		s.handleDaVinciCDexTaskRequestAndPoll(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-pfe-record" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-pfe-record")
		s.handlePACIOPFE(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-pfe-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pacio-pfe-summary")
		s.handlePACIOPFE(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$bfdr-document" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$bfdr-document")
		s.handlePublicHealthBFDRWave42(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && parts[4] == "$bfdr-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$bfdr-submit")
		s.handlePublicHealthBFDRWave42(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Communication") && parts[4] == "$cdex-submit-attachment" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$cdex-submit-attachment")
		s.handleDaVinciCDexWave42(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-questionnaire-request" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$cdex-questionnaire-request")
		s.handleDaVinciCDexWave42(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Procedure") && parts[4] == "$mcode-radiotherapy-record" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$mcode-radiotherapy-record")
		s.handleMCODERadiotherapyWave42(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-radiotherapy-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$mcode-radiotherapy-summary")
		s.handleMCODERadiotherapyWave42(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Immunization") && parts[4] == "$iis-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$iis-submit")
		s.handlePublicHealthIISWave43(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$iis-history" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$iis-history")
		s.handlePublicHealthIISWave43(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "Bundle") && (parts[4] == "$cdex-sign" || parts[4] == "$cdex-verify-signature") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", parts[4])
		s.handleDaVinciCDexSignatureWave43(w, r)
		return true
	}
	if r.Method == http.MethodPost && strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$mcode-genomics-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$mcode-genomics-report")
		s.handleMCODEGenomicsWave43(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-genomics-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$mcode-genomics-summary")
		s.handleMCODEGenomicsWave43(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "DiagnosticReport") && parts[4] == "$nbs-submit" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$nbs-submit")
		s.handlePublicHealthNBSWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nbs-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$nbs-summary")
		s.handlePublicHealthNBSWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$pct-aeob-summary" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pct-aeob-summary")
		s.handleDaVinciPCTWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Task") && parts[4] == "$pct-gfe-coordination" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$pct-gfe-coordination")
		s.handleDaVinciPCTWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "AdverseEvent") && parts[4] == "$vulcan-icsr-report" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vulcan-icsr-report")
		s.handleVulcanICSRAndSOAWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$vulcan-soa-timeline" {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("op", "$vulcan-soa-timeline")
		s.handleVulcanICSRAndSOAWave44(w, r)
		return true
	}
	if strings.EqualFold(parts[3], "Bundle") && parts[4] == "$ecr-submit" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthECRWave45(w, r, "ecr-submit")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ecr-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthECRWave45(w, r, "ecr-summary")
		return true
	}
	if strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$sdoh-assess" {
		r.SetPathValue("tenant", parts[2])
		s.handleGravitySDOHWave45(w, r, "sdoh-assess")
		return true
	}
	if strings.EqualFold(parts[3], "Task") && parts[4] == "$sdoh-fulfill" {
		r.SetPathValue("tenant", parts[2])
		s.handleGravitySDOHWave45(w, r, "sdoh-fulfill")
		return true
	}
	if strings.EqualFold(parts[3], "ResearchSubject") && parts[4] == "$vulcan-esource-extract" {
		r.SetPathValue("tenant", parts[2])
		s.handleVulcanESourceWave45(w, r, "vulcan-esource-extract")
		return true
	}
	if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$vulcan-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleVulcanESourceWave45(w, r, "vulcan-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$elr-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthELRAndCCRRWave46(w, r, "elr-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Bundle") && parts[4] == "$cancer-registry-submit" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthELRAndCCRRWave46(w, r, "cancer-registry-submit")
		return true
	}
	if strings.EqualFold(parts[3], "ExplanationOfBenefit") && parts[4] == "$carin-bb-claims" {
		r.SetPathValue("tenant", parts[2])
		s.handleCARINBBAndRTPBCWave46(w, r, "carin-bb-claims")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$rtpbc-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleCARINBBAndRTPBCWave46(w, r, "rtpbc-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Composition") && parts[4] == "$pacio-toc-bundle" {
		r.SetPathValue("tenant", parts[2])
		s.handlePACIOTOCAndADIWave46(w, r, "pacio-toc-bundle")
		return true
	}
	if strings.EqualFold(parts[3], "Consent") && parts[4] == "$adi-verify" {
		r.SetPathValue("tenant", parts[2])
		s.handlePACIOTOCAndADIWave46(w, r, "adi-verify")
		return true
	}
	if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$nhsn-aur-submit" {
		r.SetPathValue("tenant", parts[2])
		s.handleNHSNHAIAURWave47(w, r, "nhsn-aur-submit")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nhsn-hai-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleNHSNHAIAURWave47(w, r, "nhsn-hai-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-trial-match" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeXMCODEWave47(w, r, "mcode-trial-match")
		return true
	}
	if strings.EqualFold(parts[3], "Observation") && parts[4] == "$mcode-disease-status" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeXMCODEWave47(w, r, "mcode-disease-status")
		return true
	}
	if strings.EqualFold(parts[3], "OrganizationAffiliation") && parts[4] == "$fast-network-query" {
		r.SetPathValue("tenant", parts[2])
		s.handleFASTNDHNetworkWave47(w, r, "fast-network-query")
		return true
	}
	if strings.EqualFold(parts[3], "HealthcareService") && parts[4] == "$fast-attest" {
		r.SetPathValue("tenant", parts[2])
		s.handleFASTNDHNetworkWave47(w, r, "fast-attest")
		return true
	}
	if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$ra-evaluate-risk" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciRAAndCDexWave49(w, r, "ra-evaluate-risk")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$ra-coding-gap-report" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciRAAndCDexWave49(w, r, "ra-coding-gap-report")
		return true
	}
	if strings.EqualFold(parts[3], "Task") && parts[4] == "$cdex-submit-attachment" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciRAAndCDexWave49(w, r, "cdex-submit-attachment")
		return true
	}
	if strings.EqualFold(parts[3], "Measure") && parts[4] == "$nhsn-dqm-evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleNHSNDQMWave49(w, r, "nhsn-dqm-evaluate")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$nhsn-ach-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleNHSNDQMWave49(w, r, "nhsn-ach-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$dtr-questionnaire-package" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciBurdenReductionWave50(w, r, "dtr-questionnaire-package")
		return true
	}
	if strings.EqualFold(parts[3], "Claim") && parts[4] == "$pas-inquire" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciBurdenReductionWave50(w, r, "pas-inquire")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$burden-reduction-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciBurdenReductionWave50(w, r, "burden-reduction-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$mcode-trial-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeXMCODEWave47(w, r, "mcode-trial-summary")
		return true
	}
	if strings.EqualFold(parts[3], "VerificationResult") && parts[4] == "$ndh-verify" {
		r.SetPathValue("tenant", parts[2])
		s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-verify")
		return true
	}
	if strings.EqualFold(parts[3], "Organization") && parts[4] == "$ndh-directory-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleFASTNDHVerifyAndDirectoryWave50(w, r, "ndh-directory-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Group") && parts[4] == "$confirm-attribution-list" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciATRWave51(w, r, "confirm-attribution-list")
		return true
	}
	if strings.EqualFold(parts[3], "Group") && parts[4] == "$atr-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciATRWave51(w, r, "atr-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Observation") && parts[4] == "$pacio-splasch-record" {
		r.SetPathValue("tenant", parts[2])
		s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-record")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pacio-splasch-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePACIOSPLASCHWave51(w, r, "pacio-splasch-summary")
		return true
	}
	if strings.EqualFold(parts[3], "ResearchStudy") && parts[4] == "$vulcan-rwd-cohort" {
		r.SetPathValue("tenant", parts[2])
		s.handleVulcanRWDWave51(w, r, "vulcan-rwd-cohort")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$vulcan-rwd-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleVulcanRWDWave51(w, r, "vulcan-rwd-summary")
		return true
	}
	if strings.EqualFold(parts[3], "MeasureReport") && parts[4] == "$saner-report-capacity" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthSANERWave52(w, r, "saner-report-capacity")
		return true
	}
	if strings.EqualFold(parts[3], "Location") && parts[4] == "$saner-capacity-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handlePublicHealthSANERWave52(w, r, "saner-capacity-summary")
		return true
	}
	if strings.EqualFold(parts[3], "ServiceRequest") && parts[4] == "$codex-rttd-plan" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeXRTTDWave52(w, r, "codex-rttd-plan")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$codex-rttd-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleCodeXRTTDWave52(w, r, "codex-rttd-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Consent") && parts[4] == "$sdoh-consent-record" {
		r.SetPathValue("tenant", parts[2])
		s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-consent-record")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$sdoh-care-bundle" {
		r.SetPathValue("tenant", parts[2])
		s.handleGravitySDOHConsentAndCareWave52(w, r, "sdoh-care-bundle")
		return true
	}
	if strings.EqualFold(parts[3], "Organization") && parts[4] == "$udap-register" {
		r.SetPathValue("tenant", parts[2])
		s.handleUDAPSecurityWave54(w, r, "udap-register")
		return true
	}
	if strings.EqualFold(parts[3], "Organization") && parts[4] == "$udap-trust-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleUDAPSecurityWave54(w, r, "udap-trust-summary")
		return true
	}
	if strings.EqualFold(parts[3], "Group") && parts[4] == "$pdex-provider-member-match" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-member-match")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-provider-everything" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciPDexProviderAccessWave54(w, r, "pdex-provider-everything")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-payer-exchange" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-exchange")
		return true
	}
	if strings.EqualFold(parts[3], "Patient") && parts[4] == "$pdex-payer-summary" {
		r.SetPathValue("tenant", parts[2])
		s.handleDaVinciPDexPayerExchangeWave54(w, r, "pdex-payer-summary")
		return true
	}
	if strings.EqualFold(parts[3], "TestScript") && parts[4] == "$evaluate" {
		r.SetPathValue("tenant", parts[2])
		s.handleTestScriptEvaluate(w, r)
		return true
	}
	if r.Method == http.MethodPost && parts[4] == "$convert" && !strings.HasPrefix(parts[3], "$") {
		r.SetPathValue("tenant", parts[2])
		r.SetPathValue("resourceType", parts[3])
		s.handleResourceConvert(w, r)
		return true
	}
	return false
}
