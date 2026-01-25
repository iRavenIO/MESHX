# MESHX Protocol Specification

## Protocol Version

**Current Version**: 1
**Last Updated**: January 2026

## Wire Format Conventions

- **Byte Order**: Big-endian (network byte order)
- **Encoding**: Protocol Buffers for structured messages, raw bytes for crypto
- **Timestamps**: Unix nanoseconds (int64)
- **UUIDs**: 128-bit random identifiers

## Control Plane Protocol

### Admin Update

**Purpose**: Signed messages controlling network membership and policy

**Wire Format**:
```
AdminUpdate {
  proto: uint32              // Protocol version (1)
  type: uint32              // Update type (see below)
  epoch: uint64             // Monotonically increasing version
  not_before: int64         // Unix nanoseconds
  not_after: int64          // Unix nanoseconds
  payload: bytes            // Type-specific payload
  signature: bytes[64]      // Ed25519 signature over canonical encoding
}
```

**Update Types**:
```
1 = AddNode
2 = RevokeNode
3 = NodePolicy
4 = GlobalPolicy
5 = SeedList
6 = AdminKeyRotation
```

**Canonical Encoding** (for signing):
```
CanonicalUpdate = proto || type || epoch || not_before || not_after || payload

Where:
- proto: 4 bytes, big-endian
- type: 4 bytes, big-endian
- epoch: 8 bytes, big-endian
- not_before: 8 bytes, big-endian
- not_after: 8 bytes, big-endian
- payload: variable length
```

### AddNode Payload

```
AddNodePayload {
  node_id: bytes[32]        // SHA-256(ed25519_public_key)
  role: string              // "client", "relay", "exit"
  identity_pub: bytes[32]   // Ed25519 public key
  region_tag: string        // e.g., "us-west", "eu-central"
  asn_tag: string           // e.g., "AS13335"
  metadata: map<string, string>  // Key-value pairs
}
```

### RevokeNode Payload

```
RevokeNodePayload {
  node_id: bytes[32]        // Node to revoke
  reason: string            // Human-readable reason
  effective_epoch: uint64   // When revocation takes effect
}
```

### AdminBatch (SUH)

**Purpose**: Signed snapshot of update history for anti-entropy

```
AdminBatch {
  batch_id: string          // UUID
  epoch_min: uint64         // First epoch in batch
  epoch_max: uint64         // Last epoch in batch
  merkle_root: bytes[32]    // Root of Merkle tree over updates
  timestamp: int64          // Unix nanoseconds
  signature: bytes[64]      // Ed25519 signature
}
```

## Gossip Protocol

### Message Types

```
1 = CPDigest          // Anti-entropy digest
2 = CPGetRange        // Request update range
3 = CPRangeResp       // Response with updates
4 = Ping              // SWIM ping
5 = PingReq           // SWIM ping request
6 = Ack               // SWIM ack
7 = Claim             // Self-issued claim
```

### CPDigest

**Purpose**: Summarize local control plane state for anti-entropy

```
CPDigest {
  max_epoch: uint64          // Maximum epoch seen
  max_policy_epoch: uint64   // Maximum policy epoch
  latest_suh_hash: bytes[32] // Hash of latest SUH
  merkle_frontier: []bytes[32]  // Merkle tree frontier nodes
}
```

**Usage**:
```
Node A ──▶ CPDigest ──▶ Node B
                          │
                          ├─▶ Compare max_epoch
                          │   If B.max_epoch > A.max_epoch:
                          │     Send CPGetRange
                          │
                          └─▶ Compare merkle_frontier
                              If mismatch:
                                Request missing updates
```

### CPGetRange

```
CPGetRange {
  epoch_from: uint64
  epoch_to: uint64
}
```

### CPRangeResp

```
CPRangeResp {
  updates: []AdminUpdate     // Updates in range
  merkle_proofs: []MerkleProof  // Proofs for each update
}

MerkleProof {
  update_hash: bytes[32]
  sibling_hashes: []bytes[32]  // Path to root
}
```

### SWIM Messages

**Ping**:
```
Ping {
  from_node_id: bytes[32]
  incarnation: uint64        // Incarnation number
  timestamp: int64
}
```

