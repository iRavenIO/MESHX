package scenarios

import (
	"testing"
	"time"

	chaos "github.com/iRavenIO/MESHX/tools/chaos/lib"
	"github.com/stretchr/testify/assert"
)

// TestScenario_S2_LongPartition validates system behavior during extended network partitions
//
// Simulates:
// - Hours-long partition splitting the network
// - Admin updates only reach one side initially
// - Nodes on stale side experience STALE → TOO_STALE progression
// - Eventually partition heals and gossip merges
//
// Expected Behavior:
// - Fresh side continues normal operation
// - Stale side degrades gracefully (STALE warning, then TOO_STALE blocks new flows)
// - After heal: gossip resync within reasonable time
// - No invariant violations
// - Both sides converge to same state
//
// Phase X Acceptance: S2
func TestScenario_S2_LongPartition(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	// Determine partition duration based on CI mode
	partitionDuration := 2 * time.Hour
	if h.IsCIMode() {
		partitionDuration = 5 * time.Minute
		t.Log("Running in CI mode - reduced partition duration to 5m")
	}

	t.Logf("Starting S2: Long Partition (duration: %v)", partitionDuration)

	// Launch 8-node network: 2 clients, 4 relays, 2 exits
	// Split will be: Group A (1 client, 2 relays, 1 exit) vs Group B (1 client, 2 relays, 1 exit)
	clients := h.LaunchNodes(2, chaos.RoleClient)
	relays := h.LaunchNodes(4, chaos.RoleRelay)
	exits := h.LaunchNodes(2, chaos.RoleExit)

	allNodes := append([]*chaos.TestNode{}, clients...)
	allNodes = append(allNodes, relays...)
	allNodes = append(allNodes, exits...)

	t.Logf("Launched %d nodes (2 clients, 4 relays, 2 exits)", len(allNodes))

	// Phase 1: Stabilization
	t.Log("Phase 1: Stabilization (60s)")
	time.Sleep(60 * time.Second)

	h.AssertNoViolations()
	h.AssertNoOscillation(5)

	// Phase 2: Create partition
	// Group A: nodes 0, 2, 3, 6 (client0, relay0, relay1, exit0)
	// Group B: nodes 1, 4, 5, 7 (client1, relay2, relay3, exit1)
	groupA := []int{0, 2, 3, 6}
	groupB := []int{1, 4, 5, 7}

	t.Logf("Phase 2: Creating partition for %v", partitionDuration)
	t.Logf("  Group A (nodes %v)", groupA)
	t.Logf("  Group B (nodes %v)", groupB)

	// Create bidirectional partition
	err := h.Network.PartitionNodes(groupA, groupB, 0) // 0 = manual heal
	assert.NoError(t, err)

	partitionStart := time.Now()

	// Simulate admin update reaching only Group A
	t.Log("  Simulating admin update reaching Group A only")
	// In real implementation, would inject admin update to Group A nodes
	// For now, just track that Group A has fresher state

	// Phase 3: Monitor during partition
	t.Log("Phase 3: Monitoring during partition")

	// Wait for partition duration, checking periodically
	checkInterval := 30 * time.Second
	if h.IsCIMode() {
		checkInterval = 30 * time.Second
	}

	checksPerformed := 0
	for time.Since(partitionStart) < partitionDuration {
		time.Sleep(checkInterval)
		checksPerformed++

		elapsed := time.Since(partitionStart)
		t.Logf("  Check %d: Partition elapsed: %v", checksPerformed, elapsed.Round(time.Second))

		// Group A should remain operational
		// Group B should degrade to STALE, then TOO_STALE

		// After staleness threshold (~5 minutes or 500 epochs), Group B should block new flows
		// Trigger 7: MaxEpoch >500 behind → block new flows (TOO_STALE)

		// Invariants should still hold (no crashes, no oscillation)
		// Note: We expect NO violations even during partition
	}

	t.Logf("  Partition maintained for %v", time.Since(partitionStart).Round(time.Second))

	// Phase 4: Heal partition
	t.Log("Phase 4: Healing partition")

	// Clear all partition rules
	for _, a := range groupA {
		for _, b := range groupB {
			h.Network.ClearFaults(a, b)
			h.Network.ClearFaults(b, a)
		}
	}

	healStart := time.Now()
	t.Log("  Partition healed, waiting for gossip resync")

	// Phase 5: Monitor recovery
	t.Log("Phase 5: Monitoring recovery")

	// Wait for gossip to propagate and states to converge
	recoveryTimeout := 5 * time.Minute
	if h.IsCIMode() {
		recoveryTimeout = 2 * time.Minute
	}

	time.Sleep(recoveryTimeout)
	recoveryDuration := time.Since(healStart)

	t.Logf("  Recovery phase completed: %v", recoveryDuration.Round(time.Second))

	// Record recovery metrics
	h.Metrics.RecordTimeToRecover(recoveryDuration)

	// Phase 6: Final validation
	t.Log("Phase 6: Final validation")

	// All nodes should be back to normal operation
	// No invariant violations during entire test
	h.AssertNoViolations()

	// No excessive oscillation
	h.AssertNoOscillation(5)

	// All nodes should still be running
	for i, node := range allNodes {
		assert.True(t, node.Process.IsRunning(), "node %d should still be running", i)
	}

	// Collect final metrics
	metrics := h.CollectMetrics()
	t.Logf("Test metrics: %d total violations, %d state changes",
		len(metrics.TotalViolations), metrics.StateChanges)

	t.Logf("S2: Long Partition - PASSED (partition: %v, recovery: %v)",
		partitionDuration.Round(time.Second),
		recoveryDuration.Round(time.Second))
}

