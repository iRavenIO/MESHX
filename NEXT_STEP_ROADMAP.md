# MESHX Overlay Network - NEXT-STEP ROADMAP (8-12 Weeks)

**Version:** 1.0
**Date:** 2026-01-25
**Team Size:** 1-3 Engineers
**Language:** Go
**Current Status:** Phase 1-3 core implementation complete, integration tests passing

---

## Executive Summary

This roadmap transforms the MESHX overlay network from a tested foundation into a production-ready distributed system. Over the next 8-12 weeks, we will implement:

1. **Membership & Gossip Layer** - Neighbor discovery, SWIM liveness, gossip dissemination
2. **Transport & Session Management** - QUIC connections, handshakes, identity binding
3. **End-to-End Data Plane** - Flow setup, onion routing, relay forwarding
4. **Operational Tooling** - Admin CLI, monitoring, deployment automation
5. **Production Hardening** - Fault injection, performance tuning, security audit

**Key Milestones:**
- Week 4: First working 3-node chain (Client → Relay → Exit)
- Week 8: Multi-path flows with failover
- Week 12: Production-ready deployment with monitoring

---

## Phase Breakdown (12 Weeks)

### Phase 4: Membership & Gossip (Weeks 1-3)
**Goal:** Implement neighbor management, SWIM liveness, and gossip protocol

### Phase 5: Transport & Authentication (Weeks 4-6)
**Goal:** QUIC sessions, handshake protocol, identity-based authentication

### Phase 6: End-to-End Data Plane (Weeks 7-9)
**Goal:** Flow setup, onion routing, relay forwarding, reassembly

### Phase 7: Operational Tooling (Week 10)
**Goal:** Admin CLI, metrics, logging, deployment configs

### Phase 8: Production Hardening (Weeks 11-12)
**Goal:** Fault injection, performance tuning, security review, rollout plan

---

## PHASE 4: MEMBERSHIP & GOSSIP (Weeks 1-3)

### Week 1: Neighbor Management & Discovery

#### Tasks (Engineer 1)
1. **Implement NeighborManager** (`internal/membership/neighbor.go`)
   - Add/remove neighbor operations
   - Degree management (target: 6-8, max: 12)
   - Reputation scoring (failed pings, bad messages)
   - Eviction policy (LRU + reputation)

2. **Implement ContactHint System** (`internal/membership/hints.go`)
   - ContactHint storage (NodeID, endpoint, role, tags)
   - Diversity scoring (region_tag, asn_tag)
   - Ranking algorithm for neighbor selection
   - Cache expiration (TTL: 5 minutes)

3. **Implement Neighbor Discovery** (`internal/membership/discovery.go`)
   - Bootstrap from seed list (min 3 diverse seeds)
   - ContactHint exchange with neighbors
   - Periodic refresh (every 60s)
   - Diversity constraint enforcement

#### Tasks (Engineer 2 - if available)
4. **Unit Tests** (`test/unit/membership/neighbor_test.go`)
   - Neighbor addition/removal
   - Degree cap enforcement
   - Reputation updates and eviction
   - Diversity scoring

#### Dependencies
- ✅ Phase 3: AdminState, NodeID, Ed25519 signatures (complete)

#### Acceptance Criteria
- [ ] NeighborManager maintains 6-8 neighbors with diversity
- [ ] ContactHint exchange provides >20 candidate neighbors
- [ ] Bootstrap succeeds with ≥3 diverse seeds
- [ ] Unit tests: 100% coverage on neighbor management

---

### Week 2: SWIM Liveness Protocol

#### Tasks (Engineer 1)
1. **Implement SWIM Core** (`internal/membership/swim.go`)
   - Ping protocol (every 3s)
   - Ping-req indirect probing (timeout: 1s)
   - Suspect/Fail state transitions
   - Incarnation number mechanism
   - Piggyback gossip on SWIM messages

2. **Implement SWIM Message Types** (`internal/membership/swim_messages.go`)
   - Ping/Ack messages with sequence numbers
   - Ping-req (indirect probe via intermediaries)
   - Alive/Suspect/Fail announcements
   - Serialization (binary format)

3. **Implement Failure Detection** (`internal/membership/failure.go`)
   - Timeout-based transitions (ping: 1s, ping-req: 2s)
   - Suspect period (30s grace before fail)
   - Failure callbacks (notify NeighborManager)
   - Metrics (failure rate, avg RTT)

#### Tasks (Engineer 2)
4. **Integration Tests** (`test/integration/swim_test.go`)
   - Ping/ack roundtrip
   - Failure detection (partition simulation)
   - Ping-req indirect probing
   - Incarnation number refutation

#### Dependencies
- Week 1: NeighborManager complete

#### Acceptance Criteria
- [ ] SWIM detects failed neighbor within 6s (3s ping + 2s ping-req + 1s buffer)
- [ ] False positive rate <1% under normal conditions
- [ ] Indirect probing succeeds when direct path fails
- [ ] Integration tests: 5+ scenarios (happy path, failures, partitions)

