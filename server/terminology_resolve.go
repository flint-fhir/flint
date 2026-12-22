package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/txclient"
	"github.com/flint-fhir/flint/store"
)

// SetTerminologyClient configures an optional federated FHIR R4 terminology client
// used as a fallback when a ValueSet or CodeSystem is not completely defined locally.
func (s *Server) SetTerminologyClient(c *txclient.Client) {
	s.txClient = c
}

// TerminologyClient returns the configured federated terminology client, or nil if disabled.
func (s *Server) TerminologyClient() *txclient.Client {
	return s.txClient
}

func (s *Server) writeTerminologyResourceResponse(w http.ResponseWriter, r *http.Request, resType string, out map[string]any) {
	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if md, ok := s.protoRegistry[resType]; ok && md != nil {
			if rawJSON, err := json.Marshal(out); err == nil {
				if normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON); err == nil {
					msg := dynamicpb.NewMessage(md)
					unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
					if err := unmarshaler.Unmarshal(normJSON, msg); err == nil {
						if protoBytes, err := proto.Marshal(msg); err == nil {
							w.Header().Set("Content-Type", protoCT)
							w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
							w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
							w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
							w.WriteHeader(http.StatusOK)
							if r == nil || r.Method != http.MethodHead {
								_, _ = w.Write(protoBytes)
							}
							return
						}
					}
				}
			}
		}
	}
	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, http.StatusOK, out) {
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r == nil || r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *Server) resolveValueSetConcepts(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any) (string, string, []terminologyConcept, error) {
	return s.resolveValueSetConceptsWithDepth(ctx, tenant, vsID, vsURL, inlineVS, 0, true)
}

func (s *Server) resolveLocalValueSetConcepts(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any) (string, string, []terminologyConcept, error) {
	return s.resolveValueSetConceptsWithDepth(ctx, tenant, vsID, vsURL, inlineVS, 0, false)
}

func (s *Server) resolveValueSetConceptsWithDepth(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any, depth int, allowFederation bool) (string, string, []terminologyConcept, error) {
	meta, concepts, evalErr := s.evaluateValueSetFull(ctx, tenant, vsID, vsURL, inlineVS, depth, allowFederation)
	if evalErr != nil {
		return "", "", nil, evalErr
	}
	return firstNonEmpty(meta.URL, vsURL), meta.Name, concepts, nil
}

func stripCanonicalVersion(u string) string {
	u = strings.TrimSpace(u)
	if pipe := strings.IndexByte(u, '|'); pipe != -1 {
		return strings.TrimSpace(u[:pipe])
	}
	return u
}

func extractConceptsFromValueSetMap(vsMap map[string]any) []terminologyConcept {
	if vsMap == nil {
		return nil
	}
	exp, ok := vsMap["expansion"].(map[string]any)
	if !ok {
		return nil
	}
	var rawContains []any
	if list, isSlice := exp["contains"].([]any); isSlice {
		rawContains = list
	} else if typedList, isTyped := exp["contains"].([]map[string]any); isTyped {
		rawContains = make([]any, len(typedList))
		for i := range typedList {
			rawContains[i] = typedList[i]
		}
	}
	var concepts []terminologyConcept
	var walk func(items []any)
	walk = func(items []any) {
		for _, c := range items {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			sys, _ := cm["system"].(string)
			code, _ := cm["code"].(string)
			disp, _ := cm["display"].(string)
			abstract, _ := cm["abstract"].(bool)
			if code != "" && !abstract {
				concepts = append(concepts, terminologyConcept{System: sys, Code: code, Display: disp})
			}
			if nested, hasNested := cm["contains"].([]any); hasNested {
				walk(nested)
			}
		}
	}
	walk(rawContains)
	return concepts
}

