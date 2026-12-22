package ccda

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

func writeSectionStart(buf *bytes.Buffer, baseTpl, entryTpl, loincCode, loincDisp, title string, isEmpty bool) {
	if isEmpty {
		buf.WriteString("    <component>\n      <section nullFlavor=\"NI\">\n")
	} else {
		buf.WriteString("    <component>\n      <section>\n")
	}
	fmt.Fprintf(buf, `        <templateId root="%s"/>`+"\n", baseTpl)
	fmt.Fprintf(buf, `        <templateId root="%s"/>`+"\n", entryTpl)
	fmt.Fprintf(buf, `        <templateId root="%s" extension="2015-08-01"/>`+"\n", entryTpl)
	fmt.Fprintf(buf, `        <code code="%s" codeSystem="2.16.840.1.113883.6.1" codeSystemName="LOINC" displayName="%s"/>`+"\n", loincCode, escAttr(loincDisp))
	fmt.Fprintf(buf, `        <title>%s</title>`+"\n", escText(title))
}

func writeCDACodedElement(buf *bytes.Buffer, indent, tag string, raw any, defaultOID string) {
	writeCodedElementInternal(buf, indent, tag, "", raw, defaultOID)
}

func writeCDACodedValue(buf *bytes.Buffer, indent string, raw any, defaultOID string) {
	writeCodedElementInternal(buf, indent, "value", "CD", raw, defaultOID)
}

func writeCodedElementInternal(buf *bytes.Buffer, indent, tag, xsiType string, raw any, defaultOID string) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		fmt.Fprintf(buf, `%s<%s nullFlavor="UNK"/>`+"\n", indent, tag)
		return
	}
	codings, _ := m["coding"].([]any)
	if len(codings) == 0 {
		if xsiType != "" {
			fmt.Fprintf(buf, `%s<%s xsi:type="%s" nullFlavor="OTH"><originalText>%s</originalText></%s>`+"\n",
				indent, tag, xsiType, escText(strVal(m["text"])), tag)
		} else {
			fmt.Fprintf(buf, `%s<%s nullFlavor="OTH"><originalText>%s</originalText></%s>`+"\n",
				indent, tag, escText(strVal(m["text"])), tag)
		}
		return
	}
	c0, _ := codings[0].(map[string]any)
	code := strVal(c0["code"])
	sysURI := strVal(c0["system"])
	disp := strVal(c0["display"])
	oid, sysName := FHIRSystemToOID(sysURI)
	if oid == "" || !isOID(oid) {
		oid = defaultOID
		if !isOID(oid) {
			oid = "2.16.840.1.113883.19.5"
		}
	}

	fmt.Fprintf(buf, "%s<%s", indent, tag)
	if xsiType != "" {
		fmt.Fprintf(buf, ` xsi:type="%s"`, xsiType)
	}
	if code != "" {
		fmt.Fprintf(buf, ` code="%s"`, escAttr(code))
	}
	if oid != "" {
		fmt.Fprintf(buf, ` codeSystem="%s"`, escAttr(oid))
	}
	if sysName != "" {
		fmt.Fprintf(buf, ` codeSystemName="%s"`, escAttr(sysName))
	}
	if disp != "" {
		fmt.Fprintf(buf, ` displayName="%s"`, escAttr(disp))
	}
	if len(codings) == 1 {
		buf.WriteString("/>\n")
		return
	}
	buf.WriteString(">\n")
	for _, trRaw := range codings[1:] {
		tr, ok := trRaw.(map[string]any)
		if !ok {
			continue
		}
		tCode := strVal(tr["code"])
		tOID, tName := FHIRSystemToOID(strVal(tr["system"]))
		tDisp := strVal(tr["display"])
		if tCode == "" {
			continue
		}
		if tOID == "" || !isOID(tOID) {
			tOID = firstStr(defaultOID, "2.16.840.1.113883.19.5")
		}
		fmt.Fprintf(buf, `%s  <translation code="%s" codeSystem="%s"`, indent, escAttr(tCode), escAttr(tOID))
		if tName != "" {
			fmt.Fprintf(buf, ` codeSystemName="%s"`, escAttr(tName))
		}
		if tDisp != "" {
			fmt.Fprintf(buf, ` displayName="%s"`, escAttr(tDisp))
		}
		buf.WriteString("/>\n")
	}
	fmt.Fprintf(buf, "%s</%s>\n", indent, tag)
}

func writeObservationCDAValue(buf *bytes.Buffer, indent string, obs map[string]any) {
	if vq, ok := obs["valueQuantity"].(map[string]any); ok {
		valStr := numString(vq["value"])
		unitStr := firstStr(strVal(vq["code"]), strVal(vq["unit"]), "1")
		if valStr != "" {
			fmt.Fprintf(buf, `%s<value xsi:type="PQ" value="%s" unit="%s"/>`+"\n", indent, escAttr(valStr), escAttr(unitStr))
			return
		}
	}
	if vcc, ok := obs["valueCodeableConcept"].(map[string]any); ok {
		writeCDACodedValue(buf, indent, vcc, "2.16.840.1.113883.6.96")
		return
	}
	if vs, ok := obs["valueString"].(string); ok && vs != "" {
		fmt.Fprintf(buf, `%s<value xsi:type="ST">%s</value>`+"\n", indent, escText(vs))
		return
	}
	fmt.Fprintf(buf, `%s<value xsi:type="ST" nullFlavor="UNK"/>`+"\n", indent)
}