---

### Week 3: Gossip Protocol & Priority Queues

#### Tasks (Engineer 1)
1. **Implement Gossip Message Types** (`internal/gossip/protocol.go`)
   - CPDigest (MaxEpoch, SUH hash, frontier)
   - CPGetRange / CPRangeResp
   - AdminUpdate wrapper
   - Claim messages (Endpoint, Capacity, NeighborHint)

2. **Implement Priority Gossip Queues** (`internal/gossip/fanout.go`)
   - P0 (critical): Immediate fanout to all neighbors for 30s
   - P1 (important): Fanout to 3 neighbors every 5s for 5 minutes
   - P2 (background): Fanout to 1 neighbor every 30s
   - Queue management (dedup, aging, backpressure)

3. **Implement Fanout Logic** (`internal/gossip/scheduler.go`)
   - Periodic scheduler (ticker-based)
   - Neighbor selection (round-robin + jitter)
   - Backoff on send errors
   - Metrics (messages sent, queue depths)

#### Tasks (Engineer 2)
4. **Implement Claims System** (`internal/membership/claims.go`)
   - Claim types (Endpoint, Capacity, Metric)
   - TTL enforcement (default: 5 minutes)
   - Corroboration (require 2+ witnesses)
   - Signature verification

5. **Integration Tests** (`test/integration/gossip_test.go`)
   - AdminUpdate P0 fanout (30s burst)
   - CPDigest reconciliation between nodes
   - Claim propagation and corroboration
   - Anti-entropy range sync

#### Dependencies
- Week 2: SWIM complete (for neighbor liveness)

#### Acceptance Criteria
- [ ] Critical updates (P0) reach all neighbors within 100ms
- [ ] Anti-entropy reconciles differences within 60s
- [ ] Claims expire after TTL, corroboration prevents spoofing
- [ ] Gossip overhead <10 KB/s per neighbor
- [ ] Integration tests: 8+ scenarios (fanout, anti-entropy, claims)

---

### Phase 4 Validation & Testing

#### Unit Tests (cumulative)
- `test/unit/membership/neighbor_test.go` (15 tests)
- `test/unit/membership/swim_test.go` (12 tests)
- `test/unit/gossip/protocol_test.go` (10 tests)
- `test/unit/gossip/fanout_test.go` (8 tests)
- `test/unit/membership/claims_test.go` (6 tests)

#### Integration Tests
- `test/integration/swim_test.go` (5 scenarios)
- `test/integration/gossip_test.go` (8 scenarios)

#### Acceptance Criteria
- [ ] All unit tests pass (51 tests)
- [ ] All integration tests pass (13 scenarios)
- [ ] Code coverage ≥85% for membership and gossip packages
- [ ] No data races detected (`go test -race`)
- [ ] Benchmarks show <50μs per gossip message processing

#### Risk Checkpoints
- **Risk:** SWIM false positives in high-latency networks
  - **Mitigation:** Tunable timeouts, adaptive ping intervals
- **Risk:** Gossip storms under churn
  - **Mitigation:** Rate limiting, exponential backoff, dedup
- **Risk:** Neighbor selection bias (all neighbors in same region)
  - **Mitigation:** Diversity scoring, region/ASN awareness

---

## PHASE 5: TRANSPORT & AUTHENTICATION (Weeks 4-6)

### Week 4: QUIC Transport Layer

#### Tasks (Engineer 1)
1. **Implement QUIC Connection Wrapper** (`internal/transport/quic.go`)
   - quic-go integration (quic.Transport)
   - Listen/Dial with TLS config
   - Connection pooling (max 100 concurrent)
   - Idle timeout (60s)
   - Metrics (active conns, errors)

2. **Implement Session Abstraction** (`internal/transport/session.go`)
   - Session struct (NodeID, conn, role, lastActivity)
   - Send/Receive stream management
   - Unidirectional streams for chunks (low overhead)
   - Bidirectional streams for handshake/control
   - Close/cleanup handlers

3. **Implement Stream Framing** (`internal/transport/framing.go`)
   - Length-prefixed frames (uint32 BE length + payload)
   - Message type tags (1 byte)
   - CRC32 checksums (optional, for debugging)
   - Buffered read/write (4KB buffers)

#### Tasks (Engineer 2)
4. **TLS Certificate Management** (`internal/transport/tls.go`)
   - Self-signed certs (ephemeral, not for identity)
   - Certificate rotation (every 24h)
   - ALPN protocol negotiation ("meshx/1")
   - Cipher suite restrictions (TLS 1.3 only)

5. **Unit Tests** (`test/unit/transport/quic_test.go`)
   - Listen/Dial roundtrip
   - Session creation and stream I/O
   - Framing encode/decode
   - Connection pool management

#### Dependencies
- ✅ Phase 3: NodeID, Ed25519 (complete)

