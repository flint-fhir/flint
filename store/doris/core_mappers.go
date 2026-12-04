package doris

import (
	"fmt"
	"sort"
	"strconv"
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

// envelopeFields captures the common envelope fields shared across all 29 CoreRow structs.
type envelopeFields struct {
	patientID             string
	resID                 string
	tenantID              string
	fhirPatientRefID      string
	resVersion            int32
	isDeleted             bool
	recordStatus          string
	sourceKind            string
	originSourceRecordID  string
	publicationGeneration int64
	lastUpdated           time.Time
	idempotencyKey        *string
	hasExtensions         bool
	hasOverflowElements   bool
	hasChildRows          bool
	implicitRules         *string
	language              *string
	metaSource            *string
	metaProfiles          dorisschema.DorisStringArray
	metaSecurity          dorisschema.DorisStringArray
	metaTags              dorisschema.DorisStringArray
	narrativeStatus       *string
	narrativeDiv          *string
	eventMonth            string
	encounterID           *string
	codeSystem            *string
	code                  *string
	effectiveStart        *time.Time
	effectiveEnd          *time.Time
	valueQuantity         *float64
	valueUnitSys          *string
	valueUnitCode         *string
	stringTokens          dorisschema.DorisStringArray
	codeTokens            dorisschema.DorisStringArray
	referenceTokens       dorisschema.DorisStringArray
	uriTokens             dorisschema.DorisStringArray
}

func makeEnvelopeFields(res *EncodedResource, pm protoreflect.Message, encID string, tok searchTokenArrays, covered map[string]bool) envelopeFields {
	ef := envelopeFields{
		patientID:             res.PatientID,
		resID:                 res.ResID,
		tenantID:              res.TenantID,
		fhirPatientRefID:      res.FhirPatientRefID,
		resVersion:            res.ResVersion,
		isDeleted:             res.IsDeleted,
		recordStatus:          res.RecordStatus,
		sourceKind:            "FHIR_R4",
		originSourceRecordID:  res.OriginSourceRecordID,
		publicationGeneration: res.PublicationGeneration,
		lastUpdated:           res.LastUpdated,
		eventMonth:            "1970-01-01",
		effectiveStart:        tok.priDateLow,
		effectiveEnd:          tok.priDateHigh,
		valueQuantity:         tok.priQty,
		stringTokens:          nonNilStrArr(tok.strings),
		codeTokens:            nonNilStrArr(tok.codes),
		referenceTokens:       nonNilStrArr(tok.references),
		uriTokens:             nonNilStrArr(tok.uris),
	}
	if res.IdempotencyKey != "" {
		k := res.IdempotencyKey
		ef.idempotencyKey = &k
	}
	if encID != "" {
		ef.encounterID = &encID
	}
	if tok.priCodeSys != "" {
		ef.codeSystem = &tok.priCodeSys
	}
	if tok.priCode != "" {
		ef.code = &tok.priCode
	}
	if tok.priUnitSys != "" {
		ef.valueUnitSys = &tok.priUnitSys
	}
	if tok.priUnitCode != "" {
		ef.valueUnitCode = &tok.priUnitCode
	}
	if tok.priDateLow != nil && !tok.priDateLow.IsZero() && tok.priDateLow.Year() >= 1900 && tok.priDateLow.Year() <= 2200 {
		ef.eventMonth = tok.priDateLow.UTC().Format("2006-01") + "-01"
	}

	if pm == nil || !pm.IsValid() {
		return ef
	}

	if idVal := readPrimString(pm, "id"); idVal != "" {
		if covered != nil {
			covered["id.value"] = true
		}
	}
	if ir := readPrimString(pm, "implicit_rules"); ir != "" {
		ef.implicitRules = &ir
		if covered != nil {
			covered["implicit_rules.value"] = true
		}
	}
	if lang := readPrimString(pm, "language"); lang != "" {
		ef.language = &lang
		if covered != nil {
			covered["language.value"] = true
		}
	}
	if textFD := pm.Descriptor().Fields().ByName("text"); textFD != nil && pm.Has(textFD) {
		tMsg := pm.Get(textFD).Message()
		if st := readEnumCode(tMsg, "status"); st != "" {
			ef.narrativeStatus = &st
			if covered != nil {
				covered["text.status.value"] = true
			}
		}
		if dv := readPrimString(tMsg, "div"); dv != "" {
			ef.narrativeDiv = &dv
			if covered != nil {
				covered["text.div.value"] = true
			}
		}
	}
	if metaFD := pm.Descriptor().Fields().ByName("meta"); metaFD != nil && pm.Has(metaFD) {
		mMsg := pm.Get(metaFD).Message()
		if src := readPrimString(mMsg, "source"); src != "" {
			ef.metaSource = &src
			if covered != nil {
				covered["meta.source.value"] = true
			}
		}
		if profFD := mMsg.Descriptor().Fields().ByName("profile"); profFD != nil && mMsg.Has(profFD) {
			pList := mMsg.Get(profFD).List()
			for i := 0; i < pList.Len(); i++ {
				pMsg := pList.Get(i).Message()
				if v := readStringValue(pMsg); v != "" {
					ef.metaProfiles = append(ef.metaProfiles, v)
					if covered != nil {
						covered[fmt.Sprintf("meta.profile[%d].value", i)] = true
					}
				}
			}
		}
		if secFD := mMsg.Descriptor().Fields().ByName("security"); secFD != nil && mMsg.Has(secFD) {
			ef.metaSecurity = encodeCodingTriples(mMsg.Get(secFD).List(), "meta.security", covered)
		}
		if tagFD := mMsg.Descriptor().Fields().ByName("tag"); tagFD != nil && mMsg.Has(tagFD) {
			ef.metaTags = encodeCodingTriples(mMsg.Get(tagFD).List(), "meta.tag", covered)
		}
	}
	return ef
}

func encodeCodingTriples(list protoreflect.List, pathPrefix string, covered map[string]bool) dorisschema.DorisStringArray {
	var out dorisschema.DorisStringArray
	for i := 0; i < list.Len(); i++ {
		c := list.Get(i).Message()
		sys := readPrimString(c, "system")
		code := readPrimString(c, "code")
		disp := readPrimString(c, "display")
		out = append(out, sys+"|"+code+"|"+disp)
		if covered != nil && !strings.Contains(sys, "|") && !strings.Contains(code, "|") && !strings.Contains(disp, "|") {
			if sys != "" {
				covered[fmt.Sprintf("%s[%d].system.value", pathPrefix, i)] = true
			}
			if code != "" {
				covered[fmt.Sprintf("%s[%d].code.value", pathPrefix, i)] = true
			}
			if disp != "" {
				covered[fmt.Sprintf("%s[%d].display.value", pathPrefix, i)] = true
			}
		}
	}
	return out
}

func applyEnvelopeToMessage(pm protoreflect.Message, ef envelopeFields) {
	if ef.resID != "" {
		setPrimString(pm, "id", ef.resID)
	}
	if ef.implicitRules != nil && *ef.implicitRules != "" {
		setPrimString(pm, "implicit_rules", *ef.implicitRules)
	}
	if ef.language != nil && *ef.language != "" {
		setPrimString(pm, "language", *ef.language)
	}
	if ef.narrativeStatus != nil || ef.narrativeDiv != nil {
		if textFD := pm.Descriptor().Fields().ByName("text"); textFD != nil {
			tMsg := pm.Mutable(textFD).Message()
			if ef.narrativeStatus != nil && *ef.narrativeStatus != "" {
				setEnumCode(tMsg, "status", *ef.narrativeStatus)
			}
			if ef.narrativeDiv != nil && *ef.narrativeDiv != "" {
				setPrimString(tMsg, "div", *ef.narrativeDiv)
			}
		}
	}
	if ef.metaSource != nil || len(ef.metaProfiles) > 0 || len(ef.metaSecurity) > 0 || len(ef.metaTags) > 0 {
		if metaFD := pm.Descriptor().Fields().ByName("meta"); metaFD != nil {
			mMsg := pm.Mutable(metaFD).Message()
			if ef.metaSource != nil && *ef.metaSource != "" {
				setPrimString(mMsg, "source", *ef.metaSource)
			}
			if len(ef.metaProfiles) > 0 {
				if pFD := mMsg.Descriptor().Fields().ByName("profile"); pFD != nil {
					pList := mMsg.Mutable(pFD).List()
					for _, p := range ef.metaProfiles {
						el := pList.AppendMutable().Message()
						setStringValue(el, p)
					}
				}
			}
			if len(ef.metaSecurity) > 0 {
				decodeCodingTriples(mMsg, "security", ef.metaSecurity)
			}
			if len(ef.metaTags) > 0 {
				decodeCodingTriples(mMsg, "tag", ef.metaTags)
			}
		}
	}
}

func decodeCodingTriples(metaMsg protoreflect.Message, fieldName string, triples []string) {
	fd := metaMsg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() {
		return
	}
	l := metaMsg.Mutable(fd).List()
	for _, raw := range triples {
		parts := strings.SplitN(raw, "|", 3)
		c := l.AppendMutable().Message()
		if len(parts) >= 1 && parts[0] != "" {
			setPrimString(c, "system", parts[0])
		}
		if len(parts) >= 2 && parts[1] != "" {
			setPrimString(c, "code", parts[1])
		}
		if len(parts) >= 3 && parts[2] != "" {
			setPrimString(c, "display", parts[2])
		}
	}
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

// ============================================================================
// Patient & Observation Specialized Extractors/Hydrators (+ Child Tables)
// ============================================================================

func extractPatientRow(r *dorisschema.FhirPatientRowDoris, res *EncodedResource, pm protoreflect.Message, cov map[string]bool) []dorisschema.FhirPatientIdentifierRowDoris {
	if b, ok := readPrimBool(pm, "active"); ok {
		r.Active = &b
		cov["active.value"] = true
	}
	if g := readEnumCode(pm, "gender"); g != "" {
		r.Gender = &g
		cov["gender.value"] = true
	}
	if bdFD := pm.Descriptor().Fields().ByName("birth_date"); bdFD != nil && pm.Has(bdFD) {
		bdMsg := pm.Get(bdFD).Message()
		if t, prec, tz, ok := readTemporalParts(bdMsg); ok {
			raw := formatTemporalRaw(t, prec, tz)
			r.BirthDateRaw = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				d := t.UTC().Format("2006-01-02")
				r.BirthDate = &d
			}
			if prec == "DAY" && tz == "UTC" && t.Year() >= 1900 && t.Year() <= 2200 {
				cov["birth_date.value_us"] = true
				cov["birth_date.precision"] = true
				cov["birth_date.timezone"] = true
			}
		}
	}
	if decFD := pm.Descriptor().Fields().ByName("deceased"); decFD != nil && pm.Has(decFD) {
		decMsg := pm.Get(decFD).Message()
		if b, ok := readPrimBool(decMsg, "boolean_value"); ok {
			r.DeceasedBoolean = &b
			cov["deceased.boolean_value.value"] = true
		} else if dtFD := decMsg.Descriptor().Fields().ByName("date_time"); dtFD != nil && decMsg.Has(dtFD) {
			if t, prec, tz, ok := readTemporalParts(decMsg.Get(dtFD).Message()); ok {
				raw := formatTemporalRaw(t, prec, tz)
				r.DeceasedDatetimeRaw = &raw
				if t.Year() >= 1900 && t.Year() <= 2200 {
					u := t.UTC()
					r.DeceasedDatetime = &u
				}
			}
		}
	}
	if mbFD := pm.Descriptor().Fields().ByName("multiple_birth"); mbFD != nil && pm.Has(mbFD) {
		mbMsg := pm.Get(mbFD).Message()
		if b, ok := readPrimBool(mbMsg, "boolean_value"); ok {
			r.MultipleBirthBoolean = &b
			cov["multiple_birth.boolean_value.value"] = true
		} else if n, ok := readPrimInt(mbMsg, "integer_value"); ok {
			n32 := int32(n)
			r.MultipleBirthInteger = &n32
			cov["multiple_birth.integer_value.value"] = true
		}
	}
	if ms := firstCCCode(pm, "marital_status"); ms != "" {
		r.MaritalStatusCode = &ms
	}
	if mo, isSimple := extractRefField(pm, "managing_organization"); mo != "" {
		r.ManagingOrgRef = &mo
		if isSimple {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("managing_organization"), pm, "managing_organization", cov)
		}
	}
	r.GpRefs = nonNilStrArr(extractRefList(pm, "general_practitioner"))

	// Names -> promoted scalars
	if nameFD := pm.Descriptor().Fields().ByName("name"); nameFD != nil && pm.Has(nameFD) {
		names := pm.Get(nameFD).List()
		for i := 0; i < names.Len(); i++ {
			n := names.Get(i).Message()
			if r.FamilyName == nil {
				if fam := readPrimString(n, "family"); fam != "" {
					r.FamilyName = &fam
				}
			}
			if r.NameText == nil {
				if txt := readPrimString(n, "text"); txt != "" {
					r.NameText = &txt
				}
			}
			if gFD := n.Descriptor().Fields().ByName("given"); gFD != nil && n.Has(gFD) {
				gl := n.Get(gFD).List()
				for j := 0; j < gl.Len(); j++ {
					if gs := readStringValue(gl.Get(j).Message()); gs != "" {
						r.GivenNames = append(r.GivenNames, gs)
					}
				}
			}
		}
	}
	r.GivenNames = nonNilStrArr(r.GivenNames)

	// Telecom / Address promoted scalars
	if telFD := pm.Descriptor().Fields().ByName("telecom"); telFD != nil && pm.Has(telFD) {
		tl := pm.Get(telFD).List()
		for i := 0; i < tl.Len(); i++ {
			t := tl.Get(i).Message()
			sys := readEnumCode(t, "system")
			val := readPrimString(t, "value")
			if val == "" {
				continue
			}
			if sys == "email" && r.EmailPrimary == nil {
				r.EmailPrimary = &val
			} else if (sys == "phone" || sys == "") && r.PhonePrimary == nil {
				r.PhonePrimary = &val
			}
		}
	}
	if addrFD := pm.Descriptor().Fields().ByName("address"); addrFD != nil && pm.Has(addrFD) {
		al := pm.Get(addrFD).List()
		if al.Len() > 0 {
			a := al.Get(0).Message()
			if lFD := a.Descriptor().Fields().ByName("line"); lFD != nil && a.Has(lFD) {
				ll := a.Get(lFD).List()
				if ll.Len() > 0 {
					if ls := readStringValue(ll.Get(0).Message()); ls != "" {
						r.AddressLine = &ls
					}
				}
			}
			if c := readPrimString(a, "city"); c != "" {
				r.City = &c
			}
			if st := readPrimString(a, "state"); st != "" {
				r.State = &st
			}
			if pc := readPrimString(a, "postal_code"); pc != "" {
				r.PostalCode = &pc
			}
			if co := readPrimString(a, "country"); co != "" {
				r.Country = &co
			}
		}
	}
	if commFD := pm.Descriptor().Fields().ByName("communication"); commFD != nil && pm.Has(commFD) {
		cl := pm.Get(commFD).List()
		for i := 0; i < cl.Len(); i++ {
			c := cl.Get(i).Message()
			if lc := firstCCCode(c, "language"); lc != "" {
				r.PreferredLanguages = append(r.PreferredLanguages, lc)
			}
		}
	}
	r.PreferredLanguages = nonNilStrArr(r.PreferredLanguages)

	// Identifiers -> promoted all_mrns + hot child table fhir_patient_identifier
	var patIDs []dorisschema.FhirPatientIdentifierRowDoris
	if idFD := pm.Descriptor().Fields().ByName("identifier"); idFD != nil && pm.Has(idFD) {
		il := pm.Get(idFD).List()
		for i := 0; i < il.Len(); i++ {
			idMsg := il.Get(i).Message()
			pRow := dorisschema.FhirPatientIdentifierRowDoris{
				PatientID:             res.PatientID,
				ResID:                 res.ResID,
				TenantID:              res.TenantID,
				ResVersion:            res.ResVersion,
				Ordinal:               int32(i),
				OriginSourceRecordID:  res.OriginSourceRecordID,
				PublicationGeneration: res.PublicationGeneration,
				IsDeleted:             false,
			}
			prefix := fmt.Sprintf("identifier[%d]", i)
			if u := readEnumCode(idMsg, "use"); u != "" {
				pRow.UseCode = &u
				cov[prefix+".use.value"] = true
			}
			if sys := readPrimString(idMsg, "system"); sys != "" {
				pRow.System = &sys
				cov[prefix+".system.value"] = true
			}
			if val := readPrimString(idMsg, "value"); val != "" {
				pRow.Value = &val
				r.AllMrns = append(r.AllMrns, val)
				if r.PrimaryMrn == nil {
					r.PrimaryMrn = &val
				}
				cov[prefix+".value.value"] = true
			}
			if typeFD := idMsg.Descriptor().Fields().ByName("type"); typeFD != nil && idMsg.Has(typeFD) {
				tMsg := idMsg.Get(typeFD).Message()
				if codFD := tMsg.Descriptor().Fields().ByName("coding"); codFD != nil && tMsg.Has(codFD) {
					cl := tMsg.Get(codFD).List()
					if cl.Len() > 0 {
						c0 := cl.Get(0).Message()
						if ts := readPrimString(c0, "system"); ts != "" {
							pRow.TypeSystem = &ts
							if cl.Len() == 1 {
								cov[prefix+".type.coding[0].system.value"] = true
							}
						}
						if tc := readPrimString(c0, "code"); tc != "" {
							pRow.TypeCode = &tc
							if cl.Len() == 1 {
								cov[prefix+".type.coding[0].code.value"] = true
							}
						}
						if td := readPrimString(c0, "display"); td != "" {
							pRow.TypeDisplay = &td
							if cl.Len() == 1 {
								cov[prefix+".type.coding[0].display.value"] = true
							}
						}
					}
				}
			}
			if assFD := idMsg.Descriptor().Fields().ByName("assigner"); assFD != nil && idMsg.Has(assFD) {
				assMsg := idMsg.Get(assFD).Message()
				if disp := readPrimString(assMsg, "display"); disp != "" {
					pRow.AssignerDisplay = &disp
					cov[prefix+".assigner.display.value"] = true
				}
				if ref, isSimple := extractRefMessage(assMsg); ref != "" {
					pRow.AssignerRef = &ref
					if isSimple {
						markSimpleRefCoveredMsg(assMsg, prefix+".assigner", cov)
					}
				}
			}
			patIDs = append(patIDs, pRow)
		}
	}
	r.AllMrns = nonNilStrArr(r.AllMrns)
	return patIDs
}

