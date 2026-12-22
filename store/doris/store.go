package doris

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	mathrand "math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/store"
)

const (
	dorisInsertBatchChunkSize       = 100
	defaultWriteMaxAttempts         = 4
	defaultWriteRetryBaseDelay      = 100 * time.Millisecond
	maxWriteRetryDelay              = 2 * time.Second
	DefaultAnalyticsRefreshCooldown = 15 * time.Second
)

// Option configures an Apache Doris Store.
type Option func(*Store)

// WithGroupCommit configures the Doris group_commit mode ("sync_mode", "async_mode", or "off_mode").
func WithGroupCommit(mode GroupCommitMode) Option {
	return func(s *Store) {
		if mode != "" {
			s.groupCommit = mode
		}
	}
}

// WithDatabase configures the target Doris database name (default: "flint").
func WithDatabase(dbName string) Option {
	return func(s *Store) {
		if trimmed := strings.TrimSpace(dbName); trimmed != "" {
			s.database = trimmed
		}
	}
}

// WithTenantIsolation configures multi-tenant isolation ("shared" tables vs "database" `tenant_<slug>`).
func WithTenantIsolation(mode TenantIsolationMode) Option {
	return func(s *Store) {
		if mode == TenantIsolationShared || mode == TenantIsolationDatabase {
			s.tenantIsolation = mode
		}
	}
}

// WithAutoProvision enables or disables on-demand `tenant_<slug>` database/table provisioning.
func WithAutoProvision(enabled bool) Option {
	return func(s *Store) {
		s.autoProvision = enabled
	}
}

// WithReplicationNum configures the Apache Doris table `replication_num` property (default: 1).
func WithReplicationNum(n int) Option {
	return func(s *Store) {
		if n > 0 {
			s.replicationNum = n
		}
	}
}

// WithResourceLimits configures statement-level Doris `SELECT /*+ SET_VAR(...) */` query hints.
func WithResourceLimits(limits ResourceLimits) Option {
	return func(s *Store) {
		s.resourceLimits = limits
	}
}

// WithRowLocker attaches a distributed RowLocker for multi-replica lease coordination.
func WithRowLocker(locker RowLocker) Option {
	return func(s *Store) {
		s.rowLocker = locker
	}
}

// WithClusterStateBackend attaches an external OLTP backend (such as PostgresClusterStateBackend)
// for high-churn OAuth grants, refresh tokens, revocations, replay nonces, and cluster state.
func WithClusterStateBackend(backend ClusterStateBackend) Option {
	return func(s *Store) {
		s.clusterState = backend
	}
}

// WithLockTTL configures the lease TTL acquired from RowLocker (default: 15s).
func WithLockTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.lockTTL = ttl
		}
	}
}

// WithDirectSQL controls whether Store executes reads/searches directly against the
// backing Apache Doris *sql.DB (defaults to true whenever db != nil).
func WithDirectSQL(enabled bool) Option {
	return func(s *Store) {
		s.directSQL = enabled
	}
}

// WithSessionGroupCommitConfigured marks that the underlying DSN already configures
// session `group_commit` on connect, avoiding per-INSERT session SET round-trips.
func WithSessionGroupCommitConfigured(configured bool) Option {
	return func(s *Store) {
		s.sessionGroupCommitConfigured = configured
	}
}

// WithWriteRetry configures bounded retry attempts and base backoff delay for transient
// Apache Doris write-path backpressure errors (e.g. -235 too many tablet versions).
func WithWriteRetry(maxAttempts int, baseDelay time.Duration) Option {
	return func(s *Store) {
		if maxAttempts > 0 {
			s.writeMaxAttempts = maxAttempts
		}
		if baseDelay > 0 {
			s.writeRetryBaseDelay = baseDelay
		}
	}
}

// WithTenantBuckets configures the uniform bucket count for all azra_patient_group tables (default: 16).
func WithTenantBuckets(n int) Option {
	return func(s *Store) {
		if n > 0 {
			s.tenantBuckets = n
		}
	}
}

// WithColocateGroup configures the Apache Doris colocation group name (default: "azra_patient_group").
func WithColocateGroup(group string) Option {
	return func(s *Store) {
		if trimmed := strings.TrimSpace(group); trimmed != "" {
			s.colocateGroup = trimmed
		}
	}
}

