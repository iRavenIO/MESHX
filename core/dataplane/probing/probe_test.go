package probing

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// ProbeManager Tests
// ===========================

func TestNewProbeManager(t *testing.T) {
	pm := NewProbeManager()

	require.NotNil(t, pm)
	assert.Equal(t, 10.0, pm.globalBudget)
	assert.Equal(t, 2.0, pm.perPathBudget)
	assert.Equal(t, 0, pm.GetInflightCount())
}

func TestProbeManager_CanProbe_Success(t *testing.T) {
	pm := NewProbeManager()

	// Should succeed (initial tokens available)
	canProbe := pm.CanProbe(1)
	assert.True(t, canProbe)
}

func TestProbeManager_CanProbe_GlobalBudgetExceeded(t *testing.T) {
	pm := NewProbeManager()
	pm.globalTokens = 0

	canProbe := pm.CanProbe(1)
	assert.False(t, canProbe)
}

func TestProbeManager_CanProbe_PerPathBudgetExceeded(t *testing.T) {
	pm := NewProbeManager()
	pm.pathTokens[1] = 0

	canProbe := pm.CanProbe(1)
	assert.False(t, canProbe)
}

func TestProbeManager_SendProbe_Success(t *testing.T) {
	pm := NewProbeManager()

	flowID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	probe, err := pm.SendProbe(flowID, 1, 50*time.Millisecond)

	require.NoError(t, err)
	require.NotNil(t, probe)
	assert.Equal(t, flowID, probe.FlowID)
	assert.Equal(t, uint32(1), probe.PathID)
	assert.Equal(t, uint32(64), probe.Size)
	assert.Equal(t, 1, pm.GetInflightCount())
}

func TestProbeManager_SendProbe_GlobalBudgetExceeded(t *testing.T) {
	pm := NewProbeManager()
	pm.globalTokens = 0

	flowID := [16]byte{}
	_, err := pm.SendProbe(flowID, 1, 50*time.Millisecond)

	assert.Equal(t, ErrGlobalBudgetExceeded, err)
}

func TestProbeManager_OnProbeAck_Success(t *testing.T) {
	pm := NewProbeManager()

	// Send probe
	flowID := [16]byte{}
	probe, err := pm.SendProbe(flowID, 1, 50*time.Millisecond)
	require.NoError(t, err)

	// Simulate ACK
	time.Sleep(10 * time.Millisecond)
	ack := &ProbeAck{
		ProbeID:    probe.ProbeID,
		FlowID:     flowID,
		PathID:     1,
		ReceivedAt: time.Now(),
	}

	result := pm.OnProbeAck(ack)
	require.NotNil(t, result)
	assert.True(t, result.Success)
	assert.Greater(t, result.RTT, time.Duration(0))
	assert.Equal(t, 0, pm.GetInflightCount()) // Probe removed
}

func TestProbeManager_OnProbeAck_LateAck(t *testing.T) {
	pm := NewProbeManager()

	// Send probe
	flowID := [16]byte{}
	probe, err := pm.SendProbe(flowID, 1, 50*time.Millisecond)
	require.NoError(t, err)

	// Remove from inflight manually (simulate timeout)
	delete(pm.inflight, probe.ProbeID)

	// Late ACK
	ack := &ProbeAck{
		ProbeID:    probe.ProbeID,
		FlowID:     flowID,
		PathID:     1,
		ReceivedAt: time.Now(),
	}

	result := pm.OnProbeAck(ack)
	assert.Nil(t, result) // Should be ignored
}

