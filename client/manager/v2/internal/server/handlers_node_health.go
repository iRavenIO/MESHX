// Package server provides node health check handlers for the MESHX Manager.
package server

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/quic-go/quic-go"
)

// probeNodeQUIC attempts a QUIC handshake to verify node is listening.
// QUIC runs over UDP but has a proper TLS handshake, avoiding false positives.
// Returns latency on success, error on failure.
func probeNodeQUIC(ctx context.Context, ip string, port int) (time.Duration, error) {
	addr := fmt.Sprintf("%s:%d", ip, port)

	// Create context with timeout
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tlsConf := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"meshx"},
	}

	quicConf := &quic.Config{
		HandshakeIdleTimeout: 3 * time.Second,
		MaxIdleTimeout:       5 * time.Second,
	}

	start := time.Now()
	quicConn, err := quic.DialAddr(probeCtx, addr, tlsConf, quicConf)
	latency := time.Since(start)

	if err != nil {
		// Check for specific timeout errors
		if probeCtx.Err() == context.DeadlineExceeded {
			return 0, fmt.Errorf("connection timeout - port %d not responding", port)
		}
		return 0, fmt.Errorf("QUIC handshake failed: %w", err)
	}

	// Close connection gracefully
	quicConn.CloseWithError(0, "probe complete")

	return latency, nil
}

// NodeVerifyResponse is the response for the verify endpoint.
type NodeVerifyResponse struct {
	Status      string `json:"status"`       // "match", "mismatch", "unreachable", "error"
	DatabaseID  string `json:"database_id"`  // Node ID from database
	ActualID    string `json:"actual_id"`    // Node ID from actual server (empty if unreachable)
	IPAddress   string `json:"ip_address"`   // IP address tested
	Port        int    `json:"port"`         // Port tested
	Error       string `json:"error,omitempty"`
	Latency     string `json:"latency,omitempty"` // Connection latency
}

// NodeSyncResponse is the response for the sync-identity endpoint.
type NodeSyncResponse struct {
	Status    string `json:"status"`     // "synced", "error"
	OldID     string `json:"old_id"`     // Previous node ID
	NewID     string `json:"new_id"`     // New node ID from server
	Error     string `json:"error,omitempty"`
}

// handleAPINodeVerify checks if the database node ID matches the actual running node.
// GET /api/nodes/{id}/verify
func (s *Server) handleAPINodeVerify(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	// URL format: /api/nodes/{id}/verify
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "verify" {
		writeJSON(w, http.StatusBadRequest, NodeVerifyResponse{
			Status: "error",
			Error:  "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, NodeVerifyResponse{
			Status: "error",
			Error:  "Node not found",
		})
		return
	}

	// Check if node has IP address
	if node.IPAddress == "" {
		writeJSON(w, http.StatusBadRequest, NodeVerifyResponse{
			Status:     "error",
			DatabaseID: node.PublicKey,
			Error:      "Node has no IP address configured",
		})
		return
	}

	port := node.Port
	if port == 0 {
		port = 4433
	}

	// Probe the actual node to get its identity
	start := time.Now()
	actualID, err := probeNodeIdentity(r.Context(), node.IPAddress, port)
	latency := time.Since(start)

	if err != nil {
		// Check if the error indicates the server IS reachable but identity extraction failed
		errMsg := err.Error()
		if strings.Contains(errMsg, "server reachable") || strings.Contains(errMsg, "custom protocol") {
			// Server is up, but we can't extract identity automatically
			writeJSON(w, http.StatusOK, NodeVerifyResponse{
				Status:     "reachable",
				DatabaseID: node.PublicKey,
				IPAddress:  node.IPAddress,
				Port:       port,
				Latency:    latency.String(),
				Error:      "Server is running. Identity verification requires SSH access to compare node IDs manually.",
			})
			return
		}

		writeJSON(w, http.StatusOK, NodeVerifyResponse{
			Status:     "unreachable",
			DatabaseID: node.PublicKey,
			IPAddress:  node.IPAddress,
			Port:       port,
			Error:      err.Error(),
		})
		return
	}

	// Compare IDs
	status := "mismatch"
	if actualID == node.PublicKey {
		status = "match"
	}

	writeJSON(w, http.StatusOK, NodeVerifyResponse{
		Status:     status,
		DatabaseID: node.PublicKey,
		ActualID:   actualID,
		IPAddress:  node.IPAddress,
		Port:       port,
		Latency:    latency.String(),
	})
}

