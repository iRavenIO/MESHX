package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// ===========================
// Contact Hint Tests
// ===========================

func TestContactHint_SignAndVerify(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var nodeID gossip.NodeID
	copy(nodeID[:], publicKey)

	hint := CreateContactHint(nodeID, []string{"quic://10.0.0.1:8000"}, "relay", "us-east", "AS15169")

	// Sign
	err = hint.Sign(privateKey)
	require.NoError(t, err)
	assert.Len(t, hint.Signature, ed25519.SignatureSize)

	// Verify
	err = hint.Verify(publicKey)
	require.NoError(t, err)
}

func TestContactHint_VerifyFails_WrongKey(t *testing.T) {
	publicKey1, privateKey1, _ := ed25519.GenerateKey(rand.Reader)
	publicKey2, _, _ := ed25519.GenerateKey(rand.Reader)

	var nodeID gossip.NodeID
	copy(nodeID[:], publicKey1)

	hint := CreateContactHint(nodeID, []string{"quic://10.0.0.1:8000"}, "relay", "us-east", "AS15169")
	hint.Sign(privateKey1)

	// Verify with wrong key
	err := hint.Verify(publicKey2)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature verification failed")
}

func TestContactHint_IsExpired(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")

	// Fresh hint
	assert.False(t, hint.IsExpired())

	// Expired hint
	hint.Timestamp = time.Now().Add(-10 * time.Minute)
	assert.True(t, hint.IsExpired())
}

func TestContactHint_Validate_Valid(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"quic://10.0.0.1:8000"}, "relay", "us-east", "AS15169")

	err := hint.Validate()
	assert.NoError(t, err)
}

func TestContactHint_Validate_ZeroNodeID(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{}, []string{"ep1"}, "relay", "", "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "zero NodeID")
}

func TestContactHint_Validate_NoEndpoints(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{}, "relay", "", "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no endpoints")
}

func TestContactHint_Validate_EmptyEndpoint(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{""}, "relay", "", "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty endpoint")
}

func TestContactHint_Validate_EndpointTooLong(t *testing.T) {
	longEndpoint := make([]byte, MaxEndpointLength+1)
	for i := range longEndpoint {
		longEndpoint[i] = 'a'
	}

	hint := CreateContactHint(gossip.NodeID{1}, []string{string(longEndpoint)}, "relay", "", "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint too long")
}

func TestContactHint_Validate_EmptyRole(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "", "", "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "empty role")
}

func TestContactHint_Validate_RegionTooLong(t *testing.T) {
	longRegion := make([]byte, 65)
	for i := range longRegion {
		longRegion[i] = 'a'
	}

	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", string(longRegion), "")

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "region tag too long")
}

func TestContactHint_Validate_Expired(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")
	hint.Timestamp = time.Now().Add(-10 * time.Minute)

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "expired")
}

func TestContactHint_Validate_FromFuture(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")
	hint.Timestamp = time.Now().Add(20 * time.Second)

	err := hint.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "from future")
}

func TestNewContactHintStore(t *testing.T) {
	store := NewContactHintStore()
	require.NotNil(t, store)
	assert.Equal(t, 0, store.Size())
}

func TestContactHintStore_AddHint_Valid(t *testing.T) {
	store := NewContactHintStore()

	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")

	err := store.AddHint(hint, "Authenticated")
	require.NoError(t, err)
	assert.Equal(t, 1, store.Size())
}

func TestContactHintStore_AddHint_OnlyAuthenticatedPeers(t *testing.T) {
	store := NewContactHintStore()

	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")

	// Try to add from suspect peer
	err := store.AddHint(hint, "Suspect")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "authenticated/healthy")

	// Try to add from failed peer
	err = store.AddHint(hint, "Failed")
	assert.Error(t, err)

	// Should succeed from authenticated peer
	err = store.AddHint(hint, "Authenticated")
	require.NoError(t, err)

	// Should succeed from healthy peer
	err = store.AddHint(hint, "Healthy")
	require.NoError(t, err)
}

func TestContactHintStore_AddHint_InvalidHint(t *testing.T) {
	store := NewContactHintStore()

	// Invalid hint (no endpoints)
	hint := CreateContactHint(gossip.NodeID{1}, []string{}, "relay", "", "")

	err := store.AddHint(hint, "Authenticated")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid contact hint")
}

func TestContactHintStore_AddHint_MaxCap(t *testing.T) {
	store := NewContactHintStore()

	// Fill to capacity with unique NodeIDs
	for i := 1; i <= MaxContactHintsPerPeer; i++ {
		var nodeID gossip.NodeID
		nodeID[0] = byte(i / 256)
		nodeID[1] = byte(i % 256)
		nodeID[2] = 1 // Extra uniqueness
		hint := CreateContactHint(nodeID, []string{"ep1"}, "relay", "", "")
		err := store.AddHint(hint, "Authenticated")
		require.NoError(t, err, "Failed to add hint %d", i)
	}

	// Try to add one more with unique NodeID (should fail if no expired hints to evict)
	var newNodeID gossip.NodeID
	newNodeID[0] = 255
	newNodeID[1] = 255
	newNodeID[2] = 255
	hint := CreateContactHint(newNodeID, []string{"ep1"}, "relay", "", "")
	err := store.AddHint(hint, "Authenticated")
	assert.Error(t, err, "Should fail when at max capacity with no expired hints")
	if err != nil {
		assert.Contains(t, err.Error(), "full")
	}
}

