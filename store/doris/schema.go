// Package doris implements the Zero-JSON, Zero-Blob Apache Doris FHIR R4
// operational and analytical store for Flint v0.9.0.
//
// Core clinical resource types (29 tables) and hot child tables
// (fhir_patient_identifier, fhir_observation_component) are stored as strongly-typed
// flat scalars and native ARRAY<VARCHAR> columns with USING INVERTED indexes on
// Unique Key Merge-on-Write (MoW) tables colocated by Azra patient_id in
// azra_patient_group. Lossless R4 round-trip fidelity (100% HL7 Inferno suites,
// extensions, primitive extensions, contained resources, rare R4 types, and
// historical versions) is provided by colocated fhir_extension,
// fhir_resource_index, fhir_resource_element, and fhir_resource_history tables
// with zero resource_proto_hex blobs and zero JSON/VARIANT/STRUCT columns.
package doris

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

// TenantIsolationMode controls how tenant data is isolated in Apache Doris.
type TenantIsolationMode string

const (
	// TenantIsolationShared stores all tenants in shared tables partitioned/keyed by tenant_id.
	TenantIsolationShared TenantIsolationMode = "shared"
	// TenantIsolationDatabase provisions a dedicated Apache Doris database (`tenant_<slug>`)
	// per tenant while keeping cluster-wide state in the base cluster database.
	TenantIsolationDatabase TenantIsolationMode = "database"
)

// DefaultTenantBuckets is the default uniform bucket count for azra_patient_group tables.
const DefaultTenantBuckets = 16

// DefaultDirectoryBuckets is the default bucket count for non-patient reference directory tables.
const DefaultDirectoryBuckets = 4

// DefaultColocateGroup is the default Apache Doris colocation group shared by all
// patient-scoped core, hot-child, and shared extension/element/index/history tables.
const DefaultColocateGroup = "azra_patient_group"

// ParseTenantIsolationMode parses a Doris tenant isolation mode string.
func ParseTenantIsolationMode(raw string) (TenantIsolationMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "shared", "row":
		return TenantIsolationShared, nil
	case "database", "db", "schema":
		return TenantIsolationDatabase, nil
	default:
		return "", fmt.Errorf("invalid doris tenant isolation mode %q (valid: shared, database)", raw)
	}
}

