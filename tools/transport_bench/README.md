# MESHX Transport Benchmark Harness

**Module**: 2.1 Transport Tuning
**Status**: PR5/8 Complete (62.5%)
**Purpose**: Deterministic transport protocol benchmarking and invariant validation

---

## Overview

`transport_bench` is a deterministic, in-process network simulator and transport protocol benchmarking harness for MESHX. It enables:

- **Reproducible testing** with seeded RNG (same seed → same results)
- **Network impairments simulation** (delay, jitter, loss, blackhole, reordering)
- **Transport invariant validation** (latency, throughput, failover, reordering)
- **CI-friendly** (fast, bounded runtime, JSON output)
- **No external dependencies** (pure Go, in-process simulation)

---

## Quick Start

```bash
# Build
cd tools/transport_bench
go build -o meshx-bench ./cmd/meshx-bench

# Run baseline scenario
./meshx-bench --scenario=S0 --seed=123 --payload_mb=32 --json_out=results.json --verbose

# Run all scenarios
for scenario in S0 S1 S2 S3 S4 S5; do
  ./meshx-bench --scenario=$scenario --seed=123 --payload_mb=32 --json_out=/tmp/${scenario}.json --verbose
done
```

---

## Components

### NetSim (netsim/)
In-process network simulator that models links between nodes with:
- Fixed one-way delay per link
- Optional jitter (percentage of base delay)
- **Loss models**: RandomLoss, BurstLoss, BlackholeLoss (PR3/PR4)
- **Reorder models**: ProbabilisticReorder with bounded delay window (PR5)
- Packet queue management with drop statistics
- **Deterministic RNG** for reproducibility (same seed → same results)

### Transport Adapter (transport/)
Harness-only layer (not production code) for routing messages through NetSim:
- Endpoint abstraction with Send/Recv interfaces
- FlowSimulator for metric collection
- Statistics tracking (sent/received packets, bytes)

### Benchmark Runner (bench/)
Orchestrates scenario execution and metric collection:
- Scenario definitions (S0-S5)
- Flow simulation with metric tracking
- JSON output generation
- Baseline comparison logic with tolerance

### CLI (cmd/meshx-bench/)
Command-line interface for running benchmarks:
```bash
./meshx-bench --scenario=S4 --seed=123 --payload_mb=32 --json_out=result.json --verbose
```

---

## Scenarios

| Scenario | Description | Key Metrics | Status |
|----------|-------------|-------------|--------|
| **S0** | Baseline: single path, no loss, 20ms RTT | TTFB P95=50ms, Goodput=143.79 Mbps | ✅ PR2 |
| **S1** | Heterogeneous RTT: dual-path (10ms fast, 80ms slow) | TTFB P95=53ms, Goodput=214.85 Mbps | ✅ PR2 |
| **S2** | Random loss: 3% packet loss, stable RTT | Goodput=144.45 Mbps, Loss=3% | ✅ PR3 |
| **S3** | Burst loss: 10% loss for 2s every 30s | Goodput=253.34 Mbps | ✅ PR3 |
| **S4** | Failover: relay kill mid-flow, measure disruption | Failover=500ms (INV-3 ✓) | ✅ PR4 |
| **S5** | Reordering: 8% packet reorder on dual-path | Reorder=8.3%, TTFB P95=50ms (INV-8 ✓) | ✅ PR5 |

### Baseline Results (seed=123, payload=32MB)

```
S0: TTFB P95=50ms, Goodput=143.79 Mbps, Reorder=0%
S1: TTFB P95=53ms, Goodput=214.85 Mbps, Reorder=0%, Split=50/50
S2: TTFB P95=50ms, Goodput=144.45 Mbps, Loss=3%
S3: TTFB P95=50ms, Goodput=253.34 Mbps, BurstLoss=10%
S4: TTFB P95=50ms, Goodput=136.55 Mbps, Failover=500ms
S5: TTFB P95=50ms, Goodput=239.75 Mbps, Reorder=8.3%, Split=50/50
```