func parseDorisDateString(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return time.Time{}, false
	}
	// Apache Doris DATEV2 with MySQL parseTime=true scans into Go string as RFC3339 or time.Time.String()
	// (e.g. "1988-06-15T00:00:00Z" or "1988-06-15 00:00:00 +0000 UTC"), whereas SQLite stores "1988-06-15".
	datePart := s[:10]
	t, err := time.Parse("2006-01-02", datePart)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func applyPatientRowToProto(r *dorisschema.FhirPatientRowDoris, patIDs []dorisschema.FhirPatientIdentifierRowDoris, pm protoreflect.Message) {
	if r.Active != nil {
		setPrimBool(pm, "active", *r.Active)
	}
	if r.Gender != nil {
		setEnumCode(pm, "gender", *r.Gender)
	}
	if r.BirthDate != nil && *r.BirthDate != "" && (r.BirthDateRaw == nil || len(*r.BirthDateRaw) == 10) {
		if t, ok := parseDorisDateString(*r.BirthDate); ok {
			if bdFD := pm.Descriptor().Fields().ByName("birth_date"); bdFD != nil {
				setTemporalParts(pm.Mutable(bdFD).Message(), t.UTC(), "DAY", "UTC")
			}
		} else if r.BirthDateRaw != nil && len(*r.BirthDateRaw) == 10 {
			if t, ok := parseDorisDateString(*r.BirthDateRaw); ok {
				if bdFD := pm.Descriptor().Fields().ByName("birth_date"); bdFD != nil {
					setTemporalParts(pm.Mutable(bdFD).Message(), t.UTC(), "DAY", "UTC")
				}
			}
		}
	}
	if r.DeceasedBoolean != nil {
		if decFD := pm.Descriptor().Fields().ByName("deceased"); decFD != nil {
			setPrimBool(pm.Mutable(decFD).Message(), "boolean_value", *r.DeceasedBoolean)
		}
	}
	if r.MultipleBirthBoolean != nil {
		if mbFD := pm.Descriptor().Fields().ByName("multiple_birth"); mbFD != nil {
			setPrimBool(pm.Mutable(mbFD).Message(), "boolean_value", *r.MultipleBirthBoolean)
		}
	} else if r.MultipleBirthInteger != nil {
		if mbFD := pm.Descriptor().Fields().ByName("multiple_birth"); mbFD != nil {
			setPrimInt(pm.Mutable(mbFD).Message(), "integer_value", int64(*r.MultipleBirthInteger))
		}
	}
	if r.ManagingOrgRef != nil {
		setRefField(pm, "managing_organization", *r.ManagingOrgRef)
	}

	if len(patIDs) > 0 {
		sort.Slice(patIDs, func(i, j int) bool { return patIDs[i].Ordinal < patIDs[j].Ordinal })
		if idFD := pm.Descriptor().Fields().ByName("identifier"); idFD != nil {
			il := pm.Mutable(idFD).List()
			for _, pid := range patIDs {
				if pid.IsDeleted {
					continue
				}
				for il.Len() <= int(pid.Ordinal) {
					il.Append(il.NewElement())
				}
				idMsg := il.Get(int(pid.Ordinal)).Message()
				if pid.UseCode != nil {
					setEnumCode(idMsg, "use", *pid.UseCode)
				}
				if pid.System != nil {
					setPrimString(idMsg, "system", *pid.System)
				}
				if pid.Value != nil {
					setPrimString(idMsg, "value", *pid.Value)
				}
				if pid.TypeSystem != nil || pid.TypeCode != nil || pid.TypeDisplay != nil {
					if typeFD := idMsg.Descriptor().Fields().ByName("type"); typeFD != nil {
						tMsg := idMsg.Mutable(typeFD).Message()
						if codFD := tMsg.Descriptor().Fields().ByName("coding"); codFD != nil {
							c0 := tMsg.Mutable(codFD).List().AppendMutable().Message()
							if pid.TypeSystem != nil {
								setPrimString(c0, "system", *pid.TypeSystem)
							}
							if pid.TypeCode != nil {
								setPrimString(c0, "code", *pid.TypeCode)
							}
							if pid.TypeDisplay != nil {
								setPrimString(c0, "display", *pid.TypeDisplay)
							}
						}
					}
				}
				if pid.AssignerRef != nil || pid.AssignerDisplay != nil {
					if assFD := idMsg.Descriptor().Fields().ByName("assigner"); assFD != nil {
						assMsg := idMsg.Mutable(assFD).Message()
						if pid.AssignerRef != nil {
							setReferenceFromString(assMsg, *pid.AssignerRef)
						}
						if pid.AssignerDisplay != nil {
							setPrimString(assMsg, "display", *pid.AssignerDisplay)
						}
					}
				}
			}
		}
	}
}

