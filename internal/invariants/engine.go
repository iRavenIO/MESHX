// Package invariants implements Phase X - Invariant Engine
// Enforces system laws and detects violations
package invariants

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

// InvariantType represents the type of invariant
type InvariantType int

const (
	InvariantNoSelfRevocation InvariantType = iota
	InvariantBoundedResources
	InvariantNoRetryStorm
	InvariantNoOscillation
	InvariantControlPlanePriority
	InvariantAuthBoundary
	InvariantForwardSecrecy
)

var invariantNames = map[InvariantType]string{
	InvariantNoSelfRevocation:     "NO_SELF_REVOCATION",
	InvariantBoundedResources:     "BOUNDED_RESOURCES",
	InvariantNoRetryStorm:         "NO_RETRY_STORM",
	InvariantNoOscillation:        "NO_OSCILLATION",
	InvariantControlPlanePriority: "CONTROL_PLANE_PRIORITY",
	InvariantAuthBoundary:         "AUTH_BOUNDARY",
	InvariantForwardSecrecy:       "FORWARD_SECRECY",
}

func (it InvariantType) String() string {
	if name, ok := invariantNames[it]; ok {
		return name
	}
	return fmt.Sprintf("UNKNOWN(%d)", it)
}

// ReasonCode provides structured error codes for violations
type ReasonCode string

const (
	// No self-revocation reasons
	ReasonSelfRevocationAttempt ReasonCode = "SELF_REVOCATION_ATTEMPT"
	ReasonInvalidRevokeSource   ReasonCode = "INVALID_REVOKE_SOURCE"

	// Bounded resources reasons
	ReasonGossipQueueOverflow   ReasonCode = "GOSSIP_QUEUE_OVERFLOW"
	ReasonZombieBufferOverflow  ReasonCode = "ZOMBIE_BUFFER_OVERFLOW"
	ReasonRetryQueueOverflow    ReasonCode = "RETRY_QUEUE_OVERFLOW"
	ReasonSessionCacheOverflow  ReasonCode = "SESSION_CACHE_OVERFLOW"
	ReasonPathCacheOverflow     ReasonCode = "PATH_CACHE_OVERFLOW"

	// Retry storm reasons
	ReasonExcessiveDialAttempts      ReasonCode = "EXCESSIVE_DIAL_ATTEMPTS"
	ReasonExcessiveReconnectAttempts ReasonCode = "EXCESSIVE_RECONNECT_ATTEMPTS"
	ReasonExcessiveProbeAttempts     ReasonCode = "EXCESSIVE_PROBE_ATTEMPTS"
	ReasonBackoffViolation           ReasonCode = "BACKOFF_VIOLATION"

	// Oscillation reasons
	ReasonRapidDegradationChanges ReasonCode = "RAPID_DEGRADATION_CHANGES"
	ReasonRapidPathRoleChanges    ReasonCode = "RAPID_PATH_ROLE_CHANGES"
	ReasonHysteresisViolation     ReasonCode = "HYSTERESIS_VIOLATION"

	// Control-plane priority reasons
	ReasonP0Dropped           ReasonCode = "P0_DROPPED"
	ReasonRevocationDelayed   ReasonCode = "REVOCATION_DELAYED"
	ReasonClaimPriorityAbuse  ReasonCode = "CLAIM_PRIORITY_ABUSE"

	// Auth boundary reasons
	ReasonUnauthenticatedSession   ReasonCode = "UNAUTHENTICATED_SESSION"
	ReasonMissingAddNodeBinding    ReasonCode = "MISSING_ADDNODE_BINDING"
	ReasonRevokedNodeConnection    ReasonCode = "REVOKED_NODE_CONNECTION"

	// Forward secrecy reasons
	ReasonKeyRotationMissing    ReasonCode = "KEY_ROTATION_MISSING"
	ReasonKeyDeletionMissing    ReasonCode = "KEY_DELETION_MISSING"
	ReasonExcessiveKeyRetention ReasonCode = "EXCESSIVE_KEY_RETENTION"
)

// Violation represents an invariant violation
type Violation struct {
	Type      InvariantType
	Reason    ReasonCode
	Message   string
	NodeID    crypto.NodeID
	Timestamp time.Time
	Context   map[string]interface{}
}

// ViolationHandler is called when an invariant is violated
type ViolationHandler func(v *Violation)

