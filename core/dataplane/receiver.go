package dataplane

import (
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

// DeliveredChunk represents a chunk delivered to the application
type DeliveredChunk struct {
	Seq     uint64
	Payload []byte
	Size    int
}

// Direction represents flow direction
type Direction int

const (
	DirectionUplink   Direction = iota // Client -> Exit
	DirectionDownlink                  // Exit -> Client
)

// FlowReceiver manages receiver-side state for a flow
type FlowReceiver struct {
	flowID    FlowID
	direction Direction

	reassembly *ReassemblyBuffer
	replay     *ReplayWindow
	ackGen     *AckGenerator

	ecnMarks uint32 // Cumulative ECN marks counter

	cfg ReceiverConfig

	mu sync.Mutex
}

// NewFlowReceiver creates a new flow receiver
func NewFlowReceiver(flowID FlowID, direction Direction, initialSeq uint64, cfg ReceiverConfig) *FlowReceiver {
	return &FlowReceiver{
		flowID:     flowID,
		direction:  direction,
		reassembly: NewReassemblyBuffer(cfg, initialSeq),
		replay:     NewReplayWindow(cfg.ReplayWindowSize, initialSeq),
		ackGen:     NewAckGenerator(flowID, cfg),
		ecnMarks:   0,
		cfg:        cfg,
	}
}

// OnChunk processes an incoming chunk
// Returns: (delivered chunks, ACK to send, error)
func (fr *FlowReceiver) OnChunk(seq uint64, payload []byte, isRetransmit bool, hasECN bool) ([]*DeliveredChunk, *proto.Ack, error) {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	// Check replay window
	accept, reason := fr.replay.Check(seq)
	if !accept {
		// Silently drop old packets (seq < nextExpected)
		if reason == "too_old" || seq < fr.reassembly.GetNextExpected() {
			return nil, nil, nil
		}
		// Return error for duplicates within window
		if reason == "duplicate" {
			return nil, nil, ErrDuplicate
		}
		return nil, nil, nil
	}

	// Track ECN marks
	if hasECN {
		fr.ecnMarks++
	}

	// Insert into reassembly buffer
	meta := &ChunkMeta{
		Seq:          seq,
		ReceivedAt:   time.Now(),
		Size:         len(payload),
		IsRetransmit: isRetransmit,
		Payload:      payload,
	}

	accepted, err := fr.reassembly.Insert(meta)
	if err != nil {
		return nil, nil, err
	}

	if !accepted {
		return nil, nil, nil
	}

	// Try to deliver contiguous chunks
	deliveredMeta := fr.reassembly.PopContiguous()
	delivered := make([]*DeliveredChunk, len(deliveredMeta))
	for i, m := range deliveredMeta {
		delivered[i] = &DeliveredChunk{
			Seq:     m.Seq,
			Payload: m.Payload,
			Size:    m.Size,
		}
	}

	// Determine if we should send ACK
	hasGap := fr.reassembly.HasGap()
	bufferPressure := fr.reassembly.GetBufferPressure()
	deliveredCount := len(delivered)

	shouldAck, _ := fr.ackGen.ShouldSendImmediateAck(hasGap, isRetransmit, bufferPressure, deliveredCount)

	var ack *proto.Ack
	if shouldAck {
		ack = fr.generateAck()
	}

	return delivered, ack, nil
}

// MaybeAck checks if an ACK should be sent due to timeout
// Returns ACK or nil
func (fr *FlowReceiver) MaybeAck() *proto.Ack {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	if fr.ackGen.ShouldAckOnTimeout() {
		return fr.generateAck()
	}

	return nil
}

// generateAck creates an ACK message
// Must be called with lock held
func (fr *FlowReceiver) generateAck() *proto.Ack {
	// Cumulative ACK is nextExpected - 1
	nextExpected := fr.reassembly.GetNextExpected()
	cumulativeAck := nextExpected
	if nextExpected > 0 {
		cumulativeAck = nextExpected - 1
	}

	// Get SACK ranges
	sackRanges := fr.reassembly.GetSackRanges(fr.cfg.SackMaxRanges)

	// Compute receive window (remaining buffer capacity)
	bufferedCount := uint32(fr.reassembly.GetBufferedCount())
	recvWindow := fr.cfg.MaxBufferedChunks - bufferedCount
	if recvWindow < 0 {
		recvWindow = 0
	}

	// Generate ACK
	return fr.ackGen.GenerateAck(cumulativeAck, sackRanges, recvWindow, fr.ecnMarks)
}

// GetNextExpected returns the next expected sequence number
func (fr *FlowReceiver) GetNextExpected() uint64 {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.reassembly.GetNextExpected()
}

// GetHighestSeen returns the highest sequence number seen
func (fr *FlowReceiver) GetHighestSeen() uint64 {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.reassembly.GetHighestSeen()
}

// GetBufferedCount returns number of buffered chunks
func (fr *FlowReceiver) GetBufferedCount() int {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.reassembly.GetBufferedCount()
}

// GetBufferPressure returns buffer utilization (0.0 - 1.0)
func (fr *FlowReceiver) GetBufferPressure() float64 {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.reassembly.GetBufferPressure()
}

// GetECNMarks returns cumulative ECN marks counter
func (fr *FlowReceiver) GetECNMarks() uint32 {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.ecnMarks
}

// Stats returns receiver statistics
type ReceiverStats struct {
	NextExpected   uint64
	HighestSeen    uint64
	BufferedCount  int
	BufferPressure float64
	ECNMarks       uint32
	ReplayBase     uint64
}

// GetStats returns current receiver statistics
func (fr *FlowReceiver) GetStats() ReceiverStats {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	return ReceiverStats{
		NextExpected:   fr.reassembly.GetNextExpected(),
		HighestSeen:    fr.reassembly.GetHighestSeen(),
		BufferedCount:  fr.reassembly.GetBufferedCount(),
		BufferPressure: fr.reassembly.GetBufferPressure(),
		ECNMarks:       fr.ecnMarks,
		ReplayBase:     fr.replay.GetWindowBase(),
	}
}
