package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// SyncRequest represents a request to sync the network.
type SyncRequest struct {
	Type       string `json:"type"`        // "full_sync", "add_node", "remove_node"
	TargetNode string `json:"target_node"` // Optional: specific node to sync, empty for all
	NodeID     string `json:"node_id"`     // For add_node/remove_node: the node being added/removed
	Operator   string `json:"operator"`    // Who initiated the sync
	Pin        string `json:"pin"`         // YubiKey PIN for artifact signing
	Reason     string `json:"reason"`      // For remove_node: reason for revocation
}

// SyncResponse represents the response from a sync operation.
type SyncResponse struct {
	OperationID     string   `json:"operation_id"`
	Status          string   `json:"status"`
	TotalNodes      int      `json:"total_nodes"`
	SuccessfulNodes int      `json:"successful_nodes"`
	FailedNodes     int      `json:"failed_nodes"`
	Message         string   `json:"message,omitempty"`
	Errors          []string `json:"errors,omitempty"`
}

// GossipStatusResponse represents the gossip status for the dashboard.
type GossipStatusResponse struct {
	TotalNodes    int                `json:"total_nodes"`
	SyncedNodes   int                `json:"synced_nodes"`
	BehindNodes   int                `json:"behind_nodes"`
	UnreachNodes  int                `json:"unreachable_nodes"`
	UnknownNodes  int                `json:"unknown_nodes"`
	LastSync      *time.Time         `json:"last_sync,omitempty"`
	CurrentEpoch  int                `json:"current_epoch"`
	NodeStatuses  []NodeGossipStatus `json:"node_statuses"`
}

// NodeGossipStatus represents gossip status for a single node.
type NodeGossipStatus struct {
	NodeID       string     `json:"node_id"`
	NodeName     string     `json:"node_name"`
	Role         string     `json:"role"`
	Status       string     `json:"status"` // synced, behind, unreachable, unknown
	Epoch        int        `json:"epoch"`
	LastSync     *time.Time `json:"last_sync,omitempty"`
}

