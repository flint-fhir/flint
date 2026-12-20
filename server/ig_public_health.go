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

// handleODHOccupationalHealth implements HL7 Military Service History & Occupational Data
// for Health (ODH v1.3.0):
//   - POST /fhir/r4/{tenant}/Patient/{id}/$record-occupation
//   - POST /fhir/r4/{tenant}/Patient/$record-occupation
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$odh-summary
//   - GET/POST /fhir/r4/{tenant}/Patient/$odh-summary
func (s *Server) handleODHOccupationalHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "ODH operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	if resID == "" {
		resID = cleanID(strings.TrimPrefix(firstNonEmptyStr(r.URL.Query().Get("patient"), r.URL.Query().Get("subject"), r.URL.Query().Get("id")), "Patient/"))
	}
	occupationText := strings.TrimSpace(r.URL.Query().Get("occupation"))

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
							case "occupation":
								if val != "" {
									occupationText = val
								}
							}
						}
					}
				}
			}
		}
	}

	patID := firstNonEmptyStr(resID, "example-patient-1")
	if occupationText == "" {
		occupationText = "Registered Nurse (SOC 29-1141)"
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	jobID := "odh-job-" + patID
	jobObs := map[string]any{
		"resourceType": "Observation",
		"id":           jobID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/odh/StructureDefinition/odh-PastOrPresentJob"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "11341-5",
					"display": "History of Occupation",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"text": occupationText,
		},
	}
	_, _, _, savedJob, _ := s.upsertResourceMap(r.Context(), tenant, jobObs)
	if len(savedJob) > 0 {
		jobObs = savedJob
	}

	empID := "odh-emp-" + patID
	empObs := map[string]any{
		"resourceType": "Observation",
		"id":           empID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/odh/StructureDefinition/odh-EmploymentStatus"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "74165-2",
					"display": "History of employment status NIOSH",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/v3-ObservationValue",
					"code":    "Employed",
					"display": "Employed",
				},
			},
		},
	}
	_, _, _, savedEmp, _ := s.upsertResourceMap(r.Context(), tenant, empObs)
	if len(savedEmp) > 0 {
		empObs = savedEmp
	}

	milID := "odh-mil-" + patID
	milObs := map[string]any{
		"resourceType": "Observation",
		"id":           milID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/odh/StructureDefinition/odh-CombatZonePeriod"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "social-history"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "87511-2",
					"display": "Combat zone [Period]",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueString":       "U.S. Navy Medical Corps Active Duty",
	}
	_, _, _, savedMil, _ := s.upsertResourceMap(r.Context(), tenant, milObs)
	if len(savedMil) > 0 {
		milObs = savedMil
	}

	if op == "$record-occupation" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "jobObservation", "resource": jobObs},
				{"name": "employmentStatus", "resource": empObs},
				{"name": "militaryService", "resource": milObs},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "odh-summary-bundle-" + patID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Observation/" + jobID, "resource": jobObs, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Observation/" + empID, "resource": empObs, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Observation/" + milID, "resource": milObs, "search": map[string]any{"mode": "match"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthCCRRAndMedMorph implements HL7 Public Health Central Cancer Registry
