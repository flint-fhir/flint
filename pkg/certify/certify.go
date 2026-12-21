// Package certify implements an automated HL7 FHIR R4, US Core v6.1.0 & v7.0.0
// (USCDI v3 & v4), ONC §170.315(g)(10) / HTI-1, HL7 SQL-on-FHIR v2, and 35+ National HL7
// Implementation Guide conformance & certification runner. It executes 10 structured test suites
// (144 checks) over HTTP against any Flint storage topology (PostgreSQL, SQLite, Apache Doris,
// or HybridStore) and produces both a standard FHIR R4 TestReport resource and a scorecard.
package certify

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CheckResult records the outcome of a single certification assertion.
type CheckResult struct {
	ID         string `json:"id"`
	Suite      string `json:"suite"`
	Name       string `json:"name"`
	Status     string `json:"status"` // "pass" or "fail"
	Message    string `json:"message"`
	DurationMs int64  `json:"durationMs"`
}

// Report holds the complete certification run results and converts to a FHIR R4 TestReport.
type Report struct {
	Tenant      string        `json:"tenant"`
	BaseURL     string        `json:"baseUrl"`
	Issued      time.Time     `json:"issued"`
	TotalChecks int           `json:"totalChecks"`
	Passed      int           `json:"passed"`
	Failed      int           `json:"failed"`
	Score       float64       `json:"score"`
	Result      string        `json:"result"` // "pass" or "fail"
	Checks      []CheckResult `json:"checks"`
}

// ToFHIRTestReport serializes the certification report as a standard HL7 FHIR R4 TestReport JSON map.
func (r *Report) ToFHIRTestReport() map[string]any {
	suitesOrder := []string{}
	suiteChecks := make(map[string][]CheckResult)
	for _, c := range r.Checks {
		if _, exists := suiteChecks[c.Suite]; !exists {
			suitesOrder = append(suitesOrder, c.Suite)
		}
		suiteChecks[c.Suite] = append(suiteChecks[c.Suite], c)
	}

	tests := make([]map[string]any, 0, len(suitesOrder))
	for _, suiteName := range suitesOrder {
		checks := suiteChecks[suiteName]
		actions := make([]map[string]any, 0, len(checks))
		for _, ch := range checks {
			actions = append(actions, map[string]any{
				"assert": map[string]any{
					"result":  ch.Status,
					"message": fmt.Sprintf("[%s] %s — %s (%dms)", ch.ID, ch.Name, ch.Message, ch.DurationMs),
				},
			})
		}
		tests = append(tests, map[string]any{
			"id":          strings.ToLower(strings.ReplaceAll(suiteName, " ", "-")),
			"name":        suiteName,
			"description": fmt.Sprintf("Conformance checks for %s", suiteName),
			"action":      actions,
		})
	}

	return map[string]any{
		"resourceType": "TestReport",
		"id":           "flint-onc-uscore-certification",
		"status":       "completed",
		"testScript": map[string]any{
			"reference": "TestScript/flint-onc-g10-uscore-v6-v7",
			"display":   "Flint FHIR R4 / US Core v6.1.0 & v7.0.0 / ONC (g)(10) & HTI-1 Certification Suite",
		},
		"result": r.Result,
		"score":  r.Score,
		"tester": "Flint Automated Conformance & Certification Engine",
		"issued": r.Issued.UTC().Format(time.RFC3339),
		"participant": []map[string]any{
			{
				"type":    "server",
				"uri":     fmt.Sprintf("%s/fhir/r4/%s", strings.TrimRight(r.BaseURL, "/"), r.Tenant),
				"display": "Flint FHIR R4 Server",
			},
		},
		"test": tests,
	}
}

// FormatScorecard renders a human-readable certification scorecard table.
func (r *Report) FormatScorecard() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "================================================================================\n")
	fmt.Fprintf(&sb, "  FLINT FHIR R4 / US CORE v6.1.0 & v7.0.0 / ONC (g)(10) CERTIFICATION SCORECARD\n")
	fmt.Fprintf(&sb, "================================================================================\n")
	fmt.Fprintf(&sb, "  Target Server : %s/fhir/r4/%s\n", strings.TrimRight(r.BaseURL, "/"), r.Tenant)
	fmt.Fprintf(&sb, "  Timestamp     : %s\n", r.Issued.UTC().Format(time.RFC3339))
	fmt.Fprintf(&sb, "  Overall Result: %s (%.1f%% — %d/%d checks passed)\n", strings.ToUpper(r.Result), r.Score, r.Passed, r.TotalChecks)
	fmt.Fprintf(&sb, "--------------------------------------------------------------------------------\n")

	currentSuite := ""
	for _, c := range r.Checks {
		if c.Suite != currentSuite {
			currentSuite = c.Suite
			fmt.Fprintf(&sb, "\n[%s]\n", currentSuite)
		}
		icon := "PASS"
		if c.Status != "pass" {
			icon = "FAIL"
		}
		fmt.Fprintf(&sb, "  [%s] %-10s %-46s (%dms)\n", icon, c.ID, c.Name, c.DurationMs)
		if c.Status != "pass" {
			fmt.Fprintf(&sb, "         ↳ %s\n", c.Message)
		}
	}
	fmt.Fprintf(&sb, "================================================================================\n")
	return sb.String()
}

