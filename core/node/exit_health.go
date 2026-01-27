package node

import (
	"encoding/hex"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"go.uber.org/zap"
)

// ExitType represents exit node deployment type
type ExitType int

const (
	ExitTypeDatacenter ExitType = iota
	ExitTypeResidential
	ExitTypeUnknown
)

// ExitHealth tracks health metrics for an exit node
type ExitHealth struct {
	NodeID      gossip.NodeID
	Type        ExitType
	EWMA        float64       // Exponentially weighted moving average (0.0-1.0)
	FailureCount int
	SuccessCount int
	LastSuccess  time.Time
	LastFailure  time.Time
	LastAttempt  time.Time
	Retries      int // Current retry count (max 3)
	Burned       bool // Exit is burned (temporarily disabled)
	BurnUntil    time.Time
}

// ExitHealthTracker manages exit node health and selection
type ExitHealthTracker struct {
	mu      sync.RWMutex
	exits   map[gossip.NodeID]*ExitHealth
	ewmaAlpha float64 // Smoothing factor (0.2 = slow adaptation)
	maxRetries int    // Max retries before marking as burned (3)
	burnDuration time.Duration // How long to burn an exit (10 minutes)

	logger *zap.Logger
}

// NewExitHealthTracker creates a new exit health tracker
func NewExitHealthTracker(logger *zap.Logger) *ExitHealthTracker {
	return &ExitHealthTracker{
		exits:        make(map[gossip.NodeID]*ExitHealth),
		ewmaAlpha:    0.2, // Slow adaptation to avoid overreaction
		maxRetries:   3,
		burnDuration: 10 * time.Minute,
		logger:       logger,
	}
}

// RegisterExit adds or updates an exit node
func (eht *ExitHealthTracker) RegisterExit(nodeID gossip.NodeID, exitType ExitType) {
	eht.mu.Lock()
	defer eht.mu.Unlock()

	if _, exists := eht.exits[nodeID]; !exists {
		eht.exits[nodeID] = &ExitHealth{
			NodeID:      nodeID,
			Type:        exitType,
			EWMA:        1.0, // Start optimistic
			LastAttempt: time.Now(),
		}
		eht.logger.Debug("Registered exit node",
			zap.String("node_id", hex.EncodeToString(nodeID[:8])),
			zap.String("type", exitType.String()))
	}
}

// RecordSuccess records a successful connection to an exit
func (eht *ExitHealthTracker) RecordSuccess(nodeID gossip.NodeID) {
	eht.mu.Lock()
	defer eht.mu.Unlock()

	exit, exists := eht.exits[nodeID]
	if !exists {
		return
	}

	exit.SuccessCount++
	exit.LastSuccess = time.Now()
	exit.LastAttempt = time.Now()
	exit.Retries = 0 // Reset retry counter on success

	// Update EWMA: EWMA_new = alpha * 1.0 + (1 - alpha) * EWMA_old
	exit.EWMA = eht.ewmaAlpha*1.0 + (1-eht.ewmaAlpha)*exit.EWMA

	// Unburn if previously burned
	if exit.Burned && time.Now().After(exit.BurnUntil) {
		exit.Burned = false
		eht.logger.Info("Exit recovered from burn",
			zap.String("node_id", hex.EncodeToString(nodeID[:8])))
	}
}

// RecordFailure records a failed connection to an exit
func (eht *ExitHealthTracker) RecordFailure(nodeID gossip.NodeID) {
	eht.mu.Lock()
	defer eht.mu.Unlock()

	exit, exists := eht.exits[nodeID]
	if !exists {
		return
	}

	exit.FailureCount++
	exit.LastFailure = time.Now()
	exit.LastAttempt = time.Now()
	exit.Retries++

	// Update EWMA: EWMA_new = alpha * 0.0 + (1 - alpha) * EWMA_old
	exit.EWMA = eht.ewmaAlpha*0.0 + (1-eht.ewmaAlpha)*exit.EWMA

	// Burn exit if max retries exceeded
	if exit.Retries >= eht.maxRetries && !exit.Burned {
		exit.Burned = true
		exit.BurnUntil = time.Now().Add(eht.burnDuration)
		eht.logger.Warn("Exit burned after max retries",
			zap.String("node_id", hex.EncodeToString(nodeID[:8])),
			zap.Int("retries", exit.Retries),
			zap.Duration("burn_duration", eht.burnDuration))
	}
}

// GetBestExit returns the healthiest available exit, prioritizing residential during high load
func (eht *ExitHealthTracker) GetBestExit(prioritizeResidential bool) *gossip.NodeID {
	eht.mu.RLock()
	defer eht.mu.RUnlock()

	var bestExit *ExitHealth
	bestScore := -1.0

	now := time.Now()

	for _, exit := range eht.exits {
		// Skip burned exits
		if exit.Burned && now.Before(exit.BurnUntil) {
			continue
		}

		// Calculate score
		score := exit.EWMA

		// Prioritize residential during high load (protests, etc.)
		if prioritizeResidential && exit.Type == ExitTypeResidential {
			score += 0.3 // Residential bonus
		}

		// Penalize datacenter exits slightly (burn faster historically)
		if exit.Type == ExitTypeDatacenter {
			score -= 0.1
		}

		// Penalize recent failures
		if now.Sub(exit.LastAttempt) < 1*time.Minute {
			score -= 0.2
		}

		if score > bestScore {
			bestScore = score
			bestExit = exit
		}
	}

	if bestExit == nil {
		return nil
	}

	return &bestExit.NodeID
}

// GetExitHealth returns health metrics for an exit
func (eht *ExitHealthTracker) GetExitHealth(nodeID gossip.NodeID) *ExitHealth {
	eht.mu.RLock()
	defer eht.mu.RUnlock()

	if exit, exists := eht.exits[nodeID]; exists {
		// Return copy to avoid race
		exitCopy := *exit
		return &exitCopy
	}
	return nil
}

// GetAllExits returns all tracked exits with their health
func (eht *ExitHealthTracker) GetAllExits() []*ExitHealth {
	eht.mu.RLock()
	defer eht.mu.RUnlock()

	exits := make([]*ExitHealth, 0, len(eht.exits))
	for _, exit := range eht.exits {
		exitCopy := *exit
		exits = append(exits, &exitCopy)
	}
	return exits
}

// String returns string representation of ExitType
func (et ExitType) String() string {
	switch et {
	case ExitTypeDatacenter:
		return "datacenter"
	case ExitTypeResidential:
		return "residential"
	default:
		return "unknown"
	}
}
