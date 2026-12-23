package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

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