func extractObservationRow(r *dorisschema.FhirObservationRowDoris, res *EncodedResource, pm protoreflect.Message, cov map[string]bool) []dorisschema.FhirObservationComponentRowDoris {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)

	if subRef, isSimple := extractRefField(pm, "subject"); subRef != "" {
		r.SubjectRef = &subRef
		if isSimple {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if encRef, isSimple := extractRefField(pm, "encounter"); encRef != "" {
		r.EncounterRef = &encRef
		if isSimple {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if effFD := pm.Descriptor().Fields().ByName("effective"); effFD != nil && pm.Has(effFD) {
		effMsg := pm.Get(effFD).Message()
		if dtFD := effMsg.Descriptor().Fields().ByName("date_time"); dtFD != nil && effMsg.Has(dtFD) {
			k := "dateTime"
			r.EffectiveKind = &k
			if t, prec, tz, ok := readTemporalParts(effMsg.Get(dtFD).Message()); ok {
				raw := formatTemporalRaw(t, prec, tz)
				r.EffectiveRaw = &raw
			}
		} else if pFD := effMsg.Descriptor().Fields().ByName("period"); pFD != nil && effMsg.Has(pFD) {
			k := "Period"
			r.EffectiveKind = &k
		} else if iFD := effMsg.Descriptor().Fields().ByName("instant"); iFD != nil && effMsg.Has(iFD) {
			k := "instant"
			r.EffectiveKind = &k
		} else if tFD := effMsg.Descriptor().Fields().ByName("timing"); tFD != nil && effMsg.Has(tFD) {
			k := "Timing"
			r.EffectiveKind = &k
		}
	}
	if issFD := pm.Descriptor().Fields().ByName("issued"); issFD != nil && pm.Has(issFD) {
		if t, prec, tz, ok := readTemporalParts(pm.Get(issFD).Message()); ok {
			raw := formatTemporalRaw(t, prec, tz)
			r.IssuedRaw = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				u := t.UTC()
				r.Issued = &u
			}
		}
	}

	// Value[x]
	if valFD := pm.Descriptor().Fields().ByName("value"); valFD != nil && pm.Has(valFD) {
		valMsg := pm.Get(valFD).Message()
		if oneof := valMsg.Descriptor().Oneofs().ByName("choice"); oneof != nil {
			if active := valMsg.WhichOneof(oneof); active != nil {
				k := string(active.Name())
				r.ValueKind = &k
				sub := valMsg.Get(active).Message()
				switch k {
				case "quantity":
					if vFD := sub.Descriptor().Fields().ByName("value"); vFD != nil && sub.Has(vFD) {
						raw := readStringValue(sub.Get(vFD).Message())
						r.ValueQuantityRaw = &raw
						cov["value.quantity.value.value"] = true
						if f, err := strconv.ParseFloat(raw, 64); err == nil {
							r.ValueQuantity = &f
						}
					}
					if cmp := readEnumCode(sub, "comparator"); cmp != "" {
						r.ValueComparator = &cmp
						cov["value.quantity.comparator.value"] = true
					}
					if unit := readPrimString(sub, "unit"); unit != "" {
						r.ValueUnit = &unit
						cov["value.quantity.unit.value"] = true
					}
					if sys := readPrimString(sub, "system"); sys != "" {
						r.ValueUnitSys = &sys
						cov["value.quantity.system.value"] = true
					}
					if uc := readPrimString(sub, "code"); uc != "" {
						r.ValueUnitCode = &uc
						cov["value.quantity.code.value"] = true
					}
				case "codeable_concept":
					if codFD := sub.Descriptor().Fields().ByName("coding"); codFD != nil && sub.Has(codFD) {
						cl := sub.Get(codFD).List()
						if cl.Len() > 0 {
							c0 := cl.Get(0).Message()
							if s := readPrimString(c0, "system"); s != "" {
								r.ValueCodeSys = &s
							}
							if c := readPrimString(c0, "code"); c != "" {
								r.ValueCode = &c
							}
							if d := readPrimString(c0, "display"); d != "" {
								r.ValueCodeDisplay = &d
							}
						}
					}
				case "string_value":
					sv := readStringValue(sub)
					r.ValueString = &sv
					if sv != "" {
						cov["value.string_value.value"] = true
					}
				case "boolean":
					if bv, ok := readBoolValue(sub); ok {
						r.ValueBoolean = &bv
						cov["value.boolean.value"] = true
					}
				case "integer":
					if iv, ok := readIntValue(sub); ok {
						iv32 := int32(iv)
						r.ValueInteger = &iv32
						cov["value.integer.value"] = true
					}
				case "range":
					if lo, ok := readQuantityNum(sub, "low"); ok {
						r.ValueRangeLow = &lo
					}
					if hi, ok := readQuantityNum(sub, "high"); ok {
						r.ValueRangeHigh = &hi
					}
				}
			}
		}
	}

	if dar := firstCCCode(pm, "data_absent_reason"); dar != "" {
		r.DataAbsentReasonCode = &dar
	}
	r.InterpretationCodes = nonNilStrArr(extractCCListCodes(pm, "interpretation"))
	if bc := firstCCCode(pm, "body_site"); bc != "" {
		r.BodySiteCode = &bc
	}
	if mc := firstCCCode(pm, "method"); mc != "" {
		r.MethodCode = &mc
	}
	if sr, _ := extractRefField(pm, "specimen"); sr != "" {
		r.SpecimenRef = &sr
	}
	if dr, _ := extractRefField(pm, "device"); dr != "" {
		r.DeviceRef = &dr
	}
	r.PerformerRefs = nonNilStrArr(extractRefList(pm, "performer"))
	r.HasMemberRefs = nonNilStrArr(extractRefList(pm, "has_member"))
	r.DerivedFromRefs = nonNilStrArr(extractRefList(pm, "derived_from"))

	// Components -> hot child table fhir_observation_component
	var comps []dorisschema.FhirObservationComponentRowDoris
	if compFD := pm.Descriptor().Fields().ByName("component"); compFD != nil && pm.Has(compFD) {
		cl := pm.Get(compFD).List()
		for i := 0; i < cl.Len(); i++ {
			cMsg := cl.Get(i).Message()
			prefix := fmt.Sprintf("component[%d]", i)
			cRow := dorisschema.FhirObservationComponentRowDoris{
				PatientID:             res.PatientID,
				ResID:                 res.ResID,
				TenantID:              res.TenantID,
				ResVersion:            res.ResVersion,
				Ordinal:               int32(i),
				OriginSourceRecordID:  res.OriginSourceRecordID,
				PublicationGeneration: res.PublicationGeneration,
				IsDeleted:             false,
			}
			if cCodeFD := cMsg.Descriptor().Fields().ByName("code"); cCodeFD != nil && cMsg.Has(cCodeFD) {
				cc := cMsg.Get(cCodeFD).Message()
				if codFD := cc.Descriptor().Fields().ByName("coding"); codFD != nil && cc.Has(codFD) {
					codL := cc.Get(codFD).List()
					if codL.Len() > 0 {
						c0 := codL.Get(0).Message()
						if s := readPrimString(c0, "system"); s != "" {
							cRow.CodeSystem = &s
							if codL.Len() == 1 {
								cov[prefix+".code.coding[0].system.value"] = true
							}
						}
						if c := readPrimString(c0, "code"); c != "" {
							cRow.Code = &c
							if codL.Len() == 1 {
								cov[prefix+".code.coding[0].code.value"] = true
							}
						}
						if d := readPrimString(c0, "display"); d != "" {
							cRow.CodeDisplay = &d
							if codL.Len() == 1 {
								cov[prefix+".code.coding[0].display.value"] = true
							}
						}
					}
					for j := 0; j < codL.Len(); j++ {
						cj := codL.Get(j).Message()
						if c := readPrimString(cj, "code"); c != "" {
							cRow.AllCodes = append(cRow.AllCodes, readPrimString(cj, "system")+"|"+c)
						}
					}
				}
			}
			cRow.AllCodes = nonNilStrArr(cRow.AllCodes)

			if vFD := cMsg.Descriptor().Fields().ByName("value"); vFD != nil && cMsg.Has(vFD) {
				vMsg := cMsg.Get(vFD).Message()
				if oneof := vMsg.Descriptor().Oneofs().ByName("choice"); oneof != nil {
					if active := vMsg.WhichOneof(oneof); active != nil {
						vk := string(active.Name())
						cRow.ValueKind = &vk
						sub := vMsg.Get(active).Message()
						switch vk {
						case "quantity":
							if qvFD := sub.Descriptor().Fields().ByName("value"); qvFD != nil && sub.Has(qvFD) {
								raw := readStringValue(sub.Get(qvFD).Message())
								cRow.ValueQuantityRaw = &raw
								cov[prefix+".value.quantity.value.value"] = true
								if f, err := strconv.ParseFloat(raw, 64); err == nil {
									cRow.ValueQuantity = &f
								}
							}
							if cmp := readEnumCode(sub, "comparator"); cmp != "" {
								cRow.ValueComparator = &cmp
								cov[prefix+".value.quantity.comparator.value"] = true
							}
							if unit := readPrimString(sub, "unit"); unit != "" {
								cRow.ValueUnit = &unit
								cov[prefix+".value.quantity.unit.value"] = true
							}
							if sys := readPrimString(sub, "system"); sys != "" {
								cRow.ValueUnitSys = &sys
								cov[prefix+".value.quantity.system.value"] = true
							}
							if uc := readPrimString(sub, "code"); uc != "" {
								cRow.ValueUnitCode = &uc
								cov[prefix+".value.quantity.code.value"] = true
							}
						case "codeable_concept":
							if codFD := sub.Descriptor().Fields().ByName("coding"); codFD != nil && sub.Has(codFD) {
								codL := sub.Get(codFD).List()
								if codL.Len() > 0 {
									c0 := codL.Get(0).Message()
									if s := readPrimString(c0, "system"); s != "" {
										cRow.ValueCodeSys = &s
									}
									if c := readPrimString(c0, "code"); c != "" {
										cRow.ValueCode = &c
									}
									if d := readPrimString(c0, "display"); d != "" {
										cRow.ValueCodeDisplay = &d
									}
								}
							}
						case "string_value":
							sv := readStringValue(sub)
							cRow.ValueString = &sv
							if sv != "" {
								cov[prefix+".value.string_value.value"] = true
							}
						case "boolean":
							if bv, ok := readBoolValue(sub); ok {
								cRow.ValueBoolean = &bv
								cov[prefix+".value.boolean.value"] = true
							}
						case "integer":
							if iv, ok := readIntValue(sub); ok {
								iv32 := int32(iv)
								cRow.ValueInteger = &iv32
								cov[prefix+".value.integer.value"] = true
							}
						case "range":
							if lo, ok := readQuantityNum(sub, "low"); ok {
								cRow.ValueRangeLow = &lo
							}
							if hi, ok := readQuantityNum(sub, "high"); ok {
								cRow.ValueRangeHigh = &hi
							}
						}
					}
				}
			}
			if dar := firstCCCode(cMsg, "data_absent_reason"); dar != "" {
				cRow.DataAbsentReasonCode = &dar
			}
			cRow.InterpretationCodes = nonNilStrArr(extractCCListCodes(cMsg, "interpretation"))
			comps = append(comps, cRow)
		}
	}
	return comps
}

func applyObservationRowToProto(r *dorisschema.FhirObservationRowDoris, comps []dorisschema.FhirObservationComponentRowDoris, pm protoreflect.Message) {
	if r.Status != nil {
		setEnumCode(pm, "status", *r.Status)
	}
	if r.SubjectRef != nil {
		setRefField(pm, "subject", *r.SubjectRef)
	}
	if r.EncounterRef != nil {
		setRefField(pm, "encounter", *r.EncounterRef)
	}
	if r.ValueKind != nil {
		if valFD := pm.Descriptor().Fields().ByName("value"); valFD != nil {
			valMsg := pm.Mutable(valFD).Message()
			switch *r.ValueKind {
			case "quantity":
				if qFD := valMsg.Descriptor().Fields().ByName("quantity"); qFD != nil {
					qMsg := valMsg.Mutable(qFD).Message()
					if r.ValueQuantityRaw != nil {
						setPrimString(qMsg, "value", *r.ValueQuantityRaw)
					}
					if r.ValueComparator != nil {
						setEnumCode(qMsg, "comparator", *r.ValueComparator)
					}
					if r.ValueUnit != nil {
						setPrimString(qMsg, "unit", *r.ValueUnit)
					}
					if r.ValueUnitSys != nil {
						setPrimString(qMsg, "system", *r.ValueUnitSys)
					}
					if r.ValueUnitCode != nil {
						setPrimString(qMsg, "code", *r.ValueUnitCode)
					}
				}
			case "string_value":
				if r.ValueString != nil {
					setPrimString(valMsg, "string_value", *r.ValueString)
				}
			case "boolean":
				if r.ValueBoolean != nil {
					setPrimBool(valMsg, "boolean", *r.ValueBoolean)
				}
			case "integer":
				if r.ValueInteger != nil {
					setPrimInt(valMsg, "integer", int64(*r.ValueInteger))
				}
			}
		}
	}

	if len(comps) > 0 {
		sort.Slice(comps, func(i, j int) bool { return comps[i].Ordinal < comps[j].Ordinal })
		if compFD := pm.Descriptor().Fields().ByName("component"); compFD != nil {
			cl := pm.Mutable(compFD).List()
			for _, cr := range comps {
				if cr.IsDeleted {
					continue
				}
				for cl.Len() <= int(cr.Ordinal) {
					cl.Append(cl.NewElement())
				}
				cMsg := cl.Get(int(cr.Ordinal)).Message()
				if cr.CodeSystem != nil || cr.Code != nil || cr.CodeDisplay != nil {
					if cCodeFD := cMsg.Descriptor().Fields().ByName("code"); cCodeFD != nil {
						cc := cMsg.Mutable(cCodeFD).Message()
						if codFD := cc.Descriptor().Fields().ByName("coding"); codFD != nil {
							c0 := cc.Mutable(codFD).List().AppendMutable().Message()
							if cr.CodeSystem != nil {
								setPrimString(c0, "system", *cr.CodeSystem)
							}
							if cr.Code != nil {
								setPrimString(c0, "code", *cr.Code)
							}
							if cr.CodeDisplay != nil {
								setPrimString(c0, "display", *cr.CodeDisplay)
							}
						}
					}
				}
				if cr.ValueKind != nil {
					if vFD := cMsg.Descriptor().Fields().ByName("value"); vFD != nil {
						vMsg := cMsg.Mutable(vFD).Message()
						switch *cr.ValueKind {
						case "quantity":
							if qFD := vMsg.Descriptor().Fields().ByName("quantity"); qFD != nil {
								qMsg := vMsg.Mutable(qFD).Message()
								if cr.ValueQuantityRaw != nil {
									setPrimString(qMsg, "value", *cr.ValueQuantityRaw)
								}
								if cr.ValueComparator != nil {
									setEnumCode(qMsg, "comparator", *cr.ValueComparator)
								}
								if cr.ValueUnit != nil {
									setPrimString(qMsg, "unit", *cr.ValueUnit)
								}
								if cr.ValueUnitSys != nil {
									setPrimString(qMsg, "system", *cr.ValueUnitSys)
								}
								if cr.ValueUnitCode != nil {
									setPrimString(qMsg, "code", *cr.ValueUnitCode)
								}
							}
						case "string_value":
							if cr.ValueString != nil {
								setPrimString(vMsg, "string_value", *cr.ValueString)
							}
						case "boolean":
							if cr.ValueBoolean != nil {
								setPrimBool(vMsg, "boolean", *cr.ValueBoolean)
							}
						case "integer":
							if cr.ValueInteger != nil {
								setPrimInt(vMsg, "integer", int64(*cr.ValueInteger))
							}
						}
					}
				}
			}
		}
	}
}

// ============================================================================
// Remaining 27 Core Table Domain Extractors
// ============================================================================

func extractEncounterRow(r *dorisschema.FhirEncounterRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if clFD := pm.Descriptor().Fields().ByName("class_value"); clFD != nil && pm.Has(clFD) {
		cl := pm.Get(clFD).Message()
		if s := readPrimString(cl, "system"); s != "" {
			r.ClassSystem = &s
		}
		if c := readPrimString(cl, "code"); c != "" {
			r.ClassCode = &c
		}
		if d := readPrimString(cl, "display"); d != "" {
			r.ClassDisplay = &d
		}
	}
	r.TypeCodes = nonNilStrArr(extractCCListCodes(pm, "type"))
	if sc := firstCCCode(pm, "service_type"); sc != "" {
		r.ServiceTypeCode = &sc
	}
	if pc := firstCCCode(pm, "priority"); pc != "" {
		r.PriorityCode = &pc
	}
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if sp, ok := extractRefField(pm, "service_provider"); sp != "" {
		r.ServiceProviderRef = &sp
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("service_provider"), pm, "service_provider", cov)
		}
	}
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	if po, _ := extractRefField(pm, "part_of"); po != "" {
		r.PartOfRef = &po
	}
	r.LocationRefs = nonNilStrArr(r.LocationRefs)
	r.ParticipantRefs = nonNilStrArr(r.ParticipantRefs)
	r.DiagnosisRefs = nonNilStrArr(r.DiagnosisRefs)
}

