package node

import (
	"context"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	admincore "github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/adminstate"
	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/dataplane/normalizer"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/core/integration"
	"github.com/iRavenIO/MESHX/core/membership"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
)

// NodeRole represents the role of this node in the network
type NodeRole string

const (
	NodeRoleRelay  NodeRole = "relay"
	NodeRoleExit   NodeRole = "exit"
	NodeRoleClient NodeRole = "client"
)

// Config holds the configuration for a MESHX node
type Config struct {
	// Identity
	IdentityKey *crypto.IdentityKey
	Role        NodeRole

	// Admin
	AdminPublicKey *adminkey.AdminPublicKey

	// Network
	ListenAddr string

	// Membership
	TargetDegree int
	MaxDegree    int

	// Bootstrap
	SeedNodes []bootstrap.SeedDescriptor

	// Gossip
	GossipInterval     time.Duration
	GossipFanout       int
	AntiEntropyEnabled bool

	// Dataplane (Phase 5.5)
	NormalizerEnabled bool
	NormalizerProfile string // "default", "aggressive", "conservative", "stealth"

	// Debug (Phase 5.6 Sprint 4)
	DebugMode bool // Enable invariant assertions and extra validation

	// Logging
	Logger *zap.Logger
}

// Node represents a MESHX overlay network node
type Node struct {
	config *Config

	// Core components
	nodeID          gossip.NodeID
	neighborTable   *membership.NeighborTable
	recoveryManager *bootstrap.RecoveryManager
	replayFilter    *gossip.ReplayFilter
	adminState      *adminstate.AdminState
	coordinator     *integration.Coordinator

	// Phase 8: Session Enforcement
	sessionGuard   *SessionGuard              // Identity-gated session enforcement
	identityCache  *PeerIdentityCache         // Verified peer identities
	membershipCert *controlplane.MembershipCertificate // This node's certificate

	// Transport
	transport           *transport.QUICTransport
	sessions            sync.Map // gossip.NodeID -> *transport.Session
	sessionAdapters     sync.Map // gossip.NodeID -> dataplane_adapter.SessionIO
	sessionLastActivity sync.Map // gossip.NodeID -> *time.Time (Phase 5.6 Sprint 2)

	// Dataplane (role-specific)
	exitHandler     *ExitHandler           // Only for exit nodes
	relayForwarder  *RelayForwarderManager // Only for relay nodes
	relayFlowRoutes *RelayFlowRoutes       // Only for relay nodes (Phase 5.5 return routing)

	// Seed connector (for relay and exit nodes)
	seedConnector *SeedConnector

	// Lifecycle
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	logger *zap.Logger
}

