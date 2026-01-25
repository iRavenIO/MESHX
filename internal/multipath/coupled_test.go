package multipath

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewCoupledCC(t *testing.T) {
	cc := NewCoupledCC()
	assert.NotNil(t, cc)
	assert.Equal(t, 1.0, cc.alpha)
}

func TestCoupledRegisterPath(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	cc.mu.RLock()
	_, exists := cc.pathStates[pathID]
	cc.mu.RUnlock()

	assert.True(t, exists)
}

func TestCoupledRemovePath(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	cc.mu.RLock()
	_, exists := cc.pathStates[pathID]
	cc.mu.RUnlock()
	assert.True(t, exists)

	cc.RemovePath(pathID)

	cc.mu.RLock()
	_, exists = cc.pathStates[pathID]
	cc.mu.RUnlock()
	assert.False(t, exists)
}

func TestOnAck(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	now := time.Now()
	cc.OnAck(pathID, 100, 100*time.Millisecond, now)

	// Should update coupled parameters
	assert.Greater(t, cc.totalCwnd, 0.0)
}

func TestUpdateCoupledParameters(t *testing.T) {
	cc := NewCoupledCC()

	// Register multiple paths
	for i := 0; i < 3; i++ {
		pathID := generatePathID()
		bbr := NewBBRState()
		cc.RegisterPath(pathID, bbr)
	}

	cc.mu.Lock()
	cc.updateCoupledParameters()
	cc.mu.Unlock()

	assert.Greater(t, cc.totalCwnd, 0.0)
	assert.Greater(t, cc.totalBandwidth, 0.0)
}

func TestCalculateAlpha(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	cc.mu.Lock()
	alpha := cc.calculateAlpha()
	cc.mu.Unlock()

	// Alpha should be bounded
	assert.GreaterOrEqual(t, alpha, 0.1)
	assert.LessOrEqual(t, alpha, 10.0)
}

func TestGetPathCwnd(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	cwnd := cc.GetPathCwnd(pathID)
	assert.Equal(t, float64(InitialCwnd), cwnd)
}

func TestGetTotalCwnd(t *testing.T) {
	cc := NewCoupledCC()

	// Register multiple paths
	numPaths := 3
	for i := 0; i < numPaths; i++ {
		pathID := generatePathID()
		bbr := NewBBRState()
		cc.RegisterPath(pathID, bbr)
	}

	totalCwnd := cc.GetTotalCwnd()
	assert.Equal(t, float64(InitialCwnd*numPaths), totalCwnd)
}

func TestGetAlpha(t *testing.T) {
	cc := NewCoupledCC()

	alpha := cc.GetAlpha()
	assert.Equal(t, 1.0, alpha)
}

func TestBalancePaths(t *testing.T) {
	cc := NewCoupledCC()

	// Register paths with different bandwidths
	paths := make([]PathID, 3)
	for i := 0; i < 3; i++ {
		pathID := generatePathID()
		bbr := NewBBRState()

		// Set different bandwidths
		bbr.mu.Lock()
		bbr.btlBw = float64(i+1) * 1000000.0
		bbr.mu.Unlock()

		cc.RegisterPath(pathID, bbr)
		paths[i] = pathID
	}

	cc.mu.Lock()
	cc.updateCoupledParameters()
	cc.mu.Unlock()

	weights := cc.BalancePaths()

	// Weights should sum to ~1.0
	totalWeight := 0.0
	for _, weight := range weights {
		totalWeight += weight
		assert.GreaterOrEqual(t, weight, 0.0)
		assert.LessOrEqual(t, weight, 1.0)
	}

	assert.InDelta(t, 1.0, totalWeight, 0.01)
}

func TestGetPathMetrics(t *testing.T) {
	cc := NewCoupledCC()

	numPaths := 2
	for i := 0; i < numPaths; i++ {
		pathID := generatePathID()
		bbr := NewBBRState()
		cc.RegisterPath(pathID, bbr)
	}

	metrics := cc.GetPathMetrics()
	assert.Len(t, metrics, numPaths)

	for _, m := range metrics {
		assert.NotNil(t, m)
		assert.Greater(t, m.Cwnd, 0.0)
		assert.Greater(t, m.PacingRate, 0.0)
	}
}

func TestShouldUsePath(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	shouldUse := cc.ShouldUsePath(pathID)
	assert.True(t, shouldUse)

	// Set very high RTT
	bbr.mu.Lock()
	bbr.rtProp = 10 * time.Second
	bbr.mu.Unlock()

	shouldUse = cc.ShouldUsePath(pathID)
	assert.False(t, shouldUse)
}

func TestGetBestPath(t *testing.T) {
	cc := NewCoupledCC()

	// Register paths with different throughputs
	bestPathID := generatePathID()
	bestBBR := NewBBRState()
	bestBBR.mu.Lock()
	bestBBR.btlBw = 5000000.0 // 5 MB/s
	bestBBR.rtProp = 50 * time.Millisecond
	bestBBR.mu.Unlock()

	cc.RegisterPath(bestPathID, bestBBR)

	// Register worse path
	worsePathID := generatePathID()
	worseBBR := NewBBRState()
	worseBBR.mu.Lock()
	worseBBR.btlBw = 1000000.0 // 1 MB/s
	worseBBR.rtProp = 100 * time.Millisecond
	worseBBR.mu.Unlock()

	cc.RegisterPath(worsePathID, worseBBR)

	selectedPathID, exists := cc.GetBestPath()
	require.True(t, exists)
	assert.Equal(t, bestPathID, selectedPathID)
}

func TestAdaptToLoss(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	initialCwnd := cc.GetPathCwnd(pathID)

	// Simulate 20% loss
	cc.AdaptToLoss(pathID, 0.2)

	newCwnd := cc.GetPathCwnd(pathID)
	assert.Less(t, newCwnd, initialCwnd)
	assert.GreaterOrEqual(t, newCwnd, float64(ProbeRTTCwnd))
}

func TestBalancePathsEqualWhenNoBandwidth(t *testing.T) {
	cc := NewCoupledCC()

	numPaths := 3
	for i := 0; i < numPaths; i++ {
		pathID := generatePathID()
		bbr := NewBBRState()

		// Set zero bandwidth
		bbr.mu.Lock()
		bbr.btlBw = 0
		bbr.mu.Unlock()

		cc.RegisterPath(pathID, bbr)
	}

	cc.mu.Lock()
	cc.updateCoupledParameters()
	cc.mu.Unlock()

	weights := cc.BalancePaths()

	// Should have equal weights
	expectedWeight := 1.0 / float64(numPaths)
	for _, weight := range weights {
		assert.InDelta(t, expectedWeight, weight, 0.01)
	}
}

func TestApplyCoupledControl(t *testing.T) {
	cc := NewCoupledCC()

	pathID := generatePathID()
	bbr := NewBBRState()

	cc.RegisterPath(pathID, bbr)

	initialCwnd := bbr.GetCwnd()

	cc.mu.Lock()
	cc.applyCoupledControl(pathID)
	cc.mu.Unlock()

	newCwnd := bbr.GetCwnd()

	// Cwnd should have been adjusted
	assert.NotEqual(t, initialCwnd, newCwnd)
}
