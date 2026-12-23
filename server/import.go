package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/fhirkit/stream"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

const maxStoredImportJobs = 1000

type importJob struct {
	ID              string
	Tenant          string
	RequestURL      string
	TransactionTime time.Time
	Status          string // "in-progress", "completed", "error"
	ImportedCount   int
	CountsByType    map[string]int
	Errors          []string
}

type importSourceBlock struct {
	ResourceType string
	NDJSON       string
	SourceURL    string
}

// isDelimitedProtoContentType returns true for length-delimited Protobuf $import streams:
// application/x-protobuf-delimited or application/fhir+protobuf|application/x-protobuf; framing=delimited.
func isDelimitedProtoContentType(r *http.Request) bool {
	if r == nil {
		return false
	}
	raw := strings.TrimSpace(r.Header.Get("Content-Type"))
	if raw == "" {
		return false
	}
	mediaType, params, err := mime.ParseMediaType(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(mediaType) {
	case "application/x-protobuf-delimited":
		return true
	case "application/fhir+protobuf", "application/x-protobuf", "application/protobuf":
		return strings.EqualFold(strings.TrimSpace(params["framing"]), "delimited")
	default:
		return false
	}
}

// handleBulkImport handles POST /fhir/r4/{tenant}/$import — HL7 Bulk Data Access NDJSON & delimited Proto3 import.
// Accepts a FHIR Parameters resource, raw application/fhir+ndjson stream, single Bundle protobuf,
// or varint-delimited ContainedResource stream (application/fhir+protobuf; framing=delimited).
// Supports both synchronous 200 OK OperationOutcome and Prefer: respond-async 202 Accepted job polling.
func (s *Server) handleBulkImport(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			"patient-scoped tokens cannot invoke system-level $import")
		return
	}

	if isDelimitedProtoContentType(r) {
		s.handleBulkImportDelimitedProto(w, r, tenant, secCtx)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 50*1024*1024)) // 50MB max
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $import request body")
		return
	}
	trimmedBody := body
	if !isProtoContentType(r) {
		trimmedBody = bytes.TrimSpace(body)
	}
	if len(trimmedBody) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "empty request body for $import")
		return
	}

	blocks, err := s.parseBulkImportBlocks(r.Context(), r.Header.Get("Content-Type"), trimmedBody)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if len(blocks) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "no NDJSON input blocks found in $import request")
		return
	}

	importedCount := 0
	countsByType := make(map[string]int)
	var importErrs []string

	for blockIdx, blk := range blocks {
		scanner := bufio.NewScanner(strings.NewReader(blk.NDJSON))
		scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			resType, _, err := s.importSingleNDJSONResource(r.Context(), tenant, blk.ResourceType, []byte(line), secCtx)
			if err != nil {
				importErrs = append(importErrs, fmt.Sprintf("input[%d] line %d: %v", blockIdx, lineNum, err))
				continue
			}
			importedCount++
			countsByType[resType]++
		}
		if err := scanner.Err(); err != nil {
			importErrs = append(importErrs, fmt.Sprintf("input[%d] read error: %v", blockIdx, err))
		}
	}

	s.finalizeBulkImportResponse(w, r, tenant, importedCount, countsByType, importErrs)
}

func (s *Server) handleBulkImportDelimitedProto(w http.ResponseWriter, r *http.Request, tenant string, secCtx *auth.SecurityContext) {
	reader := stream.NewProtoDelimReader(io.LimitReader(r.Body, 50*1024*1024), 10*1024*1024)
	importedCount := 0
	countsByType := make(map[string]int)
	var importErrs []string
	frameNum := 0

	for {
		resType, protoBytes, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		frameNum++
		if err != nil {
			importErrs = append(importErrs, fmt.Sprintf("frame %d: %v", frameNum, err))
			break
		}
		rt, _, impErr := s.importSingleProtoResource(r.Context(), tenant, resType, protoBytes, secCtx)
		if impErr != nil {
			importErrs = append(importErrs, fmt.Sprintf("frame %d (%s): %v", frameNum, resType, impErr))
			continue
		}
		importedCount++
		countsByType[rt]++
	}

	if frameNum == 0 && len(importErrs) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "empty request body for $import")
		return
	}

	s.finalizeBulkImportResponse(w, r, tenant, importedCount, countsByType, importErrs)
}

