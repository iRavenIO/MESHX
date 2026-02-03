package store

import (
	"fmt"
	"sync"
)

// EpochStore manages artifact epochs for admin-signed artifacts.
type EpochStore struct {
	db *DB
	mu sync.Mutex
}

// NewEpochStore creates a new epoch store.
func NewEpochStore(db *DB) *EpochStore {
	return &EpochStore{db: db}
}

// GetNextEpoch returns the next epoch number and increments the counter.
// Thread-safe.
func (s *EpochStore) GetNextEpoch() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Get current epoch
	var currentEpoch uint64
	err = tx.QueryRow(`SELECT current_epoch FROM artifact_epochs WHERE id = 1`).Scan(&currentEpoch)
	if err != nil {
		// First time - initialize (handle case where table doesn't have row yet)
		currentEpoch = 0
	}

	// Increment
	nextEpoch := currentEpoch + 1

	// Update or insert
	_, err = tx.Exec(`
		INSERT INTO artifact_epochs (id, current_epoch, updated_at)
		VALUES (1, ?, datetime('now'))
		ON CONFLICT(id) DO UPDATE SET
			current_epoch = excluded.current_epoch,
			updated_at = excluded.updated_at
	`, nextEpoch)
	if err != nil {
		return 0, fmt.Errorf("failed to update epoch: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit: %w", err)
	}

	return nextEpoch, nil
}

// GetCurrentEpoch returns the current epoch without incrementing.
func (s *EpochStore) GetCurrentEpoch() (uint64, error) {
	var epoch uint64
	err := s.db.QueryRow(`SELECT current_epoch FROM artifact_epochs WHERE id = 1`).Scan(&epoch)
	if err != nil {
		// No row yet - return 0
		return 0, nil
	}
	return epoch, nil
}
