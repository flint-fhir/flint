package codec

import (
	"strconv"
	"strings"
	"time"

	annotationspb "github.com/google/fhir/go/proto/google/fhir/proto/annotations_go_proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func formatProtoTemporalToISO(vMap map[string]any) string {
	_, hasTZ := vMap["timezone"]
	if !hasTZ {
		if rawStr, ok := vMap["valueUs"].(string); ok {
			if us, err := strconv.ParseInt(rawStr, 10, 64); err == nil && us >= 0 && us < 86_400_000_000 {
				return formatProtoTemporalToISOWithType("google.fhir.r4.core.Time", vMap)
			}
		}
	}
	return formatProtoTemporalToISOWithType("", vMap)
}

func parseProtoTimezone(raw any) *time.Location {
	tz, _ := raw.(string)
	tz = strings.TrimSpace(tz)
	if tz == "" || tz == "UTC" || tz == "Z" {
		return time.UTC
	}
	if len(tz) == 6 && (tz[0] == '+' || tz[0] == '-') && tz[3] == ':' {
		hrs, errH := strconv.Atoi(tz[1:3])
		mins, errM := strconv.Atoi(tz[4:6])
		if errH == nil && errM == nil {
			off := hrs*3600 + mins*60
			if tz[0] == '-' {
				off = -off
			}
			return time.FixedZone(tz, off)
		}
	}
	if len(tz) == 5 && (tz[0] == '+' || tz[0] == '-') {
		hrs, errH := strconv.Atoi(tz[1:3])
		mins, errM := strconv.Atoi(tz[3:5])
		if errH == nil && errM == nil {
			off := hrs*3600 + mins*60
			if tz[0] == '-' {
				off = -off
			}
			return time.FixedZone(tz[:3]+":"+tz[3:], off)
		}
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.UTC
}

func formatProtoTemporalToISOWithType(fullName string, vMap map[string]any) string {
	precision, _ := vMap["precision"].(string)
	var us int64
	switch raw := vMap["valueUs"].(type) {
	case string:
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return ""
		}
		us = parsed
	case float64:
		us = int64(raw)
	default:
		// Proto3 omits value_us == 0 (Unix epoch 1970-01-01T00:00:00Z) on the wire;
		// preserve it when precision is explicitly set.
		if precision == "" {
			return ""
		}
	}

	if fullName == "google.fhir.r4.core.Time" {
		t := time.UnixMicro(us).UTC()
		switch precision {
		case "MILLISECOND":
			return t.Format("15:04:05.000")
		case "MICROSECOND":
			return t.Format("15:04:05.000000")
		default:
			return t.Format("15:04:05")
		}
	}
	loc := parseProtoTimezone(vMap["timezone"])
	t := time.UnixMicro(us).In(loc)
	switch precision {
	case "YEAR":
		return t.Format("2006")
	case "MONTH":
		return t.Format("2006-01")
	case "DAY":
		return t.Format("2006-01-02")
	case "SECOND":
		if loc == time.UTC {
			return t.Format("2006-01-02T15:04:05Z")
		}
		return t.Format(time.RFC3339)
	case "MILLISECOND", "MICROSECOND":
		return t.Format(time.RFC3339Nano)
	default:
		if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 {
			return t.Format("2006-01-02")
		}
		return t.Format(time.RFC3339)
	}
}

func findFieldDescriptor(fields protoreflect.FieldDescriptors, jsonKey string) protoreflect.FieldDescriptor {
	if fd := fields.ByJSONName(jsonKey); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(jsonKey)); fd != nil {
		return fd
	}
	// Support google/fhir suffixed field names such as classValue <-> class_value ("class")
	if strings.HasSuffix(jsonKey, "Value") {
		base := jsonKey[:len(jsonKey)-5]
		if fd := fields.ByJSONName(base); fd != nil {
			return fd
		}
		if fd := fields.ByName(protoreflect.Name(base + "_value")); fd != nil {
			return fd
		}
	}
	if fd := fields.ByJSONName(jsonKey + "Value"); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(jsonKey + "_value")); fd != nil {
		return fd
	}
	return nil
}