var (
	dorisIdentRegex      = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
	dorisTenantSlugRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9_]*[a-z0-9])?$`)
)

// ValidateIdentifier validates an unquoted SQL identifier (database/table name) against Doris rules.
func ValidateIdentifier(name string) error {
	if !dorisIdentRegex.MatchString(name) {
		return fmt.Errorf("invalid doris SQL identifier %q: must match ^[a-zA-Z_][a-zA-Z0-9_]{0,62}$", name)
	}
	return nil
}

// DatabaseFromSlug derives the deterministic Doris database name (`tenant_<slug>`) for a tenant slug.
func DatabaseFromSlug(slug string) (string, error) {
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(slug)), "-", "_")
	if len(normalized) == 0 || len(normalized) > 56 || !dorisTenantSlugRegex.MatchString(normalized) {
		return "", fmt.Errorf("invalid doris tenant slug %q: must be 1..56 alphanumeric/hyphen/underscore characters", slug)
	}
	return "tenant_" + normalized, nil
}

// SchemaOptions configures Apache Doris DDL generation.
type SchemaOptions struct {
	ReplicationNum        int
	TenantBuckets         int
	ColocateGroup         string
	StorageVaultName      string
	GroupCommitIntervalMs int
}

func (o SchemaOptions) effectiveReplicationNum() int {
	if o.ReplicationNum <= 0 {
		return 1
	}
	return o.ReplicationNum
}

func (o SchemaOptions) effectiveTenantBuckets() int {
	if o.TenantBuckets <= 0 {
		return DefaultTenantBuckets
	}
	return o.TenantBuckets
}

func (o SchemaOptions) effectiveColocateGroup() string {
	if strings.TrimSpace(o.ColocateGroup) != "" {
		return strings.TrimSpace(o.ColocateGroup)
	}
	return DefaultColocateGroup
}

// MigrationOptions configures Apache Doris schema initialization.
type MigrationOptions struct {
	Database              string
	TenantIsolation       TenantIsolationMode
	ReplicationNum        int
	TenantBuckets         int
	ColocateGroup         string
	StorageVaultName      string
	GroupCommitIntervalMs int
}

// GroupCommitMode configures Apache Doris Group Commit behavior for high-frequency point writes.
type GroupCommitMode string

const (
	// GroupCommitSync batches concurrent writes on the Doris BE and returns once committed.
	GroupCommitSync GroupCommitMode = "sync_mode"
	// GroupCommitAsync buffers writes in Doris WAL and flushes asynchronously for maximum throughput.
	GroupCommitAsync GroupCommitMode = "async_mode"
	// GroupCommitOff disables Doris group commit.
	GroupCommitOff GroupCommitMode = "off_mode"
)

// ParseGroupCommitMode parses a Doris group_commit configuration string.
func ParseGroupCommitMode(raw string) (GroupCommitMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "sync", "sync_mode":
		return GroupCommitSync, nil
	case "async", "async_mode":
		return GroupCommitAsync, nil
	case "off", "off_mode", "false", "disabled", "none":
		return GroupCommitOff, nil
	default:
		return "", fmt.Errorf("invalid doris group commit mode %q (valid: sync_mode, async_mode, off_mode)", raw)
	}
}

// isDorisReservedKeyword matches Apache Doris reserved SQL keywords that require
// backtick quoting when used as column names (for example `system` on fhir_patient_identifier).
func isDorisReservedKeyword(colName string) bool {
	switch strings.ToLower(colName) {
	case "system", "key", "keys", "order", "range", "values", "index", "rank",
		"group", "table", "tables", "database", "databases", "schema", "schemas",
		"partition", "partitions", "buckets", "desc", "describe", "asc", "default",
		"primary", "unique", "duplicate", "aggregate", "check", "references",
		"foreign", "constraint", "select", "from", "where", "join", "inner",
		"left", "right", "full", "outer", "cross", "on", "using", "in", "is",
		"null", "not", "and", "or", "xor", "as", "by", "limit", "offset",
		"having", "union", "intersect", "except", "all", "distinct", "case",
		"when", "then", "else", "end", "exists", "between", "like", "ilike",
		"regexp", "rlike", "div", "mod", "interval", "function", "procedure",
		"trigger", "view", "grant", "revoke", "show", "explain", "use", "set",
		"kill", "load", "export", "backup", "restore", "alter", "create", "drop",
		"truncate", "rename", "replace", "insert", "update", "delete", "merge",
		"into", "over", "window", "rows", "preceding", "following", "current",
		"true", "false", "properties", "inverted", "ngram_bf":
		return true
	default:
		return false
	}
}

func formatDorisIdent(colName string) string {
	if isDorisReservedKeyword(colName) {
		return "`" + colName + "`"
	}
	return colName
}

func formatDorisIdentList(cols []string) string {
	formatted := make([]string, len(cols))
	for i, c := range cols {
		formatted[i] = formatDorisIdent(c)
	}
	return strings.Join(formatted, ", ")
}

// formatDorisSelectList renders a SELECT projection list where Apache Doris ARRAY columns
// are wrapped with `to_json(col) AS col`. Doris's MySQL wire protocol omits backslash escaping
// for inner double quotes inside ARRAY<VARCHAR> text serialization, whereas to_json(col)
// guarantees RFC-8259 JSON for DorisStringArray.Scan (and other Doris array scanners).
func formatDorisSelectList(cols []string, sampleVals []any) string {
	formatted := make([]string, len(cols))
	for i, c := range cols {
		ident := formatDorisIdent(c)
		if i < len(sampleVals) && isDorisArrayValue(sampleVals[i]) {
			formatted[i] = fmt.Sprintf("to_json(%s) AS %s", ident, ident)
			continue
		}
		formatted[i] = ident
	}
	return strings.Join(formatted, ", ")
}

func isDorisArrayValue(v any) bool {
	switch v.(type) {
	case dorisschema.DorisStringArray, *dorisschema.DorisStringArray, []string,
		dorisschema.DorisFloat32Array, *dorisschema.DorisFloat32Array, []float32,
		dorisschema.DorisFloat64Array, *dorisschema.DorisFloat64Array, []float64,
		dorisschema.DorisInt32Array, *dorisschema.DorisInt32Array, []int32,
		dorisschema.DorisInt64Array, *dorisschema.DorisInt64Array, []int64,
		dorisschema.DorisUint64Array, *dorisschema.DorisUint64Array, []uint64,
		dorisschema.DorisBoolArray, *dorisschema.DorisBoolArray, []bool:
		return true
	default:
		return false
	}
}

func reorderDescriptorColumns(cols []dorisschema.DorisColumnDescriptor, uks []string) []dorisschema.DorisColumnDescriptor {
	if len(uks) == 0 {
		return cols
	}
	colByName := make(map[string]dorisschema.DorisColumnDescriptor, len(cols))
	for _, c := range cols {
		colByName[c.ColumnName] = c
	}
	placed := make(map[string]bool, len(uks))
	reordered := make([]dorisschema.DorisColumnDescriptor, 0, len(cols))
	for _, uk := range uks {
		if c, ok := colByName[uk]; ok && !placed[uk] {
			placed[uk] = true
			c.Nullable = false
			reordered = append(reordered, c)
		}
	}
	for _, c := range cols {
		if !placed[c.ColumnName] {
			reordered = append(reordered, c)
		}
	}
	return reordered
}

// renderDorisTableDDL renders an unqualified Apache Doris 4.x CREATE TABLE IF NOT EXISTS
// statement directly from a proto2type DorisTableDescriptor with Flint's cluster, bucket,
// colocation, sequence_col, AUTO LIST partition, store_row_column, and replication settings.
func renderDorisTableDDL(desc dorisschema.DorisTableDescriptor, opts SchemaOptions, isCore bool) string {
	uks := make([]string, 0, len(desc.UniqueKeyColumns))
	ukSet := make(map[string]bool, len(desc.UniqueKeyColumns))
	for _, uk := range desc.UniqueKeyColumns {
		if uk != "" && !ukSet[uk] {
			ukSet[uk] = true
			uks = append(uks, uk)
		}
	}
	orderedCols := reorderDescriptorColumns(desc.Columns, uks)

	seqCol := desc.SequenceCol
	if seqCol == "" {
		for _, c := range orderedCols {
			if c.IsSequenceCol {
				seqCol = c.ColumnName
				break
			}
		}
	}

	colTypes := make(map[string]string, len(orderedCols))
	var bodyLines []string
	for _, c := range orderedCols {
		upperType := strings.ToUpper(strings.TrimSpace(c.DorisType))
		colTypes[c.ColumnName] = upperType
		isSeq := c.IsSequenceCol || (seqCol != "" && c.ColumnName == seqCol)
		notNull := !c.Nullable || ukSet[c.ColumnName] || isSeq

		line := fmt.Sprintf("    %s %s", formatDorisIdent(c.ColumnName), c.DorisType)
		if notNull {
			line += " NOT NULL"
			switch {
			case c.DefaultValue != "":
				line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
			case strings.HasPrefix(upperType, "ARRAY<") && c.ColumnName != "embedding":
				line += ` DEFAULT "[]"`
			case c.ColumnName == "record_status":
				line += ` DEFAULT "ACTIVE"`
			case isSeq:
				line += ` DEFAULT "0"`
			case upperType == "BOOLEAN" && !ukSet[c.ColumnName]:
				line += ` DEFAULT "false"`
			case (upperType == "SMALLINT" || upperType == "INT") && !ukSet[c.ColumnName] && (strings.HasSuffix(c.ColumnName, "_count") || c.ColumnName == "display_order"):
				line += ` DEFAULT "0"`
			}
		} else if c.DefaultValue != "" {
			line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
		}
		bodyLines = append(bodyLines, line)
	}

	seenInv := make(map[string]bool)
	var invCols []string
	for _, c := range orderedCols {
		if c.InvertedIndex && !seenInv[c.ColumnName] {
			seenInv[c.ColumnName] = true
			invCols = append(invCols, c.ColumnName)
		}
	}
	for _, colName := range desc.InvertedIndexColumns {
		if colName != "" && !seenInv[colName] {
			seenInv[colName] = true
			invCols = append(invCols, colName)
		}
	}
	for _, idxCol := range invCols {
		if colTypes[idxCol] == "TEXT" {
			bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_%s_%s (%s) USING INVERTED PROPERTIES ("parser" = "english", "support_phrase" = "true", "lower_case" = "true")`, desc.TableName, idxCol, formatDorisIdent(idxCol)))
		} else {
			bodyLines = append(bodyLines, fmt.Sprintf("    INDEX idx_%s_%s (%s) USING INVERTED", desc.TableName, idxCol, formatDorisIdent(idxCol)))
		}
	}

	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(desc.TableName)
	b.WriteString(" (\n")
	b.WriteString(strings.Join(bodyLines, ",\n"))
	b.WriteString("\n)\n")
	b.WriteString("UNIQUE KEY(")
	b.WriteString(formatDorisIdentList(uks))
	b.WriteString(")\n")

	if desc.TableName == "fhir_resource_index" {
		b.WriteString("AUTO PARTITION BY LIST (res_type) ()\n")
	}

	distCol := desc.DistributedByColumn
	if distCol == "" && len(uks) > 0 {
		distCol = uks[0]
	}
	buckets := DefaultDirectoryBuckets
	colocateGroup := ""
	if desc.ColocateGroup != "" {
		buckets = opts.effectiveTenantBuckets()
		colocateGroup = opts.effectiveColocateGroup()
	}

	b.WriteString("DISTRIBUTED BY HASH(")
	b.WriteString(formatDorisIdent(distCol))
	b.WriteString(") BUCKETS ")
	b.WriteString(strconv.Itoa(buckets))
	b.WriteString("\n")

	var props []string
	if vault := strings.TrimSpace(opts.StorageVaultName); vault != "" {
		props = append(props, fmt.Sprintf(`    "storage_vault_name" = %q`, vault))
	}
	props = append(props, `    "compression" = "zstd"`)
	props = append(props, `    "enable_unique_key_merge_on_write" = "true"`)
	if isCore {
		props = append(props, `    "store_row_column" = "true"`)
	}
	if seqCol != "" {
		props = append(props, fmt.Sprintf(`    "function_column.sequence_col" = %q`, seqCol))
	}
	if colocateGroup != "" {
		props = append(props, fmt.Sprintf(`    "colocate_with" = %q`, colocateGroup))
	}
	if len(desc.BloomFilterColumns) > 0 {
		props = append(props, fmt.Sprintf(`    "bloom_filter_columns" = %q`, strings.Join(desc.BloomFilterColumns, ", ")))
	}
	if opts.GroupCommitIntervalMs > 0 {
		props = append(props, fmt.Sprintf(`    "group_commit_interval_ms" = "%d"`, opts.GroupCommitIntervalMs))
	}
	props = append(props, fmt.Sprintf(`    "replication_num" = "%d"`, opts.effectiveReplicationNum()))

	b.WriteString("PROPERTIES (\n")
	b.WriteString(strings.Join(props, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// CoreResourceTableName returns the strongly-typed Apache Doris table name (e.g. "fhir_observation")
// if resType is one of the 29 core clinical/directory resource types, otherwise false.
func CoreResourceTableName(resType string) (string, bool) {
	return store.CoreResourceTableName(resType)
}

// GenerateResourceTableDDL generates the Zero-JSON, Zero-Blob Apache Doris Unique Key MoW DDL
// for a resource type (the strongly-typed core table for core types, or fhir_resource_index
// when resType is empty or a rare R4 resource type).
func GenerateResourceTableDDL(resType string) string {
	return GenerateResourceTableDDLWithOptions(resType, SchemaOptions{ReplicationNum: 1})
}

// GenerateResourceTableDDLWithOptions generates the Zero-JSON, Zero-Blob Apache Doris table DDL
// with explicit SchemaOptions.
func GenerateResourceTableDDLWithOptions(resType string, opts SchemaOptions) string {
	if cleaned := strings.TrimSpace(resType); cleaned != "" {
		if ddl, ok := CoreResourceTableDDLWithOptions(cleaned, opts); ok {
			return ddl
		}
	}
	return renderDorisTableDDL(dorisschema.FhirResourceIndexRowDorisTable(), opts, false)
}

// CoreResourceTableDDL generates the strongly-typed Apache Doris Unique Key MoW table DDL
// for one of the 29 core clinical/directory resource types.
func CoreResourceTableDDL(resType string) (string, bool) {
	return CoreResourceTableDDLWithOptions(resType, SchemaOptions{ReplicationNum: 1})
}

// CoreResourceTableDDLWithOptions generates the strongly-typed core table DDL with explicit SchemaOptions.
func CoreResourceTableDDLWithOptions(resType string, opts SchemaOptions) (string, bool) {
	spec, ok := LookupCoreTable(resType)
	if !ok {
		return "", false
	}
	return renderDorisTableDDL(spec.Descriptor, opts, true), true
}

// CoreResourceTableDDLs returns all 29 strongly-typed core Apache Doris table DDL statements.
func CoreResourceTableDDLs() []string {
	return CoreResourceTableDDLsWithOptions(SchemaOptions{ReplicationNum: 1})
}

// CoreResourceTableDDLsWithOptions returns all 29 strongly-typed core DDL statements with explicit options.
func CoreResourceTableDDLsWithOptions(opts SchemaOptions) []string {
	ddls := make([]string, 0, len(dorisschema.CoreTablesDorisTables))
	for _, desc := range dorisschema.CoreTablesDorisTables {
		ddls = append(ddls, renderDorisTableDDL(desc, opts, true))
	}
	return ddls
}

// ChildAndSharedTableDDLsWithOptions returns the 6 colocated child and shared lossless storage
// DDLs (fhir_observation_component, fhir_patient_identifier, fhir_extension,
// fhir_resource_index, fhir_resource_element, fhir_resource_history).
func ChildAndSharedTableDDLsWithOptions(opts SchemaOptions) []string {
	ddls := make([]string, 0, len(dorisschema.ChildAndSharedDorisTables))
	for _, desc := range dorisschema.ChildAndSharedDorisTables {
		ddls = append(ddls, renderDorisTableDDL(desc, opts, false))
	}
	return ddls
}

// TenantSchemaDDL returns the 37 tenant-scoped Apache Doris DDL statements:
// 29 core clinical/directory tables + 2 hot child tables + 4 shared lossless tables
// + fhir_audit_event + fhir_export_job.
func TenantSchemaDDL(opts SchemaOptions) []string {
	rep := opts.effectiveReplicationNum()
	stmts := make([]string, 0, 37)
	stmts = append(stmts, CoreResourceTableDDLsWithOptions(opts)...)
	stmts = append(stmts, ChildAndSharedTableDDLsWithOptions(opts)...)
	stmts = append(stmts,
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS fhir_audit_event (
    tenant_id      VARCHAR(64)   NOT NULL,
    audit_id       VARCHAR(64)   NOT NULL,
    recorded       DATETIME(6)   NOT NULL,
    action         VARCHAR(16)   NOT NULL,
    subtype_code   VARCHAR(64)   NOT NULL,
    outcome        VARCHAR(16)   NOT NULL,
    outcome_desc   VARCHAR(1024) NULL,
    http_method    VARCHAR(16)   NULL,
    http_status    INT           NULL,
    request_uri    VARCHAR(1024) NULL,
    agent_subject  VARCHAR(256)  NULL,
    agent_patient  VARCHAR(128)  NULL,
    client_ip      VARCHAR(128)  NULL,
    entity_type    VARCHAR(64)   NULL,
    entity_id      VARCHAR(128)  NULL,
    entity_version VARCHAR(32)   NULL,
    trace_id       VARCHAR(64)   NULL,
    span_id        VARCHAR(32)   NULL,
    INDEX idx_audit_action (action) USING INVERTED,
    INDEX idx_audit_entity (entity_type) USING INVERTED,
    INDEX idx_audit_patient (agent_patient) USING INVERTED
)
UNIQUE KEY(tenant_id, audit_id)
DISTRIBUTED BY HASH(tenant_id, audit_id) BUCKETS 8
PROPERTIES (
    "enable_unique_key_merge_on_write" = "true",
    "replication_num" = "%d"
);`, rep),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS fhir_export_job (
    tenant_id        VARCHAR(64)   NOT NULL,
    job_id           VARCHAR(128)  NOT NULL,
    patient_id       VARCHAR(64)   NULL,
    status           VARCHAR(32)   NULL,
    err_msg          VARCHAR(1024) NULL,
    output_format    VARCHAR(128)  NULL,
    cancel_requested BOOLEAN       NOT NULL DEFAULT "false",
    request_url      VARCHAR(1024) NULL,
    created_at       DATETIME(6)   NOT NULL,
    types_order      STRING        NULL,
    counts           STRING        NULL,
    files_b64        STRING        NULL
)
UNIQUE KEY(tenant_id, job_id)
DISTRIBUTED BY HASH(tenant_id, job_id) BUCKETS 4
PROPERTIES (
    "enable_unique_key_merge_on_write" = "true",
    "replication_num" = "%d"
);`, rep),
	)
	return stmts
}

// ClusterSchemaDDL returns the 2 cluster-global Apache Doris DDL statements
// (`fhir_cluster_secret` and `fhir_cluster_state`) that remain shared across all tenants.
func ClusterSchemaDDL(opts SchemaOptions) []string {
	rep := opts.effectiveReplicationNum()
	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS fhir_cluster_secret (
    secret_key       VARCHAR(128) NOT NULL,
    secret_bytes_hex STRING       NOT NULL,
    created_at       DATETIME(6)  NOT NULL
)
UNIQUE KEY(secret_key)
DISTRIBUTED BY HASH(secret_key) BUCKETS 4
PROPERTIES (
    "enable_unique_key_merge_on_write" = "true",
    "replication_num" = "%d"
);`, rep),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS fhir_cluster_state (
    namespace     VARCHAR(64)  NOT NULL,
    state_key     VARCHAR(256) NOT NULL,
    tenant_id     VARCHAR(64)  NOT NULL DEFAULT "",
    secondary_key VARCHAR(256) NOT NULL DEFAULT "",
    value_hex     STRING       NOT NULL,
    version       BIGINT       NOT NULL DEFAULT 1,
    expires_at    DATETIME(6)  NULL,
    updated_at    DATETIME(6)  NOT NULL
)
UNIQUE KEY(namespace, state_key)
DISTRIBUTED BY HASH(namespace, state_key) BUCKETS 8
PROPERTIES (
    "enable_unique_key_merge_on_write" = "true",
    "replication_num" = "%d"
);`, rep),
	}
}

