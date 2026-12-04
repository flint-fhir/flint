package doris

import (
	"strings"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

// CoreRow is implemented by every proto2type-generated *dorisschema.Fhir*RowDoris struct.
type CoreRow interface {
	TableName() string
	Columns() []string
	Values() []any
	ScanRow(scanner dorisschema.DorisScanner) error
}

// CoreTableSpec describes one of the 29 strongly-typed Apache Doris 4.x core clinical
// or directory tables.
type CoreTableSpec struct {
	ResType       string
	TableName     string
	PatientScoped bool
	HasEventMonth bool
	Descriptor    dorisschema.DorisTableDescriptor
	NewRow        func() CoreRow
}

var (
	coreTableSpecsByResType   map[string]*CoreTableSpec
	coreTableSpecsOrdered     []*CoreTableSpec
	patientScopedTableNames   []string
	directoryCoreTableNames   []string
	allPatientScopedDorisTbls []string
)

func init() {
	descByTable := make(map[string]dorisschema.DorisTableDescriptor, len(dorisschema.CoreTablesDorisTables))
	for _, d := range dorisschema.CoreTablesDorisTables {
		descByTable[d.TableName] = d
	}

	specs := []*CoreTableSpec{
		// 24 patient-scoped core clinical tables (colocated in azra_patient_group)
		{ResType: "Patient", TableName: "fhir_patient", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirPatientRowDoris{} }},
		{ResType: "Encounter", TableName: "fhir_encounter", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirEncounterRowDoris{} }},
		{ResType: "Condition", TableName: "fhir_condition", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirConditionRowDoris{} }},
		{ResType: "Observation", TableName: "fhir_observation", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirObservationRowDoris{} }},
		{ResType: "MedicationRequest", TableName: "fhir_medication_request", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirMedicationRequestRowDoris{} }},
		{ResType: "DiagnosticReport", TableName: "fhir_diagnostic_report", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirDiagnosticReportRowDoris{} }},
		{ResType: "Procedure", TableName: "fhir_procedure", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirProcedureRowDoris{} }},
		{ResType: "AllergyIntolerance", TableName: "fhir_allergy_intolerance", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirAllergyIntoleranceRowDoris{} }},
		{ResType: "Immunization", TableName: "fhir_immunization", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirImmunizationRowDoris{} }},
		{ResType: "DocumentReference", TableName: "fhir_document_reference", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirDocumentReferenceRowDoris{} }},
		{ResType: "CarePlan", TableName: "fhir_care_plan", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirCarePlanRowDoris{} }},
		{ResType: "ServiceRequest", TableName: "fhir_service_request", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirServiceRequestRowDoris{} }},
		{ResType: "Appointment", TableName: "fhir_appointment", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirAppointmentRowDoris{} }},
		{ResType: "Specimen", TableName: "fhir_specimen", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirSpecimenRowDoris{} }},
		{ResType: "MedicationAdministration", TableName: "fhir_medication_administration", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirMedicationAdministrationRowDoris{} }},
		{ResType: "MedicationDispense", TableName: "fhir_medication_dispense", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirMedicationDispenseRowDoris{} }},
		{ResType: "MedicationStatement", TableName: "fhir_medication_statement", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirMedicationStatementRowDoris{} }},
		{ResType: "FamilyMemberHistory", TableName: "fhir_family_member_history", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirFamilyMemberHistoryRowDoris{} }},
		{ResType: "Coverage", TableName: "fhir_coverage", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirCoverageRowDoris{} }},
		{ResType: "Consent", TableName: "fhir_consent", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirConsentRowDoris{} }},
		{ResType: "Task", TableName: "fhir_task", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirTaskRowDoris{} }},
		{ResType: "ImagingStudy", TableName: "fhir_imaging_study", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirImagingStudyRowDoris{} }},
		{ResType: "ResearchSubject", TableName: "fhir_research_subject", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirResearchSubjectRowDoris{} }},
		{ResType: "Communication", TableName: "fhir_communication", PatientScoped: true, HasEventMonth: true, NewRow: func() CoreRow { return &dorisschema.FhirCommunicationRowDoris{} }},

		// 5 non-patient directory / reference core tables (HASH(res_id))
		{ResType: "Practitioner", TableName: "fhir_practitioner", PatientScoped: false, NewRow: func() CoreRow { return &dorisschema.FhirPractitionerRowDoris{} }},
		{ResType: "Organization", TableName: "fhir_organization", PatientScoped: false, NewRow: func() CoreRow { return &dorisschema.FhirOrganizationRowDoris{} }},
		{ResType: "Location", TableName: "fhir_location", PatientScoped: false, NewRow: func() CoreRow { return &dorisschema.FhirLocationRowDoris{} }},
		{ResType: "Medication", TableName: "fhir_medication", PatientScoped: false, NewRow: func() CoreRow { return &dorisschema.FhirMedicationRowDoris{} }},
		{ResType: "PractitionerRole", TableName: "fhir_practitioner_role", PatientScoped: false, NewRow: func() CoreRow { return &dorisschema.FhirPractitionerRoleRowDoris{} }},
	}

	coreTableSpecsByResType = make(map[string]*CoreTableSpec, len(specs))
	coreTableSpecsOrdered = specs
	for _, s := range specs {
		s.Descriptor = descByTable[s.TableName]
		coreTableSpecsByResType[strings.ToLower(s.ResType)] = s
		if s.PatientScoped {
			patientScopedTableNames = append(patientScopedTableNames, s.TableName)
			allPatientScopedDorisTbls = append(allPatientScopedDorisTbls, s.TableName)
		} else {
			directoryCoreTableNames = append(directoryCoreTableNames, s.TableName)
		}
	}

	// Add 2 hot child tables + 4 shared colocated tables to azra_patient_group list.
	allPatientScopedDorisTbls = append(allPatientScopedDorisTbls,
		"fhir_observation_component",
		"fhir_patient_identifier",
		"fhir_extension",
		"fhir_resource_index",
		"fhir_resource_element",
		"fhir_resource_history",
	)
}

