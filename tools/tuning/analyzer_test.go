package tuning

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultParameters(t *testing.T) {
	defaults := DefaultParameters()

	assert.Equal(t, 5, defaults.MaxStateChangesPerWindow)
	assert.Equal(t, 60*time.Second, defaults.StateChangeWindow)
	assert.Equal(t, 30*time.Second, defaults.ProbeIntervalNormal)
	assert.Equal(t, 10*time.Second, defaults.ProbeIntervalDegraded)
	assert.Equal(t, 10000, defaults.GossipQueueLimit)
	assert.Equal(t, 100, defaults.ZombieBufferLimit)
}

func TestTuneHysteresis_HighOscillation(t *testing.T) {
	ma := &MetricsAnalyzer{
		OscillationRate: []float64{4.0, 4.5, 4.8, 5.1, 4.2}, // P95 = 5.1 (near limit of 5)
	}

	current := DefaultParameters()
	maxChanges, window := ma.tuneHysteresis(current)

	// Should increase threshold
	assert.Greater(t, maxChanges, current.MaxStateChangesPerWindow)
	assert.Equal(t, window, current.StateChangeWindow)
	assert.Contains(t, current.Justification["hysteresis"], "Increased")
}

func TestTuneHysteresis_LowOscillation(t *testing.T) {
	ma := &MetricsAnalyzer{
		OscillationRate: []float64{1.0, 1.2, 0.8, 1.5, 1.1}, // Well below limit
	}

	current := DefaultParameters()
	maxChanges, _ := ma.tuneHysteresis(current)

	// Should tighten threshold
	assert.Less(t, maxChanges, current.MaxStateChangesPerWindow)
	assert.Contains(t, current.Justification["hysteresis"], "Tightened")
}

func TestTuneProbeIntervals_SlowRecovery(t *testing.T) {
	ma := &MetricsAnalyzer{
		TimeToRecover: []time.Duration{
			70 * time.Second,
			80 * time.Second,
			75 * time.Second,
		}, // Median = 75s (slow)
	}

	current := DefaultParameters()
	_, degraded := ma.tuneProbeIntervals(current)

	// Should probe more aggressively when degraded
	assert.Less(t, degraded, current.ProbeIntervalDegraded)
	assert.Contains(t, current.Justification["probe_intervals"], "Increased")
}

func TestTuneProbeIntervals_FastRecovery(t *testing.T) {
	ma := &MetricsAnalyzer{
		TimeToRecover: []time.Duration{
			10 * time.Second,
			15 * time.Second,
			12 * time.Second,
		}, // Median = 12s (fast)
	}

	current := DefaultParameters()
	_, degraded := ma.tuneProbeIntervals(current)

	// Can probe less aggressively
	assert.Greater(t, degraded, current.ProbeIntervalDegraded)
	assert.Contains(t, current.Justification["probe_intervals"], "Decreased")
}

func TestTuneGossipFanout_HighBandwidth(t *testing.T) {
	ma := &MetricsAnalyzer{
		GossipBandwidth: []float64{
			1.2e6, // 1.2 MB/s
			1.5e6,
			1.3e6,
		},
	}

	current := DefaultParameters()
	_, p2Fanout := ma.tuneGossipFanout(current)

	// Should reduce fanout
	assert.Less(t, p2Fanout, current.GossipP2FanoutSize)
	assert.Contains(t, current.Justification["gossip_fanout"], "Reduced")
}

func TestTuneGossipFanout_LowBandwidth(t *testing.T) {
	ma := &MetricsAnalyzer{
		GossipBandwidth: []float64{
			300000, // 0.3 MB/s
			400000,
			350000,
		},
	}

	current := DefaultParameters()
	_, p2Fanout := ma.tuneGossipFanout(current)

	// Can increase fanout
	assert.Greater(t, p2Fanout, current.GossipP2FanoutSize)
	assert.Contains(t, current.Justification["gossip_fanout"], "Increased")
}

func TestTuneDialBackoff_HighDialRate(t *testing.T) {
	ma := &MetricsAnalyzer{
		RetryCounts: []RetryMetrics{
			{DialsPerMinute: 45},
			{DialsPerMinute: 50},
			{DialsPerMinute: 48},
		}, // Avg = 47.7 (high)
	}

	current := DefaultParameters()
	initial, max := ma.tuneDialBackoff(current)

	// Should increase backoff
	assert.Greater(t, initial, current.DialBackoffInitial)
	assert.Greater(t, max, current.DialBackoffMax)
	assert.Contains(t, current.Justification["dial_backoff"], "Increased")
}

func TestTuneDialBackoff_LowDialRate(t *testing.T) {
	ma := &MetricsAnalyzer{
		RetryCounts: []RetryMetrics{
			{DialsPerMinute: 10},
			{DialsPerMinute: 15},
			{DialsPerMinute: 12},
		}, // P95 = 15 (low)
	}

	current := DefaultParameters()
	initial, max := ma.tuneDialBackoff(current)

	// Can be more aggressive
	assert.Less(t, initial, current.DialBackoffInitial)
	assert.Less(t, max, current.DialBackoffMax)
	assert.Contains(t, current.Justification["dial_backoff"], "Decreased")
}

