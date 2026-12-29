package doris_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store/doris"
)

var (
	reCreateTableHead   = regexp.MustCompile(`(?is)^\s*CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?((?:` + "`" + `[a-zA-Z0-9_]+` + "`" + `|[a-zA-Z_][a-zA-Z0-9_]*)(?:\.(?:` + "`" + `[a-zA-Z0-9_]+` + "`" + `|[a-zA-Z_][a-zA-Z0-9_]*))?)\s*\(`)
	reKeyClause         = regexp.MustCompile(`(?is)\b(UNIQUE|DUPLICATE|AGGREGATE)\s+KEY\s*\(`)
	rePartitionClause   = regexp.MustCompile(`(?is)\b(?:AUTO\s+)?PARTITION\s+BY\s+(LIST|RANGE)\s*\(`)
	reDistributedClause = regexp.MustCompile(`(?is)\bDISTRIBUTED\s+BY\s+HASH\s*\(`)
	reBucketsClause     = regexp.MustCompile(`(?is)^\s*BUCKETS\s+(\d+)\b`)
	rePropertiesClause  = regexp.MustCompile(`(?is)\bPROPERTIES\s*\(`)
	reIndexClause       = regexp.MustCompile(`(?is)^\s*INDEX\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*\(\s*([^)]+?)\s*\)\s+USING\s+(.+)$`)
	reDefaultUnquoted   = regexp.MustCompile(`(?i)\bDEFAULT\s+(TRUE|FALSE)\b`)
	reDefaultClause     = regexp.MustCompile(`(?is)\bDEFAULT\s+("[^"]*"|'[^']*'|\S+)`)
	rePropertyKV        = regexp.MustCompile(`^\s*"([^"]+)"\s*=\s*"([^"]*)"\s*$`)
)

type dorisColumnSpec struct {
	name    string
	colType string
	notNull bool
	raw     string
}

type dorisIndexSpec struct {
	name    string
	col     string
	usingOp string
}

func extractBalancedBlock(s string, openIdx int) (body string, closeIdx int, ok bool) {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '(' {
		return "", -1, false
	}
	depth := 0
	var quote byte
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[openIdx+1 : i], i, true
			}
		}
	}
	return "", -1, false
}

func splitTopLevelCSV(s string) []string {
	var parts []string
	parenDepth := 0
	angleDepth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '<':
			angleDepth++
		case '>':
			if angleDepth > 0 {
				angleDepth--
			}
		case ',':
			if parenDepth == 0 && angleDepth == 0 {
				if trimmed := strings.TrimSpace(s[start:i]); trimmed != "" {
					parts = append(parts, trimmed)
				}
				start = i + 1
			}
		}
	}
	if trimmed := strings.TrimSpace(s[start:]); trimmed != "" {
		parts = append(parts, trimmed)
	}
	return parts
}

func normalizeIdent(raw string) string {
	trimmed := strings.TrimSpace(raw)
	return strings.Trim(trimmed, "`")
}

func parseDorisColumns(body string) ([]dorisColumnSpec, []dorisIndexSpec, error) {
	items := splitTopLevelCSV(body)
	if len(items) == 0 {
		return nil, nil, fmt.Errorf("CREATE TABLE declares zero columns")
	}

	var cols []dorisColumnSpec
	var indexes []dorisIndexSpec
	for _, item := range items {
		if m := reIndexClause.FindStringSubmatch(item); len(m) == 4 {
			usingOp := strings.ToUpper(strings.Join(strings.Fields(m[3]), " "))
			if strings.Contains(usingOp, "BLOOM FILTER") {
				return nil, nil, fmt.Errorf("inline INDEX %s USING BLOOM FILTER is invalid in Doris (use PROPERTIES \"bloom_filter_columns\")", m[1])
			}
			indexes = append(indexes, dorisIndexSpec{
				name:    m[1],
				col:     normalizeIdent(m[2]),
				usingOp: usingOp,
			})
			continue
		}

		if reDefaultUnquoted.MatchString(item) {
			return nil, nil, fmt.Errorf("unquoted boolean literal in DEFAULT clause (%q): Doris requires quoted \"true\"/\"false\"", item)
		}

		fields := strings.Fields(item)
		if len(fields) < 2 {
			return nil, nil, fmt.Errorf("malformed column definition %q", item)
		}
		colName := normalizeIdent(fields[0])
		colType := strings.ToUpper(fields[1])
		upper := strings.ToUpper(item)

		if strings.HasPrefix(colType, "BOOL") {
			if defMatch := reDefaultClause.FindStringSubmatch(item); len(defMatch) == 2 {
				val := strings.TrimSpace(defMatch[1])
				switch val {
				case `"true"`, `"false"`, `'true'`, `'false'`:
				default:
					return nil, nil, fmt.Errorf("BOOLEAN column %s has invalid DEFAULT %s (must be quoted \"true\" or \"false\")", colName, val)
				}
			}
		}

		cols = append(cols, dorisColumnSpec{
			name:    colName,
			colType: colType,
			notNull: strings.Contains(upper, "NOT NULL"),
			raw:     item,
		})
	}
	return cols, indexes, nil
}

