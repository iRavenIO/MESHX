package adminstate

import (
	"testing"

	admincore "github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// convertAdminKey converts admin/core.AdminPublicKey to internal/adminkey.AdminPublicKey
func convertAdminKey(t *testing.T, coreKey *admincore.AdminPublicKey) *adminkey.AdminPublicKey {
	key, err := adminkey.NewAdminPublicKeyFromBytes(coreKey.Bytes())
	require.NoError(t, err)
	return key
}

func TestNewArtifactHandler(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	require.NotNil(t, handler)
	assert.Equal(t, state, handler.adminState)
}

func TestArtifactHandler_ProcessArtifactMessage_AllValid(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Create 3 valid AddNode artifacts
	artifacts := make([][]byte, 3)
	for i := 0; i < 3; i++ {
		nodeID := gossip.NodeID{byte(i + 1)}
		pubKey := make([]byte, 32)
		pubKey[0] = byte(i + 1) // Unique public key
		payload := &admincore.AddNodePayload{
			NodeID:    nodeID,
			PublicKey: pubKey,
			Role:      admincore.NodeRoleRelay,
		}
		payloadBytes, _ := admincore.EncodeAddNodePayload(payload)

		artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, uint64(i+1), payloadBytes)
		artifact.Sign(admin)

		serialized, err := admincore.SerializeArtifact(artifact)
		require.NoError(t, err)
		artifacts[i] = serialized
	}

	// Create AdminArtifactMessage
	msg, err := gossip.NewAdminArtifactMessage(artifacts)
	require.NoError(t, err)

	// Process
	result, err := handler.ProcessArtifactMessage(msg)
	require.NoError(t, err)

	// Debug: print errors if any
	if len(result.Errors) > 0 {
		t.Logf("Errors: %+v", result.Errors)
	}

	// Verify
	assert.Equal(t, 3, result.Total)
	assert.Equal(t, 3, result.Applied)
	assert.Equal(t, 0, result.Rejected)
	assert.True(t, result.AllApplied())
	assert.True(t, result.AnyApplied())
}

func TestArtifactHandler_ProcessArtifactMessage_NilMessage(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Process nil message
	result, err := handler.ProcessArtifactMessage(nil)

	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "cannot be nil")
}

func TestArtifactHandler_ProcessArtifactMessage_PartialSuccess(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Create 2 valid and 1 invalid artifact
	artifacts := make([][]byte, 3)

	// Artifact 1: Valid (epoch 1)
	nodeID1 := gossip.NodeID{1}
	pubKey1 := make([]byte, 32)
	pubKey1[0] = 1
	payload1 := &admincore.AddNodePayload{
		NodeID:    nodeID1,
		PublicKey: pubKey1,
		Role:      admincore.NodeRoleRelay,
	}
	payloadBytes1, _ := admincore.EncodeAddNodePayload(payload1)
	artifact1 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes1)
	artifact1.Sign(admin)
	artifacts[0], _ = admincore.SerializeArtifact(artifact1)

	// Artifact 2: Invalid (malformed)
	artifacts[1] = []byte{0xFF, 0xFF, 0xFF} // Garbage data

	// Artifact 3: Valid (epoch 2)
	nodeID2 := gossip.NodeID{2}
	pubKey2 := make([]byte, 32)
	pubKey2[0] = 2
	payload2 := &admincore.AddNodePayload{
		NodeID:    nodeID2,
		PublicKey: pubKey2,
		Role:      admincore.NodeRoleRelay,
	}
	payloadBytes2, _ := admincore.EncodeAddNodePayload(payload2)
	artifact2 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 2, payloadBytes2)
	artifact2.Sign(admin)
	artifacts[2], _ = admincore.SerializeArtifact(artifact2)

	// Create message
	msg := &gossip.AdminArtifactMessage{
		Artifacts: artifacts,
		TotalSize: len(artifacts[0]) + len(artifacts[1]) + len(artifacts[2]),
	}

	// Process
	result, err := handler.ProcessArtifactMessage(msg)
	require.NoError(t, err)

	// Verify
	assert.Equal(t, 3, result.Total)
	assert.Equal(t, 2, result.Applied)
	assert.Equal(t, 1, result.Rejected)
	assert.False(t, result.AllApplied())
	assert.True(t, result.AnyApplied())
	assert.Contains(t, result.Errors[1], "deserialize")
}

