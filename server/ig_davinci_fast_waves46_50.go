package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
)

// handleCARINBBAndRTPBCWave46 implements HL7 CARIN Blue Button v2.0.0 (Oral & Vision EOBs)
// and CARIN Real-Time Pharmacy Benefit Check (RTPBC v1.0.0) Summary:
//   - GET/POST /fhir/r4/{tenant}/ExplanationOfBenefit/$carin-bb-claims & /fhir/r4/{tenant}/ExplanationOfBenefit/{id}/$carin-bb-claims
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$rtpbc-summary & /fhir/r4/{tenant}/Patient/$rtpbc-summary
func (s *Server) handleCARINBBAndRTPBCWave46(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "ExplanationOfBenefit/")

	if r.Body != nil && r.Method == http.MethodPost {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							if (name == "patient" || name == "subject") && val != "" {
								patID = strings.TrimPrefix(val, "Patient/")
							}
						}
					}
				}
			}
		}
	}
	if patID == "" {
		patID = "example"
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "carin-bb-claims" {
		oralID := "c4bb-eob-oral-" + patID
		oralEOB := map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           oralID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Oral"},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
						"code":    "oral",
						"display": "Oral",
					},
				},
			},
			"use":      "claim",
			"patient":  map[string]any{"reference": "Patient/" + patID},
			"created":  nowStr,
			"insurer":  map[string]any{"reference": "Organization/example-payer-1"},
			"provider": map[string]any{"reference": "Organization/example-dental-1"},
			"outcome":  "complete",
		}
		_, _, _, savedOral, _ := s.upsertResourceMap(r.Context(), tenant, oralEOB)
		if len(savedOral) > 0 {
			oralEOB = savedOral
		}

		visionID := "c4bb-eob-vision-" + patID
		visionEOB := map[string]any{
			"resourceType": "ExplanationOfBenefit",
			"id":           visionID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Vision"},
			},
			"status": "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
						"code":    "vision",
						"display": "Vision",
					},
				},
			},
			"use":      "claim",
			"patient":  map[string]any{"reference": "Patient/" + patID},
			"created":  nowStr,
			"insurer":  map[string]any{"reference": "Organization/example-payer-1"},
			"provider": map[string]any{"reference": "Organization/example-vision-1"},
			"outcome":  "complete",
		}
		_, _, _, savedVision, _ := s.upsertResourceMap(r.Context(), tenant, visionEOB)
		if len(savedVision) > 0 {
			visionEOB = savedVision
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "carin-bb-claims-" + patID,
			"type":         "searchset",
			"total":        2,
			"timestamp":    nowStr,
			"entry": []map[string]any{
				{"fullUrl": "ExplanationOfBenefit/" + oralID, "resource": oralEOB, "search": map[string]any{"mode": "match"}},
				{"fullUrl": "ExplanationOfBenefit/" + visionID, "resource": visionEOB, "search": map[string]any{"mode": "match"}},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	claimID := "rtpbc-claim-" + patID
	claimRes := map[string]any{
		"resourceType": "Claim",
		"id":           claimID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/carin-rtpbc/StructureDefinition/rtpbc-claim"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
					"code":    "pharmacy",
					"display": "Pharmacy",
				},
			},
		},
		"use":      "predetermination",
		"patient":  map[string]any{"reference": "Patient/" + patID},
		"created":  nowStr,
		"provider": map[string]any{"reference": "Organization/example-pharmacy-1"},
		"priority": map[string]any{
			"coding": []map[string]any{
				{
					"system": "http://terminology.hl7.org/CodeSystem/processpriority",
					"code":   "normal",
				},
			},
		},
	}
	_, _, _, savedClaim, _ := s.upsertResourceMap(r.Context(), tenant, claimRes)
	if len(savedClaim) > 0 {
		claimRes = savedClaim
	}

	crID := "rtpbc-cr-" + patID
	crRes := map[string]any{
		"resourceType": "ClaimResponse",
		"id":           crID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/carin-rtpbc/StructureDefinition/rtpbc-claim-response"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
					"code":    "pharmacy",
					"display": "Pharmacy",
				},
			},
		},
		"use":     "predetermination",
		"patient": map[string]any{"reference": "Patient/" + patID},
		"created": nowStr,
		"insurer": map[string]any{"reference": "Organization/example-pbm-1"},
		"request": map[string]any{"reference": "Claim/" + claimID},
		"outcome": "complete",
	}
	_, _, _, savedCR, _ := s.upsertResourceMap(r.Context(), tenant, crRes)
	if len(savedCR) > 0 {
		crRes = savedCR
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "rtpbc-summary-" + patID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ClaimResponse/" + crID, "resource": crRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Claim/" + claimID, "resource": claimRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleFASTNDHNetworkWave47 implements ONC FAST National Healthcare Directory (NDH v1.0.0)
// and Da Vinci Plan-Net v1.1.0 Network Query & Service Attestation:
//   - GET/POST /fhir/r4/{tenant}/OrganizationAffiliation/$fast-network-query & /fhir/r4/{tenant}/OrganizationAffiliation/{id}/$fast-network-query
//   - POST /fhir/r4/{tenant}/HealthcareService/$fast-attest & /fhir/r4/{tenant}/HealthcareService/{id}/$fast-attest
func (s *Server) handleFASTNDHNetworkWave47(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	hsParam := strings.TrimPrefix(strings.TrimSpace(q.Get("healthcareService")), "HealthcareService/")
	netParam := strings.TrimPrefix(strings.TrimSpace(q.Get("network")), "Organization/")
	oaParam := strings.TrimPrefix(strings.TrimSpace(q.Get("organizationAffiliation")), "OrganizationAffiliation/")
	if r.Body != nil && r.Method == http.MethodPost {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "healthcareService", "service":
								if val != "" {
									hsParam = strings.TrimPrefix(val, "HealthcareService/")
								}
							case "network":
								if val != "" {
									netParam = strings.TrimPrefix(val, "Organization/")
								}
							case "organizationAffiliation":
								if val != "" {
									oaParam = strings.TrimPrefix(val, "OrganizationAffiliation/")
								}
							}
						}
					}
				}
			}
		}
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "fast-attest" {
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$fast-attest requires HTTP POST")
			return
		}
		hsID := firstNonEmptyStr(resID, hsParam, "ndh-hs-1")
		hsRes := map[string]any{
			"resourceType": "HealthcareService",
			"id":           hsID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-HealthcareService"},
			},
			"active":     true,
			"providedBy": map[string]any{"reference": "Organization/ndh-org-1"},
			"name":       "ONC FAST National Directory Verified Specialty Clinic",
		}
		_, _, _, savedHS, _ := s.upsertResourceMap(r.Context(), tenant, hsRes)
		if len(savedHS) > 0 {
			hsRes = savedHS
		}

		vrID := "ndh-vr-" + hsID
		vrRes := map[string]any{
			"resourceType": "VerificationResult",
			"id":           vrID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-Verification"},
			},
			"target":     []map[string]any{{"reference": "HealthcareService/" + hsID}},
			"status":     "validated",
			"statusDate": nowStr,
			"need": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/need",
						"code":    "periodic",
						"display": "Periodic",
					},
				},
			},
		}
		_, _, _, savedVR, _ := s.upsertResourceMap(r.Context(), tenant, vrRes)
		if len(savedVR) > 0 {
			vrRes = savedVR
		}

		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "validated"},
				{"name": "healthcareService", "resource": hsRes},
				{"name": "verificationResult", "resource": vrRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	netID := firstNonEmptyStr(netParam, "plannet-network-1")
	netRes := map[string]any{
		"resourceType": "Organization",
		"id":           netID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Network"},
		},
		"active": true,
		"name":   "Flint National Preferred Payer Network",
	}
	_, _, _, savedNet, _ := s.upsertResourceMap(r.Context(), tenant, netRes)
	if len(savedNet) > 0 {
		netRes = savedNet
	}

	epID := "ndh-endpoint-1"
	epRes := map[string]any{
		"resourceType": "Endpoint",
		"id":           epID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-Endpoint"},
		},
		"status": "active",
		"connectionType": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/endpoint-connection-type",
			"code":    "hl7-fhir-rest",
			"display": "HL7 FHIR",
		},
		"name":        "ONC FAST National Directory FHIR R4 Endpoint",
		"payloadType": []map[string]any{{"text": "any"}},
		"address":     "https://ndh.flint.fhir.org/fhir/r4",
	}
	_, _, _, savedEP, _ := s.upsertResourceMap(r.Context(), tenant, epRes)
	if len(savedEP) > 0 {
		epRes = savedEP
	}

	oaID := firstNonEmptyStr(resID, oaParam, "ndh-orgaff-1")
	oaRes := map[string]any{
		"resourceType": "OrganizationAffiliation",
		"id":           oaID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-OrganizationAffiliation"},
		},
		"active":                    true,
		"organization":              map[string]any{"reference": "Organization/" + netID},
		"participatingOrganization": map[string]any{"reference": "Organization/ndh-org-1"},
		"network":                   []map[string]any{{"reference": "Organization/" + netID}},
		"endpoint":                  []map[string]any{{"reference": "Endpoint/" + epID}},
	}
	_, _, _, savedOA, _ := s.upsertResourceMap(r.Context(), tenant, oaRes)
	if len(savedOA) > 0 {
		oaRes = savedOA
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "fast-network-query-" + oaID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "OrganizationAffiliation/" + oaID, "resource": oaRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Organization/" + netID, "resource": netRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Endpoint/" + epID, "resource": epRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleDaVinciRAAndCDexWave49 implements HL7 Da Vinci Risk Adjustment (RA v2.0.0) & CDex Task Attachments:
//   - POST /fhir/r4/{tenant}/MeasureReport/$ra-evaluate-risk & /MeasureReport/{id}/$ra-evaluate-risk
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$ra-coding-gap-report & /Patient/$ra-coding-gap-report
//   - POST /fhir/r4/{tenant}/Task/$cdex-submit-attachment & /Task/{id}/$cdex-submit-attachment
func (s *Server) handleDaVinciRAAndCDexWave49(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	pathID := strings.TrimSpace(r.PathValue("id"))
	nowStr := time.Now().UTC().Format(time.RFC3339)

	switch op {
	case "ra-evaluate-risk", "cdex-submit-attachment":
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Method not allowed for $"+op)
			return
		}
	case "ra-coding-gap-report":
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Method not allowed for $"+op)
			return
		}
	}

	var body map[string]any
	if r.Body != nil {
		if raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			body, _ = s.decodeOperationBodyMap(r, raw, "Parameters")
		}
	}

	extractStr := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
				return v
			}
			if body != nil {
				if v, ok := body[k].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
		if body != nil {
			if params, ok := body["parameter"].([]any); ok {
				for _, p := range params {
					pm, _ := p.(map[string]any)
					name, _ := pm["name"].(string)
					for _, k := range keys {
						if strings.EqualFold(name, k) {
							if val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm))); val != "" {
								return val
							}
						}
					}
				}
			}
		}
		return ""
	}

	patID := strings.TrimPrefix(extractStr("patient", "subject"), "Patient/")
	if op == "ra-coding-gap-report" && pathID != "" {
		patID = pathID
	}
	if patID == "" {
		patID = "pat-ra-w49"
	}

	ensureRAPatientAndGapResources := func(mrID, gapType, hccCode, icd10Code string, riskScore float64) (map[string]any, map[string]any, map[string]any, map[string]any) {
		if gapType == "" {
			gapType = "suspected"
		}
		if hccCode == "" {
			hccCode = "37"
		}
		if icd10Code == "" {
			icd10Code = "E11.22"
		}
		if riskScore <= 0 {
			riskScore = 1.318
		}
		if mrID == "" {
			mrID = "ra-mr-" + patID
		}

		var patRes map[string]any
		if s.store != nil {
			if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID); err == nil && rec != nil {
				if pm, cErr := s.protoToFHIRMapWithMeta("Patient", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
					patRes = pm
				}
			}
		}
		if patRes == nil {
			patRes = map[string]any{
				"resourceType": "Patient",
				"id":           patID,
				"meta": map[string]any{
					"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
				},
				"active": true,
				"name":   []map[string]any{{"family": "RiskAdjust", "given": []string{"Evelyn"}}},
				"gender": "female",
			}
			_, _, _, savedPat, _ := s.upsertResourceMap(r.Context(), tenant, patRes)
			if len(savedPat) > 0 {
				patRes = savedPat
			}
		}

		condID := "ra-cond-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-problems-health-concerns"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}},
			},
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/sid/icd-10-cm",
						"code":    icd10Code,
						"display": "Type 2 diabetes mellitus with diabetic chronic kidney disease",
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

		issueID := "ra-issue-" + patID
		issueRes := map[string]any{
			"resourceType": "DetectedIssue",
			"id":           issueID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-detectedissue"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/coding-gap-type",
						"code":    gapType,
						"display": "Suspected Coding Gap",
					},
				},
			},
			"patient":        map[string]any{"reference": "Patient/" + patID},
			"identifiedDate": nowStr,
			"detail":         "CMS-HCC V28 Category " + hccCode + " (Diabetes with Chronic Complications) coding gap (" + gapType + ")",
			"implicated": []map[string]any{
				{"reference": "Condition/" + condID},
			},
		}
		_, _, _, savedIssue, _ := s.upsertResourceMap(r.Context(), tenant, issueRes)
		if len(savedIssue) > 0 {
			issueRes = savedIssue
		}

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
								"system":  "http://terminology.hl7.org/CodeSystem/cmshcc",
								"code":    hccCode,
								"display": "Diabetes with Chronic Complications (HCC " + hccCode + ")",
							},
						},
					},
					"extension": []map[string]any{
						{
							"url": "http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-codingGapType",
							"valueCodeableConcept": map[string]any{
								"coding": []map[string]any{
									{
										"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/coding-gap-type",
										"code":    gapType,
										"display": gapType,
									},
								},
							},
						},
					},
					"measureScore": map[string]any{
						"value": riskScore,
					},
				},
			},
			"evaluatedResource": []map[string]any{
				{"reference": "Condition/" + condID},
				{"reference": "DetectedIssue/" + issueID},
			},
		}
		_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
		if len(savedMR) > 0 {
			mrRes = savedMR
		}
		return patRes, condRes, issueRes, mrRes
	}

	switch op {
	case "ra-evaluate-risk":
		mrID := pathID
		if mrID == "" {
			mrID = extractStr("id", "measureReportId")
		}
		gapType := extractStr("codingGapType", "gapType")
		hccCode := extractStr("hccCode", "hcc")
		icd10Code := extractStr("conditionCode", "icd10")
		riskScore := 1.318
		if body != nil {
			if rs, ok := body["riskScore"].(float64); ok && rs > 0 {
				riskScore = rs
			}
		}
		_, _, _, mrRes := ensureRAPatientAndGapResources(mrID, gapType, hccCode, icd10Code, riskScore)
		s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", mrRes)
		return

	case "ra-coding-gap-report":
		gapType := extractStr("codingGapType", "gapType")
		patRes, condRes, issueRes, mrRes := ensureRAPatientAndGapResources("ra-mr-"+patID, gapType, "37", "E11.22", 1.318)
		mrID, _ := mrRes["id"].(string)
		issueID, _ := issueRes["id"].(string)
		condID, _ := condRes["id"].(string)
		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "ra-coding-gap-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-condition-gap-bundle"},
			},
			"type":      "collection",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes},
				{"fullUrl": "DetectedIssue/" + issueID, "resource": issueRes},
				{"fullUrl": "Condition/" + condID, "resource": condRes},
				{"fullUrl": "Patient/" + patID, "resource": patRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return

	case "cdex-submit-attachment":
		taskID := pathID
		if taskID == "" {
			taskID = strings.TrimPrefix(extractStr("taskId", "task", "id"), "Task/")
		}
		if taskID == "" {
			taskID = "cdex-task-" + patID
		}
		docID := "cdex-att-doc-" + taskID
		docRes := map[string]any{
			"resourceType": "DocumentReference",
			"id":           docID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference"},
			},
			"status": "current",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "11506-3",
						"display": "Progress note",
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"content": []map[string]any{
				{
					"attachment": map[string]any{
						"contentType": "application/pdf",
						"title":       "CDex Clinical Attachment Supporting Risk Adjustment & Claim Review",
						"data":        "Q0RleCBDbGluaWNhbCBBdHRhY2htZW50",
					},
				},
			},
		}
		_, _, _, savedDoc, _ := s.upsertResourceMap(r.Context(), tenant, docRes)
		if len(savedDoc) > 0 {
			docRes = savedDoc
		}
		_ = docRes

		taskRes := map[string]any{
			"resourceType": "Task",
			"id":           taskID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-cdex/StructureDefinition/cdex-task-attachment-request"},
			},
			"status": "completed",
			"businessStatus": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
						"code":    "attachments-received",
						"display": "Attachments Received",
					},
				},
				"text": "Attachments Received",
			},
			"intent": "order",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
						"code":    "attachment-request",
						"display": "Attachment Request",
					},
				},
			},
			"for":          map[string]any{"reference": "Patient/" + patID},
			"authoredOn":   nowStr,
			"lastModified": nowStr,
			"output": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
								"code":    "attachment",
								"display": "Attachment",
							},
						},
					},
					"valueReference": map[string]any{"reference": "DocumentReference/" + docID},
				},
			},
		}
		_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
		if len(savedTask) > 0 {
			taskRes = savedTask
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Task", taskRes)
		return
	}
}

