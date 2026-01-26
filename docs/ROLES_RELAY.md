# MESHX Relay Operator Specification

**Role**: RELAY
**Version**: 1.0 (Gen 1)
**Date**: 2026-01-26
**Status**: Phase Y - Operator Readiness

---

## ROLE DEFINITION

**Relay** is a forwarding node that forms the **network backbone**. Relays forward chunks between Clients and Exits but cannot read flow content (E2E encrypted).

**Primary Responsibilities**:
- Forward chunks for any authorized node
- Maintain gossip connectivity (hub role)
- Participate in SWIM liveness detection
- Provide path discovery endpoints
- Enforce resource limits (bounded queues)

**Trust Requirement**:
- Relay must possess valid admin-signed AddNode update
- Relay identity (NodeID) must not be revoked
- **NOT trusted for flow content** (E2E encrypted)
- **Trusted for availability** (uptime expectations)

---

## HARDWARE REQUIREMENTS

### Minimum Specifications

**CPU**:
- 2 cores @ 2 GHz
- Architecture: x86_64, ARM64

**Memory**:
- 2 GB RAM minimum
- 4 GB RAM recommended

**Storage**:
- 500 MB for binaries and config
- 100 MB for state (gossip history, routing tables)

**Network**:
- **Symmetric bandwidth**: 10 Mbps minimum, 100+ Mbps recommended
- **Inbound AND outbound connectivity required**
- Low latency preferred (<50ms to peers)

### Recommended Specifications

**CPU**: 4+ cores @ 3+ GHz
**Memory**: 8 GB RAM
**Storage**: 5 GB SSD
**Network**: 1 Gbps symmetrical

**Why These Requirements**:
- Relays forward traffic for MANY nodes (CPU/bandwidth intensive)
- Gossip hub role (maintains many neighbor sessions)
- Path discovery (responds to random walk queries)
- Memory for session state (~1KB per session × 1000 sessions)

---

## NETWORK REQUIREMENTS

### Connectivity (CRITICAL)

**MUST HAVE**:
- **Public IP address** (or port-forwarded NAT)
- **Inbound UDP connectivity** on configured port (default 443)
- **Outbound UDP connectivity** (firewall allows QUIC)
- **Stable endpoint** (IP changes require claims update + gossip propagation)

**WHY PUBLIC IP**:
- Relays are discovery targets (Clients find via claims)
- Seed role capability (bootstrap new nodes)
- Gossip hub (must accept incoming sessions)

**If Behind NAT**:
- Port forwarding REQUIRED (UDP port 443 → Relay)
- Static external IP preferred
- Dynamic DNS acceptable (but adds latency to discovery)

### Bandwidth Expectations

**Control Plane** (gossip, probes, anti-entropy):
- Idle: ~100-500 KB/s
- Partition heal: ~5-10 MB/s (spike, temporary)

**Data Plane** (forwarding chunks):
- Variable: 1-100+ MB/s (depends on utilization)
- Overhead: ~10% (hop headers, retransmits)

**Total Estimate**:
- Light load (<10 flows): ~1-5 MB/s
- Medium load (<100 flows): ~10-50 MB/s
- Heavy load (<1000 flows): ~100+ MB/s

**Capacity Planning**:
- Provision 2x expected peak (headroom for spikes)
- Monitor bandwidth saturation (alert at 80%)

### Latency Expectations

**Preferred**: <50ms RTT to other Relays
**Acceptable**: <200ms RTT
**Degraded**: >200ms RTT (affects path selection)

**Why Latency Matters**:
- Multipath scheduler prefers low-latency paths
- High RTT Relays are deprioritized (but still functional)
- Gossip propagation slows with high latency

---

## OPERATIONAL EXPECTATIONS

### Uptime (CRITICAL)

**Target**: 99.5%+ uptime (≤3.6 hours downtime/month)

**Why Strict**:
- Relays are network backbone (downtime affects many users)
- Path failures trigger multipath rerouting (disruptive)
- Gossip hub role (downtime delays convergence)

**Planned Downtime**:
- Announce via claims (EndpointUnavailable, future)
- Schedule during off-peak hours
- Keep <1 hour (minimize impact)

**Unplanned Downtime**:
- Tolerated (SWIM detects failure within ~3 probe intervals)
- Neighbors reroute automatically
- Rejoin via anti-entropy upon restart

### Resource Usage

