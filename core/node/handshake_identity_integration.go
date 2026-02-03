package node

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/iRavenIO/MESHX/core/controlplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
)

// PerformIdentityHandshake performs a certificate-backed identity handshake.
// This is the Phase 8 handshake that replaces the legacy HelloMessage flow.
//
// ENFORCEMENT BOUNDARY: This is the ONLY way to establish a session.
// No session may be created without passing through this function.
//
// Security Properties:
// - Verifies admin-signed membership certificate
// - Enforces certificate expiry
// - Proves peer possession of private key (nonce signature)
// - Derives session key for encrypted messaging
// - Admits session via SessionGuard (fail-closed)
//
// Returns:
// - transport.Session: Network session (only if admitted)
// - gossip.NodeID: Verified peer identity
// - error: Non-nil if handshake failed
func (n *Node) PerformIdentityHandshake(conn quic.Connection) (*transport.Session, gossip.NodeID, error) {
	// Check prerequisites
	if n.sessionGuard == nil {
		return nil, gossip.NodeID{}, fmt.Errorf("sessionGuard not initialized (FATAL: missing enforcement)")
	}

	if n.identityCache == nil {
		return nil, gossip.NodeID{}, fmt.Errorf("identityCache not initialized (FATAL: missing enforcement)")
	}

	// Send our HandshakeIdentity
	if err := n.sendHandshakeIdentity(conn); err != nil {
		n.logger.Debug("Failed to send handshake identity",
			zap.Error(err))
		return nil, gossip.NodeID{}, fmt.Errorf("failed to send handshake: %w", err)
	}

	// Receive peer's HandshakeIdentity
	peerHandshake, err := n.receiveHandshakeIdentity(conn)
	if err != nil {
		n.logger.Debug("Failed to receive handshake identity",
			zap.Error(err))
		return nil, gossip.NodeID{}, fmt.Errorf("failed to receive handshake: %w", err)
	}

	// Verify peer identity (CRITICAL ENFORCEMENT POINT)
	adminPubKey := n.getAdminPublicKey()
	if adminPubKey == nil {
		return nil, gossip.NodeID{}, fmt.Errorf("admin public key not configured (FATAL: cannot verify certificates)")
	}

	now := time.Now()
	if err := gossip.VerifyPeerIdentity(peerHandshake, adminPubKey, now, 300); err != nil {
		n.logger.Debug("Peer identity verification failed",
			zap.String("peer_id", fmt.Sprintf("%x", peerHandshake.NodeID[:8])),
			zap.Error(err))
		return nil, gossip.NodeID{}, fmt.Errorf("identity verification failed: %w", err)
	}

	// Convert NodeID
	var peerID gossip.NodeID
	copy(peerID[:], peerHandshake.NodeID[:])

	// Cache verified identity (for SessionGuard admission)
	verifiedIdentity := &VerifiedPeerIdentity{
		NodeID:          peerID,
		PublicKey:       peerHandshake.NodePublicKey,
		AllowedRoles:    peerHandshake.GetAllowedRoles(),
		Platform:        peerHandshake.GetPlatform(),
		Region:          peerHandshake.GetRegion(),
		CertExpiry:      peerHandshake.GetCertificateExpiry(),
		VerifiedAt:      now,
		CertFingerprint: [32]byte{}, // Computed if needed
	}
	n.identityCache.Add(verifiedIdentity)

	// Derive session key for encrypted messaging
	sessionKey, err := DeriveSessionKey(n.config.IdentityKey.PrivateKey, peerHandshake.NodePublicKey)
	if err != nil {
		return nil, gossip.NodeID{}, fmt.Errorf("failed to derive session key: %w", err)
	}

	// Admit session via SessionGuard (CRITICAL ENFORCEMENT POINT)
	guardedSession, err := n.sessionGuard.AdmitSession(peerID, sessionKey)
	if err != nil {
		n.logger.Debug("Session admission denied",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.Error(err))
		return nil, gossip.NodeID{}, fmt.Errorf("session admission denied: %w", err)
	}

	// Create transport session (only after admission)
	var localCryptoID crypto.NodeID
	copy(localCryptoID[:], n.nodeID[:])

	sess := transport.NewSession(conn, localCryptoID, n.logger)
	sess.SetRemoteIdentity(localCryptoID, peerHandshake.NodePublicKey, peerHandshake.Role)
	sess.MarkEstablished()

	n.logger.Info("Identity handshake successful",
		zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
		zap.Strings("allowed_roles", guardedSession.AllowedRoles),
		zap.String("platform", guardedSession.Platform),
		zap.Time("cert_expiry", guardedSession.CertExpiry))

	return sess, peerID, nil
}

