package hl7v2

import (
	"strconv"
	"strings"
)

func (b *bundleBuilder) mapORUGroups(msg *Message, patID, encID, msgKey, msgInstant string) {
	type obrGroup struct {
		orc     *Segment
		obr     *Segment
		obrNTEs []*Segment
		obxList []obxBundleItem
		spmList []*Segment
	}
	var groups []*obrGroup
	var cur *obrGroup

	for _, seg := range msg.Segments {
		switch seg.Name {
		case "ORC":
			if cur != nil && cur.obr != nil {
				groups = append(groups, cur)
				cur = nil
			}
			if cur == nil {
				cur = &obrGroup{}
			}
			cur.orc = seg
		case "OBR":
			if cur != nil && cur.obr != nil {
				groups = append(groups, cur)
				cur = nil
			}
			if cur == nil {
				cur = &obrGroup{}
			}
			cur.obr = seg
		case "OBX":
			if cur == nil {
				cur = &obrGroup{}
			}
			cur.obxList = append(cur.obxList, obxBundleItem{obx: seg})
		case "NTE":
			if cur != nil {
				if len(cur.obxList) > 0 {
					last := &cur.obxList[len(cur.obxList)-1]
					last.ntes = append(last.ntes, seg)
				} else {
					cur.obrNTEs = append(cur.obrNTEs, seg)
				}
			}
		case "SPM":
			if cur == nil {
				cur = &obrGroup{}
			}
			cur.spmList = append(cur.spmList, seg)
		}
	}
	if cur != nil {
		groups = append(groups, cur)
	}

	for gIdx, g := range groups {
		orderKey := extractOrderKey(g.orc, g.obr, msgKey, gIdx+1)
		var pracRef string
		if g.obr != nil && !g.obr.Field(16).IsEmpty() {
			if pID, pMap := b.mapXCNPractitioner(g.obr.Field(16).Repetitions[0]); pMap != nil {
				b.upsert("Practitioner", pID, pMap)
				pracRef = "Practitioner/" + pID
			}
		} else if g.orc != nil && !g.orc.Field(12).IsEmpty() {
			if pID, pMap := b.mapXCNPractitioner(g.orc.Field(12).Repetitions[0]); pMap != nil {
				b.upsert("Practitioner", pID, pMap)
				pracRef = "Practitioner/" + pID
			}
		}

		var srID string
		if g.obr != nil && (g.obr.Val(2, 1) != "" || g.obr.Val(3, 1) != "" || (g.orc != nil && (g.orc.Val(2, 1) != "" || g.orc.Val(3, 1) != ""))) {
			srID = deterministicID("sr", patID, orderKey)
			sr := map[string]any{
				"resourceType": "ServiceRequest",
				"id":           srID,
				"status":       "completed",
				"intent":       "order",
				"code":         mapCEFieldWithDefault(g.obr.Field(4), "http://loinc.org", "Laboratory panel"),
				"subject":      map[string]any{"reference": "Patient/" + patID},
				"identifier":   buildOrderIdentifiers(g.orc, g.obr, b.sysPrefix),
			}
			if encID != "" {
				sr["encounter"] = map[string]any{"reference": "Encounter/" + encID}
			}
			if pracRef != "" {
				sr["requester"] = map[string]any{"reference": pracRef}
			}
			b.upsert("ServiceRequest", srID, sr)
		}

		// Specimen(s) from SPM segments or OBR-15
		var specRefs []any
		for sIdx, spm := range g.spmList {
			spID := deterministicID("spec", patID, orderKey, spm.Val(2, 1), strconv.Itoa(sIdx+1))
			sp := map[string]any{
				"resourceType": "Specimen",
				"id":           spID,
				"status":       "available",
				"subject":      map[string]any{"reference": "Patient/" + patID},
			}
			if !spm.Field(4).IsEmpty() {
				sp["type"] = mapCEField(spm.Field(4), "http://snomed.info/sct")
			}
			if spm.Val(2, 1) != "" {
				sp["identifier"] = []any{
					map[string]any{
						"system": b.sysPrefix + "/specimen",
						"value":  spm.Val(2, 1),
					},
				}
			}
			if recDT, ok := formatHL7DateTime(spm.Val(18, 1)); ok {
				sp["receivedTime"] = recDT
			}
			if collDT, ok := formatHL7DateTime(spm.Val(17, 1)); ok {
				sp["collection"] = map[string]any{"collectedDateTime": collDT}
			}
			b.upsert("Specimen", spID, sp)
			specRefs = append(specRefs, map[string]any{"reference": "Specimen/" + spID})
		}

		var obrEffDT string
		if g.obr != nil {
			if dt, ok := formatHL7DateTime(g.obr.Val(7, 1)); ok {
				obrEffDT = dt
			}
		}

		var obsRefs []any
		for oIdx, item := range g.obxList {
			obsID, obsMap := b.mapObservation(item.obx, item.ntes, patID, encID, pracRef, orderKey, oIdx+1, obrEffDT, "laboratory")
			if obsMap != nil {
				b.upsert("Observation", obsID, obsMap)
				obsRefs = append(obsRefs, map[string]any{"reference": "Observation/" + obsID})
			}
		}

		if g.obr != nil || len(obsRefs) > 0 {
			drID := deterministicID("dr", patID, orderKey)
			drStatus := "final"
			var drCode map[string]any
			if g.obr != nil {
				drStatus = mapOBRStatus(g.obr.Str(25))
				drCode = mapCEFieldWithDefault(g.obr.Field(4), "http://loinc.org", "Diagnostic report")
			} else {
				drCode = map[string]any{
					"coding": []any{
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "11502-2",
							"display": "Laboratory report",
						},
					},
				}
			}
			issued := msgInstant
			if g.obr != nil {
				if obrIssued, ok := formatHL7Instant(g.obr.Val(22, 1)); ok {
					issued = obrIssued
				}
			}
			dr := map[string]any{
				"resourceType": "DiagnosticReport",
				"id":           drID,
				"status":       drStatus,
				"category": []any{
					map[string]any{
						"coding": []any{
							map[string]any{
								"system":  "http://terminology.hl7.org/CodeSystem/v2-0074",
								"code":    "LAB",
								"display": "Laboratory",
							},
						},
					},
				},
				"code":    drCode,
				"subject": map[string]any{"reference": "Patient/" + patID},
				"issued":  issued,
			}
			if encID != "" {
				dr["encounter"] = map[string]any{"reference": "Encounter/" + encID}
			}
			if obrEffDT != "" {
				dr["effectiveDateTime"] = obrEffDT
			}
			if pracRef != "" {
				dr["performer"] = []any{map[string]any{"reference": pracRef}}
			}
			if srID != "" {
				dr["basedOn"] = []any{map[string]any{"reference": "ServiceRequest/" + srID}}
			}
			if len(specRefs) > 0 {
				dr["specimen"] = specRefs
			}
			if len(obsRefs) > 0 {
				dr["result"] = obsRefs
			}
			if notes := joinNTEText(g.obrNTEs); notes != "" {
				dr["conclusion"] = notes
			}
			if g.obr != nil {
				if ids := buildOrderIdentifiers(g.orc, g.obr, b.sysPrefix); len(ids) > 0 {
					dr["identifier"] = ids
				}
			}
			b.upsert("DiagnosticReport", drID, dr)
		}
	}
}

