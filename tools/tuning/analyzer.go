// Package tuning implements Phase X D4: Threshold & Policy Tuning
// Data-driven parameter optimization using chaos test metrics
package tuning

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// MetricsAnalyzer analyzes chaos test metrics to recommend parameter tuning
type MetricsAnalyzer struct {
	// Collected metrics from chaos runs
	TimeToRecover      []time.Duration
	FailoverLatency    []time.Duration
	OscillationRate    []float64
	FalseSuspicionRate []float64
	GossipBandwidth    []float64
	QueueOccupancy     []QueueMetrics
	RetryCounts        []RetryMetrics
}

// QueueMetrics holds queue depth metrics
type QueueMetrics struct {
	GossipP0Max    int
	GossipP1Max    int
	GossipP2Max    int
	ZombieMax      int
	RetryMax       int
	SessionMax     int
	PathMax        int
}

// RetryMetrics holds retry attempt counts
type RetryMetrics struct {
	DialsPerMinute      int
	ReconnectsPerMinute int
	ProbesPerMinute     int
}

// ParameterRecommendations holds tuning recommendations
type ParameterRecommendations struct {
	// Hysteresis
	MaxStateChangesPerWindow int
	StateChangeWindow        time.Duration
	Justification            map[string]string

	// Probe intervals
	ProbeIntervalNormal   time.Duration
	ProbeIntervalDegraded time.Duration

	// Gossip rates
	GossipP0BurstDuration time.Duration
	GossipP1FanoutSize    int
	GossipP2FanoutSize    int

	// Retry backoffs
	DialBackoffInitial      time.Duration
	DialBackoffMax          time.Duration
	ReconnectBackoffInitial time.Duration
	ProbeBackoffInitial     time.Duration

	// Buffer limits
	GossipQueueLimit  int
	ZombieBufferLimit int
	RetryQueueLimit   int
	SessionCacheLimit int
	PathCacheLimit    int

	// Circuit breaker
	CircuitBreakerThreshold int
	CircuitBreakerTimeout   time.Duration
}

// DefaultParameters returns current default parameters
func DefaultParameters() *ParameterRecommendations {
	return &ParameterRecommendations{
		// Hysteresis (from roadmap Trigger 12)
		MaxStateChangesPerWindow: 5,
		StateChangeWindow:        60 * time.Second,

		// Probe intervals
		ProbeIntervalNormal:   30 * time.Second,
		ProbeIntervalDegraded: 10 * time.Second,

		// Gossip (from roadmap)
		GossipP0BurstDuration: 30 * time.Second,
		GossipP1FanoutSize:    8,  // W=8 from discovery
		GossipP2FanoutSize:    3,  // Lower for claims

		// Retry backoffs
		DialBackoffInitial:      1 * time.Second,
		DialBackoffMax:          60 * time.Second,
		ReconnectBackoffInitial: 2 * time.Second,
		ProbeBackoffInitial:     5 * time.Second,

		// Buffer limits (from invariant engine)
		GossipQueueLimit:  10000,
		ZombieBufferLimit: 100,
		RetryQueueLimit:   1000,
		SessionCacheLimit: 1000,
		PathCacheLimit:    100,

		// Circuit breaker
		CircuitBreakerThreshold: 3,
		CircuitBreakerTimeout:   5 * time.Second,

		Justification: make(map[string]string),
	}
}

// Analyze generates tuning recommendations from collected metrics
func (ma *MetricsAnalyzer) Analyze() *ParameterRecommendations {
	current := DefaultParameters()

	// Analyze oscillation to tune hysteresis
	maxChanges, window := ma.tuneHysteresis(current)

	// Analyze recovery time to tune probe intervals
	probeNormal, probeDegraded := ma.tuneProbeIntervals(current)

	// Analyze gossip bandwidth to tune fanout
	p1Fanout, p2Fanout := ma.tuneGossipFanout(current)

	// Analyze retry counts to tune backoffs
	dialInitial, dialMax := ma.tuneDialBackoff(current)
	reconnectInitial := ma.tuneReconnectBackoff(current)
	probeBackoff := ma.tuneProbeBackoff(current)

	// Analyze queue occupancy to tune limits
	gossipLimit := ma.tuneGossipQueueLimit(current)
	zombieLimit := ma.tuneZombieBufferLimit(current)
	retryLimit := ma.tuneRetryQueueLimit(current)

	// Analyze failover latency to tune circuit breaker
	cbThreshold, cbTimeout := ma.tuneCircuitBreaker(current)

	// Build tuned recommendations with justifications
	tuned := &ParameterRecommendations{
		MaxStateChangesPerWindow: maxChanges,
		StateChangeWindow:        window,
		ProbeIntervalNormal:      probeNormal,
		ProbeIntervalDegraded:    probeDegraded,
		GossipP0BurstDuration:    current.GossipP0BurstDuration, // Keep P0 at 30s
		GossipP1FanoutSize:       p1Fanout,
		GossipP2FanoutSize:       p2Fanout,
		DialBackoffInitial:       dialInitial,
		DialBackoffMax:           dialMax,
		ReconnectBackoffInitial:  reconnectInitial,
		ProbeBackoffInitial:      probeBackoff,
		GossipQueueLimit:         gossipLimit,
		ZombieBufferLimit:        zombieLimit,
		RetryQueueLimit:          retryLimit,
		SessionCacheLimit:        current.SessionCacheLimit, // Keep at 1000
		PathCacheLimit:           current.PathCacheLimit,    // Keep at 100
		CircuitBreakerThreshold:  cbThreshold,
		CircuitBreakerTimeout:    cbTimeout,
		Justification:            current.Justification, // Copy justifications
	}

	return tuned
}

