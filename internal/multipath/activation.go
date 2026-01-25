// Package multipath implements Phase 1 Week 4: Multipath Activation Triggers
package multipath

import (
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

// Activation thresholds from roadmap
const (
	// Primary degradation triggers (ANY of):
	PrimaryRTTThreshold          = 100 * time.Millisecond // Primary RTT >100ms
	SecondaryRTTAdvantage        = 80 * time.Millisecond  // Secondary <80ms
	PrimaryLossThreshold         = 0.01                   // Primary loss >1%
	ThroughputDemand             = 5_000_000              // >5 Mbps demand
	PrimarySaturationThreshold   = 0.8                    // Primary >80% saturated

	// Layer activation (any path triggers this)
	LayerRTTThreshold            = 200 * time.Millisecond // Any path RTT >200ms
	LayerLossThreshold           = 0.05                   // Any path loss >5%

	// Path promotion/demotion
	PromotionWindow              = 10 * time.Second  // Observation window for promotion
	DemotionWindow               = 30 * time.Second  // Observation window for demotion
	StableRequiredSamples        = 3                 // Samples needed for stable state

	// Hysteresis to prevent oscillation (Trigger 12)
	HysteresisWindow             = 60 * time.Second
	MaxStateChangesInWindow      = 5
)

// PathRole defines the role of a path in multipath
type PathRole int

const (
	PathRolePrimary PathRole = iota   // Active, primary path
	PathRoleSecondary                 // Active, secondary path (backup)
	PathRoleStandby                   // Inactive, ready for promotion
	PathRoleDemoted                   // Demoted due to poor performance
)

func (pr PathRole) String() string {
	switch pr {
	case PathRolePrimary:
		return "Primary"
	case PathRoleSecondary:
		return "Secondary"
	case PathRoleStandby:
		return "Standby"
	case PathRoleDemoted:
		return "Demoted"
	default:
		return "Unknown"
	}
}

// MultipathMode defines the multipath operation mode
type MultipathMode int

const (
	ModeSinglePath MultipathMode = iota // Single path (healthy conditions)
	ModeDualPath                         // Dual path (mild degradation)
	ModeMultiPath                        // Multi path (severe degradation)
)

func (mm MultipathMode) String() string {
	switch mm {
	case ModeSinglePath:
		return "SinglePath"
	case ModeDualPath:
		return "DualPath"
	case ModeMultiPath:
		return "MultiPath"
	default:
		return "Unknown"
	}
}

// ActivePathState tracks path performance and role
type ActivePathState struct {
	Path      *Path
	Role      PathRole
	Metrics   *EnhancedPathMetrics
	Score     float64

	// State tracking
	LastStateChange     time.Time
	StateChanges        []time.Time // Recent state changes for hysteresis
	ObservationSamples  int         // Samples in current observation window
}

// MultipathActivator manages multipath activation decisions
type MultipathActivator struct {
	mu sync.RWMutex

	pathCache  *EnhancedPathCache
	logger     *zap.Logger

	// Current multipath mode
	mode       MultipathMode
	activePaths map[PathID]*ActivePathState
	standbyPaths map[PathID]*ActivePathState

	// Statistics
	activations   int
	deactivations int
	promotions    int
	demotions     int
	metricsMu     sync.RWMutex
}

// NewMultipathActivator creates a new multipath activator
func NewMultipathActivator(pathCache *EnhancedPathCache, logger *zap.Logger) *MultipathActivator {
	return &MultipathActivator{
		pathCache:    pathCache,
		logger:       logger,
		mode:         ModeSinglePath,
		activePaths:  make(map[PathID]*ActivePathState),
		standbyPaths: make(map[PathID]*ActivePathState),
	}
}

// EvaluateActivation evaluates whether to activate multipath
// Returns true if multipath should be activated, along with recommended mode
func (ma *MultipathActivator) EvaluateActivation(exitNode crypto.NodeID) (bool, MultipathMode) {
	ma.mu.RLock()
	defer ma.mu.RUnlock()

	// Get top paths from cache
	paths := ma.pathCache.GetTopPathsEnhanced(exitNode, 5)
	if len(paths) < 2 {
		return false, ModeSinglePath // Need at least 2 paths
	}

	primary := paths[0]
	secondary := paths[1]

	// Check activation triggers (Phase 1 Week 4)

	// Trigger 1: Primary RTT >100ms AND secondary <80ms
	if primary.Metrics.RTT_EWMA > PrimaryRTTThreshold &&
	   secondary.Metrics.RTT_EWMA < SecondaryRTTAdvantage {
		ma.logger.Info("multipath activation: primary degraded RTT",
			zap.Duration("primary_rtt", primary.Metrics.RTT_EWMA),
			zap.Duration("secondary_rtt", secondary.Metrics.RTT_EWMA),
		)
		return true, ModeDualPath
	}

	// Trigger 2: Primary loss >1%
	if primary.Metrics.Loss > PrimaryLossThreshold {
		ma.logger.Info("multipath activation: primary loss detected",
			zap.Float64("primary_loss", primary.Metrics.Loss),
		)
		return true, ModeDualPath
	}

	// Trigger 5: All paths degraded (Layer 1+ degradation)
	allDegraded := true
	severeCount := 0
	for _, p := range paths {
		if p.Metrics.RTT_EWMA <= LayerRTTThreshold && p.Metrics.Loss <= LayerLossThreshold {
			allDegraded = false
		}
		if p.Metrics.RTT_EWMA > LayerRTTThreshold || p.Metrics.Loss > LayerLossThreshold {
			severeCount++
		}
	}

	if allDegraded {
		ma.logger.Warn("multipath activation: all paths degraded",
			zap.Int("degraded_count", len(paths)),
		)
		return true, ModeMultiPath
	}

	if severeCount >= 2 {
		ma.logger.Info("multipath activation: multiple paths degraded",
			zap.Int("severe_count", severeCount),
		)
		return true, ModeDualPath
	}

	return false, ModeSinglePath
}

// ActivateMultipath activates multipath mode
func (ma *MultipathActivator) ActivateMultipath(exitNode crypto.NodeID, mode MultipathMode) error {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	if ma.mode == mode {
		return nil // Already in target mode
	}

	ma.logger.Info("activating multipath",
		zap.String("old_mode", ma.mode.String()),
		zap.String("new_mode", mode.String()),
	)

	// Get paths from cache
	pathCount := 2
	if mode == ModeMultiPath {
		pathCount = 5
	}

	paths := ma.pathCache.GetTopPathsEnhanced(exitNode, pathCount)
	if len(paths) == 0 {
		return ErrNoPathsFound
	}

	// Assign roles
	ma.activePaths = make(map[PathID]*ActivePathState)
	ma.standbyPaths = make(map[PathID]*ActivePathState)

	for i, p := range paths {
		state := &ActivePathState{
			Path:            p.Path,
			Metrics:         p.Metrics,
			Score:           p.Score,
			LastStateChange: time.Now(),
			StateChanges:    []time.Time{time.Now()},
		}

		if i == 0 {
			state.Role = PathRolePrimary
			ma.activePaths[p.Path.ID] = state
		} else if i == 1 && (mode == ModeDualPath || mode == ModeMultiPath) {
			state.Role = PathRoleSecondary
			ma.activePaths[p.Path.ID] = state
		} else if mode == ModeMultiPath && i < pathCount {
			state.Role = PathRoleSecondary
			ma.activePaths[p.Path.ID] = state
		} else {
			state.Role = PathRoleStandby
			ma.standbyPaths[p.Path.ID] = state
		}
	}

	ma.mode = mode
	ma.metricsMu.Lock()
	ma.activations++
	ma.metricsMu.Unlock()

	return nil
}

// DeactivateMultipath deactivates multipath (return to single path)
func (ma *MultipathActivator) DeactivateMultipath() {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	if ma.mode == ModeSinglePath {
		return // Already single path
	}

	ma.logger.Info("deactivating multipath",
		zap.String("old_mode", ma.mode.String()),
	)

	// Keep only primary path
	newActivePaths := make(map[PathID]*ActivePathState)
	for _, state := range ma.activePaths {
		if state.Role == PathRolePrimary {
			newActivePaths[state.Path.ID] = state
		} else {
			// Demote to standby
			state.Role = PathRoleStandby
			state.LastStateChange = time.Now()
			ma.standbyPaths[state.Path.ID] = state
		}
	}

	ma.activePaths = newActivePaths
	ma.mode = ModeSinglePath

	ma.metricsMu.Lock()
	ma.deactivations++
	ma.metricsMu.Unlock()
}

// PromotePath promotes a standby path to active (secondary or primary)
func (ma *MultipathActivator) PromotePath(pathID PathID, newRole PathRole) error {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	state, exists := ma.standbyPaths[pathID]
	if !exists {
		// Check if already active
		if _, active := ma.activePaths[pathID]; active {
			return nil // Already active
		}
		return ErrNoPathsFound
	}

	// Check hysteresis (Trigger 12)
	if ma.shouldApplyHysteresis(state) {
		ma.logger.Debug("promotion blocked by hysteresis",
			zap.String("path_id", pathID.String()),
		)
		return nil
	}

	ma.logger.Info("promoting path",
		zap.String("path_id", pathID.String()),
		zap.String("old_role", state.Role.String()),
		zap.String("new_role", newRole.String()),
	)

	state.Role = newRole
	state.LastStateChange = time.Now()
	state.StateChanges = append(state.StateChanges, time.Now())

	// Move to active
	delete(ma.standbyPaths, pathID)
	ma.activePaths[pathID] = state

	ma.metricsMu.Lock()
	ma.promotions++
	ma.metricsMu.Unlock()

	return nil
}

// DemotePath demotes an active path to standby
func (ma *MultipathActivator) DemotePath(pathID PathID) error {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	state, exists := ma.activePaths[pathID]
	if !exists {
		return ErrNoPathsFound
	}

	// Cannot demote primary if it's the only active path
	if state.Role == PathRolePrimary && len(ma.activePaths) == 1 {
		ma.logger.Warn("cannot demote primary: no backup available")
		return nil
	}

	ma.logger.Info("demoting path",
		zap.String("path_id", pathID.String()),
		zap.String("role", state.Role.String()),
	)

	oldRole := state.Role
	state.Role = PathRoleDemoted
	state.LastStateChange = time.Now()
	state.StateChanges = append(state.StateChanges, time.Now())

	// If demoting primary, promote best secondary
	if oldRole == PathRolePrimary {
		ma.promoteNewPrimaryLocked()
	}

	// Move to standby
	delete(ma.activePaths, pathID)
	ma.standbyPaths[pathID] = state

	ma.metricsMu.Lock()
	ma.demotions++
	ma.metricsMu.Unlock()

	return nil
}

// promoteNewPrimaryLocked promotes the best secondary to primary (must hold lock)
func (ma *MultipathActivator) promoteNewPrimaryLocked() {
	var bestPath *ActivePathState
	var bestScore float64

	for _, state := range ma.activePaths {
		if state.Role == PathRoleSecondary {
			if bestPath == nil || state.Score > bestScore {
				bestPath = state
				bestScore = state.Score
			}
		}
	}

	if bestPath != nil {
		ma.logger.Info("promoting secondary to primary",
			zap.String("path_id", bestPath.Path.ID.String()),
		)
		bestPath.Role = PathRolePrimary
		bestPath.LastStateChange = time.Now()
	}
}

// shouldApplyHysteresis checks if hysteresis should prevent state change
func (ma *MultipathActivator) shouldApplyHysteresis(state *ActivePathState) bool {
	// Clean old state changes outside window
	now := time.Now()
	recentChanges := make([]time.Time, 0)
	for _, t := range state.StateChanges {
		if now.Sub(t) < HysteresisWindow {
			recentChanges = append(recentChanges, t)
		}
	}
	state.StateChanges = recentChanges

	// Apply hysteresis if too many recent changes
	return len(recentChanges) >= MaxStateChangesInWindow
}

// GetActivePaths returns currently active paths
func (ma *MultipathActivator) GetActivePaths() []*ActivePathState {
	ma.mu.RLock()
	defer ma.mu.RUnlock()

	paths := make([]*ActivePathState, 0, len(ma.activePaths))
	for _, state := range ma.activePaths {
		paths = append(paths, state)
	}
	return paths
}

// GetMode returns current multipath mode
func (ma *MultipathActivator) GetMode() MultipathMode {
	ma.mu.RLock()
	defer ma.mu.RUnlock()
	return ma.mode
}

// GetStats returns activation statistics
func (ma *MultipathActivator) GetStats() map[string]interface{} {
	ma.mu.RLock()
	ma.metricsMu.RLock()
	defer ma.mu.RUnlock()
	defer ma.metricsMu.RUnlock()

	return map[string]interface{}{
		"mode":            ma.mode.String(),
		"active_paths":    len(ma.activePaths),
		"standby_paths":   len(ma.standbyPaths),
		"activations":     ma.activations,
		"deactivations":   ma.deactivations,
		"promotions":      ma.promotions,
		"demotions":       ma.demotions,
	}
}
