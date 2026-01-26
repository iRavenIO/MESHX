# MESHX Exit Operator Specification

**Role**: EXIT
**Version**: 1.0 (Gen 1)
**Date**: 2026-01-26
**Status**: Phase Y - Operator Readiness

---

## ROLE DEFINITION

**Exit** is an egress node that **terminates flows** and forwards traffic to the public internet. Exits are the network's interface to the external world.

**Primary Responsibilities**:
- Terminate E2E encrypted flows from Clients
- Forward decrypted traffic to destination servers
- Return responses to Clients via reverse flows
- Enforce rate limits and capacity constraints
- Handle abuse complaints and legal requests
- Maintain isolation between flows (no cross-contamination)

**Trust Requirement**:
- Exit must possess valid admin-signed AddNode update
- Exit identity (NodeID) must not be revoked
- **Trusted for egress content** (sees plaintext destination traffic)
- **NOT trusted for Client identity** (knows NodeID, not real identity)

**Unique Responsibilities**:
- **Legal exposure**: Exit's IP appears in server logs
- **Content visibility**: Sees destination IP, DNS, protocol, payload
- **Abuse handling**: Receives DMCA notices, abuse complaints
- **Privacy guardian**: Must NOT log Client identities or correlate flows

---

## HARDWARE REQUIREMENTS

### Minimum Specifications

**CPU**:
- 2 cores @ 2.5 GHz
- Architecture: x86_64, ARM64

**Memory**:
- 4 GB RAM minimum
- 8 GB RAM recommended

**Storage**:
- 1 GB for binaries and config
- 500 MB for temporary reassembly buffers
- Minimal logging (retain <7 days)

**Network**:
- **Egress bandwidth**: 50 Mbps minimum, 500+ Mbps recommended
- **Symmetrical preferred** (inbound for return traffic)
- **Low latency to internet backbone** (<20ms to major IXPs)
- **Generous bandwidth cap** (unmetered preferred)

### Recommended Specifications

**CPU**: 8+ cores @ 3+ GHz
**Memory**: 16 GB RAM
**Storage**: 10 GB SSD
**Network**: 1 Gbps+ symmetrical, unmetered

**Why These Requirements**:
- Exits handle egress for MANY Clients (high bandwidth, high connection count)
- Reassembly buffers (out-of-order chunks, retransmits)
- Connection pooling to destination servers (reduce latency)
- TLS termination overhead (if proxying HTTPS)
- Rate limiting and traffic shaping (CPU-intensive)

---

## NETWORK REQUIREMENTS

### Connectivity (CRITICAL)

**MUST HAVE**:
- **Public IP address** (or NAT with port forwarding)
- **Inbound connectivity** (Clients and Relays initiate flows)
- **Unrestricted egress** (can connect to any destination IP/port)
- **IPv4 required**, IPv6 optional (dual-stack preferred)
- **Stable endpoint** (IP changes require claims update)

**WHY PUBLIC IP**:
- Clients discover Exits via claims (need reachable endpoint)
- Flow setup requires inbound FlowSetup messages
- Gossip hub role (optional but recommended)

**If Behind NAT**:
- Port forwarding REQUIRED (UDP port 443 → Exit)
- Static external IP preferred
- Dynamic DNS acceptable (adds discovery latency)

### Egress Restrictions

**Firewall Requirements**:
- **Outbound**: Allow ALL destination IPs and ports (Exits forward arbitrary traffic)
- **Inbound**: Allow QUIC (UDP 443 or configured port)

**ISP Considerations**:
- **Residential ISPs**: Generally NOT suitable (ToS violations, bandwidth caps, abuse complaints)
- **Business ISPs**: Suitable if abuse-tolerant
- **VPS/Cloud**: Ideal (abuse policies, bandwidth, legal clarity)

**Blocked Destinations**:
- Exit MAY block specific IPs/ports (e.g., SMTP 25 to prevent spam)
- Exit MUST NOT selectively censor based on content
- Blocklists MUST be transparent (documented, auditable)

### Bandwidth Expectations

**Control Plane** (gossip, probes):
- Idle: ~100-500 KB/s
- Partition heal: ~5-10 MB/s (spike)

**Data Plane** (egress traffic):
- Variable: 5-500+ MB/s (depends on Client count and usage)
- Overhead: ~15% (E2E decryption, reassembly, retransmits, headers)

**Total Estimate**:
- Light load (<10 active Clients): ~5-20 MB/s
- Medium load (<100 Clients): ~50-200 MB/s
- Heavy load (<1000 Clients): ~200-1000+ MB/s

