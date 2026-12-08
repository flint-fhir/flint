package doris

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

const (
	defaultStreamLoadTimeout        = 30 * time.Second
	defaultStreamLoadBatchThreshold = 50
	maxStreamLoadRedirects          = 2
	maxStreamLoadResponseBytes      = 1 << 20
)

type streamLoadMode string

const (
	streamLoadModeGroupCommitSync  streamLoadMode = "sync_mode"
	streamLoadModeGroupCommitAsync streamLoadMode = "async_mode"
	streamLoadModeLabeled          streamLoadMode = "labeled"
)

// StreamLoadConfig configures native Apache Doris HTTP Stream Load writes via FE `:8030`
// with automatic redirect handling to BE `:8040`. When HTTPAddr is empty, Doris Store uses
// MySQL-wire INSERT statements.
type StreamLoadConfig struct {
	HTTPAddr       string
	User           string
	Password       string
	Timeout        time.Duration
	BatchThreshold int
	HTTPClient     *http.Client
}

// StreamLoadStats reports cumulative Stream Load request and throughput counters.
type StreamLoadStats struct {
	Requests         uint64
	RowsLoaded       uint64
	BytesLoaded      uint64
	GroupCommitSync  uint64
	GroupCommitAsync uint64
	Labeled          uint64
	Redirects        uint64
	Retries          uint64
	Errors           uint64
}

// WithStreamLoad configures native Apache Doris HTTP Stream Load transport on Store.
func WithStreamLoad(cfg StreamLoadConfig) Option {
	return func(s *Store) {
		s.streamLoadCfg = cfg
	}
}

// ValidateStreamLoadConfig validates Stream Load configuration fields fail-closed.
func ValidateStreamLoadConfig(cfg StreamLoadConfig) error {
	raw := strings.TrimSpace(cfg.HTTPAddr)
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("invalid doris stream load http addr %q: %w", cfg.HTTPAddr, err)
		}
		scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
		if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
			return fmt.Errorf("invalid doris stream load http addr %q: must use http or https with non-empty host", cfg.HTTPAddr)
		}
	}
	if cfg.Timeout < 0 {
		return fmt.Errorf("invalid doris stream load timeout %v: must be >= 0", cfg.Timeout)
	}
	if cfg.BatchThreshold < 0 {
		return fmt.Errorf("invalid doris stream load batch threshold %d: must be >= 0", cfg.BatchThreshold)
	}
	return nil
}

type streamLoader struct {
	baseURL        *url.URL
	baseURLStr     string
	user           string
	password       string
	batchThreshold int
	client         *http.Client

	requests         atomic.Uint64
	rowsLoaded       atomic.Uint64
	bytesLoaded      atomic.Uint64
	groupCommitSync  atomic.Uint64
	groupCommitAsync atomic.Uint64
	labeled          atomic.Uint64
	redirects        atomic.Uint64
	retries          atomic.Uint64
	errs             atomic.Uint64
}

