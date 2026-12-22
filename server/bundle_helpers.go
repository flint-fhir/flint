package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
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

// conditionalMatchID returns the id of the single stored resource matched by a conditional
// POST (ifNoneExist) or conditional PUT (Type?searchParams) entry, so urn:uuid: references to
// that entry resolve to the stored resource instead of an unused or new generated id.
func (s *Server) conditionalMatchID(r *http.Request, tenant, resType, method string, req *bundleEntryRequest) string {
	if s.store == nil || req == nil {
		return ""
	}
	var rawQuery string
	switch method {
	case "POST":
		rawQuery = strings.TrimSpace(req.IfNoneExist)
	case "PUT":
		cleanURL := strings.Trim(req.URL, "/")
		cleanURL = strings.TrimPrefix(cleanURL, "fhir/r4/"+tenant+"/")
		pathPart, qPart, hasQuery := strings.Cut(cleanURL, "?")
		pathPart = strings.Trim(pathPart, "/")
		if hasQuery && strings.TrimSpace(qPart) != "" && pathPart != "" && !strings.Contains(pathPart, "/") {
			rawQuery = strings.TrimSpace(qPart)
		}
	default:
		return ""
	}
	if rawQuery == "" {
		return ""
	}
	params, err := store.ParseIfNoneExist(tenant, resType, rawQuery)
	if err != nil {
		return ""
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if err := validateAndScopeIfNoneExistForPatient(&params, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
			return ""
		}
	}
	params.Count = 2
	found, err := s.store.Search(r.Context(), params)
	if err != nil || found.Total != 1 || len(found.Matches) != 1 {
		return ""
	}
	return found.Matches[0].ResID
}

func (s *Server) buildProtoBundleResponse(bundleType string, entries []map[string]any) ([]byte, error) {
	bundleDesc := fhirutil.BundleDescriptor()
	if bundleDesc == nil {
		return nil, fmt.Errorf("bundle descriptor not available")
	}
	bundleMsg := dynamicpb.NewMessage(bundleDesc)
	enumVal := "TRANSACTION_RESPONSE"
	if strings.EqualFold(bundleType, "batch") {
		enumVal = "BATCH_RESPONSE"
	}
	setProtoEnumWrapper(bundleMsg, "type", enumVal)

	entryFD := bundleDesc.Fields().ByName("entry")
	if entryFD != nil && entryFD.IsList() {
		entryList := bundleMsg.Mutable(entryFD).List()
		for _, entry := range entries {
			entryMsg := entryList.NewElement().Message()
			if fullURL, ok := entry["fullUrl"].(string); ok && fullURL != "" {
				setProtoStringWrapper(entryMsg, "full_url", fullURL)
			}
			if respMap, ok := entry["response"].(map[string]any); ok {
				if respFD := entryMsg.Descriptor().Fields().ByName("response"); respFD != nil && respFD.Kind() == protoreflect.MessageKind {
					respMsg := entryMsg.Mutable(respFD).Message()
					if st, ok := respMap["status"].(string); ok && st != "" {
						setProtoStringWrapper(respMsg, "status", st)
					}
					if loc, ok := respMap["location"].(string); ok && loc != "" {
						setProtoStringWrapper(respMsg, "location", loc)
					}
					if etag, ok := respMap["etag"].(string); ok && etag != "" {
						setProtoStringWrapper(respMsg, "etag", etag)
					}
					if lm, ok := respMap["lastModified"].(string); ok && lm != "" {
						if ts, err := time.Parse(time.RFC3339, lm); err == nil {
							setProtoInstantField(respMsg, "last_modified", ts)
						}
					}
					if outcomeMap, ok := respMap["outcome"].(map[string]any); ok && outcomeMap != nil {
						setContainedResourceFromFHIRMap(respMsg, "outcome", outcomeMap)
					}
				}
			}
			if resMap, ok := entry["resource"].(map[string]any); ok && resMap != nil {
				setContainedResourceFromFHIRMap(entryMsg, "resource", resMap)
			}
			entryList.Append(protoreflect.ValueOfMessage(entryMsg))
		}
	}
	return proto.Marshal(bundleMsg)
}

