package node

import (
	"math"
	"sync"
	"time"

	"go.uber.org/zap"
)

// RampState represents the current state of throughput ramping
type RampState int

const (
	RampStateWarming   RampState = iota // Initial slow ramp-up
	RampStateHealthy                    // Stable, can increase throughput
	RampStateRecovering                 // Post-censorship recovery
	RampStateBackoff                    // Active censorship detected, reducing throughput
)

func (rs RampState) String() string {
	switch rs {
	case RampStateWarming:
		return "warming"
	case RampStateHealthy:
		return "healthy"
	case RampStateRecovering:
		return "recovering"
	case RampStateBackoff:
		return "backoff"
	default:
		return "unknown"
	}
}

// PathHealth represents measured health metrics for a path
type PathHealth struct {
	SuccessRateEWMA float64       // 0.0-1.0
	TTFBp95         time.Duration // 95th percentile time-to-first-byte
	StallRate       float64       // 0.0-1.0 (fraction of connections that stall)
	RSTRate         float64       // 0.0-1.0 (fraction of connections reset)
	LossRate        float64       // 0.0-1.0 (packet loss)
	Timestamp       time.Time
}

// RampLimits defines current throughput and concurrency limits
type RampLimits struct {
	AllowedRateBytesPerSec float64 // Current throughput limit
	TargetObjectSize       int     // Size of individual objects (32KB-1MB)
	Concurrency            int     // Number of parallel streams (2-8)
	RampState              RampState
}

// RampControllerConfig defines ramp-up behavior parameters
type RampControllerConfig struct {
	// Initial limits (conservative)
	InitialRateBytesPerSec float64 // Start slow (e.g., 100 KB/s)
	InitialObjectSize      int     // Start small (e.g., 32 KB)
	InitialConcurrency     int     // Start with few streams (e.g., 2)

	// Maximum limits (performance ceiling)
	MaxRateBytesPerSec float64 // Cap throughput (e.g., 10 MB/s per client)
	MaxObjectSize      int     // Cap object size (e.g., 1 MB)
	MaxConcurrency     int     // Cap parallel streams (e.g., 8)

	// Ramp-up behavior
	IncreaseFactorPerInterval float64       // Multiplicative increase when healthy (e.g., 1.20 = +20%)
	DecreaseFactorOnCensorship float64      // Multiplicative decrease on censorship (e.g., 0.50 = -50%)
	EvaluationInterval        time.Duration // How often to adjust (e.g., 60s)

	// Health thresholds
	HealthySuccessThreshold float64       // Consider healthy if success rate > this (e.g., 0.90)
	CensorshipSuccessThreshold float64    // Censorship if success rate < this (e.g., 0.70)
	HealthyTTFBThreshold    time.Duration // Consider healthy if TTFB < this (e.g., 2s)
	StallRateThreshold      float64       // Censorship if stall rate > this (e.g., 0.10)

	// State transition timing
	WarmingDuration   time.Duration // Stay in warming for at least this long (e.g., 5 min)
	BackoffDuration   time.Duration // Stay in backoff for at least this long (e.g., 10 min)
	RecoveryDuration  time.Duration // Stay in recovery for at least this long (e.g., 15 min)
}

// DefaultRampControllerConfig returns conservative defaults
func DefaultRampControllerConfig() RampControllerConfig {
	return RampControllerConfig{
		// Initial (conservative)
		InitialRateBytesPerSec: 100 * 1024, // 100 KB/s
		InitialObjectSize:      32 * 1024,  // 32 KB
		InitialConcurrency:     2,

		// Maximum (performance ceiling)
		MaxRateBytesPerSec: 10 * 1024 * 1024, // 10 MB/s
		MaxObjectSize:      1024 * 1024,      // 1 MB
		MaxConcurrency:     8,

		// Ramp-up
		IncreaseFactorPerInterval:  1.20, // +20% per interval
		DecreaseFactorOnCensorship: 0.50, // -50% on censorship
		EvaluationInterval:         60 * time.Second,

		// Health thresholds
		HealthySuccessThreshold:    0.90,
		CensorshipSuccessThreshold: 0.70,
		HealthyTTFBThreshold:       2 * time.Second,
		StallRateThreshold:         0.10,

		// State durations
		WarmingDuration:  5 * time.Minute,
		BackoffDuration:  10 * time.Minute,
		RecoveryDuration: 15 * time.Minute,
	}
}

// RampController manages throughput ramping for a client/session
type RampController struct {
	mu     sync.RWMutex
	config RampControllerConfig

	// Current state
	currentRate       float64   // bytes/sec
	currentObjectSize int       // bytes
	currentConcurrency int      // streams
	currentState      RampState
	stateEnterTime    time.Time // When we entered current state

	// Adaptive mode integration
	adaptiveMode AdaptiveMode

	// Metrics
	lastEvaluation time.Time
	healthHistory  []PathHealth // Sliding window for trend detection

	logger *zap.Logger
}

