package node

import (
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"go.uber.org/zap"
)

// Phase 8 Sprint 4: Session enforcement fields
// These fields must be added to the Node structure:
//
// sessionGuard    *SessionGuard              // Identity-gated session enforcement
// identityCache   *PeerIdentityCache         // Verified peer identities
// membershipCert  *controlplane.MembershipCertificate  // This node's certificate
//
// Add to Node struct in node.go after line 79 (after adminState)

// InitializeSessionEnforcement initializes Phase 8 session enforcement.
// This MUST be called during node creation to enable identity-gated sessions.
//
// Parameters:
// - membershipCert: This node's admin-signed membership certificate
// - cacheSize: Max verified identities to cache (default 10,000)
// - cacheTTL: Identity cache TTL (default 1 hour)
//
// Returns error if enforcement cannot be initialized.
func (n *Node) InitializeSessionEnforcement(membershipCert *controlplane.MembershipCertificate, cacheSize int, cacheTTL time.Duration) error {
	if membershipCert == nil {
		return fmt.Errorf("membership certificate required for session enforcement")
	}

	// Apply defaults
	if cacheSize <= 0 {
		cacheSize = 10000
	}
	if cacheTTL <= 0 {
		cacheTTL = 1 * time.Hour
	}

	// Validate certificate
	adminPubKey := n.getAdminPublicKey()
	if adminPubKey == nil {
		return fmt.Errorf("admin public key not configured (cannot verify certificates)")
	}

	now := time.Now()
	if err := membershipCert.Validate(*adminPubKey, now); err != nil {
		return fmt.Errorf("invalid membership certificate: %w", err)
	}

	// Create identity cache
	n.identityCache = NewPeerIdentityCache(cacheSize, cacheTTL)

	// Create session guard
	n.sessionGuard = NewSessionGuard(n.identityCache, n.logger)

	// Store membership certificate
	n.membershipCert = membershipCert

	n.logger.Info("Session enforcement initialized",
		zap.Int("cache_size", cacheSize),
		zap.Duration("cache_ttl", cacheTTL),
		zap.Time("cert_expiry", membershipCert.ExpiresAt))

	return nil
}

// EnforcementEnabled returns true if session enforcement is active.
// When enabled, all network operations require identity verification.
func (n *Node) EnforcementEnabled() bool {
	return n.sessionGuard != nil && n.identityCache != nil && n.membershipCert != nil
}

// StartPeriodicSessionMaintenance starts periodic session cleanup.
// This should be called in Node.Run() to evict expired sessions.
//
// Cleanup interval: 5 minutes (configurable)
// Evicts:
// - Sessions with expired certificates
// - Sessions whose identity was evicted from cache
func (n *Node) StartPeriodicSessionMaintenance(interval time.Duration) {
	if !n.EnforcementEnabled() {
		n.logger.Warn("Session enforcement not enabled, skipping periodic maintenance")
		return
	}

	if interval <= 0 {
		interval = 5 * time.Minute
	}

	n.wg.Add(1)
	go func() {
		defer n.wg.Done()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-n.ctx.Done():
				return

			case <-ticker.C:
				// Evict expired sessions
				sessionsEvicted := n.sessionGuard.EvictExpiredSessions()
				if sessionsEvicted > 0 {
					n.logger.Debug("Evicted expired sessions",
						zap.Int("count", sessionsEvicted))
				}

				// Evict expired identities
				identitiesEvicted := n.identityCache.EvictExpired()
				if identitiesEvicted > 0 {
					n.logger.Debug("Evicted expired identities",
						zap.Int("count", identitiesEvicted))
				}
			}
		}
	}()

	n.logger.Info("Periodic session maintenance started",
		zap.Duration("interval", interval))
}

// TerminateSession forcibly terminates a peer session.
// This is called on:
// - Certificate revocation (AdminCommand REVOKE_NODE)
// - Network connection closed
// - Explicit eviction by operator
func (n *Node) TerminateSession(peerID [32]byte, reason string) {
	if !n.EnforcementEnabled() {
		return
	}

	n.sessionGuard.TerminateSession(peerID, reason)
}

// GetActiveSessionCount returns the number of active sessions.
// Used for monitoring and metrics.
func (n *Node) GetActiveSessionCount() int {
	if !n.EnforcementEnabled() {
		return 0
	}

	return n.sessionGuard.ActiveSessionCount()
}

// GetActivePeers returns the list of active peer IDs.
// Used for debugging and monitoring.
func (n *Node) GetActivePeers() []gossip.NodeID {
	if !n.EnforcementEnabled() {
		return nil
	}

	return n.sessionGuard.GetActivePeers()
}