// handleAPINetworkSync handles POST /api/network/sync
// Triggers a network synchronization operation using admin-signed artifacts.
func (s *Server) handleAPINetworkSync(w http.ResponseWriter, r *http.Request) {
	var req SyncRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Default to full_sync if type not specified
	if req.Type == "" {
		req.Type = "full_sync"
	}

	// PIN is required for artifact signing
	if req.Pin == "" {
		http.Error(w, "YubiKey PIN is required for network sync", http.StatusBadRequest)
		return
	}

	// Get operator from session
	operator := req.Operator
	if operator == "" {
		if session := auth.GetSessionFromContext(r.Context()); session != nil {
			operator = session.OperatorName
		} else {
			operator = "api"
		}
	}

	// Create sync operation record
	syncOp := &store.SyncOperation{
		Type:        store.SyncOperationType(req.Type),
		Status:      store.SyncStatusInProgress,
		InitiatedBy: operator,
		InitiatedAt: time.Now(),
	}

	// Handle sync based on type
	var successfulNodes []string
	var failedNodes []store.FailedNode
	var errors []string
	var totalNodes int

	ctx := r.Context()

	switch req.Type {
	case "full_sync":
		// Deploy BootstrapBundle to all nodes
		successful, failed, err := s.DeployBootstrapBundleToAllNodes(ctx, req.Pin)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to deploy bootstrap bundle: %v", err), http.StatusInternalServerError)
			return
		}
		successfulNodes = successful
		failedNodes = failed
		totalNodes = len(successful) + len(failed)

	case "add_node":
		// Broadcast AddNode artifact to all existing nodes except the new one
		if req.NodeID == "" {
			http.Error(w, "node_id is required for add_node sync", http.StatusBadRequest)
			return
		}
		successful, failed, err := s.deployAddNodeToAllNodes(ctx, req.NodeID, req.Pin)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to deploy add_node artifact: %v", err), http.StatusInternalServerError)
			return
		}
		successfulNodes = successful
		failedNodes = failed
		totalNodes = len(successful) + len(failed)

	case "remove_node":
		// Broadcast RevokeNode artifact to all existing nodes
		if req.NodeID == "" {
			http.Error(w, "node_id is required for remove_node sync", http.StatusBadRequest)
			return
		}
		reason := req.Reason
		if reason == "" {
			reason = "Removed by operator"
		}
		successful, failed, err := s.deployRevokeNodeToAllNodes(ctx, req.NodeID, reason, req.Pin)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to deploy revoke_node artifact: %v", err), http.StatusInternalServerError)
			return
		}
		successfulNodes = successful
		failedNodes = failed
		totalNodes = len(successful) + len(failed)

	default:
		http.Error(w, "Invalid sync type. Use: full_sync, add_node, or remove_node", http.StatusBadRequest)
		return
	}

	// Record target nodes
	for _, nodeID := range successfulNodes {
		syncOp.TargetNodes = append(syncOp.TargetNodes, nodeID)
	}
	for _, fn := range failedNodes {
		syncOp.TargetNodes = append(syncOp.TargetNodes, fn.NodeID)
		errors = append(errors, fmt.Sprintf("%s: %s", fn.NodeID, fn.Reason))
	}

	// Create sync operation in database
	syncStore := store.NewSyncStore(s.db)
	if err := syncStore.Create(syncOp); err != nil {
		fmt.Printf("[NetworkSync] Warning: failed to create sync operation record: %v\n", err)
	}

	// Update sync operation with results
	syncStore.MarkCompleted(syncOp.ID, successfulNodes, failedNodes)

	// Determine overall status
	status := "completed"
	if len(failedNodes) > 0 && len(successfulNodes) > 0 {
		status = "partial"
	} else if len(failedNodes) > 0 && len(successfulNodes) == 0 {
		status = "failed"
	}

	// Log audit
	s.audit.LogSuccess(operator, "NETWORK_SYNC", "network", syncOp.ID,
		fmt.Sprintf("%s sync: %d successful, %d failed", req.Type, len(successfulNodes), len(failedNodes)))

	response := SyncResponse{
		OperationID:     syncOp.ID,
		Status:          status,
		TotalNodes:      totalNodes,
		SuccessfulNodes: len(successfulNodes),
		FailedNodes:     len(failedNodes),
		Errors:          errors,
	}

	if status == "completed" {
		response.Message = "Network sync completed successfully"
	} else if status == "partial" {
		response.Message = fmt.Sprintf("Network sync partially completed: %d/%d nodes synced", len(successfulNodes), totalNodes)
	} else {
		response.Message = "Network sync failed"
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// deployAddNodeToAllNodes creates and deploys an AddNode artifact to all existing nodes.
func (s *Server) deployAddNodeToAllNodes(ctx context.Context, newNodeID string, pin string) (successful []string, failed []store.FailedNode, err error) {
	// Get the new node to create artifact for
	newNode, err := s.nodes.Get(newNodeID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get node: %w", err)
	}
	if newNode == nil {
		return nil, nil, fmt.Errorf("node not found: %s", newNodeID)
	}

	// Create the AddNode artifact
	artifact, err := s.CreateAddNodeArtifact(newNode)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create AddNode artifact: %w", err)
	}

	// Sign with YubiKey
	if err := s.SignArtifact(artifact, pin); err != nil {
		return nil, nil, fmt.Errorf("failed to sign artifact: %w", err)
	}

	// Get all target nodes (all activated relay/exit nodes except the new one)
	allNodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list nodes: %w", err)
	}

	var targetNodes []store.Node
	for _, node := range allNodes {
		if node.ID != newNodeID &&
			(node.Role == store.NodeRoleRelay || node.Role == store.NodeRoleExit) &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) &&
			node.IPAddress != "" {
			targetNodes = append(targetNodes, node)
		}
	}

	if len(targetNodes) == 0 {
		// No nodes to deploy to - this is OK for the first node
		return nil, nil, nil
	}

	// Deploy to each node in parallel
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, node := range targetNodes {
		wg.Add(1)
		go func(n store.Node) {
			defer wg.Done()

			deployCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()

			if err := s.DeployArtifact(deployCtx, &n, artifact); err != nil {
				mu.Lock()
				failed = append(failed, store.FailedNode{
					NodeID: n.ID,
					Reason: err.Error(),
				})
				s.nodes.UpdateGossipStatus(n.ID, "unreachable", n.GossipEpoch)
				mu.Unlock()
			} else {
				mu.Lock()
				successful = append(successful, n.ID)
				s.nodes.UpdateGossipStatus(n.ID, "synced", int(artifact.Epoch))
				mu.Unlock()
			}
		}(node)
	}

	wg.Wait()
	return successful, failed, nil
}

