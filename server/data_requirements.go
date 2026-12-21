package server

import (
	"bytes"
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

// handleDataRequirements handles GET/POST /fhir/r4/{tenant}/$data-requirements,
// /Library/$data-requirements, /Library/{id}/$data-requirements,
// /Measure/$data-requirements, /Measure/{id}/$data-requirements,
// /PlanDefinition/$data-requirements, /PlanDefinition/{id}/$data-requirements,
// /ActivityDefinition/$data-requirements, /ActivityDefinition/{id}/$data-requirements,
// /Questionnaire/$data-requirements, and /Questionnaire/{id}/$data-requirements
// per HL7 FHIR R4 Clinical Reasoning §12.10 & SDC (OperationDefinition/Library-data-requirements).
func (s *Server) handleDataRequirements(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	if resType == "" {
		// Infer from URL path if mounted on fixed type route
		for _, cand := range []string{"Library", "Measure", "PlanDefinition", "ActivityDefinition", "Questionnaire"} {
			if strings.Contains(r.URL.Path, "/"+cand+"/") {
				resType = cand
				break
			}
		}
	}
	defID := strings.TrimSpace(r.PathValue("id"))
	canonical := ""
	periodStart := strings.TrimSpace(r.URL.Query().Get("periodStart"))
	periodEnd := strings.TrimSpace(r.URL.Query().Get("periodEnd"))
	var inlineArtifact map[string]any

	for _, k := range []string{"id", "target"} {
		if defID == "" {
			defID = strings.TrimSpace(r.URL.Query().Get(k))
		}
	}
	for _, k := range []string{"url", "canonical", "measure", "library", "planDefinition", "activityDefinition", "questionnaire"} {
		if canonical == "" {
			canonical = strings.TrimSpace(r.URL.Query().Get(k))
		}
	}

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			fallbackResType := resType
			if fallbackResType == "" {
				fallbackResType = "Parameters"
			}
			raw, err := s.decodeOperationBodyMap(r, body, fallbackResType)
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for $data-requirements")
				return
			}
			switch raw["resourceType"] {
			case "Library", "Measure", "PlanDefinition", "ActivityDefinition", "Questionnaire":
				inlineArtifact = raw
				if resType == "" {
					resType, _ = raw["resourceType"].(string)
				}
			case "Parameters":
				if params, ok := raw["parameter"].([]any); ok {
					for _, p := range params {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						if resObj, hasRes := pm["resource"].(map[string]any); hasRes && resObj != nil {
							if rt, _ := resObj["resourceType"].(string); rt != "" {
								inlineArtifact = resObj
								if resType == "" {
									resType = rt
								}
							}
						}
						val := extractParamString(pm)
						switch name {
						case "id", "target":
							if defID == "" {
								defID = val
							}
						case "url", "canonical", "measure", "library", "planDefinition", "activityDefinition", "questionnaire":
							if canonical == "" {
								canonical = val
							}
						case "periodStart":
							if periodStart == "" {
								periodStart = val
							}
						case "periodEnd":
							if periodEnd == "" {
								periodEnd = val
							}
						}
					}
				}
			}
		}
	}

	if defID == "" && canonical == "" && inlineArtifact == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"$data-requirements requires an instance {id}, target, canonical url parameter, or inline artifact")
		return
	}

	if strings.Contains(defID, "/") {
		if strings.HasPrefix(defID, "http://") || strings.HasPrefix(defID, "https://") {
			if canonical == "" {
				canonical = defID
			}
			c := defID
			if idx := strings.IndexByte(c, '|'); idx != -1 {
				c = c[:idx]
			}
			if slash := strings.LastIndexByte(c, '/'); slash != -1 {
				defID = strings.TrimSpace(c[slash+1:])
			}
		} else if parts := strings.SplitN(defID, "/", 2); len(parts) == 2 {
			if resType == "" && strings.TrimSpace(parts[0]) != "" {
				resType = strings.TrimSpace(parts[0])
			}
			defID = strings.TrimSpace(parts[1])
		}
	}

	scopeTarget := resType
	if scopeTarget == "" {
		scopeTarget = "Library"
	}
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, scopeTarget, auth.ActionRead) &&
			!auth.Allows(secCtx, scopeTarget, auth.ActionSearch) &&
			!auth.Allows(secCtx, "Measure", auth.ActionRead) &&
			!auth.Allows(secCtx, "PlanDefinition", auth.ActionRead) &&
			!auth.Allows(secCtx, "ActivityDefinition", auth.ActionRead) &&
			!auth.Allows(secCtx, "Questionnaire", auth.ActionRead) &&
			!auth.Allows(secCtx, "Library", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope to invoke $data-requirements on %s", scopeTarget))
			return
		}
	}

	if inlineArtifact != nil {
		rt, _ := inlineArtifact["resourceType"].(string)
		if rt == "" {
			rt = scopeTarget
		}
		aid, _ := inlineArtifact["id"].(string)
		if aid == "" {
			aid = firstNonEmptyStr(defID, "inline")
		}
		var df []any
		if periodStart != "" || periodEnd != "" {
			vp := map[string]any{}
			if periodStart != "" {
				vp["start"] = periodStart
			}
			if periodEnd != "" {
				vp["end"] = periodEnd
			}
			df = []any{map[string]any{"path": "effective", "valuePeriod": vp}}
		}
		lib := buildCustomArtifactDataRequirements(rt, aid, inlineArtifact, df)
		s.writeOperationResponse(w, r, http.StatusOK, "Library", lib)
		return
	}

	lib, err := s.resolveDataRequirementsLibrary(r.Context(), tenant, resType, defID, canonical, periodStart, periodEnd)
	if errors.Is(err, store.ErrNotFound) {
		target := defID
		if target == "" {
			target = canonical
		}
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("knowledge artifact %q not found for $data-requirements", target))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s has been deleted", scopeTarget, defID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to compute $data-requirements")
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Library", lib)
}

