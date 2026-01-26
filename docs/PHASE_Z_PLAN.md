# MESHX Phase Z: Real-World Deployment Plan

**Version**: 1.0 (Gen 1)
**Date**: 2026-01-26
**Status**: Phase Y - Final Deliverable

---

## EXECUTIVE SUMMARY

**Phase Z** is the **real-world deployment** of MESHX overlay network to production operators. This is NOT a public launch — Phase Z is an **invite-only, controlled deployment** to trusted operators who understand the system's limitations and commit to operational expectations.

**Phase Z Objectives**:
1. Deploy MESHX to ≥10 real-world operators (3+ Relays, 2+ Exits, 5+ Clients)
2. Validate system behavior under real internet conditions (not simulated chaos)
3. Establish operational cadence (monitoring, incident response, updates)
4. Gather evidence for future scaling decisions (Gen 2, public internet)

**Phase Z is NOT**:
- ❌ Public launch (invite-only)
- ❌ Feature complete (Gen 1 scope only)
- ❌ Anonymity network (privacy-focused, not Tor)
- ❌ Production-grade for general public (trusted operators only)

**Phase Z Timeline**: 3-6 months (controlled expansion)

---

## DEFINITION OF PHASE Z

### What Phase Z Is

**Phase Z is successful when**:
1. **Network is operational**:
   - ≥3 Relays running with 99%+ uptime
   - ≥2 Exits running with 95%+ uptime
   - ≥5 Clients actively using network (flows/day > 0)
   - Admin signing and disseminating updates (weekly cadence)

2. **Behavioral guarantees hold**:
   - Zero invariant violations (7 invariants enforced)
   - Partition heal verified (real internet partitions, not simulated)
   - Staleness detection working (FRESH/STALE/TOO_STALE transitions)
   - Revocation effective (revoked nodes ejected <5 minutes)

3. **Operations are sustainable**:
   - Operators can deploy without hand-holding
   - Diagnostics are usable (`meshx-diag` answers 80% of questions)
   - Monitoring catches issues before users report them
   - Incident response < 2 hours (detection → mitigation)

4. **Legal/policy framework holds**:
   - Exit operators handle abuse complaints successfully
   - No legal incidents (takedowns, seizures, lawsuits)
   - Privacy expectations met (no PII leaks)

5. **Evidence gathered**:
   - Real-world metrics (TTFB, throughput, uptime)
   - Failure case studies (what broke, how we fixed it)
   - Operator feedback (what's hard, what's easy)
   - Decision data for Gen 2 (what to keep, what to change)

### What Phase Z Is NOT

**Phase Z is NOT complete when**:
- ❌ Only chaos tests pass (need real-world validation)
- ❌ Network runs on single cloud provider (need diversity)
- ❌ Only developers operate nodes (need non-technical operators)
- ❌ Zero failures occurred (failures are expected, recovery is key)
- ❌ Public documentation published (controlled disclosure only)

**Phase Z Does NOT Include**:
- ❌ Public node discovery (invite-only, manual AddNode)
- ❌ Incentive mechanisms (volunteer operators only)
- ❌ Automatic scaling (manual capacity planning)
- ❌ Advanced features (Gen 2 scope)

---

## DEPLOYMENT STAGES

Phase Z unfolds in **4 stages**, each with strict entry/exit criteria:

### Stage 0: Pre-Deployment (Phase Y → Phase Z Transition)

**Duration**: 2-4 weeks

**Objective**: Verify deployment readiness, prepare infrastructure

**Tasks**:
1. Complete `DEPLOYMENT_READINESS.md` checklist (100% PASS)
2. Generate admin identity key (offline, secure storage)
3. Deploy monitoring infrastructure (Prometheus, Grafana, Alertmanager)
4. Prepare initial node set:
   - 3 seed Relays (diverse ISPs, regions)
   - 1 Exit (abuse-tolerant hosting)
   - 1 Client (for validation)
