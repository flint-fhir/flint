package store

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// FormatETag formats a positive integer resource version as a weak HTTP ETag per FHIR R4 (e.g., W/"1").
func FormatETag(version int) string {
	return fmt.Sprintf(`W/"%d"`, version)
}

// ParseETagVersion parses an HTTP ETag or If-Match header (e.g., W/"3", "3", or 3) into a positive version integer.
func ParseETagVersion(etag string) (int, error) {
	s := strings.TrimSpace(etag)
	if s == "" {
		return 0, fmt.Errorf("%w: empty value", ErrInvalidETag)
	}
	if strings.HasPrefix(s, "W/") || strings.HasPrefix(s, "w/") {
		s = strings.TrimSpace(s[2:])
		if len(s) < 2 || !strings.HasPrefix(s, `"`) || !strings.HasSuffix(s, `"`) {
			return 0, fmt.Errorf("%w: %q", ErrInvalidETag, etag)
		}
		s = s[1 : len(s)-1]
	} else if strings.HasPrefix(s, `"`) || strings.HasSuffix(s, `"`) {
		if len(s) < 2 || !strings.HasPrefix(s, `"`) || !strings.HasSuffix(s, `"`) {
			return 0, fmt.Errorf("%w: %q", ErrInvalidETag, etag)
		}
		s = s[1 : len(s)-1]
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidETag, etag)
	}
	return v, nil
}

// CanonicalCompartmentType returns the canonical HL7 FHIR R4 compartment resource type
// ("Patient", "Encounter", "Practitioner", "RelatedPerson", or "Device"), or "" if s is not a compartment type.
func CanonicalCompartmentType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "patient":
		return "Patient"
	case "encounter":
		return "Encounter"
	case "practitioner":
		return "Practitioner"
	case "relatedperson":
		return "RelatedPerson"
	case "device":
		return "Device"
	default:
		return ""
	}
}

// IsCompartmentType returns true if s is one of the 5 HL7 FHIR R4 compartment types
// (Patient, Encounter, Practitioner, RelatedPerson, Device).
func IsCompartmentType(s string) bool {
	return CanonicalCompartmentType(s) != ""
}

var patientCompartmentTypes = map[string]bool{
	"Account":                     true,
	"AdverseEvent":                true,
	"AllergyIntolerance":          true,
	"Appointment":                 true,
	"AppointmentResponse":         true,
	"AuditEvent":                  true,
	"Basic":                       true,
	"BodyStructure":               true,
	"CarePlan":                    true,
	"CareTeam":                    true,
	"ChargeItem":                  true,
	"Claim":                       true,
	"ClaimResponse":               true,
	"ClinicalImpression":          true,
	"Communication":               true,
	"CommunicationRequest":        true,
	"Composition":                 true,
	"Condition":                   true,
	"Consent":                     true,
	"Coverage":                    true,
	"CoverageEligibilityRequest":  true,
	"CoverageEligibilityResponse": true,
	"DetectedIssue":               true,
	"Device":                      true,
	"DeviceRequest":               true,
	"DeviceUseStatement":          true,
	"DiagnosticReport":            true,
	"DocumentManifest":            true,
	"DocumentReference":           true,
	"Encounter":                   true,
	"EnrollmentRequest":           true,
	"EpisodeOfCare":               true,
	"ExplanationOfBenefit":        true,
	"FamilyMemberHistory":         true,
	"Flag":                        true,
	"Goal":                        true,
	"ImagingStudy":                true,
	"Immunization":                true,
	"ImmunizationEvaluation":      true,
	"ImmunizationRecommendation":  true,
	"Invoice":                     true,
	"List":                        true,
	"MeasureReport":               true,
	"Media":                       true,
	"MedicationAdministration":    true,
	"MedicationDispense":          true,
	"MedicationRequest":           true,
	"MedicationStatement":         true,
	"MolecularSequence":           true,
	"NutritionOrder":              true,
	"Observation":                 true,
	"PaymentNotice":               true,
	"PaymentReconciliation":       true,
	"Person":                      true,
	"Procedure":                   true,
	"Provenance":                  true,
	"QuestionnaireResponse":       true,
	"RelatedPerson":               true,
	"RequestGroup":                true,
	"ResearchSubject":             true,
	"RiskAssessment":              true,
	"Schedule":                    true,
	"ServiceRequest":              true,
	"Specimen":                    true,
	"SupplyDelivery":              true,
	"SupplyRequest":               true,
	"Task":                        true,
	"VisionPrescription":          true,
}

// IsPatientCompartmentResourceType returns true if the resource type is a clinical
// resource scoped to the HL7 FHIR R4 Patient compartment (CompartmentDefinition-patient).
func IsPatientCompartmentResourceType(resType string) bool {
	return patientCompartmentTypes[resType]
}

// PatientCompartmentResourceTypes returns the sorted list of clinical resource types
// belonging to the HL7 FHIR R4 Patient compartment.
func PatientCompartmentResourceTypes() []string {
	out := make([]string, 0, len(patientCompartmentTypes))
	for rt := range patientCompartmentTypes {
		out = append(out, rt)
	}
	sort.Strings(out)
	return out
}

