package multipath

import (
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

var (
	ErrNoHealthyPaths = errors.New("no healthy paths available")
)

// SchedulerPathState extends PathState with scheduling info
type SchedulerPathState struct {
	PathID           PathID
	Metrics          *PathMetrics
	Score            float64
	LastSelected     time.Time
	ChunksInFlight   int
	LastArrivalTime  time.Time
	EstimatedRTT     time.Duration
}

// MultipathScheduler selects paths for chunk transmission
type MultipathScheduler struct {
	mu sync.RWMutex

	pathCache *PathCache
	paths     map[PathID]*SchedulerPathState
	logger    *zap.Logger

	// Config
	reorderingThreshold time.Duration
}

// NewMultipathScheduler creates a new scheduler
func NewMultipathScheduler(pathCache *PathCache, logger *zap.Logger) *MultipathScheduler {
	return &MultipathScheduler{
		pathCache:           pathCache,
		paths:               make(map[PathID]*SchedulerPathState),
		logger:              logger,
		reorderingThreshold: 50 * time.Millisecond,
	}
}

// RegisterPath registers a path with the scheduler
func (ms *MultipathScheduler) RegisterPath(pathID PathID, metrics *PathMetrics) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	ms.paths[pathID] = &SchedulerPathState{
		PathID:          pathID,
		Metrics:         metrics,
		Score:           ms.calculatePathScore(metrics),
		LastSelected:    time.Time{},
		ChunksInFlight:  0,
		LastArrivalTime: time.Now(),
		EstimatedRTT:    metrics.RTT,
	}
}

// SelectPath selects the best path for the next chunk
func (ms *MultipathScheduler) SelectPath(exitID crypto.NodeID, chunkSeq uint64) (PathID, error) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	// Get healthy paths from cache
	topPaths := ms.pathCache.GetTopPaths(exitID, 3)
	if len(topPaths) == 0 {
		return PathID{}, ErrNoHealthyPaths
	}

	// Ensure all paths are registered
	for _, pathState := range topPaths {
		if _, exists := ms.paths[pathState.Path.ID]; !exists {
			ms.paths[pathState.Path.ID] = &SchedulerPathState{
				PathID:          pathState.Path.ID,
				Metrics:         pathState.Metrics,
				Score:           pathState.Score,
				LastSelected:    time.Time{},
				ChunksInFlight:  0,
				LastArrivalTime: time.Now(),
				EstimatedRTT:    pathState.Metrics.RTT,
			}
		}
	}

	// Select best path considering:
	// 1. Score (BW/RTT * (1-loss))
	// 2. Inflight chunks
	// 3. Predicted arrival time (to minimize reordering)

	var bestPath *SchedulerPathState
	bestAdjustedScore := 0.0

	now := time.Now()

	for _, pathState := range topPaths {
		schedState := ms.paths[pathState.Path.ID]

		// Base score from metrics
		baseScore := schedState.Score

		// Penalize for inflight chunks (simple congestion avoidance)
		inflightPenalty := float64(schedState.ChunksInFlight) * 0.1
		adjustedScore := baseScore - inflightPenalty

		// Predict arrival time
		estimatedArrival := now.Add(schedState.EstimatedRTT)

		// Penalize if arrival would be out of order
		if !schedState.LastArrivalTime.IsZero() {
			timeSinceLastArrival := estimatedArrival.Sub(schedState.LastArrivalTime)
			if timeSinceLastArrival < -ms.reorderingThreshold {
				// Would arrive too early (reordering)
				adjustedScore *= 0.5
			}
		}

		if adjustedScore > bestAdjustedScore {
			bestAdjustedScore = adjustedScore
			bestPath = schedState
		}
	}

	if bestPath == nil {
		return PathID{}, ErrNoHealthyPaths
	}

	// Update state
	bestPath.LastSelected = now
	bestPath.ChunksInFlight++
	bestPath.LastArrivalTime = now.Add(bestPath.EstimatedRTT)

	ms.logger.Debug("selected path",
		zap.Uint64("chunk_seq", chunkSeq),
		zap.Duration("rtt", bestPath.EstimatedRTT),
		zap.Int("inflight", bestPath.ChunksInFlight),
		zap.Float64("score", bestAdjustedScore),
	)

	return bestPath.PathID, nil
}

