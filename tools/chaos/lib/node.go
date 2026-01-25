package chaos

import (
	"context"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/invariants"
	"go.uber.org/zap"
)

// NodeProcess manages the lifecycle of a test node
type NodeProcess struct {
	ctx     context.Context
	cancel  context.CancelFunc
	node    *TestNode
	logger  *zap.Logger
	running bool
	mu      sync.RWMutex

	// Lifecycle channels
	Ready chan struct{}
	Done  chan struct{}

	// Simulated components (placeholder for actual node runtime)
	gossipLoop   context.CancelFunc
	controlPlane context.CancelFunc
	dataPlane    context.CancelFunc
}

// NewNodeProcess creates a new node process manager
func NewNodeProcess(ctx context.Context, node *TestNode, logger *zap.Logger) *NodeProcess {
	procCtx, cancel := context.WithCancel(ctx)

	return &NodeProcess{
		ctx:    procCtx,
		cancel: cancel,
		node:   node,
		logger: logger,
		Ready:  make(chan struct{}),
		Done:   make(chan struct{}),
	}
}

// Start starts the node process
func (np *NodeProcess) Start() {
	np.mu.Lock()
	defer np.mu.Unlock()

	if np.running {
		np.logger.Warn("node already running")
		return
	}

	np.running = true
	np.logger.Info("starting node")

	// Start simulated components
	np.startGossipLoop()
	np.startControlPlane()
	np.startDataPlane()

	// Signal ready after startup delay
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(np.Ready)
		np.logger.Info("node ready")
	}()
}

// Stop gracefully stops the node
func (np *NodeProcess) Stop() {
	np.mu.Lock()
	defer np.mu.Unlock()

	if !np.running {
		return
	}

	np.logger.Info("stopping node gracefully")

	// Stop components in order
	if np.dataPlane != nil {
		np.dataPlane()
		np.dataPlane = nil
	}
	if np.controlPlane != nil {
		np.controlPlane()
		np.controlPlane = nil
	}
	if np.gossipLoop != nil {
		np.gossipLoop()
		np.gossipLoop = nil
	}

	np.running = false

	// Close Done channel if not already closed
	select {
	case <-np.Done:
		// Already closed
	default:
		close(np.Done)
	}

	np.logger.Info("node stopped")
}

// Crash abruptly terminates the node
func (np *NodeProcess) Crash() {
	np.mu.Lock()
	defer np.mu.Unlock()

	if !np.running {
		return
	}

	np.logger.Warn("node crashed (abrupt termination)")

	// Immediate cancel without graceful shutdown
	np.cancel()

	np.running = false

	// Close Done channel if not already closed
	select {
	case <-np.Done:
		// Already closed
	default:
		close(np.Done)
	}
}

// IsRunning returns true if the node is running
func (np *NodeProcess) IsRunning() bool {
	np.mu.RLock()
	defer np.mu.RUnlock()
	return np.running
}

// startGossipLoop simulates the gossip protocol loop
func (np *NodeProcess) startGossipLoop() {
	ctx, cancel := context.WithCancel(np.ctx)
	np.gossipLoop = cancel

	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Check gossip hook for fault injection
				if np.node.GossipHook.ShouldDropP0() {
					np.node.InvariantEngine.Violate(
						invariants.InvariantControlPlanePriority,
						"P0_DROPPED",
						"gossip hook dropped P0 message",
						map[string]interface{}{"hook": "chaos_test"},
					)
				}

				if np.node.GossipHook.ShouldSpamClaims() {
					// Simulate claim spam (would trigger bounded resource check)
					for i := 0; i < 100; i++ {
						// Queue claim - would be checked against gossip queue limit
					}
				}
			}
		}
	}()
}

// startControlPlane simulates the control plane update processing
func (np *NodeProcess) startControlPlane() {
	ctx, cancel := context.WithCancel(np.ctx)
	np.controlPlane = cancel

	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Simulated control plane work
				// In real implementation, would process admin updates,
				// check staleness, handle revocations
			}
		}
	}()
}

// startDataPlane simulates the data plane packet processing
func (np *NodeProcess) startDataPlane() {
	ctx, cancel := context.WithCancel(np.ctx)
	np.dataPlane = cancel

	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Check network hook for fault injection
				if np.node.NetworkHook.ShouldDropPackets() {
					// Packet drop - would affect RTT/loss metrics
					continue
				}

				if delay := np.node.NetworkHook.GetDelay(); delay > 0 {
					time.Sleep(delay)
				}

				// Simulated data plane work
				// In real implementation, would forward chunks,
				// update path metrics, check queue depths
			}
		}
	}()
}

