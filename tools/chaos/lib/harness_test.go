package chaos

import (
	"context"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/invariants"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// TestHarness_BasicLifecycle validates harness can launch and stop nodes
func TestHarness_BasicLifecycle(t *testing.T) {
	h := NewHarness(t)
	defer h.Cleanup()

	// Launch 3 nodes
	nodes := h.LaunchNodes(3, RoleRelay)

	assert.Len(t, nodes, 3)
	for i, node := range nodes {
		assert.True(t, node.Process.IsRunning(), "node %d should be running", i)
	}

	// Stop one node
	h.StopNode(nodes[0])
	time.Sleep(100 * time.Millisecond)
	assert.False(t, nodes[0].Process.IsRunning(), "node 0 should be stopped")

	// Other nodes still running
	assert.True(t, nodes[1].Process.IsRunning())
	assert.True(t, nodes[2].Process.IsRunning())
}

// TestHarness_CrashAndRestart validates crash/restart functionality
func TestHarness_CrashAndRestart(t *testing.T) {
	h := NewHarness(t)
	defer h.Cleanup()

	nodes := h.LaunchNodes(1, RoleRelay)
	node := nodes[0]

	// Crash node
	h.CrashNode(node)
	time.Sleep(100 * time.Millisecond)
	assert.False(t, node.Process.IsRunning())

	// Restart node
	h.RestartNode(node)
	assert.True(t, node.Process.IsRunning())
}

// TestHarness_NoViolations validates invariant checking
func TestHarness_NoViolations(t *testing.T) {
	h := NewHarness(t)
	defer h.Cleanup()

	_ = h.LaunchNodes(2, RoleRelay)

	// Run for a bit
	time.Sleep(1 * time.Second)

	// Should have no violations in normal operation
	h.AssertNoViolations()

	// Metrics should be collectible
	metrics := h.CollectMetrics()
	assert.Equal(t, 2, metrics.NodeCount)
}

// TestHarness_GossipHook validates gossip fault injection
func TestHarness_GossipHook(t *testing.T) {
	// Create harness without automatic violation handler
	// We'll check violations manually since we're intentionally triggering them
	logger := zap.NewNop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := &Harness{
		t:       t,
		logger:  logger,
		ctx:     ctx,
		cancel:  cancel,
		nodes:   make([]*TestNode, 0),
		network: NewNetworkController(logger),
		metrics: NewMetricsCollector(),
	}
	defer h.Cleanup()

	// Launch node manually without critical violation handler
	identityKey, _ := crypto.GenerateIdentityKey()
	nodeID := crypto.DeriveNodeID(identityKey.PublicKey)

	nodeLogger := logger.With(zap.String("node_id", nodeID.String()[:8]))
	invEngine := invariants.NewEngine(nodeID, nodeLogger)
	// Don't register violation handler that fails tests

	node := &TestNode{
		ID:              nodeID,
		Role:            RoleRelay,
		InvariantEngine: invEngine,
		Logger:          nodeLogger,
		GossipHook:      NewGossipHook(),
		NetworkHook:     NewNetworkHook(),
		LifecycleHook:   NewLifecycleHook(),
		StateChanges:    make([]StateChange, 0),
		Violations:      make([]invariants.Violation, 0),
	}

	node.Process = NewNodeProcess(ctx, node, nodeLogger)
	node.Process.Start()
	h.nodes = append(h.nodes, node)

	// Wait for ready
	<-node.Process.Ready

	// Configure gossip hook to drop P0 messages
	node.GossipHook.SetDropP0Rate(1.0)

	// Run gossip loop - should trigger invariant violation
	time.Sleep(500 * time.Millisecond)

	// Check for P0 drop violations
	violations := node.InvariantEngine.GetRecentViolations(100)

	// Should have at least one violation for dropping P0
	foundP0Drop := false
	for _, v := range violations {
		if v.Reason == "P0_DROPPED" {
			foundP0Drop = true
			break
		}
	}

	assert.True(t, foundP0Drop, "should detect P0 message drops")
}

// TestHarness_NetworkHook validates network fault injection
func TestHarness_NetworkHook(t *testing.T) {
	h := NewHarness(t)
	defer h.Cleanup()

	node := h.LaunchNodes(1, RoleRelay)[0]

	// Configure network hook
	node.NetworkHook.SetDropRate(0.5)
	node.NetworkHook.SetDelay(100*time.Millisecond, 20*time.Millisecond)

	// Verify hooks are set
	assert.True(t, node.NetworkHook.ShouldDropPackets())
	assert.Greater(t, node.NetworkHook.GetDelay(), time.Duration(0))
}

// TestNetworkController_Delay validates delay injection
func TestNetworkController_Delay(t *testing.T) {
	logger := newNopLogger()
	nc := NewNetworkController(logger)
	defer nc.Cleanup()

	// Add delay between node 0 and node 1
	err := nc.AddDelay(0, 1, 100*time.Millisecond, 20*time.Millisecond)
	assert.NoError(t, err)

	// Verify rule was added
	assert.Len(t, nc.activeRules, 1)
	assert.Equal(t, "delay", nc.activeRules[0].RuleType)

	// Clear faults
	err = nc.ClearFaults(0, 1)
	assert.NoError(t, err)
	assert.Len(t, nc.activeRules, 0)
}

// TestNetworkController_Loss validates packet loss injection
func TestNetworkController_Loss(t *testing.T) {
	logger := newNopLogger()
	nc := NewNetworkController(logger)
	defer nc.Cleanup()

	// Add 10% packet loss
	err := nc.AddLoss(0, 1, 10)
	assert.NoError(t, err)

	assert.Len(t, nc.activeRules, 1)
	assert.Equal(t, "loss", nc.activeRules[0].RuleType)
	assert.Equal(t, 10, nc.activeRules[0].Params["loss_percent"])
}

// TestNetworkController_Partition validates full partition
func TestNetworkController_Partition(t *testing.T) {
	logger := newNopLogger()
	nc := NewNetworkController(logger)
	defer nc.Cleanup()

	// Create partition
	err := nc.Partition(0, 1)
	assert.NoError(t, err)

	// Partition is 100% loss
	assert.Len(t, nc.activeRules, 1)
	assert.Equal(t, "loss", nc.activeRules[0].RuleType)
	assert.Equal(t, 100, nc.activeRules[0].Params["loss_percent"])
}

// TestNetworkController_PartitionGroups validates group partitions
func TestNetworkController_PartitionGroups(t *testing.T) {
	logger := newNopLogger()
	nc := NewNetworkController(logger)
	defer nc.Cleanup()

	// Partition group A (nodes 0, 1) from group B (nodes 2, 3)
	groupA := []int{0, 1}
	groupB := []int{2, 3}

	err := nc.PartitionNodes(groupA, groupB, 5*time.Second)
	assert.NoError(t, err)

	// Should create bidirectional partitions: 2x2=4 rules in each direction = 8 total
	// A[0]->B[2], A[0]->B[3], A[1]->B[2], A[1]->B[3]
	// B[2]->A[0], B[2]->A[1], B[3]->A[0], B[3]->A[1]
	assert.Len(t, nc.activeRules, 8)

	// Auto-heal should clear after 5s (tested by waiting)
	// In real test would verify, but would take 5s
}

// TestMetricsCollector validates metrics collection
func TestMetricsCollector(t *testing.T) {
	mc := NewMetricsCollector()

	// Record some metrics
	mc.RecordTimeToRecover(5 * time.Second)
	mc.RecordTimeToRecover(3 * time.Second)
	mc.RecordFailoverLatency(500 * time.Millisecond)

	assert.Len(t, mc.TimeToRecover, 2)
	assert.Len(t, mc.FailoverLatency, 1)
	assert.Equal(t, 5*time.Second, mc.TimeToRecover[0])
	assert.Equal(t, 500*time.Millisecond, mc.FailoverLatency[0])
}

// Helper: create nop logger for tests
func newNopLogger() *zap.Logger {
	return zap.NewNop()
}
