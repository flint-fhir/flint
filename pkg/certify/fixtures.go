package certify

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

func defaultCertifyCohortBundle() []byte {
	return []byte(`{
		"resourceType": "Bundle",
		"type": "transaction",
		"entry": [
			{
				"fullUrl": "Organization/cert-org-1",
				"resource": {
					"resourceType": "Organization",
					"id": "cert-org-1",
					"active": true,
					"name": "Certify Medical Center",
					"identifier": [{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1122334499"}],
					"address": [{"city": "Boston", "state": "MA", "postalCode": "02115"}]
				},
				"request": {"method": "PUT", "url": "Organization/cert-org-1"}
			},
			{
				"fullUrl": "Location/cert-loc-1",
				"resource": {
					"resourceType": "Location",
					"id": "cert-loc-1",
					"status": "active",
					"name": "Certify Cardiology Clinic",
					"mode": "instance",
					"address": {"city": "Boston", "state": "MA", "postalCode": "02115"},
					"managingOrganization": {"reference": "Organization/cert-org-1"}
				},
				"request": {"method": "PUT", "url": "Location/cert-loc-1"}
			},
			{
				"fullUrl": "Practitioner/cert-prac-1",
				"resource": {
					"resourceType": "Practitioner",
					"id": "cert-prac-1",
					"active": true,
					"name": [{"family": "CertifyDoc", "given": ["Sarah"]}],
					"identifier": [{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1234567899"}]
				},
				"request": {"method": "PUT", "url": "Practitioner/cert-prac-1"}
			},
			{
				"fullUrl": "Patient/cert-pat-1",
				"resource": {
					"resourceType": "Patient",
					"id": "cert-pat-1",
					"active": true,
					"gender": "female",
					"birthDate": "1985-04-12",
					"name": [{"use": "official", "family": "Certify", "given": ["Alice"]}],
					"identifier": [{"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}]}, "system": "http://hospital.example.org/mrn", "value": "CERT-MRN-1"}],
					"managingOrganization": {"reference": "Organization/cert-org-1"},
					"generalPractitioner": [{"reference": "Practitioner/cert-prac-1"}]
				},
				"request": {"method": "PUT", "url": "Patient/cert-pat-1"}
			},
			{
				"fullUrl": "Encounter/cert-enc-1",
				"resource": {
					"resourceType": "Encounter",
					"id": "cert-enc-1",
					"status": "finished",
					"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB"},
					"subject": {"reference": "Patient/cert-pat-1"},
					"location": [{"location": {"reference": "Location/cert-loc-1"}}],
					"period": {"start": "2026-01-15T09:00:00Z", "end": "2026-01-15T10:00:00Z"}
				},
				"request": {"method": "PUT", "url": "Encounter/cert-enc-1"}
			},
			{
				"fullUrl": "Condition/cert-cond-1",
				"resource": {
					"resourceType": "Condition",
					"id": "cert-cond-1",
					"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
					"verificationStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}]},
					"code": {
						"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}],
						"text": "Hypertension"
					},
					"subject": {"reference": "Patient/cert-pat-1"}
				},
				"request": {"method": "PUT", "url": "Condition/cert-cond-1"}
			},
			{
				"fullUrl": "Observation/cert-obs-1",
				"resource": {
					"resourceType": "Observation",
					"id": "cert-obs-1",
					"status": "final",
					"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
					"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"encounter": {"reference": "Encounter/cert-enc-1"},
					"effectiveDateTime": "2026-01-15T09:15:00Z",
					"valueQuantity": {"value": 72.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
				},
				"request": {"method": "PUT", "url": "Observation/cert-obs-1"}
			},
			{
				"fullUrl": "Observation/cert-obs-avg-bp",
				"resource": {
					"resourceType": "Observation",
					"id": "cert-obs-avg-bp",
					"status": "final",
					"code": {"coding": [{"system": "http://loinc.org", "code": "96607-7"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"effectiveDateTime": "2026-01-15T09:17:00Z",
					"component": [
						{
							"code": {"coding": [{"system": "http://loinc.org", "code": "96608-5"}]},
							"valueQuantity": {"value": 128.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
						},
						{
							"code": {"coding": [{"system": "http://loinc.org", "code": "96609-3"}]},
							"valueQuantity": {"value": 80.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
						}
					]
				},
				"request": {"method": "PUT", "url": "Observation/cert-obs-avg-bp"}
			},
			{
				"fullUrl": "Observation/cert-obs-care-pref",
				"resource": {
					"resourceType": "Observation",
					"id": "cert-obs-care-pref",
					"status": "final",
					"code": {"coding": [{"system": "http://loinc.org", "code": "95541-9"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"effectiveDateTime": "2026-01-15T09:18:00Z",
					"valueString": "Prefers digital care summaries"
				},
				"request": {"method": "PUT", "url": "Observation/cert-obs-care-pref"}
			},
			{
				"fullUrl": "MedicationRequest/cert-medreq-1",
				"resource": {
					"resourceType": "MedicationRequest",
					"id": "cert-medreq-1",
					"status": "active",
					"intent": "order",
					"subject": {"reference": "Patient/cert-pat-1"},
					"authoredOn": "2026-01-15T09:30:00Z",
					"medicationCodeableConcept": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "314076"}]}
				},
				"request": {"method": "PUT", "url": "MedicationRequest/cert-medreq-1"}
			},
			{
				"fullUrl": "AllergyIntolerance/cert-allergy-1",
				"resource": {
					"resourceType": "AllergyIntolerance",
					"id": "cert-allergy-1",
					"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}]},
					"verificationStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"}]},
					"criticality": "high",
					"code": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980"}]},
					"patient": {"reference": "Patient/cert-pat-1"}
				},
				"request": {"method": "PUT", "url": "AllergyIntolerance/cert-allergy-1"}
			},
			{
				"fullUrl": "Procedure/cert-proc-1",
				"resource": {
					"resourceType": "Procedure",
					"id": "cert-proc-1",
					"status": "completed",
					"code": {"coding": [{"system": "http://snomed.info/sct", "code": "29303009"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"performedDateTime": "2026-01-15T09:20:00Z"
				},
				"request": {"method": "PUT", "url": "Procedure/cert-proc-1"}
			},
			{
				"fullUrl": "Specimen/cert-spec-1",
				"resource": {
					"resourceType": "Specimen",
					"id": "cert-spec-1",
					"status": "available",
					"type": {"coding": [{"system": "http://snomed.info/sct", "code": "119297000"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"receivedTime": "2026-01-15T09:22:00Z",
					"collection": {
						"collector": {"reference": "Practitioner/cert-prac-1"},
						"collectedDateTime": "2026-01-15T09:20:00Z"
					}
				},
				"request": {"method": "PUT", "url": "Specimen/cert-spec-1"}
			},
			{
				"fullUrl": "DiagnosticReport/cert-dr-1",
				"resource": {
					"resourceType": "DiagnosticReport",
					"id": "cert-dr-1",
					"status": "final",
					"code": {"coding": [{"system": "http://loinc.org", "code": "24323-8"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"effectiveDateTime": "2026-01-15T09:25:00Z",
					"issued": "2026-01-15T09:45:00Z",
					"specimen": [{"reference": "Specimen/cert-spec-1"}],
					"result": [{"reference": "Observation/cert-obs-1"}]
				},
				"request": {"method": "PUT", "url": "DiagnosticReport/cert-dr-1"}
			},
			{
				"fullUrl": "Immunization/cert-imm-1",
				"resource": {
					"resourceType": "Immunization",
					"id": "cert-imm-1",
					"status": "completed",
					"vaccineCode": {"coding": [{"system": "http://hl7.org/fhir/sid/cvx", "code": "207"}]},
					"patient": {"reference": "Patient/cert-pat-1"},
					"occurrenceDateTime": "2026-01-15T09:50:00Z"
				},
				"request": {"method": "PUT", "url": "Immunization/cert-imm-1"}
			},
			{
				"fullUrl": "PractitionerRole/cert-pracrole-1",
				"resource": {
					"resourceType": "PractitionerRole",
					"id": "cert-pracrole-1",
					"active": true,
					"practitioner": {"reference": "Practitioner/cert-prac-1"},
					"organization": {"reference": "Organization/cert-org-1"},
					"location": [{"reference": "Location/cert-loc-1"}],
					"specialty": [{"coding": [{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X"}]}]
				},
				"request": {"method": "PUT", "url": "PractitionerRole/cert-pracrole-1"}
			},
			{
				"fullUrl": "Medication/cert-med-1",
				"resource": {
					"resourceType": "Medication",
					"id": "cert-med-1",
					"status": "active",
					"code": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "314076"}]}
				},
				"request": {"method": "PUT", "url": "Medication/cert-med-1"}
			},
			{
				"fullUrl": "RelatedPerson/cert-rel-1",
				"resource": {
					"resourceType": "RelatedPerson",
					"id": "cert-rel-1",
					"active": true,
					"patient": {"reference": "Patient/cert-pat-1"},
					"name": [{"family": "Certify", "given": ["David"]}],
					"gender": "male",
					"relationship": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v3-RoleCode", "code": "SPS"}]}]
				},
				"request": {"method": "PUT", "url": "RelatedPerson/cert-rel-1"}
			},
			{
				"fullUrl": "DocumentReference/cert-doc-1",
				"resource": {
					"resourceType": "DocumentReference",
					"id": "cert-doc-1",
					"status": "current",
					"type": {"coding": [{"system": "http://loinc.org", "code": "34117-2"}]},
					"category": [{"coding": [{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-documentreference-category", "code": "clinical-note"}]}],
					"subject": {"reference": "Patient/cert-pat-1"},
					"date": "2026-01-15T10:00:00Z",
					"author": [{"reference": "Practitioner/cert-prac-1"}],
					"custodian": {"reference": "Organization/cert-org-1"},
					"content": [
						{
							"attachment": {
								"contentType": "text/plain",
								"url": "https://flint.example.org/notes/cert-doc-1.txt"
							}
						}
					]
				},
				"request": {"method": "PUT", "url": "DocumentReference/cert-doc-1"}
			},
			{
				"fullUrl": "Provenance/cert-prov-1",
				"resource": {
					"resourceType": "Provenance",
					"id": "cert-prov-1",
					"target": [
						{"reference": "Patient/cert-pat-1"},
						{"reference": "DocumentReference/cert-doc-1"}
					],
					"recorded": "2026-01-15T10:05:00Z",
					"agent": [
						{
							"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/provenance-participant-type", "code": "author"}]},
							"who": {"reference": "Practitioner/cert-prac-1"}
						}
					]
				},
				"request": {"method": "PUT", "url": "Provenance/cert-prov-1"}
			},
			{
				"fullUrl": "CarePlan/cert-cp-1",
				"resource": {
					"resourceType": "CarePlan",
					"id": "cert-cp-1",
					"status": "active",
					"intent": "plan",
					"category": [{"coding": [{"system": "http://hl7.org/fhir/us/core/CodeSystem/careplan-category", "code": "assess-plan"}]}],
					"subject": {"reference": "Patient/cert-pat-1"}
				},
				"request": {"method": "PUT", "url": "CarePlan/cert-cp-1"}
			},
			{
				"fullUrl": "CareTeam/cert-ct-1",
				"resource": {
					"resourceType": "CareTeam",
					"id": "cert-ct-1",
					"status": "active",
					"subject": {"reference": "Patient/cert-pat-1"},
					"participant": [
						{
							"role": [{"coding": [{"system": "http://snomed.info/sct", "code": "17561000"}]}],
							"member": {"reference": "Practitioner/cert-prac-1"}
						}
					]
				},
				"request": {"method": "PUT", "url": "CareTeam/cert-ct-1"}
			},
			{
				"fullUrl": "Goal/cert-goal-1",
				"resource": {
					"resourceType": "Goal",
					"id": "cert-goal-1",
					"lifecycleStatus": "active",
					"description": {"text": "Maintain blood pressure below 130/80 mmHg"},
					"subject": {"reference": "Patient/cert-pat-1"}
				},
				"request": {"method": "PUT", "url": "Goal/cert-goal-1"}
			},
			{
				"fullUrl": "ServiceRequest/cert-sr-1",
				"resource": {
					"resourceType": "ServiceRequest",
					"id": "cert-sr-1",
					"status": "active",
					"intent": "order",
					"category": [{"coding": [{"system": "http://snomed.info/sct", "code": "108252007"}]}],
					"code": {"coding": [{"system": "http://snomed.info/sct", "code": "108252007"}]},
					"subject": {"reference": "Patient/cert-pat-1"},
					"authoredOn": "2026-01-15T09:10:00Z",
					"requester": {"reference": "Practitioner/cert-prac-1"}
				},
				"request": {"method": "PUT", "url": "ServiceRequest/cert-sr-1"}
			},
			{
				"fullUrl": "Coverage/cert-cov-1",
				"resource": {
					"resourceType": "Coverage",
					"id": "cert-cov-1",
					"status": "active",
					"subscriberId": "SUB-CERT-1",
					"identifier": [{"system": "http://hospital.example.org/coverage", "value": "SUB-CERT-1"}],
					"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "HIP"}]},
					"beneficiary": {"reference": "Patient/cert-pat-1"},
					"payor": [{"reference": "Organization/cert-org-1"}]
				},
				"request": {"method": "PUT", "url": "Coverage/cert-cov-1"}
			},
			{
				"fullUrl": "QuestionnaireResponse/cert-qr-1",
				"resource": {
					"resourceType": "QuestionnaireResponse",
					"id": "cert-qr-1",
					"status": "completed",
					"subject": {"reference": "Patient/cert-pat-1"},
					"authored": "2026-01-15T09:12:00Z"
				},
				"request": {"method": "PUT", "url": "QuestionnaireResponse/cert-qr-1"}
			},
			{
				"fullUrl": "MedicationDispense/cert-meddisp-1",
				"resource": {
					"resourceType": "MedicationDispense",
					"id": "cert-meddisp-1",
					"status": "completed",
					"subject": {"reference": "Patient/cert-pat-1"},
					"medicationReference": {"reference": "Medication/cert-med-1"}
				},
				"request": {"method": "PUT", "url": "MedicationDispense/cert-meddisp-1"}
			},
			{
				"fullUrl": "Device/cert-dev-1",
				"resource": {
					"resourceType": "Device",
					"id": "cert-dev-1",
					"status": "active",
					"type": {"coding": [{"system": "http://snomed.info/sct", "code": "14106009"}]},
					"patient": {"reference": "Patient/cert-pat-1"}
				},
				"request": {"method": "PUT", "url": "Device/cert-dev-1"}
			},
			{
				"fullUrl": "Task/cert-task-1",
				"resource": {
					"resourceType": "Task",
					"id": "cert-task-1",
					"status": "in-progress",
					"intent": "order",
					"for": {"reference": "Patient/cert-pat-1"},
					"requester": {"reference": "Practitioner/cert-prac-1"}
				},
				"request": {"method": "PUT", "url": "Task/cert-task-1"}
			}
		]
	}`)
}

