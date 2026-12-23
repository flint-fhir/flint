package doris

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

func buildPopulatedCoreRow(
	spec *CoreTableSpec,
	res *EncodedResource,
	pm protoreflect.Message,
	encID string,
	tok searchTokenArrays,
	covered map[string]bool,
) (CoreRow, []dorisschema.FhirObservationComponentRowDoris, []dorisschema.FhirPatientIdentifierRowDoris) {
	ef := makeEnvelopeFields(res, pm, encID, tok, covered)
	row := spec.NewRow()
	applyEnvelopeToCoreRow(row, ef)

	var obsComps []dorisschema.FhirObservationComponentRowDoris
	var patIDs []dorisschema.FhirPatientIdentifierRowDoris

	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		patIDs = extractPatientRow(r, res, pm, covered)
	case *dorisschema.FhirEncounterRowDoris:
		extractEncounterRow(r, pm, covered)
	case *dorisschema.FhirConditionRowDoris:
		extractConditionRow(r, pm, covered)
	case *dorisschema.FhirObservationRowDoris:
		obsComps = extractObservationRow(r, res, pm, covered)
	case *dorisschema.FhirMedicationRequestRowDoris:
		extractMedicationRequestRow(r, pm, covered)
	case *dorisschema.FhirDiagnosticReportRowDoris:
		extractDiagnosticReportRow(r, pm, covered)
	case *dorisschema.FhirProcedureRowDoris:
		extractProcedureRow(r, pm, covered)
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		extractAllergyIntoleranceRow(r, pm, covered)
	case *dorisschema.FhirImmunizationRowDoris:
		extractImmunizationRow(r, pm, covered)
	case *dorisschema.FhirDocumentReferenceRowDoris:
		extractDocumentReferenceRow(r, pm, covered)
	case *dorisschema.FhirCarePlanRowDoris:
		extractCarePlanRow(r, pm, covered)
	case *dorisschema.FhirServiceRequestRowDoris:
		extractServiceRequestRow(r, pm, covered)
	case *dorisschema.FhirAppointmentRowDoris:
		extractAppointmentRow(r, pm, covered)
	case *dorisschema.FhirSpecimenRowDoris:
		extractSpecimenRow(r, pm, covered)
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		extractMedicationAdminRow(r, pm, covered)
	case *dorisschema.FhirMedicationDispenseRowDoris:
		extractMedicationDispenseRow(r, pm, covered)
	case *dorisschema.FhirMedicationStatementRowDoris:
		extractMedicationStatementRow(r, pm, covered)
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		extractFamilyMemberHistoryRow(r, pm, covered)
	case *dorisschema.FhirCoverageRowDoris:
		extractCoverageRow(r, pm, covered)
	case *dorisschema.FhirConsentRowDoris:
		extractConsentRow(r, pm, covered)
	case *dorisschema.FhirTaskRowDoris:
		extractTaskRow(r, pm, covered)
	case *dorisschema.FhirImagingStudyRowDoris:
		extractImagingStudyRow(r, pm, covered)
	case *dorisschema.FhirResearchSubjectRowDoris:
		extractResearchSubjectRow(r, pm, covered)
	case *dorisschema.FhirCommunicationRowDoris:
		extractCommunicationRow(r, pm, covered)
	case *dorisschema.FhirPractitionerRowDoris:
		extractPractitionerRow(r, pm, covered)
	case *dorisschema.FhirOrganizationRowDoris:
		extractOrganizationRow(r, pm, covered)
	case *dorisschema.FhirLocationRowDoris:
		extractLocationRow(r, pm, covered)
	case *dorisschema.FhirMedicationRowDoris:
		extractMedicationRow(r, pm, covered)
	case *dorisschema.FhirPractitionerRoleRowDoris:
		extractPractitionerRoleRow(r, pm, covered)
	}
	return row, obsComps, patIDs
}

