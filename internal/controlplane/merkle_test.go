package controlplane

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewMerkleTree(t *testing.T) {
	tree := NewMerkleTree()
	assert.NotNil(t, tree)
	assert.NotNil(t, tree.GetRoot())
}

func TestMerkleTreeAddUpdate(t *testing.T) {
	tree := NewMerkleTree()

	initialRoot := tree.GetRoot()

	updateID := UpdateID{}
	copy(updateID[:], []byte("test-update-id"))

	tree.AddUpdate(1000, updateID)

	newRoot := tree.GetRoot()
	assert.NotEqual(t, initialRoot, newRoot)

	// Verify hash was stored for this epoch
	hash, exists := tree.GetHashAtEpoch(1000)
	assert.True(t, exists)
	assert.NotNil(t, hash)
}

func TestMerkleTreeDeterministic(t *testing.T) {
	// Create two trees with the same updates
	tree1 := NewMerkleTree()
	tree2 := NewMerkleTree()

	updateID1 := UpdateID{}
	copy(updateID1[:], []byte("update-1"))

	updateID2 := UpdateID{}
	copy(updateID2[:], []byte("update-2"))

	// Add same updates to both trees
	tree1.AddUpdate(1000, updateID1)
	tree1.AddUpdate(1001, updateID2)

	tree2.AddUpdate(1000, updateID1)
	tree2.AddUpdate(1001, updateID2)

	// Roots should match
	assert.Equal(t, tree1.GetRoot(), tree2.GetRoot())
}

func TestMerkleTreeDifferentUpdates(t *testing.T) {
	tree1 := NewMerkleTree()
	tree2 := NewMerkleTree()

	updateID1 := UpdateID{}
	copy(updateID1[:], []byte("update-1"))

	updateID2 := UpdateID{}
	copy(updateID2[:], []byte("update-2"))

	tree1.AddUpdate(1000, updateID1)
	tree2.AddUpdate(1000, updateID2)

	// Roots should be different
	assert.NotEqual(t, tree1.GetRoot(), tree2.GetRoot())
}

func TestComputeBatchRoot(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Create multiple updates
	updates := []*AdminUpdate{}
	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	for epoch := uint64(1000); epoch < 1005; epoch++ {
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

		updates = append(updates, update)
	}

	root, err := ComputeBatchRoot(updates)
	require.NoError(t, err)
	assert.NotNil(t, root)
	assert.Len(t, root, 32)
}

func TestComputeBatchRootDeterministic(t *testing.T) {
	adminKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	notBefore := time.Now()
	notAfter := notBefore.Add(365 * 24 * time.Hour)

	// Create updates
	updates := []*AdminUpdate{}
	for epoch := uint64(1000); epoch < 1003; epoch++ {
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

		updates = append(updates, update)
	}

	// Compute root twice
	root1, err := ComputeBatchRoot(updates)
	require.NoError(t, err)

	root2, err := ComputeBatchRoot(updates)
	require.NoError(t, err)

	assert.Equal(t, root1, root2)
}

func TestComputeBatchRootEmpty(t *testing.T) {
	root, err := ComputeBatchRoot([]*AdminUpdate{})
	require.NoError(t, err)
	assert.Len(t, root, 32)
}

func TestGetFrontier(t *testing.T) {
	tree := NewMerkleTree()

	updateID1 := UpdateID{}
	copy(updateID1[:], []byte("update-1"))
	tree.AddUpdate(1000, updateID1)

	updateID2 := UpdateID{}
	copy(updateID2[:], []byte("update-2"))
	tree.AddUpdate(1001, updateID2)

	updateID3 := UpdateID{}
	copy(updateID3[:], []byte("update-3"))
	tree.AddUpdate(1002, updateID3)

	epochs := []uint64{1000, 1001, 1002}
	frontier := tree.GetFrontier(epochs)

	assert.NotNil(t, frontier)
	assert.Len(t, frontier.Hashes, 3)

	for _, epoch := range epochs {
		_, exists := frontier.Hashes[epoch]
		assert.True(t, exists)
	}
}

func TestCompareFrontiers(t *testing.T) {
	tree1 := NewMerkleTree()
	tree2 := NewMerkleTree()

	// Add same updates to both trees
	updateID1 := UpdateID{}
	copy(updateID1[:], []byte("update-1"))
	tree1.AddUpdate(1000, updateID1)
	tree2.AddUpdate(1000, updateID1)

	// Add different update to tree2
	updateID2 := UpdateID{}
	copy(updateID2[:], []byte("update-2"))
	tree2.AddUpdate(1001, updateID2)

	epochs := []uint64{1000, 1001}
	frontier1 := tree1.GetFrontier(epochs)
	frontier2 := tree2.GetFrontier(epochs)

	missing := CompareFrontiers(frontier1, frontier2)

	// Should detect epoch 1001 as missing/different
	assert.Contains(t, missing, uint64(1001))
}

func TestGenerateProof(t *testing.T) {
	tree := NewMerkleTree()

	updateID := UpdateID{}
	copy(updateID[:], []byte("update-1"))
	tree.AddUpdate(1000, updateID)

	proof, err := tree.GenerateProof(1000)
	require.NoError(t, err)
	assert.NotNil(t, proof)
	assert.Equal(t, uint64(1000), proof.Epoch)
	assert.NotEmpty(t, proof.Path)
}

func TestGenerateProofNonexistent(t *testing.T) {
	tree := NewMerkleTree()

	_, err := tree.GenerateProof(1000)
	assert.Error(t, err)
}

func TestVerifyProof(t *testing.T) {
	tree := NewMerkleTree()

	updateID := UpdateID{}
	copy(updateID[:], []byte("update-1"))
	tree.AddUpdate(1000, updateID)

	proof, err := tree.GenerateProof(1000)
	require.NoError(t, err)

	root := tree.GetRoot()
	valid := VerifyProof(proof, root)
	assert.True(t, valid)
}
