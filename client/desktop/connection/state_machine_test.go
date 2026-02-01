package connection

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestNewManager(t *testing.T) {
	cfg := DefaultConfig()
	m := NewManager(cfg)

	if m == nil {
		t.Fatal("NewManager returned nil")
	}

	if m.State() != StateDisconnected {
		t.Errorf("Expected initial state Disconnected, got %s", m.State())
	}

	status := m.Status()
	if status.State != StateDisconnected {
		t.Errorf("Expected status state Disconnected, got %s", status.State)
	}
}

func TestStateTransitions(t *testing.T) {
	cfg := DefaultConfig()
	cfg.KillSwitchEnabled = false // Disable for test
	m := NewManager(cfg)

	// Track state changes
	var states []State
	m.OnStateChange(func(old, new State) {
		states = append(states, new)
	})

	ctx := context.Background()

	// Connect
	err := m.Connect(ctx, []byte("test-exit-node-id"), "localhost:1234")
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Wait for state change
	time.Sleep(50 * time.Millisecond)

	if m.State() != StateConnecting {
		t.Errorf("Expected Connecting state, got %s", m.State())
	}

	// Simulate connected
	m.SetConnected("DE", "EU", net.ParseIP("10.0.0.1"))

	if m.State() != StateConnected {
		t.Errorf("Expected Connected state, got %s", m.State())
	}

	// Check status
	status := m.Status()
	if status.ExitCountry != "DE" {
		t.Errorf("Expected exit country DE, got %s", status.ExitCountry)
	}
	if status.ExitIP.String() != "10.0.0.1" {
		t.Errorf("Expected exit IP 10.0.0.1, got %s", status.ExitIP)
	}

	// Disconnect
	err = m.Disconnect(ctx)
	if err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}

	if m.State() != StateDisconnecting {
		t.Errorf("Expected Disconnecting state, got %s", m.State())
	}

	// Simulate disconnected
	m.SetDisconnected()

	if m.State() != StateDisconnected {
		t.Errorf("Expected Disconnected state, got %s", m.State())
	}

	// Wait for all state change notifications
	time.Sleep(100 * time.Millisecond)

	// Verify at least some state changes occurred
	if len(states) < 1 {
		t.Errorf("Expected at least 1 state change, got %d", len(states))
	}
}

func TestErrorState(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AutoReconnect = false // Disable for test
	m := NewManager(cfg)

	ctx := context.Background()

	// Connect
	_ = m.Connect(ctx, []byte("test"), "localhost:1234")

	// Simulate error
	m.SetError(ErrConnectionFailed)

	if m.State() != StateError {
		t.Errorf("Expected Error state, got %s", m.State())
	}

	status := m.Status()
	if status.LastError == "" {
		t.Error("Expected error message in status")
	}
}

func TestUpdateStats(t *testing.T) {
	cfg := DefaultConfig()
	m := NewManager(cfg)

	// Update stats
	m.UpdateStats(100, 200, 50)
	m.UpdateStats(100, 200, 60)

	status := m.Status()
	if status.BytesUp != 200 {
		t.Errorf("Expected BytesUp 200, got %d", status.BytesUp)
	}
	if status.BytesDown != 400 {
		t.Errorf("Expected BytesDown 400, got %d", status.BytesDown)
	}
	if status.LatencyMs != 60 {
		t.Errorf("Expected LatencyMs 60, got %d", status.LatencyMs)
	}
}

func TestAlreadyConnectedError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.KillSwitchEnabled = false
	m := NewManager(cfg)

	ctx := context.Background()

	// First connect
	_ = m.Connect(ctx, []byte("test"), "localhost:1234")

	// Second connect should fail
	err := m.Connect(ctx, []byte("test"), "localhost:1234")
	if err != ErrAlreadyConnected {
		t.Errorf("Expected ErrAlreadyConnected, got %v", err)
	}
}

func TestClose(t *testing.T) {
	cfg := DefaultConfig()
	m := NewManager(cfg)

	err := m.Close()
	if err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	if m.State() != StateDisconnected {
		t.Errorf("Expected Disconnected after close, got %s", m.State())
	}
}
