# Phase X Chaos Testing Framework

Comprehensive chaos engineering framework for validating MESHX overlay network under extreme conditions.

## Overview

The Phase X chaos harness systematically injects failures to prove behavioral correctness:

- **Network faults**: Latency, jitter, packet loss, partitions (via Linux tc/netem)
- **Process faults**: Crashes, restarts, delayed bootstrapping
- **Adversarial behavior**: Gossip attacks, malicious seeds, eclipse attempts
- **Long-term stress**: 72-hour soak tests with memory/goroutine leak detection

All tests validate **7 critical invariants** that MUST hold under all conditions.

## Quick Start

### CI Mode (Fast)

```bash
# Run all scenarios with reduced timeouts (~30 minutes total)
export CHAOS_CI_MODE=1
cd tools/chaos
./run_phase_x.sh
```

### Production Mode (Full Validation)

```bash
# Run all scenarios with full timeouts (~76 hours total for S5)
cd tools/chaos
./run_phase_x.sh
```

### Run Individual Scenarios

```bash
# S1: Internet Flapping (5min in CI, 15min in production)
export CHAOS_CI_MODE=1
go test -v -timeout 10m -run TestScenario_S1_InternetFlapping ./scenarios/...

# S2: Long Partition (5min in CI, 2h in production)
go test -v -timeout 15m -run TestScenario_S2_LongPartition ./scenarios/...

# S3: Gossip Attack (2min in CI, 10min in production)
go test -v -timeout 10m -run TestScenario_S3_GossipAttack ./scenarios/...

# S4: Seed Failure (1min in CI, 5min in production)
go test -v -timeout 10m -run TestScenario_S4_SeedFailure ./scenarios/...

# S5: Soak Test (10min in CI, 72h in production)
go test -v -timeout 20m -run TestScenario_S5_SoakTest ./scenarios/...
```

### Run Scenario Variants

```bash
# S1 variants
go test -v -run TestScenario_S1_RTTSpike ./scenarios/...

# S2 variants
go test -v -run TestScenario_S2_AsymmetricPartition ./scenarios/...
go test -v -run TestScenario_S2_FlappingPartition ./scenarios/...

# S3 variants
go test -v -run TestScenario_S3_P0Sabotage ./scenarios/...
go test -v -run TestScenario_S3_ClaimSpam ./scenarios/...
go test -v -run TestScenario_S3_MixedAttack ./scenarios/...

# S4 variants
go test -v -run TestScenario_S4_EclipseAttempt ./scenarios/...
go test -v -run TestScenario_S4_AllSeedsOffline ./scenarios/...
go test -v -run TestScenario_S4_PartialBootstrap ./scenarios/...
go test -v -run TestScenario_S4_SlowSeeds ./scenarios/...

# S5 variants
go test -v -run TestScenario_S5_MemoryStress ./scenarios/...
go test -v -run TestScenario_S5_GoroutineLeak ./scenarios/...
go test -v -run TestScenario_S5_SustainedLoad ./scenarios/...
```

## Acceptance Scenarios

### S1: Internet Flapping

**Purpose**: Validate graceful degradation and automatic recovery under unstable connectivity

**Simulates**:
- 30-60 second network disconnects (complete partition)
- RTT spikes to 500ms+ with high jitter
- 10-20% packet loss
- Random timing to prevent adaptation

**Expected Behavior**:
- System enters DEGRADED state (Layer 2-3)
- No crashes or hangs
- Automatic recovery when connectivity restores
- No oscillation (max 5 state changes per 60s)
- All invariants hold throughout

**Files**: `scenarios/s1_internet_flapping_test.go`

---

### S2: Long Partition

**Purpose**: Validate staleness handling and gossip recovery after hours-long network splits

**Simulates**:
- Hours-long partition (2h production, 5min CI)
- Network split into two groups
- Admin updates reach only one side initially
- Stale side experiences STALE → TOO_STALE progression

