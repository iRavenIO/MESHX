package dataplane

import (
	"sort"
	"sync"
	"time"
)

// ChunkMeta stores metadata for a buffered chunk
type ChunkMeta struct {
	Seq           uint64
	ReceivedAt    time.Time
	Size          int
	IsRetransmit  bool
	Payload       []byte // Actual chunk payload
}

// ReceivedInterval represents a contiguous range of received sequences
type ReceivedInterval struct {
	Start uint64 // Inclusive
	End   uint64 // Inclusive
}

// ReassemblyBuffer manages out-of-order chunk reassembly with bounded memory
type ReassemblyBuffer struct {
	nextExpected uint64                  // Next contiguous seq needed
	highestSeen  uint64                  // Highest seq ever seen
	chunks       map[uint64]*ChunkMeta   // Buffered chunks
	intervals    []ReceivedInterval      // Sorted non-overlapping intervals
	totalBytes   uint64                  // Total buffered bytes
	cfg          ReceiverConfig

	mu sync.Mutex
}

// NewReassemblyBuffer creates a new reassembly buffer
func NewReassemblyBuffer(cfg ReceiverConfig, initialSeq uint64) *ReassemblyBuffer {
	// highestSeen starts at initialSeq-1, but handle underflow for initialSeq=0
	highestSeen := uint64(0)
	if initialSeq > 0 {
		highestSeen = initialSeq - 1
	}

	return &ReassemblyBuffer{
		nextExpected: initialSeq,
		highestSeen:  highestSeen,
		chunks:       make(map[uint64]*ChunkMeta),
		intervals:    make([]ReceivedInterval, 0, 16),
		totalBytes:   0,
		cfg:          cfg,
	}
}

// Insert adds a chunk to the reassembly buffer
// Returns: (accepted bool, error)
func (rb *ReassemblyBuffer) Insert(meta *ChunkMeta) (bool, error) {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	seq := meta.Seq

	// Check reorder window
	if seq > rb.nextExpected+rb.cfg.MaxReorderWindow {
		return false, ErrSeqOutOfWindow
	}

	// Check if already received
	if _, exists := rb.chunks[seq]; exists {
		return false, ErrDuplicate
	}

	// Check if already delivered (seq < nextExpected)
	if seq < rb.nextExpected {
		return false, nil // Silently drop old seq
	}

	// Enforce buffer limits
	if uint32(len(rb.chunks)) >= rb.cfg.MaxBufferedChunks {
		// Evict farthest-future chunk (highest seq)
		rb.evictFarthestFuture()
	}

	if rb.totalBytes+uint64(meta.Size) > rb.cfg.MaxBufferedBytes {
		// Evict farthest-future chunks until we have space
		for rb.totalBytes+uint64(meta.Size) > rb.cfg.MaxBufferedBytes && len(rb.chunks) > 0 {
			rb.evictFarthestFuture()
		}

		// If still no space, reject
		if rb.totalBytes+uint64(meta.Size) > rb.cfg.MaxBufferedBytes {
			return false, ErrBufferFull
		}
	}

	// Insert chunk
	rb.chunks[seq] = meta
	rb.totalBytes += uint64(meta.Size)

	// Update highest seen
	if seq > rb.highestSeen {
		rb.highestSeen = seq
	}

	// Update interval tracking
	rb.insertInterval(seq)

	return true, nil
}

// PopContiguous extracts and removes all contiguous chunks from nextExpected
// Returns delivered chunks in order and advances nextExpected
func (rb *ReassemblyBuffer) PopContiguous() []*ChunkMeta {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	var delivered []*ChunkMeta

	// Deliver contiguous chunks starting from nextExpected
	for {
		chunk, exists := rb.chunks[rb.nextExpected]
		if !exists {
			break
		}

		delivered = append(delivered, chunk)
		delete(rb.chunks, rb.nextExpected)
		rb.totalBytes -= uint64(chunk.Size)
		rb.nextExpected++
	}

	// Update intervals after delivery
	if len(delivered) > 0 {
		rb.cleanupIntervals()
	}

	return delivered
}

// GetSackRanges computes SACK ranges for received-but-not-contiguous chunks
// Returns up to maxRanges intervals above nextExpected
func (rb *ReassemblyBuffer) GetSackRanges(maxRanges uint32) []*ReceivedInterval {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	var ranges []*ReceivedInterval

	// Find intervals above nextExpected
	for i := range rb.intervals {
		if rb.intervals[i].Start >= rb.nextExpected {
			// Copy interval
			rangeCopy := rb.intervals[i]
			ranges = append(ranges, &rangeCopy)

			if uint32(len(ranges)) >= maxRanges {
				break
			}
		}
	}

	return ranges
}

// GetNextExpected returns the next expected sequence number
func (rb *ReassemblyBuffer) GetNextExpected() uint64 {
	rb.mu.Lock()
	defer rb.mu.Unlock()
	return rb.nextExpected
}

