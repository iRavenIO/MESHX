package membership

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewNeighbor(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")
	assert.Equal(t, key.NodeID(), neighbor.NodeID)
	assert.Equal(t, "relay", neighbor.Role)
	assert.Equal(t, NeighborStateActive, neighbor.GetState())
	assert.Equal(t, 1.0, neighbor.GetReputation())
	assert.Equal(t, 0, neighbor.FailCount)
}

func TestNeighborStateTransitions(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	assert.Equal(t, NeighborStateActive, neighbor.GetState())

	neighbor.SetState(NeighborStateSuspect)
	assert.Equal(t, NeighborStateSuspect, neighbor.GetState())

	neighbor.SetState(NeighborStateFailed)
	assert.Equal(t, NeighborStateFailed, neighbor.GetState())
}

func TestNeighborPingPong(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	time.Sleep(10 * time.Millisecond)

	neighbor.UpdatePing()
	assert.True(t, neighbor.LastPing.After(neighbor.ConnectedAt))

	time.Sleep(10 * time.Millisecond)

	neighbor.UpdatePong()
	assert.True(t, neighbor.LastPong.After(neighbor.LastPing))
}

func TestNeighborFailCount(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	assert.Equal(t, 0, neighbor.FailCount)

	count := neighbor.IncrementFailCount()
	assert.Equal(t, 1, count)
	assert.Equal(t, 1, neighbor.FailCount)

	neighbor.IncrementFailCount()
	assert.Equal(t, 2, neighbor.FailCount)

	neighbor.ResetFailCount()
	assert.Equal(t, 0, neighbor.FailCount)
}

func TestNeighborReputation(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	assert.Equal(t, 1.0, neighbor.GetReputation())

	// Decrease reputation
	neighbor.UpdateReputation(-0.2)
	assert.Equal(t, 0.8, neighbor.GetReputation())

	// Increase reputation
	neighbor.UpdateReputation(0.1)
	assert.Equal(t, 0.9, neighbor.GetReputation())

	// Test floor (0)
	neighbor.UpdateReputation(-2.0)
	assert.Equal(t, 0.0, neighbor.GetReputation())

	// Test ceiling (1)
	neighbor.UpdateReputation(5.0)
	assert.Equal(t, 1.0, neighbor.GetReputation())
}

func TestNeighborIsHealthy(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	session := transport.NewSession(nil, key.NodeID(), logger)

	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	// Healthy: active state and reputation > 0.5
	assert.True(t, neighbor.IsHealthy())

	// Not healthy: low reputation
	neighbor.UpdateReputation(-0.6)
	assert.False(t, neighbor.IsHealthy())

	// Restore reputation
	neighbor.UpdateReputation(0.6)
	assert.True(t, neighbor.IsHealthy())

	// Not healthy: failed state
	neighbor.SetState(NeighborStateFailed)
	assert.False(t, neighbor.IsHealthy())
}

func TestNeighborStateString(t *testing.T) {
	assert.Equal(t, "connecting", NeighborStateConnecting.String())
	assert.Equal(t, "active", NeighborStateActive.String())
	assert.Equal(t, "suspect", NeighborStateSuspect.String())
	assert.Equal(t, "failed", NeighborStateFailed.String())
}

func TestNewNeighborManager(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	assert.NotNil(t, nm)
	assert.Equal(t, 0, nm.Count())
	assert.True(t, nm.NeedMoreNeighbors())
	assert.False(t, nm.AtMaxCapacity())
}

func TestNeighborManagerAddRemove(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	session := transport.NewSession(nil, key.NodeID(), logger)
	neighbor := NewNeighbor(key.NodeID(), session, "relay")

	// Add neighbor
	err = nm.AddNeighbor(neighbor)
	require.NoError(t, err)
	assert.Equal(t, 1, nm.Count())

	// Retrieve neighbor
	retrieved, exists := nm.GetNeighbor(key.NodeID())
	assert.True(t, exists)
	assert.Equal(t, key.NodeID(), retrieved.NodeID)

	// Remove neighbor
	nm.RemoveNeighbor(key.NodeID())
	assert.Equal(t, 0, nm.Count())

	_, exists = nm.GetNeighbor(key.NodeID())
	assert.False(t, exists)
}

