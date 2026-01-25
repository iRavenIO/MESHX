package multipath

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/membership"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestNewPathDiscovery(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)

	pd := NewPathDiscovery(neighborManager, logger)
	assert.NotNil(t, pd)
	assert.Equal(t, DefaultWalkDepth, pd.walkDepth)
	assert.Equal(t, DefaultWalkFanout, pd.walkFanout)
}

func TestAddExitNode(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	exitNode := crypto.NodeID{1, 2, 3}
	pd.AddExitNode(exitNode, 1000000)

	pd.mu.RLock()
	info, exists := pd.knownExits[exitNode]
	pd.mu.RUnlock()

	assert.True(t, exists)
	assert.Equal(t, exitNode, info.NodeID)
	assert.Equal(t, uint64(1000000), info.Capacity)
	assert.True(t, info.Reachable)
}

func TestDiscoverPathsNoExit(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	paths, err := pd.DiscoverPaths(exitNode, 3)
	assert.ErrorIs(t, err, ErrNoPathsFound)
	assert.Nil(t, paths)
}

func TestStorePath(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	pathID := generatePathID()
	path := &Path{
		ID:       pathID,
		Hops:     []crypto.NodeID{{1}, {2}, {3}},
		ExitNode: crypto.NodeID{4},
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	pd.storePath(path)

	retrieved, exists := pd.GetPath(pathID)
	assert.True(t, exists)
	assert.Equal(t, path.ID, retrieved.ID)
	assert.Equal(t, len(path.Hops), len(retrieved.Hops))
}

func TestGetPathsToExit(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add multiple paths to same exit
	for i := 0; i < 3; i++ {
		path := &Path{
			ID:       generatePathID(),
			Hops:     []crypto.NodeID{{byte(i)}},
			ExitNode: exitNode,
			Created:  time.Now(),
			LastUsed: time.Now(),
		}
		pd.storePath(path)
	}

	paths := pd.GetPathsToExit(exitNode)
	assert.Len(t, paths, 3)
}

func TestUpdatePathUsage(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	pathID := generatePathID()
	path := &Path{
		ID:       pathID,
		Hops:     []crypto.NodeID{{1}, {2}},
		ExitNode: crypto.NodeID{3},
		Created:  time.Now(),
		LastUsed: time.Now().Add(-time.Hour),
	}

	pd.storePath(path)

	originalTime := path.LastUsed
	time.Sleep(10 * time.Millisecond)

	pd.UpdatePathUsage(pathID)

	updated, _ := pd.GetPath(pathID)
	assert.True(t, updated.LastUsed.After(originalTime))
}

func TestDiscoveryRemovePath(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	pathID := generatePathID()
	path := &Path{
		ID:       pathID,
		Hops:     []crypto.NodeID{{1}},
		ExitNode: crypto.NodeID{2},
		Created:  time.Now(),
		LastUsed: time.Now(),
	}

	pd.storePath(path)
	_, exists := pd.GetPath(pathID)
	assert.True(t, exists)

	pd.RemovePath(pathID)
	_, exists = pd.GetPath(pathID)
	assert.False(t, exists)
}

func TestCleanupStalePaths(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	// Add fresh path
	freshPath := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{1}},
		ExitNode: crypto.NodeID{2},
		Created:  time.Now(),
		LastUsed: time.Now(),
	}
	pd.storePath(freshPath)

	// Add stale path
	stalePath := &Path{
		ID:       generatePathID(),
		Hops:     []crypto.NodeID{{3}},
		ExitNode: crypto.NodeID{4},
		Created:  time.Now().Add(-2 * time.Hour),
		LastUsed: time.Now().Add(-2 * time.Hour),
	}
	pd.storePath(stalePath)

	removed := pd.CleanupStalePaths(time.Hour)
	assert.Equal(t, 1, removed)

	_, exists := pd.GetPath(freshPath.ID)
	assert.True(t, exists)

	_, exists = pd.GetPath(stalePath.ID)
	assert.False(t, exists)
}

func TestPathsEqual(t *testing.T) {
	logger := zap.NewNop()
	neighborManager := membership.NewNeighborManager(5, 10, logger)
	pd := NewPathDiscovery(neighborManager, logger)

	path1 := &Path{
		Hops: []crypto.NodeID{{1}, {2}, {3}},
	}

	path2 := &Path{
		Hops: []crypto.NodeID{{1}, {2}, {3}},
	}

	path3 := &Path{
		Hops: []crypto.NodeID{{1}, {2}, {4}},
	}

	assert.True(t, pd.pathsEqual(path1, path2))
	assert.False(t, pd.pathsEqual(path1, path3))
}

func TestGeneratePathID(t *testing.T) {
	id1 := generatePathID()
	id2 := generatePathID()

	assert.NotEqual(t, id1, id2)
	assert.Len(t, id1, 16)
}
