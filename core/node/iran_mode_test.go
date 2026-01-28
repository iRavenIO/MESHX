package node

import (
	"fmt"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/testing/iran_simulator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestAdaptiveMode_A_to_B validates transition from Normal to Shaped mode
func TestAdaptiveMode_A_to_B(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultAdaptiveModeConfig()
	cfg.DegradeFailureThreshold = 5
	cfg.HysteresisWindow = 100 * time.Millisecond // Short for testing

	amm := NewAdaptiveModeManager(cfg, logger)

	// Start in Mode A
	assert.Equal(t, ModeA, amm.GetMode())

	// Record 5 consecutive failures
	for i := 0; i < 5; i++ {
		amm.RecordFailure()
	}

	// Wait for hysteresis window
	time.Sleep(150 * time.Millisecond)

	// One more failure should trigger transition
	amm.RecordFailure()

	// Should now be in Mode B
	assert.Equal(t, ModeB, amm.GetMode())
}

// TestAdaptiveMode_B_to_C validates transition from Shaped to Restricted mode
func TestAdaptiveMode_B_to_C(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultAdaptiveModeConfig()
	cfg.DegradeFailureThreshold = 5
	cfg.HysteresisWindow = 100 * time.Millisecond

	amm := NewAdaptiveModeManager(cfg, logger)

	// Force Mode B
	amm.ForceMode(ModeB, "test setup")
	time.Sleep(150 * time.Millisecond)

	// Record failures
	for i := 0; i < 6; i++ {
		amm.RecordFailure()
	}

	// Should degrade to Mode C
	assert.Equal(t, ModeC, amm.GetMode())
}

// TestAdaptiveMode_C_to_D validates transition to DTN mode
func TestAdaptiveMode_C_to_D(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultAdaptiveModeConfig()
	cfg.DegradeFailureThreshold = 5
	cfg.HysteresisWindow = 100 * time.Millisecond

	amm := NewAdaptiveModeManager(cfg, logger)

	// Force Mode C
	amm.ForceMode(ModeC, "test setup")
	time.Sleep(150 * time.Millisecond)

	// Record failures (full blackout)
	for i := 0; i < 6; i++ {
		amm.RecordFailure()
	}

	// Should degrade to Mode D (DTN)
	assert.Equal(t, ModeD, amm.GetMode())
}

// TestAdaptiveMode_SlowUpgrade validates slow recovery path D→C→B→A
func TestAdaptiveMode_SlowUpgrade(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultAdaptiveModeConfig()
	cfg.UpgradeSuccessThreshold = 10 // Lower for testing
	cfg.UpgradeCooldown = 100 * time.Millisecond
	cfg.HysteresisWindow = 100 * time.Millisecond

	amm := NewAdaptiveModeManager(cfg, logger)

	// Start in Mode D
	amm.ForceMode(ModeD, "test setup")
	time.Sleep(150 * time.Millisecond)

	// Record 10 successes → D to C
	for i := 0; i < 10; i++ {
		amm.RecordSuccess()
	}
	time.Sleep(150 * time.Millisecond)
	assert.Equal(t, ModeC, amm.GetMode())

	// Record 10 more successes → C to B
	for i := 0; i < 10; i++ {
		amm.RecordSuccess()
	}
	time.Sleep(150 * time.Millisecond)
	assert.Equal(t, ModeB, amm.GetMode())

	// Record 10 more successes → B to A
	for i := 0; i < 10; i++ {
		amm.RecordSuccess()
	}
	time.Sleep(150 * time.Millisecond)
	assert.Equal(t, ModeA, amm.GetMode())
}

// TestAdaptiveMode_NoOscillation validates hysteresis prevents oscillation
func TestAdaptiveMode_NoOscillation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultAdaptiveModeConfig()
	cfg.DegradeFailureThreshold = 3
	cfg.UpgradeSuccessThreshold = 3
	cfg.HysteresisWindow = 500 * time.Millisecond // Long window

	amm := NewAdaptiveModeManager(cfg, logger)

	// Start in Mode A
	assert.Equal(t, ModeA, amm.GetMode())

	// Record failures to trigger degradation
	for i := 0; i < 4; i++ {
		amm.RecordFailure()
	}

	// Should still be Mode A (hysteresis window not passed)
	assert.Equal(t, ModeA, amm.GetMode())

	// Immediate successes should not upgrade
	for i := 0; i < 4; i++ {
		amm.RecordSuccess()
	}
	assert.Equal(t, ModeA, amm.GetMode())
}