**Capacity Planning**:
- Provision 3x expected peak (egress spikes are common)
- Monitor bandwidth saturation (alert at 70%)
- Implement rate limiting PER CLIENT (prevent monopolization)

### Latency Expectations

**Egress Latency** (Exit → destination server):
- **Preferred**: <10ms RTT to major internet backbones
- **Acceptable**: <50ms RTT
- **Degraded**: >50ms RTT (affects Client experience)

**Why Latency Matters**:
- Client TTFB = (Client→Exit RTT) + (Exit→Destination RTT) + processing
- High egress latency compounds multipath overhead
- Low-latency Exits are prioritized by path selection

---

## OPERATIONAL EXPECTATIONS

### Uptime (CRITICAL)

**Target**: 99%+ uptime (≤7.2 hours downtime/month)

**Why Important**:
- Exits are scarce resource (fewer Exits than Relays)
- Client flows depend on Exit availability
- Downtime forces Client path rediscovery (disruptive)

**Less Strict Than Relay**:
- Clients can switch Exits (multipath failover)
- Relay downtime affects MANY paths; Exit downtime affects fewer

**Planned Downtime**:
- Announce via claims (EndpointUnavailable, future)
- Schedule during off-peak hours
- Keep <2 hours (minimize Client impact)

**Unplanned Downtime**:
- Tolerated (Clients reroute automatically)
- SWIM detects failure within ~3 probe intervals
- Rejoin via anti-entropy upon restart

### Resource Usage

**CPU**:
- Idle: ~10-15% (gossip, probes, connection pooling)
- Active egress: ~30-80% (depends on flow count and rate)
- Spike during high traffic: ~90% (temporary, acceptable)

**Memory**:
- Base: ~1 GB (binary, gossip history, connection pool)
- Per flow: ~50 KB (reassembly buffer, state)
- Example: 1000 flows = ~1 GB + 50 MB = ~1.05 GB

**Disk**:
- Minimal writes (logs only, rotated frequently)
- NO persistent flow data (privacy requirement)

**Connections**:
- Inbound QUIC sessions: 100-1000 (from Clients/Relays)
- Outbound TCP/UDP: Variable (to destination servers)
- Connection pooling reduces overhead (reuse TCP for HTTP)

### Session Management

**Flow Limits**:
- Max concurrent flows: 1000 (configurable, Invariant 2)
- Per-Client flow limit: 10 (prevent monopolization)
- Total bandwidth cap: ISP-dependent (alert at 80%)

**Why Limits Matter**:
- Prevent resource exhaustion (memory, CPU, bandwidth)
- Ensure fair access (no single Client hogs Exit)
- Protect against abuse (flood attacks, spam)

**Rate Limiting**:
- Per-Client: 10 Mbps default (tunable)
- Per-Flow: 5 Mbps default (tunable)
- Global: ISP bandwidth cap - 20% headroom

---

## FAILURE TOLERANCE

### Internet Disconnections

**Impact**: Severe (Exit unavailable, Clients reroute)

**Behavior**:
- All active flows timeout (no connectivity)
- Clients mark Exit as FAILED (SWIM)
- Clients discover alternate Exits (path rediscovery)
- Gossip halts (no connectivity)

**Recovery**:
- Upon reconnect: rejoin via anti-entropy
- Clients rediscover Exit (via claims + path probing)
- Flows gradually return (path rediscovery takes 30-90s)

**Recovery Time**: 1-3 minutes (depends on Client count, gossip propagation)

### Partial Connectivity Loss

**Scenario**: Can reach some Relays but not others

**Behavior**:
- SWIM marks unreachable Relays as FAILED
- Gossip continues via reachable neighbors
- Clients with paths through reachable Relays continue working
- May become STALE if partition isolates from admin updates

**Recovery**: Automatic upon partition heal

### High Packet Loss (Exit → Internet)

**Impact**: Moderate (egress degrades but functional)

**Behavior**:
- Increased retransmits to destination servers
- Client flows experience higher latency
- Path schedulers may deprioritize this Exit (score drops)

**Threshold**:
- <2%: Minimal impact
- 2-10%: Noticeable degradation
- >10%: Severe, Exit avoided by path selection

**Mitigation**: Fix ISP/network issues, switch providers if persistent

### Overload (Too Many Clients)

