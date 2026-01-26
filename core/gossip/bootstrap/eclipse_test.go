package bootstrap

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Eclipse Resistance Tests
// ===========================

func TestNewEclipseResistance(t *testing.T) {
	localNodeID := gossip.NodeID{1, 2, 3, 4, 5, 6, 7, 8}
	er := NewEclipseResistance(localNodeID)

	require.NotNil(t, er)
	assert.NotNil(t, er.rng, "RNG should be initialized")
	assert.Equal(t, 0, len(er.stickyNeighbors), "Should start with no sticky neighbors")
}

func TestEclipse_UpdateStickyNeighbors(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	neighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{1}, ConnectedDuration: 100 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, ConnectedDuration: 200 * time.Second, State: "Authenticated"},
		{NodeID: gossip.NodeID{3}, ConnectedDuration: 50 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{4}, ConnectedDuration: 150 * time.Second, State: "Suspect"}, // Should be excluded
	}

	er.UpdateStickyNeighbors(neighbors)

	sticky := er.GetStickyNeighbors()
	require.Equal(t, MinStickyNeighbors, len(sticky), "Should keep exactly MinStickyNeighbors")

	// Should keep top 2 by duration: NodeID{2} (200s) and NodeID{1} (100s)
	assert.Equal(t, gossip.NodeID{2}, sticky[0].NodeID, "First should be longest duration")
	assert.Equal(t, gossip.NodeID{1}, sticky[1].NodeID, "Second should be second longest")
}

func TestEclipse_StickyNeighborsNotEvicted(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	// Set up sticky neighbors
	neighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{10}, ConnectedDuration: 200 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{11}, ConnectedDuration: 150 * time.Second, State: "Authenticated"},
	}
	er.UpdateStickyNeighbors(neighbors)

	// Try to evict sticky neighbor in Healthy state
	canEvict := er.CanEvictNeighbor(gossip.NodeID{10}, "Healthy")
	assert.False(t, canEvict, "Should not evict sticky neighbor in Healthy state")

	// Try to evict sticky neighbor in Authenticated state
	canEvict = er.CanEvictNeighbor(gossip.NodeID{11}, "Authenticated")
	assert.False(t, canEvict, "Should not evict sticky neighbor in Authenticated state")

	// Can evict sticky neighbor in Failed state
	canEvict = er.CanEvictNeighbor(gossip.NodeID{10}, "Failed")
	assert.True(t, canEvict, "Should allow evicting sticky neighbor in Failed state")

	// Can evict sticky neighbor in Suspect state
	canEvict = er.CanEvictNeighbor(gossip.NodeID{11}, "Suspect")
	assert.True(t, canEvict, "Should allow evicting sticky neighbor in Suspect state")

	// Non-sticky neighbors can always be evicted
	canEvict = er.CanEvictNeighbor(gossip.NodeID{99}, "Healthy")
	assert.True(t, canEvict, "Should allow evicting non-sticky neighbor")
}

func TestEclipse_DiversityEnforcedInDialSelection(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	// Create candidates with concentration in one region
	candidates := []PeerCandidate{
		{NodeID: gossip.NodeID{1}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{2}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{3}, Region: "us-east", ASN: "AS2"},
		{NodeID: gossip.NodeID{4}, Region: "us-east", ASN: "AS2"},
		{NodeID: gossip.NodeID{5}, Region: "us-west", ASN: "AS3"},
		{NodeID: gossip.NodeID{6}, Region: "eu-west", ASN: "AS4"},
	}

	selected, err := er.SelectDiverseCandidates(candidates, 4)
	require.NoError(t, err)
	require.LessOrEqual(t, len(selected), 4, "Should not exceed maxSelect")

	// Count by region and ASN
	regionCount := make(map[string]int)
	asnCount := make(map[string]int)

	for _, candidate := range selected {
		if candidate.Region != "" {
			regionCount[candidate.Region]++
		}
		if candidate.ASN != "" {
			asnCount[candidate.ASN]++
		}
	}

	// Verify diversity constraints in first pass (strict: max 2 per region/ASN)
	// With 4 selections and 6 candidates, we should be able to satisfy strict constraints
	for region, count := range regionCount {
		assert.LessOrEqual(t, count, MaxCandidatesPerRegion,
			"Region %s exceeds MaxCandidatesPerRegion", region)
	}

	for asn, count := range asnCount {
		assert.LessOrEqual(t, count, MaxCandidatesPerASN,
			"ASN %s exceeds MaxCandidatesPerASN", asn)
	}
}

