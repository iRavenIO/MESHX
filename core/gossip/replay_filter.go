package gossip

import (
	"fmt"
	"sync"
	"time"
)

// ReplayFilter provides per-sender replay protection for gossip messages
// Unlike ReplayProtection which tracks nonces globally, ReplayFilter tracks
// nonces per sender to prevent cross-sender replay attacks
type ReplayFilter struct {
	// Per-sender seen nonces: senderID → (nonce → timestamp)
	senderNonces map[NodeID]map[uint64]time.Time

	// Configuration
	maxEntriesPerSender int
	windowSize          time.Duration

	mu sync.RWMutex
}

// NewReplayFilter creates a new per-sender replay filter
func NewReplayFilter(maxEntriesPerSender int, windowSize time.Duration) *ReplayFilter {
	return &ReplayFilter{
		senderNonces:        make(map[NodeID]map[uint64]time.Time),
		maxEntriesPerSender: maxEntriesPerSender,
		windowSize:          windowSize,
	}
}

// CheckAndRecord checks if a message is a replay and records it if not
// Returns true if message is valid (not a replay), false if replay detected
func (rf *ReplayFilter) CheckAndRecord(senderID NodeID, nonce uint64, timestamp uint64) bool {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	msgTime := time.UnixMilli(int64(timestamp))

	// Check if message is too old
	if time.Since(msgTime) > rf.windowSize {
		return false // Too old, treat as replay
	}

	// Check if message is from the future (allow 10s clock skew)
	if msgTime.After(time.Now().Add(10 * time.Second)) {
		return false // From future, reject
	}

	// Get or create nonce map for this sender
	nonces, exists := rf.senderNonces[senderID]
	if !exists {
		nonces = make(map[uint64]time.Time)
		rf.senderNonces[senderID] = nonces
	}

	// Check if nonce already seen from this sender
	if _, seen := nonces[nonce]; seen {
		return false // Replay detected
	}

	// Check capacity for this sender
	if len(nonces) >= rf.maxEntriesPerSender {
		// Evict oldest 10% of entries
		rf.evictOldestForSender(senderID, rf.maxEntriesPerSender/10)
	}

	// Record nonce
	nonces[nonce] = msgTime

	return true
}

// evictOldestForSender evicts the oldest n nonces for a given sender
// Must be called with lock held
func (rf *ReplayFilter) evictOldestForSender(senderID NodeID, n int) {
	nonces, exists := rf.senderNonces[senderID]
	if !exists || len(nonces) == 0 {
		return
	}

	type entry struct {
		nonce uint64
		time  time.Time
	}

	entries := make([]entry, 0, len(nonces))
	for nonce, t := range nonces {
		entries = append(entries, entry{nonce, t})
	}

	// Sort by time (oldest first)
	for i := 0; i < len(entries)-1; i++ {
		for j := i + 1; j < len(entries); j++ {
			if entries[i].time.After(entries[j].time) {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
	}

	// Evict oldest n
	evictCount := n
	if evictCount > len(entries) {
		evictCount = len(entries)
	}

	for i := 0; i < evictCount; i++ {
		delete(nonces, entries[i].nonce)
	}
}

// CleanupExpired removes expired nonces across all senders
func (rf *ReplayFilter) CleanupExpired() int {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	removed := 0
	cutoff := time.Now().Add(-rf.windowSize)

	for senderID, nonces := range rf.senderNonces {
		for nonce, timestamp := range nonces {
			if timestamp.Before(cutoff) {
				delete(nonces, nonce)
				removed++
			}
		}

		// Remove sender entry if no nonces left
		if len(nonces) == 0 {
			delete(rf.senderNonces, senderID)
		}
	}

	return removed
}

// GetStats returns replay filter statistics
func (rf *ReplayFilter) GetStats() ReplayFilterStats {
	rf.mu.RLock()
	defer rf.mu.RUnlock()

	totalNonces := 0
	for _, nonces := range rf.senderNonces {
		totalNonces += len(nonces)
	}

	return ReplayFilterStats{
		SenderCount:         len(rf.senderNonces),
		TotalNonces:         totalNonces,
		MaxEntriesPerSender: rf.maxEntriesPerSender,
		WindowSize:          rf.windowSize,
	}
}

// ReplayFilterStats holds replay filter statistics
type ReplayFilterStats struct {
	SenderCount         int
	TotalNonces         int
	MaxEntriesPerSender int
	WindowSize          time.Duration
}

// String returns human-readable representation
func (s ReplayFilterStats) String() string {
	return fmt.Sprintf("ReplayFilterStats{Senders: %d, Nonces: %d, MaxPerSender: %d}",
		s.SenderCount, s.TotalNonces, s.MaxEntriesPerSender)
}
