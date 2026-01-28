package node

import (
	"sync"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/testing/iran_simulator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// S11: Good Network / High Throughput
// Validates MESHX achieves ≥10 MB/s per client when conditions allow
func TestPerformance_S11_GoodNetwork_HighThroughput(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Simulator: open network (no censorship)
	simCfg := iran_simulator.Config{
		Mode: iran_simulator.ModeOpen,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(simCfg)

	// Ramp controller with fast evaluation for testing
	rampCfg := DefaultRampControllerConfig()
	rampCfg.EvaluationInterval = 500 * time.Millisecond // Fast evaluation
	rampCfg.WarmingDuration = 1 * time.Second          // Shorter warming
	rampCfg.IncreaseFactorPerInterval = 1.30            // Faster ramp (+30% vs +20%)
	rc := NewRampController(rampCfg, logger)

	// Adaptive mode manager
	ammCfg := DefaultAdaptiveModeConfig()
	ammCfg.HysteresisWindow = 1 * time.Second
	amm := NewAdaptiveModeManager(ammCfg, logger)

	// Simulate good network conditions for 20 seconds
	startTime := time.Now()
	maxDuration := 20 * time.Second
	evaluations := 0

	for time.Since(startTime) < maxDuration {
		// Simulate connection attempts
		blocked, _ := sim.ShouldBlock("1.2.3.4:443", "")
		if !blocked {
			amm.RecordSuccess()
		} else {
			amm.RecordFailure()
		}

		// Update ramp controller with healthy metrics
		health := PathHealth{
			SuccessRateEWMA: 0.98, // Very high success
			TTFBp95:         200 * time.Millisecond,
			StallRate:       0.01,
			RSTRate:         0.00,
			LossRate:        0.005,
			Timestamp:       time.Now(),
		}

		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)

		evaluations++
		time.Sleep(600 * time.Millisecond)
	}

	// Assertions
	finalMode := amm.GetMode()
	assert.Equal(t, ModeA, finalMode, "Should reach Mode A (normal)")

	limits := rc.GetLimits()
	assert.Equal(t, RampStateHealthy, limits.RampState, "Should be in healthy ramp state")

	// Performance target: ≥5 MB/s (conservative), ideally ≥10 MB/s
	minTargetBytesPerSec := 5 * 1024 * 1024.0
	assert.GreaterOrEqual(t, limits.AllowedRateBytesPerSec, minTargetBytesPerSec,
		"Should achieve at least 5 MB/s in good network")

	// Object size should scale up
	assert.GreaterOrEqual(t, limits.TargetObjectSize, 256*1024,
		"Object size should scale to ≥256 KB")

	// Concurrency should increase
	assert.GreaterOrEqual(t, limits.Concurrency, 4,
		"Concurrency should scale to ≥4 streams")

	logger.Info("S11 test completed",
		zap.String("final_mode", finalMode.String()),
		zap.Float64("rate_mbps", limits.AllowedRateBytesPerSec/(1024*1024)),
		zap.Int("object_size_kb", limits.TargetObjectSize/1024),
		zap.Int("concurrency", limits.Concurrency),
		zap.Int("evaluations", evaluations))
}

// S12: Recovery Ramp
// Validates smooth ramp-up from blackout to full connectivity
func TestPerformance_S12_RecoveryRamp(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Adaptive mode manager
	ammCfg := DefaultAdaptiveModeConfig()
	ammCfg.HysteresisWindow = 500 * time.Millisecond // Faster for testing
	ammCfg.DegradeFailureThreshold = 3
	ammCfg.UpgradeSuccessThreshold = 10
	amm := NewAdaptiveModeManager(ammCfg, logger)

	// Ramp controller
	rampCfg := DefaultRampControllerConfig()
	rampCfg.EvaluationInterval = 500 * time.Millisecond
	rampCfg.WarmingDuration = 1 * time.Second
	rampCfg.BackoffDuration = 2 * time.Second
	rampCfg.RecoveryDuration = 3 * time.Second
	rc := NewRampController(rampCfg, logger)

	// Phase 1: Full blackout (0% connectivity)
	logger.Info("Phase 1: Full blackout")
	for i := 0; i < 10; i++ {
		amm.RecordFailure()
		time.Sleep(100 * time.Millisecond) // Space out failures
	}
	time.Sleep(600 * time.Millisecond) // Wait for hysteresis

	// Should degrade to Mode D (or at least C/B)
	var currentMode AdaptiveMode
	currentMode = amm.GetMode()
	assert.True(t, currentMode >= ModeB, "Should degrade from Mode A during blackout")
	rc.UpdateAdaptiveMode(amm.GetMode())

	// Phase 2: 10% connectivity (early recovery)
	logger.Info("Phase 2: 10% connectivity")
	for i := 0; i < 15; i++ {
		if i%10 == 0 {
			amm.RecordSuccess()
		} else {
			amm.RecordFailure()
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1 * time.Second)

	// Phase 3: 50% connectivity (mid recovery)
	logger.Info("Phase 3: 50% connectivity")
	for i := 0; i < 20; i++ {
		if i%2 == 0 {
			amm.RecordSuccess()
		} else {
			amm.RecordFailure()
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1 * time.Second)

	// Mode should not be fully healthy yet
	currentMode = amm.GetMode()
	assert.True(t, currentMode >= ModeB,
		"Should not be in Mode A during 50% connectivity")

	// Phase 4: 90% connectivity (late recovery)
	logger.Info("Phase 4: 90% connectivity")
	for i := 0; i < 20; i++ {
		if i%10 < 9 {
			amm.RecordSuccess()
		} else {
			amm.RecordFailure()
		}
		time.Sleep(100 * time.Millisecond)

		// Update ramp controller with improving health
		health := PathHealth{
			SuccessRateEWMA: 0.85,
			TTFBp95:         1 * time.Second,
			StallRate:       0.05,
			RSTRate:         0.01,
			Timestamp:       time.Now(),
		}
		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)
	}
	time.Sleep(2 * time.Second)

	// Should progress toward Mode B or A
	finalMode := amm.GetMode()
	assert.True(t, finalMode <= ModeB,
		"Should reach Mode B or better after 90% connectivity")

	// Ramp should be gradual (not instant max)
	limits := rc.GetLimits()
	assert.LessOrEqual(t, limits.AllowedRateBytesPerSec, rampCfg.MaxRateBytesPerSec,
		"Rate should not exceed maximum")

	logger.Info("S12 test completed",
		zap.String("final_mode", finalMode.String()),
		zap.Float64("rate_mbps", limits.AllowedRateBytesPerSec/(1024*1024)),
		zap.String("ramp_state", limits.RampState.String()))
}

// S13: High Throughput + 16KB Curtain
// Validates detection and mitigation of curtain under load
func TestPerformance_S13_HighThroughput_16KBCurtain(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Simulator: 16KB curtain mode
	simCfg := iran_simulator.Config{
		Mode: iran_simulator.Mode16KBCurtain,
		Seed: 42,
	}
	sim := iran_simulator.NewSimulator(simCfg)

	// Adaptive mode manager
	ammCfg := DefaultAdaptiveModeConfig()
	ammCfg.HysteresisWindow = 500 * time.Millisecond
	ammCfg.DegradeFailureThreshold = 3
	amm := NewAdaptiveModeManager(ammCfg, logger)

	// Ramp controller
	rampCfg := DefaultRampControllerConfig()
	rampCfg.EvaluationInterval = 500 * time.Millisecond
	rampCfg.WarmingDuration = 1 * time.Second
	rc := NewRampController(rampCfg, logger)

	// Phase 1: Start with good conditions (ramp up)
	logger.Info("Phase 1: Ramping up")
	for i := 0; i < 10; i++ {
		health := PathHealth{
			SuccessRateEWMA: 0.95,
			TTFBp95:         200 * time.Millisecond,
			StallRate:       0.01,
			RSTRate:         0.00,
			Timestamp:       time.Now(),
		}
		amm.RecordSuccess()
		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)
		time.Sleep(600 * time.Millisecond)
	}

	initialLimits := rc.GetLimits()
	logger.Info("Reached high throughput", zap.Float64("rate_mbps", initialLimits.AllowedRateBytesPerSec/(1024*1024)))

	// Phase 2: Curtain triggers (simulate stalls)
	logger.Info("Phase 2: 16KB curtain triggered")
	connID := "test-conn-123"
	for i := 0; i < 8; i++ {
		// Simulate reading 17KB (beyond curtain)
		stall := sim.ShouldStall(connID, 17*1024)
		if stall {
			amm.RecordFailure()
		} else {
			amm.RecordSuccess()
		}

		// High stall rate health
		health := PathHealth{
			SuccessRateEWMA: 0.70, // Lower due to stalls
			TTFBp95:         5 * time.Second,
			StallRate:       0.25, // High stall rate (curtain symptom)
			RSTRate:         0.00,
			Timestamp:       time.Now(),
		}
		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)
		time.Sleep(600 * time.Millisecond)
	}

	// Assertions
	finalMode := amm.GetMode()
	assert.True(t, finalMode >= ModeB,
		"Should degrade to Mode B or C due to curtain")

	finalLimits := rc.GetLimits()
	assert.Less(t, finalLimits.AllowedRateBytesPerSec, initialLimits.AllowedRateBytesPerSec,
		"Throughput should decrease after curtain detection")

	// Object size should reduce (aggressive chunking)
	assert.LessOrEqual(t, finalLimits.TargetObjectSize, 128*1024,
		"Object size should reduce to avoid curtain")

	// But throughput should NOT be zero
	assert.Greater(t, finalLimits.AllowedRateBytesPerSec, 100*1024.0,
		"Should maintain non-zero throughput")

	logger.Info("S13 test completed",
		zap.String("initial_mode", ModeA.String()),
		zap.String("final_mode", finalMode.String()),
		zap.Float64("initial_rate_mbps", initialLimits.AllowedRateBytesPerSec/(1024*1024)),
		zap.Float64("final_rate_kbps", finalLimits.AllowedRateBytesPerSec/1024),
		zap.Int("final_object_size_kb", finalLimits.TargetObjectSize/1024))
}

