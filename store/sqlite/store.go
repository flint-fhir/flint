package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flint-fhir/flint/store"
)

// Option configures a SQLite Store.
type Option func(*Store)

// WithJournalMode configures the SQLite journal_mode ("WAL", "MEMORY", or "DELETE").
func WithJournalMode(mode JournalMode) Option {
	return func(s *Store) {
		if mode != "" {
			s.journalMode = mode
		}
	}
}

// WithDSN configures the SQLite file path or URI (e.g. "flint.db" or ":memory:").
func WithDSN(dsn string) Option {
	return func(s *Store) {
		if trimmed := strings.TrimSpace(dsn); trimmed != "" {
			s.dsn = trimmed
		}
	}
}

type sqliteEntry struct {
	tenantID       string
	resType        string
	resID          string
	resVersion     int
	isDeleted      bool
	lastUpdated    time.Time
	idempotencyKey string
	resourceProto  []byte
	patientID      string
	encounterID    string
	indexes        *store.SearchIndexes
}

var sqlitePathWriteLocks sync.Map

// Store implements store.Store and store.AnalyticalStore for embedded SQLite WAL deployments.
//
// In SQLite WAL mode, readers execute concurrently while writes are serialized via a single
// write lock (writeMu) to prevent SQLITE_BUSY errors under concurrent goroutines.
type Store struct {
	db          *sql.DB
	dsn         string
	journalMode JournalMode

	writeMu          sync.Mutex
	mu               sync.RWMutex
	localEpoch       int64
	localAuditEpoch  int64
	metaSyncDisabled atomic.Bool

	resources      map[string]sqliteEntry
	history        map[string][]store.ResourceRecord
	audits         map[string][]store.AuditRecord
	authCodes      map[string]store.OAuthAuthCodeRecord
	refreshTokens  map[string]store.OAuthRefreshTokenRecord
	revokedTokens  map[string]time.Time
	exportJobs     map[string]store.ExportJobRecord
	clusterSecrets map[string][]byte
	clusterStates  map[string]store.ClusterStateRecord
	sqlLog         []string
}

var (
	_ store.Store           = (*Store)(nil)
	_ store.AnalyticalStore = (*Store)(nil)
)

// New creates a new Zero-JSON SQLite WAL store.
func New(db *sql.DB, opts ...Option) *Store {
	s := &Store{
		db:             db,
		dsn:            "flint.db",
		journalMode:    JournalWAL,
		resources:      make(map[string]sqliteEntry),
		history:        make(map[string][]store.ResourceRecord),
		audits:         make(map[string][]store.AuditRecord),
		authCodes:      make(map[string]store.OAuthAuthCodeRecord),
		refreshTokens:  make(map[string]store.OAuthRefreshTokenRecord),
		revokedTokens:  make(map[string]time.Time),
		exportJobs:     make(map[string]store.ExportJobRecord),
		clusterSecrets: make(map[string][]byte),
		clusterStates:  make(map[string]store.ClusterStateRecord),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// BackendName returns "sqlite".
func (s *Store) BackendName() string {
	return string(store.BackendSQLite)
}

// DBStats returns SQLite connection pool statistics for Prometheus scraping.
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

// JournalMode returns the configured SQLite journal_mode.
func (s *Store) JournalMode() JournalMode {
	if s == nil || s.journalMode == "" {
		return JournalWAL
	}
	return s.journalMode
}

// DSN returns the configured SQLite file path or URI.
func (s *Store) DSN() string {
	if s == nil || s.dsn == "" {
		return "flint.db"
	}
	return s.dsn
}

// ExecutedStatements returns a snapshot of the SQLite SQL statements executed by this Store.
func (s *Store) ExecutedStatements() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.sqlLog))
	copy(out, s.sqlLog)
	return out
}

func resKey(tenantID, resType, resID string) string {
	return tenantID + "|" + resType + "|" + resID
}

type sqliteTxKey struct{}

func inSQLiteTx(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	tx, ok := ctx.Value(sqliteTxKey{}).(*sql.Tx)
	return ok && tx != nil
}

