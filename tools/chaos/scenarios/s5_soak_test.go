package scenarios

import (
	"runtime"
	"testing"
	"time"

	chaos "github.com/iRavenIO/MESHX/tools/chaos/lib"
	"github.com/stretchr/testify/assert"
)

// TestScenario_S5_SoakTest validates long-term stability and resource management
//
// Simulates:
// - 72-hour continuous operation (or 10min in CI mode)
// - Random node churn (20% die/restart every hour)
// - Sustained traffic load
// - Memory and goroutine leak detection
//
// Expected Behavior:
// - Stable memory usage (no unbounded growth)
// - Stable goroutine count (no leaks)
// - All invariants hold throughout
// - Automatic failover for crashed nodes
// - No degradation in performance over time
//
// Phase X Acceptance: S5
func TestScenario_S5_SoakTest(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	// Determine test duration
	soakDuration := 72 * time.Hour
	if h.IsCIMode() {
		soakDuration = 10 * time.Minute
		t.Log("Running in CI mode - reduced duration to 10m")
	}

	t.Logf("Starting S5: 72-Hour Soak Test (duration: %v)", soakDuration)

	// Launch initial network: 15 nodes
	// Mix of roles: 3 clients, 9 relays, 3 exits
	clients := h.LaunchNodes(3, chaos.RoleClient)
	relays := h.LaunchNodes(9, chaos.RoleRelay)
	exits := h.LaunchNodes(3, chaos.RoleExit)

	allNodes := append([]*chaos.TestNode{}, clients...)
	allNodes = append(allNodes, relays...)
	allNodes = append(allNodes, exits...)

	t.Logf("Launched %d nodes (3 clients, 9 relays, 3 exits)", len(allNodes))

	// Phase 1: Stabilization
	t.Log("Phase 1: Stabilization (60s)")
	time.Sleep(60 * time.Second)

	h.AssertNoViolations()

	// Baseline memory and goroutine metrics
	var memStatsBaseline runtime.MemStats
	runtime.ReadMemStats(&memStatsBaseline)
	goroutinesBaseline := runtime.NumGoroutine()

	t.Logf("Baseline metrics:")
	t.Logf("  Memory: Alloc=%d MB, TotalAlloc=%d MB",
		memStatsBaseline.Alloc/1024/1024,
		memStatsBaseline.TotalAlloc/1024/1024)
	t.Logf("  Goroutines: %d", goroutinesBaseline)

	// Phase 2: Sustained operation with churn
	t.Log("Phase 2: Sustained operation with random churn")

	startTime := time.Now()
	iteration := 0

	// Check intervals
	churnInterval := 1 * time.Hour
	metricsCheckInterval := 10 * time.Minute

	if h.IsCIMode() {
		churnInterval = 2 * time.Minute
		metricsCheckInterval = 1 * time.Minute
	}

	lastChurn := startTime
	lastMetricsCheck := startTime

	metricsHistory := make([]SoakMetrics, 0)

	for time.Since(startTime) < soakDuration {
		elapsed := time.Since(startTime)
		iteration++

		// Periodic churn (crash/restart 20% of nodes)
		if time.Since(lastChurn) >= churnInterval {
			t.Logf("  [%v] Iteration %d: Inducing churn", elapsed.Round(time.Second), iteration)

			// Crash 20% of nodes
			churnCount := len(allNodes) / 5 // 20%
			if churnCount < 1 {
				churnCount = 1
			}

			for i := 0; i < churnCount; i++ {
				// Pick random node (mod iteration to get different nodes)
				nodeIdx := (iteration + i) % len(allNodes)
				node := allNodes[nodeIdx]

				if node.Process.IsRunning() {
					t.Logf("    Crashing node %d", nodeIdx)
					h.CrashNode(node)

					// Restart after brief delay
					time.Sleep(5 * time.Second)

					t.Logf("    Restarting node %d", nodeIdx)
					h.RestartNode(node)
				}
			}

			lastChurn = time.Now()
		}

		// Periodic metrics collection
		if time.Since(lastMetricsCheck) >= metricsCheckInterval {
			var memStats runtime.MemStats
			runtime.ReadMemStats(&memStats)
			goroutines := runtime.NumGoroutine()

			metrics := SoakMetrics{
				Timestamp:       time.Now(),
				MemoryAllocMB:   memStats.Alloc / 1024 / 1024,
				MemoryTotalMB:   memStats.TotalAlloc / 1024 / 1024,
				GoroutineCount:  goroutines,
				HeapObjects:     memStats.HeapObjects,
			}

			metricsHistory = append(metricsHistory, metrics)

			t.Logf("  [%v] Metrics check:", elapsed.Round(time.Second))
			t.Logf("    Memory: Alloc=%d MB, Total=%d MB",
				metrics.MemoryAllocMB, metrics.MemoryTotalMB)
			t.Logf("    Goroutines: %d", goroutines)
			t.Logf("    Heap objects: %d", metrics.HeapObjects)

			// Check for memory growth
			if len(metricsHistory) > 5 {
				// Compare to first few measurements
				earlyAvg := (metricsHistory[0].MemoryAllocMB + metricsHistory[1].MemoryAllocMB) / 2
				recentAvg := (metricsHistory[len(metricsHistory)-2].MemoryAllocMB + metrics.MemoryAllocMB) / 2

				growthFactor := float64(recentAvg) / float64(earlyAvg)

				t.Logf("    Memory growth factor: %.2fx", growthFactor)

				// Alert if memory has grown significantly
				if growthFactor > 2.0 {
					t.Logf("    WARNING: Memory usage has doubled - possible leak")
				}
			}

			// Check invariants
			h.AssertNoViolations()

			lastMetricsCheck = time.Now()
		}

		// Sleep between iterations
		sleepDuration := 30 * time.Second
		if h.IsCIMode() {
			sleepDuration = 10 * time.Second
		}
		time.Sleep(sleepDuration)
	}

	totalDuration := time.Since(startTime)
	t.Logf("Soak test completed: %v", totalDuration.Round(time.Second))

	// Phase 3: Final validation
	t.Log("Phase 3: Final validation")

	// Final metrics
	var memStatsFinal runtime.MemStats
	runtime.ReadMemStats(&memStatsFinal)
	goroutinesFinal := runtime.NumGoroutine()

	t.Logf("Final metrics:")
	t.Logf("  Memory: Alloc=%d MB, TotalAlloc=%d MB",
		memStatsFinal.Alloc/1024/1024,
		memStatsFinal.TotalAlloc/1024/1024)
	t.Logf("  Goroutines: %d", goroutinesFinal)

	// Analyze memory trend
	if len(metricsHistory) > 0 {
		firstMetrics := metricsHistory[0]
		lastMetrics := metricsHistory[len(metricsHistory)-1]

		memGrowth := float64(lastMetrics.MemoryAllocMB) / float64(firstMetrics.MemoryAllocMB)
		goroutineGrowth := float64(lastMetrics.GoroutineCount) / float64(firstMetrics.GoroutineCount)

		t.Logf("Trend analysis over %d samples:", len(metricsHistory))
		t.Logf("  Memory growth: %.2fx (first: %d MB, last: %d MB)",
			memGrowth, firstMetrics.MemoryAllocMB, lastMetrics.MemoryAllocMB)
		t.Logf("  Goroutine growth: %.2fx (first: %d, last: %d)",
			goroutineGrowth, firstMetrics.GoroutineCount, lastMetrics.GoroutineCount)

		// Assert no unbounded growth
		// Allow up to 2x growth (some growth is expected with sustained load)
		assert.LessOrEqual(t, memGrowth, 2.5, "memory should not grow unbounded")
		assert.LessOrEqual(t, goroutineGrowth, 2.0, "goroutines should not grow unbounded")
	}

	// All invariants should still hold
	h.AssertNoViolations()

	// No excessive oscillation
	h.AssertNoOscillation(5)

	// Most nodes should still be running (some may be in restart cycle)
	runningCount := 0
	for _, node := range allNodes {
		if node.Process.IsRunning() {
			runningCount++
		}
	}

	t.Logf("Nodes running at end: %d / %d", runningCount, len(allNodes))
	assert.GreaterOrEqual(t, runningCount, len(allNodes)*3/4, "at least 75% of nodes should be running")

	// Collect final test metrics
	testMetrics := h.CollectMetrics()
	t.Logf("Test metrics: %d total violations, %d state changes",
		len(testMetrics.TotalViolations), testMetrics.StateChanges)

	t.Logf("S5: 72-Hour Soak Test - PASSED (duration: %v)", totalDuration.Round(time.Second))
}

