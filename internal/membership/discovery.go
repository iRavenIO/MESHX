package membership

import (
	"context"
	"errors"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

const (
	// Discovery parameters
	DiscoveryRefreshInterval = 60 * time.Second
	MaxCandidatesPerRound    = 10
)

var (
	ErrNoValidCandidates = errors.New("no valid candidates")
)

// DiscoveryManager manages neighbor discovery
type DiscoveryManager struct {
	neighborMgr *NeighborManager
	hintCache   *ContactHintCache
	adminState  *controlplane.AdminState
	selfNodeID  crypto.NodeID
	logger      *zap.Logger

	ctx    context.Context
	cancel context.CancelFunc
}

// NewDiscoveryManager creates a new discovery manager
func NewDiscoveryManager(
	neighborMgr *NeighborManager,
	hintCache   *ContactHintCache,
	adminState  *controlplane.AdminState,
	selfNodeID  crypto.NodeID,
	logger      *zap.Logger,
) *DiscoveryManager {
	ctx, cancel := context.WithCancel(context.Background())

	return &DiscoveryManager{
		neighborMgr: neighborMgr,
		hintCache:   hintCache,
		adminState:  adminState,
		selfNodeID:  selfNodeID,
		logger:      logger,
		ctx:         ctx,
		cancel:      cancel,
	}
}

// Start begins periodic discovery
func (dm *DiscoveryManager) Start() {
	go dm.discoveryLoop()
}

// Stop stops the discovery manager
func (dm *DiscoveryManager) Stop() {
	dm.cancel()
}

// discoveryLoop runs periodic neighbor discovery
func (dm *DiscoveryManager) discoveryLoop() {
	ticker := time.NewTicker(DiscoveryRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-dm.ctx.Done():
			return
		case <-ticker.C:
			dm.performDiscovery()
		}
	}
}

// performDiscovery attempts to discover new neighbors
func (dm *DiscoveryManager) performDiscovery() {
	// Check if we need more neighbors
	if !dm.neighborMgr.NeedMoreNeighbors() {
		return
	}

	dm.logger.Debug("performing neighbor discovery")

	// Get all contact hints
	allHints := dm.hintCache.GetAllHints()
	if len(allHints) == 0 {
		dm.logger.Debug("no contact hints available for discovery")
		return
	}

	// Filter out self and existing neighbors
	candidateHints := dm.filterCandidates(allHints)
	if len(candidateHints) == 0 {
		dm.logger.Debug("no new candidates after filtering")
		return
	}

	// Select diverse candidates
	existingNeighbors := dm.neighborMgr.GetAllNeighbors()
	diverseCandidates := SelectDiverseCandidates(
		candidateHints,
		existingNeighbors,
		MaxCandidatesPerRound,
	)

	dm.logger.Debug("selected diverse candidates",
		zap.Int("count", len(diverseCandidates)),
	)

	// Note: Actual connection logic would be implemented by a higher-level
	// component that has access to transport/handshake capabilities
}

// filterCandidates filters out self and existing neighbors
func (dm *DiscoveryManager) filterCandidates(hints []*controlplane.ContactHint) []*controlplane.ContactHint {
	filtered := make([]*controlplane.ContactHint, 0)

	existingNeighbors := dm.neighborMgr.GetAllNeighbors()
	existingMap := make(map[crypto.NodeID]bool)
	for _, neighbor := range existingNeighbors {
		existingMap[neighbor.NodeID] = true
	}

	for _, hint := range hints {
		nodeID := crypto.NodeID(hint.NodeID)

		// Skip self
		if nodeID == dm.selfNodeID {
			continue
		}

		// Skip existing neighbors
		if existingMap[nodeID] {
			continue
		}

		// Validate hint
		if !ValidateContactHint(hint) {
			continue
		}

		filtered = append(filtered, hint)
	}

	return filtered
}

// OnContactHintsReceived handles received contact hints from a neighbor
func (dm *DiscoveryManager) OnContactHintsReceived(
	source crypto.NodeID,
	hints []*controlplane.ContactHint,
) {
	dm.logger.Debug("received contact hints",
		zap.String("source", source.String()),
		zap.Int("count", len(hints)),
	)

	for _, hint := range hints {
		if ValidateContactHint(hint) {
			dm.hintCache.AddHint(hint, source)
		}
	}
}

// AdvertiseContactHint advertises our own contact hint to neighbors
func (dm *DiscoveryManager) AdvertiseContactHint(
	endpoint string,
	role controlplane.NodeRole,
	tags []string,
) {
	hint := &controlplane.ContactHint{
		NodeID:   [32]byte(dm.selfNodeID),
		Endpoint: endpoint,
		Role:     role,
		Tags:     tags,
	}

	// Add to our own cache
	dm.hintCache.AddHint(hint, dm.selfNodeID)

	// TODO: Gossip this hint to neighbors via P1 queue
	dm.logger.Debug("advertising contact hint",
		zap.String("endpoint", endpoint),
		zap.String("role", string(role)),
	)
}

// GetCandidatesForConnecting returns candidate hints for connection attempts
func (dm *DiscoveryManager) GetCandidatesForConnecting(maxCount int) []*controlplane.ContactHint {
	allHints := dm.hintCache.GetAllHints()
	candidateHints := dm.filterCandidates(allHints)

	existingNeighbors := dm.neighborMgr.GetAllNeighbors()
	return SelectDiverseCandidates(candidateHints, existingNeighbors, maxCount)
}
