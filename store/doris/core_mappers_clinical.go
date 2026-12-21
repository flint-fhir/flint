package doris

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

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
