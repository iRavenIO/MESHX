package runtime

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"sync"
	"time"
)

// RuntimeState represents the client runtime's current state.
type RuntimeState int

const (
	// StateRuntimeInit is the initial state before any operations.
	StateRuntimeInit RuntimeState = iota
	// StateConnecting indicates the client is attempting to join the network.
	StateConnecting
	// StateConnected indicates the client has an active session.
	StateConnected
	// StateDegraded indicates the client's session has been terminated.
	// Network actions are halted.
	StateDegraded
	// StateDisconnected indicates no active sessions.
	StateDisconnected
	// StateHalted indicates the runtime has stopped due to an unrecoverable error.
	StateHalted
	// StateError indicates an internal error.
	StateError
)

func (s RuntimeState) String() string {
	switch s {
	case StateRuntimeInit:
		return "INIT"
	case StateConnecting:
		return "CONNECTING"
	case StateConnected:
		return "CONNECTED"
	case StateDegraded:
		return "DEGRADED"
	case StateDisconnected:
		return "DISCONNECTED"
	case StateHalted:
		return "HALTED"
	case StateError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// RuntimeConfig holds configuration for the client runtime.
type RuntimeConfig struct {
	Identity     *Identity          // Client identity (from keystore)
	Seeds        []string           // Seed endpoints from enrollment bundle
	Profile      *BehaviorProfile   // Behavior profile
	Phase8       Phase8API          // Phase 8 read-only API
	MaxJoinAttempts int             // Max join attempts (default: profile.MaxAttempts)
	JoinTimeout  time.Duration      // Per-attempt timeout (default: 30s)
}

// Identity represents the client's loaded identity.
type Identity struct {
	NodeID     string
	PrivateKey ed25519.PrivateKey
	Certificate string
}

// RuntimeEvent represents a state change or notification.
type RuntimeEvent struct {
	State     RuntimeState
	Timestamp time.Time
	Message   string
	Err       error
}

// ClientRuntime orchestrates the client's participation in the MESHX network.
// ALL network actions go through Phase 8 enforcement gates.
//
// Deterministic behavior:
//   - Explicit states (no hidden transitions)
//   - Bounded retries (no infinite loops)
//   - Fail-closed (any error halts network actions)
//   - No autonomous decisions
type ClientRuntime struct {
	mu         sync.RWMutex
	state      RuntimeState
	config     RuntimeConfig
	sessionMgr *SessionManager
	gossip     *GossipClient
	activeHandle SessionHandle
	events     []RuntimeEvent
	cancel     context.CancelFunc
}

// Errors
var (
	ErrRuntimeHalted       = errors.New("runtime is halted (unrecoverable)")
	ErrRuntimeDisconnected = errors.New("runtime is disconnected")
	ErrInvalidConfig       = errors.New("invalid runtime configuration")
	ErrJoinExhausted       = errors.New("all join attempts exhausted")
	ErrSessionLost         = errors.New("active session lost")
)

// NewClientRuntime creates a new client runtime.
func NewClientRuntime(config RuntimeConfig) (*ClientRuntime, error) {
	// Validate config
	if err := validateRuntimeConfig(&config); err != nil {
		return nil, err
	}

	sessionMgr := NewSessionManager(config.Phase8)
	gossipClient := NewGossipClient(sessionMgr, config.Phase8)

	rt := &ClientRuntime{
		state:      StateRuntimeInit,
		config:     config,
		sessionMgr: sessionMgr,
		gossip:     gossipClient,
	}

	// Register termination callback
	sessionMgr.SetTerminationCallback(func(handle SessionHandle) {
		rt.handleSessionTermination(handle)
	})

	return rt, nil
}

// Start begins the client runtime.
// Transitions: INIT → CONNECTING → CONNECTED (if join succeeds) or HALTED (if all attempts fail).
func (rt *ClientRuntime) Start(ctx context.Context) error {
	rt.mu.Lock()
	if rt.state != StateRuntimeInit && rt.state != StateDisconnected {
		rt.mu.Unlock()
		return fmt.Errorf("cannot start runtime in state %s", rt.state)
	}
	ctx, rt.cancel = context.WithCancel(ctx)
	rt.mu.Unlock()

	// Transition to CONNECTING
	rt.transition(StateConnecting, "attempting to join network")

	// Attempt to join network (bounded retries)
	maxAttempts := rt.config.MaxJoinAttempts
	if maxAttempts == 0 {
		maxAttempts = rt.config.Profile.Recovery.MaxAttempts
	}

	timeout := rt.config.JoinTimeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		rt.logEvent(fmt.Sprintf("join attempt %d/%d", attempt, maxAttempts))

		handle, err := rt.tryJoinNetwork(ctx, timeout)
		if err != nil {
			lastErr = err
			rt.logEvent(fmt.Sprintf("join attempt %d failed: %v", attempt, err))

			// Wait before next attempt (bounded backoff)
			backoff := time.Duration(rt.config.Profile.Recovery.BackoffBaseMS) * time.Millisecond
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				rt.transition(StateHalted, "context canceled during join")
				return ctx.Err()
			}
			continue
		}

		// Join succeeded
		rt.mu.Lock()
		rt.activeHandle = handle
		rt.mu.Unlock()

		rt.transition(StateConnected, fmt.Sprintf("connected to %s", handle.PeerAddr()))
		return nil
	}

	// All attempts failed — HALT (fail-closed)
	rt.transition(StateHalted, fmt.Sprintf("all %d join attempts exhausted", maxAttempts))
	return fmt.Errorf("%w: %v", ErrJoinExhausted, lastErr)
}

