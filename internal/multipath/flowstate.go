package multipath

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
)

var (
	ErrNoActivePaths     = errors.New("no active paths")
	ErrTooStaleRefuseFlow = errors.New("too stale: refusing new flow")
	ErrInvalidFlowRole   = errors.New("invalid flow role")
)

// FlowRole represents the role of a node in a flow
type FlowRole int

const (
	FlowRoleClient FlowRole = iota
	FlowRoleExit
)

// FlowState manages multipath state for a single flow
type FlowState struct {
	mu sync.RWMutex

	// Flow identity
	FlowID     [16]byte
	ExitNodeID crypto.NodeID
	Role       FlowRole

	// E2E crypto keys
	E2EMasterKey [32]byte
	ChainKeyUp   [32]byte // Client→Exit
	ChainKeyDown [32]byte // Exit→Client

	// Multipath state
	Paths       map[PathID]*FlowPathState
	ActivePaths []PathID // 2-3 paths, sorted by score

	// Send state
	SendSeqNext uint64
	SendWindow  uint64            // Chunks
	Unacked     map[uint64]*SentChunk

	// Receive state
	RecvSeqNext uint64
	RecvWindow  uint64                   // Chunks
	RecvBuffer  map[uint64]*ReceivedChunk

	// Retransmission (RFC 6298)
	RTO    time.Duration
	SRTT   time.Duration
	RTTVAR time.Duration

	// Flow control
	PeerRecvWindow uint64

	// Metrics
	BytesSent     uint64
	BytesRecv     uint64
	ChunksRetrans uint64
	ChunksLost    uint64

	// Scheduler
	scheduler *MultipathScheduler
}

// FlowPathState represents state for a single path
type FlowPathState struct {
	mu sync.RWMutex

	// Path identity
	PathID  PathID
	HopList []crypto.NodeID // NodeIDs of hops (length 2-4)

	// Path-level crypto (per-hop AEAD keys)
	HopKeys [][32]byte

	// BBR congestion control
	BBR *BBRState

	// Path metrics
	RTT       time.Duration
	RTTMin    time.Duration // Min observed RTT (last 10s)
	Loss      float64       // Loss rate (0.0-1.0)
	Bandwidth float64       // Estimated bandwidth (bytes/sec)

	// Probe state
	LastProbe time.Time
	ProbeSeq  uint64
	ProbeRTT  time.Duration

	// Health tracking
	ConsecutiveLosses uint32
	State             PathHealthState

	// Sending state
	InFlight uint32                 // Chunks in flight on this path
	SendTime map[uint64]time.Time   // ChunkSeq → send time for RTT measurement

	// Timestamps
	LastAckTime time.Time
	LastSendTime time.Time
}

// PathHealthState represents the health of a path
type PathHealthState int

const (
	PathHealthy   PathHealthState = iota
	PathDegraded
	PathFailed
)

// SentChunk tracks a sent but not yet acknowledged chunk
type SentChunk struct {
	Seq          uint64
	PathID       PathID
	Payload      []byte
	LastSentTime time.Time
	RetransCount uint32
}

// ReceivedChunk tracks a received chunk
type ReceivedChunk struct {
	Seq        uint64
	Payload    []byte
	RecvTime   time.Time
	ECNMarked  bool
}

// NewFlowState creates a new flow state
func NewFlowState(flowID [16]byte, exitNodeID crypto.NodeID, role FlowRole, e2eMasterKey [32]byte, scheduler *MultipathScheduler) *FlowState {
	fs := &FlowState{
		FlowID:       flowID,
		ExitNodeID:   exitNodeID,
		Role:         role,
		E2EMasterKey: e2eMasterKey,
		Paths:        make(map[PathID]*FlowPathState),
		ActivePaths:  make([]PathID, 0, 3),
		Unacked:      make(map[uint64]*SentChunk),
		RecvBuffer:   make(map[uint64]*ReceivedChunk),
		SendWindow:   1000, // Default: 1000 chunks
		RecvWindow:   1000,
		RTO:          200 * time.Millisecond, // Initial RTO
		scheduler:    scheduler,
	}

	// Derive chain keys from E2E master key
	// CK_up = HKDF(E2EMasterKey, "chain-key-up")
	// CK_down = HKDF(E2EMasterKey, "chain-key-down")
	fs.ChainKeyUp = deriveChainKey(e2eMasterKey, "chain-key-up")
	fs.ChainKeyDown = deriveChainKey(e2eMasterKey, "chain-key-down")

	return fs
}

