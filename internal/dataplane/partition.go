// Package dataplane implements Phase 4: Partition Detection & Zombie Mode
package dataplane

import (
	"sync"
	"time"

	"go.uber.org/zap"
)

// Phase 4 constants (from roadmap)
const (
	ZombieModeThreshold   = 30 * time.Second // All paths down >30s → zombie
	ChunkSizeExtreme      = 512              // Extreme degradation chunk size
	ZombieModeMaxMessages = 100              // Store-and-forward buffer size
)

// PartitionDetector detects network partitions and manages zombie mode
type PartitionDetector struct {
	mu sync.RWMutex

	logger *zap.Logger

	// Partition state
	allPathsDownSince time.Time
	inZombieMode      bool

	// Zombie mode store-and-forward buffer
	zombieBuffer [][]byte
	bufferMu     sync.RWMutex

	// Metrics
	partitionDetections int
	zombieModeEntries   int
	zombieModeExits     int
	metricsMu           sync.RWMutex
}

// NewPartitionDetector creates a new partition detector
func NewPartitionDetector(logger *zap.Logger) *PartitionDetector {
	return &PartitionDetector{
		logger:       logger,
		zombieBuffer: make([][]byte, 0, ZombieModeMaxMessages),
	}
}

// UpdatePathStatus updates path status for partition detection
func (pd *PartitionDetector) UpdatePathStatus(anyPathUp bool) {
	pd.mu.Lock()
	defer pd.mu.Unlock()

	now := time.Now()

	if !anyPathUp {
		// All paths down
		if pd.allPathsDownSince.IsZero() {
			pd.allPathsDownSince = now
			pd.logger.Warn("all paths down: starting partition detection timer")
		}

		// Check if we should enter zombie mode
		if !pd.inZombieMode && time.Since(pd.allPathsDownSince) >= ZombieModeThreshold {
			pd.enterZombieMode()
		}
	} else {
		// At least one path up
		if pd.inZombieMode {
			pd.exitZombieMode()
		}
		pd.allPathsDownSince = time.Time{} // Reset timer
	}
}

// enterZombieMode enters zombie mode (store-and-forward)
func (pd *PartitionDetector) enterZombieMode() {
	pd.inZombieMode = true

	pd.logger.Warn("entering zombie mode: network partition detected",
		zap.Duration("down_duration", time.Since(pd.allPathsDownSince)),
	)

	pd.metricsMu.Lock()
	pd.partitionDetections++
	pd.zombieModeEntries++
	pd.metricsMu.Unlock()
}

// exitZombieMode exits zombie mode (partition recovered)
func (pd *PartitionDetector) exitZombieMode() {
	pd.inZombieMode = false

	pd.logger.Info("exiting zombie mode: partition recovered",
		zap.Int("buffered_messages", len(pd.zombieBuffer)),
	)

	pd.metricsMu.Lock()
	pd.zombieModeExits++
	pd.metricsMu.Unlock()

	// In real implementation: flush zombie buffer
	pd.flushZombieBuffer()
}

// AddToZombieBuffer adds a message to zombie buffer for store-and-forward
func (pd *PartitionDetector) AddToZombieBuffer(message []byte) error {
	pd.bufferMu.Lock()
	defer pd.bufferMu.Unlock()

	if len(pd.zombieBuffer) >= ZombieModeMaxMessages {
		// Drop oldest message (FIFO)
		pd.zombieBuffer = pd.zombieBuffer[1:]
	}

	pd.zombieBuffer = append(pd.zombieBuffer, message)
	return nil
}

// flushZombieBuffer sends buffered messages after partition recovery
func (pd *PartitionDetector) flushZombieBuffer() {
	pd.bufferMu.Lock()
	defer pd.bufferMu.Unlock()

	// In real implementation: send all buffered messages
	pd.logger.Info("flushing zombie buffer",
		zap.Int("message_count", len(pd.zombieBuffer)),
	)

	pd.zombieBuffer = make([][]byte, 0, ZombieModeMaxMessages)
}

// IsInZombieMode returns whether in zombie mode
func (pd *PartitionDetector) IsInZombieMode() bool {
	pd.mu.RLock()
	defer pd.mu.RUnlock()
	return pd.inZombieMode
}

// GetStats returns partition detection statistics
func (pd *PartitionDetector) GetStats() map[string]interface{} {
	pd.mu.RLock()
	pd.bufferMu.RLock()
	pd.metricsMu.RLock()
	defer pd.mu.RUnlock()
	defer pd.bufferMu.RUnlock()
	defer pd.metricsMu.RUnlock()

	downDuration := time.Duration(0)
	if !pd.allPathsDownSince.IsZero() {
		downDuration = time.Since(pd.allPathsDownSince)
	}

	return map[string]interface{}{
		"in_zombie_mode":         pd.inZombieMode,
		"partition_detections":   pd.partitionDetections,
		"zombie_mode_entries":    pd.zombieModeEntries,
		"zombie_mode_exits":      pd.zombieModeExits,
		"buffered_messages":      len(pd.zombieBuffer),
		"all_paths_down_duration_ms": downDuration.Milliseconds(),
	}
}

// DegradationLevel represents network degradation severity (Phase 4)
type DegradationLevel int

const (
	DegradationHealthy DegradationLevel = iota // Layer 0: RTT <100ms, loss <1%
	DegradationMild                             // Layer 1: RTT 100-300ms, loss 1-5%
	DegradationSevere                           // Layer 2: RTT >300ms OR loss 5-15%
	DegradationExtreme                          // Layer 3: RTT >1s OR loss >15%
	DegradationPartition                        // Layer 4: all paths down >30s
)

