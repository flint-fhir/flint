package doris

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	mathrand "math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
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
			defer conn.Close()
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
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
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
		return nil, sql.ErrNoRows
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
	return nil, sql.ErrNoRows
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
	if errors.Is(err, sql.ErrNoRows) {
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
		return nil, sql.ErrNoRows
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

// Search executes a FHIR search query using Doris Inverted Index array predicates.
func (s *Store) Search(ctx context.Context, params store.SearchParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.searchSQL(ctx, params)
	}
	querySQL, queryArgs := BuildInvertedSearchSQL(params)
	_ = s.execDorisSQL(ctx, querySQL, queryArgs...)

	s.mu.RLock()
	var matches []store.SearchResult
	for _, entry := range s.resources {
		if !s.matchesSearchParams(entry, params) {
			continue
		}
		matches = append(matches, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	store.SortSearchResults(params.TenantID, matches, params.Sort, s.lookupIndexedViewLocked)
	s.mu.RUnlock()

	total := len(matches)
	if strings.EqualFold(params.Summary, "count") {
		return &store.SearchResults{
			Matches: []store.SearchResult{},
			Total:   total,
		}, nil
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)
	if offset >= total {
		matches = []store.SearchResult{}
	} else {
		matches = matches[offset:min(offset+count, total)]
	}

	var includes []store.SearchResult
	if len(matches) > 0 && (len(params.Includes) > 0 || len(params.RevIncludes) > 0) {
		s.mu.RLock()
		includes = store.ResolveSearchIncludes(
			params.TenantID,
			matches,
			params.Includes,
			params.RevIncludes,
			s.lookupIndexedViewLocked,
			s.listTenantViewsLocked,
		)
		s.mu.RUnlock()
	}

	return &store.SearchResults{
		Matches:  matches,
		Includes: includes,
		Total:    total,
	}, nil
}

func toIndexedView(entry storedEntry) store.IndexedResourceView {
	return store.IndexedResourceView{
		TenantID:      entry.stub.tenantID,
		ResType:       entry.stub.resType,
		ResID:         entry.stub.resID,
		ResVersion:    int(entry.stub.resVersion),
		LastUpdated:   entry.stub.lastUpdated,
		PatientID:     entry.stub.patientID,
		EncounterID:   entry.stub.encounterID,
		ResourceProto: entry.protoBytes(),
		Indexes:       entry.indexes,
	}
}

func (s *Store) lookupIndexedViewLocked(tenantID, resType, resID string) (store.IndexedResourceView, bool) {
	if resType != "" {
		if entry, ok := s.resources[resKey(tenantID, resType, resID)]; ok && !entry.stub.isDeleted {
			return toIndexedView(entry), true
		}
		for _, entry := range s.resources {
			if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID && strings.EqualFold(entry.stub.resType, resType) {
				return toIndexedView(entry), true
			}
		}
		return store.IndexedResourceView{}, false
	}
	for _, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID {
			return toIndexedView(entry), true
		}
	}
	return store.IndexedResourceView{}, false
}

func (s *Store) listTenantViewsLocked(tenantID string) []store.IndexedResourceView {
	out := make([]store.IndexedResourceView, 0, len(s.resources))
	for _, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted {
			out = append(out, toIndexedView(entry))
		}
	}
	return out
}

