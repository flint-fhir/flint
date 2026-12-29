package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/postgres"
	"github.com/flint-fhir/flint/store/sqlite"
)

func parsePostgresPoolConfig(getenv func(string) string) (postgres.PoolConfig, error) {
	return postgres.ParsePoolConfigFromEnv(getenv)
}

func openDorisStore(getenv func(string) string, openDB func(driverName, dsn string) (*sql.DB, error)) (*doris.Store, func(), error) {
	groupCommit, err := doris.ParseGroupCommitMode(getenv("FLINT_DORIS_GROUP_COMMIT"))
	if err != nil {
		return nil, nil, err
	}
	rawIsolation := strings.TrimSpace(getenv("FLINT_DORIS_TENANT_ISOLATION"))
	if rawIsolation == "" {
		rawIsolation = strings.TrimSpace(getenv("FLINT_TENANT_ISOLATION"))
	}
	isolation, err := doris.ParseTenantIsolationMode(rawIsolation)
	if err != nil {
		return nil, nil, err
	}
	autoProvision := isolation == doris.TenantIsolationDatabase
	if rawAuto := strings.TrimSpace(getenv("FLINT_DORIS_AUTO_PROVISION")); rawAuto != "" {
		autoProvision, err = parseOptionalBool(rawAuto, "FLINT_DORIS_AUTO_PROVISION")
		if err != nil {
			return nil, nil, err
		}
	}
	repNum := 1
	if rawRep := strings.TrimSpace(getenv("FLINT_DORIS_REPLICATION_NUM")); rawRep != "" {
		repNum, err = parseOptionalInt(rawRep, "FLINT_DORIS_REPLICATION_NUM")
		if err != nil {
			return nil, nil, err
		}
		if repNum < 1 {
			return nil, nil, fmt.Errorf("invalid FLINT_DORIS_REPLICATION_NUM %q: must be >= 1", rawRep)
		}
	}
	tenantBuckets := doris.DefaultTenantBuckets
	if rawBuckets := strings.TrimSpace(getenv("FLINT_DORIS_TENANT_BUCKETS")); rawBuckets != "" {
		tenantBuckets, err = parseOptionalInt(rawBuckets, "FLINT_DORIS_TENANT_BUCKETS")
		if err != nil {
			return nil, nil, err
		}
		if tenantBuckets < 1 {
			return nil, nil, fmt.Errorf("invalid FLINT_DORIS_TENANT_BUCKETS %q: must be >= 1", rawBuckets)
		}
	}
	colocateGroup := strings.TrimSpace(getenv("FLINT_DORIS_COLOCATE_GROUP"))
	if colocateGroup == "" {
		colocateGroup = doris.DefaultColocateGroup
	}
	storageVault := strings.TrimSpace(getenv("FLINT_DORIS_STORAGE_VAULT"))
	groupCommitIntervalMs, err := parseOptionalInt(getenv("FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS"), "FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS")
	if err != nil {
		return nil, nil, err
	}
	if groupCommitIntervalMs < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_GROUP_COMMIT_INTERVAL_MS %d: must be >= 0", groupCommitIntervalMs)
	}
	requireNonRoot, err := parseOptionalBool(getenv("FLINT_DORIS_REQUIRE_NON_ROOT"), "FLINT_DORIS_REQUIRE_NON_ROOT")
	if err != nil {
		return nil, nil, err
	}
	execMemLimit, err := parseOptionalInt64(getenv("FLINT_DORIS_EXEC_MEM_LIMIT"), "FLINT_DORIS_EXEC_MEM_LIMIT")
	if err != nil {
		return nil, nil, err
	}
	cpuThreads, err := parseOptionalInt(getenv("FLINT_DORIS_CPU_THREADS"), "FLINT_DORIS_CPU_THREADS")
	if err != nil {
		return nil, nil, err
	}
	queryTimeout, err := parseOptionalInt(getenv("FLINT_DORIS_QUERY_TIMEOUT"), "FLINT_DORIS_QUERY_TIMEOUT")
	if err != nil {
		return nil, nil, err
	}
	limits := doris.ResourceLimits{
		WorkloadGroup:   strings.TrimSpace(getenv("FLINT_DORIS_WORKLOAD_GROUP")),
		ComputeGroup:    strings.TrimSpace(getenv("FLINT_DORIS_COMPUTE_GROUP")),
		ExecMemLimit:    execMemLimit,
		CPUThreads:      cpuThreads,
		QueryTimeoutSec: queryTimeout,
	}
	if err := limits.Validate(); err != nil {
		return nil, nil, err
	}

	auditBufferEnabled := false
	hasAuditBufferEnv := false
	if rawAuditBuf := strings.TrimSpace(getenv("FLINT_DORIS_AUDIT_BUFFER")); rawAuditBuf != "" {
		hasAuditBufferEnv = true
		auditBufferEnabled, err = parseOptionalBool(rawAuditBuf, "FLINT_DORIS_AUDIT_BUFFER")
		if err != nil {
			return nil, nil, err
		}
	}
	auditFlushInterval, err := parseOptionalDuration(getenv("FLINT_DORIS_AUDIT_FLUSH_INTERVAL"), "FLINT_DORIS_AUDIT_FLUSH_INTERVAL")
	if err != nil {
		return nil, nil, err
	}
	if auditFlushInterval < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_FLUSH_INTERVAL %v: must be >= 0", auditFlushInterval)
	}
	auditBatchSize, err := parseOptionalInt(getenv("FLINT_DORIS_AUDIT_BATCH_SIZE"), "FLINT_DORIS_AUDIT_BATCH_SIZE")
	if err != nil {
		return nil, nil, err
	}
	if auditBatchSize < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_BATCH_SIZE %d: must be >= 0", auditBatchSize)
	}
	auditQueueSize, err := parseOptionalInt(getenv("FLINT_DORIS_AUDIT_QUEUE_SIZE"), "FLINT_DORIS_AUDIT_QUEUE_SIZE")
	if err != nil {
		return nil, nil, err
	}
	if auditQueueSize < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_AUDIT_QUEUE_SIZE %d: must be >= 0", auditQueueSize)
	}

	streamLoadAddr := strings.TrimSpace(getenv("FLINT_DORIS_HTTP_ADDR"))
	streamLoadTimeout, err := parseOptionalDuration(getenv("FLINT_DORIS_STREAM_LOAD_TIMEOUT"), "FLINT_DORIS_STREAM_LOAD_TIMEOUT")
	if err != nil {
		return nil, nil, err
	}
	if streamLoadTimeout < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_STREAM_LOAD_TIMEOUT %v: must be >= 0", streamLoadTimeout)
	}
	streamLoadBatchThreshold, err := parseOptionalInt(getenv("FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD"), "FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD")
	if err != nil {
		return nil, nil, err
	}
	if streamLoadBatchThreshold < 0 {
		return nil, nil, fmt.Errorf("invalid FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD %d: must be >= 0", streamLoadBatchThreshold)
	}
	streamLoadCfg := doris.StreamLoadConfig{
		HTTPAddr:       streamLoadAddr,
		Timeout:        streamLoadTimeout,
		BatchThreshold: streamLoadBatchThreshold,
	}
	if err := doris.ValidateStreamLoadConfig(streamLoadCfg); err != nil {
		return nil, nil, err
	}

	dbName := strings.TrimSpace(getenv("FLINT_DORIS_DATABASE"))
	var (
		dorisDB                *sql.DB
		lockDB                 *sql.DB
		ds                     *doris.Store
		sessionGroupConfigured bool
	)
	closeDBs := func() {
		if ds != nil {
			_ = ds.Close()
		}
		if lockDB != nil {
			_ = lockDB.Close()
		}
		if dorisDB != nil {
			_ = dorisDB.Close()
		}
	}

	dorisDSN := strings.TrimSpace(getenv("FLINT_DORIS_DSN"))
	if dorisDSN != "" {
		if dbName == "" {
			if parsedDB := doris.ExtractDSNDatabase(dorisDSN); parsedDB != "" {
				dbName = parsedDB
			}
		}
		normalizedDSN, err := doris.NormalizeDSN(dorisDSN, doris.DSNOptions{
			DefaultDatabase:              dbName,
			GroupCommit:                  groupCommit,
			RequireNonRoot:               requireNonRoot,
			EnableUniqueKeyPartialUpdate: true,
		})
		if err != nil {
			return nil, nil, err
		}
		dorisDB, err = openDB("mysql", normalizedDSN)
		if err != nil {
			return nil, nil, fmt.Errorf("open doris db: %w", err)
		}
		doris.ConfigurePool(dorisDB, 0, 0, 0, 0)
		if err := pingDBWithTimeout(dorisDB, 15*time.Second); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ping doris db: %w", err)
		}
		if err := doris.RunMigrationsWithOptions(context.Background(), dorisDB, doris.MigrationOptions{
			Database:              dbName,
			TenantIsolation:       isolation,
			ReplicationNum:        repNum,
			TenantBuckets:         tenantBuckets,
			ColocateGroup:         colocateGroup,
			StorageVaultName:      storageVault,
			GroupCommitIntervalMs: groupCommitIntervalMs,
		}); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("run doris migrations: %w", err)
		}
		sessionGroupConfigured = true
	}

	if !hasAuditBufferEnv {
		auditBufferEnabled = dorisDB != nil
	}

	opts := []doris.Option{
		doris.WithGroupCommit(groupCommit),
		doris.WithDatabase(dbName),
		doris.WithTenantIsolation(isolation),
		doris.WithAutoProvision(autoProvision),
		doris.WithReplicationNum(repNum),
		doris.WithTenantBuckets(tenantBuckets),
		doris.WithColocateGroup(colocateGroup),
		doris.WithStorageVaultName(storageVault),
		doris.WithGroupCommitIntervalMs(groupCommitIntervalMs),
		doris.WithResourceLimits(limits),
		doris.WithSessionGroupCommitConfigured(sessionGroupConfigured),
		doris.WithAuditBuffer(doris.AuditBufferConfig{
			Enabled:       auditBufferEnabled,
			FlushInterval: auditFlushInterval,
			MaxBatchSize:  auditBatchSize,
			MaxQueueSize:  auditQueueSize,
		}),
	}
	if streamLoadAddr != "" {
		if dorisDSN != "" {
			slUser, slPass, err := doris.ParseDSNCredentials(dorisDSN)
			if err != nil {
				closeDBs()
				return nil, nil, err
			}
			streamLoadCfg.User = slUser
			streamLoadCfg.Password = slPass
		}
		opts = append(opts, doris.WithStreamLoad(streamLoadCfg))
	}

	if lockPGDSN := strings.TrimSpace(getenv("FLINT_DORIS_LOCK_POSTGRES_DSN")); lockPGDSN != "" {
		pgPoolCfg, err := parsePostgresPoolConfig(getenv)
		if err != nil {
			closeDBs()
			return nil, nil, err
		}
		lockDB, err = openDB("postgres", lockPGDSN)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("open doris lock postgres db: %w", err)
		}
		postgres.ConfigurePool(lockDB, pgPoolCfg)
		if err := pingDBWithTimeout(lockDB, 15*time.Second); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ping doris lock postgres db: %w", err)
		}
		locker, err := doris.NewPostgresRowLocker(lockDB)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("create doris row locker: %w", err)
		}
		if err := locker.EnsureTable(context.Background()); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ensure doris row lock table: %w", err)
		}
		pgState, err := doris.NewPostgresClusterStateBackend(lockDB)
		if err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("create doris postgres cluster state backend: %w", err)
		}
		if err := pgState.EnsureTable(context.Background()); err != nil {
			closeDBs()
			return nil, nil, fmt.Errorf("ensure doris postgres cluster state table: %w", err)
		}
		opts = append(opts, doris.WithRowLocker(locker), doris.WithClusterStateBackend(pgState))
	}

	ds = doris.New(dorisDB, opts...)
	return ds, closeDBs, nil
}

