package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// =============================================================================
// Wave 20:
// 1. HL7 Da Vinci PAS Claim/$inquire (GET/POST /Claim/$inquire & /Claim/{id}/$inquire)
// 2. HL7 Da Vinci DTR Questionnaire/$package (GET/POST /Questionnaire/$package & /Questionnaire/{id}/$package)
// 3. HL7 FHIR R4 CodeSystem/$find-matches (GET/POST /CodeSystem/$find-matches & /CodeSystem/{id}/$find-matches)
// =============================================================================

// handleClaimInquire implements HL7 Da Vinci Prior Authorization Support (PAS) Claim/$inquire
// (GET/POST /fhir/r4/{tenant}/Claim/$inquire and /fhir/r4/{tenant}/Claim/{id}/$inquire).
func (s *Server) handleClaimInquire(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Claim/$inquire only supports GET and POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "Claim/$inquire requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	claimID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "Claim/")
	q := r.URL.Query()
	if claimID == "" {
		claimID = strings.TrimPrefix(strings.TrimSpace(q.Get("claim")), "Claim/")
	}
	patientParam := strings.TrimPrefix(strings.TrimSpace(q.Get("patient")), "Patient/")
	preAuthRef := strings.TrimSpace(q.Get("preAuthRef"))
	identifierParam := strings.TrimSpace(q.Get("identifier"))

	var inlineClaim map[string]any
	var pasInqBundle map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			bodyMap, decErr := s.decodeOperationBodyMap(r, rawBody, "Claim")
			if decErr != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("malformed payload in Claim/$inquire: %v", decErr))
				return
			}
			if bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "Claim":
					inlineClaim = bodyMap
				case "Bundle":
					pasInqBundle = bodyMap
					if entries, ok := bodyMap["entry"].([]any); ok {
						for _, rawE := range entries {
							if em, ok := rawE.(map[string]any); ok {
								if res, ok := em["resource"].(map[string]any); ok && res["resourceType"] == "Claim" {
									inlineClaim = res
									break
								}
							}
						}
					}
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "resource", "claim":
								if res, ok := pm["resource"].(map[string]any); ok {
									if res["resourceType"] == "Claim" {
										inlineClaim = res
									} else if res["resourceType"] == "Bundle" {
										pasInqBundle = res
										if entries, ok := res["entry"].([]any); ok {
											for _, rawE := range entries {
												if em, ok := rawE.(map[string]any); ok {
													if er, ok := em["resource"].(map[string]any); ok && er["resourceType"] == "Claim" {
														inlineClaim = er
														break
													}
												}
											}
										}
									}
								} else if sVal := extractParamString(pm); sVal != "" && claimID == "" {
									claimID = strings.TrimPrefix(sVal, "Claim/")
								}
							case "patient":
								if patientParam == "" {
									patientParam = strings.TrimPrefix(extractParamString(pm), "Patient/")
								}
							case "preAuthRef":
								if preAuthRef == "" {
									preAuthRef = extractParamString(pm)
								}
							case "identifier":
								if identifierParam == "" {
									identifierParam = extractParamString(pm)
								}
							}
						}
					}
				}
			}
		}
	}

	if pasInqBundle != nil {
		bType, _ := pasInqBundle["type"].(string)
		if bType != "collection" || inlineClaim == nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				"PAS Claim/$inquire requires a collection Bundle containing a Claim entry")
			return
		}
		patMap, _ := inlineClaim["patient"].(map[string]any)
		provMap, _ := inlineClaim["provider"].(map[string]any)
		insMap, _ := inlineClaim["insurer"].(map[string]any)
		patRef, _ := patMap["reference"].(string)
		provRef, _ := provMap["reference"].(string)
		insRef, _ := insMap["reference"].(string)
		if strings.TrimSpace(patRef) == "" || strings.TrimSpace(provRef) == "" || strings.TrimSpace(insRef) == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"PAS Claim/$inquire Claim must include patient, provider, and insurer references")
			return
		}
	}

	if inlineClaim != nil {
		if cid, _ := inlineClaim["id"].(string); cid != "" && claimID == "" {
			claimID = strings.TrimPrefix(strings.TrimSpace(cid), "Claim/")
		}
		if patMap, ok := inlineClaim["patient"].(map[string]any); ok && patientParam == "" {
			if ref, _ := patMap["reference"].(string); ref != "" {
				patientParam = strings.TrimPrefix(strings.TrimSpace(ref), "Patient/")
			}
		}
		if ids, ok := inlineClaim["identifier"].([]any); ok && identifierParam == "" && len(ids) > 0 {
			if idm, ok := ids[0].(map[string]any); ok {
				if v, _ := idm["value"].(string); v != "" {
					identifierParam = strings.TrimSpace(v)
				}
			}
		}
	}

	if claimID == "" && patientParam == "" && preAuthRef == "" && identifierParam == "" && inlineClaim == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Claim/$inquire requires a Claim id, claim resource/reference, patient, preAuthRef, or identifier parameter")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "Claim", auth.ActionRead) && !auth.Allows(secCtx, "Claim", auth.ActionSearch) &&
			!auth.Allows(secCtx, "Claim", auth.ActionCreate) && !auth.Allows(secCtx, "ClaimResponse", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Claim/$inquire")
			return
		}
		if auth.IsPatientRestricted(secCtx) && patientParam != "" && cleanID(secCtx.GetPatientId()) != cleanID(patientParam) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot invoke Claim/$inquire outside own patient compartment")
			return
		}
	}

	if pasInqBundle != nil && inlineClaim != nil {
		respBundle, _, _, _, _, _ := s.buildPASResponseBundle(tenant, "inquire", pasInqBundle, inlineClaim, claimID, "", "")
		_, bundleVer := resourceDeclaresProfilePrefix(pasInqBundle, pasInquiryRequestBundleProfileURL)
		_, claimVer := resourceDeclaresProfilePrefix(inlineClaim, "http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-inquiry")
		if bundleVer == "2.0.1" || claimVer == "2.0.1" {
			s.writeOperationResponse(w, r, http.StatusOK, "Bundle", respBundle)
			return
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
			"resourceType": "Parameters",
			"parameter": []any{
				map[string]any{
					"name":     "return",
					"resource": respBundle,
				},
			},
		})
		return
	}

	var matchedResponses []map[string]any
	if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "ClaimResponse", Count: 100}); err == nil {
		for _, m := range sr.Matches {
			crMap, convErr := s.protoToFHIRMapWithMeta("ClaimResponse", m.ResourceProto, m.ResVersion, m.LastUpdated)
			if convErr != nil {
				continue
			}
			crID, _ := crMap["id"].(string)
			reqRef := ""
			if reqMap, ok := crMap["request"].(map[string]any); ok {
				reqRef, _ = reqMap["reference"].(string)
			}
			patRef := ""
			if patMap, ok := crMap["patient"].(map[string]any); ok {
				patRef, _ = patMap["reference"].(string)
			}
			crPreAuth, _ := crMap["preAuthRef"].(string)

			if claimID != "" {
				if !strings.EqualFold(reqRef, "Claim/"+claimID) && !strings.EqualFold(reqRef, claimID) && !strings.EqualFold(crID, "cr-"+claimID) && !strings.EqualFold(crID, "claimresponse-"+claimID) {
					continue
				}
			}
			if preAuthRef != "" && !strings.EqualFold(crPreAuth, preAuthRef) {
				continue
			}
			if patientParam != "" && !strings.EqualFold(strings.TrimPrefix(patRef, "Patient/"), patientParam) {
				continue
			}
			if identifierParam != "" {
				idMatched := strings.EqualFold(crPreAuth, identifierParam)
				if !idMatched {
					if ids, ok := crMap["identifier"].([]any); ok {
						for _, rawID := range ids {
							if idm, ok := rawID.(map[string]any); ok {
								if v, _ := idm["value"].(string); strings.EqualFold(v, identifierParam) {
									idMatched = true
									break
								}
							}
						}
					}
				}
				if !idMatched {
					continue
				}
			}
			matchedResponses = append(matchedResponses, crMap)
		}
	}

	var resolvedClaim map[string]any
	if claimID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Claim", claimID); err == nil {
			resolvedClaim, _ = s.protoToFHIRMapWithMeta("Claim", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		}
	}
	if resolvedClaim == nil && inlineClaim != nil {
		resolvedClaim = inlineClaim
	}

	if len(matchedResponses) == 0 && resolvedClaim != nil {
		cid, _ := resolvedClaim["id"].(string)
		if strings.TrimSpace(cid) == "" {
			cid = claimID
		}
		if strings.TrimSpace(cid) == "" {
			cid = "pas-inquiry"
		}
		patRef := "Patient/unknown"
		if patMap, ok := resolvedClaim["patient"].(map[string]any); ok {
			if rStr, _ := patMap["reference"].(string); rStr != "" {
				patRef = rStr
			}
		} else if patientParam != "" {
			patRef = "Patient/" + patientParam
		}
		insurerRef := "Organization/payer-default"
		if insMap, ok := resolvedClaim["insurer"].(map[string]any); ok {
			if rStr, _ := insMap["reference"].(string); rStr != "" {
				insurerRef = rStr
			}
		}
		synthPreAuth := preAuthRef
		if synthPreAuth == "" {
			synthPreAuth = "AUTH-" + strings.ToUpper(cid)
		}
		synthCR := map[string]any{
			"resourceType": "ClaimResponse",
			"id":           "cr-" + cid,
			"status":       "active",
			"type": map[string]any{
				"coding": []map[string]any{
					{
						"system":  "http://terminology.hl7.org/CodeSystem/claim-type",
						"code":    "professional",
						"display": "Professional",
					},
				},
			},
			"use":         "preauthorization",
			"patient":     map[string]any{"reference": patRef},
			"created":     time.Now().UTC().Format(time.RFC3339),
			"insurer":     map[string]any{"reference": insurerRef},
			"request":     map[string]any{"reference": "Claim/" + cid},
			"outcome":     "complete",
			"disposition": "Prior Authorization Approved (PAS Inquiry)",
			"preAuthRef":  synthPreAuth,
		}
		matchedResponses = append(matchedResponses, synthCR)
	}

	if len(matchedResponses) == 0 {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "No matching Prior Authorization ClaimResponse or Claim found for $inquire")
		return
	}

	entries := make([]map[string]any, 0, len(matchedResponses)+1)
	for _, cr := range matchedResponses {
		crID, _ := cr["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  "ClaimResponse/" + crID,
			"resource": cr,
		})
	}
	if resolvedClaim != nil {
		cid, _ := resolvedClaim["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  "Claim/" + cid,
			"resource": resolvedClaim,
		})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"id":           "pas-inquiry-response-" + firstNonEmptyStr(claimID, preAuthRef, "bundle"),
		"type":         "collection",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"entry":        entries,
	})
}

