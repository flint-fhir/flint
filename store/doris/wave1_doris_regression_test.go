package doris

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/flint-fhir/flint/store"
)

func TestWave1ExtractDSNDatabase(t *testing.T) {
	if got := ExtractDSNDatabase("user:pass@tcp(doris:9030)/custom_db?parseTime=true"); got != "custom_db" {
		t.Fatalf("expected custom_db, got %q", got)
	}
	if got := ExtractDSNDatabase("user:pass@tcp(doris:9030)/"); got != "" {
		t.Fatalf("expected empty db, got %q", got)
	}
}

func TestWave1EmptyCSVIdMatchesNothing(t *testing.T) {
	where, _ := buildDirectSearchWhereSQL(true, []string{"Patient"}, store.SearchParams{
		TenantID: "t1",
		ResType:  "Patient",
		ID:       " , ",
	})
	if !strings.Contains(where, "1 = 0") {
		t.Fatalf("expected empty CSV _id to emit 1 = 0, got %q", where)
	}
}

func TestWave1ExactStringNotPushedToSQLPagination(t *testing.T) {
	targets := []searchTableTarget{{tableName: "fhir_patient", resType: "Patient", resTypes: []string{"Patient"}, isCore: true}}
	_, pushed := canPushFullSearchAndPaginationSQL(targets, store.SearchParams{
		TenantID: "t1",
		ResType:  "Patient",
		Strings:  map[string]string{"family:exact": "Smith"},
	})
	if pushed {
		t.Fatal("expected :exact string search not to be pushed to lowercased SQL pagination")
	}
}

func TestWave1AuditBufferDropsWhenFullAndReEnqueuesOnFlushError(t *testing.T) {
	s := New(nil, WithTenantIsolation(TenantIsolationShared))
	s.streamLoadInitErr = errors.New("simulated doris flush failure")
	b := &auditBuffer{
		store: s,
		cfg: AuditBufferConfig{
			Enabled:       true,
			FlushInterval: time.Hour,
			MaxBatchSize:  100,
			MaxQueueSize:  2,
		},
		wakeCh: make(chan struct{}, 1),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	row1 := auditFlushRow{tenantID: "t1", values: []any{1}}
	row2 := auditFlushRow{tenantID: "t1", values: []any{2}}
	row3 := auditFlushRow{tenantID: "t1", values: []any{3}}
	if !b.enqueue(row1) {
		t.Fatal("expected first enqueue to succeed")
	}
	if !b.enqueue(row2) {
		t.Fatal("expected second enqueue to succeed")
	}
	if !b.enqueue(row3) {
		t.Fatal("expected third enqueue to return true (bounded drop, no sync INSERT storm)")
	}
	if b.stats().Dropped != 1 {
		t.Fatalf("expected 1 dropped event, got %d", b.stats().Dropped)
	}
	if b.stats().Queued != 2 {
		t.Fatalf("expected 2 queued events, got %d", b.stats().Queued)
	}

	if err := b.flush(context.Background()); err == nil {
		t.Fatal("expected flush to fail on closed db")
	}
	st := b.stats()
	if st.FlushErrors != 1 {
		t.Fatalf("expected 1 flush error, got %d", st.FlushErrors)
	}
	if st.Queued != 2 {
		t.Fatalf("expected failed batch re-enqueued (2 queued), got %d", st.Queued)
	}
}
