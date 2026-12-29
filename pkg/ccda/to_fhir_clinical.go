package ccda

import (
	"strconv"
	"strings"
)

func mapProblemObservation(obs *Observation, patID, encID, seqKey string) (string, map[string]any) {
	if obs == nil || strings.EqualFold(obs.NegationInd, "true") || len(obs.Values) == 0 {
		return "", nil
	}
	valCD := obs.Values[0]
	if valCD.NullFlavor != "" && valCD.Code == "" && len(valCD.Translations) == 0 {
		return "", nil
	}
	codeCC := mapCDToCodeableConcept(valCD, "http://snomed.info/sct", "")
	if len(codeCC) == 0 {
		return "", nil
	}
	idKey := firstStr(iiListKey(obs.IDs), valCD.Code, seqKey)
	cID := deterministicID("cond", patID, idKey, seqKey)

	clinStatus := "active"
	var abatement string
	var onset string
	if obs.EffectiveTime != nil {
		if obs.EffectiveTime.Low != nil && obs.EffectiveTime.Low.Value != "" {
			if dt, ok := ParseCDATimestamp(obs.EffectiveTime.Low.Value, false); ok {
				onset = dt
			}
		} else if obs.EffectiveTime.Value != "" {
			if dt, ok := ParseCDATimestamp(obs.EffectiveTime.Value, false); ok {
				onset = dt
			}
		}
		if obs.EffectiveTime.High != nil && obs.EffectiveTime.High.Value != "" && obs.EffectiveTime.High.NullFlavor == "" {
			if dt, ok := ParseCDATimestamp(obs.EffectiveTime.High.Value, false); ok {
				abatement = dt
				clinStatus = "resolved"
			}
		}
	}
	for _, er := range obs.EntryRelationships {
		if er.Observation != nil && er.Observation.Code.Code == "33999-4" && len(er.Observation.Values) > 0 {
			switch er.Observation.Values[0].Code {
			case "413322009":
				clinStatus = "resolved"
			case "73425007":
				clinStatus = "inactive"
			case "55561003":
				clinStatus = "active"
			}
		}
	}

	cond := map[string]any{
		"resourceType": "Condition",
		"id":           cID,
		"clinicalStatus": map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": clinStatus},
			},
		},
		"verificationStatus": map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"},
			},
		},
		"category": []any{
			map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/condition-category",
						"code":    "problem-list-item",
						"display": "Problem List Item",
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
	if onset != "" {
		cond["onsetDateTime"] = onset
	}
	if abatement != "" {
		cond["abatementDateTime"] = abatement
	}
	return cID, cond
}