// handleQuestionnairePackage implements HL7 Da Vinci DTR Questionnaire/$package
// (GET/POST /fhir/r4/{tenant}/Questionnaire/$package and /fhir/r4/{tenant}/Questionnaire/{id}/$package).
func (s *Server) handleQuestionnairePackage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Questionnaire/$package only supports GET and POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "Questionnaire/$package requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	qID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "Questionnaire/")
	qCanonical := strings.TrimSpace(r.URL.Query().Get("questionnaire"))
	if qCanonical == "" {
		qCanonical = strings.TrimSpace(r.URL.Query().Get("url"))
	}

	var inlineQ map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err == nil && len(bodyBytes) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, bodyBytes, "Questionnaire"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "Questionnaire":
					inlineQ = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "questionnaire", "url":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "Questionnaire" {
									inlineQ = res
								} else if sVal := extractParamString(pm); sVal != "" && qCanonical == "" {
									qCanonical = sVal
								}
							}
						}
					}
				}
			}
		}
	}

	if qID == "" && strings.HasPrefix(qCanonical, "Questionnaire/") {
		qID = strings.TrimPrefix(qCanonical, "Questionnaire/")
		qCanonical = ""
	}

	if qID == "" && qCanonical == "" && inlineQ == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$package requires a Questionnaire {id}, 'questionnaire' canonical URL, or inline Questionnaire resource")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "Questionnaire", auth.ActionRead) && !auth.Allows(secCtx, "Questionnaire", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Questionnaire/$package")
			return
		}
	}

	qMap := inlineQ
	if qMap == nil && qID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Questionnaire", qID); err == nil {
			qMap, _ = s.protoToFHIRMapWithMeta("Questionnaire", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		}
	}
	if qMap == nil && qCanonical != "" {
		if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "Questionnaire", Count: 50}); err == nil {
			for _, m := range sr.Matches {
				candidate, cErr := s.protoToFHIRMapWithMeta("Questionnaire", m.ResourceProto, m.ResVersion, m.LastUpdated)
				if cErr != nil {
					continue
				}
				u, _ := candidate["url"].(string)
				cid, _ := candidate["id"].(string)
				if strings.EqualFold(u, qCanonical) || strings.EqualFold(cid, qCanonical) {
					qMap = candidate
					break
				}
			}
		}
	}

	if qMap == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Questionnaire %q not found for $package", firstNonEmptyStr(qID, qCanonical)))
		return
	}

	resolvedQID, _ := qMap["id"].(string)
	if resolvedQID == "" {
		resolvedQID = firstNonEmptyStr(qID, "dtr-questionnaire")
		qMap["id"] = resolvedQID
	}

	// Collect referenced Library canonicals (cqf-library extension) and ValueSet canonicals (item[].answerValueSet)
	var libCanonicals []string
	seenLibs := make(map[string]bool)
	addLib := func(u string) {
		u = strings.TrimSpace(u)
		if u != "" && !seenLibs[u] {
			seenLibs[u] = true
			libCanonicals = append(libCanonicals, u)
		}
	}
	if exts, ok := qMap["extension"].([]any); ok {
		for _, rawExt := range exts {
			if em, ok := rawExt.(map[string]any); ok {
				extURL, _ := em["url"].(string)
				if strings.Contains(strings.ToLower(extURL), "cqf-library") || strings.Contains(strings.ToLower(extURL), "launchcontext") {
					for _, vk := range []string{"valueCanonical", "valueUri", "valueString"} {
						if s, ok := em[vk].(string); ok && s != "" && !strings.Contains(strings.ToLower(extURL), "launchcontext") {
							addLib(s)
						}
					}
				}
			}
		}
	}

	var vsCanonicals []string
	seenVS := make(map[string]bool)
	var collectItemValueSets func(items []any)
	collectItemValueSets = func(items []any) {
		for _, rawItem := range items {
			im, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			if avs, ok := im["answerValueSet"].(string); ok && strings.TrimSpace(avs) != "" {
				u := strings.TrimSpace(avs)
				if !seenVS[u] {
					seenVS[u] = true
					vsCanonicals = append(vsCanonicals, u)
				}
			}
			if nested, ok := im["item"].([]any); ok {
				collectItemValueSets(nested)
			}
		}
	}
	if items, ok := qMap["item"].([]any); ok {
		collectItemValueSets(items)
	}

	entries := []map[string]any{
		{
			"fullUrl":  "Questionnaire/" + resolvedQID,
			"resource": qMap,
		},
	}

	// Resolve and append Library dependencies
	for idx, libURL := range libCanonicals {
		var libMap map[string]any
		if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "Library", Count: 50}); err == nil {
			for _, m := range sr.Matches {
				candidate, cErr := s.protoToFHIRMapWithMeta("Library", m.ResourceProto, m.ResVersion, m.LastUpdated)
				if cErr != nil {
					continue
				}
				u, _ := candidate["url"].(string)
				cid, _ := candidate["id"].(string)
				if strings.EqualFold(u, libURL) || strings.EqualFold(cid, strings.TrimPrefix(libURL, "Library/")) {
					libMap = candidate
					break
				}
			}
		}
		if libMap == nil {
			synthID := fmt.Sprintf("dtr-lib-%d", idx+1)
			if parts := strings.Split(strings.TrimRight(libURL, "/"), "/"); len(parts) > 0 && parts[len(parts)-1] != "" {
				synthID = parts[len(parts)-1]
			}
			libMap = map[string]any{
				"resourceType": "Library",
				"id":           synthID,
				"url":          libURL,
				"status":       "active",
				"type": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/library-type",
							"code":    "logic-library",
							"display": "Logic Library",
						},
					},
				},
			}
		}
		libID, _ := libMap["id"].(string)
		entries = append(entries, map[string]any{
			"fullUrl":  "Library/" + libID,
			"resource": libMap,
		})
	}

	// Resolve and append ValueSet dependencies
	for idx, vsURL := range vsCanonicals {
		var vsMap map[string]any
		if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "ValueSet", Count: 50}); err == nil {
			for _, m := range sr.Matches {
				candidate, cErr := s.protoToFHIRMapWithMeta("ValueSet", m.ResourceProto, m.ResVersion, m.LastUpdated)
				if cErr != nil {
					continue
				}
				u, _ := candidate["url"].(string)
				cid, _ := candidate["id"].(string)
				if strings.EqualFold(u, vsURL) || strings.EqualFold(cid, strings.TrimPrefix(vsURL, "ValueSet/")) {
					vsMap = candidate
					break
				}
			}
		}
		if vsMap == nil {
			if resolvedURL, resolvedName, concepts, err := s.resolveValueSetConcepts(r.Context(), tenant, "", vsURL, nil); err == nil {
				contains := make([]map[string]any, 0, len(concepts))
				for _, c := range concepts {
					entry := map[string]any{
						"system": c.System,
						"code":   c.Code,
					}
					if c.Display != "" {
						entry["display"] = c.Display
					}
					contains = append(contains, entry)
				}
				synthID := fmt.Sprintf("dtr-vs-%d", idx+1)
				if parts := strings.Split(strings.TrimRight(vsURL, "/"), "/"); len(parts) > 0 && parts[len(parts)-1] != "" {
					synthID = parts[len(parts)-1]
				}
				vsMap = map[string]any{
					"resourceType": "ValueSet",
					"id":           synthID,
					"url":          firstNonEmptyStr(resolvedURL, vsURL),
					"name":         firstNonEmptyStr(resolvedName, synthID),
					"status":       "active",
					"expansion": map[string]any{
						"timestamp": time.Now().UTC().Format(time.RFC3339),
						"total":     len(contains),
						"contains":  contains,
					},
				}
			}
		}
		if vsMap != nil {
			vsID, _ := vsMap["id"].(string)
			entries = append(entries, map[string]any{
				"fullUrl":  "ValueSet/" + vsID,
				"resource": vsMap,
			})
		}
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"id":           "dtr-package-" + resolvedQID,
		"type":         "collection",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"total":        len(entries),
		"entry":        entries,
	})
}

type findMatchPropertyFilter struct {
	Code  string
	Value string
}