**Behavior**:
- Flow limit enforces backpressure (Invariant 2)
- New FlowSetup requests rejected (error: CAPACITY_EXHAUSTED)
- Existing flows continue (fairness guaranteed)
- Clients discover alternate Exits automatically

**Prevention**:
- Monitor flow count (alert at 80% of limit)
- Scale horizontally (deploy more Exits)
- Implement per-Client rate limits (prevent monopolization)

### Egress Failures (Destination Unreachable)

**Scenario**: Exit can't reach destination server (DNS failure, firewall block, server down)

**Behavior**:
- Exit returns error to Client (DESTINATION_UNREACHABLE)
- Client sees connection failure (same as direct internet failure)
- Exit does NOT retry indefinitely (timeout after 30s)

**NOT Exit's Fault**:
- Exit is conduit, not responsible for destination availability
- Client should retry via different Exit if needed

---

## SECURITY RESPONSIBILITIES

### Egress Integrity

**MUST**:
- Forward decrypted traffic faithfully (no tampering)
- Respect destination protocol (TCP/UDP/QUIC)
- Return responses unmodified
- Enforce E2E decryption integrity (drop tampered chunks)

**MUST NOT**:
- Inject content into egress traffic (MitM)
- Modify HTTP headers or payloads
- Intercept TLS connections (no MITM proxy)
- Log destination traffic (privacy violation)

**Enforcement**:
- E2E AEAD prevents tampering (ChaCha20-Poly1305)
- Exit cannot modify payload without detection
- Invariant 7 (FORWARD_SECRECY) ensures per-chunk keys

### Abuse Resistance

**Threats**:
- Spam (SMTP abuse)
- DDoS attacks (using Exit as amplifier)
- Copyright infringement (DMCA notices)
- Illegal content access (law enforcement requests)

**Mitigations**:
- **Rate limits**: Per-Client (10 Mbps), per-flow (5 Mbps)
- **Port blocking**: SMTP 25 blocked by default (prevent spam)
- **Abuse contact**: Public email for complaints (abuse@exit.example)
- **Logs**: Minimal retention (<7 days), NO Client identity correlation

**Not Mitigated** (future work):
- Deep packet inspection (DPI) for abuse detection
- Real-time content filtering (privacy vs. abuse tradeoff)
- Sybil attacks (many malicious Clients overwhelm Exit)

### Privacy Responsibilities (CRITICAL)

**What Exit Can See**:
- Client NodeID (pseudonymous, not real identity)
- Destination IP, port, protocol
- Destination DNS queries (if not using DoH/DoT)
- Plaintext traffic (HTTP, unencrypted protocols)
- TLS SNI (if destination uses TLS)
- Traffic volume and timing

**What Exit MUST NOT Log**:
- Client NodeID → real identity mapping
- Flow content (HTTP requests, payloads)
- Long-term traffic patterns
- Correlation between flows (which Client accessed which sites)

**What Exit MUST NOT Do**:
- Sell traffic data (CRITICAL privacy violation)
- Cooperate with mass surveillance (violates trust model)
- Deanonymize Clients (not an anonymity network, but still protect pseudonymity)

**Legal Logging** (if required by jurisdiction):
- MAY log destination IPs for abuse investigations
- MAY log aggregate traffic stats (no per-Client breakdown)
- MUST NOT log Client identities unless legally compelled with warrant
- MUST disclose logging policy to operators (transparency)

### Key Management

**MUST**:
- Securely store identity private key
- Never share private key
- Backup key (loss = re-authorization needed)

**MUST NOT**:
- Reuse key across Exits (undefined behavior)
- Store key in plaintext
- Run Exit on compromised host

**Best Practices**:
- Encrypted filesystem (LUKS, dm-crypt)
- Hardware security module (optional)
- Key rotation (future, requires admin re-authorization)

---

## LEGAL & POLICY CONSIDERATIONS

### Content Visibility & Liability

**Exit Legal Status**:
- **Conduit / intermediary**: Exit forwards traffic, not content provider
- **Safe Harbor**: DMCA 512(a) (US), E-Commerce Directive Art. 12 (EU) may apply
- **Jurisdiction-dependent**: Consult local legal counsel

**What Exit Knows**:
- Destination IP (not Client identity)
- Protocol (HTTP, HTTPS, SSH, etc.)
- Plaintext content (if unencrypted)
- TLS metadata (SNI, certificate)

**What Exit Does NOT Know**:
- Client real identity (only pseudonymous NodeID)
- Client physical location (no IP address, routed via Relays)
- Why Client accessed destination (user intent)

