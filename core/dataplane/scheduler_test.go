package dataplane

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewMultipathScheduler(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})
	scheduler := NewMultipathScheduler(pathSet)

	require.NotNil(t, scheduler)
	assert.Equal(t, pathSet, scheduler.PathSet)
	assert.Equal(t, 0.05, scheduler.ReorderingBound)
}

func TestScheduler_SelectPath_NoPaths(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})
	scheduler := NewMultipathScheduler(pathSet)

	pathID := scheduler.SelectPath(0)
	assert.Equal(t, uint32(0), pathID)
}

func TestScheduler_SelectPath_MinETA(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Add two paths with different RTTs
	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000, // 1 MB/s
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	path2 := &ActivePath{
		PathID: 2,
		Health: &PathHealth{
			RTT_EWMA:     100 * time.Millisecond, // Higher RTT
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000,
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// Should select path1 (lower RTT = lower ETA)
	pathID := scheduler.SelectPath(0)
	assert.Equal(t, uint32(1), pathID)
}

func TestScheduler_SelectPath_CwndFull(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Path 1: cwnd full
	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000,
		},
		BBR: &BBRState{
			Cwnd:     10,
			Inflight: 10, // Full!
		},
	}

	// Path 2: cwnd has space
	path2 := &ActivePath{
		PathID: 2,
		Health: &PathHealth{
			RTT_EWMA:     100 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000,
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// Should select path2 (path1 is cwnd-full)
	pathID := scheduler.SelectPath(0)
	assert.Equal(t, uint32(2), pathID)
}

func TestScheduler_SelectPath_Tiebreaker(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Two paths with identical RTT
	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 500000, // Lower BW
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 0,
		},
	}

	path2 := &ActivePath{
		PathID: 2,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond, // Same RTT
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000, // Higher BW (tiebreaker)
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 0,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// Should select path2 (higher delivery rate as tiebreaker)
	pathID := scheduler.SelectPath(0)
	assert.Equal(t, uint32(2), pathID)
}

func TestScheduler_EstimateQueueDelay(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})
	scheduler := NewMultipathScheduler(pathSet)

	path := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			DeliveryRate: 1000000, // 1 MB/s = 1,000,000 bytes/s
		},
		BBR: &BBRState{
			Inflight: 10, // 10 chunks
		},
	}

	// Queue delay = (10 chunks * 1400 bytes) / 1,000,000 bytes/s = 0.014s = 14ms
	queueDelay := scheduler.estimateQueueDelay(path)
	expectedDelay := 14 * time.Millisecond

	assert.InDelta(t, expectedDelay.Seconds(), queueDelay.Seconds(), 0.001)
}

func TestScheduler_EstimateQueueDelay_ZeroDeliveryRate(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})
	scheduler := NewMultipathScheduler(pathSet)

	path := &ActivePath{
		Health: &PathHealth{
			DeliveryRate: 0, // No data yet
		},
		BBR: &BBRState{
			Inflight: 10,
		},
	}

	queueDelay := scheduler.estimateQueueDelay(path)
	assert.Equal(t, time.Duration(0), queueDelay)
}

func TestScheduler_SelectPathWithHysteresis(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Current path (path1) is slightly worse but within 20% of best
	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     60 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 900000, // Score ~= 900000 / 0.06 * 0.99 = 14850000
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	// Best path (path2)
	path2 := &ActivePath{
		PathID: 2,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000, // Score ~= 1000000 / 0.05 * 0.99 = 19800000
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// With hysteresis, should stick with path1 (within 80% of best)
	pathID := scheduler.SelectPathWithHysteresis(0, 1)

	// path1 score / path2 score = 14850000 / 19800000 = 0.75 < 0.8
	// So it should switch to path2 (hysteresis threshold not met)
	assert.Equal(t, uint32(2), pathID)
}

func TestScheduler_SelectPathWithHysteresis_SticksToCurrent(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Current path is very close to best
	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 950000,
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	path2 := &ActivePath{
		PathID: 2,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000,
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// With hysteresis, should stick with path1 (95% of best > 80% threshold)
	pathID := scheduler.SelectPathWithHysteresis(0, 1)
	assert.Equal(t, uint32(1), pathID)
}

func TestScheduler_AllPathsCwndFull_FallbackToRoundRobin(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	// Both paths are cwnd-full
	path1 := &ActivePath{
		PathID: 1,
		BBR: &BBRState{
			Cwnd:     10,
			Inflight: 10,
		},
		Health: NewPathHealth(),
	}

	path2 := &ActivePath{
		PathID: 2,
		BBR: &BBRState{
			Cwnd:     10,
			Inflight: 10,
		},
		Health: NewPathHealth(),
	}

	pathSet.ActivePaths = []*ActivePath{path1, path2}
	scheduler := NewMultipathScheduler(pathSet)

	// Should fall back to round-robin
	pathID1 := scheduler.SelectPath(0)
	pathID2 := scheduler.SelectPath(1)

	// Round-robin: seq 0 -> path at index 0, seq 1 -> path at index 1
	assert.Equal(t, uint32(1), pathID1)
	assert.Equal(t, uint32(2), pathID2)
}

func TestScheduler_RecomputeWeights(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			Loss_EWMA:    0.01,
			DeliveryRate: 1000000,
		},
		BBR: NewBBRState(),
	}

	pathSet.ActivePaths = []*ActivePath{path1}
	scheduler := NewMultipathScheduler(pathSet)

	// Should not panic
	scheduler.RecomputeWeights()

	// Score should be computed
	score := path1.Health.Score()
	assert.Greater(t, score, 0.0)
}

func TestScheduler_GetSetReorderingBound(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})
	scheduler := NewMultipathScheduler(pathSet)

	// Default
	assert.Equal(t, 0.05, scheduler.GetReorderingBound())

	// Set new value
	scheduler.SetReorderingBound(0.10)
	assert.Equal(t, 0.10, scheduler.GetReorderingBound())
}

func TestScheduler_ConcurrentAccess(t *testing.T) {
	pathSet := NewPathSet(FlowID{}, NodeID{})

	path1 := &ActivePath{
		PathID: 1,
		Health: &PathHealth{
			RTT_EWMA:     50 * time.Millisecond,
			DeliveryRate: 1000000,
		},
		BBR: &BBRState{
			Cwnd:     100,
			Inflight: 10,
		},
	}

	pathSet.ActivePaths = []*ActivePath{path1}
	scheduler := NewMultipathScheduler(pathSet)

	// Concurrent path selection
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(seq uint64) {
			_ = scheduler.SelectPath(seq)
			_ = scheduler.GetReorderingBound()
			scheduler.RecomputeWeights()
			done <- true
		}(uint64(i))
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	// Should not panic or deadlock
}
