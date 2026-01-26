package membership

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Neighbor Table Tests
// ===========================

func TestNewNeighborTable(t *testing.T) {
	table := NewNeighborTable(8, 16)

	require.NotNil(t, table)
	assert.Equal(t, 8, table.targetDegree)
	assert.Equal(t, 16, table.maxDegree)
}

func TestNeighborTable_AddPeer(t *testing.T) {
	table := NewNeighborTable(8, 16)

	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	peer := NewPeer(nodeID, nil)
	err := table.AddPeer(peer)
	require.NoError(t, err)

	// Retrieve peer
	retrieved, err := table.GetPeer(nodeID)
	require.NoError(t, err)
	assert.Equal(t, nodeID, retrieved.NodeID)
}

func TestNeighborTable_AddPeer_Duplicate(t *testing.T) {
	table := NewNeighborTable(8, 16)

	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	peer := NewPeer(nodeID, nil)
	peer.AddEndpoint("10.0.0.1:8000")

	err := table.AddPeer(peer)
	require.NoError(t, err)

	// Add same peer again with different endpoint
	peer2 := NewPeer(nodeID, nil)
	peer2.AddEndpoint("10.0.0.2:8000")

	err = table.AddPeer(peer2)
	require.NoError(t, err) // Should succeed (updates existing)

	// Check that endpoints were merged
	retrieved, err := table.GetPeer(nodeID)
	require.NoError(t, err)
	endpoints := retrieved.GetEndpoints()
	assert.Len(t, endpoints, 2)
}

func TestNeighborTable_MaxDegree(t *testing.T) {
	table := NewNeighborTable(2, 3)

	// Add 3 peers (at max)
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		err := table.AddPeer(peer)
		require.NoError(t, err)
	}

	stats := table.GetStats()
	assert.Equal(t, 3, stats.TotalPeers)

	// Try to add 4th peer (should fail)
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])
	peer := NewPeer(nodeID, nil)
	err := table.AddPeer(peer)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "table full")
}

func TestNeighborTable_MaxDegree_EvictFailed(t *testing.T) {
	table := NewNeighborTable(2, 3)

	// Add 3 peers
	peers := make([]*Peer, 3)
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peers[i] = NewPeer(nodeID, nil)
		table.AddPeer(peers[i])
	}

	// Mark one as failed
	peers[0].UpdateState(PeerFailed)

	// Add 4th peer (should evict failed peer)
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])
	newPeer := NewPeer(nodeID, nil)
	err := table.AddPeer(newPeer)
	require.NoError(t, err)

	// Failed peer should be gone
	_, err = table.GetPeer(peers[0].NodeID)
	assert.Error(t, err)

	// New peer should be present
	_, err = table.GetPeer(nodeID)
	require.NoError(t, err)
}

func TestNeighborTable_RemovePeer(t *testing.T) {
	table := NewNeighborTable(8, 16)

	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	peer := NewPeer(nodeID, nil)
	table.AddPeer(peer)

	// Remove peer
	table.RemovePeer(nodeID)

	// Should not be found
	_, err := table.GetPeer(nodeID)
	assert.Error(t, err)
}

func TestNeighborTable_GetHealthyPeers(t *testing.T) {
	table := NewNeighborTable(8, 16)

	// Add peers in different states
	for i := 0; i < 5; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)

		if i < 3 {
			peer.UpdateState(PeerHealthy)
		} else {
			peer.UpdateState(PeerSuspect)
		}

		table.AddPeer(peer)
	}

	healthy := table.GetHealthyPeers()
	assert.Len(t, healthy, 3)

	for _, peer := range healthy {
		assert.Equal(t, PeerHealthy, peer.GetState())
	}
}

func TestNeighborTable_GetPeersByState(t *testing.T) {
	table := NewNeighborTable(8, 16)

	// Add peers in different states
	states := []PeerState{PeerHealthy, PeerSuspect, PeerFailed, PeerHealthy, PeerSuspect}
	for _, state := range states {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(state)
		table.AddPeer(peer)
	}

	healthy := table.GetPeersByState(PeerHealthy)
	assert.Len(t, healthy, 2)

	suspect := table.GetPeersByState(PeerSuspect)
	assert.Len(t, suspect, 2)

	failed := table.GetPeersByState(PeerFailed)
	assert.Len(t, failed, 1)
}

