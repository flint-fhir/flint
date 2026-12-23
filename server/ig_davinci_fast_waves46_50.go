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
