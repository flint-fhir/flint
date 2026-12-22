package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handleQuestionnairePopulate implements POST/GET /fhir/r4/{tenant}/Questionnaire/$populate
// and /fhir/r4/{tenant}/Questionnaire/{id}/$populate per HL7 FHIR SDC $populate.
func (s *Server) handleQuestionnairePopulate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	qID := r.PathValue("id")
	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	subjectRef := strings.TrimSpace(r.URL.Query().Get("subject"))
	if subjectRef == "" {
		subjectRef = strings.TrimSpace(r.URL.Query().Get("patient"))
	}
	questionnaireURL := strings.TrimSpace(r.URL.Query().Get("questionnaire"))
	var questionnaireMap map[string]any

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			if root, err := s.decodeOperationBodyMap(r, bodyBytes, "Questionnaire"); err == nil && root != nil {
				switch root["resourceType"] {
				case "Questionnaire":
					questionnaireMap = root
				case "Parameters":
					if params, ok := root["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "subject", "patient":
								if refMap, ok := pm["valueReference"].(map[string]any); ok {
									if refStr, _ := refMap["reference"].(string); refStr != "" {
										subjectRef = strings.TrimSpace(refStr)
									}
								} else if sVal, _ := pm["valueString"].(string); sVal != "" {
									subjectRef = strings.TrimSpace(sVal)
								}
							case "questionnaire":
								if resMap, ok := pm["resource"].(map[string]any); ok && resMap["resourceType"] == "Questionnaire" {
									questionnaireMap = resMap
								} else if cVal, _ := pm["valueCanonical"].(string); cVal != "" {
									questionnaireURL = strings.TrimSpace(cVal)
								} else if uVal, _ := pm["valueUri"].(string); uVal != "" {
									questionnaireURL = strings.TrimSpace(uVal)
								} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
									if refStr, _ := refMap["reference"].(string); refStr != "" {
										qID = strings.TrimPrefix(refStr, "Questionnaire/")
									}
								}
							case "questionnaireRef":
								if refMap, ok := pm["valueReference"].(map[string]any); ok {
									if refStr, _ := refMap["reference"].(string); refStr != "" {
										qID = strings.TrimPrefix(refStr, "Questionnaire/")
									}
								}
							}
						}
					}
				}
			}
		}
	}

	patientID := strings.TrimPrefix(subjectRef, "Patient/")
	if idx := strings.LastIndex(patientID, "/"); idx != -1 {
		patientID = patientID[idx+1:]
	}
	if patientID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$populate requires a 'subject' (Patient/{id}) parameter")
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) != cleanID(patientID) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "access denied: token is restricted to a different patient compartment")
		return
	}

	// Load Patient resource
	patRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patientID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patientID))
			return
		}
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Patient for $populate")
		return
	}
	if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "Patient", patientID, patRec.ResourceProto) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Patient for Questionnaire/$populate")
		return
	}
	patMap, err := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize Patient for $populate")
		return
	}

	// Load Questionnaire if not provided inline
	if questionnaireMap == nil && qID != "" && qID != "phq-9" && qID != "clinical-intake" {
		qRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Questionnaire", qID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrResourceDeleted) {
				writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Questionnaire/%s not found", qID))
				return
			}
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Questionnaire")
			return
		}
		if qm, err := s.protoToFHIRMapWithMeta("Questionnaire", qRec.ResourceProto, qRec.ResVersion, qRec.LastUpdated); err == nil {
			questionnaireMap = qm
		}
	} else if questionnaireMap == nil && (qID == "phq-9" || qID == "clinical-intake") {
		if qRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Questionnaire", qID); err == nil {
			if qm, err := s.protoToFHIRMapWithMeta("Questionnaire", qRec.ResourceProto, qRec.ResVersion, qRec.LastUpdated); err == nil {
				questionnaireMap = qm
			}
		}
	}
	if questionnaireMap == nil && questionnaireURL != "" {
		sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID: tenant,
			ResType:  "Questionnaire",
			URIs:     map[string]string{"url": questionnaireURL},
			Count:    1,
		})
		if err != nil || len(sr.Matches) == 0 {
			sr, err = s.store.Search(r.Context(), store.SearchParams{
				TenantID: tenant,
				ResType:  "Questionnaire",
				Tokens:   map[string]string{"url": questionnaireURL},
				Count:    1,
			})
		}
		if err == nil && len(sr.Matches) > 0 {
			m := sr.Matches[0]
			if qm, err := s.protoToFHIRMapWithMeta("Questionnaire", m.ResourceProto, m.ResVersion, m.LastUpdated); err == nil {
				questionnaireMap = qm
			}
		}
	}
	if questionnaireMap == nil {
		questionnaireMap = defaultClinicalIntakeQuestionnaire(questionnaireURL)
	}

	// Fetch patient clinical context for pre-population
	evResults, _ := s.store.PatientEverything(r.Context(), store.PatientEverythingParams{
		TenantID:  tenant,
		PatientID: patientID,
		Count:     500,
	})
	var conditions, allergies, meds, observations []map[string]any
	if evResults != nil {
		includes := evResults.Includes
		if hasSecCtx && len(includes) > 0 {
			includes = s.filterAuthorizedIncludes(r, tenant, secCtx, includes)
		}
		for _, m := range includes {
			rm, err := s.protoToFHIRMapWithMeta(m.ResType, m.ResourceProto, m.ResVersion, m.LastUpdated)
			if err != nil {
				continue
			}
			switch m.ResType {
			case "Condition":
				conditions = append(conditions, rm)
			case "AllergyIntolerance":
				allergies = append(allergies, rm)
			case "MedicationRequest":
				meds = append(meds, rm)
			case "Observation":
				observations = append(observations, rm)
			}
		}
	}

	canonicalURL, _ := questionnaireMap["url"].(string)
	if canonicalURL == "" {
		canonicalURL = questionnaireURL
	}
	if canonicalURL == "" && qID != "" {
		canonicalURL = "Questionnaire/" + qID
	}

	var qrItems []any
	if rawItems, ok := questionnaireMap["item"].([]any); ok {
		qrItems = populateQuestionnaireItems(rawItems, patMap, conditions, allergies, meds, observations)
	}

	qr := map[string]any{
		"resourceType": "QuestionnaireResponse",
		"id":           "qr-pop-" + patientID,
		"status":       "in-progress",
		"subject": map[string]any{
			"reference": "Patient/" + patientID,
		},
		"authored": time.Now().UTC().Format(time.RFC3339),
	}
	if canonicalURL != "" {
		qr["questionnaire"] = canonicalURL
	}
	if len(qrItems) > 0 {
		qr["item"] = qrItems
	}

	s.writeTerminologyResourceResponse(w, r, "QuestionnaireResponse", qr)
}