func TestArtifactHandler_ProcessArtifactMessage_Duplicates(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Create artifact at epoch 1
	nodeID := gossip.NodeID{1}
	pubKey := make([]byte, 32)
	pubKey[0] = 1
	payload := &admincore.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: pubKey,
		Role:      admincore.NodeRoleRelay,
	}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes)
	artifact.Sign(admin)
	serialized, _ := admincore.SerializeArtifact(artifact)

	// First application
	msg1, _ := gossip.NewAdminArtifactMessage([][]byte{serialized})
	result1, err := handler.ProcessArtifactMessage(msg1)
	require.NoError(t, err)
	assert.Equal(t, 1, result1.Applied)

	// Second application (duplicate epoch - same artifact ID)
	// This should be idempotent - not rejected, just no-op
	msg2, _ := gossip.NewAdminArtifactMessage([][]byte{serialized})
	result2, err := handler.ProcessArtifactMessage(msg2)
	require.NoError(t, err)
	// Same artifact ID means it's already applied - should succeed but not change state
	assert.Equal(t, 1, result2.Applied) // Idempotent
	assert.Equal(t, 0, result2.Rejected)
}

func TestArtifactHandler_ProcessArtifactMessage_EpochRollback(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Apply artifact at epoch 10
	nodeID := gossip.NodeID{1}
	pubKey := make([]byte, 32)
	pubKey[0] = 1
	payload := &admincore.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: pubKey,
		Role:      admincore.NodeRoleRelay,
	}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact10 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 10, payloadBytes)
	artifact10.Sign(admin)
	serialized10, _ := admincore.SerializeArtifact(artifact10)

	msg10, _ := gossip.NewAdminArtifactMessage([][]byte{serialized10})
	result10, err := handler.ProcessArtifactMessage(msg10)
	require.NoError(t, err)
	assert.Equal(t, 1, result10.Applied)

	// Try to apply artifact at epoch 5 (rollback)
	artifact5 := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 5, payloadBytes)
	artifact5.Sign(admin)
	serialized5, _ := admincore.SerializeArtifact(artifact5)

	msg5, _ := gossip.NewAdminArtifactMessage([][]byte{serialized5})
	result5, err := handler.ProcessArtifactMessage(msg5)
	require.NoError(t, err)
	assert.Equal(t, 0, result5.Applied)
	assert.Equal(t, 1, result5.Rejected)
	assert.Contains(t, result5.Errors[0], "epoch rollback")
}

func TestArtifactHandler_ProcessArtifactMessage_InvalidSignature(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	wrongAdmin, _ := admincore.GenerateAdminKey() // Different admin key
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	// Create artifact signed by wrong admin
	nodeID := gossip.NodeID{1}
	pubKey := make([]byte, 32)
	pubKey[0] = 1
	payload := &admincore.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: pubKey,
		Role:      admincore.NodeRoleRelay,
	}
	payloadBytes, _ := admincore.EncodeAddNodePayload(payload)
	artifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, payloadBytes)
	artifact.Sign(wrongAdmin) // Wrong signature
	serialized, _ := admincore.SerializeArtifact(artifact)

	// Process
	msg, _ := gossip.NewAdminArtifactMessage([][]byte{serialized})
	result, err := handler.ProcessArtifactMessage(msg)
	require.NoError(t, err)

	// Verify rejection
	assert.Equal(t, 0, result.Applied)
	assert.Equal(t, 1, result.Rejected)
	assert.Contains(t, result.Errors[0], "signature verification failed")
}

