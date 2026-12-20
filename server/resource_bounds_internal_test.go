package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIdempotencyMemCache_EvictsExpiredAndOldest(t *testing.T) {
	s := New(nil, nil)
	t.Cleanup(func() { _ = s.Close() })

	now := time.Now().UTC()
	s.idemMem.mu.Lock()
	defer s.idemMem.mu.Unlock()
	s.idemMem.entries = make(map[string][]byte, maxIdemMemEntries+1)

	expiredRaw, err := json.Marshal(idempotencyStoredRecord{
		CreatedAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-1 * time.Hour),
	})
	require.NoError(t, err)
	s.idemMem.entries["expired"] = expiredRaw

	oldestRaw, err := json.Marshal(idempotencyStoredRecord{
		CreatedAt: now.Add(-30 * time.Minute),
		ExpiresAt: now.Add(time.Hour),
	})
	require.NoError(t, err)
	s.idemMem.entries["oldest"] = oldestRaw

	for i := 1; i < maxIdemMemEntries; i++ {
		liveRaw, mErr := json.Marshal(idempotencyStoredRecord{
			CreatedAt: now.Add(-time.Duration(i) * time.Millisecond),
			ExpiresAt: now.Add(time.Hour),
		})
		require.NoError(t, mErr)
		s.idemMem.entries[fmt.Sprintf("live-%d", i)] = liveRaw
	}
	require.Len(t, s.idemMem.entries, maxIdemMemEntries+1)

	// Eviction removes expired entries and, since 10,000 live entries still hit
	// maxIdemMemEntries, also drops the oldest live entry to make room for one insert.
	s.evictIdemMemLocked(now)
	_, hasExpired := s.idemMem.entries["expired"]
	_, hasOldest := s.idemMem.entries["oldest"]
	assert.False(t, hasExpired)
	assert.False(t, hasOldest)
	assert.Equal(t, maxIdemMemEntries-1, len(s.idemMem.entries))

	// Below capacity, subsequent eviction leaves live entries untouched.
	s.evictIdemMemLocked(now)
	assert.Equal(t, maxIdemMemEntries-1, len(s.idemMem.entries))
}

func TestImportJobsMap_BoundsCapacity(t *testing.T) {
	s := New(nil, nil)
	t.Cleanup(func() { _ = s.Close() })

	now := time.Now().UTC()
	s.importJobs = make(map[string]*importJob, maxStoredImportJobs)
	s.importJobs["imp-oldest"] = &importJob{
		ID:              "imp-oldest",
		Tenant:          "t1",
		TransactionTime: now.Add(-time.Hour),
		Status:          "completed",
	}
	for i := 1; i < maxStoredImportJobs; i++ {
		id := fmt.Sprintf("imp-%d", i)
		s.importJobs[id] = &importJob{
			ID:              id,
			Tenant:          "t1",
			TransactionTime: now.Add(-time.Duration(i) * time.Millisecond),
			Status:          "completed",
		}
	}
	require.Len(t, s.importJobs, maxStoredImportJobs)

	req := httptest.NewRequest(http.MethodPost, "/fhir/r4/t1/$import", nil)
	req.Header.Set("Prefer", "respond-async")
	rec := httptest.NewRecorder()
	s.finalizeBulkImportResponse(rec, req, "t1", 1, map[string]int{"Patient": 1}, nil)
	require.Equal(t, http.StatusAccepted, rec.Code)

	s.importMu.RLock()
	defer s.importMu.RUnlock()
	_, hasOldest := s.importJobs["imp-oldest"]
	assert.False(t, hasOldest)
	assert.Len(t, s.importJobs, maxStoredImportJobs)
}

func TestWSBindTokens_BoundsCapacity(t *testing.T) {
	hub := newSubscriptionWSHub()
	now := time.Now().UTC()

	hub.mu.Lock()
	hub.tokens["wsbt-oldest"] = wsBindToken{
		token:     "wsbt-oldest",
		tenant:    "t1",
		expiresAt: now.Add(time.Minute),
	}
	for i := 1; i < maxWSBindTokens; i++ {
		tok := fmt.Sprintf("wsbt-%d", i)
		hub.tokens[tok] = wsBindToken{
			token:     tok,
			tenant:    "t1",
			expiresAt: now.Add(5*time.Minute + time.Duration(i)*time.Millisecond),
		}
	}
	require.Equal(t, maxWSBindTokens, len(hub.tokens))
	hub.mu.Unlock()

	minted := hub.mintBindToken("t1", []string{"sub-1"}, nil, now)
	require.NotEmpty(t, minted.token)

	hub.mu.RLock()
	defer hub.mu.RUnlock()
	_, hasOldest := hub.tokens["wsbt-oldest"]
	assert.False(t, hasOldest)
	assert.Equal(t, maxWSBindTokens, len(hub.tokens))
}
