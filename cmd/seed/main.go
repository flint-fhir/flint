// Command seed populates a running Flint FHIR R4 server with a realistic,
// deterministic longitudinal clinical cohort covering US Core v6.1.0, v7.0.0 &
// v8.0.0 (USCDI v3, v4 & v5) and HL7 IPA resource types using an atomic FHIR R4
// transaction Bundle.
//
// Usage:
//
//	go run ./cmd/seed -url http://localhost:8080 -tenant demo
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const maxSeedResponseBytes = 16 << 20

// Config configures the Flint clinical cohort seeder.
type Config struct {
	BaseURL     string
	Tenant      string
	Suite       string
	BearerToken string
	HTTPClient  *http.Client
	Out         io.Writer
}

func parseSeedConfig(args []string, getenv func(string) string) (Config, error) {
	defaultURL := getenv("FLINT_URL")
	if defaultURL == "" {
		defaultURL = "http://localhost:8080"
	}
	defaultTenant := getenv("FLINT_TENANT")
	if defaultTenant == "" {
		defaultTenant = "demo"
	}
	defaultSuite := getenv("FLINT_SEED_SUITE")
	defaultToken := getenv("FLINT_TOKEN")

	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	urlFlag := fs.String("url", defaultURL, "Flint server base URL")
	tenantFlag := fs.String("tenant", defaultTenant, "Target FHIR tenant ID")
	suiteFlag := fs.String("suite", defaultSuite, "Seed suite: uscore (default), uscore8, plannet, formulary, c4bb, pdex, pas, cpds, usqc, ccrr, or aucore")
	tokenFlag := fs.String("token", defaultToken, "Optional SMART on FHIR Bearer token")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	return Config{
		BaseURL:     *urlFlag,
		Tenant:      *tenantFlag,
		Suite:       *suiteFlag,
		BearerToken: *tokenFlag,
		HTTPClient:  &http.Client{Timeout: 30 * time.Second},
		Out:         os.Stdout,
	}, nil
}

func main() {
	cfg, err := parseSeedConfig(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed flags: %v\n", err)
		os.Exit(2)
	}

	if err := Run(context.Background(), cfg); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
}

