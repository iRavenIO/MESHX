package controlplane

import (
	"errors"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

// StalenessState represents the staleness state of the control plane
type StalenessState int

const (
	// StateFresh indicates the control plane is up-to-date
	StateFresh StalenessState = iota
	// StateStale indicates the control plane is behind but operational
	StateStale
	// StateTooStale indicates the control plane is too far behind
	StateTooStale
)

func (s StalenessState) String() string {
	switch s {
	case StateFresh:
		return "FRESH"
	case StateStale:
		return "STALE"
	case StateTooStale:
		return "TOO_STALE"
	default:
		return "UNKNOWN"
	}
}

// StalenessDetector detects staleness of the control plane state
type StalenessDetector struct {
	freshnessTTL  time.Duration
	stalenessTTL  time.Duration
	lastUpdateTime time.Time
}

// NewStalenessDetector creates a new staleness detector
func NewStalenessDetector(freshnessTTL, stalenessTTL time.Duration) *StalenessDetector {
	return &StalenessDetector{
		freshnessTTL:  freshnessTTL,
		stalenessTTL:  stalenessTTL,
		lastUpdateTime: time.Now(),
	}
}

// UpdateReceived marks that an update was received
func (sd *StalenessDetector) UpdateReceived() {
	sd.lastUpdateTime = time.Now()
}

// ComputeStaleness computes the staleness state based on time and peer epoch hints
func (sd *StalenessDetector) ComputeStaleness(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64) StalenessState {
	timeSinceUpdate := now.Sub(sd.lastUpdateTime)

	// Check time-based staleness
	if timeSinceUpdate > sd.stalenessTTL {
		return StateTooStale
	}
	if timeSinceUpdate > sd.freshnessTTL {
		return StateStale
	}

	// Check epoch-based staleness (compared to peers)
	if len(peerEpochHints) > 0 {
		maxPeerEpoch := uint64(0)
		for _, epoch := range peerEpochHints {
			if epoch > maxPeerEpoch {
				maxPeerEpoch = epoch
			}
		}

		// If we're significantly behind peers, we're stale
		epochDiff := maxPeerEpoch - myEpoch
		if epochDiff > 100 { // Too far behind
			return StateTooStale
		} else if epochDiff > 10 { // Somewhat behind
			return StateStale
		}
	}

	return StateFresh
}

// GetState returns the current staleness state
func (sd *StalenessDetector) GetState(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64) StalenessState {
	return sd.ComputeStaleness(now, myEpoch, peerEpochHints)
}

// IsFresh returns true if the state is fresh
func (sd *StalenessDetector) IsFresh(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64) bool {
	return sd.ComputeStaleness(now, myEpoch, peerEpochHints) == StateFresh
}

// IsStale returns true if the state is stale (but not too stale)
func (sd *StalenessDetector) IsStale(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64) bool {
	return sd.ComputeStaleness(now, myEpoch, peerEpochHints) == StateStale
}

// IsTooStale returns true if the state is too stale
func (sd *StalenessDetector) IsTooStale(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64) bool {
	return sd.ComputeStaleness(now, myEpoch, peerEpochHints) == StateTooStale
}

// GetLastUpdateTime returns the time of the last update
func (sd *StalenessDetector) GetLastUpdateTime() time.Time {
	return sd.lastUpdateTime
}

// TimeSinceLastUpdate returns the duration since the last update
func (sd *StalenessDetector) TimeSinceLastUpdate(now time.Time) time.Duration {
	return now.Sub(sd.lastUpdateTime)
}

// StalenessBehavior defines behavior based on staleness state and role
type StalenessBehavior struct {
	// Flow creation
	CanCreateFlow bool

	// Path discovery
	CanDiscoverPaths bool

	// Claims acceptance
	AcceptSelfClaims   bool
	AcceptThirdPartyClaims bool

	// Connection acceptance
	AcceptNewNeighbors bool

	// Anti-entropy frequency
	AntiEntropyInterval time.Duration

	// Warnings/Logs
	ShouldLogWarnings bool
}

// GetBehavior returns the appropriate behavior for a given staleness state and role
func GetBehavior(state StalenessState, role NodeRole) *StalenessBehavior {
	switch state {
	case StateFresh:
		return &StalenessBehavior{
			CanCreateFlow:          true,
			CanDiscoverPaths:       true,
			AcceptSelfClaims:       true,
			AcceptThirdPartyClaims: true,
			AcceptNewNeighbors:     true,
			AntiEntropyInterval:    AntiEntropyInterval, // 60s
			ShouldLogWarnings:      false,
		}

	case StateStale:
		return &StalenessBehavior{
			CanCreateFlow:          true,  // With warning
			CanDiscoverPaths:       true,  // Prefer cached paths
			AcceptSelfClaims:       true,
			AcceptThirdPartyClaims: false, // Reject third-party claims
			AcceptNewNeighbors:     true,  // Prefer FRESH neighbors
			AntiEntropyInterval:    AntiEntropyIntervalStale, // 30s
			ShouldLogWarnings:      true,
		}

	case StateTooStale:
		// Role-specific behavior for TOO_STALE
		switch role {
		case NodeRoleClient:
			return &StalenessBehavior{
				CanCreateFlow:          false, // REFUSE new flows
				CanDiscoverPaths:       false, // NO path discovery (cached only)
				AcceptSelfClaims:       true,  // Accept only self ENDPOINT claims
				AcceptThirdPartyClaims: false,
				AcceptNewNeighbors:     false, // Except from FRESH nodes for anti-entropy
				AntiEntropyInterval:    AntiEntropyIntervalEmergency, // 10s
				ShouldLogWarnings:      true,
			}

		case NodeRoleRelay, NodeRoleExit:
			return &StalenessBehavior{
				CanCreateFlow:          false, // REFUSE new flows
				CanDiscoverPaths:       false,
				AcceptSelfClaims:       true,
				AcceptThirdPartyClaims: false,
				AcceptNewNeighbors:     false,
				AntiEntropyInterval:    AntiEntropyIntervalEmergency, // 10s
				ShouldLogWarnings:      true,
			}

		default:
			return &StalenessBehavior{
				CanCreateFlow:          false,
				CanDiscoverPaths:       false,
				AcceptSelfClaims:       true,
				AcceptThirdPartyClaims: false,
				AcceptNewNeighbors:     false,
				AntiEntropyInterval:    AntiEntropyIntervalEmergency,
				ShouldLogWarnings:      true,
			}
		}

	default:
		// Default to most restrictive behavior
		return &StalenessBehavior{
			CanCreateFlow:          false,
			CanDiscoverPaths:       false,
			AcceptSelfClaims:       false,
			AcceptThirdPartyClaims: false,
			AcceptNewNeighbors:     false,
			AntiEntropyInterval:    AntiEntropyIntervalEmergency,
			ShouldLogWarnings:      true,
		}
	}
}

// CanCreateNewFlow checks if a new flow can be created based on staleness
func (sd *StalenessDetector) CanCreateNewFlow(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64, role NodeRole) error {
	state := sd.ComputeStaleness(now, myEpoch, peerEpochHints)
	behavior := GetBehavior(state, role)

	if !behavior.CanCreateFlow {
		return ErrTooStaleRefuseFlow
	}

	return nil
}

// GetAntiEntropyInterval returns the appropriate anti-entropy interval based on staleness
func (sd *StalenessDetector) GetAntiEntropyInterval(now time.Time, myEpoch uint64, peerEpochHints map[crypto.NodeID]uint64, role NodeRole) time.Duration {
	state := sd.ComputeStaleness(now, myEpoch, peerEpochHints)
	behavior := GetBehavior(state, role)
	return behavior.AntiEntropyInterval
}

// Errors for staleness
var (
	ErrTooStaleRefuseFlow = errors.New("too stale: refusing new flow")
)