// AddPath adds a new path to the flow
func (fs *FlowState) AddPath(pathID PathID, hopList []crypto.NodeID, hopKeys [][32]byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if _, exists := fs.Paths[pathID]; exists {
		return fmt.Errorf("path %v already exists", pathID)
	}

	ps := &FlowPathState{
		PathID:      pathID,
		HopList:     hopList,
		HopKeys:     hopKeys,
		BBR:         NewBBRState(),
		State:       PathHealthy,
		SendTime:    make(map[uint64]time.Time),
		RTTMin:      time.Hour, // Initialize to large value
		LastAckTime: time.Now(),
	}

	fs.Paths[pathID] = ps

	// Add to active paths if we have room
	if len(fs.ActivePaths) < 3 {
		fs.ActivePaths = append(fs.ActivePaths, pathID)
		fs.sortActivePaths()
	}

	return nil
}

// RemovePath removes a path from the flow
func (fs *FlowState) RemovePath(pathID PathID) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	delete(fs.Paths, pathID)

	// Remove from active paths
	for i, ap := range fs.ActivePaths {
		if ap == pathID {
			fs.ActivePaths = append(fs.ActivePaths[:i], fs.ActivePaths[i+1:]...)
			break
		}
	}
}

// SelectPath selects the best path for the next chunk
func (fs *FlowState) SelectPath() (PathID, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	if len(fs.ActivePaths) == 0 {
		return PathID{}, ErrNoActivePaths
	}

	// Filter healthy paths
	healthyPaths := make([]PathID, 0, len(fs.ActivePaths))
	for _, pid := range fs.ActivePaths {
		ps := fs.Paths[pid]
		if ps.State == PathHealthy || ps.State == PathDegraded {
			healthyPaths = append(healthyPaths, pid)
		}
	}

	if len(healthyPaths) == 0 {
		return PathID{}, ErrNoActivePaths
	}

	// Compute score for each healthy path
	type pathScore struct {
		pathID PathID
		score  float64
	}

	scores := make([]pathScore, 0, len(healthyPaths))
	now := time.Now()

	for _, pid := range healthyPaths {
		ps := fs.Paths[pid]

		// Base score: throughput / RTT
		var baseScore float64
		if ps.RTT > 0 {
			baseScore = ps.Bandwidth / float64(ps.RTT.Microseconds())
		}

		// Penalty for loss
		lossMultiplier := 1.0 - ps.Loss
		if lossMultiplier < 0 {
			lossMultiplier = 0
		}

		// Penalty for in-flight (to balance load)
		inflightPenalty := 1.0 / (1.0 + float64(ps.InFlight)/10.0)

		// Reordering penalty: predict arrival time
		reorderPenalty := 1.0
		if ps.RTT > 0 {
			arrivalTime := now.Add(ps.RTT)

			// Check last chunk sent on OTHER paths
			for _, otherPID := range healthyPaths {
				if otherPID == pid {
					continue
				}
				otherPS := fs.Paths[otherPID]

				// Find most recent chunk sent on other path
				var lastSeq uint64
				var lastSend time.Time
				for seq, st := range otherPS.SendTime {
					if seq > lastSeq {
						lastSeq = seq
						lastSend = st
					}
				}

				if !lastSend.IsZero() {
					expectedArrival := lastSend.Add(otherPS.RTT)

					// If our chunk would arrive >50ms after the other path's chunk,
					// apply penalty (likely to cause reordering)
					if arrivalTime.Sub(expectedArrival) > 50*time.Millisecond {
						reorderPenalty *= 0.5
					}
				}
			}
		}

		finalScore := baseScore * lossMultiplier * inflightPenalty * reorderPenalty
		scores = append(scores, pathScore{pathID: pid, score: finalScore})
	}

	// Select path with highest score
	var bestPath PathID
	var bestScore float64
	for _, ps := range scores {
		if ps.score > bestScore {
			bestScore = ps.score
			bestPath = ps.pathID
		}
	}

	if bestScore == 0 {
		// Fall back to first healthy path
		return healthyPaths[0], nil
	}

	return bestPath, nil
}