// New creates a new MESHX node with the given configuration
func New(config *Config) (*Node, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if config.IdentityKey == nil {
		return nil, fmt.Errorf("identity key is required")
	}

	if config.Logger == nil {
		var err error
		config.Logger, err = zap.NewProduction()
		if err != nil {
			return nil, fmt.Errorf("failed to create logger: %w", err)
		}
	}

	// Apply defaults
	if config.ListenAddr == "" {
		config.ListenAddr = "0.0.0.0:4433"
	}
	if config.TargetDegree == 0 {
		config.TargetDegree = 8
	}
	if config.MaxDegree == 0 {
		config.MaxDegree = 16
	}
	if config.GossipInterval == 0 {
		config.GossipInterval = 1 * time.Second
	}
	if config.GossipFanout == 0 {
		config.GossipFanout = 3
	}
	// Normalizer defaults (Phase 5.5)
	if config.NormalizerProfile == "" {
		config.NormalizerProfile = "default"
	}
	// Normalizer disabled by default for now; can be enabled via config
	// config.NormalizerEnabled defaults to false

	// Derive node ID (convert crypto.NodeID to gossip.NodeID)
	cryptoNodeID := crypto.DeriveNodeID(config.IdentityKey.PublicKey)
	var nodeID gossip.NodeID
	copy(nodeID[:], cryptoNodeID[:])

	// Create core components
	neighborTable := membership.NewNeighborTable(config.TargetDegree, config.MaxDegree)

	seedSet := bootstrap.NewSeedSet(config.SeedNodes)
	recoveryManager := bootstrap.NewRecoveryManager(nodeID, config.TargetDegree, seedSet)

	replayFilter := gossip.NewReplayFilter(10000, 5*time.Minute)

	// Create admin state if admin key provided
	var adminState *adminstate.AdminState
	if config.AdminPublicKey != nil {
		adminState = adminstate.NewAdminState(config.AdminPublicKey, adminstate.DefaultConfig())
	}

	// Create coordinator
	coordinatorConfig := integration.DefaultCoordinatorConfig()
	coordinator := integration.NewCoordinator(
		nodeID,
		neighborTable,
		recoveryManager,
		replayFilter,
		seedSet,
		adminState,
		coordinatorConfig,
	)

	// Create transport
	tlsConfig, err := transport.GenerateTLSConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to create TLS config: %w", err)
	}
	quicTransport := transport.NewQUICTransport(tlsConfig)

	ctx, cancel := context.WithCancel(context.Background())

	node := &Node{
		config:          config,
		nodeID:          nodeID,
		neighborTable:   neighborTable,
		recoveryManager: recoveryManager,
		replayFilter:    replayFilter,
		adminState:      adminState,
		coordinator:     coordinator,
		transport:       quicTransport,
		ctx:             ctx,
		cancel:          cancel,
		logger:          config.Logger,
	}

	return node, nil
}

// Start starts the node and all its subsystems
func (n *Node) Start() error {
	n.logger.Info("Starting MESHX node",
		zap.String("node_id", hex.EncodeToString(n.nodeID[:])),
		zap.String("role", string(n.config.Role)),
		zap.Int("target_degree", n.config.TargetDegree),
	)

	// Start coordinator
	if err := n.coordinator.Start(); err != nil {
		return fmt.Errorf("failed to start coordinator: %w", err)
	}

	// Start QUIC transport listener
	if err := n.transport.Listen(n.ctx, n.config.ListenAddr); err != nil {
		return fmt.Errorf("failed to start transport listener: %w", err)
	}
	n.logger.Info("Transport listener started", zap.String("addr", n.config.ListenAddr))

	// Start accept loop for incoming connections
	n.wg.Add(1)
	go n.acceptLoop()

	// Start session liveness reaper (Phase 5.6 Sprint 2)
	n.wg.Add(1)
	go n.sessionReaper()

	// Start gossip subsystem
	n.startGossip()

	// Initialize role-specific dataplane components (M3)
	if err := n.startDataplane(); err != nil {
		return fmt.Errorf("failed to start dataplane: %w", err)
	}

	// Start seed connector for relay and exit nodes (Phase 5.5)
	if (n.config.Role == NodeRoleRelay || n.config.Role == NodeRoleExit) && len(n.config.SeedNodes) > 0 {
		n.seedConnector = NewSeedConnector(n, n.config.SeedNodes, n.logger)
		if err := n.seedConnector.Start(); err != nil {
			return fmt.Errorf("failed to start seed connector: %w", err)
		}
	}

	n.logger.Info("MESHX node started successfully")
	return nil
}