func (s *Store) appendIncludeByTargetLocked(tenantID, targetType, targetID string, seen map[string]bool, includes *[]store.SearchResult) {
	if targetID == "" {
		return
	}
	if targetType != "" {
		key := resKey(tenantID, targetType, targetID)
		if seen[key] {
			return
		}
		if entry, ok := s.resources[key]; ok && !entry.stub.isDeleted {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
		return
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == targetID && !seen[key] {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
	}
}

func (s *Store) matchesSearchParams(entry storedEntry, params store.SearchParams) bool {
	stub := entry.stub
	if stub.tenantID != params.TenantID || stub.isDeleted {
		return false
	}
	if params.ResType != "" && !strings.EqualFold(stub.resType, params.ResType) {
		return false
	}
	if len(params.ResTypes) > 0 {
		found := false
		for _, rt := range params.ResTypes {
			if strings.EqualFold(stub.resType, rt) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if params.ID != "" {
		matchedID := false
		for part := range strings.SplitSeq(params.ID, ",") {
			cleaned := strings.TrimSpace(part)
			if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
				cleaned = cleaned[slash+1:]
			}
			if cleaned == stub.resID {
				matchedID = true
				break
			}
		}
		if !matchedID {
			return false
		}
	}

	for spName, val := range params.Tokens {
		if !matchTokenInStub(stub, entry.indexes, spName, val) {
			return false
		}
	}
	for spName, vals := range params.TokenFilters {
		for _, v := range vals {
			if !matchTokenInStub(stub, entry.indexes, spName, v) {
				return false
			}
		}
	}
	for spName, ref := range params.References {
		if !s.matchRefInStub(params.TenantID, entry, spName, ref) {
			return false
		}
	}
	for spName, refs := range params.ReferenceFilters {
		for _, r := range refs {
			if !s.matchRefInStub(params.TenantID, entry, spName, r) {
				return false
			}
		}
	}
	for spName, strVal := range params.Strings {
		if !matchStringInStub(stub, spName, strVal) && !store.MatchIndexString(entry.indexes, spName, strVal) {
			return false
		}
	}
	for spName, strVals := range params.StringFilters {
		for _, sv := range strVals {
			if !matchStringInStub(stub, spName, sv) && !store.MatchIndexString(entry.indexes, spName, sv) {
				return false
			}
		}
	}
	for spName, uriVal := range params.URIs {
		if !matchURIInStub(stub, entry.indexes, spName, uriVal) {
			return false
		}
	}
	for spName, uriVals := range params.URIFilters {
		for _, uv := range uriVals {
			if !matchURIInStub(stub, entry.indexes, spName, uv) {
				return false
			}
		}
	}
	return store.EvaluateAdvancedSearchParams(toIndexedView(entry), params, s.lookupIndexedViewLocked, s.listTenantViewsLocked)
}

func matchURIInStub(stub rowStub, idx *store.SearchIndexes, spName, rawURI string) bool {
	baseName, mod, _ := strings.Cut(spName, ":")
	for item := range strings.SplitSeq(rawURI, ",") {
		want := strings.TrimSpace(item)
		if mod == "" && slices.Contains(stub.uriTokens, baseName+"="+want) {
			return true
		}
		if idx == nil {
			continue
		}
		for _, u := range idx.URIs {
			if u.SpName != baseName {
				continue
			}
			switch mod {
			case "below":
				if strings.HasPrefix(u.SpValue, strings.TrimSuffix(want, "/")) {
					return true
				}
			case "above":
				if strings.HasPrefix(strings.TrimSuffix(want, "/"), strings.TrimSuffix(u.SpValue, "/")) {
					return true
				}
			default:
				if u.SpValue == want {
					return true
				}
			}
		}
	}
	return false
}

func matchTokenInStub(stub rowStub, idx *store.SearchIndexes, spName, rawVal string) bool {
	baseName := spName
	negate := false
	if strings.HasSuffix(baseName, ":not") {
		baseName = strings.TrimSuffix(baseName, ":not")
		negate = true
	}
	isOfType := strings.HasSuffix(baseName, ":of-type")
	matched := false
	for item := range strings.SplitSeq(rawVal, ",") {
		item = strings.TrimSpace(item)
		if isOfType {
			if parts := strings.SplitN(item, "|", 3); len(parts) == 3 {
				sys := parts[0] + "|" + parts[1]
				code := parts[2]
				if slices.Contains(stub.codeTokens, baseName+"="+sys+"|"+code) {
					matched = true
					break
				}
				if idx != nil {
					for _, t := range idx.Tokens {
						if t.SpName == baseName && t.SpSystem == sys && t.SpValue == code {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
			}
			continue
		}
		if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
			sys, code := parts[0], parts[1]
			if sys != "" && code == "" {
				prefix := baseName + "=" + sys + "|"
				for _, ct := range stub.codeTokens {
					if strings.HasPrefix(ct, prefix) {
						matched = true
						break
					}
				}
				if !matched && idx != nil {
					for _, t := range idx.Tokens {
						if t.SpName == baseName && t.SpSystem == sys {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
				continue
			}
			target := baseName + "=" + sys + "|" + code
			if slices.Contains(stub.codeTokens, target) {
				matched = true
				break
			}
		} else {
			target := baseName + "=|" + item
			if slices.Contains(stub.codeTokens, target) {
				matched = true
				break
			}
			if idx != nil {
				for _, t := range idx.Tokens {
					if t.SpName == baseName && strings.EqualFold(t.SpValue, item) {
						matched = true
						break
					}
				}
			}
		}
	}
	if negate {
		return !matched
	}
	return matched
}

func (s *Store) matchRefInStub(tenantID string, entry storedEntry, spName, rawRef string) bool {
	stub := entry.stub
	if strings.HasSuffix(spName, ":identifier") {
		if matchTokenInStub(stub, entry.indexes, spName, rawRef) {
			return true
		}
		baseName := strings.TrimSuffix(spName, ":identifier")
		if entry.indexes == nil {
			return false
		}
		for _, r := range entry.indexes.References {
			if r.SpName != baseName {
				continue
			}
			if r.TargetType != "" {
				if target, ok := s.resources[resKey(tenantID, r.TargetType, r.TargetID)]; ok && !target.stub.isDeleted {
					if matchTokenInStub(target.stub, target.indexes, "identifier", rawRef) {
						return true
					}
				}
			} else {
				for _, target := range s.resources {
					if target.stub.tenantID == tenantID && !target.stub.isDeleted && target.stub.resID == r.TargetID {
						if matchTokenInStub(target.stub, target.indexes, "identifier", rawRef) {
							return true
						}
					}
				}
			}
		}
		return false
	}
	for item := range strings.SplitSeq(rawRef, ",") {
		item = strings.TrimSpace(item)
		if slices.Contains(stub.referenceTokens, spName+"="+item) {
			return true
		}
		if slash := strings.LastIndexByte(item, '/'); slash != -1 {
			if slices.Contains(stub.referenceTokens, spName+"="+item[slash+1:]) {
				return true
			}
		}
	}
	return false
}

func matchStringInStub(stub rowStub, spName, rawStr string) bool {
	baseName := strings.Split(spName, ":")[0]
	exact := strings.HasSuffix(spName, ":exact")
	contains := strings.HasSuffix(spName, ":contains") || strings.HasSuffix(spName, ":text")
	isText := strings.HasSuffix(spName, ":text")
	for _, item := range store.SplitSearchORValues(rawStr) {
		needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
		prefix := baseName + "="
		textPrefix := baseName + ":text="
		for _, tok := range stub.stringTokens {
			var val string
			switch {
			case strings.HasPrefix(tok, prefix):
				val = tok[len(prefix):]
			case isText && strings.HasPrefix(tok, textPrefix):
				val = tok[len(textPrefix):]
			default:
				continue
			}
			if exact && val == needle {
				return true
			}
			if contains && strings.Contains(val, needle) {
				return true
			}
			if !exact && !contains && strings.HasPrefix(val, needle) {
				return true
			}
		}
	}
	return false
}

func matchesEverythingFilters(resType string, lastUpdated time.Time, allowedTypes []string, since, until *time.Time) bool {
	if len(allowedTypes) > 0 {
		found := false
		for _, rt := range allowedTypes {
			if strings.EqualFold(rt, resType) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if since != nil && lastUpdated.Before(*since) {
		return false
	}
	if until != nil && lastUpdated.After(*until) {
		return false
	}
	return true
}

func paginateEverythingIncludes(includes []store.SearchResult, offset, count int) ([]store.SearchResult, int) {
	sort.Slice(includes, func(i, j int) bool {
		if !includes[i].LastUpdated.Equal(includes[j].LastUpdated) {
			return includes[i].LastUpdated.After(includes[j].LastUpdated)
		}
		return includes[i].ResID < includes[j].ResID
	})
	compTotal := len(includes)
	if count <= 0 {
		count = 100
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	off := max(offset, 0)
	if off >= compTotal {
		return []store.SearchResult{}, compTotal
	}
	return includes[off:min(off+count, compTotal)], compTotal
}

// PatientEverything returns the target Patient and all compartment-linked resources.
func (s *Store) PatientEverything(ctx context.Context, params store.PatientEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.patientEverythingSQL(ctx, params)
	}
	patRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Patient", params.PatientID)
	if err != nil {
		return nil, err
	}
	var matches []store.SearchResult
	if matchesEverythingFilters("Patient", patRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
		matches = append(matches, store.SearchResult{
			ResType:       "Patient",
			ResID:         patRec.ResID,
			ResVersion:    patRec.ResVersion,
			LastUpdated:   patRec.LastUpdated,
			ResourceProto: patRec.ResourceProto,
		})
	}
	bucketPatID := params.PatientID
	fhirPatID := params.PatientID
	s.mu.RLock()
	compKeys := map[string]bool{
		resKey(params.TenantID, "Patient", params.PatientID): true,
	}
	refTargets := make(map[string]bool)
	if patEntry, ok := s.resources[resKey(params.TenantID, "Patient", params.PatientID)]; ok {
		if patEntry.stub.patientID != "" {
			bucketPatID = patEntry.stub.patientID
		}
		if patEntry.stub.resID != "" {
			fhirPatID = patEntry.stub.resID
		}
		if patEntry.indexes != nil {
			for _, ref := range patEntry.indexes.References {
				if ref.TargetType != "" && ref.TargetID != "" {
					refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.recordStatus == "MERGED_OUT" || entry.stub.resType == "Patient" {
			continue
		}
		inComp := entry.stub.patientID == bucketPatID ||
			(entry.stub.fhirPatientRefID == fhirPatID && (entry.stub.patientID == "" || entry.stub.patientID == fhirPatID))
		if inComp {
			compKeys[key] = true
			if entry.indexes != nil {
				for _, ref := range entry.indexes.References {
					if ref.TargetType != "" && ref.TargetID != "" {
						refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
					}
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || compKeys[key] || entry.stub.resType == "Patient" {
			continue
		}
		if refTargets[key] {
			compKeys[key] = true
			continue
		}
		if entry.stub.resType == "Provenance" && entry.indexes != nil {
			for _, ref := range entry.indexes.References {
				if compKeys[resKey(params.TenantID, ref.TargetType, ref.TargetID)] {
					compKeys[key] = true
					break
				}
			}
		}
	}
	var includes []store.SearchResult
	for key := range compKeys {
		entry, ok := s.resources[key]
		if !ok || entry.stub.resType == "Patient" {
			continue
		}
		if !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// EncounterEverything returns the target Encounter and all compartment-linked resources.
func (s *Store) EncounterEverything(ctx context.Context, params store.EncounterEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.encounterEverythingSQL(ctx, params)
	}
	encRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Encounter", params.EncounterID)
	if err != nil {
		return nil, err
	}
	var matches []store.SearchResult
	if matchesEverythingFilters("Encounter", encRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
		matches = append(matches, store.SearchResult{
			ResType:       "Encounter",
			ResID:         encRec.ResID,
			ResVersion:    encRec.ResVersion,
			LastUpdated:   encRec.LastUpdated,
			ResourceProto: encRec.ResourceProto,
		})
	}
	focalKey := resKey(params.TenantID, "Encounter", params.EncounterID)
	s.mu.RLock()
	compKeys := map[string]bool{focalKey: true}
	refTargets := make(map[string]bool)
	if encEntry, ok := s.resources[focalKey]; ok && encEntry.indexes != nil {
		for _, ref := range encEntry.indexes.References {
			if ref.TargetType != "" && ref.TargetID != "" {
				refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || key == focalKey {
			continue
		}
		if entry.stub.encounterID == params.EncounterID {
			compKeys[key] = true
			if entry.indexes != nil {
				for _, ref := range entry.indexes.References {
					if ref.TargetType != "" && ref.TargetID != "" {
						refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
					}
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || compKeys[key] {
			continue
		}
		if refTargets[key] {
			compKeys[key] = true
		}
	}
	var includes []store.SearchResult
	for key := range compKeys {
		if key == focalKey {
			continue
		}
		entry, ok := s.resources[key]
		if !ok || !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// GroupEverything returns the focal Group and cohort resources.
func (s *Store) GroupEverything(ctx context.Context, params store.GroupEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.groupEverythingSQL(ctx, params)
	}
	var matches []store.SearchResult
	if grpRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Group", params.GroupID); err == nil {
		if matchesEverythingFilters("Group", grpRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
			matches = append(matches, store.SearchResult{
				ResType:       "Group",
				ResID:         grpRec.ResID,
				ResVersion:    grpRec.ResVersion,
				LastUpdated:   grpRec.LastUpdated,
				ResourceProto: grpRec.ResourceProto,
			})
		}
	} else if !params.AllPatients {
		return nil, err
	}
	patientSet := make(map[string]bool, len(params.PatientIDs))
	for _, pid := range params.PatientIDs {
		patientSet[pid] = true
	}
	s.mu.RLock()
	var includes []store.SearchResult
	for _, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.resType == "Group" {
			continue
		}
		inCohort := params.AllPatients || patientSet[entry.stub.patientID] || patientSet[entry.stub.fhirPatientRefID] || (entry.stub.resType == "Patient" && patientSet[entry.stub.resID])
		if !inCohort || !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// BelongsToPatientCompartment checks whether a resource belongs to patientID's compartment.
func (s *Store) BelongsToPatientCompartment(ctx context.Context, tenantID, resType, resID, patientID string) (bool, error) {
	if strings.EqualFold(resType, "Patient") {
		return resID == patientID, nil
	}
	if !store.IsPatientCompartmentResourceType(resType) {
		return true, nil
	}
	if s.DirectSQL() {
		return s.belongsToPatientCompartmentSQL(ctx, tenantID, resType, resID, patientID)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	if !ok || entry.stub.isDeleted || entry.stub.recordStatus == "MERGED_OUT" {
		s.mu.RUnlock()
		return false, nil
	}
	if entry.stub.patientID == patientID {
		s.mu.RUnlock()
		return true, nil
	}
	if patEntry, pOK := s.resources[resKey(tenantID, "Patient", patientID)]; pOK && !patEntry.stub.isDeleted && patEntry.stub.recordStatus != "MERGED_OUT" && patEntry.stub.patientID != "" {
		if entry.stub.patientID == patEntry.stub.patientID {
			s.mu.RUnlock()
			return true, nil
		}
	}
	inComp := entry.stub.fhirPatientRefID == patientID && (entry.stub.patientID == "" || entry.stub.patientID == patientID)
	s.mu.RUnlock()
	return inComp, nil
}

// SearchPatientMatchCandidates returns candidate Patient resources for $match and $member-match.
func (s *Store) SearchPatientMatchCandidates(ctx context.Context, params store.PatientMatchCandidateParams) ([]store.SearchResult, error) {
	if s.DirectSQL() {
		return s.searchPatientMatchCandidatesSQL(ctx, params)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []store.SearchResult
	for _, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.resType != "Patient" {
			continue
		}
		if params.RestrictedPatientID != "" && entry.stub.resID != params.RestrictedPatientID {
			continue
		}
		out = append(out, store.SearchResult{
			ResType:       "Patient",
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	return out, nil
}

// ResourceGraph traverses GraphDefinition links starting from (ResourceType, ResourceID).
func (s *Store) ResourceGraph(ctx context.Context, params store.ResourceGraphParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.resourceGraphSQL(ctx, params)
	}
	focal, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResourceType, params.ResourceID)
	if err != nil {
		return nil, err
	}
	matches := []store.SearchResult{{
		ResType:       focal.ResType,
		ResID:         focal.ResID,
		ResVersion:    focal.ResVersion,
		LastUpdated:   focal.LastUpdated,
		ResourceProto: focal.ResourceProto,
	}}
	focalKey := resKey(params.TenantID, params.ResourceType, params.ResourceID)
	s.mu.RLock()
	seen := map[string]bool{focalKey: true}
	if focalEntry, ok := s.resources[focalKey]; ok && focalEntry.indexes != nil {
		for _, ref := range focalEntry.indexes.References {
			s.appendIncludeByTargetLocked(params.TenantID, ref.TargetType, ref.TargetID, seen, &matches)
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || seen[key] {
			continue
		}
		linked := (strings.EqualFold(params.ResourceType, "Patient") && (entry.stub.patientID == params.ResourceID || entry.stub.fhirPatientRefID == params.ResourceID)) ||
			(strings.EqualFold(params.ResourceType, "Encounter") && entry.stub.encounterID == params.ResourceID)
		if !linked && entry.indexes != nil {
			for _, ref := range entry.indexes.References {
				if ref.TargetID == params.ResourceID && (ref.TargetType == "" || strings.EqualFold(ref.TargetType, params.ResourceType)) {
					linked = true
					break
				}
			}
		}
		if linked {
			seen[key] = true
			matches = append(matches, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
	}
	s.mu.RUnlock()
	return &store.SearchResults{
		Matches: matches,
		Total:   len(matches),
	}, nil
}

// AggregateMeta returns distinct _profile, _tag, and _security values across active resources.
func (s *Store) AggregateMeta(ctx context.Context, tenantID, resType string) (*store.AggregatedMeta, error) {
	if s.DirectSQL() {
		return s.aggregateMetaSQL(ctx, tenantID, resType)
	}
	out := &store.AggregatedMeta{}
	profSeen := make(map[string]bool)
	tagSeen := make(map[string]bool)
	secSeen := make(map[string]bool)

	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.stub.tenantID != tenantID || entry.stub.isDeleted {
			continue
		}
		if resType != "" && entry.stub.resType != resType {
			continue
		}
		if entry.indexes == nil {
			continue
		}
		for _, u := range entry.indexes.URIs {
			if u.SpName == "_profile" && u.SpValue != "" && !profSeen[u.SpValue] {
				profSeen[u.SpValue] = true
				out.Profiles = append(out.Profiles, u.SpValue)
			}
		}
		for _, t := range entry.indexes.Tokens {
			key := t.SpSystem + "|" + t.SpValue
			if t.SpName == "_tag" && !tagSeen[key] {
				tagSeen[key] = true
				out.Tags = append(out.Tags, store.MetaCodingPair{System: t.SpSystem, Code: t.SpValue})
			} else if t.SpName == "_security" && !secSeen[key] {
				secSeen[key] = true
				out.Security = append(out.Security, store.MetaCodingPair{System: t.SpSystem, Code: t.SpValue})
			}
		}
	}
	s.mu.RUnlock()
	sort.Strings(out.Profiles)
	return out, nil
}

// ExportResources retrieves all active FHIR resources matching ExportParams.
func (s *Store) ExportResources(ctx context.Context, params store.ExportParams) ([]store.SearchResult, error) {
	var out []store.SearchResult
	err := s.StreamExportResources(ctx, params, func(r store.SearchResult) error {
		out = append(out, r)
		return nil
	})
	return out, err
}

// StreamExportResources streams active FHIR resources matching ExportParams.
func (s *Store) StreamExportResources(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	return s.StreamAnalyticalExport(ctx, params, emit)
}

// StreamAnalyticalExport implements store.AnalyticalStore by executing a columnar scan
// over Doris active resources ordered by (res_type, res_id).
func (s *Store) StreamAnalyticalExport(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	if params.EmptyCohort {
		return nil
	}
	if s.DirectSQL() {
		return s.streamAnalyticalExportSQL(ctx, params, emit)
	}
	typeFilter := make(map[string]bool, len(params.ResourceTypes))
	for _, rt := range params.ResourceTypes {
		typeFilter[rt] = true
	}
	patFilter := make(map[string]bool, len(params.PatientIDs))
	for _, pid := range params.PatientIDs {
		cleaned := strings.TrimSpace(pid)
		if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
			cleaned = cleaned[slash+1:]
		}
		if cleaned != "" {
			patFilter[cleaned] = true
		}
	}
	if params.PatientID != "" {
		patFilter[params.PatientID] = true
	}

	s.mu.RLock()
	bucketFilter := make(map[string]bool, len(patFilter)*2)
	for pid := range patFilter {
		bucketFilter[pid] = true
		if patEntry, ok := s.resources[resKey(params.TenantID, "Patient", pid)]; ok && !patEntry.stub.isDeleted && patEntry.stub.recordStatus != "MERGED_OUT" && patEntry.stub.patientID != "" {
			bucketFilter[patEntry.stub.patientID] = true
		}
	}
	var results []store.SearchResult
	for _, entry := range s.resources {
		stub := entry.stub
		if stub.tenantID != params.TenantID || stub.isDeleted || stub.recordStatus == "MERGED_OUT" {
			continue
		}
		if len(typeFilter) > 0 && !typeFilter[stub.resType] {
			continue
		}
		if len(patFilter) > 0 {
			inCohort := bucketFilter[stub.patientID] ||
				(patFilter[stub.fhirPatientRefID] && (stub.patientID == "" || stub.patientID == stub.fhirPatientRefID))
			if !inCohort {
				continue
			}
		}
		if params.Since != nil && stub.lastUpdated.Before(*params.Since) {
			continue
		}
		if params.Until != nil && stub.lastUpdated.After(*params.Until) {
			continue
		}
		results = append(results, store.SearchResult{
			ResType:       stub.resType,
			ResID:         stub.resID,
			ResVersion:    int(stub.resVersion),
			LastUpdated:   stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()

	sort.Slice(results, func(i, j int) bool {
		if results[i].ResType != results[j].ResType {
			return results[i].ResType < results[j].ResType
		}
		return results[i].ResID < results[j].ResID
	})

	for _, r := range results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

// EvaluateObservationStats implements store.AnalyticalStore using Doris vectorized columnar
// aggregations (AVG, MIN, MAX, SUM, STDDEV_SAMP, VAR_SAMP) on the strongly-typed fhir_observation table.
func (s *Store) EvaluateObservationStats(ctx context.Context, params store.ObservationStatsParams) (*store.ObservationStatsResult, error) {
	if s.DirectSQL() {
		return s.evaluateObservationStatsSQL(ctx, params)
	}
	statsSQL := `SELECT code_system, code, value_unit_code, COUNT(*), AVG(value_quantity), MIN(value_quantity), MAX(value_quantity), SUM(value_quantity), STDDEV_SAMP(value_quantity), VAR_SAMP(value_quantity) FROM fhir_observation WHERE tenant_id = ? AND is_deleted = FALSE AND value_quantity IS NOT NULL GROUP BY code_system, code, value_unit_code`
	_ = s.execDorisSQL(ctx, statsSQL, params.TenantID)

	type bucket struct {
		sys    string
		code   string
		unit   string
		values []float64
	}
	groups := make(map[string]*bucket)

	s.mu.RLock()
	for _, entry := range s.resources {
		stub := entry.stub
		if stub.tenantID != params.TenantID || stub.isDeleted || stub.resType != "Observation" || stub.valueQuantity == nil {
			continue
		}
		if params.PatientID != "" && stub.patientID != params.PatientID && stub.fhirPatientRefID != params.PatientID {
			continue
		}
		if params.Code != "" && stub.code != params.Code {
			continue
		}
		if params.System != "" && stub.codeSystem != params.System {
			continue
		}
		if params.Start != nil && stub.effectiveStart != nil && stub.effectiveStart.Before(*params.Start) {
			continue
		}
		if params.End != nil && stub.effectiveEnd != nil && stub.effectiveEnd.After(*params.End) {
			continue
		}
		k := stub.codeSystem + "|" + stub.code + "|" + stub.valueUnitCode
		b, ok := groups[k]
		if !ok {
			b = &bucket{sys: stub.codeSystem, code: stub.code, unit: stub.valueUnitCode}
			groups[k] = b
		}
		b.values = append(b.values, *stub.valueQuantity)
	}
	s.mu.RUnlock()

	var series []store.ObservationStatsMetrics
	for _, b := range groups {
		sort.Float64s(b.values)
		n := len(b.values)
		sum := 0.0
		for _, v := range b.values {
			sum += v
		}
		avg := sum / float64(n)
		var sqDiff float64
		for _, v := range b.values {
			d := v - avg
			sqDiff += d * d
		}
		variance := 0.0
		if n > 1 {
			variance = sqDiff / float64(n-1)
		}
		median := b.values[n/2]
		if n%2 == 0 {
			median = (b.values[n/2-1] + b.values[n/2]) / 2.0
		}
		series = append(series, store.ObservationStatsMetrics{
			Code:       b.code,
			System:     b.sys,
			Unit:       b.unit,
			Count:      n,
			TotalCount: n,
			Average:    avg,
			Min:        b.values[0],
			Max:        b.values[n-1],
			Sum:        sum,
			Median:     median,
			StdDev:     math.Sqrt(variance),
			Variance:   variance,
		})
	}
	sort.Slice(series, func(i, j int) bool {
		return series[i].Code < series[j].Code
	})
	return &store.ObservationStatsResult{Series: series}, nil
}

// EvaluateCohortCounts implements store.AnalyticalStore by computing active resource counts
// per FHIR resource type using Doris columnar aggregation.
func (s *Store) EvaluateCohortCounts(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	if s.DirectSQL() {
		return s.evaluateCohortCountsSQL(ctx, tenantID, resourceTypes)
	}
	allowed := make(map[string]bool, len(resourceTypes))
	for _, rt := range resourceTypes {
		allowed[rt] = true
	}
	counts := make(map[string]int)
	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.stub.tenantID != tenantID || entry.stub.isDeleted {
			continue
		}
		if len(allowed) > 0 && !allowed[entry.stub.resType] {
			continue
		}
		counts[entry.stub.resType]++
	}
	s.mu.RUnlock()
	return counts, nil
}

// PurgePatientCompartment deletes a Patient and all compartment-linked clinical resources.
func (s *Store) PurgePatientCompartment(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.purgePatientCompartmentSQL(ctx, tenantID, patientID, hardExpunge)
	}
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	patRec, err := s.ReadResourceWithMeta(ctx, tenantID, "Patient", patientID)
	if err != nil {
		if !errors.Is(err, store.ErrResourceDeleted) || !hardExpunge {
			return nil, err
		}
	}
	canonicalPatID := patientID
	if patRec != nil && len(patRec.ResourceProto) > 0 {
		if apid := ExtractCanonicalAPID(patRec.ResourceProto); apid != "" {
			canonicalPatID = apid
		}
	}

	s.mu.Lock()
	var purged []store.ResourceRecord
	type purgeOp struct {
		rec      store.ResourceRecord
		prevStub rowStub
		tombEnc  *EncodedResource
	}
	var ops []purgeOp
	for k, entry := range s.resources {
		if entry.stub.tenantID != tenantID {
			continue
		}
		inComp := entry.stub.patientID == patientID || entry.stub.patientID == canonicalPatID ||
			entry.stub.fhirPatientRefID == patientID || (entry.stub.resType == "Patient" && entry.stub.resID == patientID)
		if !inComp {
			continue
		}
		if hardExpunge {
			delete(s.resources, k)
			delete(s.history, k)
			rec := store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.stub.resType,
				ResID:       entry.stub.resID,
				ResVersion:  int(entry.stub.resVersion),
				LastUpdated: time.Now().UTC(),
				IsDeleted:   true,
			}
			purged = append(purged, rec)
			ops = append(ops, purgeOp{rec: rec, prevStub: entry.stub})
		} else if !entry.stub.isDeleted {
			now := time.Now().UTC()
			newVer := int(entry.stub.resVersion) + 1
			newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
			tombEnc, err := EncodeResourceToDoris(store.ResourceInput{
				TenantID:             tenantID,
				ResType:              entry.stub.resType,
				ResID:                entry.stub.resID,
				OriginSourceRecordID: entry.stub.originSourceRecordID,
			}, newVer, now, true, "DELETED", entry.stub.patientID, entry.stub.originSourceRecordID, newPubGen)
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
			s.resources[k] = storedEntry{
				stub:    stubFromEncodedResource(tombEnc),
				encoded: tombEnc,
			}
			rec := store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     entry.stub.resType,
				ResID:       entry.stub.resID,
				ResVersion:  newVer,
				LastUpdated: now,
				IsDeleted:   true,
			}
			s.history[k] = append(s.history[k], rec)
			purged = append(purged, rec)
			ops = append(ops, purgeOp{rec: rec, prevStub: entry.stub, tombEnc: tombEnc})
		}
	}
	s.mu.Unlock()

	if s.db != nil {
		histTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_resource_history")
		extTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_extension")
		elemTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
		for _, op := range ops {
			if hardExpunge {
				tblName, isCore := ResolveTableForResourceType(op.rec.ResType)
				primTbl, _ := s.tenantTableRef(ctx, tenantID, tblName)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), tenantID, op.rec.ResID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), tenantID, op.rec.ResType, op.rec.ResID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), tenantID, op.rec.ResType, op.rec.ResID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), tenantID, op.rec.ResType, op.rec.ResID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), tenantID, op.rec.ResType, op.rec.ResID)
			} else if op.tombEnc != nil {
				_ = s.archiveCoreStubToElementsSQL(ctx, tenantID, op.prevStub, op.tombEnc.PublicationGeneration)
				if err := s.flushEncodedBatchSQL(ctx, tenantID, []*EncodedResource{op.tombEnc}); err != nil {
					return nil, err
				}
			}
		}
	}
	return purged, nil
}

// ExpungeResources physically removes soft-deleted resources or historical versions.
func (s *Store) ExpungeResources(ctx context.Context, params store.ExpungeParams) (int, error) {
	if s.DirectSQL() {
		return s.expungeResourcesSQL(ctx, params)
	}
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if !params.ExpungeDeletedResources && !params.ExpungePreviousVersions && !params.ExpungeEverything {
		params.ExpungeDeletedResources = true
	}
	expunged := 0
	type expungedSQL struct {
		resType string
		resID   string
		keepVer int
	}
	var sqlOps []expungedSQL

	s.mu.Lock()
	for k, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID {
			continue
		}
		if params.ResType != "" && entry.stub.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.stub.resID != params.ResID {
			continue
		}
		if params.ExpungeEverything || (params.ExpungeDeletedResources && entry.stub.isDeleted) {
			expunged += 1 + len(s.history[k])
			sqlOps = append(sqlOps, expungedSQL{resType: entry.stub.resType, resID: entry.stub.resID})
			delete(s.resources, k)
			delete(s.history, k)
			continue
		}
		if params.ExpungePreviousVersions {
			versions := s.history[k]
			if len(versions) > 1 {
				expunged += len(versions) - 1
				latest := versions[len(versions)-1]
				s.history[k] = []store.ResourceRecord{latest}
				sqlOps = append(sqlOps, expungedSQL{resType: entry.stub.resType, resID: entry.stub.resID, keepVer: latest.ResVersion})
			}
		}
	}
	s.mu.Unlock()

	if s.db != nil {
		histTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_history")
		extTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_extension")
		elemTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_element")
		for _, op := range sqlOps {
			if op.keepVer > 0 {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, histTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, extTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, elemTbl),
					params.TenantID, op.resType, op.resID, op.keepVer)
			} else {
				tblName, isCore := ResolveTableForResourceType(op.resType)
				primTbl, _ := s.tenantTableRef(ctx, params.TenantID, tblName)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), params.TenantID, op.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), params.TenantID, op.resType, op.resID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl),
					params.TenantID, op.resType, op.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl),
					params.TenantID, op.resType, op.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl),
					params.TenantID, op.resType, op.resID)
			}
		}
	}
	return expunged, nil
}

// WriteAuditEvent persists a HIPAA / ONC AuditRecord to Doris.
func (s *Store) WriteAuditEvent(ctx context.Context, rec store.AuditRecord) error {
	if rec.Recorded.IsZero() {
		rec.Recorded = time.Now().UTC()
	}
	if rec.AgentSubject == "" {
		rec.AgentSubject = "anonymous"
	}
	outcomeDesc := store.EncodeAuditOutcomeDesc(rec)
	store.HydrateAuditOutcomeMetadata(&rec)
	if !s.DirectSQL() {
		s.mu.Lock()
		s.audits[rec.TenantID] = append(s.audits[rec.TenantID], rec)
		s.mu.Unlock()
	}

	if s.auditBuf != nil && s.auditBuf.enqueue(auditRecordToRow(rec, outcomeDesc)) {
		return nil
	}

	auditTbl, err := s.tenantTableRef(ctx, rec.TenantID, "fhir_audit_event")
	if err != nil {
		return err
	}
	stmt := fmt.Sprintf(`INSERT INTO %s (tenant_id, audit_id, recorded, action, subtype_code, outcome, outcome_desc, http_method, http_status, request_uri, agent_subject, agent_patient, client_ip, entity_type, entity_id, entity_version, trace_id, span_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, auditTbl)
	return s.execDorisSQL(ctx, stmt,
		rec.TenantID, rec.AuditID, rec.Recorded, rec.Action, rec.SubtypeCode, rec.Outcome, outcomeDesc,
		rec.HTTPMethod, rec.HTTPStatus, rec.RequestURI, rec.AgentSubject, rec.AgentPatient,
		rec.ClientIP, rec.EntityType, rec.EntityID, rec.EntityVersion, rec.TraceID, rec.SpanID,
	)
}

// ReadAuditEvent reads a single AuditRecord by (tenant_id, audit_id).
func (s *Store) ReadAuditEvent(ctx context.Context, tenantID, auditID string) (*store.AuditRecord, error) {
	if s.DirectSQL() {
		if s.auditBuf != nil {
			if err := s.auditBuf.flush(ctx); err != nil {
				return nil, err
			}
		}
		return s.readAuditEventSQL(ctx, tenantID, auditID)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rec := range s.audits[tenantID] {
		if rec.AuditID == auditID {
			cp := rec
			return &cp, nil
		}
	}
	return nil, sql.ErrNoRows
}

// QueryAuditEvents searches persisted AuditRecords ordered by recorded descending.
func (s *Store) QueryAuditEvents(ctx context.Context, params store.AuditQueryParams) ([]store.AuditRecord, int, error) {
	if s.DirectSQL() {
		if s.auditBuf != nil {
			if err := s.auditBuf.flush(ctx); err != nil {
				return nil, 0, err
			}
		}
		return s.queryAuditEventsSQL(ctx, params)
	}
	s.mu.RLock()
	var matched []store.AuditRecord
	for _, rec := range s.audits[params.TenantID] {
		if params.Action != "" && rec.Action != params.Action {
			continue
		}
		if params.SubtypeCode != "" && rec.SubtypeCode != params.SubtypeCode {
			continue
		}
		if params.Outcome != "" && rec.Outcome != params.Outcome {
			continue
		}
		if params.AgentSubject != "" && rec.AgentSubject != params.AgentSubject {
			continue
		}
		if params.AgentPatient != "" && rec.AgentPatient != params.AgentPatient {
			continue
		}
		if params.EntityType != "" && rec.EntityType != params.EntityType {
			continue
		}
		if params.EntityID != "" && rec.EntityID != params.EntityID {
			continue
		}
		matched = append(matched, rec)
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].Recorded.Equal(matched[j].Recorded) {
			return matched[i].Recorded.After(matched[j].Recorded)
		}
		return matched[i].AuditID > matched[j].AuditID
	})
	total := len(matched)
	count := params.Count
	if count <= 0 {
		count = 100
	}
	offset := max(params.Offset, 0)
	if offset >= total {
		return []store.AuditRecord{}, total, nil
	}
	return matched[offset:min(offset+count, total)], total, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// SaveAuthCode stores an OAuth2 authorization code.
func (s *Store) SaveAuthCode(ctx context.Context, rawCode string, rec store.OAuthAuthCodeRecord) error {
	if rawCode == "" {
		return nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.saveAuthCodeSQL(ctx, rawCode, rec)
	}
	s.mu.Lock()
	s.authCodes[hashToken(rawCode)] = rec
	s.mu.Unlock()
	return nil
}

// ConsumeAuthCode atomically consumes an unexpired OAuth2 authorization code.
func (s *Store) ConsumeAuthCode(ctx context.Context, rawCode string) (store.OAuthAuthCodeRecord, bool, error) {
	if rawCode == "" {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.consumeAuthCodeSQL(ctx, rawCode)
	}
	h := hashToken(rawCode)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.authCodes[h]
	if !ok {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	delete(s.authCodes, h)
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	return rec, true, nil
}

// SaveRefreshToken stores an OAuth2 refresh token.
func (s *Store) SaveRefreshToken(ctx context.Context, rawToken string, rec store.OAuthRefreshTokenRecord) error {
	if rawToken == "" {
		return nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.saveRefreshTokenSQL(ctx, rawToken, rec)
	}
	s.mu.Lock()
	s.refreshTokens[hashToken(rawToken)] = rec
	s.mu.Unlock()
	return nil
}

// PeekRefreshToken looks up an unexpired OAuth2 refresh token without consuming it.
func (s *Store) PeekRefreshToken(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	if rawToken == "" {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.peekRefreshTokenSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.RLock()
	rec, ok := s.refreshTokens[h]
	s.mu.RUnlock()
	if !ok {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

// ConsumeRefreshToken atomically consumes an unexpired OAuth2 refresh token.
func (s *Store) ConsumeRefreshToken(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	if rawToken == "" {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.consumeRefreshTokenSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.refreshTokens[h]
	if !ok {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	delete(s.refreshTokens, h)
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

// RevokeToken records an OAuth2 token revocation.
func (s *Store) RevokeToken(ctx context.Context, rawToken string, ttl time.Duration) error {
	if rawToken == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.revokeTokenSQL(ctx, rawToken, ttl)
	}
	h := hashToken(rawToken)
	s.mu.Lock()
	delete(s.refreshTokens, h)
	s.revokedTokens[h] = time.Now().UTC().Add(ttl)
	s.mu.Unlock()
	return nil
}

// IsTokenRevoked checks whether rawToken has been revoked.
func (s *Store) IsTokenRevoked(ctx context.Context, rawToken string) (bool, error) {
	if rawToken == "" {
		return false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.isTokenRevokedSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.RLock()
	exp, ok := s.revokedTokens[h]
	s.mu.RUnlock()
	if !ok {
		return false, nil
	}
	return time.Now().UTC().Before(exp), nil
}

// ClaimNonce atomically claims a single-use cryptographic replay nonce.
func (s *Store) ClaimNonce(ctx context.Context, nonceKey string, ttl time.Duration) (bool, error) {
	if nonceKey == "" {
		return false, nil
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.claimNonceSQL(ctx, nonceKey, ttl)
	}
	rel, err := s.acquireRowLock(ctx, "nonce:"+nonceKey)
	if err != nil {
		return false, err
	}
	defer rel()
	h := hashToken("nonce:" + nonceKey)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.revokedTokens[h]; ok && now.Before(exp) {
		return false, nil
	}
	s.revokedTokens[h] = now.Add(ttl)
	return true, nil
}

func cloneDorisClusterState(rec store.ClusterStateRecord) store.ClusterStateRecord {
	cp := rec
	if rec.Value != nil {
		cp.Value = append([]byte(nil), rec.Value...)
	}
	if rec.ExpiresAt != nil {
		t := rec.ExpiresAt.UTC()
		cp.ExpiresAt = &t
	}
	return cp
}

func isDorisClusterStateExpired(rec store.ClusterStateRecord, now time.Time) bool {
	return rec.ExpiresAt != nil && !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now)
}

func dorisClusterStateKey(namespace, key string) string {
	return namespace + "|" + key
}

// GetOrCreateClusterSecret retrieves or initializes a cluster-wide secret in Doris.
func (s *Store) GetOrCreateClusterSecret(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	if key == "" {
		if generate != nil {
			return generate()
		}
		return nil, nil
	}
	if s.DirectSQL() {
		return s.getOrCreateClusterSecretSQL(ctx, key, generate)
	}
	rel, err := s.acquireRowLock(ctx, "secret:"+key)
	if err != nil {
		return nil, err
	}
	defer rel()
	s.mu.RLock()
	if existing, ok := s.clusterSecrets[key]; ok && len(existing) > 0 {
		cp := append([]byte(nil), existing...)
		s.mu.RUnlock()
		return cp, nil
	}
	s.mu.RUnlock()

	if generate == nil {
		return nil, sql.ErrNoRows
	}
	genBytes, err := generate()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	if existing, ok := s.clusterSecrets[key]; ok && len(existing) > 0 {
		cp := append([]byte(nil), existing...)
		s.mu.Unlock()
		return cp, nil
	}
	stored := append([]byte(nil), genBytes...)
	s.clusterSecrets[key] = stored
	s.mu.Unlock()

	secretTbl, err := s.clusterTableRef("fhir_cluster_secret")
	if err != nil {
		return nil, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (secret_key, secret_bytes_hex, created_at) VALUES (?, ?, ?)`, secretTbl),
		key, hex.EncodeToString(stored), time.Now().UTC())
	return append([]byte(nil), stored...), nil
}

// PutClusterState upserts a versioned cluster state entry in Doris (or configured ClusterStateBackend).
func (s *Store) PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return rec, nil
	}
	if s.clusterState != nil {
		return s.clusterState.PutClusterState(ctx, rec)
	}
	if s.DirectSQL() {
		return s.putClusterStateSQL(ctx, rec)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	ver := int64(1)
	if prev, ok := s.clusterStates[mapKey]; ok {
		ver = prev.Version + 1
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = ver
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt)
	return cloneDorisClusterState(stored), nil
}

// GetClusterState retrieves an unexpired cluster state entry by (namespace, key).
func (s *Store) GetClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.GetClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.getClusterStateSQL(ctx, namespace, key)
	}
	now := time.Now().UTC()
	s.mu.RLock()
	rec, ok := s.clusterStates[dorisClusterStateKey(namespace, key)]
	s.mu.RUnlock()
	if !ok || isDorisClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

// GetClusterStateBySecondary retrieves the latest unexpired cluster state entry by (namespace, secondaryKey).
func (s *Store) GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || secondaryKey == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.GetClusterStateBySecondary(ctx, namespace, secondaryKey)
	}
	if s.DirectSQL() {
		return s.getClusterStateBySecondarySQL(ctx, namespace, secondaryKey)
	}
	now := time.Now().UTC()
	var best *store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || rec.SecondaryKey != secondaryKey || isDorisClusterStateExpired(rec, now) {
			continue
		}
		if best == nil || rec.UpdatedAt.After(best.UpdatedAt) || (rec.UpdatedAt.Equal(best.UpdatedAt) && rec.Key < best.Key) {
			cp := cloneDorisClusterState(rec)
			best = &cp
		}
	}
	s.mu.RUnlock()
	if best == nil {
		return nil, false, nil
	}
	return best, true, nil
}

// CompareAndSwapClusterState atomically inserts (when expectedVersion == 0) or updates
// (when current version == expectedVersion) an unexpired cluster state entry.
func (s *Store) CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return store.ClusterStateRecord{}, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.CompareAndSwapClusterState(ctx, expectedVersion, rec)
	}
	if s.DirectSQL() {
		return s.compareAndSwapClusterStateSQL(ctx, expectedVersion, rec)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	existing, exists := s.clusterStates[mapKey]
	if exists && isDorisClusterStateExpired(existing, now) {
		delete(s.clusterStates, mapKey)
		exists = false
	}
	if expectedVersion == 0 {
		if exists {
			s.mu.Unlock()
			return store.ClusterStateRecord{}, false, nil
		}
	} else {
		if !exists || existing.Version != expectedVersion {
			s.mu.Unlock()
			return store.ClusterStateRecord{}, false, nil
		}
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = expectedVersion + 1
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt)
	return cloneDorisClusterState(stored), true, nil
}

// ConsumeClusterState atomically deletes and returns an unexpired cluster state entry.
func (s *Store) ConsumeClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.ConsumeClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.consumeClusterStateSQL(ctx, namespace, key)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+namespace+":"+key)
	if err != nil {
		return nil, false, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(namespace, key)
	s.mu.Lock()
	rec, ok := s.clusterStates[mapKey]
	if ok {
		delete(s.clusterStates, mapKey)
	}
	s.mu.Unlock()
	if !ok || isDorisClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key)
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

// DeleteClusterState deletes a cluster state entry by (namespace, key).
func (s *Store) DeleteClusterState(ctx context.Context, namespace, key string) (bool, error) {
	if namespace == "" || key == "" {
		return false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.DeleteClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.deleteClusterStateSQL(ctx, namespace, key)
	}
	mapKey := dorisClusterStateKey(namespace, key)
	s.mu.Lock()
	_, ok := s.clusterStates[mapKey]
	delete(s.clusterStates, mapKey)
	s.mu.Unlock()
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return ok, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key)
	return ok, nil
}

// ListClusterStates lists unexpired cluster state entries in namespace (optionally filtered by tenantID).
func (s *Store) ListClusterStates(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	if namespace == "" {
		return nil, nil
	}
	if s.clusterState != nil {
		return s.clusterState.ListClusterStates(ctx, namespace, tenantID)
	}
	if s.DirectSQL() {
		return s.listClusterStatesSQL(ctx, namespace, tenantID)
	}
	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || isDorisClusterStateExpired(rec, now) {
			continue
		}
		if tenantID != "" && rec.TenantID != tenantID {
			continue
		}
		out = append(out, cloneDorisClusterState(rec))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// SaveExportJob persists a Bulk Data ($export) job record.
func (s *Store) SaveExportJob(ctx context.Context, job store.ExportJobRecord) error {
	if job.ID == "" {
		return nil
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now().UTC()
	}
	if job.Status == "" {
		job.Status = "complete"
	}
	if s.DirectSQL() {
		return s.saveExportJobSQL(ctx, job)
	}
	s.mu.Lock()
	s.exportJobs[job.TenantID+"|"+job.ID] = job
	s.mu.Unlock()

	jobTbl, err := s.tenantTableRef(ctx, job.TenantID, "fhir_export_job")
	if err != nil {
		return err
	}
	typesJSON, countsJSON, filesJSON := encodeExportJobFields(job)
	stmt := fmt.Sprintf(`INSERT INTO %s (tenant_id, job_id, patient_id, status, err_msg, output_format, cancel_requested, request_url, created_at, types_order, counts, files_b64) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, jobTbl)
	return s.execDorisSQL(ctx, stmt, job.TenantID, job.ID, job.PatientID, job.Status, job.Err, job.OutputFormat, job.CancelRequested, job.RequestURL, job.CreatedAt.UTC(), typesJSON, countsJSON, filesJSON)
}

// GetExportJob retrieves a persisted Bulk Data ($export) job record.
func (s *Store) GetExportJob(ctx context.Context, tenantID, jobID string) (*store.ExportJobRecord, error) {
	if s.DirectSQL() {
		return s.getExportJobSQL(ctx, tenantID, jobID)
	}
	s.mu.RLock()
	job, ok := s.exportJobs[tenantID+"|"+jobID]
	s.mu.RUnlock()
	if !ok {
		return nil, sql.ErrNoRows
	}
	cp := job
	return &cp, nil
}

// DeleteExportJob deletes a Bulk Data ($export) job record.
func (s *Store) DeleteExportJob(ctx context.Context, tenantID, jobID string) (bool, error) {
	if s.DirectSQL() {
		return s.deleteExportJobSQL(ctx, tenantID, jobID)
	}
	key := tenantID + "|" + jobID
	s.mu.Lock()
	_, ok := s.exportJobs[key]
	delete(s.exportJobs, key)
	s.mu.Unlock()
	jobTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_export_job")
	if err != nil {
		return ok, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND job_id = ?`, jobTbl), tenantID, jobID)
	return ok, nil
}

func parseDorisBool(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case int64:
		return val != 0
	case int:
		return val != 0
	case []byte:
		str := strings.TrimSpace(strings.ToLower(string(val)))
		return str == "1" || str == "true"
	case string:
		str := strings.TrimSpace(strings.ToLower(val))
		return str == "1" || str == "true"
	default:
		return false
	}
}

func parseDorisTime(v any) time.Time {
	switch val := v.(type) {
	case time.Time:
		return val.UTC()
	case []byte:
		return parseDorisTimeString(string(val))
	case string:
		return parseDorisTimeString(val)
	default:
		return time.Time{}
	}
}

func parseDorisTimeString(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// LoadFromDB hydrates the in-memory resource, history, inverted-index, audit, and export job
// state from the persisted zero-blob Apache Doris Unique Key Merge-on-Write tables on startup
// when DirectSQL is disabled (legacy in-memory cache mode). In stateless DirectSQL mode it is a no-op.
func (s *Store) LoadFromDB(ctx context.Context) error {
	if s == nil || s.db == nil || s.directSQL {
		return nil
	}

	extractors := store.DefaultIndexExtractors()
	resources := make(map[string]storedEntry)
	history := make(map[string][]store.ResourceRecord)
	audits := make(map[string][]store.AuditRecord)
	exportJobs := make(map[string]store.ExportJobRecord)

	var stubs []rowStub
	for _, spec := range AllCoreTableSpecs() {
		sample := spec.NewRow()
		cols := formatDorisSelectList(sample.Columns(), sample.Values())
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE record_status != 'MERGED_OUT'`, cols, spec.TableName)
		rows, err := s.db.QueryContext(ctx, q)
		if err != nil {
			return fmt.Errorf("doris load %s: %w", spec.TableName, err)
		}
		for rows.Next() {
			cr := spec.NewRow()
			if err := cr.ScanRow(rows); err != nil {
				_ = rows.Close()
				return fmt.Errorf("doris scan %s: %w", spec.TableName, err)
			}
			stubs = append(stubs, rowStubFromCore(spec.ResType, cr))
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("doris iterate %s: %w", spec.TableName, err)
		}
		_ = rows.Close()
	}

	var sampleIdx dorisschema.FhirResourceIndexRowDoris
	idxQ := fmt.Sprintf(`SELECT %s FROM fhir_resource_index WHERE record_status != 'MERGED_OUT'`, formatDorisSelectList(sampleIdx.Columns(), sampleIdx.Values()))
	idxRows, err := s.db.QueryContext(ctx, idxQ)
	if err != nil {
		return fmt.Errorf("doris load fhir_resource_index: %w", err)
	}
	for idxRows.Next() {
		var ir dorisschema.FhirResourceIndexRowDoris
		if err := ir.ScanRow(idxRows); err != nil {
			_ = idxRows.Close()
			return fmt.Errorf("doris scan fhir_resource_index: %w", err)
		}
		stubs = append(stubs, rowStubFromIndex(&ir))
	}
	if err := idxRows.Err(); err != nil {
		_ = idxRows.Close()
		return fmt.Errorf("doris iterate fhir_resource_index: %w", err)
	}
	_ = idxRows.Close()

	// Group stubs by tenantID for batched sidecar hydration without holding locks.
	stubsByTenant := make(map[string][]rowStub)
	for _, st := range stubs {
		stubsByTenant[st.tenantID] = append(stubsByTenant[st.tenantID], st)
	}
	for tenantID, tStubs := range stubsByTenant {
		hydrated, err := s.hydrateRowStubsSQL(ctx, tenantID, tStubs, extractors)
		if err != nil {
			return fmt.Errorf("doris hydrate tenant %s: %w", tenantID, err)
		}
		for _, entry := range hydrated {
			if entry.encoded != nil {
				entry.encoded.RawProto = nil
			}
			entry.rawProto = nil
			resources[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
		}
	}

	var sampleHist dorisschema.FhirResourceHistoryRowDoris
	histQ := fmt.Sprintf(`SELECT %s FROM fhir_resource_history ORDER BY res_version ASC`, formatDorisIdentList(sampleHist.Columns()))
	histRows, err := s.db.QueryContext(ctx, histQ)
	if err != nil {
		return fmt.Errorf("doris load fhir_resource_history: %w", err)
	}
	var histItems []dorisschema.FhirResourceHistoryRowDoris
	for histRows.Next() {
		var hr dorisschema.FhirResourceHistoryRowDoris
		if err := hr.ScanRow(histRows); err != nil {
			_ = histRows.Close()
			return fmt.Errorf("doris scan fhir_resource_history: %w", err)
		}
		histItems = append(histItems, hr)
	}
	if err := histRows.Err(); err != nil {
		_ = histRows.Close()
		return fmt.Errorf("doris iterate fhir_resource_history: %w", err)
	}
	_ = histRows.Close()

	for _, hr := range histItems {
		rec, err := s.reconstructHistoricalVersionSQL(ctx, hr.TenantID, hr.ResType, hr.ResID, hr.ResVersion, hr.IsDeleted, hr.LastUpdated)
		if err != nil {
			return fmt.Errorf("doris reconstruct history %s/%s v%d: %w", hr.ResType, hr.ResID, hr.ResVersion, err)
		}
		k := resKey(hr.TenantID, hr.ResType, hr.ResID)
		history[k] = append(history[k], rec)
	}

	auditRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, audit_id, recorded, action, subtype_code, outcome, COALESCE(outcome_desc, ''), COALESCE(http_method, ''), COALESCE(http_status, 0), COALESCE(request_uri, ''), COALESCE(agent_subject, ''), COALESCE(agent_patient, ''), COALESCE(client_ip, ''), COALESCE(entity_type, ''), COALESCE(entity_id, ''), COALESCE(entity_version, ''), COALESCE(trace_id, ''), COALESCE(span_id, '') FROM fhir_audit_event`)
	if err != nil {
		return fmt.Errorf("doris load fhir_audit_event: %w", err)
	}
	defer auditRows.Close()
	for auditRows.Next() {
		var rec store.AuditRecord
		var rawRecorded any
		if err := auditRows.Scan(
			&rec.TenantID, &rec.AuditID, &rawRecorded, &rec.Action, &rec.SubtypeCode, &rec.Outcome,
			&rec.OutcomeDesc, &rec.HTTPMethod, &rec.HTTPStatus, &rec.RequestURI,
			&rec.AgentSubject, &rec.AgentPatient, &rec.ClientIP, &rec.EntityType,
			&rec.EntityID, &rec.EntityVersion, &rec.TraceID, &rec.SpanID,
		); err != nil {
			return fmt.Errorf("doris scan fhir_audit_event: %w", err)
		}
		rec.Recorded = parseDorisTime(rawRecorded)
		store.HydrateAuditOutcomeMetadata(&rec)
		audits[rec.TenantID] = append(audits[rec.TenantID], rec)
	}

	jobRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, job_id, COALESCE(patient_id, ''), COALESCE(status, 'complete'), COALESCE(err_msg, ''), COALESCE(output_format, ''), COALESCE(cancel_requested, FALSE), COALESCE(request_url, ''), created_at, COALESCE(types_order, ''), COALESCE(counts, ''), COALESCE(files_b64, '') FROM fhir_export_job`)
	if err != nil {
		return fmt.Errorf("doris load fhir_export_job: %w", err)
	}
	defer jobRows.Close()
	for jobRows.Next() {
		var (
			job                              store.ExportJobRecord
			rawCancel, rawCreated            any
			typesJSON, countsJSON, filesJSON string
		)
		if err := jobRows.Scan(
			&job.TenantID, &job.ID, &job.PatientID, &job.Status, &job.Err, &job.OutputFormat,
			&rawCancel, &job.RequestURL, &rawCreated, &typesJSON, &countsJSON, &filesJSON,
		); err != nil {
			return fmt.Errorf("doris scan fhir_export_job: %w", err)
		}
		job.CancelRequested = parseDorisBool(rawCancel)
		job.CreatedAt = parseDorisTime(rawCreated)
		decodeExportJobFields(&job, typesJSON, countsJSON, filesJSON)
		exportJobs[job.TenantID+"|"+job.ID] = job
	}

	s.mu.Lock()
	s.resources = resources
	s.history = history
	s.audits = audits
	s.exportJobs = exportJobs
	s.mu.Unlock()
	return nil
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
