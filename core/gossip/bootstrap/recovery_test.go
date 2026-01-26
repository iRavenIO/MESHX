package bootstrap

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Recovery Tests
// ===========================

func TestNewRecoveryManager(t *testing.T) {
	var localID gossip.NodeID
	rand.Read(localID[:])

	seedSet := NewSeedSet([]SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}},
	})

	rm := NewRecoveryManager(localID, 8, seedSet)

	require.NotNil(t, rm)
	assert.Equal(t, 8, rm.targetDegree)
	assert.Equal(t, StateHealthy, rm.state)
}

func TestRecovery_EnterDegradedAfterThreshold(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Healthy initially
	assert.Equal(t, StateHealthy, rm.GetState())

	// Drop below threshold (8 * 0.5 = 4)
	state := rm.UpdateNeighborCount(3)
	assert.Equal(t, StateHealthy, state) // Still healthy initially

	// Wait for degraded threshold
	time.Sleep(31 * time.Second)
	state = rm.UpdateNeighborCount(3)
	assert.Equal(t, StateDegraded, state)
}

func TestRecovery_EnterRecoveringAfterPersistingDegraded(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Force to degraded
	rm.mu.Lock()
	rm.state = StateDegraded
	rm.stateEnteredAt = time.Now().Add(-35 * time.Second)
	rm.mu.Unlock()

	// Should enter recovering
	state := rm.UpdateNeighborCount(3)
	assert.Equal(t, StateRecovering, state)
}

func TestRecovery_BackoffIncreasesWithFailures(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Initial backoff
	rm.mu.Lock()
	initialBackoff := rm.currentBackoff
	rm.mu.Unlock()
	assert.Equal(t, RecoveryBackoffBase, initialBackoff)

	// Record failures
	rm.RecordRecoveryAttempt(false)
	rm.mu.Lock()
	backoff1 := rm.currentBackoff
	rm.mu.Unlock()
	assert.Greater(t, backoff1, initialBackoff)

	rm.RecordRecoveryAttempt(false)
	rm.mu.Lock()
	backoff2 := rm.currentBackoff
	rm.mu.Unlock()
	assert.Greater(t, backoff2, backoff1)

	// Should not exceed max
	for i := 0; i < 10; i++ {
		rm.RecordRecoveryAttempt(false)
	}
	rm.mu.Lock()
	finalBackoff := rm.currentBackoff
	rm.mu.Unlock()
	assert.LessOrEqual(t, finalBackoff, RecoveryBackoffMax)
}

func TestRecovery_JitterWithinBounds(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Calculate jitter multiple times
	jitters := make([]time.Duration, 100)
	for i := 0; i < 100; i++ {
		rm.mu.Lock()
		jitter := rm.calculateJitter()
		rm.mu.Unlock()
		jitters[i] = jitter
	}

	// Verify all jitters within ±30%
	maxJitter := time.Duration(float64(RecoveryBackoffBase) * RecoveryJitter)
	for _, jitter := range jitters {
		absJitter := jitter
		if absJitter < 0 {
			absJitter = -absJitter
		}
		assert.LessOrEqual(t, absJitter, maxJitter)
	}
}

func TestRecovery_ThrottleBootstrapRequests(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Should allow up to MaxBootstrapRequestsPerMinute
	allowed := 0
	for i := 0; i < MaxBootstrapRequestsPerMinute+10; i++ {
		if rm.CanSendBootstrapRequest() {
			allowed++
		}
	}

	// Should be capped
	assert.LessOrEqual(t, allowed, MaxBootstrapRequestsPerMinute)
}

func TestRecovery_DialConcurrencyCap(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Record multiple dial starts
	for i := 0; i < MaxConcurrentDials; i++ {
		assert.True(t, rm.CanDial())
		rm.RecordDialStart()
	}

	// Should be capped now
	assert.False(t, rm.CanDial())

	// End one dial
	rm.RecordDialEnd()

	// Should allow again
	assert.True(t, rm.CanDial())
}

func TestRecovery_NoNeighborReplacementStorm(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Create many candidates
	candidates := make([]PeerCandidate, 100)
	for i := 0; i < 100; i++ {
		var nodeID gossip.NodeID
		nodeID[0] = byte(i)
		candidates[i] = PeerCandidate{
			NodeID:    nodeID,
			Endpoints: []string{"ep"},
		}
	}

	// Current neighbors (empty)
	currentNeighbors := []gossip.NodeID{}

	// Select candidates
	selected, err := rm.SelectRecoveryCandidates(candidates, currentNeighbors, 0)
	require.NoError(t, err)

	// Should be limited to 25% of target degree
	maxAllowed := int(float64(rm.targetDegree) * 0.25)
	assert.LessOrEqual(t, len(selected), maxAllowed)
}