// tuneHysteresis analyzes oscillation rate to prevent flapping
func (ma *MetricsAnalyzer) tuneHysteresis(current *ParameterRecommendations) (int, time.Duration) {
	if len(ma.OscillationRate) == 0 {
		current.Justification["hysteresis"] = "No oscillation data - keeping defaults"
		return current.MaxStateChangesPerWindow, current.StateChangeWindow
	}

	avgOscillation := average(ma.OscillationRate)
	p95Oscillation := percentile(ma.OscillationRate, 95)

	maxChanges := current.MaxStateChangesPerWindow
	window := current.StateChangeWindow

	if p95Oscillation > float64(maxChanges)*0.8 {
		// Close to limit - increase threshold
		maxChanges = int(math.Ceil(p95Oscillation * 1.2))
		current.Justification["hysteresis"] = fmt.Sprintf(
			"Increased max state changes from %d to %d (P95 oscillation: %.1f changes/min)",
			current.MaxStateChangesPerWindow, maxChanges, p95Oscillation)
	} else if avgOscillation < float64(maxChanges)*0.3 {
		// Well below limit - can tighten
		maxChanges = int(math.Ceil(p95Oscillation * 1.5))
		current.Justification["hysteresis"] = fmt.Sprintf(
			"Tightened max state changes from %d to %d (avg oscillation: %.1f, P95: %.1f)",
			current.MaxStateChangesPerWindow, maxChanges, avgOscillation, p95Oscillation)
	} else {
		current.Justification["hysteresis"] = fmt.Sprintf(
			"Kept max state changes at %d (avg oscillation: %.1f, P95: %.1f - adequate headroom)",
			maxChanges, avgOscillation, p95Oscillation)
	}

	return maxChanges, window
}

// tuneProbeIntervals adjusts probing based on recovery time
func (ma *MetricsAnalyzer) tuneProbeIntervals(current *ParameterRecommendations) (time.Duration, time.Duration) {
	if len(ma.TimeToRecover) == 0 {
		current.Justification["probe_intervals"] = "No recovery data - keeping defaults"
		return current.ProbeIntervalNormal, current.ProbeIntervalDegraded
	}

	medianRecovery := percentile(durationToFloat64(ma.TimeToRecover), 50)

	normal := current.ProbeIntervalNormal
	degraded := current.ProbeIntervalDegraded

	// If recovery is slow (>60s), probe more aggressively when degraded
	if medianRecovery > 60 {
		degraded = 5 * time.Second // Faster probing
		current.Justification["probe_intervals"] = fmt.Sprintf(
			"Increased degraded probe frequency to %v (median recovery: %.0fs - need faster path discovery)",
			degraded, medianRecovery)
	} else if medianRecovery < 20 {
		// Fast recovery - can probe less aggressively
		degraded = 15 * time.Second
		current.Justification["probe_intervals"] = fmt.Sprintf(
			"Decreased degraded probe frequency to %v (median recovery: %.0fs - fast enough)",
			degraded, medianRecovery)
	} else {
		current.Justification["probe_intervals"] = fmt.Sprintf(
			"Kept probe intervals (median recovery: %.0fs - adequate)",
			medianRecovery)
	}

	return normal, degraded
}

