package normalizer

import (
	"sync"
	"sync/atomic"
	"time"
)

// Metrics holds local observability metrics
type Metrics struct {
	// Traffic stats
	BytesSent     uint64
	BytesReceived uint64
	PacketsSent   uint64
	PacketsRecv   uint64

	// Timing stats
	TotalRTT       time.Duration
	RTTSamples     uint64
	MinRTT         time.Duration
	MaxRTT         time.Duration
	RTTVariance    float64 // Variance for anomaly detection

	// Loss tracking
	PacketsLost uint64
	LossRate    float64 // Exponential moving average

	// Handshake stats
	HandshakeAttempts uint64
	HandshakeSuccess  uint64
	HandshakeFailures uint64

	// Failure tracking
	FailuresByType map[FailureType]uint64

	// Throughput tracking (rolling window)
	throughputSamples []throughputSample
	throughputMu      sync.Mutex

	// Silence tracking
	SilencePeriods   uint64
	TotalSilenceTime time.Duration

	mu sync.RWMutex
}

type throughputSample struct {
	timestamp  time.Time
	bytes      int
	durationMs int64
}

// NewMetrics creates a new metrics instance
func NewMetrics() *Metrics {
	return &Metrics{
		MinRTT:             time.Hour, // Large initial value
		FailuresByType:     make(map[FailureType]uint64),
		throughputSamples:  make([]throughputSample, 0, 100),
	}
}

// RecordBytesSent records bytes sent
func (m *Metrics) RecordBytesSent(bytes int) {
	atomic.AddUint64(&m.BytesSent, uint64(bytes))
	atomic.AddUint64(&m.PacketsSent, 1)
}

// RecordBytesReceived records bytes received
func (m *Metrics) RecordBytesReceived(bytes int) {
	atomic.AddUint64(&m.BytesReceived, uint64(bytes))
	atomic.AddUint64(&m.PacketsRecv, 1)
}

// RecordRTT records a RTT sample and updates statistics
func (m *Metrics) RecordRTT(rtt time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Update min/max
	if rtt < m.MinRTT {
		m.MinRTT = rtt
	}
	if rtt > m.MaxRTT {
		m.MaxRTT = rtt
	}

	// Update mean RTT
	oldMean := float64(m.TotalRTT) / float64(max(1, m.RTTSamples))
	m.TotalRTT += rtt
	m.RTTSamples++
	newMean := float64(m.TotalRTT) / float64(m.RTTSamples)

	// Update variance (Welford's online algorithm)
	if m.RTTSamples > 1 {
		delta := float64(rtt) - oldMean
		m.RTTVariance += delta * (float64(rtt) - newMean)
	}
}

// GetMeanRTT returns mean RTT
func (m *Metrics) GetMeanRTT() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.RTTSamples == 0 {
		return 0
	}
	return m.TotalRTT / time.Duration(m.RTTSamples)
}

// GetRTTStdDev returns RTT standard deviation
func (m *Metrics) GetRTTStdDev() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.RTTSamples < 2 {
		return 0
	}

	variance := m.RTTVariance / float64(m.RTTSamples-1)
	stddev := time.Duration(variance)
	return stddev
}

// RecordPacketLoss records packet loss
func (m *Metrics) RecordPacketLoss(lost int) {
	atomic.AddUint64(&m.PacketsLost, uint64(lost))

	// Update EWMA loss rate
	m.mu.Lock()
	defer m.mu.Unlock()

	sent := atomic.LoadUint64(&m.PacketsSent)
	if sent > 0 {
		currentLoss := float64(lost) / float64(sent)
		alpha := 0.1 // Smoothing factor
		m.LossRate = (1-alpha)*m.LossRate + alpha*currentLoss
	}
}

// GetLossRate returns exponential moving average of loss rate
func (m *Metrics) GetLossRate() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.LossRate
}

// RecordHandshakeAttempt records a handshake attempt
func (m *Metrics) RecordHandshakeAttempt(success bool) {
	atomic.AddUint64(&m.HandshakeAttempts, 1)
	if success {
		atomic.AddUint64(&m.HandshakeSuccess, 1)
	} else {
		atomic.AddUint64(&m.HandshakeFailures, 1)
	}
}

// GetHandshakeSuccessRate returns success rate (0.0 - 1.0)
func (m *Metrics) GetHandshakeSuccessRate() float64 {
	attempts := atomic.LoadUint64(&m.HandshakeAttempts)
	if attempts == 0 {
		return 0.0
	}
	success := atomic.LoadUint64(&m.HandshakeSuccess)
	return float64(success) / float64(attempts)
}

// RecordFailure records a failure by type
func (m *Metrics) RecordFailure(ft FailureType) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.FailuresByType[ft]++
}

