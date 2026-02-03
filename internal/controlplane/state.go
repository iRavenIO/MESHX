package controlplane

import (
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/adminkey"
	"github.com/iRavenIO/MESHX/internal/crypto"
)

var (
	ErrEpochNotMonotonic = errors.New("epoch is not monotonic")
	ErrDuplicateUpdate   = errors.New("duplicate update")
	ErrNodeNotFound      = errors.New("node not found")
	ErrInvalidSignature  = errors.New("invalid signature")
	ErrUpdateExpired     = errors.New("update expired")
	ErrUpdateNotYetValid = errors.New("update not yet valid")
)

// AdminState manages the local state of admin updates
type AdminState struct {
	mu sync.RWMutex

	// Maximum epoch seen
	MaxEpochSeen uint64

	// Updates indexed by epoch
	Updates map[uint64]*AdminUpdate

	// Nodes indexed by NodeID
	Nodes map[crypto.NodeID]*NodeEntry

	// Latest SUH (Signed Update History)
	LatestSUH *AdminBatch

	// Revocations indexed by NodeID
	Revocations map[crypto.NodeID]*RevokeNodePayload

	// Admin key set
	AdminKeySet *AdminKeySet

	// Configuration
	RetentionWindow uint64 // Number of epochs to retain
}

// NewAdminState creates a new AdminState.
// Accepts algorithm-aware AdminPublicKey supporting Ed25519 or ECDSA-P256.
func NewAdminState(adminPubKey *adminkey.AdminPublicKey, retentionWindow uint64) (*AdminState, error) {
	if adminPubKey == nil {
		return nil, errors.New("admin public key is required")
	}

	return &AdminState{
		MaxEpochSeen:    0,
		Updates:         make(map[uint64]*AdminUpdate),
		Nodes:           make(map[crypto.NodeID]*NodeEntry),
		Revocations:     make(map[crypto.NodeID]*RevokeNodePayload),
		RetentionWindow: retentionWindow,
		AdminKeySet: &AdminKeySet{
			CurrentKey:     adminPubKey,
			FutureKeys:     []AdminKeyRotationPayload{},
			HistoricalKeys: []*adminkey.AdminPublicKey{},
		},
	}, nil
}

// ApplyUpdate applies an admin update to the state
func (s *AdminState) ApplyUpdate(update *AdminUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Validate the update
	if err := s.validateUpdate(update); err != nil {
		return err
	}

	// Check for duplicate
	if _, exists := s.Updates[update.Epoch]; exists {
		return ErrDuplicateUpdate
	}

	// Update max epoch
	if update.Epoch > s.MaxEpochSeen {
		s.MaxEpochSeen = update.Epoch
	}

	// Store the update
	s.Updates[update.Epoch] = update

	// Apply the update based on type
	if err := s.applyUpdatePayload(update); err != nil {
		return err
	}

	// Clean up old updates
	s.cleanupOldUpdates()

	return nil
}

// validateUpdate validates an update before applying it
func (s *AdminState) validateUpdate(update *AdminUpdate) error {
	now := time.Now()

	// Check time validity
	if now.Before(update.NotBefore) {
		return ErrUpdateNotYetValid
	}
	if now.After(update.NotAfter) {
		return ErrUpdateExpired
	}

	// Verify signature with appropriate admin key
	activeKey := s.AdminKeySet.GetActiveKey(update.NotBefore)
	if err := VerifyUpdate(update, activeKey); err != nil {
		return ErrInvalidSignature
	}

	return nil
}

// applyUpdatePayload applies the update's payload to the state
func (s *AdminState) applyUpdatePayload(update *AdminUpdate) error {
	switch update.Type {
	case UpdateTypeAddNode:
		return s.applyAddNode(update)
	case UpdateTypeRevokeNode:
		return s.applyRevokeNode(update)
	case UpdateTypeNodePolicy:
		return s.applyNodePolicy(update)
	case UpdateTypeGlobalPolicy:
		return s.applyGlobalPolicy(update)
	case UpdateTypeSeedList:
		return s.applySeedList(update)
	case UpdateTypeAdminKeyRotation:
		return s.applyAdminKeyRotation(update)
	default:
		return errors.New("unknown update type")
	}
}

// applyAddNode processes an AddNode update
func (s *AdminState) applyAddNode(update *AdminUpdate) error {
	payload, err := DecodeAddNodePayload(update.Payload)
	if err != nil {
		return err
	}

	// Verify the NodeID matches the identity public key
	derivedNodeID := crypto.DeriveNodeID(payload.IdentityPub)
	if derivedNodeID != payload.NodeID {
		return errors.New("NodeID does not match identity public key")
	}

	// Add the node
	s.Nodes[payload.NodeID] = &NodeEntry{
		NodeID:      payload.NodeID,
		Role:        payload.Role,
		IdentityPub: payload.IdentityPub,
		RegionTag:   payload.RegionTag,
		ASNTag:      payload.ASNTag,
		Metadata:    payload.Metadata,
		AddedEpoch:  update.Epoch,
		AddedAt:     time.Now(),
	}

	return nil
}