// tuneGossipFanout adjusts fanout based on bandwidth usage
func (ma *MetricsAnalyzer) tuneGossipFanout(current *ParameterRecommendations) (int, int) {
	if len(ma.GossipBandwidth) == 0 {
		current.Justification["gossip_fanout"] = "No bandwidth data - keeping defaults"
		return current.GossipP1FanoutSize, current.GossipP2FanoutSize
	}

	avgBandwidth := average(ma.GossipBandwidth)
	p95Bandwidth := percentile(ma.GossipBandwidth, 95)

	p1Fanout := current.GossipP1FanoutSize
	p2Fanout := current.GossipP2FanoutSize

	// If bandwidth is high (>1MB/s on average), reduce P2 fanout
	if avgBandwidth > 1000000 {
		p2Fanout = 2
		current.Justification["gossip_fanout"] = fmt.Sprintf(
			"Reduced P2 fanout to %d (avg bandwidth: %.1f MB/s - too high)",
			p2Fanout, avgBandwidth/1000000)
	} else if p95Bandwidth < 500000 {
		// Low bandwidth - can afford more fanout for faster propagation
		p2Fanout = 4
		current.Justification["gossip_fanout"] = fmt.Sprintf(
			"Increased P2 fanout to %d (P95 bandwidth: %.1f MB/s - room for more)",
			p2Fanout, p95Bandwidth/1000000)
	} else {
		current.Justification["gossip_fanout"] = fmt.Sprintf(
			"Kept fanout (avg bandwidth: %.1f MB/s, P95: %.1f MB/s - balanced)",
			avgBandwidth/1000000, p95Bandwidth/1000000)
	}

	return p1Fanout, p2Fanout
}

// tuneDialBackoff adjusts dial retry backoff based on retry counts
func (ma *MetricsAnalyzer) tuneDialBackoff(current *ParameterRecommendations) (time.Duration, time.Duration) {
	if len(ma.RetryCounts) == 0 {
		current.Justification["dial_backoff"] = "No retry data - keeping defaults"
		return current.DialBackoffInitial, current.DialBackoffMax
	}

	dialRates := make([]float64, len(ma.RetryCounts))
	for i, rc := range ma.RetryCounts {
		dialRates[i] = float64(rc.DialsPerMinute)
	}

	avgDialRate := average(dialRates)
	p95DialRate := percentile(dialRates, 95)

	initial := current.DialBackoffInitial
	max := current.DialBackoffMax

	// If dial rate is consistently high (>40/min), increase initial backoff
	if avgDialRate > 40 {
		initial = 2 * time.Second
		max = 120 * time.Second
		current.Justification["dial_backoff"] = fmt.Sprintf(
			"Increased dial backoff to %v-%v (avg rate: %.0f/min - too aggressive)",
			initial, max, avgDialRate)
	} else if p95DialRate < 20 {
		// Low dial rate - can be more aggressive
		initial = 500 * time.Millisecond
		max = 30 * time.Second
		current.Justification["dial_backoff"] = fmt.Sprintf(
			"Decreased dial backoff to %v-%v (P95 rate: %.0f/min - room to retry faster)",
			initial, max, p95DialRate)
	} else {
		current.Justification["dial_backoff"] = fmt.Sprintf(
			"Kept dial backoff (avg rate: %.0f/min, P95: %.0f/min - balanced)",
			avgDialRate, p95DialRate)
	}

	return initial, max
}

// tuneReconnectBackoff adjusts reconnect backoff
func (ma *MetricsAnalyzer) tuneReconnectBackoff(current *ParameterRecommendations) time.Duration {
	if len(ma.RetryCounts) == 0 {
		return current.ReconnectBackoffInitial
	}

	reconnectRates := make([]float64, len(ma.RetryCounts))
	for i, rc := range ma.RetryCounts {
		reconnectRates[i] = float64(rc.ReconnectsPerMinute)
	}

	avgReconnectRate := average(reconnectRates)

	initial := current.ReconnectBackoffInitial

	if avgReconnectRate > 20 {
		initial = 5 * time.Second
	} else if avgReconnectRate < 5 {
		initial = 1 * time.Second
	}

	return initial
}

// tuneProbeBackoff adjusts probe backoff
func (ma *MetricsAnalyzer) tuneProbeBackoff(current *ParameterRecommendations) time.Duration {
	// Probe backoff is less critical - keep conservative
	return current.ProbeBackoffInitial
}