// SendChunk sends a chunk on the selected path
func (fs *FlowState) SendChunk(payload []byte, pathID PathID) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	ps, exists := fs.Paths[pathID]
	if !exists {
		return fmt.Errorf("path %v not found", pathID)
	}

	seq := fs.SendSeqNext
	fs.SendSeqNext++

	// Track sent chunk
	now := time.Now()
	fs.Unacked[seq] = &SentChunk{
		Seq:          seq,
		PathID:       pathID,
		Payload:      payload,
		LastSentTime: now,
		RetransCount: 0,
	}

	ps.SendTime[seq] = now
	ps.InFlight++
	ps.LastSendTime = now

	fs.BytesSent += uint64(len(payload))

	return nil
}

// OnAck processes an acknowledgment
func (fs *FlowState) OnAck(cumulativeAck uint64, sackRanges [][2]uint64, peerRecvWindow uint64, ecnMarks uint32) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	// Update peer receive window
	fs.PeerRecvWindow = peerRecvWindow

	// Remove cumulatively acked chunks
	for seq := range fs.Unacked {
		if seq < cumulativeAck {
			chunk := fs.Unacked[seq]
			fs.processAckedChunk(chunk)
			delete(fs.Unacked, seq)
		}
	}

	// Remove SACK-ed chunks
	for _, sackRange := range sackRanges {
		for seq := sackRange[0]; seq < sackRange[1]; seq++ {
			if chunk, ok := fs.Unacked[seq]; ok {
				fs.processAckedChunk(chunk)
				delete(fs.Unacked, seq)
			}
		}
	}

	// Process ECN marks (treat as congestion signal)
	if ecnMarks > 0 {
		fs.processECNMarks(ecnMarks)
	}

	// Update RTO
	fs.updateRTO()

	// Detect losses
	fs.detectLosses()
}

// processAckedChunk processes a successfully acknowledged chunk
func (fs *FlowState) processAckedChunk(chunk *SentChunk) {
	ps, exists := fs.Paths[chunk.PathID]
	if !exists {
		return
	}

	// Calculate RTT
	if sentTime, ok := ps.SendTime[chunk.Seq]; ok {
		rtt := time.Since(sentTime)

		// Update path RTT
		ps.mu.Lock()
		if ps.RTT == 0 {
			ps.RTT = rtt
		} else {
			// EWMA: alpha = 0.125
			alpha := 0.125
			ps.RTT = time.Duration(float64(ps.RTT)*(1-alpha) + float64(rtt)*alpha)
		}

		// Update min RTT (over last 10s)
		if rtt < ps.RTTMin || time.Since(ps.LastAckTime) > 10*time.Second {
			ps.RTTMin = rtt
		}

		ps.LastAckTime = time.Now()
		delete(ps.SendTime, chunk.Seq)
		ps.mu.Unlock()

		// Update BBR
		ps.BBR.OnAck(chunk.Seq, rtt, time.Now())
	}

	// Decrement in-flight
	if ps.InFlight > 0 {
		ps.InFlight--
	}

	// Reset consecutive losses on successful ACK
	ps.ConsecutiveLosses = 0

	// Update path health
	if ps.State != PathHealthy {
		ps.State = PathHealthy
	}
}

