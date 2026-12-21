package doris

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	mathrand "math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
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

// WriteResource writes a single FHIR resource to Doris Unique Key MoW storage.
func (s *Store) WriteResource(ctx context.Context, input store.ResourceInput) error {
	_, err := s.WriteResourceWithMeta(ctx, input)
	return err
}

// WriteResourceWithMeta writes a single FHIR resource, enforcing ExpectedVersion (If-Match)
// and CreateOnly semantics via RowLocker (when attached) and the sharded concurrency coordinator
// before flushing to Doris.
func (s *Store) WriteResourceWithMeta(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if strings.TrimSpace(input.TenantID) == "" {
		return nil, store.ErrNoTenant
	}
	txMu := s.tenantTxMu(input.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(input.TenantID, input.ResType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "res:"+resKey(input.TenantID, input.ResType, input.ResID))
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.writeUnlocked(ctx, input)
}

func (s *Store) resolveInMemoryCanonicalAPIDLocked(tenantID, resType, resID string, protoBytes []byte, idx *store.SearchIndexes) string {
	if strings.EqualFold(resType, "Patient") {
		apid := ExtractCanonicalAPID(protoBytes)
		if apid == "" {
			apid = resID
		}
		return apid
	}
	var pm protoreflect.Message
	if idx == nil && len(protoBytes) > 0 {
		if md := fhirutil.AllR4ResourceDescriptors()[resType]; md != nil {
			dyn := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(protoBytes, dyn); err == nil {
				pm = dyn.ProtoReflect()
			}
		}
	}
	patRefID, _ := extractPrimaryRefs(resType, resID, idx, pm)
	if patRefID == "" {
		return ""
	}
	if patEntry, ok := s.resources[resKey(tenantID, "Patient", patRefID)]; ok && patEntry.stub.patientID != "" {
		return patEntry.stub.patientID
	}
	return patRefID
}

func (s *Store) writeUnlocked(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.writeUnlockedSQL(ctx, input, nil)
	}
	key := resKey(input.TenantID, input.ResType, input.ResID)

	s.mu.Lock()
	existing, exists := s.resources[key]
	curVersion := 0
	curDeleted := false
	prevOrigin := ""
	var prevPubGen int64
	prevPatientID := ""
	if exists {
		curVersion = int(existing.stub.resVersion)
		curDeleted = existing.stub.isDeleted
		prevOrigin = existing.stub.originSourceRecordID
		prevPubGen = existing.stub.publicationGeneration
		prevPatientID = existing.stub.patientID
	}

	created := false
	if !exists {
		created = true
		if input.ExpectedVersion > 0 {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, input.ExpectedVersion)
		}
	} else {
		if curDeleted {
			created = true
		} else if input.CreateOnly {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: %s/%s already exists", store.ErrResourceAlreadyExists, input.ResType, input.ResID)
		}
		if input.ExpectedVersion > 0 && (curDeleted || curVersion != input.ExpectedVersion) {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, input.ExpectedVersion, curVersion)
		}
	}

	newVersion := curVersion + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(input.PublicationGeneration, prevPubGen, now)
	canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)

	enc, err := EncodeResourceToDoris(input, newVersion, now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	rawCopy := append([]byte(nil), input.ResourceProto...)
	enc.RawProto = nil // never store raw proto blob on encoded entry
	rec := store.ResourceRecord{
		TenantID:      input.TenantID,
		ResType:       input.ResType,
		ResID:         input.ResID,
		ResVersion:    newVersion,
		LastUpdated:   now,
		ResourceProto: rawCopy,
		IsDeleted:     false,
		Created:       created,
	}

	s.resources[key] = storedEntry{
		stub:    stubFromEncodedResource(enc),
		encoded: enc,
		indexes: cloneSearchIndexes(input.SearchIndexes),
	}
	s.history[key] = append(s.history[key], rec)
	s.mu.Unlock()

	if s.db != nil {
		if exists && !curDeleted {
			_ = s.archiveCoreStubToElementsSQL(ctx, input.TenantID, existing.stub, newPubGen)
		}
		if prevPatientID != "" && prevPatientID != enc.PatientID && strings.EqualFold(input.ResType, "Patient") {
			if err := s.persistPatientAPIDTombstoneSQL(ctx, input.TenantID, prevPatientID, input.ResID, prevOrigin, int32(newVersion), now, newPubGen); err != nil {
				return nil, err
			}
		}
		if err := s.flushEncodedBatchSQL(ctx, input.TenantID, []*EncodedResource{enc}); err != nil {
			return nil, err
		}
	}

	return &rec, nil
}

