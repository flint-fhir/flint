package ccda

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// ExportOptions configures FHIR R4 -> HL7 C-CDA R2.1 CCD generation.
type ExportOptions struct {
	DocumentID    string
	Title         string
	CustodianName string
	AuthorName    string
	Now           time.Time
}

var vitalSignLOINCs = map[string]bool{
	"85353-1": true,
	"85354-9": true,
	"96607-7": true,
	"8480-6":  true,
	"8462-4":  true,
	"96608-5": true,
	"96609-3": true,
	"8867-4":  true,
	"9279-1":  true,
	"8310-5":  true,
	"8302-2":  true,
	"29463-7": true,
	"39156-5": true,
	"2708-6":  true,
	"59408-5": true,
}

// ConvertBundleToCCDA converts a FHIR R4 Bundle (IPS, document, searchset, or transaction)
// containing a Patient and clinical compartment resources into an HL7 C-CDA R2.1 CCD XML document.
func ConvertBundleToCCDA(bundle map[string]any, opts ExportOptions) ([]byte, error) {
	if bundle == nil {
		return nil, ErrEmptyDocument
	}
	entries, _ := bundle["entry"].([]any)
	var patient map[string]any
	var resources []map[string]any
	for _, rawEntry := range entries {
		em, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		res, ok := em["resource"].(map[string]any)
		if !ok {
			continue
		}
		rt, _ := res["resourceType"].(string)
		if rt == "Patient" && patient == nil {
			patient = res
		} else {
			resources = append(resources, res)
		}
	}
	if patient == nil {
		return nil, fmt.Errorf("%w: bundle contains no Patient resource", ErrInvalidCCDA)
	}
	return ConvertFHIRToCCDA(patient, resources, opts)
}