// LookupCoreTable returns the CoreTableSpec for a FHIR R4 resource type (case-insensitive).
func LookupCoreTable(resType string) (*CoreTableSpec, bool) {
	spec, ok := coreTableSpecsByResType[strings.ToLower(strings.TrimSpace(resType))]
	return spec, ok
}

// IsPatientScopedCore reports whether resType is one of the 24 patient-scoped core tables.
func IsPatientScopedCore(resType string) bool {
	spec, ok := LookupCoreTable(resType)
	return ok && spec.PatientScoped
}

// AllCoreTableSpecs returns the ordered list of all 29 core table specs.
func AllCoreTableSpecs() []*CoreTableSpec {
	out := make([]*CoreTableSpec, len(coreTableSpecsOrdered))
	copy(out, coreTableSpecsOrdered)
	return out
}

// PatientScopedCoreTableNames returns the 24 patient-scoped core table names.
func PatientScopedCoreTableNames() []string {
	out := make([]string, len(patientScopedTableNames))
	copy(out, patientScopedTableNames)
	return out
}

// DirectoryCoreTableNames returns the 5 non-patient directory/reference core table names.
func DirectoryCoreTableNames() []string {
	out := make([]string, len(directoryCoreTableNames))
	copy(out, directoryCoreTableNames)
	return out
}

// AllPatientGroupTableNames returns all 30 tables colocated in azra_patient_group.
func AllPatientGroupTableNames() []string {
	out := make([]string, len(allPatientScopedDorisTbls))
	copy(out, allPatientScopedDorisTbls)
	return out
}

// AllResourceSearchTables returns the 29 core tables + fhir_resource_index for system-wide
// untyped searches and exports.
func AllResourceSearchTables() []string {
	out := make([]string, 0, len(coreTableSpecsOrdered)+1)
	for _, s := range coreTableSpecsOrdered {
		out = append(out, s.TableName)
	}
	out = append(out, "fhir_resource_index")
	return out
}

// NonPatientBucketKey returns the deterministic shard key stored in patient_id on shared
// colocated tables (fhir_extension, fhir_resource_element, fhir_resource_index,
// fhir_resource_history) for resources with no patient association, preventing bucket skew.
func NonPatientBucketKey(resID string) string {
	return "__res:" + strings.TrimSpace(resID)
}

// ResolveTableForResourceType returns the physical Doris table storing primary records for resType
// (either one of the 29 fhir_<type> core tables or fhir_resource_index for the 117 rare types).
func ResolveTableForResourceType(resType string) (tableName string, isCore bool) {
	if tbl, ok := store.CoreResourceTableName(resType); ok {
		return tbl, true
	}
	return "fhir_resource_index", false
}
