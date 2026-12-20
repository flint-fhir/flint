package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

// =============================================================================
// Wave 30:
//   1. HL7 Da Vinci PDex v2.0.0 Bulk Member Match & Payer-to-Payer Data Export
//      (Patient/$bulk-member-match & Group/{id}/$davinci-data-export)
//   2. HL7 FHIR R4 Inpatient ADT Operations
//      (Encounter/$admit, Encounter/{id}/$transfer, Encounter/{id}/$discharge)
//   3. Pharmacy Order Fulfillment (MedicationRequest/{id}/$dispense)
// =============================================================================

// handlePatientBulkMemberMatch implements POST /fhir/r4/{tenant}/Patient/$bulk-member-match
// per HL7 Da Vinci PDex v2.0.0 Multi-Member Match specification.
func (s *Server) handlePatientBulkMemberMatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Patient/$bulk-member-match only supports POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "Patient/$bulk-member-match requires an active store")
		return
	}

	tenant := r.PathValue("tenant")
	var memberPatients []map[string]any

	if r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if body, err := s.decodeOperationBodyMap(r, rawBody, "Parameters"); err == nil && body != nil {
				if body["resourceType"] == "Parameters" {
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							pm, ok := p.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							if strings.EqualFold(name, "MemberBundle") {
								if parts, ok := pm["part"].([]any); ok {
									for _, rawPt := range parts {
										ptm, ok := rawPt.(map[string]any)
										if !ok {
											continue
										}
										pName, _ := ptm["name"].(string)
										if strings.EqualFold(pName, "MemberPatient") {
											if res, ok := ptm["resource"].(map[string]any); ok && res["resourceType"] == "Patient" {
												memberPatients = append(memberPatients, res)
											}
										}
									}
								}
							} else if strings.EqualFold(name, "MemberPatient") {
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "Patient" {
									memberPatients = append(memberPatients, res)
								}
							}
						}
					}
				}
			}
		}
	}

	if len(memberPatients) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$bulk-member-match requires at least one MemberBundle / MemberPatient parameter")
		return
	}

	var matchedMembers []map[string]any
	seenPat := map[string]bool{}
	nonMatchedCount := 0

	for _, mp := range memberPatients {
		matchedID := ""
		if id, _ := mp["id"].(string); id != "" {
			if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", id); err == nil && rec != nil {
				matchedID = id
			}
		}
		if matchedID == "" {
			if idents, ok := mp["identifier"].([]any); ok {
				for _, rawI := range idents {
					if im, ok := rawI.(map[string]any); ok {
						val, _ := im["value"].(string)
						if val != "" {
							if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
								TenantID: tenant,
								ResType:  "Patient",
								Tokens:   map[string]string{"identifier": val},
								Count:    1,
							}); sErr == nil && len(sr.Matches) > 0 {
								matchedID = sr.Matches[0].ResID
								break
							}
						}
					}
				}
			}
		}
		if matchedID == "" {
			family := ""
			if names, ok := mp["name"].([]any); ok && len(names) > 0 {
				if nm, ok := names[0].(map[string]any); ok {
					family, _ = nm["family"].(string)
				}
			}
			if family != "" {
				if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
					TenantID: tenant,
					ResType:  "Patient",
					Strings:  map[string]string{"family": family},
					Count:    1,
				}); sErr == nil && len(sr.Matches) > 0 {
					matchedID = sr.Matches[0].ResID
				}
			}
		}

		if matchedID != "" {
			if !seenPat[matchedID] {
				seenPat[matchedID] = true
				matchedMembers = append(matchedMembers, map[string]any{
					"entity":   map[string]any{"reference": "Patient/" + matchedID},
					"inactive": false,
				})
			}
		} else {
			nonMatchedCount++
		}
	}

	groupID := "pdex-matched-group-1"
	groupMap := map[string]any{
		"resourceType": "Group",
		"id":           groupID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-member-match-group"},
		},
		"type":     "person",
		"actual":   true,
		"name":     "Da Vinci PDex Bulk Matched Members Cohort",
		"quantity": len(matchedMembers),
		"member":   matchedMembers,
	}
	if _, _, _, savedGroup, uErr := s.upsertResourceMap(r.Context(), tenant, groupMap); uErr == nil && savedGroup != nil {
		groupMap = savedGroup
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":           "MatchedMembers",
				"valueReference": map[string]any{"reference": "Group/" + groupID},
			},
			{
				"name":         "matchedCount",
				"valueInteger": len(matchedMembers),
			},
			{
				"name":         "nonMatchedCount",
				"valueInteger": nonMatchedCount,
			},
			{
				"name":     "MatchedGroup",
				"resource": groupMap,
			},
		},
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleDaVinciDataExport implements GET/POST /fhir/r4/{tenant}/Group/{id}/$davinci-data-export
// and /fhir/r4/{tenant}/$davinci-data-export.
func (s *Server) handleDaVinciDataExport(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "$davinci-data-export requires an active store")
		return
	}

	tenant := r.PathValue("tenant")
	groupID := cleanID(r.PathValue("id"))
	if groupID == "" {
		groupID = cleanID(firstNonEmptyStr(r.URL.Query().Get("group"), r.URL.Query().Get("id")))
	}
	if groupID == "" && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024)); err == nil && len(rawBody) > 0 {
			if bodyMap, bErr := s.decodeOperationBodyMap(r, rawBody, "Parameters"); bErr == nil && len(bodyMap) > 0 {
				if params, ok := bodyMap["parameter"].([]any); ok {
					for _, rawP := range params {
						pm, ok := rawP.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						if name == "group" || name == "id" {
							if v, _ := pm["valueString"].(string); v != "" {
								groupID = cleanID(strings.TrimPrefix(v, "Group/"))
							} else if ref, ok := pm["valueReference"].(map[string]any); ok {
								if rStr, _ := ref["reference"].(string); rStr != "" {
									groupID = cleanID(strings.TrimPrefix(rStr, "Group/"))
								}
							}
						}
					}
				}
			}
		}
	}
	if groupID == "" {
		groupID = "pdex-matched-group-1"
	}

	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Group", groupID)
	if err != nil || rec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Group/%s not found", groupID))
		return
	}
	groupMap, cErr := s.protoToFHIRMapWithMeta("Group", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if cErr != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", cErr.Error())
		return
	}

	var entries []map[string]any
	rawMembers, _ := groupMap["member"].([]any)
	for _, rm := range rawMembers {
		mm, ok := rm.(map[string]any)
		if !ok {
			continue
		}
		if inact, _ := mm["inactive"].(bool); inact {
			continue
		}
		ent, _ := mm["entity"].(map[string]any)
		ref, _ := ent["reference"].(string)
		patID := cleanID(strings.TrimPrefix(ref, "Patient/"))
		if patID == "" {
			continue
		}
		if pRec, pErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID); pErr == nil && pRec != nil {
			if patMap, cErr := s.protoToFHIRMapWithMeta("Patient", pRec.ResourceProto, pRec.ResVersion, pRec.LastUpdated); cErr == nil {
				entries = append(entries, map[string]any{
					"fullUrl":  "Patient/" + patID,
					"resource": patMap,
				})
			}
		}
		for _, rt := range []string{"Condition", "Observation", "MedicationRequest", "AllergyIntolerance", "Immunization"} {
			if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
				TenantID:   tenant,
				ResType:    rt,
				References: map[string]string{"patient": "Patient/" + patID},
				Count:      20,
			}); sErr == nil {
				for _, m := range sr.Matches {
					if resMap, cErr := s.protoToFHIRMapWithMeta(rt, m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
						entries = append(entries, map[string]any{
							"fullUrl":  rt + "/" + m.ResID,
							"resource": resMap,
						})
					}
				}
			}
		}
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "pdex-export-" + cleanID(groupID),
		"type":         "collection",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"total":        len(entries),
		"entry":        entries,
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleEncounterADTOps implements:
//   - POST /fhir/r4/{tenant}/Encounter/$admit
//   - POST /fhir/r4/{tenant}/Encounter/{id}/$transfer
//   - POST /fhir/r4/{tenant}/Encounter/{id}/$discharge
func (s *Server) handleEncounterADTOps(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "Encounter ADT operations require an active store")
		return
	}

	tenant := r.PathValue("tenant")
	encID := cleanID(r.PathValue("id"))
	op := strings.TrimSpace(r.PathValue("op"))
	q := r.URL.Query()
	patRef := firstNonEmptyStr(strings.TrimSpace(q.Get("patient")), strings.TrimSpace(q.Get("subject")))
	locRef := strings.TrimSpace(q.Get("location"))
	classCode := strings.TrimSpace(q.Get("class"))

	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			if body, err := s.decodeOperationBodyMap(r, rawBody, "Encounter"); err == nil && body != nil {
				switch body["resourceType"] {
				case "Encounter":
					if id, _ := body["id"].(string); id != "" && encID == "" {
						encID = cleanID(id)
					}
					if subj, ok := body["subject"].(map[string]any); ok && patRef == "" {
						if ref, _ := subj["reference"].(string); ref != "" {
							patRef = strings.TrimSpace(ref)
						}
					}
					if cls, ok := body["class"].(map[string]any); ok && classCode == "" {
						if c, _ := cls["code"].(string); c != "" {
							classCode = strings.TrimSpace(c)
						}
					}
					if locs, ok := body["location"].([]any); ok && locRef == "" && len(locs) > 0 {
						if lm, ok := locs[0].(map[string]any); ok {
							if lObj, ok := lm["location"].(map[string]any); ok {
								if ref, _ := lObj["reference"].(string); ref != "" {
									locRef = strings.TrimSpace(ref)
								}
							}
						}
					}
				case "Parameters":
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							pm, ok := p.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "patient", "subject":
								if vs := extractParamStringOrRef(pm); vs != "" && patRef == "" {
									patRef = strings.TrimSpace(vs)
								}
							case "location", "destination":
								if vs := extractParamStringOrRef(pm); vs != "" && locRef == "" {
									locRef = strings.TrimSpace(vs)
								}
							case "class":
								if vs := extractParamStringOrRef(pm); vs != "" && classCode == "" {
									classCode = strings.TrimSpace(vs)
								}
							case "id", "encounter":
								if vs := extractParamStringOrRef(pm); vs != "" && encID == "" {
									encID = cleanID(strings.TrimPrefix(vs, "Encounter/"))
								}
							}
						}
					}
				}
			}
		}
	}

	if patRef != "" && !strings.Contains(patRef, "/") {
		patRef = "Patient/" + patRef
	}
	if locRef != "" && !strings.Contains(locRef, "/") {
		locRef = "Location/" + locRef
	}
	if classCode == "" {
		classCode = "IMP"
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	if op == "$admit" {
		if patRef == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "Encounter/$admit requires a patient or subject reference")
			return
		}
		if encID == "" {
			encID = "enc-admit-" + cleanID(strings.TrimPrefix(patRef, "Patient/"))
		}
		encMap := map[string]any{
			"resourceType": "Encounter",
			"id":           encID,
			"status":       "in-progress",
			"class": map[string]any{
				"system":  "http://terminology.hl7.org/CodeSystem/v3-ActCode",
				"code":    classCode,
				"display": "inpatient encounter",
			},
			"subject": map[string]any{"reference": patRef},
			"period": map[string]any{
				"start": nowStr,
			},
		}
		if locRef != "" {
			encMap["location"] = []map[string]any{
				{
					"location": map[string]any{"reference": locRef},
					"status":   "active",
					"period":   map[string]any{"start": nowStr},
				},
			}
		}
		if _, _, _, savedEnc, uErr := s.upsertResourceMap(r.Context(), tenant, encMap); uErr == nil && savedEnc != nil {
			encMap = savedEnc
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Encounter", encMap)
		return
	}

	if encID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", fmt.Sprintf("Encounter/%s requires an Encounter id", op))
		return
	}
	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Encounter", encID)
	if err != nil || rec == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Encounter/%s not found", encID))
		return
	}
	encMap, cErr := s.protoToFHIRMapWithMeta("Encounter", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if cErr != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", cErr.Error())
		return
	}

	if op == "$transfer" {
		if locRef == "" {
			locRef = "Location/icu-unit-1"
		}
		rawLocs, _ := encMap["location"].([]any)
		var locs []map[string]any
		for _, rl := range rawLocs {
			if lm, ok := rl.(map[string]any); ok {
				lm["status"] = "completed"
				locs = append(locs, lm)
			}
		}
		locs = append(locs, map[string]any{
			"location": map[string]any{"reference": locRef},
			"status":   "active",
			"period":   map[string]any{"start": nowStr},
		})
		encMap["location"] = locs
		encMap["status"] = "in-progress"
		if _, _, _, savedEnc, uErr := s.upsertResourceMap(r.Context(), tenant, encMap); uErr == nil && savedEnc != nil {
			encMap = savedEnc
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Encounter", encMap)
		return
	}

	// $discharge
	encMap["status"] = "finished"
	periodMap, _ := encMap["period"].(map[string]any)
	if periodMap == nil {
		periodMap = map[string]any{"start": nowStr}
	}
	periodMap["end"] = nowStr
	encMap["period"] = periodMap
	encMap["hospitalization"] = map[string]any{
		"dischargeDisposition": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/discharge-disposition",
					"code":    "home",
					"display": "Home",
				},
			},
		},
	}
	if _, _, _, savedEnc, uErr := s.upsertResourceMap(r.Context(), tenant, encMap); uErr == nil && savedEnc != nil {
		encMap = savedEnc
	}

	if subj, ok := encMap["subject"].(map[string]any); ok && patRef == "" {
		patRef, _ = subj["reference"].(string)
	}
	compID := "discharge-comp-" + cleanID(encID)
	compMap := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"status":       "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "18842-5",
					"display": "Discharge summary",
				},
			},
		},
		"encounter": map[string]any{"reference": "Encounter/" + encID},
		"date":      nowStr,
		"author":    []map[string]any{{"display": "Attending Hospitalist"}},
		"title":     "Inpatient Hospital Discharge Summary",
	}
	if patRef != "" {
		compMap["subject"] = map[string]any{"reference": patRef}
	}
	if _, _, _, savedComp, uErr := s.upsertResourceMap(r.Context(), tenant, compMap); uErr == nil && savedComp != nil {
		compMap = savedComp
	}

	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":     "encounter",
				"resource": encMap,
			},
			{
				"name":     "dischargeSummary",
				"resource": compMap,
			},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", resp)
}

