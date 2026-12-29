package ccda

import (
	"strconv"
	"strings"
)

func mapPatientRole(pr PatientRole, orgID string, fallbackKey string) (string, map[string]any) {
	var identifiers []any
	var primarySys, primaryVal string
	for _, id := range pr.IDs {
		if strings.TrimSpace(id.NullFlavor) != "" {
			continue
		}
		val := strings.TrimSpace(id.Extension)
		root := strings.TrimSpace(id.Root)
		if val == "" && root == "" {
			continue
		}
		if val == "" {
			val = normalizeRFC3986Value(root)
			root = "urn:ietf:rfc:3986"
		}
		sys := OIDToFHIRSystem(root)
		if primaryVal == "" {
			primarySys = sys
			primaryVal = val
		}
		idObj := map[string]any{
			"system": sys,
			"value":  val,
		}
		if id.Root == "2.16.840.1.113883.4.1" {
			idObj["type"] = map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
						"code":   "SS",
					},
				},
			}
		}
		identifiers = append(identifiers, idObj)
	}

	var patID string
	var birthDate string
	var names []any
	if pr.Patient != nil {
		if pr.Patient.BirthTime != nil {
			birthDate, _ = ParseCDATimestamp(pr.Patient.BirthTime.Value, true)
		}
		for _, en := range pr.Patient.Names {
			if hn := mapENToHumanName(en); hn != nil {
				names = append(names, hn)
			}
		}
	}
	if primaryVal != "" {
		patID = deterministicID("pat", primarySys, primaryVal)
	} else {
		patID = deterministicID("pat", birthDate, fallbackKey)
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
	if birthDate != "" {
		pat["birthDate"] = birthDate
	}
	if addrs := mapADList(pr.Addrs); len(addrs) > 0 {
		pat["address"] = addrs
	}
	if tels := mapTELList(pr.Telecoms); len(tels) > 0 {
		pat["telecom"] = tels
	}
	if orgID != "" {
		pat["managingOrganization"] = map[string]any{"reference": "Organization/" + orgID}
	}

	if pr.Patient != nil {
		if pr.Patient.AdministrativeGender != nil {
			if g := mapCDAGender(pr.Patient.AdministrativeGender.Code); g != "" {
				pat["gender"] = g
			}
		}
		if pr.Patient.MaritalStatus != nil && strings.TrimSpace(pr.Patient.MaritalStatus.Code) != "" {
			pat["maritalStatus"] = mapCDToCodeableConcept(*pr.Patient.MaritalStatus, "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", "")
		}
		var exts []any
		var raceCodes []CD
		if pr.Patient.RaceCode != nil && (pr.Patient.RaceCode.Code != "" || pr.Patient.RaceCode.NullFlavor != "") {
			raceCodes = append(raceCodes, *pr.Patient.RaceCode)
		}
		raceCodes = append(raceCodes, pr.Patient.SDTCRaceCodes...)
		if raceExt := buildCDARaceExtension(raceCodes); raceExt != nil {
			exts = append(exts, raceExt)
		}

		var ethCodes []CD
		if pr.Patient.EthnicGroupCode != nil && (pr.Patient.EthnicGroupCode.Code != "" || pr.Patient.EthnicGroupCode.NullFlavor != "") {
			ethCodes = append(ethCodes, *pr.Patient.EthnicGroupCode)
		}
		ethCodes = append(ethCodes, pr.Patient.SDTCEthnicGroupCodes...)
		if ethExt := buildCDAEthnicityExtension(ethCodes); ethExt != nil {
			exts = append(exts, ethExt)
		}
		if len(exts) > 0 {
			pat["extension"] = exts
		}

		var comms []any
		for _, lc := range pr.Patient.LanguageCommunications {
			if lc.LanguageCode != nil && strings.TrimSpace(lc.LanguageCode.Code) != "" {
				cObj := map[string]any{
					"language": map[string]any{
						"coding": []any{
							map[string]any{
								"system": "urn:ietf:bcp:47",
								"code":   strings.TrimSpace(lc.LanguageCode.Code),
							},
						},
					},
				}
				if lc.PreferenceInd != nil && strings.EqualFold(lc.PreferenceInd.Value, "true") {
					cObj["preferred"] = true
				}
				comms = append(comms, cObj)
			}
		}
		if len(comms) > 0 {
			pat["communication"] = comms
		}

		if pr.Patient.SDTCDeceasedTime != nil && pr.Patient.SDTCDeceasedTime.Value != "" {
			if dt, ok := ParseCDATimestamp(pr.Patient.SDTCDeceasedTime.Value, false); ok {
				pat["deceasedDateTime"] = dt
			}
		} else if pr.Patient.SDTCDeceasedInd != nil && strings.EqualFold(pr.Patient.SDTCDeceasedInd.Value, "true") {
			pat["deceasedBoolean"] = true
		}
	}

	return patID, pat
}