func newStreamLoader(cfg StreamLoadConfig) (*streamLoader, error) {
	if err := ValidateStreamLoadConfig(cfg); err != nil {
		return nil, err
	}
	trimmedAddr := strings.TrimRight(strings.TrimSpace(cfg.HTTPAddr), "/")
	if trimmedAddr == "" {
		return nil, nil
	}
	parsedBase, err := url.Parse(trimmedAddr)
	if err != nil {
		return nil, err
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultStreamLoadTimeout
	}
	threshold := cfg.BatchThreshold
	if threshold <= 0 {
		threshold = defaultStreamLoadBatchThreshold
	}

	var transport http.RoundTripper
	if cfg.HTTPClient != nil {
		if cfg.HTTPClient.Timeout > 0 && cfg.Timeout <= 0 {
			timeout = cfg.HTTPClient.Timeout
		}
		transport = cfg.HTTPClient.Transport
	}
	if transport == nil {
		transport = &http.Transport{
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       90 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}

	// Copy client and install explicit CheckRedirect so FE 307/308 redirects to BE
	// re-attach Authorization and stream headers without losing Basic Auth.
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &streamLoader{
		baseURL:        parsedBase,
		baseURLStr:     trimmedAddr,
		user:           cfg.User,
		password:       cfg.Password,
		batchThreshold: threshold,
		client:         client,
	}, nil
}

func (l *streamLoader) stats() StreamLoadStats {
	if l == nil {
		return StreamLoadStats{}
	}
	return StreamLoadStats{
		Requests:         l.requests.Load(),
		RowsLoaded:       l.rowsLoaded.Load(),
		BytesLoaded:      l.bytesLoaded.Load(),
		GroupCommitSync:  l.groupCommitSync.Load(),
		GroupCommitAsync: l.groupCommitAsync.Load(),
		Labeled:          l.labeled.Load(),
		Redirects:        l.redirects.Load(),
		Retries:          l.retries.Load(),
		Errors:           l.errs.Load(),
	}
}

func stripDorisBackticks(ident string) string {
	s := strings.TrimSpace(ident)
	if len(s) >= 2 && s[0] == '`' && s[len(s)-1] == '`' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseTableRef(tableRef, defaultDB string) (db, table string, ok bool) {
	trimmed := strings.TrimSpace(tableRef)
	if trimmed == "" {
		return "", "", false
	}
	if strings.Contains(trimmed, ".") {
		parts := strings.SplitN(trimmed, ".", 2)
		db = stripDorisBackticks(parts[0])
		table = stripDorisBackticks(parts[1])
	} else {
		db = stripDorisBackticks(defaultDB)
		table = stripDorisBackticks(trimmed)
	}
	if db == "" || table == "" {
		return "", "", false
	}
	if err := ValidateIdentifier(db); err != nil {
		return "", "", false
	}
	if err := ValidateIdentifier(table); err != nil {
		return "", "", false
	}
	return db, table, true
}

func normalizeStreamLoadValue(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case time.Time:
		if x.IsZero() {
			return nil
		}
		return x.UTC().Format("2006-01-02 15:04:05.000000")
	case *time.Time:
		if x == nil || x.IsZero() {
			return nil
		}
		return x.UTC().Format("2006-01-02 15:04:05.000000")
	case dorisschema.DorisStringArray:
		return nonNilSlice([]string(x))
	case *dorisschema.DorisStringArray:
		if x == nil {
			return []string{}
		}
		return nonNilSlice([]string(*x))
	case []string:
		return nonNilSlice(x)
	case dorisschema.DorisFloat32Array:
		return nonNilSlice([]float32(x))
	case *dorisschema.DorisFloat32Array:
		if x == nil {
			return []float32{}
		}
		return nonNilSlice([]float32(*x))
	case []float32:
		return nonNilSlice(x)
	case dorisschema.DorisFloat64Array:
		return nonNilSlice([]float64(x))
	case *dorisschema.DorisFloat64Array:
		if x == nil {
			return []float64{}
		}
		return nonNilSlice([]float64(*x))
	case []float64:
		return nonNilSlice(x)
	case dorisschema.DorisInt32Array:
		return nonNilSlice([]int32(x))
	case *dorisschema.DorisInt32Array:
		if x == nil {
			return []int32{}
		}
		return nonNilSlice([]int32(*x))
	case []int32:
		return nonNilSlice(x)
	case dorisschema.DorisInt64Array:
		return nonNilSlice([]int64(x))
	case *dorisschema.DorisInt64Array:
		if x == nil {
			return []int64{}
		}
		return nonNilSlice([]int64(*x))
	case []int64:
		return nonNilSlice(x)
	case dorisschema.DorisUint64Array:
		return nonNilSlice([]uint64(x))
	case *dorisschema.DorisUint64Array:
		if x == nil {
			return []uint64{}
		}
		return nonNilSlice([]uint64(*x))
	case []uint64:
		return nonNilSlice(x)
	case dorisschema.DorisBoolArray:
		return nonNilSlice([]bool(x))
	case *dorisschema.DorisBoolArray:
		if x == nil {
			return []bool{}
		}
		return nonNilSlice([]bool(*x))
	case []bool:
		return nonNilSlice(x)
	default:
		normalized := normalizeSQLArg(v)
		if dv, ok := normalized.(driver.Valuer); ok {
			val, err := dv.Value()
			if err != nil || val == nil {
				return nil
			}
			return normalizeStreamLoadValue(val)
		}
		if normalized != v {
			return normalizeStreamLoadValue(normalized)
		}
		return normalized
	}
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func encodeStreamLoadNDJSON(cols []string, rows [][]any) ([]byte, error) {
	if len(rows) == 0 || len(cols) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	buf.Grow(len(rows) * 128)
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	obj := make(map[string]any, len(cols))
	for _, row := range rows {
		for i, col := range cols {
			var val any
			if i < len(row) {
				val = row[i]
			}
			obj[col] = normalizeStreamLoadValue(val)
		}
		if err := enc.Encode(obj); err != nil {
			return nil, fmt.Errorf("encode stream load row: %w", err)
		}
	}
	return buf.Bytes(), nil
}

func newStreamLoadLabel(table string) string {
	var rb [6]byte
	_, _ = crand.Read(rb[:])
	safeTable := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, table)
	return fmt.Sprintf("flint_%s_%d_%s", safeTable, time.Now().UTC().UnixNano(), hex.EncodeToString(rb[:]))
}

type streamLoadResponse struct {
	TxnID              int64  `json:"TxnId"`
	Label              string `json:"Label"`
	Status             string `json:"Status"`
	ExistingJobStatus  string `json:"ExistingJobStatus"`
	Message            string `json:"Message"`
	NumberTotalRows    int64  `json:"NumberTotalRows"`
	NumberLoadedRows   int64  `json:"NumberLoadedRows"`
	NumberFilteredRows int64  `json:"NumberFilteredRows"`
	ErrorURL           string `json:"ErrorURL"`
}

func (l *streamLoader) recordSuccess(mode streamLoadMode, rowCount, payloadBytes int) {
	l.requests.Add(1)
	l.rowsLoaded.Add(uint64(rowCount))
	l.bytesLoaded.Add(uint64(payloadBytes))
	switch mode {
	case streamLoadModeGroupCommitSync:
		l.groupCommitSync.Add(1)
	case streamLoadModeGroupCommitAsync:
		l.groupCommitAsync.Add(1)
	case streamLoadModeLabeled:
		l.labeled.Add(1)
	}
}

func (l *streamLoader) doPUTWithRedirects(ctx context.Context, targetURL string, cols []string, payload []byte, mode streamLoadMode, label string) (int, []byte, error) {
	curURL := targetURL
	columnsHdr := formatDorisIdentList(cols)

	for hop := 0; hop <= maxStreamLoadRedirects; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, curURL, bytes.NewReader(payload))
		if err != nil {
			return 0, nil, err
		}
		req.ContentLength = int64(len(payload))
		req.Header.Set("Expect", "100-continue")
		req.Header.Set("Content-Type", "application/x-ndjson")
		req.Header.Set("format", "json")
		req.Header.Set("read_json_by_line", "true")
		req.Header.Set("columns", columnsHdr)
		req.Header.Set("max_filter_ratio", "0")
		switch mode {
		case streamLoadModeGroupCommitSync:
			req.Header.Set("group_commit", "sync_mode")
		case streamLoadModeGroupCommitAsync:
			req.Header.Set("group_commit", "async_mode")
		case streamLoadModeLabeled:
			req.Header.Set("label", label)
		}
		if l.user != "" {
			req.SetBasicAuth(l.user, l.password)
		}

		resp, err := l.client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxStreamLoadResponseBytes))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect {
			if hop == maxStreamLoadRedirects {
				return resp.StatusCode, body, fmt.Errorf("doris stream load exceeded %d redirects", maxStreamLoadRedirects)
			}
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			if loc == "" {
				return resp.StatusCode, body, fmt.Errorf("doris stream load redirect %d missing Location header", resp.StatusCode)
			}
			nextURL, parseErr := l.baseURL.Parse(loc)
			if parseErr != nil {
				return resp.StatusCode, body, fmt.Errorf("doris stream load invalid redirect Location %q: %w", loc, parseErr)
			}
			scheme := strings.ToLower(strings.TrimSpace(nextURL.Scheme))
			if (scheme != "http" && scheme != "https") || strings.TrimSpace(nextURL.Host) == "" {
				return resp.StatusCode, body, fmt.Errorf("doris stream load rejected redirect target %q", nextURL.String())
			}
			l.redirects.Add(1)
			curURL = nextURL.String()
			continue
		}
		if readErr != nil {
			return resp.StatusCode, body, readErr
		}
		return resp.StatusCode, body, nil
	}
	return 0, nil, fmt.Errorf("doris stream load redirect loop")
}

