package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handleRead handles GET /{resourceType}/{id} — read a single resource.
func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s not found", resType, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		if rec != nil && rec.ResVersion > 0 {
			w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		}
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s has been deleted", resType, resID))
		return
	}
	if err != nil {
		s.logger.Error("read resource", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal error")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionRead); constrained {
			if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, rec.ResourceProto, constraints) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient granular SMART v2 scope to read %s/%s", resType, resID))
				return
			}
		}
	}

	summary := strings.TrimSpace(r.URL.Query().Get("_summary"))
	var elements []string
	for _, rawEl := range r.URL.Query()["_elements"] {
		for el := range strings.SplitSeq(rawEl, ",") {
			if trimmed := strings.TrimSpace(el); trimmed != "" {
				elements = append(elements, trimmed)
			}
		}
	}
	needsProjection := (summary != "" && summary != "false") || len(elements) > 0

	if okProto, protoCT := wantsProtoResponse(r); okProto && !needsProjection {
		stamped := stampProtoResourceMeta(s.protoRegistry[resType], rec.ResourceProto, resID, rec.ResVersion, rec.LastUpdated)
		w.Header().Set("Content-Type", protoCT)
		w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
		w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
		if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
			return
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(stamped)
		}
		return
	}

	var jsonBytes []byte
	if needsProjection {
		resourceMap, mErr := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if mErr != nil {
			s.logger.Error("proto to map", "error", mErr, "type", resType, "id", resID)
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
		projected := applySummaryOrElements(resourceMap, summary, elements)
		if okProto, _ := wantsProtoResponse(r); okProto {
			w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
			w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
			if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
				return
			}
			s.writeOperationResponse(w, r, http.StatusOK, resType, projected)
			return
		}
		b, mErr := json.Marshal(projected)
		if mErr != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
		jsonBytes = b
	} else {
		if s.tryWriteRawBinary(w, r, resType, rec) {
			return
		}
		jsonBytes, err = s.protoToJSONWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			s.logger.Error("proto to json", "error", err, "type", resType, "id", resID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
	}

	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
		return
	}
	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLFromJSON(w, r, http.StatusOK, jsonBytes) {
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(jsonBytes)
	}
}

func isActiveWebMediaType(mediaType string) bool {
	base, _, _ := strings.Cut(mediaType, ";")
	switch strings.ToLower(strings.TrimSpace(base)) {
	case "text/html", "application/xhtml+xml", "image/svg+xml":
		return true
	default:
		return false
	}
}

// tryWriteRawBinary serves raw decoded Binary bytes when the caller negotiates
// the Binary's native contentType (instead of a FHIR JSON/XML wrapper), applying
// stored-XSS defenses (nosniff, sandbox CSP, and attachment disposition for active web types).
func (s *Server) tryWriteRawBinary(w http.ResponseWriter, r *http.Request, resType string, rec *store.ResourceRecord) bool {
	if !strings.EqualFold(resType, "Binary") {
		return false
	}
	formatParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("_format")))
	acceptHdr := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	wantsFHIRWrapper := strings.Contains(formatParam, "fhir") || strings.Contains(formatParam, "json") || formatParam == "xml" ||
		strings.Contains(acceptHdr, "application/fhir+json") || strings.Contains(acceptHdr, "application/json") || strings.Contains(acceptHdr, "application/fhir+xml")
	if wantsFHIRWrapper || (formatParam == "" && acceptHdr == "") {
		return false
	}
	binMap, mErr := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if mErr != nil {
		return false
	}
	ct, _ := binMap["contentType"].(string)
	dataB64, _ := binMap["data"].(string)
	ctTrim := strings.TrimSpace(ct)
	ctLower := strings.ToLower(ctTrim)
	if ctTrim == "" || dataB64 == "" || strings.ContainsAny(ctTrim, "\r\n") {
		return false
	}
	if formatParam != ctLower && !strings.Contains(acceptHdr, ctLower) && acceptHdr != "*/*" {
		return false
	}
	rawBytes, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(dataB64))
	if decErr != nil {
		return false
	}
	if secRefMap, ok := binMap["securityContext"].(map[string]any); ok {
		if secRef, _ := secRefMap["reference"].(string); strings.TrimSpace(secRef) != "" && !strings.ContainsAny(secRef, "\r\n") {
			w.Header().Set("X-Security-Context", strings.TrimSpace(secRef))
		}
	}
	w.Header().Set("Content-Type", ctTrim)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if isActiveWebMediaType(ctTrim) {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
		return true
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(rawBytes)
	}
	return true
}