// IndexesBelongToPatientCompartment verifies whether the extracted SearchIndexes of an incoming
// resource link it to the expected patientID compartment.
func IndexesBelongToPatientCompartment(resType, resID string, idx *SearchIndexes, patientID string) bool {
	if strings.EqualFold(resType, "Patient") {
		return resID == "" || resID == patientID
	}
	if !IsPatientCompartmentResourceType(resType) {
		return true
	}
	if idx == nil {
		return false
	}
	matchedOwnPatient := false
	for _, ref := range idx.References {
		if ref.TargetType == "Patient" || ref.TargetType == "" || ref.SpName == "patient" || ref.SpName == "subject" {
			if ref.TargetID != "" && ref.TargetID != patientID {
				return false
			}
			if ref.TargetID == patientID {
				matchedOwnPatient = true
			}
		}
	}
	return matchedOwnPatient
}

// DefaultGraphLinksForResource returns the built-in US Core / FHIR R4 clinical GraphDefinition links
// for the given starting resource type when no explicit GraphDefinition.link list is provided.
func DefaultGraphLinksForResource(resType string) []GraphLink {
	switch resType {
	case "Patient":
		return []GraphLink{
			{
				Path: "Patient.managingOrganization",
				Target: []GraphTarget{
					{Type: "Organization"},
				},
			},
			{
				Path: "Patient.generalPractitioner",
				Target: []GraphTarget{
					{Type: "Practitioner"},
					{Type: "Organization"},
				},
			},
			{
				Target: []GraphTarget{
					{
						Type:   "Encounter",
						Params: "patient={ref}",
						Link: []GraphLink{
							{
								Path: "Encounter.participant.individual",
								Target: []GraphTarget{
									{Type: "Practitioner"},
								},
							},
							{
								Path: "Encounter.location.location",
								Target: []GraphTarget{
									{Type: "Location"},
								},
							},
							{
								Path: "Encounter.serviceProvider",
								Target: []GraphTarget{
									{Type: "Organization"},
								},
							},
						},
					},
					{
						Type:   "DiagnosticReport",
						Params: "patient={ref}",
						Link: []GraphLink{
							{
								Path: "DiagnosticReport.result",
								Target: []GraphTarget{
									{Type: "Observation"},
								},
							},
						},
					},
					{
						Type:   "Observation",
						Params: "patient={ref}",
						Link: []GraphLink{
							{
								Path: "Observation.specimen",
								Target: []GraphTarget{
									{Type: "Specimen"},
								},
							},
						},
					},
					{
						Params: "*={ref}",
					},
				},
			},
		}
	case "Encounter":
		return []GraphLink{
			{
				Target: []GraphTarget{
					{
						Params: "",
					},
					{
						Params: "*={ref}",
					},
				},
			},
		}
	default:
		return []GraphLink{
			{
				Target: []GraphTarget{
					{
						Params: "",
					},
					{
						Params: "*={ref}",
					},
				},
			},
		}
	}
}

// USCoreResourceTypes lists the 29 core clinical and directory FHIR R4 resource types
// that receive strongly-typed, zero-blob columnar tables (fhir_patient, fhir_observation,
// etc.) in Apache Doris 4.x.
var USCoreResourceTypes = []string{
	"Patient",
	"Encounter",
	"Condition",
	"Observation",
	"MedicationRequest",
	"DiagnosticReport",
	"Procedure",
	"AllergyIntolerance",
	"Immunization",
	"DocumentReference",
	"CarePlan",
	"ServiceRequest",
	"Appointment",
	"Specimen",
	"MedicationAdministration",
	"MedicationDispense",
	"MedicationStatement",
	"FamilyMemberHistory",
	"Coverage",
	"Consent",
	"Task",
	"ImagingStudy",
	"ResearchSubject",
	"Communication",
	"Practitioner",
	"Organization",
	"Location",
	"Medication",
	"PractitionerRole",
}

var usCoreTableNames = map[string]string{
	"patient":                  "fhir_patient",
	"encounter":                "fhir_encounter",
	"condition":                "fhir_condition",
	"observation":              "fhir_observation",
	"medicationrequest":        "fhir_medication_request",
	"diagnosticreport":         "fhir_diagnostic_report",
	"procedure":                "fhir_procedure",
	"allergyintolerance":       "fhir_allergy_intolerance",
	"immunization":             "fhir_immunization",
	"documentreference":        "fhir_document_reference",
	"careplan":                 "fhir_care_plan",
	"servicerequest":           "fhir_service_request",
	"appointment":              "fhir_appointment",
	"specimen":                 "fhir_specimen",
	"medicationadministration": "fhir_medication_administration",
	"medicationdispense":       "fhir_medication_dispense",
	"medicationstatement":      "fhir_medication_statement",
	"familymemberhistory":      "fhir_family_member_history",
	"coverage":                 "fhir_coverage",
	"consent":                  "fhir_consent",
	"task":                     "fhir_task",
	"imagingstudy":             "fhir_imaging_study",
	"researchsubject":          "fhir_research_subject",
	"communication":            "fhir_communication",
	"practitioner":             "fhir_practitioner",
	"organization":             "fhir_organization",
	"location":                 "fhir_location",
	"medication":               "fhir_medication",
	"practitionerrole":         "fhir_practitioner_role",
}

// CoreResourceTableName returns the strongly-typed columnar projection table name (e.g. "fhir_observation")
// for a US Core FHIR R4 resource type, or ("", false) for long-tail resource types.
func CoreResourceTableName(resType string) (string, bool) {
	tbl, ok := usCoreTableNames[strings.ToLower(strings.TrimSpace(resType))]
	return tbl, ok
}
