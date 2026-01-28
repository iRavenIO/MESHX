package metrics

import (
	"fmt"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.uber.org/zap"
)

// MetricsRegistry provides fire-and-forget metric emission with bounded cardinality.
//
// Security Properties:
// - Metric failures do NOT affect system behavior (fire-and-forget)
// - Label cardinality is bounded (prevents memory exhaustion)
// - No high-resolution timestamps (prevents timing attacks)
// - No peer identifiers (prevents network mapping)
//
// All metrics are Prometheus-compatible and exposed via /metrics endpoint.
type MetricsRegistry struct {
	mu      sync.RWMutex
	counters map[string]*prometheus.CounterVec
	gauges   map[string]*prometheus.GaugeVec
	logger   *zap.Logger

	// Cardinality limits
	maxLabelCardinality int // Max unique label combinations per metric
	labelCounts         map[string]int
}

// NewMetricsRegistry creates a new metrics registry.
func NewMetricsRegistry(logger *zap.Logger) *MetricsRegistry {
	return &MetricsRegistry{
		counters:            make(map[string]*prometheus.CounterVec),
		gauges:              make(map[string]*prometheus.GaugeVec),
		logger:              logger,
		maxLabelCardinality: 100, // Hard limit: max 100 unique label combinations
		labelCounts:         make(map[string]int),
	}
}

// RegisterCounter registers a new counter metric.
//
// Parameters:
// - name: Metric name (must be unique)
// - help: Human-readable description
// - labels: Label names (must be bounded set)
//
// Panics if metric already registered with different type.
func (mr *MetricsRegistry) RegisterCounter(name string, help string, labels []string) {
	mr.mu.Lock()
	defer mr.mu.Unlock()

	if _, exists := mr.counters[name]; exists {
		return // Already registered
	}

	counter := promauto.NewCounterVec(prometheus.CounterOpts{
		Name: name,
		Help: help,
	}, labels)

	mr.counters[name] = counter
	mr.logger.Debug("Registered counter metric",
		zap.String("name", name),
		zap.Strings("labels", labels))
}

// RegisterGauge registers a new gauge metric.
func (mr *MetricsRegistry) RegisterGauge(name string, help string, labels []string) {
	mr.mu.Lock()
	defer mr.mu.Unlock()

	if _, exists := mr.gauges[name]; exists {
		return // Already registered
	}

	gauge := promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: name,
		Help: help,
	}, labels)

	mr.gauges[name] = gauge
	mr.logger.Debug("Registered gauge metric",
		zap.String("name", name),
		zap.Strings("labels", labels))
}

// IncrementCounter increments a counter metric (fire-and-forget).
//
// CRITICAL: This function MUST NOT return errors or panic.
// Metric failures are logged but do NOT affect caller.
func (mr *MetricsRegistry) IncrementCounter(name string, labels prometheus.Labels) {
	mr.incrementCounterBy(name, labels, 1.0)
}

// IncrementCounterBy increments a counter by a specific amount.
func (mr *MetricsRegistry) incrementCounterBy(name string, labels prometheus.Labels, value float64) {
	mr.mu.RLock()
	counter, exists := mr.counters[name]
	mr.mu.RUnlock()

	if !exists {
		mr.logger.Debug("Counter metric not registered (skipping)",
			zap.String("name", name))
		return
	}

	// Check cardinality bounds
	if !mr.checkCardinality(name, labels) {
		mr.logger.Warn("Metric cardinality limit exceeded (skipping)",
			zap.String("name", name),
			zap.Int("limit", mr.maxLabelCardinality))
		return
	}

	// Fire-and-forget: emit metric, catch panics
	func() {
		defer func() {
			if r := recover(); r != nil {
				mr.logger.Debug("Metric emission panicked (recovered)",
					zap.String("name", name),
					zap.Any("panic", r))
			}
		}()

		counter.With(labels).Add(value)
	}()
}

// SetGauge sets a gauge metric value (fire-and-forget).
func (mr *MetricsRegistry) SetGauge(name string, labels prometheus.Labels, value float64) {
	mr.mu.RLock()
	gauge, exists := mr.gauges[name]
	mr.mu.RUnlock()

	if !exists {
		mr.logger.Debug("Gauge metric not registered (skipping)",
			zap.String("name", name))
		return
	}

	// Check cardinality bounds
	if !mr.checkCardinality(name, labels) {
		mr.logger.Warn("Metric cardinality limit exceeded (skipping)",
			zap.String("name", name),
			zap.Int("limit", mr.maxLabelCardinality))
		return
	}

	// Fire-and-forget: emit metric, catch panics
	func() {
		defer func() {
			if r := recover(); r != nil {
				mr.logger.Debug("Metric emission panicked (recovered)",
					zap.String("name", name),
					zap.Any("panic", r))
			}
		}()

		gauge.With(labels).Set(value)
	}()
}

