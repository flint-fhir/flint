package main

func c4bbEOBEntries(v200 bool) []map[string]any {
	pnoReason := map[string]any{
		"coding": []map[string]any{
			{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "innetwork"},
		},
	}
	paidReason := map[string]any{
		"coding": []map[string]any{
			{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "innetwork"},
		},
	}
	adjReasonCC := map[string]any{
		"coding": []map[string]any{
			{"system": "https://x12.org/codes/claim-adjustment-reason-codes", "code": "45", "display": "Charge exceeds fee schedule"},
		},
	}

	relClaimCode := "prior"
	outpatientCareTeamRole := "performing"
	if v200 {
		relClaimCode = "replacedby"
		outpatientCareTeamRole = "rendering"
	}

	inpSupportingInfo := []map[string]any{
		c4bbSupportingInfo(1, "admissionperiod", map[string]any{"timingPeriod": map[string]any{"start": "2026-01-10", "end": "2026-01-14"}}),
		c4bbSupportingInfo(2, "clmrecvddate", map[string]any{"timingDate": "2026-01-18"}),
		c4bbSupportingInfo(3, "typeofbill", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/TypeOfBill", "code": "0111"}}}}),
		c4bbSupportingInfo(4, "pointoforigin", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PointOfOrigin", "code": "1"}}}}),
		c4bbSupportingInfo(5, "admtype", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PriorityTypeOfAdmitOrVisit", "code": "1"}}}}),
		c4bbSupportingInfo(6, "discharge-status", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PatDischargeStatus", "code": "01"}}}}),
		c4bbSupportingInfo(7, "drg", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.cms.gov/Medicare/Medicare-Fee-for-Service-Payment/AcuteInpatientPPS/MS-DRG-Classifications-and-Software", "code": "291"}}}}),
		c4bbSupportingInfo(8, "medicalrecordnumber", map[string]any{"valueString": "MRN-ALICE-001"}),
		c4bbSupportingInfo(9, "patientaccountnumber", map[string]any{"valueString": "ACCT-ALICE-001"}),
	}
	inpItemAdj := []map[string]any{
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 4200.00),
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 3800.00),
		c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
		c4bbDiscrimAdj("allowedunits", map[string]any{"value": 4}),
	}
	inpHeaderAdj := []map[string]any{
		c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
		c4bbDiscrimAdj("billingnetworkstatus", map[string]any{"reason": pnoReason}),
		c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
	}
	outSupportingInfo := []map[string]any{
		c4bbSupportingInfo(1, "clmrecvddate", map[string]any{"timingDate": "2026-02-07"}),
		c4bbSupportingInfo(2, "typeofbill", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/TypeOfBill", "code": "0131"}}}}),
		c4bbSupportingInfo(3, "pointoforigin", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PointOfOrigin", "code": "1"}}}}),
		c4bbSupportingInfo(4, "admtype", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PriorityTypeOfAdmitOrVisit", "code": "3"}}}}),
		c4bbSupportingInfo(5, "discharge-status", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PatDischargeStatus", "code": "01"}}}}),
		c4bbSupportingInfo(6, "medicalrecordnumber", map[string]any{"valueString": "MRN-ALICE-001"}),
		c4bbSupportingInfo(7, "patientaccountnumber", map[string]any{"valueString": "ACCT-ALICE-002"}),
	}
	outItemAdj := []map[string]any{
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 250.00),
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 210.00),
		c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
		c4bbDiscrimAdj("allowedunits", map[string]any{"value": 1}),
	}
	outHeaderAdj := []map[string]any{
		c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
		c4bbDiscrimAdj("billingnetworkstatus", map[string]any{"reason": pnoReason}),
		c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
	}
	pharmSupportingInfo := []map[string]any{
		c4bbSupportingInfo(1, "dayssupply", map[string]any{"valueQuantity": map[string]any{"value": 30}}),
		c4bbSupportingInfo(2, "dawcode", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/NCPDPDispensedAsWrittenOrProductSelectionCode", "code": "0"}}}}),
		c4bbSupportingInfo(3, "refillnum", map[string]any{"valueQuantity": map[string]any{"value": 1}}),
		c4bbSupportingInfo(4, "refillsauthorized", map[string]any{"valueQuantity": map[string]any{"value": 5}}),
		c4bbSupportingInfo(5, "brandgenericindicator", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/NCPDPBrandGenericIndicator", "code": "G"}}}}),
		c4bbSupportingInfo(6, "rxorigincode", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/NCPDPPrescriptionOriginCode", "code": "3"}}}}),
		c4bbSupportingInfo(7, "clmrecvddate", map[string]any{"timingDate": "2026-03-15"}),
		c4bbSupportingInfo(8, "compoundcode", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/NCPDPCompoundCode", "code": "1"}}}}),
	}
	pharmItemAdj := []map[string]any{
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 45.00),
		c4bbAmountAdj("http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBAdjudication", "drugcost", 40.00),
		c4bbDiscrimAdj("rejectreason", map[string]any{
			"reason": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/NCPDPRejectCode", "code": "70"}},
			},
		}),
	}
	profSupportingInfo := []map[string]any{
		c4bbSupportingInfo(1, "clmrecvddate", map[string]any{"timingDate": "2026-04-03"}),
		c4bbSupportingInfo(2, "servicefacility", map[string]any{"valueReference": map[string]any{"reference": "Location/loc-c4bb-001"}}),
		c4bbSupportingInfo(3, "medicalrecordnumber", map[string]any{"valueString": "MRN-ALICE-001"}),
		c4bbSupportingInfo(4, "patientaccountnumber", map[string]any{"valueString": "ACCT-ALICE-005"}),
		c4bbSupportingInfo(5, "patientweight", map[string]any{"valueQuantity": map[string]any{"value": 150, "unit": "[lb_av]", "system": "http://unitsofmeasure.org", "code": "[lb_av]"}}),
		c4bbSupportingInfo(6, "ambulancetransportreason", map[string]any{"reason": map[string]any{"system": "https://x12.org/codesystem.x12.org/ambulance-transport-reason-codes", "code": "A"}}),
		c4bbSupportingInfo(7, "transportationdistance", map[string]any{"valueQuantity": map[string]any{"value": 12, "unit": "[mi_i]", "system": "http://unitsofmeasure.org", "code": "[mi_i]"}}),
		c4bbSupportingInfo(8, "roudtrippurpose", map[string]any{"valueString": "Specialty cardiology evaluation"}),
		c4bbSupportingInfo(9, "stretcherpurpose", map[string]any{"valueString": "Cardiac monitoring required"}),
		c4bbSupportingInfo(10, "pickuplocation", map[string]any{"valueString": "742 Evergreen Terrace, Boston, MA"}),
		c4bbSupportingInfo(11, "dropofflocation", map[string]any{"valueString": "55 Fruit Street, Boston, MA"}),
	}
	profItemAdj := []map[string]any{
		c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 180.00),
		c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
		c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
		c4bbDiscrimAdj("allowedunits", map[string]any{"value": 1}),
	}
	if !v200 {
		inpSupportingInfo = append(inpSupportingInfo, c4bbSupportingInfo(10, "billingnetworkcontractingstatus", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "contracted"}}}}))
		inpItemAdj = append(inpItemAdj, c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))
		inpHeaderAdj = append(inpHeaderAdj, c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 4200.00), c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))

		outSupportingInfo = append(outSupportingInfo, c4bbSupportingInfo(8, "billingnetworkcontractingstatus", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "contracted"}}}}))
		outItemAdj = append(outItemAdj, c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))
		outHeaderAdj = append(outHeaderAdj, c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 250.00), c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))

		pharmSupportingInfo = append(pharmSupportingInfo, c4bbSupportingInfo(9, "billingnetworkcontractingstatus", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "contracted"}}}}))
		pharmItemAdj = append(pharmItemAdj, c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))

		profSupportingInfo = append(profSupportingInfo,
			c4bbSupportingInfo(12, "billingnetworkcontractingstatus", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "contracted"}}}}),
			c4bbSupportingInfo(13, "performingnetworkcontractingstatus", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "contracted"}}}}),
		)
		profItemAdj = append(profItemAdj, c4bbDiscrimAdj("denialreason", map[string]any{"reason": adjReasonCC}))
	}

	return []map[string]any{
		// EOB #1: Inpatient Institutional (carries 5 distinct included refs + Organization payee for Seed Rule C!)
		putEntry("ExplanationOfBenefit/eob-c4bb-01-inpatient", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-c4bb-01-inpatient",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-ExplanationOfBenefit-Inpatient-Institutional", v200)},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "uc"},
						},
					},
					"system": "http://flint.health/c4bb/claim",
					"value":  "UC-INP-001",
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional"},
				},
			},
			"subType": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBInstitutionalClaimSubType", "code": "inpatient"},
				},
			},
			"use":            "claim",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-01-10", "end": "2026-01-14"},
			"created":        "2026-01-20T10:00:00Z",
			"insurer":        map[string]any{"reference": "Organization/org-c4bb-insurer"},
			"provider":       map[string]any{"reference": "Practitioner/prac-c4bb-001"},
			"outcome":        "complete",
			"related": []map[string]any{
				{
					"relationship": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBRelatedClaimRelationshipCodes", "code": relClaimCode},
						},
					},
					"reference": map[string]any{"system": "http://flint.health/c4bb/claim", "value": "UC-PRIOR-000"},
				},
			},
			"payee": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/payeetype", "code": "provider"},
					},
				},
				"party": map[string]any{"reference": "Organization/org-c4bb-insurer"},
			},
			"careTeam": []map[string]any{
				{
					"sequence": 1,
					"provider": map[string]any{"reference": "Practitioner/prac-c4bb-002"},
					"role": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimCareTeamRole", "code": "attending"},
						},
					},
				},
			},
			"supportingInfo": inpSupportingInfo,
			"diagnosis": []map[string]any{
				{
					"sequence": 1,
					"diagnosisCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": "I50.9"}},
					},
					"type": []map[string]any{
						{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ex-diagnosistype", "code": "principal"}}},
					},
					"onAdmission": map[string]any{
						"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/PresentOnAdmissionIndicator", "code": "Y"}},
					},
				},
			},
			"procedure": []map[string]any{
				{
					"sequence": 1,
					"type": []map[string]any{
						{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimProcedureType", "code": "principal"}}},
					},
					"date": "2026-01-11",
					"procedureCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "http://www.cms.gov/Medicare/Coding/ICD10", "code": "02HV33Z"}},
					},
				},
			},
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-c4bb-001"}},
			},
			"item": []map[string]any{
				{
					"sequence": 1,
					"revenue": map[string]any{
						"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/RevenueCodes", "code": "0120"}},
					},
					"productOrService": map[string]any{
						"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "99223"}},
					},
					"modifier": []map[string]any{
						{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "25"}}},
					},
					"servicedPeriod": map[string]any{"start": "2026-01-10", "end": "2026-01-14"},
					"quantity":       map[string]any{"value": 4},
					"noteNumber":     []int{1},
					"adjudication":   inpItemAdj,
				},
			},
			"adjudication": inpHeaderAdj,
			"total": []map[string]any{
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 4200.00),
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 3800.00),
				c4bbAmountAdj("http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "innetwork", 3800.00),
			},
			"payment": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "paid"}},
				},
				"date":   "2026-01-22",
				"amount": map[string]any{"value": 3800.00, "currency": "USD"},
			},
			"processNote": []map[string]any{
				{"number": 1, "text": "Inpatient institutional claim processed in full."},
			},
		}),
		// EOB #2: Outpatient Institutional (references RelatedPerson/rel-c4bb-001 on payee.party for Seed Rule B!)
		putEntry("ExplanationOfBenefit/eob-c4bb-02-outpatient", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-c4bb-02-outpatient",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-ExplanationOfBenefit-Outpatient-Institutional", v200)},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "uc"},
						},
					},
					"system": "http://flint.health/c4bb/claim",
					"value":  "UC-OUT-002",
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional"},
				},
			},
			"subType": map[string]any{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBInstitutionalClaimSubType", "code": "outpatient"},
				},
			},
			"use":            "claim",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-02-05", "end": "2026-02-05"},
			"created":        "2026-02-10T10:00:00Z",
			"insurer":        map[string]any{"reference": "Organization/org-c4bb-insurer"},
			"provider":       map[string]any{"reference": "Organization/org-c4bb-hospital"},
			"outcome":        "complete",
			"payee": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/payeetype", "code": "other"},
					},
				},
				"party": map[string]any{"reference": "RelatedPerson/rel-c4bb-001"},
			},
			"careTeam": []map[string]any{
				{
					"sequence": 1,
					"provider": map[string]any{"reference": "Practitioner/prac-c4bb-001"},
					"role": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimCareTeamRole", "code": outpatientCareTeamRole},
						},
					},
					"qualification": map[string]any{
						"coding": []map[string]any{
							{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X"},
						},
					},
				},
			},
			"supportingInfo": outSupportingInfo,
			"diagnosis": []map[string]any{
				{
					"sequence": 1,
					"diagnosisCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": "I10"}},
					},
					"type": []map[string]any{
						{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ex-diagnosistype", "code": "principal"}}},
					},
				},
			},
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-c4bb-001"}},
			},
			"item": []map[string]any{
				{
					"sequence": 1,
					"revenue": map[string]any{
						"coding": []map[string]any{{"system": "https://www.nubc.org/CodeSystem/RevenueCodes", "code": "0300"}},
					},
					"productOrService": map[string]any{
						"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "80053"}},
					},
					"modifier": []map[string]any{
						{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "26"}}},
					},
					"servicedDate": "2026-02-05",
					"quantity":     map[string]any{"value": 1},
					"noteNumber":   []int{1},
					"adjudication": outItemAdj,
				},
			},
			"adjudication": outHeaderAdj,
			"total": []map[string]any{
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 250.00),
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 210.00),
				c4bbAmountAdj("http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "innetwork", 210.00),
			},
			"payment": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "paid"}},
				},
				"date":   "2026-02-12",
				"amount": map[string]any{"value": 210.00, "currency": "USD"},
			},
			"processNote": []map[string]any{
				{"number": 1, "text": "Outpatient laboratory panel adjudicated."},
			},
		}),
		// EOB #3: Oral
		putEntry("ExplanationOfBenefit/eob-c4bb-03-oral", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-c4bb-03-oral",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-ExplanationOfBenefit-Oral", v200)},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "uc"},
						},
					},
					"system": "http://flint.health/c4bb/claim",
					"value":  "UC-ORAL-003",
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "oral"},
				},
			},
			"use":            "claim",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-03-01", "end": "2026-03-01"},
			"created":        "2026-03-05T10:00:00Z",
			"insurer":        map[string]any{"reference": "Organization/org-c4bb-insurer"},
			"provider":       map[string]any{"reference": "Practitioner/prac-c4bb-001"},
			"outcome":        "complete",
			"payee": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/payeetype", "code": "provider"}},
				},
				"party": map[string]any{"reference": "Practitioner/prac-c4bb-001"},
			},
			"careTeam": []map[string]any{
				{
					"sequence": 1,
					"provider": map[string]any{"reference": "Practitioner/prac-c4bb-001"},
					"role": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimCareTeamRole", "code": "rendering"},
						},
					},
					"qualification": map[string]any{
						"coding": []map[string]any{
							{"system": "http://nucc.org/provider-taxonomy", "code": "122300000X"},
						},
					},
				},
			},
			"supportingInfo": []map[string]any{
				c4bbSupportingInfo(1, "clmrecvddate", map[string]any{"timingDate": "2026-03-03"}),
				c4bbSupportingInfo(2, "servicefacility", map[string]any{"valueReference": map[string]any{"reference": "Location/loc-c4bb-001"}}),
				c4bbSupportingInfo(3, "orthodontics", map[string]any{"valueQuantity": map[string]any{"value": 12}}),
				c4bbSupportingInfo(4, "prosthesis", map[string]any{"valueBoolean": false}),
				c4bbSupportingInfo(5, "additionalbodysite", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ADAAreaOralCavitySystem", "code": "01"}}}}),
				c4bbSupportingInfo(6, "missingtoothnumber", map[string]any{"code": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ADAUniversalToothDesignationSystem", "code": "18"}}}}),
				c4bbSupportingInfo(7, "medicalrecordnumber", map[string]any{"valueString": "MRN-ALICE-001"}),
				c4bbSupportingInfo(8, "patientaccountnumber", map[string]any{"valueString": "ACCT-ALICE-003"}),
			},
			"diagnosis": []map[string]any{
				{
					"sequence": 1,
					"diagnosisCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": "K02.9"}},
					},
					"type": []map[string]any{
						{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ex-diagnosistype", "code": "principal"}}},
					},
				},
			},
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-c4bb-001"}},
			},
			"item": []map[string]any{
				{
					"sequence":            1,
					"informationSequence": []int{5},
					"productOrService": map[string]any{
						"coding": []map[string]any{{"system": "http://www.ada.org/cdt", "code": "D0120"}},
					},
					"modifier": []map[string]any{
						{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "22"}}},
					},
					"servicedDate": "2026-03-01",
					"locationCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "https://www.cms.gov/Medicare/Coding/place-of-service-codes/Place_of_Service_Code_Set", "code": "11"}},
					},
					"bodySite": map[string]any{
						"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ADAUniversalToothDesignationSystem", "code": "14"}},
					},
					"subSite": []map[string]any{
						{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBSurfaceCodes", "code": "M"}}},
					},
					"quantity":   map[string]any{"value": 1},
					"noteNumber": []int{1},
					"adjudication": []map[string]any{
						c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 120.00),
						c4bbDiscrimAdj("adjustmentreason", map[string]any{"reason": adjReasonCC}),
						c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
						c4bbDiscrimAdj("allowedunits", map[string]any{"value": 1}),
					},
				},
			},
			"adjudication": []map[string]any{
				c4bbDiscrimAdj("billingnetworkstatus", map[string]any{"reason": pnoReason}),
				c4bbDiscrimAdj("renderingnetworkstatus", map[string]any{"reason": pnoReason}),
				c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
			},
			"total": []map[string]any{
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 120.00),
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 100.00),
			},
			"payment": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "paid"}},
				},
				"date":   "2026-03-08",
				"amount": map[string]any{"value": 100.00, "currency": "USD"},
			},
			"processNote": []map[string]any{
				{"number": 1, "text": "Periodic oral evaluation adjudicated."},
			},
		}),
		// EOB #4: Pharmacy
		putEntry("ExplanationOfBenefit/eob-c4bb-04-pharmacy", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-c4bb-04-pharmacy",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-ExplanationOfBenefit-Pharmacy", v200)},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "uc"},
						},
					},
					"system": "http://flint.health/c4bb/claim",
					"value":  "UC-PHARM-004",
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "pharmacy"},
				},
			},
			"use":            "claim",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-03-15", "end": "2026-03-15"},
			"created":        "2026-03-16T10:00:00Z",
			"insurer":        map[string]any{"reference": "Organization/org-c4bb-insurer"},
			"provider":       map[string]any{"reference": "Organization/org-c4bb-hospital"},
			"outcome":        "complete",
			"payee": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/payeetype", "code": "provider"}},
				},
				"party": map[string]any{"reference": "Organization/org-c4bb-hospital"},
			},
			"careTeam": []map[string]any{
				{
					"sequence":    1,
					"provider":    map[string]any{"reference": "Practitioner/prac-c4bb-001"},
					"responsible": true,
					"role": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimCareTeamRole", "code": "prescribing"},
						},
					},
				},
			},
			"supportingInfo": pharmSupportingInfo,
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-c4bb-001"}},
			},
			"item": []map[string]any{
				{
					"sequence": 1,
					"productOrService": map[string]any{
						"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/ndc", "code": "0093-5056-98"}},
					},
					"servicedDate": "2026-03-15",
					"quantity":     map[string]any{"value": 30},
					"noteNumber":   []int{1},
					"adjudication": pharmItemAdj,
					"detail": []map[string]any{
						{
							"sequence": 1,
							"productOrService": map[string]any{
								"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/ndc", "code": "0093-5056-98"}},
							},
							"quantity": map[string]any{"value": 30},
						},
					},
				},
			},
			"adjudication": []map[string]any{
				c4bbDiscrimAdj("billingnetworkstatus", map[string]any{"reason": pnoReason}),
				c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
			},
			"total": []map[string]any{
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 45.00),
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 35.00),
				c4bbAmountAdj("http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "innetwork", 35.00),
			},
			"payment": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "paid"}},
				},
				"date":   "2026-03-17",
				"amount": map[string]any{"value": 35.00, "currency": "USD"},
			},
			"processNote": []map[string]any{
				{"number": 1, "text": "Pharmacy prescription claim adjudicated."},
			},
		}),
		// EOB #5: Professional NonClinician
		putEntry("ExplanationOfBenefit/eob-c4bb-05-professional", map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           "eob-c4bb-05-professional",
			"meta": map[string]any{
				"profile": []string{c4bbProfile("C4BB-ExplanationOfBenefit-Professional-NonClinician", v200)},
			},
			"identifier": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBIdentifierType", "code": "uc"},
						},
					},
					"system": "http://flint.health/c4bb/claim",
					"value":  "UC-PROF-005",
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional"},
				},
			},
			"use":            "claim",
			"patient":        map[string]any{"reference": "Patient/pat-alice-001"},
			"billablePeriod": map[string]any{"start": "2026-04-02", "end": "2026-04-02"},
			"created":        "2026-04-05T10:00:00Z",
			"insurer":        map[string]any{"reference": "Organization/org-c4bb-insurer"},
			"provider":       map[string]any{"reference": "Practitioner/prac-c4bb-001"},
			"outcome":        "complete",
			"payee": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/payeetype", "code": "provider"}},
				},
				"party": map[string]any{"reference": "Practitioner/prac-c4bb-001"},
			},
			"careTeam": []map[string]any{
				{
					"sequence": 1,
					"provider": map[string]any{"reference": "Practitioner/prac-c4bb-001"},
					"role": map[string]any{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBClaimCareTeamRole", "code": "rendering"},
						},
					},
					"qualification": map[string]any{
						"coding": []map[string]any{
							{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X"},
						},
					},
				},
			},
			"supportingInfo": profSupportingInfo,
			"diagnosis": []map[string]any{
				{
					"sequence": 1,
					"diagnosisCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": "I25.10"}},
					},
					"type": []map[string]any{
						{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/ex-diagnosistype", "code": "principal"}}},
					},
				},
			},
			"insurance": []map[string]any{
				{"focal": true, "coverage": map[string]any{"reference": "Coverage/cov-c4bb-001"}},
			},
			"item": []map[string]any{
				{
					"sequence":            1,
					"informationSequence": []int{5, 6, 7, 8, 9, 10, 11},
					"productOrService": map[string]any{
						"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "99214"}},
					},
					"modifier": []map[string]any{
						{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "25"}}},
					},
					"servicedPeriod": map[string]any{"start": "2026-04-02", "end": "2026-04-02"},
					"locationCodeableConcept": map[string]any{
						"coding": []map[string]any{{"system": "https://www.cms.gov/Medicare/Coding/place-of-service-codes/Place_of_Service_Code_Set", "code": "11"}},
					},
					"quantity":     map[string]any{"value": 1},
					"noteNumber":   []int{1},
					"adjudication": profItemAdj,
				},
			},
			"adjudication": []map[string]any{
				c4bbDiscrimAdj("billingnetworkstatus", map[string]any{"reason": pnoReason}),
				c4bbDiscrimAdj("renderingnetworkstatus", map[string]any{"reason": pnoReason}),
				c4bbDiscrimAdj("benefitpaymentstatus", map[string]any{"reason": paidReason}),
			},
			"total": []map[string]any{
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "submitted", 180.00),
				c4bbAmountAdj("http://terminology.hl7.org/CodeSystem/adjudication", "benefit", 150.00),
			},
			"payment": map[string]any{
				"type": map[string]any{
					"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/carin-bb/CodeSystem/C4BBPayerAdjudicationStatus", "code": "paid"}},
				},
				"date":   "2026-04-07",
				"amount": map[string]any{"value": 150.00, "currency": "USD"},
			},
			"processNote": []map[string]any{
				{"number": 1, "text": "Professional cardiology visit adjudicated."},
			},
		}),
	}
}