func (l *streamLoader) load(
	ctx context.Context,
	db, table string,
	cols []string,
	rows [][]any,
	mode streamLoadMode,
	maxAttempts int,
	retryBaseDelay time.Duration,
) error {
	if len(rows) == 0 || len(cols) == 0 {
		return nil
	}
	payload, err := encodeStreamLoadNDJSON(cols, rows)
	if err != nil {
		l.errs.Add(1)
		return err
	}

	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if retryBaseDelay <= 0 {
		retryBaseDelay = defaultWriteRetryBaseDelay
	}

	targetURL := fmt.Sprintf("%s/api/%s/%s/_stream_load", l.baseURLStr, url.PathEscape(db), url.PathEscape(table))
	var label string
	if mode == streamLoadModeLabeled {
		label = newStreamLoadLabel(table)
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		statusCode, body, reqErr := l.doPUTWithRedirects(ctx, targetURL, cols, payload, mode, label)
		if reqErr != nil {
			if ctx.Err() != nil {
				l.errs.Add(1)
				return ctx.Err()
			}
			lastErr = fmt.Errorf("doris stream load %s.%s request failed: %w", db, table, reqErr)
			if attempt+1 < maxAttempts {
				l.retries.Add(1)
				if err := dorisRetryBackoff(ctx, attempt, retryBaseDelay); err != nil {
					l.errs.Add(1)
					return err
				}
				continue
			}
			l.errs.Add(1)
			return lastErr
		}

		if statusCode >= http.StatusInternalServerError {
			lastErr = fmt.Errorf("doris stream load %s.%s returned HTTP %s: %s", db, table, strconv.Itoa(statusCode), strings.TrimSpace(string(body)))
			if attempt+1 < maxAttempts {
				l.retries.Add(1)
				if err := dorisRetryBackoff(ctx, attempt, retryBaseDelay); err != nil {
					l.errs.Add(1)
					return err
				}
				continue
			}
			l.errs.Add(1)
			return lastErr
		}

		var slResp streamLoadResponse
		if unmarshalErr := json.Unmarshal(body, &slResp); unmarshalErr != nil {
			l.errs.Add(1)
			return fmt.Errorf("doris stream load %s.%s decode response (HTTP %d): %w (%s)", db, table, statusCode, unmarshalErr, strings.TrimSpace(string(body)))
		}
		if statusCode < 200 || statusCode >= 300 {
			l.errs.Add(1)
			return fmt.Errorf("doris stream load %s.%s HTTP %d (%s): %s", db, table, statusCode, slResp.Status, slResp.Message)
		}

		switch {
		case strings.EqualFold(slResp.Status, "Success") && slResp.NumberFilteredRows == 0:
			l.recordSuccess(mode, len(rows), len(payload))
			return nil

		case strings.EqualFold(slResp.Status, "Label Already Exists"):
			existing := strings.ToUpper(strings.TrimSpace(slResp.ExistingJobStatus))
			if existing == "VISIBLE" || existing == "FINISHED" {
				l.recordSuccess(mode, len(rows), len(payload))
				return nil
			}
			lastErr = fmt.Errorf("doris stream load %s.%s label %q already exists (status=%s): %s", db, table, label, slResp.ExistingJobStatus, slResp.Message)
			if attempt+1 < maxAttempts {
				if existing != "PREPARE" && existing != "COMMITTED" {
					label = newStreamLoadLabel(table)
				}
				l.retries.Add(1)
				if err := dorisRetryBackoff(ctx, attempt, retryBaseDelay); err != nil {
					l.errs.Add(1)
					return err
				}
				continue
			}
			l.errs.Add(1)
			return lastErr

		default:
			errMsg := fmt.Errorf("doris stream load %s.%s failed (%s, filtered=%d, error_url=%s): %s", db, table, slResp.Status, slResp.NumberFilteredRows, slResp.ErrorURL, slResp.Message)
			if isDorisRetryableWriteError(errMsg) && attempt+1 < maxAttempts {
				lastErr = errMsg
				if mode == streamLoadModeLabeled {
					label = newStreamLoadLabel(table)
				}
				l.retries.Add(1)
				if err := dorisRetryBackoff(ctx, attempt, retryBaseDelay); err != nil {
					l.errs.Add(1)
					return err
				}
				continue
			}
			l.errs.Add(1)
			return errMsg
		}
	}
	l.errs.Add(1)
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("doris stream load %s.%s failed", db, table)
}
