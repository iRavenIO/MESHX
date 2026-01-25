package gossip

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/controlplane"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/membership"
	"go.uber.org/zap"
)

// AntiEntropyEngine handles control plane synchronization
type AntiEntropyEngine struct {
	mu sync.Mutex

	adminState      *controlplane.AdminState
	updateStore     *controlplane.UpdateStore
	neighborManager *membership.NeighborManager
	localNodeID     crypto.NodeID
	interval        time.Duration
	logger          *zap.Logger

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewAntiEntropyEngine creates a new anti-entropy engine
func NewAntiEntropyEngine(
	adminState *controlplane.AdminState,
	updateStore *controlplane.UpdateStore,
	neighborManager *membership.NeighborManager,
	localNodeID crypto.NodeID,
	interval time.Duration,
	logger *zap.Logger,
) *AntiEntropyEngine {
	ctx, cancel := context.WithCancel(context.Background())

	return &AntiEntropyEngine{
		adminState:      adminState,
		updateStore:     updateStore,
		neighborManager: neighborManager,
		localNodeID:     localNodeID,
		interval:        interval,
		logger:          logger,
		ctx:             ctx,
		cancel:          cancel,
	}
}

// Start starts the anti-entropy engine
func (aee *AntiEntropyEngine) Start() {
	aee.wg.Add(1)
	go aee.run()
}

// Stop stops the anti-entropy engine
func (aee *AntiEntropyEngine) Stop() {
	aee.cancel()
	aee.wg.Wait()
}

// run is the main anti-entropy loop
func (aee *AntiEntropyEngine) run() {
	defer aee.wg.Done()

	ticker := time.NewTicker(aee.interval)
	defer ticker.Stop()

	for {
		select {
		case <-aee.ctx.Done():
			return
		case <-ticker.C:
			aee.reconcileWithNeighbors()
		}
	}
}

// reconcileWithNeighbors performs anti-entropy with random neighbors
func (aee *AntiEntropyEngine) reconcileWithNeighbors() {
	neighbors := aee.neighborManager.GetHealthyNeighbors()
	if len(neighbors) == 0 {
		return
	}

	// Pick a random neighbor
	neighbor := neighbors[0] // Simple selection, could randomize

	if err := aee.ReconcileWithNeighbor(neighbor); err != nil {
		aee.logger.Warn("anti-entropy reconciliation failed",
			zap.String("neighbor", neighbor.NodeID.String()),
			zap.Error(err),
		)
	}
}

// ReconcileWithNeighbor performs anti-entropy with a specific neighbor
func (aee *AntiEntropyEngine) ReconcileWithNeighbor(neighbor *membership.Neighbor) error {
	// Create local digest
	localDigest := aee.createDigest()

	// Send digest request
	msg, err := NewGossipMessage(MsgTypeCPDigest, aee.localNodeID, localDigest)
	if err != nil {
		return err
	}

	data, err := EncodePayload(msg)
	if err != nil {
		return err
	}

	// Send and receive response
	if err := neighbor.Session.SendMessage(data); err != nil {
		return err
	}

	// In a real implementation, we would receive the peer's digest
	// and compare it with ours to determine missing updates

	aee.logger.Debug("anti-entropy digest sent",
		zap.String("neighbor", neighbor.NodeID.String()),
		zap.Uint64("local_max_epoch", localDigest.MaxEpoch),
	)

	return nil
}

// createDigest creates a digest of the local control plane state
func (aee *AntiEntropyEngine) createDigest() *CPDigest {
	maxEpoch := aee.updateStore.GetMaxEpoch()

	// Create SUH hash
	suhHash := []byte{}
	if suh := aee.adminState.GetLatestSUH(); suh != nil {
		h := sha256.Sum256([]byte(suh.BatchID))
		suhHash = h[:]
	}

	// Create Merkle frontier for efficient sync
	// Sample epochs at powers of 2 for efficient comparison
	frontier := make(map[uint64][]byte)
	for i := uint64(0); i <= maxEpoch; i += 100 {
		if proof, err := aee.updateStore.GenerateMerkleProof(i); err == nil && len(proof.Path) > 0 {
			frontier[i] = proof.Path[0]
		}
	}

	return &CPDigest{
		MaxEpoch:       maxEpoch,
		MaxPolicyEpoch: maxEpoch, // Simplified
		LatestSUHHash:  suhHash,
		MerkleFrontier: frontier,
	}
}

// HandleDigest handles a digest from a peer
func (aee *AntiEntropyEngine) HandleDigest(peerDigest *CPDigest, peerNodeID crypto.NodeID) (*CPRangeResp, error) {
	aee.mu.Lock()
	defer aee.mu.Unlock()

	localMaxEpoch := aee.updateStore.GetMaxEpoch()

	// Determine what the peer is missing
	var missingUpdates []*controlplane.AdminUpdate

	if peerDigest.MaxEpoch < localMaxEpoch {
		// Peer is behind, send them updates
		updates := aee.updateStore.GetRange(peerDigest.MaxEpoch+1, localMaxEpoch)
		missingUpdates = append(missingUpdates, updates...)
	}

	// Compare Merkle frontiers to find divergences
	// (Simplified - in production, would do proper frontier comparison)

	aee.logger.Debug("handling digest",
		zap.String("peer", peerNodeID.String()),
		zap.Uint64("peer_max_epoch", peerDigest.MaxEpoch),
		zap.Uint64("local_max_epoch", localMaxEpoch),
		zap.Int("missing_updates", len(missingUpdates)),
	)

	return &CPRangeResp{
		Updates:      missingUpdates,
		MerkleProofs: []*controlplane.MerkleProof{}, // Would include proofs in production
	}, nil
}

// HandleRangeRequest handles a range request from a peer
func (aee *AntiEntropyEngine) HandleRangeRequest(req *CPGetRange) (*CPRangeResp, error) {
	aee.mu.Lock()
	defer aee.mu.Unlock()

	updates := aee.updateStore.GetRange(req.EpochFrom, req.EpochTo)

	aee.logger.Debug("handling range request",
		zap.Uint64("epoch_from", req.EpochFrom),
		zap.Uint64("epoch_to", req.EpochTo),
		zap.Int("updates", len(updates)),
	)

	return &CPRangeResp{
		Updates:      updates,
		MerkleProofs: []*controlplane.MerkleProof{},
	}, nil
}

// ApplyUpdates applies a batch of updates from anti-entropy
func (aee *AntiEntropyEngine) ApplyUpdates(updates []*controlplane.AdminUpdate) error {
	aee.mu.Lock()
	defer aee.mu.Unlock()

	applied := 0
	for _, update := range updates {
		if err := aee.adminState.ApplyUpdate(update); err != nil {
			// Log but continue - some updates may be duplicates
			aee.logger.Debug("failed to apply update",
				zap.Uint64("epoch", update.Epoch),
				zap.Error(err),
			)
			continue
		}

		// Also store in update store
		if err := aee.updateStore.Store(update); err != nil {
			aee.logger.Debug("failed to store update",
				zap.Uint64("epoch", update.Epoch),
				zap.Error(err),
			)
		}

		applied++
	}

	aee.logger.Info("applied updates from anti-entropy",
		zap.Int("total", len(updates)),
		zap.Int("applied", applied),
	)

	return nil
}

// GetPeerEpochHints returns epoch hints from neighbors for staleness detection
func (aee *AntiEntropyEngine) GetPeerEpochHints() map[crypto.NodeID]uint64 {
	hints := make(map[crypto.NodeID]uint64)

	neighbors := aee.neighborManager.GetHealthyNeighbors()
	for _, neighbor := range neighbors {
		// In a real implementation, would track the last known epoch for each neighbor
		// For now, return empty hints
		hints[neighbor.NodeID] = 0
	}

	return hints
}
