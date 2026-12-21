package doris

import (
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

type searchTokenArrays struct {
	strings     dorisschema.DorisStringArray
	codes       dorisschema.DorisStringArray
	references  dorisschema.DorisStringArray
	uris        dorisschema.DorisStringArray
	priCode     string
	priCodeSys  string
	priDateLow  *time.Time
	priDateHigh *time.Time
	priQty      *float64
	priUnitCode string
	priUnitSys  string
}

func extractSearchTokenArrays(idx *store.SearchIndexes, isDeleted bool) searchTokenArrays {
	var out searchTokenArrays
	if idx == nil || isDeleted {
		return out
	}

	seenStr := make(map[string]bool)
	for _, s := range idx.Strings {
		val := strings.ToLower(strings.TrimSpace(s.SpValue))
		if val == "" {
			continue
		}
		tok := s.SpName + "=" + val
		if !seenStr[tok] {
			seenStr[tok] = true
			out.strings = append(out.strings, tok)
		}
	}
	sort.Strings(out.strings)

	seenCode := make(map[string]bool)
	for _, t := range idx.Tokens {
		full := t.SpName + "=" + t.SpSystem + "|" + t.SpValue
		if !seenCode[full] {
			seenCode[full] = true
			out.codes = append(out.codes, full)
		}
		bare := t.SpName + "=|" + t.SpValue
		if !seenCode[bare] {
			seenCode[bare] = true
			out.codes = append(out.codes, bare)
		}
		if out.priCode == "" && (t.SpName == "code" || t.SpName == "vaccine-code") && t.SpValue != "" {
			out.priCode = t.SpValue
			out.priCodeSys = t.SpSystem
		}
	}
	sort.Strings(out.codes)

	seenRef := make(map[string]bool)
	for _, r := range idx.References {
		refVal := r.TargetID
		if r.TargetType != "" {
			refVal = r.TargetType + "/" + r.TargetID
		}
		entry := r.SpName + "=" + refVal
		if !seenRef[entry] {
			seenRef[entry] = true
			out.references = append(out.references, entry)
		}
		bare := r.SpName + "=" + r.TargetID
		if !seenRef[bare] {
			seenRef[bare] = true
			out.references = append(out.references, bare)
		}
	}
	sort.Strings(out.references)

	seenURI := make(map[string]bool)
	for _, u := range idx.URIs {
		if u.SpValue == "" {
			continue
		}
		entry := u.SpName + "=" + u.SpValue
		if !seenURI[entry] {
			seenURI[entry] = true
			out.uris = append(out.uris, entry)
		}
	}
	sort.Strings(out.uris)

	for _, d := range idx.Dates {
		if out.priDateLow == nil || (d.SpName == "date" || d.SpName == "effective" || d.SpName == "birthdate" || d.SpName == "authoredon") {
			low := d.SpLow.UTC()
			high := d.SpHigh.UTC()
			out.priDateLow = &low
			out.priDateHigh = &high
			if d.SpName == "date" || d.SpName == "effective" {
				break
			}
		}
	}

	for _, q := range idx.Quantities {
		if out.priQty == nil || q.SpName == "value-quantity" {
			val := q.SpValue
			out.priQty = &val
			out.priUnitCode = q.SpCode
			out.priUnitSys = q.SpSystem
			if q.SpName == "value-quantity" {
				break
			}
		}
	}

	return out
}

func extractPrimaryRefs(resType, resID string, idx *store.SearchIndexes, pm protoreflect.Message) (patRefID, encRefID string) {
	if strings.EqualFold(resType, "Patient") {
		patRefID = resID
	}
	if strings.EqualFold(resType, "Encounter") {
		encRefID = resID
	}
	if idx != nil {
		for _, r := range idx.References {
			if patRefID == "" && (strings.EqualFold(r.TargetType, "Patient") || r.SpName == "patient" || r.SpName == "beneficiary") {
				patRefID = r.TargetID
			}
			if encRefID == "" && (strings.EqualFold(r.TargetType, "Encounter") || r.SpName == "encounter" || r.SpName == "context") {
				encRefID = r.TargetID
			}
		}
	}
	if pm != nil && pm.IsValid() {
		if patRefID == "" {
			for _, fName := range []string{"subject", "patient", "beneficiary", "individual", "for"} {
				if ref, _ := extractRefField(pm, fName); strings.HasPrefix(ref, "Patient/") {
					patRefID = strings.TrimPrefix(ref, "Patient/")
					break
				}
			}
		}
		if encRefID == "" {
			for _, fName := range []string{"encounter", "context"} {
				if ref, _ := extractRefField(pm, fName); strings.HasPrefix(ref, "Encounter/") {
					encRefID = strings.TrimPrefix(ref, "Encounter/")
					break
				}
			}
		}
	}
	return patRefID, encRefID
}

func buildResourceIndexRow(res *EncodedResource, encID string, tok searchTokenArrays, hasExt bool) *dorisschema.FhirResourceIndexRowDoris {
	row := &dorisschema.FhirResourceIndexRowDoris{
		PatientID:             res.PatientID,
		ResType:               res.ResType,
		ResID:                 res.ResID,
		TenantID:              res.TenantID,
		FhirPatientRefID:      res.FhirPatientRefID,
		ResVersion:            res.ResVersion,
		IsDeleted:             res.IsDeleted,
		RecordStatus:          res.RecordStatus,
		SourceKind:            "FHIR_R4",
		OriginSourceRecordID:  res.OriginSourceRecordID,
		PublicationGeneration: res.PublicationGeneration,
		LastUpdated:           res.LastUpdated,
		HasExtensions:         hasExt,
		PrimaryDateLow:        tok.priDateLow,
		PrimaryDateHigh:       tok.priDateHigh,
		PrimaryQuantity:       tok.priQty,
		StringTokens:          nonNilStrArr(tok.strings),
		CodeTokens:            nonNilStrArr(tok.codes),
		ReferenceTokens:       nonNilStrArr(tok.references),
		URITokens:             nonNilStrArr(tok.uris),
	}
	if res.IdempotencyKey != "" {
		k := res.IdempotencyKey
		row.IdempotencyKey = &k
	}
	if encID != "" {
		row.EncounterID = &encID
	}
	if tok.priCodeSys != "" {
		row.PrimaryCodeSys = &tok.priCodeSys
	}
	if tok.priCode != "" {
		row.PrimaryCode = &tok.priCode
	}
	if tok.priUnitSys != "" {
		row.PrimaryUnitSys = &tok.priUnitSys
	}
	if tok.priUnitCode != "" {
		row.PrimaryUnitCode = &tok.priUnitCode
	}
	return row
}

func buildEmptyCoreRow(spec *CoreTableSpec, res *EncodedResource, encID string, tok searchTokenArrays) CoreRow {
	ef := makeEnvelopeFields(res, nil, encID, tok, nil)
	row := spec.NewRow()
	applyEnvelopeToCoreRow(row, ef)
	return row
}

func setCoreFlags(row CoreRow, hasExt, hasOverflow, hasChild bool) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirEncounterRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirConditionRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirObservationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirMedicationRequestRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirDiagnosticReportRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirProcedureRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirImmunizationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirDocumentReferenceRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirCarePlanRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirServiceRequestRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirAppointmentRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirSpecimenRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirMedicationDispenseRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirMedicationStatementRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirCoverageRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirConsentRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirTaskRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirImagingStudyRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirResearchSubjectRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirCommunicationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirPractitionerRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirOrganizationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirLocationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirMedicationRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	case *dorisschema.FhirPractitionerRoleRowDoris:
		r.HasExtensions, r.HasOverflowElements, r.HasChildRows = hasExt, hasOverflow, hasChild
	}
}

