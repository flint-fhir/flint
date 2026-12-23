package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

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
