package postgres

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultMaxOpenConns is the default upper bound on open PostgreSQL connections.
	DefaultMaxOpenConns = 25
	// DefaultMaxIdleConns is the default upper bound on idle PostgreSQL connections.
	DefaultMaxIdleConns = 10
	// DefaultConnMaxLifetime is the default maximum lifetime of a PostgreSQL connection.
	DefaultConnMaxLifetime = 5 * time.Minute
	// DefaultConnMaxIdleTime is the default maximum idle time of a PostgreSQL connection.
	DefaultConnMaxIdleTime = 1 * time.Minute
)

// PoolConfig configures connection pool limits for a PostgreSQL *sql.DB handle.
// Zero or negative values fall back to the package defaults.
type PoolConfig struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// ParsePoolConfigFromEnv reads optional FLINT_PG_* connection pool settings from getenv.
// Empty or unset variables leave the corresponding field zero so ConfigurePool applies defaults.
func ParsePoolConfigFromEnv(getenv func(string) string) (PoolConfig, error) {
	if getenv == nil {
		return PoolConfig{}, nil
	}
	var cfg PoolConfig
	if raw := strings.TrimSpace(getenv("FLINT_PG_MAX_OPEN_CONNS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_MAX_OPEN_CONNS %q: %w", raw, err)
		}
		if n < 0 {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_MAX_OPEN_CONNS %d: must be >= 0", n)
		}
		cfg.MaxOpenConns = n
	}
	if raw := strings.TrimSpace(getenv("FLINT_PG_MAX_IDLE_CONNS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_MAX_IDLE_CONNS %q: %w", raw, err)
		}
		if n < 0 {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_MAX_IDLE_CONNS %d: must be >= 0", n)
		}
		cfg.MaxIdleConns = n
	}
	if raw := strings.TrimSpace(getenv("FLINT_PG_CONN_MAX_LIFETIME")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_CONN_MAX_LIFETIME %q: %w", raw, err)
		}
		if d < 0 {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_CONN_MAX_LIFETIME %v: must be >= 0", d)
		}
		cfg.ConnMaxLifetime = d
	}
	if raw := strings.TrimSpace(getenv("FLINT_PG_CONN_MAX_IDLE_TIME")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_CONN_MAX_IDLE_TIME %q: %w", raw, err)
		}
		if d < 0 {
			return PoolConfig{}, fmt.Errorf("invalid FLINT_PG_CONN_MAX_IDLE_TIME %v: must be >= 0", d)
		}
		cfg.ConnMaxIdleTime = d
	}
	return cfg, nil
}

// ConfigurePool applies production connection pool limits to a PostgreSQL *sql.DB handle.
func ConfigurePool(db *sql.DB, cfg PoolConfig) {
	if db == nil {
		return
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = DefaultMaxOpenConns
	}
	maxIdle := cfg.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = DefaultMaxIdleConns
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	maxLifetime := cfg.ConnMaxLifetime
	if maxLifetime <= 0 {
		maxLifetime = DefaultConnMaxLifetime
	}
	maxIdleTime := cfg.ConnMaxIdleTime
	if maxIdleTime <= 0 {
		maxIdleTime = DefaultConnMaxIdleTime
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(maxLifetime)
	db.SetConnMaxIdleTime(maxIdleTime)
}
