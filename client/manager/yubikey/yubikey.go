// Package yubikey provides YubiKey integration for meshx-manager.
//
// Two distinct operations are supported:
//
//  1. Panel Unlock (session-scoped):
//     A challenge-response exchange proves YubiKey presence.
//     Grants a short-lived session token for UI access.
//     Does NOT produce authority artifacts.
//
//  2. Artifact Signing (per-action):
//     Every action that creates authority (issue/revoke/rotate) requires
//     a fresh YubiKey touch. Touch is verified per-operation, not cached.
//     Signing key never leaves the hardware.
//
// Security properties:
//   - Touch policy is enforced per-slot (slot 9A = touch-required always).
//   - No software fallback. Absent YubiKey = NO-GO.
//   - No touch caching. Each sign operation requires fresh physical presence.
//   - Signing key material never enters application memory.
package yubikey

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Session errors.
var (
	ErrNoYubiKey       = errors.New("YubiKey not detected — operation denied")
	ErrTouchTimeout    = errors.New("YubiKey touch timed out — operation denied")
	ErrTouchDenied     = errors.New("YubiKey touch denied — operation denied")
	ErrSessionExpired  = errors.New("unlock session expired — re-authenticate required")
	ErrNotUnlocked     = errors.New("panel not unlocked — YubiKey authentication required")
	ErrSignFailed      = errors.New("signing failed — YubiKey error")
)

const (
	// TouchTimeout is the maximum time to wait for a YubiKey touch.
	TouchTimeout = 30 * time.Second

	// SessionDuration is how long an unlock session remains valid.
	SessionDuration = 15 * time.Minute

	// ChallengeSize is the byte length of random challenges.
	ChallengeSize = 32
)

// KeyState describes the current state of the admin signing key on the YubiKey.
type KeyState int

const (
	KeyStateUnknown  KeyState = iota
	KeyStatePresent           // Key is populated in slot 9A
	KeyStateAbsent            // Slot 9A is empty
	KeyStateRetired           // Key has been rotated out
)

func (ks KeyState) String() string {
	switch ks {
	case KeyStatePresent:
		return "active"
	case KeyStateAbsent:
		return "absent"
	case KeyStateRetired:
		return "retired"
	default:
		return "unknown"
	}
}

// DeviceInfo holds detected YubiKey hardware information.
type DeviceInfo struct {
	Present      bool
	SerialNumber string
	FirmwareVer  string
	SigningKey   KeyState
	PublicKey    ed25519.PublicKey // Populated if signing key is present
	Fingerprint  string          // Hex-encoded SHA-256 of public key (first 16 bytes for display)
}

// Session represents a short-lived unlock session.
type Session struct {
	Token     string    // Opaque session token
	CreatedAt time.Time
	ExpiresAt time.Time
}

// IsValid returns true if the session has not expired.
func (s *Session) IsValid() bool {
	return time.Now().Before(s.ExpiresAt)
}

// SignRequest represents a request to sign an artifact.
type SignRequest struct {
	ArtifactType string // "enrollment", "revoke", "rotate", "profile"
	Payload      []byte // The data to be signed
	Operator     string // Operator identity (required for sensitive actions)
}

// SignResult holds the output of a signing operation.
type SignResult struct {
	Signature []byte
	SignedAt  time.Time
}

// Manager orchestrates YubiKey detection, unlock sessions, and signing.
type Manager struct {
	mu      sync.Mutex
	device  DeviceDetector
	signer  TouchSigner
	session *Session
}

// NewManager creates a YubiKey manager with the given device detector and signer.
func NewManager(device DeviceDetector, signer TouchSigner) *Manager {
	return &Manager{
		device: device,
		signer: signer,
	}
}

// DetectDevice probes for a connected YubiKey and returns its state.
func (m *Manager) DetectDevice() (*DeviceInfo, error) {
	return m.device.Detect()
}

