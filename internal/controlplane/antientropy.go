package controlplane

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"
	"time"
)

const (
	// Anti-entropy parameters
	AntiEntropyInterval       = 60 * time.Second  // Normal: every 60s
	AntiEntropyIntervalStale  = 30 * time.Second  // Stale: every 30s
	AntiEntropyIntervalEmergency = 10 * time.Second  // Too-stale: every 10s

	AntiEntropyMaxBytesPerSec = 100_000  // 100 KB/s per neighbor
	AntiEntropyMaxUpdatesPerReq = 100

	// Frontier sampling interval
	FrontierSampleInterval = 100  // Sample every 100 epochs
)

// CPDigest represents a Control-Plane Digest for anti-entropy
type CPDigest struct {
	Proto           uint32                    // 0x4d455348
	MaxEpoch        uint64                    // Highest epoch node has seen
	MaxPolicyEpoch  uint64                    // Highest epoch for policy updates
	LatestSUHHash   [32]byte                  // SHA256 of latest SUH batch
	Frontier        []*FrontierEntry          // Sparse checkpoints
}

// FrontierEntry represents a checkpoint in the epoch space
type FrontierEntry struct {
	Epoch    uint64    // Epoch number
	UpdateID [32]byte  // Update ID at this epoch
}

// CPGetRange requests a range of updates
type CPGetRange struct {
	Proto      uint32  // 0x4d455348
	EpochFrom  uint64  // Inclusive
	EpochTo    uint64  // Exclusive
	MaxUpdates uint32  // Limit response size (default: 100)
}

// CPRangeResp contains updates in the requested range
type CPRangeResp struct {
	Proto     uint32          // 0x4d455348
	Updates   []*AdminUpdate  // Updates in range
	HasMore   bool            // True if more updates exist beyond MaxUpdates
}

// AntiEntropyManager manages anti-entropy synchronization
type AntiEntropyManager struct {
	mu sync.RWMutex

	adminState  *AdminState
	rateLimiter *AntiEntropyRateLimiter

	// Stats
	syncCount       uint64
	bytesReceived   uint64
	updatesSynced   uint64
}

// AntiEntropyRateLimiter limits bandwidth usage
type AntiEntropyRateLimiter struct {
	mu sync.Mutex

	bytesSent   uint64
	resetTime   time.Time
	maxPerSec   int
}

// NewAntiEntropyManager creates a new anti-entropy manager
func NewAntiEntropyManager(adminState *AdminState) *AntiEntropyManager {
	return &AntiEntropyManager{
		adminState:  adminState,
		rateLimiter: NewAntiEntropyRateLimiter(),
	}
}

// NewAntiEntropyRateLimiter creates a new rate limiter
func NewAntiEntropyRateLimiter() *AntiEntropyRateLimiter {
	return &AntiEntropyRateLimiter{
		bytesSent: 0,
		resetTime: time.Now(),
		maxPerSec: AntiEntropyMaxBytesPerSec,
	}
}

// Allow checks if sending bytes is allowed
func (rl *AntiEntropyRateLimiter) Allow(bytes int) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	if now.Sub(rl.resetTime) > 1*time.Second {
		// Reset window
		rl.bytesSent = 0
		rl.resetTime = now
	}

	if rl.bytesSent+uint64(bytes) > uint64(rl.maxPerSec) {
		return false
	}

	rl.bytesSent += uint64(bytes)
	return true
}

// ComputeCPDigest computes a control-plane digest for the current state
func (aem *AntiEntropyManager) ComputeCPDigest() *CPDigest {
	aem.mu.RLock()
	defer aem.mu.RUnlock()

	// Get max epoch
	maxEpoch := aem.adminState.GetMaxEpoch()

	// Compute latest SUH hash
	var suhHash [32]byte
	if latestSUH := aem.adminState.GetLatestSUH(); latestSUH != nil {
		// Use the existing AdminBatch - no SerializeSUH needed for now
		// In full implementation, convert AdminBatch to SignedUpdateHistory
		suhHash = sha256.Sum256(latestSUH.MerkleRoot)
	}

	// Build frontier (sample every N epochs)
	frontier := []*FrontierEntry{}
	for epoch := uint64(FrontierSampleInterval); epoch <= maxEpoch; epoch += FrontierSampleInterval {
		if update := aem.adminState.GetUpdateAtEpoch(epoch); update != nil {
			updateID, _ := ComputeUpdateID(update)
			frontier = append(frontier, &FrontierEntry{
				Epoch:    epoch,
				UpdateID: updateID,
			})
		}
	}

	return &CPDigest{
		Proto:          0x4d455348,
		MaxEpoch:       maxEpoch,
		MaxPolicyEpoch: maxEpoch, // Simplified: assume all updates are policy
		LatestSUHHash:  suhHash,
		Frontier:       frontier,
	}
}

