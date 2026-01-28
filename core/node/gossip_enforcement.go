package node

import (
	"fmt"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
)

// GossipEnforcementGuard wraps gossip message handling with session enforcement.
// This ensures NO gossip message is processed without identity verification.
//
// ENFORCEMENT BOUNDARY: All gossip receive paths MUST go through this guard.
type GossipEnforcementGuard struct {
	sessionGuard *SessionGuard
	logger       *zap.Logger
}

// NewGossipEnforcementGuard creates a new gossip enforcement guard.
func NewGossipEnforcementGuard(sessionGuard *SessionGuard, logger *zap.Logger) *GossipEnforcementGuard {
	return &GossipEnforcementGuard{
		sessionGuard: sessionGuard,
		logger:       logger,
	}
}

// CheckGossipMessage verifies a peer has a valid session before processing gossip.
//
// Returns:
// - nil if peer has valid session (message may be processed)
// - error if peer has no session or session invalid (message MUST be rejected)
//
// CRITICAL: This function MUST be called before any gossip message processing.
func (g *GossipEnforcementGuard) CheckGossipMessage(peerID gossip.NodeID) error {
	if g.sessionGuard == nil {
		// Enforcement not initialized (test mode only)
		// Production nodes MUST have sessionGuard initialized
		return nil
	}

	// Check session validity
	decision := g.sessionGuard.CheckSession(peerID)
	if decision != AdmitSession {
		g.logger.Debug("Rejected gossip message from unauthenticated peer",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.String("reason", decision.String()))

		// METRIC: Message denied
		metrics.MessageProcessed("gossip", "denied")

		return fmt.Errorf("session check failed: %s", decision)
	}

	// Update activity timestamp
	g.sessionGuard.UpdateActivity(peerID)

	// METRIC: Message accepted
	metrics.MessageProcessed("gossip", "success")

	return nil
}

// EncryptGossipMessage encrypts a gossip message for a peer.
// Returns encrypted message bytes, or error if session invalid.
func (g *GossipEnforcementGuard) EncryptGossipMessage(peerID gossip.NodeID, plaintext []byte) ([]byte, error) {
	if g.sessionGuard == nil {
		// Enforcement not initialized (test mode)
		return plaintext, nil
	}

	// Get session
	session := g.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session for peer")
	}

	// Increment send counter
	counter, err := g.sessionGuard.IncrementSendCounter(peerID)
	if err != nil {
		return nil, fmt.Errorf("failed to increment counter: %w", err)
	}

	// Encrypt message
	encrypted, err := EncryptMessage(session.SessionKey, counter, plaintext)
	if err != nil {
		return nil, fmt.Errorf("encryption failed: %w", err)
	}

	// Serialize
	return SerializeEncryptedMessage(encrypted), nil
}

// DecryptGossipMessage decrypts a gossip message from a peer.
// Returns plaintext, or error if decryption fails or replay detected.
func (g *GossipEnforcementGuard) DecryptGossipMessage(peerID gossip.NodeID, ciphertext []byte) ([]byte, error) {
	if g.sessionGuard == nil {
		// Enforcement not initialized (test mode)
		return ciphertext, nil
	}

	// Get session
	session := g.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session for peer")
	}

	// Deserialize encrypted message
	encrypted, err := DeserializeEncryptedMessage(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("deserialization failed: %w", err)
	}

	// Check replay protection
	if err := g.sessionGuard.CheckRecvCounter(peerID, encrypted.Counter); err != nil {
		return nil, fmt.Errorf("replay check failed: %w", err)
	}

	// Decrypt message
	plaintext, err := DecryptMessage(session.SessionKey, encrypted)
	if err != nil {
		return nil, fmt.Errorf("decryption failed: %w", err)
	}

	return plaintext, nil
}

// RejectGossipMessage logs rejection of a gossip message.
// This provides observability for enforcement denials.
func (g *GossipEnforcementGuard) RejectGossipMessage(peerID gossip.NodeID, messageType string, reason string) {
	g.logger.Debug("Rejected gossip message",
		zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
		zap.String("message_type", messageType),
		zap.String("reason", reason))
}

// ControlPlaneEnforcementGuard wraps control-plane message handling with session enforcement.
// This ensures NO admin command or config propagation occurs without identity verification.
type ControlPlaneEnforcementGuard struct {
	sessionGuard *SessionGuard
	logger       *zap.Logger
}

// NewControlPlaneEnforcementGuard creates a new control-plane enforcement guard.
func NewControlPlaneEnforcementGuard(sessionGuard *SessionGuard, logger *zap.Logger) *ControlPlaneEnforcementGuard {
	return &ControlPlaneEnforcementGuard{
		sessionGuard: sessionGuard,
		logger:       logger,
	}
}

