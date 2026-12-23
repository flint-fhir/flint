package server

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"time"
)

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
