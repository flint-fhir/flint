package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/flint-fhir/flint/store"
)

func (s *Server) writeSearchSetBundleWithOpts(w http.ResponseWriter, r *http.Request, sr *store.SearchResults, params store.SearchParams, ignoredParams ...string) {
	needsProjection := (params.Summary != "" && params.Summary != "false" && params.Summary != "count") || len(params.Elements) > 0
	if okProto, protoCT := wantsProtoResponse(r); okProto && !needsProjection && len(ignoredParams) == 0 {
		var links []map[string]string
		if r != nil {
			links = s.buildSearchBundleLinks(r, sr, params)
		}
		if protoBundleBytes, err := s.buildProtoSearchSetBundle(sr, params, links); err == nil {
			w.Header().Set("Content-Type", protoCT)
			w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
			w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
			w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
			w.WriteHeader(http.StatusOK)
			if r == nil || r.Method != http.MethodHead {
				_, _ = w.Write(protoBundleBytes)
			}
			return
		}
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
	}

	if params.TotalMode != "none" || params.Summary == "count" {
		bundle["total"] = sr.Total
	}

	if r != nil {
		bundle["link"] = s.buildSearchBundleLinks(r, sr, params)
	}

	if params.Summary != "count" {
		entries := make([]any, 0, len(sr.Matches)+len(sr.Includes)+1)

		// 1. Primary search matches
		for _, res := range sr.Matches {
			resource, err := s.protoToFHIRMapWithMeta(res.ResType, res.ResourceProto, res.ResVersion, res.LastUpdated)
			if err != nil {
				s.logger.Error("proto to map in search", "error", err, "type", res.ResType, "id", res.ResID)
				continue
			}
			if needsProjection {
				resource = applySummaryOrElements(resource, params.Summary, params.Elements)
			}

			entries = append(entries, map[string]any{
				"fullUrl":  s.bundleEntryFullURL(r, params.TenantID, res.ResType, res.ResID),
				"resource": resource,
				"search": map[string]any{
					"mode": "match",
				},
			})
		}

		// 2. Included resources (_include, _revinclude, and $everything compartment resources)
		for _, inc := range sr.Includes {
			resource, err := s.protoToFHIRMapWithMeta(inc.ResType, inc.ResourceProto, inc.ResVersion, inc.LastUpdated)
			if err != nil {
				s.logger.Error("proto to map for included resource", "error", err, "type", inc.ResType, "id", inc.ResID)
				continue
			}
			if needsProjection && params.ResType == "$everything" {
				resource = applySummaryOrElements(resource, params.Summary, params.Elements)
			}

			entries = append(entries, map[string]any{
				"fullUrl":  s.bundleEntryFullURL(r, params.TenantID, inc.ResType, inc.ResID),
				"resource": resource,
				"search": map[string]any{
					"mode": "include",
				},
			})
		}

		// 3. Optional search outcome warning entry (e.g. Prefer: handling=lenient ignored parameters)
		if len(ignoredParams) > 0 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "OperationOutcome",
					"issue": []any{
						map[string]any{
							"severity":    "warning",
							"code":        "not-supported",
							"diagnostics": fmt.Sprintf("ignored unsupported search parameter(s): %s", strings.Join(ignoredParams, ", ")),
						},
					},
				},
				"search": map[string]any{
					"mode": "outcome",
				},
			})
		}

		bundle["entry"] = entries
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

func (s *Server) bundleEntryFullURL(r *http.Request, tenant, resType, resID string) string {
	if r != nil {
		if base := strings.TrimRight(requestBaseURL(r), "/"); base != "" {
			if rc, ok := tenantRouteFromContext(r.Context()); ok && rc.flatMode {
				return fmt.Sprintf("%s/fhir/r4/%s/%s", base, resType, resID)
			}
			if tenant != "" {
				return fmt.Sprintf("%s/fhir/r4/%s/%s/%s", base, tenant, resType, resID)
			}
			return fmt.Sprintf("%s/fhir/r4/%s/%s", base, resType, resID)
		}
	}
	return fmt.Sprintf("urn:fhir:%s:%s", resType, resID)
}

