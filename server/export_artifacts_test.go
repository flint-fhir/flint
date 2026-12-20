package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/server"
)

func TestFileExportArtifactStore_RoundTripAtomicAndSecurity(t *testing.T) {
	_, err := server.NewFileExportArtifactStore("   ")
	require.Error(t, err)

	regFile := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(regFile, []byte("x"), 0o600))
	_, err = server.NewFileExportArtifactStore(regFile)
	require.Error(t, err)

	baseDir := filepath.Join(t.TempDir(), "artifacts")
	as, err := server.NewFileExportArtifactStore(baseDir)
	require.NoError(t, err)

	ctx := t.Context()

	// Write + verify invisibility before Close (atomic rename publish).
	wc, err := as.OpenWriter(ctx, "tenant-a", "job-1", "Patient")
	require.NoError(t, err)
	payload := `{"resourceType":"Patient","id":"p1"}` + "\n"
	_, err = wc.Write([]byte(payload))
	require.NoError(t, err)

	_, err = as.OpenReader(ctx, "tenant-a", "job-1", "Patient")
	require.True(t, errors.Is(err, os.ErrNotExist), "artifact must not be readable before Close")

	require.NoError(t, wc.Close())
	require.NoError(t, wc.Close()) // idempotent close

	rc, err := as.OpenReader(ctx, "tenant-a", "job-1", "Patient")
	require.NoError(t, err)
	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.NoError(t, rc.Close())
	assert.Equal(t, payload, string(got))

	// Cancelled context aborts writer without publishing artifact.
	cCtx, cancel := context.WithCancel(ctx)
	wcAbort, err := as.OpenWriter(cCtx, "tenant-a", "job-abort", "Observation")
	require.NoError(t, err)
	_, err = wcAbort.Write([]byte("partial\n"))
	require.NoError(t, err)
	cancel()
	require.ErrorIs(t, wcAbort.Close(), context.Canceled)
	_, err = as.OpenReader(ctx, "tenant-a", "job-abort", "Observation")
	require.True(t, errors.Is(err, os.ErrNotExist))

	// Path traversal & invalid segments rejected across all operations.
	badInputs := [][3]string{
		{"../escape", "job-1", "Patient"},
		{"tenant-a", "..", "Patient"},
		{"tenant-a", "a/b", "Patient"},
		{"", "job-1", "Patient"},
		{"tenant-a", "job-1", "../Patient"},
		{"tenant-a", "job-1", "Patient/1"},
	}
	for _, tc := range badInputs {
		_, err = as.OpenWriter(ctx, tc[0], tc[1], tc[2])
		assert.Error(t, err, "OpenWriter should reject %v", tc)
		_, err = as.OpenReader(ctx, tc[0], tc[1], tc[2])
		assert.Error(t, err, "OpenReader should reject %v", tc)
	}
	assert.Error(t, as.DeleteJob(ctx, "../escape", "job-1"))
	assert.Error(t, as.DeleteJob(ctx, "tenant-a", "job/bad"))

	// DeleteJob removes artifacts and is idempotent.
	require.NoError(t, as.DeleteJob(ctx, "tenant-a", "job-1"))
	_, err = as.OpenReader(ctx, "tenant-a", "job-1", "Patient")
	require.True(t, errors.Is(err, os.ErrNotExist))
	require.NoError(t, as.DeleteJob(ctx, "tenant-a", "job-1"))
}