func extractPartitionCols(expr string) []string {
	var cols []string
	for _, part := range splitTopLevelCSV(expr) {
		p := strings.TrimSpace(part)
		if strings.Contains(p, "(") {
			if idx := strings.IndexByte(p, '('); idx != -1 {
				if inner, _, ok := extractBalancedBlock(p, idx); ok {
					innerParts := splitTopLevelCSV(inner)
					if len(innerParts) > 0 {
						p = innerParts[0]
					}
				}
			}
		}
		if id := normalizeIdent(p); id != "" {
			cols = append(cols, id)
		}
	}
	return cols
}

func parseDorisProperties(tail string) (map[string]string, error) {
	loc := rePropertiesClause.FindStringIndex(tail)
	if loc == nil {
		return nil, fmt.Errorf("missing PROPERTIES (...) block")
	}
	propBody, _, ok := extractBalancedBlock(tail, loc[1]-1)
	if !ok {
		return nil, fmt.Errorf("unclosed PROPERTIES (...) block")
	}
	props := make(map[string]string)
	for _, entry := range splitTopLevelCSV(propBody) {
		m := rePropertyKV.FindStringSubmatch(entry)
		if len(m) != 3 {
			return nil, fmt.Errorf("malformed table property %q", entry)
		}
		props[m[1]] = m[2]
	}
	return props, nil
}

