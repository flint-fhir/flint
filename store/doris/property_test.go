package doris_test

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"hegel.dev/go/hegel"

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

var insertSQLPattern = regexp.MustCompile(`(?s)^INSERT INTO (\S+) \(([^)]*)\) VALUES \((.*)\)$`)

type propertyFataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func parseInsertSQL(ht propertyFataler, stmt string) (table string, columns []string, valuesPart string) {
	ht.Helper()
	match := insertSQLPattern.FindStringSubmatch(stmt)
	if match == nil {
		ht.Fatalf("statement does not match INSERT shape: %q", stmt)
	}
	table = match[1]
	for _, rawCol := range strings.Split(match[2], ",") {
		col := strings.TrimSpace(rawCol)
		if col == "" {
			ht.Fatalf("empty column in INSERT statement %q", stmt)
		}
		columns = append(columns, col)
	}
	return table, columns, match[3]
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
		cols = append(cols, fields[0])
	}
	return cols
}

var coreTokenColumns = map[string]bool{
	"string_tokens":    true,
	"code_tokens":      true,
	"reference_tokens": true,
	"uri_tokens":       true,
}

// TestProperty_CoreResourceProjectionOmitsColumns verifies that every typed US Core table
// projection INSERT uses a valid 14-column subset with aligned arguments and leaves the
// token arrays (and any other non-inserted columns) omitted, proving session-level
// enable_unique_key_partial_update is required to avoid clobbering existing MoW rows.
func TestProperty_CoreResourceProjectionOmitsColumns(t *testing.T) {
	shapes := make(map[string]map[string]bool, len(doris.USCoreResourceTypes))
	for _, resType := range doris.USCoreResourceTypes {
		ddl, ok := doris.CoreResourceTableDDLWithOptions(resType, doris.SchemaOptions{ReplicationNum: 1})
		if !ok {
			t.Fatalf("missing DDL for US Core resource type %q", resType)
		}
		ddlCols := parseDDLColumns(t, ddl)
		if len(ddlCols) == 0 {
			t.Fatalf("failed to parse DDL columns for %q", resType)
		}
		colSet := make(map[string]bool, len(ddlCols))
		for _, c := range ddlCols {
			colSet[c] = true
		}
		shapes[resType] = colSet
	}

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
		encounterID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		codeSys := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,20}`, true))
		code := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		unitSys := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,16}`, true))
		unitCode := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9/._:-]{0,12}`, true))

		var dateLow, dateHigh *time.Time
		if hegel.Draw(ht, hegel.Booleans()) {
			v := time.Unix(int64(hegel.Draw(ht, hegel.Integers(0, 2000000000))), 0).UTC()
			dateLow = &v
		}
		if hegel.Draw(ht, hegel.Booleans()) {
			v := time.Unix(int64(hegel.Draw(ht, hegel.Integers(0, 2000000000))), 0).UTC()
			dateHigh = &v
		}
		var quantity *float64
		if hegel.Draw(ht, hegel.Booleans()) {
			v := hegel.Draw(ht, hegel.SampledFrom([]float64{0, 1.5, -2.25, 98.6}))
			quantity = &v
		}

		for _, resType := range doris.USCoreResourceTypes {
			ddlColumns := shapes[resType]
			row := doris.DorisResourceRow{
				TenantID:        tenantID,
				ResType:         resType,
				ResID:           resID,
				ResVersion:      resVersion,
				IsDeleted:       isDeleted,
				LastUpdated:     lastUpdated,
				PatientID:       patientID,
				EncounterID:     encounterID,
				PrimaryCodeSys:  codeSys,
				PrimaryCode:     code,
				PrimaryDateLow:  dateLow,
				PrimaryDateHigh: dateHigh,
				PrimaryQuantity: quantity,
				PrimaryUnitSys:  unitSys,
				PrimaryUnitCode: unitCode,
			}

			stmt, args, ok := doris.ProjectCoreResourceUpsertSQL(row)
			if !ok {
				ht.Fatalf("ProjectCoreResourceUpsertSQL returned ok=false for %q", resType)
			}
			wantTable, _ := doris.CoreResourceTableName(resType)
			table, cols, valuesPart := parseInsertSQL(ht, stmt)
			if table != wantTable {
				ht.Fatalf("table = %q, want %q", table, wantTable)
			}
			if len(cols) != 14 {
				ht.Fatalf("%s: expected 14 insert columns, got %d (%v)", resType, len(cols), cols)
			}
			seen := make(map[string]bool, len(cols))
			for _, c := range cols {
				if seen[c] {
					ht.Fatalf("%s: duplicate insert column %q", resType, c)
				}
				seen[c] = true
				if !ddlColumns[c] {
					ht.Fatalf("%s: insert column %q not present in DDL columns %v", resType, c, ddlColumns)
				}
			}
			if placeholders := strings.Count(valuesPart, "?"); placeholders != 14 {
				ht.Fatalf("%s: placeholder count = %d, want 14 (%q)", resType, placeholders, stmt)
			}
			if len(args) != 14 {
				ht.Fatalf("%s: args len = %d, want 14", resType, len(args))
			}
			wantArgs := []any{
				tenantID, resID, resVersion, isDeleted, lastUpdated,
				patientID, encounterID, codeSys, code,
				dateLow, dateHigh, quantity, unitSys, unitCode,
			}
			if !reflect.DeepEqual(args, wantArgs) {
				ht.Fatalf("%s: args mismatch:\n got  %#v\n want %#v", resType, args, wantArgs)
			}

			var omitted []string
			for ddlCol := range ddlColumns {
				if !seen[ddlCol] {
					omitted = append(omitted, ddlCol)
				}
			}
			if len(omitted) == 0 {
				ht.Fatalf("%s: expected omitted columns, got none", resType)
			}
			for tokenCol := range coreTokenColumns {
				if seen[tokenCol] {
					ht.Fatalf("%s: token column %q must be omitted by projection INSERT", resType, tokenCol)
				}
				if !ddlColumns[tokenCol] {
					ht.Fatalf("%s: token column %q missing from DDL", resType, tokenCol)
				}
			}
			if len(omitted) != len(coreTokenColumns) {
				ht.Fatalf("%s: omitted columns = %v, expected exactly the 4 token columns", resType, omitted)
			}
		}
	})
}

// TestProperty_CoreResourceDeleteTombstoneOmitsColumns verifies the Merge-on-Write tombstone
// INSERT only supplies keys+is_deleted+last_updated and therefore also relies on session-level
// partial update to preserve sibling columns.
func TestProperty_CoreResourceDeleteTombstoneOmitsColumns(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		tenantID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9_-]{1,20}`, true))
		resID := hegel.Draw(ht, hegel.FromRegex(`[a-zA-Z0-9._-]{1,20}`, true))
		version := hegel.Draw(ht, hegel.Integers(1, 100000))
		now := time.Unix(
			int64(hegel.Draw(ht, hegel.Integers(0, 2000000000))),
			int64(hegel.Draw(ht, hegel.Integers(0, 999999999))),
		).UTC()

		for _, resType := range doris.USCoreResourceTypes {
			stmt, args, ok := doris.ProjectCoreResourceDeleteSQL(tenantID, resType, resID, version, now)
			if !ok {
				ht.Fatalf("ProjectCoreResourceDeleteSQL returned ok=false for %q", resType)
			}
			wantTable, _ := doris.CoreResourceTableName(resType)
			table, cols, valuesPart := parseInsertSQL(ht, stmt)
			if table != wantTable {
				ht.Fatalf("delete table = %q, want %q", table, wantTable)
			}
			ddl, ddlOK := doris.CoreResourceTableDDLWithOptions(resType, doris.SchemaOptions{ReplicationNum: 1})
			if !ddlOK {
				ht.Fatalf("missing DDL for %q", resType)
			}
			ddlCols := parseDDLColumns(ht, ddl)
			ddlSet := make(map[string]bool, len(ddlCols))
			for _, c := range ddlCols {
				ddlSet[c] = true
			}
			if len(cols) != 5 {
				ht.Fatalf("%s: delete insert columns = %v, want 5", resType, cols)
			}
			seen := make(map[string]bool, len(cols))
			for _, c := range cols {
				if seen[c] {
					ht.Fatalf("%s: duplicate delete insert column %q", resType, c)
				}
				seen[c] = true
				if !ddlSet[c] {
					ht.Fatalf("%s: delete column %q not in DDL columns", resType, c)
				}
			}
			if placeholders := strings.Count(valuesPart, "?"); placeholders != 4 {
				ht.Fatalf("%s: delete placeholder count = %d, want 4 (%q)", resType, placeholders, stmt)
			}
			if len(args) != 4 {
				ht.Fatalf("%s: delete args len = %d, want 4", resType, len(args))
			}
			wantArgs := []any{tenantID, resID, version, now}
			if !reflect.DeepEqual(args, wantArgs) {
				ht.Fatalf("%s: delete args mismatch: got %#v want %#v", resType, args, wantArgs)
			}
			if len(seen) >= len(ddlSet) {
				ht.Fatalf("%s: delete tombstone must omit columns to exercise partial update", resType)
			}
			for tokenCol := range coreTokenColumns {
				if seen[tokenCol] {
					ht.Fatalf("%s: delete tombstone unexpectedly includes token column %q", resType, tokenCol)
				}
			}
		}
	})
}