func defaultClinicalIntakeQuestionnaire(urlStr string) map[string]any {
	if urlStr == "" {
		urlStr = "http://flint.health/fhir/Questionnaire/clinical-intake"
	}
	return map[string]any{
		"resourceType": "Questionnaire",
		"id":           "clinical-intake",
		"url":          urlStr,
		"status":       "active",
		"title":        "Flint Standard Clinical Intake & Vital Signs Questionnaire",
		"item": []any{
			map[string]any{"linkId": "patient-name", "text": "Patient Full Name", "type": "string"},
			map[string]any{"linkId": "birthDate", "text": "Date of Birth", "type": "date"},
			map[string]any{"linkId": "gender", "text": "Administrative Gender", "type": "choice"},
			map[string]any{"linkId": "mrn", "text": "Medical Record Number", "type": "string"},
			map[string]any{"linkId": "active-conditions", "text": "Active Problem List", "type": "open-choice"},
			map[string]any{"linkId": "active-allergies", "text": "Known Allergies", "type": "open-choice"},
			map[string]any{"linkId": "active-medications", "text": "Current Medications", "type": "open-choice"},
			map[string]any{"linkId": "vital-heart-rate", "text": "Latest Heart Rate (/min)", "type": "quantity"},
		},
	}
}

func formatPatientDisplayName(pat map[string]any) string {
	names, ok := pat["name"].([]any)
	if !ok || len(names) == 0 {
		return ""
	}
	nm, ok := names[0].(map[string]any)
	if !ok {
		return ""
	}
	if txt, _ := nm["text"].(string); txt != "" {
		return txt
	}
	var parts []string
	if givens, ok := nm["given"].([]any); ok {
		for _, g := range givens {
			if gs, ok := g.(string); ok && gs != "" {
				parts = append(parts, gs)
			}
		}
	}
	if fam, _ := nm["family"].(string); fam != "" {
		parts = append(parts, fam)
	}
	return strings.Join(parts, " ")
}

