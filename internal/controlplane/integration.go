// Package controlplane implements Phase 3: Control-Plane Integration
// Integration with multipath system for staleness and revocation handling
package controlplane

import (
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

// Phase 3 triggers (from roadmap)
const (
	MaxEpochBehindThreshold = 500 // Trigger 7: >500 epochs behind → block flows
	RevocationDisconnectTimeout = 10 * time.Second // Trigger 8: disconnect within 10s
)

var (
	ErrTooStale = errors.New("control plane too stale: blocking new flows")
	ErrNodeRevoked = errors.New("node revoked: cannot use path")
)

// StalenessLevel represents control-plane staleness severity
type StalenessLevel int

const (
	StalenessLevelFresh StalenessLevel = iota // <100 epochs behind
	StalenessLevelStale                       // 100-500 epochs behind
	StalenessLevelTooStale                    // >500 epochs behind
)

func (sl StalenessLevel) String() string {
	switch sl {
	case StalenessLevelFresh:
		return "Fresh"
	case StalenessLevelStale:
		return "Stale"
	case StalenessLevelTooStale:
		return "TooStale"
	default:
		return "Unknown"
	}
}

// ControlPlaneIntegrator integrates control-plane state with multipath
type ControlPlaneIntegrator struct {
	mu sync.RWMutex

	adminState  *AdminState
	logger      *zap.Logger

	// Revocation tracking
	revokedNodes  map[crypto.NodeID]time.Time
	revokedMu     sync.RWMutex

	// Metrics
	flowsBlocked  int
	pathsRevoked  int
	metricsMu     sync.RWMutex
}

// NewControlPlaneIntegrator creates a new control-plane integrator
func NewControlPlaneIntegrator(adminState *AdminState, logger *zap.Logger) *ControlPlaneIntegrator {
	return &ControlPlaneIntegrator{
		adminState:   adminState,
		logger:       logger,
		revokedNodes: make(map[crypto.NodeID]time.Time),
	}
}

// CheckPathEligibility checks if a path is eligible for use
// Phase 3 Week 9: Staleness-aware path selection
func (cpi *ControlPlaneIntegrator) CheckPathEligibility(exitNode crypto.NodeID, hops []crypto.NodeID) error {
	// Check staleness level
	staleness := cpi.GetStalenessLevel()
	if staleness == StalenessLevelTooStale {
		cpi.metricsMu.Lock()
		cpi.flowsBlocked++
		cpi.metricsMu.Unlock()

		cpi.logger.Warn("blocking flow due to TOO_STALE control plane",
			zap.String("exit_node", exitNode.String()),
		)
		return ErrTooStale
	}

	// Check if exit node is revoked
	if cpi.IsNodeRevoked(exitNode) {
		return ErrNodeRevoked
	}

	// Check if any hop is revoked
	for _, hop := range hops {
		if cpi.IsNodeRevoked(hop) {
			return ErrNodeRevoked
		}
	}

	// In STALE state, allow but log warning
	if staleness == StalenessLevelStale {
		cpi.logger.Warn("using path in STALE control plane state",
			zap.String("exit_node", exitNode.String()),
			zap.Int("hops", len(hops)),
		)
	}

	return nil
}

// GetStalenessLevel returns current staleness level
func (cpi *ControlPlaneIntegrator) GetStalenessLevel() StalenessLevel {
	cpi.mu.RLock()
	defer cpi.mu.RUnlock()

	maxEpoch := cpi.adminState.GetMaxEpoch()

	// Simplified: In real implementation, compare with peer epoch hints
	// For now, use heuristic based on time since last update
	lastUpdate := cpi.adminState.GetLastUpdateTime()
	if lastUpdate.IsZero() {
		return StalenessLevelFresh // No updates yet, assume fresh
	}

	timeSinceUpdate := time.Since(lastUpdate)

	// Heuristic: 1 minute = ~100 epochs (assuming 1 update per second)
	epochsBehind := int(timeSinceUpdate.Minutes() * 100)

	if epochsBehind > MaxEpochBehindThreshold {
		cpi.logger.Warn("control plane too stale",
			zap.Int("epochs_behind", epochsBehind),
			zap.Uint64("max_epoch", maxEpoch),
		)
		return StalenessLevelTooStale
	}

	if epochsBehind > 100 {
		return StalenessLevelStale
	}

	return StalenessLevelFresh
}

// HandleRevocation handles node revocation
// Phase 3 Week 10: Revocation with immediate path teardown
func (cpi *ControlPlaneIntegrator) HandleRevocation(nodeID crypto.NodeID, revokeEpoch uint64) error {
	cpi.revokedMu.Lock()
	defer cpi.revokedMu.Unlock()

	if _, exists := cpi.revokedNodes[nodeID]; exists {
		return nil // Already revoked
	}

	cpi.logger.Warn("node revoked: triggering path teardown",
		zap.String("node_id", nodeID.String()),
		zap.Uint64("revoke_epoch", revokeEpoch),
	)

	cpi.revokedNodes[nodeID] = time.Now()

	cpi.metricsMu.Lock()
	cpi.pathsRevoked++
	cpi.metricsMu.Unlock()

	// In real implementation: trigger path teardown, flow migration
	// For now, just mark as revoked

	return nil
}

// IsNodeRevoked checks if a node is revoked
func (cpi *ControlPlaneIntegrator) IsNodeRevoked(nodeID crypto.NodeID) bool {
	cpi.revokedMu.RLock()
	defer cpi.revokedMu.RUnlock()

	_, revoked := cpi.revokedNodes[nodeID]
	return revoked
}

// CleanupRevokedNodes removes old revoked nodes (after disconnect timeout)
func (cpi *ControlPlaneIntegrator) CleanupRevokedNodes() int {
	cpi.revokedMu.Lock()
	defer cpi.revokedMu.Unlock()

	cleaned := 0
	now := time.Now()

	for nodeID, revokedAt := range cpi.revokedNodes {
		if now.Sub(revokedAt) > RevocationDisconnectTimeout {
			delete(cpi.revokedNodes, nodeID)
			cleaned++
		}
	}

	return cleaned
}

// GetStats returns integration statistics
func (cpi *ControlPlaneIntegrator) GetStats() map[string]interface{} {
	cpi.metricsMu.RLock()
	cpi.revokedMu.RLock()
	defer cpi.metricsMu.RUnlock()
	defer cpi.revokedMu.RUnlock()

	return map[string]interface{}{
		"staleness_level": cpi.GetStalenessLevel().String(),
		"flows_blocked":   cpi.flowsBlocked,
		"paths_revoked":   cpi.pathsRevoked,
		"revoked_nodes":   len(cpi.revokedNodes),
	}
}

// Helper method for AdminState
func (as *AdminState) GetLastUpdateTime() time.Time {
	as.mu.RLock()
	defer as.mu.RUnlock()

	// Use the NotAfter field of the highest epoch update as a proxy for last update time
	var latestTime time.Time
	var latestEpoch uint64

	for epoch, update := range as.Updates {
		if epoch > latestEpoch {
			latestEpoch = epoch
			latestTime = update.NotAfter
		}
	}
	return latestTime
}
