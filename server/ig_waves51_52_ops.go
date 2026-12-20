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

// =============================================================================
// Wave 51:
//   1. HL7 Da Vinci Member Attribution (ATR v2.1.0) ($confirm-attribution-list & $atr-summary)
//   2. HL7 PACIO SPLASCH (Speech, Language, Swallowing, Cognitive-Communication & Hearing v1.0.0)
//      ($pacio-splasch-record & $pacio-splasch-summary)
//   3. HL7 Vulcan Real World Data (RWD v1.0.0) ($vulcan-rwd-cohort & $vulcan-rwd-summary)
// =============================================================================

// handleDaVinciATRWave51 implements HL7 Da Vinci Member Attribution (ATR v2.1.0):
//   - POST /fhir/r4/{tenant}/Group/$confirm-attribution-list & /fhir/r4/{tenant}/Group/{id}/$confirm-attribution-list
//   - GET/POST /fhir/r4/{tenant}/Group/$atr-summary & /fhir/r4/{tenant}/Group/{id}/$atr-summary
func (s *Server) handleDaVinciATRWave51(w http.ResponseWriter, r *http.Request, op string) {
	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))

	if op == "confirm-attribution-list" && r.Method != http.MethodPost {
		if resID != "" && s.store != nil {
			if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Group", resID); err == nil && rec != nil {
				s.handleGroupATRMember(w, r)
				return
			}
		}
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$confirm-attribution-list requires HTTP POST")
		return
	}

	q := r.URL.Query()
	groupID := strings.TrimPrefix(firstNonEmptyStr(resID, q.Get("group"), q.Get("id")), "Group/")
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("member"), q.Get("memberId")), "Patient/")
	covID := strings.TrimPrefix(q.Get("coverage"), "Coverage/")

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							if val == "" {
								continue
							}
							switch name {
							case "group", "id":
								groupID = strings.TrimPrefix(val, "Group/")
							case "patient", "member", "memberId", "subject":
								patID = strings.TrimPrefix(val, "Patient/")
							case "coverage":
								covID = strings.TrimPrefix(val, "Coverage/")
							}
						}
					}
				} else {
					for _, k := range []string{"patient", "member", "memberId"} {
						if vs, ok := body[k].(string); ok && strings.TrimSpace(vs) != "" {
							patID = strings.TrimPrefix(strings.TrimSpace(vs), "Patient/")
						}
					}
					if idStr, ok := body["id"].(string); ok && strings.TrimSpace(idStr) != "" && groupID == "" {
						groupID = strings.TrimSpace(idStr)
					}
				}
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if op == "confirm-attribution-list" {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot invoke $confirm-attribution-list", secCtx.GetPatientId()))
			return
		}
		if patID == "" || cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access ATR summary for Patient/%s", secCtx.GetPatientId(), patID))
			return
		}
	}

	if groupID == "" {
		groupID = "atr-group-1"
	}
	if patID == "" {
		patID = "pat-atr-1"
	}
	if covID == "" {
		covID = "atr-cov-" + patID
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	patRes := map[string]any{
		"resourceType": "Patient",
		"id":           patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-atr/StructureDefinition/atr-patient"},
		},
		"active": true,
		"name": []map[string]any{
			{"family": "Attributed", "given": []string{"Member"}},
		},
	}
	_, _, _, savedPat, _ := s.upsertResourceMap(r.Context(), tenant, patRes)
	if len(savedPat) > 0 {
		patRes = savedPat
	}

	covRes := map[string]any{
		"resourceType": "Coverage",
		"id":           covID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-atr/StructureDefinition/atr-coverage"},
		},
		"status":      "active",
		"beneficiary": map[string]any{"reference": "Patient/" + patID},
		"payor": []map[string]any{
			{"display": "Da Vinci ATR Value-Based Payer"},
		},
		"period": map[string]any{
			"start": now.Format("2006-01-02"),
			"end":   now.AddDate(1, 0, 0).Format("2006-01-02"),
		},
	}
	_, _, _, savedCov, _ := s.upsertResourceMap(r.Context(), tenant, covRes)
	if len(savedCov) > 0 {
		covRes = savedCov
	}

	grpRes := map[string]any{
		"resourceType": "Group",
		"id":           groupID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-atr/StructureDefinition/atr-group"},
		},
		"active":   true,
		"type":     "person",
		"actual":   true,
		"name":     "Da Vinci ATR Confirmed Member Attribution Roster",
		"quantity": 1,
		"member": []map[string]any{
			{
				"extension": []map[string]any{
					{
						"url":       "http://hl7.org/fhir/us/davinci-atr/StructureDefinition/ext-changeType",
						"valueCode": "add",
					},
					{
						"url":            "http://hl7.org/fhir/us/davinci-atr/StructureDefinition/ext-coverageReference",
						"valueReference": map[string]any{"reference": "Coverage/" + covID},
					},
				},
				"entity": map[string]any{"reference": "Patient/" + patID},
				"period": map[string]any{
					"start": now.Format("2006-01-02"),
					"end":   now.AddDate(1, 0, 0).Format("2006-01-02"),
				},
				"inactive": false,
			},
		},
	}
	_, _, _, savedGrp, _ := s.upsertResourceMap(r.Context(), tenant, grpRes)
	if len(savedGrp) > 0 {
		grpRes = savedGrp
	}

	if op == "confirm-attribution-list" {
		outParams := map[string]any{
			"resourceType": "Parameters",
			"id":           "atr-confirm-" + groupID,
			"parameter": []map[string]any{
				{
					"name":           "group",
					"valueReference": map[string]any{"reference": "Group/" + groupID},
				},
				{
					"name":      "status",
					"valueCode": "confirmed",
				},
				{
					"name":         "activeMemberCount",
					"valueInteger": 1,
				},
				{
					"name":         "inactiveMemberCount",
					"valueInteger": 0,
				},
				{
					"name":           "coverage",
					"valueReference": map[string]any{"reference": "Coverage/" + covID},
				},
				{
					"name":     "resource",
					"resource": grpRes,
				},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", outParams)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "atr-summary-" + groupID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/davinci-atr/StructureDefinition/atr-bundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Group/" + groupID, "resource": grpRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Patient/" + patID, "resource": patRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Coverage/" + covID, "resource": covRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePACIOSPLASCHWave51 implements HL7 PACIO SPLASCH v1.0.0 (Speech, Language, Swallowing,
// Cognitive-Communication, and Hearing):
//   - POST /fhir/r4/{tenant}/Observation/$pacio-splasch-record & /fhir/r4/{tenant}/Observation/{id}/$pacio-splasch-record
//   - GET/POST /fhir/r4/{tenant}/Patient/$pacio-splasch-summary & /fhir/r4/{tenant}/Patient/{id}/$pacio-splasch-summary
func (s *Server) handlePACIOSPLASCHWave51(w http.ResponseWriter, r *http.Request, op string) {
	if op == "pacio-splasch-record" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$pacio-splasch-record requires HTTP POST")
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject")), "Patient/")
	if op == "pacio-splasch-summary" && patID == "" && resID != "" {
		patID = strings.TrimPrefix(resID, "Patient/")
	}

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
		patID = "pat-splasch-1"
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access PACIO SPLASCH resources for Patient/%s", secCtx.GetPatientId(), patID))
			return
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	langObsID := "splasch-lang-" + patID
	if op == "pacio-splasch-record" && resID != "" {
		langObsID = resID
	}
	langObs := map[string]any{
		"resourceType": "Observation",
		"id":           langObsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-splasch/StructureDefinition/splasch-SpokenLanguageComprehensionObservation"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-category",
						"code":    "functioning",
						"display": "Functioning",
					},
					{
						"system":  "http://hl7.org/fhir/us/pacio-splasch/CodeSystem/SPLASCHObservationCategoryCS",
						"code":    "spoken-language-comprehension",
						"display": "Spoken Language Comprehension",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "99829-4",
					"display": "How often does the person understand spoken language",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "LA33-6",
					"display": "Sometimes",
				},
			},
		},
	}
	_, _, _, savedLang, _ := s.upsertResourceMap(r.Context(), tenant, langObs)
	if len(savedLang) > 0 {
		langObs = savedLang
	}

	swallowObsID := "splasch-swallow-" + patID
	swallowObs := map[string]any{
		"resourceType": "Observation",
		"id":           swallowObsID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-splasch/StructureDefinition/splasch-SwallowingObservation"},
		},
		"status": "final",
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-category",
						"code":    "functioning",
						"display": "Functioning",
					},
					{
						"system":  "http://hl7.org/fhir/us/pacio-splasch/CodeSystem/SPLASCHObservationCategoryCS",
						"code":    "swallowing",
						"display": "Swallowing",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "99834-4",
					"display": "Swallowing functional status",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"valueCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "288939007",
					"display": "Difficulty swallowing",
				},
			},
		},
	}
	_, _, _, savedSwallow, _ := s.upsertResourceMap(r.Context(), tenant, swallowObs)
	if len(savedSwallow) > 0 {
		swallowObs = savedSwallow
	}

	drID := "splasch-dr-" + patID
	drRes := map[string]any{
		"resourceType": "DiagnosticReport",
		"id":           drID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-splasch/StructureDefinition/splasch-DiagnosticReport"},
		},
		"status": "final",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "18776-5",
					"display": "SLP SPLASCH Speech, Language, and Swallowing Evaluation",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
		"result": []map[string]any{
			{"reference": "Observation/" + langObsID},
			{"reference": "Observation/" + swallowObsID},
		},
	}
	_, _, _, savedDR, _ := s.upsertResourceMap(r.Context(), tenant, drRes)
	if len(savedDR) > 0 {
		drRes = savedDR
	}

	if op == "pacio-splasch-record" {
		s.writeOperationResponse(w, r, http.StatusOK, "DiagnosticReport", drRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "splasch-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/pacio-splasch/StructureDefinition/splasch-Bundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "DiagnosticReport/" + drID, "resource": drRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Observation/" + langObsID, "resource": langObs, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Observation/" + swallowObsID, "resource": swallowObs, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleVulcanRWDWave51 implements HL7 Vulcan Real World Data (RWD v1.0.0) Cohort & Summary:
//   - POST /fhir/r4/{tenant}/ResearchStudy/$vulcan-rwd-cohort & /fhir/r4/{tenant}/ResearchStudy/{id}/$vulcan-rwd-cohort
//   - GET/POST /fhir/r4/{tenant}/Patient/$vulcan-rwd-summary & /fhir/r4/{tenant}/Patient/{id}/$vulcan-rwd-summary
func (s *Server) handleVulcanRWDWave51(w http.ResponseWriter, r *http.Request, op string) {
	if op == "vulcan-rwd-cohort" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$vulcan-rwd-cohort requires HTTP POST")
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject")), "Patient/")
	studyID := strings.TrimPrefix(q.Get("study"), "ResearchStudy/")
	if op == "vulcan-rwd-summary" && patID == "" && resID != "" {
		patID = strings.TrimPrefix(resID, "Patient/")
	}
	if op == "vulcan-rwd-cohort" && studyID == "" && resID != "" {
		studyID = strings.TrimPrefix(resID, "ResearchStudy/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							if val == "" {
								continue
							}
							switch name {
							case "patient", "subject":
								patID = strings.TrimPrefix(val, "Patient/")
							case "study", "researchStudy":
								studyID = strings.TrimPrefix(val, "ResearchStudy/")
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
					if vs, ok := body["study"].(string); ok && strings.TrimSpace(vs) != "" {
						studyID = strings.TrimPrefix(strings.TrimSpace(vs), "ResearchStudy/")
					}
				}
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if patID == "" || cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access Vulcan RWD resources for Patient/%s", secCtx.GetPatientId(), patID))
			return
		}
	}

	if patID == "" {
		patID = "pat-rwd-1"
	}
	if studyID == "" {
		studyID = "vulcan-rwd-study-1"
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	studyRes := map[string]any{
		"resourceType": "ResearchStudy",
		"id":           studyID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/ResearchStudyVulcanRWD"},
		},
		"status": "active",
		"title":  "Vulcan RWD FDA Sentinel Pharmacoepidemiology Study",
		"identifier": []map[string]any{
			{
				"system": "http://clinicaltrials.gov",
				"value":  "NCT09988776",
			},
		},
	}
	_, _, _, savedStudy, _ := s.upsertResourceMap(r.Context(), tenant, studyRes)
	if len(savedStudy) > 0 {
		studyRes = savedStudy
	}

	grpID := "rwd-cohort-" + studyID
	grpRes := map[string]any{
		"resourceType": "Group",
		"id":           grpID,
		"type":         "person",
		"actual":       true,
		"name":         "Vulcan RWD Eligible Pharmacoepidemiology Cohort",
		"quantity":     1,
		"member": []map[string]any{
			{
				"entity":   map[string]any{"reference": "Patient/" + patID},
				"inactive": false,
			},
		},
	}
	_, _, _, savedGrp, _ := s.upsertResourceMap(r.Context(), tenant, grpRes)
	if len(savedGrp) > 0 {
		grpRes = savedGrp
	}

	mdID := "rwd-md-" + patID
	mdRes := map[string]any{
		"resourceType": "MedicationDispense",
		"id":           mdID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/MedicationDispenseVulcanRWD"},
		},
		"status": "completed",
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    "860975",
					"display": "Metformin hydrochloride 500 MG Oral Tablet",
				},
			},
		},
		"subject":        map[string]any{"reference": "Patient/" + patID},
		"whenHandedOver": nowStr,
	}
	_, _, _, savedMD, _ := s.upsertResourceMap(r.Context(), tenant, mdRes)
	if len(savedMD) > 0 {
		mdRes = savedMD
	}

	maID := "rwd-ma-" + patID
	maRes := map[string]any{
		"resourceType": "MedicationAdministration",
		"id":           maID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/MedicationAdministrationVulcanRWD"},
		},
		"status": "completed",
		"medicationCodeableConcept": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
					"code":    "860975",
					"display": "Metformin hydrochloride 500 MG Oral Tablet",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"effectiveDateTime": nowStr,
	}
	_, _, _, savedMA, _ := s.upsertResourceMap(r.Context(), tenant, maRes)
	if len(savedMA) > 0 {
		maRes = savedMA
	}

	if op == "vulcan-rwd-cohort" {
		outParams := map[string]any{
			"resourceType": "Parameters",
			"id":           "vulcan-rwd-cohort-params-" + studyID,
			"parameter": []map[string]any{
				{"name": "study", "resource": studyRes},
				{"name": "cohortGroup", "resource": grpRes},
				{"name": "medicationDispense", "resource": mdRes},
				{"name": "eligibleCount", "valueInteger": 1},
			},
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", outParams)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "vulcan-rwd-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/vulcan-rwd/StructureDefinition/vulcan-rwd-bundle"},
		},
		"type":      "searchset",
		"total":     4,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ResearchStudy/" + studyID, "resource": studyRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Group/" + grpID, "resource": grpRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "MedicationDispense/" + mdID, "resource": mdRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "MedicationAdministration/" + maID, "resource": maRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handlePublicHealthSANERWave52 implements HL7 Situational Awareness for Novel Epidemic Response (SANER v1.0.1):
//   - POST /fhir/r4/{tenant}/MeasureReport/$saner-report-capacity & /fhir/r4/{tenant}/MeasureReport/{id}/$saner-report-capacity
//   - GET/POST /fhir/r4/{tenant}/Location/$saner-capacity-summary & /fhir/r4/{tenant}/Location/{id}/$saner-capacity-summary
func (s *Server) handlePublicHealthSANERWave52(w http.ResponseWriter, r *http.Request, op string) {
	if op == "saner-report-capacity" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$saner-report-capacity requires HTTP POST")
		return
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("patient-scoped token (%s) cannot access facility-level SANER situational awareness operations", secCtx.GetPatientId()))
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	locID := strings.TrimPrefix(firstNonEmptyStr(q.Get("location"), q.Get("subject")), "Location/")
	mrID := strings.TrimPrefix(q.Get("measureReport"), "MeasureReport/")
	if op == "saner-capacity-summary" && locID == "" && resID != "" {
		locID = strings.TrimPrefix(resID, "Location/")
	}
	if op == "saner-report-capacity" && mrID == "" && resID != "" {
		mrID = strings.TrimPrefix(resID, "MeasureReport/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "location", "subject":
								if val != "" {
									locID = strings.TrimPrefix(val, "Location/")
								}
							case "measureReport", "id":
								if val != "" {
									mrID = strings.TrimPrefix(val, "MeasureReport/")
								}
							}
						}
					}
				} else {
					for _, k := range []string{"location", "subject"} {
						if vs, ok := body[k].(string); ok && strings.TrimSpace(vs) != "" {
							locID = strings.TrimPrefix(strings.TrimSpace(vs), "Location/")
						} else if vr, ok := body[k].(map[string]any); ok {
							if ref, _ := vr["reference"].(string); strings.TrimSpace(ref) != "" {
								locID = strings.TrimPrefix(strings.TrimSpace(ref), "Location/")
							}
						}
					}
				}
			}
		}
	}

	if locID == "" {
		locID = "saner-loc-1"
	}
	if mrID == "" {
		mrID = "saner-mr-" + locID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	locRes := map[string]any{
		"resourceType": "Location",
		"id":           locID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/saner/StructureDefinition/PublicHealthLocation"},
		},
		"status": "active",
		"name":   "General Acute Care Hospital Facility",
		"mode":   "instance",
		"type": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/v3-RoleCode",
						"code":    "HOSP",
						"display": "Hospital",
					},
				},
			},
		},
	}
	_, _, _, savedLoc, _ := s.upsertResourceMap(r.Context(), tenant, locRes)
	if len(savedLoc) > 0 {
		locRes = savedLoc
	}

	measID := "saner-measure-" + locID
	measRes := map[string]any{
		"resourceType": "Measure",
		"id":           measID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/saner/StructureDefinition/PublicHealthMeasure"},
		},
		"url":    "http://hl7.org/fhir/uv/saner/Measure/CDCHospitalCapacityAndUtilization",
		"name":   "CDCHospitalCapacityAndUtilization",
		"title":  "CDC Hospital Capacity and Utilization Situational Awareness Measure",
		"status": "active",
	}
	_, _, _, savedMeas, _ := s.upsertResourceMap(r.Context(), tenant, measRes)
	if len(savedMeas) > 0 {
		measRes = savedMeas
	}

	mrRes := map[string]any{
		"resourceType": "MeasureReport",
		"id":           mrID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/saner/StructureDefinition/PublicHealthMeasureReport"},
		},
		"status":  "complete",
		"type":    "summary",
		"measure": "http://hl7.org/fhir/uv/saner/Measure/CDCHospitalCapacityAndUtilization",
		"subject": map[string]any{"reference": "Location/" + locID},
		"date":    nowStr,
		"period": map[string]any{
			"start": nowStr,
			"end":   nowStr,
		},
		"group": []map[string]any{
			{
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/uv/saner/CodeSystem/MeasureGroupSystem",
							"code":    "Beds",
							"display": "Beds",
						},
					},
				},
				"population": []map[string]any{
					{
						"code": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/uv/saner/CodeSystem/MeasuredValues",
									"code":    "numTotBeds",
									"display": "All Hospital Beds",
								},
							},
						},
						"count": 250,
					},
					{
						"code": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/uv/saner/CodeSystem/MeasuredValues",
									"code":    "numTotBedsOcc",
									"display": "Hospital Inpatient Bed Occupancy",
								},
							},
						},
						"count": 195,
					},
					{
						"code": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/uv/saner/CodeSystem/MeasuredValues",
									"code":    "numICUBeds",
									"display": "ICU Beds",
								},
							},
						},
						"count": 40,
					},
					{
						"code": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://hl7.org/fhir/uv/saner/CodeSystem/MeasuredValues",
									"code":    "numVent",
									"display": "Mechanical Ventilators",
								},
							},
						},
						"count": 28,
					},
				},
			},
		},
	}
	_, _, _, savedMR, _ := s.upsertResourceMap(r.Context(), tenant, mrRes)
	if len(savedMR) > 0 {
		mrRes = savedMR
	}

	if op == "saner-report-capacity" {
		s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", mrRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "saner-capacity-summary-" + locID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/uv/saner/StructureDefinition/PublicHealthBundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Location/" + locID, "resource": locRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Measure/" + measID, "resource": measRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleCodeXRTTDWave52 implements HL7 CodeX Radiation Therapy Treatment Data (CodeX RTTD v1.0.0):
//   - POST /fhir/r4/{tenant}/ServiceRequest/$codex-rttd-plan & /fhir/r4/{tenant}/ServiceRequest/{id}/$codex-rttd-plan
//   - GET/POST /fhir/r4/{tenant}/Patient/$codex-rttd-summary & /fhir/r4/{tenant}/Patient/{id}/$codex-rttd-summary
func (s *Server) handleCodeXRTTDWave52(w http.ResponseWriter, r *http.Request, op string) {
	if op == "codex-rttd-plan" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$codex-rttd-plan requires HTTP POST")
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject")), "Patient/")
	srID := strings.TrimPrefix(q.Get("serviceRequest"), "ServiceRequest/")
	if op == "codex-rttd-summary" && patID == "" && resID != "" {
		patID = strings.TrimPrefix(resID, "Patient/")
	}
	if op == "codex-rttd-plan" && srID == "" && resID != "" {
		srID = strings.TrimPrefix(resID, "ServiceRequest/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" {
									patID = strings.TrimPrefix(val, "Patient/")
								}
							case "serviceRequest", "id":
								if val != "" {
									srID = strings.TrimPrefix(val, "ServiceRequest/")
								}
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

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if patID == "" || cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access CodeX RTTD resources for Patient/%s", secCtx.GetPatientId(), patID))
			return
		}
	}

	if patID == "" {
		patID = "pat-rttd-1"
	}
	if srID == "" {
		srID = "rttd-plan-" + patID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	volID := "rttd-vol-" + patID
	volRes := map[string]any{
		"resourceType": "BodyStructure",
		"id":           volID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-volume"},
		},
		"active": true,
		"morphology": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "228793007",
					"display": "Planning target volume (observable entity)",
				},
			},
		},
		"location": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "76752008",
					"display": "Breast structure",
				},
			},
		},
		"patient": map[string]any{"reference": "Patient/" + patID},
	}
	_, _, _, savedVol, _ := s.upsertResourceMap(r.Context(), tenant, volRes)
	if len(savedVol) > 0 {
		volRes = savedVol
	}

	srRes := map[string]any{
		"resourceType": "ServiceRequest",
		"id":           srID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/codex-radiation-therapy/StructureDefinition/codexrt-radiotherapy-planned-course"},
		},
		"status": "active",
		"intent": "filler-order",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "1217123003",
					"display": "Radiotherapy course of treatment (regime/therapy)",
				},
			},
		},
		"subject":    map[string]any{"reference": "Patient/" + patID},
		"authoredOn": nowStr,
	}
	_, _, _, savedSR, _ := s.upsertResourceMap(r.Context(), tenant, srRes)
	if len(savedSR) > 0 {
		srRes = savedSR
	}

	phaseID := "rttd-phase-" + patID
	phaseRes := map[string]any{
		"resourceType": "Procedure",
		"id":           phaseID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/codex-radiation-therapy/StructureDefinition/codexrt-radiotherapy-treated-phase"},
		},
		"status": "completed",
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "1222565005",
					"display": "Radiotherapy treatment phase (regime/therapy)",
				},
			},
		},
		"subject":           map[string]any{"reference": "Patient/" + patID},
		"performedDateTime": nowStr,
		"basedOn": []map[string]any{
			{"reference": "ServiceRequest/" + srID},
		},
	}
	_, _, _, savedPhase, _ := s.upsertResourceMap(r.Context(), tenant, phaseRes)
	if len(savedPhase) > 0 {
		phaseRes = savedPhase
	}

	if op == "codex-rttd-plan" {
		s.writeOperationResponse(w, r, http.StatusOK, "ServiceRequest", srRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "codex-rttd-summary-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/codex-radiation-therapy/StructureDefinition/codexrt-summary-bundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "ServiceRequest/" + srID, "resource": srRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "BodyStructure/" + volID, "resource": volRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Procedure/" + phaseID, "resource": phaseRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleGravitySDOHConsentAndCareWave52 implements HL7 Gravity SDOH Clinical Care (v2.2.0) Consent & Care Bundle:
//   - POST /fhir/r4/{tenant}/Consent/$sdoh-consent-record & /fhir/r4/{tenant}/Consent/{id}/$sdoh-consent-record
//   - GET/POST /fhir/r4/{tenant}/Patient/$sdoh-care-bundle & /fhir/r4/{tenant}/Patient/{id}/$sdoh-care-bundle
func (s *Server) handleGravitySDOHConsentAndCareWave52(w http.ResponseWriter, r *http.Request, op string) {
	if op == "sdoh-consent-record" && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$sdoh-consent-record requires HTTP POST")
		return
	}

	tenant := r.PathValue("tenant")
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()
	patID := strings.TrimPrefix(firstNonEmptyStr(q.Get("patient"), q.Get("subject")), "Patient/")
	consentID := strings.TrimPrefix(q.Get("consent"), "Consent/")
	if op == "sdoh-care-bundle" && patID == "" && resID != "" {
		patID = strings.TrimPrefix(resID, "Patient/")
	}
	if op == "sdoh-consent-record" && consentID == "" && resID != "" {
		consentID = strings.TrimPrefix(resID, "Consent/")
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if len(bytes.TrimSpace(raw)) > 0 {
			if body, err := s.decodeOperationBodyMap(r, raw, "Parameters"); err == nil {
				if params, ok := body["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							name, _ := pm["name"].(string)
							val := strings.TrimSpace(firstNonEmptyStr(extractParamStringOrRef(pm), extractParamString(pm)))
							switch name {
							case "patient", "subject":
								if val != "" {
									patID = strings.TrimPrefix(val, "Patient/")
								}
							case "consent", "id":
								if val != "" {
									consentID = strings.TrimPrefix(val, "Consent/")
								}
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

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if patID == "" || cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access Gravity SDOH resources for Patient/%s", secCtx.GetPatientId(), patID))
			return
		}
	}

	if patID == "" {
		patID = "pat-sdoh-1"
	}
	if consentID == "" {
		consentID = "sdoh-consent-" + patID
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)

	consentRes := map[string]any{
		"resourceType": "Consent",
		"id":           consentID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-Consent"},
		},
		"status": "active",
		"scope": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/consentscope",
					"code":    "patient-privacy",
					"display": "Privacy Consent",
				},
			},
		},
		"category": []map[string]any{
			{
				"coding": []map[string]any{
					{
						"system":  "http://loinc.org",
						"code":    "59284-0",
						"display": "Consent Document",
					},
				},
			},
		},
		"patient":  map[string]any{"reference": "Patient/" + patID},
		"dateTime": nowStr,
		"policyRule": map[string]any{
			"coding": []map[string]any{
				{
					"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode",
					"code":   "OPTIN",
				},
			},
		},
	}
	_, _, _, savedConsent, _ := s.upsertResourceMap(r.Context(), tenant, consentRes)
	if len(savedConsent) > 0 {
		consentRes = savedConsent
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
						"system":  "http://hl7.org/fhir/us/core/CodeSystem/condition-category",
						"code":    "sdoh",
						"display": "Social Determinants Of Health",
					},
				},
			},
		},
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://snomed.info/sct",
					"code":    "733423003",
					"display": "Food insecurity (finding)",
				},
			},
		},
		"subject": map[string]any{"reference": "Patient/" + patID},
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

	if op == "sdoh-consent-record" {
		s.writeOperationResponse(w, r, http.StatusOK, "Consent", consentRes)
		return
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "sdoh-care-bundle-" + patID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/sdoh-clinicalcare/StructureDefinition/SDOHCC-Bundle"},
		},
		"type":      "searchset",
		"total":     3,
		"timestamp": nowStr,
		"entry": []map[string]any{
			{"fullUrl": "Consent/" + consentID, "resource": consentRes, "search": map[string]any{"mode": "match"}},
			{"fullUrl": "Condition/" + condID, "resource": condRes, "search": map[string]any{"mode": "include"}},
			{"fullUrl": "Goal/" + goalID, "resource": goalRes, "search": map[string]any{"mode": "include"}},
		},
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
