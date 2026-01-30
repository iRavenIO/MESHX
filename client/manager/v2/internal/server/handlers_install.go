package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// InstallPreflightRequest is the request for install preflight.
type InstallPreflightRequest struct {
	NodeID     string `json:"node_id"`
	SSHKeyPath string `json:"ssh_key_path"`
}

// InstallPreflightResponse is the response for install preflight.
type InstallPreflightResponse struct {
	Success          bool               `json:"success"`
	Error            string             `json:"error,omitempty"`
	Node             *InstallNodeInfo   `json:"node,omitempty"`
	Connection       *ssh.ConnectResult `json:"connection,omitempty"`
	HostKey          *ssh.HostKeyResult `json:"host_key,omitempty"`
	Eligible         bool               `json:"eligible"`
	IneligibleReason string             `json:"ineligible_reason,omitempty"`
	SSHKeyPath       string             `json:"ssh_key_path,omitempty"`
	SSHUser          string             `json:"ssh_user,omitempty"`
	SSHKeySource     string             `json:"ssh_key_source,omitempty"` // "provider", "settings", or "request"
}

// InstallNodeInfo contains node information for install.
type InstallNodeInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Provider   string `json:"provider"`
	ProviderID string `json:"provider_id"`
	Region     string `json:"region"`
	Country    string `json:"country"`
	IPAddress  string `json:"ip_address"`
	Status     string `json:"status"`
}

