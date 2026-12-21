package doris_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"hegel.dev/go/hegel"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
)

// TestProperty_NormalizeDSN_EnableUniqueKeyPartialUpdate verifies that every normalized
// DSN either carries session `enable_unique_key_partial_update=true` when requested (even
// overriding an explicit raw false) or leaves the parameter absent/preserved when disabled,
// while retaining all other normalization, timeout, group-commit, workload/compute, TLS,
// database, and non-root-validation behavior.
func TestProperty_NormalizeDSN_EnableUniqueKeyPartialUpdate(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		user := hegel.Draw(ht, hegel.FromRegex(`[b-z][a-z0-9_]{2,10}`, true))
		password := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9]{0,10}`, true))
		host := hegel.Draw(ht, hegel.FromRegex(`[a-z][a-z0-9.-]{0,15}`, true))
		port := hegel.Draw(ht, hegel.Integers(1, 65535))

		hasRawDB := hegel.Draw(ht, hegel.Booleans())
		rawDB := ""
		if hasRawDB {
			rawDB = hegel.Draw(ht, hegel.FromRegex(`[a-z][a-z0-9_]{0,10}`, true))
		}
		optDB := hegel.Draw(ht, hegel.SampledFrom([]string{"", "flint_prod", "other_db"}))

		rawPartial := hegel.Draw(ht, hegel.SampledFrom([]string{"", "true", "false"}))
		rawTimeout := hegel.Draw(ht, hegel.SampledFrom([]string{"", "5s", "20s"}))
		rawReadTimeout := hegel.Draw(ht, hegel.SampledFrom([]string{"", "7s", "25s"}))
		rawWriteTimeout := hegel.Draw(ht, hegel.SampledFrom([]string{"", "8s", "26s"}))
		rawTLS := hegel.Draw(ht, hegel.SampledFrom([]string{"", "skip-verify", "true"}))
		customParamValue := hegel.Draw(ht, hegel.SampledFrom([]string{"alpha", "beta_1"}))

		optConnect := hegel.Draw(ht, hegel.SampledFrom([]time.Duration{0, 3 * time.Second, 15 * time.Second}))
		optRead := hegel.Draw(ht, hegel.SampledFrom([]time.Duration{0, 4 * time.Second, 16 * time.Second}))
		optWrite := hegel.Draw(ht, hegel.SampledFrom([]time.Duration{0, 5 * time.Second, 17 * time.Second}))
		groupCommit := hegel.Draw(ht, hegel.SampledFrom([]string{"", "sync_mode", "async", "off_mode"}))
		workloadGroup := hegel.Draw(ht, hegel.SampledFrom([]string{"", "flint_oltp", "wg-1"}))
		computeGroup := hegel.Draw(ht, hegel.SampledFrom([]string{"", "cg_prod", "cg-2"}))
		optTLS := hegel.Draw(ht, hegel.SampledFrom([]string{"", "skip-verify", "preferred"}))
		enablePartial := hegel.Draw(ht, hegel.Booleans())
		requireNonRoot := hegel.Draw(ht, hegel.Booleans())

		var query []string
		if rawTimeout != "" {
			query = append(query, "timeout="+rawTimeout)
		}
		if rawReadTimeout != "" {
			query = append(query, "readTimeout="+rawReadTimeout)
		}
		if rawWriteTimeout != "" {
			query = append(query, "writeTimeout="+rawWriteTimeout)
		}
		if rawTLS != "" {
			query = append(query, "tls="+rawTLS)
		}
		if rawPartial != "" {
			query = append(query, "enable_unique_key_partial_update="+rawPartial)
		}
		query = append(query, "custom_param="+customParamValue)

		rawDSN := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?%s",
			user, password, host, port, rawDB, strings.Join(query, "&"))

		opts := doris.DSNOptions{
			DefaultDatabase:              optDB,
			GroupCommit:                  doris.GroupCommitMode(groupCommit),
			WorkloadGroup:                workloadGroup,
			ComputeGroup:                 computeGroup,
			RequireNonRoot:               requireNonRoot,
			ConnectTimeout:               optConnect,
			ReadTimeout:                  optRead,
			WriteTimeout:                 optWrite,
			TLSConfig:                    optTLS,
			EnableUniqueKeyPartialUpdate: enablePartial,
		}

		normalized, err := doris.NormalizeDSN(rawDSN, opts)
		if err != nil {
			ht.Fatalf("NormalizeDSN(%q, %+v) returned error: %v", rawDSN, opts, err)
		}
		cfg, err := mysql.ParseDSN(normalized)
		if err != nil {
			ht.Fatalf("ParseDSN(%q) returned error: %v", normalized, err)
		}

		if enablePartial {
			if got := cfg.Params["enable_unique_key_partial_update"]; got != "true" {
				ht.Fatalf("enable_unique_key_partial_update = %q, want %q (raw=%q dsn=%q)", got, "true", rawPartial, normalized)
			}
			if !strings.Contains(normalized, "enable_unique_key_partial_update=true") {
				ht.Fatalf("normalized DSN %q missing literal enable_unique_key_partial_update=true", normalized)
			}
		} else if rawPartial == "" {
			if _, exists := cfg.Params["enable_unique_key_partial_update"]; exists {
				ht.Fatalf("enable_unique_key_partial_update unexpectedly present in %q", normalized)
			}
		} else if got := cfg.Params["enable_unique_key_partial_update"]; got != rawPartial {
			ht.Fatalf("enable_unique_key_partial_update = %q, want preserved raw %q (dsn=%q)", got, rawPartial, normalized)
		}

		if !cfg.ParseTime || cfg.Loc != time.UTC || !cfg.InterpolateParams {
			ht.Fatalf("normalization flags not enforced: parseTime=%v loc=%v interpolateParams=%v",
				cfg.ParseTime, cfg.Loc, cfg.InterpolateParams)
		}
		if cfg.User != user {
			ht.Fatalf("user = %q, want %q", cfg.User, user)
		}
		if cfg.Addr != fmt.Sprintf("%s:%d", host, port) {
			ht.Fatalf("addr = %q, want %q", cfg.Addr, fmt.Sprintf("%s:%d", host, port))
		}
		wantDB := rawDB
		if wantDB == "" {
			wantDB = optDB
		}
		if cfg.DBName != wantDB {
			ht.Fatalf("dbName = %q, want %q", cfg.DBName, wantDB)
		}
		wantTLS := rawTLS
		if wantTLS == "" {
			wantTLS = optTLS
		}
		if cfg.TLSConfig != wantTLS {
			ht.Fatalf("tls = %q, want %q", cfg.TLSConfig, wantTLS)
		}

		expectDuration := func(raw string, opt, def time.Duration) time.Duration {
			if raw != "" {
				d, parseErr := time.ParseDuration(raw)
				if parseErr != nil {
					ht.Fatalf("test generator produced invalid raw duration %q: %v", raw, parseErr)
				}
				return d
			}
			if opt > 0 {
				return opt
			}
			return def
		}
		if got, want := cfg.Timeout, expectDuration(rawTimeout, optConnect, 10*time.Second); got != want {
			ht.Fatalf("timeout = %v, want %v", got, want)
		}
		if got, want := cfg.ReadTimeout, expectDuration(rawReadTimeout, optRead, 30*time.Second); got != want {
			ht.Fatalf("readTimeout = %v, want %v", got, want)
		}
		if got, want := cfg.WriteTimeout, expectDuration(rawWriteTimeout, optWrite, 30*time.Second); got != want {
			ht.Fatalf("writeTimeout = %v, want %v", got, want)
		}

		if got := cfg.Params["custom_param"]; got != customParamValue {
			ht.Fatalf("custom_param = %q, want %q", got, customParamValue)
		}

		wantGC, gcErr := doris.ParseGroupCommitMode(groupCommit)
		if gcErr != nil {
			ht.Fatalf("unexpected group commit parse error: %v", gcErr)
		}
		if groupCommit != "" {
			if got := cfg.Params["group_commit"]; got != "'"+string(wantGC)+"'" {
				ht.Fatalf("group_commit = %q, want %q", got, "'"+string(wantGC)+"'")
			}
		} else if _, exists := cfg.Params["group_commit"]; exists {
			ht.Fatalf("group_commit unexpectedly present in %q", normalized)
		}
		if workloadGroup != "" {
			if got := cfg.Params["workload_group"]; got != "'"+workloadGroup+"'" {
				ht.Fatalf("workload_group = %q, want %q", got, "'"+workloadGroup+"'")
			}
		} else if _, exists := cfg.Params["workload_group"]; exists {
			ht.Fatalf("workload_group unexpectedly present in %q", normalized)
		}
		if computeGroup != "" {
			if got := cfg.Params["compute_group"]; got != "'"+computeGroup+"'" {
				ht.Fatalf("compute_group = %q, want %q", got, "'"+computeGroup+"'")
			}
		} else if _, exists := cfg.Params["compute_group"]; exists {
			ht.Fatalf("compute_group unexpectedly present in %q", normalized)
		}
	})
}

// TestProperty_NormalizeDSN_RejectsInvalidOptionsWithPartialUpdate ensures enabling
// partial update does not bypass non-root or identifier validation.
func TestProperty_NormalizeDSN_RejectsInvalidOptionsWithPartialUpdate(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		badUser := hegel.Draw(ht, hegel.SampledFrom([]string{"", "root", "ROOT", "admin", "Admin"}))
		raw := fmt.Sprintf("%s:secret@tcp(127.0.0.1:9030)/flint", badUser)
		if _, err := doris.NormalizeDSN(raw, doris.DSNOptions{
			RequireNonRoot:               true,
			EnableUniqueKeyPartialUpdate: true,
		}); err == nil {
			ht.Fatalf("expected non-root rejection for user %q with partial update enabled", badUser)
		}

		badIdent := hegel.Draw(ht, hegel.FromRegex(`[a-z]+['"; ]+[A-Za-z]+`, true))
		victim := hegel.Draw(ht, hegel.SampledFrom([]string{"workload", "compute", "default-db", "raw-db"}))
		opts := doris.DSNOptions{EnableUniqueKeyPartialUpdate: true}
		dsn := "svc:pw@tcp(127.0.0.1:9030)/flint"
		switch victim {
		case "workload":
			opts.WorkloadGroup = badIdent
		case "compute":
			opts.ComputeGroup = badIdent
		case "default-db":
			opts.DefaultDatabase = badIdent
			dsn = "svc:pw@tcp(127.0.0.1:9030)/"
		case "raw-db":
			dsn = fmt.Sprintf("svc:pw@tcp(127.0.0.1:9030)/%s", badIdent)
		}
		if _, err := doris.NormalizeDSN(dsn, opts); err == nil {
			ht.Fatalf("expected validation rejection for %s=%q (dsn=%q)", victim, badIdent, dsn)
		}
	}, hegel.WithTestCases(40))
}

type propertyFataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func parseDDLColumns(ht propertyFataler, ddl string) []string {
	ht.Helper()
	inTable := false
	var cols []string
	for _, line := range strings.Split(ddl, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inTable {
			if strings.Contains(trimmed, "CREATE TABLE") {
				inTable = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "INDEX ") || strings.HasPrefix(trimmed, "UNIQUE KEY") || strings.HasPrefix(trimmed, ")") {
			break
		}
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		cols = append(cols, strings.Trim(fields[0], "`"))
	}
	return cols
}

func loadCoreTableDDLShapes(t *testing.T) ([]*doris.CoreTableSpec, map[string]map[string]bool) {
	t.Helper()
	specs := doris.AllCoreTableSpecs()
	if len(specs) != 29 {
		t.Fatalf("expected 29 core table specs, got %d", len(specs))
	}
	shapes := make(map[string]map[string]bool, len(specs))
	for _, spec := range specs {
		ddl, ok := doris.CoreResourceTableDDLWithOptions(spec.ResType, doris.SchemaOptions{ReplicationNum: 1})
		if !ok {
			t.Fatalf("missing DDL for core resource type %q", spec.ResType)
		}
		ddlCols := parseDDLColumns(t, ddl)
		if len(ddlCols) == 0 {
			t.Fatalf("failed to parse DDL columns for %q", spec.ResType)
		}
		colSet := make(map[string]bool, len(ddlCols))
		for _, c := range ddlCols {
			colSet[c] = true
		}
		shapes[spec.ResType] = colSet
	}
	return specs, shapes
}

func assertCoreRowMatchesDDL(ht propertyFataler, spec *doris.CoreTableSpec, ddlColumns map[string]bool, enc *doris.EncodedResource) {
	ht.Helper()
	if !enc.IsCore {
		ht.Fatalf("%s: expected enc.IsCore=true", spec.ResType)
	}
	if enc.TableName != spec.TableName {
		ht.Fatalf("%s: enc.TableName = %q, want %q", spec.ResType, enc.TableName, spec.TableName)
	}
	if enc.CoreRow == nil {
		ht.Fatalf("%s: expected non-nil CoreRow", spec.ResType)
	}
	if got := enc.CoreRow.TableName(); got != spec.TableName {
		ht.Fatalf("%s: CoreRow.TableName() = %q, want %q", spec.ResType, got, spec.TableName)
	}
	cols := enc.CoreRow.Columns()
	vals := enc.CoreRow.Values()
	if len(cols) == 0 {
		ht.Fatalf("%s: expected non-empty CoreRow columns", spec.ResType)
	}
	if len(cols) != len(vals) {
		ht.Fatalf("%s: CoreRow column/value mismatch: %d cols vs %d vals", spec.ResType, len(cols), len(vals))
	}
	seen := make(map[string]bool, len(cols))
	for _, c := range cols {
		if seen[c] {
			ht.Fatalf("%s: duplicate CoreRow column %q", spec.ResType, c)
		}
		seen[c] = true
		if !ddlColumns[c] {
			ht.Fatalf("%s: CoreRow column %q not present in DDL columns", spec.ResType, c)
		}
	}
	if len(cols) != len(ddlColumns) {
		ht.Fatalf("%s: CoreRow column count = %d, want exact DDL count %d", spec.ResType, len(cols), len(ddlColumns))
	}
}

// TestProperty_CoreResourceEncodingMatchesDDL verifies that EncodeResourceToDoris emits
// full-column CoreRow writes aligned 1-for-1 with the generated table DDL across all 29
// strongly-typed Apache Doris core tables.
func TestProperty_CoreResourceEncodingMatchesDDL(t *testing.T) {
	specs, shapes := loadCoreTableDDLShapes(t)

	hegel.Test(t, func(ht *hegel.T) {
		tenantID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9_-]{1,20}`, true))
		resID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9._-]{1,20}`, true))
		resVersion := hegel.Draw(ht, hegel.Integers(1, 100000))
		isDeleted := hegel.Draw(ht, hegel.Booleans())
		lastUpdated := time.Unix(
			int64(hegel.Draw(ht, hegel.Integers(0, 2000000000))),
			int64(hegel.Draw(ht, hegel.Integers(0, 999999999))),
		).UTC()
		patientID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		originID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		pubGen := int64(hegel.Draw(ht, hegel.Integers(1, 2000000000)))

		for _, spec := range specs {
			enc, err := doris.EncodeResourceToDoris(
				store.ResourceInput{
					TenantID:             tenantID,
					ResType:              spec.ResType,
					ResID:                resID,
					OriginSourceRecordID: originID,
				},
				resVersion,
				lastUpdated,
				isDeleted,
				"",
				patientID,
				originID,
				pubGen,
			)
			if err != nil {
				ht.Fatalf("%s: EncodeResourceToDoris failed: %v", spec.ResType, err)
			}
			assertCoreRowMatchesDDL(ht, spec, shapes[spec.ResType], enc)
		}
	}, hegel.WithTestCases(25))
}

