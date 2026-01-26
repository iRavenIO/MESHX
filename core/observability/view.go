package observability

import (
	"encoding/hex"
	"sync"
	"time"
)

// ObservabilityView provides a read-only view of network observability
// This is the interface exposed to TUI/Web UI
type ObservabilityView interface {
	// Current returns the current observability snapshot
	Current() *Snapshot

	// IsEnabled returns true if observability is active
	IsEnabled() bool

	// GetWarnings returns current system warnings
	GetWarnings() []Warning
}

// Snapshot is a point-in-time view of network observability
type Snapshot struct {
	// Summary statistics
	Summary NetworkSummary

	// Exit health details
	ExitHealth []ExitHealthDetail

	// Top distributions
	TopRegions []RegionCount
	TopASNs    []ASNCount

	// Warnings
	Warnings []Warning

	// Metadata
	Timestamp   time.Time
	IsComplete  bool // False if partial visibility
}

// ExitHealthDetail provides detailed health info for a single Exit
type ExitHealthDetail struct {
	ExitID       [32]byte
	ExitName     string // Optional friendly name
	LastPollTime time.Time
	Success      bool
	Error        string
	NodesSeen    int

	// Optional metrics
	AvgSRTT uint32
	AvgLoss float64
}

// Warning represents a system warning
type Warning struct {
	Level   WarningLevel
	Code    string
	Message string
}

// WarningLevel indicates severity
type WarningLevel int

const (
	WarningLevelInfo WarningLevel = iota
	WarningLevelWarning
	WarningLevelError
)

// String returns string representation of warning level
func (wl WarningLevel) String() string {
	switch wl {
	case WarningLevelInfo:
		return "INFO"
	case WarningLevelWarning:
		return "WARNING"
	case WarningLevelError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// ObservabilityController coordinates Poller and Aggregator
// This is what Admin TUI/Web will instantiate
type ObservabilityController struct {
	poller     *Poller
	aggregator *Aggregator

	enabled bool
	mu      sync.RWMutex

	// Exit name mapping (optional)
	exitNames map[[32]byte]string
}

// NewObservabilityController creates a new controller
func NewObservabilityController(poller *Poller, exitNames map[[32]byte]string) *ObservabilityController {
	return &ObservabilityController{
		poller:     poller,
		aggregator: NewAggregator(),
		enabled:    true,
		exitNames:  exitNames,
	}
}

// Start starts the controller
func (oc *ObservabilityController) Start() {
	oc.mu.Lock()
	oc.enabled = true
	oc.mu.Unlock()

	oc.poller.Start()

	// Start background aggregation
	go oc.aggregationLoop()
}

// Stop stops the controller
func (oc *ObservabilityController) Stop() {
	oc.mu.Lock()
	oc.enabled = false
	oc.mu.Unlock()

	oc.poller.Stop()
}

// aggregationLoop periodically aggregates poll results
func (oc *ObservabilityController) aggregationLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			oc.mu.RLock()
			if !oc.enabled {
				oc.mu.RUnlock()
				return
			}
			oc.mu.RUnlock()

			// Get successful reports from poller
			reports := oc.poller.GetSuccessfulReports()
			exitHealth := oc.poller.GetExitHealth()

			// Merge into aggregator
			oc.aggregator.MergeReports(reports, exitHealth)
		}
	}
}

// Current returns the current snapshot
func (oc *ObservabilityController) Current() *Snapshot {
	summary := oc.aggregator.GetSummary()
	topRegions := oc.aggregator.GetTopRegions(10)
	topASNs := oc.aggregator.GetTopASNs(10)

	// Build Exit health details
	exitHealth := make([]ExitHealthDetail, 0, len(summary.ExitHealth))
	for exitID, health := range summary.ExitHealth {
		detail := ExitHealthDetail{
			ExitID:       exitID,
			ExitName:     oc.getExitName(exitID),
			LastPollTime: health.LastPollTime,
			Success:      health.Success,
			Error:        health.Error,
			NodesSeen:    health.NodesSeen,
		}
		exitHealth = append(exitHealth, detail)
	}

	// Generate warnings
	warnings := oc.GetWarnings()

	snapshot := &Snapshot{
		Summary:     *summary,
		ExitHealth:  exitHealth,
		TopRegions:  topRegions,
		TopASNs:     topASNs,
		Warnings:    warnings,
		Timestamp:   time.Now(),
		IsComplete:  !summary.PartialVisibility,
	}

	return snapshot
}

