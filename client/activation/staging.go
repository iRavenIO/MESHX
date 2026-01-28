package activation

import (
	"errors"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/client/admin"
)

// Errors returned by the staging store.
var (
	ErrArtifactAlreadyStaged = errors.New("artifact with this intent hash is already staged")
	ErrArtifactNotStaged     = errors.New("no staged artifact with this intent hash")
	ErrArtifactNotActivated  = errors.New("no activated artifact with this intent hash")
	ErrCannotActivateAbsent  = errors.New("artifact must be staged before activation")
)

// StagedEntry holds a verified artifact that has NOT been applied to runtime.
// The artifact is staged — it sits here until the operator explicitly activates it.
// Staged artifacts are NEVER applied implicitly.
type StagedEntry struct {
	Artifact   *admin.SignedArtifact `json:"artifact"`
	StagedAt   time.Time             `json:"staged_at"`
	VerifiedAt time.Time             `json:"verified_at"`
}

// ActivatedEntry holds a staged artifact that the operator has explicitly activated.
// Activation is the ONLY transition from staged → active.
// No background process, no timer, no auto-apply.
type ActivatedEntry struct {
	Artifact    *admin.SignedArtifact `json:"artifact"`
	StagedAt    time.Time             `json:"staged_at"`
	ActivatedAt time.Time             `json:"activated_at"`
	Operator    string                `json:"operator"`
}

// StagingStore is the local staging area for verified artifacts.
//
// Lifecycle:
//
//	Ingest (verified) → Stage → Activate (explicit operator action)
//
// Invariants:
//   - Staged artifacts NEVER affect runtime
//   - Activation requires an explicit call — no implicit transitions
//   - All state changes are logged with timestamps
//   - Duplicate staging (same intent hash) is rejected
//   - Activation requires the artifact to be in the staged set
//   - Returned slices are defensive copies
type StagingStore struct {
	mu        sync.RWMutex
	staged    map[string]*StagedEntry    // keyed by IntentHash
	activated map[string]*ActivatedEntry // keyed by IntentHash
}

// NewStagingStore creates an empty, ready-to-use staging store.
func NewStagingStore() *StagingStore {
	return &StagingStore{
		staged:    make(map[string]*StagedEntry),
		activated: make(map[string]*ActivatedEntry),
	}
}

// Stage places a verified artifact into the staging area.
// The artifact MUST have already passed full ingestion verification.
// Duplicate staging (same IntentHash) is rejected — idempotency is NOT automatic.
func (s *StagingStore) Stage(artifact *admin.SignedArtifact) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.staged[artifact.IntentHash]; exists {
		return ErrArtifactAlreadyStaged
	}

	s.staged[artifact.IntentHash] = &StagedEntry{
		Artifact:   artifact,
		StagedAt:   time.Now(),
		VerifiedAt: time.Now(),
	}
	return nil
}

// Activate transitions a staged artifact to the activated set.
// This is an EXPLICIT operator action — the operator must provide their identity.
// The artifact is removed from staged and added to activated.
//
// This method records the transition. It does NOT apply the artifact to any
// runtime system. Application is the caller's responsibility and must itself
// be an explicit, auditable operation.
func (s *StagingStore) Activate(intentHash string, operator string) (*ActivatedEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.staged[intentHash]
	if !exists {
		return nil, ErrCannotActivateAbsent
	}

	activated := &ActivatedEntry{
		Artifact:    entry.Artifact,
		StagedAt:    entry.StagedAt,
		ActivatedAt: time.Now(),
		Operator:    operator,
	}

	delete(s.staged, intentHash)
	s.activated[intentHash] = activated

	return activated, nil
}

// GetStaged returns a copy of the staged entry for the given intent hash.
// Returns ErrArtifactNotStaged if no such artifact is staged.
func (s *StagingStore) GetStaged(intentHash string) (*StagedEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.staged[intentHash]
	if !exists {
		return nil, ErrArtifactNotStaged
	}

	// Defensive copy of the artifact
	cp := *entry.Artifact
	return &StagedEntry{
		Artifact:   &cp,
		StagedAt:   entry.StagedAt,
		VerifiedAt: entry.VerifiedAt,
	}, nil
}

// GetActivated returns a copy of the activated entry for the given intent hash.
// Returns ErrArtifactNotActivated if no such artifact was activated.
func (s *StagingStore) GetActivated(intentHash string) (*ActivatedEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.activated[intentHash]
	if !exists {
		return nil, ErrArtifactNotActivated
	}

	cp := *entry.Artifact
	return &ActivatedEntry{
		Artifact:    &cp,
		StagedAt:    entry.StagedAt,
		ActivatedAt: entry.ActivatedAt,
		Operator:    entry.Operator,
	}, nil
}

// AllStaged returns a defensive copy of all currently staged entries.
// Order is not guaranteed. Mutations to the returned slice do not affect internal state.
func (s *StagingStore) AllStaged() []*StagedEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*StagedEntry, 0, len(s.staged))
	for _, entry := range s.staged {
		cp := *entry.Artifact
		result = append(result, &StagedEntry{
			Artifact:   &cp,
			StagedAt:   entry.StagedAt,
			VerifiedAt: entry.VerifiedAt,
		})
	}
	return result
}

// AllActivated returns a defensive copy of all activated entries.
// Order is not guaranteed. Mutations to the returned slice do not affect internal state.
func (s *StagingStore) AllActivated() []*ActivatedEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*ActivatedEntry, 0, len(s.activated))
	for _, entry := range s.activated {
		cp := *entry.Artifact
		result = append(result, &ActivatedEntry{
			Artifact:    &cp,
			StagedAt:    entry.StagedAt,
			ActivatedAt: entry.ActivatedAt,
			Operator:    entry.Operator,
		})
	}
	return result
}

// StagedCount returns the number of artifacts currently in the staging area.
func (s *StagingStore) StagedCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.staged)
}

// ActivatedCount returns the number of artifacts that have been activated.
func (s *StagingStore) ActivatedCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.activated)
}
