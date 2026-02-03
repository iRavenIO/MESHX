package adminstate

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"sync"
	"time"

	admincore "github.com/iRavenIO/MESHX/admin/core"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/internal/adminkey"
)

// AdminState tracks the node-local view of admin-signed network state.
// It maintains:
// - Authorized nodes (from AddNode artifacts)
// - Revoked nodes (from RevokeNode artifacts)
// - Epochs for rollback prevention
// - Bounded history with GC
//
// Thread-safe: all methods use mutex.
type AdminState struct {
	mu sync.RWMutex

	// Admin public key for signature verification (supports Ed25519 and ECDSA-P256)
	adminKey *adminkey.AdminPublicKey

	// Authorized nodes (nodeID => NodeInfo)
	nodes map[gossip.NodeID]*NodeInfo

	// Revocations (nodeID => RevokeInfo)
	revoked map[gossip.NodeID]*RevokeInfo

	// Artifacts by epoch (epoch => []*admincore.Artifact)
	// Used for GC and anti-entropy
	artifactsByEpoch map[uint64][]*admincore.Artifact

	// Max epoch seen (for monotonicity)
	maxEpoch uint64

	// Configuration
	config Config

	// Metrics
	stats Stats
}

// NodeInfo stores information about an authorized node.
type NodeInfo struct {
	NodeID       gossip.NodeID
	PublicKey    ed25519.PublicKey
	Role         admincore.NodeRole
	RegionTag    string
	ASNTag       string
	MaxBandwidth uint64
	Notes        string
	Epoch        uint64    // Epoch when added
	AddedAt      time.Time // When artifact was applied
}

// RevokeInfo stores information about a revoked node.
type RevokeInfo struct {
	NodeID   gossip.NodeID
	Reason   string
	Epoch    uint64    // Epoch when revoked
	RevokedAt time.Time // When artifact was applied
}

// Config defines AdminState configuration.
type Config struct {
	// Strict mode: reject unknown nodes (default true)
	StrictAuthorization bool

	// GC configuration
	MaxEpochs     uint64 // Keep last N epochs (default 10,000)
	MaxAge        time.Duration // Keep artifacts newer than this (default 30 days)
	MaxArtifacts  int    // Hard cap on stored artifacts (default 50,000)
	MaxBytes      int64  // Hard cap on memory usage (default 64MB)

	// GC interval
	GCInterval time.Duration // How often to run GC (default 1 hour)
}

// Stats tracks AdminState metrics.
type Stats struct {
	NodesAuthorized  int       // Count of authorized nodes
	NodesRevoked     int       // Count of revoked nodes
	ArtifactsStored  int       // Total artifacts in memory
	MaxEpochSeen     uint64    // Highest epoch processed
	LastGC           time.Time // Last GC run
	InvalidArtifacts uint64    // Count of rejected artifacts
	SplitViewAlerts  uint64    // Count of epoch conflicts
}

// DefaultConfig returns the recommended default configuration.
func DefaultConfig() Config {
	return Config{
		StrictAuthorization: true,
		MaxEpochs:           10000,
		MaxAge:              30 * 24 * time.Hour, // 30 days
		MaxArtifacts:        50000,
		MaxBytes:            64 * 1024 * 1024, // 64MB
		GCInterval:          1 * time.Hour,
	}
}

// verifyArtifactSignature verifies an artifact's signature using the algorithm-aware admin key.
// This bridges the gap between admin/core.Artifact and internal/adminkey.AdminPublicKey.
func (as *AdminState) verifyArtifactSignature(artifact *admincore.Artifact) error {
	if as.adminKey == nil {
		return errors.New("admin public key is nil")
	}

	if len(artifact.Signature) == 0 {
		return errors.New("artifact is not signed")
	}

	// Get canonical encoding from artifact
	canonical := artifact.CanonicalEncoding()

	// Verify using our algorithm-aware admin key
	if !as.adminKey.Verify(canonical, artifact.Signature) {
		return errors.New("signature verification failed")
	}

	return nil
}

