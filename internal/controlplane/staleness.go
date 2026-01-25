package controlplane

import (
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