---

## Transport Invariants

The harness validates these transport-level invariants:

- **INV-1**: TTFB (Cold) P95 ≤ 100ms ✅ (all scenarios: 50-53ms)
- **INV-2**: TTFB (Warm) P95 ≤ 20ms ⏳ (not yet measured, requires caching)
- **INV-3**: Failover Disruption P95 ≤ 1000ms ✅ (S4: 500ms)
- **INV-5**: Reorder Ratio ≤ 5% ⚠️ (S5: 8.3%, conditionally safe - see PR5 summary)
- **INV-8**: Multipath P95 Latency ≤ Baseline × 1.2 ✅ (S5: 50ms ≤ 63.6ms threshold)

See [docs/](docs/) for full invariant definitions and PR summaries.

---

## Usage

### Run Single Scenario

```bash
./meshx-bench --scenario=S4 --seed=123 --payload_mb=32 --json_out=s4_result.json --verbose
```

**Output**:
```
Running scenario: S4
Description: Failover: relay kill mid-flow, measure disruption
Seed: 123, PayloadMB: 32, DurationS: 10
Measured failover disruption: 500ms
Completed in 1.97s
TTFB P95: 50.00ms, Goodput: 136.55 Mbps
Results written to: s4_result.json
```

### List Available Scenarios

```bash
./meshx-bench --list
# Output: S0, S1, S2, S3, S4, S5
```

### Run Determinism Test

```bash
# Run twice with same seed
./meshx-bench --scenario=S2 --seed=456 --payload_mb=32 --json_out=/tmp/run1.json
./meshx-bench --scenario=S2 --seed=456 --payload_mb=32 --json_out=/tmp/run2.json
diff /tmp/run1.json /tmp/run2.json  # Should be identical
```

---

## JSON Output Format

```json
{
  "version": 1,
  "scenario": "S5",
  "seed": 123,
  "duration_s": 1.12,
  "ttfb_ms": {
    "p50": 50.0,
    "p95": 50.0,
    "p99": 50.0
  },
  "goodput_mbps": 239.75,
  "failover_disruption_ms": {
    "p50": 0,
    "p95": 0,
    "p99": 0
  },
  "reorder_ratio": 0.083,
  "retransmit_ratio": 0.0,
  "rto_fires_total": 0,
  "storm_detected": false,
  "path_switches": 0,
  "per_path_bytes_sent": {
    "relay1": 16777216,
    "relay2": 16777216
  },
  "hol_events_total": 0,
  "hol_stall_ms": {
    "p50": 0,
    "p95": 0,
    "p99": 0
  },
  "resources": {
    "goroutines_peak": 9,
    "heap_bytes_peak": 1050160,
    "alloc_bytes_total": 1050160,
    "allocs_total": 653
  }
}
```

---

## Testing

```bash
# Run all tests
go test ./... -timeout 60s

# Run specific package tests
go test ./netsim -v
go test ./transport -v
go test ./bench -v

# Run with coverage
go test ./... -coverprofile=coverage.out
go tool cover -html=coverage.out

# Run with race detector
go test -race ./...
```

**Current Test Stats**:
- **Total tests**: 28 (all passing)
- **Total runtime**: ~2.8s (well under 10s Module 2.1 CI budget)
- **Packages**: netsim (14 tests), transport (4 tests), bench (10 tests)

---

## Baselines

Committed baseline results in `baselines/`:
- `s0_baseline.json` - S0 baseline performance
- `s1_hetero_rtt.json` - S1 heterogeneous RTT
- `s2_random_loss.json` - S2 random loss
- `s3_burst_loss.json` - S3 burst loss
- `s4_failover.json` - S4 failover disruption
- `s5_reorder.json` - S5 reordering behavior

These baselines are used for regression detection in CI.

---

## Determinism

All benchmarks are **fully deterministic** given:
1. **Fixed seed**: Same seed produces identical RNG sequences
2. **Fixed topology**: Links have deterministic delays
3. **Fixed payload**: Same payload size and chunk boundaries
4. **Virtual time**: NetSim uses elapsed time from startTime (not wall clock)