func (s *Server) finalizeBulkImportResponse(w http.ResponseWriter, r *http.Request, tenant string, importedCount int, countsByType map[string]int, importErrs []string) {

	if isAsyncPrefer(r) {
		jobID := fmt.Sprintf("imp-%s", generateID())
		baseURL := requestBaseURL(r)
		reqURL := baseURL + r.URL.RequestURI()
		status := "completed"
		if importedCount == 0 && len(importErrs) > 0 {
			status = "error"
		}
		job := &importJob{
			ID:              jobID,
			Tenant:          tenant,
			RequestURL:      reqURL,
			TransactionTime: time.Now().UTC(),
			Status:          status,
			ImportedCount:   importedCount,
			CountsByType:    countsByType,
			Errors:          importErrs,
		}
		if s.store != nil {
			if rawJob, mErr := json.Marshal(job); mErr == nil {
				exp := time.Now().UTC().Add(24 * time.Hour)
				_, _ = s.store.PutClusterState(r.Context(), store.ClusterStateRecord{
					Namespace: "import_job",
					Key:       jobID,
					TenantID:  tenant,
					Value:     rawJob,
					ExpiresAt: &exp,
				})
			}
		} else {
			s.importMu.Lock()
			if s.importJobs == nil {
				s.importJobs = make(map[string]*importJob)
			}
			if len(s.importJobs) >= maxStoredImportJobs {
				var oldestID string
				var oldestTime time.Time
				for id, j := range s.importJobs {
					if oldestID == "" || j.TransactionTime.Before(oldestTime) {
						oldestID = id
						oldestTime = j.TransactionTime
					}
				}
				if oldestID != "" {
					delete(s.importJobs, oldestID)
				}
			}
			s.importJobs[jobID] = job
			s.importMu.Unlock()
		}

		pollURL := fmt.Sprintf("%s/fhir/r4/%s/$import-poll/%s", baseURL, tenant, jobID)
		w.Header().Set("Content-Location", pollURL)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if importedCount == 0 && len(importErrs) > 0 {
		outcome := validation.NewOutcome()
		for _, msg := range importErrs {
			outcome.AddError(validation.CodeInvalid, msg, "$import")
		}
		outcome.WriteHTTP(w, http.StatusBadRequest)
		return
	}

	issues := []map[string]any{
		{
			"severity":    "information",
			"code":        "informational",
			"diagnostics": fmt.Sprintf("Successfully imported %d FHIR resource(s) via $import", importedCount),
		},
	}
	for _, msg := range importErrs {
		issues = append(issues, map[string]any{
			"severity":    "warning",
			"code":        "processing",
			"diagnostics": msg,
		})
	}
	s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
		"resourceType": "OperationOutcome",
		"issue":        issues,
	})
}

// handleImportPoll handles GET /fhir/r4/{tenant}/$import-poll/{jobId}.
func (s *Server) handleImportPoll(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	jobID := r.PathValue("jobId")

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot poll system $import job")
		return
	}

	var job *importJob
	if s.store != nil {
		if rec, found, err := s.store.GetClusterState(r.Context(), "import_job", jobID); err == nil && found && rec != nil {
			var parsed importJob
			if json.Unmarshal(rec.Value, &parsed) == nil {
				job = &parsed
			}
		}
	} else {
		s.importMu.RLock()
		if s.importJobs != nil {
			job = s.importJobs[jobID]
		}
		s.importMu.RUnlock()
	}

	if job == nil || job.Tenant != tenant {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("import job %q not found", jobID))
		return
	}

	types := make([]string, 0, len(job.CountsByType))
	for rt := range job.CountsByType {
		types = append(types, rt)
	}
	sort.Strings(types)

	outputs := make([]map[string]any, 0, len(types))
	for _, rt := range types {
		outputs = append(outputs, map[string]any{
			"type":  rt,
			"count": job.CountsByType[rt],
		})
	}
	errs := make([]map[string]any, 0, len(job.Errors))
	for _, msg := range job.Errors {
		errs = append(errs, map[string]any{
			"type":        "OperationOutcome",
			"diagnostics": msg,
		})
	}

	manifest := map[string]any{
		"transactionTime": job.TransactionTime.UTC().Format(time.RFC3339),
		"request":         job.RequestURL,
		"status":          job.Status,
		"importedCount":   job.ImportedCount,
		"output":          outputs,
		"error":           errs,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(manifest)
}

// handleImportCancel handles DELETE /fhir/r4/{tenant}/$import-poll/{jobId}.
func (s *Server) handleImportCancel(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	jobID := r.PathValue("jobId")

	var found bool
	if s.store != nil {
		if rec, ok, err := s.store.GetClusterState(r.Context(), "import_job", jobID); err == nil && ok && rec != nil && rec.TenantID == tenant {
			found, _ = s.store.DeleteClusterState(r.Context(), "import_job", jobID)
		}
	} else {
		s.importMu.Lock()
		if s.importJobs != nil {
			if job, ok := s.importJobs[jobID]; ok && job.Tenant == tenant {
				delete(s.importJobs, jobID)
				found = true
			}
		}
		s.importMu.Unlock()
	}

	if !found {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("import job %q not found", jobID))
		return
	}

	s.writeOperationResponse(w, r, http.StatusAccepted, "OperationOutcome", map[string]any{
		"resourceType": "OperationOutcome",
		"issue": []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": fmt.Sprintf("Import job %s cancelled and removed", jobID),
			},
		},
	})
}

func isAsyncPrefer(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, h := range r.Header.Values("Prefer") {
		if strings.Contains(strings.ToLower(h), "respond-async") {
			return true
		}
	}
	return false
}

func extractParameterString(pm map[string]any) string {
	for _, k := range []string{"valueString", "valueCode", "valueUri", "valueUrl", "valueId", "valueCanonical", "valueMarkdown"} {
		if sVal, ok := pm[k].(string); ok && sVal != "" {
			return sVal
		}
	}
	if fVal, ok := pm["valueInteger"].(float64); ok {
		return strconv.Itoa(int(fVal))
	}
	return ""
}

func isSupportedNDJSONFormat(f string) bool {
	lower := strings.ToLower(strings.TrimSpace(f))
	switch lower {
	case "application/fhir+ndjson", "application/ndjson", "ndjson", "application/x-ndjson":
		return true
	default:
		return false
	}
}
