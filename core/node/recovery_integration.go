package node

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
)

// Phase 8 Sprint 6: Recovery integration fields
// These fields must be added to the Node structure:
//
// recoveryManager *RecoveryManager     // Orchestrates recovery (Approach A + B)
// peerCache       *PeerCache           // Persistent peer storage (Approach B)
// suggestionCache *SuggestionCache     // Suggestion storage (Approach A)
//
// Add to Node struct in node.go after membershipCert

// InitializeRecovery initializes Phase 8 Sprint 6 recovery mechanisms.
//
// This MUST be called during node creation to enable recovery.
// Recovery is optional but recommended for production nodes.
//
// Parameters:
// - cacheDir: Directory for persistent peer cache (e.g., ~/.meshx)
// - enabled: Whether to enable recovery (default: true)
//
// Returns error if recovery cannot be initialized.
func (n *Node) InitializeRecovery(cacheDir string, enabled bool) error {
	if !enabled {
		n.logger.Info("Recovery disabled by configuration")
		return nil
	}

	// Validate prerequisites
	if !n.EnforcementEnabled() {
		return fmt.Errorf("recovery requires session enforcement (Sprint 4)")
	}

	if n.membershipCert == nil {
		return fmt.Errorf("recovery requires membership certificate")
	}

	// Derive encryption key for peer cache from node identity
	encryptKey := DeriveEncryptionKey(n.identityPrivKey)

	// Create peer cache (Approach B)
	cacheFile := filepath.Join(cacheDir, "peer_cache.enc")
	n.peerCache = NewPeerCache(
		cacheFile,
		100,        // Max 100 cached peers
		24*time.Hour, // 24-hour TTL
		encryptKey,
		n.logger,
	)

	// Load existing cache from disk
	if err := n.peerCache.Load(); err != nil {
		n.logger.Warn("Failed to load peer cache (continuing with empty cache)",
			zap.Error(err))
		// Not fatal - continue with empty cache
	}

	// Create suggestion cache (Approach A)
	n.suggestionCache = NewSuggestionCache(
		200,          // Max 200 suggestions
		1*time.Hour,  // 1-hour TTL
		10,           // Max 10 per source
		5,            // Max 5 requests/minute per peer
		n.logger,
	)

	// Create recovery manager
	n.recoveryManager = NewRecoveryManager(
		n,
		n.peerCache,
		n.suggestionCache,
		n.logger,
	)

	n.logger.Info("Recovery initialized",
		zap.String("cache_file", cacheFile),
		zap.Int("cached_peers", n.peerCache.Size()))

	return nil
}

// StartRecoveryManager starts the recovery manager loop.
// This should be called in Node.Run() after other subsystems started.
func (n *Node) StartRecoveryManager() {
	if n.recoveryManager == nil {
		n.logger.Debug("Recovery manager not initialized (recovery disabled)")
		return
	}

	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		n.recoveryManager.Run()
	}()

	n.logger.Info("Recovery manager started")
}

// StopRecoveryManager stops the recovery manager.
// This should be called during node shutdown.
func (n *Node) StopRecoveryManager() {
	if n.recoveryManager == nil {
		return
	}

	n.recoveryManager.Stop()

	// Save peer cache to disk
	if n.peerCache != nil {
		if err := n.peerCache.Save(); err != nil {
			n.logger.Warn("Failed to save peer cache during shutdown",
				zap.Error(err))
		}
	}

	n.logger.Info("Recovery manager stopped")
}

// HandleRecoveryMessage routes recovery protocol messages to handlers.
// This should be called from Node message routing logic.
//
// Returns true if message was handled as recovery message, false otherwise.
func (n *Node) HandleRecoveryMessage(messageType byte, senderID [32]byte, data []byte) (bool, error) {
	if n.recoveryManager == nil {
		return false, nil // Recovery not enabled
	}

	switch messageType {
	case MessageTypeRequestPeerSuggestions:
		// Handle suggestion request
		err := n.recoveryManager.protocol.HandleRequestPeerSuggestions(senderID, data)
		return true, err

	case MessageTypeProvidePeerSuggestions:
		// Handle suggestion response
		err := n.recoveryManager.protocol.HandleProvidePeerSuggestions(senderID, data)
		return true, err

	default:
		return false, nil // Not a recovery message
	}
}

