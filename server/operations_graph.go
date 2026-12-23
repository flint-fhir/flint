package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

type parsedGraphDefinition struct {
	ResourceType string            `json:"resourceType"`
	ID           string            `json:"id,omitempty"`
	URL          string            `json:"url,omitempty"`
	Name         string            `json:"name,omitempty"`
	Status       string            `json:"status,omitempty"`
	Start        string            `json:"start,omitempty"`
	Link         []store.GraphLink `json:"link,omitempty"`
}

// handleResourceGraph handles GET/POST /fhir/r4/{tenant}/{resourceType}/{id}/$graph,
// /fhir/r4/{tenant}/GraphDefinition/{id}/$graph, and /fhir/r4/{tenant}/GraphDefinition/$graph
// per HL7 FHIR R4 OperationDefinition/Resource-graph (http://hl7.org/fhir/OperationDefinition/Resource-graph).
func (s *Server) handleResourceGraph(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	resID := strings.TrimSpace(r.PathValue("id"))

	if _, ok := s.protoRegistry[resType]; !ok {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("unknown or unsupported resource type %q", resType))
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	q := r.URL.Query()
	graphRef := strings.TrimSpace(q.Get("graph"))
	if graphRef == "" && strings.EqualFold(resType, "GraphDefinition") {
		graphRef = strings.TrimSpace(q.Get("url"))
	}
	startParam := strings.TrimSpace(q.Get("start"))
	if startParam == "" {
		startParam = strings.TrimSpace(q.Get("resource"))
	}
	if startParam == "" {
		startParam = strings.TrimSpace(q.Get("subject"))
	}
	var inlineGraph *parsedGraphDefinition

	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		trimmed := strings.TrimSpace(string(body))
		if len(body) > 0 && (trimmed != "" || isProtoContentType(r)) {
			var rootMap map[string]any
			if isProtoContentType(r) {
				if m, pErr := s.protoToFHIRMapWithMeta("Parameters", body, 0, time.Time{}); pErr == nil && m != nil {
					if rawParams, ok := m["parameter"].([]any); ok && len(rawParams) > 0 {
						if firstMap, ok := rawParams[0].(map[string]any); ok {
							if name, _ := firstMap["name"].(string); name != "" {
								m["resourceType"] = "Parameters"
								rootMap = m
							}
						}
					}
				}
				if rootMap == nil {
					m, pErr := s.protoToFHIRMapWithMeta("GraphDefinition", body, 0, time.Time{})
					if pErr != nil || m == nil {
						writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid Protobuf body: %v", pErr))
						return
					}
					m["resourceType"] = "GraphDefinition"
					rootMap = m
				}
			} else if isXMLContentType(r) {
				var xmlErr error
				rootMap, xmlErr = decodeXMLBodyToFHIRMap([]byte(trimmed))
				if xmlErr != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid XML body: %v", xmlErr))
					return
				}
			} else {
				if err := json.Unmarshal([]byte(trimmed), &rootMap); err != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid JSON body: %v", err))
					return
				}
			}
			rt, _ := rootMap["resourceType"].(string)
			switch rt {
			case "GraphDefinition":
				if gd := parseGraphDefinitionFromMap(rootMap); gd != nil {
					inlineGraph = gd
				}
			case "Parameters":
				if params, ok := rootMap["parameter"].([]any); ok {
					for _, p := range params {
						pMap, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pMap["name"].(string)
						switch name {
						case "graph", "url", "graphDefinition":
							if resObj, ok := pMap["resource"].(map[string]any); ok {
								if gdSub, ok := resObj["graph_definition"].(map[string]any); ok {
									gdSub["resourceType"] = "GraphDefinition"
									resObj = gdSub
								}
								if gd := parseGraphDefinitionFromMap(resObj); gd != nil && gd.ResourceType == "GraphDefinition" {
									inlineGraph = gd
								}
							}
							for _, k := range []string{"valueUri", "valueCanonical", "valueString", "valueCode", "valueId"} {
								if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" {
									graphRef = strings.TrimSpace(v)
									break
								}
							}
						case "start", "resource", "subject":
							for _, k := range []string{"valueString", "valueUri", "valueCanonical", "valueId", "valueCode"} {
								if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" && startParam == "" {
									startParam = strings.TrimSpace(v)
									break
								}
							}
							if startParam == "" {
								if refMap, ok := pMap["valueReference"].(map[string]any); ok {
									if refStr, _ := refMap["reference"].(string); strings.TrimSpace(refStr) != "" {
										startParam = strings.TrimSpace(refStr)
									}
								}
							}
						}
					}
				}
			default:
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					"expected GraphDefinition or Parameters resource in $graph POST body")
				return
			}
		}
	}

	var startType string
	var links []store.GraphLink

	if strings.EqualFold(resType, "GraphDefinition") {
		if graphRef == "" && inlineGraph == nil && resID != "" {
			graphRef = resID
		}
		if graphRef == "" && inlineGraph == nil {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"GraphDefinition/$graph requires a GraphDefinition {id}, 'graph' parameter, or inline GraphDefinition")
			return
		}
		if startParam == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"GraphDefinition/$graph requires a 'start' resource reference parameter (e.g., start=Patient/123)")
			return
		}

		var targetType, targetID string
		if strings.Contains(startParam, "/") {
			parts := strings.Split(strings.Trim(startParam, "/"), "/")
			if len(parts) >= 2 {
				targetType = parts[len(parts)-2]
				targetID = parts[len(parts)-1]
			}
		} else {
			targetID = startParam
		}

		if inlineGraph != nil {
			startType = strings.TrimSpace(inlineGraph.Start)
			links = inlineGraph.Link
		} else {
			hintType := targetType
			if hintType == "" {
				hintType = "Patient"
			}
			gd, found, err := s.resolveStoredOrBuiltinGraphDefinition(r, tenant, graphRef, hintType)
			if err != nil {
				s.logger.Error("resolve GraphDefinition", "error", err, "tenant", tenant, "graph", graphRef)
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to resolve GraphDefinition")
				return
			}
			if !found {
				writeOperationOutcome(w, http.StatusNotFound, "not-found",
					fmt.Sprintf("GraphDefinition %q not found", graphRef))
				return
			}
			startType = strings.TrimSpace(gd.Start)
			links = gd.Link
		}

		if targetType == "" {
			if startType != "" {
				targetType = startType
			} else {
				targetType = "Patient"
			}
		}
		if targetID == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"GraphDefinition/$graph 'start' parameter must include a resource ID")
			return
		}
		if _, ok := s.protoRegistry[targetType]; !ok {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("unknown or unsupported start resource type %q", targetType))
			return
		}

		if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
			if !auth.Allows(secCtx, targetType, auth.ActionRead) && !auth.Allows(secCtx, targetType, auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for GraphDefinition/$graph on %s", targetType))
				return
			}
			if auth.IsPatientRestricted(secCtx) && strings.EqualFold(targetType, "Patient") && cleanID(secCtx.GetPatientId()) != cleanID(targetID) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot invoke GraphDefinition/$graph for Patient/%s",
						secCtx.GetPatientId(), targetID))
				return
			}
		}

		resType = targetType
		resID = targetID
		if len(links) == 0 {
			links = store.DefaultGraphLinksForResource(resType)
		}
	} else {
		if inlineGraph != nil {
			startType = strings.TrimSpace(inlineGraph.Start)
			links = inlineGraph.Link
		} else if graphRef != "" {
			gd, found, err := s.resolveStoredOrBuiltinGraphDefinition(r, tenant, graphRef, resType)
			if err != nil {
				s.logger.Error("resolve GraphDefinition", "error", err, "tenant", tenant, "graph", graphRef)
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to resolve GraphDefinition")
				return
			}
			if !found {
				writeOperationOutcome(w, http.StatusNotFound, "not-found",
					fmt.Sprintf("GraphDefinition %q not found", graphRef))
				return
			}
			startType = strings.TrimSpace(gd.Start)
			links = gd.Link
		} else {
			links = store.DefaultGraphLinksForResource(resType)
		}
	}

	if startType != "" && !strings.EqualFold(startType, resType) {
		writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule",
			fmt.Sprintf("GraphDefinition start type %q does not match target resource type %q", startType, resType))
		return
	}

	sr, err := s.store.ResourceGraph(r.Context(), store.ResourceGraphParams{
		TenantID:     tenant,
		ResourceType: resType,
		ResourceID:   resID,
		Links:        links,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s not found", resType, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s has been deleted", resType, resID))
		return
	}
	if err != nil {
		s.logger.Error("Resource/$graph failed", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception",
			fmt.Sprintf("failed to execute %s/%s/$graph", resType, resID))
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		sr.Matches = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Matches)
	}

	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if bundleDesc := fhirutil.BundleDescriptor(); bundleDesc != nil {
			bundleMsg := dynamicpb.NewMessage(bundleDesc)
			setProtoEnumWrapper(bundleMsg, "type", "COLLECTION")
			setProtoUint32Wrapper(bundleMsg, "total", uint32(len(sr.Matches)))
			if entryFD := bundleDesc.Fields().ByName("entry"); entryFD != nil && entryFD.IsList() {
				entryList := bundleMsg.Mutable(entryFD).List()
				for _, m := range sr.Matches {
					entryMsg := entryList.NewElement().Message()
					setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", m.ResType, m.ResID))
					s.setBundleEntryProtoResource(entryMsg, m.ResType, m.ResID, m.ResourceProto, m.ResVersion, m.LastUpdated)
					entryList.Append(protoreflect.ValueOfMessage(entryMsg))
				}
			}
			if protoBundleBytes, err := proto.Marshal(bundleMsg); err == nil {
				w.Header().Set("Content-Type", protoCT)
				w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
				w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
				w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(protoBundleBytes)
				}
				return
			}
		}
	}

	entries := make([]any, 0, len(sr.Matches))
	for _, m := range sr.Matches {
		resMap, err := s.protoToFHIRMapWithMeta(m.ResType, m.ResourceProto, m.ResVersion, m.LastUpdated)
		if err != nil {
			continue
		}
		entries = append(entries, map[string]any{
			"fullUrl":  fmt.Sprintf("%s/%s", m.ResType, m.ResID),
			"resource": resMap,
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "collection",
		"total":        len(entries),
		"entry":        entries,
	}

	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(bundle)
	}
}

