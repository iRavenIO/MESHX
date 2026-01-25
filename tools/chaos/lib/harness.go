// Package chaos implements the Phase X chaos testing harness
package chaos

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/invariants"
	"go.uber.org/zap"
)

// Harness manages chaos test execution
type Harness struct {
	t       *testing.T
	logger  *zap.Logger
	ctx     context.Context
	cancel  context.CancelFunc
	nodes   []*TestNode
	network *NetworkController
	mu      sync.RWMutex

	// Test configuration
	ciMode bool // Shorter durations for CI

	// Metrics collection
	metrics *MetricsCollector
}

// TestNode represents a node under test
type TestNode struct {
	ID              crypto.NodeID
	Role            NodeRole
	Process         *NodeProcess
	InvariantEngine *invariants.Engine
	Logger          *zap.Logger

	// Fault injection hooks
	GossipHook      *GossipHook
	NetworkHook     *NetworkHook
	LifecycleHook   *LifecycleHook

	// State tracking
	StateChanges    []StateChange
	Violations      []invariants.Violation
	mu              sync.RWMutex
}

// NodeRole defines the role of a test node
type NodeRole int

const (
	RoleClient NodeRole = iota
	RoleRelay
	RoleExit
)

func (nr NodeRole) String() string {
	switch nr {
	case RoleClient:
		return "client"
	case RoleRelay:
		return "relay"
	case RoleExit:
		return "exit"
	default:
		return "unknown"
	}
}

// StateChange tracks a state transition
type StateChange struct {
	Timestamp time.Time
	From      string
	To        string
	Reason    string
}

// NewHarness creates a new chaos test harness
func NewHarness(t *testing.T) *Harness {
	logger := zap.NewNop()
	if os.Getenv("CHAOS_DEBUG") != "" {
		logger, _ = zap.NewDevelopment()
	}

	ctx, cancel := context.WithCancel(context.Background())

	ciMode := os.Getenv("CHAOS_CI_MODE") != ""

	return &Harness{
		t:       t,
		logger:  logger,
		ctx:     ctx,
		cancel:  cancel,
		nodes:   make([]*TestNode, 0),
		network: NewNetworkController(logger),
		ciMode:  ciMode,
		metrics: NewMetricsCollector(),
	}
}

// LaunchNodes starts N nodes with the given role
func (h *Harness) LaunchNodes(count int, role NodeRole) []*TestNode {
	h.mu.Lock()
	defer h.mu.Unlock()

	nodes := make([]*TestNode, count)
	for i := 0; i < count; i++ {
		node := h.launchNode(role, i)
		nodes[i] = node
		h.nodes = append(h.nodes, node)
	}

	// Wait for all nodes to be ready
	h.waitForReady(nodes)

	return nodes
}

// launchNode creates and starts a single node
func (h *Harness) launchNode(role NodeRole, index int) *TestNode {
	// Generate identity
	identityKey, _ := crypto.GenerateIdentityKey()
	nodeID := crypto.DeriveNodeID(identityKey.PublicKey)

	logger := h.logger.With(
		zap.String("node_id", nodeID.String()[:8]),
		zap.String("role", role.String()),
		zap.Int("index", index),
	)

	// Create invariant engine
	invEngine := invariants.NewEngine(nodeID, logger)

	// Register violation handler for test failures
	invEngine.RegisterHandler(func(v *invariants.Violation) {
		// All Phase X invariants are critical
		h.t.Errorf("CRITICAL INVARIANT VIOLATION: %s - %s: %s",
			v.Type, v.Reason, v.Message)
	})

	node := &TestNode{
		ID:              nodeID,
		Role:            role,
		InvariantEngine: invEngine,
		Logger:          logger,
		GossipHook:      NewGossipHook(),
		NetworkHook:     NewNetworkHook(),
		LifecycleHook:   NewLifecycleHook(),
		StateChanges:    make([]StateChange, 0),
		Violations:      make([]invariants.Violation, 0),
	}

	// Start node process
	node.Process = NewNodeProcess(h.ctx, node, logger)
	node.Process.Start()

	logger.Info("node launched")

	return node
}

// waitForReady waits for all nodes to reach ready state
func (h *Harness) waitForReady(nodes []*TestNode) {
	timeout := 30 * time.Second
	if h.ciMode {
		timeout = 10 * time.Second
	}

	ctx, cancel := context.WithTimeout(h.ctx, timeout)
	defer cancel()

	for _, node := range nodes {
		select {
		case <-node.Process.Ready:
			// Node ready
		case <-ctx.Done():
			h.t.Fatalf("timeout waiting for node %s to be ready", node.ID)
		}
	}

	h.logger.Info("all nodes ready", zap.Int("count", len(nodes)))
}

// StopNode gracefully stops a node
func (h *Harness) StopNode(node *TestNode) {
	h.mu.Lock()
	defer h.mu.Unlock()

	node.Logger.Info("stopping node")
	node.Process.Stop()
}

// CrashNode abruptly terminates a node (simulates crash)
func (h *Harness) CrashNode(node *TestNode) {
	h.mu.Lock()
	defer h.mu.Unlock()

	node.Logger.Warn("crashing node")
	node.Process.Crash()
}