**PingReq**:
```
PingReq {
  from_node_id: bytes[32]
  target_node_id: bytes[32]  // Node to ping
  incarnation: uint64
}
```

**Ack**:
```
Ack {
  from_node_id: bytes[32]
  target_node_id: bytes[32]  // Original ping sender
  incarnation: uint64
}
```

### Claim

**Purpose**: Self-issued metadata about a node

```
Claim {
  proto: uint32
  type: uint32              // Claim type (see below)
  issuer: bytes[32]         // NodeID of issuer
  timestamp: int64
  ttl: int64                // Time-to-live (nanoseconds)
  body: bytes               // Type-specific body
  signature: bytes[64]      // Ed25519 signature
}
```

**Claim Types**:
```
1 = Endpoint      // Network endpoint (IP:port)
2 = Capacity      // Bandwidth/flow capacity
3 = NeighborHint  // Suggested neighbors
4 = Metric        // Performance metric
```

## Membership Protocol

### Hello Message

**Purpose**: Identity proof exchange during session establishment

```
Hello {
  proto: uint32
  node_id: bytes[32]           // SHA-256(identity_pub)
  identity_pub: bytes[32]      // Ed25519 public key
  role: string                 // "client", "relay", "exit"
  supported_versions: []uint32 // Protocol versions
  nonce: bytes[32]             // Random nonce
  signature: bytes[64]         // Ed25519 signature over (nonce || remote_node_id)
}
```

**Handshake Flow**:
```
Node A                          Node B
  │                               │
  │  QUIC Handshake (TLS 1.3)     │
  │──────────────────────────────▶│
  │◀────────────────────────────── │
  │                               │
  │  Hello (A's proof)            │
  │──────────────────────────────▶│
  │                               │
  │         Verify:               │
  │         - node_id == H(identity_pub)
  │         - signature valid     │
  │         - authorized in AdminState
  │         - not revoked         │
  │                               │
  │  Hello (B's proof)            │
  │◀────────────────────────────── │
  │                               │
  │  Session Established          │
  │  SK_sess = HKDF(quic_exporter, "overlay-session", A||B)
  ▼                               ▼
```

## Data Plane Protocol

### FlowSetup

**Purpose**: Client initiates E2E flow with exit node

```
FlowSetup {
  proto: uint32
  flow_id: bytes[16]            // Random flow identifier
  exit_node_id: bytes[32]       // Target exit node
  dest: string                  // Destination (e.g., "example.com:80")
  mode: uint32                  // 1=Stream, 2=Datagram
  client_eph_pub: bytes[32]     // X25519 ephemeral public key
  sig_client: bytes[64]         // Ed25519 signature (client identity)
}
```

### FlowSetupAck

**Purpose**: Exit responds to flow setup

```
FlowSetupAck {
  proto: uint32
  flow_id: bytes[16]
  exit_eph_pub: bytes[32]       // X25519 ephemeral public key
  recv_window_chunks: uint32    // Receive window size
  sig_exit: bytes[64]           // Ed25519 signature (exit identity)
}
```

**E2E Key Derivation** (after setup):
```
shared_secret = X25519(eph_priv, peer_eph_pub)
e2e_master = HKDF-Extract(salt=0, IKM=shared_secret)
ck_up = HKDF-Expand(e2e_master, info="up", length=32)
ck_down = HKDF-Expand(e2e_master, info="down", length=32)
```

### Chunk

**Purpose**: Unit of data transmission in the overlay

**Wire Format**:
```
Chunk {
  hop_header_ciphertext: bytes[48]   // Encrypted hop header
  e2e_ciphertext: bytes              // Encrypted payload + MAC
}
```

**Hop Header** (before encryption):
```
HopHeader {
  local_flow_id: bytes[8]       // Flow ID visible to this hop
  path_id: uint8                // Path identifier
  chunk_seq: uint64             // Sequence number
  ttl: uint8                    // Time-to-live (hop count)
  flags: uint8                  // Control flags
  next_hop_token: bytes[16]     // Token identifying next hop
  e2e_len: uint16               // Length of E2E payload
}

Total: 38 bytes plaintext
```

**Hop Encryption**:
```
hop_key = HKDF-Expand(session_key, info="hop", length=32)
nonce = chunk_seq || 0x00...  // 12 bytes
hop_ciphertext = AES-256-GCM(hop_key, nonce, HopHeader)
// Outputs 38 + 16 = 54 bytes (plaintext + auth tag)
```

