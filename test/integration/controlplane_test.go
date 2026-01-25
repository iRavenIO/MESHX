package integration

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSUHMerkleTree tests Signed Update History with Merkle tree
func TestSUHMerkleTree(t *testing.T) {
	// Create update IDs
	updateIDs := [][32]byte{
		{1, 1, 1},
		{2, 2, 2},
		{3, 3, 3},
	}

	// Build Merkle tree
	tree := controlplane.NewBinaryMerkleTree(updateIDs)
	assert.NotNil(t, tree)

	// Get root
	root := tree.GetRoot()
	assert.NotEqual(t, [32]byte{}, root)

	// Generate inclusion proof for second update
	proof, err := tree.GenerateInclusionProof(1)
	require.NoError(t, err)
	assert.NotNil(t, proof)
	assert.Equal(t, 1, proof.LeafIndex)

	// Verify inclusion proof
	valid := controlplane.VerifyInclusionProof(root, proof)
	assert.True(t, valid)
}

// TestSUHConsistencyProof tests consistency proofs between old and new SUHs
func TestSUHConsistencyProof(t *testing.T) {
	// Create old tree with 3 updates
	oldUpdateIDs := [][32]byte{
		{1, 1, 1},
		{2, 2, 2},
		{3, 3, 3},
	}

	oldTree := controlplane.NewBinaryMerkleTree(oldUpdateIDs)
	oldRoot := oldTree.GetRoot()

	// Create new tree with 5 updates (includes old ones)
	newUpdateIDs := [][32]byte{
		{1, 1, 1},
		{2, 2, 2},
		{3, 3, 3},
		{4, 4, 4},
		{5, 5, 5},
	}

	newTree := controlplane.NewBinaryMerkleTree(newUpdateIDs)
	newRoot := newTree.GetRoot()

	// Generate consistency proof
	proof, err := newTree.GenerateConsistencyProof(3)
	require.NoError(t, err)
	assert.NotNil(t, proof)
	assert.Equal(t, 3, proof.OldSize)
	assert.Equal(t, 5, proof.NewSize)

	// Verify consistency proof
	valid := controlplane.VerifyConsistencyProof(oldRoot, newRoot, proof)
	assert.True(t, valid)
}

// TestAntiEntropyDigest tests CPDigest computation and comparison
func TestAntiEntropyDigest(t *testing.T) {
	// Create admin key
	identityKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Create admin state
	adminState, err := controlplane.NewAdminState(identityKey.PublicKey, 1000)
	require.NoError(t, err)

	// Create anti-entropy manager
	aem := controlplane.NewAntiEntropyManager(adminState)
	assert.NotNil(t, aem)

	// Compute digest
	digest := aem.ComputeCPDigest()
	assert.NotNil(t, digest)
	assert.Equal(t, uint32(0x4d455348), digest.Proto)
	assert.Equal(t, uint64(0), digest.MaxEpoch) // No updates yet
}

// TestAntiEntropyReconciliation tests anti-entropy reconciliation
func TestAntiEntropyReconciliation(t *testing.T) {
	// Create two nodes with different states
	identityKey1, _ := crypto.GenerateIdentityKey()
	identityKey2, _ := crypto.GenerateIdentityKey()

	adminState1, _ := controlplane.NewAdminState(identityKey1.PublicKey, 1000)
	adminState2, _ := controlplane.NewAdminState(identityKey2.PublicKey, 1000)

	aem1 := controlplane.NewAntiEntropyManager(adminState1)
	aem2 := controlplane.NewAntiEntropyManager(adminState2)

	// Node 2 has more recent state
	digest2 := aem2.ComputeCPDigest()

	// Node 1 reconciles with node 2
	updates, err := aem1.ReconcileWithPeer(digest2)
	require.NoError(t, err)

	// Should return empty updates since states are similar
	assert.Empty(t, updates)
}

