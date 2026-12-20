package doris_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"

	_ "modernc.org/sqlite"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
)

func marshalValidTestProto(t *testing.T, resType, id string) []byte {
	t.Helper()
	md := fhirutil.AllR4ResourceDescriptors()[resType]
	require.NotNil(t, md, "unknown resource type %s", resType)
	msg := dynamicpb.NewMessage(md)
	if id != "" {
		idFD := md.Fields().ByName("id")
		require.NotNil(t, idFD)
		idMsg := msg.Mutable(idFD).Message()
		valFD := idMsg.Descriptor().Fields().ByName("value")
		require.NotNil(t, valFD)
		idMsg.Set(valFD, protoreflect.ValueOfString(id))
	}
	b, err := proto.Marshal(msg)
	require.NoError(t, err)
	return b
}

type recordedSQLOp struct {
	connID int64
	sql    string
}

type dorisSQLiteState struct {
	mu          sync.Mutex
	baseDriver  driver.Driver
	dsnByName   map[string]string
	nextConnID  atomic.Int64
	createdDBs  map[string][]string
	execLog     map[string][]recordedSQLOp
	setVarHints map[string][]string
	failInserts map[string][]error
}

var (
	regDorisSQLiteOnce sync.Once
	sharedDorisSQLite  = &dorisSQLiteState{
		dsnByName:   make(map[string]string),
		createdDBs:  make(map[string][]string),
		execLog:     make(map[string][]recordedSQLOp),
		setVarHints: make(map[string][]string),
		failInserts: make(map[string][]error),
	}
)

func injectDorisInsertErrors(instance string, errs ...error) {
	sharedDorisSQLite.mu.Lock()
	sharedDorisSQLite.failInserts[instance] = append(sharedDorisSQLite.failInserts[instance], errs...)
	sharedDorisSQLite.mu.Unlock()
}

type dorisSQLiteTestDriver struct {
	state *dorisSQLiteState
}

func (d *dorisSQLiteTestDriver) Open(name string) (driver.Conn, error) {
	d.state.mu.Lock()
	targetDSN, ok := d.state.dsnByName[name]
	baseDrv := d.state.baseDriver
	d.state.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown doris_sqlite_test instance %q", name)
	}
	rawConn, err := baseDrv.Open(targetDSN)
	if err != nil {
		return nil, err
	}
	// Configure busy_timeout so concurrent replicas sharing SQLite WAL serialize cleanly.
	if execer, ok := rawConn.(driver.ExecerContext); ok {
		_, _ = execer.ExecContext(context.Background(), "PRAGMA busy_timeout = 5000", nil)
	}
	return &dorisSQLiteConn{
		instance: name,
		connID:   d.state.nextConnID.Add(1),
		state:    d.state,
		inner:    rawConn,
	}, nil
}

type dorisSQLiteConn struct {
	instance string
	connID   int64
	state    *dorisSQLiteState
	inner    driver.Conn
}

func (c *dorisSQLiteConn) Prepare(query string) (driver.Stmt, error) {
	return c.inner.Prepare(query)
}
func (c *dorisSQLiteConn) Close() error { return c.inner.Close() }
func (c *dorisSQLiteConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *dorisSQLiteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.inner.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return nil, driver.ErrSkip
}

func (c *dorisSQLiteConn) Ping(ctx context.Context) error {
	if p, ok := c.inner.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *dorisSQLiteConn) ResetSession(ctx context.Context) error {
	if r, ok := c.inner.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

var (
	reQualifiedTbl  = regexp.MustCompile("`([a-zA-Z_][a-zA-Z0-9_]*)`\\.`([a-zA-Z_][a-zA-Z0-9_]*)`")
	reCreateDB      = regexp.MustCompile("^CREATE\\s+DATABASE\\s+IF\\s+NOT\\s+EXISTS\\s+`?([a-zA-Z0-9_]+)`?$")
	reSetVarComment = regexp.MustCompile(`/\*\+\s*SET_VAR\([^)]*\)\s*\*/\s*`)
	reToJSONSelect  = regexp.MustCompile("(?i)to_json\\(([^)]+)\\)\\s+AS\\s+`?[a-zA-Z0-9_]+`?")
	reArrayPlace    = regexp.MustCompile(`\[(\?(?:,\s*\?)*)\]`)
	reArrayContains = regexp.MustCompile("(?i)array_contains\\((`?[a-zA-Z_][a-zA-Z0-9_.]*`?),\\s*\\?\\)")
	reArrayType     = regexp.MustCompile(`ARRAY<[^>]+>`)
	reVarcharType   = regexp.MustCompile(`VARCHAR\(\d+\)`)
	reUniqueKey     = regexp.MustCompile(`UNIQUE KEY\(([^)]+)\)`)
	reDefaultQuoted = regexp.MustCompile(`DEFAULT "([^"]*)"`)
	reIntType       = regexp.MustCompile(`\bINT\b`)
	reStringType    = regexp.MustCompile(`\bSTRING\b`)
)

func translateCreateTableDDL(ddl string) string {
	qualified := reQualifiedTbl.ReplaceAllString(ddl, "${1}__${2}")
	const prefix = "CREATE TABLE IF NOT EXISTS "
	idx := strings.Index(qualified, prefix)
	if idx == -1 {
		return qualified
	}

	bodyEnd := strings.Index(qualified, "\nUNIQUE KEY(")
	if bodyEnd == -1 {
		return qualified
	}

	pkCols := "tenant_id, res_id"
	if km := reUniqueKey.FindStringSubmatch(qualified[bodyEnd:]); len(km) == 2 {
		pkCols = km[1]
	}
	pkClause := "PRIMARY KEY (" + pkCols + ")"

	headerAndCols := qualified[:bodyEnd]
	lines := strings.Split(headerAndCols, "\n")
	var kept []string
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "INDEX ") {
			continue
		}
		if trim == ")" {
			continue
		}
		kept = append(kept, line)
	}
	// Strip trailing comma only on the final retained column line before appending PRIMARY KEY
	if n := len(kept); n > 0 {
		t := strings.TrimRight(kept[n-1], " \t\r")
		if strings.HasSuffix(t, ",") {
			kept[n-1] = strings.TrimSuffix(t, ",")
		}
	}
	sqlBody := strings.Join(kept, "\n") + ",\n    " + pkClause + "\n);"
	sqlBody = reArrayType.ReplaceAllString(sqlBody, "TEXT")
	sqlBody = strings.ReplaceAll(sqlBody, "DATETIMEV2(6)", "TEXT")
	sqlBody = strings.ReplaceAll(sqlBody, "DATETIME(6)", "TEXT")
	sqlBody = strings.ReplaceAll(sqlBody, "DATEV2", "TEXT")
	sqlBody = reVarcharType.ReplaceAllString(sqlBody, "TEXT")
	sqlBody = strings.ReplaceAll(sqlBody, `DEFAULT "false"`, "DEFAULT 0")
	sqlBody = strings.ReplaceAll(sqlBody, `DEFAULT "true"`, "DEFAULT 1")
	sqlBody = reDefaultQuoted.ReplaceAllString(sqlBody, "DEFAULT '$1'")
	sqlBody = strings.ReplaceAll(sqlBody, "BOOLEAN", "INTEGER")
	sqlBody = strings.ReplaceAll(sqlBody, "DOUBLE", "REAL")
	sqlBody = strings.ReplaceAll(sqlBody, "BIGINT", "INTEGER")
	sqlBody = reIntType.ReplaceAllString(sqlBody, "INTEGER")
	sqlBody = reStringType.ReplaceAllString(sqlBody, "TEXT")
	return sqlBody
}

func translateDorisSQLForSQLite(rawSQL string) string {
	q := reQualifiedTbl.ReplaceAllString(rawSQL, "${1}__${2}")
	trimUpper := strings.ToUpper(strings.TrimLeft(q, " \t\r\n"))
	if strings.HasPrefix(trimUpper, "CREATE TABLE") {
		return translateCreateTableDDL(q)
	}
	if strings.HasPrefix(trimUpper, "INSERT INTO ") {
		q = "INSERT OR REPLACE INTO " + strings.TrimLeft(q, " \t\r\n")[len("INSERT INTO "):]
		q = strings.ReplaceAll(q, ", []", ", '[]'")
		q = strings.ReplaceAll(q, "([]", "('[]'")
		q = reArrayPlace.ReplaceAllString(q, "json_array($1)")
		return q
	}
	if strings.HasPrefix(trimUpper, "SELECT") {
		q = reSetVarComment.ReplaceAllString(q, "")
		q = reToJSONSelect.ReplaceAllString(q, "$1")
		q = reArrayContains.ReplaceAllString(q, "EXISTS (SELECT 1 FROM json_each($1) WHERE value = ?)")
		return q
	}
	return q
}

func translateDorisNamedValues(args []driver.NamedValue) []driver.NamedValue {
	if len(args) == 0 {
		return nil
	}
	out := make([]driver.NamedValue, len(args))
	for i, a := range args {
		out[i] = a
		if t, ok := a.Value.(time.Time); ok {
			out[i].Value = t.UTC().Format("2006-01-02T15:04:05.000000Z")
		}
	}
	return out
}

func (c *dorisSQLiteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	c.state.execLog[c.instance] = append(c.state.execLog[c.instance], recordedSQLOp{connID: c.connID, sql: query})
	trimmed := strings.TrimSpace(query)
	if strings.HasPrefix(strings.ToUpper(trimmed), "INSERT") && len(c.state.failInserts[c.instance]) > 0 {
		err := c.state.failInserts[c.instance][0]
		c.state.failInserts[c.instance] = c.state.failInserts[c.instance][1:]
		c.state.mu.Unlock()
		return nil, err
	}
	if m := reCreateDB.FindStringSubmatch(trimmed); len(m) == 2 {
		c.state.createdDBs[c.instance] = append(c.state.createdDBs[c.instance], m[1])
		c.state.mu.Unlock()
		return driver.RowsAffected(0), nil
	}
	if strings.HasPrefix(strings.ToUpper(trimmed), "SET ") {
		c.state.mu.Unlock()
		return driver.RowsAffected(0), nil
	}
	c.state.mu.Unlock()

	sqliteQuery := translateDorisSQLForSQLite(query)
	execer, ok := c.inner.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return execer.ExecContext(ctx, sqliteQuery, translateDorisNamedValues(args))
}

func (c *dorisSQLiteConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	c.state.execLog[c.instance] = append(c.state.execLog[c.instance], recordedSQLOp{connID: c.connID, sql: query})
	if hint := reSetVarComment.FindString(query); hint != "" {
		c.state.setVarHints[c.instance] = append(c.state.setVarHints[c.instance], strings.TrimSpace(hint))
	}
	c.state.mu.Unlock()

	sqliteQuery := translateDorisSQLForSQLite(query)
	queryer, ok := c.inner.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return queryer.QueryContext(ctx, sqliteQuery, translateDorisNamedValues(args))
}

func openTestDorisSQLiteDB(t *testing.T, instanceName string) (*sql.DB, string) {
	t.Helper()
	regDorisSQLiteOnce.Do(func() {
		boot, err := sql.Open("sqlite", ":memory:")
		require.NoError(t, err)
		sharedDorisSQLite.baseDriver = boot.Driver()
		require.NoError(t, boot.Close())
		sql.Register("doris_sqlite_test", &dorisSQLiteTestDriver{state: sharedDorisSQLite})
	})

	dbPath := filepath.Join(t.TempDir(), instanceName+".db")
	sqliteDSN := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath)

	sharedDorisSQLite.mu.Lock()
	sharedDorisSQLite.dsnByName[instanceName] = sqliteDSN
	sharedDorisSQLite.execLog[instanceName] = nil
	sharedDorisSQLite.setVarHints[instanceName] = nil
	sharedDorisSQLite.createdDBs[instanceName] = nil
	sharedDorisSQLite.failInserts[instanceName] = nil
	sharedDorisSQLite.mu.Unlock()

	db, err := sql.Open("doris_sqlite_test", instanceName)
	require.NoError(t, err)
	return db, sqliteDSN
}

func openReplicaOnSameSQLiteDB(t *testing.T, existingInstanceName, replicaInstanceName string) *sql.DB {
	t.Helper()
	sharedDorisSQLite.mu.Lock()
	targetDSN := sharedDorisSQLite.dsnByName[existingInstanceName]
	sharedDorisSQLite.dsnByName[replicaInstanceName] = targetDSN
	sharedDorisSQLite.execLog[replicaInstanceName] = nil
	sharedDorisSQLite.setVarHints[replicaInstanceName] = nil
	sharedDorisSQLite.mu.Unlock()

	db, err := sql.Open("doris_sqlite_test", replicaInstanceName)
	require.NoError(t, err)
	return db
}