5. Sign initial AddNode updates (admin tool)
6. Deploy seed Relays (verify gossip mesh forms)
7. Deploy Exit (verify Client → Exit flows work)
8. Deploy Client (verify end-to-end connectivity)

**Exit Criteria**:
- ✅ All deployment readiness items PASS
- ✅ Admin key generated and backed up (offline storage)
- ✅ 3 seed Relays operational (99% uptime for 1 week)
- ✅ 1 Exit operational (95% uptime for 1 week)
- ✅ 1 Client → Exit flow verified (HTTP request succeeds)
- ✅ Monitoring dashboards showing data (all metrics green)
- ✅ Zero invariant violations (7 days continuous)

**Risks**:
- Seed Relays fail to form gossip mesh (bootstrap diversity issue)
- Exit ISP blocks traffic (choose abuse-tolerant provider)
- Admin key compromise (offline storage, hardware security)

**Mitigation**:
- Test bootstrap with ≥5 seed candidates (deploy best 3)
- Pre-vet Exit ISPs (contact abuse team, confirm policies)
- Admin key ceremony (multi-party, audited process)

---

### Stage 1: Controlled Expansion (Weeks 1-4)

**Duration**: 4 weeks

**Objective**: Expand to ≥10 operators, validate operational cadence

**Tasks**:
1. Invite 5 additional operators:
   - 2 Relays (different ISPs, regions)
   - 1 Exit (different jurisdiction from Stage 0)
   - 2 Clients (diverse use cases)
2. Onboard operators (documentation, training)
3. Sign AddNode updates (manual approval process)
4. Monitor network growth (gossip convergence, path diversity)
5. Validate admin update propagation (P0 priority, <30s)
6. Test revocation (revoke 1 test node, verify ejection <5 min)
7. Handle first abuse complaint (Exit operator training)
8. First planned maintenance (update seed Relay, verify failover)

**Exit Criteria**:
- ✅ ≥10 operators deployed (3+ Relays, 2+ Exits, 5+ Clients)
- ✅ Gossip mesh converged (MaxEpoch within 10 across all nodes)
- ✅ Admin update propagation <30s (P0 priority verified)
- ✅ Revocation tested (test node ejected <5 min)
- ✅ First abuse complaint handled (template response, no escalation)
- ✅ Planned maintenance successful (zero downtime for Clients)
- ✅ Zero invariant violations (30 days continuous)

**Metrics to Track**:
- Node uptime (Relay: 99%+, Exit: 95%+, Client: no target)
- Gossip convergence time (admin update → all nodes see it)
- TTFB (Client → Exit → destination): <2s for HTTP
- Throughput: >1 Mbps per Client (not bandwidth-limited by MESHX)
- Failure recovery time (partition heal, Relay restart)

**Risks**:
- Gossip spam (misconfigured node floods network)
- Exit overload (single Exit serves all Clients)
- Operator churn (volunteers drop out)
- Abuse escalation (Exit ISP suspends account)

**Mitigation**:
- Queue limits enforced (Invariant 2, gossip bounded to 10k)
- Deploy 2+ Exits (distribute load, prevent single point of failure)
- Over-recruit operators (expect 30% churn in first month)
- Exit ISP pre-vetted, abuse response trained, template responses ready

---

### Stage 2: Operational Validation (Weeks 5-8)

**Duration**: 4 weeks

**Objective**: Validate operational assumptions under real-world stress

**Tasks**:
1. Induce controlled failures:
   - Partition test (block gossip between 2 Relays for 1 hour)
   - Relay crash test (kill seed Relay, verify bootstrap diversity)
   - Exit overload test (single Exit serves all Clients, measure degradation)
2. Admin key rotation (test AdminKeyRotation update)
3. Policy update (test GlobalPolicy update propagation)
4. Long-running flows (Client downloads 1 GB file via Exit)
5. High-churn scenario (add/remove 5 Clients in 1 day)
6. Multi-path validation (Client uses 2+ paths to Exit simultaneously)
7. Legal scenario drill (mock DMCA notice, test response)
8. Operator survey (gather feedback, identify pain points)

