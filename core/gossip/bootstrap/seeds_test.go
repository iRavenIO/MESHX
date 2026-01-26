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
// Seed Selection Tests
// ===========================

func TestNewSeedSet(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	seed := SeedDescriptor{
		NodeID:    nodeID,
		Endpoints: []string{"quic://10.0.0.1:8000"},
		Region:    "us-east",
		ASN:       "AS15169",
	}

	seedSet := NewSeedSet([]SeedDescriptor{seed})
	require.NotNil(t, seedSet)
	assert.Equal(t, 1, seedSet.Size())
}

func TestSeedSet_SelectDiverseSeeds_Basic(t *testing.T) {
	seeds := make([]SeedDescriptor, 10)
	for i := 0; i < 10; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])

		seeds[i] = SeedDescriptor{
			NodeID:    nodeID,
			Endpoints: []string{"quic://10.0.0.1:8000"},
			Region:    "us-east",
			ASN:       "AS15169",
		}
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	rand.Read(localID[:])

	selected, err := seedSet.SelectDiverseSeeds(localID, 3)
	require.NoError(t, err)
	assert.Equal(t, 3, len(selected))
}

func TestSeedSet_SelectDiverseSeeds_RegionDiversity(t *testing.T) {
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}, Region: "us-east", ASN: "AS1"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep2"}, Region: "us-east", ASN: "AS2"},
		{NodeID: gossip.NodeID{3}, Endpoints: []string{"ep3"}, Region: "us-east", ASN: "AS3"},
		{NodeID: gossip.NodeID{4}, Endpoints: []string{"ep4"}, Region: "eu-west", ASN: "AS4"},
		{NodeID: gossip.NodeID{5}, Endpoints: []string{"ep5"}, Region: "ap-south", ASN: "AS5"},
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	selected, err := seedSet.SelectDiverseSeeds(localID, 4)
	require.NoError(t, err)

	// Count regions
	regionCount := make(map[string]int)
	for _, s := range selected {
		regionCount[s.Region]++
	}

	// No region should have more than MaxSeedsPerRegion
	for region, count := range regionCount {
		assert.LessOrEqual(t, count, MaxSeedsPerRegion,
			"Region %s has %d seeds (max %d)", region, count, MaxSeedsPerRegion)
	}
}

func TestSeedSet_SelectDiverseSeeds_ASNDiversity(t *testing.T) {
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}, Region: "us-east", ASN: "AS15169"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep2"}, Region: "us-west", ASN: "AS15169"},
		{NodeID: gossip.NodeID{3}, Endpoints: []string{"ep3"}, Region: "eu-west", ASN: "AS15169"},
		{NodeID: gossip.NodeID{4}, Endpoints: []string{"ep4"}, Region: "ap-south", ASN: "AS13335"},
		{NodeID: gossip.NodeID{5}, Endpoints: []string{"ep5"}, Region: "eu-central", ASN: "AS8075"},
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	selected, err := seedSet.SelectDiverseSeeds(localID, 4)
	require.NoError(t, err)

	// Count ASNs
	asnCount := make(map[string]int)
	for _, s := range selected {
		asnCount[s.ASN]++
	}

	// No ASN should have more than MaxSeedsPerASN
	for asn, count := range asnCount {
		assert.LessOrEqual(t, count, MaxSeedsPerASN,
			"ASN %s has %d seeds (max %d)", asn, count, MaxSeedsPerASN)
	}
}

func TestSeedSet_SelectDiverseSeeds_Deterministic(t *testing.T) {
	seeds := make([]SeedDescriptor, 10)
	for i := 0; i < 10; i++ {
		seeds[i] = SeedDescriptor{
			NodeID:    gossip.NodeID{byte(i)},
			Endpoints: []string{"quic://10.0.0.1:8000"},
			Region:    "us-east",
			ASN:       "AS15169",
		}
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	localID[0] = 42

	// Select multiple times with same localID
	selected1, err := seedSet.SelectDiverseSeeds(localID, 3)
	require.NoError(t, err)

	selected2, err := seedSet.SelectDiverseSeeds(localID, 3)
	require.NoError(t, err)

	// Should be identical (deterministic)
	assert.Equal(t, len(selected1), len(selected2))
	for i := 0; i < len(selected1); i++ {
		assert.Equal(t, selected1[i].NodeID, selected2[i].NodeID)
	}
}

func TestSeedSet_SelectDiverseSeeds_DifferentLocalID(t *testing.T) {
	seeds := make([]SeedDescriptor, 10)
	for i := 0; i < 10; i++ {
		seeds[i] = SeedDescriptor{
			NodeID:    gossip.NodeID{byte(i)},
			Endpoints: []string{"quic://10.0.0.1:8000"},
			Region:    "us-east",
			ASN:       "AS15169",
		}
	}

	seedSet := NewSeedSet(seeds)

	var localID1, localID2 gossip.NodeID
	localID1[0] = 1
	localID2[0] = 2

	selected1, _ := seedSet.SelectDiverseSeeds(localID1, 3)
	selected2, _ := seedSet.SelectDiverseSeeds(localID2, 3)

	// Should be different (different local IDs)
	different := false
	for i := 0; i < len(selected1) && i < len(selected2); i++ {
		if selected1[i].NodeID != selected2[i].NodeID {
			different = true
			break
		}
	}
	assert.True(t, different, "Different localIDs should produce different selections")
}

func TestSeedSet_SelectDiverseSeeds_RelaxConstraints(t *testing.T) {
	// All seeds have same region and ASN
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}, Region: "us-east", ASN: "AS15169"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep2"}, Region: "us-east", ASN: "AS15169"},
		{NodeID: gossip.NodeID{3}, Endpoints: []string{"ep3"}, Region: "us-east", ASN: "AS15169"},
		{NodeID: gossip.NodeID{4}, Endpoints: []string{"ep4"}, Region: "us-east", ASN: "AS15169"},
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	selected, err := seedSet.SelectDiverseSeeds(localID, 3)
	require.NoError(t, err)

	// Should still select 3 seeds (constraints relaxed)
	assert.Equal(t, 3, len(selected))
}