func TestDorisDirectSQL_MultiReplicaStatelessParity(t *testing.T) {
	ctx := context.Background()
	dbA, _ := openTestDorisSQLiteDB(t, "multi_replica_shared")
	defer dbA.Close()
	dbB := openReplicaOnSameSQLiteDB(t, "multi_replica_shared", "multi_replica_b")
	defer dbB.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, dbA, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	locker := doris.NewMemoryRowLocker()
	nodeA := doris.New(
		dbA,
		doris.WithGroupCommit(doris.GroupCommitAsync),
		doris.WithRowLocker(locker),
		doris.WithResourceLimits(doris.ResourceLimits{
			WorkloadGroup:   "flint_api",
			ExecMemLimit:    536870912,
			CPUThreads:      4,
			QueryTimeoutSec: 15,
		}),
	)
	nodeB := doris.New(
		dbB,
		doris.WithGroupCommit(doris.GroupCommitSync),
		doris.WithRowLocker(locker),
	)
	assert.True(t, nodeA.DirectSQL())
	assert.NoError(t, nodeA.LoadFromDB(ctx)) // no-op in DirectSQL mode

	patProto, err := proto.Marshal(&patpb.Patient{
		Id: &dtpb.Id{Value: "p-doris-1"},
		Name: []*dtpb.HumanName{
			{
				Family: &dtpb.String{Value: "Nightingale"},
				Given:  []*dtpb.String{{Value: "Florence"}},
			},
		},
	})
	require.NoError(t, err)

	pat2Proto, err := proto.Marshal(&patpb.Patient{
		Id: &dtpb.Id{Value: "p-doris-2"},
		Name: []*dtpb.HumanName{
			{
				Family: &dtpb.String{Value: "Lovelace"},
				Given:  []*dtpb.String{{Value: "Ada"}},
			},
		},
	})
	require.NoError(t, err)

	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	obs1Proto, err := proto.Marshal(&obspb.Observation{
		Id: &dtpb.Id{Value: "obs-d-1"},
		Code: &dtpb.CodeableConcept{
			Coding: []*dtpb.Coding{{
				System: &dtpb.Uri{Value: "http://loinc.org"},
				Code:   &dtpb.Code{Value: "8480-6"},
			}},
		},
	})
	require.NoError(t, err)

	// 1. Write on Node A, read/vread/history/update on Node B (zero shared RAM!)
	rec1, err := nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-prod",
		ResType:       "Patient",
		ResID:         "p-doris-1",
		CreateOnly:    true,
		ResourceProto: patProto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "family", SpValue: "Nightingale"},
			},
			Tokens: []store.SpidxToken{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "identifier", SpSystem: "http://hospital.org/mrn", SpValue: "MRN-101"},
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "_tag", SpSystem: "http://flint.health/tag", SpValue: "vip"},
			},
			URIs: []store.SpidxURI{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "_profile", SpValue: "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, rec1.ResVersion)

	// Verify pinned-connection `SET group_commit = 'async_mode'` ran on the SAME connection as INSERT
	sharedDorisSQLite.mu.Lock()
	opsA := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog["multi_replica_shared"]...)
	sharedDorisSQLite.mu.Unlock()
	var sawPinnedGC bool
	for i := 1; i < len(opsA); i++ {
		if strings.HasPrefix(opsA[i].sql, "INSERT INTO fhir_resource") &&
			strings.Contains(opsA[i-1].sql, "SET group_commit = 'async_mode'") &&
			opsA[i].connID == opsA[i-1].connID {
			sawPinnedGC = true
			break
		}
	}
	assert.True(t, sawPinnedGC, "expected SET group_commit and INSERT to execute on identical pinned connection")

	// Node B sees CreateOnly conflict and reads exact record
	_, err = nodeB.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-prod",
		ResType:       "Patient",
		ResID:         "p-doris-1",
		CreateOnly:    true,
		ResourceProto: patProto,
	})
	require.ErrorIs(t, err, store.ErrResourceAlreadyExists)

	gotB, err := nodeB.ReadResourceWithMeta(ctx, "t-prod", "Patient", "p-doris-1")
	require.NoError(t, err)
	var wantB, actualB patpb.Patient
	require.NoError(t, proto.Unmarshal(patProto, &wantB))
	require.NoError(t, proto.Unmarshal(gotB.ResourceProto, &actualB))
	assert.True(t, proto.Equal(&wantB, &actualB))

	// Update on Node B with If-Match=1 -> version 2; Node A reads v1 and v2 + full history
	rec2, err := nodeB.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:        "t-prod",
		ResType:         "Patient",
		ResID:           "p-doris-1",
		ExpectedVersion: 1,
		ResourceProto:   pat2Proto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "family", SpValue: "Lovelace"},
			},
			Tokens: []store.SpidxToken{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "identifier", SpSystem: "http://hospital.org/mrn", SpValue: "MRN-101"},
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "_tag", SpSystem: "http://flint.health/tag", SpValue: "vip"},
			},
			URIs: []store.SpidxURI{
				{TenantID: "t-prod", ResType: "Patient", ResID: "p-doris-1", SpName: "_profile", SpValue: "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, rec2.ResVersion)

	v1, err := nodeA.ReadResourceVersion(ctx, "t-prod", "Patient", "p-doris-1", 1)
	require.NoError(t, err)
	var wantPat1, gotV1 patpb.Patient
	require.NoError(t, proto.Unmarshal(patProto, &wantPat1))
	require.NoError(t, proto.Unmarshal(v1.ResourceProto, &gotV1))
	assert.True(t, proto.Equal(&wantPat1, &gotV1))

	hist, histTotal, err := nodeA.ListResourceHistory(ctx, "t-prod", "Patient", "p-doris-1", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, histTotal)
	assert.Len(t, hist, 2)

	// 2. Write Batch on Node A, query/search/compartments/analytics on Node B
	require.NoError(t, nodeA.WriteBatch(ctx, []store.ResourceInput{
		{
			TenantID:      "t-prod",
			ResType:       "Observation",
			ResID:         "obs-d-1",
			ResourceProto: obs1Proto,
			SearchIndexes: &store.SearchIndexes{
				Tokens: []store.SpidxToken{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-1", SpName: "code", SpSystem: "http://loinc.org", SpValue: "8480-6"},
				},
				References: []store.SpidxReference{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-1", SpName: "patient", TargetType: "Patient", TargetID: "p-doris-1"},
				},
				Dates: []store.SpidxDate{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-1", SpName: "date", SpLow: now, SpHigh: now},
				},
				Quantities: []store.SpidxQuantity{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-1", SpName: "value-quantity", SpSystem: "http://unitsofmeasure.org", SpCode: "mm[Hg]", SpValue: 120.0},
				},
			},
		},
		{
			TenantID:      "t-prod",
			ResType:       "Observation",
			ResID:         "obs-d-2",
			ResourceProto: obs1Proto,
			SearchIndexes: &store.SearchIndexes{
				Tokens: []store.SpidxToken{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-2", SpName: "code", SpSystem: "http://loinc.org", SpValue: "8480-6"},
				},
				References: []store.SpidxReference{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-2", SpName: "patient", TargetType: "Patient", TargetID: "p-doris-1"},
				},
				Quantities: []store.SpidxQuantity{
					{TenantID: "t-prod", ResType: "Observation", ResID: "obs-d-2", SpName: "value-quantity", SpSystem: "http://unitsofmeasure.org", SpCode: "mm[Hg]", SpValue: 140.0},
				},
			},
		},
	}))

	// Node B Searches: inverted index pushdown + :exact + :contains + _include + :identifier
	srExact, err := nodeB.Search(ctx, store.SearchParams{
		TenantID: "t-prod",
		ResType:  "Patient",
		Strings:  map[string]string{"family:exact": "lovelace"},
		Tokens:   map[string]string{"identifier": "http://hospital.org/mrn|MRN-101"},
		URIs:     map[string]string{"_profile": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, srExact.Total)
	assert.Equal(t, "p-doris-1", srExact.Matches[0].ResID)

	srObs, err := nodeB.Search(ctx, store.SearchParams{
		TenantID:   "t-prod",
		ResType:    "Observation",
		References: map[string]string{"patient:identifier": "http://hospital.org/mrn|MRN-101"},
		Includes:   []store.IncludeParam{{SourceType: "Observation", ParamName: "patient"}},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, srObs.Total)
	assert.Len(t, srObs.Includes, 1)

	// Node A Search confirms SET_VAR hint was injected on SELECT and NEVER on INSERT/DELETE
	_, err = nodeA.Search(ctx, store.SearchParams{
		TenantID: "t-prod",
		ResType:  "Patient",
		Strings:  map[string]string{"family": "Love"},
	})
	require.NoError(t, err)
	sharedDorisSQLite.mu.Lock()
	hintsA := append([]string(nil), sharedDorisSQLite.setVarHints["multi_replica_shared"]...)
	opsAfter := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog["multi_replica_shared"]...)
	sharedDorisSQLite.mu.Unlock()
	assert.NotEmpty(t, hintsA)
	for _, h := range hintsA {
		assert.Contains(t, h, "SET_VAR(workload_group='flint_api', exec_mem_limit=536870912, parallel_pipeline_task_num=4, query_timeout=15)")
	}
	for _, op := range opsAfter {
		if strings.HasPrefix(strings.TrimSpace(op.sql), "INSERT") || strings.HasPrefix(strings.TrimSpace(op.sql), "DELETE") {
			assert.NotContains(t, op.sql, "SET_VAR", "SET_VAR hint must never be injected into %s", op.sql)
		}
	}

	// Analytics & Compartments on Node B
	stats, err := nodeB.EvaluateObservationStats(ctx, store.ObservationStatsParams{
		TenantID:  "t-prod",
		PatientID: "p-doris-1",
		Code:      "8480-6",
	})
	require.NoError(t, err)
	require.Len(t, stats.Series, 1)
	assert.InDelta(t, 130.0, stats.Series[0].Average, 0.001)

	counts, err := nodeB.EvaluateCohortCounts(ctx, "t-prod", nil)
	require.NoError(t, err)
	assert.Equal(t, 1, counts["Patient"])
	assert.Equal(t, 2, counts["Observation"])

	exported, err := nodeB.ExportResources(ctx, store.ExportParams{
		TenantID:      "t-prod",
		PatientID:     "p-doris-1",
		ResourceTypes: []string{"Observation"},
	})
	require.NoError(t, err)
	assert.Len(t, exported, 2)

	patEv, err := nodeB.PatientEverything(ctx, store.PatientEverythingParams{TenantID: "t-prod", PatientID: "p-doris-1"})
	require.NoError(t, err)
	assert.Equal(t, 3, patEv.Total)

	belongs, err := nodeB.BelongsToPatientCompartment(ctx, "t-prod", "Observation", "obs-d-1", "p-doris-1")
	require.NoError(t, err)
	assert.True(t, belongs)

	candidates, err := nodeB.SearchPatientMatchCandidates(ctx, store.PatientMatchCandidateParams{TenantID: "t-prod"})
	require.NoError(t, err)
	assert.Len(t, candidates, 1)

	graphRes, err := nodeB.ResourceGraph(ctx, store.ResourceGraphParams{TenantID: "t-prod", ResourceType: "Patient", ResourceID: "p-doris-1"})
	require.NoError(t, err)
	assert.Equal(t, 3, graphRes.Total)

	metaRes, err := nodeB.AggregateMeta(ctx, "t-prod", "")
	require.NoError(t, err)
	assert.Contains(t, metaRes.Profiles, "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient")

	// 3. Transaction Bundle Commit & Compensating Rollback across Node A & Node B
	_, err = nodeA.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{
			OpType: store.BundleOpWrite,
			Method: "PUT",
			Input: store.ResourceInput{
				TenantID:      "t-prod",
				ResType:       "Patient",
				ResID:         "p-doris-1",
				ResourceProto: patProto,
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-prod",
				ResType:       "Patient",
				ResID:         "p-tx-temp",
				ResourceProto: pat2Proto,
				CreateOnly:    true,
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "PUT",
			Input: store.ResourceInput{
				TenantID:        "t-prod",
				ResType:         "Patient",
				ResID:           "p-doris-1",
				ResourceProto:   patProto,
				ExpectedVersion: 99, // triggers rollback!
			},
		},
	})
	require.ErrorIs(t, err, store.ErrVersionConflict)

	// Verify Node B sees p-doris-1 rolled back to v2 and p-tx-temp completely removed
	afterRB, err := nodeB.ReadResourceWithMeta(ctx, "t-prod", "Patient", "p-doris-1")
	require.NoError(t, err)
	assert.Equal(t, 2, afterRB.ResVersion)
	_, err = nodeB.ReadResourceWithMeta(ctx, "t-prod", "Patient", "p-tx-temp")
	require.ErrorIs(t, err, store.ErrNotFound)

	// Reindex & Expunge & Purge across nodes
	reidx, err := nodeB.Reindex(ctx, store.ReindexParams{
		TenantID: "t-prod",
		Extractors: map[string]store.IndexExtractorFunc{
			"Patient": func(tenantID, resID string, _ []byte) (*store.SearchIndexes, error) {
				return &store.SearchIndexes{
					Strings: []store.SpidxString{{TenantID: tenantID, ResType: "Patient", ResID: resID, SpName: "family", SpValue: "Reindexed"}},
				}, nil
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, reidx.ReindexedResources)

	srReidx, err := nodeA.Search(ctx, store.SearchParams{
		TenantID: "t-prod",
		ResType:  "Patient",
		Strings:  map[string]string{"family:exact": "reindexed"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, srReidx.Total)

	// 4. AuditEvent (with Track A metadata), ExportJob, ClusterSecret, ClusterState, OAuth2, Nonce across Node A <-> Node B
	require.NoError(t, nodeA.WriteAuditEvent(ctx, store.AuditRecord{
		TenantID:            "t-prod",
		AuditID:             "aud-direct-1",
		Action:              "C",
		SubtypeCode:         "create",
		Outcome:             "0",
		AgentSubject:        "svc-azra",
		AgentIssuer:         "https://idp.azra.health",
		ActorSubject:        "dr-smith",
		ActorIssuer:         "https://sso.azra.health",
		OperatorCrossTenant: true,
		RequestID:           "req-999",
		EntityType:          "Patient",
		EntityID:            "p-doris-1",
	}))
	audB, err := nodeB.ReadAuditEvent(ctx, "t-prod", "aud-direct-1")
	require.NoError(t, err)
	assert.Equal(t, "dr-smith", audB.ActorSubject)
	assert.Equal(t, "req-999", audB.RequestID)
	assert.True(t, audB.OperatorCrossTenant)

	audList, audTot, err := nodeB.QueryAuditEvents(ctx, store.AuditQueryParams{TenantID: "t-prod", Action: "C"})
	require.NoError(t, err)
	assert.Equal(t, 1, audTot)
	require.Len(t, audList, 1)

	require.NoError(t, nodeA.SaveExportJob(ctx, store.ExportJobRecord{
		ID:         "job-direct-1",
		TenantID:   "t-prod",
		PatientID:  "p-doris-1",
		TypesOrder: []string{"Patient", "Observation"},
		Counts:     map[string]int{"Patient": 1, "Observation": 2},
		Files:      map[string][]byte{"Patient": []byte(`{"resourceType":"Patient"}`)},
	}))
	jobB, err := nodeB.GetExportJob(ctx, "t-prod", "job-direct-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"Patient", "Observation"}, jobB.TypesOrder)
	assert.Equal(t, 2, jobB.Counts["Observation"])
	delJob, err := nodeA.DeleteExportJob(ctx, "t-prod", "job-direct-1")
	require.NoError(t, err)
	assert.True(t, delJob)

	secA, err := nodeA.GetOrCreateClusterSecret(ctx, "signing-key", func() ([]byte, error) {
		return []byte("secret-bytes-123"), nil
	})
	require.NoError(t, err)
	secB, err := nodeB.GetOrCreateClusterSecret(ctx, "signing-key", func() ([]byte, error) {
		return []byte("should-never-overwrite"), nil
	})
	require.NoError(t, err)
	assert.Equal(t, secA, secB)

	// ClusterState CAS across replicas
	cs1, swapped, err := nodeA.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace:    "idemp",
		Key:          "k1",
		TenantID:     "t-prod",
		SecondaryKey: "sec-k1",
		Value:        []byte("v1"),
	})
	require.NoError(t, err)
	assert.True(t, swapped)
	assert.Equal(t, int64(1), cs1.Version)

	_, swappedDup, err := nodeB.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: "idemp",
		Key:       "k1",
		Value:     []byte("dup"),
	})
	require.NoError(t, err)
	assert.False(t, swappedDup)

	cs2, swapped2, err := nodeB.CompareAndSwapClusterState(ctx, 1, store.ClusterStateRecord{
		Namespace: "idemp",
		Key:       "k1",
		TenantID:  "t-prod",
		Value:     []byte("v2"),
	})
	require.NoError(t, err)
	assert.True(t, swapped2)
	assert.Equal(t, int64(2), cs2.Version)

	listed, err := nodeA.ListClusterStates(ctx, "idemp", "t-prod")
	require.NoError(t, err)
	assert.Len(t, listed, 1)

	consumedCS, ok, err := nodeB.ConsumeClusterState(ctx, "idemp", "k1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []byte("v2"), consumedCS.Value)

	// OAuth2 + Nonce across replicas
	require.NoError(t, nodeA.SaveAuthCode(ctx, "ac-99", store.OAuthAuthCodeRecord{
		ClientID:  "client-a",
		TenantID:  "t-prod",
		ExpiresAt: time.Now().UTC().Add(time.Minute),
	}))
	acB, ok, err := nodeB.ConsumeAuthCode(ctx, "ac-99")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "client-a", acB.ClientID)
	_, ok, err = nodeA.ConsumeAuthCode(ctx, "ac-99")
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, nodeA.SaveRefreshToken(ctx, "rt-99", store.OAuthRefreshTokenRecord{
		Subject:   "user-a",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}))
	rtPeek, ok, err := nodeB.PeekRefreshToken(ctx, "rt-99")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "user-a", rtPeek.Subject)
	require.NoError(t, nodeB.RevokeToken(ctx, "rt-99", time.Hour))
	revoked, err := nodeA.IsTokenRevoked(ctx, "rt-99")
	require.NoError(t, err)
	assert.True(t, revoked)

	claimed1, err := nodeA.ClaimNonce(ctx, "jti-abc", time.Minute)
	require.NoError(t, err)
	assert.True(t, claimed1)
	claimed2, err := nodeB.ClaimNonce(ctx, "jti-abc", time.Minute)
	require.NoError(t, err)
	assert.False(t, claimed2)

	// Purge soft + Expunge across replicas
	purged, err := nodeA.PurgePatientCompartment(ctx, "t-prod", "p-doris-1", false)
	require.NoError(t, err)
	assert.Len(t, purged, 3)

	expCount, err := nodeB.ExpungeResources(ctx, store.ExpungeParams{TenantID: "t-prod", ExpungeDeletedResources: true})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, expCount, 3)
}

func TestDorisDirectSQL_TenantDatabaseIsolationAndZeroBleed(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "tenant_db_iso")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		Database:        "flint_cluster",
		TenantIsolation: doris.TenantIsolationDatabase,
		ReplicationNum:  1,
	}))

	ds := doris.New(
		db,
		doris.WithDatabase("flint_cluster"),
		doris.WithTenantIsolation(doris.TenantIsolationDatabase),
		doris.WithAutoProvision(true),
		doris.WithReplicationNum(1),
		doris.WithRowLocker(doris.NewMemoryRowLocker()),
	)
	assert.Equal(t, doris.TenantIsolationDatabase, ds.TenantIsolation())

	mayoProto, err := proto.Marshal(&patpb.Patient{
		Id:   &dtpb.Id{Value: "pat-shared-id"},
		Name: []*dtpb.HumanName{{Family: &dtpb.String{Value: "MayoFamily"}}},
	})
	require.NoError(t, err)
	cedarsProto, err := proto.Marshal(&patpb.Patient{
		Id:   &dtpb.Id{Value: "pat-shared-id"},
		Name: []*dtpb.HumanName{{Family: &dtpb.String{Value: "CedarsFamily"}}},
	})
	require.NoError(t, err)

	require.NoError(t, ds.WriteResource(ctx, store.ResourceInput{
		TenantID:      "mayo-clinic",
		ResType:       "Patient",
		ResID:         "pat-shared-id",
		ResourceProto: mayoProto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{{TenantID: "mayo-clinic", ResType: "Patient", ResID: "pat-shared-id", SpName: "family", SpValue: "MayoFamily"}},
		},
	}))
	require.NoError(t, ds.WriteResource(ctx, store.ResourceInput{
		TenantID:      "cedars-sinai",
		ResType:       "Patient",
		ResID:         "pat-shared-id",
		ResourceProto: cedarsProto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{{TenantID: "cedars-sinai", ResType: "Patient", ResID: "pat-shared-id", SpName: "family", SpValue: "CedarsFamily"}},
		},
	}))

	mayoRec, err := ds.ReadResourceWithMeta(ctx, "mayo-clinic", "Patient", "pat-shared-id")
	require.NoError(t, err)
	var mayoDecoded patpb.Patient
	require.NoError(t, proto.Unmarshal(mayoRec.ResourceProto, &mayoDecoded))
	assert.Equal(t, "MayoFamily", mayoDecoded.GetName()[0].GetFamily().GetValue())

	cedarsRec, err := ds.ReadResourceWithMeta(ctx, "cedars-sinai", "Patient", "pat-shared-id")
	require.NoError(t, err)
	var cedarsDecoded patpb.Patient
	require.NoError(t, proto.Unmarshal(cedarsRec.ResourceProto, &cedarsDecoded))
	assert.Equal(t, "CedarsFamily", cedarsDecoded.GetName()[0].GetFamily().GetValue())

	// Search must strictly isolate to each tenant_<slug> database
	srMayo, err := ds.Search(ctx, store.SearchParams{TenantID: "mayo-clinic", ResType: "Patient"})
	require.NoError(t, err)
	assert.Equal(t, 1, srMayo.Total)
	var srDecoded patpb.Patient
	require.NoError(t, proto.Unmarshal(srMayo.Matches[0].ResourceProto, &srDecoded))
	assert.Equal(t, "MayoFamily", srDecoded.GetName()[0].GetFamily().GetValue())

	// Cluster state must remain in flint_cluster
	_, err = ds.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: "tenants",
		Key:       "global-cfg",
		Value:     []byte("ok"),
	})
	require.NoError(t, err)
	gotCS, ok, err := ds.GetClusterState(ctx, "tenants", "global-cfg")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []byte("ok"), gotCS.Value)

	// Verify physically separate CREATE DATABASE statements & qualified table SQL
	sharedDorisSQLite.mu.Lock()
	createdDBs := append([]string(nil), sharedDorisSQLite.createdDBs["tenant_db_iso"]...)
	ops := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog["tenant_db_iso"]...)
	sharedDorisSQLite.mu.Unlock()

	assert.Contains(t, createdDBs, "flint_cluster")
	assert.Contains(t, createdDBs, "tenant_mayo_clinic")
	assert.Contains(t, createdDBs, "tenant_cedars_sinai")
	var sawQualifiedMayo, sawQualifiedCluster bool
	for _, op := range ops {
		if strings.Contains(op.sql, "`tenant_mayo_clinic`.`fhir_patient`") {
			sawQualifiedMayo = true
		}
		if strings.Contains(op.sql, "`flint_cluster`.`fhir_cluster_state`") {
			sawQualifiedCluster = true
		}
	}
	assert.True(t, sawQualifiedMayo)
	assert.True(t, sawQualifiedCluster)

	// Invalid tenant slug is rejected
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID: "bad slug!",
		ResType:  "Patient",
		ResID:    "p1",
	})
	require.ErrorContains(t, err, "invalid doris tenant slug")
}