func setContainedResourceFromFHIRMap(parentMsg protoreflect.Message, fieldName string, resMap map[string]any) bool {
	if parentMsg == nil || resMap == nil {
		return false
	}
	rt, _ := resMap["resourceType"].(string)
	if rt == "" {
		return false
	}
	crField := fhirutil.ContainedResourceFieldByType(rt)
	resFD := parentMsg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if crField == nil || resFD == nil || resFD.Kind() != protoreflect.MessageKind {
		return false
	}
	rawJSON, err := json.Marshal(resMap)
	if err != nil {
		return false
	}
	normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(crField.Message(), rawJSON)
	if err != nil {
		return false
	}
	crMsg := parentMsg.Mutable(resFD).Message()
	typedMsg := crMsg.Mutable(crField).Message()
	unmarshalOpts := protojson.UnmarshalOptions{DiscardUnknown: true}
	return unmarshalOpts.Unmarshal(normJSON, typedMsg.Interface()) == nil
}

func conditionalRefOutcomeCode(status int) string {
	switch status {
	case http.StatusPreconditionFailed:
		return "duplicate"
	case http.StatusForbidden:
		return "forbidden"
	default:
		return "invalid"
	}
}

func bundleEntryMethodPriority(entry bundleEntry) int {
	method := "PUT"
	if entry.Request != nil && entry.Request.Method != "" {
		method = strings.ToUpper(strings.TrimSpace(entry.Request.Method))
	}
	switch method {
	case "DELETE":
		return 1
	case "POST":
		return 2
	case "PUT", "PATCH":
		return 3
	case "GET", "HEAD":
		return 4
	default:
		return 0
	}
}

func (s *Server) buildBundleWriteEntry(preferReturn, tenant, resType, resID string, version int, lastUpdated time.Time, protoBytes []byte, status string) map[string]any {
	respMap := map[string]any{
		"status":   status,
		"location": fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, resID),
	}
	if version > 0 {
		respMap["etag"] = store.FormatETag(version)
	}
	if !lastUpdated.IsZero() {
		respMap["lastModified"] = lastUpdated.UTC().Format(time.RFC3339)
	}
	entryMap := map[string]any{
		"fullUrl":  fmt.Sprintf("%s/%s", resType, resID),
		"response": respMap,
	}
	switch preferReturn {
	case "representation":
		if len(protoBytes) > 0 {
			if resObj, err := s.protoToFHIRMapWithMeta(resType, protoBytes, version, lastUpdated); err == nil {
				entryMap["resource"] = resObj
			}
		}
	case "OperationOutcome":
		respMap["outcome"] = map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": fmt.Sprintf("%s/%s version %d stored", resType, resID, version),
				},
			},
		}
	}
	return entryMap
}

type bundleSubResponseRecorder struct {
	header     http.Header
	body       bytes.Buffer
	statusCode int
}

func (r *bundleSubResponseRecorder) Header() http.Header {
	if r.header == nil {
		r.header = make(http.Header)
	}
	return r.header
}

func (r *bundleSubResponseRecorder) WriteHeader(statusCode int) {
	if r.statusCode == 0 {
		r.statusCode = statusCode
	}
}

func (r *bundleSubResponseRecorder) Write(b []byte) (int, error) {
	if r.statusCode == 0 {
		r.statusCode = http.StatusOK
	}
	return r.body.Write(b)
}

func resolveBundleSubRequestURL(tenant, rawURL, resolvedURL string) (string, int, string) {
	trimmed := strings.TrimSpace(resolvedURL)
	if strings.ContainsAny(trimmed, "\r\n\\") {
		return "", http.StatusBadRequest, fmt.Sprintf("invalid bundle request url %q", rawURL)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Opaque != "" {
		return "", http.StatusBadRequest, fmt.Sprintf("bundle request url %q must be a relative FHIR path", rawURL)
	}
	pathPart, queryPart, hasQuery := strings.Cut(trimmed, "?")
	for _, p := range []string{pathPart, parsed.Path} {
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return "", http.StatusBadRequest, fmt.Sprintf("path traversal is not permitted in bundle request url %q", rawURL)
			}
		}
	}
	cleanPath := path.Clean("/" + pathPart)
	tenantPrefix := "/fhir/r4/" + tenant
	var targetPath string
	if strings.HasPrefix(cleanPath, "/fhir/r4/") || cleanPath == "/fhir/r4" {
		if cleanPath != tenantPrefix && !strings.HasPrefix(cleanPath, tenantPrefix+"/") {
			return "", http.StatusForbidden, fmt.Sprintf("cross-tenant bundle request %q is not permitted for tenant %q", rawURL, tenant)
		}
		targetPath = cleanPath
	} else if cleanPath == "/" {
		targetPath = tenantPrefix
	} else {
		targetPath = tenantPrefix + cleanPath
	}
	if hasQuery {
		return targetPath + "?" + queryPart, 0, ""
	}
	return targetPath, 0, ""
}