func TestSeedSet_SelectDiverseSeeds_EmptySeeds(t *testing.T) {
	seedSet := NewSeedSet([]SeedDescriptor{})

	var localID gossip.NodeID
	_, err := seedSet.SelectDiverseSeeds(localID, 3)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no seeds")
}

func TestSeedSet_SelectDiverseSeeds_FewerThanK(t *testing.T) {
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}, Region: "us-east"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep2"}, Region: "eu-west"},
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	selected, err := seedSet.SelectDiverseSeeds(localID, 5)
	require.NoError(t, err)

	// Should return all available seeds
	assert.Equal(t, 2, len(selected))
}

func TestValidateSeed_Valid(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	seed := &SeedDescriptor{
		NodeID:    nodeID,
		Endpoints: []string{"quic://10.0.0.1:8000"},
		Region:    "us-east",
		ASN:       "AS15169",
	}

	err := ValidateSeed(seed)
	assert.NoError(t, err)
}

func TestValidateSeed_ZeroNodeID(t *testing.T) {
	seed := &SeedDescriptor{
		NodeID:    gossip.NodeID{},
		Endpoints: []string{"quic://10.0.0.1:8000"},
	}

	err := ValidateSeed(seed)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "zero NodeID")
}

func TestValidateSeed_NoEndpoints(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	seed := &SeedDescriptor{
		NodeID:    nodeID,
		Endpoints: []string{},
	}

	err := ValidateSeed(seed)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no endpoints")
}

func TestValidateSeed_EmptyEndpoint(t *testing.T) {
	var nodeID gossip.NodeID
	rand.Read(nodeID[:])

	seed := &SeedDescriptor{
		NodeID:    nodeID,
		Endpoints: []string{""},
	}

	err := ValidateSeed(seed)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty endpoint")
}

func TestParseSeedList_Valid(t *testing.T) {
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}, Region: "us-east"},
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep2"}, Region: "eu-west"},
	}

	seedSet, err := ParseSeedList(seeds)
	require.NoError(t, err)
	assert.Equal(t, 2, seedSet.Size())
}

func TestParseSeedList_Empty(t *testing.T) {
	_, err := ParseSeedList([]SeedDescriptor{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty seed list")
}

func TestParseSeedList_InvalidSeed(t *testing.T) {
	seeds := []SeedDescriptor{
		{NodeID: gossip.NodeID{1}, Endpoints: []string{"ep1"}},
		{NodeID: gossip.NodeID{}, Endpoints: []string{"ep2"}}, // Invalid
	}

	_, err := ParseSeedList(seeds)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid seed")
}

func TestParseSeedList_Deduplication(t *testing.T) {
	nodeID := gossip.NodeID{1}
	seeds := []SeedDescriptor{
		{NodeID: nodeID, Endpoints: []string{"ep1"}},
		{NodeID: nodeID, Endpoints: []string{"ep2"}}, // Duplicate
		{NodeID: gossip.NodeID{2}, Endpoints: []string{"ep3"}},
	}

	seedSet, err := ParseSeedList(seeds)
	require.NoError(t, err)

	// Should have deduplicated
	assert.Equal(t, 2, seedSet.Size())
}

func TestSeedDescriptor_LastSeen(t *testing.T) {
	seed := SeedDescriptor{
		NodeID:    gossip.NodeID{1},
		Endpoints: []string{"ep1"},
		LastSeen:  time.Now(),
	}

	assert.False(t, seed.LastSeen.IsZero())
}

func BenchmarkSeedSet_SelectDiverseSeeds(b *testing.B) {
	seeds := make([]SeedDescriptor, 100)
	for i := 0; i < 100; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])

		seeds[i] = SeedDescriptor{
			NodeID:    nodeID,
			Endpoints: []string{"quic://10.0.0.1:8000"},
			Region:    "us-east",
			ASN:       "AS15169",
		}
	}

	seedSet := NewSeedSet(seeds)

	var localID gossip.NodeID
	rand.Read(localID[:])

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seedSet.SelectDiverseSeeds(localID, 3)
	}
}