#### Acceptance Criteria
- [ ] QUIC connections establish within 100ms (local network)
- [ ] Session pool maintains 50+ concurrent sessions
- [ ] Stream framing overhead <8 bytes per message
- [ ] Zero data races under load (`go test -race`)
- [ ] Unit tests: 20+ tests covering all transport operations

---

### Week 5: Handshake & Identity Binding

#### Tasks (Engineer 1)
1. **Implement Hello Message** (`internal/membership/handshake.go`)
   - Hello struct (NodeID, IdentityPub, Role, SupportedVersions, Nonce, Sig)
   - Canonical serialization for signing
   - Signature creation (Ed25519)
   - Nonce generation (16 bytes random)

2. **Implement Handshake Protocol** (`internal/membership/handshake_flow.go`)
   - Send Hello immediately after QUIC connect
   - Receive peer Hello (timeout: 5s)
   - Verify: NodeID == SHA256(IdentityPub)
   - Verify: Signature valid on (Nonce || PeerNonce || IdentityPub)
   - Check: Peer authorized (AdminState.IsAuthorized)
   - Check: Peer not revoked (AdminState.IsRevoked)

3. **Implement Session Key Derivation** (`internal/membership/session_keys.go`)
   - HKDF-SHA256(QUIC exporter secret, "overlay-session", NodeA||NodeB)
   - Derive 32-byte symmetric key for AEAD
   - Key rotation (every 1 hour, or after 1M chunks)

#### Tasks (Engineer 2)
4. **Implement Authorization Checks** (`internal/membership/auth.go`)
   - Query AdminState for node authorization
   - Handle AddNode/RevokeNode updates
   - Grace period for revocations (30s for in-flight packets)
   - Metrics (auth success/fail rates)

5. **Integration Tests** (`test/integration/handshake_test.go`)
   - Successful handshake between authorized nodes
   - Reject unauthorized NodeID
   - Reject revoked node
   - Reject invalid signature
   - Reject NodeID != SHA256(IdentityPub)

#### Dependencies
- Week 4: QUIC transport complete
- ✅ Phase 2: AdminState (complete)

#### Acceptance Criteria
- [ ] Handshake completes within 100ms (local network)
- [ ] Unauthorized nodes rejected before session creation
- [ ] Revoked nodes detected within 30s of RevokeNode update
- [ ] Session keys unique per node pair
- [ ] Integration tests: 8+ scenarios (success + failure cases)

---

### Week 6: Neighbor Session Management

#### Tasks (Engineer 1)
1. **Integrate Handshake with NeighborManager** (`internal/membership/neighbor_session.go`)
   - Handshake on new QUIC connection
   - Store session in NeighborManager
   - Associate session with SWIM state
   - Handle failed handshakes (retry with backoff)

2. **Implement Connection Lifecycle** (`internal/membership/lifecycle.go`)
   - Periodic keepalive (every 30s)
   - Idle connection timeout (60s)
   - Graceful shutdown (send Bye message)
   - Reconnect logic (exponential backoff: 1s, 2s, 4s, max 32s)

3. **Implement Neighbor Selection for Connections** (`internal/membership/selector.go`)
   - Select neighbors from ContactHints
   - Prioritize diversity (region, ASN)
   - Avoid recently failed neighbors (backoff list)
   - Limit outbound connections (max 8)

#### Tasks (Engineer 2)
4. **Fault Injection Tests** (`test/fault/neighbor_session_test.go`)
   - Simulate handshake timeout
   - Simulate revocation during active session
   - Simulate network partition (packet loss)
   - Simulate peer crash (abrupt disconnect)

#### Dependencies
- Week 5: Handshake complete
- Week 2: SWIM complete

#### Acceptance Criteria
- [ ] NeighborManager maintains 6-8 active sessions
- [ ] Failed handshakes retry with exponential backoff
- [ ] Revoked neighbors disconnected within 30s
- [ ] Graceful shutdown on exit (no dangling connections)
- [ ] Fault injection: 5+ failure scenarios handled correctly

---

### Phase 5 Validation & Testing

#### Unit Tests (cumulative)
- `test/unit/transport/quic_test.go` (20 tests)
- `test/unit/membership/handshake_test.go` (15 tests)
- `test/unit/membership/auth_test.go` (10 tests)

#### Integration Tests
- `test/integration/handshake_test.go` (8 scenarios)

#### Fault Injection Tests
- `test/fault/neighbor_session_test.go` (5 scenarios)

#### Acceptance Criteria
- [ ] All unit tests pass (45 tests)
- [ ] All integration tests pass (8 scenarios)
- [ ] All fault injection tests pass (5 scenarios)
- [ ] Code coverage ≥85% for transport and handshake packages
- [ ] No goroutine leaks (`runtime.NumGoroutine()` stable)
- [ ] QUIC connections handle 1000+ concurrent sessions

#### Risk Checkpoints
- **Risk:** Handshake timeout in high-latency networks
  - **Mitigation:** Adaptive timeout based on RTT, fallback to TCP
