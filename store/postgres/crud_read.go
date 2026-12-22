package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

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