// deployRevokeNodeToAllNodes creates and deploys a RevokeNode artifact to all nodes.
func (s *Server) deployRevokeNodeToAllNodes(ctx context.Context, nodeID string, reason string, pin string) (successful []string, failed []store.FailedNode, err error) {
	// Create the RevokeNode artifact
	artifact, err := s.CreateRevokeNodeArtifact(nodeID, reason)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create RevokeNode artifact: %w", err)
	}

	// Sign with YubiKey
	if err := s.SignArtifact(artifact, pin); err != nil {
		return nil, nil, fmt.Errorf("failed to sign artifact: %w", err)
	}

	// Get all target nodes (all activated relay/exit nodes except the revoked one)
	allNodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list nodes: %w", err)
	}

	var targetNodes []store.Node
	for _, node := range allNodes {
		if node.ID != nodeID &&
			(node.Role == store.NodeRoleRelay || node.Role == store.NodeRoleExit) &&
			(node.Status == store.NodeStatusActivated || node.Status == store.NodeStatusConnected) &&
			node.IPAddress != "" {
			targetNodes = append(targetNodes, node)
		}
	}

	if len(targetNodes) == 0 {
		return nil, nil, nil
	}

	// Deploy to each node in parallel
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, node := range targetNodes {
		wg.Add(1)
		go func(n store.Node) {
			defer wg.Done()

			deployCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()

			if err := s.DeployArtifact(deployCtx, &n, artifact); err != nil {
				mu.Lock()
				failed = append(failed, store.FailedNode{
					NodeID: n.ID,
					Reason: err.Error(),
				})
				s.nodes.UpdateGossipStatus(n.ID, "unreachable", n.GossipEpoch)
				mu.Unlock()
			} else {
				mu.Lock()
				successful = append(successful, n.ID)
				s.nodes.UpdateGossipStatus(n.ID, "synced", int(artifact.Epoch))
				mu.Unlock()
			}
		}(node)
	}

	wg.Wait()
	return successful, failed, nil
}

// getSSHKeyPathForNode returns the SSH key path for a node.
func (s *Server) getSSHKeyPathForNode(node store.Node) string {
	// Try provider account SSH key first
	if node.ProviderAccountID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHKeyPath != "" {
			return account.SSHKeyPath
		}
	}

	// Fall back to global SSH settings
	sshSettings, _ := s.settings.GetSSHSettings()
	if sshSettings != nil && sshSettings.KeyPath != "" {
		return sshSettings.KeyPath
	}

	return ""
}

// handleAPIGossipStatus handles GET /api/network/gossip-status
// Returns the current gossip status of all nodes.
func (s *Server) handleAPIGossipStatus(w http.ResponseWriter, r *http.Request) {
	// Get all relay and exit nodes
	allNodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to list nodes: %v", err), http.StatusInternalServerError)
		return
	}

	response := GossipStatusResponse{
		NodeStatuses: []NodeGossipStatus{},
	}

	var lastSync *time.Time
	maxEpoch := 0

	for _, node := range allNodes {
		// Only include relay and exit nodes
		if node.Role != store.NodeRoleRelay && node.Role != store.NodeRoleExit {
			continue
		}

		// Only count activated/connected nodes
		if node.Status != store.NodeStatusActivated && node.Status != store.NodeStatusConnected {
			continue
		}

		response.TotalNodes++

		status := node.GossipStatus
		if status == "" {
			status = "unknown"
		}

		switch status {
		case "synced":
			response.SyncedNodes++
		case "behind":
			response.BehindNodes++
		case "unreachable":
			response.UnreachNodes++
		default:
			response.UnknownNodes++
		}

		if node.GossipEpoch > maxEpoch {
			maxEpoch = node.GossipEpoch
		}

		if node.GossipLastSync != nil {
			if lastSync == nil || node.GossipLastSync.After(*lastSync) {
				lastSync = node.GossipLastSync
			}
		}

		response.NodeStatuses = append(response.NodeStatuses, NodeGossipStatus{
			NodeID:   node.ID,
			NodeName: node.Name,
			Role:     string(node.Role),
			Status:   status,
			Epoch:    node.GossipEpoch,
			LastSync: node.GossipLastSync,
		})
	}

	response.CurrentEpoch = maxEpoch
	response.LastSync = lastSync

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// handleAPINetworkSyncHistory handles GET /api/network/sync-history
// Returns recent sync operations.
func (s *Server) handleAPINetworkSyncHistory(w http.ResponseWriter, r *http.Request) {
	syncStore := store.NewSyncStore(s.db)

	ops, err := syncStore.List(store.SyncFilter{Limit: 20})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to list sync operations: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ops)
}

