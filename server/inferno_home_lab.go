package server

import (
	"net/http"
	"strings"
	"time"
)

// handlePatientHomeLabReport serves GET/POST /fhir/r4/{tenant}/Patient/{id}/$home-lab-report
// returning an HL7 At-Home In-Vitro Test Report (v1.0.0) Bundle-at-home-in-vitro-test message Bundle.
func (s *Server) handlePatientHomeLabReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$home-lab-report requires GET or POST")
		return
	}
	patID := strings.TrimPrefix(firstNonEmptyStr(
		strings.TrimSpace(r.PathValue("id")),
		strings.TrimSpace(r.URL.Query().Get("patient")),
		"pat-home-lab-1",
	), "Patient/")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	msgHdr := map[string]any{
		"resourceType": "MessageHeader",
		"id":           "mh-home-lab-1",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/MessageHeader-at-home-in-vitro-test"},
		},
		"eventCoding": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v2-0003",
			"code":    "R01",
			"display": "ORU/ACK - Unsolicited transmission of an observation message",
		},
		"destination": []map[string]any{
			{
				"name":     "State Public Health Laboratory Receiver",
				"endpoint": "https://publichealth.example.gov/fhir/r4/$process-message",
			},
		},
		"sender": map[string]any{"reference": "Organization/org-home-lab-app"},
		"source": map[string]any{
			"name":     "Flint At-Home Test Companion App",
			"software": "Flint HomeLab Mobile",
			"version":  "1.0.0",
			"endpoint": requestBaseOrigin(r) + "/fhir/r4/demo",
		},
		"focus": []map[string]any{{"reference": "DiagnosticReport/dr-home-lab-1"}},
	}

	orgApp := map[string]any{
		"resourceType": "Organization",
		"id":           "org-home-lab-app",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization"},
		},
		"identifier": []map[string]any{
			{"system": "urn:oid:2.16.840.1.113883.4.7", "value": "99D0001122"},
		},
		"active": true,
		"name":   "Flint Diagnostics Digital Health",
		"telecom": []map[string]any{
			{"system": "phone", "value": "800-555-0144"},
		},
		"address": []map[string]any{
			{"line": []string{"1 Diagnostics Plaza"}, "city": "Boston", "state": "MA", "postalCode": "02110", "country": "US"},
		},
	}

	patRes := map[string]any{
		"resourceType": "Patient",
		"id":           patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Patient-at-home-in-vitro-test"},
		},
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2106-3", "display": "White"}},
					{"url": "text", "valueString": "White"},
				},
			},
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2186-5", "display": "Not Hispanic or Latino"}},
					{"url": "text", "valueString": "Not Hispanic or Latino"},
				},
			},
		},
		"identifier": []map[string]any{
			{
				"type":   map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "PT"}}},
				"system": "https://flint.fhir.org/home-lab/patients",
				"value":  "HL-PAT-001",
			},
		},
		"name":      []map[string]any{{"family": "Smith", "given": []string{"Alice"}}},
		"telecom":   []map[string]any{{"system": "phone", "value": "617-555-0101", "use": "mobile"}},
		"gender":    "female",
		"birthDate": "1985-04-12",
		"address": []map[string]any{
			{"line": []string{"123 Main St"}, "city": "Boston", "district": "Suffolk", "state": "MA", "postalCode": "02115", "country": "US"},
		},
	}

	devRes := map[string]any{
		"resourceType":   "Device",
		"id":             "dev-home-lab-kit-1",
		"meta":           map[string]any{"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Device-at-home-in-vitro-test"}},
		"manufacturer":   "Flint Rapid Diagnostics Inc.",
		"serialNumber":   "SN-HL-20241101",
		"lotNumber":      "LOT-HL-8821",
		"expirationDate": "2027-12-31",
		"deviceName": []map[string]any{
			{"name": "Flint COVID-19 Antigen Home Test", "type": "user-friendly-name"},
		},
		"type": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "258083009", "display": "Visual read test strip"}},
		},
	}

	specRes := map[string]any{
		"resourceType": "Specimen",
		"id":           "spec-home-lab-swab-1",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Specimen-at-home-in-vitro-test"},
		},
		"identifier": []map[string]any{
			{"system": "https://flint.fhir.org/home-lab/specimens", "value": "HL-SPEC-001"},
		},
		"type": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "445297001", "display": "Swab of internal nose"}},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"collection": map[string]any{
			"collectedDateTime": "2024-11-02T08:15:00Z",
		},
	}

	obsRes := map[string]any{
		"resourceType": "Observation",
		"id":           "obs-home-lab-covid-1",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Observation-at-home-in-vitro-test-result"},
		},
		"identifier": []map[string]any{
			{"system": "https://flint.fhir.org/home-lab/observations", "value": "HL-OBS-001"},
		},
		"status": "final",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "95209-3", "display": "SARS-CoV+SARS-CoV-2 (COVID-19) Ag [Presence] in Respiratory specimen by Rapid immunoassay"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-11-02T08:30:00Z",
		"issued":            "2024-11-02T08:31:00Z",
		"performer":         []map[string]any{{"reference": "Patient/" + patID}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "260415000", "display": "Not detected"}},
		},
		"specimen": map[string]any{"reference": "Specimen/spec-home-lab-swab-1"},
		"device":   map[string]any{"reference": "Device/dev-home-lab-kit-1"},
	}

	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           "dr-home-lab-1",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/DiagnosticReport-at-home-in-vitro-results"},
		},
		"identifier": []map[string]any{
			{"system": "https://flint.fhir.org/home-lab/reports", "value": "HL-DR-001"},
		},
		"status": "final",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB", "display": "Laboratory"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "95209-3", "display": "SARS-CoV+SARS-CoV-2 (COVID-19) Ag [Presence] in Respiratory specimen by Rapid immunoassay"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-11-02T08:30:00Z",
		"issued":            "2024-11-02T08:31:00Z",
		"specimen":          []map[string]any{{"reference": "Specimen/spec-home-lab-swab-1"}},
		"result":            []map[string]any{{"reference": "Observation/obs-home-lab-covid-1"}},
	}

	resources := []map[string]any{msgHdr, drRes, patRes, obsRes, specRes, devRes, orgApp}
	entries := make([]map[string]any, 0, len(resources))
	for _, res := range resources {
		rt, _ := res["resourceType"].(string)
		id, _ := res["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  requestBaseOrigin(r) + "/fhir/r4/demo/" + rt + "/" + id,
			"resource": res,
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "home-lab-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Bundle-at-home-in-vitro-test"},
		},
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:660e8400-e29b-41d4-a716-446655440088",
		},
		"type":      "message",
		"timestamp": nowStr,
		"entry":     entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
