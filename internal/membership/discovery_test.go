package membership

import (
	"testing"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestFilterCandidates(t *testing.T) {
	logger := zap.NewNop()

	// Create discovery manager with nil dependencies (only need filter logic)
	neighborMgr := NewNeighborManager(6, 12, logger)
	hintCache := NewContactHintCache(logger)

	selfNodeID := crypto.NodeID{99, 99, 99}

	dm := &DiscoveryManager{
		neighborMgr: neighborMgr,
		hintCache:   hintCache,
		selfNodeID:  selfNodeID,
		logger:      logger,
	}

	// Add an existing neighbor
	existingNodeID := crypto.NodeID{1, 1, 1}
	neighbor := &Neighbor{
		NodeID: existingNodeID,
		Role:   "relay",
	}
	neighborMgr.AddNeighbor(neighbor)

	// Create hints
	hints := []*controlplane.ContactHint{
		{
			// Valid new candidate
			NodeID:   [32]byte{2, 2, 2},
			Endpoint: "2.2.2.2:9000",
			Role:     controlplane.NodeRoleRelay,
		},
		{
			// Self (should be filtered out)
			NodeID:   [32]byte(selfNodeID),
			Endpoint: "99.99.99.99:9000",
			Role:     controlplane.NodeRoleClient,
		},
		{
			// Existing neighbor (should be filtered out)
			NodeID:   [32]byte(existingNodeID),
			Endpoint: "1.1.1.1:9000",
			Role:     controlplane.NodeRoleRelay,
		},
		{
			// Invalid hint (empty endpoint)
			NodeID:   [32]byte{3, 3, 3},
			Endpoint: "",
			Role:     controlplane.NodeRoleRelay,
		},
		{
			// Valid new candidate
			NodeID:   [32]byte{4, 4, 4},
			Endpoint: "4.4.4.4:9000",
			Role:     controlplane.NodeRoleExit,
		},
	}

	// Filter
	filtered := dm.filterCandidates(hints)

	// Should only have 2 valid new candidates
	assert.Len(t, filtered, 2)

	// Check that self and existing neighbor are not in results
	for _, hint := range filtered {
		nodeID := crypto.NodeID(hint.NodeID)
		assert.NotEqual(t, selfNodeID, nodeID)
		assert.NotEqual(t, existingNodeID, nodeID)
	}
}

func TestOnContactHintsReceived(t *testing.T) {
	logger := zap.NewNop()

	neighborMgr := NewNeighborManager(6, 12, logger)
	hintCache := NewContactHintCache(logger)

	dm := &DiscoveryManager{
		neighborMgr: neighborMgr,
		hintCache:   hintCache,
		logger:      logger,
	}

	source := crypto.NodeID{1, 1, 1}

	hints := []*controlplane.ContactHint{
		{
			NodeID:   [32]byte{2, 2, 2},
			Endpoint: "2.2.2.2:9000",
			Role:     controlplane.NodeRoleRelay,
			Tags:     []string{"region=us-east"},
		},
		{
			NodeID:   [32]byte{3, 3, 3},
			Endpoint: "3.3.3.3:9000",
			Role:     controlplane.NodeRoleExit,
			Tags:     []string{"region=eu-west"},
		},
		{
			// Invalid hint (empty endpoint)
			NodeID:   [32]byte{4, 4, 4},
			Endpoint: "",
			Role:     controlplane.NodeRoleRelay,
		},
	}

	// Process hints
	dm.OnContactHintsReceived(source, hints)

	// Should have 2 valid hints in cache
	assert.Equal(t, 2, hintCache.Count())

	// Verify hints are stored
	hint2, exists2 := hintCache.GetHint(crypto.NodeID{2, 2, 2})
	assert.True(t, exists2)
	assert.Equal(t, "2.2.2.2:9000", hint2.Endpoint)

	hint3, exists3 := hintCache.GetHint(crypto.NodeID{3, 3, 3})
	assert.True(t, exists3)
	assert.Equal(t, "3.3.3.3:9000", hint3.Endpoint)

	// Invalid hint should not be stored
	_, exists4 := hintCache.GetHint(crypto.NodeID{4, 4, 4})
	assert.False(t, exists4)
}

func TestAdvertiseContactHint(t *testing.T) {
	logger := zap.NewNop()

	neighborMgr := NewNeighborManager(6, 12, logger)
	hintCache := NewContactHintCache(logger)
	selfNodeID := crypto.NodeID{99, 99, 99}

	dm := &DiscoveryManager{
		neighborMgr: neighborMgr,
		hintCache:   hintCache,
		selfNodeID:  selfNodeID,
		logger:      logger,
	}

	// Advertise our own hint
	dm.AdvertiseContactHint(
		"99.99.99.99:9000",
		controlplane.NodeRoleRelay,
		[]string{"region=us-west", "asn=54321"},
	)

	// Should be in cache
	hint, exists := hintCache.GetHint(selfNodeID)
	assert.True(t, exists)
	assert.Equal(t, "99.99.99.99:9000", hint.Endpoint)
	assert.Equal(t, controlplane.NodeRoleRelay, hint.Role)
	assert.Contains(t, hint.Tags, "region=us-west")
	assert.Contains(t, hint.Tags, "asn=54321")
}

func TestDiscoveryConstants(t *testing.T) {
	// Verify discovery parameters are reasonable
	assert.Greater(t, DiscoveryRefreshInterval.Seconds(), 0.0)
	assert.Greater(t, MaxCandidatesPerRound, 0)
}
