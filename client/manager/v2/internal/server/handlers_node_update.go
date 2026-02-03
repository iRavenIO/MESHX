// Package server provides node binary update handlers for MESHX Manager.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// BinaryUpdateRequest is the API request for binary update.
type BinaryUpdateRequest struct {
	Version string `json:"version"` // e.g., "v1.1.0", "latest", "dev"
	Pin     string `json:"pin"`     // YubiKey PIN for signing artifacts during network sync
}

// BinaryUpdateProgress tracks update progress for WebSocket.
type BinaryUpdateProgress struct {
	NodeID    string    `json:"node_id"`
	NodeName  string    `json:"node_name"`
	Status    string    `json:"status"`  // starting, downloading, uploading, updating, completed, failed, rolling_back
	Step      string    `json:"step"`    // Current step name
	Message   string    `json:"message"` // Human-readable message
	Error     string    `json:"error,omitempty"`
	Progress  int       `json:"progress"` // 0-100
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BinaryUpdateManager manages binary update operations.
type BinaryUpdateManager struct {
	mu       sync.RWMutex
	progress map[string]*BinaryUpdateProgress
}

// NewBinaryUpdateManager creates a new update manager.
func NewBinaryUpdateManager() *BinaryUpdateManager {
	return &BinaryUpdateManager{
		progress: make(map[string]*BinaryUpdateProgress),
	}
}

// GetProgress returns the current progress for a node.
func (m *BinaryUpdateManager) GetProgress(nodeID string) *BinaryUpdateProgress {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.progress[nodeID]
}

// SetProgress sets the progress for a node.
func (m *BinaryUpdateManager) SetProgress(nodeID string, progress *BinaryUpdateProgress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.progress[nodeID] = progress
}

// ClearProgress clears the progress for a node.
func (m *BinaryUpdateManager) ClearProgress(nodeID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.progress, nodeID)
}