// WriteBatch writes multiple FHIR resources using multi-row Doris Group Commit batching.
func (s *Store) WriteBatch(ctx context.Context, inputs []store.ResourceInput) error {
	if len(inputs) == 0 {
		return nil
	}
	tenantID := strings.TrimSpace(inputs[0].TenantID)
	if tenantID == "" {
		return store.ErrNoTenant
	}
	hasPrecond := false
	for _, in := range inputs {
		if in.TenantID != inputs[0].TenantID {
			return store.ErrCrossTenantBatch
		}
		if in.CreateOnly || in.ExpectedVersion > 0 {
			hasPrecond = true
		}
	}
	if len(inputs) == 1 || hasPrecond {
		for _, in := range inputs {
			if _, err := s.WriteResourceWithMeta(ctx, in); err != nil {
				return err
			}
		}
		return nil
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlockStripes := s.lockBatchStripes(inputs)
	defer unlockStripes()
	if s.DirectSQL() {
		return s.writeBatchSQL(ctx, inputs)
	}

	now := time.Now().UTC()
	encoded := make([]*EncodedResource, 0, len(inputs))

	s.mu.Lock()
	for _, input := range inputs {
		key := resKey(input.TenantID, input.ResType, input.ResID)
		existing, exists := s.resources[key]
		curVersion := 0
		prevOrigin := ""
		var prevPubGen int64
		if exists {
			curVersion = int(existing.stub.resVersion)
			prevOrigin = existing.stub.originSourceRecordID
			prevPubGen = existing.stub.publicationGeneration
		}
		created := !exists || existing.stub.isDeleted
		newVersion := curVersion + 1
		newPubGen := ComputePublicationGeneration(input.PublicationGeneration, prevPubGen, now)
		canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)

		enc, err := EncodeResourceToDoris(input, newVersion, now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		enc.RawProto = nil
		rec := store.ResourceRecord{
			TenantID:      input.TenantID,
			ResType:       input.ResType,
			ResID:         input.ResID,
			ResVersion:    newVersion,
			LastUpdated:   now,
			ResourceProto: append([]byte(nil), input.ResourceProto...),
			IsDeleted:     false,
			Created:       created,
		}
		s.resources[key] = storedEntry{
			stub:    stubFromEncodedResource(enc),
			encoded: enc,
			indexes: cloneSearchIndexes(input.SearchIndexes),
		}
		s.history[key] = append(s.history[key], rec)
		encoded = append(encoded, enc)
	}
	s.mu.Unlock()

	if s.db != nil {
		return s.flushEncodedBatchSQL(ctx, inputs[0].TenantID, encoded)
	}
	return nil
}

// ConditionalCreateResource evaluates an If-None-Exist search query under the distributed RowLocker
// and sharded concurrency coordinator, preventing TOCTOU duplicate creation races on Apache Doris.
func (s *Store) ConditionalCreateResource(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	txMu := s.tenantTxMu(input.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(input.TenantID, input.ResType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+input.TenantID+":"+input.ResType)
	if err != nil {
		return nil, false, err
	}
	defer rel()

	return s.conditionalCreateUnlocked(ctx, input, condParams)
}

func (s *Store) conditionalCreateUnlocked(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, false, err
	}
	if sr.Total > 1 {
		return nil, false, fmt.Errorf("%w: If-None-Exist matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, input.ResType)
	}
	if sr.Total == 1 && len(sr.Matches) == 1 {
		rec, err := s.ReadResourceWithMeta(ctx, input.TenantID, input.ResType, sr.Matches[0].ResID)
		if err != nil {
			return nil, false, err
		}
		return rec, false, nil
	}
	rec, err := s.writeUnlocked(ctx, input)
	if err != nil {
		return nil, false, err
	}
	return rec, true, nil
}

// ConditionalUpdateResource evaluates a conditional search query under the concurrency coordinator.
func (s *Store) ConditionalUpdateResource(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	buildInput func(matchedID string, isExisting bool) (store.ResourceInput, error),
) (*store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+tenantID+":"+resType)
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.conditionalUpdateUnlocked(ctx, resType, condParams, buildInput)
}

func (s *Store) conditionalUpdateUnlocked(
	ctx context.Context,
	resType string,
	condParams store.SearchParams,
	buildInput func(matchedID string, isExisting bool) (store.ResourceInput, error),
) (*store.ResourceRecord, error) {
	condParams.Count = 2
	condParams.Offset = 0
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, err
	}
	if sr.Total > 1 {
		return nil, fmt.Errorf("%w: conditional update matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, resType)
	}
	matchedID := ""
	isExisting := false
	if sr.Total == 1 && len(sr.Matches) == 1 {
		matchedID = sr.Matches[0].ResID
		isExisting = true
	}
	input, err := buildInput(matchedID, isExisting)
	if err != nil {
		return nil, err
	}
	return s.writeUnlocked(ctx, input)
}

// ConditionalDeleteResource evaluates a single-match conditional delete.
func (s *Store) ConditionalDeleteResource(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	verifyMatch func(matchedID string) error,
) (*store.ResourceRecord, error) {
	recs, err := s.ConditionalDeleteResources(ctx, tenantID, resType, condParams, 1, verifyMatch)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	return &recs[0], nil
}

// ConditionalDeleteResources evaluates a conditional delete under the concurrency coordinator.
func (s *Store) ConditionalDeleteResources(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	maxCount int,
	verifyMatch func(matchedID string) error,
) ([]store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+tenantID+":"+resType)
	if err != nil {
		return nil, err
	}
	defer rel()

	if maxCount <= 1 {
		condParams.Count = 2
	} else {
		condParams.Count = maxCount
	}
	condParams.Offset = 0
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, err
	}
	if maxCount <= 1 && sr.Total > 1 {
		return nil, fmt.Errorf("%w: conditional delete matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, resType)
	}
	if sr.Total == 0 || len(sr.Matches) == 0 {
		if condParams.ExpectedVersion > 0 {
			return nil, fmt.Errorf("%w: conditional delete matched 0 resources (expected version %d)", store.ErrVersionConflict, condParams.ExpectedVersion)
		}
		return nil, nil
	}

	var deleted []store.ResourceRecord
	for _, m := range sr.Matches {
		if verifyMatch != nil {
			if err := verifyMatch(m.ResID); err != nil {
				return nil, err
			}
		}
		rec, err := s.deleteUnlocked(ctx, tenantID, resType, m.ResID, condParams.ExpectedVersion)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			deleted = append(deleted, *rec)
		}
	}
	return deleted, nil
}

