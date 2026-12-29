package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handleCompositionDocument implements GET/POST /fhir/r4/{tenant}/Composition/{id}/$document
// per HL7 FHIR R4 OperationDefinition/Composition-document.
func (s *Server) handleCompositionDocument(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	compID := r.PathValue("id")
	if compID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Composition ID is required for $document")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	persist := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("persist")), "true")
	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			var root map[string]any
			if isProtoContentType(r) {
				root, _ = s.protoToFHIRMap("Parameters", bodyBytes)
			} else {
				_ = json.Unmarshal(bodyBytes, &root)
			}
			if root != nil && root["resourceType"] == "Parameters" {
				if params, ok := root["parameter"].([]any); ok {
					for _, rawP := range params {
						if pm, ok := rawP.(map[string]any); ok && pm["name"] == "persist" {
							if bVal, ok := pm["valueBoolean"].(bool); ok {
								persist = bVal
							} else if sVal, ok := pm["valueString"].(string); ok {
								persist = strings.EqualFold(sVal, "true")
							}
						}
					}
				}
			}
		}
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && persist && !auth.Allows(secCtx, "Bundle", auth.ActionCreate) && !auth.Allows(secCtx, "Bundle", auth.ActionUpdate) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to persist Composition/$document Bundle")
		return
	}

	compRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Composition", compID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Composition/%s not found", compID))
			return
		}
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Composition")
		return
	}
	if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "Composition", compID, compRec.ResourceProto) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Composition for $document")
		return
	}
	compMap, err := s.protoToFHIRMapWithMeta("Composition", compRec.ResourceProto, compRec.ResVersion, compRec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize Composition")
		return
	}

	// Enforce patient compartment isolation if Composition.subject is a Patient
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		subjPatientID := ""
		if subj, ok := compMap["subject"].(map[string]any); ok {
			if ref, _ := subj["reference"].(string); strings.HasPrefix(ref, "Patient/") {
				subjPatientID = strings.TrimPrefix(ref, "Patient/")
			}
		}
		if cleanID(subjPatientID) != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "access denied: token is restricted to a different patient compartment")
			return
		}
	}

	var orderedRefs []string
	seenRefs := map[string]bool{
		"Composition/" + compID: true,
	}
	addRef := func(refObj any) {
		rm, ok := refObj.(map[string]any)
		if !ok {
			return
		}
		refStr, _ := rm["reference"].(string)
		refStr = strings.TrimSpace(refStr)
		if refStr == "" || strings.HasPrefix(refStr, "#") || strings.HasPrefix(refStr, "http") || strings.HasPrefix(refStr, "urn:") {
			return
		}
		if !seenRefs[refStr] {
			seenRefs[refStr] = true
			orderedRefs = append(orderedRefs, refStr)
		}
	}

	addRef(compMap["subject"])
	addRef(compMap["encounter"])
	if authors, ok := compMap["author"].([]any); ok {
		for _, a := range authors {
			addRef(a)
		}
	}
	addRef(compMap["custodian"])
	if attesters, ok := compMap["attester"].([]any); ok {
		for _, att := range attesters {
			if am, ok := att.(map[string]any); ok {
				addRef(am["party"])
			}
		}
	}
	if relatesTo, ok := compMap["relatesTo"].([]any); ok {
		for _, rel := range relatesTo {
			if rm, ok := rel.(map[string]any); ok {
				addRef(rm["targetReference"])
			}
		}
	}
	if events, ok := compMap["event"].([]any); ok {
		for _, ev := range events {
			if em, ok := ev.(map[string]any); ok {
				if details, ok := em["detail"].([]any); ok {
					for _, det := range details {
						addRef(det)
					}
				}
			}
		}
	}

	var walkSections func(sections []any)
	walkSections = func(sections []any) {
		for _, rawSec := range sections {
			sm, ok := rawSec.(map[string]any)
			if !ok {
				continue
			}
			addRef(sm["focus"])
			if secAuthors, ok := sm["author"].([]any); ok {
				for _, a := range secAuthors {
					addRef(a)
				}
			}
			if secEntries, ok := sm["entry"].([]any); ok {
				for _, e := range secEntries {
					addRef(e)
				}
			}
			if childSecs, ok := sm["section"].([]any); ok {
				walkSections(childSecs)
			}
		}
	}
	if sections, ok := compMap["section"].([]any); ok {
		walkSections(sections)
	}

	entries := []any{
		map[string]any{
			"fullUrl":  "Composition/" + compID,
			"resource": compMap,
		},
	}

	firstHopCount := len(orderedRefs)
	for idx := 0; idx < len(orderedRefs); idx++ {
		ref := orderedRefs[idx]
		parts := strings.SplitN(ref, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			continue
		}
		resType, resID := parts[0], parts[1]
		if hasSecCtx && secCtx != nil {
			if s.isResourceTypeDenied(resType) || (!auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch)) {
				continue
			}
			if auth.IsPatientRestricted(secCtx) {
				allowedPatientID := cleanID(secCtx.GetPatientId())
				if strings.EqualFold(resType, "Patient") && cleanID(resID) != allowedPatientID {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot assemble document referencing Patient/%s outside patient compartment",
							secCtx.GetPatientId(), resID))
					return
				}
				if !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
					continue
				}
				if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) {
					exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), tenant, resType, resID, allowedPatientID)
					if err != nil {
						writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
						return
					}
					if exists && !allowed {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("patient-scoped token (%s) cannot assemble document referencing %s/%s outside patient compartment",
								secCtx.GetPatientId(), resType, resID))
						return
					}
				}
			}
		}
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if err != nil {
			continue
		}
		if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, resType, resID, rec.ResourceProto) {
			continue
		}
		rm, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			continue
		}
		entries = append(entries, map[string]any{
			"fullUrl":  resType + "/" + resID,
			"resource": rm,
		})
		// Per HL7 FHIR R4 Composition/$document, also resolve direct references from resources
		// directly referenced by the Composition (e.g. MedicationRequest.medicationReference, Observation.performer).
		if idx < firstHopCount {
			collectNestedReferenceStrings(rm, addRef)
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	docBundleID := "doc-" + compID
	docBundle := map[string]any{
		"resourceType": "Bundle",
		"id":           docBundleID,
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:" + uuid.NewString(),
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry":     entries,
	}

	if persist {
		persistedID, err := s.persistFHIRMapResource(r, tenant, "Bundle", docBundle)
		if err != nil {
			if errors.Is(err, errForbiddenCompartment) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("failed to persist document Bundle: %v", err))
			return
		}
		if rec, rErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Bundle", persistedID); rErr == nil && rec != nil {
			w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/Bundle/%s", tenant, persistedID))
			w.Header().Set("Content-Location", fmt.Sprintf("/fhir/r4/%s/Bundle/%s/_history/%d", tenant, persistedID, rec.ResVersion))
			w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
			w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
			docBundle["meta"] = map[string]any{
				"versionId":   strconv.Itoa(rec.ResVersion),
				"lastUpdated": rec.LastUpdated.UTC().Format(time.RFC3339Nano),
			}
		}
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", docBundle)
}

