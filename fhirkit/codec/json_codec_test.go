package codec_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	"google.golang.org/protobuf/proto"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

func TestCodec_HelpersAndRegistry(t *testing.T) {
	if got := codec.StringValues[*dtpb.String](nil); got != nil {
		t.Fatalf("expected nil for empty StringValues, got %v", got)
	}
	in := []*dtpb.String{
		{Value: "alpha"},
		{Value: ""},
		nil,
		{Value: "beta"},
	}
	got := codec.StringValues(in)
	if len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("unexpected StringValues: %v", got)
	}
	if codec.StringValue((*dtpb.String)(nil)) != "" {
		t.Fatal("expected empty string for nil StringValue")
	}
	if codec.StringValue(&dtpb.String{Value: "hello"}) != "hello" {
		t.Fatal("unexpected StringValue")
	}
	if codec.ContainedResourceDescriptor() == nil {
		t.Fatal("ContainedResourceDescriptor returned nil")
	}
	if codec.BundleDescriptor() == nil {
		t.Fatal("BundleDescriptor returned nil")
	}
	if types := codec.USCoreResourceTypes(); len(types) != 26 {
		t.Fatalf("expected 26 US Core resource types, got %d", len(types))
	}

	// ExtractIdentifierBySystem edge cases
	if codec.ExtractIdentifierBySystem(nil, "urn:sys") != "" {
		t.Fatal("expected empty for nil message")
	}
	if codec.ExtractIdentifierBySystem((&patpb.Patient{}).ProtoReflect(), "") != "" {
		t.Fatal("expected empty for empty system")
	}
	if codec.ExtractIdentifierBySystem((&patpb.Patient{}).ProtoReflect(), "urn:sys") != "" {
		t.Fatal("expected empty when no identifiers")
	}
	// Singular identifier field (e.g. DiagnosticReport? Actually Task/Encounter/Observation has repeated; Account/Coverage? MedicationRequest repeated; Claim? Test Device/Questionnaire or Patient with whitespace value)
	pat := &patpb.Patient{
		Identifier: []*dtpb.Identifier{
			{System: &dtpb.Uri{Value: "urn:sys"}, Value: &dtpb.String{Value: "   "}},
			{System: &dtpb.Uri{Value: "urn:sys"}, Value: &dtpb.String{Value: "  id-42  "}},
		},
	}
	if v := codec.ExtractIdentifierBySystem(pat.ProtoReflect(), "urn:sys"); v != "id-42" {
		t.Fatalf("ExtractIdentifierBySystem trimmed = %q, want id-42", v)
	}
	// Singular identifier resource: Observation? No, use ValueSet? Actually Goal? No, MeasureReport or List? Use Specimen? Let's test via dynamicpb on any resource with singular identifier (e.g. CareTeam? No, Bundle has singular identifier!).
	bType, bMsg, err := codec.UnmarshalJSON("Bundle", []byte(`{
		"resourceType": "Bundle",
		"type": "collection",
		"identifier": {"system": "urn:bundle:id", "value": " b-1 "}
	}`))
	if err != nil || bType != "Bundle" {
		t.Fatalf("UnmarshalJSON(Bundle) failed: %v", err)
	}
	if v := codec.ExtractIdentifierBySystem(bMsg.ProtoReflect(), "urn:bundle:id"); v != "b-1" {
		t.Fatalf("ExtractIdentifierBySystem singular Bundle = %q, want b-1", v)
	}
}