**Expected Behavior**:
- Fresh side continues normal operation
- Stale side degrades gracefully (Trigger 7: blocks new flows when TOO_STALE)
- After heal: gossip resync within reasonable time
- Both sides converge to same state
- No invariant violations

**Files**: `scenarios/s2_long_partition_test.go`

**Variants**:
- `AsymmetricPartition`: Single node isolated from network
- `FlappingPartition`: Rapid partition/heal cycles (30s each)

---

### S3: Gossip Attack

**Purpose**: Validate system behavior under adversarial gossip conditions

**Simulates**:
- Some nodes drop P0/P1 messages (control plane sabotage)
- Some nodes spam low-priority claims (resource exhaustion)
- Mix of honest (7) and malicious (3) nodes

**Expected Behavior**:
- P0 messages ALWAYS delivered (Invariant 5: CONTROL_PLANE_PRIORITY)
- Gossip queues remain bounded (Invariant 2: BOUNDED_RESOURCES)
- Reputation system demotes attackers
- Honest nodes eventually isolate malicious nodes
- No invariant violations on honest nodes

**Files**: `scenarios/s3_gossip_attack_test.go`

**Variants**:
- `P0Sabotage`: Node drops all P0 messages
- `ClaimSpam`: Node floods network with claims
- `MixedAttack`: Combination of drop/spam attacks

---

### S4: Seed Failure

**Purpose**: Validate bootstrap security under adversarial seed conditions

**Simulates**:
- Majority of seed nodes offline (3/5)
- Minority of seeds provide wrong/malicious data
- Eclipse attack attempt (malicious seeds try to isolate new node)

**Expected Behavior**:
- Bootstrap succeeds despite seed failures (diversity checks)
- Invalid admin updates rejected (signature verification)
- Malicious seeds detected and rejected
- No auth boundary bypass (Invariant 6)
- New node connects to honest network portion

**Files**: `scenarios/s4_seed_failure_test.go`

**Variants**:
- `EclipseAttempt`: Malicious majority of seeds
- `AllSeedsOffline`: All seeds unavailable (graceful degradation)
- `PartialBootstrap`: Minimum viable seed count (3/5)
- `SlowSeeds`: High latency seed connections

---

### S5: Soak Test

**Purpose**: Validate long-term stability and resource management

**Simulates**:
- 72-hour continuous operation (10min in CI mode)
- Random node churn (20% die/restart every hour)
- Sustained traffic load
- Memory and goroutine leak detection

**Expected Behavior**:
- Stable memory usage (no unbounded growth, ≤2.5x allowed)
- Stable goroutine count (no leaks, ≤2x allowed)
- All invariants hold throughout
- Automatic failover for crashed nodes
- No degradation in performance over time

**Files**: `scenarios/s5_soak_test.go`

**Variants**:
- `MemoryStress`: Aggressive churn to stress memory (5min)
- `GoroutineLeak`: Repeated crash/restart cycles (20 iterations)
- `SustainedLoad`: Continuous traffic without churn (5min)

---

## Architecture

### Core Components

```
tools/chaos/
├── lib/
│   ├── harness.go          # Test orchestration, node lifecycle
│   ├── node.go             # Simulated node process
│   ├── network.go          # Network fault injection (tc/netem)
│   ├── hooks.go            # Fault injection hooks
│   ├── harness_test.go     # Framework tests
│   └── network_test.go     # Network controller tests
├── scenarios/
│   ├── s1_internet_flapping_test.go
│   ├── s2_long_partition_test.go
│   ├── s3_gossip_attack_test.go
│   ├── s4_seed_failure_test.go
│   └── s5_soak_test.go
├── run_phase_x.sh          # Test runner script
└── README.md               # This file
```

### Harness API