// checkConditionalReadNotModified evaluates FHIR R4 §3.1.0.1.1 Conditional Read headers
// (If-None-Match and If-Modified-Since) and writes 304 Not Modified when satisfied.
func checkConditionalReadNotModified(w http.ResponseWriter, r *http.Request, version int, lastUpdated time.Time) bool {
	if r == nil {
		return false
	}
	if inmVals := r.Header.Values("If-None-Match"); len(inmVals) > 0 {
		for _, rawHeader := range inmVals {
			for cand := range strings.SplitSeq(rawHeader, ",") {
				cand = strings.TrimSpace(cand)
				if cand == "" {
					continue
				}
				if cand == "*" {
					w.WriteHeader(http.StatusNotModified)
					return true
				}
				if v, err := store.ParseETagVersion(cand); err == nil && v == version {
					w.WriteHeader(http.StatusNotModified)
					return true
				}
			}
		}
		return false
	}

	if ims := strings.TrimSpace(r.Header.Get("If-Modified-Since")); ims != "" && !lastUpdated.IsZero() {
		imsTime, ok := parseConditionalReadTime(ims)
		if ok {
			resUTC := lastUpdated.UTC()
			imsUTC := imsTime.UTC()
			if imsUTC.Nanosecond() == 0 {
				resUTC = resUTC.Truncate(time.Second)
			}
			if !resUTC.After(imsUTC) {
				w.WriteHeader(http.StatusNotModified)
				return true
			}
		}
	}
	return false
}

func parseConditionalReadTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := http.ParseTime(raw); err == nil {
		return t, true
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, time.RFC1123Z, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// handleVRead handles GET /{resourceType}/{id}/_history/{vid} — read a specific historical version.
func (s *Server) handleVRead(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")
	vidStr := r.PathValue("vid")

	version, err := strconv.Atoi(vidStr)
	if err != nil || version <= 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("invalid version id %q", vidStr))
		return
	}

	rec, err := s.store.ReadResourceVersion(r.Context(), tenant, resType, resID, version)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s/_history/%d not found", resType, resID, version))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		if rec != nil && rec.ResVersion > 0 {
			w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		}
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s/_history/%d was a deletion", resType, resID, version))
		return
	}
	if err != nil {
		s.logger.Error("vread resource", "error", err, "type", resType, "id", resID, "version", version)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal error")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionRead); constrained {
			if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, rec.ResourceProto, constraints) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient granular SMART v2 scope to vread %s/%s/_history/%d", resType, resID, version))
				return
			}
		}
	}

	summary := strings.TrimSpace(r.URL.Query().Get("_summary"))
	var elements []string
	for _, rawEl := range r.URL.Query()["_elements"] {
		for el := range strings.SplitSeq(rawEl, ",") {
			if trimmed := strings.TrimSpace(el); trimmed != "" {
				elements = append(elements, trimmed)
			}
		}
	}
	needsProjection := (summary != "" && summary != "false") || len(elements) > 0

	if okProto, protoCT := wantsProtoResponse(r); okProto && !needsProjection {
		stamped := stampProtoResourceMeta(s.protoRegistry[resType], rec.ResourceProto, resID, rec.ResVersion, rec.LastUpdated)
		w.Header().Set("Content-Type", protoCT)
		w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
		w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
		if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
			return
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(stamped)
		}
		return
	}

	var jsonBytes []byte
	if needsProjection {
		resourceMap, mErr := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if mErr != nil {
			s.logger.Error("proto to map in vread", "error", mErr, "type", resType, "id", resID, "version", version)
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
		projected := applySummaryOrElements(resourceMap, summary, elements)
		if okProto, _ := wantsProtoResponse(r); okProto {
			w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
			w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
			if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
				return
			}
			s.writeOperationResponse(w, r, http.StatusOK, resType, projected)
			return
		}
		b, mErr := json.Marshal(projected)
		if mErr != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
		jsonBytes = b
	} else {
		if s.tryWriteRawBinary(w, r, resType, rec) {
			return
		}
		jsonBytes, err = s.protoToJSONWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			s.logger.Error("proto to json in vread", "error", err, "type", resType, "id", resID, "version", version)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "serialization error")
			return
		}
	}

	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	if checkConditionalReadNotModified(w, r, rec.ResVersion, rec.LastUpdated) {
		return
	}
	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLFromJSON(w, r, http.StatusOK, jsonBytes) {
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(jsonBytes)
	}
}