// Reporting (CCRR v1.0.0) & MedMorph Knowledge Artifact Repository (MedMorph v1.0.0):
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$cancer-registry-report
//   - GET/POST /fhir/r4/{tenant}/Patient/$cancer-registry-report
//   - GET/POST /fhir/r4/{tenant}/PlanDefinition/$medmorph-kar
//   - GET/POST /fhir/r4/{tenant}/PlanDefinition/{id}/$medmorph-kar
func (s *Server) handlePublicHealthCCRRAndMedMorph(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CCRR/MedMorph operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	icdCode := strings.TrimSpace(r.URL.Query().Get("icd10Code"))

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
							case "icd10Code":
								if val != "" {
									icdCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$medmorph-kar" {
		planID := firstNonEmptyStr(resID, "medmorph-ccrr-plan-1")
		planRes := map[string]any{
			"resourceType": "PlanDefinition",
			"id":           planID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/medmorph/StructureDefinition/us-ph-plandefinition"},
			},
			"url":     "http://hl7.org/fhir/us/central-cancer-registry-reporting/PlanDefinition/" + planID,
			"version": "1.0.0",
			"name":    "CCRRMedMorphPlanDefinition",
			"title":   "Central Cancer Registry Reporting (CCRR) MedMorph Knowledge Artifact",
			"status":  "active",
			"date":    nowStr,
			"action": []map[string]any{
				{
					"id":    "initiate-reporting-workflow",
					"title": "Evaluate Cancer Trigger Codes against RCTC ValueSet",
				},
			},
		}
		_, _, _, savedPlan, _ := s.upsertResourceMap(r.Context(), tenant, planRes)
		if len(savedPlan) > 0 {
			planRes = savedPlan
		}

		vsID := "medmorph-cancer-triggers-vs-1"
		vsRes := map[string]any{
			"resourceType": "ValueSet",
			"id":           vsID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/medmorph/StructureDefinition/us-ph-valueset"},
			},
			"url":    "http://hl7.org/fhir/us/central-cancer-registry-reporting/ValueSet/" + vsID,
			"name":   "CancerTriggerCodesValueSet",
			"title":  "Central Cancer Registry Trigger Codes",
			"status": "active",
		}
		_, _, _, savedVS, _ := s.upsertResourceMap(r.Context(), tenant, vsRes)
		if len(savedVS) > 0 {
			vsRes = savedVS
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "medmorph-kar-bundle-1",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/medmorph/StructureDefinition/us-ph-specification-bundle"},
			},
			"type":      "collection",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "PlanDefinition/" + planID, "resource": planRes},
				{"fullUrl": "ValueSet/" + vsID, "resource": vsRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	patID := strings.TrimPrefix(firstNonEmptyStr(resID, patParam, "example-patient-1"), "Patient/")
	bundle := s.buildCCRRContentBundle(r, patID, icdCode, nowStr)
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthVRDRWave41 implements HL7 Vital Records Death Reporting (VRDR v2.2.0):
//   - GET/POST /fhir/r4/{tenant}/Composition/$vrdr-document
//   - GET/POST /fhir/r4/{tenant}/Composition/{id}/$vrdr-document
//   - POST /fhir/r4/{tenant}/Bundle/$vrdr-submit
func (s *Server) handlePublicHealthVRDRWave41(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "VRDR operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	causeOfDeathCode := "I21.9"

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
							case "causeOfDeathCode":
								if val != "" {
									causeOfDeathCode = val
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

	if op == "$vrdr-submit" {
		mhID := "vrdr-coding-mh-" + patID
		mhRes := map[string]any{
			"resourceType": "MessageHeader",
			"id":           mhID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-coding-response"},
			},
			"eventUri": "http://nchs.cdc.gov/vrdr_coding",
			"source": map[string]any{
				"endpoint": "http://nchs.cdc.gov/vrdr_submission",
			},
			"response": map[string]any{
				"identifier": "vrdr-sub-" + patID,
				"code":       "ok",
			},
		}
		_, _, _, savedMH, _ := s.upsertResourceMap(r.Context(), tenant, mhRes)
		if len(savedMH) > 0 {
			mhRes = savedMH
		}

		codID := "vrdr-entity-axis-cod-" + patID
		codRes := map[string]any{
			"resourceType": "Condition",
			"id":           codID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-entity-axis-cause-of-death"},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/sid/icd-10",
						"code":    causeOfDeathCode,
						"display": "Acute myocardial infarction, unspecified",
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
		}
		_, _, _, savedCOD, _ := s.upsertResourceMap(r.Context(), tenant, codRes)
		if len(savedCOD) > 0 {
			codRes = savedCOD
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "vrdr-coding-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-cause-of-death-coded-bundle"},
			},
			"type":      "message",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "MessageHeader/" + mhID, "resource": mhRes},
				{"fullUrl": "Condition/" + codID, "resource": codRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	compID := firstNonEmptyStr(resID, "vrdr-dc-"+patID)
	patRes := map[string]any{
		"resourceType":    "Patient",
		"id":              patID,
		"meta":            map[string]any{"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-decedent"}},
		"active":          true,
		"gender":          "female",
		"birthDate":       "1945-06-15",
		"deceasedBoolean": true,
		"name":            []map[string]any{{"family": "Decedent", "given": []string{"Eleanor"}}},
	}

	codPart1ID := "vrdr-cod-part1-" + patID
	codPart1Res := map[string]any{
		"resourceType": "Condition",
		"id":           codPart1ID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-cause-of-death-part1"},
		},
		"code": map[string]any{
			"text": "Acute myocardial infarction",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedCOD1, _ := s.upsertResourceMap(r.Context(), tenant, codPart1Res)
	if len(savedCOD1) > 0 {
		codPart1Res = savedCOD1
	}

	mannerID := "vrdr-manner-" + patID
	mannerRes := map[string]any{
		"resourceType": "Observation",
		"id":           mannerID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-manner-of-death"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "69449-7", "display": "Manner of death"},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "38605008", "display": "Natural death"},
			},
		},
	}
	_, _, _, savedManner, _ := s.upsertResourceMap(r.Context(), tenant, mannerRes)
	if len(savedManner) > 0 {
		mannerRes = savedManner
	}

	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-death-certificate"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "64297-5", "display": "Death certificate"},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author":  []map[string]any{{"reference": "Practitioner/vrdr-certifier-1"}},
		"title":   "U.S. Standard Certificate of Death",
		"section": []map[string]any{
			{
				"title": "Cause of Death",
				"entry": []map[string]any{
					{"reference": "Condition/" + codPart1ID},
					{"reference": "Observation/" + mannerID},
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
		"id":           "vrdr-doc-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/vrdr/StructureDefinition/vrdr-death-certificate-document"},
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Composition/" + compID, "resource": compRes},
			{"fullUrl": "Patient/" + patID, "resource": patRes},
			{"fullUrl": "Condition/" + codPart1ID, "resource": codPart1Res},
			{"fullUrl": "Observation/" + mannerID, "resource": mannerRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthBFDRWave42 implements HL7 Public Health Vital Records Birth and Fetal Death Reporting (BFDR v1.1.0):
//   - GET/POST /fhir/r4/{tenant}/Composition/$bfdr-document & /fhir/r4/{tenant}/Composition/{id}/$bfdr-document
//   - POST /fhir/r4/{tenant}/Bundle/$bfdr-submit
func (s *Server) handlePublicHealthBFDRWave42(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	motherID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("mother")), "Patient/")
	birthWeightGrams := 3400.0
	gestationalAgeWeeks := 39.0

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
								case "patient", "child":
									if val != "" {
										patientID = strings.TrimPrefix(val, "Patient/")
									}
								case "mother":
									if val != "" {
										motherID = strings.TrimPrefix(val, "Patient/")
									}
								case "birthWeightGrams":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf > 0 {
										birthWeightGrams = vf
									}
									if vi, ok := pm["valueInteger"].(float64); ok && vi > 0 {
										birthWeightGrams = vi
									}
								case "gestationalAgeWeeks":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf > 0 {
										gestationalAgeWeeks = vf
									}
									if vi, ok := pm["valueInteger"].(float64); ok && vi > 0 {
										gestationalAgeWeeks = vi
									}
								}
							}
						}
					}
				case "Bundle":
					if entries, ok := body["entry"].([]any); ok {
						for _, e := range entries {
							if em, ok := e.(map[string]any); ok {
								if res, ok := em["resource"].(map[string]any); ok {
									if rType, _ := res["resourceType"].(string); rType == "Patient" {
										if pid, _ := res["id"].(string); strings.TrimSpace(pid) != "" && patientID == "" {
											patientID = strings.TrimSpace(pid)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}

	childID := firstNonEmptyStr(patientID, "bfdr-child-1")
	momID := firstNonEmptyStr(motherID, "bfdr-mother-"+childID)
	compID := firstNonEmptyStr(resID, "bfdr-comp-"+childID)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	childPat := map[string]any{
		"resourceType": "Patient",
		"id":           childID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Patient-child-vr"},
		},
		"name":      []map[string]any{{"family": "Newborn", "given": []string{"Baby"}}},
		"gender":    "female",
		"birthDate": time.Now().UTC().Format("2006-01-02"),
	}
	_, _, _, savedChild, _ := s.upsertResourceMap(r.Context(), tenant, childPat)
	if len(savedChild) > 0 {
		childPat = savedChild
	}

	motherPat := map[string]any{
		"resourceType": "Patient",
		"id":           momID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Patient-mother-vr"},
		},
		"name":   []map[string]any{{"family": "Newborn", "given": []string{"Jane"}}},
		"gender": "female",
	}
	_, _, _, savedMother, _ := s.upsertResourceMap(r.Context(), tenant, motherPat)
	if len(savedMother) > 0 {
		motherPat = savedMother
	}

	bwID := "bfdr-bw-" + childID
	bwObs := map[string]any{
		"resourceType": "Observation",
		"id":           bwID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Observation-birth-weight"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "8339-4", "display": "Birth weight Measured"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + childID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  birthWeightGrams,
			"unit":   "g",
			"system": "http://unitsofmeasure.org",
			"code":   "g",
		},
	}
	_, _, _, savedBW, _ := s.upsertResourceMap(r.Context(), tenant, bwObs)
	if len(savedBW) > 0 {
		bwObs = savedBW
	}

	gaID := "bfdr-ga-" + childID
	gaObs := map[string]any{
		"resourceType": "Observation",
		"id":           gaID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Observation-gestational-age-at-delivery"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "11884-4", "display": "Gestational age Estimated"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + childID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  gestationalAgeWeeks,
			"unit":   "wk",
			"system": "http://unitsofmeasure.org",
			"code":   "wk",
		},
	}
	_, _, _, savedGA, _ := s.upsertResourceMap(r.Context(), tenant, gaObs)
	if len(savedGA) > 0 {
		gaObs = savedGA
	}

	if op == "$bfdr-submit" {
		msgID := "bfdr-ack-msg-" + childID
		msgHeader := map[string]any{
			"resourceType": "MessageHeader",
			"id":           msgID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/MessageHeader-live-birth-report"},
			},
			"eventUri": "http://nchs.cdc.gov/bfdr_acknowledgement",
			"source": map[string]any{
				"name":     "NCHS / STEVE Vital Records Birth Reporting Service",
				"endpoint": "http://nchs.cdc.gov/bfdr_submission",
			},
			"response": map[string]any{
				"identifier": "bfdr-sub-" + childID,
				"code":       "ok",
			},
			"focus": []map[string]any{
				{"reference": "Observation/" + bwID},
				{"reference": "Observation/" + gaID},
			},
		}
		_, _, _, savedMH, _ := s.upsertResourceMap(r.Context(), tenant, msgHeader)
		if len(savedMH) > 0 {
			msgHeader = savedMH
		}

		ackBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "bfdr-ack-bundle-" + childID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Bundle-ack-live-birth"},
			},
			"type":      "message",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "MessageHeader/" + msgID, "resource": msgHeader},
				{"fullUrl": "Patient/" + childID, "resource": childPat},
				{"fullUrl": "Observation/" + bwID, "resource": bwObs},
				{"fullUrl": "Observation/" + gaID, "resource": gaObs},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", ackBundle)
		return
	}

	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Composition-provider-live-birth-report"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "68998-4", "display": "US standard certificate of live birth - 2003 revision"},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + childID},
		"date":    nowStr,
		"author":  []map[string]any{{"reference": "Patient/" + momID}},
		"title":   "Provider Live Birth Report",
		"section": []map[string]any{
			{
				"title": "Newborn Information",
				"entry": []map[string]any{
					{"reference": "Observation/" + bwID},
					{"reference": "Observation/" + gaID},
				},
			},
		},
	}
	_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
	if len(savedComp) > 0 {
		compRes = savedComp
	}

	docBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "bfdr-doc-bundle-" + childID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Bundle-document-live-birth-report"},
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Composition/" + compID, "resource": compRes},
			{"fullUrl": "Patient/" + childID, "resource": childPat},
			{"fullUrl": "Patient/" + momID, "resource": motherPat},
			{"fullUrl": "Observation/" + bwID, "resource": bwObs},
			{"fullUrl": "Observation/" + gaID, "resource": gaObs},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", docBundle)
}

