//go:build windows
// +build windows

// Package connection provides Windows kill-switch implementation using WFP.
package connection

import (
	"fmt"
	"sync"
)

// WindowsKillSwitch implements KillSwitch for Windows using WFP.
// This is a stub implementation - full WFP integration requires Windows SDK.
type WindowsKillSwitch struct {
	enabled   bool
	endpoints map[string]bool
	mu        sync.Mutex
}

// NewKillSwitch creates a new Windows kill-switch.
func NewKillSwitch() KillSwitch {
	return &WindowsKillSwitch{
		endpoints: make(map[string]bool),
	}
}

// Enable activates the kill-switch using WFP rules.
func (ks *WindowsKillSwitch) Enable() error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if ks.enabled {
		return nil
	}

	// TODO: Implement WFP rules
	// This requires:
	// 1. Opening the BFE (Base Filtering Engine)
	// 2. Creating a provider and sublayer
	// 3. Adding filters to block all traffic except MESHX
	//
	// See: https://docs.microsoft.com/en-us/windows/win32/fwp/windows-filtering-platform-start-page

	return fmt.Errorf("Windows kill-switch not yet implemented")
}

// Disable deactivates the kill-switch.
func (ks *WindowsKillSwitch) Disable() error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if !ks.enabled {
		return nil
	}

	// TODO: Remove WFP filters

	ks.enabled = false
	return nil
}

// IsEnabled returns true if the kill-switch is active.
func (ks *WindowsKillSwitch) IsEnabled() bool {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	return ks.enabled
}

// AllowEndpoint adds an exception for a specific endpoint.
func (ks *WindowsKillSwitch) AllowEndpoint(endpoint string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	ks.endpoints[endpoint] = true

	// TODO: Update WFP filters
	return nil
}

// RemoveEndpoint removes an endpoint exception.
func (ks *WindowsKillSwitch) RemoveEndpoint(endpoint string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	delete(ks.endpoints, endpoint)

	// TODO: Update WFP filters
	return nil
}
