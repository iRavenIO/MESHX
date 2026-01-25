# MESHX Transport Architecture Roadmap
## Fast-Path First, Progressive Degradation, Production-Grade Survivability

**Date:** 2026-01-25
**Version:** 1.0
**Principle:** At ALL times, establish the FASTEST POSSIBLE connection. Degrade ONLY when necessary.

---

## Executive Summary

This roadmap transforms MESHX from a working prototype into a production-grade, highly survivable overlay network by implementing **fast-path-first transport architecture** with **layered degradation**.

**Core Philosophy:**
- **Fast-path priority:** Always attempt the fastest available connection method first
- **Progressive degradation:** Only fall back when specific, measurable triggers fire
- **Reversible transitions:** Always re-attempt fast paths when conditions improve
- **No central dependencies:** All decisions based on local measurements + gossip

**Target Performance (Production):**
- Cold start TTFB: <500ms (3-hop path, healthy network)
- Warm start TTFB: <200ms (cached paths)
- Failure detection: <10s (SWIM + transport timeouts)
- Path failover: <1s (multipath fast-reroute)
- Handshake overhead: <100ms (local network)

---

## Phase 0: Baseline Fast-Path Prototype (Current State + 2 weeks)

### Objectives
Establish baseline performance characteristics and implement fundamental fast-path mechanisms before adding complexity.

### Current State Assessment
✅ **Implemented:**
- Phase 1-3: Crypto, control-plane, multipath data plane
- SWIM liveness protocol (3s ping, 1s timeout, 30s suspect)
- NeighborManager with diversity scoring
- BBR congestion control per path

🔄 **Missing for Fast-Path:**
- Transport racing (parallel connection attempts)
- Path caching and proactive probing
- Fast handshake with session resumption
- RTT/success-rate based path ranking

### Fast-Path Strategy

**Connection Establishment (Single-Path Fast):**
1. **Target:** Establish first connection in <100ms (local network)
2. **Approach:**
   - Use QUIC as primary transport (0-RTT when possible)
   - Pre-resolve DNS (cache results for 5 minutes)
   - Keep persistent connections to known neighbors (idle timeout: 60s)
   - Prefer cached paths from previous successful connections

**Path Selection Ranking (Fast First):**
```
Score = (1 / RTT_ms) * (1 - loss_rate) * historical_success_rate

Where:
- RTT_ms: Moving average over last 10 probes (min 1ms to avoid div-by-zero)
- loss_rate: Packet loss over last 100 packets (0.0-1.0)
- historical_success_rate: Handshake success rate (0.0-1.0, default 0.5 for new)
```

**Measurement Collection:**
- RTT: Measure on every ACK (EWMA α=0.125)
- Loss: Sliding window over last 100 chunks
- Handshake success: Count (success / attempts) over last hour

### Implementation Checklist

**Week 1: Path Cache + RTT Measurement**
- [ ] Implement PathCache (`internal/multipath/path_cache.go`)
  - Store top 3 paths per exit node
  - TTL: 5 minutes (successful paths), 30s (failed paths)
  - Evict LRU when cache exceeds 100 entries
- [ ] Add RTT measurement to BBR
  - Update RTT on every ACK
  - Store EWMA (α=0.125) for smoothing
  - Persist in PathMetrics struct
- [ ] Implement path ranking algorithm
  - Score = (1/RTT) * (1-loss) * success_rate
  - Re-rank every 10s
  - Top path becomes primary

**Week 2: Fast Handshake Baseline**
- [ ] Optimize QUIC handshake
  - Enable 0-RTT where possible (session tickets)
  - Pre-compute identity signatures (cache for 1 hour)
  - Parallel nonce generation (avoid blocking)
- [ ] Add handshake success tracking
  - Metrics: attempts, successes, timeouts, rejections
  - Per-node tracking (LRU cache, max 1000 nodes)
  - Influence path ranking

**Testing:**
- Measure cold-start TTFB (no cached paths)
- Measure warm-start TTFB (cached paths)
- Verify RTT measurement accuracy (compare with `ping`)
- Stress test: 100 concurrent handshakes

**Exit Criteria:**
- ✅ Cold-start TTFB <500ms (3-hop, local network)
- ✅ Warm-start TTFB <200ms (cached path)
- ✅ RTT measurement ±5% of actual RTT
- ✅ PathCache evicts stale entries correctly