func extractConditionRow(r *dorisschema.FhirConditionRowDoris, pm protoreflect.Message, cov map[string]bool) {
	r.ClinicalStatusSystem, r.ClinicalStatusCode = firstCCSysCode(pm, "clinical_status")
	r.VerificationStatusSystem, r.VerificationStatusCode = firstCCSysCode(pm, "verification_status")
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if sev := firstCCCode(pm, "severity"); sev != "" {
		r.SeverityCode = &sev
	}
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	r.BodySiteCodes = nonNilStrArr(extractCCListCodes(pm, "body_site"))
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if recFD := pm.Descriptor().Fields().ByName("recorded_date"); recFD != nil && pm.Has(recFD) {
		if t, prec, tz, ok := readTemporalParts(pm.Get(recFD).Message()); ok {
			raw := formatTemporalRaw(t, prec, tz)
			r.RecordedDateRaw = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				u := t.UTC()
				r.RecordedDate = &u
			}
		}
	}
	if rr, _ := extractRefField(pm, "recorder"); rr != "" {
		r.RecorderRef = &rr
	}
	if ar, _ := extractRefField(pm, "asserter"); ar != "" {
		r.AsserterRef = &ar
	}
}

func extractMedicationRequestRow(r *dorisschema.FhirMedicationRequestRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if src := firstCCCode(pm, "status_reason"); src != "" {
		r.StatusReasonCode = &src
	}
	if in := readEnumCode(pm, "intent"); in != "" {
		r.Intent = &in
		cov["intent.value"] = true
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if pr := readEnumCode(pm, "priority"); pr != "" {
		r.Priority = &pr
		cov["priority.value"] = true
	}
	if dnp, ok := readPrimBool(pm, "do_not_perform"); ok {
		r.DoNotPerform = &dnp
		cov["do_not_perform.value"] = true
	}
	if medFD := pm.Descriptor().Fields().ByName("medication"); medFD != nil && pm.Has(medFD) {
		mMsg := pm.Get(medFD).Message()
		if ccFD := mMsg.Descriptor().Fields().ByName("codeable_concept"); ccFD != nil && mMsg.Has(ccFD) {
			k := "CodeableConcept"
			r.MedicationKind = &k
			r.MedicationDisplay, r.AllCodes = extractCCPrimaryAndAll(mMsg, "codeable_concept")
		} else if refFD := mMsg.Descriptor().Fields().ByName("reference"); refFD != nil && mMsg.Has(refFD) {
			k := "Reference"
			r.MedicationKind = &k
			if ref, _ := extractRefMessage(mMsg.Get(refFD).Message()); ref != "" {
				r.MedicationRef = &ref
			}
		}
	}
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if req, _ := extractRefField(pm, "requester"); req != "" {
		r.RequesterRef = &req
	}
	if perf, _ := extractRefField(pm, "performer"); perf != "" {
		r.PerformerRef = &perf
	}
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
}

func extractDiagnosticReportRow(r *dorisschema.FhirDiagnosticReportRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if issFD := pm.Descriptor().Fields().ByName("issued"); issFD != nil && pm.Has(issFD) {
		if t, prec, tz, ok := readTemporalParts(pm.Get(issFD).Message()); ok {
			raw := formatTemporalRaw(t, prec, tz)
			r.IssuedRaw = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				u := t.UTC()
				r.Issued = &u
			}
		}
	}
	r.PerformerRefs = nonNilStrArr(extractRefList(pm, "performer"))
	r.ResultsInterpreterRefs = nonNilStrArr(extractRefList(pm, "results_interpreter"))
	r.SpecimenRefs = nonNilStrArr(extractRefList(pm, "specimen"))
	r.ResultRefs = nonNilStrArr(extractRefList(pm, "result"))
	r.ImagingStudyRefs = nonNilStrArr(extractRefList(pm, "imaging_study"))
	if conc := readPrimString(pm, "conclusion"); conc != "" {
		r.Conclusion = &conc
		cov["conclusion.value"] = true
	}
	r.ConclusionCodes = nonNilStrArr(extractCCListCodes(pm, "conclusion_code"))
}