// NewRampController creates a new ramp controller
func NewRampController(config RampControllerConfig, logger *zap.Logger) *RampController {
	return &RampController{
		config:             config,
		currentRate:        config.InitialRateBytesPerSec,
		currentObjectSize:  config.InitialObjectSize,
		currentConcurrency: config.InitialConcurrency,
		currentState:       RampStateWarming,
		stateEnterTime:     time.Now(),
		adaptiveMode:       ModeA, // Start optimistic
		lastEvaluation:     time.Now(),
		healthHistory:      make([]PathHealth, 0, 10),
		logger:             logger,
	}
}

// UpdateAdaptiveMode notifies the ramp controller of adaptive mode changes
func (rc *RampController) UpdateAdaptiveMode(mode AdaptiveMode) {
	rc.mu.Lock()
	defer rc.mu.Unlock()

	oldMode := rc.adaptiveMode
	rc.adaptiveMode = mode

	// Adjust limits based on mode
	if mode > oldMode {
		// Degraded mode → reduce limits immediately
		rc.applyModeLimitsLocked()
		rc.logger.Info("Adaptive mode degraded, reducing ramp limits",
			zap.String("old_mode", oldMode.String()),
			zap.String("new_mode", mode.String()),
			zap.Float64("new_rate_mbps", rc.currentRate/(1024*1024)))
	}
}

// AdjustRate evaluates current health and adjusts throughput accordingly
func (rc *RampController) AdjustRate(health PathHealth) {
	rc.mu.Lock()
	defer rc.mu.Unlock()

	now := time.Now()

	// Record health
	rc.healthHistory = append(rc.healthHistory, health)
	if len(rc.healthHistory) > 10 {
		rc.healthHistory = rc.healthHistory[1:] // Keep last 10
	}

	// Check if evaluation interval passed
	if now.Sub(rc.lastEvaluation) < rc.config.EvaluationInterval {
		return // Too soon
	}
	rc.lastEvaluation = now

	// Detect censorship signals
	censorship := rc.detectCensorshipLocked(health)

	// State machine
	timeInState := now.Sub(rc.stateEnterTime)

	switch rc.currentState {
	case RampStateWarming:
		if censorship {
			rc.transitionToLocked(RampStateBackoff)
			rc.decreaseRateLocked()
		} else if timeInState > rc.config.WarmingDuration && rc.isHealthyLocked(health) {
			rc.transitionToLocked(RampStateHealthy)
			rc.increaseRateLocked()
		} else {
			// Slow ramp during warming (half the normal increase factor)
			slowFactor := 1.0 + (rc.config.IncreaseFactorPerInterval-1.0)/2.0 // e.g., 1.20 → 1.10
			rc.currentRate *= slowFactor
			if rc.currentRate > rc.config.MaxRateBytesPerSec {
				rc.currentRate = rc.config.MaxRateBytesPerSec
			}
			rc.updateObjectSizeAndConcurrencyLocked()
		}

	case RampStateHealthy:
		if censorship {
			rc.transitionToLocked(RampStateBackoff)
			rc.decreaseRateLocked()
		} else if rc.isHealthyLocked(health) {
			rc.increaseRateLocked()
		}
		// Stay in healthy, no transition needed

	case RampStateRecovering:
		if censorship {
			rc.transitionToLocked(RampStateBackoff)
			rc.decreaseRateLocked()
		} else if timeInState > rc.config.RecoveryDuration && rc.isHealthyLocked(health) {
			rc.transitionToLocked(RampStateHealthy)
			rc.increaseRateLocked()
		} else {
			// Very slow ramp during recovery (quarter of normal increase factor)
			verySlowFactor := 1.0 + (rc.config.IncreaseFactorPerInterval-1.0)/4.0 // e.g., 1.20 → 1.05
			rc.currentRate *= verySlowFactor
			if rc.currentRate > rc.config.MaxRateBytesPerSec {
				rc.currentRate = rc.config.MaxRateBytesPerSec
			}
			rc.updateObjectSizeAndConcurrencyLocked()
		}

	case RampStateBackoff:
		if timeInState > rc.config.BackoffDuration {
			if rc.isHealthyLocked(health) {
				rc.transitionToLocked(RampStateRecovering)
			}
			// Stay in backoff, no rate change
		}
	}

	// Apply mode-specific limits
	rc.applyModeLimitsLocked()

	rc.logger.Debug("Ramp controller adjusted",
		zap.String("state", rc.currentState.String()),
		zap.Float64("rate_mbps", rc.currentRate/(1024*1024)),
		zap.Int("object_size_kb", rc.currentObjectSize/1024),
		zap.Int("concurrency", rc.currentConcurrency),
		zap.Float64("success_ewma", health.SuccessRateEWMA),
		zap.Bool("censorship", censorship))
}

// detectCensorshipLocked checks if current health indicates censorship
func (rc *RampController) detectCensorshipLocked(health PathHealth) bool {
	// Multiple signals
	lowSuccess := health.SuccessRateEWMA < rc.config.CensorshipSuccessThreshold
	highStall := health.StallRate > rc.config.StallRateThreshold
	highRST := health.RSTRate > 0.05 // RSTs are rare in normal conditions

	return lowSuccess || highStall || highRST
}

