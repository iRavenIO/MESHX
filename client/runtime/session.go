package runtime

import (
	"context"
	"crypto/ed25519"
	"sync"
	"time"
)

// SessionManager tracks client sessions with Phase 8 core.
// All session state is READ-ONLY (client cannot modify Phase 8 sessions).
type SessionManager struct {
	mu           sync.RWMutex
	sessions     map[string]*sessionState
	phase8       Phase8API
	onTerminated func(SessionHandle) // Callback when session terminated
}

// sessionState tracks a single session's client-side view.
type sessionState struct {
	handle        SessionHandle
	lastChecked   time.Time
	status        SessionStatus
	inflightCount int
}

// SessionEvent represents a state change notification.
type SessionEvent struct {
	Handle    SessionHandle
	OldStatus SessionStatus
	NewStatus SessionStatus
	Timestamp time.Time
}

// NewSessionManager creates a new session manager.
func NewSessionManager(phase8 Phase8API) *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*sessionState),
		phase8:   phase8,
	}
}

// SetTerminationCallback registers a callback for session termination.
func (sm *SessionManager) SetTerminationCallback(cb func(SessionHandle)) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.onTerminated = cb
}

// Connect initiates a session to a peer.
// Returns session handle if Phase 8 admits the session.
// Returns error if Phase 8 SessionGuard denies.
//
// CRITICAL: Client cannot influence admission.
//
//	SessionGuard decides independently based on certificate validity.
func (sm *SessionManager) Connect(ctx context.Context, endpoint string, cert string, privKey ed25519.PrivateKey) (SessionHandle, error) {
	// Phase 8 admission is entirely opaque.
	handle, err := sm.phase8.DialPeer(ctx, endpoint, cert, privKey)
	if err != nil {
		return SessionHandle{}, err
	}

	// Track session (client-side state only, no enforcement influence)
	sm.mu.Lock()
	sm.sessions[handle.ID()] = &sessionState{
		handle:      handle,
		lastChecked: time.Now(),
		status:      StatusActive,
	}
	sm.mu.Unlock()

	return handle, nil
}

// CheckSession queries Phase 8 for session status.
// If Phase 8 has terminated the session, updates local state and notifies.
//
// CRITICAL: Client MUST halt network actions if status != Active.
func (sm *SessionManager) CheckSession(handle SessionHandle) SessionStatus {
	if !handle.IsValid() {
		return StatusUnknown
	}

	// Query Phase 8 (read-only)
	status := sm.phase8.GetSessionStatus(handle)

	sm.mu.Lock()
	state, exists := sm.sessions[handle.ID()]
	if !exists {
		sm.mu.Unlock()
		return StatusUnknown
	}

	// Detect termination
	if status == StatusTerminated && state.status == StatusActive {
		state.status = StatusTerminated
		state.lastChecked = time.Now()
		sm.mu.Unlock()

		// Notify (outside lock to prevent deadlock)
		if sm.onTerminated != nil {
			sm.onTerminated(handle)
		}
		return StatusTerminated
	}

	state.status = status
	state.lastChecked = time.Now()
	sm.mu.Unlock()

	return status
}

// TrackInflight increments the inflight message counter for a session.
// Returns error if limit exceeded (prevents retry storms).
func (sm *SessionManager) TrackInflight(handle SessionHandle) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	state, exists := sm.sessions[handle.ID()]
	if !exists {
		return ErrInvalidHandle
	}

	if state.inflightCount >= MaxGossipInflight {
		return ErrInflightLimitHit
	}

	state.inflightCount++
	return nil
}

// ReleaseInflight decrements the inflight message counter.
func (sm *SessionManager) ReleaseInflight(handle SessionHandle) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	state, exists := sm.sessions[handle.ID()]
	if !exists {
		return
	}

	if state.inflightCount > 0 {
		state.inflightCount--
	}
}

// Close gracefully closes a session.
func (sm *SessionManager) Close(handle SessionHandle) error {
	sm.mu.Lock()
	state, exists := sm.sessions[handle.ID()]
	if !exists {
		sm.mu.Unlock()
		return ErrInvalidHandle
	}
	state.status = StatusTerminated
	sm.mu.Unlock()

	return sm.phase8.CloseSession(handle)
}

// ActiveCount returns the number of active sessions.
func (sm *SessionManager) ActiveCount() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	count := 0
	for _, state := range sm.sessions {
		if state.status == StatusActive {
			count++
		}
	}
	return count
}

// ActiveSessions returns IDs of all active sessions.
// Returns session IDs only (no topology details).
func (sm *SessionManager) ActiveSessions() []string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	var ids []string
	for id, state := range sm.sessions {
		if state.status == StatusActive {
			ids = append(ids, id)
		}
	}
	return ids
}