func parseGraphLinksFromSlice(rawLinks any) []store.GraphLink {
	arr, ok := rawLinks.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	links := make([]store.GraphLink, 0, len(arr))
	for _, rawItem := range arr {
		lm, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		gl := store.GraphLink{
			Path:        stringField(lm, "path"),
			SliceName:   stringField(lm, "sliceName"),
			Max:         stringField(lm, "max"),
			Description: stringField(lm, "description"),
		}
		if minFloat, ok := lm["min"].(float64); ok {
			gl.Min = int(minFloat)
		}
		if rawTargets, ok := lm["target"].([]any); ok {
			for _, rt := range rawTargets {
				tm, ok := rt.(map[string]any)
				if !ok {
					continue
				}
				gl.Target = append(gl.Target, store.GraphTarget{
					Type:   stringField(tm, "type"),
					Params: stringField(tm, "params"),
					Link:   parseGraphLinksFromSlice(tm["link"]),
				})
			}
		}
		links = append(links, gl)
	}
	return links
}

func parseGraphDefinitionFromMap(m map[string]any) *parsedGraphDefinition {
	if m == nil {
		return nil
	}
	return &parsedGraphDefinition{
		ResourceType: stringField(m, "resourceType"),
		ID:           stringField(m, "id"),
		URL:          stringField(m, "url"),
		Name:         stringField(m, "name"),
		Status:       stringField(m, "status"),
		Start:        stringField(m, "start"),
		Link:         parseGraphLinksFromSlice(m["link"]),
	}
}