func mapAllergyObservation(obs *Observation, patID, seqKey string) (string, map[string]any) {
	if obs == nil || strings.EqualFold(obs.NegationInd, "true") {
		return "", nil
	}
	// Substance lives in participant[@typeCode='CSM']/participantRole/playingEntity/code
	var subCD *CD
	for _, p := range obs.Participants {
		if (p.TypeCode == "CSM" || p.TypeCode == "") && p.ParticipantRole != nil && p.ParticipantRole.PlayingEntity != nil && p.ParticipantRole.PlayingEntity.Code != nil {
			subCD = p.ParticipantRole.PlayingEntity.Code
			break
		}
	}
	if subCD == nil || (subCD.Code == "" && subCD.DisplayName == "" && subCD.NullFlavor != "") {
		return "", nil
	}
	codeCC := mapCDToCodeableConcept(*subCD, "http://www.nlm.nih.gov/research/umls/rxnorm", "")
	if len(codeCC) == 0 {
		return "", nil
	}

	idKey := firstStr(iiListKey(obs.IDs), subCD.Code, seqKey)
	alID := deterministicID("allergy", patID, idKey, seqKey)

	clinStatus := "active"
	if obs.EffectiveTime != nil && obs.EffectiveTime.High != nil && obs.EffectiveTime.High.Value != "" {
		clinStatus = "resolved"
	}
	for _, er := range obs.EntryRelationships {
		if er.Observation != nil && er.Observation.Code.Code == "33999-4" && len(er.Observation.Values) > 0 {
			switch er.Observation.Values[0].Code {
			case "413322009":
				clinStatus = "resolved"
			case "73425007":
				clinStatus = "inactive"
			case "55561003":
				clinStatus = "active"
			}
		}
	}

	al := map[string]any{
		"resourceType": "AllergyIntolerance",
		"id":           alID,
		"clinicalStatus": map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": clinStatus},
			},
		},
		"verificationStatus": map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"},
			},
		},
		"code":    codeCC,
		"patient": map[string]any{"reference": "Patient/" + patID},
	}

	// Category / intolerance type from observation.value
	if len(obs.Values) > 0 {
		switch obs.Values[0].Code {
		case "416098002", "419511003":
			al["category"] = []any{"medication"}
		case "414285001", "418471000":
			al["category"] = []any{"food"}
		case "419199007", "426232007":
			al["category"] = []any{"environment"}
		}
	}

	if obs.EffectiveTime != nil {
		rawOnset := obs.EffectiveTime.Value
		if rawOnset == "" && obs.EffectiveTime.Low != nil {
			rawOnset = obs.EffectiveTime.Low.Value
		}
		if dt, ok := ParseCDATimestamp(rawOnset, false); ok {
			al["onsetDateTime"] = dt
		}
	}

	// Nested Reaction Observations (template 2.16.840.1.113883.10.20.22.4.9) & Criticality (4.145)
	var reactions []any
	for _, er := range obs.EntryRelationships {
		if er.Observation == nil {
			continue
		}
		if hasTemplate(er.Observation.TemplateIDs, "2.16.840.1.113883.10.20.22.4.145") && len(er.Observation.Values) > 0 {
			switch er.Observation.Values[0].Code {
			case "CRITH":
				al["criticality"] = "high"
			case "CRITL":
				al["criticality"] = "low"
			}
			continue
		}
		if er.TypeCode == "MFST" || hasTemplate(er.Observation.TemplateIDs, "2.16.840.1.113883.10.20.22.4.9") {
			if len(er.Observation.Values) > 0 {
				rxn := map[string]any{
					"manifestation": []any{mapCDToCodeableConcept(er.Observation.Values[0], "http://snomed.info/sct", "")},
				}
				for _, subER := range er.Observation.EntryRelationships {
					if subER.Observation != nil && hasTemplate(subER.Observation.TemplateIDs, "2.16.840.1.113883.10.20.22.4.8") && len(subER.Observation.Values) > 0 {
						switch subER.Observation.Values[0].Code {
						case "24484000":
							rxn["severity"] = "severe"
							al["criticality"] = "high"
						case "6736007":
							rxn["severity"] = "moderate"
						case "255604002":
							rxn["severity"] = "mild"
						}
					}
				}
				reactions = append(reactions, rxn)
			}
		}
	}
	if len(reactions) > 0 {
		al["reaction"] = reactions
	}
	return alID, al
}

func mapMedicationActivity(sa *SubstanceAdministration, patID, encID, authorRef, docInstant, seqKey string) (string, map[string]any) {
	if sa == nil || sa.Consumable == nil || sa.Consumable.ManufacturedProduct == nil || sa.Consumable.ManufacturedProduct.ManufacturedMaterial == nil {
		return "", nil
	}
	mat := sa.Consumable.ManufacturedProduct.ManufacturedMaterial
	if mat.Code.NullFlavor != "" && mat.Code.Code == "" && len(mat.Code.Translations) == 0 {
		return "", nil
	}
	medCC := mapCDToCodeableConcept(mat.Code, "http://www.nlm.nih.gov/research/umls/rxnorm", mat.Name)
	if len(medCC) == 0 {
		return "", nil
	}

	idKey := firstStr(iiListKey(sa.IDs), mat.Code.Code, seqKey)
	mrID := deterministicID("medreq", patID, idKey, seqKey)

	status := "active"
	if sa.StatusCode != nil {
		switch strings.ToLower(strings.TrimSpace(sa.StatusCode.Code)) {
		case "completed":
			status = "completed"
		case "aborted", "cancelled":
			status = "cancelled"
		case "suspended", "held":
			status = "on-hold"
		}
	}
	doNotPerform := false
	if strings.EqualFold(sa.NegationInd, "true") {
		status = "cancelled"
		doNotPerform = true
	}

	authoredOn := docInstant
	var period map[string]any
	for _, ts := range sa.EffectiveTimes {
		if ts.Low != nil || ts.High != nil || ts.Value != "" {
			if p := mapTSToPeriod(&ts); p != nil && period == nil {
				period = p
				if startStr, _ := p["start"].(string); startStr != "" {
					authoredOn = startStr
				}
			}
		}
	}

	mr := map[string]any{
		"resourceType":              "MedicationRequest",
		"id":                        mrID,
		"status":                    status,
		"intent":                    "plan",
		"medicationCodeableConcept": medCC,
		"subject":                   map[string]any{"reference": "Patient/" + patID},
		"authoredOn":                authoredOn,
	}
	if doNotPerform {
		mr["doNotPerform"] = true
	}
	if encID != "" {
		mr["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if authorRef != "" && strings.HasPrefix(authorRef, "Practitioner/") {
		mr["requester"] = map[string]any{"reference": authorRef}
	}

	dosage := map[string]any{}
	if sa.Text != nil && strings.TrimSpace(sa.Text.PlainText) != "" {
		dosage["text"] = strings.TrimSpace(sa.Text.PlainText)
	}
	if sa.RouteCode != nil && sa.RouteCode.Code != "" {
		dosage["route"] = mapCDToCodeableConcept(*sa.RouteCode, "http://terminology.hl7.org/CodeSystem/v3-RouteOfAdministration", "")
	}
	if sa.DoseQuantity != nil && sa.DoseQuantity.Value != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(sa.DoseQuantity.Value), 64); err == nil {
			dq := map[string]any{"value": f}
			if sa.DoseQuantity.Unit != "" {
				dq["unit"] = sa.DoseQuantity.Unit
				dq["system"] = "http://unitsofmeasure.org"
				dq["code"] = sa.DoseQuantity.Unit
			}
			dosage["doseAndRate"] = []any{map[string]any{"doseQuantity": dq}}
		}
	}
	if period != nil {
		dosage["timing"] = map[string]any{
			"repeat": map[string]any{"boundsPeriod": period},
		}
	}
	if len(dosage) > 0 {
		mr["dosageInstruction"] = []any{dosage}
	}
	return mrID, mr
}