**Exit Criteria**:
- ✅ Controlled failures recovered automatically (partition heal <90s)
- ✅ Admin key rotation successful (all nodes accept new key)
- ✅ Long-running flows stable (1 GB download succeeds, <1% loss)
- ✅ High churn tolerated (gossip converges despite 5 node changes)
- ✅ Multi-path working (Client uses ≥2 paths, failover on path loss)
- ✅ Legal drill successful (template response, no escalation)
- ✅ Operator survey positive (≥80% would recommend to peers)
- ✅ Zero critical invariant violations (60 days continuous)

**Metrics to Track**:
- Partition heal time (gossip resync after 1-hour split)
- Flow success rate (% of flows that complete without timeout)
- Multi-path scheduler effectiveness (latency reduction vs. single path)
- Operator time-to-deploy (from invite → first flow)
- Operator satisfaction (1-5 scale, target ≥4)

**Risks**:
- Real-world partition doesn't heal (anti-entropy broken)
- Admin key rotation breaks network (nodes reject new key)
- Exit ISP terminates service (legal/abuse issue)
- Operator burnout (too much operational burden)

**Mitigation**:
- Anti-entropy tested in Phase X (100% pass rate), but monitor closely
- Admin key rotation tested in staging first (never in production until validated)
- Multiple Exits deployed (ISP termination non-fatal)
- Reduce operator burden (better diagnostics, automated alerts)

---

### Stage 3: Sustained Operations (Weeks 9-12+)

**Duration**: 4+ weeks (ongoing)

**Objective**: Demonstrate sustainable operations, gather long-term evidence

**Tasks**:
1. Maintain network for ≥3 months continuous uptime
2. Monthly operator check-ins (issues, feedback, improvements)
3. Quarterly security review (audit logs, vulnerability scan)
4. Capacity planning (add Relays/Exits as load grows)
5. Incident response drills (monthly, rotate scenarios)
6. Threat modeling updates (new attacks, mitigations)
7. Gen 2 planning (gather evidence for design decisions)
8. Public disclosure preparation (blog post, paper, documentation)

**Exit Criteria**:
- ✅ Network operational for ≥3 months (90 days uptime)
- ✅ Operators self-sufficient (admin intervention <1x/week)
- ✅ No critical incidents (invariant violations, security breaches)
- ✅ Capacity scales with demand (add nodes as needed, no bottlenecks)
- ✅ Incident response effective (<2 hours detection → mitigation)
- ✅ Gen 2 roadmap defined (based on real-world evidence)
- ✅ Public disclosure approved (legal, policy, technical review)

**Metrics to Track**:
- Network uptime (% of time ≥3 Relays + ≥1 Exit available)
- Operator churn rate (% of operators who drop out per month)
- Admin update frequency (updates/month)
- Incident frequency (incidents/month, severity distribution)
- Capacity utilization (% of Relay bandwidth, Exit flows used)

**Risks**:
- Long-term bugs surface (memory leaks, goroutine leaks)
- Operator fatigue (volunteers stop maintaining nodes)
- Legal/policy changes (new regulations, enforcement)
- Network ossification (no new operators join)

**Mitigation**:
- Soak testing in Phase X (72h, no leaks detected), but monitor production
- Recruit new operators continuously (expect 10-20% monthly churn)
- Legal monitoring (track regulatory changes, adapt policies)
- Controlled growth (invite new operators quarterly)

---

## OPERATOR ONBOARDING PROCESS

### Invitation Criteria

**Operators are invited if they meet ALL criteria**:
1. **Technical competence**: Understand distributed systems, networking, basic cryptography
2. **Operational commitment**: Willing to maintain node for ≥6 months
3. **Trust relationship**: Known to admin or vouched by existing operator
4. **Resource availability**: Meet hardware requirements for role (Client/Relay/Exit)
5. **Legal understanding**: Acknowledge privacy/abuse responsibilities (Exit only)

