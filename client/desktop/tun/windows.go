//go:build windows
// +build windows

// Package tun provides Windows TUN interface implementation using WinTun.
package tun

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
)

// WindowsTUN implements Adapter for Windows using WinTun.
// This is a stub implementation - full WinTun integration requires the wintun.dll.
type WindowsTUN struct {
	config  Config
	name    string
	running atomic.Bool
	closed  atomic.Bool

	// Read buffer
	readBuf []byte

	// Statistics
	stats Stats

	mu sync.Mutex
}

// NewWindowsTUN creates a new Windows TUN adapter.
func NewWindowsTUN() *WindowsTUN {
	return &WindowsTUN{
		readBuf: make([]byte, 65535),
	}
}

// Create initializes the WinTun interface on Windows.
func (t *WindowsTUN) Create(cfg Config) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.running.Load() {
		return ErrTUNAlreadyRunning
	}

	t.config = cfg

	// TODO: Implement WinTun creation
	// This requires loading wintun.dll and calling WintunCreateAdapter
	// See: https://www.wintun.net/

	// For now, assign a placeholder name
	if cfg.Name != "" {
		t.name = cfg.Name
	} else {
		t.name = "MESHX"
	}

	return fmt.Errorf("%w: WinTun not yet implemented", ErrTUNCreateFailed)
}

// configureInterface sets up IP addressing and routing on Windows.
func (t *WindowsTUN) configureInterface() error {
	// Configure interface using netsh
	addr := t.config.Address.String()
	mask := net.IP(t.config.Netmask).String()

	_ = addr
	_ = mask

	// TODO: Use netsh or Windows API to configure interface
	// netsh interface ip set address "MESHX" static 10.66.66.1 255.255.255.0

	return nil
}

// Start begins packet capture.
func (t *WindowsTUN) Start() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.running.Load() {
		return ErrTUNAlreadyRunning
	}

	t.running.Store(true)
	return nil
}

// Stop halts packet capture.
func (t *WindowsTUN) Stop() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.running.Load() {
		return ErrTUNNotRunning
	}

	t.running.Store(false)
	return nil
}

// Close releases all TUN resources.
func (t *WindowsTUN) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed.Load() {
		return nil
	}

	t.running.Store(false)
	t.closed.Store(true)

	// TODO: Release WinTun resources

	return nil
}

// Name returns the assigned interface name.
func (t *WindowsTUN) Name() string {
	return t.name
}

// IsRunning returns true if the TUN is actively capturing.
func (t *WindowsTUN) IsRunning() bool {
	return t.running.Load()
}

// Read reads a packet from the TUN interface.
func (t *WindowsTUN) Read() ([]byte, error) {
	if !t.running.Load() {
		return nil, ErrTUNNotRunning
	}

	// TODO: Implement WinTun read
	return nil, fmt.Errorf("WinTun read not implemented")
}

// Write sends a packet to the TUN interface.
func (t *WindowsTUN) Write(packet []byte) (int, error) {
	if !t.running.Load() {
		return 0, ErrTUNNotRunning
	}

	// TODO: Implement WinTun write
	return 0, fmt.Errorf("WinTun write not implemented")
}

// Stats returns current interface statistics.
func (t *WindowsTUN) Stats() Stats {
	return Stats{
		PacketsIn:  atomic.LoadUint64(&t.stats.PacketsIn),
		PacketsOut: atomic.LoadUint64(&t.stats.PacketsOut),
		BytesIn:    atomic.LoadUint64(&t.stats.BytesIn),
		BytesOut:   atomic.LoadUint64(&t.stats.BytesOut),
		DroppedIn:  atomic.LoadUint64(&t.stats.DroppedIn),
		DroppedOut: atomic.LoadUint64(&t.stats.DroppedOut),
	}
}

// NewAdapter creates the platform-appropriate TUN adapter.
func NewAdapter() Adapter {
	return NewWindowsTUN()
}
