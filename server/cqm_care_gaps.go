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

// handleCareGaps implements GET/POST /fhir/r4/{tenant}/Measure/$care-gaps
// and GET/POST /fhir/r4/{tenant}/Measure/{id}/$care-gaps per the HL7 Da Vinci DEQM IG.
func (s *Server) handleCareGaps(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	measureRef := strings.TrimSpace(r.PathValue("id"))
	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	q := r.URL.Query()
	var measureRefs []string
	if measureRef != "" {
		measureRefs = append(measureRefs, measureRef)
	}
	for _, key := range []string{"measureId", "measure"} {
		for _, v := range q[key] {
			for part := range strings.SplitSeq(v, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					measureRefs = append(measureRefs, trimmed)
				}
			}
		}
	}
	periodStartStr := strings.TrimSpace(q.Get("periodStart"))
	periodEndStr := strings.TrimSpace(q.Get("periodEnd"))
	subjectRef := strings.TrimSpace(q.Get("subject"))
	if subjectRef == "" {
		subjectRef = strings.TrimSpace(q.Get("patient"))
	}
	var statusFilters []string
	for _, v := range q["status"] {
		for part := range strings.SplitSeq(v, ",") {
			if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
				statusFilters = append(statusFilters, trimmed)
			}
		}
	}

	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err == nil && len(strings.TrimSpace(string(body))) > 0 {
			payload, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Measure/$care-gaps")
				return
			}
			if payload["resourceType"] == "Parameters" {
				if params, ok := payload["parameter"].([]any); ok {
					for _, rawP := range params {
						pm, ok := rawP.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						val := extractParamString(pm)
						switch name {
						case "measureId", "measure":
							if val != "" {
								measureRefs = append(measureRefs, val)
							}
						case "periodStart":
							if periodStartStr == "" {
								periodStartStr = val
							}
						case "periodEnd":
							if periodEndStr == "" {
								periodEndStr = val
							}
						case "subject", "patient":
							if subjectRef == "" {
								subjectRef = val
							}
						case "status":
							if val != "" {
								for part := range strings.SplitSeq(val, ",") {
									if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
										statusFilters = append(statusFilters, trimmed)
									}
								}
							}
						}
					}
				}
			}
		}
	}

	wantStatus := make(map[string]bool)
	for _, st := range statusFilters {
		switch st {
		case "open-gap", "closed-gap", "not-in-population":
			wantStatus[st] = true
		default:
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid $care-gaps status %q: expected open-gap, closed-gap, or not-in-population", st))
			return
		}
	}
	if len(wantStatus) == 0 {
		wantStatus["open-gap"] = true
		wantStatus["closed-gap"] = true
	}

	if periodStartStr == "" {
		periodStartStr = "2000-01-01"
	}
	if periodEndStr == "" {
		periodEndStr = "2099-12-31"
	}
	periodStart, err := parseFlexibleDate(periodStartStr, false)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid periodStart %q: %v", periodStartStr, err))
		return
	}
	periodEnd, err := parseFlexibleDate(periodEndStr, true)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid periodEnd %q: %v", periodEndStr, err))
		return
	}
	if periodEnd.Before(periodStart) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "periodEnd must not be before periodStart")
		return
	}

	var targetPatientID string
	if subjectRef != "" {
		targetPatientID = cleanID(subjectRef)
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		allowedPat := cleanID(secCtx.GetPatientId())
		if allowedPat == "" {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token is missing patient_id")
			return
		}
		if targetPatientID != "" && targetPatientID != allowedPat {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot evaluate care gaps for another patient")
			return
		}
		targetPatientID = allowedPat
	}

	if len(measureRefs) == 0 {
		measureRefs = []string{MeasureIDCMS165, MeasureIDCMS122}
	}
	var specs []*measureSpec
	seenSpecIDs := make(map[string]bool)
	for _, mr := range measureRefs {
		sp, err := resolveMeasureSpec(r.Context(), s, tenant, mr)
		if errors.Is(err, store.ErrNotFound) || sp == nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Measure %q not found", mr))
			return
		}
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to resolve Measure")
			return
		}
		if !seenSpecIDs[sp.id] {
			seenSpecIDs[sp.id] = true
			specs = append(specs, sp)
		}
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Patient data for Measure/$care-gaps")
			return
		}
		if !auth.Allows(secCtx, "Condition", auth.ActionRead) && !auth.Allows(secCtx, "Condition", auth.ActionSearch) &&
			!auth.Allows(secCtx, "Observation", auth.ActionRead) && !auth.Allows(secCtx, "Observation", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient clinical read scope for Measure/$care-gaps")
			return
		}
		if auth.IsPatientRestricted(secCtx) {
			allowedPat := cleanID(secCtx.GetPatientId())
			if targetPatientID != "" && cleanID(targetPatientID) != allowedPat {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot invoke Measure/$care-gaps for another patient")
				return
			}
			targetPatientID = allowedPat
		}
	}

	patSearch := store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Count:    200,
	}
	if targetPatientID != "" {
		patSearch.ID = targetPatientID
	}
	patResults, err := s.store.Search(r.Context(), patSearch)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query patients for Measure/$care-gaps")
		return
	}
	if targetPatientID != "" && len(patResults.Matches) == 0 {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", targetPatientID))
		return
	}

	patIDs := make([]string, 0, len(patResults.Matches))
	patMaps := make(map[string]map[string]any, len(patResults.Matches))
	for _, patRec := range patResults.Matches {
		patIDs = append(patIDs, patRec.ResID)
		if pm, err := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated); err == nil {
			patMaps[patRec.ResID] = pm
		}
	}
	cohortSnaps := s.loadCohortClinicalSnapshots(r.Context(), tenant, patIDs)

	nowStr := time.Now().UTC().Format(time.RFC3339)
	compSubject := map[string]any{"display": "Tenant Cohort"}
	if len(patIDs) == 1 {
		compSubject = map[string]any{"reference": "Patient/" + patIDs[0]}
	}

	var sections []map[string]any
	var extraEntries []map[string]any
	addedPatients := make(map[string]bool)

	for _, patID := range patIDs {
		snap := cohortSnaps[patID]
		for _, spec := range specs {
			inInitPop, inDenom, inExcl, inNum, evalRefs := evaluatePatientForMeasure(spec.kind, snap, periodStart, periodEnd)
			gapStatus := "not-in-population"
			gapDisplay := "Not in Population"
			if inDenom && !inExcl {
				if spec.improvementNotation == "decrease" {
					// Inverse measure (e.g. CMS122 poor control): numerator means poor control (open gap)
					if inNum {
						gapStatus = "open-gap"
						gapDisplay = "Open Gap"
					} else {
						gapStatus = "closed-gap"
						gapDisplay = "Closed Gap"
					}
				} else {
					if inNum {
						gapStatus = "closed-gap"
						gapDisplay = "Closed Gap"
					} else {
						gapStatus = "open-gap"
						gapDisplay = "Open Gap"
					}
				}
			}
			if !wantStatus[gapStatus] {
				continue
			}

			if !addedPatients[patID] {
				addedPatients[patID] = true
				if pm, ok := patMaps[patID]; ok {
					extraEntries = append(extraEntries, map[string]any{
						"fullUrl":  "Patient/" + patID,
						"resource": pm,
					})
				}
			}

			initCnt, denomCnt, exclCnt, numCnt := 0, 0, 0, 0
			if inInitPop {
				initCnt = 1
			}
			if inDenom {
				denomCnt = 1
			}
			if inExcl {
				exclCnt = 1
			}
			if inNum {
				numCnt = 1
			}
			score := 0.0
			if denomCnt-exclCnt > 0 {
				score = float64(numCnt) / float64(denomCnt-exclCnt)
			}

			mrID := fmt.Sprintf("mr-gap-%s-%s", spec.id, patID)
			var evalRefObjs []map[string]any
			seenEval := make(map[string]bool)
			for _, ref := range evalRefs {
				if ref != "" && !seenEval[ref] {
					seenEval[ref] = true
					evalRefObjs = append(evalRefObjs, map[string]any{"reference": ref})
				}
			}

			mrRes := map[string]any{
				"resourceType": "MeasureReport",
				"id":           mrID,
				"status":       "complete",
				"type":         "individual",
				"measure":      spec.url,
				"subject":      map[string]any{"reference": "Patient/" + patID},
				"date":         nowStr,
				"period": map[string]any{
					"start": periodStartStr,
					"end":   periodEndStr,
				},
				"improvementNotation": map[string]any{
					"coding": []map[string]any{
						{
							"system": "http://terminology.hl7.org/CodeSystem/measure-improvement-notation",
							"code":   spec.improvementNotation,
						},
					},
				},
				"group": []map[string]any{
					{
						"id": "group-1",
						"population": []map[string]any{
							buildMeasurePopulation("initial-population", "Initial Population", initCnt, false),
							buildMeasurePopulation("denominator", "Denominator", denomCnt, false),
							buildMeasurePopulation("denominator-exclusion", "Denominator Exclusion", exclCnt, false),
							buildMeasurePopulation("numerator", "Numerator", numCnt, false),
						},
						"measureScore": map[string]any{"value": score},
					},
				},
			}
			if len(evalRefObjs) > 0 {
				mrRes["evaluatedResource"] = evalRefObjs
			}

			issueID := fmt.Sprintf("care-gap-%s-%s", spec.id, patID)
			detectedIssue := map[string]any{
				"resourceType": "DetectedIssue",
				"id":           issueID,
				"status":       "final",
				"code": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://hl7.org/fhir/us/davinci-deqm/CodeSystem/care-gap-status",
							"code":    gapStatus,
							"display": gapDisplay,
						},
					},
					"text": fmt.Sprintf("%s: %s", gapDisplay, spec.title),
				},
				"patient": map[string]any{"reference": "Patient/" + patID},
				"evidence": []map[string]any{
					{
						"detail": []map[string]any{
							{"reference": "MeasureReport/" + mrID},
						},
					},
				},
			}

			sections = append(sections, map[string]any{
				"title": spec.title,
				"focus": map[string]any{"reference": "MeasureReport/" + mrID},
				"entry": []map[string]any{
					{"reference": "DetectedIssue/" + issueID},
				},
			})
			extraEntries = append(extraEntries,
				map[string]any{"fullUrl": "MeasureReport/" + mrID, "resource": mrRes},
				map[string]any{"fullUrl": "DetectedIssue/" + issueID, "resource": detectedIssue},
			)
		}
	}

	compRes := map[string]any{
		"resourceType": "Composition",
		"id":           "care-gaps-composition",
		"status":       "final",
		"type": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    "96315-7",
					"display": "Gaps in care report",
				},
			},
		},
		"subject": compSubject,
		"date":    nowStr,
		"author": []map[string]any{
			{"display": "Flint Clinical Quality Engine (DEQM)"},
		},
		"title":   "Care Gaps Report",
		"section": sections,
	}

	bundleEntries := make([]map[string]any, 0, 1+len(extraEntries))
	bundleEntries = append(bundleEntries, map[string]any{
		"fullUrl":  "Composition/care-gaps-composition",
		"resource": compRes,
	})
	bundleEntries = append(bundleEntries, extraEntries...)

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "care-gaps-bundle",
		"type":         "document",
		"timestamp":    nowStr,
		"total":        len(bundleEntries),
		"entry":        bundleEntries,
	}

	if s.analyticalStore != nil && !store.IsNil(s.analyticalStore) {
		_, _ = s.analyticalStore.EvaluateCohortCounts(r.Context(), tenant, []string{"Patient", "Condition", "Observation", "Encounter", "MedicationRequest"})
		w.Header().Set("X-Flint-Analytical-Backend", s.analyticalStore.BackendName())
	}
	s.writeTerminologyResourceResponse(w, r, "Bundle", bundle)
}
