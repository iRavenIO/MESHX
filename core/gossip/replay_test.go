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
// Replay Protection Tests
// ===========================

func TestNewReplayProtection(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	require.NotNil(t, rp)
	assert.Equal(t, 5*time.Minute, rp.windowSize)
	assert.Equal(t, 10000, rp.maxEntries)
}

func TestReplayProtection_Check_New(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	nonce := uint64(12345)
	timestamp := time.Now()

	// First check: should accept (new nonce)
	result := rp.Check(nonce, timestamp)
	assert.True(t, result, "First check should accept new nonce")
}

func TestReplayProtection_Check_Replay(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	nonce := uint64(12345)
	timestamp := time.Now()

	// First check: accept
	result1 := rp.Check(nonce, timestamp)
	assert.True(t, result1)

	// Second check: reject (replay)
	result2 := rp.Check(nonce, timestamp)
	assert.False(t, result2, "Second check should reject replay")
}

func TestReplayProtection_CheckAndMark_TooOld(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Create message with old timestamp
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg.Timestamp = uint64(time.Now().Add(-10 * time.Minute).UnixMilli())
	msg.Sign(privateKey)

	// Should reject (too old)
	err = rp.CheckAndMark(msg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too old")
}

func TestReplayProtection_CheckAndMark_FromFuture(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	// Create message with future timestamp (more than 5s skew)
	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg.Timestamp = uint64(time.Now().Add(10 * time.Second).UnixMilli())
	msg.Sign(privateKey)

	// Should reject (from future)
	err = rp.CheckAndMark(msg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "from future")
}

func TestReplayProtection_CheckAndMark_Replay(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	var senderID NodeID
	copy(senderID[:], publicKey)

	msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
	msg.Sign(privateKey)

	// First check: accept
	err = rp.CheckAndMark(msg)
	require.NoError(t, err)

	// Second check: reject (replay)
	err = rp.CheckAndMark(msg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "replay detected")
}

func TestReplayProtection_MaxEntriesEviction(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10)

	timestamp := time.Now()

	// Add 15 entries (exceeds maxEntries = 10)
	for i := uint64(0); i < 15; i++ {
		rp.Check(i, timestamp)
	}

	stats := rp.GetStats()

	// Should have evicted some entries to stay under maxEntries
	assert.LessOrEqual(t, stats.SeenCount, 10)
}

func TestReplayProtection_Cleanup(t *testing.T) {
	rp := NewReplayProtection(100*time.Millisecond, 10000)

	// Add some old entries
	oldTimestamp := time.Now().Add(-200 * time.Millisecond)
	rp.Check(1, oldTimestamp)
	rp.Check(2, oldTimestamp)

	// Wait for old entries to age
	time.Sleep(150 * time.Millisecond)

	// Add recent entries AFTER the sleep
	recentTimestamp := time.Now()
	rp.Check(3, recentTimestamp)
	rp.Check(4, recentTimestamp)

	// Run cleanup
	rp.cleanup()

	// Old entries should be removed
	result1 := rp.Check(1, time.Now())
	assert.True(t, result1, "Old entry should be cleaned up and re-accepted")

	// Recent entries should still be there
	result2 := rp.Check(3, time.Now())
	assert.False(t, result2, "Recent entry should still be rejected as replay")
}

func TestReplayProtection_GetStats(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	timestamp := time.Now()
	rp.Check(1, timestamp)
	rp.Check(2, timestamp)
	rp.Check(3, timestamp)

	stats := rp.GetStats()

	assert.Equal(t, 3, stats.SeenCount)
	assert.Equal(t, 10000, stats.MaxEntries)
	assert.Equal(t, 5*time.Minute, stats.WindowSize)
}

func TestReplayProtection_Reset(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	timestamp := time.Now()
	rp.Check(1, timestamp)
	rp.Check(2, timestamp)

	// Before reset
	stats1 := rp.GetStats()
	assert.Equal(t, 2, stats1.SeenCount)

	// Reset
	rp.Reset()

	// After reset
	stats2 := rp.GetStats()
	assert.Equal(t, 0, stats2.SeenCount)

	// Nonces should be re-accepted
	result := rp.Check(1, time.Now())
	assert.True(t, result)
}

func TestReplayProtection_ConcurrentAccess(t *testing.T) {
	rp := NewReplayProtection(5*time.Minute, 10000)

	// Concurrent writes
	done := make(chan bool)

	for i := 0; i < 10; i++ {
		go func(offset uint64) {
			timestamp := time.Now()
			for j := uint64(0); j < 100; j++ {
				nonce := offset*100 + j
				rp.Check(nonce, timestamp)
			}
			done <- true
		}(uint64(i))
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	stats := rp.GetStats()

	// Should have inserted 1000 entries (no duplicates in this test)
	assert.Equal(t, 1000, stats.SeenCount)
}

func BenchmarkReplayProtection_Check(b *testing.B) {
	rp := NewReplayProtection(5*time.Minute, 100000)
	timestamp := time.Now()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rp.Check(uint64(i), timestamp)
	}
}

func BenchmarkReplayProtection_CheckAndMark(b *testing.B) {
	rp := NewReplayProtection(5*time.Minute, 100000)

	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)
	var senderID NodeID
	copy(senderID[:], publicKey)

	messages := make([]*MessageEnvelope, b.N)
	for i := 0; i < b.N; i++ {
		msg := NewMessageEnvelope(MessageTypePeerAnnounce, senderID, 10, []byte("test"))
		msg.Nonce = uint64(i) // Unique nonces
		msg.Sign(privateKey)
		messages[i] = msg
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rp.CheckAndMark(messages[i])
	}
}
