package doris

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

const defaultPostgresClusterStateTable = "flint_doris_cluster_state"

// ClusterStateBackend persists Flint OAuth2 grants, refresh tokens, revocations,
// replay nonces, and cluster state outside Doris when an operational OLTP backend
// (such as flint-pg) is attached, eliminating point DELETE churn on Doris tablets.
type ClusterStateBackend interface {
	PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error)
	GetClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error)
	GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error)
	CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error)
	ConsumeClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error)
	DeleteClusterState(ctx context.Context, namespace, key string) (bool, error)
	ListClusterStates(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error)
}

// PostgresClusterStateOption configures a PostgresClusterStateBackend.
type PostgresClusterStateOption func(*PostgresClusterStateBackend)

// WithClusterStateTableName sets the Postgres table name for cluster state storage.
func WithClusterStateTableName(name string) PostgresClusterStateOption {
	return func(b *PostgresClusterStateBackend) {
		if err := ValidateIdentifier(name); err != nil {
			b.optionErr = err
			return
		}
		b.tableName = name
	}
}

// PostgresClusterStateBackend stores OAuth grants, nonces, and cluster state in PostgreSQL.
type PostgresClusterStateBackend struct {
	db        *sql.DB
	tableName string
	optionErr error
}

// NewPostgresClusterStateBackend constructs a PostgresClusterStateBackend backed by db.
func NewPostgresClusterStateBackend(db *sql.DB, opts ...PostgresClusterStateOption) (*PostgresClusterStateBackend, error) {
	if db == nil {
		return nil, errors.New("postgres cluster state backend requires non-nil *sql.DB")
	}
	b := &PostgresClusterStateBackend{
		db:        db,
		tableName: defaultPostgresClusterStateTable,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	if b.optionErr != nil {
		return nil, b.optionErr
	}
	return b, nil
}

// BuildClusterStateTableDDL returns the Postgres DDL for the cluster state table and secondary index.
func BuildClusterStateTableDDL(tableName string) (string, error) {
	if tableName == "" {
		tableName = defaultPostgresClusterStateTable
	}
	if err := ValidateIdentifier(tableName); err != nil {
		return "", err
	}
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
    namespace     TEXT NOT NULL,
    state_key     TEXT NOT NULL,
    tenant_id     TEXT NOT NULL DEFAULT '',
    secondary_key TEXT NOT NULL DEFAULT '',
    value_bytes   BYTEA NOT NULL,
    version       BIGINT NOT NULL,
    expires_at    TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (namespace, state_key)
);
CREATE INDEX IF NOT EXISTS idx_%s_secondary ON %s (namespace, secondary_key);`, tableName, tableName, tableName), nil
}

// EnsureTable creates the cluster state table and index if they do not exist.
func (b *PostgresClusterStateBackend) EnsureTable(ctx context.Context) error {
	ddl, err := BuildClusterStateTableDDL(b.tableName)
	if err != nil {
		return err
	}
	if _, err := b.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create postgres cluster state table %s: %w", b.tableName, err)
	}
	return nil
}

func pgNullableTime(t *time.Time) sql.NullTime {
	if t == nil || t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}

func scanPGClusterStateMeta(rec *store.ClusterStateRecord, rawVal []byte, rawExpires, rawUpdated any) {
	if rawVal == nil {
		rec.Value = []byte{}
	} else {
		rec.Value = append([]byte(nil), rawVal...)
	}
	if rawExpires != nil {
		if t := parseDorisTime(rawExpires); !t.IsZero() {
			rec.ExpiresAt = &t
		}
	}
	if t := parseDorisTime(rawUpdated); !t.IsZero() {
		rec.UpdatedAt = t
	}
}

// PutClusterState atomically inserts or updates a versioned cluster state entry.
func (b *PostgresClusterStateBackend) PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return rec, nil
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.UpdatedAt = time.Now().UTC()

	query := fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_bytes, version, expires_at, updated_at)
VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
ON CONFLICT (namespace, state_key) DO UPDATE
  SET tenant_id     = EXCLUDED.tenant_id,
      secondary_key = EXCLUDED.secondary_key,
      value_bytes   = EXCLUDED.value_bytes,
      version       = %s.version + 1,
      expires_at    = EXCLUDED.expires_at,
      updated_at    = EXCLUDED.updated_at
RETURNING version, updated_at`, b.tableName, b.tableName)

	var (
		ver        int64
		rawUpdated any
	)
	if err := b.db.QueryRowContext(
		ctx, query,
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, stored.Value, pgNullableTime(stored.ExpiresAt), stored.UpdatedAt,
	).Scan(&ver, &rawUpdated); err != nil {
		return store.ClusterStateRecord{}, fmt.Errorf("put postgres cluster state %s/%s: %w", stored.Namespace, stored.Key, err)
	}
	stored.Version = ver
	if t := parseDorisTime(rawUpdated); !t.IsZero() {
		stored.UpdatedAt = t
	}
	return cloneDorisClusterState(stored), nil
}