func TestProbeManager_CheckTimeouts(t *testing.T) {
	pm := NewProbeManager()

	// Send probe with short SRTT (timeout = 200ms)
	flowID := [16]byte{}
	probe, err := pm.SendProbe(flowID, 1, 10*time.Millisecond)
	require.NoError(t, err)

	// Check immediately (no timeouts)
	timeouts := pm.CheckTimeouts(time.Now())
	assert.Equal(t, 0, len(timeouts))

	// Wait for timeout
	time.Sleep(250 * time.Millisecond)

	// Check again (should timeout)
	timeouts = pm.CheckTimeouts(time.Now())
	assert.Equal(t, 1, len(timeouts))
	assert.Equal(t, probe.ProbeID, timeouts[0].ProbeID)
	assert.False(t, timeouts[0].Success)
	assert.Equal(t, 0, pm.GetInflightCount())
}

func TestProbeManager_RefillTokens(t *testing.T) {
	pm := NewProbeManager()
	pm.globalTokens = 0
	pm.lastRefill = time.Now()

	// Wait and refill
	time.Sleep(100 * time.Millisecond)
	pm.refillTokens()

	// Tokens should be refilled
	assert.Greater(t, pm.globalTokens, 0.0)
}

func TestProbeManager_SetBudgets(t *testing.T) {
	pm := NewProbeManager()

	pm.SetGlobalBudget(20.0)
	assert.Equal(t, 20.0, pm.globalBudget)

	pm.SetPerPathBudget(5.0)
	assert.Equal(t, 5.0, pm.perPathBudget)
}

// ===========================
// PathProbeScheduler Tests
// ===========================

func TestNewPathProbeScheduler(t *testing.T) {
	// Client scheduler
	ppsClient := NewPathProbeScheduler(true)
	require.NotNil(t, ppsClient)
	assert.Equal(t, 1*time.Second, ppsClient.activePathInterval)

	// Exit scheduler
	ppsExit := NewPathProbeScheduler(false)
	require.NotNil(t, ppsExit)
	assert.Equal(t, 2*time.Second, ppsExit.activePathInterval)
}

func TestPathProbeScheduler_AddRemovePath(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 50*time.Millisecond)
	assert.Equal(t, 1, len(pps.pathSchedule))

	pps.RemovePath(1)
	assert.Equal(t, 0, len(pps.pathSchedule))
}

func TestPathProbeScheduler_UpdatePathActivity(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, false, 50*time.Millisecond) // Idle
	entry := pps.pathSchedule[1]
	assert.False(t, entry.isActive)

	pps.UpdatePathActivity(1, true) // Active
	assert.True(t, entry.isActive)
}

func TestPathProbeScheduler_GetDueProbes(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	// Add path with past next probe time
	pps.AddPath(1, true, 50*time.Millisecond)
	pps.pathSchedule[1].nextProbe = time.Now().Add(-1 * time.Second) // In the past

	duePaths := pps.GetDueProbes(time.Now())
	assert.Equal(t, 1, len(duePaths))
	assert.Equal(t, uint32(1), duePaths[0])
}

func TestPathProbeScheduler_SendProbe(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 50*time.Millisecond)

	flowID := [16]byte{}
	probe, err := pps.SendProbe(flowID, 1)

	require.NoError(t, err)
	require.NotNil(t, probe)
	assert.Equal(t, uint32(1), probe.PathID)
}

func TestPathProbeScheduler_OnProbeAck(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 50*time.Millisecond)

	// Send probe
	flowID := [16]byte{}
	probe, err := pps.SendProbe(flowID, 1)
	require.NoError(t, err)

	// Simulate ACK
	time.Sleep(10 * time.Millisecond)
	ack := &ProbeAck{
		ProbeID:    probe.ProbeID,
		FlowID:     flowID,
		PathID:     1,
		ReceivedAt: time.Now(),
	}

	pps.OnProbeAck(ack)

	// Check that timeout counter was reset
	entry := pps.pathSchedule[1]
	assert.Equal(t, 0, entry.consecutiveTimeouts)
}

