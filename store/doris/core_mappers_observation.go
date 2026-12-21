package doris

import (
	"fmt"
	"sort"
	"strconv"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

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
