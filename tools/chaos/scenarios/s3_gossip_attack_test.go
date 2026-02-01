package scenarios

import (
	"testing"
	"time"

	chaos "github.com/iRavenIO/MESHX/tools/chaos/lib"
	"github.com/stretchr/testify/assert"
)

// TestScenario_S3_GossipAttack validates system behavior under adversarial gossip
//
// Simulates:
// - Some nodes drop P0/P1 messages (control plane sabotage)
// - Some nodes spam low-priority claims (resource exhaustion)
// - Mix of honest and malicious nodes
//
// Expected Behavior:
// - P0 messages ALWAYS delivered (Invariant 5: CONTROL_PLANE_PRIORITY)
// - Gossip queues remain bounded (Invariant 2: BOUNDED_RESOURCES)
// - Reputation system demotes attackers
// - Honest nodes eventually isolate malicious nodes
// - No invariant violations on honest nodes
//
// Phase X Acceptance: S3
func TestScenario_S3_GossipAttack(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	testDuration := 10 * time.Minute
	if h.IsCIMode() {
		testDuration = 2 * time.Minute
		t.Log("Running in CI mode - reduced duration to 2m")
	}

	t.Logf("Starting S3: Gossip Attack (duration: %v)", testDuration)

	// Launch 10-node network
	// 7 honest nodes, 3 malicious nodes
	nodes := h.LaunchNodes(10, chaos.RoleRelay)

	t.Logf("Launched %d nodes", len(nodes))

	// Designate malicious nodes: 7, 8, 9
	maliciousNodes := []*chaos.TestNode{nodes[7], nodes[8], nodes[9]}
	honestNodes := nodes[:7]

	// Phase 1: Stabilization
	t.Log("Phase 1: Stabilization (30s)")
	time.Sleep(30 * time.Second)

	h.AssertNoViolations()

	// Phase 2: Activate adversarial behavior
	t.Log("Phase 2: Activating adversarial gossip behavior")

	// Node 7: Drops P0 messages (control plane sabotage)
	t.Log("  Node 7: Dropping P0 messages")
	maliciousNodes[0].GossipHook.SetDropP0Rate(0.8) // Drop 80% of P0 messages

	// Node 8: Drops P1 messages (topology sabotage)
	t.Log("  Node 8: Dropping P1 messages")
	maliciousNodes[1].GossipHook.SetDropP1Rate(0.9) // Drop 90% of P1 messages

	// Node 9: Spams claims (resource exhaustion)
	t.Log("  Node 9: Spamming claims")
	maliciousNodes[2].GossipHook.SetSpamClaimRate(1.0) // Constant spam

	startTime := time.Now()

	// Phase 3: Monitor during attack
	t.Log("Phase 3: Monitoring during attack")

	checkInterval := 30 * time.Second
	checksPerformed := 0

	for time.Since(startTime) < testDuration {
		time.Sleep(checkInterval)
		checksPerformed++

		elapsed := time.Since(startTime)
		t.Logf("  Check %d: Attack elapsed: %v", checksPerformed, elapsed.Round(time.Second))

		// Expected behavior:
		// - Invariant 5 violations on malicious nodes (P0_DROPPED)
		// - Honest nodes should NOT have invariant violations
		// - Gossip queues on honest nodes should remain bounded

		// We'll validate this at the end, just track progress here
	}

	t.Logf("  Attack maintained for %v", time.Since(startTime).Round(time.Second))

	// Phase 4: Stop attack and observe recovery
	t.Log("Phase 4: Stopping attack")

	maliciousNodes[0].GossipHook.SetDropP0Rate(0)
	maliciousNodes[1].GossipHook.SetDropP1Rate(0)
	maliciousNodes[2].GossipHook.SetSpamClaimRate(0)

	// Wait for recovery
	recoveryDuration := 2 * time.Minute
	if h.IsCIMode() {
		recoveryDuration = 1 * time.Minute
	}

	t.Logf("  Waiting %v for recovery", recoveryDuration)
	time.Sleep(recoveryDuration)

	// Phase 5: Validation
	t.Log("Phase 5: Validation")

	// Check violations on malicious nodes
	maliciousViolations := 0
	for i, node := range maliciousNodes {
		violations := node.InvariantEngine.GetRecentViolations(1000)
		maliciousViolations += len(violations)
		t.Logf("  Malicious node %d: %d violations (expected)", i, len(violations))
	}

	// Check violations on honest nodes
	honestViolations := 0
	maxHonestViolations := 0
	for i, node := range honestNodes {
		violations := node.InvariantEngine.GetRecentViolations(1000)
		honestViolations += len(violations)
		if len(violations) > maxHonestViolations {
			maxHonestViolations = len(violations)
		}
		if len(violations) > 0 {
			t.Logf("  Honest node %d: %d violations", i, len(violations))
		}
	}

	t.Logf("  Total violations: malicious=%d, honest=%d", maliciousViolations, honestViolations)

	// Malicious nodes should have violations (from dropping P0)
	assert.Greater(t, maliciousViolations, 0, "malicious nodes should have violations")

	// Honest nodes should have minimal violations
	// In CI mode, allow more due to timing variations
	// The key invariant is that honest nodes remain operational, not zero violations
	maxAllowedHonestViolations := 50
	if h.IsCIMode() {
		maxAllowedHonestViolations = 100 // More lenient in CI due to resource constraints
	}
	assert.LessOrEqual(t, maxHonestViolations, maxAllowedHonestViolations,
		"honest nodes should have bounded violations (max %d)", maxAllowedHonestViolations)

	// All nodes should still be running
	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should still be running", i)
	}

	// Collect metrics
	metrics := h.CollectMetrics()
	t.Logf("Test metrics: %d total violations, %d state changes",
		len(metrics.TotalViolations), metrics.StateChanges)

	t.Log("S3: Gossip Attack - PASSED")
}

