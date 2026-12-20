package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/hl7v2"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/postgres"
	"github.com/flint-fhir/flint/store/sqlite"
)

type stubSQLDriver struct {
	pingErr error
	execErr error
}

type stubSQLConn struct {
	pingErr error
	execErr error
}

type stubSQLTx struct{}
type stubSQLRows struct{}

func (r *stubSQLRows) Columns() []string           { return nil }
func (r *stubSQLRows) Close() error                { return nil }
func (r *stubSQLRows) Next(_ []driver.Value) error { return io.EOF }

func (d *stubSQLDriver) Open(_ string) (driver.Conn, error) {
	return &stubSQLConn{pingErr: d.pingErr, execErr: d.execErr}, nil
}

func (c *stubSQLConn) Prepare(_ string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (c *stubSQLConn) Close() error                          { return nil }
func (c *stubSQLConn) Begin() (driver.Tx, error)             { return &stubSQLTx{}, nil }
func (c *stubSQLConn) Ping(_ context.Context) error          { return c.pingErr }
func (c *stubSQLConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if c.execErr != nil {
		return nil, c.execErr
	}
	return driver.RowsAffected(1), nil
}
func (c *stubSQLConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &stubSQLRows{}, nil
}

func (t *stubSQLTx) Commit() error   { return nil }
func (t *stubSQLTx) Rollback() error { return nil }

var registerStubDriversOnce sync.Once

func registerStubDrivers() {
	registerStubDriversOnce.Do(func() {
		sql.Register("flintd_stub_ok", &stubSQLDriver{})
		sql.Register("flintd_stub_ping_err", &stubSQLDriver{pingErr: errors.New("ping refused")})
		sql.Register("flintd_stub_mig_err", &stubSQLDriver{execErr: errors.New("migration ddl failed")})
	})
}

func TestParseFlagsAndBrokers(t *testing.T) {
	var buf bytes.Buffer
	showVer, iso, err := parseFlags([]string{"-version"}, &buf)
	require.NoError(t, err)
	assert.True(t, showVer)
	assert.Equal(t, "", iso)

	showVer, iso, err = parseFlags([]string{"-tenant-isolation", "shared"}, nil)
	require.NoError(t, err)
	assert.False(t, showVer)
	assert.Equal(t, "shared", iso)

	_, _, err = parseFlags([]string{"-unknown-flag"}, io.Discard)
	require.Error(t, err)

	assert.Nil(t, parseBrokers(""))
	assert.Nil(t, parseBrokers(" ,  , "))
	assert.Equal(t, []string{"localhost:9092", "broker2:9092"}, parseBrokers(" localhost:9092 , , broker2:9092 "))
}

func TestBuildStoreOptionsAndConfigureAuth(t *testing.T) {
	env := map[string]string{
		"FLINT_TENANT_ROLE_SWITCH":         "true",
		"FLINT_TENANT_AUTO_PROVISION":      "false",
		"FLINT_OIDC_ISSUER":                "https://auth.example.org",
		"FLINT_OIDC_AUDIENCE":              "https://fhir.example.org",
		"FLINT_AUTH_PROVIDER":              "zitadel",
		"FLINT_ZITADEL_TENANT_FROM_DOMAIN": "true",
		"FLINT_SMART_AUTH_URL":             "https://auth.example.org/oauth/v2/authorize",
		"FLINT_SMART_TOKEN_URL":            "https://auth.example.org/oauth/v2/token",
	}
	getenv := func(k string) string { return env[k] }

	opts := buildStoreOptions(postgres.TenantIsolationShared, getenv)
	assert.Len(t, opts, 3)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(nil, logger)
	require.NoError(t, configureAuth(srv, logger, getenv))

	// Standard OIDC provider branch
	env["FLINT_AUTH_PROVIDER"] = "oidc"
	require.NoError(t, configureAuth(srv, logger, getenv))

	// No OIDC issuer configured branch
	delete(env, "FLINT_OIDC_ISSUER")
	require.NoError(t, configureAuth(srv, logger, getenv))

	// Built-in SMART v2 OAuth2 bearer enforcement branch
	env["FLINT_SMART_ENFORCE_DEV_AUTH"] = "true"
	require.NoError(t, configureAuth(srv, logger, getenv))

	// CDS Hooks 2.0 JWS configuration branches (single-issuer, multi-issuer, JKU allowlist, and invalid inputs)
	env["FLINT_CDS_HOOKS_REQUIRE_JWT"] = "true"
	env["FLINT_CDS_HOOKS_JKU_ALLOWLIST"] = "https://ehr1.example.org/.well-known, https://ehr2.example.org/jwks"
	env["FLINT_CDS_HOOKS_JWKS_JSON"] = `{"issuer":"https://ehr1.example.org","keys":[{"kty":"EC","crv":"P-256","kid":"k1","x":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","y":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}`
	require.NoError(t, configureAuth(srv, logger, getenv))

	env["FLINT_CDS_HOOKS_JWKS_JSON"] = `{"https://ehr1.example.org":{"keys":[{"kty":"EC","crv":"P-256","kid":"k1","x":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","y":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}]}}`
	require.NoError(t, configureAuth(srv, logger, getenv))

	env["FLINT_CDS_HOOKS_JWKS_JSON"] = `{"https://ehr1.example.org":{"keys":[]}}`
	require.ErrorContains(t, configureAuth(srv, logger, getenv), "non-empty issuer and keys required")

	env["FLINT_CDS_HOOKS_JWKS_JSON"] = `{not-json`
	require.ErrorContains(t, configureAuth(srv, logger, getenv), "invalid FLINT_CDS_HOOKS_JWKS_JSON")

	delete(env, "FLINT_CDS_HOOKS_JWKS_JSON")
	env["FLINT_CDS_HOOKS_REQUIRE_JWT"] = "not-a-bool"
	require.ErrorContains(t, configureAuth(srv, logger, getenv), "invalid FLINT_CDS_HOOKS_REQUIRE_JWT")
}

func TestFlintdRun_EndToEndAndErrorBranches(t *testing.T) {
	registerStubDrivers()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("version flag prints version and exits cleanly", func(t *testing.T) {
		var out bytes.Buffer
		err := run(
			[]string{"-version"},
			func(string) string { return "" },
			&out,
			logger,
			func(string, string) (*sql.DB, error) { return nil, errors.New("should not open db") },
			func(string, http.Handler) error { return errors.New("should not serve") },
		)
		require.NoError(t, err)
		assert.Equal(t, "flintd "+server.Version+"\n", out.String())
	})

	t.Run("invalid tenant isolation returns error", func(t *testing.T) {
		err := run(
			[]string{"-tenant-isolation", "invalid-mode"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return nil, nil },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "invalid tenant isolation mode")
	})

	t.Run("openDB error, ping error, and migration error", func(t *testing.T) {
		err := run(
			nil,
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return nil, errors.New("open failed") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "open db")

		err = run(
			nil,
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ping_err", "") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "ping db")

		err = run(
			nil,
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_mig_err", "") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "run migrations")
	})

	t.Run("full server wiring with AutoMQ, OIDC, and custom addr", func(t *testing.T) {
		env := map[string]string{
			"FLINT_TENANT_ISOLATION":    "shared",
			"FLINT_AUTOMQ_BROKERS":      "127.0.0.1:19092",
			"FLINT_SCHEMA_REGISTRY_URL": "http://127.0.0.1:18081",
			"FLINT_OIDC_ISSUER":         "https://idp.example.org",
			"FLINT_OIDC_AUDIENCE":       "https://fhir.example.org",
			"FLINT_SMART_AUTH_URL":      "https://idp.example.org/authorize",
			"FLINT_SMART_TOKEN_URL":     "https://idp.example.org/token",
			"FLINT_ADDR":                ":9099",
		}
		var boundAddr string
		var capturedHandler http.Handler
		err := run(
			nil,
			func(k string) string { return env[k] },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(addr string, h http.Handler) error {
				boundAddr = addr
				capturedHandler = h
				return nil
			},
		)
		require.NoError(t, err)
		assert.Equal(t, ":9099", boundAddr)
		require.NotNil(t, capturedHandler)

		// Verify /healthz responds 200 OK and /fhir/r4/t1/Patient/123 enforces OIDC 401 when unauthenticated
		reqHealth := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		recHealth := httptest.NewRecorder()
		capturedHandler.ServeHTTP(recHealth, reqHealth)
		assert.Equal(t, http.StatusOK, recHealth.Code)

		reqFHIR := httptest.NewRequest(http.MethodGet, "/fhir/r4/t1/Patient/123", nil)
		recFHIR := httptest.NewRecorder()
		capturedHandler.ServeHTTP(recFHIR, reqFHIR)
		assert.Equal(t, http.StatusUnauthorized, recFHIR.Code)
	})

	t.Run("standalone doris store and hybrid postgres+doris analytics wiring", func(t *testing.T) {
		var capturedHandler http.Handler
		err := run(
			[]string{"-store", "doris"},
			func(k string) string {
				if k == "FLINT_DORIS_DSN" {
					return "root:@tcp(127.0.0.1:9030)/flint"
				}
				if k == "FLINT_DORIS_GROUP_COMMIT" {
					return "async_mode"
				}
				return ""
			},
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(_ string, h http.Handler) error {
				capturedHandler = h
				return nil
			},
		)
		require.NoError(t, err)
		require.NotNil(t, capturedHandler)

		// Hybrid mode: --store=postgres --analytics-store=doris
		err = run(
			[]string{"-store", "postgres", "-analytics-store", "doris"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(_ string, _ http.Handler) error { return nil },
		)
		require.NoError(t, err)

		// Embedded SQLite mode: --store=sqlite --sqlite-dsn=flint.db
		err = run(
			[]string{"-store", "sqlite", "-sqlite-dsn", "flint.db"},
			func(k string) string {
				if k == "FLINT_SQLITE_JOURNAL_MODE" {
					return "WAL"
				}
				return ""
			},
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(_ string, _ http.Handler) error { return nil },
		)
		require.NoError(t, err)

		// Hybrid mode: --store=postgres --analytics-store=sqlite
		err = run(
			[]string{"-store", "postgres", "-analytics-store", "sqlite"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(_ string, _ http.Handler) error { return nil },
		)
		require.NoError(t, err)

		// Invalid store backend or analytics backend
		err = run(
			[]string{"-store", "invalid-backend"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return nil, nil },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "invalid store backend")

		err = run(
			[]string{"-analytics-store", "invalid-analytics"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return nil, nil },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "invalid analytics backend")

		// Invalid referential integrity mode via CLI or env
		err = run(
			[]string{"-referential-integrity", "invalid-mode"},
			func(string) string { return "" },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return nil, nil },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "invalid referential integrity mode")

		// Strict referential integrity via FLINT_REFERENTIAL_INTEGRITY env var
		err = run(
			[]string{"-store", "sqlite", "-sqlite-dsn", ":memory:"},
			func(k string) string {
				if k == "FLINT_REFERENTIAL_INTEGRITY" {
					return "strict"
				}
				return ""
			},
			io.Discard,
			logger,
			sql.Open,
			func(_ string, h http.Handler) error {
				req := httptest.NewRequest(
					http.MethodPost,
					"/fhir/r4/demo/Observation",
					strings.NewReader(`{"resourceType":"Observation","status":"final","code":{"text":"HR"},"subject":{"reference":"Patient/missing-pat"}}`),
				)
				req.Header.Set("Content-Type", "application/fhir+json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
				return nil
			},
		)
		require.NoError(t, err)
	})

	t.Run("real modernc sqlite file-backed store startup, HTTP CRUD, and WAL reload", func(t *testing.T) {
		dbFile := filepath.Join(t.TempDir(), "flint-e2e.db")

		// Session 1: boot with real sql.Open("sqlite", dbFile), create Patient over HTTP
		err := run(
			[]string{"-store", "sqlite", "-sqlite-dsn", dbFile},
			func(string) string { return "" },
			io.Discard,
			logger,
			sql.Open,
			func(_ string, h http.Handler) error {
				req := httptest.NewRequest(
					http.MethodPut,
					"/fhir/r4/demo/Patient/pat-wal-1",
					strings.NewReader(`{"resourceType":"Patient","id":"pat-wal-1","active":true,"name":[{"family":"hopper","given":["grace"]}]}`),
				)
				req.Header.Set("Content-Type", "application/fhir+json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
				return nil
			},
		)
		require.NoError(t, err)

		// Session 2: reboot against the exact same dbFile and verify LoadFromDB hydrated Patient/pat-wal-1
		err = run(
			[]string{"-store", "sqlite", "-sqlite-dsn", dbFile},
			func(string) string { return "" },
			io.Discard,
			logger,
			sql.Open,
			func(_ string, h http.Handler) error {
				req := httptest.NewRequest(http.MethodGet, "/fhir/r4/demo/Patient/pat-wal-1", nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.Contains(t, rec.Body.String(), `"hopper"`)

				reqSearch := httptest.NewRequest(http.MethodGet, "/fhir/r4/demo/Patient?family=hopper", nil)
				recSearch := httptest.NewRecorder()
				h.ServeHTTP(recSearch, reqSearch)
				require.Equal(t, http.StatusOK, recSearch.Code, recSearch.Body.String())
				assert.Contains(t, recSearch.Body.String(), `"total":1`)
				return nil
			},
		)
		require.NoError(t, err)
	})

	t.Run("startup --ig-package and FLINT_IG_PACKAGES loading with examples and error handling", func(t *testing.T) {
		tmpDir := t.TempDir()
		tgzPath := filepath.Join(tmpDir, "acme.cardio-1.0.0.tgz")
		writeTestIGArchive(t, tgzPath, map[string]string{
			"package/package.json": `{
				"name": "acme.cardio.r4",
				"version": "1.0.0",
				"canonical": "http://acme.org/fhir/ig/cardio",
				"fhirVersions": ["4.0.1"],
				"title": "Acme Cardiology IG"
			}`,
			"package/StructureDefinition-acme-patient.json": `{
				"resourceType": "StructureDefinition",
				"id": "acme-patient",
				"url": "http://acme.org/fhir/ig/cardio/StructureDefinition/acme-patient",
				"version": "1.0.0",
				"name": "AcmePatient",
				"status": "active",
				"kind": "resource",
				"abstract": false,
				"type": "Patient",
				"baseDefinition": "http://hl7.org/fhir/StructureDefinition/Patient",
				"derivation": "constraint"
			}`,
			"package/examples/Patient-ig-example-pat-1.json": `{
				"resourceType": "Patient",
				"id": "ig-example-pat-1",
				"active": true,
				"name": [{"family": "lovelace", "given": ["ada"]}]
			}`,
		})

		err := run(
			[]string{
				"-store", "sqlite",
				"-sqlite-dsn", ":memory:",
				"-ig-package", tgzPath,
				"-ig-load-examples",
			},
			func(k string) string {
				switch k {
				case "FLINT_ALLOW_LOCAL_IG_PATH_INSTALL":
					return "true"
				case "FLINT_IG_TENANT":
					return "default"
				default:
					return ""
				}
			},
			io.Discard,
			logger,
			sql.Open,
			func(_ string, h http.Handler) error {
				reqIGs := httptest.NewRequest(http.MethodGet, "/fhir/r4/$igs", nil)
				recIGs := httptest.NewRecorder()
				h.ServeHTTP(recIGs, reqIGs)
				require.Equal(t, http.StatusOK, recIGs.Code, recIGs.Body.String())
				assert.Contains(t, recIGs.Body.String(), `"acme.cardio.r4"`)
				assert.Contains(t, recIGs.Body.String(), `"http://acme.org/fhir/ig/cardio"`)

				reqMeta := httptest.NewRequest(http.MethodGet, "/fhir/r4/default/metadata", nil)
				recMeta := httptest.NewRecorder()
				h.ServeHTTP(recMeta, reqMeta)
				require.Equal(t, http.StatusOK, recMeta.Code, recMeta.Body.String())
				assert.Contains(t, recMeta.Body.String(), `"http://acme.org/fhir/ig/cardio/StructureDefinition/acme-patient"`)

				reqEx := httptest.NewRequest(http.MethodGet, "/fhir/r4/default/Patient/ig-example-pat-1", nil)
				recEx := httptest.NewRecorder()
				h.ServeHTTP(recEx, reqEx)
				require.Equal(t, http.StatusOK, recEx.Code, recEx.Body.String())
				assert.Contains(t, recEx.Body.String(), `"lovelace"`)
				return nil
			},
		)
		require.NoError(t, err)

		// Verify FLINT_IG_PACKAGES + FLINT_IG_LOAD_EXAMPLES env resolution and stringListFlag formatting
		var sl stringListFlag
		assert.Equal(t, "", (*stringListFlag)(nil).String())
		require.NoError(t, sl.Set("a.tgz, b.tgz"))
		assert.Equal(t, "a.tgz,b.tgz", sl.String())
		paths, loadEx := resolveIGConfig(cliOptions{igPackages: sl}, func(k string) string {
			switch k {
			case "FLINT_IG_PACKAGES":
				return "c.tgz , d.tgz"
			case "FLINT_IG_LOAD_EXAMPLES":
				return "true"
			default:
				return ""
			}
		})
		assert.Equal(t, []string{"a.tgz", "b.tgz", "c.tgz", "d.tgz"}, paths)
		assert.True(t, loadEx)

		// Startup fails cleanly if a configured IG package path does not exist
		err = run(
			[]string{"-store", "sqlite", "-sqlite-dsn", ":memory:", "-ig-package", filepath.Join(tmpDir, "missing.tgz")},
			func(string) string { return "" },
			io.Discard,
			logger,
			sql.Open,
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "load ig packages")
	})
}

func writeTestIGArchive(t *testing.T, outPath string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for name, content := range files {
		raw := []byte(content)
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0o644,
			Size:     int64(len(raw)),
		}))
		_, err := tw.Write(raw)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gzw.Close())
	require.NoError(t, os.WriteFile(outPath, buf.Bytes(), 0o600))
}

func TestConfigureTerminologyClientFlagsAndEnv(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Disabled when unset
	srv := server.New(nil, logger)
	require.NoError(t, configureTerminologyClient(srv, cliOptions{}, logger, func(string) string { return "" }))
	assert.Nil(t, srv.TerminologyClient())

	// Configured via CLI flags
	opts, err := parseCLIOptions([]string{
		"--tx-server-url=https://tx.fhir.org/r4/",
		"--tx-timeout=3s",
		"--tx-cache-ttl=10m",
		"--tx-cache-max-entries=2048",
		"--tx-auth-header=Bearer secret",
		"--tx-fail-open=false",
	}, io.Discard)
	require.NoError(t, err)
	require.NoError(t, configureTerminologyClient(srv, opts, logger, func(string) string { return "" }))
	require.NotNil(t, srv.TerminologyClient())
	assert.Equal(t, "https://tx.fhir.org/r4", srv.TerminologyClient().BaseURL())
	assert.False(t, srv.TerminologyClient().FailOpen())

	// Configured via FLINT_TX_* environment variables inside run(...)
	env := map[string]string{
		"FLINT_STORE_BACKEND":        "sqlite",
		"FLINT_SQLITE_DSN":           ":memory:",
		"FLINT_TX_SERVER_URL":        "https://tx-env.fhir.org/r4",
		"FLINT_TX_TIMEOUT":           "4s",
		"FLINT_TX_CACHE_TTL":         "5m",
		"FLINT_TX_CACHE_MAX_ENTRIES": "512",
		"FLINT_TX_AUTH_HEADER":       "X-Api-Key: k1",
		"FLINT_TX_FAIL_OPEN":         "true",
	}
	err = run(
		nil,
		func(k string) string { return env[k] },
		io.Discard,
		logger,
		sql.Open,
		func(string, http.Handler) error { return nil },
	)
	require.NoError(t, err)

	// Invalid configuration error branches
	badCases := []map[string]string{
		{"FLINT_TX_SERVER_URL": "ftp://bad"},
		{"FLINT_TX_SERVER_URL": "https://tx.fhir.org/r4", "FLINT_TX_TIMEOUT": "bad"},
		{"FLINT_TX_SERVER_URL": "https://tx.fhir.org/r4", "FLINT_TX_CACHE_TTL": "bad"},
		{"FLINT_TX_SERVER_URL": "https://tx.fhir.org/r4", "FLINT_TX_CACHE_MAX_ENTRIES": "bad"},
		{"FLINT_TX_SERVER_URL": "https://tx.fhir.org/r4", "FLINT_TX_FAIL_OPEN": "not-bool"},
	}
	for _, tc := range badCases {
		err := configureTerminologyClient(server.New(nil, logger), cliOptions{}, logger, func(k string) string { return tc[k] })
		require.Error(t, err)
	}
}

func TestConfigureTelemetryFlagsAndEnv(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Disabled when unset
	srv := server.New(nil, logger)
	require.NoError(t, configureTelemetry(srv, cliOptions{}, logger, func(string) string { return "" }))
	assert.Nil(t, srv.Tracer())

	// Configured via CLI flags
	opts, err := parseCLIOptions([]string{
		"--otlp-endpoint=http://127.0.0.1:4318",
		"--otlp-protocol=http/json",
		"--otlp-service-name=flint-cluster-node",
		"--otlp-sample-ratio=0.5",
		"--otlp-headers=Authorization=Bearer secret",
	}, io.Discard)
	require.NoError(t, err)
	require.NoError(t, configureTelemetry(srv, opts, logger, func(string) string { return "" }))
	require.NotNil(t, srv.Tracer())
	assert.Equal(t, "http://127.0.0.1:4318/v1/traces", srv.Tracer().Endpoint())
	assert.Equal(t, "http/json", srv.Tracer().Protocol())
	require.NoError(t, srv.Close())

	// Configured via OTEL_EXPORTER_OTLP_* environment variables inside run(...)
	env := map[string]string{
		"FLINT_STORE_BACKEND":         "sqlite",
		"FLINT_SQLITE_DSN":            ":memory:",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_SERVICE_NAME":           "flint-env",
		"OTEL_TRACES_SAMPLER_ARG":     "1.0",
	}
	err = run(
		nil,
		func(k string) string { return env[k] },
		io.Discard,
		logger,
		sql.Open,
		func(string, http.Handler) error { return nil },
	)
	require.NoError(t, err)

	// Invalid sample ratio and endpoint error branches
	require.Error(t, configureTelemetry(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		switch k {
		case "FLINT_OTLP_ENDPOINT":
			return "http://127.0.0.1:4318"
		case "FLINT_OTLP_SAMPLE_RATIO":
			return "2.5"
		default:
			return ""
		}
	}))
	require.Error(t, configureTelemetry(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		if k == "FLINT_OTLP_ENDPOINT" {
			return "ftp://bad"
		}
		return ""
	}))
}

func TestMLLPListenerFlagsAndLiveRoundTrip(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Disabled when unset
	srvUnset := server.New(nil, logger)
	mllpUnset, err := startMLLPServerIfConfigured(srvUnset, cliOptions{}, logger, func(string) string { return "" })
	require.NoError(t, err)
	assert.Nil(t, mllpUnset)

	// Configured via CLI flags with live MLLP TCP frame round-trip against SQLite WAL store
	dbPath := filepath.Join(t.TempDir(), "mllp-main-test.db")
	st, sqliteDB, err := openSQLiteStore(dbPath, func(string) string { return "" }, sql.Open)
	require.NoError(t, err)
	defer sqliteDB.Close()

	srv := server.New(st, logger)
	server.RegisterDefaultResourceTypes(srv)
	defer func() { _ = srv.Close() }()

	opts, err := parseCLIOptions([]string{
		"--mllp-addr=127.0.0.1:0",
		"--mllp-tenant=mllp-test",
	}, io.Discard)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:0", opts.mllpAddr)
	assert.Equal(t, "mllp-test", opts.mllpTenant)

	mllpSrv, err := startMLLPServerIfConfigured(srv, opts, logger, func(k string) string {
		if k == "FLINT_MLLP_MAX_CONNS" {
			return "16"
		}
		return ""
	})
	require.NoError(t, err)
	require.NotNil(t, mllpSrv)
	assert.Equal(t, 16, mllpSrv.MaxConns())
	defer func() { _ = mllpSrv.Close() }()

	conn, err := net.Dial("tcp", mllpSrv.Addr())
	require.NoError(t, err)
	defer conn.Close()

	msg := strings.Join([]string{
		"MSH|^~\\&|EHR|CLINIC|FLINT|HOSP|20261119120000+0000||ADT^A01^ADT_A01|FLINTD-MLLP-1|P|2.5.1",
		"PID|1||MRN-FLINTD-1^^^CLINIC^MR||Doe^Jane||19900102|F",
		"PV1|1|I|WARD^101^A||||1234^Physician^Primary",
	}, "\r") + "\r"
	require.NoError(t, hl7v2.WriteMLLPFrame(conn, []byte(msg)))

	ackBytes, err := hl7v2.ReadMLLPFrame(bufio.NewReader(conn), hl7v2.MaxMessageBytes)
	require.NoError(t, err)
	assert.Contains(t, string(ackBytes), "MSA|AA|FLINTD-MLLP-1")

	require.NoError(t, mllpSrv.Close())

	// Configured via FLINT_MLLP_* environment variables inside run(...)
	env := map[string]string{
		"FLINT_STORE_BACKEND": "sqlite",
		"FLINT_SQLITE_DSN":    ":memory:",
		"FLINT_MLLP_ADDR":     "127.0.0.1:0",
		"FLINT_MLLP_TENANT":   "mllp-env",
	}
	err = run(
		nil,
		func(k string) string { return env[k] },
		io.Discard,
		logger,
		sql.Open,
		func(string, http.Handler) error { return nil },
	)
	require.NoError(t, err)

	// Invalid FLINT_MLLP_MAX_CONNS returns an error
	_, err = startMLLPServerIfConfigured(server.New(nil, logger), cliOptions{mllpAddr: "127.0.0.1:0"}, logger, func(k string) string {
		if k == "FLINT_MLLP_MAX_CONNS" {
			return "abc"
		}
		return ""
	})
	require.ErrorContains(t, err, "FLINT_MLLP_MAX_CONNS")
	_, err = startMLLPServerIfConfigured(server.New(nil, logger), cliOptions{mllpAddr: "127.0.0.1:0"}, logger, func(k string) string {
		if k == "FLINT_MLLP_MAX_CONNS" {
			return "-5"
		}
		return ""
	})
	require.ErrorContains(t, err, "FLINT_MLLP_MAX_CONNS")

	// Invalid bind address returns an error from both helper and run(...)
	_, err = startMLLPServerIfConfigured(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		if k == "FLINT_MLLP_ADDR" {
			return "127.0.0.1:999999"
		}
		return ""
	})
	require.ErrorContains(t, err, "start hl7v2 mllp listener")

	err = run(
		[]string{"--store=sqlite", "--sqlite-dsn=:memory:", "--mllp-addr=127.0.0.1:999999"},
		func(string) string { return "" },
		io.Discard,
		logger,
		sql.Open,
		func(string, http.Handler) error { return nil },
	)
	require.ErrorContains(t, err, "start hl7v2 mllp listener")
}

func TestConfigureAuthAndSecurityPolicyHardening(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// 1. FLINT_REQUIRE_AUTH=true must fail closed if no TokenValidator is configured
	err := run(
		[]string{"--store=sqlite", "--sqlite-dsn=:memory:"},
		func(k string) string {
			if k == "FLINT_REQUIRE_AUTH" {
				return "true"
			}
			return ""
		},
		io.Discard,
		logger,
		sql.Open,
		func(string, http.Handler) error { return nil },
	)
	require.ErrorContains(t, err, "RequireAuth")

	// 2. Valid PLATFORM_IDENTITY_TRUST_FILE + full security policy env configuration succeeds
	trustPath := filepath.Join(t.TempDir(), "trust.json")
	trustJSON := `{
		"issuers": [{
			"issuer": "https://idp.azra.example",
			"audiences": ["azra-fhir"],
			"jwksUrl": "https://idp.azra.example/.well-known/jwks.json",
			"signingAlgorithms": ["RS256", "PS256"],
			"claims": {
				"shape": "grantMap",
				"grantsClaim": "urn:zitadel:iam:org:project:roles",
				"activeTenantClaim": "active_tenant",
				"operatorRole": "azra-operator",
				"platformTenant": "azra-platform",
				"actorClaim": "act"
			}
		}]
	}`
	require.NoError(t, os.WriteFile(trustPath, []byte(trustJSON), 0o600))

	srv := server.New(nil, logger)
	env := map[string]string{
		"PLATFORM_IDENTITY_TRUST_FILE":     trustPath,
		"FLINT_OIDC_ROLE_TO_SCOPES":        `clinician=user/Patient.rs;azra-operator=system/*.*`,
		"FLINT_REQUIRE_AUTH":               "true",
		"FLINT_REQUIRE_TENANT_CLAIM":       "true",
		"FLINT_DISABLE_UNAUTH_ENDPOINTS":   "true",
		"FLINT_ALLOWED_ORIGINS":            "https://app.azra.health, https://admin.azra.health",
		"FLINT_TENANT_HEADER":              "X-Azra-Tenant-Id",
		"FLINT_REQUIRE_TENANT_HEADER":      "true",
		"FLINT_LOCK_REFERENTIAL_INTEGRITY": "true",
		"FLINT_LOCAL_REFERENCES_ONLY":      "true",
		"FLINT_MAX_BUNDLE_BYTES":           "1048576",
		"FLINT_MAX_BUNDLE_ENTRIES":         "50",
		"FLINT_DENIED_RESOURCE_TYPES":      "MedicationKnowledge,TerminologyCapabilities",
		"FLINT_RATE_LIMIT_RPS":             "25",
		"FLINT_RATE_LIMIT_BURST":           "50",
		"FLINT_IDEMPOTENCY_TTL":            "12h",
		"FLINT_MAX_WS_CONNS":               "64",
		"FLINT_REQUIRE_CANONICAL_APID":     "true",
		"FLINT_TRUSTED_INGESTION_ROLES":    "system-admin, tenant-workload, fhir:write",
		"FLINT_AZRA_OWNED_WRITABLE_TYPES":  "ResearchStudy, ResearchSubject, Consent, Flag",
	}
	getenv := func(k string) string { return env[k] }
	require.NoError(t, configureAuth(srv, logger, getenv))
	require.NoError(t, configureSecurityPolicy(srv, logger, getenv))
	assert.True(t, srv.HasTokenValidator())
	assert.Equal(t, 64, srv.MaxWebSocketConns())

	pol := srv.SecurityPolicy()
	assert.True(t, pol.RequireAuth)
	assert.True(t, pol.RequireTenantClaim)
	assert.True(t, pol.DisableUnauthenticatedEndpoints)
	assert.Equal(t, []string{"https://app.azra.health", "https://admin.azra.health"}, pol.AllowedOrigins)
	assert.Equal(t, "X-Azra-Tenant-Id", pol.TenantHeaderName)
	assert.True(t, pol.RequireTenantHeader)
	assert.True(t, pol.LockReferentialIntegrity)
	assert.True(t, pol.EnforceLocalReferencesOnly)
	assert.Equal(t, int64(1048576), pol.MaxBundleBytes)
	assert.Equal(t, 50, pol.MaxBundleEntries)
	assert.Equal(t, []string{"MedicationKnowledge", "TerminologyCapabilities"}, pol.DeniedResourceTypes)
	assert.Equal(t, 25.0, pol.RateLimitPerSecond)
	assert.Equal(t, 50, pol.RateLimitBurst)
	assert.Equal(t, "12h0m0s", pol.IdempotencyTTL.String())
	assert.True(t, pol.RequireCanonicalAPID)
	assert.Equal(t, []string{"system-admin", "tenant-workload", "fhir:write"}, pol.TrustedIngestionRoles)
	assert.Equal(t, []string{"ResearchStudy", "ResearchSubject", "Consent", "Flag"}, pol.AzraOwnedWritableTypes)

	// 3. Invalid env values fail fast cleanly
	badSrv := server.New(nil, logger)
	require.ErrorContains(t, configureSecurityPolicy(badSrv, logger, func(k string) string {
		if k == "FLINT_MAX_BUNDLE_BYTES" {
			return "not-a-number"
		}
		return ""
	}), "FLINT_MAX_BUNDLE_BYTES")
	require.ErrorContains(t, configureSecurityPolicy(badSrv, logger, func(k string) string {
		if k == "FLINT_IDEMPOTENCY_TTL" {
			return "bad-duration"
		}
		return ""
	}), "FLINT_IDEMPOTENCY_TTL")
	require.ErrorContains(t, configureSecurityPolicy(badSrv, logger, func(k string) string {
		if k == "FLINT_MAX_WS_CONNS" {
			return "not-an-int"
		}
		return ""
	}), "FLINT_MAX_WS_CONNS")
	require.ErrorContains(t, configureSecurityPolicy(badSrv, logger, func(k string) string {
		if k == "FLINT_MAX_WS_CONNS" {
			return "-1"
		}
		return ""
	}), "FLINT_MAX_WS_CONNS")
	require.ErrorContains(t, configureSecurityPolicy(badSrv, logger, func(k string) string {
		if k == "FLINT_REQUIRE_CANONICAL_APID" {
			return "not-a-bool"
		}
		return ""
	}), "FLINT_REQUIRE_CANONICAL_APID")
}

func TestOpenDorisStoreProductionConfigurationAndErrors(t *testing.T) {
	registerStubDrivers()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var seenDrivers []string
	var seenDSNs []string
	env := map[string]string{
		"FLINT_DORIS_DSN":                         "flint_svc:secret@tcp(doris-fe:9030)/",
		"FLINT_DORIS_DATABASE":                    "flint_meta",
		"FLINT_DORIS_GROUP_COMMIT":                "async_mode",
		"FLINT_DORIS_TENANT_ISOLATION":            "database",
		"FLINT_DORIS_AUTO_PROVISION":              "true",
		"FLINT_DORIS_REPLICATION_NUM":             "3",
		"FLINT_DORIS_REQUIRE_NON_ROOT":            "true",
		"FLINT_DORIS_WORKLOAD_GROUP":              "flint_wg",
		"FLINT_DORIS_COMPUTE_GROUP":               "cg1",
		"FLINT_DORIS_EXEC_MEM_LIMIT":              "1073741824",
		"FLINT_DORIS_CPU_THREADS":                 "4",
		"FLINT_DORIS_QUERY_TIMEOUT":               "20",
		"FLINT_DORIS_LOCK_POSTGRES_DSN":           "postgres://locker@pg:5432/locks",
		"FLINT_DORIS_HTTP_ADDR":                   "http://doris.data.svc.cluster.local:8030",
		"FLINT_DORIS_STREAM_LOAD_TIMEOUT":         "15s",
		"FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD": "25",
	}
	ds, cleanup, err := openDorisStore(
		func(k string) string { return env[k] },
		func(drv, dsn string) (*sql.DB, error) {
			seenDrivers = append(seenDrivers, drv)
			seenDSNs = append(seenDSNs, dsn)
			return sql.Open("flintd_stub_ok", "")
		},
	)
	require.NoError(t, err)
	require.NotNil(t, cleanup)
	defer cleanup()

	assert.Equal(t, doris.TenantIsolationDatabase, ds.TenantIsolation())
	assert.Equal(t, doris.GroupCommitAsync, ds.GroupCommit())
	assert.Equal(t, "flint_meta", ds.Database())
	assert.Equal(t, doris.ResourceLimits{
		WorkloadGroup:   "flint_wg",
		ComputeGroup:    "cg1",
		ExecMemLimit:    1073741824,
		CPUThreads:      4,
		QueryTimeoutSec: 20,
	}, ds.ResourceLimits())
	assert.Equal(t, []string{"mysql", "postgres"}, seenDrivers)
	assert.Contains(t, seenDSNs[0], "interpolateParams=true")
	assert.Contains(t, seenDSNs[0], "/flint_meta?")
	_, auditBufEnabled := ds.AuditBufferStats()
	assert.True(t, auditBufEnabled, "audit buffer should be enabled by default when Doris DB is configured")
	assert.True(t, ds.StreamLoadEnabled(), "stream load should be enabled when FLINT_DORIS_HTTP_ADDR is set")
	assert.Equal(t, doris.StreamLoadStats{}, ds.StreamLoadStats())

	// End-to-end run with -store=doris exercises run() database isolation cleanup branch
	// (omit FLINT_DORIS_LOCK_POSTGRES_DSN since flintd_stub_ok returns zero rows on RETURNING)
	require.NoError(t, run(
		[]string{"-store", "doris"},
		func(k string) string {
			if k == "FLINT_DORIS_LOCK_POSTGRES_DSN" {
				return ""
			}
			return env[k]
		},
		io.Discard,
		logger,
		func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
		func(string, http.Handler) error { return nil },
	))

	// Error cases
	failCases := []struct {
		name      string
		overrides map[string]string
		openFn    func(string, string) (*sql.DB, error)
		errSub    string
	}{
		{
			name:      "non-root rejects root",
			overrides: map[string]string{"FLINT_DORIS_DSN": "root:@tcp(127.0.0.1:9030)/flint", "FLINT_DORIS_REQUIRE_NON_ROOT": "true"},
			errSub:    "non-root",
		},
		{
			name:      "invalid tenant isolation",
			overrides: map[string]string{"FLINT_DORIS_TENANT_ISOLATION": "bad-iso"},
			errSub:    "invalid doris tenant isolation",
		},
		{
			name:      "invalid auto provision bool",
			overrides: map[string]string{"FLINT_DORIS_AUTO_PROVISION": "not-bool"},
			errSub:    "FLINT_DORIS_AUTO_PROVISION",
		},
		{
			name:      "invalid replication num non-positive",
			overrides: map[string]string{"FLINT_DORIS_REPLICATION_NUM": "0"},
			errSub:    "FLINT_DORIS_REPLICATION_NUM",
		},
		{
			name:      "invalid exec mem limit",
			overrides: map[string]string{"FLINT_DORIS_EXEC_MEM_LIMIT": "abc"},
			errSub:    "FLINT_DORIS_EXEC_MEM_LIMIT",
		},
		{
			name:      "invalid cpu threads",
			overrides: map[string]string{"FLINT_DORIS_CPU_THREADS": "abc"},
			errSub:    "FLINT_DORIS_CPU_THREADS",
		},
		{
			name:      "invalid query timeout",
			overrides: map[string]string{"FLINT_DORIS_QUERY_TIMEOUT": "abc"},
			errSub:    "FLINT_DORIS_QUERY_TIMEOUT",
		},
		{
			name:      "invalid workload group",
			overrides: map[string]string{"FLINT_DORIS_WORKLOAD_GROUP": "bad'; DROP"},
			errSub:    "workload_group",
		},
		{
			name:      "doris open error",
			overrides: map[string]string{"FLINT_DORIS_DSN": "flint@tcp(127.0.0.1:9030)/flint"},
			openFn:    func(_, _ string) (*sql.DB, error) { return nil, errors.New("dial err") },
			errSub:    "open doris db",
		},
		{
			name:      "doris ping error",
			overrides: map[string]string{"FLINT_DORIS_DSN": "flint@tcp(127.0.0.1:9030)/flint"},
			openFn:    func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_ping_err", "") },
			errSub:    "ping doris db",
		},
		{
			name:      "doris migration error",
			overrides: map[string]string{"FLINT_DORIS_DSN": "flint@tcp(127.0.0.1:9030)/flint"},
			openFn:    func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_mig_err", "") },
			errSub:    "run doris migrations",
		},
		{
			name:      "lock postgres open error",
			overrides: map[string]string{"FLINT_DORIS_LOCK_POSTGRES_DSN": "postgres://bad"},
			openFn:    func(_, _ string) (*sql.DB, error) { return nil, errors.New("pg dial err") },
			errSub:    "open doris lock postgres db",
		},
		{
			name:      "lock postgres ping error",
			overrides: map[string]string{"FLINT_DORIS_LOCK_POSTGRES_DSN": "postgres://bad"},
			openFn:    func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_ping_err", "") },
			errSub:    "ping doris lock postgres db",
		},
		{
			name:      "lock postgres ddl error",
			overrides: map[string]string{"FLINT_DORIS_LOCK_POSTGRES_DSN": "postgres://bad"},
			openFn:    func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_mig_err", "") },
			errSub:    "ensure doris row lock table",
		},
		{
			name:      "invalid audit buffer bool",
			overrides: map[string]string{"FLINT_DORIS_AUDIT_BUFFER": "maybe"},
			errSub:    "FLINT_DORIS_AUDIT_BUFFER",
		},
		{
			name:      "invalid audit flush interval",
			overrides: map[string]string{"FLINT_DORIS_AUDIT_FLUSH_INTERVAL": "-5s"},
			errSub:    "FLINT_DORIS_AUDIT_FLUSH_INTERVAL",
		},
		{
			name:      "invalid stream load http addr",
			overrides: map[string]string{"FLINT_DORIS_HTTP_ADDR": "ftp://bad"},
			errSub:    "stream load http addr",
		},
		{
			name:      "invalid stream load timeout",
			overrides: map[string]string{"FLINT_DORIS_STREAM_LOAD_TIMEOUT": "not-a-dur"},
			errSub:    "FLINT_DORIS_STREAM_LOAD_TIMEOUT",
		},
		{
			name:      "invalid stream load batch threshold",
			overrides: map[string]string{"FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD": "-1"},
			errSub:    "FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD",
		},
	}

	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			openFn := tc.openFn
			if openFn == nil {
				openFn = func(_, _ string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") }
			}
			_, _, cErr := openDorisStore(func(k string) string { return tc.overrides[k] }, openFn)
			require.ErrorContains(t, cErr, tc.errSub)
		})
	}
}