func extractProcedureRow(r *dorisschema.FhirProcedureRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if src := firstCCCode(pm, "status_reason"); src != "" {
		r.StatusReasonCode = &src
	}
	if cc := firstCCCode(pm, "category"); cc != "" {
		r.CategoryCode = &cc
	}
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if lr, _ := extractRefField(pm, "location"); lr != "" {
		r.LocationRef = &lr
	}
	r.PerformerRefs = nonNilStrArr(r.PerformerRefs)
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	r.BodySiteCodes = nonNilStrArr(extractCCListCodes(pm, "body_site"))
	if oc := firstCCCode(pm, "outcome"); oc != "" {
		r.OutcomeCode = &oc
	}
}

func extractAllergyIntoleranceRow(r *dorisschema.FhirAllergyIntoleranceRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if c := firstCCCode(pm, "clinical_status"); c != "" {
		r.ClinicalStatusCode = &c
	}
	if v := firstCCCode(pm, "verification_status"); v != "" {
		r.VerificationStatusCode = &v
	}
	if at := readEnumCode(pm, "type"); at != "" {
		r.AllergyType = &at
	}
	if catFD := pm.Descriptor().Fields().ByName("category"); catFD != nil && pm.Has(catFD) {
		cl := pm.Get(catFD).List()
		for i := 0; i < cl.Len(); i++ {
			if cv := readEnumValue(cl.Get(i).Message()); cv != "" {
				r.Categories = append(r.Categories, cv)
			}
		}
	}
	r.Categories = nonNilStrArr(r.Categories)
	if cr := readEnumCode(pm, "criticality"); cr != "" {
		r.Criticality = &cr
	}
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if pr, ok := extractRefField(pm, "patient"); pr != "" {
		r.PatientRef = &pr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("patient"), pm, "patient", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	r.ReactionManifestationCodes = nonNilStrArr(r.ReactionManifestationCodes)
}

func extractImmunizationRow(r *dorisschema.FhirImmunizationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if src := firstCCCode(pm, "status_reason"); src != "" {
		r.StatusReasonCode = &src
	}
	r.VaccineDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "vaccine_code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if pr, ok := extractRefField(pm, "patient"); pr != "" {
		r.PatientRef = &pr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("patient"), pm, "patient", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if ps, ok := readPrimBool(pm, "primary_source"); ok {
		r.PrimarySource = &ps
		cov["primary_source.value"] = true
	}
	if lr, _ := extractRefField(pm, "location"); lr != "" {
		r.LocationRef = &lr
	}
	if mr, _ := extractRefField(pm, "manufacturer"); mr != "" {
		r.ManufacturerRef = &mr
	}
	if lot := readPrimString(pm, "lot_number"); lot != "" {
		r.LotNumber = &lot
		cov["lot_number.value"] = true
	}
	if sc := firstCCCode(pm, "site"); sc != "" {
		r.SiteCode = &sc
	}
	if rc := firstCCCode(pm, "route"); rc != "" {
		r.RouteCode = &rc
	}
}

func extractDocumentReferenceRow(r *dorisschema.FhirDocumentReferenceRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if ds := readEnumCode(pm, "doc_status"); ds != "" {
		r.DocStatus = &ds
		cov["doc_status.value"] = true
	}
	r.TypeDisplay, _ = extractCCPrimaryAndAll(pm, "type")
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if dFD := pm.Descriptor().Fields().ByName("date"); dFD != nil && pm.Has(dFD) {
		if t, prec, tz, ok := readTemporalParts(pm.Get(dFD).Message()); ok {
			raw := formatTemporalRaw(t, prec, tz)
			r.DocDateRaw = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				u := t.UTC()
				r.DocDate = &u
			}
		}
	}
	r.AuthorRefs = nonNilStrArr(extractRefList(pm, "author"))
	if cr, _ := extractRefField(pm, "custodian"); cr != "" {
		r.CustodianRef = &cr
	}
	if desc := readPrimString(pm, "description"); desc != "" {
		r.Description = &desc
		cov["description.value"] = true
	}
	if contFD := pm.Descriptor().Fields().ByName("content"); contFD != nil && pm.Has(contFD) {
		cl := pm.Get(contFD).List()
		if cl.Len() > 0 {
			c0 := cl.Get(0).Message()
			if attFD := c0.Descriptor().Fields().ByName("attachment"); attFD != nil && c0.Has(attFD) {
				att := c0.Get(attFD).Message()
				if ct := readPrimString(att, "content_type"); ct != "" {
					r.ContentType = &ct
				}
				if u := readPrimString(att, "url"); u != "" {
					r.ContentURL = &u
				}
				if ttl := readPrimString(att, "title"); ttl != "" {
					r.ContentTitle = &ttl
				}
				if sz, ok := readPrimInt(att, "size"); ok {
					r.ContentSize = &sz
				}
			}
		}
	}
}

func extractCarePlanRow(r *dorisschema.FhirCarePlanRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if in := readEnumCode(pm, "intent"); in != "" {
		r.Intent = &in
		cov["intent.value"] = true
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if ttl := readPrimString(pm, "title"); ttl != "" {
		r.Title = &ttl
		cov["title.value"] = true
	}
	if desc := readPrimString(pm, "description"); desc != "" {
		r.Description = &desc
		cov["description.value"] = true
	}
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if ar, _ := extractRefField(pm, "author"); ar != "" {
		r.AuthorRef = &ar
	}
	r.CareTeamRefs = nonNilStrArr(extractRefList(pm, "care_team"))
	r.GoalRefs = nonNilStrArr(extractRefList(pm, "goal"))
	r.AddressesRefs = nonNilStrArr(extractRefList(pm, "addresses"))
}

func extractServiceRequestRow(r *dorisschema.FhirServiceRequestRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if in := readEnumCode(pm, "intent"); in != "" {
		r.Intent = &in
		cov["intent.value"] = true
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if pr := readEnumCode(pm, "priority"); pr != "" {
		r.Priority = &pr
		cov["priority.value"] = true
	}
	if dnp, ok := readPrimBool(pm, "do_not_perform"); ok {
		r.DoNotPerform = &dnp
		cov["do_not_perform.value"] = true
	}
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if req, _ := extractRefField(pm, "requester"); req != "" {
		r.RequesterRef = &req
	}
	r.PerformerRefs = nonNilStrArr(extractRefList(pm, "performer"))
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	r.BodySiteCodes = nonNilStrArr(extractCCListCodes(pm, "body_site"))
	if pi := readPrimString(pm, "patient_instruction"); pi != "" {
		r.PatientInstruction = &pi
	}
}

func extractAppointmentRow(r *dorisschema.FhirAppointmentRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if cr := firstCCCode(pm, "cancelation_reason"); cr != "" {
		r.CancelationReasonCode = &cr
	}
	r.ServiceCategoryCodes = nonNilStrArr(extractCCListCodes(pm, "service_category"))
	r.ServiceTypeCodes = nonNilStrArr(extractCCListCodes(pm, "service_type"))
	r.SpecialtyCodes = nonNilStrArr(extractCCListCodes(pm, "specialty"))
	if at := firstCCCode(pm, "appointment_type"); at != "" {
		r.AppointmentTypeCode = &at
	}
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	if p, ok := readPrimInt(pm, "priority"); ok {
		p32 := int32(p)
		r.Priority = &p32
	}
	if desc := readPrimString(pm, "description"); desc != "" {
		r.Description = &desc
		cov["description.value"] = true
	}
	if md, ok := readPrimInt(pm, "minutes_duration"); ok {
		md32 := int32(md)
		r.MinutesDuration = &md32
	}
	if pFD := pm.Descriptor().Fields().ByName("participant"); pFD != nil && pm.Has(pFD) {
		pl := pm.Get(pFD).List()
		for i := 0; i < pl.Len(); i++ {
			p := pl.Get(i).Message()
			if ar, _ := extractRefField(p, "actor"); ar != "" {
				r.ParticipantActorRefs = append(r.ParticipantActorRefs, ar)
			}
		}
	}
	r.ParticipantActorRefs = nonNilStrArr(r.ParticipantActorRefs)
}

func extractSpecimenRow(r *dorisschema.FhirSpecimenRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if accFD := pm.Descriptor().Fields().ByName("accession_identifier"); accFD != nil && pm.Has(accFD) {
		acc := pm.Get(accFD).Message()
		if v := readPrimString(acc, "value"); v != "" {
			r.AccessionValue = &v
		}
		if s := readPrimString(acc, "system"); s != "" {
			r.AccessionSystem = &s
		}
	}
	r.TypeDisplay, _ = extractCCPrimaryAndAll(pm, "type")
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	r.RequestRefs = nonNilStrArr(extractRefList(pm, "request"))
}

func extractMedicationAdminRow(r *dorisschema.FhirMedicationAdministrationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.StatusReasonCodes = nonNilStrArr(extractCCListCodes(pm, "status_reason"))
	if cc := firstCCCode(pm, "category"); cc != "" {
		r.CategoryCode = &cc
	}
	if medFD := pm.Descriptor().Fields().ByName("medication"); medFD != nil && pm.Has(medFD) {
		mMsg := pm.Get(medFD).Message()
		if ccFD := mMsg.Descriptor().Fields().ByName("codeable_concept"); ccFD != nil && mMsg.Has(ccFD) {
			k := "CodeableConcept"
			r.MedicationKind = &k
			r.MedicationDisplay, r.AllCodes = extractCCPrimaryAndAll(mMsg, "codeable_concept")
		} else if refFD := mMsg.Descriptor().Fields().ByName("reference"); refFD != nil && mMsg.Has(refFD) {
			k := "Reference"
			r.MedicationKind = &k
			if ref, _ := extractRefMessage(mMsg.Get(refFD).Message()); ref != "" {
				r.MedicationRef = &ref
			}
		}
	}
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if cr, ok := extractRefField(pm, "context"); cr != "" {
		r.ContextRef = &cr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("context"), pm, "context", cov)
		}
	}
	if rr, _ := extractRefField(pm, "request"); rr != "" {
		r.RequestRef = &rr
	}
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	r.PerformerRefs = nonNilStrArr(r.PerformerRefs)
}

func extractMedicationDispenseRow(r *dorisschema.FhirMedicationDispenseRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if cc := firstCCCode(pm, "category"); cc != "" {
		r.CategoryCode = &cc
	}
	if medFD := pm.Descriptor().Fields().ByName("medication"); medFD != nil && pm.Has(medFD) {
		mMsg := pm.Get(medFD).Message()
		if ccFD := mMsg.Descriptor().Fields().ByName("codeable_concept"); ccFD != nil && mMsg.Has(ccFD) {
			k := "CodeableConcept"
			r.MedicationKind = &k
			r.MedicationDisplay, r.AllCodes = extractCCPrimaryAndAll(mMsg, "codeable_concept")
		} else if refFD := mMsg.Descriptor().Fields().ByName("reference"); refFD != nil && mMsg.Has(refFD) {
			k := "Reference"
			r.MedicationKind = &k
			if ref, _ := extractRefMessage(mMsg.Get(refFD).Message()); ref != "" {
				r.MedicationRef = &ref
			}
		}
	}
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if cr, ok := extractRefField(pm, "context"); cr != "" {
		r.ContextRef = &cr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("context"), pm, "context", cov)
		}
	}
	r.AuthorizingPrescriptionRefs = nonNilStrArr(extractRefList(pm, "authorizing_prescription"))
}

