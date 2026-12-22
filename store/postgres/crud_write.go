package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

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