// ExecuteTransactionBundle executes a sequence of Bundle operations with a snapshot-based
// compensating rollback log so failed transactions cleanly restore prior state on Doris.
func (s *Store) ExecuteTransactionBundle(ctx context.Context, ops []store.BundleOperation) ([]store.BundleOpResult, error) {
	if len(ops) == 0 {
		return []store.BundleOpResult{}, nil
	}
	tenantID := ops[0].Input.TenantID
	for _, op := range ops {
		if op.Input.TenantID != tenantID {
			return nil, store.ErrCrossTenantBatch
		}
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.Lock()
	defer txMu.Unlock()
	rel, err := s.acquireRowLock(ctx, "tx:"+tenantID)
	if err != nil {
		return nil, err
	}
	defer rel()
	if s.DirectSQL() {
		return s.executeTransactionBundleSQL(ctx, ops)
	}

	// Capture state snapshot for compensating rollback on failure
	s.mu.RLock()
	snapResources := make(map[string]storedEntry, len(s.resources))
	for k, v := range s.resources {
		snapResources[k] = v
	}
	snapHistory := make(map[string][]store.ResourceRecord, len(s.history))
	for k, v := range s.history {
		cp := make([]store.ResourceRecord, len(v))
		copy(cp, v)
		snapHistory[k] = cp
	}
	s.mu.RUnlock()

	rollback := func() {
		s.mu.Lock()
		currentResources := s.resources
		s.resources = snapResources
		s.history = snapHistory
		s.mu.Unlock()

		for k, cur := range currentResources {
			if cur.stub.tenantID == "" {
				continue
			}
			histTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_resource_history")
			extTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_extension")
			elemTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_resource_element")
			primTblName, isCore := ResolveTableForResourceType(cur.stub.resType)
			primTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, primTblName)

			prev, hadPrev := snapResources[k]
			if !hadPrev {
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), cur.stub.tenantID, cur.stub.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				continue
			}
			if cur.stub.resVersion != prev.stub.resVersion || cur.stub.isDeleted != prev.stub.isDeleted {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, histTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, extTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, elemTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), prev.stub.tenantID, prev.stub.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID)
				}
				if prev.encoded != nil {
					_ = s.flushEncodedBatchSQL(ctx, prev.stub.tenantID, []*EncodedResource{prev.encoded})
				}
			}
		}
	}

	results := make([]store.BundleOpResult, 0, len(ops))
	for i, op := range ops {
		if op.OpType == store.BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
			targetID := op.Input.ResID
			if op.ConditionalParams != nil {
				condParams := *op.ConditionalParams
				condParams.Count = 2
				condParams.Offset = 0
				sr, err := s.Search(ctx, condParams)
				if err != nil {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete search %s: %w", i, op.Input.ResType, err)
				}
				if sr.Total > 1 {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: matched %d existing resources", i, op.Input.ResType, store.ErrPreconditionFailed, sr.Total)
				}
				if sr.Total == 0 || len(sr.Matches) == 0 {
					if op.Input.ExpectedVersion > 0 {
						rollback()
						return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: resource does not exist (expected version %d)", i, op.Input.ResType, store.ErrVersionConflict, op.Input.ExpectedVersion)
					}
					results = append(results, store.BundleOpResult{
						Status:  "204 No Content",
						ResType: op.Input.ResType,
					})
					continue
				}
				targetID = sr.Matches[0].ResID
				if op.VerifyDeleteMatch != nil {
					if err := op.VerifyDeleteMatch(targetID); err != nil {
						rollback()
						return nil, fmt.Errorf("entry[%d] conditional delete %s/%s: %w", i, op.Input.ResType, targetID, err)
					}
				}
			}
			rec, err := s.deleteUnlocked(ctx, op.Input.TenantID, op.Input.ResType, targetID, op.Input.ExpectedVersion)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				rollback()
				return nil, fmt.Errorf("entry[%d] delete %s/%s: %w", i, op.Input.ResType, targetID, err)
			}
			ver := 0
			var lastUpd time.Time
			if rec != nil {
				ver = rec.ResVersion
				lastUpd = rec.LastUpdated
			}
			results = append(results, store.BundleOpResult{
				Status:      "204 No Content",
				ResType:     op.Input.ResType,
				ResID:       targetID,
				ResVersion:  ver,
				LastUpdated: lastUpd,
				Record:      rec,
			})
			continue
		}

		if strings.EqualFold(op.Method, "POST") && op.IfNoneExist != nil {
			rec, created, err := s.conditionalCreateUnlocked(ctx, op.Input, *op.IfNoneExist)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional create %s: %w", i, op.Input.ResType, err)
			}
			status := "200 OK"
			if created {
				status = "201 Created"
			}
			results = append(results, store.BundleOpResult{
				Status:        status,
				ResType:       rec.ResType,
				ResID:         rec.ResID,
				ResVersion:    rec.ResVersion,
				LastUpdated:   rec.LastUpdated,
				ResourceProto: rec.ResourceProto,
				Record:        rec,
				Created:       created,
			})
			continue
		}

		writeInput := op.Input
		if strings.EqualFold(op.Method, "PUT") && op.ConditionalParams != nil && op.BuildWriteInput != nil {
			rec, err := s.conditionalUpdateUnlocked(ctx, op.Input.ResType, *op.ConditionalParams, op.BuildWriteInput)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w", i, op.Input.ResType, err)
			}
			status := "200 OK"
			if rec.Created {
				status = "201 Created"
			}
			results = append(results, store.BundleOpResult{
				Status:        status,
				ResType:       rec.ResType,
				ResID:         rec.ResID,
				ResVersion:    rec.ResVersion,
				LastUpdated:   rec.LastUpdated,
				ResourceProto: rec.ResourceProto,
				Record:        rec,
				Created:       rec.Created,
			})
			continue
		}

		if strings.TrimSpace(writeInput.TenantID) == "" {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, writeInput.ResType, writeInput.ResID, store.ErrNoTenant)
		}
		rec, err := s.writeUnlocked(ctx, writeInput)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, writeInput.ResType, writeInput.ResID, err)
		}
		status := "200 OK"
		if strings.EqualFold(op.Method, "POST") || rec.Created {
			status = "201 Created"
		}
		results = append(results, store.BundleOpResult{
			Status:        status,
			ResType:       rec.ResType,
			ResID:         rec.ResID,
			ResVersion:    rec.ResVersion,
			LastUpdated:   rec.LastUpdated,
			ResourceProto: rec.ResourceProto,
			Record:        rec,
			Created:       rec.Created,
		})
	}
	return results, nil
}

