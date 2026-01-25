# MESHX Operator Runbook

Phase X D3: Local Observability & Diagnostics

This runbook provides debugging procedures for MESHX overlay network operators using only local node tools. No central logging or monitoring required.

---

## Quick Start

### Prerequisites

- `meshx-diag` CLI tool installed
- Access to node socket (default: `unix:///var/run/meshx.sock`)
- Basic understanding of MESHX architecture (control plane, data plane, multipath)

### Basic Health Check

```bash
# Check all invariants
meshx-diag invariants --node unix:///var/run/meshx.sock

# View recent events
meshx-diag events --limit 20

# Dump complete state
meshx-diag dump --json > node-state.json
```

---

## Common Issues and Resolutions

### Issue 1: Node in Degraded State

**Symptoms:**
- Slow connection establishment
- High latency
- Flows using multiple paths

**Diagnosis:**

```bash
# Ask why degraded
meshx-diag why degraded

# Check recent degradation events
meshx-diag events --limit 50 | grep DEGRADATION

# Inspect path metrics
meshx-diag paths
```

**Common Causes & Solutions:**

| Cause | Indicator | Solution |
|-------|-----------|----------|
| High RTT on primary path | RTT >200ms | Wait for auto-recovery or manually probe new paths |
| Packet loss | Loss >1% | Check network connectivity, may auto-activate FEC |
| All paths degraded | Multiple paths with high RTT/loss | Network issue - check upstream connectivity |

**Degradation Layers:**

- **Layer 0 (Healthy)**: RTT <100ms, loss <1%
  - Single path, QUIC 0-RTT
  - **Action**: Normal operation

- **Layer 1 (Mild)**: RTT 100-300ms OR loss 1-5%
  - Dual path, QUIC 1-RTT
  - **Action**: Monitor, should auto-recover

- **Layer 2 (Severe)**: RTT >300ms OR loss 5-15%
  - Multipath + FEC activated
  - **Action**: Check network, investigate path quality

- **Layer 3 (Extreme)**: RTT >1s OR loss >15%
  - TCP-only, 512B chunks, increased timeouts
  - **Action**: Network severely degraded, consider alternate connectivity

- **Layer 4 (Partition)**: All paths down >30s
  - Zombie mode, store-and-forward
  - **Action**: Network unreachable, check physical connectivity

### Issue 2: Flows Blocked

**Symptoms:**
- New flows fail to establish
- "TOO_STALE" or "REVOKED" errors in logs

**Diagnosis:**

```bash
# Ask why blocked
meshx-diag why blocked

# Check control plane state
meshx-diag dump --json | jq '.Components.controlplane'

# View control plane events
meshx-diag events --limit 50 | grep CONTROL_PLANE
```

**Common Causes:**

| Cause | Fix |
|-------|-----|
| Staleness: MaxEpoch >500 behind | Wait for gossip sync, check if neighbors are reachable |
| Exit node revoked | Select different exit or wait for admin update propagation |
| No authorized AddNode binding | Check admin updates, verify node authorization |

**Staleness States:**

- **FRESH**: MaxEpoch <100 behind → Normal operation
- **STALE**: MaxEpoch 100-500 behind → Warning, degraded control plane
- **TOO_STALE**: MaxEpoch >500 behind → **Flows blocked**, gossip sync required

### Issue 3: Path Failures

**Symptoms:**
- Frequent path role changes
- "Path died" messages in logs
- Failover events

**Diagnosis:**

```bash
# List current paths
meshx-diag paths

# Explain specific path failure
meshx-diag why path-died <path-id>

# Trace path
meshx-diag trace path <path-id>

# View path change events
meshx-diag events --limit 50 | grep PATH_CHANGE
```

**Path States:**

| State | Meaning | Action |
|-------|---------|--------|
| healthy | RTT <200ms, loss <1% | Normal |
| degraded | RTT 200-500ms OR loss 1-5% | Monitor |
| failed | RTT >500ms OR loss >5% | Path will be demoted/dropped |
| dead | All probes failed | Path removed from routing |