func writeTestSelfSignedCert(t *testing.T, dir string) (string, string, *x509.CertPool) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(crand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	require.NoError(t, err)

	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))

	keyDER, err := x509.MarshalECPrivateKey(priv)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))

	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return certPath, keyPath, pool
}

func TestResolveTLSConfigAndListener(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, pool := writeTestSelfSignedCert(t, dir)

	// Unpaired cert/key fails closed
	_, _, err := resolveTLSConfig(cliOptions{tlsCertFile: certPath}, func(string) string { return "" })
	require.ErrorContains(t, err, "must be set together")
	_, _, err = resolveTLSConfig(cliOptions{}, func(k string) string {
		if k == "FLINT_TLS_KEY_FILE" {
			return keyPath
		}
		return ""
	})
	require.ErrorContains(t, err, "must be set together")

	// Missing files fail fast
	_, _, err = resolveTLSConfig(cliOptions{
		tlsCertFile: filepath.Join(dir, "missing.crt"),
		tlsKeyFile:  filepath.Join(dir, "missing.key"),
	}, func(string) string { return "" })
	require.ErrorContains(t, err, "load tls keypair")

	// Valid env pair resolves cleanly
	c, k, err := resolveTLSConfig(cliOptions{}, func(key string) string {
		switch key {
		case "FLINT_TLS_CERT_FILE":
			return certPath
		case "FLINT_TLS_KEY_FILE":
			return keyPath
		default:
			return ""
		}
	})
	require.NoError(t, err)
	assert.Equal(t, certPath, c)
	assert.Equal(t, keyPath, k)

	// Live TLS 1.2+ server rejects TLS 1.1 and accepts TLS 1.2+
	tlsSrv := newTLSServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			kp, loadErr := tls.LoadX509KeyPair(certPath, keyPath)
			return &kp, loadErr
		},
	})
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	go func() { _ = tlsSrv.Serve(ln) }()
	defer func() { _ = tlsSrv.Close() }()

	okClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
	}
	resp, err := okClient.Get("https://" + ln.Addr().String() + "/readyz")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	oldClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MaxVersion: tls.VersionTLS11},
		},
	}
	oldResp, err := oldClient.Get("https://" + ln.Addr().String() + "/readyz")
	if oldResp != nil {
		_ = oldResp.Body.Close()
	}
	require.Error(t, err)

	// run() with --store=sqlite and TLS flags invokes serveTLSFunc on default http.ListenAndServe
	dbPath := filepath.Join(t.TempDir(), "tls-run.db")
	origServeTLS := serveTLSFunc
	defer func() { serveTLSFunc = origServeTLS }()
	calledTLS := false
	serveTLSFunc = func(addr, gotCert, gotKey string, handler http.Handler) error {
		calledTLS = true
		assert.Equal(t, "127.0.0.1:19443", addr)
		assert.Equal(t, certPath, gotCert)
		assert.Equal(t, keyPath, gotKey)
		assert.NotNil(t, handler)
		return nil
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err = run([]string{
		"--store=sqlite",
		"--sqlite-dsn=" + dbPath,
		"--tls-cert-file=" + certPath,
		"--tls-key-file=" + keyPath,
	}, func(key string) string {
		if key == "FLINT_ADDR" {
			return "127.0.0.1:19443"
		}
		return ""
	}, io.Discard, logger, sql.Open, http.ListenAndServe)
	require.NoError(t, err)
	assert.True(t, calledTLS)
}