type obxBundleItem struct {
	obx  *Segment
	ntes []*Segment
}

func (b *bundleBuilder) mapObservation(
	obx *Segment,
	ntes []*Segment,
	patID, encID, pracRef, groupKey string,
	seq int,
	fallbackEffectiveDT string,
	categoryCode string,
) (string, map[string]any) {
	if obx == nil || obx.Field(3).IsEmpty() {
		return "", nil
	}
	subID := strings.TrimSpace(obx.Str(4))
	setID := firstNonEmptyStr(strings.TrimSpace(obx.Str(1)), strconv.Itoa(seq))
	codeKey := firstNonEmptyStr(obx.Val(3, 1), obx.Val(3, 2))
	obsID := deterministicID("obs", patID, groupKey, setID, subID, codeKey)

	status := mapOBXStatus(obx.Str(11))
	obs := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"status":       status,
		"category": []any{
			map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/observation-category",
						"code":   categoryCode,
					},
				},
			},
		},
		"code":    mapCEFieldWithDefault(obx.Field(3), "http://loinc.org", "Observation"),
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	if encID != "" {
		obs["encounter"] = map[string]any{"reference": "Encounter/" + encID}
	}
	if pracRef != "" {
		obs["performer"] = []any{map[string]any{"reference": pracRef}}
	}
	if effDT, ok := formatHL7DateTime(obx.Val(14, 1)); ok {
		obs["effectiveDateTime"] = effDT
	} else if fallbackEffectiveDT != "" {
		obs["effectiveDateTime"] = fallbackEffectiveDT
	}

	valType := strings.ToUpper(strings.TrimSpace(obx.Str(2)))
	applyOBXValue(obs, valType, obx)

	// OBX-7 Reference Range
	if refRange := strings.TrimSpace(obx.Str(7)); refRange != "" {
		obs["referenceRange"] = []any{parseReferenceRange(refRange, obx.Field(6))}
	}

	// OBX-8 Abnormal Flags
	var interps []any
	for _, rep := range obx.Field(8).Repetitions {
		flag := strings.ToUpper(strings.TrimSpace(rep.Value()))
		if flag == "" {
			continue
		}
		interps = append(interps, map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/v3-ObservationInterpretation",
					"code":   flag,
				},
			},
		})
	}
	if len(interps) > 0 {
		obs["interpretation"] = interps
	}

	// Child NTE comments
	var noteArr []any
	for _, nte := range ntes {
		if txt := extractSingleNTE(nte); txt != "" {
			noteArr = append(noteArr, map[string]any{"text": txt})
		}
	}
	if len(noteArr) > 0 {
		obs["note"] = noteArr
	}

	return obsID, obs
}