**CPU**:
- Idle: ~5-10% (gossip, probes)
- Active forwarding: ~20-60% (depends on flow count)
- Spike during partition heal: ~80% (anti-entropy sync)

**Memory**:
- Base: ~500 MB (binary, gossip history)
- Per session: ~1 KB (neighbor metadata)
- Per flow: ~10 KB (routing state)
- Example: 1000 flows = ~500 MB + 1 MB + 10 MB = ~512 MB

**Disk**:
- Minimal writes (gossip state cached in memory)
- Periodic snapshots (optional, for fast restart)

### Session Management

**Neighbor Degree**:
- Target: 10-20 neighbors
- Maximum: 1000 concurrent sessions (configurable)

**Why Degree Matters**:
- Too low (<5): Single point of failure, gossip delays
- Too high (>50): Bandwidth overhead, probe spam
- Sweet spot: 10-20 (balanced redundancy and efficiency)

**Session Limits**:
- Total sessions: 1000 (Invariant 2: BOUNDED_RESOURCES)
- Per-IP limit: 10 (prevent single-source abuse)

---

## FAILURE TOLERANCE

### Internet Disconnections

**Impact**: Severe (Relay unavailable to network)

**Behavior**:
- All neighbors mark Relay as FAILED (SWIM)
- Active flows reroute to other Relays (multipath failover)
- Gossip halts (no connectivity)

**Recovery**:
- Upon reconnect: rejoin via anti-entropy
- Neighbors re-establish sessions
- Flows gradually return (path rediscovery)

**Recovery Time**: 1-5 minutes (depends on neighbor count, gossip propagation)

### Partial Connectivity Loss

**Scenario**: Some peers unreachable, others reachable

**Behavior**:
- SWIM marks unreachable as FAILED
- Gossip continues via reachable neighbors
- Becomes STALE if partition isolates from admin updates

**Recovery**: Automatic upon partition heal

### High Packet Loss

**Impact**: Moderate (forwarding degrades but functional)

**Behavior**:
- Increased retransmits (bandwidth overhead)
- Path schedulers deprioritize this Relay (score drops)
- Flows still work (slower, more latency)

**Threshold**:
- <5%: Minimal impact
- 5-15%: Noticeable degradation
- >15%: Severe, Relay avoided by path selection

**Mitigation**: Fix network issues (ISP, hardware, routing)

### Overload (Too Many Flows)

**Behavior**:
- Queue limits enforce backpressure (Invariant 2)
- Gossip queue: 10,000 max (drops at limit)
- Retry queue: 1,000 max
- Flows throttled (chunk drops, retransmits)

**Prevention**:
- Monitor queue occupancy (alert at 80%)
- Scale horizontally (deploy more Relays)
- Enforce per-flow rate limits (future)

---

## SECURITY RESPONSIBILITIES

### Forwarding Integrity

**MUST**:
- Forward all chunks faithfully (no tampering)
- Enforce TTL decrement (prevent loops)
- Validate hop header AEAD (detect tampering)
- Drop invalid chunks (log violations)

**MUST NOT**:
- Read E2E payload (cryptographically impossible)
- Inject chunks (signature verification prevents)
- Selectively drop chunks (becomes unreliable, deprioritized)

**Enforcement**:
- Hop header AEAD prevents tampering
- TTL prevents infinite loops
- Invariant 5 (CONTROL_PLANE_PRIORITY) prevents P0 drops

### Abuse Resistance

**Threats**:
- Chunk spam (resource exhaustion)
- Gossip spam (control plane DoS)
- Session flooding (connection exhaustion)

**Mitigations**:
- Rate limits (Invariant 3: NO_RETRY_STORM)
- Queue limits (Invariant 2: BOUNDED_RESOURCES)
- Per-IP session limits (10 sessions/IP)
- P0 priority (control plane always wins)

**Not Mitigated** (future work):
- Application-layer DDoS (all Relays overwhelmed)
- Sybil attacks (many malicious nodes)

### Key Management

**MUST**:
- Securely store identity private key
- Never share private key
- Backup key (loss = re-authorization needed)

**MUST NOT**:
- Reuse key across Relays (undefined behavior)
- Store key in plaintext
- Run Relay on compromised host

**Best Practices**:
- Encrypted filesystem (LUKS, FileVault)
- Hardware security module (optional)
- Key rotation (future, requires admin re-authorization)

---

## CONFIGURATION

### Required Settings

**Identity**:
```yaml
identity:
  private_key_path: /etc/meshx/relay_identity.key
```

