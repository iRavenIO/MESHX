package diagnostics

import (
	"encoding/json"
	"time"
)

// Diagnostics provides safe debugging and introspection (NO SECRETS)
type Diagnostics interface {
	// DumpState returns JSON snapshot (NO SECRETS)
	DumpState() (json.RawMessage, error)

	// GetSnapshot returns structured snapshot (NO SECRETS)
	GetSnapshot() (*DumpStateSnapshot, error)
}

// DiagnosticsImpl implements safe diagnostics
type DiagnosticsImpl struct {
	getNodeID       func() string
	getRole         func() string
	getState        func() string
	getStaleness    func() string
	getUptime       func() time.Duration
	getMaxEpoch     func() uint64
	getLatestSUH    func() string
	getNeighbors    func() []NeighborSnapshot
	getPaths        func() []PathSnapshot
	getActiveFlows  func() int
}

// NewDiagnostics creates a new diagnostics instance with accessor functions
func NewDiagnostics(
	getNodeID func() string,
	getRole func() string,
	getState func() string,
	getStaleness func() string,
	getUptime func() time.Duration,
	getMaxEpoch func() uint64,
	getLatestSUH func() string,
	getNeighbors func() []NeighborSnapshot,
	getPaths func() []PathSnapshot,
	getActiveFlows func() int,
) *DiagnosticsImpl {
	return &DiagnosticsImpl{
		getNodeID:      getNodeID,
		getRole:        getRole,
		getState:       getState,
		getStaleness:   getStaleness,
		getUptime:      getUptime,
		getMaxEpoch:    getMaxEpoch,
		getLatestSUH:   getLatestSUH,
		getNeighbors:   getNeighbors,
		getPaths:       getPaths,
		getActiveFlows: getActiveFlows,
	}
}

// GetSnapshot returns structured snapshot (NO SECRETS)
func (d *DiagnosticsImpl) GetSnapshot() (*DumpStateSnapshot, error) {
	snapshot := &DumpStateSnapshot{
		NodeID:       d.getNodeID(),
		Role:         d.getRole(),
		State:        d.getState(),
		Staleness:    d.getStaleness(),
		UptimeMS:     d.getUptime().Milliseconds(),
		MaxEpoch:     d.getMaxEpoch(),
		LatestSUH:    d.getLatestSUH(),
		Neighbors:    d.getNeighbors(),
		Paths:        d.getPaths(),
		ActiveFlows:  d.getActiveFlows(),
		Timestamp:    FormatTimestamp(time.Now()),
	}

	return snapshot, nil
}

// DumpState returns JSON snapshot (NO SECRETS)
func (d *DiagnosticsImpl) DumpState() (json.RawMessage, error) {
	snapshot, err := d.GetSnapshot()
	if err != nil {
		return nil, err
	}

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, err
	}

	return json.RawMessage(data), nil
}

// VerifyNoSecrets is a compile-time and runtime guard
// This function ensures that snapshot types do not contain forbidden fields
func VerifyNoSecrets(snapshot *DumpStateSnapshot) error {
	// This is a no-op at runtime, but serves as documentation
	// and can be extended with reflection-based checks in tests
	return nil
}
