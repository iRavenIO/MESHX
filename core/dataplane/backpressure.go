package dataplane

import (
	"sync"
	"time"
)

// BackpressureManager manages sender-receiver flow control
type BackpressureManager struct {
	// Receiver-advertised window
	advertisedWindowChunks uint32
	advertisedWindowBytes  uint64

	// Buffer pressure (0-100%)
	bufferPressurePercent float64

	// Backoff state
	pressureBackoffActive bool
	pressureBackoffUntil  time.Time
	normalPacingRate      float64
	backoffPacingRate     float64

	// Thresholds
	highPressureThreshold float64 // 80% default
	lowPressureThreshold  float64 // 50% default

	mu sync.Mutex
}

// NewBackpressureManager creates a new backpressure manager
func NewBackpressureManager(initialWindowChunks uint32) *BackpressureManager {
	return &BackpressureManager{
		advertisedWindowChunks: initialWindowChunks,
		advertisedWindowBytes:  uint64(initialWindowChunks) * 1400,
		bufferPressurePercent:  0,
		highPressureThreshold:  80.0,
		lowPressureThreshold:   50.0,
	}
}

// UpdateAdvertisedWindow updates receiver-advertised window
func (bpm *BackpressureManager) UpdateAdvertisedWindow(chunks uint32) {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	bpm.advertisedWindowChunks = chunks
	bpm.advertisedWindowBytes = uint64(chunks) * 1400
}

// UpdateBufferPressure updates receiver buffer pressure
func (bpm *BackpressureManager) UpdateBufferPressure(pressurePercent float64) {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	bpm.bufferPressurePercent = pressurePercent

	now := time.Now()

	// High pressure: activate backoff
	if pressurePercent >= bpm.highPressureThreshold && !bpm.pressureBackoffActive {
		bpm.pressureBackoffActive = true
		bpm.pressureBackoffUntil = now.Add(1 * time.Second)
		// Pacing rate will be reduced by 50% by caller
	}

	// Low pressure: deactivate backoff
	if pressurePercent < bpm.lowPressureThreshold && bpm.pressureBackoffActive {
		if now.After(bpm.pressureBackoffUntil) {
			bpm.pressureBackoffActive = false
		}
	}
}

// GetAdvertisedWindow returns advertised window (chunks)
func (bpm *BackpressureManager) GetAdvertisedWindow() uint32 {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	return bpm.advertisedWindowChunks
}

// GetAdvertisedWindowBytes returns advertised window (bytes)
func (bpm *BackpressureManager) GetAdvertisedWindowBytes() uint64 {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	return bpm.advertisedWindowBytes
}

// GetBufferPressure returns current buffer pressure (0-100%)
func (bpm *BackpressureManager) GetBufferPressure() float64 {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	return bpm.bufferPressurePercent
}

// ShouldBackoff returns true if sender should apply backoff
func (bpm *BackpressureManager) ShouldBackoff() bool {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	if !bpm.pressureBackoffActive {
		return false
	}

	// Check if backoff period expired
	if time.Now().After(bpm.pressureBackoffUntil) {
		bpm.pressureBackoffActive = false
		return false
	}

	return true
}

// ClampInflight clamps inflight count to advertised window
func (bpm *BackpressureManager) ClampInflight(desiredInflight uint32) uint32 {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	if desiredInflight > bpm.advertisedWindowChunks {
		return bpm.advertisedWindowChunks
	}

	return desiredInflight
}

// ComputePacingRateWithBackoff computes pacing rate with backoff applied
func (bpm *BackpressureManager) ComputePacingRateWithBackoff(basePacingRate float64) float64 {
	bpm.mu.Lock()
	defer bpm.mu.Unlock()

	if bpm.pressureBackoffActive {
		// Reduce pacing rate by 50%
		return basePacingRate * 0.5
	}

	return basePacingRate
}

// RelayQueueWatermark manages relay queue congestion signaling
type RelayQueueWatermark struct {
	// Queue state
	queueSize        uint32
	queueCapacity    uint32
	highWatermark    uint32 // 80% of capacity
	lowWatermark     uint32 // 50% of capacity
	congestionActive bool

	mu sync.Mutex
}

// NewRelayQueueWatermark creates a new watermark manager
func NewRelayQueueWatermark(capacity uint32) *RelayQueueWatermark {
	return &RelayQueueWatermark{
		queueCapacity:    capacity,
		highWatermark:    capacity * 80 / 100,
		lowWatermark:     capacity * 50 / 100,
		congestionActive: false,
	}
}

// UpdateQueueSize updates queue size and checks watermarks
func (rqw *RelayQueueWatermark) UpdateQueueSize(size uint32) bool {
	rqw.mu.Lock()
	defer rqw.mu.Unlock()

	rqw.queueSize = size

	// Check high watermark
	if size >= rqw.highWatermark && !rqw.congestionActive {
		rqw.congestionActive = true
		return true // Congestion detected
	}

	// Check low watermark (hysteresis)
	if size <= rqw.lowWatermark && rqw.congestionActive {
		rqw.congestionActive = false
	}

	return false
}

// IsCongested returns true if queue is congested
func (rqw *RelayQueueWatermark) IsCongested() bool {
	rqw.mu.Lock()
	defer rqw.mu.Unlock()

	return rqw.congestionActive
}

// GetUtilization returns queue utilization (0-100%)
func (rqw *RelayQueueWatermark) GetUtilization() float64 {
	rqw.mu.Lock()
	defer rqw.mu.Unlock()

	if rqw.queueCapacity == 0 {
		return 0
	}

	return float64(rqw.queueSize) * 100.0 / float64(rqw.queueCapacity)
}