### Degradation Triggers (None Yet)
Phase 0 is fast-path only. Degradation mechanisms added in Phase 1+.

---

## Phase 1: Fast Handshake & Transport Racing (Weeks 3-5)

### Objectives
Minimize time-to-first-byte via parallel connection attempts and transport racing.

### Fast-Path Strategy

**Happy Eyeballs++ (Parallel Dialing):**
```
Attempt connections in parallel with staggered timers:

T+0ms:    Dial best path (highest score)
T+50ms:   Dial 2nd best path (if 1st not connected)
T+100ms:  Dial 3rd best path (if neither connected)
T+200ms:  Dial fallback (TCP if QUIC fails everywhere)

Use first connection that completes handshake successfully.
Cancel remaining attempts.
```

**Transport Racing (QUIC vs TCP):**
- Primary: QUIC (fast, 0-RTT capable)
- Fallback: TCP (triggered after 200ms if QUIC fails)
- Never wait for QUIC to definitively fail
- TCP attempts use same Happy Eyeballs stagger

**0-RTT QUIC Optimization:**
- Store session tickets after first successful handshake
- TTL: 24 hours (or until server rotates keys)
- Re-handshake if 0-RTT rejected (graceful fallback to 1-RTT)
- Cache per (exit_node_id, endpoint) tuple

### Degradation Triggers

**Trigger 1: Repeated Handshake Failures (Per-Path)**
```
Condition: handshake_fail_count ≥ 3 in last 60s
Action:   Deprioritize path (multiply score by 0.1)
Duration: 5 minutes
Reversal: Successful handshake resets fail_count
```

**Trigger 2: High RTT (Per-Path)**
```
Condition: RTT_avg > 200ms (for 30s continuous)
Action:   Mark path as "slow", deprioritize (score *= 0.5)
Duration: Until RTT_avg < 150ms for 60s
```

**Trigger 3: QUIC Unavailable (Global)**
```
Condition: All QUIC attempts timeout (3 attempts, 3 different paths)
Action:   Switch to TCP-only for 2 minutes
Reversal: Retry QUIC after 2 minutes
```

### Implementation Checklist

**Week 3: Happy Eyeballs Implementation**
- [ ] `internal/transport/dialer.go`: Parallel dialer
  - Staggered connection attempts (50ms intervals)
  - First-success-wins semantics
  - Cancel losing attempts
  - Metrics: dial attempts, wins per path, time-to-first-connect
- [ ] Integrate with PathCache
  - Rank paths by score
  - Feed top-3 to parallel dialer
  - Update success metrics on dial outcome

**Week 4: Transport Racing (QUIC/TCP)**
- [ ] Implement TCP transport (`internal/transport/tcp.go`)
  - TCP listener/dialer
  - Same framing as QUIC (length-prefixed messages)
  - Handshake protocol compatibility
- [ ] Add transport fallback logic
  - Try QUIC first (primary)
  - Start TCP attempt at T+200ms
  - First success wins
  - Track QUIC vs TCP usage (metrics)

**Week 5: 0-RTT QUIC & Session Resumption**
- [ ] Implement session ticket cache
  - Store tickets after successful handshake
  - Key: (exit_node_id, endpoint)
  - TTL: 24 hours
  - Evict LRU (max 500 tickets)
- [ ] Enable 0-RTT in QUIC config
  - Attempt 0-RTT when ticket available
  - Fall back to 1-RTT on rejection
  - Metrics: 0-RTT attempts, successes, rejections

**Testing:**
- **Parallel Dial Test:** Measure TTFB with 3 paths (varies RTT: 10ms, 50ms, 100ms)
  - Verify first path (10ms) wins
  - Verify losers canceled
- **Transport Racing Test:** Block QUIC port, verify TCP fallback works
- **0-RTT Test:** Measure handshake time (0-RTT vs 1-RTT)
  - Expected: 0-RTT saves ~1 RTT (10-50ms)

**Exit Criteria:**
- ✅ Parallel dial reduces TTFB by ≥30% (vs sequential)
- ✅ TCP fallback activates within 200ms when QUIC unavailable
- ✅ 0-RTT successful when session ticket valid
- ✅ Handshake overhead <100ms (local network, 0-RTT)