func (s *Server) buildSearchBundleLinks(r *http.Request, sr *store.SearchResults, params store.SearchParams) []map[string]string {
	basePath := strings.TrimSuffix(s.externalRequestPath(r), "/_search")
	baseURL := requestBaseURL(r) + basePath
	q := mergedSearchQuery(r)

	makeURL := func(vals url.Values) string {
		enc := vals.Encode()
		if enc == "" {
			return baseURL
		}
		return baseURL + "?" + enc
	}

	links := []map[string]string{
		{
			"relation": "self",
			"url":      makeURL(q),
		},
	}

	if params.Summary == "count" {
		return links
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	offset := max(params.Offset, 0)

	pageItems := len(sr.Matches)
	if params.ResType == "$everything" {
		pageItems = len(sr.Matches) + len(sr.Includes)
	}

	if pageItems > 0 && (params.TotalMode == "none" && pageItems == count || offset+pageItems < sr.Total) {
		nextQ := cloneURLValues(q)
		nextQ.Set("_count", strconv.Itoa(count))
		nextQ.Set("_offset", strconv.Itoa(offset+count))
		links = append(links, map[string]string{
			"relation": "next",
			"url":      makeURL(nextQ),
		})
	}

	if offset > 0 {
		prevQ := cloneURLValues(q)
		prevQ.Set("_count", strconv.Itoa(count))
		prevQ.Set("_offset", strconv.Itoa(max(0, offset-count)))
		links = append(links, map[string]string{
			"relation": "previous",
			"url":      makeURL(prevQ),
		})
	}

	return links
}

func cloneURLValues(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

var fhirSummaryElements = map[string]bool{
	"resourceType":              true,
	"id":                        true,
	"meta":                      true,
	"identifier":                true,
	"active":                    true,
	"name":                      true,
	"telecom":                   true,
	"gender":                    true,
	"birthDate":                 true,
	"deceasedBoolean":           true,
	"deceasedDateTime":          true,
	"address":                   true,
	"managingOrganization":      true,
	"link":                      true,
	"status":                    true,
	"category":                  true,
	"code":                      true,
	"subject":                   true,
	"patient":                   true,
	"encounter":                 true,
	"effectiveDateTime":         true,
	"effectivePeriod":           true,
	"effectiveInstant":          true,
	"issued":                    true,
	"performer":                 true,
	"valueQuantity":             true,
	"valueCodeableConcept":      true,
	"valueString":               true,
	"valueBoolean":              true,
	"valueInteger":              true,
	"clinicalStatus":            true,
	"verificationStatus":        true,
	"onsetDateTime":             true,
	"recordedDate":              true,
	"class":                     true,
	"type":                      true,
	"period":                    true,
	"serviceProvider":           true,
	"medicationCodeableConcept": true,
	"medicationReference":       true,
	"authoredOn":                true,
	"requester":                 true,
	"vaccineCode":               true,
	"occurrenceDateTime":        true,
}

func applySummaryOrElements(resource map[string]any, summary string, elements []string) map[string]any {
	if resource == nil {
		return nil
	}
	out := make(map[string]any, len(resource))

	switch {
	case len(elements) > 0:
		resType, _ := resource["resourceType"].(string)
		keep := map[string]bool{
			"resourceType": true,
			"id":           true,
			"meta":         true,
		}
		var prefixes []string
		hasMatchedForType := false
		hasUnqualified := false
		for _, el := range elements {
			if idx := strings.IndexByte(el, '.'); idx != -1 {
				rt := strings.TrimSpace(el[:idx])
				field := strings.TrimSpace(el[idx+1:])
				if strings.EqualFold(rt, resType) && field != "" {
					keep[field] = true
					prefixes = append(prefixes, field)
					hasMatchedForType = true
				}
			} else {
				keep[el] = true
				prefixes = append(prefixes, el)
				hasUnqualified = true
			}
		}
		if !hasUnqualified && !hasMatchedForType {
			return resource
		}
		for k, v := range resource {
			if keep[k] {
				out[k] = v
				continue
			}
			for _, p := range prefixes {
				if strings.HasPrefix(k, p) && len(k) > len(p) && k[len(p)] >= 'A' && k[len(p)] <= 'Z' {
					out[k] = v
					break
				}
			}
		}
		addSubsettedTag(out)
		return out

	case summary == "text":
		for _, k := range []string{"resourceType", "id", "meta", "text", "status"} {
			if v, ok := resource[k]; ok {
				out[k] = v
			}
		}
		addSubsettedTag(out)
		return out

	case summary == "data":
		for k, v := range resource {
			if k == "text" {
				continue
			}
			out[k] = v
		}
		addSubsettedTag(out)
		return out

	case summary == "true":
		for k, v := range resource {
			if fhirSummaryElements[k] {
				out[k] = v
			}
		}
		addSubsettedTag(out)
		return out

	default:
		return resource
	}
}

func addSubsettedTag(resource map[string]any) {
	meta, _ := resource["meta"].(map[string]any)
	if meta == nil {
		meta = make(map[string]any)
		resource["meta"] = meta
	}
	tags, _ := meta["tag"].([]any)
	for _, t := range tags {
		if tm, ok := t.(map[string]any); ok && tm["code"] == "SUBSETTED" {
			return
		}
	}
	tags = append(tags, map[string]any{
		"system":  "http://terminology.hl7.org/CodeSystem/v3-ObservationValue",
		"code":    "SUBSETTED",
		"display": "Resource encoded in summary mode",
	})
	meta["tag"] = tags
}
