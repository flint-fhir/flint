package server

import (
	"net/http"
	"strings"
)

func isSubscriptionsWSUpgrade(r *http.Request, parts []string) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	if len(parts) == 3 && parts[0] == "fhir" && parts[1] == "r4" && parts[2] == "$subscriptions-ws" {
		return true
	}
	if len(parts) == 4 && parts[0] == "fhir" && parts[1] == "r4" && parts[3] == "$subscriptions-ws" {
		return true
	}
	return false
}

func isUnauthenticatedAllowedEndpoint(r *http.Request, parts []string) bool {
	if r == nil || len(parts) < 4 || parts[0] != "fhir" || parts[1] != "r4" {
		return false
	}
	isGetOrHead := r.Method == http.MethodGet || r.Method == http.MethodHead
	if isGetOrHead {
		if len(parts) == 4 && (parts[3] == "$bulk-publish" || parts[3] == "$uds-plus-manifest") {
			return true
		}
		if len(parts) == 5 && (parts[3] == "$bulk-publish-file" || parts[3] == "$uds-plus-ndjson" || parts[3] == "$uds-plus-resource") {
			return true
		}
		if len(parts) == 6 && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards.smart-health-card" {
			return true
		}
	}
	if r.Method == http.MethodPost {
		if len(parts) == 5 && strings.EqualFold(parts[3], "Patient") && parts[4] == "$health-cards-issue" {
			return true
		}
		if len(parts) == 6 && strings.EqualFold(parts[3], "Patient") && parts[5] == "$health-cards-issue" {
			return true
		}
	}
	return false
}

func isSubscriptionOpName(op string) bool {
	return op == "$status" || op == "$events" || op == "$bind-ws" || op == "$get-ws-binding-token"
}