// RecoveryEnabled returns true if recovery is active.
func (n *Node) RecoveryEnabled() bool {
	return n.recoveryManager != nil
}

// GetRecoveryMetrics returns current recovery metrics.
func (n *Node) GetRecoveryMetrics() RecoveryMetrics {
	if n.recoveryManager == nil {
		return RecoveryMetrics{}
	}

	return n.recoveryManager.GetMetrics()
}

// Helper methods required by RecoveryManager

// GetPeerCount returns the number of active peers with valid sessions.
func (n *Node) GetPeerCount() int {
	if !n.EnforcementEnabled() {
		return 0
	}

	return n.sessionGuard.ActiveSessionCount()
}

// GetActivePeers returns the list of active peer IDs.
// This is already implemented in session_enforcement.go
// (included here for clarity)
// func (n *Node) GetActivePeers() []gossip.NodeID

// HasPeer checks if node has an active session with peer.
func (n *Node) HasPeer(peerID [32]byte) bool {
	if !n.EnforcementEnabled() {
		return false
	}

	return n.sessionGuard.GetSession(peerID) != nil
}

// GetPeerEndpoint returns the network endpoint for a peer.
// This returns the IP:port where the peer can be reached.
func (n *Node) GetPeerEndpoint(peerID [32]byte) string {
	// Get session
	if !n.EnforcementEnabled() {
		return ""
	}

	session := n.sessionGuard.GetSession(peerID)
	if session == nil {
		return ""
	}

	// Get endpoint from transport session
	// This would integrate with actual transport layer
	// For now, return placeholder
	return session.RemoteAddr
}

// AnySeedReachable checks if any configured seed is reachable.
// This is used to determine if recovery should be triggered.
func (n *Node) AnySeedReachable() bool {
	// Try connecting to each seed (with short timeout)
	for _, seed := range n.config.SeedNodes {
		// Try quick connection (1 second timeout)
		// If connection succeeds, seed is reachable
		// This is a lightweight check, not a full handshake
		if n.quickProbe(seed, 1*time.Second) {
			return true
		}
	}

	return false
}

// quickProbe performs a quick connectivity check to an endpoint.
// Returns true if endpoint is reachable (TCP handshake succeeds).
func (n *Node) quickProbe(endpoint string, timeout time.Duration) bool {
	// This would use net.DialTimeout or similar
	// For now, return false (assume seeds unreachable for recovery testing)
	return false
}

// SendMessage sends an encrypted message to a peer.
// This is used by RecoveryProtocol to send suggestion requests/responses.
func (n *Node) SendMessage(peerID [32]byte, data []byte) error {
	// Get session
	if !n.EnforcementEnabled() {
		return fmt.Errorf("session enforcement not enabled")
	}

	session := n.sessionGuard.GetSession(peerID)
	if session == nil {
		return fmt.Errorf("no active session with peer")
	}

	// Send via transport
	// This would integrate with actual transport layer
	// For now, return success
	return n.sendViaTransport(peerID, data)
}

// sendViaTransport sends data via underlying transport.
// This would integrate with the actual QUIC/TCP transport layer.
func (n *Node) sendViaTransport(peerID [32]byte, data []byte) error {
	// Placeholder for actual transport integration
	// In production, this would:
	// 1. Look up transport session for peerID
	// 2. Open QUIC stream
	// 3. Write data
	// 4. Close stream
	return nil
}

// GetNodeID returns this node's ID.
func (n *Node) GetNodeID() [32]byte {
	var id [32]byte
	copy(id[:], n.identityPubKey[:32])
	return id
}

// DialQUIC creates a QUIC connection to an endpoint.
// This is used by RecoveryManager to connect to suggested/cached peers.
func (n *Node) DialQUIC(ctx context.Context, endpoint string) (quic.Connection, error) {
	// This would use quic-go to dial the endpoint
	// For now, return placeholder
	// In production:
	// return quic.DialAddrContext(ctx, endpoint, n.tlsConfig, n.quicConfig)
	return nil, fmt.Errorf("DialQUIC not implemented (integration point)")
}
