// Package server provides observability handlers for pulling health/stats from nodes.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/ssh"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// NodeHealth represents the health status pulled from a node.
type NodeHealth struct {
	Status    string    `json:"status"`    // healthy, degraded, unhealthy, unreachable
	Uptime    int64     `json:"uptime"`    // seconds
	Version   string    `json:"version"`   // meshx version
	Commit    string    `json:"commit"`    // git commit
	BuildTime string    `json:"build_time"`
	Message   string    `json:"message,omitempty"`
	LastCheck time.Time `json:"last_check"`
}

// NodeStats represents the statistics pulled from a node.
type NodeStats struct {
	// Connections
	ActiveConnections int64 `json:"active_connections"`
	TotalConnections  int64 `json:"total_connections"`

	// Traffic
	BytesIn       int64 `json:"bytes_in"`
	BytesOut      int64 `json:"bytes_out"`
	PacketsIn     int64 `json:"packets_in"`
	PacketsOut    int64 `json:"packets_out"`
	BytesInRate   int64 `json:"bytes_in_rate"`   // bytes/sec
	BytesOutRate  int64 `json:"bytes_out_rate"`  // bytes/sec

	// System
	CPUUsage    float64 `json:"cpu_usage"`    // percentage
	MemoryUsage float64 `json:"memory_usage"` // percentage
	DiskUsage   float64 `json:"disk_usage"`   // percentage

	// Errors
	ErrorCount int64  `json:"error_count"`
	LastError  string `json:"last_error,omitempty"`

	LastCheck time.Time `json:"last_check"`
}

// NodeObservability combines health and stats for a node.
type NodeObservability struct {
	NodeID      string      `json:"node_id"`
	NodeName    string      `json:"node_name"`
	IPAddress   string      `json:"ip_address"`
	Health      *NodeHealth `json:"health,omitempty"`
	Stats       *NodeStats  `json:"stats,omitempty"`
	Error       string      `json:"error,omitempty"`
	PulledAt    time.Time   `json:"pulled_at"`
	CacheExpiry time.Time   `json:"cache_expiry"`
}

// ObservabilityCache caches pulled observability data.
type ObservabilityCache struct {
	mu       sync.RWMutex
	data     map[string]*NodeObservability // nodeID -> observability
	cacheTTL time.Duration
}

// NewObservabilityCache creates a new cache.
func NewObservabilityCache(ttl time.Duration) *ObservabilityCache {
	return &ObservabilityCache{
		data:     make(map[string]*NodeObservability),
		cacheTTL: ttl,
	}
}

// Get returns cached data if not expired.
func (c *ObservabilityCache) Get(nodeID string) *NodeObservability {
	c.mu.RLock()
	defer c.mu.RUnlock()

	obs, ok := c.data[nodeID]
	if !ok || time.Now().After(obs.CacheExpiry) {
		return nil
	}
	return obs
}

// Set stores observability data in cache.
func (c *ObservabilityCache) Set(obs *NodeObservability) {
	c.mu.Lock()
	defer c.mu.Unlock()

	obs.CacheExpiry = time.Now().Add(c.cacheTTL)
	c.data[obs.NodeID] = obs
}

// Clear removes a node from cache.
func (c *ObservabilityCache) Clear(nodeID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, nodeID)
}

// ClearAll clears all cached data.
func (c *ObservabilityCache) ClearAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data = make(map[string]*NodeObservability)
}

// pullNodeHealth pulls health data from a node via SSH.
func (s *Server) pullNodeHealth(ctx context.Context, node *store.Node) (*NodeHealth, error) {
	if s.sshClient == nil {
		return nil, fmt.Errorf("SSH client not available")
	}

	if node.IPAddress == "" {
		return nil, fmt.Errorf("node has no IP address")
	}

	// Get SSH user
	sshUser := "root"
	if node.ProviderAccountID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHUser != "" {
			sshUser = account.SSHUser
		}
	}

	// Execute curl to health endpoint via SSH
	steps := []ssh.ExecStep{
		{
			Name:    "health_check",
			Command: "curl -s --max-time 5 http://127.0.0.1:8080/health 2>/dev/null || echo '{\"status\":\"unreachable\"}'",
			Timeout: 10 * time.Second,
		},
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		return &NodeHealth{
			Status:    "unreachable",
			Message:   fmt.Sprintf("SSH error: %v", err),
			LastCheck: time.Now(),
		}, nil
	}

	if len(results) == 0 || !results[0].Success {
		errMsg := "unknown error"
		if len(results) > 0 {
			errMsg = results[0].Error
		}
		return &NodeHealth{
			Status:    "unreachable",
			Message:   errMsg,
			LastCheck: time.Now(),
		}, nil
	}

	// Parse health response
	var health NodeHealth
	if err := json.Unmarshal([]byte(results[0].Output), &health); err != nil {
		// Try to extract status from output
		output := strings.TrimSpace(results[0].Output)
		if strings.Contains(output, "healthy") {
			health.Status = "healthy"
		} else if strings.Contains(output, "degraded") {
			health.Status = "degraded"
		} else {
			health.Status = "unknown"
			health.Message = output
		}
	}
	health.LastCheck = time.Now()

	return &health, nil
}

