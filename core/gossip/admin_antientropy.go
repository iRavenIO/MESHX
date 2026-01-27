package gossip

import (
	"sync"
	"time"
)

// AdminAntiEntropyConfig holds configuration for admin artifact anti-entropy
type AdminAntiEntropyConfig struct {
	// SyncInterval is how often to run anti-entropy with peers (default 60s)
	SyncInterval time.Duration

	// MaxEpochGap is the max epoch gap to sync in one round (default 1000)
	MaxEpochGap uint64

	// Enabled controls whether admin anti-entropy runs
	Enabled bool
}

// DefaultAdminAntiEntropyConfig returns default configuration
func DefaultAdminAntiEntropyConfig() AdminAntiEntropyConfig {
	return AdminAntiEntropyConfig{
		SyncInterval: 60 * time.Second,
		MaxEpochGap:  1000,
		Enabled:      true,
	}
}

// AdminEpochDigest is a compact summary of a peer's admin state
// Used for anti-entropy to detect missing artifacts
type AdminEpochDigest struct {
	PeerID       NodeID    // Peer's node ID
	MaxEpoch     uint64    // Highest epoch peer has seen
	ArtifactCount int       // Total artifacts peer has stored
	Timestamp    time.Time // When digest was generated
}

// AdminEpochSyncRequest requests artifacts in an epoch range
type AdminEpochSyncRequest struct {
	FromEpoch uint64 // Start of epoch range (inclusive)
	ToEpoch   uint64 // End of epoch range (inclusive)
}

// AdminEpochSyncResponse contains artifacts in requested epoch range
type AdminEpochSyncResponse struct {
	Artifacts [][]byte // Serialized artifacts in requested range
	Complete  bool     // True if all artifacts in range are included
}

// AdminAntiEntropyEngine manages epoch-based anti-entropy for admin artifacts
type AdminAntiEntropyEngine struct {
	config AdminAntiEntropyConfig

	// Peer epoch tracking (peerID → maxEpoch last seen)
	peerMaxEpochs map[NodeID]uint64

	// Last sync time per peer
	lastSyncTime map[NodeID]time.Time

	// Stats
	syncRequestsSent  uint64
	syncResponsesSent uint64
	artifactsSynced   uint64

	mu sync.RWMutex
}

// NewAdminAntiEntropyEngine creates a new admin anti-entropy engine
func NewAdminAntiEntropyEngine(config AdminAntiEntropyConfig) *AdminAntiEntropyEngine {
	return &AdminAntiEntropyEngine{
		config:        config,
		peerMaxEpochs: make(map[NodeID]uint64),
		lastSyncTime:  make(map[NodeID]time.Time),
	}
}

// UpdatePeerEpoch records the max epoch we've seen from a peer
// Called when receiving admin artifact messages
func (aae *AdminAntiEntropyEngine) UpdatePeerEpoch(peerID NodeID, epoch uint64) {
	aae.mu.Lock()
	defer aae.mu.Unlock()

	if currentMax, exists := aae.peerMaxEpochs[peerID]; !exists || epoch > currentMax {
		aae.peerMaxEpochs[peerID] = epoch
	}
}

// ComputeLocalDigest computes the local admin state digest
func (aae *AdminAntiEntropyEngine) ComputeLocalDigest(myMaxEpoch uint64, artifactCount int) *AdminEpochDigest {
	return &AdminEpochDigest{
		MaxEpoch:      myMaxEpoch,
		ArtifactCount: artifactCount,
		Timestamp:     time.Now(),
	}
}

// ShouldSyncWithPeer checks if we should run anti-entropy with a peer
func (aae *AdminAntiEntropyEngine) ShouldSyncWithPeer(peerID NodeID) bool {
	aae.mu.RLock()
	defer aae.mu.RUnlock()

	if !aae.config.Enabled {
		return false
	}

	lastSync, exists := aae.lastSyncTime[peerID]
	if !exists {
		// Never synced with this peer
		return true
	}

	// Check if enough time has elapsed since last sync
	return time.Since(lastSync) >= aae.config.SyncInterval
}

// ComputeSyncRequest computes the epoch range to request from a peer
// Returns nil if no sync needed
func (aae *AdminAntiEntropyEngine) ComputeSyncRequest(peerDigest *AdminEpochDigest, myMaxEpoch uint64) *AdminEpochSyncRequest {
	aae.mu.Lock()
	defer aae.mu.Unlock()

	// If peer has higher epoch, we need to sync
	if peerDigest.MaxEpoch <= myMaxEpoch {
		return nil
	}

	// Request epochs from (myMaxEpoch + 1) to min(peerMaxEpoch, myMaxEpoch + MaxEpochGap)
	fromEpoch := myMaxEpoch + 1
	toEpoch := peerDigest.MaxEpoch

	// Cap the gap to avoid overwhelming sync
	if toEpoch-fromEpoch > aae.config.MaxEpochGap {
		toEpoch = fromEpoch + aae.config.MaxEpochGap - 1
	}

	return &AdminEpochSyncRequest{
		FromEpoch: fromEpoch,
		ToEpoch:   toEpoch,
	}
}

// RecordSyncRequest records that we sent a sync request to a peer
func (aae *AdminAntiEntropyEngine) RecordSyncRequest(peerID NodeID) {
	aae.mu.Lock()
	defer aae.mu.Unlock()

	aae.lastSyncTime[peerID] = time.Now()
	aae.syncRequestsSent++
}

// RecordSyncResponse records that we sent a sync response
func (aae *AdminAntiEntropyEngine) RecordSyncResponse(artifactCount int) {
	aae.mu.Lock()
	defer aae.mu.Unlock()

	aae.syncResponsesSent++
	aae.artifactsSynced += uint64(artifactCount)
}

// GetStats returns anti-entropy statistics
func (aae *AdminAntiEntropyEngine) GetStats() AdminAntiEntropyStats {
	aae.mu.RLock()
	defer aae.mu.RUnlock()

	return AdminAntiEntropyStats{
		SyncRequestsSent:  aae.syncRequestsSent,
		SyncResponsesSent: aae.syncResponsesSent,
		ArtifactsSynced:   aae.artifactsSynced,
		TrackedPeers:      len(aae.peerMaxEpochs),
	}
}

// AdminAntiEntropyStats holds statistics for admin anti-entropy
type AdminAntiEntropyStats struct {
	SyncRequestsSent  uint64
	SyncResponsesSent uint64
	ArtifactsSynced   uint64
	TrackedPeers      int
}

// Reset clears all anti-entropy state (for testing)
func (aae *AdminAntiEntropyEngine) Reset() {
	aae.mu.Lock()
	defer aae.mu.Unlock()

	aae.peerMaxEpochs = make(map[NodeID]uint64)
	aae.lastSyncTime = make(map[NodeID]time.Time)
	aae.syncRequestsSent = 0
	aae.syncResponsesSent = 0
	aae.artifactsSynced = 0
}
