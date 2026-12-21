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

func (b *bundleBuilder) mapVXUGroups(msg *Message, patID, encID, msgKey string) {
	type rxaGroup struct {
		orc  *Segment
		rxa  *Segment
		rxr  *Segment
		obxs []obxBundleItem
	}
	var groups []*rxaGroup
	var cur *rxaGroup

	for _, seg := range msg.Segments {
		switch seg.Name {
		case "ORC":
			if cur != nil && cur.rxa != nil {
				groups = append(groups, cur)
				cur = nil
			}
			if cur == nil {
				cur = &rxaGroup{}
			}
			cur.orc = seg
		case "RXA":
			if cur != nil && cur.rxa != nil {
				groups = append(groups, cur)
				cur = nil
			}
			if cur == nil {
				cur = &rxaGroup{}
			}
			cur.rxa = seg
		case "RXR":
			if cur != nil {
				cur.rxr = seg
			}
		case "OBX":
			if cur != nil {
				cur.obxs = append(cur.obxs, obxBundleItem{obx: seg})
			}
		case "NTE":
			if cur != nil && len(cur.obxs) > 0 {
				last := &cur.obxs[len(cur.obxs)-1]
				last.ntes = append(last.ntes, seg)
			}
		}
	}
	if cur != nil && cur.rxa != nil {
		groups = append(groups, cur)
	}

	for gIdx, g := range groups {
		rxa := g.rxa
		cvxCode := strings.TrimSpace(rxa.Val(5, 1))
		occDT, hasOcc := formatHL7DateTime(rxa.Val(3, 1))
		if !hasOcc {
			occDT = b.now.Format("2006-01-02")
		}
		orderKey := extractOrderKey(g.orc, nil, "", 0)
		var immID string
		if orderKey != "" {
			immID = deterministicID("imm", patID, orderKey, cvxCode)
		} else {
			immID = deterministicID("imm", patID, cvxCode, occDT, strconv.Itoa(gIdx+1), msgKey)
		}

		compStatus := strings.ToUpper(strings.TrimSpace(rxa.Str(20)))
		immStatus := "completed"
		if compStatus == "RE" || compStatus == "NA" || cvxCode == "998" {
			immStatus = "not-done"
		} else if compStatus == "PA" {
			immStatus = "completed"
		}

		// RXA-9 Administration Notes (00 = New immunization record -> primarySource=true)
		primarySource := true
		if infoSrc := strings.TrimSpace(rxa.Val(9, 1)); infoSrc != "" && infoSrc != "00" {
			primarySource = false
		}

		imm := map[string]any{
			"resourceType":       "Immunization",
			"id":                 immID,
			"status":             immStatus,
			"vaccineCode":        mapCEFieldWithDefault(rxa.Field(5), "http://hl7.org/fhir/sid/cvx", "Vaccine"),
			"patient":            map[string]any{"reference": "Patient/" + patID},
			"occurrenceDateTime": occDT,
			"primarySource":      primarySource,
		}
		if encID != "" {
			imm["encounter"] = map[string]any{"reference": "Encounter/" + encID}
		}
		if !primarySource && !rxa.Field(9).IsEmpty() {
			imm["reportOrigin"] = mapCEField(rxa.Field(9), "http://terminology.hl7.org/CodeSystem/immunization-origin")
		}
		if !rxa.Field(18).IsEmpty() && immStatus == "not-done" {
			imm["statusReason"] = mapCEField(rxa.Field(18), "http://terminology.hl7.org/CodeSystem/v3-ActReason")
		}

		// RXA-6 Administered Amount & RXA-7 Units ("999" in NIST IZ messages means unknown amount)
		if amtStr := strings.TrimSpace(rxa.Str(6)); amtStr != "" && amtStr != "999" {
			if amt, err := strconv.ParseFloat(amtStr, 64); err == nil {
				dq := map[string]any{"value": amt}
				applyUCUMUnits(dq, strings.TrimSpace(rxa.Val(7, 1)), strings.TrimSpace(rxa.Val(7, 2)))
				imm["doseQuantity"] = dq
			}
		}

		// RXA-15 Lot Number & RXA-16 Expiration Date
		if lot := strings.TrimSpace(rxa.Val(15, 1)); lot != "" {
			imm["lotNumber"] = lot
		}
		if expDate, ok := ParseTimestamp(rxa.Val(16, 1), true); ok && len(expDate) == 10 {
			imm["expirationDate"] = expDate
		}

		// RXA-17 Substance Manufacturer Name (MVX)
		if mfgCode := strings.TrimSpace(rxa.Val(17, 1)); mfgCode != "" || strings.TrimSpace(rxa.Val(17, 2)) != "" {
			mfgName := firstNonEmptyStr(strings.TrimSpace(rxa.Val(17, 2)), mfgCode)
			mfgID := deterministicID("org-mvx", mfgCode, mfgName)
			mfgOrg := map[string]any{
				"resourceType": "Organization",
				"id":           mfgID,
				"active":       true,
				"name":         mfgName,
			}
			if mfgCode != "" {
				mfgOrg["identifier"] = []any{
					map[string]any{
						"system": "http://hl7.org/fhir/sid/mvx",
						"value":  mfgCode,
					},
				}
			}
			b.upsert("Organization", mfgID, mfgOrg)
			imm["manufacturer"] = map[string]any{
				"reference": "Organization/" + mfgID,
				"display":   mfgName,
			}
		}

		// RXR Route & Administration Site
		if g.rxr != nil {
			if !g.rxr.Field(1).IsEmpty() {
				imm["route"] = mapCEField(g.rxr.Field(1), "http://terminology.hl7.org/CodeSystem/v2-0162")
			}
			if !g.rxr.Field(2).IsEmpty() {
				imm["site"] = mapCEField(g.rxr.Field(2), "http://terminology.hl7.org/CodeSystem/v2-0163")
			}
		}

		if g.orc != nil {
			if ids := buildOrderIdentifiers(g.orc, nil, b.sysPrefix); len(ids) > 0 {
				imm["identifier"] = ids
			}
		}

		b.upsert("Immunization", immID, imm)

		// Child OBX observations (e.g. VFC eligibility 64994-7, VIS dates)
		for oIdx, item := range g.obxs {
			obsID, obsMap := b.mapObservation(item.obx, item.ntes, patID, encID, "", immID, oIdx+1, occDT, "exam")
			if obsMap != nil {
				obsMap["partOf"] = []any{map[string]any{"reference": "Immunization/" + immID}}
				b.upsert("Observation", obsID, obsMap)
			}
		}
	}
}

