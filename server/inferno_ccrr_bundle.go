package server

import (
	"fmt"
	"net/http"
)

func ccrrXHTML(text string) map[string]any {
	return map[string]any{
		"status": "generated",
		"div":    fmt.Sprintf(`<div xmlns="http://www.w3.org/1999/xhtml"><p>%s</p></div>`, text),
	}
}

// buildCCRRContentBundle constructs a complete HL7 Central Cancer Registry Reporting (CCRR v1.0.0)
// ccrr-content-bundle document Bundle containing all 15 Composition sections and MustSupport elements.
func (s *Server) buildCCRRContentBundle(r *http.Request, patID, icdCode, nowStr string) map[string]any {
	if icdCode == "" {
		icdCode = "C50.919"
	}
	baseURL := requestBaseOrigin(r) + "/fhir/r4/ccrr"

	section := func(title, sys, code, narrative string, refs ...string) map[string]any {
		ent := make([]map[string]any, 0, len(refs))
		for _, ref := range refs {
			ent = append(ent, map[string]any{"reference": ref})
		}
		return map[string]any{
			"title": title,
			"code":  map[string]any{"coding": []map[string]any{{"system": sys, "code": code, "display": title}}},
			"text":  ccrrXHTML(narrative),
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

	resources := make([]map[string]any, 0, 30)
	resources = append(resources, compRes)
	resources = append(resources, ccrrCoreActorResources(patID, baseURL)...)
	resources = append(resources, ccrrOncologyResources(patID, icdCode)...)
	resources = append(resources, ccrrClinicalResources(patID, baseURL)...)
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

func ccrrCoreActorResources(patID, baseURL string) []map[string]any {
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

	return []map[string]any{
		patRes,
		encRes,
		orgRes,
		pracRes,
		prRes,
		locRes,
		epRes,
	}
}

func ccrrOncologyResources(patID, icdCode string) []map[string]any {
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

	return []map[string]any{
		primaryCancer,
		secondaryCancer,
		tnmStage,
		tnmT,
		radioSummary,
		bodyStruct,
	}
}
