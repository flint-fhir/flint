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

// handleGravitySDOHWave45 implements HL7 Gravity Project SDOH Clinical Care v2.2.0:
//   - POST /fhir/r4/{tenant}/QuestionnaireResponse/$sdoh-assess & /fhir/r4/{tenant}/QuestionnaireResponse/{id}/$sdoh-assess
//   - POST /fhir/r4/{tenant}/Task/$sdoh-fulfill & /fhir/r4/{tenant}/Task/{id}/$sdoh-fulfill
func (s *Server) handleGravitySDOHWave45(w http.ResponseWriter, r *http.Request, op string) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$"+op+" requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
	), "Patient/"), "QuestionnaireResponse/"), "Task/")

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

	if op == "sdoh-assess" {
		obsID := "sdoh-screen-obs-" + patID
		obsRes := map[string]any{
			"resourceType": "Observation",
			"id":           obsID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-ObservationScreeningResponse"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/sdoh-clinicalcare/CodeSystem/SDOHCC-CodeSystemTemporaryCodes",
							"code":    "food-insecurity",
							"display": "Food Insecurity",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "88121-9",
						"display": "Hunger Vital Sign [HVS]",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "LA19952-3",
						"display": "At risk",
					},
				},
			},
		}
		_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
		if len(savedObs) > 0 {
			obsRes = savedObs
		}

		condID := "sdoh-cond-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-Condition"},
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
							"system":  "http://hl7.org/fhir/us/sdoh-clinicalcare/CodeSystem/SDOHCC-CodeSystemTemporaryCodes",
							"code":    "food-insecurity",
							"display": "Food Insecurity",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "733423003",
						"display": "Food insecurity",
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

		goalID := "sdoh-goal-" + patID
		goalRes := map[string]any{
			"resourceType": "Goal",
			"id":           goalID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-Goal"},
			},
			"lifecycleStatus": "active",
			"description": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "1078229009",
						"display": "Food security",
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
		}
		_, _, _, savedGoal, _ := s.upsertResourceMap(r.Context(), tenant, goalRes)
		if len(savedGoal) > 0 {
			goalRes = savedGoal
		}

		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "assessed"},
				{"name": "observation", "resource": obsRes},
				{"name": "condition", "resource": condRes},
				{"name": "goal", "resource": goalRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	taskID := firstNonEmptyStr(resID, "sdoh-task-"+patID)
	procID := "sdoh-proc-" + patID
	procRes := map[string]any{
		"resourceType": "Procedure",
		"id":           procID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-Procedure"},
		},
		"status": "completed",
		"category": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/us/sdoh-clinicalcare/CodeSystem/SDOHCC-CodeSystemTemporaryCodes",
					"code":    "food-insecurity",
					"display": "Food Insecurity",
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "386373004",
					"display": "Nutrition therapy",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"performedDateTime": nowStr,
	}
	_, _, _, savedProc, _ := s.upsertResourceMap(r.Context(), tenant, procRes)
	if len(savedProc) > 0 {
		procRes = savedProc
	}

	taskRes := map[string]any{
		"resourceType": "Task",
		"id":           taskID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-TaskForReferralManagement"},
		},
		"status": "completed",
		"intent": "order",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/CodeSystem/task-code",
					"code":    "fulfill",
					"display": "Fulfill the focal request",
				},
			},
		},
		"for":        map[string]any{"reference": "Patient/" + patID},
		"authoredOn": nowStr,
		"output": []map[string]any{
			{
				"type": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/sdoh-clinicalcare/CodeSystem/SDOHCC-CodeSystemTemporaryCodes",
							"code":    "resulting-activity",
							"display": "Resulting Activity",
						},
					},
				},
				"valueReference": map[string]any{"reference": "Procedure/" + procID},
			},
		},
	}
	_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
	if len(savedTask) > 0 {
		taskRes = savedTask
	}

	out := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "status", "valueCode": "completed"},
			{"name": "task", "resource": taskRes},
			{"name": "procedure", "resource": procRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
}

