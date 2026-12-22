package certify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite5ClinicalOps(suite5 string) {
	t0 := time.Now()
	var b []byte
	resp, _, err := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/$validate", "application/fhir+json",
		[]byte(`{"resourceType":"MedicationRequest","status":"active","intent":"order","subject":{"reference":"Patient/cert-pat-1"}}`), nil)
	if err == nil && resp.StatusCode != http.StatusBadRequest {
		err = fmt.Errorf("expected 400 Bad Request when MedicationRequest omits medication[x], got %d", resp.StatusCode)
	}
	if err == nil {
		respProfFail, _, errPF := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate?profile=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "application/fhir+json",
			[]byte(`{"resourceType":"Patient","id":"incomplete-pat","active":true}`), nil)
		respInstOK, _, errInstOK := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$validate?profile=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "", nil, nil)
		respConv, bConv, errConv := r.doReq(http.MethodPost, r.basePath+"/$convert", "application/fhir+json",
			[]byte(`{"resourceType":"Patient","id":"conv-pat-1","active":true,"gender":"female"}`), nil)
		if errPF != nil || respProfFail.StatusCode != http.StatusBadRequest {
			err = fmt.Errorf("expected 400 Bad Request when Patient violates us-core-patient profile, got %d", respProfFail.StatusCode)
		} else if errInstOK != nil || respInstOK.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on instance GET /Patient/cert-pat-1/$validate against us-core-patient, got %d", respInstOK.StatusCode)
		} else if errConv != nil || respConv.StatusCode != http.StatusOK || !strings.Contains(string(bConv), `"conv-pat-1"`) {
			err = fmt.Errorf("expected 200 OK from POST /$convert, got %d: %s", respConv.StatusCode, string(bConv))
		}
	}
	r.record("VAL-01", suite5, "StructureDefinition, US Core Profile, Instance Validation ($validate) & $convert", t0, err, "Verified choice-type medication[x], US Core profile enforcement, instance $validate, and $convert")

	t0 = time.Now()
	{
		err = nil
		// 1. ValueSet/$expand with filter
		respExp, bExp, errExp := r.doReq(http.MethodGet, r.basePath+"/ValueSet/$expand?url=http://hl7.org/fhir/ValueSet/observation-vitalsignresult&filter=Heart", "", nil, nil)
		// 2. ValueSet/$validate-code
		respVC, bVC, errVC := r.doReq(http.MethodGet, r.basePath+"/ValueSet/$validate-code?url=http://hl7.org/fhir/ValueSet/administrative-gender&code=female", "", nil, nil)
		// 3. CodeSystem/$lookup
		respLkp, bLkp, errLkp := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$lookup?system=http://loinc.org&code=8867-4", "", nil, nil)
		// 4. CodeSystem/$validate-code
		respCSVC, bCSVC, errCSVC := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$validate-code?url=http://snomed.info/sct&code=38341003", "", nil, nil)
		// 5. CodeSystem/$subsumes (38341003 Hypertensive disorder subsumes 59621000 Essential hypertension)
		respSubsumes, bSubsumes, errSubsumes := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$subsumes?system=http://snomed.info/sct&codeA=38341003&codeB=59621000", "", nil, nil)
		// 6. CodeSystem/$find-matches (property parent=38341003 -> 59621000)
		respFM, bFM, errFM := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$find-matches?system=http://snomed.info/sct&property=parent|38341003", "", nil, nil)

		if errExp != nil || respExp.StatusCode != http.StatusOK || !strings.Contains(string(bExp), `"8867-4"`) {
			err = fmt.Errorf("expected 200 OK with 8867-4 from ValueSet/$expand, got %s", string(bExp))
		} else if errVC != nil || respVC.StatusCode != http.StatusOK || !strings.Contains(string(bVC), `"valueBoolean":true`) {
			err = fmt.Errorf("expected valueBoolean:true from ValueSet/$validate-code, got %s", string(bVC))
		} else if errLkp != nil || respLkp.StatusCode != http.StatusOK || !strings.Contains(string(bLkp), `"Heart rate"`) {
			err = fmt.Errorf("expected Heart rate from CodeSystem/$lookup, got %s", string(bLkp))
		} else if errCSVC != nil || respCSVC.StatusCode != http.StatusOK || !strings.Contains(string(bCSVC), `"valueBoolean":true`) {
			err = fmt.Errorf("expected valueBoolean:true from CodeSystem/$validate-code, got %s", string(bCSVC))
		} else if errSubsumes != nil || respSubsumes.StatusCode != http.StatusOK || !strings.Contains(string(bSubsumes), `"subsumes"`) {
			err = fmt.Errorf("expected outcome=subsumes from CodeSystem/$subsumes, got %s", string(bSubsumes))
		} else if errFM != nil || respFM.StatusCode != http.StatusOK || !strings.Contains(string(bFM), `"59621000"`) {
			err = fmt.Errorf("expected 59621000 from CodeSystem/$find-matches, got %s", string(bFM))
		}
	}
	r.record("TERM-01", suite5, "FHIR R4 Terminology Services (ValueSet/$expand, $validate-code, CodeSystem/$lookup, $validate-code, $subsumes & $find-matches)", t0, err, "Verified ValueSet/$expand, $validate-code, CodeSystem/$lookup, $validate-code, $subsumes & $find-matches")

	t0 = time.Now()
	{
		err = nil
		// 1. ConceptMap/$translate forward (SNOMED CT 38341003 -> ICD-10-CM I10)
		respTr, bTr, errTr := r.doReq(http.MethodGet, r.basePath+"/ConceptMap/$translate?system=http://snomed.info/sct&code=38341003", "", nil, nil)
		// 2. ConceptMap/$translate reverse (ICD-10-CM I10 -> SNOMED CT 38341003)
		respRevTr, bRevTr, errRevTr := r.doReq(http.MethodGet, r.basePath+"/ConceptMap/$translate?system=http://hl7.org/fhir/sid/icd-10-cm&code=I10&reverse=true", "", nil, nil)
		// 3. Composite search: code-value-quantity, component-code-value-quantity, code-value-string
		respCVQ, bCVQ, errCVQ := r.doReq(http.MethodGet, r.basePath+"/Observation?code-value-quantity=http://loinc.org|8867-4$gt70", "", nil, nil)
		respCCVQ, bCCVQ, errCCVQ := r.doReq(http.MethodGet, r.basePath+"/Observation?component-code-value-quantity=http://loinc.org|96608-5$le130", "", nil, nil)
		respCVS, bCVS, errCVS := r.doReq(http.MethodGet, r.basePath+"/Observation?code-value-string=http://loinc.org|95541-9$Prefers", "", nil, nil)

		if errTr != nil || respTr.StatusCode != http.StatusOK || !strings.Contains(string(bTr), `"I10"`) {
			err = fmt.Errorf("expected 200 OK with ICD-10-CM I10 from ConceptMap/$translate, got %s", string(bTr))
		} else if errRevTr != nil || respRevTr.StatusCode != http.StatusOK || !strings.Contains(string(bRevTr), `"38341003"`) {
			err = fmt.Errorf("expected 200 OK with SNOMED 38341003 from reverse ConceptMap/$translate, got %s", string(bRevTr))
		} else if errCVQ != nil || respCVQ.StatusCode != http.StatusOK || !strings.Contains(string(bCVQ), `"cert-obs-1"`) {
			err = fmt.Errorf("expected Observation?code-value-quantity=http://loinc.org|8867-4$gt70 to return cert-obs-1, got %s", string(bCVQ))
		} else if errCCVQ != nil || respCCVQ.StatusCode != http.StatusOK || !strings.Contains(string(bCCVQ), `"cert-obs-avg-bp"`) {
			err = fmt.Errorf("expected Observation?component-code-value-quantity=http://loinc.org|96608-5$le130 to return cert-obs-avg-bp, got %s", string(bCCVQ))
		} else if errCVS != nil || respCVS.StatusCode != http.StatusOK || !strings.Contains(string(bCVS), `"cert-obs-care-pref"`) {
			err = fmt.Errorf("expected Observation?code-value-string=http://loinc.org|95541-9$Prefers to return cert-obs-care-pref, got %s", string(bCVS))
		}
	}
	r.record("TERM-02", suite5, "ConceptMap/$translate & Composite Search (code-value-quantity, component-code-value-quantity, code-value-string)", t0, err, "Verified SNOMED<->ICD-10 ConceptMap/$translate & paired composite search")

	t0 = time.Now()
	{
		err = nil
		subBody := fmt.Sprintf(`{
			"resourceType": "Subscription",
			"status": "requested",
			"reason": "Monitor vital sign observations",
			"criteria": "Observation?code=8867-4",
			"channel": {
				"type": "rest-hook",
				"endpoint": "%s%s/$validate",
				"payload": "application/fhir+json"
			}
		}`, r.baseURL, r.basePath)
		respSub, bSub, errSub := r.doReq(http.MethodPost, r.basePath+"/Subscription", "application/fhir+json", []byte(subBody), nil)
		if errSub != nil || respSub.StatusCode != http.StatusCreated {
			err = fmt.Errorf("expected 201 Created on POST /Subscription, got %d: %s", respSub.StatusCode, string(bSub))
		} else {
			var subMap map[string]any
			_ = json.Unmarshal(bSub, &subMap)
			subID, _ := subMap["id"].(string)
			if subMap["status"] != "active" {
				err = fmt.Errorf("expected Subscription status to transition from requested to active, got %v", subMap["status"])
			}
			if subID != "" {
				respSubSt, bSubSt, errSubSt := r.doReq(http.MethodGet, r.basePath+"/Subscription/"+subID+"/$status", "", nil, nil)
				if errSubSt != nil || respSubSt.StatusCode != http.StatusOK || !strings.Contains(string(bSubSt), `"query-status"`) {
					err = fmt.Errorf("expected 200 OK with query-status from Subscription/$status, got %d: %s", respSubSt.StatusCode, string(bSubSt))
				}
				_, _, _ = r.doReq(http.MethodDelete, r.basePath+"/Subscription/"+subID, "", nil, nil)
			}
			// Verify SSRF webhook endpoint rejection (link-local / cloud metadata)
			ssrfBody := []byte(`{
				"resourceType": "Subscription",
				"status": "requested",
				"reason": "SSRF test",
				"criteria": "Observation?code=8867-4",
				"channel": {
					"type": "rest-hook",
					"endpoint": "http://169.254.169.254/latest/meta-data/",
					"payload": "application/fhir+json"
				}
			}`)
			respSSRF, _, errSSRF := r.doReq(http.MethodPost, r.basePath+"/Subscription", "application/fhir+json", ssrfBody, nil)
			if errSSRF != nil || respSSRF.StatusCode != http.StatusUnprocessableEntity {
				err = fmt.Errorf("expected 422 Unprocessable Entity when Subscription targets link-local/metadata SSRF endpoint, got %d", respSSRF.StatusCode)
			}
		}
	}
	r.record("SUB-01", suite5, "FHIR R4 Subscription (rest-hook) Lifecycle, Criteria Activation & SSRF Guard", t0, err, "Transitioned Subscription from requested -> active & blocked SSRF metadata webhook")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$evaluate-measure?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /Measure/cms165-bp-control/$evaluate-measure, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var mr map[string]any
		_ = json.Unmarshal(b, &mr)
		if mr["resourceType"] != "MeasureReport" || mr["status"] != "complete" || mr["type"] != "individual" {
			err = fmt.Errorf("expected complete individual MeasureReport, got %s", string(b))
		} else if groups, ok := mr["group"].([]any); !ok || len(groups) == 0 {
			err = fmt.Errorf("expected non-empty group in MeasureReport: %s", string(b))
		} else if gm, ok := groups[0].(map[string]any); ok {
			if ms, ok := gm["measureScore"].(map[string]any); !ok || ms["value"] != 1.0 {
				err = fmt.Errorf("expected CMS165 measureScore.value == 1.0 for controlled BP patient cert-pat-1, got %v", gm["measureScore"])
			}
		}
	}
	if err == nil {
		// Verify reportType=subject-list, Da Vinci DEQM Measure/$care-gaps, and Measure/$collect-data
		respSL, bSL, errSL := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$evaluate-measure?periodStart=2025-01-01&periodEnd=2027-01-01&reportType=subject-list", "", nil, nil)
		respCG, bCG, errCG := r.doReq(http.MethodGet, r.basePath+"/Measure/$care-gaps?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
		respCD, bCD, errCD := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$collect-data?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
		if errSL != nil || respSL.StatusCode != http.StatusOK || !strings.Contains(string(bSL), `"subject-list"`) || !strings.Contains(string(bSL), `"#numerator-list"`) {
			err = fmt.Errorf("expected subject-list MeasureReport with #numerator-list, got %d: %s", respSL.StatusCode, string(bSL))
		} else if errCG != nil || respCG.StatusCode != http.StatusOK || !strings.Contains(string(bCG), `"96315-7"`) || !strings.Contains(string(bCG), `"DetectedIssue"`) || !strings.Contains(string(bCG), `"closed-gap"`) {
			err = fmt.Errorf("expected Da Vinci DEQM $care-gaps document Bundle with 96315-7 Composition and closed-gap DetectedIssue, got %d: %s", respCG.StatusCode, string(bCG))
		} else if errCD != nil || respCD.StatusCode != http.StatusOK || !strings.Contains(string(bCD), `"data-collection"`) || !strings.Contains(string(bCD), `"cert-pat-1"`) {
			err = fmt.Errorf("expected Da Vinci DEQM $collect-data Parameters with data-collection MeasureReport and cert-pat-1, got %d: %s", respCD.StatusCode, string(bCD))
		}
	}
	r.record("CQM-01", suite5, "Clinical Quality Measures (Measure/$evaluate-measure, DEQM $care-gaps & $collect-data)", t0, err, "Evaluated CMS165 MeasureReport (score=1.0, subject-list), DEQM $care-gaps & $collect-data")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/cds-services", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /cds-services, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var disc map[string]any
		_ = json.Unmarshal(b, &disc)
		svcs, _ := disc["services"].([]any)
		if len(svcs) < 3 {
			err = fmt.Errorf("expected at least 3 CDS Hooks services, got %d", len(svcs))
		}
	}
	if err == nil {
		cdsReq := []byte(`{
			"hook": "order-select",
			"hookInstance": "cert-cds-inst-1",
			"context": {
				"userId": "Practitioner/cert-prac-1",
				"patientId": "cert-pat-1",
				"draftOrders": {
					"resourceType": "Bundle",
					"type": "collection",
					"entry": [
						{
							"resource": {
								"resourceType": "MedicationRequest",
								"id": "draft-penicillin-1",
								"status": "draft",
								"intent": "order",
								"subject": {"reference": "Patient/cert-pat-1"},
								"medicationCodeableConcept": {
									"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}]
								}
							}
						}
					]
				}
			}
		}`)
		respCDS, bCDS, errCDS := r.doReq(http.MethodPost, r.basePath+"/cds-services/flint-medication-allergy-check", "application/json", cdsReq, nil)
		if errCDS != nil {
			err = errCDS
		} else if respCDS.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on POST /cds-services/flint-medication-allergy-check, got %d: %s", respCDS.StatusCode, string(bCDS))
		} else {
			var cardsResp map[string]any
			_ = json.Unmarshal(bCDS, &cardsResp)
			cards, _ := cardsResp["cards"].([]any)
			if len(cards) == 0 {
				err = fmt.Errorf("expected critical allergy conflict card from CDS Hook, got 0 cards")
			} else if cm, ok := cards[0].(map[string]any); !ok || cm["indicator"] != "critical" {
				err = fmt.Errorf("expected critical indicator on allergy conflict card, got %v", cards[0])
			}
		}
	}
	r.record("CDS-01", suite5, "HL7 CDS Hooks v2.0 Discovery & Medication-Allergy Safety Check", t0, err, "Verified /cds-services discovery & critical allergy contraindication card")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$summary", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /Patient/cert-pat-1/$summary, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var ipsBundle map[string]any
		_ = json.Unmarshal(b, &ipsBundle)
		if ipsBundle["resourceType"] != "Bundle" || ipsBundle["type"] != "document" {
			err = fmt.Errorf("expected Bundle of type document from $summary, got %v", ipsBundle["type"])
		} else if entries, ok := ipsBundle["entry"].([]any); !ok || len(entries) < 5 {
			err = fmt.Errorf("expected >= 5 entries in IPS document Bundle, got %d", len(entries))
		} else if firstEntry, ok := entries[0].(map[string]any); ok {
			res, _ := firstEntry["resource"].(map[string]any)
			if res["resourceType"] != "Composition" || !strings.Contains(string(b), `"60591-5"`) {
				err = fmt.Errorf("expected first entry in IPS Bundle to be LOINC 60591-5 Composition, got %v", res["resourceType"])
			}
		}
	}
	r.record("IPS-01", suite5, "HL7 International Patient Summary (Patient/{id}/$summary Document Bundle)", t0, err, "Assembled LOINC 60591-5 IPS Composition & clinical sections")

	t0 = time.Now()
	{
		err = nil
		// 1. Da Vinci PDex/HRex $member-match
		mmReq := []byte(`{
			"resourceType": "Parameters",
			"parameter": [
				{
					"name": "MemberPatient",
					"resource": {
						"resourceType": "Patient",
						"name": [{"family": "Certify", "given": ["Alice"]}],
						"birthDate": "1985-04-12",
						"gender": "female"
					}
				},
				{
					"name": "CoverageToMatch",
					"resource": {
						"resourceType": "Coverage",
						"status": "active",
						"subscriberId": "SUB-CERT-1",
						"beneficiary": {"reference": "Patient/cert-pat-1"},
						"payor": [{"reference": "Organization/cert-org-1"}]
					}
				}
			]
		}`)
		respMM, bMM, errMM := r.doReq(http.MethodPost, r.basePath+"/Patient/$member-match", "application/fhir+json", mmReq, nil)
		if errMM != nil || respMM.StatusCode != http.StatusOK || !strings.Contains(string(bMM), `"MemberIdentifier"`) || !strings.Contains(string(bMM), `"Patient/cert-pat-1"`) {
			err = fmt.Errorf("expected 200 OK with MemberIdentifier and Patient/cert-pat-1 from $member-match, got %d: %s", respMM.StatusCode, string(bMM))
		}

		// 2. Da Vinci PAS Claim/$submit
		if err == nil {
			claimBody := []byte(`{
				"resourceType": "Claim",
				"id": "cert-claim-1",
				"status": "active",
				"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional"}]},
				"use": "preauthorization",
				"patient": {"reference": "Patient/cert-pat-1"},
				"created": "2026-01-15",
				"provider": {"reference": "Practitioner/cert-prac-1"},
				"priority": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/processpriority", "code": "normal"}]},
				"insurance": [{"sequence": 1, "focal": true, "coverage": {"reference": "Coverage/cert-cov-1"}}]
			}`)
			respClm, bClm, errClm := r.doReq(http.MethodPost, r.basePath+"/Claim/$submit", "application/fhir+json", claimBody, nil)
			if errClm != nil || respClm.StatusCode != http.StatusOK || !strings.Contains(string(bClm), `"ClaimResponse"`) || !strings.Contains(string(bClm), `"complete"`) {
				err = fmt.Errorf("expected 200 OK ClaimResponse with outcome=complete from Claim/$submit, got %d: %s", respClm.StatusCode, string(bClm))
			}
		}

		// 3. Cohort _list search & Forward Chaining (:exact, :not, reference chaining)
		if err == nil {
			listBody := []byte(`{
				"resourceType": "List",
				"id": "cert-list-1",
				"status": "current",
				"mode": "working",
				"entry": [
					{"item": {"reference": "Patient/cert-pat-1"}}
				]
			}`)
			respLst, bLst, errLst := r.doReq(http.MethodPut, r.basePath+"/List/cert-list-1", "application/fhir+json", listBody, nil)
			if errLst != nil || (respLst.StatusCode != http.StatusOK && respLst.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed creating List/cert-list-1: %d %s", respLst.StatusCode, string(bLst))
			} else {
				respQList, bQList, errQList := r.doReq(http.MethodGet, r.basePath+"/Patient?_list=cert-list-1", "", nil, nil)
				respChain, bChain, errChain := r.doReq(http.MethodGet, r.basePath+"/Observation?subject:Patient.name:exact=Certify&patient.organization.name=Certify+Medical&patient.gender:not=male", "", nil, nil)
				respSubID, bSubID, errSubID := r.doReq(http.MethodGet, r.basePath+"/Coverage?subscriber-id=SUB-CERT-1", "", nil, nil)
				if errQList != nil || respQList.StatusCode != http.StatusOK || !strings.Contains(string(bQList), `"cert-pat-1"`) {
					err = fmt.Errorf("expected Patient?_list=cert-list-1 to return cert-pat-1, got %s", string(bQList))
				} else if errChain != nil || respChain.StatusCode != http.StatusOK || !strings.Contains(string(bChain), `"cert-obs-1"`) {
					err = fmt.Errorf("expected multi-hop chained Observation search (:exact, patient.organization.name, :not) to return cert-obs-1, got %s", string(bChain))
				} else if errSubID != nil || respSubID.StatusCode != http.StatusOK || !strings.Contains(string(bSubID), `"cert-cov-1"`) {
					err = fmt.Errorf("expected Coverage?subscriber-id=SUB-CERT-1 to return cert-cov-1, got %s", string(bSubID))
				}
			}
		}
	}
	r.record("DAVINCI-01", suite5, "Da Vinci ($member-match, Claim/$submit), _list Cohort & Enhanced Forward Chaining", t0, err, "Verified $member-match, Claim/$submit ClaimResponse, _list=cert-list-1 & chained modifiers")

	t0 = time.Now()
	{
		err = nil
		// 1. Questionnaire/$populate
		respPop, bPop, errPop := r.doReq(http.MethodGet, r.basePath+"/Questionnaire/phq-9/$populate?subject=Patient/cert-pat-1", "", nil, nil)
		if errPop != nil || respPop.StatusCode != http.StatusOK || !strings.Contains(string(bPop), `"QuestionnaireResponse"`) || !strings.Contains(string(bPop), `"Alice Certify"`) {
			err = fmt.Errorf("expected pre-populated QuestionnaireResponse with Alice Certify from Questionnaire/phq-9/$populate, got %d: %s", respPop.StatusCode, string(bPop))
		}

		// 2. QuestionnaireResponse/$extract
		if err == nil {
			extBody := []byte(`{
				"resourceType": "QuestionnaireResponse",
				"id": "cert-qr-extract-1",
				"status": "completed",
				"subject": {"reference": "Patient/cert-pat-1"},
				"authored": "2026-01-15T10:30:00Z",
				"item": [
					{
						"linkId": "vitals-hr",
						"text": "Heart rate",
						"answer": [{"valueQuantity": {"value": 74.0, "unit": "/min"}}]
					}
				]
			}`)
			respExt, bExt, errExt := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/$extract", "application/fhir+json", extBody, nil)
			if errExt != nil || respExt.StatusCode != http.StatusOK || !strings.Contains(string(bExt), `"transaction"`) || !strings.Contains(string(bExt), `"Observation"`) {
				err = fmt.Errorf("expected transaction Bundle with extracted Observation from QuestionnaireResponse/$extract, got %d: %s", respExt.StatusCode, string(bExt))
			}
		}

		// 3. Composition/{id}/$document
		if err == nil {
			compBody := []byte(`{
				"resourceType": "Composition",
				"id": "cert-comp-1",
				"status": "final",
				"type": {"coding": [{"system": "http://loinc.org", "code": "11506-3", "display": "Progress note"}]},
				"subject": {"reference": "Patient/cert-pat-1"},
				"date": "2026-01-15T10:35:00Z",
				"author": [{"reference": "Practitioner/cert-prac-1"}],
				"title": "Cardiology Progress Note",
				"section": [
					{
						"title": "Active Problems",
						"entry": [{"reference": "Condition/cert-cond-1"}]
					}
				]
			}`)
			respComp, bComp, errComp := r.doReq(http.MethodPut, r.basePath+"/Composition/cert-comp-1", "application/fhir+json", compBody, nil)
			if errComp != nil || (respComp.StatusCode != http.StatusOK && respComp.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed creating Composition/cert-comp-1: %d %s", respComp.StatusCode, string(bComp))
			} else {
				respDoc, bDoc, errDoc := r.doReq(http.MethodGet, r.basePath+"/Composition/cert-comp-1/$document?persist=true", "", nil, nil)
				if errDoc != nil || respDoc.StatusCode != http.StatusOK || !strings.Contains(string(bDoc), `"type":"document"`) || !strings.Contains(string(bDoc), `"cert-cond-1"`) || respDoc.Header.Get("Location") == "" {
					err = fmt.Errorf("expected persisted document Bundle containing Composition and cert-cond-1 from Composition/cert-comp-1/$document?persist=true, got %d: %s", respDoc.StatusCode, string(bDoc))
				}
			}
		}
	}
	r.record("SDC-01", suite5, "HL7 Da Vinci SDC ($populate, $extract) & Composition/{id}/$document Generation", t0, err, "Verified Questionnaire/$populate, QuestionnaireResponse/$extract & Composition/$document")

	t0 = time.Now()
	{
		// 1. DocumentReference/$docref with on-demand=true
		respDocref, bDocref, errDocref := r.doReq(http.MethodGet, r.basePath+"/DocumentReference/$docref?patient=cert-pat-1&on-demand=true", "", nil, nil)
		err = errDocref
		if err == nil && (respDocref.StatusCode != http.StatusOK || !strings.Contains(string(bDocref), `"docref-ips-cert-pat-1"`) || !strings.Contains(string(bDocref), `"cert-doc-1"`)) {
			err = fmt.Errorf("expected DocumentReference/$docref Bundle with stored cert-doc-1 and on-demand docref-ips-cert-pat-1, got %d: %s", respDocref.StatusCode, string(bDocref))
		}

		// 2. X-Provenance header + /{resourceType}/{id}/$provenance
		if err == nil {
			obsProvBody := []byte(`{
				"resourceType": "Observation",
				"id": "cert-obs-prov-1",
				"status": "final",
				"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
				"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
				"subject": {"reference": "Patient/cert-pat-1"},
				"effectiveDateTime": "2026-01-15T11:00:00Z",
				"valueQuantity": {"value": 70.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
			}`)
			respPutProv, bPutProv, errPutProv := r.doReq(http.MethodPut, r.basePath+"/Observation/cert-obs-prov-1", "application/fhir+json", obsProvBody, map[string]string{
				"X-Provenance": "true",
			})
			if errPutProv != nil || (respPutProv.StatusCode != http.StatusOK && respPutProv.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed PUT Observation/cert-obs-prov-1 with X-Provenance: %d %s", respPutProv.StatusCode, string(bPutProv))
			} else if respPutProv.Header.Get("X-Provenance-Location") == "" {
				err = fmt.Errorf("expected X-Provenance-Location header on PUT with X-Provenance: true")
			} else {
				respGetProv, bGetProv, errGetProv := r.doReq(http.MethodGet, r.basePath+"/Observation/cert-obs-prov-1/$provenance", "", nil, nil)
				if errGetProv != nil || respGetProv.StatusCode != http.StatusOK || !strings.Contains(string(bGetProv), `"Observation/cert-obs-prov-1"`) {
					err = fmt.Errorf("expected Provenance targeting Observation/cert-obs-prov-1 from $provenance, got %d: %s", respGetProv.StatusCode, string(bGetProv))
				}
			}
		}

		// 3. Patient/{id}/$everything pagination links, _typeFilter & POST Parameters
		if err == nil {
			respEv, bEv, errEv := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything?_type=Observation&_count=1", "", nil, nil)
			if errEv != nil || respEv.StatusCode != http.StatusOK || !strings.Contains(string(bEv), `"relation":"next"`) {
				err = fmt.Errorf("expected next pagination link in Patient/cert-pat-1/$everything?_type=Observation&_count=1, got %d: %s", respEv.StatusCode, string(bEv))
			}
		}
		if err == nil {
			respEvTF, bEvTF, errEvTF := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything?_type=Observation&_typeFilter=Observation%3Fcode%3D8867-4&start=2026-01-01&end=2026-01-31", "", nil, nil)
			if errEvTF != nil || respEvTF.StatusCode != http.StatusOK || !strings.Contains(string(bEvTF), `"cert-obs-1"`) {
				err = fmt.Errorf("expected Observation/cert-obs-1 in Patient/cert-pat-1/$everything with _typeFilter and start/end dates, got %d: %s", respEvTF.StatusCode, string(bEvTF))
			}
		}
		if err == nil {
			respPlan, bPlan, errPlan := r.doReq(http.MethodGet, r.basePath+"/PlanDefinition/plandef-hypertension-control/$apply?subject=Patient/cert-pat-1", "", nil, nil)
			if errPlan != nil || respPlan.StatusCode != http.StatusOK || !strings.Contains(string(bPlan), `"CarePlan"`) {
				err = fmt.Errorf("expected CarePlan from PlanDefinition/plandef-hypertension-control/$apply, got %d: %s", respPlan.StatusCode, string(bPlan))
			}
		}
		if err == nil {
			respReidx, bReidx, errReidx := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$reindex", "application/fhir+json", nil, nil)
			if errReidx != nil || respReidx.StatusCode != http.StatusOK || !strings.Contains(string(bReidx), `"Reindexed 1 resource(s)"`) {
				err = fmt.Errorf("expected Reindexed 1 resource(s) from Patient/cert-pat-1/$reindex, got %d: %s", respReidx.StatusCode, string(bReidx))
			}
		}
		if err == nil {
			respDR, bDR, errDR := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$data-requirements?periodStart=2026-01-01&periodEnd=2026-12-31", "", nil, nil)
			if errDR != nil || respDR.StatusCode != http.StatusOK || !strings.Contains(string(bDR), `"module-definition"`) {
				err = fmt.Errorf("expected module-definition Library from Measure/cms165-bp-control/$data-requirements, got %d: %s", respDR.StatusCode, string(bDR))
			}
		}
		if err == nil {
			respFP, bFP, errFP := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$fhirpath?expression=Patient.name.family", "", nil, nil)
			if errFP != nil || respFP.StatusCode != http.StatusOK || !strings.Contains(string(bFP), `"Certify"`) {
				err = fmt.Errorf("expected Certify from Patient/cert-pat-1/$fhirpath?expression=Patient.name.family, got %d: %s", respFP.StatusCode, string(bFP))
			}
		}
		if err == nil {
			respLN, bLN, errLN := r.doReq(http.MethodGet, r.basePath+"/Observation/$lastn?patient=Patient/cert-pat-1&category=vital-signs&max=1", "", nil, nil)
			respSt, bSt, errSt := r.doReq(http.MethodGet, r.basePath+"/Observation/$stats?subject=Patient/cert-pat-1&code=8867-4&statistic=average&statistic=count", "", nil, nil)
			respSubCap, bSubCap, errSubCap := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$subset?resource=Patient,Observation", "", nil, nil)
			respImpl, bImpl, errImpl := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$implements?canonical=http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server", "", nil, nil)
			respSnap, bSnap, errSnap := r.doReq(http.MethodGet, r.basePath+"/StructureDefinition/$snapshot?url=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "", nil, nil)
			respPrefID, bPrefID, errPrefID := r.doReq(http.MethodGet, r.basePath+"/NamingSystem/$preferred-id?id=2.16.840.1.113883.6.1&type=uri", "", nil, nil)
			if errLN != nil || respLN.StatusCode != http.StatusOK || !strings.Contains(string(bLN), `"cert-obs-prov-1"`) {
				err = fmt.Errorf("expected Observation/$lastn with max=1 to return latest heart rate cert-obs-prov-1, got %d: %s", respLN.StatusCode, string(bLN))
			} else if errSt != nil || respSt.StatusCode != http.StatusOK || !strings.Contains(string(bSt), `"statistic"`) || !strings.Contains(string(bSt), `"average"`) {
				err = fmt.Errorf("expected Observation/$stats to return statistic Observation with average, got %d: %s", respSt.StatusCode, string(bSt))
			} else if errSubCap != nil || respSubCap.StatusCode != http.StatusOK || !strings.Contains(string(bSubCap), `"SUBSETTED"`) {
				err = fmt.Errorf("expected CapabilityStatement/$subset to return SUBSETTED CapabilityStatement, got %d: %s", respSubCap.StatusCode, string(bSubCap))
			} else if errImpl != nil || respImpl.StatusCode != http.StatusOK || !strings.Contains(string(bImpl), `"valueBoolean":true`) {
				err = fmt.Errorf("expected CapabilityStatement/$implements to return valueBoolean:true, got %d: %s", respImpl.StatusCode, string(bImpl))
			} else if errSnap != nil || respSnap.StatusCode != http.StatusOK || !strings.Contains(string(bSnap), `"snapshot"`) || !strings.Contains(string(bSnap), `"Patient.identifier"`) {
				err = fmt.Errorf("expected StructureDefinition/$snapshot to return snapshot with Patient.identifier, got %d: %s", respSnap.StatusCode, string(bSnap))
			} else if errPrefID != nil || respPrefID.StatusCode != http.StatusOK || !strings.Contains(string(bPrefID), `"http://loinc.org"`) {
				err = fmt.Errorf("expected NamingSystem/$preferred-id for OID 2.16.840.1.113883.6.1 to return http://loinc.org, got %d: %s", respPrefID.StatusCode, string(bPrefID))
			}
		}
		if err == nil {
			respADReq, bADReq, errADReq := r.doReq(http.MethodGet, r.basePath+"/ActivityDefinition/activitydef-bp-home-monitoring/$data-requirements", "", nil, nil)
			respGD, bGD, errGD := r.doReq(http.MethodGet, r.basePath+"/GraphDefinition/us-core-patient-care-graph/$graph?start=Patient/cert-pat-1", "", nil, nil)
			respLibEval, bLibEval, errLibEval := r.doReq(http.MethodGet, r.basePath+"/Library/CMS165-Logic/$evaluate?subject=Patient/cert-pat-1", "", nil, nil)
			respEncEv, bEncEv, errEncEv := r.doReq(http.MethodGet, r.basePath+"/Encounter/$everything?id=cert-enc-1", "", nil, nil)
			respTypeDoc, bTypeDoc, errTypeDoc := r.doReq(http.MethodGet, r.basePath+"/Composition/$document?id=cert-comp-1", "", nil, nil)
			if errADReq != nil || respADReq.StatusCode != http.StatusOK || !strings.Contains(string(bADReq), `"module-definition"`) {
				err = fmt.Errorf("expected ActivityDefinition/$data-requirements to return module-definition Library, got %d: %s", respADReq.StatusCode, string(bADReq))
			} else if errGD != nil || respGD.StatusCode != http.StatusOK || !strings.Contains(string(bGD), `"cert-pat-1"`) {
				err = fmt.Errorf("expected GraphDefinition/$graph?start=Patient/cert-pat-1 to return collection Bundle with cert-pat-1, got %d: %s", respGD.StatusCode, string(bGD))
			} else if errLibEval != nil || respLibEval.StatusCode != http.StatusOK || !strings.Contains(string(bLibEval), `"InInitialPopulation"`) {
				err = fmt.Errorf("expected Library/CMS165-Logic/$evaluate?subject=Patient/cert-pat-1 to return Parameters with InInitialPopulation, got %d: %s", respLibEval.StatusCode, string(bLibEval))
			} else if errEncEv != nil || respEncEv.StatusCode != http.StatusOK || !strings.Contains(string(bEncEv), `"cert-enc-1"`) {
				err = fmt.Errorf("expected Encounter/$everything?id=cert-enc-1 to return Bundle with cert-enc-1, got %d: %s", respEncEv.StatusCode, string(bEncEv))
			} else if errTypeDoc != nil || respTypeDoc.StatusCode != http.StatusOK || !strings.Contains(string(bTypeDoc), `"type":"document"`) {
				err = fmt.Errorf("expected GET /Composition/$document?id=cert-comp-1 to return document Bundle, got %d: %s", respTypeDoc.StatusCode, string(bTypeDoc))
			}
		}
	}
	r.record("DOC-01", suite5, "US Core $docref (Clinical Notes + On-Demand IPS), Observation/$lastn & $stats, CapabilityStatement/$implements & $subset, StructureDefinition/$snapshot, NamingSystem/$preferred-id, X-Provenance / $provenance, PlanDefinition/$apply, $data-requirements, $fhirpath, $reindex & $everything", t0, err, "Verified DocumentReference/$docref, Observation/$lastn & $stats, CapabilityStatement/$implements & $subset, StructureDefinition/$snapshot, NamingSystem/$preferred-id, X-Provenance + $provenance, PlanDefinition/$apply, $data-requirements, $fhirpath, $reindex & $everything start/end")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/AuditEvent?_count=20", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /AuditEvent, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var aeBundle map[string]any
		_ = json.Unmarshal(b, &aeBundle)
		if tot, _ := aeBundle["total"].(float64); tot < 1 {
			err = fmt.Errorf("expected AuditEvent total >= 1, got %v", aeBundle["total"])
		}
	}
	r.record("AUD-01", suite5, "ASTM E2147 / ONC (d)(2) AuditEvent Trail Verification", t0, err, "Clinical access & mutation AuditEvents verified")
}