// TestAntiEntropyRateLimiting tests bandwidth rate limiting
func TestAntiEntropyRateLimiting(t *testing.T) {
	rl := controlplane.NewAntiEntropyRateLimiter()

	// Should allow small amounts
	assert.True(t, rl.Allow(1000))
	assert.True(t, rl.Allow(1000))

	// Should deny after exceeding limit
	largeAmount := 110_000 // > 100 KB/s limit
	assert.False(t, rl.Allow(largeAmount))

	// Wait for window reset
	time.Sleep(1100 * time.Millisecond)

	// Should allow again
	assert.True(t, rl.Allow(1000))
}

// TestStalenessDetection tests staleness state detection
func TestStalenessDetection(t *testing.T) {
	freshTTL := 2 * time.Hour
	staleTTL := 12 * time.Hour

	sd := controlplane.NewStalenessDetector(freshTTL, staleTTL)
	assert.NotNil(t, sd)

	// Initially fresh
	now := time.Now()
	peerHints := make(map[crypto.NodeID]uint64)

	state := sd.ComputeStaleness(now, 100, peerHints)
	assert.Equal(t, controlplane.StateFresh, state)

	// Mark update received
	sd.UpdateReceived()

	// Still fresh
	state = sd.ComputeStaleness(now, 100, peerHints)
	assert.Equal(t, controlplane.StateFresh, state)
}

// TestStalenessTransitions tests staleness state transitions
func TestStalenessTransitions(t *testing.T) {
	freshTTL := 100 * time.Millisecond
	staleTTL := 200 * time.Millisecond

	sd := controlplane.NewStalenessDetector(freshTTL, staleTTL)

	peerHints := make(map[crypto.NodeID]uint64)
	myEpoch := uint64(100)

	// Fresh initially
	now := time.Now()
	state := sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateFresh, state)

	// Wait to become stale
	time.Sleep(150 * time.Millisecond)
	now = time.Now()
	state = sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateStale, state)

	// Wait to become too stale
	time.Sleep(100 * time.Millisecond)
	now = time.Now()
	state = sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateTooStale, state)
}

// TestStalenessEpochGap tests epoch-based staleness detection
func TestStalenessEpochGap(t *testing.T) {
	freshTTL := 24 * time.Hour // Long time window
	staleTTL := 48 * time.Hour

	sd := controlplane.NewStalenessDetector(freshTTL, staleTTL)
	sd.UpdateReceived() // Fresh timestamp

	myEpoch := uint64(100)

	// Peer is slightly ahead (< 10 epochs)
	peerHints := map[crypto.NodeID]uint64{
		{1, 1, 1}: 105,
	}

	now := time.Now()
	state := sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateFresh, state)

	// Peer is moderately ahead (10-100 epochs)
	peerHints = map[crypto.NodeID]uint64{
		{1, 1, 1}: 150,
	}

	state = sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateStale, state)

	// Peer is far ahead (> 100 epochs)
	peerHints = map[crypto.NodeID]uint64{
		{1, 1, 1}: 250,
	}

	state = sd.ComputeStaleness(now, myEpoch, peerHints)
	assert.Equal(t, controlplane.StateTooStale, state)
}