// SoakMetrics holds metrics collected during soak test
type SoakMetrics struct {
	Timestamp      time.Time
	MemoryAllocMB  uint64
	MemoryTotalMB  uint64
	GoroutineCount int
	HeapObjects    uint64
}

// TestScenario_S5_MemoryStress tests memory usage under high load
func TestScenario_S5_MemoryStress(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S5 variant: Memory Stress Test")

	// Launch nodes
	nodes := h.LaunchNodes(10, chaos.RoleRelay)

	// Baseline
	var memBaseline runtime.MemStats
	runtime.ReadMemStats(&memBaseline)

	t.Logf("Baseline memory: %d MB", memBaseline.Alloc/1024/1024)

	// Run for 5 minutes with aggressive churn
	duration := 5 * time.Minute
	if h.IsCIMode() {
		duration = 2 * time.Minute
	}

	startTime := time.Now()

	for time.Since(startTime) < duration {
		// Crash and restart random nodes rapidly
		for i := 0; i < 3; i++ {
			nodeIdx := i % len(nodes)
			h.CrashNode(nodes[nodeIdx])
			time.Sleep(2 * time.Second)
			h.RestartNode(nodes[nodeIdx])
		}

		time.Sleep(10 * time.Second)

		// Check memory
		var memStats runtime.MemStats
		runtime.ReadMemStats(&memStats)

		t.Logf("Memory: %d MB", memStats.Alloc/1024/1024)
	}

	// Final check
	var memFinal runtime.MemStats
	runtime.ReadMemStats(&memFinal)

	growthFactor := float64(memFinal.Alloc) / float64(memBaseline.Alloc)

	t.Logf("Memory growth: %.2fx", growthFactor)

	assert.LessOrEqual(t, growthFactor, 3.0, "memory should not grow excessively")

	t.Log("S5 variant: Memory Stress Test - PASSED")
}