// applyRevokeNode processes a RevokeNode update
func (s *AdminState) applyRevokeNode(update *AdminUpdate) error {
	payload, err := DecodeRevokeNodePayload(update.Payload)
	if err != nil {
		return err
	}

	// Store the revocation
	s.Revocations[payload.NodeID] = payload

	return nil
}

// applyNodePolicy processes a NodePolicy update
func (s *AdminState) applyNodePolicy(update *AdminUpdate) error {
	payload, err := DecodeNodePolicyPayload(update.Payload)
	if err != nil {
		return err
	}

	// Find the node
	node, exists := s.Nodes[payload.NodeID]
	if !exists {
		return ErrNodeNotFound
	}

	// Update node metadata with policy
	if node.Metadata == nil {
		node.Metadata = make(map[string]string)
	}

	if payload.MaxFlows != nil {
		node.Metadata["max_flows"] = string(rune(*payload.MaxFlows))
	}
	if payload.RateLimit != nil {
		node.Metadata["rate_limit"] = string(rune(*payload.RateLimit))
	}
	for k, v := range payload.Constraints {
		node.Metadata[k] = v
	}

	return nil
}

// applyGlobalPolicy processes a GlobalPolicy update
func (s *AdminState) applyGlobalPolicy(update *AdminUpdate) error {
	// Global policy is stored as an update but not directly applied to state
	// It would be queried when needed
	return nil
}

// applySeedList processes a SeedList update
func (s *AdminState) applySeedList(update *AdminUpdate) error {
	// Seed list is stored as an update but not directly applied to state
	// It would be queried when needed
	return nil
}

// applyAdminKeyRotation processes an AdminKeyRotation update
func (s *AdminState) applyAdminKeyRotation(update *AdminUpdate) error {
	payload, err := DecodeAdminKeyRotationPayload(update.Payload)
	if err != nil {
		return err
	}

	s.AdminKeySet.AddFutureKey(*payload)
	return nil
}

// cleanupOldUpdates removes updates older than the retention window
func (s *AdminState) cleanupOldUpdates() {
	if s.RetentionWindow == 0 {
		return
	}

	minEpoch := uint64(0)
	if s.MaxEpochSeen > s.RetentionWindow {
		minEpoch = s.MaxEpochSeen - s.RetentionWindow
	}

	for epoch := range s.Updates {
		if epoch < minEpoch {
			delete(s.Updates, epoch)
		}
	}
}

// IsAuthorized checks if a node is authorized
func (s *AdminState) IsAuthorized(nodeID crypto.NodeID) (AuthState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Check if revoked
	if s.IsRevokedLocked(nodeID) {
		return AuthStateRevoked, nil
	}

	// Check if node exists
	_, exists := s.Nodes[nodeID]
	if !exists {
		return AuthStateUnknown, nil
	}

	return AuthStateAuthorized, nil
}

// IsRevoked checks if a node is revoked
func (s *AdminState) IsRevoked(nodeID crypto.NodeID) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.IsRevokedLocked(nodeID)
}

// IsRevokedLocked checks if a node is revoked (must be called with lock held)
func (s *AdminState) IsRevokedLocked(nodeID crypto.NodeID) bool {
	_, revoked := s.Revocations[nodeID]
	return revoked
}

// GetNode retrieves a node entry
func (s *AdminState) GetNode(nodeID crypto.NodeID) (*NodeEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	node, exists := s.Nodes[nodeID]
	if !exists {
		return nil, ErrNodeNotFound
	}

	return node, nil
}

// GetAllNodes returns all nodes
func (s *AdminState) GetAllNodes() []*NodeEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	nodes := make([]*NodeEntry, 0, len(s.Nodes))
	for _, node := range s.Nodes {
		nodes = append(nodes, node)
	}

	return nodes
}

// SetLatestSUH sets the latest Signed Update History batch
func (s *AdminState) SetLatestSUH(batch *AdminBatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Verify the batch signature
	activeKey := s.AdminKeySet.GetActiveKey(batch.Timestamp)
	if err := VerifyBatch(batch, activeKey); err != nil {
		return ErrInvalidSignature
	}

	s.LatestSUH = batch
	return nil
}

// GetLatestSUH retrieves the latest SUH
func (s *AdminState) GetLatestSUH() *AdminBatch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.LatestSUH
}

// GetMaxEpoch returns the maximum epoch seen
func (s *AdminState) GetMaxEpoch() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.MaxEpochSeen
}

// GetUpdateRange retrieves updates in the specified epoch range
func (s *AdminState) GetUpdateRange(epochFrom, epochTo uint64) []*AdminUpdate {
	s.mu.RLock()
	defer s.mu.RUnlock()

	updates := make([]*AdminUpdate, 0)
	for epoch := epochFrom; epoch <= epochTo; epoch++ {
		if update, exists := s.Updates[epoch]; exists {
			updates = append(updates, update)
		}
	}

	return updates
}

// GetUpdateAtEpoch retrieves the update at a specific epoch
func (s *AdminState) GetUpdateAtEpoch(epoch uint64) *AdminUpdate {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.Updates[epoch]
}
