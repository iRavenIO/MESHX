package installer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// InstallerState tracks the progress of an installation.
// Persisted to disk so that interrupted installations can be detected and resumed or retried.
type InstallerState int

const (
	// StateInit — installation has not begun.
	StateInit InstallerState = iota
	// StatePreflight — environment validation in progress.
	StatePreflight
	// StateLayout — directory structure creation in progress.
	StateLayout
	// StateStoreInit — activation store initialization in progress.
	StateStoreInit
	// StateComplete — installation finished successfully.
	StateComplete
	// StateFailed — installation failed; state persisted for diagnosis.
	StateFailed
)

func (s InstallerState) String() string {
	switch s {
	case StateInit:
		return "INIT"
	case StatePreflight:
		return "PREFLIGHT"
	case StateLayout:
		return "LAYOUT"
	case StateStoreInit:
		return "STORE_INIT"
	case StateComplete:
		return "COMPLETE"
	case StateFailed:
		return "FAILED"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", int(s))
	}
}

// InstallerRecord is the on-disk representation of installation state.
type InstallerRecord struct {
	Version     int            `json:"version"`
	State       InstallerState `json:"state"`
	Role        ClientRole     `json:"role"`
	Platform    Platform       `json:"platform"`
	BaseDir     string         `json:"base_dir"`
	StartedAt   time.Time      `json:"started_at"`
	CompletedAt time.Time      `json:"completed_at,omitempty"`
	FailureMsg  string         `json:"failure_message,omitempty"`
	Stages      []StageRecord  `json:"stages"`
}

// StageRecord captures outcome of a single installation stage.
type StageRecord struct {
	Stage     InstallerState `json:"stage"`
	StartedAt time.Time      `json:"started_at"`
	EndedAt   time.Time      `json:"ended_at"`
	Success   bool           `json:"success"`
	Error     string         `json:"error,omitempty"`
}

const installerRecordVersion = 1
const installerRecordFilename = "installer_state.json"

// NewInstallerRecord creates a fresh installation record.
func NewInstallerRecord(role ClientRole, platform Platform, baseDir string) *InstallerRecord {
	return &InstallerRecord{
		Version:   installerRecordVersion,
		State:     StateInit,
		Role:      role,
		Platform:  platform,
		BaseDir:   baseDir,
		StartedAt: time.Now(),
	}
}

// TransitionTo advances the installer state to the next stage.
// Transitions are strictly forward — no rollback.
func (r *InstallerRecord) TransitionTo(next InstallerState) error {
	valid := map[InstallerState]InstallerState{
		StateInit:      StatePreflight,
		StatePreflight: StateLayout,
		StateLayout:    StateStoreInit,
		StateStoreInit: StateComplete,
	}

	// Any state can transition to Failed.
	if next == StateFailed {
		r.State = StateFailed
		return nil
	}

	expected, ok := valid[r.State]
	if !ok {
		return fmt.Errorf("no valid transition from %s", r.State)
	}

	if next != expected {
		return fmt.Errorf("invalid transition: %s → %s (expected %s)", r.State, next, expected)
	}

	r.State = next
	return nil
}

// RecordStage appends a stage outcome to the audit trail.
func (r *InstallerRecord) RecordStage(stage InstallerState, startedAt, endedAt time.Time, success bool, errMsg string) {
	r.Stages = append(r.Stages, StageRecord{
		Stage:     stage,
		StartedAt: startedAt,
		EndedAt:   endedAt,
		Success:   success,
		Error:     errMsg,
	})
}

// MarkComplete records successful completion.
func (r *InstallerRecord) MarkComplete() {
	r.State = StateComplete
	r.CompletedAt = time.Now()
}

// MarkFailed records a failure with reason.
func (r *InstallerRecord) MarkFailed(reason string) {
	r.State = StateFailed
	r.FailureMsg = reason
	r.CompletedAt = time.Now()
}

// Save persists the installer record to disk.
func (r *InstallerRecord) Save(metaDir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot marshal installer record: %w", err)
	}

	path := filepath.Join(metaDir, installerRecordFilename)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("cannot write installer record to %s: %w", path, err)
	}
	return nil
}

// LoadInstallerRecord reads a previously persisted installer record.
func LoadInstallerRecord(metaDir string) (*InstallerRecord, error) {
	path := filepath.Join(metaDir, installerRecordFilename)

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read installer record from %s: %w", path, err)
	}

	var record InstallerRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, fmt.Errorf("cannot parse installer record: %w", err)
	}

	if record.Version != installerRecordVersion {
		return nil, fmt.Errorf("installer record version %d is not supported (expected %d)", record.Version, installerRecordVersion)
	}

	return &record, nil
}
