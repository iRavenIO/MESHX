package dataplane

import (
	"fmt"
	"sync"
	"time"
)

// FlowLifecycleState represents flow lifecycle states
type FlowLifecycleState int

const (
	FlowLifecycleEstablishing FlowLifecycleState = iota // Setup in progress
	FlowLifecycleActive                                  // Ready for data transfer
	FlowLifecycleDraining                                // Graceful shutdown in progress
	FlowLifecycleClosed                                  // Flow terminated
	FlowLifecycleAborted                                 // Fatal error or timeout
)

// String returns string representation
func (fls FlowLifecycleState) String() string {
	switch fls {
	case FlowLifecycleEstablishing:
		return "Establishing"
	case FlowLifecycleActive:
		return "Active"
	case FlowLifecycleDraining:
		return "Draining"
	case FlowLifecycleClosed:
		return "Closed"
	case FlowLifecycleAborted:
		return "Aborted"
	default:
		return "Unknown"
	}
}

// FlowLifecycleManager manages flow lifecycle state and timeouts
type FlowLifecycleManager struct {
	state FlowLifecycleState

	// Timeouts
	establishTimeout time.Duration // 5s default
	idleTimeout      time.Duration // 30s default
	drainTimeout     time.Duration // 2s default

	// Tracking
	createdAt     time.Time
	lastActivity  time.Time
	drainStarted  time.Time
	closedAt      time.Time

	// Callbacks
	onAbort func(reason string)
	onClose func()

	mu sync.Mutex
}

// NewFlowLifecycleManager creates a new lifecycle manager
func NewFlowLifecycleManager() *FlowLifecycleManager {
	now := time.Now()
	return &FlowLifecycleManager{
		state:            FlowLifecycleEstablishing,
		establishTimeout: 5 * time.Second,
		idleTimeout:      30 * time.Second,
		drainTimeout:     2 * time.Second,
		createdAt:        now,
		lastActivity:     now,
	}
}

// GetState returns current lifecycle state
func (flm *FlowLifecycleManager) GetState() FlowLifecycleState {
	flm.mu.Lock()
	defer flm.mu.Unlock()
	return flm.state
}

// Establish transitions to ACTIVE state
func (flm *FlowLifecycleManager) Establish() error {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	if flm.state != FlowLifecycleEstablishing {
		return fmt.Errorf("invalid transition: %s -> Active", flm.state)
	}

	flm.state = FlowLifecycleActive
	flm.lastActivity = time.Now()
	return nil
}

// BeginDrain transitions to DRAINING state
func (flm *FlowLifecycleManager) BeginDrain() error {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	if flm.state != FlowLifecycleActive {
		return fmt.Errorf("invalid transition: %s -> Draining", flm.state)
	}

	flm.state = FlowLifecycleDraining
	flm.drainStarted = time.Now()
	return nil
}

// Close transitions to CLOSED state
func (flm *FlowLifecycleManager) Close() error {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	if flm.state == FlowLifecycleClosed || flm.state == FlowLifecycleAborted {
		return nil // Already terminal
	}

	flm.state = FlowLifecycleClosed
	flm.closedAt = time.Now()

	// Callback
	if flm.onClose != nil {
		flm.onClose()
	}

	return nil
}

// Abort transitions to ABORTED state (terminal, immediate cleanup)
func (flm *FlowLifecycleManager) Abort(reason string) {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	if flm.state == FlowLifecycleClosed || flm.state == FlowLifecycleAborted {
		return // Already terminal
	}

	flm.state = FlowLifecycleAborted
	flm.closedAt = time.Now()

	// Callback
	if flm.onAbort != nil {
		flm.onAbort(reason)
	}
}

// Touch updates last activity time
func (flm *FlowLifecycleManager) Touch() {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	flm.lastActivity = time.Now()
}

// CheckTimeouts checks for lifecycle timeouts
func (flm *FlowLifecycleManager) CheckTimeouts(now time.Time) TimeoutEvent {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	switch flm.state {
	case FlowLifecycleEstablishing:
		if now.Sub(flm.createdAt) > flm.establishTimeout {
			return TimeoutEventEstablishTimeout
		}

	case FlowLifecycleActive:
		if now.Sub(flm.lastActivity) > flm.idleTimeout {
			return TimeoutEventIdleTimeout
		}

	case FlowLifecycleDraining:
		if now.Sub(flm.drainStarted) > flm.drainTimeout {
			return TimeoutEventDrainTimeout
		}
	}

	return TimeoutEventNone
}

// IsTerminal returns true if state is terminal
func (flm *FlowLifecycleManager) IsTerminal() bool {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	return flm.state == FlowLifecycleClosed || flm.state == FlowLifecycleAborted
}

// SetOnAbort sets abort callback
func (flm *FlowLifecycleManager) SetOnAbort(callback func(string)) {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	flm.onAbort = callback
}

// SetOnClose sets close callback
func (flm *FlowLifecycleManager) SetOnClose(callback func()) {
	flm.mu.Lock()
	defer flm.mu.Unlock()

	flm.onClose = callback
}

// TimeoutEvent represents lifecycle timeout events
type TimeoutEvent int

const (
	TimeoutEventNone TimeoutEvent = iota
	TimeoutEventEstablishTimeout
	TimeoutEventIdleTimeout
	TimeoutEventDrainTimeout
)

// String returns string representation
func (te TimeoutEvent) String() string {
	switch te {
	case TimeoutEventNone:
		return "None"
	case TimeoutEventEstablishTimeout:
		return "EstablishTimeout"
	case TimeoutEventIdleTimeout:
		return "IdleTimeout"
	case TimeoutEventDrainTimeout:
		return "DrainTimeout"
	default:
		return "Unknown"
	}
}
