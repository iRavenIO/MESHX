package runtime

import (
	"context"
	"crypto/ed25519"
	"time"
)

// Phase8API defines the READ-ONLY interface that clients use to interact with Phase 8 core.
//
// CRITICAL CONSTRAINTS:
//   - This interface contains ONLY exported functions (no access to internals)
//   - SessionGuard is NOT exposed (enforcement is opaque to clients)
//   - Admission decisions are made by Phase 8 core (client cannot influence)
//   - All session operations are read-only queries
//   - Client CANNOT modify enforcement, recovery, or metric behavior
//
// Design Principle:
//   Clients consume trust. They never create it.
//   All enforcement decisions happen INSIDE Phase 8 core.
//   Client sees only: session status, active peers, and opaque error signals.
//
// Integration Note:
//   This interface is implemented by Phase 8 core's exported adapter.
//   Client code depends on this interface ONLY.
//   Phase 8 internals are never imported directly.
type Phase8API interface {
	// DialPeer initiates a connection to a peer endpoint.
	// Returns session handle if Phase 8 SessionGuard admits the session.
	// Returns error if:
	//   - Connection fails (network)
	//   - Handshake fails (identity mismatch)
	//   - SessionGuard denies admission (certificate expired, revoked, etc.)
	//
	// CRITICAL: Client CANNOT influence admission.
	//           SessionGuard decides independently.
	//           Error message is opaque (no detail leakage).
	DialPeer(ctx context.Context, endpoint string, cert string, privKey ed25519.PrivateKey) (SessionHandle, error)

	// GetSessionStatus returns the current status of a session.
	// If session was terminated by Phase 8 (expiry, revocation, etc.),
	// returns StatusTerminated.
	//
	// CRITICAL: Client MUST halt network actions if status != Active.
	GetSessionStatus(handle SessionHandle) SessionStatus

	// GetActivePeerCount returns how many sessions are currently active.
	// This is a summary metric only (no per-peer details exposed).
	//
	// CRITICAL: No topology leakage. Client sees count only, not identities.
	GetActivePeerCount() int

	// SendGossip sends a gossip message through Phase 8 enforcement gates.
	// Message passes through:
	//   1. CheckSession (must have active session)
	//   2. Encryption (per-session AEAD)
	//   3. Replay protection (sequence numbers)
	//
	// Returns error if:
	//   - No active session exists
	//   - Encryption fails
	//   - Message exceeds size limits
	//
	// CRITICAL: Client cannot bypass any enforcement gate.
	SendGossip(ctx context.Context, handle SessionHandle, message []byte) error

	// ReceiveGossip blocks until a gossip message is available.
	// Messages are pre-validated by Phase 8 (session check, decryption, replay).
	// Client only sees already-validated message content.
	//
	// Returns error if:
	//   - Session terminated while waiting
	//   - Context canceled
	ReceiveGossip(ctx context.Context, handle SessionHandle) ([]byte, error)

	// CloseSession gracefully closes a session.
	// Notifies Phase 8 core to clean up session state.
	CloseSession(handle SessionHandle) error
}

// SessionHandle is an opaque token representing a Phase 8 session.
// Client cannot extract session internals from this handle.
type SessionHandle struct {
	id        string // Opaque session identifier
	peerAddr  string // Peer endpoint (for logging only)
	createdAt time.Time
}

// NewSessionHandle creates a new session handle (called by Phase 8 adapter only).
func NewSessionHandle(id string, peerAddr string) SessionHandle {
	return SessionHandle{
		id:        id,
		peerAddr:  peerAddr,
		createdAt: time.Now(),
	}
}

// ID returns the opaque session identifier.
func (sh SessionHandle) ID() string { return sh.id }

// PeerAddr returns the peer endpoint (for logging, not for routing decisions).
func (sh SessionHandle) PeerAddr() string { return sh.peerAddr }

// CreatedAt returns when the session was established.
func (sh SessionHandle) CreatedAt() time.Time { return sh.createdAt }

// IsValid returns whether the handle is non-empty.
func (sh SessionHandle) IsValid() bool { return sh.id != "" }

// SessionStatus represents the current state of a Phase 8 session.
type SessionStatus int

const (
	// StatusActive indicates the session is active and usable.
	StatusActive SessionStatus = iota
	// StatusTerminated indicates Phase 8 terminated the session.
	// Reasons: certificate expiry, revocation, key rotation.
	StatusTerminated
	// StatusUnknown indicates the session handle is not recognized.
	StatusUnknown
)

func (s SessionStatus) String() string {
	switch s {
	case StatusActive:
		return "ACTIVE"
	case StatusTerminated:
		return "TERMINATED"
	case StatusUnknown:
		return "UNKNOWN"
	default:
		return "INVALID"
	}
}

// GossipSizeLimit is the maximum gossip message size (1 KB).
// Prevents clients from exhausting network bandwidth.
const GossipSizeLimit = 1024

// MaxGossipInflight is the maximum concurrent gossip messages per session.
// Prevents retry storms.
const MaxGossipInflight = 16

// Errors
var (
	ErrNoActiveSession     = errorf("no active session exists")
	ErrSessionTerminated   = errorf("session was terminated by Phase 8")
	ErrMessageTooLarge     = errorf("gossip message exceeds size limit")
	ErrInflightLimitHit    = errorf("inflight message limit reached")
	ErrInvalidHandle       = errorf("invalid session handle")
	ErrPhase8Unavailable   = errorf("Phase 8 core is not available")
)

// errorf creates a typed error (prevents sentinel error wrapping issues).
func errorf(msg string) error {
	return &phase8Error{msg: msg}
}

type phase8Error struct {
	msg string
}

func (e *phase8Error) Error() string { return e.msg }