func (s *Store) writeLock() *sync.Mutex {
	if s.db != nil && s.dsn != "" && s.dsn != ":memory:" {
		clean := filepath.Clean(s.dsn)
		v, _ := sqlitePathWriteLocks.LoadOrStore(clean, &sync.Mutex{})
		return v.(*sync.Mutex)
	}
	return &s.writeMu
}

func (s *Store) readDBMetaSeq(ctx context.Context, metaKey string) (int64, bool) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return 0, false
	}
	qCtx := ctx
	if qCtx == nil {
		qCtx = context.Background()
	}
	var seq int64
	err := s.db.QueryRowContext(qCtx, `SELECT meta_seq FROM fhir_sqlite_meta WHERE meta_key = ?`, metaKey).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, true
	}
	if err != nil {
		if ctx == nil || ctx.Err() == nil {
			s.metaSyncDisabled.Store(true)
		}
		return 0, false
	}
	return seq, true
}

func (s *Store) readDBEpoch(ctx context.Context) (int64, bool) {
	return s.readDBMetaSeq(ctx, "epoch")
}

func (s *Store) syncBeforeWriteLocked(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	dbSeq, ok := s.readDBEpoch(ctx)
	if !ok {
		return
	}
	s.mu.RLock()
	cur := s.localEpoch
	s.mu.RUnlock()
	if dbSeq != cur {
		qCtx := ctx
		if qCtx == nil {
			qCtx = context.Background()
		}
		_ = s.loadFromDBInternal(qCtx, false)
	}
}

func (s *Store) syncIfStale(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	dbSeq, ok := s.readDBEpoch(ctx)
	if !ok {
		return
	}
	s.mu.RLock()
	cur := s.localEpoch
	s.mu.RUnlock()
	if dbSeq == cur {
		return
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)
}

func (s *Store) bumpEpochLocked(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	qCtx := ctx
	if qCtx == nil {
		qCtx = context.Background()
	}
	if _, err := s.db.ExecContext(qCtx, `INSERT INTO fhir_sqlite_meta (meta_key, meta_seq) VALUES ('epoch', 1) ON CONFLICT (meta_key) DO UPDATE SET meta_seq = fhir_sqlite_meta.meta_seq + 1`); err != nil {
		if ctx == nil || ctx.Err() == nil {
			s.metaSyncDisabled.Store(true)
		}
		return
	}
	if seq, ok := s.readDBEpoch(qCtx); ok {
		s.mu.Lock()
		s.localEpoch = seq
		s.mu.Unlock()
	}
}

func (s *Store) syncAuditsLocked(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	dbSeq, ok := s.readDBMetaSeq(ctx, "audit_epoch")
	if !ok {
		return
	}
	s.mu.RLock()
	cur := s.localAuditEpoch
	s.mu.RUnlock()
	if dbSeq == cur {
		return
	}
	qCtx := ctx
	if qCtx == nil {
		qCtx = context.Background()
	}
	audits, err := s.queryAuditsFromDB(qCtx)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.audits = audits
	s.localAuditEpoch = dbSeq
	s.mu.Unlock()
}

