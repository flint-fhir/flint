package main

import "encoding/json"

// DrugFormularyTransactionBundleJSON returns a deterministic FHIR R4 transaction Bundle
// covering all 5 HL7 Da Vinci PDex US Drug Formulary v2.0.1 profiles, Must-Support
// slices, extensions, and _include references.
func DrugFormularyTransactionBundleJSON() ([]byte, error) {
	entries := []map[string]any{
		putEntry("Location/loc-usdf-001", map[string]any{
			"resourceType": "Location",
			"id":           "loc-usdf-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-InsurancePlanLocation"},
			},
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/StructureDefinition/location-boundary-geojson",
					"valueAttachment": map[string]any{
						"contentType": "application/geo+json",
						"url":         "https://flint-fhir.io/geo/ma-service-area.geojson",
					},
				},
			},
			"status": "active",
			"name":   "Massachusetts Formulary Service Area",
			"address": map[string]any{
				"line":       []string{"100 State St"},
				"city":       "Boston",
				"state":      "MA",
				"postalCode": "02109",
				"country":    "US",
			},
		}),

		putEntry("InsurancePlan/insplan-usdf-formulary-001", map[string]any{
			"resourceType": "InsurancePlan",
			"id":           "insplan-usdf-formulary-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-Formulary"},
			},
			"identifier": []map[string]any{
				{
					"system": "https://flint-fhir.io/formulary-id",
					"value":  "FORM-2026-001",
				},
			},
			"status": "active",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
							"code":    "DRUGPOL",
							"display": "drug policy",
						},
					},
				},
			},
			"name": "Acme 2026 Commercial Drug Formulary",
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"coverageArea": []map[string]any{
				{"reference": "Location/loc-usdf-001"},
			},
		}),

		putEntry("InsurancePlan/insplan-usdf-payer-001", map[string]any{
			"resourceType": "InsurancePlan",
			"id":           "insplan-usdf-payer-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PayerInsurancePlan"},
			},
			"identifier": []map[string]any{
				{
					"system": "https://flint-fhir.io/payer-plan-id",
					"value":  "PAYER-PLAN-2026-001",
				},
			},
			"status": "active",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/InsuranceProductTypeCS",
							"code":    "commppo",
							"display": "Commercial PPO",
						},
					},
				},
			},
			"name": "Acme Commercial PPO Health Plan",
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"coverageArea": []map[string]any{
				{"reference": "Location/loc-usdf-001"},
			},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "Pharmacy Member Services"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "800-555-6000"},
						{"system": "url", "value": "https://flint-fhir.io/pharmacy"},
					},
				},
			},
			"coverage": []map[string]any{
				{
					"extension": []map[string]any{
						{
							"url":            "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyReference-extension",
							"valueReference": map[string]any{"reference": "InsurancePlan/insplan-usdf-formulary-001"},
						},
					},
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
								"code":    "DRUGPOL",
								"display": "drug policy",
							},
						},
					},
					"benefit": []map[string]any{
						{
							"type": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://terminology.hl7.org/CodeSystem/insurance-plan-type",
										"code":    "drug",
										"display": "Drug",
									},
								},
							},
						},
					},
				},
			},
			"plan": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://terminology.hl7.org/CodeSystem/insurance-plan-type",
								"code":    "drug",
								"display": "Drug",
							},
						},
					},
					"coverageArea": []map[string]any{
						{"reference": "Location/loc-usdf-001"},
					},
					"specificCost": []map[string]any{
						{
							"category": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-PharmacyBenefitTypeCS-TEMPORARY-TRIAL-USE",
										"code":    "1-month-in-retail",
										"display": "1 month in network retail",
									},
								},
							},
							"benefit": []map[string]any{
								{
									"type": map[string]any{
										"coding": []map[string]any{
											{
												"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-DrugTierCS-TEMPORARY-TRIAL-USE",
												"code":    "generic",
												"display": "Generic",
											},
										},
									},
									"cost": []map[string]any{
										{
											"type": map[string]any{
												"coding": []map[string]any{
													{
														"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-BenefitCostTypeCS-TEMPORARY-TRIAL-USE",
														"code":    "copay",
														"display": "Copay",
													},
												},
											},
											"qualifiers": []map[string]any{
												{
													"coding": []map[string]any{
														{
															"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-CostShareOptionCS-TEMPORARY-TRIAL-USE",
															"code":    "after-deductible",
															"display": "After Deductible",
														},
													},
												},
											},
											"value": map[string]any{
												"value":  10.0,
												"unit":   "USD",
												"system": "urn:iso:std:iso:4217",
												"code":   "USD",
											},
										},
										{
											"type": map[string]any{
												"coding": []map[string]any{
													{
														"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-BenefitCostTypeCS-TEMPORARY-TRIAL-USE",
														"code":    "coinsurance",
														"display": "Coinsurance",
													},
												},
											},
											"qualifiers": []map[string]any{
												{
													"coding": []map[string]any{
														{
															"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-CostShareOptionCS-TEMPORARY-TRIAL-USE",
															"code":    "no-charge",
															"display": "No Charge",
														},
													},
												},
											},
											"value": map[string]any{
												"value":  0.0,
												"unit":   "%",
												"system": "http://unitsofmeasure.org",
												"code":   "%",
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

		putEntry("MedicationKnowledge/medknow-usdf-001", map[string]any{
			"resourceType": "MedicationKnowledge",
			"id":           "medknow-usdf-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyDrug"},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
						"code":    "314076",
						"display": "lisinopril 10 MG Oral Tablet",
					},
				},
			},
			"status": "active",
			"doseForm": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
						"code":    "317541",
						"display": "Oral Tablet",
					},
				},
			},
			"synonym": []string{"Lisinopril 10mg Tablet"},
		}),

		putEntry("Basic/basic-usdf-item-001", map[string]any{
			"resourceType": "Basic",
			"id":           "basic-usdf-item-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyItem"},
			},
			"extension": []map[string]any{
				{
					"url":            "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyReference-extension",
					"valueReference": map[string]any{"reference": "InsurancePlan/insplan-usdf-formulary-001"},
				},
				{
					"url":       "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-AvailabilityStatus-extension",
					"valueCode": "active",
				},
				{
					"url": "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-AvailabilityPeriod-extension",
					"valuePeriod": map[string]any{
						"start": "2026-01-01",
						"end":   "2026-12-31",
					},
				},
				{
					"url": "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PharmacyBenefitType-extension",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-PharmacyBenefitTypeCS-TEMPORARY-TRIAL-USE",
								"code":    "1-month-in-retail",
								"display": "1 month in network retail",
							},
						},
					},
				},
				{
					"url": "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-DrugTierID-extension",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-DrugTierCS-TEMPORARY-TRIAL-USE",
								"code":    "generic",
								"display": "Generic",
							},
						},
					},
				},
				{
					"url":          "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PriorAuthorization-extension",
					"valueBoolean": false,
				},
				{
					"url":          "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-StepTherapyLimit-extension",
					"valueBoolean": false,
				},
				{
					"url":          "http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-QuantityLimit-extension",
					"valueBoolean": true,
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-drug-formulary/CodeSystem/usdf-InsuranceItemTypeCS",
						"code":    "formulary-item",
						"display": "Formulary Item",
					},
				},
			},
			"subject": map[string]any{"reference": "MedicationKnowledge/medknow-usdf-001"},
		}),
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        entries,
	}
	return json.MarshalIndent(bundle, "", "  ")
}
