package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// BehaviorProfile represents an admin-issued client behavior profile.
// Profiles are DATA ONLY — they describe how a client SHOULD behave.
//
// Client MUST NOT:
//   - Modify profile fields
//   - Switch profiles autonomously
//   - Combine multiple profiles
//   - Ignore profile parameters
//
// All profile parameters are BOUNDED and VALIDATED on load.
type BehaviorProfile struct {
	ProfileID   string        `json:"profile_id"`
	Version     int           `json:"version"`
	Description string        `json:"description"`
	Gossip      GossipParams  `json:"gossip"`
	Session     SessionParams `json:"session"`
	Recovery    RecoveryParams `json:"recovery"`
	IssuedAt    time.Time     `json:"issued_at"`
	ExpiresAt   time.Time     `json:"expires_at"`
	Signature   string        `json:"signature"` // Admin signature
}

// GossipParams defines gossip behavior bounds.
// ALL values are validated against explicit min/max ranges.
type GossipParams struct {
	// Fanout is the number of peers to send gossip to.
	// Bounded: [1, 10]
	Fanout int `json:"fanout"`

	// IntervalMS is the gossip interval in milliseconds.
	// Bounded: [1000, 60000] (1s to 60s)
	IntervalMS int `json:"interval_ms"`

	// MaxMessageSize is the maximum gossip message payload.
	// Bounded: [64, 1024] bytes
	MaxMessageSize int `json:"max_message_size"`
}

// SessionParams defines session behavior bounds.
type SessionParams struct {
	// MaxSessions is the maximum concurrent sessions.
	// Bounded: [1, 10]
	MaxSessions int `json:"max_sessions"`

	// CheckIntervalMS is how often to poll session status.
	// Bounded: [5000, 60000] (5s to 60s)
	CheckIntervalMS int `json:"check_interval_ms"`
}

// RecoveryParams defines recovery behavior (read-only, Phase 8 handles actual recovery).
type RecoveryParams struct {
	// MinPeers is the minimum peers the client aims to maintain.
	// Bounded: [1, 10]
	MinPeers int `json:"min_peers"`

	// MaxAttempts is the maximum join attempts before giving up.
	// Bounded: [1, 100]
	MaxAttempts int `json:"max_attempts"`

	// BackoffBaseMS is the base backoff between attempts.
	// Bounded: [1000, 30000] (1s to 30s)
	BackoffBaseMS int `json:"backoff_base_ms"`
}

// ProfileErrors
var (
	ErrInvalidProfileFormat   = errors.New("invalid profile format")
	ErrProfileExpired         = errors.New("behavior profile expired")
	ErrProfileUnsupportedVersion = errors.New("unsupported profile version")

	// Parameter range violations
	ErrFanoutOutOfRange         = errors.New("fanout out of range [1, 10]")
	ErrIntervalOutOfRange       = errors.New("gossip interval out of range [1000, 60000]ms")
	ErrMaxMessageSizeOutOfRange = errors.New("max message size out of range [64, 1024]")
	ErrMaxSessionsOutOfRange    = errors.New("max sessions out of range [1, 10]")
	ErrCheckIntervalOutOfRange  = errors.New("check interval out of range [5000, 60000]ms")
	ErrMinPeersOutOfRange       = errors.New("min peers out of range [1, 10]")
	ErrMaxAttemptsOutOfRange    = errors.New("max attempts out of range [1, 100]")
	ErrBackoffBaseOutOfRange    = errors.New("backoff base out of range [1000, 30000]ms")
)

// LoadProfile loads and validates a behavior profile from a file.
func LoadProfile(profilePath string) (*BehaviorProfile, error) {
	data, err := os.ReadFile(profilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read profile: %w", err)
	}

	return ParseProfile(data)
}

// ParseProfile parses and validates a behavior profile from JSON.
func ParseProfile(data []byte) (*BehaviorProfile, error) {
	var profile BehaviorProfile
	if err := json.Unmarshal(data, &profile); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidProfileFormat, err)
	}

	// Validate structure
	if err := validateProfile(&profile); err != nil {
		return nil, err
	}

	return &profile, nil
}

