package dataplane

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/pathcache"
	"github.com/iRavenIO/MESHX/core/proto"
)

// FlowID is a 16-byte unique identifier for a flow
type FlowID [16]byte

// NodeID is a 32-byte node identifier
type NodeID [32]byte

// Flow represents a bidirectional data stream between Client and Exit
type Flow struct {
	FlowID       FlowID
	ExitNodeID   NodeID
	Mode         proto.FlowMode
	State        FlowState

	// E2E crypto keys (NEVER logged)
	E2EMasterKey [32]byte // Derived from DH exchange
	CK_up        [32]byte // Chain key for uplink (Client -> Exit)
	CK_down      [32]byte // Chain key for downlink (Exit -> Client)

	// Sender state (if Client or Exit sending)
	Sender *SenderState

	// Receiver state (if Exit or Client receiving)
	Receiver *ReceiverState

	// Lifecycle management (PR-9)
	Lifecycle *FlowLifecycleManager

	// Metrics (for Module 2.1 transport invariants)
	Metrics *FlowMetrics

	CreatedAt    time.Time
	LastActiveAt time.Time

	mu sync.RWMutex
}

// FlowState represents the current state of a flow
type FlowState int

const (
	FlowStateHandshake   FlowState = iota // Setup in progress
	FlowStateEstablished                  // Ready for data transfer
	FlowStateClosing                      // Graceful shutdown in progress
	FlowStateClosed                       // Flow terminated
)

// String returns string representation of FlowState
func (fs FlowState) String() string {
	switch fs {
	case FlowStateHandshake:
		return "Handshake"
	case FlowStateEstablished:
		return "Established"
	case FlowStateClosing:
		return "Closing"
	case FlowStateClosed:
		return "Closed"
	default:
		return "Unknown"
	}
}

// Errors specific to path management
var (
	ErrNoCandidatePaths  = fmt.Errorf("no candidate paths for promotion")
	ErrPathAlreadyActive = fmt.Errorf("path already active")
)

// SenderState tracks sender-side flow state
type SenderState struct {
	NextSeq  uint64                    // Next sequence number to send
	Inflight map[uint64]*InflightChunk // Chunks awaiting ACK

	// RTO estimation
	RTO *RTOEstimator

	// Multipath
	PathSet *PathSet // Active paths for this flow

	// Flow control
	SendWindow uint32 // Receiver window size (in chunks)

	// Backpressure management (PR-9)
	Backpressure *BackpressureManager

	mu sync.Mutex
}

// InflightChunk represents a chunk that has been sent but not yet ACKed
type InflightChunk struct {
	Seq             uint64
	PathID          uint32
	SentAt          time.Time
	Bytes           int
	RetransmitCount int
	Retransmitted   bool // Mark to avoid double-counting in BW estimation
}

// ReceiverState tracks receiver-side flow state
type ReceiverState struct {
	RecvBuffer *ReassemblyBuffer
	AckGen     *AckGenerator
	RecvWindow uint32 // Max chunks buffered

	// Replay protection
	ReplayWindow *ReplayWindow

	mu sync.Mutex
}

// PathSet manages multiple active paths for a flow
type PathSet struct {
	FlowID       FlowID
	ExitID       NodeID
	ActivePaths  []*ActivePath
	PathCache    pathcache.PathCache // Reference to PathCache from Module 1

	// Optional scheduler for delay-aware path selection
	Scheduler *MultipathScheduler

	// Hysteresis for promotion/demotion
	PromotionHysteresis time.Duration // Default 5s
	DemotionHysteresis  time.Duration // Default 10s

	mu sync.Mutex
}

// ActivePath represents a path currently in use by a flow
type ActivePath struct {
	PathID uint32
	Path   *pathcache.Path // Reference to pathcache.Path

	Health *PathHealth

	// BBR congestion control
	BBR *BBRState

	// Metrics
	BytesSent   uint64
	ChunksSent  uint64
	Retransmits uint64

	LastUsed   time.Time
	PromotedAt time.Time

	mu sync.Mutex
}

// PathHealth tracks per-path health metrics
type PathHealth struct {
	RTT_EWMA     time.Duration
	Loss_EWMA    float64 // 0.0 - 1.0
	DeliveryRate float64 // bytes/sec

	ChurnCount int       // Path changes (for stability)
	LastProbe  time.Time

	mu sync.Mutex
}

// BBRState holds BBR congestion control state for a path
type BBRState struct {
	// Filters
	BtlBw  *MaxFilter // Max delivery rate over 10 RTTs
	RTprop *MinFilter // Min RTT over 10s

	// State
	Mode       BBRMode
	PacingRate float64 // bytes/sec
	Cwnd       uint32  // chunks
	Inflight   uint32  // chunks

	// Pacing gain cycle
	PacingGainCycle []float64
	CycleIndex      int

	// ProbeRTT
	LastProbeRTT     time.Time
	ProbeRTTInterval time.Duration

	mu sync.Mutex
}

