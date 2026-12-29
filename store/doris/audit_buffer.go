package doris

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flint-fhir/flint/store"
)

const (
	defaultAuditFlushInterval = 500 * time.Millisecond
	defaultAuditMaxBatchSize  = 500
	defaultAuditMaxQueueSize  = 10000
	defaultAuditCloseTimeout  = 5 * time.Second
	defaultAuditFlushTimeout  = 10 * time.Second
)

// AuditBufferConfig configures batched asynchronous flushing of HIPAA/ONC audit events
// to Apache Doris to avoid single-row INSERT rowset pressure on every HTTP request.
type AuditBufferConfig struct {
	Enabled       bool
	FlushInterval time.Duration
	MaxBatchSize  int
	MaxQueueSize  int
}

// AuditBufferStats reports queue depth and cumulative flush/drop counters for observability.
type AuditBufferStats struct {
	Queued      int
	Flushed     uint64
	Dropped     uint64
	FlushErrors uint64
}

// WithAuditBuffer configures batched asynchronous audit event flushing on Doris Store.
func WithAuditBuffer(cfg AuditBufferConfig) Option {
	return func(s *Store) {
		s.auditBufCfg = cfg
	}
}

type auditFlushRow struct {
	tenantID string
	values   []any
}

var dorisAuditInsertCols = []string{
	"tenant_id",
	"audit_id",
	"recorded",
	"action",
	"subtype_code",
	"outcome",
	"outcome_desc",
	"http_method",
	"http_status",
	"request_uri",
	"agent_subject",
	"agent_patient",
	"client_ip",
	"entity_type",
	"entity_id",
	"entity_version",
	"trace_id",
	"span_id",
}

func auditRecordToRow(rec store.AuditRecord, outcomeDesc string) auditFlushRow {
	return auditFlushRow{
		tenantID: rec.TenantID,
		values: []any{
			rec.TenantID, rec.AuditID, rec.Recorded, rec.Action, rec.SubtypeCode, rec.Outcome, outcomeDesc,
			rec.HTTPMethod, rec.HTTPStatus, rec.RequestURI, rec.AgentSubject, rec.AgentPatient,
			rec.ClientIP, rec.EntityType, rec.EntityID, rec.EntityVersion, rec.TraceID, rec.SpanID,
		},
	}
}

type auditBuffer struct {
	store *Store
	cfg   AuditBufferConfig

	mu      sync.Mutex
	queue   []auditFlushRow
	closed  bool
	flushMu sync.Mutex

	wakeCh    chan struct{}
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once

	flushed     atomic.Uint64
	dropped     atomic.Uint64
	flushErrors atomic.Uint64
}

func newAuditBuffer(s *Store, cfg AuditBufferConfig) *auditBuffer {
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = defaultAuditFlushInterval
	}
	if cfg.MaxBatchSize <= 0 {
		cfg.MaxBatchSize = defaultAuditMaxBatchSize
	}
	if cfg.MaxQueueSize <= 0 {
		cfg.MaxQueueSize = defaultAuditMaxQueueSize
	}
	b := &auditBuffer{
		store:  s,
		cfg:    cfg,
		wakeCh: make(chan struct{}, 1),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	go b.loop()
	return b
}

func (b *auditBuffer) enqueue(row auditFlushRow) bool {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false
	}
	if len(b.queue) >= b.cfg.MaxQueueSize {
		b.mu.Unlock()
		b.dropped.Add(1)
		return true
	}
	b.queue = append(b.queue, row)
	shouldWake := len(b.queue) >= b.cfg.MaxBatchSize
	b.mu.Unlock()

	if shouldWake {
		select {
		case b.wakeCh <- struct{}{}:
		default:
		}
	}
	return true
}

func (b *auditBuffer) stats() AuditBufferStats {
	b.mu.Lock()
	qLen := len(b.queue)
	b.mu.Unlock()
	return AuditBufferStats{
		Queued:      qLen,
		Flushed:     b.flushed.Load(),
		Dropped:     b.dropped.Load(),
		FlushErrors: b.flushErrors.Load(),
	}
}

func (b *auditBuffer) loop() {
	defer close(b.doneCh)
	ticker := time.NewTicker(b.cfg.FlushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-b.stopCh:
			return
		case <-b.wakeCh:
			ctx, cancel := context.WithTimeout(context.Background(), defaultAuditFlushTimeout)
			_ = b.flush(ctx)
			cancel()
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), defaultAuditFlushTimeout)
			_ = b.flush(ctx)
			cancel()
		}
	}
}

func (b *auditBuffer) takePending() []auditFlushRow {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.queue) == 0 {
		return nil
	}
	pending := b.queue
	b.queue = nil
	return pending
}

func (b *auditBuffer) flush(ctx context.Context) error {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()

	pending := b.takePending()
	if len(pending) == 0 {
		return nil
	}

	byTenant := make(map[string][][]any)
	tenants := make([]string, 0, 4)
	for _, item := range pending {
		if _, seen := byTenant[item.tenantID]; !seen {
			tenants = append(tenants, item.tenantID)
		}
		byTenant[item.tenantID] = append(byTenant[item.tenantID], item.values)
	}
	sort.Strings(tenants)

	var firstErr error
	var retryRows []auditFlushRow
	for _, tid := range tenants {
		rows := byTenant[tid]
		auditTbl, err := b.store.tenantTableRef(ctx, tid, "fhir_audit_event")
		if err != nil {
			b.flushErrors.Add(1)
			for _, rv := range rows {
				retryRows = append(retryRows, auditFlushRow{tenantID: tid, values: rv})
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := b.store.execTableRowsSQL(ctx, auditTbl, dorisAuditInsertCols, rows, true); err != nil {
			b.flushErrors.Add(1)
			for _, rv := range rows {
				retryRows = append(retryRows, auditFlushRow{tenantID: tid, values: rv})
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("doris flush fhir_audit_event batch: %w", err)
			}
			continue
		}
		b.flushed.Add(uint64(len(rows)))
	}
	if len(retryRows) > 0 {
		// Re-enqueue failed rows at the front up to MaxQueueSize instead of silently losing HIPAA audit events.
		b.mu.Lock()
		avail := b.cfg.MaxQueueSize - len(b.queue)
		if avail < 0 {
			avail = 0
		}
		if len(retryRows) > avail {
			b.dropped.Add(uint64(len(retryRows) - avail))
			retryRows = retryRows[:avail]
		}
		if len(retryRows) > 0 {
			b.queue = append(retryRows, b.queue...)
		}
		b.mu.Unlock()
	}
	return firstErr
}

func (b *auditBuffer) close() error {
	var err error
	b.closeOnce.Do(func() {
		b.mu.Lock()
		b.closed = true
		b.mu.Unlock()

		close(b.stopCh)
		<-b.doneCh

		ctx, cancel := context.WithTimeout(context.Background(), defaultAuditCloseTimeout)
		defer cancel()
		err = b.flush(ctx)
	})
	return err
}
