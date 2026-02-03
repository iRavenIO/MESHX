package controlplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Note: wrapAdminKey is defined in encoding_test.go

func TestNewAdminState(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, key.PublicKey), 10000)
	require.NoError(t, err)
	assert.NotNil(t, state)
	assert.Equal(t, uint64(0), state.MaxEpochSeen)
	assert.NotNil(t, state.Updates)
	assert.NotNil(t, state.Nodes)
	assert.NotNil(t, state.Revocations)
}

func TestNewAdminStateEmptyKey(t *testing.T) {
	_, err := NewAdminState(nil, 10000)
	assert.Error(t, err)
}

func TestApplyAddNodeUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	// Create an AddNode update
	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
		RegionTag:   "us-east",
		ASNTag:      "AS1234",
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)

	// Sign the update
	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	// Apply the update
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	// Verify the node was added
	node, err := state.GetNode(nodeKey.NodeID())
	require.NoError(t, err)
	assert.Equal(t, nodeKey.NodeID(), node.NodeID)
	assert.Equal(t, "relay", node.Role)
	assert.Equal(t, "us-east", node.RegionTag)

	// Verify authorization
	authState, err := state.IsAuthorized(nodeKey.NodeID())
	require.NoError(t, err)
	assert.Equal(t, AuthStateAuthorized, authState)
}

func TestApplyRevokeNodeUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	// First add a node
	addPayload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	addUpdate, err := NewAddNodeUpdate(1000, notBefore, notAfter, addPayload)
	require.NoError(t, err)
	err = SignUpdate(adminKey.PrivateKey, addUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(addUpdate)
	require.NoError(t, err)

	// Now revoke the node
	revokePayload := &RevokeNodePayload{
		NodeID: nodeKey.NodeID(),
		Reason: "test revocation",
	}

	revokeUpdate, err := NewRevokeNodeUpdate(1001, notBefore, notAfter, revokePayload)
	require.NoError(t, err)
	err = SignUpdate(adminKey.PrivateKey, revokeUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(revokeUpdate)
	require.NoError(t, err)

	// Verify the node is revoked
	assert.True(t, state.IsRevoked(nodeKey.NodeID()))

	authState, err := state.IsAuthorized(nodeKey.NodeID())
	require.NoError(t, err)
	assert.Equal(t, AuthStateRevoked, authState)
}

func TestDuplicateUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	// Apply once
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	// Apply again - should fail
	err = state.ApplyUpdate(update)
	assert.ErrorIs(t, err, ErrDuplicateUpdate)
}

func TestUpdateExpired(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	// Create an expired update
	notBefore := time.Now().Add(-48 * time.Hour)
	notAfter := time.Now().Add(-24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	// Apply should fail
	err = state.ApplyUpdate(update)
	assert.ErrorIs(t, err, ErrUpdateExpired)
}

func TestUpdateNotYetValid(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	// Create a future update
	notBefore := time.Now().Add(48 * time.Hour)
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)

	// Apply should fail
	err = state.ApplyUpdate(update)
	assert.ErrorIs(t, err, ErrUpdateNotYetValid)
}

func TestInvalidSignature(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	wrongKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	payload := &AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	update, err := NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)

	// Sign with wrong key
	err = SignUpdate(wrongKey.PrivateKey, update)
	require.NoError(t, err)

	// Apply should fail
	err = state.ApplyUpdate(update)
	assert.ErrorIs(t, err, ErrInvalidSignature)
}

func TestGetUpdateRange(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Add multiple updates
	for epoch := uint64(1000); epoch <= 1010; epoch++ {
		nodeKey, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		payload := &AddNodePayload{
			NodeID:      nodeKey.NodeID(),
			Role:        "relay",
			IdentityPub: nodeKey.PublicKey,
		}

		update, err := NewAddNodeUpdate(epoch, notBefore, notAfter, payload)
		require.NoError(t, err)
		err = SignUpdate(adminKey.PrivateKey, update)
		require.NoError(t, err)
		err = state.ApplyUpdate(update)
		require.NoError(t, err)
	}

	// Get range
	updates := state.GetUpdateRange(1002, 1005)
	assert.Len(t, updates, 4) // epochs 1002, 1003, 1004, 1005
}

func TestCleanupOldUpdates(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Small retention window
	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 5)
	require.NoError(t, err)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Add updates beyond retention window
	for epoch := uint64(1000); epoch <= 1020; epoch++ {
		nodeKey, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		payload := &AddNodePayload{
			NodeID:      nodeKey.NodeID(),
			Role:        "relay",
			IdentityPub: nodeKey.PublicKey,
		}

		update, err := NewAddNodeUpdate(epoch, notBefore, notAfter, payload)
		require.NoError(t, err)
		err = SignUpdate(adminKey.PrivateKey, update)
		require.NoError(t, err)
		err = state.ApplyUpdate(update)
		require.NoError(t, err)
	}

	// Should only retain last 5 epochs
	assert.LessOrEqual(t, len(state.Updates), 6) // Retention window + 1
}

func TestSetLatestSUH(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := NewAdminState(wrapAdminKey(t, adminKey.PublicKey), 10000)
	require.NoError(t, err)

	batch := &AdminBatch{
		BatchID:    "batch-001",
		EpochMin:   1000,
		EpochMax:   2000,
		MerkleRoot: []byte("test-root"),
		Timestamp:  time.Now(),
	}

	err = SignBatch(adminKey.PrivateKey, batch)
	require.NoError(t, err)

	err = state.SetLatestSUH(batch)
	require.NoError(t, err)

	latest := state.GetLatestSUH()
	assert.Equal(t, batch.BatchID, latest.BatchID)
}