func TestCodec_InjectAndRewriteURN(t *testing.T) {
	injected, err := codec.InjectResourceType("Patient", []byte(`{
		"@type": "type.googleapis.com/google.fhir.r4.core.Patient",
		"id": {"value": "p1"},
		"classValue": {"code": {"value": "AMB"}},
		"value": {"stringValue": "ok"},
		"birthDate": {"valueUs": "1700000000000000", "precision": "DAY"},
		"nested": {"list": [{"value": "x"}, "y"]}
	}`))
	if err != nil {
		t.Fatalf("InjectResourceType failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(injected, &m); err != nil {
		t.Fatal(err)
	}
	if m["resourceType"] != "Patient" || m["id"] != "p1" || m["valueString"] != "ok" {
		t.Fatalf("unexpected injected map: %+v", m)
	}
	if _, hasClass := m["class"]; !hasClass {
		t.Fatalf("expected classValue renamed to class: %+v", m)
	}
	if _, err := codec.InjectResourceType("Patient", []byte(`{invalid`)); err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	// RewriteURNReferences
	raw := []byte(`{
		"resourceType": "Bundle",
		"type": "transaction",
		"entry": [
			{"fullUrl": "urn:uuid:1111", "resource": {"resourceType": "Patient", "id": "urn:uuid:1111"}},
			{"resource": {"resourceType": "Observation", "subject": {"reference": "urn:uuid:1111"}, "note": [{"text": "unchanged"}]}}
		]
	}`)
	unchanged, err := codec.RewriteURNReferences(raw, nil)
	if err != nil || string(unchanged) != string(raw) {
		t.Fatalf("expected unchanged payload for empty map: %v", err)
	}
	if _, err := codec.RewriteURNReferences([]byte(`{bad`), map[string]string{"urn:uuid:1": "Patient/1"}); err == nil {
		t.Fatal("expected error for invalid JSON in RewriteURNReferences")
	}
	rewritten, err := codec.RewriteURNReferences(raw, map[string]string{
		"urn:uuid:1111": "Patient/pat-99",
	})
	if err != nil {
		t.Fatalf("RewriteURNReferences failed: %v", err)
	}
	s := string(rewritten)
	if strings.Contains(s, "urn:uuid:1111") || !strings.Contains(s, `"reference":"Patient/pat-99"`) || !strings.Contains(s, `"id":"pat-99"`) {
		t.Fatalf("unexpected rewritten JSON: %s", s)
	}
	// No matches returns original bytes unchanged
	noMatch, err := codec.RewriteURNReferences([]byte(`{"resourceType":"Patient","id":"x"}`), map[string]string{"urn:uuid:missing": "Patient/m"})
	if err != nil || string(noMatch) != `{"resourceType":"Patient","id":"x"}` {
		t.Fatalf("expected unchanged bytes when no URN matches: %s %v", noMatch, err)
	}
}

func TestCodec_ErrorPaths(t *testing.T) {
	if _, _, err := codec.UnmarshalJSON("", []byte(`{bad`)); err == nil {
		t.Fatal("expected error for invalid JSON header")
	}
	if _, _, err := codec.UnmarshalJSON("", []byte(`{"id":"1"}`)); err == nil {
		t.Fatal("expected error for missing resourceType")
	}
	if _, err := codec.MarshalJSON("", nil); err == nil {
		t.Fatal("expected error for nil MarshalJSON")
	}
	if _, err := codec.MarshalProto(nil); err == nil {
		t.Fatal("expected error for nil MarshalProto")
	}
	if _, err := codec.WrapContained("", nil); err == nil {
		t.Fatal("expected error for nil WrapContained")
	}
	if _, err := codec.WrapContained("NoSuchResource", &patpb.Patient{}); err == nil {
		t.Fatal("expected error for unknown WrapContained resourceType")
	}
	if got, err := codec.MarshalJSON("", &patpb.Patient{}); err != nil || !strings.Contains(string(got), `"resourceType":"Patient"`) {
		t.Fatalf("MarshalJSON empty resType failed: %s %v", got, err)
	}
	if _, err := codec.ProtoBytesToFHIRMap(nil, "Patient", []byte(`{bad`), 0, time.Time{}); err == nil {
		t.Fatal("expected error for invalid JSON in ProtoBytesToFHIRMap")
	}
}

func TestCodec_RichRoundTripChoicesTemporalsReferencesAndMeta(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 30, 45, 0, time.UTC)

	cases := []struct {
		name    string
		resType string
		jsonStr string
		check   func(t *testing.T, m map[string]any, rawJSON string)
	}{
		{
			name:    "Patient_DeceasedBoolean_MultipleBirthInteger_Extensions_TextDiv",
			resType: "Patient",
			jsonStr: `{
				"resourceType": "Patient",
				"id": "pat-rich-1",
				"active": true,
				"gender": "other",
				"birthDate": "1985-03",
				"_birthDate": {"extension": [{"url": "http://example.org/ext", "valueString": "approx"}]},
				"deceasedBoolean": false,
				"multipleBirthInteger": 2,
				"text": {"status": "generated", "div": "<div xmlns=\"http://www.w3.org/1999/xhtml\">Rich</div>"},
				"photo": [{"contentType": "image/png", "data": "AQIDBA=="}],
				"managingOrganization": {"reference": "Organization/org-1", "display": "Acme Health"},
				"generalPractitioner": [
					{"reference": "https://external.example.org/fhir/Practitioner/ext-1"},
					{"reference": "#local-prac"}
				],
				"contained": [{
					"resourceType": "Practitioner",
					"id": "local-prac",
					"name": [{"family": "House"}]
				}]
			}`,
			check: func(t *testing.T, m map[string]any, rawJSON string) {
				if m["birthDate"] != "1985-03" {
					t.Errorf("birthDate = %v, want 1985-03", m["birthDate"])
				}
				if m["multipleBirthInteger"] != float64(2) {
					t.Errorf("multipleBirthInteger = %v, want 2", m["multipleBirthInteger"])
				}
				if !strings.Contains(rawJSON, "Organization/org-1") {
					t.Errorf("lost managingOrganization reference: %s", rawJSON)
				}
				if !strings.Contains(rawJSON, "https://external.example.org/fhir/Practitioner/ext-1") {
					t.Errorf("lost absolute reference: %s", rawJSON)
				}
				if meta, ok := m["meta"].(map[string]any); !ok || meta["versionId"] != "7" || meta["lastUpdated"] != now.Format(time.RFC3339) {
					t.Errorf("unexpected meta: %+v", m["meta"])
				}
			},
		},
		{
			name:    "Patient_DeceasedDateTime_PartialYear",
			resType: "Patient",
			jsonStr: `{
				"resourceType": "Patient",
				"id": "pat-yr",
				"birthDate": "1970",
				"deceasedDateTime": "2025-11-20T08:15:30Z"
			}`,
			check: func(t *testing.T, m map[string]any, _ string) {
				if m["birthDate"] != "1970" {
					t.Errorf("birthDate = %v, want 1970", m["birthDate"])
				}
				if dt, _ := m["deceasedDateTime"].(string); !strings.HasPrefix(dt, "2025-11-20T08:15:30") {
					t.Errorf("deceasedDateTime = %v", m["deceasedDateTime"])
				}
			},
		},
		{
			name:    "Observation_ValueQuantity_EffectivePeriod_DecimalTrailingZero",
			resType: "Observation",
			jsonStr: `{
				"resourceType": "Observation",
				"id": "obs-q",
				"status": "final",
				"code": {"coding": [{"system": "http://loinc.org", "code": "8310-5"}]},
				"subject": {"reference": "Patient/pat-rich-1"},
				"effectivePeriod": {"start": "2026-06-01T09:00:00Z", "end": "2026-06-01T10:00:00+02:00"},
				"issued": "2026-06-01T11:00:00.123Z",
				"valueQuantity": {"value": 98.60, "unit": "degF", "system": "http://unitsofmeasure.org", "code": "[degF]"}
			}`,
			check: func(t *testing.T, m map[string]any, rawJSON string) {
				if !strings.Contains(rawJSON, "98.60") {
					t.Errorf("expected trailing zero decimal 98.60 preserved in %s", rawJSON)
				}
				if _, ok := m["effectivePeriod"].(map[string]any); !ok {
					t.Errorf("missing effectivePeriod: %+v", m)
				}
			},
		},
		{
			name:    "Observation_ValueString_EffectiveDateTime",
			resType: "Observation",
			jsonStr: `{
				"resourceType": "Observation",
				"id": "obs-s",
				"status": "preliminary",
				"code": {"text": "note"},
				"effectiveDateTime": "2026-06-01",
				"valueString": "normal"
			}`,
			check: func(t *testing.T, m map[string]any, _ string) {
				if m["valueString"] != "normal" || m["effectiveDateTime"] != "2026-06-01" {
					t.Errorf("unexpected Observation fields: %+v", m)
				}
			},
		},
		{
			name:    "Observation_ValueBoolean_ValueCodeableConcept_EffectiveInstant",
			resType: "Observation",
			jsonStr: `{
				"resourceType": "Observation",
				"id": "obs-b",
				"status": "final",
				"code": {"text": "flag"},
				"effectiveInstant": "2026-06-01T12:00:00Z",
				"valueBoolean": true,
				"component": [
					{"code": {"text": "c1"}, "valueInteger": 42},
					{"code": {"text": "c2"}, "valueCodeableConcept": {"coding": [{"system": "http://snomed.info/sct", "code": "260385009"}]}},
					{"code": {"text": "c3"}, "valueTime": "14:30:00"},
					{"code": {"text": "c4"}, "valueDateTime": "2026-06-01T14:30:00Z"}
				]
			}`,
			check: func(t *testing.T, m map[string]any, _ string) {
				if m["valueBoolean"] != true {
					t.Errorf("valueBoolean = %v, want true", m["valueBoolean"])
				}
				if comps, ok := m["component"].([]any); !ok || len(comps) != 4 {
					t.Errorf("expected 4 components, got %+v", m["component"])
				}
			},
		},
		{
			name:    "Bundle_WithEntriesAndFullUrl",
			resType: "Bundle",
			jsonStr: `{
				"resourceType": "Bundle",
				"type": "searchset",
				"total": 1,
				"entry": [{
					"fullUrl": "https://fhir.example.org/Patient/p1",
					"resource": {
						"resourceType": "Patient",
						"id": "p1",
						"gender": "male",
						"name": [{"family": "Turing", "given": ["Alan"]}]
					}
				}]
			}`,
			check: func(t *testing.T, m map[string]any, rawJSON string) {
				if m["type"] != "searchset" || !strings.Contains(rawJSON, "Turing") {
					t.Errorf("unexpected Bundle output: %s", rawJSON)
				}
			},
		},
		{
			name:    "Encounter_ClassAndParticipantReference",
			resType: "Encounter",
			jsonStr: `{
				"resourceType": "Encounter",
				"id": "enc-1",
				"status": "finished",
				"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "IMP"},
				"subject": {"reference": "urn:uuid:aaaa-bbbb", "display": "Temp Pat"},
				"period": {"start": "2026-01-01T00:00:00Z", "end": "2026-01-02T00:00:00Z"}
			}`,
			check: func(t *testing.T, m map[string]any, rawJSON string) {
				if _, ok := m["class"].(map[string]any); !ok {
					t.Errorf("expected class map: %+v", m)
				}
				if !strings.Contains(rawJSON, "urn:uuid:aaaa-bbbb") {
					t.Errorf("lost urn:uuid reference: %s", rawJSON)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, msg, err := codec.UnmarshalJSON(tc.resType, []byte(tc.jsonStr))
			if err != nil {
				t.Fatalf("UnmarshalJSON failed: %v", err)
			}
			if rt != tc.resType {
				t.Fatalf("resType = %q, want %q", rt, tc.resType)
			}
			wire, err := codec.MarshalProto(msg)
			if err != nil {
				t.Fatalf("MarshalProto failed: %v", err)
			}
			md, ok := codec.DescriptorByType(tc.resType)
			if !ok {
				t.Fatalf("missing descriptor for %s", tc.resType)
			}
			m, err := codec.ProtoBytesToFHIRMap(md, tc.resType, wire, 7, now)
			if err != nil {
				t.Fatalf("ProtoBytesToFHIRMap failed: %v", err)
			}
			rawJSON, err := codec.DenormalizeProtoJSONToFHIRJSON(md, tc.resType, wire, 7, now)
			if err != nil {
				t.Fatalf("DenormalizeProtoJSONToFHIRJSON failed: %v", err)
			}
			tc.check(t, m, string(rawJSON))
		})
	}

	// Concrete proto with MarshalJSON and WrapContained(Observation)
	obs := &obspb.Observation{}
	_, dynObs, err := codec.UnmarshalJSON("Observation", []byte(`{"resourceType":"Observation","id":"c-obs","status":"final","code":{"text":"hr"}}`))
	if err != nil {
		t.Fatal(err)
	}
	w, err := codec.MarshalProto(dynObs)
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Unmarshal(w, obs); err != nil {
		t.Fatal(err)
	}
	if j, err := codec.MarshalJSON("Observation", obs); err != nil || !strings.Contains(string(j), `"id":"c-obs"`) {
		t.Fatalf("MarshalJSON concrete obs failed: %s %v", j, err)
	}
}