func extractMedicationStatementRow(r *dorisschema.FhirMedicationStatementRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.StatusReasonCodes = nonNilStrArr(extractCCListCodes(pm, "status_reason"))
	if cc := firstCCCode(pm, "category"); cc != "" {
		r.CategoryCode = &cc
	}
	if medFD := pm.Descriptor().Fields().ByName("medication"); medFD != nil && pm.Has(medFD) {
		mMsg := pm.Get(medFD).Message()
		if ccFD := mMsg.Descriptor().Fields().ByName("codeable_concept"); ccFD != nil && mMsg.Has(ccFD) {
			k := "CodeableConcept"
			r.MedicationKind = &k
			r.MedicationDisplay, r.AllCodes = extractCCPrimaryAndAll(mMsg, "codeable_concept")
		} else if refFD := mMsg.Descriptor().Fields().ByName("reference"); refFD != nil && mMsg.Has(refFD) {
			k := "Reference"
			r.MedicationKind = &k
			if ref, _ := extractRefMessage(mMsg.Get(refFD).Message()); ref != "" {
				r.MedicationRef = &ref
			}
		}
	}
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if cr, ok := extractRefField(pm, "context"); cr != "" {
		r.ContextRef = &cr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("context"), pm, "context", cov)
		}
	}
	if isr, _ := extractRefField(pm, "information_source"); isr != "" {
		r.InformationSourceRef = &isr
	}
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
}

func extractFamilyMemberHistoryRow(r *dorisschema.FhirFamilyMemberHistoryRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if dar := firstCCCode(pm, "data_absent_reason"); dar != "" {
		r.DataAbsentReasonCode = &dar
	}
	if pr, ok := extractRefField(pm, "patient"); pr != "" {
		r.PatientRef = &pr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("patient"), pm, "patient", cov)
		}
	}
	if nm := readPrimString(pm, "name"); nm != "" {
		r.Name = &nm
		cov["name.value"] = true
	}
	r.RelationshipSystem, r.RelationshipCode = firstCCSysCode(pm, "relationship")
	if sx := firstCCCode(pm, "sex"); sx != "" {
		r.SexCode = &sx
	}
	if condFD := pm.Descriptor().Fields().ByName("condition"); condFD != nil && pm.Has(condFD) {
		cl := pm.Get(condFD).List()
		for i := 0; i < cl.Len(); i++ {
			c := cl.Get(i).Message()
			disp, codes := extractCCPrimaryAndAll(c, "code")
			r.ConditionCodes = append(r.ConditionCodes, codes...)
			if disp != nil {
				r.ConditionDisplays = append(r.ConditionDisplays, *disp)
			}
		}
	}
	r.ConditionCodes = nonNilStrArr(r.ConditionCodes)
	r.ConditionDisplays = nonNilStrArr(r.ConditionDisplays)
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
}

func extractCoverageRow(r *dorisschema.FhirCoverageRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.TypeDisplay, _ = extractCCPrimaryAndAll(pm, "type")
	if sid := readPrimString(pm, "subscriber_id"); sid != "" {
		r.SubscriberID = &sid
		cov["subscriber_id.value"] = true
	}
	if sr, _ := extractRefField(pm, "subscriber"); sr != "" {
		r.SubscriberRef = &sr
	}
	if br, ok := extractRefField(pm, "beneficiary"); br != "" {
		r.BeneficiaryRef = &br
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("beneficiary"), pm, "beneficiary", cov)
		}
	}
	if rel := firstCCCode(pm, "relationship"); rel != "" {
		r.RelationshipCode = &rel
	}
	r.PayorRefs = nonNilStrArr(extractRefList(pm, "payor"))
	r.PayorDisplays = nonNilStrArr(r.PayorDisplays)
	if net := readPrimString(pm, "network"); net != "" {
		r.Network = &net
		cov["network.value"] = true
	}
	if ord, ok := readPrimInt(pm, "order"); ok {
		o32 := int32(ord)
		r.OrderNum = &o32
	}
}

func extractConsentRow(r *dorisschema.FhirConsentRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if sc := firstCCCode(pm, "scope"); sc != "" {
		r.ScopeCode = &sc
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if pr, ok := extractRefField(pm, "patient"); pr != "" {
		r.PatientRef = &pr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("patient"), pm, "patient", cov)
		}
	}
	r.PerformerRefs = nonNilStrArr(extractRefList(pm, "performer"))
	r.OrganizationRefs = nonNilStrArr(extractRefList(pm, "organization"))
	r.PolicyUris = nonNilStrArr(r.PolicyUris)
	if pr := firstCCCode(pm, "policy_rule"); pr != "" {
		r.PolicyRuleCode = &pr
	}
	r.ProvisionPurposeCodes = nonNilStrArr(r.ProvisionPurposeCodes)
}

func extractTaskRow(r *dorisschema.FhirTaskRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if bs := firstCCCode(pm, "business_status"); bs != "" {
		r.BusinessStatusCode = &bs
	}
	if in := readEnumCode(pm, "intent"); in != "" {
		r.Intent = &in
		cov["intent.value"] = true
	}
	if pr := readEnumCode(pm, "priority"); pr != "" {
		r.Priority = &pr
		cov["priority.value"] = true
	}
	r.CodeDisplay, _ = extractCCPrimaryAndAll(pm, "code")
	if desc := readPrimString(pm, "description"); desc != "" {
		r.Description = &desc
		cov["description.value"] = true
	}
	if fr, _ := extractRefField(pm, "focus"); fr != "" {
		r.FocusRef = &fr
	}
	if forR, ok := extractRefField(pm, "for"); forR != "" {
		r.ForRef = &forR
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("for"), pm, "for", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if req, _ := extractRefField(pm, "requester"); req != "" {
		r.RequesterRef = &req
	}
	if ow, _ := extractRefField(pm, "owner"); ow != "" {
		r.OwnerRef = &ow
	}
	if rc := firstCCCode(pm, "reason_code"); rc != "" {
		r.ReasonCode = &rc
	}
}

func extractImagingStudyRow(r *dorisschema.FhirImagingStudyRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if idFD := pm.Descriptor().Fields().ByName("identifier"); idFD != nil && pm.Has(idFD) {
		il := pm.Get(idFD).List()
		for i := 0; i < il.Len(); i++ {
			idMsg := il.Get(i).Message()
			sys := readPrimString(idMsg, "system")
			val := readPrimString(idMsg, "value")
			if val == "" {
				continue
			}
			if strings.Contains(sys, "urn:dicom:uid") || strings.HasPrefix(val, "urn:oid:") {
				u := strings.TrimPrefix(val, "urn:oid:")
				r.StudyInstanceUid = &u
			} else if r.AccessionNumber == nil {
				r.AccessionNumber = &val
			}
		}
	}
	if modFD := pm.Descriptor().Fields().ByName("modality"); modFD != nil && pm.Has(modFD) {
		ml := pm.Get(modFD).List()
		for i := 0; i < ml.Len(); i++ {
			if c := readPrimString(ml.Get(i).Message(), "code"); c != "" {
				r.Modalities = append(r.Modalities, c)
			}
		}
	}
	r.Modalities = nonNilStrArr(r.Modalities)
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	r.BasedOnRefs = nonNilStrArr(extractRefList(pm, "based_on"))
	if rr, _ := extractRefField(pm, "referrer"); rr != "" {
		r.ReferrerRef = &rr
	}
	r.InterpreterRefs = nonNilStrArr(extractRefList(pm, "interpreter"))
	r.EndpointRefs = nonNilStrArr(extractRefList(pm, "endpoint"))
	if ns, ok := readPrimInt(pm, "number_of_series"); ok {
		n := int32(ns)
		r.NumberOfSeries = &n
	}
	if ni, ok := readPrimInt(pm, "number_of_instances"); ok {
		n := int32(ni)
		r.NumberOfInstances = &n
	}
	r.ProcedureCodes = nonNilStrArr(extractCCListCodes(pm, "procedure_code"))
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
	if desc := readPrimString(pm, "description"); desc != "" {
		r.Description = &desc
		cov["description.value"] = true
	}
}

func extractResearchSubjectRow(r *dorisschema.FhirResearchSubjectRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if sr, ok := extractRefField(pm, "study"); sr != "" {
		r.StudyRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("study"), pm, "study", cov)
		}
	}
	if ir, ok := extractRefField(pm, "individual"); ir != "" {
		r.IndividualRef = &ir
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("individual"), pm, "individual", cov)
		}
	}
	if aa := readPrimString(pm, "assigned_arm"); aa != "" {
		r.AssignedArm = &aa
		cov["assigned_arm.value"] = true
	}
	if act := readPrimString(pm, "actual_arm"); act != "" {
		r.ActualArm = &act
		cov["actual_arm.value"] = true
	}
	if cr, _ := extractRefField(pm, "consent"); cr != "" {
		r.ConsentRef = &cr
	}
}

func extractCommunicationRow(r *dorisschema.FhirCommunicationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if src := firstCCCode(pm, "status_reason"); src != "" {
		r.StatusReasonCode = &src
	}
	r.CategoryCodes = nonNilStrArr(extractCCListCodes(pm, "category"))
	if pr := readEnumCode(pm, "priority"); pr != "" {
		r.Priority = &pr
		cov["priority.value"] = true
	}
	r.MediumCodes = nonNilStrArr(extractCCListCodes(pm, "medium"))
	if sr, ok := extractRefField(pm, "subject"); sr != "" {
		r.SubjectRef = &sr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("subject"), pm, "subject", cov)
		}
	}
	if tc := firstCCCode(pm, "topic"); tc != "" {
		r.TopicCode = &tc
	}
	if er, ok := extractRefField(pm, "encounter"); er != "" {
		r.EncounterRef = &er
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("encounter"), pm, "encounter", cov)
		}
	}
	if sn, _ := extractRefField(pm, "sender"); sn != "" {
		r.SenderRef = &sn
	}
	r.RecipientRefs = nonNilStrArr(extractRefList(pm, "recipient"))
	r.ReasonCodes = nonNilStrArr(extractCCListCodes(pm, "reason_code"))
}

func extractPractitionerRow(r *dorisschema.FhirPractitionerRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if b, ok := readPrimBool(pm, "active"); ok {
		r.Active = &b
		cov["active.value"] = true
	}
	if g := readEnumCode(pm, "gender"); g != "" {
		r.Gender = &g
		cov["gender.value"] = true
	}
	if idFD := pm.Descriptor().Fields().ByName("identifier"); idFD != nil && pm.Has(idFD) {
		il := pm.Get(idFD).List()
		for i := 0; i < il.Len(); i++ {
			idMsg := il.Get(i).Message()
			sys := readPrimString(idMsg, "system")
			val := readPrimString(idMsg, "value")
			if val != "" {
				r.AllIdentifiers = append(r.AllIdentifiers, val)
				if strings.Contains(sys, "us-npi") && r.Npi == nil {
					r.Npi = &val
				}
			}
		}
	}
	r.AllIdentifiers = nonNilStrArr(r.AllIdentifiers)
	if nameFD := pm.Descriptor().Fields().ByName("name"); nameFD != nil && pm.Has(nameFD) {
		nl := pm.Get(nameFD).List()
		if nl.Len() > 0 {
			n := nl.Get(0).Message()
			if fam := readPrimString(n, "family"); fam != "" {
				r.FamilyName = &fam
			}
			if txt := readPrimString(n, "text"); txt != "" {
				r.NameText = &txt
			}
			if gFD := n.Descriptor().Fields().ByName("given"); gFD != nil && n.Has(gFD) {
				gl := n.Get(gFD).List()
				for j := 0; j < gl.Len(); j++ {
					if gs := readStringValue(gl.Get(j).Message()); gs != "" {
						r.GivenNames = append(r.GivenNames, gs)
					}
				}
			}
		}
	}
	r.GivenNames = nonNilStrArr(r.GivenNames)
	r.QualificationCodes = nonNilStrArr(r.QualificationCodes)
}