// BBRMode represents BBR state machine modes
type BBRMode int

const (
	BBRModeStartup  BBRMode = iota // High-gain startup
	BBRModeDrain                   // Drain excess queue
	BBRModeProbeBW                 // Probe bandwidth with gain cycle
	BBRModeProbeRTT                // Probe min RTT
)

// String returns string representation of BBRMode
func (bm BBRMode) String() string {
	switch bm {
	case BBRModeStartup:
		return "Startup"
	case BBRModeDrain:
		return "Drain"
	case BBRModeProbeBW:
		return "ProbeBW"
	case BBRModeProbeRTT:
		return "ProbeRTT"
	default:
		return "Unknown"
	}
}

// MaxFilter tracks maximum value over a time window
type MaxFilter struct {
	Value  float64
	Window time.Duration
	Expiry time.Time

	mu sync.Mutex
}

// MinFilter tracks minimum value over a time window
type MinFilter struct {
	Value  time.Duration
	Window time.Duration
	Expiry time.Time

	mu sync.Mutex
}

// ReassemblyBuffer, AckGenerator, and ReplayWindow are now defined in
// reassembly.go, ack.go, and replay.go with full implementations

// NewFlow creates a new flow instance
func NewFlow(flowID FlowID, exitNodeID NodeID, mode proto.FlowMode) *Flow {
	return &Flow{
		FlowID:       flowID,
		ExitNodeID:   exitNodeID,
		Mode:         mode,
		State:        FlowStateHandshake,
		Lifecycle:    NewFlowLifecycleManager(),
		CreatedAt:    time.Now(),
		LastActiveAt: time.Now(),
	}
}

// SetEstablished transitions flow to established state
func (f *Flow) SetEstablished() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.State = FlowStateEstablished
	f.LastActiveAt = time.Now()
}

// SetClosing transitions flow to closing state
func (f *Flow) SetClosing() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.State = FlowStateClosing
	f.LastActiveAt = time.Now()
}

// SetClosed transitions flow to closed state
func (f *Flow) SetClosed() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.State = FlowStateClosed
	f.LastActiveAt = time.Now()
}

// IsEstablished returns true if flow is in established state
func (f *Flow) IsEstablished() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()

	return f.State == FlowStateEstablished
}

// Touch updates the last activity time
func (f *Flow) Touch() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.LastActiveAt = time.Now()
}

// GetState returns current flow state
func (f *Flow) GetState() FlowState {
	f.mu.RLock()
	defer f.mu.RUnlock()

	return f.State
}

// NewPathSet creates a new path set for a flow
func NewPathSet(flowID FlowID, exitID NodeID) *PathSet {
	return &PathSet{
		FlowID:              flowID,
		ExitID:              exitID,
		ActivePaths:         make([]*ActivePath, 0, 3),
		PromotionHysteresis: 5 * time.Second,
		DemotionHysteresis:  10 * time.Second,
	}
}

// SelectPath selects the best path for sending a chunk
// Uses delay-aware scheduler if available, otherwise falls back to round-robin
func (ps *PathSet) SelectPath(seq uint64) uint32 {
	// If scheduler is configured, use delay-aware selection
	if ps.Scheduler != nil {
		return ps.Scheduler.SelectPath(seq)
	}

	// Fallback: simple round-robin
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if len(ps.ActivePaths) == 0 {
		return 0
	}

	return ps.ActivePaths[int(seq)%len(ps.ActivePaths)].PathID
}

// AddPath adds a new active path
func (ps *PathSet) AddPath(pathID uint32) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	activePath := &ActivePath{
		PathID:     pathID,
		Health:     NewPathHealth(),
		BBR:        NewBBRState(),
		PromotedAt: time.Now(),
	}

	ps.ActivePaths = append(ps.ActivePaths, activePath)
}

// RemovePath removes an active path
func (ps *PathSet) RemovePath(pathID uint32) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	for i, ap := range ps.ActivePaths {
		if ap.PathID == pathID {
			ps.ActivePaths = append(ps.ActivePaths[:i], ps.ActivePaths[i+1:]...)
			return
		}
	}
}

// GetActivePaths returns all active paths
func (ps *PathSet) GetActivePaths() []*ActivePath {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	paths := make([]*ActivePath, len(ps.ActivePaths))
	copy(paths, ps.ActivePaths)
	return paths
}

// Initialize populates the PathSet with top k paths from PathCache
func (ps *PathSet) Initialize(k int) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if ps.PathCache == nil {
		return fmt.Errorf("PathCache not set")
	}

	// Convert NodeID to pathcache.NodeID (they're both [32]byte, so direct assignment works)
	var exitID pathcache.NodeID
	copy(exitID[:], ps.ExitID[:])

	// Get top k paths from PathCache
	paths := ps.PathCache.GetPaths(exitID, k)
	if len(paths) == 0 {
		return ErrNoPathsAvailable
	}

	// Populate ActivePaths
	for i, path := range paths {
		activePath := &ActivePath{
			PathID:     uint32(i),
			Path:       path,
			Health:     NewPathHealth(),
			BBR:        NewBBRState(),
			PromotedAt: time.Now(),
		}
		ps.ActivePaths = append(ps.ActivePaths, activePath)
	}

	return nil
}

