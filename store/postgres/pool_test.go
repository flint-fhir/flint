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

func TestParsePoolConfigFromEnv(t *testing.T) {
	cfg, err := ParsePoolConfigFromEnv(nil)
	require.NoError(t, err)
	assert.Equal(t, PoolConfig{}, cfg)

	cfg, err = ParsePoolConfigFromEnv(func(string) string { return "" })
	require.NoError(t, err)
	assert.Equal(t, PoolConfig{}, cfg)

	env := map[string]string{
		"FLINT_PG_MAX_OPEN_CONNS":     "40",
		"FLINT_PG_MAX_IDLE_CONNS":     "12",
		"FLINT_PG_CONN_MAX_LIFETIME":  "10m",
		"FLINT_PG_CONN_MAX_IDLE_TIME": "90s",
	}
	cfg, err = ParsePoolConfigFromEnv(func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Equal(t, PoolConfig{
		MaxOpenConns:    40,
		MaxIdleConns:    12,
		ConnMaxLifetime: 10 * time.Minute,
		ConnMaxIdleTime: 90 * time.Second,
	}, cfg)

	badCases := []struct {
		key string
		val string
	}{
		{"FLINT_PG_MAX_OPEN_CONNS", "abc"},
		{"FLINT_PG_MAX_OPEN_CONNS", "-1"},
		{"FLINT_PG_MAX_IDLE_CONNS", "abc"},
		{"FLINT_PG_MAX_IDLE_CONNS", "-2"},
		{"FLINT_PG_CONN_MAX_LIFETIME", "not-dur"},
		{"FLINT_PG_CONN_MAX_LIFETIME", "-5s"},
		{"FLINT_PG_CONN_MAX_IDLE_TIME", "not-dur"},
		{"FLINT_PG_CONN_MAX_IDLE_TIME", "-1m"},
	}
	for _, tc := range badCases {
		_, err := ParsePoolConfigFromEnv(func(k string) string {
			if k == tc.key {
				return tc.val
			}
			return ""
		})
		require.ErrorContains(t, err, tc.key)
	}
}
