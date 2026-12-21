package hl7v2

import (
	"strconv"
	"strings"
)

func (b *bundleBuilder) mapPatient(pid *Segment, nk1s []*Segment, orgID string, fallbackKey string) (string, map[string]any) {
	var identifiers []any
	var primaryAssigner, primaryValue string

	// PID-3 Patient Identifier List (repeating CX)
	for _, rep := range pid.Field(3).Repetitions {
		idVal := strings.TrimSpace(rep.Comp(1))
		if idVal == "" {
			continue
		}
		assigner := firstNonEmptyStr(rep.Sub(4, 2), rep.Sub(4, 1))
		typeCode := strings.ToUpper(strings.TrimSpace(rep.Comp(5)))
		sysURI := normalizeAssigningAuthority(assigner, b.sysPrefix+"/mrn")
		if primaryValue == "" || (typeCode == "MR" && primaryAssigner == "") {
			primaryAssigner = sysURI
			primaryValue = idVal
		}
		idObj := map[string]any{
			"system": sysURI,
			"value":  idVal,
		}
		if typeCode != "" {
			idObj["type"] = map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
						"code":   typeCode,
					},
				},
			}
		}
		identifiers = append(identifiers, idObj)
	}

	// PID-2 fallback legacy patient ID if PID-3 was empty
	if len(identifiers) == 0 {
		if altID := strings.TrimSpace(pid.Val(2, 1)); altID != "" {
			sysURI := normalizeAssigningAuthority(pid.Val(2, 4), b.sysPrefix+"/patient-id")
			primaryAssigner = sysURI
			primaryValue = altID
			identifiers = append(identifiers, map[string]any{
				"system": sysURI,
				"value":  altID,
			})
		}
	}

	// PID-19 SSN Number
	if ssn := strings.TrimSpace(pid.Str(19)); ssn != "" {
		identifiers = append(identifiers, map[string]any{
			"system": "http://hl7.org/fhir/sid/us-ssn",
			"value":  ssn,
			"type": map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
						"code":   "SS",
					},
				},
			},
		})
	}

	// PID-5 Patient Name (repeating XPN)
	var names []any
	for _, rep := range pid.Field(5).Repetitions {
		if nm := mapXPNToHumanName(rep); nm != nil {
			names = append(names, nm)
		}
	}

	// BirthDate (PID-7)
	birthDate, hasBirth := ParseTimestamp(pid.Val(7, 1), true)

	// Deterministic Patient ID
	var patID string
	if primaryValue != "" {
		patID = deterministicID("pat", primaryAssigner, primaryValue)
	} else {
		patID = deterministicID("pat", pid.Val(5, 1), pid.Val(5, 2), birthDate, fallbackKey)
	}

	pat := map[string]any{
		"resourceType": "Patient",
		"id":           patID,
		"active":       true,
	}
	if len(identifiers) > 0 {
		pat["identifier"] = identifiers
	}
	if len(names) > 0 {
		pat["name"] = names
	}
	if hasBirth {
		pat["birthDate"] = birthDate
	}
	if g := mapHL7Gender(pid.Str(8)); g != "" {
		pat["gender"] = g
	}

	// PID-11 Address (repeating XAD)
	var addrs []any
	for _, rep := range pid.Field(11).Repetitions {
		if addr := mapXADToAddress(rep); addr != nil {
			addrs = append(addrs, addr)
		}
	}
	if len(addrs) > 0 {
		pat["address"] = addrs
	}

	// PID-13 Home Phone & PID-14 Business Phone (repeating XTN)
	var telecoms []any
	for _, rep := range pid.Field(13).Repetitions {
		if tel := mapXTNToContactPoint(rep, "home"); tel != nil {
			telecoms = append(telecoms, tel)
		}
	}
	for _, rep := range pid.Field(14).Repetitions {
		if tel := mapXTNToContactPoint(rep, "work"); tel != nil {
			telecoms = append(telecoms, tel)
		}
	}
	if len(telecoms) > 0 {
		pat["telecom"] = telecoms
	}

	// PID-15 Primary Language
	if langCode := strings.TrimSpace(pid.Val(15, 1)); langCode != "" {
		langText := firstNonEmptyStr(pid.Val(15, 2), langCode)
		pat["communication"] = []any{
			map[string]any{
				"language": map[string]any{
					"coding": []any{
						map[string]any{
							"system":  "urn:ietf:bcp:47",
							"code":    normalizeLanguageBCP47(langCode),
							"display": langText,
						},
					},
					"text": langText,
				},
				"preferred": true,
			},
		}
	}

	// PID-16 Marital Status
	if ms := strings.ToUpper(strings.TrimSpace(pid.Val(16, 1))); ms != "" {
		if v3ms := mapMaritalStatus(ms); v3ms != "" {
			pat["maritalStatus"] = map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus",
						"code":   v3ms,
					},
				},
			}
		}
	}

	// US Core Race (PID-10) & Ethnicity (PID-22) extensions
	var exts []any
	if raceExt := mapOMBRaceExtension(pid.Field(10)); raceExt != nil {
		exts = append(exts, raceExt)
	}
	if ethExt := mapOMBEthnicityExtension(pid.Field(22)); ethExt != nil {
		exts = append(exts, ethExt)
	}
	if len(exts) > 0 {
		pat["extension"] = exts
	}

	// PID-29 Death Date/Time & PID-30 Death Indicator
	if deathDT, ok := formatHL7DateTime(pid.Val(29, 1)); ok {
		pat["deceasedDateTime"] = deathDT
	} else if strings.EqualFold(strings.TrimSpace(pid.Str(30)), "Y") {
		pat["deceasedBoolean"] = true
	}

	if orgID != "" {
		pat["managingOrganization"] = map[string]any{"reference": "Organization/" + orgID}
	}

	// Inline Patient.contact from NK1
	var contacts []any
	for _, nk1 := range nk1s {
		if c := mapNK1ToPatientContact(nk1); c != nil {
			contacts = append(contacts, c)
		}
	}
	if len(contacts) > 0 {
		pat["contact"] = contacts
	}

	return patID, pat
}