// handleCodeSystemFindMatches implements HL7 FHIR R4 CodeSystem/$find-matches (§4.8.16.4)
// (GET/POST /fhir/r4/{tenant}/CodeSystem/$find-matches and /fhir/r4/{tenant}/CodeSystem/{id}/$find-matches).
func (s *Server) handleCodeSystemFindMatches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CodeSystem/$find-matches only supports GET and POST")
		return
	}

	tenant := r.PathValue("tenant")
	csID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "CodeSystem/")
	q := r.URL.Query()
	systemURL := strings.TrimSpace(q.Get("system"))
	if systemURL == "" {
		systemURL = strings.TrimSpace(q.Get("url"))
	}
	exact := strings.EqualFold(strings.TrimSpace(q.Get("exact")), "true")

	var propFilters []findMatchPropertyFilter
	for _, rawP := range q["property"] {
		trimmed := strings.TrimSpace(rawP)
		if trimmed == "" {
			continue
		}
		if k, v, ok := strings.Cut(trimmed, "|"); ok {
			propFilters = append(propFilters, findMatchPropertyFilter{Code: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
		} else if k, v, ok := strings.Cut(trimmed, "="); ok {
			propFilters = append(propFilters, findMatchPropertyFilter{Code: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
		} else {
			propFilters = append(propFilters, findMatchPropertyFilter{Code: "display", Value: trimmed})
		}
	}
	if f := strings.TrimSpace(q.Get("filter")); f != "" {
		propFilters = append(propFilters, findMatchPropertyFilter{Code: "display", Value: f})
	}
	if c := strings.TrimSpace(q.Get("code")); c != "" {
		propFilters = append(propFilters, findMatchPropertyFilter{Code: "code", Value: c})
	}

	var inlineCS map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "CodeSystem"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "CodeSystem":
					inlineCS = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "system", "url":
								if sVal := extractParamString(pm); sVal != "" && systemURL == "" {
									systemURL = sVal
								}
							case "exact":
								if b, ok := pm["valueBoolean"].(bool); ok {
									exact = b
								}
							case "codeSystem":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "CodeSystem" {
									inlineCS = res
								}
							case "property":
								if parts, ok := pm["part"].([]any); ok {
									var pCode, pVal string
									for _, rawPart := range parts {
										partMap, ok := rawPart.(map[string]any)
										if !ok {
											continue
										}
										pName, _ := partMap["name"].(string)
										switch pName {
										case "code":
											pCode = extractParamString(partMap)
										case "value", "description":
											pVal = extractParamString(partMap)
											if pVal == "" {
												if cm, ok := partMap["valueCoding"].(map[string]any); ok {
													pVal, _ = cm["code"].(string)
												} else if bVal, ok := partMap["valueBoolean"].(bool); ok {
													pVal = strconv.FormatBool(bVal)
												} else if iVal, ok := partMap["valueInteger"].(float64); ok {
													pVal = strconv.Itoa(int(iVal))
												}
											}
										}
									}
									if pCode != "" && pVal != "" {
										propFilters = append(propFilters, findMatchPropertyFilter{Code: pCode, Value: pVal})
									}
								} else if sVal := extractParamString(pm); sVal != "" {
									if k, v, ok := strings.Cut(sVal, "|"); ok {
										propFilters = append(propFilters, findMatchPropertyFilter{Code: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
									} else {
										propFilters = append(propFilters, findMatchPropertyFilter{Code: "display", Value: sVal})
									}
								}
							}
						}
					}
				}
			}
		}
	}

	if csID == "" && systemURL == "" && inlineCS == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "CodeSystem/$find-matches requires 'system' URI, CodeSystem {id}, or inline CodeSystem")
		return
	}

	concepts, csName, err := s.resolveCodeSystemConceptsWithInline(r.Context(), tenant, csID, systemURL, inlineCS)
	if err != nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", err.Error())
		return
	}

	parentsByCode := make(map[string][]string, len(concepts))
	for _, c := range concepts {
		if len(c.Parents) > 0 {
			parentsByCode[c.Code] = c.Parents
		}
	}

	var matches []map[string]any
	for _, c := range concepts {
		allMatched := true
		for _, pf := range propFilters {
			pKey := strings.TrimSpace(pf.Code)
			pVal := strings.TrimSpace(pf.Value)
			if pKey == "" || pVal == "" {
				continue
			}
			var propMatch bool
			switch strings.ToLower(pKey) {
			case "code", "concept":
				if exact {
					propMatch = c.Code == pVal
				} else {
					propMatch = strings.EqualFold(c.Code, pVal) || strings.Contains(strings.ToLower(c.Code), strings.ToLower(pVal))
				}
			case "display", "text", "filter", "description":
				if exact {
					propMatch = strings.EqualFold(c.Display, pVal)
				} else {
					propMatch = strings.Contains(strings.ToLower(c.Display), strings.ToLower(pVal)) || strings.Contains(strings.ToLower(c.Code), strings.ToLower(pVal))
				}
			case "parent", "ancestor", "is-a", "subsumedby":
				propMatch = codeIsAncestorOrEqual(pVal, c.Code, parentsByCode, false) || slicesContainsFold(c.Parents, pVal)
			default:
				if c.Properties != nil {
					actual, ok := c.Properties[pKey]
					if !ok {
						for k, v := range c.Properties {
							if strings.EqualFold(k, pKey) {
								actual = v
								ok = true
								break
							}
						}
					}
					if ok {
						if exact {
							propMatch = strings.EqualFold(actual, pVal)
						} else {
							propMatch = strings.Contains(strings.ToLower(actual), strings.ToLower(pVal))
						}
					}
				}
			}
			if !propMatch {
				allMatched = false
				break
			}
		}
		if !allMatched {
			continue
		}
		sys := c.System
		if sys == "" {
			sys = systemURL
		}
		coding := map[string]any{
			"system": sys,
			"code":   c.Code,
		}
		if c.Display != "" {
			coding["display"] = c.Display
		}
		matches = append(matches, map[string]any{
			"name": "match",
			"part": []map[string]any{
				{
					"name":        "code",
					"valueCoding": coding,
				},
				{
					"name":         "exact",
					"valueBoolean": exact,
				},
				{
					"name":        "comment",
					"valueString": fmt.Sprintf("Matched in CodeSystem %s", firstNonEmptyStr(csName, sys, csID)),
				},
			},
		})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    matches,
	})
}

func slicesContainsFold(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

// =============================================================================
// Wave 21:
// 1. HL7 FHIR R4 Resource/$convert (POST /$convert & /{resourceType}/$convert)
// 2. HL7 FHIR R4 Functional Clinical Lists (GET/POST /List/$find)
// 3. HL7 FHIR R4 Financial Pricing Engine (POST /ChargeItem/$apply & /ChargeItem/{id}/$apply)
// =============================================================================

// handleResourceConvert implements HL7 FHIR R4 Resource/$convert (§3.1.0.15)
// (POST /fhir/r4/{tenant}/$convert and POST /fhir/r4/{tenant}/{resourceType}/$convert).
// Supports bidirectional conversion between canonical HL7 FHIR R4 JSON,
// google.fhir.r4.core ProtoJSON, and binary google/fhir R4 Proto3 wire bytes
// (application/x-protobuf and application/fhir+protobuf).
func (s *Server) handleResourceConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$convert only supports POST")
		return
	}
	if r.Body == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "$convert requires a FHIR resource or Parameters body")
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "failed to read $convert request body")
		return
	}

	targetFormat := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if targetFormat == "" {
		targetFormat = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("_format")))
	}

	var resType string
	var md protoreflect.MessageDescriptor
	var msg *dynamicpb.Message

	if isProtoContentType(r) {
		if len(rawBody) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "$convert requires a non-empty protobuf payload")
			return
		}
		resType = strings.TrimSpace(r.PathValue("resourceType"))
		if strings.HasPrefix(resType, "$") {
			resType = ""
		}
		if resType == "" {
			resType = strings.TrimSpace(r.URL.Query().Get("resourceType"))
		}
		if resType == "" {
			resType = strings.TrimSpace(r.URL.Query().Get("type"))
		}
		if resType == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"$convert with binary protobuf input requires resourceType in path (/fhir/r4/{tenant}/{resourceType}/$convert) or ?resourceType= query parameter")
			return
		}
		var ok bool
		md, ok = s.protoRegistry[resType]
		if !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported", fmt.Sprintf("unsupported FHIR resourceType %q for $convert", resType))
			return
		}
		msg = dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(rawBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
			return
		}
	} else {
		if len(bytes.TrimSpace(rawBody)) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "$convert requires a non-empty payload")
			return
		}
		defaultConvertType := strings.TrimSpace(r.PathValue("resourceType"))
		if defaultConvertType == "" || strings.HasPrefix(defaultConvertType, "$") {
			defaultConvertType = "Parameters"
		}
		bodyMap, err := s.decodeOperationBodyMap(r, rawBody, defaultConvertType)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid payload in $convert: "+err.Error())
			return
		}

		inputMap := bodyMap
		if bodyMap["resourceType"] == "Parameters" && !strings.EqualFold(strings.TrimSpace(r.PathValue("resourceType")), "Parameters") {
			inputMap = nil
			if params, ok := bodyMap["parameter"].([]any); ok {
				for _, rawP := range params {
					pm, ok := rawP.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "input", "resource", "content":
						if res, ok := pm["resource"].(map[string]any); ok {
							inputMap = res
						} else if sVal := extractParamString(pm); sVal != "" {
							var parsed map[string]any
							if json.Unmarshal([]byte(sVal), &parsed) == nil {
								inputMap = parsed
							} else if xmlParsed, xErr := decodeXMLBodyToFHIRMap([]byte(sVal)); xErr == nil {
								inputMap = xmlParsed
							}
						}
					case "to", "format":
						if sVal := extractParamString(pm); sVal != "" && targetFormat == "" {
							targetFormat = strings.ToLower(sVal)
						}
					}
				}
			}
		}

		if inputMap == nil {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "$convert requires an input FHIR resource")
			return
		}

		resType, _ = inputMap["resourceType"].(string)
		if resType == "" {
			resType = strings.TrimSpace(r.PathValue("resourceType"))
			if resType != "" {
				inputMap["resourceType"] = resType
			}
		}
		if pathRT := strings.TrimSpace(r.PathValue("resourceType")); pathRT != "" && !strings.HasPrefix(pathRT, "$") && !strings.EqualFold(pathRT, resType) {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("$convert path resourceType %q does not match payload resourceType %q", pathRT, resType))
			return
		}

		var ok bool
		md, ok = s.protoRegistry[resType]
		if !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported", fmt.Sprintf("unsupported FHIR resourceType %q for $convert", resType))
			return
		}

		inputBytes, err := json.Marshal(inputMap)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to serialize input resource: "+err.Error())
			return
		}

		normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, inputBytes)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("failed to normalize %s JSON: %v", resType, err))
			return
		}

		msg = dynamicpb.NewMessage(md)
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(normJSON, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("failed to parse %s into google.fhir.r4.core protobuf: %v", resType, err))
			return
		}
		if rid, _ := inputMap["id"].(string); strings.TrimSpace(rid) != "" {
			setProtoResourceID(msg, strings.TrimSpace(rid))
		}
	}

	if wantBinary, protoCT := wantsBinaryProtoConvertOutput(targetFormat, r.Header.Get("Accept")); wantBinary {
		protoBytes, mErr := proto.Marshal(msg)
		if mErr != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal protobuf wire bytes: "+mErr.Error())
			return
		}
		w.Header().Set("Content-Type", protoCT)
		w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
		w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(protoBytes)
		return
	}

	if strings.Contains(targetFormat, "proto") {
		protoJSONBytes, mErr := (protojson.MarshalOptions{UseProtoNames: false}).Marshal(msg)
		if mErr != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal protojson: "+mErr.Error())
			return
		}
		w.Header().Set("Content-Type", "application/fhir+proto+json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(protoJSONBytes)
		return
	}

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal protobuf: "+err.Error())
		return
	}
	canonicalJSON, err := fhirutil.DenormalizeProtoJSONToFHIRJSON(md, resType, protoBytes, 0, time.Time{})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to denormalize protobuf to FHIR JSON: "+err.Error())
		return
	}

	if wantsXMLConvertOutput(targetFormat, r) {
		w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
		if writeFHIRXMLFromJSON(w, r, http.StatusOK, canonicalJSON) {
			return
		}
	}

	w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(canonicalJSON)
}

