// Package connection provides the kill-switch interface.
package connection

// KillSwitch defines the interface for platform-specific kill-switch implementations.
// A kill-switch blocks all network traffic when the VPN disconnects unexpectedly,
// preventing IP leakage.
type KillSwitch interface {
	// Enable activates the kill-switch, blocking all non-MESHX traffic.
	Enable() error

	// Disable deactivates the kill-switch, restoring normal routing.
	Disable() error

	// IsEnabled returns true if the kill-switch is currently active.
	IsEnabled() bool

	// AllowEndpoint adds an exception for a specific endpoint (e.g., exit node).
	AllowEndpoint(endpoint string) error

	// RemoveEndpoint removes an endpoint exception.
	RemoveEndpoint(endpoint string) error
}
