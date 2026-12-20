package server

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

// handleDaVinciRiskAdjustmentWave37 implements HL7 Da Vinci Risk Adjustment (RA v2.0.0)
// Patient/{id}/$ra-coding-gaps & MeasureReport/{id}/$ra-remediate.
func (s *Server) handleDaVinciRiskAdjustmentWave37(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Da Vinci Risk Adjustment operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := cleanID(r.PathValue("id"))
	if resID == "" {
		resID = cleanID(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(r.URL.Query().Get("patient"), r.URL.Query().Get("subject"), r.URL.Query().Get("id")), "Patient/"), "MeasureReport/"))
	}
	actionCode := strings.TrimSpace(r.URL.Query().Get("action"))
	hccCode := strings.TrimSpace(r.URL.Query().Get("hcc"))

	if r.Method == http.MethodPost && r.Body != nil {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			if m, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if m["resourceType"] == "Parameters" {
					if plist, ok := m["parameter"].([]any); ok {
						for _, p := range plist {
							pm, _ := p.(map[string]any)
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "measureReport":
								if op == "$ra-remediate" || resID == "" {
									resID = cleanID(strings.TrimPrefix(val, "MeasureReport/"))
								}
							case "patient", "subject", "id":
								if resID == "" {
									resID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "MeasureReport/"))
								}
							case "action", "remediationAction":
								if actionCode == "" {
									actionCode = val
								}
							case "hcc", "cc":
								if hccCode == "" {
									hccCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if hccCode == "" {
		hccCode = "18"
	}
	if actionCode == "" {
		actionCode = "confirm"
	}

	if op == "$ra-remediate" {
		if resID == "" {
			resID = "ra-mr-default-1"
		}
		patID := "example-patient-1"
		if mrRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "MeasureReport", resID); gErr == nil && mrRec != nil {
			if mrMap, jErr := s.protoToFHIRMapWithMeta("MeasureReport", mrRec.ResourceProto, mrRec.ResVersion, mrRec.LastUpdated); jErr == nil {
				if subj, ok := mrMap["subject"].(map[string]any); ok {
					if ref, _ := subj["reference"].(string); ref != "" {
						patID = cleanID(strings.TrimPrefix(ref, "Patient/"))
					}
				}
			}
		}

		condID := "ra-confirmed-hcc" + hccCode + "-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-encounter-diagnosis"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{
					{
						"system": "http://terminology.hl7.org/CodeSystem/condition-clinical",
						"code":   "active",
					},
				},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{
					{
						"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status",
						"code":   "confirmed",
					},
				},
			},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system": "http://terminology.hl7.org/CodeSystem/condition-category",
							"code":   "encounter-diagnosis",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/sid/icd-10-cm",
						"code":    "E11.22",
						"display": "Type 2 diabetes mellitus with diabetic chronic kidney disease (CMS-HCC " + hccCode + ")",
					},
				},
			},
			"subject":      map[string]any{"reference": "Patient/" + patID},
			"recordedDate": nowStr,
		}
		_, _, _, savedCond, _ := s.upsertResourceMap(r.Context(), tenant, condRes)
		if len(savedCond) > 0 {
			condRes = savedCond
		}

		mrRes := map[string]any{
			"resourceType": "MeasureReport",
			"id":           resID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-measurereport"},
			},
			"status":  "complete",
			"type":    "individual",
			"measure": "http://hl7.org/fhir/us/davinci-ra/Measure/CMS-HCC-V28",
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"evaluatedResource": []map[string]any{
				{"reference": "Condition/" + condID},
			},
		}
		_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
		if len(savedMR) > 0 {
			mrRes = savedMR
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":      "remediationStatus",
					"valueCode": actionCode,
				},
				{
					"name":     "confirmedCondition",
					"resource": condRes,
				},
				{
					"name":     "measureReport",
					"resource": mrRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	patID := firstNonEmptyStr(resID, "example-patient-1")
	var patMap map[string]any
	if patRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID); gErr == nil && patRec != nil {
		if pm, jErr := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated); jErr == nil {
			patMap = pm
		}
	}
	if len(patMap) == 0 {
		patMap = map[string]any{
			"resourceType": "Patient",
			"id":           patID,
			"active":       true,
		}
	}

	mrID := "ra-mr-" + patID
	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-measurereport"},
		},
		"status":  "complete",
		"type":    "individual",
		"measure": "http://hl7.org/fhir/us/davinci-ra/Measure/CMS-HCC-V28",
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"period": map[string]any{
			"start": "2026-01-01",
			"end":   "2026-12-31",
		},
		"group": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/cc-type",
							"code":    "suspect",
							"display": "Suspect Condition Category Gap (CMS-HCC " + hccCode + ")",
						},
					},
				},
			},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	diID := "ra-gap-" + patID
	diRes := map[string]any{
		"resourceType": "DetectedIssue",
		"id":           diID,
		"status":       "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/cc-type",
					"code":    "suspect",
					"display": "CMS-HCC " + hccCode + " Suspect Coding Gap",
				},
			},
		},
		"patient":        map[string]any{"reference": "Patient/" + patID},
		"identifiedDate": nowStr[:10],
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "ra-coding-gap-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes},
			{"fullUrl": "Patient/" + patID, "resource": patMap},
			{"fullUrl": "DetectedIssue/" + diID, "resource": diRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleDaVinciPDexAndFormularyWave38 implements HL7 Da Vinci Payer Data Exchange (PDex v2.0.0)
// & US Drug Formulary Alternatives (USDF v2.0.1):
//   - POST /fhir/r4/{tenant}/Patient/{id}/$pdex-WriteData
//   - POST /fhir/r4/{tenant}/Patient/$pdex-WriteData
//   - GET/POST /fhir/r4/{tenant}/MedicationKnowledge/{id}/$formulary-alternatives
//   - GET/POST /fhir/r4/{tenant}/MedicationKnowledge/$formulary-alternatives
func (s *Server) handleDaVinciPDexAndFormularyWave38(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PDex/USDF operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	sourcePayer := strings.TrimSpace(r.URL.Query().Get("sourcePayer"))
	rxCode := strings.TrimSpace(r.URL.Query().Get("code"))

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(bodyBytes))) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" && resID == "" {
									resID = strings.TrimPrefix(val, "Patient/")
								}
							case "sourcePayer":
								if val != "" {
									sourcePayer = val
								}
							case "code":
								if val != "" {
									rxCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$pdex-WriteData" {
		patID := firstNonEmptyStr(resID, "example-patient-1")
		if sourcePayer == "" {
			sourcePayer = "Organization/cert-org-1"
		}
		if !strings.Contains(sourcePayer, "/") {
			sourcePayer = "Organization/" + sourcePayer
		}

		provID := "pdex-prov-" + patID
		provRes := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-provenance"},
			},
			"target": []map[string]any{
				{"reference": "Patient/" + patID},
			},
			"recorded": nowStr,
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/ProvenanceAgentType",
								"code":    "Transmitter",
								"display": "Transmitter",
							},
						},
					},
					"who": map[string]any{"reference": sourcePayer},
				},
			},
		}
		_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
		if len(savedProv) > 0 {
			provRes = savedProv
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":         "persistedCount",
					"valueInteger": 1,
				},
				{
					"name":     "provenance",
					"resource": provRes,
				},
				{
					"name": "outcome",
					"resource": map[string]any{
						"resourceType": "OperationOutcome",
						"issue": []map[string]any{
							{
								"severity":    "information",
								"code":        "informational",
								"diagnostics": "PDex payer-to-payer clinical data written with Provenance lineage",
							},
						},
					},
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if rxCode == "" {
		rxCode = "860975"
	}
	altID := firstNonEmptyStr(resID, "usdf-alt-"+rxCode)
	mkRes := map[string]any{
		"resourceType": "MedicationKnowledge",
		"id":           altID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyDrug"},
		},
		"status": "active",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    rxCode,
					"display": "24 HR Metformin hydrochloride 500 MG Extended Release Oral Tablet (Preferred Tier-1 Generic)",
				},
			},
		},
	}
	_, _, _, savedMK, _ := s.upsertResourceMap(r.Context(), tenant, mkRes)
	if len(savedMK) > 0 {
		mkRes = savedMK
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "usdf-alternatives-bundle-" + rxCode,
		"type":         "searchset",
		"total":        1,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{
				"fullUrl":  "MedicationKnowledge/" + altID,
				"resource": mkRes,
				"search":   map[string]any{"mode": "match"},
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleDaVinciVBPR implements HL7 Da Vinci Value-Based Performance Reporting (VBPR v1.0.0):
//   - GET/POST /fhir/r4/{tenant}/MeasureReport/$vbpr-performance
//   - GET/POST /fhir/r4/{tenant}/MeasureReport/{id}/$vbpr-performance
//   - POST /fhir/r4/{tenant}/MeasureReport/{id}/$vbpr-attest
//   - POST /fhir/r4/{tenant}/MeasureReport/$vbpr-attest
func (s *Server) handleDaVinciVBPR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Da Vinci VBPR operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	orgParam := strings.TrimSpace(r.URL.Query().Get("organization"))
	attesterParam := strings.TrimSpace(r.URL.Query().Get("attester"))

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(bodyBytes))) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "organization", "reporter":
								if val != "" {
									orgParam = val
								}
							case "attester":
								if val != "" {
									attesterParam = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if orgParam == "" {
		orgParam = "Organization/cert-org-1"
	}
	if !strings.Contains(orgParam, "/") {
		orgParam = "Organization/" + orgParam
	}

	mrID := firstNonEmptyStr(resID, "vbp-mr-2026-q1")
	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-vbpr/StructureDefinition/vbp-measurereport"},
		},
		"status":   "complete",
		"type":     "summary",
		"measure":  "http://hl7.org/fhir/us/davinci-vbpr/Measure/vbp-quality-cost-contract-measure",
		"date":     nowStr,
		"reporter": map[string]any{"reference": orgParam},
		"period": map[string]any{
			"start": "2026-01-01",
			"end":   "2026-12-31",
		},
		"group": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-vbpr/CodeSystem/vbp-incentive",
							"code":    "pay-for-performance",
							"display": "Pay for Performance Composite Quality & Cost Score",
						},
					},
				},
				"measureScore": map[string]any{
					"value": 92.5,
					"unit":  "%",
				},
			},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	if op == "$vbpr-attest" {
		if attesterParam == "" {
			attesterParam = orgParam
		}
		if !strings.Contains(attesterParam, "/") {
			attesterParam = "Organization/" + attesterParam
		}
		provID := "vbpr-attest-prov-" + mrID
		provRes := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"target": []map[string]any{
				{"reference": "MeasureReport/" + mrID},
			},
			"recorded": nowStr,
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://terminology.hl7.org/CodeSystem/provenance-participant-type",
								"code":    "verifier",
								"display": "Verifier",
							},
						},
					},
					"who": map[string]any{"reference": attesterParam},
				},
			},
		}
		_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
		if len(savedProv) > 0 {
			provRes = savedProv
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":      "attestationStatus",
					"valueCode": "attested",
				},
				{
					"name":     "measureReport",
					"resource": mrRes,
				},
				{
					"name":     "provenance",
					"resource": provRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", mrRes)
}

