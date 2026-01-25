package controlplane

import (
	"sort"
	"sync"
)

// UpdateStore stores admin updates with bounded retention
type UpdateStore struct {
	mu sync.RWMutex

	// Updates indexed by epoch
	updates map[uint64]*AdminUpdate

	// Merkle tree for efficient verification
	merkle *MerkleTree

	// Maximum number of epochs to retain
	retentionWindow uint64

	// Maximum epoch seen
	maxEpochSeen uint64
}

// NewUpdateStore creates a new update store
func NewUpdateStore(retentionWindow uint64) *UpdateStore {
	return &UpdateStore{
		updates:         make(map[uint64]*AdminUpdate),
		merkle:          NewMerkleTree(),
		retentionWindow: retentionWindow,
		maxEpochSeen:    0,
	}
}

// Store stores an update
func (us *UpdateStore) Store(update *AdminUpdate) error {
	us.mu.Lock()
	defer us.mu.Unlock()

	// Check for duplicate
	if _, exists := us.updates[update.Epoch]; exists {
		return ErrDuplicateUpdate
	}

	// Store the update
	us.updates[update.Epoch] = update

	// Update Merkle tree
	updateID, err := ComputeUpdateID(update)
	if err != nil {
		return err
	}
	us.merkle.AddUpdate(update.Epoch, updateID)

	// Update max epoch
	if update.Epoch > us.maxEpochSeen {
		us.maxEpochSeen = update.Epoch
	}

	// Cleanup old updates
	us.cleanupLocked()

	return nil
}

// Get retrieves an update by epoch
func (us *UpdateStore) Get(epoch uint64) (*AdminUpdate, bool) {
	us.mu.RLock()
	defer us.mu.RUnlock()

	update, exists := us.updates[epoch]
	return update, exists
}

// GetRange retrieves updates in the specified epoch range
func (us *UpdateStore) GetRange(epochFrom, epochTo uint64) []*AdminUpdate {
	us.mu.RLock()
	defer us.mu.RUnlock()

	updates := make([]*AdminUpdate, 0)
	for epoch := epochFrom; epoch <= epochTo; epoch++ {
		if update, exists := us.updates[epoch]; exists {
			updates = append(updates, update)
		}
	}

	return updates
}

// GetAll retrieves all updates
func (us *UpdateStore) GetAll() []*AdminUpdate {
	us.mu.RLock()
	defer us.mu.RUnlock()

	updates := make([]*AdminUpdate, 0, len(us.updates))
	for _, update := range us.updates {
		updates = append(updates, update)
	}

	// Sort by epoch
	sort.Slice(updates, func(i, j int) bool {
		return updates[i].Epoch < updates[j].Epoch
	})

	return updates
}

// GetMaxEpoch returns the maximum epoch seen
func (us *UpdateStore) GetMaxEpoch() uint64 {
	us.mu.RLock()
	defer us.mu.RUnlock()
	return us.maxEpochSeen
}

// GetMerkleRoot returns the current Merkle root
func (us *UpdateStore) GetMerkleRoot() []byte {
	us.mu.RLock()
	defer us.mu.RUnlock()
	return us.merkle.GetRoot()
}

// GetMerkleFrontier returns a Merkle frontier for anti-entropy
func (us *UpdateStore) GetMerkleFrontier(epochs []uint64) *MerkleFrontier {
	us.mu.RLock()
	defer us.mu.RUnlock()
	return us.merkle.GetFrontier(epochs)
}

// GenerateMerkleProof generates a Merkle proof for an update
func (us *UpdateStore) GenerateMerkleProof(epoch uint64) (*MerkleProof, error) {
	us.mu.RLock()
	defer us.mu.RUnlock()
	return us.merkle.GenerateProof(epoch)
}

// Count returns the number of updates stored
func (us *UpdateStore) Count() int {
	us.mu.RLock()
	defer us.mu.RUnlock()
	return len(us.updates)
}

// cleanupLocked removes updates older than the retention window
// Must be called with lock held
func (us *UpdateStore) cleanupLocked() {
	if us.retentionWindow == 0 {
		return
	}

	minEpoch := uint64(0)
	if us.maxEpochSeen > us.retentionWindow {
		minEpoch = us.maxEpochSeen - us.retentionWindow
	}

	for epoch := range us.updates {
		if epoch < minEpoch {
			delete(us.updates, epoch)
			delete(us.merkle.hashes, epoch)
		}
	}
}

// EpochRange returns the min and max epochs in the store
func (us *UpdateStore) EpochRange() (uint64, uint64) {
	us.mu.RLock()
	defer us.mu.RUnlock()

	if len(us.updates) == 0 {
		return 0, 0
	}

	minEpoch := uint64(^uint64(0))
	maxEpoch := uint64(0)

	for epoch := range us.updates {
		if epoch < minEpoch {
			minEpoch = epoch
		}
		if epoch > maxEpoch {
			maxEpoch = epoch
		}
	}

	return minEpoch, maxEpoch
}

// HasUpdate checks if an update exists at the given epoch
func (us *UpdateStore) HasUpdate(epoch uint64) bool {
	us.mu.RLock()
	defer us.mu.RUnlock()

	_, exists := us.updates[epoch]
	return exists
}

// Clear removes all updates (useful for testing)
func (us *UpdateStore) Clear() {
	us.mu.Lock()
	defer us.mu.Unlock()

	us.updates = make(map[uint64]*AdminUpdate)
	us.merkle = NewMerkleTree()
	us.maxEpochSeen = 0
}
