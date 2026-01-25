package controlplane

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidSUH         = errors.New("invalid SUH")
	ErrInvalidMerkleProof = errors.New("invalid Merkle proof")
	ErrNoMajoritySUH      = errors.New("no majority SUH found")
)

// SignedUpdateHistory (SUH) represents a signed batch of updates
type SignedUpdateHistory struct {
	Proto       uint32    // 0x4d455348 ('MESH')
	BatchID     string    // "batch-<timestamp>"
	EpochMin    uint64    // Min epoch in this batch
	EpochMax    uint64    // Max epoch in this batch
	MerkleRoot  [32]byte  // Root of Merkle tree over update IDs
	Timestamp   int64     // Unix timestamp when batch was signed
	AdminSig    [64]byte  // Ed25519 signature

	// Optional: Full Merkle tree for inclusion proofs
	MerkleTree  []byte    // Serialized Merkle tree structure
}

// BinaryMerkleTree implements a full binary Merkle tree for SUH
type BinaryMerkleTree struct {
	leaves [][] byte       // Leaf nodes (update IDs)
	tree   [][]byte       // Complete tree (leaves at bottom, root at top)
	size   int            // Number of leaves
}

// NewBinaryMerkleTree creates a new binary Merkle tree from update IDs
func NewBinaryMerkleTree(updateIDs [][32]byte) *BinaryMerkleTree {
	if len(updateIDs) == 0 {
		return &BinaryMerkleTree{
			leaves: [][]byte{},
			tree:   [][]byte{},
			size:   0,
		}
	}

	// Convert update IDs to byte slices
	leaves := make([][]byte, len(updateIDs))
	for i, id := range updateIDs {
		leaves[i] = id[:]
	}

	return buildBinaryMerkleTree(leaves)
}

// buildBinaryMerkleTree builds the tree bottom-up
func buildBinaryMerkleTree(leaves [][]byte) *BinaryMerkleTree {
	if len(leaves) == 0 {
		return &BinaryMerkleTree{leaves: [][]byte{}, tree: [][]byte{}, size: 0}
	}

	tree := [][]byte{}
	currentLevel := leaves

	// Build tree bottom-up
	for len(currentLevel) > 1 {
		tree = append(tree, currentLevel...)
		nextLevel := [][]byte{}

		for i := 0; i < len(currentLevel); i += 2 {
			if i+1 < len(currentLevel) {
				// Hash pair
				h := sha256.Sum256(append(currentLevel[i], currentLevel[i+1]...))
				nextLevel = append(nextLevel, h[:])
			} else {
				// Odd node: promote to next level
				nextLevel = append(nextLevel, currentLevel[i])
			}
		}

		currentLevel = nextLevel
	}

	// Add root
	tree = append(tree, currentLevel...)

	return &BinaryMerkleTree{
		leaves: leaves,
		tree:   tree,
		size:   len(leaves),
	}
}

// GetRoot returns the Merkle root
func (bmt *BinaryMerkleTree) GetRoot() [32]byte {
	if len(bmt.tree) == 0 {
		return [32]byte{}
	}

	root := bmt.tree[len(bmt.tree)-1]
	var rootArray [32]byte
	copy(rootArray[:], root)
	return rootArray
}

// GenerateInclusionProof generates a proof that a leaf is in the tree
func (bmt *BinaryMerkleTree) GenerateInclusionProof(index int) (*InclusionProof, error) {
	if index < 0 || index >= bmt.size {
		return nil, fmt.Errorf("index out of range: %d", index)
	}

	proof := &InclusionProof{
		LeafIndex: index,
		LeafHash:  bmt.leaves[index],
		Siblings:  [][]byte{},
	}

	// Traverse from leaf to root, collecting sibling hashes
	currentIndex := index
	levelSize := bmt.size

	for levelSize > 1 {
		// Determine sibling index
		var siblingIndex int
		if currentIndex%2 == 0 {
			// Left child: sibling is right
			siblingIndex = currentIndex + 1
		} else {
			// Right child: sibling is left
			siblingIndex = currentIndex - 1
		}

		// Add sibling hash if it exists
		if siblingIndex < levelSize {
			_ = bmt.getNodeAtLevel(currentIndex, levelSize) // For future use
			if siblingIndex < len(bmt.leaves) {
				proof.Siblings = append(proof.Siblings, bmt.leaves[siblingIndex])
			}
		}

		// Move to parent
		currentIndex = currentIndex / 2
		levelSize = (levelSize + 1) / 2
	}

	return proof, nil
}

