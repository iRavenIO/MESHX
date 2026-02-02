// Package network provides network observability services for the dashboard.
package network

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/region"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/core/observability"
)

// MapSnapshot is the unified view for the network dashboard.
type MapSnapshot struct {
	Timestamp time.Time      `json:"timestamp"`
	Nodes     []MapNode      `json:"nodes"`
	Clients   []ClientRegion `json:"clients"`
	Stats     NetworkStats   `json:"stats"`
	Warnings  []Warning      `json:"warnings"`
}

// MapNode represents a relay/exit node on the map.
type MapNode struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Type      string      `json:"type"`   // "relay", "exit"
	Status    string      `json:"status"` // "connected", "activated", "provisioned", "error", "offline"
	Lat       float64     `json:"lat"`
	Lng       float64     `json:"lng"`
	Region    string      `json:"region"`
	Provider  string      `json:"provider"`
	LastSeen  *time.Time  `json:"last_seen,omitempty"`
	Error     string      `json:"error,omitempty"`
	Metrics   NodeMetrics `json:"metrics,omitempty"`
	IPAddress string      `json:"ip_address,omitempty"`
}

// NodeMetrics contains optional metrics for a node.
type NodeMetrics struct {
	LatencyMs    int `json:"latency_ms,omitempty"`
	Connections  int `json:"connections,omitempty"`
	ClientsServed int `json:"clients_served,omitempty"`
}

// ClientRegion represents aggregated clients in a region.
type ClientRegion struct {
	Region       string  `json:"region"`
	Count        int     `json:"count"`
	Lat          float64 `json:"lat"`
	Lng          float64 `json:"lng"`
	AvgLatencyMs uint32  `json:"avg_latency_ms"`
}

// NetworkStats contains aggregated network statistics.
type NetworkStats struct {
	TotalNodes     int `json:"total_nodes"`
	ConnectedNodes int `json:"connected_nodes"`
	TotalClients   int `json:"total_clients"`
	ActiveRegions  int `json:"active_regions"`
	EventsPerMin   int `json:"events_per_min"`
	ExitNodes      int `json:"exit_nodes"`
	RelayNodes     int `json:"relay_nodes"`
	ErrorNodes     int `json:"error_nodes"`
}

// Warning represents a system warning.
type Warning struct {
	Level   string `json:"level"`   // "INFO", "WARNING", "ERROR"
	Code    string `json:"code"`
	Message string `json:"message"`
}

// NetworkEvent represents a network event for the log.
type NetworkEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"` // "node_connected", "node_error", "client_joined", etc.
	NodeID    string    `json:"node_id,omitempty"`
	NodeName  string    `json:"node_name,omitempty"`
	Region    string    `json:"region,omitempty"`
	Count     int       `json:"count,omitempty"`
	Message   string    `json:"message"`
}

// ObservabilityService merges database nodes with live observability data.
type ObservabilityService struct {
	nodeStore    *store.NodeStore
	obsCtrl      *observability.ObservabilityController
	regionMapper *region.Mapper

	mu           sync.RWMutex
	lastSnapshot *MapSnapshot
	events       []NetworkEvent
	eventsMu     sync.RWMutex

	// For tracking node status changes
	lastNodeStatus map[string]string

	// Configuration
	config ObservabilityConfig
}

// ObservabilityConfig contains configuration for the observability service.
type ObservabilityConfig struct {
	// PollInterval is how often to refresh the snapshot
	PollInterval time.Duration

	// NodeOfflineThreshold is how long before a node is marked offline
	NodeOfflineThreshold time.Duration

	// MaxEvents is the maximum number of events to keep
	MaxEvents int

	// EventTTL is how long events are kept
	EventTTL time.Duration
}

// DefaultObservabilityConfig returns default configuration.
func DefaultObservabilityConfig() ObservabilityConfig {
	return ObservabilityConfig{
		PollInterval:         5 * time.Second,
		NodeOfflineThreshold: 60 * time.Second,
		MaxEvents:            100,
		EventTTL:             5 * time.Minute,
	}
}

// NewObservabilityService creates a new observability service.
func NewObservabilityService(
	nodeStore *store.NodeStore,
	obsCtrl *observability.ObservabilityController,
) *ObservabilityService {
	return &ObservabilityService{
		nodeStore:      nodeStore,
		obsCtrl:        obsCtrl,
		lastNodeStatus: make(map[string]string),
		events:         make([]NetworkEvent, 0, 100),
		config:         DefaultObservabilityConfig(),
	}
}