// pullNodeStats pulls statistics from a node via SSH.
func (s *Server) pullNodeStats(ctx context.Context, node *store.Node) (*NodeStats, error) {
	if s.sshClient == nil {
		return nil, fmt.Errorf("SSH client not available")
	}

	if node.IPAddress == "" {
		return nil, fmt.Errorf("node has no IP address")
	}

	// Get SSH user
	sshUser := "root"
	if node.ProviderAccountID != "" {
		account, err := s.providers.Get(node.ProviderAccountID)
		if err == nil && account != nil && account.SSHUser != "" {
			sshUser = account.SSHUser
		}
	}

	// Execute multiple commands to gather stats
	steps := []ssh.ExecStep{
		{
			Name:    "metrics",
			Command: "curl -s --max-time 5 http://127.0.0.1:9090/metrics 2>/dev/null || echo '{}'",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "system_stats",
			Command: `echo "{\"cpu\": $(top -bn1 | grep "Cpu(s)" | awk '{print $2}' | cut -d'%' -f1 2>/dev/null || echo 0), \"mem\": $(free | grep Mem | awk '{print $3/$2 * 100.0}' 2>/dev/null || echo 0), \"disk\": $(df / | tail -1 | awk '{print $5}' | tr -d '%' 2>/dev/null || echo 0)}"`,
			Timeout: 10 * time.Second,
		},
	}

	results, err := s.sshClient.ExecuteSteps(ctx, node.IPAddress, 22, sshUser, steps, nil)
	if err != nil {
		return nil, fmt.Errorf("SSH error: %w", err)
	}

	stats := &NodeStats{
		LastCheck: time.Now(),
	}

	// Parse metrics response (JSON format expected from meshx metrics endpoint)
	if len(results) > 0 && results[0].Success {
		var metrics struct {
			ActiveConnections int64 `json:"active_connections"`
			TotalConnections  int64 `json:"total_connections"`
			BytesIn           int64 `json:"bytes_in"`
			BytesOut          int64 `json:"bytes_out"`
			PacketsIn         int64 `json:"packets_in"`
			PacketsOut        int64 `json:"packets_out"`
			ErrorCount        int64 `json:"error_count"`
		}
		if json.Unmarshal([]byte(results[0].Output), &metrics) == nil {
			stats.ActiveConnections = metrics.ActiveConnections
			stats.TotalConnections = metrics.TotalConnections
			stats.BytesIn = metrics.BytesIn
			stats.BytesOut = metrics.BytesOut
			stats.PacketsIn = metrics.PacketsIn
			stats.PacketsOut = metrics.PacketsOut
			stats.ErrorCount = metrics.ErrorCount
		}
	}

	// Parse system stats
	if len(results) > 1 && results[1].Success {
		var sysStats struct {
			CPU  float64 `json:"cpu"`
			Mem  float64 `json:"mem"`
			Disk float64 `json:"disk"`
		}
		if json.Unmarshal([]byte(results[1].Output), &sysStats) == nil {
			stats.CPUUsage = sysStats.CPU
			stats.MemoryUsage = sysStats.Mem
			stats.DiskUsage = sysStats.Disk
		}
	}

	return stats, nil
}

