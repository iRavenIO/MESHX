package gossip

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAdminAntiEntropyEngine(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()
	engine := NewAdminAntiEntropyEngine(config)

	require.NotNil(t, engine)
	assert.True(t, engine.config.Enabled)
	assert.Equal(t, 60*time.Second, engine.config.SyncInterval)
	assert.Equal(t, uint64(1000), engine.config.MaxEpochGap)
}

func TestAdminAntiEntropyEngine_UpdatePeerEpoch(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerID := NodeID{1, 2, 3}

	// Update to epoch 10
	engine.UpdatePeerEpoch(peerID, 10)
	assert.Equal(t, uint64(10), engine.peerMaxEpochs[peerID])

	// Update to epoch 5 (should be ignored)
	engine.UpdatePeerEpoch(peerID, 5)
	assert.Equal(t, uint64(10), engine.peerMaxEpochs[peerID])

	// Update to epoch 20 (should update)
	engine.UpdatePeerEpoch(peerID, 20)
	assert.Equal(t, uint64(20), engine.peerMaxEpochs[peerID])
}

func TestAdminAntiEntropyEngine_ComputeLocalDigest(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	digest := engine.ComputeLocalDigest(100, 50)

	assert.Equal(t, uint64(100), digest.MaxEpoch)
	assert.Equal(t, 50, digest.ArtifactCount)
	assert.WithinDuration(t, time.Now(), digest.Timestamp, 1*time.Second)
}

func TestAdminAntiEntropyEngine_ShouldSyncWithPeer_FirstTime(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerID := NodeID{1, 2, 3}

	// Should sync (never synced before)
	assert.True(t, engine.ShouldSyncWithPeer(peerID))
}

func TestAdminAntiEntropyEngine_ShouldSyncWithPeer_Disabled(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()
	config.Enabled = false
	engine := NewAdminAntiEntropyEngine(config)

	peerID := NodeID{1, 2, 3}

	// Should not sync (disabled)
	assert.False(t, engine.ShouldSyncWithPeer(peerID))
}

func TestAdminAntiEntropyEngine_ShouldSyncWithPeer_Recentlysynced(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()
	config.SyncInterval = 1 * time.Hour // Long interval
	engine := NewAdminAntiEntropyEngine(config)

	peerID := NodeID{1, 2, 3}

	// Record sync
	engine.RecordSyncRequest(peerID)

	// Should not sync yet (too soon)
	assert.False(t, engine.ShouldSyncWithPeer(peerID))
}

func TestAdminAntiEntropyEngine_ShouldSyncWithPeer_AfterInterval(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()
	config.SyncInterval = 10 * time.Millisecond // Very short for testing
	engine := NewAdminAntiEntropyEngine(config)

	peerID := NodeID{1, 2, 3}

	// Record sync
	engine.RecordSyncRequest(peerID)

	// Wait for interval
	time.Sleep(15 * time.Millisecond)

	// Should sync now
	assert.True(t, engine.ShouldSyncWithPeer(peerID))
}

func TestAdminAntiEntropyEngine_ComputeSyncRequest_PeerAhead(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerDigest := &AdminEpochDigest{
		MaxEpoch:      200,
		ArtifactCount: 100,
	}

	myMaxEpoch := uint64(100)

	req := engine.ComputeSyncRequest(peerDigest, myMaxEpoch)

	require.NotNil(t, req)
	assert.Equal(t, uint64(101), req.FromEpoch)
	assert.Equal(t, uint64(200), req.ToEpoch)
}

func TestAdminAntiEntropyEngine_ComputeSyncRequest_PeerBehind(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerDigest := &AdminEpochDigest{
		MaxEpoch:      50,
		ArtifactCount: 30,
	}

	myMaxEpoch := uint64(100)

	req := engine.ComputeSyncRequest(peerDigest, myMaxEpoch)

	// No sync needed (peer is behind)
	assert.Nil(t, req)
}

func TestAdminAntiEntropyEngine_ComputeSyncRequest_LargeGap(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()
	config.MaxEpochGap = 100 // Limit gap to 100 epochs
	engine := NewAdminAntiEntropyEngine(config)

	peerDigest := &AdminEpochDigest{
		MaxEpoch:      1500,
		ArtifactCount: 800,
	}

	myMaxEpoch := uint64(100)

	req := engine.ComputeSyncRequest(peerDigest, myMaxEpoch)

	require.NotNil(t, req)
	assert.Equal(t, uint64(101), req.FromEpoch)
	assert.Equal(t, uint64(200), req.ToEpoch) // Capped to 101 + 100 - 1
}

func TestAdminAntiEntropyEngine_RecordSyncRequest(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerID := NodeID{1, 2, 3}

	// Record sync
	engine.RecordSyncRequest(peerID)

	assert.Equal(t, uint64(1), engine.syncRequestsSent)
	assert.NotZero(t, engine.lastSyncTime[peerID])
}

func TestAdminAntiEntropyEngine_RecordSyncResponse(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	// Record response with 5 artifacts
	engine.RecordSyncResponse(5)

	assert.Equal(t, uint64(1), engine.syncResponsesSent)
	assert.Equal(t, uint64(5), engine.artifactsSynced)

	// Record another response with 3 artifacts
	engine.RecordSyncResponse(3)

	assert.Equal(t, uint64(2), engine.syncResponsesSent)
	assert.Equal(t, uint64(8), engine.artifactsSynced)
}

func TestAdminAntiEntropyEngine_GetStats(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peer1 := NodeID{1}
	peer2 := NodeID{2}

	engine.UpdatePeerEpoch(peer1, 10)
	engine.UpdatePeerEpoch(peer2, 20)
	engine.RecordSyncRequest(peer1)
	engine.RecordSyncResponse(5)

	stats := engine.GetStats()

	assert.Equal(t, uint64(1), stats.SyncRequestsSent)
	assert.Equal(t, uint64(1), stats.SyncResponsesSent)
	assert.Equal(t, uint64(5), stats.ArtifactsSynced)
	assert.Equal(t, 2, stats.TrackedPeers)
}

func TestAdminAntiEntropyEngine_Reset(t *testing.T) {
	engine := NewAdminAntiEntropyEngine(DefaultAdminAntiEntropyConfig())

	peerID := NodeID{1, 2, 3}

	// Add some state
	engine.UpdatePeerEpoch(peerID, 10)
	engine.RecordSyncRequest(peerID)
	engine.RecordSyncResponse(5)

	// Reset
	engine.Reset()

	// Verify cleared
	assert.Empty(t, engine.peerMaxEpochs)
	assert.Empty(t, engine.lastSyncTime)

	stats := engine.GetStats()
	assert.Equal(t, uint64(0), stats.SyncRequestsSent)
	assert.Equal(t, uint64(0), stats.SyncResponsesSent)
	assert.Equal(t, uint64(0), stats.ArtifactsSynced)
	assert.Equal(t, 0, stats.TrackedPeers)
}

func TestDefaultAdminAntiEntropyConfig(t *testing.T) {
	config := DefaultAdminAntiEntropyConfig()

	assert.True(t, config.Enabled)
	assert.Equal(t, 60*time.Second, config.SyncInterval)
	assert.Equal(t, uint64(1000), config.MaxEpochGap)
}