func TestDorisDirectSQL_FullCoverageAndConditionalOps(t *testing.T) {
	ctx := context.Background()
	dbA, _ := openTestDorisSQLiteDB(t, "full_cov_a")
	defer dbA.Close()
	dbB := openReplicaOnSameSQLiteDB(t, "full_cov_a", "full_cov_b")
	defer dbB.Close()

	require.NoError(t, doris.RunMigrations(ctx, dbA))

	locker := doris.NewMemoryRowLocker()
	nodeA := doris.New(
		dbA,
		doris.WithRowLocker(locker),
		doris.WithLockTTL(5*time.Second),
		doris.WithDirectSQL(true),
		doris.WithSessionGroupCommitConfigured(true),
	)
	nodeB := doris.New(
		dbB,
		doris.WithRowLocker(locker),
		doris.WithLockTTL(5*time.Second),
	)
	assert.Empty(t, nodeA.ResourceLimits())

	baseTime := time.Now().UTC()

	// Seed Patient, Encounter, Observation, Practitioner, and Group across replicas
	_, err := nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Practitioner",
		ResID:         "prac-1",
		ResourceProto: marshalValidTestProto(t, "Practitioner", "prac-1"),
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{{TenantID: "t-cov", ResType: "Practitioner", ResID: "prac-1", SpName: "family", SpValue: "House"}},
		},
	})
	require.NoError(t, err)

	_, err = nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Patient",
		ResID:         "pat-1",
		ResourceProto: marshalValidTestProto(t, "Patient", "pat-1"),
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-1", SpName: "family", SpValue: "curie"}},
			Tokens:  []store.SpidxToken{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-1", SpName: "gender", SpValue: "female"}},
			URIs:    []store.SpidxURI{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-1", SpName: "_profile", SpValue: "http://example.org/ig/base/Patient"}},
		},
	})
	require.NoError(t, err)

	_, err = nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Patient",
		ResID:         "pat-2",
		ResourceProto: marshalValidTestProto(t, "Patient", "pat-2"),
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-2", SpName: "family", SpValue: "darwin"}},
			Tokens:  []store.SpidxToken{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-2", SpName: "gender", SpValue: "male"}},
		},
	})
	require.NoError(t, err)

	_, err = nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Encounter",
		ResID:         "enc-1",
		ResourceProto: marshalValidTestProto(t, "Encounter", "enc-1"),
		SearchIndexes: &store.SearchIndexes{
			References: []store.SpidxReference{
				{TenantID: "t-cov", ResType: "Encounter", ResID: "enc-1", SpName: "patient", TargetType: "Patient", TargetID: "pat-1"},
				{TenantID: "t-cov", ResType: "Encounter", ResID: "enc-1", SpName: "participant", TargetType: "Practitioner", TargetID: "prac-1"},
			},
		},
	})
	require.NoError(t, err)

	_, err = nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Observation",
		ResID:         "obs-cov-1",
		ResourceProto: marshalValidTestProto(t, "Observation", "obs-cov-1"),
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{
				{TenantID: "t-cov", ResType: "Observation", ResID: "obs-cov-1", SpName: "code", SpSystem: "http://loinc.org", SpValue: "29463-7"},
			},
			References: []store.SpidxReference{
				{TenantID: "t-cov", ResType: "Observation", ResID: "obs-cov-1", SpName: "patient", TargetType: "Patient", TargetID: "pat-1"},
				{TenantID: "t-cov", ResType: "Observation", ResID: "obs-cov-1", SpName: "encounter", TargetType: "Encounter", TargetID: "enc-1"},
			},
			Dates: []store.SpidxDate{
				{TenantID: "t-cov", ResType: "Observation", ResID: "obs-cov-1", SpName: "date", SpLow: baseTime, SpHigh: baseTime},
			},
			Quantities: []store.SpidxQuantity{
				{TenantID: "t-cov", ResType: "Observation", ResID: "obs-cov-1", SpName: "value-quantity", SpSystem: "http://unitsofmeasure.org", SpCode: "kg", SpValue: 68.5},
			},
		},
	})
	require.NoError(t, err)

	_, err = nodeA.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Group",
		ResID:         "grp-1",
		ResourceProto: marshalValidTestProto(t, "Group", "grp-1"),
	})
	require.NoError(t, err)

	// EncounterEverything & GroupEverything on Node B
	encEv, err := nodeB.EncounterEverything(ctx, store.EncounterEverythingParams{TenantID: "t-cov", EncounterID: "enc-1"})
	require.NoError(t, err)
	assert.Equal(t, 4, encEv.Total) // Encounter + Patient + Practitioner + Observation

	grpAll, err := nodeB.GroupEverything(ctx, store.GroupEverythingParams{TenantID: "t-cov", GroupID: "grp-1", AllPatients: true})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, grpAll.Total, 5)

	grpSubset, err := nodeB.GroupEverything(ctx, store.GroupEverythingParams{
		TenantID:   "t-cov",
		GroupID:    "grp-1",
		PatientIDs: []string{"pat-1"},
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, grpSubset.Total, 3)

	// Search filters, modifiers, _revinclude, _sort, _summary=count, pagination on Node B
	srComplex, err := nodeB.Search(ctx, store.SearchParams{
		TenantID:      "t-cov",
		ResTypes:      []string{"Patient"},
		ID:            "Patient/pat-1,Patient/pat-2",
		StringFilters: map[string][]string{"family": {"cur"}},
		TokenFilters:  map[string][]string{"gender:not": {"male"}},
		URIFilters:    map[string][]string{"_profile:below": {"http://example.org/ig/"}},
		RevIncludes:   []store.IncludeParam{{SourceType: "Observation", ParamName: "patient"}},
		Sort:          []store.SortSpec{{Param: "_lastUpdated", Desc: true}},
		Count:         10,
		Offset:        0,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, srComplex.Total)
	assert.Equal(t, "pat-1", srComplex.Matches[0].ResID)
	assert.Len(t, srComplex.Includes, 1)

	srCount, err := nodeB.Search(ctx, store.SearchParams{
		TenantID: "t-cov",
		ResType:  "Patient",
		Summary:  "count",
	})
	require.NoError(t, err)
	assert.Equal(t, 2, srCount.Total)
	assert.Empty(t, srCount.Matches)

	srOffsetPast, err := nodeB.Search(ctx, store.SearchParams{
		TenantID: "t-cov",
		ResType:  "Patient",
		Offset:   50,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, srOffsetPast.Total)
	assert.Empty(t, srOffsetPast.Matches)

	// ConditionalCreate / Update / Delete on Node A & Node B
	existingRec, created, err := nodeB.ConditionalCreateResource(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Patient",
		ResID:         "pat-new-cond",
		ResourceProto: marshalValidTestProto(t, "Patient", "pat-new-cond"),
	}, store.SearchParams{
		TenantID: "t-cov", ResType: "Patient", Tokens: map[string]string{"gender": "female"},
	})
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, "pat-1", existingRec.ResID)

	createdRec, created, err := nodeA.ConditionalCreateResource(ctx, store.ResourceInput{
		TenantID:      "t-cov",
		ResType:       "Patient",
		ResID:         "pat-new-cond",
		ResourceProto: marshalValidTestProto(t, "Patient", "pat-new-cond"),
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{{TenantID: "t-cov", ResType: "Patient", ResID: "pat-new-cond", SpName: "gender", SpValue: "other"}},
		},
	}, store.SearchParams{
		TenantID: "t-cov", ResType: "Patient", ID: "pat-new-cond",
	})
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, 1, createdRec.ResVersion)

	updCond, err := nodeB.ConditionalUpdateResource(ctx, "t-cov", "Patient", store.SearchParams{
		TenantID: "t-cov", ResType: "Patient", ID: "pat-new-cond",
	}, func(matchedID string, isExisting bool) (store.ResourceInput, error) {
		assert.True(t, isExisting)
		return store.ResourceInput{TenantID: "t-cov", ResType: "Patient", ResID: matchedID, ResourceProto: marshalValidTestProto(t, "Patient", matchedID)}, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 2, updCond.ResVersion)

	// Delete paths: ExpectedVersion mismatch, match -> vread tombstone (ErrResourceDeleted), idempotent delete, non-existent
	_, err = nodeA.DeleteResourceWithExpectedVersion(ctx, "t-cov", "Patient", "pat-new-cond", 99)
	require.ErrorIs(t, err, store.ErrVersionConflict)

	delCond, err := nodeB.ConditionalDeleteResource(ctx, "t-cov", "Patient", store.SearchParams{
		TenantID: "t-cov", ResType: "Patient", ID: "pat-new-cond",
	}, func(matchedID string) error {
		assert.Equal(t, "pat-new-cond", matchedID)
		return nil
	})
	require.NoError(t, err)
	require.NotNil(t, delCond)
	assert.True(t, delCond.IsDeleted)

	_, err = nodeA.ReadResourceVersion(ctx, "t-cov", "Patient", "pat-new-cond", delCond.ResVersion)
	require.ErrorIs(t, err, store.ErrResourceDeleted)
	require.NoError(t, nodeA.DeleteResource(ctx, "t-cov", "Patient", "pat-new-cond"))
	require.NoError(t, nodeA.DeleteResource(ctx, "t-cov", "Patient", "does-not-exist"))

	// Conditional DELETE expectedVersion on 0 match fails ErrVersionConflict
	_, err = nodeA.ConditionalDeleteResource(ctx, "t-cov", "Patient", store.SearchParams{
		TenantID: "t-cov", ResType: "Patient", ID: "does-not-exist", ExpectedVersion: 1,
	}, nil)
	require.ErrorIs(t, err, store.ErrVersionConflict)

	// ExecuteTransactionBundle with conditional POST, conditional PUT, conditional DELETE + rollback after delete
	txOK, err := nodeA.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{
			OpType:      store.BundleOpWrite,
			Method:      "POST",
			Input:       store.ResourceInput{TenantID: "t-cov", ResType: "Patient", ResID: "pat-tx-new", ResourceProto: marshalValidTestProto(t, "Patient", "pat-tx-new")},
			IfNoneExist: &store.SearchParams{TenantID: "t-cov", ResType: "Patient", ID: "pat-tx-new"},
		},
		{
			OpType:            store.BundleOpWrite,
			Method:            "PUT",
			Input:             store.ResourceInput{TenantID: "t-cov", ResType: "Patient"},
			ConditionalParams: &store.SearchParams{TenantID: "t-cov", ResType: "Patient", ID: "pat-tx-new"},
			BuildWriteInput: func(matchedID string, _ bool) (store.ResourceInput, error) {
				return store.ResourceInput{TenantID: "t-cov", ResType: "Patient", ResID: matchedID, ResourceProto: marshalValidTestProto(t, "Patient", matchedID)}, nil
			},
		},
		{
			OpType:            store.BundleOpDelete,
			Method:            "DELETE",
			Input:             store.ResourceInput{TenantID: "t-cov", ResType: "Patient"},
			ConditionalParams: &store.SearchParams{TenantID: "t-cov", ResType: "Patient", ID: "pat-tx-new"},
			VerifyDeleteMatch: func(_ string) error { return nil },
		},
	})
	require.NoError(t, err)
	require.Len(t, txOK, 3)

	// System-level ListHistoryWithParams with Since & Offset
	sincePast := time.Now().UTC().Add(-time.Hour)
	sysHist, sysHistTot, err := nodeB.ListHistoryWithParams(ctx, store.HistoryParams{
		TenantID: "t-cov",
		Since:    &sincePast,
		Limit:    10,
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, sysHistTot, 6)
	assert.NotEmpty(t, sysHist)

	histPast, _, err := nodeB.ListHistoryWithParams(ctx, store.HistoryParams{TenantID: "t-cov", Offset: 1000})
	require.NoError(t, err)
	assert.Empty(t, histPast)

	// Expunge previous versions on pat-tx-new
	expPrev, err := nodeA.ExpungeResources(ctx, store.ExpungeParams{
		TenantID:                "t-cov",
		ResType:                 "Patient",
		ResID:                   "pat-tx-new",
		ExpungePreviousVersions: true,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, expPrev)

	// Analytics: EvaluateObservationStats with System/Start/End, EvaluateCohortCounts filtered, StreamAnalyticalExport Since/Until
	obsStats, err := nodeB.EvaluateObservationStats(ctx, store.ObservationStatsParams{
		TenantID: "t-cov",
		Code:     "29463-7",
		System:   "http://loinc.org",
		Start:    &sincePast,
	})
	require.NoError(t, err)
	require.Len(t, obsStats.Series, 1)
	assert.InDelta(t, 68.5, obsStats.Series[0].Median, 0.001)

	filtCounts, err := nodeB.EvaluateCohortCounts(ctx, "t-cov", []string{"Observation"})
	require.NoError(t, err)
	assert.Equal(t, 1, filtCounts["Observation"])

	untilFuture := time.Now().UTC().Add(time.Minute)
	expFiltered, err := nodeA.ExportResources(ctx, store.ExportParams{
		TenantID:      "t-cov",
		PatientIDs:    []string{"Patient/pat-1"},
		ResourceTypes: []string{"Observation"},
		Since:         &sincePast,
		Until:         &untilFuture,
	})
	require.NoError(t, err)
	assert.Len(t, expFiltered, 1)

	// QueryAuditEvents full filter pushdown
	require.NoError(t, nodeA.WriteAuditEvent(ctx, store.AuditRecord{
		TenantID:     "t-cov",
		AuditID:      "aud-cov-1",
		Action:       "R",
		SubtypeCode:  "search-type",
		Outcome:      "0",
		AgentSubject: "alice",
		AgentPatient: "pat-1",
		EntityType:   "Observation",
		EntityID:     "obs-cov-1",
	}))
	audRes, audTot, err := nodeB.QueryAuditEvents(ctx, store.AuditQueryParams{
		TenantID:     "t-cov",
		Action:       "R",
		SubtypeCode:  "search-type",
		Outcome:      "0",
		AgentSubject: "alice",
		AgentPatient: "pat-1",
		EntityType:   "Observation",
		EntityID:     "obs-cov-1",
	})
	require.NoError(t, err)
	assert.Equal(t, 1, audTot)
	require.Len(t, audRes, 1)

	// ClusterState Secondary + DeleteClusterState + ConsumeRefreshToken
	_, err = nodeA.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace:    "launch",
		Key:          "l-1",
		TenantID:     "t-cov",
		SecondaryKey: "ctx-abc",
		Value:        []byte("payload"),
	})
	require.NoError(t, err)
	bySec, ok, err := nodeB.GetClusterStateBySecondary(ctx, "launch", "ctx-abc")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "l-1", bySec.Key)

	deletedCS, err := nodeA.DeleteClusterState(ctx, "launch", "l-1")
	require.NoError(t, err)
	assert.True(t, deletedCS)
	deletedCS2, err := nodeB.DeleteClusterState(ctx, "launch", "l-1")
	require.NoError(t, err)
	assert.False(t, deletedCS2)

	require.NoError(t, nodeA.SaveRefreshToken(ctx, "rt-consume", store.OAuthRefreshTokenRecord{
		Subject:   "user-consume",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}))
	rtRec, ok, err := nodeB.ConsumeRefreshToken(ctx, "rt-consume")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "user-consume", rtRec.Subject)
	_, ok, err = nodeA.ConsumeRefreshToken(ctx, "rt-consume")
	require.NoError(t, err)
	assert.False(t, ok)

	// Hard PurgePatientCompartment on pat-1
	hardPurged, err := nodeA.PurgePatientCompartment(ctx, "t-cov", "pat-1", true)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(hardPurged), 3)
	_, err = nodeB.ReadResourceWithMeta(ctx, "t-cov", "Observation", "obs-cov-1")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestDirectSQL_SearchPushdowns(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "search_pushdowns")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))
	require.True(t, ds.DirectSQL())

	pat1Proto, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "pat-push-1"}})
	require.NoError(t, err)
	pat2Proto, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: "pat-push-2"}})
	require.NoError(t, err)
	obs1Proto, err := proto.Marshal(&obspb.Observation{Id: &dtpb.Id{Value: "obs-push-1"}})
	require.NoError(t, err)
	obs2Proto, err := proto.Marshal(&obspb.Observation{Id: &dtpb.Id{Value: "obs-push-2"}})
	require.NoError(t, err)

	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-push",
		ResType:       "Patient",
		ResID:         "pat-push-1",
		CreateOnly:    true,
		ResourceProto: pat1Proto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "family", SpValue: "Nightingale"},
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "given", SpValue: "Florence"},
			},
			Tokens: []store.SpidxToken{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "gender", SpSystem: "http://hl7.org/fhir/administrative-gender", SpValue: "female"},
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "identifier:of-type", SpSystem: "http://terminology.hl7.org/CodeSystem/v2-0203|MR", SpValue: "MRN-1"},
			},
			URIs: []store.SpidxURI{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "_profile", SpValue: "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-1", SpName: "_profile", SpValue: "http://example.org/StructureDefinition/vip-patient"},
			},
		},
	})
	require.NoError(t, err)

	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-push",
		ResType:       "Patient",
		ResID:         "pat-push-2",
		CreateOnly:    true,
		ResourceProto: pat2Proto,
		SearchIndexes: &store.SearchIndexes{
			Strings: []store.SpidxString{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-2", SpName: "family", SpValue: "Nightingale"},
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-2", SpName: "given", SpValue: "Clara"},
			},
			Tokens: []store.SpidxToken{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-2", SpName: "gender", SpSystem: "http://hl7.org/fhir/administrative-gender", SpValue: "other"},
			},
			URIs: []store.SpidxURI{
				{TenantID: "t-push", ResType: "Patient", ResID: "pat-push-2", SpName: "_profile", SpValue: "http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"},
			},
		},
	})
	require.NoError(t, err)

	obs1Rec, err := ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-push",
		ResType:       "Observation",
		ResID:         "obs-push-1",
		CreateOnly:    true,
		ResourceProto: obs1Proto,
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "code", SpSystem: "http://loinc.org", SpValue: "8867-4"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "status", SpValue: "final"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "category", SpSystem: "http://terminology.hl7.org/CodeSystem/observation-category", SpValue: "vital-signs"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "category", SpSystem: "http://example.org/cat", SpValue: "triage"},
			},
			References: []store.SpidxReference{
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "subject", TargetType: "Patient", TargetID: "pat-push-1"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-1", SpName: "performer", TargetType: "Practitioner", TargetID: "prac-1"},
			},
		},
	})
	require.NoError(t, err)

	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-push",
		ResType:       "Observation",
		ResID:         "obs-push-2",
		CreateOnly:    true,
		ResourceProto: obs2Proto,
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-2", SpName: "code", SpSystem: "http://snomed.info/sct", SpValue: "8867-4"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-2", SpName: "status", SpValue: "preliminary"},
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-2", SpName: "category", SpSystem: "http://terminology.hl7.org/CodeSystem/observation-category", SpValue: "vital-signs"},
			},
			References: []store.SpidxReference{
				{TenantID: "t-push", ResType: "Observation", ResID: "obs-push-2", SpName: "subject", TargetType: "Patient", TargetID: "pat-push-1"},
			},
		},
	})
	require.NoError(t, err)

	lastSQL := func(prevLen int) (string, int) {
		stmts := ds.ExecutedStatements()
		require.Greater(t, len(stmts), prevLen)
		return stmts[len(stmts)-1], len(stmts)
	}
	prevLen := len(ds.ExecutedStatements())

	// 1. Bare token searches + enum upper/lower case
	sr, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		Tokens:   map[string]string{"code": "8867-4"},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, sr.Total)
	sqlStmt, prevLen := lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "array_contains(code_tokens, ?)")

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Patient",
		Tokens:   map[string]string{"gender": "FEMALE"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "pat-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "array_contains(code_tokens, ?)")

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		Tokens:   map[string]string{"status": "final"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "obs-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "array_contains(code_tokens, ?)")

	// 2. Repeated AND filters across TokenFilters, ReferenceFilters, URIFilters, StringFilters (:exact)
	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		TokenFilters: map[string][]string{
			"category": {"vital-signs", "triage"},
		},
		ReferenceFilters: map[string][]string{
			"subject":   {"Patient/pat-push-1"},
			"performer": {"Practitioner/prac-1"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "obs-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.GreaterOrEqual(t, strings.Count(sqlStmt, "array_contains(code_tokens, ?)"), 2)
	assert.GreaterOrEqual(t, strings.Count(sqlStmt, "array_contains(reference_tokens, ?)"), 2)

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Patient",
		URIFilters: map[string][]string{
			"_profile": {
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient",
				"http://example.org/StructureDefinition/vip-patient",
			},
		},
		StringFilters: map[string][]string{
			"family:exact": {"Nightingale"},
			"given:exact":  {"Florence"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "pat-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Equal(t, 2, strings.Count(sqlStmt, "array_contains(uri_tokens, ?)"))
	assert.Equal(t, 2, strings.Count(sqlStmt, "array_contains(string_tokens, ?)"))

	// 3. :of-type token pushdown
	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Patient",
		Tokens:   map[string]string{"identifier:of-type": "http://terminology.hl7.org/CodeSystem/v2-0203|MR|MRN-1"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "pat-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "array_contains(code_tokens, ?)")

	// 4. System-only token ("http://loinc.org|") and :not modifier (no false negatives)
	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		Tokens:   map[string]string{"code": "http://loinc.org|"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "obs-push-1", sr.Matches[0].ResID)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.NotContains(t, sqlStmt, "array_contains(code_tokens, ?)")

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		Tokens:   map[string]string{"status:not": "preliminary"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, sr.Total)
	assert.Equal(t, "obs-push-1", sr.Matches[0].ResID)
	_, prevLen = lastSQL(prevLen)

	// 5. _lastUpdated SQL pushdown (ge, lt, day-precision eq, ne)
	obsDay := obs1Rec.LastUpdated.UTC().Truncate(24 * time.Hour)
	_, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		LastUpdated: []store.DateOp{
			{Prefix: "ge", Value: obsDay},
			{Prefix: "lt", Value: obsDay.Add(48 * time.Hour)},
		},
	})
	require.NoError(t, err)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "last_updated >= ?")
	assert.Contains(t, sqlStmt, "last_updated < ?")

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		LastUpdated: []store.DateOp{
			{Prefix: "eq", Value: obsDay, High: obsDay.Add(24 * time.Hour)},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, sr.Total)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "(last_updated >= ? AND last_updated < ?)")

	sr, err = ds.Search(ctx, store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		LastUpdated: []store.DateOp{
			{Prefix: "ne", Value: obsDay, High: obsDay.Add(24 * time.Hour)},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, sr.Total)
	sqlStmt, prevLen = lastSQL(prevLen)
	assert.Contains(t, sqlStmt, "(last_updated < ? OR last_updated >= ?)")

	// 6. Deterministic SQL ordering across repeated multi-filter calls
	detParams := store.SearchParams{
		TenantID: "t-push",
		ResType:  "Observation",
		TokenFilters: map[string][]string{
			"status":   {"final"},
			"code":     {"8867-4"},
			"category": {"vital-signs"},
		},
		ReferenceFilters: map[string][]string{
			"subject":   {"Patient/pat-push-1"},
			"performer": {"Practitioner/prac-1"},
		},
	}
	var baselineSQL string
	for i := range 5 {
		sr, err = ds.Search(ctx, detParams)
		require.NoError(t, err)
		assert.Equal(t, 1, sr.Total)
		sqlStmt, prevLen = lastSQL(prevLen)
		if i == 0 {
			baselineSQL = sqlStmt
		} else {
			assert.Equal(t, baselineSQL, sqlStmt)
		}
	}
}

func countStatementsWithPrefix(stmts []string, prefix string) int {
	n := 0
	for _, stmt := range stmts {
		if strings.HasPrefix(strings.TrimSpace(stmt), prefix) {
			n++
		}
	}
	return n
}

func countRecordedOpsWithPrefix(instance, prefix string, startIdx int) (int, int) {
	sharedDorisSQLite.mu.Lock()
	defer sharedDorisSQLite.mu.Unlock()
	ops := sharedDorisSQLite.execLog[instance]
	n := 0
	for _, op := range ops[startIdx:] {
		if strings.HasPrefix(strings.TrimSpace(op.sql), prefix) {
			n++
		}
	}
	return n, len(ops)
}

func TestDirectSQL_TransactionBundleBatching(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "tx_bundle_batching")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))
	require.True(t, ds.DirectSQL())

	marshalPat := func(id string) []byte {
		b, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: id}})
		require.NoError(t, err)
		return b
	}
	marshalObs := func(id string) []byte {
		b, err := proto.Marshal(&obspb.Observation{Id: &dtpb.Id{Value: id}})
		require.NoError(t, err)
		return b
	}

	// 1. Multi-resource unconditional bundle (3 Patients + 2 Observations) batches into 1 INSERT per table
	prevLen := len(ds.ExecutedStatements())
	results, err := ds.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{OpType: store.BundleOpWrite, Method: "POST", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "pat-b-1", CreateOnly: true, ResourceProto: marshalPat("pat-b-1")}},
		{OpType: store.BundleOpWrite, Method: "POST", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "pat-b-2", CreateOnly: true, ResourceProto: marshalPat("pat-b-2")}},
		{OpType: store.BundleOpWrite, Method: "PUT", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "pat-b-3", ResourceProto: marshalPat("pat-b-3")}},
		{OpType: store.BundleOpWrite, Method: "POST", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Observation", ResID: "obs-b-1", ResourceProto: marshalObs("obs-b-1")}},
		{OpType: store.BundleOpWrite, Method: "PUT", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Observation", ResID: "obs-b-2", ResourceProto: marshalObs("obs-b-2")}},
	})
	require.NoError(t, err)
	require.Len(t, results, 5)
	for _, r := range results {
		assert.Equal(t, 1, r.ResVersion)
		assert.True(t, r.Created)
		assert.Equal(t, "201 Created", r.Status)
		rec, readErr := ds.ReadResourceWithMeta(ctx, "t-batch", r.ResType, r.ResID)
		require.NoError(t, readErr)
		assert.Equal(t, 1, rec.ResVersion)
	}
	stmts := ds.ExecutedStatements()[prevLen:]
	assert.Equal(t, 1, countStatementsWithPrefix(stmts, "INSERT INTO fhir_resource_history ("))
	assert.Equal(t, 1, countStatementsWithPrefix(stmts, "INSERT INTO fhir_patient ("))
	assert.Equal(t, 1, countStatementsWithPrefix(stmts, "INSERT INTO fhir_observation ("))

	// 2. Same-key repeated writes: failure rolls back cleanly, valid sequence reaches v2
	_, err = ds.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{OpType: store.BundleOpWrite, Method: "POST", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "dup-1", CreateOnly: true, ResourceProto: marshalPat("dup-1")}},
		{OpType: store.BundleOpWrite, Method: "PUT", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "dup-1", ResourceProto: marshalPat("dup-1")}},
		{OpType: store.BundleOpWrite, Method: "PUT", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "dup-1", ExpectedVersion: 99, ResourceProto: marshalPat("dup-1")}},
	})
	require.ErrorIs(t, err, store.ErrVersionConflict)
	_, err = ds.ReadResourceWithMeta(ctx, "t-batch", "Patient", "dup-1")
	require.ErrorIs(t, err, store.ErrNotFound)

	dupRes, err := ds.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{OpType: store.BundleOpWrite, Method: "POST", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "dup-2", CreateOnly: true, ResourceProto: marshalPat("dup-2")}},
		{OpType: store.BundleOpWrite, Method: "PUT", Input: store.ResourceInput{TenantID: "t-batch", ResType: "Patient", ResID: "dup-2", ResourceProto: marshalPat("dup-2")}},
	})
	require.NoError(t, err)
	require.Len(t, dupRes, 2)
	assert.Equal(t, 1, dupRes[0].ResVersion)
	assert.Equal(t, 2, dupRes[1].ResVersion)
	readDup2, err := ds.ReadResourceWithMeta(ctx, "t-batch", "Patient", "dup-2")
	require.NoError(t, err)
	assert.Equal(t, 2, readDup2.ResVersion)

	// 3. Mixed bundle: prior run flushes before conditional POST If-None-Exist
	mixRes, err := ds.ExecuteTransactionBundle(ctx, []store.BundleOperation{
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-batch",
				ResType:       "Patient",
				ResID:         "mix-1",
				CreateOnly:    true,
				ResourceProto: marshalPat("mix-1"),
				SearchIndexes: &store.SearchIndexes{
					Tokens: []store.SpidxToken{
						{TenantID: "t-batch", ResType: "Patient", ResID: "mix-1", SpName: "identifier", SpSystem: "http://example.org", SpValue: "mrn-mix-1"},
					},
				},
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			IfNoneExist: &store.SearchParams{
				TenantID: "t-batch",
				ResType:  "Patient",
				Tokens:   map[string]string{"identifier": "http://example.org|mrn-mix-1"},
			},
			Input: store.ResourceInput{
				TenantID:      "t-batch",
				ResType:       "Patient",
				ResID:         "mix-unused",
				ResourceProto: marshalPat("mix-unused"),
			},
		},
		{
			OpType: store.BundleOpWrite,
			Method: "POST",
			Input: store.ResourceInput{
				TenantID:      "t-batch",
				ResType:       "Observation",
				ResID:         "mix-obs-1",
				ResourceProto: marshalObs("mix-obs-1"),
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, mixRes, 3)
	assert.True(t, mixRes[0].Created)
	assert.Equal(t, "201 Created", mixRes[0].Status)
	assert.False(t, mixRes[1].Created)
	assert.Equal(t, "200 OK", mixRes[1].Status)
	assert.Equal(t, "mix-1", mixRes[1].ResID)
	assert.True(t, mixRes[2].Created)
	assert.Equal(t, "201 Created", mixRes[2].Status)

	// 4. Chunked WriteBatch (250 resources -> 2 chunks of 200 and 50)
	batch := make([]store.ResourceInput, 0, 250)
	for i := range 250 {
		id := fmt.Sprintf("chunk-pat-%03d", i)
		batch = append(batch, store.ResourceInput{
			TenantID:      "t-batch-chunk",
			ResType:       "Patient",
			ResID:         id,
			ResourceProto: marshalPat(id),
		})
	}
	prevLen = len(ds.ExecutedStatements())
	require.NoError(t, ds.WriteBatch(ctx, batch))
	chunkStmts := ds.ExecutedStatements()[prevLen:]
	assert.Equal(t, 2, countStatementsWithPrefix(chunkStmts, "INSERT INTO fhir_patient ("))
	assert.Equal(t, 2, countStatementsWithPrefix(chunkStmts, "INSERT INTO fhir_resource_history ("))

	sr, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-batch-chunk",
		ResType:  "Patient",
		Count:    300,
	})
	require.NoError(t, err)
	assert.Equal(t, 250, sr.Total)
}

