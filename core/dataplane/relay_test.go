package dataplane

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	protobuf "google.golang.org/protobuf/proto"
)

func TestRelayForwarder_ForwardChunk(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 100)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	// Create a test chunk
	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	hopHeader := &proto.HopHeader{
		LocalFlowId:  []byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathId:       1,
		ChunkSeq:     42,
		Ttl:          5,
		Flags:        0,
		NextHopToken: []byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99},
		E2ELen:       100,
	}

	hopHeaderBytes, err := protobuf.Marshal(hopHeader)
	if err != nil {
		t.Fatalf("Marshal hop header: %v", err)
	}

	hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		t.Fatalf("Encrypt hop header: %v", err)
	}

	testChunk := &proto.Chunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       make([]byte, 100), // Dummy E2E payload
	}

	// Forward chunk
	shouldForward, nextHopToken, err := relay.ForwardChunk(testChunk)
	if err != nil {
		t.Fatalf("ForwardChunk: %v", err)
	}

	if !shouldForward {
		t.Error("Expected chunk to be forwarded")
	}

	if len(nextHopToken) != 16 {
		t.Errorf("Expected next hop token length 16, got %d", len(nextHopToken))
	}

	// Verify TTL was decremented
	decryptedHeader, err := hopCrypto.DecryptHopHeader(testChunk.HopHeaderCiphertext)
	if err != nil {
		t.Fatalf("Decrypt updated hop header: %v", err)
	}

	var updatedHeader proto.HopHeader
	if err := protobuf.Unmarshal(decryptedHeader, &updatedHeader); err != nil {
		t.Fatalf("Unmarshal updated hop header: %v", err)
	}

	if updatedHeader.Ttl != 4 {
		t.Errorf("Expected TTL=4, got %d", updatedHeader.Ttl)
	}

	// Check stats
	stats := relay.GetStats()
	if stats.ChunksForwarded != 1 {
		t.Errorf("Expected 1 chunk forwarded, got %d", stats.ChunksForwarded)
	}
}

func TestRelayForwarder_TTLExpiry(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 100)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	// Create chunk with TTL=0
	hopHeader := &proto.HopHeader{
		LocalFlowId:  []byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathId:       1,
		ChunkSeq:     1,
		Ttl:          0, // Already expired
		Flags:        0,
		NextHopToken: make([]byte, 16),
		E2ELen:       50,
	}

	hopHeaderBytes, err := protobuf.Marshal(hopHeader)
	if err != nil {
		t.Fatalf("Marshal hop header: %v", err)
	}

	hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		t.Fatalf("Encrypt hop header: %v", err)
	}

	testChunk := &proto.Chunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       make([]byte, 50),
	}

	// Forward should fail due to TTL=0
	shouldForward, _, err := relay.ForwardChunk(testChunk)
	if err == nil {
		t.Error("Expected error for TTL=0")
	}

	if shouldForward {
		t.Error("Should not forward chunk with TTL=0")
	}

	// Check drop counter
	stats := relay.GetStats()
	if stats.ChunksDrop != 1 {
		t.Errorf("Expected 1 dropped chunk, got %d", stats.ChunksDrop)
	}
}

func TestRelayForwarder_OversizedChunk(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 100)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	// Create oversized chunk
	testChunk := &proto.Chunk{
		HopHeaderCiphertext: make([]byte, 1000),
		E2ECiphertext:       make([]byte, MaxChunkTotalSize+1000), // Oversized
	}

	// Forward should fail
	shouldForward, _, err := relay.ForwardChunk(testChunk)
	if err == nil {
		t.Error("Expected error for oversized chunk")
	}

	if shouldForward {
		t.Error("Should not forward oversized chunk")
	}

	stats := relay.GetStats()
	if stats.ChunksOversized != 1 {
		t.Errorf("Expected 1 oversized chunk, got %d", stats.ChunksOversized)
	}
}

func TestRelayForwarder_TamperedHeader(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 100)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	// Create chunk with tampered hop header
	testChunk := &proto.Chunk{
		HopHeaderCiphertext: []byte{0xDE, 0xAD, 0xBE, 0xEF}, // Invalid/tampered
		E2ECiphertext:       make([]byte, 100),
	}

	// Forward should fail
	shouldForward, _, err := relay.ForwardChunk(testChunk)
	if err == nil {
		t.Error("Expected error for tampered hop header")
	}

	if shouldForward {
		t.Error("Should not forward chunk with tampered header")
	}

	stats := relay.GetStats()
	if stats.ChunksTampered != 1 {
		t.Errorf("Expected 1 tampered chunk, got %d", stats.ChunksTampered)
	}
}

func TestRelayForwarder_FlowTracking(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 10) // Small limit for test
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	// Forward chunks from 3 different flows
	for flowIdx := 0; flowIdx < 3; flowIdx++ {
		localFlowID := make([]byte, 8)
		localFlowID[0] = byte(flowIdx)

		hopHeader := &proto.HopHeader{
			LocalFlowId:  localFlowID,
			PathId:       1,
			ChunkSeq:     uint64(flowIdx),
			Ttl:          10,
			Flags:        0,
			NextHopToken: make([]byte, 16),
			E2ELen:       100,
		}

		hopHeaderBytes, err := protobuf.Marshal(hopHeader)
		if err != nil {
			t.Fatalf("Marshal hop header: %v", err)
		}

		hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
		if err != nil {
			t.Fatalf("Encrypt hop header: %v", err)
		}

		testChunk := &proto.Chunk{
			HopHeaderCiphertext: hopHeaderCiphertext,
			E2ECiphertext:       make([]byte, 100),
		}

		_, _, err = relay.ForwardChunk(testChunk)
		if err != nil {
			t.Fatalf("ForwardChunk flow %d: %v", flowIdx, err)
		}
	}

	stats := relay.GetStats()
	if stats.ActiveFlows != 3 {
		t.Errorf("Expected 3 active flows, got %d", stats.ActiveFlows)
	}

	if stats.FlowsAccepted != 3 {
		t.Errorf("Expected 3 accepted flows, got %d", stats.FlowsAccepted)
	}
}

