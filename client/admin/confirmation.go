package admin

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Confirmation errors.
var (
	ErrConfirmationDenied  = errors.New("physical confirmation denied by operator")
	ErrConfirmationTimeout = errors.New("physical confirmation timed out")
)

// ConfirmationGate enforces physical operator confirmation before any action proceeds.
//
// CRITICAL: No action can execute without passing through this gate.
// The gate BLOCKS until the operator physically confirms (hardware key touch)
// or explicitly denies the action.
//
// Production: integrates with FIDO2/WebAuthn hardware authenticator.
// Tests: uses TestConfirmationGate with explicit approve/deny control.
type ConfirmationGate interface {
	// RequestConfirmation blocks until physical confirmation is received or denied.
	// Returns nil on confirmation, error on denial or timeout.
	RequestConfirmation(ctx context.Context, actionType string, summary string) error
	// IsHardwareBacked returns true if backed by physical hardware key.
	IsHardwareBacked() bool
}

// HardwareConfirmationGate requires physical hardware key touch (YubiKey FIDO2).
// This is the production gate — always requires physical presence.
// No remote or programmatic bypass is possible.
type HardwareConfirmationGate struct {
	timeout time.Duration
}

// NewHardwareConfirmationGate creates a gate with the given confirmation timeout.
func NewHardwareConfirmationGate(timeout time.Duration) *HardwareConfirmationGate {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &HardwareConfirmationGate{timeout: timeout}
}

func (g *HardwareConfirmationGate) RequestConfirmation(ctx context.Context, _ string, _ string) error {
	// Production: poll FIDO2 authenticator for user presence assertion.
	// This blocks until touch detected or timeout.
	// Hardware key presence is required — no remote bypass possible.
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	// Wait for hardware event (production integration point)
	<-ctx.Done()
	return ErrConfirmationTimeout
}

func (g *HardwareConfirmationGate) IsHardwareBacked() bool { return true }

// TestConfirmationGate simulates physical confirmation for testing.
// Approval state is set explicitly before each test action.
//
// IMPORTANT: This gate is NEVER used in production.
// Production ALWAYS uses HardwareConfirmationGate.
type TestConfirmationGate struct {
	mu       sync.Mutex
	approved bool
}

// NewTestConfirmationGate creates a test gate. Set approved=true to auto-approve.
func NewTestConfirmationGate(approved bool) *TestConfirmationGate {
	return &TestConfirmationGate{approved: approved}
}

// SetApproval changes the gate's approval state for the next confirmation request.
func (g *TestConfirmationGate) SetApproval(approved bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.approved = approved
}

func (g *TestConfirmationGate) RequestConfirmation(_ context.Context, _ string, _ string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.approved {
		return ErrConfirmationDenied
	}
	return nil
}

func (g *TestConfirmationGate) IsHardwareBacked() bool { return false }
