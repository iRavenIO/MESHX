// Package server provides network configuration handlers for MESHX Manager.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// NetworkConfigRequest represents a request to configure node networking.
type NetworkConfigRequest struct {
	DryRun bool `json:"dry_run"`
}

// NetworkConfigResponse represents the result of network configuration.
type NetworkConfigResponse struct {
	Success          bool                 `json:"success"`
	NodeID           string               `json:"node_id"`
	NodeName         string               `json:"node_name,omitempty"`
	NodeType         string               `json:"node_type"`
	Configuration    NetworkConfigDetails `json:"configuration,omitempty"`
	CommandsExecuted []string             `json:"commands_executed,omitempty"`
	ServiceRestarted bool                 `json:"service_restarted,omitempty"`
	Error            string               `json:"error,omitempty"`
}

// NetworkConfigDetails contains the details of what was configured.
type NetworkConfigDetails struct {
	IPForwarding    IPForwardingConfig    `json:"ip_forwarding"`
	NATMasquerade   NATMasqueradeConfig   `json:"nat_masquerade,omitempty"`
	IPTablesPersist IPTablesPersistConfig `json:"iptables_persistent,omitempty"`
	Journald        JournaldConfig        `json:"journald"`
}

// IPForwardingConfig represents IP forwarding configuration status.
type IPForwardingConfig struct {
	Configured bool   `json:"configured"`
	Value      string `json:"value"`
}

// NATMasqueradeConfig represents NAT MASQUERADE configuration status.
type NATMasqueradeConfig struct {
	Configured bool   `json:"configured"`
	Interface  string `json:"interface"`
	Rule       string `json:"rule"`
}

// IPTablesPersistConfig represents iptables-persistent installation status.
type IPTablesPersistConfig struct {
	Installed bool `json:"installed"`
}

// JournaldConfig represents journald configuration status.
type JournaldConfig struct {
	Configured bool `json:"configured"`
}

// NetworkStatusResponse represents the current network configuration status.
type NetworkStatusResponse struct {
	Success           bool       `json:"success"`
	NodeID            string     `json:"node_id"`
	NodeType          string     `json:"node_type"`
	NetworkConfigured bool       `json:"network_configured"`
	ConfiguredAt      *time.Time `json:"configured_at,omitempty"`
	Status            string     `json:"status"` // "configured", "partial", "not_configured", "unknown"
	IPForwarding      bool       `json:"ip_forwarding"`
	NATConfigured     bool       `json:"nat_configured,omitempty"`
	Error             string     `json:"error,omitempty"`
}