// validateDorisCreateTableDDL enforces critical Apache Doris 4.x CREATE TABLE grammar
// and semantic constraints to catch schema regressions offline.
func validateDorisCreateTableDDL(ddl string) error {
	headLoc := reCreateTableHead.FindStringIndex(ddl)
	if headLoc == nil {
		return fmt.Errorf("expected CREATE TABLE statement, got %q", ddl)
	}
	colsBody, colsCloseIdx, ok := extractBalancedBlock(ddl, headLoc[1]-1)
	if !ok {
		return fmt.Errorf("unclosed CREATE TABLE column list")
	}
	cols, indexes, err := parseDorisColumns(colsBody)
	if err != nil {
		return err
	}

	colByName := make(map[string]dorisColumnSpec, len(cols))
	for _, c := range cols {
		colByName[c.name] = c
	}
	for _, idx := range indexes {
		if _, exists := colByName[idx.col]; !exists {
			return fmt.Errorf("INDEX %s references unknown column %q", idx.name, idx.col)
		}
	}

	tail := ddl[colsCloseIdx+1:]

	keyLoc := reKeyClause.FindStringSubmatchIndex(tail)
	if keyLoc == nil {
		return fmt.Errorf("missing UNIQUE/DUPLICATE/AGGREGATE KEY(...) clause")
	}
	keyType := strings.ToUpper(tail[keyLoc[2]:keyLoc[3]])
	keyBody, _, ok := extractBalancedBlock(tail, keyLoc[1]-1)
	if !ok {
		return fmt.Errorf("unclosed %s KEY(...) clause", keyType)
	}
	rawKeyCols := splitTopLevelCSV(keyBody)
	if len(rawKeyCols) == 0 || len(cols) < len(rawKeyCols) {
		return fmt.Errorf("%s KEY(%s) count exceeds column count %d", keyType, keyBody, len(cols))
	}
	keyCols := make([]string, len(rawKeyCols))
	keySet := make(map[string]bool, len(rawKeyCols))
	for i, rk := range rawKeyCols {
		colName := normalizeIdent(rk)
		keyCols[i] = colName
		keySet[colName] = true
		if cols[i].name != colName {
			return fmt.Errorf("%s KEY column #%d is %q, expected column %q at prefix position %d", keyType, i+1, colName, cols[i].name, i+1)
		}
	}

	if partLoc := rePartitionClause.FindStringIndex(tail); partLoc != nil {
		partExpr, _, ok := extractBalancedBlock(tail, partLoc[1]-1)
		if !ok {
			return fmt.Errorf("unclosed PARTITION BY clause")
		}
		for _, pCol := range extractPartitionCols(partExpr) {
			spec, exists := colByName[pCol]
			if !exists {
				return fmt.Errorf("PARTITION column %q does not exist in table", pCol)
			}
			if !spec.notNull {
				return fmt.Errorf("PARTITION column %q must be NOT NULL", pCol)
			}
			if keyType == "UNIQUE" && !keySet[pCol] {
				return fmt.Errorf("UNIQUE KEY table partition column %q must be included in UNIQUE KEY(%s)", pCol, strings.Join(keyCols, ", "))
			}
		}
	}

	distLoc := reDistributedClause.FindStringIndex(tail)
	if distLoc == nil {
		return fmt.Errorf("missing DISTRIBUTED BY HASH(...) BUCKETS N clause")
	}
	distColsBody, distCloseIdx, ok := extractBalancedBlock(tail, distLoc[1]-1)
	if !ok {
		return fmt.Errorf("unclosed DISTRIBUTED BY HASH(...) clause")
	}
	distCols := splitTopLevelCSV(distColsBody)
	if len(distCols) == 0 {
		return fmt.Errorf("DISTRIBUTED BY HASH() must list at least one column")
	}
	for _, dc := range distCols {
		if _, exists := colByName[normalizeIdent(dc)]; !exists {
			return fmt.Errorf("DISTRIBUTED BY HASH column %q does not exist", dc)
		}
	}
	bucketsMatch := reBucketsClause.FindStringSubmatch(tail[distCloseIdx+1:])
	if len(bucketsMatch) != 2 {
		return fmt.Errorf("missing BUCKETS <N> clause after DISTRIBUTED BY HASH")
	}
	buckets, err := strconv.Atoi(bucketsMatch[1])
	if err != nil || buckets < 1 {
		return fmt.Errorf("invalid BUCKETS count %q", bucketsMatch[1])
	}

	props, err := parseDorisProperties(tail)
	if err != nil {
		return err
	}
	if _, forbidden := props["enable_unique_key_partial_update"]; forbidden {
		return fmt.Errorf("enable_unique_key_partial_update is a session variable, not a valid table property")
	}
	if keyType == "UNIQUE" && strings.EqualFold(props["compaction_policy"], "time_series") {
		return fmt.Errorf("compaction_policy = \"time_series\" is invalid on UNIQUE KEY tables")
	}
	if keyType == "AGGREGATE" && props["store_row_column"] != "" {
		return fmt.Errorf("store_row_column is not supported on AGGREGATE KEY tables")
	}
	if seqCol := props["function_column.sequence_col"]; seqCol != "" {
		spec, exists := colByName[seqCol]
		if !exists {
			return fmt.Errorf("function_column.sequence_col %q does not exist in table", seqCol)
		}
		if !spec.notNull {
			return fmt.Errorf("function_column.sequence_col %q must be NOT NULL", seqCol)
		}
	}

	return nil
}

