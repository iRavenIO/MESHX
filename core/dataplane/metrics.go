package dataplane

import (
	"sync"
	"time"
)

// FlowMetrics tracks transport performance and resilience metrics for a single flow.
// These metrics are used to validate transport invariants (see docs/MODULE2_1_INVARIANTS.md).
type FlowMetrics struct {
	// Timing metrics
	FlowInitiatedAt    time.Time // FlowSetup sent
	FlowEstablishedAt  time.Time // FlowSetupAck received
	FirstByteReceivedAt time.Time // First application byte delivered
	FlowClosedAt       time.Time // Flow reached Closed state

	// TTFB metrics (Time To First Byte)
	TTFBWarm time.Duration // Warm path (cached routing)
	TTFBCold time.Duration // Cold path (fresh discovery)

	// Correctness metrics
	PayloadBytesSent     uint64 // Application bytes sent
	PayloadBytesReceived uint64 // Application bytes received
	CorruptionDetected   bool   // Payload hash mismatch detected

	// Loss recovery metrics
	ChunksSent           uint64 // Total unique chunks sent
	ChunksRetransmitted  uint64 // Chunks sent more than once
	RTOFires             uint64 // Retransmission timeouts triggered
	FastRetransmits      uint64 // Retransmits triggered by duplicate ACKs

	// Reordering metrics
	ChunksDelivered      uint64 // Total chunks delivered to app
	ChunksOutOfOrder     uint64 // Chunks delivered out-of-sequence

	// Failover metrics
	PathSwitches         uint64    // Number of path changes
	LastGoodDeliveryAt   time.Time // Last successful chunk delivery
	FailoverStartAt      time.Time // When failure detected
	FailoverRecoveredAt  time.Time // When delivery resumed

	// Resource metrics
	PeakInflightChunks   int       // Max inflight queue size
	PeakReassemblyBuffer int       // Max reassembly buffer size

	mu sync.RWMutex
}

// NewFlowMetrics creates a new metrics tracker for a flow.
func NewFlowMetrics() *FlowMetrics {
	now := time.Now()
	return &FlowMetrics{
		FlowInitiatedAt: now,
	}
}

// RecordFlowEstablished marks the flow as established (FlowSetupAck received).
func (fm *FlowMetrics) RecordFlowEstablished() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.FlowEstablishedAt = time.Now()
}

// RecordFirstByteReceived marks the first application byte delivered.
// This is used to compute TTFB (Time To First Byte).
func (fm *FlowMetrics) RecordFirstByteReceived() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if fm.FirstByteReceivedAt.IsZero() {
		fm.FirstByteReceivedAt = time.Now()
	}
}

// RecordFlowClosed marks the flow as closed.
func (fm *FlowMetrics) RecordFlowClosed() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.FlowClosedAt = time.Now()
}

// RecordChunkSent increments the sent chunk counter.
func (fm *FlowMetrics) RecordChunkSent(payloadBytes int) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.ChunksSent++
	fm.PayloadBytesSent += uint64(payloadBytes)
}

// RecordChunkRetransmitted increments the retransmit counter.
func (fm *FlowMetrics) RecordChunkRetransmitted() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.ChunksRetransmitted++
}

// RecordRTOFire increments the RTO fire counter.
func (fm *FlowMetrics) RecordRTOFire() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.RTOFires++
}

// RecordFastRetransmit increments the fast retransmit counter.
func (fm *FlowMetrics) RecordFastRetransmit() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.FastRetransmits++
}

// RecordChunkDelivered increments the delivered chunk counter.
// If outOfOrder is true, also increments the out-of-order counter.
func (fm *FlowMetrics) RecordChunkDelivered(payloadBytes int, outOfOrder bool) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.ChunksDelivered++
	fm.PayloadBytesReceived += uint64(payloadBytes)

	if outOfOrder {
		fm.ChunksOutOfOrder++
	}

	// Update last good delivery time (for failover disruption measurement)
	fm.LastGoodDeliveryAt = time.Now()
}

// RecordPathSwitch increments the path switch counter.
func (fm *FlowMetrics) RecordPathSwitch() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.PathSwitches++
}

// RecordFailoverStart marks the beginning of a failover event.
func (fm *FlowMetrics) RecordFailoverStart() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if fm.FailoverStartAt.IsZero() {
		fm.FailoverStartAt = time.Now()
	}
}

// RecordFailoverRecovered marks successful recovery from failover.
func (fm *FlowMetrics) RecordFailoverRecovered() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if !fm.FailoverStartAt.IsZero() && fm.FailoverRecoveredAt.IsZero() {
		fm.FailoverRecoveredAt = time.Now()
	}
}

// RecordInflightSize updates the peak inflight chunk count.
func (fm *FlowMetrics) RecordInflightSize(size int) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if size > fm.PeakInflightChunks {
		fm.PeakInflightChunks = size
	}
}

// RecordReassemblyBufferSize updates the peak reassembly buffer size.
func (fm *FlowMetrics) RecordReassemblyBufferSize(size int) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if size > fm.PeakReassemblyBuffer {
		fm.PeakReassemblyBuffer = size
	}
}

// RecordCorruption marks that payload corruption was detected.
func (fm *FlowMetrics) RecordCorruption() {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	fm.CorruptionDetected = true
}

