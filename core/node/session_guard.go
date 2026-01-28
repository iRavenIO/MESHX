package node

import (
	"crypto/ed25519"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/metrics"
	"go.uber.org/zap"
)

// SessionGuard enforces identity-gated session admission control.
// This is the HARD GATE for Phase 8: no peer may participate in the network
// without a valid, verified identity from the PeerIdentityCache.
//
// Security Properties:
// - Fail-closed always (no fallback, no soft allow)
// - No session without verified identity
// - Sessions auto-invalidate on certificate expiry
// - Sessions auto-invalidate on cache eviction
// - All decisions are event-driven (no polling)
//
// Philosophy:
// - Zero trust: every peer must prove identity
// - Admin authorization is permanent requirement
// - No central dependency at runtime
// - Survives network partitions
type SessionGuard struct {
	mu sync.RWMutex

	// Identity cache (source of truth for verified peers)
	identityCache *PeerIdentityCache

	// Active sessions (identity-verified peers)
	// Only peers in this map may send/receive messages
	activeSessions map[gossip.NodeID]*GuardedSession

	// Configuration
	logger *zap.Logger
}

// GuardedSession represents an active, identity-verified session.
// This binds the network session to the cryptographic identity.
type GuardedSession struct {
	// Identity
	PeerID    gossip.NodeID
	PublicKey ed25519.PublicKey

	// Certificate metadata
	AllowedRoles []string
	Platform     string
	Region       string
	CertExpiry   time.Time

	// Session metadata
	EstablishedAt time.Time
	LastActivity  time.Time

	// Session key for encrypted messaging
	SessionKey [32]byte // Derived from ECDH(localPriv, peerPub)

	// Replay protection
	SendCounter    uint64 // Outbound message counter
	RecvCounter    uint64 // Inbound message counter
	RecvCounterMax uint64 // Max received counter (for gap detection)
}

// SessionAdmissionDecision represents the result of a session admission check.
type SessionAdmissionDecision int

const (
	// AdmitSession allows the session to proceed
	AdmitSession SessionAdmissionDecision = iota

	// DenyNoIdentity rejects because peer has no verified identity
	DenyNoIdentity

	// DenyCertExpired rejects because certificate expired
	DenyCertExpired

	// DenyCacheEvicted rejects because identity was evicted from cache
	DenyCacheEvicted

	// DenyNotInAllowedSet rejects because peer not in active sessions
	DenyNotInAllowedSet
)

// String returns human-readable decision reason.
func (d SessionAdmissionDecision) String() string {
	switch d {
	case AdmitSession:
		return "ADMIT"
	case DenyNoIdentity:
		return "DENY_NO_IDENTITY"
	case DenyCertExpired:
		return "DENY_CERT_EXPIRED"
	case DenyCacheEvicted:
		return "DENY_CACHE_EVICTED"
	case DenyNotInAllowedSet:
		return "DENY_NOT_IN_ALLOWED_SET"
	default:
		return "DENY_UNKNOWN"
	}
}

// NewSessionGuard creates a new identity-gated session guard.
func NewSessionGuard(identityCache *PeerIdentityCache, logger *zap.Logger) *SessionGuard {
	if logger == nil {
		logger = zap.NewNop()
	}

	return &SessionGuard{
		identityCache:  identityCache,
		activeSessions: make(map[gossip.NodeID]*GuardedSession),
		logger:         logger,
	}
}