func TestDirectSQL_WriteRetryCompactionThrottle(t *testing.T) {
	ctx := context.Background()
	const instance = "write_retry_throttle"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(
		db,
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithWriteRetry(4, time.Millisecond),
	)
	require.True(t, ds.DirectSQL())

	patProto := func(id string) []byte {
		b, err := proto.Marshal(&patpb.Patient{Id: &dtpb.Id{Value: id}})
		require.NoError(t, err)
		return b
	}

	err235 := errors.New("Error 1105 (HY000): errCode = 2, detailMessage = failed to initialize storage reader, err=-235, too many versions")

	// 1. Two transient -235 errors before success -> retries and logs 1 logical statement in store, 3 SQL attempts
	prevStmtLen := len(ds.ExecutedStatements())
	_, prevOpLen := countRecordedOpsWithPrefix(instance, "INSERT INTO fhir_patient (", 0)
	injectDorisInsertErrors(instance, err235, err235)
	err := ds.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "pat-retry-1",
		ResourceProto: patProto("pat-retry-1"),
	})
	require.NoError(t, err)
	rec, err := ds.ReadResourceWithMeta(ctx, "t-retry", "Patient", "pat-retry-1")
	require.NoError(t, err)
	assert.Equal(t, 1, rec.ResVersion)
	assert.Equal(t, 1, countStatementsWithPrefix(ds.ExecutedStatements()[prevStmtLen:], "INSERT INTO fhir_patient ("))
	attempts, prevOpLen := countRecordedOpsWithPrefix(instance, "INSERT INTO fhir_patient (", prevOpLen)
	assert.Equal(t, 3, attempts)

	// 2. Non-retryable error -> fails immediately after 1 attempt
	injectDorisInsertErrors(instance, errors.New("Error 1064: syntax error"))
	err = ds.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "pat-retry-2",
		ResourceProto: patProto("pat-retry-2"),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "1064")
	attempts, prevOpLen = countRecordedOpsWithPrefix(instance, "INSERT INTO fhir_patient (", prevOpLen)
	assert.Equal(t, 1, attempts)

	// 3. Exhaust maxAttempts=4 -> fails with -235 after 4 attempts
	injectDorisInsertErrors(instance, err235, err235, err235, err235)
	err = ds.WriteResource(ctx, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "pat-retry-3",
		ResourceProto: patProto("pat-retry-3"),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "-235")
	attempts, _ = countRecordedOpsWithPrefix(instance, "INSERT INTO fhir_patient (", prevOpLen)
	assert.Equal(t, 4, attempts)

	// 4. Context cancellation aborts long backoff promptly
	dsSlowRetry := doris.New(
		db,
		doris.WithGroupCommit(doris.GroupCommitOff),
		doris.WithWriteRetry(4, 2*time.Second),
	)
	injectDorisInsertErrors(instance, err235)
	timeoutCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = dsSlowRetry.WriteResource(timeoutCtx, store.ResourceInput{
		TenantID:      "t-retry",
		ResType:       "Patient",
		ResID:         "pat-retry-4",
		ResourceProto: patProto("pat-retry-4"),
	})
	elapsed := time.Since(start)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, elapsed, 500*time.Millisecond)
}

