package adminstate

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	admincore "github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// convertAdminKeyForTest converts admin/core.AdminPublicKey to internal/adminkey.AdminPublicKey
func convertAdminKeyForTest(t *testing.T, coreKey *admincore.AdminPublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	require.NoError(t, err)
	return key
}

func setupTestAdminState(t *testing.T) (*AdminState, *admincore.AdminIdentity) {
	admin, err := admincore.GenerateAdminKey()
	require.NoError(t, err)

	config := DefaultConfig()
	config.StrictAuthorization = true

	state := NewAdminState(convertAdminKeyForTest(t, admin.PublicOnly()), config)
	return state, admin
}

func createTestNode(t *testing.T) (gossip.NodeID, ed25519.PublicKey) {
	pub, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	var nodeID gossip.NodeID
	copy(nodeID[:], pub)

	return nodeID, pub
}

func TestNewAdminState(t *testing.T) {
	state, _ := setupTestAdminState(t)

	assert.NotNil(t, state)
	assert.Equal(t, uint64(0), state.MaxEpoch())
	assert.Equal(t, 0, len(state.GetAllAuthorizedNodes()))
	assert.Equal(t, 0, len(state.GetAllRevokedNodes()))
}

func TestAdminState_ApplyAddNode(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// Create AddNode payload
	payload := &admincore.AddNodePayload{
		NodeID:       nodeID,
		PublicKey:    publicKey,
		Role:         admincore.NodeRoleRelay,
		RegionTag:    "us-west-1",
		ASNTag:       "AS12345",
		MaxBandwidth: 1000000000,
		Notes:        "Test node",
	}

	payloadBytes, err := admincore.EncodeAddNodePayload(payload)
	require.NoError(t, err)

	// Create and sign artifact
	artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes)
	err = artifact.Sign(admin)
	require.NoError(t, err)

	// Apply artifact
	err = state.ApplyArtifact(artifact)
	require.NoError(t, err)

	// Verify node is authorized
	assert.True(t, state.IsAuthorized(nodeID))
	assert.False(t, state.IsRevoked(nodeID))

	// Check role
	role, ok := state.RoleOf(nodeID)
	assert.True(t, ok)
	assert.Equal(t, admincore.NodeRoleRelay, role)

	// Check node info
	info, ok := state.GetNodeInfo(nodeID)
	assert.True(t, ok)
	assert.Equal(t, nodeID, info.NodeID)
	assert.Equal(t, "us-west-1", info.RegionTag)
	assert.Equal(t, uint64(1000000000), info.MaxBandwidth)

	// Check max epoch
	assert.Equal(t, uint64(1), state.MaxEpoch())
}

func TestAdminState_ApplyRevokeNode(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// First add the node
	addPayload := &admincore.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: publicKey,
		Role:      admincore.NodeRoleRelay,
	}
	addPayloadBytes, _ := admincore.EncodeAddNodePayload(addPayload)
	addArtifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, addPayloadBytes)
	addArtifact.Sign(admin)
	state.ApplyArtifact(addArtifact)

	assert.True(t, state.IsAuthorized(nodeID))

	// Now revoke it
	revokePayload := &admincore.RevokeNodePayload{
		NodeID: nodeID,
		Reason: "Test revocation",
	}
	revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
	revokeArtifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, 2, revokePayloadBytes)
	revokeArtifact.Sign(admin)

	err := state.ApplyArtifact(revokeArtifact)
	require.NoError(t, err)

	// Verify node is revoked
	assert.False(t, state.IsAuthorized(nodeID))
	assert.True(t, state.IsRevoked(nodeID))

	// Check revoke info
	revokeInfo, ok := state.GetRevokeInfo(nodeID)
	assert.True(t, ok)
	assert.Equal(t, nodeID, revokeInfo.NodeID)
	assert.Equal(t, "Test revocation", revokeInfo.Reason)

	// Check max epoch
	assert.Equal(t, uint64(2), state.MaxEpoch())
}

func TestAdminState_EpochMonotonicity(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// Apply epoch 2 first
	payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact2 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 2, payloadBytes)
	artifact2.Sign(admin)
	err := state.ApplyArtifact(artifact2)
	require.NoError(t, err)

	assert.Equal(t, uint64(2), state.MaxEpoch())

	// Try to apply epoch 1 (rollback) - should fail
	artifact1 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes)
	artifact1.Sign(admin)
	err = state.ApplyArtifact(artifact1)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "epoch rollback")

	// Max epoch should still be 2
	assert.Equal(t, uint64(2), state.MaxEpoch())

	// Stats should show invalid artifact
	stats := state.GetStats()
	assert.Equal(t, uint64(1), stats.InvalidArtifacts)
}

func TestAdminState_SignatureVerification(t *testing.T) {
	state, _ := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// Create artifact signed by wrong admin
	wrongAdmin, _ := admincore.GenerateAdminKey()

	payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes)
	artifact.Sign(wrongAdmin) // Wrong admin!

	// Should fail signature verification
	err := state.ApplyArtifact(artifact)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")

	// Stats should show invalid artifact
	stats := state.GetStats()
	assert.Equal(t, uint64(1), stats.InvalidArtifacts)
}