// TestStalenessBehavior tests role-specific staleness behavior
func TestStalenessBehavior(t *testing.T) {
	// Test FRESH behavior
	freshBehavior := controlplane.GetBehavior(controlplane.StateFresh, controlplane.NodeRoleClient)
	assert.True(t, freshBehavior.CanCreateFlow)
	assert.True(t, freshBehavior.CanDiscoverPaths)
	assert.True(t, freshBehavior.AcceptSelfClaims)
	assert.True(t, freshBehavior.AcceptThirdPartyClaims)
	assert.Equal(t, controlplane.AntiEntropyInterval, freshBehavior.AntiEntropyInterval)

	// Test STALE behavior
	staleBehavior := controlplane.GetBehavior(controlplane.StateStale, controlplane.NodeRoleClient)
	assert.True(t, staleBehavior.CanCreateFlow)
	assert.True(t, staleBehavior.CanDiscoverPaths)
	assert.True(t, staleBehavior.AcceptSelfClaims)
	assert.False(t, staleBehavior.AcceptThirdPartyClaims) // Reject third-party
	assert.Equal(t, controlplane.AntiEntropyIntervalStale, staleBehavior.AntiEntropyInterval)

	// Test TOO_STALE behavior for client
	tooStaleBehaviorClient := controlplane.GetBehavior(controlplane.StateTooStale, controlplane.NodeRoleClient)
	assert.False(t, tooStaleBehaviorClient.CanCreateFlow) // REFUSE new flows
	assert.False(t, tooStaleBehaviorClient.CanDiscoverPaths)
	assert.True(t, tooStaleBehaviorClient.AcceptSelfClaims)
	assert.False(t, tooStaleBehaviorClient.AcceptThirdPartyClaims)
	assert.Equal(t, controlplane.AntiEntropyIntervalEmergency, tooStaleBehaviorClient.AntiEntropyInterval)

	// Test TOO_STALE behavior for relay
	tooStaleBehaviorRelay := controlplane.GetBehavior(controlplane.StateTooStale, controlplane.NodeRoleRelay)
	assert.False(t, tooStaleBehaviorRelay.CanCreateFlow) // REFUSE new flows
	assert.False(t, tooStaleBehaviorRelay.CanDiscoverPaths)
	assert.Equal(t, controlplane.AntiEntropyIntervalEmergency, tooStaleBehaviorRelay.AntiEntropyInterval)
}

// TestStalenessFlowAdmission tests flow admission control based on staleness
func TestStalenessFlowAdmission(t *testing.T) {
	freshTTL := 100 * time.Millisecond
	staleTTL := 200 * time.Millisecond

	sd := controlplane.NewStalenessDetector(freshTTL, staleTTL)

	peerHints := make(map[crypto.NodeID]uint64)
	myEpoch := uint64(100)

	// Fresh: can create flow
	now := time.Now()
	err := sd.CanCreateNewFlow(now, myEpoch, peerHints, controlplane.NodeRoleClient)
	assert.NoError(t, err)

	// Wait to become too stale
	time.Sleep(250 * time.Millisecond)
	now = time.Now()

	// Too stale: cannot create flow
	err = sd.CanCreateNewFlow(now, myEpoch, peerHints, controlplane.NodeRoleClient)
	assert.Error(t, err)
	assert.Equal(t, controlplane.ErrTooStaleRefuseFlow, err)
}

// TestAntiEntropyInterval tests dynamic anti-entropy interval
func TestAntiEntropyInterval(t *testing.T) {
	freshTTL := 100 * time.Millisecond
	staleTTL := 200 * time.Millisecond

	sd := controlplane.NewStalenessDetector(freshTTL, staleTTL)

	peerHints := make(map[crypto.NodeID]uint64)
	myEpoch := uint64(100)

	// Fresh: 60s interval
	now := time.Now()
	interval := sd.GetAntiEntropyInterval(now, myEpoch, peerHints, controlplane.NodeRoleClient)
	assert.Equal(t, controlplane.AntiEntropyInterval, interval)

	// Stale: 30s interval
	time.Sleep(150 * time.Millisecond)
	now = time.Now()
	interval = sd.GetAntiEntropyInterval(now, myEpoch, peerHints, controlplane.NodeRoleClient)
	assert.Equal(t, controlplane.AntiEntropyIntervalStale, interval)

	// Too stale: 10s interval
	time.Sleep(100 * time.Millisecond)
	now = time.Now()
	interval = sd.GetAntiEntropyInterval(now, myEpoch, peerHints, controlplane.NodeRoleClient)
	assert.Equal(t, controlplane.AntiEntropyIntervalEmergency, interval)
}

