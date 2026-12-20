package fhirxml_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/flint-fhir/flint/fhirkit/codec"
	fhirxml "github.com/flint-fhir/flint/fhirkit/xml"
)

func TestXML_ComprehensiveRoundTripsAndUntyped(t *testing.T) {
	// 1. Rich Observation with choice[x], XHTML narrative div (valid XHTML + special chars), decimal trailing zeroes, primitive extensions, and contained resource.
	obsJSON := []byte(`{
		"resourceType": "Observation",
		"id": "obs-xml-1",
		"meta": {"versionId": "3", "lastUpdated": "2026-05-01T12:00:00Z"},
		"text": {
			"status": "generated",
			"div": "<div xmlns=\"http://www.w3.org/1999/xhtml\"><p>Temp &amp; pulse &lt;ok&gt; \"quoted\"</p></div>"
		},
		"_text": {"id": "txt-1"},
		"contained": [{
			"resourceType": "Patient",
			"id": "pat-inline",
			"active": true,
			"name": [{"family": "Inline"}]
		}],
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8310-5", "display": "Body temp"}]},
		"subject": {"reference": "#pat-inline"},
		"effectiveDateTime": "2026-05-01T11:55:00Z",
		"valueQuantity": {"value": 98.60, "unit": "degF", "system": "http://unitsofmeasure.org", "code": "[degF]"},
		"component": [
			{"code": {"text": "flag"}, "valueBoolean": true},
			{"code": {"text": "count"}, "valueInteger": 4},
			{"code": {"text": "note"}, "valueString": "steady & calm"},
			{"code": {"text": "cc"}, "valueCodeableConcept": {"coding": [{"system": "http://snomed.info/sct", "code": "123"}]}}
		]
	}`)

	xmlBytes, err := fhirxml.MarshalFHIRJSON(obsJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON(Observation) failed: %v", err)
	}
	if !bytes.Contains(xmlBytes, []byte(`value="98.60"`)) {
		t.Fatalf("expected decimal trailing zero preserved in XML:\n%s", xmlBytes)
	}
	if !bytes.Contains(xmlBytes, []byte(`<contained><Patient>`)) && !bytes.Contains(xmlBytes, []byte(`<contained>`)) {
		t.Fatalf("expected contained resource in XML:\n%s", xmlBytes)
	}

	rtJSON, err := fhirxml.UnmarshalFHIRJSON(xmlBytes)
	if err != nil {
		t.Fatalf("UnmarshalFHIRJSON(Observation) failed: %v", err)
	}
	if !bytes.Contains(rtJSON, []byte(`98.60`)) {
		t.Fatalf("expected decimal trailing zero preserved in JSON:\n%s", rtJSON)
	}
	if _, _, err := codec.UnmarshalJSON("Observation", rtJSON); err != nil {
		t.Fatalf("codec.UnmarshalJSON on XML round-trip failed: %v", err)
	}

	// UnmarshalFHIRMap returns standard float64/bool/string types.
	rtMap, err := fhirxml.UnmarshalFHIRMap(xmlBytes)
	if err != nil {
		t.Fatalf("UnmarshalFHIRMap failed: %v", err)
	}
	if rtMap["resourceType"] != "Observation" || rtMap["status"] != "final" {
		t.Fatalf("unexpected UnmarshalFHIRMap header: %+v", rtMap)
	}
	vq, ok := rtMap["valueQuantity"].(map[string]any)
	if !ok {
		t.Fatalf("missing valueQuantity in map: %+v", rtMap)
	}
	if _, isFloat := vq["value"].(float64); !isFloat {
		t.Fatalf("expected float64 in UnmarshalFHIRMap, got %T (%v)", vq["value"], vq["value"])
	}

	// 2. Narrative fallback (plain text div, empty div with id, XHTML with comment/PI)
	for _, tc := range []struct {
		name string
		div  string
		ext  map[string]any
	}{
		{"plain_text", "Plain text <with> & \"chars\"", map[string]any{"id": "d1"}},
		{"empty_with_id", "", map[string]any{"id": "d2"}},
		{"empty_no_id", "", nil},
		{"valid_no_id", `<div xmlns="http://www.w3.org/1999/xhtml"><span>ok</span></div>`, map[string]any{"id": "d3"}},
	} {
		t.Run("narrative_"+tc.name, func(t *testing.T) {
			textMap := map[string]any{"status": "generated", "div": tc.div}
			if tc.ext != nil {
				textMap["_div"] = tc.ext
			}
			m := map[string]any{
				"resourceType": "Patient",
				"id":           "p-nar",
				"text":         textMap,
			}
			x, err := fhirxml.MarshalFHIRMap(m)
			if err != nil {
				t.Fatalf("MarshalFHIRMap failed: %v", err)
			}
			if _, err := fhirxml.UnmarshalFHIRJSON(x); err != nil {
				t.Fatalf("UnmarshalFHIRJSON failed on %s:\n%s", err, x)
			}
		})
	}

	// 3. Untyped/custom resource type exercises writeUntypedFieldValue, decodeUntypedChildElement, appendOrSetUntyped.
	customJSON := []byte(`{
		"resourceType": "CustomWidget",
		"id": "w1",
		"active": true,
		"count": 42,
		"ratio": 3.14,
		"tags": ["alpha", "beta"],
		"detail": {"label": "main", "nested": {"ok": false}},
		"items": [{"name": "i1"}, {"name": "i2"}],
		"emptyVal": null
	}`)
	customXML, err := fhirxml.MarshalFHIRJSON(customJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON(CustomWidget) failed: %v", err)
	}
	customMap, err := fhirxml.UnmarshalFHIRMap(customXML)
	if err != nil {
		t.Fatalf("UnmarshalFHIRMap(CustomWidget) failed: %v", err)
	}
	if customMap["resourceType"] != "CustomWidget" || customMap["id"] != "w1" {
		t.Fatalf("unexpected CustomWidget map: %+v", customMap)
	}
	if tags, ok := customMap["tags"].([]any); !ok || len(tags) != 2 {
		t.Fatalf("expected 2 tags, got %#v", customMap["tags"])
	}
	// Also unmarshal untyped JSON with json.Number
	if _, err := fhirxml.UnmarshalFHIRJSON(customXML); err != nil {
		t.Fatalf("UnmarshalFHIRJSON(CustomWidget) failed: %v", err)
	}

	// 4. Bundle with entry.resource inline wrapper round-trip
	bundleJSON := []byte(`{
		"resourceType": "Bundle",
		"id": "b-xml-1",
		"type": "collection",
		"total": 2,
		"entry": [
			{"fullUrl": "urn:uuid:1", "resource": {"resourceType": "Patient", "id": "p1", "active": true}},
			{"fullUrl": "urn:uuid:2", "resource": {"resourceType": "CustomExt", "id": "c1", "flag": true}}
		]
	}`)
	bXML, err := fhirxml.MarshalFHIRJSON(bundleJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON(Bundle) failed: %v", err)
	}
	bRT, err := fhirxml.UnmarshalFHIRJSON(bXML)
	if err != nil {
		t.Fatalf("UnmarshalFHIRJSON(Bundle) failed: %v", err)
	}
	var bObj map[string]any
	if err := json.Unmarshal(bRT, &bObj); err != nil {
		t.Fatal(err)
	}
	if entries, ok := bObj["entry"].([]any); !ok || len(entries) != 2 {
		t.Fatalf("expected 2 Bundle entries, got %+v", bObj["entry"])
	}

	// 5. Typed primitives: positiveInt, unsignedInt, base64Binary, instant, date, time, uri, extension
	docJSON := []byte(`{
		"resourceType": "DocumentReference",
		"id": "dr-1",
		"status": "current",
		"date": "2026-05-01T12:00:00Z",
		"content": [{
			"attachment": {
				"contentType": "text/plain",
				"data": "SGVsbG8=",
				"size": 5,
				"title": "hello"
			}
		}]
	}`)
	dXML, err := fhirxml.MarshalFHIRJSON(docJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON(DocumentReference) failed: %v", err)
	}
	if _, err := fhirxml.UnmarshalFHIRJSON(dXML); err != nil {
		t.Fatalf("UnmarshalFHIRJSON(DocumentReference) failed: %v", err)
	}

	// 6. XML with comments, processing instructions, BOM, and primitive extensions with id+value
	bomXML := "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- leading comment -->\n" +
		`<Patient xmlns="http://hl7.org/fhir"><!-- inner --><id value="p-bom"/><active value="true" id="act-1"><extension url="http://example.org/e"><valueCode value="x"/></extension></active><birthDate value="1999-12-31"/></Patient><!-- trailing -->`
	if _, err := fhirxml.UnmarshalFHIRJSON([]byte(bomXML)); err != nil {
		t.Fatalf("UnmarshalFHIRJSON(BOM+comments) failed: %v", err)
	}

	// 7. Nested positiveInt / unsignedInt (Timing.repeat.count = positiveInt, Procedure? AuditEvent? Use StructureDefinition? Use ImagingStudy!)
	imgJSON := []byte(`{
		"resourceType": "ImagingStudy",
		"id": "img-1",
		"status": "available",
		"subject": {"reference": "Patient/p1"},
		"numberOfSeries": 1,
		"numberOfInstances": 3,
		"series": [{"uid": "1.2.3", "number": 1, "modality": {"code": "CT"}, "numberOfInstances": 3}]
	}`)
	iXML, err := fhirxml.MarshalFHIRJSON(imgJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON(ImagingStudy) failed: %v", err)
	}
	if _, err := fhirxml.UnmarshalFHIRJSON(iXML); err != nil {
		t.Fatalf("UnmarshalFHIRJSON(ImagingStudy) failed: %v", err)
	}
}