func applyOBXValue(obs map[string]any, valType string, obx *Segment) {
	if obx.Field(5).IsEmpty() {
		return
	}
	unitCode := strings.TrimSpace(obx.Val(6, 1))
	unitText := firstNonEmptyStr(strings.TrimSpace(obx.Val(6, 2)), unitCode)

	switch valType {
	case "NM":
		rawNum := strings.TrimSpace(obx.Val(5, 1))
		comp, numClean := splitLeadingComparator(rawNum)
		if f, err := strconv.ParseFloat(numClean, 64); err == nil {
			q := map[string]any{"value": f}
			if comp != "" {
				q["comparator"] = comp
			}
			applyUCUMUnits(q, unitCode, unitText)
			obs["valueQuantity"] = q
		} else if rawNum != "" {
			obs["valueString"] = rawNum
		}
	case "SN":
		// Structured Numeric: <comparator> ^ <num1> ^ <separator/suffix> ^ <num2>
		c1 := strings.TrimSpace(obx.Val(5, 1))
		n1Str := strings.TrimSpace(obx.Val(5, 2))
		sep := strings.TrimSpace(obx.Val(5, 3))
		n2Str := strings.TrimSpace(obx.Val(5, 4))
		n1, err1 := strconv.ParseFloat(n1Str, 64)
		n2, err2 := strconv.ParseFloat(n2Str, 64)
		switch {
		case sep == "-" && err1 == nil && err2 == nil:
			lowQ := map[string]any{"value": n1}
			highQ := map[string]any{"value": n2}
			applyUCUMUnits(lowQ, unitCode, unitText)
			applyUCUMUnits(highQ, unitCode, unitText)
			obs["valueRange"] = map[string]any{"low": lowQ, "high": highQ}
		case (sep == ":" || sep == "/") && err1 == nil && err2 == nil:
			obs["valueRatio"] = map[string]any{
				"numerator":   map[string]any{"value": n1},
				"denominator": map[string]any{"value": n2},
			}
		case err1 == nil:
			q := map[string]any{"value": n1}
			if c1 == "<" || c1 == "<=" || c1 == ">" || c1 == ">=" {
				q["comparator"] = c1
			}
			applyUCUMUnits(q, unitCode, unitText)
			obs["valueQuantity"] = q
		default:
			obs["valueString"] = obx.Field(5).Repetitions[0].FormatJoined(DefaultDelimiters())
		}
	case "CE", "CWE", "CF":
		obs["valueCodeableConcept"] = mapCEField(obx.Field(5), "http://snomed.info/sct")
	case "DT":
		if d, ok := ParseTimestamp(obx.Val(5, 1), true); ok {
			obs["valueDateTime"] = d
		} else {
			obs["valueString"] = strings.TrimSpace(obx.Val(5, 1))
		}
	case "TS", "DTM":
		if dt, ok := formatHL7DateTime(obx.Val(5, 1)); ok {
			obs["valueDateTime"] = dt
		} else {
			obs["valueString"] = strings.TrimSpace(obx.Val(5, 1))
		}
	case "TM":
		if tm := formatHL7Time(obx.Val(5, 1)); tm != "" {
			obs["valueTime"] = tm
		} else {
			obs["valueString"] = strings.TrimSpace(obx.Val(5, 1))
		}
	default:
		// ST, TX, FT, ED, etc.
		var parts []string
		for _, rep := range obx.Field(5).Repetitions {
			if v := strings.TrimSpace(rep.Value()); v != "" {
				parts = append(parts, v)
			}
		}
		if len(parts) > 0 {
			obs["valueString"] = strings.Join(parts, "\n")
		}
	}
}