// TestCPDigestSerialization tests CPDigest serialization and deserialization
func TestCPDigestSerialization(t *testing.T) {
	digest := &controlplane.CPDigest{
		Proto:          0x4d455348,
		MaxEpoch:       1000,
		MaxPolicyEpoch: 1000,
		LatestSUHHash:  [32]byte{0xaa, 0xbb, 0xcc},
		Frontier: []*controlplane.FrontierEntry{
			{Epoch: 100, UpdateID: [32]byte{1, 1, 1}},
			{Epoch: 200, UpdateID: [32]byte{2, 2, 2}},
		},
	}

	// Serialize
	buf := controlplane.SerializeCPDigest(digest)
	assert.NotEmpty(t, buf)

	// Deserialize
	digest2, err := controlplane.DeserializeCPDigest(buf)
	require.NoError(t, err)
	assert.Equal(t, digest.Proto, digest2.Proto)
	assert.Equal(t, digest.MaxEpoch, digest2.MaxEpoch)
	assert.Equal(t, digest.MaxPolicyEpoch, digest2.MaxPolicyEpoch)
	assert.Equal(t, digest.LatestSUHHash, digest2.LatestSUHHash)
	assert.Equal(t, len(digest.Frontier), len(digest2.Frontier))
}

// TestCPGetRangeSerialization tests CPGetRange serialization
func TestCPGetRangeSerialization(t *testing.T) {
	req := &controlplane.CPGetRange{
		Proto:      0x4d455348,
		EpochFrom:  100,
		EpochTo:    200,
		MaxUpdates: 50,
	}

	// Serialize
	buf := controlplane.SerializeCPGetRange(req)
	assert.NotEmpty(t, buf)

	// Deserialize
	req2, err := controlplane.DeserializeCPGetRange(buf)
	require.NoError(t, err)
	assert.Equal(t, req.Proto, req2.Proto)
	assert.Equal(t, req.EpochFrom, req2.EpochFrom)
	assert.Equal(t, req.EpochTo, req2.EpochTo)
	assert.Equal(t, req.MaxUpdates, req2.MaxUpdates)
}

// TestMajoritySUHSelection tests majority SUH selection during bootstrap
func TestMajoritySUHSelection(t *testing.T) {
	// Create SUH with specific Merkle root
	merkleRoot1 := [32]byte{1, 1, 1}
	suh1 := &controlplane.SignedUpdateHistory{
		Proto:      0x4d455348,
		BatchID:    "batch-1",
		EpochMin:   0,
		EpochMax:   100,
		MerkleRoot: merkleRoot1,
		Timestamp:  time.Now().Unix(),
	}

	merkleRoot2 := [32]byte{2, 2, 2}
	suh2 := &controlplane.SignedUpdateHistory{
		Proto:      0x4d455348,
		BatchID:    "batch-2",
		EpochMin:   0,
		EpochMax:   100,
		MerkleRoot: merkleRoot2,
		Timestamp:  time.Now().Unix(),
	}

	// Create snapshots: 3 with suh1, 2 with suh2
	snapshots := []*controlplane.BootstrapSnapshotResp{
		{LatestSUH: suh1},
		{LatestSUH: suh1},
		{LatestSUH: suh1},
		{LatestSUH: suh2},
		{LatestSUH: suh2},
	}

	// Find majority
	majority := controlplane.FindMajoritySUH(snapshots)
	require.NotNil(t, majority)
	assert.Equal(t, suh1.MerkleRoot, majority.MerkleRoot)
}

// TestNoMajoritySUH tests when no majority SUH exists
func TestNoMajoritySUH(t *testing.T) {
	// Create 3 different SUHs (no majority)
	snapshots := []*controlplane.BootstrapSnapshotResp{
		{LatestSUH: &controlplane.SignedUpdateHistory{MerkleRoot: [32]byte{1, 1, 1}}},
		{LatestSUH: &controlplane.SignedUpdateHistory{MerkleRoot: [32]byte{2, 2, 2}}},
		{LatestSUH: &controlplane.SignedUpdateHistory{MerkleRoot: [32]byte{3, 3, 3}}},
	}

	majority := controlplane.FindMajoritySUH(snapshots)
	assert.Nil(t, majority) // No majority
}