// CoreRowMetadata returns key envelope metadata extracted from any scanned CoreRow.
type CoreRowMetadata struct {
	PatientID             string
	ResID                 string
	TenantID              string
	FhirPatientRefID      string
	ResVersion            int32
	IsDeleted             bool
	RecordStatus          string
	OriginSourceRecordID  string
	PublicationGeneration int64
	LastUpdated           time.Time
	IdempotencyKey        string
	HasExtensions         bool
	HasOverflowElements   bool
	HasChildRows          bool
	EncounterID           string
	CodeSystem            string
	Code                  string
	EffectiveStart        *time.Time
	EffectiveEnd          *time.Time
	ValueQuantity         *float64
	ValueUnitSys          string
	ValueUnitCode         string
	StringTokens          []string
	CodeTokens            []string
	ReferenceTokens       []string
	URITokens             []string
}

func extractCoreRowMetadata(row CoreRow) CoreRowMetadata {
	if row == nil {
		return CoreRowMetadata{}
	}
	// Every CoreRow starts with either PatientEnvelope (24 cols) + ClinicalCommonFields (12 cols)
	// or DirectoryEnvelope (21 cols) + ClinicalCommonFields (12 cols).
	vals := row.Values()
	cols := row.Columns()
	if len(vals) == 0 || len(cols) == 0 {
		return CoreRowMetadata{}
	}
	var m CoreRowMetadata
	for i, col := range cols {
		v := vals[i]
		switch col {
		case "patient_id":
			m.PatientID, _ = v.(string)
		case "res_id":
			m.ResID, _ = v.(string)
		case "tenant_id":
			m.TenantID, _ = v.(string)
		case "fhir_patient_ref_id":
			m.FhirPatientRefID, _ = v.(string)
		case "res_version":
			m.ResVersion, _ = v.(int32)
		case "is_deleted":
			m.IsDeleted, _ = v.(bool)
		case "record_status":
			m.RecordStatus, _ = v.(string)
		case "origin_source_record_id":
			m.OriginSourceRecordID, _ = v.(string)
		case "publication_generation":
			m.PublicationGeneration, _ = v.(int64)
		case "last_updated":
			m.LastUpdated, _ = v.(time.Time)
		case "idempotency_key":
			if p, ok := v.(*string); ok && p != nil {
				m.IdempotencyKey = *p
			}
		case "has_extensions":
			m.HasExtensions, _ = v.(bool)
		case "has_overflow_elements":
			m.HasOverflowElements, _ = v.(bool)
		case "has_child_rows":
			m.HasChildRows, _ = v.(bool)
		case "encounter_id":
			if p, ok := v.(*string); ok && p != nil {
				m.EncounterID = *p
			}
		case "code_system":
			if p, ok := v.(*string); ok && p != nil {
				m.CodeSystem = *p
			}
		case "code":
			if p, ok := v.(*string); ok && p != nil {
				m.Code = *p
			}
		case "effective_start":
			if p, ok := v.(*time.Time); ok && p != nil {
				t := *p
				m.EffectiveStart = &t
			}
		case "effective_end":
			if p, ok := v.(*time.Time); ok && p != nil {
				t := *p
				m.EffectiveEnd = &t
			}
		case "value_quantity":
			if p, ok := v.(*float64); ok && p != nil {
				f := *p
				m.ValueQuantity = &f
			}
		case "value_unit_sys":
			if p, ok := v.(*string); ok && p != nil {
				m.ValueUnitSys = *p
			}
		case "value_unit_code":
			if p, ok := v.(*string); ok && p != nil {
				m.ValueUnitCode = *p
			}
		case "string_tokens":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				m.StringTokens = []string(a)
			}
		case "code_tokens":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				m.CodeTokens = []string(a)
			}
		case "reference_tokens":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				m.ReferenceTokens = []string(a)
			}
		case "uri_tokens":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				m.URITokens = []string(a)
			}
		}
	}
	return m
}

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