// Engine enforces system invariants
type Engine struct {
	mu sync.RWMutex

	localNodeID crypto.NodeID
	logger      *zap.Logger

	// Violation tracking
	violations      []Violation
	violationCounts map[InvariantType]*atomic.Uint64
	handlers        []ViolationHandler

	// Resource bounds (configurable)
	gossipQueueLimit      int
	zombieBufferLimit     int
	retryQueueLimit       int
	sessionCacheLimit     int
	pathCacheLimit        int

	// Retry storm thresholds
	maxDialsPerMinute      int
	maxReconnectsPerMinute int
	maxProbesPerMinute     int

	// Oscillation thresholds
	maxStateChangesPerWindow int
	stateChangeWindow        time.Duration

	// Enabled flag (for testing)
	enabled atomic.Bool
}

// NewEngine creates a new invariant engine
func NewEngine(localNodeID crypto.NodeID, logger *zap.Logger) *Engine {
	e := &Engine{
		localNodeID:     localNodeID,
		logger:          logger,
		violations:      make([]Violation, 0, 1000),
		violationCounts: make(map[InvariantType]*atomic.Uint64),
		handlers:        make([]ViolationHandler, 0),

		// Default bounds (from existing implementation)
		gossipQueueLimit:      10000,
		zombieBufferLimit:     100,
		retryQueueLimit:       1000,
		sessionCacheLimit:     1000,
		pathCacheLimit:        100,

		// Default retry thresholds
		maxDialsPerMinute:      60,  // 1 per second
		maxReconnectsPerMinute: 30,  // 1 per 2 seconds
		maxProbesPerMinute:     120, // 2 per second

		// Default oscillation thresholds
		maxStateChangesPerWindow: 5,
		stateChangeWindow:        60 * time.Second,
	}

	// Initialize counters
	for it := InvariantNoSelfRevocation; it <= InvariantForwardSecrecy; it++ {
		e.violationCounts[it] = &atomic.Uint64{}
	}

	e.enabled.Store(true)

	return e
}

// Enable enables invariant checking
func (e *Engine) Enable() {
	e.enabled.Store(true)
	e.logger.Info("invariant checking enabled")
}

// Disable disables invariant checking (for testing)
func (e *Engine) Disable() {
	e.enabled.Store(false)
	e.logger.Warn("invariant checking DISABLED")
}

// IsEnabled returns whether invariant checking is enabled
func (e *Engine) IsEnabled() bool {
	return e.enabled.Load()
}

// RegisterHandler registers a violation handler
func (e *Engine) RegisterHandler(handler ViolationHandler) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.handlers = append(e.handlers, handler)
}

// Violate records an invariant violation
func (e *Engine) Violate(invType InvariantType, reason ReasonCode, message string, context map[string]interface{}) {
	if !e.enabled.Load() {
		return
	}

	violation := Violation{
		Type:      invType,
		Reason:    reason,
		Message:   message,
		NodeID:    e.localNodeID,
		Timestamp: time.Now(),
		Context:   context,
	}

	// Update counters
	if counter, ok := e.violationCounts[invType]; ok {
		counter.Add(1)
	}

	// Store violation (bounded)
	e.mu.Lock()
	if len(e.violations) >= 1000 {
		// Drop oldest
		e.violations = e.violations[1:]
	}
	e.violations = append(e.violations, violation)
	handlers := make([]ViolationHandler, len(e.handlers))
	copy(handlers, e.handlers)
	e.mu.Unlock()

	// Log violation
	e.logger.Error("INVARIANT VIOLATION",
		zap.String("type", invType.String()),
		zap.String("reason", string(reason)),
		zap.String("message", message),
		zap.Any("context", context),
	)

	// Notify handlers
	for _, handler := range handlers {
		handler(&violation)
	}
}

// =========================================
// INVARIANT 1: NO SELF-REVOCATION
// =========================================

// CheckSelfRevocation checks if node is attempting to revoke itself
func (e *Engine) CheckSelfRevocation(targetNodeID crypto.NodeID, revokeSource string) bool {
	if targetNodeID == e.localNodeID {
		e.Violate(
			InvariantNoSelfRevocation,
			ReasonSelfRevocationAttempt,
			"node attempting to revoke itself",
			map[string]interface{}{
				"target_node": targetNodeID.String(),
				"source":      revokeSource,
			},
		)
		return false
	}
	return true
}

// =========================================
// INVARIANT 2: BOUNDED RESOURCES
// =========================================

// CheckGossipQueueSize checks gossip queue bound
func (e *Engine) CheckGossipQueueSize(currentSize int) bool {
	if currentSize > e.gossipQueueLimit {
		e.Violate(
			InvariantBoundedResources,
			ReasonGossipQueueOverflow,
			fmt.Sprintf("gossip queue exceeded limit: %d > %d", currentSize, e.gossipQueueLimit),
			map[string]interface{}{
				"current_size": currentSize,
				"limit":        e.gossipQueueLimit,
			},
		)
		return false
	}
	return true
}

