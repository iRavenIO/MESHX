package gossip

import (
	"encoding/binary"
	"fmt"
	"sync"
	"time"
)

// Path hint constants
const (
	// Maximum age before hint is considered stale
	DefaultHintMaxAge = 5 * time.Minute

	// How often to gossip path hints
	DefaultHintGossipInterval = 30 * time.Second

	// Maximum hints to store per node
	MaxHintsPerNode = 100
)

// PathMetric represents measured path quality
type PathMetric struct {
	// RTT measurement
	RTT time.Duration

	// Loss rate (0.0 to 1.0)
	LossRate float32

	// Bandwidth estimate (bytes/sec)
	Bandwidth uint64

	// Jitter (variance in RTT)
	Jitter time.Duration

	// Timestamp when measured
	Timestamp time.Time
}

// PathHint represents a path quality hint between two nodes
type PathHint struct {
	// Path endpoints
	SourceID NodeID
	TargetID NodeID

	// Measured metrics
	Metric PathMetric

	// How many hops this hint has traveled
	HopCount uint8

	// Witness who reported this hint (may differ from source)
	WitnessID NodeID
}

// Encode serializes PathHint to bytes
func (ph *PathHint) Encode() []byte {
	buf := make([]byte, 32+32+8+4+8+8+8+1+32)
	offset := 0

	// SourceID (32 bytes)
	copy(buf[offset:], ph.SourceID[:])
	offset += 32

	// TargetID (32 bytes)
	copy(buf[offset:], ph.TargetID[:])
	offset += 32

	// RTT (8 bytes)
	binary.BigEndian.PutUint64(buf[offset:], uint64(ph.Metric.RTT.Nanoseconds()))
	offset += 8

	// LossRate (4 bytes)
	binary.BigEndian.PutUint32(buf[offset:], uint32(ph.Metric.LossRate*1000000))
	offset += 4

	// Bandwidth (8 bytes)
	binary.BigEndian.PutUint64(buf[offset:], ph.Metric.Bandwidth)
	offset += 8

	// Jitter (8 bytes)
	binary.BigEndian.PutUint64(buf[offset:], uint64(ph.Metric.Jitter.Nanoseconds()))
	offset += 8

	// Timestamp (8 bytes)
	binary.BigEndian.PutUint64(buf[offset:], uint64(ph.Metric.Timestamp.UnixMilli()))
	offset += 8

	// HopCount (1 byte)
	buf[offset] = ph.HopCount
	offset++

	// WitnessID (32 bytes)
	copy(buf[offset:], ph.WitnessID[:])

	return buf
}

// DecodePathHint deserializes PathHint from bytes
func DecodePathHint(data []byte) (*PathHint, error) {
	if len(data) < 133 {
		return nil, fmt.Errorf("path hint data too short: %d bytes", len(data))
	}

	ph := &PathHint{}
	offset := 0

	// SourceID
	copy(ph.SourceID[:], data[offset:offset+32])
	offset += 32

	// TargetID
	copy(ph.TargetID[:], data[offset:offset+32])
	offset += 32

	// RTT
	rttNs := binary.BigEndian.Uint64(data[offset : offset+8])
	ph.Metric.RTT = time.Duration(rttNs)
	offset += 8

	// LossRate
	lossRateRaw := binary.BigEndian.Uint32(data[offset : offset+4])
	ph.Metric.LossRate = float32(lossRateRaw) / 1000000.0
	offset += 4

	// Bandwidth
	ph.Metric.Bandwidth = binary.BigEndian.Uint64(data[offset : offset+8])
	offset += 8

	// Jitter
	jitterNs := binary.BigEndian.Uint64(data[offset : offset+8])
	ph.Metric.Jitter = time.Duration(jitterNs)
	offset += 8

	// Timestamp
	tsMs := binary.BigEndian.Uint64(data[offset : offset+8])
	ph.Metric.Timestamp = time.UnixMilli(int64(tsMs))
	offset += 8

	// HopCount
	ph.HopCount = data[offset]
	offset++

	// WitnessID
	copy(ph.WitnessID[:], data[offset:offset+32])

	return ph, nil
}

// IsStale checks if hint is too old
func (ph *PathHint) IsStale(maxAge time.Duration) bool {
	return time.Since(ph.Metric.Timestamp) > maxAge
}

