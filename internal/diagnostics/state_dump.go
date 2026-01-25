package diagnostics

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

// StateDumper provides snapshot capabilities for debugging
type StateDumper struct {
	mu sync.RWMutex

	nodeID crypto.NodeID

	// Component state providers
	providers map[string]StateProvider
}

// StateProvider returns current state for a component
type StateProvider interface {
	DumpState(ctx context.Context) (interface{}, error)
}

// NewStateDumper creates a new state dumper
func NewStateDumper(nodeID crypto.NodeID) *StateDumper {
	return &StateDumper{
		nodeID:    nodeID,
		providers: make(map[string]StateProvider),
	}
}

// RegisterProvider adds a component state provider
func (sd *StateDumper) RegisterProvider(component string, provider StateProvider) {
	sd.mu.Lock()
	defer sd.mu.Unlock()

	sd.providers[component] = provider
}

// DumpAll returns complete node state
func (sd *StateDumper) DumpAll(ctx context.Context) (*StateDump, error) {
	sd.mu.RLock()
	providers := make(map[string]StateProvider)
	for k, v := range sd.providers {
		providers[k] = v
	}
	sd.mu.RUnlock()

	dump := &StateDump{
		NodeID:     sd.nodeID,
		Timestamp:  time.Now(),
		Components: make(map[string]interface{}),
	}

	// Collect state from all providers
	for component, provider := range providers {
		state, err := provider.DumpState(ctx)
		if err != nil {
			dump.Components[component] = map[string]interface{}{
				"error": err.Error(),
			}
		} else {
			dump.Components[component] = state
		}
	}

	return dump, nil
}

// DumpComponent returns state for a specific component
func (sd *StateDumper) DumpComponent(ctx context.Context, component string) (interface{}, error) {
	sd.mu.RLock()
	provider, exists := sd.providers[component]
	sd.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("no provider for component: %s", component)
	}

	return provider.DumpState(ctx)
}

// DumpJSON returns complete state as JSON
func (sd *StateDumper) DumpJSON(ctx context.Context, pretty bool) (string, error) {
	dump, err := sd.DumpAll(ctx)
	if err != nil {
		return "", err
	}

	var data []byte
	if pretty {
		data, err = json.MarshalIndent(dump, "", "  ")
	} else {
		data, err = json.Marshal(dump)
	}

	if err != nil {
		return "", err
	}

	return string(data), nil
}

// DumpText returns human-readable state
func (sd *StateDumper) DumpText(ctx context.Context) (string, error) {
	dump, err := sd.DumpAll(ctx)
	if err != nil {
		return "", err
	}

	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("=== NODE STATE DUMP ===\n"))
	sb.WriteString(fmt.Sprintf("Node ID: %s\n", dump.NodeID.String()[:16]))
	sb.WriteString(fmt.Sprintf("Time: %s\n\n", dump.Timestamp.Format(time.RFC3339)))

	for component, state := range dump.Components {
		sb.WriteString(fmt.Sprintf("--- %s ---\n", component))

		// Pretty-print state
		data, _ := json.MarshalIndent(state, "", "  ")
		sb.WriteString(string(data))
		sb.WriteString("\n\n")
	}

	return sb.String(), nil
}

// StateDump holds a complete state snapshot
type StateDump struct {
	NodeID     crypto.NodeID
	Timestamp  time.Time
	Components map[string]interface{}
}

// SimpleStateProvider wraps a function as a StateProvider
type SimpleStateProvider struct {
	fn func(ctx context.Context) (interface{}, error)
}

// DumpState implements StateProvider
func (ssp *SimpleStateProvider) DumpState(ctx context.Context) (interface{}, error) {
	return ssp.fn(ctx)
}

// NewSimpleProvider creates a StateProvider from a function
func NewSimpleProvider(fn func(ctx context.Context) (interface{}, error)) StateProvider {
	return &SimpleStateProvider{fn: fn}
}

// Example state structures for different components

// DegradationState represents current degradation layer
type DegradationState struct {
	CurrentLayer int
	Reason       string
	Since        time.Time
	Metrics      DegradationMetrics
}

// DegradationMetrics holds metrics that influenced degradation
type DegradationMetrics struct {
	AvgRTT       time.Duration
	LossRate     float64
	PathCount    int
	AllPathsDown bool
}

// PathState represents multipath state
type PathState struct {
	ActivePaths  []PathInfo
	StandbyPaths []PathInfo
	DeadPaths    []PathInfo
	TotalProbed  int
	LastProbe    time.Time
}

// PathInfo holds information about a single path
type PathInfo struct {
	PathID   string
	ExitNode string
	Hops     []string
	RTT      time.Duration
	Loss     float64
	Score    float64
	Role     string // "primary", "secondary", "standby", "demoted"
	State    string // "healthy", "degraded", "failed"
}

// FlowState represents active flows
type FlowState struct {
	ActiveFlows   int
	BlockedFlows  int
	TotalSetupOK  int
	TotalSetupErr int
	Flows         []FlowInfo
}

// FlowInfo holds information about a flow
type FlowInfo struct {
	FlowID      string
	Destination string
	ExitNode    string
	PathIDs     []string
	BytesSent   uint64
	ChunksSent  uint64
	RTT         time.Duration
	State       string // "establishing", "active", "blocked", "closing"
}

// ControlPlaneState represents control plane status
type ControlPlaneState struct {
	MaxEpochSeen     uint64
	StalenessState   string // "FRESH", "STALE", "TOO_STALE"
	AuthorizedNodes  int
	RevokedNodes     int
	LastSUHReceived  time.Time
	LastUpdateEpoch  uint64
	PendingUpdates   int
}

// MembershipState represents neighbor/membership status
type MembershipState struct {
	NeighborCount    int
	TargetDegree     int
	MaxDegree        int
	Neighbors        []NeighborInfo
	SuspectedNodes   int
	FailedProbes     int
}

// NeighborInfo holds information about a neighbor
type NeighborInfo struct {
	NodeID       string
	Role         string
	State        string // "alive", "suspect", "failed"
	LastPing     time.Time
	Reputation   float64
}

// GossipState represents gossip protocol status
type GossipState struct {
	P0QueueDepth     int
	P1QueueDepth     int
	P2QueueDepth     int
	BytesSent        uint64
	BytesReceived    uint64
	MessagesDropped  int
	RecentDigests    int
}
