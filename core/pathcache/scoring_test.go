package pathcache

import (
	"math"
	"testing"
	"time"
)

func TestPathScorer_RTTScore_Monotonicity(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())

	tests := []struct {
		rtt      time.Duration
		expected string // "higher" or "lower" compared to previous
	}{
		{10 * time.Millisecond, ""},
		{50 * time.Millisecond, "lower"},
		{100 * time.Millisecond, "lower"},
		{500 * time.Millisecond, "lower"},
	}

	var prevScore float64
	for i, tt := range tests {
		score := scorer.computeRTTScore(tt.rtt)

		if i > 0 {
			if tt.expected == "lower" && score >= prevScore {
				t.Errorf("RTT %v: expected lower score than %v, got %f >= %f",
					tt.rtt, tests[i-1].rtt, score, prevScore)
			}
		}

		prevScore = score
	}
}

func TestPathScorer_LossScore_Monotonicity(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())

	tests := []struct {
		loss     float64
		expected string
	}{
		{0.0, ""},
		{0.01, "lower"},
		{0.1, "lower"},
		{0.5, "lower"},
		{1.0, "lower"},
	}

	var prevScore float64
	for i, tt := range tests {
		score := scorer.computeLossScore(tt.loss)

		if i > 0 {
			if tt.expected == "lower" && score >= prevScore {
				t.Errorf("Loss %f: expected lower score than %f, got %f >= %f",
					tt.loss, tests[i-1].loss, score, prevScore)
			}
		}

		prevScore = score
	}
}

func TestPathScorer_BWScore_Monotonicity(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())

	tests := []struct {
		bw       uint64
		expected string
	}{
		{1_000_000, ""},        // 1 Mbps
		{10_000_000, "higher"}, // 10 Mbps
		{100_000_000, "higher"}, // 100 Mbps
		{1_000_000_000, "higher"}, // 1 Gbps
	}

	var prevScore float64
	for i, tt := range tests {
		score := scorer.computeBWScore(tt.bw)

		if i > 0 {
			if tt.expected == "higher" && score <= prevScore {
				t.Errorf("BW %d: expected higher score than %d, got %f <= %f",
					tt.bw, tests[i-1].bw, score, prevScore)
			}
		}

		prevScore = score
	}
}

func TestPathScorer_FreshnessScore_Monotonicity(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())
	now := time.Now()

	tests := []struct {
		lastProbe time.Time
		expected  string
	}{
		{now, ""},
		{now.Add(-30 * time.Second), "lower"},
		{now.Add(-60 * time.Second), "lower"},
		{now.Add(-300 * time.Second), "lower"},
	}

	var prevScore float64
	for i, tt := range tests {
		score := scorer.computeFreshnessScore(tt.lastProbe, now)

		if i > 0 {
			if tt.expected == "lower" && score >= prevScore {
				t.Errorf("LastProbe %v: expected lower score, got %f >= %f",
					tt.lastProbe, score, prevScore)
			}
		}

		prevScore = score
	}
}

func TestPathScorer_ComputeScore_BetterMetricsHigherScore(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())
	now := time.Now()

	goodPath := &Path{
		Metrics: &PathMetrics{
			RTT:        10 * time.Millisecond,
			Loss:       0.001,
			BW:         500_000_000, // 500 Mbps
			Reputation: 0.95,
		},
		LastProbe: now,
	}

	badPath := &Path{
		Metrics: &PathMetrics{
			RTT:        200 * time.Millisecond,
			Loss:       0.1,
			BW:         5_000_000, // 5 Mbps
			Reputation: 0.3,
		},
		LastProbe: now.Add(-5 * time.Minute),
	}

	goodScore := scorer.ComputeScore(goodPath, now)
	badScore := scorer.ComputeScore(badPath, now)

	if goodScore <= badScore {
		t.Errorf("Expected good path to have higher score, got good=%f, bad=%f", goodScore, badScore)
	}
}

func TestPathScorer_ComputeScore_WeightedProperly(t *testing.T) {
	// Test with extreme weights to verify each dimension contributes
	tests := []struct {
		name    string
		weights ScoringWeights
		path    *Path
		minScore float64
	}{
		{
			name: "RTT weighted heavily",
			weights: ScoringWeights{
				RTT:        1.0,
				Loss:       0.0,
				BW:         0.0,
				Freshness:  0.0,
				Reputation: 0.0,
			},
			path: &Path{
				Metrics: &PathMetrics{
					RTT:        10 * time.Millisecond, // Excellent
					Loss:       1.0,                    // Terrible (but ignored)
					BW:         0,                      // Terrible (but ignored)
					Reputation: 0.0,                    // Terrible (but ignored)
				},
				LastProbe: time.Now().Add(-1 * time.Hour), // Stale (but ignored)
			},
			minScore: 0.8, // Should be high due to excellent RTT
		},
		{
			name: "Loss weighted heavily",
			weights: ScoringWeights{
				RTT:        0.0,
				Loss:       1.0,
				BW:         0.0,
				Freshness:  0.0,
				Reputation: 0.0,
			},
			path: &Path{
				Metrics: &PathMetrics{
					RTT:        1000 * time.Millisecond, // Terrible (but ignored)
					Loss:       0.0,                      // Excellent
					BW:         0,                        // Terrible (but ignored)
					Reputation: 0.0,                      // Terrible (but ignored)
				},
				LastProbe: time.Now().Add(-1 * time.Hour),
			},
			minScore: 0.95, // Should be high due to zero loss
		},
	}

	now := time.Now()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scorer := NewPathScorer(tt.weights)
			score := scorer.ComputeScore(tt.path, now)

			if score < tt.minScore {
				t.Errorf("Expected score >= %f with focused weight, got %f", tt.minScore, score)
			}
		})
	}
}

func TestPathScorer_ComputeScore_BoundedZeroToOne(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())
	now := time.Now()

	// Test extreme values
	extremePaths := []*Path{
		{
			Metrics: &PathMetrics{
				RTT:        0,
				Loss:       0.0,
				BW:         math.MaxUint64,
				Reputation: 2.0, // Invalid high
			},
			LastProbe: now,
		},
		{
			Metrics: &PathMetrics{
				RTT:        1000 * time.Second,
				Loss:       2.0, // Invalid high
				BW:         0,
				Reputation: -1.0, // Invalid low
			},
			LastProbe: now.Add(-100 * time.Hour),
		},
	}

	for i, path := range extremePaths {
		score := scorer.ComputeScore(path, now)

		if score < 0.0 || score > 1.0 {
			t.Errorf("Path %d: score %f not in [0.0, 1.0]", i, score)
		}
	}
}

func TestPathScorer_UpdateScore(t *testing.T) {
	scorer := NewPathScorer(DefaultScoringWeights())
	now := time.Now()

	path := &Path{
		Metrics: &PathMetrics{
			RTT:        50 * time.Millisecond,
			Loss:       0.01,
			BW:         100_000_000,
			Reputation: 0.8,
		},
		LastProbe: now,
		Score:     0.0, // Uninitialized
	}

	scorer.UpdateScore(path, now)

	if path.Score == 0.0 {
		t.Error("Expected score to be updated from 0.0")
	}

	if path.Score < 0.0 || path.Score > 1.0 {
		t.Errorf("Updated score %f not in [0.0, 1.0]", path.Score)
	}
}
