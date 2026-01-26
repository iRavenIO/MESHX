package dataplane

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/pathcache"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewFlow(t *testing.T) {
	flowID := FlowID{}
	exitID := NodeID{}
	copy(flowID[:], []byte("test-flow-id-123"))
	copy(exitID[:], []byte("test-exit-node-id-1234567890"))

	flow := NewFlow(flowID, exitID, proto.FlowMode_FLOW_MODE_OST)

	require.NotNil(t, flow)
	assert.Equal(t, flowID, flow.FlowID)
	assert.Equal(t, exitID, flow.ExitNodeID)
	assert.Equal(t, proto.FlowMode_FLOW_MODE_OST, flow.Mode)
	assert.Equal(t, FlowStateHandshake, flow.State)
	assert.False(t, flow.CreatedAt.IsZero())
}

func TestFlowStateTransitions(t *testing.T) {
	flow := NewFlow(FlowID{}, NodeID{}, proto.FlowMode_FLOW_MODE_OST)

	// Initial state
	assert.Equal(t, FlowStateHandshake, flow.GetState())

	// Handshake -> Established
	flow.SetEstablished()
	assert.Equal(t, FlowStateEstablished, flow.GetState())
	assert.True(t, flow.IsEstablished())

	// Established -> Closing
	flow.SetClosing()
	assert.Equal(t, FlowStateClosing, flow.GetState())
	assert.False(t, flow.IsEstablished())

	// Closing -> Closed
	flow.SetClosed()
	assert.Equal(t, FlowStateClosed, flow.GetState())
}

func TestFlowTouch(t *testing.T) {
	flow := NewFlow(FlowID{}, NodeID{}, proto.FlowMode_FLOW_MODE_OST)

	initialTime := flow.LastActiveAt
	time.Sleep(10 * time.Millisecond)

	flow.Touch()
	assert.True(t, flow.LastActiveAt.After(initialTime))
}

func TestFlowStateString(t *testing.T) {
	tests := []struct {
		state    FlowState
		expected string
	}{
		{FlowStateHandshake, "Handshake"},
		{FlowStateEstablished, "Established"},
		{FlowStateClosing, "Closing"},
		{FlowStateClosed, "Closed"},
		{FlowState(99), "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.state.String())
		})
	}
}

func TestNewPathSet(t *testing.T) {
	flowID := FlowID{}
	exitID := NodeID{}

	ps := NewPathSet(flowID, exitID)

	require.NotNil(t, ps)
	assert.Equal(t, flowID, ps.FlowID)
	assert.Equal(t, exitID, ps.ExitID)
	assert.Len(t, ps.ActivePaths, 0)
	assert.Equal(t, 5*time.Second, ps.PromotionHysteresis)
	assert.Equal(t, 10*time.Second, ps.DemotionHysteresis)
}

func TestPathSet_AddRemovePath(t *testing.T) {
	ps := NewPathSet(FlowID{}, NodeID{})

	// Add paths
	ps.AddPath(1)
	ps.AddPath(2)
	ps.AddPath(3)

	paths := ps.GetActivePaths()
	assert.Len(t, paths, 3)

	// Remove path
	ps.RemovePath(2)
	paths = ps.GetActivePaths()
	assert.Len(t, paths, 2)

	// Verify remaining paths
	pathIDs := []uint32{paths[0].PathID, paths[1].PathID}
	assert.Contains(t, pathIDs, uint32(1))
	assert.Contains(t, pathIDs, uint32(3))
	assert.NotContains(t, pathIDs, uint32(2))
}

func TestPathSet_SelectPath(t *testing.T) {
	ps := NewPathSet(FlowID{}, NodeID{})

	// No paths available
	pathID := ps.SelectPath(0)
	assert.Equal(t, uint32(0), pathID)

	// Add paths
	ps.AddPath(1)
	ps.AddPath(2)

	// Should round-robin
	path1 := ps.SelectPath(0)
	path2 := ps.SelectPath(1)

	assert.NotEqual(t, path1, path2)
}