// WithStorageVaultName configures the optional Doris cloud storage_vault_name table property.
func WithStorageVaultName(vault string) Option {
	return func(s *Store) {
		if trimmed := strings.TrimSpace(vault); trimmed != "" {
			s.storageVaultName = trimmed
		}
	}
}

// WithGroupCommitIntervalMs sets the optional Doris table property `group_commit_interval_ms`
// (for example 200ms in AzraOne) on auto-provisioned tenant tables.
func WithGroupCommitIntervalMs(ms int) Option {
	return func(s *Store) {
		if ms > 0 {
			s.groupCommitIntervalMs = ms
		}
	}
}

// WithAnalyticsRefreshCooldown configures the per-tenant debounce cooldown window
// for RefreshAnalyticsMTMVs (default: 15s; 0 disables debouncing).
func WithAnalyticsRefreshCooldown(d time.Duration) Option {
	return func(s *Store) {
		if d < 0 {
			d = 0
		}
		s.analyticsRefreshCooldown = d
		s.analyticsRefreshCooldownSet = true
	}
}

// WithAnalyticsRefreshClock overrides the clock used by RefreshAnalyticsMTMVs
// cooldown tracking (intended for deterministic tests).
func WithAnalyticsRefreshClock(now func() time.Time) Option {
	return func(s *Store) {
		if now != nil {
			s.nowFunc = now
		}
	}
}

type storedEntry struct {
	stub     rowStub
	encoded  *EncodedResource
	indexes  *store.SearchIndexes
	rawProto []byte
}

func (e storedEntry) protoBytes() []byte {
	if e.stub.isDeleted {
		return nil
	}
	if len(e.rawProto) > 0 {
		return append([]byte(nil), e.rawProto...)
	}
	if e.encoded != nil {
		b, err := DecodeResourceFromDoris(
			e.stub.resType,
			e.encoded.CoreRow,
			e.encoded.IndexRow,
			e.encoded.ObsComponents,
			e.encoded.PatientIdentifiers,
			e.encoded.Extensions,
			e.encoded.Elements,
		)
		if err == nil {
			return b
		}
	}
	return nil
}

// Store implements store.Store and store.AnalyticalStore on Apache Doris.
//
// Because Apache Doris is a columnar MPP engine using Unique Key Merge-on-Write (MoW)
// without row-level SELECT FOR UPDATE or pg_advisory_xact_lock, Store coordinates
// optimistic concurrency (If-Match), TOCTOU-free conditional operations (If-None-Exist),
// and compensating transaction bundle rollback via an optional distributed RowLocker
// (or in-process sharded coordinator when single-replica) before flushing mutations
// with Doris Group Commit.
type Store struct {
	db                           *sql.DB
	database                     string
	groupCommit                  GroupCommitMode
	tenantIsolation              TenantIsolationMode
	autoProvision                bool
	replicationNum               int
	tenantBuckets                int
	colocateGroup                string
	storageVaultName             string
	groupCommitIntervalMs        int
	resourceLimits               ResourceLimits
	rowLocker                    RowLocker
	clusterState                 ClusterStateBackend
	lockTTL                      time.Duration
	directSQL                    bool
	sessionGroupCommitConfigured bool
	writeMaxAttempts             int
	writeRetryBaseDelay          time.Duration
	auditBufCfg                  AuditBufferConfig
	auditBuf                     *auditBuffer
	streamLoadCfg                StreamLoadConfig
	streamLoader                 *streamLoader
	streamLoadInitErr            error

	provisionMu        sync.Mutex
	provisionedTenants sync.Map

	// Sharded per-tenant bundle RWMutex: standalone mutators hold RLock on their tenant's
	// stripe; ExecuteTransactionBundle holds Lock on that tenant's stripe so one tenant's
	// transaction Bundle never stalls concurrent writes for other tenants.
	txStripes [64]sync.RWMutex

	// Sharded concurrency coordinator for TOCTOU-free conditional writes & If-Match checks
	stripes [64]sync.Mutex

	analyticsRefreshCooldown    time.Duration
	analyticsRefreshCooldownSet bool
	nowFunc                     func() time.Time
	analyticsRefreshMu          sync.Mutex
	analyticsRefreshStates      map[string]*tenantAnalyticsRefreshState

	mu             sync.RWMutex
	resources      map[string]storedEntry            // key: tenantID + "|" + resType + "|" + resID
	history        map[string][]store.ResourceRecord // key: tenantID + "|" + resType + "|" + resID
	audits         map[string][]store.AuditRecord    // key: tenantID
	authCodes      map[string]store.OAuthAuthCodeRecord
	refreshTokens  map[string]store.OAuthRefreshTokenRecord
	revokedTokens  map[string]time.Time
	exportJobs     map[string]store.ExportJobRecord // key: tenantID + "|" + jobID
	clusterSecrets map[string][]byte
	clusterStates  map[string]store.ClusterStateRecord
	sqlLog         []string
}

