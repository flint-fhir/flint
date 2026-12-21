package server

func (s *Server) applyExtendedResourceOperations(rt string, entry map[string]any) {
	switch rt {
	case "Claim":
		entry["operation"] = []map[string]string{
			{
				"name":       "submit",
				"definition": "http://hl7.org/fhir/OperationDefinition/Claim-submit",
			},
			{
				"name":       "inquire",
				"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-inquiry",
			},
			{
				"name":       "predetermine",
				"definition": "http://hl7.org/fhir/OperationDefinition/Claim-predetermine",
			},
			{
				"name":       "gfe-submit",
				"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/gfe-submit",
			},
			{
				"name":       "rtpbc-submit",
				"definition": "http://hl7.org/fhir/us/carin-rtpbc/OperationDefinition/Claim-rtpbc-submit",
			},
			{
				"name":       "pas-inquire",
				"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-pas-inquire",
			},
		}
	case "ClaimResponse":
		entry["operation"] = []map[string]string{
			{
				"name":       "rtpbc-coverage",
				"definition": "http://hl7.org/fhir/us/carin-rtpbc/OperationDefinition/ClaimResponse-rtpbc-coverage",
			},
		}
	case "Person":
		entry["operation"] = []map[string]string{
			{
				"name":       "verify-identity",
				"definition": "http://hl7.org/fhir/us/identity-matching/OperationDefinition/Person-verify-identity",
			},
		}
	case "Composition":
		entry["operation"] = []map[string]string{
			{
				"name":       "document",
				"definition": "http://hl7.org/fhir/OperationDefinition/Composition-document",
			},
			{
				"name":       "bfdr-summary",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Composition-bfdr-summary",
			},
			{
				"name":       "adi-document",
				"definition": "http://hl7.org/fhir/us/pacio-adi/OperationDefinition/Composition-adi-document",
			},
			{
				"name":       "eicr-document",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Composition-eicr-document",
			},
			{
				"name":       "vrdr-document",
				"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Composition-vrdr-document",
			},
			{
				"name":       "bfdr-document",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Composition-bfdr-document",
			},
			{
				"name":       "pacio-toc-bundle",
				"definition": "http://hl7.org/fhir/us/pacio-toc/OperationDefinition/Composition-pacio-toc-bundle",
			},
		}
	case "MeasureReport":
		entry["operation"] = []map[string]string{
			{
				"name":       "ra-remediate",
				"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/MeasureReport-ra-remediate",
			},
			{
				"name":       "vbpr-performance",
				"definition": "http://hl7.org/fhir/us/davinci-vbpr/OperationDefinition/MeasureReport-vbpr-performance",
			},
			{
				"name":       "vbpr-attest",
				"definition": "http://hl7.org/fhir/us/davinci-vbpr/OperationDefinition/MeasureReport-vbpr-attest",
			},
			{
				"name":       "nhsn-aur-submit",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/MeasureReport-nhsn-aur-submit",
			},
			{
				"name":       "ra-evaluate-risk",
				"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/MeasureReport-ra-evaluate-risk",
			},
			{
				"name":       "saner-report-capacity",
				"definition": "http://hl7.org/fhir/uv/saner/OperationDefinition/MeasureReport-saner-report-capacity",
			},
		}
	case "DocumentReference":
		entry["operation"] = []map[string]string{
			{
				"name":       "docref",
				"definition": "http://hl7.org/fhir/us/core/OperationDefinition/docref",
			},
			{
				"name":       "iti-67",
				"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.FindDocumentReferences",
			},
			{
				"name":       "ihe-iti-68",
				"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.RetrieveDocument",
			},
		}
	case "Questionnaire":
		entry["operation"] = []map[string]string{
			{
				"name":       "populate",
				"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/Questionnaire-populate",
			},
			{
				"name":       "package",
				"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/questionnaire-package",
			},
			{
				"name":       "questionnaire-package",
				"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/questionnaire-package",
			},
			{
				"name":       "next-question",
				"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/Questionnaire-next-question",
			},
			{
				"name":       "log-questionnaire-errors",
				"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/log-questionnaire-errors",
			},
			{
				"name":       "dtr-questionnaire-package",
				"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/Questionnaire-dtr-questionnaire-package",
			},
			{
				"name":       "data-requirements",
				"definition": "http://hl7.org/fhir/OperationDefinition/Questionnaire-data-requirements",
			},
		}
	case "Measure":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate-measure",
				"definition": "http://hl7.org/fhir/OperationDefinition/Measure-evaluate-measure",
			},
			{
				"name":       "care-gaps",
				"definition": "http://hl7.org/fhir/us/davinci-deqm/OperationDefinition/care-gaps",
			},
			{
				"name":       "data-requirements",
				"definition": "http://hl7.org/fhir/OperationDefinition/Measure-data-requirements",
			},
			{
				"name":       "collect-data",
				"definition": "http://hl7.org/fhir/OperationDefinition/Measure-collect-data",
			},
			{
				"name":       "submit-data",
				"definition": "http://hl7.org/fhir/OperationDefinition/Measure-submit-data",
			},
			{
				"name":       "evaluate-risk-condition-category",
				"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/evaluate-risk-condition-category",
			},
			{
				"name":       "nhsn-acute-care",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-acute-care",
			},
			{
				"name":       "nhsn-dqm-evaluate",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-dqm-evaluate",
			},
		}
	case "Library":
		entry["operation"] = []map[string]string{
			{
				"name":       "data-requirements",
				"definition": "http://hl7.org/fhir/OperationDefinition/Library-data-requirements",
			},
			{
				"name":       "evaluate",
				"definition": "http://hl7.org/fhir/uv/cpg/OperationDefinition/cpg-library-evaluate",
			},
		}
	case "Encounter":
		entry["operation"] = []map[string]string{
			{
				"name":       "everything",
				"definition": "http://hl7.org/fhir/OperationDefinition/Encounter-everything",
			},
			{
				"name":       "pacio-timepoint",
				"definition": "http://hl7.org/fhir/us/pacio-rt/OperationDefinition/Encounter-pacio-timepoint",
			},
			{
				"name":       "pacio-timepoints",
				"definition": "http://hl7.org/fhir/us/pacio-rt/OperationDefinition/Encounter-pacio-timepoints",
			},
		}
	case "Task":
		entry["operation"] = []map[string]string{
			{
				"name":       "submit-attachment",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/submit-attachment",
			},
			{
				"name":       "cdex-request",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-request",
			},
			{
				"name":       "cdex-poll",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-poll",
			},
			{
				"name":       "cdex-questionnaire-request",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-questionnaire-request",
			},
			{
				"name":       "pct-gfe-coordination",
				"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/Task-pct-gfe-coordination",
			},
			{
				"name":       "sdoh-fulfill",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/Task-sdoh-fulfill",
			},
			{
				"name":       "cdex-submit-attachment",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-submit-attachment",
			},
		}
	case "ValueSet":
		entry["operation"] = []map[string]string{
			{
				"name":       "expand",
				"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-expand",
			},
			{
				"name":       "validate-code",
				"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-validate-code",
			},
			{
				"name":       "batch-validate-code",
				"definition": "http://hl7.org/fhir/uv/tx-ecosystem/OperationDefinition/ValueSet-batch-validate-code",
			},
		}
	case "CodeSystem":
		entry["operation"] = []map[string]string{
			{
				"name":       "lookup",
				"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-lookup",
			},
			{
				"name":       "validate-code",
				"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-validate-code",
			},
			{
				"name":       "batch-validate-code",
				"definition": "http://hl7.org/fhir/uv/tx-ecosystem/OperationDefinition/CodeSystem-batch-validate-code",
			},
			{
				"name":       "subsumes",
				"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-subsumes",
			},
			{
				"name":       "find-matches",
				"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-find-matches",
			},
		}
	case "ConceptMap":
		entry["operation"] = []map[string]string{
			{
				"name":       "translate",
				"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-translate",
			},
			{
				"name":       "closure",
				"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-closure",
			},
		}
	case "Subscription":
		entry["extension"] = s.buildSubscriptionTopicExtensions()
		entry["operation"] = []map[string]string{
			{
				"name":       "status",
				"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-status",
			},
			{
				"name":       "events",
				"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-events",
			},
			{
				"name":       "bind-ws",
				"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-get-ws-binding-token",
			},
			{
				"name":       "get-ws-binding-token",
				"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-get-ws-binding-token",
			},
		}
	case "PlanDefinition":
		entry["operation"] = []map[string]string{
			{
				"name":       "apply",
				"definition": "http://hl7.org/fhir/OperationDefinition/PlanDefinition-apply",
			},
			{
				"name":       "data-requirements",
				"definition": "http://hl7.org/fhir/OperationDefinition/PlanDefinition-data-requirements",
			},
			{
				"name":       "ersd-lookup",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/ersd-lookup",
			},
			{
				"name":       "medmorph-kar",
				"definition": "http://hl7.org/fhir/us/medmorph/OperationDefinition/PlanDefinition-medmorph-kar",
			},
		}
	case "ActivityDefinition":
		entry["operation"] = []map[string]string{
			{
				"name":       "apply",
				"definition": "http://hl7.org/fhir/OperationDefinition/ActivityDefinition-apply",
			},
			{
				"name":       "data-requirements",
				"definition": "http://hl7.org/fhir/OperationDefinition/ActivityDefinition-data-requirements",
			},
		}
	case "CoverageEligibilityRequest":
		entry["operation"] = []map[string]string{
			{
				"name":       "submit",
				"definition": "http://hl7.org/fhir/OperationDefinition/CoverageEligibilityRequest-submit",
			},
		}
	case "GraphDefinition":
		entry["operation"] = []map[string]string{
			{
				"name":       "graph",
				"definition": "http://hl7.org/fhir/OperationDefinition/Resource-graph",
			},
		}
	case "Appointment":
		entry["operation"] = []map[string]string{
			{
				"name":       "find",
				"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-find",
			},
			{
				"name":       "hold",
				"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-hold",
			},
			{
				"name":       "book",
				"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-book",
			},
		}
	case "CapabilityStatement":
		entry["operation"] = []map[string]string{
			{
				"name":       "subset",
				"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-subset",
			},
			{
				"name":       "implements",
				"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-implements",
			},
		}
	case "StructureDefinition":
		entry["operation"] = []map[string]string{
			{
				"name":       "snapshot",
				"definition": "http://hl7.org/fhir/OperationDefinition/StructureDefinition-snapshot",
			},
		}
	case "MessageHeader":
		entry["operation"] = []map[string]string{
			{
				"name":       "process-message",
				"definition": "http://hl7.org/fhir/OperationDefinition/MessageHeader-process-message",
			},
			{
				"name":       "process-notification",
				"definition": "http://hl7.org/fhir/us/davinci-notifications/OperationDefinition/process-notification",
			},
		}
	case "StructureMap":
		entry["operation"] = []map[string]string{
			{
				"name":       "transform",
				"definition": "http://hl7.org/fhir/OperationDefinition/StructureMap-transform",
			},
		}
	case "NamingSystem":
		entry["operation"] = []map[string]string{
			{
				"name":       "preferred-id",
				"definition": "http://hl7.org/fhir/OperationDefinition/NamingSystem-preferred-id",
			},
		}
	case "List":
		entry["operation"] = []map[string]string{
			{
				"name":       "find",
				"definition": "http://hl7.org/fhir/OperationDefinition/List-find",
			},
		}
	case "ChargeItem":
		entry["operation"] = []map[string]string{
			{
				"name":       "apply",
				"definition": "http://hl7.org/fhir/OperationDefinition/ChargeItem-apply",
			},
		}
	case "ResearchStudy":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate-eligibility",
				"definition": "http://flint.fhir.org/OperationDefinition/ResearchStudy-evaluate-eligibility",
			},
			{
				"name":       "rwd-cohort",
				"definition": "http://hl7.org/fhir/uv/vulcan-rwd/OperationDefinition/ResearchStudy-rwd-cohort",
			},
			{
				"name":       "vulcan-rwd-cohort",
				"definition": "http://hl7.org/fhir/uv/vulcan-rwd/OperationDefinition/ResearchStudy-vulcan-rwd-cohort",
			},
			{
				"name":       "vulcan-summary",
				"definition": "http://hl7.org/fhir/uv/vulcan-rwd/OperationDefinition/ResearchStudy-vulcan-summary",
			},
		}
	case "ResearchSubject":
		entry["operation"] = []map[string]string{
			{
				"name":       "enroll",
				"definition": "http://hl7.org/fhir/uv/vulcan-schedule/OperationDefinition/ResearchSubject-enroll",
			},
			{
				"name":       "vulcan-soa-timeline",
				"definition": "http://hl7.org/fhir/uv/vulcan-schedule/OperationDefinition/ResearchSubject-vulcan-soa-timeline",
			},
			{
				"name":       "vulcan-esource-extract",
				"definition": "http://hl7.org/fhir/uv/vulcan-esource/OperationDefinition/ResearchSubject-vulcan-esource-extract",
			},
		}
	case "Endpoint":
		entry["operation"] = []map[string]string{
			{
				"name":       "fast-endpoint-query",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Endpoint-fast-endpoint-query",
			},
		}
	case "MedicinalProduct":
		entry["operation"] = []map[string]string{
			{
				"name":       "epi-document",
				"definition": "http://hl7.org/fhir/uv/emedicinal-product-info/OperationDefinition/MedicinalProduct-epi-document",
			},
		}
	case "MedicinalProductAuthorization":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate-authorization",
				"definition": "http://hl7.org/fhir/uv/emedicinal-product-info/OperationDefinition/MedicinalProductAuthorization-evaluate-authorization",
			},
		}
	case "Schedule":
		entry["operation"] = []map[string]string{
			{
				"name":       "find",
				"definition": "http://flint.fhir.org/OperationDefinition/Schedule-find",
			},
		}
	case "AdverseEvent":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://flint.fhir.org/OperationDefinition/AdverseEvent-evaluate",
			},
			{
				"name":       "vulcan-icsr-report",
				"definition": "http://hl7.org/fhir/uv/vulcan-ae/OperationDefinition/AdverseEvent-vulcan-icsr-report",
			},
		}
	case "RiskAssessment":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://flint.fhir.org/OperationDefinition/RiskAssessment-evaluate",
			},
		}
	case "MedicationKnowledge":
		entry["operation"] = []map[string]string{
			{
				"name":       "lookup",
				"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/MedicationKnowledge-lookup",
			},
			{
				"name":       "formulary-lookup",
				"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/MedicationKnowledge-formulary-lookup",
			},
			{
				"name":       "formulary-alternatives",
				"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/MedicationKnowledge-formulary-alternatives",
			},
		}
	case "Communication":
		entry["operation"] = []map[string]string{
			{
				"name":       "rr-process",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Communication-rr-process",
			},
			{
				"name":       "cdex-submit-attachment",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Communication-cdex-submit-attachment",
			},
		}
	case "Bundle":
		entry["operation"] = []map[string]string{
			{
				"name":       "iti-65",
				"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.ProvideBundle",
			},
			{
				"name":       "vrdr-submit",
				"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Bundle-vrdr-submit",
			},
			{
				"name":       "bfdr-submit",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Bundle-bfdr-submit",
			},
			{
				"name":       "cdex-sign",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Bundle-cdex-sign",
			},
			{
				"name":       "cdex-verify-signature",
				"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Bundle-cdex-verify-signature",
			},
			{
				"name":       "ecr-submit",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Bundle-ecr-submit",
			},
			{
				"name":       "cancer-registry-submit",
				"definition": "http://hl7.org/fhir/us/central-cancer-registry-reporting/OperationDefinition/Bundle-cancer-registry-submit",
			},
		}
	case "HealthcareService":
		entry["operation"] = []map[string]string{
			{
				"name":       "find-services",
				"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-services",
			},
			{
				"name":       "fast-attest",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/HealthcareService-fast-attest",
			},
		}
	case "OrganizationAffiliation":
		entry["operation"] = []map[string]string{
			{
				"name":       "fast-network-query",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/OrganizationAffiliation-fast-network-query",
			},
		}
	case "VerificationResult":
		entry["operation"] = []map[string]string{
			{
				"name":       "ndh-verify",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/VerificationResult-ndh-verify",
			},
		}
	case "Consent":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://flint.fhir.org/OperationDefinition/Consent-evaluate",
			},
			{
				"name":       "adi-verify",
				"definition": "http://hl7.org/fhir/us/pacio-adi/OperationDefinition/Consent-adi-verify",
			},
			{
				"name":       "sdoh-consent-record",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/Consent-sdoh-consent-record",
			},
		}
	case "ExplanationOfBenefit":
		entry["operation"] = []map[string]string{
			{
				"name":       "carin-bb-summary",
				"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb-summary",
			},
			{
				"name":       "pct-aeob-summary",
				"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/ExplanationOfBenefit-pct-aeob-summary",
			},
			{
				"name":       "carin-bb-claims",
				"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/ExplanationOfBenefit-carin-bb-claims",
			},
		}
	case "TestScript":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://hl7.org/fhir/OperationDefinition/TestScript-evaluate",
			},
		}
	}
}