// SchemaDDL returns all Apache Doris Unique Key Merge-on-Write DDL statements required
// to initialize the Flint v0.9.0 operational and analytical store (37 tenant tables + 2 cluster tables).
func SchemaDDL() []string {
	opts := SchemaOptions{ReplicationNum: 1}
	stmts := TenantSchemaDDL(opts)
	return append(stmts, ClusterSchemaDDL(opts)...)
}

// QualifyCreateTableDDL rewrites a `CREATE TABLE IF NOT EXISTS <tbl>` statement to target “ `<dbName>`.`<tbl>` “.
func QualifyCreateTableDDL(ddl, dbName string) (string, error) {
	if err := ValidateIdentifier(dbName); err != nil {
		return "", err
	}
	const prefix = "CREATE TABLE IF NOT EXISTS "
	idx := strings.Index(ddl, prefix)
	if idx == -1 {
		return "", fmt.Errorf("ddl missing %q prefix", prefix)
	}
	rest := ddl[idx+len(prefix):]
	end := strings.IndexAny(rest, " (\t\r\n")
	if end <= 0 {
		return "", fmt.Errorf("could not extract table name from ddl")
	}
	tbl := rest[:end]
	if err := ValidateIdentifier(tbl); err != nil {
		return "", err
	}
	return ddl[:idx+len(prefix)] + fmt.Sprintf("`%s`.`%s`", dbName, tbl) + rest[end:], nil
}