func (s *Server) loadLocalValueSetMap(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any) (map[string]any, string, error) {
	if inlineVS != nil {
		return inlineVS, vsURL, nil
	}
	if vsID != "" && s.store != nil {
		rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "ValueSet", vsID)
		if err == nil {
			if m, mErr := s.protoToFHIRMapWithMeta("ValueSet", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil {
				return m, vsURL, nil
			}
		} else if igVS := s.lookupIGValueSet(vsID, vsURL); igVS != nil {
			return igVS, vsURL, nil
		} else {
			for _, candURL := range []string{"http://hl7.org/fhir/ValueSet/" + vsID, "http://hl7.org/fhir/us/core/ValueSet/" + vsID} {
				if _, ok := builtInValueSetToCodeSystem[candURL]; ok {
					return nil, candURL, nil
				}
			}
			if vsURL == "" {
				return nil, "", err
			}
		}
	} else if vsURL != "" && s.store != nil {
		lookupURL := vsURL
		reqVersion := ""
		if pipe := strings.IndexByte(lookupURL, '|'); pipe != -1 {
			reqVersion = strings.TrimSpace(lookupURL[pipe+1:])
			lookupURL = strings.TrimSpace(lookupURL[:pipe])
		}
		sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "ValueSet",
			URIs:     map[string]string{"url": lookupURL},
			Count:    5,
		})
		if err != nil || len(sr.Matches) == 0 {
			sr, err = s.store.Search(ctx, store.SearchParams{
				TenantID: tenant,
				ResType:  "ValueSet",
				Tokens:   map[string]string{"url": lookupURL},
				Count:    5,
			})
		}
		if err == nil && len(sr.Matches) > 0 {
			for _, res := range sr.Matches {
				if m, convErr := s.protoToFHIRMapWithMeta("ValueSet", res.ResourceProto, res.ResVersion, res.LastUpdated); convErr == nil {
					mv, _ := m["version"].(string)
					if reqVersion == "" || strings.TrimSpace(mv) == "" || strings.TrimSpace(mv) == reqVersion {
						return m, vsURL, nil
					}
				}
			}
		}
	}
	if igVS := s.lookupIGValueSet(vsID, vsURL); igVS != nil {
		return igVS, vsURL, nil
	}
	return nil, vsURL, nil
}

func (s *Server) isCompleteLocalCodeSystem(ctx context.Context, tenant, csID, systemURL string) bool {
	isCSMapComplete := func(csMap map[string]any) bool {
		if csMap == nil {
			return false
		}
		content, _ := csMap["content"].(string)
		content = strings.ToLower(strings.TrimSpace(content))
		if content == "not-present" || content == "fragment" || content == "example" {
			return false
		}
		concepts, hasConcepts := csMap["concept"].([]any)
		return hasConcepts && len(concepts) > 0
	}

	if csID != "" && s.store != nil {
		if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "CodeSystem", csID); err == nil {
			if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil && isCSMapComplete(m) {
				return true
			}
		}
	}
	baseURL := stripCanonicalVersion(systemURL)
	if baseURL != "" && s.store != nil {
		if sr, err := s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "CodeSystem",
			URIs:     map[string]string{"url": baseURL},
			Count:    5,
		}); err == nil && sr != nil {
			for _, res := range sr.Matches {
				if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", res.ResourceProto, res.ResVersion, res.LastUpdated); mErr == nil && isCSMapComplete(m) {
					return true
				}
			}
		}
	}
	if igCS := s.lookupIGCodeSystem(csID, systemURL); isCSMapComplete(igCS) {
		return true
	}
	if baseURL != "" {
		if _, ok := builtInCodeSystems[baseURL]; ok {
			return !partialBuiltInCodeSystems[baseURL]
		}
	}
	return false
}

func (s *Server) valueSetNeedsExternalFederation(ctx context.Context, tenant, vsID, vsURL string, inlineVS map[string]any) (map[string]any, bool) {
	vsMap, canonURL, err := s.loadLocalValueSetMap(ctx, tenant, vsID, vsURL, inlineVS)
	if err != nil {
		return nil, vsURL != ""
	}
	if canonURL != "" {
		vsURL = canonURL
	}
	if vsMap != nil {
		return vsMap, s.valueSetMapNeedsExternalFederation(ctx, tenant, vsMap, 0)
	}
	baseURL := stripCanonicalVersion(vsURL)
	if baseURL == "" {
		return nil, false
	}
	targetCS := builtInValueSetToCodeSystem[baseURL]
	if targetCS == "" {
		targetCS = baseURL
	}
	if _, ok := builtInCodeSystems[targetCS]; ok {
		return nil, partialBuiltInCodeSystems[targetCS]
	}
	return nil, true
}