// GetFailureCount returns count for specific failure type
func (m *Metrics) GetFailureCount(ft FailureType) uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.FailuresByType[ft]
}

// RecordThroughput records a throughput sample
func (m *Metrics) RecordThroughput(bytes int, duration time.Duration) {
	m.throughputMu.Lock()
	defer m.throughputMu.Unlock()

	sample := throughputSample{
		timestamp:  time.Now(),
		bytes:      bytes,
		durationMs: duration.Milliseconds(),
	}

	m.throughputSamples = append(m.throughputSamples, sample)

	// Keep only last 100 samples
	if len(m.throughputSamples) > 100 {
		m.throughputSamples = m.throughputSamples[1:]
	}
}

// GetRecentThroughput returns average throughput over last N samples
func (m *Metrics) GetRecentThroughput(samples int) int {
	m.throughputMu.Lock()
	defer m.throughputMu.Unlock()

	if len(m.throughputSamples) == 0 {
		return 0
	}

	if samples > len(m.throughputSamples) {
		samples = len(m.throughputSamples)
	}

	totalBytes := 0
	totalMs := int64(0)

	start := len(m.throughputSamples) - samples
	for i := start; i < len(m.throughputSamples); i++ {
		totalBytes += m.throughputSamples[i].bytes
		totalMs += m.throughputSamples[i].durationMs
	}

	if totalMs == 0 {
		return 0
	}

	// Return bytes per second
	return int(float64(totalBytes) / (float64(totalMs) / 1000.0))
}

// IsThroughputPlateau detects if throughput has plateaued (throttling indicator)
func (m *Metrics) IsThroughputPlateau(threshold float64) bool {
	m.throughputMu.Lock()
	defer m.throughputMu.Unlock()

	if len(m.throughputSamples) < 10 {
		return false // Not enough data
	}

	// Calculate coefficient of variation (stddev / mean)
	// Low CV = plateau (consistent throttling)

	samples := m.throughputSamples[len(m.throughputSamples)-10:]

	sum := 0.0
	for _, s := range samples {
		if s.durationMs == 0 {
			continue
		}
		bytesPerSec := float64(s.bytes) / (float64(s.durationMs) / 1000.0)
		sum += bytesPerSec
	}
	mean := sum / float64(len(samples))

	variance := 0.0
	for _, s := range samples {
		if s.durationMs == 0 {
			continue
		}
		bytesPerSec := float64(s.bytes) / (float64(s.durationMs) / 1000.0)
		diff := bytesPerSec - mean
		variance += diff * diff
	}
	variance /= float64(len(samples))

	stddev := variance // Simplified
	if mean == 0 {
		return false
	}

	cv := stddev / mean

	// Low CV (< threshold) indicates plateau
	return cv < threshold
}

// RecordSilence records entry into silence period
func (m *Metrics) RecordSilence(duration time.Duration) {
	atomic.AddUint64(&m.SilencePeriods, 1)

	m.mu.Lock()
	m.TotalSilenceTime += duration
	m.mu.Unlock()
}

// GetStats returns current statistics snapshot
func (m *Metrics) GetStats() Stats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return Stats{
		BytesSent:          atomic.LoadUint64(&m.BytesSent),
		BytesReceived:      atomic.LoadUint64(&m.BytesReceived),
		PacketsSent:        atomic.LoadUint64(&m.PacketsSent),
		PacketsReceived:    atomic.LoadUint64(&m.PacketsRecv),
		PacketsLost:        atomic.LoadUint64(&m.PacketsLost),
		LossRate:           m.LossRate,
		MeanRTT:            m.GetMeanRTT(),
		RTTStdDev:          m.GetRTTStdDev(),
		HandshakeAttempts:  atomic.LoadUint64(&m.HandshakeAttempts),
		HandshakeSuccesses: atomic.LoadUint64(&m.HandshakeSuccess),
		HandshakeFailures:  atomic.LoadUint64(&m.HandshakeFailures),
		RecentThroughput:   m.GetRecentThroughput(10),
		SilencePeriods:     atomic.LoadUint64(&m.SilencePeriods),
		TotalSilenceTime:   m.TotalSilenceTime,
	}
}

// Stats is a snapshot of metrics
type Stats struct {
	BytesSent          uint64
	BytesReceived      uint64
	PacketsSent        uint64
	PacketsReceived    uint64
	PacketsLost        uint64
	LossRate           float64
	MeanRTT            time.Duration
	RTTStdDev          time.Duration
	HandshakeAttempts  uint64
	HandshakeSuccesses uint64
	HandshakeFailures  uint64
	RecentThroughput   int
	SilencePeriods     uint64
	TotalSilenceTime   time.Duration
}

func max(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