// Unlock performs a challenge-response exchange to create an unlock session.
// Requires YubiKey presence and successful challenge signature.
func (m *Manager) Unlock(ctx context.Context) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check device presence.
	info, err := m.device.Detect()
	if err != nil {
		return nil, fmt.Errorf("detect: %w", err)
	}
	if !info.Present {
		return nil, ErrNoYubiKey
	}

	// Generate random challenge.
	challenge := make([]byte, ChallengeSize)
	if _, err := rand.Read(challenge); err != nil {
		return nil, fmt.Errorf("generate challenge: %w", err)
	}

	// Request challenge signature from YubiKey (requires touch).
	ctx, cancel := context.WithTimeout(ctx, TouchTimeout)
	defer cancel()

	_, err = m.signer.SignChallenge(ctx, challenge)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrTouchTimeout
		}
		return nil, ErrTouchDenied
	}

	// Create session token.
	tokenBytes := make([]byte, 16)
	rand.Read(tokenBytes)

	now := time.Now().UTC()
	session := &Session{
		Token:     hex.EncodeToString(tokenBytes),
		CreatedAt: now,
		ExpiresAt: now.Add(SessionDuration),
	}

	m.session = session
	return session, nil
}

// IsUnlocked checks if there is a valid unlock session.
func (m *Manager) IsUnlocked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.session != nil && m.session.IsValid()
}

// Sign performs a per-action signing operation.
// Requires:
//   - YubiKey present with signing key
//   - Fresh YubiKey touch (not cached from unlock)
//   - Non-empty operator identity for sensitive actions
func (m *Manager) Sign(ctx context.Context, req SignRequest) (*SignResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Validate operator identity.
	if req.Operator == "" {
		return nil, fmt.Errorf("operator identity required for signing")
	}

	// Check device presence.
	info, err := m.device.Detect()
	if err != nil {
		return nil, fmt.Errorf("detect: %w", err)
	}
	if !info.Present {
		return nil, ErrNoYubiKey
	}
	if info.SigningKey != KeyStatePresent {
		return nil, fmt.Errorf("signing key not present on YubiKey (state: %s)", info.SigningKey)
	}

	// Request fresh touch for signing (NOT using unlock session).
	ctx, cancel := context.WithTimeout(ctx, TouchTimeout)
	defer cancel()

	sig, err := m.signer.SignPayload(ctx, req.Payload)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrTouchTimeout
		}
		return nil, ErrSignFailed
	}

	return &SignResult{
		Signature: sig,
		SignedAt:  time.Now().UTC(),
	}, nil
}

// Logout invalidates the current unlock session.
func (m *Manager) Logout() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.session = nil
}

// --- Interfaces for testability ---

// DeviceDetector abstracts YubiKey hardware detection.
type DeviceDetector interface {
	Detect() (*DeviceInfo, error)
}

// TouchSigner abstracts YubiKey touch-required signing operations.
type TouchSigner interface {
	// SignChallenge signs a random challenge (for unlock session verification).
	SignChallenge(ctx context.Context, challenge []byte) ([]byte, error)
	// SignPayload signs artifact payload (for authority artifact creation).
	SignPayload(ctx context.Context, payload []byte) ([]byte, error)
}

// --- Test stubs ---

// StubDeviceDetector is a test implementation of DeviceDetector.
type StubDeviceDetector struct {
	Info *DeviceInfo
	Err  error
}

func (d *StubDeviceDetector) Detect() (*DeviceInfo, error) {
	if d.Err != nil {
		return nil, d.Err
	}
	return d.Info, nil
}

// StubTouchSigner is a test implementation of TouchSigner.
// Controlled via Approved field — simulates touch grant or denial.
type StubTouchSigner struct {
	Approved bool
	// Delay simulates time waiting for touch.
	Delay time.Duration
}

func (s *StubTouchSigner) SignChallenge(ctx context.Context, challenge []byte) ([]byte, error) {
	if s.Delay > 0 {
		select {
		case <-time.After(s.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if !s.Approved {
		return nil, ErrTouchDenied
	}
	// Return a deterministic fake signature for testing.
	sig := make([]byte, ed25519.SignatureSize)
	copy(sig, challenge[:32])
	return sig, nil
}

func (s *StubTouchSigner) SignPayload(ctx context.Context, payload []byte) ([]byte, error) {
	if s.Delay > 0 {
		select {
		case <-time.After(s.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if !s.Approved {
		return nil, ErrTouchDenied
	}
	sig := make([]byte, ed25519.SignatureSize)
	copy(sig, payload[:min(len(payload), 32)])
	return sig, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
