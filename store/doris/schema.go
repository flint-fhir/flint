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
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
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
const DefaultDirectoryBuckets = 2

// DefaultConfigBuckets is the default bucket count for low-volume config/control tables.
const DefaultConfigBuckets = 1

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
	DirectoryBuckets      int
	ConfigBuckets         int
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

func (o SchemaOptions) effectiveDirectoryBuckets() int {
	if o.DirectoryBuckets <= 0 {
		return DefaultDirectoryBuckets
	}
	return o.DirectoryBuckets
}

func (o SchemaOptions) effectiveConfigBuckets() int {
	if o.ConfigBuckets <= 0 {
		return DefaultConfigBuckets
	}
	return o.ConfigBuckets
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
// colocation, sequence_col, AUTO LIST partition, and replication settings.
func renderDorisTableDDL(desc dorisschema.DorisTableDescriptor, opts SchemaOptions) string {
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
	buckets := opts.effectiveDirectoryBuckets()
	colocateGroup := ""
	switch desc.BucketTier {
	case "TENANT_CONFIG_BUCKETS":
		buckets = opts.effectiveConfigBuckets()
	case "TENANT_SMALL_BUCKETS":
		buckets = opts.effectiveDirectoryBuckets()
	case "TENANT_BUCKETS":
		buckets = opts.effectiveTenantBuckets()
	default:
		if desc.ColocateGroup != "" {
			buckets = opts.effectiveTenantBuckets()
		}
	}
	if desc.ColocateGroup != "" {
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