func TestHTTPServerTimeoutsAndGracefulShutdown(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	plainSrv := newHTTPServer(":8080", h)
	assert.Equal(t, ":8080", plainSrv.Addr)
	assert.Equal(t, defaultHTTPReadHeaderTimeout, plainSrv.ReadHeaderTimeout)
	assert.Equal(t, defaultHTTPIdleTimeout, plainSrv.IdleTimeout)
	assert.Zero(t, plainSrv.ReadTimeout)
	assert.Zero(t, plainSrv.WriteTimeout)

	tlsSrv := newTLSServer(":8443", h)
	assert.Equal(t, ":8443", tlsSrv.Addr)
	assert.Equal(t, defaultHTTPReadHeaderTimeout, tlsSrv.ReadHeaderTimeout)
	assert.Equal(t, defaultHTTPIdleTimeout, tlsSrv.IdleTimeout)
	require.NotNil(t, tlsSrv.TLSConfig)
	assert.Equal(t, uint16(tls.VersionTLS12), tlsSrv.TLSConfig.MinVersion)

	t.Run("parseShutdownTimeout", func(t *testing.T) {
		d, err := parseShutdownTimeout(func(string) string { return "" })
		require.NoError(t, err)
		assert.Equal(t, defaultShutdownTimeout, d)

		d, err = parseShutdownTimeout(func(string) string { return "30s" })
		require.NoError(t, err)
		assert.Equal(t, 30*time.Second, d)

		_, err = parseShutdownTimeout(func(string) string { return "bad" })
		require.ErrorContains(t, err, "FLINT_SHUTDOWN_TIMEOUT")

		_, err = parseShutdownTimeout(func(string) string { return "-1s" })
		require.ErrorContains(t, err, "FLINT_SHUTDOWN_TIMEOUT")
	})

	t.Run("serveWithGracefulShutdown drains in-flight request", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		slowHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("drained"))
		})
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		httpSrv := newHTTPServer(ln.Addr().String(), slowHandler)

		ctx, cancel := context.WithCancel(context.Background())
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		serveDone := make(chan error, 1)
		go func() {
			serveDone <- serveWithGracefulShutdown(ctx, httpSrv, func() error {
				return httpSrv.Serve(ln)
			}, 5*time.Second, logger)
		}()

		type slowResult struct {
			status int
			body   string
			err    error
		}
		resCh := make(chan slowResult, 1)
		go func() {
			resp, reqErr := http.Get("http://" + ln.Addr().String() + "/slow")
			if reqErr != nil {
				resCh <- slowResult{err: reqErr}
				return
			}
			body, rErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			resCh <- slowResult{status: resp.StatusCode, body: string(body), err: rErr}
		}()

		<-started
		cancel()
		// Give Shutdown a brief moment to begin draining before releasing handler.
		time.Sleep(50 * time.Millisecond)
		close(release)

		select {
		case res := <-resCh:
			require.NoError(t, res.err)
			assert.Equal(t, http.StatusOK, res.status)
			assert.Equal(t, "drained", res.body)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for in-flight request to complete")
		}

		select {
		case sErr := <-serveDone:
			require.NoError(t, sErr)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for graceful shutdown to return")
		}
	})

	t.Run("runWithContext plaintext HTTP exits cleanly on cancel", func(t *testing.T) {
		probeLn, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		addr := probeLn.Addr().String()
		require.NoError(t, probeLn.Close())

		ctx, cancel := context.WithCancel(context.Background())
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		runDone := make(chan error, 1)
		go func() {
			runDone <- runWithContext(
				ctx,
				[]string{"--store=sqlite", "--sqlite-dsn=:memory:"},
				func(key string) string {
					if key == "FLINT_ADDR" {
						return addr
					}
					return ""
				},
				io.Discard,
				logger,
				sql.Open,
				http.ListenAndServe,
			)
		}()

		var ready bool
		for range 50 {
			resp, reqErr := http.Get("http://" + addr + "/readyz")
			if reqErr == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					ready = true
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		require.True(t, ready, "flintd should become ready on %s", addr)

		cancel()
		select {
		case rErr := <-runDone:
			require.NoError(t, rErr)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for runWithContext to shut down")
		}
	})
}

