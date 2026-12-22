package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

type patientClinicalSnapshot struct {
	patientID    string
	patient      map[string]any
	conditions   []map[string]any
	encounters   []map[string]any
	observations []map[string]any
	allergies    []map[string]any
	coverages    []map[string]any
	procedures   []map[string]any
	medRequests  []map[string]any
}

func extractClinicalSubjectPatientID(res map[string]any) string {
	for _, key := range []string{"subject", "patient", "beneficiary"} {
		if refObj, ok := res[key].(map[string]any); ok {
			if ref, _ := refObj["reference"].(string); ref != "" {
				return cleanID(ref)
			}
		}
	}
	return ""
}

// loadCohortClinicalSnapshots loads Condition, Encounter, Observation, and Coverage resources for a cohort
// of patient IDs in batch SQL queries.
func (s *Server) loadCohortClinicalSnapshots(ctx context.Context, tenant string, patIDs []string) map[string]patientClinicalSnapshot {
	return s.loadCohortClinicalSnapshotsWithExtras(ctx, tenant, patIDs, nil, false, false)
}

func (s *Server) loadCohortClinicalSnapshotsWithExtras(
	ctx context.Context,
	tenant string,
	patIDs []string,
	patMaps map[string]map[string]any,
	loadProc, loadMedReq bool,
) map[string]patientClinicalSnapshot {
	out := make(map[string]patientClinicalSnapshot, len(patIDs))
	for _, pid := range patIDs {
		snap := patientClinicalSnapshot{patientID: pid}
		if patMaps != nil {
			snap.patient = patMaps[pid]
		}
		out[pid] = snap
	}
	if s.store == nil || len(patIDs) == 0 {
		return out
	}
	patRefs := make([]string, 0, len(patIDs))
	for _, pid := range patIDs {
		if pid != "" {
			patRefs = append(patRefs, "Patient/"+pid)
		}
	}
	if len(patRefs) == 0 {
		return out
	}
	refFilter := strings.Join(patRefs, ",")
	limit := max(200, len(patIDs)*50)

	loadBatch := func(resType string, assign func(snap *patientClinicalSnapshot, m map[string]any)) {
		sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID:   tenant,
			ResType:    resType,
			References: map[string]string{"patient": refFilter},
			Count:      limit,
		})
		if err != nil {
			return
		}
		for _, rec := range sr.Matches {
			m, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
			if err != nil {
				continue
			}
			pid := extractClinicalSubjectPatientID(m)
			if pid == "" && len(patIDs) == 1 {
				pid = patIDs[0]
			}
			if snap, ok := out[pid]; ok {
				assign(&snap, m)
				out[pid] = snap
			}
		}
	}

	loadBatch("Condition", func(snap *patientClinicalSnapshot, m map[string]any) {
		snap.conditions = append(snap.conditions, m)
	})
	loadBatch("Encounter", func(snap *patientClinicalSnapshot, m map[string]any) {
		snap.encounters = append(snap.encounters, m)
	})
	loadBatch("Observation", func(snap *patientClinicalSnapshot, m map[string]any) {
		snap.observations = append(snap.observations, m)
	})
	loadBatch("Coverage", func(snap *patientClinicalSnapshot, m map[string]any) {
		snap.coverages = append(snap.coverages, m)
	})
	if loadProc {
		loadBatch("Procedure", func(snap *patientClinicalSnapshot, m map[string]any) {
			snap.procedures = append(snap.procedures, m)
		})
	}
	if loadMedReq {
		loadBatch("MedicationRequest", func(snap *patientClinicalSnapshot, m map[string]any) {
			snap.medRequests = append(snap.medRequests, m)
		})
	}
	return out
}

func (s *Server) loadPatientClinicalSnapshot(ctx context.Context, tenant, patID string) patientClinicalSnapshot {
	if s.store == nil || patID == "" {
		return patientClinicalSnapshot{patientID: patID}
	}
	cohort := s.loadCohortClinicalSnapshots(ctx, tenant, []string{patID})
	snap := cohort[patID]
	if sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID:   tenant,
		ResType:    "AllergyIntolerance",
		References: map[string]string{"patient": "Patient/" + patID},
		Count:      200,
	}); err == nil {
		for _, rec := range sr.Matches {
			if m, err := s.protoToFHIRMapWithMeta("AllergyIntolerance", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); err == nil {
				snap.allergies = append(snap.allergies, m)
			}
		}
	}
	return snap
}