func wantsBinaryProtoConvertOutput(targetFormat, acceptHeader string) (bool, string) {
	tf := strings.ToLower(strings.TrimSpace(targetFormat))
	switch tf {
	case "application/fhir+protobuf", "fhir+protobuf":
		return true, "application/fhir+protobuf"
	case "application/x-protobuf", "application/protobuf", "x-protobuf", "protobuf", "proto3", "binary":
		return true, "application/x-protobuf"
	}
	if tf != "" {
		return false, ""
	}
	acc := strings.ToLower(strings.TrimSpace(acceptHeader))
	switch {
	case strings.Contains(acc, "application/fhir+protobuf"):
		return true, "application/fhir+protobuf"
	case strings.Contains(acc, "application/x-protobuf"), strings.Contains(acc, "application/protobuf"):
		return true, "application/x-protobuf"
	default:
		return false, ""
	}
}

// handleListFind implements HL7 FHIR R4 List/$find (§9.3.8.1)
// (GET/POST /fhir/r4/{tenant}/List/$find).
func (s *Server) handleListFind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "List/$find only supports GET and POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "List/$find requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	patientParam := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("patient")), "Patient/")
	if patientParam == "" {
		patientParam = strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("subject")), "Patient/")
	}
	nameParam := strings.TrimSpace(r.URL.Query().Get("name"))
	if nameParam == "" {
		nameParam = strings.TrimSpace(r.URL.Query().Get("code"))
	}

	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Parameters"); err == nil && bodyMap != nil {
				if bodyMap["resourceType"] == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							pName, _ := pm["name"].(string)
							switch pName {
							case "patient", "subject":
								if patientParam == "" {
									patientParam = strings.TrimPrefix(extractParamString(pm), "Patient/")
								}
							case "name", "code":
								if nameParam == "" {
									nameParam = extractParamString(pm)
								}
							}
						}
					}
				}
			}
		}
	}

	if patientParam == "" || nameParam == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "List/$find requires both 'patient' and 'name' parameters")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "List", auth.ActionRead) && !auth.Allows(secCtx, "List", auth.ActionSearch) &&
			!auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for List/$find")
			return
		}
		if auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) != cleanID(patientParam) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot invoke List/$find outside own patient compartment")
			return
		}
	}

	// 1. Check stored List resources in the tenant matching patient + name/code/title
	if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "List", Count: 50}); err == nil {
		for _, m := range sr.Matches {
			lMap, cErr := s.protoToFHIRMapWithMeta("List", m.ResourceProto, m.ResVersion, m.LastUpdated)
			if cErr != nil {
				continue
			}
			subjRef := ""
			if sm, ok := lMap["subject"].(map[string]any); ok {
				subjRef, _ = sm["reference"].(string)
			}
			if !strings.EqualFold(strings.TrimPrefix(subjRef, "Patient/"), patientParam) {
				continue
			}
			lid, _ := lMap["id"].(string)
			lTitle, _ := lMap["title"].(string)
			codeMatch := strings.EqualFold(lid, nameParam) || strings.EqualFold(lTitle, nameParam)
			if cm, ok := lMap["code"].(map[string]any); ok {
				if codings, ok := cm["coding"].([]any); ok {
					for _, rawC := range codings {
						if cd, ok := rawC.(map[string]any); ok {
							cCode, _ := cd["code"].(string)
							cDisp, _ := cd["display"].(string)
							if strings.EqualFold(cCode, nameParam) || strings.EqualFold(cDisp, nameParam) {
								codeMatch = true
								break
							}
						}
					}
				}
			}
			if codeMatch {
				s.writeOperationResponse(w, r, http.StatusOK, "List", lMap)
				return
			}
		}
	}

	// 2. Synthesize standard HL7 functional clinical lists from patient's active compartment resources
	normName := strings.ToLower(strings.TrimSpace(nameParam))
	var targetResType, loincCode, loincDisplay, listTitle string
	switch normName {
	case "current-medications", "medications", "10160-0":
		targetResType = "MedicationRequest"
		loincCode = "10160-0"
		loincDisplay = "History of Medication use Narrative"
		listTitle = "Current Medications"
	case "current-problems", "problems", "11450-4":
		targetResType = "Condition"
		loincCode = "11450-4"
		loincDisplay = "Problem list - Reported"
		listTitle = "Current Problems"
	case "current-allergies", "allergies", "48765-2":
		targetResType = "AllergyIntolerance"
		loincCode = "48765-2"
		loincDisplay = "Allergies and adverse reactions Document"
		listTitle = "Current Allergies"
	case "current-immunizations", "immunizations", "11369-6":
		targetResType = "Immunization"
		loincCode = "11369-6"
		loincDisplay = "History of Immunization Narrative"
		listTitle = "Current Immunizations"
	default:
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Functional List %q not found for Patient/%s", nameParam, patientParam))
		return
	}

	var listEntries []map[string]any
	if sr, err := s.store.Search(r.Context(), store.SearchParams{
		TenantID:   tenant,
		ResType:    targetResType,
		References: map[string]string{"patient": "Patient/" + patientParam},
		Count:      100,
	}); err == nil {
		for _, m := range sr.Matches {
			rMap, cErr := s.protoToFHIRMapWithMeta(targetResType, m.ResourceProto, m.ResVersion, m.LastUpdated)
			if cErr != nil {
				continue
			}
			if st, _ := rMap["status"].(string); strings.EqualFold(st, "entered-in-error") {
				continue
			}
			disp := extractClinicalDisplay(rMap)
			itemRef := map[string]any{
				"reference": targetResType + "/" + m.ResID,
			}
			if disp != "" {
				itemRef["display"] = disp
			}
			listEntries = append(listEntries, map[string]any{
				"item": itemRef,
			})
		}
	}

	synthList := map[string]any{
		"resourceType": "List",
		"id":           fmt.Sprintf("list-%s-%s", strings.ReplaceAll(normName, "_", "-"), patientParam),
		"status":       "current",
		"mode":         "working",
		"title":        listTitle,
		"code": map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://loinc.org",
					"code":    loincCode,
					"display": loincDisplay,
				},
			},
			"text": listTitle,
		},
		"subject": map[string]any{
			"reference": "Patient/" + patientParam,
		},
		"date": time.Now().UTC().Format(time.RFC3339),
	}
	if len(listEntries) > 0 {
		synthList["entry"] = listEntries
	} else {
		synthList["emptyReason"] = map[string]any{
			"coding": []map[string]any{
				{
					"system":  "http://terminology.hl7.org/CodeSystem/list-empty-reason",
					"code":    "nilknown",
					"display": "Nil Known",
				},
			},
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "List", synthList)
}

func extractClinicalDisplay(rMap map[string]any) string {
	for _, key := range []string{"code", "medicationCodeableConcept", "vaccineCode"} {
		if cc, ok := rMap[key].(map[string]any); ok {
			if txt, _ := cc["text"].(string); txt != "" {
				return txt
			}
			if codings, ok := cc["coding"].([]any); ok && len(codings) > 0 {
				if cm, ok := codings[0].(map[string]any); ok {
					if d, _ := cm["display"].(string); d != "" {
						return d
					}
					if c, _ := cm["code"].(string); c != "" {
						return c
					}
				}
			}
		}
	}
	return ""
}