func TestParsePostgresPoolConfigAndRunAppliesLimits(t *testing.T) {
	registerStubDrivers()

	t.Run("defaults", func(t *testing.T) {
		cfg, err := parsePostgresPoolConfig(func(string) string { return "" })
		require.NoError(t, err)
		assert.Equal(t, postgres.PoolConfig{}, cfg)
	})

	t.Run("valid overrides", func(t *testing.T) {
		env := map[string]string{
			"FLINT_PG_MAX_OPEN_CONNS":     "50",
			"FLINT_PG_MAX_IDLE_CONNS":     "20",
			"FLINT_PG_CONN_MAX_LIFETIME":  "10m",
			"FLINT_PG_CONN_MAX_IDLE_TIME": "2m",
		}
		cfg, err := parsePostgresPoolConfig(func(k string) string { return env[k] })
		require.NoError(t, err)
		assert.Equal(t, postgres.PoolConfig{
			MaxOpenConns:    50,
			MaxIdleConns:    20,
			ConnMaxLifetime: 10 * time.Minute,
			ConnMaxIdleTime: 2 * time.Minute,
		}, cfg)
	})

	t.Run("invalid and negative values", func(t *testing.T) {
		cases := []map[string]string{
			{"FLINT_PG_MAX_OPEN_CONNS": "abc"},
			{"FLINT_PG_MAX_OPEN_CONNS": "-1"},
			{"FLINT_PG_MAX_IDLE_CONNS": "abc"},
			{"FLINT_PG_MAX_IDLE_CONNS": "-1"},
			{"FLINT_PG_CONN_MAX_LIFETIME": "nope"},
			{"FLINT_PG_CONN_MAX_LIFETIME": "-1s"},
			{"FLINT_PG_CONN_MAX_IDLE_TIME": "nope"},
			{"FLINT_PG_CONN_MAX_IDLE_TIME": "-1s"},
		}
		for _, env := range cases {
			_, err := parsePostgresPoolConfig(func(k string) string { return env[k] })
			require.Error(t, err)
		}
	})

	t.Run("run applies pool config to opened postgres DB", func(t *testing.T) {
		var opened *sql.DB
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		env := map[string]string{
			"FLINT_PG_MAX_OPEN_CONNS": "33",
			"FLINT_PG_MAX_IDLE_CONNS": "11",
		}
		err := run(
			nil,
			func(k string) string { return env[k] },
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) {
				db, dErr := sql.Open("flintd_stub_ok", "")
				opened = db
				return db, dErr
			},
			func(string, http.Handler) error { return nil },
		)
		require.NoError(t, err)
		require.NotNil(t, opened)
		assert.Equal(t, 33, opened.Stats().MaxOpenConnections)
	})

	t.Run("run returns error on invalid shutdown timeout or PG pool config", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := run(
			nil,
			func(k string) string {
				if k == "FLINT_PG_MAX_OPEN_CONNS" {
					return "-5"
				}
				return ""
			},
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "FLINT_PG_MAX_OPEN_CONNS")

		err = run(
			nil,
			func(k string) string {
				if k == "FLINT_SHUTDOWN_TIMEOUT" {
					return "-2s"
				}
				return ""
			},
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "FLINT_SHUTDOWN_TIMEOUT")
	})

	t.Run("openDorisStore rejects invalid lock postgres pool config", func(t *testing.T) {
		env := map[string]string{
			"FLINT_DORIS_LOCK_POSTGRES_DSN": "postgres://flint:flint@127.0.0.1:5432/flint?sslmode=disable",
			"FLINT_PG_MAX_OPEN_CONNS":       "-2",
		}
		_, _, err := openDorisStore(func(k string) string { return env[k] }, func(_, _ string) (*sql.DB, error) {
			return sql.Open("flintd_stub_ok", "")
		})
		require.ErrorContains(t, err, "FLINT_PG_MAX_OPEN_CONNS")
	})
}

