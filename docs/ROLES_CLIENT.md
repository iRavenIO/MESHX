# MESHX Client Operator Specification

**Role**: CLIENT
**Version**: 1.0 (Gen 1)
**Date**: 2026-01-26
**Status**: Phase Y - Operator Readiness

---

## ROLE DEFINITION

**Client** is an end-user node that **initiates flows** to access internet resources via Exit nodes. Clients do NOT forward traffic for others.

**Primary Responsibilities**:
- Maintain connectivity to Relay nodes
- Discover paths to Exit nodes
- Initiate and maintain flows
- Perform multipath scheduling
- Handle congestion control

**Trust Requirement**:
- Client must possess a valid admin-signed AddNode update
- Client identity (NodeID) must not be revoked

---

## HARDWARE REQUIREMENTS

### Minimum Specifications

**CPU**:
- 1 core @ 1 GHz
- Architecture: x86_64, ARM64, or equivalent

**Memory**:
- 256 MB RAM minimum
- 512 MB RAM recommended for heavy usage

**Storage**:
- 100 MB for binaries and config
- 10 MB for state (gossip history, path cache)

**Network**:
- Outbound connectivity required (inbound optional)
- Bandwidth: 1 Mbps minimum, 10+ Mbps recommended
- Latency: Any (system adapts)

### Recommended Specifications

**CPU**: 2+ cores @ 2+ GHz
**Memory**: 1 GB RAM
**Storage**: 500 MB
**Network**: 50+ Mbps symmetrical

**Why These Requirements**:
- Clients do NOT forward traffic (minimal overhead)
- State is small (only own flows + neighbor metadata)
- CPU mostly idle except during active flows

---

## NETWORK REQUIREMENTS

### Connectivity

**MUST HAVE**:
- Outbound internet access
- Ability to establish QUIC connections (UDP port 443 or configured)
- DNS resolution

**OPTIONAL**:
- Inbound connectivity (improves gossip, not required)
- Public IP (NAT is fine, QUIC handles traversal)
- IPv6 (system works on IPv4-only)

### NAT Expectations

**Supported NAT Types**:
- ✓ Full Cone NAT
- ✓ Restricted Cone NAT
- ✓ Port-Restricted Cone NAT
- ⚠ Symmetric NAT (may require relay assistance)

**Why NAT is OK**:
- QUIC has built-in NAT traversal
- Clients initiate connections (outbound works)
- Claims system propagates endpoint changes

**If Behind Symmetric NAT**:
- Connectivity may be limited to outbound-only
- Gossip still works (can receive via established sessions)
- Flows still work (Client → Exit is outbound)

### Firewall Expectations

**Outbound** (required):
- UDP port 443 (or configured QUIC port)
- DNS port 53 (UDP/TCP)

**Inbound** (optional):
- UDP port 443 (improves gossip reachability)

**No Special Rules Needed**:
- No port forwarding required
- No DMZ placement required
- Standard home router is fine

---

## OPERATIONAL EXPECTATIONS

### Uptime

**No Strict Requirement**:
- Clients can be online/offline at will
- No penalty for downtime
- State is preserved locally (gossip history, path cache)

**Recommended**:
- Stay online during active flows (avoid interruptions)
- Reconnect within hours (to avoid staleness)

**What Happens if Offline**:
- Neighbors mark as SUSPECTED → FAILED (SWIM)
- Gossip catches up upon reconnect (anti-entropy)
- Path cache may be stale (rediscovery needed)

### Bandwidth Consumption

**Control Plane** (gossip, probes):
- ~10-50 KB/s average
- Spikes during partition heal (~1 MB/s briefly)

**Data Plane** (active flows):
- Variable (depends on user activity)
- Multipath overhead: ~10-20% (redundant chunks, headers)

**Total Estimate**:
- Idle: ~50 KB/s (control plane only)
- Light use (browsing): ~100 KB/s - 1 MB/s
- Heavy use (streaming): ~5-10 MB/s