// handleAPINodeUpdateBinary handles POST /api/nodes/{id}/update-binary
func (s *Server) handleAPINodeUpdateBinary(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "update-binary" {
		apiError(w, http.StatusBadRequest, "Invalid URL format")
		return
	}
	nodeID := parts[0]
	if nodeID == "" {
		apiError(w, http.StatusBadRequest, "Node ID required")
		return
	}

	var req BinaryUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Version == "" {
		req.Version = "latest"
	}

	// Validate PIN is provided for network sync
	if req.Pin == "" {
		apiError(w, http.StatusBadRequest, "YubiKey PIN is required for binary update with network sync")
		return
	}

	// Get operator
	operator := "api"
	if session := auth.GetSessionFromContext(r.Context()); session != nil {
		operator = session.OperatorName
	}

	// Get node
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		apiError(w, http.StatusNotFound, "Node not found")
		return
	}

	// Validate node status
	if node.Status != store.NodeStatusActivated && node.Status != store.NodeStatusConnected {
		apiError(w, http.StatusBadRequest, "Node must be activated to update binary")
		return
	}

	if node.IPAddress == "" {
		apiError(w, http.StatusBadRequest, "Node has no IP address")
		return
	}

	// Check if update already in progress
	if s.updateManager != nil {
		if existing := s.updateManager.GetProgress(nodeID); existing != nil {
			if existing.Status != "completed" && existing.Status != "failed" {
				apiError(w, http.StatusConflict, "Binary update already in progress")
				return
			}
		}
	}

	// Validate YubiKey PIN upfront by performing a test signature
	// This ensures the PIN is correct and YubiKey is ready before starting the long update process
	if s.pivAuth == nil {
		apiError(w, http.StatusInternalServerError, "YubiKey PIV auth not configured")
		return
	}

	// Perform a challenge-response to validate PIN and require touch NOW
	challengeResult, err := s.pivAuth.AuthorityChallenge(req.Pin)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "YubiKey validation failed: "+err.Error())
		return
	}
	if !challengeResult.Success {
		// Provide user-friendly error messages for common YubiKey errors
		errMsg := challengeResult.Error
		switch challengeResult.FailureReason {
		case "PIN_INVALID":
			errMsg = "Invalid YubiKey PIN. Please check and try again."
		case "PIN_LOCKED":
			errMsg = "YubiKey PIN is locked. Use YubiKey Manager to unlock."
		case "PIN_BLOCKED_CACHED":
			errMsg = "YubiKey state is stale. Please run 'sudo pkill pcscd', unplug and reinsert YubiKey, then try again."
		case "TOUCH_TIMEOUT":
			errMsg = "YubiKey touch timeout. Please touch your YubiKey when prompted."
		case "NO_DEVICE":
			errMsg = "No YubiKey detected. Please insert your YubiKey."
		case "NO_KEY":
			errMsg = "No signing key found on YubiKey slot 9A or 9C."
		}
		apiError(w, http.StatusUnauthorized, errMsg)
		return
	}

	// PIN validated successfully - YubiKey is ready for signing
	fmt.Printf("[BinaryUpdate] %s: YubiKey PIN validated, key=%s\n", node.Name, challengeResult.KeyInfo.Algorithm)

	// PRE-SIGN BOOTSTRAP BUNDLE NOW while PIN session is active
	// The PIN session times out after ~15-30 seconds, but binary update takes ~25 seconds
	// By pre-signing now, we avoid error 6982 ("security status not satisfied") later
	preSignedBundle, err := s.CreateBootstrapBundle()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to create bootstrap bundle: "+err.Error())
		return
	}

	if err := s.SignArtifact(preSignedBundle, req.Pin); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to sign bootstrap bundle: "+err.Error())
		return
	}
	fmt.Printf("[BinaryUpdate] %s: Pre-signed bootstrap bundle (epoch=%d)\n", node.Name, preSignedBundle.Epoch)

	// Set initial progress BEFORE starting goroutine to avoid race condition
	// This ensures first poll/WebSocket sees "starting" not "idle"
	initialProgress := &BinaryUpdateProgress{
		NodeID:    nodeID,
		NodeName:  node.Name,
		Status:    "starting",
		Step:      "initializing",
		Message:   "Starting binary update...",
		Progress:  0,
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if s.updateManager != nil {
		s.updateManager.SetProgress(nodeID, initialProgress)
	}

	// Broadcast initial state via WebSocket
	if s.wsHub != nil {
		s.wsHub.BroadcastJSON("binary_update", initialProgress)
	}

	// Start update in background with pre-signed bundle
	go s.performBinaryUpdate(node, req.Version, preSignedBundle, operator)

	apiSuccess(w, map[string]string{
		"message": "Binary update started",
		"node_id": nodeID,
		"version": req.Version,
	})
}