func (s *Store) syncAuditsIfStale(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	dbSeq, ok := s.readDBMetaSeq(ctx, "audit_epoch")
	if !ok {
		return
	}
	s.mu.RLock()
	cur := s.localAuditEpoch
	s.mu.RUnlock()
	if dbSeq == cur {
		return
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncAuditsLocked(ctx)
}

func (s *Store) bumpAuditEpochLocked(ctx context.Context) {
	if s == nil || s.db == nil || inSQLiteTx(ctx) || s.metaSyncDisabled.Load() {
		return
	}
	qCtx := ctx
	if qCtx == nil {
		qCtx = context.Background()
	}
	if _, err := s.db.ExecContext(qCtx, `INSERT INTO fhir_sqlite_meta (meta_key, meta_seq) VALUES ('audit_epoch', 1) ON CONFLICT (meta_key) DO UPDATE SET meta_seq = fhir_sqlite_meta.meta_seq + 1`); err != nil {
		if ctx == nil || ctx.Err() == nil {
			s.metaSyncDisabled.Store(true)
		}
		return
	}
	if seq, ok := s.readDBMetaSeq(qCtx, "audit_epoch"); ok {
		s.mu.Lock()
		s.localAuditEpoch = seq
		s.mu.Unlock()
	}
}

func (s *Store) execSQLite(ctx context.Context, stmt string, args ...any) error {
	s.mu.Lock()
	if len(s.sqlLog) < 1024 {
		s.sqlLog = append(s.sqlLog, stmt)
	}
	s.mu.Unlock()

	if s.db == nil {
		return nil
	}
	if ctx != nil {
		if tx, ok := ctx.Value(sqliteTxKey{}).(*sql.Tx); ok && tx != nil {
			_, err := tx.ExecContext(ctx, stmt, args...)
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, stmt, args...)
	return err
}

// Ping verifies connectivity to the underlying SQLite database.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.PingContext(ctx)
}

// WriteResource writes a single FHIR resource and its 6 spidx_* B-tree index rows to SQLite.
func (s *Store) WriteResource(ctx context.Context, input store.ResourceInput) error {
	_, err := s.WriteResourceWithMeta(ctx, input)
	return err
}

// WriteResourceWithMeta writes a single FHIR resource under the serialized SQLite WAL writer lock.
func (s *Store) WriteResourceWithMeta(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if strings.TrimSpace(input.TenantID) == "" {
		return nil, store.ErrNoTenant
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	return s.writeUnlocked(ctx, input)
}

func extractCompartmentLinks(resType, resID string, idx *store.SearchIndexes) (string, string) {
	var patID, encID string
	if strings.EqualFold(resType, "Patient") {
		patID = resID
	}
	if strings.EqualFold(resType, "Encounter") {
		encID = resID
	}
	if idx == nil {
		return patID, encID
	}
	for _, r := range idx.References {
		if patID == "" && (strings.EqualFold(r.TargetType, "Patient") || r.SpName == "patient" || r.SpName == "beneficiary") {
			patID = r.TargetID
		}
		if encID == "" && (strings.EqualFold(r.TargetType, "Encounter") || r.SpName == "encounter" || r.SpName == "context") {
			encID = r.TargetID
		}
	}
	return patID, encID
}

func (s *Store) writeUnlocked(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	key := resKey(input.TenantID, input.ResType, input.ResID)

	s.mu.Lock()
	existing, exists := s.resources[key]
	curVersion := 0
	curDeleted := false
	if exists {
		curVersion = existing.resVersion
		curDeleted = existing.isDeleted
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
	patID, encID := extractCompartmentLinks(input.ResType, input.ResID, input.SearchIndexes)
	entry := sqliteEntry{
		tenantID:       input.TenantID,
		resType:        input.ResType,
		resID:          input.ResID,
		resVersion:     newVersion,
		isDeleted:      false,
		lastUpdated:    now,
		idempotencyKey: input.IdempotencyKey,
		resourceProto:  append([]byte(nil), input.ResourceProto...),
		patientID:      patID,
		encounterID:    encID,
		indexes:        cloneSearchIndexes(input.SearchIndexes),
	}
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

	s.resources[key] = entry
	s.history[key] = append(s.history[key], rec)
	s.mu.Unlock()

	protoBlob := entry.resourceProto
	if protoBlob == nil {
		protoBlob = []byte{}
	}

	upsertStmt := `INSERT INTO fhir_resource (tenant_id, res_type, res_id, res_version, is_deleted, last_updated, idempotency_key, resource_proto) VALUES (?, ?, ?, ?, 0, ?, ?, ?) ON CONFLICT (tenant_id, res_type, res_id) DO UPDATE SET res_version = excluded.res_version, is_deleted = 0, last_updated = excluded.last_updated, idempotency_key = excluded.idempotency_key, resource_proto = excluded.resource_proto`
	if err := s.execSQLite(ctx, upsertStmt,
		entry.tenantID, entry.resType, entry.resID, entry.resVersion,
		entry.lastUpdated.Format(time.RFC3339Nano), entry.idempotencyKey, protoBlob,
	); err != nil {
		return nil, fmt.Errorf("sqlite upsert resource: %w", err)
	}

	histStmt := `INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, is_deleted, last_updated, resource_proto) VALUES (?, ?, ?, ?, 0, ?, ?)`
	if err := s.execSQLite(ctx, histStmt,
		entry.tenantID, entry.resType, entry.resID, entry.resVersion,
		entry.lastUpdated.Format(time.RFC3339Nano), protoBlob,
	); err != nil {
		return nil, fmt.Errorf("sqlite insert history: %w", err)
	}

	if input.SearchIndexes != nil {
		for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
			_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
				entry.tenantID, entry.resType, entry.resID)
		}
		for _, st := range input.SearchIndexes.Strings {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_string (tenant_id, res_type, res_id, sp_name, sp_value, sp_value_lower) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, st.SpName, st.SpValue, strings.ToLower(st.SpValue))
		}
		for _, tk := range input.SearchIndexes.Tokens {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_token (tenant_id, res_type, res_id, sp_name, sp_system, sp_value) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, tk.SpName, tk.SpSystem, tk.SpValue)
		}
		for _, dt := range input.SearchIndexes.Dates {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_date (tenant_id, res_type, res_id, sp_name, sp_low, sp_high) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, dt.SpName, dt.SpLow.UTC().Format(time.RFC3339Nano), dt.SpHigh.UTC().Format(time.RFC3339Nano))
		}
		for _, rf := range input.SearchIndexes.References {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_reference (tenant_id, res_type, res_id, sp_name, target_type, target_id) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, rf.SpName, rf.TargetType, rf.TargetID)
		}
		for _, qt := range input.SearchIndexes.Quantities {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_quantity (tenant_id, res_type, res_id, sp_name, sp_system, sp_code, sp_value) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, qt.SpName, qt.SpSystem, qt.SpCode, qt.SpValue)
		}
		for _, u := range input.SearchIndexes.URIs {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_uri (tenant_id, res_type, res_id, sp_name, sp_value) VALUES (?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, u.SpName, u.SpValue)
		}
	}

	s.bumpEpochLocked(ctx)
	return &rec, nil
}

