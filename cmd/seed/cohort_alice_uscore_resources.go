package main

func cohortAliceUSCoreResourcesEntries() []map[string]any {
	return []map[string]any{
		// 6. Complete US Core v6.1.0 & v7.0.0 + HL7 IPA Resource Types & Sub-Profiles for Alice (pat-alice-001)
		putEntry("PractitionerRole/pracrole-cardiology-1", map[string]any{
			"resourceType": "PractitionerRole",
			"id":           "pracrole-cardiology-1",
			"active":       true,
			"practitioner": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"organization": map[string]any{"reference": "Organization/org-flint-health"},
			"location": []map[string]any{
				{"reference": "Location/loc-flint-cardiology"},
			},
			"code": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X", "display": "Cardiovascular Disease Physician"},
					},
				},
			},
			"specialty": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X", "display": "Cardiovascular Disease Physician"},
					},
				},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "555-019-2000", "use": "work"},
			},
		}),
		putEntry("RelatedPerson/relperson-alice-spouse", map[string]any{
			"resourceType": "RelatedPerson",
			"id":           "relperson-alice-spouse",
			"active":       true,
			"patient":      map[string]any{"reference": "Patient/pat-alice-001"},
			"relationship": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "SPS", "display": "spouse"},
					},
				},
			},
			"name": []map[string]any{
				{"use": "official", "family": "Wonderland", "given": []string{"Arthur"}},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "555-010-1002", "use": "mobile"},
			},
			"address": []map[string]any{
				{"line": []string{"742 Evergreen Terrace"}, "city": "San Francisco", "state": "CA", "postalCode": "94105", "country": "US"},
			},
		}),
		putEntry("Medication/med-atorvastatin-001", map[string]any{
			"resourceType": "Medication",
			"id":           "med-atorvastatin-001",
			"status":       "active",
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "617312", "display": "atorvastatin 10 MG Oral Tablet"},
				},
			},
		}),
		putEntry("MedicationRequest/medreq-alice-atorvastatin-ref", map[string]any{
			"resourceType":    "MedicationRequest",
			"id":              "medreq-alice-atorvastatin-ref",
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
			"subject":             map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":           map[string]any{"reference": "Encounter/enc-alice-001"},
			"requester":           map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"authoredOn":          "2026-01-15T09:32:00Z",
			"medicationReference": map[string]any{"reference": "Medication/med-atorvastatin-001"},
			"dosageInstruction": []map[string]any{
				{
					"text": "Take 1 tablet (20 mg) by mouth once nightly",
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
								"value":  20.0,
								"unit":   "mg",
								"system": "http://unitsofmeasure.org",
								"code":   "mg",
							},
						},
					},
				},
			},
		}),
		putEntry("MedicationDispense/meddisp-alice-lisinopril", map[string]any{
			"resourceType": "MedicationDispense",
			"id":           "meddisp-alice-lisinopril",
			"status":       "completed",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/sid/ndc", "code": "0591-0407-01", "display": "Lisinopril, 100 TABLET in 1 BOTTLE, PLASTIC (0591-0407-01) (package)"},
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "314076", "display": "Lisinopril 10 MG Oral Tablet"},
				},
			},
			"subject": map[string]any{"reference": "Patient/pat-alice-001"},
			"context": map[string]any{"reference": "Encounter/enc-alice-001"},
			"performer": []map[string]any{
				{"actor": map[string]any{"reference": "Practitioner/prac-cardiology-1"}},
			},
			"authorizingPrescription": []map[string]any{
				{"reference": "MedicationRequest/medreq-alice-lisinopril"},
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "FF", "display": "First Fill"},
				},
			},
			"quantity": map[string]any{
				"value":  30.0,
				"unit":   "TAB",
				"system": "http://terminology.hl7.org/CodeSystem/v3-orderableDrugForm",
				"code":   "TAB",
			},
			"whenHandedOver": "2026-01-15T10:30:00Z",
			"substitution":   map[string]any{"wasSubstituted": false},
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
		}),
		putEntry("Coverage/cov-alice-medicare", map[string]any{
			"resourceType": "Coverage",
			"id":           "cov-alice-medicare",
			"status":       "active",
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/memberid", "value": "MEM-ALICE-001"},
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "https://nahdo.org/sopt", "code": "1", "display": "MEDICARE"},
				},
			},
			"subscriberId": "SUB-ALICE-001",
			"beneficiary":  map[string]any{"reference": "Patient/pat-alice-001"},
			"relationship": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/subscriber-relationship", "code": "self", "display": "Self"},
				},
			},
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"payor": []map[string]any{
				{"reference": "Organization/org-flint-health"},
			},
			"class": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/coverage-class", "code": "group"},
						},
					},
					"value": "GRP-CARDIO-100",
					"name":  "Flint Preferred Group Plan",
				},
			},
		}),
		putEntry("Goal/goal-alice-bp", map[string]any{
			"resourceType":    "Goal",
			"id":              "goal-alice-bp",
			"lifecycleStatus": "active",
			"achievementStatus": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/goal-achievement", "code": "in-progress", "display": "In Progress"},
				},
			},
			"description": map[string]any{
				"text": "Maintain systolic blood pressure below 130 mmHg",
			},
			"subject":     map[string]any{"reference": "Patient/pat-alice-001"},
			"expressedBy": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"target": []map[string]any{
				{"dueDate": "2026-12-31"},
			},
		}),
		putEntry("CareTeam/careteam-alice-001", map[string]any{
			"resourceType": "CareTeam",
			"id":           "careteam-alice-001",
			"status":       "active",
			"name":         "Alice Wonderland Multidisciplinary Care Team",
			"subject":      map[string]any{"reference": "Patient/pat-alice-001"},
			"participant": []map[string]any{
				{
					"role": []map[string]any{
						{
							"coding": []map[string]any{
								{"system": "http://snomed.info/sct", "code": "17561000", "display": "Cardiologist"},
							},
						},
					},
					"member": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
				},
			},
		}),
		putEntry("CarePlan/careplan-alice-htn", map[string]any{
			"resourceType": "CarePlan",
			"id":           "careplan-alice-htn",
			"status":       "active",
			"intent":       "plan",
			"title":        "Hypertension Longitudinal Management Plan",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/careplan-category", "code": "assess-plan"},
					},
				},
			},
			"subject":   map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter": map[string]any{"reference": "Encounter/enc-alice-001"},
			"careTeam": []map[string]any{
				{"reference": "CareTeam/careteam-alice-001"},
			},
			"contributor": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"addresses": []map[string]any{
				{"reference": "Condition/cond-alice-htn"},
			},
			"goal": []map[string]any{
				{"reference": "Goal/goal-alice-bp"},
			},
		}),
		putEntry("ServiceRequest/sr-alice-lipid", map[string]any{
			"resourceType": "ServiceRequest",
			"id":           "sr-alice-lipid",
			"status":       "active",
			"intent":       "order",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://snomed.info/sct", "code": "108252007", "display": "Laboratory procedure"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "24331-1", "display": "Lipid 1996 panel - Serum or Plasma"},
				},
				"text": "Lipid panel",
			},
			"subject":    map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":  map[string]any{"reference": "Encounter/enc-alice-001"},
			"authoredOn": "2026-01-15T09:35:00Z",
			"requester":  map[string]any{"reference": "Practitioner/prac-cardiology-1"},
		}),
		putEntry("DocumentReference/docref-alice-note", map[string]any{
			"resourceType": "DocumentReference",
			"id":           "docref-alice-note",
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/documents", "value": "DOC-ALICE-NOTE-001"},
			},
			"status": "current",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "34117-2", "display": "History and physical note"},
				},
			},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-documentreference-category", "code": "clinical-note", "display": "Clinical Note"},
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/pat-alice-001"},
			"date":    "2026-01-15T10:05:00Z",
			"author": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"custodian": map[string]any{"reference": "Organization/org-flint-health"},
			"content": []map[string]any{
				{
					"attachment": map[string]any{
						"contentType": "text/plain",
						"data":        "Q2FyZGlvbG9neSBhbWJ1bGF0b3J5IGZvbGxvdy11cCBub3RlLg==",
					},
					"format": map[string]any{
						"system":  "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode",
						"code":    "urn:ihe:iti:xds:2017:mimeTypeSufficient",
						"display": "mimeType Sufficient",
					},
				},
			},
			"context": map[string]any{
				"encounter": []map[string]any{
					{"reference": "Encounter/enc-alice-001"},
				},
				"period": map[string]any{
					"start": "2026-01-15T09:00:00Z",
					"end":   "2026-01-15T10:00:00Z",
				},
			},
		}),
		putEntry("QuestionnaireResponse/qr-alice-phq9", map[string]any{
			"resourceType": "QuestionnaireResponse",
			"id":           "qr-alice-phq9",
			"meta": map[string]any{
				"tag": []map[string]any{
					{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "sdoh", "display": "SDOH"},
				},
			},
			"identifier": map[string]any{
				"system": "https://flint-fhir.io/identifiers/qr",
				"value":  "QR-PHQ9-001",
			},
			"questionnaire": "http://hl7.org/fhir/us/core/Questionnaire/phq-9-quick-depression-assessment-panel",
			"_questionnaire": map[string]any{
				"extension": []map[string]any{
					{"url": "http://hl7.org/fhir/StructureDefinition/display", "valueString": "PHQ-9 Depression Assessment"},
					{"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-extension-questionnaire-uri", "valueUri": "http://hl7.org/fhir/us/core/Questionnaire/phq-9-quick-depression-assessment-panel"},
				},
			},
			"status":   "completed",
			"subject":  map[string]any{"reference": "Patient/pat-alice-001"},
			"authored": "2026-01-15T09:19:00Z",
			"author":   map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"item": []map[string]any{
				{
					"linkId": "44250-9",
					"text":   "Little interest or pleasure in doing things",
					"answer": []map[string]any{
						{
							"valueCoding": map[string]any{
								"system":  "http://loinc.org",
								"code":    "LA6568-5",
								"display": "Not at all",
							},
							"item": []map[string]any{
								{
									"linkId": "44250-9-note",
									"text":   "Patient narrative context",
									"answer": []map[string]any{
										{
											"valueString": "Patient reports no recent loss of interest",
											"item": []map[string]any{
												{
													"linkId": "44250-9-score",
													"text":   "Numeric sub-score",
													"answer": []map[string]any{
														{"valueDecimal": 0.0},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}),
		putEntry("Device/dev-alice-pacemaker", map[string]any{
			"resourceType": "Device",
			"id":           "dev-alice-pacemaker",
			"udiCarrier": []map[string]any{
				{
					"deviceIdentifier": "00844588003288",
					"carrierHRF":       "(01)00844588003288(11)240101(17)290101(10)LOT1(21)SER1",
					"carrierAIDC":      "KDAxKTAwODQ0NTg4MDAzMjg4",
				},
			},
			"status":       "active",
			"manufacturer": "Acme Cardiac Devices",
			"lotNumber":    "LOT1",
			"serialNumber": "SER1",
			"deviceName": []map[string]any{
				{"name": "Acme Cardiac Pacemaker", "type": "udi-label-name"},
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "14106009", "display": "Cardiac pacemaker, device"},
				},
			},
			"patient": map[string]any{"reference": "Patient/pat-alice-001"},
		}),
		putEntry("DocumentReference/docref-alice-adi", map[string]any{
			"resourceType": "DocumentReference",
			"id":           "docref-alice-adi",
			"extension": []map[string]any{
				{
					"url":           "http://hl7.org/fhir/us/core/StructureDefinition/us-core-authentication-time",
					"valueDateTime": "2026-01-15T10:06:00Z",
				},
			},
			"identifier": []map[string]any{
				{"system": "https://flint-fhir.io/identifiers/documents", "value": "DOC-ALICE-ADI-001"},
			},
			"status":    "current",
			"docStatus": "final",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "42348-3", "display": "Advance healthcare directives"},
				},
			},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://loinc.org", "code": "42348-3", "display": "Advance healthcare directives"},
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/pat-alice-001"},
			"date":    "2026-01-15T10:06:00Z",
			"author": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"authenticator": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"custodian":     map[string]any{"reference": "Organization/org-flint-health"},
			"content": []map[string]any{
				{
					"attachment": map[string]any{
						"contentType": "text/plain",
						"data":        "UGF0aWVudCBsaXZpbmcgd2lsbCBhbmQgYWR2YW5jZSBkaXJlY3RpdmUgZG9jdW1lbnRhdGlvbi4=",
					},
					"format": map[string]any{
						"system":  "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode",
						"code":    "urn:ihe:iti:xds:2017:mimeTypeSufficient",
						"display": "mimeType Sufficient",
					},
				},
			},
			"context": map[string]any{
				"encounter": []map[string]any{
					{"reference": "Encounter/enc-alice-001"},
				},
				"period": map[string]any{
					"start": "2026-01-15T09:00:00Z",
					"end":   "2026-01-15T10:00:00Z",
				},
			},
		}),
		putEntry("Observation/obs-alice-adi-doc", map[string]any{
			"resourceType": "Observation",
			"id":           "obs-alice-adi-doc",
			"extension": []map[string]any{
				{
					"url":            "http://hl7.org/fhir/StructureDefinition/workflow-supportingInfo",
					"valueReference": map[string]any{"reference": "DocumentReference/docref-alice-adi"},
				},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "observation-adi-documentation", "display": "Observation ADI Documentation"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "45473-6", "display": "Advance healthcare directive completed"},
				},
				"text": "Advance directive - living will",
			},
			"subject":           map[string]any{"reference": "Patient/pat-alice-001"},
			"effectiveDateTime": "2026-01-15T10:06:00Z",
			"issued":            "2026-01-15T10:07:00Z",
			"performer": []map[string]any{
				{"reference": "Practitioner/prac-cardiology-1"},
			},
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "373066001", "display": "Yes (qualifier value)"},
				},
			},
		}),
		putEntry("Condition/cond-alice-enc-dx", map[string]any{
			"resourceType": "Condition",
			"id":           "cond-alice-enc-dx",
			"extension": []map[string]any{
				{
					"url":           "http://hl7.org/fhir/StructureDefinition/condition-assertedDate",
					"valueDateTime": "2026-01-15T09:05:00Z",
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
						{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "encounter-diagnosis", "display": "Encounter Diagnosis"},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"},
				},
			},
			"subject":       map[string]any{"reference": "Patient/pat-alice-001"},
			"encounter":     map[string]any{"reference": "Encounter/enc-alice-001"},
			"recorder":      map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"onsetDateTime": "2026-01-15T09:05:00Z",
			"_recordedDate": map[string]any{
				"extension": []map[string]any{
					{"url": "http://hl7.org/fhir/StructureDefinition/data-absent-reason", "valueCode": "unknown"},
				},
			},
		}),
	}
}
