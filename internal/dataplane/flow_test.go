package dataplane

import (
	"testing"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateFlowID(t *testing.T) {
	id1, err := GenerateFlowID()
	require.NoError(t, err)
	assert.Len(t, id1.Bytes(), 16)

	id2, err := GenerateFlowID()
	require.NoError(t, err)

	// Should be different
	assert.NotEqual(t, id1, id2)
}

func TestFlowIDFromBytes(t *testing.T) {
	original, err := GenerateFlowID()
	require.NoError(t, err)

	bytes := original.Bytes()
	restored, err := FlowIDFromBytes(bytes)
	require.NoError(t, err)

	assert.Equal(t, original, restored)
}

func TestNewFlow(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	flow := NewFlow(flowID, FlowRoleClient, exitNode.NodeID(), "example.com:80", FlowModeStream)

	assert.Equal(t, flowID, flow.FlowID)
	assert.Equal(t, FlowRoleClient, flow.Role)
	assert.Equal(t, FlowStateSetup, flow.State)
	assert.Equal(t, exitNode.NodeID(), flow.ExitNode)
	assert.Equal(t, "example.com:80", flow.Dest)
	assert.Equal(t, FlowModeStream, flow.Mode)
}

func TestFlowSetE2EKeys(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	flow := NewFlow(flowID, FlowRoleClient, exitNode.NodeID(), "example.com:80", FlowModeStream)

	masterKey := make([]byte, 32)
	for i := range masterKey {
		masterKey[i] = byte(i)
	}

	err = flow.SetE2EKeys(masterKey)
	require.NoError(t, err)

	assert.NotNil(t, flow.E2EMasterKey)
	assert.NotNil(t, flow.CK_up)
	assert.NotNil(t, flow.CK_down)
	assert.NotEqual(t, flow.CK_up, flow.CK_down)
}

func TestFlowGetNextSeq(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	flow := NewFlow(flowID, FlowRoleClient, exitNode.NodeID(), "example.com:80", FlowModeStream)

	// Test upstream sequencing
	seq1 := flow.GetNextSeq(true)
	assert.Equal(t, uint64(0), seq1)

	seq2 := flow.GetNextSeq(true)
	assert.Equal(t, uint64(1), seq2)

	// Test downstream sequencing
	seq3 := flow.GetNextSeq(false)
	assert.Equal(t, uint64(0), seq3)

	seq4 := flow.GetNextSeq(false)
	assert.Equal(t, uint64(1), seq4)
}

func TestFlowUpdateStats(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	flow := NewFlow(flowID, FlowRoleClient, exitNode.NodeID(), "example.com:80", FlowModeStream)

	flow.UpdateStats(true, 1000, 1)
	assert.Equal(t, uint64(1000), flow.BytesSent)
	assert.Equal(t, uint64(1), flow.ChunksSent)

	flow.UpdateStats(false, 500, 1)
	assert.Equal(t, uint64(500), flow.BytesReceived)
	assert.Equal(t, uint64(1), flow.ChunksReceived)
}

func TestFlowState(t *testing.T) {
	flowID, err := GenerateFlowID()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	flow := NewFlow(flowID, FlowRoleClient, exitNode.NodeID(), "example.com:80", FlowModeStream)

	assert.Equal(t, FlowStateSetup, flow.GetState())

	flow.SetState(FlowStateActive)
	assert.Equal(t, FlowStateActive, flow.GetState())

	flow.SetState(FlowStateClosed)
	assert.Equal(t, FlowStateClosed, flow.GetState())
}

func TestFlowManager(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 10)
	assert.NotNil(t, manager)
	assert.Equal(t, 0, manager.Count())
}

func TestFlowManagerCreateFlow(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 10)

	flow, err := manager.CreateFlow(exitNode.NodeID(), "example.com:80", FlowModeStream)
	require.NoError(t, err)
	assert.NotNil(t, flow)

	assert.Equal(t, 1, manager.Count())
}

func TestFlowManagerGetFlow(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 10)

	flow, err := manager.CreateFlow(exitNode.NodeID(), "example.com:80", FlowModeStream)
	require.NoError(t, err)

	retrieved, err := manager.GetFlow(flow.FlowID)
	require.NoError(t, err)
	assert.Equal(t, flow.FlowID, retrieved.FlowID)
}

func TestFlowManagerRemoveFlow(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 10)

	flow, err := manager.CreateFlow(exitNode.NodeID(), "example.com:80", FlowModeStream)
	require.NoError(t, err)

	assert.Equal(t, 1, manager.Count())

	manager.RemoveFlow(flow.FlowID)
	assert.Equal(t, 0, manager.Count())

	_, err = manager.GetFlow(flow.FlowID)
	assert.ErrorIs(t, err, ErrFlowNotFound)
}

func TestFlowManagerMaxFlows(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 2)

	// Create 2 flows (max)
	_, err = manager.CreateFlow(exitNode.NodeID(), "example.com:80", FlowModeStream)
	require.NoError(t, err)

	_, err = manager.CreateFlow(exitNode.NodeID(), "example.com:443", FlowModeStream)
	require.NoError(t, err)

	// Third should fail
	_, err = manager.CreateFlow(exitNode.NodeID(), "example.com:8080", FlowModeStream)
	assert.Error(t, err)
}

func TestFlowManagerCleanupClosed(t *testing.T) {
	localNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	exitNode, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	manager := NewFlowManager(localNode.NodeID(), FlowRoleClient, 10)

	// Create flows
	flow1, err := manager.CreateFlow(exitNode.NodeID(), "example.com:80", FlowModeStream)
	require.NoError(t, err)

	flow2, err := manager.CreateFlow(exitNode.NodeID(), "example.com:443", FlowModeStream)
	require.NoError(t, err)

	// Close one flow
	flow1.SetState(FlowStateClosed)

	assert.Equal(t, 2, manager.Count())

	// Cleanup
	removed := manager.CleanupClosed()
	assert.Equal(t, 1, removed)
	assert.Equal(t, 1, manager.Count())

	// Flow2 should still exist
	_, err = manager.GetFlow(flow2.FlowID)
	assert.NoError(t, err)

	// Flow1 should be gone
	_, err = manager.GetFlow(flow1.FlowID)
	assert.ErrorIs(t, err, ErrFlowNotFound)
}

func TestGenerateX25519KeyPair(t *testing.T) {
	kp, err := GenerateX25519KeyPair()
	require.NoError(t, err)
	assert.Len(t, kp.PublicKey, 32)
	assert.Len(t, kp.PrivateKey, 32)
}

func TestDeriveSharedSecret(t *testing.T) {
	kp1, err := GenerateX25519KeyPair()
	require.NoError(t, err)

	kp2, err := GenerateX25519KeyPair()
	require.NoError(t, err)

	// Derive from both sides
	secret1, err := DeriveSharedSecret(kp1.PrivateKey, kp2.PublicKey)
	require.NoError(t, err)

	secret2, err := DeriveSharedSecret(kp2.PrivateKey, kp1.PublicKey)
	require.NoError(t, err)

	// Should be equal
	assert.Equal(t, secret1, secret2)
	assert.Len(t, secret1, 32)
}

func TestUint64Conversion(t *testing.T) {
	val := uint64(0x123456789ABCDEF0)

	bytes := Uint64ToBytes(val)
	assert.Len(t, bytes, 8)

	restored := BytesToUint64(bytes)
	assert.Equal(t, val, restored)
}