func TestRecovery_ExitRecoveringToHealthyWithStabilityWindow(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Force to recovering
	rm.mu.Lock()
	rm.state = StateRecovering
	rm.stateEnteredAt = time.Now()
	rm.mu.Unlock()

	// Reach healthy threshold
	state := rm.UpdateNeighborCount(8)
	assert.Equal(t, StateRecovering, state) // Still recovering initially

	// Wait for stability window
	time.Sleep(21 * time.Second)
	state = rm.UpdateNeighborCount(8)
	assert.Equal(t, StateHealthy, state)
}

func TestRecovery_NoOscillation(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Force to degraded
	rm.mu.Lock()
	rm.state = StateDegraded
	rm.stateEnteredAt = time.Now().Add(-35 * time.Second)
	rm.mu.Unlock()

	// Enter recovering
	state := rm.UpdateNeighborCount(3)
	assert.Equal(t, StateRecovering, state)

	// Briefly go above threshold
	state = rm.UpdateNeighborCount(8)
	assert.Equal(t, StateRecovering, state) // Should stay recovering (stability window not met)

	// Drop again
	state = rm.UpdateNeighborCount(3)
	assert.Equal(t, StateRecovering, state) // Should still be recovering

	// No oscillation to degraded
	assert.Equal(t, StateRecovering, rm.GetState())
}

func TestRecovery_ShouldAttemptRecovery(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Not in recovering state
	assert.False(t, rm.ShouldAttemptRecovery())

	// Enter recovering
	rm.mu.Lock()
	rm.state = StateRecovering
	rm.lastRecoveryAttempt = time.Time{} // Never attempted
	rm.mu.Unlock()

	// Should attempt
	assert.True(t, rm.ShouldAttemptRecovery())

	// Record attempt
	rm.RecordRecoveryAttempt(false)

	// Should not attempt immediately (backoff)
	assert.False(t, rm.ShouldAttemptRecovery())
}

func TestRecovery_RecordRecoveryAttempt_Success(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Record failure (increase backoff)
	rm.RecordRecoveryAttempt(false)
	rm.mu.Lock()
	backoffAfterFailure := rm.currentBackoff
	rm.mu.Unlock()
	assert.Greater(t, backoffAfterFailure, RecoveryBackoffBase)

	// Record success (reset backoff)
	rm.RecordRecoveryAttempt(true)
	rm.mu.Lock()
	backoffAfterSuccess := rm.currentBackoff
	attemptCount := rm.recoveryAttemptCount
	rm.mu.Unlock()

	assert.Equal(t, RecoveryBackoffBase, backoffAfterSuccess)
	assert.Equal(t, 0, attemptCount)
}

func TestRecovery_SelectRecoveryCandidates_Deduplication(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	// Current neighbors
	currentNeighbors := []gossip.NodeID{{1}, {2}, {3}}

	// Candidates (including some duplicates)
	candidates := []PeerCandidate{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}, // Duplicate
		{NodeID: gossip.NodeID{4}, Endpoints: []string{"ep4"}},
		{NodeID: gossip.NodeID{5}, Endpoints: []string{"ep5"}},
	}

	selected, err := rm.SelectRecoveryCandidates(candidates, currentNeighbors, 0)
	require.NoError(t, err)

	// Should exclude duplicates
	assert.Equal(t, 2, len(selected))
	for _, candidate := range selected {
		assert.NotEqual(t, gossip.NodeID{1}, candidate.NodeID)
	}
}

func TestMergeCandidates_CapsPerResponder(t *testing.T) {
	// Create responses with many candidates
	resp1 := &BootstrapResponse{
		ResponderID:    gossip.NodeID{1},
		PeerCandidates: make([]PeerCandidate, MaxCandidatesPerResponder+5),
	}
	for i := range resp1.PeerCandidates {
		resp1.PeerCandidates[i] = PeerCandidate{NodeID: gossip.NodeID{byte(i)}}
	}

	merged := MergeCandidates([]*BootstrapResponse{resp1})

	// Should be capped
	assert.LessOrEqual(t, len(merged), MaxCandidatesPerResponder)
}