func (b *bundleBuilder) mapORMOrders(msg *Message, patID, encID string, condRefs []any, msgKey, msgInstant string) {
	type ormGroup struct {
		orc  *Segment
		obr  *Segment
		ntes []*Segment
	}
	var groups []*ormGroup
	var cur *ormGroup

	for _, seg := range msg.Segments {
		switch seg.Name {
		case "ORC":
			if cur != nil && (cur.orc != nil || cur.obr != nil) {
				groups = append(groups, cur)
			}
			cur = &ormGroup{orc: seg}
		case "OBR":
			if cur != nil && cur.obr != nil {
				groups = append(groups, cur)
				cur = nil
			}
			if cur == nil {
				cur = &ormGroup{}
			}
			cur.obr = seg
		case "NTE":
			if cur != nil {
				cur.ntes = append(cur.ntes, seg)
			}
		}
	}
	if cur != nil && (cur.orc != nil || cur.obr != nil) {
		groups = append(groups, cur)
	}

	for gIdx, g := range groups {
		orderKey := extractOrderKey(g.orc, g.obr, msgKey, gIdx+1)
		srID := deterministicID("sr", patID, orderKey)

		orderCtrl := ""
		orderStatus := ""
		if g.orc != nil {
			orderCtrl = strings.ToUpper(strings.TrimSpace(g.orc.Str(1)))
			orderStatus = strings.ToUpper(strings.TrimSpace(g.orc.Str(5)))
		}
		srStatus := mapORMOrderStatus(orderCtrl, orderStatus)

		var codeCC map[string]any
		if g.obr != nil && !g.obr.Field(4).IsEmpty() {
			codeCC = mapCEField(g.obr.Field(4), "http://loinc.org")
		} else {
			codeCC = map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://snomed.info/sct",
						"code":    "108252007",
						"display": "Laboratory procedure",
					},
				},
			}
		}

		sr := map[string]any{
			"resourceType": "ServiceRequest",
			"id":           srID,
			"status":       srStatus,
			"intent":       "order",
			"code":         codeCC,
			"subject":      map[string]any{"reference": "Patient/" + patID},
		}
		if encID != "" {
			sr["encounter"] = map[string]any{"reference": "Encounter/" + encID}
		}
		if ids := buildOrderIdentifiers(g.orc, g.obr, b.sysPrefix); len(ids) > 0 {
			sr["identifier"] = ids
		}

		// Priority from OBR-27.6, OBR-5, or ORC-7.6
		var prioRaw string
		if g.obr != nil {
			prioRaw = firstNonEmptyStr(g.obr.Val(27, 6), g.obr.Str(5))
		}
		if prioRaw == "" && g.orc != nil {
			prioRaw = g.orc.Val(7, 6)
		}
		if prio := mapOrderPriority(prioRaw); prio != "" {
			sr["priority"] = prio
		}

		// AuthoredOn from ORC-9 or MSH-7
		if g.orc != nil {
			if dt, ok := formatHL7DateTime(g.orc.Val(9, 1)); ok {
				sr["authoredOn"] = dt
			}
		}
		if _, hasAuth := sr["authoredOn"]; !hasAuth && msgInstant != "" {
			sr["authoredOn"] = msgInstant
		}

		// Ordering Provider (ORC-12 or OBR-16)
		var pracRep *Repetition
		if g.orc != nil && len(g.orc.Field(12).Repetitions) > 0 {
			pracRep = &g.orc.Field(12).Repetitions[0]
		} else if g.obr != nil && len(g.obr.Field(16).Repetitions) > 0 {
			pracRep = &g.obr.Field(16).Repetitions[0]
		}
		if pracRep != nil {
			if pID, pMap := b.mapXCNPractitioner(*pracRep); pMap != nil {
				b.upsert("Practitioner", pID, pMap)
				sr["requester"] = map[string]any{"reference": "Practitioner/" + pID}
			}
		}

		if len(condRefs) > 0 {
			sr["reasonReference"] = condRefs
		}
		var notes []any
		for _, nte := range g.ntes {
			if txt := extractSingleNTE(nte); txt != "" {
				notes = append(notes, map[string]any{"text": txt})
			}
		}
		if len(notes) > 0 {
			sr["note"] = notes
		}

		b.upsert("ServiceRequest", srID, sr)
	}
}

