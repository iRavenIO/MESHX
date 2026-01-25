package membership

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestContactHintCache(t *testing.T) {
	logger := zap.NewNop()
	cache := NewContactHintCache(logger)

	// Create a test hint
	var nodeID [32]byte
	copy(nodeID[:], []byte("test-node-1"))

	hint := &controlplane.ContactHint{
		NodeID:   nodeID,
		Endpoint: "192.168.1.1:9000",
		Role:     controlplane.NodeRoleRelay,
		Tags:     []string{"region=us-east", "asn=12345"},
	}

	source := crypto.NodeID(nodeID)

	// Add hint
	cache.AddHint(hint, source)

	// Retrieve hint
	retrieved, exists := cache.GetHint(crypto.NodeID(nodeID))
	require.True(t, exists)
	assert.Equal(t, hint.Endpoint, retrieved.Endpoint)

	// Count
	assert.Equal(t, 1, cache.Count())
}

func TestContactHintCacheExpiration(t *testing.T) {
	logger := zap.NewNop()
	cache := NewContactHintCache(logger)

	var nodeID [32]byte
	copy(nodeID[:], []byte("test-node-1"))

	hint := &controlplane.ContactHint{
		NodeID:   nodeID,
		Endpoint: "192.168.1.1:9000",
		Role:     controlplane.NodeRoleRelay,
		Tags:     []string{},
	}

	source := crypto.NodeID(nodeID)
	cache.AddHint(hint, source)

	// Manually expire the hint
	entry := cache.hints[crypto.NodeID(nodeID)]
	entry.LastUpdated = time.Now().Add(-10 * time.Minute)

	// Should not be returned
	_, exists := cache.GetHint(crypto.NodeID(nodeID))
	assert.False(t, exists)

	// RemoveExpired should clean it up
	removed := cache.RemoveExpired()
	assert.Equal(t, 1, removed)
	assert.Equal(t, 0, cache.Count())
}

func TestExtractTag(t *testing.T) {
	tags := []string{"region=us-east", "asn=12345", "tier=premium"}

	assert.Equal(t, "us-east", extractTag(tags, "region"))
	assert.Equal(t, "12345", extractTag(tags, "asn"))
	assert.Equal(t, "premium", extractTag(tags, "tier"))
	assert.Equal(t, "", extractTag(tags, "nonexistent"))
}

func TestCalculateDiversityScore(t *testing.T) {
	existing := map[string]int{
		"us-east": 2,
		"eu-west": 1,
	}

	// Unique value = highest score
	assert.Equal(t, 1.0, calculateDiversityScore("asia-pacific", existing))

	// One existing = 0.5
	assert.InDelta(t, 0.5, calculateDiversityScore("eu-west", existing), 0.01)

	// Two existing = 0.33
	assert.InDelta(t, 0.33, calculateDiversityScore("us-east", existing), 0.01)

	// Unknown = neutral
	assert.Equal(t, 0.5, calculateDiversityScore("", existing))
}

func TestComputeDiversity(t *testing.T) {
	// Create candidate hints
	candidates := []*controlplane.ContactHint{
		{
			NodeID:   [32]byte{1, 1, 1},
			Endpoint: "1.1.1.1:9000",
			Role:     controlplane.NodeRoleRelay,
			Tags:     []string{"region=us-east", "asn=12345"},
		},
		{
			NodeID:   [32]byte{2, 2, 2},
			Endpoint: "2.2.2.2:9000",
			Role:     controlplane.NodeRoleExit,
			Tags:     []string{"region=eu-west", "asn=67890"},
		},
		{
			NodeID:   [32]byte{3, 3, 3},
			Endpoint: "3.3.3.3:9000",
			Role:     controlplane.NodeRoleRelay,
			Tags:     []string{"region=us-east", "asn=12345"},
		},
	}

	// Create existing neighbors (all us-east, relay)
	existingNeighbors := []*Neighbor{
		{
			NodeID: crypto.NodeID{4, 4, 4},
			Role:   "relay",
		},
	}

	// Compute diversity
	scores := ComputeDiversity(candidates, existingNeighbors)

	require.Len(t, scores, 3)

	// EU-West exit should score highest (different region, ASN, and role)
	assert.Equal(t, crypto.NodeID{2, 2, 2}, scores[0].NodeID)
	assert.Greater(t, scores[0].OverallScore, scores[1].OverallScore)
}

func TestSelectDiverseCandidates(t *testing.T) {
	candidates := []*controlplane.ContactHint{
		{
			NodeID:   [32]byte{1, 1, 1},
			Endpoint: "1.1.1.1:9000",
			Role:     controlplane.NodeRoleRelay,
			Tags:     []string{"region=us-east"},
		},
		{
			NodeID:   [32]byte{2, 2, 2},
			Endpoint: "2.2.2.2:9000",
			Role:     controlplane.NodeRoleExit,
			Tags:     []string{"region=eu-west"},
		},
		{
			NodeID:   [32]byte{3, 3, 3},
			Endpoint: "3.3.3.3:9000",
			Role:     controlplane.NodeRoleRelay,
			Tags:     []string{"region=asia-pacific"},
		},
	}

	existingNeighbors := []*Neighbor{}

	// Select top 2
	selected := SelectDiverseCandidates(candidates, existingNeighbors, 2)

	assert.Len(t, selected, 2)
}

func TestValidateContactHint(t *testing.T) {
	// Valid hint
	validHint := &controlplane.ContactHint{
		NodeID:   [32]byte{1, 1, 1},
		Endpoint: "1.1.1.1:9000",
		Role:     controlplane.NodeRoleRelay,
		Tags:     []string{},
	}
	assert.True(t, ValidateContactHint(validHint))

	// Nil hint
	assert.False(t, ValidateContactHint(nil))

	// Empty NodeID
	invalidNodeID := &controlplane.ContactHint{
		NodeID:   [32]byte{},
		Endpoint: "1.1.1.1:9000",
		Role:     controlplane.NodeRoleRelay,
	}
	assert.False(t, ValidateContactHint(invalidNodeID))

	// Empty endpoint
	invalidEndpoint := &controlplane.ContactHint{
		NodeID:   [32]byte{1, 1, 1},
		Endpoint: "",
		Role:     controlplane.NodeRoleRelay,
	}
	assert.False(t, ValidateContactHint(invalidEndpoint))

	// Invalid role
	invalidRole := &controlplane.ContactHint{
		NodeID:   [32]byte{1, 1, 1},
		Endpoint: "1.1.1.1:9000",
		Role:     "invalid",
	}
	assert.False(t, ValidateContactHint(invalidRole))
}