// checkCardinality checks if label combination is within cardinality bounds.
// Returns false if limit exceeded (metric should be skipped).
func (mr *MetricsRegistry) checkCardinality(name string, labels prometheus.Labels) bool {
	// Build label key
	labelKey := buildLabelKey(name, labels)

	mr.mu.Lock()
	defer mr.mu.Unlock()

	// Check if we've seen this label combination before
	if _, exists := mr.labelCounts[labelKey]; exists {
		return true // Already tracked, allow
	}

	// Count unique label combinations for this metric
	metricPrefix := name + ":"
	count := 0
	for key := range mr.labelCounts {
		if len(key) >= len(metricPrefix) && key[:len(metricPrefix)] == metricPrefix {
			count++
		}
	}

	// Check limit
	if count >= mr.maxLabelCardinality {
		return false // Limit exceeded
	}

	// Track new label combination
	mr.labelCounts[labelKey] = 1
	return true
}

// buildLabelKey creates a unique key for label combination.
func buildLabelKey(name string, labels prometheus.Labels) string {
	key := name + ":"
	for k, v := range labels {
		key += fmt.Sprintf("%s=%s,", k, v)
	}
	return key
}

// Global registry instance
var globalRegistry *MetricsRegistry
var once sync.Once

// InitGlobalRegistry initializes the global metrics registry.
// This should be called once during node startup.
func InitGlobalRegistry(logger *zap.Logger) {
	once.Do(func() {
		globalRegistry = NewMetricsRegistry(logger)
		registerAllMetrics(globalRegistry)
	})
}

// GetGlobalRegistry returns the global metrics registry.
func GetGlobalRegistry() *MetricsRegistry {
	return globalRegistry
}

// registerAllMetrics registers all MESHX metrics.
func registerAllMetrics(mr *MetricsRegistry) {
	// Session Enforcement Metrics
	mr.RegisterCounter(
		"meshx_session_admission_total",
		"Total session admission attempts",
		[]string{"decision"},
	)

	mr.RegisterGauge(
		"meshx_active_sessions",
		"Current number of active sessions",
		[]string{},
	)

	mr.RegisterCounter(
		"meshx_session_termination_total",
		"Total session terminations",
		[]string{"reason"},
	)

	mr.RegisterCounter(
		"meshx_identity_cache_operations_total",
		"Identity cache operations",
		[]string{"operation"},
	)

	// Recovery Metrics
	mr.RegisterCounter(
		"meshx_recovery_attempts_total",
		"Total recovery attempts",
		[]string{"result"},
	)

	mr.RegisterCounter(
		"meshx_recovery_cycles_total",
		"Recovery cycles executed",
		[]string{"approach"},
	)

	mr.RegisterCounter(
		"meshx_recovery_connection_attempts_total",
		"Recovery connection attempts",
		[]string{"result"},
	)

	mr.RegisterGauge(
		"meshx_recovery_active",
		"Recovery state (0=inactive, 1=active)",
		[]string{},
	)

	mr.RegisterCounter(
		"meshx_recovery_budget_consumed",
		"Recovery budget consumption",
		[]string{"type"},
	)

	// Cache & Data Structure Metrics
	mr.RegisterCounter(
		"meshx_peer_cache_operations_total",
		"Persistent peer cache operations",
		[]string{"operation"},
	)

	mr.RegisterCounter(
		"meshx_suggestion_cache_operations_total",
		"Suggestion cache operations",
		[]string{"operation"},
	)

	mr.RegisterGauge(
		"meshx_suggestion_quality",
		"Distribution of suggestion quality scores",
		[]string{"source", "quality_bin"},
	)

	mr.RegisterGauge(
		"meshx_cache_size",
		"Current size of various caches",
		[]string{"cache"},
	)

	// Protocol & Message Metrics
	mr.RegisterCounter(
		"meshx_messages_processed_total",
		"Message processing outcomes",
		[]string{"type", "result"},
	)

	mr.RegisterCounter(
		"meshx_encryption_operations_total",
		"Message encryption/decryption operations",
		[]string{"operation", "result"},
	)

	// Health & Diagnostics
	mr.RegisterGauge(
		"meshx_node_health",
		"Per-component health status (0=unhealthy, 1=healthy)",
		[]string{"component"},
	)

	mr.RegisterGauge(
		"meshx_enforcement_enabled",
		"Enforcement subsystem status (0=disabled, 1=enabled)",
		[]string{"type"},
	)

	mr.RegisterGauge(
		"meshx_config_valid",
		"Configuration validation status (0=invalid, 1=valid)",
		[]string{"subsystem"},
	)
}

