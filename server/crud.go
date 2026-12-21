package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/fhirxml"
	"github.com/flint-fhir/flint/pkg/validation"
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

// handleCreate handles POST /{resourceType} — create a FHIR resource.
// Accepts FHIR JSON (standard flat R4 JSON or google/fhir protojson), converts to proto, stores in Postgres.
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	s.recordTenantFHIRBaseURL(r, tenant)

	md, ok := s.protoRegistry[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	provSpec, err := parseXProvenanceHeader(r)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	// Read request body
	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read body")
		return
	}

	msg := dynamicpb.NewMessage(md)
	if isProtoContentType(r) {
		if len(body) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "empty protobuf request body")
			return
		}
		if err := proto.Unmarshal(body, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
			return
		}
	} else {
		if isXMLContentType(r) {
			decodedJSON, xmlErr := decodeXMLBodyToFHIRJSON(body, resType)
			if xmlErr != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure",
					fmt.Sprintf("invalid FHIR XML: %v", xmlErr))
				return
			}
			body = decodedJSON
		}
		resolvedBody, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, body, nil)
		if refErr != nil {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), refErr.Error())
			return
		}
		body = resolvedBody

		// Validate against FHIR R4 StructureDefinitions and ValueSets if validator configured
		if s.validator != nil {
			outcome := s.validator.ValidateJSON(resType, body)
			if !outcome.IsValid() {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return
			}
		}

		if err := s.validateSubscriptionResourceJSON(resType, body); err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "security", err.Error())
			return
		}
		body = normalizeSubscriptionOnWrite(resType, body)

		// Normalize standard flat HL7 FHIR R4 JSON to google/fhir protojson shape
		normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, body)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}

		// Unmarshal JSON → proto
		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}
	}

	// Extract resource ID from the proto
	resID := extractProtoResourceID(msg)
	if resID == "" {
		// Generate a unique ID if none provided
		resID = generateID()
		setProtoResourceID(msg, resID)
	}

	// Marshal proto → bytes for storage
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception",
			"failed to encode resource")
		return
	}

	s.syncSearchParameterOnWrite(resType, resID, body)

	// Extract search indexes if available
	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		var extractErr error
		idx, extractErr = extractor(tenant, resID, protoBytes)
		if extractErr != nil {
			s.logger.Warn("index extraction failed, storing without indexes",
				"type", resType, "id", resID, "error", extractErr)
		}
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
	}
	setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

	// Enforce patient compartment isolation on incoming resource payload
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
			if !store.IndexesBelongToPatientCompartment(resType, resID, idx, cleanID(secCtx.GetPatientId())) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot create %s outside patient compartment",
						secCtx.GetPatientId(), resType))
				return
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	if refErr := s.verifyWriteReferences(r, tenant, resType, resID, msg, protoBytes, idx, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		writeOperationOutcome(w, statusCode, issueCode, refErr.Error())
		return
	}

	input := store.ResourceInput{
		TenantID:      tenant,
		ResType:       resType,
		ResID:         resID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
		CreateOnly:    true,
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "transient", "persistence store not configured")
		return
	}

	// Evaluate Conditional Create (If-None-Exist header) atomically per FHIR R4 3.1.0.5.1
	if ifNoneExist := strings.TrimSpace(r.Header.Get("If-None-Exist")); ifNoneExist != "" {
		condParams, err := store.ParseIfNoneExist(tenant, resType, ifNoneExist)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
			return
		}
		if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
			if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
		}

		rec, created, err := s.store.ConditionalCreateResource(r.Context(), input, condParams)
		if errors.Is(err, store.ErrPreconditionFailed) {
			writeOperationOutcome(w, http.StatusPreconditionFailed, "duplicate", err.Error())
			return
		}
		if errors.Is(err, store.ErrResourceAlreadyExists) {
			writeOperationOutcome(w, http.StatusConflict, "duplicate", err.Error())
			return
		}
		if err != nil {
			if s.logger != nil {
				s.logger.Error("conditional create", "error", err, "type", resType, "ifNoneExist", ifNoneExist)
			}
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "conditional create failed")
			return
		}
		if created {
			s.publishCDC(r.Context(), automq.Message{
				TenantID:  tenant,
				ResType:   resType,
				ResID:     rec.ResID,
				ProtoData: rec.ResourceProto,
				Op:        "U",
			})
			s.dispatchSubscriptions(r.Context(), tenant, resType, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
			s.recordAutoProvenance(r, w, tenant, resType, rec.ResID, rec.ResVersion, idx, provSpec)
		}
		w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, rec.ResID))
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		s.writeResourceWriteResponse(w, r, status, md, resType, rec.ResID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, body)
		return
	}

	// Store in Postgres (CreateOnly = true ensures POST does not overwrite existing active resources)
	rec, err := s.store.WriteResourceWithMeta(r.Context(), input)
	if errors.Is(err, store.ErrResourceAlreadyExists) {
		writeOperationOutcome(w, http.StatusConflict, "duplicate", err.Error())
		return
	}
	if err != nil {
		if s.logger != nil {
			s.logger.Error("create resource", "error", err, "type", resType, "id", resID)
		}
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to store resource")
		return
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: rec.ResourceProto,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, resID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
	s.recordAutoProvenance(r, w, tenant, resType, resID, rec.ResVersion, idx, provSpec)

	// Return the serialized resource (or Prefer representation/minimal/OperationOutcome) with 201 Created, Location, ETag, and Last-Modified
	w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, resID))
	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	s.writeResourceWriteResponse(w, r, http.StatusCreated, md, resType, resID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, body)
}

