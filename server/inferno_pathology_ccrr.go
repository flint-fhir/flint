package server

import (
	"encoding/base64"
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
