// Package membership implements SWIM (Scalable Weakly-consistent Infection-style
// Process Group Membership Protocol) for failure detection in the MESHX overlay network.
//
// SWIM Overview:
// SWIM is a gossip-based membership protocol that provides:
// - Scalable failure detection (constant message overhead per node)
// - Eventual consistency (all nodes converge to same view)
// - Low false-positive rate via indirect probing
// - Incarnation numbers for refutation
//
// Protocol Flow:
// 1. Every pingInterval (3s), select random neighbor and send PING
// 2. If no ACK within pingTimeout (1s), send PING-REQ to k intermediaries (k=3)
// 3. If still no response within additional pingTimeout, mark node as SUSPECT
// 4. SUSPECT nodes have suspicionTimeout (30s) to refute before becoming FAILED
// 5. FAILED nodes are removed from membership
//
// Incarnation Numbers:
// - Each node maintains a local incarnation number
// - Incremented when node refutes a SUSPECT/FAILED accusation
// - Higher incarnation always wins (prevents false accusations)
//
// Integration:
// - SWIM messages are piggybacked on gossip messages for efficiency
// - State changes trigger callbacks to NeighborManager for connection management
// - Works with AdminState for authorization (revoked nodes marked FAILED immediately)
//
// Tuning Parameters:
// - pingInterval: 3s (how often to probe a random member)
// - pingTimeout: 1s (how long to wait for direct/indirect ACK)
// - suspicionTimeout: 30s (grace period before SUSPECT → FAILED)
// - pingReqCount: 3 (number of intermediaries for indirect ping)
//
// Failure Detection Time:
// - Best case: pingTimeout = 1s (direct ping fails)
// - Indirect probe: 2*pingTimeout = 2s (ping-req + response)
// - Full suspect cycle: pingTimeout + suspicionTimeout = 31s
// - Expected detection: 1.5 * pingInterval + suspicionTimeout ≈ 34.5s
package membership

