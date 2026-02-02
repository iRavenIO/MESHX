package server

import (
	"encoding/json"
	"net/http"
)

// handleNetworkSnapshot returns the current network snapshot (public, no auth required).
func (s *Server) handleNetworkSnapshot(w http.ResponseWriter, r *http.Request) {
	if s.networkObs == nil {
		jsonResponse(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false,
			"error":   "Network observability not available",
		})
		return
	}

	snapshot := s.networkObs.GetSnapshot()
	if snapshot == nil {
		jsonResponse(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false,
			"error":   "No network snapshot available",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(snapshot)
}

// handleNetworkEvents returns recent network events (public, no auth required).
func (s *Server) handleNetworkEvents(w http.ResponseWriter, r *http.Request) {
	if s.networkObs == nil {
		jsonResponse(w, http.StatusServiceUnavailable, map[string]interface{}{
			"success": false,
			"error":   "Network observability not available",
		})
		return
	}

	events := s.networkObs.GetEvents(50)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"events": events,
	})
}

// handleNetworkWebSocket handles WebSocket connections for real-time updates.
func (s *Server) handleNetworkWebSocket(w http.ResponseWriter, r *http.Request) {
	if s.wsHub == nil {
		http.Error(w, "WebSocket not available", http.StatusServiceUnavailable)
		return
	}

	s.wsHub.HandleWebSocket(w, r)
}

// handleNetworkDashboard shows the public network dashboard page.
func (s *Server) handleNetworkDashboard(w http.ResponseWriter, r *http.Request) {
	// Render the network dashboard template
	s.templates.Render(w, "pages/network-dashboard", map[string]interface{}{
		"Title":        "MESHX Network Status",
		"PublicAccess": true,
	})
}