func TestDoris4xDDLHardConstraints(t *testing.T) {
	opts := doris.SchemaOptions{
		ReplicationNum:        3,
		TenantBuckets:         8,
		ColocateGroup:         "azra_patient_group",
		GroupCommitIntervalMs: 200,
	}

	coreDDLs := doris.CoreResourceTableDDLsWithOptions(opts)
	childSharedDDLs := doris.ChildAndSharedTableDDLsWithOptions(opts)
	tenantDDLs := doris.TenantSchemaDDL(opts)
	clusterDDLs := doris.ClusterSchemaDDL(opts)
	allDDLs := doris.SchemaDDL()

	assert.Len(t, coreDDLs, 29, "expected 29 typed core tables (24 patient-scoped + 5 directory)")
	assert.Len(t, childSharedDDLs, 6, "expected 6 child/shared tables")
	assert.Len(t, tenantDDLs, 37, "expected 37 tenant tables (29 core + 6 child/shared + 2 aux)")
	assert.Len(t, clusterDDLs, 2, "expected 2 cluster tables")
	assert.Len(t, allDDLs, 39, "expected 39 total tables in SchemaDDL()")

	reForbiddenZeroBlob := regexp.MustCompile(`(?is)\b(?:resource_proto_hex|JSONB?|VARIANT|STRUCT)\b`)

	var ddls []string
	ddls = append(ddls, allDDLs...)
	ddls = append(ddls, tenantDDLs...)
	ddls = append(ddls, clusterDDLs...)

	qualifiedCount := 0
	booleanColChecks := 0
	colocatedPatientTables := 0
	for i, ddl := range ddls {
		require.NoError(t, validateDorisCreateTableDDL(ddl), "ddl[%d] failed Doris 4.x validation:\n%s", i, ddl)
		assert.False(t, reDefaultUnquoted.MatchString(ddl), "ddl[%d] must not contain unquoted DEFAULT TRUE/FALSE:\n%s", i, ddl)
		assert.False(t, reForbiddenZeroBlob.MatchString(ddl), "ddl[%d] must be 100%% zero-blob/zero-JSON/flat-scalar:\n%s", i, ddl)

		if strings.Contains(strings.ToUpper(ddl), "BOOLEAN") {
			booleanColChecks++
			assert.Contains(t, ddl, `DEFAULT "false"`)
		}

		qddl, err := doris.QualifyCreateTableDDL(ddl, "tenant_acme")
		require.NoError(t, err, "QualifyCreateTableDDL failed on ddl[%d]", i)
		require.NoError(t, validateDorisCreateTableDDL(qddl), "qualified ddl[%d] failed Doris 4.x validation:\n%s", i, qddl)
		qualifiedCount++
	}

	// Verify all 30 colocated tables in TenantSchemaDDL(opts) share uniform HASH(patient_id) contract.
	for _, ddl := range tenantDDLs {
		headLoc := reCreateTableHead.FindStringIndex(ddl)
		require.NotNil(t, headLoc)
		colsBody, colsCloseIdx, ok := extractBalancedBlock(ddl, headLoc[1]-1)
		require.True(t, ok)
		cols, _, err := parseDorisColumns(colsBody)
		require.NoError(t, err)
		tail := ddl[colsCloseIdx+1:]
		props, err := parseDorisProperties(tail)
		require.NoError(t, err)

		if props["colocate_with"] == "azra_patient_group" {
			colocatedPatientTables++
			assert.Contains(t, ddl, "DISTRIBUTED BY HASH(patient_id) BUCKETS 8")
			assert.Equal(t, "3", props["replication_num"])
			assert.Equal(t, "200", props["group_commit_interval_ms"])
			require.NotEmpty(t, cols)
			assert.Equal(t, "patient_id", cols[0].name)
			assert.Equal(t, "VARCHAR(64)", cols[0].colType)
			assert.True(t, cols[0].notNull)
		}
	}
	assert.Equal(t, 30, colocatedPatientTables, "expected 24 patient-scoped core + 2 hot child + 4 shared = 30 colocated tables")
	assert.Equal(t, 2, doris.DefaultDirectoryBuckets, "directory tables must default to 2 buckets")
	assert.Equal(t, len(ddls), qualifiedCount)
	assert.Greater(t, booleanColChecks, 0, "expected boolean columns across Doris schemas to be verified")

	// Verify TenantIsolationShared trailing tenant_id uniqueness, column ordering,
	// distribution, bucket counts, and absence of hardcoded store_row_column on
	// directory, audit, and export job tables.
	sharedTrailingKeyExpectations := map[string]struct {
		keyCol0 string
		buckets string
	}{
		"fhir_practitioner":      {keyCol0: "res_id", buckets: "2"},
		"fhir_organization":      {keyCol0: "res_id", buckets: "2"},
		"fhir_location":          {keyCol0: "res_id", buckets: "2"},
		"fhir_medication":        {keyCol0: "res_id", buckets: "2"},
		"fhir_practitioner_role": {keyCol0: "res_id", buckets: "2"},
		"fhir_audit_event":       {keyCol0: "audit_id", buckets: "2"},
		"fhir_export_job":        {keyCol0: "job_id", buckets: "1"},
	}
	seenShared := make(map[string]bool, len(sharedTrailingKeyExpectations))
	for _, ddl := range tenantDDLs {
		assert.NotContains(t, ddl, `"store_row_column"`, "tenant DDL must not hardcode store_row_column:\n%s", ddl)
		headMatch := reCreateTableHead.FindStringSubmatchIndex(ddl)
		require.NotNil(t, headMatch)
		tblName := normalizeIdent(ddl[headMatch[2]:headMatch[3]])
		exp, ok := sharedTrailingKeyExpectations[tblName]
		if !ok {
			continue
		}
		seenShared[tblName] = true
		colsBody, colsCloseIdx, ok := extractBalancedBlock(ddl, headMatch[1]-1)
		require.True(t, ok)
		cols, _, err := parseDorisColumns(colsBody)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(cols), 2, "table %s must have at least 2 columns", tblName)
		assert.Equal(t, exp.keyCol0, cols[0].name, "table %s col 0 must be %s", tblName, exp.keyCol0)
		assert.Equal(t, "tenant_id", cols[1].name, "table %s col 1 must be trailing tenant_id", tblName)
		assert.True(t, cols[0].notNull && cols[1].notNull, "table %s key columns must be NOT NULL", tblName)

		tail := ddl[colsCloseIdx+1:]
		assert.Contains(t, tail, fmt.Sprintf("UNIQUE KEY(%s, tenant_id)", exp.keyCol0), "table %s must preserve trailing tenant_id in UNIQUE KEY", tblName)
		assert.Contains(t, tail, fmt.Sprintf("DISTRIBUTED BY HASH(%s) BUCKETS %s", exp.keyCol0, exp.buckets), "table %s distribution/buckets mismatch", tblName)
	}
	assert.Len(t, seenShared, len(sharedTrailingKeyExpectations), "expected all 5 directory + audit + export job tables checked")

	// Verify generated Iceberg v2 DDL directly from tracked dorisschema descriptors
	// is zero-blob / zero-JSON / zero-STRUCT (always enforced, even when gen/doris/ is absent in CI).
	allIcebergTables := make([]dorisschema.DorisTableDescriptor, 0, len(dorisschema.CoreTablesDorisTables)+len(dorisschema.ChildAndSharedDorisTables))
	allIcebergTables = append(allIcebergTables, dorisschema.CoreTablesDorisTables...)
	allIcebergTables = append(allIcebergTables, dorisschema.ChildAndSharedDorisTables...)
	icebergCount := 0
	for _, tbl := range allIcebergTables {
		iceDDL := tbl.BuildIcebergCreateTableSQL("tenant_test")
		if iceDDL == "" {
			continue
		}
		icebergCount++
		assert.False(t, reForbiddenZeroBlob.MatchString(iceDDL), "iceberg DDL for %s contains forbidden blob/JSON/STRUCT token", tbl.TableName)
	}
	assert.Greater(t, icebergCount, 0, "expected generated Iceberg v2 DDL statements to be verified")

	// Also verify gitignored buf-generated Iceberg v2 SQL files when present locally.
	for _, rel := range []string{
		filepath.Join("..", "..", "gen", "doris", "proto", "flint", "doris", "v1", "core_tables_iceberg.sql"),
		filepath.Join("..", "..", "gen", "doris", "proto", "flint", "doris", "v1", "child_and_shared_iceberg.sql"),
	} {
		raw, err := os.ReadFile(rel)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		require.NoError(t, err, "read %s", rel)
		assert.False(t, reForbiddenZeroBlob.Match(raw), "iceberg DDL %s contains forbidden blob/JSON/STRUCT token", rel)
	}
}