func writeDoseQuantityEl(buf *bytes.Buffer, indent string, dq map[string]any) bool {
	valStr := numString(dq["value"])
	if valStr == "" {
		return false
	}
	unit := firstStr(strVal(dq["code"]), strVal(dq["unit"]))
	if unit != "" {
		fmt.Fprintf(buf, `%s<doseQuantity value="%s" unit="%s"/>`+"\n", indent, escAttr(valStr), escAttr(unit))
		return true
	}
	fmt.Fprintf(buf, `%s<doseQuantity value="%s"/>`+"\n", indent, escAttr(valStr))
	return true
}

func writeReferenceRangeEl(buf *bytes.Buffer, indent string, rrm map[string]any) {
	buf.WriteString(indent + "<referenceRange>\n" + indent + "  <observationRange>\n")
	if txt := strVal(rrm["text"]); txt != "" {
		fmt.Fprintf(buf, "%s    <text>%s</text>\n", indent, escText(txt))
	}
	low, _ := rrm["low"].(map[string]any)
	high, _ := rrm["high"].(map[string]any)
	if low != nil || high != nil {
		buf.WriteString(indent + `    <value xsi:type="IVL_PQ">` + "\n")
		if low != nil {
			if lVal := numString(low["value"]); lVal != "" {
				lUnit := firstStr(strVal(low["code"]), strVal(low["unit"]), "1")
				fmt.Fprintf(buf, `%s      <low value="%s" unit="%s"/>`+"\n", indent, escAttr(lVal), escAttr(lUnit))
			}
		}
		if high != nil {
			if hVal := numString(high["value"]); hVal != "" {
				hUnit := firstStr(strVal(high["code"]), strVal(high["unit"]), "1")
				fmt.Fprintf(buf, `%s      <high value="%s" unit="%s"/>`+"\n", indent, escAttr(hVal), escAttr(hUnit))
			}
		}
		buf.WriteString(indent + "    </value>\n")
	}
	buf.WriteString(indent + "  </observationRange>\n" + indent + "</referenceRange>\n")
}

func writeIntervalEffectiveTime(buf *bytes.Buffer, indent, startRaw, endRaw string) {
	writeEffectiveTimeInterval(buf, indent, "", startRaw, endRaw)
}

func writeIVLTSEffectiveTime(buf *bytes.Buffer, indent, startRaw, endRaw string) {
	writeEffectiveTimeInterval(buf, indent, "IVL_TS", startRaw, endRaw)
}

func writeEffectiveTimeInterval(buf *bytes.Buffer, indent, xsiType, startRaw, endRaw string) {
	sTS := FormatFHIRToCDATimestamp(startRaw)
	eTS := FormatFHIRToCDATimestamp(endRaw)
	if xsiType != "" {
		fmt.Fprintf(buf, `%s<effectiveTime xsi:type="%s">`+"\n", indent, xsiType)
	} else {
		fmt.Fprintf(buf, "%s<effectiveTime>\n", indent)
	}
	if sTS != "" {
		fmt.Fprintf(buf, `%s  <low value="%s"/>`+"\n", indent, escAttr(sTS))
	} else {
		fmt.Fprintf(buf, `%s  <low nullFlavor="UNK"/>`+"\n", indent)
	}
	if eTS != "" {
		fmt.Fprintf(buf, `%s  <high value="%s"/>`+"\n", indent, escAttr(eTS))
	}
	fmt.Fprintf(buf, "%s</effectiveTime>\n", indent)
}

func writeCDAName(buf *bytes.Buffer, indent string, nm map[string]any) {
	useAttr := ""
	if strVal(nm["use"]) == "official" {
		useAttr = ` use="L"`
	}
	fmt.Fprintf(buf, "%s<name%s>\n", indent, useAttr)
	if givens, ok := nm["given"].([]any); ok {
		for _, g := range givens {
			if gs := strVal(g); gs != "" {
				fmt.Fprintf(buf, "%s  <given>%s</given>\n", indent, escText(gs))
			}
		}
	}
	if fam := strVal(nm["family"]); fam != "" {
		fmt.Fprintf(buf, "%s  <family>%s</family>\n", indent, escText(fam))
	}
	if prefs, ok := nm["prefix"].([]any); ok {
		for _, p := range prefs {
			if ps := strVal(p); ps != "" {
				fmt.Fprintf(buf, "%s  <prefix>%s</prefix>\n", indent, escText(ps))
			}
		}
	}
	if suffs, ok := nm["suffix"].([]any); ok {
		for _, s := range suffs {
			if ss := strVal(s); ss != "" {
				fmt.Fprintf(buf, "%s  <suffix>%s</suffix>\n", indent, escText(ss))
			}
		}
	}
	fmt.Fprintf(buf, "%s</name>\n", indent)
}

