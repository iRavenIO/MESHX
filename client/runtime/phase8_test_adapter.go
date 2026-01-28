package runtime

// phase8TestAdapter is a FAITHFUL implementation of Phase8API for testing.
//
// This is NOT a mock. It enforces real session semantics:
//   - Sessions are only admitted if certificate is valid
//   - Sessions are terminated on explicit revocation
//   - Gossip requires active sessions
//   - Message size limits are enforced
//
// This simulates Phase 8's SessionGuard behavior in a self-contained way.

import (
	"context"
	"crypto/ed25519"
	"errors"
	"sync"
	"time"
)

// testSessionState tracks test session lifecycle.
type testSessionState struct {
	handle     SessionHandle
	cert       string
	createdAt  time.Time
	terminated bool
	terminatedAt time.Time
}

// phase8TestAdapter faithfully simulates Phase 8 core for testing.
type phase8TestAdapter struct {
	mu         sync.RWMutex
	sessions   map[string]*testSessionState
	revoked    map[string]bool           // nodeID → revoked
	validCerts map[string]time.Time      // cert string → expiry time
	nextSeqID  int
	// Configurable failure injection
	dialError     error   // If set, DialPeer always returns this error
	sendError     error   // If set, SendGossip always returns this error
}

func newPhase8TestAdapter() *phase8TestAdapter {
	return &phase8TestAdapter{
		sessions:   make(map[string]*testSessionState),
		revoked:    make(map[string]bool),
		validCerts: make(map[string]time.Time),
		nextSeqID:  1,
	}
}

// RegisterValidCert registers a certificate as valid until expiry.
// Simulates admin having issued this certificate.
func (a *phase8TestAdapter) RegisterValidCert(cert string, expiresAt time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.validCerts[cert] = expiresAt
}

// RevokeCert simulates admin revoking a certificate.
// Terminates any active sessions using this cert.
func (a *phase8TestAdapter) RevokeCert(cert string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Find sessions with this cert and terminate them
	for _, sess := range a.sessions {
		if sess.cert == cert && !sess.terminated {
			sess.terminated = true
			sess.terminatedAt = time.Now()
		}
	}

	// Remove from valid certs
	delete(a.validCerts, cert)
}

// TerminateSession forcibly terminates a session (simulates Phase 8 expiry).
func (a *phase8TestAdapter) TerminateSession(sessionID string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if sess, exists := a.sessions[sessionID]; exists {
		sess.terminated = true
		sess.terminatedAt = time.Now()
	}
}

// SetDialError configures DialPeer to always fail with this error.
func (a *phase8TestAdapter) SetDialError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dialError = err
}

// SetSendError configures SendGossip to always fail with this error.
func (a *phase8TestAdapter) SetSendError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sendError = err
}

// ClearErrors removes all injected errors.
func (a *phase8TestAdapter) ClearErrors() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dialError = nil
	a.sendError = nil
}

// --- Phase8API Interface Implementation ---

func (a *phase8TestAdapter) DialPeer(_ context.Context, endpoint string, cert string, _ ed25519.PrivateKey) (SessionHandle, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Check injected error
	if a.dialError != nil {
		return SessionHandle{}, a.dialError
	}

	// Simulate SessionGuard: verify certificate
	expiry, valid := a.validCerts[cert]
	if !valid {
		// Certificate not registered — simulates "unknown certificate" rejection
		return SessionHandle{}, errors.New("session denied: certificate not recognized")
	}

	// Check certificate expiry
	if time.Now().After(expiry) {
		return SessionHandle{}, errors.New("session denied: certificate expired")
	}

	// Check revocation
	if a.revoked[cert] {
		return SessionHandle{}, errors.New("session denied: certificate revoked")
	}

	// Admit session
	sessionID := generateSessionID(a.nextSeqID)
	a.nextSeqID++

	a.sessions[sessionID] = &testSessionState{
		handle:    NewSessionHandle(sessionID, endpoint),
		cert:      cert,
		createdAt: time.Now(),
	}

	return NewSessionHandle(sessionID, endpoint), nil
}

func (a *phase8TestAdapter) GetSessionStatus(handle SessionHandle) SessionStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()

	sess, exists := a.sessions[handle.ID()]
	if !exists {
		return StatusUnknown
	}

	if sess.terminated {
		return StatusTerminated
	}

	return StatusActive
}

func (a *phase8TestAdapter) GetActivePeerCount() int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	count := 0
	for _, sess := range a.sessions {
		if !sess.terminated {
			count++
		}
	}
	return count
}

func (a *phase8TestAdapter) SendGossip(_ context.Context, handle SessionHandle, message []byte) error {
	a.mu.RLock()
	sendErr := a.sendError
	a.mu.RUnlock()

	if sendErr != nil {
		return sendErr
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	// Check session is active (simulates Phase 8 CheckSession gate)
	sess, exists := a.sessions[handle.ID()]
	if !exists {
		return ErrNoActiveSession
	}
	if sess.terminated {
		return ErrSessionTerminated
	}

	// Check message size
	if len(message) > GossipSizeLimit {
		return ErrMessageTooLarge
	}

	// Simulates successful send (encryption + replay handled by Phase 8)
	return nil
}

func (a *phase8TestAdapter) ReceiveGossip(ctx context.Context, handle SessionHandle) ([]byte, error) {
	a.mu.RLock()
	sess, exists := a.sessions[handle.ID()]
	if !exists {
		a.mu.RUnlock()
		return nil, ErrNoActiveSession
	}
	if sess.terminated {
		a.mu.RUnlock()
		return nil, ErrSessionTerminated
	}
	a.mu.RUnlock()

	// Simulate waiting for a message (or context cancel)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Millisecond):
		// Simulate receiving a validated message
		return []byte("validated_gossip_from_peer"), nil
	}
}

func (a *phase8TestAdapter) CloseSession(handle SessionHandle) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	sess, exists := a.sessions[handle.ID()]
	if !exists {
		return ErrInvalidHandle
	}

	sess.terminated = true
	sess.terminatedAt = time.Now()
	return nil
}

// generateSessionID creates a deterministic session ID for testing.
func generateSessionID(seq int) string {
	return "test_session_" + intToStr(seq)
}

// intToStr converts an integer to string without importing strconv.
func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	result := ""
	for n > 0 {
		digit := n % 10
		result = string(rune('0'+digit)) + result
		n /= 10
	}
	return result
}
