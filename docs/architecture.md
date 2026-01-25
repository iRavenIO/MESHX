# MESHX Architecture

## System Overview

MESHX is a serverless overlay network that provides privacy-preserving, multi-hop routing with multipath support. The architecture is designed around three key principles:

1. **Decentralization**: No central servers, gossip-based dissemination
2. **Security**: Admin-signed updates, identity binding, end-to-end encryption
3. **Performance**: Multipath routing, BBR congestion control, efficient anti-entropy

## High-Level Architecture

```
┌────────────────────────────────────────────────────────────────┐
│                      MESHX Network                             │
│                                                                │
│  ┌──────────┐       ┌──────────┐       ┌──────────┐          │
│  │  Client  │──────▶│  Relay   │──────▶│   Exit   │──────▶Internet
│  │  Node    │       │  Node    │       │   Node   │          │
│  └──────────┘       └──────────┘       └──────────┘          │
│       │                   │                   │               │
│       └───────────Gossip Network──────────────┘               │
│                  (Control Plane)                              │
│                                                                │
│  Admin ──▶ Signed Updates ──▶ Gossip Dissemination           │
└────────────────────────────────────────────────────────────────┘
```

## Layer Architecture

### Layer 1: Crypto & Identity

**Purpose**: Identity management, cryptographic operations

**Components**:
- `crypto.IdentityKey`: Ed25519 key pair for node identity
- `crypto.NodeID`: SHA-256 hash of Ed25519 public key
- Key derivation: HKDF for session and chunk keys
- Signatures: Ed25519 for admin updates and claims

**Key Decisions**:
- NodeID = SHA-256(ed25519_public_key) provides identity binding
- X25519 for ephemeral key exchange (E2E flows)
- AES-256-GCM for encryption (both hop-level and E2E)
- Per-chunk key ratcheting for forward secrecy

### Layer 2: Transport

**Purpose**: QUIC-based reliable transport with TLS 1.3

**Components**:
- `transport.QUICTransport`: QUIC listener and connection management
- `transport.Session`: Peer session abstraction
- Connection pooling and lifecycle management

**Key Decisions**:
- QUIC chosen for: 0-RTT, built-in encryption, multiplexing, NAT traversal
- TLS 1.3 provides transport encryption
- Application-level identity proof (Hello message) over QUIC

**Session Lifecycle**:
```
┌─────────┐              ┌─────────┐
│  Node A │              │  Node B │
└────┬────┘              └────┬────┘
     │                        │
     │  QUIC Handshake        │
     │──────────────────────▶ │
     │                        │
     │  Hello (signed)        │
     │──────────────────────▶ │
     │                        │
     │  Hello (signed)        │
     │◀────────────────────── │
     │                        │
     │  Verify:               │
     │  - NodeID==H(pub)      │
     │  - Signature valid     │
     │  - Not revoked         │
     │                        │
     │  Session Established   │
     ▼                        ▼
```

### Layer 3: Control Plane

**Purpose**: Network membership, policy distribution, state synchronization

**Components**:

1. **AdminState** (`controlplane/state.go`):
   - Stores admin updates indexed by epoch
   - Maintains node registry with authorization state
   - Tracks revocations
   - Enforces epoch monotonicity

2. **Gossip** (`gossip/`):
   - Priority queues: P0 (critical), P1 (updates), P2 (maintenance)
   - Fanout scheduler with deadline-aware dequeue
   - P0 burst: disseminate critical updates to all neighbors for 30s

3. **Anti-Entropy** (`gossip/antientropy.go`):
   - CPDigest: summarizes local state (max epoch, SUH hash, Merkle frontier)
   - Range sync: request missing updates
   - Merkle proof verification

4. **Staleness** (`controlplane/staleness.go`):
   - **FRESH**: max_peer_epoch - own_epoch ≤ threshold
   - **STALE**: threshold < delta ≤ critical_threshold
   - **TOO_STALE**: delta > critical_threshold (degraded operation)

**Update Flow**:
```
Admin ──▶ SignUpdate ──▶ P0 Burst (30s) ──▶ All Neighbors
                              │
                              ├──▶ Neighbor 1 ──▶ ApplyUpdate ──▶ P1 Fanout
                              ├──▶ Neighbor 2 ──▶ ApplyUpdate ──▶ P1 Fanout
                              └──▶ Neighbor 3 ──▶ ApplyUpdate ──▶ P1 Fanout
```