// Run executes the clinical cohort transaction Bundle against the target Flint server
// and prints a summary with copy-pasteable curl exploration commands.
func Run(ctx context.Context, cfg Config) error {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	tenant := strings.TrimSpace(cfg.Tenant)
	if tenant == "" {
		tenant = "demo"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	out := cfg.Out
	if out == nil {
		out = io.Discard
	}

	var bundleBytes []byte
	var err error
	suite := strings.ToLower(strings.TrimSpace(cfg.Suite))
	switch suite {
	case "", "uscore", "default":
		bundleBytes, err = CohortTransactionBundleJSON()
	case "uscore8", "uscore-v8":
		bundleBytes, err = cohortTransactionBundleJSON(true)
	case "plannet", "plan-net":
		bundleBytes, err = PlanNetTransactionBundleJSON()
	case "formulary", "usdf":
		bundleBytes, err = DrugFormularyTransactionBundleJSON()
	case "c4bb", "carin", "carin-bb":
		bundleBytes, err = C4BBTransactionBundleJSON()
	case "c4bb110", "c4bb-v110":
		bundleBytes, err = C4BB110TransactionBundleJSON()
	case "pdex":
		bundleBytes, err = PDexTransactionBundleJSON()
	case "pas":
		bundleBytes, err = PASTransactionBundleJSON()
	case "cpds":
		bundleBytes, err = CPDSTransactionBundleJSON()
	case "usqc", "us-quality-core":
		bundleBytes, err = USQCTransactionBundleJSON()
	case "ccrr":
		bundleBytes, err = CCRRTransactionBundleJSON()
	case "aucore", "au-core":
		bundleBytes, err = AUCoreTransactionBundleJSON()
	default:
		return fmt.Errorf("unknown seed suite %q (expected uscore, plannet, formulary, c4bb, pdex, pas, cpds, usqc, ccrr, or aucore)", cfg.Suite)
	}
	if err != nil {
		return fmt.Errorf("build cohort bundle: %w", err)
	}

	endpoint := fmt.Sprintf("%s/fhir/r4/%s", baseURL, url.PathEscape(tenant))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bundleBytes))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/fhir+json")
	if tok := strings.TrimSpace(cfg.BearerToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("POST %s: %w", endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxSeedResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if len(respBody) > maxSeedResponseBytes {
		return fmt.Errorf("POST %s response exceeds %d byte limit", endpoint, maxSeedResponseBytes)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("POST %s returned HTTP %d: %s", endpoint, resp.StatusCode, string(respBody))
	}

	var txResp struct {
		ResourceType string `json:"resourceType"`
		Type         string `json:"type"`
		Entry        []struct {
			FullURL  string `json:"fullUrl"`
			Response struct {
				Status   string `json:"status"`
				Location string `json:"location"`
				ETag     string `json:"etag"`
			} `json:"response"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(respBody, &txResp); err != nil {
		return fmt.Errorf("decode transaction-response: %w", err)
	}

	_, _ = fmt.Fprintf(out, "🔥 Seeded %d FHIR R4 resources (all 26 US Core v6.1.0 & v7.0.0 + HL7 IPA profiles) into tenant %q (%s)\n\n", len(txResp.Entry), tenant, endpoint)
	for _, e := range txResp.Entry {
		_, _ = fmt.Fprintf(out, "  • %-42s  %-12s  ETag: %s\n", e.FullURL, e.Response.Status, e.Response.ETag)
	}

	_, _ = fmt.Fprintf(out, "\nTry these queries:\n")
	_, _ = fmt.Fprintf(out, "  # 1. Full longitudinal patient chart ($everything)\n")
	_, _ = fmt.Fprintf(out, "  curl -s %s/Patient/pat-alice-001/$everything | jq .\n\n", endpoint)
	_, _ = fmt.Fprintf(out, "  # 2. Search Observations by LOINC code + quantity + _include patient\n")
	_, _ = fmt.Fprintf(out, "  curl -s '%s/Observation?code=8867-4&value-quantity=gt70&_include=Observation:patient' | jq .\n\n", endpoint)
	_, _ = fmt.Fprintf(out, "  # 3. Search active MedicationRequests for Alice\n")
	_, _ = fmt.Fprintf(out, "  curl -s '%s/MedicationRequest?patient=Patient/pat-alice-001&intent=order' | jq .\n\n", endpoint)
	_, _ = fmt.Fprintf(out, "  # 4. Run ONC (g)(10) & US Core v6.1.0 / v7.0.0 Conformance Certification ($certify)\n")
	_, _ = fmt.Fprintf(out, "  curl -s -X POST %s/$certify | jq .\n", endpoint)

	return nil
}

// CohortTransactionBundleJSON returns a deterministic, idempotent FHIR R4 transaction Bundle
// covering all 26 US Core v6.1.0 & v7.0.0 (USCDI v3 & v4) and HL7 IPA resource types plus
// vital-signs, laboratory, smoking-status, SDOH, screening, preference, pregnancy, occupation,
// health-concern, implantable-device, clinical-note, and medicationReference sub-profiles.
func CohortTransactionBundleJSON() ([]byte, error) {
	return cohortTransactionBundleJSON(false)
}

func cohortTransactionBundleJSON(usCoreV8 bool) ([]byte, error) {
	sexExtension := map[string]any{
		"url":       "http://hl7.org/fhir/us/core/StructureDefinition/us-core-sex",
		"valueCode": "248152002",
	}
	if usCoreV8 {
		sexExtension = map[string]any{
			"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-sex",
			"valueCoding": map[string]any{
				"system":  "http://snomed.info/sct",
				"code":    "248152002",
				"display": "Female (finding)",
			},
		}
	}
	entries := cohortDirectoryAndAliceEntries(sexExtension)
	entries = append(entries, cohortRobertAndElenaEntries()...)
	entries = append(entries, cohortAliceUSCoreResourcesEntries()...)
	entries = append(entries, cohortAliceUSCoreObservationsEntries()...)

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "transaction",
		"entry":        entries,
	}
	return json.MarshalIndent(bundle, "", "  ")
}

func putEntry(url string, resource map[string]any) map[string]any {
	return map[string]any{
		"fullUrl":  url,
		"resource": resource,
		"request": map[string]any{
			"method": "PUT",
			"url":    url,
		},
	}
}
