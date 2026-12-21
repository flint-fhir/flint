package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

// syncSearchParameterOnWrite inspects a written SearchParameter or StructureDefinition resource
// and registers (or unregisters when status=="retired") its definition at runtime.
func (s *Server) syncSearchParameterOnWrite(resType, resID string, rawJSON []byte) {
	if len(rawJSON) == 0 {
		return
	}
	if strings.EqualFold(resType, "SearchParameter") {
		var m map[string]any
		if err := json.Unmarshal(rawJSON, &m); err != nil {
			return
		}
		registerSearchParameterMap(resID, m)
		return
	}
	if strings.EqualFold(resType, "StructureDefinition") {
		var m map[string]any
		if err := json.Unmarshal(rawJSON, &m); err != nil {
			return
		}
		if eng, ok := s.validator.(*validation.Engine); ok && eng != nil {
			eng.RegisterStructureDefinition(m)
		}
		if s.store != nil {
			sdID, _ := m["id"].(string)
			if strings.TrimSpace(sdID) == "" {
				sdID = resID
			}
			canonURL, _ := m["url"].(string)
			canonURL = strings.TrimSpace(canonURL)
			stateKey := canonURL
			if stateKey == "" && sdID != "" {
				stateKey = "StructureDefinition/" + sdID
			}
			if stateKey != "" {
				_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
					Namespace:    "custom_sd",
					Key:          stateKey,
					SecondaryKey: sdID,
					Value:        append([]byte(nil), rawJSON...),
				})
			}
		}
	}
}

func (s *Server) resolveClusterStructureDefinition(profile string) map[string]any {
	if s == nil || s.store == nil {
		return nil
	}
	lookup := strings.TrimSpace(profile)
	if lookup == "" {
		return nil
	}
	baseProf := lookup
	reqVer := ""
	if pipeIdx := strings.IndexByte(lookup, '|'); pipeIdx != -1 {
		baseProf = strings.TrimSpace(lookup[:pipeIdx])
		reqVer = strings.TrimSpace(lookup[pipeIdx+1:])
	}
	ctx := context.Background()
	rec, ok, err := s.store.GetClusterState(ctx, "custom_sd", baseProf)
	if err != nil || !ok || rec == nil {
		candID := strings.TrimPrefix(baseProf, "StructureDefinition/")
		rec, ok, err = s.store.GetClusterStateBySecondary(ctx, "custom_sd", candID)
		if err != nil || !ok || rec == nil {
			return nil
		}
	}
	var m map[string]any
	if json.Unmarshal(rec.Value, &m) != nil || len(m) == 0 {
		return nil
	}
	if reqVer != "" {
		if sdVer, _ := m["version"].(string); sdVer != "" && sdVer != reqVer {
			return nil
		}
	}
	return m
}

func (s *Server) syncSearchParameterOnDelete(resType, resID string) {
	if strings.EqualFold(resType, "StructureDefinition") && resID != "" && s.store != nil {
		if rec, ok, err := s.store.GetClusterStateBySecondary(context.Background(), "custom_sd", resID); err == nil && ok && rec != nil {
			_, _ = s.store.DeleteClusterState(context.Background(), "custom_sd", rec.Key)
		}
		return
	}
	if !strings.EqualFold(resType, "SearchParameter") || resID == "" {
		return
	}
	store.UnregisterCustomSearchParam(resID)
}