// ReadResource reads the raw proto bytes of an active resource.
func (s *Store) ReadResource(ctx context.Context, tenantID, resType, resID string) ([]byte, error) {
	rec, err := s.ReadResourceWithMeta(ctx, tenantID, resType, resID)
	if err != nil {
		return nil, err
	}
	return rec.ResourceProto, nil
}

// ReadResourceWithMeta reads a single resource and its version metadata using Doris row-store point lookup.
func (s *Store) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.readResourceWithMetaSQL(ctx, tenantID, resType, resID)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	rec := &store.ResourceRecord{
		TenantID:      entry.stub.tenantID,
		ResType:       entry.stub.resType,
		ResID:         entry.stub.resID,
		ResVersion:    int(entry.stub.resVersion),
		LastUpdated:   entry.stub.lastUpdated,
		ResourceProto: entry.protoBytes(),
		IsDeleted:     entry.stub.isDeleted,
	}
	if rec.IsDeleted {
		return rec, store.ErrResourceDeleted
	}
	return rec, nil
}

// ReadResourceVersion reads a specific historical version of a resource (FHIR vread).
func (s *Store) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.readResourceVersionSQL(ctx, tenantID, resType, resID, version)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	versions := s.history[key]
	s.mu.RUnlock()
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].ResVersion == version {
			rec := versions[i]
			rec.ResourceProto = append([]byte(nil), rec.ResourceProto...)
			if rec.IsDeleted {
				return &rec, store.ErrResourceDeleted
			}
			return &rec, nil
		}
	}
	return nil, store.ErrNotFound
}

