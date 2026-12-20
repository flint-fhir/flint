package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

func usCoreSupportedProfiles(rt string) []string {
	switch rt {
	case "Patient":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-patient",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Patient-uv-ips",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Patient",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-beneficiary",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-subscriber",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-patient",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-patient",
		}
	case "Encounter":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-encounter",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-encounter",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-encounter",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-encounter",
		}
	case "Condition":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-problems-health-concerns",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-encounter-diagnosis",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-condition",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-problem-list-item",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Condition-uv-ips",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-secondary-cancer-condition",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-condition",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-condition",
		}
	case "Observation":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-vital-signs",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-blood-pressure",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-average-blood-pressure",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-heart-rate",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-respiratory-rate",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-temperature",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-weight",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-height",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-bmi",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pulse-oximetry",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-head-circumference",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-head-circumference-percentile",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pediatric-bmi-for-age",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pediatric-weight-for-height",
			"http://hl7.org/fhir/us/core/StructureDefinition/head-occipital-frontal-circumference-percentile",
			"http://hl7.org/fhir/us/core/StructureDefinition/pediatric-bmi-for-age",
			"http://hl7.org/fhir/us/core/StructureDefinition/pediatric-weight-for-height",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-smokingstatus",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-care-experience-preference",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-treatment-intervention-preference",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-simple-observation",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-screening-assessment",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-clinical-result",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-sdoh-assessment",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-occupation",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-pregnancyintent",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-pregnancystatus",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-sexual-orientation",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-adi-documentation",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-social-history",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-imaging",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-clinical-test",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-stage-group",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-distant-metastases-category",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-primary-tumor-category",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-regional-nodes-category",
			"http://hl7.org/fhir/StructureDefinition/vitalsigns",
			"http://hl7.org/fhir/StructureDefinition/bp",
			"http://hl7.org/fhir/StructureDefinition/bodyheight",
			"http://hl7.org/fhir/StructureDefinition/bodytemp",
			"http://hl7.org/fhir/StructureDefinition/bodyweight",
			"http://hl7.org/fhir/StructureDefinition/heartrate",
			"http://hl7.org/fhir/StructureDefinition/resprate",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-observation",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-laboratory-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-pathology-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-radiology-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-tobaccouse-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-alcoholuse-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-status-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-edd-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-outcome-uv-ips",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodyweight",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bloodpressure",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodyheight",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodytemp",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-heartrate",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-waistcircum",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-resprate",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-diagnosticresult",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-diagnosticresult-path",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-smokingstatus",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-diagnosticresult-path",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-smokingstatus",
		}
	case "Practitioner":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitioner",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-practitioner",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Practitioner-uv-ips",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Practitioner",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Practitioner",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-practitioner",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-practitioner",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-practitioner",
		}
	case "MedicationRequest":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationrequest",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medicationrequest",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/MedicationRequest-uv-ips",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-medicationrequest",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-request",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medicationrequest",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medicationrequest",
		}
	case "MedicationAdministration":
		return []string{
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-administration",
		}
	case "MedicationStatement":
		return []string{
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medicationstatement",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/MedicationStatement-uv-ips",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medicationstatement",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medicationstatement",
		}
	case "AllergyIntolerance":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-allergyintolerance",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-allergyintolerance",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/AllergyIntolerance-uv-ips",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-allergyintolerance",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-allergyintolerance",
		}
	case "Procedure":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-procedure",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Procedure-uv-ips",
			"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-course-summary",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-procedure",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-procedure",
		}
	case "DiagnosticReport":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-note",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/DiagnosticReport-uv-ips",
			"http://hl7.org.au/fhir/StructureDefinition/au-diagnosticreport",
		}
	case "Immunization":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-immunization",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-immunization",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Immunization-uv-ips",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-immunization",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-immunization",
		}
	case "Organization":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Organization-uv-ips",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Organization",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Network",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Organization",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-insurer",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-requestor",
			"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-brand",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-organization",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-organization",
		}
	case "Specimen":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-specimen",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Specimen-uv-ips",
		}
	case "Location":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Location",
			"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-InsurancePlanLocation",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-location",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-location",
		}
	case "DocumentReference":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-adi-documentreference",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-documentreference",
		}
	case "Provenance":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance",
			"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-provenance",
		}
	case "CarePlan":
		return []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careplan"}
	case "CareTeam":
		return []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careteam"}
	case "Goal":
		return []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-goal"}
	case "ServiceRequest":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-servicerequest",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-servicerequest",
		}
	case "Coverage":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-coverage",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Coverage",
			"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-coverage",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-coverage",
		}
	case "QuestionnaireResponse":
		return []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-questionnaireresponse"}
	case "MedicationDispense":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationdispense",
			"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-medicationdispense",
		}
	case "Medication":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medication",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medication",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Medication-uv-ips",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medication",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medication",
		}
	case "Device":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-implantable-device",
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-device",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Device-uv-ips",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Device-observer-uv-ips",
			"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-device",
		}
	case "FamilyMemberHistory":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-familymemberhistory",
		}
	case "PractitionerRole":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitionerrole",
			"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-practitionerrole",
			"http://hl7.org/fhir/uv/ips/StructureDefinition/PractitionerRole-uv-ips",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-PractitionerRole",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-practitionerrole",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-practitionerrole",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-practitionerrole",
		}
	case "RelatedPerson":
		return []string{
			"http://hl7.org/fhir/us/core/StructureDefinition/us-core-relatedperson",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-RelatedPerson",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-relatedperson",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-relatedperson",
		}
	case "Subscription":
		return []string{
			"http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-subscription",
		}
	case "Endpoint":
		return []string{
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Endpoint",
			"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-endpoint",
		}
	case "HealthcareService":
		return []string{
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-HealthcareService",
			"http://hl7.org.au/fhir/core/StructureDefinition/au-core-healthcareservice",
		}
	case "OrganizationAffiliation":
		return []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-OrganizationAffiliation"}
	case "InsurancePlan":
		return []string{
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-InsurancePlan",
			"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PayerInsurancePlan",
			"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-Formulary",
		}
	case "Basic":
		return []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyItem"}
	case "MedicationKnowledge":
		return []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyDrug"}
	case "Bundle":
		return []string{
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Bundle-uv-ips",
			"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-brands-bundle",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-request-bundle",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-response-bundle",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-inquiry-request-bundle",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-inquiry-response-bundle",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-bundle",
		}
	case "Composition":
		return []string{
			"http://hl7.org/fhir/uv/ips/StructureDefinition/Composition-uv-ips",
			"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-composition",
		}
	case "ExplanationOfBenefit":
		return []string{
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Inpatient-Institutional",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Outpatient-Institutional",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Oral",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Pharmacy",
			"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Professional-NonClinician",
			"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-priorauthorization",
		}
	case "Claim":
		return []string{
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-update",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-inquiry",
		}
	case "ClaimResponse":
		return []string{
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claimresponse",
			"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claiminquiryresponse",
		}
	case "CommunicationRequest":
		return []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-communicationrequest"}
	case "Task":
		return []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-task"}
	case "DeviceRequest":
		return []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-devicerequest"}
	case "NutritionOrder":
		return []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-nutritionorder"}
	case "Consent":
		return []string{
			"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-consent",
			"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-consent",
		}
	case "Parameters":
		return []string{
			"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-parameters-member-match-in",
			"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-parameters-member-match-out",
		}
	default:
		return nil
	}
}