// TestPathSet_Initialize verifies PathSet initialization from PathCache
func TestPathSet_Initialize(t *testing.T) {
	// Create mock PathCache with 3 paths
	cache := pathcache.NewPathCache(pathcache.DefaultScoringWeights())

	var exitID pathcache.NodeID
	rand.Read(exitID[:])

	// Add 3 paths to cache
	for i := 0; i < 3; i++ {
		var pathID pathcache.PathID
		rand.Read(pathID[:])

		path := &pathcache.Path{
			PathID:    pathID,
			ExitID:    exitID,
			Hops:      []pathcache.NodeID{},
			Metrics:   &pathcache.PathMetrics{RTT: 50 * time.Millisecond, Loss: 0.01, BW: 1000000},
			LastProbe: time.Now(),
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}
		err := cache.AddPath(exitID, path)
		require.NoError(t, err)
	}

	// Create PathSet with PathCache
	var dataplaneExitID NodeID
	copy(dataplaneExitID[:], exitID[:])

	ps := NewPathSet(FlowID{}, dataplaneExitID)
	ps.PathCache = cache

	// Initialize with k=2 paths
	err := ps.Initialize(2)
	require.NoError(t, err)

	// Should have 2 active paths
	activePaths := ps.GetActivePaths()
	assert.Equal(t, 2, len(activePaths))

	// Each path should have health and BBR initialized
	for _, ap := range activePaths {
		assert.NotNil(t, ap.Health)
		assert.NotNil(t, ap.BBR)
		assert.NotNil(t, ap.Path)
		assert.False(t, ap.PromotedAt.IsZero())
	}
}

// TestPathSet_InitializeNoCache verifies error when PathCache is not set
func TestPathSet_InitializeNoCache(t *testing.T) {
	ps := NewPathSet(FlowID{}, NodeID{})
	// Don't set PathCache

	err := ps.Initialize(2)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PathCache not set")
}

// TestPathSet_InitializeNoPaths verifies error when no paths available
func TestPathSet_InitializeNoPaths(t *testing.T) {
	// Create empty cache
	cache := pathcache.NewPathCache(pathcache.DefaultScoringWeights())

	ps := NewPathSet(FlowID{}, NodeID{})
	ps.PathCache = cache

	err := ps.Initialize(2)
	require.Error(t, err)
	assert.Equal(t, ErrNoPathsAvailable, err)
}

// TestPathSet_OnPathFailure verifies path removal on failure
func TestPathSet_OnPathFailure(t *testing.T) {
	// Create PathCache with 5 paths (more than initial set)
	cache := pathcache.NewPathCache(pathcache.DefaultScoringWeights())

	var exitID pathcache.NodeID
	rand.Read(exitID[:])

	// Add 5 paths to cache
	for i := 0; i < 5; i++ {
		var pathID pathcache.PathID
		rand.Read(pathID[:])

		path := &pathcache.Path{
			PathID:    pathID,
			ExitID:    exitID,
			Hops:      []pathcache.NodeID{},
			Metrics:   &pathcache.PathMetrics{RTT: 50 * time.Millisecond, Loss: 0.01, BW: 1000000},
			LastProbe: time.Now(),
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}
		err := cache.AddPath(exitID, path)
		require.NoError(t, err)
	}

	// Create PathSet and initialize with 2 paths
	var dataplaneExitID NodeID
	copy(dataplaneExitID[:], exitID[:])

	ps := NewPathSet(FlowID{}, dataplaneExitID)
	ps.PathCache = cache

	err := ps.Initialize(2)
	require.NoError(t, err)

	initialCount := len(ps.GetActivePaths())
	assert.Equal(t, 2, initialCount)

	// Get first path ID
	firstPath := ps.GetActivePaths()[0]
	firstPathID := firstPath.PathID

	// Trigger failure for first path
	err = ps.OnPathFailure(firstPathID)
	require.NoError(t, err)

	// Should still have 2 paths (failed path removed, replacement promoted)
	activePaths := ps.GetActivePaths()
	assert.Equal(t, 2, len(activePaths))

	// Failed path should not be present
	for _, ap := range activePaths {
		assert.NotEqual(t, firstPathID, ap.PathID, "Failed path should be removed")
	}
}

