package codec_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

func TestWave1CodecZeroValuesBoolExtDecimalsAndDateTZ(t *testing.T) {
	t.Run("Bundle_TotalZeroPreserved", func(t *testing.T) {
		raw := `{"resourceType":"Bundle","type":"searchset","total":0}`
		_, msg, err := codec.UnmarshalJSON("Bundle", []byte(raw))
		if err != nil {
			t.Fatalf("UnmarshalJSON failed: %v", err)
		}
		wire, err := codec.MarshalProto(msg)
		if err != nil {
			t.Fatalf("MarshalProto failed: %v", err)
		}
		md, _ := codec.DescriptorByType("Bundle")
		out, err := codec.DenormalizeProtoJSONToFHIRJSON(md, "Bundle", wire, 0, time.Time{})
		if err != nil {
			t.Fatalf("DenormalizeProtoJSONToFHIRJSON failed: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		tot, ok := m["total"]
		if !ok || tot != float64(0) {
			t.Fatalf("expected total=0, got %#v in %s", tot, string(out))
		}
	})

	t.Run("Observation_ValueIntegerZeroPreserved", func(t *testing.T) {
		raw := `{"resourceType":"Observation","id":"o1","status":"final","code":{"text":"score"},"valueInteger":0}`
		_, msg, err := codec.UnmarshalJSON("Observation", []byte(raw))
		if err != nil {
			t.Fatalf("UnmarshalJSON failed: %v", err)
		}
		wire, err := codec.MarshalProto(msg)
		if err != nil {
			t.Fatalf("MarshalProto failed: %v", err)
		}
		md, _ := codec.DescriptorByType("Observation")
		out, err := codec.DenormalizeProtoJSONToFHIRJSON(md, "Observation", wire, 0, time.Time{})
		if err != nil {
			t.Fatalf("DenormalizeProtoJSONToFHIRJSON failed: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		val, ok := m["valueInteger"]
		if !ok || val != float64(0) {
			t.Fatalf("expected valueInteger=0, got %#v in %s", val, string(out))
		}
	})

	t.Run("Patient_ActiveFalseWithExtensionAndStandaloneExtension", func(t *testing.T) {
		// active: false + _active extension must preserve BOTH.
		rawBoth := `{"resourceType":"Patient","id":"p1","active":false,"_active":{"extension":[{"url":"http://example.org/ext","valueString":"verified"}]}}`
		_, msg, err := codec.UnmarshalJSON("Patient", []byte(rawBoth))
		if err != nil {
			t.Fatalf("UnmarshalJSON both failed: %v", err)
		}
		wire, err := codec.MarshalProto(msg)
		if err != nil {
			t.Fatalf("MarshalProto both failed: %v", err)
		}
		md, _ := codec.DescriptorByType("Patient")
		out, err := codec.DenormalizeProtoJSONToFHIRJSON(md, "Patient", wire, 0, time.Time{})
		if err != nil {
			t.Fatalf("DenormalizeProtoJSONToFHIRJSON both failed: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if b, ok := m["active"].(bool); !ok || b {
			t.Fatalf("expected active=false, got %#v in %s", m["active"], string(out))
		}
		if _, ok := m["_active"].(map[string]any); !ok {
			t.Fatalf("expected _active extension preserved in %s", string(out))
		}

		// Standalone _active extension (no "active" key) must NOT invent active=false.
		rawOnlyExt := `{"resourceType":"Patient","id":"p2","_active":{"extension":[{"url":"http://hl7.org/fhir/StructureDefinition/data-absent-reason","valueCode":"unknown"}]}}`
		_, msg2, err := codec.UnmarshalJSON("Patient", []byte(rawOnlyExt))
		if err != nil {
			t.Fatalf("UnmarshalJSON ext-only failed: %v", err)
		}
		wire2, err := codec.MarshalProto(msg2)
		if err != nil {
			t.Fatalf("MarshalProto ext-only failed: %v", err)
		}
		out2, err := codec.DenormalizeProtoJSONToFHIRJSON(md, "Patient", wire2, 0, time.Time{})
		if err != nil {
			t.Fatalf("DenormalizeProtoJSONToFHIRJSON ext-only failed: %v", err)
		}
		var m2 map[string]any
		if err := json.Unmarshal(out2, &m2); err != nil {
			t.Fatal(err)
		}
		if _, exists := m2["active"]; exists {
			t.Fatalf("standalone _active must not invent active field, got %s", string(out2))
		}
		extMap, ok := m2["_active"].(map[string]any)
		if !ok {
			t.Fatalf("expected _active map in %s", string(out2))
		}
		if strings.Contains(string(out2), "primitiveHasNoValue") {
			t.Fatalf("internal primitiveHasNoValue marker leaked into output: %s", string(out2))
		}
		if exts, ok := extMap["extension"].([]any); !ok || len(exts) != 1 {
			t.Fatalf("expected 1 extension in _active, got %#v", extMap["extension"])
		}
	})

	t.Run("RewriteURNReferences_PreservesDecimalTrailingZeros", func(t *testing.T) {
		raw := []byte(`{"resourceType":"Observation","subject":{"reference":"urn:uuid:1111"},"valueQuantity":{"value":98.60,"unit":"degF"}}`)
		out, err := codec.RewriteURNReferences(raw, map[string]string{"urn:uuid:1111": "Patient/pat-1"})
		if err != nil {
			t.Fatalf("RewriteURNReferences failed: %v", err)
		}
		s := string(out)
		if !strings.Contains(s, `"reference":"Patient/pat-1"`) {
			t.Fatalf("expected rewritten reference in %s", s)
		}
		if !strings.Contains(s, `"value":98.60`) {
			t.Fatalf("expected trailing zero 98.60 preserved in %s", s)
		}
	})

	t.Run("Date_PositiveTimezoneDoesNotShiftCalendarDay", func(t *testing.T) {
		md, _ := codec.DescriptorByType("Patient")
		// 1990-05-15T00:00:00+05:30 in UTC is 1990-05-14T18:30:00Z.
		loc := time.FixedZone("+05:30", 5*3600+30*60)
		localMidnight := time.Date(1990, 5, 15, 0, 0, 0, 0, loc)
		for _, tz := range []string{"+05:30", "Asia/Tokyo"} {
			protoJSON := `{"id":{"value":"p-tz"},"birthDate":{"valueUs":"` + strconv.FormatInt(localMidnight.UnixMicro(), 10) + `","precision":"DAY","timezone":"` + tz + `"}}`
			out, err := codec.DenormalizeProtoJSONToFHIRJSON(md, "Patient", []byte(protoJSON), 0, time.Time{})
			if err != nil {
				t.Fatalf("DenormalizeProtoJSONToFHIRJSON(%s) failed: %v", tz, err)
			}
			var m map[string]any
			if err := json.Unmarshal(out, &m); err != nil {
				t.Fatal(err)
			}
			if m["birthDate"] != "1990-05-15" {
				t.Fatalf("tz=%s: expected birthDate 1990-05-15, got %#v (%s)", tz, m["birthDate"], string(out))
			}
		}
	})
}