func TestBulkExport_WithFileExportArtifactStore_StreamingAndCleanup(t *testing.T) {
	srv, st, ts := newHardeningSQLiteServer(t, "", server.SecurityPolicy{}, nil)

	artDir := filepath.Join(t.TempDir(), "export-artifacts")
	as, err := server.NewFileExportArtifactStore(artDir)
	require.NoError(t, err)
	srv.SetExportArtifactStore(as)
	assert.NotNil(t, srv.ExportArtifactStore())

	tenant := "export-fs"
	patBody := `{"resourceType":"Patient","id":"exp-fs-pat-1","name":[{"family":"Streamed","given":["Ada"]}]}`
	respPut, _ := doHardeningReq(t, http.MethodPut, ts.URL+"/fhir/r4/"+tenant+"/Patient/exp-fs-pat-1", nil, patBody)
	require.Equal(t, http.StatusCreated, respPut.StatusCode)

	obsBody := `{"resourceType":"Observation","id":"exp-fs-obs-1","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"8867-4"}]},"subject":{"reference":"Patient/exp-fs-pat-1"}}`
	respObs, _ := doHardeningReq(t, http.MethodPut, ts.URL+"/fhir/r4/"+tenant+"/Observation/exp-fs-obs-1", nil, obsBody)
	require.Equal(t, http.StatusCreated, respObs.StatusCode)

	runAndVerify := func(query, wantExt, wantCT, wantSubstr string) {
		t.Helper()
		respKick, _ := doHardeningReq(t, http.MethodGet, ts.URL+"/fhir/r4/"+tenant+"/$export"+query, map[string]string{
			"Prefer": "respond-async",
		}, nil)
		require.Equal(t, http.StatusAccepted, respKick.StatusCode)
		pollURL := respKick.Header.Get("Content-Location")
		require.NotEmpty(t, pollURL)
		jobID := pollURL[strings.LastIndex(pollURL, "/")+1:]

		var manifest struct {
			Output []struct {
				Type  string `json:"type"`
				URL   string `json:"url"`
				Count int    `json:"count"`
			} `json:"output"`
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			respPoll, bPoll := doHardeningReq(t, http.MethodGet, pollURL, nil, nil)
			if respPoll.StatusCode == http.StatusOK {
				require.NoError(t, json.Unmarshal(bPoll, &manifest))
				break
			}
			require.Equal(t, http.StatusAccepted, respPoll.StatusCode)
			require.True(t, time.Now().Before(deadline), "timed out waiting for async $export")
			time.Sleep(10 * time.Millisecond)
		}

		// DB row stores metadata only — zero inline file blobs.
		rec, gErr := st.GetExportJob(t.Context(), tenant, jobID)
		require.NoError(t, gErr)
		require.NotNil(t, rec)
		assert.Empty(t, rec.Files, "artifact-backed export must not store inline file blobs in DB")
		assert.Equal(t, 1, rec.Counts["Patient"])
		assert.Contains(t, rec.TypesOrder, "Patient")

		var patURL string
		for _, out := range manifest.Output {
			if out.Type == "Patient" {
				patURL = out.URL
				assert.True(t, strings.HasSuffix(out.URL, "/Patient"+wantExt), "unexpected output URL: %s", out.URL)
				assert.Equal(t, 1, out.Count)
			}
		}
		require.NotEmpty(t, patURL)

		respFile, bFile := doHardeningReq(t, http.MethodGet, patURL, nil, nil)
		require.Equal(t, http.StatusOK, respFile.StatusCode)
		assert.Contains(t, respFile.Header.Get("Content-Type"), wantCT)
		assert.NotEmpty(t, bFile)
		if wantSubstr != "" {
			assert.Contains(t, string(bFile), wantSubstr)
		}

		// Deleting the job cleans up both DB metadata and on-disk artifacts.
		respDel, _ := doHardeningReq(t, http.MethodDelete, pollURL, nil, nil)
		require.Equal(t, http.StatusAccepted, respDel.StatusCode)

		_, rErr := as.OpenReader(t.Context(), tenant, jobID, "Patient")
		assert.True(t, errors.Is(rErr, os.ErrNotExist), "artifact should be deleted after job cancel/delete")

		respAfter, _ := doHardeningReq(t, http.MethodGet, patURL, nil, nil)
		assert.Equal(t, http.StatusNotFound, respAfter.StatusCode)
	}

	t.Run("NDJSON streaming export", func(t *testing.T) {
		runAndVerify("?_type=Patient,Observation", ".ndjson", "application/fhir+ndjson", "exp-fs-pat-1")
	})

	t.Run("Proto3 export", func(t *testing.T) {
		runAndVerify("?_type=Patient&_outputFormat=application/x-protobuf", ".pb", "application/x-protobuf", "")
	})
}