var (
	_ store.Store           = (*Store)(nil)
	_ store.AnalyticalStore = (*Store)(nil)
)

// New creates a new Zero-JSON, Zero-Blob Apache Doris store.
func New(db *sql.DB, opts ...Option) *Store {
	s := &Store{
		db:                       db,
		database:                 "flint",
		groupCommit:              GroupCommitSync,
		tenantIsolation:          TenantIsolationShared,
		replicationNum:           1,
		tenantBuckets:            DefaultTenantBuckets,
		colocateGroup:            DefaultColocateGroup,
		lockTTL:                  defaultRowLockTTL,
		directSQL:                db != nil,
		writeMaxAttempts:         defaultWriteMaxAttempts,
		writeRetryBaseDelay:      defaultWriteRetryBaseDelay,
		analyticsRefreshCooldown: DefaultAnalyticsRefreshCooldown,
		nowFunc:                  time.Now,
		analyticsRefreshStates:   make(map[string]*tenantAnalyticsRefreshState),
		resources:                make(map[string]storedEntry),
		history:                  make(map[string][]store.ResourceRecord),
		audits:                   make(map[string][]store.AuditRecord),
		authCodes:                make(map[string]store.OAuthAuthCodeRecord),
		refreshTokens:            make(map[string]store.OAuthRefreshTokenRecord),
		revokedTokens:            make(map[string]time.Time),
		exportJobs:               make(map[string]store.ExportJobRecord),
		clusterSecrets:           make(map[string][]byte),
		clusterStates:            make(map[string]store.ClusterStateRecord),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.auditBufCfg.Enabled && s.db != nil {
		s.auditBuf = newAuditBuffer(s, s.auditBufCfg)
	}
	if strings.TrimSpace(s.streamLoadCfg.HTTPAddr) != "" {
		loader, err := newStreamLoader(s.streamLoadCfg)
		if err != nil {
			s.streamLoadInitErr = err
		} else {
			s.streamLoader = loader
		}
	}
	return s
}

// Close flushes any buffered audit events and stops background store workers.
func (s *Store) Close() error {
	if s == nil || s.auditBuf == nil {
		return nil
	}
	return s.auditBuf.close()
}

// FlushAuditBuffer synchronously flushes queued audit events to Doris.
func (s *Store) FlushAuditBuffer(ctx context.Context) error {
	if s == nil || s.auditBuf == nil {
		return nil
	}
	return s.auditBuf.flush(ctx)
}

// AuditBufferStats returns queue depth and flush/drop counters when buffered audit writing is enabled.
func (s *Store) AuditBufferStats() (AuditBufferStats, bool) {
	if s == nil || s.auditBuf == nil {
		return AuditBufferStats{}, false
	}
	return s.auditBuf.stats(), true
}

// StreamLoadEnabled reports whether native Apache Doris HTTP Stream Load transport is configured.
func (s *Store) StreamLoadEnabled() bool {
	return s != nil && s.streamLoader != nil
}

// StreamLoadStats returns cumulative Stream Load request and throughput counters.
func (s *Store) StreamLoadStats() StreamLoadStats {
	if s == nil || s.streamLoader == nil {
		return StreamLoadStats{}
	}
	return s.streamLoader.stats()
}

func (s *Store) tenantTxMu(tenantID string) *sync.RWMutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(tenantID))
	return &s.txStripes[int(h.Sum32()%uint32(len(s.txStripes)))]
}

// BackendName returns the canonical identifier of this analytical and operational backend.
func (s *Store) BackendName() string {
	return string(store.BackendDoris)
}

// DBStats returns Apache Doris connection pool statistics for Prometheus scraping.
func (s *Store) DBStats() (store.DBPoolStats, bool) {
	if s == nil || s.db == nil {
		return store.DBPoolStats{}, false
	}
	st := s.db.Stats()
	return store.DBPoolStats{
		MaxOpenConnections: st.MaxOpenConnections,
		OpenConnections:    st.OpenConnections,
		InUse:              st.InUse,
		Idle:               st.Idle,
		WaitCount:          st.WaitCount,
		WaitDuration:       st.WaitDuration,
	}, true
}

