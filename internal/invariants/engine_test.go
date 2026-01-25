package invariants

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestInvariantEngine_Enable_Disable(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	assert.True(t, engine.IsEnabled())

	engine.Disable()
	assert.False(t, engine.IsEnabled())

	engine.Enable()
	assert.True(t, engine.IsEnabled())
}

func TestInvariant1_NoSelfRevocation(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	violationDetected := false
	engine.RegisterHandler(func(v *Violation) {
		if v.Type == InvariantNoSelfRevocation {
			violationDetected = true
		}
	})

	// Test: Revoking self should violate
	result := engine.CheckSelfRevocation(nodeID, "test")
	assert.False(t, result)
	assert.True(t, violationDetected)
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantNoSelfRevocation))

	// Test: Revoking other node should be OK
	otherNode := crypto.NodeID{4, 5, 6}
	result = engine.CheckSelfRevocation(otherNode, "test")
	assert.True(t, result)
}

func TestInvariant2_BoundedResources(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Test: Gossip queue within bounds
	assert.True(t, engine.CheckGossipQueueSize(100))
	assert.Equal(t, uint64(0), engine.GetViolationCount(InvariantBoundedResources))

	// Test: Gossip queue exceeds bounds
	assert.False(t, engine.CheckGossipQueueSize(10001))
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantBoundedResources))

	// Test: Zombie buffer exceeds bounds
	assert.False(t, engine.CheckZombieBufferSize(101))
	assert.Equal(t, uint64(2), engine.GetViolationCount(InvariantBoundedResources))

	// Test: Retry queue exceeds bounds
	assert.False(t, engine.CheckRetryQueueSize(1001))
	assert.Equal(t, uint64(3), engine.GetViolationCount(InvariantBoundedResources))

	// Test: Session cache exceeds bounds
	assert.False(t, engine.CheckSessionCacheSize(1001))
	assert.Equal(t, uint64(4), engine.GetViolationCount(InvariantBoundedResources))

	// Test: Path cache exceeds bounds
	assert.False(t, engine.CheckPathCacheSize(101))
	assert.Equal(t, uint64(5), engine.GetViolationCount(InvariantBoundedResources))
}

func TestInvariant3_NoRetryStorm(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Test: Dial rate within limits
	assert.True(t, engine.CheckDialRate(30))
	assert.Equal(t, uint64(0), engine.GetViolationCount(InvariantNoRetryStorm))

	// Test: Excessive dial attempts
	assert.False(t, engine.CheckDialRate(61))
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantNoRetryStorm))

	// Test: Excessive reconnects
	assert.False(t, engine.CheckReconnectRate(31))
	assert.Equal(t, uint64(2), engine.GetViolationCount(InvariantNoRetryStorm))

	// Test: Excessive probes
	assert.False(t, engine.CheckProbeRate(121))
	assert.Equal(t, uint64(3), engine.GetViolationCount(InvariantNoRetryStorm))

	// Test: Backoff respected
	lastAttempt := time.Now().Add(-2 * time.Second)
	assert.True(t, engine.CheckBackoff(lastAttempt, 1*time.Second))

	// Test: Backoff violated
	lastAttempt = time.Now().Add(-500 * time.Millisecond)
	assert.False(t, engine.CheckBackoff(lastAttempt, 1*time.Second))
	assert.Equal(t, uint64(4), engine.GetViolationCount(InvariantNoRetryStorm))
}

func TestInvariant4_NoOscillation(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Test: Few changes - OK
	recentChanges := []time.Time{
		time.Now().Add(-10 * time.Second),
		time.Now().Add(-20 * time.Second),
	}
	assert.True(t, engine.CheckStateChangeRate(recentChanges))
	assert.Equal(t, uint64(0), engine.GetViolationCount(InvariantNoOscillation))

	// Test: Too many rapid changes - violates
	recentChanges = []time.Time{
		time.Now().Add(-5 * time.Second),
		time.Now().Add(-10 * time.Second),
		time.Now().Add(-15 * time.Second),
		time.Now().Add(-20 * time.Second),
		time.Now().Add(-25 * time.Second),
		time.Now().Add(-30 * time.Second), // 6 changes in window
	}
	assert.False(t, engine.CheckStateChangeRate(recentChanges))
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantNoOscillation))

	// Test: Old changes don't count
	recentChanges = []time.Time{
		time.Now().Add(-5 * time.Second),
		time.Now().Add(-70 * time.Second), // Outside window
		time.Now().Add(-80 * time.Second), // Outside window
	}
	assert.True(t, engine.CheckStateChangeRate(recentChanges))
}

