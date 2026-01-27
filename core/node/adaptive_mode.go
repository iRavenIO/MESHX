package node

import (
	"sync"
	"time"

	"go.uber.org/zap"
)

// AdaptiveMode represents MESHX operating mode
type AdaptiveMode int

const (
	// ModeA - Normal tunnel (no censorship detected)
	ModeA AdaptiveMode = iota
	// ModeB - Shaped + chunked (partial blocking detected)
	ModeB
	// ModeC - Restricted (widespread blocking, HTTPS-only, aggressive chunking)
	ModeC
	// ModeD - DTN / store-and-forward (full blackout, text-only)
	ModeD
)

func (m AdaptiveMode) String() string {
	switch m {
	case ModeA:
		return "ModeA_Normal"
	case ModeB:
		return "ModeB_Shaped"
	case ModeC:
		return "ModeC_Restricted"
	case ModeD:
		return "ModeD_DTN"
	default:
		return "ModeUnknown"
	}
}

// AdaptiveModeConfig holds configuration for mode transitions
type AdaptiveModeConfig struct {
	// Degrade thresholds (fast degradation)
	DegradeFailureThreshold   int           // Consecutive failures to degrade
	DegradeCooldown           time.Duration // Min time between degrades (1 minute)

	// Upgrade thresholds (slow recovery)
	UpgradeSuccessThreshold   int           // Consecutive successes to upgrade
	UpgradeCooldown           time.Duration // Min time between upgrades (30 minutes)

	// Hysteresis (prevent oscillation)
	HysteresisWindow          time.Duration // Min time in mode before allowing transition (5 minutes)
}

// DefaultAdaptiveModeConfig returns default configuration
func DefaultAdaptiveModeConfig() AdaptiveModeConfig {
	return AdaptiveModeConfig{
		DegradeFailureThreshold: 5,  // 5 consecutive failures
		DegradeCooldown:         1 * time.Minute,
		UpgradeSuccessThreshold: 20, // 20 consecutive successes
		UpgradeCooldown:         30 * time.Minute,
		HysteresisWindow:        5 * time.Minute,
	}
}

// AdaptiveModeManager manages mode transitions based on network conditions
type AdaptiveModeManager struct {
	cfg AdaptiveModeConfig

	mu                  sync.RWMutex
	currentMode         AdaptiveMode
	consecutiveFailures int
	consecutiveSuccesses int
	lastModeChange      time.Time
	lastDegradation     time.Time
	lastUpgrade         time.Time

	logger *zap.Logger
}

// NewAdaptiveModeManager creates a new adaptive mode manager
func NewAdaptiveModeManager(cfg AdaptiveModeConfig, logger *zap.Logger) *AdaptiveModeManager {
	return &AdaptiveModeManager{
		cfg:            cfg,
		currentMode:    ModeA, // Start in normal mode
		lastModeChange: time.Now(),
		logger:         logger,
	}
}

// GetMode returns current operating mode
func (amm *AdaptiveModeManager) GetMode() AdaptiveMode {
	amm.mu.RLock()
	defer amm.mu.RUnlock()
	return amm.currentMode
}

// RecordSuccess records a successful connection/operation
func (amm *AdaptiveModeManager) RecordSuccess() {
	amm.mu.Lock()
	defer amm.mu.Unlock()

	amm.consecutiveSuccesses++
	amm.consecutiveFailures = 0

	// Check if we should upgrade (slow recovery)
	if amm.consecutiveSuccesses >= amm.cfg.UpgradeSuccessThreshold {
		amm.considerUpgrade()
	}
}

// RecordFailure records a failed connection/operation
func (amm *AdaptiveModeManager) RecordFailure() {
	amm.mu.Lock()
	defer amm.mu.Unlock()

	amm.consecutiveFailures++
	amm.consecutiveSuccesses = 0

	// Check if we should degrade (fast degradation)
	if amm.consecutiveFailures >= amm.cfg.DegradeFailureThreshold {
		amm.considerDegradation()
	}
}