// GroupCommit returns the configured Doris group_commit mode.
func (s *Store) GroupCommit() GroupCommitMode {
	if s == nil || s.groupCommit == "" {
		return GroupCommitSync
	}
	return s.groupCommit
}

// Database returns the configured Doris database name.
func (s *Store) Database() string {
	if s == nil || s.database == "" {
		return "flint"
	}
	return s.database
}

// TenantIsolation returns the configured Doris multi-tenant isolation mode.
func (s *Store) TenantIsolation() TenantIsolationMode {
	if s == nil || s.tenantIsolation == "" {
		return TenantIsolationShared
	}
	return s.tenantIsolation
}

// ResourceLimits returns the configured statement-level Doris resource limits.
func (s *Store) ResourceLimits() ResourceLimits {
	if s == nil {
		return ResourceLimits{}
	}
	return s.resourceLimits
}

// DirectSQL reports whether reads and searches execute directly against Doris SQL.
func (s *Store) DirectSQL() bool {
	return s != nil && s.directSQL && s.db != nil
}

// ExecutedStatements returns a snapshot of the Doris SQL statements executed by this Store.
func (s *Store) ExecutedStatements() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.sqlLog))
	copy(out, s.sqlLog)
	return out
}

func (s *Store) stripeIndex(tenantID, resType string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(tenantID))
	_, _ = h.Write([]byte{':'})
	_, _ = h.Write([]byte(resType))
	return int(h.Sum32() % uint32(len(s.stripes)))
}

func (s *Store) lockTenantResourceType(tenantID, resType string) func() {
	idx := s.stripeIndex(tenantID, resType)
	s.stripes[idx].Lock()
	return s.stripes[idx].Unlock
}

func (s *Store) lockBatchStripes(inputs []store.ResourceInput) func() {
	seen := make(map[int]struct{}, len(inputs))
	indices := make([]int, 0, len(inputs))
	for _, in := range inputs {
		idx := s.stripeIndex(in.TenantID, in.ResType)
		if _, ok := seen[idx]; !ok {
			seen[idx] = struct{}{}
			indices = append(indices, idx)
		}
	}
	slices.Sort(indices)
	for _, idx := range indices {
		s.stripes[idx].Lock()
	}
	return func() {
		for i := len(indices) - 1; i >= 0; i-- {
			s.stripes[indices[i]].Unlock()
		}
	}
}

func resKey(tenantID, resType, resID string) string {
	return tenantID + "|" + resType + "|" + resID
}

func (s *Store) recordSQL(stmt string) {
	s.mu.Lock()
	if len(s.sqlLog) < 1024 {
		s.sqlLog = append(s.sqlLog, stmt)
	}
	s.mu.Unlock()
}

