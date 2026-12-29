package ccda

import (
	"bytes"
	"fmt"
	"time"
)

func writeProblemsSection(buf *bytes.Buffer, conditions []*map[string]any) {
	writeSectionStart(buf, SectionProblems, SectionProblemsEntries, "11450-4", "Problem List", "Problems", len(conditions) == 0)
	if len(conditions) == 0 {
		buf.WriteString("        <text><paragraph>No known active problems recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Condition</th><th>Status</th><th>Onset</th></tr></thead><tbody>\n")
	for _, cPtr := range conditions {
		c := *cPtr
		label := displayForCC(c["code"])
		st := firstCodingCode(c["clinicalStatus"])
		onset, _ := c["onsetDateTime"].(string)
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n", escText(label), escText(st), escText(onset))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, cPtr := range conditions {
		c := *cPtr
		idStr, _ := c["id"].(string)
		if idStr == "" {
			idStr = fmt.Sprintf("prob-%d", idx+1)
		}
		st := firstCodingCode(c["clinicalStatus"])
		actStatus := "active"
		if st == "resolved" || st == "inactive" {
			actStatus = "completed"
		}
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <act classCode=\"ACT\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.3"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.3" extension="2015-08-01"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.3" extension="2024-05-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s-concern"/>`+"\n", escAttr(idStr))
		buf.WriteString(`            <code code="CONC" codeSystem="2.16.840.1.113883.5.6" displayName="Concern"/>` + "\n")
		fmt.Fprintf(buf, `            <statusCode code="%s"/>`+"\n", escAttr(actStatus))
		writeIntervalEffectiveTime(buf, "            ", strVal(c["onsetDateTime"]), strVal(c["abatementDateTime"]))
		buf.WriteString("            <entryRelationship typeCode=\"SUBJ\">\n")
		buf.WriteString("              <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.4"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.4" extension="2015-08-01"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.4" extension="2024-05-01"/>` + "\n")
		fmt.Fprintf(buf, `                <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		buf.WriteString(`                <code code="55607006" codeSystem="2.16.840.1.113883.6.96" codeSystemName="SNOMED CT" displayName="Problem"><translation code="75326-9" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="Problem"/></code>` + "\n")
		buf.WriteString(`                <statusCode code="completed"/>` + "\n")
		writeIntervalEffectiveTime(buf, "                ", strVal(c["onsetDateTime"]), strVal(c["abatementDateTime"]))
		writeCDACodedValue(buf, "                ", c["code"], "2.16.840.1.113883.6.96")
		var psCode, psDisp string
		switch st {
		case "active", "recurrence", "relapse":
			psCode, psDisp = "55561003", "Active"
		case "inactive", "remission":
			psCode, psDisp = "73425007", "Inactive"
		case "resolved":
			psCode, psDisp = "413322009", "Resolved"
		}
		if psCode != "" {
			buf.WriteString("                <entryRelationship typeCode=\"REFR\">\n")
			buf.WriteString("                  <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
			buf.WriteString(`                    <templateId root="2.16.840.1.113883.10.20.22.4.6"/>` + "\n")
			buf.WriteString(`                    <code code="33999-4" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="Status"/>` + "\n")
			buf.WriteString(`                    <statusCode code="completed"/>` + "\n")
			fmt.Fprintf(buf, `                    <value xsi:type="CD" code="%s" codeSystem="2.16.840.1.113883.6.96" codeSystemName="SNOMED CT" displayName="%s"/>`+"\n", psCode, psDisp)
			buf.WriteString("                  </observation>\n")
			buf.WriteString("                </entryRelationship>\n")
		}
		buf.WriteString("              </observation>\n            </entryRelationship>\n          </act>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}

func writeAllergiesSection(buf *bytes.Buffer, allergies []*map[string]any) {
	writeSectionStart(buf, SectionAllergies, SectionAllergiesEntries, "48765-2", "Allergies and adverse reactions Document", "Allergies and Intolerances", len(allergies) == 0)
	if len(allergies) == 0 {
		buf.WriteString("        <text><paragraph>No known allergies recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Substance</th><th>Criticality</th><th>Reaction</th></tr></thead><tbody>\n")
	for _, aPtr := range allergies {
		a := *aPtr
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(displayForCC(a["code"])), escText(strVal(a["criticality"])), escText(firstReactionDisplay(a)))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, aPtr := range allergies {
		a := *aPtr
		idStr, _ := a["id"].(string)
		if idStr == "" {
			idStr = fmt.Sprintf("allergy-%d", idx+1)
		}
		st := firstCodingCode(a["clinicalStatus"])
		actStatus := "active"
		if st == "inactive" || st == "resolved" {
			actStatus = "completed"
		}
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <act classCode=\"ACT\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.30"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.30" extension="2015-08-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s-concern"/>`+"\n", escAttr(idStr))
		buf.WriteString(`            <code code="CONC" codeSystem="2.16.840.1.113883.5.6"/>` + "\n")
		fmt.Fprintf(buf, `            <statusCode code="%s"/>`+"\n", escAttr(actStatus))
		writeIntervalEffectiveTime(buf, "            ", strVal(a["onsetDateTime"]), "")
		buf.WriteString("            <entryRelationship typeCode=\"SUBJ\">\n")
		buf.WriteString("              <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.7"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.7" extension="2014-06-09"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.24.3.90" extension="2014-06-09"/>` + "\n")
		fmt.Fprintf(buf, `                <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		buf.WriteString(`                <code code="ASSERTION" codeSystem="2.16.840.1.113883.5.4"/>` + "\n")
		buf.WriteString(`                <statusCode code="completed"/>` + "\n")
		writeIntervalEffectiveTime(buf, "                ", strVal(a["onsetDateTime"]), "")

		catCode, catDisp := "420134006", "Propensity to adverse reaction (finding)"
		if cats, ok := a["category"].([]any); ok && len(cats) > 0 {
			switch strVal(cats[0]) {
			case "medication":
				catCode, catDisp = "416098002", "Allergy to drug (finding)"
			case "food":
				catCode, catDisp = "414285001", "Allergy to food (finding)"
			case "environment":
				catCode, catDisp = "426232007", "Environmental allergy (finding)"
			}
		}
		fmt.Fprintf(buf, `                <value xsi:type="CD" code="%s" codeSystem="2.16.840.1.113883.6.96" displayName="%s"/>`+"\n", catCode, escAttr(catDisp))
		buf.WriteString("                <participant typeCode=\"CSM\">\n                  <participantRole classCode=\"MANU\">\n                    <playingEntity classCode=\"MMAT\">\n")
		writeCDACodedElement(buf, "                      ", "code", a["code"], "2.16.840.1.113883.6.88")
		buf.WriteString("                    </playingEntity>\n                  </participantRole>\n                </participant>\n")

		if crit := strVal(a["criticality"]); crit != "" {
			ccCode, ccDisp := "CRITL", "Low Criticality"
			if crit == "high" {
				ccCode, ccDisp = "CRITH", "High Criticality"
			}
			buf.WriteString("                <entryRelationship typeCode=\"SUBJ\" inversionInd=\"true\">\n                  <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
			buf.WriteString(`                    <templateId root="2.16.840.1.113883.10.20.22.4.145"/>` + "\n")
			buf.WriteString(`                    <code code="82606-5" codeSystem="2.16.840.1.113883.6.1" displayName="Criticality"/>` + "\n")
			buf.WriteString(`                    <statusCode code="completed"/>` + "\n")
			fmt.Fprintf(buf, `                    <value xsi:type="CD" code="%s" codeSystem="2.16.840.1.113883.5.1063" displayName="%s"/>`+"\n", ccCode, ccDisp)
			buf.WriteString("                  </observation>\n                </entryRelationship>\n")
		}
		if rxns, ok := a["reaction"].([]any); ok && len(rxns) > 0 {
			if rxn, ok := rxns[0].(map[string]any); ok {
				if manifs, ok := rxn["manifestation"].([]any); ok && len(manifs) > 0 {
					buf.WriteString("                <entryRelationship typeCode=\"MFST\" inversionInd=\"true\">\n                  <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
					buf.WriteString(`                    <templateId root="2.16.840.1.113883.10.20.22.4.9"/>` + "\n")
					buf.WriteString(`                    <code code="ASSERTION" codeSystem="2.16.840.1.113883.5.4"/>` + "\n")
					buf.WriteString(`                    <statusCode code="completed"/>` + "\n")
					writeCDACodedValue(buf, "                    ", manifs[0], "2.16.840.1.113883.6.96")
					if sev := strVal(rxn["severity"]); sev != "" {
						sCode, sDisp := "255604002", "Mild"
						switch sev {
						case "severe":
							sCode, sDisp = "24484000", "Severe"
						case "moderate":
							sCode, sDisp = "6736007", "Moderate"
						}
						buf.WriteString("                    <entryRelationship typeCode=\"SUBJ\" inversionInd=\"true\">\n                      <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
						buf.WriteString(`                        <templateId root="2.16.840.1.113883.10.20.22.4.8"/>` + "\n")
						buf.WriteString(`                        <code code="SEV" codeSystem="2.16.840.1.113883.5.4"/>` + "\n")
						buf.WriteString(`                        <statusCode code="completed"/>` + "\n")
						fmt.Fprintf(buf, `                        <value xsi:type="CD" code="%s" codeSystem="2.16.840.1.113883.6.96" displayName="%s"/>`+"\n", sCode, sDisp)
						buf.WriteString("                      </observation>\n                    </entryRelationship>\n")
					}
					buf.WriteString("                  </observation>\n                </entryRelationship>\n")
				}
			}
		}
		var asCode, asDisp string
		switch st {
		case "active":
			asCode, asDisp = "55561003", "Active"
		case "inactive":
			asCode, asDisp = "73425007", "Inactive"
		case "resolved":
			asCode, asDisp = "413322009", "Resolved"
		}
		if asCode != "" {
			buf.WriteString("                <entryRelationship typeCode=\"REFR\">\n                  <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
			buf.WriteString(`                    <templateId root="2.16.840.1.113883.10.20.22.4.28"/>` + "\n")
			buf.WriteString(`                    <code code="33999-4" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="Status"/>` + "\n")
			buf.WriteString(`                    <statusCode code="completed"/>` + "\n")
			fmt.Fprintf(buf, `                    <value xsi:type="CD" code="%s" codeSystem="2.16.840.1.113883.6.96" codeSystemName="SNOMED CT" displayName="%s"/>`+"\n", asCode, asDisp)
			buf.WriteString("                  </observation>\n                </entryRelationship>\n")
		}
		buf.WriteString("              </observation>\n            </entryRelationship>\n          </act>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}

func writeMedicationsSection(buf *bytes.Buffer, meds []*map[string]any) {
	writeSectionStart(buf, SectionMeds, SectionMedsEntries, "10160-0", "History of Medication use Narrative", "Medications", len(meds) == 0)
	if len(meds) == 0 {
		buf.WriteString("        <text><paragraph>No active medications recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Medication</th><th>Status</th><th>Authored</th></tr></thead><tbody>\n")
	for _, mPtr := range meds {
		m := *mPtr
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(displayForCC(m["medicationCodeableConcept"])), escText(strVal(m["status"])), escText(strVal(m["authoredOn"])))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, mPtr := range meds {
		m := *mPtr
		idStr, _ := m["id"].(string)
		if idStr == "" {
			idStr = fmt.Sprintf("med-%d", idx+1)
		}
		cdaStatus := "active"
		switch strVal(m["status"]) {
		case "completed":
			cdaStatus = "completed"
		case "cancelled", "stopped":
			cdaStatus = "aborted"
		}
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <substanceAdministration classCode=\"SBADM\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.16"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.16" extension="2014-06-09"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		fmt.Fprintf(buf, `            <statusCode code="%s"/>`+"\n", escAttr(cdaStatus))
		writeIVLTSEffectiveTime(buf, "            ", strVal(m["authoredOn"]), "")

		wroteDose := false
		if doses, ok := m["dosageInstruction"].([]any); ok && len(doses) > 0 {
			if dm, ok := doses[0].(map[string]any); ok {
				if route, ok := dm["route"].(map[string]any); ok {
					writeCDACodedElement(buf, "            ", "routeCode", route, "2.16.840.1.113883.5.112")
				}
				if drs, ok := dm["doseAndRate"].([]any); ok && len(drs) > 0 {
					if dr0, ok := drs[0].(map[string]any); ok {
						if dq, ok := dr0["doseQuantity"].(map[string]any); ok {
							wroteDose = writeDoseQuantityEl(buf, "            ", dq)
						}
					}
				}
			}
		}
		if !wroteDose {
			buf.WriteString(`            <doseQuantity nullFlavor="UNK"/>` + "\n")
		}

		buf.WriteString("            <consumable>\n              <manufacturedProduct classCode=\"MANU\">\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.23"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.23" extension="2014-06-09"/>` + "\n")
		buf.WriteString("                <manufacturedMaterial>\n")
		writeCDACodedElement(buf, "                  ", "code", m["medicationCodeableConcept"], "2.16.840.1.113883.6.88")
		buf.WriteString("                </manufacturedMaterial>\n              </manufacturedProduct>\n            </consumable>\n")
		buf.WriteString("          </substanceAdministration>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}

func writeImmunizationsSection(buf *bytes.Buffer, immuns []*map[string]any) {
	writeSectionStart(buf, SectionImmunizations, SectionImmunEntries, "11369-6", "History of Immunization Narrative", "Immunizations", len(immuns) == 0)
	if len(immuns) == 0 {
		buf.WriteString("        <text><paragraph>No immunizations recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Vaccine</th><th>Status</th><th>Date</th></tr></thead><tbody>\n")
	for _, iPtr := range immuns {
		im := *iPtr
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(displayForCC(im["vaccineCode"])), escText(strVal(im["status"])), escText(strVal(im["occurrenceDateTime"])))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, iPtr := range immuns {
		im := *iPtr
		idStr, _ := im["id"].(string)
		if idStr == "" {
			idStr = fmt.Sprintf("imm-%d", idx+1)
		}
		negInd := "false"
		if strVal(im["status"]) == "not-done" {
			negInd = "true"
		}
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		fmt.Fprintf(buf, "          <substanceAdministration classCode=\"SBADM\" moodCode=\"EVN\" negationInd=\"%s\">\n", negInd)
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.52"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.52" extension="2015-08-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		buf.WriteString(`            <statusCode code="completed"/>` + "\n")
		if ts := FormatFHIRToCDATimestamp(strVal(im["occurrenceDateTime"])); ts != "" {
			fmt.Fprintf(buf, `            <effectiveTime value="%s"/>`+"\n", escAttr(ts))
		} else {
			buf.WriteString(`            <effectiveTime nullFlavor="UNK"/>` + "\n")
		}
		if route, ok := im["route"].(map[string]any); ok {
			writeCDACodedElement(buf, "            ", "routeCode", route, "2.16.840.1.113883.5.112")
		}
		if dq, ok := im["doseQuantity"].(map[string]any); ok {
			writeDoseQuantityEl(buf, "            ", dq)
		}
		buf.WriteString("            <consumable>\n              <manufacturedProduct classCode=\"MANU\">\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.54"/>` + "\n")
		buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.54" extension="2014-06-09"/>` + "\n")
		buf.WriteString("                <manufacturedMaterial>\n")
		writeCDACodedElement(buf, "                  ", "code", im["vaccineCode"], "2.16.840.1.113883.12.292")
		if lot := strVal(im["lotNumber"]); lot != "" {
			fmt.Fprintf(buf, "                  <lotNumberText>%s</lotNumberText>\n", escText(lot))
		}
		buf.WriteString("                </manufacturedMaterial>\n")
		if mfg, ok := im["manufacturer"].(map[string]any); ok {
			if disp := strVal(mfg["display"]); disp != "" {
				fmt.Fprintf(buf, "                <manufacturerOrganization><name>%s</name></manufacturerOrganization>\n", escText(disp))
			}
		}
		buf.WriteString("              </manufacturedProduct>\n            </consumable>\n")
		buf.WriteString("          </substanceAdministration>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}

func writeResultsSection(buf *bytes.Buffer, reports []*map[string]any, labs []*map[string]any, obsByID map[string]map[string]any, now time.Time) {
	type reportGroup struct {
		dr       map[string]any
		drID     string
		childObs []map[string]any
	}
	usedObs := make(map[string]bool)
	var groups []reportGroup
	for idx, drPtr := range reports {
		dr := *drPtr
		drID, _ := dr["id"].(string)
		if drID == "" {
			drID = fmt.Sprintf("dr-%d", idx+1)
		}
		var childObs []map[string]any
		if resRefs, ok := dr["result"].([]any); ok {
			for _, rr := range resRefs {
				rm, ok := rr.(map[string]any)
				if !ok {
					continue
				}
				ref, _ := rm["reference"].(string)
				if om, exists := obsByID[ref]; exists {
					childObs = append(childObs, om)
					if oid, _ := om["id"].(string); oid != "" {
						usedObs[oid] = true
					}
				}
			}
		}
		if len(childObs) > 0 {
			groups = append(groups, reportGroup{dr: dr, drID: drID, childObs: childObs})
		}
	}

	var unlinked []map[string]any
	for _, oPtr := range labs {
		o := *oPtr
		oid, _ := o["id"].(string)
		if oid == "" || !usedObs[oid] {
			unlinked = append(unlinked, o)
		}
	}

	isEmpty := len(groups) == 0 && len(unlinked) == 0
	writeSectionStart(buf, SectionResults, SectionResultsEntries, "30954-2", "Relevant diagnostic tests/laboratory data Narrative", "Results", isEmpty)
	if isEmpty {
		buf.WriteString("        <text><paragraph>No laboratory results recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}

	buf.WriteString("        <text><table><thead><tr><th>Test</th><th>Value</th><th>Date</th></tr></thead><tbody>\n")
	for _, oPtr := range labs {
		o := *oPtr
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(displayForCC(o["code"])), escText(obsValueSummary(o)), escText(strVal(o["effectiveDateTime"])))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for _, g := range groups {
		dr := g.dr
		drID := g.drID
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <organizer classCode=\"BATTERY\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1" extension="2015-08-01"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1" extension="2023-05-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(drID))
		writeCDACodedElement(buf, "            ", "code", dr["code"], "2.16.840.1.113883.6.1")
		buf.WriteString(`            <statusCode code="completed"/>` + "\n")
		effTS := FormatFHIRToCDATimestamp(firstStr(strVal(dr["effectiveDateTime"]), strVal(dr["issued"]), now.Format(time.RFC3339)))
		fmt.Fprintf(buf, "            <effectiveTime>\n              <low value=\"%s\"/>\n              <high value=\"%s\"/>\n            </effectiveTime>\n", escAttr(effTS), escAttr(effTS))
		for cIdx, co := range g.childObs {
			writeResultComponentObs(buf, co, fmt.Sprintf("%s-obs-%d", drID, cIdx+1))
		}
		buf.WriteString("          </organizer>\n        </entry>\n")
	}

	if len(unlinked) > 0 {
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <organizer classCode=\"BATTERY\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1" extension="2015-08-01"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.1" extension="2023-05-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="lab-battery-unlinked"/>`+"\n")
		buf.WriteString(`            <code code="26436-6" codeSystem="2.16.840.1.113883.6.1" displayName="Laboratory studies (set)"/>` + "\n")
		buf.WriteString(`            <statusCode code="completed"/>` + "\n")
		for idx, o := range unlinked {
			writeResultComponentObs(buf, o, fmt.Sprintf("lab-%d", idx+1))
		}
		buf.WriteString("          </organizer>\n        </entry>\n")
	}

	buf.WriteString("      </section>\n    </component>\n")
}

func writeResultComponentObs(buf *bytes.Buffer, obs map[string]any, fallbackID string) {
	oid := firstStr(strVal(obs["id"]), fallbackID)
	buf.WriteString("            <component>\n              <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
	buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.2"/>` + "\n")
	buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.2" extension="2015-08-01"/>` + "\n")
	buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.2" extension="2023-05-01"/>` + "\n")
	fmt.Fprintf(buf, `                <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(oid))
	writeCDACodedElement(buf, "                ", "code", obs["code"], "2.16.840.1.113883.6.1")
	buf.WriteString(`                <statusCode code="completed"/>` + "\n")
	if ts := FormatFHIRToCDATimestamp(strVal(obs["effectiveDateTime"])); ts != "" {
		fmt.Fprintf(buf, `                <effectiveTime value="%s"/>`+"\n", escAttr(ts))
	} else {
		buf.WriteString(`                <effectiveTime nullFlavor="UNK"/>` + "\n")
	}
	writeObservationCDAValue(buf, "                ", obs)
	if interps, ok := obs["interpretation"].([]any); ok && len(interps) > 0 {
		writeCDACodedElement(buf, "                ", "interpretationCode", interps[0], "2.16.840.1.113883.5.83")
	}
	if rrs, ok := obs["referenceRange"].([]any); ok && len(rrs) > 0 {
		if rrm, ok := rrs[0].(map[string]any); ok {
			writeReferenceRangeEl(buf, "                ", rrm)
		}
	}
	buf.WriteString("              </observation>\n            </component>\n")
}

func writeVitalsSection(buf *bytes.Buffer, vitals []*map[string]any, now time.Time) {
	var flatVitals []map[string]any
	for idx, vPtr := range vitals {
		v := *vPtr
		vid := firstStr(strVal(v["id"]), fmt.Sprintf("vital-%d", idx+1))
		if comps, ok := v["component"].([]any); ok && len(comps) > 0 {
			for cIdx, rawComp := range comps {
				cm, ok := rawComp.(map[string]any)
				if !ok {
					continue
				}
				flatObs := map[string]any{
					"id":                fmt.Sprintf("%s-c%d", vid, cIdx+1),
					"code":              cm["code"],
					"effectiveDateTime": v["effectiveDateTime"],
					"valueQuantity":     cm["valueQuantity"],
					"valueString":       cm["valueString"],
				}
				if hasNumericPQ(flatObs) {
					flatVitals = append(flatVitals, flatObs)
				}
			}
			continue
		}
		if hasNumericPQ(v) {
			flatVitals = append(flatVitals, v)
		}
	}

	writeSectionStart(buf, SectionVitals, SectionVitalsEntries, "8716-3", "Vital signs", "Vital Signs", len(flatVitals) == 0)
	if len(flatVitals) == 0 {
		buf.WriteString("        <text><paragraph>No vital signs recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Vital Sign</th><th>Value</th><th>Date</th></tr></thead><tbody>\n")
	for _, v := range flatVitals {
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(displayForCC(v["code"])), escText(obsValueSummary(v)), escText(strVal(v["effectiveDateTime"])))
	}
	buf.WriteString("        </tbody></table></text>\n")

	buf.WriteString("        <entry typeCode=\"DRIV\">\n")
	buf.WriteString("          <organizer classCode=\"CLUSTER\" moodCode=\"EVN\">\n")
	buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.26"/>` + "\n")
	buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.26" extension="2015-08-01"/>` + "\n")
	buf.WriteString(`            <id root="2.16.840.1.113883.19.5" extension="vitals-panel-1"/>` + "\n")
	buf.WriteString(`            <code code="74728-7" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="Vital signs"><translation code="46680005" codeSystem="2.16.840.1.113883.6.96" codeSystemName="SNOMED CT" displayName="Vital signs"/></code>` + "\n")
	buf.WriteString(`            <statusCode code="completed"/>` + "\n")
	fmt.Fprintf(buf, `            <effectiveTime value="%s"/>`+"\n", escAttr(FormatFHIRToCDATimestamp(now.Format(time.RFC3339))))

	for _, v := range flatVitals {
		writeVitalComponentObs(buf, v)
	}

	buf.WriteString("          </organizer>\n        </entry>\n")
	buf.WriteString("      </section>\n    </component>\n")
}

func hasNumericPQ(obs map[string]any) bool {
	vq, ok := obs["valueQuantity"].(map[string]any)
	if !ok {
		return false
	}
	return numString(vq["value"]) != ""
}

func writeVitalComponentObs(buf *bytes.Buffer, obs map[string]any) {
	oid := firstStr(strVal(obs["id"]), "vital")
	buf.WriteString("            <component>\n              <observation classCode=\"OBS\" moodCode=\"EVN\">\n")
	buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.27"/>` + "\n")
	buf.WriteString(`                <templateId root="2.16.840.1.113883.10.20.22.4.27" extension="2014-06-09"/>` + "\n")
	fmt.Fprintf(buf, `                <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(oid))
	writeCDACodedElement(buf, "                ", "code", obs["code"], "2.16.840.1.113883.6.1")
	buf.WriteString(`                <statusCode code="completed"/>` + "\n")
	if ts := FormatFHIRToCDATimestamp(strVal(obs["effectiveDateTime"])); ts != "" {
		fmt.Fprintf(buf, `                <effectiveTime value="%s"/>`+"\n", escAttr(ts))
	} else {
		buf.WriteString(`                <effectiveTime nullFlavor="UNK"/>` + "\n")
	}
	writeObservationCDAValue(buf, "                ", obs)
	buf.WriteString("              </observation>\n            </component>\n")
}

func writeProceduresSection(buf *bytes.Buffer, procs []*map[string]any) {
	writeSectionStart(buf, SectionProcedures, SectionProcEntries, "47519-4", "History of Procedures Document", "Procedures", len(procs) == 0)
	if len(procs) == 0 {
		buf.WriteString("        <text><paragraph>No procedures recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Procedure</th><th>Date</th></tr></thead><tbody>\n")
	for _, pPtr := range procs {
		p := *pPtr
		dt := firstStr(strVal(p["performedDateTime"]), periodStart(p["performedPeriod"]))
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td></tr>\n", escText(displayForCC(p["code"])), escText(dt))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, pPtr := range procs {
		p := *pPtr
		idStr := firstStr(strVal(p["id"]), fmt.Sprintf("proc-%d", idx+1))
		cdaStatus := "completed"
		negAttr := ""
		switch strVal(p["status"]) {
		case "in-progress":
			cdaStatus = "active"
		case "stopped":
			cdaStatus = "aborted"
		case "not-done":
			cdaStatus = "cancelled"
			negAttr = ` negationInd="true"`
		case "entered-in-error":
			cdaStatus = "nullified"
		}
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		fmt.Fprintf(buf, "          <procedure classCode=\"PROC\" moodCode=\"EVN\"%s>\n", negAttr)
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.14"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.14" extension="2014-06-09"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		writeCDACodedElement(buf, "            ", "code", p["code"], "2.16.840.1.113883.6.96")
		fmt.Fprintf(buf, `            <statusCode code="%s"/>`+"\n", escAttr(cdaStatus))
		if ts := FormatFHIRToCDATimestamp(firstStr(strVal(p["performedDateTime"]), periodStart(p["performedPeriod"]))); ts != "" {
			fmt.Fprintf(buf, `            <effectiveTime value="%s"/>`+"\n", escAttr(ts))
		}
		if sites, ok := p["bodySite"].([]any); ok && len(sites) > 0 {
			writeCDACodedElement(buf, "            ", "targetSiteCode", sites[0], "2.16.840.1.113883.6.96")
		}
		buf.WriteString("          </procedure>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}

func writeEncountersSection(buf *bytes.Buffer, encs []*map[string]any) {
	writeSectionStart(buf, SectionEncounters, SectionEncEntries, "46240-8", "History of hospitalizations+outpatient visits Narrative", "Encounters", len(encs) == 0)
	if len(encs) == 0 {
		buf.WriteString("        <text><paragraph>No encounters recorded.</paragraph></text>\n")
		buf.WriteString("      </section>\n    </component>\n")
		return
	}
	buf.WriteString("        <text><table><thead><tr><th>Encounter</th><th>Start</th><th>End</th></tr></thead><tbody>\n")
	for _, ePtr := range encs {
		e := *ePtr
		fmt.Fprintf(buf, "          <tr><td>%s</td><td>%s</td><td>%s</td></tr>\n",
			escText(firstEncounterDisplay(e)), escText(periodStart(e["period"])), escText(periodEnd(e["period"])))
	}
	buf.WriteString("        </tbody></table></text>\n")

	for idx, ePtr := range encs {
		e := *ePtr
		idStr := firstStr(strVal(e["id"]), fmt.Sprintf("enc-%d", idx+1))
		buf.WriteString("        <entry typeCode=\"DRIV\">\n")
		buf.WriteString("          <encounter classCode=\"ENC\" moodCode=\"EVN\">\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.49"/>` + "\n")
		buf.WriteString(`            <templateId root="2.16.840.1.113883.10.20.22.4.49" extension="2015-08-01"/>` + "\n")
		fmt.Fprintf(buf, `            <id root="2.16.840.1.113883.19.5" extension="%s"/>`+"\n", escAttr(idStr))
		if types, ok := e["type"].([]any); ok && len(types) > 0 {
			writeCDACodedElement(buf, "            ", "code", types[0], "2.16.840.1.113883.6.12")
		} else {
			buf.WriteString(`            <code code="99213" codeSystem="2.16.840.1.113883.6.12" displayName="Office outpatient visit"/>` + "\n")
		}
		writeIntervalEffectiveTime(buf, "            ", periodStart(e["period"]), periodEnd(e["period"]))
		buf.WriteString("          </encounter>\n        </entry>\n")
	}
	buf.WriteString("      </section>\n    </component>\n")
}
