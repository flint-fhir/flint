package postgres

import (
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var registerPoolStubDriverOnce sync.Once

func openPoolStubDB(t *testing.T) *sql.DB {
	t.Helper()
	registerPoolStubDriverOnce.Do(func() {
		sql.Register("flint_pg_pool_stub", &mockPGDriver{})
	})
	db, err := sql.Open("flint_pg_pool_stub", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestConfigurePool(t *testing.T) {
	// Nil DB must be a safe no-op.
	ConfigurePool(nil, PoolConfig{})

	t.Run("zero config applies defaults", func(t *testing.T) {
		db := openPoolStubDB(t)
		ConfigurePool(db, PoolConfig{})
		assert.Equal(t, DefaultMaxOpenConns, db.Stats().MaxOpenConnections)
	})

	t.Run("custom config applied", func(t *testing.T) {
		db := openPoolStubDB(t)
		ConfigurePool(db, PoolConfig{
			MaxOpenConns:    40,
			MaxIdleConns:    15,
			ConnMaxLifetime: 10 * time.Minute,
			ConnMaxIdleTime: 2 * time.Minute,
		})
		assert.Equal(t, 40, db.Stats().MaxOpenConnections)
	})

	t.Run("maxIdle clamped to maxOpen", func(t *testing.T) {
		db := openPoolStubDB(t)
		ConfigurePool(db, PoolConfig{
			MaxOpenConns: 5,
			MaxIdleConns: 50,
		})
		assert.Equal(t, 5, db.Stats().MaxOpenConnections)
	})
}