// validateProfile checks all profile fields against bounds.
func validateProfile(p *BehaviorProfile) error {
	// Version check
	if p.Version != 1 {
		return fmt.Errorf("%w: got %d", ErrProfileUnsupportedVersion, p.Version)
	}

	// Expiry check
	if !p.ExpiresAt.IsZero() && time.Now().After(p.ExpiresAt) {
		return ErrProfileExpired
	}

	// Validate gossip parameters
	if err := validateGossipParams(&p.Gossip); err != nil {
		return err
	}

	// Validate session parameters
	if err := validateSessionParams(&p.Session); err != nil {
		return err
	}

	// Validate recovery parameters
	if err := validateRecoveryParams(&p.Recovery); err != nil {
		return err
	}

	return nil
}

// validateGossipParams validates gossip parameters against bounded ranges.
func validateGossipParams(g *GossipParams) error {
	if g.Fanout < 1 || g.Fanout > 10 {
		return fmt.Errorf("%w: got %d", ErrFanoutOutOfRange, g.Fanout)
	}
	if g.IntervalMS < 1000 || g.IntervalMS > 60000 {
		return fmt.Errorf("%w: got %d", ErrIntervalOutOfRange, g.IntervalMS)
	}
	if g.MaxMessageSize < 64 || g.MaxMessageSize > 1024 {
		return fmt.Errorf("%w: got %d", ErrMaxMessageSizeOutOfRange, g.MaxMessageSize)
	}
	return nil
}

// validateSessionParams validates session parameters against bounded ranges.
func validateSessionParams(s *SessionParams) error {
	if s.MaxSessions < 1 || s.MaxSessions > 10 {
		return fmt.Errorf("%w: got %d", ErrMaxSessionsOutOfRange, s.MaxSessions)
	}
	if s.CheckIntervalMS < 5000 || s.CheckIntervalMS > 60000 {
		return fmt.Errorf("%w: got %d", ErrCheckIntervalOutOfRange, s.CheckIntervalMS)
	}
	return nil
}

// validateRecoveryParams validates recovery parameters against bounded ranges.
func validateRecoveryParams(r *RecoveryParams) error {
	if r.MinPeers < 1 || r.MinPeers > 10 {
		return fmt.Errorf("%w: got %d", ErrMinPeersOutOfRange, r.MinPeers)
	}
	if r.MaxAttempts < 1 || r.MaxAttempts > 100 {
		return fmt.Errorf("%w: got %d", ErrMaxAttemptsOutOfRange, r.MaxAttempts)
	}
	if r.BackoffBaseMS < 1000 || r.BackoffBaseMS > 30000 {
		return fmt.Errorf("%w: got %d", ErrBackoffBaseOutOfRange, r.BackoffBaseMS)
	}
	return nil
}

// CreateDefaultProfile creates a default "normal" profile with safe bounds.
// This is a static baseline — NOT autonomously adjusted.
func CreateDefaultProfile() *BehaviorProfile {
	return &BehaviorProfile{
		ProfileID:   "default_normal",
		Version:     1,
		Description: "Default normal profile with conservative bounds",
		Gossip: GossipParams{
			Fanout:         3,    // Conservative
			IntervalMS:     5000, // 5 seconds
			MaxMessageSize: 512,  // Half the limit
		},
		Session: SessionParams{
			MaxSessions:     3,     // Conservative
			CheckIntervalMS: 10000, // 10 seconds
		},
		Recovery: RecoveryParams{
			MinPeers:      3,     // Minimum viable
			MaxAttempts:   10,    // Bounded
			BackoffBaseMS: 5000,  // 5 seconds
		},
		IssuedAt: time.Now(),
	}
}

// CloneProfile creates a deep copy of a profile (prevents modification of original).
func CloneProfile(p *BehaviorProfile) *BehaviorProfile {
	if p == nil {
		return nil
	}

	clone := *p // Value copy (all fields are value types)
	return &clone
}
