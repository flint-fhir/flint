package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func newTxRequestParams() txRequestParams {
	return txRequestParams{
		Values:   make(map[string]string),
		Multi:    make(map[string][]string),
		Explicit: make(map[string]bool),
	}
}

func parseVersionOverrides(vals []string) map[string]string {
	if len(vals) == 0 {
		return nil
	}
	m := make(map[string]string, len(vals))
	for _, item := range vals {
		for part := range strings.SplitSeq(item, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if u, v, ok := strings.Cut(part, "|"); ok {
				u = strings.TrimSpace(u)
				v = strings.TrimSpace(v)
				if u != "" && v != "" {
					m[u] = v
				}
			}
		}
	}
	return m
}

func (s *Server) extractTerminologyRequest(r *http.Request, defaultResType string) txRequestParams {
	req := newTxRequestParams()
	if r == nil {
		return req
	}
	if al := strings.TrimSpace(r.Header.Get("Accept-Language")); al != "" {
		req.AcceptLanguage = al
	}
	for k, vals := range r.URL.Query() {
		if len(vals) > 0 {
			req.Explicit[k] = true
			req.Values[k] = strings.TrimSpace(vals[0])
			for _, v := range vals {
				trimmed := strings.TrimSpace(v)
				if trimmed != "" {
					req.Multi[k] = append(req.Multi[k], trimmed)
				}
			}
		}
	}
	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			var root map[string]any
			if isProtoContentType(r) {
				if pm, pErr := s.protoToFHIRMapWithMeta("Parameters", bodyBytes, 0, time.Time{}); pErr == nil {
					if params, ok := pm["parameter"].([]any); ok && len(params) > 0 {
						root = pm
					}
				}
				if root == nil && defaultResType != "" {
					if rm, rErr := s.protoToFHIRMapWithMeta(defaultResType, bodyBytes, 0, time.Time{}); rErr == nil {
						root = rm
					}
				}
			} else if isXMLContentType(r) {
				root, _ = decodeXMLBodyToFHIRMap(bodyBytes)
			} else {
				_ = json.Unmarshal(bodyBytes, &root)
			}
			if root != nil {
				mergeRootIntoTxRequest(&req, root)
			}
		}
	}
	return req
}