func applyCoreRowToMessage(
	resType string,
	row CoreRow,
	obsComps []dorisschema.FhirObservationComponentRowDoris,
	patIDs []dorisschema.FhirPatientIdentifierRowDoris,
	pm protoreflect.Message,
) {
	ef := readEnvelopeFromCoreRow(row)
	applyEnvelopeToMessage(pm, ef)

	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		applyPatientRowToProto(r, patIDs, pm)
	case *dorisschema.FhirEncounterRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.ServiceProviderRef != nil {
			setRefField(pm, "service_provider", *r.ServiceProviderRef)
		}
	case *dorisschema.FhirConditionRowDoris:
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirObservationRowDoris:
		applyObservationRowToProto(r, obsComps, pm)
	case *dorisschema.FhirMedicationRequestRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Intent != nil {
			setEnumCode(pm, "intent", *r.Intent)
		}
		if r.Priority != nil {
			setEnumCode(pm, "priority", *r.Priority)
		}
		if r.DoNotPerform != nil {
			setPrimBool(pm, "do_not_perform", *r.DoNotPerform)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirDiagnosticReportRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
		if r.Conclusion != nil {
			setPrimString(pm, "conclusion", *r.Conclusion)
		}
	case *dorisschema.FhirProcedureRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		if r.PatientRef != nil {
			setRefField(pm, "patient", *r.PatientRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirImmunizationRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.PatientRef != nil {
			setRefField(pm, "patient", *r.PatientRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
		if r.PrimarySource != nil {
			setPrimBool(pm, "primary_source", *r.PrimarySource)
		}
		if r.LotNumber != nil {
			setPrimString(pm, "lot_number", *r.LotNumber)
		}
	case *dorisschema.FhirDocumentReferenceRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.DocStatus != nil {
			setEnumCode(pm, "doc_status", *r.DocStatus)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.Description != nil {
			setPrimString(pm, "description", *r.Description)
		}
	case *dorisschema.FhirCarePlanRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Intent != nil {
			setEnumCode(pm, "intent", *r.Intent)
		}
		if r.Title != nil {
			setPrimString(pm, "title", *r.Title)
		}
		if r.Description != nil {
			setPrimString(pm, "description", *r.Description)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirServiceRequestRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Intent != nil {
			setEnumCode(pm, "intent", *r.Intent)
		}
		if r.Priority != nil {
			setEnumCode(pm, "priority", *r.Priority)
		}
		if r.DoNotPerform != nil {
			setPrimBool(pm, "do_not_perform", *r.DoNotPerform)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirAppointmentRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Description != nil {
			setPrimString(pm, "description", *r.Description)
		}
	case *dorisschema.FhirSpecimenRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.ContextRef != nil {
			setRefField(pm, "context", *r.ContextRef)
		}
	case *dorisschema.FhirMedicationDispenseRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.ContextRef != nil {
			setRefField(pm, "context", *r.ContextRef)
		}
	case *dorisschema.FhirMedicationStatementRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.ContextRef != nil {
			setRefField(pm, "context", *r.ContextRef)
		}
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.PatientRef != nil {
			setRefField(pm, "patient", *r.PatientRef)
		}
		if r.Name != nil {
			setPrimString(pm, "name", *r.Name)
		}
	case *dorisschema.FhirCoverageRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubscriberID != nil {
			setPrimString(pm, "subscriber_id", *r.SubscriberID)
		}
		if r.BeneficiaryRef != nil {
			setRefField(pm, "beneficiary", *r.BeneficiaryRef)
		}
		if r.Network != nil {
			setPrimString(pm, "network", *r.Network)
		}
	case *dorisschema.FhirConsentRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.PatientRef != nil {
			setRefField(pm, "patient", *r.PatientRef)
		}
	case *dorisschema.FhirTaskRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Intent != nil {
			setEnumCode(pm, "intent", *r.Intent)
		}
		if r.Priority != nil {
			setEnumCode(pm, "priority", *r.Priority)
		}
		if r.Description != nil {
			setPrimString(pm, "description", *r.Description)
		}
		if r.ForRef != nil {
			setRefField(pm, "for", *r.ForRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirImagingStudyRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
		if r.Description != nil {
			setPrimString(pm, "description", *r.Description)
		}
	case *dorisschema.FhirResearchSubjectRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.StudyRef != nil {
			setRefField(pm, "study", *r.StudyRef)
		}
		if r.IndividualRef != nil {
			setRefField(pm, "individual", *r.IndividualRef)
		}
		if r.AssignedArm != nil {
			setPrimString(pm, "assigned_arm", *r.AssignedArm)
		}
		if r.ActualArm != nil {
			setPrimString(pm, "actual_arm", *r.ActualArm)
		}
	case *dorisschema.FhirCommunicationRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Priority != nil {
			setEnumCode(pm, "priority", *r.Priority)
		}
		if r.SubjectRef != nil {
			setRefField(pm, "subject", *r.SubjectRef)
		}
		if r.EncounterRef != nil {
			setRefField(pm, "encounter", *r.EncounterRef)
		}
	case *dorisschema.FhirPractitionerRowDoris:
		if r.Active != nil {
			setPrimBool(pm, "active", *r.Active)
		}
		if r.Gender != nil {
			setEnumCode(pm, "gender", *r.Gender)
		}
	case *dorisschema.FhirOrganizationRowDoris:
		if r.Active != nil {
			setPrimBool(pm, "active", *r.Active)
		}
		if r.Name != nil {
			setPrimString(pm, "name", *r.Name)
		}
	case *dorisschema.FhirLocationRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
		if r.Name != nil {
			setPrimString(pm, "name", *r.Name)
		}
		if r.Mode != nil {
			setEnumCode(pm, "mode", *r.Mode)
		}
	case *dorisschema.FhirMedicationRowDoris:
		if r.Status != nil {
			setEnumCode(pm, "status", *r.Status)
		}
	case *dorisschema.FhirPractitionerRoleRowDoris:
		if r.Active != nil {
			setPrimBool(pm, "active", *r.Active)
		}
		if r.PractitionerRef != nil {
			setRefField(pm, "practitioner", *r.PractitionerRef)
		}
		if r.OrganizationRef != nil {
			setRefField(pm, "organization", *r.OrganizationRef)
		}
	}
	_ = resType
}