// NewObservabilityServiceWithConfig creates a new observability service with custom config.
func NewObservabilityServiceWithConfig(
	nodeStore *store.NodeStore,
	obsCtrl *observability.ObservabilityController,
	config ObservabilityConfig,
) *ObservabilityService {
	return &ObservabilityService{
		nodeStore:      nodeStore,
		obsCtrl:        obsCtrl,
		lastNodeStatus: make(map[string]string),
		events:         make([]NetworkEvent, 0, config.MaxEvents),
		config:         config,
	}
}

// StartBackgroundUpdates starts periodic snapshot generation.
func (s *ObservabilityService) StartBackgroundUpdates(ctx <-chan struct{}) {
	ticker := time.NewTicker(s.config.PollInterval)
	defer ticker.Stop()

	// Generate initial snapshot
	s.refreshSnapshot()

	for {
		select {
		case <-ctx:
			return
		case <-ticker.C:
			s.refreshSnapshot()
			s.cleanupExpiredEvents()
		}
	}
}

// GetSnapshot returns the current network snapshot.
func (s *ObservabilityService) GetSnapshot() *MapSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.lastSnapshot == nil {
		// Generate on-demand if not yet available
		s.mu.RUnlock()
		s.refreshSnapshot()
		s.mu.RLock()
	}

	return s.lastSnapshot
}

// GetEvents returns recent network events.
func (s *ObservabilityService) GetEvents(limit int) []NetworkEvent {
	s.eventsMu.RLock()
	defer s.eventsMu.RUnlock()

	if limit <= 0 || limit > len(s.events) {
		limit = len(s.events)
	}

	result := make([]NetworkEvent, limit)
	copy(result, s.events[:limit])
	return result
}

// refreshSnapshot generates a new snapshot from current data.
func (s *ObservabilityService) refreshSnapshot() {
	snapshot := &MapSnapshot{
		Timestamp: time.Now(),
		Nodes:     make([]MapNode, 0),
		Clients:   make([]ClientRegion, 0),
		Warnings:  make([]Warning, 0),
	}

	// Get nodes from database
	dbNodes, err := s.nodeStore.List(store.NodeFilter{})
	if err == nil {
		for i := range dbNodes {
			mapNode := s.convertDBNode(&dbNodes[i])
			snapshot.Nodes = append(snapshot.Nodes, mapNode)

			// Track status changes
			s.trackStatusChange(mapNode)
		}
	}

	// Get observability data if available
	if s.obsCtrl != nil && s.obsCtrl.IsEnabled() {
		obsSnapshot := s.obsCtrl.Current()
		if obsSnapshot != nil {
			// Add client regions from observability
			snapshot.Clients = s.convertClientRegions(obsSnapshot)

			// Add warnings from observability
			for _, w := range obsSnapshot.Warnings {
				snapshot.Warnings = append(snapshot.Warnings, Warning{
					Level:   w.Level.String(),
					Code:    w.Code,
					Message: w.Message,
				})
			}
		}
	}

	// Calculate stats
	snapshot.Stats = s.calculateStats(snapshot.Nodes, snapshot.Clients)

	// Store snapshot
	s.mu.Lock()
	s.lastSnapshot = snapshot
	s.mu.Unlock()
}

// convertDBNode converts a database node to a map node.
func (s *ObservabilityService) convertDBNode(node *store.Node) MapNode {
	mapNode := MapNode{
		ID:        node.ID,
		Name:      node.Name,
		Type:      string(node.Role),
		Status:    s.determineNodeStatus(node),
		Region:    node.Region,
		Provider:  node.Provider,
		IPAddress: node.IPAddress,
	}

	// Get coordinates from region mapping
	if node.Provider != "" && node.Region != "" {
		lat, lng := region.GetCoordinates(node.Provider, node.Region)
		mapNode.Lat = lat
		mapNode.Lng = lng
	}

	// Set last seen if available
	if node.LastSeenAt != nil {
		mapNode.LastSeen = node.LastSeenAt
	}

	return mapNode
}

// determineNodeStatus determines the display status for a node.
func (s *ObservabilityService) determineNodeStatus(node *store.Node) string {
	// Check for explicit error status
	if node.Status == store.NodeStatus("error") || node.Status == store.NodeStatus("failed") {
		return "error"
	}

	// Check if node has been seen recently (connected)
	if node.LastSeenAt != nil {
		if time.Since(*node.LastSeenAt) < s.config.NodeOfflineThreshold {
			return "connected"
		}
		// Node was seen but is now offline
		return "offline"
	}

	// Map database status to display status
	switch node.Status {
	case store.NodeStatusConnected:
		return "connected"
	case store.NodeStatusActivated:
		return "activated"
	case store.NodeStatusProvisioned, store.NodeStatusInstalled, store.NodeStatusArtifactCreated,
		store.NodeStatusDistributed, store.NodeStatusIngested, store.NodeStatusStaged:
		return "provisioned"
	case store.NodeStatusNotEnrolled:
		return "provisioned"
	default:
		return "offline"
	}
}