// AdmitSession attempts to admit a peer session after identity verification.
// This is called AFTER successful HandshakeIdentity verification.
//
// Returns GuardedSession on success, error on denial.
// This is the ONLY way to create an active session.
func (sg *SessionGuard) AdmitSession(peerID gossip.NodeID, sessionKey [32]byte) (*GuardedSession, error) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	// Check if peer has verified identity in cache
	identity := sg.identityCache.Get(peerID)
	if identity == nil {
		// METRIC: Session denied (no identity)
		metrics.SessionDenied("deny_no_identity")

		sg.logger.Debug("Session admission denied: no verified identity",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.String("reason", DenyNoIdentity.String()))
		return nil, fmt.Errorf("peer has no verified identity")
	}

	// Check certificate not expired
	now := time.Now()
	if now.After(identity.CertExpiry) {
		// METRIC: Session denied (expired cert)
		metrics.SessionDenied("deny_expired")

		sg.logger.Debug("Session admission denied: certificate expired",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.Time("cert_expiry", identity.CertExpiry),
			zap.String("reason", DenyCertExpired.String()))
		return nil, fmt.Errorf("certificate expired at %s", identity.CertExpiry)
	}

	// Create guarded session
	session := &GuardedSession{
		PeerID:        peerID,
		PublicKey:     identity.PublicKey,
		AllowedRoles:  identity.AllowedRoles,
		Platform:      identity.Platform,
		Region:        identity.Region,
		CertExpiry:    identity.CertExpiry,
		EstablishedAt: now,
		LastActivity:  now,
		SessionKey:    sessionKey,
		SendCounter:   0,
		RecvCounter:   0,
		RecvCounterMax: 0,
	}

	// Add to active sessions
	sg.activeSessions[peerID] = session

	// METRIC: Session admitted successfully
	metrics.SessionAdmitted()

	// METRIC: Update active session count
	metrics.SetActiveSessions(len(sg.activeSessions))

	sg.logger.Debug("Session admitted",
		zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
		zap.Strings("allowed_roles", identity.AllowedRoles),
		zap.String("platform", identity.Platform),
		zap.Time("cert_expiry", identity.CertExpiry))

	return session, nil
}

// CheckSession verifies if a peer is allowed to send/receive messages.
// This is called on EVERY incoming message to enforce identity gating.
//
// Returns:
// - AdmitSession if peer has active, valid session
// - Deny* if peer is not authorized
//
// CRITICAL: All message processing MUST call this first.
func (sg *SessionGuard) CheckSession(peerID gossip.NodeID) SessionAdmissionDecision {
	sg.mu.RLock()
	defer sg.mu.RUnlock()

	// Check if peer has active session
	session, ok := sg.activeSessions[peerID]
	if !ok {
		return DenyNotInAllowedSet
	}

	// Check certificate not expired
	now := time.Now()
	if now.After(session.CertExpiry) {
		return DenyCertExpired
	}

	// Check identity still in cache (not evicted)
	identity := sg.identityCache.Get(peerID)
	if identity == nil {
		return DenyCacheEvicted
	}

	return AdmitSession
}

// GetSession retrieves an active session for message encryption/decryption.
// Returns nil if session not active or invalid.
func (sg *SessionGuard) GetSession(peerID gossip.NodeID) *GuardedSession {
	sg.mu.RLock()
	defer sg.mu.RUnlock()

	// Check admission first
	decision := sg.CheckSession(peerID)
	if decision != AdmitSession {
		return nil
	}

	return sg.activeSessions[peerID]
}

// TerminateSession forcibly terminates a session.
// This is called when:
// - Certificate expires
// - Identity evicted from cache
// - Admin revokes certificate
// - Network connection closed
func (sg *SessionGuard) TerminateSession(peerID gossip.NodeID, reason string) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	session, ok := sg.activeSessions[peerID]
	if !ok {
		return // Already terminated
	}

	delete(sg.activeSessions, peerID)

	// METRIC: Session terminated
	metrics.SessionTerminated(reason)

	// METRIC: Update active session count
	metrics.SetActiveSessions(len(sg.activeSessions))

	sg.logger.Debug("Session terminated",
		zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
		zap.String("reason", reason),
		zap.Duration("session_duration", time.Since(session.EstablishedAt)))
}

// UpdateActivity updates last activity timestamp for a session.
// Called on every message send/receive.
func (sg *SessionGuard) UpdateActivity(peerID gossip.NodeID) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	session, ok := sg.activeSessions[peerID]
	if !ok {
		return
	}

	session.LastActivity = time.Now()
}

