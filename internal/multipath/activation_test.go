package multipath

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestMultipathActivatorEvaluateActivation(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Test 1: Not enough paths
	shouldActivate, _ := ma.EvaluateActivation(exitNode)
	assert.False(t, shouldActivate, "Should not activate with <2 paths")

	// Test 2: Trigger 1 - Primary RTT >100ms AND secondary <80ms
	path1 := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path2 := &Path{
		ID:       PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}

	pathCache.AddPathWithMetrics(path1, 150*time.Millisecond, true) // Primary degraded
	pathCache.AddPathWithMetrics(path2, 50*time.Millisecond, true)  // Secondary good

	shouldActivate, mode := ma.EvaluateActivation(exitNode)
	assert.True(t, shouldActivate, "Should activate due to primary RTT degradation")
	assert.Equal(t, ModeDualPath, mode)

	// Test 3: Trigger 2 - Primary loss >1%
	pathCache2 := NewEnhancedPathCache()
	ma2 := NewMultipathActivator(pathCache2, logger)

	path3 := &Path{
		ID:       PathID{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path4 := &Path{
		ID:       PathID{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}

	pathCache2.AddPathWithMetrics(path3, 50*time.Millisecond, true)
	pathCache2.AddPathWithMetrics(path4, 60*time.Millisecond, true)

	// Manually set loss on primary
	paths := pathCache2.GetTopPathsEnhanced(exitNode, 1)
	require.Len(t, paths, 1)
	paths[0].Metrics.Loss = 0.02 // 2% loss

	shouldActivate, mode = ma2.EvaluateActivation(exitNode)
	assert.True(t, shouldActivate, "Should activate due to primary loss")
	assert.Equal(t, ModeDualPath, mode)
}

func TestMultipathActivatorActivateDeactivate(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths
	for i := 1; i <= 5; i++ {
		path := &Path{
			ID:       PathID{byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			ExitNode: exitNode,
		}
		pathCache.AddPathWithMetrics(path, time.Duration(i*10)*time.Millisecond, true)
	}

	// Test 1: Activate dual path
	err := ma.ActivateMultipath(exitNode, ModeDualPath)
	require.NoError(t, err)
	assert.Equal(t, ModeDualPath, ma.GetMode())

	activePaths := ma.GetActivePaths()
	assert.Len(t, activePaths, 2, "Dual path should have 2 active paths")

	// Verify primary and secondary roles
	roles := make(map[PathRole]int)
	for _, p := range activePaths {
		roles[p.Role]++
	}
	assert.Equal(t, 1, roles[PathRolePrimary], "Should have 1 primary")
	assert.Equal(t, 1, roles[PathRoleSecondary], "Should have 1 secondary")

	// Test 2: Upgrade to multipath
	err = ma.ActivateMultipath(exitNode, ModeMultiPath)
	require.NoError(t, err)
	assert.Equal(t, ModeMultiPath, ma.GetMode())

	activePaths = ma.GetActivePaths()
	assert.Greater(t, len(activePaths), 2, "Multipath should have >2 active paths")

	// Test 3: Deactivate
	ma.DeactivateMultipath()
	assert.Equal(t, ModeSinglePath, ma.GetMode())

	activePaths = ma.GetActivePaths()
	assert.Len(t, activePaths, 1, "Single path should have 1 active path")
	assert.Equal(t, PathRolePrimary, activePaths[0].Role)
}

func TestMultipathActivatorPromoteDemote(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths
	path1 := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path2 := &Path{
		ID:       PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path3 := &Path{
		ID:       PathID{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}

	pathCache.AddPathWithMetrics(path1, 50*time.Millisecond, true)
	pathCache.AddPathWithMetrics(path2, 60*time.Millisecond, true)
	pathCache.AddPathWithMetrics(path3, 70*time.Millisecond, true)

	// Activate dual path
	err := ma.ActivateMultipath(exitNode, ModeDualPath)
	require.NoError(t, err)

	// Test 1: Promote standby path (if any exist)
	standbyPaths := ma.standbyPaths
	var activePaths []*ActivePathState

	if len(standbyPaths) > 0 {
		var standbyPathID PathID
		for id := range standbyPaths {
			standbyPathID = id
			break
		}

		err = ma.PromotePath(standbyPathID, PathRoleSecondary)
		require.NoError(t, err)

		activePaths = ma.GetActivePaths()
		assert.Len(t, activePaths, 3, "Should have 3 active paths after promotion")
	} else {
		// If no standby paths, skip this part
		t.Log("No standby paths available, skipping promotion test")
	}

	// Test 2: Demote path
	activePaths = ma.GetActivePaths()
	var secondaryPathID PathID
	for _, p := range activePaths {
		if p.Role == PathRoleSecondary {
			secondaryPathID = p.Path.ID
			break
		}
	}

	if secondaryPathID != (PathID{}) {
		err = ma.DemotePath(secondaryPathID)
		require.NoError(t, err)

		activePaths = ma.GetActivePaths()
		// After demoting secondary in dual path mode, we're left with just primary
		assert.GreaterOrEqual(t, len(activePaths), 1, "Should have at least primary path after demotion")
	}
}

func TestMultipathActivatorHysteresis(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths
	for i := 1; i <= 3; i++ {
		path := &Path{
			ID:       PathID{byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			ExitNode: exitNode,
		}
		pathCache.AddPathWithMetrics(path, time.Duration(i*10)*time.Millisecond, true)
	}

	// Activate multipath to get standby paths
	err := ma.ActivateMultipath(exitNode, ModeDualPath)
	require.NoError(t, err)

	// Get a standby path (if any exist)
	if len(ma.standbyPaths) == 0 {
		t.Skip("No standby paths available, skipping hysteresis test")
	}

	var standbyPathID PathID
	for id, state := range ma.standbyPaths {
		standbyPathID = id

		// Simulate rapid state changes (trigger hysteresis)
		for i := 0; i < MaxStateChangesInWindow; i++ {
			state.StateChanges = append(state.StateChanges, time.Now())
		}
		break
	}

	// Try to promote (should be blocked by hysteresis)
	err = ma.PromotePath(standbyPathID, PathRoleSecondary)
	require.NoError(t, err) // No error, but promotion blocked

	// Verify path NOT promoted
	_, promoted := ma.activePaths[standbyPathID]
	assert.False(t, promoted, "Promotion should be blocked by hysteresis")
}

func TestMultipathActivatorPrimaryDemotion(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths
	path1 := &Path{
		ID:       PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}
	path2 := &Path{
		ID:       PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ExitNode: exitNode,
	}

	pathCache.AddPathWithMetrics(path1, 50*time.Millisecond, true)
	pathCache.AddPathWithMetrics(path2, 60*time.Millisecond, true)

	// Activate dual path
	err := ma.ActivateMultipath(exitNode, ModeDualPath)
	require.NoError(t, err)

	// Find primary path
	var primaryPathID PathID
	for _, p := range ma.GetActivePaths() {
		if p.Role == PathRolePrimary {
			primaryPathID = p.Path.ID
			break
		}
	}

	// Demote primary (should promote best secondary)
	err = ma.DemotePath(primaryPathID)
	require.NoError(t, err)

	// Verify new primary exists
	activePaths := ma.GetActivePaths()
	primaryCount := 0
	for _, p := range activePaths {
		if p.Role == PathRolePrimary {
			primaryCount++
		}
	}
	assert.Equal(t, 1, primaryCount, "Should have exactly 1 primary after demotion")
}

func TestMultipathActivatorStats(t *testing.T) {
	logger := zap.NewNop()
	pathCache := NewEnhancedPathCache()
	ma := NewMultipathActivator(pathCache, logger)

	exitNode := crypto.NodeID{1, 2, 3}

	// Add paths
	for i := 1; i <= 3; i++ {
		path := &Path{
			ID:       PathID{byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			ExitNode: exitNode,
		}
		pathCache.AddPathWithMetrics(path, time.Duration(i*10)*time.Millisecond, true)
	}

	// Perform activations/deactivations
	ma.ActivateMultipath(exitNode, ModeDualPath)
	ma.DeactivateMultipath()
	ma.ActivateMultipath(exitNode, ModeDualPath)

	// Get stats
	stats := ma.GetStats()

	assert.Equal(t, 2, stats["activations"])
	assert.Equal(t, 1, stats["deactivations"])
	assert.GreaterOrEqual(t, stats["active_paths"].(int), 1)
}

func TestPathRoleString(t *testing.T) {
	assert.Equal(t, "Primary", PathRolePrimary.String())
	assert.Equal(t, "Secondary", PathRoleSecondary.String())
	assert.Equal(t, "Standby", PathRoleStandby.String())
	assert.Equal(t, "Demoted", PathRoleDemoted.String())
}

func TestMultipathModeString(t *testing.T) {
	assert.Equal(t, "SinglePath", ModeSinglePath.String())
	assert.Equal(t, "DualPath", ModeDualPath.String())
	assert.Equal(t, "MultiPath", ModeMultiPath.String())
}