func (s *Server) executeBundleGetEntry(r *http.Request, tenant string, entryReq *bundleEntryRequest, urnMap map[string]string) (map[string]any, int) {
	rawURL := ""
	method := http.MethodGet
	if entryReq != nil {
		rawURL = entryReq.URL
		if strings.EqualFold(strings.TrimSpace(entryReq.Method), http.MethodHead) {
			method = http.MethodHead
		}
	}
	resolvedURL := strings.TrimSpace(rawURL)
	for urn, ref := range urnMap {
		if strings.Contains(resolvedURL, urn) {
			resolvedURL = strings.ReplaceAll(resolvedURL, urn, ref)
		}
	}
	targetURL, errStatus, errMsg := resolveBundleSubRequestURL(tenant, rawURL, resolvedURL)
	if errStatus != 0 {
		return bundleErrorResponse(errStatus, errMsg), errStatus
	}
	subReq, err := http.NewRequestWithContext(r.Context(), method, targetURL, nil)
	if err != nil {
		return bundleErrorResponse(http.StatusBadRequest, fmt.Sprintf("invalid %s url %q: %v", method, rawURL, err)), http.StatusBadRequest
	}
	if r.Host != "" {
		subReq.Host = r.Host
	}
	if authHdr := r.Header.Get("Authorization"); authHdr != "" {
		subReq.Header.Set("Authorization", authHdr)
	}
	if entryReq != nil {
		if inm := strings.TrimSpace(entryReq.IfNoneMatch); inm != "" {
			subReq.Header.Set("If-None-Match", inm)
		}
		if ims := strings.TrimSpace(entryReq.IfModifiedSince); ims != "" {
			subReq.Header.Set("If-Modified-Since", ims)
		}
	}

	rec := &bundleSubResponseRecorder{header: make(http.Header)}
	s.authMiddleware(s.fhirRouter()).ServeHTTP(rec, subReq)
	statusCode := rec.statusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}

	respMap := map[string]any{
		"status": fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)),
	}
	if etag := rec.header.Get("ETag"); etag != "" {
		respMap["etag"] = etag
	}
	if lm := rec.header.Get("Last-Modified"); lm != "" {
		respMap["lastModified"] = lm
	}

	entryMap := map[string]any{
		"response": respMap,
	}
	if rec.body.Len() > 0 {
		var bodyObj map[string]any
		if err := json.Unmarshal(rec.body.Bytes(), &bodyObj); err == nil {
			if statusCode >= 400 && bodyObj["resourceType"] == "OperationOutcome" {
				respMap["outcome"] = bodyObj
			} else {
				entryMap["resource"] = bodyObj
				if rt, _ := bodyObj["resourceType"].(string); rt != "" && rt != "Bundle" {
					if id, _ := bodyObj["id"].(string); id != "" {
						entryMap["fullUrl"] = fmt.Sprintf("%s/%s", rt, id)
					}
				}
			}
		}
	}
	return entryMap, statusCode
}

type inBundleIndexedResource struct {
	resType string
	resID   string
	idx     *store.SearchIndexes
}

