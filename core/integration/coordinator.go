package integration

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/adminstate"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/membership"
)

// Coordinator orchestrates gossip, membership, and recovery subsystems
// It is the integration layer that wires together:
// - Gossip message handling → Membership state updates
// - Membership monitoring → Recovery triggers
// - Recovery coordination → Bootstrap protocol
type Coordinator struct {
	// Local identity
	localNodeID gossip.NodeID

	// Subsystems
	table            *membership.NeighborTable
	recoveryManager  *bootstrap.RecoveryManager
	replayFilter     *gossip.ReplayFilter
	seedSet          *bootstrap.SeedSet
	adminState       *adminstate.AdminState
	artifactHandler  *adminstate.ArtifactHandler

	// Configuration
	targetDegree        int
	maxDegree           int
	checkInterval       time.Duration
	failureRateThreshold float64 // Fraction of peers failing to trigger recovery

	// State
	lastCheck         time.Time
	consecutiveDegraded int // Count of consecutive degraded checks

	// Callbacks for external actions
	onRecoveryNeeded func(reason string) error
	onBootstrap      func() error

	// Stats
	recoveryTriggers  uint64
	bootstrapAttempts uint64

	mu       sync.RWMutex
	stopChan chan struct{}
	stopped  bool
}

// CoordinatorConfig holds configuration for the coordinator
type CoordinatorConfig struct {
	TargetDegree         int
	MaxDegree            int
	CheckInterval        time.Duration
	FailureRateThreshold float64
}

// DefaultCoordinatorConfig returns default configuration
func DefaultCoordinatorConfig() *CoordinatorConfig {
	return &CoordinatorConfig{
		TargetDegree:         8,
		MaxDegree:            16,
		CheckInterval:        5 * time.Second,
		FailureRateThreshold: 0.3, // Trigger recovery if 30% of peers failing
	}
}

// NewCoordinator creates a new gossip coordinator
func NewCoordinator(
	localNodeID gossip.NodeID,
	table *membership.NeighborTable,
	recoveryManager *bootstrap.RecoveryManager,
	replayFilter *gossip.ReplayFilter,
	seedSet *bootstrap.SeedSet,
	adminState *adminstate.AdminState,
	config *CoordinatorConfig,
) *Coordinator {
	if config == nil {
		config = DefaultCoordinatorConfig()
	}

	var artifactHandler *adminstate.ArtifactHandler
	if adminState != nil {
		artifactHandler = adminstate.NewArtifactHandler(adminState)
	}

	return &Coordinator{
		localNodeID:          localNodeID,
		table:                table,
		recoveryManager:      recoveryManager,
		replayFilter:         replayFilter,
		seedSet:              seedSet,
		adminState:           adminState,
		artifactHandler:      artifactHandler,
		targetDegree:         config.TargetDegree,
		maxDegree:            config.MaxDegree,
		checkInterval:        config.CheckInterval,
		failureRateThreshold: config.FailureRateThreshold,
		lastCheck:            time.Now(),
		stopChan:             make(chan struct{}),
	}
}

// ProcessGossipMessage processes an incoming gossip message and updates membership state
func (c *Coordinator) ProcessGossipMessage(msg *gossip.MessageEnvelope, publicKey []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// 1. Validate message
	if err := msg.Validate(); err != nil {
		return fmt.Errorf("invalid message: %w", err)
	}

	// 2. Check replay protection
	if !c.replayFilter.CheckAndRecord(msg.SenderID, msg.Nonce, msg.Timestamp) {
		return fmt.Errorf("replay detected from %x", msg.SenderID[:8])
	}

	// 3. Verify signature
	if err := msg.Verify(publicKey); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	// 4. Get or create peer
	peer, err := c.table.GetPeer(msg.SenderID)
	if err != nil {
		// Unknown peer, add as candidate
		peer = membership.NewPeer(msg.SenderID, publicKey)
		if err := c.table.AddPeer(peer); err != nil {
			return fmt.Errorf("failed to add peer: %w", err)
		}
	}

	// 5. Update peer last seen
	peer.MarkSeen()

	// 6. Process message by type
	switch msg.Type {
	case gossip.MessageTypePing:
		return c.handlePing(peer, msg)
	case gossip.MessageTypePong:
		return c.handlePong(peer, msg)
	case gossip.MessageTypePeerAnnounce:
		return c.handlePeerAnnounce(peer, msg)
	case gossip.MessageTypePeerLeave:
		return c.handlePeerLeave(peer, msg)
	case gossip.MessageTypePeerSuspect:
		return c.handlePeerSuspect(peer, msg)
	case gossip.MessageTypeAdminArtifact:
		return c.handleAdminArtifact(peer, msg)
	default:
		// Other message types (PathHint, AntiEntropy) handled elsewhere
		return nil
	}
}

// handlePing processes a ping message
func (c *Coordinator) handlePing(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Transition peer to Healthy if not already
	state := peer.GetState()
	if state == membership.PeerCandidate || state == membership.PeerAuthenticated {
		peer.UpdateState(membership.PeerHealthy)
	}

	// Pong response is handled by caller (not coordinator responsibility)
	return nil
}

// handlePong processes a pong message
func (c *Coordinator) handlePong(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Mark pong received (RTT calculation done by caller)
	peer.MarkPongReceived(0) // RTT calculated elsewhere

	// Transition Suspect → Healthy
	if peer.GetState() == membership.PeerSuspect {
		peer.UpdateState(membership.PeerHealthy)
	}

	return nil
}

// handlePeerAnnounce processes a peer announce message
func (c *Coordinator) handlePeerAnnounce(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Peer is announcing itself, transition to Authenticated if verified
	if peer.GetState() == membership.PeerCandidate {
		peer.UpdateState(membership.PeerAuthenticated)
	}

	return nil
}