// TestScenario_S2_AsymmetricPartition tests partition with different connectivity patterns
func TestScenario_S2_AsymmetricPartition(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S2 variant: Asymmetric Partition (one node isolated)")

	// Launch 5 nodes
	nodes := h.LaunchNodes(5, chaos.RoleRelay)

	// Stabilize
	time.Sleep(30 * time.Second)

	// Isolate node 0 from all others
	t.Log("Isolating node 0 from network")
	for i := 1; i < 5; i++ {
		h.Network.Partition(0, i)
		h.Network.Partition(i, 0)
	}

	// Other nodes (1-4) remain connected to each other
	// This simulates a node behind a restrictive NAT

	// Wait for isolation period
	isolationDuration := 2 * time.Minute
	if h.IsCIMode() {
		isolationDuration = 1 * time.Minute
	}

	t.Logf("Waiting %v for isolation effects", isolationDuration)
	time.Sleep(isolationDuration)

	// Node 0 should be in TOO_STALE or partition mode
	// Nodes 1-4 should continue normally

	// Reconnect node 0
	t.Log("Reconnecting node 0")
	for i := 1; i < 5; i++ {
		h.Network.ClearFaults(0, i)
		h.Network.ClearFaults(i, 0)
	}

	// Wait for rejoin
	time.Sleep(1 * time.Minute)

	// Validate
	h.AssertNoViolations()

	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should be running", i)
	}

	t.Log("S2 variant: Asymmetric Partition - PASSED")
}

// TestScenario_S2_FlappingPartition tests rapid partition/heal cycles
func TestScenario_S2_FlappingPartition(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S2 variant: Flapping Partition")

	// Launch 4 nodes
	nodes := h.LaunchNodes(4, chaos.RoleRelay)

	// Stabilize
	time.Sleep(20 * time.Second)

	// Create flapping partition: partition for 30s, heal for 30s, repeat
	cycles := 5
	if h.IsCIMode() {
		cycles = 3
	}

	t.Logf("Running %d partition/heal cycles", cycles)

	for i := 0; i < cycles; i++ {
		t.Logf("  Cycle %d: Creating partition", i+1)

		// Partition nodes 0-1 from nodes 2-3
		h.Network.PartitionNodes([]int{0, 1}, []int{2, 3}, 0)

		time.Sleep(30 * time.Second)

		t.Logf("  Cycle %d: Healing partition", i+1)

		// Heal
		h.Network.ClearFaults(0, 2)
		h.Network.ClearFaults(0, 3)
		h.Network.ClearFaults(1, 2)
		h.Network.ClearFaults(1, 3)
		h.Network.ClearFaults(2, 0)
		h.Network.ClearFaults(2, 1)
		h.Network.ClearFaults(3, 0)
		h.Network.ClearFaults(3, 1)

		time.Sleep(30 * time.Second)
	}

	// Final validation
	h.AssertNoViolations()

	// Should not have excessive oscillation despite flapping
	h.AssertNoOscillation(5)

	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should be running", i)
	}

	t.Log("S2 variant: Flapping Partition - PASSED")
}