- **Risk:** Revocation propagation delay
  - **Mitigation:** P0 gossip for RevokeNode, 30s grace period
- **Risk:** Session key compromise
  - **Mitigation:** Periodic rotation, forward secrecy via HKDF

---

## PHASE 6: END-TO-END DATA PLANE (Weeks 7-9)

### Week 7: Flow Setup & Key Derivation

#### Tasks (Engineer 1)
1. **Implement FlowSetup Message** (`internal/dataplane/flow_setup.go`)
   - FlowSetup (FlowID, ExitNodeID, Dest, Mode, ClientEphPub, SigClient)
   - FlowSetupAck (FlowID, ExitEphPub, RecvWindowChunks, SigExit)
   - E2E DH key exchange (X25519)
   - HKDF derivation (E2EMaster = HKDF(DH_shared, "e2e-master", FlowID))

2. **Implement Flow State** (`internal/dataplane/flow_state.go`)
   - Flow struct (FlowID, ExitNodeID, E2EMaster, CK_up, CK_down)
   - Symmetric ratchet for per-chunk keys
   - Flow timeout (idle: 5 minutes, max: 24 hours)
   - Metrics (bytes sent/received, RTT)

3. **Implement Client Flow Initiator** (`internal/dataplane/client_flow.go`)
   - Select exit node (from AdminState)
   - Select paths (from PathCache - multipath)
   - Send FlowSetup via first hop
   - Wait for FlowSetupAck (timeout: 5s)
   - Handle setup failure (retry alternate exit)

#### Tasks (Engineer 2)
4. **Implement Exit Flow Responder** (`internal/dataplane/exit_flow.go`)
   - Receive FlowSetup (verify signature)
   - Check: Exit node matches (ExitNodeID == self.NodeID)
   - Generate ephemeral DH key
   - Derive E2EMaster (same as client)
   - Send FlowSetupAck
   - Open destination connection (TCP/UDP to Dest)

5. **Unit Tests** (`test/unit/dataplane/flow_setup_test.go`)
   - Key derivation consistency (client == exit)
   - FlowSetup serialization
   - Signature verification
   - E2E key rotation (ratchet)

#### Dependencies
- ✅ Phase 2: Multipath scheduler (complete)
- Week 6: Sessions complete

#### Acceptance Criteria
- [ ] FlowSetup roundtrip completes within 200ms (3-hop path)
- [ ] E2E keys match between client and exit
- [ ] Flow setup handles exit node failure (failover to alternate)
- [ ] Unit tests: 12+ tests covering key derivation and setup

---

### Week 8: Hop-by-Hop Routing & Relay Forwarding

#### Tasks (Engineer 1)
1. **Implement Hop Header** (`internal/dataplane/hop_header.go`)
   - HopHeader (LocalFlowID, PathID, ChunkSeq, TTL, Flags, NextHopToken, E2ELen)
   - Hop AEAD encryption (ChaCha20-Poly1305)
   - Hop key derivation (per-session key + HopIndex)
   - TTL decrement (initial: 8, decrement at each hop)

2. **Implement Onion Encryption** (`internal/dataplane/onion.go`)
   - Layer-by-layer encryption (client builds onion)
   - Path construction (HopList: [Relay1, Relay2, Exit])
   - Hop keys (derived from PathID + HopIndex)
   - NextHopToken (opaque 16-byte identifier for routing)

3. **Implement Chunk Structure** (`internal/dataplane/chunk.go`)
   - Chunk (HopHeaderCiphertext, E2ECiphertext)
   - Total overhead: 64 bytes hop header + 16 poly1305 tag
   - Replay protection (sliding window per flow)

#### Tasks (Engineer 2)
4. **Implement Relay Forwarding** (`internal/dataplane/relay.go`)
   - Receive chunk on session
   - Decrypt hop header (using session key)
   - Validate: TTL > 0, NextHopToken known
   - Decrement TTL
   - Forward to next hop (via NextHopToken → SessionID mapping)
   - Queue management (per-session RED queue)

5. **Implement Relay Queue** (`internal/dataplane/relay_queue.go`)
   - RED (Random Early Detection) with ECN marking
   - Queue limits (max: 1000 chunks per session)
   - Drop tail when full
   - ECN marking (mark 10% at 80% utilization)
   - Metrics (queue depth, drops, ECN marks)

#### Dependencies
- Week 7: FlowSetup complete

#### Acceptance Criteria
- [ ] Relay forwards chunks with <1ms processing delay
- [ ] TTL prevents loops (chunks dropped at TTL=0)
- [ ] Hop AEAD prevents tampering (modified chunks rejected)
- [ ] RED queue limits memory (max 10MB per relay)
- [ ] Unit tests: 15+ tests covering encryption, forwarding, queuing

---

### Week 9: Exit Reassembly & Destination I/O

#### Tasks (Engineer 1)
1. **Implement Exit Reassembly** (`internal/dataplane/exit_reassembly.go`)
   - Receive chunks from relays
   - Decrypt E2E payload (using CK_down)
   - Out-of-order reassembly (buffer, SACK)
   - Deliver in-order to destination socket
   - Flow control (receive window: 64 chunks = 80KB)

