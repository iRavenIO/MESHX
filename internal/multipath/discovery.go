package multipath

import (
	"crypto/rand"
	"errors"
	"math/big"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/membership"
	"go.uber.org/zap"
)

const (
	DefaultWalkDepth  = 4  // Depth of random walks
	DefaultWalkFanout = 8  // Number of walks per discovery
	ProbeInterval     = 30 * time.Second
)

var (
	ErrNoPathsFound = errors.New("no paths found to exit")
	ErrInvalidDepth = errors.New("invalid walk depth")
)

// PathID uniquely identifies a path
type PathID [16]byte

// String returns hex representation of PathID
func (p PathID) String() string {
	return string(p[:])
}

// Path represents a route through the network
type Path struct {
	ID       PathID
	Hops     []crypto.NodeID
	ExitNode crypto.NodeID
	Created  time.Time
	LastUsed time.Time
}

// ExitInfo contains information about an exit node
type ExitInfo struct {
	NodeID      crypto.NodeID
	Capacity    uint64
	LastSeen    time.Time
	Reachable   bool
}

// PathDiscovery handles path discovery via random walks
type PathDiscovery struct {
	mu sync.RWMutex

	neighborManager *membership.NeighborManager
	knownExits      map[crypto.NodeID]*ExitInfo
	discoveredPaths map[PathID]*Path
	logger          *zap.Logger

	// Config
	walkDepth  int
	walkFanout int
}

// NewPathDiscovery creates a new path discovery instance
func NewPathDiscovery(neighborManager *membership.NeighborManager, logger *zap.Logger) *PathDiscovery {
	return &PathDiscovery{
		neighborManager: neighborManager,
		knownExits:      make(map[crypto.NodeID]*ExitInfo),
		discoveredPaths: make(map[PathID]*Path),
		logger:          logger,
		walkDepth:       DefaultWalkDepth,
		walkFanout:      DefaultWalkFanout,
	}
}

// AddExitNode adds a known exit node
func (pd *PathDiscovery) AddExitNode(nodeID crypto.NodeID, capacity uint64) {
	pd.mu.Lock()
	defer pd.mu.Unlock()

	pd.knownExits[nodeID] = &ExitInfo{
		NodeID:    nodeID,
		Capacity:  capacity,
		LastSeen:  time.Now(),
		Reachable: true,
	}
}

// DiscoverPaths discovers k paths to the given exit node
func (pd *PathDiscovery) DiscoverPaths(exitID crypto.NodeID, k int) ([]*Path, error) {
	if k <= 0 {
		return nil, errors.New("k must be positive")
	}

	pd.mu.Lock()
	exitInfo, exists := pd.knownExits[exitID]
	if !exists || !exitInfo.Reachable {
		pd.mu.Unlock()
		return nil, ErrNoPathsFound
	}
	pd.mu.Unlock()

	// Perform multiple random walks
	paths := make([]*Path, 0, k)
	for i := 0; i < pd.walkFanout && len(paths) < k; i++ {
		path, err := pd.randomWalk(exitID)
		if err != nil {
			pd.logger.Debug("random walk failed",
				zap.Int("walk", i),
				zap.Error(err),
			)
			continue
		}

		// Check if path is unique
		if !pd.isPathDuplicate(path, paths) {
			paths = append(paths, path)
			pd.storePath(path)
		}
	}

	if len(paths) == 0 {
		return nil, ErrNoPathsFound
	}

	return paths, nil
}