// resolveConditionalReferencesInJSON resolves FHIR R4 conditional references (§3.1.0.7.2, e.g.
// "reference": "Patient?identifier=http://mrn|123") inside a resource JSON payload to concrete
// "ResourceType/id" references before validation and storage.
func (s *Server) resolveConditionalReferencesInJSON(
	ctx context.Context,
	tenant string,
	rawJSON []byte,
	inBundle []inBundleIndexedResource,
) ([]byte, int, error) {
	if (s.store == nil && len(inBundle) == 0) || !bytes.Contains(rawJSON, []byte("?")) {
		return rawJSON, http.StatusOK, nil
	}
	var root any
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return rawJSON, http.StatusOK, nil
	}
	changed := false
	secCtx, hasSecCtx := auth.FromContext(ctx)

	var walk func(node any) (int, error)
	walk = func(node any) (int, error) {
		switch v := node.(type) {
		case map[string]any:
			if refRaw, ok := v["reference"].(string); ok && strings.Contains(refRaw, "?") {
				trimmed := strings.TrimSpace(refRaw)
				if !strings.HasPrefix(trimmed, "http://") &&
					!strings.HasPrefix(trimmed, "https://") &&
					!strings.HasPrefix(trimmed, "urn:") &&
					!strings.HasPrefix(trimmed, "#") &&
					!strings.HasPrefix(trimmed, "/") {
					targetType, queryStr, hasQ := strings.Cut(trimmed, "?")
					targetType = strings.Trim(targetType, "/")
					if hasQ && targetType != "" && queryStr != "" {
						if _, registered := s.protoRegistry[targetType]; !registered {
							return http.StatusBadRequest, fmt.Errorf("conditional reference target resource type %q is not registered", targetType)
						}
						condParams, err := store.ParseIfNoneExist(tenant, targetType, queryStr)
						if err != nil {
							return http.StatusBadRequest, fmt.Errorf("invalid conditional reference %q: %w", trimmed, err)
						}
						if err := s.expandTerminologySearchParams(ctx, tenant, &condParams); err != nil {
							return http.StatusBadRequest, fmt.Errorf("invalid conditional reference %q: %w", trimmed, err)
						}
						if hasSecCtx && auth.IsPatientRestricted(secCtx) {
							if err := validateAndScopeIfNoneExistForPatient(&condParams, targetType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
								return http.StatusForbidden, err
							}
						}
						var matchedIDs []string
						seenIDs := make(map[string]bool)
						for _, ib := range inBundle {
							if matchesInBundleSearchIndexes(ib, condParams) && !seenIDs[ib.resID] {
								seenIDs[ib.resID] = true
								matchedIDs = append(matchedIDs, ib.resID)
							}
						}
						if s.store != nil {
							condParams.Count = 2
							sr, err := s.store.Search(ctx, condParams)
							if err != nil {
								return http.StatusInternalServerError, fmt.Errorf("conditional reference search failed for %q: %w", trimmed, err)
							}
							for _, m := range sr.Matches {
								if !seenIDs[m.ResID] {
									seenIDs[m.ResID] = true
									matchedIDs = append(matchedIDs, m.ResID)
								}
							}
						}
						if len(matchedIDs) == 0 {
							return http.StatusBadRequest, fmt.Errorf("conditional reference %q matched 0 resources", trimmed)
						}
						if len(matchedIDs) > 1 {
							return http.StatusPreconditionFailed, fmt.Errorf("conditional reference %q matched %d resources (expected 1)", trimmed, len(matchedIDs))
						}
						v["reference"] = targetType + "/" + matchedIDs[0]
						changed = true
					}
				}
			}
			for _, child := range v {
				if st, err := walk(child); err != nil {
					return st, err
				}
			}
		case []any:
			for _, item := range v {
				if st, err := walk(item); err != nil {
					return st, err
				}
			}
		}
		return http.StatusOK, nil
	}

	if st, err := walk(root); err != nil {
		return nil, st, err
	}
	if !changed {
		return rawJSON, http.StatusOK, nil
	}
	marshaled, err := json.Marshal(root)
	if err != nil {
		return rawJSON, http.StatusOK, nil
	}
	return marshaled, http.StatusOK, nil
}

func matchesInBundleSearchIndexes(ib inBundleIndexedResource, condParams store.SearchParams) bool {
	if !strings.EqualFold(ib.resType, condParams.ResType) {
		return false
	}
	if condParams.ID != "" && ib.resID != condParams.ID {
		return false
	}
	if ib.idx == nil {
		return len(condParams.Tokens) == 0 && len(condParams.Strings) == 0 && len(condParams.URIs) == 0 && len(condParams.References) == 0
	}
	for k, rawVal := range condParams.Tokens {
		matched := false
		for _, tok := range ib.idx.Tokens {
			if !strings.EqualFold(tok.SpName, k) {
				continue
			}
			cand := tok.SpValue
			if tok.SpSystem != "" {
				cand = tok.SpSystem + "|" + tok.SpValue
			}
			if auth.TokenValueMatchesConstraint(cand, rawVal) || strings.EqualFold(tok.SpValue, rawVal) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for k, rawVal := range condParams.Strings {
		matched := false
		for _, str := range ib.idx.Strings {
			if strings.EqualFold(str.SpName, k) && strings.HasPrefix(strings.ToLower(str.SpValue), strings.ToLower(rawVal)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for k, rawVal := range condParams.URIs {
		matched := false
		for _, u := range ib.idx.URIs {
			if strings.EqualFold(u.SpName, k) && u.SpValue == rawVal {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for k, rawVal := range condParams.References {
		matched := false
		for _, ref := range ib.idx.References {
			if strings.EqualFold(ref.SpName, k) && (ref.TargetType+"/"+ref.TargetID == rawVal || ref.TargetID == rawVal) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func bundleErrorResponse(status int, message string) map[string]any {
	return map[string]any{
		"response": map[string]any{
			"status": fmt.Sprintf("%d %s", status, http.StatusText(status)),
			"outcome": map[string]any{
				"resourceType": "OperationOutcome",
				"issue": []map[string]any{
					{"severity": "error", "code": "exception", "diagnostics": message},
				},
			},
		},
	}
}
