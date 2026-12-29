package main

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"hegel.dev/go/hegel"

	"github.com/flint-fhir/flint/store/doris"
)

// TestProperty_OpenDorisStoreForcesPartialUpdate verifies that flintd's production Doris
// connection path always normalizes FLINT_DORIS_DSN to include session-level
// enable_unique_key_partial_update=true across arbitrary valid environment combinations,
// including raw DSNs with no query params, other params, or an explicit false value.
func TestProperty_OpenDorisStoreForcesPartialUpdate(t *testing.T) {
	registerStubDrivers()

	hegel.Test(t, func(ht *hegel.T) {
		user := hegel.Draw(ht, hegel.FromRegex(`[b-z][a-z0-9_]{2,10}`, true))
		password := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9]{0,10}`, true))
		host := hegel.Draw(ht, hegel.FromRegex(`[a-z][a-z0-9.-]{0,12}`, true))
		port := hegel.Draw(ht, hegel.Integers(1, 65535))

		rawDB := ""
		if hegel.Draw(ht, hegel.Booleans()) {
			rawDB = hegel.Draw(ht, hegel.FromRegex(`[a-z][a-z0-9_]{0,10}`, true))
		}
		dbEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "flint_meta", "tenant_demo"}))
		rawQuery := hegel.Draw(ht, hegel.SampledFrom([]string{
			"",
			"timeout=7s",
			"enable_unique_key_partial_update=false",
			"custom_param=alpha&timeout=9s",
			"interpolateParams=false",
		}))
		groupCommitEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "sync_mode", "async", "off"}))
		isolationEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "shared", "database"}))
		tenantIsolationEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "shared", "database"}))
		replicationEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "1", "2", "3"}))
		requireNonRootEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "true", "false"}))
		autoProvisionEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "true", "false"}))
		workloadEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "flint_wg", "wg-1"}))
		computeEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "cg1", "cg-2"}))
		execMemEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "0", "1073741824"}))
		cpuEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "0", "4"}))
		queryTimeoutEnv := hegel.Draw(ht, hegel.SampledFrom([]string{"", "0", "20"}))

		rawDSN := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s", user, password, host, port, rawDB)
		if rawQuery != "" {
			rawDSN += "?" + rawQuery
		}
		env := map[string]string{
			"FLINT_DORIS_DSN":               rawDSN,
			"FLINT_DORIS_DATABASE":          dbEnv,
			"FLINT_DORIS_GROUP_COMMIT":      groupCommitEnv,
			"FLINT_DORIS_TENANT_ISOLATION":  isolationEnv,
			"FLINT_TENANT_ISOLATION":        tenantIsolationEnv,
			"FLINT_DORIS_REPLICATION_NUM":   replicationEnv,
			"FLINT_DORIS_REQUIRE_NON_ROOT":  requireNonRootEnv,
			"FLINT_DORIS_AUTO_PROVISION":    autoProvisionEnv,
			"FLINT_DORIS_WORKLOAD_GROUP":    workloadEnv,
			"FLINT_DORIS_COMPUTE_GROUP":     computeEnv,
			"FLINT_DORIS_EXEC_MEM_LIMIT":    execMemEnv,
			"FLINT_DORIS_CPU_THREADS":       cpuEnv,
			"FLINT_DORIS_QUERY_TIMEOUT":     queryTimeoutEnv,
			"FLINT_DORIS_LOCK_POSTGRES_DSN": "",
		}

		var openedDrivers []string
		var openedDSNs []string
		ds, cleanup, err := openDorisStore(
			func(k string) string { return env[k] },
			func(drv, dsn string) (*sql.DB, error) {
				openedDrivers = append(openedDrivers, drv)
				openedDSNs = append(openedDSNs, dsn)
				return sql.Open("flintd_stub_ok", "")
			},
		)
		if err != nil {
			ht.Fatalf("openDorisStore failed for env=%+v: %v", env, err)
		}
		if cleanup != nil {
			defer cleanup()
		}
		if len(openedDrivers) != 1 || openedDrivers[0] != "mysql" {
			ht.Fatalf("opened drivers = %v, want [mysql]", openedDrivers)
		}
		if len(openedDSNs) != 1 {
			ht.Fatalf("opened %d DSNs, want 1", len(openedDSNs))
		}
		normalized := openedDSNs[0]
		if !strings.Contains(normalized, "enable_unique_key_partial_update=true") {
			ht.Fatalf("normalized DSN %q missing enable_unique_key_partial_update=true (raw=%q)", normalized, rawDSN)
		}
		cfg, parseErr := mysql.ParseDSN(normalized)
		if parseErr != nil {
			ht.Fatalf("ParseDSN(%q) failed: %v", normalized, parseErr)
		}
		if got := cfg.Params["enable_unique_key_partial_update"]; got != "true" {
			ht.Fatalf("enable_unique_key_partial_update = %q, want true (normalized=%q)", got, normalized)
		}
		if !cfg.ParseTime || !cfg.InterpolateParams || cfg.Loc != time.UTC {
			ht.Fatalf("normalization flags not enforced: parseTime=%v interpolateParams=%v loc=%v",
				cfg.ParseTime, cfg.InterpolateParams, cfg.Loc)
		}
		wantDB := rawDB
		if wantDB == "" {
			wantDB = dbEnv
		}
		if cfg.DBName != wantDB {
			ht.Fatalf("dbName = %q, want %q", cfg.DBName, wantDB)
		}
		if strings.Contains(rawQuery, "custom_param=alpha") {
			if got := cfg.Params["custom_param"]; got != "alpha" {
				ht.Fatalf("custom_param = %q, want preserved alpha", got)
			}
		}

		wantGC, gcErr := doris.ParseGroupCommitMode(groupCommitEnv)
		if gcErr != nil {
			ht.Fatalf("unexpected group commit parse error: %v", gcErr)
		}
		if got := cfg.Params["group_commit"]; got != "'"+string(wantGC)+"'" {
			ht.Fatalf("group_commit = %q, want %q", got, "'"+string(wantGC)+"'")
		}
		// flintd applies workload/compute groups as SELECT SET_VAR hints via ResourceLimits
		// rather than handshake params; assert no stale handshake values were injected.
		if _, exists := cfg.Params["workload_group"]; exists {
			ht.Fatalf("workload_group unexpectedly present in %q", normalized)
		}
		if _, exists := cfg.Params["compute_group"]; exists {
			ht.Fatalf("compute_group unexpectedly present in %q", normalized)
		}

		rawIso := strings.TrimSpace(isolationEnv)
		if rawIso == "" {
			rawIso = strings.TrimSpace(tenantIsolationEnv)
		}
		wantIso, isoErr := doris.ParseTenantIsolationMode(rawIso)
		if isoErr != nil {
			ht.Fatalf("unexpected tenant isolation parse error: %v", isoErr)
		}
		if ds.TenantIsolation() != wantIso {
			ht.Fatalf("tenant isolation = %q, want %q", ds.TenantIsolation(), wantIso)
		}
		if ds.GroupCommit() != wantGC {
			ht.Fatalf("group commit = %q, want %q", ds.GroupCommit(), wantGC)
		}
		wantStoreDB := dbEnv
		if wantStoreDB == "" {
			wantStoreDB = rawDB
		}
		if wantStoreDB == "" {
			wantStoreDB = "flint"
		}
		if ds.Database() != wantStoreDB {
			ht.Fatalf("store database = %q, want %q", ds.Database(), wantStoreDB)
		}
		limits := ds.ResourceLimits()
		if limits.WorkloadGroup != workloadEnv || limits.ComputeGroup != computeEnv {
			ht.Fatalf("resource limits groups = (%q,%q), want (%q,%q)",
				limits.WorkloadGroup, limits.ComputeGroup, workloadEnv, computeEnv)
		}
		expectInt := func(raw string) int64 {
			if raw == "" {
				return 0
			}
			v, convErr := strconv.ParseInt(raw, 10, 64)
			if convErr != nil {
				ht.Fatalf("unexpected int parse error for %q: %v", raw, convErr)
			}
			return v
		}
		if limits.ExecMemLimit != expectInt(execMemEnv) ||
			int64(limits.CPUThreads) != expectInt(cpuEnv) ||
			int64(limits.QueryTimeoutSec) != expectInt(queryTimeoutEnv) {
			ht.Fatalf("resource limits numeric = %+v, want exec=%s cpu=%s timeout=%s",
				limits, execMemEnv, cpuEnv, queryTimeoutEnv)
		}
	}, hegel.WithTestCases(40))
}