// Helper functions for common metrics

// SessionAdmitted increments session admission counter (admit).
func SessionAdmitted() {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_session_admission_total", prometheus.Labels{
		"decision": "admit",
	})
}

// SessionDenied increments session admission counter (deny with reason).
func SessionDenied(reason string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_session_admission_total", prometheus.Labels{
		"decision": reason,
	})
}

// SetActiveSessions sets the active sessions gauge.
func SetActiveSessions(count int) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.SetGauge("meshx_active_sessions", prometheus.Labels{}, float64(count))
}

// SessionTerminated increments session termination counter.
func SessionTerminated(reason string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_session_termination_total", prometheus.Labels{
		"reason": reason,
	})
}

// IdentityCacheOperation records an identity cache operation.
func IdentityCacheOperation(operation string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_identity_cache_operations_total", prometheus.Labels{
		"operation": operation,
	})
}

// RecoveryAttempt records a recovery attempt result.
func RecoveryAttempt(result string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_recovery_attempts_total", prometheus.Labels{
		"result": result,
	})
}

// RecoveryCycle records a recovery cycle execution.
func RecoveryCycle(approach string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_recovery_cycles_total", prometheus.Labels{
		"approach": approach,
	})
}

// RecoveryConnectionAttempt records a recovery connection attempt.
func RecoveryConnectionAttempt(result string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_recovery_connection_attempts_total", prometheus.Labels{
		"result": result,
	})
}

// SetRecoveryActive sets the recovery active state.
func SetRecoveryActive(active bool) {
	if globalRegistry == nil {
		return
	}
	value := 0.0
	if active {
		value = 1.0
	}
	globalRegistry.SetGauge("meshx_recovery_active", prometheus.Labels{}, value)
}

// MessageProcessed records a message processing outcome.
func MessageProcessed(msgType string, result string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_messages_processed_total", prometheus.Labels{
		"type":   msgType,
		"result": result,
	})
}

// EncryptionOperation records an encryption/decryption operation.
func EncryptionOperation(operation string, result string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_encryption_operations_total", prometheus.Labels{
		"operation": operation,
		"result":    result,
	})
}

// SetNodeHealth sets a component health status.
func SetNodeHealth(component string, healthy bool) {
	if globalRegistry == nil {
		return
	}
	value := 0.0
	if healthy {
		value = 1.0
	}
	globalRegistry.SetGauge("meshx_node_health", prometheus.Labels{
		"component": component,
	}, value)
}

// SetEnforcementEnabled sets enforcement subsystem status.
func SetEnforcementEnabled(enforcementType string, enabled bool) {
	if globalRegistry == nil {
		return
	}
	value := 0.0
	if enabled {
		value = 1.0
	}
	globalRegistry.SetGauge("meshx_enforcement_enabled", prometheus.Labels{
		"type": enforcementType,
	}, value)
}

// SetCacheSize sets cache size gauge.
func SetCacheSize(cacheName string, size int) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.SetGauge("meshx_cache_size", prometheus.Labels{
		"cache": cacheName,
	}, float64(size))
}

// PeerCacheOperation increments peer cache operation counter.
func PeerCacheOperation(operation string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_peer_cache_operations_total", prometheus.Labels{
		"operation": operation,
	})
}

// SuggestionCacheOperation increments suggestion cache operation counter.
func SuggestionCacheOperation(operation string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_suggestion_cache_operations_total", prometheus.Labels{
		"operation": operation,
	})
}

// RecoveryBudgetConsumed increments recovery budget consumption counter.
func RecoveryBudgetConsumed(budgetType string) {
	if globalRegistry == nil {
		return
	}
	globalRegistry.IncrementCounter("meshx_recovery_budget_consumed", prometheus.Labels{
		"type": budgetType,
	})
}
