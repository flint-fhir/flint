package doris

import (
	"slices"
	"sort"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func hasRecordStatusColumn(tblName string) bool {
	switch tblName {
	case "fhir_patient_identifier", "fhir_observation_component", "fhir_extension", "fhir_resource_element":
		return false
	default:
		return true
	}
}

func findReassignColIndices(cols []string) (patIdx, genIdx, delIdx, statusIdx int) {
	patIdx, genIdx, delIdx, statusIdx = -1, -1, -1, -1
	for idx, c := range cols {
		switch c {
		case "patient_id":
			patIdx = idx
		case "publication_generation":
			genIdx = idx
		case "is_deleted":
			delIdx = idx
		case "record_status":
			statusIdx = idx
		}
	}
	return patIdx, genIdx, delIdx, statusIdx
}

func applyTombstoneValues(tb []any, fromPatientID string, rowPubGen int64, patIdx, genIdx, delIdx, statusIdx int) {
	if patIdx >= 0 {
		tb[patIdx] = fromPatientID
	}
	if genIdx >= 0 {
		tb[genIdx] = rowPubGen
	}
	if delIdx >= 0 {
		tb[delIdx] = true
	}
	if statusIdx >= 0 {
		tb[statusIdx] = "MERGED_OUT"
	}
}

func extractRowTypeAndID(tblName string, row CoreRow) (string, string) {
	switch r := row.(type) {
	case *dorisschema.FhirResourceIndexRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirResourceHistoryRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirExtensionRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirResourceElementRowDoris:
		return r.ResType, r.ResID
	case *dorisschema.FhirPatientIdentifierRowDoris:
		return "Patient", r.ResID
	case *dorisschema.FhirObservationComponentRowDoris:
		return "Observation", r.ResID
	default:
		meta := extractCoreRowMetadata(row)
		for _, spec := range AllCoreTableSpecs() {
			if spec.TableName == tblName {
				return spec.ResType, meta.ResID
			}
		}
		return "", meta.ResID
	}
}

func extractRowPubGen(row CoreRow) int64 {
	switch r := row.(type) {
	case *dorisschema.FhirPatientIdentifierRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirObservationComponentRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirExtensionRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceElementRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceIndexRowDoris:
		return r.PublicationGeneration
	case *dorisschema.FhirResourceHistoryRowDoris:
		return r.PublicationGeneration
	default:
		return extractCoreRowMetadata(row).PublicationGeneration
	}
}

func rewriteMovedRow(row CoreRow, fromPatientID, toPatientID string, pubGen int64) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientIdentifierRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		if r.System != nil && *r.System == AzraAPIDSystem && r.Value != nil && *r.Value == fromPatientID {
			toVal := toPatientID
			r.Value = &toVal
		}
	case *dorisschema.FhirPatientRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		rewritePatientCoreRowAPID(r, fromPatientID, toPatientID)
	case *dorisschema.FhirResourceIndexRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
		r.CodeTokens = dorisschema.DorisStringArray(
			rewriteAPIDCodeTokens([]string(r.CodeTokens), fromPatientID, toPatientID, false),
		)
	case *dorisschema.FhirObservationComponentRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirExtensionRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirResourceElementRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	case *dorisschema.FhirResourceHistoryRowDoris:
		r.PatientID = toPatientID
		r.PublicationGeneration = pubGen
	default:
		setCorePatientIDAndGen(row, toPatientID, pubGen)
	}
}

func rewritePatientCoreRowAPID(r *dorisschema.FhirPatientRowDoris, fromPatientID, toPatientID string) {
	if r == nil {
		return
	}
	r.CodeTokens = dorisschema.DorisStringArray(
		rewriteAPIDCodeTokens([]string(r.CodeTokens), fromPatientID, toPatientID, true),
	)
	if r.PrimaryMrn != nil && *r.PrimaryMrn == fromPatientID {
		toMRN := toPatientID
		r.PrimaryMrn = &toMRN
	}
	if len(r.AllMrns) > 0 {
		updated := make(dorisschema.DorisStringArray, len(r.AllMrns))
		for i, mrn := range r.AllMrns {
			if mrn == fromPatientID {
				updated[i] = toPatientID
			} else {
				updated[i] = mrn
			}
		}
		r.AllMrns = updated
	}
}

func rewriteAPIDCodeTokens(tokens []string, fromPatientID, toPatientID string, includeBare bool) []string {
	if len(tokens) == 0 {
		return tokens
	}
	oldFull := "identifier=" + AzraAPIDSystem + "|" + fromPatientID
	newFull := "identifier=" + AzraAPIDSystem + "|" + toPatientID
	oldBare := "identifier=|" + fromPatientID
	newBare := "identifier=|" + toPatientID

	hasOldFull := slices.Contains(tokens, oldFull)
	if !includeBare && !hasOldFull {
		return tokens
	}

	seen := make(map[string]bool, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		replaced := tok
		switch tok {
		case oldFull:
			replaced = newFull
		case oldBare:
			if includeBare || hasOldFull {
				replaced = newBare
			}
		}
		if !seen[replaced] {
			seen[replaced] = true
			out = append(out, replaced)
		}
	}
	sort.Strings(out)
	return out
}

func rewriteSearchIndexesAPID(idx *store.SearchIndexes, fromPatientID, toPatientID string) *store.SearchIndexes {
	if idx == nil {
		return nil
	}
	cloned := cloneSearchIndexes(idx)
	for i := range cloned.Tokens {
		t := &cloned.Tokens[i]
		if t.SpName == "identifier" && t.SpSystem == AzraAPIDSystem && t.SpValue == fromPatientID {
			t.SpValue = toPatientID
		}
	}
	return cloned
}

func rewriteProtoAPID(resType string, protoBytes []byte, fromID, toID string) []byte {
	if len(protoBytes) == 0 {
		return protoBytes
	}
	md := fhirutil.AllR4ResourceDescriptors()[resType]
	if md == nil {
		return protoBytes
	}
	dyn := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, dyn); err != nil {
		return protoBytes
	}
	idFD := md.Fields().ByName("identifier")
	if idFD == nil || !idFD.IsList() || !dyn.Has(idFD) {
		return protoBytes
	}
	list := dyn.Mutable(idFD).List()
	changed := false
	for i := 0; i < list.Len(); i++ {
		item := list.Get(i).Message()
		if readPrimString(item, "system") == AzraAPIDSystem && readPrimString(item, "value") == fromID {
			valFD := item.Descriptor().Fields().ByName("value")
			if valFD != nil && valFD.Kind() == protoreflect.MessageKind {
				valMsg := item.Mutable(valFD).Message()
				if innerFD := valMsg.Descriptor().Fields().ByName("value"); innerFD != nil && innerFD.Kind() == protoreflect.StringKind {
					valMsg.Set(innerFD, protoreflect.ValueOfString(toID))
					changed = true
				}
			}
		}
	}
	if !changed {
		return protoBytes
	}
	out, err := proto.Marshal(dyn)
	if err != nil {
		return protoBytes
	}
	return out
}

func setCorePatientIDAndGen(row CoreRow, patientID string, pubGen int64) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirEncounterRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirConditionRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirObservationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationRequestRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirDiagnosticReportRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirProcedureRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirImmunizationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirDocumentReferenceRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCarePlanRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirServiceRequestRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirAppointmentRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirSpecimenRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationDispenseRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirMedicationStatementRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCoverageRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirConsentRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirTaskRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirImagingStudyRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirResearchSubjectRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	case *dorisschema.FhirCommunicationRowDoris:
		r.PatientID, r.PublicationGeneration = patientID, pubGen
	}
}