func TestConfigureExportArtifactStore(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("unset leaves store nil", func(t *testing.T) {
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		require.NoError(t, configureExportArtifactStore(srv, cliOptions{}, logger, func(string) string { return "" }))
		assert.Nil(t, srv.ExportArtifactStore())
	})

	t.Run("env var enables file artifact store", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "env-artifacts")
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		require.NoError(t, configureExportArtifactStore(srv, cliOptions{}, logger, func(k string) string {
			if k == "FLINT_EXPORT_ARTIFACT_DIR" {
				return dir
			}
			return ""
		}))
		assert.NotNil(t, srv.ExportArtifactStore())
		_, statErr := os.Stat(dir)
		require.NoError(t, statErr)
	})

	t.Run("CLI flag overrides env var", func(t *testing.T) {
		cliDir := filepath.Join(t.TempDir(), "cli-artifacts")
		envDir := filepath.Join(t.TempDir(), "env-artifacts")
		opts, err := parseCLIOptions([]string{"--export-artifact-dir", cliDir}, io.Discard)
		require.NoError(t, err)
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		require.NoError(t, configureExportArtifactStore(srv, opts, logger, func(k string) string {
			if k == "FLINT_EXPORT_ARTIFACT_DIR" {
				return envDir
			}
			return ""
		}))
		assert.NotNil(t, srv.ExportArtifactStore())
		_, cliErr := os.Stat(cliDir)
		require.NoError(t, cliErr)
		_, envErr := os.Stat(envDir)
		assert.True(t, os.IsNotExist(envErr))
	})

	t.Run("regular file path returns error", func(t *testing.T) {
		regFile := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(regFile, []byte("x"), 0o600))
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		err := configureExportArtifactStore(srv, cliOptions{exportArtifactDir: regFile}, logger, func(string) string { return "" })
		require.ErrorContains(t, err, "init export artifact store")
	})
}

