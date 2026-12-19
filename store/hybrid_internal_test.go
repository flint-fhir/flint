package store

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHybridStore_BoundedTrackedReplicationVersions(t *testing.T) {
	hyb := NewHybridStore(nil, nil)
	hyb.maxRepVerEntries = 8

	for i := range 20 {
		hyb.recordReplicatedVersion(fmt.Sprintf("t1|Patient|p-%d", i), 1)
	}
	assert.LessOrEqual(t, len(hyb.lastRepVer), 8)
	assert.LessOrEqual(t, len(hyb.repVerOrder), 8)
	assert.Equal(t, 8, len(hyb.lastRepVer))
	assert.Equal(t, 8, len(hyb.repVerOrder))

	// Updating an existing tracked key must not grow the map or order slice.
	hyb.recordReplicatedVersion("t1|Patient|p-19", 2)
	assert.Equal(t, 8, len(hyb.lastRepVer))
	assert.Equal(t, 8, len(hyb.repVerOrder))
	assert.Equal(t, 2, hyb.lastRepVer["t1|Patient|p-19"])

	// Stale version is rejected; equal/newer version is allowed.
	assert.False(t, hyb.canApplyReplicatedVersion("t1|Patient|p-19", 1))
	assert.True(t, hyb.canApplyReplicatedVersion("t1|Patient|p-19", 2))
	assert.True(t, hyb.canApplyReplicatedVersion("t1|Patient|p-19", 3))

	// Targeted clear removes from both map and order slice.
	hyb.clearReplicatedVersions("t1", "Patient", "p-19")
	assert.Equal(t, 7, len(hyb.lastRepVer))
	assert.Equal(t, 7, len(hyb.repVerOrder))

	// Full clear resets both map and order slice.
	hyb.clearReplicatedVersions("", "", "")
	assert.Empty(t, hyb.lastRepVer)
	assert.Empty(t, hyb.repVerOrder)
}