func populateQuestionnaireItems(
	items []any,
	pat map[string]any,
	conditions, allergies, meds, observations []map[string]any,
) []any {
	var out []any
	for _, rawItem := range items {
		im, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		linkID, _ := im["linkId"].(string)
		text, _ := im["text"].(string)
		itemType, _ := im["type"].(string)
		var codeParts []string
		if rawCodes, ok := im["code"].([]any); ok {
			for _, rc := range rawCodes {
				if cm, ok := rc.(map[string]any); ok {
					if c, _ := cm["code"].(string); c != "" {
						codeParts = append(codeParts, c)
					}
					if d, _ := cm["display"].(string); d != "" {
						codeParts = append(codeParts, d)
					}
				}
			}
		}
		lowerKey := strings.ToLower(linkID + " " + text + " " + strings.Join(codeParts, " "))

		respItem := map[string]any{
			"linkId": linkID,
		}
		if text != "" {
			respItem["text"] = text
		}

		// Recurse for nested groups/items
		if childItems, ok := im["item"].([]any); ok && len(childItems) > 0 {
			populatedChildren := populateQuestionnaireItems(childItems, pat, conditions, allergies, meds, observations)
			if len(populatedChildren) > 0 {
				respItem["item"] = populatedChildren
			}
		}

		if itemType != "group" && itemType != "display" {
			answers := resolveItemAnswers(lowerKey, im, pat, conditions, allergies, meds, observations)
			if len(answers) > 0 {
				respItem["answer"] = answers
			}
		}

		if _, hasAns := respItem["answer"]; hasAns || respItem["item"] != nil {
			out = append(out, respItem)
		}
	}
	return out
}