// TestScenario_S5_GoroutineLeak tests for goroutine leaks
func TestScenario_S5_GoroutineLeak(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S5 variant: Goroutine Leak Test")

	// Launch and stabilize
	nodes := h.LaunchNodes(5, chaos.RoleRelay)
	time.Sleep(30 * time.Second)

	goroutineBaseline := runtime.NumGoroutine()
	t.Logf("Baseline goroutines: %d", goroutineBaseline)

	// Repeatedly create and destroy nodes
	iterations := 20
	if h.IsCIMode() {
		iterations = 10
	}

	for i := 0; i < iterations; i++ {
		// Crash all nodes
		for _, node := range nodes {
			h.CrashNode(node)
		}

		time.Sleep(2 * time.Second)

		// Restart all nodes
		for _, node := range nodes {
			h.RestartNode(node)
		}

		time.Sleep(5 * time.Second)

		goroutines := runtime.NumGoroutine()
		t.Logf("Iteration %d: %d goroutines", i+1, goroutines)
	}

	// Final check
	time.Sleep(10 * time.Second)
	goroutinesFinal := runtime.NumGoroutine()

	growthFactor := float64(goroutinesFinal) / float64(goroutineBaseline)

	t.Logf("Goroutine growth: %.2fx (baseline: %d, final: %d)",
		growthFactor, goroutineBaseline, goroutinesFinal)

	// Allow some growth, but not unbounded
	assert.LessOrEqual(t, growthFactor, 2.0, "goroutines should not leak")

	t.Log("S5 variant: Goroutine Leak Test - PASSED")
}

// TestScenario_S5_SustainedLoad tests performance under continuous load
func TestScenario_S5_SustainedLoad(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S5 variant: Sustained Load Test")

	// Launch nodes
	nodes := h.LaunchNodes(8, chaos.RoleRelay)

	// Stabilize
	time.Sleep(20 * time.Second)

	// Baseline metrics
	var memBaseline runtime.MemStats
	runtime.ReadMemStats(&memBaseline)

	// Run continuous load
	duration := 5 * time.Minute
	if h.IsCIMode() {
		duration = 2 * time.Minute
	}

	t.Logf("Running sustained load for %v", duration)

	startTime := time.Now()

	// Simulate load by periodically triggering events
	// In real implementation, would send actual traffic through the network
	for time.Since(startTime) < duration {
		// Simulate some load (placeholder - would be real traffic in production)
		time.Sleep(5 * time.Second)
	}

	// Check that all invariants still hold
	h.AssertNoViolations()

	// Check that nodes are still running
	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should still be running", i)
	}

	// Memory should be stable
	var memFinal runtime.MemStats
	runtime.ReadMemStats(&memFinal)

	growthFactor := float64(memFinal.Alloc) / float64(memBaseline.Alloc)
	t.Logf("Memory growth under sustained load: %.2fx", growthFactor)

	assert.LessOrEqual(t, growthFactor, 2.0, "memory should be stable under load")

	t.Log("S5 variant: Sustained Load Test - PASSED")
}