### Metrics Dashboard (New)
```
meshx_handshake_duration_ms (histogram, by transport)
meshx_dial_attempts_total (counter, by path_id)
meshx_dial_success_total (counter, by transport, by path_id)
meshx_quic_0rtt_attempts_total (counter)
meshx_quic_0rtt_success_total (counter)
```

---

## Phase 2: Path Caching + Early Multipath (Weeks 6-8)

### Objectives
Introduce multipath for bandwidth aggregation and fast failover while maintaining fast-path priority.

### Fast-Path Strategy

**Multipath Activation (Lazy, Performance-Driven):**
```
Single-Path Operation (Default):
- Use fastest path only
- Minimal overhead, maximum speed

Multipath Activation Conditions (ANY of):
1. Primary path RTT > 100ms AND secondary path RTT < 80ms
   → Add secondary for latency reduction
2. Primary path loss > 1% AND secondary path available
   → Add secondary for redundancy
3. Throughput demand > 5 Mbps AND primary saturated
   → Add secondary for bandwidth aggregation

Multipath Deactivation Conditions (ALL of):
1. Primary path RTT < 50ms AND loss < 0.1%
2. No throughput demand (idle for 10s)
→ Drop secondary paths, conserve resources
```

**Path Probing (Proactive):**
- Probe cached paths every 30s (even if not in use)
- Lightweight probe: ICMP echo or single QUIC packet
- Update PathCache metrics (RTT, reachability)
- Discover broken paths early (before flow setup)

**Multipath Scheduler (Delay-Aware):**
```
Scheduler: Weighted Round-Robin based on inverse RTT

Weight = (1 / RTT_ms) * (1 - loss_rate)

Send chunk on path with highest:
  score = weight - (queue_depth * RTT_ms)

This prevents slow paths from accumulating backlog.
```

### Degradation Triggers

**Trigger 4: Primary Path Degradation (Switch Fast-Path)**
```
Condition: Primary RTT increases by >50% for 10s
           OR loss_rate > 2% for 10s
Action:   Promote best secondary to primary
          Demote old primary to secondary
Duration: Permanent (until primary improves)
Reversal: Re-promote when old primary RTT < new primary RTT for 60s
```

**Trigger 5: All Paths Degraded (Emergency Multipath)**
```
Condition: All paths have RTT > 200ms OR loss > 5%
Action:   Activate ALL available paths (up to 5 max)
          Use aggressive forward error correction (FEC)
Duration: Until ≥1 path has RTT < 100ms AND loss < 1%
```

**Trigger 6: Exit Node Overload (Detected via Metrics)**
```
Condition: Exit reports receive_window = 0 for 5s
           (Flow control indicates saturation)
Action:   Find alternate exit node (if available)
          Fallback: Reduce send rate to 50% for 30s
Reversal: receive_window > 32 chunks for 10s
```

### Implementation Checklist

**Week 6: Proactive Path Probing**
- [ ] Implement PathProber (`internal/multipath/prober.go`)
  - Periodic probe (every 30s)
  - Lightweight: single QUIC/TCP packet or ICMP
  - Update PathCache with results
  - Mark unreachable paths (TTL: 30s)
- [ ] Add reachability metrics to PathCache
  - Last probe time
  - Consecutive failures count
  - Availability percentage (last 100 probes)

**Week 7: Multipath Activation Logic**
- [ ] Implement multipath decision engine
  - Evaluate conditions (RTT, loss, throughput)
  - Activate secondary paths lazily
  - Deactivate when unnecessary
  - Metrics: active_paths gauge, activation_events counter
- [ ] Enhance multipath scheduler
  - Delay-aware weighted round-robin
  - Queue depth consideration (prevent HoL blocking)
  - Fast-path preference (primary gets 70% of chunks)

**Week 8: Path Failover & Recovery**
- [ ] Fast failover on primary failure
  - Detect: 3 consecutive timeouts OR 10% loss
  - Action: Promote secondary within 500ms
  - Metrics: failover_events, failover_duration_ms
- [ ] Path recovery tracking
  - Monitor demoted paths
  - Re-promote when performance improves
  - Hysteresis: require 60s of good performance

**Testing:**
- **Multipath Activation Test:** Saturate primary path, verify secondary activates
- **Fast Failover Test:** Drop packets on primary, verify <1s failover
- **Path Recovery Test:** Restore primary, verify re-promotion after 60s
- **Probing Test:** Disconnect path, verify marked unreachable within 30s

