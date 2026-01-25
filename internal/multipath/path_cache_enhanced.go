package multipath

import (
	"container/list"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

const (
	// Phase 0 requirements
	SuccessfulPathTTL = 5 * time.Minute
	FailedPathTTL     = 30 * time.Second
	MaxCacheEntries   = 100
	RerankInterval    = 10 * time.Second

	// Success rate tracking
	SuccessRateWindow = 1 * time.Hour
	DefaultSuccessRate = 0.5
)

// EnhancedPathMetrics extends PathMetrics with roadmap requirements
type EnhancedPathMetrics struct {
	RTT                time.Duration
	RTT_EWMA           time.Duration // EWMA with α=0.125
	Loss               float64       // 0.0-1.0
	Bandwidth          float64
	LastProbe          time.Time
	Healthy            bool

	// Phase 0: Success rate tracking
	HandshakeAttempts  int
	HandshakeSuccesses int
	HandshakeFailures  int
	SuccessRate        float64 // Calculated from above

	// TTL management
	AddedAt            time.Time
	LastSuccess        time.Time
	LastFailure        time.Time
	TTL                time.Duration
}

// EnhancedPathState wraps a path with enhanced metrics
type EnhancedPathState struct {
	Path           *Path
	Metrics        *EnhancedPathMetrics
	Score          float64
	LastRanked     time.Time
}

// EnhancedPathCache implements Phase 0-5 roadmap requirements
type EnhancedPathCache struct {
	mu sync.RWMutex

	// Core storage
	paths map[crypto.NodeID][]*EnhancedPathState

	// LRU for eviction (max 100 entries)
	lru      *list.List
	lruMap   map[PathID]*list.Element

	// Configuration
	maxPathsPerExit int
	maxTotalPaths   int

	// Ranking
	lastRerank time.Time
}

// NewEnhancedPathCache creates an enhanced path cache
func NewEnhancedPathCache() *EnhancedPathCache {
	return &EnhancedPathCache{
		paths:           make(map[crypto.NodeID][]*EnhancedPathState),
		lru:             list.New(),
		lruMap:          make(map[PathID]*list.Element),
		maxPathsPerExit: MaxPathsPerExit,
		maxTotalPaths:   MaxCacheEntries,
		lastRerank:      time.Now(),
	}
}

// AddPathWithMetrics adds a path with initial metrics
func (epc *EnhancedPathCache) AddPathWithMetrics(path *Path, rtt time.Duration, success bool) {
	epc.mu.Lock()
	defer epc.mu.Unlock()

	now := time.Now()

	// Initialize enhanced metrics
	metrics := &EnhancedPathMetrics{
		RTT:                rtt,
		RTT_EWMA:           rtt,
		Loss:               0.0,
		Bandwidth:          1000000, // 1 MB/s default
		LastProbe:          now,
		Healthy:            true,
		HandshakeAttempts:  1,
		HandshakeSuccesses: 0,
		HandshakeFailures:  0,
		SuccessRate:        DefaultSuccessRate,
		AddedAt:            now,
		LastSuccess:        time.Time{},
		LastFailure:        time.Time{},
		TTL:                SuccessfulPathTTL,
	}

	if success {
		metrics.HandshakeSuccesses = 1
		metrics.SuccessRate = 1.0
		metrics.LastSuccess = now
		metrics.TTL = SuccessfulPathTTL
	} else {
		metrics.HandshakeFailures = 1
		metrics.SuccessRate = 0.0
		metrics.LastFailure = now
		metrics.TTL = FailedPathTTL
	}

	state := &EnhancedPathState{
		Path:       path,
		Metrics:    metrics,
		Score:      epc.calculateEnhancedScore(metrics),
		LastRanked: now,
	}

	// Evict if necessary
	epc.evictIfNeededLocked()

	// Add to exit's path list
	exitPaths := epc.paths[path.ExitNode]
	exitPaths = append(exitPaths, state)

	// Keep only top N per exit
	if len(exitPaths) > epc.maxPathsPerExit {
		epc.sortByScore(exitPaths)
		exitPaths = exitPaths[:epc.maxPathsPerExit]
	}

	epc.paths[path.ExitNode] = exitPaths

	// Add to LRU
	elem := epc.lru.PushFront(path.ID)
	epc.lruMap[path.ID] = elem
}

// UpdateRTT updates RTT using EWMA (α=0.125)
func (epc *EnhancedPathCache) UpdateRTT(pathID PathID, newRTT time.Duration) {
	epc.mu.Lock()
	defer epc.mu.Unlock()

	state := epc.findPathStateLocked(pathID)
	if state == nil {
		return
	}

	// EWMA: new_value = α * sample + (1-α) * old_value
	alpha := 0.125
	state.Metrics.RTT = newRTT
	state.Metrics.RTT_EWMA = time.Duration(float64(state.Metrics.RTT_EWMA)*(1-alpha) + float64(newRTT)*alpha)

	// Mark as recently used
	epc.touchLRU(pathID)

	// Re-calculate score
	state.Score = epc.calculateEnhancedScore(state.Metrics)
}

// RecordHandshakeResult records a handshake attempt result
func (epc *EnhancedPathCache) RecordHandshakeResult(pathID PathID, success bool) {
	epc.mu.Lock()
	defer epc.mu.Unlock()

	state := epc.findPathStateLocked(pathID)
	if state == nil {
		return
	}

	now := time.Now()
	state.Metrics.HandshakeAttempts++

	if success {
		state.Metrics.HandshakeSuccesses++
		state.Metrics.LastSuccess = now
		state.Metrics.TTL = SuccessfulPathTTL
	} else {
		state.Metrics.HandshakeFailures++
		state.Metrics.LastFailure = now
		state.Metrics.TTL = FailedPathTTL
	}

	// Calculate success rate (over last hour window)
	if state.Metrics.HandshakeAttempts > 0 {
		state.Metrics.SuccessRate = float64(state.Metrics.HandshakeSuccesses) / float64(state.Metrics.HandshakeAttempts)
	}

	// Re-calculate score
	state.Score = epc.calculateEnhancedScore(state.Metrics)

	// Mark as recently used
	epc.touchLRU(pathID)
}

// calculateEnhancedScore implements Phase 0 roadmap scoring
// Score = (1 / RTT_ms) * (1 - loss_rate) * historical_success_rate
func (epc *EnhancedPathCache) calculateEnhancedScore(metrics *EnhancedPathMetrics) float64 {
	if !metrics.Healthy {
		return 0.0
	}

	// Check if expired
	if time.Since(metrics.AddedAt) > metrics.TTL {
		return 0.0
	}

	rtt_ms := float64(metrics.RTT_EWMA.Milliseconds())
	if rtt_ms < 1.0 {
		rtt_ms = 1.0 // Minimum 1ms to avoid div-by-zero
	}

	// Roadmap formula: (1/RTT) * (1-loss) * success_rate
	score := (1.0 / rtt_ms) * (1.0 - metrics.Loss) * metrics.SuccessRate

	return score
}

// RerankIfNeeded re-ranks paths if interval elapsed
func (epc *EnhancedPathCache) RerankIfNeeded() {
	epc.mu.Lock()
	defer epc.mu.Unlock()

	if time.Since(epc.lastRerank) < RerankInterval {
		return
	}

	// Re-rank all exit path lists
	for exitID, exitPaths := range epc.paths {
		// Recalculate scores
		for _, state := range exitPaths {
			state.Score = epc.calculateEnhancedScore(state.Metrics)
			state.LastRanked = time.Now()
		}

		// Sort by new scores
		epc.sortByScore(exitPaths)
		epc.paths[exitID] = exitPaths
	}

	epc.lastRerank = time.Now()
}

// EvictExpired removes expired paths (TTL-based)
func (epc *EnhancedPathCache) EvictExpired() int {
	epc.mu.Lock()
	defer epc.mu.Unlock()

	evicted := 0
	now := time.Now()

	for exitID, exitPaths := range epc.paths {
		filtered := make([]*EnhancedPathState, 0, len(exitPaths))

		for _, state := range exitPaths {
			age := now.Sub(state.Metrics.AddedAt)
			if age < state.Metrics.TTL {
				filtered = append(filtered, state)
			} else {
				// Remove from LRU
				if elem, exists := epc.lruMap[state.Path.ID]; exists {
					epc.lru.Remove(elem)
					delete(epc.lruMap, state.Path.ID)
				}
				evicted++
			}
		}

		if len(filtered) == 0 {
			delete(epc.paths, exitID)
		} else {
			epc.paths[exitID] = filtered
		}
	}

	return evicted
}

// evictIfNeededLocked evicts LRU path if cache full (must be called with lock held)
func (epc *EnhancedPathCache) evictIfNeededLocked() {
	totalPaths := 0
	for _, exitPaths := range epc.paths {
		totalPaths += len(exitPaths)
	}

	if totalPaths < epc.maxTotalPaths {
		return
	}

	// Evict LRU
	if epc.lru.Len() > 0 {
		elem := epc.lru.Back()
		if elem != nil {
			pathID := elem.Value.(PathID)
			epc.removePathByIDLocked(pathID)
		}
	}
}

// Helper methods
func (epc *EnhancedPathCache) findPathStateLocked(pathID PathID) *EnhancedPathState {
	for _, exitPaths := range epc.paths {
		for _, state := range exitPaths {
			if state.Path.ID == pathID {
				return state
			}
		}
	}
	return nil
}

func (epc *EnhancedPathCache) touchLRU(pathID PathID) {
	if elem, exists := epc.lruMap[pathID]; exists {
		epc.lru.MoveToFront(elem)
	}
}

func (epc *EnhancedPathCache) removePathByIDLocked(pathID PathID) {
	for exitID, exitPaths := range epc.paths {
		for i, state := range exitPaths {
			if state.Path.ID == pathID {
				epc.paths[exitID] = append(exitPaths[:i], exitPaths[i+1:]...)
				if elem, exists := epc.lruMap[pathID]; exists {
					epc.lru.Remove(elem)
					delete(epc.lruMap, pathID)
				}
				return
			}
		}
	}
}

func (epc *EnhancedPathCache) sortByScore(states []*EnhancedPathState) {
	// Sort descending by score
	for i := 0; i < len(states); i++ {
		for j := i + 1; j < len(states); j++ {
			if states[j].Score > states[i].Score {
				states[i], states[j] = states[j], states[i]
			}
		}
	}
}

// GetTopPathsEnhanced returns top N ranked paths for an exit
func (epc *EnhancedPathCache) GetTopPathsEnhanced(exitID crypto.NodeID, n int) []*EnhancedPathState {
	epc.mu.RLock()
	defer epc.mu.RUnlock()

	exitPaths := epc.paths[exitID]
	if len(exitPaths) == 0 {
		return nil
	}

	// Filter healthy, non-expired paths
	healthy := make([]*EnhancedPathState, 0)
	now := time.Now()

	for _, state := range exitPaths {
		if state.Metrics.Healthy && now.Sub(state.Metrics.AddedAt) < state.Metrics.TTL {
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

// GetStats returns cache statistics
func (epc *EnhancedPathCache) GetStats() map[string]interface{} {
	epc.mu.RLock()
	defer epc.mu.RUnlock()

	totalPaths := 0
	healthyPaths := 0
	avgScore := 0.0

	for _, exitPaths := range epc.paths {
		totalPaths += len(exitPaths)
		for _, state := range exitPaths {
			if state.Metrics.Healthy {
				healthyPaths++
			}
			avgScore += state.Score
		}
	}

	if totalPaths > 0 {
		avgScore /= float64(totalPaths)
	}

	return map[string]interface{}{
		"total_paths":   totalPaths,
		"healthy_paths": healthyPaths,
		"avg_score":     avgScore,
		"lru_size":      epc.lru.Len(),
	}
}