func TestContactHintStore_AddHint_EvictsExpired(t *testing.T) {
	store := NewContactHintStore()

	// Add expired hint
	expiredHint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")
	expiredHint.Timestamp = time.Now().Add(-10 * time.Minute)
	store.mu.Lock()
	store.hints[expiredHint.NodeID] = expiredHint
	store.mu.Unlock()

	// Fill to capacity with fresh hints
	for i := 2; i < MaxContactHintsPerPeer; i++ {
		hint := CreateContactHint(gossip.NodeID{byte(i)}, []string{"ep1"}, "relay", "", "")
		store.AddHint(hint, "Authenticated")
	}

	// Should evict expired hint and accept new one
	newHint := CreateContactHint(gossip.NodeID{255}, []string{"ep1"}, "relay", "", "")
	err := store.AddHint(newHint, "Authenticated")
	assert.NoError(t, err)
}

func TestContactHintStore_GetHint(t *testing.T) {
	store := NewContactHintStore()

	hint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")
	store.AddHint(hint, "Authenticated")

	// Retrieve hint
	retrieved, err := store.GetHint(gossip.NodeID{1})
	require.NoError(t, err)
	assert.Equal(t, hint.NodeID, retrieved.NodeID)
}

func TestContactHintStore_GetHint_NotFound(t *testing.T) {
	store := NewContactHintStore()

	_, err := store.GetHint(gossip.NodeID{1})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no contact hint")
}

func TestContactHintStore_GetHint_Expired(t *testing.T) {
	store := NewContactHintStore()

	// Add expired hint directly
	expiredHint := CreateContactHint(gossip.NodeID{1}, []string{"ep1"}, "relay", "", "")
	expiredHint.Timestamp = time.Now().Add(-10 * time.Minute)
	store.mu.Lock()
	store.hints[expiredHint.NodeID] = expiredHint
	store.mu.Unlock()

	_, err := store.GetHint(gossip.NodeID{1})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "expired")
}

func TestContactHintStore_GetAllHints(t *testing.T) {
	store := NewContactHintStore()

	// Add fresh hints with unique NodeIDs
	for i := 0; i < 5; i++ {
		var nodeID gossip.NodeID
		nodeID[0] = byte(i)
		nodeID[1] = 1 // Make unique
		hint := CreateContactHint(nodeID, []string{"ep1"}, "relay", "", "")
		err := store.AddHint(hint, "Authenticated")
		require.NoError(t, err)
	}

	// Add expired hint with unique NodeID
	var expiredNodeID gossip.NodeID
	expiredNodeID[0] = 10
	expiredNodeID[1] = 1
	expiredHint := CreateContactHint(expiredNodeID, []string{"ep1"}, "relay", "", "")
	expiredHint.Timestamp = time.Now().Add(-10 * time.Minute)
	store.mu.Lock()
	store.hints[expiredHint.NodeID] = expiredHint
	store.mu.Unlock()

	hints := store.GetAllHints()

	// Should only return non-expired hints
	assert.Equal(t, 5, len(hints))
}

func TestContactHintStore_CleanupExpired(t *testing.T) {
	store := NewContactHintStore()

	// Add fresh hints with unique NodeIDs
	for i := 0; i < 3; i++ {
		var nodeID gossip.NodeID
		nodeID[0] = byte(i)
		nodeID[1] = 1 // Make unique
		hint := CreateContactHint(nodeID, []string{"ep1"}, "relay", "", "")
		err := store.AddHint(hint, "Authenticated")
		require.NoError(t, err)
	}

	// Add expired hints with unique NodeIDs
	for i := 10; i < 12; i++ {
		var expiredNodeID gossip.NodeID
		expiredNodeID[0] = byte(i)
		expiredNodeID[1] = 1
		expiredHint := CreateContactHint(expiredNodeID, []string{"ep1"}, "relay", "", "")
		expiredHint.Timestamp = time.Now().Add(-10 * time.Minute)
		store.mu.Lock()
		store.hints[expiredHint.NodeID] = expiredHint
		store.mu.Unlock()
	}

	// Cleanup
	removed := store.CleanupExpired()
	assert.Equal(t, 2, removed)
	assert.Equal(t, 3, store.Size())
}

func TestContactHint_Encode(t *testing.T) {
	hint := CreateContactHint(gossip.NodeID{1}, []string{"quic://10.0.0.1:8000"}, "relay", "us-east", "AS15169")

	encoded := hint.Encode()
	assert.Greater(t, len(encoded), 0)
}

func BenchmarkContactHint_Sign(b *testing.B) {
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)

	var nodeID gossip.NodeID
	copy(nodeID[:], publicKey)

	hint := CreateContactHint(nodeID, []string{"quic://10.0.0.1:8000"}, "relay", "us-east", "AS15169")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hint.Sign(privateKey)
	}
}

func BenchmarkContactHintStore_AddHint(b *testing.B) {
	store := NewContactHintStore()

	hints := make([]*ContactHint, b.N)
	for i := 0; i < b.N; i++ {
		var nodeID gossip.NodeID
		rand.Read(nodeID[:])
		hints[i] = CreateContactHint(nodeID, []string{"ep1"}, "relay", "", "")
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		store.AddHint(hints[i%MaxContactHintsPerPeer], "Authenticated")
	}
}
