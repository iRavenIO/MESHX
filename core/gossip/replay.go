package gossip

import (
	"fmt"
	"sync"
	"time"
)

// ReplayProtection provides replay protection for gossip messages using a time-window approach
type ReplayProtection struct {
	// Seen messages (nonce → timestamp)
	seen map[uint64]time.Time

	// Configuration
	windowSize    time.Duration // Time window for replay detection (default 5 minutes)
	maxEntries    int           // Max entries to prevent unbounded growth
	cleanupPeriod time.Duration // How often to cleanup expired entries

	mu sync.RWMutex
}

// NewReplayProtection creates a new replay protection instance
func NewReplayProtection(windowSize time.Duration, maxEntries int) *ReplayProtection {
	rp := &ReplayProtection{
		seen:          make(map[uint64]time.Time),
		windowSize:    windowSize,
		maxEntries:    maxEntries,
		cleanupPeriod: windowSize / 2, // Cleanup twice per window
	}

	// Start background cleanup
	go rp.cleanupLoop()

	return rp
}

// Check checks if a message nonce has been seen before
// Returns true if the nonce is new (should be accepted)
// Returns false if the nonce is a replay (should be rejected)
func (rp *ReplayProtection) Check(nonce uint64, timestamp time.Time) bool {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	// Check if nonce exists
	if seenTime, exists := rp.seen[nonce]; exists {
		// Nonce already seen - replay attack
		_ = seenTime // Could log the time difference for forensics
		return false
	}

	// Check if we're at capacity
	if len(rp.seen) >= rp.maxEntries {
		// Evict oldest entries (simple approach: clear 10%)
		rp.evictOldestLocked(rp.maxEntries / 10)
	}

	// Mark nonce as seen
	rp.seen[nonce] = timestamp

	return true
}

// CheckAndMark is an atomic operation that checks and marks a nonce
func (rp *ReplayProtection) CheckAndMark(msg *MessageEnvelope) error {
	msgTime := time.UnixMilli(int64(msg.Timestamp))

	// Check if message is too old
	if time.Since(msgTime) > rp.windowSize {
		return fmt.Errorf("message too old: timestamp %v", msgTime)
	}

	// Check if message is from the future (allow small clock skew)
	if msgTime.After(time.Now().Add(5 * time.Second)) {
		return fmt.Errorf("message from future: timestamp %v", msgTime)
	}

	// Check replay
	if !rp.Check(msg.Nonce, msgTime) {
		return fmt.Errorf("replay detected: nonce %d", msg.Nonce)
	}

	return nil
}

// evictOldestLocked evicts the oldest n entries
// Must be called with mu held
func (rp *ReplayProtection) evictOldestLocked(n int) {
	if n <= 0 || len(rp.seen) == 0 {
		return
	}

	// Find oldest entries
	type entry struct {
		nonce uint64
		time  time.Time
	}

	entries := make([]entry, 0, len(rp.seen))
	for nonce, t := range rp.seen {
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
		delete(rp.seen, entries[i].nonce)
	}
}

// cleanupLoop periodically removes expired entries
func (rp *ReplayProtection) cleanupLoop() {
	ticker := time.NewTicker(rp.cleanupPeriod)
	defer ticker.Stop()

	for range ticker.C {
		rp.cleanup()
	}
}

// cleanup removes expired entries from the replay window
func (rp *ReplayProtection) cleanup() {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rp.windowSize)

	for nonce, timestamp := range rp.seen {
		if timestamp.Before(cutoff) {
			delete(rp.seen, nonce)
		}
	}
}

// GetStats returns replay protection statistics
func (rp *ReplayProtection) GetStats() ReplayStats {
	rp.mu.RLock()
	defer rp.mu.RUnlock()

	return ReplayStats{
		SeenCount:  len(rp.seen),
		MaxEntries: rp.maxEntries,
		WindowSize: rp.windowSize,
	}
}

// ReplayStats holds replay protection statistics
type ReplayStats struct {
	SeenCount  int
	MaxEntries int
	WindowSize time.Duration
}

// Reset clears all replay protection state (for testing)
func (rp *ReplayProtection) Reset() {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	rp.seen = make(map[uint64]time.Time)
}