// convertClientRegions converts observability data to client regions.
func (s *ObservabilityService) convertClientRegions(obsSnapshot *observability.Snapshot) []ClientRegion {
	regions := make([]ClientRegion, 0)

	// Use top regions from observability
	for _, r := range obsSnapshot.TopRegions {
		lat, lng, found := region.GetASNCoordinates(r.Region)
		if !found {
			// Try cloud provider region mapping as fallback
			lat, lng = region.GetCoordinates("digitalocean", r.Region)
			if lat == 0 && lng == 0 {
				lat, lng = region.GetCoordinates("aws", r.Region)
			}
		}

		// Skip if no coordinates found
		if lat == 0 && lng == 0 {
			continue
		}

		regions = append(regions, ClientRegion{
			Region:       r.Region,
			Count:        r.Count,
			Lat:          lat,
			Lng:          lng,
			AvgLatencyMs: 0, // Would need additional metrics
		})
	}

	return regions
}

// calculateStats calculates network statistics.
func (s *ObservabilityService) calculateStats(nodes []MapNode, clients []ClientRegion) NetworkStats {
	stats := NetworkStats{}

	stats.TotalNodes = len(nodes)

	regionMap := make(map[string]bool)

	for _, node := range nodes {
		switch node.Status {
		case "connected":
			stats.ConnectedNodes++
		case "error":
			stats.ErrorNodes++
		}

		switch node.Type {
		case "exit":
			stats.ExitNodes++
		case "relay":
			stats.RelayNodes++
		}

		if node.Region != "" {
			regionMap[node.Region] = true
		}
	}

	for _, client := range clients {
		stats.TotalClients += client.Count
		if client.Region != "" {
			regionMap[client.Region] = true
		}
	}

	stats.ActiveRegions = len(regionMap)

	// Events per minute calculated from recent events
	s.eventsMu.RLock()
	oneMinuteAgo := time.Now().Add(-1 * time.Minute)
	for _, event := range s.events {
		if event.Timestamp.After(oneMinuteAgo) {
			stats.EventsPerMin++
		}
	}
	s.eventsMu.RUnlock()

	return stats
}

// trackStatusChange tracks node status changes and generates events.
func (s *ObservabilityService) trackStatusChange(node MapNode) {
	prevStatus, existed := s.lastNodeStatus[node.ID]
	s.lastNodeStatus[node.ID] = node.Status

	// Only generate events if status changed
	if !existed || prevStatus == node.Status {
		return
	}

	var event NetworkEvent
	event.Timestamp = time.Now()
	event.NodeID = node.ID
	event.NodeName = node.Name

	switch {
	case node.Status == "connected" && prevStatus != "connected":
		event.Type = "node_connected"
		event.Message = node.Name + " came online"
	case node.Status == "error":
		event.Type = "node_error"
		event.Message = node.Name + " reported an error"
	case node.Status == "offline" && prevStatus == "connected":
		event.Type = "node_offline"
		event.Message = node.Name + " went offline"
	default:
		// Don't generate event for other transitions
		return
	}

	s.addEvent(event)
}

// addEvent adds a new event to the list.
func (s *ObservabilityService) addEvent(event NetworkEvent) {
	s.eventsMu.Lock()
	defer s.eventsMu.Unlock()

	// Prepend event (newest first)
	s.events = append([]NetworkEvent{event}, s.events...)

	// Trim to max size
	if len(s.events) > s.config.MaxEvents {
		s.events = s.events[:s.config.MaxEvents]
	}
}

// cleanupExpiredEvents removes events older than EventTTL.
func (s *ObservabilityService) cleanupExpiredEvents() {
	s.eventsMu.Lock()
	defer s.eventsMu.Unlock()

	cutoff := time.Now().Add(-s.config.EventTTL)
	filtered := s.events[:0]

	for _, event := range s.events {
		if event.Timestamp.After(cutoff) {
			filtered = append(filtered, event)
		}
	}

	s.events = filtered
}

// AddClientJoinedEvent adds a client joined event (called from observability updates).
func (s *ObservabilityService) AddClientJoinedEvent(regionName string, count int) {
	s.addEvent(NetworkEvent{
		Timestamp: time.Now(),
		Type:      "client_joined",
		Region:    regionName,
		Count:     count,
		Message:   fmt.Sprintf("%d new client(s) from %s", count, regionName),
	})
}
