package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// handlePatientPathologyExchangeBundle serves GET/POST /fhir/r4/{tenant}/Patient/{id}/$pathology-exchange-bundle
// returning a complete Cancer Pathology Data Sharing (CPDS v1.0.1) us-pathology-exchange-bundle transaction Bundle.
func (s *Server) handlePatientPathologyExchangeBundle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$pathology-exchange-bundle requires GET or POST")
		return
	}
	patID := strings.TrimPrefix(firstNonEmptyStr(
		strings.TrimSpace(r.PathValue("id")),
		strings.TrimSpace(r.URL.Query().Get("patient")),
		"pat-alice-001",
	), "Patient/")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	patRes := map[string]any{
		"resourceType": "Patient",
		"id":           patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
		},
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2106-3", "display": "White"}},
					{"url": "detailed", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2108-9", "display": "European"}},
					{"url": "text", "valueString": "White"},
				},
			},
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2186-5", "display": "Not Hispanic or Latino"}},
					{"url": "detailed", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2184-0", "display": "Dominican"}},
					{"url": "text", "valueString": "Not Hispanic or Latino"},
				},
			},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex", "valueCode": "F"},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-genderIdentity", "valueCodeableConcept": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-NullFlavor", "code": "UNK", "display": "unknown"}},
			}},
		},
		"identifier": []map[string]any{
			{
				"use":    "usual",
				"type":   map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}}},
				"system": "http://hospital.smarthealthit.org",
				"value":  "MRN-CPDS-001",
			},
		},
		"active": true,
		"name": []map[string]any{
			{"use": "official", "family": "Smith", "given": []string{"Alice", "Marie"}, "suffix": []string{"Jr."}, "period": map[string]any{"start": "2010-01-01"}},
			{"use": "old", "family": "Jones", "given": []string{"Alice"}, "period": map[string]any{"start": "1985-04-12", "end": "2009-12-31"}},
		},
		"telecom": []map[string]any{
			{"system": "phone", "value": "555-0101", "use": "home"},
			{"system": "email", "value": "alice.smith@example.org", "use": "home"},
		},
		"gender":    "female",
		"birthDate": "1985-04-12",
		"address": []map[string]any{
			{"use": "home", "line": []string{"123 Main St"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US", "period": map[string]any{"start": "2015-01-01"}},
			{"use": "old", "line": []string{"45 Elm St"}, "city": "Cambridge", "state": "MA", "postalCode": "02139", "country": "US", "period": map[string]any{"start": "2005-01-01", "end": "2014-12-31"}},
		},
		"communication": []map[string]any{
			{
				"language":  map[string]any{"coding": []map[string]any{{"system": "urn:ietf:bcp:47", "code": "en-US", "display": "English"}}},
				"preferred": true,
			},
		},
	}

	orgRes := map[string]any{
		"resourceType": "Organization",
		"id":           "org-cpds-lab",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization"},
		},
		"identifier": []map[string]any{
			{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1234567893"},
			{"system": "urn:oid:2.16.840.1.113883.4.7", "value": "22D0987654"},
		},
		"active": true,
		"name":   "Flint Oncology & Pathology Laboratory",
		"telecom": []map[string]any{
			{"system": "phone", "value": "617-555-0200"},
		},
		"address": []map[string]any{
			{"line": []string{"500 Medical Center Dr"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"},
		},
	}

	pracRes := map[string]any{
		"resourceType": "Practitioner",
		"id":           "prac-cpds-pathologist",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitioner"},
		},
		"identifier": []map[string]any{
			{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1992999125"},
		},
		"active": true,
		"name": []map[string]any{
			{"family": "Chen", "given": []string{"Evelyn"}, "prefix": []string{"Dr."}},
		},
		"telecom": []map[string]any{
			{"system": "phone", "value": "617-555-0201"},
			{"system": "email", "value": "echen@flint-pathology.example.org"},
		},
		"address": []map[string]any{
			{"line": []string{"500 Medical Center Dr"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"},
		},
	}

	locRes := map[string]any{
		"resourceType": "Location",
		"id":           "loc-cpds-pathology",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location"},
		},
		"status": "active",
		"name":   "Flint Surgical Pathology Suite",
		"telecom": []map[string]any{
			{"system": "phone", "value": "617-555-0202"},
		},
		"address": map[string]any{
			"line":       []string{"500 Medical Center Dr"},
			"city":       "Boston",
			"state":      "MA",
			"postalCode": "02115",
			"country":    "US",
		},
		"managingOrganization": map[string]any{"reference": "Organization/org-cpds-lab"},
	}

	epRes := map[string]any{
		"resourceType": "Endpoint",
		"id":           "ep-cpds-pathology",
		"status":       "active",
		"connectionType": map[string]any{
			"system": "http://terminology.hl7.org/CodeSystem/endpoint-connection-type",
			"code":   "hl7-fhir-rest",
		},
		"name":                 "Flint Pathology FHIR Endpoint",
		"managingOrganization": map[string]any{"reference": "Organization/org-cpds-lab"},
		"payloadType": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/endpoint-payload-type", "code": "any"}}},
		},
		"address": requestBaseOrigin(r) + "/fhir/r4/demo",
	}

	prRes := map[string]any{
		"resourceType": "PractitionerRole",
		"id":           "pr-cpds-pathologist",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitionerrole"},
		},
		"active":       true,
		"practitioner": map[string]any{"reference": "Practitioner/prac-cpds-pathologist"},
		"organization": map[string]any{"reference": "Organization/org-cpds-lab"},
		"code": []map[string]any{
			{"coding": []map[string]any{{"system": "http://nucc.org/provider-taxonomy", "code": "207ZP0102X", "display": "Anatomic Pathology & Clinical Pathology Physician"}}},
		},
		"specialty": []map[string]any{
			{"coding": []map[string]any{{"system": "http://nucc.org/provider-taxonomy", "code": "207ZP0102X", "display": "Anatomic Pathology & Clinical Pathology Physician"}}},
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/data-absent-reason", "code": "unknown", "display": "Unknown"}}},
		},
		"location": []map[string]any{{"reference": "Location/loc-cpds-pathology"}},
		"telecom": []map[string]any{
			{"system": "phone", "value": "617-555-0201"},
		},
		"endpoint": []map[string]any{{"reference": "Endpoint/ep-cpds-pathology"}},
	}

	encRes := map[string]any{
		"resourceType": "Encounter",
		"id":           "enc-cpds-001",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-encounter"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/encounters", "value": "ENC-CPDS-001"},
		},
		"status": "finished",
		"class":  map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB", "display": "ambulatory"},
		"type": []map[string]any{
			{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "88305", "display": "Level IV - Surgical pathology, gross and microscopic examination"}}},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"participant": []map[string]any{
			{
				"type":       []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-ParticipationType", "code": "PPRF"}}}},
				"period":     map[string]any{"start": "2024-11-01T09:00:00Z", "end": "2024-11-01T10:00:00Z"},
				"individual": map[string]any{"reference": "Practitioner/prac-cpds-pathologist"},
			},
		},
		"period": map[string]any{"start": "2024-11-01T09:00:00Z", "end": "2024-11-01T10:00:00Z"},
		"reasonCode": []map[string]any{
			{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}},
		},
		"hospitalization": map[string]any{
			"dischargeDisposition": map[string]any{
				"coding": []map[string]any{{"system": "http://www.nubc.org/patient-discharge", "code": "01", "display": "Discharged to Home"}},
			},
		},
		"location": []map[string]any{
			{"location": map[string]any{"reference": "Location/loc-cpds-pathology"}},
		},
		"serviceProvider": map[string]any{"reference": "Organization/org-cpds-lab"},
	}

	parentOrderRes := map[string]any{
		"resourceType": "ServiceRequest",
		"id":           "sr-cpds-prereq",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-service-request"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/orders", "value": "ORD-CPDS-000"},
		},
		"status": "completed",
		"intent": "order",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "108252007", "display": "Laboratory procedure"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "11529-5", "display": "Surgical pathology study"}},
		},
		"subject":          map[string]any{"reference": "Patient/" + patID},
		"encounter":        map[string]any{"reference": "Encounter/enc-cpds-001"},
		"occurrencePeriod": map[string]any{"start": "2024-11-01T08:30:00Z", "end": "2024-11-01T09:00:00Z"},
		"authoredOn":       "2024-11-01T08:00:00Z",
		"requester":        map[string]any{"reference": "PractitionerRole/pr-cpds-pathologist"},
	}

	srRes := map[string]any{
		"resourceType": "ServiceRequest",
		"id":           "sr-cpds-001",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-service-request"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/orders", "value": "ORD-CPDS-001"},
		},
		"basedOn": []map[string]any{{"reference": "ServiceRequest/sr-cpds-prereq"}},
		"status":  "active",
		"intent":  "order",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "108252007", "display": "Laboratory procedure"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "11529-5", "display": "Surgical pathology study"}},
		},
		"subject":          map[string]any{"reference": "Patient/" + patID},
		"encounter":        map[string]any{"reference": "Encounter/enc-cpds-001"},
		"occurrencePeriod": map[string]any{"start": "2024-11-01T09:00:00Z", "end": "2024-11-01T10:00:00Z"},
		"authoredOn":       "2024-11-01T08:45:00Z",
		"requester":        map[string]any{"reference": "PractitionerRole/pr-cpds-pathologist"},
	}

	specParent := map[string]any{
		"resourceType": "Specimen",
		"id":           "spec-cpds-parent",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-specimen"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/specimens", "value": "SPEC-CPDS-PARENT"},
		},
		"accessionIdentifier": map[string]any{
			"system": "http://hospital.smarthealthit.org/accession",
			"value":  "ACC-2024-9001",
		},
		"status": "available",
		"type": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "119376003", "display": "Tissue specimen"}},
		},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"receivedTime": "2024-11-01T09:30:00Z",
		"collection": map[string]any{
			"collector":         map[string]any{"reference": "PractitionerRole/pr-cpds-pathologist"},
			"collectedDateTime": "2024-11-01T09:15:00Z",
			"method": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "129314006", "display": "Biopsy - action"}},
			},
			"bodySite": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}},
			},
		},
		"container": []map[string]any{
			{
				"identifier": []map[string]any{{"system": "http://hospital.smarthealthit.org/containers", "value": "CONT-001"}},
				"type":       map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "434711009", "display": "Specimen container"}}},
			},
		},
		"note": []map[string]any{{"text": "Left breast core needle biopsy tissue block A1"}},
	}

	// Second Specimen demonstrates parent reference + DataAbsentReason Extension + DataAbsentReason CodeSystem#unknown
	specPart := map[string]any{
		"resourceType": "Specimen",
		"id":           "spec-cpds-part",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-specimen"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/specimens", "value": "SPEC-CPDS-PART"},
		},
		"accessionIdentifier": map[string]any{
			"system": "http://hospital.smarthealthit.org/accession",
			"value":  "ACC-2024-9001-B",
		},
		"status": "available",
		"type": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "119376003", "display": "Tissue specimen"}},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"parent":  []map[string]any{{"reference": "Specimen/spec-cpds-parent"}},
		"_receivedTime": map[string]any{
			"extension": []map[string]any{
				{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "unknown"},
			},
		},
		"collection": map[string]any{
			"collector":         map[string]any{"reference": "PractitionerRole/pr-cpds-pathologist"},
			"collectedDateTime": "2024-11-01T09:20:00Z",
			"method": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/data-absent-reason", "code": "unknown", "display": "Unknown"}},
			},
			"bodySite": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}},
			},
		},
		"container": []map[string]any{
			{
				"type": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "434711009", "display": "Specimen container"}}},
			},
		},
	}

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("missingData")), "hide") {
		prRes["specialty"] = []map[string]any{
			{"coding": []map[string]any{{"system": "http://nucc.org/provider-taxonomy", "code": "207ZP0102X", "display": "Anatomic Pathology & Clinical Pathology Physician"}}},
		}
		delete(specPart, "_receivedTime")
		specPart["receivedTime"] = "2024-11-01T09:35:00Z"
		specPart["collection"] = map[string]any{
			"collector":         map[string]any{"reference": "PractitionerRole/pr-cpds-pathologist"},
			"collectedDateTime": "2024-11-01T09:20:00Z",
			"method": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "129314006", "display": "Biopsy - action"}},
			},
			"bodySite": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}},
			},
		}
	}

	obsPath := map[string]any{
		"resourceType": "Observation",
		"id":           "obs-cpds-histology",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-observation"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/observations", "value": "OBS-CPDS-001"},
		},
		"status": "final",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "33731-1", "display": "Histology grade [Identifier] in Cancer specimen"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-cpds-001"},
		"effectiveDateTime": "2024-11-01T10:15:00Z",
		"performer":         []map[string]any{{"reference": "PractitionerRole/pr-cpds-pathologist"}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "399415002", "display": "Low grade histologic differentiation"}},
		},
		"specimen": map[string]any{"reference": "Specimen/spec-cpds-parent"},
	}

	mediaRes := map[string]any{
		"resourceType": "Media",
		"id":           "media-cpds-slide-1",
		"status":       "completed",
		"type": map[string]any{
			"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/media-type", "code": "image", "display": "Image"}},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"content": map[string]any{
			"contentType": "image/png",
			"data":        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
			"title":       "H&E Whole Slide Image Thumbnail",
		},
	}

	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           "dr-cpds-001",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-diagnostic-report"},
		},
		"identifier": []map[string]any{
			{"system": "http://hospital.smarthealthit.org/reports", "value": "DR-CPDS-001"},
		},
		"basedOn": []map[string]any{{"reference": "ServiceRequest/sr-cpds-001"}},
		"status":  "final",
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://loinc.org", "code": "LP7839-6", "display": "Pathology"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://loinc.org", "code": "60568-3", "display": "Pathology Synoptic report"}},
		},
		"subject":            map[string]any{"reference": "Patient/" + patID},
		"encounter":          map[string]any{"reference": "Encounter/enc-cpds-001"},
		"effectiveDateTime":  "2024-11-01T10:30:00Z",
		"issued":             "2024-11-01T11:00:00Z",
		"performer":          []map[string]any{{"reference": "Organization/org-cpds-lab"}, {"reference": "PractitionerRole/pr-cpds-pathologist"}},
		"resultsInterpreter": []map[string]any{{"reference": "PractitionerRole/pr-cpds-pathologist"}},
		"specimen":           []map[string]any{{"reference": "Specimen/spec-cpds-parent"}, {"reference": "Specimen/spec-cpds-part"}},
		"result":             []map[string]any{{"reference": "Observation/obs-cpds-histology"}},
		"media": []map[string]any{
			{"comment": "H&E Slide A1", "link": map[string]any{"reference": "Media/media-cpds-slide-1"}},
		},
		"presentedForm": []map[string]any{
			{
				"contentType": "text/plain",
				"data":        base64.StdEncoding.EncodeToString([]byte("Synoptic Pathology Report: Invasive ductal carcinoma, histologic grade 1.")),
				"title":       "Synoptic Pathology Summary",
			},
		},
	}

	// Note: strictly 1 ServiceRequest slice is required in us-pathology-exchange-bundle (1..1),
	// so basedOn uses an identifier/external reference or we keep exactly 1 ServiceRequest in Bundle.entry!
	srRes["basedOn"] = []map[string]any{
		{"identifier": map[string]any{"system": "http://hospital.smarthealthit.org/orders", "value": "ORD-CPDS-000"}, "display": "Initial Oncology Referral"},
	}
	_ = parentOrderRes

	resources := []map[string]any{
		patRes,
		encRes,
		drRes,
		specParent,
		specPart,
		srRes,
		orgRes,
		pracRes,
		prRes,
		locRes,
		epRes,
		obsPath,
		mediaRes,
	}
	entries := make([]map[string]any, 0, len(resources))
	for _, res := range resources {
		rt, _ := res["resourceType"].(string)
		id, _ := res["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  requestBaseOrigin(r) + "/fhir/r4/demo/" + rt + "/" + id,
			"resource": res,
			"request": map[string]any{
				"method": "POST",
				"url":    rt,
			},
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "cpds-exchange-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-exchange-bundle"},
		},
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:550e8400-e29b-41d4-a716-446655440099",
		},
		"type":      "transaction",
		"timestamp": nowStr,
		"entry":     entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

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

