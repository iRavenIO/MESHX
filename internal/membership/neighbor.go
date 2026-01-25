package membership

import (
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"go.uber.org/zap"
)

// NeighborState represents the state of a neighbor
type NeighborState int

const (
	NeighborStateConnecting NeighborState = iota
	NeighborStateActive
	NeighborStateSuspect
	NeighborStateFailed
)

func (ns NeighborState) String() string {
	switch ns {
	case NeighborStateConnecting:
		return "connecting"
	case NeighborStateActive:
		return "active"
	case NeighborStateSuspect:
		return "suspect"
	case NeighborStateFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// Neighbor represents a neighbor node
type Neighbor struct {
	mu sync.RWMutex

	NodeID      crypto.NodeID
	Session     *transport.Session
	Role        string
	State       NeighborState
	Reputation  float64
	LastPing    time.Time
	LastPong    time.Time
	FailCount   int
	ConnectedAt time.Time
}

// NewNeighbor creates a new neighbor
func NewNeighbor(nodeID crypto.NodeID, session *transport.Session, role string) *Neighbor {
	return &Neighbor{
		NodeID:      nodeID,
		Session:     session,
		Role:        role,
		State:       NeighborStateActive,
		Reputation:  1.0,
		LastPing:    time.Now(),
		LastPong:    time.Now(),
		FailCount:   0,
		ConnectedAt: time.Now(),
	}
}

// GetState returns the neighbor's state
func (n *Neighbor) GetState() NeighborState {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.State
}

// SetState sets the neighbor's state
func (n *Neighbor) SetState(state NeighborState) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.State = state
}

// UpdatePing updates the last ping time
func (n *Neighbor) UpdatePing() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.LastPing = time.Now()
}

// UpdatePong updates the last pong time
func (n *Neighbor) UpdatePong() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.LastPong = time.Now()
}

// IncrementFailCount increments the failure count
func (n *Neighbor) IncrementFailCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.FailCount++
	return n.FailCount
}

// ResetFailCount resets the failure count
func (n *Neighbor) ResetFailCount() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.FailCount = 0
}

// UpdateReputation updates the neighbor's reputation
func (n *Neighbor) UpdateReputation(delta float64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Reputation += delta
	if n.Reputation < 0 {
		n.Reputation = 0
	}
	if n.Reputation > 1 {
		n.Reputation = 1
	}
}

// GetReputation returns the neighbor's reputation
func (n *Neighbor) GetReputation() float64 {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.Reputation
}

// IsHealthy returns whether the neighbor is healthy
func (n *Neighbor) IsHealthy() bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.State == NeighborStateActive && n.Reputation > 0.5
}

// NeighborManager manages neighbors
type NeighborManager struct {
	mu sync.RWMutex

	neighbors    map[crypto.NodeID]*Neighbor
	targetDegree int
	maxDegree    int
	logger       *zap.Logger
}

// NewNeighborManager creates a new neighbor manager
func NewNeighborManager(targetDegree, maxDegree int, logger *zap.Logger) *NeighborManager {
	return &NeighborManager{
		neighbors:    make(map[crypto.NodeID]*Neighbor),
		targetDegree: targetDegree,
		maxDegree:    maxDegree,
		logger:       logger,
	}
}

// AddNeighbor adds a new neighbor
func (nm *NeighborManager) AddNeighbor(neighbor *Neighbor) error {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	if len(nm.neighbors) >= nm.maxDegree {
		// Evict lowest reputation neighbor
		nm.evictLowestReputationLocked()
	}

	nm.neighbors[neighbor.NodeID] = neighbor

	nm.logger.Info("neighbor added",
		zap.String("node_id", neighbor.NodeID.String()),
		zap.String("role", neighbor.Role),
		zap.Int("total_neighbors", len(nm.neighbors)),
	)

	return nil
}

// RemoveNeighbor removes a neighbor
func (nm *NeighborManager) RemoveNeighbor(nodeID crypto.NodeID) {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	if neighbor, exists := nm.neighbors[nodeID]; exists {
		neighbor.Session.Close()
		delete(nm.neighbors, nodeID)

		nm.logger.Info("neighbor removed",
			zap.String("node_id", nodeID.String()),
			zap.Int("total_neighbors", len(nm.neighbors)),
		)
	}
}

// GetNeighbor retrieves a neighbor by NodeID
func (nm *NeighborManager) GetNeighbor(nodeID crypto.NodeID) (*Neighbor, bool) {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	neighbor, exists := nm.neighbors[nodeID]
	return neighbor, exists
}

// GetAllNeighbors returns all neighbors
func (nm *NeighborManager) GetAllNeighbors() []*Neighbor {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	neighbors := make([]*Neighbor, 0, len(nm.neighbors))
	for _, neighbor := range nm.neighbors {
		neighbors = append(neighbors, neighbor)
	}

	return neighbors
}

// GetHealthyNeighbors returns all healthy neighbors
func (nm *NeighborManager) GetHealthyNeighbors() []*Neighbor {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	neighbors := make([]*Neighbor, 0)
	for _, neighbor := range nm.neighbors {
		if neighbor.IsHealthy() {
			neighbors = append(neighbors, neighbor)
		}
	}

	return neighbors
}

// Count returns the number of neighbors
func (nm *NeighborManager) Count() int {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	return len(nm.neighbors)
}

// NeedMoreNeighbors returns whether we need more neighbors
func (nm *NeighborManager) NeedMoreNeighbors() bool {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	return len(nm.neighbors) < nm.targetDegree
}

// AtMaxCapacity returns whether we're at max capacity
func (nm *NeighborManager) AtMaxCapacity() bool {
	nm.mu.RLock()
	defer nm.mu.RUnlock()

	return len(nm.neighbors) >= nm.maxDegree
}

// MaintainDegree performs degree maintenance
func (nm *NeighborManager) MaintainDegree() {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	// Remove failed neighbors
	for nodeID, neighbor := range nm.neighbors {
		if neighbor.GetState() == NeighborStateFailed {
			neighbor.Session.Close()
			delete(nm.neighbors, nodeID)
			nm.logger.Info("removed failed neighbor",
				zap.String("node_id", nodeID.String()),
			)
		}
	}

	// Evict excess neighbors if over max degree
	for len(nm.neighbors) > nm.maxDegree {
		nm.evictLowestReputationLocked()
	}
}

// evictLowestReputationLocked evicts the neighbor with lowest reputation
// Must be called with lock held
func (nm *NeighborManager) evictLowestReputationLocked() {
	if len(nm.neighbors) == 0 {
		return
	}

	var lowestNodeID crypto.NodeID
	lowestReputation := 2.0 // Higher than max possible

	for nodeID, neighbor := range nm.neighbors {
		rep := neighbor.GetReputation()
		if rep < lowestReputation {
			lowestReputation = rep
			lowestNodeID = nodeID
		}
	}

	if neighbor, exists := nm.neighbors[lowestNodeID]; exists {
		neighbor.Session.Close()
		delete(nm.neighbors, lowestNodeID)

		nm.logger.Info("evicted neighbor",
			zap.String("node_id", lowestNodeID.String()),
			zap.Float64("reputation", lowestReputation),
		)
	}
}

// CloseAll closes all neighbor sessions
func (nm *NeighborManager) CloseAll() {
	nm.mu.Lock()
	defer nm.mu.Unlock()

	for nodeID, neighbor := range nm.neighbors {
		neighbor.Session.Close()
		delete(nm.neighbors, nodeID)
	}
}