func (s *Server) resolveStoredOrBuiltinGraphDefinition(r *http.Request, tenant, graphRef, resType string) (*parsedGraphDefinition, bool, error) {
	if s.store != nil {
		candID := cleanID(graphRef)
		if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "GraphDefinition", candID); err == nil && rec != nil {
			if m, err := s.protoToFHIRMapWithMeta("GraphDefinition", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); err == nil {
				if gd := parseGraphDefinitionFromMap(m); gd != nil {
					return gd, true, nil
				}
			}
		}

		if sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID: tenant,
			ResType:  "GraphDefinition",
			URIs:     map[string]string{"url": graphRef},
			Count:    1,
		}); err == nil && sr != nil && len(sr.Matches) > 0 {
			m := sr.Matches[0]
			if gMap, err := s.protoToFHIRMapWithMeta("GraphDefinition", m.ResourceProto, m.ResVersion, m.LastUpdated); err == nil {
				if gd := parseGraphDefinitionFromMap(gMap); gd != nil {
					return gd, true, nil
				}
			}
		}

		if sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID: tenant,
			ResType:  "GraphDefinition",
			Strings:  map[string]string{"name:exact": strings.ToLower(graphRef)},
			Count:    1,
		}); err == nil && sr != nil && len(sr.Matches) > 0 {
			m := sr.Matches[0]
			if gMap, err := s.protoToFHIRMapWithMeta("GraphDefinition", m.ResourceProto, m.ResVersion, m.LastUpdated); err == nil {
				if gd := parseGraphDefinitionFromMap(gMap); gd != nil {
					return gd, true, nil
				}
			}
		}

		if sr, err := s.store.Search(r.Context(), store.SearchParams{
			TenantID: tenant,
			ResType:  "GraphDefinition",
			Count:    50,
		}); err == nil && sr != nil {
			for _, m := range sr.Matches {
				gMap, cErr := s.protoToFHIRMapWithMeta("GraphDefinition", m.ResourceProto, m.ResVersion, m.LastUpdated)
				if cErr != nil {
					continue
				}
				if gd := parseGraphDefinitionFromMap(gMap); gd != nil {
					if strings.EqualFold(gd.URL, graphRef) || strings.EqualFold(gd.Name, graphRef) || strings.EqualFold(gd.ID, candID) {
						return gd, true, nil
					}
				}
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(graphRef)) {
	case "default", "http://flint-fhir.org/fhir/graphdefinition/default":
		return &parsedGraphDefinition{
			ResourceType: "GraphDefinition",
			ID:           "default",
			Start:        resType,
			Link:         store.DefaultGraphLinksForResource(resType),
		}, true, nil
	case "us-core-patient-care-graph", "us-core-patient-careteam", "patient-care-graph", "patient-summary",
		"http://hl7.org/fhir/us/core/graphdefinition/us-core-patient-care-graph",
		"http://flint-fhir.org/fhir/graphdefinition/patient-care-graph":
		return &parsedGraphDefinition{
			ResourceType: "GraphDefinition",
			ID:           "us-core-patient-care-graph",
			Start:        "Patient",
			Link:         store.DefaultGraphLinksForResource("Patient"),
		}, true, nil
	case "encounter-care-graph", "http://flint-fhir.org/fhir/graphdefinition/encounter-care-graph":
		return &parsedGraphDefinition{
			ResourceType: "GraphDefinition",
			ID:           "encounter-care-graph",
			Start:        "Encounter",
			Link:         store.DefaultGraphLinksForResource("Encounter"),
		}, true, nil
	case "diagnostic-report-graph", "http://flint-fhir.org/fhir/graphdefinition/diagnostic-report-graph":
		return &parsedGraphDefinition{
			ResourceType: "GraphDefinition",
			ID:           "diagnostic-report-graph",
			Start:        "DiagnosticReport",
			Link:         store.DefaultGraphLinksForResource("DiagnosticReport"),
		}, true, nil
	default:
		return nil, false, nil
	}
}
