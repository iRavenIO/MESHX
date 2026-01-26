package gossip

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ===========================
// Anti-Entropy Tests
// ===========================

func TestNewAntiEntropyEngine(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	require.NotNil(t, ae)
	assert.Equal(t, nodeID, ae.localNodeID)
}

func TestAntiEntropyEngine_RecordMessage(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Create and record message
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg.Sign(privateKey)

	ae.RecordMessage(msg)

	stats := ae.GetStats()
	assert.Equal(t, 1, stats.LocalMessageCount)
}

func TestAntiEntropyEngine_ComputeLocalDigest(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Record some messages
	for i := 0; i < 5; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	// Compute digest
	digest := ae.ComputeLocalDigest()

	assert.Equal(t, nodeID, digest.PeerID)
	assert.Equal(t, 5, digest.MessageCount)
	assert.NotZero(t, digest.StateHash)
	assert.NotZero(t, digest.HighWaterMark)
}

func TestAntiEntropyEngine_CompareDigests_SameState(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	// Compute local digest (empty)
	localDigest := ae.ComputeLocalDigest()

	// Compare with itself
	missing := ae.CompareDigests(localDigest)

	// No missing messages
	assert.Nil(t, missing)
}

func TestAntiEntropyEngine_CompareDigests_PeerHasMore(t *testing.T) {
	var nodeID1, nodeID2 NodeID
	rand.Read(nodeID1[:])
	rand.Read(nodeID2[:])

	ae1 := NewAntiEntropyEngine(nodeID1)
	ae2 := NewAntiEntropyEngine(nodeID2)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// ae1 has 2 messages
	for i := 0; i < 2; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae1.RecordMessage(msg)
	}

	// ae2 has 5 messages
	for i := 0; i < 5; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae2.RecordMessage(msg)
	}

	digest2 := ae2.ComputeLocalDigest()

	// ae1 compares with ae2 (ae2 has more)
	missing := ae1.CompareDigests(digest2)

	// ae1 should detect it's missing messages
	assert.NotNil(t, missing)
	assert.Greater(t, len(missing), 0)
}

func TestAntiEntropyEngine_GetMissingMessages(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Record messages with known nonces
	messages := make([]*MessageEnvelope, 3)
	nonces := []uint64{100, 200, 300}

	for i, nonce := range nonces {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Nonce = nonce
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
		messages[i] = msg
	}

	// Request nonces 100 and 300
	missingMessages := ae.GetMissingMessages([]uint64{100, 300, 999}) // 999 doesn't exist

	// Should return 2 messages (100 and 300)
	assert.Equal(t, 2, len(missingMessages))
}

func TestAntiEntropyEngine_UpdatePeerDigest(t *testing.T) {
	var nodeID1, nodeID2 NodeID
	rand.Read(nodeID1[:])
	rand.Read(nodeID2[:])

	ae := NewAntiEntropyEngine(nodeID1)

	// Create peer digest
	peerDigest := &StateDigest{
		PeerID:        nodeID2,
		Timestamp:     time.Now(),
		MessageCount:  10,
		HighWaterMark: 12345,
	}

	// Update peer digest
	ae.UpdatePeerDigest(nodeID2, peerDigest)

	// Retrieve peer digest
	retrieved, err := ae.GetPeerDigest(nodeID2)
	require.NoError(t, err)
	assert.Equal(t, peerDigest.PeerID, retrieved.PeerID)
	assert.Equal(t, peerDigest.MessageCount, retrieved.MessageCount)
}

func TestAntiEntropyEngine_GetPeerDigest_NotFound(t *testing.T) {
	var nodeID1, nodeID2 NodeID
	rand.Read(nodeID1[:])
	rand.Read(nodeID2[:])

	ae := NewAntiEntropyEngine(nodeID1)

	// Try to get digest for peer that doesn't exist
	_, err := ae.GetPeerDigest(nodeID2)
	assert.Error(t, err)
}

func TestAntiEntropyEngine_ShouldRunAntiEntropy(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	// Just ran anti-entropy
	lastRun := time.Now()

	// Should not run immediately
	assert.False(t, ae.ShouldRunAntiEntropy(lastRun))

	// Should run after interval
	oldLastRun := time.Now().Add(-35 * time.Second)
	assert.True(t, ae.ShouldRunAntiEntropy(oldLastRun))
}

func TestAntiEntropyEngine_CleanupOldMessages(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Add old messages
	for i := 0; i < 3; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Timestamp = uint64(time.Now().Add(-10 * time.Minute).UnixMilli())
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	// Add recent messages
	for i := 0; i < 2; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	// Before cleanup
	statsBefore := ae.GetStats()
	assert.Equal(t, 5, statsBefore.LocalMessageCount)

	// Cleanup messages older than 5 minutes
	removed := ae.CleanupOldMessages(5 * time.Minute)

	// Should have removed 3 old messages
	assert.Equal(t, 3, removed)

	// After cleanup
	statsAfter := ae.GetStats()
	assert.Equal(t, 2, statsAfter.LocalMessageCount)
}

func TestAntiEntropyEngine_GetStats(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Record messages
	for i := 0; i < 3; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	// Add peer digest
	var peerID NodeID
	rand.Read(peerID[:])

	peerDigest := &StateDigest{
		PeerID:       peerID,
		MessageCount: 5,
	}
	ae.UpdatePeerDigest(peerID, peerDigest)

	stats := ae.GetStats()

	assert.Equal(t, 3, stats.LocalMessageCount)
	assert.Equal(t, 1, stats.PeerDigestCount)
	assert.Equal(t, DefaultAntiEntropyInterval, stats.Interval)
}

func TestAntiEntropyEngine_MaxEntries(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Add more than MaxDigestEntries messages
	for i := 0; i < MaxDigestEntries+100; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	stats := ae.GetStats()

	// Should be bounded to MaxDigestEntries
	assert.LessOrEqual(t, stats.LocalMessageCount, MaxDigestEntries)
}

func BenchmarkAntiEntropyEngine_ComputeLocalDigest(b *testing.B) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)
	var senderID NodeID
	copy(senderID[:], publicKey)

	// Add 100 messages
	for i := 0; i < 100; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		ae.RecordMessage(msg)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ae.ComputeLocalDigest()
	}
}

func BenchmarkAntiEntropyEngine_RecordMessage(b *testing.B) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	ae := NewAntiEntropyEngine(nodeID)

	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)
	var senderID NodeID
	copy(senderID[:], publicKey)

	messages := make([]*MessageEnvelope, b.N)
	for i := 0; i < b.N; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Sign(privateKey)
		messages[i] = msg
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ae.RecordMessage(messages[i])
	}
}
