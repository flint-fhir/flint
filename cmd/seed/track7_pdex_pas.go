package main

import "encoding/json"

// PDexTransactionBundleJSON builds an idempotent FHIR R4 transaction Bundle
// combining the longitudinal US Core clinical cohort with Da Vinci PDex v2.0.0
// Prior Authorization ExplanationOfBenefit, PDex Device, PDex MedicationDispense,
// PDex Provenance, and duplicate $member-match negative-test fixtures.
func PDexTransactionBundleJSON() ([]byte, error) {
	baseBytes, err := CohortTransactionBundleJSON()
	if err != nil {
		return nil, err
	}
	var baseBundle map[string]any
	if err := json.Unmarshal(baseBytes, &baseBundle); err != nil {
		return nil, err
	}
	rawEntries, _ := baseBundle["entry"].([]any)
	for _, rawEntry := range rawEntries {
		entryMap, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		res, ok := entryMap["resource"].(map[string]any)
		if !ok {
			continue
		}
		rt, _ := res["resourceType"].(string)
		rid, _ := res["id"].(string)
		switch {
		case rt == "Patient" && rid == "pat-alice-001":
			if exts, ok := res["extension"].([]any); ok {
				filtered := make([]any, 0, 3)
				for _, rawExt := range exts {
					extMap, ok := rawExt.(map[string]any)
					if !ok {
						continue
					}
					switch extMap["url"] {
					case "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
						"http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
						"http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex":
						filtered = append(filtered, extMap)
					}
				}
				res["extension"] = filtered
			}
			res["meta"] = map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient",
					"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-patient-demographics",
				},
			}
		case rt == "Coverage" && rid == "cov-alice-medicare":
			res["meta"] = map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-coverage"},
			}
			res["subscriber"] = map[string]any{"reference": "Patient/pat-alice-001"}
		case rt == "Organization" && rid == "org-flint-health":
			res["meta"] = map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization",
					"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-organization",
				},
			}
		case rt == "CarePlan" && rid == "careplan-alice-htn":
			res["text"] = map[string]any{
				"status": "generated",
				"div":    `<div xmlns="http://www.w3.org/1999/xhtml"><p>Hypertension Longitudinal Management Plan for Alice Wonderland</p></div>`,
			}
		}
	}

	pdexReviewAction := map[string]any{
		"url": "http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/extension-reviewAction",
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/extension-reviewActionCode",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{"system": "https://codesystem.x12.org/005010/306", "code": "A1", "display": "Certified in total"},
					},
				},
			},
		},
	}

	extra := []map[string]any{
		putEntry("ExplanationOfBenefit/eob-pdex-pa-001", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-pdex-pa-001",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-priorauthorization|2.0.0",
				},
			},
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/extension-levelOfServiceCode",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{"system": "https://codesystem.x12.org/005010/1338", "code": "U", "display": "Urgent"},
						},
					},
				},
			},
			"identifier": []map[string]any{
				{"system": "http://flint.health/pdex/priorauth", "value": "PA-PDEX-ALICE-001"},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional"},
				},
			},
			"use":            "preauthorization",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-02-01", "end": "2026-02-28"},
			"created":        "2026-02-01T12:00:00Z",
			"enterer":        map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"insurer":        map[string]any{"reference": "Organization/org-flint-health"},
			"provider":       map[string]any{"reference": "Practitioner/prac-cardiology-1"},
			"priority": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/processpriority", "code": "normal"},
				},
			},
			"facility":         map[string]any{"reference": "Location/loc-flint-cardiology"},
			"outcome":          "complete",
			"preAuthRef":       []string{"AUTH-PDEX-1001"},
			"preAuthRefPeriod": []map[string]any{{"start": "2026-02-01", "end": "2026-05-01"}},
			"careTeam": []map[string]any{
				{
					"sequence": 1,
					"provider": map[string]any{"reference": "Practitioner/prac-cardiology-1"},
				},
			},
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-alice-medicare"}},
			},
			"item": []map[string]any{
				{
					"sequence": 1,
					"category": map[string]any{
						"coding": []map[string]any{
							{"system": "https://x12.org/codes/service-type-codes", "code": "3", "display": "Consultation"},
						},
					},
					"productOrService": map[string]any{
						"coding": []map[string]any{
							{"system": "http://www.ama-assn.org/go/cpt", "code": "93306", "display": "TTE W/DOPPLER COMPLETE"},
						},
					},
					"servicedDate": "2026-02-10",
					"adjudication": []map[string]any{
						{
							"extension": []map[string]any{pdexReviewAction},
							"category": map[string]any{
								"coding": []map[string]any{
									{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "submitted"},
								},
							},
							"amount": map[string]any{"value": 850.00, "currency": "USD"},
						},
						{
							"category": map[string]any{
								"coding": []map[string]any{
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexAdjudicationDiscriminator", "code": "allowedunits"},
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexPayerAdjudicationStatus", "code": "innetwork", "display": "In Network"},
								},
							},
							"value": 1,
						},
						{
							"category": map[string]any{
								"coding": []map[string]any{
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexAdjudicationDiscriminator", "code": "consumedunits"},
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexPayerAdjudicationStatus", "code": "innetwork", "display": "In Network"},
								},
							},
							"value": 1,
						},
						{
							"category": map[string]any{
								"coding": []map[string]any{
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexAdjudicationDiscriminator", "code": "denialreason"},
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/PDexPayerAdjudicationStatus", "code": "innetwork", "display": "In Network"},
								},
							},
							"reason": map[string]any{
								"coding": []map[string]any{
									{"system": "https://x12.org/codes/claim-adjustment-reason-codes", "code": "45", "display": "Charge exceeds fee schedule/maximum allowable or contracted/legislated fee arrangement"},
								},
							},
						},
					},
				},
			},
			"total": []map[string]any{
				{
					"extension": []map[string]any{
						{
							"url": "http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/PriorAuthorizationUtilization",
							"valueQuantity": map[string]any{
								"value":  1.0,
								"unit":   "unit",
								"system": "http://unitsofmeasure.org",
								"code":   "1",
							},
						},
					},
					"category": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "submitted"},
						},
					},
					"amount": map[string]any{"value": 850.00, "currency": "USD"},
				},
			},
		}),
		putEntry("Device/dev-pdex-001", map[string]any{
			"resourceType": "Device",
			"id":           "dev-pdex-001",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-device",
					"http://hl7.org/fhir/us/core/StructureDefinition/us-core-implantable-device",
				},
			},
			"udiCarrier": []map[string]any{
				{
					"deviceIdentifier": "00844588003288",
					"carrierHRF":       "(01)00844588003288(11)240115(17)290115(10)LOTPDEX01(21)SERPDEX01",
					"carrierAIDC":      "KDAxKTAwODQ0NTg4MDAzMjg4",
					"entryType":        "barcode",
				},
			},
			"status":             "active",
			"distinctIdentifier": "DIST-PDEX-001",
			"expirationDate":     "2029-01-15T00:00:00Z",
			"lotNumber":          "LOTPDEX01",
			"serialNumber":       "SERPDEX01",
			"deviceName": []map[string]any{
				{"name": "Dual-Chamber Implantable Pacemaker", "type": "udi-label-name"},
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "14106009", "display": "Cardiac pacemaker, device"},
				},
			},
			"patient": map[string]any{"reference": "Patient/pat-alice-001"},
			"url":     "https://flint.health/devices/dev-pdex-001",
		}),
		putEntry("MedicationDispense/meddisp-pdex-001", map[string]any{
			"resourceType": "MedicationDispense",
			"id":           "meddisp-pdex-001",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-medicationdispense",
				},
			},
			"status": "completed",
			"category": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/fhir/CodeSystem/medicationdispense-category", "code": "outpatient"},
				},
			},
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/sid/ndc", "code": "0093-5056-98", "display": "Atorvastatin Calcium, 90 TABLET, FILM COATED in 1 BOTTLE (0093-5056-98) (package)"},
					{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "617312", "display": "atorvastatin 10 MG Oral Tablet"},
				},
			},
			"subject": map[string]any{"reference": "Patient/pat-alice-001"},
			"performer": []map[string]any{
				{"actor": map[string]any{"reference": "Practitioner/prac-cardiology-1"}},
			},
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "FF", "display": "First Fill"},
				},
			},
			"quantity":       map[string]any{"value": 30, "unit": "TAB"},
			"daysSupply":     map[string]any{"value": 30, "unit": "d"},
			"whenHandedOver": "2026-02-12T14:30:00Z",
			"substitution":   map[string]any{"wasSubstituted": false},
		}),
		putEntry("Provenance/prov-pdex-001", map[string]any{
			"resourceType": "Provenance",
			"id":           "prov-pdex-001",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-provenance",
					"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance",
				},
			},
			"target": []map[string]any{
				{"reference": "Patient/pat-alice-001"},
				{"reference": "Device/dev-pdex-001"},
				{"reference": "Device/dev-alice-pacemaker"},
				{"reference": "MedicationDispense/meddisp-pdex-001"},
				{"reference": "MedicationDispense/meddisp-alice-lisinopril"},
				{"reference": "ExplanationOfBenefit/eob-pdex-pa-001"},
			},
			"recorded": "2026-02-15T12:00:00Z",
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/provenance-participant-type", "code": "author"},
						},
					},
					"who":        map[string]any{"reference": "Practitioner/prac-cardiology-1"},
					"onBehalfOf": map[string]any{"reference": "Organization/org-flint-health"},
				},
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-provenance-participant-type", "code": "transmitter"},
						},
					},
					"who":        map[string]any{"reference": "Organization/org-flint-health"},
					"onBehalfOf": map[string]any{"reference": "Organization/org-flint-health"},
				},
			},
			"entity": []map[string]any{
				{
					"extension": []map[string]any{
						{
							"url": "http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/ProvenanceSourceFrom",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{"system": "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/ProvenancePayerDataSource", "code": "hl7fhirr4", "display": "FHIR R4"},
								},
							},
						},
					},
					"role": "source",
					"what": map[string]any{"display": "Prior Payer HL7 FHIR R4 Exchange"},
				},
			},
		}),
		// Duplicate $member-match negative-test patients (not in clinical patient_ids)
		putEntry("Patient/pat-pdex-dup-1", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-pdex-dup-1",
			"identifier":   []map[string]any{{"system": "http://flint.health/pdex/dup", "value": "DUP-MB-001"}},
			"name":         []map[string]any{{"family": "Dupont", "given": []string{"Jean"}}},
			"gender":       "male",
			"birthDate":    "1991-03-11",
		}),
		putEntry("Patient/pat-pdex-dup-2", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-pdex-dup-2",
			"identifier":   []map[string]any{{"system": "http://flint.health/pdex/dup", "value": "DUP-MB-002"}},
			"name":         []map[string]any{{"family": "Dupont", "given": []string{"Jean"}}},
			"gender":       "male",
			"birthDate":    "1991-03-11",
		}),
		putEntry("Coverage/cov-pdex-dup-1", map[string]any{
			"resourceType": "Coverage",
			"id":           "cov-pdex-dup-1",
			"status":       "active",
			"subscriberId": "SUB-PDEX-DUP-999",
			"beneficiary":  map[string]any{"reference": "Patient/pat-pdex-dup-1"},
			"payor":        []map[string]any{{"reference": "Organization/org-flint-health"}},
		}),
		putEntry("Coverage/cov-pdex-dup-2", map[string]any{
			"resourceType": "Coverage",
			"id":           "cov-pdex-dup-2",
			"status":       "active",
			"subscriberId": "SUB-PDEX-DUP-999",
			"beneficiary":  map[string]any{"reference": "Patient/pat-pdex-dup-2"},
			"payor":        []map[string]any{{"reference": "Organization/org-flint-health"}},
		}),
	}

	combined := make([]any, 0, len(rawEntries)+len(extra))
	combined = append(combined, rawEntries...)
	for _, e := range extra {
		combined = append(combined, e)
	}

	return json.Marshal(map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        combined,
	})
}

