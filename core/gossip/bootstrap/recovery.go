package bootstrap

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// Recovery state constants
const (
	// Recovery state thresholds
	DefaultTargetDegree       = 8
	DegradedThreshold         = 0.5  // neighbor_count < target * 0.5
	HealthyThreshold          = 1.0  // neighbor_count >= target
	DegradedTimeThreshold     = 30 * time.Second
	StabilityWindowDuration   = 20 * time.Second
	NoBootstrapSuccessTimeout = 2 * time.Minute

	// Recovery budgets
	MaxBootstrapRequestsPerMinute = 6
	MaxConcurrentDials            = 5
	MaxDialsPerSecond             = 2
	MaxNeighborReplacementPercent = 25 // max 25% per cycle

	// Backoff parameters
	RecoveryBackoffBase = 10 * time.Second
	RecoveryBackoffMax  = 5 * time.Minute
	RecoveryJitter      = 0.3 // ±30%

	// Candidate selection
	MaxCandidatesPerCycle      = 10
	MaxCandidatesPerResponder  = 10
)

// RecoveryState represents the recovery state of a node
type RecoveryState int

const (
	StateHealthy RecoveryState = iota
	StateDegraded
	StateRecovering
)

func (s RecoveryState) String() string {
	switch s {
	case StateHealthy:
		return "HEALTHY"
	case StateDegraded:
		return "DEGRADED"
	case StateRecovering:
		return "RECOVERING"
	default:
		return "UNKNOWN"
	}
}

// RecoveryManager manages node recovery from partition/churn
type RecoveryManager struct {
	// Configuration
	localNodeID  gossip.NodeID
	targetDegree int

	// State
	state                  RecoveryState
	stateEnteredAt         time.Time
	belowThresholdSince    time.Time
	lastBootstrapSuccess   time.Time
	lastRecoveryAttempt    time.Time
	recoveryAttemptCount   int
	currentBackoff         time.Duration
	stabilityWindowStarted time.Time

	// Budgets (token buckets)
	bootstrapRequestBucket *tokenBucket
	dialRateBucket         *tokenBucket
	concurrentDials        int

	// Seed set
	seedSet *SeedSet

	// RNG for deterministic jitter
	rng *rand.Rand

	mu sync.Mutex
}

// tokenBucket implements a simple token bucket for rate limiting
type tokenBucket struct {
	capacity       int
	tokens         int
	refillRate     int           // tokens per second
	lastRefillTime time.Time
	mu             sync.Mutex
}

// newTokenBucket creates a new token bucket
func newTokenBucket(capacity, refillRate int) *tokenBucket {
	return &tokenBucket{
		capacity:       capacity,
		tokens:         capacity,
		refillRate:     refillRate,
		lastRefillTime: time.Now(),
	}
}

// consume attempts to consume n tokens, returns true if successful
func (tb *tokenBucket) consume(n int) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	// Refill tokens based on elapsed time
	now := time.Now()
	elapsed := now.Sub(tb.lastRefillTime)
	tokensToAdd := int(elapsed.Seconds() * float64(tb.refillRate))

	if tokensToAdd > 0 {
		tb.tokens += tokensToAdd
		if tb.tokens > tb.capacity {
			tb.tokens = tb.capacity
		}
		tb.lastRefillTime = now
	}

	// Try to consume
	if tb.tokens >= n {
		tb.tokens -= n
		return true
	}

	return false
}

// NewRecoveryManager creates a new recovery manager
func NewRecoveryManager(localNodeID gossip.NodeID, targetDegree int, seedSet *SeedSet) *RecoveryManager {
	if targetDegree <= 0 {
		targetDegree = DefaultTargetDegree
	}

	// Create deterministic RNG from NodeID
	seed := int64(0)
	for i := 0; i < 8 && i < len(localNodeID); i++ {
		seed = (seed << 8) | int64(localNodeID[i])
	}

	return &RecoveryManager{
		localNodeID:            localNodeID,
		targetDegree:           targetDegree,
		state:                  StateHealthy,
		stateEnteredAt:         time.Now(),
		lastBootstrapSuccess:   time.Now(),
		currentBackoff:         RecoveryBackoffBase,
		bootstrapRequestBucket: newTokenBucket(MaxBootstrapRequestsPerMinute, MaxBootstrapRequestsPerMinute/60),
		dialRateBucket:         newTokenBucket(MaxDialsPerSecond*10, MaxDialsPerSecond),
		seedSet:                seedSet,
		rng:                    rand.New(rand.NewSource(seed)),
	}
}

