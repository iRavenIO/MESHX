package multipath

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnhancedPathCacheAddAndRetrieve(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
		Hops:     []crypto.NodeID{{4, 5, 6}},
	}

	// Add path
	cache.AddPathWithMetrics(path, 50*time.Millisecond, true)

	// Retrieve
	paths := cache.GetTopPathsEnhanced(exitID, 3)
	require.Len(t, paths, 1)
	assert.Equal(t, path.ID, paths[0].Path.ID)
}

func TestEnhancedPathCacheRTT_EWMA(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	// Add path with initial RTT of 100ms
	cache.AddPathWithMetrics(path, 100*time.Millisecond, true)

	// Update with new RTT of 50ms
	cache.UpdateRTT(path.ID, 50*time.Millisecond)

	// EWMA should be between 50 and 100
	paths := cache.GetTopPathsEnhanced(exitID, 1)
	require.Len(t, paths, 1)

	ewma := paths[0].Metrics.RTT_EWMA
	assert.Greater(t, ewma, 50*time.Millisecond)
	assert.Less(t, ewma, 100*time.Millisecond)
}

func TestEnhancedPathCacheSuccessRate(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	// Add path with success
	cache.AddPathWithMetrics(path, 50*time.Millisecond, true)

	// Record failures
	cache.RecordHandshakeResult(path.ID, false)
	cache.RecordHandshakeResult(path.ID, false)

	// Success rate should be 1/(1+2) = 0.33
	paths := cache.GetTopPathsEnhanced(exitID, 1)
	require.Len(t, paths, 1)

	successRate := paths[0].Metrics.SuccessRate
	assert.InDelta(t, 0.33, successRate, 0.01)
}

func TestEnhancedPathCacheScoring(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}

	// Add two paths
	path1 := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}
	path2 := &Path{
		ID:       PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	// Path1: low RTT, high success rate (should score higher)
	cache.AddPathWithMetrics(path1, 10*time.Millisecond, true)

	// Path2: high RTT, low success rate (should score lower)
	cache.AddPathWithMetrics(path2, 100*time.Millisecond, false)

	// Get top paths
	paths := cache.GetTopPathsEnhanced(exitID, 2)
	require.Len(t, paths, 2)

	// Path1 should be first (higher score)
	assert.Equal(t, path1.ID, paths[0].Path.ID)
	assert.Greater(t, paths[0].Score, paths[1].Score)
}

func TestEnhancedPathCacheTTL(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	// Add failed path (30s TTL)
	cache.AddPathWithMetrics(path, 50*time.Millisecond, false)

	// Manually expire
	paths := cache.GetTopPathsEnhanced(exitID, 1)
	require.Len(t, paths, 1)
	paths[0].Metrics.AddedAt = time.Now().Add(-1 * time.Minute)

	// Should not be returned (expired)
	pathsAfter := cache.GetTopPathsEnhanced(exitID, 1)
	assert.Len(t, pathsAfter, 0)
}

func TestEnhancedPathCacheLRU(t *testing.T) {
	cache := NewEnhancedPathCache()
	cache.maxTotalPaths = 3 // Limit for testing

	exitID := crypto.NodeID{1, 2, 3}

	// Add 4 paths (should evict LRU)
	for i := 1; i <= 4; i++ {
		path := &Path{
			ID:       PathID{byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			ExitNode: exitID,
		}
		cache.AddPathWithMetrics(path, 50*time.Millisecond, true)
	}

	// Should have max 3 paths
	stats := cache.GetStats()
	assert.LessOrEqual(t, stats["total_paths"].(int), 3)
}

func TestEnhancedPathCacheRerank(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	cache.AddPathWithMetrics(path, 100*time.Millisecond, true)

	// Wait for rerank interval
	cache.lastRerank = time.Now().Add(-11 * time.Second)

	// Update RTT significantly
	cache.UpdateRTT(path.ID, 10*time.Millisecond)

	// Trigger rerank
	cache.RerankIfNeeded()

	// Score should be updated
	paths := cache.GetTopPathsEnhanced(exitID, 1)
	require.Len(t, paths, 1)
	assert.Greater(t, paths[0].Score, 0.0)
}

func TestEnhancedPathCacheEvictExpired(t *testing.T) {
	cache := NewEnhancedPathCache()

	exitID := crypto.NodeID{1, 2, 3}
	path := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitID,
	}

	cache.AddPathWithMetrics(path, 50*time.Millisecond, false) // Failed path (30s TTL)

	// Manually expire
	paths := cache.GetTopPathsEnhanced(exitID, 1)
	require.Len(t, paths, 1)
	paths[0].Metrics.AddedAt = time.Now().Add(-1 * time.Minute)

	// Evict expired
	evicted := cache.EvictExpired()
	assert.Equal(t, 1, evicted)

	// Should be gone
	pathsAfter := cache.GetTopPathsEnhanced(exitID, 1)
	assert.Len(t, pathsAfter, 0)
}
