package controlplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStalenessDetectorFresh(t *testing.T) {
	detector := NewStalenessDetector(24*time.Hour, 72*time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)
	peerHints := map[crypto.NodeID]uint64{}

	state := detector.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, StateFresh, state)
}

func TestStalenessDetectorStaleByTime(t *testing.T) {
	detector := NewStalenessDetector(1*time.Hour, 24*time.Hour)

	// Simulate receiving an update 2 hours ago
	detector.lastUpdateTime = time.Now().Add(-2 * time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)
	peerHints := map[crypto.NodeID]uint64{}

	state := detector.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, StateStale, state)
}

func TestStalenessDetectorTooStaleByTime(t *testing.T) {
	detector := NewStalenessDetector(1*time.Hour, 24*time.Hour)

	// Simulate receiving an update 48 hours ago
	detector.lastUpdateTime = time.Now().Add(-48 * time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)
	peerHints := map[crypto.NodeID]uint64{}

	state := detector.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, StateTooStale, state)
}

func TestStalenessDetectorStaleByEpoch(t *testing.T) {
	detector := NewStalenessDetector(24*time.Hour, 72*time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)

	// Peers are ahead by 50 epochs
	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	peerHints := map[crypto.NodeID]uint64{
		nodeKey.NodeID(): 1050,
	}

	state := detector.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, StateStale, state)
}

func TestStalenessDetectorTooStaleByEpoch(t *testing.T) {
	detector := NewStalenessDetector(24*time.Hour, 72*time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)

	// Peers are ahead by 200 epochs
	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	peerHints := map[crypto.NodeID]uint64{
		nodeKey.NodeID(): 1200,
	}

	state := detector.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, StateTooStale, state)
}

func TestStalenessDetectorUpdateReceived(t *testing.T) {
	detector := NewStalenessDetector(1*time.Hour, 24*time.Hour)

	// Simulate old update
	detector.lastUpdateTime = time.Now().Add(-2 * time.Hour)

	myEpoch := uint64(1000)
	peerHints := map[crypto.NodeID]uint64{}

	// Should be stale
	state := detector.ComputeStaleness(time.Now(), myEpoch, peerHints)
	assert.Equal(t, StateStale, state)

	// Receive an update
	detector.UpdateReceived()

	// Should be fresh now
	state = detector.ComputeStaleness(time.Now(), myEpoch, peerHints)
	assert.Equal(t, StateFresh, state)
}

func TestStalenessStateFresh(t *testing.T) {
	detector := NewStalenessDetector(24*time.Hour, 72*time.Hour)

	now := time.Now()
	myEpoch := uint64(1000)
	peerHints := map[crypto.NodeID]uint64{}

	assert.True(t, detector.IsFresh(now, myEpoch, peerHints))
	assert.False(t, detector.IsStale(now, myEpoch, peerHints))
	assert.False(t, detector.IsTooStale(now, myEpoch, peerHints))
}

func TestStalenessStateString(t *testing.T) {
	assert.Equal(t, "FRESH", StateFresh.String())
	assert.Equal(t, "STALE", StateStale.String())
	assert.Equal(t, "TOO_STALE", StateTooStale.String())
}

func TestTimeSinceLastUpdate(t *testing.T) {
	detector := NewStalenessDetector(24*time.Hour, 72*time.Hour)

	// Set last update to 1 hour ago
	oneHourAgo := time.Now().Add(-1 * time.Hour)
	detector.lastUpdateTime = oneHourAgo

	duration := detector.TimeSinceLastUpdate(time.Now())
	assert.InDelta(t, 1*time.Hour, duration, float64(1*time.Second))
}