func extractOrganizationRow(r *dorisschema.FhirOrganizationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if b, ok := readPrimBool(pm, "active"); ok {
		r.Active = &b
		cov["active.value"] = true
	}
	if nm := readPrimString(pm, "name"); nm != "" {
		r.Name = &nm
		cov["name.value"] = true
	}
	if alFD := pm.Descriptor().Fields().ByName("alias"); alFD != nil && pm.Has(alFD) {
		al := pm.Get(alFD).List()
		for i := 0; i < al.Len(); i++ {
			if v := readStringValue(al.Get(i).Message()); v != "" {
				r.Aliases = append(r.Aliases, v)
			}
		}
	}
	r.Aliases = nonNilStrArr(r.Aliases)
	r.TypeCodes = nonNilStrArr(extractCCListCodes(pm, "type"))
	if po, _ := extractRefField(pm, "part_of"); po != "" {
		r.PartOfRef = &po
	}
}

func extractLocationRow(r *dorisschema.FhirLocationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	if nm := readPrimString(pm, "name"); nm != "" {
		r.Name = &nm
		cov["name.value"] = true
	}
	if md := readEnumCode(pm, "mode"); md != "" {
		r.Mode = &md
		cov["mode.value"] = true
	}
	r.Aliases = nonNilStrArr(r.Aliases)
	r.TypeCodes = nonNilStrArr(extractCCListCodes(pm, "type"))
	if mo, _ := extractRefField(pm, "managing_organization"); mo != "" {
		r.ManagingOrgRef = &mo
	}
	if po, _ := extractRefField(pm, "part_of"); po != "" {
		r.PartOfRef = &po
	}
}

func extractMedicationRow(r *dorisschema.FhirMedicationRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if st := readEnumCode(pm, "status"); st != "" {
		r.Status = &st
		cov["status.value"] = true
	}
	r.CodeDisplay, r.AllCodes = extractCCPrimaryAndAll(pm, "code")
	r.AllCodes = nonNilStrArr(r.AllCodes)
	if fc := firstCCCode(pm, "form"); fc != "" {
		r.FormCode = &fc
	}
	if mr, _ := extractRefField(pm, "manufacturer"); mr != "" {
		r.ManufacturerRef = &mr
	}
	r.IngredientCodes = nonNilStrArr(r.IngredientCodes)
}

func extractPractitionerRoleRow(r *dorisschema.FhirPractitionerRoleRowDoris, pm protoreflect.Message, cov map[string]bool) {
	if b, ok := readPrimBool(pm, "active"); ok {
		r.Active = &b
		cov["active.value"] = true
	}
	if pr, ok := extractRefField(pm, "practitioner"); pr != "" {
		r.PractitionerRef = &pr
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("practitioner"), pm, "practitioner", cov)
		}
	}
	if or, ok := extractRefField(pm, "organization"); or != "" {
		r.OrganizationRef = &or
		if ok {
			markSimpleRefCovered(pm.Descriptor().Fields().ByName("organization"), pm, "organization", cov)
		}
	}
	r.RoleCodes = nonNilStrArr(extractCCListCodes(pm, "code"))
	r.SpecialtyCodes = nonNilStrArr(extractCCListCodes(pm, "specialty"))
	r.LocationRefs = nonNilStrArr(extractRefList(pm, "location"))
	r.HealthcareServiceRefs = nonNilStrArr(extractRefList(pm, "healthcare_service"))
}

// ============================================================================
// Envelope Copy Helpers & Proto Field Utilities
// ============================================================================