// handleAPIInstallPreflight performs preflight checks for installation.
func (s *Server) handleAPIInstallPreflight(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req InstallPreflightRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	resp := &InstallPreflightResponse{}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		resp.Error = "Node not found"
		jsonResponse(w, http.StatusNotFound, resp)
		return
	}

	resp.Node = &InstallNodeInfo{
		ID:         node.ID,
		Name:       node.Name,
		Role:       string(node.Role),
		Provider:   node.Provider,
		ProviderID: node.ProviderID,
		Region:     node.Region,
		Country:    node.Country,
		IPAddress:  node.IPAddress,
		Status:     string(node.Status),
	}

	// Check eligibility
	eligible, reason := s.checkInstallEligibility(node)
	resp.Eligible = eligible
	resp.IneligibleReason = reason

	if !eligible {
		resp.Error = reason
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	// Check SSH client
	if s.sshClient == nil {
		resp.Error = "SSH client not initialized"
		jsonResponse(w, http.StatusInternalServerError, resp)
		return
	}

	// Get SSH key path - priority: provider account > global settings > request
	// Provider account takes priority because it's specifically configured for this provider
	sshKeyPath := ""
	sshUser := "root"
	sshKeySource := ""

	// First, try to get SSH settings from provider account (highest priority)
	if node.Provider != "" {
		providerAccounts, _ := s.providers.ListByProvider(store.ProviderType(node.Provider))
		for _, pa := range providerAccounts {
			if pa.SSHKeyPath != "" {
				sshKeyPath = pa.SSHKeyPath
				sshKeySource = "provider"
				if pa.SSHUser != "" {
					sshUser = pa.SSHUser
				}
				break
			}
		}
	}

	// Fall back to global SSH settings
	if sshKeyPath == "" {
		sshSettings, _ := s.settings.GetSSHSettings()
		if sshSettings != nil && sshSettings.KeyPath != "" {
			sshKeyPath = sshSettings.KeyPath
			sshKeySource = "settings"
			if sshSettings.DefaultUser != "" {
				sshUser = sshSettings.DefaultUser
			}
		}
	}

	// Finally, use the request's SSH key path if nothing else is configured
	if sshKeyPath == "" && req.SSHKeyPath != "" {
		sshKeyPath = req.SSHKeyPath
		sshKeySource = "request"
	}

	// Add SSH info to response
	resp.SSHKeyPath = sshKeyPath
	resp.SSHUser = sshUser
	resp.SSHKeySource = sshKeySource

	// Validate SSH key
	if err := ssh.ValidateKeyPath(sshKeyPath); err != nil {
		resp.Error = fmt.Sprintf("SSH key validation failed: %v", err)
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	// Update SSH client with key path
	s.sshClient.SetKeyPath(sshKeyPath)

	// Check host key
	hostKeyResult, err := s.sshClient.CheckHostKey(node.IPAddress, 22)
	if err != nil {
		resp.Error = fmt.Sprintf("Host key check failed: %v", err)
		resp.HostKey = hostKeyResult
		jsonResponse(w, http.StatusOK, resp)
		return
	}
	resp.HostKey = hostKeyResult

	// If host key is unknown, return for confirmation
	if !hostKeyResult.Known {
		resp.Error = "Host key unknown - requires confirmation"
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	// If host key mismatch, fail
	if hostKeyResult.Mismatch {
		resp.Error = "Host key mismatch - possible MITM attack. Manual intervention required."
		s.audit.LogFailure(operator, "INSTALL_PREFLIGHT", "node", node.ID,
			"Host key mismatch detected", node.IPAddress)
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	// Perform full preflight
	connResult, err := s.sshClient.Preflight(r.Context(), node.IPAddress, 22, "root")
	if err != nil {
		resp.Error = fmt.Sprintf("Preflight failed: %v", err)
		resp.Connection = connResult
		jsonResponse(w, http.StatusOK, resp)
		return
	}
	resp.Connection = connResult

	if !connResult.Success {
		resp.Error = connResult.Error
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	resp.Success = true
	s.audit.LogSuccess(operator, "INSTALL_PREFLIGHT", "node", node.ID,
		fmt.Sprintf("Preflight passed for %s (%s)", node.Name, node.IPAddress))

	jsonResponse(w, http.StatusOK, resp)
}

// checkInstallEligibility checks if a node is eligible for installation.
func (s *Server) checkInstallEligibility(node *store.Node) (bool, string) {
	// Must have provider-managed VM
	if node.Provider == "" || node.ProviderID == "" {
		return false, "Node is not provider-managed (no provider_id)"
	}

	// Must have IP address
	if node.IPAddress == "" {
		return false, "Node has no IP address"
	}

	// Must be relay or exit role
	if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
		return false, fmt.Sprintf("Node role '%s' is not eligible for remote install (must be relay or exit)", node.Role)
	}

	// Must be at least PROVISIONED status
	if node.Status != store.NodeStatusProvisioned && node.Status != store.NodeStatusNotEnrolled {
		return false, fmt.Sprintf("Node status '%s' is not eligible (must be provisioned or not_enrolled)", node.Status)
	}

	return true, ""
}

// InstallConfirmHostRequest is the request to confirm a host key.
type InstallConfirmHostRequest struct {
	NodeID      string `json:"node_id"`
	Fingerprint string `json:"fingerprint"`
	KeyType     string `json:"key_type"`
}

// handleAPIInstallConfirmHost confirms a host key for TOFU.
func (s *Server) handleAPIInstallConfirmHost(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req InstallConfirmHostRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		s.jsonError(w, "Node not found", http.StatusNotFound)
		return
	}

	if node.IPAddress == "" {
		s.jsonError(w, "Node has no IP address", http.StatusBadRequest)
		return
	}

	if s.sshClient == nil {
		s.jsonError(w, "SSH client not initialized", http.StatusInternalServerError)
		return
	}

	// Confirm host key
	if err := s.sshClient.ConfirmHostKey(node.IPAddress, req.Fingerprint, req.KeyType); err != nil {
		s.jsonError(w, "Failed to confirm host key: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.audit.LogSuccess(operator, "INSTALL_HOST_KEY_CONFIRMED", "node", node.ID,
		fmt.Sprintf("Confirmed host key for %s: %s", node.IPAddress, req.Fingerprint))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Host key confirmed and added to known_hosts",
	})
}

// InstallRunRequest is the request to run installation.
type InstallRunRequest struct {
	NodeID     string `json:"node_id"`
	Operator   string `json:"operator"`
	AckPhrase  string `json:"ack_phrase"`
	SSHKeyPath string `json:"ssh_key_path"`
	GitRef     string `json:"git_ref"`
	UseHTTPS   bool   `json:"use_https"`
}

// InstallRunResponse is the response for install run.
type InstallRunResponse struct {
	Success   bool              `json:"success"`
	Error     string            `json:"error,omitempty"`
	Steps     []ssh.StepResult  `json:"steps,omitempty"`
	GitCommit string            `json:"git_commit,omitempty"`
	NodeStatus string           `json:"node_status,omitempty"`
}

// RequiredAckPhrase is the required acknowledgment phrase for installation.
const RequiredAckPhrase = "I acknowledge this will run remote commands on a VM"

// handleAPIInstallRun runs the installation.
func (s *Server) handleAPIInstallRun(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req InstallRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	resp := &InstallRunResponse{}

	// Validate required fields
	if req.Operator == "" {
		resp.Error = "Operator name is required"
		jsonResponse(w, http.StatusBadRequest, resp)
		return
	}

	if req.AckPhrase != RequiredAckPhrase {
		resp.Error = "Invalid acknowledgment phrase"
		jsonResponse(w, http.StatusBadRequest, resp)
		return
	}

	// Get node
	node, err := s.nodes.Get(req.NodeID)
	if err != nil || node == nil {
		resp.Error = "Node not found"
		jsonResponse(w, http.StatusNotFound, resp)
		return
	}

	// Check eligibility
	eligible, reason := s.checkInstallEligibility(node)
	if !eligible {
		resp.Error = reason
		jsonResponse(w, http.StatusBadRequest, resp)
		return
	}

	if s.sshClient == nil {
		resp.Error = "SSH client not initialized"
		jsonResponse(w, http.StatusInternalServerError, resp)
		return
	}

	// Get SSH key path - priority: provider account > global settings > request
	sshKeyPath := ""
	sshUser := "root"

	// First, try to get SSH settings from provider account (highest priority)
	if node.Provider != "" {
		providerAccounts, _ := s.providers.ListByProvider(store.ProviderType(node.Provider))
		for _, pa := range providerAccounts {
			if pa.SSHKeyPath != "" {
				sshKeyPath = pa.SSHKeyPath
				if pa.SSHUser != "" {
					sshUser = pa.SSHUser
				}
				break
			}
		}
	}

	// Fall back to global SSH settings
	if sshKeyPath == "" {
		sshSettings, _ := s.settings.GetSSHSettings()
		if sshSettings != nil && sshSettings.KeyPath != "" {
			sshKeyPath = sshSettings.KeyPath
			if sshSettings.DefaultUser != "" {
				sshUser = sshSettings.DefaultUser
			}
		}
	}

	// Finally, use the request's SSH key path if nothing else is configured
	if sshKeyPath == "" && req.SSHKeyPath != "" {
		sshKeyPath = req.SSHKeyPath
	}

	s.sshClient.SetKeyPath(sshKeyPath)
	_ = sshUser // Will be used when connecting

	// Get git ref and token from settings
	gitRef := req.GitRef
	gitToken := ""
	sshSettings, _ := s.settings.GetSSHSettings()
	if sshSettings != nil {
		if gitRef == "" && sshSettings.GitRef != "" {
			gitRef = sshSettings.GitRef
		}
		gitToken = sshSettings.GitToken
	}
	if gitRef == "" {
		gitRef = "main"
	}

	// Log install request
	s.audit.LogSuccess(operator, "INSTALL_REQUESTED", "node", node.ID,
		fmt.Sprintf("Install requested by %s for %s (%s). Git ref: %s",
			req.Operator, node.Name, node.IPAddress, gitRef))

	// Create installer
	installer := ssh.NewInstaller(s.sshClient)

	// Create install config
	installCfg := ssh.InstallConfig{
		NodeName:  node.Name,
		NodeRole:  string(node.Role),
		GitRef:    gitRef,
		GitToken:  gitToken,
		UseHTTPS:  req.UseHTTPS,
		SkipTests: true,
		Operator:  req.Operator,
	}

	// Run installation with context timeout (15 minutes)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()

	result, err := installer.Install(ctx, node.IPAddress, 22, "root", installCfg, func(step ssh.StepResult) {
		// Log each step
		outcome := "INSTALL_STEP_SUCCESS"
		if !step.Success {
			outcome = "INSTALL_STEP_FAILED"
		}
		s.audit.LogSuccess(operator, outcome, "node", node.ID,
			fmt.Sprintf("Step %s: %s (%.2fs)", step.Step, step.Error, step.Elapsed.Seconds()))
	})

	resp.Steps = result.Steps
	resp.GitCommit = result.GitCommit

	if err != nil {
		resp.Error = err.Error()
		s.audit.LogFailure(operator, "INSTALL_FAILED", "node", node.ID,
			fmt.Sprintf("Installation failed for %s", node.Name), err.Error())
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	// Update node status to INSTALLED
	if err := s.nodes.TransitionStatus(node.ID, store.NodeStatusInstalled); err != nil {
		resp.Error = "Installation completed but failed to update node status: " + err.Error()
		s.audit.LogFailure(operator, "INSTALL_STATUS_UPDATE_FAILED", "node", node.ID,
			"Failed to update node status to installed", err.Error())
		jsonResponse(w, http.StatusOK, resp)
		return
	}

	resp.Success = true
	resp.NodeStatus = string(store.NodeStatusInstalled)

	s.audit.LogSuccess(operator, "INSTALL_SUCCESS", "node", node.ID,
		fmt.Sprintf("Installation completed for %s. Git commit: %s. Status: installed",
			node.Name, result.GitCommit))

	jsonResponse(w, http.StatusOK, resp)
}

// handleAPISSHSettingsGet returns the current SSH settings.
func (s *Server) handleAPISSHSettingsGet(w http.ResponseWriter, r *http.Request) {
	settings, err := s.settings.GetSSHSettings()
	if err != nil {
		s.jsonError(w, "Failed to get SSH settings: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Validate current key
	keyValid := false
	keyError := ""
	if settings.KeyPath != "" {
		if err := ssh.ValidateKeyPath(settings.KeyPath); err != nil {
			keyError = err.Error()
		} else {
			keyValid = true
		}
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"settings":  settings,
		"key_valid": keyValid,
		"key_error": keyError,
	})
}

// handleAPISSHSettingsUpdate updates the SSH settings.
func (s *Server) handleAPISSHSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req store.SSHSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Validate key path if provided
	if req.KeyPath != "" {
		if err := ssh.ValidateKeyPath(req.KeyPath); err != nil {
			s.jsonError(w, "Invalid SSH key: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	if err := s.settings.SetSSHSettings(&req); err != nil {
		s.jsonError(w, "Failed to save SSH settings: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Update SSH client
	if s.sshClient != nil && req.KeyPath != "" {
		s.sshClient.SetKeyPath(req.KeyPath)
	}

	s.audit.LogSuccess(operator, "SSH_SETTINGS_UPDATED", "settings", "ssh",
		fmt.Sprintf("SSH settings updated: key_path=%s", req.KeyPath))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "SSH settings updated",
	})
}

// handleAPISSHValidateKey validates an SSH key path.
func (s *Server) handleAPISSHValidateKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		KeyPath string `json:"key_path"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	err := ssh.ValidateKeyPath(req.KeyPath)

	resp := map[string]interface{}{
		"valid": err == nil,
	}

	if err != nil {
		resp["error"] = err.Error()
	}

	jsonResponse(w, http.StatusOK, resp)
}
