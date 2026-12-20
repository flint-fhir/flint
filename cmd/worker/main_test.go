package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"

	"github.com/flint-fhir/flint/ingest/activity"
	"github.com/flint-fhir/flint/store/postgres"
)

type workerStubDriver struct {
	execErr error
	pingErr error
}
type workerStubConn struct {
	execErr error
	pingErr error
}
type workerStubTx struct{}

func (d *workerStubDriver) Open(_ string) (driver.Conn, error) {
	return &workerStubConn{execErr: d.execErr, pingErr: d.pingErr}, nil
}
func (c *workerStubConn) Prepare(_ string) (driver.Stmt, error) {
	return nil, errors.New("unsupported")
}
func (c *workerStubConn) Close() error              { return nil }
func (c *workerStubConn) Begin() (driver.Tx, error) { return &workerStubTx{}, nil }
func (c *workerStubConn) Ping(_ context.Context) error {
	return c.pingErr
}
func (c *workerStubConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if c.execErr != nil {
		return nil, c.execErr
	}
	return driver.RowsAffected(1), nil
}
func (t *workerStubTx) Commit() error   { return nil }
func (t *workerStubTx) Rollback() error { return nil }

var workerStubOnce sync.Once

func registerWorkerStubDrivers() {
	workerStubOnce.Do(func() {
		sql.Register("worker_stub_ok", &workerStubDriver{})
		sql.Register("worker_stub_ping_err", &workerStubDriver{pingErr: errors.New("ping failed")})
		sql.Register("worker_stub_mig_err", &workerStubDriver{execErr: errors.New("migration failed")})
	})
}