**Exit Criteria:**
- ✅ Multipath activates when conditions met (RTT/loss/throughput)
- ✅ Single-path used when sufficient (no unnecessary overhead)
- ✅ Primary failover <1s (median)
- ✅ Path probing detects failures within 30s

### Metrics Dashboard (Enhanced)
```
meshx_active_paths_count (gauge, by flow_id)
meshx_multipath_activations_total (counter, by reason)
meshx_path_failover_duration_ms (histogram)
meshx_path_probe_success_total (counter, by path_id)
meshx_path_probe_failure_total (counter, by path_id)
```

---

## Phase 3: Control-Plane Hardening Integration (Weeks 9-10)

### Objectives
Integrate Phase 3 control-plane mechanisms (SUH, staleness, anti-entropy) WITHOUT slowing down data-plane fast paths.

### Fast-Path Strategy

**Control-Plane Staleness: NO Impact on Hot Path**
```
Staleness State → Data-Plane Behavior:

FRESH (MaxEpoch within 100 of peers):
  - Normal operation
  - All features enabled
  - No restrictions

STALE (MaxEpoch 100-500 behind):
  - Normal operation for existing flows
  - NEW flows: Allowed (with warning log)
  - Path discovery: Continues normally
  - Fast-path: UNAFFECTED

TOO_STALE (MaxEpoch >500 behind OR >1 hour old):
  - Existing flows: Continue (graceful degradation)
  - NEW flows: BLOCKED (return error to client)
  - Path discovery: DISABLED (use only cached paths)
  - Anti-entropy: Increase frequency (60s → 10s)
  - Gossip: Increase P0 fanout (all neighbors, 60s burst)
```

**Principle:** Control-plane staleness affects NEW connection decisions, NEVER degrades existing fast paths.

**AdminUpdate Propagation (P0 Fanout - Non-Blocking):**
- Critical updates (RevokeNode, AddNode): P0 queue (fanout to all neighbors for 30s)
- Gossip in background: Does NOT block data-plane operations
- If gossip saturates CPU (>80% usage): Throttle P0 fanout (1 message per 100ms)

### Degradation Triggers

**Trigger 7: Too-Stale Control-Plane (Restrict New Flows)**
```
Condition: MaxEpoch >500 behind peer average
           OR last SUH update >1 hour ago
Action:   Block NEW flow setup (existing flows unaffected)
          Increase anti-entropy frequency (60s → 10s)
          Gossip starvation alarm (log warning every 60s)
Duration: Until MaxEpoch within 100 of peer average
```

**Trigger 8: Revoked Neighbor Detected (Immediate Disconnect)**
```
Condition: RevokeNode update received for active neighbor
Action:   Close connection within 10s (grace period for in-flight packets)
          Remove from PathCache
          Block future connections to that NodeID
Duration: Permanent (until AddNode update for same NodeID)
```

### Implementation Checklist

**Week 9: Staleness State Machine**
- [ ] Implement staleness detector (`internal/controlplane/staleness_detector.go`)
  - Compute staleness from peer MaxEpoch hints (via gossip)
  - State transitions: FRESH → STALE → TOO_STALE
  - Metrics: current_staleness_state gauge, transitions counter
- [ ] Integrate with flow setup
  - Check staleness before allowing NEW flows
  - Existing flows: Ignore staleness (continue operation)
  - Log warnings at STALE, errors at TOO_STALE

**Week 10: AdminUpdate Handling**
- [ ] Implement non-blocking gossip fanout
  - P0 queue for critical updates
  - Background goroutine (does not block data-plane)
  - CPU throttling (if usage >80%)
- [ ] RevokeNode integration
  - Detect revoked neighbors
  - Close connections within 10s
  - Update PathCache (mark paths invalid)
  - Metrics: revoked_neighbors_total counter

**Testing:**
- **Staleness Test:** Delay AdminUpdate delivery, verify TOO_STALE blocks new flows
- **Revocation Test:** Revoke neighbor, verify disconnect within 10s
- **Gossip Saturation Test:** Send 1000 P0 updates, verify data-plane latency unaffected

**Exit Criteria:**
- ✅ TOO_STALE blocks new flows, existing flows unaffected
- ✅ Revoked neighbors disconnected within 10s
- ✅ Gossip CPU usage <20% under load
- ✅ Data-plane latency unchanged when control-plane busy

