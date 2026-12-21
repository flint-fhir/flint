package doris

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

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