// Stop gracefully stops the node and all its subsystems
func (n *Node) Stop() error {
	n.logger.Info("Stopping MESHX node")

	// Cancel context to signal shutdown
	n.cancel()

	// Stop seed connector if running
	if n.seedConnector != nil {
		n.seedConnector.Stop()
	}

	// Stop relay flow routes if running
	if n.relayFlowRoutes != nil {
		n.relayFlowRoutes.Stop()
	}

	// Stop coordinator
	if err := n.coordinator.Stop(); err != nil {
		n.logger.Error("Error stopping coordinator", zap.Error(err))
	}

	// Close transport listener (stop accepting new connections)
	if err := n.transport.Close(); err != nil {
		n.logger.Error("Error closing transport", zap.Error(err))
	}

	// Phase 5.6 Sprint 1: Wait for all goroutines to finish BEFORE closing sessions
	// This ensures receiveLoop and handleStream goroutines exit cleanly
	n.wg.Wait()

	// Now safe to close session adapters and sessions
	// Close adapters first (stops workers, closes queues)
	n.sessionAdapters.Range(func(key, value interface{}) bool {
		if adapter, ok := value.(dataplane_adapter.SessionIO); ok {
			if err := adapter.Close(); err != nil {
				n.logger.Debug("Error closing adapter", zap.Error(err))
			}
		}
		return true
	})

	// Then close sessions
	n.sessions.Range(func(key, value interface{}) bool {
		if sess, ok := value.(*transport.Session); ok {
			sess.Close()
		}
		return true
	})

	n.logger.Info("MESHX node stopped")
	return nil
}

// Wait blocks until the node is stopped
func (n *Node) Wait() {
	<-n.ctx.Done()
}

// sessionReaper periodically checks for idle sessions and closes them (Phase 5.6 Sprint 2)
func (n *Node) sessionReaper() {
	defer n.wg.Done()

	ticker := time.NewTicker(30 * time.Second) // Reaper runs every 30 seconds
	defer ticker.Stop()

	idleTimeout := 2 * time.Minute // Close sessions idle for >2 minutes

	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			toClose := make([]gossip.NodeID, 0)

			// Find idle sessions
			n.sessionLastActivity.Range(func(key, value interface{}) bool {
				nodeID := key.(gossip.NodeID)
				lastActivity := value.(*time.Time)

				if now.Sub(*lastActivity) > idleTimeout {
					toClose = append(toClose, nodeID)
				}
				return true
			})

			// Close idle sessions
			for _, nodeID := range toClose {
				lastActivity := getLastActivity(n, nodeID)
				n.logger.Debug("Closing idle session",
					zap.String("node_id", hex.EncodeToString(nodeID[:8])),
					zap.Duration("idle_time", now.Sub(lastActivity)))

				// Close adapter first
				if adapterVal, ok := n.sessionAdapters.Load(nodeID); ok {
					if adapter, ok := adapterVal.(dataplane_adapter.SessionIO); ok {
						adapter.Close()
					}
					n.sessionAdapters.Delete(nodeID)
				}

				// Close session
				if sessVal, ok := n.sessions.Load(nodeID); ok {
					if sess, ok := sessVal.(*transport.Session); ok {
						sess.Close()
					}
					n.sessions.Delete(nodeID)
				}

				// Remove last activity entry
				n.sessionLastActivity.Delete(nodeID)
			}

			if len(toClose) > 0 {
				n.logger.Info("Reaped idle sessions",
					zap.Int("count", len(toClose)))
			}
		}
	}
}

// getLastActivity is a helper to safely get last activity timestamp
func getLastActivity(n *Node, nodeID gossip.NodeID) time.Time {
	if val, ok := n.sessionLastActivity.Load(nodeID); ok {
		return *val.(*time.Time)
	}
	return time.Time{}
}

// GetNodeID returns the node's identifier
func (n *Node) GetNodeID() gossip.NodeID {
	return n.nodeID
}

