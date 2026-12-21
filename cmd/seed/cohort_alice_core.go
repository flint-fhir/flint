package main

func cohortDirectoryAndAliceEntries(sexExtension map[string]any) []map[string]any {
	return []map[string]any{
		// 1. Organizations (2) & Location (1)
		putEntry("Organization/org-flint-health", map[string]any{
			"resourceType": "Organization",
			"id":           "org-flint-health",
			"active":       true,
			"name":         "Flint Medical Center",
			"alias":        []string{"Flint Health System"},
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1122334455"},
			},
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/organization-type", "code": "prov", "display": "Healthcare Provider"},
					},
				},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "415-555-0100", "use": "work"},
			},
			"address": []map[string]any{
				{"line": []string{"500 Parnassus Ave"}, "city": "San Francisco", "state": "CA", "postalCode": "94143", "country": "US"},
			},
		}),
		putEntry("Location/loc-flint-cardiology", map[string]any{
			"resourceType": "Location",
			"id":           "loc-flint-cardiology",
			"status":       "active",
			"name":         "Flint Cardiology Ambulatory Clinic",
			"alias":        []string{"Flint Heart Center"},
			"mode":         "instance",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "CARD", "display": "Ambulatory Health Care Facilities; Clinic/Center; Rehabilitation: Cardiac Facilities"},
					},
				},
			},
			"address": map[string]any{
				"line":       []string{"500 Parnassus Ave, Suite 400"},
				"city":       "San Francisco",
				"state":      "CA",
				"postalCode": "94143",
			},
			"managingOrganization": map[string]any{
				"reference": "Organization/org-flint-health",
			},
		}),
		putEntry("Organization/org-metro-lab", map[string]any{
			"resourceType": "Organization",
			"id":           "org-metro-lab",
			"active":       true,
			"name":         "Metro Clinical Reference Laboratory",
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "5544332211"},
			},
			"address": []map[string]any{
				{"line": []string{"250 Park Ave"}, "city": "New York", "state": "NY", "postalCode": "10177"},
			},
		}),

		// 2. Practitioners (2)
		putEntry("Practitioner/prac-cardiology-1", map[string]any{
			"resourceType": "Practitioner",
			"id":           "prac-cardiology-1",
			"active":       true,
			"gender":       "female",
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1234567893"},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Vance", "given": []string{"Eleanor"}, "prefix": []string{"Dr."}},
			},
			"telecom": []map[string]any{
				{"system": "email", "value": "eleanor.vance@cardiology.example.org", "use": "work"},
			},
			"address": []map[string]any{
				{
					"use":        "work",
					"line":       []string{"100 Health Plaza, Suite 300"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02115",
					"country":    "US",
				},
			},
		}),
		putEntry("Practitioner/prac-primary-2", map[string]any{
			"resourceType": "Practitioner",
			"id":           "prac-primary-2",
			"active":       true,
			"gender":       "male",
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1245319599"},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Chen", "given": []string{"Marcus"}, "prefix": []string{"Dr."}},
			},
			"telecom": []map[string]any{
				{"system": "email", "value": "marcus.chen@primarycare.example.org", "use": "work"},
			},
			"address": []map[string]any{
				{
					"use":        "work",
					"line":       []string{"100 Health Plaza, Suite 110"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02115",
					"country":    "US",
				},
			},
		}),

		// 3. Patient 1: Alice Wonderland (Hypertension, Cardiology ambulatory visit)
		putEntry("Patient/pat-alice-001", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-alice-001",
			"active":       true,
			"gender":       "female",
			"birthDate":    "1985-04-12",
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
					"extension": []map[string]any{
						{
							"url": "ombCategory",
							"valueCoding": map[string]any{
								"system":  "urn:oid:2.16.840.1.113883.6.238",
								"code":    "2106-3",
								"display": "White",
							},
						},
						{
							"url":         "text",
							"valueString": "White",
						},
					},
				},
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
					"extension": []map[string]any{
						{
							"url": "ombCategory",
							"valueCoding": map[string]any{
								"system":  "urn:oid:2.16.840.1.113883.6.238",
								"code":    "2186-5",
								"display": "Not Hispanic or Latino",
							},
						},
						{
							"url":         "text",
							"valueString": "Not Hispanic or Latino",
						},
					},
				},
				{
					"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex",
					"valueCode": "F",
				},
				sexExtension,
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-genderIdentity",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://snomed.info/sct",
								"code":    "446141000124107",
								"display": "Identifies as female gender",
							},
						},
					},
				},
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-tribal-affiliation",
					"extension": []map[string]any{
						{
							"url": "tribalAffiliation",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://terminology.hl7.org/CodeSystem/v3-TribalEntityUS",
										"code":    "91",
										"display": "Fort Mojave Indian Tribe of Arizona, California & Nevada",
									},
								},
							},
						},
						{
							"url":          "isEnrolled",
							"valueBoolean": false,
						},
					},
				},
			},
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/mrn", "value": "MRN-1001"},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Wonderland", "given": []string{"Alice", "Marie"}},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "555-010-1001", "use": "mobile"},
				{"system": "email", "value": "alice.wonderland@example.org", "use": "home"},
			},
			"address": []map[string]any{
				{"line": []string{"742 Evergreen Terrace"}, "city": "San Francisco", "state": "CA", "postalCode": "94105", "country": "US"},
			},
			"communication": []map[string]any{
				{
					"language": map[string]any{
						"coding": []map[string]any{
							{"system": "urn:ietf:bcp:47", "code": "en-US", "display": "English (United States)"},
						},
					},
					"preferred": true,
				},
			},
			"generalPractitioner": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"managingOrganization": map[string]any{
				"reference": "Organization/org-flint-health",
			},
		}),
		putEntry("Encounter/enc-alice-001", map[string]any{
			"resourceType": "Encounter",
			"id":           "enc-alice-001",
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-interpreter-needed",
					"valueCoding": map[string]any{
						"system":  "http://snomed.info/sct",
						"code":    "373067005",
						"display": "No (qualifier value)",
					},
				},
			},
			"status": "finished",
			"class": map[string]any{
				"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode",
				"code":   "AMB",
			},
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://snomed.info/sct", "code": "185349003", "display": "Encounter for check up"},
					},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"participant": []map[string]any{
				{
					"individual": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
				},
			},
			"location": []map[string]any{
				{
					"location": map[string]any{"reference": "Location/loc-flint-cardiology"},
				},
			},
			"serviceProvider": map[string]any{
				"reference": "Organization/org-flint-health",
			},
			"period": map[string]any{
				"start": "2026-01-15T09:00:00Z",
				"end":   "2026-01-15T10:00:00Z",
			},
		}),
		putEntry("Condition/cond-alice-htn", map[string]any{
			"resourceType": "Condition",
			"id":           "cond-alice-htn",
			"extension": []map[string]any{
				{
					"url":           "http://hl7.org/fhir/StructureDefinition/condition-assertedDate",
					"valueDateTime": "2024-06-01T00:00:00Z",
				},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"},
				},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"},
				},
			},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item", "display": "Problem List Item"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-alice-001",
			},
			"recorder": map[string]any{
				"reference": "Practitioner/prac-cardiology-1",
			},
			"onsetDateTime": "2024-06-01T00:00:00Z",
			"recordedDate":  "2024-06-01T00:00:00Z",
		}),
		putEntry("Observation/obs-alice-hr", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-hr",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity": map[string]any{
				"value":  76.0,
				"unit":   "beats/minute",
				"system": "http://unitsofmeasure.org",
				"code":   "/min",
			},
		}),
		putEntry("Observation/obs-alice-bp", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-bp",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "85354-9", "display": "Blood pressure panel with all children optional"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"effectiveDateTime": "2026-01-15T09:16:00Z",
			"component": []map[string]any{
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://loinc.org", "code": "8480-6", "display": "Systolic blood pressure"},
						},
					},
					"valueQuantity": map[string]any{
						"value":  138.0,
						"unit":   "mmHg",
						"system": "http://unitsofmeasure.org",
						"code":   "mm[Hg]",
					},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://loinc.org", "code": "8462-4", "display": "Diastolic blood pressure"},
						},
					},
					"valueQuantity": map[string]any{
						"value":  86.0,
						"unit":   "mmHg",
						"system": "http://unitsofmeasure.org",
						"code":   "mm[Hg]",
					},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://loinc.org", "code": "8478-0", "display": "Mean blood pressure"},
						},
					},
					"dataAbsentReason": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/data-absent-reason", "code": "unknown", "display": "Unknown"},
						},
					},
				},
			},
		}),
		putEntry("Observation/obs-alice-avg-bp", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-avg-bp",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "96607-7", "display": "Blood pressure panel mean systolic and mean diastolic"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"effectivePeriod": map[string]any{
				"start": "2026-01-15T09:10:00Z",
				"end":   "2026-01-15T09:17:00Z",
			},
			"component": []map[string]any{
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://loinc.org", "code": "96608-5", "display": "Systolic blood pressure mean"},
						},
					},
					"valueQuantity": map[string]any{
						"value":  132.0,
						"unit":   "mmHg",
						"system": "http://unitsofmeasure.org",
						"code":   "mm[Hg]",
					},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://loinc.org", "code": "96609-3", "display": "Diastolic blood pressure mean"},
						},
					},
					"valueQuantity": map[string]any{
						"value":  82.0,
						"unit":   "mmHg",
						"system": "http://unitsofmeasure.org",
						"code":   "mm[Hg]",
					},
				},
			},
		}),
		putEntry("Observation/obs-alice-care-pref", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-care-pref",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "care-experience-preference", "display": "Care Experience Preference"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "95541-9", "display": "Care experience preference"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"effectiveDateTime": "2026-01-15T09:18:00Z",
			"valueString":       "Prefers morning appointments and digital portal messaging",
		}),
		putEntry("MedicationRequest/medreq-alice-lisinopril", map[string]any{
			"resourceType":    "MedicationRequest",
			"id":              "medreq-alice-lisinopril",
			"status":          "active",
			"intent":          "order",
			"reportedBoolean": false,
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/medicationrequest-category", "code": "outpatient", "display": "Outpatient"},
					},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-alice-001",
			},
			"requester": map[string]any{
				"reference": "Practitioner/prac-cardiology-1",
			},
			"authoredOn": "2026-01-15T09:30:00Z",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/sid/ndc", "code": "0591-0407-01", "display": "Lisinopril, 100 TABLET in 1 BOTTLE, PLASTIC (0591-0407-01) (package)"},
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "314076", "display": "Lisinopril 10 MG Oral Tablet"},
				},
			},
			"dosageInstruction": []map[string]any{
				{
					"text": "Take 1 tablet (10 mg) by mouth once daily",
					"timing": map[string]any{
						"repeat": map[string]any{
							"frequency":  1,
							"period":     1.0,
							"periodUnit": "d",
						},
					},
					"route": map[string]any{
						"coding": []map[string]any{
							{"system": "http://snomed.info/sct", "code": "26643006", "display": "Oral route"},
						},
					},
					"doseAndRate": []map[string]any{
						{
							"doseQuantity": map[string]any{
								"value":  10.0,
								"unit":   "mg",
								"system": "http://unitsofmeasure.org",
								"code":   "mg",
							},
						},
					},
				},
			},
			"dispenseRequest": map[string]any{
				"numberOfRepeatsAllowed": 3,
				"quantity": map[string]any{
					"value":  30.0,
					"unit":   "TAB",
					"system": "http://terminology.hl7.org/CodeSystem/v3-orderableDrugForm",
					"code":   "TAB",
				},
			},
		}),
		putEntry("AllergyIntolerance/allergy-alice-penicillin", map[string]any{
			"resourceType": "AllergyIntolerance",
			"id":           "allergy-alice-penicillin",
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"},
				},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"},
				},
			},
			"criticality": "high",
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"},
				},
			},
			"patient": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"recorder": map[string]any{
				"reference": "Practitioner/prac-cardiology-1",
			},
		}),
		putEntry("Procedure/proc-alice-ecg", map[string]any{
			"resourceType": "Procedure",
			"id":           "proc-alice-ecg",
			"status":       "completed",
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "29303009", "display": "Electrocardiographic procedure"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-alice-001",
			},
			"performedDateTime": "2026-01-15T09:20:00Z",
			"performer": []map[string]any{
				{
					"actor": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
				},
			},
		}),
		putEntry("Specimen/spec-alice-blood", map[string]any{
			"resourceType": "Specimen",
			"id":           "spec-alice-blood",
			"status":       "available",
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/specimens", "value": "SPEC-ALICE-001"},
			},
			"accessionIdentifier": map[string]any{
				"system": "https://flint-fhir.io/identifiers/accessions",
				"value":  "ACC-2026-0001",
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "119297000", "display": "Blood specimen"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"receivedTime": "2026-01-15T09:22:00Z",
			"collection": map[string]any{
				"collector": map[string]any{
					"reference": "Practitioner/prac-cardiology-1",
				},
				"collectedDateTime": "2026-01-15T09:20:00Z",
			},
		}),
		putEntry("DiagnosticReport/dr-alice-cardiac", map[string]any{
			"resourceType": "DiagnosticReport",
			"id":           "dr-alice-cardiac",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "24323-8", "display": "Comprehensive metabolic 2000 panel - Serum or Plasma"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-alice-001",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-alice-001",
			},
			"effectiveDateTime": "2026-01-15T09:25:00Z",
			"issued":            "2026-01-15T09:45:00Z",
			"performer": []map[string]any{
				{"reference": "Organization/org-flint-health"},
			},
			"resultsInterpreter": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"specimen": []map[string]any{
				{"reference": "Specimen/spec-alice-blood"},
			},
			"result": []map[string]any{
				{"reference": "Observation/obs-alice-hr"},
			},
		}),
	}
}
