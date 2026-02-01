//go:build darwin
// +build darwin

// Package tun provides macOS TUN interface implementation using the utun driver.
package tun

import (
	"fmt"
	"net"
	"os/exec"
	"sync"
	"sync/atomic"
)

// DarwinTUN implements Adapter for macOS using utun.
type DarwinTUN struct {
	config  Config
	name    string
	running atomic.Bool
	closed  atomic.Bool

	// File descriptor for the utun device
	fd int

	// Read buffer
	readBuf []byte

	// Statistics
	stats Stats

	mu sync.Mutex
}

// NewDarwinTUN creates a new macOS TUN adapter.
func NewDarwinTUN() *DarwinTUN {
	return &DarwinTUN{
		fd:      -1,
		readBuf: make([]byte, 65535),
	}
}

// Create initializes the utun interface on macOS.
func (t *DarwinTUN) Create(cfg Config) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.running.Load() {
		return ErrTUNAlreadyRunning
	}

	t.config = cfg

	// Use native utun creation
	fd, name, err := openUtun()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTUNCreateFailed, err)
	}

	t.fd = fd
	t.name = name

	// Configure the interface
	if err := t.configureInterface(); err != nil {
		t.closeInternal()
		return fmt.Errorf("%w: %v", ErrRoutingFailed, err)
	}

	return nil
}

// configureInterface sets up IP addressing and routing.
func (t *DarwinTUN) configureInterface() error {
	// Set MTU
	mtu := t.config.MTU
	if mtu == 0 {
		mtu = 1420
	}

	// Configure interface IP and MTU using ifconfig
	addr := t.config.Address.String()
	mask := net.IP(t.config.Netmask).String()

	// ifconfig utunX inet 10.66.66.1 10.66.66.1 netmask 255.255.255.0 mtu 1420 up
	cmd := exec.Command("ifconfig", t.name,
		"inet", addr, addr,
		"netmask", mask,
		"mtu", fmt.Sprintf("%d", mtu),
		"up",
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ifconfig failed: %v: %s", err, output)
	}

	return nil
}

// Start begins packet capture.
func (t *DarwinTUN) Start() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.fd < 0 {
		return ErrTUNNotRunning
	}

	if t.running.Load() {
		return ErrTUNAlreadyRunning
	}

	t.running.Store(true)
	return nil
}

// Stop halts packet capture.
func (t *DarwinTUN) Stop() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.running.Load() {
		return ErrTUNNotRunning
	}

	t.running.Store(false)
	return nil
}

// Close releases all TUN resources.
func (t *DarwinTUN) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.closeInternal()
}

// closeInternal releases resources (caller must hold lock).
func (t *DarwinTUN) closeInternal() error {
	if t.closed.Load() {
		return nil
	}

	t.running.Store(false)
	t.closed.Store(true)

	if t.fd >= 0 {
		closeUtun(t.fd)
		t.fd = -1
	}

	return nil
}

// Name returns the assigned interface name.
func (t *DarwinTUN) Name() string {
	return t.name
}

// IsRunning returns true if the TUN is actively capturing.
func (t *DarwinTUN) IsRunning() bool {
	return t.running.Load()
}

// Read reads a packet from the TUN interface.
func (t *DarwinTUN) Read() ([]byte, error) {
	if !t.running.Load() {
		return nil, ErrTUNNotRunning
	}

	n, err := readUtun(t.fd, t.readBuf)
	if err != nil {
		atomic.AddUint64(&t.stats.DroppedIn, 1)
		return nil, err
	}

	atomic.AddUint64(&t.stats.PacketsIn, 1)
	atomic.AddUint64(&t.stats.BytesIn, uint64(n))

	// Return a copy to avoid buffer reuse issues
	packet := make([]byte, n)
	copy(packet, t.readBuf[:n])
	return packet, nil
}

// Write sends a packet to the TUN interface.
func (t *DarwinTUN) Write(packet []byte) (int, error) {
	if !t.running.Load() {
		return 0, ErrTUNNotRunning
	}

	n, err := writeUtun(t.fd, packet)
	if err != nil {
		atomic.AddUint64(&t.stats.DroppedOut, 1)
		return 0, err
	}

	atomic.AddUint64(&t.stats.PacketsOut, 1)
	atomic.AddUint64(&t.stats.BytesOut, uint64(n))

	return n, nil
}

// Stats returns current interface statistics.
func (t *DarwinTUN) Stats() Stats {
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
	return NewDarwinTUN()
}