func TestInvariant6_AuthBoundary(t *testing.T) {
	logger := zap.NewNop()
	localNodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(localNodeID, logger)

	remoteNode := crypto.NodeID{4, 5, 6}

	// Test: Valid auth - OK
	assert.True(t, engine.CheckAuthBoundary(remoteNode, true, false))
	assert.Equal(t, uint64(0), engine.GetViolationCount(InvariantAuthBoundary))

	// Test: Missing AddNode binding - violates
	assert.False(t, engine.CheckAuthBoundary(remoteNode, false, false))
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantAuthBoundary))

	// Test: Revoked node - violates
	assert.False(t, engine.CheckAuthBoundary(remoteNode, true, true))
	assert.Equal(t, uint64(2), engine.GetViolationCount(InvariantAuthBoundary))
}

func TestInvariant7_ForwardSecrecy(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Test: Recent rotation - OK
	lastRotation := time.Now().Add(-1 * time.Hour)
	maxAge := 24 * time.Hour
	assert.True(t, engine.CheckKeyRotation(lastRotation, maxAge))
	assert.Equal(t, uint64(0), engine.GetViolationCount(InvariantForwardSecrecy))

	// Test: Overdue rotation - violates
	lastRotation = time.Now().Add(-25 * time.Hour)
	assert.False(t, engine.CheckKeyRotation(lastRotation, maxAge))
	assert.Equal(t, uint64(1), engine.GetViolationCount(InvariantForwardSecrecy))
}

func TestViolationHandler(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	violations := make([]Violation, 0)
	engine.RegisterHandler(func(v *Violation) {
		violations = append(violations, *v)
	})

	// Trigger violations
	engine.CheckSelfRevocation(nodeID, "test")
	engine.CheckGossipQueueSize(10001)

	// Verify handler called
	require.Len(t, violations, 2)
	assert.Equal(t, InvariantNoSelfRevocation, violations[0].Type)
	assert.Equal(t, InvariantBoundedResources, violations[1].Type)
}

func TestGetRecentViolations(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Trigger some violations
	engine.CheckSelfRevocation(nodeID, "test1")
	engine.CheckGossipQueueSize(10001)
	engine.CheckDialRate(61)

	// Get recent violations
	recent := engine.GetRecentViolations(2)
	assert.Len(t, recent, 2)

	// Should be last 2
	assert.Equal(t, InvariantBoundedResources, recent[0].Type)
	assert.Equal(t, InvariantNoRetryStorm, recent[1].Type)
}

func TestGetStats(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Initial stats
	stats := engine.GetStats()
	assert.True(t, stats["enabled"].(bool))
	assert.Equal(t, 0, stats["total_violations"])

	// Trigger violations
	engine.CheckSelfRevocation(nodeID, "test")
	engine.CheckGossipQueueSize(10001)

	// Check updated stats
	stats = engine.GetStats()
	assert.Equal(t, 2, stats["total_violations"])

	counts := stats["violations_by_type"].(map[string]uint64)
	assert.Equal(t, uint64(1), counts["NO_SELF_REVOCATION"])
	assert.Equal(t, uint64(1), counts["BOUNDED_RESOURCES"])
}

func TestDisabled_NoViolations(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	engine.Disable()

	// Trigger violations (should be ignored)
	engine.CheckSelfRevocation(nodeID, "test")
	engine.CheckGossipQueueSize(10001)

	// No violations should be recorded
	stats := engine.GetStats()
	assert.Equal(t, 0, stats["total_violations"])
}

func TestViolationBounding(t *testing.T) {
	logger := zap.NewNop()
	nodeID := crypto.NodeID{1, 2, 3}
	engine := NewEngine(nodeID, logger)

	// Trigger > 1000 violations
	for i := 0; i < 1100; i++ {
		engine.CheckSelfRevocation(nodeID, "test")
	}

	// Should be bounded to 1000
	recent := engine.GetRecentViolations(2000)
	assert.LessOrEqual(t, len(recent), 1000)
}

func TestInvariantTypeString(t *testing.T) {
	assert.Equal(t, "NO_SELF_REVOCATION", InvariantNoSelfRevocation.String())
	assert.Equal(t, "BOUNDED_RESOURCES", InvariantBoundedResources.String())
	assert.Equal(t, "NO_RETRY_STORM", InvariantNoRetryStorm.String())
	assert.Equal(t, "NO_OSCILLATION", InvariantNoOscillation.String())
	assert.Equal(t, "CONTROL_PLANE_PRIORITY", InvariantControlPlanePriority.String())
	assert.Equal(t, "AUTH_BOUNDARY", InvariantAuthBoundary.String())
	assert.Equal(t, "FORWARD_SECRECY", InvariantForwardSecrecy.String())
}