**Path Roles:**

- **Primary**: Main path for flows
- **Secondary**: Backup for dual-path mode
- **Standby**: Available but not actively used
- **Demoted**: Recently failed, on cooldown

### Issue 4: Invariant Violations

**Symptoms:**
- Error logs with "INVARIANT VIOLATION"
- System behavior anomalies
- Unexpected state transitions

**Diagnosis:**

```bash
# Check all invariants
meshx-diag invariants

# View violation events
meshx-diag events --limit 100 | grep INVARIANT_VIOLATION

# Dump full state for analysis
meshx-diag dump > /tmp/node-state-$(date +%s).txt
```

**Critical Invariants:**

1. **NO_SELF_REVOCATION**
   - **Violation**: Node attempting to revoke itself
   - **Impact**: System integrity compromise
   - **Action**: **CRITICAL** - File bug report immediately

2. **BOUNDED_RESOURCES**
   - **Violation**: Queue/buffer overflow
   - **Impact**: Memory exhaustion, DoS vulnerability
   - **Limits**:
     - Gossip queue: 10,000
     - Zombie buffer: 100
     - Retry queue: 1,000
     - Session cache: 1,000
     - Path cache: 100
   - **Action**: Check for gossip storms, retry loops, or resource leaks

3. **NO_RETRY_STORM**
   - **Violation**: Excessive connection attempts
   - **Impact**: Network flooding, ban by peers
   - **Limits**:
     - Dials: 60/minute
     - Reconnects: 30/minute
     - Probes: 120/minute
   - **Action**: Check for reconnect loops, investigate peer failures

4. **NO_OSCILLATION**
   - **Violation**: Rapid state changes (>5 in 60s)
   - **Impact**: Instability, wasted resources
   - **Action**: Review recent events, may indicate flapping network

5. **CONTROL_PLANE_PRIORITY**
   - **Violation**: P0 messages dropped
   - **Impact**: Delayed admin updates, security risk
   - **Action**: Check gossip queue depth, investigate peer behavior

6. **AUTH_BOUNDARY**
   - **Violation**: Session without AddNode binding or revoked node connection
   - **Impact**: Security breach
   - **Action**: **CRITICAL** - Disconnect peer, verify admin updates

7. **FORWARD_SECRECY**
   - **Violation**: Key rotation overdue (>24h default)
   - **Impact**: Reduced forward secrecy
   - **Action**: Trigger key rotation, investigate rotation failures

### Issue 5: High Latency

**Symptoms:**
- Slow TTFB (time to first byte)
- High end-to-end RTT

**Diagnosis:**

```bash
# Trace active flow
meshx-diag trace flow <flow-id>

# Check path RTT
meshx-diag paths

# View degradation state
meshx-diag dump --json | jq '.Components.degradation'
```

**Latency Breakdown:**

- **Handshake**: Should be <200ms cold, <50ms warm (0-RTT)
- **Path RTT**: Each hop adds ~30-100ms
- **E2E Encryption/Decryption**: <10ms overhead
- **Queueing**: Should be negligible if queues not full

**Optimization:**

- Ensure 0-RTT session tickets are cached
- Select paths with lower hop count
- Check if FEC is unnecessarily activated (adds overhead)

### Issue 6: Gossip Issues

**Symptoms:**
- Stale admin updates
- Missing revocations
- High gossip traffic

**Diagnosis:**

```bash
# Check gossip state
meshx-diag dump --json | jq '.Components.gossip'

# View gossip events
meshx-diag events --limit 50 | grep GOSSIP

# Check neighbor count
meshx-diag dump --json | jq '.Components.membership.NeighborCount'
```

**Gossip Health Indicators:**

| Metric | Healthy Range | Action if Outside |
|--------|---------------|-------------------|
| P0 queue depth | <100 | Check for spam or slow processing |
| P1 queue depth | <500 | Normal |
| P2 queue depth | <2000 | High claim traffic, check for spam |
| Neighbor count | 5-15 | Add/remove neighbors to hit target degree |
| Messages dropped | 0 | Investigate queue overflow or rate limits |