// EnsureTenantDatabase creates and migrates the isolated `tenant_<slug>` database when
// configured with TenantIsolationDatabase and WithAutoProvision(true).
func (s *Store) EnsureTenantDatabase(ctx context.Context, tenantID string) (string, error) {
	if s == nil || s.tenantIsolation != TenantIsolationDatabase {
		return "", nil
	}
	dbName, err := DatabaseFromSlug(tenantID)
	if err != nil {
		return "", err
	}
	if _, ok := s.provisionedTenants.Load(dbName); ok {
		return dbName, nil
	}
	if s.db == nil || !s.autoProvision {
		return dbName, nil
	}
	s.provisionMu.Lock()
	defer s.provisionMu.Unlock()
	if _, ok := s.provisionedTenants.Load(dbName); ok {
		return dbName, nil
	}
	createDBStmt := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s`", dbName)
	if err := s.execDorisSQL(ctx, createDBStmt); err != nil {
		return "", fmt.Errorf("doris auto-provision database %s: %w", dbName, err)
	}
	for i, ddl := range TenantSchemaDDL(SchemaOptions{
		ReplicationNum:        s.replicationNum,
		TenantBuckets:         s.tenantBuckets,
		ColocateGroup:         s.colocateGroup,
		StorageVaultName:      s.storageVaultName,
		GroupCommitIntervalMs: s.groupCommitIntervalMs,
	}) {
		qStmt, err := QualifyCreateTableDDL(ddl, dbName)
		if err != nil {
			return "", fmt.Errorf("doris auto-provision table[%d] in %s: %w", i, dbName, err)
		}
		if err := s.execDorisSQL(ctx, qStmt); err != nil {
			return "", fmt.Errorf("doris auto-provision table[%d] in %s: %w", i, dbName, err)
		}
	}
	s.provisionedTenants.Store(dbName, true)
	return dbName, nil
}

func (s *Store) tenantTableRef(ctx context.Context, tenantID, baseTable string) (string, error) {
	if s.tenantIsolation == TenantIsolationDatabase {
		dbName, err := s.EnsureTenantDatabase(ctx, tenantID)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("`%s`.`%s`", dbName, baseTable), nil
	}
	return baseTable, nil
}

func (s *Store) clusterTableRef(baseTable string) (string, error) {
	if s.tenantIsolation == TenantIsolationDatabase && strings.TrimSpace(s.database) != "" {
		dbName := strings.TrimSpace(s.database)
		if err := ValidateIdentifier(dbName); err != nil {
			return "", err
		}
		return fmt.Sprintf("`%s`.`%s`", dbName, baseTable), nil
	}
	return baseTable, nil
}

func (s *Store) acquireRowLock(ctx context.Context, lockKey string) (func(), error) {
	if s.rowLocker == nil || strings.TrimSpace(lockKey) == "" {
		return func() {}, nil
	}
	ttl := s.lockTTL
	if ttl <= 0 {
		ttl = defaultRowLockTTL
	}
	release, err := s.rowLocker.Acquire(ctx, lockKey, ttl)
	if err != nil {
		return nil, err
	}
	return func() {
		_ = release(ctx)
	}, nil
}

func isDorisRetryableWriteError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-235") ||
		strings.Contains(msg, "too many versions") ||
		strings.Contains(msg, "version count exceeds")
}

func dorisRetryBackoff(ctx context.Context, attempt int, baseDelay time.Duration) error {
	wait := baseDelay
	if wait <= 0 {
		wait = defaultWriteRetryBaseDelay
	}
	for sft := 0; sft < attempt && wait < maxWriteRetryDelay; sft++ {
		if wait > maxWriteRetryDelay/2 {
			wait = maxWriteRetryDelay
			break
		}
		wait *= 2
	}
	if wait > maxWriteRetryDelay {
		wait = maxWriteRetryDelay
	}
	jitter := time.Duration(mathrand.Int64N(int64(wait/2) + 1))
	timer := time.NewTimer(wait + jitter)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Store) execDorisSQL(ctx context.Context, stmt string, args ...any) error {
	s.recordSQL(stmt)
	if s.db == nil {
		return nil
	}
	trimmedUpper := strings.ToUpper(strings.TrimLeft(stmt, " \t\r\n"))
	isInsert := strings.HasPrefix(trimmedUpper, "INSERT")
	execOnce := func() error {
		if isInsert && s.groupCommit != "" && s.groupCommit != GroupCommitOff && !s.sessionGroupCommitConfigured {
			conn, err := s.db.Conn(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET group_commit = '%s'", s.groupCommit)); err != nil {
				return err
			}
			_, err = conn.ExecContext(ctx, stmt, args...)
			return err
		}
		_, err := s.db.ExecContext(ctx, stmt, args...)
		return err
	}

	maxAttempts := 1
	if isInsert && s.writeMaxAttempts > 1 {
		maxAttempts = s.writeMaxAttempts
	}
	baseDelay := s.writeRetryBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultWriteRetryBaseDelay
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		err := execOnce()
		if err == nil || !isInsert || !isDorisRetryableWriteError(err) || attempt+1 >= maxAttempts {
			return err
		}
		if waitErr := dorisRetryBackoff(ctx, attempt, baseDelay); waitErr != nil {
			return waitErr
		}
	}
	return nil
}

func (s *Store) queryDorisSQL(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	finalQuery := InjectSelectSetVarHint(query, s.resourceLimits.FormatSetVarHint())
	s.recordSQL(finalQuery)
	if s.db == nil {
		return nil, errors.New("doris database handle is nil")
	}
	return s.db.QueryContext(ctx, finalQuery, args...)
}

func nullableTimeArg(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC()
}

// Ping verifies connectivity to the underlying Apache Doris cluster.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.PingContext(ctx)
}