// randomWalk performs a random walk to discover a path
func (pd *PathDiscovery) randomWalk(exitID crypto.NodeID) (*Path, error) {
	hops := make([]crypto.NodeID, 0, pd.walkDepth)
	visited := make(map[crypto.NodeID]bool)

	// Start from a random neighbor
	neighbors := pd.neighborManager.GetHealthyNeighbors()
	if len(neighbors) == 0 {
		return nil, errors.New("no healthy neighbors")
	}

	current := pd.selectRandomNeighbor(neighbors)
	hops = append(hops, current.NodeID)
	visited[current.NodeID] = true

	// Walk for depth-1 more hops
	for len(hops) < pd.walkDepth {
		// Simulate getting neighbors of current node
		// In production, would query current node for its neighbors
		next := pd.selectRandomNextHop(visited)
		if next == nil {
			break
		}

		hops = append(hops, *next)
		visited[*next] = true
	}

	// Create path
	pathID := generatePathID()
	path := &Path{
		ID:       pathID,
		Hops:     hops,
		ExitNode: exitID,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	return path, nil
}

// selectRandomNeighbor selects a random neighbor
func (pd *PathDiscovery) selectRandomNeighbor(neighbors []*membership.Neighbor) *membership.Neighbor {
	if len(neighbors) == 0 {
		return nil
	}

	idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(neighbors))))
	return neighbors[idx.Int64()]
}

// selectRandomNextHop selects a random next hop (simulation)
func (pd *PathDiscovery) selectRandomNextHop(visited map[crypto.NodeID]bool) *crypto.NodeID {
	// In production, would query actual neighbors
	// For now, simulate by selecting from known neighbors
	neighbors := pd.neighborManager.GetHealthyNeighbors()
	candidates := make([]*membership.Neighbor, 0)

	for _, n := range neighbors {
		if !visited[n.NodeID] {
			candidates = append(candidates, n)
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	selected := pd.selectRandomNeighbor(candidates)
	if selected == nil {
		return nil
	}

	return &selected.NodeID
}

// isPathDuplicate checks if a path is a duplicate
func (pd *PathDiscovery) isPathDuplicate(path *Path, existing []*Path) bool {
	for _, p := range existing {
		if pd.pathsEqual(path, p) {
			return true
		}
	}
	return false
}

// pathsEqual checks if two paths have the same hops
func (pd *PathDiscovery) pathsEqual(p1, p2 *Path) bool {
	if len(p1.Hops) != len(p2.Hops) {
		return false
	}

	for i := range p1.Hops {
		if p1.Hops[i] != p2.Hops[i] {
			return false
		}
	}

	return true
}

// storePath stores a discovered path
func (pd *PathDiscovery) storePath(path *Path) {
	pd.mu.Lock()
	defer pd.mu.Unlock()
	pd.discoveredPaths[path.ID] = path
}

// GetPath retrieves a path by ID
func (pd *PathDiscovery) GetPath(pathID PathID) (*Path, bool) {
	pd.mu.RLock()
	defer pd.mu.RUnlock()

	path, exists := pd.discoveredPaths[pathID]
	return path, exists
}

// GetPathsToExit returns all known paths to an exit
func (pd *PathDiscovery) GetPathsToExit(exitID crypto.NodeID) []*Path {
	pd.mu.RLock()
	defer pd.mu.RUnlock()

	paths := make([]*Path, 0)
	for _, path := range pd.discoveredPaths {
		if path.ExitNode == exitID {
			paths = append(paths, path)
		}
	}

	return paths
}

// UpdatePathUsage updates the last used timestamp
func (pd *PathDiscovery) UpdatePathUsage(pathID PathID) {
	pd.mu.Lock()
	defer pd.mu.Unlock()

	if path, exists := pd.discoveredPaths[pathID]; exists {
		path.LastUsed = time.Now()
	}
}

// RemovePath removes a path
func (pd *PathDiscovery) RemovePath(pathID PathID) {
	pd.mu.Lock()
	defer pd.mu.Unlock()
	delete(pd.discoveredPaths, pathID)
}

// CleanupStalePaths removes paths not used recently
func (pd *PathDiscovery) CleanupStalePaths(maxAge time.Duration) int {
	pd.mu.Lock()
	defer pd.mu.Unlock()

	now := time.Now()
	removed := 0

	for pathID, path := range pd.discoveredPaths {
		if now.Sub(path.LastUsed) > maxAge {
			delete(pd.discoveredPaths, pathID)
			removed++
		}
	}

	return removed
}

// generatePathID generates a unique path ID
func generatePathID() PathID {
	var id PathID
	rand.Read(id[:])
	return id
}