// NewAdminState creates a new AdminState with the given admin public key.
// Accepts algorithm-aware AdminPublicKey supporting Ed25519 or ECDSA-P256.
func NewAdminState(adminKey *adminkey.AdminPublicKey, config Config) *AdminState {
	return &AdminState{
		adminKey:         adminKey,
		nodes:            make(map[gossip.NodeID]*NodeInfo),
		revoked:          make(map[gossip.NodeID]*RevokeInfo),
		artifactsByEpoch: make(map[uint64][]*admincore.Artifact),
		maxEpoch:         0,
		config:           config,
		stats:            Stats{},
	}
}

// ApplyArtifact validates and applies an admin artifact to the local state.
// Returns an error if the artifact is invalid or cannot be applied.
//
// Thread-safe.
func (as *AdminState) ApplyArtifact(artifact *admincore.Artifact) error {
	as.mu.Lock()
	defer as.mu.Unlock()

	// Validate artifact
	if err := artifact.Validate(); err != nil {
		as.stats.InvalidArtifacts++
		return fmt.Errorf("artifact validation failed: %w", err)
	}

	// Verify signature using algorithm-aware admin key
	if err := as.verifyArtifactSignature(artifact); err != nil {
		as.stats.InvalidArtifacts++
		return fmt.Errorf("signature verification failed: %w", err)
	}

	// Check epoch monotonicity (rollback prevention)
	if artifact.Epoch < as.maxEpoch {
		as.stats.InvalidArtifacts++
		return fmt.Errorf("epoch rollback detected: current=%d, received=%d",
			as.maxEpoch, artifact.Epoch)
	}

	// Check for split-view (same epoch, different artifact)
	if existing, exists := as.artifactsByEpoch[artifact.Epoch]; exists {
		for _, existingArtifact := range existing {
			if existingArtifact.ID() == artifact.ID() {
				// Already applied this exact artifact - idempotent no-op
				return nil
			}
			// Different artifact ID at same epoch - split-view
			as.stats.SplitViewAlerts++
			return fmt.Errorf("split-view detected: epoch=%d has conflicting artifacts",
				artifact.Epoch)
		}
	}

	// Apply based on type
	switch artifact.Type {
	case admincore.ArtifactTypeAddNode:
		if err := as.applyAddNode(artifact); err != nil {
			return err
		}

	case admincore.ArtifactTypeRevokeNode:
		if err := as.applyRevokeNode(artifact); err != nil {
			return err
		}

	case admincore.ArtifactTypeUpdatePolicy:
		// TODO: Implement if needed
		return fmt.Errorf("UpdatePolicy not yet implemented")

	case admincore.ArtifactTypeBootstrapBundle:
		// TODO: Implement if needed
		return fmt.Errorf("BootstrapBundle not yet implemented")

	default:
		return fmt.Errorf("unsupported artifact type: %s", artifact.Type)
	}

	// Update max epoch
	if artifact.Epoch > as.maxEpoch {
		as.maxEpoch = artifact.Epoch
		as.stats.MaxEpochSeen = as.maxEpoch
	}

	// Store artifact for anti-entropy
	as.artifactsByEpoch[artifact.Epoch] = append(as.artifactsByEpoch[artifact.Epoch], artifact)
	as.stats.ArtifactsStored = as.countArtifacts()

	return nil
}

// applyAddNode applies an AddNode artifact (must hold lock).
func (as *AdminState) applyAddNode(artifact *admincore.Artifact) error {
	payload, err := admincore.DecodeAddNodePayload(artifact.Payload)
	if err != nil {
		return fmt.Errorf("failed to decode AddNode payload: %w", err)
	}

	// Check if already revoked (revocation takes precedence)
	if _, revoked := as.revoked[payload.NodeID]; revoked {
		return fmt.Errorf("cannot add node %s: already revoked",
			payload.NodeID)
	}

	// Add or update node info
	as.nodes[payload.NodeID] = &NodeInfo{
		NodeID:       payload.NodeID,
		PublicKey:    payload.PublicKey,
		Role:         payload.Role,
		RegionTag:    payload.RegionTag,
		ASNTag:       payload.ASNTag,
		MaxBandwidth: payload.MaxBandwidth,
		Notes:        payload.Notes,
		Epoch:        artifact.Epoch,
		AddedAt:      time.Now().UTC(),
	}

	as.stats.NodesAuthorized = len(as.nodes)
	return nil
}