**E2E Encryption**:
```
# Ratchet chain key
ck_new = HKDF-Expand(ck, info="ratchet", length=32)
msg_key = HKDF-Expand(ck, info="msgkey", length=32)

# Derive encryption keys
enc_key = HKDF-Expand(msg_key, info="enc", length=32)
auth_key = HKDF-Expand(msg_key, info="auth", length=32)

# Encrypt payload
nonce = chunk_seq || 0x00...  // 12 bytes
e2e_inner_ct = AES-256-GCM(enc_key, nonce, payload)

# MAC
mac = HMAC-SHA256(auth_key, e2e_inner_ct)

e2e_ciphertext = e2e_inner_ct || mac  // ct + 32-byte MAC
```

**Complete Chunk Serialization**:
```
Length Prefix (varint): hop_ciphertext length
hop_ciphertext: 54 bytes
e2e_ciphertext: variable (payload + 16-byte GCM tag + 32-byte HMAC)
```

### Ack

**Purpose**: Acknowledge received chunks

```
Ack {
  flow_id: bytes[16]
  cumulative_ack: uint64         // All chunks < this seq received
  sack_ranges: []SackRange       // Selectively acked ranges
  recv_window: uint32            // Current receive window
  timestamp: int64               // For RTT calculation
}

SackRange {
  start: uint64                  // Inclusive
  end: uint64                    // Inclusive
}
```

**Example**:
```
Received chunks: 0, 1, 2, 5, 6, 8, 9
Missing: 3, 4, 7

Ack {
  cumulative_ack: 3  // All < 3 received
  sack_ranges: [
    {start: 5, end: 6},
    {start: 8, end: 9}
  ]
}
```

## Bootstrap Protocol

### BootstrapSnapshotReq

**Purpose**: Request snapshot of admin state from seed

```
BootstrapSnapshotReq {
  want_max_updates: uint64       // Max updates to return
  min_epoch: uint64              // Start epoch
  want_latest_suh: bool          // Include SUH?
}
```

### BootstrapSnapshotResp

```
BootstrapSnapshotResp {
  latest_suh: AdminBatch         // Latest SUH (if requested)
  updates: []AdminUpdate         // Admin updates
  contact_hints: []ContactHint   // Neighbor suggestions
}

ContactHint {
  node_id: bytes[32]
  address: string                // IP:port
  role: string
  public_key: bytes[32]
}
```

## Queue Management

### RED Queue Parameters

```
RED {
  min_th: uint32         // Minimum threshold (chunks)
  max_th: uint32         // Maximum threshold (chunks)
  max_p: float64         // Maximum drop probability
  wq: float64            // Queue weight for EWMA
}

Default values:
  min_th = 10
  max_th = 50
  max_p = 0.1
  wq = 0.002
```

**Drop Probability**:
```
avg = (1 - wq) × avg + wq × current_queue_size

if avg < min_th:
  pb = 0
else if avg >= max_th:
  pb = 1.0
else:
  pb = max_p × (avg - min_th) / (max_th - min_th)
```

**ECN Marking**:
- If random() < pb and chunk supports ECN:
  - Mark chunk with ECN flag
  - Enqueue normally
- Else if random() < pb:
  - Drop chunk

## Multipath Protocol

### Path Metrics

```
PathMetrics {
  rtt: duration              // Round-trip time
  loss: float64              // Loss rate (0.0-1.0)
  bandwidth: float64         // Bytes per second
  last_probe: timestamp      // Last probe time
  healthy: bool              // Path health status
}
```

**Path Score**:
```
score = (bandwidth / rtt.seconds()) × (1.0 - loss) × health_factor

health_factor = 1.0 if healthy else 0.0
```

### BBR State

```
BBR {
  mode: uint32               // 1=Startup, 2=Drain, 3=ProbeBW, 4=ProbeRTT
  btl_bw: float64            // Bottleneck bandwidth (bytes/sec)
  rt_prop: duration          // Min RTT
  pacing_rate: float64       // Current pacing rate
  cwnd: float64              // Congestion window (chunks)
}
```

