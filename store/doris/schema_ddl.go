package doris

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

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
