package hl7v2

import (
	"strconv"
	"strings"
)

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
