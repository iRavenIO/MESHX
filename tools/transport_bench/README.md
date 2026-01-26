# MESHX Transport Benchmark Harness

Deterministic, reproducible benchmark harness for measuring MESHX transport layer performance.

## Overview

This tool provides:
- Deterministic network simulation (NetSim) with configurable delay, jitter, loss
- Reproducible benchmark scenarios (S0-S6)
- Machine-readable JSON outputs for CI/CD integration
- Baseline comparison for regression detection

## Components

### NetSim (netsim/)
In-process network simulator that models links between nodes with:
- Fixed one-way delay per link
- Optional jitter (percentage of base delay)
- Packet queue management with drop statistics
- Deterministic RNG for reproducibility

### Benchmark Runner (bench/)
Orchestrates scenario execution and metric collection:
- Scenario definitions (S0, S1, ...)
- Flow simulation with metric tracking
- JSON output generation
- Baseline comparison logic

### CLI (cmd/meshx-bench/)
Command-line interface for running benchmarks:
```bash
./meshx-bench --scenario=S0 --seed=123 --json_out=result.json
```

## Scenarios

### S0: Baseline
- **Topology**: Client → Relay1 → Exit
- **Delay**: 10ms one-way per hop (20ms RTT)
- **Loss**: 0%
- **Purpose**: Establish baseline performance

### S1: Heterogeneous RTT
- **Topology**: Two parallel paths
  - Path A (fast): Client → Relay1 → Exit (5ms one-way)
  - Path B (slow): Client → Relay2 → Exit (40ms one-way)
- **Loss**: 0%
- **Purpose**: Test multipath scheduling under asymmetric RTT

### S2-S6 (Future PRs)
- S2: Random loss (3%)
- S3: Burst loss (10%)
- S4: Failover (relay kill mid-flow)
- S5: Reordering (synthetic 5-10%)
- S6: Soak test (30 minutes)

## Usage

### Build
```bash
cd tools/transport_bench
go build -o meshx-bench ./cmd/meshx-bench
```

### Run Scenario
```bash
# Run S0 with default parameters
./meshx-bench --scenario=S0 --seed=123 --json_out=/tmp/s0.json

# Run S1 with custom payload size
./meshx-bench --scenario=S1 --seed=456 --payload_mb=32 --json_out=/tmp/s1.json --verbose
```

### List Available Scenarios
```bash
./meshx-bench --list
```

### Compare with Baseline
```bash
# Generate new result
./meshx-bench --scenario=S0 --seed=123 --json_out=/tmp/s0_new.json

# Compare (manual inspection or scripted)
# Future: add --baseline flag for automatic comparison
```

## JSON Output Format

```json
{
  "version": 1,
  "scenario": "S0",
  "seed": 123,
  "duration_s": 2.5,
  "ttfb_ms": {
    "p50": 45.0,
    "p95": 48.0,
    "p99": 50.0
  },
  "goodput_mbps": 150.0,
  "failover_disruption_ms": {
    "p50": 0,
    "p95": 0,
    "p99": 0
  },
  "reorder_ratio": 0.02,
  "retransmit_ratio": 0.01,
  "path_switches": 0,
  "per_path_bytes_sent": {
    "relay1": 16777216
  },
  "resources": {
    "goroutines_peak": 10,
    "heap_bytes_peak": 1024000,
    "alloc_bytes_total": 2048000,
    "allocs_total": 5000
  }
}
```

## Testing

```bash
# Run all tests
go test ./...

# Run with verbose output
go test -v ./...

# Run specific test
go test -v ./netsim -run TestRNG_Determinism

# Run with race detector
go test -race ./...
```

## Baselines

Baseline outputs are stored in `baselines/`:
- `s0_baseline.json` - S0 baseline performance
- `s1_hetero_rtt.json` - S1 baseline performance

These baselines are committed to the repository and used for regression detection in CI.

## Determinism

All benchmarks are deterministic given:
1. **Fixed seed**: Same seed produces identical RNG sequences
2. **Fixed topology**: Links have deterministic delays
3. **Fixed payload**: Same payload size and chunk boundaries

Timing measurements may have small variations (±1-2ms) due to OS scheduling, but should be within tolerance for regression detection (±15-20%).

## CI Integration (Future: PR7)

The benchmark harness will be integrated into CI with:
- Automated runs of S0, S1, S4 on every PR
- Comparison against committed baselines
- Fail CI if variance exceeds threshold (±15-20%)

## Development

### Adding New Scenarios

1. Define topology function in `bench/scenarios.go`
2. Add case in `GetScenario()` switch
3. Update `AvailableScenarios()`
4. Add baseline JSON in `baselines/`
5. Add test in `bench/bench_test.go`

### Extending NetSim

Future capabilities (PR3+):
- Packet loss injection (random, burst)
- Synthetic reordering
- Bandwidth throttling
- Blackhole/partition simulation

## Module 2.1 Status

- **PR1**: ✅ Invariants doc + minimal metrics
- **PR2**: ✅ Harness skeleton + S0/S1
- **PR3**: ⏳ Loss scenarios (S2/S3)
- **PR4**: ⏳ Failover scenario (S4)
- **PR5**: ⏳ Reorder scenario (S5)
- **PR6**: ⏳ Soak scenario (S6)
- **PR7**: ⏳ CI regression gate
- **PR8**: ⏳ Tuning report
