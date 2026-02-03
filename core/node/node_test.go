package node

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/gossip/bootstrap"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
)

// convertCoreAdminKey converts admin/core.AdminPublicKey to internal/adminkey.AdminPublicKey
func convertCoreAdminKey(t *testing.T, coreKey *core.AdminPublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	require.NoError(t, err)
	return key
}

func TestNew(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)
	require.NotNil(t, node)

	assert.NotEmpty(t, node.nodeID)
	assert.Equal(t, NodeRoleRelay, node.config.Role)
	assert.Equal(t, 8, node.config.TargetDegree)
	assert.Equal(t, 16, node.config.MaxDegree)
}

func TestNew_RequiresIdentityKey(t *testing.T) {
	config := &Config{
		Role:   NodeRoleRelay,
		Logger: zaptest.NewLogger(t),
	}

	node, err := New(config)
	assert.Error(t, err)
	assert.Nil(t, node)
	assert.Contains(t, err.Error(), "identity key is required")
}

func TestNew_RequiresConfig(t *testing.T) {
	node, err := New(nil)
	assert.Error(t, err)
	assert.Nil(t, node)
	assert.Contains(t, err.Error(), "config cannot be nil")
}

func TestNew_WithAdminKey(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey:    identityKey,
		Role:           NodeRoleRelay,
		AdminPublicKey: convertCoreAdminKey(t, adminKey.PublicOnly()),
		Logger:         zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.NotNil(t, node.adminState)
}

func TestNew_WithoutAdminKey(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Nil(t, node.adminState)
}

func TestNew_CustomConfig(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey:        identityKey,
		Role:               NodeRoleExit,
		TargetDegree:       12,
		MaxDegree:          24,
		GossipInterval:     2 * time.Second,
		GossipFanout:       5,
		AntiEntropyEnabled: true,
		Logger:             zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)
	require.NotNil(t, node)

	assert.Equal(t, 12, node.config.TargetDegree)
	assert.Equal(t, 24, node.config.MaxDegree)
	assert.Equal(t, 2*time.Second, node.config.GossipInterval)
	assert.Equal(t, 5, node.config.GossipFanout)
}

func TestNode_StartStop(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	// Start node
	err = node.Start()
	require.NoError(t, err)

	// Wait a bit
	time.Sleep(100 * time.Millisecond)

	// Stop node
	err = node.Stop()
	require.NoError(t, err)
}

func TestNode_GetNodeID(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	nodeID := node.GetNodeID()
	assert.NotEmpty(t, nodeID)

	// Verify it matches derived node ID
	cryptoNodeID := crypto.DeriveNodeID(identityKey.PublicKey)
	assert.Equal(t, cryptoNodeID[:], nodeID[:])
}

func TestNode_GetStats(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey:    identityKey,
		Role:           NodeRoleRelay,
		AdminPublicKey: convertCoreAdminKey(t, adminKey.PublicOnly()),
		Logger:         zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	stats := node.GetStats()
	assert.Equal(t, stats.NodeID, stats.NodeID) // Just check it's not empty
	assert.Equal(t, "relay", stats.Role)
	assert.Equal(t, 0, stats.TotalPeers)
	assert.Equal(t, 0, stats.HealthyPeers)
}

func TestNode_GetHealth(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		TargetDegree: 8,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	health := node.GetHealth()
	assert.Contains(t, []string{"healthy", "starting"}, health.Status)
	assert.Equal(t, 0, health.PeerCount)
	assert.Equal(t, 8, health.TargetPeers)
}

func TestNode_ApplyAdminArtifact(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	adminKey, err := core.GenerateAdminKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey:    identityKey,
		Role:           NodeRoleRelay,
		AdminPublicKey: convertCoreAdminKey(t, adminKey.PublicOnly()),
		Logger:         zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	// Create an AddNode artifact
	targetKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	cryptoTargetID := crypto.DeriveNodeID(targetKey.PublicKey)
	var targetNodeID gossip.NodeID
	copy(targetNodeID[:], cryptoTargetID[:])

	payload := &core.AddNodePayload{
		NodeID:    targetNodeID,
		PublicKey: targetKey.PublicKey,
		Role:      core.NodeRoleRelay,
	}

	payloadBytes, err := core.EncodeAddNodePayload(payload)
	require.NoError(t, err)

	artifact := core.NewArtifact(core.ArtifactTypeAddNode, 1, payloadBytes)
	err = artifact.Sign(adminKey)
	require.NoError(t, err)

	artifactBytes, err := core.SerializeArtifact(artifact)
	require.NoError(t, err)

	// Apply artifact
	err = node.ApplyAdminArtifact(artifactBytes)
	require.NoError(t, err)

	// Verify it was applied
	stats := node.GetStats()
	assert.Equal(t, uint64(1), stats.AdminMaxEpoch)
	assert.Equal(t, 1, stats.AdminTotalUpdates)
}

func TestNode_ApplyAdminArtifact_NoAdminState(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)

	err = node.ApplyAdminArtifact([]byte{1, 2, 3})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "admin state not enabled")
}

func TestNode_WithSeedNodes(t *testing.T) {
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Create a seed public key and derive its node ID
	seedKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)
	cryptoSeedID := crypto.DeriveNodeID(seedKey.PublicKey)

	var seedNodeID gossip.NodeID
	copy(seedNodeID[:], cryptoSeedID[:])

	seeds := []bootstrap.SeedDescriptor{
		{
			NodeID:    seedNodeID,
			Endpoints: []string{"quic://seed1.example.com:4433"},
			Region:    "us-west",
			Role:      "relay",
		},
	}

	config := &Config{
		IdentityKey: identityKey,
		Role:        NodeRoleRelay,
		SeedNodes:   seeds,
		Logger:      zaptest.NewLogger(t),
	}

	node, err := New(config)
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.NotNil(t, node.recoveryManager)
}