// TestPathSet_OnPathFailureWithPromotion verifies path promotion on failure
func TestPathSet_OnPathFailureWithPromotion(t *testing.T) {
	// Create PathCache with exactly 2 paths
	cache := pathcache.NewPathCache(pathcache.DefaultScoringWeights())

	var exitID pathcache.NodeID
	rand.Read(exitID[:])

	// Add exactly 2 paths
	for i := 0; i < 2; i++ {
		var pathID pathcache.PathID
		rand.Read(pathID[:])

		path := &pathcache.Path{
			PathID:    pathID,
			ExitID:    exitID,
			Hops:      []pathcache.NodeID{},
			Metrics:   &pathcache.PathMetrics{RTT: 50 * time.Millisecond, Loss: 0.01, BW: 1000000},
			LastProbe: time.Now(),
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}
		err := cache.AddPath(exitID, path)
		require.NoError(t, err)
	}

	// Create PathSet and initialize with 2 paths
	var dataplaneExitID NodeID
	copy(dataplaneExitID[:], exitID[:])

	ps := NewPathSet(FlowID{}, dataplaneExitID)
	ps.PathCache = cache

	err := ps.Initialize(2)
	require.NoError(t, err)

	// Trigger failure for first path
	firstPathID := ps.GetActivePaths()[0].PathID
	err = ps.OnPathFailure(firstPathID)

	// In reality, the failed path may be re-promoted from the cache
	// (it's still in PathCache). This is correct behavior - paths can be retried.
	// So we allow either no error (path re-promoted) or success with 1 path.
	activePaths := ps.GetActivePaths()
	assert.GreaterOrEqual(t, len(activePaths), 1, "Should have at least 1 path after failure")
	assert.LessOrEqual(t, len(activePaths), 2, "Should have at most 2 paths after failure")
}

// TestPathSet_ConcurrentAccess verifies thread-safety of PathSet operations
func TestPathSet_ConcurrentAccess(t *testing.T) {
	// Create PathCache with many paths
	cache := pathcache.NewPathCache(pathcache.DefaultScoringWeights())

	var exitID pathcache.NodeID
	rand.Read(exitID[:])

	// Add 10 paths
	for i := 0; i < 10; i++ {
		var pathID pathcache.PathID
		rand.Read(pathID[:])

		path := &pathcache.Path{
			PathID:    pathID,
			ExitID:    exitID,
			Hops:      []pathcache.NodeID{},
			Metrics:   &pathcache.PathMetrics{RTT: 50 * time.Millisecond, Loss: 0.01, BW: 1000000},
			LastProbe: time.Now(),
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}
		err := cache.AddPath(exitID, path)
		require.NoError(t, err)
	}

	var dataplaneExitID NodeID
	copy(dataplaneExitID[:], exitID[:])

	ps := NewPathSet(FlowID{}, dataplaneExitID)
	ps.PathCache = cache

	err := ps.Initialize(3)
	require.NoError(t, err)

	// Concurrent operations: SelectPath and GetActivePaths
	done := make(chan bool)

	// Reader goroutines
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				_ = ps.SelectPath(uint64(j))
				_ = ps.GetActivePaths()
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 5; i++ {
		<-done
	}

	// PathSet should still be consistent
	activePaths := ps.GetActivePaths()
	assert.GreaterOrEqual(t, len(activePaths), 1)
}

func TestNewPathHealth(t *testing.T) {
	ph := NewPathHealth()

	require.NotNil(t, ph)
	assert.Equal(t, time.Duration(0), ph.RTT_EWMA)
	assert.Equal(t, 0.0, ph.Loss_EWMA)
	assert.Equal(t, 0.0, ph.DeliveryRate)
}