func validateAndScopeIfNoneExistForPatient(condParams *store.SearchParams, resType, allowedPatientID, rawPatientID string) error {
	if allowedPatientID == "" {
		return fmt.Errorf("patient-scoped token is missing required patient_id claim")
	}
	if strings.EqualFold(resType, "Patient") {
		if condParams.ID != "" {
			for part := range strings.SplitSeq(condParams.ID, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for patient %s", rawPatientID, trimmed)
				}
			}
		}
		condParams.ID = allowedPatientID
		return nil
	}
	if store.IsPatientCompartmentResourceType(resType) {
		if condParams.References == nil {
			condParams.References = make(map[string]string)
		}
		if pRef := condParams.References["patient"]; pRef != "" {
			for part := range strings.SplitSeq(pRef, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for patient %s", rawPatientID, trimmed)
				}
			}
		}
		if sRef := condParams.References["subject"]; sRef != "" {
			for part := range strings.SplitSeq(sRef, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for subject %s", rawPatientID, trimmed)
				}
			}
		}
		for _, ch := range condParams.Chained {
			if (ch.RefParam == "patient" || ch.RefParam == "subject") && ch.TargetParam == "_id" {
				for part := range strings.SplitSeq(ch.Value, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
						return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for %s._id=%s", rawPatientID, ch.RefParam, trimmed)
					}
				}
			}
		}
		condParams.References["patient"] = "Patient/" + allowedPatientID
		if condParams.References["subject"] != "" {
			condParams.References["subject"] = "Patient/" + allowedPatientID
		}
		return nil
	}
	return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist on non-compartment resource %s", rawPatientID, resType)
}

