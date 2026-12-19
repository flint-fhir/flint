package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/flint-fhir/flint/server"
)

func TestReleaseVersionConsistency(t *testing.T) {
	root := filepath.Join("..", "..")
	want := server.Version

	checks := []struct {
		relPath  string
		expected string
	}{
		{
			relPath:  "Dockerfile",
			expected: "ARG VERSION=" + want,
		},
		{
			relPath:  filepath.Join("deploy", "helm", "flint", "Chart.yaml"),
			expected: "version: " + want,
		},
		{
			relPath:  filepath.Join("deploy", "helm", "flint", "Chart.yaml"),
			expected: `appVersion: "` + want + `"`,
		},
		{
			relPath:  filepath.Join("analytics", "pyproject.toml"),
			expected: `version = "` + want + `"`,
		},
	}

	for _, tc := range checks {
		raw, err := os.ReadFile(filepath.Join(root, tc.relPath))
		if err != nil {
			t.Fatalf("read %s: %v", tc.relPath, err)
		}
		assert.True(t, strings.Contains(string(raw), tc.expected),
			"%s is out of sync with server.Version (%s): expected line containing %q",
			tc.relPath, want, tc.expected)
	}
}