func TestAdminState_SplitViewDetection(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID1, publicKey1 := createTestNode(t)
	nodeID2, publicKey2 := createTestNode(t)

	// Apply artifact for node1 at epoch 1
	payload1 := &admincore.AddNodePayload{NodeID: nodeID1, PublicKey: publicKey1, Role: admincore.NodeRoleRelay}
	payloadBytes1, _ := admincore.EncodeAddNodePayload(payload1)
	artifact1 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes1)
	artifact1.Sign(admin)
	err := state.ApplyArtifact(artifact1)
	require.NoError(t, err)

	// Try to apply different artifact for node2 at same epoch 1 - should fail (split view)
	payload2 := &admincore.AddNodePayload{NodeID: nodeID2, PublicKey: publicKey2, Role: admincore.NodeRoleRelay}
	payloadBytes2, _ := admincore.EncodeAddNodePayload(payload2)
	artifact2 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes2)
	artifact2.Timestamp = artifact1.Timestamp.Add(1 * time.Second) // Different timestamp
	artifact2.Sign(admin)

	err = state.ApplyArtifact(artifact2)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "split-view")

	// Stats should show split-view alert
	stats := state.GetStats()
	assert.Equal(t, uint64(1), stats.SplitViewAlerts)
}

func TestAdminState_StrictAuthorization(t *testing.T) {
	state, _ := setupTestAdminState(t)
	nodeID, _ := createTestNode(t)

	// In strict mode, unknown nodes should NOT be authorized
	assert.False(t, state.IsAuthorized(nodeID))

	// Check role (should return false for unknown)
	_, ok := state.RoleOf(nodeID)
	assert.False(t, ok)
}

func TestAdminState_PermissiveMode(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()

	config := DefaultConfig()
	config.StrictAuthorization = false // Permissive mode

	state := NewAdminState(convertAdminKeyForTest(t, admin.PublicOnly()), config)
	nodeID, _ := createTestNode(t)

	// In permissive mode, unknown nodes are still NOT authorized
	// (authorization requires explicit AddNode artifact)
	assert.False(t, state.IsAuthorized(nodeID))
}

func TestAdminState_RevokedNodeCannotBeAdded(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// First revoke the node
	revokePayload := &admincore.RevokeNodePayload{NodeID: nodeID, Reason: "Preemptive revocation"}
	revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
	revokeArtifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, 1, revokePayloadBytes)
	revokeArtifact.Sign(admin)
	state.ApplyArtifact(revokeArtifact)

	assert.True(t, state.IsRevoked(nodeID))

	// Try to add it - should fail
	addPayload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
	addPayloadBytes, _ := admincore.EncodeAddNodePayload(addPayload)
	addArtifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 2, addPayloadBytes)
	addArtifact.Sign(admin)

	err := state.ApplyArtifact(addArtifact)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already revoked")

	// Node should still be revoked, not authorized
	assert.True(t, state.IsRevoked(nodeID))
	assert.False(t, state.IsAuthorized(nodeID))
}

func TestAdminState_GetArtifactsByEpochRange(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Add nodes at different epochs
	for epoch := uint64(1); epoch <= 5; epoch++ {
		nodeID, publicKey := createTestNode(t)
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, epoch, payloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	// Get artifacts for epochs 2-4
	artifacts := state.GetArtifactsByEpochRange(2, 4)
	assert.Equal(t, 3, len(artifacts))

	for _, artifact := range artifacts {
		assert.GreaterOrEqual(t, artifact.Epoch, uint64(2))
		assert.LessOrEqual(t, artifact.Epoch, uint64(4))
	}
}

func TestAdminState_GC(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Configure for aggressive GC
	state.config.MaxEpochs = 3
	state.config.MaxAge = 1 * time.Millisecond // Very short age

	// Add nodes at different epochs with old timestamps
	for epoch := uint64(1); epoch <= 10; epoch++ {
		nodeID, publicKey := createTestNode(t)
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, epoch, payloadBytes)
		// Make old timestamps
		artifact.Timestamp = time.Now().UTC().Add(-2 * time.Hour)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	assert.Equal(t, 10, state.GetStats().ArtifactsStored)

	// Wait to ensure artifacts are older than MaxAge
	time.Sleep(10 * time.Millisecond)

	// Run GC
	err := state.GC()
	require.NoError(t, err)

	// Should keep last 3 epochs (8, 9, 10)
	stats := state.GetStats()
	assert.LessOrEqual(t, stats.ArtifactsStored, 3)

	// Verify we can still get recent epochs
	artifacts := state.GetArtifactsByEpochRange(8, 10)
	assert.Equal(t, 3, len(artifacts))

	// Old epochs should be gone
	artifacts = state.GetArtifactsByEpochRange(1, 3)
	assert.Equal(t, 0, len(artifacts))
}

func TestAdminState_GC_RevocationsAlwaysKept(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Configure for aggressive GC
	state.config.MaxEpochs = 2
	state.config.MaxAge = 1 * time.Millisecond // Very short

	// Add revocation at epoch 1
	nodeID, _ := createTestNode(t)
	revokePayload := &admincore.RevokeNodePayload{NodeID: nodeID, Reason: "Test"}
	revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
	revokeArtifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, 1, revokePayloadBytes)
	revokeArtifact.Sign(admin)
	state.ApplyArtifact(revokeArtifact)

	// Add more artifacts to advance epoch
	for epoch := uint64(2); epoch <= 10; epoch++ {
		nodeID, publicKey := createTestNode(t)
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, epoch, payloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	time.Sleep(10 * time.Millisecond)

	// Run GC
	err := state.GC()
	require.NoError(t, err)

	// Revocation should still exist (epoch 1 artifact)
	artifacts := state.GetArtifactsByEpochRange(1, 1)
	assert.Equal(t, 1, len(artifacts))
	assert.Equal(t, admincore.ArtifactTypeRevokeNode, artifacts[0].Type)

	// Node should still be revoked
	assert.True(t, state.IsRevoked(nodeID))
}

func TestAdminState_ValidateArtifact(t *testing.T) {
	state, admin := setupTestAdminState(t)
	nodeID, publicKey := createTestNode(t)

	// Create valid artifact at epoch 5
	payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 5, payloadBytes)
	artifact.Sign(admin)

	// Validate (should pass)
	err := state.ValidateArtifact(artifact)
	assert.NoError(t, err)

	// Apply it
	state.ApplyArtifact(artifact)

	// Try to validate epoch 3 (rollback) - should fail
	artifact3 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 3, payloadBytes)
	artifact3.Sign(admin)
	err = state.ValidateArtifact(artifact3)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "epoch rollback")
}