// TestExitHealth_EWMA validates EWMA updates
func TestExitHealth_EWMA(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	eht := NewExitHealthTracker(logger)

	nodeID := gossip.NodeID{1, 2, 3}
	eht.RegisterExit(nodeID, ExitTypeDatacenter, "US")

	// Record success
	eht.RecordSuccess(nodeID)
	health1 := eht.GetExitHealth(nodeID)
	require.NotNil(t, health1)
	assert.Equal(t, 1.0, health1.EWMA) // Should stay at 1.0

	// Record failure
	eht.RecordFailure(nodeID)
	health2 := eht.GetExitHealth(nodeID)
	require.NotNil(t, health2)
	assert.Less(t, health2.EWMA, 1.0) // Should decrease
	assert.Greater(t, health2.EWMA, 0.0)
}

// TestExitHealth_BurnAfterRetries validates burn after max retries
func TestExitHealth_BurnAfterRetries(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	eht := NewExitHealthTracker(logger)

	nodeID := gossip.NodeID{1, 2, 3}
	eht.RegisterExit(nodeID, ExitTypeDatacenter, "US")

	// Record 3 failures (max retries)
	for i := 0; i < 3; i++ {
		eht.RecordFailure(nodeID)
	}

	health := eht.GetExitHealth(nodeID)
	require.NotNil(t, health)
	assert.True(t, health.Burned)
	assert.Equal(t, 3, health.Retries)

	// GetBestExit should not return burned exit
	bestExit := eht.GetBestExit(false, nil)
	assert.Nil(t, bestExit)
}

// TestExitHealth_ResidentialPriority validates residential prioritization
func TestExitHealth_ResidentialPriority(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	eht := NewExitHealthTracker(logger)

	datacenterID := gossip.NodeID{1, 0, 0}
	residentialID := gossip.NodeID{2, 0, 0}

	eht.RegisterExit(datacenterID, ExitTypeDatacenter, "US")
	eht.RegisterExit(residentialID, ExitTypeResidential, "DE")

	// Both have same EWMA initially (1.0)
	// Without priority, datacenter might be selected
	// With priority, residential gets bonus

	bestWithPriority := eht.GetBestExit(true, nil)
	require.NotNil(t, bestWithPriority)
	assert.Equal(t, residentialID, *bestWithPriority)
}

// TestDTNQueue_BoundedSize validates queue capacity enforcement
func TestDTNQueue_BoundedSize(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	dq := NewDTNQueue(logger)
	defer dq.Stop()

	// Fill queue to capacity (1000 messages)
	for i := 0; i < 1000; i++ {
		msg := &DTNMessage{
			ID:      fmt.Sprintf("msg-%04d-0000000000", i), // ID must be at least 16 chars for logging
			Payload: []byte("test"),
			Priority: 1,
		}
		err := dq.Enqueue(msg)
		require.NoError(t, err)
	}

	stats := dq.GetStats()
	assert.Equal(t, 1000, stats.QueueLength)

	// Enqueue one more (should evict oldest)
	msg := &DTNMessage{
		ID:      "extra-0000000000000", // ID must be at least 16 chars
		Payload: []byte("test"),
		Priority: 1,
	}
	err := dq.Enqueue(msg)
	require.NoError(t, err)

	stats = dq.GetStats()
	assert.Equal(t, 1000, stats.QueueLength)
	assert.Equal(t, uint64(1), stats.TotalDropped)
}

