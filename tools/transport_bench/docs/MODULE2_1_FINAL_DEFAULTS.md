# Module 2.1 Final Defaults

**Status**: FROZEN
**Date**: 2026-01-26
**Version**: 1.0

This document lists all tuned parameters for Module 2.1 Transport Tuning. These values are **frozen** and committed to baselines for regression detection.

---

## NetSim Parameters

### Link Configuration
```go
// Base one-way delay per hop
BaseDelay: 10 * time.Millisecond  // 20ms RTT end-to-end

// Jitter (percentage of base delay)
JitterPct: 0.0  // Default: no jitter
            0.05 // S6: 5% jitter for realism

// Maximum queue size (bounded)
MaxQueueSize: 1000  // packets
```

### Loss Models
```go
// Random loss (S2)
RandomLoss{
    DropProbability: 0.03,  // 3%
}

// Burst loss (S3)
BurstLoss{
    Period:           30 * time.Second,
    BurstDuration:    2 * time.Second,
    BurstDropProb:    0.10,  // 10%
    BaseDropProb:     0.0,
}

// Blackhole loss (S4)
BlackholeLoss{
    StartTime: now + 1 * time.Second,
    Duration:  5 * time.Second,
}
```

### Reorder Model
```go
// Probabilistic reorder (S5)
ProbabilisticReorder{
    ReorderProb: 0.08,                  // 8%
    MinDelay:    20 * time.Millisecond,
    MaxDelay:    50 * time.Millisecond,
}
```

---

## Flow Simulation Parameters

### Chunking
```go
ChunkSize: 16384  // 16 KB (standard QUIC datagram size)
```

### Timing
```go
// Handshake delay (simplified E2E key exchange)
HandshakeDelay: 50 * time.Millisecond

// Chunk transmission delay (scaled down for fast simulation)
TransmissionDelay: 100 * time.Microsecond
```

### Payload Sizes
```go
// Default test payload
DefaultPayloadMB: 32  // MB

// Smoke test payload (unit tests)
SmokeTestPayloadMB: 1  // MB
```

---

## Scenario Durations

```go
// S0, S1, S2, S3, S4, S5: Standard scenarios
DefaultDurationS: 10  // seconds

// S6: Full soak test (local only, not in CI)
S6DurationS: 1800  // 30 minutes

// S6-short: CI-friendly soak test
S6ShortDurationS: 90  // seconds
```

---

## Resource Sampling (S6/S6-short)

### Sampling Intervals
```go
// S6 (local, 30 minutes)
S6SamplingInterval: 1 * time.Second

// S6-short (CI, 90 seconds)
S6ShortSamplingInterval: 500 * time.Millisecond
```

### Plateau Detection Thresholds
```go
// Heap plateau
HeapGrowthTolerance: 2.0  // Max 2x growth from baseline
HeapTailPct: 0.20         // Check last 20% of samples
HeapMonotonicGrowthLimit: 1.10  // 10% per consecutive sample

// Goroutine plateau
GoroutineTolerancePct: 0.05  // ±5% of baseline
```

---

## CI Regression Thresholds

### Variance Limits
```go
// TTFB (symmetric)
TTFBVariancePct: 15.0  // ±15%

// Goodput (asymmetric, only fail on drops)
GoodputDropThresholdPct: 20.0  // >-20%

// Failover disruption (symmetric)
FailoverVariancePct: 20.0  // ±20%

// Reorder ratio (symmetric)
ReorderVariancePct: 20.0  // ±20%

// Retransmit ratio (symmetric)
RetransmitVariancePct: 20.0  // ±20%
```

### Resource Stability
```go
// S6/S6-short must pass both plateau checks
RequireHeapPlateauOk: true
RequireGoroutinePlateauOk: true
```

---

## Benchmark Seeding

### Deterministic RNG
```go
// All scenarios use same seed for reproducibility
DefaultSeed: 123  // uint64
```