func evaluatePatientForMeasure(
	kind string,
	snap patientClinicalSnapshot,
	periodStart, periodEnd time.Time,
) (inInitPop, inDenom, inExcl, inNum bool, evaluatedRefs []string) {
	hasEncInPeriod := false
	for _, enc := range snap.encounters {
		if resourceInPeriod(enc, periodStart, periodEnd) {
			hasEncInPeriod = true
			if id, _ := enc["id"].(string); id != "" {
				evaluatedRefs = append(evaluatedRefs, "Encounter/"+id)
			}
		}
	}

	switch kind {
	case "cms165":
		hasHypertension := false
		for _, cond := range snap.conditions {
			if isHypertensionCondition(cond) {
				hasHypertension = true
				if id, _ := cond["id"].(string); id != "" {
					evaluatedRefs = append(evaluatedRefs, "Condition/"+id)
				}
			}
		}
		if !hasHypertension || !hasEncInPeriod {
			return false, false, false, false, evaluatedRefs
		}
		inInitPop = true
		inDenom = true

		sys, dia, obsID, hasBP := latestBloodPressureInPeriod(snap.observations, periodStart, periodEnd)
		if obsID != "" {
			evaluatedRefs = append(evaluatedRefs, "Observation/"+obsID)
		}
		if hasBP && sys > 0 && dia > 0 && sys < 140.0 && dia < 90.0 {
			inNum = true
		}
		return inInitPop, inDenom, false, inNum, evaluatedRefs

	case "cms122":
		hasDiabetes := false
		for _, cond := range snap.conditions {
			if isDiabetesCondition(cond) {
				hasDiabetes = true
				if id, _ := cond["id"].(string); id != "" {
					evaluatedRefs = append(evaluatedRefs, "Condition/"+id)
				}
			}
		}
		if !hasDiabetes || !hasEncInPeriod {
			return false, false, false, false, evaluatedRefs
		}
		inInitPop = true
		inDenom = true

		a1cVal, obsID, hasA1c := latestHbA1cInPeriod(snap.observations, periodStart, periodEnd)
		if obsID != "" {
			evaluatedRefs = append(evaluatedRefs, "Observation/"+obsID)
		}
		// CMS122 poor control numerator: missing HbA1c in period OR most recent HbA1c > 9.0%
		if !hasA1c || a1cVal > 9.0 {
			inNum = true
		}
		return inInitPop, inDenom, false, inNum, evaluatedRefs

	default:
		if !hasEncInPeriod {
			return false, false, false, false, evaluatedRefs
		}
		inInitPop = true
		inDenom = true
		for _, obs := range snap.observations {
			if resourceInPeriod(obs, periodStart, periodEnd) {
				inNum = true
				if id, _ := obs["id"].(string); id != "" {
					evaluatedRefs = append(evaluatedRefs, "Observation/"+id)
				}
				break
			}
		}
		return inInitPop, inDenom, false, inNum, evaluatedRefs
	}
}

func isHypertensionCondition(cond map[string]any) bool {
	for _, c := range extractCodingsFromResource(cond) {
		code := strings.ToLower(c.code)
		disp := strings.ToLower(c.display)
		if code == "59621000" || code == "38341003" || code == "i10" || strings.Contains(disp, "hypertension") {
			return true
		}
	}
	return false
}

func isDiabetesCondition(cond map[string]any) bool {
	for _, c := range extractCodingsFromResource(cond) {
		code := strings.ToLower(c.code)
		disp := strings.ToLower(c.display)
		if code == "44054006" || code == "73211009" || strings.HasPrefix(code, "e11") || strings.Contains(disp, "diabetes") {
			return true
		}
	}
	return false
}

type simpleCoding struct {
	system  string
	code    string
	display string
}

func extractCodingsFromResource(res map[string]any) []simpleCoding {
	var out []simpleCoding
	codeObj, _ := res["code"].(map[string]any)
	if codeObj == nil {
		return nil
	}
	if text, _ := codeObj["text"].(string); text != "" {
		out = append(out, simpleCoding{display: text})
	}
	if codings, ok := codeObj["coding"].([]any); ok {
		for _, rawC := range codings {
			cm, ok := rawC.(map[string]any)
			if !ok {
				continue
			}
			sys, _ := cm["system"].(string)
			code, _ := cm["code"].(string)
			disp, _ := cm["display"].(string)
			out = append(out, simpleCoding{system: sys, code: code, display: disp})
		}
	}
	return out
}

