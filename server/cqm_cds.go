package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// Built-in canonical Measure definitions supported out of the box by Measure/$evaluate-measure.
const (
	MeasureURLCMS165 = "http://hl7.org/fhir/us/cqfmeasures/Measure/CMS165"
	MeasureIDCMS165  = "cms165-bp-control"

	MeasureURLCMS122 = "http://hl7.org/fhir/us/cqfmeasures/Measure/CMS122"
	MeasureIDCMS122  = "cms122-diabetes-hba1c"
)

type measureSpec struct {
	id                  string
	url                 string
	title               string
	improvementNotation string // "increase" or "decrease"
	kind                string // "cms165", "cms122", "custom"
	groups              []measureGroupSpec
	supplementalData    []measureSupplementalDataSpec
}

func resolveMeasureSpec(ctx context.Context, s *Server, tenant, rawMeasure string) (*measureSpec, error) {
	rawTrimmed := strings.TrimSpace(rawMeasure)
	candID := strings.TrimPrefix(rawTrimmed, "Measure/")

	// Prefer an explicitly stored Measure resource in the tenant when present so custom
	// stratifiers, supplementalData, or FHIRPath population criteria override built-in defaults.
	if s.store != nil && candID != "" {
		if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "Measure", candID); err == nil {
			return measureSpecFromRecord(s, rec)
		}
		if sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "Measure",
			URIs:     map[string]string{"url": rawTrimmed},
			Count:    10,
		}); err == nil && len(sr.Matches) > 0 {
			if spec, err := measureSpecFromSearchResult(s, sr.Matches[0]); err == nil {
				return spec, nil
			}
		}
		if sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "Measure",
			Tokens:   map[string]string{"identifier": rawTrimmed},
			Count:    10,
		}); err == nil && len(sr.Matches) > 0 {
			if spec, err := measureSpecFromSearchResult(s, sr.Matches[0]); err == nil {
				return spec, nil
			}
		}
	}

	norm := strings.ToLower(rawTrimmed)
	norm = strings.TrimPrefix(norm, "measure/")
	switch norm {
	case "cms165", "cms165v12", "cms165-bp-control", "controlling-high-blood-pressure",
		strings.ToLower(MeasureURLCMS165):
		return &measureSpec{
			id:                  MeasureIDCMS165,
			url:                 MeasureURLCMS165,
			title:               "CMS165v12: Controlling High Blood Pressure",
			improvementNotation: "increase",
			kind:                "cms165",
			groups: []measureGroupSpec{
				{
					id:          "group-1",
					stratifiers: defaultBuiltInStratifiers(),
				},
			},
			supplementalData: defaultBuiltInSupplementalData(),
		}, nil
	case "cms122", "cms122v12", "cms122-diabetes-hba1c", "diabetes-hba1c-poor-control",
		strings.ToLower(MeasureURLCMS122):
		return &measureSpec{
			id:                  MeasureIDCMS122,
			url:                 MeasureURLCMS122,
			title:               "CMS122v12: Diabetes: Hemoglobin A1c (HbA1c) Poor Control (> 9%)",
			improvementNotation: "decrease",
			kind:                "cms122",
			groups: []measureGroupSpec{
				{
					id:          "group-1",
					stratifiers: defaultBuiltInStratifiers(),
				},
			},
			supplementalData: defaultBuiltInSupplementalData(),
		}, nil
	}

	if s.store == nil {
		return nil, store.ErrNotFound
	}

	// Fallback scan for legacy/differently-cased Measure resources
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Measure",
		Count:    100,
	})
	if err == nil {
		for _, rec := range sr.Matches {
			spec, err := measureSpecFromSearchResult(s, rec)
			if err != nil {
				continue
			}
			if strings.EqualFold(spec.url, rawMeasure) || strings.EqualFold(spec.id, candID) {
				return spec, nil
			}
		}
	}

	return nil, store.ErrNotFound
}