**Invitation is NOT open to**:
- ❌ Unknown/anonymous applicants (invite-only, not open signup)
- ❌ Operators without technical skills (must troubleshoot independently)
- ❌ Operators unwilling to follow policies (abuse handling, logging)

### Onboarding Steps

**Step 1: Initial Contact (Admin → Operator)**
- Admin sends invitation email (explains Phase Z, expectations, role)
- Operator confirms interest, provides:
  - Role preference (Client, Relay, Exit)
  - Hosting environment (VPS, colo, home)
  - Jurisdiction (country, state)
  - Availability (hours/week for operations)

**Step 2: Documentation Review (Operator)**
- Operator reads role specification:
  - Client: `docs/ROLES_CLIENT.md`
  - Relay: `docs/ROLES_RELAY.md`
  - Exit: `docs/ROLES_EXIT.md`
- Operator reads quick start: `QUICKSTART_PHASE_X.md`
- Operator acknowledges understanding (email confirmation)

**Step 3: Node Deployment (Operator)**
- Operator generates identity key: `meshx keygen`
- Operator submits NodeID (derived from public key) to admin
- Operator deploys node (Docker, systemd, or K8s)
- Operator verifies connectivity: `meshx-diag neighbors`

**Step 4: Authorization (Admin)**
- Admin validates operator (trust check, resource verification)
- Admin signs AddNode update: `admin-tool add-node --node-id <id> --role <role>`
- Admin disseminates update (P0 priority, <30s propagation)
- Network accepts new operator (Invariant 6 satisfied)

**Step 5: Integration Testing (Operator)**
- Relay: Verify ≥10 neighbors connected
- Exit: Send test flow (Client → Exit → example.com)
- Client: Verify path discovery (≥2 paths to Exit)
- All: Monitor metrics (Prometheus dashboard)

**Step 6: Production Readiness (Operator + Admin)**
- Admin monitors new node for 7 days (uptime, gossip, violations)
- Operator demonstrates competence (responds to test incident)
- Admin confirms: "Operator is production-ready" (green light)

**Duration**: 1-2 weeks (from invitation → production-ready)

---

## NETWORK GROWTH STRATEGY

### Initial Network (Stage 0-1)

**Topology**:
- 3 seed Relays (geographically distributed)
- 2 Exits (different jurisdictions)
- 5 Clients (diverse use cases: browsing, API access, SSH)

**Rationale**:
- 3 Relays: Minimum for bootstrap diversity (Invariant: ≥2 seeds needed)
- 2 Exits: Redundancy (single Exit failure non-fatal)
- 5 Clients: Validate diverse use cases, not just HTTP

**Geographic Distribution**:
- Relays: US West, US East, EU (latency <100ms RTT between Relays)
- Exits: US (safe harbor), EU (GDPR compliance, different legal regime)

### Growth Targets (Stage 2-3)

**Month 1-2**:
- Relays: 3 → 5 (add Asia, South America)
- Exits: 2 → 3 (add Asia)
- Clients: 5 → 10

**Month 3-4**:
- Relays: 5 → 10 (densify existing regions)
- Exits: 3 → 5 (geographic diversity)
- Clients: 10 → 20

**Month 5-6**:
- Relays: 10 → 15
- Exits: 5 → 10
- Clients: 20 → 50

**Constraints**:
- Relay count capped at 20 (Gen 1 scalability limit, ~200 paths per Client)
- Exit count capped at 10 (manual capacity planning)
- Client count uncapped (invite-only controls growth)

### Diversity Goals

**ISP Diversity** (prevent single point of failure):
- No single ISP hosts >30% of Relays
- No single datacenter hosts >20% of Relays
- Exits: ≥3 different ISPs (abuse risk distribution)

**Geographic Diversity** (latency, legal):
- Relays: ≥5 countries (US, EU, Asia, South America, Africa)
- Exits: ≥3 legal jurisdictions (US, EU, other)