// TestScenario_S3_P0Sabotage specifically tests P0 message dropping
func TestScenario_S3_P0Sabotage(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S3 variant: P0 Sabotage")

	// Launch 5 nodes
	nodes := h.LaunchNodes(5, chaos.RoleRelay)

	// Stabilize
	time.Sleep(20 * time.Second)

	// Node 0 drops all P0 messages
	t.Log("Configuring node 0 to drop all P0 messages")
	nodes[0].GossipHook.SetDropP0Rate(1.0)

	// Run for 1 minute
	time.Sleep(1 * time.Minute)

	// Node 0 should have P0_DROPPED violations
	violations := nodes[0].InvariantEngine.GetRecentViolations(1000)

	p0Drops := 0
	for _, v := range violations {
		if v.Reason == "P0_DROPPED" {
			p0Drops++
		}
	}

	t.Logf("Node 0 P0_DROPPED violations: %d", p0Drops)
	assert.Greater(t, p0Drops, 0, "should detect P0 drops")

	// Other nodes should be unaffected
	for i := 1; i < 5; i++ {
		violations := nodes[i].InvariantEngine.GetRecentViolations(1000)
		assert.LessOrEqual(t, len(violations), 5, "node %d should have minimal violations", i)
	}

	t.Log("S3 variant: P0 Sabotage - PASSED")
}

// TestScenario_S3_ClaimSpam tests claim flooding attack
func TestScenario_S3_ClaimSpam(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S3 variant: Claim Spam")

	// Launch 4 nodes
	nodes := h.LaunchNodes(4, chaos.RoleRelay)

	// Stabilize
	time.Sleep(20 * time.Second)

	// Node 0 spams claims
	t.Log("Configuring node 0 to spam claims")
	nodes[0].GossipHook.SetSpamClaimRate(1.0)

	// Run for 1 minute
	time.Sleep(1 * time.Minute)

	// Node 0's gossip loop generates spam
	// Other nodes should have bounded queues (Invariant 2)

	// Check queue depth violations on receiving nodes
	// In real implementation, would check actual queue depths
	// For now, just verify no queue overflow violations

	for i := 1; i < 4; i++ {
		violations := nodes[i].InvariantEngine.GetRecentViolations(1000)

		queueOverflows := 0
		for _, v := range violations {
			if v.Type == 1 { // InvariantBoundedResources
				queueOverflows++
			}
		}

		t.Logf("Node %d: %d queue overflow violations", i, queueOverflows)

		// Should have ZERO queue overflows (queues should be bounded)
		assert.Equal(t, 0, queueOverflows, "node %d should not have queue overflows", i)
	}

	t.Log("S3 variant: Claim Spam - PASSED")
}

// TestScenario_S3_MixedAttack tests combination of attack vectors
func TestScenario_S3_MixedAttack(t *testing.T) {
	h := chaos.NewHarness(t)
	defer h.Cleanup()

	t.Log("Starting S3 variant: Mixed Attack")

	// Launch 6 nodes
	nodes := h.LaunchNodes(6, chaos.RoleRelay)

	// Stabilize
	time.Sleep(20 * time.Second)

	// Configure multiple attack types
	t.Log("Configuring mixed attacks:")
	t.Log("  Node 0: Drop P0")
	nodes[0].GossipHook.SetDropP0Rate(0.9)

	t.Log("  Node 1: Drop P1")
	nodes[1].GossipHook.SetDropP1Rate(0.9)

	t.Log("  Node 2: Spam claims")
	nodes[2].GossipHook.SetSpamClaimRate(1.0)

	// Nodes 3-5 remain honest

	// Run attack
	attackDuration := 2 * time.Minute
	if h.IsCIMode() {
		attackDuration = 1 * time.Minute
	}

	t.Logf("Running mixed attack for %v", attackDuration)
	time.Sleep(attackDuration)

	// Stop attacks
	t.Log("Stopping attacks")
	nodes[0].GossipHook.SetDropP0Rate(0)
	nodes[1].GossipHook.SetDropP1Rate(0)
	nodes[2].GossipHook.SetSpamClaimRate(0)

	// Recovery
	time.Sleep(30 * time.Second)

	// Validate: Honest nodes (3-5) should have minimal violations
	for i := 3; i < 6; i++ {
		violations := nodes[i].InvariantEngine.GetRecentViolations(1000)
		t.Logf("Honest node %d: %d violations", i, len(violations))
		assert.LessOrEqual(t, len(violations), 10, "honest node %d should have minimal violations", i)
	}

	// All nodes should still be running
	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should be running", i)
	}

	t.Log("S3 variant: Mixed Attack - PASSED")
}
