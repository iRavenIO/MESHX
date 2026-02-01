//go:build darwin
// +build darwin

// Package connection provides macOS kill-switch implementation using PF (Packet Filter).
package connection

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// DarwinKillSwitch implements KillSwitch for macOS using PF.
type DarwinKillSwitch struct {
	enabled   bool
	endpoints map[string]bool
	pfAnchor  string
	mu        sync.Mutex
}

// NewKillSwitch creates a new macOS kill-switch.
func NewKillSwitch() KillSwitch {
	return &DarwinKillSwitch{
		endpoints: make(map[string]bool),
		pfAnchor:  "com.meshx.killswitch",
	}
}

// Enable activates the kill-switch using PF rules.
func (ks *DarwinKillSwitch) Enable() error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if ks.enabled {
		return nil
	}

	// Generate PF rules
	rules := ks.generateRules()

	// Write rules to temporary file
	tmpDir := os.TempDir()
	rulesFile := filepath.Join(tmpDir, "meshx-killswitch.conf")
	if err := os.WriteFile(rulesFile, []byte(rules), 0600); err != nil {
		return fmt.Errorf("failed to write PF rules: %w", err)
	}
	defer os.Remove(rulesFile)

	// Load rules into PF anchor
	cmd := exec.Command("pfctl", "-a", ks.pfAnchor, "-f", rulesFile)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to load PF rules: %v: %s", err, output)
	}

	// Enable PF if not already enabled
	cmd = exec.Command("pfctl", "-e")
	_ = cmd.Run() // Ignore error if already enabled

	ks.enabled = true
	return nil
}

// Disable deactivates the kill-switch.
func (ks *DarwinKillSwitch) Disable() error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if !ks.enabled {
		return nil
	}

	// Flush the anchor rules
	cmd := exec.Command("pfctl", "-a", ks.pfAnchor, "-F", "all")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to flush PF rules: %v: %s", err, output)
	}

	ks.enabled = false
	return nil
}

// IsEnabled returns true if the kill-switch is active.
func (ks *DarwinKillSwitch) IsEnabled() bool {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	return ks.enabled
}

// AllowEndpoint adds an exception for a specific endpoint.
func (ks *DarwinKillSwitch) AllowEndpoint(endpoint string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	ks.endpoints[endpoint] = true

	if ks.enabled {
		// Reload rules with new endpoint
		return ks.reloadRules()
	}
	return nil
}

// RemoveEndpoint removes an endpoint exception.
func (ks *DarwinKillSwitch) RemoveEndpoint(endpoint string) error {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	delete(ks.endpoints, endpoint)

	if ks.enabled {
		return ks.reloadRules()
	}
	return nil
}

// generateRules creates PF rules for the kill-switch.
func (ks *DarwinKillSwitch) generateRules() string {
	rules := `# MESHX Kill-Switch Rules
# Block all traffic except:
# - Loopback
# - DHCP
# - Allowed MESHX endpoints

# Allow loopback
pass quick on lo0 all

# Allow DHCP
pass quick proto udp from any port 68 to any port 67
pass quick proto udp from any port 67 to any port 68

`

	// Add allowed endpoints
	for endpoint := range ks.endpoints {
		rules += fmt.Sprintf("# Allow MESHX endpoint\npass quick proto udp to %s\npass quick proto tcp to %s\n\n", endpoint, endpoint)
	}

	// Allow traffic on utun interfaces (MESHX tunnel)
	rules += `# Allow traffic on MESHX TUN interface
pass quick on utun inet all
pass quick on utun inet6 all

# Block everything else
block drop all
`

	return rules
}

// reloadRules reloads the PF rules (caller must hold lock).
func (ks *DarwinKillSwitch) reloadRules() error {
	rules := ks.generateRules()

	tmpDir := os.TempDir()
	rulesFile := filepath.Join(tmpDir, "meshx-killswitch.conf")
	if err := os.WriteFile(rulesFile, []byte(rules), 0600); err != nil {
		return fmt.Errorf("failed to write PF rules: %w", err)
	}
	defer os.Remove(rulesFile)

	cmd := exec.Command("pfctl", "-a", ks.pfAnchor, "-f", rulesFile)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to reload PF rules: %v: %s", err, output)
	}

	return nil
}