### Metrics Dashboard (Enhanced)
```
meshx_staleness_state (gauge: 0=FRESH, 1=STALE, 2=TOO_STALE)
meshx_flow_setup_rejected_staleness_total (counter)
meshx_revoked_neighbors_total (counter)
meshx_gossip_cpu_usage_percent (gauge)
```

---

## Phase 4: Extreme Survivability (Hostile Networks) (Weeks 11-13)

### Objectives
Handle severe network conditions (high loss, extreme latency, intermittent connectivity) while maintaining best-effort fast paths.

### Fast-Path Strategy

**Layered Degradation (Progressive):**
```
Layer 0: Healthy Network (RTT <100ms, loss <1%)
  → Single fast path, minimal overhead

Layer 1: Mild Degradation (RTT 100-300ms, loss 1-5%)
  → Add secondary path (multipath)
  → Increase probe frequency (30s → 10s)

Layer 2: Severe Degradation (RTT >300ms OR loss 5-15%)
  → Activate all paths (up to 5)
  → Forward Error Correction (FEC, 20% redundancy)
  → Disable 0-RTT (fall back to 1-RTT for reliability)

Layer 3: Extreme Degradation (RTT >1s OR loss >15%)
  → Chunk size reduction (1280B → 512B, reduce burst loss impact)
  → Aggressive retransmission (RTO_min = 500ms instead of 1s)
  → Disable multipath (too much overhead, single best path only)
  → Increase handshake timeout (5s → 15s)

Layer 4: Network Partition (No connectivity for >30s)
  → Suspend new flows
  → Keep existing flows in "zombie" mode (retry every 60s)
  → Gossip: Store-and-forward (queue updates, send when reconnected)
```

**Adaptive FEC (Only When Needed):**
```
FEC Activation:
  Condition: loss_rate > 5% for 30s
  Action:   Enable Reed-Solomon FEC (k=8, n=10)
            20% redundancy (2 parity chunks per 8 data chunks)
  Overhead: 25% bandwidth increase
  Reversal: loss_rate < 2% for 60s
```

**Chunk Size Adaptation:**
```
Normal:    1280 bytes (optimal for most MTUs)
Degraded:  640 bytes (when loss >10%)
Extreme:   512 bytes (when loss >15%)

Rationale: Smaller chunks reduce burst loss impact
           (Losing 1280B chunk is worse than losing 512B chunk)
```

### Degradation Triggers

**Trigger 9: High Packet Loss (Activate FEC)**
```
Condition: loss_rate > 5% for 30s (any path)
Action:   Enable FEC (20% redundancy)
          Reduce chunk size to 640B
Duration: Until loss_rate < 2% for 60s
```

**Trigger 10: Extreme Latency (Disable Fast Features)**
```
Condition: RTT_avg > 1s for 60s (all paths)
Action:   Disable 0-RTT (use 1-RTT only)
          Increase handshake timeout (5s → 15s)
          Reduce probe frequency (10s → 30s, conserve bandwidth)
Duration: Until RTT_avg < 500ms for 60s
```

**Trigger 11: Network Partition (Suspend Operations)**
```
Condition: All paths unreachable for 30s
Action:   Suspend NEW flows (return error immediately)
          Existing flows: Enter "zombie" mode (retry every 60s)
          Gossip: Store-and-forward (queue up to 1000 updates)
Duration: Until ≥1 path reachable
```

**Trigger 12: Oscillating Network (Hysteresis)**
```
Condition: Path state changes >5 times in 60s
Action:   Increase decision threshold (2x RTT/loss margins)
          Slow down adaptation (evaluate every 30s instead of 10s)
Duration: 5 minutes
Rationale: Prevent thrashing, stabilize decisions
```

### Implementation Checklist

**Week 11: FEC & Chunk Size Adaptation**
- [ ] Implement Reed-Solomon FEC (`internal/dataplane/fec.go`)
  - k=8, n=10 (20% redundancy)
  - Encode: Add 2 parity chunks per 8 data chunks
  - Decode: Recover lost chunks if ≤2 missing
- [ ] Add chunk size adaptation
  - Monitor loss rate per path
  - Reduce chunk size when loss >10%
  - Increase when loss <5%
  - Metrics: chunk_size_bytes gauge, adaptations_total counter

**Week 12: Extreme Degradation Handling**
- [ ] Implement aggressive retransmission
  - Reduce RTO_min (1s → 500ms)
  - Fast retransmit (3 SACKs → retransmit)
  - Metrics: retransmissions_total counter