2. **Implement Destination I/O** (`internal/dataplane/destination_io.go`)
   - Open TCP/UDP connection to Dest
   - Write reassembled payloads
   - Read responses from destination
   - Chunk responses (encrypt with CK_up)
   - Send chunks back to client (via return paths)

3. **Implement ACK Generation** (`internal/dataplane/ack_gen.go`)
   - Periodic ACK (every 2 RTTs or 10 chunks)
   - Cumulative ACK + SACK ranges
   - ECN feedback (count of ECN-marked chunks)
   - Receive window advertisement

#### Tasks (Engineer 2)
4. **Integration Test: 3-Node Chain** (`test/integration/e2e_3node_test.go`)
   - Setup: Client → Relay → Exit
   - FlowSetup handshake
   - Send 100 chunks (128KB payload)
   - Verify: All chunks delivered in order
   - Measure: TTFB (Time To First Byte)
   - Measure: Throughput

5. **Integration Test: Multi-Path Flow** (`test/integration/e2e_multipath_test.go`)
   - Setup: Client with 2 paths to Exit
   - Send 1000 chunks (1.28MB payload)
   - Verify: Load balanced across paths
   - Simulate: Path failure (drop packets on Path1)
   - Verify: Fast failover to Path2 (<1s)

#### Dependencies
- Week 8: Relay forwarding complete

#### Acceptance Criteria
- [ ] 3-node chain delivers 100KB payload within 500ms (local network)
- [ ] Exit reassembles out-of-order chunks correctly
- [ ] ACK/SACK reduces retransmissions (retransmit rate <1%)
- [ ] Multi-path failover within 1 second
- [ ] Integration tests: 2 end-to-end scenarios pass

---

### Phase 6 Validation & Testing

#### Unit Tests (cumulative)
- `test/unit/dataplane/flow_setup_test.go` (12 tests)
- `test/unit/dataplane/onion_test.go` (10 tests)
- `test/unit/dataplane/relay_test.go` (15 tests)
- `test/unit/dataplane/reassembly_test.go` (10 tests)

#### Integration Tests
- `test/integration/e2e_3node_test.go` (1 scenario)
- `test/integration/e2e_multipath_test.go` (1 scenario)

#### Performance Tests
- Latency: TTFB <500ms for 3-hop path (local network)
- Throughput: >10 Mbps per flow (single path, local network)
- Scalability: 100 concurrent flows per exit node

#### Acceptance Criteria
- [ ] All unit tests pass (47 tests)
- [ ] All integration tests pass (2 scenarios)
- [ ] Performance benchmarks meet targets
- [ ] Code coverage ≥85% for dataplane package
- [ ] Zero packet corruption (checksums pass)

#### Risk Checkpoints
- **Risk:** Head-of-line blocking on reassembly
  - **Mitigation:** Bounded buffer, timeout for incomplete flows
- **Risk:** Relay DoS (flood with junk chunks)
  - **Mitigation:** Rate limiting per session, hop AEAD verification
- **Risk:** E2E key compromise
  - **Mitigation:** Perfect forward secrecy (ephemeral DH), ratcheting

---

## PHASE 7: OPERATIONAL TOOLING (Week 10)

### Week 10: Admin CLI, Metrics, Deployment

#### Tasks (Engineer 1)
1. **Implement Admin CLI** (`cmd/admin-tool/main.go`)
   - Command: `keygen` - Generate admin Ed25519 keypair
   - Command: `add-node` - Create AddNode update, sign, output JSON
   - Command: `revoke-node` - Create RevokeNode update
   - Command: `sign-batch` - Sign SUH batch (AdminBatch)
   - Command: `verify-update` - Verify AdminUpdate signature
   - Use Cobra for CLI framework

2. **Implement Metrics Exporter** (`internal/common/metrics.go`)
   - Prometheus integration (client_golang)
   - Metrics:
     - `meshx_neighbors_active` (gauge)
     - `meshx_flows_active` (gauge)
     - `meshx_chunks_sent_total` (counter)
     - `meshx_chunks_received_total` (counter)
     - `meshx_gossip_messages_sent_total` (counter, by priority)
     - `meshx_swim_failures_total` (counter)
   - HTTP endpoint: `/metrics` on port 9090

3. **Implement Structured Logging** (`internal/common/logger.go`)
   - Use zap (uber.org/zap)
   - Log levels: DEBUG, INFO, WARN, ERROR
   - Structured fields (NodeID, FlowID, SessionID)
   - Log rotation (100MB max per file, 10 files max)

#### Tasks (Engineer 2)
4. **Implement Configuration** (`internal/common/config.go`)
   - YAML config file (`meshx.yaml`)
   - Sections: `node`, `network`, `paths`, `admin`
   - Environment variable overrides
   - Use Viper for config loading

