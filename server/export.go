package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

const maxStoredExportJobs = 256

type exportJob struct {
	ID         string
	TenantID   string
	PatientID  string
	CreatedAt  time.Time
	RequestURL string
	TypesOrder []string
	Files      map[string][]byte // resourceType -> NDJSON bytes
	Counts     map[string]int    // resourceType -> line count
	Combined   []byte            // optional combined NDJSON
	Status     string            // "in-progress", "completed", "failed"
	Err        string
	done       chan struct{}
	cancel     context.CancelFunc
}

func (s *Server) cancelAllExportJobs() {
	s.exportMu.RLock()
	cancels := make([]context.CancelFunc, 0, len(s.exportJobs))
	for _, job := range s.exportJobs {
		if job != nil && job.cancel != nil {
			cancels = append(cancels, job.cancel)
		}
	}
	s.exportMu.RUnlock()
	for _, c := range cancels {
		c()
	}
}

func (s *Server) storeExportJob(job *exportJob) {
	if s.store != nil && job != nil {
		status := job.Status
		if status == "" {
			status = "completed"
		}
		_ = s.store.SaveExportJob(context.Background(), store.ExportJobRecord{
			ID:         job.ID,
			TenantID:   job.TenantID,
			PatientID:  job.PatientID,
			Status:     status,
			Err:        job.Err,
			CreatedAt:  job.CreatedAt,
			RequestURL: job.RequestURL,
			TypesOrder: job.TypesOrder,
			Files:      job.Files,
			Counts:     job.Counts,
			Combined:   nil, // Per-type files are already stored in Files; avoid 2x storage bloat in Postgres
		})
	}
	s.exportMu.Lock()
	defer s.exportMu.Unlock()
	if s.exportJobs == nil {
		s.exportJobs = make(map[string]*exportJob)
	}
	if _, exists := s.exportJobs[job.ID]; !exists && len(s.exportJobs) >= maxStoredExportJobs {
		var oldestID string
		var oldestTime time.Time
		for id, j := range s.exportJobs {
			if oldestID == "" || j.CreatedAt.Before(oldestTime) {
				oldestID = id
				oldestTime = j.CreatedAt
			}
		}
		if oldestID != "" {
			delete(s.exportJobs, oldestID)
		}
	}
	s.exportJobs[job.ID] = job
}

func (s *Server) getExportJob(tenant, jobID string) *exportJob {
	s.exportMu.RLock()
	if s.exportJobs != nil {
		if job, ok := s.exportJobs[jobID]; ok && job.TenantID == tenant {
			s.exportMu.RUnlock()
			return job
		}
	}
	s.exportMu.RUnlock()

	if s.store != nil {
		if rec, err := s.store.GetExportJob(context.Background(), tenant, jobID); err == nil && rec != nil {
			status := rec.Status
			if status == "" || status == "complete" {
				status = "completed"
			}
			return &exportJob{
				ID:         rec.ID,
				TenantID:   rec.TenantID,
				PatientID:  rec.PatientID,
				Status:     status,
				Err:        rec.Err,
				CreatedAt:  rec.CreatedAt,
				RequestURL: rec.RequestURL,
				TypesOrder: rec.TypesOrder,
				Files:      rec.Files,
				Counts:     rec.Counts,
				Combined:   rec.Combined,
			}
		}
		// When s.store != nil, the store is authoritative so a job deleted on another replica returns nil.
		return nil
	}
	return nil
}

func (s *Server) getLocalOrStoreExportJob(tenant, jobID string) *exportJob {
	if s.store != nil {
		s.exportMu.RLock()
		var local *exportJob
		if s.exportJobs != nil {
			if j, ok := s.exportJobs[jobID]; ok && j.TenantID == tenant {
				local = j
			}
		}
		s.exportMu.RUnlock()

		rec, err := s.store.GetExportJob(context.Background(), tenant, jobID)
		if err != nil || rec == nil {
			return nil
		}
		if local != nil {
			return local
		}
		status := rec.Status
		if status == "" || status == "complete" {
			status = "completed"
		}
		return &exportJob{
			ID:         rec.ID,
			TenantID:   rec.TenantID,
			PatientID:  rec.PatientID,
			Status:     status,
			Err:        rec.Err,
			CreatedAt:  rec.CreatedAt,
			RequestURL: rec.RequestURL,
			TypesOrder: rec.TypesOrder,
			Files:      rec.Files,
			Counts:     rec.Counts,
			Combined:   rec.Combined,
		}
	}
	return s.getExportJob(tenant, jobID)
}