**Pacing**:
```
pacing_rate = gain × btl_bw

Where gain depends on mode:
  Startup: 2.89
  Drain: 1/2.89 ≈ 0.346
  ProbeBW: cycle through [1.25, 0.75, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0]
  ProbeRTT: 1.0
```

**Cwnd**:
```
target_cwnd = gain × btl_bw × rt_prop

Where gain depends on mode:
  Startup: 2.89
  Drain: 2.89
  ProbeBW: 2.0
  ProbeRTT: 1.0 (actually sets cwnd=4 directly)
```

## Error Codes

### Control Plane Errors

```
1 = EPOCH_NOT_MONOTONIC      // Epoch <= max_seen
2 = DUPLICATE_UPDATE         // Update already applied
3 = INVALID_SIGNATURE        // Signature verification failed
4 = UPDATE_EXPIRED           // Current time > not_after
5 = UPDATE_NOT_YET_VALID     // Current time < not_before
6 = NODE_NOT_FOUND           // Node not in registry
7 = NODE_REVOKED             // Node has been revoked
```

### Data Plane Errors

```
10 = FLOW_NOT_FOUND          // Flow ID not recognized
11 = FLOW_SETUP_FAILED       // Flow setup rejected
12 = TTL_EXPIRED             // Hop count exceeded
13 = BUFFER_FULL             // Reassembly buffer full
14 = DUPLICATE_CHUNK         // Chunk already received
15 = OUT_OF_ORDER            // Chunk out of order
16 = QUEUE_FULL              // RED queue full
```

### Membership Errors

```
20 = UNAUTHORIZED            // Node not authorized
21 = HANDSHAKE_FAILED        // Identity proof invalid
22 = SESSION_CLOSED          // Session terminated
23 = DEGREE_EXCEEDED         // Too many neighbors
```

## Protocol Extensions

### Extension Mechanism

Reserved flags in messages allow for protocol extensions:
- **Hop Header flags**: 8 bits, currently unused
- **Chunk flags**: Can signal extensions (e.g., fragmentation, FEC)
- **Admin Update types**: 0-999 reserved, 1000+ for extensions

### Planned Extensions

1. **Fragmentation**: Split large payloads across chunks
2. **FEC**: Forward error correction for lossy links
3. **Padding**: Pad chunks to fixed size for traffic analysis resistance
4. **Tunneling**: Nest one flow inside another
5. **Multi-Admin**: Support for multiple signing authorities

## Security Considerations

### Nonce Usage

- **Hop Encryption**: chunk_seq as nonce (12 bytes)
  - Guaranteed unique per flow (seq increments)
  - Collision resistance: 2^64 chunks per flow

- **E2E Encryption**: chunk_seq as nonce
  - Separate nonce spaces for up/down directions
  - Ratcheting ensures unique msg_key per chunk

### Signature Verification

All signatures must be verified:
1. Admin updates: Ed25519(admin_priv, canonical_encoding)
2. Hello messages: Ed25519(node_priv, nonce || remote_node_id)
3. Claims: Ed25519(node_priv, claim_canonical)

### Replay Prevention

- **Admin Updates**: Epoch monotonicity + NotBefore/NotAfter timestamps
- **Chunks**: Sequence numbers + sliding window at receiver
- **SWIM Messages**: Incarnation numbers

### Key Rotation

- **Admin Keys**: AdminKeyRotation update type
- **Session Keys**: Re-derive on QUIC key update
- **Flow Keys**: Per-chunk ratcheting provides automatic rotation

## Versioning

**Protocol Version Negotiation**:
1. Client sends supported_versions in Hello
2. Server responds with selected version
3. If no common version, connection fails

**Backward Compatibility**:
- Minor versions (1.x) must be backward compatible
- Major versions (x.0) can break compatibility
- Nodes advertise supported version ranges

**Version Timeline**:
- v1.0: Initial release (current)
- v1.1: Planned (NAT traversal, padding)
- v2.0: Future (multi-admin, ZKP credentials)

## References

- RFC 9000: QUIC Transport Protocol
- RFC 6298: Computing TCP's Retransmission Timer
- RFC 8312: CUBIC for Fast Long-Distance Networks
- Floyd & Jacobson: "Random Early Detection Gateways for Congestion Avoidance"
- Cardwell et al.: "BBR: Congestion-Based Congestion Control"
