package main

func cohortRobertAndElenaEntries() []map[string]any {
	return []map[string]any{
		// 4. Patient 2: Robert Frost (Type 2 Diabetes, Inpatient admission)
		putEntry("Patient/pat-robert-002", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-robert-002",
			"active":       true,
			"gender":       "male",
			"birthDate":    "1962-11-03",
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/mrn", "value": "MRN-1002"},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Frost", "given": []string{"Robert", "James"}},
			},
			"address": []map[string]any{
				{"line": []string{"100 Broadway"}, "city": "New York", "state": "NY", "postalCode": "10001"},
			},
			"generalPractitioner": []map[string]any{
				{"reference": "Practitioner/prac-primary-2"},
			},
		}),
		putEntry("Encounter/enc-robert-001", map[string]any{
			"resourceType": "Encounter",
			"id":           "enc-robert-001",
			"status":       "finished",
			"class": map[string]any{
				"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode",
				"code":   "IMP",
			},
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://snomed.info/sct", "code": "32485007", "display": "Hospital admission"},
					},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"participant": []map[string]any{
				{
					"individual": map[string]any{"reference": "Practitioner/prac-primary-2"},
				},
			},
			"period": map[string]any{
				"start": "2026-02-10T08:00:00Z",
				"end":   "2026-02-12T14:00:00Z",
			},
		}),
		putEntry("Condition/cond-robert-t2d", map[string]any{
			"resourceType": "Condition",
			"id":           "cond-robert-t2d",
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
						{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "encounter-diagnosis", "display": "Encounter Diagnosis"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "44054006", "display": "Type 2 diabetes mellitus"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-robert-001",
			},
			"onsetDateTime": "2020-03-15T00:00:00Z",
			"_recordedDate": map[string]any{
				"extension": []map[string]any{
					{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "unknown"},
				},
			},
		}),
		putEntry("Observation/obs-robert-hba1c", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-robert-hba1c",
			"status":       "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "4548-4", "display": "Hemoglobin A1c/Hemoglobin.total in Blood"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-primary-2"},
			},
			"effectiveDateTime": "2026-02-10T10:30:00Z",
			"valueQuantity": map[string]any{
				"value":  7.4,
				"unit":   "%",
				"system": "http://unitsofmeasure.org",
				"code":   "%",
			},
		}),
		putEntry("Observation/obs-robert-wt", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-robert-wt",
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
					{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-primary-2"},
			},
			"effectiveDateTime": "2026-02-10T08:30:00Z",
			"valueQuantity": map[string]any{
				"value":  88.5,
				"unit":   "kg",
				"system": "http://unitsofmeasure.org",
				"code":   "kg",
			},
		}),
		putEntry("MedicationRequest/medreq-robert-metformin", map[string]any{
			"resourceType": "MedicationRequest",
			"id":           "medreq-robert-metformin",
			"status":       "active",
			"intent":       "order",
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-robert-001",
			},
			"requester": map[string]any{
				"reference": "Practitioner/prac-primary-2",
			},
			"authoredOn": "2026-02-10T11:00:00Z",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "861004", "display": "metformin hydrochloride 1000 MG Oral Tablet"},
				},
			},
		}),
		putEntry("Procedure/proc-robert-foot-exam", map[string]any{
			"resourceType": "Procedure",
			"id":           "proc-robert-foot-exam",
			"status":       "completed",
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "401191002", "display": "Diabetic foot examination"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-robert-001",
			},
			"performedDateTime": "2026-02-10T09:00:00Z",
		}),
		putEntry("DiagnosticReport/dr-robert-diabetes", map[string]any{
			"resourceType": "DiagnosticReport",
			"id":           "dr-robert-diabetes",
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
					{"system": "http://loinc.org", "code": "4548-4", "display": "Hemoglobin A1c/Hemoglobin.total in Blood"},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/pat-robert-002",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-robert-001",
			},
			"effectiveDateTime": "2026-02-10T10:30:00Z",
			"issued":            "2026-02-10T11:15:00Z",
			"performer": []map[string]any{
				{"reference": "Organization/org-metro-lab"},
			},
			"result": []map[string]any{
				{"reference": "Observation/obs-robert-hba1c"},
			},
		}),

		// 5. Patient 3: Elena Rostova (Wellness check, active Encounter, COVID-19 Immunization)
		putEntry("Patient/pat-elena-003", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-elena-003",
			"active":       true,
			"gender":       "female",
			"birthDate":    "1994-08-22",
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/mrn", "value": "MRN-1003"},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Rostova", "given": []string{"Elena", "Sofia"}},
			},
			"address": []map[string]any{
				{"line": []string{"200 N Michigan Ave"}, "city": "Chicago", "state": "IL", "postalCode": "60611"},
			},
			"generalPractitioner": []map[string]any{
				{"reference": "Practitioner/prac-primary-2"},
			},
		}),
		putEntry("Encounter/enc-elena-001", map[string]any{
			"resourceType": "Encounter",
			"id":           "enc-elena-001",
			"status":       "in-progress",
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
				"reference": "Patient/pat-elena-003",
			},
			"participant": []map[string]any{
				{
					"individual": map[string]any{"reference": "Practitioner/prac-primary-2"},
				},
			},
			"period": map[string]any{
				"start": "2026-03-01T11:00:00Z",
				"_end": map[string]any{
					"extension": []map[string]any{
						{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "unknown"},
					},
				},
			},
			"reasonCode": []map[string]any{
				{
					"extension": []map[string]any{
						{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "unknown"},
					},
				},
			},
		}),
		putEntry("Observation/obs-elena-hr", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-elena-hr",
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
				"reference": "Patient/pat-elena-003",
			},
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-primary-2"},
			},
			"effectiveDateTime": "2026-03-01T11:10:00Z",
			"valueQuantity": map[string]any{
				"value":  64.0,
				"unit":   "beats/minute",
				"system": "http://unitsofmeasure.org",
				"code":   "/min",
			},
		}),
		putEntry("Immunization/imm-elena-covid", map[string]any{
			"resourceType": "Immunization",
			"id":           "imm-elena-covid",
			"status":       "completed",
			"vaccineCode": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/sid/cvx", "code": "207", "display": "COVID-19, mRNA, LNP-S, PF, 100 mcg/0.5mL dose or 50 mcg/0.25mL dose"},
				},
			},
			"patient": map[string]any{
				"reference": "Patient/pat-elena-003",
			},
			"encounter": map[string]any{
				"reference": "Encounter/enc-elena-001",
			},
			"occurrenceDateTime": "2026-03-01T11:20:00Z",
			"lotNumber":          "FLINT-LOT-2026A",
		}),
	}
}