func latestBloodPressureInPeriod(observations []map[string]any, start, end time.Time) (systolic, diastolic float64, obsID string, found bool) {
	var bestTime time.Time
	for _, obs := range observations {
		if !resourceInPeriod(obs, start, end) {
			continue
		}
		var sys, dia float64
		// Check component array first (85354-9 / 96607-7 BP panel)
		if comps, ok := obs["component"].([]any); ok {
			for _, rawComp := range comps {
				cm, ok := rawComp.(map[string]any)
				if !ok {
					continue
				}
				val, okVal := extractValueQuantityFloat(cm)
				if !okVal {
					continue
				}
				for _, c := range extractCodingsFromResource(cm) {
					switch c.code {
					case "8480-6", "96608-5":
						sys = val
					case "8462-4", "96609-3":
						dia = val
					}
				}
			}
		}
		// Fallback to top-level Observation code
		if sys == 0 && dia == 0 {
			if val, okVal := extractValueQuantityFloat(obs); okVal {
				for _, c := range extractCodingsFromResource(obs) {
					switch c.code {
					case "8480-6", "96608-5":
						sys = val
						dia = 80.0
					case "8462-4", "96609-3":
						dia = val
						sys = 120.0
					}
				}
			}
		}
		if sys > 0 && dia > 0 {
			ts := extractResourceTimestamp(obs)
			if !found || ts.After(bestTime) || ts.Equal(bestTime) {
				found = true
				bestTime = ts
				systolic = sys
				diastolic = dia
				obsID, _ = obs["id"].(string)
			}
		}
	}
	return systolic, diastolic, obsID, found
}

func latestHbA1cInPeriod(observations []map[string]any, start, end time.Time) (value float64, obsID string, found bool) {
	var bestTime time.Time
	for _, obs := range observations {
		if !resourceInPeriod(obs, start, end) {
			continue
		}
		isA1c := false
		for _, c := range extractCodingsFromResource(obs) {
			code := strings.ToLower(c.code)
			disp := strings.ToLower(c.display)
			if code == "4548-4" || code == "17856-6" || strings.Contains(disp, "a1c") || strings.Contains(disp, "hemoglobin a1c") {
				isA1c = true
				break
			}
		}
		if !isA1c {
			continue
		}
		val, okVal := extractValueQuantityFloat(obs)
		if !okVal {
			continue
		}
		ts := extractResourceTimestamp(obs)
		if !found || ts.After(bestTime) || ts.Equal(bestTime) {
			found = true
			bestTime = ts
			value = val
			obsID, _ = obs["id"].(string)
		}
	}
	return value, obsID, found
}

func extractValueQuantityFloat(m map[string]any) (float64, bool) {
	vq, ok := m["valueQuantity"].(map[string]any)
	if !ok {
		return 0, false
	}
	switch v := vq["value"].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func resourceInPeriod(res map[string]any, start, end time.Time) bool {
	ts := extractResourceTimestamp(res)
	if ts.IsZero() {
		return true
	}
	return (ts.After(start) || ts.Equal(start)) && (ts.Before(end) || ts.Equal(end))
}

func extractResourceTimestamp(res map[string]any) time.Time {
	for _, key := range []string{"effectiveDateTime", "issued", "recordedDate", "onsetDateTime", "authoredOn", "date"} {
		if s, ok := res[key].(string); ok && s != "" {
			if t, err := parseFlexibleDate(s, false); err == nil {
				return t
			}
		}
	}
	if period, ok := res["period"].(map[string]any); ok {
		if s, ok := period["start"].(string); ok && s != "" {
			if t, err := parseFlexibleDate(s, false); err == nil {
				return t
			}
		}
	}
	if effPeriod, ok := res["effectivePeriod"].(map[string]any); ok {
		if s, ok := effPeriod["start"].(string); ok && s != "" {
			if t, err := parseFlexibleDate(s, false); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

func parseFlexibleDate(s string, endOfDay bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			if layout == "2006-01-02" && endOfDay {
				return t.Add(24*time.Hour - time.Nanosecond), nil
			}
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported date format %q", s)
}

func extractParamString(pm map[string]any) string {
	for _, key := range []string{"valueString", "valueUri", "valueCanonical", "valueCode", "valueDate", "valueDateTime", "valueId"} {
		if v, ok := pm[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if refObj, ok := pm["valueReference"].(map[string]any); ok {
		if ref, ok := refObj["reference"].(string); ok && strings.TrimSpace(ref) != "" {
			return strings.TrimSpace(ref)
		}
	}
	return ""
}