// processECNMarks processes ECN marks as congestion signals
func (fs *FlowState) processECNMarks(count uint32) {
	// Distribute ECN marks across active paths based on their in-flight chunks
	totalInflight := uint32(0)
	for _, pid := range fs.ActivePaths {
		totalInflight += fs.Paths[pid].InFlight
	}

	if totalInflight == 0 {
		return
	}

	for _, pid := range fs.ActivePaths {
		ps := fs.Paths[pid]
		// Proportional ECN attribution
		pathMarks := uint32(float64(count) * float64(ps.InFlight) / float64(totalInflight))

		if pathMarks > 0 {
			// Multiplicative decrease
			ps.BBR.mu.Lock()
			ps.BBR.cwnd *= 0.8
			ps.BBR.pacingRate *= 0.8
			ps.BBR.mu.Unlock()
		}
	}
}

// updateRTO updates the retransmission timeout (RFC 6298)
func (fs *FlowState) updateRTO() {
	// Compute average RTT across all active paths
	var totalRTT time.Duration
	var count int

	for _, pid := range fs.ActivePaths {
		ps := fs.Paths[pid]
		if ps.RTT > 0 {
			totalRTT += ps.RTT
			count++
		}
	}

	if count == 0 {
		return
	}

	rtt := totalRTT / time.Duration(count)

	if fs.SRTT == 0 {
		// First RTT sample
		fs.SRTT = rtt
		fs.RTTVAR = rtt / 2
	} else {
		// RFC 6298 algorithm
		alpha := 1.0 / 8.0
		beta := 1.0 / 4.0

		rttDiff := rtt - fs.SRTT
		if rttDiff < 0 {
			rttDiff = -rttDiff
		}

		fs.RTTVAR = time.Duration((1-beta)*float64(fs.RTTVAR) + beta*float64(rttDiff))
		fs.SRTT = time.Duration((1-alpha)*float64(fs.SRTT) + alpha*float64(rtt))
	}

	fs.RTO = fs.SRTT + 4*fs.RTTVAR

	// Clamp RTO
	if fs.RTO < 200*time.Millisecond {
		fs.RTO = 200 * time.Millisecond
	}
	if fs.RTO > 60*time.Second {
		fs.RTO = 60 * time.Second
	}
}

// detectLosses detects and retransmits lost chunks
func (fs *FlowState) detectLosses() {
	now := time.Now()

	for seq, chunk := range fs.Unacked {
		// Timeout-based loss detection
		if now.Sub(chunk.LastSentTime) > fs.RTO {
			fs.retransmitChunk(seq, "timeout")
			continue
		}

		// Fast retransmit: if 3+ higher sequences are acked
		higherAcked := 0
		for otherSeq := range fs.Unacked {
			if otherSeq > seq {
				// Check if this seq has been acked (not in unacked map means it was acked)
				// This is simplified - in practice, need to track acked sequences
				higherAcked++
			}
		}

		if higherAcked >= 3 {
			fs.retransmitChunk(seq, "fast-retransmit")
		}
	}
}

// retransmitChunk retransmits a lost chunk
func (fs *FlowState) retransmitChunk(seq uint64, reason string) {
	chunk, ok := fs.Unacked[seq]
	if !ok {
		return
	}

	// Select path (prefer different path than original if available)
	pathID, err := fs.SelectPath()
	if err != nil {
		// No healthy paths available
		return
	}

	// Update chunk state
	chunk.PathID = pathID
	chunk.LastSentTime = time.Now()
	chunk.RetransCount++

	// Update path state
	if ps, exists := fs.Paths[pathID]; exists {
		ps.InFlight++
		ps.SendTime[seq] = chunk.LastSentTime
	}

	// Update original path state (mark loss)
	if originalPS, exists := fs.Paths[chunk.PathID]; exists {
		if originalPS.InFlight > 0 {
			originalPS.InFlight--
		}
		originalPS.ConsecutiveLosses++

		// Update loss rate (EWMA)
		alpha := 0.1
		originalPS.Loss = originalPS.Loss*(1-alpha) + alpha

		// Signal loss to BBR
		// BBR will handle multiplicative decrease
	}

	fs.ChunksRetrans++
	fs.ChunksLost++
}