**Operator Diversity** (prevent collusion):
- No single operator runs >20% of Relays
- No single operator runs >30% of Exits
- Clients: No limit (end-users)

---

## SUCCESS METRICS

### Network Health Metrics

**Uptime**:
- **Relay**: ≥99% uptime (measured weekly)
- **Exit**: ≥95% uptime (measured weekly)
- **Network**: ≥99.9% (≥1 path available to ≥1 Exit at all times)

**Gossip Health**:
- **Convergence time**: Admin update → all nodes (median <30s, p95 <90s)
- **Staleness**: ≥95% of nodes FRESH at all times
- **Partition heal**: <90s (measured during controlled tests)

**Data Plane Health**:
- **TTFB**: Client → Exit → destination (median <2s for HTTP)
- **Throughput**: ≥1 Mbps per Client (not MESHX-limited)
- **Flow success rate**: ≥95% (flows complete without timeout)
- **Multi-path effectiveness**: ≥20% latency reduction vs. single path

### Operational Metrics

**Operator Satisfaction**:
- **Time-to-deploy**: <2 hours (invitation → first flow)
- **Diagnostics effectiveness**: ≥80% of issues resolved with `meshx-diag`
- **Operator churn**: <20% per month (Stage 1), <10% per month (Stage 3)
- **Survey score**: ≥4/5 (would recommend to peers)

**Incident Response**:
- **Detection time**: <30 minutes (alert → acknowledged)
- **Mitigation time**: <2 hours (acknowledged → resolved)
- **Post-mortem**: 100% of critical incidents (published <7 days)

**Admin Cadence**:
- **Update frequency**: ≥1 update/week (AddNode, policy, etc.)
- **Revocation latency**: <5 minutes (admin signs → network ejects)
- **Admin availability**: 99% (admin can sign updates on demand)

### Security Metrics

**Invariants**:
- **Violations**: 0 critical violations (60 days continuous)
- **Enforcement**: 100% (all nodes enforce all 7 invariants)

**Vulnerabilities**:
- **Critical CVEs**: 0 in dependencies (scan weekly)
- **Patches**: <48 hours (CVE published → patch deployed)

**Privacy**:
- **PII leaks**: 0 (no Client identities logged by Exits)
- **Correlation attacks**: 0 (no flow correlation across Exits)

### Growth Metrics

**Network Size**:
- **Month 1**: 3 Relays, 2 Exits, 5 Clients
- **Month 3**: 10 Relays, 5 Exits, 20 Clients
- **Month 6**: 15 Relays, 10 Exits, 50 Clients

**Diversity**:
- **ISPs**: ≥5 (no single ISP >30%)
- **Jurisdictions**: ≥3 (legal diversity)
- **Continents**: ≥3 (latency diversity)

---

## RISK MITIGATION PLANS

### Technical Risks

**Risk 1: Gossip Partition (Split Brain)**

**Likelihood**: Medium (internet routing failures)
**Impact**: High (network split, state divergence)

**Mitigation**:
- Anti-entropy reconciliation (automatic, tested in Phase X)
- Admin P0 burst (30s fanout, heals splits)
- Multiple seed Relays (≥3, diverse ISPs)

**Detection**:
- Alert: MaxEpoch divergence >100 between nodes
- Metrics: `meshx_staleness_state` transitions to STALE

**Response**:
- Auto-heal via anti-entropy (no intervention needed)
- If >6 hours: Admin investigates partition root cause
- If malicious: Revoke partitioning node

---

**Risk 2: Admin Key Compromise**

**Likelihood**: Low (offline storage, hardware security)
**Impact**: Critical (attacker controls network)

**Mitigation**:
- Offline key storage (hardware security module)
- Multi-party key ceremony (future: threshold signatures)
- Admin key rotation capability (tested in Stage 2)

**Detection**:
- Unauthorized updates (operators report suspicious AddNode)
- Monitoring: Admin update frequency spike

