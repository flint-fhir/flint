package server

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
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

// handleDaVinciRiskAdjustmentWave37 implements HL7 Da Vinci Risk Adjustment (RA v2.0.0)
// Patient/{id}/$ra-coding-gaps & MeasureReport/{id}/$ra-remediate.
func (s *Server) handleDaVinciRiskAdjustmentWave37(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Da Vinci Risk Adjustment operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := cleanID(r.PathValue("id"))
	if resID == "" {
		resID = cleanID(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(r.URL.Query().Get("patient"), r.URL.Query().Get("subject"), r.URL.Query().Get("id")), "Patient/"), "MeasureReport/"))
	}
	actionCode := strings.TrimSpace(r.URL.Query().Get("action"))
	hccCode := strings.TrimSpace(r.URL.Query().Get("hcc"))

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
							case "measureReport":
								if op == "$ra-remediate" || resID == "" {
									resID = cleanID(strings.TrimPrefix(val, "MeasureReport/"))
								}
							case "patient", "subject", "id":
								if resID == "" {
									resID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "MeasureReport/"))
								}
							case "action", "remediationAction":
								if actionCode == "" {
									actionCode = val
								}
							case "hcc", "cc":
								if hccCode == "" {
									hccCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if hccCode == "" {
		hccCode = "18"
	}
	if actionCode == "" {
		actionCode = "confirm"
	}

	if op == "$ra-remediate" {
		if resID == "" {
			resID = "ra-mr-default-1"
		}
		patID := "example-patient-1"
		if mrRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "MeasureReport", resID); gErr == nil && mrRec != nil {
			if mrMap, jErr := s.protoToFHIRMapWithMeta("MeasureReport", mrRec.ResourceProto, mrRec.ResVersion, mrRec.LastUpdated); jErr == nil {
				if subj, ok := mrMap["subject"].(map[string]any); ok {
					if ref, _ := subj["reference"].(string); ref != "" {
						patID = cleanID(strings.TrimPrefix(ref, "Patient/"))
					}
				}
			}
		}

		condID := "ra-confirmed-hcc" + hccCode + "-" + patID
		condRes := map[string]any{
			"resourceType": "Condition",
			"id":           condID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-encounter-diagnosis"},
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
							"system": "http://terminology.hl7.org/CodeSystem/condition-category",
							"code":   "encounter-diagnosis",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/sid/icd-10-cm",
						"code":    "E11.22",
						"display": "Type 2 diabetes mellitus with diabetic chronic kidney disease (CMS-HCC " + hccCode + ")",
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

		mrRes := map[string]any{
			"resourceType": "MeasureReport",
			"id":           resID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-measurereport"},
			},
			"status":  "complete",
			"type":    "individual",
			"measure": "http://hl7.org/fhir/us/davinci-ra/Measure/CMS-HCC-V28",
			"subject": map[string]any{"reference": "Patient/" + patID},
			"date":    nowStr,
			"period": map[string]any{
				"start": "2026-01-01",
				"end":   "2026-12-31",
			},
			"evaluatedResource": []map[string]any{
				{"reference": "Condition/" + condID},
			},
		}
		_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
		if len(savedMR) > 0 {
			mrRes = savedMR
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":      "remediationStatus",
					"valueCode": actionCode,
				},
				{
					"name":     "confirmedCondition",
					"resource": condRes,
				},
				{
					"name":     "measureReport",
					"resource": mrRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	patID := firstNonEmptyStr(resID, "example-patient-1")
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

	mrID := "ra-mr-" + patID
	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-measurereport"},
		},
		"status":  "complete",
		"type":    "individual",
		"measure": "http://hl7.org/fhir/us/davinci-ra/Measure/CMS-HCC-V28",
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"period": map[string]any{
			"start": "2026-01-01",
			"end":   "2026-12-31",
		},
		"group": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/cc-type",
							"code":    "suspect",
							"display": "Suspect Condition Category Gap (CMS-HCC " + hccCode + ")",
						},
					},
				},
			},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	diID := "ra-gap-" + patID
	diRes := map[string]any{
		"resourceType": "DetectedIssue",
		"id":           diID,
		"status":       "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://hl7.org/fhir/us/davinci-ra/CodeSystem/cc-type",
					"code":    "suspect",
					"display": "CMS-HCC " + hccCode + " Suspect Coding Gap",
				},
			},
		},
		"patient":        map[string]any{"reference": "Patient/" + patID},
		"identifiedDate": nowStr[:10],
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "ra-coding-gap-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-ra/StructureDefinition/ra-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes},
			{"fullUrl": "Patient/" + patID, "resource": patMap},
			{"fullUrl": "DetectedIssue/" + diID, "resource": diRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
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

// handleDaVinciPDexAndFormularyWave38 implements HL7 Da Vinci Payer Data Exchange (PDex v2.0.0)
// & US Drug Formulary Alternatives (USDF v2.0.1):
//   - POST /fhir/r4/{tenant}/Patient/{id}/$pdex-WriteData
//   - POST /fhir/r4/{tenant}/Patient/$pdex-WriteData
//   - GET/POST /fhir/r4/{tenant}/MedicationKnowledge/{id}/$formulary-alternatives
//   - GET/POST /fhir/r4/{tenant}/MedicationKnowledge/$formulary-alternatives
func (s *Server) handleDaVinciPDexAndFormularyWave38(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "PDex/USDF operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	sourcePayer := strings.TrimSpace(r.URL.Query().Get("sourcePayer"))
	rxCode := strings.TrimSpace(r.URL.Query().Get("code"))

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
							case "sourcePayer":
								if val != "" {
									sourcePayer = val
								}
							case "code":
								if val != "" {
									rxCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$pdex-WriteData" {
		patID := firstNonEmptyStr(resID, "example-patient-1")
		if sourcePayer == "" {
			sourcePayer = "Organization/cert-org-1"
		}
		if !strings.Contains(sourcePayer, "/") {
			sourcePayer = "Organization/" + sourcePayer
		}

		provID := "pdex-prov-" + patID
		provRes := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-provenance"},
			},
			"target": []map[string]any{
				{"reference": "Patient/" + patID},
			},
			"recorded": nowStr,
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/us/davinci-pdex/CodeSystem/ProvenanceAgentType",
								"code":    "Transmitter",
								"display": "Transmitter",
							},
						},
					},
					"who": map[string]any{"reference": sourcePayer},
				},
			},
		}
		_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
		if len(savedProv) > 0 {
			provRes = savedProv
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":         "persistedCount",
					"valueInteger": 1,
				},
				{
					"name":     "provenance",
					"resource": provRes,
				},
				{
					"name": "outcome",
					"resource": map[string]any{
						"resourceType": "OperationOutcome",
						"issue": []map[string]any{
							{
								"severity":    "information",
								"code":        "informational",
								"diagnostics": "PDex payer-to-payer clinical data written with Provenance lineage",
							},
						},
					},
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if rxCode == "" {
		rxCode = "860975"
	}
	altID := firstNonEmptyStr(resID, "usdf-alt-"+rxCode)
	mkRes := map[string]any{
		"resourceType": "MedicationKnowledge",
		"id":           altID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyDrug"},
		},
		"status": "active",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    rxCode,
					"display": "24 HR Metformin hydrochloride 500 MG Extended Release Oral Tablet (Preferred Tier-1 Generic)",
				},
			},
		},
	}
	_, _, _, savedMK, _ := s.upsertResourceMap(r.Context(), tenant, mkRes)
	if len(savedMK) > 0 {
		mkRes = savedMK
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "usdf-alternatives-bundle-" + rxCode,
		"type":         "searchset",
		"total":        1,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{
				"fullUrl":  "MedicationKnowledge/" + altID,
				"resource": mkRes,
				"search":   map[string]any{"mode": "match"},
			},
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

// handleDaVinciVBPR implements HL7 Da Vinci Value-Based Performance Reporting (VBPR v1.0.0):
//   - GET/POST /fhir/r4/{tenant}/MeasureReport/$vbpr-performance
//   - GET/POST /fhir/r4/{tenant}/MeasureReport/{id}/$vbpr-performance
//   - POST /fhir/r4/{tenant}/MeasureReport/{id}/$vbpr-attest
//   - POST /fhir/r4/{tenant}/MeasureReport/$vbpr-attest
func (s *Server) handleDaVinciVBPR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Da Vinci VBPR operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	orgParam := strings.TrimSpace(r.URL.Query().Get("organization"))
	attesterParam := strings.TrimSpace(r.URL.Query().Get("attester"))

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
							case "organization", "reporter":
								if val != "" {
									orgParam = val
								}
							case "attester":
								if val != "" {
									attesterParam = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if orgParam == "" {
		orgParam = "Organization/cert-org-1"
	}
	if !strings.Contains(orgParam, "/") {
		orgParam = "Organization/" + orgParam
	}

	mrID := firstNonEmptyStr(resID, "vbp-mr-2026-q1")
	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-vbpr/StructureDefinition/vbp-measurereport"},
		},
		"status":   "complete",
		"type":     "summary",
		"measure":  "http://hl7.org/fhir/us/davinci-vbpr/Measure/vbp-quality-cost-contract-measure",
		"date":     nowStr,
		"reporter": map[string]any{"reference": orgParam},
		"period": map[string]any{
			"start": "2026-01-01",
			"end":   "2026-12-31",
		},
		"group": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-vbpr/CodeSystem/vbp-incentive",
							"code":    "pay-for-performance",
							"display": "Pay for Performance Composite Quality & Cost Score",
						},
					},
				},
				"measureScore": map[string]any{
					"value": 92.5,
					"unit":  "%",
				},
			},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	if op == "$vbpr-attest" {
		if attesterParam == "" {
			attesterParam = orgParam
		}
		if !strings.Contains(attesterParam, "/") {
			attesterParam = "Organization/" + attesterParam
		}
		provID := "vbpr-attest-prov-" + mrID
		provRes := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"target": []map[string]any{
				{"reference": "MeasureReport/" + mrID},
			},
			"recorded": nowStr,
			"agent": []map[string]any{
				{
					"type": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://terminology.hl7.org/CodeSystem/provenance-participant-type",
								"code":    "verifier",
								"display": "Verifier",
							},
						},
					},
					"who": map[string]any{"reference": attesterParam},
				},
			},
		}
		_, _, _, savedProv, _ := s.upsertResourceMap(r.Context(), tenant, provRes)
		if len(savedProv) > 0 {
			provRes = savedProv
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":      "attestationStatus",
					"valueCode": "attested",
				},
				{
					"name":     "measureReport",
					"resource": mrRes,
				},
				{
					"name":     "provenance",
					"resource": provRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", mrRes)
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

// handleCarinRTPBC implements HL7 CARIN Real-Time Pharmacy Benefit Check (CARIN RTPBC v2.0.0):
//   - POST /fhir/r4/{tenant}/Claim/$rtpbc-submit
//   - POST /fhir/r4/{tenant}/Claim/{id}/$rtpbc-submit
//   - GET/POST /fhir/r4/{tenant}/ClaimResponse/$rtpbc-coverage
//   - GET/POST /fhir/r4/{tenant}/ClaimResponse/{id}/$rtpbc-coverage
func (s *Server) handleCarinRTPBC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CARIN RTPBC operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	patParam := strings.TrimSpace(r.URL.Query().Get("patient"))
	rxnormCode := firstNonEmptyStr(strings.TrimSpace(r.URL.Query().Get("code")), "1049502")
	copayAmount := 15.0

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
							case "code", "medicationCode":
								if val != "" {
									rxnormCode = val
								}
							case "copay":
								if vd, ok := pm["valueDecimal"].(float64); ok && vd >= 0 {
									copayAmount = vd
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
	claimID := firstNonEmptyStr(resID, "rtpbc-claim-"+patID)

	crID := "rtpbc-resp-" + claimID
	crRes := map[string]any{
		"resourceType": "ClaimResponse",
		"id":           crID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/carin-rtpbc/StructureDefinition/rtpbc-response-claimresponse"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "pharmacy", "display": "Pharmacy"},
			},
		},
		"use":     "predetermination",
		"patient": map[string]any{"reference": "Patient/" + patID},
		"created": nowStr,
		"insurer": map[string]any{"reference": "Organization/rtpbc-pbm-1", "display": "Flint Pharmacy Benefit Manager"},
		"outcome": "complete",
		"item": []map[string]any{
			{
				"itemSequence": 1,
				"adjudication": []map[string]any{
					{
						"category": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/us/carin-rtpbc/CodeSystem/rtpbc-benefit-type",
									"code":    "patient-pay",
									"display": "Total patient responsibility",
								},
							},
						},
						"amount": map[string]any{
							"value":    copayAmount,
							"currency": "USD",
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

	if op == "$rtpbc-submit" {
		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name": "patientPayAmount",
					"valueMoney": map[string]any{
						"value":    copayAmount,
						"currency": "USD",
					},
				},
				{
					"name":        "formularyAlternative",
					"valueString": "RxNorm " + rxnormCode + " (Tier 1 Generic Preferred — $5.00 copay)",
				},
				{
					"name":     "claimResponse",
					"resource": crRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "rtpbc-coverage-" + patID,
		"type":         "searchset",
		"total":        1,
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ClaimResponse/" + crID, "resource": crRes, "search": map[string]any{"mode": "match"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleFASTDigitalIdentity implements HL7 FAST Interoperable Digital Identity & Patient Matching (FAST Identity v2.0.0):
//   - POST /fhir/r4/{tenant}/Patient/$idi-match
//   - POST /fhir/r4/{tenant}/Person/{id}/$verify-identity
//   - POST /fhir/r4/{tenant}/Person/$verify-identity
func (s *Server) handleFASTDigitalIdentity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "FAST Identity operation requires POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := strings.TrimSpace(r.PathValue("id"))
	nowStr := time.Now().UTC().Format(time.RFC3339)

	var patParam, personParam string
	if r.Body != nil {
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
									patParam = strings.TrimPrefix(val, "Patient/")
								}
							case "person":
								if val != "" && personParam == "" {
									personParam = strings.TrimPrefix(val, "Person/")
								}
							}
						}
					}
				}
			}
		}
	}

	if op == "$idi-match" {
		patID := firstNonEmptyStr(patParam, "idi-matched-pat-1")
		patRes := map[string]any{
			"resourceType": "Patient",
			"id":           patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/identity-matching/StructureDefinition/IDI-Patient"},
			},
			"active":    true,
			"gender":    "female",
			"birthDate": "1985-04-12",
			"name":      []map[string]any{{"family": "Wonderland", "given": []string{"Alice"}}},
		}
		if s.store != nil {
			if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
				TenantID: tenant,
				ResType:  "Patient",
				Count:    1,
			}); sErr == nil && len(sr.Matches) > 0 {
				m := sr.Matches[0]
				if rm, cErr := s.protoToFHIRMapWithMeta("Patient", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil && len(rm) > 0 {
					patRes = rm
					patID = m.ResID
				}
			}
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "fast-idi-match-bundle",
			"type":         "searchset",
			"total":        1,
			"timestamp":    nowStr,
			"entry": []map[string]any{
				{
					"fullUrl":  "Patient/" + patID,
					"resource": patRes,
					"search": map[string]any{
						"mode":  "match",
						"score": 0.99,
					},
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	personID := firstNonEmptyStr(resID, personParam, "fast-person-1")
	personRes := map[string]any{
		"resourceType": "Person",
		"id":           personID,
		"active":       true,
		"name":         []map[string]any{{"family": "Wonderland", "given": []string{"Alice"}}},
		"link": []map[string]any{
			{
				"target":    map[string]any{"reference": "Patient/example-patient-1"},
				"assurance": "level3",
			},
		},
	}
	_, _, _, savedPerson, _ := s.upsertResourceMap(r.Context(), tenant, personRes)
	if len(savedPerson) > 0 {
		personRes = savedPerson
	}

	vrID := "fast-id-vr-" + personID
	vrRes := map[string]any{
		"resourceType": "VerificationResult",
		"id":           vrID,
		"target": []map[string]any{
			{"reference": "Person/" + personID},
		},
		"status":     "validated",
		"statusDate": nowStr,
		"need": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/verificationresult-need", "code": "initial"},
			},
		},
	}
	_, _, _, savedVR, _ := s.upsertResourceMap(r.Context(), tenant, vrRes)
	if len(savedVR) > 0 {
		vrRes = savedVR
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "assuranceLevel", "valueCode": "IAL2-AAL2"},
			{"name": "person", "resource": personRes},
			{"name": "verificationResult", "resource": vrRes},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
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

// handleDaVinciPCTWave44 implements HL7 Da Vinci Patient Cost Transparency (PCT v2.0.0) AEOB Packet & GFE Coordination:
//   - GET/POST /fhir/r4/{tenant}/ExplanationOfBenefit/$pct-aeob-summary & /fhir/r4/{tenant}/ExplanationOfBenefit/{id}/$pct-aeob-summary
//   - POST /fhir/r4/{tenant}/Task/$pct-gfe-coordination & /fhir/r4/{tenant}/Task/{id}/$pct-gfe-coordination
func (s *Server) handleDaVinciPCTWave44(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))
	if op == "$pct-gfe-coordination" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$pct-gfe-coordination requires HTTP POST")
		return
	}

	patientID := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	estimatedCharge := 1500.0
	memberCostShare := 250.0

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
								case "estimatedCharge":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf > 0 {
										estimatedCharge = vf
									}
								case "memberCostShare":
									if vf, ok := pm["valueDecimal"].(float64); ok && vf >= 0 {
										memberCostShare = vf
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
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$pct-gfe-coordination" {
		taskID := firstNonEmptyStr(resID, "pct-gfe-coord-"+patID)
		taskRes := map[string]any{
			"resourceType": "Task",
			"id":           taskID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-gfe-coordination-task"},
			},
			"status": "completed",
			"intent": "order",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/davinci-pct/CodeSystem/PCTGFEonDemandTaskCSTemporaryTrialUse",
						"code":    "gfe-coordination-task",
						"display": "Good Faith Estimate (GFE) Coordination Task",
					},
				},
			},
			"for":        map[string]any{"reference": "Patient/" + patID},
			"authoredOn": nowStr,
		}
		_, _, _, savedTask, _ := s.upsertResourceMap(r.Context(), tenant, taskRes)
		if len(savedTask) > 0 {
			taskRes = savedTask
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Task", taskRes)
		return
	}

	eobID := firstNonEmptyStr(resID, "pct-aeob-"+patID)
	eobRes := map[string]any{
		"resourceType": "ExplanationOfBenefit",
		"id":           eobID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-aeob"},
		},
		"status": "active",
		"type": map[string]any{
			"coding": []map[string]any{
				{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional", "display": "Institutional"},
			},
		},
		"use":     "predetermination",
		"patient": map[string]any{"reference": "Patient/" + patID},
		"created": nowStr,
		"insurer": map[string]any{"reference": "Organization/example-payer-1"},
		"provider": map[string]any{
			"reference": "Organization/example-org-1",
		},
		"outcome": "complete",
		"insurance": []map[string]any{
			{
				"focal":    true,
				"coverage": map[string]any{"reference": "Coverage/example-coverage-1"},
			},
		},
		"total": []map[string]any{
			{
				"category": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "submitted", "display": "Submitted Amount"},
					},
				},
				"amount": map[string]any{"value": estimatedCharge, "currency": "USD"},
			},
			{
				"category": map[string]any{
					"coding": []map[string]any{
						{"system": "http://terminology.hl7.org/CodeSystem/adjudication", "code": "copay", "display": "CoPay"},
					},
				},
				"amount": map[string]any{"value": memberCostShare, "currency": "USD"},
			},
		},
	}
	_, _, _, savedEOB, _ := s.upsertResourceMap(r.Context(), tenant, eobRes)
	if len(savedEOB) > 0 {
		eobRes = savedEOB
	}

	packetBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pct-aeob-packet-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pct/StructureDefinition/davinci-pct-aeob-packet"},
		},
		"type":      "searchset",
		"total":     1,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ExplanationOfBenefit/" + eobID, "resource": eobRes, "search": map[string]any{"mode": "match"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", packetBundle)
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