// GetStats returns current node statistics
func (n *Node) GetStats() NodeStats {
	tableStats := n.neighborTable.GetStats()
	coordinatorStats := n.coordinator.GetStats()

	stats := NodeStats{
		NodeID:           hex.EncodeToString(n.nodeID[:]),
		Role:             string(n.config.Role),
		TotalPeers:       tableStats.TotalPeers,
		HealthyPeers:     tableStats.StateCount[membership.PeerHealthy],
		RecoveryState:    n.recoveryManager.GetState().String(),
		RecoveryTriggers: coordinatorStats.RecoveryTriggers,
	}

	if n.adminState != nil {
		adminStats := n.adminState.GetStats()
		stats.AdminMaxEpoch = adminStats.MaxEpochSeen
		stats.AdminTotalUpdates = adminStats.ArtifactsStored
	}

	// Phase 5.6 Sprint 2: Collect saturation metrics from adapters
	var totalChunksSent, totalChunksReceived, totalChunksDropped, totalHandlerDropped uint64
	sessionCount := 0
	n.sessionAdapters.Range(func(key, value interface{}) bool {
		sessionCount++
		if adapter, ok := value.(dataplane_adapter.SessionIO); ok {
			adapterStats := adapter.GetStats()
			totalChunksSent += adapterStats.ChunksSent
			totalChunksReceived += adapterStats.ChunksReceived
			totalChunksDropped += adapterStats.ChunksDropped
			totalHandlerDropped += adapterStats.HandlerDropped
		}
		return true
	})
	stats.TotalSessions = sessionCount
	stats.TotalChunksSent = totalChunksSent
	stats.TotalChunksReceived = totalChunksReceived
	stats.TotalChunksDropped = totalChunksDropped
	stats.TotalHandlerDropped = totalHandlerDropped

	return stats
}

// GetHealth returns the node's health status
func (n *Node) GetHealth() HealthStatus {
	tableStats := n.neighborTable.GetStats()
	recoveryState := n.recoveryManager.GetState()

	status := HealthStatus{
		Healthy:       recoveryState == bootstrap.StateHealthy,
		RecoveryState: recoveryState.String(),
		PeerCount:     tableStats.TotalPeers,
		TargetPeers:   n.config.TargetDegree,
	}

	// Determine overall health
	if recoveryState == bootstrap.StateHealthy && tableStats.TotalPeers >= n.config.TargetDegree {
		status.Status = "healthy"
	} else if recoveryState == bootstrap.StateDegraded {
		status.Status = "degraded"
	} else if recoveryState == bootstrap.StateRecovering {
		status.Status = "recovering"
	} else {
		status.Status = "starting"
	}

	return status
}

// ApplyAdminArtifact applies an admin artifact to the node's admin state
func (n *Node) ApplyAdminArtifact(artifactBytes []byte) error {
	if n.adminState == nil {
		return fmt.Errorf("admin state not enabled")
	}

	artifact, err := admincore.DeserializeArtifact(artifactBytes)
	if err != nil {
		return fmt.Errorf("failed to deserialize artifact: %w", err)
	}

	if err := n.adminState.ApplyArtifact(artifact); err != nil {
		return fmt.Errorf("failed to apply artifact: %w", err)
	}

	n.logger.Info("Applied admin artifact",
		zap.Uint64("epoch", artifact.Epoch),
		zap.String("type", string(artifact.Type)),
	)

	return nil
}

// acceptLoop accepts incoming QUIC connections and handles them
func (n *Node) acceptLoop() {
	defer n.wg.Done()

	n.logger.Info("Accept loop started")

	for {
		// Check if context is cancelled
		select {
		case <-n.ctx.Done():
			n.logger.Info("Accept loop stopping")
			return
		default:
		}

		// Accept connection with context
		conn, err := n.transport.Accept(n.ctx)
		if err != nil {
			if n.ctx.Err() != nil {
				// Context cancelled, shutting down
				return
			}
			n.logger.Error("Failed to accept connection", zap.Error(err))
			continue
		}

		// Handle connection in a separate goroutine
		n.wg.Add(1)
		go n.handleConnection(conn)
	}
}