func (s *Server) valueSetMapNeedsExternalFederation(ctx context.Context, tenant string, vsMap map[string]any, depth int) bool {
	if vsMap == nil || depth > 5 {
		return false
	}
	if len(extractConceptsFromValueSetMap(vsMap)) > 0 {
		return false
	}
	compose, ok := vsMap["compose"].(map[string]any)
	if !ok {
		return false
	}
	checkSets := func(raw any) bool {
		sets, ok := raw.([]any)
		if !ok {
			return false
		}
		for _, item := range sets {
			sm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			sys, _ := sm["system"].(string)
			rawConcepts, _ := sm["concept"].([]any)
			rawFilters, _ := sm["filter"].([]any)
			if sys != "" && len(rawConcepts) == 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", sys) {
				return true
			}
			if sys != "" && len(rawFilters) > 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", sys) {
				return true
			}
			if rawVSList, ok := sm["valueSet"].([]any); ok {
				for _, rv := range rawVSList {
					nestedURL, _ := rv.(string)
					if nestedURL = strings.TrimSpace(nestedURL); nestedURL != "" {
						nestedMap, _, _ := s.loadLocalValueSetMap(ctx, tenant, "", nestedURL, nil)
						if nestedMap != nil {
							if s.valueSetMapNeedsExternalFederation(ctx, tenant, nestedMap, depth+1) {
								return true
							}
						} else {
							baseNested := stripCanonicalVersion(nestedURL)
							tcs := firstNonEmpty(builtInValueSetToCodeSystem[baseNested], baseNested)
							if _, isBuiltIn := builtInCodeSystems[tcs]; !isBuiltIn || partialBuiltInCodeSystems[tcs] {
								return true
							}
						}
					}
				}
			}
		}
		return false
	}
	return checkSets(compose["include"]) || checkSets(compose["exclude"])
}

func (s *Server) expandValueSetViaTxClient(ctx context.Context, params map[string]string, vsID, vsURL string, inlineVS, localVSMap map[string]any) (map[string]any, error) {
	if s.txClient == nil {
		return nil, fmt.Errorf("terminology client not configured")
	}
	if inlineVS != nil {
		return s.txClient.ExpandValueSet(ctx, params, inlineVS)
	}
	targetURL := vsURL
	if targetURL == "" && localVSMap != nil {
		targetURL, _ = localVSMap["url"].(string)
	}
	q := make(map[string]string, len(params)+1)
	for k, v := range params {
		q[k] = v
	}
	if targetURL != "" && q["url"] == "" {
		q["url"] = targetURL
	}
	if q["url"] != "" {
		res, err := s.txClient.ExpandValueSet(ctx, q, nil)
		if err == nil {
			return res, nil
		}
		if ue, ok := txclient.AsUpstreamError(err); ok && ue.IsNotFound() && localVSMap != nil {
			delete(q, "url")
			return s.txClient.ExpandValueSet(ctx, q, localVSMap)
		}
		return nil, err
	}
	if localVSMap != nil {
		return s.txClient.ExpandValueSet(ctx, q, localVSMap)
	}
	return nil, fmt.Errorf("ValueSet %q not found", firstNonEmpty(vsURL, vsID))
}