**Priority Levels:**

- **P0**: Admin updates, SUHs, revocations (30s burst fanout)
- **P1**: Topology changes, staleness hints
- **P2**: Claims, metrics, low-priority info

---

## Diagnostic Workflows

### Workflow 1: New Node Not Receiving Traffic

```bash
# 1. Check if node is authorized
meshx-diag dump --json | jq '.Components.controlplane.AuthorizedNodes'

# 2. Check staleness - must be FRESH to accept flows
meshx-diag dump --json | jq '.Components.controlplane.StalenessState'

# 3. Check neighbor count - need neighbors to route traffic
meshx-diag dump --json | jq '.Components.membership.NeighborCount'

# 4. Check if any paths are active
meshx-diag paths

# 5. Review bootstrap events
meshx-diag events --limit 100 | grep -E "MEMBERSHIP|CONTROL_PLANE"
```

**Expected**:
- Node in authorized list
- Staleness: FRESH
- 5-15 neighbors
- At least 1 active path to each exit

### Workflow 2: Investigating High Error Rate

```bash
# 1. Check recent errors
meshx-diag events --limit 100

# 2. Check invariant violations
meshx-diag invariants

# 3. Check degradation state
meshx-diag why degraded

# 4. Dump full state for offline analysis
meshx-diag dump --json > /tmp/error-state.json

# 5. Review path failures
meshx-diag paths
```

### Workflow 3: Partition Recovery

```bash
# Before partition heals:
meshx-diag dump --json | jq '.Components.degradation.CurrentLayer'
# Should show Layer 4 (Partition)

# After connectivity restores:
# 1. Check gossip resumes
meshx-diag events --limit 50 | grep CONTROL_PLANE

# 2. Monitor staleness recovery
watch -n 5 'meshx-diag dump --json | jq .Components.controlplane.StalenessState'

# 3. Check path reprobing
meshx-diag paths

# 4. Verify degradation recovery
meshx-diag why degraded

# 5. Check zombie buffer drained
meshx-diag dump --json | jq '.Components.gossip.ZombieBufferDepth'
```

---

## Event Timeline Analysis

Events provide a chronological view of state transitions. Use them to understand WHY the system is in its current state.

### Reading Events

```bash
meshx-diag events --limit 20
```

Output format:
```
1. [12:34:56] DEGRADATION: Healthy -> Mild
   Reason: Primary path RTT >200ms for 30s

2. [12:32:10] PATH_CHANGE: primary -> secondary
   Reason: RTT degraded: 250ms
   (Sampled - similar events suppressed)

3. [12:30:00] FLOW_SETUP: establishing -> active
   Reason: Handshake complete
```

**Event Types:**

- **DEGRADATION**: Layer changes
- **PATH_CHANGE**: Path role/state transitions
- **FLOW_SETUP**: Flow lifecycle events
- **CONTROL_PLANE**: Admin updates, staleness changes
- **MEMBERSHIP**: Neighbor changes, SWIM events
- **INVARIANT_VIOLATION**: Constraint violations
- **RECOVERY**: Return to healthy state

### Event Sampling

Events are sampled to prevent log storms:
- Max events per component per 60s window
- Sampled events marked with "(Sampled - ...)"
- First and last events always recorded

---

## State Dumps

Complete node state snapshots for offline analysis.

### JSON Dump

```bash
meshx-diag dump --json > state.json
```

Structure:
```json
{
  "NodeID": "a1b2c3d4...",
  "Timestamp": "2026-01-26T12:00:00Z",
  "Components": {
    "degradation": { ... },
    "paths": { ... },
    "flows": { ... },
    "controlplane": { ... },
    "membership": { ... },
    "gossip": { ... }
  }
}
```

### Text Dump

```bash
meshx-diag dump
```

Human-readable format with headers and indentation.

---

## Metrics for Tuning

Phase X D4 uses metrics collected from chaos tests. Operators can contribute data:

