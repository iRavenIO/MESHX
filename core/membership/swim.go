package membership

import (
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
)

// SWIM configuration constants
const (
	// How often to probe peers
	DefaultProbeInterval = 1 * time.Second

	// Timeout for direct ping
	DefaultProbeTimeout = 500 * time.Millisecond

	// Number of indirect ping-req targets
	DefaultIndirectProbes = 3

	// How long to wait before marking peer as suspect
	DefaultSuspectTimeout = 3 * time.Second

	// How long to wait before marking suspect peer as failed
	DefaultFailTimeout = 10 * time.Second
)

// ProbeType indicates the type of liveness probe
type ProbeType int

const (
	ProbeDirect   ProbeType = iota // Direct ping to target
	ProbeIndirect                   // Ping-req via intermediary
)

// ProbeRequest represents a liveness probe request
type ProbeRequest struct {
	Type          ProbeType
	TargetID      gossip.NodeID
	RequestorID   gossip.NodeID // For indirect probes
	Seq           uint64        // Sequence number for matching responses
	SentAt        time.Time
}

// ProbeResponse represents a liveness probe response
type ProbeResponse struct {
	TargetID    gossip.NodeID
	RequestorID gossip.NodeID // For indirect probes
	Seq         uint64
	Incarnation uint64 // Target's incarnation number
	ReceivedAt  time.Time
}

// SWIM implements SWIM-style failure detection protocol
type SWIM struct {
	// Local identity
	localNodeID gossip.NodeID

	// Neighbor table reference
	table *NeighborTable

	// Configuration
	probeInterval   time.Duration
	probeTimeout    time.Duration
	indirectProbes  int
	suspectTimeout  time.Duration
	failTimeout     time.Duration

	// Pending probes (seq → request)
	pendingProbes map[uint64]*ProbeRequest
	nextSeq       uint64

	// Callbacks for sending messages
	sendPing    func(target gossip.NodeID, seq uint64) error
	sendPingReq func(intermediary, target gossip.NodeID, seq uint64) error

	// Stats
	probesSent     uint64
	probesReceived uint64
	suspicions     uint64
	failures       uint64

	mu         sync.RWMutex
	stopChan   chan struct{}
	stoppedWG  sync.WaitGroup
}

// NewSWIM creates a new SWIM failure detector
func NewSWIM(localNodeID gossip.NodeID, table *NeighborTable) *SWIM {
	return &SWIM{
		localNodeID:    localNodeID,
		table:          table,
		probeInterval:  DefaultProbeInterval,
		probeTimeout:   DefaultProbeTimeout,
		indirectProbes: DefaultIndirectProbes,
		suspectTimeout: DefaultSuspectTimeout,
		failTimeout:    DefaultFailTimeout,
		pendingProbes:  make(map[uint64]*ProbeRequest),
		nextSeq:        1,
		stopChan:       make(chan struct{}),
	}
}

// SetSendCallbacks sets the callbacks for sending ping/ping-req messages
func (s *SWIM) SetSendCallbacks(
	sendPing func(target gossip.NodeID, seq uint64) error,
	sendPingReq func(intermediary, target gossip.NodeID, seq uint64) error,
) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sendPing = sendPing
	s.sendPingReq = sendPingReq
}

// Start begins the SWIM failure detection loop
func (s *SWIM) Start() {
	s.stoppedWG.Add(1)
	go s.probeLoop()
}

// Stop halts the SWIM failure detection loop
func (s *SWIM) Stop() {
	close(s.stopChan)
	s.stoppedWG.Wait()
}

// probeLoop periodically probes random peers
func (s *SWIM) probeLoop() {
	defer s.stoppedWG.Done()

	ticker := time.NewTicker(s.probeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.probeRandomPeer()
			s.checkTimeouts()
		case <-s.stopChan:
			return
		}
	}
}

// probeRandomPeer selects a random healthy peer and probes it
func (s *SWIM) probeRandomPeer() {
	// Get a random healthy peer
	healthyPeers := s.table.GetHealthyPeers()
	if len(healthyPeers) == 0 {
		return
	}

	// Select random peer
	s.mu.Lock()
	peerIndex := int(s.nextSeq) % len(healthyPeers)
	target := healthyPeers[peerIndex]
	seq := s.nextSeq
	s.nextSeq++
	s.mu.Unlock()

	// Send direct ping
	if s.sendPing != nil {
		s.sendDirectPing(target.NodeID, seq)
	}
}