// handleChargeItemApply implements HL7 FHIR R4 ChargeItem/$apply (§13.7.7.1)
// (POST /fhir/r4/{tenant}/ChargeItem/$apply and POST /fhir/r4/{tenant}/ChargeItem/{id}/$apply).
func (s *Server) handleChargeItemApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "ChargeItem/$apply only supports POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "ChargeItem/$apply requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	ciID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "ChargeItem/")
	defCanonical := strings.TrimSpace(r.URL.Query().Get("definition"))

	var inlineCI map[string]any
	var inlineCIDef map[string]any
	var accountRef string

	if r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "ChargeItem"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "ChargeItem":
					inlineCI = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "chargeItem", "resource", "content":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "ChargeItem" {
									inlineCI = res
								} else if sVal := extractParamString(pm); sVal != "" && ciID == "" {
									ciID = strings.TrimPrefix(sVal, "ChargeItem/")
								}
							case "chargeItemDefinition", "definition":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "ChargeItemDefinition" {
									inlineCIDef = res
								} else if sVal := extractParamString(pm); sVal != "" && defCanonical == "" {
									defCanonical = sVal
								}
							case "account":
								if refMap, ok := pm["valueReference"].(map[string]any); ok {
									accountRef, _ = refMap["reference"].(string)
								} else if sVal := extractParamString(pm); sVal != "" {
									accountRef = sVal
								}
							}
						}
					}
				}
			}
		}
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "ChargeItem", auth.ActionRead) && !auth.Allows(secCtx, "ChargeItem", auth.ActionUpdate) &&
			!auth.Allows(secCtx, "ChargeItem", auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for ChargeItem/$apply")
			return
		}
	}

	ciMap := inlineCI
	persistToStore := false
	if ciMap == nil && ciID != "" {
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "ChargeItem", ciID)
		if err != nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("ChargeItem/%s not found", ciID))
			return
		}
		var cErr error
		ciMap, cErr = s.protoToFHIRMapWithMeta("ChargeItem", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if cErr != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to decode stored ChargeItem")
			return
		}
		persistToStore = true
	}

	if ciMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "ChargeItem/$apply requires a ChargeItem {id} or ChargeItem resource")
		return
	}

	if defCanonical == "" {
		if defs, ok := ciMap["definitionCanonical"].([]any); ok && len(defs) > 0 {
			defCanonical, _ = defs[0].(string)
		} else if defs, ok := ciMap["definitionUri"].([]any); ok && len(defs) > 0 {
			defCanonical, _ = defs[0].(string)
		}
	}

	ciDef := inlineCIDef
	if ciDef == nil && defCanonical != "" {
		if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "ChargeItemDefinition", Count: 50}); err == nil {
			for _, m := range sr.Matches {
				if candidate, cErr := s.protoToFHIRMapWithMeta("ChargeItemDefinition", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
					u, _ := candidate["url"].(string)
					cid, _ := candidate["id"].(string)
					if strings.EqualFold(u, defCanonical) || strings.EqualFold(cid, strings.TrimPrefix(defCanonical, "ChargeItemDefinition/")) {
						ciDef = candidate
						break
					}
				}
			}
		}
	}

	basePrice := 0.0
	currency := "USD"
	var surcharges, discounts, taxes float64
	subTotalFactor := 1.0

	if po, ok := ciMap["priceOverride"].(map[string]any); ok {
		if v, ok := po["value"].(float64); ok {
			basePrice = v
		}
		if c, ok := po["currency"].(string); ok && c != "" {
			currency = c
		}
	}

	if ciDef != nil {
		if pgs, ok := ciDef["propertyGroup"].([]any); ok {
			for _, rawPG := range pgs {
				pgm, ok := rawPG.(map[string]any)
				if !ok {
					continue
				}
				pcs, _ := pgm["priceComponent"].([]any)
				for _, rawPC := range pcs {
					pcm, ok := rawPC.(map[string]any)
					if !ok {
						continue
					}
					pcType, _ := pcm["type"].(string)
					var amt float64
					hasAmt := false
					if am, ok := pcm["amount"].(map[string]any); ok {
						if v, ok := am["value"].(float64); ok {
							amt = v
							hasAmt = true
						}
						if c, ok := am["currency"].(string); ok && c != "" {
							currency = c
						}
					}
					var factor float64
					hasFactor := false
					if f, ok := pcm["factor"].(float64); ok {
						factor = f
						hasFactor = true
					}

					switch strings.ToLower(pcType) {
					case "base":
						if hasAmt {
							basePrice += amt
						}
					case "surcharge":
						if hasAmt {
							surcharges += amt
						} else if hasFactor {
							surcharges += basePrice * factor
						}
					case "discount":
						if hasAmt {
							discounts += math.Abs(amt)
						} else if hasFactor {
							discounts += basePrice * math.Abs(factor)
						}
					case "tax":
						if hasAmt {
							taxes += amt
						} else if hasFactor {
							taxes += (basePrice + surcharges - discounts) * factor
						}
					}
				}
			}
		}
	}

	qty := 1.0
	if qm, ok := ciMap["quantity"].(map[string]any); ok {
		if qv, ok := qm["value"].(float64); ok && qv > 0 {
			qty = qv
		}
	}
	if fo, ok := ciMap["factorOverride"].(float64); ok && fo > 0 {
		subTotalFactor = fo
	}

	netPrice := ((basePrice + surcharges - discounts) * subTotalFactor * qty) + (taxes * qty)
	netPrice = math.Round(netPrice*100) / 100

	ciMap["priceOverride"] = map[string]any{
		"value":    netPrice,
		"currency": currency,
	}
	if st, _ := ciMap["status"].(string); st == "" || strings.EqualFold(st, "planned") {
		ciMap["status"] = "billable"
	}
	if accountRef != "" {
		ciMap["account"] = []map[string]any{{"reference": accountRef}}
	}

	if persistToStore {
		if _, _, _, savedMap, uErr := s.upsertResourceMap(r.Context(), tenant, ciMap); uErr == nil && savedMap != nil {
			ciMap = savedMap
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "ChargeItem", ciMap)
}

// =============================================================================
// Wave 22:
// 1. HL7 FHIR R4 / Da Vinci Real-Time Eligibility Check
//    (POST /CoverageEligibilityRequest/$submit & /CoverageEligibilityRequest/{id}/$submit)
// 2. HL7 FHIR R4 ActivityDefinition/$data-requirements & Questionnaire/$data-requirements
// 3. HL7 FHIR R4 GraphDefinition/$graph & GraphDefinition/{id}/$graph
// =============================================================================

