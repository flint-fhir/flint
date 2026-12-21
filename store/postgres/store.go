// Package postgres implements the Flint FHIR resource store using PostgreSQL.
//
// It stores FHIR resources as proto-encoded blobs with HAPI-style search index
// tables (spidx_*) for efficient FHIR search operations. Resources are written
// in a single transaction: upsert blob + delete old indexes + bulk insert new indexes.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/store"
	"github.com/lib/pq"
)

// Store provides FHIR resource storage operations on Postgres.
type Store struct {
	db                 *sql.DB
	isolationMode      TenantIsolationMode
	autoProvision      bool
	roleSwitch         bool
	provisionedSchemas sync.Map
}

// New creates a new Postgres FHIR resource store with schema-per-tenant ("tenant_<slug>") isolation by default.
func New(db *sql.DB, opts ...Option) *Store {
	s := &Store{
		db:            db,
		isolationMode: TenantIsolationSchema,
		autoProvision: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Ping verifies connectivity to the underlying PostgreSQL database.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.PingContext(ctx)
}

// DBStats returns PostgreSQL connection pool statistics for Prometheus scraping.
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

// WriteResource writes a single resource in a single transaction:
// 1. Upsert the resource blob (and append to fhir_resource_history)
// 2. Delete old search indexes for this resource
// 3. Bulk insert new search indexes
//
// This is idempotent: re-processing the same resource produces the same state.
func (s *Store) WriteResource(ctx context.Context, input ResourceInput) error {
	_, err := s.WriteResourceWithMeta(ctx, input)
	return err
}

// WriteResourceWithMeta writes a single resource in a transaction, enforcing
// ExpectedVersion if > 0, recording a snapshot in fhir_resource_history, and
// returning the resulting version metadata.
func (s *Store) WriteResourceWithMeta(ctx context.Context, input ResourceInput) (*ResourceRecord, error) {
	var rec *ResourceRecord
	err := s.withTenantTx(ctx, input.TenantID, func(tx *sql.Tx) error {
		var txErr error
		rec, txErr = writeResourceInTx(ctx, tx, input)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// ConditionalCreateResource evaluates an If-None-Exist search query and creates the resource
// inside a single transaction guarded by a transaction-scoped advisory lock, preventing TOCTOU
// duplicate creation races. Returns (record, created, error).
func (s *Store) ConditionalCreateResource(ctx context.Context, input ResourceInput, condParams SearchParams) (*ResourceRecord, bool, error) {
	var rec *ResourceRecord
	var created bool
	err := s.withTenantTx(ctx, input.TenantID, func(tx *sql.Tx) error {
		var txErr error
		rec, created, txErr = s.conditionalCreateInTx(ctx, tx, input, condParams)
		return txErr
	})
	if err != nil {
		return nil, false, err
	}
	return rec, created, nil
}

func (s *Store) conditionalCreateInTx(ctx context.Context, tx *sql.Tx, input ResourceInput, condParams SearchParams) (*ResourceRecord, bool, error) {
	lockKey := input.TenantID + ":" + input.ResType
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
		return nil, false, fmt.Errorf("acquire conditional create lock: %w", err)
	}

	sr, err := s.searchWithExecutor(ctx, tx, condParams)
	if err != nil {
		return nil, false, err
	}
	if sr.Total > 1 {
		return nil, false, fmt.Errorf("%w: If-None-Exist matched %d existing %s resources", ErrPreconditionFailed, sr.Total, input.ResType)
	}
	if sr.Total == 1 && len(sr.Matches) == 1 {
		existingID := sr.Matches[0].ResID
		existingRec, err := s.readResourceWithMetaInTx(ctx, tx, input.TenantID, input.ResType, existingID)
		if err != nil {
			return nil, false, err
		}
		return existingRec, false, nil
	}

	rec, err := writeResourceInTx(ctx, tx, input)
	if err != nil {
		return nil, false, err
	}
	return rec, true, nil
}

// ConditionalUpdateResource evaluates a conditional search query inside a transaction guarded by
// a transaction-scoped advisory lock:
//   - >1 matches: returns ErrPreconditionFailed (412 Precondition Failed)
//   - 1 match: invokes buildInput(matchedID, true) and updates the matched resource
//   - 0 matches: invokes buildInput("", false) and creates a new resource
func (s *Store) ConditionalUpdateResource(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	buildInput func(matchedID string, isExisting bool) (ResourceInput, error),
) (*ResourceRecord, error) {
	var rec *ResourceRecord
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		lockKey := tenantID + ":" + resType
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
			return fmt.Errorf("acquire conditional update lock: %w", err)
		}

		condParams.Count = 2
		condParams.Offset = 0
		sr, err := s.searchWithExecutor(ctx, tx, condParams)
		if err != nil {
			return err
		}
		if sr.Total > 1 {
			return fmt.Errorf("%w: conditional update matched %d existing %s resources", ErrPreconditionFailed, sr.Total, resType)
		}

		matchedID := ""
		isExisting := false
		if sr.Total == 1 && len(sr.Matches) == 1 {
			matchedID = sr.Matches[0].ResID
			isExisting = true
		}

		input, err := buildInput(matchedID, isExisting)
		if err != nil {
			return err
		}

		var txErr error
		rec, txErr = writeResourceInTx(ctx, tx, input)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// ConditionalDeleteResource evaluates a conditional search query inside a transaction guarded by
// a transaction-scoped advisory lock:
//   - >1 matches: returns ErrPreconditionFailed (412 Precondition Failed)
//   - 1 match: soft-deletes the matched resource (after optional verifyMatch callback)
//   - 0 matches: returns (nil, nil) for idempotent 204 No Content
func (s *Store) ConditionalDeleteResource(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	verifyMatch func(matchedID string) error,
) (*ResourceRecord, error) {
	recs, err := s.ConditionalDeleteResources(ctx, tenantID, resType, condParams, 1, verifyMatch)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	return &recs[0], nil
}

// ConditionalDeleteResources evaluates a conditional search query inside a transaction guarded by
// a transaction-scoped advisory lock:
//   - When maxCount <= 1: enforces single-match semantics (>1 matches returns ErrPreconditionFailed).
//   - When maxCount > 1: soft-deletes up to maxCount matching resources atomically in the transaction.
func (s *Store) ConditionalDeleteResources(
	ctx context.Context,
	tenantID, resType string,
	condParams SearchParams,
	maxCount int,
	verifyMatch func(matchedID string) error,
) ([]ResourceRecord, error) {
	var deleted []ResourceRecord
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		lockKey := tenantID + ":" + resType
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
			return fmt.Errorf("acquire conditional delete lock: %w", err)
		}

		if maxCount <= 1 {
			condParams.Count = 2
		} else {
			condParams.Count = maxCount
		}
		condParams.Offset = 0
		sr, err := s.searchWithExecutor(ctx, tx, condParams)
		if err != nil {
			return err
		}
		if maxCount <= 1 && sr.Total > 1 {
			return fmt.Errorf("%w: conditional delete matched %d existing %s resources", ErrPreconditionFailed, sr.Total, resType)
		}
		if sr.Total == 0 || len(sr.Matches) == 0 {
			if condParams.ExpectedVersion > 0 {
				return fmt.Errorf("%w: conditional delete matched 0 resources (expected version %d)", ErrVersionConflict, condParams.ExpectedVersion)
			}
			return nil
		}

		for _, m := range sr.Matches {
			if verifyMatch != nil {
				if err := verifyMatch(m.ResID); err != nil {
					return err
				}
			}
			rec, txErr := s.deleteResourceInTx(ctx, tx, tenantID, resType, m.ResID, condParams.ExpectedVersion)
			if txErr != nil {
				return txErr
			}
			if rec != nil {
				deleted = append(deleted, *rec)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deleted, nil
}

// ExecuteTransactionBundle executes a sequence of Bundle operations (POST, PUT, DELETE,
// including If-Match, If-None-Exist, and conditional PUT/DELETE) atomically within a single SQL transaction.
// If any entry fails, all prior writes and deletes in the Bundle are rolled back.
func (s *Store) ExecuteTransactionBundle(ctx context.Context, ops []BundleOperation) ([]BundleOpResult, error) {
	if len(ops) == 0 {
		return []BundleOpResult{}, nil
	}
	tenantID := ops[0].Input.TenantID
	for _, op := range ops {
		if op.Input.TenantID != tenantID {
			return nil, ErrCrossTenantBatch
		}
	}

	var results []BundleOpResult
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		lockKeys := make([]string, 0, len(ops)*2)
		for _, op := range ops {
			if op.ConditionalParams != nil || op.IfNoneExist != nil {
				lockKeys = append(lockKeys, op.Input.TenantID+":"+op.Input.ResType)
			}
			if op.Input.ResID != "" {
				lockKeys = append(lockKeys, op.Input.TenantID+":"+op.Input.ResType+":"+op.Input.ResID)
			}
		}
		if err := acquireSortedResourceLocks(ctx, tx, lockKeys); err != nil {
			return err
		}

		results = make([]BundleOpResult, 0, len(ops))
		for i, op := range ops {
			if op.OpType == BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
				targetID := op.Input.ResID
				if op.ConditionalParams != nil {
					lockKey := op.Input.TenantID + ":" + op.Input.ResType
					if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
						return fmt.Errorf("entry[%d] acquire conditional delete lock: %w", i, err)
					}
					condParams := *op.ConditionalParams
					condParams.Count = 2
					condParams.Offset = 0
					sr, err := s.searchWithExecutor(ctx, tx, condParams)
					if err != nil {
						return fmt.Errorf("entry[%d] conditional delete search %s: %w", i, op.Input.ResType, err)
					}
					if sr.Total > 1 {
						return fmt.Errorf("entry[%d] conditional delete %s: %w: matched %d existing resources", i, op.Input.ResType, ErrPreconditionFailed, sr.Total)
					}
					if sr.Total == 0 || len(sr.Matches) == 0 {
						if op.Input.ExpectedVersion > 0 {
							return fmt.Errorf("entry[%d] conditional delete %s: %w: resource does not exist (expected version %d)", i, op.Input.ResType, ErrVersionConflict, op.Input.ExpectedVersion)
						}
						results = append(results, BundleOpResult{
							Status:  "204 No Content",
							ResType: op.Input.ResType,
						})
						continue
					}
					targetID = sr.Matches[0].ResID
					if op.VerifyDeleteMatch != nil {
						if err := op.VerifyDeleteMatch(targetID); err != nil {
							return fmt.Errorf("entry[%d] conditional delete %s/%s: %w", i, op.Input.ResType, targetID, err)
						}
					}
				}
				rec, err := s.deleteResourceInTx(ctx, tx, op.Input.TenantID, op.Input.ResType, targetID, op.Input.ExpectedVersion)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return fmt.Errorf("entry[%d] delete %s/%s: %w", i, op.Input.ResType, targetID, err)
				}
				ver := 0
				var lastUpd time.Time
				if rec != nil {
					ver = rec.ResVersion
					lastUpd = rec.LastUpdated
				}
				results = append(results, BundleOpResult{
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
				rec, created, err := s.conditionalCreateInTx(ctx, tx, op.Input, *op.IfNoneExist)
				if err != nil {
					return fmt.Errorf("entry[%d] conditional create %s: %w", i, op.Input.ResType, err)
				}
				status := "200 OK"
				if created {
					status = "201 Created"
				}
				results = append(results, BundleOpResult{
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
				lockKey := op.Input.TenantID + ":" + op.Input.ResType
				if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
					return fmt.Errorf("entry[%d] acquire conditional update lock: %w", i, err)
				}
				condParams := *op.ConditionalParams
				condParams.Count = 2
				condParams.Offset = 0
				sr, err := s.searchWithExecutor(ctx, tx, condParams)
				if err != nil {
					return fmt.Errorf("entry[%d] conditional update search %s: %w", i, op.Input.ResType, err)
				}
				if sr.Total > 1 {
					return fmt.Errorf("entry[%d] conditional update %s: %w: matched %d existing resources", i, op.Input.ResType, ErrPreconditionFailed, sr.Total)
				}
				matchedID := ""
				isExisting := false
				if sr.Total == 1 && len(sr.Matches) == 1 {
					matchedID = sr.Matches[0].ResID
					isExisting = true
				}
				built, err := op.BuildWriteInput(matchedID, isExisting)
				if err != nil {
					return fmt.Errorf("entry[%d] conditional update %s: %w", i, op.Input.ResType, err)
				}
				writeInput = built
			}

			rec, err := writeResourceInTx(ctx, tx, writeInput)
			if err != nil {
				return fmt.Errorf("entry[%d] resource %s/%s: %w", i, writeInput.ResType, writeInput.ResID, err)
			}
			status := "200 OK"
			if strings.EqualFold(op.Method, "POST") || rec.Created {
				status = "201 Created"
			}
			results = append(results, BundleOpResult{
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
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// WriteBatch writes multiple resources in a single transaction.
// This is the hot path for FHIR Bundle ingestion (R8: batch per Bundle).
func (s *Store) WriteBatch(ctx context.Context, inputs []ResourceInput) error {
	if len(inputs) == 0 {
		return nil
	}
	tenantID := inputs[0].TenantID
	for _, input := range inputs {
		if input.TenantID != tenantID {
			return ErrCrossTenantBatch
		}
	}
	return s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		lockKeys := make([]string, 0, len(inputs))
		for _, input := range inputs {
			if input.ResID != "" {
				lockKeys = append(lockKeys, input.TenantID+":"+input.ResType+":"+input.ResID)
			}
		}
		if err := acquireSortedResourceLocks(ctx, tx, lockKeys); err != nil {
			return err
		}
		for _, input := range inputs {
			if _, err := writeResourceInTx(ctx, tx, input); err != nil {
				return fmt.Errorf("resource %s/%s: %w", input.ResType, input.ResID, err)
			}
		}
		return nil
	})
}

func acquireSortedResourceLocks(ctx context.Context, tx *sql.Tx, keys []string) error {
	if len(keys) <= 1 {
		return nil
	}
	sorted := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if k == "" {
			continue
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			sorted = append(sorted, k)
		}
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", k); err != nil {
			return fmt.Errorf("acquire ordered resource lock: %w", err)
		}
	}
	return nil
}

func writeResourceInTx(ctx context.Context, tx *sql.Tx, input ResourceInput) (*ResourceRecord, error) {
	if input.ResID != "" {
		resLockKey := input.TenantID + ":" + input.ResType + ":" + input.ResID
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", resLockKey); err != nil {
			return nil, fmt.Errorf("acquire resource lock: %w", err)
		}
	}
	var curVersion int
	var curDeleted bool
	err := tx.QueryRowContext(ctx, `
		SELECT res_version, is_deleted FROM fhir_resource
		WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3
		FOR UPDATE
	`, input.TenantID, input.ResType, input.ResID).Scan(&curVersion, &curDeleted)

	created := false
	if errors.Is(err, sql.ErrNoRows) {
		created = true
		if input.ExpectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", ErrVersionConflict, input.ExpectedVersion)
		}
	} else if err != nil {
		return nil, fmt.Errorf("check current version: %w", err)
	} else {
		if curDeleted {
			created = true
		} else if input.CreateOnly {
			return nil, fmt.Errorf("%w: %s/%s already exists", ErrResourceAlreadyExists, input.ResType, input.ResID)
		}
		if input.ExpectedVersion > 0 && (curDeleted || curVersion != input.ExpectedVersion) {
			return nil, fmt.Errorf("%w: expected version %d, current version %d", ErrVersionConflict, input.ExpectedVersion, curVersion)
		}
	}

	// 1. Upsert resource blob
	var newVersion int
	var lastUpdated time.Time
	err = tx.QueryRowContext(ctx, `
		INSERT INTO fhir_resource (tenant_id, res_type, res_id, resource_proto, idempotency_key, last_updated)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (tenant_id, res_type, res_id) DO UPDATE SET
			resource_proto  = EXCLUDED.resource_proto,
			res_version     = fhir_resource.res_version + 1,
			last_updated    = NOW(),
			idempotency_key = EXCLUDED.idempotency_key,
			is_deleted      = FALSE
		RETURNING res_version, last_updated
	`, input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.IdempotencyKey).Scan(&newVersion, &lastUpdated)
	if err != nil {
		return nil, fmt.Errorf("upsert resource: %w", err)
	}

	// 2. Append to version history table
	_, err = tx.ExecContext(ctx, `
		INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, last_updated, resource_proto, is_deleted)
		VALUES ($1, $2, $3, $4, $5, $6, FALSE)
		ON CONFLICT (tenant_id, res_type, res_id, res_version) DO UPDATE SET
			last_updated   = EXCLUDED.last_updated,
			resource_proto = EXCLUDED.resource_proto,
			is_deleted     = FALSE
	`, input.TenantID, input.ResType, input.ResID, newVersion, lastUpdated, input.ResourceProto)
	if err != nil {
		return nil, fmt.Errorf("insert history: %w", err)
	}

	// 3. Delete old search indexes
	if err := deleteSearchIndexes(ctx, tx, input.TenantID, input.ResType, input.ResID); err != nil {
		return nil, fmt.Errorf("delete indexes: %w", err)
	}

	// 4. Bulk insert new search indexes
	if input.SearchIndexes != nil {
		if err := insertSearchIndexes(ctx, tx, input.SearchIndexes); err != nil {
			return nil, fmt.Errorf("insert indexes: %w", err)
		}
	}

	return &ResourceRecord{
		TenantID:      input.TenantID,
		ResType:       input.ResType,
		ResID:         input.ResID,
		ResVersion:    newVersion,
		LastUpdated:   lastUpdated,
		ResourceProto: input.ResourceProto,
		IsDeleted:     false,
		Created:       created,
	}, nil
}

// ReadResource reads a single resource by (tenant_id, res_type, res_id).
// Returns the proto-encoded resource bytes, or ErrNotFound if not found or deleted.
func (s *Store) ReadResource(ctx context.Context, tenantID, resType, resID string) ([]byte, error) {
	var proto []byte
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT resource_proto FROM fhir_resource
			WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3 AND is_deleted = FALSE
		`, tenantID, resType, resID).Scan(&proto)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return proto, nil
}

// ReadResourceWithMeta reads a single resource and its version metadata.
// Returns ErrNotFound if the resource never existed, or ErrResourceDeleted
// (alongside the tombstone ResourceRecord) if the resource was soft-deleted.
func (s *Store) ReadResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*ResourceRecord, error) {
	var rec *ResourceRecord
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		var txErr error
		rec, txErr = s.readResourceWithMetaWithExec(ctx, tx, tenantID, resType, resID)
		return txErr
	})
	if err != nil {
		return rec, err
	}
	return rec, nil
}

func (s *Store) readResourceWithMetaInTx(ctx context.Context, tx *sql.Tx, tenantID, resType, resID string) (*ResourceRecord, error) {
	return s.readResourceWithMetaWithExec(ctx, tx, tenantID, resType, resID)
}

func (s *Store) readResourceWithMetaWithExec(ctx context.Context, exec queryExecer, tenantID, resType, resID string) (*ResourceRecord, error) {
	rec := &ResourceRecord{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
	}
	err := exec.QueryRowContext(ctx, `
		SELECT resource_proto, res_version, last_updated, is_deleted
		FROM fhir_resource
		WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3
	`, tenantID, resType, resID).Scan(&rec.ResourceProto, &rec.ResVersion, &rec.LastUpdated, &rec.IsDeleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if rec.IsDeleted {
		return rec, ErrResourceDeleted
	}
	return rec, nil
}

// ReadResourceVersion reads a specific historical version of a resource (FHIR vread).
// Returns ErrNotFound if the version does not exist, or ErrResourceDeleted if
// that version is a deletion tombstone.
func (s *Store) ReadResourceVersion(ctx context.Context, tenantID, resType, resID string, version int) (*ResourceRecord, error) {
	rec := &ResourceRecord{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
	}
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		txErr := tx.QueryRowContext(ctx, `
			SELECT resource_proto, res_version, last_updated, is_deleted
			FROM fhir_resource_history
			WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3 AND res_version = $4
		`, tenantID, resType, resID, version).Scan(&rec.ResourceProto, &rec.ResVersion, &rec.LastUpdated, &rec.IsDeleted)
		if errors.Is(txErr, sql.ErrNoRows) {
			// Fallback to fhir_resource if row was seeded directly without history table entry.
			txErr = tx.QueryRowContext(ctx, `
				SELECT resource_proto, res_version, last_updated, is_deleted
				FROM fhir_resource
				WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3 AND res_version = $4
			`, tenantID, resType, resID, version).Scan(&rec.ResourceProto, &rec.ResVersion, &rec.LastUpdated, &rec.IsDeleted)
		}
		return txErr
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if rec.IsDeleted {
		return rec, ErrResourceDeleted
	}
	return rec, nil
}

// ListResourceHistory returns the version history of a resource ordered by version descending.
func (s *Store) ListResourceHistory(ctx context.Context, tenantID, resType, resID string, limit, offset int) ([]ResourceRecord, int, error) {
	return s.ListHistory(ctx, tenantID, resType, resID, nil, limit, offset)
}

// ListHistory returns version history records at the instance (resType != "" && resID != ""),
// type (resType != "" && resID == ""), or system (resType == "" && resID == "") level,
// with an optional _since filter on last_updated.
func (s *Store) ListHistory(ctx context.Context, tenantID, resType, resID string, since *time.Time, limit, offset int) ([]ResourceRecord, int, error) {
	return s.ListHistoryWithParams(ctx, HistoryParams{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
		Since:    since,
		Limit:    limit,
		Offset:   offset,
	})
}

// ListHistoryWithParams returns version history records at the instance, type, or system level,
// supporting _since, _at (point-in-time/period version currency and timestamp comparators), and _list cohort filtering.
func (s *Store) ListHistoryWithParams(ctx context.Context, params HistoryParams) ([]ResourceRecord, int, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > MaxSearchCount {
		limit = MaxSearchCount
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}

	var whereBuf strings.Builder
	whereBuf.WriteString("WHERE h.tenant_id = $1")
	args := []any{params.TenantID}
	if params.ResType != "" {
		args = append(args, params.ResType)
		fmt.Fprintf(&whereBuf, " AND h.res_type = $%d", len(args))
	}
	if params.ResID != "" {
		args = append(args, params.ResID)
		fmt.Fprintf(&whereBuf, " AND h.res_id = $%d", len(args))
	}
	if params.Since != nil && !params.Since.IsZero() {
		args = append(args, *params.Since)
		fmt.Fprintf(&whereBuf, " AND h.last_updated >= $%d", len(args))
	}
	for _, atOp := range params.At {
		if atOp.Prefix == "" || atOp.Prefix == "eq" {
			low := atOp.Value
			high := atOp.High
			if high.After(low) {
				lowIdx := len(args) + 1
				highIdx := len(args) + 2
				args = append(args, low, high)
				fmt.Fprintf(&whereBuf,
					" AND h.last_updated < $%d AND NOT EXISTS (SELECT 1 FROM fhir_resource_history h2 WHERE h2.tenant_id = h.tenant_id AND h2.res_type = h.res_type AND h2.res_id = h.res_id AND h2.res_version > h.res_version AND h2.last_updated <= $%d)",
					highIdx, lowIdx,
				)
			} else {
				tIdx := len(args) + 1
				args = append(args, low)
				fmt.Fprintf(&whereBuf,
					" AND h.last_updated <= $%d AND NOT EXISTS (SELECT 1 FROM fhir_resource_history h2 WHERE h2.tenant_id = h.tenant_id AND h2.res_type = h.res_type AND h2.res_id = h.res_id AND h2.res_version > h.res_version AND h2.last_updated <= $%d)",
					tIdx, tIdx,
				)
			}
		} else {
			cond, atArgs := buildTimestampColumnCondition("h.last_updated", atOp, len(args))
			whereBuf.WriteString(" AND ")
			whereBuf.WriteString(cond)
			args = append(args, atArgs...)
		}
	}
	for _, rawListVal := range params.List {
		var listIDs []string
		for part := range strings.SplitSeq(rawListVal, ",") {
			lid := strings.TrimSpace(part)
			if lid == "" {
				continue
			}
			if slashIdx := strings.LastIndex(lid, "/"); slashIdx != -1 {
				lid = lid[slashIdx+1:]
			}
			listIDs = append(listIDs, lid)
		}
		if len(listIDs) == 0 {
			continue
		}
		listIdx := len(args) + 1
		args = append(args, pq.Array(listIDs))
		fmt.Fprintf(&whereBuf,
			" AND EXISTS (SELECT 1 FROM spidx_reference lrf JOIN fhir_resource lr ON lr.tenant_id = lrf.tenant_id AND lr.res_type = lrf.res_type AND lr.res_id = lrf.res_id AND lr.is_deleted = FALSE WHERE lrf.tenant_id = h.tenant_id AND lrf.res_type IN ('List', 'Group') AND lrf.res_id = ANY($%d) AND lrf.sp_name IN ('item', 'member', 'entity') AND lrf.target_id = h.res_id AND (lrf.target_type = h.res_type OR lrf.target_type = ''))",
			listIdx,
		)
	}
	where := whereBuf.String()

	var total int
	var records []ResourceRecord
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		countSQL := "SELECT COUNT(*) FROM fhir_resource_history h " + where
		if err := tx.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
			return fmt.Errorf("count resource history: %w", err)
		}

		orderBy := "ORDER BY h.last_updated DESC, h.res_version DESC"
		if params.ResType != "" && params.ResID != "" {
			orderBy = "ORDER BY h.res_version DESC"
		}
		dataArgs := append(append([]any{}, args...), limit, offset)
		dataSQL := fmt.Sprintf(
			"SELECT h.res_type, h.res_id, h.resource_proto, h.res_version, h.last_updated, h.is_deleted FROM fhir_resource_history h %s %s LIMIT $%d OFFSET $%d",
			where, orderBy, len(args)+1, len(args)+2,
		)

		rows, err := tx.QueryContext(ctx, dataSQL, dataArgs...)
		if err != nil {
			return fmt.Errorf("query resource history: %w", err)
		}
		defer func() { _ = rows.Close() }()

		for rows.Next() {
			rec := ResourceRecord{
				TenantID: params.TenantID,
			}
			if err := rows.Scan(&rec.ResType, &rec.ResID, &rec.ResourceProto, &rec.ResVersion, &rec.LastUpdated, &rec.IsDeleted); err != nil {
				return fmt.Errorf("scan resource history: %w", err)
			}
			records = append(records, rec)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, err
	}
	return records, total, nil
}

// DeleteResource marks a resource as deleted (soft delete) and removes its search indexes.
func (s *Store) DeleteResource(ctx context.Context, tenantID, resType, resID string) error {
	_, err := s.DeleteResourceWithMeta(ctx, tenantID, resType, resID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// DeleteResourceWithMeta marks a resource as deleted, increments its version,
// records a deletion tombstone in fhir_resource_history, and clears search indexes.
// Returns ErrNotFound if the resource does not exist.
func (s *Store) DeleteResourceWithMeta(ctx context.Context, tenantID, resType, resID string) (*ResourceRecord, error) {
	return s.DeleteResourceWithExpectedVersion(ctx, tenantID, resType, resID, 0)
}

// DeleteResourceWithExpectedVersion marks a resource as deleted while optionally enforcing
// optimistic concurrency control (when expectedVersion > 0, returns ErrVersionConflict on mismatch or if absent/deleted).
func (s *Store) DeleteResourceWithExpectedVersion(ctx context.Context, tenantID, resType, resID string, expectedVersion int) (*ResourceRecord, error) {
	var rec *ResourceRecord
	err := s.withTenantTx(ctx, tenantID, func(tx *sql.Tx) error {
		var txErr error
		rec, txErr = s.deleteResourceInTx(ctx, tx, tenantID, resType, resID, expectedVersion)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *Store) deleteResourceInTx(ctx context.Context, tx *sql.Tx, tenantID, resType, resID string, expectedVersion int) (*ResourceRecord, error) {
	if resID != "" {
		resLockKey := tenantID + ":" + resType + ":" + resID
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", resLockKey); err != nil {
			return nil, fmt.Errorf("acquire resource lock: %w", err)
		}
	}
	var curVersion int
	var curUpdated time.Time
	var curDeleted bool
	err := tx.QueryRowContext(ctx, `
		SELECT res_version, last_updated, is_deleted
		FROM fhir_resource
		WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3
		FOR UPDATE
	`, tenantID, resType, resID).Scan(&curVersion, &curUpdated, &curDeleted)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if expectedVersion > 0 {
				return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", ErrVersionConflict, expectedVersion)
			}
			return nil, ErrNotFound
		}
		return nil, err
	}

	if expectedVersion > 0 && (curDeleted || curVersion != expectedVersion) {
		return nil, fmt.Errorf("%w: expected version %d, current version %d", ErrVersionConflict, expectedVersion, curVersion)
	}

	if curDeleted {
		return &ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  curVersion,
			LastUpdated: curUpdated,
			IsDeleted:   true,
		}, nil
	}

	var newVersion int
	var lastUpdated time.Time
	err = tx.QueryRowContext(ctx, `
		UPDATE fhir_resource
		SET is_deleted = TRUE, res_version = res_version + 1, last_updated = NOW()
		WHERE tenant_id = $1 AND res_type = $2 AND res_id = $3
		RETURNING res_version, last_updated
	`, tenantID, resType, resID).Scan(&newVersion, &lastUpdated)
	if err != nil {
		return nil, fmt.Errorf("soft delete: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO fhir_resource_history (tenant_id, res_type, res_id, res_version, last_updated, resource_proto, is_deleted)
		VALUES ($1, $2, $3, $4, $5, NULL, TRUE)
		ON CONFLICT (tenant_id, res_type, res_id, res_version) DO UPDATE SET
			last_updated   = EXCLUDED.last_updated,
			resource_proto = NULL,
			is_deleted     = TRUE
	`, tenantID, resType, resID, newVersion, lastUpdated)
	if err != nil {
		return nil, fmt.Errorf("insert delete history: %w", err)
	}

	if err := deleteSearchIndexes(ctx, tx, tenantID, resType, resID); err != nil {
		return nil, fmt.Errorf("delete indexes: %w", err)
	}

	return &ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  newVersion,
		LastUpdated: lastUpdated,
		IsDeleted:   true,
	}, nil
}