// PASTransactionBundleJSON builds an idempotent FHIR R4 transaction Bundle
// seeding baseline HL7 Da Vinci Prior Authorization Support (PAS) v2.2.1 resources.
func PASTransactionBundleJSON() ([]byte, error) {
	entries := []map[string]any{
		putEntry("Organization/pas-org-insurer", map[string]any{
			"resourceType": "Organization",
			"id":           "pas-org-insurer",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-insurer"},
			},
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "8383066098"},
				{"system": "http://terminology.hl7.org/NamingSystem/USEIN", "value": "7239994834"},
			},
			"active": true,
			"type": []map[string]any{
				{"coding": []map[string]any{{"system": "https://codesystem.x12.org/005010/98", "code": "PR"}}},
			},
			"name":    "Flint PAS Payer Organization",
			"telecom": []map[string]any{{"system": "phone", "value": "800-555-0188"}},
			"address": []map[string]any{
				{"line": []string{"100 Payer Way"}, "city": "Boston", "state": "MA", "postalCode": "02110", "country": "US"},
			},
		}),
		putEntry("Organization/pas-org-requestor", map[string]any{
			"resourceType": "Organization",
			"id":           "pas-org-requestor",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-requestor"},
			},
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/sid/us-npi", "value": "8189991234"},
				{"system": "http://terminology.hl7.org/NamingSystem/USEIN", "value": "8189948234"},
			},
			"active": true,
			"type": []map[string]any{
				{"coding": []map[string]any{{"system": "https://codesystem.x12.org/005010/98", "code": "X3"}}},
			},
			"name":    "Flint PAS Requestor Medical Group",
			"telecom": []map[string]any{{"system": "phone", "value": "617-555-0177"}},
			"address": []map[string]any{
				{"line": []string{"200 Provider Ave"}, "city": "Boston", "state": "MA", "postalCode": "02115", "country": "US"},
			},
		}),
		putEntry("Patient/pas-pat-subscriber", map[string]any{
			"resourceType": "Patient",
			"id":           "pas-pat-subscriber",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-beneficiary",
					"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-subscriber",
				},
			},
			"identifier": []map[string]any{
				{"system": "http://flint.health/pas/member", "value": "PAS-MEM-001"},
			},
			"name":      []map[string]any{{"family": "Smith", "given": []string{"Joe"}}},
			"gender":    "male",
			"birthDate": "1987-02-20",
		}),
		putEntry("Coverage/pas-cov-001", map[string]any{
			"resourceType": "Coverage",
			"id":           "pas-cov-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-coverage"},
			},
			"status":       "active",
			"subscriberId": "PAS-MEM-001",
			"beneficiary":  map[string]any{"reference": "Patient/pas-pat-subscriber"},
			"subscriber":   map[string]any{"reference": "Patient/pas-pat-subscriber"},
			"relationship": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/subscriber-relationship", "code": "self"},
				},
			},
			"payor": []map[string]any{{"reference": "Organization/pas-org-insurer"}},
		}),
	}

	return json.Marshal(map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        entries,
	})
}
