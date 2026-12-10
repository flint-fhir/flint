package validation

import fhirkitval "github.com/flint-fhir/flint/fhirkit/validation"

// Standard FHIR R4 Primitive Format Regexes
var (
	IDRegex       = fhirkitval.IDRegex
	DateRegex     = fhirkitval.DateRegex
	DateTimeRegex = fhirkitval.DateTimeRegex
	InstantRegex  = fhirkitval.InstantRegex
)

// Standard Required ValueSets in FHIR R4
var (
	AdministrativeGenderValueSet                 = fhirkitval.AdministrativeGenderValueSet
	ObservationStatusValueSet                    = fhirkitval.ObservationStatusValueSet
	ConditionClinicalStatusValueSet              = fhirkitval.ConditionClinicalStatusValueSet
	ConditionVerificationStatusValueSet          = fhirkitval.ConditionVerificationStatusValueSet
	EncounterStatusValueSet                      = fhirkitval.EncounterStatusValueSet
	MedicationRequestStatusValueSet              = fhirkitval.MedicationRequestStatusValueSet
	MedicationRequestIntentValueSet              = fhirkitval.MedicationRequestIntentValueSet
	RequestPriorityValueSet                      = fhirkitval.RequestPriorityValueSet
	AllergyIntoleranceClinicalStatusValueSet     = fhirkitval.AllergyIntoleranceClinicalStatusValueSet
	AllergyIntoleranceVerificationStatusValueSet = fhirkitval.AllergyIntoleranceVerificationStatusValueSet
	AllergyIntoleranceTypeValueSet               = fhirkitval.AllergyIntoleranceTypeValueSet
	AllergyIntoleranceCriticalityValueSet        = fhirkitval.AllergyIntoleranceCriticalityValueSet
	ProcedureStatusValueSet                      = fhirkitval.ProcedureStatusValueSet
	DiagnosticReportStatusValueSet               = fhirkitval.DiagnosticReportStatusValueSet
	ImmunizationStatusValueSet                   = fhirkitval.ImmunizationStatusValueSet
	SpecimenStatusValueSet                       = fhirkitval.SpecimenStatusValueSet
	LocationStatusValueSet                       = fhirkitval.LocationStatusValueSet
	LocationModeValueSet                         = fhirkitval.LocationModeValueSet
	DocumentReferenceStatusValueSet              = fhirkitval.DocumentReferenceStatusValueSet
	CarePlanStatusValueSet                       = fhirkitval.CarePlanStatusValueSet
	CarePlanIntentValueSet                       = fhirkitval.CarePlanIntentValueSet
	CareTeamStatusValueSet                       = fhirkitval.CareTeamStatusValueSet
	GoalLifecycleStatusValueSet                  = fhirkitval.GoalLifecycleStatusValueSet
	ServiceRequestStatusValueSet                 = fhirkitval.ServiceRequestStatusValueSet
	ServiceRequestIntentValueSet                 = fhirkitval.ServiceRequestIntentValueSet
	CoverageStatusValueSet                       = fhirkitval.CoverageStatusValueSet
	QuestionnaireResponseStatusValueSet          = fhirkitval.QuestionnaireResponseStatusValueSet
	MedicationDispenseStatusValueSet             = fhirkitval.MedicationDispenseStatusValueSet
	MedicationStatusValueSet                     = fhirkitval.MedicationStatusValueSet
	DeviceStatusValueSet                         = fhirkitval.DeviceStatusValueSet
)

// ResourceSchema represents validation rules derived from a FHIR StructureDefinition.
type ResourceSchema = fhirkitval.ResourceSchema

// DefaultSchemas returns StructureDefinition validation schemas for all official HL7 FHIR R4 resource types.
func DefaultSchemas() map[string]ResourceSchema {
	return fhirkitval.DefaultSchemas()
}
