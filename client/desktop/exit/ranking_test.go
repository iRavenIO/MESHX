package exit

import (
	"testing"
)

func TestRankerScore(t *testing.T) {
	ranker := NewRanker()

	tests := []struct {
		name     string
		candidate Candidate
		minScore float64
		maxScore float64
	}{
		{
			name: "Perfect candidate",
			candidate: Candidate{
				LatencyMs:   0, // Will use default
				Reliability: 1.0,
				Load:        0.0,
			},
			minScore: 0.8,
			maxScore: 1.0,
		},
		{
			name: "Poor candidate",
			candidate: Candidate{
				LatencyMs:   500,
				Reliability: 0.0,
				Load:        1.0,
			},
			minScore: 0.0,
			maxScore: 0.3,
		},
		{
			name: "Average candidate",
			candidate: Candidate{
				LatencyMs:   100,
				Reliability: 0.8,
				Load:        0.5,
			},
			minScore: 0.5,
			maxScore: 0.8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := ranker.Score(&tt.candidate)

			if score < tt.minScore || score > tt.maxScore {
				t.Errorf("Score %f not in expected range [%f, %f]", score, tt.minScore, tt.maxScore)
			}
		})
	}
}

func TestRankerCompare(t *testing.T) {
	ranker := NewRanker()

	better := &Candidate{
		LatencyMs:   50,
		Reliability: 0.95,
		Load:        0.2,
	}

	worse := &Candidate{
		LatencyMs:   200,
		Reliability: 0.7,
		Load:        0.6,
	}

	result := ranker.Compare(better, worse)
	if result <= 0 {
		t.Error("Expected better candidate to have positive comparison result")
	}

	result = ranker.Compare(worse, better)
	if result >= 0 {
		t.Error("Expected worse candidate to have negative comparison result")
	}
}

func TestRankerWithCustomConfig(t *testing.T) {
	// Prioritize reliability over latency
	cfg := RankerConfig{
		LatencyWeight:     0.2,
		ReliabilityWeight: 0.6,
		LoadWeight:        0.2,
		MaxLatencyMs:      500,
	}
	ranker := NewRankerWithConfig(cfg)

	highReliability := &Candidate{
		LatencyMs:   200, // Higher latency
		Reliability: 1.0,
		Load:        0.5,
	}

	lowLatency := &Candidate{
		LatencyMs:   50, // Lower latency
		Reliability: 0.5,
		Load:        0.5,
	}

	// With reliability prioritized, high reliability should win
	result := ranker.Compare(highReliability, lowLatency)
	if result <= 0 {
		t.Error("Expected high reliability to win with reliability-prioritized config")
	}
}

func TestScoreClamp(t *testing.T) {
	ranker := NewRanker()

	// Test extreme values
	extreme := &Candidate{
		LatencyMs:   10000, // Way over max
		Reliability: 2.0,   // Over 1.0
		Load:        -1.0,  // Under 0.0
	}

	score := ranker.Score(extreme)

	if score < 0 || score > 1 {
		t.Errorf("Score %f should be clamped to [0, 1]", score)
	}
}

func TestLatencyProbe(t *testing.T) {
	probe := NewLatencyProbe()

	if probe == nil {
		t.Fatal("NewLatencyProbe returned nil")
	}

	// Measure returns a placeholder for now
	latency := probe.Measure("192.168.1.1:4433")

	if latency < 0 {
		t.Errorf("Expected non-negative latency, got %d", latency)
	}
}