// handleMedicationRequestDispense implements GET/POST /fhir/r4/{tenant}/MedicationRequest/{id}/$dispense
// and /fhir/r4/{tenant}/MedicationRequest/$dispense.
func (s *Server) handleMedicationRequestDispense(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "MedicationRequest/$dispense requires an active store")
		return
	}

	tenant := r.PathValue("tenant")
	mrID := cleanID(r.PathValue("id"))
	if mrID == "" {
		mrID = cleanID(r.URL.Query().Get("id"))
	}

	var mrMap map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			if body, err := s.decodeOperationBodyMap(r, rawBody, "MedicationRequest"); err == nil && body != nil {
				switch body["resourceType"] {
				case "MedicationRequest":
					mrMap = body
					if id, _ := body["id"].(string); id != "" && mrID == "" {
						mrID = cleanID(id)
					}
				case "Parameters":
					if params, ok := body["parameter"].([]any); ok {
						for _, p := range params {
							pm, ok := p.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							if name == "id" || name == "medicationRequest" || name == "resource" {
								if vs := extractParamStringOrRef(pm); vs != "" && mrID == "" {
									mrID = cleanID(strings.TrimPrefix(vs, "MedicationRequest/"))
								}
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "MedicationRequest" {
									mrMap = res
									if id, _ := res["id"].(string); id != "" && mrID == "" {
										mrID = cleanID(id)
									}
								}
							}
						}
					}
				}
			}
		}
	}

	if mrMap == nil && mrID != "" {
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "MedicationRequest", mrID)
		if err != nil || rec == nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("MedicationRequest/%s not found", mrID))
			return
		}
		if rm, cErr := s.protoToFHIRMapWithMeta("MedicationRequest", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
			mrMap = rm
		}
	}

	if mrMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "MedicationRequest/$dispense requires a stored MedicationRequest/{id} or inline MedicationRequest")
		return
	}
	if mrID == "" {
		mrID = "medreq-disp-1"
	}

	patRef := ""
	if subj, ok := mrMap["subject"].(map[string]any); ok {
		patRef, _ = subj["reference"].(string)
	}
	if patRef == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "MedicationRequest must have a subject reference")
		return
	}

	mcc, _ := mrMap["medicationCodeableConcept"].(map[string]any)
	if len(mcc) == 0 {
		mcc = map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    "197361",
					"display": "Amlodipine 5 MG Oral Tablet",
				},
			},
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	mdID := "meddisp-" + cleanID(mrID)
	mdMap := map[string]any{
		"resourceType": "MedicationDispense",
		"id":           mdID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationdispense"},
		},
		"status":                    "completed",
		"medicationCodeableConcept": mcc,
		"subject":                   map[string]any{"reference": patRef},
		"authorizingPrescription": []map[string]any{
			{"reference": "MedicationRequest/" + mrID},
		},
		"quantity": map[string]any{
			"value":  30.0,
			"unit":   "TAB",
			"system": "http://terminology.hl7.org/CodeSystem/v3-orderableDrugForm",
			"code":   "TAB",
		},
		"daysSupply": map[string]any{
			"value":  30.0,
			"unit":   "d",
			"system": "http://unitsofmeasure.org",
			"code":   "d",
		},
		"whenPrepared":   nowStr,
		"whenHandedOver": nowStr,
	}

	if _, _, _, savedMD, uErr := s.upsertResourceMap(r.Context(), tenant, mdMap); uErr == nil && savedMD != nil {
		mdMap = savedMD
	}

	s.writeOperationResponse(w, r, http.StatusOK, "MedicationDispense", mdMap)
}