func registerSearchParameterMap(fallbackID string, m map[string]any) {
	if m == nil {
		return
	}
	id, _ := m["id"].(string)
	if strings.TrimSpace(id) == "" {
		id = fallbackID
	}
	status, _ := m["status"].(string)
	if strings.EqualFold(strings.TrimSpace(status), "retired") {
		store.UnregisterCustomSearchParam(id)
		return
	}
	code, _ := m["code"].(string)
	paramType, _ := m["type"].(string)
	expr, _ := m["expression"].(string)
	urlStr, _ := m["url"].(string)
	desc, _ := m["description"].(string)

	var bases []string
	switch b := m["base"].(type) {
	case []any:
		for _, item := range b {
			if bs, ok := item.(string); ok && strings.TrimSpace(bs) != "" {
				bases = append(bases, strings.TrimSpace(bs))
			}
		}
	case []string:
		for _, bs := range b {
			if strings.TrimSpace(bs) != "" {
				bases = append(bases, strings.TrimSpace(bs))
			}
		}
	case string:
		if strings.TrimSpace(b) != "" {
			bases = append(bases, strings.TrimSpace(b))
		}
	}
	if strings.TrimSpace(code) == "" || strings.TrimSpace(paramType) == "" || len(bases) == 0 {
		return
	}
	store.RegisterCustomSearchParam(store.CustomSearchParamDef{
		ID:          strings.TrimSpace(id),
		URL:         strings.TrimSpace(urlStr),
		Code:        strings.TrimSpace(code),
		Base:        bases,
		Type:        strings.ToLower(strings.TrimSpace(paramType)),
		Expression:  strings.TrimSpace(expr),
		Description: strings.TrimSpace(desc),
	})
}

func (s *Server) syncTenantCustomSearchParams(ctx context.Context, tenant string) {
	if s.store == nil || tenant == "" {
		return
	}
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "SearchParameter",
		Count:    200,
	})
	if err != nil || sr == nil {
		return
	}
	for _, match := range sr.Matches {
		m, err := s.protoToFHIRMapWithMeta("SearchParameter", match.ResourceProto, match.ResVersion, match.LastUpdated)
		if err != nil {
			continue
		}
		registerSearchParameterMap(match.ResID, m)
	}
}

// handleReindex handles POST /fhir/r4/{tenant}/$reindex,
// POST /fhir/r4/{tenant}/{resourceType}/$reindex, and
// POST /fhir/r4/{tenant}/{resourceType}/{id}/$reindex.
func (s *Server) handleReindex(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	resID := strings.TrimSpace(r.PathValue("id"))

	q := r.URL.Query()
	if resType == "" {
		if t := strings.TrimSpace(q.Get("resourceType")); t != "" {
			resType = t
		} else if t := strings.TrimSpace(q.Get("type")); t != "" {
			resType = t
		}
	}

	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $reindex request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			root, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid JSON in $reindex request: %v", err))
				return
			}
			if rt, _ := root["resourceType"].(string); rt != "" && rt != "Parameters" {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("$reindex POST body must be a FHIR Parameters resource (got %q)", rt))
				return
			}
			if paramList, ok := root["parameter"].([]any); ok {
				for _, p := range paramList {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "resourceType", "type":
						if resType == "" {
							for _, k := range []string{"valueCode", "valueString"} {
								if v, ok := pm[k].(string); ok && strings.TrimSpace(v) != "" {
									resType = strings.TrimSpace(v)
									break
								}
							}
						}
					}
				}
			}
		}
	}

	if resType != "" {
		if _, ok := s.protoRegistry[resType]; !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
				fmt.Sprintf("resource type %q not registered", resType))
			return
		}
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		targetType := resType
		if targetType == "" {
			targetType = "*"
		}
		if !auth.Allows(secCtx, targetType, auth.ActionUpdate) && !auth.Allows(secCtx, targetType, auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for $reindex on %s", targetType))
			return
		}
		if auth.IsPatientRestricted(secCtx) {
			if resType == "" || resID == "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"patient-scoped token cannot invoke system or type-level $reindex")
				return
			}
			belongs, err := s.store.BelongsToPatientCompartment(r.Context(), tenant, resType, resID, cleanID(secCtx.GetPatientId()))
			if err != nil || !belongs {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot $reindex %s/%s outside patient compartment",
						secCtx.GetPatientId(), resType, resID))
				return
			}
		}
	}

	s.syncTenantCustomSearchParams(r.Context(), tenant)

	res, err := s.store.Reindex(r.Context(), store.ReindexParams{
		TenantID:   tenant,
		ResType:    resType,
		ResID:      resID,
		Extractors: s.extractors,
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
		s.logger.Error("reindex failed", "error", err, "tenant", tenant, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute $reindex")
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
		"resourceType":       "OperationOutcome",
		"reindexedResources": res.ReindexedResources,
		"issue": []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": fmt.Sprintf("Reindexed %d resource(s)", res.ReindexedResources),
			},
		},
	})
}
