package server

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
