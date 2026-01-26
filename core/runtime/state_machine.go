package runtime

import (
	"fmt"
	"time"
)

// State represents the node lifecycle state
type State int

const (
	STATE_INIT State = iota
	STATE_BOOTSTRAP
	STATE_DISCOVER
	STATE_CONNECT
	STATE_STEADY
	STATE_STALE
	STATE_TOO_STALE
	STATE_DEGRADED // Alias for TOO_STALE
	STATE_REVOKED
)

func (s State) String() string {
	switch s {
	case STATE_INIT:
		return "INIT"
	case STATE_BOOTSTRAP:
		return "BOOTSTRAP"
	case STATE_DISCOVER:
		return "DISCOVER"
	case STATE_CONNECT:
		return "CONNECT"
	case STATE_STEADY:
		return "STEADY"
	case STATE_STALE:
		return "STALE"
	case STATE_TOO_STALE, STATE_DEGRADED:
		return "TOO_STALE"
	case STATE_REVOKED:
		return "REVOKED"
	default:
		return "UNKNOWN"
	}
}

// StateMachine manages lifecycle state transitions with hysteresis
type StateMachine struct {
	current        State
	lastTransition time.Time
	hysteresis     HysteresisConfig
}

// NewStateMachine creates a new state machine with hysteresis config
func NewStateMachine(hysteresis HysteresisConfig) *StateMachine {
	return &StateMachine{
		current:        STATE_INIT,
		lastTransition: time.Now(),
		hysteresis:     hysteresis,
	}
}

// Current returns the current state
func (sm *StateMachine) Current() State {
	return sm.current
}

// CanTransition checks if transition is valid and hysteresis is satisfied
func (sm *StateMachine) CanTransition(to State) bool {
	// Check hysteresis (minimum time in current state)
	if !sm.checkHysteresis(sm.current, to) {
		return false
	}

	// Validate state transition
	return sm.isValidTransition(sm.current, to)
}

// checkHysteresis verifies minimum duration in current state
func (sm *StateMachine) checkHysteresis(from, to State) bool {
	elapsed := time.Since(sm.lastTransition)

	// Apply hysteresis only for specific transitions
	switch from {
	case STATE_STEADY:
		if to == STATE_STALE {
			return elapsed >= sm.hysteresis.MinFreshBeforeStale
		}

	case STATE_STALE:
		if to == STATE_TOO_STALE || to == STATE_DEGRADED {
			return elapsed >= sm.hysteresis.MinStaleBeforeTooStale
		}

	case STATE_TOO_STALE, STATE_DEGRADED:
		if to == STATE_STALE || to == STATE_STEADY {
			return elapsed >= sm.hysteresis.MinTooStaleBeforeStale
		}
	}

	// No hysteresis requirement for other transitions
	return true
}

// isValidTransition validates state transition logic
func (sm *StateMachine) isValidTransition(from, to State) bool {
	// Handle STATE_DEGRADED alias
	if from == STATE_DEGRADED {
		from = STATE_TOO_STALE
	}
	if to == STATE_DEGRADED {
		to = STATE_TOO_STALE
	}

	switch from {
	case STATE_INIT:
		return to == STATE_BOOTSTRAP

	case STATE_BOOTSTRAP:
		return to == STATE_DISCOVER || to == STATE_REVOKED

	case STATE_DISCOVER:
		return to == STATE_CONNECT || to == STATE_BOOTSTRAP || to == STATE_REVOKED

	case STATE_CONNECT:
		return to == STATE_STEADY || to == STATE_DISCOVER || to == STATE_REVOKED

	case STATE_STEADY:
		return to == STATE_STALE || to == STATE_REVOKED

	case STATE_STALE:
		return to == STATE_STEADY || to == STATE_TOO_STALE || to == STATE_REVOKED

	case STATE_TOO_STALE:
		return to == STATE_STALE || to == STATE_STEADY || to == STATE_REVOKED

	case STATE_REVOKED:
		// Terminal state
		return false

	default:
		return false
	}
}

// Transition attempts to transition to a new state
func (sm *StateMachine) Transition(to State) error {
	if !sm.CanTransition(to) {
		return fmt.Errorf("invalid transition %s -> %s (hysteresis: %v since last transition)",
			sm.current, to, time.Since(sm.lastTransition))
	}

	// Handle alias
	if to == STATE_DEGRADED {
		to = STATE_TOO_STALE
	}

	sm.current = to
	sm.lastTransition = time.Now()
	return nil
}

// TimeInCurrentState returns duration since last transition
func (sm *StateMachine) TimeInCurrentState() time.Duration {
	return time.Since(sm.lastTransition)
}

// GetHysteresisConfig returns the hysteresis configuration
func (sm *StateMachine) GetHysteresisConfig() HysteresisConfig {
	return sm.hysteresis
}