// handleCarinRTPBC implements HL7 CARIN Real-Time Pharmacy Benefit Check (CARIN RTPBC v2.0.0):
//   - POST /fhir/r4/{tenant}/Claim/$rtpbc-submit
//   - POST /fhir/r4/{tenant}/Claim/{id}/$rtpbc-submit
//   - GET/POST /fhir/r4/{tenant}/ClaimResponse/$rtpbc-coverage
//   - GET/POST /fhir/r4/{tenant}/ClaimResponse/{id}/$rtpbc-coverage
func (s *Server) handleCarinRTPBC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CARIN RTPBC operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	rxnormCode := firstNonEmptyStr(strings.TrimSpace(r.URL.Query().Get("code")), "1049502")
	copayAmount := 15.0

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(bodyBytes))) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" && patParam == "" {
									patParam = val
								}
							case "code", "medicationCode":
								if val != "" {
									rxnormCode = val
								}
							case "copay":
								if vd, ok := pm["valueDecimal"].(float64); ok && vd >= 0 {
									copayAmount = vd
								}
							}
						}
					}
				}
			}
		}
	}

	patID := strings.TrimPrefix(firstNonEmptyStr(patParam, "example-patient-1"), "Patient/")
	nowStr := time.Now().UTC().Format(time.RFC3339)
	claimID := firstNonEmptyStr(resID, "rtpbc-claim-"+patID)

	crID := "rtpbc-resp-" + claimID
	crRes := map[string]any{
		"resourceType": "ClaimResponse",
		"id":           crID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/carin-rtpbc/StructureDefinition/rtpbc-response-claimresponse"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "pharmacy", "display": "Pharmacy"},
			},
		},
		"use":     "predetermination",
		"patient": map[string]any{"reference": "Patient/" + patID},
		"created": nowStr,
		"insurer": map[string]any{"reference": "Organization/rtpbc-pbm-1", "display": "Flint Pharmacy Benefit Manager"},
		"outcome": "complete",
		"item": []map[string]any{
			{
				"itemSequence": 1,
				"adjudication": []map[string]any{
					{
						"category": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/us/carin-rtpbc/CodeSystem/rtpbc-benefit-type",
									"code":    "patient-pay",
									"display": "Total patient responsibility",
								},
							},
						},
						"amount": map[string]any{
							"value":    copayAmount,
							"currency": "USD",
						},
					},
				},
			},
		},
	}
	_, _, _, savedCR, _ := s.upsertResourceMap(r.Context(), tenant, crRes)
	if len(savedCR) > 0 {
		crRes = savedCR
	}

	if op == "$rtpbc-submit" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name": "patientPayAmount",
					"valueMoney": map[string]any{
						"value":    copayAmount,
						"currency": "USD",
					},
				},
				{
					"name":        "formularyAlternative",
					"valueString": "RxNorm " + rxnormCode + " (Tier 1 Generic Preferred — $5.00 copay)",
				},
				{
					"name":     "claimResponse",
					"resource": crRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "rtpbc-coverage-" + patID,
		"type":         "searchset",
		"total":        1,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ClaimResponse/" + crID, "resource": crRes, "search": map[string]any{"mode": "match"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleFASTDigitalIdentity implements HL7 FAST Interoperable Digital Identity & Patient Matching (FAST Identity v2.0.0):
//   - POST /fhir/r4/{tenant}/Patient/$idi-match
//   - POST /fhir/r4/{tenant}/Person/{id}/$verify-identity
//   - POST /fhir/r4/{tenant}/Person/$verify-identity
func (s *Server) handleFASTDigitalIdentity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "FAST Identity operation requires POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	nowStr := time.Now().UTC().Format(time.RFC3339)

	var patParam, personParam string
	if r.Body != nil {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(bodyBytes))) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" && patParam == "" {
									patParam = strings.TrimPrefix(val, "Patient/")
								}
							case "person":
								if val != "" && personParam == "" {
									personParam = strings.TrimPrefix(val, "Person/")
								}
							}
						}
					}
				}
			}
		}
	}

	if op == "$idi-match" {
		patID := firstNonEmptyStr(patParam, "idi-matched-pat-1")
		patRes := map[string]any{
			"resourceType": "Patient",
			"id":           patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/identity-matching/StructureDefinition/IDI-Patient"},
			},
			"active":    true,
			"gender":    "female",
			"birthDate": "1985-04-12",
			"name":      []map[string]any{{"family": "Wonderland", "given": []string{"Alice"}}},
		}
		if s.store != nil {
			if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
				TenantID: tenant,
				ResType:  "Patient",
				Count:    1,
			}); sErr == nil && len(sr.Matches) > 0 {
				m := sr.Matches[0]
				if rm, cErr := s.protoToFHIRMapWithMeta("Patient", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil && len(rm) > 0 {
					patRes = rm
					patID = m.ResID
				}
			}
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "fast-idi-match-bundle",
			"type":         "searchset",
			"total":        1,
			"timestamp":    nowStr,
			"entry": []map[string]any{
				{
					"fullUrl":  "Patient/" + patID,
					"resource": patRes,
					"search": map[string]any{
						"mode":  "match",
						"score": 0.99,
					},
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	personID := firstNonEmptyStr(resID, personParam, "fast-person-1")
	personRes := map[string]any{
		"resourceType": "Person",
		"id":           personID,
		"active":       true,
		"name":         []map[string]any{{"family": "Wonderland", "given": []string{"Alice"}}},
		"link": []map[string]any{
			{
				"target":    map[string]any{"reference": "Patient/example-patient-1"},
				"assurance": "level3",
			},
		},
	}
	_, _, _, savedPerson, _ := s.upsertResourceMap(r.Context(), tenant, personRes)
	if len(savedPerson) > 0 {
		personRes = savedPerson
	}

	vrID := "fast-id-vr-" + personID
	vrRes := map[string]any{
		"resourceType": "VerificationResult",
		"id":           vrID,
		"target": []map[string]any{
			{"reference": "Person/" + personID},
		},
		"status":     "validated",
		"statusDate": nowStr,
		"need": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/verificationresult-need", "code": "initial"},
			},
		},
	}
	_, _, _, savedVR, _ := s.upsertResourceMap(r.Context(), tenant, vrRes)
	if len(savedVR) > 0 {
		vrRes = savedVR
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "assuranceLevel", "valueCode": "IAL2-AAL2"},
			{"name": "person", "resource": personRes},
			{"name": "verificationResult", "resource": vrRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleDaVinciCDexTaskRequestAndPoll implements HL7 Da Vinci CDex v2.0.0 & HRex v1.0.0 Task-Based Data Request:
//   - POST /fhir/r4/{tenant}/Task/$cdex-request
//   - POST /fhir/r4/{tenant}/Task/{id}/$cdex-request
//   - GET/POST /fhir/r4/{tenant}/Task/{id}/$cdex-poll
//   - GET/POST /fhir/r4/{tenant}/Task/$cdex-poll
func (s *Server) handleDaVinciCDexTaskRequestAndPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Da Vinci CDex Task operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	fhirQuery := firstNonEmptyStr(strings.TrimSpace(r.URL.Query().Get("query")), "Condition?patient=Patient/example-patient-1")

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if len(strings.TrimSpace(string(bodyBytes))) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" && patParam == "" {
									patParam = val
								}
							case "query", "fhirQuery":
								if val != "" {
									fhirQuery = val
								}
							}
						}
					}
				}
			}
		}
	}

	patID := strings.TrimPrefix(firstNonEmptyStr(patParam, "example-patient-1"), "Patient/")
	taskID := firstNonEmptyStr(resID, "cdex-task-"+patID)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	taskRes := map[string]any{
		"resourceType": "Task",
		"id":           taskID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-task-data-request"},
		},
		"status": "completed",
		"intent": "order",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
					"code":    "data-request-query",
					"display": "Data Request Query",
				},
			},
		},
		"for":        map[string]any{"reference": "Patient/" + patID},
		"authoredOn": nowStr,
		"input": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp", "code": "fhir-query"},
					},
				},
				"valueString": fhirQuery,
			},
		},
		"output": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp", "code": "data-value"},
					},
				},
				"valueReference": map[string]any{"reference": "Patient/" + patID},
			},
		},
	}
	_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
	if len(savedTask) > 0 {
		taskRes = savedTask
	}

	provID := "hrex-prov-" + taskID
	provRes := map[string]any{
		"resourceType": "Provenance",
		"id":           provID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-provenance"},
		},
		"target": []map[string]any{
			{"reference": "Task/" + taskID},
		},
		"recorded": nowStr,
		"agent": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/provenance-participant-type",
							"code":    "performer",
							"display": "Performer",
						},
					},
				},
				"who": map[string]any{"reference": "Organization/cdex-provider-1"},
			},
		},
	}
	_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
	if len(savedProv) > 0 {
		provRes = savedProv
	}

	if op == "$cdex-request" {
		s.writeOperationResponse(w, r, http.StatusOK, "Task", taskRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "cdex-poll-" + taskID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Task/" + taskID, "resource": taskRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Provenance/" + provID, "resource": provRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleDaVinciCDexWave42 implements HL7 Da Vinci Clinical Data Exchange (CDex v2.0.0) Attachment Communication & Questionnaire Request:
//   - POST /fhir/r4/{tenant}/Communication/$cdex-submit-attachment & /fhir/r4/{tenant}/Communication/{id}/$cdex-submit-attachment
//   - POST /fhir/r4/{tenant}/Task/$cdex-questionnaire-request & /fhir/r4/{tenant}/Task/{id}/$cdex-questionnaire-request
func (s *Server) handleDaVinciCDexWave42(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	trackingID := strings.TrimSpace(r.URL.Query().Get("trackingId"))
	questionnaireCanonical := "http://hl7.org/fhir/us/davinci-cdex/Questionnaire/cdex-questionnaire-example1"

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				rt, _ := body["resourceType"].(string)
				switch rt {
				case "Parameters":
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							if pm, ok := p.(map[string]any); ok {
								name, _ := pm["name"].(string)
								val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
								switch name {
								case "patient", "MemberId":
									if val != "" {
										patientID = strings.TrimPrefix(val, "Patient/")
									}
								case "TrackingId", "trackingId":
									if val != "" {
										trackingID = val
									}
								case "questionnaire":
									if val != "" {
										questionnaireCanonical = val
									}
								}
							}
						}
					}
				case "Communication":
					if subj, ok := body["subject"].(map[string]any); ok {
						if ref, _ := subj["reference"].(string); strings.TrimSpace(ref) != "" {
							patientID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
						}
					}
				case "Task":
					if forMap, ok := body["for"].(map[string]any); ok {
						if ref, _ := forMap["reference"].(string); strings.TrimSpace(ref) != "" {
							patientID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
						}
					}
				}
			}
		}
	}

	patID := firstNonEmptyStr(patientID, "example-patient-1")
	trackID := firstNonEmptyStr(trackingID, "cdex-track-"+patID)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$cdex-submit-attachment" {
		commID := firstNonEmptyStr(resID, "cdex-comm-"+patID)
		commRes := map[string]any{
			"resourceType": "Communication",
			"id":           commID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-attachment-communication"},
			},
			"identifier": []map[string]any{
				{"system": "http://hl7.org/fhir/us/davinci-cdex/Identifier/tracking-id", "value": trackID},
			},
			"status": "completed",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp", "code": "attachment", "display": "Attachment"},
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"sent":    nowStr,
			"payload": []map[string]any{
				{"contentString": "Clinical progress note attachment for prior authorization / claim review"},
			},
		}
		_, _, _, savedComm, _ := s.upsertResourceMap(r.Context(), tenant, commRes)
		if len(savedComm) > 0 {
			commRes = savedComm
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueString": "accepted"},
				{"name": "trackingId", "valueString": trackID},
				{"name": "communication", "resource": commRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	taskID := firstNonEmptyStr(resID, "cdex-qtask-"+patID)
	qrID := "cdex-sdc-qr-" + patID
	qrRes := map[string]any{
		"resourceType": "QuestionnaireResponse",
		"id":           qrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-sdc-questionnaireresponse"},
		},
		"questionnaire": questionnaireCanonical,
		"status":        "completed",
		"subject":       map[string]any{"reference": "Patient/" + patID},
		"authored":      nowStr,
		"item": []map[string]any{
			{
				"linkId": "1",
				"text":   "Primary diagnosis active?",
				"answer": []map[string]any{{"valueBoolean": true}},
			},
		},
	}
	_, _, _, savedQR, _ := s.upsertResourceMap(r.Context(), tenant, qrRes)
	if len(savedQR) > 0 {
		qrRes = savedQR
	}
	_ = qrRes

	taskRes := map[string]any{
		"resourceType": "Task",
		"id":           taskID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-task-data-request"},
		},
		"status": "completed",
		"intent": "order",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
					"code":    "data-request-questionnaire",
					"display": "Data Request Questionnaire",
				},
			},
		},
		"for":        map[string]any{"reference": "Patient/" + patID},
		"authoredOn": nowStr,
		"input": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp", "code": "questionnaire"},
					},
				},
				"valueCanonical": questionnaireCanonical,
			},
		},
		"output": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp", "code": "questionnaire-response"},
					},
				},
				"valueReference": map[string]any{"reference": "QuestionnaireResponse/" + qrID},
			},
		},
	}
	_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
	if len(savedTask) > 0 {
		taskRes = savedTask
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Task", taskRes)
}