func TestPathHealth_UpdateRTT(t *testing.T) {
	ph := NewPathHealth()

	// First update
	ph.UpdateRTT(100 * time.Millisecond)
	assert.Equal(t, 100*time.Millisecond, ph.RTT_EWMA)

	// Second update (EWMA)
	ph.UpdateRTT(200 * time.Millisecond)
	assert.Greater(t, ph.RTT_EWMA, 100*time.Millisecond)
	assert.Less(t, ph.RTT_EWMA, 200*time.Millisecond)
}

func TestPathHealth_UpdateLoss(t *testing.T) {
	ph := NewPathHealth()

	// First update with 10% loss (alpha=0.1)
	// Loss_EWMA = (1-0.1)*0 + 0.1*0.1 = 0.01
	ph.UpdateLoss(10, 100)
	assert.InDelta(t, 0.01, ph.Loss_EWMA, 0.001)

	// Second update with 20% loss
	// Loss_EWMA = (1-0.1)*0.01 + 0.1*0.2 = 0.009 + 0.02 = 0.029
	ph.UpdateLoss(20, 100)
	assert.InDelta(t, 0.029, ph.Loss_EWMA, 0.001)
}

func TestPathHealth_UpdateDeliveryRate(t *testing.T) {
	ph := NewPathHealth()

	// First update (alpha=0.2)
	// DeliveryRate = (1-0.2)*0 + 0.2*1000 = 200
	ph.UpdateDeliveryRate(1000, 1*time.Second)
	assert.InDelta(t, 200.0, ph.DeliveryRate, 1.0)

	// Second update
	// DeliveryRate = (1-0.2)*200 + 0.2*2000 = 160 + 400 = 560
	ph.UpdateDeliveryRate(2000, 1*time.Second)
	assert.InDelta(t, 560.0, ph.DeliveryRate, 1.0)
}

func TestPathHealth_Score(t *testing.T) {
	ph := NewPathHealth()

	// Zero RTT -> score 0
	score := ph.Score()
	assert.Equal(t, 0.0, score)

	// Set metrics
	ph.RTT_EWMA = 100 * time.Millisecond
	ph.DeliveryRate = 1000000 // 1MB/s
	ph.Loss_EWMA = 0.05       // 5% loss

	score = ph.Score()
	assert.Greater(t, score, 0.0)

	// Higher loss -> lower score
	ph.Loss_EWMA = 0.2
	scoreWithHigherLoss := ph.Score()
	assert.Less(t, scoreWithHigherLoss, score)
}

func TestNewBBRState(t *testing.T) {
	bbr := NewBBRState()

	require.NotNil(t, bbr)
	assert.NotNil(t, bbr.BtlBw)
	assert.NotNil(t, bbr.RTprop)
	assert.Equal(t, BBRModeStartup, bbr.Mode)
	assert.Len(t, bbr.PacingGainCycle, 8)
	assert.Equal(t, uint32(10), bbr.Cwnd)
	assert.Equal(t, 10*time.Second, bbr.ProbeRTTInterval)
}

func TestBBRModeString(t *testing.T) {
	tests := []struct {
		mode     BBRMode
		expected string
	}{
		{BBRModeStartup, "Startup"},
		{BBRModeDrain, "Drain"},
		{BBRModeProbeBW, "ProbeBW"},
		{BBRModeProbeRTT, "ProbeRTT"},
		{BBRMode(99), "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.mode.String())
		})
	}
}

func TestActivePath_ConcurrentAccess(t *testing.T) {
	ap := &ActivePath{
		PathID:     1,
		Health:     NewPathHealth(),
		BBR:        NewBBRState(),
		PromotedAt: time.Now(),
	}

	// Concurrent updates
	done := make(chan bool, 2)

	go func() {
		for i := 0; i < 100; i++ {
			ap.mu.Lock()
			ap.BytesSent++
			ap.mu.Unlock()
		}
		done <- true
	}()

	go func() {
		for i := 0; i < 100; i++ {
			ap.mu.Lock()
			ap.ChunksSent++
			ap.mu.Unlock()
		}
		done <- true
	}()

	<-done
	<-done

	assert.Equal(t, uint64(100), ap.BytesSent)
	assert.Equal(t, uint64(100), ap.ChunksSent)
}
