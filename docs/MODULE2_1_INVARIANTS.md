# MESHX Module 2.1 - Transport Invariants

**Status**: ✅ ACTIVE
**Date**: 2026-01-26
**Purpose**: Define numeric, testable transport performance and resilience invariants

---

## OVERVIEW

This document defines the transport invariants for MESHX Module 2. These invariants serve as:
1. **Performance baselines** - Minimum acceptable performance thresholds
2. **Regression gates** - CI will fail if invariants are violated
3. **Tuning targets** - Goals for transport optimization

All invariants are **numeric, testable, and enforceable** in automated tests.

---

## MEASUREMENT TOPOLOGY

**Baseline Topology** (localhost):
```
Client <-> Relay <-> Exit
     10ms RTT     10ms RTT
```

**Measurement Points**:
- TTFB (Time To First Byte): Time from flow initiation to first application byte received
- Disruption Time: Gap between last good delivery and next good delivery during failover
- Goodput: Application-layer throughput (excluding headers, retransmits)
- Reorder Ratio: Out-of-order chunks / total chunks delivered
- Retransmit Ratio: Retransmitted chunks / total chunks sent

---

## INVARIANTS

### INV-1: Warm Start Performance

**Definition**: Time to first byte (TTFB) for an already-established path.

**Threshold**: P95 ≤ 50ms on localhost topology

**Rationale**:
- Warm path uses cached routing, existing QUIC connections
- 50ms allows for 2x RTT (20ms) + processing overhead
- Critical for interactive applications (chat, voice)

**Test Scenario**:
- Flow A completes successfully
- Flow B to same Exit initiated immediately
- Measure TTFB for Flow B

**Measured By**: `ttfb_warm_ms_p95` in benchmark JSON

**Failure Impact**: User-visible latency, poor responsiveness

---

### INV-2: Cold Start Performance

**Definition**: Time to first byte (TTFB) for a new path with no cached state.

**Threshold**: P95 ≤ 500ms on localhost topology

**Rationale**:
- Cold path requires: path discovery, QUIC handshake, FlowSetup exchange
- 500ms allows for multi-hop discovery + 3-way handshakes
- Acceptable for initial connection setup

**Test Scenario**:
- Fresh network state (no cached paths)
- Client initiates flow to Exit
- Measure TTFB from FlowSetup to first app byte

**Measured By**: `ttfb_cold_ms_p95` in benchmark JSON

**Failure Impact**: Slow initial connections, user abandonment

---

### INV-3: Failover Resilience

**Definition**: Disruption time when a relay is killed mid-flow.

**Threshold**: P95 ≤ 1000ms

**Rationale**:
- Failover requires: detect failure (RTO), switch path, resume transfer
- 1000ms allows for 1-2 RTOs + path switch
- Critical for resilience to relay failures

**Test Scenario**:
- Flow transferring data via Relay R1
- Kill Relay R1 mid-transfer
- Measure gap between last byte received before kill and first byte after recovery

**Measured By**: `failover_disruption_ms_p95` in benchmark JSON

**Failure Impact**: Flow stalls, timeout, data loss if not recovered

---

### INV-4: Correctness

**Definition**: Zero data corruption and no stuck flows.

**Thresholds**:
1. **Payload Corruption**: 0 corrupted bytes across all scenarios
2. **Stuck Flows**: All flows must complete or fail-close within 30 seconds

**Rationale**:
- Correctness is non-negotiable
- E2E encryption + AEAD per hop ensures integrity
- Stuck flows indicate logic bugs (deadlock, lost wakeup)

**Test Scenario**:
- Run all scenarios (S0-S6)
- Compare sent payload hash to received payload hash
- Verify all flows reach terminal state (Closed) within timeout

**Measured By**:
- `payload_corruption_bytes` (must be 0)
- `stuck_flows_count` (must be 0)

**Failure Impact**: Data loss, security breach, resource leaks

---

### INV-5: Reordering Under Asymmetric RTT

**Definition**: Chunk reorder ratio when using paths with heterogeneous RTT.

**Threshold**: ≤ 5% for OST (byte-stream) delivery mode