// GetClusterState retrieves an unexpired cluster state entry by (namespace, key).
func (b *PostgresClusterStateBackend) GetClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	query := fmt.Sprintf(
		`SELECT tenant_id, secondary_key, value_bytes, version, expires_at, updated_at
FROM %s
WHERE namespace = $1 AND state_key = $2 AND (expires_at IS NULL OR expires_at > NOW())
LIMIT 1`,
		b.tableName,
	)
	var (
		rec                    store.ClusterStateRecord
		valBytes               []byte
		rawExpires, rawUpdated any
	)
	rec.Namespace = namespace
	rec.Key = key
	err := b.db.QueryRowContext(ctx, query, namespace, key).Scan(
		&rec.TenantID, &rec.SecondaryKey, &valBytes, &rec.Version, &rawExpires, &rawUpdated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get postgres cluster state %s/%s: %w", namespace, key, err)
	}
	scanPGClusterStateMeta(&rec, valBytes, rawExpires, rawUpdated)
	return &rec, true, nil
}

// GetClusterStateBySecondary retrieves the latest unexpired cluster state entry by (namespace, secondaryKey).
func (b *PostgresClusterStateBackend) GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || secondaryKey == "" {
		return nil, false, nil
	}
	query := fmt.Sprintf(
		`SELECT state_key, tenant_id, value_bytes, version, expires_at, updated_at
FROM %s
WHERE namespace = $1 AND secondary_key = $2 AND (expires_at IS NULL OR expires_at > NOW())
ORDER BY updated_at DESC, state_key ASC
LIMIT 1`,
		b.tableName,
	)
	var (
		rec                    store.ClusterStateRecord
		valBytes               []byte
		rawExpires, rawUpdated any
	)
	rec.Namespace = namespace
	rec.SecondaryKey = secondaryKey
	err := b.db.QueryRowContext(ctx, query, namespace, secondaryKey).Scan(
		&rec.Key, &rec.TenantID, &valBytes, &rec.Version, &rawExpires, &rawUpdated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get postgres cluster state by secondary %s/%s: %w", namespace, secondaryKey, err)
	}
	scanPGClusterStateMeta(&rec, valBytes, rawExpires, rawUpdated)
	return &rec, true, nil
}

// CompareAndSwapClusterState atomically inserts (expectedVersion == 0) or updates
// (when current version == expectedVersion) an unexpired cluster state entry.
func (b *PostgresClusterStateBackend) CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return store.ClusterStateRecord{}, false, nil
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	now := time.Now().UTC()
	stored.UpdatedAt = now
	stored.Version = expectedVersion + 1

	var (
		ver        int64
		rawUpdated any
		err        error
	)
	if expectedVersion == 0 {
		query := fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_bytes, version, expires_at, updated_at)
VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
ON CONFLICT (namespace, state_key) DO UPDATE
  SET tenant_id     = EXCLUDED.tenant_id,
      secondary_key = EXCLUDED.secondary_key,
      value_bytes   = EXCLUDED.value_bytes,
      version       = 1,
      expires_at    = EXCLUDED.expires_at,
      updated_at    = EXCLUDED.updated_at
  WHERE %s.expires_at IS NOT NULL AND %s.expires_at <= NOW()
RETURNING version, updated_at`, b.tableName, b.tableName, b.tableName)
		err = b.db.QueryRowContext(
			ctx, query,
			stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, stored.Value, pgNullableTime(stored.ExpiresAt), now,
		).Scan(&ver, &rawUpdated)
	} else {
		query := fmt.Sprintf(`UPDATE %s