// handleAPINodePullStatus pulls health and stats from a single node.
// GET /api/nodes/{id}/pull-status
func (s *Server) handleAPINodePullStatus(w http.ResponseWriter, r *http.Request) {
	// Extract node ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	nodeID := strings.TrimSuffix(path, "/pull-status")

	if nodeID == "" {
		apiError(w, http.StatusBadRequest, "node_id is required")
		return
	}

	// Check for force refresh
	forceRefresh := r.URL.Query().Get("force") == "true"

	// Check cache first (unless force refresh)
	if !forceRefresh && s.obsCache != nil {
		if cached := s.obsCache.Get(nodeID); cached != nil {
			apiSuccess(w, cached)
			return
		}
	}

	// Get node
	node, err := s.nodes.Get(nodeID)
	if err != nil || node == nil {
		apiError(w, http.StatusNotFound, "Node not found")
		return
	}

	// Pull data
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	obs := &NodeObservability{
		NodeID:    node.ID,
		NodeName:  node.Name,
		IPAddress: node.IPAddress,
		PulledAt:  time.Now(),
	}

	// Pull health
	health, healthErr := s.pullNodeHealth(ctx, node)
	if healthErr != nil {
		obs.Error = healthErr.Error()
	} else {
		obs.Health = health
	}

	// Pull stats (if health check passed)
	if health != nil && health.Status != "unreachable" {
		stats, statsErr := s.pullNodeStats(ctx, node)
		if statsErr == nil {
			obs.Stats = stats
		}
	}

	// Update node status based on health
	if health != nil {
		if health.Status == "healthy" {
			// Update last_seen_at
			s.nodes.UpdateLastSeen(nodeID, time.Now())
			// Optionally transition to connected
			if node.Status == store.NodeStatusActivated {
				s.nodes.TransitionStatus(nodeID, store.NodeStatusConnected)
			}
		} else if health.Status == "unreachable" && node.Status == store.NodeStatusConnected {
			// Transition back to activated if node goes offline
			s.nodes.TransitionStatus(nodeID, store.NodeStatusActivated)
		}
	}

	// Cache result
	if s.obsCache != nil {
		s.obsCache.Set(obs)
	}

	apiSuccess(w, obs)
}

// handleAPINodesPullAll pulls status from all active nodes.
// POST /api/nodes/pull-all
func (s *Server) handleAPINodesPullAll(w http.ResponseWriter, r *http.Request) {
	// Get all active nodes
	nodes, err := s.nodes.List(store.NodeFilter{})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "Failed to list nodes")
		return
	}

	// Filter to only nodes that can be polled
	var activeNodes []store.Node
	for _, node := range nodes {
		if node.IPAddress != "" &&
			(node.Status == store.NodeStatusActivated ||
				node.Status == store.NodeStatusConnected) {
			activeNodes = append(activeNodes, node)
		}
	}

	// Pull from all nodes concurrently
	var wg sync.WaitGroup
	results := make([]*NodeObservability, len(activeNodes))
	resultsMu := sync.Mutex{}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	for i := range activeNodes {
		wg.Add(1)
		go func(idx int, n *store.Node) {
			defer wg.Done()

			obs := &NodeObservability{
				NodeID:    n.ID,
				NodeName:  n.Name,
				IPAddress: n.IPAddress,
				PulledAt:  time.Now(),
			}

			// Pull health
			health, healthErr := s.pullNodeHealth(ctx, n)
			if healthErr != nil {
				obs.Error = healthErr.Error()
			} else {
				obs.Health = health
			}

			// Pull stats (if health check passed)
			if health != nil && health.Status != "unreachable" {
				stats, statsErr := s.pullNodeStats(ctx, n)
				if statsErr == nil {
					obs.Stats = stats
				}
			}

			// Update node status
			if health != nil {
				if health.Status == "healthy" {
					s.nodes.UpdateLastSeen(n.ID, time.Now())
					if n.Status == store.NodeStatusActivated {
						s.nodes.TransitionStatus(n.ID, store.NodeStatusConnected)
					}
				} else if health.Status == "unreachable" && n.Status == store.NodeStatusConnected {
					s.nodes.TransitionStatus(n.ID, store.NodeStatusActivated)
				}
			}

			// Cache result
			if s.obsCache != nil {
				s.obsCache.Set(obs)
			}

			resultsMu.Lock()
			results[idx] = obs
			resultsMu.Unlock()
		}(i, &activeNodes[i])
	}

	wg.Wait()

	// Build summary
	summary := struct {
		Total       int                  `json:"total"`
		Healthy     int                  `json:"healthy"`
		Degraded    int                  `json:"degraded"`
		Unreachable int                  `json:"unreachable"`
		Nodes       []*NodeObservability `json:"nodes"`
	}{
		Total: len(results),
		Nodes: results,
	}

	for _, obs := range results {
		if obs.Health != nil {
			switch obs.Health.Status {
			case "healthy":
				summary.Healthy++
			case "degraded":
				summary.Degraded++
			default:
				summary.Unreachable++
			}
		} else {
			summary.Unreachable++
		}
	}

	apiSuccess(w, summary)
}

// handleAPIObservabilityCacheClear clears the observability cache.
// POST /api/observability/cache/clear
func (s *Server) handleAPIObservabilityCacheClear(w http.ResponseWriter, r *http.Request) {
	if s.obsCache != nil {
		s.obsCache.ClearAll()
	}
	apiSuccess(w, map[string]string{"message": "Cache cleared"})
}
