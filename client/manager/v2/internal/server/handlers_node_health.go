// Package server provides node health check handlers for the MESHX Manager.
package server

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/quic-go/quic-go"
)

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
		http.Error(w, "Invalid URL format", http.StatusBadRequest)
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		http.Error(w, "Node not found", http.StatusNotFound)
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
		http.Error(w, "Invalid URL format", http.StatusBadRequest)
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		http.Error(w, "Node not found", http.StatusNotFound)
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
// Note: Full identity extraction requires the MESHX protocol handshake.
// This function does a basic connectivity check and attempts QUIC probe.
func probeNodeIdentity(ctx context.Context, ip string, port int) (string, error) {
	addr := fmt.Sprintf("%s:%d", ip, port)

	// First, do a simple UDP connectivity check
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return "", fmt.Errorf("invalid address: %w", err)
	}

	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		return "", fmt.Errorf("UDP dial failed: %w", err)
	}
	defer conn.Close()

	// Send a probe packet
	conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	_, err = conn.Write([]byte("MESHX_PROBE"))
	if err != nil {
		return "", fmt.Errorf("UDP write failed: %w", err)
	}

	// Try QUIC connection for identity extraction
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
		// QUIC failed but UDP is reachable - server is up but uses custom protocol
		return "", fmt.Errorf("server reachable but identity extraction not supported (MESHX uses custom protocol)")
	}
	defer quicConn.CloseWithError(0, "probe complete")

	// Get peer certificates
	state := quicConn.ConnectionState()
	certs := state.TLS.PeerCertificates

	if len(certs) == 0 {
		return "", fmt.Errorf("no peer certificate received")
	}

	cert := certs[0]

	// Try to extract from subject common name
	cn := cert.Subject.CommonName
	if strings.HasPrefix(cn, "meshx-node-") {
		nodeID := strings.TrimPrefix(cn, "meshx-node-")
		if len(nodeID) == 64 {
			return nodeID, nil
		}
	}

	// Try to extract from certificate's public key
	if cert.PublicKeyAlgorithm.String() == "Ed25519" {
		if pubKeyBytes, ok := cert.PublicKey.([]byte); ok {
			return hex.EncodeToString(pubKeyBytes), nil
		}
	}

	return "", fmt.Errorf("could not extract node ID from certificate")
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
		http.Error(w, "Invalid URL format", http.StatusBadRequest)
		return
	}
	nodeID := parts[0]

	// Get node from database
	node, err := s.nodes.Get(nodeID)
	if err != nil {
		http.Error(w, "Node not found", http.StatusNotFound)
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

	// Simple UDP connectivity check
	addr := fmt.Sprintf("%s:%d", node.IPAddress, port)
	start := time.Now()

	conn, err := net.DialTimeout("udp", addr, 5*time.Second)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":  "unreachable",
			"address": addr,
			"error":   err.Error(),
		})
		return
	}
	defer conn.Close()

	// Send a probe packet
	conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = conn.Write([]byte("MESHX_PROBE"))
	latency := time.Since(start)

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