func writeCDAAd(buf *bytes.Buffer, indent string, am map[string]any) {
	useAttr := ` use="HP"`
	if strVal(am["use"]) == "work" {
		useAttr = ` use="WP"`
	}
	fmt.Fprintf(buf, "%s<addr%s>\n", indent, useAttr)
	if lines, ok := am["line"].([]any); ok {
		for _, l := range lines {
			if ls := strVal(l); ls != "" {
				fmt.Fprintf(buf, "%s  <streetAddressLine>%s</streetAddressLine>\n", indent, escText(ls))
			}
		}
	}
	for _, pair := range [][2]string{{"city", "city"}, {"state", "state"}, {"postalCode", "postalCode"}, {"country", "country"}} {
		if v := strVal(am[pair[0]]); v != "" {
			fmt.Fprintf(buf, "%s  <%s>%s</%s>\n", indent, pair[1], escText(v), pair[1])
		}
	}
	fmt.Fprintf(buf, "%s</addr>\n", indent)
}

func writeCDATel(buf *bytes.Buffer, indent string, tm map[string]any) {
	val := strVal(tm["value"])
	if val == "" {
		return
	}
	sys := strings.ToLower(strVal(tm["system"]))
	prefix := "tel:"
	if sys == "email" {
		prefix = "mailto:"
	}
	useCode := "HP"
	if strVal(tm["use"]) == "work" {
		useCode = "WP"
	} else if strVal(tm["use"]) == "mobile" {
		useCode = "MC"
	}
	fmt.Fprintf(buf, `%s<telecom value="%s%s" use="%s"/>`+"\n", indent, prefix, escAttr(val), useCode)
}

func isVitalObservation(obs map[string]any) bool {
	if cats, ok := obs["category"].([]any); ok {
		for _, c := range cats {
			if firstCodingCode(c) == "vital-signs" {
				return true
			}
		}
	}
	return vitalSignLOINCs[firstCodingCode(obs["code"])]
}

func fhirGenderToCDA(g string) (code, display string) {
	switch strings.ToLower(strings.TrimSpace(g)) {
	case "male":
		return "M", "Male"
	case "female":
		return "F", "Female"
	default:
		return "UN", "Undifferentiated"
	}
}

func firstCodingCode(raw any) string {
	m, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	codings, _ := m["coding"].([]any)
	if len(codings) == 0 {
		return ""
	}
	c0, _ := codings[0].(map[string]any)
	return strVal(c0["code"])
}

func displayForCC(raw any) string {
	m, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	if txt := strVal(m["text"]); txt != "" {
		return txt
	}
	codings, _ := m["coding"].([]any)
	if len(codings) > 0 {
		if c0, ok := codings[0].(map[string]any); ok {
			return firstStr(strVal(c0["display"]), strVal(c0["code"]))
		}
	}
	return ""
}

func obsValueSummary(obs map[string]any) string {
	if vq, ok := obs["valueQuantity"].(map[string]any); ok {
		return strings.TrimSpace(numString(vq["value"]) + " " + strVal(vq["unit"]))
	}
	if vcc, ok := obs["valueCodeableConcept"].(map[string]any); ok {
		return displayForCC(vcc)
	}
	return strVal(obs["valueString"])
}

func firstReactionDisplay(al map[string]any) string {
	rxns, _ := al["reaction"].([]any)
	if len(rxns) == 0 {
		return ""
	}
	r0, _ := rxns[0].(map[string]any)
	manifs, _ := r0["manifestation"].([]any)
	if len(manifs) == 0 {
		return ""
	}
	return displayForCC(manifs[0])
}

func firstEncounterDisplay(enc map[string]any) string {
	if types, ok := enc["type"].([]any); ok && len(types) > 0 {
		return displayForCC(types[0])
	}
	if cls, ok := enc["class"].(map[string]any); ok {
		return firstStr(strVal(cls["display"]), strVal(cls["code"]))
	}
	return "Encounter"
}

func periodStart(raw any) string {
	if p, ok := raw.(map[string]any); ok {
		return strVal(p["start"])
	}
	return ""
}

func periodEnd(raw any) string {
	if p, ok := raw.(map[string]any); ok {
		return strVal(p["end"])
	}
	return ""
}

func numString(v any) string {
	switch tv := v.(type) {
	case float64:
		return strconv.FormatFloat(tv, 'f', -1, 64)
	case int:
		return strconv.Itoa(tv)
	case int64:
		return strconv.FormatInt(tv, 10)
	case string:
		return strings.TrimSpace(tv)
	default:
		if v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
}

func strVal(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func escText(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func escAttr(s string) string {
	return escText(s)
}