func TestNeighborManagerMaxDegree(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(2, 3, logger)

	// Add 4 neighbors (exceeds max degree of 3)
	for i := 0; i < 4; i++ {
		key, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		session := transport.NewSession(nil, key.NodeID(), logger)
		neighbor := NewNeighbor(key.NodeID(), session, "relay")

		err = nm.AddNeighbor(neighbor)
		require.NoError(t, err)
	}

	// Should evict lowest reputation and keep max degree
	assert.LessOrEqual(t, nm.Count(), 3)
}

func TestNeighborManagerGetHealthyNeighbors(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	// Add healthy neighbor
	key1, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	session1 := transport.NewSession(nil, key1.NodeID(), logger)
	neighbor1 := NewNeighbor(key1.NodeID(), session1, "relay")
	err = nm.AddNeighbor(neighbor1)
	require.NoError(t, err)

	// Add unhealthy neighbor (low reputation)
	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	session2 := transport.NewSession(nil, key2.NodeID(), logger)
	neighbor2 := NewNeighbor(key2.NodeID(), session2, "relay")
	neighbor2.UpdateReputation(-0.6)
	err = nm.AddNeighbor(neighbor2)
	require.NoError(t, err)

	// Get healthy neighbors
	healthy := nm.GetHealthyNeighbors()
	assert.Len(t, healthy, 1)
	assert.Equal(t, key1.NodeID(), healthy[0].NodeID)
}

func TestNeighborManagerMaintainDegree(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(2, 3, logger)

	// Add failed neighbor
	key1, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	session1 := transport.NewSession(nil, key1.NodeID(), logger)
	neighbor1 := NewNeighbor(key1.NodeID(), session1, "relay")
	neighbor1.SetState(NeighborStateFailed)
	err = nm.AddNeighbor(neighbor1)
	require.NoError(t, err)

	// Add active neighbor
	key2, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	session2 := transport.NewSession(nil, key2.NodeID(), logger)
	neighbor2 := NewNeighbor(key2.NodeID(), session2, "relay")
	err = nm.AddNeighbor(neighbor2)
	require.NoError(t, err)

	assert.Equal(t, 2, nm.Count())

	// Maintain degree should remove failed neighbor
	nm.MaintainDegree()
	assert.Equal(t, 1, nm.Count())

	_, exists := nm.GetNeighbor(key1.NodeID())
	assert.False(t, exists)

	_, exists = nm.GetNeighbor(key2.NodeID())
	assert.True(t, exists)
}

func TestNeighborManagerNeedMore(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(3, 5, logger)

	assert.True(t, nm.NeedMoreNeighbors())

	// Add neighbors up to target degree
	for i := 0; i < 3; i++ {
		key, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		session := transport.NewSession(nil, key.NodeID(), logger)
		neighbor := NewNeighbor(key.NodeID(), session, "relay")
		err = nm.AddNeighbor(neighbor)
		require.NoError(t, err)
	}

	assert.False(t, nm.NeedMoreNeighbors())
	assert.False(t, nm.AtMaxCapacity())

	// Add more to reach max
	for i := 0; i < 2; i++ {
		key, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		session := transport.NewSession(nil, key.NodeID(), logger)
		neighbor := NewNeighbor(key.NodeID(), session, "relay")
		err = nm.AddNeighbor(neighbor)
		require.NoError(t, err)
	}

	assert.True(t, nm.AtMaxCapacity())
}

func TestNeighborManagerGetAllNeighbors(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	// Add neighbors
	nodeIDs := make([]crypto.NodeID, 0)
	for i := 0; i < 5; i++ {
		key, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		session := transport.NewSession(nil, key.NodeID(), logger)
		neighbor := NewNeighbor(key.NodeID(), session, "relay")
		err = nm.AddNeighbor(neighbor)
		require.NoError(t, err)

		nodeIDs = append(nodeIDs, key.NodeID())
	}

	all := nm.GetAllNeighbors()
	assert.Len(t, all, 5)

	// Verify all node IDs are present
	for _, nodeID := range nodeIDs {
		found := false
		for _, neighbor := range all {
			if neighbor.NodeID == nodeID {
				found = true
				break
			}
		}
		assert.True(t, found)
	}
}