**Rationale**:
- Multipath with RTT asymmetry (10ms vs 80ms) causes reordering
- Reorder buffer should absorb most reordering
- 5% allows for occasional out-of-sequence delivery without excessive buffering

**Test Scenario**:
- Flow uses 2 paths: Path A (10ms RTT), Path B (80ms RTT)
- Send 1000 chunks with multipath scheduler
- Measure how many chunks arrive out-of-order at receiver

**Measured By**: `reorder_ratio` in benchmark JSON

**Failure Impact**: Excessive reassembly buffering, head-of-line blocking

---

### INV-6: Loss Recovery Efficiency

**Definition**: Retransmit ratio and retransmit rate limiting under packet loss.

**Thresholds**:
1. **Retransmit Ratio**: ≤ 15% under random loss 3% and burst loss 10%
2. **No Retransmit Storm**: Retransmit rate must not exceed 2× send rate for >2s

**Rationale**:
- With 3% loss, ideal retransmit ratio is 3%
- 15% allows for RTO conservatism and duplicate retransmits
- Retransmit storm prevention protects network from congestion collapse

**Test Scenario**:
- Inject 3% random loss (S2) or 10% burst loss for 2s/30s (S3)
- Measure: retransmitted chunks / total chunks sent
- Measure: max retransmit rate over any 2s window

**Measured By**:
- `retransmit_ratio` in benchmark JSON
- `retransmit_storm_detected` (boolean, must be false)

**Failure Impact**: Wasted bandwidth, congestion, slow recovery

---

### INV-7: Bounded Resources

**Definition**: No resource leaks over time.

**Thresholds**:
1. **Goroutine Leaks**: Goroutines return to baseline ±5% after test
2. **Memory Stability**: Heap does not grow without bound in 30-minute soak

**Rationale**:
- Long-running deployments must not leak resources
- ±5% tolerance for runtime variance
- Heap should plateau after initial allocation

**Test Scenario**:
- Record baseline goroutine count
- Run 30-minute soak test (S6) with continuous flows
- Record final goroutine count and heap size over time

**Measured By**:
- `goroutines_baseline` vs `goroutines_final` (max 5% delta)
- `heap_alloc_mb_over_time` (must plateau, not linear growth)

**Failure Impact**: OOM crashes, scheduler thrashing, operational instability

---

### INV-8: Regression Protection

**Definition**: Performance regressions beyond allowed variance fail CI.

**Allowed Variance** (CI tolerance):
- TTFB metrics (warm, cold): ±15%
- Failover disruption time: ±20%
- Retransmit ratio: ±20%
- Throughput sanity: Must not drop by >20%

**Rationale**:
- CI environment variability requires tolerance
- ±15-20% captures typical noise
- Prevents accidental performance regressions from merging

**Test Scenario**:
- CI runs baseline scenarios (S0, S1, S4)
- Compare outputs to stored baselines in `tools/transport_bench/baselines/`
- Fail if any metric exceeds allowed variance

**Measured By**: CI exit code (0 = pass, 1 = regression detected)

**Failure Impact**: Performance degradation over time, compounding regressions

---

## ENFORCEMENT STRATEGY

### Unit Tests
- `core/dataplane/metrics_test.go` - Metric collection accuracy
- `core/dataplane/invariants_test.go` - Basic invariant validation

### Benchmark Harness
- `tools/transport_bench/` - Full scenario runner
- Deterministic with fixed random seed
- JSON output for CI comparison

### CI Gate
- `.github/workflows/module2_1_transport_gate.yml`
- Runs S0 (baseline), S1 (heterogeneous RTT), S4 (failover)
- Compares to baselines with allowed variance
- Blocks merge on violation

### Local Extended Testing
- `tools/transport_bench/run_full.sh` - All scenarios including 30-min soak
- Developers run locally before PR

---

## BASELINE EVOLUTION

**Initial Baselines**: Established in PR7 after tuning (PR2-PR6)

**Updating Baselines**:
1. Must include written justification in commit message
2. Must show before/after benchmark JSON
3. Requires approval from 2+ reviewers
4. Only allowed if:
   - Architecture change requires it (rare)
   - Bug fix corrects measurement (documented)
   - Tuning demonstrably improves metric

