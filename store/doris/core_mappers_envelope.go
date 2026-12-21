package doris

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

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