// applyRevokeNode applies a RevokeNode artifact (must hold lock).
func (as *AdminState) applyRevokeNode(artifact *admincore.Artifact) error {
	payload, err := admincore.DecodeRevokeNodePayload(artifact.Payload)
	if err != nil {
		return fmt.Errorf("failed to decode RevokeNode payload: %w", err)
	}

	// Remove from authorized nodes
	delete(as.nodes, payload.NodeID)

	// Add to revoked set
	as.revoked[payload.NodeID] = &RevokeInfo{
		NodeID:    payload.NodeID,
		Reason:    payload.Reason,
		Epoch:     artifact.Epoch,
		RevokedAt: time.Now().UTC(),
	}

	as.stats.NodesAuthorized = len(as.nodes)
	as.stats.NodesRevoked = len(as.revoked)
	return nil
}

// IsAuthorized checks if a node is authorized to participate in the network.
// Returns false if the node is unknown (in strict mode), revoked, or unauthorized.
//
// Thread-safe.
func (as *AdminState) IsAuthorized(nodeID gossip.NodeID) bool {
	as.mu.RLock()
	defer as.mu.RUnlock()

	// Check if revoked (revocation takes precedence)
	if _, revoked := as.revoked[nodeID]; revoked {
		return false
	}

	// Check if authorized
	_, authorized := as.nodes[nodeID]

	// In strict mode, reject unknown nodes
	if as.config.StrictAuthorization && !authorized {
		return false
	}

	return authorized
}

// IsRevoked checks if a node has been explicitly revoked.
//
// Thread-safe.
func (as *AdminState) IsRevoked(nodeID gossip.NodeID) bool {
	as.mu.RLock()
	defer as.mu.RUnlock()

	_, revoked := as.revoked[nodeID]
	return revoked
}

// RoleOf returns the role of an authorized node.
// Returns (role, true) if authorized, (unknown, false) otherwise.
//
// Thread-safe.
func (as *AdminState) RoleOf(nodeID gossip.NodeID) (admincore.NodeRole, bool) {
	as.mu.RLock()
	defer as.mu.RUnlock()

	info, exists := as.nodes[nodeID]
	if !exists {
		return admincore.NodeRoleUnknown, false
	}

	return info.Role, true
}

// GetNodeInfo returns detailed information about a node.
// Returns (info, true) if authorized, (nil, false) otherwise.
//
// Thread-safe.
func (as *AdminState) GetNodeInfo(nodeID gossip.NodeID) (*NodeInfo, bool) {
	as.mu.RLock()
	defer as.mu.RUnlock()

	info, exists := as.nodes[nodeID]
	if !exists {
		return nil, false
	}

	// Return a copy to prevent external modification
	infoCopy := *info
	return &infoCopy, true
}

// GetRevokeInfo returns information about a revoked node.
// Returns (info, true) if revoked, (nil, false) otherwise.
//
// Thread-safe.
func (as *AdminState) GetRevokeInfo(nodeID gossip.NodeID) (*RevokeInfo, bool) {
	as.mu.RLock()
	defer as.mu.RUnlock()

	info, exists := as.revoked[nodeID]
	if !exists {
		return nil, false
	}

	// Return a copy to prevent external modification
	infoCopy := *info
	return &infoCopy, true
}

// MaxEpoch returns the highest epoch seen.
//
// Thread-safe.
func (as *AdminState) MaxEpoch() uint64 {
	as.mu.RLock()
	defer as.mu.RUnlock()

	return as.maxEpoch
}

// GetStats returns current statistics.
//
// Thread-safe.
func (as *AdminState) GetStats() Stats {
	as.mu.RLock()
	defer as.mu.RUnlock()

	// Return a copy
	return as.stats
}

// countArtifacts counts total artifacts stored (must hold lock).
func (as *AdminState) countArtifacts() int {
	count := 0
	for _, artifacts := range as.artifactsByEpoch {
		count += len(artifacts)
	}
	return count
}