- [ ] Handshake timeout adaptation
  - Increase timeout when RTT >1s
  - Metrics: handshake_timeouts_total counter

**Week 13: Partition Handling & Recovery**
- [ ] Implement zombie mode for flows
  - Keep state in memory
  - Retry connection every 60s
  - Expire after 1 hour (or client closes)
- [ ] Store-and-forward gossip
  - Queue AdminUpdates during partition
  - Fanout when reconnected
  - Limit: 1000 queued updates (FIFO eviction)

**Testing:**
- **FEC Test:** Simulate 10% loss, verify FEC recovers
- **Partition Test:** Disconnect all paths, verify zombie mode activates
- **Oscillation Test:** Flip path state rapidly, verify hysteresis stabilizes
- **Extreme Latency Test:** Simulate 2s RTT, verify 0-RTT disabled, handshake succeeds

**Exit Criteria:**
- ✅ FEC recovers chunks with ≤20% loss
- ✅ Partition recovery: Reconnects within 60s when network restored
- ✅ Oscillation: No more than 2 adaptations per minute (hysteresis works)
- ✅ Extreme latency: Handshake succeeds with 15s timeout

### Metrics Dashboard (Enhanced)
```
meshx_fec_enabled (gauge: 0=disabled, 1=enabled)
meshx_chunk_size_bytes (gauge)
meshx_network_partition_detected (gauge: 0=connected, 1=partitioned)
meshx_zombie_flows_count (gauge)
meshx_queued_gossip_updates_count (gauge)
```

---

## Phase 5: Optimization & Production Hardening (Weeks 14-16)

### Objectives
Final optimizations, profiling, stress testing, and production readiness.

### Fast-Path Strategy

**Micro-Optimizations (Profile-Driven):**
- **CPU Profiling:** Identify hot paths (likely: encryption, serialization, PathCache lookups)
- **Memory Profiling:** Reduce allocations in hot paths (chunk processing, message serialization)
- **Batch Operations:** Group crypto operations (encrypt 10 chunks together instead of 1-by-1)

**Connection Pooling:**
```
Persistent Connections to Known Neighbors:
- Keep connections alive (idle timeout: 60s)
- Reconnect immediately on close (if neighbor still authorized)
- Pre-warm connections to top-3 exits (based on historical usage)

Benefits:
- Eliminate handshake overhead for repeat connections
- Reduce TTFB by 50-100ms (no handshake delay)
```

**Caching Optimizations:**
```
PathCache Sharding:
- Shard by exit_node_id (16 shards)
- Reduces lock contention
- Each shard independently managed (LRU eviction)

Session Ticket Pre-fetch:
- Load session tickets on startup (from disk)
- Pre-populate cache with last 100 successful tickets
- Reduces cold-start handshake time
```

### Degradation Triggers (None - Focus on Optimization)
Phase 5 does NOT add new degradation triggers. Focus is on making existing fast paths faster.

### Implementation Checklist

**Week 14: Profiling & Micro-Optimizations**
- [ ] CPU profiling (pprof)
  - Identify top 10 hot functions
  - Optimize with zero-allocation techniques
  - Target: Reduce CPU per chunk by 20%
- [ ] Memory profiling
  - Reduce allocations in chunk processing
  - Reuse buffers (sync.Pool)
  - Target: Reduce allocs/op by 50%

**Week 15: Connection Pooling & Caching**
- [ ] Implement persistent connection pool
  - Keep connections to frequent neighbors
  - Reconnect automatically on close
  - Metrics: pooled_connections gauge
- [ ] PathCache sharding
  - 16 shards by exit_node_id
  - Per-shard locks (reduce contention)
  - Metrics: lock_contention_wait_ms histogram

**Week 16: Stress Testing & Tuning**
- [ ] Stress test: 1000 concurrent flows
  - Measure: TTFB, throughput, CPU, memory
  - Tune: Buffer sizes, goroutine pool sizes
- [ ] Chaos testing (Chaos Mesh)
  - Random packet loss (0-20%)
  - Random latency injection (0-500ms)
  - Random node failures
  - Verify: Graceful degradation, no crashes
- [ ] Load test: Sustained 10 Gbps aggregate
  - Measure: CPU per Gbps, memory growth
  - Tune: Batching, polling intervals

