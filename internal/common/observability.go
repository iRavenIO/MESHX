// Package common implements Phase 5: Observability & Production Hardening
package common

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// Phase 5: Observability metrics
type MetricsCollector struct {
	mu sync.RWMutex

	// Throughput metrics
	bytesProcessed   atomic.Uint64
	chunksProcessed  atomic.Uint64
	flowsActive      atomic.Uint64

	// Latency metrics (in microseconds)
	totalLatency     atomic.Uint64
	latencySamples   atomic.Uint64

	// Error metrics
	errors           atomic.Uint64
	pathFailures     atomic.Uint64
	handshakeFailures atomic.Uint64

	// Custom metrics
	customMetrics map[string]*atomic.Uint64
	customMu      sync.RWMutex

	logger *zap.Logger
}

// NewMetricsCollector creates a new metrics collector
func NewMetricsCollector(logger *zap.Logger) *MetricsCollector {
	return &MetricsCollector{
		customMetrics: make(map[string]*atomic.Uint64),
		logger:        logger,
	}
}

// RecordBytes records bytes processed
func (mc *MetricsCollector) RecordBytes(bytes uint64) {
	mc.bytesProcessed.Add(bytes)
}

// RecordChunk records a chunk processed
func (mc *MetricsCollector) RecordChunk() {
	mc.chunksProcessed.Add(1)
}

// RecordLatency records operation latency
func (mc *MetricsCollector) RecordLatency(duration time.Duration) {
	mc.totalLatency.Add(uint64(duration.Microseconds()))
	mc.latencySamples.Add(1)
}

// RecordError records an error
func (mc *MetricsCollector) RecordError() {
	mc.errors.Add(1)
}

// RecordPathFailure records a path failure
func (mc *MetricsCollector) RecordPathFailure() {
	mc.pathFailures.Add(1)
}

// RecordHandshakeFailure records a handshake failure
func (mc *MetricsCollector) RecordHandshakeFailure() {
	mc.handshakeFailures.Add(1)
}

// SetActiveFlows sets the current active flows count
func (mc *MetricsCollector) SetActiveFlows(count uint64) {
	mc.flowsActive.Store(count)
}

// IncrementCustomMetric increments a custom metric
func (mc *MetricsCollector) IncrementCustomMetric(name string) {
	mc.customMu.RLock()
	metric, exists := mc.customMetrics[name]
	mc.customMu.RUnlock()

	if !exists {
		mc.customMu.Lock()
		metric = &atomic.Uint64{}
		mc.customMetrics[name] = metric
		mc.customMu.Unlock()
	}

	metric.Add(1)
}

// GetMetrics returns all collected metrics
func (mc *MetricsCollector) GetMetrics() map[string]interface{} {
	avgLatency := uint64(0)
	samples := mc.latencySamples.Load()
	if samples > 0 {
		avgLatency = mc.totalLatency.Load() / samples
	}

	mc.customMu.RLock()
	customSnapshot := make(map[string]uint64)
	for name, metric := range mc.customMetrics {
		customSnapshot[name] = metric.Load()
	}
	mc.customMu.RUnlock()

	return map[string]interface{}{
		"bytes_processed":      mc.bytesProcessed.Load(),
		"chunks_processed":     mc.chunksProcessed.Load(),
		"flows_active":         mc.flowsActive.Load(),
		"avg_latency_us":       avgLatency,
		"errors":               mc.errors.Load(),
		"path_failures":        mc.pathFailures.Load(),
		"handshake_failures":   mc.handshakeFailures.Load(),
		"custom_metrics":       customSnapshot,
	}
}

// CircuitBreaker implements circuit breaker pattern for failing paths
type CircuitBreaker struct {
	mu sync.RWMutex

	// State
	state          CircuitState
	failureCount   int
	lastFailure    time.Time
	lastSuccess    time.Time

	// Thresholds
	failureThreshold int
	timeout          time.Duration
	halfOpenTimeout  time.Duration

	logger *zap.Logger
}

// CircuitState represents circuit breaker state
type CircuitState int

const (
	CircuitClosed CircuitState = iota   // Normal operation
	CircuitOpen                         // Blocking requests
	CircuitHalfOpen                     // Testing recovery
)

