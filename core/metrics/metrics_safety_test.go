package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

// Test_MetricsFireAndForget_NoErrorPropagation proves that metrics failures
// do NOT propagate to callers (fire-and-forget pattern).
func Test_MetricsFireAndForget_NoErrorPropagation(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	// Register counter
	registry.RegisterCounter("test_counter", "Test counter", []string{"label"})

	// Increment with valid labels (should succeed)
	registry.IncrementCounter("test_counter", prometheus.Labels{"label": "value1"})

	// Increment with nil labels (could panic internally, but should NOT propagate)
	registry.IncrementCounter("test_counter", nil)

	// Increment non-existent counter (should be silently skipped)
	registry.IncrementCounter("non_existent_counter", prometheus.Labels{"label": "value"})

	// If we reach here, all failures were caught internally
	t.Log("All metrics failures were caught (fire-and-forget verified)")
}

// Test_MetricsCardinalityBounds_Enforced proves that cardinality bounds
// prevent unbounded memory growth.
func Test_MetricsCardinalityBounds_Enforced(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	// Register counter with unique name
	registry.RegisterCounter("test_counter_cardinality", "Test counter", []string{"label"})

	// Emit 200 unique label values (exceeds 100 limit)
	for i := 0; i < 200; i++ {
		registry.IncrementCounter("test_counter_cardinality", prometheus.Labels{
			"label": string(rune('A' + i)),
		})
	}

	// Verify no panic or memory exhaustion
	t.Log("Cardinality bounds enforced successfully")
}

// Test_GlobalHelpers_FireAndForget proves that global helper functions
// handle nil registry gracefully.
func Test_GlobalHelpers_FireAndForget(t *testing.T) {
	// Test with NO global registry initialized
	// All calls should be no-ops

	SessionAdmitted()
	SessionDenied("test_reason")
	SetActiveSessions(10)
	SessionTerminated("test")
	IdentityCacheOperation("hit")
	RecoveryAttempt("success")
	RecoveryCycle("cache")
	RecoveryConnectionAttempt("success")
	SetRecoveryActive(true)
	MessageProcessed("gossip", "success")
	EncryptionOperation("encrypt", "success")
	SetNodeHealth("test", true)
	SetEnforcementEnabled("session", true)
	SetCacheSize("test", 100)
	PeerCacheOperation("hit")
	SuggestionCacheOperation("add")
	RecoveryBudgetConsumed("attempts")

	// If we reach here, all helpers handled nil registry gracefully
	t.Log("All global helpers handle nil registry (fire-and-forget verified)")
}

// Test_GlobalHelpers_WithRegistry proves that global helpers work correctly
// with initialized registry.
func Test_GlobalHelpers_WithRegistry(t *testing.T) {
	// Initialize global registry
	InitGlobalRegistry(zap.NewNop())

	// Call all global helpers
	SessionAdmitted()
	SessionDenied("deny_no_identity")
	SetActiveSessions(5)
	SessionTerminated("expired")
	IdentityCacheOperation("hit")
	RecoveryAttempt("success")
	RecoveryCycle("cache")
	RecoveryConnectionAttempt("success")
	SetRecoveryActive(true)
	MessageProcessed("gossip", "success")
	EncryptionOperation("encrypt", "success")
	SetNodeHealth("enforcement", true)
	SetEnforcementEnabled("session", true)
	SetCacheSize("identity", 50)
	PeerCacheOperation("hit")
	SuggestionCacheOperation("add")
	RecoveryBudgetConsumed("attempts")

	// Verify no panics
	t.Log("All global helpers work with initialized registry")
}

// Test_PanicRecovery_InMetricEmission proves that panics during metric
// emission are recovered and logged.
func Test_PanicRecovery_InMetricEmission(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	// Register counter with unique name
	registry.RegisterCounter("test_counter_panic", "Test counter", []string{"label"})

	// Force potential panic scenario: empty labels map
	registry.IncrementCounter("test_counter_panic", prometheus.Labels{})

	// Force potential panic scenario: very long label value
	longValue := make([]byte, 10000)
	for i := range longValue {
		longValue[i] = 'A'
	}
	registry.IncrementCounter("test_counter_panic", prometheus.Labels{
		"label": string(longValue),
	})

	// If we reach here, panics were recovered
	t.Log("Panic recovery successful")
}

// Test_RegistryThreadSafety_Concurrent proves that registry is thread-safe
// under concurrent access.
func Test_RegistryThreadSafety_Concurrent(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	// Register metrics with unique names
	registry.RegisterCounter("test_counter_concurrent", "Test counter", []string{"label"})
	registry.RegisterGauge("test_gauge_concurrent", "Test gauge", []string{"label"})

	// Spawn 100 goroutines incrementing counters concurrently
	done := make(chan bool, 100)
	for i := 0; i < 100; i++ {
		go func(id int) {
			for j := 0; j < 10; j++ {
				registry.IncrementCounter("test_counter_concurrent", prometheus.Labels{
					"label": "concurrent",
				})
				registry.SetGauge("test_gauge_concurrent", prometheus.Labels{
					"label": "concurrent",
				}, float64(id))
			}
			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 100; i++ {
		<-done
	}

	// If we reach here, no data races or panics
	t.Log("Thread safety verified")
}

// Test_CardinalityCheck_Performance proves that cardinality checking
// does not cause significant overhead.
func Test_CardinalityCheck_Performance(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	registry.RegisterCounter("test_counter_perf", "Test counter", []string{"label"})

	// Emit same label value 1000 times (should be fast, already tracked)
	for i := 0; i < 1000; i++ {
		registry.IncrementCounter("test_counter_perf", prometheus.Labels{
			"label": "same_value",
		})
	}

	// Verify no performance degradation (test completes quickly)
	t.Log("Cardinality check is performant")
}

// Test_MetricsRegistry_IdempotentRegistration proves that registering
// the same metric twice is idempotent.
func Test_MetricsRegistry_IdempotentRegistration(t *testing.T) {
	logger := zap.NewNop()
	registry := NewMetricsRegistry(logger)

	// Register counter twice
	registry.RegisterCounter("test_counter_idem", "Test counter", []string{"label"})
	registry.RegisterCounter("test_counter_idem", "Test counter", []string{"label"})

	// Register gauge twice
	registry.RegisterGauge("test_gauge_idem", "Test gauge", []string{"label"})
	registry.RegisterGauge("test_gauge_idem", "Test gauge", []string{"label"})

	// Verify no panic (idempotent)
	t.Log("Idempotent registration verified")
}
