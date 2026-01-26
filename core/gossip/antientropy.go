package gossip

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sync"
	"time"
)

// Anti-entropy configuration
const (
	DefaultAntiEntropyInterval = 30 * time.Second // How often to run anti-entropy
	MaxDigestEntries           = 1000             // Max entries in a digest
)

// StateDigest represents a compact representation of peer state for anti-entropy
type StateDigest struct {
	// Peer metadata
	PeerID    NodeID
	Timestamp time.Time

	// State summary
	MessageCount int      // Total messages seen
	StateHash    [32]byte // Hash of all message IDs
	HighWaterMark uint64   // Highest sequence number seen

	// Version vector (optional, for causal ordering)
	VersionVector map[NodeID]uint64
}

// AntiEntropyEngine manages state synchronization between peers
type AntiEntropyEngine struct {
	// Local state
	localNodeID NodeID
	messages    map[uint64]*MessageEnvelope // nonce → message

	// Digest cache (peer → digest)
	peerDigests map[NodeID]*StateDigest

	// Configuration
	interval time.Duration

	mu sync.RWMutex
}

// NewAntiEntropyEngine creates a new anti-entropy engine
func NewAntiEntropyEngine(nodeID NodeID) *AntiEntropyEngine {
	return &AntiEntropyEngine{
		localNodeID: nodeID,
		messages:    make(map[uint64]*MessageEnvelope),
		peerDigests: make(map[NodeID]*StateDigest),
		interval:    DefaultAntiEntropyInterval,
	}
}

// RecordMessage records a message in the local state for anti-entropy
func (ae *AntiEntropyEngine) RecordMessage(msg *MessageEnvelope) {
	ae.mu.Lock()
	defer ae.mu.Unlock()

	// Store message (bounded by MaxDigestEntries)
	if len(ae.messages) >= MaxDigestEntries {
		// Evict oldest message (simple approach: remove first entry found)
		for nonce := range ae.messages {
			delete(ae.messages, nonce)
			break
		}
	}

	ae.messages[msg.Nonce] = msg
}

// ComputeLocalDigest computes the local state digest
func (ae *AntiEntropyEngine) ComputeLocalDigest() *StateDigest {
	ae.mu.RLock()
	defer ae.mu.RUnlock()

	digest := &StateDigest{
		PeerID:        ae.localNodeID,
		Timestamp:     time.Now(),
		MessageCount:  len(ae.messages),
		VersionVector: make(map[NodeID]uint64),
	}

	// Compute state hash (hash of all nonces)
	hasher := sha256.New()
	highWaterMark := uint64(0)

	for nonce := range ae.messages {
		// Write nonce to hasher
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], nonce)
		hasher.Write(buf[:])

		// Track high water mark
		if nonce > highWaterMark {
			highWaterMark = nonce
		}
	}

	copy(digest.StateHash[:], hasher.Sum(nil))
	digest.HighWaterMark = highWaterMark

	return digest
}

// CompareDigests compares local digest with peer digest and returns missing nonces
func (ae *AntiEntropyEngine) CompareDigests(peerDigest *StateDigest) []uint64 {
	ae.mu.RLock()
	defer ae.mu.RUnlock()

	// If state hashes match, no difference
	localDigest := ae.computeLocalDigestLocked()
	if localDigest.StateHash == peerDigest.StateHash {
		return nil
	}

	// If peer has more messages, we might be missing some
	if peerDigest.MessageCount > localDigest.MessageCount {
		// Request all nonces we don't have (simplified approach)
		// In production, use a more efficient diff algorithm (Merkle tree, bloom filter, etc.)
		return []uint64{peerDigest.HighWaterMark}
	}

	return nil
}

// computeLocalDigestLocked is the internal version without locking
func (ae *AntiEntropyEngine) computeLocalDigestLocked() *StateDigest {
	digest := &StateDigest{
		PeerID:        ae.localNodeID,
		Timestamp:     time.Now(),
		MessageCount:  len(ae.messages),
		VersionVector: make(map[NodeID]uint64),
	}

	hasher := sha256.New()
	highWaterMark := uint64(0)

	for nonce := range ae.messages {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], nonce)
		hasher.Write(buf[:])

		if nonce > highWaterMark {
			highWaterMark = nonce
		}
	}

	copy(digest.StateHash[:], hasher.Sum(nil))
	digest.HighWaterMark = highWaterMark

	return digest
}

// GetMissingMessages returns messages that the peer is missing
func (ae *AntiEntropyEngine) GetMissingMessages(nonces []uint64) []*MessageEnvelope {
	ae.mu.RLock()
	defer ae.mu.RUnlock()

	messages := make([]*MessageEnvelope, 0, len(nonces))
	for _, nonce := range nonces {
		if msg, exists := ae.messages[nonce]; exists {
			messages = append(messages, msg)
		}
	}

	return messages
}

// UpdatePeerDigest updates the cached digest for a peer
func (ae *AntiEntropyEngine) UpdatePeerDigest(peerID NodeID, digest *StateDigest) {
	ae.mu.Lock()
	defer ae.mu.Unlock()

	ae.peerDigests[peerID] = digest
}

// GetPeerDigest retrieves the cached digest for a peer
func (ae *AntiEntropyEngine) GetPeerDigest(peerID NodeID) (*StateDigest, error) {
	ae.mu.RLock()
	defer ae.mu.RUnlock()

	digest, exists := ae.peerDigests[peerID]
	if !exists {
		return nil, fmt.Errorf("no digest for peer %x", peerID[:8])
	}

	return digest, nil
}

// ShouldRunAntiEntropy checks if it's time to run anti-entropy
func (ae *AntiEntropyEngine) ShouldRunAntiEntropy(lastRun time.Time) bool {
	return time.Since(lastRun) >= ae.interval
}

// GetStats returns anti-entropy statistics
func (ae *AntiEntropyEngine) GetStats() AntiEntropyStats {
	ae.mu.RLock()
	defer ae.mu.RUnlock()

	return AntiEntropyStats{
		LocalMessageCount: len(ae.messages),
		PeerDigestCount:   len(ae.peerDigests),
		Interval:          ae.interval,
	}
}

// AntiEntropyStats holds anti-entropy statistics
type AntiEntropyStats struct {
	LocalMessageCount int
	PeerDigestCount   int
	Interval          time.Duration
}

// CleanupOldMessages removes messages older than a certain age
func (ae *AntiEntropyEngine) CleanupOldMessages(maxAge time.Duration) int {
	ae.mu.Lock()
	defer ae.mu.Unlock()

	removed := 0
	now := time.Now()

	for nonce, msg := range ae.messages {
		msgTime := time.UnixMilli(int64(msg.Timestamp))
		if now.Sub(msgTime) > maxAge {
			delete(ae.messages, nonce)
			removed++
		}
	}

	return removed
}

// AntiEntropyRequest represents a request for missing messages
type AntiEntropyRequest struct {
	Requester NodeID
	Digest    *StateDigest
	Nonces    []uint64 // Specific nonces requested (if known)
}

// AntiEntropyResponse represents a response with missing messages
type AntiEntropyResponse struct {
	Responder NodeID
	Digest    *StateDigest
	Messages  []*MessageEnvelope
}