func mapPersonToPractitioner(aa *AssignedAuthor, seq int) (string, map[string]any) {
	if aa == nil || aa.AssignedPerson == nil {
		return "", nil
	}
	var ids []any
	var keyParts []string
	for _, id := range aa.IDs {
		if strings.TrimSpace(id.NullFlavor) != "" {
			continue
		}
		val := firstStr(id.Extension, id.Root)
		if val == "" {
			continue
		}
		sys := OIDToFHIRSystem(id.Root)
		if id.Extension == "" {
			sys = "urn:ietf:rfc:3986"
			val = normalizeRFC3986Value(val)
		}
		ids = append(ids, map[string]any{"system": sys, "value": val})
		keyParts = append(keyParts, sys+"|"+val)
	}
	var names []any
	for _, en := range aa.AssignedPerson.Names {
		if hn := mapENToHumanName(en); hn != nil {
			names = append(names, hn)
			if fam, _ := hn["family"].(string); fam != "" {
				keyParts = append(keyParts, fam)
			}
		}
	}
	if len(ids) == 0 && len(names) == 0 {
		return "", nil
	}
	if len(keyParts) == 0 {
		keyParts = append(keyParts, strconv.Itoa(seq))
	}
	pracID := deterministicID("prac", keyParts...)
	prac := map[string]any{
		"resourceType": "Practitioner",
		"id":           pracID,
		"active":       true,
	}
	if len(ids) > 0 {
		prac["identifier"] = ids
	}
	if len(names) > 0 {
		prac["name"] = names
	}
	if addrs := mapADList(aa.Addrs); len(addrs) > 0 {
		prac["address"] = addrs
	}
	if tels := mapTELList(aa.Telecoms); len(tels) > 0 {
		prac["telecom"] = tels
	}
	return pracID, prac
}

func mapOrganization(org *Organization, prefix string) (string, map[string]any) {
	if org == nil {
		return "", nil
	}
	var name string
	for _, n := range org.Names {
		if t := strings.TrimSpace(n); t != "" {
			name = t
			break
		}
	}
	var ids []any
	var keyParts []string
	for _, id := range org.IDs {
		if strings.TrimSpace(id.NullFlavor) != "" {
			continue
		}
		val := firstStr(id.Extension, id.Root)
		if val == "" {
			continue
		}
		sys := OIDToFHIRSystem(id.Root)
		if id.Extension == "" {
			sys = "urn:ietf:rfc:3986"
			val = normalizeRFC3986Value(val)
		}
		ids = append(ids, map[string]any{"system": sys, "value": val})
		keyParts = append(keyParts, sys+"|"+val)
	}
	if name == "" && len(ids) == 0 {
		return "", nil
	}
	if name != "" {
		keyParts = append(keyParts, name)
	}
	orgID := deterministicID(prefix, keyParts...)
	out := map[string]any{
		"resourceType": "Organization",
		"id":           orgID,
		"active":       true,
		"name":         firstStr(name, "Organization "+orgID),
	}
	if len(ids) > 0 {
		out["identifier"] = ids
	}
	if addrs := mapADList(org.Addrs); len(addrs) > 0 {
		out["address"] = addrs
	}
	if tels := mapTELList(org.Telecoms); len(tels) > 0 {
		out["telecom"] = tels
	}
	return orgID, out
}

func mapEncompassingEncounter(ee *EncompassingEncounter, patID, orgID, fallbackKey string) (string, map[string]any) {
	if ee == nil {
		return "", nil
	}
	idKey := iiListKey(ee.IDs)
	if idKey == "" && ee.EffectiveTime != nil {
		idKey = firstStr(ee.EffectiveTime.Value)
		if ee.EffectiveTime.Low != nil {
			idKey += "|" + ee.EffectiveTime.Low.Value
		}
	}
	if idKey == "" {
		idKey = fallbackKey
	}
	encID := deterministicID("enc", patID, idKey)
	enc := map[string]any{
		"resourceType": "Encounter",
		"id":           encID,
		"status":       "finished",
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    "AMB",
			"display": "ambulatory",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	if ee.Code != nil && ee.Code.Code != "" {
		enc["type"] = []any{mapCDToCodeableConcept(*ee.Code, "http://www.ama-assn.org/go/cpt", "")}
	} else {
		enc["type"] = []any{
			map[string]any{
				"coding": []any{
					map[string]any{"system": "http://snomed.info/sct", "code": "185349003", "display": "Encounter for check up"},
				},
			},
		}
	}
	if p := mapTSToPeriod(ee.EffectiveTime); p != nil {
		enc["period"] = p
	}
	if orgID != "" {
		enc["serviceProvider"] = map[string]any{"reference": "Organization/" + orgID}
	}
	return encID, enc
}
