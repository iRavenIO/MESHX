package node

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestRampController_InitialState validates initial conservative state
func TestRampController_InitialState(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	rc := NewRampController(cfg, logger)

	limits := rc.GetLimits()
	assert.Equal(t, RampStateWarming, limits.RampState)
	assert.Equal(t, cfg.InitialRateBytesPerSec, limits.AllowedRateBytesPerSec)
	assert.Equal(t, cfg.InitialObjectSize, limits.TargetObjectSize)
	assert.Equal(t, cfg.InitialConcurrency, limits.Concurrency)
}

// TestRampController_HealthyRampUp validates gradual increase when healthy
func TestRampController_HealthyRampUp(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	cfg.WarmingDuration = 500 * time.Millisecond
	rc := NewRampController(cfg, logger)

	initialRate := rc.GetLimits().AllowedRateBytesPerSec

	// Simulate healthy conditions
	health := PathHealth{
		SuccessRateEWMA: 0.95,
		TTFBp95:         500 * time.Millisecond,
		StallRate:       0.01,
		RSTRate:         0.00,
		LossRate:        0.01,
		Timestamp:       time.Now(),
	}

	// Allow multiple evaluations
	for i := 0; i < 5; i++ {
		time.Sleep(150 * time.Millisecond)
		rc.AdjustRate(health)
	}

	// Rate should have increased
	finalRate := rc.GetLimits().AllowedRateBytesPerSec
	assert.Greater(t, finalRate, initialRate, "Rate should increase with healthy conditions")

	// Should transition from warming to healthy
	state := rc.GetState()
	assert.Equal(t, RampStateHealthy, state)
}

// TestRampController_CensorshipBackoff validates immediate backoff on censorship
func TestRampController_CensorshipBackoff(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	rc := NewRampController(cfg, logger)

	// Start with good rate - multiple healthy evaluations
	healthyHealth := PathHealth{
		SuccessRateEWMA: 0.95,
		TTFBp95:         500 * time.Millisecond,
		StallRate:       0.01,
		RSTRate:         0.00,
		Timestamp:       time.Now(),
	}

	// Ramp up a few times to get a higher rate
	for i := 0; i < 3; i++ {
		time.Sleep(150 * time.Millisecond)
		rc.AdjustRate(healthyHealth)
	}

	initialRate := rc.GetLimits().AllowedRateBytesPerSec
	require.Greater(t, initialRate, cfg.InitialRateBytesPerSec, "Rate should have increased")

	// Simulate censorship
	censoredHealth := PathHealth{
		SuccessRateEWMA: 0.50, // Low success
		TTFBp95:         5 * time.Second,
		StallRate:       0.20, // High stall
		RSTRate:         0.10, // High RST
		Timestamp:       time.Now(),
	}

	time.Sleep(150 * time.Millisecond)
	rc.AdjustRate(censoredHealth)

	// Rate should decrease
	finalRate := rc.GetLimits().AllowedRateBytesPerSec
	assert.Less(t, finalRate, initialRate, "Rate should decrease on censorship")

	// Should enter backoff
	state := rc.GetState()
	assert.Equal(t, RampStateBackoff, state)
}

// TestRampController_ModeCaps validates mode-specific rate caps
func TestRampController_ModeCaps(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	rc := NewRampController(cfg, logger)

	// Start with high rate
	rc.mu.Lock()
	rc.currentRate = 10 * 1024 * 1024 // 10 MB/s
	rc.mu.Unlock()

	// Mode A: No cap (up to max)
	rc.UpdateAdaptiveMode(ModeA)
	limitsA := rc.GetLimits()
	assert.Equal(t, 10*1024*1024.0, limitsA.AllowedRateBytesPerSec)

	// Mode B: Cap at 5 MB/s
	rc.mu.Lock()
	rc.currentRate = 10 * 1024 * 1024
	rc.mu.Unlock()
	rc.UpdateAdaptiveMode(ModeB)
	limitsB := rc.GetLimits()
	assert.LessOrEqual(t, limitsB.AllowedRateBytesPerSec, 5*1024*1024.0)

	// Mode C: Cap at 800 KB/s
	rc.mu.Lock()
	rc.currentRate = 10 * 1024 * 1024
	rc.mu.Unlock()
	rc.UpdateAdaptiveMode(ModeC)
	limitsC := rc.GetLimits()
	assert.LessOrEqual(t, limitsC.AllowedRateBytesPerSec, 800*1024.0)

	// Mode D: Cap at 100 KB/s
	rc.UpdateAdaptiveMode(ModeD)
	limitsD := rc.GetLimits()
	assert.Equal(t, 100*1024.0, limitsD.AllowedRateBytesPerSec)
	assert.Equal(t, 10*1024, limitsD.TargetObjectSize)
	assert.Equal(t, 1, limitsD.Concurrency)
}

