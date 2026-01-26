package membership

import (
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Configuration constants
const (
	// Target number of healthy neighbors
	DefaultTargetDegree = 8

	// Maximum neighbors before eviction
	DefaultMaxDegree = 16

	// How often to rebalance neighbor table
	DefaultRebalanceInterval = 60 * time.Second
)

// NeighborTable maintains the set of known peers with bounded degree
type NeighborTable struct {
	// Configuration
	targetDegree int
	maxDegree    int

	// Peers
	peers map[gossip.NodeID]*Peer // All known peers
	rng   *rand.Rand

	mu sync.RWMutex
}

// NewNeighborTable creates a new neighbor table
func NewNeighborTable(targetDegree, maxDegree int) *NeighborTable {
	if targetDegree <= 0 {
		targetDegree = DefaultTargetDegree
	}
	if maxDegree <= 0 {
		maxDegree = DefaultMaxDegree
	}
	if maxDegree < targetDegree {
		maxDegree = targetDegree * 2
	}

	return &NeighborTable{
		targetDegree: targetDegree,
		maxDegree:    maxDegree,
		peers:        make(map[gossip.NodeID]*Peer),
		rng:          rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// AddPeer adds a new peer to the table
func (nt *NeighborTable) AddPeer(peer *Peer) error {
	nt.mu.Lock()
	defer nt.mu.Unlock()

	// Check if peer already exists
	if existing, exists := nt.peers[peer.NodeID]; exists {
		// Update endpoints if new ones provided
		for _, ep := range peer.Endpoints {
			existing.AddEndpoint(ep)
		}
		return nil
	}

	// Check if we're at max capacity
	if len(nt.peers) >= nt.maxDegree {
		// Try to evict a failed peer first
		evicted := false
		for id, p := range nt.peers {
			if p.GetState() == PeerFailed {
				delete(nt.peers, id)
				evicted = true
				break
			}
		}

		if !evicted {
			return fmt.Errorf("neighbor table full (max %d)", nt.maxDegree)
		}
	}

	nt.peers[peer.NodeID] = peer
	return nil
}

// GetPeer retrieves a peer by NodeID
func (nt *NeighborTable) GetPeer(nodeID gossip.NodeID) (*Peer, error) {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	peer, exists := nt.peers[nodeID]
	if !exists {
		return nil, fmt.Errorf("peer not found: %x", nodeID[:8])
	}

	return peer, nil
}

// RemovePeer removes a peer from the table
func (nt *NeighborTable) RemovePeer(nodeID gossip.NodeID) {
	nt.mu.Lock()
	defer nt.mu.Unlock()

	delete(nt.peers, nodeID)
}

// GetAllPeers returns a copy of all peers
func (nt *NeighborTable) GetAllPeers() []*Peer {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	peers := make([]*Peer, 0, len(nt.peers))
	for _, peer := range nt.peers {
		peers = append(peers, peer)
	}

	return peers
}

// GetHealthyPeers returns peers in Healthy state
func (nt *NeighborTable) GetHealthyPeers() []*Peer {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	healthy := make([]*Peer, 0)
	for _, peer := range nt.peers {
		if peer.GetState() == PeerHealthy {
			healthy = append(healthy, peer)
		}
	}

	return healthy
}

// GetPeersByState returns peers in a specific state
func (nt *NeighborTable) GetPeersByState(state PeerState) []*Peer {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	peers := make([]*Peer, 0)
	for _, peer := range nt.peers {
		if peer.GetState() == state {
			peers = append(peers, peer)
		}
	}

	return peers
}

// GetRandomPeers returns n random peers (useful for gossip fanout)
func (nt *NeighborTable) GetRandomPeers(n int, exclude map[gossip.NodeID]bool) []*Peer {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	// Collect eligible peers
	eligible := make([]*Peer, 0)
	for id, peer := range nt.peers {
		if exclude != nil && exclude[id] {
			continue
		}
		if peer.GetState() == PeerHealthy || peer.GetState() == PeerAuthenticated {
			eligible = append(eligible, peer)
		}
	}

	// If we have fewer eligible peers than requested, return all
	if len(eligible) <= n {
		return eligible
	}

	// Fisher-Yates shuffle and take first n
	for i := len(eligible) - 1; i > 0; i-- {
		j := nt.rng.Intn(i + 1)
		eligible[i], eligible[j] = eligible[j], eligible[i]
	}

	return eligible[:n]
}

// Rebalance maintains target degree by evicting low-quality peers
func (nt *NeighborTable) Rebalance() (evicted int) {
	nt.mu.Lock()
	defer nt.mu.Unlock()

	// Always evict failed peers (cleanup)
	for id, peer := range nt.peers {
		if peer.GetState() == PeerFailed {
			delete(nt.peers, id)
			evicted++
		}
	}

	// If we're above max, evict suspect peers next
	if len(nt.peers) > nt.maxDegree {
		for id, peer := range nt.peers {
			if peer.GetState() == PeerSuspect {
				delete(nt.peers, id)
				evicted++
				if len(nt.peers) <= nt.maxDegree {
					return evicted
				}
			}
		}
	}

	// If still over capacity, evict lowest reputation peers
	if len(nt.peers) > nt.maxDegree {
		peers := make([]*Peer, 0, len(nt.peers))
		for _, p := range nt.peers {
			peers = append(peers, p)
		}

		// Sort by reputation (lowest first)
		for i := 0; i < len(peers)-1; i++ {
			for j := i + 1; j < len(peers); j++ {
				if peers[i].GetReputation() > peers[j].GetReputation() {
					peers[i], peers[j] = peers[j], peers[i]
				}
			}
		}

		// Evict lowest reputation peers
		toEvict := len(nt.peers) - nt.maxDegree
		for i := 0; i < toEvict && i < len(peers); i++ {
			delete(nt.peers, peers[i].NodeID)
			evicted++
		}
	}

	return evicted
}

// GetStats returns table statistics
func (nt *NeighborTable) GetStats() TableStats {
	nt.mu.RLock()
	defer nt.mu.RUnlock()

	stats := TableStats{
		TotalPeers:    len(nt.peers),
		TargetDegree:  nt.targetDegree,
		MaxDegree:     nt.maxDegree,
		StateCount:    make(map[PeerState]int),
	}

	for _, peer := range nt.peers {
		state := peer.GetState()
		stats.StateCount[state]++
	}

	return stats
}

// TableStats holds neighbor table statistics
type TableStats struct {
	TotalPeers   int
	TargetDegree int
	MaxDegree    int
	StateCount   map[PeerState]int
}

// String returns human-readable representation of stats
func (s TableStats) String() string {
	return fmt.Sprintf("TableStats{Total: %d, Target: %d, Max: %d, States: %v}",
		s.TotalPeers, s.TargetDegree, s.MaxDegree, s.StateCount)
}