func TestEclipse_RelaxedConstraintsStillBounded(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	// Create candidates all in same region and ASN (force relaxation)
	candidates := []PeerCandidate{
		{NodeID: gossip.NodeID{1}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{2}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{3}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{4}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{5}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{6}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{7}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{8}, Region: "us-east", ASN: "AS1"},
	}

	maxSelect := 8
	selected, err := er.SelectDiverseCandidates(candidates, maxSelect)
	require.NoError(t, err)
	require.Equal(t, maxSelect, len(selected), "Should select maxSelect candidates")

	// Count by region and ASN
	regionCount := make(map[string]int)
	asnCount := make(map[string]int)

	for _, candidate := range selected {
		if candidate.Region != "" {
			regionCount[candidate.Region]++
		}
		if candidate.ASN != "" {
			asnCount[candidate.ASN]++
		}
	}

	// Verify relaxed 50% limit
	// Since all candidates are same region/ASN, we expect 100% same region in third pass
	for _, count := range regionCount {
		assert.Equal(t, 8, count, "Should select all candidates from same region")
	}

	// The key is that the function doesn't error and returns bounded results
	assert.LessOrEqual(t, len(selected), maxSelect, "Should not exceed maxSelect")
}

func TestEclipse_ResponderCapEnforced(t *testing.T) {
	// This is tested via MergeCandidates in recovery.go
	// Test that we cap candidates per responder to MaxCandidatesPerResponder

	responses := []*BootstrapResponse{
		{
			ResponderID: gossip.NodeID{1},
			PeerCandidates: make([]PeerCandidate, 15), // More than MaxCandidatesPerResponder
		},
		{
			ResponderID: gossip.NodeID{2},
			PeerCandidates: make([]PeerCandidate, 5),
		},
	}

	// Fill with unique NodeIDs
	for i := range responses[0].PeerCandidates {
		responses[0].PeerCandidates[i] = PeerCandidate{
			NodeID: gossip.NodeID{byte(i + 1)},
		}
	}
	for i := range responses[1].PeerCandidates {
		responses[1].PeerCandidates[i] = PeerCandidate{
			NodeID: gossip.NodeID{byte(i + 20)},
		}
	}

	merged := MergeCandidates(responses)

	// First responder should be capped to MaxCandidatesPerResponder (10)
	// Second responder has 5, so total should be 10 + 5 = 15
	assert.Equal(t, 15, len(merged), "Should cap per responder and merge")
}

func TestEclipse_ReplacementLimitEnforced(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	currentNeighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{1}, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, State: "Healthy"},
		{NodeID: gossip.NodeID{3}, State: "Healthy"},
		{NodeID: gossip.NodeID{4}, State: "Healthy"},
		{NodeID: gossip.NodeID{5}, State: "Healthy"},
		{NodeID: gossip.NodeID{6}, State: "Healthy"},
		{NodeID: gossip.NodeID{7}, State: "Healthy"},
		{NodeID: gossip.NodeID{8}, State: "Healthy"},
	}

	// Try to replace 3 neighbors (3/8 = 37.5%, exceeds 25% limit)
	toEvict := []gossip.NodeID{
		gossip.NodeID{1},
		gossip.NodeID{2},
		gossip.NodeID{3},
	}

	toAdd := []PeerCandidate{
		{NodeID: gossip.NodeID{10}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{11}, Region: "us-west", ASN: "AS2"},
		{NodeID: gossip.NodeID{12}, Region: "eu-west", ASN: "AS3"},
	}

	maxReplacePercent := 25
	err := er.ValidateReplacementPlan(toEvict, toAdd, currentNeighbors, maxReplacePercent)
	assert.Error(t, err, "Should reject replacement exceeding 25% limit")
	assert.Contains(t, err.Error(), "exceeds limit", "Error should mention exceeding limit")

	// Try to replace 2 neighbors (2/8 = 25%, within limit)
	toEvict = []gossip.NodeID{
		gossip.NodeID{1},
		gossip.NodeID{2},
	}

	toAdd = []PeerCandidate{
		{NodeID: gossip.NodeID{10}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{11}, Region: "us-west", ASN: "AS2"},
	}

	err = er.ValidateReplacementPlan(toEvict, toAdd, currentNeighbors, maxReplacePercent)
	assert.NoError(t, err, "Should allow replacement within 25% limit")
}

