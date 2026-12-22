// Package postgres implements the Flint FHIR resource store using PostgreSQL.
//
// It stores FHIR resources as proto-encoded blobs with HAPI-style search index
// tables (spidx_*) for efficient FHIR search operations. Resources are written
// in a single transaction: upsert blob + delete old indexes + bulk insert new indexes.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"

	"github.com/flint-fhir/flint/store"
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