**Response**:
- Emergency key rotation (AdminKeyRotation update)
- Revoke compromised key (new key signs revocation of old key)
- Forensic investigation (how was key compromised?)
- Notify all operators (transparency)

---

**Risk 3: Invariant Violation (Logic Bug)**

**Likelihood**: Low (Phase X 100% pass rate)
**Impact**: High (safety property violated)

**Mitigation**:
- Runtime invariant checks (all 7 invariants enforced)
- Metrics: `meshx_invariant_violations_total` (alert if >0)
- Automated shutdown (optional: kill node on violation)

**Detection**:
- Alert: Invariant violation metric >0
- Logs: Violation details (which invariant, stack trace)

**Response**:
- Immediate investigation (<1 hour)
- Disable affected node (prevent cascade)
- Root cause analysis (code review, reproduce bug)
- Patch and deploy (<48 hours)
- Post-mortem (publish findings)

---

### Operational Risks

**Risk 4: Operator Churn (Volunteers Drop Out)**

**Likelihood**: High (volunteers, no compensation)
**Impact**: Medium (network capacity reduced)

**Mitigation**:
- Over-recruit (expect 20% monthly churn)
- Low operational burden (diagnostics, automation)
- Community (operator chat, shared knowledge)

**Detection**:
- Metrics: Node uptime drops (Relay/Exit offline)
- Operator non-responsive (email, chat)

**Response**:
- Contact operator (check-in, offer help)
- If unresponsive for 7 days: Revoke node (AddNode expired)
- Recruit replacement (maintain ≥3 Relays, ≥2 Exits)

---

**Risk 5: Single Exit Overload**

**Likelihood**: Medium (Clients prefer low-latency Exit)
**Impact**: Medium (degraded performance, not fatal)

**Mitigation**:
- Deploy ≥2 Exits (load distribution)
- Per-Client flow limits (prevent monopolization)
- Path selection deprioritizes overloaded Exits (score drops)

**Detection**:
- Metrics: `meshx_active_flows` >80% of capacity
- Alert: Exit bandwidth >70% saturated

**Response**:
- Deploy additional Exit (scale horizontally)
- Rate limit abusive Clients (if identifiable)
- Announce new Exit (admin AddNode update)

---

### Legal/Policy Risks

**Risk 6: Exit ISP Termination (Abuse Complaint)**

**Likelihood**: Medium (exits see traffic, abuse likely)
**Impact**: Medium (Exit offline, Clients reroute)

**Mitigation**:
- Pre-vet ISPs (abuse-tolerant, clear policies)
- Template responses (DMCA, spam, etc.)
- Multiple Exits (ISP termination non-fatal)
- Port blocking (SMTP 25 to prevent spam)

**Detection**:
- Operator reports abuse complaint
- ISP sends termination notice

**Response**:
- Respond to ISP (template, explain conduit role)
- If termination imminent: Migrate to new ISP
- Deploy backup Exit (prevent single point of failure)
- Revoke old Exit (update clients)

---

**Risk 7: Regulatory Change (New Law Affects Exits)**

**Likelihood**: Low (stable jurisdictions)
**Impact**: High (Exit illegal in jurisdiction)

**Mitigation**:
- Monitor legal landscape (consult counsel quarterly)
- Deploy Exits in multiple jurisdictions (legal diversity)
- Prepare migration plan (move Exits if needed)

**Detection**:
- Legal counsel alerts (new regulation)
- Operator reports enforcement action

**Response**:
- Consult legal counsel (compliance strategy)
- If Exit illegal: Migrate to legal jurisdiction
- Update policies (transparency, adapt to new law)

---

## PHASE Z EXIT CRITERIA

**Phase Z is COMPLETE when**:

1. **Network Operational** (≥3 months continuous):
   - ✅ ≥10 Relays, ≥5 Exits, ≥20 Clients deployed
   - ✅ Network uptime ≥99.9% (measured weekly)
   - ✅ Zero critical incidents (invariant violations, security breaches)

