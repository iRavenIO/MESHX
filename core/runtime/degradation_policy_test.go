package runtime

import (
	"testing"

	"github.com/iRavenIO/MESHX/core/proto"
)

func TestDegradationPolicy_ShouldAcceptNeighbor_FRESH(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)

	// FRESH: Accept all neighbor types
	tests := []struct {
		name          string
		candidateKind CandidateKind
		expected      bool
	}{
		{"KNOWN_SEED", KNOWN_SEED, true},
		{"KNOWN_CACHED", KNOWN_CACHED, true},
		{"NEW_UNKNOWN", NEW_UNKNOWN, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptNeighbor(FRESH, proto.NodeRole_NODE_ROLE_CLIENT, tt.candidateKind)
			if result != tt.expected {
				t.Errorf("FRESH: expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptNeighbor_STALE(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)

	// STALE: Accept all neighbor types (budgets tightened separately)
	tests := []struct {
		name          string
		candidateKind CandidateKind
		expected      bool
	}{
		{"KNOWN_SEED", KNOWN_SEED, true},
		{"KNOWN_CACHED", KNOWN_CACHED, true},
		{"NEW_UNKNOWN", NEW_UNKNOWN, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptNeighbor(STALE, proto.NodeRole_NODE_ROLE_CLIENT, tt.candidateKind)
			if result != tt.expected {
				t.Errorf("STALE: expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptNeighbor_TOO_STALE(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)

	// TOO_STALE: Reject NEW_UNKNOWN, accept KNOWN_SEED/KNOWN_CACHED
	tests := []struct {
		name          string
		candidateKind CandidateKind
		expected      bool
	}{
		{"KNOWN_SEED", KNOWN_SEED, true},
		{"KNOWN_CACHED", KNOWN_CACHED, true},
		{"NEW_UNKNOWN", NEW_UNKNOWN, false}, // CRITICAL: Never accept new unknown when TOO_STALE
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptNeighbor(TOO_STALE, proto.NodeRole_NODE_ROLE_CLIENT, tt.candidateKind)
			if result != tt.expected {
				t.Errorf("TOO_STALE: expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptFlow_Client_TOO_STALE(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)

	tests := []struct {
		name     string
		flowKind FlowKind
		expected bool
	}{
		{"EXISTING_SESSION", EXISTING_SESSION, true},           // Allow existing
		{"NEW_SESSION", NEW_SESSION, false},                   // Reject new
		{"PREVIOUSLY_SEEN_PEER", PREVIOUSLY_SEEN_PEER, false}, // Reject new
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptFlow(TOO_STALE, proto.NodeRole_NODE_ROLE_CLIENT, tt.flowKind)
			if result != tt.expected {
				t.Errorf("Client TOO_STALE: expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptFlow_Exit_TOO_STALE_AllowPreviouslySeen(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_EXIT, true) // Allow previously seen

	tests := []struct {
		name     string
		flowKind FlowKind
		expected bool
	}{
		{"EXISTING_SESSION", EXISTING_SESSION, true},           // Allow existing
		{"PREVIOUSLY_SEEN_PEER", PREVIOUSLY_SEEN_PEER, true},   // Allow (configurable)
		{"NEW_SESSION", NEW_SESSION, false},                    // Reject completely new
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptFlow(TOO_STALE, proto.NodeRole_NODE_ROLE_EXIT, tt.flowKind)
			if result != tt.expected {
				t.Errorf("Exit TOO_STALE (allow_prev=true): expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptFlow_Exit_TOO_STALE_RejectPreviouslySeen(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_EXIT, false) // Reject previously seen

	tests := []struct {
		name     string
		flowKind FlowKind
		expected bool
	}{
		{"EXISTING_SESSION", EXISTING_SESSION, true},           // Allow existing
		{"PREVIOUSLY_SEEN_PEER", PREVIOUSLY_SEEN_PEER, false},  // Reject (configurable)
		{"NEW_SESSION", NEW_SESSION, false},                    // Reject completely new
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptFlow(TOO_STALE, proto.NodeRole_NODE_ROLE_EXIT, tt.flowKind)
			if result != tt.expected {
				t.Errorf("Exit TOO_STALE (allow_prev=false): expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_ShouldAcceptFlow_Relay_TOO_STALE(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_RELAY, false)

	tests := []struct {
		name     string
		flowKind FlowKind
		expected bool
	}{
		{"EXISTING_SESSION", EXISTING_SESSION, true},           // Allow forwarding from existing
		{"NEW_SESSION", NEW_SESSION, false},                   // Reject forwarding from new
		{"PREVIOUSLY_SEEN_PEER", PREVIOUSLY_SEEN_PEER, false}, // Reject forwarding from new
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := policy.ShouldAcceptFlow(TOO_STALE, proto.NodeRole_NODE_ROLE_RELAY, tt.flowKind)
			if result != tt.expected {
				t.Errorf("Relay TOO_STALE: expected %v for %s, got %v", tt.expected, tt.name, result)
			}
		})
	}
}

func TestDegradationPolicy_GetDialBudget(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)
	baseDialRate := 10

	tests := []struct {
		staleness StalenessState
		expected  int
	}{
		{FRESH, 10},      // 100%
		{STALE, 5},       // 50%
		{TOO_STALE, 2},   // 20%
	}

	for _, tt := range tests {
		t.Run(tt.staleness.String(), func(t *testing.T) {
			result := policy.GetDialBudget(tt.staleness, baseDialRate)
			if result != tt.expected {
				t.Errorf("GetDialBudget(%s, %d): expected %d, got %d", tt.staleness, baseDialRate, tt.expected, result)
			}
		})
	}
}

func TestDegradationPolicy_GetProbeBudget(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)
	baseProbeRate := 20

	tests := []struct {
		staleness StalenessState
		expected  int
	}{
		{FRESH, 20},      // 100%
		{STALE, 10},      // 50%
		{TOO_STALE, 4},   // 20%
	}

	for _, tt := range tests {
		t.Run(tt.staleness.String(), func(t *testing.T) {
			result := policy.GetProbeBudget(tt.staleness, baseProbeRate)
			if result != tt.expected {
				t.Errorf("GetProbeBudget(%s, %d): expected %d, got %d", tt.staleness, baseProbeRate, tt.expected, result)
			}
		})
	}
}

func TestDegradationPolicy_GetGossipBudget(t *testing.T) {
	policy := NewDegradationPolicy(proto.NodeRole_NODE_ROLE_CLIENT, false)
	baseGossipRate := 100000 // 100 KB/s

	tests := []struct {
		staleness StalenessState
		expected  int
	}{
		{FRESH, 100000},   // 100%
		{STALE, 50000},    // 50%
		{TOO_STALE, 20000}, // 20%
	}

	for _, tt := range tests {
		t.Run(tt.staleness.String(), func(t *testing.T) {
			result := policy.GetGossipBudget(tt.staleness, baseGossipRate)
			if result != tt.expected {
				t.Errorf("GetGossipBudget(%s, %d): expected %d, got %d", tt.staleness, baseGossipRate, tt.expected, result)
			}
		})
	}
}

func (s StalenessState) String() string {
	switch s {
	case FRESH:
		return "FRESH"
	case STALE:
		return "STALE"
	case TOO_STALE:
		return "TOO_STALE"
	default:
		return "UNKNOWN"
	}
}
