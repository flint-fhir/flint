package shlink

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManager_EvictsExpiredRevokedAndOldestInMemoryLinks(t *testing.T) {
	m := NewManager()
	now := time.Now().UTC()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.links["expired"] = &storedLink{
		ID:        "expired",
		CreatedAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-1 * time.Hour),
	}
	m.links["revoked"] = &storedLink{
		ID:        "revoked",
		CreatedAt: now.Add(-2 * time.Hour),
		Revoked:   true,
	}
	m.links["oldest-live"] = &storedLink{
		ID:        "oldest-live",
		CreatedAt: now.Add(-30 * time.Minute),
		ExpiresAt: now.Add(time.Hour),
	}
	for i := 1; i < maxInMemoryLinks; i++ {
		id := fmt.Sprintf("live-%d", i)
		m.links[id] = &storedLink{
			ID:        id,
			CreatedAt: now.Add(-time.Duration(i) * time.Millisecond),
			ExpiresAt: now.Add(time.Hour),
		}
	}
	require.Equal(t, maxInMemoryLinks+2, len(m.links))

	// Expired and revoked links are purged; with maxInMemoryLinks live entries
	// still present, the oldest live link is also evicted to make room for a new insert.
	m.evictLinksLocked(now)
	_, hasExpired := m.links["expired"]
	_, hasRevoked := m.links["revoked"]
	_, hasOldest := m.links["oldest-live"]
	assert.False(t, hasExpired)
	assert.False(t, hasRevoked)
	assert.False(t, hasOldest)
	assert.Equal(t, maxInMemoryLinks-1, len(m.links))

	// Below capacity, subsequent eviction leaves live entries intact.
	m.evictLinksLocked(now)
	assert.Equal(t, maxInMemoryLinks-1, len(m.links))
}