// handleMetadata returns the FHIR CapabilityStatement or, when mode=terminology, TerminologyCapabilities.
func (s *Server) handleMetadata(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "terminology") {
		tc := s.buildTerminologyCapabilities(r)
		s.writeTerminologyResourceResponse(w, r, "TerminologyCapabilities", tc)
		return
	}
	cap := s.buildCapabilityStatement(r)
	s.writeTerminologyResourceResponse(w, r, "CapabilityStatement", cap)
}

// handleVersions implements $versions reporting supported FHIR versions per HL7 TX ecosystem.
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "version", "valueCode": "4.0"},
			{"name": "default", "valueCode": "4.0"},
		},
	}
	s.writeTerminologyResourceResponse(w, r, "Parameters", out)
}

func (s *Server) buildTerminologyCapabilities(r *http.Request) map[string]any {
	tenant := ""
	if r != nil {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	implURL := strings.TrimRight(requestBaseURL(r), "/")
	if implURL == "" {
		implURL = "https://flint-fhir.io"
	}
	implURL += "/fhir/r4/" + tenant

	return map[string]any{
		"resourceType": "TerminologyCapabilities",
		"url":          implURL + "/metadata?mode=terminology",
		"version":      Version,
		"name":         "FlintTerminologyCapabilities",
		"title":        "Flint FHIR R4 Terminology Capabilities",
		"status":       "active",
		"date":         serviceBaseURLTimestamp,
		"kind":         "instance",
		"software": map[string]any{
			"name":        "Flint FHIR Server",
			"version":     Version,
			"releaseDate": serviceBaseURLTimestamp,
		},
		"implementation": map[string]any{
			"description": "Flint FHIR R4 Terminology Server",
			"url":         implURL,
		},
		"codeSearch": "all",
		"expansion": map[string]any{
			"hierarchical": true,
			"paging":       true,
			"incomplete":   false,
			"parameter": []map[string]any{
				{"name": "activeOnly"},
				{"name": "check-system-version"},
				{"name": "count"},
				{"name": "displayLanguage"},
				{"name": "excludeNested"},
				{"name": "force-system-version"},
				{"name": "includeDefinition"},
				{"name": "includeDesignations"},
				{"name": "offset"},
				{"name": "property"},
				{"name": "system-version"},
				{"name": "tx-resource"},
			},
		},
		"validateCode": map[string]any{
			"translations": false,
		},
		"closure": map[string]any{
			"translation": false,
		},
	}
}

func (s *Server) buildCapabilityStatement(r *http.Request) map[string]any {
	s.syncTenantCustomSearchParams(r.Context(), r.PathValue("tenant"))

	interactions := []map[string]string{
		{"code": "read"},
		{"code": "vread"},
		{"code": "update"},
		{"code": "patch"},
		{"code": "delete"},
		{"code": "history-instance"},
		{"code": "history-type"},
		{"code": "create"},
		{"code": "search-type"},
	}

	defaultSearchParams := []map[string]string{
		{"name": "_id", "type": "token"},
		{"name": "_lastUpdated", "type": "date"},
		{"name": "_profile", "type": "uri"},
		{"name": "_tag", "type": "token"},
		{"name": "_security", "type": "token"},
		{"name": "_source", "type": "uri"},
		{"name": "_filter", "type": "special"},
		{"name": "_content", "type": "string"},
		{"name": "_text", "type": "string"},
		{"name": "identifier", "type": "token"},
		{"name": "status", "type": "token"},
		{"name": "code", "type": "token"},
		{"name": "patient", "type": "reference"},
		{"name": "subject", "type": "reference"},
		{"name": "date", "type": "date"},
	}

	refPolicy := s.capabilityReferencePolicy(r)
	spDefs := resourceSearchParamDefs()
	usCoreOrder := fhirutil.USCoreResourceTypes()
	seenTypes := make(map[string]bool, len(s.protoRegistry)+2)
	resEntries := make([]map[string]any, 0, len(s.protoRegistry)+2)
	for _, rt := range usCoreOrder {
		seenTypes[rt] = true
		sp := spDefs[rt]
		if len(sp) == 0 {
			sp = defaultSearchParams
		}
		sp = mergeCustomSearchParams(rt, sp)
		supportedProfs := usCoreSupportedProfiles(rt)
		if igProfs := s.igSupportedProfilesForType(rt); len(igProfs) > 0 {
			for _, p := range igProfs {
				supportedProfs = appendUniqueString(supportedProfs, p)
			}
		}
		entry := map[string]any{
			"type":              rt,
			"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
			"supportedProfile":  supportedProfs,
			"versioning":        "versioned-update",
			"readHistory":       true,
			"updateCreate":      true,
			"conditionalCreate": true,
			"conditionalRead":   "full-support",
			"conditionalUpdate": true,
			"conditionalDelete": "single",
			"referencePolicy":   refPolicy,
			"interaction":       interactions,
			"searchParam":       sp,
		}
		switch rt {
		case "Patient":
			entry["operation"] = []map[string]string{
				{
					"name":       "everything",
					"definition": "http://hl7.org/fhir/OperationDefinition/Patient-everything",
				},
				{
					"name":       "summary",
					"definition": "http://hl7.org/fhir/uv/ips/OperationDefinition/summary",
				},
				{
					"name":       "match",
					"definition": "http://hl7.org/fhir/OperationDefinition/Patient-match",
				},
				{
					"name":       "member-match",
					"definition": "http://hl7.org/fhir/us/davinci-hrex/OperationDefinition/member-match",
				},
				{
					"name":       "export",
					"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/patient-export",
				},
				{
					"name":       "purge",
					"definition": "http://hl7.org/fhir/OperationDefinition/Patient-purge",
				},
				{
					"name":       "merge",
					"definition": "http://hl7.org/fhir/OperationDefinition/Patient-merge",
				},
				{
					"name":       "health-cards-issue",
					"definition": "http://hl7.org/fhir/uv/shc-vaccination/OperationDefinition/Patient-i-health-cards-issue",
				},
				{
					"name":       "pcde",
					"definition": "http://hl7.org/fhir/us/davinci-pcde/OperationDefinition/PCDE",
				},
				{
					"name":       "immds-forecast",
					"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/immds-forecast",
				},
				{
					"name":       "gfe",
					"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/gfe-submit",
				},
				{
					"name":       "ihe-pix",
					"definition": "https://profiles.ihe.net/ITI/PIXm/OperationDefinition/IHE.PIXm.pix",
				},
				{
					"name":       "bulk-member-match",
					"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/BulkMemberMatch",
				},
				{
					"name":       "sdoh-summary",
					"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-summary",
				},
				{
					"name":       "carin-bb",
					"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb",
				},
				{
					"name":       "decease",
					"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Patient-decease",
				},
				{
					"name":       "mcode-summary",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-summary",
				},
				{
					"name":       "find-subject-variants",
					"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-variants",
				},
				{
					"name":       "find-subject-tx-implications",
					"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-tx-implications",
				},
				{
					"name":       "pacio-summary",
					"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-summary",
				},
				{
					"name":       "birth-report",
					"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Patient-birth-report",
				},
				{
					"name":       "ihe-pdqm",
					"definition": "https://profiles.ihe.net/ITI/PDQm/OperationDefinition/IHE.PDQm.match",
				},
				{
					"name":       "physical-activity-summary",
					"definition": "http://hl7.org/fhir/us/physical-activity/OperationDefinition/Patient-physical-activity-summary",
				},
				{
					"name":       "adi-record",
					"definition": "http://hl7.org/fhir/us/pacio-adi/OperationDefinition/Patient-adi-record",
				},
				{
					"name":       "ra-coding-gaps",
					"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-coding-gaps",
				},
				{
					"name":       "pdex-WriteData",
					"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-WriteData",
				},
				{
					"name":       "record-occupation",
					"definition": "http://hl7.org/fhir/us/odh/OperationDefinition/Patient-record-occupation",
				},
				{
					"name":       "odh-summary",
					"definition": "http://hl7.org/fhir/us/odh/OperationDefinition/Patient-odh-summary",
				},
				{
					"name":       "cancer-registry-report",
					"definition": "http://hl7.org/fhir/us/central-cancer-registry-reporting/OperationDefinition/Patient-cancer-registry-report",
				},
				{
					"name":       "pacio-cognitive-assess",
					"definition": "http://hl7.org/fhir/us/pacio-cs/OperationDefinition/Patient-pacio-cognitive-assess",
				},
				{
					"name":       "pacio-cognitive-summary",
					"definition": "http://hl7.org/fhir/us/pacio-cs/OperationDefinition/Patient-pacio-cognitive-summary",
				},
				{
					"name":       "idi-match",
					"definition": "http://hl7.org/fhir/us/identity-matching/OperationDefinition/Patient-idi-match",
				},
				{
					"name":       "pacio-pfe-record",
					"definition": "http://hl7.org/fhir/us/pacio-pfe/OperationDefinition/Patient-pacio-pfe-record",
				},
				{
					"name":       "pacio-pfe-summary",
					"definition": "http://hl7.org/fhir/us/pacio-pfe/OperationDefinition/Patient-pacio-pfe-summary",
				},
				{
					"name":       "mcode-radiotherapy-summary",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-radiotherapy-summary",
				},
				{
					"name":       "iis-history",
					"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/Patient-iis-history",
				},
				{
					"name":       "mcode-genomics-summary",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-genomics-summary",
				},
				{
					"name":       "nbs-summary",
					"definition": "http://hl7.org/fhir/us/newborn-screening/OperationDefinition/Patient-nbs-summary",
				},
				{
					"name":       "ecr-summary",
					"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Patient-ecr-summary",
				},
				{
					"name":       "elr-summary",
					"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/Patient-elr-summary",
				},
				{
					"name":       "rtpbc-summary",
					"definition": "http://hl7.org/fhir/us/carin-rtpbc/OperationDefinition/Patient-rtpbc-summary",
				},
				{
					"name":       "nhsn-hai-summary",
					"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-hai-summary",
				},
				{
					"name":       "mcode-trial-match",
					"definition": "http://hl7.org/fhir/us/codex-clinical-trial-matching/OperationDefinition/Patient-mcode-trial-match",
				},
				{
					"name":       "ra-coding-gap-report",
					"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-ra-coding-gap-report",
				},
				{
					"name":       "nhsn-ach-summary",
					"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-ach-summary",
				},
				{
					"name":       "burden-reduction-summary",
					"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/Patient-burden-reduction-summary",
				},
				{
					"name":       "mcode-trial-summary",
					"definition": "http://hl7.org/fhir/us/codex-clinical-trial-matching/OperationDefinition/Patient-mcode-trial-summary",
				},
				{
					"name":       "pacio-splasch-summary",
					"definition": "http://hl7.org/fhir/us/pacio-splasch/OperationDefinition/Patient-pacio-splasch-summary",
				},
				{
					"name":       "vulcan-rwd-summary",
					"definition": "http://hl7.org/fhir/uv/vulcan-rwd/OperationDefinition/Patient-vulcan-rwd-summary",
				},
				{
					"name":       "codex-rttd-summary",
					"definition": "http://hl7.org/fhir/us/codex-radiation-therapy/OperationDefinition/Patient-codex-rttd-summary",
				},
				{
					"name":       "sdoh-care-bundle",
					"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/Patient-sdoh-care-bundle",
				},
				{
					"name":       "pdex-provider-everything",
					"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-provider-everything",
				},
				{
					"name":       "pdex-payer-exchange",
					"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-exchange",
				},
				{
					"name":       "pdex-payer-summary",
					"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-summary",
				},
				{
					"name":       "ccda",
					"definition": "http://flint.fhir.org/OperationDefinition/Patient-ccda",
				},
			}
		case "Location":
			entry["operation"] = []map[string]string{
				{
					"name":       "saner-capacity-summary",
					"definition": "http://hl7.org/fhir/uv/saner/OperationDefinition/Location-saner-capacity-summary",
				},
			}
		case "Immunization":
			entry["operation"] = []map[string]string{
				{
					"name":       "iis-submit",
					"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/Immunization-iis-submit",
				},
			}
		case "Procedure":
			entry["operation"] = []map[string]string{
				{
					"name":       "mcode-radiotherapy-record",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Procedure-mcode-radiotherapy-record",
				},
			}
		case "Organization":
			entry["operation"] = []map[string]string{
				{
					"name":       "fast-verify",
					"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Organization-fast-verify",
				},
				{
					"name":       "ndh-directory-summary",
					"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Organization-ndh-directory-summary",
				},
				{
					"name":       "udap-register",
					"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-register",
				},
				{
					"name":       "udap-trust-summary",
					"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-trust-summary",
				},
			}
		case "Condition":
			entry["operation"] = []map[string]string{
				{
					"name":       "stage-cancer",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Condition-stage-cancer",
				},
			}
		case "Coverage":
			entry["operation"] = []map[string]string{
				{
					"name":       "formulary-coverage",
					"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/Coverage-formulary-coverage",
				},
			}
		case "PractitionerRole":
			entry["operation"] = []map[string]string{
				{
					"name":       "find-providers",
					"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-providers",
				},
			}
		case "DiagnosticReport":
			entry["operation"] = []map[string]string{
				{
					"name":       "evaluate",
					"definition": "http://flint.fhir.org/OperationDefinition/DiagnosticReport-evaluate",
				},
				{
					"name":       "elr-submit",
					"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/DiagnosticReport-elr-submit",
				},
				{
					"name":       "mcode-genomics-report",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/DiagnosticReport-mcode-genomics-report",
				},
				{
					"name":       "nbs-submit",
					"definition": "http://hl7.org/fhir/us/newborn-screening/OperationDefinition/DiagnosticReport-nbs-submit",
				},
			}
		case "Observation":
			entry["operation"] = []map[string]string{
				{
					"name":       "lastn",
					"definition": "http://hl7.org/fhir/OperationDefinition/Observation-lastn",
				},
				{
					"name":       "stats",
					"definition": "http://hl7.org/fhir/OperationDefinition/Observation-stats",
				},
				{
					"name":       "reportable-labs",
					"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/Observation-reportable-labs",
				},
				{
					"name":       "mcode-disease-status",
					"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Observation-mcode-disease-status",
				},
				{
					"name":       "pacio-splasch-record",
					"definition": "http://hl7.org/fhir/us/pacio-splasch/OperationDefinition/Observation-pacio-splasch-record",
				},
			}
		case "Encounter":
			entry["operation"] = []map[string]string{
				{
					"name":       "everything",
					"definition": "http://hl7.org/fhir/OperationDefinition/Encounter-everything",
				},
				{
					"name":       "admit",
					"definition": "http://flint.fhir.org/OperationDefinition/Encounter-admit",
				},
				{
					"name":       "transfer",
					"definition": "http://flint.fhir.org/OperationDefinition/Encounter-transfer",
				},
				{
					"name":       "discharge",
					"definition": "http://flint.fhir.org/OperationDefinition/Encounter-discharge",
				},
				{
					"name":       "ecr-report",
					"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Encounter-ecr-report",
				},
				{
					"name":       "nhsn-hai-report",
					"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Encounter-nhsn-hai-report",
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
		case "QuestionnaireResponse":
			entry["operation"] = []map[string]string{
				{
					"name":       "extract",
					"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/QuestionnaireResponse-extract",
				},
				{
					"name":       "pacio-assess",
					"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-assess",
				},
				{
					"name":       "sdoh-assess",
					"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/QuestionnaireResponse-sdoh-assess",
				},
			}
		case "ServiceRequest":
			entry["operation"] = []map[string]string{
				{
					"name":       "crd",
					"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
				},
				{
					"name":       "collect-specimen",
					"definition": "http://flint.fhir.org/OperationDefinition/ServiceRequest-collect-specimen",
				},
				{
					"name":       "sdoh-referral",
					"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-referral",
				},
				{
					"name":       "physical-activity-referral",
					"definition": "http://hl7.org/fhir/us/physical-activity/OperationDefinition/ServiceRequest-physical-activity-referral",
				},
				{
					"name":       "codex-rttd-plan",
					"definition": "http://hl7.org/fhir/us/codex-radiation-therapy/OperationDefinition/ServiceRequest-codex-rttd-plan",
				},
			}
		case "MedicationRequest":
			entry["operation"] = []map[string]string{
				{
					"name":       "crd",
					"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
				},
				{
					"name":       "check-interactions",
					"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-check-interactions",
				},
				{
					"name":       "dispense",
					"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-dispense",
				},
			}
		case "CarePlan":
			entry["operation"] = []map[string]string{
				{
					"name":       "evaluate",
					"definition": "http://flint.fhir.org/OperationDefinition/CarePlan-evaluate",
				},
			}
		}
		resEntries = append(resEntries, entry)
	}
	seenTypes["Group"] = true
	resEntries = append(resEntries, map[string]any{
		"type":              "Group",
		"profile":           "http://hl7.org/fhir/StructureDefinition/Group",
		"versioning":        "versioned-update",
		"readHistory":       true,
		"updateCreate":      true,
		"conditionalCreate": true,
		"conditionalRead":   "full-support",
		"conditionalUpdate": true,
		"conditionalDelete": "single",
		"referencePolicy":   refPolicy,
		"interaction":       interactions,
		"operation": []map[string]string{
			{
				"name":       "export",
				"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/group-export",
			},
			{
				"name":       "everything",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-everything",
			},
			{
				"name":       "add",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-add",
			},
			{
				"name":       "remove",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-remove",
			},
			{
				"name":       "member-add",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-add",
			},
			{
				"name":       "member-remove",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-remove",
			},
			{
				"name":       "confirm-attribution-list",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/confirm-attribution-list",
			},
			{
				"name":       "atr-summary",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/Group-atr-summary",
			},
			{
				"name":       "davinci-data-export",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/DavinciDataExport",
			},
			{
				"name":       "pdex-provider-member-match",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Group-pdex-provider-member-match",
			},
		},
	})
	seenTypes["AuditEvent"] = true
	resEntries = append(resEntries, map[string]any{
		"type":        "AuditEvent",
		"profile":     "http://hl7.org/fhir/StructureDefinition/AuditEvent",
		"interaction": []map[string]string{{"code": "read"}, {"code": "search-type"}},
		"searchParam": []map[string]string{
			{"name": "action", "type": "token"},
			{"name": "subtype", "type": "token"},
			{"name": "outcome", "type": "token"},
			{"name": "agent", "type": "token"},
			{"name": "patient", "type": "reference"},
			{"name": "entity", "type": "reference"},
			{"name": "entity-type", "type": "token"},
			{"name": "entity-id", "type": "token"},
		},
		"operation": []map[string]string{
			{
				"name":       "verify-integrity",
				"definition": "http://flint.fhir.org/OperationDefinition/AuditEvent-verify-integrity",
			},
		},
	})

	for _, rt := range fhirutil.AllR4ResourceTypes() {
		if seenTypes[rt] {
			continue
		}
		if _, registered := s.protoRegistry[rt]; !registered {
			continue
		}
		sp := spDefs[rt]
		if len(sp) == 0 {
			sp = defaultSearchParams
		}
		sp = mergeCustomSearchParams(rt, sp)
		entry := map[string]any{
			"type":              rt,
			"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
			"versioning":        "versioned-update",
			"readHistory":       true,
			"updateCreate":      true,
			"conditionalCreate": true,
			"conditionalRead":   "full-support",
			"conditionalUpdate": true,
			"conditionalDelete": "single",
			"referencePolicy":   refPolicy,
			"interaction":       interactions,
			"searchParam":       sp,
		}
		if supProfs := usCoreSupportedProfiles(rt); len(supProfs) > 0 {
			entry["supportedProfile"] = supProfs
		}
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
		resEntries = append(resEntries, entry)
	}
	s.igMu.RLock()
	var extraIGTypes []string
	if s.igState != nil {
		for rt := range s.igState.supportedProfiles {
			if !seenTypes[rt] {
				if _, registered := s.protoRegistry[rt]; registered {
					extraIGTypes = append(extraIGTypes, rt)
				}
			}
		}
	}
	s.igMu.RUnlock()
	if len(extraIGTypes) > 0 {
		sort.Strings(extraIGTypes)
		for _, rt := range extraIGTypes {
			seenTypes[rt] = true
			sp := spDefs[rt]
			if len(sp) == 0 {
				sp = defaultSearchParams
			}
			sp = mergeCustomSearchParams(rt, sp)
			resEntries = append(resEntries, map[string]any{
				"type":              rt,
				"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
				"supportedProfile":  s.igSupportedProfilesForType(rt),
				"versioning":        "versioned-update",
				"readHistory":       true,
				"updateCreate":      true,
				"conditionalCreate": true,
				"conditionalRead":   "full-support",
				"conditionalUpdate": true,
				"conditionalDelete": "single",
				"referencePolicy":   refPolicy,
				"interaction":       interactions,
				"searchParam":       sp,
			})
		}
	}
	smartCfg := s.resolveSMARTConfig(r)
	tenant := ""
	if r != nil {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	implURL := strings.TrimRight(requestBaseURL(r), "/")
	if implURL == "" {
		implURL = "https://flint-fhir.io"
	}
	implURL += "/fhir/r4/" + tenant

	cap := map[string]any{
		"resourceType": "CapabilityStatement",
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/uv/application-feature/StructureDefinition/feature",
				"extension": []map[string]any{
					{
						"url":            "definition",
						"valueCanonical": "http://hl7.org/fhir/uv/tx-tests/FeatureDefinition/test-version",
					},
					{
						"url":       "value",
						"valueCode": "1.9.3",
					},
				},
			},
			{
				"url": "http://hl7.org/fhir/uv/application-feature/StructureDefinition/feature",
				"extension": []map[string]any{
					{
						"url":            "definition",
						"valueCanonical": "http://hl7.org/fhir/uv/tx-ecosystem/FeatureDefinition/CodeSystemAsParameter",
					},
					{
						"url":          "value",
						"valueBoolean": true,
					},
				},
			},
		},
		"url":         implURL + "/metadata",
		"version":     Version,
		"name":        "FlintFHIRServer",
		"title":       "Flint FHIR R4 Server",
		"status":      "active",
		"date":        serviceBaseURLTimestamp,
		"kind":        "instance",
		"fhirVersion": "4.0.1",
		"implementation": map[string]any{
			"description": "Flint FHIR R4 Server",
			"url":         implURL,
		},
		"instantiates": []string{
			"http://hl7.org/fhir/CapabilityStatement/terminology-server",
			"http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server",
			"http://hl7.org/fhir/uv/ipa/CapabilityStatement/ipa-server",
			"http://hl7.org/fhir/uv/ips/CapabilityStatement/ips-server",
			"http://hl7.org/fhir/uv/bulkdata/CapabilityStatement/bulk-data",
			"http://hl7.org/fhir/us/davinci-hrex/CapabilityStatement/hrex-server",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/CapabilityStatement/plan-net",
			"http://hl7.org/fhir/us/davinci-drug-formulary/CapabilityStatement/usdf-server",
			"http://hl7.org/fhir/us/carin-bb/CapabilityStatement/c4bb",
			"http://hl7.org/fhir/us/davinci-pdex/CapabilityStatement/pdex-server",
			"http://hl7.org/fhir/us/davinci-pas/CapabilityStatement/pas-server",
			"http://hl7.org/fhir/us/davinci-dtr/CapabilityStatement/dtr-payer-service",
			"http://hl7.org/fhir/us/central-cancer-registry-reporting/CapabilityStatement/central-cancer-registry-reporting-ehr",
			"http://hl7.org/fhir/us/cancer-reporting/CapabilityStatement/pathology-data-sharing-ehr",
			"http://hl7.org/fhir/us/us-quality-core/CapabilityStatement/us-quality-core-server",
		},
		"format":      []string{"json", "application/fhir+json", "xml", "application/fhir+xml", "application/xml", "text/xml", "application/fhir+ndjson", "application/x-protobuf", "application/fhir+protobuf"},
		"patchFormat": []string{"application/json-patch+json", "application/fhir+json", "application/fhir+xml"},
		"software": map[string]any{
			"name":        "Flint FHIR Server",
			"version":     Version,
			"releaseDate": serviceBaseURLTimestamp,
		},
		"rest": []map[string]any{
			{
				"mode": "server",
				"security": map[string]any{
					"cors": true,
					"service": []map[string]any{
						{
							"coding": []map[string]string{
								{
									"system":  "http://terminology.hl7.org/CodeSystem/restful-security-service",
									"code":    "SMART-on-FHIR",
									"display": "SMART-on-FHIR",
								},
							},
							"text": "OAuth2 using SMART-on-FHIR v2.0.0 profile (see http://hl7.org/fhir/smart-app-launch)",
						},
					},
					"extension": []map[string]any{
						{
							"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/oauth-uris",
							"extension": []map[string]string{
								{"url": "authorize", "valueUri": smartCfg.AuthorizationEndpoint},
								{"url": "token", "valueUri": smartCfg.TokenEndpoint},
								{"url": "introspect", "valueUri": smartCfg.IntrospectionEndpoint},
								{"url": "register", "valueUri": smartCfg.RegistrationEndpoint},
								{"url": "revoke", "valueUri": smartCfg.RevocationEndpoint},
							},
						},
					},
				},
				"resource": resEntries,
				"interaction": []map[string]string{
					{"code": "transaction"},
					{"code": "batch"},
					{"code": "search-system"},
					{"code": "history-system"},
				},
				"compartment": []string{
					"http://hl7.org/fhir/CompartmentDefinition/patient",
					"http://hl7.org/fhir/CompartmentDefinition/encounter",
					"http://hl7.org/fhir/CompartmentDefinition/practitioner",
					"http://hl7.org/fhir/CompartmentDefinition/relatedPerson",
					"http://hl7.org/fhir/CompartmentDefinition/device",
				},
				"operation": []map[string]any{
					{
						"name":       "validate",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-validate",
					},
					{
						"name":       "graph",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-graph",
					},
					{
						"name":       "everything",
						"definition": "http://hl7.org/fhir/OperationDefinition/Patient-everything",
					},
					{
						"name":       "summary",
						"definition": "http://hl7.org/fhir/uv/ips/OperationDefinition/summary",
					},
					{
						"name":       "docref",
						"definition": "http://hl7.org/fhir/us/core/OperationDefinition/docref",
					},
					{
						"name":       "provenance",
						"definition": "http://flint.fhir.org/OperationDefinition/Resource-provenance",
					},
					{
						"name":       "document",
						"definition": "http://hl7.org/fhir/OperationDefinition/Composition-document",
					},
					{
						"name":       "match",
						"definition": "http://hl7.org/fhir/OperationDefinition/Patient-match",
					},
					{
						"name":       "member-match",
						"definition": "http://hl7.org/fhir/us/davinci-hrex/OperationDefinition/member-match",
					},
					{
						"name":       "submit",
						"definition": "http://hl7.org/fhir/OperationDefinition/Claim-submit",
					},
					{
						"name":       "populate",
						"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/Questionnaire-populate",
					},
					{
						"name":       "extract",
						"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/QuestionnaireResponse-extract",
					},
					{
						"name":       "evaluate-measure",
						"definition": "http://hl7.org/fhir/OperationDefinition/Measure-evaluate-measure",
					},
					{
						"name":       "care-gaps",
						"definition": "http://hl7.org/fhir/us/davinci-deqm/OperationDefinition/care-gaps",
					},
					{
						"name":       "meta",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta",
					},
					{
						"name":       "meta-add",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta-add",
					},
					{
						"name":       "meta-delete",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta-delete",
					},
					{
						"name":       "export",
						"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/export",
					},
					{
						"name":       "import",
						"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/import",
					},
					{
						"name":       "purge",
						"definition": "http://hl7.org/fhir/OperationDefinition/Patient-purge",
					},
					{
						"name":       "expunge",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-expunge",
					},
					{
						"name":       "reindex",
						"definition": "http://flint.fhir.org/OperationDefinition/Resource-reindex",
					},
					{
						"name":       "apply",
						"definition": "http://hl7.org/fhir/OperationDefinition/PlanDefinition-apply",
					},
					{
						"name":       "diff",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-diff",
					},
					{
						"name":       "expand",
						"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-expand",
					},
					{
						"name":       "validate-code",
						"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-validate-code",
					},
					{
						"name":       "lookup",
						"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-lookup",
					},
					{
						"name":       "subsumes",
						"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-subsumes",
					},
					{
						"name":       "translate",
						"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-translate",
					},
					{
						"name":       "closure",
						"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-closure",
					},
					{
						"name":       "versions",
						"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-versions",
					},
					{
						"name":       "data-requirements",
						"definition": "http://hl7.org/fhir/OperationDefinition/Library-data-requirements",
					},
					{
						"name":       "fhirpath",
						"definition": "http://flint.fhir.org/OperationDefinition/Resource-fhirpath",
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
						"name":       "subscriptions-ws",
						"definition": "http://flint.fhir.org/OperationDefinition/Subscription-websocket",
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
						"name":       "add",
						"definition": "http://hl7.org/fhir/OperationDefinition/Group-add",
					},
					{
						"name":       "remove",
						"definition": "http://hl7.org/fhir/OperationDefinition/Group-remove",
					},
					{
						"name":       "lastn",
						"definition": "http://hl7.org/fhir/OperationDefinition/Observation-lastn",
					},
					{
						"name":       "stats",
						"definition": "http://hl7.org/fhir/OperationDefinition/Observation-stats",
					},
					{
						"name":       "merge",
						"definition": "http://hl7.org/fhir/OperationDefinition/Patient-merge",
					},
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
					{
						"name":       "subset",
						"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-subset",
					},
					{
						"name":       "implements",
						"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-implements",
					},
					{
						"name":       "snapshot",
						"definition": "http://hl7.org/fhir/OperationDefinition/StructureDefinition-snapshot",
					},
					{
						"name":       "process-message",
						"definition": "http://hl7.org/fhir/OperationDefinition/MessageHeader-process-message",
					},
					{
						"name":       "transform",
						"definition": "http://hl7.org/fhir/OperationDefinition/StructureMap-transform",
					},
					{
						"name":       "preferred-id",
						"definition": "http://hl7.org/fhir/OperationDefinition/NamingSystem-preferred-id",
					},
					{
						"name":       "inquire",
						"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-inquiry",
					},
					{
						"name":       "package",
						"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/questionnaire-package",
					},
					{
						"name":       "find-matches",
						"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-find-matches",
					},
					{
						"name":       "convert",
						"definition": "http://hl7.org/fhir/OperationDefinition/Resource-convert",
					},
					{
						"name":       "submit-attachment",
						"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/submit-attachment",
					},
					{
						"name":       "evaluate",
						"definition": "http://hl7.org/fhir/uv/cpg/OperationDefinition/cpg-library-evaluate",
					},
					{
						"name":       "health-cards-issue",
						"definition": "http://hl7.org/fhir/uv/shc-vaccination/OperationDefinition/Patient-i-health-cards-issue",
					},
					{
						"name":       "pcde",
						"definition": "http://hl7.org/fhir/us/davinci-pcde/OperationDefinition/PCDE",
					},
					{
						"name":       "evaluate-eligibility",
						"definition": "http://flint.fhir.org/OperationDefinition/ResearchStudy-evaluate-eligibility",
					},
					{
						"name":       "predetermine",
						"definition": "http://hl7.org/fhir/OperationDefinition/Claim-predetermine",
					},
					{
						"name":       "evaluate-risk-condition-category",
						"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/evaluate-risk-condition-category",
					},
					{
						"name":       "crd",
						"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
					},
					{
						"name":       "immds-forecast",
						"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/immds-forecast",
					},
					{
						"name":       "gfe-submit",
						"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/gfe-submit",
					},
					{
						"name":       "member-add",
						"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-add",
					},
					{
						"name":       "member-remove",
						"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-remove",
					},
					{
						"name":       "confirm-attribution-list",
						"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/confirm-attribution-list",
					},
					{
						"name":       "check-interactions",
						"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-check-interactions",
					},
					{
						"name":       "process-notification",
						"definition": "http://hl7.org/fhir/us/davinci-notifications/OperationDefinition/process-notification",
					},
					{
						"name":       "ihe-pix",
						"definition": "https://profiles.ihe.net/ITI/PIXm/OperationDefinition/IHE.PIXm.pix",
					},
					{
						"name":       "collect-specimen",
						"definition": "http://flint.fhir.org/OperationDefinition/ServiceRequest-collect-specimen",
					},
					{
						"name":       "bulk-member-match",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/BulkMemberMatch",
					},
					{
						"name":       "davinci-data-export",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/DavinciDataExport",
					},
					{
						"name":       "admit",
						"definition": "http://flint.fhir.org/OperationDefinition/Encounter-admit",
					},
					{
						"name":       "transfer",
						"definition": "http://flint.fhir.org/OperationDefinition/Encounter-transfer",
					},
					{
						"name":       "discharge",
						"definition": "http://flint.fhir.org/OperationDefinition/Encounter-discharge",
					},
					{
						"name":       "dispense",
						"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-dispense",
					},
					{
						"name":       "find-providers",
						"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-providers",
					},
					{
						"name":       "find-services",
						"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-services",
					},
					{
						"name":       "sdoh-referral",
						"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-referral",
					},
					{
						"name":       "sdoh-summary",
						"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-summary",
					},
					{
						"name":       "carin-bb",
						"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb",
					},
					{
						"name":       "carin-bb-summary",
						"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb-summary",
					},
					{
						"name":       "ecr-report",
						"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Encounter-ecr-report",
					},
					{
						"name":       "ersd-lookup",
						"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/ersd-lookup",
					},
					{
						"name":       "decease",
						"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Patient-decease",
					},
					{
						"name":       "mcode-summary",
						"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-summary",
					},
					{
						"name":       "stage-cancer",
						"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Condition-stage-cancer",
					},
					{
						"name":       "formulary-lookup",
						"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/MedicationKnowledge-formulary-lookup",
					},
					{
						"name":       "formulary-coverage",
						"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/Coverage-formulary-coverage",
					},
					{
						"name":       "iti-65",
						"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.ProvideBundle",
					},
					{
						"name":       "iti-67",
						"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.FindDocumentReferences",
					},
					{
						"name":       "find-subject-variants",
						"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-variants",
					},
					{
						"name":       "find-subject-tx-implications",
						"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-tx-implications",
					},
					{
						"name":       "pacio-summary",
						"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-summary",
					},
					{
						"name":       "pacio-assess",
						"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-assess",
					},
					{
						"name":       "nhsn-hai-report",
						"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Encounter-nhsn-hai-report",
					},
					{
						"name":       "nhsn-acute-care",
						"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-acute-care",
					},
					{
						"name":       "ra-evaluate-risk",
						"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/MeasureReport-ra-evaluate-risk",
					},
					{
						"name":       "ra-coding-gap-report",
						"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-ra-coding-gap-report",
					},
					{
						"name":       "cdex-submit-attachment",
						"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-submit-attachment",
					},
					{
						"name":       "nhsn-dqm-evaluate",
						"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-dqm-evaluate",
					},
					{
						"name":       "nhsn-ach-summary",
						"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-ach-summary",
					},
					{
						"name":       "dtr-questionnaire-package",
						"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/Questionnaire-dtr-questionnaire-package",
					},
					{
						"name":       "pas-inquire",
						"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-pas-inquire",
					},
					{
						"name":       "burden-reduction-summary",
						"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/Patient-burden-reduction-summary",
					},
					{
						"name":       "mcode-trial-summary",
						"definition": "http://hl7.org/fhir/us/codex-clinical-trial-matching/OperationDefinition/Patient-mcode-trial-summary",
					},
					{
						"name":       "ndh-verify",
						"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/VerificationResult-ndh-verify",
					},
					{
						"name":       "ndh-directory-summary",
						"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Organization-ndh-directory-summary",
					},
					{
						"name":       "udap-register",
						"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-register",
					},
					{
						"name":       "udap-trust-summary",
						"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-trust-summary",
					},
					{
						"name":       "pdex-provider-member-match",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Group-pdex-provider-member-match",
					},
					{
						"name":       "pdex-provider-everything",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-provider-everything",
					},
					{
						"name":       "pdex-payer-exchange",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-exchange",
					},
					{
						"name":       "pdex-payer-summary",
						"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-summary",
					},
					{
						"name":       "run",
						"definition": "http://hl7.org/fhir/uv/sql-on-fhir/OperationDefinition/ViewDefinition-run",
					},
					{
						"name":       "sql",
						"definition": "http://flint.fhir.org/OperationDefinition/ViewDefinition-sql",
					},
					{
						"name":       "sync-analytics",
						"definition": "http://flint.fhir.org/OperationDefinition/System-sync-analytics",
					},
					{
						"name":       "install-ig",
						"definition": "http://flint.fhir.org/OperationDefinition/System-install-ig",
					},
					{
						"name":       "igs",
						"definition": "http://flint.fhir.org/OperationDefinition/System-igs",
					},
					{
						"name":       "ingest-hl7v2",
						"definition": "http://flint.fhir.org/OperationDefinition/System-ingest-hl7v2",
					},
					{
						"name":       "import-ccda",
						"definition": "http://flint.fhir.org/OperationDefinition/System-import-ccda",
					},
					{
						"name":       "ccda",
						"definition": "http://flint.fhir.org/OperationDefinition/Patient-ccda",
					},
				},
			},
		},
	}

	if igs := s.igImplementationGuideCanonicals(); len(igs) > 0 {
		cap["implementationGuide"] = igs
	}

	return cap
}