**Anti-Entropy Flow**:
```
Node A                           Node B
  │                                │
  │  CPDigest                      │
  │  (max_epoch=100,               │
  │   suh_hash=0x...)              │
  │──────────────────────────────▶ │
  │                                │
  │                  Compare epochs
  │                  (B has 110)   │
  │                                │
  │  CPGetRange(100, 110)          │
  │◀────────────────────────────── │
  │                                │
  │  CPRangeResp                   │
  │  (updates 101-110)             │
  │──────────────────────────────▶ │
  │                                │
  │  ApplyUpdates                  │
  ▼                                ▼
```

### Layer 4: Membership

**Purpose**: Neighbor management, failure detection, authorization

**Components**:

1. **NeighborManager** (`membership/neighbor.go`):
   - Maintains degree (target, max)
   - Reputation scoring (0.0 to 1.0)
   - Eviction policy: lowest reputation when over max degree
   - Health checks via SWIM

2. **SWIM** (`membership/swim.go`):
   - Direct ping every 1s
   - Ping-req on timeout (via 2 intermediaries)
   - Incarnation numbers prevent false failures
   - States: Alive → Suspect → Failed

3. **Claims** (`membership/claims.go`):
   - Self-issued metadata (endpoints, capacity, metrics)
   - Witness-based validation (2+ corroborating neighbors)
   - TTL-based expiration
   - Signature verification

4. **Authorization** (`membership/auth.go`):
   - Check AdminState for node authorization
   - Verify not revoked
   - Validate role permissions

**SWIM Protocol**:
```
Node A                 Node B                 Node C
  │                      │                      │
  │  Ping                │                      │
  │─────────────────────▶│                      │
  │                      │                      │
  │  Ack                 │                      │
  │◀──────────────────── │                      │
  │                      │                      │
  │  ... timeout ...     │                      │
  │                      ✗                      │
  │                                             │
  │  Ping-Req (target=B)                        │
  │────────────────────────────────────────────▶│
  │                                             │
  │                      │  Ping                │
  │                      │◀──────────────────── │
  │                      │                      │
  │                      │  Ack (or timeout)    │
  │                      │─────────────────────▶│
  │                                             │
  │  Ping-Req Response                          │
  │◀─────────────────────────────────────────── │
  │                                             │
  │  Mark B as Suspect/Failed                   │
  ▼                                             ▼
```

### Layer 5: Data Plane

**Purpose**: Flow setup, chunk forwarding, end-to-end encryption

**Components**:

1. **Flow** (`dataplane/flow.go`):
   - FlowID: 128-bit random identifier
   - Role: Client or Exit
   - State: Setup → Active → Closed
   - E2E keys: master key, CK_up, CK_down

2. **Chunk** (`dataplane/chunk.go`):
   - Two-layer encryption:
     - Hop: AES-GCM(hop_key, HopHeader)
     - E2E: AES-GCM(enc_key, payload) || HMAC(auth_key, ciphertext)
   - Wire format: hop_ciphertext || e2e_ciphertext

3. **Relay** (`dataplane/relay.go`):
   - Decrypt hop header
   - Check TTL (decrement)
   - Look up next hop via NextHopToken
   - Re-encrypt hop header
   - Forward to next hop

4. **Reassembly** (`dataplane/reassembly.go`):
   - Out-of-order buffer (FIFO + OOO map)
   - Cumulative ACK advancement
   - SACK range generation
   - Duplicate detection

5. **Retransmission** (`dataplane/retransmit.go`):
   - RTO estimation: SRTT + 4×RTTVAR (RFC 6298)
   - Exponential backoff (RTOBackoffRate=2.0)
   - Max retries (default=5)
   - Fast retransmit on SACK

6. **RED Queue** (`dataplane/red.go`):
   - Average queue size: EWMA with wq=0.002
   - Drop probability: pb = maxP × (avg - minTh) / (maxTh - minTh)
   - ECN marking: prefer marking over dropping
   - Adaptive RED: adjust maxP based on target average