func TestLoadWorkerConfigAndHelpers(t *testing.T) {
	env := map[string]string{
		"TEMPORAL_ADDRESS":            "temporal.internal:7233",
		"FLINT_POSTGRES_DSN":          "postgres://custom/flint",
		"AUTOMQ_BROKERS":              " broker1:9092 , broker2:9092 ",
		"AUTOMQ_TOPIC_PREFIX":         "cdc.",
		"SCHEMA_REGISTRY_URL":         "http://registry:8081",
		"FLINT_TENANT_ROLE_SWITCH":    "true",
		"FLINT_TENANT_AUTO_PROVISION": "false",
		"FLINT_PG_MAX_OPEN_CONNS":     "40",
		"FLINT_PG_MAX_IDLE_CONNS":     "12",
		"FLINT_PG_CONN_MAX_LIFETIME":  "10m",
		"FLINT_PG_CONN_MAX_IDLE_TIME": "90s",
	}
	cfg, err := loadWorkerConfig([]string{"-tenant-isolation", "shared"}, func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Equal(t, postgres.TenantIsolationShared, cfg.IsolationMode)
	assert.True(t, cfg.RoleSwitch)
	assert.False(t, cfg.AutoProvision)
	assert.Equal(t, postgres.PoolConfig{
		MaxOpenConns:    40,
		MaxIdleConns:    12,
		ConnMaxLifetime: 10 * time.Minute,
		ConnMaxIdleTime: 90 * time.Second,
	}, cfg.PGPool)
	assert.Equal(t, "temporal.internal:7233", cfg.TemporalAddr)
	assert.Equal(t, "default", cfg.TemporalNamespace)
	assert.Equal(t, "postgres://custom/flint", cfg.PostgresDSN)
	assert.Equal(t, []string{"broker1:9092", "broker2:9092"}, cfg.Brokers)
	assert.Equal(t, "cdc.", cfg.TopicPrefix)
	assert.Equal(t, "http://registry:8081", cfg.SchemaRegistryURL)

	helmEnv := map[string]string{
		"TEMPORAL_HOST_PORT": "temporal.helm:7233",
		"TEMPORAL_NAMESPACE": "clinical-ns",
	}
	helmCfg, err := loadWorkerConfig(nil, func(k string) string { return helmEnv[k] })
	require.NoError(t, err)
	assert.Equal(t, "temporal.helm:7233", helmCfg.TemporalAddr)
	assert.Equal(t, "clinical-ns", helmCfg.TemporalNamespace)

	helmEnv["FLINT_TEMPORAL_NAMESPACE"] = "override-ns"
	helmCfg2, err := loadWorkerConfig(nil, func(k string) string { return helmEnv[k] })
	require.NoError(t, err)
	assert.Equal(t, "override-ns", helmCfg2.TemporalNamespace)

	_, err = loadWorkerConfig([]string{"-tenant-isolation", "bogus"}, func(string) string { return "" })
	require.ErrorContains(t, err, "invalid tenant isolation mode")

	_, err = loadWorkerConfig(nil, func(k string) string {
		if k == "FLINT_PG_MAX_OPEN_CONNS" {
			return "bad"
		}
		return ""
	})
	require.ErrorContains(t, err, "FLINT_PG_MAX_OPEN_CONNS")

	_, err = loadWorkerConfig([]string{"-bad-flag"}, func(string) string { return "" })
	require.Error(t, err)

	assert.Equal(t, "fallback", firstEnvOrDefault([]string{"FLINT_NONEXISTENT_ENV_KEY"}, "fallback"))
}

func TestRunWorker_AllBranches(t *testing.T) {
	registerWorkerStubDrivers()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("temporal dial error", func(t *testing.T) {
		err := runWorker(
			nil,
			func(string) string { return "" },
			logger,
			func(string) (*sql.DB, error) { return sql.Open("worker_stub_ok", "") },
			func(_, _ string) (client.Client, error) { return nil, errors.New("dial refused") },
			func(client.Client, *activity.Activities) error { return nil },
		)
		require.ErrorContains(t, err, "temporal connect")
	})

	t.Run("postgres open, ping, and migration errors", func(t *testing.T) {
		err := runWorker(
			nil,
			func(string) string { return "" },
			logger,
			func(string) (*sql.DB, error) { return nil, errors.New("db open err") },
			func(_, _ string) (client.Client, error) { return nil, nil },
			func(client.Client, *activity.Activities) error { return nil },
		)
		require.ErrorContains(t, err, "postgres open")

		err = runWorker(
			nil,
			func(string) string { return "" },
			logger,
			func(string) (*sql.DB, error) { return sql.Open("worker_stub_ping_err", "") },
			func(_, _ string) (client.Client, error) { return nil, nil },
			func(client.Client, *activity.Activities) error { return nil },
		)
		require.ErrorContains(t, err, "postgres ping")

		err = runWorker(
			nil,
			func(string) string { return "" },
			logger,
			func(string) (*sql.DB, error) { return sql.Open("worker_stub_mig_err", "") },
			func(_, _ string) (client.Client, error) { return nil, nil },
			func(client.Client, *activity.Activities) error { return nil },
		)
		require.ErrorContains(t, err, "postgres migrations")
	})

	t.Run("successful worker startup with and without AutoMQ", func(t *testing.T) {
		var capturedAct *activity.Activities
		var openedDB *sql.DB
		var dialedNS string
		err := runWorker(
			nil,
			func(k string) string {
				if k == "FLINT_AUTOMQ_BROKERS" {
					return "127.0.0.1:19092"
				}
				if k == "FLINT_TENANT_ROLE_SWITCH" {
					return "true"
				}
				if k == "FLINT_TENANT_AUTO_PROVISION" {
					return "false"
				}
				if k == "TEMPORAL_NAMESPACE" {
					return "flint-ns"
				}
				return ""
			},
			logger,
			func(string) (*sql.DB, error) {
				db, dErr := sql.Open("worker_stub_ok", "")
				openedDB = db
				return db, dErr
			},
			func(_, ns string) (client.Client, error) {
				dialedNS = ns
				return nil, nil
			},
			func(_ client.Client, act *activity.Activities) error {
				capturedAct = act
				return nil
			},
		)
		require.NoError(t, err)
		assert.Equal(t, "flint-ns", dialedNS)
		require.NotNil(t, openedDB)
		assert.Equal(t, postgres.DefaultMaxOpenConns, openedDB.Stats().MaxOpenConnections)
		require.NotNil(t, capturedAct)
		require.NotNil(t, capturedAct.Store)
		require.NotNil(t, capturedAct.Producer)
		assert.GreaterOrEqual(t, len(capturedAct.IndexExtractors), 146)

		// Without AutoMQ brokers + worker run error branch
		err = runWorker(
			nil,
			func(string) string { return "" },
			logger,
			func(string) (*sql.DB, error) { return sql.Open("worker_stub_ok", "") },
			func(_, _ string) (client.Client, error) { return nil, nil },
			func(_ client.Client, act *activity.Activities) error {
				assert.Nil(t, act.Producer)
				return errors.New("worker interrupted")
			},
		)
		require.ErrorContains(t, err, "worker run")
	})
}
