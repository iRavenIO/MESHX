package dataplane

import (
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

// AckGenerator manages ACK generation with delayed ACK logic
type AckGenerator struct {
	flowID       FlowID
	lastAckTime  time.Time
	lastAckSeq   uint64
	chunksSinceAck uint32
	dupAckCount  map[uint64]int // Track duplicate ACKs per missing seq
	firstAckSent bool           // Track if any ACK has been sent
	cfg          ReceiverConfig

	mu sync.Mutex
}

// NewAckGenerator creates a new ACK generator
func NewAckGenerator(flowID FlowID, cfg ReceiverConfig) *AckGenerator {
	return &AckGenerator{
		flowID:         flowID,
		lastAckTime:    time.Now(),
		lastAckSeq:     0,
		chunksSinceAck: 0,
		dupAckCount:    make(map[uint64]int),
		firstAckSent:   false,
		cfg:            cfg,
	}
}

// ShouldSendImmediateAck determines if an ACK should be sent immediately
// Returns (shouldSend bool, reason string)
func (ag *AckGenerator) ShouldSendImmediateAck(
	hasGap bool,
	isRetransmit bool,
	bufferPressure float64,
	deliveredCount int,
) (bool, string) {
	ag.mu.Lock()
	defer ag.mu.Unlock()

	// Immediate ACK triggers
	if ag.cfg.AckImmediateOnGap && hasGap {
		return true, "gap_detected"
	}

	if ag.cfg.AckImmediateOnRetransmit && isRetransmit {
		return true, "retransmit_received"
	}

	if ag.cfg.AckImmediateOnBufferPressure && bufferPressure >= ag.cfg.BufferPressureThreshold {
		return true, "buffer_pressure"
	}

	// Large burst delivery
	if deliveredCount >= 32 {
		return true, "large_burst"
	}

	// Delayed ACK ratio reached
	ag.chunksSinceAck++
	if ag.chunksSinceAck >= ag.cfg.DelayedAckRatio {
		return true, "delayed_ack_ratio"
	}

	// Check timeout
	if time.Since(ag.lastAckTime) >= ag.cfg.DelayedAckTimeout {
		return true, "delayed_ack_timeout"
	}

	return false, "delayed"
}

// GenerateAck creates an ACK message
func (ag *AckGenerator) GenerateAck(
	cumulativeAck uint64,
	sackRanges []*ReceivedInterval,
	recvWindow uint32,
	ecnMarks uint32,
) *proto.Ack {
	ag.mu.Lock()
	defer ag.mu.Unlock()

	// Convert SACK intervals to proto format
	protoSackRanges := make([]*proto.SackRange, 0, len(sackRanges))
	for _, interval := range sackRanges {
		// SACK ranges are inclusive [start, end]
		protoSackRanges = append(protoSackRanges, &proto.SackRange{
			Start: interval.Start,
			End:   interval.End,
		})
	}

	// Limit to configured max ranges
	if uint32(len(protoSackRanges)) > ag.cfg.SackMaxRanges {
		protoSackRanges = protoSackRanges[:ag.cfg.SackMaxRanges]
	}

	ack := &proto.Ack{
		Proto:            0x0002,
		FlowId:           ag.flowID[:],
		CumulativeAck:    cumulativeAck,
		SackRanges:       protoSackRanges,
		RecvWindowChunks: recvWindow,
		EcnMarks:         ecnMarks,
		Timestamp:        time.Now().UnixNano(),
	}

	// Track duplicate ACKs for fast retransmit detection
	// Check BEFORE updating lastAckSeq
	if cumulativeAck == ag.lastAckSeq {
		ag.dupAckCount[cumulativeAck]++
	} else {
		// Clear old dup ack counts
		ag.dupAckCount = make(map[uint64]int)
	}

	// Update state
	ag.lastAckTime = time.Now()
	ag.lastAckSeq = cumulativeAck
	ag.chunksSinceAck = 0
	ag.firstAckSent = true

	return ack
}

// GetDupAckCount returns the number of duplicate ACKs for a sequence
func (ag *AckGenerator) GetDupAckCount(seq uint64) int {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.dupAckCount[seq]
}

// ResetDelayedAckCounter resets the delayed ACK counter
func (ag *AckGenerator) ResetDelayedAckCounter() {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	ag.chunksSinceAck = 0
}

// GetLastAckTime returns the time of last ACK sent
func (ag *AckGenerator) GetLastAckTime() time.Time {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.lastAckTime
}

// GetLastAckSeq returns the last ACKed sequence number
func (ag *AckGenerator) GetLastAckSeq() uint64 {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.lastAckSeq
}

// GetChunksSinceAck returns number of chunks received since last ACK
func (ag *AckGenerator) GetChunksSinceAck() uint32 {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.chunksSinceAck
}

// HasSentAck returns true if at least one ACK has been sent
func (ag *AckGenerator) HasSentAck() bool {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.firstAckSent
}

// ShouldAckOnTimeout checks if ACK should be sent due to timeout
func (ag *AckGenerator) ShouldAckOnTimeout() bool {
	ag.mu.Lock()
	defer ag.mu.Unlock()

	if ag.chunksSinceAck == 0 {
		return false
	}

	return time.Since(ag.lastAckTime) >= ag.cfg.DelayedAckTimeout
}