// handleUpdate handles PUT /{resourceType}/{id} — update or create-on-update a FHIR resource.
// Supports optimistic concurrency control via the If-Match header (returning 412 Precondition Failed on conflict).
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")
	s.recordTenantFHIRBaseURL(r, tenant)

	md, ok := s.protoRegistry[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	provSpec, err := parseXProvenanceHeader(r)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	expectedVersion := 0
	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		v, err := store.ParseETagVersion(ifMatch)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid If-Match header %q", ifMatch))
			return
		}
		expectedVersion = v
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read body")
		return
	}

	msg := dynamicpb.NewMessage(md)
	if isProtoContentType(r) {
		if len(body) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "empty protobuf request body")
			return
		}
		if err := proto.Unmarshal(body, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
			return
		}
	} else {
		if isXMLContentType(r) {
			decodedJSON, xmlErr := decodeXMLBodyToFHIRJSON(body, resType)
			if xmlErr != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure",
					fmt.Sprintf("invalid FHIR XML: %v", xmlErr))
				return
			}
			body = decodedJSON
		}
		resolvedBody, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, body, nil)
		if refErr != nil {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), refErr.Error())
			return
		}
		body = resolvedBody

		if s.validator != nil {
			outcome := s.validator.ValidateJSON(resType, body)
			if !outcome.IsValid() {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return
			}
		}

		if err := s.validateSubscriptionResourceJSON(resType, body); err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "security", err.Error())
			return
		}
		body = normalizeSubscriptionOnWrite(resType, body)

		normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, body)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}

		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}
	}

	bodyID := extractProtoResourceID(msg)
	if bodyID != "" && bodyID != resID {
		writeOperationOutcome(w, http.StatusBadRequest, "invariant",
			fmt.Sprintf("resource id %q in body does not match URL id %q", bodyID, resID))
		return
	}
	if bodyID == "" {
		setProtoResourceID(msg, resID)
	}

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to encode resource")
		return
	}

	s.syncSearchParameterOnWrite(resType, resID, body)

	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		var extractErr error
		idx, extractErr = extractor(tenant, resID, protoBytes)
		if extractErr != nil {
			s.logger.Warn("index extraction failed on update, storing without indexes",
				"type", resType, "id", resID, "error", extractErr)
		}
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
	}
	setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

	// Enforce patient compartment isolation on incoming resource payload
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
			if !store.IndexesBelongToPatientCompartment(resType, resID, idx, cleanID(secCtx.GetPatientId())) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot update %s/%s outside patient compartment",
						secCtx.GetPatientId(), resType, resID))
				return
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	if refErr := s.verifyWriteReferences(r, tenant, resType, resID, msg, protoBytes, idx, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		writeOperationOutcome(w, statusCode, issueCode, refErr.Error())
		return
	}

	rec, err := s.store.WriteResourceWithMeta(r.Context(), store.ResourceInput{
		TenantID:        tenant,
		ResType:         resType,
		ResID:           resID,
		ResourceProto:   protoBytes,
		SearchIndexes:   idx,
		ExpectedVersion: expectedVersion,
	})
	if errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if err != nil {
		s.logger.Error("update resource", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to update resource")
		return
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: protoBytes,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, resID, protoBytes, rec.ResVersion, rec.LastUpdated, idx)
	s.recordAutoProvenance(r, w, tenant, resType, resID, rec.ResVersion, idx, provSpec)

	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	status := http.StatusOK
	if rec.Created {
		w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, resID))
		status = http.StatusCreated
	}
	s.writeResourceWriteResponse(w, r, status, md, resType, resID, rec.ResVersion, rec.LastUpdated, protoBytes, body)
}

// handleDelete handles DELETE /{resourceType}/{id} — soft-delete a FHIR resource.
// Supports optimistic concurrency control via the If-Match header (returning 412 Precondition Failed on conflict).
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	cascade, cascadeErr := parseCascadeDelete(r.URL.Query())
	if cascadeErr != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", cascadeErr.Error())
		return
	}

	expectedVersion := 0
	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		v, err := store.ParseETagVersion(ifMatch)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid If-Match header %q", ifMatch))
			return
		}
		expectedVersion = v
	}

	refMode := s.effectiveReferentialIntegrity(r)
	cascadedCount, refErr := s.enforceInboundDeleteOrCascade(r.Context(), tenant, resType, resID, refMode, cascade, nil)
	if refErr != nil {
		if errors.Is(refErr, errReferentialIntegrityDeleteBlocked) {
			writeOperationOutcome(w, http.StatusConflict, "conflict", refErr.Error())
			return
		}
		if errors.Is(refErr, errForbiddenCompartment) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", refErr.Error())
			return
		}
		s.logger.Error("delete referential integrity check", "error", refErr, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to evaluate referential integrity for delete")
		return
	}

	rec, err := s.store.DeleteResourceWithExpectedVersion(r.Context(), tenant, resType, resID, expectedVersion)
	if errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.logger.Error("delete resource", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to delete resource")
		return
	}
	if rec != nil && rec.ResVersion > 0 {
		s.syncSearchParameterOnDelete(resType, resID)
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		s.publishCDC(r.Context(), automq.Message{
			TenantID: tenant,
			ResType:  resType,
			ResID:    resID,
			Op:       "D",
		})
		s.dispatchSubscriptionDelete(r.Context(), tenant, resType, resID, rec.ResVersion, rec.LastUpdated)
	}
	if parsePreferReturn(r) == "OperationOutcome" {
		diag := fmt.Sprintf("Successfully deleted %s/%s", resType, resID)
		if cascadedCount > 0 {
			diag = fmt.Sprintf("Successfully deleted %s/%s (cascade-deleted %d referencing resource(s))", resType, resID, cascadedCount)
		}
		s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": diag,
				},
			},
		})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleValidate handles POST /{tenant}/{resourceType}/$validate, POST /{tenant}/$validate,
