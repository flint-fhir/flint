package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func buildUDSPlusManifestMap(baseURL string) map[string]any {
	expTime := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	subTime := time.Now().UTC().Format(time.RFC3339)
	streams := []struct {
		resType string
		slug    string
	}{
		{"Patient", "patient"},
		{"Condition", "condition"},
		{"Observation", "observation"},
		{"AdverseEvent", "adverse_event"},
		{"AllergyIntolerance", "allergy_intolerance"},
		{"Coverage", "coverage"},
		{"Immunization", "immunization"},
		{"MedicationRequest", "medication_request"},
		{"MedicationStatement", "medication_statement"},
		{"Procedure", "procedure"},
		{"RelatedPerson", "related_person"},
		{"Parameters", "reporting_parameters"},
		{"ServiceRequest", "service_request"},
		{"Encounter", "encounter"},
		{"Parameters", "data_urls"},
		{"Location", "location"},
	}
	params := []map[string]any{
		{"name": "inputFormat", "valueCode": "fhir+ndjson"},
		{"name": "submissionId", "valueString": "flint-uds-plus-sub-001"},
		{"name": "submissionTime", "valueDateTime": subTime},
		{
			"name": "hcInformation",
			"part": []map[string]any{
				{"name": "uei", "valueString": "FLINTUEI1234"},
				{"name": "grantNumber", "valueString": "H80CS34333"},
				{"name": "hcName", "valueString": "Flint Community Health Center"},
				{
					"name": "hcAddress",
					"valueAddress": map[string]any{
						"line":       []string{"100 Health Way"},
						"city":       "Boston",
						"state":      "MA",
						"postalCode": "02115",
						"country":    "US",
					},
				},
				{
					"name": "hcContactPerson",
					"valueHumanName": map[string]any{
						"family": "Taylor",
						"given":  []string{"Elizabeth"},
					},
				},
				{
					"name": "hcContactPhone",
					"valueContactPoint": map[string]any{
						"system": "phone",
						"value":  "617-555-0199",
					},
				},
				{"name": "hcPrenatalCareByReferralOnly", "valueBoolean": true},
			},
		},
		{"name": "importProtocol", "valueCode": "https"},
	}
	for _, st := range streams {
		params = append(params, map[string]any{
			"name": "udsData",
			"part": []map[string]any{
				{"name": "type", "valueCode": st.resType},
				{"name": "url", "valueUrl": baseURL + "/$uds-plus-ndjson/" + st.slug},
				{"name": "expirationTime", "valueDateTime": expTime},
			},
		})
	}
	return map[string]any{
		"resourceType": "Parameters",
		"id":           "flint-uds-plus-manifest",
		"meta": map[string]any{
			"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-import-manifest"},
		},
		"parameter": params,
	}
}