// handleInstanceHistory handles GET /{resourceType}/{id}/_history, GET /{resourceType}/_history,
// and GET /_history — list resource versions as a history Bundle.
func (s *Server) handleInstanceHistory(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")
	q := r.URL.Query()

	count := 100
	offset := 0
	var since *time.Time
	var atOps []store.DateOp
	var listIDs []string
	summary := strings.TrimSpace(q.Get("_summary"))
	switch summary {
	case "", "true", "text", "data", "count", "false":
	default:
		writeOperationOutcome(w, http.StatusBadRequest, "invalid",
			fmt.Sprintf("invalid _summary parameter %q: expected true, text, data, count, or false", summary))
		return
	}
	var elements []string
	for _, rawEl := range q["_elements"] {
		for el := range strings.SplitSeq(rawEl, ",") {
			if trimmed := strings.TrimSpace(el); trimmed != "" {
				elements = append(elements, trimmed)
			}
		}
	}

	if v := strings.TrimSpace(q.Get("_count")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _count parameter %q: must be a positive integer", v))
			return
		}
		count = n
	}
	if v := strings.TrimSpace(q.Get("_offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _offset parameter %q: must be a non-negative integer", v))
			return
		}
		offset = n
	}
	if sinceRaw := strings.TrimSpace(q.Get("_since")); sinceRaw != "" {
		dOp, err := store.ParseDateOp(sinceRaw)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _since parameter %q: %v", sinceRaw, err))
			return
		}
		t := dOp.Value
		since = &t
	}
	for _, rawAt := range q["_at"] {
		for part := range strings.SplitSeq(rawAt, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			dOp, err := store.ParseDateOp(trimmed)
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("invalid _at parameter %q: %v", trimmed, err))
				return
			}
			atOps = append(atOps, dOp)
		}
	}
	for _, rawList := range q["_list"] {
		if trimmed := strings.TrimSpace(rawList); trimmed != "" {
			listIDs = append(listIDs, trimmed)
		}
	}

	if len(listIDs) > 0 {
		if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
			if !auth.Allows(secCtx, "List", auth.ActionRead) && !auth.Allows(secCtx, "List", auth.ActionSearch) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					"insufficient scope for _list history filter (requires List read/search scope)")
				return
			}
		}
	}

	records, total, err := s.store.ListHistoryWithParams(r.Context(), store.HistoryParams{
		TenantID: tenant,
		ResType:  resType,
		ResID:    resID,
		Since:    since,
		At:       atOps,
		List:     listIDs,
		Limit:    count,
		Offset:   offset,
	})
	if err != nil {
		s.logger.Error("list resource history", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query resource history")
		return
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if resID != "" {
			if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionRead); constrained {
				for _, rec := range records {
					if !rec.IsDeleted && len(rec.ResourceProto) > 0 && !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, rec.ResourceProto, constraints) {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("insufficient granular SMART v2 scope to read history of %s/%s", resType, resID))
						return
					}
				}
			}
		} else {
			patientRestricted := auth.IsPatientRestricted(secCtx)
			allowedPatientID := cleanID(secCtx.GetPatientId())
			filtered := make([]store.ResourceRecord, 0, len(records))
			for _, rec := range records {
				rt := rec.ResType
				if rt == "" {
					rt = resType
				}
				if !s.resourceAllowedByGranularScope(secCtx, tenant, rt, rec.ResID, rec.ResourceProto) {
					continue
				}
				if patientRestricted {
					if strings.EqualFold(rt, "Patient") {
						if cleanID(rec.ResID) != allowedPatientID {
							continue
						}
					} else if store.IsPatientCompartmentResourceType(rt) {
						if extractor, ok := s.extractors[rt]; ok && len(rec.ResourceProto) > 0 {
							idx, err := extractor(tenant, rec.ResID, rec.ResourceProto)
							if err != nil || !store.IndexesBelongToPatientCompartment(rt, rec.ResID, idx, allowedPatientID) {
								continue
							}
						} else if s.store != nil {
							belongs, err := s.store.BelongsToPatientCompartment(r.Context(), tenant, rt, rec.ResID, allowedPatientID)
							if err != nil || !belongs {
								continue
							}
						}
					} else {
						continue
					}
				}
				filtered = append(filtered, rec)
			}
			removed := len(records) - len(filtered)
			records = filtered
			if removed > 0 {
				total = max(len(records), total-removed)
			}
		}
	}

	baseURL := requestBaseURL(r) + s.externalRequestPath(r)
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
	if summary != "count" {
		if len(records) > 0 && offset+len(records) < total {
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
	}

	needsProjection := (summary != "" && summary != "false" && summary != "count") || len(elements) > 0
	if okProto, protoCT := wantsProtoResponse(r); okProto && !needsProjection {
		if protoBundleBytes, err := s.buildProtoHistoryBundle(resType, resID, records, total, links, summary); err == nil {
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
		"type":         "history",
		"total":        total,
		"link":         links,
	}

	if summary != "count" {
		entries := make([]any, 0, len(records))
		for _, rec := range records {
			rt := rec.ResType
			if rt == "" {
				rt = resType
			}
			rid := rec.ResID
			if rid == "" {
				rid = resID
			}
			method := "PUT"
			status := "200 OK"
			if rec.IsDeleted {
				method = "DELETE"
				status = "204 No Content"
			} else if rec.ResVersion == 1 {
				method = "POST"
				status = "201 Created"
			}

			entry := map[string]any{
				"fullUrl": s.bundleEntryFullURL(r, tenant, rt, rid),
				"request": map[string]any{
					"method": method,
					"url":    fmt.Sprintf("%s/%s", rt, rid),
				},
				"response": map[string]any{
					"status":       status,
					"location":     fmt.Sprintf("%s/%s/_history/%d", rt, rid, rec.ResVersion),
					"etag":         store.FormatETag(rec.ResVersion),
					"lastModified": rec.LastUpdated.UTC().Format(time.RFC3339),
				},
			}

			if !rec.IsDeleted && len(rec.ResourceProto) > 0 {
				if resourceMap, err := s.protoToFHIRMapWithMeta(rt, rec.ResourceProto, rec.ResVersion, rec.LastUpdated); err == nil {
					if needsProjection {
						resourceMap = applySummaryOrElements(resourceMap, summary, elements)
					}
					entry["resource"] = resourceMap
				}
			}

			entries = append(entries, entry)
		}
		bundle["entry"] = entries
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