// Config configures the certification runner.
type Config struct {
	BaseURL     string
	Tenant      string
	BearerToken string
	HTTPClient  *http.Client
	SeedBundle  []byte
}

const suite10Name = "10. HL7 SQL-on-FHIR v2 & Columnar Analytical Pushdown"

type runner struct {
	ctx      context.Context
	cfg      Config
	baseURL  string
	tenant   string
	basePath string
	client   *http.Client
	rep      *Report
}

func (r *runner) record(id, suite, name string, start time.Time, err error, passMsg string) {
	dur := time.Since(start).Milliseconds()
	r.rep.TotalChecks++
	if err != nil {
		r.rep.Failed++
		r.rep.Checks = append(r.rep.Checks, CheckResult{
			ID:         id,
			Suite:      suite,
			Name:       name,
			Status:     "fail",
			Message:    err.Error(),
			DurationMs: dur,
		})
		return
	}
	r.rep.Passed++
	r.rep.Checks = append(r.rep.Checks, CheckResult{
		ID:         id,
		Suite:      suite,
		Name:       name,
		Status:     "pass",
		Message:    passMsg,
		DurationMs: dur,
	})
}

func (r *runner) doReq(method, path, contentType string, body []byte, headers map[string]string) (*certifyResp, []byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(r.ctx, method, r.baseURL+path, rdr)
	if err != nil {
		return nil, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if tok := strings.TrimSpace(r.cfg.BearerToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return &certifyResp{StatusCode: resp.StatusCode, Header: resp.Header}, b, err
}

// Run executes all 10 certification suites (144 checks) against the configured Flint server.
func Run(ctx context.Context, cfg Config) (*Report, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	tenant := strings.TrimSpace(cfg.Tenant)
	if tenant == "" {
		tenant = "certify"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	r := &runner{
		ctx:      ctx,
		cfg:      cfg,
		baseURL:  baseURL,
		tenant:   tenant,
		basePath: "/fhir/r4/" + tenant,
		client:   client,
		rep: &Report{
			Tenant:  tenant,
			BaseURL: baseURL,
			Issued:  time.Now().UTC(),
		},
	}

	r.runSuite1Discovery()
	r.runSuite2USCore()
	r.runSuite3CRUD()
	r.runSuite4BulkExport()
	r.runSuite5SMARTAndOps()
	r.runSuite6Payer()
	r.runSuite7NationalIGs()
	r.runSuite8TestScript()
	r.runSuite9Conformance()
	r.runSuite10Core()
	r.runSuite10IGTypeProto()
	r.runSuite10IGInstanceProto()
	r.runSuite10MatrixPart1()
	r.runSuite10MatrixPart2()
	r.runSuite10SQLAndXML()

	if r.rep.TotalChecks > 0 {
		r.rep.Score = float64(r.rep.Passed) * 100.0 / float64(r.rep.TotalChecks)
	}
	if r.rep.Failed == 0 && r.rep.TotalChecks > 0 {
		r.rep.Result = "pass"
	} else {
		r.rep.Result = "fail"
	}
	return r.rep, nil
}

type certifyResp struct {
	StatusCode int
	Header     http.Header
}

func statusCodeOrZero(r *certifyResp) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}

// checkErr formats a certification failure message, wrapping cause with %w when
// non-nil so error chains are preserved without emitting "%!w(<nil>)".
func checkErr(msg string, cause error, status int, body []byte) error {
	switch {
	case cause != nil && len(body) > 0:
		return fmt.Errorf("%s (status=%d, body=%s): %w", msg, status, string(body), cause)
	case cause != nil && status != 0:
		return fmt.Errorf("%s (status=%d): %w", msg, status, cause)
	case cause != nil:
		return fmt.Errorf("%s: %w", msg, cause)
	case len(body) > 0 && status != 0:
		return fmt.Errorf("%s, got %d: %s", msg, status, string(body))
	case len(body) > 0:
		return fmt.Errorf("%s: body=%s", msg, string(body))
	case status != 0:
		return fmt.Errorf("%s, got %d", msg, status)
	default:
		return fmt.Errorf("%s", msg)
	}
}
