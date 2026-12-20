package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

// handlePACIOAdvanceDirectives implements HL7 PACIO Advance Directives Interoperability (ADI v1.0.0)
// Patient/{id}/$adi-record & Composition/$adi-document.
func (s *Server) handlePACIOAdvanceDirectives(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PACIO ADI operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	patID := cleanID(r.PathValue("id"))
	if qPat := strings.TrimSpace(r.URL.Query().Get("patient")); patID == "" && qPat != "" {
		patID = cleanID(strings.TrimPrefix(qPat, "Patient/"))
	}
	cprPreference := "Attempt cardiopulmonary resuscitation (Full Code)"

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
							case "patient", "subject":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(val, "Patient/"))
								}
							case "cprPreference", "preference":
								if val != "" {
									cprPreference = val
								}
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
	nowStr := time.Now().UTC().Format(time.RFC3339)

	consentID := "pacio-adi-consent-" + patID
	consentRes := map[string]any{
		"resourceType": "Consent",
		"id":           consentID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-adi/StructureDefinition/PADI-Consent"},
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
						"display": "Advance directives",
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

	prefObsID := "pacio-adi-pref-" + patID
	prefObs := map[string]any{
		"resourceType": "Observation",
		"id":           prefObsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-adi/StructureDefinition/PADI-CareExperiencePreference"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-category",
						"code":    "treatment-intervention-preference",
						"display": "Treatment Intervention Preference",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "75773-2",
					"display": "Goals, preferences, and priorities for care experience",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueString":       cprPreference,
	}
	_, _, _, savedPref, _ := s.upsertResourceMap(r.Context(), tenant, prefObs)
	if len(savedPref) > 0 {
		prefObs = savedPref
	}

	compID := "pacio-adi-comp-" + patID
	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-adi/StructureDefinition/PADI-PACComposition"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "42348-3",
					"display": "Advance directives",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author": []map[string]any{
			{"reference": "Patient/" + patID},
		},
		"title": "Person-Authored Advance Directive Information (PACIO ADI)",
		"section": []map[string]any{
			{
				"title": "Advance Directive Care Experience & Treatment Preferences",
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "75773-2",
							"display": "Goals, preferences, and priorities for care experience",
						},
					},
				},
				"entry": []map[string]any{
					{"reference": "Consent/" + consentID},
					{"reference": "Observation/" + prefObsID},
				},
			},
		},
	}
	_, _, _, savedComp, _ := s.upsertResourceMap(r.Context(), tenant, compRes)
	if len(savedComp) > 0 {
		compRes = savedComp
	}

	if op == "$adi-document" {
		docBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "pacio-adi-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-adi/StructureDefinition/PADI-AdvanceDirectiveBundle"},
			},
			"identifier": map[string]any{
				"system": "http://hl7.org/fhir/us/pacio-adi/bundle-id",
				"value":  "ADI-DOC-" + patID,
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + compID, "resource": compRes},
				{"fullUrl": "Consent/" + consentID, "resource": consentRes},
				{"fullUrl": "Observation/" + prefObsID, "resource": prefObs},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", docBundle)
		return
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":     "consent",
				"resource": consentRes,
			},
			{
				"name":     "preferenceObservation",
				"resource": prefObs,
			},
			{
				"name":     "adiComposition",
				"resource": compRes,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handlePACIOCognitiveStatus implements HL7 PACIO Cognitive Status (PACIO CS v1.0.0):
//   - POST /fhir/r4/{tenant}/Patient/{id}/$pacio-cognitive-assess
//   - POST /fhir/r4/{tenant}/Patient/$pacio-cognitive-assess
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$pacio-cognitive-summary
//   - GET/POST /fhir/r4/{tenant}/Patient/$pacio-cognitive-summary
func (s *Server) handlePACIOCognitiveStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PACIO Cognitive Status operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	if resID == "" {
		resID = cleanID(strings.TrimPrefix(firstNonEmptyStr(r.URL.Query().Get("patient"), r.URL.Query().Get("subject"), r.URL.Query().Get("id")), "Patient/"))
	}
	bimsScore := 14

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
							case "bimsScore":
								if vi, ok := pm["valueInteger"].(float64); ok && vi >= 0 {
									bimsScore = int(vi)
								}
							}
						}
					}
				}
			}
		}
	}

	patID := firstNonEmptyStr(resID, "example-patient-1")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	qrID := "pacio-cs-qr-" + patID
	qrRes := map[string]any{
		"resourceType": "QuestionnaireResponse",
		"id":           qrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-cs/StructureDefinition/pacio-cs-QuestionnaireResponse"},
		},
		"questionnaire": "http://hl7.org/fhir/us/pacio-cs/Questionnaire/MDS3.0-NC-1.17",
		"status":        "completed",
		"subject":       map[string]any{"reference": "Patient/" + patID},
		"authored":      nowStr,
	}
	_, _, _, savedQR, _ := s.upsertResourceMap(r.Context(), tenant, qrRes)
	if len(savedQR) > 0 {
		qrRes = savedQR
	}

	obsID := "pacio-cs-bims-" + patID
	obsRes := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-cs/StructureDefinition/pacio-cs-Observation"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "survey"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "52491-8",
					"display": "Brief interview for mental status [BIMS] total score - Reported",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueInteger":      bimsScore,
		"derivedFrom": []map[string]any{
			{"reference": "QuestionnaireResponse/" + qrID},
		},
	}
	_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
	if len(savedObs) > 0 {
		obsRes = savedObs
	}

	if op == "$pacio-cognitive-assess" {
		cogStatus := "cognitively-intact"
		if bimsScore < 13 {
			cogStatus = "moderate-impairment"
		}
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "cognitiveStatus", "valueCode": cogStatus},
				{"name": "questionnaireResponse", "resource": qrRes},
				{"name": "bimsObservation", "resource": obsRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pacio-cs-summary-" + patID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Observation/" + obsID, "resource": obsRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "QuestionnaireResponse/" + qrID, "resource": qrRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePACIOReassessmentTimepoints implements HL7 PACIO Re-Assessment Timepoints (PACIO RT v1.0.0):
//   - POST /fhir/r4/{tenant}/Encounter/{id}/$pacio-timepoint
//   - POST /fhir/r4/{tenant}/Encounter/$pacio-timepoint
//   - GET/POST /fhir/r4/{tenant}/Encounter/{id}/$pacio-timepoints
//   - GET/POST /fhir/r4/{tenant}/Encounter/$pacio-timepoints
func (s *Server) handlePACIOReassessmentTimepoints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PACIO Re-Assessment Timepoints operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))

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
							if (name == "patient" || name == "subject") && patParam == "" && val != "" {
								patParam = val
							}
							if name == "encounter" && resID == "" && val != "" {
								resID = strings.TrimPrefix(val, "Encounter/")
							}
						}
					}
				}
			}
		}
	}

	encID := firstNonEmptyStr(resID, "pacio-rt-enc-1")
	patRef := firstNonEmptyStr(patParam, "Patient/example-patient-1")
	if !strings.Contains(patRef, "/") {
		patRef = "Patient/" + patRef
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	tpEncID := "pacio-rt-" + encID
	tpEncRes := map[string]any{
		"resourceType": "Encounter",
		"id":           tpEncID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-rt/StructureDefinition/pacio-rt-reassessment-timepoint-encounter"},
		},
		"status": "finished",
		"class": map[string]any{
			"system":  "http://hl7.org/fhir/us/pacio-rt/CodeSystem/timepoint-class-cs",
			"code":    "SNF",
			"display": "skilled nursing facility",
		},
		"type": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/pacio-rt/CodeSystem/timepoint-entity-cs",
						"code":    "payer",
						"display": "Payer",
					},
				},
			},
		},
		"subject": map[string]any{"reference": patRef},
		"period":  map[string]any{"start": nowStr, "end": nowStr},
		"partOf":  map[string]any{"reference": "Encounter/" + encID},
	}
	_, _, _, savedTpEnc, _ := s.upsertResourceMap(r.Context(), tenant, tpEncRes)
	if len(savedTpEnc) > 0 {
		tpEncRes = savedTpEnc
	}

	ciID := "pacio-rt-ci-" + encID
	ciRes := map[string]any{
		"resourceType": "ClinicalImpression",
		"id":           ciID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-rt/StructureDefinition/pacio-rt-clinical-impression"},
		},
		"status":            "completed",
		"subject":           map[string]any{"reference": patRef},
		"encounter":         map[string]any{"reference": "Encounter/" + tpEncID},
		"effectiveDateTime": nowStr,
		"summary":           "Post-acute SNF 14-day MDS 3.0 re-assessment timepoint completed; functional and cognitive trajectory stable.",
	}
	_, _, _, savedCI, _ := s.upsertResourceMap(r.Context(), tenant, ciRes)
	if len(savedCI) > 0 {
		ciRes = savedCI
	}

	if op == "$pacio-timepoint" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "timepointEncounter", "resource": tpEncRes},
				{"name": "clinicalImpression", "resource": ciRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pacio-rt-bundle-" + encID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Encounter/" + tpEncID, "resource": tpEncRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "ClinicalImpression/" + ciID, "resource": ciRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePACIOPFE implements HL7 PACIO Personal Functioning and Engagement (PACIO PFE v1.0.0):
//   - POST /fhir/r4/{tenant}/Patient/{id}/$pacio-pfe-record
//   - POST /fhir/r4/{tenant}/Patient/$pacio-pfe-record
//   - GET/POST /fhir/r4/{tenant}/Patient/{id}/$pacio-pfe-summary
//   - GET/POST /fhir/r4/{tenant}/Patient/$pacio-pfe-summary
func (s *Server) handlePACIOPFE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PACIO PFE operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	if resID == "" {
		resID = cleanID(strings.TrimPrefix(firstNonEmptyStr(r.URL.Query().Get("patient"), r.URL.Query().Get("subject"), r.URL.Query().Get("id")), "Patient/"))
	}
	icfCode := "d450"
	goalText := "Walk 150 feet independently with rolling walker within 14 days"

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
							case "icfCode":
								if val != "" {
									icfCode = val
								}
							case "goal":
								if val != "" {
									goalText = val
								}
							}
						}
					}
				}
			}
		}
	}

	patID := firstNonEmptyStr(resID, "example-patient-1")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	obsID := "pacio-pfe-obs-" + patID
	obsRes := map[string]any{
		"resourceType": "Observation",
		"id":           obsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-pfe/StructureDefinition/pacio-pfe-observation-single"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{"system": "http://hl7.org/fhir/us/core/CodeSystem/us-core-category", "code": "functional-status", "display": "Functional Status"},
					{"system": "http://hl7.org/fhir/sid/icf-nl", "code": icfCode, "display": "Walking"},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "89392-5",
					"display": "Walk 150 feet - functional ability during 3 day assessment period [CMS Assessment]",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{"system": "http://loinc.org", "code": "LA10055-4", "display": "Supervision or touching assistance"},
			},
		},
	}
	_, _, _, savedObs, _ := s.upsertResourceMap(r.Context(), tenant, obsRes)
	if len(savedObs) > 0 {
		obsRes = savedObs
	}

	goalID := "pacio-pfe-goal-" + patID
	goalRes := map[string]any{
		"resourceType": "Goal",
		"id":           goalID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-pfe/StructureDefinition/pacio-pfe-goal"},
		},
		"lifecycleStatus": "active",
		"description": map[string]any{
			"text": goalText,
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"addresses": []map[string]any{
			{"reference": "Observation/" + obsID},
		},
	}
	_, _, _, savedGoal, _ := s.upsertResourceMap(r.Context(), tenant, goalRes)
	if len(savedGoal) > 0 {
		goalRes = savedGoal
	}

	if op == "$pacio-pfe-record" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{"name": "pfeObservation", "resource": obsRes},
				{"name": "pfeGoal", "resource": goalRes},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pacio-pfe-summary-" + patID,
		"type":         "searchset",
		"total":        2,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Observation/" + obsID, "resource": obsRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Goal/" + goalID, "resource": goalRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