func TestNeighborTable_GetRandomPeers(t *testing.T) {
	table := NewNeighborTable(8, 16)

	// Add 10 healthy peers
	for i := 0; i < 10; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(PeerHealthy)
		table.AddPeer(peer)
	}

	// Get 3 random peers
	random := table.GetRandomPeers(3, nil)
	assert.Len(t, random, 3)

	// Check uniqueness
	seen := make(map[gossip.NodeID]bool)
	for _, peer := range random {
		assert.False(t, seen[peer.NodeID], "Duplicate peer in random selection")
		seen[peer.NodeID] = true
	}
}

func TestNeighborTable_GetRandomPeers_WithExclusion(t *testing.T) {
	table := NewNeighborTable(8, 16)

	peers := make([]*Peer, 5)
	for i := 0; i < 5; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peers[i] = NewPeer(nodeID, nil)
		peers[i].UpdateState(PeerHealthy)
		table.AddPeer(peers[i])
	}

	// Exclude first 2 peers
	exclude := map[gossip.NodeID]bool{
		peers[0].NodeID: true,
		peers[1].NodeID: true,
	}

	random := table.GetRandomPeers(5, exclude)
	assert.Len(t, random, 3) // Only 3 non-excluded peers

	// Verify excluded peers not selected
	for _, peer := range random {
		assert.False(t, exclude[peer.NodeID])
	}
}

func TestNeighborTable_Rebalance(t *testing.T) {
	table := NewNeighborTable(3, 5)

	// Add 5 peers (at max)
	peers := make([]*Peer, 5)
	for i := 0; i < 5; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peers[i] = NewPeer(nodeID, nil)
		peers[i].UpdateState(PeerHealthy)
		table.AddPeer(peers[i])
	}

	// Mark 2 as failed
	peers[0].UpdateState(PeerFailed)
	peers[1].UpdateState(PeerFailed)

	// Rebalance should evict failed peers
	evicted := table.Rebalance()
	assert.Equal(t, 2, evicted)

	stats := table.GetStats()
	assert.Equal(t, 3, stats.TotalPeers)
}

func TestNeighborTable_Rebalance_ByReputation(t *testing.T) {
	table := NewNeighborTable(2, 3)

	// Add 4 healthy peers (over max) with different reputations
	peers := make([]*Peer, 4)
	reputations := []int{10, -20, 50, 5}

	for i := 0; i < 4; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peers[i] = NewPeer(nodeID, nil)
		peers[i].UpdateState(PeerHealthy)
		peers[i].AdjustReputation(reputations[i])

		// Temporarily increase max to allow adding 4 peers
		if i == 3 {
			table.maxDegree = 4
		}
		table.AddPeer(peers[i])
	}

	// Reset max degree to 3
	table.maxDegree = 3

	// Rebalance (should evict lowest reputation peer, index 1)
	evicted := table.Rebalance()
	assert.Greater(t, evicted, 0)

	// Lowest reputation peer should be gone
	_, err := table.GetPeer(peers[1].NodeID)
	assert.Error(t, err)

	// Higher reputation peers should remain
	_, err = table.GetPeer(peers[0].NodeID)
	assert.NoError(t, err)
	_, err = table.GetPeer(peers[2].NodeID)
	assert.NoError(t, err)
	_, err = table.GetPeer(peers[3].NodeID)
	assert.NoError(t, err)
}

func TestNeighborTable_GetStats(t *testing.T) {
	table := NewNeighborTable(8, 16)

	// Add peers in various states
	states := []PeerState{PeerHealthy, PeerHealthy, PeerSuspect, PeerFailed}
	for _, state := range states {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(state)
		table.AddPeer(peer)
	}

	stats := table.GetStats()

	assert.Equal(t, 4, stats.TotalPeers)
	assert.Equal(t, 8, stats.TargetDegree)
	assert.Equal(t, 16, stats.MaxDegree)
	assert.Equal(t, 2, stats.StateCount[PeerHealthy])
	assert.Equal(t, 1, stats.StateCount[PeerSuspect])
	assert.Equal(t, 1, stats.StateCount[PeerFailed])
}

func BenchmarkNeighborTable_AddPeer(b *testing.B) {
	table := NewNeighborTable(100, 200)

	peers := make([]*Peer, b.N)
	for i := 0; i < b.N; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peers[i] = NewPeer(nodeID, nil)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		table.AddPeer(peers[i])
	}
}

func BenchmarkNeighborTable_GetRandomPeers(b *testing.B) {
	table := NewNeighborTable(100, 200)

	// Populate with 100 peers
	for i := 0; i < 100; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		peer := NewPeer(nodeID, nil)
		peer.UpdateState(PeerHealthy)
		table.AddPeer(peer)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		table.GetRandomPeers(3, nil)
	}
}