**Flow Setup**:
```
Client                 Relay                  Exit
  │                      │                      │
  │  Generate X25519 key pair (ephClient)       │
  │                      │                      │
  │  FlowSetup           │                      │
  │  (flowID, exitID,    │                      │
  │   dest, ephClient.pub)                      │
  │─────────────────────▶│                      │
  │                      │                      │
  │                      │  Forward             │
  │                      │─────────────────────▶│
  │                      │                      │
  │                      │        Generate ephExit
  │                      │        shared = DH(ephExit.priv, ephClient.pub)
  │                      │        E2EMaster = HKDF(shared, "e2e-master")
  │                      │        CK_up = HKDF(E2EMaster, "up")
  │                      │        CK_down = HKDF(E2EMaster, "down")
  │                      │                      │
  │                      │  FlowSetupAck        │
  │                      │  (ephExit.pub, recvWindow)
  │                      │◀──────────────────── │
  │                      │                      │
  │  FlowSetupAck        │                      │
  │◀──────────────────── │                      │
  │                      │                      │
  │  Derive same keys    │                      │
  │  shared = DH(ephClient.priv, ephExit.pub)   │
  │  E2EMaster = HKDF(shared, "e2e-master")     │
  │  CK_up = HKDF(E2EMaster, "up")              │
  │  CK_down = HKDF(E2EMaster, "down")          │
  │                      │                      │
  │  Flow Active         │  Flow Active         │  Flow Active
  ▼                      ▼                      ▼
```

**Chunk Forwarding**:
```
Client                 Relay                  Exit
  │                      │                      │
  │  CK_up, msgKey = RatchetChainKey(CK_up)    │
  │  encKey, authKey = DeriveChunkKeys(msgKey)  │
  │  E2E_ct = AES-GCM(encKey, payload)          │
  │  E2E_mac = HMAC(authKey, E2E_ct)            │
  │  HopHeader(flowID, seq, TTL=3)              │
  │  Hop_ct = AES-GCM(hopKey, HopHeader)        │
  │  Chunk = Hop_ct || E2E_ct || E2E_mac        │
  │                      │                      │
  │  Send Chunk          │                      │
  │─────────────────────▶│                      │
  │                      │                      │
  │                      │  Decrypt hop header  │
  │                      │  Check TTL (3 → 2)   │
  │                      │  Lookup NextHop      │
  │                      │  Re-encrypt hop      │
  │                      │                      │
  │                      │  Forward             │
  │                      │─────────────────────▶│
  │                      │                      │
  │                      │       Decrypt hop (TTL=2)
  │                      │       Decrypt E2E    │
  │                      │       CK_up, msgKey = Ratchet
  │                      │       Verify HMAC    │
  │                      │       Decrypt payload
  │                      │       Process        │
  │                      │                      │
  │                      │  Ack (cumulative=1, SACK=[])
  │                      │◀──────────────────── │
  │                      │                      │
  │  Ack                 │                      │
  │◀──────────────────── │                      │
  ▼                      ▼                      ▼
```

### Layer 6: Multipath

**Purpose**: Path discovery, selection, congestion control

**Components**:

1. **PathDiscovery** (`multipath/discovery.go`):
   - Random walk: start from random neighbor, walk depth D=4
   - Fanout: perform W=8 walks per discovery
   - Deduplication: avoid duplicate paths

2. **PathCache** (`multipath/cache.go`):
   - Top-3 paths per exit
   - Score = (BW/RTT) × (1-loss) × health
   - Auto re-ranking on metric updates
   - Probe interval: 30s

3. **MultipathScheduler** (`multipath/scheduler.go`):
   - Select path per chunk based on:
     - Base score (BW/RTT, loss)
     - Inflight penalty
     - Arrival time prediction (minimize reordering)
   - RTT estimation: EWMA with α=0.125

4. **BBR** (`multipath/bbr.go`):
   - **BtlBw**: Bottleneck bandwidth (max delivery rate)
   - **RTprop**: Round-trip propagation time (min RTT)
   - **States**: Startup → Drain → ProbeBW → ProbeRTT
   - **Pacing**: rate = gain × BtlBw
   - **Cwnd**: target = gain × BtlBw × RTprop

5. **CoupledCC** (`multipath/coupled.go`):
   - MPTCP-style alpha: α = total_cwnd × max(cwnd_i/rtt_i²) / (Σ cwnd_i/rtt_i)²
   - Coupled cwnd adjustment across paths
   - Traffic balancing by bandwidth