func TestRelayForwarder_MaxFlowsLimit(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	maxFlows := 2
	relay, err := NewRelayForwarder(nodeID, hopKey, maxFlows)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	// Try to forward chunks from 3 flows (exceeds limit)
	var lastErr error
	for flowIdx := 0; flowIdx < 3; flowIdx++ {
		localFlowID := make([]byte, 8)
		localFlowID[0] = byte(flowIdx + 1)

		hopHeader := &proto.HopHeader{
			LocalFlowId:  localFlowID,
			PathId:       1,
			ChunkSeq:     1,
			Ttl:          10,
			Flags:        0,
			NextHopToken: make([]byte, 16),
			E2ELen:       100,
		}

		hopHeaderBytes, err := protobuf.Marshal(hopHeader)
		if err != nil {
			t.Fatalf("Marshal hop header: %v", err)
		}

		hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
		if err != nil {
			t.Fatalf("Encrypt hop header: %v", err)
		}

		testChunk := &proto.Chunk{
			HopHeaderCiphertext: hopHeaderCiphertext,
			E2ECiphertext:       make([]byte, 100),
		}

		_, _, err = relay.ForwardChunk(testChunk)
		lastErr = err
	}

	// Third flow should be rejected
	if lastErr == nil {
		t.Error("Expected error when exceeding max flows limit")
	}

	stats := relay.GetStats()
	if stats.FlowsAccepted != uint64(maxFlows) {
		t.Errorf("Expected %d accepted flows, got %d", maxFlows, stats.FlowsAccepted)
	}

	if stats.FlowsRejected != 1 {
		t.Errorf("Expected 1 rejected flow, got %d", stats.FlowsRejected)
	}
}

func TestRelayForwarder_CleanupStaleFlows(t *testing.T) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 100)
	if err != nil {
		t.Fatalf("NewRelayForwarder: %v", err)
	}

	// Create a flow manually
	flowKey := "testflow"
	flow := &RelayFlow{
		CreatedAt:  time.Now().Add(-10 * time.Minute),
		LastSeenAt: time.Now().Add(-10 * time.Minute), // Old
		tokens:     100,
		maxTokens:  100,
		refillRate: 10,
		lastRefill: time.Now(),
	}

	relay.mu.Lock()
	relay.activeFlows[flowKey] = flow
	relay.mu.Unlock()

	// Cleanup with 5-minute timeout
	removed := relay.CleanupStaleFlows(5 * time.Minute)
	if removed != 1 {
		t.Errorf("Expected 1 flow removed, got %d", removed)
	}

	stats := relay.GetStats()
	if stats.ActiveFlows != 0 {
		t.Errorf("Expected 0 active flows after cleanup, got %d", stats.ActiveFlows)
	}
}

func TestRelayFlow_RateLimiting(t *testing.T) {
	flow := &RelayFlow{
		CreatedAt:  time.Now(),
		LastSeenAt: time.Now(),
		tokens:     2.0, // Only 2 tokens
		maxTokens:  100,
		refillRate: 1.0, // 1 token/sec
		lastRefill: time.Now(),
	}

	// Consume 2 tokens (should succeed)
	if !flow.consumeToken() {
		t.Error("First token consumption failed")
	}

	if !flow.consumeToken() {
		t.Error("Second token consumption failed")
	}

	// Third should fail (no tokens left)
	if flow.consumeToken() {
		t.Error("Third token consumption should fail (rate limited)")
	}

	// Wait for refill and try again
	flow.mu.Lock()
	flow.lastRefill = time.Now().Add(-2 * time.Second) // Simulate 2 seconds passed
	flow.mu.Unlock()

	if !flow.consumeToken() {
		t.Error("Token consumption should succeed after refill")
	}
}

func BenchmarkRelayForwarder_ForwardChunk(b *testing.B) {
	var nodeID NodeID
	rand.Read(nodeID[:])

	var hopKey [32]byte
	rand.Read(hopKey[:])

	relay, err := NewRelayForwarder(nodeID, hopKey, 10000)
	if err != nil {
		b.Fatalf("NewRelayForwarder: %v", err)
	}

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		b.Fatalf("NewHopCrypto: %v", err)
	}

	// Pre-create encrypted chunk
	hopHeader := &proto.HopHeader{
		LocalFlowId:  []byte{1, 2, 3, 4, 5, 6, 7, 8},
		PathId:       1,
		ChunkSeq:     1,
		Ttl:          10,
		Flags:        0,
		NextHopToken: make([]byte, 16),
		E2ELen:       4096,
	}

	hopHeaderBytes, _ := protobuf.Marshal(hopHeader)
	hopHeaderCiphertext, _ := hopCrypto.EncryptHopHeader(hopHeaderBytes)

	testChunk := &proto.Chunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       make([]byte, 4096),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Clone chunk for each iteration
		chunkCopy := &proto.Chunk{
			HopHeaderCiphertext: append([]byte(nil), testChunk.HopHeaderCiphertext...),
			E2ECiphertext:       testChunk.E2ECiphertext,
		}
		_, _, _ = relay.ForwardChunk(chunkCopy)
	}
}