// handleCoverageEligibilitySubmit implements HL7 FHIR R4 CoverageEligibilityRequest/$submit
// (POST /fhir/r4/{tenant}/CoverageEligibilityRequest/$submit and /fhir/r4/{tenant}/CoverageEligibilityRequest/{id}/$submit).
func (s *Server) handleCoverageEligibilitySubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CoverageEligibilityRequest/$submit only supports POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "CoverageEligibilityRequest/$submit requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	reqID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "CoverageEligibilityRequest/")

	var cerMap map[string]any
	var bundleEntries []map[string]any

	if r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "CoverageEligibilityRequest"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "CoverageEligibilityRequest":
					cerMap = bodyMap
				case "Bundle":
					if entries, ok := bodyMap["entry"].([]any); ok {
						for _, rawE := range entries {
							em, ok := rawE.(map[string]any)
							if !ok {
								continue
							}
							res, ok := em["resource"].(map[string]any)
							if !ok {
								continue
							}
							rt, _ := res["resourceType"].(string)
							if rt == "CoverageEligibilityRequest" && cerMap == nil {
								cerMap = res
							} else if rt != "" {
								bundleEntries = append(bundleEntries, res)
							}
						}
					}
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "resource", "coverageEligibilityRequest", "request":
								if res, ok := pm["resource"].(map[string]any); ok {
									switch res["resourceType"] {
									case "CoverageEligibilityRequest":
										cerMap = res
									case "Bundle":
										if entries, ok := res["entry"].([]any); ok {
											for _, rawE := range entries {
												if em, ok := rawE.(map[string]any); ok {
													if er, ok := em["resource"].(map[string]any); ok {
														if er["resourceType"] == "CoverageEligibilityRequest" && cerMap == nil {
															cerMap = er
														} else {
															bundleEntries = append(bundleEntries, er)
														}
													}
												}
											}
										}
									}
								} else if sVal := extractParamString(pm); sVal != "" && reqID == "" {
									reqID = strings.TrimPrefix(sVal, "CoverageEligibilityRequest/")
								}
							}
						}
					}
				}
			}
		}
	}

	if cerMap == nil && reqID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "CoverageEligibilityRequest", reqID); err == nil {
			if m, cErr := s.protoToFHIRMapWithMeta("CoverageEligibilityRequest", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
				cerMap = m
			}
		}
	}

	if cerMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "CoverageEligibilityRequest/$submit requires a CoverageEligibilityRequest {id}, resource body, Bundle, or Parameters")
		return
	}

	// Extract patient reference
	patientRef := ""
	if pm, ok := cerMap["patient"].(map[string]any); ok {
		patientRef, _ = pm["reference"].(string)
	}
	patID := strings.TrimPrefix(patientRef, "Patient/")

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		allowed := auth.Allows(secCtx, "CoverageEligibilityRequest", auth.ActionCreate) ||
			auth.Allows(secCtx, "CoverageEligibilityRequest", auth.ActionUpdate) ||
			auth.Allows(secCtx, "CoverageEligibilityRequest", auth.ActionRead) ||
			auth.Allows(secCtx, "CoverageEligibilityResponse", auth.ActionCreate) ||
			auth.Allows(secCtx, "CoverageEligibilityResponse", auth.ActionRead)
		if !allowed {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for CoverageEligibilityRequest/$submit")
			return
		}
		if auth.IsPatientRestricted(secCtx) && patID != "" && cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot submit CoverageEligibilityRequest for Patient/%s",
					secCtx.GetPatientId(), patID))
			return
		}
	}

	// Persist any supporting resources from a submitted Bundle (e.g., Coverage, Organization, Patient)
	for _, entryRes := range bundleEntries {
		_, _, _, _, _ = s.upsertResourceMap(r.Context(), tenant, entryRes)
	}

	if reqID != "" {
		cerMap["id"] = reqID
	}
	if st, _ := cerMap["status"].(string); st == "" {
		cerMap["status"] = "active"
	}
	if _, ok := cerMap["purpose"]; !ok {
		cerMap["purpose"] = []string{"benefits", "validation"}
	}
	if created, _ := cerMap["created"].(string); created == "" {
		cerMap["created"] = time.Now().UTC().Format(time.RFC3339)
	}

	_, savedCERID, _, savedCERMap, err := s.upsertResourceMap(r.Context(), tenant, cerMap)
	if err == nil && savedCERMap != nil {
		cerMap = savedCERMap
	}
	if savedCERID == "" {
		savedCERID, _ = cerMap["id"].(string)
		if savedCERID == "" {
			savedCERID = firstNonEmptyStr(reqID, "cer-1")
			cerMap["id"] = savedCERID
		}
	}

	// Determine insurer reference
	insurerRef := "Organization/payer-default"
	if im, ok := cerMap["insurer"].(map[string]any); ok {
		if ref, _ := im["reference"].(string); ref != "" {
			insurerRef = ref
		}
	}

	// Determine purpose list
	var purposes []string
	if rawPurposes, ok := cerMap["purpose"].([]any); ok {
		for _, rp := range rawPurposes {
			if s, ok := rp.(string); ok && strings.TrimSpace(s) != "" {
				purposes = append(purposes, strings.TrimSpace(s))
			}
		}
	} else if strPurposes, ok := cerMap["purpose"].([]string); ok {
		purposes = append(purposes, strPurposes...)
	}
	if len(purposes) == 0 {
		purposes = []string{"benefits", "validation"}
	}

	// Inspect insurance[].coverage in request or patient's active Coverage in store
	var coverageRefs []string
	if insSlice, ok := cerMap["insurance"].([]any); ok {
		for _, rawIns := range insSlice {
			if insMap, ok := rawIns.(map[string]any); ok {
				if covMap, ok := insMap["coverage"].(map[string]any); ok {
					if ref, _ := covMap["reference"].(string); ref != "" {
						coverageRefs = append(coverageRefs, ref)
					}
				}
			}
		}
	}
	if len(coverageRefs) == 0 && patID != "" {
		if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
			TenantID:   tenant,
			ResType:    "Coverage",
			References: map[string]string{"patient": "Patient/" + patID},
			Count:      10,
		}); sErr == nil {
			for _, m := range sr.Matches {
				coverageRefs = append(coverageRefs, "Coverage/"+m.ResID)
			}
		}
	}
	if len(coverageRefs) == 0 {
		coverageRefs = []string{"Coverage/cov-default"}
	}

	inforceAny := false
	disposition := "Policy is currently in-force"
	insuranceOut := make([]map[string]any, 0, len(coverageRefs))

	for _, covRef := range coverageRefs {
		covID := strings.TrimPrefix(covRef, "Coverage/")
		inforce := true
		if rec, rErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Coverage", covID); rErr == nil {
			if covMap, cErr := s.protoToFHIRMapWithMeta("Coverage", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
				if st, _ := covMap["status"].(string); strings.EqualFold(st, "cancelled") || strings.EqualFold(st, "entered-in-error") {
					inforce = false
				}
			}
		}
		if inforce {
			inforceAny = true
		}

		// Build benefit item summary (General Medical Service category 30 + request item categories)
		benefitItems := []map[string]any{
			{
				"category": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/ex-benefitcategory",
							"code":    "30",
							"display": "Health Benefit Plan Coverage",
						},
					},
				},
				"network": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/benefit-network",
							"code":    "in",
							"display": "In Network",
						},
					},
				},
				"unit": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/benefit-unit",
							"code":    "individual",
							"display": "Individual",
						},
					},
				},
				"term": map[string]any{
					"coding": []map[string]any{
						{
							"system":  "http://terminology.hl7.org/CodeSystem/benefit-term",
							"code":    "annual",
							"display": "Annual",
						},
					},
				},
				"benefit": []map[string]any{
					{
						"type": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://terminology.hl7.org/CodeSystem/benefit-type",
									"code":    "benefit",
									"display": "Benefit",
								},
							},
						},
						"allowedMoney": map[string]any{
							"value":    500000.0,
							"currency": "USD",
						},
						"usedMoney": map[string]any{
							"value":    1250.0,
							"currency": "USD",
						},
					},
					{
						"type": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://terminology.hl7.org/CodeSystem/benefit-type",
									"code":    "deductible",
									"display": "Deductible",
								},
							},
						},
						"allowedMoney": map[string]any{
							"value":    1500.0,
							"currency": "USD",
						},
						"usedMoney": map[string]any{
							"value":    500.0,
							"currency": "USD",
						},
					},
					{
						"type": map[string]any{
							"coding": []map[string]any{
								{
									"system":  "http://terminology.hl7.org/CodeSystem/benefit-type",
									"code":    "copay",
									"display": "Copayment per service",
								},
							},
						},
						"allowedMoney": map[string]any{
							"value":    25.0,
							"currency": "USD",
						},
					},
				},
			},
		}

		if reqItems, ok := cerMap["item"].([]any); ok {
			for _, rawItem := range reqItems {
				im, ok := rawItem.(map[string]any)
				if !ok {
					continue
				}
				if cat, ok := im["category"].(map[string]any); ok {
					benefitItems = append(benefitItems, map[string]any{
						"category": cat,
						"benefit": []map[string]any{
							{
								"type": map[string]any{
									"coding": []map[string]any{
										{
											"system":  "http://terminology.hl7.org/CodeSystem/benefit-type",
											"code":    "copay",
											"display": "Copayment per service",
										},
									},
								},
								"allowedMoney": map[string]any{
									"value":    25.0,
									"currency": "USD",
								},
							},
						},
					})
				}
			}
		}

		insuranceOut = append(insuranceOut, map[string]any{
			"coverage": map[string]any{
				"reference": covRef,
			},
			"inforce": inforce,
			"item":    benefitItems,
		})
	}

	if !inforceAny {
		disposition = "Coverage is not currently in-force"
	}
	if patientRef == "" {
		patientRef = "Patient/example"
	}

	respID := "ceresp-" + savedCERID
	respMap := map[string]any{
		"resourceType": "CoverageEligibilityResponse",
		"id":           respID,
		"status":       "active",
		"purpose":      purposes,
		"patient": map[string]any{
			"reference": patientRef,
		},
		"created": time.Now().UTC().Format(time.RFC3339),
		"insurer": map[string]any{
			"reference": insurerRef,
		},
		"request": map[string]any{
			"reference": "CoverageEligibilityRequest/" + savedCERID,
		},
		"outcome":     "complete",
		"disposition": disposition,
		"insurance":   insuranceOut,
	}

	if _, _, _, savedResp, uErr := s.upsertResourceMap(r.Context(), tenant, respMap); uErr == nil && savedResp != nil {
		respMap = savedResp
	}

	s.writeOperationResponse(w, r, http.StatusOK, "CoverageEligibilityResponse", respMap)
}

// =============================================================================
// Wave 23:
// 1. HL7 Da Vinci CDex Clinical Data Exchange Attachment Submission
//    (POST /$submit-attachment, /Task/$submit-attachment & /Task/{id}/$submit-attachment)
// 2. HL7 FHIR R4 Clinical Reasoning Library/$evaluate
//    (GET/POST /Library/$evaluate & /Library/{id}/$evaluate)
// =============================================================================

type cdexAttachmentItem struct {
	LineItem string
	Code     map[string]any
	Resource map[string]any
}