func TestTuneGossipQueueLimit_HighOccupancy(t *testing.T) {
	ma := &MetricsAnalyzer{
		QueueOccupancy: []QueueMetrics{
			{GossipP0Max: 8000},
			{GossipP0Max: 8500},
			{GossipP0Max: 9000},
		}, // Max = 9000 (near limit of 10000)
	}

	current := DefaultParameters()
	limit := ma.tuneGossipQueueLimit(current)

	// Should increase limit
	assert.Greater(t, limit, current.GossipQueueLimit)
	assert.Contains(t, current.Justification["queue_limits"], "Increased")
}

func TestTuneGossipQueueLimit_LowOccupancy(t *testing.T) {
	ma := &MetricsAnalyzer{
		QueueOccupancy: []QueueMetrics{
			{GossipP0Max: 100},
			{GossipP0Max: 150},
			{GossipP0Max: 120},
		}, // Max = 150 (well below limit)
	}

	current := DefaultParameters()
	limit := ma.tuneGossipQueueLimit(current)

	// Should keep limit
	assert.Equal(t, limit, current.GossipQueueLimit)
	assert.Contains(t, current.Justification["queue_limits"], "Kept")
}

func TestTuneCircuitBreaker_FastFailover(t *testing.T) {
	ma := &MetricsAnalyzer{
		FailoverLatency: []time.Duration{
			1 * time.Second,
			1500 * time.Millisecond,
			1200 * time.Millisecond,
		}, // Median = 1.2s (fast)
	}

	current := DefaultParameters()
	threshold, timeout := ma.tuneCircuitBreaker(current)

	// Can be more aggressive
	assert.Less(t, threshold, current.CircuitBreakerThreshold)
	assert.Less(t, timeout, current.CircuitBreakerTimeout)
	assert.Contains(t, current.Justification["circuit_breaker"], "Tightened")
}

func TestTuneCircuitBreaker_SlowFailover(t *testing.T) {
	ma := &MetricsAnalyzer{
		FailoverLatency: []time.Duration{
			12 * time.Second,
			15 * time.Second,
			11 * time.Second,
		}, // Median = 12s (slow)
	}

	current := DefaultParameters()
	threshold, timeout := ma.tuneCircuitBreaker(current)

	// Should be more conservative
	assert.Greater(t, threshold, current.CircuitBreakerThreshold)
	assert.Greater(t, timeout, current.CircuitBreakerTimeout)
	assert.Contains(t, current.Justification["circuit_breaker"], "Loosened")
}

func TestAnalyze_NoData(t *testing.T) {
	ma := &MetricsAnalyzer{}

	tuned := ma.Analyze()

	// Should return defaults with justifications
	defaults := DefaultParameters()
	assert.Equal(t, defaults.MaxStateChangesPerWindow, tuned.MaxStateChangesPerWindow)
	assert.Equal(t, defaults.ProbeIntervalNormal, tuned.ProbeIntervalNormal)
	assert.NotEmpty(t, tuned.Justification)
}

func TestAnalyze_ComprehensiveData(t *testing.T) {
	ma := &MetricsAnalyzer{
		TimeToRecover:      []time.Duration{30 * time.Second, 35 * time.Second},
		FailoverLatency:    []time.Duration{2 * time.Second, 2500 * time.Millisecond},
		OscillationRate:    []float64{2.5, 3.0, 2.8},
		FalseSuspicionRate: []float64{0.05, 0.08, 0.06},
		GossipBandwidth:    []float64{500000, 600000, 550000},
		QueueOccupancy: []QueueMetrics{
			{GossipP0Max: 500, ZombieMax: 20, RetryMax: 100},
			{GossipP0Max: 600, ZombieMax: 25, RetryMax: 120},
		},
		RetryCounts: []RetryMetrics{
			{DialsPerMinute: 20, ReconnectsPerMinute: 10, ProbesPerMinute: 50},
			{DialsPerMinute: 25, ReconnectsPerMinute: 12, ProbesPerMinute: 55},
		},
	}

	tuned := ma.Analyze()

	// Should have tuned parameters
	assert.NotNil(t, tuned)
	assert.NotEmpty(t, tuned.Justification)

	// All parameters should be set
	assert.Greater(t, tuned.MaxStateChangesPerWindow, 0)
	assert.Greater(t, tuned.ProbeIntervalNormal, time.Duration(0))
	assert.Greater(t, tuned.GossipQueueLimit, 0)
}

func TestHelpers(t *testing.T) {
	// Test average
	assert.Equal(t, 3.0, average([]float64{1, 2, 3, 4, 5}))
	assert.Equal(t, 0.0, average([]float64{}))

	// Test percentile (with interpolation)
	// P95 with 10 values: rank = 0.95 * 9 = 8.55 → between index 8 (90) and 9 (100): 90 + 0.55*(100-90) = 95.5
	assert.InDelta(t, 95.5, percentile([]float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}, 95), 0.1)
	// P50 with 10 values: rank = 0.50 * 9 = 4.5 → between index 4 (50) and 5 (60): 50 + 0.5*(60-50) = 55
	assert.InDelta(t, 55.0, percentile([]float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}, 50), 0.1)

	// Test durationToFloat64
	durations := []time.Duration{1 * time.Second, 2 * time.Second, 3 * time.Second}
	floats := durationToFloat64(durations)
	assert.Equal(t, []float64{1.0, 2.0, 3.0}, floats)

	// Test roundUpToPowerOf10
	assert.Equal(t, 10, roundUpToPowerOf10(5))
	assert.Equal(t, 100, roundUpToPowerOf10(50))
	assert.Equal(t, 1000, roundUpToPowerOf10(500))
	assert.Equal(t, 10000, roundUpToPowerOf10(5000))
}
