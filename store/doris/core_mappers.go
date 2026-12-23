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