// ReconcileWithPeer performs anti-entropy synchronization with a peer
func (aem *AntiEntropyManager) ReconcileWithPeer(peerDigest *CPDigest) ([]*AdminUpdate, error) {
	aem.mu.RLock()
	myDigest := aem.ComputeCPDigest()
	aem.mu.RUnlock()

	// Quick check: same max epoch and SUH hash
	if myDigest.MaxEpoch == peerDigest.MaxEpoch &&
		myDigest.LatestSUHHash == peerDigest.LatestSUHHash {
		return nil, nil // Fully synced
	}

	// Find divergence point
	divergeEpoch := aem.findDivergence(myDigest.Frontier, peerDigest.Frontier)

	// Determine if we need updates from peer
	if peerDigest.MaxEpoch > myDigest.MaxEpoch {
		// We're behind: request missing range
		return aem.requestRange(divergeEpoch, peerDigest.MaxEpoch+1)
	}

	// We're ahead or same: no updates needed from peer
	return nil, nil
}

// findDivergence finds the first epoch where frontiers differ
func (aem *AntiEntropyManager) findDivergence(myFrontier, peerFrontier []*FrontierEntry) uint64 {
	// Build maps for quick lookup
	myMap := make(map[uint64][32]byte)
	for _, entry := range myFrontier {
		myMap[entry.Epoch] = entry.UpdateID
	}

	peerMap := make(map[uint64][32]byte)
	for _, entry := range peerFrontier {
		peerMap[entry.Epoch] = entry.UpdateID
	}

	// Find first mismatch
	for epoch, myID := range myMap {
		if peerID, exists := peerMap[epoch]; exists {
			if myID != peerID {
				return epoch
			}
		}
	}

	// No mismatch found: start from smallest epoch in peer
	minEpoch := uint64(0)
	for _, entry := range peerFrontier {
		if minEpoch == 0 || entry.Epoch < minEpoch {
			minEpoch = entry.Epoch
		}
	}

	return minEpoch
}

// requestRange requests updates in a range (simulated - would send CPGetRange over network)
func (aem *AntiEntropyManager) requestRange(epochFrom, epochTo uint64) ([]*AdminUpdate, error) {
	// In production, this would send a CPGetRange message to the peer
	// For now, we simulate by returning an empty list
	return []*AdminUpdate{}, nil
}

// HandleCPGetRange handles a range request from a peer
func (aem *AntiEntropyManager) HandleCPGetRange(req *CPGetRange) (*CPRangeResp, error) {
	aem.mu.RLock()
	defer aem.mu.RUnlock()

	// Collect updates in range
	updates := []*AdminUpdate{}
	count := uint32(0)
	maxUpdates := req.MaxUpdates
	if maxUpdates == 0 {
		maxUpdates = AntiEntropyMaxUpdatesPerReq
	}

	for epoch := req.EpochFrom; epoch < req.EpochTo && count < maxUpdates; epoch++ {
		if update := aem.adminState.GetUpdateAtEpoch(epoch); update != nil {
			updates = append(updates, update)
			count++
		}
	}

	hasMore := false
	if count >= maxUpdates && req.EpochTo > req.EpochFrom+uint64(maxUpdates) {
		hasMore = true
	}

	return &CPRangeResp{
		Proto:   0x4d455348,
		Updates: updates,
		HasMore: hasMore,
	}, nil
}