// OnChunkAck updates scheduler state when a chunk is acknowledged
func (ms *MultipathScheduler) OnChunkAck(pathID PathID, rtt time.Duration) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	state, exists := ms.paths[pathID]
	if !exists {
		return
	}

	// Update RTT estimate
	if state.EstimatedRTT == 0 {
		state.EstimatedRTT = rtt
	} else {
		// EWMA: new = 0.875 * old + 0.125 * sample
		alpha := 0.125
		state.EstimatedRTT = time.Duration(
			float64(state.EstimatedRTT)*(1-alpha) + float64(rtt)*alpha,
		)
	}

	// Decrement inflight
	if state.ChunksInFlight > 0 {
		state.ChunksInFlight--
	}

	ms.logger.Debug("chunk acked",
		zap.Duration("rtt", rtt),
		zap.Duration("estimated_rtt", state.EstimatedRTT),
		zap.Int("inflight", state.ChunksInFlight),
	)
}

// OnChunkLoss updates scheduler state when a chunk is lost
func (ms *MultipathScheduler) OnChunkLoss(pathID PathID) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	state, exists := ms.paths[pathID]
	if !exists {
		return
	}

	// Decrement inflight
	if state.ChunksInFlight > 0 {
		state.ChunksInFlight--
	}

	// Reduce score temporarily
	state.Score *= 0.9

	ms.logger.Debug("chunk lost",
		zap.Int("inflight", state.ChunksInFlight),
		zap.Float64("new_score", state.Score),
	)
}

// UpdatePathMetrics updates the metrics for a path
func (ms *MultipathScheduler) UpdatePathMetrics(pathID PathID, metrics *PathMetrics) {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	state, exists := ms.paths[pathID]
	if !exists {
		return
	}

	state.Metrics = metrics
	state.Score = ms.calculatePathScore(metrics)
	state.EstimatedRTT = metrics.RTT
}

// RemovePath removes a path from the scheduler
func (ms *MultipathScheduler) RemovePath(pathID PathID) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	delete(ms.paths, pathID)
}

// GetPathState returns the scheduler state for a path
func (ms *MultipathScheduler) GetPathState(pathID PathID) (*SchedulerPathState, bool) {
	ms.mu.RLock()
	defer ms.mu.RUnlock()

	state, exists := ms.paths[pathID]
	return state, exists
}

// calculatePathScore computes a path score
func (ms *MultipathScheduler) calculatePathScore(metrics *PathMetrics) float64 {
	if !metrics.Healthy {
		return 0
	}

	rttSeconds := metrics.RTT.Seconds()
	if rttSeconds == 0 {
		rttSeconds = 0.001
	}

	throughputScore := metrics.Bandwidth / rttSeconds
	lossMultiplier := 1.0 - metrics.Loss
	if lossMultiplier < 0 {
		lossMultiplier = 0
	}

	return throughputScore * lossMultiplier
}

// GetStats returns scheduler statistics
func (ms *MultipathScheduler) GetStats() map[PathID]*SchedulerPathState {
	ms.mu.RLock()
	defer ms.mu.RUnlock()

	stats := make(map[PathID]*SchedulerPathState)
	for pathID, state := range ms.paths {
		stats[pathID] = &SchedulerPathState{
			PathID:          state.PathID,
			Metrics:         state.Metrics,
			Score:           state.Score,
			LastSelected:    state.LastSelected,
			ChunksInFlight:  state.ChunksInFlight,
			LastArrivalTime: state.LastArrivalTime,
			EstimatedRTT:    state.EstimatedRTT,
		}
	}

	return stats
}