func isPrimitiveWrapperDescriptor(md protoreflect.MessageDescriptor) bool {
	if md == nil {
		return false
	}
	fullName := string(md.FullName())
	if !strings.HasPrefix(fullName, "google.fhir.r4.core.") {
		return false
	}
	if isTemporalMessage(fullName) {
		return true
	}
	valFD := md.Fields().ByName("value")
	if valFD == nil || valFD.Kind() == protoreflect.MessageKind {
		return false
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		switch string(fields.Get(i).Name()) {
		case "value", "id", "extension":
		default:
			return false
		}
	}
	return true
}

func denormalizePrimitiveWrapperWithOpts(msgDesc protoreflect.MessageDescriptor, val any, preserveDecimals bool) (any, map[string]any, bool) {
	vMap, ok := val.(map[string]any)
	if !ok {
		return val, nil, val != nil
	}

	var extOut map[string]any
	if rawID, hasID := vMap["id"]; hasID && rawID != nil {
		extOut = make(map[string]any)
		if idFD := msgDesc.Fields().ByName("id"); idFD != nil && idFD.Kind() == protoreflect.MessageKind {
			extOut["id"] = denormalizeSingleValueWithOpts(idFD.Message(), rawID, preserveDecimals)
		} else {
			extOut["id"] = rawID
		}
	}
	if rawExt, hasExt := vMap["extension"].([]any); hasExt && len(rawExt) > 0 {
		if extOut == nil {
			extOut = make(map[string]any)
		}
		extFD := msgDesc.Fields().ByName("extension")
		denormExts := make([]any, len(rawExt))
		for i, item := range rawExt {
			if extFD != nil && extFD.Kind() == protoreflect.MessageKind {
				denormExts[i] = denormalizeSingleValueWithOpts(extFD.Message(), item, preserveDecimals)
			} else {
				denormExts[i] = item
			}
		}
		extOut["extension"] = denormExts
	}

	hasNoVal, extOut := stripPrimitiveHasNoValueExt(extOut)

	stripped := make(map[string]any, len(vMap))
	for k, v := range vMap {
		if k == "id" || k == "extension" {
			continue
		}
		stripped[k] = v
	}

	fullName := string(msgDesc.FullName())
	if isTemporalMessage(fullName) {
		if formatted := formatProtoTemporalToISOWithType(fullName, stripped); formatted != "" {
			return formatted, extOut, true
		}
		return nil, extOut, false
	}

	valFD := msgDesc.Fields().ByName("value")
	if valFD != nil && valFD.Kind() != protoreflect.MessageKind {
		if _, hasVal := stripped["value"]; hasVal {
			return denormalizeSingleValueWithOpts(msgDesc, stripped, preserveDecimals), extOut, true
		}
		if !hasNoVal && len(stripped) == 0 {
			switch valFD.Kind() {
			case protoreflect.BoolKind:
				return false, extOut, true
			case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
				protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
				return float64(0), extOut, true
			}
		}
		return nil, extOut, false
	}

	return denormalizeSingleValueWithOpts(msgDesc, stripped, preserveDecimals), extOut, len(stripped) > 0
}

func stripPrimitiveHasNoValueExt(extOut map[string]any) (bool, map[string]any) {
	if len(extOut) == 0 {
		return false, extOut
	}
	rawExts, ok := extOut["extension"].([]any)
	if !ok || len(rawExts) == 0 {
		return false, extOut
	}
	var filtered []any
	hasNoVal := false
	for _, item := range rawExts {
		if em, ok := item.(map[string]any); ok {
			if em["url"] == primitiveHasNoValueExtURL {
				if bv, ok := em["valueBoolean"].(bool); ok && bv {
					hasNoVal = true
					continue
				}
			}
		}
		filtered = append(filtered, item)
	}
	if !hasNoVal {
		return false, extOut
	}
	if len(filtered) > 0 {
		extOut["extension"] = filtered
	} else {
		delete(extOut, "extension")
	}
	if len(extOut) == 0 {
		return true, nil
	}
	return true, extOut
}