// tuneGossipQueueLimit adjusts based on observed queue depth
func (ma *MetricsAnalyzer) tuneGossipQueueLimit(current *ParameterRecommendations) int {
	if len(ma.QueueOccupancy) == 0 {
		current.Justification["queue_limits"] = "No queue data - keeping defaults"
		return current.GossipQueueLimit
	}

	maxP0 := 0
	for _, qm := range ma.QueueOccupancy {
		if qm.GossipP0Max > maxP0 {
			maxP0 = qm.GossipP0Max
		}
	}

	limit := current.GossipQueueLimit

	// Provide 2x headroom over observed max
	recommendedLimit := maxP0 * 2
	if recommendedLimit > current.GossipQueueLimit {
		limit = roundUpToPowerOf10(recommendedLimit)
		current.Justification["queue_limits"] = fmt.Sprintf(
			"Increased gossip queue limit to %d (observed max P0: %d - need more headroom)",
			limit, maxP0)
	} else {
		current.Justification["queue_limits"] = fmt.Sprintf(
			"Kept gossip queue limit at %d (observed max P0: %d - adequate)",
			limit, maxP0)
	}

	return limit
}

// tuneZombieBufferLimit adjusts zombie buffer based on partition tests
func (ma *MetricsAnalyzer) tuneZombieBufferLimit(current *ParameterRecommendations) int {
	if len(ma.QueueOccupancy) == 0 {
		return current.ZombieBufferLimit
	}

	maxZombie := 0
	for _, qm := range ma.QueueOccupancy {
		if qm.ZombieMax > maxZombie {
			maxZombie = qm.ZombieMax
		}
	}

	// Zombie buffer should handle worst-case partition
	// Provide 1.5x headroom
	if maxZombie > current.ZombieBufferLimit {
		return int(math.Ceil(float64(maxZombie) * 1.5))
	}

	return current.ZombieBufferLimit
}

// tuneRetryQueueLimit adjusts retry queue
func (ma *MetricsAnalyzer) tuneRetryQueueLimit(current *ParameterRecommendations) int {
	if len(ma.QueueOccupancy) == 0 {
		return current.RetryQueueLimit
	}

	maxRetry := 0
	for _, qm := range ma.QueueOccupancy {
		if qm.RetryMax > maxRetry {
			maxRetry = qm.RetryMax
		}
	}

	if maxRetry > current.RetryQueueLimit {
		return roundUpToPowerOf10(int(float64(maxRetry) * 1.5))
	}

	return current.RetryQueueLimit
}

// tuneCircuitBreaker adjusts based on failover latency
func (ma *MetricsAnalyzer) tuneCircuitBreaker(current *ParameterRecommendations) (int, time.Duration) {
	if len(ma.FailoverLatency) == 0 {
		current.Justification["circuit_breaker"] = "No failover data - keeping defaults"
		return current.CircuitBreakerThreshold, current.CircuitBreakerTimeout
	}

	medianFailover := percentile(durationToFloat64(ma.FailoverLatency), 50)

	threshold := current.CircuitBreakerThreshold
	timeout := current.CircuitBreakerTimeout

	// If failover is fast (<2s), can be more aggressive
	if medianFailover < 2 {
		threshold = 2 // Fail faster
		timeout = 3 * time.Second
		current.Justification["circuit_breaker"] = fmt.Sprintf(
			"Tightened circuit breaker to %d failures / %v timeout (fast failover: %.1fs)",
			threshold, timeout, medianFailover)
	} else if medianFailover > 10 {
		// Slow failover - be more conservative
		threshold = 5
		timeout = 10 * time.Second
		current.Justification["circuit_breaker"] = fmt.Sprintf(
			"Loosened circuit breaker to %d failures / %v timeout (slow failover: %.1fs)",
			threshold, timeout, medianFailover)
	} else {
		current.Justification["circuit_breaker"] = fmt.Sprintf(
			"Kept circuit breaker at %d failures / %v timeout (median failover: %.1fs - adequate)",
			threshold, timeout, medianFailover)
	}

	return threshold, timeout
}

// Helper functions

func average(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func percentile(values []float64, p int) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)

	// Calculate percentile index using proper formula
	// For p=50 with 10 values: (50/100) * (10-1) = 4.5 → index 4 or 5 (interpolate)
	// For p=95 with 10 values: (95/100) * (10-1) = 8.55 → index 8 or 9
	rank := (float64(p) / 100.0) * float64(len(sorted)-1)
	idx := int(rank)

	if idx >= len(sorted)-1 {
		return sorted[len(sorted)-1]
	}

	// Linear interpolation between idx and idx+1
	lower := sorted[idx]
	upper := sorted[idx+1]
	fraction := rank - float64(idx)

	return lower + fraction*(upper-lower)
}

func durationToFloat64(durations []time.Duration) []float64 {
	result := make([]float64, len(durations))
	for i, d := range durations {
		result[i] = d.Seconds()
	}
	return result
}

func roundUpToPowerOf10(n int) int {
	power := 1
	for power < n {
		power *= 10
	}
	return power
}