// handleAPIConfigureNetwork configures network settings on a node via SSH.
// POST /api/nodes/{id}/configure-network
func (s *Server) handleAPIConfigureNetwork(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "configure-network" {
		writeJSON(w, http.StatusBadRequest, NetworkConfigResponse{
			Success: false,
			Error:   "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Parse request body
	var req NetworkConfigRequest
	if r.Body != nil {
		defer r.Body.Close()
		json.NewDecoder(r.Body).Decode(&req)
	}

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		writeJSON(w, http.StatusNotFound, NetworkConfigResponse{
			Success: false,
			NodeID:  nodeID,
			Error:   "Node not found",
		})
		return
	}

	// Validate node type - only relay/exit need network configuration
	if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
		writeJSON(w, http.StatusBadRequest, NetworkConfigResponse{
			Success:  false,
			NodeID:   nodeID,
			NodeName: node.Name,
			NodeType: string(node.Role),
			Error:    "Network configuration is only applicable to relay and exit nodes",
		})
		return
	}

	// Validate node status - must be activated or connected
	if node.Status != store.NodeStatusActivated && node.Status != store.NodeStatusConnected {
		writeJSON(w, http.StatusBadRequest, NetworkConfigResponse{
			Success:  false,
			NodeID:   nodeID,
			NodeName: node.Name,
			NodeType: string(node.Role),
			Error:    fmt.Sprintf("Node must be activated or connected (current status: %s)", node.Status),
		})
		return
	}

	// Validate node has IP address
	if node.IPAddress == "" {
		writeJSON(w, http.StatusBadRequest, NetworkConfigResponse{
			Success:  false,
			NodeID:   nodeID,
			NodeName: node.Name,
			NodeType: string(node.Role),
			Error:    "Node has no IP address configured",
		})
		return
	}

	// Check if we have SSH client available
	if s.sshClient == nil {
		writeJSON(w, http.StatusInternalServerError, NetworkConfigResponse{
			Success:  false,
			NodeID:   nodeID,
			NodeName: node.Name,
			NodeType: string(node.Role),
			Error:    "SSH client not configured",
		})
		return
	}

	// Get SSH key path from provider account or global settings
	sshKeyPath := ""
	if node.ProviderAccountID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHKeyPath != "" {
			sshKeyPath = account.SSHKeyPath
		}
	}
	if sshKeyPath == "" {
		// Fall back to global SSH settings
		sshSettings, _ := s.settings.GetSSHSettings()
		if sshSettings != nil && sshSettings.KeyPath != "" {
			sshKeyPath = sshSettings.KeyPath
		}
	}
	if sshKeyPath != "" {
		s.sshClient.SetKeyPath(sshKeyPath)
		log.Printf("[NetworkConfig] Using SSH key: %s", sshKeyPath)
	}

	// Build the configuration script based on node role
	script := buildNetworkConfigScript(node.Role)
	commands := getNetworkConfigCommands(node.Role)

	if req.DryRun {
		// Return what would be executed without actually doing it
		writeJSON(w, http.StatusOK, NetworkConfigResponse{
			Success:          true,
			NodeID:           nodeID,
			NodeName:         node.Name,
			NodeType:         string(node.Role),
			CommandsExecuted: commands,
			Configuration: NetworkConfigDetails{
				IPForwarding: IPForwardingConfig{
					Configured: true,
					Value:      "1",
				},
				NATMasquerade: NATMasqueradeConfig{
					Configured: node.Role == store.NodeRoleExit,
					Interface:  "eth0 (detected at runtime)",
					Rule:       "POSTROUTING -o <interface> -j MASQUERADE",
				},
				IPTablesPersist: IPTablesPersistConfig{
					Installed: node.Role == store.NodeRoleExit,
				},
				Journald: JournaldConfig{
					Configured: true,
				},
			},
		})
		return
	}

	// Execute the configuration script via SSH
	log.Printf("[NetworkConfig] Configuring network on node %s (%s)", node.Name, node.IPAddress)

	steps := []ssh.ExecStep{
		{
			Name:    "Configure Network",
			Command: script,
			Timeout: 120 * time.Second, // Network config can take time (apt-get install)
		},
	}

	results, err := s.sshClient.ExecuteSteps(r.Context(), node.IPAddress, 22, "root", steps, nil)
	if err != nil {
		log.Printf("[NetworkConfig] Failed to configure network on %s: %v", node.Name, err)
		writeJSON(w, http.StatusInternalServerError, NetworkConfigResponse{
			Success:  false,
			NodeID:   nodeID,
			NodeName: node.Name,
			NodeType: string(node.Role),
			Error:    fmt.Sprintf("SSH command failed: %v", err),
		})
		return
	}

	// Get output from results
	var output string
	if len(results) > 0 {
		output = results[0].Output
	}

	// Parse output to determine what was configured
	config := parseNetworkConfigOutput(output, node.Role)

	// Update database to mark network as configured
	if err := s.nodes.UpdateNetworkConfigured(nodeID, true); err != nil {
		log.Printf("[NetworkConfig] Failed to update database for %s: %v", node.Name, err)
	}

	// Log audit event
	operator := auth.GetOperatorFromContext(r.Context())
	s.audit.LogSuccess(operator, "NETWORK_CONFIGURED", "node", node.ID,
		fmt.Sprintf("Configured network on %s (%s): IP forwarding enabled%s",
			node.Name, node.Role,
			func() string {
				if node.Role == store.NodeRoleExit {
					return ", NAT MASQUERADE enabled"
				}
				return ""
			}()))

	log.Printf("[NetworkConfig] Successfully configured network on %s", node.Name)

	writeJSON(w, http.StatusOK, NetworkConfigResponse{
		Success:          true,
		NodeID:           nodeID,
		NodeName:         node.Name,
		NodeType:         string(node.Role),
		Configuration:    config,
		CommandsExecuted: commands,
		ServiceRestarted: true,
	})
}