func TestParseHybridOutboxInterval(t *testing.T) {
	t.Run("defaults to 5s when unset", func(t *testing.T) {
		d, err := parseHybridOutboxInterval(func(string) string { return "" })
		require.NoError(t, err)
		assert.Equal(t, 5*time.Second, d)
	})

	t.Run("parses valid positive duration", func(t *testing.T) {
		for _, tc := range []struct {
			raw  string
			want time.Duration
		}{
			{"2s", 2 * time.Second},
			{"250ms", 250 * time.Millisecond},
			{" 1m ", time.Minute},
		} {
			d, err := parseHybridOutboxInterval(func(string) string { return tc.raw })
			require.NoError(t, err, tc.raw)
			assert.Equal(t, tc.want, d, tc.raw)
		}
	})

	t.Run("disables worker on zero or falsey keywords", func(t *testing.T) {
		for _, raw := range []string{"0", "0s", "off", "OFF", "false", "disabled"} {
			d, err := parseHybridOutboxInterval(func(string) string { return raw })
			require.NoError(t, err, raw)
			assert.Equal(t, time.Duration(0), d, raw)
		}
	})

	t.Run("rejects invalid or negative durations", func(t *testing.T) {
		for _, raw := range []string{"nope", "-5s"} {
			_, err := parseHybridOutboxInterval(func(string) string { return raw })
			require.ErrorContains(t, err, "FLINT_HYBRID_OUTBOX_INTERVAL", raw)
		}
	})

	t.Run("run returns error on invalid FLINT_HYBRID_OUTBOX_INTERVAL", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := run(
			nil,
			func(k string) string {
				if k == "FLINT_HYBRID_OUTBOX_INTERVAL" {
					return "-1s"
				}
				return ""
			},
			io.Discard,
			logger,
			func(string, string) (*sql.DB, error) { return sql.Open("flintd_stub_ok", "") },
			func(string, http.Handler) error { return nil },
		)
		require.ErrorContains(t, err, "FLINT_HYBRID_OUTBOX_INTERVAL")
	})
}