5. **Create Deployment Configs** (`.deployment/`)
   - Dockerfile (multi-stage build, alpine base)
   - Kubernetes manifests (StatefulSet, Service, ConfigMap)
   - Helm chart (optional, for easy deployment)
   - Docker Compose (for local testing)

#### Dependencies
- ✅ All previous phases (Phase 1-6 complete)

#### Acceptance Criteria
- [ ] Admin CLI generates valid updates (verified with `verify-update`)
- [ ] Metrics endpoint returns Prometheus format
- [ ] Logs structured in JSON (for log aggregation)
- [ ] Docker image builds successfully (<100MB)
- [ ] Kubernetes manifests deploy 3-node cluster locally

---

### Phase 7 Validation & Testing

#### Manual Testing
```bash
# Terminal 1: Generate admin key
./admin-tool keygen --output admin.key

# Terminal 2: Add relay node
./admin-tool add-node --key admin.key --node-id <relay1> --role relay --out add-relay1.json

# Terminal 3: Start relay
./relay --config relay1.yaml --admin-updates add-relay1.json

# Terminal 4: Start exit
./exit --config exit1.yaml --admin-updates add-exit1.json

# Terminal 5: Start client
./client --config client1.yaml --target example.com:80

# Verify:
- Metrics at http://localhost:9090/metrics
- Logs show handshake, FlowSetup, chunks forwarded
```

#### Acceptance Criteria
- [ ] 3-node chain successfully forwards HTTP request
- [ ] Metrics show active flows, chunk counters
- [ ] Logs trace packet flow through relays
- [ ] Admin CLI workflow (keygen → add-node → sign-batch) completes

---

## PHASE 8: PRODUCTION HARDENING (Weeks 11-12)

### Week 11: Fault Injection & Performance Tuning

#### Tasks (Engineer 1 & 2)
1. **Fault Injection Tests** (`test/fault/`)
   - Scenario: Network partition (split 10-node cluster into 2 groups)
   - Scenario: Packet loss (10%, 20%, 50% loss rates)
   - Scenario: High latency (100ms, 500ms added delay)
   - Scenario: Relay crash (kill relay mid-flow)
   - Scenario: Exit overload (saturate exit with 100 flows)
   - Measure: Recovery time, packet loss, failover latency

2. **Performance Benchmarks** (`test/bench/`)
   - Throughput: Single flow (target: >10 Mbps)
   - Latency: TTFB for 3-hop path (target: <500ms)
   - Scalability: Concurrent flows (target: 100 per exit)
   - Gossip overhead (target: <10 KB/s per neighbor)
   - CPU usage (target: <10% idle, <50% under load)

3. **Profiling & Optimization**
   - CPU profiling (`pprof` on hot paths)
   - Memory profiling (identify leaks)
   - Goroutine profiling (check for leaks)
   - Optimize: Chunk encryption (batch crypto operations)
   - Optimize: Gossip (dedup, compression)

#### Dependencies
- ✅ Phase 1-7 complete

#### Acceptance Criteria
- [ ] Partition recovers within 60s (anti-entropy)
- [ ] 20% packet loss: <5% retransmission overhead
- [ ] Relay crash: Failover to alternate path within 1s
- [ ] 100 concurrent flows: throughput >1 Gbps aggregate
- [ ] CPU usage <50% under 100-flow load

---

### Week 12: Security Audit & Rollout Plan

#### Tasks (Engineer 1)
1. **Security Review**
   - Code review: Crypto usage (key derivation, signing, AEAD)
   - Vulnerability scan: `gosec`, `golangci-lint --enable=gosec`
   - Dependency audit: `go mod verify`, check for CVEs
   - Threat model: Document attack vectors, mitigations

2. **Security Hardening**
   - Rate limiting: Per-session (1000 chunks/s)
   - Anti-DoS: Proof-of-work on FlowSetup (optional)
   - Replay protection: Tighten sliding window (256 chunks)
   - Revocation grace period: Reduce to 10s (from 30s)

#### Tasks (Engineer 2)
3. **Rollout Plan** (`docs/ROLLOUT.md`)
   - Phase 1: Deploy 3 seed nodes (diverse regions)
   - Phase 2: Deploy 10 relay nodes (gradual, monitor metrics)
   - Phase 3: Deploy 5 exit nodes (gradual, A/B test)
   - Phase 4: Onboard clients (invite-only, rate limited)
   - Rollback: Keep old version running, feature flag for new features

4. **Monitoring & Alerting** (`docs/MONITORING.md`)
   - Grafana dashboards (neighbor count, flow count, throughput)
   - Alerts: Neighbor count <3, SWIM failure rate >10%, CPU >80%
   - Runbook: Incident response (partition, crash, overload)

#### Dependencies
- Week 11: Fault injection complete

#### Acceptance Criteria
- [ ] Security scan: 0 high-severity issues
- [ ] Rollout plan approved by team
- [ ] Monitoring dashboards deployed
- [ ] Runbook tested (simulate incident, follow steps)

