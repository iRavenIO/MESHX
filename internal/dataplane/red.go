package dataplane

import (
	"math"
	"math/rand"
	"sync"
)

const (
	// RED parameters
	REDMinThreshold = 10   // Minimum queue threshold (chunks)
	REDMaxThreshold = 50   // Maximum queue threshold (chunks)
	REDMaxP         = 0.1  // Maximum drop probability
	REDWq           = 0.002 // Queue weight for EWMA

	// ECN flag
	ECNMark = 0x01
)

// REDQueue implements Random Early Detection with ECN marking
type REDQueue struct {
	mu sync.RWMutex

	queue      []*Chunk
	maxSize    int
	avgQueue   float64 // Average queue size (EWMA)

	// RED parameters
	minTh   int
	maxTh   int
	maxP    float64
	wq      float64

	// Statistics
	enqueued uint64
	dropped  uint64
	marked   uint64
}

// NewREDQueue creates a new RED queue
func NewREDQueue(maxSize int) *REDQueue {
	return &REDQueue{
		queue:   make([]*Chunk, 0, maxSize),
		maxSize: maxSize,
		minTh:   REDMinThreshold,
		maxTh:   REDMaxThreshold,
		maxP:    REDMaxP,
		wq:      REDWq,
	}
}

// Enqueue adds a chunk to the queue
func (rq *REDQueue) Enqueue(chunk *Chunk) error {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	// Update average queue size
	qlen := float64(len(rq.queue))
	rq.avgQueue = (1-rq.wq)*rq.avgQueue + rq.wq*qlen

	// Check if queue is full
	if len(rq.queue) >= rq.maxSize {
		rq.dropped++
		return ErrQueueFull
	}

	// RED algorithm
	if rq.avgQueue < float64(rq.minTh) {
		// Below min threshold: enqueue without marking
		rq.queue = append(rq.queue, chunk)
		rq.enqueued++
		return nil
	}

	if rq.avgQueue >= float64(rq.maxTh) {
		// Above max threshold: drop
		rq.dropped++
		return ErrQueueFull
	}

	// Between min and max: probabilistic marking/dropping
	pb := rq.calculateDropProbability()

	if rand.Float64() < pb {
		// Mark with ECN if possible, otherwise drop
		if rq.canMarkECN(chunk) {
			rq.markECN(chunk)
			rq.queue = append(rq.queue, chunk)
			rq.marked++
			rq.enqueued++
		} else {
			rq.dropped++
			return ErrQueueFull
		}
	} else {
		// Enqueue normally
		rq.queue = append(rq.queue, chunk)
		rq.enqueued++
	}

	return nil
}

// Dequeue removes and returns the next chunk
func (rq *REDQueue) Dequeue() (*Chunk, bool) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	if len(rq.queue) == 0 {
		return nil, false
	}

	chunk := rq.queue[0]
	rq.queue = rq.queue[1:]

	return chunk, true
}

// calculateDropProbability computes the drop probability
func (rq *REDQueue) calculateDropProbability() float64 {
	// pb = maxP * (avg - minTh) / (maxTh - minTh)
	numerator := rq.avgQueue - float64(rq.minTh)
	denominator := float64(rq.maxTh - rq.minTh)

	if denominator == 0 {
		return 0
	}

	pb := rq.maxP * (numerator / denominator)

	// Ensure in range [0, maxP]
	if pb < 0 {
		pb = 0
	}
	if pb > rq.maxP {
		pb = rq.maxP
	}

	return pb
}

// canMarkECN checks if the chunk can be marked with ECN
func (rq *REDQueue) canMarkECN(chunk *Chunk) bool {
	// In a real implementation, would check if the flow supports ECN
	// For now, assume all flows support ECN
	return true
}

// markECN marks a chunk with ECN
func (rq *REDQueue) markECN(chunk *Chunk) {
	// In a real implementation, would set ECN bit in hop header
	// This is a simplified version
	if len(chunk.HopHeaderCiphertext) > 0 {
		// Note: In production, would decrypt, modify, re-encrypt
		// For now, just track that it was marked
	}
}

// Size returns the current queue size
func (rq *REDQueue) Size() int {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return len(rq.queue)
}

// AvgSize returns the average queue size
func (rq *REDQueue) AvgSize() float64 {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.avgQueue
}

// GetStats returns queue statistics
func (rq *REDQueue) GetStats() (enqueued, dropped, marked uint64) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.enqueued, rq.dropped, rq.marked
}

// SetParameters sets RED parameters
func (rq *REDQueue) SetParameters(minTh, maxTh int, maxP, wq float64) {
	rq.mu.Lock()
	defer rq.mu.Unlock()

	rq.minTh = minTh
	rq.maxTh = maxTh
	rq.maxP = maxP
	rq.wq = wq
}

// GetParameters returns RED parameters
func (rq *REDQueue) GetParameters() (minTh, maxTh int, maxP, wq float64) {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	return rq.minTh, rq.maxTh, rq.maxP, rq.wq
}

// Clear clears the queue
func (rq *REDQueue) Clear() {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.queue = make([]*Chunk, 0, rq.maxSize)
	rq.avgQueue = 0
}

// GetDropProbability returns the current drop probability
func (rq *REDQueue) GetDropProbability() float64 {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	if rq.avgQueue < float64(rq.minTh) {
		return 0
	}

	if rq.avgQueue >= float64(rq.maxTh) {
		return 1.0
	}

	return rq.calculateDropProbability()
}

// GetUtilization returns queue utilization (0.0 to 1.0)
func (rq *REDQueue) GetUtilization() float64 {
	rq.mu.RLock()
	defer rq.mu.RUnlock()

	if rq.maxSize == 0 {
		return 0
	}

	return float64(len(rq.queue)) / float64(rq.maxSize)
}

// AdaptiveREDQueue implements Adaptive RED (ARED)
type AdaptiveREDQueue struct {
	*REDQueue

	targetAvg float64 // Target average queue size
	alpha     float64 // Adaptation rate
	beta      float64 // Adaptation rate
	interval  int     // Update interval (enqueues)
	count     int     // Enqueue counter
}

// NewAdaptiveREDQueue creates a new adaptive RED queue
func NewAdaptiveREDQueue(maxSize int) *AdaptiveREDQueue {
	return &AdaptiveREDQueue{
		REDQueue:  NewREDQueue(maxSize),
		targetAvg: float64(REDMinThreshold+REDMaxThreshold) / 2.0,
		alpha:     0.01,
		beta:      0.9,
		interval:  500,
	}
}

// Enqueue with adaptive maxP
func (arq *AdaptiveREDQueue) Enqueue(chunk *Chunk) error {
	err := arq.REDQueue.Enqueue(chunk)

	arq.mu.Lock()
	arq.count++

	// Adapt maxP periodically
	if arq.count >= arq.interval {
		arq.adaptMaxP()
		arq.count = 0
	}
	arq.mu.Unlock()

	return err
}

// adaptMaxP adapts the maximum drop probability
func (arq *AdaptiveREDQueue) adaptMaxP() {
	if arq.avgQueue > arq.targetAvg {
		// Increase maxP
		arq.maxP = math.Min(arq.maxP*(1+arq.alpha), 0.5)
	} else {
		// Decrease maxP
		arq.maxP = math.Max(arq.maxP*arq.beta, 0.01)
	}
}