func mapImmunizationActivity(sa *SubstanceAdministration, patID, encID, docInstant, seqKey string) (string, map[string]any, string, map[string]any) {
	if sa == nil || sa.Consumable == nil || sa.Consumable.ManufacturedProduct == nil || sa.Consumable.ManufacturedProduct.ManufacturedMaterial == nil {
		return "", nil, "", nil
	}
	mat := sa.Consumable.ManufacturedProduct.ManufacturedMaterial
	if mat.Code.NullFlavor != "" && mat.Code.Code == "" && len(mat.Code.Translations) == 0 {
		return "", nil, "", nil
	}
	vacCC := mapCDToCodeableConcept(mat.Code, "http://hl7.org/fhir/sid/cvx", mat.Name)
	if len(vacCC) == 0 {
		return "", nil, "", nil
	}

	idKey := firstStr(iiListKey(sa.IDs), mat.Code.Code, seqKey)
	immID := deterministicID("imm", patID, idKey, seqKey)

	status := "completed"
	if strings.EqualFold(sa.NegationInd, "true") {
		status = "not-done"
	}

	occ := docInstant[:10]
	for _, ts := range sa.EffectiveTimes {
		if dt, ok := ParseCDATimestamp(ts.Value, false); ok {
			occ = dt
			break
		}
		if ts.Low != nil {
			if dt, ok := ParseCDATimestamp(ts.Low.Value, false); ok {
				occ = dt
				break
			}
		}
	}

	imm := map[string]any{
		"resourceType":       "Immunization",
		"id":                 immID,
		"status":             status,
		"vaccineCode":        vacCC,
		"patient":            map[string]any{"reference": "Patient/" + patID},
		"occurrenceDateTime": occ,
		"primarySource":      true,
	}
	if encID != "" {
		imm["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if strings.TrimSpace(mat.LotNumberText) != "" {
		imm["lotNumber"] = strings.TrimSpace(mat.LotNumberText)
	}
	if sa.RouteCode != nil && sa.RouteCode.Code != "" {
		imm["route"] = mapCDToCodeableConcept(*sa.RouteCode, "http://terminology.hl7.org/CodeSystem/v3-RouteOfAdministration", "")
	}
	if sa.DoseQuantity != nil && sa.DoseQuantity.Value != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(sa.DoseQuantity.Value), 64); err == nil {
			dq := map[string]any{"value": f}
			if sa.DoseQuantity.Unit != "" {
				dq["unit"] = sa.DoseQuantity.Unit
				dq["system"] = "http://unitsofmeasure.org"
				dq["code"] = sa.DoseQuantity.Unit
			}
			imm["doseQuantity"] = dq
		}
	}

	var mfgID string
	var mfgMap map[string]any
	if sa.Consumable.ManufacturedProduct.ManufacturerOrganization != nil {
		mfgID, mfgMap = mapOrganization(sa.Consumable.ManufacturedProduct.ManufacturerOrganization, "org-mfg")
		if mfgMap != nil {
			imm["manufacturer"] = map[string]any{
				"reference": "Organization/" + mfgID,
				"display":   mfgMap["name"],
			}
		}
	}

	return immID, imm, mfgID, mfgMap
}