// IsEnabled returns true if observability is enabled
func (oc *ObservabilityController) IsEnabled() bool {
	oc.mu.RLock()
	defer oc.mu.RUnlock()
	return oc.enabled
}

// GetWarnings generates current system warnings
func (oc *ObservabilityController) GetWarnings() []Warning {
	var warnings []Warning

	summary := oc.aggregator.GetSummary()

	// Partial visibility warning
	if summary.PartialVisibility {
		warnings = append(warnings, Warning{
			Level:   WarningLevelWarning,
			Code:    "PARTIAL_VISIBILITY",
			Message: "Some Exits are unreachable. Data may be incomplete.",
		})
	}

	// No reachable Exits
	if summary.ReachableExits == 0 && summary.TotalExits > 0 {
		warnings = append(warnings, Warning{
			Level:   WarningLevelError,
			Code:    "NO_EXITS_REACHABLE",
			Message: "No Exits are currently reachable. Observability unavailable.",
		})
	}

	// No active nodes (potential issue)
	if summary.TotalNodes == 0 && summary.ReachableExits > 0 {
		warnings = append(warnings, Warning{
			Level:   WarningLevelInfo,
			Code:    "NO_ACTIVE_NODES",
			Message: "No active nodes detected in the last 10 minutes.",
		})
	}

	// Low client count (if expected to have more)
	if summary.ActiveClients < 5 && summary.ActiveClients > 0 {
		warnings = append(warnings, Warning{
			Level:   WarningLevelInfo,
			Code:    "LOW_CLIENT_COUNT",
			Message: "Only a few clients are active. This may be normal for new deployments.",
		})
	}

	return warnings
}

// getExitName returns the friendly name for an Exit, or hex ID if unknown
func (oc *ObservabilityController) getExitName(exitID [32]byte) string {
	if name, exists := oc.exitNames[exitID]; exists {
		return name
	}

	// Return first 8 hex chars as fallback
	return FormatExitID(exitID)
}

// FormatExitID formats an Exit ID as a hex string (first 8 characters)
func FormatExitID(exitID [32]byte) string {
	return hex.EncodeToString(exitID[0:4])
}

// Helper for snapshot serialization (for Web API)
func (s *Snapshot) ToJSON() map[string]interface{} {
	return map[string]interface{}{
		"summary": map[string]interface{}{
			"active_clients": s.Summary.ActiveClients,
			"active_relays":  s.Summary.ActiveRelays,
			"active_exits":   s.Summary.ActiveExits,
			"total_nodes":    s.Summary.TotalNodes,
		},
		"exit_health": formatExitHealth(s.ExitHealth),
		"top_regions": formatRegions(s.TopRegions),
		"top_asns":    formatASNs(s.TopASNs),
		"warnings":    formatWarnings(s.Warnings),
		"timestamp":   s.Timestamp.Unix(),
		"is_complete": s.IsComplete,
	}
}

func formatExitHealth(health []ExitHealthDetail) []map[string]interface{} {
	result := make([]map[string]interface{}, len(health))
	for i, h := range health {
		result[i] = map[string]interface{}{
			"exit_name":      h.ExitName,
			"success":        h.Success,
			"nodes_seen":     h.NodesSeen,
			"last_poll_time": h.LastPollTime.Unix(),
			"error":          h.Error,
		}
	}
	return result
}

func formatRegions(regions []RegionCount) []map[string]interface{} {
	result := make([]map[string]interface{}, len(regions))
	for i, r := range regions {
		result[i] = map[string]interface{}{
			"region": r.Region,
			"count":  r.Count,
		}
	}
	return result
}

func formatASNs(asns []ASNCount) []map[string]interface{} {
	result := make([]map[string]interface{}, len(asns))
	for i, a := range asns {
		result[i] = map[string]interface{}{
			"asn":   a.ASN,
			"count": a.Count,
		}
	}
	return result
}

func formatWarnings(warnings []Warning) []map[string]interface{} {
	result := make([]map[string]interface{}, len(warnings))
	for i, w := range warnings {
		result[i] = map[string]interface{}{
			"level":   w.Level.String(),
			"code":    w.Code,
			"message": w.Message,
		}
	}
	return result
}
