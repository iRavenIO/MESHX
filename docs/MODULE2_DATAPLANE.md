# MESHX Module 2 - Multipath Data Plane Specification

**Version**: 1.0
**Date**: 2026-01-26
**Status**: SPECIFICATION - Implementation Ready
**Dependencies**: Module 1 (Runtime, PathCache, Gossip)

---

## TABLE OF CONTENTS

1. [Overview](#overview)
2. [Packet Formats](#packet-formats)
3. [Flow Lifecycle](#flow-lifecycle)
4. [Chunking & Sequencing](#chunking--sequencing)
5. [ACK & SACK Protocol](#ack--sack-protocol)
6. [Multipath Scheduling](#multipath-scheduling)
7. [Congestion Control (BBR)](#congestion-control-bbr)
8. [Loss Recovery](#loss-recovery)
9. [Relay Queue Management](#relay-queue-management)
10. [Path Discovery & Probing](#path-discovery--probing)
11. [Failure Handling](#failure-handling)
12. [Configuration Reference](#configuration-reference)
13. [Performance Tuning](#performance-tuning)
14. [Troubleshooting](#troubleshooting)

---

## OVERVIEW

### Goals

Module 2 implements a **multipath, congestion-controlled data plane** with:
- Ordered byte stream transport (OST) over unreliable multipath network
- Sub-second failover and warm-start performance
- BBR-like congestion control with fairness
- Forward secrecy (per-chunk encryption keys)
- Relay queue management with ECN/RED

### Architecture Principles

1. **End-to-End Encryption**: Relays never decrypt E2E payload
2. **Local Decisions**: No global topology, path selection based on local observations
3. **Bounded Resources**: All buffers, queues, and inflight maps are bounded
4. **Forward Secrecy**: Per-chunk message keys, promptly deleted
5. **Graceful Degradation**: Performance degrades gracefully under staleness/failures

### Key Metrics

| Metric | Target | Measurement |
|--------|--------|-------------|
| Warm-start TTFB | <100ms | Time to first byte with cached paths |
| Cold-start TTFB | <500ms | Time to first byte with path discovery |
| Failover time | <1s | Path failure to recovery |
| Reordering bound | <5% | Out-of-order chunks at receiver |
| Throughput | Best-effort | Saturate available paths (BBR fairness) |

---

## PACKET FORMATS

### FlowSetup Message

Initiates a flow from Client to Exit.

```
+------------------+------------------+
| proto (4 bytes)  | flow_id (16 B)   |
+------------------+------------------+
| exit_node_id (32 bytes)             |
+-------------------------------------+
| dest_endpoint (variable, max 256)   |
+-------------------------------------+
| mode (4 bytes)   | reserved         |
+------------------+------------------+
| client_eph_pub (32 bytes)           |
+-------------------------------------+
| sig_client (64 bytes)               |
+-------------------------------------+
| timestamp (8 bytes)                 |
+-------------------------------------+

proto: 0x0002 (Module 2)
flow_id: Random 16 bytes (unique per flow)
exit_node_id: SHA-256(Exit identity public key)
dest_endpoint: "host:port" or "IP:port" (UTF-8)
mode: FLOW_MODE_OST (0x01)
client_eph_pub: X25519 ephemeral public key
sig_client: Ed25519(identity_key, canonical(FlowSetup))
timestamp: Unix timestamp (nanoseconds, replay protection)
```

**Size**: ~180 bytes typical

### FlowSetupAck Message

Exit confirms flow establishment.

```
+------------------+------------------+
| proto (4 bytes)  | flow_id (16 B)   |
+------------------+------------------+
| exit_eph_pub (32 bytes)             |
+-------------------------------------+
| recv_window_chunks (4 bytes)        |
+-------------------------------------+
| sig_exit (64 bytes)                 |
+-------------------------------------+
| timestamp (8 bytes)                 |
+-------------------------------------+

recv_window_chunks: Receiver window size (default 500)
```

**Size**: ~130 bytes

### Chunk Message

Carries encrypted payload over multiple hops.

```
+----------------------------------+
| hop_header_ciphertext (variable) |
+----------------------------------+
| e2e_ciphertext (variable)        |
+----------------------------------+

hop_header_ciphertext: Encrypted HopHeader + 16-byte AEAD tag
e2e_ciphertext: Encrypted ChunkPayload + 16-byte AEAD tag
```

**Total Size**: Typically <1400 bytes (fits in single UDP datagram)

#### HopHeader (after per-hop decryption)

```
+------------------+------------------+
| local_flow_id (8)| path_id (4)      |
+------------------+------------------+
| chunk_seq (8 bytes)                 |
+-------------------------------------+
| ttl (4) | flags (4) | e2e_len (4)   |
+------------------+------------------+
| next_hop_token (16 bytes)           |
+-------------------------------------+
| hop_auth_tag (16 bytes)             |
+-------------------------------------+

local_flow_id: Per-hop flow identifier (session-local)
path_id: Multipath identifier (0-2 typically)
chunk_seq: Monotonic sequence number (per-path)
ttl: Hop limit (decremented per relay, max 8)
flags: [ECN(2 bits) | ACK(1) | PROBE(1) | reserved(28)]
e2e_len: Length of e2e_ciphertext (validation)
next_hop_token: Identifies next relay session
hop_auth_tag: AEAD tag for per-hop auth
```

**Size**: 64 bytes

#### ChunkPayload (after E2E decryption)

```
+------------------+------------------+
| seq (8 bytes)    | offset (8 bytes) |
+------------------+------------------+
| flags (4)        | payload_len (4)  |
+------------------+------------------+
| payload (variable, max 1280 bytes)  |
+-------------------------------------+

seq: E2E sequence number (for reassembly)
offset: Byte offset in stream (OST mode)
flags: [FIN(1 bit) | reserved(31)]
payload: Application data
```

**Size**: 24 bytes header + payload

### ACK Message

Acknowledges received chunks.

```
+------------------+------------------+
| proto (4)        | flow_id (16 B)   |
+------------------+------------------+
| cumulative_ack (8 bytes)            |
+-------------------------------------+
| recv_window_chunks (4 bytes)        |
+-------------------------------------+
| timestamp (8 bytes)                 |
+-------------------------------------+
| sack_count (4)   | reserved (4)     |
+------------------+------------------+
| SACK ranges (variable, 16 B each)   |
+-------------------------------------+

cumulative_ack: All chunks <= this seq received
sack_count: Number of SACK ranges (max 4)
SACK range: [start (8 bytes) | end (8 bytes)]
```

**Size**: 48 bytes + (16 * sack_count)

### CongestionEvent Message

Relay signals severe congestion to sender.

```
+------------------+------------------+
| proto (4)        | flow_id (16 B)   |
+------------------+------------------+
| path_id (4)      | signal (4)       |
+------------------+------------------+
| queue_depth_pct (4) | reserved (4)  |
+------------------+------------------+
| timestamp (8 bytes)                 |
+-------------------------------------+

signal: CONGESTION_SIGNAL enum
  0x00: UNSPECIFIED
  0x01: ECN_MARK
  0x02: QUEUE_BUILDUP (>80% for >1 RTT)
  0x03: DROP

queue_depth_pct: 0-100 (current queue depth)
```

**Size**: 44 bytes

---

## FLOW LIFECYCLE

### State Machine

```
   FlowSetup
       |
       v
  HANDSHAKE -----> ESTABLISHED -----> CLOSING -----> CLOSED
       |                |                 |
       +---- (timeout) -+                 |
       |                                  |
       +-------- (error/revoked) ---------+
```

### State Transitions

| State | Entry | Exit | Timeout |
|-------|-------|------|---------|
| HANDSHAKE | Client sends FlowSetup | Receives FlowSetupAck | 5s |
| ESTABLISHED | FlowSetupAck received | Application FIN or error | N/A |
| CLOSING | FIN sent, awaiting FIN-ACK | FIN-ACK received or timeout | 10s |
| CLOSED | FIN-ACK received or timeout | Terminal state | N/A |

### Handshake Sequence

```
Client                    Exit
   |                        |
   |--- FlowSetup --------->|
   |                        | (Verify sig, auth)
   |                        | (Derive E2E key)
   |<-- FlowSetupAck -------|
   |                        |
   | (Derive E2E key)       |
   | (State = ESTABLISHED)  |
   |                        |
   |=== ChunkPayload ======>|
```

**E2E Key Derivation**:
```
Shared_Secret = X25519(client_eph_priv, exit_eph_pub)
E2E_Master = HKDF-SHA256(Shared_Secret, "meshx-e2e-v2", flow_id || client_node_id || exit_node_id)
CK_up = HKDF-SHA256(E2E_Master, "uplink-chain", "")
CK_down = HKDF-SHA256(E2E_Master, "downlink-chain", "")
```

**Per-Chunk Key Derivation** (forward secrecy):
```
MK_i = HKDF-SHA256(CK, "message-key", seq_i)
CK_{i+1} = HKDF-SHA256(CK_i, "chain-key", "")
```

Delete CK_i and MK_i after use.

---

## CHUNKING & SEQUENCING

### Chunk Size

**Default**: 1280 bytes payload (fits in 1400 byte UDP with headers)
**Max**: 1400 bytes (configurable, path MTU aware)

### Sequence Numbers

- **Per-flow global sequence**: Monotonic counter for E2E reassembly
- **Per-path sequence**: Monotonic counter per active path (for hop-level ordering)

### Sequencing Rules

1. Sender assigns `seq` monotonically (per flow)
2. `offset` = seq * chunk_size (for OST byte stream)
3. Receiver reassembles by `offset` (contiguous byte stream)

---

## ACK & SACK PROTOCOL

### ACK Generation Rules

**Delayed ACK** (default):
- Wait up to 50ms OR 2 chunks received
- Reduces ACK overhead (~50%)

**Immediate ACK** (triggers):
- Out-of-order chunk received (enables fast retransmit)
- Receiver window update needed
- FIN chunk received

### SACK Range Encoding

Receiver tracks received chunks as a bitmap or interval tree.

**Example**:
```
Received: [0-5], [7-9], [12-15], [20-22]
Cumulative ACK: 5 (all chunks 0-5 received)
SACK Ranges:
  [7-9]
  [12-15]
  [20-22]
```

**Max 4 SACK Ranges**:
- Choose ranges with largest gaps (most valuable for sender)
- Prioritize recent chunks

### ACK Processing (Sender)

1. Remove all chunks `seq <= cumulative_ack` from inflight map
2. Remove all chunks in SACK ranges from inflight map
3. Update send window = `recv_window_chunks`
4. Update RTT estimate using ACK timestamp
5. Update BBR state (delivery rate, RTT)

---

## MULTIPATH SCHEDULING

### Path Selection Algorithm (Delay-Aware)

For each outgoing chunk, select path with **minimum estimated arrival time (ETA)**:

```
ETA_i = now + SRTT_i + queue_delay_est_i

queue_delay_est_i = inflight_bytes_i / delivery_rate_i

Select path_i where ETA_i is minimum AND inflight_i < cwnd_i
```

**Tiebreaker**: If ETA is equal, choose path with higher delivery rate.

### Reordering Mitigation

**Problem**: Heterogeneous RTT causes excessive reordering.

**Solution**: Bound reordering by limiting path RTT ratio:
```
If RTT_i / RTT_j > 3.0, stop using slower path until faster path catches up.
```

**Arrival Time Prediction**:
- Track recent chunk arrival times
- Predict arrival time for next chunk: `eta = now + SRTT + jitter_buffer`
- Schedule chunks to minimize reordering

### Path Weights (Recomputed Every RTT)

```
weight_i = (delivery_rate_i / RTT_i) * (1 - loss_rate_i)
```

Normalize weights and use for proportional scheduling when ETA is similar.

---

## CONGESTION CONTROL (BBR)

### BBR State Machine

```
  STARTUP -----> DRAIN -----> PROBE_BW <------+
     |                           |            |
     |                           v            |
     +----------------------> PROBE_RTT ------+
```

### State Descriptions

| State | Goal | Duration | Pacing Gain | CWND Gain |
|-------|------|----------|-------------|-----------|
| STARTUP | Find BtlBw | Until BW stops growing | 2.89 | 2.0 |
| DRAIN | Drain queue | Until inflight ≤ BDP | 0.5 | 2.0 |
| PROBE_BW | Probe BW & fairness | Ongoing (cycles) | [1.25, 0.75, 1, 1, 1, 1, 1, 1] | 2.0 |
| PROBE_RTT | Probe min RTT | 200ms or 1 RTT | 1.0 | 4 chunks |

### Filters

**BtlBw (Bottleneck Bandwidth)**:
- Max delivery rate over last 10 RTTs
- Sliding window filter
- Updated on ACK

**RTprop (Round-trip Propagation Delay)**:
- Min RTT over last 10 seconds
- Sliding window filter
- Updated on ACK

### Pacing Rate Calculation

```
pacing_rate = pacing_gain * BtlBw

Bytes to send in interval Δt:
bytes = pacing_rate * Δt
```

### CWND Calculation

```
BDP = BtlBw * RTprop
CWND = cwnd_gain * BDP

Min CWND: 4 chunks
Max CWND: config (e.g., 100 chunks)
```

### ProbeRTT Trigger

- Every 10 seconds
- Reduce CWND to 4 chunks for 200ms (or 1 RTT)
- Ensures RTprop filter doesn't go stale

### STARTUP Exit Condition

Exit STARTUP when:
```
delivered_rate < 1.25 * BtlBw
```

This indicates BtlBw is no longer growing (bottleneck found).

### DRAIN Exit Condition

Exit DRAIN when:
```
inflight_bytes <= BDP
```

Queue is drained, transition to PROBE_BW.

### PROBE_BW Pacing Gain Cycle

Cycle through gains every RTT (or fixed interval):
```
[1.25, 0.75, 1, 1, 1, 1, 1, 1]
```

- 1.25: Probe for more bandwidth
- 0.75: Drain queue
- 1.0: Cruise (fairness)

### Coupling Across Paths

**Problem**: Multipath can over-congest shared bottlenecks.

**Solution**: Coupled congestion window.

```
CWND_global = min(config_cap, sum(cwnd_i for all paths))

On congestion (ECN/loss on any path):
  CWND_global = CWND_global * 0.9
  Redistribute to paths proportionally
```

**Fairness**: Ensure multipath flow doesn't dominate single-path flows at bottleneck.

---

## LOSS RECOVERY

### Fast Retransmit

**Trigger**: 3 duplicate ACKs

```
If ACK.cumulative_ack == last_ack 3 times:
  Retransmit seq = ACK.cumulative_ack + 1
```

**Path Selection for Retransmit**:
- Use scheduler to select best available path (lowest ETA)

### RTO Retransmit

**RTO Calculation** (RFC 6298):

```
Initial RTO: 1s

On RTT sample:
  If first sample:
    SRTT = RTT
    RTTVAR = RTT / 2
  Else:
    alpha = 0.125
    beta = 0.25
    RTTVAR = (1 - beta) * RTTVAR + beta * |SRTT - RTT|
    SRTT = (1 - alpha) * SRTT + alpha * RTT

  RTO = SRTT + max(G, 4 * RTTVAR)
  RTO = clamp(RTO, MinRTO, MaxRTO)

MinRTO: 200ms (configurable)
MaxRTO: 3s (configurable)
```

**RTO Trigger**:
```
For each inflight chunk:
  If now - chunk.sent_at > RTO:
    Retransmit chunk on best available path
    RTO = RTO * 2 (exponential backoff)
```

### Retransmit Limit

**Max retransmits per chunk**: 5
- After 5 retransmits, mark flow as failed

### Retransmit Accounting

**Important**: Mark retransmitted chunks to avoid double-counting in BW estimation.

```go
chunk.Retransmitted = true
```

When processing ACK, exclude retransmitted chunks from delivery rate calculation.

---

## RELAY QUEUE MANAGEMENT

### Queue Capacity

**Default**: 500 chunks per next-hop (~700KB with 1400-byte chunks)

**Bounded**: Hard limit, drops/marks when full.

### RED (Random Early Detection)

**Parameters**:
- `min_threshold`: 20% (100 chunks)
- `max_threshold`: 80% (400 chunks)
- `max_p`: 0.1 (10% max drop probability)

**Algorithm**:

```
utilization = queue_len / capacity

If utilization < min_threshold:
  Action: PASS (enqueue)

If utilization > max_threshold:
  If ECN_enabled:
    Action: MARK (set ECN bit in hop header)
  Else:
    Action: DROP

If min_threshold <= utilization <= max_threshold:
  pb = max_p * (utilization - min_threshold) / (max_threshold - min_threshold)

  If random() < pb:
    If ECN_enabled:
      Action: MARK
    Else:
      Action: DROP
  Else:
    Action: PASS
```

### ECN (Explicit Congestion Notification)

**ECN Bits in HopHeader.flags**:
```
00: Not-ECT (not ECN-capable)
01: ECT(0) (ECN-capable)
10: ECT(1) (ECN-capable, alternative)
11: CE (Congestion Experienced)
```

**Sender**: Sets ECT(0) on all chunks (ECN-capable).

**Relay**: If RED decision is MARK, sets CE bit (11).

**Receiver**: Echoes CE bit in ACK.

**Sender (on ECN-marked ACK)**:
- Reduce CWND by 10% (or BBR pacing gain)
- Treat as congestion signal (similar to loss)

### CongestionEvent Message

**Trigger** (relay → sender):
- Queue depth >80% for >1 RTT
- Rate-limited: Max 1 per second per flow

**Sender Action**:
- Reduce path weight temporarily (10% reduction)
- May trigger path switch if alternative available

---

## PATH DISCOVERY & PROBING

### Cold-Start Path Discovery

**Goal**: Find best 2-3 paths when no cached paths available.

**Algorithm**:
1. Query local PathCache for exitID (from Module 1)
2. If <2 paths cached, trigger discovery:
   - Query neighbors for path hints (claims)
   - Corroborate hints with 2+ neighbors
   - Probe up to 5 candidate paths in parallel
3. Select best 2-3 paths by RTT

**Parallel Probing**:
```
For each candidate path:
  Send Probe message
  Wait for ProbeAck (timeout: 2s)
  Measure RTT
  Update PathCache metrics

Sort by RTT, select top 2-3
```

**Probe Budget**: Max 20 concurrent probes (global, enforced by Module 1 gossip budget).

**Probe Rate Limit**: Max 10 probes/sec (global).

### Warm-Start Path Selection

**Goal**: Use cached paths immediately (<100ms TTFB).

**Algorithm**:
1. Query PathCache for exitID
2. Get top 3 paths by score (from Module 1 PathCache)
3. Use immediately without probing
4. Background probe every 30-45s to keep metrics fresh

### Path Health Monitoring

**Metrics Updated on ACK**:
- RTT (EWMA, alpha=0.125)
- Loss rate (EWMA, alpha=0.1)
- Delivery rate (EWMA, alpha=0.2)

**Probe Interval**: 30-45s (jittered)

### Path Promotion/Demotion

**Demotion Trigger**:
- Persistent high loss (>10% for 3 RTTs)
- Persistent high RTT (>3x other paths)
- No ProbeAck received in 10s

**Promotion Trigger**:
- Available capacity in PathSet (<3 active paths)
- Better candidate path discovered

**Hysteresis**:
- Promotion: Wait 5s after candidate discovered
- Demotion: Wait 10s after failure detected

Prevents path flapping.

---

## FAILURE HANDLING

### Path Failure Detection

**Signals**:
- ProbeAck timeout (2s)
- RTO retransmit failures (5 consecutive)
- Persistent loss >50%

**Action**:
1. Mark path as failed
2. Remove from ActivePaths
3. Reschedule inflight chunks to surviving paths
4. Trigger path promotion (find replacement)

### Relay Failure Detection

**Signals**:
- All paths through relay failed
- Gossip neighbor liveness (SWIM) marks relay as failed

**Action**:
1. Remove all paths using failed relay
2. Trigger path discovery
3. Re-probe candidate paths

### Graceful Degradation (TOO_STALE)

**Staleness State** (from Module 1):
- FRESH: Normal operation
- STALE: Reduced budgets (50%)
- TOO_STALE: No new flows, existing flows continue

**TOO_STALE Behavior**:
- **No new flows**: FlowSetup rejected (per degradation policy)
- **Existing flows**: Continue with reduced resources
  - Dial budget: 20% of normal
  - Probe budget: 20% of normal
  - Gossip budget: 20% of normal
- **Path discovery**: Limited to cached paths only (no new neighbor discovery)

### Fast Failover (<1s Target)

**Mechanism**:
1. Detect path failure (via RTO or ProbeAck timeout)
2. Immediately reschedule inflight chunks to surviving path
3. Concurrently probe replacement path (parallel, timeout 500ms)
4. Promote replacement path as soon as ProbeAck received

**Inflight Rescheduling**:
```
For each chunk in inflight[failed_path]:
  new_path = scheduler.SelectPath(chunk.seq)
  chunk.path_id = new_path
  chunk.sent_at = now
  chunk.retransmit_count++
```

---

## CONFIGURATION REFERENCE

### Sender Configuration

```yaml
dataplane:
  sender:
    initial_cwnd: 10              # Initial congestion window (chunks)
    max_cwnd: 100                 # Max congestion window (chunks)
    min_rto: 200ms                # Minimum RTO
    max_rto: 3s                   # Maximum RTO
    ack_cadence: 50ms             # Delayed ACK timeout
    delayed_ack_max: 2            # Max chunks before immediate ACK
    max_retransmits: 5            # Max retransmits per chunk
```

### Receiver Configuration

```yaml
dataplane:
  receiver:
    recv_window: 500              # Receiver window (chunks)
    max_buffer_size: 1000         # Max reassembly buffer (chunks)
    replay_window_size: 1000      # Replay protection window
```

### Multipath Configuration

```yaml
dataplane:
  multipath:
    active_paths: 3               # Max active paths per flow (2-3)
    promotion_hysteresis: 5s      # Wait before promoting path
    demotion_hysteresis: 10s      # Wait before demoting path
    reordering_bound: 0.05        # 5% acceptable reordering
```

### BBR Configuration

```yaml
dataplane:
  bbr:
    probe_rtt_interval: 10s       # ProbeRTT trigger interval
    probe_rtt_duration: 200ms     # ProbeRTT duration
    btlbw_filter_len: 10          # BtlBw filter length (RTTs)
    rtprop_filter_len: 10s        # RTprop filter length
    pacing_gain_cycle: [1.25, 0.75, 1, 1, 1, 1, 1, 1]
```

### Relay Queue Configuration

```yaml
dataplane:
  relay:
    queue_capacity: 500           # Chunks per next-hop
    red_min_threshold: 0.2        # 20%
    red_max_threshold: 0.8        # 80%
    red_max_p: 0.1                # 10% max drop probability
    ecn_enabled: true             # Enable ECN marking
```

### Probe Configuration

```yaml
dataplane:
  probe:
    interval: 35s                 # Probe interval (jittered ±5s)
    timeout: 2s                   # ProbeAck timeout
    max_concurrent: 20            # Max concurrent probes (global)
    max_rate: 10                  # Max probes/sec (global)
```

---

## PERFORMANCE TUNING

### Throughput Optimization

**Problem**: Not saturating available bandwidth.

**Solutions**:
1. Increase `initial_cwnd` (default 10 → 20)
2. Increase `max_cwnd` (default 100 → 200)
3. Reduce `ack_cadence` (50ms → 20ms) for faster feedback
4. Increase `active_paths` (2 → 3) if paths available

### Latency Optimization

**Problem**: High tail latency.

**Solutions**:
1. Reduce `min_rto` (200ms → 100ms) for faster retransmit
2. Reduce `delayed_ack_max` (2 → 1) for immediate ACKs
3. Reduce `queue_capacity` (500 → 250) to lower queue delay
4. Use ECN to avoid drops (set `ecn_enabled: true`)

### Fairness Tuning

**Problem**: Multipath flows dominating bottleneck.

**Solutions**:
1. Reduce `pacing_gain_cycle[0]` (1.25 → 1.1) for less aggressive probing
2. Enable coupling with conservative `config_cap`
3. Reduce `max_cwnd` to limit total inflight

### CPU Optimization

**Problem**: High CPU usage at target throughput.

**Solutions**:
1. Increase `ack_cadence` (50ms → 100ms) to reduce ACK processing
2. Reduce `probe_interval` updates (every RTT → every 10 RTTs)
3. Profile with `pprof` and optimize hot paths
4. Consider zero-copy techniques for chunk forwarding

---

## TROUBLESHOOTING

### Symptom: High Loss Rate

**Possible Causes**:
1. Network congestion (bottleneck overload)
2. Queue overflow (relay capacity exceeded)
3. Path MTU issues (chunks too large)

**Diagnostics**:
```bash
# Check relay queue depth
curl http://localhost:9090/diagnostics | jq '.relay_queues'

# Check loss rate per path
curl http://localhost:9090/diagnostics | jq '.flows[].paths[] | {path_id, loss_rate}'
```

**Solutions**:
- Reduce send rate (lower `max_cwnd`)
- Enable ECN (`ecn_enabled: true`)
- Reduce chunk size if path MTU limited

### Symptom: High Retransmission Rate

**Possible Causes**:
1. RTO too aggressive (spurious retransmits)
2. ACKs delayed/lost
3. Path asymmetry (long ACK path)

**Diagnostics**:
```bash
# Check RTO estimate
curl http://localhost:9090/diagnostics | jq '.flows[].sender.rto'

# Check retransmit count
curl http://localhost:9090/diagnostics | jq '.flows[].sender.retransmits'
```

**Solutions**:
- Increase `min_rto` (200ms → 500ms)
- Reduce `delayed_ack_max` (2 → 1) for faster ACKs
- Check path health (probe more frequently)

### Symptom: Slow Failover

**Possible Causes**:
1. RTO too long (slow failure detection)
2. No alternative paths cached
3. Probe timeout too long

**Diagnostics**:
```bash
# Check active paths
curl http://localhost:9090/diagnostics | jq '.flows[].paths | length'

# Check path cache size
curl http://localhost:9090/diagnostics | jq '.path_cache | length'
```

**Solutions**:
- Reduce `min_rto` (200ms → 100ms)
- Pre-warm path cache (background probing)
- Reduce `probe_timeout` (2s → 1s)

### Symptom: Excessive Reordering

**Possible Causes**:
1. Heterogeneous RTT across paths
2. Scheduler not delay-aware
3. Path weights not updated

**Diagnostics**:
```bash
# Check RTT per path
curl http://localhost:9090/diagnostics | jq '.flows[].paths[] | {path_id, rtt}'

# Check reordering metric
curl http://localhost:9090/diagnostics | jq '.flows[].receiver.out_of_order_pct'
```

**Solutions**:
- Enable delay-aware scheduling (default)
- Reduce `reordering_bound` (5% → 2%)
- Stop using slow path if RTT ratio >3x

---

## APPENDIX: PSEUDOCODE

### Multipath Scheduler

```python
def select_path(chunk_seq):
    now = time.now()
    best_path = None
    min_eta = infinity

    for path in active_paths:
        # Skip if congestion window full
        if path.bbr.inflight >= path.bbr.cwnd:
            continue

        # Compute ETA
        srtt = path.health.rtt_ewma
        queue_delay = estimate_queue_delay(path)
        eta = srtt + queue_delay

        if eta < min_eta:
            min_eta = eta
            best_path = path
        elif eta == min_eta:
            # Tiebreaker: higher delivery rate
            if path.health.delivery_rate > best_path.health.delivery_rate:
                best_path = path

    return best_path.path_id

def estimate_queue_delay(path):
    if path.health.delivery_rate == 0:
        return 0

    inflight_bytes = path.bbr.inflight * 1400
    queue_delay = inflight_bytes / path.health.delivery_rate
    return queue_delay
```

### BBR OnAck

```python
def bbr_on_ack(delivered_bytes, rtt):
    # Update filters
    delivery_rate = delivered_bytes / rtt
    btlbw_filter.update(delivery_rate)
    rtprop_filter.update(rtt)

    # State machine
    if state == STARTUP:
        if delivery_rate < btlbw_filter.get() * 1.25:
            state = DRAIN

    elif state == DRAIN:
        bdp = btlbw_filter.get() * rtprop_filter.get()
        if inflight <= bdp:
            state = PROBE_BW
            cycle_index = 0

    elif state == PROBE_BW:
        cycle_index = (cycle_index + 1) % len(pacing_gain_cycle)

    elif state == PROBE_RTT:
        if time.since(probe_rtt_start) > 200ms:
            state = PROBE_BW

    # Update pacing rate and cwnd
    update_pacing_rate()
    update_cwnd()

    # Check ProbeRTT trigger
    if time.since(last_probe_rtt) > 10s:
        enter_probe_rtt()

def update_pacing_rate():
    btlbw = btlbw_filter.get()
    pacing_gain = pacing_gain_cycle[cycle_index]
    pacing_rate = btlbw * pacing_gain

def update_cwnd():
    bdp = btlbw_filter.get() * rtprop_filter.get()
    cwnd_gain = 2.0

    if state == PROBE_RTT:
        cwnd = 4
    else:
        cwnd = cwnd_gain * bdp

    cwnd = clamp(cwnd, min_cwnd, max_cwnd)
```

### RED Algorithm

```python
def red_should_drop(queue_len, capacity):
    utilization = queue_len / capacity

    if utilization < min_threshold:
        return PASS

    if utilization > max_threshold:
        if ecn_enabled:
            return MARK
        else:
            return DROP

    # Linear drop probability
    pb = max_p * (utilization - min_threshold) / (max_threshold - min_threshold)

    if random() < pb:
        if ecn_enabled:
            return MARK
        else:
            return DROP

    return PASS
```

---

**END OF MODULE 2 DATAPLANE SPECIFICATION**