// ComputeTTFB computes Time To First Byte.
// Returns zero if first byte has not been received.
func (fm *FlowMetrics) ComputeTTFB() time.Duration {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	if fm.FirstByteReceivedAt.IsZero() {
		return 0
	}

	return fm.FirstByteReceivedAt.Sub(fm.FlowInitiatedAt)
}

// ComputeFailoverDisruption computes the disruption time during failover.
// Returns zero if failover did not occur or is not complete.
func (fm *FlowMetrics) ComputeFailoverDisruption() time.Duration {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	if fm.FailoverStartAt.IsZero() || fm.FailoverRecoveredAt.IsZero() {
		return 0
	}

	// Disruption = time between failover detection and recovery
	// This represents the actual service disruption window
	return fm.FailoverRecoveredAt.Sub(fm.FailoverStartAt)
}

// ComputeReorderRatio computes the ratio of out-of-order chunks to total chunks.
func (fm *FlowMetrics) ComputeReorderRatio() float64 {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	if fm.ChunksDelivered == 0 {
		return 0.0
	}

	return float64(fm.ChunksOutOfOrder) / float64(fm.ChunksDelivered)
}

// ComputeRetransmitRatio computes the ratio of retransmitted chunks to sent chunks.
func (fm *FlowMetrics) ComputeRetransmitRatio() float64 {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	if fm.ChunksSent == 0 {
		return 0.0
	}

	return float64(fm.ChunksRetransmitted) / float64(fm.ChunksSent)
}

// ComputeGoodput computes application-layer throughput in bytes per second.
// Excludes headers, retransmissions, signaling.
func (fm *FlowMetrics) ComputeGoodput() float64 {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	if fm.FlowClosedAt.IsZero() || fm.FlowEstablishedAt.IsZero() {
		return 0.0
	}

	duration := fm.FlowClosedAt.Sub(fm.FlowEstablishedAt)
	if duration <= 0 {
		return 0.0
	}

	bytesPerSecond := float64(fm.PayloadBytesReceived) / duration.Seconds()
	return bytesPerSecond
}

// Snapshot returns a read-only copy of current metrics.
func (fm *FlowMetrics) Snapshot() FlowMetrics {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	return *fm
}

// FlowMetricsSnapshot is a point-in-time view of flow metrics.
// Used for reporting and comparison.
type FlowMetricsSnapshot struct {
	TTFB                time.Duration
	FailoverDisruption  time.Duration
	ReorderRatio        float64
	RetransmitRatio     float64
	GoodputMBps         float64
	ChunksSent          uint64
	ChunksDelivered     uint64
	RTOFires            uint64
	PathSwitches        uint64
	CorruptionDetected  bool
	PeakInflight        int
	PeakReassembly      int
}

// GetSnapshot returns a computed snapshot of metrics.
func (fm *FlowMetrics) GetSnapshot() FlowMetricsSnapshot {
	fm.mu.RLock()
	defer fm.mu.RUnlock()

	return FlowMetricsSnapshot{
		TTFB:               fm.ComputeTTFB(),
		FailoverDisruption: fm.ComputeFailoverDisruption(),
		ReorderRatio:       fm.ComputeReorderRatio(),
		RetransmitRatio:    fm.ComputeRetransmitRatio(),
		GoodputMBps:        fm.ComputeGoodput() / (1024 * 1024), // Convert to MB/s
		ChunksSent:         fm.ChunksSent,
		ChunksDelivered:    fm.ChunksDelivered,
		RTOFires:           fm.RTOFires,
		PathSwitches:       fm.PathSwitches,
		CorruptionDetected: fm.CorruptionDetected,
		PeakInflight:       fm.PeakInflightChunks,
		PeakReassembly:     fm.PeakReassemblyBuffer,
	}
}

// AggregateMetrics combines metrics from multiple flows.
// Used for benchmark reporting.
type AggregateMetrics struct {
	FlowCount           int
	TTFBSamples         []time.Duration
	FailoverSamples     []time.Duration
	ReorderRatios       []float64
	RetransmitRatios    []float64
	GoodputSamples      []float64
	TotalCorruptions    int
	TotalRTOFires       uint64
	TotalPathSwitches   uint64
}

// NewAggregateMetrics creates a new aggregator.
func NewAggregateMetrics() *AggregateMetrics {
	return &AggregateMetrics{
		TTFBSamples:      make([]time.Duration, 0),
		FailoverSamples:  make([]time.Duration, 0),
		ReorderRatios:    make([]float64, 0),
		RetransmitRatios: make([]float64, 0),
		GoodputSamples:   make([]float64, 0),
	}
}

// AddFlow adds metrics from a single flow to the aggregate.
func (am *AggregateMetrics) AddFlow(fm *FlowMetrics) {
	snapshot := fm.GetSnapshot()

	am.FlowCount++

	if snapshot.TTFB > 0 {
		am.TTFBSamples = append(am.TTFBSamples, snapshot.TTFB)
	}

	if snapshot.FailoverDisruption > 0 {
		am.FailoverSamples = append(am.FailoverSamples, snapshot.FailoverDisruption)
	}

	am.ReorderRatios = append(am.ReorderRatios, snapshot.ReorderRatio)
	am.RetransmitRatios = append(am.RetransmitRatios, snapshot.RetransmitRatio)
	am.GoodputSamples = append(am.GoodputSamples, snapshot.GoodputMBps)

	if snapshot.CorruptionDetected {
		am.TotalCorruptions++
	}

	am.TotalRTOFires += snapshot.RTOFires
	am.TotalPathSwitches += snapshot.PathSwitches
}