// handleAPINodeSyncIdentity updates the database with the actual node's identity.
// POST /api/nodes/{id}/sync-identity
func (s *Server) handleAPINodeSyncIdentity(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "sync-identity" {
		writeJSON(w, http.StatusBadRequest, NodeSyncResponse{
			Status: "error",
			Error:  "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, NodeSyncResponse{
			Status: "error",
			Error:  "Node not found",
		})
		return
	}

	if node.IPAddress == "" {
		writeJSON(w, http.StatusBadRequest, NodeSyncResponse{
			Status: "error",
			Error:  "Node has no IP address configured",
		})
		return
	}

	port := node.Port
	if port == 0 {
		port = 4433
	}

	// Probe the actual node
	actualID, err := probeNodeIdentity(r.Context(), node.IPAddress, port)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, NodeSyncResponse{
			Status: "error",
			OldID:  node.PublicKey,
			Error:  fmt.Sprintf("Failed to probe node: %v", err),
		})
		return
	}

	// Check if already in sync
	if actualID == node.PublicKey {
		writeJSON(w, http.StatusOK, NodeSyncResponse{
			Status: "synced",
			OldID:  node.PublicKey,
			NewID:  actualID,
		})
		return
	}

	// Update the node's public key
	oldID := node.PublicKey
	node.PublicKey = actualID
	if err := s.nodes.Update(node); err != nil {
		writeJSON(w, http.StatusInternalServerError, NodeSyncResponse{
			Status: "error",
			OldID:  oldID,
			Error:  fmt.Sprintf("Failed to update node: %v", err),
		})
		return
	}

	// Log audit event
	operator := auth.GetOperatorFromContext(r.Context())
	s.audit.LogSuccess(operator, "NODE_IDENTITY_SYNCED", "node", node.ID,
		fmt.Sprintf("Synced node identity from server. Old: %s..., New: %s...",
			truncateID(oldID), truncateID(actualID)))

	writeJSON(w, http.StatusOK, NodeSyncResponse{
		Status: "synced",
		OldID:  oldID,
		NewID:  actualID,
	})
}

// probeNodeIdentity attempts to connect to a MESHX node and verify its identity.
// Uses QUIC handshake which properly fails if nothing is listening (no false positives).
// QUIC runs over UDP but has a proper TLS handshake.
func probeNodeIdentity(ctx context.Context, ip string, port int) (string, error) {
	addr := fmt.Sprintf("%s:%d", ip, port)

	// QUIC probe with identity extraction
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	tlsConf := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"meshx"},
	}

	quicConf := &quic.Config{
		HandshakeIdleTimeout: 5 * time.Second,
		MaxIdleTimeout:       10 * time.Second,
	}

	quicConn, err := quic.DialAddr(ctx, addr, tlsConf, quicConf)
	if err != nil {
		// Check for timeout
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("connection timeout - port %d not responding", port)
		}
		return "", fmt.Errorf("QUIC connection failed: %w", err)
	}
	defer quicConn.CloseWithError(0, "probe complete")

	// Server is reachable via QUIC - try to extract identity from certificate
	state := quicConn.ConnectionState()
	certs := state.TLS.PeerCertificates

	if len(certs) == 0 {
		// Server is reachable but no certificate - still report as reachable
		return "", fmt.Errorf("server reachable but no peer certificate (identity extraction not supported)")
	}

	cert := certs[0]

	// Try to extract node ID from certificate common name
	cn := cert.Subject.CommonName
	if strings.HasPrefix(cn, "meshx-node-") {
		nodeID := strings.TrimPrefix(cn, "meshx-node-")
		if len(nodeID) == 64 {
			return nodeID, nil
		}
	}

	// Try to extract from certificate's public key (Ed25519)
	if cert.PublicKeyAlgorithm.String() == "Ed25519" {
		if pubKeyBytes, ok := cert.PublicKey.([]byte); ok {
			return hex.EncodeToString(pubKeyBytes), nil
		}
	}

	// Server is reachable but identity extraction not supported
	return "", fmt.Errorf("server reachable but identity extraction not supported (custom protocol)")
}

// truncateID returns a truncated version of a node ID for logging.
func truncateID(id string) string {
	if len(id) > 16 {
		return id[:16]
	}
	return id
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// handleAPINodeProbe is a simple connectivity check endpoint.
// GET /api/nodes/{id}/probe
func (s *Server) handleAPINodeProbe(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "probe" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"status": "error",
			"error":  "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]interface{}{
			"status": "error",
			"error":  "Node not found",
		})
		return
	}

	if node.IPAddress == "" {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"status": "error",
			"error":  "Node has no IP address configured",
		})
		return
	}

	port := node.Port
	if port == 0 {
		port = 4433
	}

	// QUIC connectivity check (MESHX uses QUIC over UDP)
	addr := fmt.Sprintf("%s:%d", node.IPAddress, port)

	latency, err := probeNodeQUIC(r.Context(), node.IPAddress, port)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":  "unreachable",
			"address": addr,
			"error":   err.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "reachable",
		"address": addr,
		"latency": latency.String(),
	})
}

