package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handleFHIRPath handles GET/POST /fhir/r4/{tenant}/{resourceType}/{id}/$fhirpath
// and GET/POST /fhir/r4/{tenant}/$fhirpath, evaluating a FHIRPath expression against
// a stored or inline FHIR resource and returning a FHIR Parameters result.
func (s *Server) handleFHIRPath(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	resID := strings.TrimSpace(r.PathValue("id"))
	expr := strings.TrimSpace(r.URL.Query().Get("expression"))
	if expr == "" {
		expr = strings.TrimSpace(r.URL.Query().Get("path"))
	}
	evalMode := strings.TrimSpace(r.URL.Query().Get("mode"))
	contextExpr := strings.TrimSpace(r.URL.Query().Get("context"))
	contextType := strings.TrimSpace(r.URL.Query().Get("contextType"))
	if refParam := strings.TrimSpace(r.URL.Query().Get("resource")); refParam != "" && resID == "" {
		if parts := strings.SplitN(refParam, "/", 2); len(parts) == 2 {
			resType = strings.TrimSpace(parts[0])
			resID = strings.TrimSpace(parts[1])
		}
	}

	var inlineResource map[string]any
	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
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
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for $fhirpath")
				return
			}
			if rt, _ := raw["resourceType"].(string); rt == "Parameters" && !strings.EqualFold(evalMode, "inferno") {
				if params, ok := raw["parameter"].([]any); ok {
					for _, p := range params {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						switch name {
						case "expression":
							if expr == "" {
								expr = extractParamString(pm)
							}
						case "mode":
							if evalMode == "" {
								evalMode = extractParamString(pm)
							}
						case "context":
							if contextExpr == "" {
								contextExpr = extractParamString(pm)
							}
						case "contextType":
							if contextType == "" {
								contextType = extractParamString(pm)
							}
						case "resource", "subject", "patient", "input":
							if rm, ok := pm["resource"].(map[string]any); ok && len(rm) > 0 {
								if _, hasRT := rm["resourceType"].(string); hasRT {
									inlineResource = rm
								} else {
									for k, v := range rm {
										if inner, ok := v.(map[string]any); ok && len(inner) > 0 {
											if _, hasInnerRT := inner["resourceType"].(string); !hasInnerRT && len(k) > 0 {
												inner["resourceType"] = strings.ToUpper(k[:1]) + k[1:]
											}
											inlineResource = inner
											break
										}
									}
								}
							}
							if refStr := extractParamStringOrRef(pm); refStr != "" && resID == "" {
								if parts := strings.SplitN(refStr, "/", 2); len(parts) == 2 {
									resType = strings.TrimSpace(parts[0])
									resID = strings.TrimSpace(parts[1])
								}
							}
						}
					}
				}
			} else if rt != "" {
				inlineResource = raw
			}
		}
	}

	if expr == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "$fhirpath requires an expression parameter")
		return
	}
	var errSyntax error
	expr, errSyntax = validateAndCleanFHIRPath(expr)
	if errSyntax != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid FHIRPath expression: %v", errSyntax))
		return
	}

	targetMap := inlineResource
	if targetMap == nil {
		if resType == "" || resID == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				"$fhirpath requires either an instance path ({resourceType}/{id}/$fhirpath) or an inline resource parameter")
			return
		}
		secCtx, hasSecCtx := auth.FromContext(r.Context())
		if hasSecCtx && secCtx != nil {
			if s.isResourceTypeDenied(resType) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("resource type %s is disabled by server security policy", resType))
				return
			}
			if !auth.Allows(secCtx, resType, auth.ActionRead) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope to read %s for $fhirpath", resType))
				return
			}
			if auth.IsPatientRestricted(secCtx) {
				allowedPat := cleanID(secCtx.GetPatientId())
				if strings.EqualFold(resType, "Patient") && allowedPat != cleanID(resID) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot evaluate $fhirpath on Patient/%s",
							secCtx.GetPatientId(), resID))
					return
				}
				if !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token cannot evaluate $fhirpath on non-compartment resource %s", resType))
					return
				}
			}
		}
		if s.store == nil {
			writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
			return
		}
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("%s/%s not found", resType, resID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("%s/%s has been deleted", resType, resID))
			return
		}
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read resource for $fhirpath")
			return
		}
		if hasSecCtx && secCtx != nil {
			if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(resType, "Patient") {
				allowedPat := cleanID(secCtx.GetPatientId())
				allowed := false
				if extractor, ok := s.extractors[resType]; ok && len(rec.ResourceProto) > 0 {
					if idx, iErr := extractor(tenant, resID, rec.ResourceProto); iErr == nil {
						allowed = store.IndexesBelongToPatientCompartment(resType, resID, idx, allowedPat)
					}
				}
				if !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot evaluate $fhirpath on %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, resID))
					return
				}
			}
			if !s.resourceAllowedByGranularScope(secCtx, tenant, resType, resID, rec.ResourceProto) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient granular SMART v2 scope for %s/%s", resType, resID))
				return
			}
		}
		var errDec error
		targetMap, errDec = s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if errDec != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to decode resource for $fhirpath")
			return
		}
	}

	if strings.EqualFold(evalMode, "strict") || strings.EqualFold(evalMode, "semantic") {
		if errSem := ValidateFHIRPathSemantics(targetMap, contextExpr, contextType, expr); errSem != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", errSem.Error())
			return
		}
	}

	if strings.EqualFold(evalMode, "inferno") {
		typedVals, evalErr := EvalFHIRPathTypedWithContextExpr(targetMap, contextExpr, expr)
		if evalErr != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", evalErr.Error())
			return
		}
		infernoItems := make([]map[string]any, 0, len(typedVals))
		for _, tv := range typedVals {
			infernoItems = append(infernoItems, map[string]any{
				"type":    inferInfernoFHIRDatatype(tv.FHIRType, tv.Value),
				"element": tv.Value,
			})
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(infernoItems)
		return
	}

	results := evaluateFHIRPathOnResource(targetMap, expr)
	paramEntries := []map[string]any{
		{
			"name": "parameters",
			"part": []map[string]any{
				{
					"name":        "evaluator",
					"valueString": "Flint FHIRPath R4 Engine",
				},
				{
					"name":        "expression",
					"valueString": expr,
				},
			},
		},
	}
	for _, item := range results {
		switch v := item.(type) {
		case bool:
			paramEntries = append(paramEntries, map[string]any{
				"name":         "result",
				"valueBoolean": v,
			})
		case int:
			paramEntries = append(paramEntries, map[string]any{
				"name":         "result",
				"valueInteger": v,
			})
		case int64:
			paramEntries = append(paramEntries, map[string]any{
				"name":         "result",
				"valueInteger": v,
			})
		case float64:
			if v == float64(int64(v)) {
				paramEntries = append(paramEntries, map[string]any{
					"name":         "result",
					"valueInteger": int64(v),
				})
			} else {
				paramEntries = append(paramEntries, map[string]any{
					"name":         "result",
					"valueDecimal": v,
				})
			}
		case string:
			paramEntries = append(paramEntries, map[string]any{
				"name":        "result",
				"valueString": v,
			})
		case map[string]any:
			if rt, ok := v["resourceType"].(string); ok && rt != "" {
				paramEntries = append(paramEntries, map[string]any{
					"name":     "result",
					"resource": v,
				})
			} else if jb, err := json.Marshal(v); err == nil {
				paramEntries = append(paramEntries, map[string]any{
					"name":        "result",
					"valueString": string(jb),
				})
			}
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    paramEntries,
	})
}

