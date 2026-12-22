package main

import "encoding/json"

func plannetGeoExt(lat, lon float64) map[string]any {
	return map[string]any{
		"url": "http://hl7.org/fhir/StructureDefinition/geolocation",
		"extension": []map[string]any{
			{"url": "latitude", "valueDecimal": lat},
			{"url": "longitude", "valueDecimal": lon},
		},
	}
}

func plannetAvailableTimeExt() map[string]any {
	return map[string]any{
		"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/contactpoint-availabletime",
		"extension": []map[string]any{
			{"url": "daysOfWeek", "valueCode": "mon"},
			{"url": "allDay", "valueBoolean": false},
			{"url": "availableStartTime", "valueTime": "08:00:00"},
			{"url": "availableEndTime", "valueTime": "17:00:00"},
		},
	}
}

func plannetViaIntermediaryExt(orgRef string) map[string]any {
	return map[string]any{
		"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/via-intermediary",
		"valueReference": map[string]any{"reference": orgRef},
	}
}

func plannetNewPatientsExt(networkRef string) map[string]any {
	return map[string]any{
		"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/newpatients",
		"extension": []map[string]any{
			{
				"url": "acceptingPatients",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/AcceptingPatientsCS",
							"code":    "newpt",
							"display": "Accepting",
						},
					},
				},
			},
			{
				"url":            "fromNetwork",
				"valueReference": map[string]any{"reference": networkRef},
			},
		},
	}
}

func plannetQualificationExt(issuerRef string) map[string]any {
	return map[string]any{
		"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/qualification",
		"extension": []map[string]any{
			{
				"url": "identifier",
				"valueIdentifier": map[string]any{
					"system": "https://flint-fhir.io/credentials",
					"value":  "CRED-MA-9001",
				},
			},
			{
				"url": "code",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/v2-0360",
							"code":    "MD",
							"display": "Doctor of Medicine",
						},
					},
				},
			},
			{
				"url":            "issuer",
				"valueReference": map[string]any{"reference": issuerRef},
			},
			{
				"url":       "status",
				"valueCode": "active",
			},
			{
				"url": "period",
				"valuePeriod": map[string]any{
					"start": "2020-01-01",
					"end":   "2030-12-31",
				},
			},
			{
				"url": "whereValid",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "https://www.usps.com/",
							"code":    "MA",
							"display": "Massachusetts",
						},
					},
				},
			},
		},
	}
}

// PlanNetTransactionBundleJSON returns a deterministic FHIR R4 transaction Bundle
// covering all 9 HL7 Da Vinci PDex Plan-Net v1.1.0 profiles, Must-Support elements,
// extensions, forward chains, reverse chains (_has), _include, and _revinclude links.
func PlanNetTransactionBundleJSON() ([]byte, error) {
	entries := plannetEndpointAndOrgEntries()
	entries = append(entries, plannetLocationAndServiceEntries()...)
	entries = append(entries, plannetPractitionerAndPlanEntries()...)

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        entries,
	}
	return json.MarshalIndent(bundle, "", "  ")
}