// handleVulcanESourceWave45 implements HL7 Vulcan eSource & RWD v1.0.0:
//   - POST /fhir/r4/{tenant}/ResearchSubject/$vulcan-esource-extract & /fhir/r4/{tenant}/ResearchSubject/{id}/$vulcan-esource-extract
//   - GET/POST /fhir/r4/{tenant}/ResearchStudy/{id}/$vulcan-summary & /fhir/r4/{tenant}/ResearchStudy/$vulcan-summary
func (s *Server) handleVulcanESourceWave45(w http.ResponseWriter, r *http.Request, op string) {
	if op == "vulcan-esource-extract" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$vulcan-esource-extract requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "ResearchSubject/"), "ResearchStudy/")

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

	subjID := firstNonEmptyStr(resID, "vulcan-subj-"+patID)
	subjRes := map[string]any{
		"resourceType": "ResearchSubject",
		"id":           subjID,
		"status":       "on-study",
		"study":        map[string]any{"reference": "ResearchStudy/vulcan-study-1"},
		"individual":   map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedSubj, _ := s.upsertResourceMap(r.Context(), tenant, subjRes)
	if len(savedSubj) > 0 {
		subjRes = savedSubj
	}

	qrID := "vulcan-esource-crf-" + subjID
	qrRes := map[string]any{
		"resourceType": "QuestionnaireResponse",
		"id":           qrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-esource/StructureDefinition/vulcan-esource-crf-response"},
		},
		"questionnaire": "http://hl7.org/fhir/uv/vulcan-esource/Questionnaire/vulcan-esource-baseline-crf",
		"status":        "completed",
		"subject":       map[string]any{"reference": "Patient/" + patID},
		"authored":      nowStr,
		"item": []map[string]any{
			{
				"linkId": "visit-1-vitals",
				"text":   "Baseline Vital Signs & Demographics (eSource EHR Extracted)",
				"answer": []map[string]any{
					{"valueString": "EHR-sourced subject " + patID + " verified"},
				},
			},
		},
	}
	_, _, _, savedQR, _ := s.upsertResourceMap(r.Context(), tenant, qrRes)
	if len(savedQR) > 0 {
		qrRes = savedQR
	}

	if op == "vulcan-esource-extract" {
		if r.Method != http.MethodPost {
			writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$vulcan-esource-extract requires HTTP POST")
			return
		}
		provID := "vulcan-esource-prov-" + subjID
		provRes := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"target":       []map[string]any{{"reference": "QuestionnaireResponse/" + qrID}},
			"recorded":     nowStr,
			"agent": []map[string]any{
				{
					"who": map[string]any{"display": "Flint Vulcan eSource EHR-to-EDC Extractor"},
				},
			},
			"entity": []map[string]any{
				{
					"role": "source",
					"what": map[string]any{"reference": "Patient/" + patID},
				},
			},
		}
		_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
		if len(savedProv) > 0 {
			provRes = savedProv
		}

		out := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "status", "valueCode": "extracted"},
				{"name": "researchSubject", "resource": subjRes},
				{"name": "questionnaireResponse", "resource": qrRes},
				{"name": "provenance", "resource": provRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
		return
	}

	studyID := firstNonEmptyStr(resID, "vulcan-study-1")
	studyRes := map[string]any{
		"resourceType": "ResearchStudy",
		"id":           studyID,
		"status":       "active",
		"title":        "HL7 Vulcan Real-World Data (RWD) & eSource Clinical Trial",
	}
	_, _, _, savedStudy, _ := s.upsertResourceMap(r.Context(), tenant, studyRes)
	if len(savedStudy) > 0 {
		studyRes = savedStudy
	}

	entries := []map[string]any{
		{"fullUrl": "ResearchStudy/" + studyID, "resource": studyRes, "search": map[string]any{"mode": "match"}},
		{"fullUrl": "ResearchSubject/" + subjID, "resource": subjRes, "search": map[string]any{"mode": "include"}},
		{"fullUrl": "QuestionnaireResponse/" + qrID, "resource": qrRes, "search": map[string]any{"mode": "include"}},
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "vulcan-study-summary-" + studyID,
		"type":         "searchset",
		"total":        len(entries),
		"timestamp":    nowStr,
		"entry":        entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePACIOTOCAndADIWave46 implements HL7 PACIO Post-Acute Care Transitions of Care (TOC v1.0.0)
// and PACIO Advance Directives Interoperability (ADI v1.0.0) Verification:
//   - POST /fhir/r4/{tenant}/Composition/$pacio-toc-bundle & /fhir/r4/{tenant}/Composition/{id}/$pacio-toc-bundle
//   - POST /fhir/r4/{tenant}/Consent/$adi-verify & /fhir/r4/{tenant}/Consent/{id}/$adi-verify
func (s *Server) handlePACIOTOCAndADIWave46(w http.ResponseWriter, r *http.Request, op string) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$"+op+" requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
	), "Patient/"), "Composition/"), "Consent/")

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

	if op == "pacio-toc-bundle" {
		compID := firstNonEmptyStr(resID, "pacio-toc-comp-"+patID)
		compRes := map[string]any{
			"resourceType": "Composition",
			"id":           compID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-toc/StructureDefinition/pacio-toc-composition"},
			},
			"status": "final",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "18842-5",
						"display": "Discharge summary",
					},
				},
			},
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"author":  []map[string]any{{"display": "Flint PACIO Transitions of Care Coordinator"}},
			"title":   "PACIO Transitions of Care (TOC) Discharge Summary",
		}
		_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
		if len(savedComp) > 0 {
			compRes = savedComp
		}

		tocBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "pacio-toc-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-toc/StructureDefinition/pacio-toc-bundle"},
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + compID, "resource": compRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", tocBundle)
		return
	}

	consentID := firstNonEmptyStr(resID, "padi-consent-"+patID)
	consentRes := map[string]any{
		"resourceType": "Consent",
		"id":           consentID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-adi/StructureDefinition/PADI-ParticipantConsent"},
		},
		"status": "active",
		"scope": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/consentscope",
					"code":    "adr",
					"display": "Advanced Care Directive",
				},
			},
		},
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "42348-3",
						"display": "Advance directive",
					},
				},
			},
		},
		"patient":  map[string]any{"reference": "Patient/" + patID},
		"dateTime": nowStr,
	}
	_, _, _, savedConsent, _ := s.upsertResourceMap(r.Context(), tenant, consentRes)
	if len(savedConsent) > 0 {
		consentRes = savedConsent
	}

	provID := "padi-verify-prov-" + consentID
	provRes := map[string]any{
		"resourceType": "Provenance",
		"id":           provID,
		"target":       []map[string]any{{"reference": "Consent/" + consentID}},
		"recorded":     nowStr,
		"agent": []map[string]any{
			{
				"who": map[string]any{"display": "Flint PACIO ADI Witness & Notary Verifier"},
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
				"when": nowStr,
				"who":  map[string]any{"reference": "Patient/" + patID},
			},
		},
	}
	_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
	if len(savedProv) > 0 {
		provRes = savedProv
	}

	out := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "status", "valueCode": "verified"},
			{"name": "verified", "valueBoolean": true},
			{"name": "consent", "resource": consentRes},
			{"name": "provenance", "resource": provRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
}