**Liability Comparison**:
```
ISP:          Knows client IP, sees traffic → Safe Harbor (conduit)
Tor Exit:     Sees traffic, not client IP  → Legal gray area
MESHX Exit:   Sees traffic, not client IP  → Similar to Tor, jurisdiction-dependent
VPN:          Sees client IP, sees traffic → May log, varies by provider
```

**Recommendation**: Deploy Exits in jurisdictions with strong intermediary protections.

### Abuse Handling

**Exit Responsibilities**:
- Provide abuse contact email (publicly listed)
- Respond to valid abuse complaints (acknowledge receipt)
- Investigate and mitigate if possible (rate limits, port blocks)
- Refer to Client operator if identifiable (rarely possible)

**Exit NOT Responsible For**:
- Content filtering (can't read E2E encrypted in future; currently sees plaintext)
- Real-time monitoring (privacy violation)
- Blocking specific Clients (no identity correlation)

**Abuse Complaint Flow**:
1. Complaint received (DMCA, spam report, etc.)
2. Exit operator acknowledges receipt
3. Exit logs destination IP + timestamp (limited retention)
4. Exit CANNOT identify Client (NodeID is pseudonymous)
5. Exit responds: "Traffic forwarded via anonymizing overlay, cannot identify user"
6. Exit MAY rate-limit or block destination (if systemic abuse)

**DMCA Notices** (copyright infringement):
- Exit is conduit (512(a)), not host (512(c))
- No obligation to remove content (Exit doesn't host)
- May forward notice to admin (optional)

**Law Enforcement Requests**:
- Exit MUST comply with valid legal orders (warrants, subpoenas)
- Exit CAN provide: destination IP, timestamp, aggregate traffic
- Exit CANNOT provide: Client identity (not logged), flow content (not stored)
- Exit SHOULD: Consult legal counsel, resist overly broad requests

### Data Retention

**What Exit MUST Store**:
- Own identity key (operational necessity)
- Admin AddNode update (authorization proof)
- Gossip state (for anti-entropy)

**What Exit SHOULD Store** (minimal logging):
- Error logs (7 days, for debugging)
- Aggregate metrics (30 days, no per-Client data)
- Abuse complaints (1 year, for legal defense)

**What Exit MUST NOT Store**:
- Client NodeID → identity mapping (impossible, not available)
- Flow content (privacy violation, not needed)
- Long-term traffic logs (privacy risk, legal exposure)
- Per-Client traffic patterns (privacy violation)

**Recommended Retention**:
- Logs: 7 days (debugging), then delete
- Metrics: 30 days (aggregated, no Client IDs)
- Gossip state: Indefinite (bounded to MaxEpoch)
- Abuse complaints: 1 year (legal defense), then delete

### Transparency & Trust

**Exit Operator SHOULD Publish**:
- Abuse contact email
- Logging policy (what is logged, retention)
- Rate limits and capacity
- Blocked ports/protocols (if any)
- Jurisdiction (legal environment)

**Exit Operator SHOULD NOT**:
- Sell traffic data (CRITICAL violation of trust)
- Cooperate with mass surveillance (violates network principles)
- Selectively censor (defeats purpose)

**Trust Model**:
- Clients MUST trust Exit for egress integrity (no tampering)
- Clients MUST trust Exit for privacy (no long-term logging)
- Exit is NOT trusted for anonymity (MESHX is not Tor)

---

## CONFIGURATION

### Required Settings

**Identity**:
```yaml
identity:
  private_key_path: /etc/meshx/exit_identity.key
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
    - relay1.example.com:443
    - relay2.example.com:443
    - relay3.example.com:443
```

### Recommended Settings

**Egress**:
```yaml
egress:
  max_concurrent_flows: 1000       # Total flow limit
  per_client_flow_limit: 10        # Per-Client fairness
  per_client_rate_limit_mbps: 10   # Bandwidth fairness
  per_flow_rate_limit_mbps: 5      # Prevent single-flow monopolization
  blocked_ports: [25]              # SMTP (spam prevention)
  connection_pool_size: 1000       # Reuse TCP connections
  idle_timeout: 300s               # Close idle flows
```

**Abuse**:
```yaml
abuse:
  contact_email: abuse@exit.example.com
  log_retention_days: 7
  rate_limit_violations_log: true
```

**Gossip**:
```yaml
gossip:
  fanout: 6
  p0_burst_duration: 30s
  queue_limit: 10000
```

**Probes**:
```yaml
probes:
  health_interval: 12s
  path_interval: 45s
```

**Logging**:
```yaml
logging:
  level: info
  output: /var/log/meshx-exit.log
  sample_data_plane: 0.001         # Log 0.1% of flows (privacy)
  max_retention_days: 7            # Auto-delete old logs
```

---

## OPERATIONAL BEST PRACTICES

### DO

- ✓ Run on VPS/cloud with clear abuse policies (Linode, DigitalOcean, Hetzner)
- ✓ Monitor bandwidth (alert at 70% saturation)
- ✓ Publish abuse contact (email, not ticket system)
- ✓ Implement rate limits (per-Client fairness)
- ✓ Block SMTP 25 (prevent spam abuse)
- ✓ Keep software updated (security patches)
- ✓ Backup identity key (secure offsite storage)
- ✓ Use static IP or reliable dynamic DNS
- ✓ Configure firewall (allow UDP 443 inbound, ALL outbound)
- ✓ Set up monitoring (Prometheus + Grafana recommended)
- ✓ Consult legal counsel (jurisdiction-specific requirements)
- ✓ Document logging policy (transparency)

### DO NOT

- ✗ Run on residential ISP (ToS violations, abuse complaints)
- ✗ Log Client identities (privacy violation)
- ✗ Sell traffic data (CRITICAL trust violation)
- ✗ Intercept TLS (MitM attack)
- ✗ Selectively censor (defeats purpose)
- ✗ Share host with untrusted processes (key compromise risk)
- ✗ Ignore abuse complaints (legal risk, reputation damage)
- ✗ Run without rate limits (monopolization, abuse)
- ✗ Store flow content (privacy violation, legal exposure)

### Monitoring

**Critical Metrics**:
- `meshx_active_flows` - Should be <1000 (capacity limit)
- `meshx_egress_bandwidth_mbps` - Should be <ISP cap
- `meshx_rate_limit_violations_total` - Indicates abusive Clients
- `meshx_flow_setup_errors_total` - Indicates capacity issues
- `meshx_invariant_violations_total` - **MUST be 0**

**Alerts**:
- **CRITICAL**: Invariant violations >0 (investigate immediately)
- **CRITICAL**: Bandwidth >90% saturated (emergency)
- **WARNING**: Active flows >800 (80%, capacity planning needed)
- **WARNING**: Rate limit violations >100/hour (potential abuse)

### Capacity Planning

**When to Scale**:
- Active flows regularly >70%
- Bandwidth saturated >6 hours/day
- Rate limit violations frequent (>100/hour)

**How to Scale**:
- Deploy additional Exits (horizontal scaling)
- Announce new Exits via admin AddNode updates
- Clients discover via claims + path probing

**Why Not Vertical Scaling**:
- Bandwidth is the bottleneck (more Exits better than faster Exit)
- ISP bandwidth caps (can't buy unlimited)
- Legal/abuse risk distribution (multiple Exits in different jurisdictions)

---

## FAILURE SCENARIOS

### Scenario: Exit Crashes

**Impact**: Moderate (Clients reroute automatically)

**Behavior**:
- All active flows timeout (no response)
- Clients mark Exit as FAILED (SWIM)
- Clients discover alternate Exits (path rediscovery)
- Flows rerouted to other Exits (30-90s)

**Recovery**:
- Restart automatically (systemd, supervisord)
- Rejoin via anti-entropy
- Clients rediscover Exit (path probing)

**Mitigation**:
- Use process supervisor (auto-restart)
- Log crashes (diagnose root cause)

### Scenario: ISP Bandwidth Cap Exceeded

**Impact**: Severe (egress throttled or suspended)

**Behavior**:
- ISP throttles bandwidth (all flows degraded)
- OR ISP suspends account (Exit offline)
- Clients experience high latency or timeouts
- Clients deprioritize Exit (path score drops)

**Recovery**:
- Wait for ISP reset (monthly cap)
- OR upgrade to unmetered plan
- OR migrate to new ISP/provider

**Mitigation**:
- Choose unmetered hosting (no bandwidth caps)
- Monitor bandwidth (alert at 70% of cap)
- Implement global rate limit (never exceed ISP cap)

### Scenario: Abuse Complaint Surge

**Impact**: Moderate (administrative burden, possible suspension)

**Behavior**:
- ISP forwards abuse complaints to Exit operator
- Exit operator responds (template response)
- ISP may suspend account if unresponsive

**Recovery**:
- Respond promptly (acknowledge receipt, explain conduit role)
- Rate-limit abusive Clients (if identifiable)
- Block problematic destinations (last resort)

**Mitigation**:
- Publish abuse contact (reduce ISP escalations)
- Template responses (efficient handling)
- Choose abuse-tolerant ISP (VPS providers familiar with Tor, VPNs)

### Scenario: Law Enforcement Request

**Impact**: High (legal risk, possible seizure)

**Behavior**:
- Law enforcement serves warrant/subpoena
- Exit operator must comply (jurisdiction-dependent)
- Exit provides available data (destination IPs, timestamps)
- Exit CANNOT provide Client identities (not logged)

**Recovery**:
- Consult legal counsel (respond appropriately)
- Provide only what is legally required (minimize disclosure)
- Continue operations (if not seized)

**Mitigation**:
- Deploy in jurisdictions with strong intermediary protections
- Retain legal counsel (proactive relationship)
- Maintain minimal logs (less data to disclose)
- Transparency report (annual, if legally permissible)

---

## EXIT-SPECIFIC CHALLENGES

### Challenge: Shared Fate with Abusive Clients

**Problem**: One abusive Client can trigger complaints affecting entire Exit

**Mitigation**:
- Per-Client rate limits (prevent monopolization)
- Port blocking (SMTP 25 to prevent spam)
- Abuse monitoring (detect patterns, terminate flows)
- Multiple Exits (distribute risk)

### Challenge: Legal Uncertainty

**Problem**: MESHX is new, legal status untested in most jurisdictions

**Mitigation**:
- Deploy in jurisdictions with strong intermediary protections (EU, US)
- Consult legal counsel (jurisdiction-specific advice)
- Transparency (publish logging policy, abuse contact)
- Join operator community (share legal experiences)

### Challenge: ISP Intolerance

**Problem**: Some ISPs ban Tor exits, proxies, VPNs

**Mitigation**:
- Choose ISP with clear policies (Hetzner, OVH, DigitalOcean)
- Disclose Exit role to ISP (transparency)
- Business ISP > residential ISP
- VPS providers > colocation (less scrutiny)

### Challenge: Economic Sustainability

**Problem**: Exits incur costs (bandwidth, hosting) with no revenue model (Gen 1)

**Mitigation** (future):
- Volunteer operators (altruistic, limited scale)
- Sponsored Exits (organizations, NGOs)
- Incentive mechanisms (Gen 2, token-based compensation)

---

## PHASE Z EXPECTATIONS

When MESHX enters production (Phase Z):

**Exit Operator Commits**:
- 99%+ uptime (≤7.2 hours downtime/month)
- Advertised bandwidth capacity (honor claims)
- Timely software updates (security patches)
- Abuse complaint handling (respond within 48 hours)
- Privacy policy adherence (minimal logging)

**Admin Commits**:
- Timely revocation of malicious Exits
- Legal support for operators (resources, advice)
- Seed list maintenance (bootstrap diversity)

**Network Commits**:
- ≥5 Exits geographically distributed (redundancy)
- ≥2 Exits as seeds (bootstrap diversity)
- Relays available (path diversity)

**If Exit Fails to Meet Expectations**:
- Path selection deprioritizes (low score)
- Clients reduce sessions (reputation, future)
- Admin may revoke (if malicious or persistently unreliable)

---

## SUPPORT & DOCUMENTATION

**Operator Runbook**: `docs/OPERATOR_RUNBOOK.md`
**Diagnostic CLI**: `meshx-diag --help`
**Monitoring Setup**: `docs/PHASE_X_INTEGRATION.md`
**Validation Evidence**: `docs/VALIDATION.md`
**Legal Resources**: `docs/EXIT_LEGAL_GUIDE.md` (future)

**Deployment**:
- Docker: `deployments/exit/Dockerfile`
- Kubernetes: `deployments/exit/k8s/`
- Systemd: `deployments/exit/meshx-exit.service`

**Contact**:
- Issues: GitHub repository
- Security: [security contact TBD]
- Legal: [legal resources TBD]
- Operator community: [community channel TBD]

---

**END OF EXIT OPERATOR SPECIFICATION**

This document defines the expectations, responsibilities, and limitations
for MESHX Exit operators in Generation 1.

**Critical takeaway**: Exit is the network's interface to the public internet.
Operators must understand legal exposure, privacy responsibilities, and
abuse handling. Deploy in abuse-tolerant jurisdictions with legal counsel.