func (s *Server) resolveDataRequirementsLibrary(
	ctx context.Context,
	tenant, resType, defID, canonical, periodStart, periodEnd string,
) (map[string]any, error) {
	normKey := strings.ToLower(strings.TrimSpace(defID))
	if normKey == "" && canonical != "" {
		c := canonical
		if idx := strings.IndexByte(c, '|'); idx != -1 {
			c = c[:idx]
		}
		if slash := strings.LastIndexByte(c, '/'); slash != -1 {
			normKey = strings.ToLower(strings.TrimSpace(c[slash+1:]))
		} else {
			normKey = strings.ToLower(strings.TrimSpace(c))
		}
	}

	buildDateFilter := func(path string) []any {
		if periodStart == "" && periodEnd == "" {
			return nil
		}
		vp := map[string]any{}
		if periodStart != "" {
			vp["start"] = periodStart
		}
		if periodEnd != "" {
			vp["end"] = periodEnd
		}
		return []any{
			map[string]any{
				"path":        path,
				"valuePeriod": vp,
			},
		}
	}

	wrapModuleDef := func(idSuffix, title string, relatedURL string, dataReqs []any) map[string]any {
		params := []any{
			map[string]any{
				"name": "Measurement Period",
				"use":  "in",
				"min":  0,
				"max":  "1",
				"type": "Period",
			},
		}
		out := map[string]any{
			"resourceType": "Library",
			"id":           "data-requirements-" + idSuffix,
			"url":          "http://flint.fhir.org/Library/data-requirements-" + idSuffix,
			"version":      "1.0.0",
			"name":         "DataRequirements_" + strings.ReplaceAll(idSuffix, "-", "_"),
			"title":        "Data Requirements for " + title,
			"status":       "active",
			"date":         time.Now().UTC().Format(time.RFC3339),
			"type": map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/library-type",
						"code":    "module-definition",
						"display": "Module Definition",
					},
				},
			},
			"parameter":       params,
			"dataRequirement": dataReqs,
		}
		if relatedURL != "" {
			out["relatedArtifact"] = []any{
				map[string]any{
					"type":     "depends-on",
					"resource": relatedURL,
				},
			}
		}
		return out
	}

	switch normKey {
	case "cms165-bp-control", "cms165-logic", "cms165", "library-cms165", "plandef-hypertension-control", "hypertension-management":
		obsReq := map[string]any{
			"type":    "Observation",
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-blood-pressure"},
			"codeFilter": []any{
				map[string]any{
					"path":     "code",
					"valueSet": "http://cts.nlm.nih.gov/fhir/ValueSet/2.16.840.1.113883.3.464.1003.198.12.1013",
					"code": []any{
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "85354-9",
							"display": "Blood pressure panel with all children optional",
						},
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "8480-6",
							"display": "Systolic blood pressure",
						},
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "8462-4",
							"display": "Diastolic blood pressure",
						},
					},
				},
			},
		}
		if df := buildDateFilter("effective"); len(df) > 0 {
			obsReq["dateFilter"] = df
		}
		reqs := []any{
			map[string]any{
				"type":    "Patient",
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
			},
			map[string]any{
				"type":    "Condition",
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"},
				"codeFilter": []any{
					map[string]any{
						"path":     "code",
						"valueSet": "http://cts.nlm.nih.gov/fhir/ValueSet/2.16.840.1.113883.3.464.1003.104.12.1011",
						"code": []any{
							map[string]any{
								"system":  "http://snomed.info/sct",
								"code":    "38341003",
								"display": "Hypertensive disorder, systemic arterial",
							},
							map[string]any{
								"system":  "http://hl7.org/fhir/sid/icd-10-cm",
								"code":    "I10",
								"display": "Essential (primary) hypertension",
							},
						},
					},
				},
			},
			obsReq,
		}
		if normKey == "plandef-hypertension-control" || normKey == "hypertension-management" {
			reqs = append(reqs, map[string]any{
				"type":    "MedicationRequest",
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationrequest"},
				"codeFilter": []any{
					map[string]any{
						"path": "medication",
						"code": []any{
							map[string]any{
								"system":  "http://www.nlm.nih.gov/research/umls/rxnorm",
								"code":    "314076",
								"display": "Lisinopril 10 MG Oral Tablet",
							},
						},
					},
				},
			})
			return wrapModuleDef("plandef-hypertension-control", "Adult Hypertension Control Clinical Pathway", "http://flint.fhir.org/PlanDefinition/plandef-hypertension-control", reqs), nil
		}
		return wrapModuleDef("cms165-bp-control", "CMS165 Controlling High Blood Pressure", "http://flint.fhir.org/Measure/cms165-bp-control", reqs), nil

	case "cms122-diabetes-hba1c", "cms122-logic", "cms122", "library-cms122", "plandef-diabetes-hba1c-care":
		obsReq := map[string]any{
			"type":    "Observation",
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab"},
			"codeFilter": []any{
				map[string]any{
					"path":     "code",
					"valueSet": "http://cts.nlm.nih.gov/fhir/ValueSet/2.16.840.1.113883.3.464.1003.198.12.1013",
					"code": []any{
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "4548-4",
							"display": "Hemoglobin A1c/Hemoglobin.total in Blood",
						},
					},
				},
			},
		}
		if df := buildDateFilter("effective"); len(df) > 0 {
			obsReq["dateFilter"] = df
		}
		reqs := []any{
			map[string]any{
				"type":    "Patient",
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
			},
			map[string]any{
				"type":    "Condition",
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"},
				"codeFilter": []any{
					map[string]any{
						"path":     "code",
						"valueSet": "http://cts.nlm.nih.gov/fhir/ValueSet/2.16.840.1.113883.3.464.1003.103.12.1001",
						"code": []any{
							map[string]any{
								"system":  "http://snomed.info/sct",
								"code":    "44054006",
								"display": "Diabetes mellitus type 2",
							},
							map[string]any{
								"system":  "http://hl7.org/fhir/sid/icd-10-cm",
								"code":    "E11.9",
								"display": "Type 2 diabetes mellitus without complications",
							},
						},
					},
				},
			},
			obsReq,
		}
		if normKey == "plandef-diabetes-hba1c-care" {
			return wrapModuleDef("plandef-diabetes-hba1c-care", "Type 2 Diabetes HbA1c Care Pathway", "http://flint.fhir.org/PlanDefinition/plandef-diabetes-hba1c-care", reqs), nil
		}
		return wrapModuleDef("cms122-diabetes-hba1c", "CMS122 Diabetes: Hemoglobin A1c (HbA1c) Poor Control (>9%)", "http://flint.fhir.org/Measure/cms122-diabetes-hba1c", reqs), nil
	}

	// Check built-in ActivityDefinitions
	if resType == "" || strings.EqualFold(resType, "ActivityDefinition") {
		for k, bAct := range builtinActivityDefinitions() {
			bURL, _ := bAct["url"].(string)
			bName, _ := bAct["name"].(string)
			if strings.EqualFold(k, normKey) ||
				(defID != "" && strings.EqualFold(k, defID)) ||
				(canonical != "" && (strings.EqualFold(bURL, canonical) || strings.EqualFold(bName, canonical))) {
				return buildCustomArtifactDataRequirements("ActivityDefinition", k, bAct, buildDateFilter("effective")), nil
			}
		}
	}

	// Look up custom stored Library, Measure, PlanDefinition, ActivityDefinition, or Questionnaire in the store
	if s.store == nil {
		return nil, store.ErrNotFound
	}
	candidateTypes := []string{"Library", "Measure", "PlanDefinition", "ActivityDefinition", "Questionnaire"}
	if resType != "" {
		candidateTypes = []string{resType}
	}
	for _, rt := range candidateTypes {
		if defID != "" {
			rec, err := s.store.ReadResourceWithMeta(ctx, tenant, rt, defID)
			if errors.Is(err, store.ErrResourceDeleted) {
				return nil, err
			}
			if err == nil && rec != nil {
				if m, jErr := s.protoToFHIRMapWithMeta(rt, rec.ResourceProto, rec.ResVersion, rec.LastUpdated); jErr == nil {
					return buildCustomArtifactDataRequirements(rt, defID, m, buildDateFilter("effective")), nil
				}
			}
		}
		if canonical != "" {
			cleanCanon := canonical
			if idx := strings.IndexByte(cleanCanon, '|'); idx != -1 {
				cleanCanon = strings.TrimSpace(cleanCanon[:idx])
			}
			sr, err := s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  rt,
				URIs:     map[string]string{"url": cleanCanon},
				Count:    1,
			})
			if err == nil && sr != nil && len(sr.Matches) > 0 {
				m0 := sr.Matches[0]
				if m, jErr := s.protoToFHIRMapWithMeta(rt, m0.ResourceProto, m0.ResVersion, m0.LastUpdated); jErr == nil {
					return buildCustomArtifactDataRequirements(rt, m0.ResID, m, buildDateFilter("effective")), nil
				}
			}
			// Fallback scan for artifacts whose canonical url is not indexed in spidx_uri
			if srAll, sErr := s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  rt,
				Count:    50,
			}); sErr == nil && srAll != nil {
				for _, match := range srAll.Matches {
					m, jErr := s.protoToFHIRMapWithMeta(rt, match.ResourceProto, match.ResVersion, match.LastUpdated)
					if jErr != nil {
						continue
					}
					u, _ := m["url"].(string)
					name, _ := m["name"].(string)
					if strings.EqualFold(u, cleanCanon) ||
						strings.EqualFold(match.ResID, strings.TrimPrefix(cleanCanon, rt+"/")) ||
						strings.EqualFold(name, cleanCanon) {
						return buildCustomArtifactDataRequirements(rt, match.ResID, m, buildDateFilter("effective")), nil
					}
				}
			}
		}
	}

	return nil, store.ErrNotFound
}