// and GET/POST /{tenant}/{resourceType}/{id}/$validate.
// Validates the target resource against FHIR R4 StructureDefinitions, ValueSets,
// optional $validate mode (create/update/delete), and US Core v6.1.0/v7.0.0 profiles
// without persisting to the database, returning an OperationOutcome (JSON or binary Proto3).
func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	if strings.HasPrefix(resType, "$") {
		resType = ""
	}
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()

	var profiles []string
	for _, p := range q["profile"] {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			profiles = append(profiles, trimmed)
		}
	}
	mode := strings.TrimSpace(q.Get("mode"))

	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeInvalid, "failed to read body")
			return
		}
	}

	var targetMap map[string]any
	var targetJSON []byte

	unwrapValidateParameters := func(rootMap map[string]any) {
		if rootType, _ := rootMap["resourceType"].(string); rootType == "Parameters" {
			foundResourceParam := false
			if params, ok := rootMap["parameter"].([]any); ok {
				for _, p := range params {
					pMap, ok := p.(map[string]any)
					if !ok {
						continue
					}
					pName, _ := pMap["name"].(string)
					switch pName {
					case "resource":
						if resObj, ok := pMap["resource"].(map[string]any); ok {
							targetMap = resObj
							foundResourceParam = true
						}
					case "profile":
						for _, k := range []string{"valueUri", "valueCanonical", "valueString", "valueCode"} {
							if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" {
								profiles = append(profiles, strings.TrimSpace(v))
								break
							}
						}
					case "mode":
						if mode == "" {
							for _, k := range []string{"valueCode", "valueString"} {
								if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" {
									mode = strings.TrimSpace(v)
									break
								}
							}
						}
					}
				}
			}
			if !foundResourceParam {
				if strings.EqualFold(resType, "Parameters") {
					targetMap = rootMap
				} else if resID != "" {
					targetMap = nil
				} else {
					targetMap = rootMap
				}
			}
			return
		}
		targetMap = rootMap
	}

	if isProtoContentType(r) {
		if len(body) > 0 {
			protoType := resType
			if protoType == "" {
				protoType = strings.TrimSpace(q.Get("resourceType"))
			}
			if protoType == "" {
				protoType = strings.TrimSpace(q.Get("type"))
			}
			if protoType == "" {
				protoType = "Parameters"
			}
			md, ok := s.protoRegistry[protoType]
			if !ok {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeNotSupported,
					fmt.Sprintf("unsupported FHIR resourceType %q for $validate", protoType))
				return
			}
			msg := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(body, msg); err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure,
					fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
				return
			}
			rootMap, err := fhirutil.ProtoBytesToFHIRMap(md, protoType, body, 0, time.Time{})
			if err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure,
					fmt.Sprintf("failed to decode FHIR Protobuf wire payload: %v", err))
				return
			}
			if protoType != "Parameters" && len(rootMap) <= 1 {
				if paramMD, ok := s.protoRegistry["Parameters"]; ok {
					if pMap, pErr := fhirutil.ProtoBytesToFHIRMap(paramMD, "Parameters", body, 0, time.Time{}); pErr == nil {
						if params, ok := pMap["parameter"].([]any); ok && len(params) > 0 {
							rootMap = pMap
						}
					}
				}
			} else if protoType == "Parameters" {
				hasNamedParam := false
				if params, ok := rootMap["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							if n, _ := pm["name"].(string); strings.TrimSpace(n) != "" && len(pm) >= 2 {
								hasNamedParam = true
								break
							}
						}
					}
				}
				if !hasNamedParam {
					if patMD, ok := s.protoRegistry["Patient"]; ok {
						if patMap, pErr := fhirutil.ProtoBytesToFHIRMap(patMD, "Patient", body, 0, time.Time{}); pErr == nil && len(patMap) > 1 {
							rootMap = patMap
						}
					}
				}
			}
			unwrapValidateParameters(rootMap)
		}
	} else if isXMLContentType(r) {
		if len(bytes.TrimSpace(body)) > 0 {
			rootMap, xmlErr := fhirxml.UnmarshalFHIRMap(body)
			if xmlErr != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure, fmt.Sprintf("malformed XML: %v", xmlErr))
				return
			}
			unwrapValidateParameters(rootMap)
		}
	} else {
		targetJSON = bytes.TrimSpace(body)
		if len(targetJSON) > 0 {
			var rootMap map[string]any
			if err := json.Unmarshal(targetJSON, &rootMap); err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure, fmt.Sprintf("malformed JSON: %v", err))
				return
			}
			unwrapValidateParameters(rootMap)
		}
	}

	// Instance-level $validate (GET/POST /{tenant}/{resourceType}/{id}/$validate without an inline resource body):
	// load the stored resource from Postgres and validate it against the requested profile/mode.
	if len(targetMap) == 0 && resID != "" && resType != "" {
		if s.store == nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "operational store is not configured")
			return
		}
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			writeValidateErrorOutcome(w, r, http.StatusNotFound, "not-found",
				fmt.Sprintf("%s/%s not found", resType, resID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeValidateErrorOutcome(w, r, http.StatusGone, "deleted",
				fmt.Sprintf("%s/%s has been deleted", resType, resID))
			return
		}
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "failed to read resource for $validate")
			return
		}
		rm, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "failed to decode resource for $validate")
			return
		}
		targetMap = rm
	}

	if len(targetMap) == 0 {
		writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeRequired, "empty request body for $validate")
		return
	}

	if s.validator == nil {
		outcome := validation.NewOutcome()
		writeValidationOutcome(w, r, outcome, http.StatusOK)
		return
	}

	var outcome *validation.Outcome
	if pv, ok := s.validator.(validation.ProfileValidator); ok {
		outcome = pv.ValidateResourceWithProfiles(resType, targetMap, profiles, mode)
	} else {
		outcome = s.validator.ValidateResource(resType, targetMap)
	}

	if resID != "" {
		if bodyID, ok := targetMap["id"].(string); ok && strings.TrimSpace(bodyID) != "" && bodyID != resID {
			outcome.AddError(validation.CodeInvariant,
				fmt.Sprintf("Resource id %q does not match instance endpoint id %q", bodyID, resID),
				resType+".id")
		}
	}

	effectiveType := resType
	if effectiveType == "" {
		effectiveType, _ = targetMap["resourceType"].(string)
	}
	if effectiveType == "Subscription" {
		subBytes := targetJSON
		if len(subBytes) == 0 {
			subBytes, _ = json.Marshal(targetMap)
		}
		if err := s.validateSubscriptionResourceJSON("Subscription", subBytes); err != nil {
			outcome.AddError(validation.CodeValue, err.Error(), "Subscription")
		}
	}

	writeValidationOutcome(w, r, outcome, http.StatusOK)
}