**Testing:**
- **Profiling:** Verify <10% CPU per 10 Mbps flow
- **Pooling:** Measure TTFB (warm vs cold start), verify >50ms improvement
- **Stress:** 1000 flows, TTFB <500ms (p99), no crashes
- **Chaos:** 20% packet loss, verify FEC activates, flows continue

**Exit Criteria:**
- ✅ CPU usage <10% per 10 Mbps flow
- ✅ Memory growth <1 GB per 1000 flows
- ✅ Warm-start TTFB <150ms (cached paths + pooled connections)
- ✅ Stress test: 1000 flows, no failures
- ✅ Chaos test: Survives 20% packet loss, 500ms latency

### Metrics Dashboard (Final)
```
meshx_cpu_usage_percent (gauge)
meshx_memory_usage_bytes (gauge)
meshx_pooled_connections_count (gauge)
meshx_ttfb_warm_start_ms (histogram)
meshx_ttfb_cold_start_ms (histogram)
```

---

## Final System Behavior Summary

### Healthy Network (RTT <100ms, loss <1%)
- **Connection:** QUIC with 0-RTT, single best path
- **TTFB:** <200ms (warm start), <500ms (cold start)
- **Throughput:** >10 Mbps per flow
- **Overhead:** Minimal (control-plane in background, <5% CPU)

### Mild Instability (RTT 100-300ms, loss 1-5%)
- **Connection:** QUIC with 1-RTT (0-RTT disabled if unreliable)
- **Multipath:** Activate secondary path (2 paths total)
- **TTFB:** <500ms (parallel dial helps)
- **Throughput:** >5 Mbps (multipath bandwidth aggregation)
- **Overhead:** Moderate (<10% CPU for multipath scheduling)

### Severe Instability (RTT >300ms OR loss 5-15%)
- **Connection:** QUIC/TCP fallback, all available paths (up to 5)
- **FEC:** Enabled (20% redundancy)
- **Chunk Size:** Reduced to 640B
- **TTFB:** <1s (aggressive retries)
- **Throughput:** >1 Mbps (best effort)
- **Overhead:** High (15-20% CPU for FEC + multipath)

### Extreme Degradation (RTT >1s OR loss >15%)
- **Connection:** TCP-only, single best path (multipath disabled - too much overhead)
- **FEC:** Enabled (20% redundancy)
- **Chunk Size:** Reduced to 512B
- **Handshake Timeout:** 15s (increased)
- **TTFB:** <5s (slow but reliable)
- **Throughput:** >100 Kbps (survival mode)
- **Overhead:** Moderate (FEC only, no multipath)

### Network Partition (>30s outage)
- **New Flows:** BLOCKED (immediate error)
- **Existing Flows:** Zombie mode (retry every 60s for 1 hour)
- **Gossip:** Store-and-forward (queue up to 1000 updates)
- **Recovery:** Automatic when ≥1 path reachable
- **Time to Recovery:** <60s (next retry cycle)

---

## Guaranteed vs Probabilistic Behavior

### GUARANTEED Behavior
- ✅ Fast path ALWAYS attempted first (never skip to fallback)
- ✅ Degradation ONLY when specific thresholds crossed (no guessing)
- ✅ Existing flows NEVER terminated due to control-plane staleness
- ✅ Revoked neighbors disconnected within 10s
- ✅ FEC activates when loss >5% (deterministic)

### PROBABILISTIC Behavior
- 🎲 Failure detection time: 1.5-34.5s (depends on SWIM timing)
- 🎲 Path discovery: May find 0-5 paths (depends on network topology)
- 🎲 Handshake success: Varies by network conditions (0-RTT may fail)
- 🎲 Throughput: Depends on multipath availability (1-5x bandwidth)

---

## Implementation Timeline Summary

| Phase | Weeks | Focus                     | Key Deliverable                     |
|-------|-------|---------------------------|-------------------------------------|
| 0     | 1-2   | Baseline Fast-Path        | PathCache, RTT measurement, ranking |
| 1     | 3-5   | Fast Handshake & Racing   | Happy Eyeballs, 0-RTT, TCP fallback |
| 2     | 6-8   | Multipath & Probing       | Lazy multipath, proactive probing   |
| 3     | 9-10  | Control-Plane Integration | Staleness handling, non-blocking    |
| 4     | 11-13 | Extreme Survivability     | FEC, partition handling, zombie mode|
| 5     | 14-16 | Optimization & Production | Profiling, pooling, stress testing  |