// ListResourceHistory returns version history ordered by version descending.
func (s *Store) ListResourceHistory(ctx context.Context, tenantID, resType, resID string, limit, offset int) ([]store.ResourceRecord, int, error) {
	return s.ListHistory(ctx, tenantID, resType, resID, nil, limit, offset)
}

// ListHistory returns version history at the instance, type, or system level.
func (s *Store) ListHistory(ctx context.Context, tenantID, resType, resID string, since *time.Time, limit, offset int) ([]store.ResourceRecord, int, error) {
	return s.ListHistoryWithParams(ctx, store.HistoryParams{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
		Since:    since,
		Limit:    limit,
		Offset:   offset,
	})
}

// ListHistoryWithParams returns version history records filtered by HistoryParams.
func (s *Store) ListHistoryWithParams(ctx context.Context, params store.HistoryParams) ([]store.ResourceRecord, int, error) {
	if s.DirectSQL() {
		return s.listHistoryWithParamsSQL(ctx, params)
	}
	limit := params.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > store.MaxSearchCount {
		limit = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	s.mu.RLock()
	var matched []store.ResourceRecord
	for _, versions := range s.history {
		for _, rec := range versions {
			if rec.TenantID != params.TenantID {
				continue
			}
			if params.ResType != "" && rec.ResType != params.ResType {
				continue
			}
			if params.ResID != "" && rec.ResID != params.ResID {
				continue
			}
			if params.Since != nil && !params.Since.IsZero() && rec.LastUpdated.Before(*params.Since) {
				continue
			}
			matched = append(matched, rec)
		}
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if params.ResType != "" && params.ResID != "" {
			return matched[i].ResVersion > matched[j].ResVersion
		}
		if !matched[i].LastUpdated.Equal(matched[j].LastUpdated) {
			return matched[i].LastUpdated.After(matched[j].LastUpdated)
		}
		return matched[i].ResVersion > matched[j].ResVersion
	})

	total := len(matched)
	if offset >= total {
		return []store.ResourceRecord{}, total, nil
	}
	end := min(offset+limit, total)
	return matched[offset:end], total, nil
}

// DeleteResource soft-deletes a resource.
func (s *Store) DeleteResource(ctx context.Context, tenantID, resType, resID string) error {
	_, err := s.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// DeleteResourceWithMeta soft-deletes a resource and returns the tombstone version record.
func (s *Store) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	return s.DeleteResourceWithExpectedVersion(ctx, tenantID, resType, resID, 0)
}