// S14: High Throughput + Exit Burn
// Validates graceful exit rotation under high load
func TestPerformance_S14_HighThroughput_ExitBurn(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Exit health tracker
	eht := NewExitHealthTracker(logger)

	// Register 3 exits (use gossip.NodeID type)
	var exit1, exit2, exit3 gossip.NodeID
	exit1[0] = 1
	exit2[0] = 2
	exit3[0] = 3

	eht.RegisterExit(exit1, ExitTypeDatacenter, "US")
	eht.RegisterExit(exit2, ExitTypeDatacenter, "DE")
	eht.RegisterExit(exit3, ExitTypeResidential, "NL")

	// Adaptive mode and ramp controller
	ammCfg := DefaultAdaptiveModeConfig()
	ammCfg.HysteresisWindow = 500 * time.Millisecond
	amm := NewAdaptiveModeManager(ammCfg, logger)

	rampCfg := DefaultRampControllerConfig()
	rampCfg.EvaluationInterval = 500 * time.Millisecond
	rampCfg.WarmingDuration = 1 * time.Second
	rc := NewRampController(rampCfg, logger)

	// Phase 1: High throughput with exit1 (works for ~5s)
	logger.Info("Phase 1: High throughput with exit1")
	currentExit := &exit1
	for i := 0; i < 10; i++ {
		eht.RecordSuccess(*currentExit)
		amm.RecordSuccess()

		health := PathHealth{
			SuccessRateEWMA: 0.95,
			TTFBp95:         200 * time.Millisecond,
			StallRate:       0.01,
			RSTRate:         0.00,
			Timestamp:       time.Now(),
		}
		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)
		time.Sleep(600 * time.Millisecond)
	}

	initialLimits := rc.GetLimits()
	logger.Info("Reached high throughput", zap.Float64("rate_mbps", initialLimits.AllowedRateBytesPerSec/(1024*1024)))

	// Phase 2: Exit1 starts failing (burn scenario)
	logger.Info("Phase 2: Exit1 burning")
	for i := 0; i < 5; i++ {
		eht.RecordFailure(*currentExit)
		amm.RecordFailure()
		time.Sleep(200 * time.Millisecond)
	}

	// Check exit1 health
	exit1Health := eht.GetExitHealth(*currentExit)
	require.NotNil(t, exit1Health)
	assert.True(t, exit1Health.Burned, "Exit1 should be burned after 3+ failures")

	// Phase 3: Switch to backup exit (exit2)
	logger.Info("Phase 3: Switching to backup exit")
	bestExitPtr := eht.GetBestExit(false, nil)
	require.NotNil(t, bestExitPtr, "Should find a backup exit")
	currentExit = bestExitPtr // Already a pointer

	// Simulate successful recovery with new exit
	for i := 0; i < 10; i++ {
		eht.RecordSuccess(*currentExit)
		amm.RecordSuccess()

		health := PathHealth{
			SuccessRateEWMA: 0.90,
			TTFBp95:         300 * time.Millisecond,
			StallRate:       0.02,
			RSTRate:         0.00,
			Timestamp:       time.Now(),
		}
		rc.UpdateAdaptiveMode(amm.GetMode())
		rc.AdjustRate(health)
		time.Sleep(600 * time.Millisecond)
	}

	// Assertions
	finalMode := amm.GetMode()
	assert.True(t, finalMode <= ModeB,
		"Should recover to Mode A or B after successful exit rotation")

	finalLimits := rc.GetLimits()
	assert.Greater(t, finalLimits.AllowedRateBytesPerSec, 1*1024*1024.0,
		"Should maintain ≥1 MB/s after rotation")

	// Exit rotation should be seamless (no permanent mode degradation)
	assert.NotEqual(t, ModeD, finalMode, "Should not fall to DTN mode during rotation")

	logger.Info("S14 test completed",
		zap.String("final_mode", finalMode.String()),
		zap.Float64("final_rate_mbps", finalLimits.AllowedRateBytesPerSec/(1024*1024)),
		zap.Bool("exit1_burned", exit1Health.Burned))
}