// OnReceive processes a received chunk
func (fs *FlowState) OnReceive(seq uint64, payload []byte, ecnMarked bool) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	// Check if already received (duplicate)
	if _, exists := fs.RecvBuffer[seq]; exists {
		return nil
	}

	// Add to receive buffer
	fs.RecvBuffer[seq] = &ReceivedChunk{
		Seq:       seq,
		Payload:   payload,
		RecvTime:  time.Now(),
		ECNMarked: ecnMarked,
	}

	fs.BytesRecv += uint64(len(payload))

	// Update receive sequence if contiguous
	for {
		if _, ok := fs.RecvBuffer[fs.RecvSeqNext]; ok {
			fs.RecvSeqNext++
		} else {
			break
		}
	}

	return nil
}

// GenerateAck generates an ACK message
func (fs *FlowState) GenerateAck() (cumulativeAck uint64, sackRanges [][2]uint64, recvWindow uint64, ecnMarks uint32) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	cumulativeAck = fs.RecvSeqNext
	recvWindow = fs.RecvWindow

	// Build SACK ranges for out-of-order chunks
	var seqs []uint64
	for seq := range fs.RecvBuffer {
		if seq >= fs.RecvSeqNext {
			seqs = append(seqs, seq)
		}
	}

	// Sort sequences
	// (simplified - in production use sort.Slice)
	// Build contiguous ranges
	if len(seqs) > 0 {
		rangeStart := seqs[0]
		rangeEnd := seqs[0] + 1

		for i := 1; i < len(seqs); i++ {
			if seqs[i] == rangeEnd {
				rangeEnd++
			} else {
				sackRanges = append(sackRanges, [2]uint64{rangeStart, rangeEnd})
				rangeStart = seqs[i]
				rangeEnd = seqs[i] + 1
			}
		}

		sackRanges = append(sackRanges, [2]uint64{rangeStart, rangeEnd})
	}

	// Count ECN marks
	for _, chunk := range fs.RecvBuffer {
		if chunk.ECNMarked {
			ecnMarks++
		}
	}

	return
}

// sortActivePaths sorts active paths by score
func (fs *FlowState) sortActivePaths() {
	// Simple bubble sort by score (descending)
	// In production, use sort.Slice with proper scoring
	n := len(fs.ActivePaths)
	for i := 0; i < n-1; i++ {
		for j := 0; j < n-i-1; j++ {
			score1 := fs.calculatePathScore(fs.ActivePaths[j])
			score2 := fs.calculatePathScore(fs.ActivePaths[j+1])

			if score1 < score2 {
				fs.ActivePaths[j], fs.ActivePaths[j+1] = fs.ActivePaths[j+1], fs.ActivePaths[j]
			}
		}
	}
}

// calculatePathScore computes a simple score for a path
func (fs *FlowState) calculatePathScore(pathID PathID) float64 {
	ps, exists := fs.Paths[pathID]
	if !exists || ps.State == PathFailed {
		return 0
	}

	if ps.RTT == 0 {
		return 0
	}

	return ps.Bandwidth / float64(ps.RTT.Microseconds()) * (1.0 - ps.Loss)
}

// GetCoupledCwnd returns the coupled congestion window for a path
func (fs *FlowState) GetCoupledCwnd(pathID PathID) float64 {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	ps, exists := fs.Paths[pathID]
	if !exists {
		return 0
	}

	bbrCwnd := ps.BBR.GetCwnd()

	// Sum all BBR cwnds
	totalBBRCwnd := 0.0
	for _, p := range fs.Paths {
		if p.State != PathFailed {
			totalBBRCwnd += p.BBR.GetCwnd()
		}
	}

	// Max cwnd
	maxCwnd := 0.0
	for _, p := range fs.Paths {
		if p.State != PathFailed {
			cwnd := p.BBR.GetCwnd()
			if cwnd > maxCwnd {
				maxCwnd = cwnd
			}
		}
	}

	if totalBBRCwnd == 0 {
		return bbrCwnd
	}

	// Coupling factor (RFC 6356 - MPTCP)
	alpha := maxCwnd / totalBBRCwnd
	if alpha > 1.0 {
		alpha = 1.0
	}

	return bbrCwnd * alpha
}

