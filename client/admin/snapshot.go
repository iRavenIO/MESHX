package admin

import "time"

// Snapshot types are IMMUTABLE data containers.
// They carry zero behavior — no methods that mutate, no references to live state.
// All fields are value types or read-only slices copied at capture time.
//
// Design invariant:
//   Snapshots are taken once. They are never updated in-place.
//   The admin panel renders snapshots. It never writes through them.

// SystemSnapshot is the top-level read-only view of the client system.
type SystemSnapshot struct {
	TakenAt          time.Time        `json:"taken_at"`
	Certificate      CertSnapshot     `json:"certificate"`
	Runtime          RuntimeSnapshot  `json:"runtime"`
	Metrics          MetricsSnapshot  `json:"metrics"`
	AuditLog         AuditLogSnapshot `json:"audit_log"`
	Profile          ProfileSnapshot  `json:"profile"`
	Health           HealthSnapshot   `json:"health"`
	ActionsAvailable bool             `json:"actions_available"` // Sprint 4: controlled action endpoints registered
}

// CertSnapshot is a read-only view of the local membership certificate.
// Contains ONLY display-safe fields. No key material is exposed.
type CertSnapshot struct {
	NodeID         string    `json:"node_id"`
	Role           string    `json:"role"`
	Platform       string    `json:"platform"`
	NotBefore      time.Time `json:"not_before"`
	NotAfter       time.Time `json:"not_after"`
	Status         string    `json:"status"`         // "VALID", "EXPIRED", "EXPIRING_SOON", "NOT_YET_VALID"
	SigFingerprint string    `json:"sig_fingerprint"` // First 16 hex chars of admin sig SHA-256
	Available      bool      `json:"available"`       // Whether a certificate is loaded
}

// RuntimeSnapshot is a read-only view of the client runtime state.
// No session IDs, no peer addresses, no topology.
type RuntimeSnapshot struct {
	State            string `json:"state"`             // "INIT", "CONNECTING", "CONNECTED", etc.
	ActiveSessions   int    `json:"active_sessions"`   // Count only — no identities
	EventCount       int    `json:"event_count"`       // How many events logged
	LastEventMessage string `json:"last_event_message"`
	LastEventTime    time.Time `json:"last_event_time"`
}

// MetricsSnapshot is a bounded, aggregate-only view of metrics.
// No per-peer identifiers. No real-time streaming.
type MetricsSnapshot struct {
	ActivePeerCount int       `json:"active_peer_count"` // Summary count only
	SnapshotTime    time.Time `json:"snapshot_time"`
	Labels          []string  `json:"labels"` // Metric names present (no values that leak topology)
}

// AuditLogSnapshot is a read-only, append-only view of audit records.
// No filtering that reveals topology. No deletion.
type AuditLogSnapshot struct {
	Entries []AuditEntry `json:"entries"`
	Total   int          `json:"total"` // Total count (entries may be bounded)
}

// AuditEntry is a single audit record.
type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Category  string    `json:"category"` // "BOOTSTRAP", "SESSION", "GOSSIP", "PROFILE", "RUNTIME"
	Message   string    `json:"message"`
}

// ProfileSnapshot is a read-only display of the active behavior profile.
// Explicitly marks profile type. No editing capability.
type ProfileSnapshot struct {
	ProfileID   string             `json:"profile_id"`
	Version     int                `json:"version"`
	Description string             `json:"description"`
	Type        string             `json:"type"` // "NORMAL" or "CRISIS"
	Gossip      GossipParamDisplay `json:"gossip"`
	Session     SessionParamDisplay `json:"session"`
	Recovery    RecoveryParamDisplay `json:"recovery"`
	IssuedAt    time.Time          `json:"issued_at"`
	ExpiresAt   time.Time          `json:"expires_at"`
	Available   bool               `json:"available"` // Whether a profile is loaded
}

// GossipParamDisplay shows gossip bounds (read-only).
type GossipParamDisplay struct {
	Fanout         int `json:"fanout"`          // [1, 10]
	IntervalMS     int `json:"interval_ms"`     // [1000, 60000]
	MaxMessageSize int `json:"max_message_size"` // [64, 1024]
}

// SessionParamDisplay shows session bounds (read-only).
type SessionParamDisplay struct {
	MaxSessions     int `json:"max_sessions"`      // [1, 10]
	CheckIntervalMS int `json:"check_interval_ms"` // [5000, 60000]
}

// RecoveryParamDisplay shows recovery bounds (read-only).
type RecoveryParamDisplay struct {
	MinPeers      int `json:"min_peers"`       // [1, 10]
	MaxAttempts   int `json:"max_attempts"`    // [1, 100]
	BackoffBaseMS int `json:"backoff_base_ms"` // [1000, 30000]
}

// HealthSnapshot is a consolidated health view.
type HealthSnapshot struct {
	SessionStatus      string `json:"session_status"`      // "ACTIVE", "TERMINATED", "NONE"
	RecoveryStatus     string `json:"recovery_status"`     // "IDLE", "IN_PROGRESS", "EXHAUSTED"
	CertificateStatus  string `json:"certificate_status"`  // "VALID", "EXPIRED", "EXPIRING_SOON", "UNAVAILABLE"
	MetricsServerStatus string `json:"metrics_server_status"` // "RUNNING", "UNAVAILABLE"
	OverallHealth      string `json:"overall_health"`      // "HEALTHY", "DEGRADED", "CRITICAL"
}
