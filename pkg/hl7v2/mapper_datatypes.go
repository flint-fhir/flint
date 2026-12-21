package hl7v2

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// SubFromSeg reads 1-based (field, comp, sub) on the first repetition of seg.
func (s *Segment) SubFromSeg(fieldSeq, compIdx, subIdx int) string {
	return s.Get(fieldSeq, 1, compIdx, subIdx)
}

func deterministicID(prefix string, parts ...string) string {
	token := deterministicToken(prefix, parts...)
	return "hl7v2-" + prefix + "-" + token
}

func deterministicToken(prefix string, parts ...string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(prefix))
	for _, p := range parts {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(strings.TrimSpace(p)))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:10])
}

func normalizeAssigningAuthority(raw string, defaultURI string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return defaultURI
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "urn:") {
		return s
	}
	if isOID(s) {
		switch s {
		case "2.16.840.1.113883.4.6":
			return "http://hl7.org/fhir/sid/us-npi"
		case "2.16.840.1.113883.4.1":
			return "http://hl7.org/fhir/sid/us-ssn"
		default:
			return "urn:oid:" + s
		}
	}
	upper := strings.ToUpper(s)
	if upper == "NPI" || upper == "USNPI" {
		return "http://hl7.org/fhir/sid/us-npi"
	}
	if upper == "SSN" || upper == "USSSA" {
		return "http://hl7.org/fhir/sid/us-ssn"
	}
	slug := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return '-'
	}, s)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return defaultURI
	}
	return "urn:flint:hl7v2:assigner:" + slug
}

func mapCodeSystemURI(hl7Sys string, defaultSystem string) string {
	s := strings.TrimSpace(hl7Sys)
	if s == "" {
		return defaultSystem
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "urn:") {
		return s
	}
	if isOID(s) {
		switch s {
		case "2.16.840.1.113883.6.1":
			return "http://loinc.org"
		case "2.16.840.1.113883.6.96":
			return "http://snomed.info/sct"
		case "2.16.840.1.113883.6.88":
			return "http://www.nlm.nih.gov/research/umls/rxnorm"
		case "2.16.840.1.113883.12.292":
			return "http://hl7.org/fhir/sid/cvx"
		case "2.16.840.1.113883.6.90":
			return "http://hl7.org/fhir/sid/icd-10-cm"
		case "2.16.840.1.113883.6.69":
			return "http://hl7.org/fhir/sid/ndc"
		case "2.16.840.1.113883.6.12":
			return "http://www.ama-assn.org/go/cpt"
		case "2.16.840.1.113883.6.8":
			return "http://unitsofmeasure.org"
		default:
			return "urn:oid:" + s
		}
	}
	switch strings.ToUpper(s) {
	case "LN", "LOINC", "LNC":
		return "http://loinc.org"
	case "SCT", "SNM", "SNOMED", "SNOMEDCT", "SNOMED-CT":
		return "http://snomed.info/sct"
	case "RXNORM", "RXN":
		return "http://www.nlm.nih.gov/research/umls/rxnorm"
	case "CVX":
		return "http://hl7.org/fhir/sid/cvx"
	case "MVX":
		return "http://hl7.org/fhir/sid/mvx"
	case "NDC":
		return "http://hl7.org/fhir/sid/ndc"
	case "I10", "I10C", "ICD10", "ICD-10", "ICD-10-CM":
		return "http://hl7.org/fhir/sid/icd-10-cm"
	case "I9", "I9C", "ICD9", "ICD-9-CM":
		return "http://hl7.org/fhir/sid/icd-9-cm"
	case "C4", "CPT", "CPT4":
		return "http://www.ama-assn.org/go/cpt"
	case "UCUM":
		return "http://unitsofmeasure.org"
	case "NCIT":
		return "http://ncicb.nci.nih.gov/xml/owl/EVS/Thesaurus.owl"
	case "HL70162":
		return "http://terminology.hl7.org/CodeSystem/v2-0162"
	case "HL70163":
		return "http://terminology.hl7.org/CodeSystem/v2-0163"
	case "HL70063":
		return "http://terminology.hl7.org/CodeSystem/v2-0063"
	case "HL70064":
		return "urn:oid:2.16.840.1.113883.12.64"
	case "CDCREC":
		return "urn:oid:2.16.840.1.113883.6.238"
	default:
		if strings.HasPrefix(strings.ToUpper(s), "HL7") && len(s) == 7 && isAllDigits(s[3:]) {
			return "http://terminology.hl7.org/CodeSystem/v2-" + s[3:]
		}
		return defaultSystem
	}
}