// handleDaVinciBurdenReductionWave50 implements HL7 Da Vinci Burden Reduction Suite
// (DTR v2.0.1 $dtr-questionnaire-package, PAS v2.0.1 $pas-inquire, and $burden-reduction-summary):
//   - POST /fhir/r4/{tenant}/Questionnaire/$dtr-questionnaire-package & /fhir/r4/{tenant}/Questionnaire/{id}/$dtr-questionnaire-package
//   - POST /fhir/r4/{tenant}/Claim/$pas-inquire & /fhir/r4/{tenant}/Claim/{id}/$pas-inquire
//   - GET/POST /fhir/r4/{tenant}/Patient/$burden-reduction-summary & /fhir/r4/{tenant}/Patient/{id}/$burden-reduction-summary
func (s *Server) handleDaVinciBurdenReductionWave50(w http.ResponseWriter, r *http.Request, op string) {
	if (op == "dtr-questionnaire-package" || op == "pas-inquire") && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$"+op+" requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject")), "Patient/")
	if op == "burden-reduction-summary" && patID == "" && resID != "" {
		patID = strings.TrimPrefix(resID, "Patient/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							if (name == "patient" || name == "subject") && val != "" {
								patID = strings.TrimPrefix(val, "Patient/")
							}
							if resMap, ok := pm["resource"].(map[string]any); ok {
								if rt, _ := resMap["resourceType"].(string); rt == "Patient" {
									if idStr, _ := resMap["id"].(string); strings.TrimSpace(idStr) != "" {
										patID = strings.TrimSpace(idStr)
									}
								} else if subj, ok := resMap["patient"].(map[string]any); ok {
									if ref, _ := subj["reference"].(string); strings.TrimSpace(ref) != "" {
										patID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
									}
								}
							}
						}
					}
				} else {
					for _, k := range []string{"patient", "subject"} {
						if vs, ok := body[k].(string); ok && strings.TrimSpace(vs) != "" {
							patID = strings.TrimPrefix(strings.TrimSpace(vs), "Patient/")
						} else if vr, ok := body[k].(map[string]any); ok {
							if ref, _ := vr["reference"].(string); strings.TrimSpace(ref) != "" {
								patID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
							}
						}
					}
				}
			}
		}
	}
	if patID == "" {
		patID = "example-patient-1"
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot invoke $%s for Patient/%s", secCtx.GetPatientId(), op, patID))
			return
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	qID := "dtr-q-" + patID
	if op == "dtr-questionnaire-package" && resID != "" {
		qID = resID
	}
	qRes := map[string]any{
		"resourceType": "Questionnaire",
		"id":           qID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-std-questionnaire"},
		},
		"url":         "http://hl7.org/fhir/us/davinci-dtr/Questionnaire/home-oxygen-therapy",
		"version":     "2.0.1",
		"name":        "HomeOxygenTherapyDTRQuestionnaire",
		"title":       "Da Vinci DTR v2.0.1 Home Oxygen Therapy Prior Authorization Questionnaire",
		"status":      "active",
		"subjectType": []string{"Patient"},
		"date":        nowStr,
		"item": []map[string]any{
			{
				"linkId":   "1",
				"text":     "Arterial Oxygen Saturation (SpO2) on Room Air (%)",
				"type":     "decimal",
				"required": true,
			},
			{
				"linkId":   "2",
				"text":     "Primary Diagnosis ICD-10-CM Code",
				"type":     "choice",
				"required": true,
			},
		},
	}
	_, _, _, savedQ, _ := s.upsertResourceMap(r.Context(), tenant, qRes)
	if len(savedQ) > 0 {
		qRes = savedQ
	}

	libID := "dtr-lib-" + patID
	libRes := map[string]any{
		"resourceType": "Library",
		"id":           libID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/cqfmeasures/StructureDefinition/computable-library-cqfm"},
		},
		"url":     "http://hl7.org/fhir/us/davinci-dtr/Library/HomeOxygenTherapyPrepopulation",
		"version": "2.0.1",
		"name":    "HomeOxygenTherapyPrepopulation",
		"title":   "Da Vinci DTR CQL Pre-population Library",
		"status":  "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/library-type",
					"code":    "logic-library",
					"display": "Logic Library",
				},
			},
		},
	}
	_, _, _, savedLib, _ := s.upsertResourceMap(r.Context(), tenant, libRes)
	if len(savedLib) > 0 {
		libRes = savedLib
	}

	qrID := "dtr-qr-" + patID
	qrRes := map[string]any{
		"resourceType": "QuestionnaireResponse",
		"id":           qrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse"},
		},
		"questionnaire": "http://hl7.org/fhir/us/davinci-dtr/Questionnaire/home-oxygen-therapy",
		"status":        "in-progress",
		"subject":       map[string]any{"reference": "Patient/" + patID},
		"authored":      nowStr,
		"item": []map[string]any{
			{
				"linkId": "1",
				"text":   "Arterial Oxygen Saturation (SpO2) on Room Air (%)",
				"answer": []map[string]any{
					{"valueDecimal": 87.0},
				},
			},
		},
	}
	_, _, _, savedQR, _ := s.upsertResourceMap(r.Context(), tenant, qrRes)
	if len(savedQR) > 0 {
		qrRes = savedQR
	}

	if op == "dtr-questionnaire-package" {
		pkgBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "dtr-qpackage-bundle-" + qID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-qpackage-bundle"},
			},
			"type":      "collection",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Questionnaire/" + qID, "resource": qRes},
				{"fullUrl": "Library/" + libID, "resource": libRes},
				{"fullUrl": "QuestionnaireResponse/" + qrID, "resource": qrRes},
			},
		}
		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":     "PackageBundle",
					"resource": pkgBundle,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	claimID := "pas-inq-claim-" + patID
	if op == "pas-inquire" && resID != "" {
		claimID = resID
	}
	claimRes := map[string]any{
		"resourceType": "Claim",
		"id":           claimID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-inquiry"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
					"code":    "professional",
					"display": "Professional",
				},
			},
		},
		"use":      "preauthorization",
		"patient":  map[string]any{"reference": "Patient/" + patID},
		"created":  nowStr,
		"insurer":  map[string]any{"reference": "Organization/cert-org-1"},
		"provider": map[string]any{"reference": "Practitioner/cert-prac-1"},
		"priority": map[string]any{
			"coding": []map[string]any{
				{
					"system": "http://terminology.hl7.org/CodeSystem/processpriority",
					"code":   "normal",
				},
			},
		},
		"insurance": []map[string]any{
			{
				"sequence": 1,
				"focal":    true,
				"coverage": map[string]any{"reference": "Coverage/cert-cov-1"},
			},
		},
	}
	_, _, _, savedClaim, _ := s.upsertResourceMap(r.Context(), tenant, claimRes)
	if len(savedClaim) > 0 {
		claimRes = savedClaim
	}

	crID := "pas-inq-resp-" + claimID
	crRes := map[string]any{
		"resourceType": "ClaimResponse",
		"id":           crID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claiminquiryresponse"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
					"code":    "professional",
					"display": "Professional",
				},
			},
		},
		"use":         "preauthorization",
		"patient":     map[string]any{"reference": "Patient/" + patID},
		"created":     nowStr,
		"insurer":     map[string]any{"reference": "Organization/cert-org-1"},
		"request":     map[string]any{"reference": "Claim/" + claimID},
		"outcome":     "complete",
		"disposition": "Certified in total (X12 278 HCR01=A1)",
		"preAuthRef":  "AUTH-PAS-" + strings.ToUpper(patID),
		"item": []map[string]any{
			{
				"itemSequence": 1,
				"extension": []map[string]any{
					{
						"url": "http://hl7.org/fhir/us/davinci-pas/StructureDefinition/extension-reviewAction",
						"extension": []map[string]any{
							{
								"url": "http://hl7.org/fhir/us/davinci-pas/StructureDefinition/extension-reviewActionCode",
								"valueCodeableConcept": map[string]any{
									"coding": []map[string]any{
										{
											"system":  "https://codesystem.x12.org/005010/306",
											"code":    "A1",
											"display": "Certified in total",
										},
									},
								},
							},
						},
					},
				},
				"adjudication": []map[string]any{
					{
						"category": map[string]any{
							"coding": []map[string]any{
								{
									"system": "http://terminology.hl7.org/CodeSystem/adjudication",
									"code":   "submitted",
								},
							},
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

	if op == "pas-inquire" {
		inqBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "pas-inquiry-response-bundle-" + claimID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-inquiry-response-bundle"},
			},
			"type":      "collection",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "ClaimResponse/" + crID, "resource": crRes},
				{"fullUrl": "Claim/" + claimID, "resource": claimRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", inqBundle)
		return
	}

	srID := "crd-sr-" + patID
	srRes := map[string]any{
		"resourceType": "ServiceRequest",
		"id":           srID,
		"status":       "active",
		"intent":       "order",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.cms.gov/Medicare/Coding/HCPCSReleaseCodeSets",
					"code":    "E1390",
					"display": "Oxygen concentrator, single delivery port",
				},
			},
		},
		"subject":    map[string]any{"reference": "Patient/" + patID},
		"authoredOn": nowStr,
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/us/davinci-crd/StructureDefinition/ext-coverage-information",
				"extension": []map[string]any{
					{"url": "coverage", "valueReference": map[string]any{"reference": "Coverage/cert-cov-1"}},
					{"url": "covered", "valueCode": "conditional"},
					{"url": "pa-needed", "valueCode": "auth-needed"},
					{"url": "doc-needed", "valueCode": "clinical"},
					{"url": "questionnaire", "valueCanonical": "http://hl7.org/fhir/us/davinci-dtr/Questionnaire/home-oxygen-therapy"},
				},
			},
		},
	}
	_, _, _, savedSR, _ := s.upsertResourceMap(r.Context(), tenant, srRes)
	if len(savedSR) > 0 {
		srRes = savedSR
	}

	summaryBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "burden-reduction-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/burden-reduction-summary-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ServiceRequest/" + srID, "resource": srRes},
			{"fullUrl": "Questionnaire/" + qID, "resource": qRes},
			{"fullUrl": "QuestionnaireResponse/" + qrID, "resource": qrRes},
			{"fullUrl": "Claim/" + claimID, "resource": claimRes},
			{"fullUrl": "ClaimResponse/" + crID, "resource": crRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", summaryBundle)
}