func TestConfigureSecurityPolicy_DisallowPrivateWebhooksAndPKCE(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("enables disallow private webhooks from env", func(t *testing.T) {
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		require.False(t, srv.DisallowPrivateWebhooks())
		err := configureSecurityPolicy(srv, logger, func(k string) string {
			if k == "FLINT_DISALLOW_PRIVATE_WEBHOOKS" {
				return "true"
			}
			return ""
		})
		require.NoError(t, err)
		assert.True(t, srv.DisallowPrivateWebhooks())
	})

	t.Run("rejects invalid FLINT_DISALLOW_PRIVATE_WEBHOOKS", func(t *testing.T) {
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		err := configureSecurityPolicy(srv, logger, func(k string) string {
			if k == "FLINT_DISALLOW_PRIVATE_WEBHOOKS" {
				return "notabool"
			}
			return ""
		})
		require.ErrorContains(t, err, "FLINT_DISALLOW_PRIVATE_WEBHOOKS")
	})

	t.Run("enables and validates FLINT_SMART_REQUIRE_PKCE", func(t *testing.T) {
		srv := server.New(nil, logger)
		defer func() { _ = srv.Close() }()
		require.NoError(t, configureAuth(srv, logger, func(k string) string {
			if k == "FLINT_SMART_REQUIRE_PKCE" {
				return "true"
			}
			return ""
		}))
		err := configureAuth(srv, logger, func(k string) string {
			if k == "FLINT_SMART_REQUIRE_PKCE" {
				return "notabool"
			}
			return ""
		})
		require.ErrorContains(t, err, "FLINT_SMART_REQUIRE_PKCE")
	})
}