// OnPathFailure handles path failure and promotes a replacement if available
func (ps *PathSet) OnPathFailure(pathID uint32) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	// Remove failed path
	for i, ap := range ps.ActivePaths {
		if ap.PathID == pathID {
			ps.ActivePaths = append(ps.ActivePaths[:i], ps.ActivePaths[i+1:]...)
			break
		}
	}

	// Attempt to promote a replacement path
	return ps.promoteCandidatePathLocked()
}

// promoteCandidatePathLocked promotes the best candidate path from PathCache
// Must be called with ps.mu held
func (ps *PathSet) promoteCandidatePathLocked() error {
	if ps.PathCache == nil {
		return fmt.Errorf("PathCache not set")
	}

	// Convert NodeID
	var exitID pathcache.NodeID
	copy(exitID[:], ps.ExitID[:])

	// Get candidate paths from cache (top 5 to have options)
	candidates := ps.PathCache.GetPaths(exitID, 5)

	// Filter out already-active paths
	var newCandidates []*pathcache.Path
	for _, cand := range candidates {
		isActive := false
		for _, ap := range ps.ActivePaths {
			if ap.Path != nil && pathIDsEqual(cand.PathID, ap.Path.PathID) {
				isActive = true
				break
			}
		}
		if !isActive {
			newCandidates = append(newCandidates, cand)
		}
	}

	if len(newCandidates) == 0 {
		return ErrNoCandidatePaths
	}

	// Promote best candidate (first in sorted list)
	best := newCandidates[0]
	nextPathID := uint32(len(ps.ActivePaths))

	activePath := &ActivePath{
		PathID:     nextPathID,
		Path:       best,
		Health:     NewPathHealth(),
		BBR:        NewBBRState(),
		PromotedAt: time.Now(),
	}
	ps.ActivePaths = append(ps.ActivePaths, activePath)

	return nil
}

// pathIDsEqual compares two pathcache.PathIDs
func pathIDsEqual(a, b pathcache.PathID) bool {
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// NewPathHealth creates a new path health instance
func NewPathHealth() *PathHealth {
	return &PathHealth{
		RTT_EWMA:     0,
		Loss_EWMA:    0,
		DeliveryRate: 0,
	}
}

// UpdateRTT updates the RTT EWMA
func (ph *PathHealth) UpdateRTT(rtt time.Duration) {
	ph.mu.Lock()
	defer ph.mu.Unlock()

	alpha := 0.125
	if ph.RTT_EWMA == 0 {
		ph.RTT_EWMA = rtt
	} else {
		ph.RTT_EWMA = time.Duration((1-alpha)*float64(ph.RTT_EWMA) + alpha*float64(rtt))
	}
}

// UpdateLoss updates the loss EWMA
func (ph *PathHealth) UpdateLoss(lost, total int) {
	ph.mu.Lock()
	defer ph.mu.Unlock()

	if total == 0 {
		return
	}

	alpha := 0.1
	currentLoss := float64(lost) / float64(total)
	ph.Loss_EWMA = (1-alpha)*ph.Loss_EWMA + alpha*currentLoss
}

// UpdateDeliveryRate updates the delivery rate EWMA
func (ph *PathHealth) UpdateDeliveryRate(bytes int, duration time.Duration) {
	ph.mu.Lock()
	defer ph.mu.Unlock()

	if duration == 0 {
		return
	}

	rate := float64(bytes) / duration.Seconds()
	alpha := 0.2
	ph.DeliveryRate = (1-alpha)*ph.DeliveryRate + alpha*rate
}

// Score computes health score for path selection
func (ph *PathHealth) Score() float64 {
	ph.mu.Lock()
	defer ph.mu.Unlock()

	if ph.RTT_EWMA == 0 {
		return 0
	}

	rttSec := ph.RTT_EWMA.Seconds()
	score := (ph.DeliveryRate / rttSec) * (1 - ph.Loss_EWMA)

	return score
}

// NewBBRState creates a new BBR state instance
func NewBBRState() *BBRState {
	return &BBRState{
		BtlBw:            NewMaxFilter(10), // 10 RTTs
		RTprop:           NewMinFilter(10 * time.Second),
		Mode:             BBRModeStartup,
		PacingGainCycle:  []float64{1.25, 0.75, 1, 1, 1, 1, 1, 1},
		CycleIndex:       0,
		Cwnd:             10, // Initial cwnd
		ProbeRTTInterval: 10 * time.Second,
		LastProbeRTT:     time.Now(),
	}
}