// GC performs garbage collection on old artifacts.
// Retains:
// - Last MaxEpochs epochs
// - All artifacts newer than MaxAge
// - All revocations (always kept)
//
// Thread-safe.
func (as *AdminState) GC() error {
	as.mu.Lock()
	defer as.mu.Unlock()

	now := time.Now().UTC()
	cutoffTime := now.Add(-as.config.MaxAge)
	minEpochToKeep := uint64(0)
	if as.maxEpoch >= as.config.MaxEpochs {
		minEpochToKeep = as.maxEpoch - as.config.MaxEpochs + 1
	}

	// Remove old epochs
	for epoch, artifacts := range as.artifactsByEpoch {
		// Keep if within epoch window
		if epoch >= minEpochToKeep {
			continue
		}

		// Keep if recent
		allOld := true
		for _, artifact := range artifacts {
			if artifact.Timestamp.After(cutoffTime) {
				allOld = false
				break
			}
		}
		if !allOld {
			continue
		}

		// Check if any are revocations (always keep)
		hasRevocation := false
		for _, artifact := range artifacts {
			if artifact.Type == admincore.ArtifactTypeRevokeNode {
				hasRevocation = true
				break
			}
		}
		if hasRevocation {
			continue
		}

		// Remove this epoch
		delete(as.artifactsByEpoch, epoch)
	}

	// Update stats
	as.stats.ArtifactsStored = as.countArtifacts()
	as.stats.LastGC = now

	return nil
}

// GetArtifactsByEpochRange returns artifacts in the given epoch range.
// Used for anti-entropy synchronization.
//
// Thread-safe.
func (as *AdminState) GetArtifactsByEpochRange(fromEpoch, toEpoch uint64) []*admincore.Artifact {
	as.mu.RLock()
	defer as.mu.RUnlock()

	var result []*admincore.Artifact

	for epoch := fromEpoch; epoch <= toEpoch; epoch++ {
		if artifacts, exists := as.artifactsByEpoch[epoch]; exists {
			result = append(result, artifacts...)
		}
	}

	return result
}

// GetAllAuthorizedNodes returns a list of all authorized node IDs.
// Used for diagnostics and monitoring.
//
// Thread-safe.
func (as *AdminState) GetAllAuthorizedNodes() []gossip.NodeID {
	as.mu.RLock()
	defer as.mu.RUnlock()

	nodes := make([]gossip.NodeID, 0, len(as.nodes))
	for nodeID := range as.nodes {
		nodes = append(nodes, nodeID)
	}

	return nodes
}

// GetAllRevokedNodes returns a list of all revoked node IDs.
// Used for diagnostics and monitoring.
//
// Thread-safe.
func (as *AdminState) GetAllRevokedNodes() []gossip.NodeID {
	as.mu.RLock()
	defer as.mu.RUnlock()

	nodes := make([]gossip.NodeID, 0, len(as.revoked))
	for nodeID := range as.revoked {
		nodes = append(nodes, nodeID)
	}

	return nodes
}

// ValidateArtifact checks if an artifact is valid without applying it.
// Used for pre-validation during gossip ingress.
//
// Thread-safe.
func (as *AdminState) ValidateArtifact(artifact *admincore.Artifact) error {
	// Basic validation
	if err := artifact.Validate(); err != nil {
		return fmt.Errorf("artifact validation failed: %w", err)
	}

	// Verify signature using algorithm-aware admin key
	if err := as.verifyArtifactSignature(artifact); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	// Check epoch monotonicity (read-only, don't need full lock)
	as.mu.RLock()
	maxEpoch := as.maxEpoch
	as.mu.RUnlock()

	if artifact.Epoch < maxEpoch {
		return fmt.Errorf("epoch rollback: current=%d, received=%d", maxEpoch, artifact.Epoch)
	}

	return nil
}

var (
	ErrInvalidArtifact  = errors.New("invalid artifact")
	ErrEpochRollback    = errors.New("epoch rollback detected")
	ErrSplitView        = errors.New("split-view conflict")
	ErrNodeRevoked      = errors.New("node is revoked")
	ErrNodeUnauthorized = errors.New("node is not authorized")
)