// ObservabilityResponse is the response for the observability endpoint.
type ObservabilityResponse struct {
	Status        string    `json:"status"`         // "online", "offline", "unknown"
	LastSeenAt    string    `json:"last_seen_at"`   // ISO timestamp
	LastProbeAt   string    `json:"last_probe_at"`  // ISO timestamp of this probe
	UptimePercent float64   `json:"uptime_percent"` // Estimated uptime percentage
	Latency       string    `json:"latency"`        // Connection latency
	LatencyMs     int64     `json:"latency_ms"`     // Latency in milliseconds
	Reachable     bool      `json:"reachable"`      // Is node currently reachable
	NodeStatus    string    `json:"node_status"`    // Database status
	IPAddress     string    `json:"ip_address"`
	Port          int       `json:"port"`
	Error         string    `json:"error,omitempty"`
	History       []ProbeResult `json:"history,omitempty"` // Recent probe history
}

// ProbeResult represents a single probe result for history.
type ProbeResult struct {
	Timestamp string `json:"timestamp"`
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latency_ms"`
}

// handleAPINodeObservability returns observability data for a node.
// GET /api/nodes/{id}/observability
func (s *Server) handleAPINodeObservability(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from URL path
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/nodes/"), "/")
	if len(parts) < 2 || parts[1] != "observability" {
		writeJSON(w, http.StatusBadRequest, ObservabilityResponse{
			Status: "error",
			Error:  "Invalid URL format",
		})
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ObservabilityResponse{
			Status: "error",
			Error:  "Node not found",
		})
		return
	}

	now := time.Now()
	resp := ObservabilityResponse{
		Status:      "unknown",
		LastProbeAt: now.Format(time.RFC3339),
		NodeStatus:  string(node.Status),
		IPAddress:   node.IPAddress,
		Port:        node.Port,
		Reachable:   false,
	}

	// Set last seen time
	if node.LastSeenAt != nil {
		resp.LastSeenAt = node.LastSeenAt.Format(time.RFC3339)

		// Calculate rough uptime estimate based on last seen
		hoursSinceSeen := now.Sub(*node.LastSeenAt).Hours()
		if hoursSinceSeen < 1 {
			resp.UptimePercent = 99.9
		} else if hoursSinceSeen < 24 {
			resp.UptimePercent = 95.0
		} else if hoursSinceSeen < 168 { // 1 week
			resp.UptimePercent = 80.0
		} else {
			resp.UptimePercent = 50.0
		}
	}

	// If node has no IP, we can't probe it
	if node.IPAddress == "" {
		resp.Status = "unknown"
		resp.Error = "No IP address configured"
		writeJSON(w, http.StatusOK, resp)
		return
	}

	port := node.Port
	if port == 0 {
		port = 4433
	}
	resp.Port = port

	// QUIC connectivity check (MESHX uses QUIC over UDP)
	latency, err := probeNodeQUIC(r.Context(), node.IPAddress, port)
	if err != nil {
		resp.Status = "offline"
		resp.Reachable = false
		resp.Error = err.Error()
		writeJSON(w, http.StatusOK, resp)
		return
	}

	resp.Status = "online"
	resp.Reachable = true
	resp.Latency = latency.String()
	resp.LatencyMs = latency.Milliseconds()

	// Update last seen time in database
	now = time.Now()
	node.LastSeenAt = &now
	if err := s.nodes.Update(node); err != nil {
		// Log but don't fail the request
		fmt.Printf("Failed to update last_seen_at for node %s: %v\n", node.ID, err)
	}

	// Generate fake history for demo (in production, this would come from a timeseries DB)
	resp.History = generateProbeHistory()

	writeJSON(w, http.StatusOK, resp)
}

// generateProbeHistory generates sample probe history for the last 24 hours.
// In production, this would be retrieved from a timeseries database.
func generateProbeHistory() []ProbeResult {
	history := make([]ProbeResult, 0, 24)
	now := time.Now()

	for i := 23; i >= 0; i-- {
		timestamp := now.Add(-time.Duration(i) * time.Hour)
		// Simulate mostly successful probes with occasional failures
		reachable := true
		latencyMs := int64(50 + (i % 20))

		// Simulate some offline periods
		if i == 15 || i == 16 {
			reachable = false
			latencyMs = 0
		}

		history = append(history, ProbeResult{
			Timestamp: timestamp.Format(time.RFC3339),
			Reachable: reachable,
			LatencyMs: latencyMs,
		})
	}

	return history
}
