package dataplane

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	protobuf "google.golang.org/protobuf/proto"
)

// RelayForwarder handles chunk forwarding at relay nodes
type RelayForwarder struct {
	nodeID NodeID

	// Per-hop crypto for header decryption
	hopCrypto *HopCrypto

	// Flow tracking (bounded)
	activeFlows   map[string]*RelayFlow
	maxFlows      int
	flowsAccepted uint64
	flowsRejected uint64

	// Chunk processing metrics
	chunksForwarded uint64
	chunksDrop      uint64
	chunksOversized uint64
	chunksTampered  uint64

	mu sync.RWMutex
}

// RelayFlow tracks a flow passing through this relay
type RelayFlow struct {
	LocalFlowID  [8]byte
	CreatedAt    time.Time
	LastSeenAt   time.Time
	ChunksForwarded uint64
	BytesForwarded  uint64

	// Rate limiting (simple token bucket)
	tokens       float64
	maxTokens    float64
	refillRate   float64 // tokens per second
	lastRefill   time.Time

	// Queue watermark (PR-9)
	QueueWatermark *RelayQueueWatermark
	QueueSize      uint32 // Current queue size

	mu sync.Mutex
}

// NewRelayForwarder creates a new relay forwarder
func NewRelayForwarder(nodeID NodeID, hopKey [32]byte, maxFlows int) (*RelayForwarder, error) {
	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		return nil, fmt.Errorf("create hop crypto: %w", err)
	}

	return &RelayForwarder{
		nodeID:      nodeID,
		hopCrypto:   hopCrypto,
		activeFlows: make(map[string]*RelayFlow),
		maxFlows:    maxFlows,
	}, nil
}

// ForwardChunk processes and forwards a chunk
// Returns: (should_forward, next_hop_token, error)
func (rf *RelayForwarder) ForwardChunk(chunk *proto.Chunk) (bool, []byte, error) {
	// First-pass validation (no decryption)
	if err := VerifyChunkIntegrity(chunk); err != nil {
		atomic.AddUint64(&rf.chunksOversized, 1)
		return false, nil, fmt.Errorf("integrity check failed: %w", err)
	}

	// Decrypt hop header
	hopHeaderBytes, err := rf.hopCrypto.DecryptHopHeader(chunk.HopHeaderCiphertext)
	if err != nil {
		atomic.AddUint64(&rf.chunksTampered, 1)
		return false, nil, fmt.Errorf("hop header decryption failed: %w", err)
	}

	var hopHeader proto.HopHeader
	if err := protobuf.Unmarshal(hopHeaderBytes, &hopHeader); err != nil {
		atomic.AddUint64(&rf.chunksTampered, 1)
		return false, nil, fmt.Errorf("hop header unmarshal failed: %w", err)
	}

	// Enforce TTL
	if hopHeader.Ttl == 0 {
		atomic.AddUint64(&rf.chunksDrop, 1)
		return false, nil, fmt.Errorf("TTL expired")
	}

	// Validate E2E length
	if uint32(len(chunk.E2ECiphertext)) != hopHeader.E2ELen {
		atomic.AddUint64(&rf.chunksTampered, 1)
		return false, nil, fmt.Errorf("E2E length mismatch")
	}

	// Track flow
	flowKey := string(hopHeader.LocalFlowId)
	flow, err := rf.getOrCreateFlow(flowKey)
	if err != nil {
		atomic.AddUint64(&rf.flowsRejected, 1)
		return false, nil, fmt.Errorf("flow tracking failed: %w", err)
	}

	// Rate limiting
	if !flow.consumeToken() {
		atomic.AddUint64(&rf.chunksDrop, 1)
		return false, nil, fmt.Errorf("rate limit exceeded")
	}

	// Update flow stats
	flow.mu.Lock()
	flow.ChunksForwarded++
	flow.BytesForwarded += uint64(len(chunk.E2ECiphertext))
	flow.LastSeenAt = time.Now()
	flow.mu.Unlock()

	// Decrement TTL
	hopHeader.Ttl--

	// Re-encrypt hop header with updated TTL
	hopHeaderBytes, err = protobuf.Marshal(&hopHeader)
	if err != nil {
		return false, nil, fmt.Errorf("marshal hop header: %w", err)
	}

	newHopHeaderCiphertext, err := rf.hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		return false, nil, fmt.Errorf("encrypt hop header: %w", err)
	}

	// Update chunk with new hop header
	chunk.HopHeaderCiphertext = newHopHeaderCiphertext

	atomic.AddUint64(&rf.chunksForwarded, 1)

	return true, hopHeader.NextHopToken, nil
}

