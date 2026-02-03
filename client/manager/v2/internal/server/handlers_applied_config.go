// Package server provides API handlers for applied configurations.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// CreateAppliedConfigRequest represents a request to create an applied config.
type CreateAppliedConfigRequest struct {
	Targets         store.ConfigTargets  `json:"targets"`
	Actions         []store.ConfigAction `json:"actions"`
	DurationSeconds int                  `json:"duration_seconds"`
	Rationale       string               `json:"rationale"`
	PIN             string               `json:"pin"`
	Broadcast       bool                 `json:"broadcast"` // Whether to broadcast immediately
}

// handleAPIAdminAppliedConfigsList lists all applied configurations.
// GET /api/admin/applied-configs
func (s *Server) handleAPIAdminAppliedConfigsList(w http.ResponseWriter, r *http.Request) {
	filter := store.AppliedConfigFilter{}

	// Parse query params
	if status := r.URL.Query().Get("status"); status != "" {
		filter.Status = store.AppliedConfigStatus(status)
	}
	if r.URL.Query().Get("active_only") == "true" {
		filter.ActiveOnly = true
	}

	configs, err := s.appliedConfigs.List(filter)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to list configs: "+err.Error())
		return
	}

	apiSuccess(w, map[string]interface{}{
		"configs": configs,
	})
}

// handleAPIAdminAppliedConfigGet retrieves a specific applied configuration.
// GET /api/admin/applied-configs/{id}
func (s *Server) handleAPIAdminAppliedConfigGet(w http.ResponseWriter, r *http.Request) {
	// Extract config ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/applied-configs/")
	configID := strings.Split(path, "/")[0]

	if configID == "" {
		apiError(w, http.StatusBadRequest, "config_id is required")
		return
	}

	config, err := s.appliedConfigs.Get(configID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to get config: "+err.Error())
		return
	}
	if config == nil {
		apiError(w, http.StatusNotFound, "Config not found")
		return
	}

	// Get applications for this config
	apps, _ := s.appliedConfigs.ListApplications(configID)

	apiSuccess(w, map[string]interface{}{
		"config":       config,
		"applications": apps,
	})
}

// handleAPIAdminAppliedConfigCreate creates a new applied configuration.
// POST /api/admin/applied-configs
func (s *Server) handleAPIAdminAppliedConfigCreate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req CreateAppliedConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validation
	if len(req.Actions) == 0 {
		apiError(w, http.StatusBadRequest, "At least one action is required")
		return
	}
	if req.DurationSeconds <= 0 {
		apiError(w, http.StatusBadRequest, "duration_seconds must be positive")
		return
	}
	if req.Rationale == "" {
		apiError(w, http.StatusBadRequest, "rationale is required")
		return
	}
	if req.PIN == "" {
		apiError(w, http.StatusBadRequest, "PIN is required for signing")
		return
	}

	// Get admin service for signing
	adminSvc := s.getAdminService()
	if adminSvc == nil {
		apiError(w, http.StatusServiceUnavailable, "Admin service not available")
		return
	}

	// Get signing key
	keyStore := adminSvc.KeyStore()
	primaryKey, err := keyStore.GetPrimary()
	if err != nil || primaryKey == nil {
		apiError(w, http.StatusPreconditionFailed, "No primary admin key registered")
		return
	}

	// Create payload for signing
	payload := map[string]interface{}{
		"targets":          req.Targets,
		"actions":          req.Actions,
		"duration_seconds": req.DurationSeconds,
		"rationale":        req.Rationale,
		"timestamp":        time.Now().UTC().Format(time.RFC3339),
	}
	payloadBytes, _ := json.Marshal(payload)

	// Sign with YubiKey
	signResult, err := s.pivAuth.SignData(payloadBytes, req.PIN)
	if err != nil {
		apiError(w, http.StatusUnauthorized, "Failed to sign: "+err.Error())
		return
	}
	if signResult.Error != "" {
		apiError(w, http.StatusUnauthorized, "Signing failed: "+signResult.Error)
		return
	}

	// Count expected nodes based on targets
	expectedNodes := s.countTargetedNodes(req.Targets)

	// Create the config
	config := &store.AppliedConfig{
		Targets:         req.Targets,
		Actions:         req.Actions,
		DurationSeconds: req.DurationSeconds,
		Rationale:       req.Rationale,
		Status:          store.AppliedConfigPending,
		SignerKeyID:     primaryKey.KeyID,
		Signature:       signResult.Signature,
		ExpectedNodes:   expectedNodes,
		AppliedNodes:    0,
	}

	if err := s.appliedConfigs.Create(config); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to create config: "+err.Error())
		return
	}

	response := map[string]interface{}{
		"config_id":      config.ID,
		"status":         config.Status,
		"expected_nodes": config.ExpectedNodes,
		"expires_at":     config.ExpiresAt,
	}

	// Broadcast if requested
	if req.Broadcast {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()

		summary := s.broadcastAppliedConfigToNodes(ctx, config)
		response["broadcast"] = summary

		s.audit.LogSuccess(operator, "CREATE_AND_BROADCAST_APPLIED_CONFIG", "config", config.ID,
			fmt.Sprintf("Created and broadcast config to %d/%d nodes: %s", summary.SuccessCount, summary.TotalNodes, req.Rationale))
	} else {
		s.audit.LogSuccess(operator, "CREATE_APPLIED_CONFIG", "config", config.ID,
			fmt.Sprintf("Created applied config: %s", req.Rationale))
	}

	apiSuccess(w, response)
}

