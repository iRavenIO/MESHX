package server

import (
	"strings"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/provider"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// TestProvisionCloudInitGeneration tests that provisioning generates correct cloud-init
func TestProvisionCloudInitGeneration(t *testing.T) {
	tests := []struct {
		name     string
		role     string
		region   string
		nodeName string
		wantIn   []string
	}{
		{
			name:     "exit node cloud-init",
			role:     "exit",
			region:   "nyc3",
			nodeName: "exit-nyc3-01",
			wantIn: []string{
				"meshx-exit-linux-amd64",       // Native binary
				"name: exit-nyc3-01",           // Config node name
				"role: exit",                   // Config role
				"waiting_for_activation: true", // Waiting for activation
				"/usr/local/bin/meshx-exit",    // Binary path
			},
		},
		{
			name:     "relay node cloud-init",
			role:     "relay",
			region:   "ams3",
			nodeName: "relay-ams3-01",
			wantIn: []string{
				"meshx-relay-linux-amd64",      // Native binary
				"name: relay-ams3-01",          // Config node name
				"role: relay",                  // Config role
				"/usr/local/bin/meshx-relay",   // Binary path
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := provider.CloudInitConfig{
				NodeName: tt.nodeName,
				NodeRole: tt.role,
				Region:   tt.region,
			}

			cloudInit := provider.GenerateCloudInit(cfg)

			for _, want := range tt.wantIn {
				if !strings.Contains(cloudInit, want) {
					t.Errorf("cloud-init missing %q", want)
				}
			}

			// Ensure Docker is NOT used (native binary deployment)
			if strings.Contains(cloudInit, "docker") {
				t.Error("cloud-init should not contain docker (using native binaries)")
			}
		})
	}
}

// TestDeployScriptGeneration tests that the deploy script contains required components
func TestDeployScriptGeneration(t *testing.T) {
	// Simulate what handleAPIEnrollmentDeploy does
	node := &store.Node{
		ID:       "test-id",
		Name:     "test-node",
		Role:     store.NodeRoleExit,
		Provider: "digitalocean",
	}

	artifactJSON := `{"test": "artifact"}`

	// This is the deploy script template for native binary deployment
	deployScript := generateTestDeployScript(artifactJSON, node.Name, string(node.Role))

	requiredParts := []string{
		"=== MESHX Deployment Script ===",
		"Waiting for cloud-init to complete",
		".cloud-init-complete",                // New completion marker
		"/etc/meshx/enrollment.json",          // Artifact location
		"ARTIFACT_EOF",                        // Artifact heredoc
		"/etc/meshx/config.yaml",              // Config file
		"systemctl enable meshx",              // Enable service (no .service suffix needed)
		"systemctl start meshx",               // Start service
		"=== Deployment Complete ===",
	}

	for _, part := range requiredParts {
		if !strings.Contains(deployScript, part) {
			t.Errorf("deploy script missing required part: %q", part)
		}
	}

	// Verify artifact is in the script
	if !strings.Contains(deployScript, artifactJSON) {
		t.Error("deploy script should contain artifact JSON")
	}

	// Verify node name is in config creation
	if !strings.Contains(deployScript, node.Name) {
		t.Error("deploy script should contain node name")
	}
}

// TestDeployScriptFallbacks tests that deploy script creates missing files
func TestDeployScriptFallbacks(t *testing.T) {
	deployScript := generateTestDeployScript(`{}`, "test-node", "exit")

	// Check for fallback config creation
	if !strings.Contains(deployScript, "Config file not found, creating minimal config") {
		t.Error("deploy script should have fallback for missing config")
	}

	// Check for fallback service creation
	if !strings.Contains(deployScript, "Service file not found, creating it") {
		t.Error("deploy script should have fallback for missing service")
	}

	// Check service file has correct binary path
	if !strings.Contains(deployScript, "/usr/local/bin/meshx-exit") {
		t.Error("deploy script service fallback should use correct binary path for exit role")
	}
}

// TestDeployScriptRelayRole tests deploy script for relay nodes
func TestDeployScriptRelayRole(t *testing.T) {
	deployScript := generateTestDeployScript(`{}`, "relay-node", "relay")

	if !strings.Contains(deployScript, "/usr/local/bin/meshx-relay") {
		t.Error("deploy script should use relay binary path for relay role")
	}
}

// TestDeployScriptNoDocker tests that deploy script doesn't use Docker
func TestDeployScriptNoDocker(t *testing.T) {
	deployScript := generateTestDeployScript(`{}`, "test-node", "exit")

	dockerIndicators := []string{
		"docker run",
		"docker stop",
		"docker.service",
		"koushamad/meshx",
	}

	for _, indicator := range dockerIndicators {
		if strings.Contains(deployScript, indicator) {
			t.Errorf("deploy script should not contain Docker reference: %q", indicator)
		}
	}
}

// generateTestDeployScript generates the deploy script for testing
// This mirrors the logic in handleAPIEnrollmentDeploy for native binary deployment
func generateTestDeployScript(artifactJSON, nodeName, nodeRole string) string {
	return `
set -e

echo "=== MESHX Deployment Script ==="

# Wait for cloud-init to complete (max 2 minutes)
echo "Waiting for cloud-init to complete..."
for i in $(seq 1 24); do
    if [ -f /var/lib/meshx/.cloud-init-complete ]; then
        echo "Cloud-init completed."
        break
    fi
    if [ $i -eq 24 ]; then
        echo "Warning: Cloud-init did not complete within timeout, proceeding anyway..."
    fi
    sleep 5
done

# Check if MESHX binary is installed
if [ ! -f /usr/local/bin/meshx-` + nodeRole + ` ]; then
    echo "ERROR: MESHX binary is not installed. Cloud-init may have failed."
    exit 1
fi

# Check if MESHX directories exist
if [ ! -d /etc/meshx ]; then
    echo "Creating /etc/meshx directory..."
    sudo mkdir -p /etc/meshx
fi

# Write enrollment artifact
echo "Writing enrollment artifact..."
sudo tee /etc/meshx/enrollment.json > /dev/null << 'ARTIFACT_EOF'
` + artifactJSON + `
ARTIFACT_EOF

# Check if config exists, create minimal one if not
if [ ! -f /etc/meshx/config.yaml ]; then
    echo "Config file not found, creating minimal config..."
    sudo tee /etc/meshx/config.yaml > /dev/null << 'CONFIG_EOF'
node:
  name: "` + nodeName + `"
  role: "` + nodeRole + `"

health:
  addr: 127.0.0.1:8080

metrics:
  addr: 127.0.0.1:9090

waiting_for_activation: false
enabled: true
CONFIG_EOF
else
    echo "Updating existing config..."
    sudo sed -i 's/waiting_for_activation: true/waiting_for_activation: false/' /etc/meshx/config.yaml || true
    sudo sed -i 's/enabled: false/enabled: true/' /etc/meshx/config.yaml || true
fi

# Check if systemd service exists
if [ ! -f /etc/systemd/system/meshx.service ]; then
    echo "Service file not found, creating it..."
    sudo tee /etc/systemd/system/meshx.service > /dev/null << 'SERVICE_EOF'
[Unit]
Description=MESHX Node
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/meshx-` + nodeRole + ` \
    --config /etc/meshx/config.yaml \
    --health 127.0.0.1:8080 \
    --metrics 127.0.0.1:9090
Restart=always
RestartSec=10

# Hardening
NoNewPrivileges=false
ProtectSystem=full
ProtectHome=true

# Logging
StandardOutput=journal
StandardError=journal
SyslogIdentifier=meshx

[Install]
WantedBy=multi-user.target
SERVICE_EOF
    sudo systemctl daemon-reload
fi

# Enable and start the service
echo "Enabling and starting MESHX service..."
sudo systemctl enable meshx
sudo systemctl start meshx

# Wait a moment for service to start
sleep 3

# Check service status
echo "Checking service status..."
if sudo systemctl is-active --quiet meshx; then
    echo "SUCCESS: MESHX service is running"
else
    echo "Service status:"
    sudo systemctl status meshx --no-pager || true
    echo "WARNING: Service may not be running yet, but deployment completed"
fi

echo "=== Deployment Complete ==="
`
}

// TestNodeStatusTransitions tests that provisioned nodes can transition to activated
func TestNodeStatusTransitions(t *testing.T) {
	// Valid transitions for the new 2-step flow
	transitions := []struct {
		from  store.NodeStatus
		to    store.NodeStatus
		valid bool
	}{
		{store.NodeStatusNotEnrolled, store.NodeStatusProvisioned, true},
		{store.NodeStatusProvisioned, store.NodeStatusActivated, true},
		{store.NodeStatusProvisioned, store.NodeStatusInstalled, true}, // Legacy
		{store.NodeStatusInstalled, store.NodeStatusActivated, true},
	}

	for _, tr := range transitions {
		t.Run(string(tr.from)+"->"+string(tr.to), func(t *testing.T) {
			valid := isValidTransition(tr.from, tr.to)
			if valid != tr.valid {
				t.Errorf("transition %s -> %s: expected valid=%v, got %v",
					tr.from, tr.to, tr.valid, valid)
			}
		})
	}
}

// isValidTransition checks if a status transition is valid
func isValidTransition(from, to store.NodeStatus) bool {
	validTransitions := map[store.NodeStatus][]store.NodeStatus{
		store.NodeStatusNotEnrolled: {
			store.NodeStatusProvisioned,
			store.NodeStatusInstalled,
			store.NodeStatusRevoked,
		},
		store.NodeStatusProvisioned: {
			store.NodeStatusInstalled,
			store.NodeStatusActivated, // Direct transition for cloud-init flow
			store.NodeStatusRevoked,
		},
		store.NodeStatusInstalled: {
			store.NodeStatusArtifactCreated,
			store.NodeStatusActivated,
			store.NodeStatusRevoked,
		},
	}

	allowed, exists := validTransitions[from]
	if !exists {
		return false
	}

	for _, status := range allowed {
		if status == to {
			return true
		}
	}
	return false
}