// TestProperty_CoreResourceDeleteTombstoneMatchesDDL verifies that deleted tombstones
// encoded across all 29 strongly-typed core tables carry full DDL-aligned CoreRow columns.
func TestProperty_CoreResourceDeleteTombstoneMatchesDDL(t *testing.T) {
	specs, shapes := loadCoreTableDDLShapes(t)

	hegel.Test(t, func(ht *hegel.T) {
		tenantID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9_-]{1,20}`, true))
		resID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9._-]{1,20}`, true))
		version := hegel.Draw(ht, hegel.Integers(1, 100000))
		now := time.Unix(
			int64(hegel.Draw(ht, hegel.Integers(0, 2000000000))),
			int64(hegel.Draw(ht, hegel.Integers(0, 999999999))),
		).UTC()
		patientID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		originID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		pubGen := int64(hegel.Draw(ht, hegel.Integers(1, 2000000000)))

		for _, spec := range specs {
			enc, err := doris.EncodeResourceToDoris(
				store.ResourceInput{
					TenantID:             tenantID,
					ResType:              spec.ResType,
					ResID:                resID,
					OriginSourceRecordID: originID,
				},
				version,
				now,
				true,
				"DELETED",
				patientID,
				originID,
				pubGen,
			)
			if err != nil {
				ht.Fatalf("%s: EncodeResourceToDoris delete tombstone failed: %v", spec.ResType, err)
			}
			if !enc.IsDeleted {
				ht.Fatalf("%s: expected enc.IsDeleted=true", spec.ResType)
			}
			if enc.RecordStatus != "DELETED" {
				ht.Fatalf("%s: enc.RecordStatus = %q, want DELETED", spec.ResType, enc.RecordStatus)
			}
			assertCoreRowMatchesDDL(ht, spec, shapes[spec.ResType], enc)
		}
	}, hegel.WithTestCases(25))
}
