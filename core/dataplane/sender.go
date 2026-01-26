package dataplane

import (
	"errors"
	"fmt"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
)

var (
	ErrSendWindowFull   = errors.New("dataplane: send window full")
	ErrNoPathsAvailable = errors.New("dataplane: no paths available")
	ErrFlowClosed       = errors.New("dataplane: flow closed")
	ErrInvalidConfig    = errors.New("dataplane: invalid config")
	ErrBufferFull       = errors.New("dataplane: buffer full")
	ErrSeqOutOfWindow   = errors.New("dataplane: seq out of window")
	ErrDuplicate        = errors.New("dataplane: duplicate chunk")
)

// NewSenderState creates a new sender state instance
func NewSenderState(sendWindow uint32) *SenderState {
	return &SenderState{
		NextSeq:    0,
		Inflight:   make(map[uint64]*InflightChunk),
		RTO:        NewRTOEstimator(),
		SendWindow: sendWindow,
	}
}

// SendChunk enqueues a chunk for transmission
// Returns sequence number and error
func (s *SenderState) SendChunk(payload []byte, pathSet *PathSet) (uint64, uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check send window
	if uint32(len(s.Inflight)) >= s.SendWindow {
		return 0, 0, ErrSendWindowFull
	}

	// Assign sequence number
	seq := s.NextSeq
	s.NextSeq++

	// Select path
	pathID := pathSet.SelectPath(seq)
	if pathID == 0 && len(pathSet.ActivePaths) == 0 {
		return 0, 0, ErrNoPathsAvailable
	}

	// Create inflight entry
	chunk := &InflightChunk{
		Seq:    seq,
		PathID: pathID,
		SentAt: time.Now(),
		Bytes:  len(payload),
	}
	s.Inflight[seq] = chunk

	return seq, pathID, nil
}

// ProcessAck handles incoming ACK
func (s *SenderState) ProcessAck(ack *proto.Ack) ([]uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var ackedSeqs []uint64

	// Process cumulative ACK
	for seq, inflight := range s.Inflight {
		if seq <= ack.CumulativeAck {
			// ACKed
			rtt := time.Since(inflight.SentAt)

			// Update RTO estimator (only for non-retransmitted chunks)
			if !inflight.Retransmitted {
				s.RTO.Update(rtt)
			}

			delete(s.Inflight, seq)
			ackedSeqs = append(ackedSeqs, seq)
		}
	}

	// Process SACK ranges
	for _, sackRange := range ack.SackRanges {
		for seq := sackRange.Start; seq <= sackRange.End; seq++ {
			if inflight, exists := s.Inflight[seq]; exists {
				rtt := time.Since(inflight.SentAt)

				// Update RTO estimator (only for non-retransmitted chunks)
				if !inflight.Retransmitted {
					s.RTO.Update(rtt)
				}

				delete(s.Inflight, seq)
				ackedSeqs = append(ackedSeqs, seq)
			}
		}
	}

	// Update send window
	s.SendWindow = ack.RecvWindowChunks

	return ackedSeqs, nil
}

// CheckRetransmit identifies chunks that need retransmission (RTO)
func (s *SenderState) CheckRetransmit(now time.Time) []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	var retransmit []uint64
	rto := s.RTO.Get()

	for seq, chunk := range s.Inflight {
		if now.Sub(chunk.SentAt) > rto {
			retransmit = append(retransmit, seq)
		}
	}

	return retransmit
}

// MarkRetransmitted marks a chunk as retransmitted
func (s *SenderState) MarkRetransmitted(seq uint64, pathID uint32, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	chunk, exists := s.Inflight[seq]
	if !exists {
		return fmt.Errorf("chunk %d not in inflight map", seq)
	}

	chunk.Retransmitted = true
	chunk.RetransmitCount++
	chunk.PathID = pathID
	chunk.SentAt = now

	return nil
}

// GetInflightCount returns number of inflight chunks
func (s *SenderState) GetInflightCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.Inflight)
}

// GetInflightBytes returns total bytes in inflight
func (s *SenderState) GetInflightBytes() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	total := 0
	for _, chunk := range s.Inflight {
		total += chunk.Bytes
	}

	return total
}

// GetNextSeq returns the next sequence number to be assigned
func (s *SenderState) GetNextSeq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.NextSeq
}

// GetSendWindow returns current send window size
func (s *SenderState) GetSendWindow() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.SendWindow
}

// UpdateSendWindow updates the send window size
func (s *SenderState) UpdateSendWindow(window uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.SendWindow = window
}

// GetInflightChunk returns inflight chunk by sequence number
func (s *SenderState) GetInflightChunk(seq uint64) (*InflightChunk, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	chunk, exists := s.Inflight[seq]
	if !exists {
		return nil, false
	}

	// Return copy to avoid mutation
	chunkCopy := *chunk
	return &chunkCopy, true
}

// RemoveInflightChunk removes a chunk from inflight map
func (s *SenderState) RemoveInflightChunk(seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.Inflight, seq)
}

// HasInflightChunks returns true if there are any inflight chunks
func (s *SenderState) HasInflightChunks() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.Inflight) > 0
}

// GetOldestInflightSeq returns the sequence number of the oldest inflight chunk
func (s *SenderState) GetOldestInflightSeq() (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.Inflight) == 0 {
		return 0, false
	}

	var oldest uint64 = ^uint64(0) // MaxUint64
	for seq := range s.Inflight {
		if seq < oldest {
			oldest = seq
		}
	}

	return oldest, true
}

// GetInflightSeqs returns all inflight sequence numbers
func (s *SenderState) GetInflightSeqs() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	seqs := make([]uint64, 0, len(s.Inflight))
	for seq := range s.Inflight {
		seqs = append(seqs, seq)
	}

	return seqs
}

// ClearInflight removes all inflight chunks (use with caution)
func (s *SenderState) ClearInflight() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Inflight = make(map[uint64]*InflightChunk)
}

// Stats returns sender statistics
type SenderStats struct {
	NextSeq        uint64
	InflightCount  int
	InflightBytes  int
	SendWindow     uint32
	CurrentRTO     time.Duration
	RetransmitCount int
}

// GetStats returns current sender statistics
func (s *SenderState) GetStats() SenderStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := SenderStats{
		NextSeq:       s.NextSeq,
		InflightCount: len(s.Inflight),
		SendWindow:    s.SendWindow,
		CurrentRTO:    s.RTO.Get(),
	}

	// Calculate total inflight bytes and retransmit count
	for _, chunk := range s.Inflight {
		stats.InflightBytes += chunk.Bytes
		if chunk.RetransmitCount > 0 {
			stats.RetransmitCount++
		}
	}

	return stats
}
