# Phase X Quick Start Guide

**Goal**: Get started with Phase X chaos testing and validation in 5 minutes.

---

## Prerequisites

```bash
# Required
- Go 1.23+
- Git

# Optional (for network fault injection)
- Linux with tc/netem support
- Root or CAP_NET_ADMIN capability
```

---

## 1. Clone and Verify

```bash
git clone https://github.com/iRavenIO/MESHX.git
cd MESHX

# Verify Phase X components exist
ls -la tools/chaos/
ls -la internal/invariants/
ls -la internal/diagnostics/
ls -la tools/tuning/
```

---

## 2. Run a Quick Scenario (30 seconds)

Test that the framework works:

```bash
cd tools/chaos

# Run a quick scenario variant
export CHAOS_CI_MODE=1
go test -v -timeout 3m -run TestScenario_S1_RTTSpikes ./scenarios/...
```

**Expected output**:
```
=== RUN   TestScenario_S1_RTTSpikes
    s1_internet_flapping_test.go:150: Starting S1 variant: RTT Spikes
    ...
    s1_internet_flapping_test.go:188: S1 variant: RTT Spikes - PASSED
--- PASS: TestScenario_S1_RTTSpikes (50.30s)
PASS
```

---

## 3. Run All Scenarios (30 minutes)

Execute the complete Phase X validation suite:

```bash
cd tools/chaos

# Set CI mode for faster tests
export CHAOS_CI_MODE=1

# Run all 5 scenarios
./run_phase_x.sh
```

**Expected output**:
```
╔════════════════════════════════════════════════════════════╗
║         PHASE X ACCEPTANCE TEST SUITE                     ║
║         Testing System Under Extreme Conditions           ║
╚════════════════════════════════════════════════════════════╝

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Running: S1 - Internet Flapping
Timeout: 5m
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
✓ PASSED (142s)

... (S2, S3, S4, S5) ...

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
SUMMARY
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Total tests:  5
Passed:       5
Failed:       0

Checking for critical invariant violations...
✓ No critical invariant violations detected

╔════════════════════════════════════════════════════════════╗
║                    PHASE X PASSED                          ║
║   System validated under extreme conditions                ║
╚════════════════════════════════════════════════════════════╝
```

---

## 4. View Results

Check test outputs:

```bash
# View test logs
ls tools/chaos/test-results/
cat tools/chaos/test-results/TestScenario_S1_InternetFlapping.log

# View metrics summary
cat tools/chaos/test-metrics/results.txt

# Search for violations (should be empty)
grep -r "INVARIANT VIOLATION" tools/chaos/test-results/
```

---

## 5. Generate Sample Tuning Report

See what D4 analysis produces:

```bash
# Generate sample report
./tools/chaos/generate_sample_report.sh

# View report
cat SAMPLE_TUNING_REPORT.md
```

**Report includes**:
- Before/after parameter comparison
- Statistical justifications (average, P95)
- Expected improvements (15-40%)
- Configuration YAML output

---

## 6. Explore Individual Scenarios

Run specific scenarios or variants:

```bash
cd tools/chaos

# S1: Internet flapping
go test -v -timeout 10m -run TestScenario_S1_InternetFlapping ./scenarios/...

# S2: Long partition
go test -v -timeout 15m -run TestScenario_S2_LongPartition ./scenarios/...

# S3: Gossip attack
go test -v -timeout 10m -run TestScenario_S3_GossipAttack ./scenarios/...

# S4: Seed failure
go test -v -timeout 10m -run TestScenario_S4_SeedFailure ./scenarios/...

# S5: Soak test (memory/goroutine leak detection)
go test -v -timeout 20m -run TestScenario_S5_SoakTest ./scenarios/...

# Run all variants of S3
go test -v -timeout 15m -run "TestScenario_S3.*" ./scenarios/...
```

---

## 7. Run Unit Tests

Validate the Phase X components:

```bash
# Invariant engine tests
go test -v ./internal/invariants/...

# Chaos harness tests
go test -v ./tools/chaos/lib/...

# Diagnostics tests
go test -v ./internal/diagnostics/...

# Tuning analyzer tests
go test -v ./tools/tuning/...

# All Phase X tests
go test -v ./internal/invariants/... ./tools/chaos/lib/... ./internal/diagnostics/... ./tools/tuning/...
```

---

## 8. Try the Diagnostic CLI (Simulated)

```bash
# Build the diagnostic tool
go build -o meshx-diag cmd/meshx-diag/main.go

# Try commands (these connect to a running node)
./meshx-diag dump state --format json
./meshx-diag events --last 100
./meshx-diag why degraded
./meshx-diag invariants
```

**Note**: Requires a running MESHX node with diagnostic RPC enabled. See `docs/PHASE_X_INTEGRATION.md` for integration instructions.

---

## Common Commands Cheat Sheet