// handleAPINetworkStatus returns the current network configuration status.
// GET /api/nodes/{id}/network-status
func (s *Server) handleAPINetworkStatus(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "network-status" {
		writeJSON(w, http.StatusBadRequest, NetworkStatusResponse{
			Success: false,
			Error:   "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		writeJSON(w, http.StatusNotFound, NetworkStatusResponse{
			Success: false,
			NodeID:  nodeID,
			Error:   "Node not found",
		})
		return
	}

	// For client/admin nodes, network config is not applicable
	if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
		writeJSON(w, http.StatusOK, NetworkStatusResponse{
			Success:           true,
			NodeID:            nodeID,
			NodeType:          string(node.Role),
			NetworkConfigured: true,
			Status:            "not_applicable",
		})
		return
	}

	// If node has no IP, we can't check status
	if node.IPAddress == "" {
		writeJSON(w, http.StatusOK, NetworkStatusResponse{
			Success:           true,
			NodeID:            nodeID,
			NodeType:          string(node.Role),
			NetworkConfigured: node.NetworkConfigured,
			ConfiguredAt:      node.NetworkConfiguredAt,
			Status:            "unknown",
			Error:             "No IP address configured",
		})
		return
	}

	// If SSH client is available, try to verify actual status
	if s.sshClient != nil {
		// Get SSH key path from provider account or global settings
		sshKeyPath := ""
		if node.ProviderAccountID != "" {
			account, err := s.providers.Get(node.ProviderAccountID)
			if err == nil && account != nil && account.SSHKeyPath != "" {
				sshKeyPath = account.SSHKeyPath
			}
		}
		if sshKeyPath == "" {
			sshSettings, _ := s.settings.GetSSHSettings()
			if sshSettings != nil && sshSettings.KeyPath != "" {
				sshKeyPath = sshSettings.KeyPath
			}
		}
		if sshKeyPath != "" {
			s.sshClient.SetKeyPath(sshKeyPath)
		}

		status, ipFwd, natCfg := s.verifyNetworkConfigViaSSH(r.Context(), node)
		writeJSON(w, http.StatusOK, NetworkStatusResponse{
			Success:           true,
			NodeID:            nodeID,
			NodeType:          string(node.Role),
			NetworkConfigured: node.NetworkConfigured,
			ConfiguredAt:      node.NetworkConfiguredAt,
			Status:            status,
			IPForwarding:      ipFwd,
			NATConfigured:     natCfg,
		})
		return
	}

	// Return database status only
	status := "not_configured"
	if node.NetworkConfigured {
		status = "configured"
	}

	writeJSON(w, http.StatusOK, NetworkStatusResponse{
		Success:           true,
		NodeID:            nodeID,
		NodeType:          string(node.Role),
		NetworkConfigured: node.NetworkConfigured,
		ConfiguredAt:      node.NetworkConfiguredAt,
		Status:            status,
	})
}

