# MESHX Design Lock-In Document

**Version**: 1.0
**Date**: 2026-01-26
**Status**: Phase Y - Frozen for Generation 1
**Purpose**: Freeze architectural decisions for stability, auditability, and transferability

**⚠️ WARNING**: This document represents the FINAL design for MESHX Generation 1. Changes to these decisions require a new generation (MESHX Gen 2).

---

## PREAMBLE

This document freezes the core design decisions that define MESHX. After Phase Y, these choices are **locked** and will NOT be changed without creating a new protocol generation.

**Why Lock In?**
- **Stability**: Operators and auditors need predictable behavior
- **Auditability**: External reviewers need a fixed target
- **Transferability**: Documentation enables new maintainers
- **Versioning**: Incompatible changes go into Gen 2, not Gen 1

**What This Means**:
- Wire formats are frozen (no breaking changes)
- State machines are frozen (behavior is predictable)
- Security boundaries are frozen (no

 weakening allowed)
- APIs may evolve (additions OK, removals require Gen 2)

---

## 1. CONTROL PLANE DESIGN

### 1.1 Admin-Signed Updates

**DECISION**: Single admin Ed25519 key signs all membership and policy changes.

**Rationale**:
- Simple trust model (one root, clear authority)
- Fast signature verification (Ed25519 is fast)
- No consensus protocol needed (admin decides unilaterally)
- Suitable for invite-only networks (admin controls membership)

**Alternatives Considered**:
- ❌ **Multi-signature quorum**: Too complex for Gen 1, deferred to Gen 2
- ❌ **Blockchain-based**: Overkill for small networks, latency unacceptable
- ❌ **Distributed consensus**: Requires coordination, defeats decentralization goal

**Consequences**:
- Admin key compromise = total network compromise
- Admin availability required for updates (but not operations)
- Trust is hierarchical, not distributed

**Future**: Gen 2 may add multi-sig admin quorum to reduce SPOF.

### 1.2 Epoch-Based Monotonicity

**DECISION**: All admin updates carry monotonically increasing epoch numbers.