```go
h := chaos.NewHarness(t)
defer h.Cleanup()

// Launch nodes
clients := h.LaunchNodes(3, chaos.RoleClient)
relays := h.LaunchNodes(9, chaos.RoleRelay)
exits := h.LaunchNodes(3, chaos.RoleExit)

// Inject faults
h.CrashNode(node)
h.RestartNode(node)
h.Network.AddDelay(sourceIdx, targetIdx, 500*time.Millisecond, 100*time.Millisecond)
h.Network.AddLoss(sourceIdx, targetIdx, 15)
h.Network.Partition(sourceIdx, targetIdx)

// Configure adversarial behavior
node.GossipHook.SetDropP0Rate(0.8)
node.GossipHook.SetSpamClaimRate(1.0)
node.NetworkHook.SetDelay(500*time.Millisecond, 100*time.Millisecond)
node.LifecycleHook.SetBlockBootstrap(true)

// Validate invariants
h.AssertNoViolations()
h.AssertNoOscillation(5)

// Collect metrics for D4 tuning
h.Metrics.RecordTimeToRecover(duration)
h.Metrics.RecordFailoverLatency(duration)
```

### Network Fault Injection

Uses Linux `tc` (traffic control) and `netem` (network emulation):

```go
// Add latency
h.Network.AddDelay(sourceIdx, targetIdx, 500*time.Millisecond, 100*time.Millisecond)

// Add packet loss
h.Network.AddLoss(sourceIdx, targetIdx, 15) // 15% loss

// Add packet reordering
h.Network.AddReorder(sourceIdx, targetIdx, 25, 50) // 25% reordered, 50% correlation

// Create partition
h.Network.Partition(sourceIdx, targetIdx) // 100% loss

// Partition groups
h.Network.PartitionNodes(groupA, groupB, 2*time.Hour) // Auto-heal after 2h

// Clear faults
h.Network.ClearFaults(sourceIdx, targetIdx)
```

**Note**: Network faults require root/CAP_NET_ADMIN for real tc manipulation. In development mode (no root), commands are dry-run only.

## Invariants Validated

All scenarios validate these 7 critical invariants:

1. **NO_SELF_REVOCATION**: Node never enters REVOKED unless admin-signed
2. **BOUNDED_RESOURCES**: All queues/buffers hard-capped (gossip: 10k, zombie: 100, retry: 1k)
3. **NO_RETRY_STORM**: Rate limits enforced (dials: 60/min, reconnects: 30/min, probes: 120/min)
4. **NO_OSCILLATION**: Max 5 state changes per 60s window
5. **CONTROL_PLANE_PRIORITY**: P0 messages prioritized and never dropped
6. **AUTH_BOUNDARY**: No sessions without valid AddNode binding, no revoked connections
7. **FORWARD_SECRECY**: Key rotation within max age (24h default)

**Phase X Acceptance Criteria**: ZERO critical invariant violations under all chaos conditions.

## Metrics Collection

Scenarios collect metrics for D4 threshold tuning:

- **TimeToRecover**: Partition/failure recovery duration
- **FailoverLatency**: Primary path failover time
- **OscillationRate**: State changes per minute
- **FalseSuspicionRate**: Incorrect SUSPECTED states
- **GossipBandwidth**: Bytes/second gossip traffic
- **QueueOccupancy**: Queue depths over time
- **RetryCounts**: Dial/reconnect/probe attempts

See `../tuning/` for analysis and report generation.

## CI/CD Integration

### GitHub Actions

```yaml
name: Phase X Chaos Tests

on: [push, pull_request]

jobs:
  chaos-tests:
    runs-on: ubuntu-latest
    timeout-minutes: 45

    steps:
      - uses: actions/checkout@v3

      - uses: actions/setup-go@v4
        with:
          go-version: '1.23'

      - name: Run Phase X scenarios
        env:
          CHAOS_CI_MODE: "1"
        run: |
          cd tools/chaos
          ./run_phase_x.sh

      - name: Upload test results
        if: always()
        uses: actions/upload-artifact@v3
        with:
          name: chaos-test-results
          path: tools/chaos/test-results/
```