func TestAdminState_GetAllAuthorizedNodes(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Add 5 nodes
	for i := 0; i < 5; i++ {
		nodeID, publicKey := createTestNode(t)
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, uint64(i+1), payloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	nodes := state.GetAllAuthorizedNodes()
	assert.Equal(t, 5, len(nodes))
}

func TestAdminState_GetAllRevokedNodes(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Revoke 3 nodes
	for i := 0; i < 3; i++ {
		nodeID, _ := createTestNode(t)
		revokePayload := &admincore.RevokeNodePayload{NodeID: nodeID, Reason: "Test"}
		revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, uint64(i+1), revokePayloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	nodes := state.GetAllRevokedNodes()
	assert.Equal(t, 3, len(nodes))
}

func TestAdminState_Stats(t *testing.T) {
	state, admin := setupTestAdminState(t)

	// Add 2 nodes
	for i := 0; i < 2; i++ {
		nodeID, publicKey := createTestNode(t)
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, uint64(i+1), payloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	// Revoke 1 node
	nodeID, _ := createTestNode(t)
	revokePayload := &admincore.RevokeNodePayload{NodeID: nodeID, Reason: "Test"}
	revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
	revokeArtifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, 3, revokePayloadBytes)
	revokeArtifact.Sign(admin)
	state.ApplyArtifact(revokeArtifact)

	stats := state.GetStats()
	assert.Equal(t, 2, stats.NodesAuthorized)
	assert.Equal(t, 1, stats.NodesRevoked)
	assert.Equal(t, 3, stats.ArtifactsStored)
	assert.Equal(t, uint64(3), stats.MaxEpochSeen)
}

// convertAdminKeyBench converts admin/core.AdminPublicKey for benchmark use
func convertAdminKeyBench(coreKey *admincore.AdminPublicKey) *adminkey.AdminPublicKey {
	key, _ := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	return key
}

func BenchmarkAdminState_ApplyArtifact(b *testing.B) {
	admin, _ := admincore.GenerateAdminKey()
	state := NewAdminState(convertAdminKeyBench(admin.PublicOnly()), DefaultConfig())

	// Pre-create artifacts
	artifacts := make([]*admincore.Artifact, b.N)
	for i := 0; i < b.N; i++ {
		nodeID, publicKey := createTestNode(&testing.T{})
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, uint64(i+1), payloadBytes)
		artifact.Sign(admin)
		artifacts[i] = artifact
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		state.ApplyArtifact(artifacts[i])
	}
}

func BenchmarkAdminState_IsAuthorized(b *testing.B) {
	admin, _ := admincore.GenerateAdminKey()
	state := NewAdminState(convertAdminKeyBench(admin.PublicOnly()), DefaultConfig())

	// Add 1000 nodes
	for i := 0; i < 1000; i++ {
		nodeID, publicKey := createTestNode(&testing.T{})
		payload := &admincore.AddNodePayload{NodeID: nodeID, PublicKey: publicKey, Role: admincore.NodeRoleRelay}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, uint64(i+1), payloadBytes)
		artifact.Sign(admin)
		state.ApplyArtifact(artifact)
	}

	testNodeID, _ := createTestNode(&testing.T{})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		state.IsAuthorized(testNodeID)
	}
}
