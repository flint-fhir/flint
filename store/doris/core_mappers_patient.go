package doris

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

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