// TestDTNQueue_ExponentialBackoff validates retry backoff
func TestDTNQueue_ExponentialBackoff(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	dq := NewDTNQueue(logger)
	defer dq.Stop()

	msg := &DTNMessage{
		ID:      "test-msg-00000000", // ID must be at least 16 chars
		Payload: []byte("test"),
	}
	err := dq.Enqueue(msg)
	require.NoError(t, err)

	// Dequeue
	dequeued := dq.Dequeue()
	require.NotNil(t, dequeued)

	// Record failure (should re-enqueue with backoff)
	dq.RecordDeliveryFailure(dequeued)

	// Immediate dequeue should fail (message in backoff)
	dequeued2 := dq.Dequeue()
	assert.Nil(t, dequeued2)
}

// TestDTNQueue_MaxMessageSize validates 10KB limit
func TestDTNQueue_MaxMessageSize(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	dq := NewDTNQueue(logger)
	defer dq.Stop()

	// 11KB message (too large)
	largePayload := make([]byte, 11*1024)
	msg := &DTNMessage{
		ID:      "large-msg-000000000", // ID must be at least 16 chars
		Payload: largePayload,
	}

	err := dq.Enqueue(msg)
	assert.Error(t, err)
	assert.Equal(t, ErrMessageTooLarge, err)

	stats := dq.GetStats()
	assert.Equal(t, uint64(1), stats.TotalDropped)
}

// TestIranSimulator_SNIFiltering validates SNI filtering simulation
func TestIranSimulator_SNIFiltering(t *testing.T) {
	cfg := iran_simulator.Config{
		Mode: iran_simulator.ModeSNIFiltering,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(cfg)

	// Connection with SNI should be blocked
	blocked, reason := sim.ShouldBlock("1.2.3.4:443", "example.com")
	assert.True(t, blocked)
	assert.Equal(t, "SNI filtered", reason)

	// Connection without SNI should pass
	blocked2, _ := sim.ShouldBlock("1.2.3.4:443", "")
	assert.False(t, blocked2)
}

// TestIranSimulator_16KBCurtain validates 16KB curtain simulation
func TestIranSimulator_16KBCurtain(t *testing.T) {
	cfg := iran_simulator.Config{
		Mode: iran_simulator.Mode16KBCurtain,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(cfg)

	connID := "conn-123"

	// Before 16KB: should not stall
	stall1 := sim.ShouldStall(connID, 8000)
	assert.False(t, stall1)

	// After 16KB: should stall
	stall2 := sim.ShouldStall(connID, 17000)
	assert.True(t, stall2)
}

// TestIranSimulator_PartialReachability validates ASN-based blocking
func TestIranSimulator_PartialReachability(t *testing.T) {
	cfg := iran_simulator.Config{
		Mode: iran_simulator.ModePartialReachability,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(cfg)

	// IP ending in even number (blocked)
	blocked1, reason1 := sim.ShouldBlock("1.2.3.4:443", "")
	assert.True(t, blocked1)
	assert.Equal(t, "ASN blocked", reason1)

	// IP ending in odd number (allowed)
	blocked2, _ := sim.ShouldBlock("1.2.3.5:443", "")
	assert.False(t, blocked2)
}

// TestIranSimulator_Probabilistic validates probabilistic blocking
func TestIranSimulator_Probabilistic(t *testing.T) {
	cfg := iran_simulator.Config{
		Mode: iran_simulator.ModeProbabilistic,
		Seed: 42, // Deterministic
	}
	sim := iran_simulator.NewSimulator(cfg)

	blockedCount := 0
	totalAttempts := 100

	for i := 0; i < totalAttempts; i++ {
		blocked, _ := sim.ShouldBlock("1.2.3.4:443", "")
		if blocked {
			blockedCount++
		}
	}

	// Should be approximately 67% blocked (deterministic with seed)
	// Allow some variance due to discrete sampling
	assert.Greater(t, blockedCount, 50)
	assert.Less(t, blockedCount, 85)
}

// TestIranSimulator_FullBlackout validates full blackout mode
func TestIranSimulator_FullBlackout(t *testing.T) {
	cfg := iran_simulator.Config{
		Mode: iran_simulator.ModeFullBlackout,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(cfg)

	// All connections blocked
	blocked, reason := sim.ShouldBlock("1.2.3.4:443", "")
	assert.True(t, blocked)
	assert.Equal(t, "full blackout", reason)
}
