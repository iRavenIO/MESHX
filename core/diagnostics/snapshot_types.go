package diagnostics

import (
	"time"
)

// DumpStateSnapshot is the top-level diagnostics snapshot (NO SECRETS)
type DumpStateSnapshot struct {
	NodeID       string              `json:"node_id"`
	Role         string              `json:"role"`
	State        string              `json:"state"`
	Staleness    string              `json:"staleness"`
	UptimeMS     int64               `json:"uptime_ms"`      // Milliseconds
	MaxEpoch     uint64              `json:"max_epoch"`
	LatestSUH    string              `json:"latest_suh_id"`
	Neighbors    []NeighborSnapshot  `json:"neighbors"`
	Paths        []PathSnapshot      `json:"paths"`
	ActiveFlows  int                 `json:"active_flows"`
	Timestamp    string              `json:"timestamp"`      // RFC3339
}

// NeighborSnapshot represents a neighbor (NO SECRETS)
type NeighborSnapshot struct {
	NodeID       string `json:"node_id"`
	Role         string `json:"role"`
	Endpoint     string `json:"endpoint"`
	State        string `json:"state"`
	SRTT         string `json:"srtt"`           // Human-readable duration
	LastSeenAgo  string `json:"last_seen_ago"`  // Human-readable duration
	FailureCount int    `json:"failure_count"`
}

// PathSnapshot represents a path (NO SECRETS)
type PathSnapshot struct {
	PathID       string  `json:"path_id"`
	ExitID       string  `json:"exit_id"`
	Hops         []string `json:"hops"`
	RTT          string  `json:"rtt"`           // Human-readable duration
	Loss         float64 `json:"loss"`
	BWBPS        uint64  `json:"bw_bps"`
	Jitter       string  `json:"jitter"`        // Human-readable duration
	Reputation   float64 `json:"reputation"`
	LastProbeAgo string  `json:"last_probe_ago"` // Human-readable duration
	ExpiresIn    string  `json:"expires_in"`    // Human-readable duration
	Score        float64 `json:"score"`
}

// FlowSnapshot represents an active flow (NO SECRETS, NO KEYS)
type FlowSnapshot struct {
	FlowID       string `json:"flow_id"`
	RemoteNodeID string `json:"remote_node_id"`
	Role         string `json:"role"` // "CLIENT" or "EXIT"
	State        string `json:"state"`
	Destination  string `json:"destination,omitempty"` // Only for client
	BytesSent    uint64 `json:"bytes_sent"`
	BytesRecv    uint64 `json:"bytes_recv"`
	StartedAgo   string `json:"started_ago"`           // Human-readable duration
	LastActivity string `json:"last_activity_ago"`     // Human-readable duration

	// FORBIDDEN FIELDS (compile-time guard):
	// E2EMasterKey - MUST NOT be included
	// CK_up - MUST NOT be included
	// CK_down - MUST NOT be included
	// Any raw crypto material - MUST NOT be included
}

// FormatDuration converts time.Duration to human-readable string
func FormatDuration(d time.Duration) string {
	if d < 0 {
		return "0s"
	}

	// Round to milliseconds for readability
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	if d < time.Minute {
		return d.Round(100 * time.Millisecond).String()
	}
	if d < time.Hour {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}

// FormatTimestamp converts time.Time to RFC3339 string
func FormatTimestamp(t time.Time) string {
	return t.Format(time.RFC3339)
}

// FormatDurationSinceNow converts time.Time to "ago" duration
func FormatDurationSinceNow(t time.Time) string {
	return FormatDuration(time.Since(t))
}

// FormatDurationUntil converts time.Time to "in" duration
func FormatDurationUntil(t time.Time) string {
	d := time.Until(t)
	if d < 0 {
		return "expired"
	}
	return FormatDuration(d)
}
