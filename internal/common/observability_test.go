package common

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

func TestMetricsCollector(t *testing.T) {
	logger := zap.NewNop()
	mc := NewMetricsCollector(logger)

	// Record various metrics
	mc.RecordBytes(1024)
	mc.RecordChunk()
	mc.RecordLatency(100 * time.Microsecond)
	mc.RecordError()
	mc.RecordPathFailure()
	mc.RecordHandshakeFailure()
	mc.SetActiveFlows(5)
	mc.IncrementCustomMetric("test_metric")

	// Get metrics
	metrics := mc.GetMetrics()

	assert.Equal(t, uint64(1024), metrics["bytes_processed"])
	assert.Equal(t, uint64(1), metrics["chunks_processed"])
	assert.Equal(t, uint64(5), metrics["flows_active"])
	assert.Equal(t, uint64(100), metrics["avg_latency_us"])
	assert.Equal(t, uint64(1), metrics["errors"])
	assert.Equal(t, uint64(1), metrics["path_failures"])
	assert.Equal(t, uint64(1), metrics["handshake_failures"])

	customMetrics := metrics["custom_metrics"].(map[string]uint64)
	assert.Equal(t, uint64(1), customMetrics["test_metric"])
}

func TestCircuitBreakerStates(t *testing.T) {
	logger := zap.NewNop()
	cb := NewCircuitBreaker(3, 100*time.Millisecond, logger)

	// Test 1: Initial state is closed
	assert.Equal(t, CircuitClosed, cb.GetState())

	// Test 2: Failures trigger open
	ctx := context.Background()
	failOp := func() error { return errors.New("fail") }

	for i := 0; i < 3; i++ {
		cb.Call(ctx, failOp)
	}
	assert.Equal(t, CircuitOpen, cb.GetState())

	// Test 3: Open circuit blocks requests
	err := cb.Call(ctx, func() error { return nil })
	assert.ErrorIs(t, err, ErrCircuitOpen)

	// Test 4: After timeout, transitions to half-open
	time.Sleep(110 * time.Millisecond)
	err = cb.Call(ctx, func() error { return nil })
	assert.NoError(t, err)
	assert.Equal(t, CircuitClosed, cb.GetState())
}

func TestCircuitBreakerHalfOpenFail(t *testing.T) {
	logger := zap.NewNop()
	cb := NewCircuitBreaker(2, 50*time.Millisecond, logger)

	ctx := context.Background()

	// Trigger open
	for i := 0; i < 2; i++ {
		cb.Call(ctx, func() error { return errors.New("fail") })
	}
	assert.Equal(t, CircuitOpen, cb.GetState())

	// Wait for half-open
	time.Sleep(60 * time.Millisecond)

	// Fail in half-open → back to open
	cb.Call(ctx, func() error { return errors.New("fail") })
	assert.Equal(t, CircuitOpen, cb.GetState())
}

func TestRateLimiter(t *testing.T) {
	logger := zap.NewNop()
	rl := NewRateLimiter(10, 5, logger) // 10 capacity, 5 tokens/sec

	// Test 1: Initial capacity
	assert.Equal(t, 10, rl.GetTokens())

	// Test 2: Consume tokens
	for i := 0; i < 10; i++ {
		assert.True(t, rl.Allow())
	}
	assert.False(t, rl.Allow()) // Exhausted

	// Test 3: Refill after 1 second
	time.Sleep(1 * time.Second)
	assert.Equal(t, 5, rl.GetTokens()) // Refilled 5 tokens

	// Test 4: Capped at capacity
	time.Sleep(3 * time.Second) // Should refill 15, but capped at 10
	assert.Equal(t, 10, rl.GetTokens())
}

func TestCircuitStateString(t *testing.T) {
	assert.Equal(t, "Closed", CircuitClosed.String())
	assert.Equal(t, "Open", CircuitOpen.String())
	assert.Equal(t, "HalfOpen", CircuitHalfOpen.String())
}

func TestMetricsCollectorConcurrency(t *testing.T) {
	logger := zap.NewNop()
	mc := NewMetricsCollector(logger)

	// Concurrent metric recording
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				mc.RecordBytes(1)
				mc.RecordChunk()
				mc.IncrementCustomMetric("concurrent_test")
			}
			done <- true
		}()
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	metrics := mc.GetMetrics()
	assert.Equal(t, uint64(1000), metrics["bytes_processed"])
	assert.Equal(t, uint64(1000), metrics["chunks_processed"])

	customMetrics := metrics["custom_metrics"].(map[string]uint64)
	assert.Equal(t, uint64(1000), customMetrics["concurrent_test"])
}
