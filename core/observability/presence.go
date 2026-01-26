package observability

import (
	"sync"
	"time"
)

// NodeID is a 32-byte unique node identifier
type NodeID [32]byte

// NodeRole represents the role of a node in the network
type NodeRole uint8

const (
	RoleUnknown NodeRole = 0
	RoleClient  NodeRole = 1
	RoleRelay   NodeRole = 2
	RoleExit    NodeRole = 3
)

// PresenceEntry tracks a single node's presence within the sliding window
type PresenceEntry struct {
	NodeID        NodeID
	Role          NodeRole
	FirstSeen     time.Time
	LastSeen      time.Time
	RegionOrASN   string  // Coarse location (region tag like "us-west" or ASN like "AS13335")
	SRTTMsBucket  uint32  // SRTT rounded to bucket: 0, 10, 25, 50, 100, 250, 500+
	LossBucket    uint8   // 0=unknown, 1=0-1%, 2=1-5%, 3=>5%
}

// PresenceStoreConfig configures the presence store
type PresenceStoreConfig struct {
	WindowDuration  time.Duration // Sliding window (default 10 minutes)
	MaxNodes        int           // Max nodes to track (default 5000)
	EvictionBatch   int           // How many to evict at once when full (default 100)
	CleanupInterval time.Duration // How often to run cleanup (default 1 minute)
}

// DefaultPresenceStoreConfig returns the default configuration
func DefaultPresenceStoreConfig() PresenceStoreConfig {
	return PresenceStoreConfig{
		WindowDuration:  10 * time.Minute,
		MaxNodes:        5000,
		EvictionBatch:   100,
		CleanupInterval: 1 * time.Minute,
	}
}

// PresenceStore tracks node presence in a sliding window (Exit-side)
type PresenceStore struct {
	cfg     PresenceStoreConfig
	entries map[NodeID]*PresenceEntry

	stopCleanup chan struct{}
	wg          sync.WaitGroup

	mu sync.RWMutex
}

// NewPresenceStore creates a new presence store with periodic cleanup
func NewPresenceStore(cfg PresenceStoreConfig) *PresenceStore {
	ps := &PresenceStore{
		cfg:         cfg,
		entries:     make(map[NodeID]*PresenceEntry, cfg.MaxNodes),
		stopCleanup: make(chan struct{}),
	}

	// Start periodic cleanup goroutine
	ps.wg.Add(1)
	go ps.cleanupLoop()

	return ps
}

// RecordPresence records or updates a node's presence
// Called when:
// - Session established
// - Session activity (periodic heartbeat)
// - Session closed (optional, can update LastSeen)
func (ps *PresenceStore) RecordPresence(nodeID NodeID, role NodeRole, regionOrASN string, srttMs uint32, lossPercent float64) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	now := time.Now()

	// Check if we need to evict old entries before adding
	if len(ps.entries) >= ps.cfg.MaxNodes {
		ps.evictOldestUnlocked(ps.cfg.EvictionBatch)
	}

	// Update or create entry
	if entry, exists := ps.entries[nodeID]; exists {
		// Update existing
		entry.LastSeen = now
		entry.RegionOrASN = regionOrASN
		entry.SRTTMsBucket = bucketSRTT(srttMs)
		entry.LossBucket = bucketLoss(lossPercent)
	} else {
		// Create new
		ps.entries[nodeID] = &PresenceEntry{
			NodeID:       nodeID,
			Role:         role,
			FirstSeen:    now,
			LastSeen:     now,
			RegionOrASN:  regionOrASN,
			SRTTMsBucket: bucketSRTT(srttMs),
			LossBucket:   bucketLoss(lossPercent),
		}
	}
}

// GetSnapshot returns a snapshot of all entries within the window
// This is called when generating a presence report
func (ps *PresenceStore) GetSnapshot() []*PresenceEntry {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	now := time.Now()
	cutoff := now.Add(-ps.cfg.WindowDuration)

	snapshot := make([]*PresenceEntry, 0, len(ps.entries))
	for _, entry := range ps.entries {
		// Only include entries within the window
		if entry.LastSeen.After(cutoff) {
			// Create a copy to avoid external modification
			entryCopy := *entry
			snapshot = append(snapshot, &entryCopy)
		}
	}

	return snapshot
}