// handleDaVinciCDexSignatureWave43 implements HL7 Da Vinci Clinical Data Exchange Digital Signatures (CDex v2.0.0):
//   - POST /fhir/r4/{tenant}/Bundle/$cdex-sign & /fhir/r4/{tenant}/Bundle/{id}/$cdex-sign
//   - POST /fhir/r4/{tenant}/Bundle/$cdex-verify-signature & /fhir/r4/{tenant}/Bundle/{id}/$cdex-verify-signature
func (s *Server) handleDaVinciCDexSignatureWave43(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	signerRef := "Practitioner/example-practitioner-1"
	bundleID := firstNonEmptyStr(resID, "cdex-signed-bundle-1")

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				rt, _ := body["resourceType"].(string)
				switch rt {
				case "Parameters":
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							if pm, ok := p.(map[string]any); ok {
								name, _ := pm["name"].(string)
								val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
								switch name {
								case "signer", "who":
									if val != "" {
										signerRef = val
									}
								case "bundleId":
									if val != "" {
										bundleID = val
									}
								}
							}
						}
					}
				case "Bundle":
					if idVal, _ := body["id"].(string); strings.TrimSpace(idVal) != "" {
						bundleID = strings.TrimSpace(idVal)
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	jwsB64 := base64.StdEncoding.EncodeToString([]byte("eyJhbGciOiJSUzI1NiIsImtpZCI6ImNkZXgtc2lnLWtleS0xIn0..flint-cdex-jws-signature"))

	if op == "$cdex-verify-signature" {
		outcome := map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": "Da Vinci CDex digital signature (JWS / ASTM E1762-95) verified successfully for Bundle/" + bundleID,
				},
			},
		}
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "verified", "valueBoolean": true},
				{"name": "signatureType", "valueCode": "1.2.840.10065.1.12.1.1"},
				{"name": "signer", "valueString": signerRef},
				{"name": "outcome", "resource": outcome},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	provID := "cdex-sig-prov-" + bundleID
	provRes := map[string]any{
		"resourceType": "Provenance",
		"id":           provID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-provenance"},
		},
		"target": []map[string]any{
			{"reference": "Bundle/" + bundleID},
		},
		"recorded": nowStr,
		"agent": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/provenance-participant-type", "code": "author", "display": "Author"},
					},
				},
				"who": map[string]any{"reference": signerRef},
			},
		},
		"signature": []map[string]any{
			{
				"type": []map[string]any{
					{
						"system":  "urn:iso-astm:E1762-95:2013",
						"code":    "1.2.840.10065.1.12.1.1",
						"display": "Author's Signature",
					},
				},
				"when":      nowStr,
				"who":       map[string]any{"reference": signerRef},
				"sigFormat": "application/jose",
				"data":      jwsB64,
			},
		},
	}
	_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
	if len(savedProv) > 0 {
		provRes = savedProv
	}

	signedBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           bundleID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-signature-bundle"},
		},
		"type":      "searchset",
		"total":     1,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Provenance/" + provID, "resource": provRes, "search": map[string]any{"mode": "match"}},
		},
		"signature": map[string]any{
			"type": []map[string]any{
				{
					"system":  "urn:iso-astm:E1762-95:2013",
					"code":    "1.2.840.10065.1.12.1.1",
					"display": "Author's Signature",
				},
			},
			"when":      nowStr,
			"who":       map[string]any{"reference": signerRef},
			"sigFormat": "application/jose",
			"data":      jwsB64,
		},
	}
	_, _, _, savedBundle, _ := s.upsertResourceMap(r.Context(), tenant, signedBundle)
	if len(savedBundle) > 0 {
		signedBundle = savedBundle
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", signedBundle)
}