// UpdateNeighborCount updates the recovery state based on current neighbor count
func (rm *RecoveryManager) UpdateNeighborCount(neighborCount int) RecoveryState {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	now := time.Now()
	degradedThreshold := int(float64(rm.targetDegree) * DegradedThreshold)
	healthyThreshold := int(float64(rm.targetDegree) * HealthyThreshold)

	switch rm.state {
	case StateHealthy:
		if neighborCount < degradedThreshold {
			// Mark when we first fell below threshold
			if rm.belowThresholdSince.IsZero() {
				rm.belowThresholdSince = now
			}

			// Enter DEGRADED after threshold duration
			if now.Sub(rm.belowThresholdSince) >= DegradedTimeThreshold {
				rm.transitionTo(StateDegraded, now)
			}
		} else {
			// Reset threshold tracking if we recover quickly
			rm.belowThresholdSince = time.Time{}
		}

	case StateDegraded:
		if neighborCount >= healthyThreshold {
			// Start stability window
			if rm.stabilityWindowStarted.IsZero() {
				rm.stabilityWindowStarted = now
			}

			// Return to HEALTHY after stability window
			if now.Sub(rm.stabilityWindowStarted) >= StabilityWindowDuration {
				rm.transitionTo(StateHealthy, now)
			}
		} else {
			rm.stabilityWindowStarted = time.Time{}

			// Enter RECOVERING if degraded persists or no bootstrap success
			degradedDuration := now.Sub(rm.stateEnteredAt)
			timeSinceBootstrap := now.Sub(rm.lastBootstrapSuccess)

			if degradedDuration >= DegradedTimeThreshold || timeSinceBootstrap >= NoBootstrapSuccessTimeout {
				rm.transitionTo(StateRecovering, now)
			}
		}

	case StateRecovering:
		if neighborCount >= healthyThreshold {
			// Start stability window
			if rm.stabilityWindowStarted.IsZero() {
				rm.stabilityWindowStarted = now
			}

			// Return to HEALTHY after stability window
			if now.Sub(rm.stabilityWindowStarted) >= StabilityWindowDuration {
				rm.transitionTo(StateHealthy, now)
				rm.recoveryAttemptCount = 0
				rm.currentBackoff = RecoveryBackoffBase
			}
		} else {
			rm.stabilityWindowStarted = time.Time{}
		}
	}

	return rm.state
}

// transitionTo transitions to a new state
func (rm *RecoveryManager) transitionTo(newState RecoveryState, now time.Time) {
	rm.state = newState
	rm.stateEnteredAt = now
	rm.stabilityWindowStarted = time.Time{}
}

// GetState returns the current recovery state
func (rm *RecoveryManager) GetState() RecoveryState {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return rm.state
}

// ShouldAttemptRecovery checks if we should attempt recovery now
func (rm *RecoveryManager) ShouldAttemptRecovery() bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if rm.state != StateRecovering {
		return false
	}

	now := time.Now()
	timeSinceLastAttempt := now.Sub(rm.lastRecoveryAttempt)

	// Apply exponential backoff with jitter
	backoffWithJitter := rm.currentBackoff + rm.calculateJitter()

	return timeSinceLastAttempt >= backoffWithJitter
}

// calculateJitter returns a jitter value within ±30% of current backoff
func (rm *RecoveryManager) calculateJitter() time.Duration {
	jitterRange := float64(rm.currentBackoff) * RecoveryJitter
	jitter := (rm.rng.Float64()*2 - 1) * jitterRange // -jitterRange to +jitterRange
	return time.Duration(jitter)
}

// RecordRecoveryAttempt records that we attempted recovery
func (rm *RecoveryManager) RecordRecoveryAttempt(success bool) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	now := time.Now()
	rm.lastRecoveryAttempt = now
	rm.recoveryAttemptCount++

	if success {
		rm.lastBootstrapSuccess = now
		// Reset backoff on success
		rm.currentBackoff = RecoveryBackoffBase
		rm.recoveryAttemptCount = 0
	} else {
		// Increase backoff exponentially
		rm.currentBackoff = time.Duration(float64(rm.currentBackoff) * 2)
		if rm.currentBackoff > RecoveryBackoffMax {
			rm.currentBackoff = RecoveryBackoffMax
		}
	}
}