func collectNestedReferenceStrings(node any, addRef func(any)) {
	switch v := node.(type) {
	case map[string]any:
		if _, hasRef := v["reference"].(string); hasRef {
			addRef(v)
		}
		for _, child := range v {
			collectNestedReferenceStrings(child, addRef)
		}
	case []any:
		for _, item := range v {
			collectNestedReferenceStrings(item, addRef)
		}
	}
}

// handleDocumentReferenceDocref implements GET|POST /fhir/r4/{tenant}/DocumentReference/$docref
// per HL7 US Core / Argonaut Clinical Notes OperationDefinition/docref.
// It queries stored DocumentReference resources for the patient (filtered by optional start, end,
// and type parameters) and synthesizes an on-demand CCD / International Patient Summary (IPS,
// LOINC 60591-5) DocumentReference containing the base64-encoded IPS document Bundle when
// on-demand=true (or when no stored documents exist and on-demand is not explicitly false).
func (s *Server) handleDocumentReferenceDocref(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	q := r.URL.Query()

	patientParam := strings.TrimSpace(q.Get("patient"))
	startParam := strings.TrimSpace(q.Get("start"))
	endParam := strings.TrimSpace(q.Get("end"))
	typeParam := strings.TrimSpace(q.Get("type"))
	onDemandParam := strings.TrimSpace(q.Get("on-demand"))
	countParam := strings.TrimSpace(q.Get("_count"))

	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			var root map[string]any
			if isProtoContentType(r) {
				var pErr error
				root, pErr = s.protoToFHIRMap("Parameters", bodyBytes)
				if pErr != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("malformed Proto3 Parameters in DocumentReference/$docref: %v", pErr))
					return
				}
			} else if err := json.Unmarshal(bodyBytes, &root); err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("malformed JSON in DocumentReference/$docref: %v", err))
				return
			}
			if rt, _ := root["resourceType"].(string); rt == "Parameters" {
				if params, ok := root["parameter"].([]any); ok {
					for _, rawP := range params {
						pm, ok := rawP.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						switch name {
						case "patient":
							if v, _ := pm["valueId"].(string); v != "" {
								patientParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueString"].(string); v != "" {
								patientParam = strings.TrimSpace(v)
							} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
								if refStr, _ := refMap["reference"].(string); refStr != "" {
									patientParam = strings.TrimSpace(refStr)
								}
							}
						case "start":
							if v, _ := pm["valueDateTime"].(string); v != "" {
								startParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueDate"].(string); v != "" {
								startParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueString"].(string); v != "" {
								startParam = strings.TrimSpace(v)
							}
						case "end":
							if v, _ := pm["valueDateTime"].(string); v != "" {
								endParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueDate"].(string); v != "" {
								endParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueString"].(string); v != "" {
								endParam = strings.TrimSpace(v)
							}
						case "type":
							if ccMap, ok := pm["valueCodeableConcept"].(map[string]any); ok {
								if codings, ok := ccMap["coding"].([]any); ok && len(codings) > 0 {
									if cm, ok := codings[0].(map[string]any); ok {
										sys, _ := cm["system"].(string)
										code, _ := cm["code"].(string)
										if sys != "" && code != "" {
											typeParam = sys + "|" + code
										} else if code != "" {
											typeParam = code
										}
									}
								}
							} else if cMap, ok := pm["valueCoding"].(map[string]any); ok {
								sys, _ := cMap["system"].(string)
								code, _ := cMap["code"].(string)
								if sys != "" && code != "" {
									typeParam = sys + "|" + code
								} else if code != "" {
									typeParam = code
								}
							} else if v, _ := pm["valueString"].(string); v != "" {
								typeParam = strings.TrimSpace(v)
							} else if v, _ := pm["valueCode"].(string); v != "" {
								typeParam = strings.TrimSpace(v)
							}
						case "on-demand":
							if bVal, ok := pm["valueBoolean"].(bool); ok {
								if bVal {
									onDemandParam = "true"
								} else {
									onDemandParam = "false"
								}
							} else if sVal, _ := pm["valueString"].(string); sVal != "" {
								onDemandParam = strings.TrimSpace(sVal)
							}
						case "_count":
							if fVal, ok := pm["valueInteger"].(float64); ok {
								countParam = strconv.Itoa(int(fVal))
							} else if fVal, ok := pm["valuePositiveInt"].(float64); ok {
								countParam = strconv.Itoa(int(fVal))
							} else if sVal, _ := pm["valueString"].(string); sVal != "" {
								countParam = strings.TrimSpace(sVal)
							}
						}
					}
				}
			}
		}
	}

	patientID := cleanID(patientParam)
	if patientID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "DocumentReference/$docref requires a 'patient' parameter")
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) != patientID {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("patient-scoped token (%s) cannot access DocumentReference/$docref for Patient/%s",
				secCtx.GetPatientId(), patientID))
		return
	}

	count := 100
	if countParam != "" {
		n, err := strconv.Atoi(countParam)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _count parameter %q: must be a positive integer", countParam))
			return
		}
		count = n
	}

	var dateOps []store.DateOp
	var startOp, endOp *store.DateOp
	if startParam != "" {
		op, err := store.ParseDateOp("ge" + strings.TrimPrefix(startParam, "ge"))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid start date parameter %q: %v", startParam, err))
			return
		}
		startOp = &op
		dateOps = append(dateOps, op)
	}
	if endParam != "" {
		op, err := store.ParseDateOp("le" + strings.TrimPrefix(endParam, "le"))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid end date parameter %q: %v", endParam, err))
			return
		}
		endOp = &op
		dateOps = append(dateOps, op)
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	// Verify the target Patient exists and is accessible
	patRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patientID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patientID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Patient/%s has been deleted", patientID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Patient for DocumentReference/$docref")
		return
	}
	if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "Patient", patientID, patRec.ResourceProto) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient granular scope to read Patient for DocumentReference/$docref")
		return
	}

	// 1. Search stored DocumentReference resources in the patient's compartment
	sp := store.SearchParams{
		TenantID:   tenant,
		ResType:    "DocumentReference",
		References: map[string]string{"patient": "Patient/" + patientID},
		Count:      count,
	}
	if typeParam != "" {
		sp.Tokens = map[string]string{"type": typeParam}
		sp.TokenFilters = map[string][]string{"type": {typeParam}}
	}
	if len(dateOps) > 0 {
		sp.DateFilters = map[string][]store.DateOp{"date": dateOps}
	}

	sr, err := s.store.Search(r.Context(), sp)
	if err != nil {
		s.logger.Error("DocumentReference/$docref search", "error", err, "patient", patientID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to search DocumentReference resources")
		return
	}

	var entries []any
	for _, m := range sr.Matches {
		if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "DocumentReference", m.ResID, m.ResourceProto) {
			continue
		}
		docMap, err := s.protoToFHIRMapWithMeta("DocumentReference", m.ResourceProto, m.ResVersion, m.LastUpdated)
		if err != nil {
			continue
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "DocumentReference/" + m.ResID,
			"resource": docMap,
			"search":   map[string]any{"mode": "match"},
		})
	}

	// 2. Synthesize on-demand IPS DocumentReference when requested (on-demand=true) or when on-demand
	// is not explicitly false and type matches IPS / is omitted.
	onDemandExplicitFalse := strings.EqualFold(onDemandParam, "false") || onDemandParam == "0"
	now := time.Now().UTC()
	_ = startOp
	_ = endOp
	typeMatchesIPS := typeParam == "" || docrefTypeMatchesSummary(typeParam)

	if !onDemandExplicitFalse && typeMatchesIPS {
		ipsBundle, status, _, _ := s.assembleIPSSummaryBundle(r, tenant, patientID, "")
		if status == http.StatusOK && ipsBundle != nil {
			ipsBytes, _ := json.Marshal(ipsBundle)
			nowStr := now.Format(time.RFC3339)
			docID := "docref-ips-" + patientID
			onDemandDoc := map[string]any{
				"resourceType": "DocumentReference",
				"id":           docID,
				"meta": map[string]any{
					"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference"},
				},
				"status":    "current",
				"docStatus": "final",
				"type": map[string]any{
					"coding": []any{
						map[string]any{
							"system":  "http://loinc.org",
							"code":    "60591-5",
							"display": "Patient summary Document",
						},
					},
					"text": "Patient summary Document",
				},
				"category": []any{
					map[string]any{
						"coding": []any{
							map[string]any{
								"system":  "http://hl7.org/fhir/us/core/CodeSystem/us-core-documentreference-category",
								"code":    "clinical-note",
								"display": "Clinical Note",
							},
						},
					},
				},
				"subject": map[string]any{
					"reference": "Patient/" + patientID,
				},
				"date": nowStr,
				"author": []any{
					map[string]any{
						"display": "Flint FHIR Server (On-Demand IPS Generator)",
					},
				},
				"description": fmt.Sprintf("On-Demand International Patient Summary (IPS) for Patient/%s", patientID),
				"content": []any{
					map[string]any{
						"attachment": map[string]any{
							"contentType": "application/fhir+json",
							"data":        base64.StdEncoding.EncodeToString(ipsBytes),
							"title":       "International Patient Summary Bundle",
							"creation":    nowStr,
						},
						"format": map[string]any{
							"system":  "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode",
							"code":    "urn:ihe:iti:xds:2017:mimeTypeSufficient",
							"display": "mimeType Sufficient",
						},
					},
				},
				"context": map[string]any{
					"period": map[string]any{
						"start": nowStr,
						"end":   nowStr,
					},
				},
			}
			entries = append(entries, map[string]any{
				"fullUrl":  "DocumentReference/" + docID,
				"resource": onDemandDoc,
				"search":   map[string]any{"mode": "match"},
			})
		}
	}

	selfURL := requestBaseURL(r) + s.externalRequestPath(r)
	if r.URL.RawQuery != "" {
		selfURL += "?" + r.URL.RawQuery
	}

	outBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        len(entries),
		"link": []map[string]string{
			{"relation": "self", "url": selfURL},
		},
		"entry": entries,
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", outBundle)
}

func docrefTypeMatchesSummary(typeParam string) bool {
	for part := range strings.SplitSeq(typeParam, ",") {
		item := strings.TrimSpace(part)
		if idx := strings.LastIndex(item, "|"); idx != -1 {
			item = item[idx+1:]
		}
		switch strings.ToLower(item) {
		case "60591-5", "34133-9", "11506-3":
			return true
		}
	}
	return false
}