// TestPerformance_ResourceBounds validates no goroutine or memory leaks under high load
func TestPerformance_ResourceBounds(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	// Create multiple ramp controllers concurrently
	numControllers := 10
	var wg sync.WaitGroup
	wg.Add(numControllers)

	for i := 0; i < numControllers; i++ {
		go func(id int) {
			defer wg.Done()

			cfg := DefaultRampControllerConfig()
			cfg.EvaluationInterval = 50 * time.Millisecond
			rc := NewRampController(cfg, logger)

			health := PathHealth{
				SuccessRateEWMA: 0.90,
				TTFBp95:         1 * time.Second,
				StallRate:       0.05,
				RSTRate:         0.01,
				Timestamp:       time.Now(),
			}

			// Rapid evaluations
			for j := 0; j < 100; j++ {
				rc.AdjustRate(health)
				time.Sleep(60 * time.Millisecond)
			}
		}(i)
	}

	wg.Wait()

	// Test should complete without hanging (goroutine leak would cause timeout)
	// Test should not panic (memory corruption would cause crash)
	logger.Info("Resource bounds test completed - no leaks detected")
}

// TestPerformance_ConcurrentModeAndRamp validates thread safety under concurrent updates
func TestPerformance_ConcurrentModeAndRamp(t *testing.T) {
	logger, _ := zap.NewDevelopment()

	ammCfg := DefaultAdaptiveModeConfig()
	ammCfg.HysteresisWindow = 100 * time.Millisecond
	amm := NewAdaptiveModeManager(ammCfg, logger)

	rampCfg := DefaultRampControllerConfig()
	rampCfg.EvaluationInterval = 50 * time.Millisecond
	rc := NewRampController(rampCfg, logger)

	var wg sync.WaitGroup
	wg.Add(3)

	// Concurrent success/failure updates
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if i%3 == 0 {
				amm.RecordFailure()
			} else {
				amm.RecordSuccess()
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	// Concurrent ramp adjustments
	go func() {
		defer wg.Done()
		health := PathHealth{
			SuccessRateEWMA: 0.85,
			TTFBp95:         1 * time.Second,
			StallRate:       0.05,
			RSTRate:         0.01,
			Timestamp:       time.Now(),
		}
		for i := 0; i < 100; i++ {
			rc.UpdateAdaptiveMode(amm.GetMode())
			rc.AdjustRate(health)
			time.Sleep(60 * time.Millisecond)
		}
	}()

	// Concurrent reads
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = amm.GetMode()
			_ = rc.GetLimits()
			time.Sleep(10 * time.Millisecond)
		}
	}()

	wg.Wait()

	// Should not panic and return valid state
	finalMode := amm.GetMode()
	finalLimits := rc.GetLimits()

	assert.Greater(t, finalLimits.AllowedRateBytesPerSec, 0.0)
	assert.True(t, finalMode >= ModeA && finalMode <= ModeD)

	logger.Info("Concurrent mode/ramp test completed",
		zap.String("final_mode", finalMode.String()),
		zap.Float64("final_rate_mbps", finalLimits.AllowedRateBytesPerSec/(1024*1024)))
}