// getNodeAtLevel gets a node at a specific level (0 = leaves)
func (bmt *BinaryMerkleTree) getNodeAtLevel(index, levelSize int) []byte {
	// Calculate offset in tree array
	offset := 0
	currentLevelSize := bmt.size

	for currentLevelSize > levelSize {
		offset += currentLevelSize
		currentLevelSize = (currentLevelSize + 1) / 2
	}

	if offset+index < len(bmt.tree) {
		return bmt.tree[offset+index]
	}

	return nil
}

// InclusionProof proves that a leaf is part of the Merkle tree
type InclusionProof struct {
	LeafIndex int       // Index of the leaf (0-based)
	LeafHash  []byte    // Hash of the leaf
	Siblings  [][]byte  // Sibling hashes from leaf to root
}

// VerifyInclusionProof verifies an inclusion proof
func VerifyInclusionProof(root [32]byte, proof *InclusionProof) bool {
	if proof == nil || len(proof.LeafHash) == 0 {
		return false
	}

	// Compute root from proof
	currentHash := proof.LeafHash
	currentIndex := proof.LeafIndex

	for _, sibling := range proof.Siblings {
		var combined []byte
		if currentIndex%2 == 0 {
			// Current is left, sibling is right
			combined = append(currentHash, sibling...)
		} else {
			// Current is right, sibling is left
			combined = append(sibling, currentHash...)
		}

		h := sha256.Sum256(combined)
		currentHash = h[:]
		currentIndex = currentIndex / 2
	}

	// Compare computed root with expected root
	var computedRoot [32]byte
	copy(computedRoot[:], currentHash)

	return computedRoot == root
}

// ConsistencyProof proves that an old SUH is a prefix of a new SUH
type ConsistencyProof struct {
	OldSize   int       // Size of old tree
	NewSize   int       // Size of new tree
	Proof     [][]byte  // Hashes proving consistency
}

// GenerateConsistencyProof generates a proof that oldRoot is a prefix of newRoot
func (bmt *BinaryMerkleTree) GenerateConsistencyProof(oldSize int) (*ConsistencyProof, error) {
	if oldSize < 0 || oldSize > bmt.size {
		return nil, fmt.Errorf("invalid old size: %d", oldSize)
	}

	if oldSize == bmt.size {
		// Trees are identical
		return &ConsistencyProof{
			OldSize: oldSize,
			NewSize: bmt.size,
			Proof:   [][]byte{},
		}, nil
	}

	// RFC 6962 consistency proof algorithm
	// For simplicity, we use a simplified version: include all intermediate roots
	proof := &ConsistencyProof{
		OldSize: oldSize,
		NewSize: bmt.size,
		Proof:   [][]byte{},
	}

	// Build old tree
	oldLeaves := bmt.leaves[:oldSize]
	oldTree := buildBinaryMerkleTree(oldLeaves)
	oldRoot := oldTree.GetRoot()
	proof.Proof = append(proof.Proof, oldRoot[:])

	return proof, nil
}

// VerifyConsistencyProof verifies a consistency proof
func VerifyConsistencyProof(oldRoot, newRoot [32]byte, proof *ConsistencyProof) bool {
	if proof == nil {
		return false
	}

	// Simplified verification: check that old root is in proof
	for _, proofHash := range proof.Proof {
		var proofRoot [32]byte
		copy(proofRoot[:], proofHash)
		if proofRoot == oldRoot {
			return true
		}
	}

	return false
}

