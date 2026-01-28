package runtime

import (
	"context"
	"errors"
	"fmt"
)

// GossipClient provides gossip participation through Phase 8 enforcement gates.
//
// ALL gossip operations are gated by:
//   1. Session validity check (active Phase 8 session required)
//   2. Message size validation (bounded payload)
//   3. Inflight limit (prevents retry storms)
//   4. Phase 8 enforcement (CheckSession → Encryption → Replay)
//
// Client CANNOT:
//   - Send gossip without active session
//   - Exceed message size limits
//   - Flood with inflight messages
//   - Bypass Phase 8 encryption or replay protection
type GossipClient struct {
	sessionMgr *SessionManager
	phase8     Phase8API
}

// Errors
var (
	ErrGossipSessionRequired = errors.New("active session required for gossip")
	ErrGossipMessageEmpty    = errors.New("gossip message cannot be empty")
)

// NewGossipClient creates a new gossip client.
func NewGossipClient(sessionMgr *SessionManager, phase8 Phase8API) *GossipClient {
	return &GossipClient{
		sessionMgr: sessionMgr,
		phase8:     phase8,
	}
}

// Send sends a gossip message through Phase 8 enforcement gates.
//
// Enforcement chain:
//   1. Session check (client-side: is session still active?)
//   2. Phase 8 session check (server-side: does Phase 8 still consider session valid?)
//   3. Message validation (size, non-empty)
//   4. Inflight limit check
//   5. Phase 8 sends (encryption + replay protection handled by Phase 8)
//
// Returns error if ANY gate fails. No partial sends.
func (gc *GossipClient) Send(ctx context.Context, handle SessionHandle, message []byte) error {
	// Gate 1: Validate handle
	if !handle.IsValid() {
		return ErrInvalidHandle
	}

	// Gate 2: Check session status with Phase 8
	status := gc.sessionMgr.CheckSession(handle)
	if status != StatusActive {
		return fmt.Errorf("%w: session status is %s", ErrGossipSessionRequired, status)
	}

	// Gate 3: Message validation
	if len(message) == 0 {
		return ErrGossipMessageEmpty
	}
	if len(message) > GossipSizeLimit {
		return fmt.Errorf("%w: message size %d exceeds limit %d", ErrMessageTooLarge, len(message), GossipSizeLimit)
	}

	// Gate 4: Inflight limit
	if err := gc.sessionMgr.TrackInflight(handle); err != nil {
		return err
	}
	defer gc.sessionMgr.ReleaseInflight(handle)

	// Gate 5: Send through Phase 8 enforcement
	// Phase 8 performs: CheckSession → Encryption → Replay protection
	// Client CANNOT bypass any of these.
	if err := gc.phase8.SendGossip(ctx, handle, message); err != nil {
		return fmt.Errorf("gossip send failed: %w", err)
	}

	return nil
}

// Receive blocks until a gossip message arrives, fully validated by Phase 8.
// Returned messages have passed:
//   - Session validation (valid sender)
//   - Decryption (authenticated)
//   - Replay protection (sequence check)
//
// Client sees only validated content (no raw network data).
func (gc *GossipClient) Receive(ctx context.Context, handle SessionHandle) ([]byte, error) {
	// Check handle validity
	if !handle.IsValid() {
		return nil, ErrInvalidHandle
	}

	// Check session is active before blocking
	status := gc.sessionMgr.CheckSession(handle)
	if status != StatusActive {
		return nil, fmt.Errorf("%w: cannot receive on %s session", ErrGossipSessionRequired, status)
	}

	// Receive through Phase 8 (messages pre-validated)
	message, err := gc.phase8.ReceiveGossip(ctx, handle)
	if err != nil {
		return nil, err
	}

	// Validate received message (defense-in-depth)
	if len(message) == 0 {
		return nil, fmt.Errorf("received empty gossip message (Phase 8 validation failure)")
	}
	if len(message) > GossipSizeLimit {
		return nil, fmt.Errorf("received oversized gossip message: %d bytes", len(message))
	}

	return message, nil
}

// CanSend checks if gossip sending is possible without actually sending.
// Used for operator visibility into client state.
func (gc *GossipClient) CanSend(handle SessionHandle) bool {
	if !handle.IsValid() {
		return false
	}

	status := gc.sessionMgr.CheckSession(handle)
	return status == StatusActive
}