func mapCEField(f Field, defaultSystem string) map[string]any {
	var codings []any
	var primaryText string
	for _, rep := range f.Repetitions {
		c1 := strings.TrimSpace(rep.Comp(1))
		t1 := strings.TrimSpace(rep.Comp(2))
		s1 := strings.TrimSpace(rep.Comp(3))
		if c1 != "" {
			cm := map[string]any{
				"system": mapCodeSystemURI(s1, defaultSystem),
				"code":   c1,
			}
			if t1 != "" {
				cm["display"] = t1
				if primaryText == "" {
					primaryText = t1
				}
			}
			codings = append(codings, cm)
		} else if t1 != "" && primaryText == "" {
			primaryText = t1
		}

		// Alternate coding triplet in CE/CWE components 4..6 (e.g. NDC alongside CVX, or local lab code alongside LOINC)
		c2 := strings.TrimSpace(rep.Comp(4))
		t2 := strings.TrimSpace(rep.Comp(5))
		s2 := strings.TrimSpace(rep.Comp(6))
		if c2 != "" {
			cm2 := map[string]any{
				"system": mapCodeSystemURI(s2, defaultSystem),
				"code":   c2,
			}
			if t2 != "" {
				cm2["display"] = t2
				if primaryText == "" {
					primaryText = t2
				}
			}
			codings = append(codings, cm2)
		}
		if origText := strings.TrimSpace(rep.Comp(9)); origText != "" && primaryText == "" {
			primaryText = origText
		}
	}

	out := map[string]any{}
	if len(codings) > 0 {
		out["coding"] = codings
	}
	if primaryText != "" {
		out["text"] = primaryText
	}
	return out
}

func mapCEFieldWithDefault(f Field, defaultSystem, fallbackText string) map[string]any {
	cc := mapCEField(f, defaultSystem)
	if len(cc) == 0 {
		return map[string]any{"text": fallbackText}
	}
	return cc
}

func mapXPNToHumanName(rep Repetition) map[string]any {
	family := strings.TrimSpace(rep.Comp(1))
	given := strings.TrimSpace(rep.Comp(2))
	middle := strings.TrimSpace(rep.Comp(3))
	suffix := strings.TrimSpace(rep.Comp(4))
	prefix := strings.TrimSpace(rep.Comp(5))
	nameType := strings.ToUpper(strings.TrimSpace(rep.Comp(7)))
	if family == "" && given == "" && middle == "" {
		return nil
	}
	out := map[string]any{}
	switch nameType {
	case "L", "D":
		out["use"] = "official"
	case "M", "P":
		out["use"] = "maiden"
	case "N":
		out["use"] = "nickname"
	case "A", "S":
		out["use"] = "anonymous"
	}
	if family != "" {
		out["family"] = family
	}
	var givens []any
	if given != "" {
		givens = append(givens, given)
	}
	if middle != "" {
		givens = append(givens, middle)
	}
	if len(givens) > 0 {
		out["given"] = givens
	}
	if prefix != "" {
		out["prefix"] = []any{prefix}
	}
	if suffix != "" {
		out["suffix"] = []any{suffix}
	}
	return out
}

func mapXADToAddress(rep Repetition) map[string]any {
	street1 := strings.TrimSpace(rep.Comp(1))
	street2 := strings.TrimSpace(rep.Comp(2))
	city := strings.TrimSpace(rep.Comp(3))
	state := strings.TrimSpace(rep.Comp(4))
	zip := strings.TrimSpace(rep.Comp(5))
	country := strings.TrimSpace(rep.Comp(6))
	addrType := strings.ToUpper(strings.TrimSpace(rep.Comp(7)))
	if street1 == "" && street2 == "" && city == "" && state == "" && zip == "" && country == "" {
		return nil
	}
	out := map[string]any{}
	var lines []any
	if street1 != "" {
		lines = append(lines, street1)
	}
	if street2 != "" {
		lines = append(lines, street2)
	}
	if len(lines) > 0 {
		out["line"] = lines
	}
	if city != "" {
		out["city"] = city
	}
	if state != "" {
		out["state"] = state
	}
	if zip != "" {
		out["postalCode"] = zip
	}
	if country != "" {
		out["country"] = country
	}
	switch addrType {
	case "H", "P":
		out["use"] = "home"
	case "B", "O":
		out["use"] = "work"
	case "C":
		out["use"] = "temp"
	case "BA":
		out["use"] = "billing"
	}
	return out
}

