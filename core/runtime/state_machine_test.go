package runtime

import (
	"testing"
	"time"
)

func TestStateMachine_ValidTransitions(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0, // No hysteresis for testing
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Test valid transition sequence
	transitions := []struct {
		to       State
		expected bool
	}{
		{STATE_BOOTSTRAP, true},
		{STATE_DISCOVER, true},
		{STATE_CONNECT, true},
		{STATE_STEADY, true},
		{STATE_STALE, true},
		{STATE_TOO_STALE, true},
		{STATE_STALE, true},
		{STATE_STEADY, true},
	}

	for _, tt := range transitions {
		err := sm.Transition(tt.to)
		if tt.expected && err != nil {
			t.Errorf("Expected valid transition to %s, got error: %v", tt.to, err)
		}
		if !tt.expected && err == nil {
			t.Errorf("Expected invalid transition to %s, got success", tt.to)
		}
	}
}

func TestStateMachine_InvalidTransitions(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Invalid: INIT -> STEADY (must go through BOOTSTRAP)
	err := sm.Transition(STATE_STEADY)
	if err == nil {
		t.Error("Expected invalid transition INIT -> STEADY, got success")
	}
}

func TestStateMachine_RevokedIsTerminal(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Transition to REVOKED
	sm.Transition(STATE_BOOTSTRAP)
	sm.Transition(STATE_REVOKED)

	// Attempt to transition out of REVOKED
	err := sm.Transition(STATE_STEADY)
	if err == nil {
		t.Error("Expected REVOKED to be terminal state, but transition succeeded")
	}
}

func TestStateMachine_Hysteresis_FreshToStale(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    100 * time.Millisecond,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Get to STEADY state
	sm.Transition(STATE_BOOTSTRAP)
	sm.Transition(STATE_DISCOVER)
	sm.Transition(STATE_CONNECT)
	sm.Transition(STATE_STEADY)

	// Immediate transition to STALE should fail (hysteresis)
	err := sm.Transition(STATE_STALE)
	if err == nil {
		t.Error("Expected hysteresis to prevent immediate STEADY -> STALE transition")
	}

	// Wait for hysteresis period
	time.Sleep(150 * time.Millisecond)

	// Now transition should succeed
	err = sm.Transition(STATE_STALE)
	if err != nil {
		t.Errorf("Expected transition to succeed after hysteresis period, got error: %v", err)
	}
}

func TestStateMachine_Hysteresis_StaleToTooStale(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 100 * time.Millisecond,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Get to STALE state
	sm.Transition(STATE_BOOTSTRAP)
	sm.Transition(STATE_DISCOVER)
	sm.Transition(STATE_CONNECT)
	sm.Transition(STATE_STEADY)
	sm.Transition(STATE_STALE)

	// Immediate transition to TOO_STALE should fail (hysteresis)
	err := sm.Transition(STATE_TOO_STALE)
	if err == nil {
		t.Error("Expected hysteresis to prevent immediate STALE -> TOO_STALE transition")
	}

	// Wait for hysteresis period
	time.Sleep(150 * time.Millisecond)

	// Now transition should succeed
	err = sm.Transition(STATE_TOO_STALE)
	if err != nil {
		t.Errorf("Expected transition to succeed after hysteresis period, got error: %v", err)
	}
}

func TestStateMachine_Hysteresis_TooStaleToStale(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 100 * time.Millisecond,
	}
	sm := NewStateMachine(hysteresis)

	// Get to TOO_STALE state
	sm.Transition(STATE_BOOTSTRAP)
	sm.Transition(STATE_DISCOVER)
	sm.Transition(STATE_CONNECT)
	sm.Transition(STATE_STEADY)
	sm.Transition(STATE_STALE)
	sm.Transition(STATE_TOO_STALE)

	// Immediate transition back to STALE should fail (hysteresis)
	err := sm.Transition(STATE_STALE)
	if err == nil {
		t.Error("Expected hysteresis to prevent immediate TOO_STALE -> STALE transition")
	}

	// Wait for hysteresis period
	time.Sleep(150 * time.Millisecond)

	// Now transition should succeed
	err = sm.Transition(STATE_STALE)
	if err != nil {
		t.Errorf("Expected transition to succeed after hysteresis period, got error: %v", err)
	}
}

func TestStateMachine_DegradedAlias(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	// Get to STALE state
	sm.Transition(STATE_BOOTSTRAP)
	sm.Transition(STATE_DISCOVER)
	sm.Transition(STATE_CONNECT)
	sm.Transition(STATE_STEADY)
	sm.Transition(STATE_STALE)

	// Transition to DEGRADED (alias for TOO_STALE)
	err := sm.Transition(STATE_DEGRADED)
	if err != nil {
		t.Errorf("Expected DEGRADED (alias) transition to succeed, got error: %v", err)
	}

	// Current state should be TOO_STALE
	if sm.Current() != STATE_TOO_STALE {
		t.Errorf("Expected current state to be TOO_STALE after DEGRADED transition, got %s", sm.Current())
	}
}

func TestStateMachine_TimeInCurrentState(t *testing.T) {
	hysteresis := HysteresisConfig{
		MinFreshBeforeStale:    0,
		MinStaleBeforeTooStale: 0,
		MinTooStaleBeforeStale: 0,
	}
	sm := NewStateMachine(hysteresis)

	sm.Transition(STATE_BOOTSTRAP)

	// Sleep briefly
	time.Sleep(50 * time.Millisecond)

	duration := sm.TimeInCurrentState()
	if duration < 50*time.Millisecond {
		t.Errorf("Expected time in state >= 50ms, got %v", duration)
	}
}
