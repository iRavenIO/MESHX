package multipath

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewMultipathScheduler(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()

	scheduler := NewMultipathScheduler(cache, logger)
	assert.NotNil(t, scheduler)
	assert.Equal(t, cache, scheduler.pathCache)
}

func TestSchedulerRegisterPath(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	pathID := generatePathID()
	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.1,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.RegisterPath(pathID, metrics)

	state, exists := scheduler.GetPathState(pathID)
	require.True(t, exists)
	assert.Equal(t, pathID, state.PathID)
	assert.Equal(t, metrics, state.Metrics)
}

func TestSelectPathNoHealthyPaths(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	_, err := scheduler.SelectPath(exitNode, 0)
	assert.ErrorIs(t, err, ErrNoHealthyPaths)
}

func TestSelectPath(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add path to cache
	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)

	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.0,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	cache.UpdateMetrics(path.ID, metrics)

	selectedPathID, err := scheduler.SelectPath(exitNode, 0)
	require.NoError(t, err)
	assert.Equal(t, path.ID, selectedPathID)

	// Check inflight was incremented
	state, exists := scheduler.GetPathState(path.ID)
	require.True(t, exists)
	assert.Equal(t, 1, state.ChunksInFlight)
}

func TestOnChunkAck(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	pathID := generatePathID()
	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.0,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.RegisterPath(pathID, metrics)

	// Set inflight count
	scheduler.mu.Lock()
	scheduler.paths[pathID].ChunksInFlight = 5
	scheduler.mu.Unlock()

	// Process ack
	scheduler.OnChunkAck(pathID, 120*time.Millisecond)

	state, exists := scheduler.GetPathState(pathID)
	require.True(t, exists)
	assert.Equal(t, 4, state.ChunksInFlight)
	assert.Greater(t, state.EstimatedRTT, time.Duration(0))
}

func TestOnChunkLoss(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	pathID := generatePathID()
	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.0,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.RegisterPath(pathID, metrics)

	initialScore := scheduler.paths[pathID].Score

	// Set inflight count
	scheduler.mu.Lock()
	scheduler.paths[pathID].ChunksInFlight = 5
	scheduler.mu.Unlock()

	// Process loss
	scheduler.OnChunkLoss(pathID)

	state, exists := scheduler.GetPathState(pathID)
	require.True(t, exists)
	assert.Equal(t, 4, state.ChunksInFlight)
	assert.Less(t, state.Score, initialScore) // Score reduced
}

func TestUpdatePathMetrics(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	pathID := generatePathID()
	oldMetrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.1,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.RegisterPath(pathID, oldMetrics)

	newMetrics := &PathMetrics{
		RTT:       50 * time.Millisecond,
		Loss:      0.05,
		Bandwidth: 2000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.UpdatePathMetrics(pathID, newMetrics)

	state, exists := scheduler.GetPathState(pathID)
	require.True(t, exists)
	assert.Equal(t, newMetrics, state.Metrics)
	assert.Equal(t, newMetrics.RTT, state.EstimatedRTT)
}

func TestSchedulerRemovePath(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	pathID := generatePathID()
	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.0,
		Bandwidth: 1000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	scheduler.RegisterPath(pathID, metrics)

	_, exists := scheduler.GetPathState(pathID)
	assert.True(t, exists)

	scheduler.RemovePath(pathID)

	_, exists = scheduler.GetPathState(pathID)
	assert.False(t, exists)
}

func TestGetStats(t *testing.T) {
	cache := NewPathCache()
	logger := zap.NewNop()
	scheduler := NewMultipathScheduler(cache, logger)

	// Register multiple paths
	for i := 0; i < 3; i++ {
		pathID := generatePathID()
		metrics := &PathMetrics{
			RTT:       time.Duration(100+i*10) * time.Millisecond,
			Loss:      float64(i) * 0.05,
			Bandwidth: 1000000,
			LastProbe: time.Now(),
			Healthy:   true,
		}
		scheduler.RegisterPath(pathID, metrics)
	}

	stats := scheduler.GetStats()
	assert.Len(t, stats, 3)
}