func signES384ClientAssertion(clientID, tokenEndpoint, jti string) (string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return "", err
	}
	pubBytes, err := priv.PublicKey.Bytes()
	if err != nil || len(pubBytes) != 97 {
		return "", fmt.Errorf("encode P-384 public key: %w", err)
	}
	header := map[string]any{
		"alg": "ES384",
		"typ": "JWT",
		"kid": "bulk-es384-1",
		"jwk": map[string]any{
			"kty": "EC",
			"crv": "P-384",
			"kid": "bulk-es384-1",
			"use": "sig",
			"alg": "ES384",
			"x":   base64.RawURLEncoding.EncodeToString(pubBytes[1:49]),
			"y":   base64.RawURLEncoding.EncodeToString(pubBytes[49:97]),
		},
	}
	now := time.Now().Unix()
	payload := map[string]any{
		"iss": clientID,
		"sub": clientID,
		"aud": tokenEndpoint,
		"jti": jti,
		"iat": now,
		"exp": now + 180,
	}
	hb, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	pb, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signedData := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	h384 := sha512.Sum384([]byte(signedData))
	r, s, err := ecdsa.Sign(rand.Reader, priv, h384[:])
	if err != nil {
		return "", err
	}
	rawSig := make([]byte, 96)
	r.FillBytes(rawSig[:48])
	s.FillBytes(rawSig[48:])
	return signedData + "." + base64.RawURLEncoding.EncodeToString(rawSig), nil
}
