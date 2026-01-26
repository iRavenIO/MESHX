package runtime

import (
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

// CandidateKind distinguishes neighbor candidate types
type CandidateKind int

const (
	KNOWN_SEED CandidateKind = iota
	KNOWN_CACHED
	NEW_UNKNOWN
)

// FlowKind distinguishes flow establishment types
type FlowKind int

const (
	EXISTING_SESSION FlowKind = iota
	NEW_SESSION
	PREVIOUSLY_SEEN_PEER
)

// StalenessState represents freshness of control-plane state
type StalenessState int

const (
	FRESH StalenessState = iota
	STALE
	TOO_STALE
)

// HysteresisConfig defines state transition cooldowns
type HysteresisConfig struct {
	MinFreshBeforeStale    time.Duration `yaml:"min_fresh_before_stale"`
	MinStaleBeforeTooStale time.Duration `yaml:"min_stale_before_too_stale"`
	MinTooStaleBeforeStale time.Duration `yaml:"min_too_stale_before_stale"`
}

// DefaultHysteresisConfig returns default cooldown values
func DefaultHysteresisConfig() HysteresisConfig {
	return HysteresisConfig{
		MinFreshBeforeStale:    5 * time.Minute,
		MinStaleBeforeTooStale: 30 * time.Minute,
		MinTooStaleBeforeStale: 10 * time.Minute,
	}
}

// DegradationPolicy defines role-aware behavior under staleness
type DegradationPolicy interface {
	// ShouldAcceptNeighbor checks if new neighbor should be accepted
	ShouldAcceptNeighbor(staleness StalenessState, role proto.NodeRole, candidateKind CandidateKind) bool

	// ShouldAcceptFlow checks if new flow should be accepted
	ShouldAcceptFlow(staleness StalenessState, role proto.NodeRole, flowKind FlowKind) bool

	// GetDialBudget returns dial budget based on staleness
	GetDialBudget(staleness StalenessState, baseDialRate int) int

	// GetProbeBudget returns probe budget based on staleness
	GetProbeBudget(staleness StalenessState, baseProbeRate int) int

	// GetGossipBudget returns gossip budget based on staleness
	GetGossipBudget(staleness StalenessState, baseGossipRate int) int
}

// DegradationPolicyImpl implements role-aware degradation rules
type DegradationPolicyImpl struct {
	Role                     proto.NodeRole
	AllowExitPreviouslySeenFlows bool // Configurable for Exit role
}

// NewDegradationPolicy creates a new degradation policy for the given role
func NewDegradationPolicy(role proto.NodeRole, allowExitPreviouslySeenFlows bool) *DegradationPolicyImpl {
	return &DegradationPolicyImpl{
		Role:                     role,
		AllowExitPreviouslySeenFlows: allowExitPreviouslySeenFlows,
	}
}

// ShouldAcceptNeighbor implements role-aware neighbor acceptance
func (p *DegradationPolicyImpl) ShouldAcceptNeighbor(
	staleness StalenessState,
	role proto.NodeRole,
	candidateKind CandidateKind,
) bool {
	switch staleness {
	case FRESH:
		// Accept all neighbors when FRESH
		return true

	case STALE:
		// Accept neighbors normally but with tightened budgets
		return true

	case TOO_STALE:
		// Critical: prevent unbounded growth when stale
		switch candidateKind {
		case NEW_UNKNOWN:
			// NEVER accept NEW_UNKNOWN neighbors when TOO_STALE
			return false

		case KNOWN_SEED, KNOWN_CACHED:
			// Accept known seeds/cached neighbors only to recover connectivity
			// This is bounded by dial budget (enforced separately)
			return true

		default:
			return false
		}

	default:
		return false
	}
}

// ShouldAcceptFlow implements role-aware flow acceptance
func (p *DegradationPolicyImpl) ShouldAcceptFlow(
	staleness StalenessState,
	role proto.NodeRole,
	flowKind FlowKind,
) bool {
	switch staleness {
	case FRESH:
		// Accept all flows when FRESH
		return true

	case STALE:
		// Accept flows normally but with tightened caps
		return true

	case TOO_STALE:
		// Role-specific behavior when TOO_STALE
		switch role {
		case proto.NodeRole_NODE_ROLE_CLIENT:
			// Client: reject NEW flows, allow existing to continue
			switch flowKind {
			case EXISTING_SESSION:
				return true
			case NEW_SESSION, PREVIOUSLY_SEEN_PEER:
				return false
			default:
				return false
			}

		case proto.NodeRole_NODE_ROLE_EXIT:
			// Exit: configurable behavior
			switch flowKind {
			case EXISTING_SESSION:
				// Always allow existing sessions to continue
				return true
			case PREVIOUSLY_SEEN_PEER:
				// Configurable: allow flows from previously seen peers
				return p.AllowExitPreviouslySeenFlows
			case NEW_SESSION:
				// Reject flows from completely new sessions
				return false
			default:
				return false
			}

		case proto.NodeRole_NODE_ROLE_RELAY:
			// Relay: does not "accept flows" (it forwards)
			// But may accept forwarding state only from existing sessions
			switch flowKind {
			case EXISTING_SESSION:
				return true
			case NEW_SESSION, PREVIOUSLY_SEEN_PEER:
				return false
			default:
				return false
			}

		default:
			return false
		}

	default:
		return false
	}
}

// GetDialBudget returns dial budget based on staleness
func (p *DegradationPolicyImpl) GetDialBudget(staleness StalenessState, baseDialRate int) int {
	switch staleness {
	case FRESH:
		return baseDialRate
	case STALE:
		// Reduce by 50% when STALE
		return baseDialRate / 2
	case TOO_STALE:
		// Reduce by 80% when TOO_STALE (minimal connectivity recovery only)
		return baseDialRate / 5
	default:
		return 0
	}
}

// GetProbeBudget returns probe budget based on staleness
func (p *DegradationPolicyImpl) GetProbeBudget(staleness StalenessState, baseProbeRate int) int {
	switch staleness {
	case FRESH:
		return baseProbeRate
	case STALE:
		// Reduce by 50% when STALE
		return baseProbeRate / 2
	case TOO_STALE:
		// Reduce by 80% when TOO_STALE
		return baseProbeRate / 5
	default:
		return 0
	}
}

// GetGossipBudget returns gossip budget based on staleness
func (p *DegradationPolicyImpl) GetGossipBudget(staleness StalenessState, baseGossipRate int) int {
	switch staleness {
	case FRESH:
		return baseGossipRate
	case STALE:
		// Reduce by 50% when STALE
		return baseGossipRate / 2
	case TOO_STALE:
		// Reduce by 80% when TOO_STALE
		return baseGossipRate / 5
	default:
		return 0
	}
}