func (s *Server) validateValueSetViaTxClient(ctx context.Context, params map[string]string, vsURL string, inlineVS, localVSMap map[string]any) (map[string]any, error) {
	if s.txClient == nil {
		return nil, fmt.Errorf("terminology client not configured")
	}
	if inlineVS != nil {
		return s.txClient.ValidateValueSetCode(ctx, params, inlineVS)
	}
	targetURL := vsURL
	if targetURL == "" && localVSMap != nil {
		targetURL, _ = localVSMap["url"].(string)
	}
	q := make(map[string]string, len(params)+1)
	for k, v := range params {
		q[k] = v
	}
	if targetURL != "" && q["url"] == "" {
		q["url"] = targetURL
	}
	if q["url"] != "" {
		res, err := s.txClient.ValidateValueSetCode(ctx, q, nil)
		if err == nil {
			return res, nil
		}
		if ue, ok := txclient.AsUpstreamError(err); ok && ue.IsNotFound() && localVSMap != nil {
			delete(q, "url")
			return s.txClient.ValidateValueSetCode(ctx, q, localVSMap)
		}
		return nil, err
	}
	if localVSMap != nil {
		return s.txClient.ValidateValueSetCode(ctx, q, localVSMap)
	}
	return nil, fmt.Errorf("ValueSet %q not found", vsURL)
}

func (s *Server) writeUpstreamTerminologyError(w http.ResponseWriter, err error) {
	if ue, ok := txclient.AsUpstreamError(err); ok {
		if ue.IsNotFound() {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", ue.Error())
			return
		}
		if ue.StatusCode == http.StatusBadRequest || ue.StatusCode == http.StatusUnprocessableEntity {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", ue.Error())
			return
		}
		if ue.IsClientError() {
			writeOperationOutcome(w, ue.StatusCode, "processing", ue.Error())
			return
		}
		writeOperationOutcome(w, http.StatusBadGateway, "exception", ue.Error())
		return
	}
	writeOperationOutcome(w, http.StatusBadGateway, "exception", err.Error())
}

func deduplicateTerminologyConcepts(in []terminologyConcept) []terminologyConcept {
	seen := make(map[string]bool, len(in))
	out := make([]terminologyConcept, 0, len(in))
	for _, c := range in {
		if c.Code == "" {
			continue
		}
		key := strings.ToLower(c.System) + "|" + c.Code
		if !seen[key] {
			seen[key] = true
			out = append(out, c)
		}
	}
	return out
}

func intersectTerminologyConcepts(a, b []terminologyConcept) []terminologyConcept {
	var out []terminologyConcept
	for _, ca := range a {
		for _, cb := range b {
			if ca.Code == cb.Code && (ca.System == "" || cb.System == "" || strings.EqualFold(ca.System, cb.System)) {
				merged := ca
				if merged.Display == "" {
					merged.Display = cb.Display
				}
				if merged.System == "" {
					merged.System = cb.System
				}
				out = append(out, merged)
				break
			}
		}
	}
	return out
}

func buildCodeSystemParentsMap(concepts []terminologyConcept) map[string][]string {
	parents := make(map[string][]string, len(concepts))
	for _, c := range concepts {
		if len(c.Parents) > 0 {
			parents[c.Code] = append(parents[c.Code], c.Parents...)
		}
	}
	return parents
}

// codeIsAncestorOrEqual returns true if ancestorCode == code (when allowEqual is true)
// or if ancestorCode is a direct or transitive parent of code in parentsByCode.
func codeIsAncestorOrEqual(ancestorCode, code string, parentsByCode map[string][]string, allowEqual bool) bool {
	if ancestorCode == "" || code == "" {
		return false
	}
	if ancestorCode == code {
		return allowEqual
	}
	visited := map[string]bool{code: true}
	queue := append([]string(nil), parentsByCode[code]...)
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if curr == ancestorCode {
			return true
		}
		if visited[curr] {
			continue
		}
		visited[curr] = true
		queue = append(queue, parentsByCode[curr]...)
	}
	return false
}

func (s *Server) resolveCodeSystemConcepts(ctx context.Context, tenant, csID, csURL string) ([]terminologyConcept, string, error) {
	return s.resolveCodeSystemConceptsWithInline(ctx, tenant, csID, csURL, nil)
}

func (s *Server) resolveCodeSystemConceptsWithInline(ctx context.Context, tenant, csID, csURL string, inlineCS map[string]any) ([]terminologyConcept, string, error) {
	meta, concepts, evalErr := s.resolveCodeSystemFull(ctx, tenant, csID, csURL, inlineCS)
	if evalErr != nil {
		return nil, "", evalErr
	}
	return concepts, meta.Name, nil
}
