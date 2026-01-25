package controlplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewUpdateStore(t *testing.T) {
	store := NewUpdateStore(10000)
	assert.NotNil(t, store)
	assert.Equal(t, 0, store.Count())
}

func TestStoreUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	err = store.Store(update)
	require.NoError(t, err)

	assert.Equal(t, 1, store.Count())
	assert.Equal(t, uint64(1000), store.GetMaxEpoch())
}

func TestStoreDuplicateUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	err = store.Store(update)
	require.NoError(t, err)

	// Store again - should fail
	err = store.Store(update)
	assert.ErrorIs(t, err, ErrDuplicateUpdate)
}

func TestGetUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	err = store.Store(update)
	require.NoError(t, err)

	retrieved, exists := store.Get(1000)
	assert.True(t, exists)
	assert.Equal(t, update.Epoch, retrieved.Epoch)

	_, exists = store.Get(999)
	assert.False(t, exists)
}

func TestGetRange(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Store multiple updates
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
		err = store.Store(update)
		require.NoError(t, err)
	}

	// Get range
	updates := store.GetRange(1002, 1005)
	assert.Len(t, updates, 4) // epochs 1002-1005
}

func TestGetAll(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Store updates
	for epoch := uint64(1000); epoch <= 1005; epoch++ {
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
		err = store.Store(update)
		require.NoError(t, err)
	}

	updates := store.GetAll()
	assert.Len(t, updates, 6)

	// Verify sorted by epoch
	for i := 0; i < len(updates)-1; i++ {
		assert.Less(t, updates[i].Epoch, updates[i+1].Epoch)
	}
}

func TestRetentionWindow(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Small retention window
	store := NewUpdateStore(5)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Store updates beyond retention window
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
		err = store.Store(update)
		require.NoError(t, err)
	}

	// Should only retain last 5 epochs
	assert.LessOrEqual(t, store.Count(), 6) // Retention window + 1
}

func TestEpochRange(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	for epoch := uint64(1005); epoch <= 1010; epoch++ {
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
		err = store.Store(update)
		require.NoError(t, err)
	}

	minEpoch, maxEpoch := store.EpochRange()
	assert.Equal(t, uint64(1005), minEpoch)
	assert.Equal(t, uint64(1010), maxEpoch)
}

func TestHasUpdate(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	assert.False(t, store.HasUpdate(1000))

	err = store.Store(update)
	require.NoError(t, err)

	assert.True(t, store.HasUpdate(1000))
	assert.False(t, store.HasUpdate(999))
}

func TestGetMerkleRoot(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	err = store.Store(update)
	require.NoError(t, err)

	root := store.GetMerkleRoot()
	assert.NotNil(t, root)
	assert.Len(t, root, 32)
}

func TestClear(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	nodeKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	store := NewUpdateStore(10000)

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

	err = store.Store(update)
	require.NoError(t, err)

	assert.Equal(t, 1, store.Count())

	store.Clear()

	assert.Equal(t, 0, store.Count())
	assert.Equal(t, uint64(0), store.GetMaxEpoch())
}