**Admin**:
```yaml
admin:
  public_key: <hex>
  add_node_update: /etc/meshx/add_node.json
```

**Network**:
```yaml
network:
  listen_addr: 0.0.0.0:443     # Public-facing QUIC port
  advertise_addr: <public-ip>:443  # Advertised in claims
  max_sessions: 1000
```

**Bootstrap**:
```yaml
bootstrap:
  seeds:
    - relay1.example.com:443  # Other Relays (for joining)
    - relay2.example.com:443
    - relay3.example.com:443
```

### Recommended Settings

**Forwarding**:
```yaml
forwarding:
  max_ttl: 16                 # Max hop count
  chunk_buffer_size: 10000    # Pending chunks
  forward_queue_workers: 4    # Parallel forwarders
```

**Gossip**:
```yaml
gossip:
  fanout: 6                   # Peers per broadcast
  p0_burst_duration: 30s      # Admin update burst
  queue_limit: 10000
```

**Probes**:
```yaml
probes:
  health_interval: 12s        # Neighbor liveness
  path_interval: 45s          # Path quality
```

**Logging**:
```yaml
logging:
  level: info
  output: /var/log/meshx-relay.log
  sample_data_plane: 0.01     # Log 1% of chunks (avoid spam)
```

---

## OPERATIONAL BEST PRACTICES

### DO

- ✓ Run on dedicated hardware (not shared hosting)
- ✓ Monitor uptime (alert on downtime)
- ✓ Monitor bandwidth (alert at 80% saturation)
- ✓ Keep software updated (security patches)
- ✓ Backup identity key (secure offsite storage)
- ✓ Use static IP or reliable dynamic DNS
- ✓ Configure firewall (allow UDP 443 inbound)
- ✓ Set up monitoring (Prometheus + Grafana recommended)

### DO NOT

- ✗ Run on residential ISP (uptime/bandwidth unreliable)
- ✗ Share host with untrusted processes (key compromise risk)
- ✗ Ignore high load warnings (capacity planning needed)
- ✗ Drop P0 messages (Invariant 5 violation, ejection risk)
- ✗ Modify forwarding logic (breaks compatibility)

### Monitoring

**Critical Metrics**:
- `meshx_neighbor_count` - Should be 10-20
- `meshx_uptime_seconds` - Should trend upward
- `meshx_queue_depth{queue="gossip"}` - Should be <8000 (80% of 10k)
- `meshx_forwarding_chunks_total` - Indicates load
- `meshx_invariant_violations_total` - **MUST be 0**

**Alerts**:
- **CRITICAL**: Invariant violations >0 (investigate immediately)
- **CRITICAL**: Queue depth >9000 (90%, near limit)
- **WARNING**: Neighbor count <5 (connectivity risk)
- **WARNING**: Bandwidth >80% saturated (scale needed)

### Capacity Planning

**When to Scale**:
- Queue depth regularly >70%
- CPU consistently >70%
- Bandwidth saturated >6 hours/day

**How to Scale**:
- Deploy additional Relays (horizontal scaling)
- Announce new Relays via admin AddNode updates
- Clients discover via claims + gossip

**Why Not Vertical Scaling**:
- Relay is single-threaded per flow (CPU scaling limited)
- Memory footprint is small (8GB is plenty)
- Bandwidth is the bottleneck (multiple Relays better)

---

## FAILURE SCENARIOS

### Scenario: Relay Crashes

**Impact**: Moderate (automatic recovery)

**Behavior**:
- Neighbors detect via SWIM (SUSPECTED → FAILED)
- Flows reroute to other Relays (multipath failover)
- Gossip continues via other hubs

**Recovery**:
- Restart automatically (systemd, supervisord)
- Rejoin via anti-entropy
- Neighbors reconnect

**Mitigation**:
- Use process supervisor (auto-restart)
- Log crashes (diagnose root cause)

### Scenario: Network Partition

**Impact**: Severe (split network)

**Behavior**:
- Partitioned Relays become STALE/TOO_STALE
- Each side continues operating independently
- Upon heal: gossip reconciliation merges state

**Recovery**: Automatic (gossip anti-entropy)

**Duration**:
- Hours: STALE (functional)
- Days: TOO_STALE (degraded)

### Scenario: Admin Key Rotates

**Impact**: High (requires update propagation)

**Behavior**:
- Admin issues AdminKeyRotation update (P0 priority)
- Relays receive update, validate old key signs new key
- Switch to new key for future verifications