// ProcessRangeResp processes a range response from a peer
func (aem *AntiEntropyManager) ProcessRangeResp(resp *CPRangeResp) error {
	aem.mu.Lock()
	defer aem.mu.Unlock()

	applied := 0

	for _, update := range resp.Updates {
		if err := aem.adminState.ApplyUpdate(update); err != nil {
			// Log error but continue with other updates
			continue
		}
		applied++
	}

	// Update stats
	aem.syncCount++
	aem.updatesSynced += uint64(applied)

	return nil
}

// GetStats returns anti-entropy statistics
func (aem *AntiEntropyManager) GetStats() map[string]interface{} {
	aem.mu.RLock()
	defer aem.mu.RUnlock()

	return map[string]interface{}{
		"sync_count":     aem.syncCount,
		"bytes_received": aem.bytesReceived,
		"updates_synced": aem.updatesSynced,
	}
}

// SerializeCPDigest serializes a CPDigest to bytes
func SerializeCPDigest(digest *CPDigest) []byte {
	// Calculate size
	size := 4 + 8 + 8 + 32 + 4 + len(digest.Frontier)*(8+32)

	buf := make([]byte, 0, size)

	// Proto
	protoBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(protoBuf, digest.Proto)
	buf = append(buf, protoBuf...)

	// MaxEpoch
	epochBuf := make([]byte, 8)
	binary.BigEndian.PutUint64(epochBuf, digest.MaxEpoch)
	buf = append(buf, epochBuf...)

	// MaxPolicyEpoch
	binary.BigEndian.PutUint64(epochBuf, digest.MaxPolicyEpoch)
	buf = append(buf, epochBuf...)

	// LatestSUHHash
	buf = append(buf, digest.LatestSUHHash[:]...)

	// Frontier count
	countBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(countBuf, uint32(len(digest.Frontier)))
	buf = append(buf, countBuf...)

	// Frontier entries
	for _, entry := range digest.Frontier {
		binary.BigEndian.PutUint64(epochBuf, entry.Epoch)
		buf = append(buf, epochBuf...)
		buf = append(buf, entry.UpdateID[:]...)
	}

	return buf
}

// DeserializeCPDigest deserializes a CPDigest from bytes
func DeserializeCPDigest(buf []byte) (*CPDigest, error) {
	if len(buf) < 52 {
		return nil, ErrInvalidSUH
	}

	digest := &CPDigest{}
	offset := 0

	// Proto
	digest.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	// MaxEpoch
	digest.MaxEpoch = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// MaxPolicyEpoch
	digest.MaxPolicyEpoch = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	// LatestSUHHash
	copy(digest.LatestSUHHash[:], buf[offset:offset+32])
	offset += 32

	// Frontier count
	frontierCount := binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	// Frontier entries
	digest.Frontier = make([]*FrontierEntry, frontierCount)
	for i := uint32(0); i < frontierCount; i++ {
		if offset+40 > len(buf) {
			return nil, ErrInvalidSUH
		}

		entry := &FrontierEntry{}
		entry.Epoch = binary.BigEndian.Uint64(buf[offset:])
		offset += 8

		copy(entry.UpdateID[:], buf[offset:offset+32])
		offset += 32

		digest.Frontier[i] = entry
	}

	return digest, nil
}

// SerializeCPGetRange serializes a CPGetRange to bytes
func SerializeCPGetRange(req *CPGetRange) []byte {
	buf := make([]byte, 24)
	offset := 0

	binary.BigEndian.PutUint32(buf[offset:], req.Proto)
	offset += 4

	binary.BigEndian.PutUint64(buf[offset:], req.EpochFrom)
	offset += 8

	binary.BigEndian.PutUint64(buf[offset:], req.EpochTo)
	offset += 8

	binary.BigEndian.PutUint32(buf[offset:], req.MaxUpdates)

	return buf
}

// DeserializeCPGetRange deserializes a CPGetRange from bytes
func DeserializeCPGetRange(buf []byte) (*CPGetRange, error) {
	if len(buf) < 24 {
		return nil, ErrInvalidSUH
	}

	req := &CPGetRange{}
	offset := 0

	req.Proto = binary.BigEndian.Uint32(buf[offset:])
	offset += 4

	req.EpochFrom = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	req.EpochTo = binary.BigEndian.Uint64(buf[offset:])
	offset += 8

	req.MaxUpdates = binary.BigEndian.Uint32(buf[offset:])

	return req, nil
}