// handlePeerLeave processes a peer leave message
func (c *Coordinator) handlePeerLeave(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Peer is gracefully leaving
	peer.UpdateState(membership.PeerFailed)
	return nil
}

// handlePeerSuspect processes a peer suspect message
func (c *Coordinator) handlePeerSuspect(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Another peer is suspecting this peer
	// If we're also seeing issues, transition to Suspect
	if peer.IsSuspicious(10 * time.Second) {
		peer.UpdateState(membership.PeerSuspect)
	}

	return nil
}

// handleAdminArtifact processes an admin artifact message
func (c *Coordinator) handleAdminArtifact(peer *membership.Peer, msg *gossip.MessageEnvelope) error {
	// Skip if admin support is disabled
	if c.artifactHandler == nil {
		return nil
	}

	// Decode AdminArtifactMessage from payload
	artifactMsg, err := gossip.DecodeAdminArtifactMessage(msg.Payload)
	if err != nil {
		return fmt.Errorf("failed to decode admin artifact message: %w", err)
	}

	// Process artifacts
	result, err := c.artifactHandler.ProcessArtifactMessage(artifactMsg)
	if err != nil {
		return fmt.Errorf("failed to process artifacts: %w", err)
	}

	// Log result (in production, emit events or metrics)
	_ = result // TODO: Emit events for AdminEpochAdvanced, NodeAuthorized, NodeRevoked

	return nil
}

// CheckMembershipHealth monitors membership state and triggers recovery if needed
func (c *Coordinator) CheckMembershipHealth() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()

	// Don't check too frequently
	if now.Sub(c.lastCheck) < c.checkInterval {
		return nil
	}

	c.lastCheck = now

	// Get current neighbor count
	stats := c.table.GetStats()
	healthyCount := stats.StateCount[membership.PeerHealthy]
	authenticatedCount := stats.StateCount[membership.PeerAuthenticated]
	neighborCount := healthyCount + authenticatedCount

	// Update recovery manager with current neighbor count
	state := c.recoveryManager.UpdateNeighborCount(neighborCount)

	// Check if recovery is needed
	switch state {
	case bootstrap.StateDegraded:
		c.consecutiveDegraded++

		// If degraded persists, prepare for recovery
		if c.consecutiveDegraded >= 3 {
			// Check failure rate
			failedCount := stats.StateCount[membership.PeerFailed]
			suspectCount := stats.StateCount[membership.PeerSuspect]
			totalKnown := stats.TotalPeers

			if totalKnown > 0 {
				failureRate := float64(failedCount+suspectCount) / float64(totalKnown)
				if failureRate > c.failureRateThreshold {
					if c.onRecoveryNeeded != nil {
						reason := fmt.Sprintf("high failure rate: %.2f (threshold: %.2f)", failureRate, c.failureRateThreshold)
						return c.onRecoveryNeeded(reason)
					}
				}
			}
		}

	case bootstrap.StateRecovering:
		// In recovery state
		if c.recoveryManager.ShouldAttemptRecovery() {
			// Trigger bootstrap if callback is set
			if c.onBootstrap != nil {
				c.recoveryTriggers++
				return c.onBootstrap()
			}
		}

	case bootstrap.StateHealthy:
		// Reset consecutive degraded counter
		c.consecutiveDegraded = 0
	}

	return nil
}

// TriggerRecovery manually triggers recovery process
func (c *Coordinator) TriggerRecovery(reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Force transition to recovering state
	currentState := c.recoveryManager.GetState()
	if currentState == bootstrap.StateHealthy {
		// Manually transition by reporting low neighbor count
		c.recoveryManager.UpdateNeighborCount(0)
	}

	c.recoveryTriggers++

	if c.onRecoveryNeeded != nil {
		return c.onRecoveryNeeded(reason)
	}

	return nil
}

// SetRecoveryCallback sets the callback for recovery events
func (c *Coordinator) SetRecoveryCallback(fn func(reason string) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onRecoveryNeeded = fn
}

// SetBootstrapCallback sets the callback for bootstrap attempts
func (c *Coordinator) SetBootstrapCallback(fn func() error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onBootstrap = fn
}

// Start starts the coordinator's background monitoring loop
func (c *Coordinator) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.stopped {
		return fmt.Errorf("coordinator already stopped")
	}

	go c.monitorLoop()
	return nil
}

// Stop stops the coordinator
func (c *Coordinator) Stop() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.stopped {
		return nil
	}

	c.stopped = true
	close(c.stopChan)

	return nil
}

// monitorLoop runs periodic membership health checks
func (c *Coordinator) monitorLoop() {
	ticker := time.NewTicker(c.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if err := c.CheckMembershipHealth(); err != nil {
				// Log error but don't stop (coordinator must be resilient)
				_ = err
			}

		case <-c.stopChan:
			return
		}
	}
}

// GetStats returns coordinator statistics
func (c *Coordinator) GetStats() CoordinatorStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return CoordinatorStats{
		RecoveryTriggers:    c.recoveryTriggers,
		BootstrapAttempts:   c.bootstrapAttempts,
		ConsecutiveDegraded: c.consecutiveDegraded,
		LastCheck:           c.lastCheck,
	}
}

// CoordinatorStats holds coordinator statistics
type CoordinatorStats struct {
	RecoveryTriggers    uint64
	BootstrapAttempts   uint64
	ConsecutiveDegraded int
	LastCheck           time.Time
}

// String returns human-readable representation of stats
func (s CoordinatorStats) String() string {
	return fmt.Sprintf("CoordinatorStats{RecoveryTriggers: %d, BootstrapAttempts: %d, ConsecutiveDegraded: %d}",
		s.RecoveryTriggers, s.BootstrapAttempts, s.ConsecutiveDegraded)
}
