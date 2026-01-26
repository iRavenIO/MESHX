package gossip

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// Path Hint Tests
// ===========================

func TestPathHint_EncodeAndDecode(t *testing.T) {
	var sourceID, targetID, witnessID NodeID
	rand.Read(sourceID[:])
	rand.Read(targetID[:])
	rand.Read(witnessID[:])

	hint := &PathHint{
		SourceID:  sourceID,
		TargetID:  targetID,
		WitnessID: witnessID,
		HopCount:  3,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			LossRate:  0.01,
			Bandwidth: 1000000,
			Jitter:    5 * time.Millisecond,
			Timestamp: time.Now(),
		},
	}

	// Encode
	encoded := hint.Encode()
	assert.Equal(t, 133, len(encoded))

	// Decode
	decoded, err := DecodePathHint(encoded)
	require.NoError(t, err)

	// Verify
	assert.Equal(t, hint.SourceID, decoded.SourceID)
	assert.Equal(t, hint.TargetID, decoded.TargetID)
	assert.Equal(t, hint.WitnessID, decoded.WitnessID)
	assert.Equal(t, hint.HopCount, decoded.HopCount)
	assert.Equal(t, hint.Metric.RTT, decoded.Metric.RTT)
	assert.InDelta(t, hint.Metric.LossRate, decoded.Metric.LossRate, 0.000001)
	assert.Equal(t, hint.Metric.Bandwidth, decoded.Metric.Bandwidth)
	assert.Equal(t, hint.Metric.Jitter, decoded.Metric.Jitter)

	// Timestamps should match within millisecond precision
	assert.WithinDuration(t, hint.Metric.Timestamp, decoded.Metric.Timestamp, time.Millisecond)
}

func TestDecodePathHint_TooShort(t *testing.T) {
	shortData := make([]byte, 50)
	_, err := DecodePathHint(shortData)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too short")
}

func TestPathHint_IsStale(t *testing.T) {
	var sourceID, targetID NodeID

	// Recent hint
	hint1 := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			Timestamp: time.Now(),
		},
	}
	assert.False(t, hint1.IsStale(5*time.Minute))

	// Stale hint
	hint2 := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			Timestamp: time.Now().Add(-10 * time.Minute),
		},
	}
	assert.True(t, hint2.IsStale(5*time.Minute))
}

func TestNewPathHintStore(t *testing.T) {
	var localID NodeID
	rand.Read(localID[:])

	store := NewPathHintStore(localID)

	require.NotNil(t, store)
	assert.Equal(t, localID, store.localNodeID)
	assert.Equal(t, DefaultHintMaxAge, store.maxAge)
}

func TestPathHintStore_RecordHint(t *testing.T) {
	var localID, sourceID, targetID NodeID
	rand.Read(localID[:])
	rand.Read(sourceID[:])
	rand.Read(targetID[:])

	store := NewPathHintStore(localID)

	hint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		HopCount: 2,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			Timestamp: time.Now(),
		},
	}

	err := store.RecordHint(hint)
	require.NoError(t, err)

	// Retrieve hint
	retrieved, err := store.GetHint(sourceID, targetID)
	require.NoError(t, err)
	assert.Equal(t, hint.Metric.RTT, retrieved.Metric.RTT)
}

func TestPathHintStore_RecordHint_Stale(t *testing.T) {
	var localID, sourceID, targetID NodeID
	store := NewPathHintStore(localID)

	staleHint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			Timestamp: time.Now().Add(-10 * time.Minute),
		},
	}

	err := store.RecordHint(staleHint)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "stale")
}

func TestPathHintStore_RecordHint_HopCountTooHigh(t *testing.T) {
	var localID, sourceID, targetID NodeID
	store := NewPathHintStore(localID)

	hint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		HopCount: 15, // Too high
		Metric: PathMetric{
			Timestamp: time.Now(),
		},
	}

	err := store.RecordHint(hint)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "hop count too high")
}

func TestPathHintStore_RecordHint_UpdateNewer(t *testing.T) {
	var localID, sourceID, targetID NodeID
	store := NewPathHintStore(localID)

	// Record old hint
	oldHint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       100 * time.Millisecond,
			Timestamp: time.Now().Add(-1 * time.Minute),
		},
	}
	store.RecordHint(oldHint)

	// Record newer hint
	newHint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			Timestamp: time.Now(),
		},
	}
	store.RecordHint(newHint)

	// Should have new hint
	retrieved, _ := store.GetHint(sourceID, targetID)
	assert.Equal(t, 50*time.Millisecond, retrieved.Metric.RTT)
}

func TestPathHintStore_RecordHint_IgnoreOlder(t *testing.T) {
	var localID, sourceID, targetID NodeID
	store := NewPathHintStore(localID)

	// Record new hint
	newHint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			Timestamp: time.Now(),
		},
	}
	store.RecordHint(newHint)

	// Try to record older hint
	oldHint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       100 * time.Millisecond,
			Timestamp: time.Now().Add(-1 * time.Minute),
		},
	}
	store.RecordHint(oldHint)

	// Should still have new hint
	retrieved, _ := store.GetHint(sourceID, targetID)
	assert.Equal(t, 50*time.Millisecond, retrieved.Metric.RTT)
}

func TestPathHintStore_GetHint_NotFound(t *testing.T) {
	var localID, sourceID, targetID NodeID
	store := NewPathHintStore(localID)

	_, err := store.GetHint(sourceID, targetID)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no hint")
}

