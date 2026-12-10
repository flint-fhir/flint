package fhirxml_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flint-fhir/flint/fhirkit/codec"
	fhirxml "github.com/flint-fhir/flint/fhirkit/xml"
)

func TestXML_RoundTripAndHL7R4Vectors(t *testing.T) {
	patJSON := []byte(`{
		"resourceType": "Patient",
		"id": "xml-pat-1",
		"active": true,
		"gender": "female",
		"birthDate": "1985-11-23",
		"name": [{"family": "Rostova", "given": ["Elena", null]}],
		"_given": null
	}`)
	// Clean valid _given primitive extension test
	patJSON = []byte(`{
		"resourceType": "Patient",
		"id": "xml-pat-1",
		"active": true,
		"gender": "female",
		"birthDate": "1985-11-23",
		"name": [{
			"family": "Rostova",
			"given": ["Elena", null],
			"_given": [null, {"extension": [{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "masked"}]}]
		}]
	}`)

	xmlBytes, err := fhirxml.MarshalFHIRJSON(patJSON)
	if err != nil {
		t.Fatalf("MarshalFHIRJSON failed: %v", err)
	}
	if !bytes.Contains(xmlBytes, []byte(`<Patient xmlns="http://hl7.org/fhir">`)) {
		t.Fatalf("missing FHIR namespace in XML:\n%s", xmlBytes)
	}
	rtJSON, err := fhirxml.UnmarshalFHIRJSON(xmlBytes)
	if err != nil {
		t.Fatalf("UnmarshalFHIRJSON failed: %v", err)
	}
	resType, msg, err := codec.UnmarshalJSON("Patient", rtJSON)
	if err != nil || resType != "Patient" || msg == nil {
		t.Fatalf("codec.UnmarshalJSON on XML round-trip failed: %v", err)
	}

	// Verify all vendored upstream HL7 R4 XML examples transcode cleanly to JSON & Proto3.
	xmlDir := filepath.Join("testdata", "hl7-r4")
	entries, err := os.ReadDir(xmlDir)
	if err != nil {
		t.Fatalf("ReadDir %s failed: %v", xmlDir, err)
	}
	xmlCount := 0
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".xml") {
			continue
		}
		xmlCount++
		t.Run(ent.Name(), func(t *testing.T) {
			rawXML, err := os.ReadFile(filepath.Join(xmlDir, ent.Name()))
			if err != nil {
				t.Fatal(err)
			}
			gotJSON, err := fhirxml.UnmarshalFHIRJSON(rawXML)
			if err != nil {
				t.Fatalf("UnmarshalFHIRJSON(%s) failed: %v", ent.Name(), err)
			}
			var hdr struct {
				ResourceType string `json:"resourceType"`
			}
			if err := json.Unmarshal(gotJSON, &hdr); err != nil || hdr.ResourceType == "" {
				t.Fatalf("invalid transcoded JSON header for %s: %v", ent.Name(), err)
			}
			if _, _, err := codec.UnmarshalJSON(hdr.ResourceType, gotJSON); err != nil {
				t.Fatalf("codec.UnmarshalJSON(%s) failed: %v", ent.Name(), err)
			}
		})
	}
	if xmlCount == 0 {
		t.Fatalf("expected HL7 R4 XML vectors in %s", xmlDir)
	}
}