func pingDBWithTimeout(db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return db.PingContext(ctx)
}

func openSQLiteStore(cliDSN string, getenv func(string) string, openDB func(driverName, dsn string) (*sql.DB, error)) (*sqlite.Store, *sql.DB, error) {
	journalMode, err := sqlite.ParseJournalMode(getenv("FLINT_SQLITE_JOURNAL_MODE"))
	if err != nil {
		return nil, nil, err
	}
	sqliteDSN := strings.TrimSpace(cliDSN)
	if sqliteDSN == "" {
		sqliteDSN = strings.TrimSpace(getenv("FLINT_SQLITE_DSN"))
	}
	var sqliteDB *sql.DB
	if sqliteDSN != "" && sqliteDSN != ":memory:" {
		sqliteDB, err = openDB("sqlite", sqliteDSN)
		if err != nil {
			return nil, nil, fmt.Errorf("open sqlite db: %w", err)
		}
		sqliteDB.SetMaxOpenConns(1)
		if err := pingDBWithTimeout(sqliteDB, 15*time.Second); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("ping sqlite db: %w", err)
		}
		if err := sqlite.RunMigrations(context.Background(), sqliteDB, journalMode); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("run sqlite migrations: %w", err)
		}
	}
	ss := sqlite.New(
		sqliteDB,
		sqlite.WithJournalMode(journalMode),
		sqlite.WithDSN(sqliteDSN),
	)
	if sqliteDB != nil {
		if err := ss.LoadFromDB(context.Background()); err != nil {
			_ = sqliteDB.Close()
			return nil, nil, fmt.Errorf("load sqlite state from db: %w", err)
		}
	}
	return ss, sqliteDB, nil
}

func parseHybridOutboxInterval(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv("FLINT_HYBRID_OUTBOX_INTERVAL"))
	if raw == "" {
		return 5 * time.Second, nil
	}
	switch strings.ToLower(raw) {
	case "0", "off", "false", "disabled":
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid FLINT_HYBRID_OUTBOX_INTERVAL %q: must be a non-negative duration (e.g. 5s) or 0/off to disable", raw)
	}
	if d == 0 {
		return 0, nil
	}
	return d, nil
}
