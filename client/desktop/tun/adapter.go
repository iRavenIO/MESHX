// Package tun provides a cross-platform TUN interface abstraction for the MESHX desktop client.
//
// The TUN adapter captures IP packets and routes them through the MESHX overlay network.
// Platform-specific implementations:
//   - darwin.go: macOS utun using wireguard-go/tun
//   - windows.go: Windows WinTun
package tun

import (
	"errors"
	"io"
	"net"
)

// Errors
var (
	ErrTUNNotAvailable   = errors.New("TUN interface not available")
	ErrTUNAlreadyRunning = errors.New("TUN interface already running")
	ErrTUNNotRunning     = errors.New("TUN interface not running")
	ErrTUNCreateFailed   = errors.New("failed to create TUN interface")
	ErrRoutingFailed     = errors.New("failed to configure routing")
)

// Config holds TUN interface configuration.
type Config struct {
	// Name is the interface name (optional, platform may auto-generate).
	Name string

	// MTU is the Maximum Transmission Unit (default: 1420 for WireGuard compatibility).
	MTU int

	// Address is the IP address to assign to the TUN interface.
	Address net.IP

	// Netmask is the network mask for the TUN interface.
	Netmask net.IPMask

	// DNS servers to use when connected (routes DNS through the tunnel).
	DNS []net.IP

	// ExcludedRoutes are CIDR ranges that should NOT go through the tunnel.
	ExcludedRoutes []*net.IPNet

	// IncludedRoutes are CIDR ranges that SHOULD go through the tunnel.
	// If empty, all traffic goes through (full tunnel mode).
	IncludedRoutes []*net.IPNet
}

// DefaultConfig returns a sensible default TUN configuration.
func DefaultConfig() Config {
	return Config{
		Name: "", // Let the OS assign
		MTU:  1420,
		Address: net.ParseIP("10.66.66.1"),
		Netmask: net.CIDRMask(24, 32),
		DNS: []net.IP{
			net.ParseIP("10.66.66.1"), // DNS through tunnel
		},
		ExcludedRoutes: nil,
		IncludedRoutes: nil, // Full tunnel
	}
}

// Stats holds TUN interface statistics.
type Stats struct {
	PacketsIn   uint64
	PacketsOut  uint64
	BytesIn     uint64
	BytesOut    uint64
	DroppedIn   uint64
	DroppedOut  uint64
}

// Adapter defines the interface for TUN device operations.
type Adapter interface {
	// Create initializes the TUN interface.
	Create(cfg Config) error

	// Start begins packet capture.
	Start() error

	// Stop halts packet capture.
	Stop() error

	// Close releases all TUN resources.
	Close() error

	// Name returns the assigned interface name.
	Name() string

	// IsRunning returns true if the TUN is actively capturing.
	IsRunning() bool

	// Read reads a packet from the TUN interface.
	// The returned slice is valid until the next Read call.
	Read() ([]byte, error)

	// Write sends a packet to the TUN interface.
	Write(packet []byte) (int, error)

	// Stats returns current interface statistics.
	Stats() Stats
}

// PacketHandler is called for each packet captured from the TUN interface.
type PacketHandler func(packet []byte) error

// StreamAdapter wraps an Adapter to provide io.ReadWriteCloser semantics.
type StreamAdapter struct {
	adapter Adapter
}

// NewStreamAdapter creates a StreamAdapter from an Adapter.
func NewStreamAdapter(a Adapter) *StreamAdapter {
	return &StreamAdapter{adapter: a}
}

// Read implements io.Reader.
func (s *StreamAdapter) Read(p []byte) (n int, err error) {
	packet, err := s.adapter.Read()
	if err != nil {
		return 0, err
	}
	if len(packet) > len(p) {
		return 0, io.ErrShortBuffer
	}
	copy(p, packet)
	return len(packet), nil
}

// Write implements io.Writer.
func (s *StreamAdapter) Write(p []byte) (n int, err error) {
	return s.adapter.Write(p)
}

// Close implements io.Closer.
func (s *StreamAdapter) Close() error {
	return s.adapter.Close()
}