// handleAPIBroadcastAddNode handles POST /api/network/broadcast-add-node
// Broadcasts an AddNode artifact to all existing nodes when a new node is activated.
func (s *Server) handleAPIBroadcastAddNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID   string `json:"node_id"`
		Operator string `json:"operator"`
		Pin      string `json:"pin"` // YubiKey PIN for artifact signing
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.NodeID == "" {
		http.Error(w, "node_id is required", http.StatusBadRequest)
		return
	}

	if req.Pin == "" {
		http.Error(w, "YubiKey PIN is required for broadcasting", http.StatusBadRequest)
		return
	}

	// Get the new node details
	newNode, err := s.nodes.Get(req.NodeID)
	if err != nil || newNode == nil {
		http.Error(w, "Node not found", http.StatusNotFound)
		return
	}

	// Verify node is activated
	if newNode.Status != store.NodeStatusActivated && newNode.Status != store.NodeStatusConnected {
		http.Error(w, "Node must be activated before broadcasting", http.StatusBadRequest)
		return
	}

	// Get operator
	operator := req.Operator
	if operator == "" {
		if session := auth.GetSessionFromContext(r.Context()); session != nil {
			operator = session.OperatorName
		} else {
			operator = "api"
		}
	}

	// Deploy AddNode artifact to all nodes
	ctx := r.Context()
	successfulNodes, failedNodes, err := s.deployAddNodeToAllNodes(ctx, req.NodeID, req.Pin)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to deploy AddNode artifact: %v", err), http.StatusInternalServerError)
		return
	}

	totalNodes := len(successfulNodes) + len(failedNodes)

	// Create sync operation record
	syncStore := store.NewSyncStore(s.db)
	syncOp := &store.SyncOperation{
		Type:        store.SyncTypeAddNodeBroadcast,
		Status:      store.SyncStatusInProgress,
		InitiatedBy: operator,
		InitiatedAt: time.Now(),
	}

	for _, nodeID := range successfulNodes {
		syncOp.TargetNodes = append(syncOp.TargetNodes, nodeID)
	}
	for _, fn := range failedNodes {
		syncOp.TargetNodes = append(syncOp.TargetNodes, fn.NodeID)
	}

	if err := syncStore.Create(syncOp); err != nil {
		fmt.Printf("[BroadcastAddNode] Warning: failed to create sync operation record: %v\n", err)
	}

	// Update sync operation
	syncStore.MarkCompleted(syncOp.ID, successfulNodes, failedNodes)

	// Log audit
	s.audit.LogSuccess(operator, "ADD_NODE_BROADCAST", "node", newNode.ID,
		fmt.Sprintf("Broadcast to %d nodes: %d successful, %d failed", totalNodes, len(successfulNodes), len(failedNodes)))

	response := SyncResponse{
		OperationID:     syncOp.ID,
		Status:          "completed",
		TotalNodes:      totalNodes,
		SuccessfulNodes: len(successfulNodes),
		FailedNodes:     len(failedNodes),
		Message:         fmt.Sprintf("AddNode broadcast completed: %d/%d nodes notified", len(successfulNodes), totalNodes),
	}

	if len(failedNodes) > 0 {
		if len(successfulNodes) > 0 {
			response.Status = "partial"
		} else {
			response.Status = "failed"
		}
		for _, fn := range failedNodes {
			response.Errors = append(response.Errors, fmt.Sprintf("%s: %s", fn.NodeID, fn.Reason))
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
