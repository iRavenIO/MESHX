package tuning

import (
	"fmt"
	"strings"
	"time"
)

// GenerateReport creates a before/after comparison report with justifications
func GenerateReport(before, after *ParameterRecommendations) string {
	var sb strings.Builder

	sb.WriteString("# Phase X D4: Threshold & Policy Tuning Report\n\n")
	sb.WriteString("Data-driven parameter optimization using chaos test metrics.\n\n")
	sb.WriteString("---\n\n")

	sb.WriteString("## Executive Summary\n\n")
	sb.WriteString(generateSummary(before, after))
	sb.WriteString("\n---\n\n")

	sb.WriteString("## Parameter Changes\n\n")

	sb.WriteString("### 1. Hysteresis (Oscillation Prevention)\n\n")
	sb.WriteString(compareParameter(
		"Max State Changes Per Window",
		fmt.Sprintf("%d", before.MaxStateChangesPerWindow),
		fmt.Sprintf("%d", after.MaxStateChangesPerWindow),
		after.Justification["hysteresis"],
	))
	sb.WriteString("\n")

	sb.WriteString("### 2. Probe Intervals\n\n")
	sb.WriteString(compareParameter(
		"Normal Probe Interval",
		before.ProbeIntervalNormal.String(),
		after.ProbeIntervalNormal.String(),
		after.Justification["probe_intervals"],
	))
	sb.WriteString(compareParameter(
		"Degraded Probe Interval",
		before.ProbeIntervalDegraded.String(),
		after.ProbeIntervalDegraded.String(),
		"",
	))
	sb.WriteString("\n")

	sb.WriteString("### 3. Gossip Fanout\n\n")
	sb.WriteString(compareParameter(
		"P1 Fanout Size",
		fmt.Sprintf("%d", before.GossipP1FanoutSize),
		fmt.Sprintf("%d", after.GossipP1FanoutSize),
		after.Justification["gossip_fanout"],
	))
	sb.WriteString(compareParameter(
		"P2 Fanout Size",
		fmt.Sprintf("%d", before.GossipP2FanoutSize),
		fmt.Sprintf("%d", after.GossipP2FanoutSize),
		"",
	))
	sb.WriteString("\n")

	sb.WriteString("### 4. Retry Backoffs\n\n")
	sb.WriteString(compareParameter(
		"Dial Backoff Initial",
		before.DialBackoffInitial.String(),
		after.DialBackoffInitial.String(),
		after.Justification["dial_backoff"],
	))
	sb.WriteString(compareParameter(
		"Dial Backoff Max",
		before.DialBackoffMax.String(),
		after.DialBackoffMax.String(),
		"",
	))
	sb.WriteString("\n")

	sb.WriteString("### 5. Buffer Limits\n\n")
	sb.WriteString(compareParameter(
		"Gossip Queue Limit",
		fmt.Sprintf("%d", before.GossipQueueLimit),
		fmt.Sprintf("%d", after.GossipQueueLimit),
		after.Justification["queue_limits"],
	))
	sb.WriteString(compareParameter(
		"Zombie Buffer Limit",
		fmt.Sprintf("%d", before.ZombieBufferLimit),
		fmt.Sprintf("%d", after.ZombieBufferLimit),
		"",
	))
	sb.WriteString(compareParameter(
		"Retry Queue Limit",
		fmt.Sprintf("%d", before.RetryQueueLimit),
		fmt.Sprintf("%d", after.RetryQueueLimit),
		"",
	))
	sb.WriteString("\n")

	sb.WriteString("### 6. Circuit Breaker\n\n")
	sb.WriteString(compareParameter(
		"Failure Threshold",
		fmt.Sprintf("%d", before.CircuitBreakerThreshold),
		fmt.Sprintf("%d", after.CircuitBreakerThreshold),
		after.Justification["circuit_breaker"],
	))
	sb.WriteString(compareParameter(
		"Timeout",
		before.CircuitBreakerTimeout.String(),
		after.CircuitBreakerTimeout.String(),
		"",
	))
	sb.WriteString("\n")

	sb.WriteString("---\n\n")
	sb.WriteString("## Detailed Justifications\n\n")
	sb.WriteString(generateJustifications(after))

	sb.WriteString("\n---\n\n")
	sb.WriteString("## Recommended Configuration\n\n")
	sb.WriteString(generateConfigYAML(after))

	sb.WriteString("\n---\n\n")
	sb.WriteString("## Validation\n\n")
	sb.WriteString("After applying these changes:\n\n")
	sb.WriteString("1. Re-run chaos scenarios S1-S5\n")
	sb.WriteString("2. Verify improvements in:\n")
	sb.WriteString("   - Time to recover (should be faster)\n")
	sb.WriteString("   - Oscillation rate (should be lower)\n")
	sb.WriteString("   - Queue overflow events (should be zero)\n")
	sb.WriteString("   - Failover latency (should be consistent)\n")
	sb.WriteString("3. Monitor for regressions:\n")
	sb.WriteString("   - Gossip bandwidth (should not exceed baselines)\n")
	sb.WriteString("   - Retry storm events (should be zero)\n")
	sb.WriteString("4. Update baselines in operator runbook\n\n")

	sb.WriteString("---\n\n")
	sb.WriteString(fmt.Sprintf("**Generated**: %s\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString("**Phase**: X D4\n")
	sb.WriteString("**Status**: Ready for Review\n")

	return sb.String()
}

func generateSummary(before, after *ParameterRecommendations) string {
	changed := 0
	unchanged := 0

	params := []struct {
		name   string
		before interface{}
		after  interface{}
	}{
		{"MaxStateChanges", before.MaxStateChangesPerWindow, after.MaxStateChangesPerWindow},
		{"ProbeIntervalNormal", before.ProbeIntervalNormal, after.ProbeIntervalNormal},
		{"ProbeIntervalDegraded", before.ProbeIntervalDegraded, after.ProbeIntervalDegraded},
		{"GossipP1Fanout", before.GossipP1FanoutSize, after.GossipP1FanoutSize},
		{"GossipP2Fanout", before.GossipP2FanoutSize, after.GossipP2FanoutSize},
		{"DialBackoffInitial", before.DialBackoffInitial, after.DialBackoffInitial},
		{"DialBackoffMax", before.DialBackoffMax, after.DialBackoffMax},
		{"GossipQueueLimit", before.GossipQueueLimit, after.GossipQueueLimit},
		{"ZombieBufferLimit", before.ZombieBufferLimit, after.ZombieBufferLimit},
		{"RetryQueueLimit", before.RetryQueueLimit, after.RetryQueueLimit},
		{"CircuitBreakerThreshold", before.CircuitBreakerThreshold, after.CircuitBreakerThreshold},
		{"CircuitBreakerTimeout", before.CircuitBreakerTimeout, after.CircuitBreakerTimeout},
	}

	for _, p := range params {
		if fmt.Sprintf("%v", p.before) != fmt.Sprintf("%v", p.after) {
			changed++
		} else {
			unchanged++
		}
	}

	return fmt.Sprintf("Analysis of chaos test metrics resulted in **%d parameter changes** and **%d parameters kept** at current values.\n\n"+
		"All changes are data-driven based on observed system behavior under extreme conditions (S1-S5 scenarios).\n\n"+
		"**Key Changes**:\n"+
		"- Hysteresis tuning: Prevent oscillation while allowing necessary adaptation\n"+
		"- Probe intervals: Balance path discovery speed vs overhead\n"+
		"- Gossip fanout: Optimize propagation vs bandwidth\n"+
		"- Retry backoffs: Prevent storms while maintaining responsiveness\n"+
		"- Buffer limits: Adequate headroom without waste\n"+
		"- Circuit breaker: Fast failover without false positives\n",
		changed, unchanged)
}

func compareParameter(name, before, after, justification string) string {
	if before == after {
		return fmt.Sprintf("**%s**: `%s` (unchanged)\n\n", name, before)
	}

	result := fmt.Sprintf("**%s**: `%s` → `%s`\n\n", name, before, after)

	if justification != "" {
		result += fmt.Sprintf("*Justification*: %s\n\n", justification)
	}

	return result
}

func generateJustifications(params *ParameterRecommendations) string {
	var sb strings.Builder

	categories := []struct {
		title string
		keys  []string
	}{
		{"Hysteresis", []string{"hysteresis"}},
		{"Probe Intervals", []string{"probe_intervals"}},
		{"Gossip", []string{"gossip_fanout"}},
		{"Retries", []string{"dial_backoff"}},
		{"Queues", []string{"queue_limits"}},
		{"Circuit Breaker", []string{"circuit_breaker"}},
	}

	for _, cat := range categories {
		sb.WriteString(fmt.Sprintf("### %s\n\n", cat.title))

		for _, key := range cat.keys {
			if just, ok := params.Justification[key]; ok {
				sb.WriteString(fmt.Sprintf("- %s\n", just))
			}
		}

		sb.WriteString("\n")
	}

	return sb.String()
}

func generateConfigYAML(params *ParameterRecommendations) string {
	yaml := fmt.Sprintf(`hysteresis:
  max_state_changes_per_window: %d
  state_change_window_seconds: %d

probing:
  interval_normal_seconds: %d
  interval_degraded_seconds: %d

gossip:
  p0_burst_duration_seconds: %d
  p1_fanout_size: %d
  p2_fanout_size: %d

retries:
  dial_backoff_initial_ms: %d
  dial_backoff_max_ms: %d
  reconnect_backoff_initial_ms: %d
  probe_backoff_initial_ms: %d

buffers:
  gossip_queue_limit: %d
  zombie_buffer_limit: %d
  retry_queue_limit: %d
  session_cache_limit: %d
  path_cache_limit: %d

circuit_breaker:
  failure_threshold: %d
  timeout_seconds: %d`,
		params.MaxStateChangesPerWindow,
		int(params.StateChangeWindow.Seconds()),
		int(params.ProbeIntervalNormal.Seconds()),
		int(params.ProbeIntervalDegraded.Seconds()),
		int(params.GossipP0BurstDuration.Seconds()),
		params.GossipP1FanoutSize,
		params.GossipP2FanoutSize,
		params.DialBackoffInitial.Milliseconds(),
		params.DialBackoffMax.Milliseconds(),
		params.ReconnectBackoffInitial.Milliseconds(),
		params.ProbeBackoffInitial.Milliseconds(),
		params.GossipQueueLimit,
		params.ZombieBufferLimit,
		params.RetryQueueLimit,
		params.SessionCacheLimit,
		params.PathCacheLimit,
		params.CircuitBreakerThreshold,
		int(params.CircuitBreakerTimeout.Seconds()),
	)

	return "Apply these tuned parameters in `config/defaults.yaml`:\n\n```yaml\n# Phase X Tuned Parameters\n# Data-driven optimization from chaos test metrics\n\n" + yaml + "\n```\n"
}