// handleConnection handles an incoming connection
func (n *Node) handleConnection(connRaw interface{}) {
	defer n.wg.Done()

	// Type assert to quic.Connection
	conn, ok := connRaw.(quic.Connection)
	if !ok {
		n.logger.Error("Failed to type assert connection to quic.Connection")
		return
	}

	// Perform handshake
	sess, remoteNodeID, err := n.PerformHandshake(conn)
	if err != nil {
		n.logger.Warn("Handshake failed",
			zap.Error(err))
		// Close connection with error code
		conn.CloseWithError(1, "handshake failed")
		return
	}

	// Register session and initialize last activity (Phase 5.6 Sprint 2)
	n.sessions.Store(remoteNodeID, sess)
	now := time.Now()
	n.sessionLastActivity.Store(remoteNodeID, &now)

	// Create dataplane adapter with bounded queue (max 256 chunks) and default workers (4)
	baseAdapter := dataplane_adapter.NewQUICSessionIO(sess, n.nodeID, remoteNodeID, 256, 0, n.logger)

	// Wrap adapter with traffic normalizer (Phase 5.5)
	var adapter dataplane_adapter.SessionIO = baseAdapter
	if n.config.NormalizerEnabled {
		normCfg := n.getNormalizerConfig()
		norm, err := normalizer.New(baseAdapter, remoteNodeID, normCfg, n.logger)
		if err != nil {
			n.logger.Error("Failed to create normalizer, using unwrapped adapter",
				zap.Error(err))
		} else {
			adapter = norm
			n.logger.Debug("Enabled traffic normalizer for session",
				zap.String("remote", hex.EncodeToString(remoteNodeID[:8])),
				zap.String("profile", n.config.NormalizerProfile))
		}
	}

	n.sessionAdapters.Store(remoteNodeID, adapter)

	// Register chunk handler (will be set by role-specific logic)
	// Note: We register on the baseAdapter since that's where chunks arrive
	baseAdapter.OnChunk(func(from gossip.NodeID, chunk *proto.Chunk) {
		n.handleIncomingChunk(from, chunk)
	})

	n.logger.Info("Session established",
		zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))

	// Register peer in neighbor table for gossip keep-alive (Phase 5.6 Sprint 3)
	peer := membership.NewPeer(remoteNodeID, nil) // No public key available at this point
	peer.UpdateState(membership.PeerHealthy)
	if err := n.neighborTable.AddPeer(peer); err != nil {
		n.logger.Debug("Failed to add peer to neighbor table",
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])),
			zap.Error(err))
	} else {
		n.logger.Debug("Added peer to neighbor table",
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))
	}

	// For relay nodes: register this session as a potential next-hop for forwarding
	// Phase 5.5 MVP: Use remote node ID as the next-hop token (simplified routing)
	if n.config.Role == NodeRoleRelay && n.relayForwarder != nil {
		var token [16]byte
		copy(token[:], remoteNodeID[:16])
		n.relayForwarder.RegisterNextHop(token[:], adapter)
		n.logger.Debug("Registered next-hop route for relay",
			zap.String("token", hex.EncodeToString(token[:8])),
			zap.String("remote", hex.EncodeToString(remoteNodeID[:8])))
	}

	// Start receive loop for this session
	n.wg.Add(1)
	go n.receiveLoop(sess, remoteNodeID, baseAdapter)
}

// handleIncomingChunk processes incoming dataplane chunks
// Routes to role-specific handlers
func (n *Node) handleIncomingChunk(from gossip.NodeID, chunk *proto.Chunk) {
	n.logger.Debug("Received chunk",
		zap.String("from", hex.EncodeToString(from[:8])),
		zap.Int("hop_header_len", len(chunk.HopHeaderCiphertext)),
		zap.Int("e2e_len", len(chunk.E2ECiphertext)))

	// Route based on role
	switch n.config.Role {
	case NodeRoleExit:
		if n.exitHandler != nil {
			// Look up session adapter
			sessionIOVal, ok := n.sessionAdapters.Load(from)
			if !ok {
				n.logger.Debug("No session adapter for chunk sender")
				return
			}
			sessionIO := sessionIOVal.(dataplane_adapter.SessionIO)

			if err := n.exitHandler.ProcessChunk(chunk, from, sessionIO); err != nil {
				n.logger.Debug("Exit handler failed to process chunk", zap.Error(err))
			}
		}
	case NodeRoleRelay:
		if n.relayForwarder != nil {
			if err := n.relayForwarder.ProcessChunk(from, chunk); err != nil {
				n.logger.Debug("Relay forwarder failed to process chunk", zap.Error(err))
			}
		}
	case NodeRoleClient:
		// TODO: Client implementation in M3
		n.logger.Debug("Client chunk handling not yet implemented")
	default:
		n.logger.Debug("Unknown role, dropping chunk")
	}
}

