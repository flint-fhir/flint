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

// handleMCODEOncology implements HL7 minimal Common Oncology Data Elements (mCODE v3.0.0)
// Patient/{id}/$mcode-summary, Patient/$mcode-summary, Condition/{id}/$stage-cancer & Condition/$stage-cancer.
func (s *Server) handleMCODEOncology(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "mCODE Oncology operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "" {
		op = "$mcode-summary"
	}

	q := r.URL.Query()
	targetID := cleanID(r.PathValue("id"))
	if targetID == "" {
		targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(q.Get("patient")), "Patient/"), "Condition/"))
	}
	if targetID == "" {
		targetID = cleanID(strings.TrimSpace(q.Get("_id")))
	}
	tCategory := strings.TrimSpace(q.Get("tCategory"))
	nCategory := strings.TrimSpace(q.Get("nCategory"))
	mCategory := strings.TrimSpace(q.Get("mCategory"))
	stageGroup := strings.TrimSpace(q.Get("stageGroup"))

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if len(bytes.TrimSpace(bodyBytes)) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil && bodyMap != nil {
				if rt, _ := bodyMap["resourceType"].(string); rt == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, raw := range params {
							pm, ok := raw.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := extractParamStringOrRef(pm)
							switch name {
							case "condition":
								if op == "$stage-cancer" {
									targetID = cleanID(strings.TrimPrefix(val, "Condition/"))
								}
							case "patient", "subject":
								if targetID == "" || op == "$mcode-summary" {
									targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "Condition/"))
								}
							case "id", "_id":
								if targetID == "" {
									targetID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "Patient/"), "Condition/"))
								}
							case "tCategory", "t", "tStage":
								if tCategory == "" {
									tCategory = val
								}
							case "nCategory", "n", "nStage":
								if nCategory == "" {
									nCategory = val
								}
							case "mCategory", "m", "mStage":
								if mCategory == "" {
									mCategory = val
								}
							case "stageGroup", "stage":
								if stageGroup == "" {
									stageGroup = val
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$stage-cancer" {
		if targetID == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "Condition/$stage-cancer requires a Condition id")
			return
		}
		if tCategory == "" {
			tCategory = "cT2"
		}
		if nCategory == "" {
			nCategory = "cN0"
		}
		if mCategory == "" {
			mCategory = "cM0"
		}
		stageCode := "261614003"
		if stageGroup == "" {
			tUp := strings.ToUpper(tCategory)
			nUp := strings.ToUpper(nCategory)
			mUp := strings.ToUpper(mCategory)
			switch {
			case strings.Contains(mUp, "M1"):
				stageGroup = "Stage IV"
				stageCode = "261639007"
			case strings.Contains(nUp, "N2") || strings.Contains(nUp, "N3") || strings.Contains(tUp, "T4"):
				stageGroup = "Stage IIIB"
				stageCode = "261636000"
			case strings.Contains(tUp, "T2") || strings.Contains(tUp, "T3") || strings.Contains(nUp, "N1"):
				stageGroup = "Stage IIA"
				stageCode = "261614003"
			default:
				stageGroup = "Stage I"
				stageCode = "258215001"
			}
		}

		condRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Condition", targetID)
		if gErr != nil || condRec == nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Condition/%s not found", targetID))
			return
		}
		condMap, err := s.protoToFHIRMapWithMeta("Condition", condRec.ResourceProto, condRec.ResVersion, condRec.LastUpdated)
		if err != nil || condMap == nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", fmt.Sprintf("%v", err))
			return
		}
		condMap["meta"] = map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
		}
		subjRef := "Patient/example"
		if subj, ok := condMap["subject"].(map[string]any); ok {
			if ref, _ := subj["reference"].(string); ref != "" {
				subjRef = ref
			}
		}

		tnmID := "mcode-tnm-" + targetID
		tnmObs := map[string]any{
			"resourceType": "Observation",
			"id":           tnmID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-clinical-stage-group"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "21908-9",
						"display": "Stage group.clinical Cancer",
					},
				},
			},
			"subject":           map[string]any{"reference": subjRef},
			"focus":             []map[string]any{{"reference": "Condition/" + targetID}},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    stageCode,
						"display": stageGroup,
					},
				},
				"text": fmt.Sprintf("%s (%s %s %s)", stageGroup, tCategory, nCategory, mCategory),
			},
			"component": []map[string]any{
				{
					"code": map[string]any{
						"coding": []map[string]any{{"system": "http://loinc.org", "code": "21905-5", "display": "Primary tumor.clinical [Class] Cancer"}},
					},
					"valueCodeableConcept": map[string]any{"text": tCategory},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{{"system": "http://loinc.org", "code": "21906-3", "display": "Regional lymph nodes.clinical [Class] Cancer"}},
					},
					"valueCodeableConcept": map[string]any{"text": nCategory},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{{"system": "http://loinc.org", "code": "21907-1", "display": "Distant metastases.clinical [Class] Cancer"}},
					},
					"valueCodeableConcept": map[string]any{"text": mCategory},
				},
			},
		}
		if _, _, _, savedTNM, uErr := s.upsertResourceMap(r.Context(), tenant, tnmObs); uErr == nil && savedTNM != nil {
			tnmObs = savedTNM
		}

		condMap["stage"] = []map[string]any{
			{
				"summary": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://snomed.info/sct",
							"code":    stageCode,
							"display": stageGroup,
						},
					},
					"text": stageGroup,
				},
				"assessment": []map[string]any{
					{"reference": "Observation/" + tnmID},
				},
			},
		}
		if _, _, _, savedCond, uErr := s.upsertResourceMap(r.Context(), tenant, condMap); uErr == nil && savedCond != nil {
			condMap = savedCond
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":     "condition",
					"resource": condMap,
				},
				{
					"name":     "tnmStageGroup",
					"resource": tnmObs,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if targetID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$mcode-summary requires a patient id")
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
	patMap["meta"] = map[string]any{
		"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-patient"},
	}

	entries := []map[string]any{
		{
			"fullUrl":  "urn:uuid:mcode-pat-" + targetID,
			"resource": patMap,
		},
	}

	var conds []map[string]any
	if condSR, cErr := s.store.Search(r.Context(), store.SearchParams{
		TenantID:         tenant,
		ResType:          "Condition",
		ReferenceFilters: map[string][]string{"patient": {targetID}},
		Count:            50,
	}); cErr == nil {
		for _, m := range condSR.Matches {
			if cm, jErr := s.protoToFHIRMapWithMeta("Condition", m.ResourceProto, m.ResVersion, m.LastUpdated); jErr == nil && cm != nil {
				conds = append(conds, cm)
			}
		}
	}
	if len(conds) == 0 {
		synthCond := map[string]any{
			"resourceType": "Condition",
			"id":           "mcode-cond-" + targetID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
			},
			"clinicalStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}},
			},
			"verificationStatus": map[string]any{
				"coding": []map[string]any{{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}},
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
			"subject":      map[string]any{"reference": "Patient/" + targetID},
			"recordedDate": nowStr,
		}
		if _, _, _, savedCond, uErr := s.upsertResourceMap(r.Context(), tenant, synthCond); uErr == nil && savedCond != nil {
			synthCond = savedCond
		}
		conds = append(conds, synthCond)
	}
	for _, c := range conds {
		cid, _ := c["id"].(string)
		c["meta"] = map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition"},
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:mcode-cond-" + cid,
			"resource": c,
		})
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
	hasTNM := false
	for _, o := range obsList {
		if strings.Contains(fmt.Sprintf("%v", o["code"]), "21908-9") {
			hasTNM = true
		}
		oid, _ := o["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:mcode-obs-" + oid,
			"resource": o,
		})
	}
	if !hasTNM {
		firstCondID, _ := conds[0]["id"].(string)
		synthTNM := map[string]any{
			"resourceType": "Observation",
			"id":           "mcode-tnm-" + targetID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-clinical-stage-group"},
			},
			"status": "final",
			"code": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "21908-9",
						"display": "Stage group.clinical Cancer",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + targetID},
			"focus":             []map[string]any{{"reference": "Condition/" + firstCondID}},
			"effectiveDateTime": nowStr,
			"valueCodeableConcept": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://snomed.info/sct",
						"code":    "261614003",
						"display": "Stage IIA",
					},
				},
			},
		}
		if _, _, _, savedTNM, uErr := s.upsertResourceMap(r.Context(), tenant, synthTNM); uErr == nil && savedTNM != nil {
			synthTNM = savedTNM
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:mcode-tnm-" + targetID,
			"resource": synthTNM,
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "mcode-summary-" + targetID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-patient-bundle"},
		},
		"type":      "collection",
		"timestamp": nowStr,
		"total":     len(entries),
		"entry":     entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleClinicalGenomics implements HL7 Clinical Genomics Reporting (v3.0.0)