// generateID creates a collision-free unique ID for resources and audit events.
func generateID() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), idSeq.Add(1))
}

// handleReadAuditEvent handles GET /{tenant}/AuditEvent/{id}.
func (s *Server) handleReadAuditEvent(w http.ResponseWriter, r *http.Request) {
	if s.auditRecorder == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "AuditEvent recorder not configured")
		return
	}
	tenant := r.PathValue("tenant")
	auditID := r.PathValue("id")

	rec, err := s.auditRecorder.Read(r.Context(), tenant, auditID)
	if err != nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("AuditEvent/%s not found", auditID))
		return
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if cleanID(rec.AgentPatient) != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot read AuditEvent/%s outside patient compartment",
					secCtx.GetPatientId(), auditID))
			return
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "AuditEvent", audit.ToFHIRResource(*rec))
}

// handleSearchAuditEvents handles GET /{tenant}/AuditEvent?{params}.
func (s *Server) handleSearchAuditEvents(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	q := r.URL.Query()

	params := store.AuditQueryParams{
		TenantID:     tenant,
		Action:       q.Get("action"),
		SubtypeCode:  q.Get("subtype"),
		Outcome:      q.Get("outcome"),
		AgentSubject: q.Get("agent"),
		AgentPatient: q.Get("patient"),
		EntityType:   q.Get("entity-type"),
		EntityID:     q.Get("entity-id"),
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		allowedPatientID := cleanID(secCtx.GetPatientId())
		if params.AgentPatient != "" && cleanID(params.AgentPatient) != allowedPatientID {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot query AuditEvents for patient %s",
					secCtx.GetPatientId(), params.AgentPatient))
			return
		}
		params.AgentPatient = allowedPatientID
	}
	if entityRef := q.Get("entity"); entityRef != "" {
		if parts := strings.SplitN(entityRef, "/", 2); len(parts) == 2 {
			params.EntityType = parts[0]
			params.EntityID = parts[1]
		} else {
			params.EntityID = entityRef
		}
	}
	if v := strings.TrimSpace(q.Get("_count")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _count parameter %q: must be a positive integer", v))
			return
		}
		params.Count = n
	}
	if v := strings.TrimSpace(q.Get("_offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _offset parameter %q: must be a non-negative integer", v))
			return
		}
		params.Offset = n
	}

	var records []store.AuditRecord
	var total int
	if s.auditRecorder != nil {
		var err error
		records, total, err = s.auditRecorder.Query(r.Context(), params)
		if err != nil {
			s.logger.Error("query audit events", "error", err, "tenant", tenant)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query AuditEvents")
			return
		}
	}

	entries := make([]any, 0, len(records))
	for _, rec := range records {
		entries = append(entries, map[string]any{
			"fullUrl":  fmt.Sprintf("AuditEvent/%s", rec.AuditID),
			"resource": audit.ToFHIRResource(rec),
			"search": map[string]any{
				"mode": "match",
			},
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        total,
		"entry":        entries,
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleAuditVerifyIntegrity handles GET/POST /fhir/r4/{tenant}/AuditEvent/$verify-integrity
// per HIPAA 45 CFR §164.312(b) and ONC §170.315(d)(2)/(d)(3) tamper-evident audit log verification.
func (s *Server) handleAuditVerifyIntegrity(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	var records []store.AuditRecord
	var total int
	if s.auditRecorder != nil {
		var err error
		records, total, err = s.auditRecorder.Query(r.Context(), store.AuditQueryParams{
			TenantID: tenant,
			Count:    1000,
		})
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query AuditEvents for integrity verification")
			return
		}
	}

	chainHead, verifiedCount, chainEntries, valid := audit.VerifyAuditChain(records)
	params := []map[string]any{
		{
			"name":         "verified",
			"valueBoolean": valid,
		},
		{
			"name":        "algorithm",
			"valueString": "SHA-256-HASH-CHAIN",
		},
		{
			"name":        "regulatoryStandard",
			"valueString": "HIPAA 45 CFR §164.312(b) / ONC 45 CFR §170.315(d)(2)-(d)(3)",
		},
		{
			"name":         "totalRecords",
			"valueInteger": total,
		},
		{
			"name":         "verifiedCount",
			"valueInteger": verifiedCount,
		},
		{
			"name":        "chainHeadDigest",
			"valueString": chainHead,
		},
	}
	if len(chainEntries) > 0 {
		latest := chainEntries[len(chainEntries)-1]
		if latestID, ok := latest["auditId"].(string); ok && latestID != "" {
			params = append(params, map[string]any{
				"name":        "latestAuditId",
				"valueString": latestID,
			})
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}