func TestConfigurePatientMatcher_TokenSourceAndOrgMap(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	priv, err := rsa.GenerateKey(crand.Reader, 2048)
	require.NoError(t, err)
	keyJSONBytes, err := json.Marshal(map[string]string{
		"type":   "serviceaccount",
		"keyId":  "k-flintd",
		"userId": "u-flintd",
		"key":    string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})),
	})
	require.NoError(t, err)
	keyJSON := string(keyJSONBytes)

	// 1. Completely unset token vars -> optional/disabled, succeeds cleanly.
	srv0 := server.New(nil, logger)
	cleanup0, err := configurePatientMatcher(srv0, cliOptions{}, logger, func(string) string { return "" })
	require.NoError(t, err)
	assert.Nil(t, cleanup0)

	// 2. Partial token vars fail startup.
	for _, partial := range []map[string]string{
		{"PLATFORM_TENANT_TOKEN_ISSUER": "https://id.example.com"},
		{"PLATFORM_TENANT_TOKEN_ISSUER": "https://id.example.com", "PLATFORM_TENANT_TOKEN_AUDIENCE": "aud"},
		{"FLINT_PATIENT_MATCHER_TOKEN_KEY": keyJSON},
	} {
		srvBad := server.New(nil, logger)
		_, err := configurePatientMatcher(srvBad, cliOptions{}, logger, func(k string) string { return partial[k] })
		require.ErrorContains(t, err, "incomplete patient matcher token configuration")
	}

	// 3. Invalid key JSON or invalid tenant org map fails startup.
	_, err = configurePatientMatcher(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		m := map[string]string{
			"PLATFORM_TENANT_TOKEN_ISSUER":   "https://id.example.com",
			"PLATFORM_TENANT_TOKEN_AUDIENCE": "aud",
			"PLATFORM_TENANT_TOKEN_KEY":      "{bad-json",
		}
		return m[k]
	})
	require.ErrorContains(t, err, "init patient matcher token source")

	_, err = configurePatientMatcher(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		m := map[string]string{
			"FLINT_PATIENT_MATCHER_TENANT_ORG_MAP": "{bad-map",
		}
		return m[k]
	})
	require.ErrorContains(t, err, "FLINT_PATIENT_MATCHER_TENANT_ORG_MAP")

	_, err = configurePatientMatcher(server.New(nil, logger), cliOptions{}, logger, func(k string) string {
		m := map[string]string{
			"FLINT_PATIENT_MATCHER_TENANT_ORG_MAP": `{"acme":""}`,
		}
		return m[k]
	})
	require.ErrorContains(t, err, "FLINT_PATIENT_MATCHER_TENANT_ORG_MAP")

	// 4. Full wiring with FLINT_PATIENT_MATCHER_TOKEN_* overriding PLATFORM_TENANT_TOKEN_* + TENANT_ORG_MAP.
	var (
		gotScope  string
		gotAuth   string
		gotTenant string
	)
	idpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		gotScope = r.Form.Get("scope")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "flintd-minted-tok",
			"expires_in":   300,
		})
	}))
	defer idpSrv.Close()

	mpiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotTenant = r.Header.Get("X-Azra-Tenant-Id")
		out, _ := proto.Marshal(&mpiv1.MatchPatientsResponse{})
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(out)
	}))
	defer mpiSrv.Close()

	srvOK := server.New(sqlite.New(nil), logger)
	server.RegisterDefaultResourceTypes(srvOK)
	t.Cleanup(func() { _ = srvOK.Close() })

	envOK := map[string]string{
		"FLINT_PATIENT_MATCHER_MODE":           "connect",
		"FLINT_PATIENT_MATCHER_ENDPOINT":       mpiSrv.URL,
		"PLATFORM_TENANT_TOKEN_ISSUER":         "https://unused-platform.example.com",
		"PLATFORM_TENANT_TOKEN_AUDIENCE":       "unused-aud",
		"PLATFORM_TENANT_TOKEN_KEY":            "{invalid-overridden}",
		"FLINT_PATIENT_MATCHER_TOKEN_ISSUER":   idpSrv.URL,
		"FLINT_PATIENT_MATCHER_TOKEN_AUDIENCE": "387152372670922838",
		"FLINT_PATIENT_MATCHER_TOKEN_KEY":      keyJSON,
		"FLINT_PATIENT_MATCHER_TENANT_ORG_MAP": `{"acme-clinic":"387022926668431446"}`,
	}
	cleanupOK, err := configurePatientMatcher(srvOK, cliOptions{}, logger, func(k string) string { return envOK[k] })
	require.NoError(t, err)
	require.NotNil(t, cleanupOK)
	defer cleanupOK()

	req := httptest.NewRequest(http.MethodPost, "/fhir/r4/acme-clinic/Patient/$match",
		bytes.NewBufferString(`{"resourceType":"Parameters","parameter":[{"name":"resource","resource":{"resourceType":"Patient","name":[{"family":"Doe"}]}}]}`))
	req.Header.Set("Content-Type", "application/fhir+json")
	w := httptest.NewRecorder()
	srvOK.Handler().ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	assert.Contains(t, gotScope, "urn:zitadel:iam:org:roles:id:387022926668431446")
	assert.Equal(t, "Bearer flintd-minted-tok", gotAuth)
	assert.Equal(t, "387022926668431446", gotTenant)
}
