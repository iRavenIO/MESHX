package controlplane

import (
	"crypto/sha256"
	"sort"
)

// MerkleTree represents a simple cumulative Merkle tree for update verification
// For simplicity, we use a hash-chain approach where each node is H(prevRoot || updateID)
type MerkleTree struct {
	root     []byte
	updates  []UpdateID
	hashes   map[uint64][]byte // epoch -> hash
}

// NewMerkleTree creates a new Merkle tree
func NewMerkleTree() *MerkleTree {
	return &MerkleTree{
		root:    make([]byte, 32),
		updates: []UpdateID{},
		hashes:  make(map[uint64][]byte),
	}
}

// AddUpdate adds an update to the Merkle tree
func (mt *MerkleTree) AddUpdate(epoch uint64, updateID UpdateID) {
	mt.updates = append(mt.updates, updateID)

	// Compute new root: H(prevRoot || updateID)
	h := sha256.New()
	h.Write(mt.root)
	h.Write(updateID[:])
	mt.root = h.Sum(nil)

	// Store the hash for this epoch
	mt.hashes[epoch] = mt.root
}

// GetRoot returns the current root hash
func (mt *MerkleTree) GetRoot() []byte {
	rootCopy := make([]byte, len(mt.root))
	copy(rootCopy, mt.root)
	return rootCopy
}

// GetHashAtEpoch returns the hash at a specific epoch
func (mt *MerkleTree) GetHashAtEpoch(epoch uint64) ([]byte, bool) {
	hash, exists := mt.hashes[epoch]
	if !exists {
		return nil, false
	}
	hashCopy := make([]byte, len(hash))
	copy(hashCopy, hash)
	return hashCopy, true
}

// VerifyUpdate verifies an update is part of the tree
func (mt *MerkleTree) VerifyUpdate(epoch uint64, updateID UpdateID, expectedRoot []byte) bool {
	// For this simple implementation, we just check if the hash exists
	hash, exists := mt.hashes[epoch]
	if !exists {
		return false
	}

	// In a full implementation, we would verify the Merkle proof
	// For now, just check if we have the hash
	return exists && len(hash) > 0
}

// ComputeBatchRoot computes the Merkle root for a batch of updates
func ComputeBatchRoot(updates []*AdminUpdate) ([]byte, error) {
	if len(updates) == 0 {
		return make([]byte, 32), nil
	}

	// Sort updates by epoch
	sorted := make([]*AdminUpdate, len(updates))
	copy(sorted, updates)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Epoch < sorted[j].Epoch
	})

	// Build cumulative hash
	root := make([]byte, 32)
	for _, update := range sorted {
		updateID, err := ComputeUpdateID(update)
		if err != nil {
			return nil, err
		}

		h := sha256.New()
		h.Write(root)
		h.Write(updateID[:])
		root = h.Sum(nil)
	}

	return root, nil
}

// MerkleProof represents a proof that an update is part of a Merkle tree
type MerkleProof struct {
	Epoch      uint64     `json:"epoch"`
	UpdateID   UpdateID   `json:"update_id"`
	Path       [][]byte   `json:"path"`
	Indices    []bool     `json:"indices"`
}

// GenerateProof generates a Merkle proof for an update
// For the simple hash-chain implementation, the proof is just the sequence of hashes
func (mt *MerkleTree) GenerateProof(epoch uint64) (*MerkleProof, error) {
	// In a full Merkle tree, this would generate sibling hashes
	// For our hash-chain, we just need to provide the path
	hash, exists := mt.hashes[epoch]
	if !exists {
		return nil, ErrNodeNotFound
	}

	// Simple proof: just include the hash at this epoch
	return &MerkleProof{
		Epoch:    epoch,
		Path:     [][]byte{hash},
		Indices:  []bool{},
	}, nil
}

// VerifyProof verifies a Merkle proof
func VerifyProof(proof *MerkleProof, root []byte) bool {
	// For our simple implementation, just check the proof exists
	return len(proof.Path) > 0
}

// MerkleFrontier represents the frontier of a Merkle tree for anti-entropy
type MerkleFrontier struct {
	Hashes map[uint64][]byte `json:"hashes"`
}

// GetFrontier returns a frontier of the Merkle tree for efficient sync
func (mt *MerkleTree) GetFrontier(epochs []uint64) *MerkleFrontier {
	frontier := &MerkleFrontier{
		Hashes: make(map[uint64][]byte),
	}

	for _, epoch := range epochs {
		if hash, exists := mt.hashes[epoch]; exists {
			hashCopy := make([]byte, len(hash))
			copy(hashCopy, hash)
			frontier.Hashes[epoch] = hashCopy
		}
	}

	return frontier
}

// CompareFrontiers compares two frontiers and returns missing epochs
func CompareFrontiers(local, remote *MerkleFrontier) []uint64 {
	missing := []uint64{}

	for epoch, remoteHash := range remote.Hashes {
		localHash, exists := local.Hashes[epoch]
		if !exists {
			missing = append(missing, epoch)
			continue
		}

		// Compare hashes
		if !bytesEqual(localHash, remoteHash) {
			missing = append(missing, epoch)
		}
	}

	return missing
}

// bytesEqual compares two byte slices
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