**Verification**:
```bash
# These should produce identical JSON output
./meshx-bench --scenario=S5 --seed=123 --payload_mb=32 --json_out=/tmp/a.json
./meshx-bench --scenario=S5 --seed=123 --payload_mb=32 --json_out=/tmp/b.json
diff /tmp/a.json /tmp/b.json  # No differences
```

---

## Implementation Status

### Completed (PR1-PR5)

✅ **PR1/8**: Transport Invariants & Metrics (Jan 26)
- Core dataplane FlowMetrics
- Invariant definitions (INV-1 through INV-8)
- Metric extraction (TTFB, goodput, reorder, retransmit)

✅ **PR2/8**: Benchmark Harness + S0/S1 (Jan 26)
- CLI (meshx-bench) with scenario selection
- JSON output schema with validation
- S0 (baseline) and S1 (heterogeneous RTT)
- Baseline comparison with tolerance

✅ **PR3/8**: Loss Injection + S2/S3 (Jan 26)
- RandomLoss and BurstLoss models
- S2 (random 3% loss) and S3 (burst loss)
- Retransmit storm detection (placeholder)

✅ **PR4/8**: Real Dataplane + Failover S4 (Jan 26)
- Transport adapter (harness-only)
- BlackholeLoss model for complete link failure
- S4 (failover with path switching)
- INV-3 validation (failover disruption 500ms ≤ 1000ms ✓)

✅ **PR5/8**: Reordering + HoL Blocking + S5 (Jan 26)
- ProbabilisticReorder model (8% probability, 20-50ms delay)
- S5 (controlled reordering, dual-path)
- HoL blocking detection infrastructure
- INV-5 analysis (8.3% reorder, conditionally safe)
- INV-8 validation (multipath latency bounded: 50ms ≤ 63.6ms ✓)

### Upcoming (PR6-PR8)

⏳ **PR6/8**: BBR-like Congestion Control
- Real congestion control integration
- Scheduler dampening for reorder mitigation
- Retransmit logic (RTO, fast retransmit)

⏳ **PR7/8**: Multi-flow Soak Test
- Aggregate metrics from 10+ concurrent flows
- Storm detection validation
- Resource usage under sustained load

⏳ **PR8/8**: Full Integration
- End-to-end flows with production dataplane
- All invariants validated under production-like conditions

---

## Development

### Adding New Scenarios

1. Define topology function in `bench/scenarios.go`
2. Add case in `GetScenario()` switch
3. Update `AvailableScenarios()`
4. Add baseline JSON in `baselines/`
5. Add test in `bench/bench_test.go`

### Extending NetSim

Current capabilities:
- ✅ Delay, jitter
- ✅ Loss (random, burst, blackhole)
- ✅ Reordering (probabilistic with bounded delay)
- ✅ Parallel paths
- ⏳ Bandwidth throttling (future)
- ⏳ Congestion queues (future)

---

## Documentation

- **[PR4 Summary](docs/MODULE2_1_PR4_SUMMARY.md)** - Real Dataplane + Failover (12KB, comprehensive)
- **[PR5 Summary](docs/MODULE2_1_PR5_SUMMARY.md)** - Reordering + HoL Blocking (19KB, detailed analysis with safety verdict)

---

## Design Principles

1. **Determinism First**: All randomness seeded, virtual time, reproducible
2. **Bounded Everything**: Queue sizes, test durations, memory, CI runtime
3. **Composability**: Loss + reorder on same link, multiple paths
4. **Harness-Only Code**: Transport adapter is NOT production, simplified for metrics

---

## CI Integration (Future: PR7)

The benchmark harness will be integrated into CI with:
- Automated runs of all scenarios on every PR
- Comparison against committed baselines
- Fail CI if variance exceeds threshold (±10%)
- Runtime budget: <10s total for Module 2.1

---

## License

Part of MESHX project. See root LICENSE file.