func TestXML_ErrorAndSecurityPaths(t *testing.T) {
	// MarshalFHIRJSON error cases
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"empty", "   "},
		{"invalid_json", "{bad"},
		{"trailing_object", `{"resourceType":"Patient"} {"extra":true}`},
		{"trailing_scalar", `{"resourceType":"Patient"} 123`},
		{"empty_object", `{}`},
		{"missing_resourceType", `{"id":"1"}`},
		{"invalid_resourceType", `{"resourceType":"Bad Name!"}`},
	} {
		t.Run("marshal_"+tc.name, func(t *testing.T) {
			if _, err := fhirxml.MarshalFHIRJSON([]byte(tc.in)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// UnmarshalFHIRJSON error / security cases
	deep := `<Patient xmlns="http://hl7.org/fhir">` + strings.Repeat(`<extension url="http://e">`, 70) + strings.Repeat(`</extension>`, 70) + `</Patient>`
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"empty", "  "},
		{"comment_only", "<!-- only comment -->"},
		{"doctype", `<!DOCTYPE foo [<!ENTITY xxe "evil">]><Patient xmlns="http://hl7.org/fhir"/>`},
		{"trailing_doctype", `<Patient xmlns="http://hl7.org/fhir"/><!DOCTYPE foo>`},
		{"second_root", `<Patient xmlns="http://hl7.org/fhir"/><Observation xmlns="http://hl7.org/fhir"/>`},
		{"trailing_text", `<Patient xmlns="http://hl7.org/fhir"/>stray`},
		{"wrong_namespace", `<Patient xmlns="http://evil.example/fhir"/>`},
		{"malformed_xml", `<Patient xmlns="http://hl7.org/fhir"><id value="1">`},
		{"invalid_boolean", `<Patient xmlns="http://hl7.org/fhir"><active value="maybe"/></Patient>`},
		{"invalid_integer", `<Bundle xmlns="http://hl7.org/fhir"><type value="searchset"/><total value="abc"/></Bundle>`},
		{"invalid_decimal", `<Observation xmlns="http://hl7.org/fhir"><status value="final"/><code/><valueQuantity><value value="not-a-num"/></valueQuantity></Observation>`},
		{"excessive_depth", deep},
	} {
		t.Run("unmarshal_"+tc.name, func(t *testing.T) {
			if _, err := fhirxml.UnmarshalFHIRJSON([]byte(tc.in)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
