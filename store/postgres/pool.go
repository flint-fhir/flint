package postgres

import (
	"database/sql"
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