func buildUDSPlusResourcesBySlug(baseURL string) map[string]map[string]any {
	return map[string]map[string]any{
		"manifest": buildUDSPlusManifestMap(baseURL),
		"patient": {
			"resourceType": "Patient",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-patient"},
			},
			"extension": []map[string]any{
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
					"extension": []map[string]any{
						{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2106-3", "display": "White"}},
						{"url": "text", "valueString": "White"},
					},
				},
				{
					"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
					"extension": []map[string]any{
						{"url": "ombCategory", "valueCoding": map[string]any{"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2135-2", "display": "Hispanic or Latino"}},
						{"url": "text", "valueString": "Hispanic or Latino"},
					},
				},
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-birthsex-extension", "valueCode": "F"},
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-sex-extension", "valueCode": "248152002"},
				{
					"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-age-extension",
					"valueQuantity": map[string]any{
						"value":  37,
						"unit":   "yr",
						"system": "http://unitsofmeasure.org",
						"code":   "a",
					},
				},
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/udsplus-agriculture-worker-status", "valueCode": "migratory"},
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-housing-status-extension", "valueCode": "permanent-supportive-housing"},
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-veteran-status-extension", "valueBoolean": false},
			},
			"active":  true,
			"gender":  "female",
			"address": []map[string]any{{"postalCode": "03600"}},
		},
		"diagnosis": {
			"resourceType": "Condition",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-diagnosis"},
			},
			"extension": []map[string]any{
				{"url": "http://hl7.org/fhir/StructureDefinition/condition-assertedDate", "valueDateTime": "2007"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active", "display": "Active"}},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed", "display": "Confirmed"}},
			},
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item", "display": "Problem List Item"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/icd-10-cm", "code": "B18.2", "display": "Chronic viral hepatitis C"}},
			},
			"subject":       map[string]any{"reference": "Patient/de-identified-example"},
			"onsetDateTime": "2007",
			"recordedDate":  "2007",
		},
		"encounter": {
			"resourceType": "Encounter",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-encounter"},
			},
			"extension": []map[string]any{
				{
					"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-age-extension",
					"valueQuantity": map[string]any{
						"value":  36,
						"unit":   "yr",
						"system": "http://unitsofmeasure.org",
						"code":   "a",
					},
				},
			},
			"status": "finished",
			"class":  map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB", "display": "ambulatory"},
			"type": []map[string]any{
				{"coding": []map[string]any{{"system": "http://www.ama-assn.org/go/cpt", "code": "99202"}}},
			},
			"subject": map[string]any{"reference": "Patient/de-identified-example"},
			"period":  map[string]any{"start": "2022", "end": "2022"},
			"hospitalization": map[string]any{
				"dischargeDisposition": map[string]any{
					"coding": []map[string]any{{"system": "http://www.nubc.org/patient-discharge", "code": "01", "display": "Discharged to Home"}},
				},
			},
			"location": []map[string]any{
				{"location": map[string]any{"reference": "Location/hospital", "display": "Holy Family Hospital"}},
			},
		},
		"adverse_event": {
			"resourceType": "AdverseEvent",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-adverseevent"},
			},
			"actuality": "actual",
			"category": []map[string]any{
				{
					"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/adverse-event-category", "code": "medication-mishap", "display": "Medication Mishap"}},
					"text":   "Medication Mishap - Wrong Dose",
				},
			},
			"event": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "140004", "display": "Chronic Pharyngitis"}},
				"text":   "Chronic Pharyngitis",
			},
			"subject":      map[string]any{"reference": "Patient/de-identified-example"},
			"date":         "2015",
			"detected":     "2016",
			"recordedDate": "2017",
		},
		"allergy_intolerance": {
			"resourceType": "AllergyIntolerance",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-allergyintolerance"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"}},
			},
			"category":    []string{"medication"},
			"criticality": "high",
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "387406002", "display": "Sulfonamide (substance)"}},
				"text":   "sulfonamide antibacterial",
			},
			"patient":       map[string]any{"reference": "Patient/de-identified-example"},
			"onsetDateTime": "2015",
			"recordedDate":  "2017",
			"reaction": []map[string]any{
				{
					"manifestation": []map[string]any{
						{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "271807003", "display": "skin rash"}}, "text": "skin rash"},
					},
					"severity": "mild",
				},
			},
		},
		"coverage": {
			"resourceType": "Coverage",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-coverage"},
			},
			"extension": []map[string]any{
				{
					"url":           "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-capitated-member-months-extension",
					"valueQuantity": map[string]any{"value": 12, "unit": "mo", "system": "http://unitsofmeasure.org", "code": "mo"},
				},
				{
					"url":           "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-feeforservice-member-months-extension",
					"valueQuantity": map[string]any{"value": 12, "unit": "mo", "system": "http://unitsofmeasure.org", "code": "mo"},
				},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{{"system": "http://fhir.org/guides/hrsa/uds-plus/CodeSystem/uds-plus-insurance-codes", "code": "private-insurance", "display": "Private Insurance"}},
			},
			"beneficiary": map[string]any{"reference": "Patient/de-identified-example"},
			"period":      map[string]any{"start": "2019", "end": "2023"},
			"payor":       []map[string]any{{"reference": "Organization/acme-payer"}},
		},
		"immunization": {
			"resourceType": "Immunization",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-immunization"},
			},
			"status": "completed",
			"vaccineCode": map[string]any{
				"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/cvx", "code": "197", "display": "influenza, high-dose, quadrivalent"}},
			},
			"patient":            map[string]any{"reference": "Patient/de-identified-example"},
			"occurrenceDateTime": "2023",
			"recorded":           "2023",
			"primarySource":      true,
		},
		"medication_request": {
			"resourceType": "MedicationRequest",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-medicationrequest"},
			},
			"status": "active",
			"intent": "order",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "476872", "display": "Nizatidine 15 MG/ML Oral Solution"}},
			},
			"subject":    map[string]any{"reference": "Patient/de-identified-example"},
			"encounter":  map[string]any{"reference": "Encounter/de-identified-example"},
			"authoredOn": "2008",
			"requester":  map[string]any{"reference": "Practitioner/example"},
			"dosageInstruction": []map[string]any{
				{
					"text": "10 mL bid",
					"doseAndRate": []map[string]any{
						{"doseQuantity": map[string]any{"value": 10, "unit": "ml", "system": "http://unitsofmeasure.org", "code": "mL"}},
					},
				},
			},
		},
		"medication_statement": {
			"resourceType": "MedicationStatement",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-medicationstatement"},
			},
			"status": "active",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "476872", "display": "Nizatidine 15 MG/ML Oral Solution"}},
			},
			"subject":           map[string]any{"reference": "Patient/de-identified-example"},
			"effectiveDateTime": "2008",
			"dateAsserted":      "2008",
		},
		"procedure": {
			"resourceType": "Procedure",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-procedure"},
			},
			"extension": []map[string]any{
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-recordedDate-extension", "valueDateTime": "2005"},
			},
			"status": "completed",
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "48387007", "display": "Tracheotomy"}},
			},
			"subject":           map[string]any{"reference": "Patient/de-identified-example"},
			"encounter":         map[string]any{"reference": "Encounter/de-identified-example"},
			"performedDateTime": "2005",
			"performer":         []map[string]any{{"actor": map[string]any{"reference": "Practitioner/example"}}},
			"bodySite": []map[string]any{
				{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "44567001", "display": "Tracheal structure"}}},
			},
		},
		"related_person": {
			"resourceType": "RelatedPerson",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-relatedperson"},
			},
			"patient": map[string]any{"reference": "Patient/de-identified-example"},
			"relationship": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "FAMMEMB", "display": "family member"}}},
			},
		},
		"service_request": {
			"resourceType": "ServiceRequest",
			"id":           "de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-servicerequest"},
			},
			"status":       "completed",
			"intent":       "order",
			"doNotPerform": false,
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "76164006", "display": "Biopsy of colon (procedure)"}},
			},
			"subject":    map[string]any{"reference": "Patient/de-identified-example"},
			"encounter":  map[string]any{"reference": "Encounter/de-identified-example"},
			"authoredOn": "2017",
			"requester":  map[string]any{"reference": "Practitioner/example"},
			"bodySite": []map[string]any{
				{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "485005", "display": "Transverse colon structure"}}},
			},
		},
		"location": {
			"resourceType": "Location",
			"id":           "hospital",
			"meta": map[string]any{
				"profile": []string{
					"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location",
					"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-location",
				},
			},
			"status":  "active",
			"name":    "Holy Family Hospital",
			"telecom": []map[string]any{{"system": "phone", "value": "9786870156"}},
			"address": map[string]any{
				"line":       []string{"70 EAST STREET"},
				"city":       "METHUEN",
				"state":      "MA",
				"postalCode": "01844",
				"country":    "US",
			},
			"managingOrganization": map[string]any{"reference": "Organization/holy-healthcare", "display": "Holy Healthcare"},
		},
		"clinical_result": {
			"resourceType": "Observation",
			"id":           "clinical-result-de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-clinical-result-observation"},
			},
			"extension": []map[string]any{
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-deidentified-instant-extension", "valueDateTime": "2005"},
			},
			"status": "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "imaging", "display": "Imaging"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://loinc.org", "code": "80940-0", "display": "DXA Femur-L Z-score BMD"}},
			},
			"subject":         map[string]any{"reference": "Patient/de-identified-example"},
			"encounter":       map[string]any{"reference": "Encounter/de-identified-example"},
			"effectivePeriod": map[string]any{"end": "2005"},
			"performer":       []map[string]any{{"reference": "Practitioner/example"}},
			"valueQuantity":   map[string]any{"value": 0.05, "unit": "Z-Score", "system": "http://unitsofmeasure.org", "code": "{Z-Score}"},
		},
		"observation": {
			"resourceType": "Observation",
			"id":           "generic-observation-de-identified-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-observation"},
			},
			"extension": []map[string]any{
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-deidentified-instant-extension", "valueDateTime": "2005"},
			},
			"status": "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history", "display": "Social History"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "160695008", "display": "Transport too expensive"}},
			},
			"subject":           map[string]any{"reference": "Patient/de-identified-example"},
			"effectiveDateTime": "2021",
			"valueBoolean":      true,
		},
		"income": {
			"resourceType": "Observation",
			"id":           "de-identified-income-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-income-observation"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://loinc.org", "code": "63058-2"}},
			},
			"subject":           map[string]any{"reference": "Patient/de-identified-example"},
			"effectiveDateTime": "2016",
			"valueRange": map[string]any{
				"low":  map[string]any{"value": 101},
				"high": map[string]any{"value": 150},
			},
		},
		"lab": {
			"resourceType": "Observation",
			"id":           "de-identified-lab-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-lab-observation"},
			},
			"extension": []map[string]any{
				{"url": "http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-deidentified-instant-extension", "valueDateTime": "2005"},
			},
			"status": "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{{"system": "http://loinc.org", "code": "718-7", "display": "Hemoglobin [Mass/volume] in Blood"}},
			},
			"subject":           map[string]any{"reference": "Patient/de-identified-example"},
			"encounter":         map[string]any{"reference": "Encounter/de-identified-example"},
			"effectiveDateTime": "2005",
			"performer":         []map[string]any{{"reference": "Practitioner/example"}},
			"valueQuantity":     map[string]any{"value": 17, "unit": "g/dL", "system": "http://unitsofmeasure.org", "code": "g/dL"},
			"bodySite": map[string]any{
				"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "368208006", "display": "Left upper arm structure"}},
			},
		},
		"reporting_parameters": {
			"resourceType": "Parameters",
			"id":           "reporting-parameters-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-patient-reporting-parameters"},
			},
			"parameter": []map[string]any{
				{"name": "patientReference", "valueReference": map[string]any{"reference": "Patient/de-identified-example"}},
				{"name": "combinedFundingStreams", "valueString": "CHC,MHC"},
				{
					"name": "reportNames",
					"part": []map[string]any{
						{"name": "patientsByZip", "valueBoolean": true},
						{"name": "table3A", "valueBoolean": true},
						{"name": "table3B", "valueBoolean": true},
						{"name": "table4", "valueBoolean": true},
						{"name": "table6A", "valueBoolean": true},
						{"name": "table6B-Line1-6-Age-Of-Prenatal-Care-Patients", "valueBoolean": false},
						{"name": "table6B-Line7-9-Early-Entry-Into-Prenatal-Care", "valueBoolean": true},
						{"name": "table6B-Line10-Childhood-Immunization-Status-CMS117", "valueBoolean": true},
						{"name": "table6B-Line11-Cervical-Cancer-Screening-CMS124", "valueBoolean": true},
						{"name": "table6B-Line11a-Breast-Cancer-Screening-CMS125", "valueBoolean": true},
						{"name": "table6B-Line12-Weight-Assessment-And-Counselling-CMS155", "valueBoolean": true},
						{"name": "table6B-Line13-Preventive-Care-And-Screening-BMI-CMS69", "valueBoolean": true},
						{"name": "table6B-Line14a-Preventive-Care-And-Screening-Tobacco-Use-CMS138", "valueBoolean": true},
						{"name": "table6B-Line17a-Statin-Therapy-CMS347", "valueBoolean": true},
						{"name": "table6B-Line18-Ischmic-Vascular-Disease-CMS164", "valueBoolean": true},
						{"name": "table6B-Line19-Colorectal-Cancer-Screening-CMS130", "valueBoolean": true},
						{"name": "table6B-Line20-HIV-Linkage-To-Care", "valueBoolean": true},
						{"name": "table6B-Line20a-HIV-Screening-CMS349", "valueBoolean": true},
						{"name": "table6B-Line21-Preventive-Care-And-Screening-For-Depression-CMS2", "valueBoolean": true},
						{"name": "table6B-Line21a-Depression-Remission-At-Twelve-Months-CMS159", "valueBoolean": true},
						{"name": "table6B-Line22-Dental-Sealants-For-Children-CMS277", "valueBoolean": true},
						{"name": "table7-Line0-HIV-Positive-Pregnant-Patients", "valueBoolean": true},
						{"name": "table7-Line2-Deliveries-Performed-By-Health-Center", "valueBoolean": true},
						{"name": "table7-Line1a-d-Prenatal-Care-Patient-Deliveries", "valueBoolean": true},
						{"name": "table7-Line2a-c-Controlling-High-Blood-Pressure-CMS165", "valueBoolean": true},
						{"name": "table7-Line3a-f-HbA1c-Poor-Control-CMS122", "valueBoolean": true},
					},
				},
			},
		},
		"data_urls": {
			"resourceType": "Parameters",
			"id":           "de-identify-data-operation-urls-example",
			"meta": map[string]any{
				"profile": []string{"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-deidentify-operation-data-urls-parameter"},
			},
			"parameter": []map[string]any{
				{"name": "format", "valueCode": "fhir+ndjson"},
				{
					"name": "udsData",
					"part": []map[string]any{
						{"name": "resourceType", "valueCode": "Patient"},
						{"name": "resourceUrl", "valueUrl": baseURL + "/$uds-plus-ndjson/patient"},
					},
				},
			},
		},
	}
}

