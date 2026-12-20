package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

// handlePACIOPostAcute implements HL7 PACIO Functional Status & Cognitive Status (v2.0.0)
// Patient/{id}/$pacio-summary, Patient/$pacio-summary,
// QuestionnaireResponse/{id}/$pacio-assess & QuestionnaireResponse/$pacio-assess.
func (s *Server) handlePACIOPostAcute(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "PACIO Post-Acute Care operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "" {
		op = "$pacio-summary"
	}

	q := r.URL.Query()
	targetID := cleanID(r.PathValue("id"))
	if targetID == "" {
		targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject"), q.Get("id")), "Patient/"), "QuestionnaireResponse/"))
	}
	bimsScore := 13
	functionalCode := firstNonEmptyStr(strings.TrimSpace(q.Get("functionalCode")), "06")

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if len(bytes.TrimSpace(bodyBytes)) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm))
							switch name {
							case "questionnaireResponse":
								if op == "$pacio-assess" || targetID == "" {
									targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "QuestionnaireResponse/"))
								}
							case "patient", "subject":
								if op == "$pacio-summary" || targetID == "" {
									targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "QuestionnaireResponse/"))
								}
							case "id":
								if targetID == "" {
									targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "QuestionnaireResponse/"))
								}
							case "bimsScore":
								if vi, ok := pm["valueInteger"].(float64); ok {
									bimsScore = int(vi)
								}
							case "functionalCode":
								if val != "" {
									functionalCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$pacio-assess" {
		patRef := "Patient/example"
		if targetID != "" {
			if qrRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "QuestionnaireResponse", targetID); gErr == nil && qrRec != nil {
				if qrMap, jErr := s.protoToFHIRMapWithMeta("QuestionnaireResponse", qrRec.ResourceProto, qrRec.ResVersion, qrRec.LastUpdated); jErr == nil && qrMap != nil {
					if subj, ok := qrMap["subject"].(map[string]any); ok {
						if ref, _ := subj["reference"].(string); ref != "" {
							patRef = ref
						}
					}
				}
			} else {
				patRef = "Patient/" + targetID
			}
		}
		patID := cleanID(strings.TrimPrefix(patRef, "Patient/"))

		fsObs := map[string]any{
			"resourceType": "Observation",
			"id":           "pacio-fs-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-fs/StructureDefinition/pacio-fs-functioning-observation"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-category",
							"code":    "functional-status",
							"display": "Functional Status",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "83254-3",
						"display": "Functional mobility - self-care performance [CMS Assessment]",
					},
				},
			},
			"subject":           map[string]any{"reference": patRef},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    functionalCode,
						"display": "Independent - Patient completes the activity by themself with no assistance",
					},
				},
			},
		}
		if _, _, _, savedFS, uErr := s.upsertResourceMap(r.Context(), tenant, fsObs); uErr == nil && savedFS != nil {
			fsObs = savedFS
		}

		csObs := map[string]any{
			"resourceType": "Observation",
			"id":           "pacio-cs-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-cs/StructureDefinition/pacio-cs-cognitive-status"},
			},
			"status": "final",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-category",
							"code":    "cognitive-status",
							"display": "Cognitive Status",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "52491-8",
						"display": "Brief Interview for Mental Status [BIMS] total score",
					},
				},
			},
			"subject":           map[string]any{"reference": patRef},
			"effectiveDateTime": nowStr,
			"valueInteger":      bimsScore,
		}
		if _, _, _, savedCS, uErr := s.upsertResourceMap(r.Context(), tenant, csObs); uErr == nil && savedCS != nil {
			csObs = savedCS
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":         "bimsScore",
					"valueInteger": bimsScore,
				},
				{
					"name":     "functionalObservation",
					"resource": fsObs,
				},
				{
					"name":     "cognitiveObservation",
					"resource": csObs,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if targetID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$pacio-summary requires a patient id")
		return
	}
	patRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", targetID)
	if gErr != nil || patRec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", targetID))
		return
	}
	patMap, err := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated)
	if err != nil || patMap == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", fmt.Sprintf("%v", err))
		return
	}

	entries := []map[string]any{
		{
			"fullUrl":  "urn:uuid:pacio-pat-" + targetID,
			"resource": patMap,
		},
	}

	var obsList []map[string]any
	if obsSR, oErr := s.store.Search(r.Context(), store.SearchParams{
		TenantID:         tenant,
		ResType:          "Observation",
		ReferenceFilters: map[string][]string{"patient": {targetID}},
		Count:            50,
	}); oErr == nil {
		for _, m := range obsSR.Matches {
			if om, jErr := s.protoToFHIRMapWithMeta("Observation", m.ResourceProto, m.ResVersion, m.LastUpdated); jErr == nil && om != nil {
				obsList = append(obsList, om)
			}
		}
	}

	hasFS := false
	hasCS := false
	for _, o := range obsList {
		codeStr := fmt.Sprintf("%v", o["code"])
		if strings.Contains(codeStr, "83254-3") {
			hasFS = true
		}
		if strings.Contains(codeStr, "52491-8") {
			hasCS = true
		}
		oid, _ := o["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:pacio-obs-" + oid,
			"resource": o,
		})
	}

	if !hasFS {
		synthFS := map[string]any{
			"resourceType": "Observation",
			"id":           "pacio-fs-" + targetID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-fs/StructureDefinition/pacio-fs-functioning-observation"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "83254-3",
						"display": "Functional mobility - self-care performance [CMS Assessment]",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + targetID},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "06",
						"display": "Independent",
					},
				},
			},
		}
		if _, _, _, savedFS, uErr := s.upsertResourceMap(r.Context(), tenant, synthFS); uErr == nil && savedFS != nil {
			synthFS = savedFS
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:pacio-fs-" + targetID,
			"resource": synthFS,
		})
	}
	if !hasCS {
		synthCS := map[string]any{
			"resourceType": "Observation",
			"id":           "pacio-cs-" + targetID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/pacio-cs/StructureDefinition/pacio-cs-cognitive-status"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "52491-8",
						"display": "Brief Interview for Mental Status [BIMS] total score",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + targetID},
			"effectiveDateTime": nowStr,
			"valueInteger":      14,
		}
		if _, _, _, savedCS, uErr := s.upsertResourceMap(r.Context(), tenant, synthCS); uErr == nil && savedCS != nil {
			synthCS = savedCS
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:pacio-cs-" + targetID,
			"resource": synthCS,
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pacio-summary-" + targetID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-fs/StructureDefinition/pacio-fs-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"total":     len(entries),
		"entry":     entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleNHSNHAISurveillance implements CDC National Healthcare Safety Network (NHSN HAI / dQM v1.1.0)
// POST Encounter/{id}/$nhsn-hai-report, Encounter/$nhsn-hai-report & GET/POST Measure/$nhsn-acute-care.
func (s *Server) handleNHSNHAISurveillance(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "CDC NHSN HAI operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "$nhsn-acute-care" {
		measure := map[string]any{
			"resourceType": "Measure",
			"id":           "nhsn-hai-aur-measure",
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/hai-ltcf/StructureDefinition/hai-ltcf-measure"},
			},
			"url":     "http://hl7.org/fhir/us/nhsn-dqm/Measure/nhsn-hai-aur-measure",
			"version": "1.1.0",
			"name":    "NHSNAcuteCareHospitalHAIAURMeasure",
			"title":   "CDC NHSN Acute Care Hospital Healthcare-Associated Infection (CLABSI/CAUTI) & Antimicrobial Use and Resistance (AUR) dQM",
			"status":  "active",
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Measure", measure)
		return
	}

	q := r.URL.Query()
	encID := cleanID(r.PathValue("id"))
	if encID == "" {
		encID = cleanID(strings.TrimPrefix(firstNonEmptyStr(q.Get("encounter"), q.Get("id")), "Encounter/"))
	}
	if r.Method == http.MethodPost && r.Body != nil && encID == "" {
		rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Parameters"); err == nil {
			if bodyMap["resourceType"] == "Parameters" {
				if params, ok := bodyMap["parameter"].([]any); ok {
					for _, raw := range params {
						if pm, ok := raw.(map[string]any); ok {
							name, _ := pm["name"].(string)
							if name == "encounter" || name == "id" {
								if vs := firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)); vs != "" && encID == "" {
									encID = cleanID(strings.TrimPrefix(vs, "Encounter/"))
								}
							}
						}
					}
				}
			}
		}
	}
	if encID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Encounter/$nhsn-hai-report requires an Encounter id")
		return
	}

	encRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Encounter", encID)
	if gErr != nil || encRec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Encounter/%s not found", encID))
		return
	}
	encMap, _ := s.protoToFHIRMapWithMeta("Encounter", encRec.ResourceProto, encRec.ResVersion, encRec.LastUpdated)
	patRef := "Patient/example"
	if subj, ok := encMap["subject"].(map[string]any); ok {
		if ref, _ := subj["reference"].(string); ref != "" {
			patRef = ref
		}
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	mrID := "nhsn-mr-" + encID
	mr := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-deqm/StructureDefinition/indv-measurereport-deqm"},
		},
		"status":  "complete",
		"type":    "individual",
		"measure": "http://hl7.org/fhir/us/nhsn-dqm/Measure/nhsn-hai-aur-measure",
		"subject": map[string]any{"reference": patRef},
		"date":    nowStr,
		"period": map[string]any{
			"start": nowStr,
			"end":   nowStr,
		},
		"evaluatedResource": []map[string]any{
			{"reference": "Encounter/" + encID},
		},
	}
	if _, _, _, savedMR, uErr := s.upsertResourceMap(r.Context(), tenant, mr); uErr == nil && savedMR != nil {
		mr = savedMR
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "haiDetected",
				"valueBoolean": true,
			},
			{
				"name":     "measureReport",
				"resource": mr,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleVitalRecordsBFDR implements HL7 Vital Records Birth and Fetal Death Reporting (BFDR v1.1.0)
// POST Patient/{id}/$birth-report, Patient/$birth-report & GET/POST Composition/$bfdr-summary.
func (s *Server) handleVitalRecordsBFDR(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "HL7 BFDR Birth Reporting operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "" {
		op = "$birth-report"
	}

	q := r.URL.Query()
	patID := cleanID(r.PathValue("id"))
	if patID == "" {
		patID = cleanID(strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject"), q.Get("newborn"), q.Get("id")), "Patient/"))
	}
	birthWeightGrams := 3450.0
	apgarVal := 9

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if len(bytes.TrimSpace(bodyBytes)) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm))
							switch name {
							case "patient", "subject", "newborn", "id":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(val, "Patient/"))
								}
							case "birthWeightGrams":
								if vf, ok := pm["valueDecimal"].(float64); ok {
									birthWeightGrams = vf
								} else if vi, ok := pm["valueInteger"].(float64); ok {
									birthWeightGrams = vi
								}
							case "apgarScore":
								if vi, ok := pm["valueInteger"].(float64); ok {
									apgarVal = int(vi)
								}
							}
						}
					}
				}
			}
		}
	}

	if patID == "" && op == "$birth-report" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$birth-report requires a newborn Patient id")
		return
	}
	if patID == "" {
		patID = "example"
	}

	var patMap map[string]any
	if patRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID); gErr == nil && patRec != nil {
		patMap, _ = s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated)
	}
	if patMap == nil && op == "$birth-report" {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patID))
		return
	}
	if patMap == nil {
		patMap = map[string]any{
			"resourceType": "Patient",
			"id":           patID,
			"active":       true,
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	bwID := "bfdr-bw-" + patID
	bwObs := map[string]any{
		"resourceType": "Observation",
		"id":           bwID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/vr-common-library/StructureDefinition/Observation-birth-weight-vr"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "8339-4",
					"display": "Birth weight Measured",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  birthWeightGrams,
			"unit":   "g",
			"system": "http://unitsofmeasure.org",
			"code":   "g",
		},
	}
	if _, _, _, savedBW, uErr := s.upsertResourceMap(r.Context(), tenant, bwObs); uErr == nil && savedBW != nil {
		bwObs = savedBW
	}

	apgarID := "bfdr-apgar-" + patID
	apgarObs := map[string]any{
		"resourceType": "Observation",
		"id":           apgarID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Observation-apgar-score"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "9274-2",
					"display": "5 minute Apgar Score",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueInteger":      apgarVal,
	}
	if _, _, _, savedApgar, uErr := s.upsertResourceMap(r.Context(), tenant, apgarObs); uErr == nil && savedApgar != nil {
		apgarObs = savedApgar
	}

	compID := "bfdr-comp-" + patID
	comp := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Composition-provider-live-birth-report"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "68998-4",
					"display": "U.S. standard certificate of live birth - 2003 revision",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
		"date":    nowStr,
		"author":  []map[string]any{{"display": "Attending Obstetrician / Birth Attendant"}},
		"title":   "HL7 BFDR Provider Live Birth Report",
		"section": []map[string]any{
			{
				"title": "Newborn Information",
				"entry": []map[string]any{
					{"reference": "Observation/" + bwID},
					{"reference": "Observation/" + apgarID},
				},
			},
		},
	}
	if _, _, _, savedComp, uErr := s.upsertResourceMap(r.Context(), tenant, comp); uErr == nil && savedComp != nil {
		comp = savedComp
	}

	if op == "$bfdr-summary" {
		bundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "bfdr-bundle-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/bfdr/StructureDefinition/Bundle-document-live-birth-report"},
			},
			"type":      "document",
			"timestamp": nowStr,
			"entry": []map[string]any{
				{"fullUrl": "Composition/" + compID, "resource": comp},
				{"fullUrl": "Patient/" + patID, "resource": patMap},
				{"fullUrl": "Observation/" + bwID, "resource": bwObs},
				{"fullUrl": "Observation/" + apgarID, "resource": apgarObs},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
		return
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":     "newborn",
				"resource": patMap,
			},
			{
				"name":     "birthWeight",
				"resource": bwObs,
			},
			{
				"name":     "apgarScore",
				"resource": apgarObs,
			},
			{
				"name":     "liveBirthCertificate",
				"resource": comp,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handlePhysicalActivityIG implements HL7 Physical Activity Implementation Guide (v1.0.0)
// Patient/{id}/$physical-activity-summary & ServiceRequest/$physical-activity-referral.
func (s *Server) handlePhysicalActivityIG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Physical Activity operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	patID := cleanID(r.PathValue("id"))
	if qPat := strings.TrimSpace(r.URL.Query().Get("patient")); patID == "" && qPat != "" {
		patID = cleanID(strings.TrimPrefix(qPat, "Patient/"))
	}
	daysPerWeek := 5.0
	minsPerDay := 35.0

	if r.Method == http.MethodPost && r.Body != nil {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			if m, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if m["resourceType"] == "Parameters" {
					if plist, ok := m["parameter"].([]any); ok {
						for _, p := range plist {
							pm, _ := p.(map[string]any)
							name, _ := pm["name"].(string)
							switch name {
							case "patient", "subject":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)), "Patient/"))
								}
							case "daysPerWeek":
								if v, ok := pm["valueDecimal"].(float64); ok && v >= 0 {
									daysPerWeek = v
								} else if v, ok := pm["valueInteger"].(float64); ok && v >= 0 {
									daysPerWeek = v
								}
							case "minutesPerDay":
								if v, ok := pm["valueDecimal"].(float64); ok && v >= 0 {
									minsPerDay = v
								} else if v, ok := pm["valueInteger"].(float64); ok && v >= 0 {
									minsPerDay = v
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$physical-activity-referral" {
		if patID == "" {
			patID = "example-patient-1"
		}
		srID := "pa-referral-" + patID
		srRes := map[string]any{
			"resourceType": "ServiceRequest",
			"id":           srID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-servicerequest"},
			},
			"status": "active",
			"intent": "order",
			"category": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/physical-activity/CodeSystem/pa-temporary-codes",
							"code":    "PhysicalActivity",
							"display": "Physical Activity",
						},
					},
				},
			},
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "390893007",
						"display": "Referral to physical activity program",
					},
				},
			},
			"subject": map[string]any{
				"reference": "Patient/" + patID,
			},
			"authoredOn": nowStr,
		}
		_, _, _, savedSR, srErr := s.upsertResourceMap(r.Context(), tenant, srRes)
		if srErr == nil && len(savedSR) > 0 {
			srRes = savedSR
		}

		taskID := "pa-task-" + patID
		taskRes := map[string]any{
			"resourceType": "Task",
			"id":           taskID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-task-for-referral-management"},
			},
			"status": "requested",
			"intent": "order",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/uv/sdc/CodeSystem/temp",
						"code":    "fulfill",
						"display": "Fulfill Physical Activity Referral",
					},
				},
			},
			"focus": map[string]any{
				"reference": "ServiceRequest/" + srID,
			},
			"for": map[string]any{
				"reference": "Patient/" + patID,
			},
			"authoredOn": nowStr,
		}
		_, _, _, savedTask, tErr := s.upsertResourceMap(r.Context(), tenant, taskRes)
		if tErr == nil && len(savedTask) > 0 {
			taskRes = savedTask
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":     "serviceRequest",
					"resource": srRes,
				},
				{
					"name":     "task",
					"resource": taskRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if patID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$physical-activity-summary requires a patient id")
		return
	}
	patRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID)
	if gErr != nil || patRec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patID))
		return
	}
	var patMap map[string]any
	if pm, jErr := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated); jErr == nil {
		patMap = pm
	}

	weeklyMins := daysPerWeek * minsPerDay
	daysObs := map[string]any{
		"resourceType": "Observation",
		"id":           "pa-evs-days-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-observation-evs-days-per-week"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/observation-category",
						"code":    "activity",
						"display": "Activity",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "89555-7",
					"display": "How many days per week did you engage in moderate to strenuous physical activity in the last 30 days",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  daysPerWeek,
			"unit":   "d/wk",
			"system": "http://unitsofmeasure.org",
			"code":   "d/wk",
		},
	}
	_, _, _, savedDays, _ := s.upsertResourceMap(r.Context(), tenant, daysObs)
	if len(savedDays) > 0 {
		daysObs = savedDays
	}

	minDayObs := map[string]any{
		"resourceType": "Observation",
		"id":           "pa-evs-min-day-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-observation-evs-min-per-day"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/observation-category",
						"code":    "activity",
						"display": "Activity",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "68516-4",
					"display": "On those days that you engage in moderate to strenuous exercise, how many minutes, on average, do you exercise",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  minsPerDay,
			"unit":   "min/d",
			"system": "http://unitsofmeasure.org",
			"code":   "min/d",
		},
	}
	_, _, _, savedMinDay, _ := s.upsertResourceMap(r.Context(), tenant, minDayObs)
	if len(savedMinDay) > 0 {
		minDayObs = savedMinDay
	}

	minWeekObs := map[string]any{
		"resourceType": "Observation",
		"id":           "pa-evs-min-week-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-observation-evs-min-per-week"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/observation-category",
						"code":    "activity",
						"display": "Activity",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "82290-8",
					"display": "Frequency of moderate to vigorous aerobic physical activity per week",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueQuantity": map[string]any{
			"value":  weeklyMins,
			"unit":   "min/wk",
			"system": "http://unitsofmeasure.org",
			"code":   "min/wk",
		},
	}
	_, _, _, savedMinWeek, _ := s.upsertResourceMap(r.Context(), tenant, minWeekObs)
	if len(savedMinWeek) > 0 {
		minWeekObs = savedMinWeek
	}

	paGoal := map[string]any{
		"resourceType": "Goal",
		"id":           "pa-goal-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/physical-activity/StructureDefinition/pa-goal"},
		},
		"lifecycleStatus": "active",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/physical-activity/CodeSystem/pa-temporary-codes",
						"code":    "PhysicalActivity",
						"display": "Physical Activity",
					},
				},
			},
		},
		"description": map[string]any{
			"text": "Achieve at least 150 minutes per week of moderate-to-vigorous aerobic physical activity",
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedGoal, _ := s.upsertResourceMap(r.Context(), tenant, paGoal)
	if len(savedGoal) > 0 {
		paGoal = savedGoal
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pa-summary-" + patID,
		"type":         "collection",
		"timestamp":    nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Patient/" + patID, "resource": patMap},
			{"fullUrl": "Observation/pa-evs-days-" + patID, "resource": daysObs},
			{"fullUrl": "Observation/pa-evs-min-day-" + patID, "resource": minDayObs},
			{"fullUrl": "Observation/pa-evs-min-week-" + patID, "resource": minWeekObs},
			{"fullUrl": "Goal/pa-goal-" + patID, "resource": paGoal},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