func TestDirectSQL_ZeroBlob_APID_Unmerge_ChildTables_And_ZeroNPlusOne(t *testing.T) {
	ctx := context.Background()
	const instance = "v090_apid_unmerge"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))
	require.True(t, ds.DirectSQL())

	buildPatient := func(id, apid, family, mrn string) []byte {
		p := &patpb.Patient{
			Id: &dtpb.Id{Value: id},
			Identifier: []*dtpb.Identifier{
				{System: &dtpb.Uri{Value: doris.AzraAPIDSystem}, Value: &dtpb.String{Value: apid}},
				{System: &dtpb.Uri{Value: "http://hospital.example.org/mrn"}, Value: &dtpb.String{Value: mrn}},
				{System: &dtpb.Uri{Value: "http://hl7.org/fhir/sid/us-ssn"}, Value: &dtpb.String{Value: "000-00-" + id}},
			},
			Name: []*dtpb.HumanName{{Family: &dtpb.String{Value: family}, Given: []*dtpb.String{{Value: "Ada"}}}},
			Extension: []*dtpb.Extension{
				{
					Url: &dtpb.Uri{Value: "http://example.org/ext/cohort-flag"},
					Value: &dtpb.Extension_ValueX{
						Choice: &dtpb.Extension_ValueX_StringValue{StringValue: &dtpb.String{Value: "enrolled-" + apid}},
					},
				},
			},
		}
		b, err := proto.Marshal(p)
		require.NoError(t, err)
		return b
	}

	buildObs := func(id, patID string, sys, dia float64) []byte {
		o := &obspb.Observation{
			Id: &dtpb.Id{Value: id},
			Subject: &dtpb.Reference{
				Reference: &dtpb.Reference_PatientId{PatientId: &dtpb.ReferenceId{Value: patID}},
			},
			Code: &dtpb.CodeableConcept{
				Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "85354-9"}}},
			},
			Component: []*obspb.Observation_Component{
				{
					Code: &dtpb.CodeableConcept{
						Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8480-6"}}},
					},
					Value: &obspb.Observation_Component_ValueX{
						Choice: &obspb.Observation_Component_ValueX_Quantity{
							Quantity: &dtpb.Quantity{Value: &dtpb.Decimal{Value: fmt.Sprintf("%.0f", sys)}, Unit: &dtpb.String{Value: "mmHg"}},
						},
					},
				},
				{
					Code: &dtpb.CodeableConcept{
						Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8462-4"}}},
					},
					Value: &obspb.Observation_Component_ValueX{
						Choice: &obspb.Observation_Component_ValueX_Quantity{
							Quantity: &dtpb.Quantity{Value: &dtpb.Decimal{Value: fmt.Sprintf("%.0f", dia)}, Unit: &dtpb.String{Value: "mmHg"}},
						},
					},
				},
			},
			Extension: []*dtpb.Extension{
				{
					Url: &dtpb.Uri{Value: "http://example.org/ext/device-model"},
					Value: &dtpb.Extension_ValueX{
						Choice: &dtpb.Extension_ValueX_StringValue{StringValue: &dtpb.String{Value: "cuff-v2"}},
					},
				},
			},
		}
		b, err := proto.Marshal(o)
		require.NoError(t, err)
		return b
	}

	// 1. Hot child tables + sidecar-first write ordering + canonical urn:azra:apid routing
	stmtStart := len(ds.ExecutedStatements())
	patAlpha := buildPatient("pat-1", "apid-alpha", "Lovelace", "MRN-A")
	recPat1, err := ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              "t-apid",
		ResType:               "Patient",
		ResID:                 "pat-1",
		OriginSourceRecordID:  "src-hl7-A",
		PublicationGeneration: 100,
		ResourceProto:         patAlpha,
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{{TenantID: "t-apid", ResType: "Patient", ResID: "pat-1", SpName: "identifier", SpSystem: doris.AzraAPIDSystem, SpValue: "apid-alpha"}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, recPat1.ResVersion)

	writeStmts := ds.ExecutedStatements()[stmtStart:]
	findIdx := func(prefix string) int {
		for idx, st := range writeStmts {
			if strings.HasPrefix(st, prefix) {
				return idx
			}
		}
		return -1
	}
	idInsertIdx := findIdx("INSERT INTO fhir_patient_identifier (")
	extInsertIdx := findIdx("INSERT INTO fhir_extension (")
	patInsertIdx := findIdx("INSERT INTO fhir_patient (")
	histInsertIdx := findIdx("INSERT INTO fhir_resource_history (")
	require.GreaterOrEqual(t, idInsertIdx, 0)
	require.GreaterOrEqual(t, extInsertIdx, 0)
	require.Greater(t, patInsertIdx, idInsertIdx, "fhir_patient_identifier sidecar must write before fhir_patient primary commit")
	require.Greater(t, patInsertIdx, extInsertIdx, "fhir_extension sidecar must write before fhir_patient primary commit")
	require.Greater(t, histInsertIdx, patInsertIdx, "fhir_resource_history must write after primary commit")

	obsBytes := buildObs("obs-1", "pat-1", 122, 81)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              "t-apid",
		ResType:               "Observation",
		ResID:                 "obs-1",
		OriginSourceRecordID:  "src-fhir-B",
		PublicationGeneration: 110,
		ResourceProto:         obsBytes,
		SearchIndexes: &store.SearchIndexes{
			References: []store.SpidxReference{{TenantID: "t-apid", ResType: "Observation", ResID: "obs-1", SpName: "patient", TargetType: "Patient", TargetID: "pat-1"}},
		},
	})
	require.NoError(t, err)

	// Verify child table counts and lossless round-trip for Patient & Observation
	var patIDCount, obsCompCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fhir_patient_identifier WHERE tenant_id = 't-apid' AND patient_id = 'apid-alpha' AND res_id = 'pat-1'`).Scan(&patIDCount))
	assert.Equal(t, 3, patIDCount)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fhir_observation_component WHERE tenant_id = 't-apid' AND patient_id = 'apid-alpha' AND res_id = 'obs-1'`).Scan(&obsCompCount))
	assert.Equal(t, 2, obsCompCount)

	readObs, err := ds.ReadResourceWithMeta(ctx, "t-apid", "Observation", "obs-1")
	require.NoError(t, err)
	var origObs, gotObs obspb.Observation
	require.NoError(t, proto.Unmarshal(obsBytes, &origObs))
	require.NoError(t, proto.Unmarshal(readObs.ResourceProto, &gotObs))
	assert.True(t, proto.Equal(&origObs, &gotObs))

	// 2. Monotonic publication_generation + immutable origin_source_record_id on update without explicit origin
	//    plus APID re-keying -> MERGED_OUT tombstone on old APID + ACTIVE row on new APID.
	patBeta := buildPatient("pat-1", "apid-beta", "Lovelace", "MRN-A")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:        "t-apid",
		ResType:         "Patient",
		ResID:           "pat-1",
		ExpectedVersion: 1,
		// Deliberately omit OriginSourceRecordID to verify immutability from v1 ("src-hl7-A").
		PublicationGeneration: 105, // smaller than 100? Let's pass 90 below next or check >= 100 monotonic: use 90!
		ResourceProto:         patBeta,
	})
	require.NoError(t, err)

	var oldStatus, newStatus, oldOrigin, newOrigin string
	var oldDeleted int
	var newPubGen int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT record_status, is_deleted, origin_source_record_id FROM fhir_patient WHERE tenant_id = 't-apid' AND patient_id = 'apid-alpha' AND res_id = 'pat-1'`).Scan(&oldStatus, &oldDeleted, &oldOrigin))
	assert.Equal(t, "MERGED_OUT", oldStatus)
	assert.Equal(t, 1, oldDeleted)
	assert.Equal(t, "src-hl7-A", oldOrigin)

	require.NoError(t, db.QueryRowContext(ctx, `SELECT record_status, origin_source_record_id, publication_generation FROM fhir_patient WHERE tenant_id = 't-apid' AND patient_id = 'apid-beta' AND res_id = 'pat-1'`).Scan(&newStatus, &newOrigin, &newPubGen))
	assert.Equal(t, "ACTIVE", newStatus)
	assert.Equal(t, "src-hl7-A", newOrigin)
	assert.Equal(t, int64(105), newPubGen)

	// 3. Lossless ReassignPatientRecords unmerge: move only src-fhir-B (obs-1) to apid-split-B,
	//    leaving src-hl7-A (pat-2) untouched on apid-beta.
	pat2 := buildPatient("pat-2", "apid-beta", "Curie", "MRN-C")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              "t-apid",
		ResType:               "Patient",
		ResID:                 "pat-2",
		OriginSourceRecordID:  "src-hl7-A",
		PublicationGeneration: 120,
		ResourceProto:         pat2,
	})
	require.NoError(t, err)

	// Reassign src-fhir-B observations from apid-alpha to apid-split-B
	movedRes, err := ds.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              "t-apid",
		FromPatientID:         "apid-alpha",
		ToPatientID:           "apid-split-B",
		OriginSourceRecordIDs: []string{"src-fhir-B"},
		PublicationGeneration: 200,
	})
	require.NoError(t, err)
	assert.Greater(t, movedRes.MovedResources, int64(0))
	assert.Greater(t, movedRes.MovedRows, int64(0))

	var splitStatus string
	var splitDeleted int
	var splitPubGen int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT record_status, is_deleted, publication_generation FROM fhir_observation WHERE tenant_id = 't-apid' AND patient_id = 'apid-split-B' AND res_id = 'obs-1'`).Scan(&splitStatus, &splitDeleted, &splitPubGen))
	assert.Equal(t, "ACTIVE", splitStatus)
	assert.Equal(t, 0, splitDeleted)
	assert.Equal(t, int64(200), splitPubGen)

	var movedCompCount, movedExtCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fhir_observation_component WHERE tenant_id = 't-apid' AND patient_id = 'apid-split-B' AND res_id = 'obs-1'`).Scan(&movedCompCount))
	assert.Equal(t, 2, movedCompCount)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fhir_extension WHERE tenant_id = 't-apid' AND patient_id = 'apid-split-B' AND res_id = 'obs-1'`).Scan(&movedExtCount))
	assert.Equal(t, 1, movedExtCount)

	var untouchedStatus string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT record_status FROM fhir_patient WHERE tenant_id = 't-apid' AND patient_id = 'apid-beta' AND res_id = 'pat-2'`).Scan(&untouchedStatus))
	assert.Equal(t, "ACTIVE", untouchedStatus)

	// 4. Zero-N+1 batched sidecar hydration assertion: search returning 8 Observations with components & extensions
	//    must issue exactly 1 batched SELECT per sidecar table, not 8 per-resource queries.
	for i := range 8 {
		obsID := fmt.Sprintf("obs-n1-%d", i)
		_, wErr := ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-n1",
			ResType:       "Observation",
			ResID:         obsID,
			ResourceProto: buildObs(obsID, "pat-n1", float64(110+i), float64(70+i)),
		})
		require.NoError(t, wErr)
	}

	sharedDorisSQLite.mu.Lock()
	logStart := len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	srN1, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-n1",
		ResType:  "Observation",
		Count:    20,
	})
	require.NoError(t, err)
	assert.Equal(t, 8, srN1.Total)
	assert.Len(t, srN1.Matches, 8)

	sharedDorisSQLite.mu.Lock()
	searchOps := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()

	var compSelects, extSelects int
	for _, op := range searchOps {
		if strings.Contains(op.sql, "FROM fhir_observation_component") {
			compSelects++
		}
		if strings.Contains(op.sql, "FROM fhir_extension") {
			extSelects++
		}
	}
	assert.Equal(t, 1, compSelects, "expected exactly 1 batched SELECT on fhir_observation_component for 8 Observations (zero N+1)")
	assert.Equal(t, 1, extSelects, "expected exactly 1 batched SELECT on fhir_extension for 8 Observations (zero N+1)")
}

func TestDirectSQL_ToJSONArraySelectAndQuotedStrings(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "to_json_array_select")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))
	patMsg := &patpb.Patient{
		Id: &dtpb.Id{Value: "pat-quoted"},
		Name: []*dtpb.HumanName{
			{
				Family: &dtpb.String{Value: "O'Connor"},
				Given:  []*dtpb.String{{Value: `Elizabeth "Liz"`}},
			},
		},
		Telecom: []*dtpb.ContactPoint{
			{
				Value: &dtpb.String{Value: "555-0100"},
			},
		},
	}
	patBytes, err := proto.Marshal(patMsg)
	require.NoError(t, err)

	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-quote",
		ResType:       "Patient",
		ResID:         "pat-quoted",
		ResourceProto: patBytes,
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{
				{TenantID: "t-quote", ResType: "Patient", ResID: "pat-quoted", SpName: "telecom", SpValue: `[system:{value:PHONE} value:{value:"555-0100"}]`},
			},
		},
	})
	require.NoError(t, err)

	stmtStart := len(ds.ExecutedStatements())
	rec, err := ds.ReadResourceWithMeta(ctx, "t-quote", "Patient", "pat-quoted")
	require.NoError(t, err)
	var got patpb.Patient
	require.NoError(t, proto.Unmarshal(rec.ResourceProto, &got))
	assert.True(t, proto.Equal(patMsg, &got))

	stmts := ds.ExecutedStatements()[stmtStart:]
	var sawToJSON bool
	for _, st := range stmts {
		if strings.Contains(st, "to_json(code_tokens) AS code_tokens") && strings.Contains(st, "to_json(given_names) AS given_names") {
			sawToJSON = true
			break
		}
	}
	assert.True(t, sawToJSON, "expected Doris SELECT projection to wrap ARRAY columns with to_json(...) AS ...")
}

func TestDorisDirectSQL_PaginationPushdown(t *testing.T) {
	ctx := context.Background()
	const instance = "pagination_pushdown"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))
	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))

	baseTime := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	for i := range 30 {
		obsID := fmt.Sprintf("obs-pg-%02d", i)
		effTime := baseTime.Add(time.Duration(i) * time.Hour)
		obs := &obspb.Observation{
			Id:     &dtpb.Id{Value: obsID},
			Status: &obspb.Observation_StatusCode{Value: 1},
			Code: &dtpb.CodeableConcept{
				Coding: []*dtpb.Coding{{
					System: &dtpb.Uri{Value: "http://loinc.org"},
					Code:   &dtpb.Code{Value: "8480-6"},
				}},
			},
			Effective: &obspb.Observation_EffectiveX{
				Choice: &obspb.Observation_EffectiveX_DateTime{
					DateTime: &dtpb.DateTime{
						ValueUs:   effTime.UnixMicro(),
						Precision: dtpb.DateTime_SECOND,
					},
				},
			},
		}
		pbBytes, err := proto.Marshal(obs)
		require.NoError(t, err)
		idx, err := store.ExtractObservation("t-pg", obsID, pbBytes)
		require.NoError(t, err)
		_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-pg",
			ResType:       "Observation",
			ResID:         obsID,
			ResourceProto: pbBytes,
			SearchIndexes: idx,
		})
		require.NoError(t, err)
	}

	// 1. SQL-pushable search + sort + pagination: must emit SELECT COUNT(*) and LIMIT 5 OFFSET 10.
	sharedDorisSQLite.mu.Lock()
	logStart := len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	res, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-pg",
		ResType:  "Observation",
		Tokens:   map[string]string{"code": "http://loinc.org|8480-6"},
		Sort:     []store.SortSpec{{Param: "_id", Desc: false}},
		Count:    5,
		Offset:   10,
	})
	require.NoError(t, err)
	assert.Equal(t, 30, res.Total)
	require.Len(t, res.Matches, 5)
	assert.Equal(t, "obs-pg-10", res.Matches[0].ResID)
	assert.Equal(t, "obs-pg-14", res.Matches[4].ResID)

	sharedDorisSQLite.mu.Lock()
	ops := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()

	var sawCount, sawLimitOffset, sawUnboundedSelect bool
	for _, op := range ops {
		if strings.Contains(op.sql, "SELECT COUNT(*) FROM fhir_observation") {
			sawCount = true
		}
		if strings.Contains(op.sql, "FROM fhir_observation") && !strings.Contains(op.sql, "SELECT COUNT(*)") {
			if strings.Contains(op.sql, "LIMIT 5 OFFSET 10") {
				sawLimitOffset = true
			} else {
				sawUnboundedSelect = true
			}
		}
	}
	assert.True(t, sawCount, "expected SQL COUNT(*) query for pagination pushdown")
	assert.True(t, sawLimitOffset, "expected ORDER BY ... LIMIT 5 OFFSET 10 query")
	assert.False(t, sawUnboundedSelect, "expected zero unbounded SELECTs on fhir_observation")

	// 2. _summary=count must issue COUNT(*) only with zero row fetches.
	sharedDorisSQLite.mu.Lock()
	logStart = len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	cntRes, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-pg",
		ResType:  "Observation",
		Tokens:   map[string]string{"code": "http://loinc.org|8480-6"},
		Summary:  "count",
	})
	require.NoError(t, err)
	assert.Equal(t, 30, cntRes.Total)
	assert.Empty(t, cntRes.Matches)

	sharedDorisSQLite.mu.Lock()
	cntOps := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()
	for _, op := range cntOps {
		assert.Contains(t, op.sql, "SELECT COUNT(*)", "_summary=count should not fetch rows")
	}

	// 3. Go-evaluated filter (:missing) falls back cleanly and returns accurate counts/pages.
	fbRes, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-pg",
		ResType:  "Observation",
		Missing:  map[string]bool{"value-quantity": true},
		Sort:     []store.SortSpec{{Param: "_id", Desc: true}},
		Count:    3,
		Offset:   2,
	})
	require.NoError(t, err)
	assert.Equal(t, 30, fbRes.Total)
	require.Len(t, fbRes.Matches, 3)
	assert.Equal(t, "obs-pg-27", fbRes.Matches[0].ResID)
}

func TestDorisDirectSQL_PatientBucketPruning(t *testing.T) {
	ctx := context.Background()
	const instance = "patient_bucket_pruning"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))
	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))

	buildPat := func(id, apid string) []byte {
		p := &patpb.Patient{
			Id: &dtpb.Id{Value: id},
			Identifier: []*dtpb.Identifier{{
				System: &dtpb.Uri{Value: doris.AzraAPIDSystem},
				Value:  &dtpb.String{Value: apid},
			}},
		}
		b, err := proto.Marshal(p)
		require.NoError(t, err)
		return b
	}
	for _, pair := range [][2]string{{"pat-fhir-1", "apid-canon-1"}, {"pat-fhir-2", "apid-canon-2"}} {
		b := buildPat(pair[0], pair[1])
		idx, err := store.ExtractPatient("t-bp", pair[0], b)
		require.NoError(t, err)
		_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-bp",
			ResType:       "Patient",
			ResID:         pair[0],
			ResourceProto: b,
			SearchIndexes: idx,
		})
		require.NoError(t, err)
	}

	writeObs := func(obsID, patRef string) {
		obs := &obspb.Observation{
			Id:      &dtpb.Id{Value: obsID},
			Subject: &dtpb.Reference{Reference: &dtpb.Reference_PatientId{PatientId: &dtpb.ReferenceId{Value: strings.TrimPrefix(patRef, "Patient/")}}},
		}
		b, err := proto.Marshal(obs)
		require.NoError(t, err)
		idx, err := store.ExtractObservation("t-bp", obsID, b)
		require.NoError(t, err)
		_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-bp",
			ResType:       "Observation",
			ResID:         obsID,
			ResourceProto: b,
			SearchIndexes: idx,
		})
		require.NoError(t, err)
	}
	writeObs("obs-bp-1", "Patient/pat-fhir-1")
	writeObs("obs-bp-2", "Patient/pat-fhir-2")

	sharedDorisSQLite.mu.Lock()
	logStart := len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	res, err := ds.Search(ctx, store.SearchParams{
		TenantID:   "t-bp",
		ResType:    "Observation",
		References: map[string]string{"patient": "Patient/pat-fhir-1"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Total)
	require.Len(t, res.Matches, 1)
	assert.Equal(t, "obs-bp-1", res.Matches[0].ResID)

	sharedDorisSQLite.mu.Lock()
	ops := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()

	var sawBucketFilter bool
	for _, op := range ops {
		if strings.Contains(op.sql, "FROM fhir_observation") && (strings.Contains(op.sql, "patient_id = ?") || strings.Contains(op.sql, "patient_id IN (")) {
			sawBucketFilter = true
			break
		}
	}
	assert.True(t, sawBucketFilter, "expected Observation?patient= query to prune HASH(patient_id) bucket")
}

func TestDorisDirectSQL_DateAndQuantityPushdown(t *testing.T) {
	ctx := context.Background()
	const instance = "date_qty_pushdown"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))
	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))

	for _, bd := range []struct {
		id, dob string
	}{
		{"pat-old", "1950-03-01"},
		{"pat-mid", "1980-07-15"},
		{"pat-yng", "2005-11-20"},
	} {
		tVal, err := time.Parse("2006-01-02", bd.dob)
		require.NoError(t, err)
		p := &patpb.Patient{
			Id: &dtpb.Id{Value: bd.id},
			BirthDate: &dtpb.Date{
				ValueUs:   tVal.UTC().UnixMicro(),
				Precision: dtpb.Date_DAY,
			},
		}
		pbBytes, err := proto.Marshal(p)
		require.NoError(t, err)
		idx, err := store.ExtractPatient("t-dq", bd.id, pbBytes)
		require.NoError(t, err)
		_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-dq",
			ResType:       "Patient",
			ResID:         bd.id,
			ResourceProto: pbBytes,
			SearchIndexes: idx,
		})
		require.NoError(t, err)
	}

	for _, o := range []struct {
		id, dt string
		val    float64
	}{
		{"obs-early", "2025-01-10T08:00:00Z", 45},
		{"obs-mid", "2026-06-15T12:00:00Z", 75},
		{"obs-late", "2026-12-01T16:00:00Z", 120},
	} {
		tVal, err := time.Parse(time.RFC3339, o.dt)
		require.NoError(t, err)
		obs := &obspb.Observation{
			Id: &dtpb.Id{Value: o.id},
			Effective: &obspb.Observation_EffectiveX{
				Choice: &obspb.Observation_EffectiveX_DateTime{
					DateTime: &dtpb.DateTime{
						ValueUs:   tVal.UTC().UnixMicro(),
						Precision: dtpb.DateTime_SECOND,
					},
				},
			},
			Value: &obspb.Observation_ValueX{
				Choice: &obspb.Observation_ValueX_Quantity{
					Quantity: &dtpb.Quantity{
						Value:  &dtpb.Decimal{Value: fmt.Sprintf("%.1f", o.val)},
						System: &dtpb.Uri{Value: "http://unitsofmeasure.org"},
						Code:   &dtpb.Code{Value: "kg"},
					},
				},
			},
		}
		pbBytes, err := proto.Marshal(obs)
		require.NoError(t, err)
		idx, err := store.ExtractObservation("t-dq", o.id, pbBytes)
		require.NoError(t, err)
		_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
			TenantID:      "t-dq",
			ResType:       "Observation",
			ResID:         o.id,
			ResourceProto: pbBytes,
			SearchIndexes: idx,
		})
		require.NoError(t, err)
	}

	// 1. Observation?date=ge2026-01-01&date=le2026-07-01
	geOp, err := store.ParseDateOp("ge2026-01-01")
	require.NoError(t, err)
	leOp, err := store.ParseDateOp("le2026-07-01")
	require.NoError(t, err)

	sharedDorisSQLite.mu.Lock()
	logStart := len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	dateRes, err := ds.Search(ctx, store.SearchParams{
		TenantID:    "t-dq",
		ResType:     "Observation",
		DateFilters: map[string][]store.DateOp{"date": {geOp, leOp}},
	})
	require.NoError(t, err)
	require.Len(t, dateRes.Matches, 1)
	assert.Equal(t, "obs-mid", dateRes.Matches[0].ResID)

	sharedDorisSQLite.mu.Lock()
	ops := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()
	var sawDateCol bool
	for _, op := range ops {
		if strings.Contains(op.sql, "FROM fhir_observation") && strings.Contains(op.sql, "effective_start") {
			sawDateCol = true
			break
		}
	}
	assert.True(t, sawDateCol, "expected Observation?date= to push effective_start/effective_end predicate")

	// 2. Observation?value-quantity=gt60 (unitless -> SQL numeric filter) vs gt60000|UCUM|g (UCUM conversion preserved)
	qUnitless, err := store.ParseQuantityOp("gt60")
	require.NoError(t, err)
	qRes, err := ds.Search(ctx, store.SearchParams{
		TenantID:   "t-dq",
		ResType:    "Observation",
		Quantities: map[string]store.QuantityOp{"value-quantity": qUnitless},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, qRes.Total)

	qUCUM, err := store.ParseQuantityOp("gt60000|http://unitsofmeasure.org|g")
	require.NoError(t, err)
	ucumRes, err := ds.Search(ctx, store.SearchParams{
		TenantID:   "t-dq",
		ResType:    "Observation",
		Quantities: map[string]store.QuantityOp{"value-quantity": qUCUM},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, ucumRes.Total, "UCUM conversion (kg vs g) must not be falsely pruned by SQL")

	// 3. Patient?birthdate=1980 (partial year)
	bdYear, err := store.ParseDateOp("1980")
	require.NoError(t, err)
	bdRes, err := ds.Search(ctx, store.SearchParams{
		TenantID: "t-dq",
		ResType:  "Patient",
		Dates:    map[string]store.DateOp{"birthdate": bdYear},
	})
	require.NoError(t, err)
	require.Len(t, bdRes.Matches, 1)
	assert.Equal(t, "pat-mid", bdRes.Matches[0].ResID)
}

func TestDorisDirectSQL_PatientEverythingParallelAndBucketPruned(t *testing.T) {
	ctx := context.Background()
	const instance = "everything_parallel_bucket"
	db, _ := openTestDorisSQLiteDB(t, instance)
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))
	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))

	pat := &patpb.Patient{
		Id: &dtpb.Id{Value: "pat-ev-1"},
		Identifier: []*dtpb.Identifier{{
			System: &dtpb.Uri{Value: doris.AzraAPIDSystem},
			Value:  &dtpb.String{Value: "apid-ev-1"},
		}},
	}
	patBytes, err := proto.Marshal(pat)
	require.NoError(t, err)
	patIdx, err := store.ExtractPatient("t-ev", "pat-ev-1", patBytes)
	require.NoError(t, err)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-ev",
		ResType:       "Patient",
		ResID:         "pat-ev-1",
		ResourceProto: patBytes,
		SearchIndexes: patIdx,
	})
	require.NoError(t, err)

	pracBytes := marshalValidTestProto(t, "Practitioner", "prac-ev-1")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-ev",
		ResType:       "Practitioner",
		ResID:         "prac-ev-1",
		ResourceProto: pracBytes,
	})
	require.NoError(t, err)

	obs := &obspb.Observation{
		Id:        &dtpb.Id{Value: "obs-ev-1"},
		Subject:   &dtpb.Reference{Reference: &dtpb.Reference_PatientId{PatientId: &dtpb.ReferenceId{Value: "pat-ev-1"}}},
		Performer: []*dtpb.Reference{{Reference: &dtpb.Reference_PractitionerId{PractitionerId: &dtpb.ReferenceId{Value: "prac-ev-1"}}}},
	}
	obsBytes, err := proto.Marshal(obs)
	require.NoError(t, err)
	obsIdx, err := store.ExtractObservation("t-ev", "obs-ev-1", obsBytes)
	require.NoError(t, err)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-ev",
		ResType:       "Observation",
		ResID:         "obs-ev-1",
		ResourceProto: obsBytes,
		SearchIndexes: obsIdx,
	})
	require.NoError(t, err)

	provBytes := marshalValidTestProto(t, "Provenance", "prov-ev-1")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      "t-ev",
		ResType:       "Provenance",
		ResID:         "prov-ev-1",
		ResourceProto: provBytes,
		SearchIndexes: &store.SearchIndexes{
			References: []store.SpidxReference{
				{TenantID: "t-ev", ResType: "Provenance", ResID: "prov-ev-1", SpName: "target", TargetType: "Observation", TargetID: "obs-ev-1"},
			},
		},
	})
	require.NoError(t, err)

	sharedDorisSQLite.mu.Lock()
	logStart := len(sharedDorisSQLite.execLog[instance])
	sharedDorisSQLite.mu.Unlock()

	evRes, err := ds.PatientEverything(ctx, store.PatientEverythingParams{
		TenantID:  "t-ev",
		PatientID: "pat-ev-1",
	})
	require.NoError(t, err)
	require.Len(t, evRes.Matches, 1)
	assert.Equal(t, "pat-ev-1", evRes.Matches[0].ResID)

	gotIncludes := make(map[string]bool)
	for _, inc := range evRes.Includes {
		gotIncludes[inc.ResType+"/"+inc.ResID] = true
	}
	assert.True(t, gotIncludes["Observation/obs-ev-1"], "expected Observation in $everything")
	assert.True(t, gotIncludes["Practitioner/prac-ev-1"], "expected referenced Practitioner in $everything")
	assert.True(t, gotIncludes["Provenance/prov-ev-1"], "expected target Provenance in $everything")

	sharedDorisSQLite.mu.Lock()
	ops := append([]recordedSQLOp(nil), sharedDorisSQLite.execLog[instance][logStart:]...)
	sharedDorisSQLite.mu.Unlock()

	var sawBucketPrunedObs bool
	for _, op := range ops {
		if strings.Contains(op.sql, "FROM fhir_observation") {
			assert.NotContains(t, op.sql, "OR fhir_patient_ref_id = ?", "Patient/$everything must not defeat HASH(patient_id) bucket pruning with OR")
			if strings.Contains(op.sql, "patient_id IN (?, ?)") || strings.Contains(op.sql, "patient_id = ?") {
				sawBucketPrunedObs = true
			}
		}
	}
	assert.True(t, sawBucketPrunedObs, "expected Patient/$everything to query fhir_observation with patient_id bucket pruning")
}

func marshalRareFlagProto(t *testing.T, id, apid, patID string) []byte {
	t.Helper()
	md := fhirutil.AllR4ResourceDescriptors()["Flag"]
	require.NotNil(t, md)
	rawJSON := fmt.Sprintf(
		`{"resourceType":"Flag","id":%q,"status":"active","code":{"text":"isolation"},"subject":{"reference":"Patient/%s"},"identifier":[{"system":"urn:azra:apid","value":%q}]}`,
		id, patID, apid,
	)
	normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, []byte(rawJSON))
	require.NoError(t, err)
	msg := dynamicpb.NewMessage(md)
	require.NoError(t, (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(normJSON, msg))
	b, err := proto.Marshal(msg)
	require.NoError(t, err)
	return b
}

func TestDorisDirectSQL_ReassignPatientRecords_MergeUnmergeIsolationAndParity(t *testing.T) {
	ctx := context.Background()
	db, _ := openTestDorisSQLiteDB(t, "reassign_merge_unmerge")
	defer db.Close()

	require.NoError(t, doris.RunMigrationsWithOptions(ctx, db, doris.MigrationOptions{
		TenantIsolation: doris.TenantIsolationShared,
		ReplicationNum:  1,
	}))

	ds := doris.New(db, doris.WithGroupCommit(doris.GroupCommitOff))
	const tenant = "t-reassign"

	buildPat := func(id, apid, family string) []byte {
		p := &patpb.Patient{
			Id: &dtpb.Id{Value: id},
			Identifier: []*dtpb.Identifier{
				{
					System: &dtpb.Uri{Value: doris.AzraAPIDSystem},
					Value:  &dtpb.String{Value: apid},
				},
				{
					System: &dtpb.Uri{Value: "http://hospital.org/mrn"},
					Value:  &dtpb.String{Value: "MRN-" + id},
				},
			},
			Name: []*dtpb.HumanName{{Family: &dtpb.String{Value: family}}},
			Extension: []*dtpb.Extension{
				{
					Url: &dtpb.Uri{Value: "http://example.org/ext/source"},
					Value: &dtpb.Extension_ValueX{
						Choice: &dtpb.Extension_ValueX_StringValue{StringValue: &dtpb.String{Value: "ext-" + id}},
					},
				},
			},
		}
		b, err := proto.Marshal(p)
		require.NoError(t, err)
		return b
	}

	buildObs := func(id, patID string, val float64) []byte {
		o := &obspb.Observation{
			Id: &dtpb.Id{Value: id},
			Subject: &dtpb.Reference{
				Reference: &dtpb.Reference_PatientId{PatientId: &dtpb.ReferenceId{Value: patID}},
			},
			Code: &dtpb.CodeableConcept{
				Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8867-4"}}},
			},
			Component: []*obspb.Observation_Component{
				{
					Code: &dtpb.CodeableConcept{
						Coding: []*dtpb.Coding{{System: &dtpb.Uri{Value: "http://loinc.org"}, Code: &dtpb.Code{Value: "8480-6"}}},
					},
					Value: &obspb.Observation_Component_ValueX{
						Choice: &obspb.Observation_Component_ValueX_Quantity{
							Quantity: &dtpb.Quantity{Value: &dtpb.Decimal{Value: fmt.Sprintf("%.0f", val)}, Unit: &dtpb.String{Value: "mmHg"}},
						},
					},
				},
			},
		}
		b, err := proto.Marshal(o)
		require.NoError(t, err)
		return b
	}

	extractors := store.DefaultIndexExtractors()
	extractIdx := func(resType, resID string, raw []byte) *store.SearchIndexes {
		ext := extractors[resType]
		require.NotNil(t, ext)
		idx, err := ext(tenant, resID, raw)
		require.NoError(t, err)
		return idx
	}

	// Create pat-a with v1 -> v2 (deleted) -> v3 (active) so deleted historical versions exist.
	patV1Bytes := buildPat("pat-a", "apid-a", "AlphaV1")
	_, err := ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 10,
		ResourceProto:         patV1Bytes,
		SearchIndexes:         extractIdx("Patient", "pat-a", patV1Bytes),
	})
	require.NoError(t, err)
	require.NoError(t, ds.DeleteResource(ctx, tenant, "Patient", "pat-a"))
	patV3Bytes := buildPat("pat-a", "apid-a", "AlphaV3")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 20,
		ResourceProto:         patV3Bytes,
		SearchIndexes:         extractIdx("Patient", "pat-a", patV3Bytes),
	})
	require.NoError(t, err)

	// Observation + rare Flag on apid-a
	obsABytes := buildObs("obs-a", "pat-a", 120)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Observation",
		ResID:                 "obs-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 25,
		ResourceProto:         obsABytes,
		SearchIndexes:         extractIdx("Observation", "obs-a", obsABytes),
	})
	require.NoError(t, err)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Flag",
		ResID:                 "flag-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 26,
		ResourceProto:         marshalRareFlagProto(t, "flag-a", "apid-a", "pat-a"),
		SearchIndexes: &store.SearchIndexes{
			Tokens: []store.SpidxToken{
				{TenantID: tenant, ResType: "Flag", ResID: "flag-a", SpName: "identifier", SpSystem: doris.AzraAPIDSystem, SpValue: "apid-a"},
			},
			References: []store.SpidxReference{
				{TenantID: tenant, ResType: "Flag", ResID: "flag-a", SpName: "patient", TargetType: "Patient", TargetID: "pat-a"},
			},
		},
	})
	require.NoError(t, err)

	// Target patient apid-b (pat-b) + obs-b + obs-split (for selective unmerge isolation test)
	patBBytes := buildPat("pat-b", "apid-b", "Beta")
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-b",
		OriginSourceRecordID:  "src-b",
		PublicationGeneration: 30,
		ResourceProto:         patBBytes,
		SearchIndexes:         extractIdx("Patient", "pat-b", patBBytes),
	})
	require.NoError(t, err)
	obsBBytes := buildObs("obs-b", "pat-b", 98)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Observation",
		ResID:                 "obs-b",
		OriginSourceRecordID:  "src-b",
		PublicationGeneration: 31,
		ResourceProto:         obsBBytes,
		SearchIndexes:         extractIdx("Observation", "obs-b", obsBBytes),
	})
	require.NoError(t, err)
	obsSplitBytes := buildObs("obs-split", "pat-b", 140)
	_, err = ds.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Observation",
		ResID:                 "obs-split",
		OriginSourceRecordID:  "src-split",
		PublicationGeneration: 32,
		ResourceProto:         obsSplitBytes,
		SearchIndexes:         extractIdx("Observation", "obs-split", obsSplitBytes),
	})
	require.NoError(t, err)

	// 1. Full merge (empty OriginSourceRecordIDs): move all active records from apid-a -> apid-b.
	stmtStart := len(ds.ExecutedStatements())
	mergeRes, err := ds.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              tenant,
		FromPatientID:         "apid-a",
		ToPatientID:           "apid-b",
		OriginSourceRecordIDs: nil,
		PublicationGeneration: 500,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(3), mergeRes.MovedResources) // pat-a, obs-a, flag-a
	assert.Greater(t, mergeRes.MovedRows, int64(3))

	// Verify strict 4-stage SQL ordering: Sidecars -> Primary -> History -> Tombstones.
	stmts := ds.ExecutedStatements()[stmtStart:]
	var firstSidecar, lastSidecar, firstPrimary, lastPrimary, firstHist, lastHist, firstTomb int
	firstSidecar, firstPrimary, firstHist, firstTomb = -1, -1, -1, -1
	for idx, st := range stmts {
		if !strings.HasPrefix(st, "INSERT INTO ") {
			continue
		}
		isSidecar := strings.HasPrefix(st, "INSERT INTO fhir_patient_identifier ") ||
			strings.HasPrefix(st, "INSERT INTO fhir_observation_component ") ||
			strings.HasPrefix(st, "INSERT INTO fhir_extension ") ||
			strings.HasPrefix(st, "INSERT INTO fhir_resource_element ")
		isPrimary := strings.HasPrefix(st, "INSERT INTO fhir_patient ") ||
			strings.HasPrefix(st, "INSERT INTO fhir_observation ") ||
			strings.HasPrefix(st, "INSERT INTO fhir_resource_index ")
		isHist := strings.HasPrefix(st, "INSERT INTO fhir_resource_history ")

		// Stage 4 tombstones occur after history copies.
		if firstHist >= 0 && idx > lastHist && (isPrimary || isSidecar || isHist) {
			if firstTomb == -1 {
				firstTomb = idx
			}
			continue
		}
		if isSidecar {
			if firstSidecar == -1 {
				firstSidecar = idx
			}
			lastSidecar = idx
		} else if isPrimary {
			if firstPrimary == -1 {
				firstPrimary = idx
			}
			lastPrimary = idx
		} else if isHist {
			if firstHist == -1 {
				firstHist = idx
			}
			lastHist = idx
		}
	}
	require.GreaterOrEqual(t, firstSidecar, 0)
	require.GreaterOrEqual(t, firstPrimary, 0)
	require.GreaterOrEqual(t, firstHist, 0)
	require.GreaterOrEqual(t, firstTomb, 0)
	assert.Less(t, lastSidecar, firstPrimary, "sidecars must commit before primary tables")
	assert.Less(t, lastPrimary, firstHist, "primary tables must commit before fhir_resource_history")
	assert.Less(t, lastHist, firstTomb, "history copies must commit before tombstones")

	// Lossless ReadResourceWithMeta: Patient/pat-a now carries urn:azra:apid=apid-b.
	gotPatA, err := ds.ReadResourceWithMeta(ctx, tenant, "Patient", "pat-a")
	require.NoError(t, err)
	var patProto patpb.Patient
	require.NoError(t, proto.Unmarshal(gotPatA.ResourceProto, &patProto))
	var apidVal string
	for _, id := range patProto.GetIdentifier() {
		if id.GetSystem().GetValue() == doris.AzraAPIDSystem {
			apidVal = id.GetValue().GetValue()
		}
	}
	assert.Equal(t, "apid-b", apidVal)

	// Verify primary_mrn and all_mrns updated on fhir_patient.
	var primaryMRN, allMRNs string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT primary_mrn, all_mrns FROM fhir_patient WHERE tenant_id = ? AND patient_id = 'apid-b' AND res_id = 'pat-a'`, tenant).Scan(&primaryMRN, &allMRNs))
	assert.Equal(t, "apid-b", primaryMRN)
	assert.Contains(t, allMRNs, "apid-b")
	assert.NotContains(t, allMRNs, "apid-a")

	// Search by identifier=urn:azra:apid|apid-b matches pat-a, pat-b, and rare Flag flag-a; apid-a matches none.
	srNewAPID, err := ds.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Tokens:   map[string]string{"identifier": doris.AzraAPIDSystem + "|apid-b"},
		Count:    20,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, srNewAPID.Total)

	srOldAPID, err := ds.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Tokens:   map[string]string{"identifier": doris.AzraAPIDSystem + "|apid-a"},
		Count:    20,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, srOldAPID.Total)

	srFlagNew, err := ds.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Flag",
		Tokens:   map[string]string{"identifier": doris.AzraAPIDSystem + "|apid-b"},
		Count:    20,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, srFlagNew.Total)
	assert.Equal(t, "flag-a", srFlagNew.Matches[0].ResID)

	// History & vread: no MERGED_OUT duplicates; deleted v2 preserved under apid-b.
	histList, histTotal, err := ds.ListResourceHistory(ctx, tenant, "Patient", "pat-a", 20, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, histTotal)
	require.Len(t, histList, 3)
	assert.Equal(t, 3, histList[0].ResVersion)
	assert.False(t, histList[0].IsDeleted)
	assert.Equal(t, 2, histList[1].ResVersion)
	assert.True(t, histList[1].IsDeleted)
	assert.Equal(t, 1, histList[2].ResVersion)
	assert.False(t, histList[2].IsDeleted)

	_, v2Err := ds.ReadResourceVersion(ctx, tenant, "Patient", "pat-a", 2)
	assert.ErrorIs(t, v2Err, store.ErrResourceDeleted)
	v1Rec, err := ds.ReadResourceVersion(ctx, tenant, "Patient", "pat-a", 1)
	require.NoError(t, err)
	assert.Equal(t, 1, v1Rec.ResVersion)

	// Idempotency: re-running full merge returns 0 moved resources/rows.
	idemRes, err := ds.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              tenant,
		FromPatientID:         "apid-a",
		ToPatientID:           "apid-b",
		PublicationGeneration: 501,
	})
	require.NoError(t, err)
	assert.Equal(t, store.PatientReassignResult{}, idemRes)

	// 2. Selective unmerge: move src-split (obs-split, referencing Patient/pat-b) from apid-b -> apid-split.
	unmergeRes, err := ds.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              tenant,
		FromPatientID:         "apid-b",
		ToPatientID:           "apid-split",
		OriginSourceRecordIDs: []string{"src-split"},
		PublicationGeneration: 600,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), unmergeRes.MovedResources)
	assert.GreaterOrEqual(t, unmergeRes.MovedRows, int64(3)) // component + primary + history

	// Verify obs-split does NOT leak back into pat-b / apid-b via stale fhir_patient_ref_id="pat-b".
	evPatB, err := ds.PatientEverything(ctx, store.PatientEverythingParams{TenantID: tenant, PatientID: "pat-b"})
	require.NoError(t, err)
	for _, inc := range evPatB.Includes {
		assert.NotEqual(t, "obs-split", inc.ResID, "unmerged obs-split leaked into PatientEverything(pat-b)")
	}
	var sawObsB bool
	for _, inc := range evPatB.Includes {
		if inc.ResID == "obs-b" {
			sawObsB = true
		}
	}
	assert.True(t, sawObsB, "expected obs-b to remain in PatientEverything(pat-b)")

	belongsOldPat, err := ds.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-split", "pat-b")
	require.NoError(t, err)
	assert.False(t, belongsOldPat)
	belongsOldAPID, err := ds.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-split", "apid-b")
	require.NoError(t, err)
	assert.False(t, belongsOldAPID)
	belongsNewAPID, err := ds.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-split", "apid-split")
	require.NoError(t, err)
	assert.True(t, belongsNewAPID)
	belongsRemain, err := ds.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-b", "pat-b")
	require.NoError(t, err)
	assert.True(t, belongsRemain)

	exportedPatB, err := ds.ExportResources(ctx, store.ExportParams{TenantID: tenant, PatientID: "pat-b"})
	require.NoError(t, err)
	var expIDs []string
	for _, er := range exportedPatB {
		expIDs = append(expIDs, er.ResID)
	}
	assert.Contains(t, expIDs, "obs-b")
	assert.NotContains(t, expIDs, "obs-split")

	// 3. In-memory (!DirectSQL) parity test.
	mem := doris.New(nil)
	_, err = mem.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 10,
		ResourceProto:         patV1Bytes,
		SearchIndexes:         extractIdx("Patient", "pat-a", patV1Bytes),
	})
	require.NoError(t, err)
	require.NoError(t, mem.DeleteResource(ctx, tenant, "Patient", "pat-a"))
	_, err = mem.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-a",
		OriginSourceRecordID:  "src-a",
		PublicationGeneration: 20,
		ResourceProto:         patV3Bytes,
		SearchIndexes:         extractIdx("Patient", "pat-a", patV3Bytes),
	})
	require.NoError(t, err)
	_, err = mem.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Patient",
		ResID:                 "pat-b",
		OriginSourceRecordID:  "src-b",
		PublicationGeneration: 30,
		ResourceProto:         patBBytes,
		SearchIndexes:         extractIdx("Patient", "pat-b", patBBytes),
	})
	require.NoError(t, err)
	_, err = mem.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Observation",
		ResID:                 "obs-b",
		OriginSourceRecordID:  "src-b",
		PublicationGeneration: 31,
		ResourceProto:         obsBBytes,
		SearchIndexes:         extractIdx("Observation", "obs-b", obsBBytes),
	})
	require.NoError(t, err)
	_, err = mem.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:              tenant,
		ResType:               "Observation",
		ResID:                 "obs-split",
		OriginSourceRecordID:  "src-split",
		PublicationGeneration: 32,
		ResourceProto:         obsSplitBytes,
		SearchIndexes:         extractIdx("Observation", "obs-split", obsSplitBytes),
	})
	require.NoError(t, err)

	memMerge, err := mem.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              tenant,
		FromPatientID:         "apid-a",
		ToPatientID:           "apid-b",
		PublicationGeneration: 500,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), memMerge.MovedResources)
	assert.Greater(t, memMerge.MovedRows, int64(1))

	memPatA, err := mem.ReadResourceWithMeta(ctx, tenant, "Patient", "pat-a")
	require.NoError(t, err)
	var memPatProto patpb.Patient
	require.NoError(t, proto.Unmarshal(memPatA.ResourceProto, &memPatProto))
	var memAPID string
	for _, id := range memPatProto.GetIdentifier() {
		if id.GetSystem().GetValue() == doris.AzraAPIDSystem {
			memAPID = id.GetValue().GetValue()
		}
	}
	assert.Equal(t, "apid-b", memAPID)

	memSearch, err := mem.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Patient",
		Tokens:   map[string]string{"identifier": doris.AzraAPIDSystem + "|apid-b"},
		Count:    20,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, memSearch.Total)

	memUnmerge, err := mem.ReassignPatientRecords(ctx, store.PatientReassignParams{
		TenantID:              tenant,
		FromPatientID:         "apid-b",
		ToPatientID:           "apid-split",
		OriginSourceRecordIDs: []string{"src-split"},
		PublicationGeneration: 600,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), memUnmerge.MovedResources)

	memBelongsOld, err := mem.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-split", "pat-b")
	require.NoError(t, err)
	assert.False(t, memBelongsOld)
	memBelongsNew, err := mem.BelongsToPatientCompartment(ctx, tenant, "Observation", "obs-split", "apid-split")
	require.NoError(t, err)
	assert.True(t, memBelongsNew)

	memEv, err := mem.PatientEverything(ctx, store.PatientEverythingParams{TenantID: tenant, PatientID: "pat-b"})
	require.NoError(t, err)
	for _, inc := range memEv.Includes {
		assert.NotEqual(t, "obs-split", inc.ResID)
	}
	memExp, err := mem.ExportResources(ctx, store.ExportParams{TenantID: tenant, PatientID: "pat-b"})
	require.NoError(t, err)
	for _, er := range memExp {
		assert.NotEqual(t, "obs-split", er.ResID)
	}
}
