package dataplane

import (
	"sync"
	"time"
)

const (
	InitialRTO     = 1 * time.Second
	MinRTO         = 200 * time.Millisecond
	MaxRTO         = 60 * time.Second
	RTOBackoffRate = 2.0
)

// RetransmitEntry represents a chunk awaiting acknowledgment
type RetransmitEntry struct {
	Seq           uint64
	Chunk         *Chunk
	FirstSent     time.Time
	LastSent      time.Time
	RetransmitCount int
	RTO           time.Duration
}

// RetransmitQueue manages retransmission of unacknowledged chunks
type RetransmitQueue struct {
	mu sync.RWMutex

	flowID      FlowID
	entries     map[uint64]*RetransmitEntry
	rto         time.Duration
	maxRetries  int

	// RTT estimation (simplified)
	srtt time.Duration // Smoothed RTT
	rttvar time.Duration // RTT variation

	// Statistics
	retransmits uint64
	timeouts    uint64
}

// NewRetransmitQueue creates a new retransmit queue
func NewRetransmitQueue(flowID FlowID, maxRetries int) *RetransmitQueue {
	return &RetransmitQueue{
		flowID:     flowID,
		entries:    make(map[uint64]*RetransmitEntry),
		rto:        InitialRTO,
		maxRetries: maxRetries,
		srtt:       1 * time.Second,
		rttvar:     500 * time.Millisecond,
	}
}

// Add adds a chunk to the retransmit queue
func (rq *RetransmitQueue) Add(seq uint64, chunk *Chunk) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	now := time.Now()

	rq.entries[seq] = &RetransmitEntry{
		Seq:             seq,
		Chunk:           chunk,
		FirstSent:       now,
		LastSent:        now,
		RetransmitCount: 0,
		RTO:             rq.rto,
	}
}

// Acknowledge marks chunks as acknowledged and removes them
func (rq *RetransmitQueue) Acknowledge(ack *Ack) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	now := time.Now()

	// Remove cumulatively acked chunks
	for seq := range rq.entries {
		if seq < ack.CumulativeAck {
			// Calculate RTT sample
			entry := rq.entries[seq]
			rtt := now.Sub(entry.FirstSent)
			rq.updateRTT(rtt)

			delete(rq.entries, seq)
		}
	}

	// Remove selectively acked chunks
	for _, sackRange := range ack.SACKRanges {
		for seq := sackRange.Start; seq <= sackRange.End; seq++ {
			if entry, exists := rq.entries[seq]; exists {
				rtt := now.Sub(entry.FirstSent)
				rq.updateRTT(rtt)
				delete(rq.entries, seq)
			}
		}
	}
}

// updateRTT updates the RTT estimate
func (rq *RetransmitQueue) updateRTT(sample time.Duration) {
	if rq.srtt == 0 {
		rq.srtt = sample
		rq.rttvar = sample / 2
	} else {
		// RFC 6298 RTT estimation
		alpha := 0.125
		beta := 0.25

		delta := sample - rq.srtt
		if delta < 0 {
			delta = -delta
		}

		rq.rttvar = time.Duration(float64(rq.rttvar)*(1-beta) + float64(delta)*beta)
		rq.srtt = time.Duration(float64(rq.srtt)*(1-alpha) + float64(sample)*alpha)
	}

	// Update RTO
	rq.rto = rq.srtt + 4*rq.rttvar
	if rq.rto < MinRTO {
		rq.rto = MinRTO
	}
	if rq.rto > MaxRTO {
		rq.rto = MaxRTO
	}
}

// GetRetransmits returns chunks that need to be retransmitted
func (rq *RetransmitQueue) GetRetransmits() []*RetransmitEntry {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	now := time.Now()
	retransmits := []*RetransmitEntry{}

	for _, entry := range rq.entries {
		// Check if RTO has elapsed
		if now.Sub(entry.LastSent) >= entry.RTO {
			// Check max retries
			if entry.RetransmitCount >= rq.maxRetries {
				// Give up on this chunk
				rq.timeouts++
				delete(rq.entries, entry.Seq)
				continue
			}

			// Mark for retransmission
			entry.LastSent = now
			entry.RetransmitCount++
			entry.RTO = time.Duration(float64(entry.RTO) * RTOBackoffRate)
			if entry.RTO > MaxRTO {
				entry.RTO = MaxRTO
			}

			retransmits = append(retransmits, entry)
			rq.retransmits++
		}
	}

	return retransmits
}

// Size returns the number of unacknowledged chunks
func (rq *RetransmitQueue) Size() int {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return len(rq.entries)
}

// GetStats returns retransmission statistics
func (rq *RetransmitQueue) GetStats() (retransmits, timeouts uint64) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.retransmits, rq.timeouts
}

// GetRTO returns the current RTO
func (rq *RetransmitQueue) GetRTO() time.Duration {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.rto
}

// GetRTT returns the current smoothed RTT
func (rq *RetransmitQueue) GetRTT() time.Duration {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.srtt
}

// Clear removes all entries
func (rq *RetransmitQueue) Clear() {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.entries = make(map[uint64]*RetransmitEntry)
}