func (b *bundleBuilder) mapRelatedPerson(nk1 *Segment, patID string, seq int) (string, map[string]any) {
	if nk1 == nil {
		return "", nil
	}
	var names []any
	for _, rep := range nk1.Field(2).Repetitions {
		if nm := mapXPNToHumanName(rep); nm != nil {
			names = append(names, nm)
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	rpID := deterministicID("rel", patID, strconv.Itoa(seq), nk1.Val(2, 1), nk1.Val(2, 2))
	rp := map[string]any{
		"resourceType": "RelatedPerson",
		"id":           rpID,
		"active":       true,
		"patient":      map[string]any{"reference": "Patient/" + patID},
		"name":         names,
	}
	if relCode := strings.TrimSpace(nk1.Val(3, 1)); relCode != "" {
		rp["relationship"] = []any{
			mapCEField(nk1.Field(3), "http://terminology.hl7.org/CodeSystem/v2-0063"),
		}
	}
	var telecoms []any
	for _, rep := range nk1.Field(5).Repetitions {
		if tel := mapXTNToContactPoint(rep, "home"); tel != nil {
			telecoms = append(telecoms, tel)
		}
	}
	if len(telecoms) > 0 {
		rp["telecom"] = telecoms
	}
	var addrs []any
	for _, rep := range nk1.Field(4).Repetitions {
		if addr := mapXADToAddress(rep); addr != nil {
			addrs = append(addrs, addr)
		}
	}
	if len(addrs) > 0 {
		rp["address"] = addrs
	}
	return rpID, rp
}

func (b *bundleBuilder) mapVisit(pv1 *Segment, evn *Segment, msgCode, trigger, patID, orgID, fallbackKey string) string {
	patientClass := strings.ToUpper(strings.TrimSpace(pv1.Str(2)))
	// PV1-2 == "N" means Not Applicable (often sent in VXU/ORU without an active visit)
	if patientClass == "" || (patientClass == "N" && pv1.Val(19, 1) == "" && pv1.Val(44, 1) == "" && msgCode != "ADT") {
		return ""
	}

	visitNum := strings.TrimSpace(pv1.Val(19, 1))
	visitAuth := normalizeAssigningAuthority(firstNonEmptyStr(pv1.SubFromSeg(19, 4, 2), pv1.SubFromSeg(19, 4, 1)), b.sysPrefix+"/visit")
	admitTime, hasAdmit := formatHL7DateTime(pv1.Val(44, 1))
	dischargeTime, hasDischarge := formatHL7DateTime(pv1.Val(45, 1))
	if !hasAdmit && evn != nil {
		if evnDT, ok := formatHL7DateTime(evn.Val(2, 1)); ok && trigger != "A03" {
			admitTime, hasAdmit = evnDT, true
		}
	}
	if !hasDischarge && trigger == "A03" && evn != nil {
		if evnDT, ok := formatHL7DateTime(evn.Val(2, 1)); ok {
			dischargeTime, hasDischarge = evnDT, true
		}
	}

	var encID string
	if visitNum != "" {
		encID = deterministicID("enc", patID, visitAuth, visitNum)
	} else if hasAdmit {
		encID = deterministicID("enc", patID, admitTime)
	} else {
		encID = deterministicID("enc", patID, fallbackKey)
	}

	actClassCode, actClassDisplay := mapPatientClass(patientClass, trigger)
	status := "in-progress"
	switch trigger {
	case "A03":
		status = "finished"
	case "A05", "A14":
		status = "planned"
	case "A11", "A38":
		status = "cancelled"
	default:
		if hasDischarge {
			status = "finished"
		}
	}

	enc := map[string]any{
		"resourceType": "Encounter",
		"id":           encID,
		"status":       status,
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    actClassCode,
			"display": actClassDisplay,
		},
		"type": []any{
			map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://snomed.info/sct",
						"code":    "185349003",
						"display": "Encounter for check up",
					},
				},
				"text": actClassDisplay,
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}

	if visitNum != "" {
		enc["identifier"] = []any{
			map[string]any{
				"system": visitAuth,
				"value":  visitNum,
				"type": map[string]any{
					"coding": []any{
						map[string]any{
							"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
							"code":   "VN",
						},
					},
				},
			},
		}
	}

	if hasAdmit || hasDischarge {
		period := map[string]any{}
		if hasAdmit {
			period["start"] = admitTime
		}
		if hasDischarge {
			period["end"] = dischargeTime
		}
		enc["period"] = period
	}

	// PV1-3 Assigned Patient Location (PL: PointOfCare^Room^Bed^Facility)
	if poc := strings.TrimSpace(pv1.Val(3, 1)); poc != "" {
		room := strings.TrimSpace(pv1.Val(3, 2))
		bed := strings.TrimSpace(pv1.Val(3, 3))
		fac := strings.TrimSpace(pv1.Val(3, 4))
		locParts := []string{poc}
		if room != "" {
			locParts = append(locParts, "Room "+room)
		}
		if bed != "" {
			locParts = append(locParts, "Bed "+bed)
		}
		locName := strings.Join(locParts, " - ")
		locID := deterministicID("loc", fac, poc, room, bed)
		locRes := map[string]any{
			"resourceType": "Location",
			"id":           locID,
			"status":       "active",
			"name":         locName,
			"mode":         "instance",
		}
		if orgID != "" {
			locRes["managingOrganization"] = map[string]any{"reference": "Organization/" + orgID}
		}
		b.upsert("Location", locID, locRes)
		enc["location"] = []any{
			map[string]any{
				"location": map[string]any{
					"reference": "Location/" + locID,
					"display":   locName,
				},
			},
		}
	}

	// PV1-7 Attending, PV1-8 Referring, PV1-9 Consulting, PV1-17 Admitting Doctor (XCN)
	type docRole struct {
		field int
		code  string
	}
	var participants []any
	for _, dr := range []docRole{{7, "ATND"}, {8, "REF"}, {9, "CON"}, {17, "ADM"}} {
		for _, rep := range pv1.Field(dr.field).Repetitions {
			pracID, pracMap := b.mapXCNPractitioner(rep)
			if pracMap == nil {
				continue
			}
			b.upsert("Practitioner", pracID, pracMap)
			participants = append(participants, map[string]any{
				"type": []any{
					map[string]any{
						"coding": []any{
							map[string]any{
								"system": "http://terminology.hl7.org/CodeSystem/v3-ParticipationType",
								"code":   dr.code,
							},
						},
					},
				},
				"individual": map[string]any{"reference": "Practitioner/" + pracID},
			})
		}
	}
	if len(participants) > 0 {
		enc["participant"] = participants
	}
	if orgID != "" {
		enc["serviceProvider"] = map[string]any{"reference": "Organization/" + orgID}
	}

	b.upsert("Encounter", encID, enc)
	return encID
}