// considerUpgrade attempts to upgrade mode (must hold lock)
func (amm *AdaptiveModeManager) considerUpgrade() {
	now := time.Now()

	// Check upgrade cooldown
	if now.Sub(amm.lastUpgrade) < amm.cfg.UpgradeCooldown {
		return
	}

	// Check hysteresis window (must be in current mode for at least 5 minutes)
	if now.Sub(amm.lastModeChange) < amm.cfg.HysteresisWindow {
		return
	}

	// Attempt upgrade
	newMode := amm.getUpgradedMode(amm.currentMode)
	if newMode != amm.currentMode {
		amm.transitionTo(newMode, "consecutive successes")
		amm.lastUpgrade = now
		amm.consecutiveSuccesses = 0
	}
}

// considerDegradation attempts to degrade mode (must hold lock)
func (amm *AdaptiveModeManager) considerDegradation() {
	now := time.Now()

	// Check degrade cooldown
	if now.Sub(amm.lastDegradation) < amm.cfg.DegradeCooldown {
		return
	}

	// Check hysteresis window
	if now.Sub(amm.lastModeChange) < amm.cfg.HysteresisWindow {
		return
	}

	// Attempt degradation
	newMode := amm.getDegradedMode(amm.currentMode)
	if newMode != amm.currentMode {
		amm.transitionTo(newMode, "consecutive failures")
		amm.lastDegradation = now
		amm.consecutiveFailures = 0
	}
}

// getUpgradedMode returns the next higher mode (slower, safer)
func (amm *AdaptiveModeManager) getUpgradedMode(current AdaptiveMode) AdaptiveMode {
	switch current {
	case ModeD:
		return ModeC
	case ModeC:
		return ModeB
	case ModeB:
		return ModeA
	case ModeA:
		return ModeA // Already at highest
	default:
		return current
	}
}

// getDegradedMode returns the next lower mode (faster, more conservative)
func (amm *AdaptiveModeManager) getDegradedMode(current AdaptiveMode) AdaptiveMode {
	switch current {
	case ModeA:
		return ModeB
	case ModeB:
		return ModeC
	case ModeC:
		return ModeD
	case ModeD:
		return ModeD // Already at lowest
	default:
		return current
	}
}

// transitionTo changes mode and logs transition (must hold lock)
func (amm *AdaptiveModeManager) transitionTo(newMode AdaptiveMode, reason string) {
	oldMode := amm.currentMode
	amm.currentMode = newMode
	amm.lastModeChange = time.Now()

	amm.logger.Info("Adaptive mode transition",
		zap.String("from", oldMode.String()),
		zap.String("to", newMode.String()),
		zap.String("reason", reason))
}

// ForceMode sets mode directly (for testing or manual override)
func (amm *AdaptiveModeManager) ForceMode(mode AdaptiveMode, reason string) {
	amm.mu.Lock()
	defer amm.mu.Unlock()

	if mode != amm.currentMode {
		amm.transitionTo(mode, reason)
	}
}

// GetModeStats returns statistics about current mode and transitions
func (amm *AdaptiveModeManager) GetModeStats() AdaptiveModeStats {
	amm.mu.RLock()
	defer amm.mu.RUnlock()

	return AdaptiveModeStats{
		CurrentMode:          amm.currentMode.String(),
		ConsecutiveFailures:  amm.consecutiveFailures,
		ConsecutiveSuccesses: amm.consecutiveSuccesses,
		TimeSinceLastChange:  time.Since(amm.lastModeChange),
	}
}

// AdaptiveModeStats holds statistics about adaptive mode
type AdaptiveModeStats struct {
	CurrentMode          string
	ConsecutiveFailures  int
	ConsecutiveSuccesses int
	TimeSinceLastChange  time.Duration
}