**Total Duration:** 16 weeks (4 months)

---

## Critical Constants & Timers Reference

### Connection & Handshake
- QUIC handshake timeout: 5s (normal), 15s (extreme degradation)
- TCP fallback delay: 200ms (from QUIC start)
- Happy Eyeballs stagger: 50ms between attempts
- 0-RTT session ticket TTL: 24 hours
- Idle connection timeout: 60s

### Path Management
- PathCache TTL: 5 minutes (success), 30s (failure)
- Path probe interval: 30s (normal), 10s (degraded)
- Path score re-rank: Every 10s
- Failover detection: 3 consecutive timeouts OR 10% loss
- Failover execution: <1s

### SWIM Liveness
- Ping interval: 3s
- Ping timeout: 1s (direct), 2s (indirect via ping-req)
- Suspicion timeout: 30s (grace period)
- Expected detection: 1.5-34.5s (avg ~17s)

### Control-Plane
- Staleness threshold: 100 epochs (FRESH→STALE), 500 epochs (STALE→TOO_STALE)
- Anti-entropy interval: 60s (FRESH), 30s (STALE), 10s (TOO_STALE)
- Gossip P0 fanout: 30s burst (critical updates)
- Revocation grace: 10s (for in-flight packets)

### Degradation Triggers
- High RTT threshold: 200ms (sustained 30s)
- High loss threshold: 5% (sustained 30s) → FEC
- Extreme loss threshold: 15% → chunk size reduction
- Partition detection: All paths down for 30s
- Zombie flow expiry: 1 hour (no connectivity)

### FEC & Adaptation
- FEC: k=8, n=10 (20% redundancy)
- FEC activation: loss >5% for 30s
- FEC deactivation: loss <2% for 60s
- Chunk size: 1280B (normal), 640B (degraded), 512B (extreme)
- RTO_min: 1s (normal), 500ms (degraded)

---

## Metrics & Monitoring Strategy

### Core Performance Metrics (RED Method)
- **Rate:** meshx_requests_total, meshx_flows_active
- **Errors:** meshx_handshake_failures_total, meshx_flow_setup_errors_total
- **Duration:** meshx_ttfb_ms (histogram), meshx_handshake_duration_ms (histogram)

### Fast-Path Health (Golden Signals)
- meshx_path_score (gauge, by path_id)
- meshx_rtt_avg_ms (gauge, by path_id)
- meshx_packet_loss_rate (gauge, by path_id)
- meshx_handshake_success_rate (gauge, by exit_node_id)

### Degradation Indicators
- meshx_fec_enabled (gauge: 0/1)
- meshx_multipath_active (gauge: 0/1)
- meshx_staleness_state (gauge: 0=FRESH, 1=STALE, 2=TOO_STALE)
- meshx_network_partition_detected (gauge: 0/1)

### Alerts (Prometheus)
```
# Fast-path degradation
alert: HighRTT
expr: meshx_rtt_avg_ms > 200 for 1m
severity: warning

# Partition detection
alert: NetworkPartition
expr: meshx_network_partition_detected == 1 for 1m
severity: critical

# Too-stale control-plane
alert: ControlPlaneStaleness
expr: meshx_staleness_state == 2 for 5m
severity: warning
```

---

## Success Criteria (Production Readiness)

### Performance (Healthy Network)
- ✅ Cold-start TTFB <500ms (p95)
- ✅ Warm-start TTFB <200ms (p95)
- ✅ Throughput >10 Mbps per flow
- ✅ CPU <10% per 10 Mbps flow

### Reliability (Degraded Network)
- ✅ Handshake success rate >95% (RTT <500ms, loss <10%)
- ✅ Path failover <1s (p99)
- ✅ FEC recovers ≥90% of lost chunks (loss ≤20%)
- ✅ Partition recovery <60s after network restored

### Scalability
- ✅ 1000 concurrent flows, no crashes
- ✅ Memory <1 GB per 1000 flows
- ✅ PathCache handles 10,000 entries

### Survivability
- ✅ Graceful degradation under all conditions (no sudden failures)
- ✅ Reversible transitions (re-optimize when network improves)
- ✅ No single point of failure (fully decentralized)

---

**Next Action:** Begin Phase 0 Week 1 - Implement PathCache and RTT measurement.