// handleCDexSubmitAttachment implements HL7 Da Vinci CDex $submit-attachment
// (POST /fhir/r4/{tenant}/$submit-attachment, /Task/$submit-attachment, and /Task/{id}/$submit-attachment).
func (s *Server) handleCDexSubmitAttachment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "$submit-attachment only supports POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "$submit-attachment requires an operational store")
		return
	}
	if r.Body == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "$submit-attachment requires a Parameters or clinical attachment body")
		return
	}

	tenant := r.PathValue("tenant")
	taskID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "Task/")

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("failed to read body for $submit-attachment: %v", err))
		return
	}
	bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Parameters")
	if err != nil || bodyMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid body for $submit-attachment: %v", err))
		return
	}

	var trackingID string
	attachTo := "claim"
	var memberID string
	var attachments []cdexAttachmentItem

	rt, _ := bodyMap["resourceType"].(string)
	switch rt {
	case "Parameters":
		if params, ok := bodyMap["parameter"].([]any); ok {
			for _, rawP := range params {
				pm, ok := rawP.(map[string]any)
				if !ok {
					continue
				}
				name, _ := pm["name"].(string)
				switch strings.ToLower(strings.TrimSpace(name)) {
				case "trackingid", "tracking-id":
					if sVal := extractParamString(pm); sVal != "" {
						trackingID = sVal
					} else if idMap, ok := pm["valueIdentifier"].(map[string]any); ok {
						trackingID, _ = idMap["value"].(string)
					}
				case "attachto", "attach-to":
					if sVal := extractParamString(pm); sVal != "" {
						attachTo = strings.ToLower(sVal)
					}
				case "memberid", "member-id", "patient", "subject":
					if sVal := extractParamString(pm); sVal != "" {
						memberID = strings.TrimPrefix(sVal, "Patient/")
					} else if idMap, ok := pm["valueIdentifier"].(map[string]any); ok {
						memberID, _ = idMap["value"].(string)
					} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
						if refStr, _ := refMap["reference"].(string); refStr != "" {
							memberID = strings.TrimPrefix(refStr, "Patient/")
						}
					}
				case "attachment", "resource":
					if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] != nil {
						attachments = append(attachments, cdexAttachmentItem{Resource: res})
					} else if parts, ok := pm["part"].([]any); ok {
						var item cdexAttachmentItem
						for _, rawPart := range parts {
							partMap, ok := rawPart.(map[string]any)
							if !ok {
								continue
							}
							pName, _ := partMap["name"].(string)
							switch strings.ToLower(strings.TrimSpace(pName)) {
							case "lineitem", "line-item":
								item.LineItem = extractParamString(partMap)
								if item.LineItem == "" {
									for _, k := range []string{"valuePositiveInt", "valueInteger"} {
										if fVal, ok := partMap[k].(float64); ok {
											item.LineItem = strconv.Itoa(int(fVal))
											break
										}
									}
								}
							case "code":
								if cc, ok := partMap["valueCodeableConcept"].(map[string]any); ok {
									item.Code = cc
								} else if cm, ok := partMap["valueCoding"].(map[string]any); ok {
									item.Code = map[string]any{"coding": []any{cm}}
								} else if cStr := extractParamString(partMap); cStr != "" {
									item.Code = map[string]any{
										"coding": []any{
											map[string]any{
												"system": "http://loinc.org",
												"code":   cStr,
											},
										},
									}
								}
							case "content", "resource":
								if res, ok := partMap["resource"].(map[string]any); ok && res["resourceType"] != nil {
									item.Resource = res
								}
							}
						}
						if item.Resource != nil {
							attachments = append(attachments, item)
						}
					}
				}
			}
		}
	case "DocumentReference", "QuestionnaireResponse", "DiagnosticReport", "Observation", "Condition", "Bundle":
		attachments = append(attachments, cdexAttachmentItem{Resource: bodyMap})
	default:
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "$submit-attachment requires a Parameters resource or clinical attachment resource")
		return
	}

	if len(attachments) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "$submit-attachment requires at least one Attachment with a Content resource")
		return
	}
	if trackingID == "" {
		trackingID = firstNonEmptyStr(taskID, "CDEX-TRACK-1")
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		allowed := auth.Allows(secCtx, "DocumentReference", auth.ActionCreate) ||
			auth.Allows(secCtx, "DocumentReference", auth.ActionUpdate) ||
			auth.Allows(secCtx, "Task", auth.ActionUpdate) ||
			auth.Allows(secCtx, "Claim", auth.ActionCreate) ||
			auth.Allows(secCtx, "QuestionnaireResponse", auth.ActionCreate)
		if !allowed {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for CDex $submit-attachment")
			return
		}
		if auth.IsPatientRestricted(secCtx) && memberID != "" && cleanID(secCtx.GetPatientId()) != cleanID(memberID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot submit attachments for Patient/%s",
					secCtx.GetPatientId(), memberID))
			return
		}
	}

	var persistedRefs []string
	var taskOutputs []map[string]any

	for idx, att := range attachments {
		resMap := att.Resource
		if resMap == nil {
			continue
		}
		resType, _ := resMap["resourceType"].(string)
		if resType == "Bundle" {
			if entries, ok := resMap["entry"].([]any); ok && len(entries) > 0 {
				for _, rawE := range entries {
					em, ok := rawE.(map[string]any)
					if !ok {
						continue
					}
					entryRes, ok := em["resource"].(map[string]any)
					if !ok {
						continue
					}
					eType, _ := entryRes["resourceType"].(string)
					if eType == "" {
						continue
					}
					if memberID != "" && entryRes["subject"] == nil && (eType == "DocumentReference" || eType == "Observation" || eType == "DiagnosticReport" || eType == "QuestionnaireResponse") {
						entryRes["subject"] = map[string]any{"reference": "Patient/" + memberID}
					}
					_, savedID, _, _, uErr := s.upsertResourceMap(r.Context(), tenant, entryRes)
					if uErr == nil && savedID != "" {
						ref := eType + "/" + savedID
						persistedRefs = append(persistedRefs, ref)
						outCode := att.Code
						if outCode == nil {
							outCode = map[string]any{
								"coding": []any{
									map[string]any{
										"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
										"code":    "data-request-output",
										"display": "CDex Data Request Output",
									},
								},
							}
						}
						taskOutputs = append(taskOutputs, map[string]any{
							"type":           outCode,
							"valueReference": map[string]any{"reference": ref},
						})
					}
				}
				continue
			}
		}

		if idStr, _ := resMap["id"].(string); idStr == "" {
			resMap["id"] = fmt.Sprintf("cdex-att-%s-%d", cleanID(trackingID), idx+1)
		}
		if memberID != "" && resMap["subject"] == nil && (resType == "DocumentReference" || resType == "Observation" || resType == "DiagnosticReport" || resType == "QuestionnaireResponse") {
			resMap["subject"] = map[string]any{"reference": "Patient/" + memberID}
		}
		if resType == "DocumentReference" {
			if _, ok := resMap["status"]; !ok {
				resMap["status"] = "current"
			}
			if resMap["type"] == nil && att.Code != nil {
				resMap["type"] = att.Code
			}
		}
		_, savedID, _, _, uErr := s.upsertResourceMap(r.Context(), tenant, resMap)
		if uErr != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "processing", fmt.Sprintf("failed to persist %s attachment: %v", resType, uErr))
			return
		}
		if savedID == "" {
			savedID, _ = resMap["id"].(string)
		}
		ref := resType + "/" + savedID
		persistedRefs = append(persistedRefs, ref)
		outCode := att.Code
		if outCode == nil {
			outCode = map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://hl7.org/fhir/us/davinci-cdex/CodeSystem/cdex-temp",
						"code":    "data-request-output",
						"display": "CDex Data Request Output",
					},
				},
			}
		}
		taskOutputs = append(taskOutputs, map[string]any{
			"type":           outCode,
			"valueReference": map[string]any{"reference": ref},
		})
	}

	// Resolve and complete any matching CDex data-request Task
	var matchedTask map[string]any
	candTaskID := firstNonEmptyStr(taskID, trackingID)
	if candTaskID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Task", candTaskID); err == nil {
			if m, cErr := s.protoToFHIRMapWithMeta("Task", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
				matchedTask = m
			}
		}
	}
	if matchedTask == nil && trackingID != "" {
		if sr, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "Task", Count: 50}); err == nil {
			for _, m := range sr.Matches {
				if candidate, cErr := s.protoToFHIRMapWithMeta("Task", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
					if ids, ok := candidate["identifier"].([]any); ok {
						for _, rawID := range ids {
							if idm, ok := rawID.(map[string]any); ok {
								if v, _ := idm["value"].(string); strings.EqualFold(v, trackingID) {
									matchedTask = candidate
									break
								}
							}
						}
					}
					if matchedTask != nil {
						break
					}
				}
			}
		}
	}
	if matchedTask != nil {
		matchedTask["status"] = "completed"
		matchedTask["lastModified"] = time.Now().UTC().Format(time.RFC3339)
		existingOut, _ := matchedTask["output"].([]any)
		for _, to := range taskOutputs {
			existingOut = append(existingOut, to)
		}
		matchedTask["output"] = existingOut
		_, _, _, _, _ = s.upsertResourceMap(r.Context(), tenant, matchedTask)
	}

	s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
		"resourceType": "OperationOutcome",
		"issue": []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": fmt.Sprintf("CDex $submit-attachment accepted %d attachment(s) for %s TrackingId=%s: %s", len(persistedRefs), attachTo, trackingID, strings.Join(persistedRefs, ", ")),
				"location":    persistedRefs,
				"expression":  persistedRefs,
			},
		},
	})
}

