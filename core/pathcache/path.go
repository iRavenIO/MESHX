package pathcache

import (
	"time"
)

// NodeID represents a 32-byte node identifier
type NodeID [32]byte

// PathID is a unique identifier for a path
type PathID [16]byte

// Path represents a route to an exit node
type Path struct {
	PathID    PathID
	ExitID    NodeID
	Hops      []NodeID // [Relay1, Relay2, Exit]
	Metrics   *PathMetrics
	LastProbe time.Time
	ExpiresAt time.Time // Replaces TTL, explicit expiry time
	Score     float64   // Cached score (computed on update)
}

// PathMetrics contains health metrics for a path
type PathMetrics struct {
	RTT        time.Duration
	Loss       float64 // 0.0 - 1.0
	BW         uint64  // bits/sec (estimated)
	Jitter     time.Duration
	Reputation float64 // 0.0 - 1.0 (higher is better)
}

// IsExpired checks if the path has expired
func (p *Path) IsExpired(now time.Time) bool {
	return now.After(p.ExpiresAt)
}

// PathSnapshot is a serializable representation of a path (no secrets)
type PathSnapshot struct {
	PathID       string        `json:"path_id"`
	ExitID       string        `json:"exit_id"`
	Hops         []string      `json:"hops"`
	RTT          string        `json:"rtt"`           // Human-readable duration
	Loss         float64       `json:"loss"`
	BW           uint64        `json:"bw_bps"`
	Jitter       string        `json:"jitter"`        // Human-readable duration
	Reputation   float64       `json:"reputation"`
	LastProbe    string        `json:"last_probe"`    // RFC3339 timestamp
	ExpiresAt    string        `json:"expires_at"`    // RFC3339 timestamp
	Score        float64       `json:"score"`
}

// ToSnapshot converts Path to PathSnapshot (no secrets)
func (p *Path) ToSnapshot() PathSnapshot {
	snapshot := PathSnapshot{
		PathID:     pathIDToString(p.PathID),
		ExitID:     nodeIDToString(p.ExitID),
		Hops:       make([]string, len(p.Hops)),
		LastProbe:  p.LastProbe.Format(time.RFC3339),
		ExpiresAt:  p.ExpiresAt.Format(time.RFC3339),
		Score:      p.Score,
	}

	for i, hop := range p.Hops {
		snapshot.Hops[i] = nodeIDToString(hop)
	}

	if p.Metrics != nil {
		snapshot.RTT = p.Metrics.RTT.String()
		snapshot.Loss = p.Metrics.Loss
		snapshot.BW = p.Metrics.BW
		snapshot.Jitter = p.Metrics.Jitter.String()
		snapshot.Reputation = p.Metrics.Reputation
	}

	return snapshot
}

// Helper functions for ID conversion (implement based on your hex encoding)
func pathIDToString(id PathID) string {
	// Simple hex encoding
	return string(id[:])
}

func nodeIDToString(id NodeID) string {
	// Simple hex encoding
	return string(id[:])
}