func (cs CircuitState) String() string {
	switch cs {
	case CircuitClosed:
		return "Closed"
	case CircuitOpen:
		return "Open"
	case CircuitHalfOpen:
		return "HalfOpen"
	default:
		return "Unknown"
	}
}

// NewCircuitBreaker creates a new circuit breaker
func NewCircuitBreaker(failureThreshold int, timeout time.Duration, logger *zap.Logger) *CircuitBreaker {
	return &CircuitBreaker{
		state:            CircuitClosed,
		failureThreshold: failureThreshold,
		timeout:          timeout,
		halfOpenTimeout:  timeout / 2,
		logger:           logger,
	}
}

// Call executes operation through circuit breaker
func (cb *CircuitBreaker) Call(ctx context.Context, operation func() error) error {
	cb.mu.Lock()

	// Check state
	switch cb.state {
	case CircuitOpen:
		// Check if timeout elapsed
		if time.Since(cb.lastFailure) >= cb.timeout {
			cb.state = CircuitHalfOpen
			cb.logger.Info("circuit breaker transitioning to half-open")
		} else {
			cb.mu.Unlock()
			return ErrCircuitOpen
		}

	case CircuitHalfOpen:
		// Allow one request through to test
		// No action needed here

	case CircuitClosed:
		// Normal operation
	}

	cb.mu.Unlock()

	// Execute operation
	err := operation()

	cb.mu.Lock()
	defer cb.mu.Unlock()

	if err != nil {
		cb.recordFailure()
	} else {
		cb.recordSuccess()
	}

	return err
}

// recordFailure records a failure
func (cb *CircuitBreaker) recordFailure() {
	cb.failureCount++
	cb.lastFailure = time.Now()

	if cb.state == CircuitHalfOpen {
		// Failed in half-open → back to open
		cb.state = CircuitOpen
		cb.logger.Warn("circuit breaker reopened after half-open failure")
	} else if cb.failureCount >= cb.failureThreshold {
		// Too many failures → open
		cb.state = CircuitOpen
		cb.logger.Warn("circuit breaker opened",
			zap.Int("failures", cb.failureCount),
		)
	}
}

// recordSuccess records a success
func (cb *CircuitBreaker) recordSuccess() {
	cb.lastSuccess = time.Now()

	if cb.state == CircuitHalfOpen {
		// Success in half-open → close
		cb.state = CircuitClosed
		cb.failureCount = 0
		cb.logger.Info("circuit breaker closed after successful half-open test")
	} else if cb.state == CircuitClosed {
		// Reset failure count on success
		cb.failureCount = 0
	}
}

// GetState returns current circuit breaker state
func (cb *CircuitBreaker) GetState() CircuitState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.state
}

// RateLimiter implements token bucket rate limiting
type RateLimiter struct {
	mu sync.Mutex

	// Token bucket
	capacity      int
	tokens        int
	refillRate    int           // tokens per second
	lastRefill    time.Time

	logger *zap.Logger
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter(capacity, refillRate int, logger *zap.Logger) *RateLimiter {
	return &RateLimiter{
		capacity:   capacity,
		tokens:     capacity,
		refillRate: refillRate,
		lastRefill: time.Now(),
		logger:     logger,
	}
}

// Allow checks if request is allowed
func (rl *RateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Refill tokens
	rl.refill()

	if rl.tokens > 0 {
		rl.tokens--
		return true
	}

	return false
}

// refill refills tokens based on elapsed time
func (rl *RateLimiter) refill() {
	now := time.Now()
	elapsed := now.Sub(rl.lastRefill)
	tokensToAdd := int(elapsed.Seconds() * float64(rl.refillRate))

	if tokensToAdd > 0 {
		rl.tokens += tokensToAdd
		if rl.tokens > rl.capacity {
			rl.tokens = rl.capacity
		}
		rl.lastRefill = now
	}
}

// GetTokens returns current token count
func (rl *RateLimiter) GetTokens() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.refill()
	return rl.tokens
}

// Errors
var (
	ErrCircuitOpen = &CircuitOpenError{}
	ErrRateLimited = &RateLimitError{}
)

type CircuitOpenError struct{}
func (e *CircuitOpenError) Error() string { return "circuit breaker open" }

type RateLimitError struct{}
func (e *RateLimitError) Error() string { return "rate limit exceeded" }
