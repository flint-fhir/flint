package hl7v2

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func mapHL7Gender(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "M", "MALE":
		return "male"
	case "F", "FEMALE":
		return "female"
	case "O", "OTHER":
		return "other"
	case "U", "A", "N", "UNK", "UNKNOWN":
		return "unknown"
	default:
		return ""
	}
}

func mapMaritalStatus(code string) string {
	switch code {
	case "S":
		return "S"
	case "M":
		return "M"
	case "D":
		return "D"
	case "W":
		return "W"
	case "A":
		return "A"
	case "L":
		return "L"
	case "P":
		return "P"
	case "U":
		return "UNK"
	default:
		return ""
	}
}

func mapPatientClass(pv1Class, trigger string) (code, display string) {
	switch pv1Class {
	case "I":
		return "IMP", "inpatient encounter"
	case "O":
		return "AMB", "ambulatory"
	case "E":
		return "EMER", "emergency"
	case "P":
		return "PRENC", "pre-admission"
	case "R":
		return "IMP", "recurring inpatient"
	case "H":
		return "HH", "home health"
	}
	if trigger == "A01" || trigger == "A03" {
		return "IMP", "inpatient encounter"
	}
	return "AMB", "ambulatory"
}

func mapOBRStatus(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "F":
		return "final"
	case "P", "R", "S":
		return "preliminary"
	case "C", "M":
		return "corrected"
	case "X":
		return "cancelled"
	case "I", "O", "A":
		return "registered"
	default:
		return "final"
	}
}

func mapOBXStatus(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "F":
		return "final"
	case "P", "R", "S":
		return "preliminary"
	case "C":
		return "corrected"
	case "A":
		return "amended"
	case "X", "D":
		return "cancelled"
	case "W":
		return "entered-in-error"
	case "I", "O":
		return "registered"
	default:
		return "final"
	}
}

func mapORMOrderStatus(orderCtrl, orderStatus string) string {
	switch orderCtrl {
	case "CA", "DC", "OC":
		return "revoked"
	case "HD", "OH":
		return "on-hold"
	}
	switch orderStatus {
	case "CA", "DC":
		return "revoked"
	case "HD":
		return "on-hold"
	case "CM":
		return "completed"
	case "ER":
		return "entered-in-error"
	default:
		return "active"
	}
}

func mapOrderPriority(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "S", "STAT":
		return "stat"
	case "A", "ASAP":
		return "asap"
	case "T", "P", "U", "URGENT":
		return "urgent"
	case "R", "ROUTINE":
		return "routine"
	default:
		return ""
	}
}

func extractOrderKey(orc, obr *Segment, fallback string, seq int) string {
	var placer, filler string
	if obr != nil {
		placer = strings.TrimSpace(obr.Val(2, 1))
		filler = strings.TrimSpace(obr.Val(3, 1))
	}
	if orc != nil {
		if filler == "" {
			filler = strings.TrimSpace(orc.Val(3, 1))
		}
		if placer == "" {
			placer = strings.TrimSpace(orc.Val(2, 1))
		}
	}
	if filler != "" {
		return "filler:" + filler
	}
	if placer != "" {
		return "placer:" + placer
	}
	if fallback == "" {
		return ""
	}
	return fmt.Sprintf("%s:ord:%d", fallback, seq)
}

func buildOrderIdentifiers(orc, obr *Segment, sysPrefix string) []any {
	var out []any
	var placer, placerAuth, filler, fillerAuth string
	if obr != nil {
		placer = strings.TrimSpace(obr.Val(2, 1))
		placerAuth = firstNonEmptyStr(obr.Val(2, 3), obr.Val(2, 2))
		filler = strings.TrimSpace(obr.Val(3, 1))
		fillerAuth = firstNonEmptyStr(obr.Val(3, 3), obr.Val(3, 2))
	}
	if orc != nil {
		if placer == "" {
			placer = strings.TrimSpace(orc.Val(2, 1))
			placerAuth = firstNonEmptyStr(orc.Val(2, 3), orc.Val(2, 2))
		}
		if filler == "" {
			filler = strings.TrimSpace(orc.Val(3, 1))
			fillerAuth = firstNonEmptyStr(orc.Val(3, 3), orc.Val(3, 2))
		}
	}
	if placer != "" {
		out = append(out, map[string]any{
			"system": normalizeAssigningAuthority(placerAuth, sysPrefix+"/placer-order"),
			"value":  placer,
			"type": map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
						"code":   "PLAC",
					},
				},
			},
		})
	}
	if filler != "" {
		out = append(out, map[string]any{
			"system": normalizeAssigningAuthority(fillerAuth, sysPrefix+"/filler-order"),
			"value":  filler,
			"type": map[string]any{
				"coding": []any{
					map[string]any{
						"system": "http://terminology.hl7.org/CodeSystem/v2-0203",
						"code":   "FILL",
					},
				},
			},
		})
	}
	return out
}