func (b *bundleBuilder) mapSyntheticADTEncounter(evn *Segment, trigger, patID, orgID, fallbackKey string) string {
	encID := deterministicID("enc", patID, fallbackKey)
	status := "in-progress"
	if trigger == "A03" {
		status = "finished"
	}
	actCode, actDisplay := mapPatientClass("", trigger)
	enc := map[string]any{
		"resourceType": "Encounter",
		"id":           encID,
		"status":       status,
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    actCode,
			"display": actDisplay,
		},
		"type": []any{
			map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://snomed.info/sct",
						"code":    "185349003",
						"display": "Encounter for check up",
					},
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	if evn != nil {
		if dt, ok := formatHL7DateTime(evn.Val(2, 1)); ok {
			if trigger == "A03" {
				enc["period"] = map[string]any{"end": dt}
			} else {
				enc["period"] = map[string]any{"start": dt}
			}
		}
	}
	if orgID != "" {
		enc["serviceProvider"] = map[string]any{"reference": "Organization/" + orgID}
	}
	b.upsert("Encounter", encID, enc)
	return encID
}

func (b *bundleBuilder) mapAllergy(al1 *Segment, patID string, seq int) (string, map[string]any) {
	if al1 == nil || al1.Field(3).IsEmpty() {
		return "", nil
	}
	codeCC := mapCEField(al1.Field(3), "http://www.nlm.nih.gov/research/umls/rxnorm")
	codeKey := firstNonEmptyStr(al1.Val(3, 1), al1.Val(3, 2), strconv.Itoa(seq))
	alID := deterministicID("allergy", patID, codeKey)

	al := map[string]any{
		"resourceType": "AllergyIntolerance",
		"id":           alID,
		"clinicalStatus": map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical",
					"code":   "active",
				},
			},
		},
		"verificationStatus": map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification",
					"code":   "confirmed",
				},
			},
		},
		"code":    codeCC,
		"patient": map[string]any{"reference": "Patient/" + patID},
	}

	switch strings.ToUpper(strings.TrimSpace(al1.Val(2, 1))) {
	case "DA":
		al["category"] = []any{"medication"}
	case "FA":
		al["category"] = []any{"food"}
	case "EA", "MA", "PA", "LA":
		al["category"] = []any{"environment"}
	}

	sevCode := strings.ToUpper(strings.TrimSpace(al1.Val(4, 1)))
	var fhirSeverity string
	switch sevCode {
	case "SV":
		al["criticality"] = "high"
		fhirSeverity = "severe"
	case "MO":
		al["criticality"] = "low"
		fhirSeverity = "moderate"
	case "MI":
		al["criticality"] = "low"
		fhirSeverity = "mild"
	}

	var manifestations []any
	for _, rep := range al1.Field(5).Repetitions {
		txt := strings.TrimSpace(rep.Value())
		if txt != "" {
			manifestations = append(manifestations, map[string]any{"text": txt})
		}
	}
	if len(manifestations) > 0 {
		rxn := map[string]any{"manifestation": manifestations}
		if fhirSeverity != "" {
			rxn["severity"] = fhirSeverity
		}
		al["reaction"] = []any{rxn}
	}
	if onset, ok := formatHL7DateTime(al1.Val(6, 1)); ok {
		al["onsetDateTime"] = onset
	}
	return alID, al
}

