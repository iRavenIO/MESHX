// Package connection implements the MESHX desktop client connection state machine.
//
// States: Disconnected → Connecting → Connected → Disconnecting → Error
//
// The ConnectionManager coordinates TUN, MESHX client, exit selection, and kill-switch.
package connection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// State represents the connection state.
type State int

const (
	// StateDisconnected means no active connection.
	StateDisconnected State = iota

	// StateConnecting means connection is being established.
	StateConnecting

	// StateConnected means fully connected and routing traffic.
	StateConnected

	// StateDisconnecting means connection is being torn down.
	StateDisconnecting

	// StateError means an error occurred (check LastError).
	StateError
)

// String returns the state name.
func (s State) String() string {
	switch s {
	case StateDisconnected:
		return "Disconnected"
	case StateConnecting:
		return "Connecting"
	case StateConnected:
		return "Connected"
	case StateDisconnecting:
		return "Disconnecting"
	case StateError:
		return "Error"
	default:
		return "Unknown"
	}
}

// Errors
var (
	ErrAlreadyConnected    = errors.New("already connected")
	ErrNotConnected        = errors.New("not connected")
	ErrNoIdentity          = errors.New("no identity configured")
	ErrNoExitAvailable     = errors.New("no exit node available")
	ErrConnectionFailed    = errors.New("connection failed")
	ErrKillSwitchActive    = errors.New("kill-switch is active")
	ErrInvalidStateChange  = errors.New("invalid state transition")
)

// Status holds current connection status.
type Status struct {
	State        State
	ExitCountry  string
	ExitRegion   string
	ExitIP       net.IP
	ExitNodeID   []byte
	EntryRelay   string
	LatencyMs    int
	BytesUp      uint64
	BytesDown    uint64
	ConnectedAt  time.Time
	LastError    string
	KillSwitch   bool
}

// Config holds connection manager configuration.
type Config struct {
	// DataDir is the directory for persistent data.
	DataDir string

	// KillSwitchEnabled enables fail-closed behavior on disconnect.
	KillSwitchEnabled bool

	// AutoReconnect enables automatic reconnection on failure.
	AutoReconnect bool

	// ReconnectDelay is the delay before reconnection attempts.
	ReconnectDelay time.Duration

	// MaxReconnectAttempts limits reconnection attempts (0 = unlimited).
	MaxReconnectAttempts int
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		DataDir:              "",
		KillSwitchEnabled:    false,
		AutoReconnect:        true,
		ReconnectDelay:       5 * time.Second,
		MaxReconnectAttempts: 10,
	}
}

// StateChangeHandler is called when the connection state changes.
type StateChangeHandler func(oldState, newState State)

// Manager coordinates the connection lifecycle.
type Manager struct {
	config Config

	// Current state
	state     State
	lastError error

	// Connection details
	exitCountry  string
	exitRegion   string
	exitIP       net.IP
	exitNodeID   []byte
	entryRelay   string
	connectedAt  time.Time

	// Statistics (atomic)
	bytesUp   uint64
	bytesDown uint64
	latencyMs int32

	// Kill-switch
	killSwitch     KillSwitch
	killSwitchLock sync.Mutex

	// State change handlers
	handlers []StateChangeHandler

	// Reconnection
	reconnectAttempts int
	reconnectCancel   context.CancelFunc

	// Synchronization
	mu     sync.RWMutex
	ctx    context.Context
	cancel context.CancelFunc
}

// NewManager creates a new connection manager.
func NewManager(cfg Config) *Manager {
	ctx, cancel := context.WithCancel(context.Background())

	m := &Manager{
		config:    cfg,
		state:     StateDisconnected,
		ctx:       ctx,
		cancel:    cancel,
		handlers:  make([]StateChangeHandler, 0),
	}

	// Initialize kill-switch based on platform
	m.killSwitch = NewKillSwitch()

	return m
}

// OnStateChange registers a handler for state changes.
func (m *Manager) OnStateChange(handler StateChangeHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers = append(m.handlers, handler)
}

// setState transitions to a new state (caller must hold lock).
func (m *Manager) setState(newState State) {
	if m.state == newState {
		return
	}

	oldState := m.state
	m.state = newState

	// Notify handlers (outside lock to prevent deadlock)
	handlers := make([]StateChangeHandler, len(m.handlers))
	copy(handlers, m.handlers)

	go func() {
		for _, h := range handlers {
			h(oldState, newState)
		}
	}()
}

// State returns the current connection state.
func (m *Manager) State() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// Status returns the current connection status.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var lastErr string
	if m.lastError != nil {
		lastErr = m.lastError.Error()
	}

	return Status{
		State:        m.state,
		ExitCountry:  m.exitCountry,
		ExitRegion:   m.exitRegion,
		ExitIP:       m.exitIP,
		ExitNodeID:   m.exitNodeID,
		EntryRelay:   m.entryRelay,
		LatencyMs:    int(atomic.LoadInt32(&m.latencyMs)),
		BytesUp:      atomic.LoadUint64(&m.bytesUp),
		BytesDown:    atomic.LoadUint64(&m.bytesDown),
		ConnectedAt:  m.connectedAt,
		LastError:    lastErr,
		KillSwitch:   m.config.KillSwitchEnabled,
	}
}

