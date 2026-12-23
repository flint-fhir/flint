package main

import "encoding/json"

func c4bbSupportingInfo(seq int, code string, extra map[string]any) map[string]any {
	m := map[string]any{
		"sequence": seq,
		"category": map[string]any{
			"coding": []map[string]any{
				{
					"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBSupportingInfoType",
					"code":   code,
				},
			},
		},
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func c4bbDiscrimAdj(code string, extra map[string]any) map[string]any {
	m := map[string]any{
		"category": map[string]any{
			"coding": []map[string]any{
				{
					"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBAdjudicationDiscriminator",
					"code":   code,
				},
			},
		},
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func c4bbAmountAdj(sys, code string, val float64) map[string]any {
	return map[string]any{
		"category": map[string]any{
			"coding": []map[string]any{
				{
					"system": sys,
					"code":   code,
				},
			},
		},
		"amount": map[string]any{
			"value":    val,
			"currency": "USD",
		},
	}
}

func c4bbOrgIdentifiers(npi, tin, naic, payerID string) []map[string]any {
	return []map[string]any{
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI"},
				},
			},
			"system": "http://hl7.org/fhir/sid/us-npi",
			"value":  npi,
		},
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "TAX"},
				},
			},
			"system": "urn:oid:2.16.840.1.113883.4.4",
			"value":  tin,
		},
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "naiccode"},
				},
			},
			"system": "urn:oid:2.16.840.1.113883.6.300",
			"value":  naic,
		},
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "payerid"},
				},
			},
			"value": payerID,
		},
	}
}

func c4bbPracIdentifiers(npi, tin string) []map[string]any {
	return []map[string]any{
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI"},
				},
			},
			"system": "http://hl7.org/fhir/sid/us-npi",
			"value":  npi,
		},
		{
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "TAX"},
				},
			},
			"system": "urn:oid:2.16.840.1.113883.4.4",
			"value":  tin,
		},
	}
}

func c4bbProfile(name string, v200 bool) string {
	base := "http://hl7.org/fhir/us/carin-bb/StructureDefinition/" + name
	if v200 {
		return base + "|2.0.0"
	}
	return base
}

// C4BBTransactionBundleJSON builds an idempotent FHIR R4 transaction Bundle
// covering all 11 HL7 CARIN IG for Blue Button (C4BB) v2.0.0 profiles and all 5 EOB subtypes.
func C4BBTransactionBundleJSON() ([]byte, error) {
	return c4bbTransactionBundleJSON(true)
}

// C4BB110TransactionBundleJSON builds an idempotent FHIR R4 transaction Bundle
// tailored for CARIN IG for Blue Button (C4BB) v1.1.0 profiles and Must-Support slices.
func C4BB110TransactionBundleJSON() ([]byte, error) {
	return c4bbTransactionBundleJSON(false)
}

func c4bbTransactionBundleJSON(v200 bool) ([]byte, error) {
	entries := append(c4bbCoreEntries(v200), c4bbEOBEntries(v200)...)

	return json.Marshal(map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        entries,
	})
}