// startDataplane initializes role-specific dataplane components
func (n *Node) startDataplane() error {
	switch n.config.Role {
	case NodeRoleExit:
		// Initialize exit handler
		// For Phase 5.5 MVP, use same placeholder hop key as relay nodes
		var hopKey [32]byte
		copy(hopKey[:], []byte("placeholder-hop-key-for-testing-only"))

		n.exitHandler = NewExitHandler(n.nodeID, hopKey, n.config.DebugMode, n.logger)
		n.logger.Info("Exit handler initialized")

	case NodeRoleRelay:
		// Initialize relay forwarder
		// For Phase 5.3, use a placeholder hop key (in production, this would be rotated)
		var hopKey [32]byte
		copy(hopKey[:], []byte("placeholder-hop-key-for-testing-only"))

		maxFlows := 10000 // Max concurrent flows for relay
		rfm, err := NewRelayForwarderManager(n.nodeID, hopKey, maxFlows, n.logger)
		if err != nil {
			return fmt.Errorf("failed to create relay forwarder: %w", err)
		}
		n.relayForwarder = rfm
		n.logger.Info("Relay forwarder initialized", zap.Int("max_flows", maxFlows))

		// Initialize flow return routing table (Phase 5.5)
		n.relayFlowRoutes = NewRelayFlowRoutes(n.logger)
		n.relayForwarder.SetFlowRoutes(n.relayFlowRoutes)
		n.logger.Info("Relay flow routing table initialized")

	case NodeRoleClient:
		// Client dataplane will be initialized via Client SDK (M4)
		n.logger.Info("Client role - dataplane will be initialized via SDK")

	default:
		n.logger.Warn("Unknown role, dataplane not initialized")
	}

	return nil
}

// getNormalizerConfig returns the normalizer configuration based on the profile
func (n *Node) getNormalizerConfig() normalizer.Config {
	switch n.config.NormalizerProfile {
	case "aggressive":
		return normalizer.AggressiveConfig()
	case "conservative":
		return normalizer.ConservativeConfig()
	case "stealth":
		return normalizer.StealthConfig()
	default:
		return normalizer.DefaultConfig()
	}
}

// Gossip methods are now in gossip.go

// NodeStats holds runtime statistics for a node
type NodeStats struct {
	NodeID              string
	Role                string
	TotalPeers          int
	HealthyPeers        int
	RecoveryState       string
	RecoveryTriggers    uint64
	AdminMaxEpoch       uint64
	AdminTotalUpdates   int
	// Phase 5.6 Sprint 2: Saturation metrics
	TotalSessions       int
	TotalChunksSent     uint64
	TotalChunksReceived uint64
	TotalChunksDropped  uint64
	TotalHandlerDropped uint64
}

// HealthStatus represents the health status of a node
type HealthStatus struct {
	Status        string // "healthy", "degraded", "recovering", "starting"
	Healthy       bool
	RecoveryState string
	PeerCount     int
	TargetPeers   int
}

// assertInvariant logs invariant violations in debug mode (Phase 5.6 Sprint 4)
// Does not crash - logs and continues
func (n *Node) assertInvariant(condition bool, msg string, fields ...zap.Field) {
	if !n.config.DebugMode {
		return
	}
	if !condition {
		fields = append([]zap.Field{zap.String("invariant_violation", msg)}, fields...)
		n.logger.Error("INVARIANT VIOLATION", fields...)
	}
}