// sendDirectPing sends a direct ping to target
func (s *SWIM) sendDirectPing(targetID gossip.NodeID, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Record pending probe
	s.pendingProbes[seq] = &ProbeRequest{
		Type:     ProbeDirect,
		TargetID: targetID,
		Seq:      seq,
		SentAt:   time.Now(),
	}

	s.probesSent++

	// Update peer state
	if peer, err := s.table.GetPeer(targetID); err == nil {
		peer.MarkPingSent()
	}

	// Send ping (callback does the actual network send)
	if err := s.sendPing(targetID, seq); err != nil {
		// Failed to send, remove pending probe
		delete(s.pendingProbes, seq)
	}
}

// sendIndirectPing sends ping-req to intermediaries
func (s *SWIM) sendIndirectPing(targetID gossip.NodeID, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Select random intermediaries (excluding target)
	exclude := map[gossip.NodeID]bool{targetID: true}
	intermediaries := s.table.GetRandomPeers(s.indirectProbes, exclude)

	if len(intermediaries) == 0 {
		return // No intermediaries available
	}

	// Send ping-req to each intermediary
	for _, inter := range intermediaries {
		if s.sendPingReq != nil {
			s.sendPingReq(inter.NodeID, targetID, seq)
		}
	}
}

// HandlePong processes a pong response
func (s *SWIM) HandlePong(resp *ProbeResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.probesReceived++

	// Check if this pong matches a pending probe
	probe, exists := s.pendingProbes[resp.Seq]
	if !exists {
		return // Unsolicited pong or already handled
	}

	delete(s.pendingProbes, resp.Seq)

	// Update peer state
	peer, err := s.table.GetPeer(resp.TargetID)
	if err != nil {
		return
	}

	rtt := time.Since(probe.SentAt)
	peer.MarkPongReceived(rtt)

	// If peer was suspect, transition back to healthy
	if peer.GetState() == PeerSuspect {
		peer.UpdateState(PeerHealthy)
	}
}

// HandleSuspicion processes a suspicion gossip message
func (s *SWIM) HandleSuspicion(targetID gossip.NodeID, incarnation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	peer, err := s.table.GetPeer(targetID)
	if err != nil {
		return
	}

	// Only suspect if incarnation is higher (prevents old suspicions)
	if incarnation >= peer.GetIncarnation() {
		peer.UpdateState(PeerSuspect)
		s.suspicions++
	}
}

// checkTimeouts checks for timed-out probes and suspect peers
func (s *SWIM) checkTimeouts() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	// Check pending probes
	for seq, probe := range s.pendingProbes {
		elapsed := now.Sub(probe.SentAt)

		if probe.Type == ProbeDirect && elapsed > s.probeTimeout {
			// Direct probe timed out, try indirect probes
			delete(s.pendingProbes, seq)
			s.sendIndirectPing(probe.TargetID, seq)

		} else if probe.Type == ProbeIndirect && elapsed > s.suspectTimeout {
			// Indirect probes also failed, mark as suspect
			delete(s.pendingProbes, seq)

			peer, err := s.table.GetPeer(probe.TargetID)
			if err == nil && peer.GetState() != PeerSuspect {
				peer.UpdateState(PeerSuspect)
				s.suspicions++
			}
		}
	}

	// Check suspect peers for failure timeout
	suspects := s.table.GetPeersByState(PeerSuspect)
	for _, peer := range suspects {
		if now.Sub(peer.StateTime) > s.failTimeout {
			peer.UpdateState(PeerFailed)
			s.failures++
		}
	}
}

// GetStats returns SWIM statistics
func (s *SWIM) GetStats() SWIMStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return SWIMStats{
		ProbesSent:     s.probesSent,
		ProbesReceived: s.probesReceived,
		Suspicions:     s.suspicions,
		Failures:       s.failures,
		PendingProbes:  len(s.pendingProbes),
	}
}

// SWIMStats holds SWIM statistics
type SWIMStats struct {
	ProbesSent     uint64
	ProbesReceived uint64
	Suspicions     uint64
	Failures       uint64
	PendingProbes  int
}

// String returns human-readable representation
func (s SWIMStats) String() string {
	return fmt.Sprintf("SWIMStats{Sent: %d, Recv: %d, Suspect: %d, Failed: %d, Pending: %d}",
		s.ProbesSent, s.ProbesReceived, s.Suspicions, s.Failures, s.PendingProbes)
}