// PathHintStore manages path hints for the local node
type PathHintStore struct {
	// Local node ID
	localNodeID NodeID

	// Hints: (sourceID, targetID) -> hint
	hints map[pathKey]*PathHint

	// Configuration
	maxAge time.Duration

	mu sync.RWMutex
}

// pathKey is a composite key for source+target
type pathKey struct {
	Source NodeID
	Target NodeID
}

// NewPathHintStore creates a new path hint store
func NewPathHintStore(localNodeID NodeID) *PathHintStore {
	return &PathHintStore{
		localNodeID: localNodeID,
		hints:       make(map[pathKey]*PathHint),
		maxAge:      DefaultHintMaxAge,
	}
}

// RecordHint adds or updates a path hint
func (phs *PathHintStore) RecordHint(hint *PathHint) error {
	phs.mu.Lock()
	defer phs.mu.Unlock()

	// Validate hint
	if hint.IsStale(phs.maxAge) {
		return fmt.Errorf("hint is stale (age: %s)", time.Since(hint.Metric.Timestamp))
	}

	// Check hop count (prevent infinite propagation)
	if hint.HopCount > 10 {
		return fmt.Errorf("hint hop count too high: %d", hint.HopCount)
	}

	key := pathKey{Source: hint.SourceID, Target: hint.TargetID}

	// Check if we already have a newer hint for this path
	if existing, exists := phs.hints[key]; exists {
		if existing.Metric.Timestamp.After(hint.Metric.Timestamp) {
			return nil // Existing hint is newer, ignore
		}
	}

	// Bound hints per path
	if len(phs.hints) >= MaxHintsPerNode {
		// Evict oldest hint
		phs.evictOldest()
	}

	phs.hints[key] = hint
	return nil
}

// GetHint retrieves a hint for a specific path
func (phs *PathHintStore) GetHint(sourceID, targetID NodeID) (*PathHint, error) {
	phs.mu.RLock()
	defer phs.mu.RUnlock()

	key := pathKey{Source: sourceID, Target: targetID}
	hint, exists := phs.hints[key]
	if !exists {
		return nil, fmt.Errorf("no hint for path %x -> %x", sourceID[:8], targetID[:8])
	}

	// Check if stale
	if hint.IsStale(phs.maxAge) {
		return nil, fmt.Errorf("hint is stale")
	}

	return hint, nil
}

// GetAllHints returns all non-stale hints
func (phs *PathHintStore) GetAllHints() []*PathHint {
	phs.mu.RLock()
	defer phs.mu.RUnlock()

	hints := make([]*PathHint, 0, len(phs.hints))
	for _, hint := range phs.hints {
		if !hint.IsStale(phs.maxAge) {
			hints = append(hints, hint)
		}
	}

	return hints
}

// CleanupStale removes stale hints
func (phs *PathHintStore) CleanupStale() int {
	phs.mu.Lock()
	defer phs.mu.Unlock()

	removed := 0
	for key, hint := range phs.hints {
		if hint.IsStale(phs.maxAge) {
			delete(phs.hints, key)
			removed++
		}
	}

	return removed
}

// evictOldest removes the oldest hint (must be called with lock held)
func (phs *PathHintStore) evictOldest() {
	var oldestKey pathKey
	var oldestTime time.Time

	first := true
	for key, hint := range phs.hints {
		if first || hint.Metric.Timestamp.Before(oldestTime) {
			oldestKey = key
			oldestTime = hint.Metric.Timestamp
			first = false
		}
	}

	if !first {
		delete(phs.hints, oldestKey)
	}
}

// GetStats returns hint store statistics
func (phs *PathHintStore) GetStats() PathHintStats {
	phs.mu.RLock()
	defer phs.mu.RUnlock()

	stale := 0
	for _, hint := range phs.hints {
		if hint.IsStale(phs.maxAge) {
			stale++
		}
	}

	return PathHintStats{
		TotalHints: len(phs.hints),
		StaleHints: stale,
		MaxAge:     phs.maxAge,
	}
}

// PathHintStats holds hint store statistics
type PathHintStats struct {
	TotalHints int
	StaleHints int
	MaxAge     time.Duration
}

// String returns human-readable representation
func (s PathHintStats) String() string {
	return fmt.Sprintf("PathHintStats{Total: %d, Stale: %d, MaxAge: %s}",
		s.TotalHints, s.StaleHints, s.MaxAge)
}