// GossipHook allows fault injection into gossip protocol
type GossipHook struct {
	mu sync.RWMutex

	dropP0Rate    float64 // 0.0-1.0, probability of dropping P0 messages
	dropP1Rate    float64
	spamClaimRate float64 // Probability of spamming claims
}

// NewGossipHook creates a new gossip fault injection hook
func NewGossipHook() *GossipHook {
	return &GossipHook{}
}

// SetDropP0Rate sets the P0 message drop rate
func (gh *GossipHook) SetDropP0Rate(rate float64) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.dropP0Rate = rate
}

// SetDropP1Rate sets the P1 message drop rate
func (gh *GossipHook) SetDropP1Rate(rate float64) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.dropP1Rate = rate
}

// SetSpamClaimRate sets the claim spam rate
func (gh *GossipHook) SetSpamClaimRate(rate float64) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.spamClaimRate = rate
}

// ShouldDropP0 returns true if P0 message should be dropped
func (gh *GossipHook) ShouldDropP0() bool {
	gh.mu.RLock()
	defer gh.mu.RUnlock()
	// Simplified: would use random number in real implementation
	return gh.dropP0Rate >= 0.5
}

// ShouldSpamClaims returns true if should spam claims
func (gh *GossipHook) ShouldSpamClaims() bool {
	gh.mu.RLock()
	defer gh.mu.RUnlock()
	return gh.spamClaimRate >= 0.5
}

// NetworkHook allows fault injection into network layer
type NetworkHook struct {
	mu sync.RWMutex

	dropRate  float64       // Packet drop rate
	delay     time.Duration // Added latency
	jitter    time.Duration // Latency variance
	reorderRate float64     // Packet reordering rate
}

// NewNetworkHook creates a new network fault injection hook
func NewNetworkHook() *NetworkHook {
	return &NetworkHook{}
}

// SetDropRate sets the packet drop rate
func (nh *NetworkHook) SetDropRate(rate float64) {
	nh.mu.Lock()
	defer nh.mu.Unlock()
	nh.dropRate = rate
}

// SetDelay sets added latency
func (nh *NetworkHook) SetDelay(delay time.Duration, jitter time.Duration) {
	nh.mu.Lock()
	defer nh.mu.Unlock()
	nh.delay = delay
	nh.jitter = jitter
}

// SetReorderRate sets packet reordering rate
func (nh *NetworkHook) SetReorderRate(rate float64) {
	nh.mu.Lock()
	defer nh.mu.Unlock()
	nh.reorderRate = rate
}

// ShouldDropPackets returns true if packet should be dropped
func (nh *NetworkHook) ShouldDropPackets() bool {
	nh.mu.RLock()
	defer nh.mu.RUnlock()
	// Simplified: in real implementation would use random number
	return nh.dropRate >= 0.5
}

// GetDelay returns the current delay with jitter
func (nh *NetworkHook) GetDelay() time.Duration {
	nh.mu.RLock()
	defer nh.mu.RUnlock()
	// Simplified: would add random jitter in real implementation
	return nh.delay
}

// LifecycleHook allows fault injection into node lifecycle
type LifecycleHook struct {
	mu sync.RWMutex

	crashProbability   float64 // Probability of random crash
	restartDelay       time.Duration
	blockBootstrap     bool
}

// NewLifecycleHook creates a new lifecycle fault injection hook
func NewLifecycleHook() *LifecycleHook {
	return &LifecycleHook{}
}

// SetCrashProbability sets random crash probability
func (lh *LifecycleHook) SetCrashProbability(prob float64) {
	lh.mu.Lock()
	defer lh.mu.Unlock()
	lh.crashProbability = prob
}

// SetRestartDelay sets delay before restart after crash
func (lh *LifecycleHook) SetRestartDelay(delay time.Duration) {
	lh.mu.Lock()
	defer lh.mu.Unlock()
	lh.restartDelay = delay
}

// SetBlockBootstrap blocks bootstrap process (eclipse attack)
func (lh *LifecycleHook) SetBlockBootstrap(block bool) {
	lh.mu.Lock()
	defer lh.mu.Unlock()
	lh.blockBootstrap = block
}

// ShouldCrash returns true if node should randomly crash
func (lh *LifecycleHook) ShouldCrash() bool {
	lh.mu.RLock()
	defer lh.mu.RUnlock()
	return lh.crashProbability >= 0.5
}
