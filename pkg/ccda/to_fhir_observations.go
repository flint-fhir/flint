package ccda

import (
	"fmt"
	"strconv"
	"strings"
)

func mapResultOrganizer(org *Organizer, patID, encID string, obsRefs []any, obsEff, docInstant, seqKey string) (string, map[string]any) {
	var codeCC map[string]any
	var codeKey string
	if org.Code != nil {
		codeCC = mapCDToCodeableConcept(*org.Code, "http://loinc.org", "Laboratory panel")
		codeKey = org.Code.Code
	}
	if len(codeCC) == 0 {
		codeCC = map[string]any{
			"coding": []any{map[string]any{"system": "http://loinc.org", "code": "11502-2", "display": "Laboratory report"}},
		}
	}
	idKey := firstStr(iiListKey(org.IDs), codeKey, seqKey)
	drID := deterministicID("dr", patID, idKey, seqKey)

	effDT := obsEff
	if org.EffectiveTime != nil {
		if dt, ok := ParseCDATimestamp(firstStr(org.EffectiveTime.Value, lowVal(org.EffectiveTime)), false); ok {
			effDT = dt
		}
	}
	dr := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           drID,
		"status":       "final",
		"category": []any{
			map[string]any{
				"coding": []any{
					map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB", "display": "Laboratory"},
				},
			},
		},
		"code":    codeCC,
		"subject": map[string]any{"reference": "Patient/" + patID},
		"issued":  docInstant,
	}
	if effDT != "" {
		dr["effectiveDateTime"] = effDT
	}
	if encID != "" {
		dr["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if len(obsRefs) > 0 {
		dr["result"] = obsRefs
	}
	return drID, dr
}

func mapObservation(obs *Observation, patID, encID, categoryCode, seqKey string) (string, map[string]any) {
	if obs == nil || (obs.Code.Code == "" && obs.Code.DisplayName == "" && obs.Code.NullFlavor != "") {
		return "", nil
	}
	codeCC := mapCDToCodeableConcept(obs.Code, "http://loinc.org", "Observation")
	idKey := firstStr(iiListKey(obs.IDs), obs.Code.Code, seqKey)
	obsID := deterministicID("obs", patID, categoryCode, idKey, seqKey)

	status := "final"
	if obs.StatusCode != nil {
		switch strings.ToLower(strings.TrimSpace(obs.StatusCode.Code)) {
		case "active", "preliminary":
			status = "preliminary"
		case "aborted", "cancelled":
			status = "cancelled"
		}
	}
	out := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"status":       status,
		"category":     buildObsCategories(categoryCode, obs.Code.Code),
		"code":         codeCC,
		"subject":      map[string]any{"reference": "Patient/" + patID},
	}
	if encID != "" {
		out["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if obs.EffectiveTime != nil {
		rawEff := firstStr(obs.EffectiveTime.Value, lowVal(obs.EffectiveTime))
		if dt, ok := ParseCDATimestamp(rawEff, false); ok {
			out["effectiveDateTime"] = dt
		}
	}

	if len(obs.Values) > 0 {
		v := obs.Values[0]
		if v.NullFlavor != "" && v.Value == "" && v.Code == "" {
			out["dataAbsentReason"] = map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/data-absent-reason",
						"code":   NullFlavorToDataAbsentReason(v.NullFlavor),
					},
				},
			}
		} else {
			applyObsCDAValue(out, v)
		}
	}

	var interps []any
	for _, ic := range obs.InterpretationCode {
		if ic.Code != "" {
			interps = append(interps, mapCDToCodeableConcept(ic, "http://terminology.hl7.org/CodeSystem/v3-ObservationInterpretation", ""))
		}
	}
	if len(interps) > 0 {
		out["interpretation"] = interps
	}

	var refRanges []any
	for _, rr := range obs.ReferenceRanges {
		if rr.ObservationRange == nil {
			continue
		}
		rrMap := map[string]any{}
		if rr.ObservationRange.Text != nil && strings.TrimSpace(rr.ObservationRange.Text.PlainText) != "" {
			rrMap["text"] = strings.TrimSpace(rr.ObservationRange.Text.PlainText)
		}
		if val := rr.ObservationRange.Value; val != nil {
			if val.Low != nil && val.Low.Value != "" {
				if f, err := strconv.ParseFloat(val.Low.Value, 64); err == nil {
					lq := map[string]any{"value": f}
					if val.Low.Unit != "" {
						lq["unit"] = val.Low.Unit
						lq["system"] = "http://unitsofmeasure.org"
						lq["code"] = val.Low.Unit
					}
					rrMap["low"] = lq
				}
			}
			if val.High != nil && val.High.Value != "" {
				if f, err := strconv.ParseFloat(val.High.Value, 64); err == nil {
					hq := map[string]any{"value": f}
					if val.High.Unit != "" {
						hq["unit"] = val.High.Unit
						hq["system"] = "http://unitsofmeasure.org"
						hq["code"] = val.High.Unit
					}
					rrMap["high"] = hq
				}
			}
		}
		if len(rrMap) > 0 {
			refRanges = append(refRanges, rrMap)
		}
	}
	if len(refRanges) > 0 {
		out["referenceRange"] = refRanges
	}
	return obsID, out
}