func (b *bundleBuilder) mapCondition(dg1 *Segment, patID, encID string, seq int) (string, map[string]any) {
	if dg1 == nil {
		return "", nil
	}
	var codeCC map[string]any
	var codeKey string
	if !dg1.Field(3).IsEmpty() {
		codeCC = mapCEField(dg1.Field(3), "http://hl7.org/fhir/sid/icd-10-cm")
		codeKey = firstNonEmptyStr(dg1.Val(3, 1), dg1.Val(3, 2))
	} else if desc := strings.TrimSpace(dg1.Str(4)); desc != "" {
		codeCC = map[string]any{"text": desc}
		codeKey = desc
	} else {
		return "", nil
	}

	cID := deterministicID("cond", patID, encID, codeKey, strconv.Itoa(seq))
	cond := map[string]any{
		"resourceType": "Condition",
		"id":           cID,
		"clinicalStatus": map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/condition-clinical",
					"code":   "active",
				},
			},
		},
		"verificationStatus": map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status",
					"code":   "confirmed",
				},
			},
		},
		"category": []any{
			map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/condition-category",
						"code":    "encounter-diagnosis",
						"display": "Encounter Diagnosis",
					},
				},
			},
		},
		"code":    codeCC,
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	if encID != "" {
		cond["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if onset, ok := formatHL7DateTime(dg1.Val(5, 1)); ok {
		cond["onsetDateTime"] = onset
	}
	return cID, cond
}
