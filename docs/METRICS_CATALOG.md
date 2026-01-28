# MESHX Metrics Catalog

**Version**: Phase 8 Sprint 7
**Last Updated**: 2026-01-27

---

## Table of Contents

1. [Overview](#overview)
2. [Session Enforcement Metrics](#session-enforcement-metrics)
3. [Recovery Metrics](#recovery-metrics)
4. [Cache Metrics](#cache-metrics)
5. [Message Processing Metrics](#message-processing-metrics)
6. [Encryption Metrics](#encryption-metrics)
7. [Health & Diagnostics](#health--diagnostics)
8. [Metric Interpretation Guidelines](#metric-interpretation-guidelines)
9. [Anti-Patterns](#anti-patterns)

---

## Overview

MESHX metrics are **read-only observability signals**. They:

- **DO NOT affect enforcement logic** - Metrics failures never propagate
- **DO NOT expose topology** - No per-peer or per-session identifiers
- **HAVE bounded cardinality** - Max 100 unique label combinations per metric
- **ARE fire-and-forget** - Emission failures are logged, not fatal

**Metrics Endpoint**: `http://localhost:9090/metrics` (Prometheus format)
**Health Endpoint**: `http://localhost:9090/health` (JSON format)

---

## Session Enforcement Metrics

### `meshx_session_admission_total`

**Type**: Counter
**Labels**: `decision` (admit, deny_no_identity, deny_expired, deny_cache_evicted, deny_not_in_allowed_set)

**What it measures**: Total session admission attempts and their outcomes.

**What it DOES mean**:
- `decision="admit"` → Peer successfully passed identity verification
- `decision="deny_no_identity"` → Peer has no verified certificate in cache
- `decision="deny_expired"` → Peer's certificate has expired
- `decision="deny_cache_evicted"` → Peer's identity was evicted from cache
- `decision="deny_not_in_allowed_set"` → Peer has no active session

**What it DOES NOT mean**:
- High denial rate ≠ Attack (could be normal churn)
- Admit count ≠ Active sessions (sessions can terminate)
- Low admit rate ≠ Network partition (check recovery metrics)

**Useful queries**:
```promql
# Session admission rate (admits/sec)
rate(meshx_session_admission_total{decision="admit"}[5m])

# Session denial rate by reason
rate(meshx_session_admission_total{decision=~"deny_.*"}[5m])

# Admission success ratio
sum(rate(meshx_session_admission_total{decision="admit"}[5m])) /
sum(rate(meshx_session_admission_total[5m]))
```

---

### `meshx_active_sessions`

**Type**: Gauge
**Labels**: None

**What it measures**: Current number of active, identity-verified sessions.

**What it DOES mean**:
- Current peer connectivity count
- Upper bound on concurrent message processing capacity

**What it DOES NOT mean**:
- Network size (you only see YOUR sessions, not global peer count)
- Desired session count (no target value exists)
- Health status (low count could be intentional isolation)

**Useful queries**:
```promql
# Current active sessions
meshx_active_sessions

# Session count trend
delta(meshx_active_sessions[1h])
```

---

### `meshx_session_termination_total`

**Type**: Counter
**Labels**: `reason` (expired, network_close, revocation, session_key_rotation, manual)

**What it measures**: Total session terminations and why they ended.

**What it DOES mean**:
- `reason="expired"` → Certificate expired (normal)
- `reason="network_close"` → Connection lost (normal churn)
- `reason="revocation"` → Admin revoked certificate (enforcement)
- `reason="session_key_rotation"` → Reconnection with new key (normal)

**What it DOES NOT mean**:
- High termination rate ≠ Problem (depends on churn rate)
- Revocation count ≠ Attack count (could be legitimate admin action)

**Useful queries**:
```promql
# Termination rate by reason
rate(meshx_session_termination_total[5m])

# Revocation events
increase(meshx_session_termination_total{reason="revocation"}[1h])
```

---

## Recovery Metrics

### `meshx_recovery_attempts_total`

**Type**: Counter
**Labels**: `result` (success, failure, timeout)

**What it measures**: Total recovery round attempts and their outcomes.

**What it DOES mean**:
- `result="success"` → Recovery restored connectivity to ≥3 peers
- `result="failure"` → Recovery exhausted max cycles without success
- `result="timeout"` → Recovery timed out before completing

**What it DOES NOT mean**:
- Recovery attempts ≠ Network partitions (could be transient dips)
- Failure count ≠ Unavailability (check session count)

**Useful queries**:
```promql
# Recovery success rate
sum(rate(meshx_recovery_attempts_total{result="success"}[5m])) /
sum(rate(meshx_recovery_attempts_total[5m]))

# Recovery failures
rate(meshx_recovery_attempts_total{result="failure"}[5m])
```

---

### `meshx_recovery_cycles_total`

**Type**: Counter
**Labels**: `approach` (cache, suggestion, hybrid)

**What it measures**: Recovery cycles executed by approach.

**What it DOES mean**:
- `approach="cache"` → Persistent cache was used
- `approach="suggestion"` → Neighbor suggestions were used
- `approach="hybrid"` → Both approaches were used

**What it DOES NOT mean**:
- Approach preference (system uses both as needed)
- Approach effectiveness (check recovery_attempts_total)

**Useful queries**:
```promql
# Recovery approach distribution
rate(meshx_recovery_cycles_total[5m])
```

---

### `meshx_recovery_connection_attempts_total`

**Type**: Counter
**Labels**: `result` (success, failed_timeout, failed_cert, failed_handshake)

**What it measures**: Individual connection attempts during recovery.

**What it DOES mean**:
- `result="success"` → Connection + handshake succeeded
- `result="failed_timeout"` → Network timeout
- `result="failed_cert"` → Certificate validation failed
- `result="failed_handshake"` → Handshake protocol error

**What it DOES NOT mean**:
- Failures ≠ Attacks (could be stale cache entries)
- Timeout count ≠ NAT issues (check endpoint reachability separately)

**Useful queries**:
```promql
# Recovery connection success rate
sum(rate(meshx_recovery_connection_attempts_total{result="success"}[5m])) /
sum(rate(meshx_recovery_connection_attempts_total[5m]))

# Certificate failures (potential stale cache)
rate(meshx_recovery_connection_attempts_total{result="failed_cert"}[5m])
```

---

### `meshx_recovery_active`

**Type**: Gauge
**Labels**: None

**What it measures**: Recovery state (0=inactive, 1=active).

**What it DOES mean**:
- `1` → Recovery is currently running
- `0` → Node has sufficient peers

**What it DOES NOT mean**:
- Recovery active ≠ Network partition
- Recovery inactive ≠ Healthy network (check session count)

**Useful queries**:
```promql
# Is recovery active?
meshx_recovery_active

# Recovery duration
time() - (meshx_recovery_active == 1) * time()
```

---

### `meshx_recovery_budget_consumed`

**Type**: Counter
**Labels**: `type` (attempts, time)

**What it measures**: Recovery budget consumption.

**What it DOES mean**:
- Tracks resource consumption during recovery
- Prevents unbounded connection attempts

**What it DOES NOT mean**:
- Budget exhaustion ≠ Failure (check recovery_attempts_total)

---

## Cache Metrics

### `meshx_identity_cache_operations_total`

**Type**: Counter
**Labels**: `operation` (hit, miss, add, evict)

**What it measures**: Identity cache operations.

**What it DOES mean**:
- `operation="hit"` → Identity found and valid
- `operation="miss"` → Identity not found or expired
- `operation="add"` → Identity added to cache
- `operation="evict"` → Identity evicted (LRU or expired)

**What it DOES NOT mean**:
- Miss rate ≠ Problem (depends on churn)
- Eviction count ≠ Memory pressure (cache is bounded)

**Useful queries**:
```promql
# Identity cache hit rate
sum(rate(meshx_identity_cache_operations_total{operation="hit"}[5m])) /
sum(rate(meshx_identity_cache_operations_total{operation=~"hit|miss"}[5m]))

# Eviction rate
rate(meshx_identity_cache_operations_total{operation="evict"}[5m])
```

---

### `meshx_peer_cache_operations_total`

**Type**: Counter
**Labels**: `operation` (hit, miss, add, save, load)

**What it measures**: Persistent peer cache operations.

**What it DOES mean**:
- `operation="hit"` → Cached peer found
- `operation="miss"` → Cached peer not found or expired
- `operation="add"` → Peer added to cache
- `operation="save"` → Cache persisted to disk
- `operation="load"` → Cache loaded from disk

**What it DOES NOT mean**:
- Save/load count ≠ Disk I/O problems
- Miss rate ≠ Recovery effectiveness

**Useful queries**:
```promql
# Peer cache hit rate
sum(rate(meshx_peer_cache_operations_total{operation="hit"}[5m])) /
sum(rate(meshx_peer_cache_operations_total{operation=~"hit|miss"}[5m]))
```

---

### `meshx_suggestion_cache_operations_total`

**Type**: Counter
**Labels**: `operation` (add, reject_invalid, reject_rate_limit)

**What it measures**: Suggestion cache operations.

**What it DOES mean**:
- `operation="add"` → Suggestion accepted
- `operation="reject_invalid"` → Suggestion failed validation
- `operation="reject_rate_limit"` → Suggestion rate limited

**What it DOES NOT mean**:
- Rejection rate ≠ Malicious peers
- Accept rate ≠ Recovery success

**Useful queries**:
```promql
# Suggestion acceptance rate
sum(rate(meshx_suggestion_cache_operations_total{operation="add"}[5m])) /
sum(rate(meshx_suggestion_cache_operations_total[5m]))
```

---

### `meshx_cache_size`

**Type**: Gauge
**Labels**: `cache` (identity, peer, suggestion)

**What it measures**: Current size of various caches.

**What it DOES mean**:
- Current memory usage by cache type
- Cache utilization

**What it DOES NOT mean**:
- Cache size ≠ Memory limit reached (caches are bounded)
- Low cache size ≠ Problem

**Useful queries**:
```promql
# Cache sizes
meshx_cache_size

# Cache utilization trend
delta(meshx_cache_size[1h])
```

---

## Message Processing Metrics

### `meshx_messages_processed_total`

**Type**: Counter
**Labels**: `type` (gossip, admin), `result` (success, denied)

**What it measures**: Message processing outcomes by type.

**What it DOES mean**:
- `type="gossip", result="success"` → Gossip message accepted
- `type="gossip", result="denied"` → Gossip message rejected (no session)
- `type="admin", result="success"` → Admin message accepted
- `type="admin", result="denied"` → Admin message rejected (no session)

**What it DOES NOT mean**:
- Denial rate ≠ Attack (could be messages from disconnected peers)
- Success rate ≠ Message validity (enforcement only checks session)

**Useful queries**:
```promql
# Message processing rate
rate(meshx_messages_processed_total[5m])

# Denial rate
rate(meshx_messages_processed_total{result="denied"}[5m])
```

---

## Encryption Metrics

### `meshx_encryption_operations_total`

**Type**: Counter
**Labels**: `operation` (encrypt, decrypt), `result` (success, error)

**What it measures**: Encryption/decryption operations and outcomes.

**What it DOES mean**:
- `operation="encrypt", result="success"` → Message encrypted
- `operation="decrypt", result="success"` → Message decrypted
- `operation="decrypt", result="error"` → Decryption failed (tampering or wrong key)

**What it DOES NOT mean**:
- Decryption errors ≠ Active attack (could be protocol bugs)
- Encryption count ≠ Throughput (one message may have multiple chunks)

**Useful queries**:
```promql
# Decryption error rate
rate(meshx_encryption_operations_total{operation="decrypt",result="error"}[5m])

# Encryption success rate
sum(rate(meshx_encryption_operations_total{result="success"}[5m])) /
sum(rate(meshx_encryption_operations_total[5m]))
```

---

## Health & Diagnostics

### `meshx_node_health`

**Type**: Gauge
**Labels**: `component` (session_enforcement, recovery, cache, etc.)

**What it measures**: Per-component health status (0=unhealthy, 1=healthy).

**What it DOES mean**:
- Component is functional and passing internal health checks

**What it DOES NOT mean**:
- Healthy ≠ Optimal performance
- Unhealthy ≠ Node failure (component may be disabled)

**Useful queries**:
```promql
# Component health
meshx_node_health

# Unhealthy components
meshx_node_health == 0
```

---

### `meshx_enforcement_enabled`

**Type**: Gauge
**Labels**: `type` (session, recovery)

**What it measures**: Enforcement subsystem status (0=disabled, 1=enabled).

**What it DOES mean**:
- Enforcement is configured and active

**What it DOES NOT mean**:
- Enabled ≠ Working correctly (check health metrics)

---

## Metric Interpretation Guidelines

### General Principles

1. **Metrics are advisory, not authoritative** - Use them to inform investigation, not automated remediation
2. **Context matters** - A "high" denial rate depends on expected churn
3. **Trends are more important than absolutes** - Sudden changes matter more than values
4. **Correlate metrics** - Session denials + low recovery success = investigate
5. **Metrics have limited visibility** - You only see YOUR node's perspective

### Reading Trends

**Increasing session denials**:
- Could mean: New peers with invalid certificates, clock skew, revocations
- Check: Certificate expiry distribution, admin activity logs, system clock

**Decreasing active sessions**:
- Could mean: Network partition, seed unreachability, configuration change
- Check: Recovery active status, recovery success rate, network connectivity

**High recovery failure rate**:
- Could mean: Stale peer cache, invalid suggestions, network issues
- Check: Recovery connection attempt results, peer cache hit rate, endpoints

**Decryption errors**:
- Could mean: Protocol mismatch, replay attacks, implementation bugs
- Check: Peer versions, session establishment logs, counter monotonicity

---

## Anti-Patterns

### ❌ DO NOT

1. **Auto-remediation based on metrics**
   - ❌ `if denial_rate > threshold: restart_node()`
   - ✅ `if denial_rate > threshold: alert_operator()`

2. **Per-peer alerting**
   - ❌ `alert: peer X has high denial rate`
   - ✅ `alert: aggregate denial rate increasing`

3. **Absolute thresholds without context**
   - ❌ `alert: active_sessions < 10`
   - ✅ `alert: active_sessions decreased by 50% in 10min`

4. **Metrics as SLA indicators**
   - ❌ `SLA: 99.9% session admission success`
   - ✅ `SLA: 99.9% uptime of enforcement subsystem`

5. **Ignoring bounded cardinality**
   - ❌ Adding per-peer labels to metrics
   - ✅ Using aggregate metrics only

### ✅ DO

1. **Use metrics for investigation**
   - High denial rate → Check logs for specific peer IDs and reasons
   - Recovery failures → Manually inspect peer cache contents

2. **Establish baselines over time**
   - Track normal denial rate for YOUR network
   - Understand YOUR typical recovery patterns

3. **Correlate with external signals**
   - Network monitoring (packet loss, latency)
   - System monitoring (CPU, memory, disk)
   - Application logs (specific denial reasons)

4. **Alert on symptoms, not guesses**
   - ✅ `alert: recovery has been active for >10 minutes`
   - ❌ `alert: possible network partition detected`

---

## Performance Impact

**Measured overhead** (Phase 8 Sprint 7 benchmarks):
- Counter increment: ~440 ns/op, 440 B/op, 7 allocs/op
- Gauge set: ~440 ns/op, 432 B/op, 7 allocs/op
- Cardinality check (first-time): ~470 ns/op
- Cardinality check (cached): ~500 ns/op
- Concurrent access: ~628 ns/op

**Total overhead**: <1% CPU, <10MB memory

**Failure modes**: Panics recovered, errors logged only

---

## Summary

MESHX metrics provide **observability into enforcement and recovery**, not control.

**Use them to**:
- Understand normal behavior
- Detect anomalies
- Guide manual investigation

**Do NOT use them to**:
- Automatically remediate
- Make enforcement decisions
- Violate zero-trust principles

**When in doubt**: Emit fewer metrics, aggregate more, assume attackers are watching.