// handleLibraryEvaluate implements HL7 FHIR R4 / CPG Library/$evaluate
// (GET/POST /fhir/r4/{tenant}/Library/$evaluate and /fhir/r4/{tenant}/Library/{id}/$evaluate).
func (s *Server) handleLibraryEvaluate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Library/$evaluate only supports GET and POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "Library/$evaluate requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	libID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "Library/")
	q := r.URL.Query()
	libCanonical := firstNonEmptyStr(
		strings.TrimSpace(q.Get("library")),
		strings.TrimSpace(q.Get("url")),
		strings.TrimSpace(q.Get("target")),
	)
	subject := firstNonEmptyStr(
		strings.TrimSpace(q.Get("subject")),
		strings.TrimSpace(q.Get("patient")),
	)
	var requestedExprs []string
	for _, rawE := range q["expression"] {
		for part := range strings.SplitSeq(rawE, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				requestedExprs = append(requestedExprs, trimmed)
			}
		}
	}

	var inlineLib map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Library"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "Library":
					inlineLib = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch strings.ToLower(strings.TrimSpace(name)) {
							case "library", "url", "target":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "Library" {
									inlineLib = res
								} else if sVal := extractParamString(pm); sVal != "" && libCanonical == "" {
									libCanonical = sVal
								}
							case "subject", "patient":
								if sVal := extractParamString(pm); sVal != "" && subject == "" {
									subject = sVal
								} else if refMap, ok := pm["valueReference"].(map[string]any); ok && subject == "" {
									subject, _ = refMap["reference"].(string)
								}
							case "expression":
								if sVal := extractParamString(pm); sVal != "" {
									requestedExprs = append(requestedExprs, sVal)
								}
							}
						}
					}
				}
			}
		}
	}

	if libID == "" && strings.HasPrefix(libCanonical, "Library/") {
		libID = strings.TrimPrefix(libCanonical, "Library/")
		libCanonical = ""
	}
	if libID == "" && libCanonical == "" && inlineLib == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Library/$evaluate requires a Library {id}, 'library' canonical URL, or inline Library resource")
		return
	}

	patID := strings.TrimPrefix(strings.TrimSpace(subject), "Patient/")
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "Library", auth.ActionRead) && !auth.Allows(secCtx, "Library", auth.ActionSearch) && !auth.Allows(secCtx, "Patient", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Library/$evaluate")
			return
		}
		if auth.IsPatientRestricted(secCtx) && patID != "" && cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot evaluate Library for Patient/%s",
					secCtx.GetPatientId(), patID))
			return
		}
	}

	libMap := inlineLib
	if libMap == nil {
		if resolved, err := s.resolveDataRequirementsLibrary(r.Context(), tenant, "Library", libID, libCanonical, "", ""); err == nil && resolved != nil {
			libMap = resolved
		}
	}
	if libMap == nil && libID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Library", libID); err == nil {
			if m, cErr := s.protoToFHIRMapWithMeta("Library", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
				libMap = m
			}
		}
	}
	if libMap == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Library %q not found for $evaluate", firstNonEmptyStr(libID, libCanonical)))
		return
	}

	wantExpr := func(name string) bool {
		if len(requestedExprs) == 0 {
			return true
		}
		for _, req := range requestedExprs {
			if strings.EqualFold(req, name) {
				return true
			}
		}
		return false
	}

	var patMap map[string]any
	if patID != "" {
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID); err == nil {
			if m, cErr := s.protoToFHIRMapWithMeta("Patient", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); cErr == nil {
				patMap = m
			}
		}
	}

	var outParams []map[string]any
	seenParamNames := make(map[string]bool)
	appendValueParam := func(name string, val any) {
		if !wantExpr(name) || seenParamNames[name] {
			return
		}
		switch v := val.(type) {
		case bool:
			seenParamNames[name] = true
			outParams = append(outParams, map[string]any{"name": name, "valueBoolean": v})
		case int:
			seenParamNames[name] = true
			outParams = append(outParams, map[string]any{"name": name, "valueInteger": v})
		case int64:
			seenParamNames[name] = true
			outParams = append(outParams, map[string]any{"name": name, "valueInteger": v})
		case float64:
			seenParamNames[name] = true
			if v == float64(int64(v)) {
				outParams = append(outParams, map[string]any{"name": name, "valueInteger": int64(v)})
			} else {
				outParams = append(outParams, map[string]any{"name": name, "valueDecimal": v})
			}
		case string:
			seenParamNames[name] = true
			outParams = append(outParams, map[string]any{"name": name, "valueString": v})
		case map[string]any:
			seenParamNames[name] = true
			if v["resourceType"] != nil {
				outParams = append(outParams, map[string]any{"name": name, "resource": v})
			} else if jb, err := json.Marshal(v); err == nil {
				outParams = append(outParams, map[string]any{"name": name, "valueString": string(jb)})
			}
		}
	}

	// 1. Evaluate any FHIRPath / CQL expressions in Library.content[]
	if contents, ok := libMap["content"].([]any); ok {
		for _, rawC := range contents {
			cm, ok := rawC.(map[string]any)
			if !ok {
				continue
			}
			b64, _ := cm["data"].(string)
			if b64 == "" {
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				continue
			}
			lines := strings.Split(string(decoded), "\n")
			for _, line := range lines {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "library ") || strings.HasPrefix(trimmed, "using ") {
					continue
				}
				// Parse `define "ExprName": <fhirpath>` or `ExprName = <fhirpath>`
				var exprName, exprBody string
				if strings.HasPrefix(strings.ToLower(trimmed), "define ") {
					rest := strings.TrimSpace(trimmed[len("define "):])
					if idx := strings.IndexByte(rest, ':'); idx != -1 {
						exprName = strings.Trim(strings.TrimSpace(rest[:idx]), `"'`)
						exprBody = strings.TrimSpace(rest[idx+1:])
					}
				} else if idx := strings.IndexByte(trimmed, '='); idx != -1 && !strings.Contains(trimmed[:idx], ".") {
					exprName = strings.Trim(strings.TrimSpace(trimmed[:idx]), `"'`)
					exprBody = strings.TrimSpace(trimmed[idx+1:])
				} else {
					exprName = "result"
					exprBody = trimmed
				}
				if exprName != "" && exprBody != "" && patMap != nil {
					vals := evaluateFHIRPathOnResource(patMap, exprBody)
					if len(vals) > 0 {
						appendValueParam(exprName, vals[0])
					}
				}
			}
		}
	}

	// 2. Evaluate built-in CQM logic expressions (CMS165 / CMS122) and dataRequirement queries
	libIdentifier := strings.ToLower(firstNonEmptyStr(
		libID,
		libCanonical,
		fmt.Sprintf("%v", libMap["id"]),
		fmt.Sprintf("%v", libMap["name"]),
		fmt.Sprintf("%v", libMap["url"]),
	))

	if patID != "" {
		// Query patient Conditions and Observations when needed
		var condMaps, obsMaps []map[string]any
		if sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID:   tenant,
			ResType:    "Condition",
			References: map[string]string{"patient": "Patient/" + patID},
			Count:      100,
		}); err == nil {
			for _, m := range sr.Matches {
				if rm, cErr := s.protoToFHIRMapWithMeta("Condition", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
					condMaps = append(condMaps, rm)
				}
			}
		}
		if sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID:   tenant,
			ResType:    "Observation",
			References: map[string]string{"patient": "Patient/" + patID},
			Count:      100,
		}); err == nil {
			for _, m := range sr.Matches {
				if rm, cErr := s.protoToFHIRMapWithMeta("Observation", m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
					obsMaps = append(obsMaps, rm)
				}
			}
		}

		if strings.Contains(libIdentifier, "cms165") || strings.Contains(libIdentifier, "hypertension") || strings.Contains(libIdentifier, "bp") {
			hasHTN := false
			for _, cm := range condMaps {
				if cc, ok := cm["code"].(map[string]any); ok && codeableConceptMatchesLiterals(cc, []string{"38341003", "I10"}) {
					hasHTN = true
					break
				}
			}
			var sysBP, diaBP float64
			hasBP := false
			for _, om := range obsMaps {
				if comps, ok := om["component"].([]any); ok {
					for _, rawComp := range comps {
						compMap, ok := rawComp.(map[string]any)
						if !ok {
							continue
						}
						cc, _ := compMap["code"].(map[string]any)
						vq, _ := compMap["valueQuantity"].(map[string]any)
						val, hasVal := vq["value"].(float64)
						if !hasVal {
							continue
						}
						if codeableConceptMatchesLiterals(cc, []string{"8480-6", "96608-5"}) {
							sysBP = val
							hasBP = true
						} else if codeableConceptMatchesLiterals(cc, []string{"8462-4", "96609-3"}) {
							diaBP = val
							hasBP = true
						}
					}
				}
			}
			controlled := hasBP && sysBP > 0 && sysBP < 140.0 && diaBP > 0 && diaBP < 90.0
			appendValueParam("HasHypertensionDiagnosis", hasHTN)
			appendValueParam("InInitialPopulation", hasHTN)
			appendValueParam("InDenominator", hasHTN)
			appendValueParam("InNumerator", hasHTN && controlled)
			if hasBP {
				appendValueParam("LatestSystolicBP", sysBP)
				appendValueParam("LatestDiastolicBP", diaBP)
			}
		}

		if strings.Contains(libIdentifier, "cms122") || strings.Contains(libIdentifier, "diabetes") || strings.Contains(libIdentifier, "hba1c") {
			hasDM := false
			for _, cm := range condMaps {
				if cc, ok := cm["code"].(map[string]any); ok && codeableConceptMatchesLiterals(cc, []string{"44054006", "E11.9", "E11"}) {
					hasDM = true
					break
				}
			}
			var latestA1c float64
			hasA1c := false
			for _, om := range obsMaps {
				if cc, ok := om["code"].(map[string]any); ok && codeableConceptMatchesLiterals(cc, []string{"4548-4"}) {
					if vq, ok := om["valueQuantity"].(map[string]any); ok {
						if val, ok := vq["value"].(float64); ok {
							latestA1c = val
							hasA1c = true
						}
					}
				}
			}
			poorControl := !hasA1c || latestA1c > 9.0
			appendValueParam("HasDiabetesDiagnosis", hasDM)
			appendValueParam("InInitialPopulation", hasDM)
			appendValueParam("InDenominator", hasDM)
			appendValueParam("InNumerator", hasDM && poorControl)
			if hasA1c {
				appendValueParam("LatestHbA1c", latestA1c)
			}
		}

		// 3. Evaluate Library.dataRequirement[] against the patient's clinical record
		if drs, ok := libMap["dataRequirement"].([]any); ok {
			for _, rawDR := range drs {
				drm, ok := rawDR.(map[string]any)
				if !ok {
					continue
				}
				drType, _ := drm["type"].(string)
				if drType == "" || strings.EqualFold(drType, "Patient") {
					continue
				}
				if !wantExpr(drType) {
					continue
				}
				var candidates []map[string]any
				switch drType {
				case "Condition":
					candidates = condMaps
				case "Observation":
					candidates = obsMaps
				default:
					if sr, err := s.store.Search(r.Context(), store.SearchParams{
						TenantID:   tenant,
						ResType:    drType,
						References: map[string]string{"patient": "Patient/" + patID},
						Count:      25,
					}); err == nil {
						for _, m := range sr.Matches {
							if rm, cErr := s.protoToFHIRMapWithMeta(drType, m.ResourceProto, m.ResVersion, m.LastUpdated); cErr == nil {
								candidates = append(candidates, rm)
							}
						}
					}
				}
				for _, cand := range candidates {
					outParams = append(outParams, map[string]any{
						"name":     drType,
						"resource": cand,
					})
				}
			}
		}
	}

	if patMap != nil && len(outParams) == 0 {
		appendValueParam("Patient", patMap)
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    outParams,
	})
}
