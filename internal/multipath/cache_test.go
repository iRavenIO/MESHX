package multipath

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewPathCache(t *testing.T) {
	cache := NewPathCache()
	assert.NotNil(t, cache)
	assert.Equal(t, MaxPathsPerExit, cache.maxPathsPerExit)
	assert.Equal(t, 0, cache.Count())
}

func TestAddPath(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}, {2}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)

	assert.Equal(t, 1, cache.Count())

	bestPath, exists := cache.GetBestPath(exitNode)
	assert.True(t, exists)
	assert.Equal(t, path.ID, bestPath.Path.ID)
}

func TestAddMultiplePathsSorted(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths with different metrics
	for i := 0; i < 3; i++ {
		path := &Path{
			ID:       generatePathID(),
			Hops:     []crypto.NodeID{{byte(i)}},
			ExitNode: exitNode,
			Created:  time.Now(),
			LastUsed: time.Now(),
		}

		cache.AddPath(path)

		// Update metrics to vary scores
		metrics := &PathMetrics{
			RTT:       time.Duration(100+i*50) * time.Millisecond,
			Loss:      float64(i) * 0.1,
			Bandwidth: 1000000.0 - float64(i)*100000,
			LastProbe: time.Now(),
			Healthy:   true,
		}

		cache.UpdateMetrics(path.ID, metrics)
	}

	topPaths := cache.GetTopPaths(exitNode, 3)
	require.Len(t, topPaths, 3)

	// Verify sorted by score (descending)
	for i := 0; i < len(topPaths)-1; i++ {
		assert.GreaterOrEqual(t, topPaths[i].Score, topPaths[i+1].Score)
	}
}

func TestMaxPathsPerExit(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	// Add more than max paths
	for i := 0; i < MaxPathsPerExit+2; i++ {
		path := &Path{
			ID:       generatePathID(),
			Hops:     []crypto.NodeID{{byte(i)}},
			ExitNode: exitNode,
			Created:  time.Now(),
			LastUsed: time.Now(),
		}
		cache.AddPath(path)
	}

	// Should only keep MaxPathsPerExit
	topPaths := cache.GetTopPaths(exitNode, 10)
	assert.LessOrEqual(t, len(topPaths), MaxPathsPerExit)
}

func TestUpdateMetrics(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)

	newMetrics := &PathMetrics{
		RTT:       50 * time.Millisecond,
		Loss:      0.05,
		Bandwidth: 5000000,
		LastProbe: time.Now(),
		Healthy:   true,
	}

	cache.UpdateMetrics(path.ID, newMetrics)

	retrieved, exists := cache.GetPathMetrics(path.ID)
	require.True(t, exists)
	assert.Equal(t, newMetrics.RTT, retrieved.RTT)
	assert.Equal(t, newMetrics.Loss, retrieved.Loss)
	assert.Equal(t, newMetrics.Bandwidth, retrieved.Bandwidth)
}

func TestCacheRemovePath(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)
	assert.Equal(t, 1, cache.Count())

	cache.RemovePath(path.ID)
	assert.Equal(t, 0, cache.Count())
}

func TestMarkUnhealthy(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)

	cache.MarkUnhealthy(path.ID)

	metrics, exists := cache.GetPathMetrics(path.ID)
	require.True(t, exists)
	assert.False(t, metrics.Healthy)

	// Unhealthy paths should have zero score
	bestPath, exists := cache.GetBestPath(exitNode)
	assert.False(t, exists) // No healthy paths
	assert.Nil(t, bestPath)
}

func TestGetBestPathOnlyHealthy(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	// Add two paths
	path1 := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	path2 := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{2}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path1)
	cache.AddPath(path2)

	// Mark first as unhealthy
	cache.MarkUnhealthy(path1.ID)

	bestPath, exists := cache.GetBestPath(exitNode)
	require.True(t, exists)
	assert.Equal(t, path2.ID, bestPath.Path.ID)
}

func TestCalculateScore(t *testing.T) {
	cache := NewPathCache()

	metrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.1,
		Bandwidth: 1000000, // 1 MB/s
		Healthy:   true,
	}

	score := cache.calculateScore(metrics)
	assert.Greater(t, score, 0.0)

	// Unhealthy should have zero score
	metrics.Healthy = false
	score = cache.calculateScore(metrics)
	assert.Equal(t, 0.0, score)
}

func TestNeedsProbe(t *testing.T) {
	cache := NewPathCache()
	exitNode := crypto.NodeID{1, 2, 3}

	path := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: exitNode,
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	cache.AddPath(path)

	// Just added, shouldn't need probe
	needsProbe := cache.NeedsProbe(path.ID, MinProbeInterval)
	assert.False(t, needsProbe)

	// Update last probe to old time
	oldMetrics := &PathMetrics{
		RTT:       100 * time.Millisecond,
		Loss:      0.0,
		Bandwidth: 1000000,
		LastProbe: time.Now().Add(-MinProbeInterval - time.Second),
		Healthy:   true,
	}

	cache.UpdateMetrics(path.ID, oldMetrics)

	needsProbe = cache.NeedsProbe(path.ID, MinProbeInterval)
	assert.True(t, needsProbe)
}

func TestGetAllPaths(t *testing.T) {
	cache := NewPathCache()

	exit1 := crypto.NodeID{1}
	exit2 := crypto.NodeID{2}

	// Add paths to different exits
	for i := 0; i < 2; i++ {
		path1 := &Path{
			ID:       generatePathID(),
			Hops:     []crypto.NodeID{{byte(i)}},
			ExitNode: exit1,
			Created:  time.Now(),
			LastUsed: time.Now(),
		}
		cache.AddPath(path1)

		path2 := &Path{
			ID:       generatePathID(),
			Hops:     []crypto.NodeID{{byte(i + 10)}},
			ExitNode: exit2,
			Created:  time.Now(),
			LastUsed: time.Now(),
		}
		cache.AddPath(path2)
	}

	allPaths := cache.GetAllPaths()
	assert.Len(t, allPaths, 4)
}
