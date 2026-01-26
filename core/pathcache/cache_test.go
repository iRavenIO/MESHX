package pathcache

import (
	"testing"
	"time"
)

func TestPathCache_AddPath_GetPaths(t *testing.T) {
	cache := NewPathCache(DefaultScoringWeights())
	exitID := NodeID{1}

	// Add paths with different scores
	path1 := &Path{
		PathID:    PathID{1},
		ExitID:    exitID,
		ExpiresAt: time.Now().Add(5 * time.Minute),
		Metrics: &PathMetrics{
			RTT:        50 * time.Millisecond,
			Loss:       0.01,
			BW:         100_000_000, // 100 Mbps
			Reputation: 0.9,
		},
		LastProbe: time.Now(),
	}

	path2 := &Path{
		PathID:    PathID{2},
		ExitID:    exitID,
		ExpiresAt: time.Now().Add(5 * time.Minute),
		Metrics: &PathMetrics{
			RTT:        100 * time.Millisecond,
			Loss:       0.05,
			BW:         50_000_000, // 50 Mbps
			Reputation: 0.7,
		},
		LastProbe: time.Now(),
	}

	cache.AddPath(exitID, path1)
	cache.AddPath(exitID, path2)

	// Get paths
	paths := cache.GetPaths(exitID, 10)

	if len(paths) != 2 {
		t.Fatalf("Expected 2 paths, got %d", len(paths))
	}

	// Verify ordering: path1 should have higher score than path2
	if paths[0].PathID != path1.PathID {
		t.Errorf("Expected path1 first (better metrics), got path %v", paths[0].PathID)
	}

	if paths[1].PathID != path2.PathID {
		t.Errorf("Expected path2 second (worse metrics), got path %v", paths[1].PathID)
	}
}

func TestPathCache_GetPaths_DeterministicOrdering(t *testing.T) {
	cache := NewPathCache(DefaultScoringWeights())
	exitID := NodeID{1}

	// Add paths with IDENTICAL metrics (same score)
	for i := byte(0); i < 5; i++ {
		path := &Path{
			PathID:    PathID{i},
			ExitID:    exitID,
			ExpiresAt: time.Now().Add(5 * time.Minute),
			Metrics: &PathMetrics{
				RTT:        100 * time.Millisecond,
				Loss:       0.01,
				BW:         100_000_000,
				Reputation: 0.9,
			},
			LastProbe: time.Now(),
		}
		cache.AddPath(exitID, path)
	}

	// Get paths multiple times
	results := [][]PathID{}
	for i := 0; i < 10; i++ {
		paths := cache.GetPaths(exitID, 5)
		pathIDs := make([]PathID, len(paths))
		for j, p := range paths {
			pathIDs[j] = p.PathID
		}
		results = append(results, pathIDs)
	}

	// Verify all results are identical (deterministic)
	for i := 1; i < len(results); i++ {
		if !pathIDSliceEqual(results[0], results[i]) {
			t.Errorf("Ordering not deterministic: run 0 != run %d", i)
		}
	}
}

func TestPathCache_Prune_RemovesExpired(t *testing.T) {
	cache := NewPathCache(DefaultScoringWeights())
	exitID := NodeID{1}

	now := time.Now()

	// Add expired path
	expiredPath := &Path{
		PathID:    PathID{1},
		ExitID:    exitID,
		ExpiresAt: now.Add(-1 * time.Minute), // Expired 1 min ago
		Metrics:   &PathMetrics{RTT: 50 * time.Millisecond},
		LastProbe: now,
	}

	// Add valid path
	validPath := &Path{
		PathID:    PathID{2},
		ExitID:    exitID,
		ExpiresAt: now.Add(5 * time.Minute), // Expires in 5 min
		Metrics:   &PathMetrics{RTT: 50 * time.Millisecond},
		LastProbe: now,
	}

	cache.AddPath(exitID, expiredPath)
	cache.AddPath(exitID, validPath)

	// Prune
	cache.Prune(now)

	// Verify only valid path remains
	paths := cache.GetPaths(exitID, 10)
	if len(paths) != 1 {
		t.Fatalf("Expected 1 path after pruning, got %d", len(paths))
	}

	if paths[0].PathID != validPath.PathID {
		t.Errorf("Expected valid path to remain, got %v", paths[0].PathID)
	}
}

func TestPathCache_UpdateMetrics_RecomputesScore(t *testing.T) {
	cache := NewPathCache(DefaultScoringWeights())
	exitID := NodeID{1}

	path := &Path{
		PathID:    PathID{1},
		ExitID:    exitID,
		ExpiresAt: time.Now().Add(5 * time.Minute),
		Metrics: &PathMetrics{
			RTT:        100 * time.Millisecond,
			Loss:       0.1,
			BW:         50_000_000,
			Reputation: 0.5,
		},
		LastProbe: time.Now(),
	}

	cache.AddPath(exitID, path)

	originalScore := path.Score

	// Update metrics to better values
	newMetrics := &PathMetrics{
		RTT:        10 * time.Millisecond, // Much better
		Loss:       0.001,                  // Much better
		BW:         500_000_000,            // Much better
		Reputation: 0.95,                   // Much better
	}

	cache.UpdateMetrics(path.PathID, newMetrics)

	// Get updated path
	paths := cache.GetPaths(exitID, 1)
	if len(paths) == 0 {
		t.Fatal("Expected path to exist after update")
	}

	newScore := paths[0].Score

	// New score should be significantly higher
	if newScore <= originalScore {
		t.Errorf("Expected score to increase after better metrics, got %f -> %f", originalScore, newScore)
	}
}

func TestPathCache_GetPaths_ReturnsTopN(t *testing.T) {
	cache := NewPathCache(DefaultScoringWeights())
	exitID := NodeID{1}

	// Add 10 paths with varying scores
	for i := byte(0); i < 10; i++ {
		path := &Path{
			PathID:    PathID{i},
			ExitID:    exitID,
			ExpiresAt: time.Now().Add(5 * time.Minute),
			Metrics: &PathMetrics{
				RTT:        time.Duration(10+i*10) * time.Millisecond, // Varying RTT
				Loss:       0.01,
				BW:         100_000_000,
				Reputation: 0.9,
			},
			LastProbe: time.Now(),
		}
		cache.AddPath(exitID, path)
	}

	// Request top 3
	paths := cache.GetPaths(exitID, 3)

	if len(paths) != 3 {
		t.Fatalf("Expected 3 paths, got %d", len(paths))
	}

	// Verify scores are descending
	for i := 1; i < len(paths); i++ {
		if paths[i].Score > paths[i-1].Score {
			t.Errorf("Paths not sorted by score descending: path[%d].Score (%f) > path[%d].Score (%f)",
				i, paths[i].Score, i-1, paths[i-1].Score)
		}
	}
}

// Helper functions

func pathIDSliceEqual(a, b []PathID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