// isHealthyLocked checks if current health is good
func (rc *RampController) isHealthyLocked(health PathHealth) bool {
	goodSuccess := health.SuccessRateEWMA >= rc.config.HealthySuccessThreshold
	goodTTFB := health.TTFBp95 < rc.config.HealthyTTFBThreshold
	lowStall := health.StallRate < 0.05

	return goodSuccess && goodTTFB && lowStall
}

// increaseRateLocked increases throughput by configured factor
func (rc *RampController) increaseRateLocked() {
	rc.currentRate *= rc.config.IncreaseFactorPerInterval

	// Cap at maximum
	if rc.currentRate > rc.config.MaxRateBytesPerSec {
		rc.currentRate = rc.config.MaxRateBytesPerSec
	}

	// Adjust object size and concurrency proportionally
	rc.updateObjectSizeAndConcurrencyLocked()
}

// decreaseRateLocked decreases throughput by configured factor
func (rc *RampController) decreaseRateLocked() {
	rc.currentRate *= rc.config.DecreaseFactorOnCensorship

	// Floor at initial rate
	if rc.currentRate < rc.config.InitialRateBytesPerSec {
		rc.currentRate = rc.config.InitialRateBytesPerSec
	}

	// Adjust object size and concurrency proportionally
	rc.updateObjectSizeAndConcurrencyLocked()
}

// updateObjectSizeAndConcurrencyLocked adjusts object size and concurrency based on current rate
func (rc *RampController) updateObjectSizeAndConcurrencyLocked() {
	// Object size: scale logarithmically with rate
	// Low rate → small objects (32 KB)
	// High rate → large objects (1 MB)
	rateRatio := rc.currentRate / rc.config.MaxRateBytesPerSec
	sizeRatio := math.Log(1+rateRatio*10) / math.Log(11) // Logarithmic scaling

	minSize := float64(rc.config.InitialObjectSize)
	maxSize := float64(rc.config.MaxObjectSize)
	rc.currentObjectSize = int(minSize + sizeRatio*(maxSize-minSize))

	// Concurrency: scale linearly with rate (2-8 streams)
	minConc := float64(rc.config.InitialConcurrency)
	maxConc := float64(rc.config.MaxConcurrency)
	rc.currentConcurrency = int(minConc + rateRatio*(maxConc-minConc))
	if rc.currentConcurrency < int(minConc) {
		rc.currentConcurrency = int(minConc)
	}
	if rc.currentConcurrency > int(maxConc) {
		rc.currentConcurrency = int(maxConc)
	}
}

// applyModeLimitsLocked enforces mode-specific caps
func (rc *RampController) applyModeLimitsLocked() {
	switch rc.adaptiveMode {
	case ModeA:
		// No additional restrictions
		// Already capped by MaxRateBytesPerSec

	case ModeB:
		// Mode B: Cap at 5 MB/s
		maxB := 5 * 1024 * 1024.0
		if rc.currentRate > maxB {
			rc.currentRate = maxB
		}
		// Smaller objects
		if rc.currentObjectSize > 256*1024 {
			rc.currentObjectSize = 256 * 1024
		}

	case ModeC:
		// Mode C: Cap at 800 KB/s
		maxC := 800 * 1024.0
		if rc.currentRate > maxC {
			rc.currentRate = maxC
		}
		// Very small objects (aggressive chunking)
		if rc.currentObjectSize > 64*1024 {
			rc.currentObjectSize = 64 * 1024
		}
		// Reduce concurrency
		if rc.currentConcurrency > 4 {
			rc.currentConcurrency = 4
		}

	case ModeD:
		// Mode D: DTN, very low rate
		rc.currentRate = 100 * 1024 // 100 KB/s max
		rc.currentObjectSize = 10 * 1024 // 10 KB max
		rc.currentConcurrency = 1 // Single stream
	}
}

// transitionToLocked transitions to a new ramp state
func (rc *RampController) transitionToLocked(newState RampState) {
	if rc.currentState == newState {
		return
	}

	rc.logger.Info("Ramp state transition",
		zap.String("from", rc.currentState.String()),
		zap.String("to", newState.String()))

	rc.currentState = newState
	rc.stateEnterTime = time.Now()
}

// GetLimits returns current throughput and concurrency limits (thread-safe)
func (rc *RampController) GetLimits() RampLimits {
	rc.mu.RLock()
	defer rc.mu.RUnlock()

	return RampLimits{
		AllowedRateBytesPerSec: rc.currentRate,
		TargetObjectSize:       rc.currentObjectSize,
		Concurrency:            rc.currentConcurrency,
		RampState:              rc.currentState,
	}
}

// GetState returns current ramp state (thread-safe)
func (rc *RampController) GetState() RampState {
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return rc.currentState
}

// ForceState forces a specific state (for testing)
func (rc *RampController) ForceState(state RampState) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.transitionToLocked(state)
}