// buildCCRRContentBundle constructs a complete HL7 Central Cancer Registry Reporting (CCRR v1.0.0)
// ccrr-content-bundle document Bundle containing all 15 Composition sections and MustSupport elements.
func (s *Server) buildCCRRContentBundle(r *http.Request, patID, icdCode, nowStr string) map[string]any {
	if icdCode == "" {
		icdCode = "C50.919"
	}
	baseURL := requestBaseOrigin(r) + "/fhir/r4/ccrr"
	xhtml := func(text string) map[string]any {
		return map[string]any{
			"status": "generated",
			"div":    fmt.Sprintf(`<div xmlns="http://www.w3.org/1999/xhtml"><p>%s</p></div>`, text),
		}
	}

	patRes := map[string]any{
		"resourceType": "Patient",
		"id":           patID,
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"}},
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2106-3", "display": "White"}},
					{"url": "detailed", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2108-9", "display": "European"}},
					{"url": "text", "valueString": "White"},
				},
			},
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
				"extension": []map[string]any{
					{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2186-5", "display": "Not Hispanic or Latino"}},
					{"url": "detailed", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2184-0", "display": "Dominican"}},
					{"url": "text", "valueString": "Not Hispanic or Latino"},
				},
			},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex", "valueCode": "F"},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-tribal-affiliation", "extension": []map[string]any{
				{"url": "tribalAffiliation", "valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-TribalEntityUS", "code": "100", "display": "Absentee-Shawnee Tribe of Indians of Oklahoma"}}}},
			}},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-sex", "valueCode": "248152002"},
			{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-genderIdentity", "valueCodeableConcept": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "446141000124107", "display": "Identifies as female gender"}},
			}},
		},
		"identifier": []map[string]any{
			{
				"use":    "usual",
				"type":   map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}}},
				"system": "http://hospital.smarthealthit.org",
				"value":  "MRN-CCRR-" + patID,
			},
		},
		"active": true,
		"name": []map[string]any{
			{"use": "official", "family": "Oncology", "given": []string{"Clara", "Anne"}, "suffix": []string{"III"}, "period": map[string]any{"start": "2010-01-01"}},
			{"use": "old", "family": "Miller", "given": []string{"Clara"}, "period": map[string]any{"start": "1972-06-15", "end": "2009-12-31"}},
		},
		"telecom": []map[string]any{
			{"system": "phone", "value": "617-555-0301", "use": "home"},
			{"system": "email", "value": "clara.oncology@example.org", "use": "home"},
		},
		"gender":          "female",
		"birthDate":       "1972-06-15",
		"deceasedBoolean": false,
		"address": []map[string]any{
			{"use": "home", "line": []string{"88 Cancer Center Way"}, "city": "Boston", "district": "Suffolk", "state": "MA", "postalCode": "02115", "country": "US", "period": map[string]any{"start": "2015-01-01"}},
			{"use": "old", "line": []string{"12 Harbor Rd"}, "city": "Quincy", "district": "Norfolk", "state": "MA", "postalCode": "02169", "country": "US", "period": map[string]any{"start": "2000-01-01", "end": "2014-12-31"}},
		},
		"communication": []map[string]any{
			{"language": map[string]any{"coding": []map[string]any{{"system": "urn:ietf:bcp:47", "code": "en-US", "display": "English"}}}, "preferred": true},
		},
	}

	orgRes := map[string]any{
		"resourceType": "Organization",
		"id":           "org-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization"}},
		"identifier": []map[string]any{
			{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1497758544"},
			{"system": "urn:oid:2.16.840.1.113883.4.7", "value": "22D1234567"},
		},
		"active":  true,
		"name":    "Flint Comprehensive Cancer Center",
		"telecom": []map[string]any{{"system": "phone", "value": "617-555-0300"}},
		"address": []map[string]any{{"line": []string{"88 Cancer Center Way"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"}},
	}

	pracRes := map[string]any{
		"resourceType": "Practitioner",
		"id":           "prac-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitioner"}},
		"identifier":   []map[string]any{{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1881630614"}},
		"active":       true,
		"name":         []map[string]any{{"family": "Patel", "given": []string{"Raj"}, "prefix": []string{"Dr."}}},
		"telecom":      []map[string]any{{"system": "phone", "value": "617-555-0310"}, {"system": "email", "value": "rpatel@flint-cancer.example.org"}},
		"address":      []map[string]any{{"line": []string{"88 Cancer Center Way"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"}},
	}

	locRes := map[string]any{
		"resourceType":         "Location",
		"id":                   "loc-ccrr-1",
		"meta":                 map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location"}},
		"status":               "active",
		"name":                 "Flint Oncology Outpatient Clinic",
		"telecom":              []map[string]any{{"system": "phone", "value": "617-555-0302"}},
		"address":              map[string]any{"line": []string{"88 Cancer Center Way"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"},
		"managingOrganization": map[string]any{"reference": "Organization/org-ccrr-1"},
	}

	epRes := map[string]any{
		"resourceType":         "Endpoint",
		"id":                   "ep-ccrr-1",
		"status":               "active",
		"connectionType":       map[string]any{"system": "http://terminology.hl7.org/CodeSystem/endpoint-connection-type", "code": "hl7-fhir-rest"},
		"name":                 "Flint Cancer Registry Endpoint",
		"managingOrganization": map[string]any{"reference": "Organization/org-ccrr-1"},
		"payloadType":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/endpoint-payload-type", "code": "any"}}}},
		"address":              baseURL,
	}

	prRes := map[string]any{
		"resourceType": "PractitionerRole",
		"id":           "pr-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitionerrole"}},
		"active":       true,
		"practitioner": map[string]any{"reference": "Practitioner/prac-ccrr-1"},
		"organization": map[string]any{"reference": "Organization/org-ccrr-1"},
		"code":         []map[string]any{{"coding": []map[string]any{{"system": "http://nucc.org/provider-taxonomy", "code": "207RX0202X", "display": "Medical Oncology Physician"}}}},
		"specialty":    []map[string]any{{"coding": []map[string]any{{"system": "http://nucc.org/provider-taxonomy", "code": "207RX0202X", "display": "Medical Oncology Physician"}}}},
		"location":     []map[string]any{{"reference": "Location/loc-ccrr-1"}},
		"telecom":      []map[string]any{{"system": "phone", "value": "617-555-0310"}},
		"endpoint":     []map[string]any{{"reference": "Endpoint/ep-ccrr-1"}},
	}

	encRes := map[string]any{
		"resourceType": "Encounter",
		"id":           "enc-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-encounter"}},
		"identifier":   []map[string]any{{"system": "http://hospital.smarthealthit.org/encounters", "value": "ENC-CCRR-001"}},
		"status":       "finished",
		"class":        map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB", "display": "ambulatory"},
		"type":         []map[string]any{{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "99214", "display": "Office outpatient visit"}}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"participant": []map[string]any{
			{
				"type":       []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-ParticipationType", "code": "PPRF"}}}},
				"period":     map[string]any{"start": "2024-09-10T09:00:00Z", "end": "2024-09-10T09:45:00Z"},
				"individual": map[string]any{"reference": "Practitioner/prac-ccrr-1"},
			},
		},
		"period":     map[string]any{"start": "2024-09-10T09:00:00Z", "end": "2024-09-10T09:45:00Z"},
		"reasonCode": []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"hospitalization": map[string]any{
			"dischargeDisposition": map[string]any{"coding": []map[string]any{{"system": "http://www.nubc.org/patient-discharge", "code": "01", "display": "Discharged to Home"}}},
		},
		"location":        []map[string]any{{"location": map[string]any{"reference": "Location/loc-ccrr-1"}}},
		"serviceProvider": map[string]any{"reference": "Organization/org-ccrr-1"},
	}

	tnmT := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-tnm-t",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-primary-tumor-category"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "imaging"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21905-5", "display": "Primary tumor.clinical [Class] Cancer"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"focus":             []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"effectiveDateTime": "2024-09-10T09:30:00Z",
		"performer":         []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://cancerstaging.org", "code": "cT2", "display": "T2"}},
		},
		"method": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "897275008", "display": "AJCC 8th edition"}}},
	}

	tnmStage := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-tnm-stage",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-stage-group"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "imaging"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21908-9", "display": "Stage group.clinical Cancer"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"focus":             []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"effectiveDateTime": "2024-09-10T09:30:00Z",
		"performer":         []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://cancerstaging.org", "code": "2A", "display": "IIA"}},
		},
		"method":    map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "897275008", "display": "AJCC 8th edition"}}},
		"hasMember": []map[string]any{{"reference": "Observation/obs-ccrr-tnm-t"}},
	}

	primaryCancer := map[string]any{
		"resourceType": "Condition",
		"id":           "cond-ccrr-primary",
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/central-cancer-registry-primary-cancer-condition"},
		},
		"extension": []map[string]any{
			{"url": "http://hl7.org/fhir/StructureDefinition/condition-assertedDate", "valueDateTime": "2024-09-10"},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-histology-morphology-behavior",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "82711006", "display": "Infiltrating duct carcinoma"}},
				},
			},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-disease-status-evidence-type",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "252416005", "display": "Histopathology test"}},
				},
			},
		},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}}},
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}}},
			{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-tags", "code": "sdoh"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"},
				{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": icdCode, "display": "Malignant neoplasm of female breast"},
			},
		},
		"bodySite": []map[string]any{
			{
				"extension": []map[string]any{
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-body-location-qualifier",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "261183002", "display": "Upper"}}},
					},
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-laterality-qualifier",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "7771000", "display": "Left"}}},
					},
					{
						"url":       "http://hl7.org/fhir/StructureDefinition/data-absent-reason",
						"valueCode": "unknown",
					},
				},
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"onsetDateTime":     "2024-09-01",
		"abatementDateTime": "2024-11-15",
		"recordedDate":      "2024-09-10",
		"stage": []map[string]any{
			{
				"summary":    map[string]any{"coding": []map[string]any{{"system": "http://cancerstaging.org", "code": "2A", "display": "IIA"}}},
				"assessment": []map[string]any{{"reference": "Observation/obs-ccrr-tnm-stage"}},
			},
		},
	}

	secondaryCancer := map[string]any{
		"resourceType": "Condition",
		"id":           "cond-ccrr-secondary",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-secondary-cancer-condition"}},
		"extension": []map[string]any{
			{"url": "http://hl7.org/fhir/StructureDefinition/condition-assertedDate", "valueDateTime": "2024-09-12"},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-histology-morphology-behavior",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "82711006", "display": "Infiltrating duct carcinoma"}},
				},
			},
			{
				"url":            "http://hl7.org/fhir/StructureDefinition/condition-related",
				"valueReference": map[string]any{"reference": "Condition/cond-ccrr-primary"},
			},
		},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}}},
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}}},
			{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-tags", "code": "sdoh"}}},
		},
		"code": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "94391008", "display": "Secondary malignant neoplasm of axillary lymph nodes"}},
		},
		"bodySite": []map[string]any{
			{
				"extension": []map[string]any{
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-body-location-qualifier",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "261183002", "display": "Upper"}}},
					},
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-laterality-qualifier",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "7771000", "display": "Left"}}},
					},
				},
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "68171009", "display": "Axillary lymph node structure"}},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"onsetDateTime":     "2024-09-12",
		"abatementDateTime": "2024-11-15",
		"recordedDate":      "2024-09-12",
	}

	bodyStruct := map[string]any{
		"resourceType": "BodyStructure",
		"id":           "bs-ccrr-breast-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-volume"}},
		"identifier":   []map[string]any{{"system": "http://hospital.smarthealthit.org/volumes", "value": "VOL-BREAST-L"}},
		"morphology":   map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "228793007", "display": "Planning target volume"}}},
		"location":     map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}}},
		"locationQualifier": []map[string]any{
			{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "7771000", "display": "Left"}}},
		},
		"patient": map[string]any{"reference": "Patient/" + patID},
	}

	radioSummary := map[string]any{
		"resourceType": "Procedure",
		"id":           "proc-ccrr-radiotherapy",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-course-summary"}},
		"extension": []map[string]any{
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-procedure-intent",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "373808002", "display": "Curative - procedure intent"}}},
			},
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-treatment-termination-reason",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182992009", "display": "Treatment completed"}}},
			},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-modality-and-technique",
				"extension": []map[string]any{
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-modality",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "1156506007", "display": "External beam radiation therapy using photons"}}},
					},
					{
						"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-technique",
						"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "441799006", "display": "Intensity modulated radiation therapy"}}},
					},
				},
			},
			{
				"url":              "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-sessions",
				"valueUnsignedInt": 15,
			},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-dose-delivered-to-volume",
				"extension": []map[string]any{
					{"url": "volume", "valueReference": map[string]any{"reference": "BodyStructure/bs-ccrr-breast-1"}},
					{"url": "totalDoseDelivered", "valueQuantity": map[string]any{"value": 4005, "unit": "cGy", "system": "http://unitsofmeasure.org", "code": "cGy"}},
					{"url": "fractionsDelivered", "valueUnsignedInt": 15},
				},
			},
		},
		"status":          "completed",
		"category":        map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "108290001", "display": "Radiation oncology AND/OR radiotherapy"}}},
		"code":            map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "1217123003", "display": "Radiotherapy course of treatment"}}},
		"subject":         map[string]any{"reference": "Patient/" + patID},
		"performedPeriod": map[string]any{"start": "2024-10-01", "end": "2024-10-21"},
		"reasonCode":      []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"reasonReference": []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"bodySite":        []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"}}}},
	}

	probCond := map[string]any{
		"resourceType":       "Condition",
		"id":                 "cond-ccrr-problem-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"}},
		"extension":          []map[string]any{{"url": "http://hl7.org/fhir/StructureDefinition/condition-assertedDate", "valueDateTime": "2023-05-01"}},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}}},
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}}},
			{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-tags", "code": "sdoh"}}},
		},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"onsetDateTime":     "2023-05-01",
		"abatementDateTime": "2024-08-01",
		"recordedDate":      "2023-05-01",
	}

	allergyRes := map[string]any{
		"resourceType":       "AllergyIntolerance",
		"id":                 "allergy-ccrr-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-allergyintolerance"}},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"}}},
		"code":               map[string]any{"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}}},
		"patient":            map[string]any{"reference": "Patient/" + patID},
		"reaction": []map[string]any{
			{"manifestation": []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "247472004", "display": "Hives"}}}}},
		},
	}

	medRes := map[string]any{
		"resourceType": "Medication",
		"id":           "med-ccrr-paclitaxel",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medication"}},
		"code":         map[string]any{"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "56946", "display": "Paclitaxel"}}},
	}

	medAdminRes := map[string]any{
		"resourceType": "MedicationAdministration",
		"id":           "ma-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-administration"}},
		"extension": []map[string]any{
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-procedure-intent",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "373808002", "display": "Curative - procedure intent"}}},
			},
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-treatment-termination-reason",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182992009", "display": "Treatment completed"}}},
			},
		},
		"status":       "completed",
		"statusReason": []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182856006", "display": "Drug stock out"}}}},
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "56946", "display": "Paclitaxel"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"context":           map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-20T10:00:00Z",
		"performer":         []map[string]any{{"actor": map[string]any{"reference": "Practitioner/prac-ccrr-1"}}},
		"reasonCode":        []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"reasonReference":   []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"note":              []map[string]any{{"text": "Infusion tolerated well"}},
		"dosage": map[string]any{
			"text":  "175 mg/m2 IV over 3 hours",
			"route": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "47625008", "display": "Intravenous route"}}},
			"dose":  map[string]any{"value": 300, "unit": "mg", "system": "http://unitsofmeasure.org", "code": "mg"},
		},
	}

	medStmtRes := map[string]any{
		"resourceType": "MedicationStatement",
		"id":           "ms-ccrr-1",
		"status":       "active",
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "10324", "display": "Tamoxifen"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"context":           map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-10-25",
		"dateAsserted":      "2024-10-25",
		"reasonReference":   []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"dosage":            []map[string]any{{"text": "20 mg PO daily"}},
	}

	medReqRes := map[string]any{
		"resourceType": "MedicationRequest",
		"id":           "mr-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-request"}},
		"extension": []map[string]any{
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-procedure-intent",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "373808002", "display": "Curative - procedure intent"}}},
			},
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-treatment-termination-reason",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182992009", "display": "Treatment completed"}}},
			},
		},
		"status":          "active",
		"intent":          "order",
		"category":        []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/medicationrequest-category", "code": "outpatient"}}}},
		"reportedBoolean": false,
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "10324", "display": "Tamoxifen"}},
		},
		"subject":         map[string]any{"reference": "Patient/" + patID},
		"encounter":       map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"authoredOn":      "2024-10-25",
		"requester":       map[string]any{"reference": "Practitioner/prac-ccrr-1"},
		"reasonCode":      []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"reasonReference": []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"dosageInstruction": []map[string]any{
			{
				"text":   "Take 1 tablet (20 mg) by mouth daily",
				"timing": map[string]any{"repeat": map[string]any{"frequency": 1, "period": 1, "periodUnit": "d"}},
				"route":  map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "26643006", "display": "Oral route"}}},
				"doseAndRate": []map[string]any{
					{"doseQuantity": map[string]any{"value": 20, "unit": "mg", "system": "http://unitsofmeasure.org", "code": "mg"}},
				},
			},
		},
		"dispenseRequest": map[string]any{
			"numberOfRepeatsAllowed": 3,
			"quantity":               map[string]any{"value": 30, "unit": "TAB", "system": "http://terminology.hl7.org/CodeSystem/v3-orderableDrugForm", "code": "TAB"},
		},
	}

	odhWork := map[string]any{
		"resourceType": "Observation",
		"id":           "obs-ccrr-odh-work",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/odh/StructureDefinition/odh-UsualWork"}},
		"status":       "final",
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"}}}},
		"code":         map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21843-8", "display": "History of Usual occupation"}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"effectivePeriod": map[string]any{
			"start": "2005-01-01",
		},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "urn:oid:2.16.840.1.114222.4.11.7186", "code": "3255", "display": "Registered nurses [3255]"},
				{"system": "2.16.840.1.114222.4.11.7186", "code": "3255", "display": "Registered nurses [3255]"},
				{"system": "urn:oid:2.16.840.1.114222.4.11.7901", "code": "29-1141.00.007136", "display": "Registered Nurse"},
				{"system": "2.16.840.1.114222.4.11.7901", "code": "29-1141.00.007136", "display": "Registered Nurse"},
			},
		},
		"component": []map[string]any{
			{
				"code": map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21844-6", "display": "History of Usual industry"}}},
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{"system": "urn:oid:2.16.840.1.114222.4.11.7187", "code": "8190", "display": "Hospitals [8190]"},
						{"system": "2.16.840.1.114222.4.11.7187", "code": "8190", "display": "Hospitals [8190]"},
						{"system": "urn:oid:2.16.840.1.114222.4.11.7900", "code": "622110.002698", "display": "General Medical and Surgical Hospitals"},
						{"system": "2.16.840.1.114222.4.11.7900", "code": "622110.002698", "display": "General Medical and Surgical Hospitals"},
					},
				},
			},
		},
	}

	obsLab := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-lab-er",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "85337-4", "display": "Estrogen receptor Ag [Presence] in Breast cancer specimen by Immune stain"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T11:00:00Z",
		"performer":         []map[string]any{{"reference": "Organization/org-ccrr-1"}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "10828004", "display": "Positive"}},
		},
	}

	drLab := map[string]any{
		"resourceType":      "DiagnosticReport",
		"id":                "dr-ccrr-lab-1",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "24323-8", "display": "Comprehensive metabolic 2000 panel"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-10T11:00:00Z",
		"issued":            "2024-09-10T12:00:00Z",
		"performer":         []map[string]any{{"reference": "Organization/org-ccrr-1"}},
		"result":            []map[string]any{{"reference": "Observation/obs-ccrr-lab-er"}},
	}

	docRef := map[string]any{
		"resourceType": "DocumentReference",
		"id":           "docref-ccrr-note-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference"}},
		"identifier":   []map[string]any{{"system": "http://hospital.smarthealthit.org/docs", "value": "DOC-CCRR-001"}},
		"status":       "current",
		"type":         map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "11488-4", "display": "Consult note"}}},
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-documentreference-category", "code": "clinical-note"}}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"date":         "2024-09-10T13:00:00Z",
		"author":       []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"custodian":    map[string]any{"reference": "Organization/org-ccrr-1"},
		"content": []map[string]any{
			{
				"attachment": map[string]any{
					"contentType": "text/plain",
					"data":        base64.StdEncoding.EncodeToString([]byte("Oncology Consultation Note: Stage IIA ER+ breast cancer.")),
					"url":         baseURL + "/Binary/docref-ccrr-note-1",
				},
				"format": map[string]any{"system": "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode", "code": "urn:ihe:iti:xds:2017:mimeTypeSufficient"},
			},
		},
		"context": map[string]any{
			"encounter": []map[string]any{{"reference": "Encounter/enc-ccrr-1"}},
			"period":    map[string]any{"start": "2024-09-10T09:00:00Z", "end": "2024-09-10T09:45:00Z"},
		},
	}

	drNote := map[string]any{
		"resourceType":      "DiagnosticReport",
		"id":                "dr-ccrr-note-1",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-note"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://loinc.org", "code": "LP7839-6", "display": "Pathology"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "60568-3", "display": "Pathology Synoptic report"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-10T11:30:00Z",
		"issued":            "2024-09-10T12:30:00Z",
		"performer":         []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"media":             []map[string]any{{"link": map[string]any{"display": "Pathology Image"}}},
		"presentedForm": []map[string]any{
			{"contentType": "text/plain", "data": base64.StdEncoding.EncodeToString([]byte("Pathology narrative report.")), "url": baseURL + "/Binary/dr-ccrr-note-1"},
		},
	}

	srPlan := map[string]any{
		"resourceType":       "ServiceRequest",
		"id":                 "sr-ccrr-plan-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-servicerequest"}},
		"status":             "active",
		"intent":             "plan",
		"category":           []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "387713003", "display": "Surgical procedure"}}}},
		"code":               map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "392021009", "display": "Lumpectomy of breast"}}},
		"subject":            map[string]any{"reference": "Patient/" + patID},
		"encounter":          map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"occurrenceDateTime": "2024-12-01",
		"authoredOn":         "2024-09-10",
		"requester":          map[string]any{"reference": "Practitioner/prac-ccrr-1"},
		"reasonCode":         []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
	}

	carePlanRes := map[string]any{
		"resourceType": "CarePlan",
		"id":           "cp-ccrr-plan-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careplan"}},
		"text":         xhtml("Multidisciplinary Breast Oncology Care Plan: Lumpectomy followed by adjuvant radiation and endocrine therapy."),
		"status":       "active",
		"intent":       "plan",
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/careplan-category", "code": "assess-plan"}}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
	}

	surgProc := map[string]any{
		"resourceType":      "Procedure",
		"id":                "proc-ccrr-lumpectomy",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-procedure"}},
		"basedOn":           []map[string]any{{"reference": "ServiceRequest/sr-ccrr-plan-1"}},
		"status":            "completed",
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "392021009", "display": "Lumpectomy of breast"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"performedDateTime": "2024-09-18",
		"performer":         []map[string]any{{"actor": map[string]any{"reference": "Practitioner/prac-ccrr-1"}}},
		"reasonCode":        []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
	}

	vitalObs := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-weight",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-weight"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T09:05:00Z",
		"valueQuantity":     map[string]any{"value": 64.5, "unit": "kg", "system": "http://unitsofmeasure.org", "code": "kg"},
	}

	smokingObs := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-smoking",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-smokingstatus"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "72166-2", "display": "Tobacco smoking status"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T09:05:00Z",
		"issued":            "2024-09-10T09:10:00Z",
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "266919005", "display": "Never smoked tobacco"}},
		},
	}

	section := func(title, sys, code, narrative string, refs ...string) map[string]any {
		ent := make([]map[string]any, 0, len(refs))
		for _, ref := range refs {
			ent = append(ent, map[string]any{"reference": ref})
		}
		return map[string]any{
			"title": title,
			"code":  map[string]any{"coding": []map[string]any{{"system": sys, "code": code, "display": title}}},
			"text":  xhtml(narrative),
			"entry": ent,
		}
	}

	compID := "ccrr-comp-" + patID
	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-composition"}},
		"identifier":   map[string]any{"system": "urn:ietf:rfc:3986", "value": "urn:uuid:770e8400-e29b-41d4-a716-446655440077"},
		"status":       "final",
		"type":         map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "72134-0", "display": "Cancer event report"}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"encounter":    map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"date":         nowStr,
		"author": []map[string]any{
			{"reference": "Practitioner/prac-ccrr-1"},
			{"reference": "PractitionerRole/pr-ccrr-1"},
			{"reference": "Organization/org-ccrr-1"},
		},
		"title": "Central Cancer Registry Report (CCRR)",
		"section": []map[string]any{
			section("Primary Cancer Condition Section", "http://snomed.info/sct", "363346000", "Primary Malignant Neoplasm of Left Breast", "Condition/cond-ccrr-primary"),
			section("Secondary Cancer Condition Section", "http://snomed.info/sct", "128462008", "Secondary Malignant Neoplasm of Axillary Lymph Nodes", "Condition/cond-ccrr-secondary"),
			section("Cancer Stage Group Section", "http://loinc.org", "21908-9", "AJCC 8th Edition Clinical Stage IIA", "Observation/obs-ccrr-tnm-stage"),
			section("Radiotherapy Course Summary Section", "http://snomed.info/sct", "1217123003", "External Beam Photon IMRT 4005 cGy in 15 Fractions", "Procedure/proc-ccrr-radiotherapy"),
			section("Problem Section", "http://loinc.org", "11450-4", "Active Problem List", "Condition/cond-ccrr-problem-1"),
			section("Allergies and Intolerances Section", "http://loinc.org", "48765-2", "Penicillin Allergy", "AllergyIntolerance/allergy-ccrr-1"),
			section("Medications Administered Section", "http://loinc.org", "29549-3", "Paclitaxel Chemotherapy Infusion", "MedicationAdministration/ma-ccrr-1", "Medication/med-ccrr-paclitaxel"),
			section("Medications Section", "http://loinc.org", "10160-0", "Tamoxifen Maintenance Therapy", "MedicationStatement/ms-ccrr-1", "MedicationAdministration/ma-ccrr-1", "Medication/med-ccrr-paclitaxel"),
			section("Occupational Data for Health Section", "http://loinc.org", "74165-2", "Usual Work: Registered Nurse in Hospital", "Observation/obs-ccrr-odh-work"),
			section("Results Section", "http://loinc.org", "30954-2", "Estrogen Receptor Positive Laboratory Results", "Observation/obs-ccrr-lab-er", "DiagnosticReport/dr-ccrr-lab-1"),
			section("Notes Section", "http://loinc.org", "28650-0", "Oncology Consultation and Pathology Notes", "DocumentReference/docref-ccrr-note-1", "DiagnosticReport/dr-ccrr-note-1"),
			section("Plan of Treatment Section", "http://loinc.org", "18776-5", "Adjuvant Endocrine and Surgical Plan", "MedicationRequest/mr-ccrr-1", "Medication/med-ccrr-paclitaxel", "ServiceRequest/sr-ccrr-plan-1", "CarePlan/cp-ccrr-plan-1"),
			section("History of Procedures Section", "http://loinc.org", "47519-4", "Lumpectomy of Left Breast", "Procedure/proc-ccrr-lumpectomy"),
			section("Vital Signs Section", "http://loinc.org", "8716-3", "Body Weight 64.5 kg", "Observation/obs-ccrr-weight"),
			section("Social History Section", "http://loinc.org", "29762-2", "Never Smoked Tobacco", "Observation/obs-ccrr-smoking"),
		},
	}

	resources := []map[string]any{
		compRes,
		patRes,
		encRes,
		orgRes,
		pracRes,
		prRes,
		locRes,
		epRes,
		primaryCancer,
		secondaryCancer,
		tnmStage,
		tnmT,
		radioSummary,
		bodyStruct,
		probCond,
		allergyRes,
		medAdminRes,
		medStmtRes,
		medReqRes,
		medRes,
		odhWork,
		obsLab,
		drLab,
		docRef,
		drNote,
		srPlan,
		carePlanRes,
		surgProc,
		vitalObs,
		smokingObs,
	}
	entries := make([]map[string]any, 0, len(resources))
	for _, res := range resources {
		rt, _ := res["resourceType"].(string)
		id, _ := res["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  baseURL + "/" + rt + "/" + id,
			"resource": res,
		})
	}

	return map[string]any{
		"resourceType": "Bundle",
		"id":           "ccrr-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-content-bundle"},
		},
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:880e8400-e29b-41d4-a716-446655440066",
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry":     entries,
	}
}
