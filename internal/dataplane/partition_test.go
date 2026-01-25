package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestPartitionDetectorZombieMode(t *testing.T) {
	logger := zap.NewNop()
	pd := NewPartitionDetector(logger)

	// Test 1: All paths up → no zombie mode
	pd.UpdatePathStatus(true)
	assert.False(t, pd.IsInZombieMode())

	// Test 2: All paths down, but <30s → no zombie mode yet
	pd.UpdatePathStatus(false)
	assert.False(t, pd.IsInZombieMode())

	// Test 3: Simulate 30s+ down → zombie mode
	pd.allPathsDownSince = time.Now().Add(-35 * time.Second)
	pd.UpdatePathStatus(false)
	assert.True(t, pd.IsInZombieMode())

	// Test 4: Path recovers → exit zombie mode
	pd.UpdatePathStatus(true)
	assert.False(t, pd.IsInZombieMode())

	stats := pd.GetStats()
	assert.Equal(t, 1, stats["partition_detections"])
	assert.Equal(t, 1, stats["zombie_mode_entries"])
	assert.Equal(t, 1, stats["zombie_mode_exits"])
}

func TestPartitionDetectorZombieBuffer(t *testing.T) {
	logger := zap.NewNop()
	pd := NewPartitionDetector(logger)

	// Add messages to zombie buffer
	for i := 0; i < 5; i++ {
		err := pd.AddToZombieBuffer([]byte{byte(i)})
		assert.NoError(t, err)
	}

	stats := pd.GetStats()
	assert.Equal(t, 5, stats["buffered_messages"])

	// Buffer overflow (should drop oldest)
	for i := 0; i < ZombieModeMaxMessages; i++ {
		pd.AddToZombieBuffer([]byte{byte(i)})
	}

	stats = pd.GetStats()
	assert.LessOrEqual(t, stats["buffered_messages"].(int), ZombieModeMaxMessages)
}

func TestDegradationManagerLevels(t *testing.T) {
	logger := zap.NewNop()
	dm := NewDegradationManager(logger)

	// Test 1: Healthy (RTT <100ms, loss <1%)
	level := dm.AdaptToDegradation(50*time.Millisecond, 0.005, true)
	assert.Equal(t, DegradationHealthy, level)

	// Test 2: Mild (RTT 100-300ms)
	level = dm.AdaptToDegradation(150*time.Millisecond, 0.005, true)
	assert.Equal(t, DegradationMild, level)

	// Test 3: Severe (RTT >300ms OR loss >5%)
	level = dm.AdaptToDegradation(400*time.Millisecond, 0.005, true)
	assert.Equal(t, DegradationSevere, level)

	// Test 4: Extreme (RTT >1s OR loss >15%)
	level = dm.AdaptToDegradation(1500*time.Millisecond, 0.005, true)
	assert.Equal(t, DegradationExtreme, level)

	// Test 5: Partition (no paths up)
	level = dm.AdaptToDegradation(0, 0, false)
	assert.Equal(t, DegradationPartition, level)

	stats := dm.GetStats()
	assert.GreaterOrEqual(t, stats["recent_changes"].(int), 4)
}

func TestDegradationManagerHysteresis(t *testing.T) {
	logger := zap.NewNop()
	dm := NewDegradationManager(logger)

	// Rapid level changes between Mild and Severe (trigger hysteresis)
	for i := 0; i < 6; i++ {
		if i%2 == 0 {
			dm.AdaptToDegradation(150*time.Millisecond, 0.005, true) // Mild
		} else {
			dm.AdaptToDegradation(350*time.Millisecond, 0.005, true) // Severe
		}
	}

	// Verify hysteresis was applied (recent changes should hit limit)
	stats := dm.GetStats()
	assert.GreaterOrEqual(t, stats["recent_changes"].(int), dm.maxChangesInWindow,
		"Should have hit hysteresis threshold")
}

func TestDegradationLevelString(t *testing.T) {
	assert.Equal(t, "Healthy", DegradationHealthy.String())
	assert.Equal(t, "Mild", DegradationMild.String())
	assert.Equal(t, "Severe", DegradationSevere.String())
	assert.Equal(t, "Extreme", DegradationExtreme.String())
	assert.Equal(t, "Partition", DegradationPartition.String())
}
