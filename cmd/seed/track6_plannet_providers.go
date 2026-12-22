package main

func plannetPractitionerAndPlanEntries() []map[string]any {
	return []map[string]any{
		putEntry("Practitioner/plannet-prac-001", map[string]any{
			"resourceType": "Practitioner",
			"id":           "plannet-prac-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Practitioner"},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI", "display": "National provider identifier"},
						},
					},
					"system": "http://hl7.org/fhir/sid/us-npi",
					"value":  "1992999123",
				},
			},
			"active": true,
			"name": []map[string]any{
				{
					"text":   "Dr. Clara Chen, MD",
					"family": "Chen",
					"given":  []string{"Clara"},
					"prefix": []string{"Dr."},
					"suffix": []string{"MD"},
				},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "617-555-4300", "use": "work"},
			},
			"address": []map[string]any{
				{
					"line":       []string{"250 CambridgePark Dr"},
					"city":       "Cambridge",
					"state":      "MA",
					"postalCode": "02140",
					"country":    "US",
					"extension":  []map[string]any{plannetGeoExt(42.3956, -71.1426)},
				},
			},
			"qualification": []map[string]any{
				{
					"extension": []map[string]any{
						{
							"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/practitioner-qualification",
							"extension": []map[string]any{
								{"url": "status", "valueCode": "active"},
								{
									"url": "whereValid",
									"valueCodeableConcept": map[string]any{
										"coding": []map[string]any{
											{"system": "https://www.usps.com/", "code": "MA", "display": "Massachusetts"},
										},
									},
								},
							},
						},
					},
					"identifier": []map[string]any{
						{"system": "http://mass.gov/borim", "value": "MA-MD-778899"},
					},
					"code": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0360", "code": "MD", "display": "Doctor of Medicine"},
						},
					},
					"period": map[string]any{
						"start": "2018-06-01",
						"end":   "2028-06-01",
					},
					"issuer": map[string]any{"reference": "Organization/plannet-org-parent"},
				},
			},
			"communication": []map[string]any{
				{
					"extension": []map[string]any{
						{
							"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/communication-proficiency",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/LanguageProficiencyCS",
										"code":    "50",
										"display": "Functional native proficiency",
									},
								},
							},
						},
					},
					"coding": []map[string]any{
						{"system": "urn:ietf:bcp:47", "code": "en", "display": "English"},
					},
				},
			},
		}),

		putEntry("PractitionerRole/plannet-role-001", map[string]any{
			"resourceType": "PractitionerRole",
			"id":           "plannet-role-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-PractitionerRole"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/network-reference",
					"valueReference": map[string]any{"reference": "Organization/plannet-network-001"},
				},
				plannetQualificationExt("Organization/plannet-org-parent"),
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "PRN", "display": "Provider number"},
						},
					},
					"system": "https://flint-fhir.io/role-id",
					"value":  "ROLE-CHEN-001",
				},
			},
			"active": true,
			"period": map[string]any{
				"start": "2022-01-01",
				"end":   "2028-12-31",
			},
			"practitioner": map[string]any{"reference": "Practitioner/plannet-prac-001"},
			"organization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"code": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/ProviderRoleCS",
							"code":    "ph",
							"display": "Physician",
						},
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
			"location": []map[string]any{
				{"reference": "Location/plannet-loc-clinic"},
			},
			"healthcareService": []map[string]any{
				{"reference": "HealthcareService/plannet-svc-001"},
			},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4301",
					"rank":   1,
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"availableTime": []map[string]any{
				{
					"daysOfWeek":         []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":             false,
					"availableStartTime": "09:00:00",
					"availableEndTime":   "16:30:00",
				},
			},
			"notAvailable": []map[string]any{
				{
					"description": "Annual cardiology conference",
					"during": map[string]any{
						"start": "2026-11-10",
						"end":   "2026-11-12",
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("PractitionerRole/plannet-role-002", map[string]any{
			"resourceType": "PractitionerRole",
			"id":           "plannet-role-002",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-PractitionerRole"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/network-reference",
					"valueReference": map[string]any{"reference": "Organization/plannet-org-clinic"},
				},
				plannetQualificationExt("Organization/plannet-org-parent"),
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "PRN", "display": "Provider number"},
						},
					},
					"system": "https://flint-fhir.io/role-id",
					"value":  "ROLE-CHEN-002",
				},
			},
			"active": true,
			"period": map[string]any{
				"start": "2022-01-01",
				"end":   "2028-12-31",
			},
			"practitioner": map[string]any{"reference": "Practitioner/plannet-prac-001"},
			"organization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"code": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/ProviderRoleCS",
							"code":    "ph",
							"display": "Physician",
						},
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
			"location": []map[string]any{
				{"reference": "Location/plannet-loc-clinic"},
			},
			"healthcareService": []map[string]any{
				{"reference": "HealthcareService/plannet-svc-001"},
			},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4302",
					"rank":   1,
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"availableTime": []map[string]any{
				{
					"daysOfWeek":         []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":             false,
					"availableStartTime": "09:00:00",
					"availableEndTime":   "16:30:00",
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("OrganizationAffiliation/plannet-orgaffil-001", map[string]any{
			"resourceType": "OrganizationAffiliation",
			"id":           "plannet-orgaffil-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-OrganizationAffiliation"},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "PRN", "display": "Provider number"},
						},
					},
					"system": "https://flint-fhir.io/orgaffil-id",
					"value":  "AFFIL-CARDIO-001",
				},
			},
			"active": true,
			"period": map[string]any{
				"start": "2022-01-01",
				"end":   "2028-12-31",
			},
			"organization":              map[string]any{"reference": "Organization/plannet-org-clinic"},
			"participatingOrganization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"network": []map[string]any{
				{"reference": "Organization/plannet-network-001"},
			},
			"code": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrganizationAffiliationRoleCS",
							"code":    "outpatient",
							"display": "Clinic or Outpatient Facility",
						},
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
			"location": []map[string]any{
				{"reference": "Location/plannet-loc-clinic"},
			},
			"healthcareService": []map[string]any{
				{"reference": "HealthcareService/plannet-svc-001"},
			},
			"telecom": []map[string]any{
				{"system": "phone", "value": "617-555-4400", "rank": 1},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("InsurancePlan/plannet-insplan-001", map[string]any{
			"resourceType": "InsurancePlan",
			"id":           "plannet-insplan-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-InsurancePlan"},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NIIP", "display": "National Insurance Payor Identifier (Payor)"},
						},
					},
					"system":   "https://flint-fhir.io/plan-id",
					"value":    "PLAN-PPO-GOLD-2026",
					"assigner": map[string]any{"reference": "Organization/plannet-org-clinic"},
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
			"name":  "Acme Premier Gold PPO",
			"alias": []string{"Gold PPO 2026"},
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"ownedBy":        map[string]any{"reference": "Organization/plannet-org-clinic"},
			"administeredBy": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"coverageArea": []map[string]any{
				{"reference": "Location/plannet-loc-clinic"},
			},
			"contact": []map[string]any{
				{
					"purpose": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/contactentity-type", "code": "PATINF", "display": "Patient"},
						},
					},
					"name": map[string]any{"text": "Member Plan Services"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "800-555-5000"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
			"network": []map[string]any{
				{"reference": "Organization/plannet-network-001"},
			},
			"plan": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/InsurancePlanTypeCS",
								"code":    "gold",
								"display": "Gold-QHP",
							},
						},
					},
					"coverageArea": []map[string]any{
						{"reference": "Location/plannet-loc-clinic"},
					},
					"network": []map[string]any{
						{"reference": "Organization/plannet-network-001"},
					},
				},
			},
		}),
	}
}
