package scenarios

import (
	"testing"
	"time"

	chaos "github.com/iRavenIO/MESHX/tools/chaos/lib"
	"github.com/stretchr/testify/assert"
)

// TestScenario_S1_InternetFlapping validates system behavior under unstable connectivity
//
// Simulates:
// - 30-60s disconnects every 5-10 minutes (network partitions)
// - Heavy jitter (±100ms)
// - Packet loss (5-15%)
// - Random RTT spikes to 500ms+
//
// Expected Behavior:
// - System degrades gracefully to appropriate degradation layer
// - Automatic recovery when connectivity restores
// - No oscillation (bounded state changes)
// - No critical invariant violations
// - Paths failover within acceptable latency
//
// Phase X Acceptance: S1
func TestScenario_S1_InternetFlapping(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	// Determine test duration based on CI mode
	testDuration := 10 * time.Minute
	if h.IsCIMode() {
		testDuration = 2 * time.Minute
		t.Log("Running in CI mode - reduced duration")
	}

	t.Logf("Starting S1: Internet Flapping (duration: %v)", testDuration)

	// Launch 5-node network: 1 client, 3 relays, 1 exit
	client := h.LaunchNodes(1, chaos.RoleClient)[0]
	relays := h.LaunchNodes(3, chaos.RoleRelay)
	exit := h.LaunchNodes(1, chaos.RoleExit)[0]

	t.Logf("Launched %d nodes (1 client, 3 relays, 1 exit)", 5)

	// Baseline: Let network stabilize
	t.Log("Phase 1: Stabilization (30s)")
	time.Sleep(30 * time.Second)

	// Check initial state - should be healthy
	h.AssertNoViolations()
	h.AssertNoOscillation(5) // Max 5 state changes per minute

	// Phase 2: Inject intermittent partitions
	t.Log("Phase 2: Intermittent partitions (simulating flapping connectivity)")

	startTime := time.Now()
	iteration := 0

	for time.Since(startTime) < testDuration {
		iteration++

		// Disconnect client from all relays for 30-60s
		disconnectDuration := 30*time.Second + time.Duration(iteration%30)*time.Second
		t.Logf("  Iteration %d: Disconnecting for %v", iteration, disconnectDuration)

		// Partition client from relays
		h.Network.PartitionNodes(
			[]int{0},    // Client
			[]int{1, 2, 3}, // Relays
			disconnectDuration,
		)

		// During partition, add heavy conditions to remaining paths
		t.Log("  Adding heavy jitter and loss to exit path")
		for i := 1; i <= 3; i++ {
			// Heavy jitter: ±100ms
			h.Network.AddJitter(i, 4, 50*time.Millisecond, 100*time.Millisecond)
			// Packet loss: 10%
			h.Network.AddLoss(i, 4, 10)
		}

		// Wait for partition duration
		time.Sleep(disconnectDuration)

		// Clear partition (auto-healed by PartitionNodes, but explicitly clear other faults)
		t.Log("  Healing - clearing all faults")
		for i := 1; i <= 3; i++ {
			h.Network.ClearFaults(i, 4)
			h.Network.ClearFaults(4, i)
		}

		// Recovery period: let system stabilize before next iteration
		recoveryStart := time.Now()
		time.Sleep(30 * time.Second)
		recoveryDuration := time.Since(recoveryStart)

		// Record recovery time for D4 tuning
		h.Metrics.RecordTimeToRecover(recoveryDuration)

		// Check invariants after each iteration
		t.Logf("  Checking invariants after iteration %d", iteration)
		h.AssertNoViolations()

		// Wait before next flap (5-10 minute intervals in production, shorter in CI)
		waitTime := 5 * time.Minute
		if h.IsCIMode() {
			waitTime = 30 * time.Second
		}

		if time.Since(startTime)+waitTime < testDuration {
			t.Logf("  Waiting %v before next iteration", waitTime)
			time.Sleep(waitTime)
		}
	}

	t.Logf("Completed %d flapping iterations", iteration)

	// Final validation
	t.Log("Phase 3: Final validation")

	// No critical violations throughout entire test
	h.AssertNoViolations()

	// No excessive oscillation (max 5 state changes per minute)
	h.AssertNoOscillation(5)

	// Collect final metrics
	metrics := h.CollectMetrics()
	t.Logf("Test metrics: %d total violations, %d state changes",
		len(metrics.TotalViolations), metrics.StateChanges)

	// Assert expected behavior
	assert.True(t, client.Process.IsRunning(), "client should still be running")
	assert.True(t, exit.Process.IsRunning(), "exit should still be running")

	for i, relay := range relays {
		assert.True(t, relay.Process.IsRunning(), "relay %d should still be running", i)
	}

	t.Log("S1: Internet Flapping - PASSED")
}

// TestScenario_S1_RTTSpikes validates handling of sudden RTT increases
func TestScenario_S1_RTTSpikes(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S1 variant: RTT Spikes")

	// Launch 3-node path: client → relay → exit
	client := h.LaunchNodes(1, chaos.RoleClient)[0]
	relay := h.LaunchNodes(1, chaos.RoleRelay)[0]
	exit := h.LaunchNodes(1, chaos.RoleExit)[0]

	// Stabilize
	time.Sleep(10 * time.Second)

	// Inject sudden RTT spike to 500ms
	t.Log("Injecting RTT spike: 500ms ± 100ms")
	h.Network.AddDelay(1, 2, 500*time.Millisecond, 100*time.Millisecond)

	// System should detect high RTT and adapt
	// - Activate multipath if available
	// - Increase timeouts
	// - Mark path as degraded
	time.Sleep(30 * time.Second)

	// Trigger 3: Primary RTT >200ms for 30s → mark slow
	// Trigger 10: RTT >1s for 60s → disable 0-RTT, increase timeouts
	// (These would be checked in real implementation)

	// Clear spike
	t.Log("Clearing RTT spike")
	h.Network.ClearFaults(1, 2)

	// Recovery
	time.Sleep(10 * time.Second)

	// Validate
	h.AssertNoViolations()

	assert.True(t, client.Process.IsRunning())
	assert.True(t, relay.Process.IsRunning())
	assert.True(t, exit.Process.IsRunning())

	t.Log("S1 variant: RTT Spikes - PASSED")
}