**Why This Matters**:
- Metered connections (mobile) should be aware
- Home broadband: negligible overhead

### CPU Usage

**Idle**: <1% (gossip heartbeat, SWIM probes)
**Active Flows**: 5-20% per flow (encryption, multipath scheduling)

**Why Low**:
- Most time spent waiting for network
- Encryption is fast (ChaCha20-Poly1305)
- No forwarding overhead (Client doesn't relay)

---

## FAILURE TOLERANCE

### Internet Disconnections

**Behavior**:
- Active flows fail immediately (no connection)
- Neighbors mark Client as SUSPECTED → FAILED
- Upon reconnect: gossip anti-entropy fills gaps
- Path rediscovery occurs automatically

**Recovery Time**:
- Gossip resync: 30-90 seconds (depends on staleness)
- Path discovery: 10-30 seconds (random walks)
- Flow re-establishment: Immediate (user-initiated)

**User Impact**:
- Flows are NOT automatically resumed
- User must retry connections
- No data loss (flows are stateless per-request)

### Partition from Network

**Scenario**: Client can connect to internet but not MESHX relays

**Behavior**:
- Becomes TOO_STALE after MaxEpoch falls >500 behind
- Blocks new flows (safety: can't trust stale state)
- Existing flows continue (until timeout)

**Recovery**:
- Reconnect to ANY relay
- Gossip resync brings MaxEpoch current
- Automatically returns to FRESH state

**Duration Tolerance**:
- Hours: STALE (warning, flows still allowed)
- Days: TOO_STALE (blocks new flows)

### Path Failures

**Scenario**: Primary path to Exit fails

**Behavior**:
- Multipath scheduler detects failure (missing ACKs)
- Switches to secondary path immediately
- No user-visible disruption (transparent failover)

**If All Paths Fail**:
- Flow times out (retransmit limit exceeded)
- User sees connection error
- Must retry manually

**Mitigation**:
- Keep ≥2 paths per Exit (redundancy)
- Path probing detects failures proactively

---

## SECURITY RESPONSIBILITIES

### Key Management

**MUST**:
- Securely store identity private key (Ed25519)
- Never share private key
- Backup key (loss = identity loss)

**MUST NOT**:
- Use same key on multiple devices (identity bound to key)
- Store key in plaintext
- Share key with anyone (including operators)

**Best Practices**:
- OS keychain (macOS Keychain, Windows Credential Manager)
- Encrypted filesystem
- Hardware security module (optional, advanced)

### Authorization

**MUST**:
- Possess valid admin AddNode update for own NodeID
- Not be revoked (check regularly)

**MUST NOT**:
- Attempt to impersonate other nodes (signature verification prevents this)
- Forge admin updates (cryptographically impossible)

**What Happens if Revoked**:
- All neighbors close sessions immediately
- Cannot establish new sessions
- Must contact admin for re-authorization (new key required)

### Traffic Privacy

**Client Understands**:
- Flows are E2E encrypted (Exit cannot read)
- Relays see flow metadata (source, dest, size, timing)
- Exit sees plaintext egress traffic (DNS, IP)
- NOT an anonymity network (NodeID pseudonymous, not anonymous)

**If Privacy Required**:
- Combine with Tor or VPN (not mutually exclusive)
- Use Exit in trusted jurisdiction
- Rotate Exit nodes frequently

---

## CONFIGURATION

### Required Settings

**Identity**:
```yaml
identity:
  private_key_path: /path/to/identity.key  # Ed25519 private key
```

**Admin**:
```yaml
admin:
  public_key: <hex>  # Admin's Ed25519 public key for signature verification
  add_node_update: /path/to/add_node.json  # Your AddNode update
```

**Bootstrap**:
```yaml
bootstrap:
  seeds:
    - relay1.example.com:443
    - relay2.example.com:443
    - relay3.example.com:443  # Minimum 3 for diversity
```

### Optional Settings

**Network**:
```yaml
network:
  listen_addr: 0.0.0.0:443  # QUIC listen (optional if NAT/firewall)
  max_sessions: 100         # Neighbor limit
```

**Multipath**:
```yaml
multipath:
  max_paths_per_exit: 3    # Redundancy level
  probe_interval: 45s      # Path health checks
```

**Logging**:
```yaml
logging:
  level: info  # debug, info, warn, error
  output: /var/log/meshx-client.log
```

---

## OPERATIONAL BEST PRACTICES

### DO

- ✓ Keep identity key backed up (secure location)
- ✓ Monitor for revocation (check periodically)
- ✓ Update software regularly (security patches)
- ✓ Use ≥3 diverse seed Relays (avoid single point of failure)
- ✓ Restart after prolonged downtime (refresh gossip state)
- ✓ Check logs for errors (diagnose connectivity issues)

### DO NOT

- ✗ Share identity key with anyone
- ✗ Run multiple Clients with same key (undefined behavior)
- ✗ Ignore TOO_STALE warnings (update gossip state)
- ✗ Bypass auth checks (invariant violations)
- ✗ Modify wire formats (breaks compatibility)

### Monitoring

**Key Metrics**:
- `meshx_neighbor_count` - Should be >3 for reliability
- `meshx_staleness_state` - Should be FRESH
- `meshx_active_flows` - User-dependent
- `meshx_invariant_violations` - Should be 0

**When to Alert**:
- Staleness = TOO_STALE (gossip resync needed)
- Neighbor count <3 (connectivity risk)
- Invariant violations >0 (investigate immediately)

### Troubleshooting

**Symptom**: Cannot connect to any Relay

**Diagnosis**:
```bash
meshx-diag dump state | grep neighbors
# Check neighbor count (should be >0)

meshx-diag why degraded
# Explains why staleness or connectivity issues
```

**Fix**:
- Check internet connection
- Verify seeds are reachable (ping/curl)
- Check firewall (UDP port 443)

**Symptom**: Flows timeout frequently

**Diagnosis**:
```bash
meshx-diag paths
# Check path count (should be ≥2 per Exit)

meshx-diag flows
# Check active flows, retransmit counts
```

**Fix**:
- Poor paths: Wait for path probing to find better routes
- All paths bad: Check internet quality (latency, loss)

---

## LIMITATIONS

### What Client CANNOT Do

- ✗ Forward traffic for others (not a Relay)
- ✗ Act as Exit (cannot egress for others)
- ✗ Self-authorize (requires admin AddNode)
- ✗ Bypass staleness checks (safety-critical)

### Known Issues

**Symmetric NAT**:
- May limit inbound gossip connectivity
- Workaround: Relies on outbound-initiated sessions

**High Packet Loss**:
- Retransmits increase latency
- Workaround: System adapts, but experience degrades

**Very Long Partitions**:
- TOO_STALE blocks new flows
- Workaround: Reconnect to network, gossip resyncs

---

## PHASE Z EXPECTATIONS

When MESHX enters production (Phase Z):

**Client Responsibilities**:
- Obtain admin AddNode update (via invite process)
- Deploy binary on supported platform
- Configure with provided seeds
- Monitor health via `meshx-diag`

**Admin Responsibilities**:
- Provide AddNode updates to invited clients
- Maintain seed Relay list
- Revoke compromised clients promptly

**Network Responsibilities**:
- Relays must be available (uptime >95%)
- Exits must handle Client traffic (egress capacity)
- Gossip must propagate (P0 priority enforced)

---

## SUPPORT & DOCUMENTATION

**Operator Runbook**: `docs/OPERATOR_RUNBOOK.md`
**Diagnostic CLI**: `meshx-diag --help`
**Integration Guide**: `docs/PHASE_X_INTEGRATION.md`
**Quick Start**: `QUICKSTART_PHASE_X.md`

**Contact**:
- Issues: GitHub repository
- Security: [security contact TBD]
- Community: [community channel TBD]

---

**END OF CLIENT OPERATOR SPECIFICATION**

This document defines the expectations, responsibilities, and limitations
for MESHX Client operators in Generation 1.