// TestRampController_ObjectSizeScaling validates object size increases with rate
func TestRampController_ObjectSizeScaling(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	rc := NewRampController(cfg, logger)

	// Low rate → small objects
	rc.mu.Lock()
	rc.currentRate = 200 * 1024 // 200 KB/s
	rc.updateObjectSizeAndConcurrencyLocked()
	lowSize := rc.currentObjectSize
	rc.mu.Unlock()

	// High rate → large objects
	rc.mu.Lock()
	rc.currentRate = 8 * 1024 * 1024 // 8 MB/s
	rc.updateObjectSizeAndConcurrencyLocked()
	highSize := rc.currentObjectSize
	rc.mu.Unlock()

	assert.Greater(t, highSize, lowSize, "Object size should scale with rate")
	assert.LessOrEqual(t, highSize, cfg.MaxObjectSize)
	assert.GreaterOrEqual(t, lowSize, cfg.InitialObjectSize)
}

// TestRampController_ConcurrencyScaling validates concurrency increases with rate
func TestRampController_ConcurrencyScaling(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	rc := NewRampController(cfg, logger)

	// Low rate → few streams
	rc.mu.Lock()
	rc.currentRate = 200 * 1024
	rc.updateObjectSizeAndConcurrencyLocked()
	lowConc := rc.currentConcurrency
	rc.mu.Unlock()

	// High rate → more streams
	rc.mu.Lock()
	rc.currentRate = 8 * 1024 * 1024
	rc.updateObjectSizeAndConcurrencyLocked()
	highConc := rc.currentConcurrency
	rc.mu.Unlock()

	assert.Greater(t, highConc, lowConc, "Concurrency should scale with rate")
	assert.LessOrEqual(t, highConc, cfg.MaxConcurrency)
	assert.GreaterOrEqual(t, lowConc, cfg.InitialConcurrency)
}

// TestRampController_RecoveryPath validates backoff → recovery → healthy transition
func TestRampController_RecoveryPath(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	cfg.BackoffDuration = 200 * time.Millisecond
	cfg.RecoveryDuration = 300 * time.Millisecond
	rc := NewRampController(cfg, logger)

	// Start in backoff
	rc.ForceState(RampStateBackoff)

	// Wait for backoff duration
	time.Sleep(250 * time.Millisecond)

	// Provide healthy signals
	health := PathHealth{
		SuccessRateEWMA: 0.95,
		TTFBp95:         500 * time.Millisecond,
		StallRate:       0.01,
		RSTRate:         0.00,
		Timestamp:       time.Now(),
	}

	rc.AdjustRate(health)

	// Should transition to recovering
	assert.Equal(t, RampStateRecovering, rc.GetState())

	// Wait for recovery duration
	time.Sleep(350 * time.Millisecond)

	// Continue healthy signals
	rc.AdjustRate(health)

	// Should transition to healthy
	assert.Equal(t, RampStateHealthy, rc.GetState())
}

// TestRampController_NoOscillation validates stable behavior during intermittent signals
func TestRampController_NoOscillation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	cfg.BackoffDuration = 500 * time.Millisecond
	rc := NewRampController(cfg, logger)

	rc.ForceState(RampStateBackoff)

	// Alternate between healthy and censored signals (too fast for state change)
	for i := 0; i < 3; i++ {
		health := PathHealth{
			SuccessRateEWMA: 0.95,
			TTFBp95:         500 * time.Millisecond,
			StallRate:       0.01,
			Timestamp:       time.Now(),
		}
		rc.AdjustRate(health)
		time.Sleep(50 * time.Millisecond)

		censored := PathHealth{
			SuccessRateEWMA: 0.60,
			StallRate:       0.15,
			Timestamp:       time.Now(),
		}
		rc.AdjustRate(censored)
		time.Sleep(50 * time.Millisecond)
	}

	// Should stay in backoff (backoff duration not elapsed)
	assert.Equal(t, RampStateBackoff, rc.GetState())
}

