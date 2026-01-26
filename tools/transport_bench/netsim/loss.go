package netsim

import (
	"time"
)

// LossModel defines an interface for packet loss behavior.
type LossModel interface {
	// ShouldDrop returns true if a packet should be dropped.
	// now is the virtual time, pktSize is the packet size in bytes.
	ShouldDrop(now time.Time, pktSize int, rng *DeterministicRNG) bool
}

// NoLoss represents no packet loss (default).
type NoLoss struct{}

// ShouldDrop always returns false (no loss).
func (nl *NoLoss) ShouldDrop(now time.Time, pktSize int, rng *DeterministicRNG) bool {
	return false
}

// RandomLoss drops packets with a fixed probability.
type RandomLoss struct {
	DropProbability float64 // Probability of dropping a packet [0.0, 1.0]
}

// ShouldDrop returns true with probability DropProbability.
func (rl *RandomLoss) ShouldDrop(now time.Time, pktSize int, rng *DeterministicRNG) bool {
	if rl.DropProbability <= 0 {
		return false
	}
	if rl.DropProbability >= 1.0 {
		return true
	}
	return rng.Float64() < rl.DropProbability
}

// BurstLoss implements periodic burst loss pattern.
// For a period P, during a burst window of duration D:
//   - packets are dropped with probability BurstDropProb
// Outside the burst window:
//   - packets are dropped with probability BaseDropProb
type BurstLoss struct {
	Period          time.Duration // Time between burst starts
	BurstDuration   time.Duration // Duration of each burst
	BurstDropProb   float64       // Drop probability during burst [0.0, 1.0]
	BaseDropProb    float64       // Drop probability outside burst [0.0, 1.0]
	StartTime       time.Time     // Start time for burst schedule
}

// ShouldDrop returns true based on burst schedule and probabilities.
func (bl *BurstLoss) ShouldDrop(now time.Time, pktSize int, rng *DeterministicRNG) bool {
	// Calculate position within the period
	elapsed := now.Sub(bl.StartTime)
	if elapsed < 0 {
		elapsed = 0
	}

	// Position within current period
	positionInPeriod := elapsed % bl.Period

	// Check if we're in a burst window
	inBurst := positionInPeriod < bl.BurstDuration

	// Select drop probability based on burst state
	dropProb := bl.BaseDropProb
	if inBurst {
		dropProb = bl.BurstDropProb
	}

	if dropProb <= 0 {
		return false
	}
	if dropProb >= 1.0 {
		return true
	}

	return rng.Float64() < dropProb
}

// NewRandomLoss creates a random loss model.
func NewRandomLoss(dropProbability float64) *RandomLoss {
	return &RandomLoss{
		DropProbability: dropProbability,
	}
}

// NewBurstLoss creates a burst loss model.
func NewBurstLoss(period, burstDuration time.Duration, burstDropProb, baseDropProb float64, startTime time.Time) *BurstLoss {
	return &BurstLoss{
		Period:        period,
		BurstDuration: burstDuration,
		BurstDropProb: burstDropProb,
		BaseDropProb:  baseDropProb,
		StartTime:     startTime,
	}
}

// BlackholeLoss drops all packets within a time window.
// This simulates a link failure or complete network partition.
type BlackholeLoss struct {
	StartTime time.Time     // When blackhole begins
	Duration  time.Duration // How long blackhole lasts
	BaseModel LossModel     // Optional base loss model outside blackhole window
}

// ShouldDrop returns true if within blackhole window, otherwise delegates to BaseModel.
func (bl *BlackholeLoss) ShouldDrop(now time.Time, pktSize int, rng *DeterministicRNG) bool {
	elapsed := now.Sub(bl.StartTime)

	// Check if we're in blackhole window
	if elapsed >= 0 && elapsed < bl.Duration {
		return true // Drop everything during blackhole
	}

	// Outside blackhole window, use base model if present
	if bl.BaseModel != nil {
		return bl.BaseModel.ShouldDrop(now, pktSize, rng)
	}

	return false
}

// NewBlackholeLoss creates a blackhole loss model.
func NewBlackholeLoss(startTime time.Time, duration time.Duration, baseModel LossModel) *BlackholeLoss {
	return &BlackholeLoss{
		StartTime: startTime,
		Duration:  duration,
		BaseModel: baseModel,
	}
}