// GetHighestSeen returns the highest sequence number seen
func (rb *ReassemblyBuffer) GetHighestSeen() uint64 {
	rb.mu.Lock()
	defer rb.mu.Unlock()
	return rb.highestSeen
}

// GetBufferPressure returns buffer utilization (0.0 - 1.0)
func (rb *ReassemblyBuffer) GetBufferPressure() float64 {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	chunkPressure := float64(len(rb.chunks)) / float64(rb.cfg.MaxBufferedChunks)
	bytePressure := float64(rb.totalBytes) / float64(rb.cfg.MaxBufferedBytes)

	// Return max of both pressures
	if chunkPressure > bytePressure {
		return chunkPressure
	}
	return bytePressure
}

// GetBufferedCount returns number of buffered chunks
func (rb *ReassemblyBuffer) GetBufferedCount() int {
	rb.mu.Lock()
	defer rb.mu.Unlock()
	return len(rb.chunks)
}

// HasGap returns true if there's a gap at nextExpected
func (rb *ReassemblyBuffer) HasGap() bool {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	// Gap exists if we have buffered chunks but nextExpected is not buffered
	if len(rb.chunks) == 0 {
		return false
	}

	_, exists := rb.chunks[rb.nextExpected]
	return !exists && rb.highestSeen >= rb.nextExpected
}

// insertInterval adds a sequence to the interval tracking
// Maintains sorted, non-overlapping intervals
func (rb *ReassemblyBuffer) insertInterval(seq uint64) {
	// Find insertion point and check for merges
	merged := false

	for i := 0; i < len(rb.intervals); i++ {
		interval := &rb.intervals[i]

		// Check if seq extends this interval
		if seq == interval.End+1 {
			interval.End = seq
			merged = true

			// Check if we can merge with next interval
			if i+1 < len(rb.intervals) && interval.End+1 == rb.intervals[i+1].Start {
				interval.End = rb.intervals[i+1].End
				rb.intervals = append(rb.intervals[:i+1], rb.intervals[i+2:]...)
			}
			break
		} else if seq+1 == interval.Start {
			interval.Start = seq
			merged = true

			// Check if we can merge with previous interval
			if i > 0 && rb.intervals[i-1].End+1 == interval.Start {
				rb.intervals[i-1].End = interval.End
				rb.intervals = append(rb.intervals[:i], rb.intervals[i+1:]...)
			}
			break
		} else if seq >= interval.Start && seq <= interval.End {
			// Already in this interval
			merged = true
			break
		}
	}

	// If not merged, insert new interval
	if !merged {
		newInterval := ReceivedInterval{Start: seq, End: seq}
		rb.intervals = append(rb.intervals, newInterval)

		// Sort intervals by start
		sort.Slice(rb.intervals, func(i, j int) bool {
			return rb.intervals[i].Start < rb.intervals[j].Start
		})
	}
}

// cleanupIntervals removes intervals below nextExpected
func (rb *ReassemblyBuffer) cleanupIntervals() {
	// Remove intervals fully below nextExpected
	i := 0
	for i < len(rb.intervals) {
		if rb.intervals[i].End < rb.nextExpected {
			rb.intervals = append(rb.intervals[:i], rb.intervals[i+1:]...)
		} else {
			// Trim interval if it starts below nextExpected
			if rb.intervals[i].Start < rb.nextExpected {
				rb.intervals[i].Start = rb.nextExpected
			}
			i++
		}
	}
}

// evictFarthestFuture removes the chunk with highest seq (farthest in future)
func (rb *ReassemblyBuffer) evictFarthestFuture() {
	if len(rb.chunks) == 0 {
		return
	}

	// Find highest seq
	var maxSeq uint64
	first := true
	for seq := range rb.chunks {
		if first || seq > maxSeq {
			maxSeq = seq
			first = false
		}
	}

	// Remove chunk
	chunk := rb.chunks[maxSeq]
	delete(rb.chunks, maxSeq)
	rb.totalBytes -= uint64(chunk.Size)

	// Update intervals (remove maxSeq from tracking)
	rb.removeFromIntervals(maxSeq)
}

// removeFromIntervals removes a sequence from interval tracking
func (rb *ReassemblyBuffer) removeFromIntervals(seq uint64) {
	for i := 0; i < len(rb.intervals); i++ {
		interval := &rb.intervals[i]

		if seq >= interval.Start && seq <= interval.End {
			if seq == interval.Start && seq == interval.End {
				// Remove entire interval
				rb.intervals = append(rb.intervals[:i], rb.intervals[i+1:]...)
			} else if seq == interval.Start {
				// Trim from start
				interval.Start++
			} else if seq == interval.End {
				// Trim from end
				interval.End--
			} else {
				// Split interval
				newInterval := ReceivedInterval{Start: seq + 1, End: interval.End}
				interval.End = seq - 1
				rb.intervals = append(rb.intervals[:i+1], append([]ReceivedInterval{newInterval}, rb.intervals[i+1:]...)...)
			}
			break
		}
	}
}