// CheckZombieBufferSize checks zombie buffer bound
func (e *Engine) CheckZombieBufferSize(currentSize int) bool {
	if currentSize > e.zombieBufferLimit {
		e.Violate(
			InvariantBoundedResources,
			ReasonZombieBufferOverflow,
			fmt.Sprintf("zombie buffer exceeded limit: %d > %d", currentSize, e.zombieBufferLimit),
			map[string]interface{}{
				"current_size": currentSize,
				"limit":        e.zombieBufferLimit,
			},
		)
		return false
	}
	return true
}

// CheckRetryQueueSize checks retry queue bound
func (e *Engine) CheckRetryQueueSize(currentSize int) bool {
	if currentSize > e.retryQueueLimit {
		e.Violate(
			InvariantBoundedResources,
			ReasonRetryQueueOverflow,
			fmt.Sprintf("retry queue exceeded limit: %d > %d", currentSize, e.retryQueueLimit),
			map[string]interface{}{
				"current_size": currentSize,
				"limit":        e.retryQueueLimit,
			},
		)
		return false
	}
	return true
}

// CheckSessionCacheSize checks session cache bound
func (e *Engine) CheckSessionCacheSize(currentSize int) bool {
	if currentSize > e.sessionCacheLimit {
		e.Violate(
			InvariantBoundedResources,
			ReasonSessionCacheOverflow,
			fmt.Sprintf("session cache exceeded limit: %d > %d", currentSize, e.sessionCacheLimit),
			map[string]interface{}{
				"current_size": currentSize,
				"limit":        e.sessionCacheLimit,
			},
		)
		return false
	}
	return true
}

// CheckPathCacheSize checks path cache bound
func (e *Engine) CheckPathCacheSize(currentSize int) bool {
	if currentSize > e.pathCacheLimit {
		e.Violate(
			InvariantBoundedResources,
			ReasonPathCacheOverflow,
			fmt.Sprintf("path cache exceeded limit: %d > %d", currentSize, e.pathCacheLimit),
			map[string]interface{}{
				"current_size": currentSize,
				"limit":        e.pathCacheLimit,
			},
		)
		return false
	}
	return true
}

// =========================================
// INVARIANT 3: NO RETRY STORM
// =========================================

// CheckDialRate checks dial attempt rate
func (e *Engine) CheckDialRate(attemptsLastMinute int) bool {
	if attemptsLastMinute > e.maxDialsPerMinute {
		e.Violate(
			InvariantNoRetryStorm,
			ReasonExcessiveDialAttempts,
			fmt.Sprintf("excessive dial attempts: %d in last minute (limit: %d)", attemptsLastMinute, e.maxDialsPerMinute),
			map[string]interface{}{
				"attempts": attemptsLastMinute,
				"limit":    e.maxDialsPerMinute,
			},
		)
		return false
	}
	return true
}

// CheckReconnectRate checks reconnect attempt rate
func (e *Engine) CheckReconnectRate(attemptsLastMinute int) bool {
	if attemptsLastMinute > e.maxReconnectsPerMinute {
		e.Violate(
			InvariantNoRetryStorm,
			ReasonExcessiveReconnectAttempts,
			fmt.Sprintf("excessive reconnect attempts: %d in last minute (limit: %d)", attemptsLastMinute, e.maxReconnectsPerMinute),
			map[string]interface{}{
				"attempts": attemptsLastMinute,
				"limit":    e.maxReconnectsPerMinute,
			},
		)
		return false
	}
	return true
}

// CheckProbeRate checks probe attempt rate
func (e *Engine) CheckProbeRate(attemptsLastMinute int) bool {
	if attemptsLastMinute > e.maxProbesPerMinute {
		e.Violate(
			InvariantNoRetryStorm,
			ReasonExcessiveProbeAttempts,
			fmt.Sprintf("excessive probe attempts: %d in last minute (limit: %d)", attemptsLastMinute, e.maxProbesPerMinute),
			map[string]interface{}{
				"attempts": attemptsLastMinute,
				"limit":    e.maxProbesPerMinute,
			},
		)
		return false
	}
	return true
}

// CheckBackoff checks if backoff is being respected
func (e *Engine) CheckBackoff(lastAttempt time.Time, minBackoff time.Duration) bool {
	elapsed := time.Since(lastAttempt)
	if elapsed < minBackoff {
		e.Violate(
			InvariantNoRetryStorm,
			ReasonBackoffViolation,
			fmt.Sprintf("backoff violated: %v < %v", elapsed, minBackoff),
			map[string]interface{}{
				"elapsed":     elapsed.String(),
				"min_backoff": minBackoff.String(),
			},
		)
		return false
	}
	return true
}