2. **Behavioral Guarantees Validated**:
   - ✅ All 7 invariants enforced (zero violations, 90 days)
   - ✅ Partition heal verified (real-world partition, <90s recovery)
   - ✅ Revocation effective (test revocation, <5 min ejection)
   - ✅ Admin updates propagate (P0 priority, <30s median)

3. **Operations Sustainable**:
   - ✅ Operators self-sufficient (admin intervention <1x/week)
   - ✅ Diagnostics effective (≥80% issues resolved with `meshx-diag`)
   - ✅ Incident response <2 hours (detection → mitigation)
   - ✅ Operator churn <10% per month (stable community)

4. **Legal/Policy Framework Holds**:
   - ✅ Abuse complaints handled (≥10 complaints, zero escalations)
   - ✅ No legal incidents (no takedowns, seizures, lawsuits)
   - ✅ Privacy maintained (zero PII leaks)

5. **Evidence Gathered**:
   - ✅ Real-world metrics (TTFB, throughput, uptime) published
   - ✅ Failure case studies (≥5 post-mortems)
   - ✅ Operator feedback (≥80% satisfaction, survey n≥10)
   - ✅ Gen 2 roadmap defined (based on Phase Z evidence)

6. **Public Disclosure Prepared**:
   - ✅ Blog post (technical overview, Phase Z results)
   - ✅ Paper (design rationale, validation evidence)
   - ✅ Documentation (public, non-operator-specific)

**If ANY criterion is not met**:
- 🔁 Phase Z continues (iterate, improve)
- ❌ Do NOT proceed to public launch (Gen 2 scope)

---

## PHASE Z → GEN 2 TRANSITION

### What Gen 2 Adds (Based on Phase Z Evidence)

**Gen 2 decisions depend on Phase Z evidence**:
- If abuse is manageable → Gen 2 adds public Exit discovery
- If abuse is severe → Gen 2 adds abuse detection (DPI, rate limits)
- If Relay scaling limits hit → Gen 2 adds hierarchical gossip
- If Client privacy concerns → Gen 2 adds padding, timing obfuscation
- If admin centralization risky → Gen 2 adds threshold signatures

**Gen 2 is NOT automatic**:
- Requires new design lock-in document (DESIGN_LOCKIN_GEN2.md)
- Requires new validation (chaos tests, real-world trials)
- Requires new deployment readiness checklist
- Protocol version 0x0002 (breaks compatibility with Gen 1)

### Timeline

**Phase Z Duration**: 3-6 months (controlled deployment)
**Gen 2 Planning**: Parallel to Phase Z (gather evidence)
**Gen 2 Development**: 6-12 months (after Phase Z complete)
**Gen 2 Deployment**: TBD (depends on Phase Z success)

---

## CONCLUSION

**Phase Z is the bridge between validated design (Phase Y) and real-world deployment**. It is NOT a public launch — it is a **controlled experiment** with trusted operators to validate assumptions and gather evidence.

**Phase Z success means**:
- MESHX works under real internet conditions (not just simulated chaos)
- Operators can deploy and maintain nodes without hand-holding
- Legal/policy framework is sustainable (abuse handling, privacy)
- Evidence exists to make informed Gen 2 decisions

**Phase Z is complete when we can confidently say**:
> "We deployed MESHX to ≥10 operators for ≥3 months. The network stayed up, handled failures gracefully, and met all behavioral guarantees. We know what broke and how to fix it. We have evidence for Gen 2 design decisions."

**After Phase Z**:
- Gen 2 planning (new features, protocol changes)
- OR public launch (if Gen 1 sufficient for target use case)
- OR archive (if evidence shows fundamental issues)

**Phase Z is NOT the end. It is the beginning of MESHX as a real-world system.**

---

**END OF PHASE Z PLAN**

This document defines the path from Phase Y (validation & lock-in) to real-world deployment.
Phase Z is an invite-only, controlled deployment to validate assumptions and gather evidence.

Deploy with discipline. Operate with rigor. Learn from reality.
