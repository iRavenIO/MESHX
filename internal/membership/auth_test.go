package membership

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewAuthorizer(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	assert.NotNil(t, authorizer)
}

func TestAuthorizeSuccess(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node to state
	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	update, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	err = authorizer.Authorize(nodeKey.NodeID())
	assert.NoError(t, err)
}

func TestAuthorizeUnknownNode(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	unknownKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	err = authorizer.Authorize(unknownKey.NodeID())
	assert.ErrorIs(t, err, ErrAuthorizationFailed)
}

func TestAuthorizeRevokedNode(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node
	addPayload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	addUpdate, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, addPayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, addUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(addUpdate)
	require.NoError(t, err)

	// Revoke node
	revokePayload := &controlplane.RevokeNodePayload{
		NodeID: nodeKey.NodeID(),
		Reason: "test",
	}
	revokeUpdate, err := controlplane.NewRevokeNodeUpdate(1001, notBefore, notAfter, revokePayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, revokeUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(revokeUpdate)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	err = authorizer.Authorize(nodeKey.NodeID())
	assert.ErrorIs(t, err, ErrNodeRevokedException)
}

func TestIsRevoked(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	// Not revoked initially
	assert.False(t, authorizer.IsRevoked(nodeKey.NodeID()))

	// Add and revoke
	addPayload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	addUpdate, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, addPayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, addUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(addUpdate)
	require.NoError(t, err)

	revokePayload := &controlplane.RevokeNodePayload{
		NodeID: nodeKey.NodeID(),
		Reason: "test",
	}
	revokeUpdate, err := controlplane.NewRevokeNodeUpdate(1001, notBefore, notAfter, revokePayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, revokeUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(revokeUpdate)
	require.NoError(t, err)

	// Now revoked
	assert.True(t, authorizer.IsRevoked(nodeKey.NodeID()))
}

func TestGetNodeInfo(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node
	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
		RegionTag:   "us-west",
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	update, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	info, err := authorizer.GetNodeInfo(nodeKey.NodeID())
	require.NoError(t, err)
	assert.Equal(t, nodeKey.NodeID(), info.NodeID)
	assert.Equal(t, "relay", info.Role)
	assert.Equal(t, "us-west", info.RegionTag)
}

func TestValidateRole(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Add node as relay
	payload := &controlplane.AddNodePayload{
		NodeID:      nodeKey.NodeID(),
		Role:        "relay",
		IdentityPub: nodeKey.PublicKey,
	}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)
	update, err := controlplane.NewAddNodeUpdate(1000, notBefore, notAfter, payload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, update)
	require.NoError(t, err)
	err = state.ApplyUpdate(update)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	// Correct role
	err = authorizer.ValidateRole(nodeKey.NodeID(), "relay")
	assert.NoError(t, err)

	// Wrong role
	err = authorizer.ValidateRole(nodeKey.NodeID(), "exit")
	assert.Error(t, err)
}

func TestGetAuthorizedNodes(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Add 3 nodes
	nodeKeys := make([]*crypto.IdentityKey, 3)
	for i := 0; i < 3; i++ {
		nodeKeys[i], err = crypto.GenerateIdentityKey()
		require.NoError(t, err)

		payload := &controlplane.AddNodePayload{
			NodeID:      nodeKeys[i].NodeID(),
			Role:        "relay",
			IdentityPub: nodeKeys[i].PublicKey,
		}
		update, err := controlplane.NewAddNodeUpdate(uint64(1000+i), notBefore, notAfter, payload)
		require.NoError(t, err)
		err = controlplane.SignUpdate(adminKey.PrivateKey, update)
		require.NoError(t, err)
		err = state.ApplyUpdate(update)
		require.NoError(t, err)
	}

	// Revoke one
	revokePayload := &controlplane.RevokeNodePayload{
		NodeID: nodeKeys[1].NodeID(),
		Reason: "test",
	}
	revokeUpdate, err := controlplane.NewRevokeNodeUpdate(2000, notBefore, notAfter, revokePayload)
	require.NoError(t, err)
	err = controlplane.SignUpdate(adminKey.PrivateKey, revokeUpdate)
	require.NoError(t, err)
	err = state.ApplyUpdate(revokeUpdate)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	// Should return 2 authorized nodes (not revoked)
	authorized := authorizer.GetAuthorizedNodes()
	assert.Len(t, authorized, 2)
}

func TestGetAuthorizedNodesByRole(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Add 2 relays and 1 exit
	roles := []string{"relay", "relay", "exit"}
	for i, role := range roles {
		nodeKey, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)

		payload := &controlplane.AddNodePayload{
			NodeID:      nodeKey.NodeID(),
			Role:        role,
			IdentityPub: nodeKey.PublicKey,
		}
		update, err := controlplane.NewAddNodeUpdate(uint64(1000+i), notBefore, notAfter, payload)
		require.NoError(t, err)
		err = controlplane.SignUpdate(adminKey.PrivateKey, update)
		require.NoError(t, err)
		err = state.ApplyUpdate(update)
		require.NoError(t, err)
	}

	logger, _ := zap.NewDevelopment()
	authorizer := NewAuthorizer(state, logger)

	// Get relays
	relays := authorizer.GetAuthorizedNodesByRole("relay")
	assert.Len(t, relays, 2)

	// Get exits
	exits := authorizer.GetAuthorizedNodesByRole("exit")
	assert.Len(t, exits, 1)

	// Get clients (none)
	clients := authorizer.GetAuthorizedNodesByRole("client")
	assert.Len(t, clients, 0)
}