// GetWindowBounds returns the current window's start and end times
func (ps *PresenceStore) GetWindowBounds() (start, end time.Time) {
	now := time.Now()
	return now.Add(-ps.cfg.WindowDuration), now
}

// GetStats returns statistics about the presence store
type PresenceStats struct {
	TotalEntries   int
	WithinWindow   int
	OldestEntry    time.Time
	NewestEntry    time.Time
	MemoryEstimate int64 // Rough estimate in bytes
}

func (ps *PresenceStore) GetStats() PresenceStats {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	now := time.Now()
	cutoff := now.Add(-ps.cfg.WindowDuration)

	stats := PresenceStats{
		TotalEntries: len(ps.entries),
	}

	var oldest, newest time.Time
	for _, entry := range ps.entries {
		if entry.LastSeen.After(cutoff) {
			stats.WithinWindow++
		}

		if oldest.IsZero() || entry.FirstSeen.Before(oldest) {
			oldest = entry.FirstSeen
		}
		if newest.IsZero() || entry.LastSeen.After(newest) {
			newest = entry.LastSeen
		}
	}

	stats.OldestEntry = oldest
	stats.NewestEntry = newest

	// Rough memory estimate: ~150 bytes per entry
	stats.MemoryEstimate = int64(len(ps.entries)) * 150

	return stats
}

// Close stops the cleanup goroutine and releases resources
func (ps *PresenceStore) Close() {
	close(ps.stopCleanup)
	ps.wg.Wait()
}

// cleanupLoop runs periodic cleanup of old entries
func (ps *PresenceStore) cleanupLoop() {
	defer ps.wg.Done()

	ticker := time.NewTicker(ps.cfg.CleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			ps.cleanup()
		case <-ps.stopCleanup:
			return
		}
	}
}

// cleanup removes entries outside the sliding window
func (ps *PresenceStore) cleanup() {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-ps.cfg.WindowDuration)

	// Find entries to remove
	toRemove := make([]NodeID, 0, len(ps.entries)/10)
	for nodeID, entry := range ps.entries {
		if entry.LastSeen.Before(cutoff) {
			toRemove = append(toRemove, nodeID)
		}
	}

	// Remove them
	for _, nodeID := range toRemove {
		delete(ps.entries, nodeID)
	}
}

// evictOldestUnlocked evicts the oldest N entries
// Must be called with lock held
func (ps *PresenceStore) evictOldestUnlocked(count int) {
	if len(ps.entries) == 0 {
		return
	}

	// Find oldest entries by LastSeen
	type entryWithTime struct {
		nodeID   NodeID
		lastSeen time.Time
	}

	entries := make([]entryWithTime, 0, len(ps.entries))
	for nodeID, entry := range ps.entries {
		entries = append(entries, entryWithTime{nodeID: nodeID, lastSeen: entry.LastSeen})
	}

	// Sort by LastSeen (oldest first)
	for i := 0; i < len(entries)-1; i++ {
		for j := i + 1; j < len(entries); j++ {
			if entries[i].lastSeen.After(entries[j].lastSeen) {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
	}

	// Evict oldest N
	toEvict := count
	if toEvict > len(entries) {
		toEvict = len(entries)
	}

	for i := 0; i < toEvict; i++ {
		delete(ps.entries, entries[i].nodeID)
	}
}

// bucketSRTT converts raw SRTT ms into a bucket
// Buckets: 0, 10, 25, 50, 100, 250, 500+
func bucketSRTT(srttMs uint32) uint32 {
	switch {
	case srttMs == 0:
		return 0
	case srttMs <= 10:
		return 10
	case srttMs <= 25:
		return 25
	case srttMs <= 50:
		return 50
	case srttMs <= 100:
		return 100
	case srttMs <= 250:
		return 250
	default:
		return 500
	}
}

// bucketLoss converts loss percentage into a bucket
// Buckets: 0=unknown, 1=0-1%, 2=1-5%, 3=>5%
func bucketLoss(lossPercent float64) uint8 {
	if lossPercent < 0 {
		return 0 // unknown
	}
	if lossPercent <= 1.0 {
		return 1 // 0-1%
	}
	if lossPercent <= 5.0 {
		return 2 // 1-5%
	}
	return 3 // >5%
}