// WriteBatch writes a batch of FHIR resources in a single serialized SQLite WAL transaction.
func (s *Store) WriteBatch(ctx context.Context, inputs []store.ResourceInput) error {
	if len(inputs) == 0 {
		return nil
	}
	tenantID := inputs[0].TenantID
	for _, in := range inputs {
		if in.TenantID != tenantID {
			return store.ErrCrossTenantBatch
		}
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)
	for _, in := range inputs {
		if _, err := s.writeUnlocked(ctx, in); err != nil {
			return err
		}
	}
	return nil
}

// ConditionalCreateResource evaluates an If-None-Exist search query under the SQLite write lock.
func (s *Store) ConditionalCreateResource(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	return s.conditionalCreateUnlocked(ctx, input, condParams)
}

func (s *Store) conditionalCreateUnlocked(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	sr, err := s.searchSynced(ctx, condParams)
	if err != nil {
		return nil, false, err
	}
	if sr.Total > 1 {
		return nil, false, fmt.Errorf("%w: If-None-Exist matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, input.ResType)
	}
	if sr.Total == 1 && len(sr.Matches) == 1 {
		rec, err := s.readResourceWithMetaSynced(input.TenantID, input.ResType, sr.Matches[0].ResID)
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

// ConditionalUpdateResource evaluates a conditional update under the SQLite write lock.
func (s *Store) ConditionalUpdateResource(
	ctx context.Context,
	_, resType string,
	condParams store.SearchParams,
	buildInput func(matchedID string, isExisting bool) (store.ResourceInput, error),
) (*store.ResourceRecord, error) {
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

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
	sr, err := s.searchSynced(ctx, condParams)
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

// ConditionalDeleteResource evaluates a single-match conditional delete under the SQLite write lock.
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

// ConditionalDeleteResources evaluates a conditional delete under the SQLite write lock.
func (s *Store) ConditionalDeleteResources(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	maxCount int,
	verifyMatch func(matchedID string) error,
) ([]store.ResourceRecord, error) {
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	if maxCount <= 1 {
		condParams.Count = 2
	} else {
		condParams.Count = maxCount
	}
	condParams.Offset = 0
	sr, err := s.searchSynced(ctx, condParams)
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

// ExecuteTransactionBundle executes a FHIR transaction bundle atomically under the SQLite write lock.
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

	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)
	baseCtx := ctx

	s.mu.RLock()
	snapResources := make(map[string]sqliteEntry, len(s.resources))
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

	var sqlTx *sql.Tx
	if s.db != nil {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("sqlite begin transaction: %w", err)
		}
		sqlTx = tx
		ctx = context.WithValue(ctx, sqliteTxKey{}, sqlTx)
	}

	rollback := func() {
		if sqlTx != nil {
			_ = sqlTx.Rollback()
			sqlTx = nil
		}
		s.mu.Lock()
		s.resources = snapResources
		s.history = snapHistory
		s.mu.Unlock()
	}

	results := make([]store.BundleOpResult, 0, len(ops))
	for i, op := range ops {
		if op.OpType == store.BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
			targetID := op.Input.ResID
			if op.ConditionalParams != nil {
				condParams := *op.ConditionalParams
				condParams.Count = 2
				condParams.Offset = 0
				sr, err := s.searchSynced(ctx, condParams)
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

		rec, err := s.writeUnlocked(ctx, op.Input)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, op.Input.ResType, op.Input.ResID, err)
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
	if sqlTx != nil {
		if err := sqlTx.Commit(); err != nil {
			rollback()
			return nil, fmt.Errorf("sqlite commit transaction: %w", err)
		}
	}
	s.bumpEpochLocked(baseCtx)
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

// ReadResourceWithMeta reads a single resource and its version metadata using WITHOUT ROWID primary key lookup.
func (s *Store) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	s.syncIfStale(ctx)
	return s.readResourceWithMetaSynced(tenantID, resType, resID)
}

func (s *Store) readResourceWithMetaSynced(tenantID, resType, resID string) (*store.ResourceRecord, error) {
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	s.mu.RUnlock()
	if !ok {
		return nil, store.ErrNotFound
	}
	rec := &store.ResourceRecord{
		TenantID:      entry.tenantID,
		ResType:       entry.resType,
		ResID:         entry.resID,
		ResVersion:    entry.resVersion,
		LastUpdated:   entry.lastUpdated,
		ResourceProto: append([]byte(nil), entry.resourceProto...),
		IsDeleted:     entry.isDeleted,
	}
	if rec.IsDeleted {
		return rec, store.ErrResourceDeleted
	}
	return rec, nil
}

// ReadResourceVersion reads a specific historical version of a resource (FHIR vread).
func (s *Store) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*store.ResourceRecord, error) {
	s.syncIfStale(ctx)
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
	s.syncIfStale(ctx)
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
	return matched[offset:min(offset+limit, total)], total, nil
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	return s.deleteUnlocked(ctx, tenantID, resType, resID, expectedVersion)
}

func (s *Store) deleteUnlocked(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*store.ResourceRecord, error) {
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
	if expectedVersion > 0 && (existing.isDeleted || existing.resVersion != expectedVersion) {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, existing.resVersion)
	}
	if existing.isDeleted {
		rec := store.ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  existing.resVersion,
			LastUpdated: existing.lastUpdated,
			IsDeleted:   true,
		}
		s.mu.Unlock()
		return &rec, nil
	}

	newVersion := existing.resVersion + 1
	now := time.Now().UTC()
	existing.resVersion = newVersion
	existing.isDeleted = true
	existing.lastUpdated = now
	existing.resourceProto = nil
	existing.indexes = nil

	tombstoneRec := store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  newVersion,
		LastUpdated: now,
		IsDeleted:   true,
	}
	s.resources[key] = existing
	s.history[key] = append(s.history[key], tombstoneRec)
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `UPDATE fhir_resource SET res_version = ?, is_deleted = 1, last_updated = ?, resource_proto = X'' WHERE tenant_id = ? AND res_type = ? AND res_id = ?`,
		newVersion, now.Format(time.RFC3339Nano), tenantID, resType, resID)
	_ = s.execSQLite(ctx, `INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, is_deleted, last_updated, resource_proto) VALUES (?, ?, ?, ?, 1, ?, NULL)`,
		tenantID, resType, resID, newVersion, now.Format(time.RFC3339Nano))
	for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
		_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
			tenantID, resType, resID)
	}
	s.bumpEpochLocked(ctx)

	return &tombstoneRec, nil
}

