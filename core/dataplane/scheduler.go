package dataplane

import (
	"math"
	"sync"
	"time"
)

// MultipathScheduler implements delay-aware path selection to minimize reordering
// Uses ETA-based scheduling similar to DAPS (Delay-Aware Packet Scheduling)
type MultipathScheduler struct {
	PathSet *PathSet

	// Configuration
	ReorderingBound float64 // Acceptable reordering ratio (default: 0.05 = 5%)

	// Last scheduled chunk tracking (for ETA estimation)
	lastScheduledSeq  uint64
	lastScheduledTime time.Time

	mu sync.Mutex
}

// NewMultipathScheduler creates a new multipath scheduler
func NewMultipathScheduler(pathSet *PathSet) *MultipathScheduler {
	return &MultipathScheduler{
		PathSet:           pathSet,
		ReorderingBound:   0.05, // 5% acceptable reordering
		lastScheduledTime: time.Now(),
	}
}

// SelectPath selects the best path for sending a chunk using delay-aware scheduling
// Algorithm: Select path with minimum Estimated Time of Arrival (ETA)
// ETA = current_time + SRTT + queue_delay_estimate
func (ms *MultipathScheduler) SelectPath(chunkSeq uint64) uint32 {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	// Acquire PathSet lock to read active paths
	ms.PathSet.mu.Lock()
	defer ms.PathSet.mu.Unlock()

	if len(ms.PathSet.ActivePaths) == 0 {
		return 0
	}

	now := time.Now()
	bestPathID := uint32(0)
	minETA := time.Duration(math.MaxInt64)
	bestPath := (*ActivePath)(nil)

	// Find path with minimum ETA
	for _, ap := range ms.PathSet.ActivePaths {
		// Skip if congestion window is full
		if ap.BBR.Inflight >= ap.BBR.Cwnd {
			continue
		}

		// Compute ETA = SRTT + queue_delay_estimate
		srtt := ap.Health.RTT_EWMA
		if srtt == 0 {
			srtt = 50 * time.Millisecond // Default estimate
		}

		queueDelay := ms.estimateQueueDelay(ap)
		eta := srtt + queueDelay

		if eta < minETA {
			minETA = eta
			bestPathID = ap.PathID
			bestPath = ap
		} else if eta == minETA {
			// Tiebreaker: prefer path with higher delivery rate
			if bestPath != nil && ap.Health.DeliveryRate > bestPath.Health.DeliveryRate {
				bestPathID = ap.PathID
				bestPath = ap
			}
		}
	}

	// If all paths are cwnd-full, fall back to round-robin
	if bestPath == nil {
		bestPathID = ms.PathSet.ActivePaths[int(chunkSeq)%len(ms.PathSet.ActivePaths)].PathID
	}

	// Update tracking
	ms.lastScheduledSeq = chunkSeq
	ms.lastScheduledTime = now

	return bestPathID
}

// estimateQueueDelay estimates queuing delay for a path
// Queue delay ≈ (inflight_bytes / delivery_rate)
func (ms *MultipathScheduler) estimateQueueDelay(ap *ActivePath) time.Duration {
	if ap.Health.DeliveryRate == 0 {
		return 0
	}

	// Assume average chunk size of 1400 bytes
	const avgChunkSize = 1400
	inflightBytes := float64(ap.BBR.Inflight * avgChunkSize)

	// Queue delay in seconds = bytes / bytes_per_second
	queueDelaySec := inflightBytes / ap.Health.DeliveryRate

	// Convert to nanoseconds
	queueDelay := time.Duration(queueDelaySec * 1e9)

	return queueDelay
}

// SelectPathWithHysteresis selects path with hysteresis to avoid flapping
// If current path is "good enough", stick with it
func (ms *MultipathScheduler) SelectPathWithHysteresis(chunkSeq uint64, currentPathID uint32) uint32 {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	ms.PathSet.mu.Lock()
	defer ms.PathSet.mu.Unlock()

	if len(ms.PathSet.ActivePaths) == 0 {
		return 0
	}

	// Find best path
	bestPathID := ms.selectPathLocked(chunkSeq)

	// If current path is still in top 2, stick with it (hysteresis)
	if currentPathID != 0 {
		var currentPath *ActivePath
		for _, ap := range ms.PathSet.ActivePaths {
			if ap.PathID == currentPathID {
				currentPath = ap
				break
			}
		}

		if currentPath != nil {
			currentScore := currentPath.Health.Score()
			bestScore := 0.0
			for _, ap := range ms.PathSet.ActivePaths {
				if ap.PathID == bestPathID {
					bestScore = ap.Health.Score()
					break
				}
			}

			// Stick with current if within 20% of best
			if currentScore >= 0.8*bestScore {
				return currentPathID
			}
		}
	}

	return bestPathID
}

// selectPathLocked is internal path selection (assumes locks are held)
func (ms *MultipathScheduler) selectPathLocked(chunkSeq uint64) uint32 {
	if len(ms.PathSet.ActivePaths) == 0 {
		return 0
	}

	now := time.Now()
	bestPathID := uint32(0)
	minETA := time.Duration(math.MaxInt64)
	bestPath := (*ActivePath)(nil)

	for _, ap := range ms.PathSet.ActivePaths {
		if ap.BBR.Inflight >= ap.BBR.Cwnd {
			continue
		}

		srtt := ap.Health.RTT_EWMA
		if srtt == 0 {
			srtt = 50 * time.Millisecond
		}

		queueDelay := ms.estimateQueueDelay(ap)
		eta := srtt + queueDelay

		if eta < minETA {
			minETA = eta
			bestPathID = ap.PathID
			bestPath = ap
		} else if eta == minETA {
			if bestPath != nil && ap.Health.DeliveryRate > bestPath.Health.DeliveryRate {
				bestPathID = ap.PathID
				bestPath = ap
			}
		}
	}

	if bestPath == nil {
		bestPathID = ms.PathSet.ActivePaths[int(chunkSeq)%len(ms.PathSet.ActivePaths)].PathID
	}

	ms.lastScheduledSeq = chunkSeq
	ms.lastScheduledTime = now

	return bestPathID
}

// RecomputeWeights updates path weights based on current health metrics
// Called periodically (e.g., every RTT or every 100 chunks)
func (ms *MultipathScheduler) RecomputeWeights() {
	ms.PathSet.mu.Lock()
	defer ms.PathSet.mu.Unlock()

	// Weight computation is implicit in PathHealth.Score()
	// This method is a placeholder for future weight-based scheduling
	for _, ap := range ms.PathSet.ActivePaths {
		_ = ap.Health.Score() // Compute score (cached internally if needed)
	}
}

// GetReorderingBound returns the configured reordering bound
func (ms *MultipathScheduler) GetReorderingBound() float64 {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.ReorderingBound
}

// SetReorderingBound sets the acceptable reordering ratio
func (ms *MultipathScheduler) SetReorderingBound(bound float64) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.ReorderingBound = bound
}