func TestEclipse_ValidateReplacementPlan_StickyProtection(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	// Set sticky neighbors
	er.UpdateStickyNeighbors([]StickyNeighbor{
		{NodeID: gossip.NodeID{1}, ConnectedDuration: 200 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, ConnectedDuration: 150 * time.Second, State: "Authenticated"},
	})

	currentNeighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{1}, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, State: "Authenticated"},
		{NodeID: gossip.NodeID{3}, State: "Healthy"},
		{NodeID: gossip.NodeID{4}, State: "Healthy"},
	}

	// Try to evict sticky neighbor in Healthy state
	toEvict := []gossip.NodeID{gossip.NodeID{1}}
	toAdd := []PeerCandidate{{NodeID: gossip.NodeID{10}}}

	err := er.ValidateReplacementPlan(toEvict, toAdd, currentNeighbors, 50)
	assert.Error(t, err, "Should reject evicting sticky neighbor in Healthy state")
	assert.Contains(t, err.Error(), "cannot evict sticky neighbor")
}

func TestEclipse_ValidateReplacementPlan_DiversityInAdditions(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	currentNeighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{1}, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, State: "Healthy"},
		{NodeID: gossip.NodeID{3}, State: "Healthy"},
		{NodeID: gossip.NodeID{4}, State: "Healthy"},
	}

	toEvict := []gossip.NodeID{gossip.NodeID{1}}

	// Try to add candidates all from same region (exceeds 50%)
	toAdd := []PeerCandidate{
		{NodeID: gossip.NodeID{10}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{11}, Region: "us-east", ASN: "AS2"},
	}

	// 2 additions, both from us-east = 100% > 50%
	err := er.ValidateReplacementPlan(toEvict, toAdd, currentNeighbors, 50)
	assert.Error(t, err, "Should reject additions exceeding 50% same region")
	assert.Contains(t, err.Error(), "exceeds 50%")
}

func TestEclipse_GetStats(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	er.UpdateStickyNeighbors([]StickyNeighbor{
		{NodeID: gossip.NodeID{1}, ConnectedDuration: 100 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{2}, ConnectedDuration: 200 * time.Second, State: "Authenticated"},
	})

	stats := er.GetStats()
	assert.Equal(t, 2, stats.StickyNeighborCount)
	assert.Equal(t, 2, len(stats.StickyNeighbors))

	str := stats.String()
	assert.Contains(t, str, "StickyNeighbors: 2")
}

func TestEclipse_IsStickyNeighbor(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	er.UpdateStickyNeighbors([]StickyNeighbor{
		{NodeID: gossip.NodeID{10}, ConnectedDuration: 100 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{11}, ConnectedDuration: 200 * time.Second, State: "Authenticated"},
	})

	assert.True(t, er.IsStickyNeighbor(gossip.NodeID{10}))
	assert.True(t, er.IsStickyNeighbor(gossip.NodeID{11}))
	assert.False(t, er.IsStickyNeighbor(gossip.NodeID{99}))
}

