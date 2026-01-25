package tuning

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestGenerateReport(t *testing.T) {
	before := DefaultParameters()

	// Simulate some tuning
	after := &ParameterRecommendations{
		MaxStateChangesPerWindow: 6, // Changed from 5
		StateChangeWindow:        60 * time.Second,
		ProbeIntervalNormal:      30 * time.Second,
		ProbeIntervalDegraded:    5 * time.Second, // Changed from 10s
		GossipP0BurstDuration:    30 * time.Second,
		GossipP1FanoutSize:       8,
		GossipP2FanoutSize:       4, // Changed from 3
		DialBackoffInitial:       2 * time.Second, // Changed from 1s
		DialBackoffMax:           120 * time.Second, // Changed from 60s
		ReconnectBackoffInitial:  2 * time.Second,
		ProbeBackoffInitial:      5 * time.Second,
		GossipQueueLimit:         10000,
		ZombieBufferLimit:        100,
		RetryQueueLimit:          1000,
		SessionCacheLimit:        1000,
		PathCacheLimit:           100,
		CircuitBreakerThreshold:  2, // Changed from 3
		CircuitBreakerTimeout:    3 * time.Second, // Changed from 5s
		Justification: map[string]string{
			"hysteresis":       "Increased max state changes from 5 to 6 (P95 oscillation: 5.1)",
			"probe_intervals":  "Increased degraded probe frequency to 5s (median recovery: 75s - need faster path discovery)",
			"gossip_fanout":    "Increased P2 fanout to 4 (P95 bandwidth: 0.4 MB/s - room for more)",
			"dial_backoff":     "Increased dial backoff to 2s-120s (avg rate: 45/min - too aggressive)",
			"queue_limits":     "Kept gossip queue limit at 10000 (observed max P0: 150 - adequate)",
			"circuit_breaker":  "Tightened circuit breaker to 2 failures / 3s timeout (fast failover: 1.2s)",
		},
	}

	report := GenerateReport(before, after)

	// Check report structure
	assert.Contains(t, report, "# Phase X D4: Threshold & Policy Tuning Report")
	assert.Contains(t, report, "## Executive Summary")
	assert.Contains(t, report, "## Parameter Changes")
	assert.Contains(t, report, "## Detailed Justifications")
	assert.Contains(t, report, "## Recommended Configuration")
	assert.Contains(t, report, "## Validation")

	// Check changed parameters mentioned
	assert.Contains(t, report, "Max State Changes Per Window")
	assert.Contains(t, report, "Degraded Probe Interval")
	assert.Contains(t, report, "P2 Fanout Size")
	assert.Contains(t, report, "Dial Backoff")
	assert.Contains(t, report, "Circuit Breaker")

	// Check justifications included
	assert.Contains(t, report, "Increased max state changes from 5 to 6")
	assert.Contains(t, report, "Increased degraded probe frequency")
	assert.Contains(t, report, "Tightened circuit breaker")

	// Check YAML config generated
	assert.Contains(t, report, "```yaml")
	assert.Contains(t, report, "max_state_changes_per_window: 6")
	assert.Contains(t, report, "interval_degraded_seconds: 5")
	assert.Contains(t, report, "p2_fanout_size: 4")
}

func TestGenerateSummary(t *testing.T) {
	before := DefaultParameters()
	after := DefaultParameters()

	// Change a few parameters
	after.MaxStateChangesPerWindow = 6
	after.ProbeIntervalDegraded = 5 * time.Second
	after.GossipP2FanoutSize = 4

	summary := generateSummary(before, after)

	// Should mention number of changes
	assert.Contains(t, summary, "3 parameter changes")
	assert.Contains(t, summary, "9 parameters kept")

	// Should include key points
	assert.Contains(t, summary, "data-driven")
	assert.Contains(t, summary, "Key Changes")
}

func TestCompareParameter_Unchanged(t *testing.T) {
	result := compareParameter("Test Param", "100", "100", "")

	assert.Contains(t, result, "unchanged")
	assert.Contains(t, result, "100")
	assert.NotContains(t, result, "→")
}

func TestCompareParameter_Changed(t *testing.T) {
	result := compareParameter("Test Param", "100", "150", "Increased due to test")

	assert.Contains(t, result, "100")
	assert.Contains(t, result, "→")
	assert.Contains(t, result, "150")
	assert.Contains(t, result, "Increased due to test")
}

