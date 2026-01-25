package dataplane

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrOutOfOrder      = errors.New("out of order chunk")
	ErrDuplicateChunk  = errors.New("duplicate chunk")
	ErrBufferFull      = errors.New("reassembly buffer full")
)

// SackRange represents a selective acknowledgment range (backward compatible name)
type SackRange struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// SACKRange is an alias for SackRange (Phase 2 naming)
type SACKRange = SackRange

// Ack represents an acknowledgment message
type Ack struct {
	Proto          uint32      `json:"proto"`           // Protocol magic (0x4d455348)
	FlowID         [16]byte    `json:"flow_id"`         // Flow identifier (updated from FlowID type)
	CumulativeAck  uint64      `json:"cumulative_ack"`  // All chunks up to this seq are received
	SACKRanges     []SackRange `json:"sack_ranges"`     // Selective acknowledgments
	RecvWindow     uint64      `json:"recv_window"`     // Current receive window size (changed from int)
	ECNMarks       uint32      `json:"ecn_marks"`       // Count of ECN-marked chunks since last ACK
	Timestamp      time.Time   `json:"timestamp"`       // Timestamp of ACK generation
}

// Reassembler handles out-of-order chunk reassembly at the exit node
type Reassembler struct {
	mu sync.RWMutex

	flowID          FlowID
	recvBuffer      map[uint64][]byte // seq -> payload
	cumulativeAck   uint64
	sackRanges      []SackRange
	maxBufferChunks int

	// Statistics
	chunksReceived  uint64
	chunksDelivered uint64
	duplicates      uint64
}

// NewReassembler creates a new reassembler
func NewReassembler(flowID FlowID, maxBufferChunks int) *Reassembler {
	return &Reassembler{
		flowID:          flowID,
		recvBuffer:      make(map[uint64][]byte),
		cumulativeAck:   0,
		sackRanges:      []SackRange{},
		maxBufferChunks: maxBufferChunks,
	}
}

// ProcessChunk processes an incoming chunk
func (r *Reassembler) ProcessChunk(seq uint64, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check for duplicate
	if seq < r.cumulativeAck {
		r.duplicates++
		return ErrDuplicateChunk
	}

	if _, exists := r.recvBuffer[seq]; exists {
		r.duplicates++
		return ErrDuplicateChunk
	}

	// Check buffer size
	if len(r.recvBuffer) >= r.maxBufferChunks {
		return ErrBufferFull
	}

	// Store in buffer
	r.recvBuffer[seq] = payload
	r.chunksReceived++

	// Try to advance cumulative ack
	r.advanceCumulativeAck()

	// Update SACK ranges
	r.updateSACKRanges()

	return nil
}

// advanceCumulativeAck advances the cumulative ack if possible
func (r *Reassembler) advanceCumulativeAck() {
	for {
		nextSeq := r.cumulativeAck
		if _, exists := r.recvBuffer[nextSeq]; !exists {
			break
		}

		delete(r.recvBuffer, nextSeq)
		r.cumulativeAck++
		r.chunksDelivered++
	}
}

// updateSACKRanges updates the SACK ranges based on received chunks
func (r *Reassembler) updateSACKRanges() {
	// Collect all received sequence numbers
	seqs := make([]uint64, 0, len(r.recvBuffer))
	for seq := range r.recvBuffer {
		if seq > r.cumulativeAck {
			seqs = append(seqs, seq)
		}
	}

	if len(seqs) == 0 {
		r.sackRanges = []SackRange{}
		return
	}

	sort.Slice(seqs, func(i, j int) bool {
		return seqs[i] < seqs[j]
	})

	// Build SACK ranges
	ranges := []SackRange{}
	start := seqs[0]
	end := seqs[0]

	for i := 1; i < len(seqs); i++ {
		if seqs[i] == end+1 {
			end = seqs[i]
		} else {
			ranges = append(ranges, SackRange{Start: start, End: end})
			start = seqs[i]
			end = seqs[i]
		}
	}
	ranges = append(ranges, SackRange{Start: start, End: end})

	r.sackRanges = ranges
}

// GenerateAck generates an acknowledgment
func (r *Reassembler) GenerateAck() *Ack {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Convert FlowID to [16]byte
	var flowIDBytes [16]byte
	copy(flowIDBytes[:], r.flowID[:])

	return &Ack{
		Proto:         0x4d455348, // 'MESH'
		FlowID:        flowIDBytes,
		CumulativeAck: r.cumulativeAck,
		SACKRanges:    append([]SackRange{}, r.sackRanges...), // Copy
		RecvWindow:    uint64(r.maxBufferChunks - len(r.recvBuffer)),
		ECNMarks:      0, // TODO: Track ECN marks
		Timestamp:     time.Now(),
	}
}

// GetCumulativeAck returns the current cumulative ack
func (r *Reassembler) GetCumulativeAck() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cumulativeAck
}

// GetStats returns reassembly statistics
func (r *Reassembler) GetStats() (received, delivered, duplicates uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.chunksReceived, r.chunksDelivered, r.duplicates
}

// GetBufferSize returns the current buffer size
func (r *Reassembler) GetBufferSize() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.recvBuffer)
}

// Reset resets the reassembler
func (r *Reassembler) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.recvBuffer = make(map[uint64][]byte)
	r.cumulativeAck = 0
	r.sackRanges = []SackRange{}
}