// ConvertFHIRToCCDA converts a FHIR R4 Patient and slice of compartment resources into
// a schema-structured HL7 C-CDA R2.1 Continuity of Care Document (CCD) XML document.
func ConvertFHIRToCCDA(patient map[string]any, resources []map[string]any, opts ExportOptions) ([]byte, error) {
	if patient == nil {
		return nil, fmt.Errorf("%w: patient map is required", ErrInvalidCCDA)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	patID, _ := patient["id"].(string)
	docID := strings.TrimSpace(opts.DocumentID)
	if docID == "" {
		docID = deterministicID("ccd", firstStr(patID, "patient"), now.Format("20060102150405"))
	}
	title := firstStr(strings.TrimSpace(opts.Title), "Continuity of Care Document (C-CDA R2.1)")
	custName := firstStr(strings.TrimSpace(opts.CustodianName), "Flint Clinical Exchange")
	authName := firstStr(strings.TrimSpace(opts.AuthorName), "Flint FHIR-to-CCDA Bridge")

	var (
		conditions []*map[string]any
		allergies  []*map[string]any
		meds       []*map[string]any
		immuns     []*map[string]any
		labs       []*map[string]any
		reports    []*map[string]any
		vitals     []*map[string]any
		procs      []*map[string]any
		encs       []*map[string]any
		firstPrac  map[string]any
		firstOrg   map[string]any
	)
	obsByID := make(map[string]map[string]any)

	for i := range resources {
		res := resources[i]
		if res == nil {
			continue
		}
		rt, _ := res["resourceType"].(string)
		switch rt {
		case "Condition":
			c := res
			conditions = append(conditions, &c)
		case "AllergyIntolerance":
			a := res
			allergies = append(allergies, &a)
		case "MedicationRequest", "MedicationStatement":
			m := res
			meds = append(meds, &m)
		case "Immunization":
			im := res
			immuns = append(immuns, &im)
		case "Procedure":
			p := res
			procs = append(procs, &p)
		case "Encounter":
			e := res
			encs = append(encs, &e)
		case "DiagnosticReport":
			dr := res
			reports = append(reports, &dr)
		case "Observation":
			if idStr, _ := res["id"].(string); idStr != "" {
				obsByID[idStr] = res
				obsByID["Observation/"+idStr] = res
			}
			o := res
			if isVitalObservation(res) {
				vitals = append(vitals, &o)
			} else {
				labs = append(labs, &o)
			}
		case "Practitioner":
			if firstPrac == nil {
				firstPrac = res
			}
		case "Organization":
			if firstOrg == nil {
				firstOrg = res
			}
		}
	}

	if firstOrg != nil {
		if nm, _ := firstOrg["name"].(string); strings.TrimSpace(nm) != "" {
			custName = strings.TrimSpace(nm)
		}
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<ClinicalDocument xmlns="urn:hl7-org:v3" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:sdtc="urn:hl7-org:sdtc">` + "\n")
	buf.WriteString(`  <realmCode code="US"/>` + "\n")
	buf.WriteString(`  <typeId root="2.16.840.1.113883.1.3" extension="POCD_HD000040"/>` + "\n")
	buf.WriteString(`  <templateId root="2.16.840.1.113883.10.20.22.1.1"/>` + "\n")
	buf.WriteString(`  <templateId root="2.16.840.1.113883.10.20.22.1.1" extension="2015-08-01"/>` + "\n")
	buf.WriteString(`  <templateId root="2.16.840.1.113883.10.20.22.1.2"/>` + "\n")
	buf.WriteString(`  <templateId root="2.16.840.1.113883.10.20.22.1.2" extension="2015-08-01"/>` + "\n")
	fmt.Fprintf(&buf, `  <id root="2.16.840.1.113883.19.5.99999.1" extension="%s"/>`+"\n", escAttr(docID))
	buf.WriteString(`  <code code="34133-9" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="Summarization of Episode Note"/>` + "\n")
	fmt.Fprintf(&buf, `  <title>%s</title>`+"\n", escText(title))
	fmt.Fprintf(&buf, `  <effectiveTime value="%s"/>`+"\n", escAttr(FormatFHIRToCDATimestamp(now.Format(time.RFC3339))))
	buf.WriteString(`  <confidentialityCode code="N" codeSystem="2.16.840.1.113883.5.25" displayName="normal"/>` + "\n")
	buf.WriteString(`  <languageCode code="en-US"/>` + "\n")

	// recordTarget
	writeCCDARecordTarget(&buf, patient, custName)

	// author
	writeCCDAAuthor(&buf, firstPrac, authName, custName, now)

	// custodian
	buf.WriteString("  <custodian>\n    <assignedCustodian>\n      <representedCustodianOrganization>\n")
	buf.WriteString(`        <id root="2.16.840.1.113883.4.6"/>` + "\n")
	fmt.Fprintf(&buf, "        <name>%s</name>\n", escText(custName))
	buf.WriteString("      </representedCustodianOrganization>\n    </assignedCustodian>\n  </custodian>\n")

	// structuredBody with all 8 canonical C-CDA R2.1 sections
	buf.WriteString("  <component>\n    <structuredBody>\n")

	writeProblemsSection(&buf, conditions)
	writeAllergiesSection(&buf, allergies)
	writeMedicationsSection(&buf, meds)
	writeImmunizationsSection(&buf, immuns)
	writeResultsSection(&buf, reports, labs, obsByID, now)
	writeVitalsSection(&buf, vitals, now)
	writeProceduresSection(&buf, procs)
	writeEncountersSection(&buf, encs)

	buf.WriteString("    </structuredBody>\n  </component>\n</ClinicalDocument>\n")
	return buf.Bytes(), nil
}

func writeCCDARecordTarget(buf *bytes.Buffer, pat map[string]any, providerOrgName string) {
	buf.WriteString("  <recordTarget>\n    <patientRole>\n")
	wroteID := false
	if ids, ok := pat["identifier"].([]any); ok {
		for _, item := range ids {
			im, ok := item.(map[string]any)
			if !ok {
				continue
			}
			val, _ := im["value"].(string)
			if strings.TrimSpace(val) == "" {
				continue
			}
			sys, _ := im["system"].(string)
			oid, _ := FHIRSystemToOID(sys)
			if !isOID(oid) {
				oid = "2.16.840.1.113883.19.5"
			}
			fmt.Fprintf(buf, `      <id root="%s" extension="%s"/>`+"\n", escAttr(oid), escAttr(val))
			wroteID = true
		}
	}
	if patID, _ := pat["id"].(string); !wroteID && patID != "" {
		fmt.Fprintf(buf, `      <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(patID))
		wroteID = true
	}
	if !wroteID {
		buf.WriteString(`      <id nullFlavor="NI"/>` + "\n")
	}

	if addrs, ok := pat["address"].([]any); ok {
		for _, a := range addrs {
			if am, ok := a.(map[string]any); ok {
				writeCDAAd(buf, "      ", am)
			}
		}
	}
	if tels, ok := pat["telecom"].([]any); ok {
		for _, t := range tels {
			if tm, ok := t.(map[string]any); ok {
				writeCDATel(buf, "      ", tm)
			}
		}
	}

	buf.WriteString("      <patient>\n")
	if names, ok := pat["name"].([]any); ok {
		for _, n := range names {
			if nm, ok := n.(map[string]any); ok {
				writeCDAName(buf, "        ", nm)
			}
		}
	}
	if gStr, _ := pat["gender"].(string); gStr != "" {
		cdaG, disp := fhirGenderToCDA(gStr)
		fmt.Fprintf(buf, `        <administrativeGenderCode code="%s" codeSystem="2.16.840.1.113883.5.1" displayName="%s"/>`+"\n", escAttr(cdaG), escAttr(disp))
	}
	if bd, _ := pat["birthDate"].(string); bd != "" {
		if ts := FormatFHIRToCDATimestamp(bd); ts != "" {
			fmt.Fprintf(buf, `        <birthTime value="%s"/>`+"\n", escAttr(ts))
		}
	}
	if ms, ok := pat["maritalStatus"].(map[string]any); ok {
		writeCDACodedElement(buf, "        ", "maritalStatusCode", ms, "2.16.840.1.113883.5.2")
	}
	writeRaceAndEthnicityFromPatient(buf, pat)
	if comms, ok := pat["communication"].([]any); ok {
		for _, c := range comms {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			langCode := firstCodingCode(cm["language"])
			if langCode != "" {
				buf.WriteString("        <languageCommunication>\n")
				fmt.Fprintf(buf, `          <languageCode code="%s"/>`+"\n", escAttr(langCode))
				if pref, ok := cm["preferred"].(bool); ok && pref {
					buf.WriteString(`          <preferenceInd value="true"/>` + "\n")
				}
				buf.WriteString("        </languageCommunication>\n")
			}
		}
	}
	if decDT, _ := pat["deceasedDateTime"].(string); decDT != "" {
		if ts := FormatFHIRToCDATimestamp(decDT); ts != "" {
			buf.WriteString(`        <sdtc:deceasedInd value="true"/>` + "\n")
			fmt.Fprintf(buf, `        <sdtc:deceasedTime value="%s"/>`+"\n", escAttr(ts))
		}
	} else if decBool, ok := pat["deceasedBoolean"].(bool); ok && decBool {
		buf.WriteString(`        <sdtc:deceasedInd value="true"/>` + "\n")
	}
	buf.WriteString("      </patient>\n")
	if providerOrgName != "" {
		buf.WriteString("      <providerOrganization>\n")
		buf.WriteString(`        <id root="2.16.840.1.113883.4.6"/>` + "\n")
		fmt.Fprintf(buf, "        <name>%s</name>\n", escText(providerOrgName))
		buf.WriteString("      </providerOrganization>\n")
	}
	buf.WriteString("    </patientRole>\n  </recordTarget>\n")
}