**BBR State Machine**:
```
      ┌───────────┐
      │  Startup  │  Gain = 2.89 (probe bandwidth)
      │  (0-2s)   │
      └─────┬─────┘
            │
            │ BtlBw stops growing
            ▼
      ┌───────────┐
      │   Drain   │  Gain = 1/2.89 (drain queue)
      │           │
      └─────┬─────┘
            │
            │ cwnd ≤ BDP
            ▼
      ┌───────────┐
      │  ProbeBW  │  Cycle: [1.25, 0.75, 1, 1, 1, 1, 1, 1]
      │  (steady) │  Each step lasts 1 RTT
      └─────┬─────┘
            │
            │ Every 10s
            ▼
      ┌───────────┐
      │ ProbeRTT  │  Cwnd = 4, duration = 200ms
      │  (200ms)  │  Re-measure RTprop
      └─────┬─────┘
            │
            └──────▶ Back to ProbeBW
```

**Multipath Scheduling**:
```
Chunk N arrives for transmission
  │
  ├─▶ For each path:
  │     score = (BW/RTT) × (1-loss)
  │     adjusted_score = score - (inflight × 0.1)
  │     estimated_arrival = now + RTT
  │     if estimated_arrival < last_arrival - threshold:
  │       adjusted_score *= 0.5  # Penalize reordering
  │
  ├─▶ Select path with highest adjusted_score
  │
  ├─▶ Update path state:
  │     inflight++
  │     last_selected = now
  │     last_arrival_time = now + RTT
  │
  └─▶ Send chunk on selected path
```

## Data Flow Example

**End-to-End Data Transmission**:

```
1. Client Application
   └─▶ Write("hello world")

2. Flow Layer (Client)
   ├─▶ Ratchet CK_up → msgKey
   ├─▶ Derive encKey, authKey from msgKey
   ├─▶ Encrypt payload: E2E_ct = AES-GCM(encKey, "hello world")
   ├─▶ Compute MAC: E2E_mac = HMAC(authKey, E2E_ct)
   └─▶ Create HopHeader(flowID, seq=0, TTL=3)

3. Multipath Scheduler (Client)
   ├─▶ Select path based on score
   └─▶ PathID = 1

4. Chunk Layer (Client)
   ├─▶ Encrypt hop: Hop_ct = AES-GCM(hopKey_relay1, HopHeader)
   └─▶ Chunk = Hop_ct || E2E_ct || E2E_mac

5. Transport (Client → Relay1)
   └─▶ QUIC send chunk to Relay1

6. Relay1
   ├─▶ Decrypt hop: HopHeader = AES-GCM-decrypt(hopKey, Hop_ct)
   ├─▶ Check TTL (3 → 2)
   ├─▶ Lookup NextHop via NextHopToken
   ├─▶ Re-encrypt hop: Hop_ct' = AES-GCM(hopKey_relay2, HopHeader)
   └─▶ Forward: Chunk' = Hop_ct' || E2E_ct || E2E_mac

7. Transport (Relay1 → Relay2)
   └─▶ QUIC send to Relay2

8. Relay2
   ├─▶ Decrypt hop (TTL: 2 → 1)
   └─▶ Forward to Exit

9. Exit
   ├─▶ Decrypt hop (TTL: 1 → 0)
   ├─▶ Ratchet CK_up → msgKey (same as client)
   ├─▶ Derive encKey, authKey
   ├─▶ Verify HMAC(authKey, E2E_ct)
   ├─▶ Decrypt: payload = AES-GCM-decrypt(encKey, E2E_ct)
   ├─▶ Reassemble (if out of order)
   └─▶ Deliver "hello world" to destination

10. Exit → Destination
    └─▶ TCP connection: send "hello world"

11. ACK Flow (Exit → Client)
    ├─▶ Generate Ack(cumulative=1, SACK=[])
    ├─▶ Send via reverse path
    └─▶ Client removes seq=0 from retransmit queue
```

## Performance Characteristics

### Latency Components

For a 3-hop path (Client → Relay1 → Relay2 → Exit):

```
Total RTT = 2 × (L_network + L_relay + L_exit)

Where:
- L_network: Network propagation (10-50ms per hop)
- L_relay: Relay processing (decrypt hop, lookup, re-encrypt, forward) ≈ 1-5ms
- L_exit: Exit processing (decrypt hop + E2E, reassemble) ≈ 2-10ms

Example:
- Network: 20ms × 3 hops = 60ms
- Processing: 5ms × 2 relays + 10ms exit = 20ms
- Total: 80ms one-way, 160ms RTT
```

### Throughput

**Single Path**:
- Bottleneck: min(BW_client, BW_relay1, BW_relay2, BW_exit)
- Overhead: 10-15% (encryption, headers)
- Typical: 85-90% of bottleneck bandwidth