func evaluateFHIRPathOnResource(root map[string]any, expr string) []any {
	return evalFHIRPath(root, expr)
}

func inferInfernoFHIRDatatype(ft string, val any) string {
	if ft != "" {
		return ft
	}
	switch v := val.(type) {
	case bool:
		return "boolean"
	case int, int64:
		return "integer"
	case float64:
		return "decimal"
	case string:
		return "string"
	case map[string]any:
		if rt, _ := v["resourceType"].(string); rt != "" {
			return rt
		}
		if _, ok := v["reference"]; ok {
			return "Reference"
		}
		if _, ok := v["coding"]; ok {
			return "CodeableConcept"
		}
		if _, ok := v["family"]; ok {
			return "HumanName"
		}
		if _, ok := v["given"]; ok {
			return "HumanName"
		}
		if _, ok := v["line"]; ok {
			return "Address"
		}
		if _, ok := v["city"]; ok {
			return "Address"
		}
		if _, ok := v["postalCode"]; ok {
			return "Address"
		}
		if _, hasVal := v["value"]; hasVal {
			if _, ok := v["unit"]; ok {
				return "Quantity"
			}
			if _, ok := v["comparator"]; ok {
				return "Quantity"
			}
			if _, ok := v["currency"]; ok {
				return "Money"
			}
			if sys, ok := v["system"].(string); ok {
				switch sys {
				case "phone", "fax", "email", "pager", "url", "sms", "other":
					return "ContactPoint"
				}
				if _, okCode := v["code"]; okCode {
					return "Quantity"
				}
				return "Identifier"
			}
			if _, ok := v["code"]; ok {
				return "Quantity"
			}
		}
		if _, ok := v["currency"]; ok {
			return "Money"
		}
		if _, ok := v["start"]; ok {
			return "Period"
		}
		if _, ok := v["end"]; ok {
			return "Period"
		}
		if _, hasSys := v["system"]; hasSys {
			if _, ok := v["code"]; ok {
				return "Coding"
			}
		}
		if _, ok := v["display"]; ok {
			if _, okCode := v["code"]; okCode {
				return "Coding"
			}
			return "Reference"
		}
		if _, ok := v["identifier"]; ok && len(v) <= 3 {
			if _, hasStatus := v["status"]; !hasStatus {
				return "Reference"
			}
		}
		if _, ok := v["url"]; ok {
			return "Extension"
		}
		if _, ok := v["contentType"]; ok {
			return "Attachment"
		}
		if _, ok := v["versionId"]; ok {
			return "Meta"
		}
		if _, ok := v["profile"]; ok {
			return "Meta"
		}
		return "Element"
	}
	return "Element"
}

func isAllDigits(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func splitFHIRPathSegments(expr string) []string {
	var segs []string
	var cur strings.Builder
	depth := 0
	inQuote := byte(0)
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			cur.WriteByte(ch)
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case '(', '[', '{':
			depth++
			cur.WriteByte(ch)
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
		case '.':
			if depth == 0 {
				curTrim := strings.TrimSpace(cur.String())
				if i+1 < len(expr) && expr[i+1] >= '0' && expr[i+1] <= '9' &&
					(isAllDigits(curTrim) || (strings.HasPrefix(curTrim, "@") && !strings.ContainsAny(curTrim, " \t)"))) {
					cur.WriteByte(ch)
					continue
				}
				if s := curTrim; s != "" {
					segs = append(segs, s)
				}
				cur.Reset()
				continue
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		segs = append(segs, s)
	}
	return segs
}
