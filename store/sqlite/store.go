package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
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