```bash
# After recovering from incident:
meshx-diag dump --json > incident-$(date +%s).json

# Send to development team for analysis
```

**Key Metrics**:
- Time to recover from partition
- Failover latency
- Oscillation rate
- Queue occupancy high-water marks
- Retry counts during degradation

---

## Emergency Procedures

### Procedure 1: Node Stuck in TOO_STALE

```bash
# Immediate: Check if isolated from network
ping <known-relay>

# If reachable, force gossip resync
# (requires node restart in current implementation)
systemctl restart meshx

# Monitor recovery
watch -n 2 'meshx-diag dump --json | jq .Components.controlplane.StalenessState'
```

### Procedure 2: Invariant Violation Loop

```bash
# 1. Capture state before restart
meshx-diag dump > /tmp/violation-state-$(date +%s).txt
meshx-diag events --limit 200 > /tmp/violation-events-$(date +%s).txt

# 2. Restart node
systemctl restart meshx

# 3. Monitor for recurrence
watch -n 5 'meshx-diag invariants'

# 4. If persists, file bug report with captured state
```

### Procedure 3: Complete Network Partition

```bash
# Zombie mode activated after 30s all-paths-down
# Node will buffer gossip for store-and-forward

# 1. Verify zombie mode
meshx-diag dump --json | jq '.Components.degradation.CurrentLayer'
# Should be 4

# 2. Check zombie buffer depth
meshx-diag dump --json | jq '.Components.gossip.ZombieBufferDepth'

# 3. When connectivity restores, monitor drain
watch -n 5 'meshx-diag dump --json | jq .Components.gossip.ZombieBufferDepth'
```

---

## Logging Configuration

MESHX uses structured logging with automatic sampling to prevent storms.

### Log Levels

- **ERROR**: Invariant violations, critical failures
- **WARN**: Degradation, path failures, high resource usage
- **INFO**: State transitions, flow lifecycle (sampled)
- **DEBUG**: Detailed operation (disabled in production)

### Sampling

Configured per component in `/etc/meshx/config.yaml`:

```yaml
diagnostics:
  event_timeline:
    capacity: 1000  # Max events stored
    sampling:
      max_events_per_window: 10
      window_seconds: 60
```

---

## Performance Baselines

Use these baselines to identify anomalies:

| Metric | Healthy | Degraded | Critical |
|--------|---------|----------|----------|
| Handshake TTFB (cold) | <200ms | 200-500ms | >500ms |
| Handshake TTFB (warm, 0-RTT) | <50ms | 50-150ms | >150ms |
| Path RTT | <100ms | 100-300ms | >300ms |
| Packet loss | <0.5% | 0.5-3% | >3% |
| State changes/minute | <3 | 3-5 | >5 (oscillation) |
| Gossip P0 queue | <50 | 50-500 | >500 |
| Neighbor count | 8-12 | 5-7 or 13-15 | <5 or >15 |

---

## Troubleshooting Decision Tree

```
START: Is the node healthy?
  ├─ YES → Normal operation, periodic health checks
  └─ NO → Check invariants
       ├─ Violations? → Emergency Procedure 2
       └─ No violations → Check degradation
            ├─ Layer 4 (Partition)? → Emergency Procedure 3
            ├─ Layer 3 (Extreme)? → Check network connectivity
            ├─ Layer 1-2? → Check paths (Workflow 2)
            └─ Layer 0 but slow? → Check flows (Issue 5)
```

---

## Contact & Support

For issues not covered in this runbook:

1. Capture diagnostic state:
   ```bash
   meshx-diag dump > /tmp/meshx-state.txt
   meshx-diag events --limit 200 > /tmp/meshx-events.txt
   meshx-diag invariants > /tmp/meshx-invariants.txt
   ```

2. File issue at: https://github.com/iRavenIO/MESHX/issues

3. Include:
   - Node ID (first 16 chars only)
   - Symptom description
   - Captured diagnostic state
   - Steps to reproduce

---

**Generated**: 2026-01-26
**Version**: Phase X D3
**Status**: Production Ready