// handleUDSPlusManifest serves GET /fhir/r4/{tenant}/$uds-plus-manifest for HRSA UDS+ v2.0.0 conformance.
func (s *Server) handleUDSPlusManifest(w http.ResponseWriter, r *http.Request) {
	tenant := firstNonEmptyStr(strings.TrimSpace(r.PathValue("tenant")), "demo")
	baseURL := requestBaseOrigin(r) + "/fhir/r4/" + tenant
	manifest := buildUDSPlusManifestMap(baseURL)
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(manifest)
	}
}

// handleUDSPlusNDJSON serves GET /fhir/r4/{tenant}/$uds-plus-ndjson/{stream} for HRSA UDS+ v2.0.0 conformance.
func (s *Server) handleUDSPlusNDJSON(w http.ResponseWriter, r *http.Request) {
	tenant := firstNonEmptyStr(strings.TrimSpace(r.PathValue("tenant")), "demo")
	baseURL := requestBaseOrigin(r) + "/fhir/r4/" + tenant
	stream := strings.TrimSpace(r.PathValue("stream"))
	bySlug := buildUDSPlusResourcesBySlug(baseURL)

	var rows []map[string]any
	switch stream {
	case "condition":
		rows = []map[string]any{bySlug["diagnosis"]}
	case "observation":
		rows = []map[string]any{
			bySlug["clinical_result"],
			bySlug["observation"],
			bySlug["income"],
			bySlug["lab"],
		}
	default:
		if res, ok := bySlug[stream]; ok {
			rows = []map[string]any{res}
		} else {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", "unknown UDS+ stream: "+stream)
			return
		}
	}

	var buf bytes.Buffer
	for i, row := range rows {
		if i > 0 {
			buf.WriteByte('\n')
		}
		b, _ := json.Marshal(row)
		buf.Write(b)
	}
	w.Header().Set("Content-Type", "application/fhir+ndjson")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

// handleUDSPlusSingleResource serves GET /fhir/r4/{tenant}/$uds-plus-resource/{slug}
// returning a single JSON resource for HRSA UDS+ Individual Resource Tests.
func (s *Server) handleUDSPlusSingleResource(w http.ResponseWriter, r *http.Request) {
	tenant := firstNonEmptyStr(strings.TrimSpace(r.PathValue("tenant")), "demo")
	baseURL := requestBaseOrigin(r) + "/fhir/r4/" + tenant
	slug := strings.TrimSpace(r.PathValue("slug"))
	bySlug := buildUDSPlusResourcesBySlug(baseURL)
	res, ok := bySlug[slug]
	if !ok {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "unknown UDS+ resource slug: "+slug)
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(res)
	}
}