// getOrCreateFlow gets or creates a relay flow (bounded)
func (rf *RelayForwarder) getOrCreateFlow(flowKey string) (*RelayFlow, error) {
	rf.mu.RLock()
	flow, exists := rf.activeFlows[flowKey]
	rf.mu.RUnlock()

	if exists {
		return flow, nil
	}

	// Create new flow (check bounds first)
	rf.mu.Lock()
	defer rf.mu.Unlock()

	// Double-check after acquiring write lock
	if flow, exists := rf.activeFlows[flowKey]; exists {
		return flow, nil
	}

	// Enforce max flows limit
	if len(rf.activeFlows) >= rf.maxFlows {
		return nil, fmt.Errorf("max flows limit reached: %d", rf.maxFlows)
	}

	var localFlowID [8]byte
	copy(localFlowID[:], flowKey)

	newFlow := &RelayFlow{
		LocalFlowID:    localFlowID,
		CreatedAt:      time.Now(),
		LastSeenAt:     time.Now(),
		tokens:         100.0, // Initial token bucket
		maxTokens:      100.0,
		refillRate:     10.0, // 10 tokens/sec
		lastRefill:     time.Now(),
		QueueWatermark: NewRelayQueueWatermark(1000), // 1000 chunk capacity
		QueueSize:      0,
	}

	rf.activeFlows[flowKey] = newFlow
	atomic.AddUint64(&rf.flowsAccepted, 1)

	return newFlow, nil
}

// consumeToken attempts to consume a rate limit token
func (rf *RelayFlow) consumeToken() bool {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	// Refill tokens based on elapsed time
	now := time.Now()
	elapsed := now.Sub(rf.lastRefill).Seconds()
	rf.tokens = min(rf.maxTokens, rf.tokens+rf.refillRate*elapsed)
	rf.lastRefill = now

	// Check if token available
	if rf.tokens < 1.0 {
		return false
	}

	rf.tokens -= 1.0
	return true
}

// CleanupStaleFlows removes flows that haven't seen activity in timeout duration
func (rf *RelayForwarder) CleanupStaleFlows(timeout time.Duration) int {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	now := time.Now()
	removed := 0

	for key, flow := range rf.activeFlows {
		flow.mu.Lock()
		lastSeen := flow.LastSeenAt
		flow.mu.Unlock()

		if now.Sub(lastSeen) > timeout {
			delete(rf.activeFlows, key)
			removed++
		}
	}

	return removed
}

// GetStats returns relay forwarding statistics
func (rf *RelayForwarder) GetStats() RelayStats {
	rf.mu.RLock()
	activeFlowCount := len(rf.activeFlows)
	rf.mu.RUnlock()

	return RelayStats{
		ActiveFlows:     activeFlowCount,
		FlowsAccepted:   atomic.LoadUint64(&rf.flowsAccepted),
		FlowsRejected:   atomic.LoadUint64(&rf.flowsRejected),
		ChunksForwarded: atomic.LoadUint64(&rf.chunksForwarded),
		ChunksDrop:      atomic.LoadUint64(&rf.chunksDrop),
		ChunksOversized: atomic.LoadUint64(&rf.chunksOversized),
		ChunksTampered:  atomic.LoadUint64(&rf.chunksTampered),
	}
}

// RelayStats holds relay forwarding statistics
type RelayStats struct {
	ActiveFlows     int
	FlowsAccepted   uint64
	FlowsRejected   uint64
	ChunksForwarded uint64
	ChunksDrop      uint64
	ChunksOversized uint64
	ChunksTampered  uint64
}

// UpdateQueueSize updates the relay queue size and checks for congestion
func (rf *RelayFlow) UpdateQueueSize(size uint32) bool {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	rf.QueueSize = size
	if rf.QueueWatermark != nil {
		return rf.QueueWatermark.UpdateQueueSize(size)
	}
	return false
}

// IsCongested returns true if the relay queue is congested
func (rf *RelayFlow) IsCongested() bool {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	if rf.QueueWatermark != nil {
		return rf.QueueWatermark.IsCongested()
	}
	return false
}

// GetQueueUtilization returns queue utilization percentage
func (rf *RelayFlow) GetQueueUtilization() float64 {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	if rf.QueueWatermark != nil {
		return rf.QueueWatermark.GetUtilization()
	}
	return 0.0
}

// min returns the minimum of two float64 values
func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