// handleAPIAdminAppliedConfigBroadcast broadcasts an existing config to nodes.
// POST /api/admin/applied-configs/{id}/broadcast
func (s *Server) handleAPIAdminAppliedConfigBroadcast(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract config ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/applied-configs/")
	configID := strings.TrimSuffix(path, "/broadcast")

	if configID == "" {
		apiError(w, http.StatusBadRequest, "config_id is required")
		return
	}

	config, err := s.appliedConfigs.Get(configID)
	if err != nil || config == nil {
		apiError(w, http.StatusNotFound, "Config not found")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	summary := s.broadcastAppliedConfigToNodes(ctx, config)

	s.audit.LogSuccess(operator, "BROADCAST_APPLIED_CONFIG", "config", configID,
		fmt.Sprintf("Broadcast config to %d/%d nodes", summary.SuccessCount, summary.TotalNodes))

	apiSuccess(w, summary)
}

// handleAPIAdminAppliedConfigRevoke revokes an applied configuration.
// POST /api/admin/applied-configs/{id}/revoke
func (s *Server) handleAPIAdminAppliedConfigRevoke(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Extract config ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/applied-configs/")
	configID := strings.TrimSuffix(path, "/revoke")

	if configID == "" {
		apiError(w, http.StatusBadRequest, "config_id is required")
		return
	}

	if err := s.appliedConfigs.Revoke(configID); err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to revoke config: "+err.Error())
		return
	}

	// Broadcast revocation to nodes
	config, _ := s.appliedConfigs.Get(configID)
	if config != nil {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		s.broadcastConfigRevocationToNodes(ctx, config)
	}

	s.audit.LogSuccess(operator, "REVOKE_APPLIED_CONFIG", "config", configID, "Revoked applied config")

	apiSuccess(w, map[string]string{"message": "Config revoked"})
}

