// Package exit provides exit node ranking for the MESHX desktop client.
//
// Ranking formula: Score = (1 - latency/500) * 0.5 + reliability * 0.3 + (1 - load) * 0.2
// - Latency: Lower is better (normalized to 500ms max)
// - Reliability: Higher is better (0.0 - 1.0)
// - Load: Lower is better (0.0 - 1.0)
package exit

const (
	// DefaultLatencyWeight is the weight for latency in scoring.
	DefaultLatencyWeight = 0.5

	// DefaultReliabilityWeight is the weight for reliability in scoring.
	DefaultReliabilityWeight = 0.3

	// DefaultLoadWeight is the weight for load in scoring.
	DefaultLoadWeight = 0.2

	// MaxLatencyMs is the maximum latency for normalization.
	MaxLatencyMs = 500

	// DefaultLatencyMs is used when latency is not measured.
	DefaultLatencyMs = 100
)

// RankerConfig holds configuration for the ranker.
type RankerConfig struct {
	LatencyWeight     float64
	ReliabilityWeight float64
	LoadWeight        float64
	MaxLatencyMs      int
}

// DefaultRankerConfig returns default ranker configuration.
func DefaultRankerConfig() RankerConfig {
	return RankerConfig{
		LatencyWeight:     DefaultLatencyWeight,
		ReliabilityWeight: DefaultReliabilityWeight,
		LoadWeight:        DefaultLoadWeight,
		MaxLatencyMs:      MaxLatencyMs,
	}
}

// Ranker calculates exit node quality scores.
type Ranker struct {
	config RankerConfig
}

// NewRanker creates a new ranker with default configuration.
func NewRanker() *Ranker {
	return &Ranker{
		config: DefaultRankerConfig(),
	}
}

// NewRankerWithConfig creates a ranker with custom configuration.
func NewRankerWithConfig(cfg RankerConfig) *Ranker {
	// Normalize weights
	total := cfg.LatencyWeight + cfg.ReliabilityWeight + cfg.LoadWeight
	if total > 0 {
		cfg.LatencyWeight /= total
		cfg.ReliabilityWeight /= total
		cfg.LoadWeight /= total
	} else {
		cfg = DefaultRankerConfig()
	}

	return &Ranker{config: cfg}
}

// Score calculates the quality score for a candidate.
// Returns a value between 0.0 and 1.0 (higher is better).
func (r *Ranker) Score(c *Candidate) float64 {
	// Latency component (lower is better)
	latency := c.LatencyMs
	if latency <= 0 {
		latency = DefaultLatencyMs
	}
	if latency > r.config.MaxLatencyMs {
		latency = r.config.MaxLatencyMs
	}
	latencyScore := 1.0 - float64(latency)/float64(r.config.MaxLatencyMs)

	// Reliability component (higher is better)
	reliability := c.Reliability
	if reliability < 0 {
		reliability = 0
	}
	if reliability > 1 {
		reliability = 1
	}

	// Load component (lower is better)
	load := c.Load
	if load < 0 {
		load = 0
	}
	if load > 1 {
		load = 1
	}
	loadScore := 1.0 - load

	// Weighted sum
	score := r.config.LatencyWeight*latencyScore +
		r.config.ReliabilityWeight*reliability +
		r.config.LoadWeight*loadScore

	// Clamp to [0, 1]
	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}

	return score
}

// Compare compares two candidates.
// Returns positive if a is better, negative if b is better, 0 if equal.
func (r *Ranker) Compare(a, b *Candidate) int {
	scoreA := r.Score(a)
	scoreB := r.Score(b)

	if scoreA > scoreB {
		return 1
	}
	if scoreA < scoreB {
		return -1
	}
	return 0
}

// LatencyProbe measures latency to an endpoint.
type LatencyProbe struct {
	// Timeout is the maximum time to wait for a response.
	TimeoutMs int
}

// NewLatencyProbe creates a new latency probe.
func NewLatencyProbe() *LatencyProbe {
	return &LatencyProbe{
		TimeoutMs: 5000, // 5 second timeout
	}
}

// Measure measures the latency to an endpoint.
// Returns latency in milliseconds, or -1 on error.
func (p *LatencyProbe) Measure(endpoint string) int {
	// TODO: Implement actual latency measurement
	// This could use:
	// 1. ICMP ping (requires privileges)
	// 2. TCP connect time
	// 3. QUIC handshake time
	// 4. Application-level probe

	// For now, return a placeholder value
	_ = endpoint
	return DefaultLatencyMs
}