// verifyNetworkConfigViaSSH checks actual network configuration via SSH.
func (s *Server) verifyNetworkConfigViaSSH(ctx context.Context, node *store.Node) (status string, ipForwarding bool, natConfigured bool) {
	// Default to unknown
	status = "unknown"

	script := `#!/bin/bash
IP_FWD=$(cat /proc/sys/net/ipv4/ip_forward 2>/dev/null || echo "0")
NAT_RULE=$(iptables -t nat -L POSTROUTING -n 2>/dev/null | grep -c MASQUERADE || echo "0")
echo "{\"ip_forwarding\": $IP_FWD, \"nat_rules\": $NAT_RULE}"
`
	steps := []ssh.ExecStep{
		{
			Name:    "Verify Network Config",
			Command: script,
			Timeout: 10 * time.Second,
		},
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, "root", steps, nil)
	if err != nil {
		return "unknown", false, false
	}

	var output string
	if len(results) > 0 {
		output = results[0].Output
	}

	// Parse JSON output
	var result struct {
		IPForwarding int `json:"ip_forwarding"`
		NATRules     int `json:"nat_rules"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		return "unknown", false, false
	}

	ipForwarding = result.IPForwarding == 1
	natConfigured = result.NATRules > 0

	// Determine status
	if node.Role == store.NodeRoleExit {
		if ipForwarding && natConfigured {
			status = "configured"
		} else if ipForwarding || natConfigured {
			status = "partial"
		} else {
			status = "not_configured"
		}
	} else {
		// Relay only needs IP forwarding
		if ipForwarding {
			status = "configured"
		} else {
			status = "not_configured"
		}
	}

	return
}

// buildNetworkConfigScript generates the bash script for network configuration.
func buildNetworkConfigScript(role store.NodeRole) string {
	// Base script for all relay/exit nodes
	script := `#!/bin/bash
set -e

echo "=== MESHX Network Configuration ==="
echo "Node role: ` + string(role) + `"

# 1. Enable IP forwarding (persistent)
echo "Configuring IP forwarding..."
echo 'net.ipv4.ip_forward = 1' > /etc/sysctl.d/99-meshx.conf
echo 'net.ipv6.conf.all.forwarding = 1' >> /etc/sysctl.d/99-meshx.conf
sysctl -p /etc/sysctl.d/99-meshx.conf
echo "IP forwarding enabled"
`

	// Exit nodes need NAT MASQUERADE
	if role == store.NodeRoleExit {
		script += `
# 2. Detect primary network interface
PRIMARY_IF=$(ip route | grep default | awk '{print $5}' | head -1)
if [ -z "$PRIMARY_IF" ]; then
    echo "ERROR: Could not detect primary network interface"
    exit 1
fi
echo "Detected primary interface: $PRIMARY_IF"

# 3. Add NAT MASQUERADE rule (idempotent - check if exists first)
if ! iptables -t nat -C POSTROUTING -o $PRIMARY_IF -j MASQUERADE 2>/dev/null; then
    iptables -t nat -A POSTROUTING -o $PRIMARY_IF -j MASQUERADE
    echo "Added MASQUERADE rule for $PRIMARY_IF"
else
    echo "MASQUERADE rule already exists"
fi

# 4. Install iptables-persistent and save rules
echo "Installing iptables-persistent..."
DEBIAN_FRONTEND=noninteractive apt-get install -y iptables-persistent
netfilter-persistent save
echo "iptables rules persisted"
`
	}

	// Common final steps
	script += `
# Configure journald for proper logging
echo "Configuring journald..."
mkdir -p /var/log/journal
systemctl restart systemd-journald

# Restart meshx service
echo "Restarting meshx service..."
systemctl restart meshx || echo "meshx service not running (will start on next activation)"

# Verification
echo ""
echo "=== Verification ==="
echo "IP forwarding: $(cat /proc/sys/net/ipv4/ip_forward)"
`

	if role == store.NodeRoleExit {
		script += `echo "NAT rules:"
iptables -t nat -L POSTROUTING -n -v | grep MASQUERADE || echo "No MASQUERADE rules found"
`
	}

	script += `
echo ""
echo "=== Configuration Complete ==="
`

	return script
}

// getNetworkConfigCommands returns a list of commands that will be executed.
func getNetworkConfigCommands(role store.NodeRole) []string {
	commands := []string{
		"echo 'net.ipv4.ip_forward = 1' > /etc/sysctl.d/99-meshx.conf",
		"echo 'net.ipv6.conf.all.forwarding = 1' >> /etc/sysctl.d/99-meshx.conf",
		"sysctl -p /etc/sysctl.d/99-meshx.conf",
	}

	if role == store.NodeRoleExit {
		commands = append(commands,
			"iptables -t nat -A POSTROUTING -o $PRIMARY_IF -j MASQUERADE",
			"apt-get install -y iptables-persistent",
			"netfilter-persistent save",
		)
	}

	commands = append(commands,
		"mkdir -p /var/log/journal",
		"systemctl restart systemd-journald",
		"systemctl restart meshx",
	)

	return commands
}

// parseNetworkConfigOutput parses the script output to determine what was configured.
func parseNetworkConfigOutput(output string, role store.NodeRole) NetworkConfigDetails {
	config := NetworkConfigDetails{
		IPForwarding: IPForwardingConfig{
			Configured: strings.Contains(output, "IP forwarding enabled") || strings.Contains(output, "ip_forward"),
			Value:      "1",
		},
		Journald: JournaldConfig{
			Configured: strings.Contains(output, "journald"),
		},
	}

	if role == store.NodeRoleExit {
		// Try to extract interface name from output
		iface := "eth0" // default
		if idx := strings.Index(output, "primary interface:"); idx != -1 {
			line := output[idx:]
			if nl := strings.Index(line, "\n"); nl != -1 {
				parts := strings.Fields(line[:nl])
				if len(parts) >= 3 {
					iface = parts[2]
				}
			}
		}

		config.NATMasquerade = NATMasqueradeConfig{
			Configured: strings.Contains(output, "MASQUERADE"),
			Interface:  iface,
			Rule:       fmt.Sprintf("POSTROUTING -o %s -j MASQUERADE", iface),
		}
		config.IPTablesPersist = IPTablesPersistConfig{
			Installed: strings.Contains(output, "iptables-persistent") || strings.Contains(output, "persisted"),
		}
	}

	return config
}