// performBinaryUpdate performs the actual binary update.
// preSignedBundle is the bootstrap bundle signed during PIN validation (to avoid session timeout).
func (s *Server) performBinaryUpdate(node *store.Node, version string, preSignedBundle *core.Artifact, operator string) {
	nodeID := node.ID
	ctx := context.Background()

	progress := &BinaryUpdateProgress{
		NodeID:    nodeID,
		NodeName:  node.Name,
		Status:    "starting",
		StartedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	updateProgress := func(status, step, message string, pct int, err error) {
		progress.Status = status
		progress.Step = step
		progress.Message = message
		progress.Progress = pct
		progress.UpdatedAt = time.Now()
		if err != nil {
			progress.Error = err.Error()
		}

		// Store progress
		if s.updateManager != nil {
			s.updateManager.SetProgress(nodeID, progress)
		}

		// Broadcast via WebSocket
		if s.wsHub != nil {
			s.wsHub.BroadcastJSON("binary_update", progress)
		}

		fmt.Printf("[BinaryUpdate] %s: %s - %s (pct=%d)\n", node.Name, status, message, pct)
	}

	// Determine component (relay or exit)
	component := "relay"
	if node.Role == store.NodeRoleExit {
		component = "exit"
	}

	// Step 1: Fetch binary info from S3
	updateProgress("downloading", "fetch_info", "Fetching binary information...", 5, nil)

	if s.binaryStore == nil {
		updateProgress("failed", "fetch_info", "Binary store not configured", 5, fmt.Errorf("binary store not configured"))
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Binary store not configured", "")
		return
	}

	binaryInfo, err := s.binaryStore.GetBinaryForNode(ctx, version, component, "linux", "amd64")
	if err != nil {
		updateProgress("failed", "fetch_info", "Failed to get binary info", 5, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Failed to get binary info", err.Error())
		return
	}

	// Step 2: Download binary from S3
	updateProgress("downloading", "download_binary", fmt.Sprintf("Downloading %s...", binaryInfo.Name), 15, nil)

	localPath, err := s.binaryStore.DownloadBinary(ctx, version, binaryInfo.Name)
	if err != nil {
		updateProgress("failed", "download_binary", "Failed to download binary", 15, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Download failed", err.Error())
		return
	}

	// Step 3: Read binary data
	updateProgress("uploading", "read_binary", "Reading binary data...", 25, nil)

	binaryData, err := os.ReadFile(localPath)
	if err != nil {
		updateProgress("failed", "read_binary", "Failed to read binary", 25, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Read failed", err.Error())
		return
	}

	// Step 4: Set up SSH
	updateProgress("uploading", "ssh_connect", "Connecting to node...", 30, nil)

	sshKeyPath := s.getSSHKeyPathForNode(*node)
	if sshKeyPath != "" {
		s.sshClient.SetKeyPath(sshKeyPath)
	}

	// Step 5: Execute pre-update steps (stop service, backup)
	updateProgress("updating", "pre_update", "Preparing node for update...", 35, nil)

	preSteps := ssh.GetPreUpdateSteps(ssh.BinaryUpdateConfig{
		Role: component,
	})

	execCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Create progress callback for step-by-step logging
	preUpdateCallback := func(result ssh.StepResult) {
		status := "completed"
		if !result.Success {
			status = "FAILED"
		}
		fmt.Printf("[BinaryUpdate] %s: Step '%s' %s (%.1fs)\n", node.Name, result.Step, status, result.Elapsed.Seconds())
	}

	preResults, err := s.sshClient.ExecuteSteps(execCtx, node.IPAddress, 22, "root", preSteps, preUpdateCallback)
	if err != nil {
		// Log detailed error with all step results
		fmt.Printf("[BinaryUpdate] %s: Pre-update FAILED: %v\n", node.Name, err)
		for _, r := range preResults {
			status := "OK"
			errMsg := ""
			if !r.Success {
				status = "FAILED"
				errMsg = fmt.Sprintf(" - %s", r.Error)
			}
			outputSnippet := ""
			if r.Output != "" {
				outputSnippet = fmt.Sprintf(" (output: %s)", truncateOutput(r.Output, 100))
			}
			fmt.Printf("[BinaryUpdate] %s:   - %s: %s%s%s\n", node.Name, r.Step, status, errMsg, outputSnippet)
		}
		updateProgress("failed", "pre_update", "Failed to prepare node", 35, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Pre-update failed", err.Error())
		return
	}

	// Step 6: Upload binary
	updateProgress("uploading", "upload_binary", "Uploading binary to node...", 50, nil)

	uploadCtx, uploadCancel := context.WithTimeout(ctx, 5*time.Minute)
	defer uploadCancel()

	err = s.sshClient.WriteFile(uploadCtx, node.IPAddress, 22, "root", "/tmp/meshx-new", binaryData, 0755)
	if err != nil {
		updateProgress("failed", "upload_binary", "Failed to upload binary", 50, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Upload failed", err.Error())

		// Try to rollback
		s.attemptRollback(node, component, operator)
		return
	}

	// Step 7: Execute post-update steps (verify, install, start)
	updateProgress("updating", "post_update", "Installing and starting new binary...", 70, nil)

	postSteps := ssh.GetPostUpdateSteps(ssh.BinaryUpdateConfig{
		Role:   component,
		SHA256: binaryInfo.SHA256,
	})

	postCtx, postCancel := context.WithTimeout(ctx, 3*time.Minute)
	defer postCancel()

	// Create progress callback for step-by-step logging
	postUpdateCallback := func(result ssh.StepResult) {
		status := "completed"
		if !result.Success {
			status = "FAILED"
		}
		fmt.Printf("[BinaryUpdate] %s: Step '%s' %s (%.1fs)\n", node.Name, result.Step, status, result.Elapsed.Seconds())
	}

	results, err := s.sshClient.ExecuteSteps(postCtx, node.IPAddress, 22, "root", postSteps, postUpdateCallback)
	if err != nil {
		// Log detailed error with all step results
		fmt.Printf("[BinaryUpdate] %s: Post-update FAILED: %v\n", node.Name, err)
		logStepResults(node.Name, results)
		updateProgress("failed", "post_update", fmt.Sprintf("Post-update failed: %v", err), 70, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Post-update failed", err.Error())

		// Try to rollback
		s.attemptRollback(node, component, operator)
		return
	}

	// Check all steps succeeded (except health_check which we'll run after network sync)
	for _, result := range results {
		if !result.Success && result.Step != "health_check" {
			// Log detailed error with all step results
			fmt.Printf("[BinaryUpdate] %s: Post-update step '%s' FAILED\n", node.Name, result.Step)
			logStepResults(node.Name, results)

			errMsg := fmt.Sprintf("Step '%s' failed: %s", result.Step, result.Error)
			if result.Output != "" {
				errMsg += fmt.Sprintf(" (output: %s)", truncateOutput(result.Output, 200))
			}
			updateProgress("failed", result.Step, errMsg, 70, fmt.Errorf("%s", result.Error))
			s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Step failed: "+result.Step, result.Error)

			// Try to rollback
			s.attemptRollback(node, component, operator)
			return
		}
	}

	// Step 7.5: Ensure artifact directories are writable after service start
	// The service might change permissions when it starts
	updateProgress("syncing", "prepare_artifact_dir", "Preparing artifact directory...", 73, nil)

	prepareArtifactSteps := []ssh.ExecStep{
		{
			Name:    "ensure_artifact_dirs",
			Command: "mkdir -p /var/lib/meshx/artifacts/pending && chmod 777 /var/lib/meshx/artifacts/pending",
			Timeout: 10 * time.Second,
		},
	}

	prepareCtx, prepareCancel := context.WithTimeout(ctx, 30*time.Second)
	_, prepareErr := s.sshClient.ExecuteSteps(prepareCtx, node.IPAddress, 22, "root", prepareArtifactSteps, nil)
	prepareCancel()
	if prepareErr != nil {
		fmt.Printf("[BinaryUpdate] %s: Warning: Failed to prepare artifact directory: %v\n", node.Name, prepareErr)
	}

	// Step 8: Network Sync - Deploy pre-signed bootstrap bundle to help node discover peers
	updateProgress("syncing", "network_sync", "Deploying network configuration...", 75, nil)

	networkSyncSuccess := false
	if err := s.performNetworkSync(ctx, node, preSignedBundle, operator); err != nil {
		// Log warning but continue - node may still connect via existing gossip
		fmt.Printf("[BinaryUpdate] %s: Network sync failed (continuing anyway): %v\n", node.Name, err)
		s.audit.LogFailure(operator, "binary_update_network_sync", "node", nodeID, "Network sync failed", err.Error())
	} else {
		networkSyncSuccess = true
		fmt.Printf("[BinaryUpdate] %s: Network sync completed successfully\n", node.Name)
	}

	// Step 9: Wait for peer discovery
	updateProgress("syncing", "peer_discovery", "Waiting for peer discovery...", 80, nil)

	// Give the node time to process artifact and discover peers
	if networkSyncSuccess {
		time.Sleep(5 * time.Second) // Wait for artifact processing
	}

	// Step 10: Final health check - verify node is healthy with peers
	updateProgress("verifying", "health_check", "Verifying node health...", 85, nil)

	healthCheckErr := s.waitForNodeHealth(ctx, node, 10, 3*time.Second)
	if healthCheckErr != nil {
		fmt.Printf("[BinaryUpdate] %s: Health check FAILED after network sync: %v\n", node.Name, healthCheckErr)
		updateProgress("failed", "health_check", fmt.Sprintf("Health check failed: %v", healthCheckErr), 85, healthCheckErr)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Health check failed", healthCheckErr.Error())

		// Try to rollback
		s.attemptRollback(node, component, operator)
		return
	}

	fmt.Printf("[BinaryUpdate] %s: Health check passed\n", node.Name)

	// Step 11: Update database
	updateProgress("updating", "update_database", "Updating database...", 95, nil)

	if err := s.nodes.UpdateBinaryVersion(nodeID, version); err != nil {
		updateProgress("failed", "update_database", "Failed to update database", 90, err)
		// Don't rollback - the binary is already running fine
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Database update failed (binary running)", err.Error())
		return
	}

	// Success!
	updateProgress("completed", "done", fmt.Sprintf("Successfully updated to %s", version), 100, nil)
	s.audit.LogSuccess(operator, "binary_update", "node", nodeID, fmt.Sprintf("Updated to %s", version))

	// Clear progress after a delay
	go func() {
		time.Sleep(30 * time.Second)
		if s.updateManager != nil {
			s.updateManager.ClearProgress(nodeID)
		}
	}()
}

// performNetworkSync deploys a pre-signed bootstrap bundle to help the node discover peers.
// The artifact must be signed before calling this function (during PIN session).
func (s *Server) performNetworkSync(ctx context.Context, node *store.Node, preSignedBundle *core.Artifact, operator string) error {
	if preSignedBundle == nil {
		return fmt.Errorf("pre-signed bundle is required")
	}

	// Validate artifact is signed
	if len(preSignedBundle.Signature) == 0 {
		return fmt.Errorf("artifact is not signed")
	}

	// Deploy the pre-signed artifact to the node
	deployCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := s.DeployArtifact(deployCtx, node, preSignedBundle); err != nil {
		return fmt.Errorf("failed to deploy artifact: %w", err)
	}

	return nil
}

// waitForNodeHealth polls the node's health endpoint until it reports healthy with peers.
func (s *Server) waitForNodeHealth(ctx context.Context, node *store.Node, maxAttempts int, interval time.Duration) error {
	sshKeyPath := s.getSSHKeyPathForNode(*node)
	if sshKeyPath != "" {
		s.sshClient.SetKeyPath(sshKeyPath)
	}

	var lastErr error
	var lastOutput string

	// Build the health check command
	healthCmd := `curl -s http://127.0.0.1:8080/health 2>/dev/null || curl -s http://127.0.0.1:9091/health 2>/dev/null`

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Check health via SSH
		checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)

		steps := []ssh.ExecStep{{
			Name:    "health_check",
			Command: healthCmd,
			Timeout: 10 * time.Second,
		}}

		results, err := s.sshClient.ExecuteSteps(checkCtx, node.IPAddress, 22, "root", steps, nil)
		cancel()

		if err != nil || len(results) == 0 {
			lastErr = err
			if err == nil {
				lastErr = fmt.Errorf("no results returned")
			}
			fmt.Printf("[BinaryUpdate] %s: Health check attempt %d/%d failed: %v\n", node.Name, attempt, maxAttempts, lastErr)
			time.Sleep(interval)
			continue
		}

		result := results[0]
		output := result.Output

		if !result.Success {
			lastErr = fmt.Errorf("health command failed: %s", result.Error)
			lastOutput = output
			fmt.Printf("[BinaryUpdate] %s: Health check attempt %d/%d failed: %v\n", node.Name, attempt, maxAttempts, lastErr)
			time.Sleep(interval)
			continue
		}

		// Parse response to check health status
		// Expected: {"Status":"healthy","Healthy":true,"PeerCount":1,...}
		// or: {"Status":"recovering","Healthy":false,"PeerCount":0,...}
		if strings.Contains(output, `"Healthy":true`) || strings.Contains(output, `"PeerCount":`) {
			// Check if PeerCount > 0
			if strings.Contains(output, `"PeerCount":0`) {
				lastErr = fmt.Errorf("node has no peers connected")
				lastOutput = output
				fmt.Printf("[BinaryUpdate] %s: Health check attempt %d/%d - no peers yet\n", node.Name, attempt, maxAttempts)
				time.Sleep(interval)
				continue
			}
			// Has peers, check if healthy
			if strings.Contains(output, `"Healthy":true`) {
				return nil // Success!
			}
		}

		// Check for recovering status (acceptable if has peers)
		if strings.Contains(output, `"Status":"recovering"`) && !strings.Contains(output, `"PeerCount":0`) {
			// Recovering but has peers - this is acceptable
			return nil
		}

		lastErr = fmt.Errorf("unhealthy response: %s", truncateOutput(output, 100))
		lastOutput = output
		fmt.Printf("[BinaryUpdate] %s: Health check attempt %d/%d - %s\n", node.Name, attempt, maxAttempts, truncateOutput(output, 50))
		time.Sleep(interval)
	}

	return fmt.Errorf("health check failed after %d attempts: %v (last output: %s)", maxAttempts, lastErr, truncateOutput(lastOutput, 100))
}

// attemptRollback attempts to rollback a failed update.
func (s *Server) attemptRollback(node *store.Node, component string, operator string) {
	fmt.Printf("[BinaryUpdate] Attempting rollback for %s...\n", node.Name)

	rollbackSteps := ssh.GetRollbackSteps(ssh.BinaryUpdateConfig{
		Role: component,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Create progress callback for rollback step logging
	rollbackCallback := func(result ssh.StepResult) {
		status := "completed"
		if !result.Success {
			status = "FAILED"
		}
		fmt.Printf("[BinaryUpdate] %s: Rollback step '%s' %s (%.1fs)\n", node.Name, result.Step, status, result.Elapsed.Seconds())
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, "root", rollbackSteps, rollbackCallback)
	if err != nil {
		fmt.Printf("[BinaryUpdate] Rollback failed for %s: %v\n", node.Name, err)
		logStepResults(node.Name, results)
		s.audit.LogFailure(operator, "binary_update_rollback", "node", node.ID, "Rollback failed", err.Error())
	} else {
		// Check if all steps succeeded
		allSuccess := true
		for _, r := range results {
			if !r.Success {
				allSuccess = false
				fmt.Printf("[BinaryUpdate] %s: Rollback step '%s' failed: %s\n", node.Name, r.Step, r.Error)
				if r.Output != "" {
					fmt.Printf("[BinaryUpdate] %s:   Output: %s\n", node.Name, truncateOutput(r.Output, 200))
				}
			}
		}
		if allSuccess {
			fmt.Printf("[BinaryUpdate] Rollback successful for %s\n", node.Name)
			s.audit.LogSuccess(operator, "binary_update_rollback", "node", node.ID, "Rollback successful")
		} else {
			fmt.Printf("[BinaryUpdate] Rollback partially failed for %s\n", node.Name)
			s.audit.LogFailure(operator, "binary_update_rollback", "node", node.ID, "Rollback partially failed", "Some steps failed")
		}
	}
}

// handleAPINodeUpdateProgress handles GET /api/nodes/{id}/update-progress
func (s *Server) handleAPINodeUpdateProgress(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "update-progress" {
		apiError(w, http.StatusBadRequest, "Invalid URL format")
		return
	}
	nodeID := parts[0]
	if nodeID == "" {
		apiError(w, http.StatusBadRequest, "Node ID required")
		return
	}

	if s.updateManager == nil {
		apiSuccess(w, map[string]interface{}{
			"status":  "idle",
			"node_id": nodeID,
		})
		return
	}

	progress := s.updateManager.GetProgress(nodeID)
	if progress == nil {
		apiSuccess(w, map[string]interface{}{
			"status":  "idle",
			"node_id": nodeID,
		})
		return
	}

	apiSuccess(w, progress)
}

// handleAPIBatchUpdateBinary handles POST /api/nodes/batch-update-binary
// Updates multiple nodes to the same version.
func (s *Server) handleAPIBatchUpdateBinary(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeIDs []string `json:"node_ids"`
		Version string   `json:"version"`
		Pin     string   `json:"pin"` // YubiKey PIN for signing artifacts
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if len(req.NodeIDs) == 0 {
		apiError(w, http.StatusBadRequest, "node_ids is required")
		return
	}

	if req.Version == "" {
		req.Version = "latest"
	}

	// Validate PIN is provided for network sync
	if req.Pin == "" {
		apiError(w, http.StatusBadRequest, "YubiKey PIN is required for binary update with network sync")
		return
	}

	// Validate YubiKey PIN upfront
	if s.pivAuth == nil {
		apiError(w, http.StatusInternalServerError, "YubiKey PIV auth not configured")
		return
	}

	challengeResult, err := s.pivAuth.AuthorityChallenge(req.Pin)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "YubiKey validation failed: "+err.Error())
		return
	}
	if !challengeResult.Success {
		errMsg := challengeResult.Error
		switch challengeResult.FailureReason {
		case "PIN_INVALID":
			errMsg = "Invalid YubiKey PIN. Please check and try again."
		case "PIN_LOCKED":
			errMsg = "YubiKey PIN is locked. Use YubiKey Manager to unlock."
		case "PIN_BLOCKED_CACHED":
			errMsg = "YubiKey state is stale. Please run 'sudo pkill pcscd', unplug and reinsert YubiKey, then try again."
		case "TOUCH_TIMEOUT":
			errMsg = "YubiKey touch timeout. Please touch your YubiKey when prompted."
		case "NO_DEVICE":
			errMsg = "No YubiKey detected. Please insert your YubiKey."
		case "NO_KEY":
			errMsg = "No signing key found on YubiKey slot 9A or 9C."
		}
		apiError(w, http.StatusUnauthorized, errMsg)
		return
	}

	// PRE-SIGN BOOTSTRAP BUNDLE NOW while PIN session is active
	// This single signed bundle will be reused for all nodes in the batch
	preSignedBundle, err := s.CreateBootstrapBundle()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to create bootstrap bundle: "+err.Error())
		return
	}

	if err := s.SignArtifact(preSignedBundle, req.Pin); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to sign bootstrap bundle: "+err.Error())
		return
	}
	fmt.Printf("[BatchUpdate] Pre-signed bootstrap bundle (epoch=%d) for %d nodes\n", preSignedBundle.Epoch, len(req.NodeIDs))

	// Get operator
	operator := "api"
	if session := auth.GetSessionFromContext(r.Context()); session != nil {
		operator = session.OperatorName
	}

	// Start updates for all nodes
	var started []string
	var skipped []string
	var errors []string

	for _, nodeID := range req.NodeIDs {
		node, err := s.nodes.Get(nodeID)
		if err != nil || node == nil {
			errors = append(errors, fmt.Sprintf("%s: node not found", nodeID))
			continue
		}

		if node.Status != store.NodeStatusActivated && node.Status != store.NodeStatusConnected {
			skipped = append(skipped, fmt.Sprintf("%s: not activated", node.Name))
			continue
		}

		if node.IPAddress == "" {
			skipped = append(skipped, fmt.Sprintf("%s: no IP address", node.Name))
			continue
		}

		// Check if update already in progress
		if s.updateManager != nil {
			if existing := s.updateManager.GetProgress(nodeID); existing != nil {
				if existing.Status != "completed" && existing.Status != "failed" {
					skipped = append(skipped, fmt.Sprintf("%s: update in progress", node.Name))
					continue
				}
			}
		}

		// Start update in background with pre-signed bundle
		go s.performBinaryUpdate(node, req.Version, preSignedBundle, operator)
		started = append(started, node.Name)
	}

	apiSuccess(w, map[string]interface{}{
		"message": fmt.Sprintf("Started %d updates", len(started)),
		"started": started,
		"skipped": skipped,
		"errors":  errors,
		"version": req.Version,
	})
}

// logStepResults logs detailed information about all step results.
func logStepResults(nodeName string, results []ssh.StepResult) {
	for _, r := range results {
		status := "OK"
		errMsg := ""
		if !r.Success {
			status = "FAILED"
			if r.Error != "" {
				errMsg = fmt.Sprintf(" - %s", r.Error)
			}
		}
		outputSnippet := ""
		if r.Output != "" {
			outputSnippet = fmt.Sprintf(" (output: %s)", truncateOutput(r.Output, 100))
		}
		fmt.Printf("[BinaryUpdate] %s:   - %s: %s (%.1fs)%s%s\n",
			nodeName, r.Step, status, r.Elapsed.Seconds(), errMsg, outputSnippet)
	}
}

// truncateOutput truncates a string to maxLen characters, adding "..." if truncated.
func truncateOutput(s string, maxLen int) string {
	// Remove newlines for cleaner output
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", "")
	// Collapse multiple spaces
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	s = strings.TrimSpace(s)

	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
