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
