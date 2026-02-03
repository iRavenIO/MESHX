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

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// BinaryUpdateRequest is the API request for binary update.
type BinaryUpdateRequest struct {
	Version string `json:"version"` // e.g., "v1.1.0", "latest", "dev"
}

// BinaryUpdateProgress tracks update progress for WebSocket.
type BinaryUpdateProgress struct {
	NodeID    string    `json:"node_id"`
	NodeName  string    `json:"node_name"`
	Status    string    `json:"status"`   // starting, downloading, uploading, updating, completed, failed, rolling_back
	Step      string    `json:"step"`     // Current step name
	Message   string    `json:"message"`  // Human-readable message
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

	// Start update in background
	go s.performBinaryUpdate(node, req.Version, operator)

	apiSuccess(w, map[string]string{
		"message": "Binary update started",
		"node_id": nodeID,
		"version": req.Version,
	})
}

// performBinaryUpdate performs the actual binary update.
func (s *Server) performBinaryUpdate(node *store.Node, version string, operator string) {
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

	_, err = s.sshClient.ExecuteSteps(execCtx, node.IPAddress, 22, "root", preSteps, nil)
	if err != nil {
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

	results, err := s.sshClient.ExecuteSteps(postCtx, node.IPAddress, 22, "root", postSteps, nil)
	if err != nil {
		updateProgress("failed", "post_update", "Failed to install binary", 70, err)
		s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Post-update failed", err.Error())

		// Try to rollback
		s.attemptRollback(node, component, operator)
		return
	}

	// Check all steps succeeded
	for _, result := range results {
		if !result.Success {
			updateProgress("failed", result.Step, fmt.Sprintf("Step failed: %s", result.Step), 80, fmt.Errorf("%s", result.Error))
			s.audit.LogFailure(operator, "binary_update", "node", nodeID, "Step failed: "+result.Step, result.Error)

			// Try to rollback
			s.attemptRollback(node, component, operator)
			return
		}
	}

	// Step 8: Update database
	updateProgress("updating", "update_database", "Updating database...", 90, nil)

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

// attemptRollback attempts to rollback a failed update.
func (s *Server) attemptRollback(node *store.Node, component string, operator string) {
	fmt.Printf("[BinaryUpdate] Attempting rollback for %s...\n", node.Name)

	rollbackSteps := ssh.GetRollbackSteps(ssh.BinaryUpdateConfig{
		Role: component,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	_, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, "root", rollbackSteps, nil)
	if err != nil {
		fmt.Printf("[BinaryUpdate] Rollback failed for %s: %v\n", node.Name, err)
		s.audit.LogFailure(operator, "binary_update_rollback", "node", node.ID, "Rollback failed", err.Error())
	} else {
		fmt.Printf("[BinaryUpdate] Rollback successful for %s\n", node.Name)
		s.audit.LogSuccess(operator, "binary_update_rollback", "node", node.ID, "Rollback successful")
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

		// Start update in background
		go s.performBinaryUpdate(node, req.Version, operator)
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
