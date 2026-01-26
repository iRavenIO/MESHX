package pathcache

import (
	"math"
	"time"
)

// ScoringWeights defines weights for path scoring dimensions
type ScoringWeights struct {
	RTT        float64 `yaml:"rtt"`
	Loss       float64 `yaml:"loss"`
	BW         float64 `yaml:"bw"`
	Freshness  float64 `yaml:"freshness"`
	Reputation float64 `yaml:"reputation"`
}

// DefaultScoringWeights returns default weights
func DefaultScoringWeights() ScoringWeights {
	return ScoringWeights{
		RTT:        0.3,
		Loss:       0.25,
		BW:         0.2,
		Freshness:  0.15,
		Reputation: 0.1,
	}
}

// PathScorer computes path scores
type PathScorer struct {
	weights ScoringWeights
}

// NewPathScorer creates a new path scorer with given weights
func NewPathScorer(weights ScoringWeights) *PathScorer {
	return &PathScorer{
		weights: weights,
	}
}

// ComputeScore calculates the overall path score
// Returns a value between 0.0 (worst) and 1.0 (best)
func (ps *PathScorer) ComputeScore(path *Path, now time.Time) float64 {
	if path.Metrics == nil {
		return 0.0
	}

	// Compute individual dimension scores (all normalized to 0.0-1.0)
	rttScore := ps.computeRTTScore(path.Metrics.RTT)
	lossScore := ps.computeLossScore(path.Metrics.Loss)
	bwScore := ps.computeBWScore(path.Metrics.BW)
	freshnessScore := ps.computeFreshnessScore(path.LastProbe, now)
	reputationScore := path.Metrics.Reputation // Already 0.0-1.0

	// Weighted sum
	score := ps.weights.RTT*rttScore +
		ps.weights.Loss*lossScore +
		ps.weights.BW*bwScore +
		ps.weights.Freshness*freshnessScore +
		ps.weights.Reputation*reputationScore

	// Clamp to [0.0, 1.0]
	if score < 0.0 {
		score = 0.0
	}
	if score > 1.0 {
		score = 1.0
	}

	return score
}

// computeRTTScore converts RTT to a score (lower RTT = higher score)
// Uses exponential decay: score = exp(-RTT / tau)
func (ps *PathScorer) computeRTTScore(rtt time.Duration) float64 {
	if rtt <= 0 {
		return 0.0
	}

	// Tau = 100ms (reference RTT)
	// RTT = 10ms  => score ≈ 0.90
	// RTT = 100ms => score ≈ 0.37
	// RTT = 500ms => score ≈ 0.01
	tau := 100.0 // milliseconds
	rttMs := float64(rtt.Milliseconds())

	score := math.Exp(-rttMs / tau)
	return score
}

// computeLossScore converts loss to a score (lower loss = higher score)
// Linear: score = 1.0 - loss
func (ps *PathScorer) computeLossScore(loss float64) float64 {
	if loss < 0.0 {
		loss = 0.0
	}
	if loss > 1.0 {
		loss = 1.0
	}

	return 1.0 - loss
}

// computeBWScore converts bandwidth to a score (higher BW = higher score)
// Uses logarithmic scaling: score = log10(BW / MIN_BW) / log10(MAX_BW / MIN_BW)
func (ps *PathScorer) computeBWScore(bw uint64) float64 {
	if bw == 0 {
		return 0.0
	}

	// Reference bandwidth range: 1 Mbps - 1 Gbps
	minBW := 1_000_000.0   // 1 Mbps
	maxBW := 1_000_000_000.0 // 1 Gbps

	bwFloat := float64(bw)

	if bwFloat <= minBW {
		return 0.0
	}
	if bwFloat >= maxBW {
		return 1.0
	}

	// Logarithmic scale
	score := math.Log10(bwFloat/minBW) / math.Log10(maxBW/minBW)
	return score
}

// computeFreshnessScore converts probe age to a score (more recent = higher score)
// Uses exponential decay: score = exp(-age / tau)
func (ps *PathScorer) computeFreshnessScore(lastProbe, now time.Time) float64 {
	age := now.Sub(lastProbe)
	if age < 0 {
		age = 0
	}

	// Tau = 60s (reference age)
	// age = 0s   => score = 1.0
	// age = 60s  => score ≈ 0.37
	// age = 300s => score ≈ 0.01
	tau := 60.0 // seconds
	ageSeconds := age.Seconds()

	score := math.Exp(-ageSeconds / tau)
	return score
}

// UpdateScore updates the path's cached score
func (ps *PathScorer) UpdateScore(path *Path, now time.Time) {
	path.Score = ps.ComputeScore(path, now)
}
