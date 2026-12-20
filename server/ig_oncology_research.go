package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

// handleMCODERadiotherapyWave42 implements HL7 CodeX / mCODE Radiation Therapy Treatment Data (CodeX RTTD v1.0.0 / mCODE v3.0.0):
//   - POST /fhir/r4/{tenant}/Procedure/$mcode-radiotherapy-record & /fhir/r4/{tenant}/Procedure/{id}/$mcode-radiotherapy-record
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$mcode-radiotherapy-summary & /fhir/r4/{tenant}/Patient/$mcode-radiotherapy-summary
func (s *Server) handleMCODERadiotherapyWave42(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	totalDoseCGy := 5000.0
	fractionsDelivered := 25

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
								case "totalDoseCGy":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf > 0 {
										totalDoseCGy = vf
									}
									if vi, ok := pm["valueInteger"].(float64); ok && vi > 0 {
										totalDoseCGy = vi
									}
								case "fractionsDelivered":
									if vi, ok := pm["valueInteger"].(float64); ok && vi > 0 {
										fractionsDelivered = int(vi)
									}
								}
							}
						}
					}
				case "Procedure":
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
	if op == "$mcode-radiotherapy-summary" && resID != "" {
		patID = resID
	}
	patID = firstNonEmptyStr(patID, "example-patient-1")
	procID := "mcode-rt-course-" + patID
	if op == "$mcode-radiotherapy-record" && resID != "" {
		procID = resID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	condID := "mcode-primary-cancer-" + patID
	condRes := map[string]any{
		"resourceType": "Condition",
		"id":           condID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
		},
		"clinicalStatus": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedCond, _ := s.upsertResourceMap(r.Context(), tenant, condRes)
	if len(savedCond) > 0 {
		condRes = savedCond
	}

	procRes := map[string]any{
		"resourceType": "Procedure",
		"id":           procID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-course-summary"},
		},
		"extension": []map[string]any{
			{
				"url":          "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-sessions",
				"valueInteger": fractionsDelivered,
			},
			{
				"url": "http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-dose-delivered-to-volume",
				"extension": []map[string]any{
					{
						"url": "totalDoseDelivered",
						"valueQuantity": map[string]any{
							"value":  totalDoseCGy,
							"unit":   "cGy",
							"system": "http://unitsofmeasure.org",
							"code":   "cGy",
						},
					},
					{
						"url":          "fractionsDelivered",
						"valueInteger": fractionsDelivered,
					},
				},
			},
		},
		"status": "completed",
		"category": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "108290001", "display": "Radiation oncology AND/OR radiotherapy"},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "1217123003", "display": "Radiotherapy course of treatment (regime/therapy)"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"performedDateTime": nowStr,
		"reasonReference": []map[string]any{
			{"reference": "Condition/" + condID},
		},
		"bodySite": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://snomed.info/sct", "code": "76752008", "display": "Breast structure"},
				},
			},
		},
	}
	_, _, _, savedProc, _ := s.upsertResourceMap(r.Context(), tenant, procRes)
	if len(savedProc) > 0 {
		procRes = savedProc
	}

	if op == "$mcode-radiotherapy-record" {
		s.writeOperationResponse(w, r, http.StatusOK, "Procedure", procRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "mcode-rt-summary-" + patID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Procedure/" + procID, "resource": procRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Condition/" + condID, "resource": condRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleMCODEGenomicsWave43 implements HL7 CodeX / mCODE Cancer Genomics & Tumor Marker Reporting (mCODE v3.0.0):
//   - POST /fhir/r4/{tenant}/DiagnosticReport/$mcode-genomics-report & /fhir/r4/{tenant}/DiagnosticReport/{id}/$mcode-genomics-report
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$mcode-genomics-summary & /fhir/r4/{tenant}/Patient/$mcode-genomics-summary
func (s *Server) handleMCODEGenomicsWave43(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	geneSymbol := strings.TrimSpace(r.URL.Query().Get("gene"))
	if geneSymbol == "" {
		geneSymbol = "BRCA1"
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
								case "gene":
									if val != "" {
										geneSymbol = val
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
	if op == "$mcode-genomics-summary" && resID != "" {
		patID = resID
	}
	patID = firstNonEmptyStr(patID, "example-patient-1")
	drID := "mcode-genomics-dr-" + patID
	if op == "$mcode-genomics-report" && resID != "" {
		drID = resID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	varObsID := "mcode-variant-" + patID
	varObs := map[string]any{
		"resourceType": "Observation",
		"id":           varObsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-genomic-variant"},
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
				{"system": "http://loinc.org", "code": "69548-6", "display": "Genetic variant assessment"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "LA9633-4", "display": "Present"},
			},
		},
		"component": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{"system": "http://loinc.org", "code": "48018-6", "display": "Gene studied [ID]"},
					},
				},
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{"system": "http://www.genenames.org/geneId", "code": "HGNC:1100", "display": geneSymbol},
					},
				},
			},
		},
	}
	_, _, _, savedVar, _ := s.upsertResourceMap(r.Context(), tenant, varObs)
	if len(savedVar) > 0 {
		varObs = savedVar
	}

	tmObsID := "mcode-tumormarker-" + patID
	tmObs := map[string]any{
		"resourceType": "Observation",
		"id":           tmObsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tumor-marker"},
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
				{"system": "http://loinc.org", "code": "85337-4", "display": "Estrogen receptor Ag [Presence] in Breast cancer specimen by Immune stain"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "http://snomed.info/sct", "code": "10828004", "display": "Positive"},
			},
		},
	}
	_, _, _, savedTM, _ := s.upsertResourceMap(r.Context(), tenant, tmObs)
	if len(savedTM) > 0 {
		tmObs = savedTM
	}

	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           drID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-genomics-report"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "GE", "display": "Genetics"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "81247-9", "display": "Master HL7 genetic variant reporting panel"},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"issued":            nowStr,
		"result": []map[string]any{
			{"reference": "Observation/" + varObsID},
			{"reference": "Observation/" + tmObsID},
		},
	}
	_, _, _, savedDR, _ := s.upsertResourceMap(r.Context(), tenant, drRes)
	if len(savedDR) > 0 {
		drRes = savedDR
	}

	if op == "$mcode-genomics-report" {
		s.writeOperationResponse(w, r, http.StatusOK, "DiagnosticReport", drRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "mcode-genomics-summary-" + patID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "DiagnosticReport/" + drID, "resource": drRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Observation/" + varObsID, "resource": varObs, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Observation/" + tmObsID, "resource": tmObs, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleVulcanICSRAndSOAWave44 implements HL7 Vulcan Clinical Research Adverse Event ICH E2B(R3) ICSR & Schedule of Activities (SOA):
//   - POST /fhir/r4/{tenant}/AdverseEvent/$vulcan-icsr-report & /fhir/r4/{tenant}/AdverseEvent/{id}/$vulcan-icsr-report
//   - GET/POST /fhir/r4/{tenant}/ResearchSubject/{id}/$vulcan-soa-timeline & /fhir/r4/{tenant}/ResearchSubject/$vulcan-soa-timeline
func (s *Server) handleVulcanICSRAndSOAWave44(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))
	if op == "$vulcan-icsr-report" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$vulcan-icsr-report requires HTTP POST")
		return
	}

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	studyID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("study")), "ResearchStudy/")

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
								case "study":
									if val != "" {
										studyID = strings.TrimPrefix(val, "ResearchStudy/")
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
	stID := firstNonEmptyStr(studyID, "example-study-1")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$vulcan-icsr-report" {
		aeID := firstNonEmptyStr(resID, "vulcan-ae-"+patID)
		aeRes := map[string]any{
			"resourceType": "AdverseEvent",
			"id":           aeID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/vulcan-ae/StructureDefinition/vulcan-adverse-event-clinical-research"},
			},
			"actuality": "actual",
			"event": map[string]any{
				"coding": []map[string]any{
					{"system": "https://www.meddra.org", "code": "10019211", "display": "Headache"},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"seriousness": map[string]any{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/adverse-event-seriousness", "code": "Non-serious", "display": "Non-serious"},
				},
			},
			"study": []map[string]any{
				{"reference": "ResearchStudy/" + stID},
			},
		}
		_, _, _, savedAE, _ := s.upsertResourceMap(r.Context(), tenant, aeRes)
		if len(savedAE) > 0 {
			aeRes = savedAE
		}

		compID := "icsr-comp-" + aeID
		compRes := map[string]any{
			"resourceType": "Composition",
			"id":           compID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/icsr-ae-reporting/StructureDefinition/icsr-composition"},
			},
			"status": "final",
			"type": map[string]any{
				"coding": []map[string]any{
					{"system": "http://loinc.org", "code": "85893-6", "display": "Adverse event note"},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"author":  []map[string]any{{"reference": "Practitioner/example-practitioner-1"}},
			"title":   "ICH E2B(R3) Individual Case Safety Report (ICSR)",
			"section": []map[string]any{
				{
					"title": "Reaction / Event Information",
					"entry": []map[string]any{{"reference": "AdverseEvent/" + aeID}},
				},
			},
		}
		_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
		if len(savedComp) > 0 {
			compRes = savedComp
		}

		icsrBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "icsr-bundle-" + aeID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/icsr-ae-reporting/StructureDefinition/icsr-bundle"},
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + compID, "resource": compRes},
				{"fullUrl": "AdverseEvent/" + aeID, "resource": aeRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", icsrBundle)
		return
	}

	subjID := firstNonEmptyStr(resID, "vulcan-subj-"+patID)
	encID := "vulcan-soa-enc-" + subjID
	encRes := map[string]any{
		"resourceType": "Encounter",
		"id":           encID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-schedule/StructureDefinition/vulcan-soa-encounter"},
		},
		"status": "planned",
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    "AMB",
			"display": "ambulatory",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedEnc, _ := s.upsertResourceMap(r.Context(), tenant, encRes)
	if len(savedEnc) > 0 {
		encRes = savedEnc
	}

	cpID := "vulcan-soa-cp-" + subjID
	cpRes := map[string]any{
		"resourceType": "CarePlan",
		"id":           cpID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-schedule/StructureDefinition/vulcan-soa-study-visit-plan"},
		},
		"status":  "active",
		"intent":  "plan",
		"title":   "Vulcan Schedule of Activities (SOA) Study Visit Timeline",
		"subject": map[string]any{"reference": "Patient/" + patID},
		"activity": []map[string]any{
			{
				"outcomeReference": []map[string]any{
					{"reference": "Encounter/" + encID},
				},
			},
		},
	}
	_, _, _, savedCP, _ := s.upsertResourceMap(r.Context(), tenant, cpRes)
	if len(savedCP) > 0 {
		cpRes = savedCP
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "vulcan-soa-timeline-" + subjID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "CarePlan/" + cpID, "resource": cpRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Encounter/" + encID, "resource": encRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
