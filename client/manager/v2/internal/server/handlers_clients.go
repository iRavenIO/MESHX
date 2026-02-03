package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/auth"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/web"
)

// ClientStats contains statistics about clients.
type ClientStats struct {
	Total      int            `json:"total"`
	Active     int            `json:"active"`
	Pending    int            `json:"pending"`
	Revoked    int            `json:"revoked"`
	ByPlatform map[string]int `json:"by_platform"`
	ByCountry  map[string]int `json:"by_country"`
}

// handleClientsPage renders the clients management page.
func (s *Server) handleClientsPage(w http.ResponseWriter, r *http.Request) {
	operator := auth.GetOperatorFromContext(r.Context())

	// Parse query params
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit := 20
	offset := (page - 1) * limit

	search := r.URL.Query().Get("search")
	platform := r.URL.Query().Get("platform")
	country := strings.ToUpper(r.URL.Query().Get("country"))
	statusFilter := r.URL.Query().Get("status")

	// Get client statistics
	stats, err := s.getClientStats()
	if err != nil {
		renderErrorPage(w, http.StatusInternalServerError, "Error", "Failed to load client statistics", err.Error(), "/")
		return
	}

	// Build filter for listing clients
	filter := store.NodeFilter{
		Role:   store.NodeRoleClient,
		Limit:  limit,
		Offset: offset,
	}

	// Apply search filter
	if search != "" {
		filter.NamePrefix = search
	}

	// Get all clients first, then filter in memory for platform/country/status
	// (NodeFilter doesn't support all these fields)
	allClients, err := s.nodes.List(store.NodeFilter{Role: store.NodeRoleClient})
	if err != nil {
		renderErrorPage(w, http.StatusInternalServerError, "Error", "Failed to load clients", err.Error(), "/")
		return
	}

	// Filter clients
	var filteredClients []store.Node
	for _, client := range allClients {
		// Search filter
		if search != "" && !strings.Contains(strings.ToLower(client.Name), strings.ToLower(search)) {
			continue
		}

		// Platform filter
		if platform != "" && client.Platform != platform {
			continue
		}

		// Country filter
		if country != "" && strings.ToUpper(client.Country) != country {
			continue
		}

		// Status filter
		if statusFilter != "" {
			switch statusFilter {
			case "active":
				if client.Status != store.NodeStatusActivated && client.Status != store.NodeStatusConnected {
					continue
				}
			case "pending":
				if client.Status == store.NodeStatusActivated || client.Status == store.NodeStatusConnected || client.Status == store.NodeStatusRevoked {
					continue
				}
			case "revoked":
				if client.Status != store.NodeStatusRevoked {
					continue
				}
			}
		}

		filteredClients = append(filteredClients, client)
	}

	// Calculate pagination
	total := len(filteredClients)
	totalPages := (total + limit - 1) / limit
	if totalPages < 1 {
		totalPages = 1
	}

	// Apply pagination
	start := offset
	end := offset + limit
	if start > len(filteredClients) {
		start = len(filteredClients)
	}
	if end > len(filteredClients) {
		end = len(filteredClients)
	}
	pagedClients := filteredClients[start:end]

	data := map[string]interface{}{
		"Clients":    pagedClients,
		"Stats":      stats,
		"Page":       page,
		"TotalPages": totalPages,
		"Total":      total,
		"Offset":     offset,
		"Search":     search,
		"Platform":   platform,
		"Country":    country,
		"Status":     statusFilter,
	}

	s.renderPageWithFlash(w, r, "pages/clients", web.PageData{
		Title:     "Clients",
		Operator:  operator,
		ActiveNav: "clients",
		Theme:     "dark",
		Data:      data,
	})
}

// getClientStats calculates client statistics.
func (s *Server) getClientStats() (*ClientStats, error) {
	// Get all clients
	clients, err := s.nodes.List(store.NodeFilter{Role: store.NodeRoleClient})
	if err != nil {
		return nil, err
	}

	stats := &ClientStats{
		ByPlatform: make(map[string]int),
		ByCountry:  make(map[string]int),
	}

	for _, client := range clients {
		stats.Total++

		// Count by status
		switch client.Status {
		case store.NodeStatusActivated, store.NodeStatusConnected:
			stats.Active++
		case store.NodeStatusRevoked:
			stats.Revoked++
		default:
			stats.Pending++
		}

		// Count by platform
		if client.Platform != "" {
			stats.ByPlatform[client.Platform]++
		}

		// Count by country
		if client.Country != "" {
			stats.ByCountry[strings.ToUpper(client.Country)]++
		}
	}

	return stats, nil
}

// handleAPIClientsStats returns client statistics as JSON.
func (s *Server) handleAPIClientsStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.getClientStats()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, false, "Failed to get client statistics: "+err.Error(), nil)
		return
	}

	respondJSON(w, http.StatusOK, true, "", stats)
}
