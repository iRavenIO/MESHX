package membership

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewEndpointClaim(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	endpoint := &EndpointClaim{
		Address:  "192.168.1.1",
		Port:     9000,
		Protocol: "quic",
	}

	claim, err := NewEndpointClaim(key.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, ClaimTypeEndpoint, claim.Type)
	assert.Equal(t, key.NodeID(), claim.Issuer)
	assert.Equal(t, 1*time.Hour, claim.TTL)
}

func TestNewCapacityClaim(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	capacity := &CapacityClaim{
		MaxFlows:     100,
		CurrentFlows: 50,
		Bandwidth:    1000.0,
		CPU:          50.0,
		Memory:       60.0,
	}

	claim, err := NewCapacityClaim(key.NodeID(), capacity, 1*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, ClaimTypeCapacity, claim.Type)
}

func TestSignClaim(t *testing.T) {
	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}

	claim, err := NewEndpointClaim(key.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)

	err = SignClaim(claim, key)
	require.NoError(t, err)
	assert.NotEmpty(t, claim.Signature)
}

func TestValidateClaim(t *testing.T) {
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
	store := NewClaimStore(state, 2, logger)

	// Create and sign claim
	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)
	err = SignClaim(claim, nodeKey)
	require.NoError(t, err)

	// Validate
	err = store.ValidateClaim(claim)
	assert.NoError(t, err)
}

func TestValidateClaimExpired(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	logger, _ := zap.NewDevelopment()
	store := NewClaimStore(state, 2, logger)

	// Create expired claim
	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 1*time.Millisecond)
	require.NoError(t, err)
	claim.Timestamp = time.Now().Add(-1 * time.Hour)

	err = store.ValidateClaim(claim)
	assert.ErrorIs(t, err, ErrClaimExpired)
}

func TestValidateClaimUnauthorized(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	state, err := controlplane.NewAdminState(adminKey.PublicKey, 10000)
	require.NoError(t, err)

	// Don't add node to state

	logger, _ := zap.NewDevelopment()
	store := NewClaimStore(state, 2, logger)

	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)
	err = SignClaim(claim, nodeKey)
	require.NoError(t, err)

	err = store.ValidateClaim(claim)
	assert.Error(t, err)
}

func TestStoreAndGetClaim(t *testing.T) {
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
	store := NewClaimStore(state, 2, logger)

	// Create claim
	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)
	err = SignClaim(claim, nodeKey)
	require.NoError(t, err)

	// Store with witness
	witnessKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	err = store.StoreClaim(claim, witnessKey.NodeID())
	require.NoError(t, err)

	// Try to get (should fail - not enough witnesses)
	_, err = store.GetClaim(nodeKey.NodeID(), ClaimTypeEndpoint)
	assert.ErrorIs(t, err, ErrInsufficientProof)

	// Add another witness
	witness2Key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	err = store.StoreClaim(claim, witness2Key.NodeID())
	require.NoError(t, err)

	// Now should succeed
	retrieved, err := store.GetClaim(nodeKey.NodeID(), ClaimTypeEndpoint)
	require.NoError(t, err)
	assert.Equal(t, claim.Issuer, retrieved.Issuer)
}

func TestClaimCorroboration(t *testing.T) {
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
	store := NewClaimStore(state, 3, logger)

	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 1*time.Hour)
	require.NoError(t, err)
	err = SignClaim(claim, nodeKey)
	require.NoError(t, err)

	// Not corroborated initially
	assert.False(t, store.Corroborate(nodeKey.NodeID(), ClaimTypeEndpoint))

	// Add witnesses
	for i := 0; i < 3; i++ {
		witnessKey, err := crypto.GenerateIdentityKey()
		require.NoError(t, err)
		err = store.StoreClaim(claim, witnessKey.NodeID())
		require.NoError(t, err)
	}

	// Now corroborated
	assert.True(t, store.Corroborate(nodeKey.NodeID(), ClaimTypeEndpoint))

	// Check witness count
	count := store.GetWitnessCount(nodeKey.NodeID(), ClaimTypeEndpoint)
	assert.Equal(t, 3, count)
}

func TestCleanupExpired(t *testing.T) {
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
	store := NewClaimStore(state, 1, logger)

	// Create expired claim
	endpoint := &EndpointClaim{
		Address: "192.168.1.1",
		Port:    9000,
	}
	claim, err := NewEndpointClaim(nodeKey.NodeID(), endpoint, 10*time.Millisecond)
	require.NoError(t, err)
	err = SignClaim(claim, nodeKey)
	require.NoError(t, err)

	witnessKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	err = store.StoreClaim(claim, witnessKey.NodeID())
	require.NoError(t, err)

	// Wait for expiration
	time.Sleep(20 * time.Millisecond)

	// Cleanup
	store.CleanupExpired()

	// Should be removed
	_, err = store.GetClaim(nodeKey.NodeID(), ClaimTypeEndpoint)
	assert.Error(t, err)
}

func TestDecodeEndpointClaim(t *testing.T) {
	endpoint := &EndpointClaim{
		Address:  "192.168.1.1",
		Port:     9000,
		Protocol: "quic",
	}

	encoded, err := EncodePayload(endpoint)
	require.NoError(t, err)

	decoded, err := DecodeEndpointClaim(encoded)
	require.NoError(t, err)
	assert.Equal(t, endpoint.Address, decoded.Address)
	assert.Equal(t, endpoint.Port, decoded.Port)
	assert.Equal(t, endpoint.Protocol, decoded.Protocol)
}

func TestDecodeCapacityClaim(t *testing.T) {
	capacity := &CapacityClaim{
		MaxFlows:     100,
		CurrentFlows: 50,
		Bandwidth:    1000.0,
	}

	encoded, err := EncodePayload(capacity)
	require.NoError(t, err)

	decoded, err := DecodeCapacityClaim(encoded)
	require.NoError(t, err)
	assert.Equal(t, capacity.MaxFlows, decoded.MaxFlows)
	assert.Equal(t, capacity.CurrentFlows, decoded.CurrentFlows)
	assert.Equal(t, capacity.Bandwidth, decoded.Bandwidth)
}

// Helper to encode payload
func EncodePayload(payload interface{}) ([]byte, error) {
	return json.Marshal(payload)
}