func writeRaceAndEthnicityFromPatient(buf *bytes.Buffer, pat map[string]any) {
	exts, _ := pat["extension"].([]any)
	var wroteRace, wroteEth bool
	for _, rawExt := range exts {
		em, ok := rawExt.(map[string]any)
		if !ok {
			continue
		}
		urlStr, _ := em["url"].(string)
		subExts, _ := em["extension"].([]any)
		switch urlStr {
		case "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race":
			for _, sub := range subExts {
				sm, ok := sub.(map[string]any)
				if !ok {
					continue
				}
				vc, ok := sm["valueCoding"].(map[string]any)
				if !ok {
					continue
				}
				code, _ := vc["code"].(string)
				disp, _ := vc["display"].(string)
				if code == "" {
					continue
				}
				tag := "raceCode"
				if wroteRace {
					tag = "sdtc:raceCode"
				}
				wroteRace = true
				fmt.Fprintf(buf, `        <%s code="%s" codeSystem="2.16.840.1.113883.6.238" displayName="%s"/>`+"\n", tag, escAttr(code), escAttr(disp))
			}
		case "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity":
			for _, sub := range subExts {
				sm, ok := sub.(map[string]any)
				if !ok {
					continue
				}
				vc, ok := sm["valueCoding"].(map[string]any)
				if !ok {
					continue
				}
				code, _ := vc["code"].(string)
				disp, _ := vc["display"].(string)
				if code == "" {
					continue
				}
				tag := "ethnicGroupCode"
				if wroteEth {
					tag = "sdtc:ethnicGroupCode"
				}
				wroteEth = true
				fmt.Fprintf(buf, `        <%s code="%s" codeSystem="2.16.840.1.113883.6.238" displayName="%s"/>`+"\n", tag, escAttr(code), escAttr(disp))
			}
		}
	}
	if !wroteRace {
		buf.WriteString(`        <raceCode nullFlavor="UNK"/>` + "\n")
	}
	if !wroteEth {
		buf.WriteString(`        <ethnicGroupCode nullFlavor="UNK"/>` + "\n")
	}
}

