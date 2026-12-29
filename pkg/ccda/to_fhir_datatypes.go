package ccda

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func mapCDToCodeableConcept(cd CD, defaultSystem, fallbackText string) map[string]any {
	var codings []any
	var text string
	addCoding := func(c CD) {
		if strings.TrimSpace(c.Code) == "" || c.NullFlavor != "" {
			return
		}
		sys := defaultSystem
		if strings.TrimSpace(c.CodeSystem) != "" {
			sys = OIDToFHIRSystem(c.CodeSystem)
		}
		cm := map[string]any{
			"system": sys,
			"code":   strings.TrimSpace(c.Code),
		}
		if disp := strings.TrimSpace(c.DisplayName); disp != "" {
			cm["display"] = disp
			if text == "" {
				text = disp
			}
		}
		codings = append(codings, cm)
	}
	addCoding(cd)
	for _, tr := range cd.Translations {
		addCoding(tr)
	}
	if text == "" && cd.OriginalText != nil && strings.TrimSpace(cd.OriginalText.PlainText) != "" {
		text = strings.TrimSpace(cd.OriginalText.PlainText)
	}
	if text == "" {
		text = strings.TrimSpace(cd.DisplayName)
	}
	if text == "" && len(codings) == 0 {
		text = strings.TrimSpace(fallbackText)
	}
	out := map[string]any{}
	if len(codings) > 0 {
		out["coding"] = codings
	}
	if text != "" {
		out["text"] = text
	}
	return out
}

func mapENToHumanName(en EN) map[string]any {
	var family string
	for _, f := range en.Families {
		if t := strings.TrimSpace(f); t != "" {
			family = t
			break
		}
	}
	var givens []any
	for _, g := range en.Givens {
		if t := strings.TrimSpace(g); t != "" {
			givens = append(givens, t)
		}
	}
	if family == "" && len(givens) == 0 {
		return nil
	}
	hn := map[string]any{}
	switch strings.ToUpper(strings.TrimSpace(en.Use)) {
	case "L":
		hn["use"] = "official"
	case "P":
		hn["use"] = "nickname"
	}
	if family != "" {
		hn["family"] = family
	}
	if len(givens) > 0 {
		hn["given"] = givens
	}
	var prefixes []any
	for _, p := range en.Prefixes {
		if t := strings.TrimSpace(p); t != "" {
			prefixes = append(prefixes, t)
		}
	}
	if len(prefixes) > 0 {
		hn["prefix"] = prefixes
	}
	var suffixes []any
	for _, s := range en.Suffixes {
		if t := strings.TrimSpace(s); t != "" {
			suffixes = append(suffixes, t)
		}
	}
	if len(suffixes) > 0 {
		hn["suffix"] = suffixes
	}
	return hn
}

func mapADList(ads []AD) []any {
	var out []any
	for _, a := range ads {
		item := map[string]any{}
		var lines []any
		for _, l := range a.StreetAddressLine {
			if t := strings.TrimSpace(l); t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) > 0 {
			item["line"] = lines
		}
		if t := strings.TrimSpace(a.City); t != "" {
			item["city"] = t
		}
		if t := strings.TrimSpace(a.State); t != "" {
			item["state"] = t
		}
		if t := strings.TrimSpace(a.PostalCode); t != "" {
			item["postalCode"] = t
		}
		if t := strings.TrimSpace(a.Country); t != "" {
			item["country"] = t
		}
		if len(item) == 0 {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(a.Use)) {
		case "H", "HP":
			item["use"] = "home"
		case "WP":
			item["use"] = "work"
		}
		out = append(out, item)
	}
	return out
}

func mapTELList(tels []TEL) []any {
	var out []any
	for _, t := range tels {
		val := strings.TrimSpace(t.Value)
		if val == "" || t.NullFlavor != "" {
			continue
		}
		sys := "phone"
		lower := strings.ToLower(val)
		switch {
		case strings.HasPrefix(lower, "tel:"):
			val = strings.TrimSpace(val[4:])
		case strings.HasPrefix(lower, "mailto:"):
			sys = "email"
			val = strings.TrimSpace(val[7:])
		case strings.Contains(val, "@"):
			sys = "email"
		}
		if val == "" {
			continue
		}
		cp := map[string]any{"system": sys, "value": val}
		switch strings.ToUpper(strings.TrimSpace(t.Use)) {
		case "H", "HP":
			cp["use"] = "home"
		case "WP":
			cp["use"] = "work"
		case "MC":
			cp["use"] = "mobile"
		}
		out = append(out, cp)
	}
	return out
}