func (s *Server) deleteExportJob(tenant, jobID string) bool {
	deletedDB := false
	if s.store != nil {
		deletedDB, _ = s.store.DeleteExportJob(context.Background(), tenant, jobID)
	}
	if artifactStore := s.ExportArtifactStore(); artifactStore != nil {
		_ = artifactStore.DeleteJob(context.Background(), tenant, jobID)
	}
	s.exportMu.Lock()
	defer s.exportMu.Unlock()
	if s.exportJobs == nil {
		return deletedDB
	}
	job, ok := s.exportJobs[jobID]
	if !ok || job.TenantID != tenant {
		return deletedDB
	}
	delete(s.exportJobs, jobID)
	return true
}

func isProtoExportFormat(raw string) (bool, string) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.Index(v, ";"); idx != -1 {
		v = strings.TrimSpace(v[:idx])
	}
	switch v {
	case "application/x-protobuf", "application/protobuf":
		return true, "application/x-protobuf"
	case "application/fhir+protobuf", "application/fhir+proto":
		return true, "application/fhir+protobuf"
	default:
		return false, ""
	}
}

func isValidNDJSONFormat(raw string) bool {
	if okProto, _ := isProtoExportFormat(raw); okProto {
		return true
	}
	v := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.Index(v, ";"); idx != -1 {
		v = strings.TrimSpace(v[:idx])
	}
	switch v {
	case "", "application/fhir+ndjson", "application/ndjson", "ndjson":
		return true
	default:
		return false
	}
}

func requestBaseURL(r *http.Request) string {
	if r == nil || r.Host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) authorizedExportResourceTypes(secCtx *auth.SecurityContext) []string {
	types := make([]string, 0, len(s.protoRegistry))
	for rt := range s.protoRegistry {
		if auth.Allows(secCtx, rt, auth.ActionRead) || auth.Allows(secCtx, rt, auth.ActionSearch) {
			types = append(types, rt)
		}
	}
	sort.Strings(types)
	return types
}

// handleExportPoll handles GET /fhir/r4/{tenant}/$export-poll/{jobId}.
func (s *Server) handleExportPoll(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	jobID := r.PathValue("jobId")

	job := s.getLocalOrStoreExportJob(tenant, jobID)
	if job == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("export job %s not found", jobID))
		return
	}

	if job.done != nil {
		if strings.EqualFold(r.URL.Query().Get("_nowait"), "true") {
			select {
			case <-job.done:
			default:
				w.Header().Set("X-Progress", "in-progress")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusAccepted)
				return
			}
		} else {
			select {
			case <-job.done:
			case <-time.After(2 * time.Second):
				w.Header().Set("X-Progress", "in-progress")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusAccepted)
				return
			}
		}
	} else if job.Status == "in-progress" {
		if strings.EqualFold(r.URL.Query().Get("_nowait"), "true") {
			w.Header().Set("X-Progress", "in-progress")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusAccepted)
			return
		}
		deadline := time.Now().Add(2 * time.Second)
		for job != nil && job.Status == "in-progress" && time.Now().Before(deadline) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(15 * time.Millisecond):
			}
			job = s.getLocalOrStoreExportJob(tenant, jobID)
		}
		if job == nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("export job %s not found", jobID))
			return
		}
		if job.Status == "in-progress" {
			w.Header().Set("X-Progress", "in-progress")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}

	if !s.authorizeExportJobAccess(w, r, job, "") {
		return
	}

	if job.PatientID != "" {
		setAuditPatientID(r.Context(), job.PatientID)
	}

	if job.Status == "failed" {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception",
			fmt.Sprintf("bulk export job %s failed: %s", jobID, job.Err))
		return
	}

	s.writeExportManifest(w, r, job)
}

// handleExportCancel handles DELETE /fhir/r4/{tenant}/$export-poll/{jobId}.
func (s *Server) handleExportCancel(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	jobID := r.PathValue("jobId")

	job := s.getLocalOrStoreExportJob(tenant, jobID)
	if job == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("export job %s not found", jobID))
		return
	}
	if !s.authorizeExportJobAccess(w, r, job, "") {
		return
	}

	if job.cancel != nil {
		job.cancel()
	}
	if job.done != nil {
		select {
		case <-job.done:
		case <-time.After(500 * time.Millisecond):
		}
	}

	if job.PatientID != "" {
		setAuditPatientID(r.Context(), job.PatientID)
	}

	s.deleteExportJob(tenant, jobID)
	w.WriteHeader(http.StatusAccepted)
}