// CanSendBootstrapRequest checks if we have budget to send a bootstrap request
func (rm *RecoveryManager) CanSendBootstrapRequest() bool {
	return rm.bootstrapRequestBucket.consume(1)
}

// CanDial checks if we can dial a new peer (concurrency and rate limiting)
func (rm *RecoveryManager) CanDial() bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	// Check concurrent dials cap
	if rm.concurrentDials >= MaxConcurrentDials {
		return false
	}

	// Check rate limit
	if !rm.dialRateBucket.consume(1) {
		return false
	}

	return true
}

// RecordDialStart records that we started a dial
func (rm *RecoveryManager) RecordDialStart() {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.concurrentDials++
}

// RecordDialEnd records that a dial completed
func (rm *RecoveryManager) RecordDialEnd() {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.concurrentDials--
}

// SelectRecoveryCandidates selects up to N candidates for recovery dialing
func (rm *RecoveryManager) SelectRecoveryCandidates(
	allCandidates []PeerCandidate,
	currentNeighbors []gossip.NodeID,
	maxReplace int,
) ([]PeerCandidate, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	// Deduplicate candidates by NodeID
	seen := make(map[gossip.NodeID]bool)
	for _, neighbor := range currentNeighbors {
		seen[neighbor] = true
	}

	unique := make([]PeerCandidate, 0)
	for _, candidate := range allCandidates {
		if !seen[candidate.NodeID] {
			unique = append(unique, candidate)
			seen[candidate.NodeID] = true
		}
	}

	// Limit to MaxCandidatesPerCycle
	if len(unique) > MaxCandidatesPerCycle {
		// Shuffle for fairness
		rm.rng.Shuffle(len(unique), func(i, j int) {
			unique[i], unique[j] = unique[j], unique[i]
		})
		unique = unique[:MaxCandidatesPerCycle]
	}

	// Enforce max replacement limit (25% of target degree)
	maxAllowed := int(math.Ceil(float64(rm.targetDegree) * float64(MaxNeighborReplacementPercent) / 100.0))
	if maxReplace > 0 && maxReplace < maxAllowed {
		maxAllowed = maxReplace
	}

	if len(unique) > maxAllowed {
		unique = unique[:maxAllowed]
	}

	return unique, nil
}

// MergeCandidates merges bootstrap responses with bounds and deduplication
func MergeCandidates(responses []*BootstrapResponse) []PeerCandidate {
	// Track candidates by responder
	byResponder := make(map[gossip.NodeID][]PeerCandidate)

	for _, resp := range responses {
		// Cap candidates per responder
		candidates := resp.PeerCandidates
		if len(candidates) > MaxCandidatesPerResponder {
			candidates = candidates[:MaxCandidatesPerResponder]
		}
		byResponder[resp.ResponderID] = candidates
	}

	// Merge with deduplication
	seen := make(map[gossip.NodeID]bool)
	merged := make([]PeerCandidate, 0)

	for _, candidates := range byResponder {
		for _, candidate := range candidates {
			if !seen[candidate.NodeID] {
				merged = append(merged, candidate)
				seen[candidate.NodeID] = true
			}
		}
	}

	return merged
}

// GetStats returns recovery statistics
func (rm *RecoveryManager) GetStats() RecoveryStats {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	return RecoveryStats{
		State:                rm.state,
		StateEnteredAt:       rm.stateEnteredAt,
		RecoveryAttemptCount: rm.recoveryAttemptCount,
		CurrentBackoff:       rm.currentBackoff,
		LastBootstrapSuccess: rm.lastBootstrapSuccess,
		ConcurrentDials:      rm.concurrentDials,
	}
}

// RecoveryStats holds recovery statistics
type RecoveryStats struct {
	State                RecoveryState
	StateEnteredAt       time.Time
	RecoveryAttemptCount int
	CurrentBackoff       time.Duration
	LastBootstrapSuccess time.Time
	ConcurrentDials      int
}

// String returns human-readable representation
func (s RecoveryStats) String() string {
	return fmt.Sprintf("RecoveryStats{State: %s, Attempts: %d, Backoff: %s, ConcurrentDials: %d}",
		s.State, s.RecoveryAttemptCount, s.CurrentBackoff, s.ConcurrentDials)
}