---

### Phase 8 Validation & Testing

#### Fault Injection Tests (cumulative)
- `test/fault/partition_test.go` (1 scenario)
- `test/fault/packet_loss_test.go` (3 scenarios: 10%, 20%, 50%)
- `test/fault/latency_test.go` (2 scenarios: 100ms, 500ms)
- `test/fault/relay_crash_test.go` (1 scenario)
- `test/fault/exit_overload_test.go` (1 scenario)

#### Performance Benchmarks
- Throughput: >10 Mbps single flow
- Latency: <500ms TTFB (3-hop)
- Scalability: 100 concurrent flows per exit
- CPU: <50% under load

#### Security Checks
- [ ] `gosec` scan passes (0 high-severity)
- [ ] All dependencies up-to-date (no CVEs)
- [ ] Threat model documented
- [ ] Rollout plan reviewed

---

## DEPENDENCIES & ORDERING

### Sequential Dependencies (must be in order)
1. **Phase 4 → Phase 5**: Neighbor management required for sessions
2. **Phase 5 → Phase 6**: Sessions required for data plane
3. **Phase 6 → Phase 7**: Working data plane required for end-to-end testing

### Parallel Work Opportunities
- **Phase 4 Week 1-2**: Engineer 1 on NeighborManager, Engineer 2 on unit tests
- **Phase 5 Week 4-5**: Engineer 1 on QUIC, Engineer 2 on TLS certs
- **Phase 6 Week 7-8**: Engineer 1 on client, Engineer 2 on exit
- **Phase 8 Week 11**: Both engineers on fault injection (divide scenarios)

### Critical Path (longest sequential chain)
Week 1 (Neighbor) → Week 2 (SWIM) → Week 3 (Gossip) → Week 4 (QUIC) → Week 5 (Handshake) → Week 6 (Sessions) → Week 7 (FlowSetup) → Week 8 (Relay) → Week 9 (Exit) → Week 10 (Tooling) → Week 11 (Perf) → Week 12 (Security)

**Total Critical Path: 12 weeks**

---

## TESTING STRATEGY

### Unit Tests (per-package)
- Coverage target: ≥85%
- Run on every commit (CI/CD)
- Focus: Crypto, serialization, state machines
- Tools: `go test`, `testify/assert`, `testify/require`

### Integration Tests (multi-component)
- Focus: End-to-end workflows (handshake, flow setup, data transfer)
- Environment: Local Docker Compose (3-5 nodes)
- Tools: `docker-compose`, custom test harness

### Fault Injection Tests (chaos)
- Focus: Failure scenarios (partition, crash, overload)
- Environment: Kubernetes with Chaos Mesh
- Tools: `kubectl`, Chaos Mesh CRDs

### Performance Tests (load)
- Focus: Throughput, latency, scalability
- Environment: Dedicated test cluster (10 nodes)
- Tools: `go test -bench`, custom load generator

### Security Tests (adversarial)
- Focus: Crypto, authorization, DoS resistance
- Tools: `gosec`, `golangci-lint`, manual code review

---

## RISK & MITIGATION CHECKPOINTS

### Week 3 Checkpoint: Gossip Overhead
- **Risk:** Gossip consumes >50 KB/s per neighbor
- **Mitigation:** Implement compression (gzip), increase fanout interval
- **Go/No-Go:** If overhead >100 KB/s, redesign fanout strategy

### Week 6 Checkpoint: Handshake Latency
- **Risk:** Handshake >500ms in high-latency networks
- **Mitigation:** Adaptive timeouts, pre-establish connections
- **Go/No-Go:** If >1s consistently, consider fallback to TCP

### Week 9 Checkpoint: E2E Throughput
- **Risk:** Throughput <5 Mbps (below target)
- **Mitigation:** Profile bottlenecks, optimize crypto (AES-NI), batch processing
- **Go/No-Go:** If <1 Mbps, re-evaluate chunking strategy

### Week 11 Checkpoint: Fault Recovery
- **Risk:** Partition recovery >5 minutes
- **Mitigation:** Increase anti-entropy frequency, reduce SUH batch size
- **Go/No-Go:** If >10 minutes, escalate to architectural review

### Week 12 Checkpoint: Security Audit
- **Risk:** High-severity vulnerabilities found
- **Mitigation:** Fix immediately, delay rollout if needed
- **Go/No-Go:** If unfixable, delay production launch

---

## DEPLOYMENT & ROLLOUT PLAN

### Pre-Deployment Checklist
- [ ] All Phase 1-8 tests pass (unit, integration, fault, performance)
- [ ] Security audit complete (0 high-severity issues)
- [ ] Monitoring dashboards deployed and tested
- [ ] Runbook documented and reviewed
- [ ] Rollback plan tested (feature flags, version rollback)

### Rollout Phases

#### Phase 1: Seed Nodes (Week 13, Day 1-2)
- Deploy 3 seed nodes (diverse regions: US-East, EU-West, Asia-Pacific)
- Verify: Nodes bootstrap, form mesh, gossip admin updates
- Metrics: Neighbor count = 2 (each seed connects to 2 others)