// EvictExpiredSessions removes sessions with expired certificates.
// This should be called periodically (e.g., every 5 minutes).
//
// Returns number of sessions evicted.
func (sg *SessionGuard) EvictExpiredSessions() int {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	now := time.Now()
	evicted := 0

	// Collect expired sessions
	toEvict := make([]gossip.NodeID, 0)
	for peerID, session := range sg.activeSessions {
		// Check certificate expiry
		if now.After(session.CertExpiry) {
			toEvict = append(toEvict, peerID)
			continue
		}

		// Check if identity still in cache
		identity := sg.identityCache.Get(peerID)
		if identity == nil {
			toEvict = append(toEvict, peerID)
			continue
		}
	}

	// Evict expired sessions
	for _, peerID := range toEvict {
		sg.logger.Debug("Evicting expired session",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])))
		delete(sg.activeSessions, peerID)
		evicted++

		// METRIC: Session terminated (expired)
		metrics.SessionTerminated("expired")
	}

	if evicted > 0 {
		// METRIC: Update active session count
		metrics.SetActiveSessions(len(sg.activeSessions))
	}

	return evicted
}

// ActiveSessionCount returns the number of active sessions.
func (sg *SessionGuard) ActiveSessionCount() int {
	sg.mu.RLock()
	defer sg.mu.RUnlock()
	return len(sg.activeSessions)
}

// GetActivePeers returns list of active peer IDs.
func (sg *SessionGuard) GetActivePeers() []gossip.NodeID {
	sg.mu.RLock()
	defer sg.mu.RUnlock()

	peers := make([]gossip.NodeID, 0, len(sg.activeSessions))
	for peerID := range sg.activeSessions {
		peers = append(peers, peerID)
	}
	return peers
}

// IncrementSendCounter increments the send counter and returns the new value.
// Used for replay protection in encrypted messaging.
func (sg *SessionGuard) IncrementSendCounter(peerID gossip.NodeID) (uint64, error) {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	session, ok := sg.activeSessions[peerID]
	if !ok {
		return 0, fmt.Errorf("no active session for peer")
	}

	session.SendCounter++
	return session.SendCounter, nil
}

// CheckRecvCounter checks if a received message counter is valid (not replayed).
// Returns error if counter indicates replay attack.
func (sg *SessionGuard) CheckRecvCounter(peerID gossip.NodeID, recvCounter uint64) error {
	sg.mu.Lock()
	defer sg.mu.Unlock()

	session, ok := sg.activeSessions[peerID]
	if !ok {
		return fmt.Errorf("no active session for peer")
	}

	// Check for replay (counter must be strictly increasing)
	if recvCounter <= session.RecvCounterMax {
		sg.logger.Warn("Replay attack detected",
			zap.String("peer_id", fmt.Sprintf("%x", peerID[:8])),
			zap.Uint64("recv_counter", recvCounter),
			zap.Uint64("expected_min", session.RecvCounterMax+1))
		return fmt.Errorf("replay attack: counter %d <= max %d", recvCounter, session.RecvCounterMax)
	}

	// Update max counter
	session.RecvCounterMax = recvCounter
	session.RecvCounter = recvCounter

	return nil
}

// Enforcement Boundaries Documentation:
//
// SESSION GUARD ENFORCEMENT POINTS:
//
// 1. Session Establishment (MANDATORY)
//    - core/node/handshake.go: PerformHandshake() → AdmitSession()
//    - No session created without successful HandshakeIdentity verification
//
// 2. Message Reception (MANDATORY)
//    - core/gossip/*.go: All message handlers → CheckSession()
//    - core/controlplane/*.go: Admin command propagation → CheckSession()
//    - No message processed without active session
//
// 3. Stream Creation (MANDATORY)
//    - core/node/*.go: Stream accept → CheckSession()
//    - No stream accepted from unverified peer
//
// 4. Periodic Cleanup (RECOMMENDED)
//    - Node.Run(): EvictExpiredSessions() every 5 minutes
//    - Prevents stale sessions accumulating
//
// 5. Revocation Handling (FUTURE)
//    - Node.handleRevokeNode(): TerminateSession() on AdminCommand
//    - Immediate disconnection on revocation
//
// CRITICAL INVARIANT:
// There must be NO code path where a peer message is processed without
// first passing through CheckSession(). Any violation is a security bug.