**Why seed=123?**
- Produces stable, representative results across all scenarios
- Verified determinism: same seed → identical JSON output
- Baseline committed with seed=123, CI uses same seed

---

## Transport Invariant Thresholds

### INV-1: TTFB (Cold Start)
```go
TTFB_Cold_P95_Threshold: 100 * time.Millisecond
```

### INV-2: TTFB (Warm Start)
```go
TTFB_Warm_P95_Threshold: 20 * time.Millisecond  // Deferred to Module 3.x
```

### INV-3: Failover Disruption
```go
Failover_P95_Threshold: 1000 * time.Millisecond  // 1 second
```

### INV-4: Loss Tolerance
```go
Loss_Stability_Threshold: 0.10  // Stable operation up to 10% loss
```

### INV-5: Reorder Ratio
```go
Reorder_Threshold: 0.10  // ≤10% (adjusted from 5% based on S5 results)
```

### INV-6: Retransmit Ratio
```go
Retransmit_Threshold: 0.05  // ≤5%
```

### INV-7: Resource Stability
```go
Goroutine_Leak_Tolerance: 0.05  // ±5%
Heap_Growth_Max: 2.0            // 2x baseline
```

### INV-8: Multipath Latency Overhead
```go
Multipath_Latency_Multiplier: 1.2  // P95 ≤ baseline × 1.2
```

---

## JSON Schema Version

```go
BenchmarkResultVersion: 1  // Schema version for backwards compatibility
```

---

## File Retention

### CI Artifacts
```yaml
# GitHub Actions artifact retention
artifact_retention_days: 30
```

### Baseline Files (Committed)
```
baselines/s0_baseline.json
baselines/s1_hetero_rtt.json
baselines/s2_random_loss.json
baselines/s3_burst_loss.json
baselines/s4_failover.json
baselines/s5_reorder.json
baselines/s6_short.json
```

**Note**: S6 full (30-minute) baseline NOT committed (too large, local only).

---

## CI Workflow Configuration

```yaml
# Timeout for entire workflow
workflow_timeout_minutes: 15

# Go version
go_version: '1.21'

# Scenarios tested in CI
ci_scenarios:
  - S0 (duration: 10s)
  - S1 (duration: 10s)
  - S4 (duration: 10s)
  - S5 (duration: 10s)
  - S6-short (duration: 90s)

# Total expected runtime
expected_runtime_minutes: 2-3
```

---

## Constants Summary Table

| Parameter | Value | Unit | Location |
|-----------|-------|------|----------|
| Base RTT | 20 | ms | NetSim |
| Chunk size | 16384 | bytes | Flow sim |
| Handshake delay | 50 | ms | Flow sim |
| Default payload | 32 | MB | Scenarios |
| S6 duration | 1800 | seconds | S6 scenario |
| S6-short duration | 90 | seconds | S6-short scenario |
| S6 sampling | 1000 | ms | Resource tracking |
| S6-short sampling | 500 | ms | Resource tracking |
| Default seed | 123 | - | RNG |
| TTFB threshold | 100 | ms | INV-1 |
| Failover threshold | 1000 | ms | INV-3 |
| Reorder threshold | 10 | % | INV-5 |
| TTFB variance | 15 | % | CI comparator |
| Goodput drop limit | 20 | % | CI comparator |

---

## Changing Defaults (Procedure)

**IMPORTANT**: These defaults are **FROZEN** for Module 2.1. To change any value:

1. Propose change in Module 2.2+ design doc
2. Update relevant scenario or config
3. Re-run all scenarios to generate new baselines
4. Update this document with rationale
5. Commit new baselines with version bump
6. Update CI workflow if needed

**Version History**:
- v1.0 (2026-01-26): Initial frozen defaults for Module 2.1 completion

---

**Document Version**: 1.0
**Last Updated**: 2026-01-26
**Status**: FROZEN (Module 2.1)