**Multipath (3 paths)**:
- Aggregate: Σ path_throughput
- Reordering: minimal with delay-aware scheduler
- Typical: 2.5× single path (accounting for overhead)

### Resource Usage

**Memory per Flow**:
- Flow state: ~200 bytes
- Retransmit queue: maxInflight × chunkSize ≈ 100 × 1500 = 150 KB
- Reassembly buffer: maxBuffer × chunkSize ≈ 256 × 1500 = 384 KB
- Total: ~550 KB per flow

**CPU per Flow** (@ 100 Mbps):
- Encryption/decryption: ~10% CPU (one core)
- Ratcheting: negligible
- Reassembly: ~2% CPU
- Total: ~12% CPU per flow

## Security Model

### Threat Model

**In Scope**:
- Malicious relays observing traffic patterns
- Compromised admin key
- Sybil attacks (multiple identities per entity)
- Replay attacks
- Man-in-the-middle attacks

**Out of Scope**:
- Global passive adversary (traffic correlation)
- Timing attacks at scale
- Hardware vulnerabilities (side channels)

### Security Properties

1. **Identity Binding**: NodeID = H(ed25519_pub)
   - Prevents identity spoofing
   - Enables revocation
   - Supports reputation

2. **Update Authenticity**: Ed25519 signatures
   - Only admin can create valid updates
   - Epoch prevents replay
   - NotBefore/NotAfter limit validity

3. **Forward Secrecy**: Per-chunk key ratcheting
   - Compromise of chunk_N doesn't reveal chunk_N-1
   - E2E master key only used for initial derivation

4. **Hop Unlinkability**: Onion routing
   - Relay sees: previous hop, next hop (not endpoints)
   - TTL prevents correlation via hop count
   - NextHopToken prevents path reconstruction

5. **Traffic Confidentiality**: Two-layer encryption
   - Hop layer: relays can't read payload
   - E2E layer: only client and exit can decrypt

## Design Trade-offs

### Gossip vs. Structured Dissemination
- **Chosen**: Gossip with priority queues
- **Pro**: Resilient to churn, partition-tolerant, simple
- **Con**: Higher latency, redundant messages
- **Mitigation**: P0 burst for critical updates, CPDigest for anti-entropy

### QUIC vs. TCP
- **Chosen**: QUIC
- **Pro**: 0-RTT, multiplexing, built-in encryption
- **Con**: Newer protocol, some NAT issues
- **Mitigation**: Fallback to TCP possible

### Random Walk vs. DHT
- **Chosen**: Random walk for path discovery
- **Pro**: No global structure, works in partitions
- **Con**: Non-deterministic, may find suboptimal paths
- **Mitigation**: Multiple walks, path ranking, periodic rediscovery

### BBR vs. CUBIC
- **Chosen**: BBR-like congestion control
- **Pro**: Better for high-BDP links, probes bandwidth
- **Con**: More complex, aggressive in some scenarios
- **Mitigation**: Coupled CC for fairness, per-path BBR

### Centralized Admin vs. Distributed Consensus
- **Chosen**: Single admin with signed updates
- **Pro**: Simple, fast updates, clear authority
- **Con**: Single point of failure
- **Mitigation**: Admin key rotation, SUH provides audit trail

## Future Enhancements

1. **NAT Traversal**: STUN/TURN integration
2. **Path MTU Discovery**: Adaptive chunk sizing
3. **Load Balancing**: Weighted path selection based on relay load
4. **Automatic Exit Selection**: Geography-based, latency-based
5. **Privacy Enhancements**: Padding, dummy traffic, timing obfuscation
6. **Multi-Admin**: Threshold signatures for update quorum
7. **Persistent Storage**: RocksDB for AdminState, flow state
8. **Zero-Knowledge Proofs**: Anonymous credentials for membership

## References

- **Onion Routing**: Tor Project design documents
- **BBR**: "BBR: Congestion-Based Congestion Control" (Google, 2016)
- **SWIM**: "SWIM: Scalable Weakly-consistent Infection-style Process Group Membership Protocol" (Cornell, 2002)
- **Gossip**: "Efficient Reconciliation and Flow Control for Anti-Entropy Protocols" (Demers et al., 1987)
- **QUIC**: RFC 9000
- **RED**: "Random Early Detection Gateways for Congestion Avoidance" (Floyd & Jacobson, 1993)