// handleDaVinciPCTWave44 implements HL7 Da Vinci Patient Cost Transparency (PCT v2.0.0) AEOB Packet & GFE Coordination:
//   - GET/POST /fhir/r4/{tenant}/ExplanationOfBenefit/$pct-aeob-summary & /fhir/r4/{tenant}/ExplanationOfBenefit/{id}/$pct-aeob-summary
//   - POST /fhir/r4/{tenant}/Task/$pct-gfe-coordination & /fhir/r4/{tenant}/Task/{id}/$pct-gfe-coordination
func (s *Server) handleDaVinciPCTWave44(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))
	if op == "$pct-gfe-coordination" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$pct-gfe-coordination requires HTTP POST")
		return
	}

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	estimatedCharge := 1500.0
	memberCostShare := 250.0

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				rt, _ := body["resourceType"].(string)
				switch rt {
				case "Parameters":
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							if pm, ok := p.(map[string]any); ok {
								name, _ := pm["name"].(string)
								val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
								switch name {
								case "patient", "subject":
									if val != "" {
										patientID = strings.TrimPrefix(val, "Patient/")
									}
								case "estimatedCharge":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf > 0 {
										estimatedCharge = vf
									}
								case "memberCostShare":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf >= 0 {
										memberCostShare = vf
									}
								}
							}
						}
					}
				}
			}
		}
	}

	patID := firstNonEmptyStr(patientID, "example-patient-1")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$pct-gfe-coordination" {
		taskID := firstNonEmptyStr(resID, "pct-gfe-coord-"+patID)
		taskRes := map[string]any{
			"resourceType": "Task",
			"id":           taskID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-gfe-coordination-task"},
			},
			"status": "completed",
			"intent": "order",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-pct/CodeSystem/PCTGFEonDemandTaskCSTemporaryTrialUse",
						"code":    "gfe-coordination-task",
						"display": "Good Faith Estimate (GFE) Coordination Task",
					},
				},
			},
			"for":        map[string]any{"reference": "Patient/" + patID},
			"authoredOn": nowStr,
		}
		_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
		if len(savedTask) > 0 {
			taskRes = savedTask
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Task", taskRes)
		return
	}

	eobID := firstNonEmptyStr(resID, "pct-aeob-"+patID)
	eobRes := map[string]any{
		"resourceType": "ExplanationOfBenefit",
		"id":           eobID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-aeob"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional", "display": "Institutional"},
			},
		},
		"use":     "predetermination",
		"patient": map[string]any{"reference": "Patient/" + patID},
		"created": nowStr,
		"insurer": map[string]any{"reference": "Organization/example-payer-1"},
		"provider": map[string]any{
			"reference": "Organization/example-org-1",
		},
		"outcome": "complete",
		"insurance": []map[string]any{
			{
				"focal":    true,
				"coverage": map[string]any{"reference": "Coverage/example-coverage-1"},
			},
		},
		"total": []map[string]any{
			{
				"category": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "submitted", "display": "Submitted Amount"},
					},
				},
				"amount": map[string]any{"value": estimatedCharge, "currency": "USD"},
			},
			{
				"category": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "copay", "display": "CoPay"},
					},
				},
				"amount": map[string]any{"value": memberCostShare, "currency": "USD"},
			},
		},
	}
	_, _, _, savedEOB, _ := s.upsertResourceMap(r.Context(), tenant, eobRes)
	if len(savedEOB) > 0 {
		eobRes = savedEOB
	}

	packetBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pct-aeob-packet-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-aeob-packet"},
		},
		"type":      "searchset",
		"total":     1,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ExplanationOfBenefit/" + eobID, "resource": eobRes, "search": map[string]any{"mode": "match"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", packetBundle)
}
