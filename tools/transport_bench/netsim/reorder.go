package netsim

import (
	"time"
)

// ReorderModel defines the interface for packet reordering simulation.
// Reordering models are deterministic when using a seeded RNG.
type ReorderModel interface {
	// ShouldReorder returns true if this packet should be reordered.
	// pktTime is the virtual time when the packet is being sent.
	// pktSize is the packet size in bytes.
	// rng is the deterministic random number generator.
	ShouldReorder(pktTime time.Time, pktSize int, rng *DeterministicRNG) bool

	// ReorderDelay returns the additional delay to apply to a reordered packet.
	// This creates out-of-order delivery within a bounded window.
	ReorderDelay(pktTime time.Time, pktSize int, rng *DeterministicRNG) time.Duration
}

// ProbabilisticReorder implements probabilistic packet reordering.
// A fraction of packets are delayed by a random amount within a bounded window,
// causing them to be delivered out-of-order with respect to subsequent packets.
type ProbabilisticReorder struct {
	// ReorderProb is the probability [0.0, 1.0] that a packet will be reordered
	ReorderProb float64

	// MinDelay is the minimum additional delay for reordered packets
	MinDelay time.Duration

	// MaxDelay is the maximum additional delay for reordered packets
	MaxDelay time.Duration
}

// NewProbabilisticReorder creates a new probabilistic reorder model.
// reorderProb: probability that a packet will be reordered (0.0 to 1.0)
// minDelay: minimum additional delay for reordered packets
// maxDelay: maximum additional delay for reordered packets
//
// Example: reorderProb=0.05 means 5% of packets will be reordered
func NewProbabilisticReorder(reorderProb float64, minDelay, maxDelay time.Duration) *ProbabilisticReorder {
	if reorderProb < 0.0 {
		reorderProb = 0.0
	}
	if reorderProb > 1.0 {
		reorderProb = 1.0
	}
	if minDelay < 0 {
		minDelay = 0
	}
	if maxDelay < minDelay {
		maxDelay = minDelay
	}

	return &ProbabilisticReorder{
		ReorderProb: reorderProb,
		MinDelay:    minDelay,
		MaxDelay:    maxDelay,
	}
}

// ShouldReorder returns true if this packet should be reordered.
func (pr *ProbabilisticReorder) ShouldReorder(pktTime time.Time, pktSize int, rng *DeterministicRNG) bool {
	if pr.ReorderProb <= 0.0 {
		return false
	}
	if pr.ReorderProb >= 1.0 {
		return true
	}

	// Use deterministic RNG to decide if this packet should be reordered
	r := rng.Float64()
	return r < pr.ReorderProb
}

// ReorderDelay returns the additional delay for a reordered packet.
// The delay is uniformly distributed between MinDelay and MaxDelay.
func (pr *ProbabilisticReorder) ReorderDelay(pktTime time.Time, pktSize int, rng *DeterministicRNG) time.Duration {
	if pr.MinDelay == pr.MaxDelay {
		return pr.MinDelay
	}

	// Uniform distribution between MinDelay and MaxDelay
	deltaMs := int(pr.MaxDelay.Milliseconds() - pr.MinDelay.Milliseconds())
	if deltaMs <= 0 {
		return pr.MinDelay
	}
	randomMs := rng.IntN(deltaMs + 1)
	return pr.MinDelay + time.Duration(randomMs)*time.Millisecond
}

// NoReorder is a no-op reorder model that never reorders packets.
type NoReorder struct{}

// NewNoReorder creates a no-op reorder model.
func NewNoReorder() *NoReorder {
	return &NoReorder{}
}

// ShouldReorder always returns false.
func (nr *NoReorder) ShouldReorder(pktTime time.Time, pktSize int, rng *DeterministicRNG) bool {
	return false
}

// ReorderDelay always returns 0.
func (nr *NoReorder) ReorderDelay(pktTime time.Time, pktSize int, rng *DeterministicRNG) time.Duration {
	return 0
}