// Reindex rebuilds spidx_* B-tree index rows for matching active resources in SQLite.
func (s *Store) Reindex(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}

	var updatedEntries []sqliteEntry
	s.mu.Lock()
	for k, entry := range s.resources {
		if entry.tenantID != params.TenantID || entry.isDeleted {
			continue
		}
		if params.ResType != "" && entry.resType != params.ResType {
			continue
		}
		if params.ResID != "" && entry.resID != params.ResID {
			continue
		}
		extractor := params.Extractors[entry.resType]
		if extractor == nil {
			continue
		}
		idx, err := extractor(params.TenantID, entry.resID, entry.resourceProto)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		entry.indexes = cloneSearchIndexes(idx)
		entry.patientID, entry.encounterID = extractCompartmentLinks(entry.resType, entry.resID, idx)
		s.resources[k] = entry
		updatedEntries = append(updatedEntries, entry)
		out.ReindexedResources++
		out.ByResourceType[entry.resType]++
	}
	s.mu.Unlock()

	for _, entry := range updatedEntries {
		for _, tbl := range []string{"spidx_string", "spidx_token", "spidx_date", "spidx_reference", "spidx_quantity", "spidx_uri"} {
			_ = s.execSQLite(ctx, fmt.Sprintf("DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?", tbl),
				entry.tenantID, entry.resType, entry.resID)
		}
		if entry.indexes == nil {
			continue
		}
		for _, st := range entry.indexes.Strings {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_string (tenant_id, res_type, res_id, sp_name, sp_value, sp_value_lower) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, st.SpName, st.SpValue, strings.ToLower(st.SpValue))
		}
		for _, tk := range entry.indexes.Tokens {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_token (tenant_id, res_type, res_id, sp_name, sp_system, sp_value) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, tk.SpName, tk.SpSystem, tk.SpValue)
		}
		for _, dt := range entry.indexes.Dates {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_date (tenant_id, res_type, res_id, sp_name, sp_low, sp_high) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, dt.SpName, dt.SpLow.UTC().Format(time.RFC3339Nano), dt.SpHigh.UTC().Format(time.RFC3339Nano))
		}
		for _, rf := range entry.indexes.References {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_reference (tenant_id, res_type, res_id, sp_name, target_type, target_id) VALUES (?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, rf.SpName, rf.TargetType, rf.TargetID)
		}
		for _, qt := range entry.indexes.Quantities {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_quantity (tenant_id, res_type, res_id, sp_name, sp_system, sp_code, sp_value) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, qt.SpName, qt.SpSystem, qt.SpCode, qt.SpValue)
		}
		for _, u := range entry.indexes.URIs {
			_ = s.execSQLite(ctx, `INSERT INTO spidx_uri (tenant_id, res_type, res_id, sp_name, sp_value) VALUES (?, ?, ?, ?, ?)`,
				entry.tenantID, entry.resType, entry.resID, u.SpName, u.SpValue)
		}
	}
	if len(updatedEntries) > 0 {
		s.bumpEpochLocked(ctx)
	}
	return out, nil
}

// RefreshAnalyticsMTMVs is a no-op on SQLite since Doris asynchronous MTMVs are only maintained on Apache Doris.
func (s *Store) RefreshAnalyticsMTMVs(_ context.Context, _ string, _ []string, _ bool) (*store.RefreshAnalyticsViewsResult, error) {
	return &store.RefreshAnalyticsViewsResult{}, nil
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