func TestPathProbeScheduler_CheckTimeouts(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 10*time.Millisecond)

	// Send probe
	flowID := [16]byte{}
	probe, err := pps.SendProbe(flowID, 1)
	require.NoError(t, err)

	// Wait for timeout
	time.Sleep(250 * time.Millisecond)

	timeouts := pps.CheckTimeouts(time.Now())
	assert.Equal(t, 1, len(timeouts))
	assert.Equal(t, probe.ProbeID, timeouts[0].ProbeID)

	// Check that timeout counter was incremented
	entry := pps.pathSchedule[1]
	assert.Equal(t, 1, entry.consecutiveTimeouts)
}

func TestPathProbeScheduler_GetPathHealth(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 50*time.Millisecond)

	// Initially healthy
	health := pps.GetPathHealth(1)
	assert.Equal(t, PathHealthHealthy, health)

	// Simulate timeouts
	entry := pps.pathSchedule[1]
	entry.consecutiveTimeouts = 2
	health = pps.GetPathHealth(1)
	assert.Equal(t, PathHealthWarning, health)

	entry.consecutiveTimeouts = 3
	health = pps.GetPathHealth(1)
	assert.Equal(t, PathHealthDegraded, health)
}

func TestPathProbeScheduler_ProbeResultCallback(t *testing.T) {
	pps := NewPathProbeScheduler(true)

	pps.AddPath(1, true, 50*time.Millisecond)

	// Set callback
	var receivedResult *ProbeResult
	pps.SetProbeResultCallback(func(result *ProbeResult) {
		receivedResult = result
	})

	// Send probe and ACK
	flowID := [16]byte{}
	probe, err := pps.SendProbe(flowID, 1)
	require.NoError(t, err)

	time.Sleep(10 * time.Millisecond)
	ack := &ProbeAck{
		ProbeID:    probe.ProbeID,
		FlowID:     flowID,
		PathID:     1,
		ReceivedAt: time.Now(),
	}

	pps.OnProbeAck(ack)

	// Callback should have been called
	require.NotNil(t, receivedResult)
	assert.True(t, receivedResult.Success)
}

func TestPathHealthStatus_String(t *testing.T) {
	assert.Equal(t, "Unknown", PathHealthUnknown.String())
	assert.Equal(t, "Healthy", PathHealthHealthy.String())
	assert.Equal(t, "Warning", PathHealthWarning.String())
	assert.Equal(t, "Degraded", PathHealthDegraded.String())
}

// ===========================
// Integration Tests
// ===========================

func TestProbing_BudgetEnforcement(t *testing.T) {
	pm := NewProbeManager()
	pm.globalBudget = 2.0 // Very low global budget
	pm.globalTokens = 2.0 // Start with only 2 tokens
	pm.perPathBudget = 10.0 // High per-path budget

	flowID := [16]byte{}

	// Send 2 probes (should succeed)
	for i := 0; i < 2; i++ {
		_, err := pm.SendProbe(flowID, uint32(i), 50*time.Millisecond)
		require.NoError(t, err)
	}

	// 3rd probe should fail (global budget exceeded)
	_, err := pm.SendProbe(flowID, 3, 50*time.Millisecond)
	assert.Equal(t, ErrGlobalBudgetExceeded, err)
}

func TestProbing_PathHealthTransitions(t *testing.T) {
	pps := NewPathProbeScheduler(true)
	pps.AddPath(1, true, 10*time.Millisecond)

	// Start healthy
	assert.Equal(t, PathHealthHealthy, pps.GetPathHealth(1))

	// Simulate 2 timeouts -> Warning
	entry := pps.pathSchedule[1]
	entry.consecutiveTimeouts = 2
	assert.Equal(t, PathHealthWarning, pps.GetPathHealth(1))

	// Simulate 3 timeouts -> Degraded
	entry.consecutiveTimeouts = 3
	assert.Equal(t, PathHealthDegraded, pps.GetPathHealth(1))

	// Successful probe -> Reset to Healthy
	entry.consecutiveTimeouts = 0
	assert.Equal(t, PathHealthHealthy, pps.GetPathHealth(1))
}
