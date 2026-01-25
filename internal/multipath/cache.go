package multipath

import (
	"sort"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

const (
	MaxPathsPerExit     = 3
	MetricsUpdatePeriod = 5 * time.Second
	MinProbeInterval    = 10 * time.Second
)

// PathMetrics contains performance metrics for a path
type PathMetrics struct {
	RTT       time.Duration
	Loss      float64 // 0.0 to 1.0
	Bandwidth float64 // bytes per second
	LastProbe time.Time
	Healthy   bool
}

// PathState combines a path with its metrics
type PathState struct {
	Path    *Path
	Metrics *PathMetrics
	Score   float64
}

// PathCache manages the best paths to each exit node
type PathCache struct {
	mu sync.RWMutex

	// paths maps exitID -> list of PathStates (sorted by score)
	paths map[crypto.NodeID][]*PathState

	maxPathsPerExit int
}

// NewPathCache creates a new path cache
func NewPathCache() *PathCache {
	return &PathCache{
		paths:           make(map[crypto.NodeID][]*PathState),
		maxPathsPerExit: MaxPathsPerExit,
	}
}

// AddPath adds a path to the cache
func (pc *PathCache) AddPath(path *Path) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	// Initialize metrics
	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond, // Default
		Loss:      0.0,
		Bandwidth: 1000000, // 1 MB/s default
		LastProbe: time.Now(),
		Healthy:   true,
	}

	state := &PathState{
		Path:    path,
		Metrics: metrics,
		Score:   pc.calculateScore(metrics),
	}

	// Add to exit's path list
	exitPaths := pc.paths[path.ExitNode]
	exitPaths = append(exitPaths, state)

	// Sort by score (descending)
	sort.Slice(exitPaths, func(i, j int) bool {
		return exitPaths[i].Score > exitPaths[j].Score
	})

	// Keep only top N paths
	if len(exitPaths) > pc.maxPathsPerExit {
		exitPaths = exitPaths[:pc.maxPathsPerExit]
	}

	pc.paths[path.ExitNode] = exitPaths
}

// UpdateMetrics updates the metrics for a path
func (pc *PathCache) UpdateMetrics(pathID PathID, metrics *PathMetrics) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	// Find the path
	for exitID, exitPaths := range pc.paths {
		for _, state := range exitPaths {
			if state.Path.ID == pathID {
				// Update metrics
				state.Metrics = metrics
				state.Score = pc.calculateScore(metrics)

				// Re-sort
				sort.Slice(exitPaths, func(i, j int) bool {
					return exitPaths[i].Score > exitPaths[j].Score
				})

				pc.paths[exitID] = exitPaths
				return
			}
		}
	}
}

// GetBestPath returns the best path to an exit
func (pc *PathCache) GetBestPath(exitID crypto.NodeID) (*PathState, bool) {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	exitPaths := pc.paths[exitID]
	if len(exitPaths) == 0 {
		return nil, false
	}

	// Return the first (highest score) healthy path
	for _, state := range exitPaths {
		if state.Metrics.Healthy {
			return state, true
		}
	}

	return nil, false
}

// GetTopPaths returns the top N paths to an exit
func (pc *PathCache) GetTopPaths(exitID crypto.NodeID, n int) []*PathState {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	exitPaths := pc.paths[exitID]
	if len(exitPaths) == 0 {
		return nil
	}

	// Filter healthy paths
	healthy := make([]*PathState, 0)
	for _, state := range exitPaths {
		if state.Metrics.Healthy {
			healthy = append(healthy, state)
		}
	}

	if len(healthy) == 0 {
		return nil
	}

	if len(healthy) <= n {
		return healthy
	}

	return healthy[:n]
}

// RemovePath removes a path from the cache
func (pc *PathCache) RemovePath(pathID PathID) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	for exitID, exitPaths := range pc.paths {
		for i, state := range exitPaths {
			if state.Path.ID == pathID {
				// Remove from slice
				pc.paths[exitID] = append(exitPaths[:i], exitPaths[i+1:]...)
				return
			}
		}
	}
}

// MarkUnhealthy marks a path as unhealthy
func (pc *PathCache) MarkUnhealthy(pathID PathID) {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	for _, exitPaths := range pc.paths {
		for _, state := range exitPaths {
			if state.Path.ID == pathID {
				state.Metrics.Healthy = false
				state.Score = 0 // Zero score for unhealthy paths
				return
			}
		}
	}
}

// GetPathMetrics returns the metrics for a path
func (pc *PathCache) GetPathMetrics(pathID PathID) (*PathMetrics, bool) {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	for _, exitPaths := range pc.paths {
		for _, state := range exitPaths {
			if state.Path.ID == pathID {
				return state.Metrics, true
			}
		}
	}

	return nil, false
}

// calculateScore computes a path score
// Score = (BW/RTT) * (1-loss) * health_factor
func (pc *PathCache) calculateScore(metrics *PathMetrics) float64 {
	if !metrics.Healthy {
		return 0
	}

	rttSeconds := metrics.RTT.Seconds()
	if rttSeconds == 0 {
		rttSeconds = 0.001 // Avoid division by zero
	}

	// BW/RTT gives throughput-delay product
	throughputScore := metrics.Bandwidth / rttSeconds

	// Penalize for loss
	lossMultiplier := 1.0 - metrics.Loss
	if lossMultiplier < 0 {
		lossMultiplier = 0
	}

	score := throughputScore * lossMultiplier

	return score
}

// NeedsProbe checks if a path needs to be probed
func (pc *PathCache) NeedsProbe(pathID PathID, probeInterval time.Duration) bool {
	metrics, exists := pc.GetPathMetrics(pathID)
	if !exists {
		return false
	}

	return time.Since(metrics.LastProbe) >= probeInterval
}

// GetAllPaths returns all cached paths
func (pc *PathCache) GetAllPaths() []*PathState {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	all := make([]*PathState, 0)
	for _, exitPaths := range pc.paths {
		all = append(all, exitPaths...)
	}

	return all
}

// Count returns the total number of cached paths
func (pc *PathCache) Count() int {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	count := 0
	for _, exitPaths := range pc.paths {
		count += len(exitPaths)
	}

	return count
}