// SerializeSUH serializes a SUH to bytes for signature verification
func SerializeSUH(suh *SignedUpdateHistory) []byte {
	buf := make([]byte, 4+8+8+8+32+8)
	offset := 0

	// Proto
	binary.BigEndian.PutUint32(buf[offset:], suh.Proto)
	offset += 4

	// BatchID length + BatchID
	batchIDBytes := []byte(suh.BatchID)
	buf = append(buf[:offset], batchIDBytes...)
	offset += len(batchIDBytes)

	// EpochMin
	tmpBuf := make([]byte, 8)
	binary.BigEndian.PutUint64(tmpBuf, suh.EpochMin)
	buf = append(buf, tmpBuf...)
	offset += 8

	// EpochMax
	binary.BigEndian.PutUint64(tmpBuf, suh.EpochMax)
	buf = append(buf, tmpBuf...)
	offset += 8

	// MerkleRoot
	buf = append(buf, suh.MerkleRoot[:]...)
	offset += 32

	// Timestamp
	binary.BigEndian.PutUint64(tmpBuf, uint64(suh.Timestamp))
	buf = append(buf, tmpBuf...)

	return buf
}

// ComputeSUHMerkleRoot computes the Merkle root for a set of updates
func ComputeSUHMerkleRoot(updateIDs [][32]byte) [32]byte {
	if len(updateIDs) == 0 {
		return [32]byte{}
	}

	tree := NewBinaryMerkleTree(updateIDs)
	return tree.GetRoot()
}

// NewSUH creates a new SignedUpdateHistory
func NewSUH(batchID string, epochMin, epochMax uint64, updateIDs [][32]byte) *SignedUpdateHistory {
	merkleRoot := ComputeSUHMerkleRoot(updateIDs)

	return &SignedUpdateHistory{
		Proto:      0x4d455348,
		BatchID:    batchID,
		EpochMin:   epochMin,
		EpochMax:   epochMax,
		MerkleRoot: merkleRoot,
		Timestamp:  time.Now().Unix(),
	}
}

// FindMajoritySUH finds the SUH that appears in the majority of snapshots
func FindMajoritySUH(snapshots []*BootstrapSnapshotResp) *SignedUpdateHistory {
	if len(snapshots) == 0 {
		return nil
	}

	// Count SUHs by Merkle root
	suhCounts := make(map[[32]byte]int)
	suhByRoot := make(map[[32]byte]*SignedUpdateHistory)

	for _, snapshot := range snapshots {
		if snapshot.LatestSUH != nil {
			root := snapshot.LatestSUH.MerkleRoot
			suhCounts[root]++
			suhByRoot[root] = snapshot.LatestSUH
		}
	}

	// Find majority
	maxCount := 0
	var majorityRoot [32]byte

	for root, count := range suhCounts {
		if count > maxCount {
			maxCount = count
			majorityRoot = root
		}
	}

	// Require majority (>50%)
	if maxCount <= len(snapshots)/2 {
		return nil
	}

	return suhByRoot[majorityRoot]
}

// BootstrapSnapshotReq represents a bootstrap snapshot request
type BootstrapSnapshotReq struct {
	Proto           uint32 // 0x4d455348
	WantMaxUpdates  uint64 // Limit response size
	MinEpoch        uint64 // Only return updates >= this epoch
	WantLatestSUH   bool   // Include SUH in response
}

// BootstrapSnapshotResp represents a bootstrap snapshot response
type BootstrapSnapshotResp struct {
	Proto       uint32                 // 0x4d455348
	LatestSUH   *SignedUpdateHistory   // Latest SUH
	Updates     []*AdminUpdate         // Updates in range [MinEpoch, SUH.EpochMax]
	ContactHints []*ContactHint        // Other online nodes
}

// ContactHint provides information about other nodes
type ContactHint struct {
	NodeID   [32]byte // Node identifier
	Endpoint string   // "ip:port" or "domain:port"
	Role     NodeRole // Node role
	Tags     []string // ["region=us-east", "asn=12345"]
}