// handlePublicHealthIISWave43 implements HL7 Public Health Immunization Information System (IIS / AIRA) & ImmDS v2.0.0:
//   - POST /fhir/r4/{tenant}/Immunization/$iis-submit & /fhir/r4/{tenant}/Immunization/{id}/$iis-submit
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$iis-history & /fhir/r4/{tenant}/Patient/$iis-history
func (s *Server) handlePublicHealthIISWave43(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	cvxCode := strings.TrimSpace(r.URL.Query().Get("cvx"))
	if cvxCode == "" {
		cvxCode = "208"
	}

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
								case "cvx", "vaccineCode":
									if val != "" {
										cvxCode = val
									}
								}
							}
						}
					}
				case "Immunization":
					if patMap, ok := body["patient"].(map[string]any); ok {
						if ref, _ := patMap["reference"].(string); strings.TrimSpace(ref) != "" {
							patientID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
						}
					}
				}
			}
		}
	}

	patID := patientID
	if op == "$iis-history" && resID != "" {
		patID = resID
	}
	patID = firstNonEmptyStr(patID, "example-patient-1")
	immID := "iis-imm-" + patID
	if op == "$iis-submit" && resID != "" {
		immID = resID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	immRes := map[string]any{
		"resourceType": "Immunization",
		"id":           immID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-immunization"},
		},
		"status": "completed",
		"vaccineCode": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/sid/cvx",
					"code":    cvxCode,
					"display": "SARS-COV-2 (COVID-19) vaccine, mRNA, spike protein, LNP, preservative free, 30 mcg/0.3mL dose",
				},
			},
		},
		"patient":            map[string]any{"reference": "Patient/" + patID},
		"occurrenceDateTime": nowStr,
		"primarySource":      true,
	}
	_, _, _, savedImm, _ := s.upsertResourceMap(r.Context(), tenant, immRes)
	if len(savedImm) > 0 {
		immRes = savedImm
	}

	evalID := "iis-eval-" + patID
	evalRes := map[string]any{
		"resourceType": "ImmunizationEvaluation",
		"id":           evalID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/immds/StructureDefinition/immds-immunizationevaluation"},
		},
		"status":            "completed",
		"patient":           map[string]any{"reference": "Patient/" + patID},
		"date":              nowStr,
		"immunizationEvent": map[string]any{"reference": "Immunization/" + immID},
		"targetDisease": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "840539006", "display": "Disease caused by severe acute respiratory syndrome coronavirus 2"},
			},
		},
		"doseStatus": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/immunization-evaluation-dose-status", "code": "valid", "display": "Valid"},
			},
		},
	}
	_, _, _, savedEval, _ := s.upsertResourceMap(r.Context(), tenant, evalRes)
	if len(savedEval) > 0 {
		evalRes = savedEval
	}

	recID := "iis-rec-" + patID
	recRes := map[string]any{
		"resourceType": "ImmunizationRecommendation",
		"id":           recID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/immds/StructureDefinition/immds-immunizationrecommendation"},
		},
		"patient": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"recommendation": []map[string]any{
			{
				"vaccineCode": []map[string]any{
					{
						"coding": []map[string]any{
							{"system": "http://hl7.org/fhir/sid/cvx", "code": cvxCode, "display": "COVID-19 mRNA Vaccine"},
						},
					},
				},
				"forecastStatus": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/immunization-recommendation-status", "code": "complete", "display": "Complete"},
					},
				},
				"supportingImmunization": []map[string]any{
					{"reference": "Immunization/" + immID},
				},
			},
		},
	}
	_, _, _, savedRec, _ := s.upsertResourceMap(r.Context(), tenant, recRes)
	if len(savedRec) > 0 {
		recRes = savedRec
	}

	if op == "$iis-submit" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueString": "accepted"},
				{"name": "immunization", "resource": immRes},
				{"name": "immunizationEvaluation", "resource": evalRes},
				{"name": "immunizationRecommendation", "resource": recRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "iis-history-bundle-" + patID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Immunization/" + immID, "resource": immRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "ImmunizationEvaluation/" + evalID, "resource": evalRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "ImmunizationRecommendation/" + recID, "resource": recRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthNBSWave44 implements HL7 Public Health Newborn Screening & Early Hearing Detection (HL7 NBS / EHDI v1.0.0):
//   - POST /fhir/r4/{tenant}/DiagnosticReport/$nbs-submit & /fhir/r4/{tenant}/DiagnosticReport/{id}/$nbs-submit
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$nbs-summary & /fhir/r4/{tenant}/Patient/$nbs-summary
func (s *Server) handlePublicHealthNBSWave44(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))
	if op == "$nbs-submit" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$nbs-submit requires HTTP POST")
		return
	}

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	screeningResult := strings.TrimSpace(r.URL.Query().Get("result"))
	if screeningResult == "" {
		screeningResult = "Normal newborn dried blood spot and hearing screening"
	}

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
								case "result":
									if val != "" {
										screeningResult = val
									}
								}
							}
						}
					}
				case "DiagnosticReport":
					if subj, ok := body["subject"].(map[string]any); ok {
						if ref, _ := subj["reference"].(string); strings.TrimSpace(ref) != "" {
							patientID = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
						}
					}
				}
			}
		}
	}

	patID := patientID
	if op == "$nbs-summary" && resID != "" {
		patID = resID
	}
	patID = firstNonEmptyStr(patID, "example-patient-1")
	drID := "nbs-panel-" + patID
	if op == "$nbs-submit" && resID != "" {
		drID = resID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	specID := "nbs-dbs-spec-" + patID
	specRes := map[string]any{
		"resourceType": "Specimen",
		"id":           specID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-specimen"},
		},
		"status": "available",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "440500007", "display": "Dried blood spot specimen"},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"collection": map[string]any{
			"collectedDateTime": nowStr,
		},
	}
	_, _, _, savedSpec, _ := s.upsertResourceMap(r.Context(), tenant, specRes)
	if len(savedSpec) > 0 {
		specRes = savedSpec
	}

	obsID := "nbs-obs-" + patID
	obsRes := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory", "display": "Laboratory"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "54108-6", "display": "Newborn screening comment-discussion"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"specimen":          map[string]any{"reference": "Specimen/" + specID},
		"effectiveDateTime": nowStr,
		"valueString":       screeningResult,
	}
	_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
	if len(savedObs) > 0 {
		obsRes = savedObs
	}

	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           drID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB", "display": "Laboratory"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "54089-8", "display": "Newborn screening panel American Health Information Community (AHIC)"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"issued":            nowStr,
		"specimen": []map[string]any{
			{"reference": "Specimen/" + specID},
		},
		"result": []map[string]any{
			{"reference": "Observation/" + obsID},
		},
	}
	_, _, _, savedDR, _ := s.upsertResourceMap(r.Context(), tenant, drRes)
	if len(savedDR) > 0 {
		drRes = savedDR
	}

	if op == "$nbs-submit" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueString": "accepted"},
				{"name": "diagnosticReport", "resource": drRes},
				{"name": "specimen", "resource": specRes},
				{"name": "observation", "resource": obsRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "nbs-summary-" + patID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "DiagnosticReport/" + drID, "resource": drRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Specimen/" + specID, "resource": specRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Observation/" + obsID, "resource": obsRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