func TestGenerateJustifications(t *testing.T) {
	params := &ParameterRecommendations{
		Justification: map[string]string{
			"hysteresis":       "Test hysteresis justification",
			"probe_intervals":  "Test probe justification",
			"gossip_fanout":    "Test gossip justification",
			"dial_backoff":     "Test retry justification",
			"queue_limits":     "Test queue justification",
			"circuit_breaker":  "Test circuit breaker justification",
		},
	}

	justifications := generateJustifications(params)

	// Should have all categories
	assert.Contains(t, justifications, "### Hysteresis")
	assert.Contains(t, justifications, "### Probe Intervals")
	assert.Contains(t, justifications, "### Gossip")
	assert.Contains(t, justifications, "### Retries")
	assert.Contains(t, justifications, "### Queues")
	assert.Contains(t, justifications, "### Circuit Breaker")

	// Should have all justifications
	assert.Contains(t, justifications, "Test hysteresis justification")
	assert.Contains(t, justifications, "Test probe justification")
	assert.Contains(t, justifications, "Test gossip justification")
}

func TestGenerateConfigYAML(t *testing.T) {
	params := &ParameterRecommendations{
		MaxStateChangesPerWindow: 6,
		StateChangeWindow:        60 * time.Second,
		ProbeIntervalNormal:      30 * time.Second,
		ProbeIntervalDegraded:    5 * time.Second,
		GossipP0BurstDuration:    30 * time.Second,
		GossipP1FanoutSize:       8,
		GossipP2FanoutSize:       4,
		DialBackoffInitial:       2 * time.Second,
		DialBackoffMax:           120 * time.Second,
		ReconnectBackoffInitial:  2 * time.Second,
		ProbeBackoffInitial:      5 * time.Second,
		GossipQueueLimit:         10000,
		ZombieBufferLimit:        100,
		RetryQueueLimit:          1000,
		SessionCacheLimit:        1000,
		PathCacheLimit:           100,
		CircuitBreakerThreshold:  2,
		CircuitBreakerTimeout:    3 * time.Second,
	}

	yaml := generateConfigYAML(params)

	// Check YAML structure
	assert.Contains(t, yaml, "```yaml")
	assert.Contains(t, yaml, "hysteresis:")
	assert.Contains(t, yaml, "probing:")
	assert.Contains(t, yaml, "gossip:")
	assert.Contains(t, yaml, "retries:")
	assert.Contains(t, yaml, "buffers:")
	assert.Contains(t, yaml, "circuit_breaker:")

	// Check values
	assert.Contains(t, yaml, "max_state_changes_per_window: 6")
	assert.Contains(t, yaml, "interval_degraded_seconds: 5")
	assert.Contains(t, yaml, "p2_fanout_size: 4")
	assert.Contains(t, yaml, "dial_backoff_initial_ms: 2000")
	assert.Contains(t, yaml, "failure_threshold: 2")
}

func TestGenerateReport_ManyChanges(t *testing.T) {
	before := DefaultParameters()
	after := DefaultParameters()

	// Change all tunable parameters
	after.MaxStateChangesPerWindow = 7
	after.ProbeIntervalNormal = 25 * time.Second
	after.ProbeIntervalDegraded = 8 * time.Second
	after.GossipP1FanoutSize = 10
	after.GossipP2FanoutSize = 2
	after.DialBackoffInitial = 500 * time.Millisecond
	after.DialBackoffMax = 30 * time.Second
	after.ReconnectBackoffInitial = 1 * time.Second
	after.GossipQueueLimit = 20000
	after.ZombieBufferLimit = 150
	after.RetryQueueLimit = 1500
	after.CircuitBreakerThreshold = 5
	after.CircuitBreakerTimeout = 10 * time.Second

	// Add justifications
	after.Justification = map[string]string{
		"hysteresis":       "Test 1",
		"probe_intervals":  "Test 2",
		"gossip_fanout":    "Test 3",
		"dial_backoff":     "Test 4",
		"queue_limits":     "Test 5",
		"circuit_breaker":  "Test 6",
	}

	report := GenerateReport(before, after)

	// Count changes mentioned in summary
	lines := strings.Split(report, "\n")
	summaryStarted := false
	for _, line := range lines {
		if strings.Contains(line, "## Executive Summary") {
			summaryStarted = true
		}
		if summaryStarted && strings.Contains(line, "12 parameter changes") {
			// All 12 tunable params changed
			return
		}
	}

	t.Error("Expected to find '12 parameter changes' in summary")
}