func measureSpecFromRecord(s *Server, rec *store.ResourceRecord) (*measureSpec, error) {
	return measureSpecFromProto(s, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
}

func measureSpecFromSearchResult(s *Server, rec store.SearchResult) (*measureSpec, error) {
	return measureSpecFromProto(s, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
}

func measureSpecFromProto(s *Server, resID string, protoBytes []byte, version int, lastUpdated time.Time) (*measureSpec, error) {
	m, err := s.protoToFHIRMapWithMeta("Measure", protoBytes, version, lastUpdated)
	if err != nil {
		return nil, err
	}
	urlStr, _ := m["url"].(string)
	if urlStr == "" {
		urlStr = "Measure/" + resID
	}
	titleStr, _ := m["title"].(string)
	if titleStr == "" {
		titleStr, _ = m["name"].(string)
	}
	kind := "custom"
	combined := strings.ToLower(resID + " " + urlStr + " " + titleStr)
	if strings.Contains(combined, "cms165") || strings.Contains(combined, "blood pressure") {
		kind = "cms165"
	} else if strings.Contains(combined, "cms122") || strings.Contains(combined, "hba1c") {
		kind = "cms122"
	}
	notation := "increase"
	if kind == "cms122" {
		notation = "decrease"
	}
	spec := &measureSpec{
		id:                  resID,
		url:                 urlStr,
		title:               titleStr,
		improvementNotation: notation,
		kind:                kind,
	}
	parseMeasureDetailsFromMap(m, spec)
	if len(spec.groups) == 0 {
		gs := measureGroupSpec{id: "group-1"}
		if kind == "cms165" || kind == "cms122" {
			gs.stratifiers = defaultBuiltInStratifiers()
		}
		spec.groups = []measureGroupSpec{gs}
	}
	if len(spec.supplementalData) == 0 && (kind == "cms165" || kind == "cms122") {
		spec.supplementalData = defaultBuiltInSupplementalData()
	}
	return spec, nil
}

// handleEvaluateMeasure implements GET/POST /fhir/r4/{tenant}/Measure/$evaluate-measure
// and GET/POST /fhir/r4/{tenant}/Measure/{id}/$evaluate-measure per HL7 FHIR R4 and Da Vinci DEQM.
func (s *Server) handleEvaluateMeasure(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	measureRef := strings.TrimSpace(r.PathValue("id"))
	if s.store == nil {
		s.writeNegotiatedOutcome(w, r, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	q := r.URL.Query()
	if measureRef == "" {
		measureRef = strings.TrimSpace(q.Get("measure"))
	}
	periodStartStr := strings.TrimSpace(q.Get("periodStart"))
	periodEndStr := strings.TrimSpace(q.Get("periodEnd"))
	subjectRef := strings.TrimSpace(q.Get("subject"))
	if subjectRef == "" {
		subjectRef = strings.TrimSpace(q.Get("patient"))
	}
	reportType := strings.TrimSpace(q.Get("reportType"))

	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err == nil && len(strings.TrimSpace(string(body))) > 0 {
			payload, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "invalid", "invalid body for Measure/$evaluate-measure")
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
						case "measure":
							if measureRef == "" {
								measureRef = val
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
						case "reportType":
							if reportType == "" {
								reportType = val
							}
						}
					}
				}
			}
		}
	}

	if measureRef == "" {
		s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "required", "Measure/$evaluate-measure requires a measure ID in the path or a 'measure' parameter")
		return
	}

	if periodStartStr == "" {
		periodStartStr = "2000-01-01"
	}
	if periodEndStr == "" {
		periodEndStr = "2099-12-31"
	}
	periodStart, err := parseFlexibleDate(periodStartStr, false)
	if err != nil {
		s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid periodStart %q: %v", periodStartStr, err))
		return
	}
	periodEnd, err := parseFlexibleDate(periodEndStr, true)
	if err != nil {
		s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid periodEnd %q: %v", periodEndStr, err))
		return
	}
	if periodEnd.Before(periodStart) {
		s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "invalid", "periodEnd must not be before periodStart")
		return
	}

	// Enforce patient compartment restriction if caller is patient-scoped
	var targetPatientID string
	var targetGroupID string
	if strings.HasPrefix(strings.ToLower(subjectRef), "group/") {
		targetGroupID = cleanID(subjectRef)
	} else if subjectRef != "" {
		targetPatientID = cleanID(subjectRef)
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		allowedPat := cleanID(secCtx.GetPatientId())
		if allowedPat == "" {
			s.writeNegotiatedOutcome(w, r, http.StatusForbidden, "forbidden", "patient-scoped token is missing patient_id")
			return
		}
		if targetGroupID != "" {
			s.writeNegotiatedOutcome(w, r, http.StatusForbidden, "forbidden", "patient-scoped token cannot evaluate multi-patient Group measures")
			return
		}
		if targetPatientID != "" && targetPatientID != allowedPat {
			s.writeNegotiatedOutcome(w, r, http.StatusForbidden, "forbidden", "patient-scoped token cannot evaluate measures for another patient")
			return
		}
		targetPatientID = allowedPat
	}

	normReportType := strings.ToLower(strings.TrimSpace(reportType))
	var effectiveType string
	switch normReportType {
	case "":
		if targetPatientID != "" {
			effectiveType = "individual"
		} else {
			effectiveType = "summary"
		}
	case "individual", "subject":
		if targetPatientID == "" {
			s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "required", "Measure/$evaluate-measure reportType 'individual' requires a 'subject' Patient parameter")
			return
		}
		effectiveType = "individual"
	case "subject-list":
		effectiveType = "subject-list"
	case "summary", "population":
		effectiveType = "summary"
	default:
		s.writeNegotiatedOutcome(w, r, http.StatusBadRequest, "code-invalid",
			fmt.Sprintf("invalid reportType %q: expected 'individual', 'subject-list', or 'summary'", reportType))
		return
	}

	spec, err := resolveMeasureSpec(r.Context(), s, tenant, measureRef)
	if errors.Is(err, store.ErrNotFound) || spec == nil {
		s.writeNegotiatedOutcome(w, r, http.StatusNotFound, "not-found", fmt.Sprintf("Measure %q not found", measureRef))
		return
	}
	if err != nil {
		s.writeNegotiatedOutcome(w, r, http.StatusInternalServerError, "exception", "failed to resolve Measure")
		return
	}

	var allowedGroupMembers map[string]bool
	if targetGroupID != "" {
		grpRec, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Group", targetGroupID)
		if errors.Is(gErr, store.ErrNotFound) || errors.Is(gErr, store.ErrResourceDeleted) || grpRec == nil {
			s.writeNegotiatedOutcome(w, r, http.StatusNotFound, "not-found", fmt.Sprintf("Group/%s not found", targetGroupID))
			return
		}
		if gErr != nil {
			s.writeNegotiatedOutcome(w, r, http.StatusInternalServerError, "exception", "failed to read Group for Measure/$evaluate-measure")
			return
		}
		allowedGroupMembers = make(map[string]bool)
		if grpMap, mErr := s.protoToFHIRMapWithMeta("Group", grpRec.ResourceProto, grpRec.ResVersion, grpRec.LastUpdated); mErr == nil {
			if members, ok := grpMap["member"].([]any); ok {
				for _, rawM := range members {
					if mm, ok := rawM.(map[string]any); ok {
						if inactive, _ := mm["inactive"].(bool); inactive {
							continue
						}
						if ent, ok := mm["entity"].(map[string]any); ok {
							if ref, _ := ent["reference"].(string); ref != "" {
								allowedGroupMembers[cleanID(ref)] = true
							}
						}
					}
				}
			}
		}
	}

	// Fetch candidate Patient(s)
	patSearch := store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Count:    500,
	}
	if targetPatientID != "" {
		patSearch.ID = targetPatientID
	}
	patResults, err := s.store.Search(r.Context(), patSearch)
	if err != nil {
		s.writeNegotiatedOutcome(w, r, http.StatusInternalServerError, "exception", "failed to query patients for Measure/$evaluate-measure")
		return
	}
	if targetPatientID != "" && len(patResults.Matches) == 0 {
		s.writeNegotiatedOutcome(w, r, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", targetPatientID))
		return
	}

	patIDs := make([]string, 0, len(patResults.Matches))
	patMaps := make(map[string]map[string]any, len(patResults.Matches))
	for _, patRec := range patResults.Matches {
		if allowedGroupMembers != nil && !allowedGroupMembers[patRec.ResID] {
			continue
		}
		patIDs = append(patIDs, patRec.ResID)
		if pm, pErr := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated); pErr == nil {
			patMaps[patRec.ResID] = pm
		}
	}

	needProc, needMedReq := measureNeedsExtraResources(spec)
	cohortSnaps := s.loadCohortClinicalSnapshotsWithExtras(r.Context(), tenant, patIDs, patMaps, needProc, needMedReq)

	var (
		reportGroups  []map[string]any
		containedRes  []map[string]any
		evaluatedRefs []map[string]any
		firstOutcomes []evaluatedSubjectOutcome
	)
	seenEvalRefs := make(map[string]bool)
	addEvalRef := func(ref string) {
		if ref != "" && !seenEvalRefs[ref] {
			seenEvalRefs[ref] = true
			evaluatedRefs = append(evaluatedRefs, map[string]any{"reference": ref})
		}
	}

	groupsToEval := spec.groups
	if len(groupsToEval) == 0 {
		groupsToEval = []measureGroupSpec{{id: "group-1"}}
	}

	for gIdx, gSpec := range groupsToEval {
		var acc popAccumulator
		outcomes := make([]evaluatedSubjectOutcome, 0, len(patIDs))
		for _, patID := range patIDs {
			o := evaluateSubjectAgainstGroup(spec, gSpec, cohortSnaps[patID], periodStart, periodEnd)
			acc.add(o)
			outcomes = append(outcomes, o)
			if targetPatientID != "" {
				for _, ref := range o.evalRefs {
					addEvalRef(ref)
				}
			}
		}
		if gIdx == 0 {
			firstOutcomes = outcomes
		}

		groupPrefix := ""
		if gIdx > 0 {
			groupPrefix = sanitizeFHIRID(gSpec.id)
		}
		pops, groupLists := buildPopulationsSliceAndLists(
			acc,
			gSpec.hasDenomException,
			gSpec.hasNumExclusion,
			effectiveType == "subject-list",
			groupPrefix,
		)
		containedRes = append(containedRes, groupLists...)

		groupObj := map[string]any{
			"id":         gSpec.id,
			"population": pops,
			"measureScore": map[string]any{
				"value": acc.proportionScore(),
			},
		}
		if gSpec.code != nil {
			groupObj["code"] = gSpec.code
		}

		if len(gSpec.stratifiers) > 0 {
			stratReports := make([]map[string]any, 0, len(gSpec.stratifiers))
			for _, stratSpec := range gSpec.stratifiers {
				stratMap, stratLists := evaluateStratifierReport(
					stratSpec,
					outcomes,
					gSpec.hasDenomException,
					gSpec.hasNumExclusion,
					effectiveType == "subject-list",
					groupPrefix,
				)
				stratReports = append(stratReports, stratMap)
				containedRes = append(containedRes, stratLists...)
			}
			groupObj["stratifier"] = stratReports
		}

		reportGroups = append(reportGroups, groupObj)
	}

	if len(spec.supplementalData) > 0 && len(firstOutcomes) > 0 {
		sdeObs, sdeRefs := evaluateSupplementalDataObservations(spec, spec.supplementalData, firstOutcomes, effectiveType, targetPatientID)
		containedRes = append(containedRes, sdeObs...)
		evaluatedRefs = append(evaluatedRefs, sdeRefs...)
	}

	report := map[string]any{
		"resourceType": "MeasureReport",
		"id":           "mr-" + spec.id,
		"status":       "complete",
		"type":         effectiveType,
		"measure":      spec.url,
		"date":         time.Now().UTC().Format(time.RFC3339),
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
		"group": reportGroups,
	}
	if len(containedRes) > 0 {
		report["contained"] = containedRes
	}
	if targetPatientID != "" {
		report["subject"] = map[string]any{
			"reference": "Patient/" + targetPatientID,
		}
	} else if targetGroupID != "" {
		report["subject"] = map[string]any{
			"reference": "Group/" + targetGroupID,
		}
	}
	if len(evaluatedRefs) > 0 {
		report["evaluatedResource"] = evaluatedRefs
	}

	if s.analyticalStore != nil && !store.IsNil(s.analyticalStore) {
		_, _ = s.analyticalStore.EvaluateCohortCounts(r.Context(), tenant, []string{"Patient", "Condition", "Observation", "Encounter", "MedicationRequest"})
		w.Header().Set("X-Flint-Analytical-Backend", s.analyticalStore.BackendName())
	}
	s.writeOperationResponse(w, r, http.StatusOK, "MeasureReport", report)
}

func buildMeasurePopulation(code, display string, count int, withSubjectList bool) map[string]any {
	pop := map[string]any{
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/measure-population",
					"code":    code,
					"display": display,
				},
			},
		},
		"count": count,
	}
	if withSubjectList {
		pop["subjectResults"] = map[string]any{
			"reference": "#" + code + "-list",
		}
	}
	return pop
}