func applyEnvelopeToCoreRow(row CoreRow, ef envelopeFields) {
	switch r := row.(type) {
	case *dorisschema.FhirPatientRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirEncounterRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirConditionRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirObservationRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirMedicationRequestRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirDiagnosticReportRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirProcedureRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirAllergyIntoleranceRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirImmunizationRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirDocumentReferenceRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirCarePlanRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirServiceRequestRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirAppointmentRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirSpecimenRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirMedicationAdministrationRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirMedicationDispenseRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirMedicationStatementRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirFamilyMemberHistoryRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirCoverageRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirConsentRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirTaskRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirImagingStudyRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirResearchSubjectRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirCommunicationRowDoris:
		setPatientEnv(&r.PatientID, &r.ResID, &r.TenantID, &r.FhirPatientRefID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EventMonth, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirPractitionerRowDoris:
		setDirectoryEnv(&r.TenantID, &r.ResID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirOrganizationRowDoris:
		setDirectoryEnv(&r.TenantID, &r.ResID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirLocationRowDoris:
		setDirectoryEnv(&r.TenantID, &r.ResID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirMedicationRowDoris:
		setDirectoryEnv(&r.TenantID, &r.ResID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	case *dorisschema.FhirPractitionerRoleRowDoris:
		setDirectoryEnv(&r.TenantID, &r.ResID, &r.ResVersion, &r.IsDeleted, &r.RecordStatus, &r.SourceKind, &r.OriginSourceRecordID, &r.PublicationGeneration, &r.LastUpdated, &r.IdempotencyKey, &r.HasExtensions, &r.HasOverflowElements, &r.HasChildRows, &r.ImplicitRules, &r.Language, &r.MetaSource, &r.MetaProfiles, &r.MetaSecurity, &r.MetaTags, &r.NarrativeStatus, &r.NarrativeDiv, &r.EncounterID, &r.CodeSystem, &r.Code, &r.EffectiveStart, &r.EffectiveEnd, &r.ValueQuantity, &r.ValueUnitSys, &r.ValueUnitCode, &r.StringTokens, &r.CodeTokens, &r.ReferenceTokens, &r.URITokens, ef)
	}
}

func setPatientEnv(
	patID, resID, tenantID, patRefID *string,
	resVer *int32, isDel *bool, recStat, srcKind, origID *string, pubGen *int64,
	lastUpd *time.Time, idemKey *(*string), hasExt, hasOv, hasChild *bool,
	impRules, lang, metaSrc *(*string), metaProf, metaSec, metaTag *dorisschema.DorisStringArray,
	narStat, narDiv *(*string), evMonth *string,
	encID, codeSys, code *(*string), effStart, effEnd *(*time.Time),
	valQty *(*float64), valUSys, valUCode *(*string),
	strTok, codeTok, refTok, uriTok *dorisschema.DorisStringArray,
	ef envelopeFields,
) {
	*patID = ef.patientID
	*resID = ef.resID
	*tenantID = ef.tenantID
	*patRefID = ef.fhirPatientRefID
	*resVer = ef.resVersion
	*isDel = ef.isDeleted
	*recStat = ef.recordStatus
	*srcKind = ef.sourceKind
	*origID = ef.originSourceRecordID
	*pubGen = ef.publicationGeneration
	*lastUpd = ef.lastUpdated
	*idemKey = ef.idempotencyKey
	*hasExt = ef.hasExtensions
	*hasOv = ef.hasOverflowElements
	*hasChild = ef.hasChildRows
	*impRules = ef.implicitRules
	*lang = ef.language
	*metaSrc = ef.metaSource
	*metaProf = nonNilStrArr(ef.metaProfiles)
	*metaSec = nonNilStrArr(ef.metaSecurity)
	*metaTag = nonNilStrArr(ef.metaTags)
	*narStat = ef.narrativeStatus
	*narDiv = ef.narrativeDiv
	*evMonth = ef.eventMonth
	*encID = ef.encounterID
	*codeSys = ef.codeSystem
	*code = ef.code
	*effStart = ef.effectiveStart
	*effEnd = ef.effectiveEnd
	*valQty = ef.valueQuantity
	*valUSys = ef.valueUnitSys
	*valUCode = ef.valueUnitCode
	*strTok = nonNilStrArr(ef.stringTokens)
	*codeTok = nonNilStrArr(ef.codeTokens)
	*refTok = nonNilStrArr(ef.referenceTokens)
	*uriTok = nonNilStrArr(ef.uriTokens)
}

func setDirectoryEnv(
	tenantID, resID *string,
	resVer *int32, isDel *bool, recStat, srcKind, origID *string, pubGen *int64,
	lastUpd *time.Time, idemKey *(*string), hasExt, hasOv, hasChild *bool,
	impRules, lang, metaSrc *(*string), metaProf, metaSec, metaTag *dorisschema.DorisStringArray,
	narStat, narDiv *(*string),
	encID, codeSys, code *(*string), effStart, effEnd *(*time.Time),
	valQty *(*float64), valUSys, valUCode *(*string),
	strTok, codeTok, refTok, uriTok *dorisschema.DorisStringArray,
	ef envelopeFields,
) {
	*tenantID = ef.tenantID
	*resID = ef.resID
	*resVer = ef.resVersion
	*isDel = ef.isDeleted
	*recStat = ef.recordStatus
	*srcKind = ef.sourceKind
	*origID = ef.originSourceRecordID
	*pubGen = ef.publicationGeneration
	*lastUpd = ef.lastUpdated
	*idemKey = ef.idempotencyKey
	*hasExt = ef.hasExtensions
	*hasOv = ef.hasOverflowElements
	*hasChild = ef.hasChildRows
	*impRules = ef.implicitRules
	*lang = ef.language
	*metaSrc = ef.metaSource
	*metaProf = nonNilStrArr(ef.metaProfiles)
	*metaSec = nonNilStrArr(ef.metaSecurity)
	*metaTag = nonNilStrArr(ef.metaTags)
	*narStat = ef.narrativeStatus
	*narDiv = ef.narrativeDiv
	*encID = ef.encounterID
	*codeSys = ef.codeSystem
	*code = ef.code
	*effStart = ef.effectiveStart
	*effEnd = ef.effectiveEnd
	*valQty = ef.valueQuantity
	*valUSys = ef.valueUnitSys
	*valUCode = ef.valueUnitCode
	*strTok = nonNilStrArr(ef.stringTokens)
	*codeTok = nonNilStrArr(ef.codeTokens)
	*refTok = nonNilStrArr(ef.referenceTokens)
	*uriTok = nonNilStrArr(ef.uriTokens)
}

func readEnvelopeFromCoreRow(row CoreRow) envelopeFields {
	cols := row.Columns()
	vals := row.Values()
	var ef envelopeFields
	for i, col := range cols {
		v := vals[i]
		switch col {
		case "patient_id":
			ef.patientID, _ = v.(string)
		case "res_id":
			ef.resID, _ = v.(string)
		case "tenant_id":
			ef.tenantID, _ = v.(string)
		case "fhir_patient_ref_id":
			ef.fhirPatientRefID, _ = v.(string)
		case "res_version":
			ef.resVersion, _ = v.(int32)
		case "is_deleted":
			ef.isDeleted, _ = v.(bool)
		case "record_status":
			ef.recordStatus, _ = v.(string)
		case "origin_source_record_id":
			ef.originSourceRecordID, _ = v.(string)
		case "publication_generation":
			ef.publicationGeneration, _ = v.(int64)
		case "last_updated":
			ef.lastUpdated, _ = v.(time.Time)
		case "idempotency_key":
			if p, ok := v.(*string); ok {
				ef.idempotencyKey = p
			}
		case "has_extensions":
			ef.hasExtensions, _ = v.(bool)
		case "has_overflow_elements":
			ef.hasOverflowElements, _ = v.(bool)
		case "has_child_rows":
			ef.hasChildRows, _ = v.(bool)
		case "implicit_rules":
			if p, ok := v.(*string); ok {
				ef.implicitRules = p
			}
		case "language":
			if p, ok := v.(*string); ok {
				ef.language = p
			}
		case "meta_source":
			if p, ok := v.(*string); ok {
				ef.metaSource = p
			}
		case "meta_profiles":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				ef.metaProfiles = a
			}
		case "meta_security":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				ef.metaSecurity = a
			}
		case "meta_tags":
			if a, ok := v.(dorisschema.DorisStringArray); ok {
				ef.metaTags = a
			}
		case "narrative_status":
			if p, ok := v.(*string); ok {
				ef.narrativeStatus = p
			}
		case "narrative_div":
			if p, ok := v.(*string); ok {
				ef.narrativeDiv = p
			}
		}
	}
	return ef
}

func nonNilStrArr(in []string) dorisschema.DorisStringArray {
	if len(in) == 0 {
		return dorisschema.DorisStringArray{}
	}
	return dorisschema.DorisStringArray(in)
}

func readPrimBool(pm protoreflect.Message, fieldName string) (bool, bool) {
	if pm == nil || !pm.IsValid() {
		return false, false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return false, false
	}
	return readBoolValue(pm.Get(fd).Message())
}

func setPrimBool(pm protoreflect.Message, fieldName string, val bool) {
	if pm == nil || !pm.IsValid() {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setBoolValue(pm.Mutable(fd).Message(), val)
}

func readPrimInt(pm protoreflect.Message, fieldName string) (int64, bool) {
	if pm == nil || !pm.IsValid() {
		return 0, false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return 0, false
	}
	return readIntValue(pm.Get(fd).Message())
}

func setPrimInt(pm protoreflect.Message, fieldName string, val int64) {
	if pm == nil || !pm.IsValid() {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setIntValue(pm.Mutable(fd).Message(), val)
}

func readEnumCode(pm protoreflect.Message, fieldName string) string {
	if pm == nil || !pm.IsValid() {
		return ""
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return ""
	}
	return readEnumValue(pm.Get(fd).Message())
}

func readEnumValue(sub protoreflect.Message) string {
	if sub == nil || !sub.IsValid() {
		return ""
	}
	vFD := sub.Descriptor().Fields().ByName("value")
	if vFD == nil {
		return ""
	}
	if vFD.Kind() == protoreflect.StringKind {
		return sub.Get(vFD).String()
	}
	if vFD.Kind() == protoreflect.EnumKind {
		if ev := vFD.Enum().Values().ByNumber(sub.Get(vFD).Enum()); ev != nil && ev.Number() != 0 {
			return strings.ToLower(strings.ReplaceAll(string(ev.Name()), "_", "-"))
		}
	}
	return ""
}

func setEnumCode(pm protoreflect.Message, fieldName, code string) {
	if pm == nil || !pm.IsValid() || code == "" {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	sub := pm.Mutable(fd).Message()
	vFD := sub.Descriptor().Fields().ByName("value")
	if vFD == nil {
		return
	}
	if vFD.Kind() == protoreflect.StringKind {
		sub.Set(vFD, protoreflect.ValueOfString(code))
		return
	}
	if vFD.Kind() == protoreflect.EnumKind {
		enumName := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
		if ev := vFD.Enum().Values().ByName(protoreflect.Name(enumName)); ev != nil {
			sub.Set(vFD, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
}

func firstCCCode(pm protoreflect.Message, fieldName string) string {
	_, code := firstCCSysCode(pm, fieldName)
	if code == nil {
		return ""
	}
	return *code
}

func firstCCSysCode(pm protoreflect.Message, fieldName string) (*string, *string) {
	if pm == nil || !pm.IsValid() {
		return nil, nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return nil, nil
	}
	cc := pm.Get(fd).Message()
	codFD := cc.Descriptor().Fields().ByName("coding")
	if codFD == nil || !cc.Has(codFD) {
		return nil, nil
	}
	cl := cc.Get(codFD).List()
	if cl.Len() == 0 {
		return nil, nil
	}
	c0 := cl.Get(0).Message()
	var sysPtr, codePtr *string
	if s := readPrimString(c0, "system"); s != "" {
		sysPtr = &s
	}
	if c := readPrimString(c0, "code"); c != "" {
		codePtr = &c
	}
	return sysPtr, codePtr
}

func extractCCPrimaryAndAll(pm protoreflect.Message, fieldName string) (disp *string, all []string) {
	if pm == nil || !pm.IsValid() {
		return nil, nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return nil, nil
	}
	cc := pm.Get(fd).Message()
	if txt := readPrimString(cc, "text"); txt != "" {
		disp = &txt
	}
	codFD := cc.Descriptor().Fields().ByName("coding")
	if codFD == nil || !cc.Has(codFD) {
		return disp, nil
	}
	cl := cc.Get(codFD).List()
	for i := 0; i < cl.Len(); i++ {
		c := cl.Get(i).Message()
		sys := readPrimString(c, "system")
		code := readPrimString(c, "code")
		if disp == nil {
			if d := readPrimString(c, "display"); d != "" {
				disp = &d
			}
		}
		if code != "" {
			all = append(all, sys+"|"+code)
		}
	}
	return disp, all
}

func extractCCListCodes(pm protoreflect.Message, fieldName string) []string {
	if pm == nil || !pm.IsValid() {
		return nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() || !pm.Has(fd) {
		return nil
	}
	var out []string
	l := pm.Get(fd).List()
	for i := 0; i < l.Len(); i++ {
		cc := l.Get(i).Message()
		if codFD := cc.Descriptor().Fields().ByName("coding"); codFD != nil && cc.Has(codFD) {
			cl := cc.Get(codFD).List()
			for j := 0; j < cl.Len(); j++ {
				if c := readPrimString(cl.Get(j).Message(), "code"); c != "" {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func readQuantityNum(pm protoreflect.Message, fieldName string) (float64, bool) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) {
		return 0, false
	}
	q := pm.Get(fd).Message()
	vFD := q.Descriptor().Fields().ByName("value")
	if vFD == nil || !q.Has(vFD) {
		return 0, false
	}
	raw := readStringValue(q.Get(vFD).Message())
	f, err := strconv.ParseFloat(raw, 64)
	return f, err == nil
}

func extractRefField(pm protoreflect.Message, fieldName string) (string, bool) {
	if pm == nil || !pm.IsValid() {
		return "", false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return "", false
	}
	return extractRefMessage(pm.Get(fd).Message())
}

func extractRefList(pm protoreflect.Message, fieldName string) []string {
	if pm == nil || !pm.IsValid() {
		return nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() || !pm.Has(fd) {
		return nil
	}
	l := pm.Get(fd).List()
	var out []string
	for i := 0; i < l.Len(); i++ {
		if ref, _ := extractRefMessage(l.Get(i).Message()); ref != "" {
			out = append(out, ref)
		}
	}
	return out
}

func extractRefMessage(refMsg protoreflect.Message) (string, bool) {
	s, _ := extractReferenceStringAndKind(refMsg)
	return s, refHasOnlySimpleTarget(refMsg)
}

func extractReferenceStringAndKind(refMsg protoreflect.Message) (string, string) {
	if refMsg == nil || !refMsg.IsValid() {
		return "", ""
	}
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return "", ""
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return "", ""
	}
	kind := string(active.Name())
	sub := refMsg.Get(active).Message()
	val := readStringValue(sub)
	switch kind {
	case "uri":
		return val, kind
	case "fragment":
		return "#" + val, kind
	case "resource_id":
		return val, kind
	default:
		if val == "" {
			return "", kind
		}
		if opts := active.Options(); opts != nil {
			// Typed ReferenceId field: derive FHIR resource type from field name (e.g. patient_id -> Patient)
			resType := snakeIDToPascal(strings.TrimSuffix(kind, "_id"))
			if resType != "" {
				return resType + "/" + val, kind
			}
		}
		return val, kind
	}
}

func refHasOnlySimpleTarget(refMsg protoreflect.Message) bool {
	if refMsg == nil || !refMsg.IsValid() {
		return false
	}
	for _, extra := range []string{"id", "extension", "type", "identifier", "display"} {
		if fd := refMsg.Descriptor().Fields().ByName(protoreflect.Name(extra)); fd != nil && refMsg.Has(fd) {
			return false
		}
	}
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return false
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return false
	}
	if active.Name() == "uri" || active.Name() == "fragment" || active.Name() == "resource_id" {
		return false
	}
	sub := refMsg.Get(active).Message()
	if histFD := sub.Descriptor().Fields().ByName("history"); histFD != nil && sub.Has(histFD) {
		return false
	}
	return readStringValue(sub) != ""
}

func markSimpleRefCovered(fd protoreflect.FieldDescriptor, parent protoreflect.Message, path string, cov map[string]bool) {
	if fd == nil || !parent.Has(fd) {
		return
	}
	markSimpleRefCoveredMsg(parent.Get(fd).Message(), path, cov)
}

func markSimpleRefCoveredMsg(refMsg protoreflect.Message, path string, cov map[string]bool) {
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return
	}
	cov[path+"."+string(active.Name())+".value"] = true
}

func setRefField(pm protoreflect.Message, fieldName, refStr string) {
	if pm == nil || !pm.IsValid() || refStr == "" {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setReferenceFromString(pm.Mutable(fd).Message(), refStr)
}

func setReferenceFromString(refMsg protoreflect.Message, refStr string) {
	if refMsg == nil || !refMsg.IsValid() || refStr == "" {
		return
	}
	if strings.HasPrefix(refStr, "#") {
		setPrimString(refMsg, "fragment", strings.TrimPrefix(refStr, "#"))
		return
	}
	if slash := strings.IndexByte(refStr, '/'); slash > 0 && !strings.Contains(refStr, "://") {
		resType := refStr[:slash]
		resID := refStr[slash+1:]
		if !strings.Contains(resID, "/") {
			fieldName := pascalToSnake(resType) + "_id"
			if fd := refMsg.Descriptor().Fields().ByName(protoreflect.Name(fieldName)); fd != nil {
				setPrimString(refMsg, fieldName, resID)
				return
			}
		}
	}
	setPrimString(refMsg, "uri", refStr)
}

func snakeIDToPascal(s string) string {
	parts := strings.Split(s, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + p[1:])
	}
	return b.String()
}

func pascalToSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