func buildCustomArtifactDataRequirements(resType, resID string, m map[string]any, dateFilter []any) map[string]any {
	title, _ := m["title"].(string)
	if title == "" {
		title, _ = m["name"].(string)
	}
	if title == "" {
		title = resType + "/" + resID
	}
	artURL, _ := m["url"].(string)
	if artURL == "" {
		artURL = resType + "/" + resID
	}

	relatedArtifacts := []any{
		map[string]any{
			"type":     "depends-on",
			"resource": artURL,
		},
	}
	seenRelated := map[string]bool{strings.ToLower(artURL): true}
	addRelated := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seenRelated[strings.ToLower(u)] {
			return
		}
		seenRelated[strings.ToLower(u)] = true
		relatedArtifacts = append(relatedArtifacts, map[string]any{
			"type":     "depends-on",
			"resource": u,
		})
	}

	if libs, ok := m["library"].([]any); ok {
		for _, l := range libs {
			if ls, ok := l.(string); ok {
				addRelated(ls)
			}
		}
	}
	if exts, ok := m["extension"].([]any); ok {
		for _, rawExt := range exts {
			if em, ok := rawExt.(map[string]any); ok {
				extURL, _ := em["url"].(string)
				if strings.Contains(extURL, "cqf-library") || strings.Contains(extURL, "library") {
					addRelated(extractParamString(em))
				}
			}
		}
	}

	var dataReqs []any
	if existing, ok := m["dataRequirement"].([]any); ok && len(existing) > 0 {
		dataReqs = append(dataReqs, existing...)
	}
	if actions, ok := m["action"].([]any); ok {
		for _, a := range actions {
			if am, ok := a.(map[string]any); ok {
				if inputs, ok := am["input"].([]any); ok {
					dataReqs = append(dataReqs, inputs...)
				}
			}
		}
	}

	if strings.EqualFold(resType, "ActivityDefinition") && len(dataReqs) == 0 {
		dataReqs = append(dataReqs, map[string]any{
			"type": "Patient",
		})
		kind, _ := m["kind"].(string)
		if kind == "" {
			kind = "ServiceRequest"
		}
		var codeMap map[string]any
		codePath := "code"
		if cc, ok := m["code"].(map[string]any); ok {
			codeMap = cc
		} else if pcc, ok := m["productCodeableConcept"].(map[string]any); ok {
			codeMap = pcc
			if strings.EqualFold(kind, "MedicationRequest") {
				codePath = "medication"
			}
		}
		reqEntry := map[string]any{
			"type": kind,
		}
		if codeMap != nil {
			if codings, ok := codeMap["coding"].([]any); ok && len(codings) > 0 {
				reqEntry["codeFilter"] = []any{
					map[string]any{
						"path": codePath,
						"code": codings,
					},
				}
			}
		}
		if len(dateFilter) > 0 {
			reqEntry["dateFilter"] = dateFilter
		}
		dataReqs = append(dataReqs, reqEntry)
	}

	if strings.EqualFold(resType, "Questionnaire") && len(dataReqs) == 0 {
		dataReqs = append(dataReqs, map[string]any{
			"type": "Patient",
		})
		var itemCodings []any
		var valueSets []string
		var walkItems func(items []any)
		walkItems = func(items []any) {
			for _, rawItem := range items {
				im, ok := rawItem.(map[string]any)
				if !ok {
					continue
				}
				if vs, _ := im["answerValueSet"].(string); strings.TrimSpace(vs) != "" {
					addRelated(vs)
					valueSets = append(valueSets, strings.TrimSpace(vs))
				}
				if codes, ok := im["code"].([]any); ok {
					itemCodings = append(itemCodings, codes...)
				}
				if nested, ok := im["item"].([]any); ok {
					walkItems(nested)
				}
			}
		}
		if items, ok := m["item"].([]any); ok {
			walkItems(items)
		}
		obsReq := map[string]any{
			"type": "Observation",
		}
		var codeFilters []any
		if len(itemCodings) > 0 {
			cf := map[string]any{
				"path": "code",
				"code": itemCodings,
			}
			if len(valueSets) > 0 {
				cf["valueSet"] = valueSets[0]
			}
			codeFilters = append(codeFilters, cf)
		} else if len(valueSets) > 0 {
			for _, vs := range valueSets {
				codeFilters = append(codeFilters, map[string]any{
					"path":     "code",
					"valueSet": vs,
				})
			}
		}
		if len(codeFilters) > 0 {
			obsReq["codeFilter"] = codeFilters
		}
		if len(dateFilter) > 0 {
			obsReq["dateFilter"] = dateFilter
		}
		dataReqs = append(dataReqs, obsReq)
	}

	if len(dataReqs) == 0 {
		obsReq := map[string]any{
			"type": "Observation",
		}
		if len(dateFilter) > 0 {
			obsReq["dateFilter"] = dateFilter
		}
		dataReqs = []any{
			map[string]any{
				"type": "Patient",
			},
			obsReq,
		}
	}

	return map[string]any{
		"resourceType": "Library",
		"id":           "data-requirements-" + resID,
		"url":          "http://flint.fhir.org/Library/data-requirements-" + resID,
		"version":      "1.0.0",
		"name":         "DataRequirements_" + strings.ReplaceAll(resID, "-", "_"),
		"title":        "Data Requirements for " + title,
		"status":       "active",
		"date":         time.Now().UTC().Format(time.RFC3339),
		"type": map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://terminology.hl7.org/CodeSystem/library-type",
					"code":    "module-definition",
					"display": "Module Definition",
				},
			},
		},
		"relatedArtifact": relatedArtifacts,
		"dataRequirement": dataReqs,
	}
}
