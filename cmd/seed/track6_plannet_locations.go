package main

func plannetLocationAndServiceEntries() []map[string]any {
	return []map[string]any{
		putEntry("Location/plannet-loc-parent", map[string]any{
			"resourceType": "Location",
			"id":           "plannet-loc-parent",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Location"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/accessibility",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/AccessibilityCS",
								"code":    "handiaccess",
								"display": "handicap accessible",
							},
						},
					},
				},
				{
					"url": "http://hl7.org/fhir/StructureDefinition/location-boundary-geojson",
					"valueAttachment": map[string]any{
						"contentType": "application/geo+json",
						"url":         "https://flint-fhir.io/geo/ma.geojson",
					},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "FI", "display": "Facility ID"},
						},
					},
					"system": "https://flint-fhir.io/location-id",
					"value":  "LOC-BOSTON-CAMPUS",
				},
			},
			"status":      "active",
			"name":        "Acme Boston Medical Campus",
			"alias":       []string{"Boston Campus"},
			"description": "Main medical campus serving Greater Boston",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "HOSP", "display": "Hospital"},
					},
				},
			},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4000",
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-parent"),
					},
				},
			},
			"address": map[string]any{
				"line":       []string{"100 Main St"},
				"city":       "Boston",
				"state":      "MA",
				"postalCode": "02110",
				"country":    "US",
			},
			"position": map[string]any{
				"longitude": -71.0589,
				"latitude":  42.3601,
			},
			"managingOrganization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"hoursOfOperation": []map[string]any{
				{
					"daysOfWeek":  []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":      false,
					"openingTime": "08:00:00",
					"closingTime": "18:00:00",
				},
			},
			"availabilityExceptions": "Closed on federal holidays",
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Location/plannet-loc-clinic", map[string]any{
			"resourceType": "Location",
			"id":           "plannet-loc-clinic",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Location"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/accessibility",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/AccessibilityCS",
								"code":    "pubtrans",
								"display": "public transit options",
							},
						},
					},
				},
				{
					"url": "http://hl7.org/fhir/StructureDefinition/location-boundary-geojson",
					"valueAttachment": map[string]any{
						"contentType": "application/geo+json",
						"url":         "https://flint-fhir.io/geo/cambridge.geojson",
					},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "FI", "display": "Facility ID"},
						},
					},
					"system": "https://flint-fhir.io/location-id",
					"value":  "LOC-CAMBRIDGE-CARDIO",
				},
			},
			"status":      "active",
			"name":        "Acme Cambridge Cardiology Suite 300",
			"alias":       []string{"Cambridge Heart Suite"},
			"description": "Outpatient cardiology clinic suite",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "CARD", "display": "Cardiology clinic"},
					},
				},
			},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4100",
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"address": map[string]any{
				"line":       []string{"250 CambridgePark Dr, Suite 300"},
				"city":       "Cambridge",
				"state":      "MA",
				"postalCode": "02140",
				"country":    "US",
			},
			"position": map[string]any{
				"longitude": -71.1426,
				"latitude":  42.3956,
			},
			"managingOrganization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"partOf":               map[string]any{"reference": "Location/plannet-loc-parent"},
			"hoursOfOperation": []map[string]any{
				{
					"daysOfWeek":  []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":      false,
					"openingTime": "08:30:00",
					"closingTime": "17:00:00",
				},
			},
			"availabilityExceptions": "Closed weekends and federal holidays",
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Location/plannet-loc-suite", map[string]any{
			"resourceType": "Location",
			"id":           "plannet-loc-suite",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Location"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/accessibility",
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/AccessibilityCS",
								"code":    "handiaccess",
								"display": "handicap accessible",
							},
						},
					},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "FI", "display": "Facility ID"},
						},
					},
					"system": "https://flint-fhir.io/location-id",
					"value":  "LOC-CAMBRIDGE-CARDIO-RM1",
				},
			},
			"status":      "active",
			"name":        "Acme Cambridge Cardiology Exam Suite 301",
			"alias":       []string{"Cardiology Exam Suite 301"},
			"description": "Diagnostic echocardiography exam suite",
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "CARD", "display": "Cardiology clinic"},
					},
				},
			},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4105",
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"address": map[string]any{
				"line":       []string{"250 CambridgePark Dr, Suite 301"},
				"city":       "Cambridge",
				"state":      "MA",
				"postalCode": "02140",
				"country":    "US",
			},
			"position": map[string]any{
				"longitude": -71.1426,
				"latitude":  42.3956,
			},
			"managingOrganization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"partOf":               map[string]any{"reference": "Location/plannet-loc-clinic"},
			"hoursOfOperation": []map[string]any{
				{
					"daysOfWeek":  []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":      false,
					"openingTime": "08:30:00",
					"closingTime": "17:00:00",
				},
			},
			"availabilityExceptions": "Closed weekends and federal holidays",
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("HealthcareService/plannet-svc-001", map[string]any{
			"resourceType": "HealthcareService",
			"id":           "plannet-svc-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-HealthcareService"},
			},
			"extension": []map[string]any{
				plannetNewPatientsExt("Organization/plannet-network-001"),
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/delivery-method",
					"extension": []map[string]any{
						{
							"url": "type",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/DeliveryMethodCS",
										"code":    "physical",
										"display": "Physical",
									},
								},
							},
						},
					},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "PRN", "display": "Provider number"},
						},
					},
					"system": "https://flint-fhir.io/service-id",
					"value":  "SVC-CARDIO-001",
				},
			},
			"active":     true,
			"providedBy": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/HealthcareServiceCategoryCS",
							"code":    "outpat",
							"display": "Clinic or Outpatient Facility",
						},
					},
				},
			},
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://snomed.info/sct", "code": "394579002", "display": "Cardiology"},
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
			"name":    "Outpatient Consultative Cardiology",
			"comment": "Comprehensive diagnostic and preventive cardiology care",
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-4200",
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"coverageArea": []map[string]any{
				{"reference": "Location/plannet-loc-parent"},
			},
			"appointmentRequired": true,
			"availableTime": []map[string]any{
				{
					"daysOfWeek":         []string{"mon", "tue", "wed", "thu", "fri"},
					"allDay":             false,
					"availableStartTime": "08:30:00",
					"availableEndTime":   "17:00:00",
				},
			},
			"notAvailable": []map[string]any{
				{
					"description": "Closed Thanksgiving Day",
					"during": map[string]any{
						"start": "2026-11-26",
						"end":   "2026-11-27",
					},
				},
			},
			"availabilityExceptions": "Holiday hours may vary",
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),
	}
}
