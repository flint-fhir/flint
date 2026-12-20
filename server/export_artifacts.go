package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExportArtifactStore persists Bulk Data $export output files outside the
// primary database row (e.g., local filesystem, S3, or GCS) so large exports
// stream with O(1) memory instead of buffering full NDJSON/Proto3 payloads in
// fhir_export_job.
type ExportArtifactStore interface {
	OpenWriter(ctx context.Context, tenantID, jobID, resType string) (io.WriteCloser, error)
	OpenReader(ctx context.Context, tenantID, jobID, resType string) (io.ReadCloser, error)
	DeleteJob(ctx context.Context, tenantID, jobID string) error
}

// SetExportArtifactStore configures an optional external artifact store for
// streaming Bulk Data $export output files. Passing nil restores inline DB storage.
func (s *Server) SetExportArtifactStore(as ExportArtifactStore) {
	if s == nil {
		return
	}
	s.exportMu.Lock()
	s.exportArtifacts = as
	s.exportMu.Unlock()
}

// ExportArtifactStore returns the configured external export artifact store, or nil.
func (s *Server) ExportArtifactStore() ExportArtifactStore {
	if s == nil {
		return nil
	}
	s.exportMu.RLock()
	as := s.exportArtifacts
	s.exportMu.RUnlock()
	return as
}

// FileExportArtifactStore stores Bulk Data $export artifacts atomically on disk
// under <baseDir>/<tenantID>/<jobID>/<resType>.artifact.
type FileExportArtifactStore struct {
	baseDir string
}

// NewFileExportArtifactStore validates and creates (if missing) baseDir.
func NewFileExportArtifactStore(baseDir string) (*FileExportArtifactStore, error) {
	trimmed := strings.TrimSpace(baseDir)
	if trimmed == "" {
		return nil, errors.New("export artifact dir must not be empty")
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("resolve export artifact dir %q: %w", trimmed, err)
	}
	if info, err := os.Stat(absDir); err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("export artifact path %q is not a directory", absDir)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat export artifact dir %q: %w", absDir, err)
	}
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		return nil, fmt.Errorf("create export artifact dir %q: %w", absDir, err)
	}
	return &FileExportArtifactStore{baseDir: absDir}, nil
}

func safeArtifactSegment(raw, label string) (string, error) {
	if raw == "" || len(raw) > 128 || raw == "." || raw == ".." {
		return "", fmt.Errorf("invalid %s segment %q", label, raw)
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '.' && c != '_' && c != '-' {
			return "", fmt.Errorf("invalid %s segment %q", label, raw)
		}
	}
	return raw, nil
}

func (f *FileExportArtifactStore) ensureWithinBase(target string) error {
	rel, err := filepath.Rel(f.baseDir, target)
	if err != nil {
		return fmt.Errorf("resolve relative artifact path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("artifact path escapes base directory")
	}
	return nil
}

func (f *FileExportArtifactStore) jobDir(tenantID, jobID string) (string, error) {
	safeTenant, err := safeArtifactSegment(tenantID, "tenant")
	if err != nil {
		return "", err
	}
	safeJob, err := safeArtifactSegment(jobID, "job")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(f.baseDir, safeTenant, safeJob)
	if err := f.ensureWithinBase(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func (f *FileExportArtifactStore) artifactPath(tenantID, jobID, resType string) (string, string, error) {
	dir, err := f.jobDir(tenantID, jobID)
	if err != nil {
		return "", "", err
	}
	safeType, err := safeArtifactSegment(resType, "resourceType")
	if err != nil {
		return "", "", err
	}
	finalPath := filepath.Join(dir, safeType+".artifact")
	if err := f.ensureWithinBase(finalPath); err != nil {
		return "", "", err
	}
	return dir, finalPath, nil
}

// OpenWriter creates a temporary file in the job directory and atomically
// renames it into place when Close succeeds without write or context errors.
func (f *FileExportArtifactStore) OpenWriter(ctx context.Context, tenantID, jobID, resType string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, finalPath, err := f.artifactPath(tenantID, jobID, resType)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create export job dir: %w", err)
	}
	safeType, _ := safeArtifactSegment(resType, "resourceType")
	tmp, err := os.CreateTemp(dir, safeType+".tmp-*")
	if err != nil {
		return nil, fmt.Errorf("create temp export artifact: %w", err)
	}
	return &atomicArtifactWriter{
		ctx:       ctx,
		file:      tmp,
		tmpPath:   tmp.Name(),
		finalPath: finalPath,
	}, nil
}

// OpenReader opens a completed export artifact for streaming reads.
func (f *FileExportArtifactStore) OpenReader(ctx context.Context, tenantID, jobID, resType string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, finalPath, err := f.artifactPath(tenantID, jobID, resType)
	if err != nil {
		return nil, err
	}
	return os.Open(finalPath)
}

// DeleteJob removes all artifacts for a job (idempotent when absent).
func (f *FileExportArtifactStore) DeleteJob(ctx context.Context, tenantID, jobID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := f.jobDir(tenantID, jobID)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

type atomicArtifactWriter struct {
	ctx       context.Context
	file      *os.File
	tmpPath   string
	finalPath string
	writeErr  error
	closed    bool
}

func (w *atomicArtifactWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, os.ErrClosed
	}
	if err := w.ctx.Err(); err != nil {
		if w.writeErr == nil {
			w.writeErr = err
		}
		return 0, err
	}
	n, err := w.file.Write(p)
	if err != nil && w.writeErr == nil {
		w.writeErr = err
	}
	return n, err
}

func (w *atomicArtifactWriter) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	if w.writeErr != nil {
		_ = w.file.Close()
		_ = os.Remove(w.tmpPath)
		return w.writeErr
	}
	if err := w.ctx.Err(); err != nil {
		_ = w.file.Close()
		_ = os.Remove(w.tmpPath)
		return err
	}
	if err := w.file.Sync(); err != nil {
		_ = w.file.Close()
		_ = os.Remove(w.tmpPath)
		return fmt.Errorf("sync export artifact: %w", err)
	}
	if err := w.file.Close(); err != nil {
		_ = os.Remove(w.tmpPath)
		return fmt.Errorf("close export artifact: %w", err)
	}
	if err := os.Rename(w.tmpPath, w.finalPath); err != nil {
		_ = os.Remove(w.tmpPath)
		return fmt.Errorf("publish export artifact: %w", err)
	}
	return nil
}