// RestartNode stops and restarts a node
func (h *Harness) RestartNode(node *TestNode) {
	h.mu.Lock()
	defer h.mu.Unlock()

	node.Logger.Info("restarting node")
	node.Process.Stop()
	time.Sleep(100 * time.Millisecond)

	// Create new process with fresh channels
	procCtx, cancel := context.WithCancel(h.ctx)
	node.Process = &NodeProcess{
		ctx:    procCtx,
		cancel: cancel,
		node:   node,
		logger: node.Logger,
		Ready:  make(chan struct{}),
		Done:   make(chan struct{}),
	}

	node.Process.Start()

	// Wait for ready
	h.waitForReady([]*TestNode{node})
}

// AssertNoViolations checks that no critical invariants were violated
func (h *Harness) AssertNoViolations() {
	h.mu.RLock()
	defer h.mu.RUnlock()

	totalViolations := 0
	criticalViolations := 0

	for _, node := range h.nodes {
		violations := node.InvariantEngine.GetRecentViolations(1000)
		totalViolations += len(violations)

		for _, v := range violations {
			// All Phase X invariants are critical
			criticalViolations++
			h.t.Errorf("CRITICAL INVARIANT VIOLATION on node %s: %s - %s: %s\nContext: %v",
				node.ID.String()[:8], v.Type, v.Reason, v.Message, v.Context)
		}
	}

	h.logger.Info("invariant check complete",
		zap.Int("total_violations", totalViolations),
		zap.Int("critical_violations", criticalViolations),
	)

	if criticalViolations > 0 {
		h.t.Fatalf("detected %d critical invariant violations", criticalViolations)
	}
}

// AssertNoOscillation checks that state changes are bounded
func (h *Harness) AssertNoOscillation(maxChangesPerMinute int) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	now := time.Now()
	window := 60 * time.Second

	for _, node := range h.nodes {
		node.mu.RLock()
		changesInWindow := 0
		for _, change := range node.StateChanges {
			if now.Sub(change.Timestamp) < window {
				changesInWindow++
			}
		}
		node.mu.RUnlock()

		if changesInWindow > maxChangesPerMinute {
			h.t.Errorf("node %s oscillating: %d state changes in last minute (max %d)",
				node.ID.String()[:8], changesInWindow, maxChangesPerMinute)
		}
	}
}

// CollectMetrics gathers metrics from all nodes
func (h *Harness) CollectMetrics() *TestMetrics {
	h.mu.RLock()
	defer h.mu.RUnlock()

	metrics := &TestMetrics{
		NodeCount:        len(h.nodes),
		TotalViolations:  make(map[invariants.InvariantType]int),
		StateChanges:     0,
		NodeMetrics:      make(map[string]NodeMetrics),
	}

	for _, node := range h.nodes {
		// Collect violations
		violations := node.InvariantEngine.GetRecentViolations(1000)
		for _, v := range violations {
			metrics.TotalViolations[v.Type]++
		}

		// Collect state changes
		node.mu.RLock()
		metrics.StateChanges += len(node.StateChanges)
		node.mu.RUnlock()

		// Collect node-specific metrics
		stats := node.InvariantEngine.GetStats()
		nodeMetrics := NodeMetrics{
			Enabled:    stats["enabled"].(bool),
			Violations: stats["total_violations"].(int),
		}
		metrics.NodeMetrics[node.ID.String()[:8]] = nodeMetrics
	}

	return metrics
}

// Cleanup stops all nodes and releases resources
func (h *Harness) Cleanup() {
	h.logger.Info("cleaning up harness")

	h.mu.Lock()
	defer h.mu.Unlock()

	// Stop all nodes
	for _, node := range h.nodes {
		if node.Process.IsRunning() {
			node.Process.Stop()
		}
	}

	// Clean up network
	h.network.Cleanup()

	// Cancel context
	h.cancel()

	h.logger.Info("cleanup complete")
}

// TestMetrics aggregates metrics from a test run
type TestMetrics struct {
	NodeCount       int
	TotalViolations map[invariants.InvariantType]int
	StateChanges    int
	NodeMetrics     map[string]NodeMetrics
}

// NodeMetrics holds per-node metrics
type NodeMetrics struct {
	Enabled    bool
	Violations int
}

// MetricsCollector aggregates scenario metrics for tuning
type MetricsCollector struct {
	mu sync.Mutex

	// Phase X D4 metrics
	TimeToRecover       []time.Duration
	FailoverLatency     []time.Duration
	OscillationRate     []float64
	FalseSuspicionRate  []float64
	GossipBandwidth     []float64
	QueueOccupancy      []int
	RetryCounts         []int
}

// NewMetricsCollector creates a new metrics collector
func NewMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		TimeToRecover:      make([]time.Duration, 0),
		FailoverLatency:    make([]time.Duration, 0),
		OscillationRate:    make([]float64, 0),
		FalseSuspicionRate: make([]float64, 0),
		GossipBandwidth:    make([]float64, 0),
		QueueOccupancy:     make([]int, 0),
		RetryCounts:        make([]int, 0),
	}
}

// RecordTimeToRecover records partition recovery time
func (mc *MetricsCollector) RecordTimeToRecover(d time.Duration) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	mc.TimeToRecover = append(mc.TimeToRecover, d)
}

// RecordFailoverLatency records primary failover time
func (mc *MetricsCollector) RecordFailoverLatency(d time.Duration) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	mc.FailoverLatency = append(mc.FailoverLatency, d)
}

// IsCIMode returns true if running in CI mode
func (h *Harness) IsCIMode() bool {
	return h.ciMode
}