func applyObsCDAValue(out map[string]any, v CD) {
	xsi := strings.ToUpper(strings.TrimSpace(v.XSIType))
	switch {
	case xsi == "PQ" || (xsi == "" && v.Value != ""):
		if f, err := strconv.ParseFloat(strings.TrimSpace(v.Value), 64); err == nil {
			q := map[string]any{"value": f}
			if v.Unit != "" && v.Unit != "1" {
				q["unit"] = v.Unit
				q["system"] = "http://unitsofmeasure.org"
				q["code"] = v.Unit
			} else if v.Unit == "1" {
				q["system"] = "http://unitsofmeasure.org"
				q["code"] = "1"
			}
			out["valueQuantity"] = q
			return
		}
	case xsi == "INT":
		if n, err := strconv.Atoi(strings.TrimSpace(v.Value)); err == nil {
			out["valueInteger"] = n
			return
		}
	case xsi == "BL":
		if strings.EqualFold(v.Value, "true") {
			out["valueBoolean"] = true
			return
		}
		if strings.EqualFold(v.Value, "false") {
			out["valueBoolean"] = false
			return
		}
	case xsi == "CD" || xsi == "CE" || xsi == "CV" || v.Code != "":
		cc := mapCDToCodeableConcept(v, "http://snomed.info/sct", "")
		if len(cc) > 0 {
			out["valueCodeableConcept"] = cc
			return
		}
	}
	txt := firstStr(strings.TrimSpace(v.CharText), strings.TrimSpace(v.DisplayName), strings.TrimSpace(v.Value))
	if txt != "" {
		out["valueString"] = txt
	}
}