// Reindex rebuilds spidx_* search index rows for all matching active resources in PostgreSQL.
func (s *Store) Reindex(ctx context.Context, params ReindexParams) (*ReindexResult, error) {
	out := &ReindexResult{
		ByResourceType: make(map[string]int),
	}
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		if params.ResType != "" && params.ResID != "" {
			if _, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, params.ResType, params.ResID); err != nil {
				return err
			}
		}

		where := "WHERE tenant_id = $1 AND is_deleted = FALSE"
		args := []any{params.TenantID}
		if params.ResType != "" {
			args = append(args, params.ResType)
			where += fmt.Sprintf(" AND res_type = $%d", len(args))
		}
		if params.ResID != "" {
			args = append(args, params.ResID)
			where += fmt.Sprintf(" AND res_id = $%d", len(args))
		}

		type item struct {
			resType string
			resID   string
			proto   []byte
		}
		var items []item
		if err := func() error {
			rows, err := tx.QueryContext(ctx, "SELECT res_type, res_id, resource_proto FROM fhir_resource "+where+" ORDER BY res_type, res_id", args...)
			if err != nil {
				return fmt.Errorf("query resources for reindex: %w", err)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var it item
				if err := rows.Scan(&it.resType, &it.resID, &it.proto); err != nil {
					return fmt.Errorf("scan resource for reindex: %w", err)
				}
				items = append(items, it)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}

		for _, it := range items {
			extractor := params.Extractors[it.resType]
			if extractor == nil {
				continue
			}
			idx, err := extractor(params.TenantID, it.resID, it.proto)
			if err != nil {
				return fmt.Errorf("extract indexes for %s/%s: %w", it.resType, it.resID, err)
			}
			if err := deleteSearchIndexes(ctx, tx, params.TenantID, it.resType, it.resID); err != nil {
				return err
			}
			if idx != nil {
				if err := insertSearchIndexes(ctx, tx, idx); err != nil {
					return err
				}
			}
			out.ReindexedResources++
			out.ByResourceType[it.resType]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// deleteSearchIndexes removes all search index rows for a resource (and any inline #id contained resources).
func deleteSearchIndexes(ctx context.Context, tx *sql.Tx, tenantID, resType, resID string) error {
	tables := []string{
		"spidx_string",
		"spidx_token",
		"spidx_date",
		"spidx_reference",
		"spidx_quantity",
		"spidx_uri",
	}

	prefixPattern := resType + "/" + resID + "#%"
	for _, table := range tables {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(
			"DELETE FROM %s WHERE tenant_id = $1 AND ((res_type = $2 AND res_id = $3) OR res_id LIKE $4)", table,
		), tenantID, resType, resID, prefixPattern)
		if err != nil {
			return fmt.Errorf("delete from %s: %w", table, err)
		}
	}
	return nil
}

// maxBulkInsertRows bounds the number of index rows per INSERT statement
// so parameter counts stay well under PostgreSQL's 65,535 parameter limit.
const maxBulkInsertRows = 2000

// insertSearchIndexes bulk inserts all search index rows for a resource.
func insertSearchIndexes(ctx context.Context, tx *sql.Tx, idx *SearchIndexes) error {
	if len(idx.Strings) > 0 {
		if err := bulkInsertStrings(ctx, tx, idx.Strings); err != nil {
			return err
		}
	}
	if len(idx.Tokens) > 0 {
		if err := bulkInsertTokens(ctx, tx, idx.Tokens); err != nil {
			return err
		}
	}
	if len(idx.Dates) > 0 {
		if err := bulkInsertDates(ctx, tx, idx.Dates); err != nil {
			return err
		}
	}
	if len(idx.References) > 0 {
		if err := bulkInsertReferences(ctx, tx, idx.References); err != nil {
			return err
		}
	}
	if len(idx.Quantities) > 0 {
		if err := bulkInsertQuantities(ctx, tx, idx.Quantities); err != nil {
			return err
		}
	}
	if len(idx.URIs) > 0 {
		if err := bulkInsertURIs(ctx, tx, idx.URIs); err != nil {
			return err
		}
	}
	return nil
}

// bulkInsertStrings inserts string search index rows using a multi-row VALUES clause.
func bulkInsertStrings(ctx context.Context, tx *sql.Tx, rows []SpidxString) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*5)
		b.WriteString("INSERT INTO spidx_string (tenant_id, res_type, res_id, sp_name, sp_value) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 5
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, strings.ToLower(r.SpValue))
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// bulkInsertTokens inserts token search index rows.
func bulkInsertTokens(ctx context.Context, tx *sql.Tx, rows []SpidxToken) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*6)
		b.WriteString("INSERT INTO spidx_token (tenant_id, res_type, res_id, sp_name, sp_system, sp_value) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 6
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5, n+6)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, r.SpSystem, r.SpValue)
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// bulkInsertDates inserts date search index rows.
func bulkInsertDates(ctx context.Context, tx *sql.Tx, rows []SpidxDate) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*6)
		b.WriteString("INSERT INTO spidx_date (tenant_id, res_type, res_id, sp_name, sp_low, sp_high) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 6
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5, n+6)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, r.SpLow, r.SpHigh)
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// bulkInsertReferences inserts reference search index rows.
func bulkInsertReferences(ctx context.Context, tx *sql.Tx, rows []SpidxReference) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*6)
		b.WriteString("INSERT INTO spidx_reference (tenant_id, res_type, res_id, sp_name, target_type, target_id) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 6
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5, n+6)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, r.TargetType, r.TargetID)
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// bulkInsertQuantities inserts quantity search index rows.
func bulkInsertQuantities(ctx context.Context, tx *sql.Tx, rows []SpidxQuantity) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*7)
		b.WriteString("INSERT INTO spidx_quantity (tenant_id, res_type, res_id, sp_name, sp_system, sp_code, sp_value) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 7
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5, n+6, n+7)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, r.SpSystem, r.SpCode, r.SpValue)
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// RefreshAnalyticsMTMVs is a no-op on PostgreSQL since Doris asynchronous MTMVs are only maintained on Apache Doris.
func (s *Store) RefreshAnalyticsMTMVs(_ context.Context, _ string, _ []string, _ bool) (*store.RefreshAnalyticsViewsResult, error) {
	return &store.RefreshAnalyticsViewsResult{}, nil
}

// bulkInsertURIs inserts URI search index rows.
func bulkInsertURIs(ctx context.Context, tx *sql.Tx, rows []SpidxURI) error {
	for start := 0; start < len(rows); start += maxBulkInsertRows {
		end := min(start+maxBulkInsertRows, len(rows))
		chunk := rows[start:end]
		var b strings.Builder
		args := make([]any, 0, len(chunk)*5)
		b.WriteString("INSERT INTO spidx_uri (tenant_id, res_type, res_id, sp_name, sp_value) VALUES ")
		for i, r := range chunk {
			if i > 0 {
				b.WriteString(", ")
			}
			n := i * 5
			fmt.Fprintf(&b, "($%d, $%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4, n+5)
			args = append(args, r.TenantID, r.ResType, r.ResID, r.SpName, r.SpValue)
		}
		b.WriteString(" ON CONFLICT DO NOTHING")
		if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}
