package main

func cohortAliceUSCoreObservationsEntries() []map[string]any {
	return []map[string]any{
		putEntry("Provenance/prov-alice-001", map[string]any{
			"resourceType": "Provenance",
			"id":           "prov-alice-001",
			"target": []map[string]any{
				{"reference": "Patient/pat-alice-001"},
				{"reference": "Condition/cond-alice-htn"},
				{"reference": "Observation/obs-alice-bp"},
				{"reference": "DocumentReference/docref-alice-adi"},
				{"reference": "Observation/obs-alice-adi-doc"},
			},
			"recorded": "2026-01-15T10:10:00Z",
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/provenance-participant-type", "code": "author", "display": "Author"},
						},
					},
					"who":        map[string]any{"reference": "Practitioner/prac-cardiology-1"},
					"onBehalfOf": map[string]any{"reference": "Organization/org-flint-health"},
				},
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-provenance-participant-type", "code": "transmitter", "display": "Transmitter"},
						},
					},
					"who":        map[string]any{"reference": "Practitioner/prac-cardiology-1"},
					"onBehalfOf": map[string]any{"reference": "Organization/org-flint-health"},
				},
			},
		}),
		putEntry("Condition/cond-alice-health-concern", map[string]any{
			"resourceType": "Condition",
			"id":           "cond-alice-health-concern",
			"extension": []map[string]any{
				{
					"url":           "http://hl7.org/fhir/StructureDefinition/condition-assertedDate",
					"valueDateTime": "2026-01-15T09:18:00Z",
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
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/condition-category", "code": "health-concern", "display": "Health Concern"},
					},
				},
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "sdoh", "display": "SDOH"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "733423003", "display": "Food insecurity"},
				},
			},
			"subject":      map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":    map[string]any{"reference": "Encounter/enc-alice-001"},
			"recorder":     map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"recordedDate": "2026-01-15T09:18:00Z",
		}),
		putEntry("DiagnosticReport/dr-alice-radiology", map[string]any{
			"resourceType": "DiagnosticReport",
			"id":           "dr-alice-radiology",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://loinc.org", "code": "LP29684-5", "display": "Radiology"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "30746-2", "display": "Portable XR Chest Views"},
				},
			},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":         map[string]any{"reference": "Encounter/enc-alice-001"},
			"effectiveDateTime": "2026-01-15T09:40:00Z",
			"issued":            "2026-01-15T09:55:00Z",
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"resultsInterpreter": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"media": []map[string]any{
				{"link": map[string]any{"reference": "Media/media-alice-xray"}},
			},
			"presentedForm": []map[string]any{
				{
					"contentType": "text/plain",
					"data":        "Q2hlc3QgWC1yYXk6IG5vcm1hbCBjYXJkaW9tZWRpYXN0aW5hbCBzaWxob3VldHRlLg==",
				},
			},
		}),
		putEntry("Immunization/imm-alice-flu", map[string]any{
			"resourceType": "Immunization",
			"id":           "imm-alice-flu",
			"status":       "completed",
			"vaccineCode": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/sid/cvx", "code": "141", "display": "Influenza, split virus, trivalent, preservative"},
				},
			},
			"patient":            map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":          map[string]any{"reference": "Encounter/enc-alice-001"},
			"occurrenceDateTime": "2026-01-15T09:50:00Z",
			"primarySource":      true,
			"lotNumber":          "FLU-LOT-2026B",
			"performer": []map[string]any{
				{"actor": map[string]any{"reference": "Practitioner/prac-cardiology-1"}},
			},
		}),
		putEntry("Observation/obs-alice-resp-rate", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-resp-rate",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "9279-1", "display": "Respiratory rate"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 16.0, "unit": "breaths/minute", "system": "http://unitsofmeasure.org", "code": "/min"},
		}),
		putEntry("Observation/obs-alice-body-temp", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-body-temp",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "8310-5", "display": "Body temperature"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 36.8, "unit": "C", "system": "http://unitsofmeasure.org", "code": "Cel"},
		}),
		putEntry("Observation/obs-alice-body-height", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-body-height",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "8302-2", "display": "Body height"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 165.0, "unit": "cm", "system": "http://unitsofmeasure.org", "code": "cm"},
		}),
		putEntry("Observation/obs-alice-body-weight", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-body-weight",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 64.0, "unit": "kg", "system": "http://unitsofmeasure.org", "code": "kg"},
		}),
		putEntry("Observation/obs-alice-bmi", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-bmi",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "39156-5", "display": "Body mass index (BMI) [Ratio]"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 23.5, "unit": "kg/m2", "system": "http://unitsofmeasure.org", "code": "kg/m2"},
		}),
		putEntry("Observation/obs-alice-pulse-ox", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-pulse-ox",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "59408-5", "display": "Oxygen saturation in Arterial blood by Pulse oximetry"},
					{"system": "http://loinc.org", "code": "2708-6", "display": "Oxygen saturation in Arterial blood"},
				},
			},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 98.0, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"},
			"component": []map[string]any{
				{
					"code":          map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "3151-8", "display": "Inhaled oxygen flow rate"}}},
					"valueQuantity": map[string]any{"value": 2.0, "unit": "L/min", "system": "http://unitsofmeasure.org", "code": "L/min"},
				},
				{
					"code":          map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "3150-0", "display": "Inhaled oxygen concentration"}}},
					"valueQuantity": map[string]any{"value": 28.0, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"},
				},
			},
		}),
		putEntry("Observation/obs-alice-head-circ", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-head-circ",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "9843-4", "display": "Head Occipital-frontal circumference"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 55.0, "unit": "cm", "system": "http://unitsofmeasure.org", "code": "cm"},
		}),
		putEntry("Observation/obs-alice-smoking", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-smoking",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "72166-2", "display": "Tobacco smoking status"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:16:00Z",
			"issued":            "2026-01-15T09:16:00Z",
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "266919005", "display": "Never smoked tobacco"},
				},
			},
		}),
		putEntry("Observation/obs-alice-sdoh", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-sdoh",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "survey", "display": "Survey"}}},
				{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "sdoh", "display": "SDOH"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "93030-5", "display": "Has lack of transportation kept you from medical appointments, meetings, work, or from getting things needed for daily living"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:17:00Z",
			"derivedFrom":       []map[string]any{{"reference": "QuestionnaireResponse/qr-alice-phq9"}},
			"hasMember":         []map[string]any{{"reference": "Observation/obs-alice-sdoh-score"}},
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "LA32-8", "display": "No"},
				},
			},
		}),
		putEntry("Observation/obs-alice-treatment-pref", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-treatment-pref",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "treatment-intervention-preference", "display": "Treatment Intervention Preference"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "75773-2", "display": "Goals, preferences, and priorities for medical treatment Narrative - Reported"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:18:00Z",
			"valueString":       "Full code; prefers conservative non-invasive management first",
		}),
		putEntry("Observation/obs-alice-occupation", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-occupation",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code":            map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "11341-5", "display": "History of Occupation"}}},
			"subject":         map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":       []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectivePeriod": map[string]any{"start": "2018-01-01"},
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "https://www.cdc.gov/niosh/topics/coding/default.html", "code": "15-1252.00", "display": "Software Developers"},
				},
			},
		}),
		putEntry("Observation/obs-alice-pregnancy-status", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-pregnancy-status",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "82810-3", "display": "Pregnancy status"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:18:00Z",
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "60001007", "display": "Not pregnant"},
				},
			},
		}),
		putEntry("Observation/obs-alice-pregnancy-intent", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-pregnancy-intent",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "86645-9", "display": "Pregnancy intention in the next year - Reported"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:18:00Z",
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v3-NullFlavor", "code": "UNK", "display": "unknown"},
				},
			},
		}),
		putEntry("Observation/obs-alice-lab-ldl", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-lab-ldl",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://loinc.org", "code": "13457-7", "display": "Cholesterol in LDL [Mass/volume] in Serum or Plasma by calculation"}},
				"text":   "LDL Cholesterol",
			},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Organization/org-flint-health"}, {"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:25:00Z",
			"valueQuantity":     map[string]any{"value": 112.0, "unit": "mg/dL", "system": "http://unitsofmeasure.org", "code": "mg/dL"},
		}),
		putEntry("Observation/obs-alice-ped-bmi", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-ped-bmi",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "59576-9", "display": "Body mass index (BMI) [Percentile] Per age and sex"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 65.0, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"},
		}),
		putEntry("Observation/obs-alice-ped-hc", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-ped-hc",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "8289-1", "display": "Head Occipital-frontal circumference Percentile"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 52.0, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"},
		}),
		putEntry("Observation/obs-alice-ped-wfh", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-ped-wfh",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs", "display": "Vital Signs"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "77606-2", "display": "Weight-for-length Per age and sex"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:15:00Z",
			"valueQuantity":     map[string]any{"value": 58.0, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"},
		}),
		putEntry("Observation/obs-alice-clinical-result", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-clinical-result",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "imaging", "display": "Imaging"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "18748-4", "display": "Diagnostic imaging study"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":         map[string]any{"reference": "Encounter/enc-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:40:00Z",
			"valueString":       "Normal cardiac silhouette, clear bilateral lung fields",
		}),
		putEntry("MedicationStatement/medstmt-alice-001", map[string]any{
			"resourceType":        "MedicationStatement",
			"id":                  "medstmt-alice-001",
			"status":              "active",
			"medicationReference": map[string]any{"reference": "Medication/med-atorvastatin-001"},
			"subject":             map[string]any{"reference": "Patient/pat-alice-001"},
			"context":             map[string]any{"reference": "Encounter/enc-alice-001"},
			"effectiveDateTime":   "2026-01-15T08:00:00Z",
			"dateAsserted":        "2026-01-15T09:30:00Z",
			"informationSource":   map[string]any{"reference": "Patient/pat-alice-001"},
			"dosage": []map[string]any{
				{"text": "Take 1 tablet by mouth nightly"},
			},
		}),
		putEntry("Media/media-alice-xray", map[string]any{
			"resourceType": "Media",
			"id":           "media-alice-xray",
			"status":       "completed",
			"subject":      map[string]any{"reference": "Patient/pat-alice-001"},
			"content": map[string]any{
				"contentType": "image/png",
				"title":       "Chest X-Ray Image",
			},
		}),
		putEntry("Observation/obs-alice-sexual-orientation", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-sexual-orientation",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "76690-7", "display": "Sexual orientation"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:16:00Z",
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "20430005", "display": "Heterosexual"},
				},
			},
		}),
		putEntry("Observation/obs-alice-clinical-test", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-clinical-test",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-observation-category", "code": "clinical-test", "display": "Clinical Test"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "34534-8", "display": "12 lead EKG panel"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:35:00Z",
			"valueString":       "Normal sinus rhythm",
		}),
		putEntry("Observation/obs-alice-sdoh-score", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-sdoh-score",
			"status":       "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "survey", "display": "Survey"}}},
				{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "sdoh", "display": "SDOH"}}},
			},
			"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "44250-9", "display": "Little interest or pleasure in doing things in last 2 weeks"}}},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"performer":         []map[string]any{{"reference": "Practitioner/prac-cardiology-1"}},
			"effectiveDateTime": "2026-01-15T09:19:00Z",
			"derivedFrom":       []map[string]any{{"reference": "QuestionnaireResponse/qr-alice-phq9"}},
			"valueQuantity":     map[string]any{"value": 0.0, "unit": "{score}", "system": "http://unitsofmeasure.org", "code": "{score}"},
		}),
	}
}