**Rationale**:
- Prevents replay attacks (old update can't override new)
- Simplifies anti-entropy (always take higher epoch)
- Enables staleness detection (compare MaxEpoch with peers)
- Deterministic ordering (no timestamps, no clock skew)

**Alternatives Considered**:
- ❌ **Timestamp-based**: Clock skew is unsolvable in decentralized systems
- ❌ **Vector clocks**: Too complex, not needed for single admin
- ❌ **Hybrid (epoch + timestamp)**: Redundant, epoch alone suffices

**Consequences**:
- Epoch must never decrease (strict monotonicity)
- Epoch rollback detection is critical (reject immediately)
- Admin must maintain epoch counter state

**Wire Format** (frozen):
```go
type AdminUpdate struct {
    Proto         uint16  // Protocol version (0x0001)
    Type          uint8   // AddNode, RevokeNode, etc.
    Epoch         uint64  // Monotonic counter
    NotBefore     int64   // Unix timestamp
    NotAfter      int64   // Unix timestamp
    Payload       []byte  // Type-specific data
    Signature     [64]byte // Ed25519 signature
}
```

### 1.3 Gossip Dissemination

**DECISION**: Admin updates propagate via epidemic gossip with P0 priority.

**Rationale**:
- Decentralized (no central broadcast server)
- Partition-tolerant (eventual consistency)
- Scalable (O(log N) propagation time)
- Simple (no complex routing)

**Alternatives Considered**:
- ❌ **Flooding**: Too much redundancy, bandwidth wasteful
- ❌ **Tree-based multicast**: Fragile under partitions, needs repair logic
- ❌ **Pub-sub broker**: Central dependency, defeats goals

**Consequences**:
- Convergence is probabilistic (no hard latency guarantee)
- Malicious nodes can delay (but not prevent) propagation
- P0 priority ensures control plane gets bandwidth

**P0 Burst Rule** (frozen):
- Admin updates sent to ALL neighbors within 30 seconds
- Retries until ACK or timeout
- Takes precedence over all other traffic

### 1.4 Staleness Detection

**DECISION**: Nodes detect staleness by comparing MaxEpoch with peer epoch hints.

**Rationale**:
- Self-diagnosing (no external oracle needed)
- Graceful degradation (STALE → TOO_STALE ladder)
- Automatic recovery (receive updates → FRESH)

**Alternatives Considered**:
- ❌ **Admin heartbeat**: Central dependency, defeats goals
- ❌ **Merkle tree comparison**: Too heavyweight for gossip, deferred to anti-entropy
- ❌ **No staleness detection**: Dangerous, nodes can operate with very old state

**Consequences**:
- Staleness is relative (depends on peer hints)
- False positives possible (but rare with ≥3 peers)
- TOO_STALE blocks new flows (safety over liveness)

**Staleness Thresholds** (frozen):
```
FRESH:      MaxEpoch within 10 of max(peer epochs)
STALE:      MaxEpoch 10-500 behind
TOO_STALE:  MaxEpoch >500 behind
```

**Why 500**: Empirical choice balancing safety and availability. Represents ~8 hours of updates at 1/minute rate.

---

## 2. MEMBERSHIP & AUTHENTICATION

### 2.1 Identity Binding

**DECISION**: NodeID = SHA-256(Ed25519 PublicKey)

**Rationale**:
- Cryptographically bound (can't claim someone else's ID)
- Deterministic (same key → same ID)
- 32-byte ID is compact and globally unique (collision negligible)

**Alternatives Considered**:
- ❌ **Self-chosen IDs**: No binding, spoofing trivial
- ❌ **Admin-assigned UUIDs**: Central assignment, not self-sovereign
- ❌ **IP-based**: Dynamic IPs defeat binding

**Consequences**:
- Key loss = identity loss (no recovery)
- ID is public knowledge (no privacy)
- Cannot change ID without admin re-authorization

**Wire Format** (frozen):
```go
type NodeID [32]byte // SHA-256 hash

func DeriveNodeID(publicKey ed25519.PublicKey) NodeID {
    return sha256.Sum256(publicKey)
}
```

### 2.2 Neighbor Handshake

**DECISION**: QUIC-based handshake with signed Hello message.

**Rationale**:
- QUIC provides transport security (TLS 1.3)
- Hello message proves identity ownership (signature)
- Admin AddNode proves authorization (signature verification)
- Session key derived from QUIC exporter (no additional DH needed)

**Alternatives Considered**:
- ❌ **Noise Protocol**: Redundant with QUIC's TLS, extra complexity
- ❌ **Custom DH exchange**: Reinventing TLS, not advisable
- ❌ **Passwordless (TLS only)**: No identity binding, fails auth requirement

**Consequences**:
- QUIC dependency (library choice matters)
- Handshake latency ~2 RTTs (QUIC + Hello exchange)
- Failed handshakes must be rate-limited (prevent DoS)

**Hello Message** (frozen):
```go
type Hello struct {
    Proto              uint16
    NodeID             [32]byte
    IdentityPublicKey  [32]byte
    Role               uint8   // Client, Relay, Exit
    SupportedVersions  []uint16
    Nonce              [24]byte
    Signature          [64]byte // Over (Proto||NodeID||Role||Nonce)
}
```

**Verification Steps** (frozen):
1. Verify NodeID == SHA-256(IdentityPublicKey)
2. Verify signature over message
3. Check admin AddNode exists for NodeID
4. Check NodeID not revoked
5. Derive session key from QUIC exporter

### 2.3 Revocation

**DECISION**: Immediate, irrevocable revocation via admin-signed RevokeNode.

**Rationale**:
- Security-critical (compromised nodes must be ejected fast)
- Simple (no appeal process, admin decides)
- Gossip propagates quickly (P0 priority)

**Alternatives Considered**:
- ❌ **Temporary suspension**: Too complex, adds state
- ❌ **Voting-based**: No quorum in decentralized setting
- ❌ **Grace period**: Delays security response

**Consequences**:
- No revocation reversal (must issue new AddNode with new key)
- Revoked nodes immediately close all sessions
- Gossip must be fast (P0 ensures this)

**RevokeNode Message** (frozen):
```go
type RevokeNode struct {
    NodeID    [32]byte
    Reason    string  // Human-readable, not machine-parsed
    RevokedAt int64   // Unix timestamp
}
```

---

## 3. DATA PLANE DESIGN

### 3.1 Flow Setup

**DECISION**: Client-Exit E2E Diffie-Hellman key exchange, relays only forward.

**Rationale**:
- E2E encryption (relays cannot read flow content)
- Forward secrecy (per-flow keys)
- Onion routing-lite (relays see hop headers, not payload)

**Alternatives Considered**:
- ❌ **Source routing (full path in header)**: Reveals topology, rejected
- ❌ **Relay-by-relay encryption (Tor-style)**: Overhead too high for Gen 1
- ❌ **No E2E (relay trust)**: Unacceptable, relays untrusted for content

**Consequences**:
- FlowSetup latency ~2 RTTs (Client ↔ Exit)
- Exit learns client NodeID (acceptable for this use case)
- Relays cannot filter by content (only metadata)

**FlowSetup Exchange** (frozen):
```go
// Client → Exit
type FlowSetup struct {
    Proto            uint16
    FlowID           [16]byte
    ExitNodeID       [32]byte
    DestAddr         string   // "example.com:443"
    Mode             uint8    // TCP, UDP
    ClientEphemeralPub [32]byte // X25519 public key
    SignatureClient  [64]byte
}

// Exit → Client
type FlowSetupAck struct {
    Proto            uint16
    FlowID           [16]byte
    ExitEphemeralPub [32]byte // X25519 public key
    RecvWindowChunks uint32
    SignatureExit    [64]byte
}

// Derive:
// SharedSecret = X25519(ClientPriv, ExitPub) = X25519(ExitPriv, ClientPub)
// MasterSecret = HKDF(SharedSecret, "MESHX-E2E-v1", FlowID)
// ChainKey_up/down ratchet per chunk
```

### 3.2 Chunk Format

**DECISION**: Nested encryption (hop header AEAD + E2E AEAD).

**Rationale**:
- Hop header visible to relay (for forwarding decisions)
- E2E payload hidden from relays
- Tamper detection at both layers

**Alternatives Considered**:
- ❌ **Single-layer encryption**: Relays can't make forwarding decisions
- ❌ **Plaintext hop headers**: No integrity protection, MitM trivial
- ❌ **Onion layers (Tor-style)**: Too heavy for Gen 1

**Consequences**:
- Two AEAD operations per chunk (overhead acceptable)
- Relays cannot filter by content
- Replay detection needed at both layers

**Chunk Wire Format** (frozen):
```go
type Chunk struct {
    HopHeaderCiphertext []byte // AEAD(HopKey, HopHeader)
    E2ECiphertext       []byte // AEAD(E2EKey, Payload)
}

type HopHeader struct {
    LocalFlowID   uint32  // Relay's local flow ID
    PathID        uint8   // Which path (multipath)
    ChunkSeq      uint64  // Sequence number
    TTL           uint8   // Hop count limit
    Flags         uint8   // ACK, RST, etc.
    NextHopToken  [16]byte // Opaque relay state
    E2ELen        uint16  // Length of E2E ciphertext
}
```

### 3.3 Multipath Scheduling

**DECISION**: Per-flow multipath with delay-aware scheduling.

**Rationale**:
- Redundancy (path failure doesn't kill flow)
- Load balancing (utilize multiple relays)
- Latency optimization (delay-aware picks faster path)

**Alternatives Considered**:
- ❌ **Single path**: Fragile, no failover
- ❌ **ECMP-style round-robin**: Ignores RTT, suboptimal
- ❌ **Predictive scheduling (ML)**: Too complex for Gen 1

**Consequences**:
- Out-of-order delivery possible (reassembly needed)
- Path discovery overhead (random walks)
- Scheduler needs path metrics (latency, loss)

**Scheduler Algorithm** (frozen):
```
Score = (BW / RTT) * (1 - Loss) * Health
Select path with highest score
Apply delay prediction to minimize reordering
```

**Why This Algorithm**:
- Balances throughput, latency, and reliability
- Simple enough to implement and tune
- Data-driven via observed metrics

### 3.4 Congestion Control

**DECISION**: BBR-like congestion control per path.

**Rationale**:
- BBR optimized for high BDP networks (good for overlay)
- Per-path CC prevents head-of-line blocking
- Coupled window across paths prevents overload

**Alternatives Considered**:
- ❌ **TCP Cubic**: Loss-based, poor for wireless/overlay
- ❌ **No CC**: Irresponsible, causes congestion collapse
- ❌ **Global CC (all paths)**: Too coarse, path diversity wasted

**Consequences**:
- RTT measurement required per path
- Bandwidth probing needed (startup, drain phases)
- Coupled window complexity (prevent total > safe limit)

**BBR Parameters** (frozen):
```
BtlBw:     Bottleneck bandwidth estimate
RTprop:    Minimum RTT observed
PacingRate: BtlBw * Gain
Cwnd:      BDP + headroom
ProbeRTT:  Every 10s, reduce inflight to 4 chunks for 1 RTT
```

---

## 4. GOSSIP PROTOCOL DESIGN

### 4.1 Priority Queues

**DECISION**: Three-tier priority (P0, P1, P2) with strict ordering.

**Rationale**:
- P0 (control plane) must always win (admin updates, revocations)
- P1 (topology) is important but not critical
- P2 (data plane metadata) can wait

**Alternatives Considered**:
- ❌ **Single queue (FIFO)**: P0 can be delayed by spam
- ❌ **Weighted fair queuing**: Too complex, strict priority suffices
- ❌ **More tiers (P0-P5)**: Diminishing returns, 3 is enough

**Consequences**:
- P2 can starve under heavy load (acceptable)
- P0 drops are invariant violations (unacceptable)
- Queue limits needed per priority

**Queue Limits** (frozen):
```
Total gossip queue: 10,000 messages
No per-priority limits (P0 takes what it needs)
Backpressure on enqueue when full
```

### 4.2 Anti-Entropy

**DECISION**: Periodic CPDigest exchange + range sync.

**Rationale**:
- Gossip can miss messages (loss, partitions)
- Anti-entropy fills gaps deterministically
- Merkle frontier enables efficient sync

**Alternatives Considered**:
- ❌ **Gossip only (no anti-entropy)**: Gaps never fill
- ❌ **Full state sync**: Too expensive for large histories
- ❌ **Bloom filters**: False positives, Merkle more reliable

**Consequences**:
- Merkle tree overhead (maintain hashes)
- Range queries needed (EpochFrom, EpochTo)
- Bandwidth spike during partition heal

**CPDigest Message** (frozen):
```go
type CPDigest struct {
    Proto           uint16
    MaxEpoch        uint64
    MaxPolicyEpoch  uint64
    LatestSUHHash   [32]byte
    MerkleFrontier  [][32]byte // Subset of tree for efficient comparison
}
```

### 4.3 Claims System

**DECISION**: Self-signed claims with TTL and corroboration.

**Rationale**:
- Endpoints change (NAT, churn), must propagate fast
- Self-signed = no admin bottleneck
- Corroboration = prevent spoofing

**Alternatives Considered**:
- ❌ **Admin-signed claims**: Too slow, admin bottleneck
- ❌ **No corroboration**: Trivial spoofing
- ❌ **DHT-based discovery**: Too complex, central bootstrapping

**Consequences**:
- Claims can be forged (but require N witnesses to trust)
- TTL enforcement needed (prevent stale claims)
- Reputation system needed (future)

**Claim Message** (frozen):
```go
type Claim struct {
    Proto      uint16
    Type       uint8   // Endpoint, Capacity, NeighborHint
    IssuerID   [32]byte
    Timestamp  int64
    TTL        uint32  // Seconds
    Body       []byte  // Type-specific payload
    Signature  [64]byte
}

// Corroboration rule:
// Trust claim if ≥2 witnesses confirm via relay
```

---

## 5. SECURITY BOUNDARIES

### 5.1 Admin Trust Boundary

**FROZEN**:
- Admin key is root of trust
- Admin signature required for:
  - AddNode (authorization)
  - RevokeNode (ejection)
  - NodePolicy (per-node limits)
  - GlobalPolicy (network-wide config)
  - SeedList (bootstrap endpoints)
  - AdminKeyRotation (key rollover)
- No bypass possible

**Why**:
- Simple, clear trust model
- Suitable for invite-only networks
- Admin accountability

**Limitation**:
- Admin compromise = total compromise
- Admin availability required for updates

### 5.2 Auth Boundary (Invariant 6)

**FROZEN**:
- No neighbor session without:
  1. Valid admin AddNode update
  2. Signature verification success
  3. Not revoked
- Violation = immediate session close + log

**Why**:
- Prevents unauthorized nodes from joining
- Enforces membership control
- Rejects compromised nodes

**Enforcement**:
- Checked at handshake
- Re-checked on revocation
- Runtime invariant monitoring

### 5.3 E2E Encryption Boundary

**FROZEN**:
- Flows are E2E encrypted (Client ↔ Exit)
- Relays cannot read flow content
- Per-chunk forward secrecy (ratcheting)

**Why**:
- Relays are untrusted for content
- Exit is trusted endpoint
- Defense in depth

**Non-Goal**:
- Anonymity (flow metadata visible to relays)
- Traffic analysis resistance

---

## 6. STATE MACHINES

### 6.1 Node Lifecycle

**FROZEN**:
```
INIT (startup)
  → BOOTSTRAPPING (connecting to seeds)
  → FRESH (MaxEpoch current)
  ↔ STALE (MaxEpoch lagging)
  ↔ TOO_STALE (MaxEpoch very stale)
  → REVOKED (admin revoked)
  → SHUTDOWN (graceful exit)
```

**Transitions**:
- INIT → BOOTSTRAPPING: Automatic on startup
- BOOTSTRAPPING → FRESH: After receiving ≥3 diverse seed responses
- FRESH ↔ STALE: Based on epoch comparison with peers
- STALE → TOO_STALE: MaxEpoch >500 behind
- TOO_STALE → FRESH: Receive updates, MaxEpoch catches up
- Any → REVOKED: Admin RevokeNode received
- REVOKED: Terminal (no recovery)

### 6.2 Neighbor State

**FROZEN**:
```
NONE (not connected)
  → CONNECTING (handshake in progress)
  → ALIVE (active, responding to pings)
  ↔ SUSPECTED (ping timeout, awaiting ping-req)
  → FAILED (confirmed dead)
  → DISCONNECTED (session closed)
```

**Transitions**:
- NONE → CONNECTING: Dial initiated
- CONNECTING → ALIVE: Handshake success
- ALIVE ↔ SUSPECTED: SWIM failure detection
- SUSPECTED → FAILED: Ping-req timeout
- FAILED → DISCONNECTED: Session close
- Any → DISCONNECTED: Revocation or manual close

### 6.3 Flow State

**FROZEN**:
```
NONE (no flow)
  → ESTABLISHING (FlowSetup sent, awaiting Ack)
  → ACTIVE (data transfer)
  ↔ DEGRADED (path failures, retransmits)
  → CLOSING (RST sent/received)
  → CLOSED (cleanup)
```

**Transitions**:
- NONE → ESTABLISHING: Client initiates
- ESTABLISHING → ACTIVE: Exit Ack received
- ACTIVE ↔ DEGRADED: Path health changes
- Any → CLOSING: RST or error
- CLOSING → CLOSED: Cleanup complete

---

## 7. WIRE FORMAT VERSIONING

### 7.1 Protocol Version

**FROZEN**:
```go
const ProtocolVersion uint16 = 0x0001 // Gen 1
```

**Rule**:
- All messages include `Proto uint16` field
- Nodes reject messages with Proto != 0x0001
- Gen 2 will use 0x0002 (backward incompatible)

**Why**:
- Clear versioning (no ambiguity)
- Enables hard forks (Gen 1 → Gen 2)
- Prevents mixed-version bugs

### 7.2 Extensibility

**ALLOWED** (without breaking Gen 1):
- Adding optional fields to existing messages (with feature flags)
- Adding new message types (unknown types ignored)
- Adding new claim types (unknown types ignored)

**NOT ALLOWED** (requires Gen 2):
- Changing required field types
- Removing fields
- Changing semantics of existing fields
- Breaking epoch monotonicity
- Weakening security boundaries

---

## 8. PARAMETER CHOICES

### 8.1 Cryptographic

**FROZEN**:
- Identity keys: Ed25519 (32-byte public, 64-byte private)
- NodeID derivation: SHA-256 (32-byte output)
- E2E key exchange: X25519 (Curve25519 DH)
- AEAD: ChaCha20-Poly1305 (fast, secure)
- Session key derivation: HKDF-SHA256

**Why These Choices**:
- Ed25519: Fast, small signatures, widely supported
- SHA-256: Standard, collision-resistant
- X25519: Fast DH, constant-time, well-analyzed
- ChaCha20-Poly1305: Fast on software, authenticated
- HKDF: Standard key derivation

**Future-Proofing**:
- Gen 2 may add post-quantum options (Kyber, Dilithium)
- Current choices are solid for Gen 1 lifespan (5+ years)

### 8.2 Gossip Parameters

**FROZEN** (Phase X tuned):
```
Fanout:                 6 peers
P0 burst duration:      30 seconds
Probe interval:         12 seconds (health), 45 seconds (path)
Gossip queue limit:     10,000 messages
Zombie buffer limit:    100 entries
Retry queue limit:      1,000 entries
```

**Why These Values**:
- Data-driven (Phase X chaos testing)
- 15-40% improvement over defaults
- Balanced: propagation speed vs bandwidth

### 8.3 Staleness Thresholds

**FROZEN**:
```
FRESH:      MaxEpoch within 10 of peers
STALE:      10-500 behind
TOO_STALE:  >500 behind
```

**Why**:
- 10: Allows for minor gossip delay (seconds to minutes)
- 500: Represents ~8 hours at 1 update/minute rate
- Empirical balance: safety vs availability

### 8.4 Resource Limits

**FROZEN** (Phase X validated):
```
Max sessions:       1,000 concurrent neighbors
Max paths per exit: 100 cached paths
Max flows per node: 10,000 concurrent flows
Max chunk size:     16 KB (after encryption)
```

**Why**:
- Prevent resource exhaustion
- Fit in typical server memory (~1GB for metadata)
- Validated under soak testing

---

## 9. DESIGN RATIONALE SUMMARY

### What We Optimized For

1. **Decentralization**: No central servers, partition-tolerant
2. **Resilience**: Automatic recovery, graceful degradation
3. **Simplicity**: Understandable, auditable, maintainable
4. **Security**: Clear trust model, enforced boundaries

### What We Sacrificed

1. **Anonymity**: Flows are pseudonymous (NodeID-based), not anonymous
2. **Low Latency**: Multipath adds overhead (~10-50ms extra)
3. **Massive Scale**: Optimized for thousands, not millions
4. **Byzantine Tolerance**: Single admin key is SPOF

### Why These Trade-Offs

- **Use Case**: Invite-only networks for trusted communities
- **Threat Model**: Malicious but non-forging nodes, not state actors
- **Operational Reality**: Operators need simple, debuggable systems
- **Engineering Reality**: Perfect is enemy of good, Gen 1 must ship

---

## 10. LOCK-IN STATUS

**FROZEN** (no changes allowed):
- ✅ Wire formats (all message types)
- ✅ State machines (node, neighbor, flow)
- ✅ Security boundaries (admin, auth, E2E)
- ✅ Cryptographic primitives (Ed25519, X25519, ChaCha20)
- ✅ Invariants (all 7 enforced)
- ✅ Staleness thresholds (FRESH/STALE/TOO_STALE)

**TUNABLE** (within bounds):
- Gossip fanout (currently 6, can adjust ±2)
- Probe intervals (currently 12s/45s, can adjust ±50%)
- Buffer limits (can increase, never decrease)
- Timeout values (can tune based on observed latency)

**ADDITIVE** (can evolve):
- New claim types (backward compatible)
- New diagnostic commands (local only)
- New metrics (observability)
- Tuning parameters (within existing ranges)

**DEPRECATED** (requires Gen 2):
- Changing epoch semantics
- Removing messages or fields
- Weakening security
- Breaking state machine transitions

---

## 11. GENERATION 1 BOUNDARY

**In Scope for Gen 1**:
- All components described in this document
- Tested and validated via Phase X
- Suitable for production deployment (Phase Z)

**Out of Scope for Gen 1** (deferred to Gen 2):
- Multi-signature admin
- Full Tor-style onion routing
- Traffic obfuscation
- NAT hole punching (beyond QUIC)
- Reputation system (automated)
- Advanced path selection (ML-based)
- Byzantine fault tolerance
- Post-quantum cryptography

**Why This Boundary**:
- Gen 1 must ship (scope freeze)
- Proven components only (Phase X validated)
- Gen 2 can be ambitious (but not now)

---

## 12. CONCLUSION

**This design is LOCKED for MESHX Generation 1.**

All decisions documented here are **final** for this generation. Changes require creating MESHX Gen 2 with a new protocol version (0x0002).

**Rationale for Lock-In**:
- Stability for operators
- Auditability for reviewers
- Transferability for maintainers
- Predictability for users

**Next Steps**:
- Implement according to this spec (no deviations)
- Phase Z deployment follows this design exactly
- Gen 2 planning begins after Gen 1 is production-proven

**Sign-Off**:
MESHX Architecture Team
Design Lock-In Phase Y
2026-01-26

---

**END OF DESIGN LOCK-IN DOCUMENT**

This document represents the authoritative specification for MESHX Gen 1.
All implementation must conform to these frozen decisions.
Deviations require explicit Gen 2 planning and versioning.