#### Phase 2: Relay Nodes (Week 13, Day 3-7)
- Deploy 10 relay nodes (gradual: 2 per day)
- Verify: Relays connect to seeds, join gossip network
- Metrics: Neighbor count = 6-8, SWIM failures <1%

#### Phase 3: Exit Nodes (Week 14, Day 1-5)
- Deploy 5 exit nodes (gradual: 1 per day)
- Verify: Exits reachable via paths, handle flows
- Metrics: Flow setup success rate >95%

#### Phase 4: Client Onboarding (Week 14, Day 6-7)
- Invite-only: 10 beta testers
- Rate limit: 10 flows per client
- Monitor: TTFB, throughput, error rates

### Backward Compatibility
- AdminUpdate versioning (Proto field = 1)
- QUIC ALPN negotiation ("meshx/1")
- Feature flags for new gossip messages

### Rollback Plan
- Keep v1 nodes running during v2 rollout
- Feature flag: Disable multipath (fallback to single path)
- Version rollback: Redeploy previous Docker image

---

## FINAL READINESS CHECKLIST

### Code Quality
- [ ] All unit tests pass (≥200 tests)
- [ ] All integration tests pass (≥20 scenarios)
- [ ] All fault injection tests pass (≥8 scenarios)
- [ ] Code coverage ≥85% across all packages
- [ ] Zero data races (`go test -race` clean)
- [ ] Zero goroutine leaks (profiling confirms)

### Performance
- [ ] Throughput ≥10 Mbps per flow
- [ ] Latency <500ms TTFB (3-hop path)
- [ ] Scalability: 100 concurrent flows per exit
- [ ] CPU usage <50% under load
- [ ] Memory usage <500MB per node

### Security
- [ ] Security scan passes (`gosec`, `golangci-lint`)
- [ ] All dependencies up-to-date (no CVEs)
- [ ] Threat model documented
- [ ] Crypto review complete (key derivation, signing, AEAD)

### Operations
- [ ] Admin CLI functional (keygen, add-node, sign-batch)
- [ ] Metrics endpoint deployed (`/metrics`)
- [ ] Logs structured (JSON, zap)
- [ ] Monitoring dashboards deployed (Grafana)
- [ ] Alerts configured (neighbor count, failures, CPU)
- [ ] Runbook documented and tested

### Deployment
- [ ] Docker image builds (<100MB)
- [ ] Kubernetes manifests deploy successfully
- [ ] 3-node local cluster tested (Docker Compose)
- [ ] Rollout plan approved
- [ ] Rollback plan tested

### Documentation
- [ ] Architecture diagrams (control plane, data plane)
- [ ] API documentation (admin updates, messages)
- [ ] Configuration reference (`meshx.yaml`)
- [ ] Deployment guide (Kubernetes, Docker)
- [ ] Troubleshooting guide (common issues, solutions)

---

## RESOURCE ALLOCATION

### 1 Engineer (12 weeks)
- Critical path only (sequential)
- Week 1-3: Membership & Gossip
- Week 4-6: Transport & Auth
- Week 7-9: Data Plane
- Week 10: Tooling
- Week 11-12: Hardening
- **Risk:** No parallelization, longer timeline if blockers occur

### 2 Engineers (8 weeks with parallelization)
- Engineer 1: Critical path (Neighbor → QUIC → FlowSetup → Relay)
- Engineer 2: Tests, auxiliary features (Claims, TLS, Exit)
- Week 1-3: Membership & Gossip (parallel)
- Week 4-6: Transport & Auth (parallel)
- Week 7-8: Data Plane (parallel on client/exit)
- Week 9: Integration testing (both)
- Week 10: Hardening (both)

### 3 Engineers (6-7 weeks aggressive)
- Engineer 1: Membership & Gossip
- Engineer 2: Transport & Data Plane
- Engineer 3: Testing, tooling, security
- Week 1-2: Membership (E1) + QUIC (E2) + Test infrastructure (E3)
- Week 3-4: Gossip (E1) + Handshake (E2) + Integration tests (E3)
- Week 5-6: Data plane (E1+E2) + Fault injection (E3)
- Week 7: Hardening (all)

**Recommendation:** 2 engineers for balanced risk/speed (8 weeks)

---

## CONCLUSION

This roadmap provides a concrete, execution-ready plan to take MESHX from tested foundation to production-ready overlay network in 8-12 weeks. Key deliverables:

- **Week 4:** First working 3-node chain
- **Week 8:** Multi-path flows with failover
- **Week 12:** Production deployment with monitoring

Success criteria:
- All tests pass (unit, integration, fault, performance)
- Security audit clean
- Performance targets met (10 Mbps, <500ms TTFB)
- Operational readiness (metrics, logs, runbooks)

Next immediate action: Begin Phase 4 Week 1 (NeighborManager implementation).