func TestProcessResult_ClassifyErrors(t *testing.T) {
	result := &ProcessResult{
		Total:    5,
		Applied:  2,
		Rejected: 3,
		Errors: map[int]string{
			0: "invalid signature: verification failed",
			1: "epoch rollback: current=10, artifact=5",
			2: "already applied: epoch 3",
		},
	}

	classification := result.ClassifyErrors()

	assert.Equal(t, 1, classification.Invalid)
	assert.Equal(t, 1, classification.Stale)
	assert.Equal(t, 1, classification.Duplicate)
	assert.Equal(t, 0, classification.Other)
}

func TestProcessResult_AllApplied(t *testing.T) {
	// All applied
	result1 := &ProcessResult{Total: 3, Applied: 3, Rejected: 0}
	assert.True(t, result1.AllApplied())

	// Partial
	result2 := &ProcessResult{Total: 3, Applied: 2, Rejected: 1}
	assert.False(t, result2.AllApplied())

	// None applied
	result3 := &ProcessResult{Total: 3, Applied: 0, Rejected: 3}
	assert.False(t, result3.AllApplied())
}

func TestProcessResult_AnyApplied(t *testing.T) {
	// Some applied
	result1 := &ProcessResult{Total: 3, Applied: 1, Rejected: 2}
	assert.True(t, result1.AnyApplied())

	// None applied
	result2 := &ProcessResult{Total: 3, Applied: 0, Rejected: 3}
	assert.False(t, result2.AnyApplied())
}

func TestArtifactHandler_ProcessArtifactMessage_Revocation(t *testing.T) {
	admin, _ := admincore.GenerateAdminKey()
	adminPubKey := convertAdminKey(t, admin.PublicOnly())
	state := NewAdminState(adminPubKey, DefaultConfig())
	handler := NewArtifactHandler(state)

	nodeID := gossip.NodeID{1}
	pubKey := make([]byte, 32)
	pubKey[0] = 1

	// Add node
	addPayload := &admincore.AddNodePayload{
		NodeID:    nodeID,
		PublicKey: pubKey,
		Role:      admincore.NodeRoleRelay,
	}
	addPayloadBytes, _ := admincore.EncodeAddNodePayload(addPayload)
	addArtifact := admincore.NewArtifact(admincore.ArtifactTypeAddNode, 1, addPayloadBytes)
	addArtifact.Sign(admin)
	addSerialized, _ := admincore.SerializeArtifact(addArtifact)

	msg1, _ := gossip.NewAdminArtifactMessage([][]byte{addSerialized})
	result1, err1 := handler.ProcessArtifactMessage(msg1)
	require.NoError(t, err1)
	if len(result1.Errors) > 0 {
		t.Logf("AddNode errors: %+v", result1.Errors)
	}
	assert.Equal(t, 1, result1.Applied)
	assert.True(t, state.IsAuthorized(nodeID))

	// Revoke node
	revokePayload := &admincore.RevokeNodePayload{
		NodeID: nodeID,
		Reason: "test revocation",
	}
	revokePayloadBytes, _ := admincore.EncodeRevokeNodePayload(revokePayload)
	revokeArtifact := admincore.NewArtifact(admincore.ArtifactTypeRevokeNode, 2, revokePayloadBytes)
	revokeArtifact.Sign(admin)
	revokeSerialized, _ := admincore.SerializeArtifact(revokeArtifact)

	msg2, _ := gossip.NewAdminArtifactMessage([][]byte{revokeSerialized})
	result2, err := handler.ProcessArtifactMessage(msg2)
	require.NoError(t, err)
	if len(result2.Errors) > 0 {
		t.Logf("Revocation errors: %+v", result2.Errors)
	}
	assert.Equal(t, 1, result2.Applied)
	assert.True(t, state.IsRevoked(nodeID))
	assert.False(t, state.IsAuthorized(nodeID))
}