import (
	"context"
	"math/rand"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

// MemberState represents the state of a member in SWIM
type MemberState int

const (
	MemberStateAlive MemberState = iota
	MemberStateSuspect
	MemberStateFailed
)

func (ms MemberState) String() string {
	switch ms {
	case MemberStateAlive:
		return "alive"
	case MemberStateSuspect:
		return "suspect"
	case MemberStateFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// Member represents a member in the SWIM protocol
type Member struct {
	NodeID      crypto.NodeID
	State       MemberState
	Incarnation uint64
	LastUpdate  time.Time
}

// SWIMProtocol implements the SWIM failure detection protocol
type SWIMProtocol struct {
	mu sync.RWMutex

	members         map[crypto.NodeID]*Member
	neighborManager *NeighborManager
	localNodeID     crypto.NodeID
	incarnation     uint64
	seqNo           uint64

	pingInterval     time.Duration
	pingTimeout      time.Duration
	suspicionTimeout time.Duration
	pingReqCount     int

	logger *zap.Logger

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewSWIMProtocol creates a new SWIM protocol instance
func NewSWIMProtocol(
	neighborManager *NeighborManager,
	localNodeID crypto.NodeID,
	pingInterval, pingTimeout, suspicionTimeout time.Duration,
	logger *zap.Logger,
) *SWIMProtocol {
	ctx, cancel := context.WithCancel(context.Background())

	return &SWIMProtocol{
		members:          make(map[crypto.NodeID]*Member),
		neighborManager:  neighborManager,
		localNodeID:      localNodeID,
		incarnation:      0,
		seqNo:            0,
		pingInterval:     pingInterval,
		pingTimeout:      pingTimeout,
		suspicionTimeout: suspicionTimeout,
		pingReqCount:     3,
		logger:           logger,
		ctx:              ctx,
		cancel:           cancel,
	}
}

// Start starts the SWIM protocol
func (sp *SWIMProtocol) Start() {
	sp.wg.Add(1)
	go sp.run()
}

// Stop stops the SWIM protocol
func (sp *SWIMProtocol) Stop() {
	sp.cancel()
	sp.wg.Wait()
}

// run is the main SWIM loop
func (sp *SWIMProtocol) run() {
	defer sp.wg.Done()

	ticker := time.NewTicker(sp.pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-sp.ctx.Done():
			return
		case <-ticker.C:
			sp.probeRandomMember()
			sp.processSuspicions()
		}
	}
}

// probeRandomMember probes a random member
func (sp *SWIMProtocol) probeRandomMember() {
	neighbors := sp.neighborManager.GetAllNeighbors()
	if len(neighbors) == 0 {
		return
	}

	// Select random neighbor
	target := neighbors[rand.Intn(len(neighbors))]

	sp.mu.Lock()
	sp.seqNo++
	seqNo := sp.seqNo
	sp.mu.Unlock()

	// Send ping
	if err := sp.ping(target, seqNo); err != nil {
		sp.logger.Debug("ping failed, trying indirect ping",
			zap.String("target", target.NodeID.String()),
			zap.Error(err),
		)

		// Try indirect ping
		sp.pingReq(target, seqNo)
	}
}

// ping sends a direct ping to a member
func (sp *SWIMProtocol) ping(target *Neighbor, seqNo uint64) error {
	sp.logger.Debug("sending ping",
		zap.String("target", target.NodeID.String()),
		zap.Uint64("seq_no", seqNo),
	)

	target.UpdatePing()

	// In a real implementation, would send actual ping message
	// and wait for ack with timeout

	// Simulate ping success/failure
	// In production, this would be based on actual network communication
	return nil
}

// pingReq sends an indirect ping request
func (sp *SWIMProtocol) pingReq(target *Neighbor, seqNo uint64) {
	neighbors := sp.neighborManager.GetHealthyNeighbors()
	if len(neighbors) == 0 {
		sp.markSuspect(target.NodeID)
		return
	}

	// Select random intermediaries
	count := sp.pingReqCount
	if count > len(neighbors) {
		count = len(neighbors)
	}

	intermediaries := neighbors[:count]

	sp.logger.Debug("sending ping-req",
		zap.String("target", target.NodeID.String()),
		zap.Int("intermediaries", len(intermediaries)),
		zap.Uint64("seq_no", seqNo),
	)

	// In a real implementation, would send ping-req to intermediaries
	// and wait for responses

	// If no ack received, mark as suspect
	sp.markSuspect(target.NodeID)
}

// markSuspect marks a member as suspect
func (sp *SWIMProtocol) markSuspect(nodeID crypto.NodeID) {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	member, exists := sp.members[nodeID]
	if !exists {
		member = &Member{
			NodeID:      nodeID,
			State:       MemberStateSuspect,
			Incarnation: 0,
			LastUpdate:  time.Now(),
		}
		sp.members[nodeID] = member
	} else if member.State == MemberStateAlive {
		member.State = MemberStateSuspect
		member.LastUpdate = time.Now()
	}

	// Update neighbor state
	if neighbor, exists := sp.neighborManager.GetNeighbor(nodeID); exists {
		neighbor.SetState(NeighborStateSuspect)
		neighbor.IncrementFailCount()
	}

	sp.logger.Info("member marked as suspect",
		zap.String("node_id", nodeID.String()),
	)
}

// markFailed marks a member as failed
func (sp *SWIMProtocol) markFailed(nodeID crypto.NodeID) {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	member, exists := sp.members[nodeID]
	if !exists {
		return
	}

	member.State = MemberStateFailed
	member.LastUpdate = time.Now()

	// Update neighbor state
	if neighbor, exists := sp.neighborManager.GetNeighbor(nodeID); exists {
		neighbor.SetState(NeighborStateFailed)
	}

	sp.logger.Info("member marked as failed",
		zap.String("node_id", nodeID.String()),
	)
}

// processSuspicions processes suspected members
func (sp *SWIMProtocol) processSuspicions() {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	now := time.Now()

	for nodeID, member := range sp.members {
		if member.State == MemberStateSuspect {
			if now.Sub(member.LastUpdate) > sp.suspicionTimeout {
				member.State = MemberStateFailed
				member.LastUpdate = now

				// Update neighbor state
				if neighbor, exists := sp.neighborManager.GetNeighbor(nodeID); exists {
					neighbor.SetState(NeighborStateFailed)
				}

				sp.logger.Info("suspect member timed out, marked as failed",
					zap.String("node_id", nodeID.String()),
				)
			}
		}
	}
}

// HandlePing handles a ping message
func (sp *SWIMProtocol) HandlePing(sender crypto.NodeID, seqNo uint64, incarnation uint64) {
	sp.logger.Debug("received ping",
		zap.String("sender", sender.String()),
		zap.Uint64("seq_no", seqNo),
		zap.Uint64("incarnation", incarnation),
	)

	// Update member state
	sp.updateMember(sender, incarnation, MemberStateAlive)

	// Send ack (in real implementation)
}

// HandleAck handles an ack message
func (sp *SWIMProtocol) HandleAck(sender crypto.NodeID, seqNo uint64, incarnation uint64) {
	sp.logger.Debug("received ack",
		zap.String("sender", sender.String()),
		zap.Uint64("seq_no", seqNo),
		zap.Uint64("incarnation", incarnation),
	)

	// Update member state
	sp.updateMember(sender, incarnation, MemberStateAlive)

	// Update neighbor pong time
	if neighbor, exists := sp.neighborManager.GetNeighbor(sender); exists {
		neighbor.UpdatePong()
		neighbor.ResetFailCount()
	}
}

// updateMember updates a member's state
func (sp *SWIMProtocol) updateMember(nodeID crypto.NodeID, incarnation uint64, state MemberState) {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	member, exists := sp.members[nodeID]
	if !exists {
		member = &Member{
			NodeID:      nodeID,
			State:       state,
			Incarnation: incarnation,
			LastUpdate:  time.Now(),
		}
		sp.members[nodeID] = member
		return
	}

	// Only update if incarnation is higher or equal
	if incarnation >= member.Incarnation {
		if incarnation > member.Incarnation || state < member.State {
			member.Incarnation = incarnation
			member.State = state
			member.LastUpdate = time.Now()
		}
	}
}

// GetMemberState returns the state of a member
func (sp *SWIMProtocol) GetMemberState(nodeID crypto.NodeID) (MemberState, bool) {
	sp.mu.RLock()
	defer sp.mu.RUnlock()

	member, exists := sp.members[nodeID]
	if !exists {
		return MemberStateAlive, false
	}

	return member.State, true
}

// IncarnationNumber increments and returns the local incarnation number
func (sp *SWIMProtocol) IncarnationNumber() uint64 {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	sp.incarnation++
	return sp.incarnation
}