func mapXTNToContactPoint(rep Repetition, defaultUse string) map[string]any {
	useCode := strings.ToUpper(strings.TrimSpace(rep.Comp(2)))
	equipType := strings.ToUpper(strings.TrimSpace(rep.Comp(3)))
	email := strings.TrimSpace(rep.Comp(4))
	area := strings.TrimSpace(rep.Comp(6))
	local := strings.TrimSpace(rep.Comp(7))
	rawVal := strings.TrimSpace(rep.Comp(1))
	unformatted := strings.TrimSpace(rep.Comp(12))

	if equipType == "INTERNET" || (email != "" && strings.Contains(email, "@")) {
		val := firstNonEmptyStr(email, rawVal)
		if val == "" {
			return nil
		}
		return map[string]any{
			"system": "email",
			"value":  val,
			"use":    defaultUse,
		}
	}

	var phone string
	switch {
	case area != "" && local != "":
		if len(local) == 7 {
			phone = fmt.Sprintf("(%s) %s-%s", area, local[:3], local[3:])
		} else {
			phone = area + "-" + local
		}
	case rawVal != "":
		phone = rawVal
	case unformatted != "":
		phone = unformatted
	case local != "":
		phone = local
	}
	if phone == "" {
		return nil
	}
	use := defaultUse
	switch useCode {
	case "PRN":
		use = "home"
	case "WPN":
		use = "work"
	case "ORN":
		if equipType == "CP" {
			use = "mobile"
		}
	}
	if equipType == "CP" {
		use = "mobile"
	}
	return map[string]any{
		"system": "phone",
		"value":  phone,
		"use":    use,
	}
}

func mapNK1ToPatientContact(nk1 *Segment) map[string]any {
	if nk1 == nil {
		return nil
	}
	out := map[string]any{}
	if len(nk1.Field(2).Repetitions) > 0 {
		if nm := mapXPNToHumanName(nk1.Field(2).Repetitions[0]); nm != nil {
			out["name"] = nm
		}
	}
	if !nk1.Field(3).IsEmpty() {
		out["relationship"] = []any{
			mapCEField(nk1.Field(3), "http://terminology.hl7.org/CodeSystem/v2-0131"),
		}
	}
	var telecoms []any
	for _, rep := range nk1.Field(5).Repetitions {
		if tel := mapXTNToContactPoint(rep, "home"); tel != nil {
			telecoms = append(telecoms, tel)
		}
	}
	if len(telecoms) > 0 {
		out["telecom"] = telecoms
	}
	if len(nk1.Field(4).Repetitions) > 0 {
		if addr := mapXADToAddress(nk1.Field(4).Repetitions[0]); addr != nil {
			out["address"] = addr
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mapOMBRaceExtension(f Field) map[string]any {
	if f.IsEmpty() {
		return nil
	}
	var subExts []any
	var texts []string
	for _, rep := range f.Repetitions {
		code := strings.TrimSpace(rep.Comp(1))
		disp := firstNonEmptyStr(strings.TrimSpace(rep.Comp(2)), ombRaceDisplay(code))
		if isOMBRaceCategory(code) {
			subExts = append(subExts, map[string]any{
				"url": "ombCategory",
				"valueCoding": map[string]any{
					"system":  "urn:oid:2.16.840.1.113883.6.238",
					"code":    code,
					"display": disp,
				},
			})
		}
		if disp != "" {
			texts = append(texts, disp)
		}
	}
	if len(subExts) == 0 && len(texts) == 0 {
		return nil
	}
	txt := strings.Join(texts, ", ")
	if txt == "" {
		txt = "Unknown"
	}
	subExts = append(subExts, map[string]any{
		"url":         "text",
		"valueString": txt,
	})
	return map[string]any{
		"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
		"extension": subExts,
	}
}

func mapOMBEthnicityExtension(f Field) map[string]any {
	if f.IsEmpty() {
		return nil
	}
	code := strings.TrimSpace(f.ValComp(1))
	disp := strings.TrimSpace(f.ValComp(2))
	switch strings.ToUpper(code) {
	case "H", "2135-2":
		code = "2135-2"
		if disp == "" {
			disp = "Hispanic or Latino"
		}
	case "N", "2186-5":
		code = "2186-5"
		if disp == "" {
			disp = "Not Hispanic or Latino"
		}
	default:
		if disp == "" {
			return nil
		}
	}
	var subExts []any
	if code == "2135-2" || code == "2186-5" {
		subExts = append(subExts, map[string]any{
			"url": "ombCategory",
			"valueCoding": map[string]any{
				"system":  "urn:oid:2.16.840.1.113883.6.238",
				"code":    code,
				"display": disp,
			},
		})
	}
	subExts = append(subExts, map[string]any{
		"url":         "text",
		"valueString": disp,
	})
	return map[string]any{
		"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
		"extension": subExts,
	}
}

// ValComp reads component idx of the first repetition.
func (f Field) ValComp(idx int) string {
	return f.Comp(idx)
}

func isOMBRaceCategory(code string) bool {
	switch code {
	case "1002-5", "2028-9", "2054-5", "2076-8", "2106-3":
		return true
	default:
		return false
	}
}

func ombRaceDisplay(code string) string {
	switch code {
	case "1002-5":
		return "American Indian or Alaska Native"
	case "2028-9":
		return "Asian"
	case "2054-5":
		return "Black or African American"
	case "2076-8":
		return "Native Hawaiian or Other Pacific Islander"
	case "2106-3":
		return "White"
	default:
		return ""
	}
}