// AppliedConfigBroadcastResult represents the result of broadcasting a config to a node.
type AppliedConfigBroadcastResult struct {
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name"`
	IPAddress string `json:"ip_address"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
}

// AppliedConfigBroadcastSummary summarizes the config broadcast operation.
type AppliedConfigBroadcastSummary struct {
	ConfigID      string                         `json:"config_id"`
	TotalNodes    int                            `json:"total_nodes"`
	SuccessCount  int                            `json:"success_count"`
	FailedCount   int                            `json:"failed_count"`
	Results       []AppliedConfigBroadcastResult `json:"results"`
	BroadcastedAt time.Time                      `json:"broadcasted_at"`
}

// countTargetedNodes counts nodes that match the target criteria.
func (s *Server) countTargetedNodes(targets store.ConfigTargets) int {
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return 0
	}

	count := 0
	for _, node := range nodes {
		if s.nodeMatchesTargets(&node, targets) {
			count++
		}
	}
	return count
}

// nodeMatchesTargets checks if a node matches the target criteria.
func (s *Server) nodeMatchesTargets(node *store.Node, targets store.ConfigTargets) bool {
	// If specific node IDs are provided, check them first
	if len(targets.NodeIDs) > 0 {
		for _, id := range targets.NodeIDs {
			if node.ID == id || node.PublicKey == id {
				return true
			}
		}
		return false
	}

	// Check roles
	if len(targets.Roles) > 0 {
		roleMatch := false
		for _, role := range targets.Roles {
			if string(node.Role) == role {
				roleMatch = true
				break
			}
		}
		if !roleMatch {
			return false
		}
	}

	// Check regions
	if len(targets.Regions) > 0 {
		regionMatch := false
		for _, region := range targets.Regions {
			if node.Region == region {
				regionMatch = true
				break
			}
		}
		if !regionMatch {
			return false
		}
	}

	return true
}

// broadcastAppliedConfigToNodes broadcasts a config to all targeted nodes.
func (s *Server) broadcastAppliedConfigToNodes(ctx context.Context, config *store.AppliedConfig) *AppliedConfigBroadcastSummary {
	summary := &AppliedConfigBroadcastSummary{
		ConfigID:      config.ID,
		BroadcastedAt: time.Now(),
	}

	// Get all nodes
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return summary
	}

	// Filter to targeted nodes with IP addresses
	var targetedNodes []store.Node
	for _, node := range nodes {
		if node.IPAddress != "" &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) &&
			s.nodeMatchesTargets(&node, config.Targets) {
			targetedNodes = append(targetedNodes, node)
		}
	}

	summary.TotalNodes = len(targetedNodes)
	if len(targetedNodes) == 0 {
		return summary
	}

	// Update config status to distributing
	s.appliedConfigs.UpdateStatus(config.ID, store.AppliedConfigDistributing)

	// Broadcast concurrently
	var wg sync.WaitGroup
	results := make([]AppliedConfigBroadcastResult, len(targetedNodes))
	resultsMu := sync.Mutex{}

	for i := range targetedNodes {
		wg.Add(1)
		go func(idx int, node *store.Node) {
			defer wg.Done()

			result := s.broadcastAppliedConfigToNode(ctx, node, config)

			resultsMu.Lock()
			results[idx] = *result
			if result.Success {
				summary.SuccessCount++
			} else {
				summary.FailedCount++
			}
			resultsMu.Unlock()

			// Record application status
			now := time.Now()
			app := &store.ConfigApplication{
				ConfigID: config.ID,
				NodeID:   node.ID,
				Status:   "pending",
			}
			if result.Success {
				app.Status = "applied"
				app.AppliedAt = &now
			} else {
				app.Status = "failed"
				app.Error = result.Error
			}
			s.appliedConfigs.CreateApplication(app)
		}(i, &targetedNodes[i])
	}

	wg.Wait()
	summary.Results = results

	// Update config status to active if any succeeded
	if summary.SuccessCount > 0 {
		s.appliedConfigs.UpdateStatus(config.ID, store.AppliedConfigActive)
	}

	return summary
}

// broadcastAppliedConfigToNode broadcasts a config to a single node.
func (s *Server) broadcastAppliedConfigToNode(ctx context.Context, node *store.Node, config *store.AppliedConfig) *AppliedConfigBroadcastResult {
	result := &AppliedConfigBroadcastResult{
		NodeID:    node.ID,
		NodeName:  node.Name,
		IPAddress: node.IPAddress,
	}

	if s.sshClient == nil {
		result.Error = "SSH client not available"
		return result
	}

	// Get SSH user
	sshUser := "root"
	if node.ProviderAccountID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHUser != "" {
			sshUser = account.SSHUser
		}
	}

	// Serialize config to JSON
	configJSON, err := json.Marshal(config)
	if err != nil {
		result.Error = fmt.Sprintf("Failed to serialize config: %v", err)
		return result
	}

	// Escape for shell
	configStr := strings.ReplaceAll(string(configJSON), "'", "'\\''")

	// Create the config file on the node
	fileName := fmt.Sprintf("applied-config-%s.json", config.ID)
	steps := []ssh.ExecStep{
		{
			Name:    "create_dir",
			Command: "sudo mkdir -p /var/lib/meshx/applied-configs",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "write_config",
			Command: fmt.Sprintf("echo '%s' | sudo tee /var/lib/meshx/applied-configs/%s > /dev/null", configStr, fileName),
			Timeout: 15 * time.Second,
		},
		{
			Name:    "signal_reload",
			Command: "sudo systemctl reload meshx 2>/dev/null || true",
			Timeout: 10 * time.Second,
		},
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		result.Error = fmt.Sprintf("SSH execution failed: %v", err)
		return result
	}

	// Check all steps succeeded (signal_reload is optional)
	for i, r := range results {
		if !r.Success && steps[i].Name != "signal_reload" {
			result.Error = fmt.Sprintf("Step %s failed: %s", r.Step, r.Error)
			return result
		}
	}

	result.Success = true
	return result
}

// broadcastConfigRevocationToNodes broadcasts a config revocation to all nodes.
func (s *Server) broadcastConfigRevocationToNodes(ctx context.Context, config *store.AppliedConfig) {
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return
	}

	// Filter to targeted nodes
	var targetedNodes []store.Node
	for _, node := range nodes {
		if node.IPAddress != "" &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) &&
			s.nodeMatchesTargets(&node, config.Targets) {
			targetedNodes = append(targetedNodes, node)
		}
	}

	// Broadcast revocation concurrently
	var wg sync.WaitGroup
	for i := range targetedNodes {
		wg.Add(1)
		go func(node *store.Node) {
			defer wg.Done()
			s.revokeConfigOnNode(ctx, node, config.ID)
		}(&targetedNodes[i])
	}
	wg.Wait()
}

// revokeConfigOnNode revokes a config on a single node.
func (s *Server) revokeConfigOnNode(ctx context.Context, node *store.Node, configID string) {
	if s.sshClient == nil {
		return
	}

	sshUser := "root"
	if node.ProviderAccountID != "" {
		account, _ := s.providers.Get(node.ProviderAccountID)
		if account != nil && account.SSHUser != "" {
			sshUser = account.SSHUser
		}
	}

	fileName := fmt.Sprintf("applied-config-%s.json", configID)
	steps := []ssh.ExecStep{
		{
			Name:    "remove_config",
			Command: fmt.Sprintf("sudo rm -f /var/lib/meshx/applied-configs/%s", fileName),
			Timeout: 10 * time.Second,
		},
		{
			Name:    "signal_reload",
			Command: "sudo systemctl reload meshx 2>/dev/null || true",
			Timeout: 10 * time.Second,
		},
	}

	s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)

	// Update application status
	s.appliedConfigs.UpdateApplication(configID, node.ID, "rolled_back", nil, "")
}