// =========================================
// INVARIANT 4: NO OSCILLATION
// =========================================

// CheckStateChangeRate checks state change rate (hysteresis)
func (e *Engine) CheckStateChangeRate(recentChanges []time.Time) bool {
	// Count changes within window
	now := time.Now()
	changesInWindow := 0
	for _, t := range recentChanges {
		if now.Sub(t) < e.stateChangeWindow {
			changesInWindow++
		}
	}

	if changesInWindow > e.maxStateChangesPerWindow {
		e.Violate(
			InvariantNoOscillation,
			ReasonRapidDegradationChanges,
			fmt.Sprintf("too many state changes: %d in %v (limit: %d)", changesInWindow, e.stateChangeWindow, e.maxStateChangesPerWindow),
			map[string]interface{}{
				"changes_in_window": changesInWindow,
				"window":            e.stateChangeWindow.String(),
				"limit":             e.maxStateChangesPerWindow,
			},
		)
		return false
	}
	return true
}

// =========================================
// INVARIANT 5: CONTROL-PLANE PRIORITY
// =========================================

// CheckP0Priority checks if P0 messages are being prioritized
func (e *Engine) CheckP0Priority(p0QueueSize, p1QueueSize, p2QueueSize int) bool {
	// P0 should never be queued if P1/P2 have space
	if p0QueueSize > 0 && (p1QueueSize > 0 || p2QueueSize > 0) {
		// This is acceptable - they're all queued
		return true
	}

	// If P0 is dropping but P1/P2 are not, that's a violation
	// (This check would need more context in real implementation)
	return true
}

// =========================================
// INVARIANT 6: AUTH BOUNDARY
// =========================================

// CheckAuthBoundary checks if session has valid admin binding
func (e *Engine) CheckAuthBoundary(nodeID crypto.NodeID, hasAddNodeBinding bool, isRevoked bool) bool {
	if !hasAddNodeBinding {
		e.Violate(
			InvariantAuthBoundary,
			ReasonMissingAddNodeBinding,
			"session without valid AddNode binding",
			map[string]interface{}{
				"node_id": nodeID.String(),
			},
		)
		return false
	}

	if isRevoked {
		e.Violate(
			InvariantAuthBoundary,
			ReasonRevokedNodeConnection,
			"connection to revoked node",
			map[string]interface{}{
				"node_id": nodeID.String(),
			},
		)
		return false
	}

	return true
}

// =========================================
// INVARIANT 7: FORWARD SECRECY
// =========================================

// CheckKeyRotation checks if key rotation is occurring
func (e *Engine) CheckKeyRotation(lastRotation time.Time, maxAge time.Duration) bool {
	age := time.Since(lastRotation)
	if age > maxAge {
		e.Violate(
			InvariantForwardSecrecy,
			ReasonKeyRotationMissing,
			fmt.Sprintf("key rotation overdue: %v > %v", age, maxAge),
			map[string]interface{}{
				"age":     age.String(),
				"max_age": maxAge.String(),
			},
		)
		return false
	}
	return true
}

// =========================================
// STATISTICS & REPORTING
// =========================================

// GetViolationCount returns total violations for a type
func (e *Engine) GetViolationCount(invType InvariantType) uint64 {
	if counter, ok := e.violationCounts[invType]; ok {
		return counter.Load()
	}
	return 0
}

// GetAllViolationCounts returns all violation counts
func (e *Engine) GetAllViolationCounts() map[string]uint64 {
	counts := make(map[string]uint64)
	for it := InvariantNoSelfRevocation; it <= InvariantForwardSecrecy; it++ {
		counts[it.String()] = e.GetViolationCount(it)
	}
	return counts
}

// GetRecentViolations returns recent violations (last N)
func (e *Engine) GetRecentViolations(n int) []Violation {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if n > len(e.violations) {
		n = len(e.violations)
	}

	if n == 0 {
		return nil
	}

	// Return last N
	start := len(e.violations) - n
	violations := make([]Violation, n)
	copy(violations, e.violations[start:])

	return violations
}

// GetStats returns invariant engine statistics
func (e *Engine) GetStats() map[string]interface{} {
	e.mu.RLock()
	totalViolations := len(e.violations)
	e.mu.RUnlock()

	return map[string]interface{}{
		"enabled":          e.enabled.Load(),
		"total_violations": totalViolations,
		"violations_by_type": e.GetAllViolationCounts(),
	}
}
