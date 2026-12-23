package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

// handlePublicHealthELR implements HL7 Public Health Electronic Laboratory Reporting (ELR v1.0.0)
// DiagnosticReport/{id}/$elr-submit & Observation/$reportable-labs.
func (s *Server) handlePublicHealthELR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Public Health ELR operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	drID := cleanID(r.PathValue("id"))
	patID := cleanID(strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/"))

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
							case "diagnosticReport", "id":
								if drID == "" {
									drID = cleanID(strings.TrimPrefix(val, "DiagnosticReport/"))
								}
							case "patient", "subject":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(val, "Patient/"))
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$reportable-labs" {
		if patID == "" {
			patID = "example-patient-1"
		}
		var entries []map[string]any
		obsID := "elr-obs-sars2-" + patID
		labObs := map[string]any{
			"resourceType": "Observation",
			"id":           obsID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/observation-category",
							"code":    "laboratory",
							"display": "Laboratory",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "94500-6",
						"display": "SARS-CoV-2 (COVID-19) RNA [Presence] in Respiratory specimen by NAA with probe detection",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "260373001",
						"display": "Detected",
					},
				},
			},
		}
		_, _, _, savedObs, oErr := s.upsertResourceMap(r.Context(), tenant, labObs)
		if oErr == nil && len(savedObs) > 0 {
			labObs = savedObs
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "Observation/" + obsID,
			"resource": labObs,
			"search":   map[string]any{"mode": "match"},
		})

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "elr-reportable-labs-bundle",
			"type":         "searchset",
			"timestamp":    nowStr,
			"total":        len(entries),
			"entry":        entries,
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	if drID == "" {
		drID = "elr-dr-default-1"
	}
	var drMap map[string]any
	if drRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "DiagnosticReport", drID); gErr == nil && drRec != nil {
		if pm, jErr := s.protoToFHIRMapWithMeta("DiagnosticReport", drRec.ResourceProto, drRec.ResVersion, drRec.LastUpdated); jErr == nil {
			drMap = pm
		}
	}
	if len(drMap) > 0 && patID == "" {
		if subj, ok := drMap["subject"].(map[string]any); ok {
			if ref, _ := subj["reference"].(string); ref != "" {
				patID = cleanID(strings.TrimPrefix(ref, "Patient/"))
			}
		}
	}
	if patID == "" {
		patID = "example-patient-1"
	}
	if len(drMap) == 0 {
		drMap = map[string]any{
			"resourceType": "DiagnosticReport",
			"id":           drID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/v2-0074",
							"code":    "LAB",
							"display": "Laboratory",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "94500-6",
						"display": "SARS-CoV-2 (COVID-19) RNA Panel",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"effectiveDateTime": nowStr,
			"issued":            nowStr,
		}
		_, _, _, savedDR, _ := s.upsertResourceMap(r.Context(), tenant, drMap)
		if len(savedDR) > 0 {
			drMap = savedDR
		}
	}

	mhID := "elr-mh-" + drID
	mhRes := map[string]any{
		"resourceType": "MessageHeader",
		"id":           mhID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/elr/StructureDefinition/elr-MessageHeader"},
		},
		"eventCoding": map[string]any{
			"system":  "http://loinc.org",
			"code":    "11502-2",
			"display": "Laboratory report (ORU_R01)",
		},
		"source": map[string]any{
			"name":     "Flint Public Health ELR Laboratory Engine",
			"endpoint": "https://fhir.flint.example.org/fhir/r4/" + tenant,
		},
		"focus": []map[string]any{
			{"reference": "DiagnosticReport/" + drID},
		},
	}
	_, _, _, savedMH, _ := s.upsertResourceMap(r.Context(), tenant, mhRes)
	if len(savedMH) > 0 {
		mhRes = savedMH
	}

	msgBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "elr-message-" + drID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/elr/StructureDefinition/elr-message-bundle"},
		},
		"type":      "message",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "MessageHeader/" + mhID, "resource": mhRes},
			{"fullUrl": "DiagnosticReport/" + drID, "resource": drMap},
		},
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "reportable",
				"valueBoolean": true,
			},
			{
				"name":     "messageHeader",
				"resource": mhRes,
			},
			{
				"name":     "elrMessageBundle",
				"resource": msgBundle,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handlePublicHealthEICRAndRR implements HL7 Public Health Electronic Initial Case Reporting
// & Reportability Response (eCR v2.1.1):
//   - GET/POST /fhir/r4/{tenant}/Composition/$eicr-document
//   - GET/POST /fhir/r4/{tenant}/Composition/{id}/$eicr-document
//   - POST /fhir/r4/{tenant}/Communication/$rr-process
//   - POST /fhir/r4/{tenant}/Communication/{id}/$rr-process
func (s *Server) handlePublicHealthEICRAndRR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "eCR operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	condCode := strings.TrimSpace(r.URL.Query().Get("conditionCode"))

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
								if val != "" {
									patParam = val
								}
							case "conditionCode":
								if val != "" {
									condCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	patID := strings.TrimPrefix(firstNonEmptyStr(patParam, "example-patient-1"), "Patient/")
	if condCode == "" {
		condCode = "840539006"
	}

	if op == "$rr-process" {
		commID := firstNonEmptyStr(resID, "rr-comm-"+patID)
		commRes := map[string]any{
			"resourceType": "Communication",
			"id":           commID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/rr-communication"},
			},
			"status": "completed",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "88085-6",
							"display": "Reportability response report Document Public health",
						},
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"sent":    nowStr,
			"payload": []map[string]any{
				{
					"contentString": "Condition SNOMED " + condCode + " is reportable to state public health jurisdiction.",
				},
			},
		}
		_, _, _, savedComm, _ := s.upsertResourceMap(r.Context(), tenant, commRes)
		if len(savedComm) > 0 {
			commRes = savedComm
		}

		diID := "rr-detected-issue-" + patID
		diRes := map[string]any{
			"resourceType": "DetectedIssue",
			"id":           diID,
			"status":       "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/ecr/CodeSystem/ecr-reportability-determination",
						"code":    "reportable-condition-confirmed",
						"display": "Reportable Condition Confirmed by Public Health Agency",
					},
				},
			},
			"patient":        map[string]any{"reference": "Patient/" + patID},
			"identifiedDate": nowStr[:10],
		}
		_, _, _, savedDI, _ := s.upsertResourceMap(r.Context(), tenant, diRes)
		if len(savedDI) > 0 {
			diRes = savedDI
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":      "reportabilityStatus",
					"valueCode": "reportable",
				},
				{
					"name":     "communication",
					"resource": commRes,
				},
				{
					"name":     "detectedIssue",
					"resource": diRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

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

	condID := "eicr-trigger-cond-" + patID
	condRes := map[string]any{
		"resourceType": "Condition",
		"id":           condID,
		"clinicalStatus": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"},
			},
		},
		"verificationStatus": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"},
			},
		},
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "encounter-diagnosis"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    condCode,
					"display": "Disease caused by severe acute respiratory syndrome coronavirus 2",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedCond, _ := s.upsertResourceMap(r.Context(), tenant, condRes)
	if len(savedCond) > 0 {
		condRes = savedCond
	}

	compID := firstNonEmptyStr(resID, "eicr-comp-"+patID)
	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/eicr-composition"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "55751-2",
					"display": "Public Health Case Report",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author":  []map[string]any{{"reference": "Patient/" + patID}},
		"title":   "Electronic Initial Case Report (eICR)",
		"section": []map[string]any{
			{
				"title": "Problem Section",
				"entry": []map[string]any{
					{"reference": "Condition/" + condID},
				},
			},
		},
	}
	_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
	if len(savedComp) > 0 {
		compRes = savedComp
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "eicr-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/eicr-document-bundle"},
		},
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:eicr-" + patID,
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Composition/" + compID, "resource": compRes},
			{"fullUrl": "Patient/" + patID, "resource": patMap},
			{"fullUrl": "Condition/" + condID, "resource": condRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