SET tenant_id     = $3,
    secondary_key = $4,
    value_bytes   = $5,
    version       = $6,
    expires_at    = $7,
    updated_at    = $8
WHERE namespace = $1 AND state_key = $2 AND version = $9 AND (expires_at IS NULL OR expires_at > NOW())
RETURNING version, updated_at`, b.tableName)
		err = b.db.QueryRowContext(
			ctx, query,
			stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, stored.Value, stored.Version, pgNullableTime(stored.ExpiresAt), now, expectedVersion,
		).Scan(&ver, &rawUpdated)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return store.ClusterStateRecord{}, false, nil
	}
	if err != nil {
		return store.ClusterStateRecord{}, false, fmt.Errorf("cas postgres cluster state %s/%s: %w", stored.Namespace, stored.Key, err)
	}
	stored.Version = ver
	if t := parseDorisTime(rawUpdated); !t.IsZero() {
		stored.UpdatedAt = t
	}
	return cloneDorisClusterState(stored), true, nil
}

// ConsumeClusterState atomically deletes and returns an unexpired cluster state entry.
func (b *PostgresClusterStateBackend) ConsumeClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	query := fmt.Sprintf(
		`DELETE FROM %s
WHERE namespace = $1 AND state_key = $2
RETURNING tenant_id, secondary_key, value_bytes, version, expires_at, updated_at`,
		b.tableName,
	)
	var (
		rec                    store.ClusterStateRecord
		valBytes               []byte
		rawExpires, rawUpdated any
	)
	rec.Namespace = namespace
	rec.Key = key
	err := b.db.QueryRowContext(ctx, query, namespace, key).Scan(
		&rec.TenantID, &rec.SecondaryKey, &valBytes, &rec.Version, &rawExpires, &rawUpdated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("consume postgres cluster state %s/%s: %w", namespace, key, err)
	}
	scanPGClusterStateMeta(&rec, valBytes, rawExpires, rawUpdated)
	if isDorisClusterStateExpired(rec, time.Now().UTC()) {
		return nil, false, nil
	}
	return &rec, true, nil
}

// DeleteClusterState deletes a cluster state entry by (namespace, key).
func (b *PostgresClusterStateBackend) DeleteClusterState(ctx context.Context, namespace, key string) (bool, error) {
	if namespace == "" || key == "" {
		return false, nil
	}
	query := fmt.Sprintf(`DELETE FROM %s WHERE namespace = $1 AND state_key = $2`, b.tableName)
	res, err := b.db.ExecContext(ctx, query, namespace, key)
	if err != nil {
		return false, fmt.Errorf("delete postgres cluster state %s/%s: %w", namespace, key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("rows affected delete postgres cluster state %s/%s: %w", namespace, key, err)
	}
	return n > 0, nil
}

// ListClusterStates lists unexpired cluster state entries in namespace (optionally filtered by tenantID).
func (b *PostgresClusterStateBackend) ListClusterStates(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	if namespace == "" {
		return nil, nil
	}
	conds := []string{"namespace = $1", "(expires_at IS NULL OR expires_at > NOW())"}
	args := []any{namespace}
	if tenantID != "" {
		conds = append(conds, "tenant_id = $2")
		args = append(args, tenantID)
	}
	query := fmt.Sprintf(
		`SELECT state_key, tenant_id, secondary_key, value_bytes, version, expires_at, updated_at
FROM %s
WHERE %s
ORDER BY state_key ASC`,
		b.tableName, strings.Join(conds, " AND "),
	)
	rows, err := b.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list postgres cluster states %s: %w", namespace, err)
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	for rows.Next() {
		var (
			rec                    store.ClusterStateRecord
			valBytes               []byte
			rawExpires, rawUpdated any
		)
		rec.Namespace = namespace
		if err := rows.Scan(&rec.Key, &rec.TenantID, &rec.SecondaryKey, &valBytes, &rec.Version, &rawExpires, &rawUpdated); err != nil {
			return nil, fmt.Errorf("scan postgres cluster state %s: %w", namespace, err)
		}
		scanPGClusterStateMeta(&rec, valBytes, rawExpires, rawUpdated)
		if isDorisClusterStateExpired(rec, now) {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