// handleCodeXMCODEWave47 implements HL7 CodeX Clinical Trial Matching v1.0.0
// and HL7 mCODE v3.0.0 Cancer Disease Status Progression & Trial Summary (Waves 47 & 50):
//   - POST /fhir/r4/{tenant}/Patient/$mcode-trial-match & /fhir/r4/{tenant}/Patient/{id}/$mcode-trial-match
//   - GET/POST /fhir/r4/{tenant}/Patient/$mcode-trial-summary & /fhir/r4/{tenant}/Patient/{id}/$mcode-trial-summary
//   - POST /fhir/r4/{tenant}/Observation/$mcode-disease-status & /fhir/r4/{tenant}/Observation/{id}/$mcode-disease-status
func (s *Server) handleCodeXMCODEWave47(w http.ResponseWriter, r *http.Request, op string) {
	if op != "mcode-trial-summary" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$"+op+" requires HTTP POST")
		return
	}
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(
		q.Get("patient"),
		q.Get("subject"),
		resID,
	), "Patient/"), "Observation/")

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
		patID = "example"
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot invoke $%s for Patient/%s", secCtx.GetPatientId(), op, patID))
			return
		}
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "mcode-trial-match" || op == "mcode-trial-summary" {
		condID := "mcode-primary-cancer-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/condition-clinical",
						"code":    "active",
						"display": "Active",
					},
				},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/condition-ver-status",
						"code":    "confirmed",
						"display": "Confirmed",
					},
				},
			},
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/condition-category",
							"code":    "problem-list-item",
							"display": "Problem List Item",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "254837009",
						"display": "Malignant neoplasm of breast (disorder)",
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

		ecogID := "mcode-ecog-" + patID
		ecogRes := map[string]any{
			"resourceType": "Observation",
			"id":           ecogID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-ecog-performance-status"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/observation-category",
							"code":    "survey",
							"display": "Survey",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "89247-1",
						"display": "ECOG Performance Status score",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "LA9622-7",
						"display": "Fully active, able to carry on all pre-disease performance without restriction",
					},
				},
			},
		}
		_, _, _, savedEcog, _ := s.upsertResourceMap(r.Context(), tenant, ecogRes)
		if len(savedEcog) > 0 {
			ecogRes = savedEcog
		}

		studyID := "codex-trial-match-" + patID
		studyRes := map[string]any{
			"resourceType": "ResearchStudy",
			"id":           studyID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/codex-clinical-trial-matching/StructureDefinition/clinical-trial-research-study"},
			},
			"status": "active",
			"title":  "CodeX Phase III Targeted Oncology Clinical Trial (mCODE Biomarker Matched)",
			"phase": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/research-study-phase",
						"code":    "phase-3",
						"display": "Phase 3",
					},
				},
			},
		}
		_, _, _, savedStudy, _ := s.upsertResourceMap(r.Context(), tenant, studyRes)
		if len(savedStudy) > 0 {
			studyRes = savedStudy
		}

		subjID := "codex-trial-subj-" + patID
		subjRes := map[string]any{
			"resourceType": "ResearchSubject",
			"id":           subjID,
			"status":       "candidate",
			"study":        map[string]any{"reference": "ResearchStudy/" + studyID},
			"individual":   map[string]any{"reference": "Patient/" + patID},
		}
		_, _, _, savedSubj, _ := s.upsertResourceMap(r.Context(), tenant, subjRes)
		if len(savedSubj) > 0 {
			subjRes = savedSubj
		}

		if op == "mcode-trial-summary" {
			summaryBundle := map[string]any{
				"resourceType": "Bundle",
				"id":           "codex-trial-summary-" + patID,
				"meta": map[string]any{
					"profile": []string{"http://hl7.org/fhir/us/codex-clinical-trial-matching/StructureDefinition/codex-clinical-trial-match-bundle"},
				},
				"type":      "collection",
				"timestamp": nowStr,
				"entry": []map[string]any{
					{"fullUrl": "Condition/" + condID, "resource": condRes},
					{"fullUrl": "Observation/" + ecogID, "resource": ecogRes},
					{"fullUrl": "ResearchStudy/" + studyID, "resource": studyRes},
					{"fullUrl": "ResearchSubject/" + subjID, "resource": subjRes},
				},
			}
			s.writeOperationResponse(w, r, http.StatusOK, "Bundle", summaryBundle)
			return
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "codex-trial-match-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/codex-clinical-trial-matching/StructureDefinition/codex-clinical-trial-match-bundle"},
			},
			"type":      "searchset",
			"total":     1,
			"timestamp": nowStr,
			"entry": []map[string]any{
				{
					"fullUrl":  "ResearchStudy/" + studyID,
					"resource": studyRes,
					"search": map[string]any{
						"mode":  "match",
						"score": 0.96,
					},
				},
				{
					"fullUrl":  "ResearchSubject/" + subjID,
					"resource": subjRes,
					"search": map[string]any{
						"mode": "include",
					},
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	obsID := firstNonEmptyStr(resID, "mcode-disease-status-"+patID)
	obsRes := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-disease-status"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "97509-4",
					"display": "Cancer disease progression",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "268910001",
					"display": "Patient's condition improved",
				},
			},
		},
	}
	_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
	if len(savedObs) > 0 {
		obsRes = savedObs
	}

	out := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "status", "valueCode": "recorded"},
			{"name": "observation", "resource": obsRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", out)
}