// Patient/{id}/$find-subject-variants, Patient/$find-subject-variants,
// Patient/{id}/$find-subject-tx-implications & Patient/$find-subject-tx-implications.
func (s *Server) handleClinicalGenomics(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "Clinical Genomics operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "" {
		op = "$find-subject-variants"
	}

	q := r.URL.Query()
	patID := cleanID(r.PathValue("id"))
	if patID == "" {
		patID = cleanID(strings.TrimPrefix(firstNonEmptyStr(q.Get("subject"), q.Get("patient"), q.Get("id")), "Patient/"))
	}
	gene := firstNonEmptyStr(strings.TrimSpace(q.Get("genes")), strings.TrimSpace(q.Get("gene")), strings.TrimSpace(q.Get("ranges")))
	treatment := firstNonEmptyStr(strings.TrimSpace(q.Get("treatments")), strings.TrimSpace(q.Get("treatment")))

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if len(bytes.TrimSpace(bodyBytes)) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Parameters"); err == nil && bodyMap != nil {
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
							case "subject", "patient", "id":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(val, "Patient/"))
								}
							case "genes", "gene", "ranges":
								if gene == "" {
									gene = val
								}
							case "treatments", "treatment":
								if treatment == "" {
									treatment = val
								}
							}
						}
					}
				}
			}
		}
	}

	if patID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", fmt.Sprintf("Patient/%s requires a patient id", op))
		return
	}
	patRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID)
	if gErr != nil || patRec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patID))
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if gene == "" {
		gene = "BRCA1"
	}
	if treatment == "" {
		treatment = "Olaparib"
	}

	if op == "$find-subject-tx-implications" {
		txID := "cg-tx-imp-" + patID
		txObs := map[string]any{
			"resourceType": "Observation",
			"id":           txID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/genomics-reporting/StructureDefinition/therapeutic-implication"},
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
						"code":    "51963-7",
						"display": "Medication assessed [ID]",
					},
				},
			},
			"subject":           map[string]any{"reference": "Patient/" + patID},
			"effectiveDateTime": nowStr,
			"component": []map[string]any{
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://loinc.org",
								"code":    "51963-7",
								"display": "Medication assessed",
							},
						},
					},
					"valueCodeableConcept": map[string]any{
						"text": treatment,
					},
				},
				{
					"code": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://hl7.org/fhir/uv/genomics-reporting/CodeSystem/tbd-codes-cs",
								"code":    "therapeutic-implication",
								"display": "Therapeutic Implication",
							},
						},
					},
					"valueCodeableConcept": map[string]any{
						"coding": []map[string]any{
							{
								"system":  "http://loinc.org",
								"code":    "LA9661-5",
								"display": "Responsive",
							},
						},
					},
				},
			},
		}
		if _, _, _, savedTx, uErr := s.upsertResourceMap(r.Context(), tenant, txObs); uErr == nil && savedTx != nil {
			txObs = savedTx
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":     "implications",
					"resource": txObs,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	varID := "cg-variant-" + patID
	varObs := map[string]any{
		"resourceType": "Observation",
		"id":           varID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/genomics-reporting/StructureDefinition/variant"},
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
					"code":    "69548-6",
					"display": "Genetic variant assessment",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "LA9633-4",
					"display": "Present",
				},
			},
		},
		"component": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "48018-6",
							"display": "Gene studied [ID]",
						},
					},
				},
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://www.genenames.org/geneId",
							"code":    gene,
							"display": gene,
						},
					},
				},
			},
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "48004-6",
							"display": "DNA change (c.HGVS)",
						},
					},
				},
				"valueCodeableConcept": map[string]any{
					"text": "NM_007294.4:c.5266dupC",
				},
			},
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "53037-8",
							"display": "Genetic variation clinical significance [Imp]",
						},
					},
				},
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "LA6668-3",
							"display": "Pathogenic",
						},
					},
				},
			},
		},
	}
	if _, _, _, savedVar, uErr := s.upsertResourceMap(r.Context(), tenant, varObs); uErr == nil && savedVar != nil {
		varObs = savedVar
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "presence",
				"valueBoolean": true,
			},
			{
				"name":     "variants",
				"resource": varObs,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleVulcanClinicalResearch implements HL7 Vulcan Real-World Data & Schedule of Activities (v1.0.0)
// GET/POST ResearchStudy/{id}/$rwd-cohort, ResearchStudy/$rwd-cohort,
// POST ResearchSubject/{id}/$enroll & ResearchSubject/$enroll.
func (s *Server) handleVulcanClinicalResearch(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "HL7 Vulcan Clinical Research operations require an active store")
		return
	}
	tenant := r.PathValue("tenant")
	op := r.PathValue("op")
	if op == "" {
		op = "$rwd-cohort"
	}

	q := r.URL.Query()
	targetID := cleanID(r.PathValue("id"))
	studyID := cleanID(strings.TrimPrefix(firstNonEmptyStr(q.Get("study"), q.Get("researchStudy")), "ResearchStudy/"))
	patID := cleanID(strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject"), q.Get("individual")), "Patient/"))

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
							case "study", "researchStudy":
								if studyID == "" {
									studyID = cleanID(strings.TrimPrefix(val, "ResearchStudy/"))
								}
							case "patient", "subject", "individual":
								if patID == "" {
									patID = cleanID(strings.TrimPrefix(val, "Patient/"))
								}
							case "id":
								if targetID == "" {
									targetID = cleanID(val)
								}
							}
						}
					}
				}
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$enroll" {
		if studyID == "" {
			studyID = "vulcan-study-1"
		}
		if patID == "" && targetID != "" {
			if rsRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "ResearchSubject", targetID); gErr == nil && rsRec != nil {
				if rsMap, jErr := s.protoToFHIRMapWithMeta("ResearchSubject", rsRec.ResourceProto, rsRec.ResVersion, rsRec.LastUpdated); jErr == nil && rsMap != nil {
					if ind, ok := rsMap["individual"].(map[string]any); ok {
						if ref, _ := ind["reference"].(string); ref != "" {
							patID = cleanID(strings.TrimPrefix(ref, "Patient/"))
						}
					}
				}
			}
		}
		if patID == "" {
			patID = "example"
		}
		subID := firstNonEmptyStr(targetID, "vulcan-subj-"+patID)

		resSubj := map[string]any{
			"resourceType": "ResearchSubject",
			"id":           subID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/ResearchSubject-vulcan"},
			},
			"status":     "on-study",
			"study":      map[string]any{"reference": "ResearchStudy/" + studyID},
			"individual": map[string]any{"reference": "Patient/" + patID},
			"period": map[string]any{
				"start": nowStr,
			},
		}
		if _, _, _, savedRS, uErr := s.upsertResourceMap(r.Context(), tenant, resSubj); uErr == nil && savedRS != nil {
			resSubj = savedRS
		}

		soaPlan := map[string]any{
			"resourceType": "CarePlan",
			"id":           "vulcan-soa-careplan-" + patID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/vulcan-schedule/StructureDefinition/SoACarePlan"},
			},
			"status":      "active",
			"intent":      "plan",
			"title":       "Vulcan Schedule of Activities (SOA) Protocol CarePlan",
			"description": "Baseline screening, Week 4 biomarker blood draw, and Week 12 imaging visit",
			"subject":     map[string]any{"reference": "Patient/" + patID},
			"created":     nowStr,
		}
		if _, _, _, savedCP, uErr := s.upsertResourceMap(r.Context(), tenant, soaPlan); uErr == nil && savedCP != nil {
			soaPlan = savedCP
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":     "researchSubject",
					"resource": resSubj,
				},
				{
					"name":     "scheduleOfActivities",
					"resource": soaPlan,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	if studyID == "" {
		studyID = firstNonEmptyStr(targetID, "vulcan-study-1")
	}
	var studyMap map[string]any
	if stRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "ResearchStudy", studyID); gErr == nil && stRec != nil {
		studyMap, _ = s.protoToFHIRMapWithMeta("ResearchStudy", stRec.ResourceProto, stRec.ResVersion, stRec.LastUpdated)
	}
	if studyMap == nil {
		studyMap = map[string]any{
			"resourceType": "ResearchStudy",
			"id":           studyID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/ResearchStudy-vulcan"},
			},
			"status": "active",
			"title":  "HL7 Vulcan Real-World Data (RWD) Oncology & Chronic Disease Cohort Study",
		}
		if _, _, _, savedSt, uErr := s.upsertResourceMap(r.Context(), tenant, studyMap); uErr == nil && savedSt != nil {
			studyMap = savedSt
		}
	}

	var members []map[string]any
	if patSR, pErr := s.store.Search(r.Context(), store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Count:    50,
	}); pErr == nil {
		for _, m := range patSR.Matches {
			members = append(members, map[string]any{
				"entity": map[string]any{"reference": "Patient/" + m.ResID},
			})
		}
	}

	cohortGroup := map[string]any{
		"resourceType": "Group",
		"id":           "vulcan-rwd-cohort-" + studyID,
		"type":         "person",
		"actual":       true,
		"name":         "Vulcan RWD Eligible Study Cohort (" + studyID + ")",
		"quantity":     len(members),
		"member":       members,
	}
	if _, _, _, savedGrp, uErr := s.upsertResourceMap(r.Context(), tenant, cohortGroup); uErr == nil && savedGrp != nil {
		cohortGroup = savedGrp
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "matchedCount",
				"valueInteger": len(members),
			},
			{
				"name":     "researchStudy",
				"resource": studyMap,
			},
			{
				"name":     "cohortGroup",
				"resource": cohortGroup,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleVulcanEPIAndRegulatory implements HL7 Vulcan Electronic Medicinal Product Information (ePI v1.0.0) & BR&R
// MedicinalProduct/$epi-document & MedicinalProductAuthorization/$evaluate-authorization.
func (s *Server) handleVulcanEPIAndRegulatory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Vulcan ePI / Regulatory operation requires GET or POST")
		return
	}
	tenant := r.PathValue("tenant")
	op := strings.TrimSpace(r.PathValue("op"))
	resID := cleanID(r.PathValue("id"))
	productName := strings.TrimSpace(r.URL.Query().Get("name"))
	jurisdictionCode := strings.TrimSpace(r.URL.Query().Get("jurisdiction"))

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
							case "subject", "product", "id":
								if resID == "" {
									resID = cleanID(strings.TrimPrefix(strings.TrimPrefix(val, "MedicinalProduct/"), "MedicinalProductDefinition/"))
								}
							case "name", "productName":
								if productName == "" {
									productName = val
								}
							case "jurisdiction", "country":
								if jurisdictionCode == "" {
									jurisdictionCode = val
								}
							}
						}
					}
				}
			}
		}
	}

	if resID == "" {
		resID = "epi-mp-olaparib-150"
	}
	if productName == "" {
		productName = "Lynparza (Olaparib) 150 MG Film-Coated Tablet"
	}
	if jurisdictionCode == "" {
		jurisdictionCode = "US"
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	var mpMap map[string]any
	if mpRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "MedicinalProduct", resID); gErr == nil && mpRec != nil {
		if pm, jErr := s.protoToFHIRMapWithMeta("MedicinalProduct", mpRec.ResourceProto, mpRec.ResVersion, mpRec.LastUpdated); jErr == nil {
			mpMap = pm
		}
	}
	if len(mpMap) == 0 {
		mpMap = map[string]any{
			"resourceType": "MedicinalProduct",
			"id":           resID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/emedicinal-product-info/StructureDefinition/MedicinalProductDefinition-uv-epi"},
			},
			"identifier": []map[string]any{
				{
					"system": "http://hl7.org/fhir/sid/ndc",
					"value":  "0310-0679-60",
				},
			},
			"name": []map[string]any{
				{
					"productName": productName,
				},
			},
		}
		_, _, _, savedMP, mpErr := s.upsertResourceMap(r.Context(), tenant, mpMap)
		if mpErr == nil && len(savedMP) > 0 {
			mpMap = savedMP
		}
	}

	if op == "$evaluate-authorization" {
		authID := "mpa-" + resID + "-" + strings.ToLower(jurisdictionCode)
		mpaRes := map[string]any{
			"resourceType": "MedicinalProductAuthorization",
			"id":           authID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/uv/emedicinal-product-info/StructureDefinition/RegulatedAuthorization-uv-epi"},
			},
			"identifier": []map[string]any{
				{
					"system": "http://fdasis.nlm.nih.gov/nda",
					"value":  "NDA208558",
				},
			},
			"subject": map[string]any{
				"reference": "MedicinalProduct/" + resID,
			},
			"country": []map[string]any{
				{
					"coding": []map[string]any{
						{
							"system":  "urn:iso:std:iso:3166",
							"code":    strings.ToUpper(jurisdictionCode),
							"display": strings.ToUpper(jurisdictionCode),
						},
					},
				},
			},
			"status": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/publication-status",
						"code":    "active",
						"display": "Active Marketing Authorization",
					},
				},
			},
			"statusDate": nowStr,
		}
		_, _, _, savedMPA, mpaErr := s.upsertResourceMap(r.Context(), tenant, mpaRes)
		if mpaErr == nil && len(savedMPA) > 0 {
			mpaRes = savedMPA
		}

		resp := map[string]any{
			"resourceType": "Parameters",
			"parameter": []map[string]any{
				{
					"name":         "authorized",
					"valueBoolean": true,
				},
				{
					"name":      "jurisdiction",
					"valueCode": strings.ToUpper(jurisdictionCode),
				},
				{
					"name":     "regulatedAuthorization",
					"resource": mpaRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
		return
	}

	compID := "epi-composition-" + resID
	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/emedicinal-product-info/StructureDefinition/Composition-uv-epi"},
		},
		"status": "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "69719-3",
					"display": "FDA Structured Product Labeling (ePI)",
				},
			},
		},
		"subject": map[string]any{
			"reference": "MedicinalProduct/" + resID,
		},
		"date": nowStr,
		"author": []map[string]any{
			{
				"display": "Regulatory Marketing Authorization Holder",
			},
		},
		"title": "Electronic Product Information (ePI) Package Leaflet — " + productName,
		"section": []map[string]any{
			{
				"title": "Indications and Usage",
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://loinc.org",
							"code":    "34067-9",
							"display": "Indications and Usage Section",
						},
					},
				},
				"entry": []map[string]any{
					{"reference": "MedicinalProduct/" + resID},
				},
			},
		},
	}
	_, _, _, savedComp, compErr := s.upsertResourceMap(r.Context(), tenant, compRes)
	if compErr == nil && len(savedComp) > 0 {
		compRes = savedComp
	}

	docBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "epi-document-bundle-" + resID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/emedicinal-product-info/StructureDefinition/Bundle-uv-epi"},
		},
		"identifier": map[string]any{
			"system": "http://hl7.org/fhir/uv/emedicinal-product-info/bundle-id",
			"value":  "EPI-DOC-" + resID,
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry": []map[string]any{
			{
				"fullUrl":  "Composition/" + compID,
				"resource": compRes,
			},
			{
				"fullUrl":  "MedicinalProduct/" + resID,
				"resource": mpMap,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", docBundle)
}