func mergeRootIntoTxRequest(req *txRequestParams, root map[string]any) {
	if root == nil {
		return
	}
	rt, _ := root["resourceType"].(string)
	switch rt {
	case "Parameters":
		params, _ := root["parameter"].([]any)
		for _, p := range params {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			name, _ := pm["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			req.Explicit[name] = true
			for _, vk := range []string{"valueUri", "valueCanonical", "valueCode", "valueString", "valueId", "valueUrl"} {
				if sVal, ok := pm[vk].(string); ok {
					trimmed := strings.TrimSpace(sVal)
					req.Values[name] = trimmed
					if trimmed != "" {
						req.Multi[name] = append(req.Multi[name], trimmed)
						if name == "sourceCode" && req.Values["code"] == "" {
							req.Values["code"] = trimmed
						} else if name == "sourceSystem" && req.Values["system"] == "" {
							req.Values["system"] = trimmed
						}
					}
				}
			}
			switch iVal := pm["valueInteger"].(type) {
			case float64:
				sv := strconv.Itoa(int(iVal))
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int:
				sv := strconv.Itoa(iVal)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int64:
				sv := strconv.FormatInt(iVal, 10)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int32:
				sv := strconv.Itoa(int(iVal))
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			}
			if bVal, ok := pm["valueBoolean"].(bool); ok {
				sv := strconv.FormatBool(bVal)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			}
			switch name {
			case "valueSet", "conceptMap", "codeSystem":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.InlineResource = resMap
				}
			case "tx-resource":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.TxResources = append(req.TxResources, resMap)
				}
			case "validation":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.Validations = append(req.Validations, resMap)
				}
			case "coding", "sourceCoding":
				if codingMap, ok := pm["valueCoding"].(map[string]any); ok {
					req.Coding = codingMap
					if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
						req.Values["system"] = sys
					}
					if ver, _ := codingMap["version"].(string); ver != "" && req.Values["version"] == "" {
						req.Values["version"] = ver
					}
					if code, _ := codingMap["code"].(string); code != "" && req.Values["code"] == "" {
						req.Values["code"] = code
					}
					if disp, ok := codingMap["display"].(string); ok && req.Values["display"] == "" {
						req.Values["display"] = disp
					}
				}
			case "codeableConcept", "sourceCodeableConcept":
				if ccMap, ok := pm["valueCodeableConcept"].(map[string]any); ok {
					req.CodeableConcept = ccMap
					if codings, ok := ccMap["coding"].([]any); ok && len(codings) > 0 {
						if codingMap, ok := codings[0].(map[string]any); ok {
							if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
								req.Values["system"] = sys
							}
							if code, _ := codingMap["code"].(string); code != "" && req.Values["code"] == "" {
								req.Values["code"] = code
							}
							if disp, _ := codingMap["display"].(string); disp != "" && req.Values["display"] == "" {
								req.Values["display"] = disp
							}
						}
					}
				}
			case "codingA", "codingB":
				if codingMap, ok := pm["valueCoding"].(map[string]any); ok {
					if name == "codingA" {
						req.CodingA = codingMap
						if code, _ := codingMap["code"].(string); code != "" && req.Values["codeA"] == "" {
							req.Values["codeA"] = code
						}
					} else {
						req.CodingB = codingMap
						if code, _ := codingMap["code"].(string); code != "" && req.Values["codeB"] == "" {
							req.Values["codeB"] = code
						}
					}
					if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
						req.Values["system"] = sys
					}
					if ver, _ := codingMap["version"].(string); ver != "" && req.Values["version"] == "" {
						req.Values["version"] = ver
					}
				}
			}
		}
	case "ValueSet", "ConceptMap", "CodeSystem":
		req.InlineResource = root
	}
}

func (req txRequestParams) evalContext() *txEvalContext {
	dispLang := strings.TrimSpace(req.Values["displayLanguage"])
	if dispLang == "" && req.AcceptLanguage != "" {
		// Parse Accept-Language primary subtag (ignore weights)
		first, _, _ := strings.Cut(req.AcceptLanguage, ",")
		first, _, _ = strings.Cut(first, ";")
		dispLang = strings.TrimSpace(first)
	}
	reqSupps := make([]string, 0, len(req.Multi["useSupplement"])+len(req.Multi["supplement"]))
	for _, s := range req.Multi["useSupplement"] {
		for part := range strings.SplitSeq(s, ",") {
			if t := strings.TrimSpace(part); t != "" {
				reqSupps = appendUniqueString(reqSupps, t)
			}
		}
	}
	for _, s := range req.Multi["supplement"] {
		for part := range strings.SplitSeq(s, ",") {
			if t := strings.TrimSpace(part); t != "" {
				reqSupps = appendUniqueString(reqSupps, t)
			}
		}
	}
	return &txEvalContext{
		TxResources:            req.TxResources,
		SystemVersion:          parseVersionOverrides(req.Multi["system-version"]),
		ForceSystemVersion:     parseVersionOverrides(req.Multi["force-system-version"]),
		CheckSystemVersion:     parseVersionOverrides(req.Multi["check-system-version"]),
		DefaultValueSetVersion: parseVersionOverrides(req.Multi["default-valueset-version"]),
		ValueSetVersion:        strings.TrimSpace(req.Values["valueSetVersion"]),
		DisplayLanguage:        dispLang,
		RequestedSupplements:   reqSupps,
		ContainedVS:            make(map[string]map[string]any),
		VisitedVS:              make(map[string]bool),
		DeclaredProps:          make(map[string]txDeclaredProp),
	}
}

// canonicalSplit splits a FHIR canonical reference ("url|version") into url and version.
func canonicalSplit(u string) (string, string) {
	u = strings.TrimSpace(u)
	if base, ver, ok := strings.Cut(u, "|"); ok {
		return strings.TrimSpace(base), strings.TrimSpace(ver)
	}
	return u, ""
}