// handleExportFile handles GET /fhir/r4/{tenant}/$export-file/{jobId}/{fileName}.
func (s *Server) handleExportFile(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	jobID := r.PathValue("jobId")
	fileName := r.PathValue("fileName")

	job := s.getLocalOrStoreExportJob(tenant, jobID)
	if job == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("export job %s not found", jobID))
		return
	}
	if job.done != nil {
		select {
		case <-job.done:
		case <-time.After(2 * time.Second):
			w.Header().Set("X-Progress", "in-progress")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusAccepted)
			return
		}
	} else if job.Status == "in-progress" {
		if strings.EqualFold(r.URL.Query().Get("_nowait"), "true") {
			w.Header().Set("X-Progress", "in-progress")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusAccepted)
			return
		}
		deadline := time.Now().Add(2 * time.Second)
		for job != nil && job.Status == "in-progress" && time.Now().Before(deadline) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(15 * time.Millisecond):
			}
			job = s.getLocalOrStoreExportJob(tenant, jobID)
		}
		if job == nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("export job %s not found", jobID))
			return
		}
		if job.Status == "in-progress" {
			w.Header().Set("X-Progress", "in-progress")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}

	isProto := strings.HasSuffix(fileName, ".pb") || isProtoExportJob(job)
	resType := strings.TrimSuffix(strings.TrimSuffix(fileName, ".ndjson"), ".pb")
	if !s.authorizeExportJobAccess(w, r, job, resType) {
		return
	}

	if job.PatientID != "" {
		setAuditPatientID(r.Context(), job.PatientID)
	}

	setExportFileHeaders := func() {
		if isProto {
			w.Header().Set("Content-Type", "application/x-protobuf")
			w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
			w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
			w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
		} else {
			w.Header().Set("Content-Type", "application/fhir+ndjson; charset=utf-8")
		}
	}

	if artifactStore := s.ExportArtifactStore(); artifactStore != nil {
		rc, err := artifactStore.OpenReader(r.Context(), tenant, jobID, resType)
		if err == nil {
			defer func() { _ = rc.Close() }()
			setExportFileHeaders()
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, rc)
			return
		}
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read export artifact")
			return
		}
	}

	ndjsonBytes, ok := job.Files[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("export file %s not found in job %s", fileName, jobID))
		return
	}

	setExportFileHeaders()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(ndjsonBytes)
}

func (s *Server) authorizeExportJobAccess(w http.ResponseWriter, r *http.Request, job *exportJob, resType string) bool {
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if !hasSecCtx {
		return true
	}

	if auth.IsPatientRestricted(secCtx) {
		allowedPat := cleanID(secCtx.GetPatientId())
		if allowedPat == "" {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"patient-scoped token is missing required patient_id claim")
			return false
		}
		if job.PatientID == "" || cleanID(job.PatientID) != allowedPat {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access export job %s", secCtx.GetPatientId(), job.ID))
			return false
		}
	}

	if resType != "" {
		if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope to download %s export file", resType))
			return false
		}
	} else {
		// Polling or cancelling a job requires read/search permission on at least one exported type (or Patient)
		allowed := auth.Allows(secCtx, "Patient", auth.ActionRead) || auth.Allows(secCtx, "Patient", auth.ActionSearch)
		if !allowed {
			for _, rt := range job.TypesOrder {
				if auth.Allows(secCtx, rt, auth.ActionRead) || auth.Allows(secCtx, rt, auth.ActionSearch) {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope to access export job")
			return false
		}
	}

	return true
}

func (s *Server) writeExportManifest(w http.ResponseWriter, r *http.Request, job *exportJob) {
	base := requestBaseURL(r)
	ext := ".ndjson"
	if isProtoExportJob(job) {
		ext = ".pb"
	}
	outputs := make([]map[string]any, 0, len(job.TypesOrder))
	for _, rt := range job.TypesOrder {
		outputs = append(outputs, map[string]any{
			"type":  rt,
			"url":   fmt.Sprintf("%s/fhir/r4/%s/$export-file/%s/%s%s", base, job.TenantID, job.ID, rt, ext),
			"count": job.Counts[rt],
		})
	}

	manifest := map[string]any{
		"transactionTime":     job.CreatedAt.Format(time.RFC3339),
		"request":             job.RequestURL,
		"requiresAccessToken": s.tokenValidator != nil,
		"output":              outputs,
		"error":               []any{},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(manifest)
}