func TestDoris4xDDLValidatorRejectsKnownGotchas(t *testing.T) {
	cases := []struct {
		name    string
		ddl     string
		wantErr string
	}{
		{
			name: "regression_217_unquoted_default_false",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id  VARCHAR(64) NOT NULL,
    res_id     VARCHAR(64) NOT NULL,
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE
) UNIQUE KEY(tenant_id, res_id)
DISTRIBUTED BY HASH(tenant_id, res_id) BUCKETS 8
PROPERTIES ("enable_unique_key_merge_on_write" = "true", "replication_num" = "1");`,
			wantErr: "unquoted boolean literal",
		},
		{
			name: "unquoted_default_true",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("replication_num" = "1");`,
			wantErr: "unquoted boolean literal",
		},
		{
			name: "boolean_default_null_string",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL,
    is_active BOOLEAN NULL DEFAULT "null"
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("replication_num" = "1");`,
			wantErr: "invalid DEFAULT",
		},
		{
			name: "key_columns_not_prefix",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    res_id    VARCHAR(64) NOT NULL,
    tenant_id VARCHAR(64) NOT NULL
) UNIQUE KEY(tenant_id, res_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("replication_num" = "1");`,
			wantErr: "expected column",
		},
		{
			name: "unique_partition_col_missing_from_key",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL,
    res_type  VARCHAR(64) NOT NULL
) UNIQUE KEY(tenant_id)
AUTO PARTITION BY LIST (res_type) (
    PARTITION p_pat VALUES IN ("Patient")
)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("replication_num" = "1");`,
			wantErr: "must be included in UNIQUE KEY",
		},
		{
			name: "missing_sequence_col",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("function_column.sequence_col" = "res_version", "replication_num" = "1");`,
			wantErr: "does not exist in table",
		},
		{
			name: "partial_update_table_property",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("enable_unique_key_partial_update" = "true", "replication_num" = "1");`,
			wantErr: "session variable",
		},
		{
			name: "time_series_on_unique_table",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("compaction_policy" = "time_series", "replication_num" = "1");`,
			wantErr: "time_series",
		},
		{
			name: "store_row_column_on_aggregate",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_kpi (
    tenant_id VARCHAR(64) NOT NULL,
    n         BIGINT SUM DEFAULT "0"
) AGGREGATE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("store_row_column" = "true", "replication_num" = "1");`,
			wantErr: "store_row_column",
		},
		{
			name: "inline_bloom_filter_index",
			ddl: `CREATE TABLE IF NOT EXISTS fhir_test (
    tenant_id VARCHAR(64) NOT NULL,
    INDEX idx_t (tenant_id) USING BLOOM FILTER
) UNIQUE KEY(tenant_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 4
PROPERTIES ("replication_num" = "1");`,
			wantErr: "USING BLOOM FILTER",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateDorisCreateTableDDL(tc.ddl)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestDirectoryTables_BucketTier(t *testing.T) {
	directoryDescriptors := map[string]dorisschema.DorisTableDescriptor{
		"Practitioner":     dorisschema.FhirPractitionerRowDorisTable(),
		"Organization":     dorisschema.FhirOrganizationRowDorisTable(),
		"Location":         dorisschema.FhirLocationRowDorisTable(),
		"Medication":       dorisschema.FhirMedicationRowDorisTable(),
		"PractitionerRole": dorisschema.FhirPractitionerRoleRowDorisTable(),
	}

	assert.Equal(t, 1, doris.DefaultConfigBuckets)
	assert.Equal(t, 2, doris.DefaultDirectoryBuckets)

	for resType, desc := range directoryDescriptors {
		t.Run(resType, func(t *testing.T) {
			assert.Equal(t, "TENANT_SMALL_BUCKETS", desc.BucketTier)

			defaultDDL, ok := doris.CoreResourceTableDDLWithOptions(resType, doris.SchemaOptions{})
			require.True(t, ok)
			assert.Contains(t, defaultDDL, "BUCKETS 2")
			require.NoError(t, validateDorisCreateTableDDL(defaultDDL))

			customDDL, ok := doris.CoreResourceTableDDLWithOptions(resType, doris.SchemaOptions{
				DirectoryBuckets: 4,
				TenantBuckets:    8,
			})
			require.True(t, ok)
			assert.Contains(t, customDDL, "BUCKETS 4")
			require.NoError(t, validateDorisCreateTableDDL(customDDL))
		})
	}

	patientDDL, ok := doris.CoreResourceTableDDLWithOptions("Patient", doris.SchemaOptions{
		DirectoryBuckets: 4,
		TenantBuckets:    8,
	})
	require.True(t, ok)
	assert.Contains(t, patientDDL, "BUCKETS 8")
}