func plannetEndpointAndOrgEntries() []map[string]any {
	return []map[string]any{
		putEntry("Endpoint/plannet-ep-001", map[string]any{
			"resourceType": "Endpoint",
			"id":           "plannet-ep-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Endpoint"},
			},
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/endpoint-usecase",
					"extension": []map[string]any{
						{
							"url": "type",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/EndpointUsecaseCS",
										"code":    "treatment",
										"display": "Treatment",
									},
								},
							},
						},
						{
							"url":      "standard",
							"valueUri": "http://hl7.org/fhir/us/core",
						},
					},
				},
			},
			"status": "active",
			"connectionType": map[string]any{
				"system":  "http://terminology.hl7.org/CodeSystem/endpoint-connection-type",
				"code":    "hl7-fhir-rest",
				"display": "HL7 FHIR",
			},
			"name":                 "Acme FHIR R4 Provider Directory Endpoint",
			"managingOrganization": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"contact": []map[string]any{
				{"system": "email", "value": "fhir-directory@acme-health.example.org"},
			},
			"payloadType": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/EndpointPayloadTypeCS",
							"code":    "NA",
							"display": "Not Applicable",
						},
					},
				},
			},
			"payloadMimeType": []string{"application/fhir+json"},
			"address":         "https://flint-fhir.io/r4",
		}),

		putEntry("Organization/plannet-org-parent", map[string]any{
			"resourceType": "Organization",
			"id":           "plannet-org-parent",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Organization"},
			},
			"extension": []map[string]any{
				{
					"url":         "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/org-description",
					"valueString": "Acme Regional Health System and Integrated Payer",
				},
				plannetQualificationExt("Organization/plannet-org-parent"),
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference",
					"valueReference": map[string]any{"reference": "Location/plannet-loc-parent"},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI", "display": "National provider identifier"},
						},
					},
					"system": "http://hl7.org/fhir/sid/us-npi",
					"value":  "1114999998",
				},
			},
			"active": true,
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrgTypeCS",
							"code":    "payer",
							"display": "Payer",
						},
					},
				},
			},
			"name":  "Acme Regional Health System",
			"alias": []string{"Acme Health"},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "800-555-1000",
					"rank":   1,
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-parent"),
					},
				},
			},
			"address": []map[string]any{
				{
					"type":       "both",
					"text":       "100 Main St, Boston, MA 02110, US",
					"line":       []string{"100 Main St"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02110",
					"country":    "US",
					"extension":  []map[string]any{plannetGeoExt(42.3601, -71.0589)},
				},
			},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "Provider Relations"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "800-555-1001", "use": "work"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Organization/plannet-org-clinic", map[string]any{
			"resourceType": "Organization",
			"id":           "plannet-org-clinic",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Organization"},
			},
			"extension": []map[string]any{
				{
					"url":         "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/org-description",
					"valueString": "Acme Outpatient Cardiology Specialty Clinic",
				},
				plannetQualificationExt("Organization/plannet-org-parent"),
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference",
					"valueReference": map[string]any{"reference": "Location/plannet-loc-clinic"},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI", "display": "National provider identifier"},
						},
					},
					"system": "http://hl7.org/fhir/sid/us-npi",
					"value":  "1225888887",
				},
			},
			"active": true,
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrgTypeCS",
							"code":    "fac",
							"display": "Facility",
						},
					},
				},
			},
			"name":  "Acme Cardiology Specialty Clinic",
			"alias": []string{"Acme Heart Clinic"},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-2200",
					"rank":   1,
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-parent"),
					},
				},
			},
			"address": []map[string]any{
				{
					"type":       "both",
					"text":       "250 CambridgePark Dr, Cambridge, MA 02140, US",
					"line":       []string{"250 CambridgePark Dr"},
					"city":       "Cambridge",
					"state":      "MA",
					"postalCode": "02140",
					"country":    "US",
					"extension":  []map[string]any{plannetGeoExt(42.3956, -71.1426)},
				},
			},
			"partOf": map[string]any{"reference": "Organization/plannet-org-parent"},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "Clinic Scheduling"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "617-555-2201", "use": "work"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Organization/plannet-org-dept", map[string]any{
			"resourceType": "Organization",
			"id":           "plannet-org-dept",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Organization"},
			},
			"extension": []map[string]any{
				{
					"url":         "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/org-description",
					"valueString": "Acme Cardiology Electrophysiology Department",
				},
				plannetQualificationExt("Organization/plannet-org-parent"),
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference",
					"valueReference": map[string]any{"reference": "Location/plannet-loc-clinic"},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "NPI", "display": "National provider identifier"},
						},
					},
					"system": "http://hl7.org/fhir/sid/us-npi",
					"value":  "1336777776",
				},
			},
			"active": true,
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrgTypeCS",
							"code":    "fac",
							"display": "Facility",
						},
					},
				},
			},
			"name":  "Acme Cardiology Electrophysiology Department",
			"alias": []string{"Acme EP Lab"},
			"telecom": []map[string]any{
				{
					"system": "phone",
					"value":  "617-555-2250",
					"rank":   1,
					"extension": []map[string]any{
						plannetAvailableTimeExt(),
						plannetViaIntermediaryExt("Organization/plannet-org-clinic"),
					},
				},
			},
			"address": []map[string]any{
				{
					"type":       "both",
					"text":       "250 CambridgePark Dr, Cambridge, MA 02140, US",
					"line":       []string{"250 CambridgePark Dr"},
					"city":       "Cambridge",
					"state":      "MA",
					"postalCode": "02140",
					"country":    "US",
					"extension":  []map[string]any{plannetGeoExt(42.3956, -71.1426)},
				},
			},
			"partOf": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "EP Scheduling"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "617-555-2251", "use": "work"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Organization/plannet-network-001", map[string]any{
			"resourceType": "Organization",
			"id":           "plannet-network-001",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Network"},
			},
			"extension": []map[string]any{
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference",
					"valueReference": map[string]any{"reference": "Location/plannet-loc-parent"},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "XX", "display": "Organization identifier"},
						},
					},
					"system": "https://flint-fhir.io/network-id",
					"value":  "NET-PPO-MA-001",
				},
			},
			"active": true,
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrgTypeCS",
							"code":    "ntwk",
							"display": "Network",
						},
					},
				},
			},
			"name": "Acme Cardiology Specialty Clinic PPO Network",
			"address": []map[string]any{
				{
					"line":       []string{"100 Main St"},
					"city":       "Boston",
					"state":      "MA",
					"postalCode": "02110",
					"country":    "US",
				},
			},
			"partOf": map[string]any{"reference": "Organization/plannet-org-parent"},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "Network Helpdesk"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "800-555-3101"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),

		putEntry("Organization/plannet-network-002", map[string]any{
			"resourceType": "Organization",
			"id":           "plannet-network-002",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Network"},
			},
			"extension": []map[string]any{
				{
					"url":            "http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference",
					"valueReference": map[string]any{"reference": "Location/plannet-loc-clinic"},
				},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "XX", "display": "Organization identifier"},
						},
					},
					"system": "https://flint-fhir.io/network-id",
					"value":  "NET-CARDIO-MA-002",
				},
			},
			"active": true,
			"type": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-pdex-plan-net/CodeSystem/OrgTypeCS",
							"code":    "ntwk",
							"display": "Network",
						},
					},
				},
			},
			"name": "Acme Cardiology Specialty Clinic Regional Network",
			"address": []map[string]any{
				{
					"line":       []string{"250 CambridgePark Dr"},
					"city":       "Cambridge",
					"state":      "MA",
					"postalCode": "02140",
					"country":    "US",
				},
			},
			"partOf": map[string]any{"reference": "Organization/plannet-org-clinic"},
			"contact": []map[string]any{
				{
					"name": map[string]any{"text": "Regional Network Desk"},
					"telecom": []map[string]any{
						{"system": "phone", "value": "800-555-3201"},
					},
				},
			},
			"endpoint": []map[string]any{
				{"reference": "Endpoint/plannet-ep-001"},
			},
		}),
	}
}
