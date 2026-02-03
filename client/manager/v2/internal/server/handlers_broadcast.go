// Package server provides admin artifact broadcast handlers for MESHX Manager.
// Broadcasts admin artifacts (AddNode, RevokeNode) to seed nodes via SSH.
package server

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/admin"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// BroadcastResult represents the result of broadcasting to a single node.
type BroadcastResult struct {
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name"`
	IPAddress string `json:"ip_address"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
}

// BroadcastSummary summarizes the broadcast operation.
type BroadcastSummary struct {
	ArtifactID    string            `json:"artifact_id"`
	ArtifactType  string            `json:"artifact_type"`
	TotalNodes    int               `json:"total_nodes"`
	SuccessCount  int               `json:"success_count"`
	FailedCount   int               `json:"failed_count"`
	Results       []BroadcastResult `json:"results"`
	BroadcastedAt time.Time         `json:"broadcasted_at"`
}

// broadcastArtifactToNode broadcasts an artifact to a single node via SSH.
func (s *Server) broadcastArtifactToNode(ctx context.Context, node *store.Node, artifact *store.AdminArtifact) *BroadcastResult {
	result := &BroadcastResult{
		NodeID:    node.ID,
		NodeName:  node.Name,
		IPAddress: node.IPAddress,
	}

	if s.sshClient == nil {
		result.Error = "SSH client not available"
		return result
	}

	if node.IPAddress == "" {
		result.Error = "Node has no IP address"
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

	// Serialize artifact to JSON
	artifactJSON, err := json.Marshal(artifact)
	if err != nil {
		result.Error = fmt.Sprintf("Failed to serialize artifact: %v", err)
		return result
	}

	// Escape for shell
	artifactStr := strings.ReplaceAll(string(artifactJSON), "'", "'\\''")

	// Create the artifact file on the node
	// Place in /var/lib/meshx/pending-artifacts/ for the node to process
	fileName := fmt.Sprintf("%s-%d.json", artifact.ArtifactType, artifact.Epoch)
	steps := []ssh.ExecStep{
		{
			Name:    "create_dir",
			Command: "sudo mkdir -p /var/lib/meshx/pending-artifacts",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "write_artifact",
			Command: fmt.Sprintf("echo '%s' | sudo tee /var/lib/meshx/pending-artifacts/%s > /dev/null", artifactStr, fileName),
			Timeout: 15 * time.Second,
		},
		{
			Name:    "set_permissions",
			Command: fmt.Sprintf("sudo chmod 644 /var/lib/meshx/pending-artifacts/%s", fileName),
			Timeout: 5 * time.Second,
		},
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		result.Error = fmt.Sprintf("SSH execution failed: %v", err)
		return result
	}

	// Check all steps succeeded
	for _, r := range results {
		if !r.Success {
			result.Error = fmt.Sprintf("Step %s failed: %s", r.Step, r.Error)
			return result
		}
	}

	result.Success = true
	return result
}

// broadcastArtifactToSeedNodes broadcasts an artifact to all seed nodes.
func (s *Server) broadcastArtifactToSeedNodes(ctx context.Context, artifact *store.AdminArtifact) *BroadcastSummary {
	summary := &BroadcastSummary{
		ArtifactID:    artifact.ID,
		ArtifactType:  string(artifact.ArtifactType),
		BroadcastedAt: time.Now(),
	}

	// Get all seed nodes (relay/exit nodes with auto_seed=true)
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		summary.Results = []BroadcastResult{{
			Error: fmt.Sprintf("Failed to list nodes: %v", err),
		}}
		return summary
	}

	// Filter to seed nodes that are activated/connected
	var seedNodes []store.Node
	for _, node := range nodes {
		if node.AutoSeed && node.IPAddress != "" &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) {
			seedNodes = append(seedNodes, node)
		}
	}

	summary.TotalNodes = len(seedNodes)

	if len(seedNodes) == 0 {
		return summary
	}

	// Broadcast concurrently
	var wg sync.WaitGroup
	results := make([]BroadcastResult, len(seedNodes))
	resultsMu := sync.Mutex{}

	for i := range seedNodes {
		wg.Add(1)
		go func(idx int, node *store.Node) {
			defer wg.Done()

			result := s.broadcastArtifactToNode(ctx, node, artifact)

			resultsMu.Lock()
			results[idx] = *result
			if result.Success {
				summary.SuccessCount++
			} else {
				summary.FailedCount++
			}
			resultsMu.Unlock()
		}(i, &seedNodes[i])
	}

	wg.Wait()
	summary.Results = results

	return summary
}

// handleAPIAdminBroadcastArtifact broadcasts an existing artifact to all seed nodes.
// POST /api/admin/artifacts/{id}/broadcast
func (s *Server) handleAPIAdminBroadcastArtifact(w http.ResponseWriter, r *http.Request) {
	// Extract artifact ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/artifacts/")
	artifactID := strings.TrimSuffix(path, "/broadcast")

	if artifactID == "" {
		apiError(w, http.StatusBadRequest, "artifact_id is required")
		return
	}

	// Get admin service
	adminSvc := s.getAdminService()
	if adminSvc == nil {
		apiError(w, http.StatusServiceUnavailable, "Admin service not available")
		return
	}

	// Get the artifact
	artifact, err := adminSvc.ArtifactStore().Get(artifactID)
	if err != nil || artifact == nil {
		apiError(w, http.StatusNotFound, "Artifact not found")
		return
	}

	// Broadcast to all seed nodes
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	summary := s.broadcastArtifactToSeedNodes(ctx, artifact)

	// Log to audit
	operator := auth.GetOperatorFromContext(r.Context())
	s.audit.LogSuccess(operator, "BROADCAST_ARTIFACT", "artifact", artifactID,
		fmt.Sprintf("Broadcast %s artifact to %d/%d nodes", artifact.ArtifactType, summary.SuccessCount, summary.TotalNodes))

	apiSuccess(w, summary)
}

// handleAPIAdminCreateAndBroadcastAddNode creates an AddNode artifact and broadcasts it.
// POST /api/admin/broadcast/add-node
func (s *Server) handleAPIAdminCreateAndBroadcastAddNode(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID    string `json:"node_id"`
		NodeName  string `json:"node_name,omitempty"`
		PublicKey string `json:"public_key"` // Base64 or hex
		Role      string `json:"role"`
		Region    string `json:"region"`
		Country   string `json:"country,omitempty"`
		IPAddress string `json:"ip_address,omitempty"`
		Port      int    `json:"port,omitempty"`
		Notes     string `json:"notes,omitempty"`
		AutoSeed  bool   `json:"auto_seed,omitempty"`
		PIN       string `json:"pin"`
		Broadcast bool   `json:"broadcast"` // Whether to broadcast after creation
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.NodeID == "" || req.PublicKey == "" || req.Role == "" || req.PIN == "" {
		apiError(w, http.StatusBadRequest, "node_id, public_key, role, and pin are required")
		return
	}

	// Get admin service
	adminSvc := s.getAdminService()
	if adminSvc == nil {
		apiError(w, http.StatusServiceUnavailable, "Admin service not available")
		return
	}

	// Decode public key (try hex first, then base64)
	pubKeyBytes, err := decodePublicKeyString(req.PublicKey)
	if err != nil {
		apiError(w, http.StatusBadRequest, fmt.Sprintf("Invalid public key: %v", err))
		return
	}

	// Create the artifact using admin service
	addNodeReq := &admin.CreateAddNodeRequest{
		NodeID:    req.NodeID,
		NodeName:  req.NodeName,
		PublicKey: pubKeyBytes,
		Role:      req.Role,
		Region:    req.Region,
		Country:   req.Country,
		IPAddress: req.IPAddress,
		Port:      req.Port,
		Notes:     req.Notes,
		AutoSeed:  req.AutoSeed,
		PIN:       req.PIN,
	}

	artifact, err := adminSvc.CreateAddNodeArtifact(addNodeReq)
	if err != nil {
		apiError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to create artifact: %v", err))
		return
	}

	response := map[string]interface{}{
		"artifact_id":   artifact.ID,
		"artifact_type": artifact.ArtifactType,
		"epoch":         artifact.Epoch,
		"node_id":       req.NodeID,
	}

	// Broadcast if requested
	if req.Broadcast {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()

		summary := s.broadcastArtifactToSeedNodes(ctx, artifact)
		response["broadcast"] = summary

		s.audit.LogSuccess(operator, "CREATE_AND_BROADCAST_ADD_NODE", "artifact", artifact.ID,
			fmt.Sprintf("Created and broadcast AddNode for %s to %d/%d nodes", req.NodeID, summary.SuccessCount, summary.TotalNodes))
	} else {
		s.audit.LogSuccess(operator, "CREATE_ADD_NODE", "artifact", artifact.ID,
			fmt.Sprintf("Created AddNode artifact for %s", req.NodeID))
	}

	apiSuccess(w, response)
}

// handleAPIAdminCreateAndBroadcastRevokeNode creates a RevokeNode artifact and broadcasts it.
// POST /api/admin/broadcast/revoke-node
func (s *Server) handleAPIAdminCreateAndBroadcastRevokeNode(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	var req struct {
		NodeID    string `json:"node_id"`
		Reason    string `json:"reason"`
		PIN       string `json:"pin"`
		Broadcast bool   `json:"broadcast"` // Whether to broadcast after creation
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.NodeID == "" || req.Reason == "" || req.PIN == "" {
		apiError(w, http.StatusBadRequest, "node_id, reason, and pin are required")
		return
	}

	// Get admin service
	adminSvc := s.getAdminService()
	if adminSvc == nil {
		apiError(w, http.StatusServiceUnavailable, "Admin service not available")
		return
	}

	// Create the artifact using admin service
	revokeReq := &admin.CreateRevokeNodeRequest{
		NodeID: req.NodeID,
		Reason: req.Reason,
		PIN:    req.PIN,
	}

	artifact, err := adminSvc.CreateRevokeNodeArtifact(revokeReq)
	if err != nil {
		apiError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to create artifact: %v", err))
		return
	}

	response := map[string]interface{}{
		"artifact_id":   artifact.ID,
		"artifact_type": artifact.ArtifactType,
		"epoch":         artifact.Epoch,
		"node_id":       req.NodeID,
	}

	// Broadcast if requested
	if req.Broadcast {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()

		summary := s.broadcastArtifactToSeedNodes(ctx, artifact)
		response["broadcast"] = summary

		s.audit.LogSuccess(operator, "CREATE_AND_BROADCAST_REVOKE_NODE", "artifact", artifact.ID,
			fmt.Sprintf("Created and broadcast RevokeNode for %s to %d/%d nodes", req.NodeID, summary.SuccessCount, summary.TotalNodes))
	} else {
		s.audit.LogSuccess(operator, "CREATE_REVOKE_NODE", "artifact", artifact.ID,
			fmt.Sprintf("Created RevokeNode artifact for %s: %s", req.NodeID, req.Reason))
	}

	apiSuccess(w, response)
}

// decodePublicKeyString decodes a public key from hex or base64 format.
func decodePublicKeyString(s string) ([]byte, error) {
	s = strings.TrimSpace(s)

	// Try hex first (64 chars for ed25519 public key)
	if len(s) == 64 {
		decoded, err := hex.DecodeString(s)
		if err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}

	// Try base64 (44 chars with padding for 32 bytes)
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err == nil && len(decoded) == 32 {
		return decoded, nil
	}

	// Try base64 without padding
	decoded, err = base64.RawStdEncoding.DecodeString(s)
	if err == nil && len(decoded) == 32 {
		return decoded, nil
	}

	return nil, fmt.Errorf("invalid public key format: must be 64 hex chars or base64 encoded 32 bytes")
}
