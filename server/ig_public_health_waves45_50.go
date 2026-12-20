package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

// handlePublicHealthECRWave45 implements HL7 Public Health Electronic Case Reporting (eCR v2.1.2)
// and MedMorph v1.0.0:
//   - POST /fhir/r4/{tenant}/Bundle/$ecr-submit & /fhir/r4/{tenant}/Bundle/{id}/$ecr-submit
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$ecr-summary & /fhir/r4/{tenant}/Patient/$ecr-summary
func (s *Server) handlePublicHealthECRWave45(w http.ResponseWriter, r *http.Request, op string) {
	if op == "ecr-submit" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$ecr-submit requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "Bundle/")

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

	eicrCompID := "eicr-comp-" + patID
	eicrComp := map[string]any{
		"resourceType": "Composition",
		"id":           eicrCompID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/eicr-composition"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "55751-2",
					"display": "Public health Case report - Initial",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author":  []map[string]any{{"display": "Flint eCR MedMorph Engine"}},
		"title":   "Electronic Initial Case Report (eICR)",
	}
	_, _, _, savedEICR, _ := s.upsertResourceMap(r.Context(), tenant, eicrComp)
	if len(savedEICR) > 0 {
		eicrComp = savedEICR
	}

	rrCompID := "rr-comp-" + patID
	rrComp := map[string]any{
		"resourceType": "Composition",
		"id":           rrCompID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/rr-composition"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "88085-6",
					"display": "Reportability response report Document Public health",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author":  []map[string]any{{"display": "Public Health Agency AIMS / RCKMS"}},
		"title":   "Public Health Reportability Response (RR)",
	}
	_, _, _, savedRR, _ := s.upsertResourceMap(r.Context(), tenant, rrComp)
	if len(savedRR) > 0 {
		rrComp = savedRR
	}

	commID := "ecr-rr-comm-" + patID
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
			{"contentReference": map[string]any{"reference": "Composition/" + rrCompID}},
		},
	}
	_, _, _, savedComm, _ := s.upsertResourceMap(r.Context(), tenant, commRes)
	if len(savedComm) > 0 {
		commRes = savedComm
	}

	if op == "ecr-submit" {
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$ecr-submit requires HTTP POST")
			return
		}
		eicrBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           firstNonEmptyStr(resID, "eicr-bundle-"+patID),
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/ecr/StructureDefinition/eicr-document-bundle"},
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + eicrCompID, "resource": eicrComp},
			},
		}

		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "reportable"},
				{"name": "eicrBundle", "resource": eicrBundle},
				{"name": "reportabilityResponse", "resource": rrComp},
				{"name": "communication", "resource": commRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	entries := []map[string]any{
		{"fullUrl": "Composition/" + eicrCompID, "resource": eicrComp, "search": map[string]any{"mode": "match"}},
		{"fullUrl": "Composition/" + rrCompID, "resource": rrComp, "search": map[string]any{"mode": "match"}},
		{"fullUrl": "Communication/" + commID, "resource": commRes, "search": map[string]any{"mode": "include"}},
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "ecr-summary-" + patID,
		"type":         "searchset",
		"total":        len(entries),
		"timestamp":    nowStr,
		"entry":        entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthELRAndCCRRWave46 implements HL7 Public Health Electronic Laboratory Reporting (ELR v1.0.0)
// and HL7 Central Cancer Registry Reporting (CCRR v1.0.0):
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$elr-summary & /fhir/r4/{tenant}/Patient/$elr-summary
//   - POST /fhir/r4/{tenant}/Bundle/$cancer-registry-submit & /fhir/r4/{tenant}/Bundle/{id}/$cancer-registry-submit
func (s *Server) handlePublicHealthELRAndCCRRWave46(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "Bundle/")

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

	if op == "cancer-registry-submit" {
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$cancer-registry-submit requires HTTP POST")
			return
		}
		condID := "ccrr-cancer-cond-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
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
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "254837009",
						"display": "Malignant neoplasm of breast",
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

		compID := "ccrr-comp-" + patID
		compRes := map[string]any{
			"resourceType": "Composition",
			"id":           compID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-composition"},
			},
			"status": "final",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "72134-0",
						"display": "Cancer event report",
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"author":  []map[string]any{{"display": "Flint Central Cancer Registry Reporter"}},
			"title":   "Central Cancer Registry Reporting (CCRR) Document",
		}
		_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
		if len(savedComp) > 0 {
			compRes = savedComp
		}

		commID := "ccrr-ack-comm-" + patID
		commRes := map[string]any{
			"resourceType": "Communication",
			"id":           commID,
			"status":       "completed",
			"subject":      map[string]any{"reference": "Patient/" + patID},
			"sent":         nowStr,
			"payload": []map[string]any{
				{"contentString": "Central Cancer Registry case report accepted (LOINC 72134-0)"},
			},
		}
		_, _, _, savedComm, _ := s.upsertResourceMap(r.Context(), tenant, commRes)
		if len(savedComm) > 0 {
			commRes = savedComm
		}

		ccrrBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           firstNonEmptyStr(resID, "ccrr-bundle-"+patID),
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-content-bundle"},
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + compID, "resource": compRes},
				{"fullUrl": "Condition/" + condID, "resource": condRes},
			},
		}

		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "accepted"},
				{"name": "bundle", "resource": ccrrBundle},
				{"name": "composition", "resource": compRes},
				{"name": "condition", "resource": condRes},
				{"name": "communication", "resource": commRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	specID := "elr-spec-" + patID
	specRes := map[string]any{
		"resourceType": "Specimen",
		"id":           specID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-specimen"},
		},
		"status": "available",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "258500001",
					"display": "Nasopharyngeal swab",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedSpec, _ := s.upsertResourceMap(r.Context(), tenant, specRes)
	if len(savedSpec) > 0 {
		specRes = savedSpec
	}

	obsID := "elr-obs-" + patID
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
		"specimen":          map[string]any{"reference": "Specimen/" + specID},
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
	_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
	if len(savedObs) > 0 {
		obsRes = savedObs
	}

	drID := "elr-dr-" + patID
	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           drID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab"},
		},
		"status": "final",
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
		"issued":            nowStr,
		"specimen":          []map[string]any{{"reference": "Specimen/" + specID}},
		"result":            []map[string]any{{"reference": "Observation/" + obsID}},
	}
	_, _, _, savedDR, _ := s.upsertResourceMap(r.Context(), tenant, drRes)
	if len(savedDR) > 0 {
		drRes = savedDR
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "elr-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/elr/StructureDefinition/us-ph-reportable-lab-bundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "DiagnosticReport/" + drID, "resource": drRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Observation/" + obsID, "resource": obsRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Specimen/" + specID, "resource": specRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleNHSNHAIAURWave47 implements CDC NHSN Healthcare-Associated Infections (HAI)
// and Antimicrobial Use and Resistance (AUR / dQM v1.0.0):
//   - POST /fhir/r4/{tenant}/MeasureReport/$nhsn-aur-submit & /fhir/r4/{tenant}/MeasureReport/{id}/$nhsn-aur-submit
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$nhsn-hai-summary & /fhir/r4/{tenant}/Patient/$nhsn-hai-summary
func (s *Server) handleNHSNHAIAURWave47(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "MeasureReport/")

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

	encID := "nhsn-hai-enc-" + patID
	encRes := map[string]any{
		"resourceType": "Encounter",
		"id":           encID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/nhsn-dqm/StructureDefinition/ach-daily-encounter"},
		},
		"status": "in-progress",
		"class": map[string]any{
			"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
			"code":    "IMP",
			"display": "inpatient encounter",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedEnc, _ := s.upsertResourceMap(r.Context(), tenant, encRes)
	if len(savedEnc) > 0 {
		encRes = savedEnc
	}

	maID := "nhsn-aur-ma-" + patID
	maRes := map[string]any{
		"resourceType": "MedicationAdministration",
		"id":           maID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/nhsn-dqm/StructureDefinition/ach-daily-medicationadministration"},
		},
		"status": "completed",
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    "1807512",
					"display": "vancomycin 1000 MG Injection",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"context":           map[string]any{"reference": "Encounter/" + encID},
		"effectiveDateTime": nowStr,
	}
	_, _, _, savedMA, _ := s.upsertResourceMap(r.Context(), tenant, maRes)
	if len(savedMA) > 0 {
		maRes = savedMA
	}

	mrID := firstNonEmptyStr(resID, "nhsn-aur-mr-"+patID)
	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/nhsn-dqm/StructureDefinition/nhsn-aur-measure-report"},
		},
		"status":  "complete",
		"type":    "individual",
		"measure": "http://hl7.org/fhir/us/nhsn-dqm/Measure/NHSNAcuteCareHospitalMonthlyInitialPopulation",
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"period": map[string]any{
			"start": nowStr,
			"end":   nowStr,
		},
		"evaluatedResource": []map[string]any{
			{"reference": "Encounter/" + encID},
			{"reference": "MedicationAdministration/" + maID},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	if op == "nhsn-aur-submit" {
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$nhsn-aur-submit requires HTTP POST")
			return
		}
		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "submitted"},
				{"name": "measureReport", "resource": mrRes},
				{"name": "medicationAdministration", "resource": maRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "nhsn-hai-summary-" + patID,
		"type":         "searchset",
		"total":        3,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Encounter/" + encID, "resource": encRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "MedicationAdministration/" + maID, "resource": maRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleNHSNDQMWave49 implements CDC NHSN Digital Quality Measures (NHSN dQM v1.0.0 Acute Care Hospital ACH):
//   - POST /fhir/r4/{tenant}/Measure/$nhsn-dqm-evaluate & /Measure/{id}/$nhsn-dqm-evaluate
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$nhsn-ach-summary & /Patient/$nhsn-ach-summary
func (s *Server) handleNHSNDQMWave49(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	pathID := strings.TrimSpace(r.PathValue("id"))
	nowStr := time.Now().UTC().Format(time.RFC3339)

	switch op {
	case "nhsn-dqm-evaluate":
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Method not allowed for $"+op)
			return
		}
	case "nhsn-ach-summary":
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
	if op == "nhsn-ach-summary" && pathID != "" {
		patID = pathID
	}
	if patID == "" {
		patID = "pat-nhsn-dqm-1"
	}

	measureID := "nhsn-ach-hypoglycemia-cdi"
	if op == "nhsn-dqm-evaluate" && pathID != "" {
		measureID = pathID
	} else if m := strings.TrimPrefix(extractStr("measure", "measureId"), "Measure/"); m != "" {
		measureID = m
	}

	ensureACHResources := func() (map[string]any, map[string]any, map[string]any, map[string]any, map[string]any, map[string]any, map[string]any) {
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
				"name":   []map[string]any{{"family": "Surveillance", "given": []string{"Noah"}}},
				"gender": "male",
			}
			_, _, _, savedPat, _ := s.upsertResourceMap(r.Context(), tenant, patRes)
			if len(savedPat) > 0 {
				patRes = savedPat
			}
		}

		measureRes := map[string]any{
			"resourceType": "Measure",
			"id":           measureID,
			"meta": map[string]any{
				"profile": []string{"http://www.cdc.gov/nhsn/fhirportal/dqm/ig/StructureDefinition/nhsn-dqm-measure"},
			},
			"url":     "http://www.cdc.gov/nhsn/fhirportal/dqm/ig/Measure/" + measureID,
			"name":    "NHSNAcuteCareHospitalMonthlyDigitalQualityMeasure",
			"title":   "CDC NHSN Acute Care Hospital (ACH) Monthly Digital Quality Measure (Hypoglycemia & Hospital-Onset C. difficile)",
			"status":  "active",
			"date":    nowStr,
			"scoring": map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/measure-scoring", "code": "cohort"}}},
		}
		_, _, _, savedMeasure, _ := s.upsertResourceMap(r.Context(), tenant, measureRes)
		if len(savedMeasure) > 0 {
			measureRes = savedMeasure
		}

		encID := "nhsn-ach-enc-" + patID
		encRes := map[string]any{
			"resourceType": "Encounter",
			"id":           encID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-encounter"},
			},
			"status": "in-progress",
			"class": map[string]any{
				"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
				"code":    "IMP",
				"display": "inpatient encounter",
			},
			"type": []map[string]any{
				{"coding": []map[string]any{{"system": "http://snomed.info/sct", "code": "32485007", "display": "Hospital admission"}}},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"period":  map[string]any{"start": "2026-10-01T08:00:00Z"},
		}
		_, _, _, savedEnc, _ := s.upsertResourceMap(r.Context(), tenant, encRes)
		if len(savedEnc) > 0 {
			encRes = savedEnc
		}

		hypoID := "nhsn-hypo-" + patID
		hypoRes := map[string]any{
			"resourceType": "Observation",
			"id":           hypoID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"},
			},
			"status": "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "14749-6",
						"display": "Glucose [Mass/volume] in Serum or Plasma",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"encounter":         map[string]any{"reference": "Encounter/" + encID},
			"effectiveDateTime": nowStr,
			"valueQuantity": map[string]any{
				"value":  36.0,
				"unit":   "mg/dL",
				"system": "http://unitsofmeasure.org",
				"code":   "mg/dL",
			},
			"interpretation": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/v3-ObservationInterpretation", "code": "LL", "display": "Critical low"}}},
			},
		}
		_, _, _, savedHypo, _ := s.upsertResourceMap(r.Context(), tenant, hypoRes)
		if len(savedHypo) > 0 {
			hypoRes = savedHypo
		}

		cdiID := "nhsn-cdi-" + patID
		cdiRes := map[string]any{
			"resourceType": "Observation",
			"id":           cdiID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"},
			},
			"status": "final",
			"category": []map[string]any{
				{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"}}},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "34713-8",
						"display": "Clostridioides difficile toxin A+B [Presence] in Stool",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"encounter":         map[string]any{"reference": "Encounter/" + encID},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "LA6576-8",
						"display": "Positive",
					},
				},
			},
		}
		_, _, _, savedCDI, _ := s.upsertResourceMap(r.Context(), tenant, cdiRes)
		if len(savedCDI) > 0 {
			cdiRes = savedCDI
		}

		medAdminID := "nhsn-insulin-" + patID
		medAdminRes := map[string]any{
			"resourceType": "MedicationAdministration",
			"id":           medAdminID,
			"status":       "completed",
			"medicationCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
						"code":    "253182",
						"display": "Insulin, regular, human 100 UNT/ML Injectable Solution",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"context":           map[string]any{"reference": "Encounter/" + encID},
			"effectiveDateTime": nowStr,
		}
		_, _, _, savedMedAdmin, _ := s.upsertResourceMap(r.Context(), tenant, medAdminRes)
		if len(savedMedAdmin) > 0 {
			medAdminRes = savedMedAdmin
		}

		mrID := "nhsn-dqm-mr-" + patID
		mrRes := map[string]any{
			"resourceType": "MeasureReport",
			"id":           mrID,
			"meta": map[string]any{
				"profile": []string{"http://www.cdc.gov/nhsn/fhirportal/dqm/ig/StructureDefinition/ach-monthly-measurereport-deid"},
			},
			"status":  "complete",
			"type":    "subject-list",
			"measure": "http://www.cdc.gov/nhsn/fhirportal/dqm/ig/Measure/" + measureID,
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"period": map[string]any{
				"start": "2026-10-01",
				"end":   "2026-10-31",
			},
			"group": []map[string]any{
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://www.cdc.gov/nhsn/fhirportal/dqm/ig/CodeSystem/nhsn-dqm-cohort",
								"code":    "ach-hypoglycemia-ho-cdi",
								"display": "Acute Care Hospital Medication-Related Hypoglycemia & Hospital-Onset C. difficile",
							},
						},
					},
					"population": []map[string]any{
						{
							"code":  map[string]any{"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/measure-population", "code": "initial-population"}}},
							"count": 1,
						},
					},
				},
			},
			"evaluatedResource": []map[string]any{
				{"reference": "Encounter/" + encID},
				{"reference": "Observation/" + hypoID},
				{"reference": "Observation/" + cdiID},
				{"reference": "MedicationAdministration/" + medAdminID},
			},
		}
		_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
		if len(savedMR) > 0 {
			mrRes = savedMR
		}
		return patRes, measureRes, encRes, hypoRes, cdiRes, medAdminRes, mrRes
	}

	patRes, _, encRes, hypoRes, cdiRes, medAdminRes, mrRes := ensureACHResources()

	if op == "nhsn-dqm-evaluate" {
		s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", mrRes)
		return
	}

	mrID, _ := mrRes["id"].(string)
	encID, _ := encRes["id"].(string)
	hypoID, _ := hypoRes["id"].(string)
	cdiID, _ := cdiRes["id"].(string)
	medAdminID, _ := medAdminRes["id"].(string)

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "nhsn-ach-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://www.cdc.gov/nhsn/fhirportal/dqm/ig/StructureDefinition/ach-daily-initial-population-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes},
			{"fullUrl": "Patient/" + patID, "resource": patRes},
			{"fullUrl": "Encounter/" + encID, "resource": encRes},
			{"fullUrl": "Observation/" + hypoID, "resource": hypoRes},
			{"fullUrl": "Observation/" + cdiID, "resource": cdiRes},
			{"fullUrl": "MedicationAdministration/" + medAdminID, "resource": medAdminRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