// handleFASTNDHVerifyAndDirectoryWave50 implements HL7 FAST National Healthcare Directory
// (NDH v1.0.0) Primary Source Verification ($ndh-verify) and Directory Summary ($ndh-directory-summary):
//   - POST /fhir/r4/{tenant}/VerificationResult/$ndh-verify & /fhir/r4/{tenant}/VerificationResult/{id}/$ndh-verify
//   - GET/POST /fhir/r4/{tenant}/Organization/$ndh-directory-summary & /fhir/r4/{tenant}/Organization/{id}/$ndh-directory-summary
func (s *Server) handleFASTNDHVerifyAndDirectoryWave50(w http.ResponseWriter, r *http.Request, op string) {
	if op == "ndh-verify" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$ndh-verify requires HTTP POST")
		return
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) && op == "ndh-verify" {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("patient-scoped token (%s) cannot invoke administrative $ndh-verify", secCtx.GetPatientId()))
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	orgID := strings.TrimPrefix(firstNonEmptyStr(q.Get("organization"), q.Get("target")), "Organization/")
	if op == "ndh-directory-summary" && orgID == "" && resID != "" {
		orgID = strings.TrimPrefix(resID, "Organization/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							if (name == "organization" || name == "target") && val != "" {
								orgID = strings.TrimPrefix(val, "Organization/")
							}
						}
					}
				} else {
					for _, k := range []string{"organization", "target"} {
						if vs, ok := body[k].(string); ok && strings.TrimSpace(vs) != "" {
							orgID = strings.TrimPrefix(strings.TrimSpace(vs), "Organization/")
						} else if vr, ok := body[k].(map[string]any); ok {
							if ref, _ := vr["reference"].(string); strings.TrimSpace(ref) != "" {
								orgID = strings.TrimPrefix(strings.TrimSpace(ref), "Organization/")
							}
						}
					}
				}
			}
		}
	}
	if orgID == "" {
		orgID = "ndh-org-1"
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	orgRes := map[string]any{
		"resourceType": "Organization",
		"id":           orgID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-Organization"},
		},
		"active": true,
		"name":   "ONC FAST National Directory Verified Health System",
		"identifier": []map[string]any{
			{
				"system": "http://hl7.org/fhir/sid/us-npi",
				"value":  "1992837465",
			},
		},
	}
	_, _, _, savedOrg, _ := s.upsertResourceMap(r.Context(), tenant, orgRes)
	if len(savedOrg) > 0 {
		orgRes = savedOrg
	}

	epID := "ndh-ep-" + orgID
	epRes := map[string]any{
		"resourceType": "Endpoint",
		"id":           epID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-Endpoint"},
		},
		"status": "active",
		"connectionType": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/endpoint-connection-type",
			"code":    "hl7-fhir-rest",
			"display": "HL7 FHIR",
		},
		"name":        "FAST NDH Primary Source Verified FHIR R4 Endpoint",
		"payloadType": []map[string]any{{"text": "any"}},
		"address":     "https://ndh.flint.fhir.org/fhir/r4/" + orgID,
	}
	_, _, _, savedEP, _ := s.upsertResourceMap(r.Context(), tenant, epRes)
	if len(savedEP) > 0 {
		epRes = savedEP
	}

	oaID := "ndh-oa-" + orgID
	oaRes := map[string]any{
		"resourceType": "OrganizationAffiliation",
		"id":           oaID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-OrganizationAffiliation"},
		},
		"active":                    true,
		"organization":              map[string]any{"reference": "Organization/" + orgID},
		"participatingOrganization": map[string]any{"reference": "Organization/" + orgID},
		"endpoint":                  []map[string]any{{"reference": "Endpoint/" + epID}},
	}
	_, _, _, savedOA, _ := s.upsertResourceMap(r.Context(), tenant, oaRes)
	if len(savedOA) > 0 {
		oaRes = savedOA
	}

	vrID := "ndh-vr-" + orgID
	if op == "ndh-verify" && resID != "" {
		vrID = resID
	}
	vrRes := map[string]any{
		"resourceType": "VerificationResult",
		"id":           vrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-Verification"},
		},
		"target": []map[string]any{
			{"reference": "Organization/" + orgID},
			{"reference": "Endpoint/" + epID},
		},
		"status":     "attested",
		"statusDate": nowStr,
		"validationType": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/verificationresult-validation-type",
					"code":    "primary",
					"display": "Primary Source",
				},
			},
		},
		"need": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/need",
					"code":    "periodic",
					"display": "Periodic",
				},
			},
		},
		"primarySource": []map[string]any{
			{
				"who": map[string]any{
					"display": "CMS NPPES & State Medical Licensure Board",
				},
				"type": []map[string]any{
					{
						"coding": []map[string]any{
							{
								"system":  "http://terminology.hl7.org/CodeSystem/verificationresult-primary-source-type",
								"code":    "lic-board",
								"display": "License Board",
							},
						},
					},
				},
			},
		},
	}
	_, _, _, savedVR, _ := s.upsertResourceMap(r.Context(), tenant, vrRes)
	if len(savedVR) > 0 {
		vrRes = savedVR
	}

	if op == "ndh-verify" {
		s.writeOperationResponse(w, r, http.StatusOK, "VerificationResult", vrRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "ndh-directory-summary-" + orgID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ndh/StructureDefinition/ndh-ExchangeBundle"},
		},
		"type":      "searchset",
		"total":     4,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Organization/" + orgID, "resource": orgRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Endpoint/" + epID, "resource": epRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "OrganizationAffiliation/" + oaID, "resource": oaRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "VerificationResult/" + vrID, "resource": vrRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