func TestPathHintStore_GetAllHints(t *testing.T) {
	var localID NodeID
	store := NewPathHintStore(localID)

	// Add multiple hints
	for i := 0; i < 5; i++ {
		var sourceID, targetID NodeID
		rand.Read(sourceID[:])
		rand.Read(targetID[:])

		hint := &PathHint{
			SourceID: sourceID,
			TargetID: targetID,
			Metric: PathMetric{
				RTT:       time.Duration(i*10) * time.Millisecond,
				Timestamp: time.Now(),
			},
		}
		store.RecordHint(hint)
	}

	hints := store.GetAllHints()
	assert.Equal(t, 5, len(hints))
}

func TestPathHintStore_CleanupStale(t *testing.T) {
	var localID NodeID
	store := NewPathHintStore(localID)
	store.maxAge = 100 * time.Millisecond

	// Directly inject old hints (bypass RecordHint staleness check)
	store.mu.Lock()
	for i := 0; i < 3; i++ {
		var sourceID, targetID NodeID
		rand.Read(sourceID[:])
		rand.Read(targetID[:])

		hint := &PathHint{
			SourceID: sourceID,
			TargetID: targetID,
			Metric: PathMetric{
				Timestamp: time.Now().Add(-200 * time.Millisecond),
			},
		}
		key := pathKey{Source: sourceID, Target: targetID}
		store.hints[key] = hint
	}
	store.mu.Unlock()

	// Add recent hints
	for i := 0; i < 2; i++ {
		var sourceID, targetID NodeID
		rand.Read(sourceID[:])
		rand.Read(targetID[:])

		hint := &PathHint{
			SourceID: sourceID,
			TargetID: targetID,
			Metric: PathMetric{
				Timestamp: time.Now(),
			},
		}
		store.RecordHint(hint)
	}

	// Cleanup
	removed := store.CleanupStale()
	assert.Equal(t, 3, removed)

	// Should have 2 hints left
	stats := store.GetStats()
	assert.Equal(t, 2, stats.TotalHints)
}

func TestPathHintStore_MaxEntries(t *testing.T) {
	var localID NodeID
	store := NewPathHintStore(localID)

	// Add more than MaxHintsPerNode hints
	for i := 0; i < MaxHintsPerNode+10; i++ {
		var sourceID, targetID NodeID
		rand.Read(sourceID[:])
		rand.Read(targetID[:])

		hint := &PathHint{
			SourceID: sourceID,
			TargetID: targetID,
			Metric: PathMetric{
				RTT:       time.Duration(i) * time.Millisecond,
				Timestamp: time.Now(),
			},
		}
		store.RecordHint(hint)
	}

	stats := store.GetStats()

	// Should be bounded to MaxHintsPerNode
	assert.LessOrEqual(t, stats.TotalHints, MaxHintsPerNode)
}

func TestPathHintStore_GetStats(t *testing.T) {
	var localID NodeID
	store := NewPathHintStore(localID)
	store.maxAge = 100 * time.Millisecond

	// Add recent hint
	var sourceID1, targetID1 NodeID
	rand.Read(sourceID1[:])
	rand.Read(targetID1[:])
	hint1 := &PathHint{
		SourceID: sourceID1,
		TargetID: targetID1,
		Metric: PathMetric{
			Timestamp: time.Now(),
		},
	}
	store.RecordHint(hint1)

	// Directly inject old hint (bypass RecordHint staleness check)
	var sourceID2, targetID2 NodeID
	rand.Read(sourceID2[:])
	rand.Read(targetID2[:])
	hint2 := &PathHint{
		SourceID: sourceID2,
		TargetID: targetID2,
		Metric: PathMetric{
			Timestamp: time.Now().Add(-200 * time.Millisecond),
		},
	}
	store.mu.Lock()
	key2 := pathKey{Source: sourceID2, Target: targetID2}
	store.hints[key2] = hint2
	store.mu.Unlock()

	stats := store.GetStats()

	assert.Equal(t, 2, stats.TotalHints)
	assert.Equal(t, 1, stats.StaleHints)
	assert.Equal(t, 100*time.Millisecond, stats.MaxAge)
}

func TestPathHintStore_ConcurrentAccess(t *testing.T) {
	var localID NodeID
	store := NewPathHintStore(localID)

	done := make(chan bool)

	// Concurrent writes
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 50; j++ {
				var sourceID, targetID NodeID
				rand.Read(sourceID[:])
				rand.Read(targetID[:])

				hint := &PathHint{
					SourceID: sourceID,
					TargetID: targetID,
					Metric: PathMetric{
						Timestamp: time.Now(),
					},
				}
				store.RecordHint(hint)
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// No race conditions (verified by -race flag)
	stats := store.GetStats()
	assert.LessOrEqual(t, stats.TotalHints, MaxHintsPerNode)
}

func BenchmarkPathHint_Encode(b *testing.B) {
	var sourceID, targetID NodeID
	hint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			LossRate:  0.01,
			Bandwidth: 1000000,
			Timestamp: time.Now(),
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hint.Encode()
	}
}

func BenchmarkPathHint_Decode(b *testing.B) {
	var sourceID, targetID NodeID
	hint := &PathHint{
		SourceID: sourceID,
		TargetID: targetID,
		Metric: PathMetric{
			RTT:       50 * time.Millisecond,
			Timestamp: time.Now(),
		},
	}
	encoded := hint.Encode()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DecodePathHint(encoded)
	}
}

func BenchmarkPathHintStore_RecordHint(b *testing.B) {
	var localID NodeID
	store := NewPathHintStore(localID)

	hints := make([]*PathHint, b.N)
	for i := 0; i < b.N; i++ {
		var sourceID, targetID NodeID
		rand.Read(sourceID[:])
		rand.Read(targetID[:])

		hints[i] = &PathHint{
			SourceID: sourceID,
			TargetID: targetID,
			Metric: PathMetric{
				RTT:       50 * time.Millisecond,
				Timestamp: time.Now(),
			},
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		store.RecordHint(hints[i])
	}
}