func c4bbCoreEntries(v200 bool) []map[string]any {
	return []map[string]any{
		putEntry("Patient/pat-alice-001", map[string]any{
			"resourceType": "Patient",
			"id":           "pat-alice-001",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Patient", v200)},
			},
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
						{"url": "text", "valueString": "White"},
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
						{"url": "text", "valueString": "Not Hispanic or Latino"},
					},
				},
				{
					"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex",
					"valueCode": "F",
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MB"},
						},
					},
					"system": "http://flint.health/c4bb/memberid",
					"value":  "MB-ALICE-C4BB-001",
				},
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "um"},
						},
					},
					"system": "http://flint.health/c4bb/uniquememberid",
					"value":  "UM-ALICE-C4BB-001",
				},
			},
			"active":          true,
			"name":            []map[string]any{{"use": "official", "family": "Hernandez", "given": []string{"Alice", "Elena"}}},
			"telecom":         []map[string]any{{"system": "phone", "value": "555-010-2001", "use": "home"}},
			"gender":          "female",
			"birthDate":       "1985-04-12",
			"deceasedBoolean": false,
			"address": []map[string]any{
				{
					"line":       []string{"742 Evergreen Terrace"},
					"city":       "Boston",
					"district":   "Suffolk",
					"state":      "MA",
					"postalCode": "02115",
					"country":    "US",
					"period":     map[string]any{"start": "2020-01-01"},
				},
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
		}),
		putEntry("Organization/org-c4bb-insurer", map[string]any{
			"resourceType": "Organization",
			"id":           "org-c4bb-insurer",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Organization", v200)},
			},
			"identifier": c4bbOrgIdentifiers("1234567893", "12-3456789", "12345", "PAYER-C4BB-001"),
			"active":     true,
			"name":       "Flint Blue Button Health Plan",
			"telecom":    []map[string]any{{"system": "phone", "value": "800-555-0199"}},
			"address": []map[string]any{
				{
					"line":       []string{"100 Blue Button Plaza"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02110",
					"country":    "US",
				},
			},
		}),
		putEntry("Organization/org-c4bb-hospital", map[string]any{
			"resourceType": "Organization",
			"id":           "org-c4bb-hospital",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Organization", v200)},
			},
			"identifier": c4bbOrgIdentifiers("1982736455", "98-7654321", "54321", "PROV-ORG-C4BB-002"),
			"active":     true,
			"name":       "Flint General Hospital",
			"telecom":    []map[string]any{{"system": "phone", "value": "617-555-0140"}},
			"address": []map[string]any{
				{
					"line":       []string{"55 Fruit Street"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02114",
					"country":    "US",
				},
			},
		}),
		putEntry("Practitioner/prac-c4bb-001", map[string]any{
			"resourceType": "Practitioner",
			"id":           "prac-c4bb-001",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Practitioner", v200)},
			},
			"identifier": c4bbPracIdentifiers("1497758544", "11-2233445"),
			"active":     true,
			"name":       []map[string]any{{"family": "Chen", "given": []string{"Marcus"}}},
		}),
		putEntry("Practitioner/prac-c4bb-002", map[string]any{
			"resourceType": "Practitioner",
			"id":           "prac-c4bb-002",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Practitioner", v200)},
			},
			"identifier": c4bbPracIdentifiers("1588667638", "22-3344556"),
			"active":     true,
			"name":       []map[string]any{{"family": "Patel", "given": []string{"Priya"}}},
		}),
		putEntry("RelatedPerson/rel-c4bb-001", map[string]any{
			"resourceType": "RelatedPerson",
			"id":           "rel-c4bb-001",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-RelatedPerson", v200)},
			},
			"active":  true,
			"patient": map[string]any{"reference": "Patient/pat-alice-001"},
			"relationship": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "SPS", "display": "spouse"},
					},
				},
			},
			"name":    []map[string]any{{"family": "Hernandez", "given": []string{"Carlos"}}},
			"telecom": []map[string]any{{"system": "phone", "value": "555-010-2002"}},
			"address": []map[string]any{
				{
					"line":       []string{"742 Evergreen Terrace"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02115",
					"country":    "US",
				},
			},
		}),
		putEntry("Location/loc-c4bb-001", map[string]any{
			"resourceType": "Location",
			"id":           "loc-c4bb-001",
			"status":       "active",
			"name":         "Flint Dental & Ambulatory Care Center",
			"address": map[string]any{
				"line":       []string{"200 Boylston Street"},
				"city":       "Boston",
				"state":      "MA",
				"postalCode": "02116",
				"country":    "US",
			},
		}),
		putEntry("Coverage/cov-c4bb-001", map[string]any{
			"resourceType": "Coverage",
			"id":           "cov-c4bb-001",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-Coverage", v200)},
			},
			"identifier": []map[string]any{
				{"system": "http://flint.health/c4bb/coverage", "value": "COV-ALICE-C4BB-001"},
			},
			"status":       "active",
			"subscriberId": "SUB-ALICE-C4BB-001",
			"beneficiary":  map[string]any{"reference": "Patient/pat-alice-001"},
			"subscriber":   map[string]any{"reference": "Patient/pat-alice-001"},
			"relationship": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/subscriber-relationship", "code": "self"},
				},
			},
			"period": map[string]any{"start": "2025-01-01", "end": "2026-12-31"},
			"payor":  []map[string]any{{"reference": "Organization/org-c4bb-insurer"}},
			"class": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/coverage-class", "code": "group"},
						},
					},
					"value": "GRP-C4BB-100",
					"name":  "Flint Employer Group Plan",
				},
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/coverage-class", "code": "plan"},
						},
					},
					"value": "PLN-PPO-GOLD",
					"name":  "Flint Gold PPO",
				},
			},
		}),
	}
}