func resolveEnumValueString(ed protoreflect.EnumDescriptor, s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", false
	}
	cand := strings.ToUpper(strings.ReplaceAll(trimmed, "-", "_"))
	if ed == nil {
		return cand, true
	}
	vals := ed.Values()
	if vals.ByName(protoreflect.Name(cand)) != nil {
		return cand, true
	}
	compactTarget := strings.ReplaceAll(strings.ReplaceAll(trimmed, "-", ""), "_", "")
	for i := 0; i < vals.Len(); i++ {
		ev := vals.Get(i)
		evName := string(ev.Name())
		if evOpts := ev.Options(); evOpts != nil && proto.HasExtension(evOpts, annotationspb.E_FhirOriginalCode) {
			if orig, okOrig := proto.GetExtension(evOpts, annotationspb.E_FhirOriginalCode).(string); okOrig && strings.EqualFold(orig, trimmed) {
				return evName, true
			}
		}
		if strings.EqualFold(strings.ReplaceAll(evName, "_", ""), compactTarget) {
			return evName, true
		}
	}
	return "", false
}

func isTemporalMessage(fullName string) bool {
	switch fullName {
	case "google.fhir.r4.core.Date", "google.fhir.r4.core.DateTime", "google.fhir.r4.core.Instant", "google.fhir.r4.core.Time":
		return true
	default:
		return false
	}
}

func parseTemporalToProtoMap(fullName, s string, extMap map[string]any) map[string]any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	if fullName == "google.fhir.r4.core.Time" {
		t, err := time.Parse("15:04:05.999999999", s)
		if err != nil {
			t, err = time.Parse("15:04:05", s)
		}
		if err != nil {
			return nil
		}
		precision := "SECOND"
		if dotIdx := strings.IndexByte(s, '.'); dotIdx != -1 {
			fracLen := len(s) - dotIdx - 1
			if fracLen > 3 {
				precision = "MICROSECOND"
			} else {
				precision = "MILLISECOND"
			}
		}
		us := int64(t.Hour())*3_600_000_000 + int64(t.Minute())*60_000_000 + int64(t.Second())*1_000_000 + int64(t.Nanosecond())/1000
		out := map[string]any{
			"valueUs":   strconv.FormatInt(us, 10),
			"precision": precision,
		}
		mergeExtensions(out, extMap)
		return out
	}

	var t time.Time
	var precision string
	var err error

	switch {
	case len(s) == 4:
		t, err = time.Parse("2006", s)
		precision = "YEAR"
	case len(s) == 7:
		t, err = time.Parse("2006-01", s)
		precision = "MONTH"
	case len(s) == 10:
		t, err = time.Parse("2006-01-02", s)
		precision = "DAY"
	default:
		t, err = time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t, err = time.Parse("2006-01-02T15:04:05", s)
		}
		precision = "SECOND"
		if strings.Contains(s, ".") {
			precision = "MILLISECOND"
			if fullName == "google.fhir.r4.core.Instant" {
				precision = "MICROSECOND"
			}
		}
	}
	if err != nil {
		return nil
	}

	if fullName == "google.fhir.r4.core.Date" && len(s) > 10 {
		t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		precision = "DAY"
	}

	out := map[string]any{
		"valueUs":   strconv.FormatInt(t.UTC().UnixMicro(), 10),
		"precision": precision,
		"timezone":  "UTC",
	}
	mergeExtensions(out, extMap)
	return out
}

func mergeExtensions(target map[string]any, extMap map[string]any) {
	for k, v := range extMap {
		if _, exists := target[k]; !exists {
			target[k] = v
		}
	}
}