func writeCCDAAuthor(buf *bytes.Buffer, prac map[string]any, fallbackAuthorName, orgName string, now time.Time) {
	buf.WriteString("  <author>\n")
	fmt.Fprintf(buf, `    <time value="%s"/>`+"\n", escAttr(FormatFHIRToCDATimestamp(now.Format(time.RFC3339))))
	buf.WriteString("    <assignedAuthor>\n")
	var npi string
	if prac != nil {
		if ids, ok := prac["identifier"].([]any); ok {
			for _, rawID := range ids {
				idm, ok := rawID.(map[string]any)
				if !ok {
					continue
				}
				if sys, _ := idm["system"].(string); strings.TrimSpace(sys) == "http://hl7.org/fhir/sid/us-npi" {
					if val, _ := idm["value"].(string); strings.TrimSpace(val) != "" {
						npi = strings.TrimSpace(val)
						break
					}
				}
			}
		}
	}
	if npi != "" {
		fmt.Fprintf(buf, `      <id root="2.16.840.1.113883.4.6" extension="%s"/>`+"\n", escAttr(npi))
	} else {
		buf.WriteString(`      <id root="2.16.840.1.113883.4.6" nullFlavor="NI"/>` + "\n")
	}
	buf.WriteString("      <assignedPerson>\n")
	if prac != nil {
		if names, ok := prac["name"].([]any); ok && len(names) > 0 {
			if nm, ok := names[0].(map[string]any); ok {
				writeCDAName(buf, "        ", nm)
			}
		} else {
			fmt.Fprintf(buf, "        <name><given>%s</given></name>\n", escText(fallbackAuthorName))
		}
	} else {
		fmt.Fprintf(buf, "        <name><given>%s</given></name>\n", escText(fallbackAuthorName))
	}
	buf.WriteString("      </assignedPerson>\n")
	if orgName != "" {
		buf.WriteString("      <representedOrganization>\n")
		fmt.Fprintf(buf, "        <name>%s</name>\n", escText(orgName))
		buf.WriteString("      </representedOrganization>\n")
	}
	buf.WriteString("    </assignedAuthor>\n  </author>\n")
}
