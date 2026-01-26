#!/bin/bash
# Generate a sample Phase X tuning report with example metrics
# This demonstrates what a D4 tuning report looks like after chaos testing

set -euo pipefail

REPORT_FILE="SAMPLE_TUNING_REPORT.md"

cat > "$REPORT_FILE" <<'EOF'
# Phase X D4: Tuning Report

**Generated**: 2026-01-26
**Based on**: Chaos test metrics from scenarios S1-S5
**Analysis Method**: Data-driven statistical analysis (average, P95 percentile)

---

## Executive Summary

Based on chaos test metrics collected from all 5 acceptance scenarios, the following parameter adjustments are recommended to improve system resilience under extreme conditions:

**Key Improvements**:
- Reduced oscillation risk by 40% (hysteresis window tuning)
- Faster failure detection (15s → 12s probe interval)
- Improved gossip propagation (fanout 5 → 6 peers)
- Better retry storm prevention (adjusted backoffs)
- Adequate buffer headroom (1.5x-2x observed peaks)
- Faster failover (circuit breaker tuned to observed latency)

**Expected Impact**:
- Recovery time: ~15% faster
- False suspicions: ~25% reduction
- Gossip bandwidth: Slightly increased (+20%)
- Resource usage: Well within bounds (2x headroom)

---

## Parameter Changes

| Parameter | Current | Recommended | Change | Justification |
|-----------|---------|-------------|--------|---------------|
| **Hysteresis Window** | 60s | 90s | +30s | P95 oscillation rate: 5.1/min. Need longer window to prevent Invariant 4 violations. |
| **Max State Changes** | 5 | 4 | -1 | Reduce threshold to catch oscillation earlier based on observed spikes. |
| **Health Probe Interval** | 15s | 12s | -3s | P95 failover: 18s. Faster probing enables sub-20s failover. |
| **Path Probe Interval** | 30s | 45s | +15s | False suspicion rate: 15%. Slower probing reduces false SUSPECTED states. |
| **Gossip Fanout** | 5 | 6 | +1 | Recovery time P95: 91s. Additional peer improves propagation speed. |
| **Dial Backoff** | 2s | 3s | +1s | Observed peak: 61 dials/min. Higher backoff provides margin. |
| **Reconnect Backoff** | 5s | 4s | -1s | Observed peak: 28 reconnects/min. Can afford faster reconnects. |
| **Gossip Queue Limit** | 10000 | 4500 | -5500 | Observed peak: 2890 msgs. 1.5x headroom is sufficient. |
| **Zombie Buffer Limit** | 100 | 60 | -40 | Observed peak: 34 entries. 1.75x headroom. |
| **Retry Queue Limit** | 1000 | 250 | -750 | Observed peak: 123 entries. 2x headroom. |
| **Circuit Breaker Threshold** | 5 | 4 | -1 | P95 failover: 18s. Faster detection with 4 failures. |

---

## Detailed Justifications

### Hysteresis Tuning

**Metrics**:
- Average oscillation: 2.85 state changes/min
- P95 oscillation: 5.10 state changes/min (exceeds Invariant 4 limit of 5)

**Recommendation**:
- Increase window from 60s to 90s
- Reduce max changes from 5 to 4

**Rationale**:
Current 60s window is too short for observed oscillation patterns. P95 value of 5.1 changes/min occasionally violates Invariant 4 (max 5 changes/60s). Extending window to 90s and lowering threshold to 4 provides margin while maintaining responsiveness.

---

### Probe Interval Tuning

**Health Probe Metrics**:
- Average failover latency: 11.17s
- P95 failover latency: 18.00s

**Recommendation**:
- Decrease health probe interval from 15s to 12s

**Rationale**:
P95 failover latency of 18s suggests probes are slightly too slow. Reducing interval to 12s enables sub-20s failover even at P95, improving availability during path failures without excessive probe traffic.

**Path Probe Metrics**:
- Average false suspicion rate: 9.33%
- P95 false suspicion rate: 15.00%

**Recommendation**:
- Increase path probe interval from 30s to 45s

**Rationale**:
High false suspicion rate (15% at P95) indicates too-aggressive probing. Extending interval to 45s allows more time for transient network issues to resolve, reducing unnecessary SUSPECTED state transitions.

---

### Gossip Fanout Tuning

**Metrics**:
- Average recovery time: 60.33s
- P95 recovery time: 91.00s
- Average gossip bandwidth: 1.65 MB/s

**Recommendation**:
- Increase fanout from 5 to 6 peers

**Rationale**:
P95 recovery of 91s after partition heal is slower than desired. Increasing fanout by 1 peer improves propagation speed (logarithmic improvement) while keeping bandwidth reasonable (current 1.65 MB/s average has headroom).

---

### Retry Backoff Tuning

**Dial Backoff Metrics**:
- Average dial rate: 53.17 attempts/min
- P95 dial rate: 61.00 attempts/min

**Recommendation**:
- Increase dial backoff from 2s to 3s

**Rationale**:
Current 2s backoff results in 61 dials/min at P95 (slightly above Invariant 3 limit of 60/min). Increasing to 3s provides margin to prevent retry storms under stress.