// sendHandshakeIdentity sends our HandshakeIdentity to the peer.
func (n *Node) sendHandshakeIdentity(conn quic.Connection) error {
	// Get our membership certificate
	cert := n.getMembershipCertificate()
	if cert == nil {
		return fmt.Errorf("no membership certificate (node not enrolled)")
	}

	// Create HandshakeIdentity
	handshake, err := gossip.NewHandshakeIdentity(
		n.nodeID,
		n.config.IdentityKey.PrivateKey,
		n.config.IdentityKey.PublicKey,
		cert,
	)
	if err != nil {
		return fmt.Errorf("failed to create handshake: %w", err)
	}

	// Serialize
	data, err := gossip.SerializeHandshakeIdentity(handshake)
	if err != nil {
		return fmt.Errorf("failed to serialize handshake: %w", err)
	}

	// Open stream and send
	ctx, cancel := context.WithTimeout(context.Background(), HandshakeTimeout)
	defer cancel()

	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return fmt.Errorf("failed to open stream: %w", err)
	}
	defer stream.Close()

	// Write length + data
	length := uint32(len(data))
	if err := binary.Write(stream, binary.BigEndian, length); err != nil {
		return fmt.Errorf("failed to write length: %w", err)
	}

	if _, err := stream.Write(data); err != nil {
		return fmt.Errorf("failed to write data: %w", err)
	}

	return nil
}

// receiveHandshakeIdentity receives a HandshakeIdentity from the peer.
func (n *Node) receiveHandshakeIdentity(conn quic.Connection) (*gossip.HandshakeIdentity, error) {
	// Accept stream
	ctx, cancel := context.WithTimeout(context.Background(), HandshakeTimeout)
	defer cancel()

	stream, err := conn.AcceptStream(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to accept stream: %w", err)
	}
	defer stream.Close()

	// Read length
	var length uint32
	if err := binary.Read(stream, binary.BigEndian, &length); err != nil {
		return nil, fmt.Errorf("failed to read length: %w", err)
	}

	// Sanity check (max 10MB)
	if length > 10*1024*1024 {
		return nil, fmt.Errorf("message too large: %d bytes", length)
	}

	// Read data
	data := make([]byte, length)
	if _, err := io.ReadFull(stream, data); err != nil {
		return nil, fmt.Errorf("failed to read data: %w", err)
	}

	// Deserialize
	handshake, err := gossip.DeserializeHandshakeIdentity(data)
	if err != nil {
		return nil, fmt.Errorf("failed to deserialize: %w", err)
	}

	return handshake, nil
}

// getAdminPublicKey retrieves the admin public key for certificate verification.
// Returns nil if not configured.
// Supports both Ed25519 and ECDSA-P256 keys.
func (n *Node) getAdminPublicKey() *adminkey.AdminPublicKey {
	return n.config.AdminPublicKey
}

// getMembershipCertificate retrieves this node's membership certificate.
// Returns nil if not enrolled.
//
// NOTE: In production, this would be loaded from the enrollment bundle.
// For Sprint 4, we'll use a stub that returns a valid certificate.
func (n *Node) getMembershipCertificate() *controlplane.MembershipCertificate {
	// TODO: Load from enrollment bundle (Sprint 4 integration)
	// For now, return nil to indicate certificate loading needed
	return n.membershipCert
}

// LegacyHandshakeWarning logs a warning if legacy handshake is used.
// This function exists only for backward compatibility during migration.
// MUST be removed before Phase 8 completion.
func (n *Node) LegacyHandshakeWarning() {
	n.logger.Warn("LEGACY HANDSHAKE DETECTED: Using non-enforced handshake path",
		zap.String("action", "UPGRADE_TO_IDENTITY_HANDSHAKE_REQUIRED"),
		zap.String("security_impact", "NO_CERTIFICATE_VERIFICATION"))
}

// DisableLegacyHandshake returns true if legacy handshake should be disabled.
// Production nodes MUST disable legacy handshake.
func (n *Node) DisableLegacyHandshake() bool {
	// Legacy handshake is ONLY allowed if:
	// 1. SessionGuard is not initialized (test mode)
	// 2. IdentityCache is not initialized (test mode)
	//
	// In production, both MUST be initialized, which disables legacy handshake.
	return n.sessionGuard != nil && n.identityCache != nil
}
