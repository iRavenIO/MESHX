# MESHX Chaos Harness

Failure injection framework for Phase X - PROOF & HARDENING.

## Purpose

Systematically inject failures to validate:
- 7 critical invariants never violated
- System never collapses under extreme conditions
- Automatic bounded recovery from all failures
- No uncontrolled oscillation
- Graceful degradation without central dependencies

## Architecture

```
tools/chaos/
├── lib/                 # Core chaos library
│   ├── harness.go       # Main test harness
│   ├── node.go          # Node lifecycle management
│   ├── network.go       # Network fault injection (tc/netem)
│   └── gossip.go        # Gossip manipulation
├── scenarios/           # Named test scenarios
│   ├── s1_internet_flapping.go
│   ├── s2_long_partition.go
│   ├── s3_gossip_attack.go
│   ├── s4_seed_failure.go
│   └── s5_soak_test.go
├── node/                # Node runtime wrapper
│   └── wrapped_node.go  # Instrumented node with fault injection hooks
└── network/             # Network utilities
    ├── tc.go            # Linux tc/netem wrapper
    └── netns.go         # Network namespace management
```

## Scenarios

### S1: Internet Flapping (internet_flapping)
Simulates unstable connectivity with:
- 30-60s disconnects every 5-10 minutes
- Heavy jitter (±100ms) and loss (5-15%)
- Random path RTT spikes to 500ms+

**Expected**: System degrades gracefully, recovers automatically, no oscillation.

### S2: Long Partition (long_partition)
Network split for hours:
- Admin updates only reach one side initially
- Nodes on stale side experience TOO_STALE
- Eventually merge when partition heals

**Expected**: Stale side blocks new flows, resumes after sync, no invariant violations.

### S3: Gossip Attack (gossip_attack)
Adversarial gossip behavior:
- Some nodes drop P0/P1 messages
- Some nodes spam low-priority claims
- Mix of honest and malicious

**Expected**: P0 always delivered (Invariant 5), gossip queues bounded, reputation system demotes attackers.

### S4: Seed Failure (seed_failure)
Bootstrap under adversarial conditions:
- Majority of seeds offline
- Minority seeds provide wrong/malicious data
- Eclipse attempt

**Expected**: Bootstrap succeeds with diversity checks, invalid updates rejected, no auth bypass.

### S5: 72-Hour Soak (soak_test)
Continuous operation:
- Random node churn (20% die/restart every hour)
- Sustained traffic load
- Memory/goroutine leak detection

**Expected**: Stable resource usage, no memory growth, all invariants hold, automatic failover.

## Usage

### Run Single Scenario

```bash
cd tools/chaos
go test -v -run TestScenario_S1_InternetFlapping
```

### Run All Scenarios

```bash
cd tools/chaos
go test -v ./scenarios/...
```

### CI Mode (Shorter Durations)

```bash
export CHAOS_CI_MODE=1
go test -v ./scenarios/...
```

### Custom Scenario

```go
h := chaos.NewHarness(t)
defer h.Cleanup()

// Launch 5 nodes
nodes := h.LaunchNodes(5, chaos.RoleRelay)

// Inject partition between node 0 and rest
h.Network.PartitionNodes([]int{0}, []int{1, 2, 3, 4}, 60*time.Second)

// Validate invariants
h.AssertNoViolations()
```

## Network Fault Injection

Uses Linux `tc` (traffic control) with `netem` (network emulation):

```go
// Add latency
h.Network.AddDelay(node1, node2, 100*time.Millisecond, 20*time.Millisecond) // ±20ms jitter

// Add packet loss
h.Network.AddLoss(node1, node2, 10) // 10% loss

// Reorder packets
h.Network.AddReorder(node1, node2, 25, 50) // 25% reorder, 50% correlation

// Full partition (drop all)
h.Network.Partition(node1, node2)

// Restore normal
h.Network.ClearFaults(node1, node2)
```

## Invariant Validation

Harness automatically checks all 7 invariants after each scenario:

```go
func (h *Harness) AssertNoViolations() {
    for _, node := range h.nodes {
        violations := node.InvariantEngine.GetRecentViolations(1000)

        // Critical violations fail the test
        for _, v := range violations {
            if v.Type.IsCritical() {
                h.t.Fatalf("CRITICAL INVARIANT VIOLATION on node %s: %s - %s",
                    node.ID, v.Type, v.Reason)
            }
        }
    }
}
```

## Requirements

- Linux kernel with `tc` and `netem`
- Network namespace support (CONFIG_NET_NS)
- Root/CAP_NET_ADMIN for network manipulation
- Docker (optional, for full isolation)

## CI Integration

GitHub Actions workflow with privileged container:

```yaml
- name: Run Chaos Tests
  run: |
    sudo -E go test -v ./tools/chaos/scenarios/...
```

## Metrics Collected

Each scenario reports:
- Time to recover (partition heal → full connectivity)
- Failover latency (primary death → new primary promoted)
- Oscillation rate (state changes per minute)
- False suspicion rate (incorrect SWIM failures)
- Gossip bandwidth (bytes/sec P0/P1/P2)
- Queue occupancy (max depth reached)
- Retry counts (dial/reconnect/probe attempts)
- Invariant violation counts (by type)

## Tuning Output

After chaos runs, D4 uses collected data to tune:
- Hysteresis windows
- Probe intervals
- Gossip fanout rates
- Retry backoffs
- Buffer limits
- Circuit breaker thresholds

See `../tuning/report.md` for before/after comparison.