func mapProcedureAct(proc *Procedure, patID, encID, seqKey string) (string, map[string]any) {
	if proc == nil {
		return "", nil
	}
	codeCC := mapCDToCodeableConcept(proc.Code, "http://snomed.info/sct", "")
	if len(codeCC) == 0 {
		return "", nil
	}
	idKey := firstStr(iiListKey(proc.IDs), proc.Code.Code, seqKey)
	pID := deterministicID("proc", patID, idKey, seqKey)

	status := "completed"
	if proc.StatusCode != nil {
		switch strings.ToLower(strings.TrimSpace(proc.StatusCode.Code)) {
		case "active":
			status = "in-progress"
		case "aborted", "cancelled":
			status = "stopped"
		}
	}
	if strings.EqualFold(proc.NegationInd, "true") {
		status = "not-done"
	}
	out := map[string]any{
		"resourceType": "Procedure",
		"id":           pID,
		"status":       status,
		"code":         codeCC,
		"subject":      map[string]any{"reference": "Patient/" + patID},
	}
	if encID != "" {
		out["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if proc.EffectiveTime != nil {
		if dt, ok := ParseCDATimestamp(proc.EffectiveTime.Value, false); ok {
			out["performedDateTime"] = dt
		} else if p := mapTSToPeriod(proc.EffectiveTime); p != nil {
			out["performedPeriod"] = p
		}
	}
	var sites []any
	for _, ts := range proc.TargetSiteCodes {
		if sc := mapCDToCodeableConcept(ts, "http://snomed.info/sct", ""); len(sc) > 0 {
			sites = append(sites, sc)
		}
	}
	if len(sites) > 0 {
		out["bodySite"] = sites
	}
	return pID, out
}

func mapGenericActAsProcedure(act *Act, patID, encID, seqKey string) (string, map[string]any) {
	if act == nil || act.Code.Code == "" {
		return "", nil
	}
	status := "completed"
	if act.StatusCode != nil {
		switch strings.ToLower(strings.TrimSpace(act.StatusCode.Code)) {
		case "active":
			status = "in-progress"
		case "aborted", "cancelled":
			status = "stopped"
		}
	}
	if strings.EqualFold(act.NegationInd, "true") {
		status = "not-done"
	}
	pID := deterministicID("proc", patID, firstStr(iiListKey(act.IDs), act.Code.Code, seqKey), seqKey)
	out := map[string]any{
		"resourceType": "Procedure",
		"id":           pID,
		"status":       status,
		"code":         mapCDToCodeableConcept(act.Code, "http://snomed.info/sct", ""),
		"subject":      map[string]any{"reference": "Patient/" + patID},
	}
	if encID != "" {
		out["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if act.EffectiveTime != nil {
		if dt, ok := ParseCDATimestamp(firstStr(act.EffectiveTime.Value, lowVal(act.EffectiveTime)), false); ok {
			out["performedDateTime"] = dt
		}
	}
	return pID, out
}

func mapEncounterActivity(ea *EncounterAct, patID, orgID, seqKey string) (string, map[string]any) {
	if ea == nil {
		return "", nil
	}
	var codeKey string
	if ea.Code != nil {
		codeKey = ea.Code.Code
	}
	idKey := firstStr(iiListKey(ea.IDs), codeKey, seqKey)
	eID := deterministicID("enc", patID, idKey, seqKey)

	enc := map[string]any{
		"resourceType": "Encounter",
		"id":           eID,
		"status":       "finished",
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    "AMB",
			"display": "ambulatory",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	if ea.Code != nil && (ea.Code.Code != "" || ea.Code.DisplayName != "") {
		enc["type"] = []any{mapCDToCodeableConcept(*ea.Code, "http://www.ama-assn.org/go/cpt", "")}
	}
	if p := mapTSToPeriod(ea.EffectiveTime); p != nil {
		enc["period"] = p
	}
	if orgID != "" {
		enc["serviceProvider"] = map[string]any{"reference": "Organization/" + orgID}
	}
	return eID, enc
}

func buildObsCategories(categoryCode, loincCode string) []any {
	cats := []any{
		map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": categoryCode},
			},
		},
	}
	if categoryCode != "vital-signs" && vitalSignLOINCs[strings.TrimSpace(loincCode)] {
		cats = append(cats, map[string]any{
			"coding": []any{
				map[string]any{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"},
			},
		})
	}
	return cats
}

func obsCodingCode(obsMap map[string]any) string {
	cc, _ := obsMap["code"].(map[string]any)
	codings, _ := cc["coding"].([]any)
	if len(codings) == 0 {
		return ""
	}
	c0, _ := codings[0].(map[string]any)
	s, _ := c0["code"].(string)
	return strings.TrimSpace(s)
}

func toBPComponent(obsMap map[string]any) map[string]any {
	comp := map[string]any{"code": obsMap["code"]}
	if vq, ok := obsMap["valueQuantity"]; ok {
		comp["valueQuantity"] = vq
	} else if dar, ok := obsMap["dataAbsentReason"]; ok {
		comp["dataAbsentReason"] = dar
	}
	return comp
}

func (b *fhirBuilder) mapVitalOrganizerComponents(org *Organizer, patID, encID, orgEff, seqKey string) []any {
	type mappedObs struct {
		id   string
		code string
		eff  string
		data map[string]any
	}
	var items []mappedObs
	for cIdx, comp := range org.Components {
		if comp.Observation == nil || comp.Observation.NullFlavor != "" {
			continue
		}
		oID, oMap := mapObservation(comp.Observation, patID, encID, "vital-signs", seqKey+fmt.Sprintf("-v%d", cIdx+1))
		if oMap == nil {
			continue
		}
		if _, hasEff := oMap["effectiveDateTime"]; !hasEff && orgEff != "" {
			oMap["effectiveDateTime"] = orgEff
		}
		eff, _ := oMap["effectiveDateTime"].(string)
		items = append(items, mappedObs{
			id:   oID,
			code: obsCodingCode(oMap),
			eff:  eff,
			data: oMap,
		})
	}

	used := make([]bool, len(items))
	var refs []any
	bpCount := 0
	for i := range items {
		if used[i] || items[i].code != "8480-6" {
			continue
		}
		diaIdx := -1
		for j := range items {
			if !used[j] && items[j].code == "8462-4" && (items[j].eff == items[i].eff || items[j].eff == "" || items[i].eff == "") {
				diaIdx = j
				break
			}
		}
		if diaIdx < 0 {
			continue
		}
		used[i] = true
		used[diaIdx] = true
		comps := []any{toBPComponent(items[i].data), toBPComponent(items[diaIdx].data)}
		for k := range items {
			if !used[k] && items[k].code == "8478-0" && (items[k].eff == items[i].eff || items[k].eff == "" || items[i].eff == "") {
				used[k] = true
				comps = append(comps, toBPComponent(items[k].data))
				break
			}
		}
		bpCount++
		bpID := deterministicID("obs", patID, "vital-signs", "bp", seqKey, strconv.Itoa(bpCount))
		bp := map[string]any{
			"resourceType": "Observation",
			"id":           bpID,
			"status":       "final",
			"category": []any{
				map[string]any{
					"coding": []any{
						map[string]any{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"},
					},
				},
			},
			"code": map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://loinc.org",
						"code":    "85354-9",
						"display": "Blood pressure panel with all children optional",
					},
				},
				"text": "Blood pressure panel with all children optional",
			},
			"subject":   map[string]any{"reference": "Patient/" + patID},
			"component": comps,
		}
		if encID != "" {
			bp["encounter"] = map[string]any{"reference": "Encounter/" + encID}
		}
		if items[i].eff != "" {
			bp["effectiveDateTime"] = items[i].eff
		} else if items[diaIdx].eff != "" {
			bp["effectiveDateTime"] = items[diaIdx].eff
		}
		b.upsert("Observation", bpID, bp)
		refs = append(refs, map[string]any{"reference": "Observation/" + bpID})
	}

	for i, it := range items {
		if used[i] {
			continue
		}
		b.upsert("Observation", it.id, it.data)
		refs = append(refs, map[string]any{"reference": "Observation/" + it.id})
	}
	return refs
}
