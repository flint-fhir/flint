package server

import "encoding/base64"

func ccrrClinicalResources(patID, baseURL string) []map[string]any {
	probCond := map[string]any{
		"resourceType":       "Condition",
		"id":                 "cond-ccrr-problem-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"}},
		"extension":          []map[string]any{{"url": "http://hl7.org/fhir/StructureDefinition/condition-assertedDate", "valueDateTime": "2023-05-01"}},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}}},
		"category": []map[string]any{
			{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}}},
			{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-tags", "code": "sdoh"}}},
		},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"onsetDateTime":     "2023-05-01",
		"abatementDateTime": "2024-08-01",
		"recordedDate":      "2023-05-01",
	}

	allergyRes := map[string]any{
		"resourceType":       "AllergyIntolerance",
		"id":                 "allergy-ccrr-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-allergyintolerance"}},
		"clinicalStatus":     map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}}},
		"verificationStatus": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"}}},
		"code":               map[string]any{"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}}},
		"patient":            map[string]any{"reference": "Patient/" + patID},
		"reaction": []map[string]any{
			{"manifestation": []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "247472004", "display": "Hives"}}}}},
		},
	}

	medRes := map[string]any{
		"resourceType": "Medication",
		"id":           "med-ccrr-paclitaxel",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medication"}},
		"code":         map[string]any{"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "56946", "display": "Paclitaxel"}}},
	}

	medAdminRes := map[string]any{
		"resourceType": "MedicationAdministration",
		"id":           "ma-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-administration"}},
		"extension": []map[string]any{
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-procedure-intent",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "373808002", "display": "Curative - procedure intent"}}},
			},
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-treatment-termination-reason",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182992009", "display": "Treatment completed"}}},
			},
		},
		"status":       "completed",
		"statusReason": []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182856006", "display": "Drug stock out"}}}},
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "56946", "display": "Paclitaxel"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"context":           map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-20T10:00:00Z",
		"performer":         []map[string]any{{"actor": map[string]any{"reference": "Practitioner/prac-ccrr-1"}}},
		"reasonCode":        []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"reasonReference":   []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"note":              []map[string]any{{"text": "Infusion tolerated well"}},
		"dosage": map[string]any{
			"text":  "175 mg/m2 IV over 3 hours",
			"route": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "47625008", "display": "Intravenous route"}}},
			"dose":  map[string]any{"value": 300, "unit": "mg", "system": "http://unitsofmeasure.org", "code": "mg"},
		},
	}

	medStmtRes := map[string]any{
		"resourceType": "MedicationStatement",
		"id":           "ms-ccrr-1",
		"status":       "active",
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "10324", "display": "Tamoxifen"}},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"context":           map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-10-25",
		"dateAsserted":      "2024-10-25",
		"reasonReference":   []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"dosage":            []map[string]any{{"text": "20 mg PO daily"}},
	}

	medReqRes := map[string]any{
		"resourceType": "MedicationRequest",
		"id":           "mr-ccrr-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-request"}},
		"extension": []map[string]any{
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-procedure-intent",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "373808002", "display": "Curative - procedure intent"}}},
			},
			{
				"url":                  "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-treatment-termination-reason",
				"valueCodeableConcept": map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "182992009", "display": "Treatment completed"}}},
			},
		},
		"status":          "active",
		"intent":          "order",
		"category":        []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/medicationrequest-category", "code": "outpatient"}}}},
		"reportedBoolean": false,
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "10324", "display": "Tamoxifen"}},
		},
		"subject":         map[string]any{"reference": "Patient/" + patID},
		"encounter":       map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"authoredOn":      "2024-10-25",
		"requester":       map[string]any{"reference": "Practitioner/prac-ccrr-1"},
		"reasonCode":      []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
		"reasonReference": []map[string]any{{"reference": "Condition/cond-ccrr-primary"}},
		"dosageInstruction": []map[string]any{
			{
				"text":   "Take 1 tablet (20 mg) by mouth daily",
				"timing": map[string]any{"repeat": map[string]any{"frequency": 1, "period": 1, "periodUnit": "d"}},
				"route":  map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "26643006", "display": "Oral route"}}},
				"doseAndRate": []map[string]any{
					{"doseQuantity": map[string]any{"value": 20, "unit": "mg", "system": "http://unitsofmeasure.org", "code": "mg"}},
				},
			},
		},
		"dispenseRequest": map[string]any{
			"numberOfRepeatsAllowed": 3,
			"quantity":               map[string]any{"value": 30, "unit": "TAB", "system": "http://terminology.hl7.org/CodeSystem/v3-orderableDrugForm", "code": "TAB"},
		},
	}

	odhWork := map[string]any{
		"resourceType": "Observation",
		"id":           "obs-ccrr-odh-work",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/odh/StructureDefinition/odh-UsualWork"}},
		"status":       "final",
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"}}}},
		"code":         map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21843-8", "display": "History of Usual occupation"}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"effectivePeriod": map[string]any{
			"start": "2005-01-01",
		},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "urn:oid:2.16.840.1.114222.4.11.7186", "code": "3255", "display": "Registered nurses [3255]"},
				{"system": "2.16.840.1.114222.4.11.7186", "code": "3255", "display": "Registered nurses [3255]"},
				{"system": "urn:oid:2.16.840.1.114222.4.11.7901", "code": "29-1141.00.007136", "display": "Registered Nurse"},
				{"system": "2.16.840.1.114222.4.11.7901", "code": "29-1141.00.007136", "display": "Registered Nurse"},
			},
		},
		"component": []map[string]any{
			{
				"code": map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "21844-6", "display": "History of Usual industry"}}},
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{"system": "urn:oid:2.16.840.1.114222.4.11.7187", "code": "8190", "display": "Hospitals [8190]"},
						{"system": "2.16.840.1.114222.4.11.7187", "code": "8190", "display": "Hospitals [8190]"},
						{"system": "urn:oid:2.16.840.1.114222.4.11.7900", "code": "622110.002698", "display": "General Medical and Surgical Hospitals"},
						{"system": "2.16.840.1.114222.4.11.7900", "code": "622110.002698", "display": "General Medical and Surgical Hospitals"},
					},
				},
			},
		},
	}

	obsLab := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-lab-er",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "85337-4", "display": "Estrogen receptor Ag [Presence] in Breast cancer specimen by Immune stain"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T11:00:00Z",
		"performer":         []map[string]any{{"reference": "Organization/org-ccrr-1"}},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "10828004", "display": "Positive"}},
		},
	}

	drLab := map[string]any{
		"resourceType":      "DiagnosticReport",
		"id":                "dr-ccrr-lab-1",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "24323-8", "display": "Comprehensive metabolic 2000 panel"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-10T11:00:00Z",
		"issued":            "2024-09-10T12:00:00Z",
		"performer":         []map[string]any{{"reference": "Organization/org-ccrr-1"}},
		"result":            []map[string]any{{"reference": "Observation/obs-ccrr-lab-er"}},
	}

	docRef := map[string]any{
		"resourceType": "DocumentReference",
		"id":           "docref-ccrr-note-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference"}},
		"identifier":   []map[string]any{{"system": "http://hospital.smarthealthit.org/docs", "value": "DOC-CCRR-001"}},
		"status":       "current",
		"type":         map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "11488-4", "display": "Consult note"}}},
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-documentreference-category", "code": "clinical-note"}}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"date":         "2024-09-10T13:00:00Z",
		"author":       []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"custodian":    map[string]any{"reference": "Organization/org-ccrr-1"},
		"content": []map[string]any{
			{
				"attachment": map[string]any{
					"contentType": "text/plain",
					"data":        base64.StdEncoding.EncodeToString([]byte("Oncology Consultation Note: Stage IIA ER+ breast cancer.")),
					"url":         baseURL + "/Binary/docref-ccrr-note-1",
				},
				"format": map[string]any{"system": "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode", "code": "urn:ihe:iti:xds:2017:mimeTypeSufficient"},
			},
		},
		"context": map[string]any{
			"encounter": []map[string]any{{"reference": "Encounter/enc-ccrr-1"}},
			"period":    map[string]any{"start": "2024-09-10T09:00:00Z", "end": "2024-09-10T09:45:00Z"},
		},
	}

	drNote := map[string]any{
		"resourceType":      "DiagnosticReport",
		"id":                "dr-ccrr-note-1",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-note"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://loinc.org", "code": "LP7839-6", "display": "Pathology"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "60568-3", "display": "Pathology Synoptic report"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"encounter":         map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"effectiveDateTime": "2024-09-10T11:30:00Z",
		"issued":            "2024-09-10T12:30:00Z",
		"performer":         []map[string]any{{"reference": "Practitioner/prac-ccrr-1"}},
		"media":             []map[string]any{{"link": map[string]any{"display": "Pathology Image"}}},
		"presentedForm": []map[string]any{
			{"contentType": "text/plain", "data": base64.StdEncoding.EncodeToString([]byte("Pathology narrative report.")), "url": baseURL + "/Binary/dr-ccrr-note-1"},
		},
	}

	srPlan := map[string]any{
		"resourceType":       "ServiceRequest",
		"id":                 "sr-ccrr-plan-1",
		"meta":               map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-servicerequest"}},
		"status":             "active",
		"intent":             "plan",
		"category":           []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "387713003", "display": "Surgical procedure"}}}},
		"code":               map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "392021009", "display": "Lumpectomy of breast"}}},
		"subject":            map[string]any{"reference": "Patient/" + patID},
		"encounter":          map[string]any{"reference": "Encounter/enc-ccrr-1"},
		"occurrenceDateTime": "2024-12-01",
		"authoredOn":         "2024-09-10",
		"requester":          map[string]any{"reference": "Practitioner/prac-ccrr-1"},
		"reasonCode":         []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
	}

	carePlanRes := map[string]any{
		"resourceType": "CarePlan",
		"id":           "cp-ccrr-plan-1",
		"meta":         map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careplan"}},
		"text":         ccrrXHTML("Multidisciplinary Breast Oncology Care Plan: Lumpectomy followed by adjuvant radiation and endocrine therapy."),
		"status":       "active",
		"intent":       "plan",
		"category":     []map[string]any{{"coding": []map[string]any{{"system": "http://hl7.org/fhir/us/core/CodeSystem/careplan-category", "code": "assess-plan"}}}},
		"subject":      map[string]any{"reference": "Patient/" + patID},
	}

	surgProc := map[string]any{
		"resourceType":      "Procedure",
		"id":                "proc-ccrr-lumpectomy",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-procedure"}},
		"basedOn":           []map[string]any{{"reference": "ServiceRequest/sr-ccrr-plan-1"}},
		"status":            "completed",
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "392021009", "display": "Lumpectomy of breast"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"performedDateTime": "2024-09-18",
		"performer":         []map[string]any{{"actor": map[string]any{"reference": "Practitioner/prac-ccrr-1"}}},
		"reasonCode":        []map[string]any{{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}}}},
	}

	vitalObs := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-weight",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-weight"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T09:05:00Z",
		"valueQuantity":     map[string]any{"value": 64.5, "unit": "kg", "system": "http://unitsofmeasure.org", "code": "kg"},
	}

	smokingObs := map[string]any{
		"resourceType":      "Observation",
		"id":                "obs-ccrr-smoking",
		"meta":              map[string]any{"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-smokingstatus"}},
		"status":            "final",
		"category":          []map[string]any{{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"}}}},
		"code":              map[string]any{"coding": []map[string]any{{"system": "http://loinc.org", "code": "72166-2", "display": "Tobacco smoking status"}}},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": "2024-09-10T09:05:00Z",
		"issued":            "2024-09-10T09:10:00Z",
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "266919005", "display": "Never smoked tobacco"}},
		},
	}

	return []map[string]any{
		probCond,
		allergyRes,
		medAdminRes,
		medStmtRes,
		medReqRes,
		medRes,
		odhWork,
		obsLab,
		drLab,
		docRef,
		drNote,
		srPlan,
		carePlanRes,
		surgProc,
		vitalObs,
		smokingObs,
	}
}