func applyUCUMUnits(q map[string]any, code, text string) {
	uText := firstNonEmptyStr(text, code)
	if uText != "" {
		q["unit"] = uText
	}
	if code != "" {
		q["system"] = "http://unitsofmeasure.org"
		q["code"] = code
	}
}

func parseReferenceRange(raw string, unitField Field) map[string]any {
	out := map[string]any{"text": raw}
	uCode := strings.TrimSpace(unitField.Comp(1))
	uText := firstNonEmptyStr(strings.TrimSpace(unitField.Comp(2)), uCode)
	// Handle "low-high" or "low - high"
	if idx := strings.IndexByte(raw[min(1, len(raw)):], '-'); idx >= 0 {
		splitAt := idx + 1
		left := strings.TrimSpace(raw[:splitAt])
		right := strings.TrimSpace(raw[splitAt+1:])
		lVal, errL := strconv.ParseFloat(left, 64)
		rVal, errR := strconv.ParseFloat(right, 64)
		if errL == nil && errR == nil {
			lowQ := map[string]any{"value": lVal}
			highQ := map[string]any{"value": rVal}
			applyUCUMUnits(lowQ, uCode, uText)
			applyUCUMUnits(highQ, uCode, uText)
			out["low"] = lowQ
			out["high"] = highQ
		}
	}
	return out
}

func splitLeadingComparator(s string) (comp string, num string) {
	for _, p := range []string{"<=", ">=", "<", ">"} {
		if strings.HasPrefix(s, p) {
			return p, strings.TrimSpace(s[len(p):])
		}
	}
	return "", s
}

func extractSingleNTE(nte *Segment) string {
	if nte == nil {
		return ""
	}
	var parts []string
	for _, rep := range nte.Field(3).Repetitions {
		if v := strings.TrimSpace(rep.Value()); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}

func joinNTEText(ntes []*Segment) string {
	var parts []string
	for _, nte := range ntes {
		if t := extractSingleNTE(nte); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

func formatHL7DateTime(raw string) (string, bool) {
	return ParseTimestamp(raw, false)
}

func formatHL7Instant(raw string) (string, bool) {
	dt, ok := ParseTimestamp(raw, false)
	if !ok {
		return "", false
	}
	if len(dt) == 10 {
		return dt + "T00:00:00Z", true
	}
	if len(dt) == 7 {
		return dt + "-01T00:00:00Z", true
	}
	if len(dt) == 4 {
		return dt + "-01-01T00:00:00Z", true
	}
	return dt, true
}

func formatHL7InstantOrFallback(raw string, fallback time.Time) string {
	if inst, ok := formatHL7Instant(raw); ok {
		return inst
	}
	return fallback.UTC().Format(time.RFC3339)
}

func formatHL7Time(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 4 || !isAllDigits(s[:4]) {
		return ""
	}
	hh := s[:2]
	mm := s[2:4]
	if atoi2(hh) > 23 || atoi2(mm) > 59 {
		return ""
	}
	ss := "00"
	if len(s) >= 6 && isAllDigits(s[4:6]) {
		if atoi2(s[4:6]) <= 59 {
			ss = s[4:6]
		}
	}
	return hh + ":" + mm + ":" + ss
}

func normalizeLanguageBCP47(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "eng", "en":
		return "en"
	case "spa", "es":
		return "es"
	case "fra", "fre", "fr":
		return "fr"
	case "zho", "chi", "zh":
		return "zh"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func isOID(s string) bool {
	if len(s) < 3 || !strings.Contains(s, ".") {
		return false
	}
	if s[0] < '0' || s[0] > '2' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '.' && (s[i] < '0' || s[i] > '9') {
			return false
		}
	}
	return !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..")
}

func v2EventDisplay(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "A01":
		return "ADT/ACK - Admit/visit notification"
	case "A03":
		return "ADT/ACK -  Discharge/end visit"
	case "A04":
		return "ADT/ACK -  Register a patient"
	case "A08":
		return "ADT/ACK -  Update patient information"
	case "O01":
		return "ORM - Order message (also RDE, RDS, RGV, RAS)"
	case "R01":
		return "ORU/ACK - Unsolicited transmission of an observation message"
	case "V04":
		return "VXU - Unsolicited vaccination record update"
	default:
		return ""
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