**If Relay Misses Update**:
- Rejects new updates (signature mismatch)
- Becomes TOO_STALE
- Must receive update via anti-entropy

**Mitigation**:
- P0 burst ensures fast propagation
- Anti-entropy fills gaps

### Scenario: DDoS Attack

**Impact**: Variable (depends on scale)

**Behavior**:
- Rate limits enforce backpressure (Invariant 3)
- Queue limits prevent memory exhaustion (Invariant 2)
- P0 priority protects control plane (Invariant 5)

**If Overwhelmed**:
- Data plane degrades (chunk drops)
- Control plane continues (P0 priority)
- Gossip may delay (but eventually succeeds)

**Mitigation**:
- Deploy more Relays (distribute load)
- Rate limiting at network edge (future)
- Geographic distribution (reduce single-point impact)

---

## LEGAL & POLICY CONSIDERATIONS

### Content Visibility

**What Relay Can See**:
- Source NodeID (Client or upstream Relay)
- Destination NodeID (Exit or downstream Relay)
- Flow metadata (FlowID, chunk count, timing)
- Chunk size (encrypted payload length)

**What Relay CANNOT See**:
- E2E payload content (encrypted Client ↔ Exit)
- Destination IP/hostname (only Exit knows)
- Application protocol (HTTP, SSH, etc.)

**Legal Implications**:
- Relay is a **conduit**, not content provider
- Safe Harbor / DMCA 512(a) may apply (jurisdiction-dependent)
- Cannot be held liable for encrypted content

### Abuse Handling

**Relay Responsibilities**:
- Forward faithfully (no censorship)
- Enforce technical limits (rate, queue)
- Log violations (for debugging, not content)

**Relay NOT Responsible For**:
- Content filtering (can't read E2E encrypted)
- Abuse detection (no visibility into payload)
- Takedown requests (forward to Exit operator)

**If Receiving Legal Complaints**:
- Relay cannot decrypt or inspect content
- Refer complaints to Exit operator (if identifiable)
- Optionally: notify admin of abuse patterns (via claims)

### Data Retention

**What Relay MUST Store**:
- Own identity key (operational necessity)
- Admin AddNode update (authorization proof)
- Gossip state (for anti-entropy)

**What Relay MUST NOT Store**:
- Flow content (impossible, E2E encrypted)
- User identities (only NodeIDs, which are pseudonymous)
- Long-term traffic logs (privacy risk, not needed)

**Recommended Retention**:
- Logs: 7 days (debugging, then delete)
- Metrics: 30 days (aggregated, no per-flow details)
- Gossip state: Indefinite (bounded to MaxEpoch)

---

## PHASE Z EXPECTATIONS

When MESHX enters production (Phase Z):

**Relay Operator Commits**:
- 99.5%+ uptime (≤3.6 hours downtime/month)
- Advertised bandwidth capacity (honor claims)
- Timely software updates (security patches)
- Monitoring and alerting (proactive issues)

**Admin Commits**:
- Timely revocation of malicious Relays
- Admin key availability (for updates)
- Seed list maintenance (bootstrap availability)

**Network Commits**:
- ≥10 Relays geographically distributed (redundancy)
- ≥3 Relays as seeds (bootstrap diversity)
- Exits available (traffic egress)

**If Relay Fails to Meet Expectations**:
- Path selection deprioritizes (low score)
- Neighbors reduce sessions (reputation, future)
- Admin may revoke (if malicious or persistently unreliable)

---

## SUPPORT & DOCUMENTATION

**Operator Runbook**: `docs/OPERATOR_RUNBOOK.md`
**Diagnostic CLI**: `meshx-diag --help`
**Monitoring Setup**: `docs/PHASE_X_INTEGRATION.md`
**Validation Evidence**: `docs/VALIDATION.md`

**Deployment**:
- Docker: `deployments/relay/Dockerfile`
- Kubernetes: `deployments/relay/k8s/`
- Systemd: `deployments/relay/meshx-relay.service`

**Contact**:
- Issues: GitHub repository
- Security: [security contact TBD]
- Operator community: [community channel TBD]

---

**END OF RELAY OPERATOR SPECIFICATION**

This document defines the expectations, responsibilities, and limitations
for MESHX Relay operators in Generation 1.

**Critical takeaway**: Relay is the network backbone. Uptime, bandwidth,
and faithful forwarding are essential. Operators must understand the role's
importance and commit to reliability.
