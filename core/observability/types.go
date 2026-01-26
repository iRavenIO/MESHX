package observability

import (
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

// NodeID represents a 32-byte node identifier
type NodeID [32]byte

// PresenceState represents the state of a node in the presence store
type PresenceState int

const (
	PresenceStateRecentlySeen PresenceState = iota // Seen in window, not connected
	PresenceStateConnected                          // Active session
)

// PresenceEntry represents a single observed node in the presence store
type PresenceEntry struct {
	NodeID    NodeID
	Role      proto.NodeRole
	FirstSeen time.Time
	LastSeen  time.Time
	State     PresenceState

	// Optional fields (privacy-aware)
	ObservedSrcIP string // Coarse or hashed (e.g., "1.2.3.0/24")
	ASN           uint32 // Autonomous System Number
	Region        string // Coarse region tag (e.g., "us-west")
	SRTT_ms       int64  // Smoothed RTT (milliseconds)
}

// Config contains observability configuration
type Config struct {
	// Feature flag
	Enabled bool `yaml:"enabled"`

	// Store configuration
	WindowSize    time.Duration `yaml:"window_size"`
	MaxEntries    int           `yaml:"max_entries"`
	PruneInterval time.Duration `yaml:"prune_interval"`

	// Privacy configuration
	IPPrivacyMode      string `yaml:"ip_privacy_mode"` // "disabled", "coarse", "hashed"
	CollectASN         bool   `yaml:"collect_asn"`
	CollectRegion      bool   `yaml:"collect_region"`
	CollectRTT         bool   `yaml:"collect_rtt"`
	MaxEntriesPerReport int    `yaml:"max_entries_per_report"`
}

// DefaultConfig returns default observability configuration
func DefaultConfig() *Config {
	return &Config{
		Enabled:             false, // Disabled by default
		WindowSize:          10 * time.Minute,
		MaxEntries:          10000,
		PruneInterval:       1 * time.Minute,
		IPPrivacyMode:       "coarse",
		CollectASN:          false,
		CollectRegion:       false,
		CollectRTT:          false,
		MaxEntriesPerReport: 5000,
	}
}

// Validate checks if the configuration is valid
func (c *Config) Validate() error {
	if c.WindowSize <= 0 {
		return ErrInvalidWindowSize
	}
	if c.MaxEntries <= 0 {
		return ErrInvalidMaxEntries
	}
	if c.PruneInterval <= 0 {
		return ErrInvalidPruneInterval
	}
	if c.MaxEntriesPerReport <= 0 || c.MaxEntriesPerReport > c.MaxEntries {
		return ErrInvalidMaxEntriesPerReport
	}

	// Validate IP privacy mode
	switch c.IPPrivacyMode {
	case "disabled", "coarse", "hashed":
		// Valid
	default:
		return ErrInvalidIPPrivacyMode
	}

	return nil
}

// ConvertPresenceStateToProto converts internal PresenceState to proto enum
func ConvertPresenceStateToProto(state PresenceState) proto.PresenceState {
	switch state {
	case PresenceStateConnected:
		return proto.PresenceState_PRESENCE_STATE_CONNECTED
	case PresenceStateRecentlySeen:
		return proto.PresenceState_PRESENCE_STATE_RECENTLY_SEEN
	default:
		return proto.PresenceState_PRESENCE_STATE_UNSPECIFIED
	}
}

// ConvertPresenceStateFromProto converts proto enum to internal PresenceState
func ConvertPresenceStateFromProto(state proto.PresenceState) PresenceState {
	switch state {
	case proto.PresenceState_PRESENCE_STATE_CONNECTED:
		return PresenceStateConnected
	case proto.PresenceState_PRESENCE_STATE_RECENTLY_SEEN:
		return PresenceStateRecentlySeen
	default:
		return PresenceStateRecentlySeen
	}
}

// String returns string representation of PresenceState
func (ps PresenceState) String() string {
	switch ps {
	case PresenceStateConnected:
		return "Connected"
	case PresenceStateRecentlySeen:
		return "RecentlySeen"
	default:
		return "Unknown"
	}
}

// String returns string representation of NodeID
func (n NodeID) String() string {
	return string(n[:])
}