func (b *bundleBuilder) mapXCNPractitioner(rep Repetition) (string, map[string]any) {
	idVal := strings.TrimSpace(rep.Comp(1))
	family := strings.TrimSpace(rep.Comp(2))
	given := strings.TrimSpace(rep.Comp(3))
	middle := strings.TrimSpace(rep.Comp(4))
	suffix := strings.TrimSpace(rep.Comp(5))
	prefix := strings.TrimSpace(rep.Comp(6))
	if idVal == "" && family == "" && given == "" {
		return "", nil
	}
	assigner := firstNonEmptyStr(rep.Sub(9, 2), rep.Sub(9, 1))
	idSys := normalizeAssigningAuthority(assigner, "http://hl7.org/fhir/sid/us-npi")
	pracID := deterministicID("prac", idSys, idVal, family, given)

	prac := map[string]any{
		"resourceType": "Practitioner",
		"id":           pracID,
		"active":       true,
	}
	if idVal != "" {
		prac["identifier"] = []any{
			map[string]any{
				"system": idSys,
				"value":  idVal,
			},
		}
	}
	if family != "" || given != "" {
		nm := map[string]any{}
		if family != "" {
			nm["family"] = family
		}
		var givens []any
		if given != "" {
			givens = append(givens, given)
		}
		if middle != "" {
			givens = append(givens, middle)
		}
		if len(givens) > 0 {
			nm["given"] = givens
		}
		if prefix != "" {
			nm["prefix"] = []any{prefix}
		}
		if suffix != "" {
			nm["suffix"] = []any{suffix}
		}
		prac["name"] = []any{nm}
	}
	return pracID, prac
}