func resolveItemAnswers(
	lowerKey string,
	itemDef map[string]any,
	pat map[string]any,
	conditions, allergies, meds, observations []map[string]any,
) []any {
	switch {
	case strings.Contains(lowerKey, "name") && !strings.Contains(lowerKey, "medication"):
		if nameStr := formatPatientDisplayName(pat); nameStr != "" {
			return []any{map[string]any{"valueString": nameStr}}
		}
	case strings.Contains(lowerKey, "birthdate") || strings.Contains(lowerKey, "birth-date") || strings.Contains(lowerKey, "dob") || strings.Contains(lowerKey, "date of birth"):
		if bd, _ := pat["birthDate"].(string); bd != "" {
			return []any{map[string]any{"valueDate": bd}}
		}
	case strings.Contains(lowerKey, "gender") || strings.Contains(lowerKey, "sex"):
		if g, _ := pat["gender"].(string); g != "" {
			if itemDef["type"] == "choice" || itemDef["type"] == "coding" {
				return []any{map[string]any{"valueCoding": map[string]any{"system": "http://hl7.org/fhir/administrative-gender", "code": g}}}
			}
			return []any{map[string]any{"valueString": g}}
		}
	case strings.Contains(lowerKey, "mrn") || strings.Contains(lowerKey, "identifier") || strings.Contains(lowerKey, "medical record"):
		if ids, ok := pat["identifier"].([]any); ok {
			for _, rawID := range ids {
				if idm, ok := rawID.(map[string]any); ok {
					if v, _ := idm["value"].(string); v != "" {
						return []any{map[string]any{"valueString": v}}
					}
				}
			}
		}
	case strings.Contains(lowerKey, "condition") || strings.Contains(lowerKey, "problem") || strings.Contains(lowerKey, "diagnosis"):
		var ans []any
		for _, c := range conditions {
			if coding := extractFirstCodingMap(c, "code"); coding != nil {
				ans = append(ans, map[string]any{"valueCoding": coding})
			}
		}
		if len(ans) > 0 {
			return ans
		}
	case strings.Contains(lowerKey, "allerg"):
		var ans []any
		for _, a := range allergies {
			if coding := extractFirstCodingMap(a, "code"); coding != nil {
				ans = append(ans, map[string]any{"valueCoding": coding})
			}
		}
		if len(ans) > 0 {
			return ans
		}
	case strings.Contains(lowerKey, "medication") || strings.Contains(lowerKey, "meds"):
		var ans []any
		for _, m := range meds {
			if coding := extractFirstCodingMap(m, "medicationCodeableConcept"); coding != nil {
				ans = append(ans, map[string]any{"valueCoding": coding})
			}
		}
		if len(ans) > 0 {
			return ans
		}
	case strings.Contains(lowerKey, "heart-rate") || strings.Contains(lowerKey, "heart rate") || strings.Contains(lowerKey, "8867-4"):
		if vq := extractObservationQuantityOrComponent(observations, "8867-4"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "systolic") || strings.Contains(lowerKey, "8480-6") || strings.Contains(lowerKey, "96608-5"):
		if vq := extractObservationQuantityOrComponent(observations, "8480-6", "96608-5"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "diastolic") || strings.Contains(lowerKey, "8462-4") || strings.Contains(lowerKey, "96609-3"):
		if vq := extractObservationQuantityOrComponent(observations, "8462-4", "96609-3"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "blood-pressure") || strings.Contains(lowerKey, "blood pressure") || strings.Contains(lowerKey, "85354-9") || strings.Contains(lowerKey, "96607-7"):
		sysVQ := extractObservationQuantityOrComponent(observations, "8480-6", "96608-5")
		diaVQ := extractObservationQuantityOrComponent(observations, "8462-4", "96609-3")
		if itemDef["type"] == "string" && sysVQ != nil && diaVQ != nil {
			return []any{map[string]any{"valueString": fmt.Sprintf("%v/%v mmHg", sysVQ["value"], diaVQ["value"])}}
		}
		if sysVQ != nil {
			return []any{map[string]any{"valueQuantity": sysVQ}}
		}
	case strings.Contains(lowerKey, "bmi") || strings.Contains(lowerKey, "body-mass-index") || strings.Contains(lowerKey, "body mass index") || strings.Contains(lowerKey, "39156-5"):
		if vq := extractObservationQuantityOrComponent(observations, "39156-5"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "weight") || strings.Contains(lowerKey, "29463-7"):
		if vq := extractObservationQuantityOrComponent(observations, "29463-7"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "height") || strings.Contains(lowerKey, "8302-2"):
		if vq := extractObservationQuantityOrComponent(observations, "8302-2"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	case strings.Contains(lowerKey, "smoking") || strings.Contains(lowerKey, "tobacco") || strings.Contains(lowerKey, "72166-2"):
		for _, obs := range observations {
			if hasCodingCode(obs, "code", "72166-2") {
				if coding := extractFirstCodingMap(obs, "valueCodeableConcept"); coding != nil {
					if itemDef["type"] == "string" {
						if disp, _ := coding["display"].(string); disp != "" {
							return []any{map[string]any{"valueString": disp}}
						}
						if c, _ := coding["code"].(string); c != "" {
							return []any{map[string]any{"valueString": c}}
						}
					}
					return []any{map[string]any{"valueCoding": coding}}
				}
			}
		}
	case strings.Contains(lowerKey, "hba1c") || strings.Contains(lowerKey, "4548-4"):
		if vq := extractObservationQuantityOrComponent(observations, "4548-4"); vq != nil {
			return []any{map[string]any{"valueQuantity": vq}}
		}
	}

	// Fallback to Questionnaire.item.initial if present
	if initials, ok := itemDef["initial"].([]any); ok && len(initials) > 0 {
		return initials
	}
	return nil
}

func extractObservationQuantityOrComponent(observations []map[string]any, codes ...string) map[string]any {
	for _, obs := range observations {
		for _, code := range codes {
			if hasCodingCode(obs, "code", code) {
				if vq, ok := obs["valueQuantity"].(map[string]any); ok {
					return vq
				}
			}
		}
		if comps, ok := obs["component"].([]any); ok {
			for _, rawComp := range comps {
				compMap, ok := rawComp.(map[string]any)
				if !ok {
					continue
				}
				for _, code := range codes {
					if hasCodingCode(compMap, "code", code) {
						if vq, ok := compMap["valueQuantity"].(map[string]any); ok {
							return vq
						}
					}
				}
			}
		}
	}
	return nil
}

func extractFirstCodingMap(res map[string]any, field string) map[string]any {
	cc, ok := res[field].(map[string]any)
	if !ok {
		return nil
	}
	codings, ok := cc["coding"].([]any)
	if !ok || len(codings) == 0 {
		return nil
	}
	if cm, ok := codings[0].(map[string]any); ok {
		return cm
	}
	return nil
}

func hasCodingCode(res map[string]any, field, wantCode string) bool {
	cc, ok := res[field].(map[string]any)
	if !ok {
		return false
	}
	codings, _ := cc["coding"].([]any)
	for _, rawC := range codings {
		if cm, ok := rawC.(map[string]any); ok {
			if c, _ := cm["code"].(string); strings.EqualFold(c, wantCode) {
				return true
			}
		}
	}
	return false
}