**Never Allowed**:
- Relaxing thresholds to make tests pass
- Updating baselines without justification
- Ignoring variance violations

---

## METRIC DEFINITIONS

### Core Metrics

**TTFB (Time To First Byte)**:
- Start: Flow initiation (FlowSetup sent)
- End: First application byte received
- Excludes: Handshake overhead (included in measurement but not user-visible delay)

**Disruption Time**:
- Start: Last successful chunk delivery timestamp
- End: First successful chunk delivery after recovery
- Measured only in failover scenarios

**Reorder Ratio**:
- Numerator: Chunks delivered out-of-sequence
- Denominator: Total chunks delivered
- Sequence determined by chunk sequence number

**Retransmit Ratio**:
- Numerator: Chunks retransmitted (due to loss or timeout)
- Denominator: Total unique chunks sent
- Excludes: Duplicate ACKs, spurious retransmits

**Goodput**:
- Numerator: Application payload bytes delivered
- Denominator: Elapsed time
- Excludes: Headers, retransmissions, signaling

### Resource Metrics

**Goroutine Count**:
- Measured via `runtime.NumGoroutine()`
- Baseline = count before test start
- Final = count 5 seconds after test end (allow cleanup)

**Heap Allocation**:
- Measured via `runtime.ReadMemStats()`
- Track `HeapAlloc` over time (1-second intervals)
- Plateau detection: Slope of last 10 samples < 1% per sample

---

## TEST SCENARIOS (Summary)

| Scenario | Conditions | Invariants Tested |
|----------|-----------|-------------------|
| S0 - Baseline | 0% loss, 20ms RTT | INV-1, INV-2, INV-4, INV-7 |
| S1 - Heterogeneous RTT | 10ms + 80ms paths | INV-5 (reordering) |
| S2 - Random Loss | 3% uniform loss | INV-6 (retransmit ratio) |
| S3 - Burst Loss | 10% burst for 2s/30s | INV-6 (retransmit storm) |
| S4 - Relay Kill | Mid-flow relay failure | INV-3 (failover) |
| S5 - Reordering | 5-10% synthetic reorder | INV-5 (reorder buffer) |
| S6 - Soak | 30-minute continuous | INV-7 (resource leaks) |

Full scenario definitions in `tools/transport_bench/scenarios.go`

---

## OPERATIONAL NOTES

### When Invariants Fail

**INV-1/INV-2 (TTFB)**:
- Check: Path discovery latency, QUIC handshake overhead
- Tune: Connection pooling, path cache TTL
- Investigate: Excessive logging, blocking I/O

**INV-3 (Failover)**:
- Check: RTO estimation (too conservative?), path switch delay
- Tune: RTO clamps, path health probes
- Investigate: Stuck senders, lost wakeups

**INV-4 (Correctness)**:
- CRITICAL: Do not tune, fix the bug
- Check: Replay window, reassembly logic, crypto layer
- Investigate: Race conditions, off-by-one errors

**INV-5 (Reordering)**:
- Check: Scheduler path selection, reorder buffer size
- Tune: Scheduler weights (prefer low-RTT paths), buffer limits
- Investigate: Excessive path switching, scheduler bugs

**INV-6 (Loss Recovery)**:
- Check: RTO estimation, retransmit threshold
- Tune: RTO multiplier, loss detection timeout
- Investigate: Spurious retransmits, duplicate sends

**INV-7 (Resources)**:
- Check: Goroutine cleanup, buffer pool leaks
- Tune: GC pressure (but don't mask leaks)
- Investigate: Defer not called, channel leaks, timers not stopped

**INV-8 (Regression)**:
- Check: Recent commits, config changes
- Tune: Revert offending commit, re-baseline if justified
- Investigate: CI environment changes, flaky tests

---

## REVISION HISTORY

| Version | Date | Changes |
|---------|------|---------|
| v1.0 | 2026-01-26 | Initial invariants definition (PR1) |

---

**Document Owner**: Module 2.1 Transport Team
**Review Cadence**: After each tuning iteration (PR2-PR6)
**Freeze Date**: PR8 (final baselines committed)