func buildCDARaceExtension(codes []CD) map[string]any {
	var sub []any
	var texts []string
	for _, c := range codes {
		code := strings.TrimSpace(c.Code)
		if code == "" {
			continue
		}
		disp := firstStr(strings.TrimSpace(c.DisplayName), code)
		if code == "1002-5" || code == "2028-9" || code == "2054-5" || code == "2076-8" || code == "2106-3" {
			sub = append(sub, map[string]any{
				"url": "ombCategory",
				"valueCoding": map[string]any{
					"system":  "urn:oid:2.16.840.1.113883.6.238",
					"code":    code,
					"display": disp,
				},
			})
		} else {
			sub = append(sub, map[string]any{
				"url": "detailed",
				"valueCoding": map[string]any{
					"system":  "urn:oid:2.16.840.1.113883.6.238",
					"code":    code,
					"display": disp,
				},
			})
		}
		texts = append(texts, disp)
	}
	if len(sub) == 0 {
		return nil
	}
	sub = append(sub, map[string]any{"url": "text", "valueString": strings.Join(texts, ", ")})
	return map[string]any{
		"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
		"extension": sub,
	}
}

func buildCDAEthnicityExtension(codes []CD) map[string]any {
	var sub []any
	var texts []string
	for _, c := range codes {
		code := strings.TrimSpace(c.Code)
		if code == "" {
			continue
		}
		disp := firstStr(strings.TrimSpace(c.DisplayName), code)
		if code == "2135-2" || code == "2186-5" {
			sub = append(sub, map[string]any{
				"url": "ombCategory",
				"valueCoding": map[string]any{
					"system":  "urn:oid:2.16.840.1.113883.6.238",
					"code":    code,
					"display": disp,
				},
			})
		}
		texts = append(texts, disp)
	}
	if len(sub) == 0 {
		return nil
	}
	sub = append(sub, map[string]any{"url": "text", "valueString": strings.Join(texts, ", ")})
	return map[string]any{
		"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
		"extension": sub,
	}
}

func mapCDAGender(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "M":
		return "male"
	case "F":
		return "female"
	case "UN", "O", "OTHER":
		return "other"
	case "UNK":
		return "unknown"
	default:
		return ""
	}
}

func mapTSToPeriod(ts *TS) map[string]any {
	if ts == nil {
		return nil
	}
	p := map[string]any{}
	if ts.Low != nil {
		if dt, ok := ParseCDATimestamp(ts.Low.Value, false); ok {
			p["start"] = dt
		}
	} else if ts.Value != "" {
		if dt, ok := ParseCDATimestamp(ts.Value, false); ok {
			p["start"] = dt
		}
	}
	if ts.High != nil {
		if dt, ok := ParseCDATimestamp(ts.High.Value, false); ok {
			p["end"] = dt
		}
	}
	if len(p) == 0 {
		return nil
	}
	return p
}

func iiKey(id II) string {
	if strings.TrimSpace(id.NullFlavor) != "" {
		return ""
	}
	r := strings.TrimSpace(id.Root)
	e := strings.TrimSpace(id.Extension)
	if r == "" && e == "" {
		return ""
	}
	return r + "|" + e
}

func iiListKey(ids []II) string {
	for _, id := range ids {
		if k := iiKey(id); k != "" {
			return k
		}
	}
	return ""
}

func lowVal(ts *TS) string {
	if ts == nil || ts.Low == nil {
		return ""
	}
	return ts.Low.Value
}

func hasTemplate(tpls []II, root string) bool {
	for _, t := range tpls {
		if strings.TrimSpace(t.Root) == root {
			return true
		}
	}
	return false
}

func deterministicID(prefix string, parts ...string) string {
	return "ccda-" + prefix + "-" + deterministicToken(prefix, parts...)
}

func deterministicToken(prefix string, parts ...string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(prefix))
	for _, p := range parts {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(strings.TrimSpace(p)))
	}
	return hex.EncodeToString(h.Sum(nil)[:10])
}

func wrapXHTMLDiv(plain string) string {
	escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(plain)
	return `<div xmlns="http://www.w3.org/1999/xhtml"><p>` + escaped + `</p></div>`
}

func firstStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func normalizeRFC3986Value(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "urn:flint:ccda:id:unknown"
	}
	if strings.Contains(s, ":") {
		return s
	}
	if isOID(s) {
		return "urn:oid:" + s
	}
	if len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' {
		return "urn:uuid:" + strings.ToLower(s)
	}
	return "urn:flint:ccda:id:" + sanitizeSlug(s)
}
