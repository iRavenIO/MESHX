package controlplane

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// createTestAdminKey generates a test admin key for integration tests
func createTestAdminKey(t *testing.T) *adminkey.AdminPublicKey {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := adminkey.NewAdminPublicKey(pub, adminkey.KeyAlgorithmEd25519)
	require.NoError(t, err)
	return key
}

func TestControlPlaneIntegratorStaleness(t *testing.T) {
	// Create admin state with test admin key
	adminKey := createTestAdminKey(t)
	adminState, err := NewAdminState(adminKey, 1000)
	require.NoError(t, err)

	logger := zap.NewNop()
	integrator := NewControlPlaneIntegrator(adminState, logger)

	// Test 1: Fresh state (no updates yet)
	staleness := integrator.GetStalenessLevel()
	assert.Equal(t, StalenessLevelFresh, staleness)

	// Test 2: Add recent update → Fresh
	update := &AdminUpdate{
		Proto:     1,
		Type:      UpdateTypeAddNode,
		Epoch:     1,
		NotBefore: time.Now().Add(-1 * time.Hour),
		NotAfter:  time.Now().Add(1 * time.Hour),
		Payload:   []byte{},
		Signature: []byte{}, // Skip signature verification for test
	}
	// Manually add to state for testing
	adminState.mu.Lock()
	adminState.Updates[1] = update
	adminState.MaxEpochSeen = 1
	adminState.mu.Unlock()

	staleness = integrator.GetStalenessLevel()
	assert.Equal(t, StalenessLevelFresh, staleness)
}

func TestControlPlaneIntegratorPathEligibility(t *testing.T) {
	adminKey := createTestAdminKey(t)
	adminState, err := NewAdminState(adminKey, 1000)
	require.NoError(t, err)

	logger := zap.NewNop()
	integrator := NewControlPlaneIntegrator(adminState, logger)

	exitNode := crypto.NodeID{1, 2, 3}
	hops := []crypto.NodeID{{4, 5, 6}, {7, 8, 9}}

	// Test 1: Fresh state, no revocations → eligible
	err = integrator.CheckPathEligibility(exitNode, hops)
	assert.NoError(t, err)

	// Test 2: Revoke exit node → not eligible
	integrator.HandleRevocation(exitNode, 100)
	err = integrator.CheckPathEligibility(exitNode, hops)
	assert.ErrorIs(t, err, ErrNodeRevoked)

	// Test 3: Revoke hop → not eligible
	integrator2 := NewControlPlaneIntegrator(adminState, logger)
	integrator2.HandleRevocation(hops[0], 101)
	err = integrator2.CheckPathEligibility(exitNode, hops)
	assert.ErrorIs(t, err, ErrNodeRevoked)
}

func TestControlPlaneIntegratorRevocation(t *testing.T) {
	adminKey := createTestAdminKey(t)
	adminState, err := NewAdminState(adminKey, 1000)
	require.NoError(t, err)

	logger := zap.NewNop()
	integrator := NewControlPlaneIntegrator(adminState, logger)

	nodeID := crypto.NodeID{1, 2, 3}

	// Test 1: Handle revocation
	err = integrator.HandleRevocation(nodeID, 100)
	assert.NoError(t, err)

	assert.True(t, integrator.IsNodeRevoked(nodeID))

	// Test 2: Double revocation (idempotent)
	err = integrator.HandleRevocation(nodeID, 100)
	assert.NoError(t, err)

	// Test 3: Cleanup after timeout
	integrator.revokedNodes[nodeID] = time.Now().Add(-2 * RevocationDisconnectTimeout)
	cleaned := integrator.CleanupRevokedNodes()
	assert.Equal(t, 1, cleaned)
	assert.False(t, integrator.IsNodeRevoked(nodeID))
}

func TestControlPlaneIntegratorStats(t *testing.T) {
	adminKey := createTestAdminKey(t)
	adminState, err := NewAdminState(adminKey, 1000)
	require.NoError(t, err)

	logger := zap.NewNop()
	integrator := NewControlPlaneIntegrator(adminState, logger)

	// Trigger some actions
	exitNode := crypto.NodeID{1, 2, 3}
	integrator.HandleRevocation(exitNode, 100)

	stats := integrator.GetStats()
	assert.Equal(t, "Fresh", stats["staleness_level"])
	assert.Equal(t, 1, stats["paths_revoked"])
	assert.Equal(t, 1, stats["revoked_nodes"])
}

func TestStalenessLevelString(t *testing.T) {
	assert.Equal(t, "Fresh", StalenessLevelFresh.String())
	assert.Equal(t, "Stale", StalenessLevelStale.String())
	assert.Equal(t, "TooStale", StalenessLevelTooStale.String())
}