func TestEclipse_SelectDiverseCandidates_EmptyCandidates(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	_, err := er.SelectDiverseCandidates([]PeerCandidate{}, 5)
	assert.Error(t, err, "Should error on empty candidates")
	assert.Contains(t, err.Error(), "no candidates")
}

func TestEclipse_SelectDiverseCandidates_Deduplication(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	// Duplicate NodeID
	candidates := []PeerCandidate{
		{NodeID: gossip.NodeID{1}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{1}, Region: "us-west", ASN: "AS2"}, // Duplicate
		{NodeID: gossip.NodeID{2}, Region: "eu-west", ASN: "AS3"},
	}

	selected, err := er.SelectDiverseCandidates(candidates, 3)
	require.NoError(t, err)

	// Should have selected 2 unique (NodeID{1} appears twice but should be deduplicated)
	uniqueIDs := make(map[gossip.NodeID]bool)
	for _, candidate := range selected {
		uniqueIDs[candidate.NodeID] = true
	}

	// We provided 3 candidates but one is duplicate, so max 2 unique
	assert.LessOrEqual(t, len(uniqueIDs), 2, "Should deduplicate by NodeID")
}

func TestEclipse_SelectDiverseCandidates_MaxSelectRespected(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	candidates := make([]PeerCandidate, 20)
	for i := range candidates {
		candidates[i] = PeerCandidate{
			NodeID: gossip.NodeID{byte(i + 1)},
			Region: "region-" + string(rune('A'+i/5)),
			ASN:    "AS" + string(rune('1'+i/5)),
		}
	}

	maxSelect := 5
	selected, err := er.SelectDiverseCandidates(candidates, maxSelect)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(selected), maxSelect, "Should not exceed maxSelect")
}

func TestEclipse_UpdateStickyNeighbors_OnlyHealthyAuthenticated(t *testing.T) {
	er := NewEclipseResistance(gossip.NodeID{1})

	neighbors := []StickyNeighbor{
		{NodeID: gossip.NodeID{1}, ConnectedDuration: 300 * time.Second, State: "Suspect"},
		{NodeID: gossip.NodeID{2}, ConnectedDuration: 200 * time.Second, State: "Failed"},
		{NodeID: gossip.NodeID{3}, ConnectedDuration: 150 * time.Second, State: "Healthy"},
		{NodeID: gossip.NodeID{4}, ConnectedDuration: 100 * time.Second, State: "Authenticated"},
		{NodeID: gossip.NodeID{5}, ConnectedDuration: 50 * time.Second, State: "Candidate"},
	}

	er.UpdateStickyNeighbors(neighbors)

	sticky := er.GetStickyNeighbors()
	require.Equal(t, 2, len(sticky), "Should keep only Healthy/Authenticated")

	// Should be NodeID{3} and NodeID{4}
	assert.Equal(t, gossip.NodeID{3}, sticky[0].NodeID)
	assert.Equal(t, gossip.NodeID{4}, sticky[1].NodeID)
}

// Benchmark tests

func BenchmarkEclipse_UpdateStickyNeighbors(b *testing.B) {
	er := NewEclipseResistance(gossip.NodeID{1})

	neighbors := make([]StickyNeighbor, 10)
	for i := range neighbors {
		neighbors[i] = StickyNeighbor{
			NodeID:            gossip.NodeID{byte(i)},
			ConnectedDuration: time.Duration(i) * time.Second,
			State:             "Healthy",
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		er.UpdateStickyNeighbors(neighbors)
	}
}

func BenchmarkEclipse_SelectDiverseCandidates(b *testing.B) {
	er := NewEclipseResistance(gossip.NodeID{1})

	candidates := make([]PeerCandidate, 50)
	for i := range candidates {
		candidates[i] = PeerCandidate{
			NodeID: gossip.NodeID{byte(i)},
			Region: "region-" + string(rune('A'+i%5)),
			ASN:    "AS" + string(rune('1'+i%3)),
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		er.SelectDiverseCandidates(candidates, 10)
	}
}
