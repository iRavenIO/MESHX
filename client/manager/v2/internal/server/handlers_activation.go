// Package server provides auto-activation handlers for MESHX Manager.
// Auto-activation automates the enrollment and activation flow after VM provisioning.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/enrollment"
	internalSSH "github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// ActivationProgress tracks the progress of auto-activation.
type ActivationProgress struct {
	NodeID     string    `json:"node_id"`
	NodeName   string    `json:"node_name"`
	Status     string    `json:"status"` // waiting_ssh, ssh_ready, creating_artifact, signing, deploying, starting, checking_health, activated, failed
	Message    string    `json:"message"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Operator   string    `json:"operator"`
}

// ActivationManager manages background auto-activation processes.
type ActivationManager struct {
	mu          sync.RWMutex
	activations map[string]*ActivationProgress // nodeID -> progress
	server      *Server
}

// NewActivationManager creates a new activation manager.
func NewActivationManager(server *Server) *ActivationManager {
	return &ActivationManager{
		activations: make(map[string]*ActivationProgress),
		server:      server,
	}
}

// StartAutoActivation starts background auto-activation for a node.
func (m *ActivationManager) StartAutoActivation(ctx context.Context, nodeID, pin, operator string) error {
	m.mu.Lock()
	if _, exists := m.activations[nodeID]; exists {
		m.mu.Unlock()
		return fmt.Errorf("activation already in progress for node %s", nodeID)
	}

	node, err := m.server.nodes.Get(nodeID)
	if err != nil || node == nil {
		m.mu.Unlock()
		return fmt.Errorf("node not found: %s", nodeID)
	}

	progress := &ActivationProgress{
		NodeID:    nodeID,
		NodeName:  node.Name,
		Status:    "waiting_ssh",
		Message:   "Waiting for SSH to become available...",
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
		Operator:  operator,
	}
	m.activations[nodeID] = progress
	m.mu.Unlock()

	// Start background goroutine
	go m.runAutoActivation(nodeID, pin, operator)

	return nil
}

// GetProgress returns the current activation progress for a node.
func (m *ActivationManager) GetProgress(nodeID string) *ActivationProgress {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if p, ok := m.activations[nodeID]; ok {
		return p
	}
	return nil
}

// updateProgress updates the progress and broadcasts via WebSocket.
func (m *ActivationManager) updateProgress(nodeID, status, message string, err error) {
	m.mu.Lock()
	if p, ok := m.activations[nodeID]; ok {
		p.Status = status
		p.Message = message
		p.UpdatedAt = time.Now()
		if err != nil {
			p.Error = err.Error()
		}
	}
	m.mu.Unlock()

	// Broadcast via WebSocket if available
	if m.server.wsHub != nil {
		errorStr := ""
		if err != nil {
			errorStr = err.Error()
		}
		m.server.wsHub.Broadcast([]byte(fmt.Sprintf(`{"type":"activation_progress","node_id":"%s","status":"%s","message":"%s","error":"%s"}`,
			nodeID, status, message, errorStr)))
	}
}

// runAutoActivation runs the auto-activation flow in the background.
func (m *ActivationManager) runAutoActivation(nodeID, pin, operator string) {
	ctx := context.Background()
	log.Printf("[Activation BG] Starting background activation for node %s", nodeID)

	// Clean up when done
	defer func() {
		// Keep progress for a while for UI to display
		time.AfterFunc(5*time.Minute, func() {
			m.mu.Lock()
			delete(m.activations, nodeID)
			m.mu.Unlock()
		})
	}()

	// Get node
	node, err := m.server.nodes.Get(nodeID)
	if err != nil || node == nil {
		log.Printf("[Activation BG] Node not found: %s, error: %v", nodeID, err)
		m.updateProgress(nodeID, "failed", "Node not found", err)
		return
	}

	log.Printf("[Activation BG] Node found: %s, IP: %s", node.Name, node.IPAddress)

	if node.IPAddress == "" {
		log.Printf("[Activation BG] Node has no IP address")
		m.updateProgress(nodeID, "failed", "Node has no IP address", fmt.Errorf("no IP address"))
		return
	}

	// Step 1: Wait for SSH to be ready
	log.Printf("[Activation BG] Step 1: Waiting for SSH on %s", node.IPAddress)
	m.updateProgress(nodeID, "waiting_ssh", "Waiting for SSH to become available (cloud-init may still be running)...", nil)
	if err := m.waitForSSH(ctx, node, 5*time.Minute); err != nil {
		log.Printf("[Activation BG] SSH failed: %v", err)
		m.updateProgress(nodeID, "failed", "SSH timeout", err)
		m.server.nodes.TransitionStatus(nodeID, store.NodeStatusProvisioned) // Keep as provisioned
		return
	}
	log.Printf("[Activation BG] SSH is ready")
	m.updateProgress(nodeID, "ssh_ready", "SSH is ready", nil)

	// Step 2: Wait for cloud-init to complete
	log.Printf("[Activation BG] Step 2: Waiting for cloud-init")
	m.updateProgress(nodeID, "waiting_cloudinit", "Waiting for cloud-init to complete...", nil)
	if err := m.waitForCloudInit(ctx, node, 3*time.Minute); err != nil {
		log.Printf("[Activation BG] Cloud-init failed: %v", err)
		m.updateProgress(nodeID, "failed", "Cloud-init timeout", err)
		return
	}
	log.Printf("[Activation BG] Cloud-init complete")

	// Step 3: Create enrollment artifact
	log.Printf("[Activation BG] Step 3: Creating enrollment artifact")
	m.updateProgress(nodeID, "creating_artifact", "Creating enrollment artifact...", nil)

	enrollReq := enrollment.EnrollmentRequest{
		NodeID:   nodeID,
		NodeName: node.Name,
		Role:     node.Role,
		Platform: "linux",
		Region:   node.Region,
		Country:  node.Country,
		Rationale: fmt.Sprintf("Auto-activation for cloud-provisioned node %s", node.Name),
		Operator:  operator,
	}

	// Step 4: Sign with YubiKey
	log.Printf("[Activation BG] Step 4: Waiting for YubiKey touch")
	m.updateProgress(nodeID, "signing", "Touch YubiKey to sign enrollment artifact...", nil)

	// Broadcast YubiKey touch notification
	if m.server.wsHub != nil {
		m.server.wsHub.Broadcast([]byte(fmt.Sprintf(`{"type":"yubikey_touch","node_id":"%s","message":"Touch YubiKey to activate %s"}`,
			nodeID, node.Name)))
	}

	artifact, err := m.server.enrollmentGenerator.CreateEnrollmentArtifact(enrollReq, pin)
	if err != nil {
		log.Printf("[Activation BG] Artifact creation failed: %v", err)
		m.updateProgress(nodeID, "failed", "Failed to create/sign artifact", err)
		return
	}
	log.Printf("[Activation BG] Artifact created and signed")
	m.updateProgress(nodeID, "artifact_created", "Enrollment artifact created and signed", nil)

	// Update node status
	m.server.nodes.TransitionStatus(nodeID, store.NodeStatusArtifactCreated)

	// Step 5: Deploy artifact via SSH
	log.Printf("[Activation BG] Step 5: Deploying artifact")
	m.updateProgress(nodeID, "deploying", "Deploying enrollment artifact to node...", nil)
	if err := m.deployArtifact(ctx, node, artifact); err != nil {
		log.Printf("[Activation BG] Deploy failed: %v", err)
		m.updateProgress(nodeID, "failed", "Failed to deploy artifact", err)
		return
	}
	log.Printf("[Activation BG] Artifact deployed")
	m.server.nodes.TransitionStatus(nodeID, store.NodeStatusDistributed)
	m.updateProgress(nodeID, "deployed", "Artifact deployed to node", nil)

	// Step 6: Start the service
	log.Printf("[Activation BG] Step 6: Starting service")
	m.updateProgress(nodeID, "starting", "Starting MESHX service...", nil)
	if err := m.startService(ctx, node); err != nil {
		log.Printf("[Activation BG] Start service failed: %v", err)
		m.updateProgress(nodeID, "failed", "Failed to start service", err)
		return
	}
	log.Printf("[Activation BG] Service started")

	// Step 7: Wait for node to become healthy
	log.Printf("[Activation BG] Step 7: Checking health")
	m.updateProgress(nodeID, "checking_health", "Waiting for node to become healthy...", nil)
	if err := m.waitForHealthy(ctx, node, 2*time.Minute); err != nil {
		log.Printf("[Activation BG] Health check failed: %v", err)
		m.updateProgress(nodeID, "failed", "Node did not become healthy", err)
		return
	}

	// Success!
	log.Printf("[Activation BG] Node activated successfully!")
	m.server.nodes.TransitionStatus(nodeID, store.NodeStatusActivated)
	m.updateProgress(nodeID, "activated", "Node activated successfully!", nil)

	// Broadcast success
	if m.server.wsHub != nil {
		m.server.wsHub.Broadcast([]byte(fmt.Sprintf(`{"type":"node_activated","node_id":"%s","node_name":"%s"}`,
			nodeID, node.Name)))
	}

	// Log to audit
	m.server.audit.LogSuccess(operator, "AUTO_ACTIVATE", "node", nodeID,
		fmt.Sprintf("Auto-activated node %s", node.Name))
}

// waitForSSH waits for SSH to become available.
func (m *ActivationManager) waitForSSH(ctx context.Context, node *store.Node, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	sshUser := m.getSSHUser(node)
	sshKeyPath := m.getSSHKeyPath(node)
	attempt := 0

	// Set the SSH key path for this connection
	if sshKeyPath != "" {
		log.Printf("[SSH Wait] Using SSH key: %s", sshKeyPath)
		m.server.sshClient.SetKeyPath(sshKeyPath)
	}

	log.Printf("[SSH Wait] Starting SSH wait for %s@%s (timeout: %v)", sshUser, node.IPAddress, timeout)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		attempt++
		log.Printf("[SSH Wait] Attempt %d: Connecting to %s@%s", attempt, sshUser, node.IPAddress)

		// Try SSH connection
		result, err := m.server.sshClient.Preflight(ctx, node.IPAddress, 22, sshUser)
		if err == nil && result.Success {
			log.Printf("[SSH Wait] SSH connection successful on attempt %d", attempt)
			return nil
		}

		if err != nil {
			log.Printf("[SSH Wait] Attempt %d failed: %v", attempt, err)
		} else if result != nil {
			hostKeyKnown := result.HostKey != nil && result.HostKey.Known
			log.Printf("[SSH Wait] Attempt %d result: success=%v, hostKeyKnown=%v, error=%s", attempt, result.Success, hostKeyKnown, result.Error)
		}

		// Also try with simple TCP check if preflight fails due to host key
		if result != nil && result.HostKey != nil && !result.HostKey.Known {
			log.Printf("[SSH Wait] Host key not known, attempting to confirm: %s", result.HostKey.Fingerprint)
			// Auto-confirm host key for new cloud-provisioned nodes
			if err := m.server.sshClient.ConfirmHostKey(node.IPAddress, result.HostKey.Fingerprint, result.HostKey.KeyType); err == nil {
				log.Printf("[SSH Wait] Host key confirmed, retrying connection")
				// Try again
				result2, err2 := m.server.sshClient.Preflight(ctx, node.IPAddress, 22, sshUser)
				if err2 == nil && result2.Success {
					log.Printf("[SSH Wait] SSH connection successful after host key confirmation")
					return nil
				}
				if err2 != nil {
					log.Printf("[SSH Wait] Retry after host key confirm failed: %v", err2)
				}
			} else {
				log.Printf("[SSH Wait] Failed to confirm host key: %v", err)
			}
		}

		time.Sleep(10 * time.Second)
	}

	log.Printf("[SSH Wait] SSH not available after %d attempts", attempt)
	return fmt.Errorf("SSH not available after %v", timeout)
}

// waitForCloudInit waits for cloud-init to complete.
func (m *ActivationManager) waitForCloudInit(ctx context.Context, node *store.Node, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	sshUser := m.getSSHUser(node)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Check for cloud-init completion marker
		steps := []internalSSH.ExecStep{
			{Name: "check_marker", Command: "test -f /var/lib/meshx/.cloud-init-complete && echo 'ready'", Timeout: 10 * time.Second},
		}

		results, err := m.server.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
		if err == nil && len(results) > 0 && results[0].Success && strings.Contains(results[0].Output, "ready") {
			return nil
		}

		time.Sleep(10 * time.Second)
	}

	return fmt.Errorf("cloud-init did not complete within %v", timeout)
}

// deployArtifact deploys the enrollment artifact to the node via SSH.
func (m *ActivationManager) deployArtifact(ctx context.Context, node *store.Node, artifact *enrollment.EnrollmentArtifact) error {
	sshUser := m.getSSHUser(node)

	// Serialize artifact to JSON
	artifactJSON, err := json.Marshal(artifact)
	if err != nil {
		return fmt.Errorf("marshal artifact: %w", err)
	}

	// Escape for shell
	artifactStr := strings.ReplaceAll(string(artifactJSON), "'", "'\\''")

	// Write artifact to node and update config to enable it
	steps := []internalSSH.ExecStep{
		{
			Name:    "write_artifact",
			Command: fmt.Sprintf("echo '%s' | sudo tee /etc/meshx/enrollment.json > /dev/null", artifactStr),
			Timeout: 30 * time.Second,
		},
		{
			Name:    "set_permissions",
			Command: "sudo chmod 600 /etc/meshx/enrollment.json",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "update_config",
			Command: "sudo sed -i 's/waiting_for_activation: true/waiting_for_activation: false/' /etc/meshx/config.yaml && sudo sed -i 's/enabled: false/enabled: true/' /etc/meshx/config.yaml",
			Timeout: 10 * time.Second,
		},
	}

	log.Printf("[Activation BG] Deploying artifact to %s@%s", sshUser, node.IPAddress)

	results, err := m.server.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		log.Printf("[Activation BG] Deploy steps failed: %v", err)
		return err
	}

	for _, r := range results {
		log.Printf("[Activation BG] Step %s: success=%v, output=%s, error=%s", r.Step, r.Success, r.Output, r.Error)
		if !r.Success {
			return fmt.Errorf("step %s failed: %s", r.Step, r.Error)
		}
	}

	return nil
}

// startService starts the MESHX service on the node.
func (m *ActivationManager) startService(ctx context.Context, node *store.Node) error {
	sshUser := m.getSSHUser(node)

	steps := []internalSSH.ExecStep{
		{
			Name:    "enable_service",
			Command: "sudo systemctl enable meshx",
			Timeout: 30 * time.Second,
		},
		{
			Name:    "start_service",
			Command: "sudo systemctl start meshx",
			Timeout: 30 * time.Second,
		},
	}

	results, err := m.server.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		return err
	}

	for _, r := range results {
		if !r.Success {
			return fmt.Errorf("step %s failed: %s", r.Step, r.Error)
		}
	}

	return nil
}

// waitForHealthy waits for the node's health endpoint to report healthy.
func (m *ActivationManager) waitForHealthy(ctx context.Context, node *store.Node, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	sshUser := m.getSSHUser(node)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Check health via SSH tunnel to localhost
		steps := []internalSSH.ExecStep{
			{
				Name:    "check_health",
				Command: "curl -s http://127.0.0.1:8080/health 2>/dev/null || echo 'unreachable'",
				Timeout: 10 * time.Second,
			},
		}

		results, err := m.server.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
		if err == nil && len(results) > 0 && results[0].Success {
			output := results[0].Output
			// Parse health response
			var health struct {
				Status string `json:"status"`
			}
			if json.Unmarshal([]byte(output), &health) == nil {
				if health.Status == "healthy" || health.Status == "degraded" {
					return nil
				}
			}
		}

		time.Sleep(5 * time.Second)
	}

	return fmt.Errorf("node did not become healthy within %v", timeout)
}

// getSSHKeyPath returns the SSH key path for a node.
func (m *ActivationManager) getSSHKeyPath(node *store.Node) string {
	if node.ProviderAccountID != "" {
		account, err := m.server.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHKeyPath != "" {
			return account.SSHKeyPath
		}
	}
	return m.server.sshClient.GetKeyPath()
}

// getSSHUser returns the SSH user for a node.
func (m *ActivationManager) getSSHUser(node *store.Node) string {
	if node.ProviderAccountID != "" {
		account, err := m.server.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHUser != "" {
			return account.SSHUser
		}
	}
	return "root"
}

// handleAPIActivationStart starts auto-activation for a node.
// POST /api/activation/start
func (s *Server) handleAPIActivationStart(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Activation] Start request received")
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID string `json:"node_id"`
		PIN    string `json:"pin"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[Activation] Invalid request: %v", err)
		apiError(w, http.StatusBadRequest, "Invalid request")
		return
	}

	log.Printf("[Activation] Starting activation for node %s by %s", req.NodeID, operator)

	if req.NodeID == "" || req.PIN == "" {
		log.Printf("[Activation] Missing node_id or pin")
		apiError(w, http.StatusBadRequest, "node_id and pin are required")
		return
	}

	if s.activationManager == nil {
		log.Printf("[Activation] Activation manager not available")
		apiError(w, http.StatusServiceUnavailable, "Activation manager not available")
		return
	}

	if err := s.activationManager.StartAutoActivation(r.Context(), req.NodeID, req.PIN, operator); err != nil {
		log.Printf("[Activation] Failed to start: %v", err)
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}

	log.Printf("[Activation] Started successfully for node %s", req.NodeID)
	apiSuccess(w, map[string]string{
		"message": "Auto-activation started",
		"node_id": req.NodeID,
	})
}

// handleAPIActivationProgress returns the activation progress for a node.
// GET /api/activation/progress/{nodeID}
func (s *Server) handleAPIActivationProgress(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/activation/progress/")
	nodeID := strings.TrimSuffix(path, "/")

	if nodeID == "" {
		apiError(w, http.StatusBadRequest, "node_id is required")
		return
	}

	if s.activationManager == nil {
		apiError(w, http.StatusServiceUnavailable, "Activation manager not available")
		return
	}

	progress := s.activationManager.GetProgress(nodeID)
	if progress == nil {
		log.Printf("[Activation] Progress request for node %s - not found", nodeID)
		apiError(w, http.StatusNotFound, "No activation in progress for this node")
		return
	}

	log.Printf("[Activation] Progress for node %s: status=%s, message=%s", nodeID, progress.Status, progress.Message)
	apiSuccess(w, progress)
}