func TestMergeCandidates_Deduplication(t *testing.T) {
	// Create responses with overlapping candidates
	resp1 := &BootstrapResponse{
		ResponderID: gossip.NodeID{1},
		PeerCandidates: []PeerCandidate{
			{NodeID: gossip.NodeID{1}},
			{NodeID: gossip.NodeID{2}},
		},
	}

	resp2 := &BootstrapResponse{
		ResponderID: gossip.NodeID{2},
		PeerCandidates: []PeerCandidate{
			{NodeID: gossip.NodeID{2}}, // Duplicate
			{NodeID: gossip.NodeID{3}},
		},
	}

	merged := MergeCandidates([]*BootstrapResponse{resp1, resp2})

	// Should deduplicate
	assert.Equal(t, 3, len(merged))

	// Verify uniqueness
	seen := make(map[gossip.NodeID]bool)
	for _, candidate := range merged {
		assert.False(t, seen[candidate.NodeID])
		seen[candidate.NodeID] = true
	}
}

func TestRecovery_GetStats(t *testing.T) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	stats := rm.GetStats()

	assert.Equal(t, StateHealthy, stats.State)
	assert.Equal(t, 0, stats.RecoveryAttemptCount)
	assert.Equal(t, RecoveryBackoffBase, stats.CurrentBackoff)
}

func TestRecoveryState_String(t *testing.T) {
	assert.Equal(t, "HEALTHY", StateHealthy.String())
	assert.Equal(t, "DEGRADED", StateDegraded.String())
	assert.Equal(t, "RECOVERING", StateRecovering.String())
}

func TestTokenBucket_Consume(t *testing.T) {
	bucket := newTokenBucket(10, 1)

	// Should allow consuming within capacity
	assert.True(t, bucket.consume(5))
	assert.True(t, bucket.consume(5))

	// Should deny when empty
	assert.False(t, bucket.consume(1))

	// Wait for refill
	time.Sleep(2 * time.Second)

	// Should allow again after refill
	assert.True(t, bucket.consume(1))
}

// Integration-style test: full recovery cycle
func TestRecovery_IntegrationFullCycle(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	var localID gossip.NodeID
	rand.Read(localID[:])

	seedSet := NewSeedSet([]SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"quic://10.0.0.1:8000"}, Region: "us-east", ASN: "AS15169"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"quic://10.0.0.2:8000"}, Region: "eu-west", ASN: "AS13335"},
		{NodeID: gossip.NodeID{3}, Endpoints: []string{"quic://10.0.0.3:8000"}, Region: "ap-south", ASN: "AS8075"},
	})

	rm := NewRecoveryManager(localID, 8, seedSet)

	// Start healthy with 8 neighbors
	state := rm.UpdateNeighborCount(8)
	assert.Equal(t, StateHealthy, state)

	// Drop to 2 neighbors
	state = rm.UpdateNeighborCount(2)
	assert.Equal(t, StateHealthy, state) // Still healthy initially

	// Wait for degraded threshold
	time.Sleep(31 * time.Second)
	state = rm.UpdateNeighborCount(2)
	assert.Equal(t, StateDegraded, state)

	// Wait for recovering transition
	time.Sleep(31 * time.Second)
	state = rm.UpdateNeighborCount(2)
	assert.Equal(t, StateRecovering, state)

	// Simulate recovery attempts (with budgets)
	attempts := 0
	for attempts < 3 && rm.CanSendBootstrapRequest() {
		attempts++
		// Would send bootstrap request here
	}
	assert.Greater(t, attempts, 0)
	assert.LessOrEqual(t, attempts, MaxBootstrapRequestsPerMinute)

	// Simulate successful recovery (neighbors increase)
	state = rm.UpdateNeighborCount(8)
	assert.Equal(t, StateRecovering, state) // Still recovering (stability window)

	// Wait for stability window
	time.Sleep(21 * time.Second)
	state = rm.UpdateNeighborCount(8)
	assert.Equal(t, StateHealthy, state)

	// Verify backoff was reset
	stats := rm.GetStats()
	assert.Equal(t, RecoveryBackoffBase, stats.CurrentBackoff)
}

func BenchmarkRecovery_UpdateNeighborCount(b *testing.B) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rm.UpdateNeighborCount(5)
	}
}

func BenchmarkRecovery_SelectRecoveryCandidates(b *testing.B) {
	var localID gossip.NodeID
	seedSet := NewSeedSet([]SeedDescriptor{{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}}})
	rm := NewRecoveryManager(localID, 8, seedSet)

	candidates := make([]PeerCandidate, 100)
	for i := 0; i < 100; i++ {
		candidates[i] = PeerCandidate{NodeID: gossip.NodeID{byte(i)}}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rm.SelectRecoveryCandidates(candidates, nil, 0)
	}
}