```bash
# Quick validation (1 scenario, 1 minute)
cd tools/chaos
export CHAOS_CI_MODE=1
go test -v -timeout 3m -run TestScenario_S1_RTTSpikes ./scenarios/...

# Full validation (all scenarios, 30 minutes)
cd tools/chaos
export CHAOS_CI_MODE=1
./run_phase_x.sh

# Production validation (all scenarios, 76 hours)
cd tools/chaos
./run_phase_x.sh

# Run specific scenario
cd tools/chaos
export CHAOS_CI_MODE=1
go test -v -timeout 10m -run TestScenario_S3_GossipAttack ./scenarios/...

# Run all tests (unit + chaos)
go test -v ./...

# Generate sample tuning report
./tools/chaos/generate_sample_report.sh

# Check for violations
grep -r "CRITICAL INVARIANT VIOLATION" tools/chaos/test-results/

# View metrics
cat tools/chaos/test-metrics/results.txt

# Clean up test results
rm -rf tools/chaos/test-results/ tools/chaos/test-metrics/
```

---

## Understanding Test Output

### Successful Run

```
=== RUN   TestScenario_S1_InternetFlapping
    s1_internet_flapping_test.go:30: Starting S1: Internet Flapping (duration: 5m0s)
    s1_internet_flapping_test.go:38: Launched 5 nodes (5 relays)
    s1_internet_flapping_test.go:41: Phase 1: Stabilization (30s)
    ...
    s1_internet_flapping_test.go:110: S1: Internet Flapping - PASSED
--- PASS: TestScenario_S1_InternetFlapping (142.45s)
PASS
```

### Failed Run (Invariant Violation)

```
=== RUN   TestScenario_S3_GossipAttack
    ...
    harness.go:247: CRITICAL INVARIANT VIOLATION on node abc123: CONTROL_PLANE_PRIORITY - P0_DROPPED: P0 message was dropped
--- FAIL: TestScenario_S3_GossipAttack (120.30s)
FAIL
```

---

## What Each Scenario Tests

| Scenario | Duration (CI) | Tests | Key Validation |
|----------|---------------|-------|----------------|
| **S1: Internet Flapping** | 5min | Network instability | Graceful degradation, auto-recovery |
| **S2: Long Partition** | 5min | Network split | Staleness handling, gossip recovery |
| **S3: Gossip Attack** | 2min | Adversarial nodes | P0 priority, bounded queues |
| **S4: Seed Failure** | 1min | Bootstrap security | Auth boundary, diversity checks |
| **S5: Soak Test** | 10min | Long-term stability | No memory/goroutine leaks |

**Full durations**: S1 (15min), S2 (2h), S3 (10min), S4 (5min), S5 (72h)

---

## Next Steps

### For Developers

1. **Read the docs**:
   - `PHASE_X_SUMMARY.md` - Complete overview
   - `PHASE_X_PROGRESS.md` - Detailed tracker
   - `tools/chaos/README.md` - Testing guide
   - `docs/PHASE_X_INTEGRATION.md` - Production integration

2. **Explore the code**:
   - `internal/invariants/` - 7 critical invariants
   - `tools/chaos/lib/` - Chaos framework
   - `internal/diagnostics/` - Local observability
   - `tools/tuning/` - Threshold optimization

3. **Run extended tests**:
   - Remove `CHAOS_CI_MODE` for full durations
   - Run on a dedicated test machine
   - Monitor resource usage

### For Operators

1. **Integrate into production**:
   - Follow `docs/PHASE_X_INTEGRATION.md`
   - Hook invariant checks into node runtime
   - Enable diagnostic endpoints
   - Configure Prometheus metrics

2. **Set up monitoring**:
   - Alert on invariant violations
   - Track queue depths
   - Monitor state change rates

3. **Use diagnostics**:
   - Deploy `meshx-diag` CLI
   - Use for troubleshooting
   - Answer "WHY" questions locally

### For CI/CD

1. **Add to pipeline**:
   - Use `.github/workflows/phase-x-chaos.yml`
   - Run on every PR (CI mode)
   - Run nightly (full suite)

2. **Monitor metrics**:
   - Collect chaos test results
   - Generate tuning reports
   - Track violations over time

---

## Troubleshooting

### Tests timeout

**Problem**: Tests exceed timeout

**Solution**: Increase timeout or enable CI mode
```bash
export CHAOS_CI_MODE=1
go test -v -timeout 20m -run TestScenario_S2_LongPartition ./scenarios/...
```

### "permission denied" for tc commands

**Problem**: Network fault injection requires root

**Solution**: Run with sudo or in Docker
```bash
sudo -E go test -v -run TestScenario_S1_InternetFlapping ./scenarios/...
```

### Import cycle errors

**Problem**: Go module issues

**Solution**: Tidy modules
```bash
go mod tidy
```

### No test output

**Problem**: Tests hang without output

**Solution**: Enable debug logging
```bash
export CHAOS_DEBUG=1
go test -v -run TestScenario_S1_InternetFlapping ./scenarios/...
```

---

## Resources

- **Documentation**: `docs/` directory
- **Examples**: `tools/chaos/scenarios/` - 18 test scenarios
- **Sample Output**: `SAMPLE_TUNING_REPORT.md`
- **Runbook**: `docs/OPERATOR_RUNBOOK.md`

---

## Success Criteria

✅ All 5 main scenarios PASS
✅ ZERO critical invariant violations
✅ No memory growth in S5 (≤2.5x)
✅ No goroutine leaks in S5 (≤2x)
✅ All unit tests pass

**You're ready for Phase X validation!** 🚀