### Docker

```dockerfile
FROM golang:1.23-alpine

# Install tc/netem for network fault injection
RUN apk add --no-cache iproute2

WORKDIR /app
COPY . .

# Run chaos tests with full capabilities
CMD ["sh", "-c", "cd tools/chaos && ./run_phase_x.sh"]
```

Run with:
```bash
docker build -t meshx-chaos .
docker run --cap-add NET_ADMIN meshx-chaos
```

## Debugging Failed Tests

### Check Test Logs

```bash
# View detailed logs
cat tools/chaos/test-results/TestScenario_S1_InternetFlapping.log

# Search for violations
grep "INVARIANT VIOLATION" tools/chaos/test-results/*.log

# Check for specific invariant
grep "NO_OSCILLATION" tools/chaos/test-results/*.log
```

### Enable Debug Logging

```bash
export CHAOS_DEBUG=1
go test -v -run TestScenario_S1_InternetFlapping ./scenarios/...
```

### Analyze Metrics

```bash
# View test metrics summary
cat tools/chaos/test-metrics/results.txt
```

## Performance Considerations

### Resource Usage

**S5 Soak Test** (72h production mode):
- Memory: ~500MB for 15-node network
- CPU: 1-2 cores sustained
- Disk: ~100MB logs

**All Scenarios** (CI mode):
- Memory: ~300MB peak
- CPU: 2-4 cores burst
- Duration: ~30 minutes total
- Disk: ~50MB logs

### Parallel Execution

Scenarios are independent and can run in parallel:

```bash
# Run S1-S4 in parallel (exclude S5 soak test)
parallel -j 4 'go test -v -timeout 20m -run {} ./scenarios/...' ::: \
  TestScenario_S1_InternetFlapping \
  TestScenario_S2_LongPartition \
  TestScenario_S3_GossipAttack \
  TestScenario_S4_SeedFailure
```

## Troubleshooting

### "permission denied" for tc commands

Network fault injection requires root or `CAP_NET_ADMIN`:

```bash
# Option 1: Run with sudo
sudo -E go test -v -run TestScenario_S1_InternetFlapping ./scenarios/...

# Option 2: Grant capabilities
sudo setcap cap_net_admin+ep $(which go)

# Option 3: Use Docker with --cap-add NET_ADMIN
```

### Test timeouts

Increase timeout if tests timeout:

```bash
# Increase from default 2m to 15m
go test -v -timeout 15m -run TestScenario_S2_LongPartition ./scenarios/...
```

### Memory issues on S5 soak test

Reduce node count or duration in CI mode:

```go
// In s5_soak_test.go
if h.IsCIMode() {
    soakDuration = 5 * time.Minute  // Reduce from 10min
    nodes = h.LaunchNodes(10, ...)  // Reduce from 15
}
```

## Related Documentation

- **Invariant Engine**: `../../internal/invariants/README.md`
- **Threshold Tuning**: `../tuning/README.md`
- **Diagnostics**: `../../docs/OPERATOR_RUNBOOK.md`
- **Progress Tracker**: `../../PHASE_X_PROGRESS.md`

## Contributing

When adding new scenarios:

1. Follow naming convention: `TestScenario_SX_Name` and `TestScenario_SX_NameVariant`
2. Use `h.IsCIMode()` for reduced CI durations
3. Always call `h.AssertNoViolations()` at the end
4. Document what you're simulating and expected behavior
5. Add scenario to `run_phase_x.sh` script

Example:

```go
func TestScenario_S6_NewScenario(t *testing.T) {
    h := chaos.NewHarness(t)
    defer h.Cleanup()

    duration := 10 * time.Minute
    if h.IsCIMode() {
        duration = 2 * time.Minute
    }

    // Test implementation...

    h.AssertNoViolations()
}
```