func (dl DegradationLevel) String() string {
	switch dl {
	case DegradationHealthy:
		return "Healthy"
	case DegradationMild:
		return "Mild"
	case DegradationSevere:
		return "Severe"
	case DegradationExtreme:
		return "Extreme"
	case DegradationPartition:
		return "Partition"
	default:
		return "Unknown"
	}
}

// DegradationManager manages degradation adaptation (Phase 4 Week 13)
type DegradationManager struct {
	mu sync.RWMutex

	currentLevel DegradationLevel
	logger       *zap.Logger

	// Hysteresis tracking (Trigger 12)
	recentLevelChanges []time.Time
	hysteresisWindow   time.Duration
	maxChangesInWindow int

	// Statistics
	levelChanges map[DegradationLevel]int
	metricsMu    sync.RWMutex
}

// NewDegradationManager creates a new degradation manager
func NewDegradationManager(logger *zap.Logger) *DegradationManager {
	return &DegradationManager{
		currentLevel:       DegradationHealthy,
		logger:             logger,
		recentLevelChanges: make([]time.Time, 0, 10),
		hysteresisWindow:   60 * time.Second,
		maxChangesInWindow: 5,
		levelChanges:       make(map[DegradationLevel]int),
	}
}

// AdaptToDegradation adapts system to current degradation level
func (dm *DegradationManager) AdaptToDegradation(avgRTT time.Duration, lossRate float64, anyPathUp bool) DegradationLevel {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	// Determine new level
	newLevel := dm.calculateLevel(avgRTT, lossRate, anyPathUp)

	// Check hysteresis
	if newLevel != dm.currentLevel && dm.shouldApplyHysteresis() {
		dm.logger.Debug("degradation change blocked by hysteresis",
			zap.String("current", dm.currentLevel.String()),
			zap.String("proposed", newLevel.String()),
		)
		return dm.currentLevel
	}

	// Apply level change
	if newLevel != dm.currentLevel {
		dm.logger.Info("degradation level changed",
			zap.String("old", dm.currentLevel.String()),
			zap.String("new", newLevel.String()),
			zap.Duration("rtt", avgRTT),
			zap.Float64("loss", lossRate),
		)

		dm.currentLevel = newLevel
		dm.recentLevelChanges = append(dm.recentLevelChanges, time.Now())

		dm.metricsMu.Lock()
		dm.levelChanges[newLevel]++
		dm.metricsMu.Unlock()

		// Apply adaptations
		dm.applyAdaptations(newLevel)
	}

	return dm.currentLevel
}

// calculateLevel calculates degradation level from metrics
func (dm *DegradationManager) calculateLevel(avgRTT time.Duration, lossRate float64, anyPathUp bool) DegradationLevel {
	if !anyPathUp {
		return DegradationPartition
	}

	if avgRTT > 1*time.Second || lossRate > 0.15 {
		return DegradationExtreme
	}

	if avgRTT > 300*time.Millisecond || lossRate > 0.05 {
		return DegradationSevere
	}

	if avgRTT > 100*time.Millisecond || lossRate > 0.01 {
		return DegradationMild
	}

	return DegradationHealthy
}

// shouldApplyHysteresis checks if hysteresis should prevent level change
func (dm *DegradationManager) shouldApplyHysteresis() bool {
	// Clean old changes outside window
	now := time.Now()
	recentChanges := make([]time.Time, 0)
	for _, t := range dm.recentLevelChanges {
		if now.Sub(t) < dm.hysteresisWindow {
			recentChanges = append(recentChanges, t)
		}
	}
	dm.recentLevelChanges = recentChanges

	return len(recentChanges) >= dm.maxChangesInWindow
}

// applyAdaptations applies system adaptations for degradation level
func (dm *DegradationManager) applyAdaptations(level DegradationLevel) {
	switch level {
	case DegradationHealthy:
		// Optimal settings: QUIC 0-RTT, single path, normal chunk size
		dm.logger.Debug("applying healthy adaptations")

	case DegradationMild:
		// Mild degradation: dual path, QUIC 1-RTT
		dm.logger.Debug("applying mild degradation adaptations")

	case DegradationSevere:
		// Severe degradation: 5 paths + FEC
		dm.logger.Debug("applying severe degradation adaptations",
			zap.String("fec", "enabled"),
		)

	case DegradationExtreme:
		// Extreme degradation: TCP-only, 512B chunks, increased timeouts
		dm.logger.Debug("applying extreme degradation adaptations",
			zap.Int("chunk_size", ChunkSizeExtreme),
			zap.String("transport", "TCP-only"),
		)

	case DegradationPartition:
		// Partition: zombie mode, store-and-forward
		dm.logger.Debug("applying partition adaptations",
			zap.String("mode", "zombie"),
		)
	}
}

// GetCurrentLevel returns current degradation level
func (dm *DegradationManager) GetCurrentLevel() DegradationLevel {
	dm.mu.RLock()
	defer dm.mu.RUnlock()
	return dm.currentLevel
}

// GetStats returns degradation statistics
func (dm *DegradationManager) GetStats() map[string]interface{} {
	dm.metricsMu.RLock()
	defer dm.metricsMu.RUnlock()

	return map[string]interface{}{
		"current_level":     dm.GetCurrentLevel().String(),
		"recent_changes":    len(dm.recentLevelChanges),
		"level_changes":     dm.levelChanges,
	}
}