// Connect initiates a connection with the specified exit preference.
func (m *Manager) Connect(ctx context.Context, exitNodeID []byte, entryRelay string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Validate state
	if m.state == StateConnected || m.state == StateConnecting {
		return ErrAlreadyConnected
	}

	// Reset error
	m.lastError = nil
	m.reconnectAttempts = 0

	// Transition to connecting
	m.setState(StateConnecting)

	// Store connection params
	m.exitNodeID = exitNodeID
	m.entryRelay = entryRelay

	// Enable kill-switch if configured
	if m.config.KillSwitchEnabled {
		m.killSwitchLock.Lock()
		if err := m.killSwitch.Enable(); err != nil {
			m.killSwitchLock.Unlock()
			m.lastError = fmt.Errorf("kill-switch enable failed: %w", err)
			m.setState(StateError)
			return m.lastError
		}
		m.killSwitchLock.Unlock()
	}

	// Connection will be completed by the daemon that calls SetConnected
	return nil
}

// SetConnected marks the connection as fully established.
// Called by the daemon after MESHX client and TUN are ready.
func (m *Manager) SetConnected(exitCountry, exitRegion string, exitIP net.IP) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state != StateConnecting {
		return
	}

	m.exitCountry = exitCountry
	m.exitRegion = exitRegion
	m.exitIP = exitIP
	m.connectedAt = time.Now()
	m.reconnectAttempts = 0

	m.setState(StateConnected)
}

// SetError transitions to error state with the given error.
func (m *Manager) SetError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.lastError = err
	m.setState(StateError)

	// Trigger reconnect if enabled
	if m.config.AutoReconnect && m.reconnectAttempts < m.config.MaxReconnectAttempts {
		m.scheduleReconnect()
	}
}

// scheduleReconnect schedules a reconnection attempt (caller must hold lock).
func (m *Manager) scheduleReconnect() {
	if m.reconnectCancel != nil {
		m.reconnectCancel()
	}

	ctx, cancel := context.WithCancel(m.ctx)
	m.reconnectCancel = cancel

	m.reconnectAttempts++
	attempt := m.reconnectAttempts
	delay := m.config.ReconnectDelay
	exitNodeID := m.exitNodeID
	entryRelay := m.entryRelay

	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			// Attempt reconnect
			_ = m.Connect(ctx, exitNodeID, entryRelay)
			_ = attempt // For logging
		}
	}()
}

// Disconnect tears down the connection.
func (m *Manager) Disconnect(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Cancel any pending reconnect
	if m.reconnectCancel != nil {
		m.reconnectCancel()
		m.reconnectCancel = nil
	}

	// Validate state
	if m.state == StateDisconnected || m.state == StateDisconnecting {
		return nil
	}

	m.setState(StateDisconnecting)

	// Disconnection will be completed by the daemon that calls SetDisconnected
	return nil
}

// SetDisconnected marks the connection as fully torn down.
// Called by the daemon after MESHX client and TUN are stopped.
func (m *Manager) SetDisconnected() {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Disable kill-switch
	m.killSwitchLock.Lock()
	if m.config.KillSwitchEnabled {
		_ = m.killSwitch.Disable()
	}
	m.killSwitchLock.Unlock()

	// Clear connection info
	m.exitCountry = ""
	m.exitRegion = ""
	m.exitIP = nil
	m.exitNodeID = nil
	m.entryRelay = ""
	m.connectedAt = time.Time{}
	atomic.StoreUint64(&m.bytesUp, 0)
	atomic.StoreUint64(&m.bytesDown, 0)
	atomic.StoreInt32(&m.latencyMs, 0)

	m.setState(StateDisconnected)
}

// UpdateStats updates traffic statistics.
func (m *Manager) UpdateStats(bytesUp, bytesDown uint64, latencyMs int) {
	atomic.AddUint64(&m.bytesUp, bytesUp)
	atomic.AddUint64(&m.bytesDown, bytesDown)
	atomic.StoreInt32(&m.latencyMs, int32(latencyMs))
}

// EnableKillSwitch enables the kill-switch.
func (m *Manager) EnableKillSwitch() error {
	m.mu.Lock()
	m.config.KillSwitchEnabled = true
	m.mu.Unlock()

	m.killSwitchLock.Lock()
	defer m.killSwitchLock.Unlock()

	// Only enable if connected
	if m.State() == StateConnected {
		return m.killSwitch.Enable()
	}
	return nil
}

// DisableKillSwitch disables the kill-switch.
func (m *Manager) DisableKillSwitch() error {
	m.mu.Lock()
	m.config.KillSwitchEnabled = false
	m.mu.Unlock()

	m.killSwitchLock.Lock()
	defer m.killSwitchLock.Unlock()
	return m.killSwitch.Disable()
}

// Close cleans up all resources.
func (m *Manager) Close() error {
	m.cancel()

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.reconnectCancel != nil {
		m.reconnectCancel()
	}

	m.killSwitchLock.Lock()
	_ = m.killSwitch.Disable()
	m.killSwitchLock.Unlock()

	m.setState(StateDisconnected)
	return nil
}