// TestRampController_MaxRateCap validates rate never exceeds maximum
func TestRampController_MaxRateCap(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 50 * time.Millisecond
	cfg.WarmingDuration = 100 * time.Millisecond
	rc := NewRampController(cfg, logger)

	health := PathHealth{
		SuccessRateEWMA: 1.0,
		TTFBp95:         100 * time.Millisecond,
		StallRate:       0.0,
		RSTRate:         0.0,
		Timestamp:       time.Now(),
	}

	// Ramp up many times
	for i := 0; i < 20; i++ {
		time.Sleep(60 * time.Millisecond)
		rc.AdjustRate(health)
	}

	limits := rc.GetLimits()
	assert.LessOrEqual(t, limits.AllowedRateBytesPerSec, cfg.MaxRateBytesPerSec)
}

// TestRampController_StallDetection validates stall rate triggers backoff
func TestRampController_StallDetection(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	rc := NewRampController(cfg, logger)

	// High stall rate (16KB curtain symptom)
	health := PathHealth{
		SuccessRateEWMA: 0.85, // Success rate OK
		TTFBp95:         1 * time.Second,
		StallRate:       0.25, // But high stall rate
		RSTRate:         0.00,
		Timestamp:       time.Now(),
	}

	time.Sleep(150 * time.Millisecond)
	rc.AdjustRate(health)

	// Should detect censorship and enter backoff
	assert.Equal(t, RampStateBackoff, rc.GetState())
}

// TestRampController_RSTDetection validates RST rate triggers backoff
func TestRampController_RSTDetection(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 100 * time.Millisecond
	rc := NewRampController(cfg, logger)

	// High RST rate (SNI filtering symptom)
	health := PathHealth{
		SuccessRateEWMA: 0.85,
		TTFBp95:         1 * time.Second,
		StallRate:       0.02,
		RSTRate:         0.15, // High RST rate
		Timestamp:       time.Now(),
	}

	time.Sleep(150 * time.Millisecond)
	rc.AdjustRate(health)

	// Should detect censorship
	assert.Equal(t, RampStateBackoff, rc.GetState())
}

// TestRampController_HealthHistory validates health history is bounded
func TestRampController_HealthHistory(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 50 * time.Millisecond
	rc := NewRampController(cfg, logger)

	health := PathHealth{
		SuccessRateEWMA: 0.90,
		TTFBp95:         1 * time.Second,
		StallRate:       0.05,
		Timestamp:       time.Now(),
	}

	// Add many health records
	for i := 0; i < 20; i++ {
		time.Sleep(60 * time.Millisecond)
		rc.AdjustRate(health)
	}

	// History should be bounded to 10
	rc.mu.RLock()
	historyLen := len(rc.healthHistory)
	rc.mu.RUnlock()

	require.LessOrEqual(t, historyLen, 10, "Health history should be bounded")
}

// TestRampController_ThreadSafety validates concurrent access safety
func TestRampController_ThreadSafety(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	cfg := DefaultRampControllerConfig()
	cfg.EvaluationInterval = 10 * time.Millisecond
	rc := NewRampController(cfg, logger)

	health := PathHealth{
		SuccessRateEWMA: 0.90,
		TTFBp95:         1 * time.Second,
		StallRate:       0.05,
		Timestamp:       time.Now(),
	}

	done := make(chan bool, 3)

	// Concurrent adjustments
	go func() {
		for i := 0; i < 50; i++ {
			rc.AdjustRate(health)
			time.Sleep(20 * time.Millisecond)
		}
		done <- true
	}()

	// Concurrent reads
	go func() {
		for i := 0; i < 100; i++ {
			_ = rc.GetLimits()
			time.Sleep(10 * time.Millisecond)
		}
		done <- true
	}()

	// Concurrent mode updates
	go func() {
		modes := []AdaptiveMode{ModeA, ModeB, ModeC, ModeB, ModeA}
		for i := 0; i < 20; i++ {
			rc.UpdateAdaptiveMode(modes[i%len(modes)])
			time.Sleep(50 * time.Millisecond)
		}
		done <- true
	}()

	// Wait for all goroutines
	for i := 0; i < 3; i++ {
		<-done
	}

	// Should not panic and return valid limits
	limits := rc.GetLimits()
	assert.Greater(t, limits.AllowedRateBytesPerSec, 0.0)
}