// CheckAdminMessage verifies a peer has a valid session before processing admin messages.
//
// Returns error if peer has no session or session invalid.
// Admin messages MUST be rejected if this check fails.
func (c *ControlPlaneEnforcementGuard) CheckAdminMessage(peerID gossip.NodeID) error {
	if c.sessionGuard == nil {
		// Enforcement not initialized (test mode only)
		return nil
	}

	// Check session validity
	decision := c.sessionGuard.CheckSession(peerID)
	if decision != AdmitSession {
		c.logger.Debug("Rejected admin message from unauthenticated peer",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.String("reason", decision.String()))

		// METRIC: Message denied
		metrics.MessageProcessed("admin", "denied")

		return fmt.Errorf("session check failed: %s", decision)
	}

	// Update activity
	c.sessionGuard.UpdateActivity(peerID)

	// METRIC: Message accepted
	metrics.MessageProcessed("admin", "success")

	return nil
}

// EncryptAdminMessage encrypts an admin message for a peer.
func (c *ControlPlaneEnforcementGuard) EncryptAdminMessage(peerID gossip.NodeID, plaintext []byte) ([]byte, error) {
	if c.sessionGuard == nil {
		return plaintext, nil
	}

	session := c.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session for peer")
	}

	counter, err := c.sessionGuard.IncrementSendCounter(peerID)
	if err != nil {
		return nil, err
	}

	encrypted, err := EncryptMessage(session.SessionKey, counter, plaintext)
	if err != nil {
		return nil, err
	}

	return SerializeEncryptedMessage(encrypted), nil
}

// DecryptAdminMessage decrypts an admin message from a peer.
func (c *ControlPlaneEnforcementGuard) DecryptAdminMessage(peerID gossip.NodeID, ciphertext []byte) ([]byte, error) {
	if c.sessionGuard == nil {
		return ciphertext, nil
	}

	session := c.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session for peer")
	}

	encrypted, err := DeserializeEncryptedMessage(ciphertext)
	if err != nil {
		return nil, err
	}

	if err := c.sessionGuard.CheckRecvCounter(peerID, encrypted.Counter); err != nil {
		return nil, err
	}

	plaintext, err := DecryptMessage(session.SessionKey, encrypted)
	if err != nil {
		return nil, err
	}

	return plaintext, nil
}

// RejectAdminMessage logs rejection of an admin message.
func (c *ControlPlaneEnforcementGuard) RejectAdminMessage(peerID gossip.NodeID, commandType string, reason string) {
	c.logger.Warn("Rejected admin message",
		zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
		zap.String("command_type", commandType),
		zap.String("reason", reason))
}

// ProfileHintEnforcementGuard enforces identity verification for profile/hint exchange.
// This is for non-authoritative metadata (behavior profiles, network hints).
type ProfileHintEnforcementGuard struct {
	sessionGuard *SessionGuard
	logger       *zap.Logger
}

// NewProfileHintEnforcementGuard creates a new profile/hint enforcement guard.
func NewProfileHintEnforcementGuard(sessionGuard *SessionGuard, logger *zap.Logger) *ProfileHintEnforcementGuard {
	return &ProfileHintEnforcementGuard{
		sessionGuard: sessionGuard,
		logger:       logger,
	}
}

// CheckProfileHint verifies a peer has a valid session before accepting profile/hint.
//
// Profile/hints are non-authoritative, so rejections are silent (no warning logs).
// Returns error if peer has no valid session.
func (p *ProfileHintEnforcementGuard) CheckProfileHint(peerID gossip.NodeID) error {
	if p.sessionGuard == nil {
		return nil
	}

	decision := p.sessionGuard.CheckSession(peerID)
	if decision != AdmitSession {
		// Silent rejection for hints (not authoritative)
		return fmt.Errorf("session check failed: %s", decision)
	}

	p.sessionGuard.UpdateActivity(peerID)
	return nil
}

// EncryptProfileHint encrypts a profile/hint for a peer.
func (p *ProfileHintEnforcementGuard) EncryptProfileHint(peerID gossip.NodeID, plaintext []byte) ([]byte, error) {
	if p.sessionGuard == nil {
		return plaintext, nil
	}

	session := p.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session")
	}

	counter, err := p.sessionGuard.IncrementSendCounter(peerID)
	if err != nil {
		return nil, err
	}

	encrypted, err := EncryptMessage(session.SessionKey, counter, plaintext)
	if err != nil {
		return nil, err
	}

	return SerializeEncryptedMessage(encrypted), nil
}

// DecryptProfileHint decrypts a profile/hint from a peer.
func (p *ProfileHintEnforcementGuard) DecryptProfileHint(peerID gossip.NodeID, ciphertext []byte) ([]byte, error) {
	if p.sessionGuard == nil {
		return ciphertext, nil
	}

	session := p.sessionGuard.GetSession(peerID)
	if session == nil {
		return nil, fmt.Errorf("no active session")
	}

	encrypted, err := DeserializeEncryptedMessage(ciphertext)
	if err != nil {
		return nil, err
	}

	if err := p.sessionGuard.CheckRecvCounter(peerID, encrypted.Counter); err != nil {
		return nil, err
	}

	plaintext, err := DecryptMessage(session.SessionKey, encrypted)
	if err != nil {
		return nil, err
	}

	return plaintext, nil
}