// Stop halts the client runtime and closes all sessions.
func (rt *ClientRuntime) Stop() {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	if rt.cancel != nil {
		rt.cancel()
	}

	// Close active session
	if rt.activeHandle.IsValid() {
		rt.sessionMgr.Close(rt.activeHandle)
		rt.activeHandle = SessionHandle{}
	}

	rt.state = StateHalted
	rt.logEvent("runtime stopped")
}

// SendGossip sends a gossip message through Phase 8 enforcement.
// Blocked if session is not active.
func (rt *ClientRuntime) SendGossip(ctx context.Context, message []byte) error {
	handle, err := rt.requireActiveSession()
	if err != nil {
		return err
	}

	return rt.gossip.Send(ctx, handle, message)
}

// ReceiveGossip receives a gossip message from Phase 8 (pre-validated).
// Blocked if session is not active.
func (rt *ClientRuntime) ReceiveGossip(ctx context.Context) ([]byte, error) {
	handle, err := rt.requireActiveSession()
	if err != nil {
		return nil, err
	}

	return rt.gossip.Receive(ctx, handle)
}

// State returns the current runtime state.
func (rt *ClientRuntime) State() RuntimeState {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	return rt.state
}

// Events returns the event log (for operator visibility).
func (rt *ClientRuntime) Events() []RuntimeEvent {
	rt.mu.RLock()
	defer rt.mu.RUnlock()

	events := make([]RuntimeEvent, len(rt.events))
	copy(events, rt.events)
	return events
}

// ActiveSessionCount returns how many sessions are active.
func (rt *ClientRuntime) ActiveSessionCount() int {
	return rt.sessionMgr.ActiveCount()
}

// handleSessionTermination handles Phase 8 session termination.
// Transitions to DEGRADED state, halting network actions.
func (rt *ClientRuntime) handleSessionTermination(handle SessionHandle) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	if rt.activeHandle.ID() == handle.ID() {
		rt.activeHandle = SessionHandle{}

		if rt.state == StateConnected {
			rt.state = StateDegraded
			rt.events = append(rt.events, RuntimeEvent{
				State:     StateDegraded,
				Timestamp: time.Now(),
				Message:   "session terminated by Phase 8",
			})
		}
	}
}

// tryJoinNetwork attempts to connect to a seed.
func (rt *ClientRuntime) tryJoinNetwork(ctx context.Context, timeout time.Duration) (SessionHandle, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Try each seed (from enrollment bundle)
	for _, seed := range rt.config.Seeds {
		handle, err := rt.sessionMgr.Connect(
			ctx,
			seed,
			rt.config.Identity.Certificate,
			rt.config.Identity.PrivateKey,
		)
		if err == nil {
			return handle, nil
		}
		// Continue to next seed
	}

	return SessionHandle{}, errors.New("all seeds failed")
}

// requireActiveSession returns the active session handle or error.
// Ensures client cannot send/receive without active Phase 8 session.
func (rt *ClientRuntime) requireActiveSession() (SessionHandle, error) {
	rt.mu.RLock()
	defer rt.mu.RUnlock()

	switch rt.state {
	case StateHalted:
		return SessionHandle{}, ErrRuntimeHalted
	case StateDegraded, StateDisconnected, StateRuntimeInit:
		return SessionHandle{}, ErrRuntimeDisconnected
	case StateConnecting:
		return SessionHandle{}, fmt.Errorf("runtime is connecting, not yet ready")
	}

	if !rt.activeHandle.IsValid() {
		return SessionHandle{}, ErrRuntimeDisconnected
	}

	// Double-check session is still active
	status := rt.config.Phase8.GetSessionStatus(rt.activeHandle)
	if status != StatusActive {
		return SessionHandle{}, ErrSessionLost
	}

	return rt.activeHandle, nil
}

// transition updates runtime state and logs event.
func (rt *ClientRuntime) transition(newState RuntimeState, message string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	rt.state = newState
	rt.logEvent(message)
}

// logEvent appends an event to the event log.
func (rt *ClientRuntime) logEvent(message string) {
	rt.events = append(rt.events, RuntimeEvent{
		State:     rt.state,
		Timestamp: time.Now(),
		Message:   message,
	})
}

// validateRuntimeConfig validates runtime configuration.
func validateRuntimeConfig(config *RuntimeConfig) error {
	if config.Identity == nil {
		return fmt.Errorf("%w: identity is required", ErrInvalidConfig)
	}
	if config.Identity.NodeID == "" {
		return fmt.Errorf("%w: identity NodeID is required", ErrInvalidConfig)
	}
	if len(config.Identity.PrivateKey) == 0 {
		return fmt.Errorf("%w: identity private key is required", ErrInvalidConfig)
	}
	if config.Identity.Certificate == "" {
		return fmt.Errorf("%w: identity certificate is required", ErrInvalidConfig)
	}
	if len(config.Seeds) == 0 {
		return fmt.Errorf("%w: at least one seed is required", ErrInvalidConfig)
	}
	if config.Profile == nil {
		return fmt.Errorf("%w: behavior profile is required", ErrInvalidConfig)
	}
	if config.Phase8 == nil {
		return fmt.Errorf("%w: Phase 8 API is required", ErrInvalidConfig)
	}
	return nil
}