// RunMigrations applies the Apache Doris Unique Key Merge-on-Write schema DDL statements.
func RunMigrations(ctx context.Context, db *sql.DB) error {
	return RunMigrationsWithOptions(ctx, db, MigrationOptions{})
}

// RunMigrationsWithOptions applies Apache Doris database creation and DDL migrations according to opts.
func RunMigrationsWithOptions(ctx context.Context, db *sql.DB, opts MigrationOptions) error {
	if db == nil {
		return nil
	}
	dbName := strings.TrimSpace(opts.Database)
	if dbName != "" {
		if err := ValidateIdentifier(dbName); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s`", dbName)); err != nil {
			return fmt.Errorf("doris create database %s: %w", dbName, err)
		}
	}
	schemaOpts := SchemaOptions{
		ReplicationNum:        opts.ReplicationNum,
		TenantBuckets:         opts.TenantBuckets,
		ColocateGroup:         opts.ColocateGroup,
		StorageVaultName:      opts.StorageVaultName,
		GroupCommitIntervalMs: opts.GroupCommitIntervalMs,
	}
	var stmts []string
	if opts.TenantIsolation == TenantIsolationDatabase {
		stmts = ClusterSchemaDDL(schemaOpts)
	} else {
		stmts = TenantSchemaDDL(schemaOpts)
		stmts = append(stmts, ClusterSchemaDDL(schemaOpts)...)
	}
	for i, stmt := range stmts {
		execStmt := stmt
		if dbName != "" {
			qStmt, err := QualifyCreateTableDDL(stmt, dbName)
			if err != nil {
				return fmt.Errorf("doris migration[%d]: %w", i, err)
			}
			execStmt = qStmt
		}
		if _, err := db.ExecContext(ctx, execStmt); err != nil {
			return fmt.Errorf("doris migration[%d]: %w", i, err)
		}
	}
	return nil
}

// BuildInvertedSearchSQL compiles a store.SearchParams into a single-table, zero-join,
// zero-blob Apache Doris SQL query using Inverted Index predicates (array_contains) and columnar filters.
func BuildInvertedSearchSQL(params store.SearchParams) (string, []any) {
	var conds []string
	var args []any

	targetTable, isCore := ResolveTableForResourceType(params.ResType)
	selectPrefix := "SELECT res_type, patient_id, res_id, res_version, last_updated"
	if isCore {
		if IsPatientScopedCore(params.ResType) {
			selectPrefix = "SELECT ? AS res_type, patient_id, res_id, res_version, last_updated"
		} else {
			selectPrefix = "SELECT ? AS res_type, '' AS patient_id, res_id, res_version, last_updated"
		}
		args = append(args, params.ResType)
	}

	conds = append(conds, "tenant_id = ?")
	args = append(args, params.TenantID)

	conds = append(conds, "is_deleted = FALSE")

	if !isCore {
		if params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		} else if len(params.ResTypes) > 0 {
			placeholders := make([]string, len(params.ResTypes))
			for i, rt := range params.ResTypes {
				placeholders[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(placeholders, ", ")+")")
		}
	}

	if params.ID != "" {
		var ids []string
		for part := range strings.SplitSeq(params.ID, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
		if len(ids) == 1 {
			conds = append(conds, "res_id = ?")
			args = append(args, ids[0])
		} else if len(ids) > 1 {
			ph := make([]string, len(ids))
			for i, id := range ids {
				ph[i] = "?"
				args = append(args, id)
			}
			conds = append(conds, "res_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	for spName, val := range params.Tokens {
		sys := ""
		code := val
		if parts := strings.SplitN(val, "|", 2); len(parts) == 2 {
			sys, code = parts[0], parts[1]
		}
		conds = append(conds, "array_contains(code_tokens, ?)")
		args = append(args, spName+"="+sys+"|"+code)
	}

	for spName, ref := range params.References {
		conds = append(conds, "array_contains(reference_tokens, ?)")
		args = append(args, spName+"="+ref)
	}

	for spName, strVal := range params.Strings {
		conds = append(conds, "array_contains(string_tokens, ?)")
		args = append(args, spName+"="+strings.ToLower(strings.TrimSpace(strVal)))
	}

	for spName, uriVal := range params.URIs {
		conds = append(conds, "array_contains(uri_tokens, ?)")
		args = append(args, spName+"="+uriVal)
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	query := fmt.Sprintf(
		"%s FROM %s WHERE %s ORDER BY last_updated DESC, res_id ASC LIMIT %d OFFSET %d",
		selectPrefix, targetTable, strings.Join(conds, " AND "), count, offset,
	)
	return query, args
}

func buildDorisArrayLiteral(tokens []string) (string, []any) {
	if len(tokens) == 0 {
		return "[]", nil
	}
	ph := make([]string, len(tokens))
	args := make([]any, len(tokens))
	for i, tok := range tokens {
		ph[i] = "?"
		args[i] = tok
	}
	return "[" + strings.Join(ph, ", ") + "]", args
}

// normalizeSQLArg converts typed-nil pointers to untyped nil and normalizes int32/time
// values so database/sql drivers (real Doris MySQL driver and SQLite test emulator) bind cleanly.
func normalizeSQLArg(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case time.Time:
		return x.UTC()
	case *time.Time:
		if x == nil {
			return nil
		}
		return x.UTC()
	case *string:
		if x == nil {
			return nil
		}
		return *x
	case *bool:
		if x == nil {
			return nil
		}
		return *x
	case *int32:
		if x == nil {
			return nil
		}
		return int64(*x)
	case *int64:
		if x == nil {
			return nil
		}
		return *x
	case *float64:
		if x == nil {
			return nil
		}
		return *x
	case int32:
		return int64(x)
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return nil
			}
			return rv.Elem().Interface()
		}
		return v
	}
}

// buildDorisMultiRowInsertSQL constructs a batch `INSERT INTO <tableRef> (<cols...>) VALUES ...`
// statement, backtick-quoting reserved keywords like `system` and expanding DorisStringArray / []string
// into Doris `[?, ?]` / `[]` array literals.
func buildDorisMultiRowInsertSQL(tableRef string, cols []string, rows [][]any) (string, []any) {
	if len(rows) == 0 || len(cols) == 0 {
		return "", nil
	}
	quotedCols := formatDorisIdentList(cols)
	tuples := make([]string, 0, len(rows))
	args := make([]any, 0, len(rows)*len(cols))

	for _, row := range rows {
		ph := make([]string, len(cols))
		for i := range cols {
			var val any
			if i < len(row) {
				val = row[i]
			}
			switch arr := val.(type) {
			case dorisschema.DorisStringArray:
				expr, aArgs := buildDorisArrayLiteral([]string(arr))
				ph[i] = expr
				args = append(args, aArgs...)
			case []string:
				expr, aArgs := buildDorisArrayLiteral(arr)
				ph[i] = expr
				args = append(args, aArgs...)
			default:
				ph[i] = "?"
				args = append(args, normalizeSQLArg(val))
			}
		}
		tuples = append(tuples, "("+strings.Join(ph, ", ")+")")
	}

	stmt := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s", tableRef, quotedCols, strings.Join(tuples, ", "))
	return stmt, args
}