// DeleteResourceWithExpectedVersion soft-deletes a resource while enforcing If-Match when expectedVersion > 0.
func (s *Store) DeleteResourceWithExpectedVersion(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "res:"+resKey(tenantID, resType, resID))
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.deleteUnlocked(ctx, tenantID, resType, resID, expectedVersion)
}

func (s *Store) deleteUnlocked(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.deleteUnlockedSQL(ctx, tenantID, resType, resID, expectedVersion, nil)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.Lock()
	existing, exists := s.resources[key]
	if !exists {
		s.mu.Unlock()
		if expectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, expectedVersion)
		}
		return nil, store.ErrNotFound
	}
	if expectedVersion > 0 && (existing.stub.isDeleted || int(existing.stub.resVersion) != expectedVersion) {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, existing.stub.resVersion)
	}
	if existing.stub.isDeleted {
		rec := store.ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  int(existing.stub.resVersion),
			LastUpdated: existing.stub.lastUpdated,
			IsDeleted:   true,
		}
		s.mu.Unlock()
		return &rec, nil
	}

	newVersion := int(existing.stub.resVersion) + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(0, existing.stub.publicationGeneration, now)
	tombEnc, err := EncodeResourceToDoris(
		store.ResourceInput{
			TenantID:             tenantID,
			ResType:              resType,
			ResID:                resID,
			OriginSourceRecordID: existing.stub.originSourceRecordID,
		},
		newVersion,
		now,
		true,
		"DELETED",
		existing.stub.patientID,
		existing.stub.originSourceRecordID,
		newPubGen,
	)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	tombstoneRec := store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  newVersion,
		LastUpdated: now,
		IsDeleted:   true,
	}
	s.resources[key] = storedEntry{
		stub:    stubFromEncodedResource(tombEnc),
		encoded: tombEnc,
	}
	s.history[key] = append(s.history[key], tombstoneRec)
	s.mu.Unlock()

	if s.db != nil {
		_ = s.archiveCoreStubToElementsSQL(ctx, tenantID, existing.stub, newPubGen)
		if err := s.flushEncodedBatchSQL(ctx, tenantID, []*EncodedResource{tombEnc}); err != nil {
			return nil, fmt.Errorf("doris tombstone upsert: %w", err)
		}
	}

	return &tombstoneRec, nil
}

// Reindex rebuilds inverted-index token arrays for matching active resources in Doris.
func (s *Store) Reindex(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	if s.DirectSQL() {
		return s.reindexSQL(ctx, params)
	}
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}
	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted {
			continue
		}
		if params.ResType != "" && entry.stub.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.stub.resID != params.ResID {
			continue
		}
		extractor := params.Extractors[entry.stub.resType]
		if extractor == nil {
			continue
		}
		protoBytes := entry.protoBytes()
		idx, err := extractor(params.TenantID, entry.stub.resID, protoBytes)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
		canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(params.TenantID, entry.stub.resType, entry.stub.resID, protoBytes, idx)
		enc, err := EncodeResourceToDoris(store.ResourceInput{
			TenantID:             params.TenantID,
			ResType:              entry.stub.resType,
			ResID:                entry.stub.resID,
			IdempotencyKey:       entry.stub.idempotencyKey,
			OriginSourceRecordID: entry.stub.originSourceRecordID,
			ResourceProto:        protoBytes,
			SearchIndexes:        idx,
		}, int(entry.stub.resVersion), entry.stub.lastUpdated, false, "ACTIVE", canonicalAPID, entry.stub.originSourceRecordID, newPubGen)
		if err != nil {
			return nil, err
		}
		enc.RawProto = nil
		entry.stub = stubFromEncodedResource(enc)
		entry.encoded = enc
		entry.indexes = idx
		s.resources[k] = entry
		out.ReindexedResources++
		out.ByResourceType[entry.stub.resType]++
	}
	return out, nil
}

func cloneSearchIndexes(idx *store.SearchIndexes) *store.SearchIndexes {
	if idx == nil {
		return nil
	}
	cp := *idx
	cp.Strings = append([]store.SpidxString(nil), idx.Strings...)
	cp.Tokens = append([]store.SpidxToken(nil), idx.Tokens...)
	cp.Dates = append([]store.SpidxDate(nil), idx.Dates...)
	cp.References = append([]store.SpidxReference(nil), idx.References...)
	cp.Quantities = append([]store.SpidxQuantity(nil), idx.Quantities...)
	cp.URIs = append([]store.SpidxURI(nil), idx.URIs...)
	return &cp
}