// MonitorPathHealth monitors path health and triggers failover
func (fs *FlowState) MonitorPathHealth() {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	now := time.Now()

	for pathID, ps := range fs.Paths {
		// Check for consecutive losses
		if ps.ConsecutiveLosses >= 5 {
			ps.State = PathFailed
			fs.removeFromActivePaths(pathID)
			fs.failoverToBackupPath()
			continue
		}

		// Check for timeout (no ACK in 3×RTO)
		if now.Sub(ps.LastAckTime) > 3*fs.RTO {
			ps.State = PathFailed
			fs.removeFromActivePaths(pathID)
			fs.failoverToBackupPath()
			continue
		}

		// Check for RTT spike (indicates congestion or routing issue)
		if ps.RTTMin > 0 && ps.RTT > 5*ps.RTTMin {
			ps.State = PathDegraded
		}
	}
}

// removeFromActivePaths removes a path from active paths
func (fs *FlowState) removeFromActivePaths(pathID PathID) {
	for i, ap := range fs.ActivePaths {
		if ap == pathID {
			fs.ActivePaths = append(fs.ActivePaths[:i], fs.ActivePaths[i+1:]...)
			break
		}
	}
}

// failoverToBackupPath activates a backup path
func (fs *FlowState) failoverToBackupPath() {
	// Find a healthy path not currently active
	for pathID, ps := range fs.Paths {
		if ps.State == PathHealthy && !fs.isActivePath(pathID) {
			// Activate this path
			fs.ActivePaths = append(fs.ActivePaths, pathID)
			fs.sortActivePaths()

			// Retransmit unacked chunks on new path
			fs.retransmitUnackedChunks(pathID)
			return
		}
	}
}

// isActivePath checks if a path is active
func (fs *FlowState) isActivePath(pathID PathID) bool {
	for _, ap := range fs.ActivePaths {
		if ap == pathID {
			return true
		}
	}
	return false
}

// retransmitUnackedChunks retransmits all unacked chunks on a new path
func (fs *FlowState) retransmitUnackedChunks(pathID PathID) {
	for seq := range fs.Unacked {
		chunk := fs.Unacked[seq]
		chunk.PathID = pathID
		chunk.LastSentTime = time.Now()
		chunk.RetransCount++

		if ps, exists := fs.Paths[pathID]; exists {
			ps.InFlight++
			ps.SendTime[seq] = chunk.LastSentTime
		}
	}
}

// GetStats returns flow statistics
func (fs *FlowState) GetStats() map[string]interface{} {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	return map[string]interface{}{
		"flow_id":        fs.FlowID,
		"exit_node_id":   fs.ExitNodeID,
		"role":           fs.Role,
		"active_paths":   len(fs.ActivePaths),
		"total_paths":    len(fs.Paths),
		"send_seq_next":  fs.SendSeqNext,
		"recv_seq_next":  fs.RecvSeqNext,
		"unacked_chunks": len(fs.Unacked),
		"bytes_sent":     fs.BytesSent,
		"bytes_recv":     fs.BytesRecv,
		"chunks_retrans": fs.ChunksRetrans,
		"chunks_lost":    fs.ChunksLost,
		"rto":            fs.RTO,
		"srtt":           fs.SRTT,
	}
}

// Helper function to derive chain keys (placeholder - use HKDF in production)
func deriveChainKey(masterKey [32]byte, context string) [32]byte {
	// In production, use HKDF:
	// return HKDF(masterKey, nil, []byte(context), 32)

	// Placeholder: XOR with context hash
	var chainKey [32]byte
	copy(chainKey[:], masterKey[:])
	// Simple derivation for now
	for i, b := range []byte(context) {
		if i < 32 {
			chainKey[i] ^= b
		}
	}
	return chainKey
}