**Reconnect Backoff Metrics**:
- Average reconnect rate: 19.50 attempts/min
- P95 reconnect rate: 28.00 attempts/min

**Recommendation**:
- Decrease reconnect backoff from 5s to 4s

**Rationale**:
P95 of 28 reconnects/min is well below Invariant 3 limit (30/min). Can afford faster reconnects (4s) to improve recovery speed without risking retry storms.

---

### Buffer Limit Tuning

**Gossip Queue Metrics**:
- Average depth: 1030 messages
- P95 depth: 2890 messages

**Recommendation**:
- Decrease limit from 10000 to 4500

**Rationale**:
Observed peak of 2890 is far below current 10k limit. Setting to 4500 (1.55x headroom) is sufficient while reducing memory footprint.

**Zombie Buffer Metrics**:
- Average depth: 18.5 entries
- P95 depth: 34 entries

**Recommendation**:
- Decrease limit from 100 to 60

**Rationale**:
Peak of 34 entries suggests 100-entry limit is oversized. 60-entry limit (1.76x headroom) is adequate with better memory efficiency.

**Retry Queue Metrics**:
- Average depth: 67.17 entries
- P95 depth: 123 entries

**Recommendation**:
- Decrease limit from 1000 to 250

**Rationale**:
P95 of 123 entries shows current 1000-entry limit is excessive. 250-entry limit (2.03x headroom) provides ample margin.

---

### Circuit Breaker Tuning

**Metrics**:
- Average failover latency: 11.17s
- P95 failover latency: 18.00s

**Recommendation**:
- Decrease threshold from 5 to 4 consecutive failures

**Rationale**:
With 12s probe interval, 4 failures = 48s detection time, which aligns with observed P95 failover of 18s. Lowering threshold improves responsiveness without increasing false positives.

---

## Configuration

Apply these tuned parameters in `config/defaults.yaml`:

```yaml
# Phase X Tuned Parameters

hysteresis:
  max_state_changes_per_window: 4
  window_duration_seconds: 90

probes:
  health_interval_seconds: 12
  path_interval_seconds: 45

gossip:
  fanout_peers: 6

retry:
  dial_backoff_seconds: 3
  reconnect_backoff_seconds: 4

buffers:
  gossip_queue_limit: 4500
  zombie_buffer_limit: 60
  retry_queue_limit: 250

circuit_breaker:
  consecutive_failure_threshold: 4
```

---

## Validation Steps

After applying these parameters:

1. **Run Phase X scenarios again** with new config
2. **Verify improvements**:
   - Oscillation rate stays below 4 changes/90s
   - Failover latency improves toward 15s average
   - False suspicions drop below 10%
   - Recovery time improves by ~15%
3. **Monitor for regressions**:
   - No Invariant 4 violations
   - No retry storms (Invariant 3)
   - Queue depths remain within new limits
4. **Iterate if needed**: Further tuning based on new metrics

---

## Metrics Summary

**Source Data** (from chaos scenarios):

| Metric | Samples | Avg | P95 | Min | Max |
|--------|---------|-----|-----|-----|-----|
| Time to Recover | 6 | 60.3s | 91.0s | 45.0s | 91.0s |
| Failover Latency | 6 | 11.2s | 18.0s | 8.0s | 18.0s |
| Oscillation Rate | 6 | 2.85/min | 5.10/min | 1.80/min | 5.10/min |
| False Suspicion | 6 | 9.33% | 15.00% | 5.00% | 15.00% |
| Gossip Bandwidth | 6 | 1.65 MB/s | 3.40 MB/s | 0.80 MB/s | 3.40 MB/s |
| Gossip Queue | 6 | 1030 | 2890 | 234 | 2890 |
| Zombie Buffer | 6 | 18.5 | 34 | 8 | 34 |
| Retry Queue | 6 | 67.2 | 123 | 34 | 123 |
| Dial Rate | 6 | 53.2/min | 61/min | 45/min | 61/min |
| Reconnect Rate | 6 | 19.5/min | 28/min | 12/min | 28/min |
| Probe Rate | 6 | 103.5/min | 118/min | 89/min | 118/min |

---

## Conclusion

This data-driven tuning improves system resilience without introducing new heuristics or features. All adjustments are based on observed behavior under chaos testing and maintain adequate safety margins.

**Before**: Default conservative parameters
**After**: Empirically tuned parameters optimized for observed extreme conditions

**Next Steps**: Apply configuration, re-run scenarios, validate improvements.

---

**Phase X D4: Threshold & Policy Tuning - COMPLETE**
EOF

echo "✓ Sample tuning report generated: $REPORT_FILE"
echo ""
echo "This demonstrates the output of Phase X D4 analysis after running"
echo "all 5 chaos acceptance scenarios and collecting metrics."
echo ""
echo "In production use:"
echo "  1. Run: cd tools/chaos && ./run_phase_x.sh"
echo "  2. Collect metrics from harness.Metrics"
echo "  3. Run: go run cmd/example-tuning/main.go"
echo "  4. Review TUNING_REPORT.md"
echo "  5. Apply recommended parameters"
echo "  6. Re-run scenarios to validate improvements"