func isTerminologyOp(parts []string) bool {
	if len(parts) == 5 {
		return (strings.EqualFold(parts[3], "ValueSet") && (parts[4] == "$expand" || parts[4] == "$validate-code")) ||
			(strings.EqualFold(parts[3], "CodeSystem") && (parts[4] == "$lookup" || parts[4] == "$validate-code" || parts[4] == "$subsumes" || parts[4] == "$find-matches")) ||
			(strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$translate")
	}
	if len(parts) == 6 {
		return (strings.EqualFold(parts[3], "ValueSet") && (parts[5] == "$expand" || parts[5] == "$validate-code")) ||
			(strings.EqualFold(parts[3], "CodeSystem") && (parts[5] == "$lookup" || parts[5] == "$validate-code" || parts[5] == "$subsumes" || parts[5] == "$find-matches")) ||
			(strings.EqualFold(parts[3], "ConceptMap") && parts[5] == "$translate")
	}
	return false
}

func isMeasureOp(parts []string) bool {
	if len(parts) == 5 {
		return strings.EqualFold(parts[3], "Measure") && (parts[4] == "$evaluate-measure" || parts[4] == "$care-gaps")
	}
	if len(parts) == 6 {
		return strings.EqualFold(parts[3], "Measure") && (parts[5] == "$evaluate-measure" || parts[5] == "$care-gaps")
	}
	return false
}

func isQuestionnairePopulateOp(parts []string) bool {
	if len(parts) == 5 {
		return strings.EqualFold(parts[3], "Questionnaire") && parts[4] == "$populate"
	}
	if len(parts) == 6 {
		return strings.EqualFold(parts[3], "Questionnaire") && parts[5] == "$populate"
	}
	return false
}

func isQuestionnaireExtractOp(parts []string) bool {
	if len(parts) == 5 {
		return strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[4] == "$extract"
	}
	if len(parts) == 6 {
		return strings.EqualFold(parts[3], "QuestionnaireResponse") && parts[5] == "$extract"
	}
	return false
}

func isPlanApplyOp(parts []string) bool {
	if len(parts) == 4 {
		return parts[3] == "$closure" || parts[3] == "$data-requirements" || parts[3] == "$fhirpath" || parts[3] == "$process-message" || parts[3] == "$process-notification" || parts[3] == "$davinci-data-export" || parts[3] == "$convert" || parts[3] == "$submit-attachment" || parts[3] == "$iti-65" || parts[3] == "$ingest-hl7v2" || parts[3] == "$import-ccda"
	}
	if len(parts) == 5 {
		if parts[4] == "$convert" {
			return true
		}
		if strings.EqualFold(parts[3], "Bundle") && (parts[4] == "$iti-65" || parts[4] == "$vrdr-submit" || parts[4] == "$bfdr-submit" || parts[4] == "$cdex-sign" || parts[4] == "$cdex-verify-signature" || parts[4] == "$ecr-submit" || parts[4] == "$cancer-registry-submit") {
			return true
		}
		if strings.EqualFold(parts[3], "Immunization") && parts[4] == "$iis-submit" {
			return true
		}
		if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$iti-67" {
			return true
		}
		if strings.EqualFold(parts[3], "Condition") && parts[4] == "$stage-cancer" {
			return true
		}
		if strings.EqualFold(parts[3], "Procedure") && parts[4] == "$mcode-radiotherapy-record" {
			return true
		}
		if strings.EqualFold(parts[3], "Coverage") && parts[4] == "$formulary-coverage" {
			return true
		}
		if strings.EqualFold(parts[3], "Task") && (parts[4] == "$submit-attachment" || parts[4] == "$cdex-request" || parts[4] == "$cdex-poll" || parts[4] == "$cdex-questionnaire-request" || parts[4] == "$pct-gfe-coordination" || parts[4] == "$sdoh-fulfill" || parts[4] == "$cdex-submit-attachment") {
			return true
		}
		if strings.EqualFold(parts[3], "Library") && parts[4] == "$evaluate" {
			return true
		}
		if (strings.EqualFold(parts[3], "Patient") || strings.EqualFold(parts[3], "Encounter") || strings.EqualFold(parts[3], "Group")) && parts[4] == "$everything" {
			return true
		}
		if strings.EqualFold(parts[3], "Encounter") && (parts[4] == "$admit" || parts[4] == "$ecr-report" || parts[4] == "$nhsn-hai-report" || parts[4] == "$pacio-timepoint" || parts[4] == "$pacio-timepoints") {
			return true
		}
		if strings.EqualFold(parts[3], "QuestionnaireResponse") && (parts[4] == "$pacio-assess" || parts[4] == "$sdoh-assess") {
			return true
		}
		if (strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "ChargeItem")) && parts[4] == "$apply" {
			return true
		}
		if strings.EqualFold(parts[3], "PlanDefinition") && (parts[4] == "$ersd-lookup" || parts[4] == "$medmorph-kar") {
			return true
		}
		if strings.EqualFold(parts[3], "ExplanationOfBenefit") && (parts[4] == "$carin-bb-summary" || parts[4] == "$pct-aeob-summary" || parts[4] == "$carin-bb-claims") {
			return true
		}
		if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[4] == "$data-requirements" {
			return true
		}
		if strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[4] == "$submit" {
			return true
		}
		if strings.EqualFold(parts[3], "GraphDefinition") && parts[4] == "$graph" {
			return true
		}
		if strings.EqualFold(parts[3], "ConceptMap") && parts[4] == "$closure" {
			return true
		}
		if strings.EqualFold(parts[3], "Measure") && (parts[4] == "$collect-data" || parts[4] == "$submit-data" || parts[4] == "$evaluate-risk-condition-category" || parts[4] == "$nhsn-acute-care" || parts[4] == "$nhsn-dqm-evaluate") {
			return true
		}
		if strings.EqualFold(parts[3], "Observation") && (parts[4] == "$lastn" || parts[4] == "$stats" || parts[4] == "$reportable-labs" || parts[4] == "$mcode-disease-status" || parts[4] == "$pacio-splasch-record") {
			return true
		}
		if strings.EqualFold(parts[3], "DiagnosticReport") && (parts[4] == "$elr-submit" || parts[4] == "$mcode-genomics-report" || parts[4] == "$nbs-submit") {
			return true
		}
		if strings.EqualFold(parts[3], "MeasureReport") && (parts[4] == "$ra-remediate" || parts[4] == "$vbpr-performance" || parts[4] == "$vbpr-attest" || parts[4] == "$nhsn-aur-submit" || parts[4] == "$ra-evaluate-risk" || parts[4] == "$saner-report-capacity") {
			return true
		}
		if strings.EqualFold(parts[3], "Location") && parts[4] == "$saner-capacity-summary" {
			return true
		}
		if strings.EqualFold(parts[3], "Communication") && (parts[4] == "$rr-process" || parts[4] == "$cdex-submit-attachment") {
			return true
		}
		if strings.EqualFold(parts[3], "Patient") && (parts[4] == "$merge" || parts[4] == "$shlink" || parts[4] == "$ccda" || parts[4] == "$health-cards-issue" || parts[4] == "$pathology-exchange-bundle" || parts[4] == "$home-lab-report" || parts[4] == "$pcde" || parts[4] == "$immds-forecast" || parts[4] == "$gfe" || parts[4] == "$ihe-pix" || parts[4] == "$bulk-member-match" || parts[4] == "$sdoh-summary" || parts[4] == "$carin-bb" || parts[4] == "$decease" || parts[4] == "$mcode-summary" || parts[4] == "$find-subject-variants" || parts[4] == "$find-subject-tx-implications" || parts[4] == "$pacio-summary" || parts[4] == "$birth-report" || parts[4] == "$ihe-pdqm" || parts[4] == "$physical-activity-summary" || parts[4] == "$adi-record" || parts[4] == "$ra-coding-gaps" || parts[4] == "$pdex-WriteData" || parts[4] == "$record-occupation" || parts[4] == "$odh-summary" || parts[4] == "$cancer-registry-report" || parts[4] == "$pacio-cognitive-assess" || parts[4] == "$pacio-cognitive-summary" || parts[4] == "$idi-match" || parts[4] == "$pacio-pfe-record" || parts[4] == "$pacio-pfe-summary" || parts[4] == "$mcode-radiotherapy-summary" || parts[4] == "$iis-history" || parts[4] == "$mcode-genomics-summary" || parts[4] == "$nbs-summary" || parts[4] == "$ecr-summary" || parts[4] == "$elr-summary" || parts[4] == "$rtpbc-summary" || parts[4] == "$nhsn-hai-summary" || parts[4] == "$mcode-trial-match" || parts[4] == "$ra-coding-gap-report" || parts[4] == "$nhsn-ach-summary" || parts[4] == "$burden-reduction-summary" || parts[4] == "$mcode-trial-summary" || parts[4] == "$pacio-splasch-summary" || parts[4] == "$vulcan-rwd-summary" || parts[4] == "$codex-rttd-summary" || parts[4] == "$sdoh-care-bundle" || parts[4] == "$pdex-provider-everything" || parts[4] == "$pdex-payer-exchange" || parts[4] == "$pdex-payer-summary") {
			return true
		}
		if strings.EqualFold(parts[3], "Group") && (parts[4] == "$confirm-attribution-list" || parts[4] == "$atr-summary" || parts[4] == "$pdex-provider-member-match") {
			return true
		}
		if strings.EqualFold(parts[3], "ClaimResponse") && parts[4] == "$rtpbc-coverage" {
			return true
		}
		if strings.EqualFold(parts[3], "Person") && parts[4] == "$verify-identity" {
			return true
		}
		if strings.EqualFold(parts[3], "Endpoint") && parts[4] == "$fast-endpoint-query" {
			return true
		}
		if strings.EqualFold(parts[3], "Organization") && (parts[4] == "$fast-verify" || parts[4] == "$ndh-directory-summary" || parts[4] == "$udap-register" || parts[4] == "$udap-trust-summary") {
			return true
		}
		if strings.EqualFold(parts[3], "VerificationResult") && parts[4] == "$ndh-verify" {
			return true
		}
		if strings.EqualFold(parts[3], "OrganizationAffiliation") && parts[4] == "$fast-network-query" {
			return true
		}
		if (strings.EqualFold(parts[3], "MedicinalProduct") || strings.EqualFold(parts[3], "MedicinalProductDefinition")) && parts[4] == "$epi-document" {
			return true
		}
		if (strings.EqualFold(parts[3], "MedicinalProductAuthorization") || strings.EqualFold(parts[3], "RegulatedAuthorization")) && parts[4] == "$evaluate-authorization" {
			return true
		}
		if (strings.EqualFold(parts[3], "PractitionerRole") && parts[4] == "$find-providers") || (strings.EqualFold(parts[3], "HealthcareService") && (parts[4] == "$find-services" || parts[4] == "$fast-attest")) {
			return true
		}
		if strings.EqualFold(parts[3], "ResearchStudy") && (parts[4] == "$evaluate-eligibility" || parts[4] == "$rwd-cohort" || parts[4] == "$vulcan-summary" || parts[4] == "$vulcan-rwd-cohort") {
			return true
		}
		if strings.EqualFold(parts[3], "ResearchSubject") && (parts[4] == "$enroll" || parts[4] == "$vulcan-soa-timeline" || parts[4] == "$vulcan-esource-extract") {
			return true
		}
		if strings.EqualFold(parts[3], "AdverseEvent") && parts[4] == "$vulcan-icsr-report" {
			return true
		}
		if strings.EqualFold(parts[3], "Schedule") && parts[4] == "$find" {
			return true
		}
		if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[4] == "$crd" {
			return true
		}
		if strings.EqualFold(parts[3], "ServiceRequest") && (parts[4] == "$collect-specimen" || parts[4] == "$sdoh-referral" || parts[4] == "$physical-activity-referral" || parts[4] == "$codex-rttd-plan") {
			return true
		}
		if (strings.EqualFold(parts[3], "AdverseEvent") || strings.EqualFold(parts[3], "CarePlan") || strings.EqualFold(parts[3], "RiskAssessment") || strings.EqualFold(parts[3], "DiagnosticReport") || strings.EqualFold(parts[3], "Consent") || strings.EqualFold(parts[3], "TestScript")) && parts[4] == "$evaluate" {
			return true
		}
		if strings.EqualFold(parts[3], "Consent") && (parts[4] == "$adi-verify" || parts[4] == "$sdoh-consent-record") {
			return true
		}
		if strings.EqualFold(parts[3], "Appointment") && (parts[4] == "$find" || parts[4] == "$hold" || parts[4] == "$book") {
			return true
		}
		if (strings.EqualFold(parts[3], "CapabilityStatement") || strings.EqualFold(parts[3], "metadata")) && (parts[4] == "$subset" || parts[4] == "$implements") {
			return true
		}
		if strings.EqualFold(parts[3], "StructureDefinition") && parts[4] == "$snapshot" {
			return true
		}
		if strings.EqualFold(parts[3], "AuditEvent") && parts[4] == "$verify-integrity" {
			return true
		}
		if parts[3] == "cds-services" {
			return true
		}
		if strings.EqualFold(parts[3], "MessageHeader") && (parts[4] == "$process-message" || parts[4] == "$process-notification") {
			return true
		}
		if strings.EqualFold(parts[3], "StructureMap") && parts[4] == "$transform" {
			return true
		}
		if strings.EqualFold(parts[3], "NamingSystem") && parts[4] == "$preferred-id" {
			return true
		}
		if strings.EqualFold(parts[3], "Claim") && (parts[4] == "$inquire" || parts[4] == "$predetermine" || parts[4] == "$gfe-submit" || parts[4] == "$rtpbc-submit" || parts[4] == "$pas-inquire") {
			return true
		}
		if strings.EqualFold(parts[3], "Questionnaire") && (parts[4] == "$package" || parts[4] == "$dtr-questionnaire-package" || parts[4] == "$questionnaire-package" || parts[4] == "$next-question" || parts[4] == "$log-questionnaire-errors") {
			return true
		}
		if strings.EqualFold(parts[3], "List") && parts[4] == "$find" {
			return true
		}
		if strings.EqualFold(parts[3], "Composition") && (parts[4] == "$document" || parts[4] == "$bfdr-summary" || parts[4] == "$adi-document" || parts[4] == "$eicr-document" || parts[4] == "$vrdr-document" || parts[4] == "$bfdr-document" || parts[4] == "$pacio-toc-bundle") {
			return true
		}
		if strings.EqualFold(parts[3], "DocumentReference") && parts[4] == "$ihe-iti-68" {
			return true
		}
		if strings.EqualFold(parts[3], "MedicationKnowledge") && (parts[4] == "$lookup" || parts[4] == "$formulary-lookup" || parts[4] == "$formulary-alternatives") {
			return true
		}
		if strings.EqualFold(parts[3], "MedicationRequest") && (parts[4] == "$check-interactions" || parts[4] == "$dispense") {
			return true
		}
		return false
	}
	if len(parts) == 6 {
		if strings.EqualFold(parts[3], "Condition") && parts[5] == "$stage-cancer" {
			return true
		}
		if strings.EqualFold(parts[3], "Immunization") && parts[5] == "$iis-submit" {
			return true
		}
		if strings.EqualFold(parts[3], "Bundle") && (parts[5] == "$cdex-sign" || parts[5] == "$cdex-verify-signature" || parts[5] == "$ecr-submit" || parts[5] == "$cancer-registry-submit") {
			return true
		}
		if strings.EqualFold(parts[3], "Procedure") && parts[5] == "$mcode-radiotherapy-record" {
			return true
		}
		if strings.EqualFold(parts[3], "Coverage") && parts[5] == "$formulary-coverage" {
			return true
		}
		if (strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "ChargeItem")) && parts[5] == "$apply" {
			return true
		}
		if (strings.EqualFold(parts[3], "Library") || strings.EqualFold(parts[3], "Measure") || strings.EqualFold(parts[3], "PlanDefinition") || strings.EqualFold(parts[3], "ActivityDefinition") || strings.EqualFold(parts[3], "Questionnaire")) && parts[5] == "$data-requirements" {
			return true
		}
		if strings.EqualFold(parts[3], "CoverageEligibilityRequest") && parts[5] == "$submit" {
			return true
		}
		if strings.EqualFold(parts[3], "GraphDefinition") && parts[5] == "$graph" {
			return true
		}
		if strings.EqualFold(parts[3], "Task") && (parts[5] == "$submit-attachment" || parts[5] == "$cdex-request" || parts[5] == "$cdex-poll" || parts[5] == "$cdex-questionnaire-request" || parts[5] == "$pct-gfe-coordination" || parts[5] == "$sdoh-fulfill" || parts[5] == "$cdex-submit-attachment") {
			return true
		}
		if strings.EqualFold(parts[3], "Library") && parts[5] == "$evaluate" {
			return true
		}
		if strings.EqualFold(parts[3], "Patient") && (parts[5] == "$health-cards-issue" || parts[5] == "$shlink" || parts[5] == "$shlink-revoke" || parts[5] == "$ccda" || parts[5] == "$health-cards.smart-health-card" || parts[5] == "$pathology-exchange-bundle" || parts[5] == "$home-lab-report" || parts[5] == "$pcde" || parts[5] == "$immds-forecast" || parts[5] == "$gfe" || parts[5] == "$ihe-pix" || parts[5] == "$sdoh-summary" || parts[5] == "$carin-bb" || parts[5] == "$decease" || parts[5] == "$mcode-summary" || parts[5] == "$find-subject-variants" || parts[5] == "$find-subject-tx-implications" || parts[5] == "$pacio-summary" || parts[5] == "$birth-report" || parts[5] == "$physical-activity-summary" || parts[5] == "$adi-record" || parts[5] == "$ra-coding-gaps" || parts[5] == "$pdex-WriteData" || parts[5] == "$record-occupation" || parts[5] == "$odh-summary" || parts[5] == "$cancer-registry-report" || parts[5] == "$pacio-cognitive-assess" || parts[5] == "$pacio-cognitive-summary" || parts[5] == "$pacio-pfe-record" || parts[5] == "$pacio-pfe-summary" || parts[5] == "$mcode-radiotherapy-summary" || parts[5] == "$iis-history" || parts[5] == "$mcode-genomics-summary" || parts[5] == "$nbs-summary" || parts[5] == "$ecr-summary" || parts[5] == "$elr-summary" || parts[5] == "$rtpbc-summary" || parts[5] == "$nhsn-hai-summary" || parts[5] == "$mcode-trial-match" || parts[5] == "$ra-coding-gap-report" || parts[5] == "$nhsn-ach-summary" || parts[5] == "$burden-reduction-summary" || parts[5] == "$mcode-trial-summary" || parts[5] == "$pacio-splasch-summary" || parts[5] == "$vulcan-rwd-summary" || parts[5] == "$codex-rttd-summary" || parts[5] == "$sdoh-care-bundle" || parts[5] == "$pdex-provider-everything" || parts[5] == "$pdex-payer-exchange" || parts[5] == "$pdex-payer-summary") {
			return true
		}
		if strings.EqualFold(parts[3], "Observation") && (parts[5] == "$mcode-disease-status" || parts[5] == "$pacio-splasch-record") {
			return true
		}
		if strings.EqualFold(parts[3], "OrganizationAffiliation") && parts[5] == "$fast-network-query" {
			return true
		}
		if strings.EqualFold(parts[3], "HealthcareService") && parts[5] == "$fast-attest" {
			return true
		}
		if strings.EqualFold(parts[3], "PlanDefinition") && parts[5] == "$medmorph-kar" {
			return true
		}
		if strings.EqualFold(parts[3], "Composition") && (parts[5] == "$eicr-document" || parts[5] == "$vrdr-document" || parts[5] == "$bfdr-document" || parts[5] == "$pacio-toc-bundle") {
			return true
		}
		if strings.EqualFold(parts[3], "Consent") && (parts[5] == "$adi-verify" || parts[5] == "$sdoh-consent-record") {
			return true
		}
		if strings.EqualFold(parts[3], "Communication") && (parts[5] == "$rr-process" || parts[5] == "$cdex-submit-attachment") {
			return true
		}
		if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[5] == "$formulary-alternatives" {
			return true
		}
		if strings.EqualFold(parts[3], "DiagnosticReport") && (parts[5] == "$elr-submit" || parts[5] == "$mcode-genomics-report" || parts[5] == "$nbs-submit") {
			return true
		}
		if strings.EqualFold(parts[3], "ExplanationOfBenefit") && (parts[5] == "$carin-bb-summary" || parts[5] == "$pct-aeob-summary" || parts[5] == "$carin-bb-claims") {
			return true
		}
		if strings.EqualFold(parts[3], "AdverseEvent") && parts[5] == "$vulcan-icsr-report" {
			return true
		}
		if strings.EqualFold(parts[3], "MeasureReport") && (parts[5] == "$ra-remediate" || parts[5] == "$vbpr-performance" || parts[5] == "$vbpr-attest" || parts[5] == "$nhsn-aur-submit" || parts[5] == "$ra-evaluate-risk" || parts[5] == "$saner-report-capacity") {
			return true
		}
		if strings.EqualFold(parts[3], "Location") && parts[5] == "$saner-capacity-summary" {
			return true
		}
		if strings.EqualFold(parts[3], "Organization") && (parts[5] == "$fast-verify" || parts[5] == "$ndh-directory-summary" || parts[5] == "$udap-register" || parts[5] == "$udap-trust-summary") {
			return true
		}
		if strings.EqualFold(parts[3], "VerificationResult") && parts[5] == "$ndh-verify" {
			return true
		}
		if (strings.EqualFold(parts[3], "MedicinalProduct") || strings.EqualFold(parts[3], "MedicinalProductDefinition")) && parts[5] == "$epi-document" {
			return true
		}
		if (strings.EqualFold(parts[3], "MedicinalProductAuthorization") || strings.EqualFold(parts[3], "RegulatedAuthorization")) && parts[5] == "$evaluate-authorization" {
			return true
		}
		if strings.EqualFold(parts[3], "QuestionnaireResponse") && (parts[5] == "$pacio-assess" || parts[5] == "$sdoh-assess") {
			return true
		}
		if strings.EqualFold(parts[3], "Encounter") && (parts[5] == "$transfer" || parts[5] == "$discharge" || parts[5] == "$ecr-report" || parts[5] == "$nhsn-hai-report" || parts[5] == "$pacio-timepoint" || parts[5] == "$pacio-timepoints") {
			return true
		}
		if strings.EqualFold(parts[3], "ClaimResponse") && parts[5] == "$rtpbc-coverage" {
			return true
		}
		if strings.EqualFold(parts[3], "Person") && parts[5] == "$verify-identity" {
			return true
		}
		if strings.EqualFold(parts[3], "ResearchStudy") && (parts[5] == "$evaluate-eligibility" || parts[5] == "$rwd-cohort" || parts[5] == "$vulcan-summary" || parts[5] == "$vulcan-rwd-cohort") {
			return true
		}
		if strings.EqualFold(parts[3], "ResearchSubject") && (parts[5] == "$enroll" || parts[5] == "$vulcan-soa-timeline" || parts[5] == "$vulcan-esource-extract") {
			return true
		}
		if strings.EqualFold(parts[3], "DocumentReference") && parts[5] == "$ihe-iti-68" {
			return true
		}
		if strings.EqualFold(parts[3], "Measure") && (parts[5] == "$collect-data" || parts[5] == "$submit-data" || parts[5] == "$evaluate-risk-condition-category" || parts[5] == "$nhsn-dqm-evaluate") {
			return true
		}
		if strings.EqualFold(parts[3], "Schedule") && parts[5] == "$find" {
			return true
		}
		if (strings.EqualFold(parts[3], "ServiceRequest") || strings.EqualFold(parts[3], "MedicationRequest")) && parts[5] == "$crd" {
			return true
		}
		if strings.EqualFold(parts[3], "ServiceRequest") && (parts[5] == "$collect-specimen" || parts[5] == "$sdoh-referral" || parts[5] == "$codex-rttd-plan") {
			return true
		}
		if (strings.EqualFold(parts[3], "AdverseEvent") || strings.EqualFold(parts[3], "CarePlan") || strings.EqualFold(parts[3], "RiskAssessment") || strings.EqualFold(parts[3], "DiagnosticReport") || strings.EqualFold(parts[3], "Consent") || strings.EqualFold(parts[3], "TestScript")) && parts[5] == "$evaluate" {
			return true
		}
		if strings.EqualFold(parts[3], "Group") && (parts[5] == "$add" || parts[5] == "$remove" || parts[5] == "$member-add" || parts[5] == "$member-remove" || parts[5] == "$confirm-attribution-list" || parts[5] == "$davinci-data-export" || parts[5] == "$atr-summary" || parts[5] == "$pdex-provider-member-match") {
			return true
		}
		if strings.EqualFold(parts[3], "MedicationKnowledge") && parts[5] == "$lookup" {
			return true
		}
		if strings.EqualFold(parts[3], "MedicationRequest") && (parts[5] == "$check-interactions" || parts[5] == "$dispense") {
			return true
		}
		if strings.EqualFold(parts[3], "Appointment") && (parts[5] == "$hold" || parts[5] == "$book") {
			return true
		}
		if strings.EqualFold(parts[3], "StructureDefinition") && parts[5] == "$snapshot" {
			return true
		}
		if parts[3] == "cds-services" {
			return true
		}
		if strings.EqualFold(parts[3], "StructureMap") && parts[5] == "$transform" {
			return true
		}
		if strings.EqualFold(parts[3], "Claim") && (parts[5] == "$inquire" || parts[5] == "$predetermine" || parts[5] == "$rtpbc-submit" || parts[5] == "$pas-inquire") {
			return true
		}
		if strings.EqualFold(parts[3], "Questionnaire") && (parts[5] == "$package" || parts[5] == "$dtr-questionnaire-package" || parts[5] == "$questionnaire-package" || parts[5] == "$next-question" || parts[5] == "$log-questionnaire-errors") {
			return true
		}
		if parts[5] == "$fhirpath" {
			return true
		}
		return false
	}
	return false
}
