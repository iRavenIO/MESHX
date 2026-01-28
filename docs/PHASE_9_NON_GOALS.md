# Phase 9: Client Systems - EXPLICIT NON-GOALS

**Date**: 2026-01-27
**Phase**: 9 (Client Systems & Operator Interfaces)
**Status**: Design Phase

---

## Purpose

This document explicitly lists what Phase 9 WILL NOT do to prevent scope creep, maintain Phase 8 guarantees, and avoid centralization.

**Core Principle**: Phase 9 adapts to Phase 8, NOT the other way around.

---

## 1. No Modifications to Phase 8 Core

### ❌ Non-Goal: Change SessionGuard Logic

**What we will NOT do**:
- Modify `SessionGuard.AdmitSession()` to accept client preferences
- Add client-requested exceptions to admission checks
- Allow clients to disable identity verification

**Why**: SessionGuard is fail-closed enforcement. Client preferences must NOT affect security decisions.

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
func (sg *SessionGuard) AdmitSession(nodeID NodeID, clientPrefs *ClientPreferences) error {
    if clientPrefs.SkipCertificateCheck {  // ❌ NO! Client cannot skip checks
        return nil
    }
    // ...
}
```

**What we WILL do instead**: Clients use Phase 8 API as-is. No customization.

---

### ❌ Non-Goal: Expose Phase 8 Internal State

**What we will NOT do**:
- Export `SessionGuard` struct
- Provide getters for `activeSessions` map
- Allow clients to read recovery manager state

**Why**: Internal state is private by design. Exposing it creates bypass opportunities.

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
func (n *Node) GetSessionGuard() *SessionGuard {  // ❌ NO! SessionGuard is private
    return n.sessionGuard
}
```

**What we WILL do instead**: Clients use exported API only (`GetActivePeers()`, `Start()`, etc.)

---

### ❌ Non-Goal: Make Metrics Configurable by Clients

**What we will NOT do**:
- Allow clients to disable Phase 8 metrics
- Let clients change metric labels
- Let clients inject custom metrics into Phase 8 namespace (`meshx_*`)

**Why**: Metrics are observability into Phase 8 core. Clients cannot manipulate enforcement observability.

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
func (n *Node) DisableMetrics(metricName string) {  // ❌ NO! Metrics are immutable
    metrics.Disable(metricName)
}
```

**What we WILL do instead**: Clients can emit their OWN metrics in separate namespace (`client_*`)

---

## 2. No Centralization

### ❌ Non-Goal: Central Coordination Server

**What we will NOT do**:
- Build a central server for client registration
- Require clients to check-in with a central authority
- Create a global peer directory

**Why**: MESHX is serverless by design. No single point of failure.

**Example of what to AVOID**:
```
❌ AVOID THIS ARCHITECTURE:

┌──────────┐     ┌──────────┐     ┌──────────┐
│ Client A │────▶│ Central  │◀────│ Client B │
└──────────┘     │ Registry │     └──────────┘
                 └──────────┘
                      │
                      ▼
               Single Point
               of Failure
```

**What we WILL do instead**: Clients discover peers via Phase 8 recovery (cache + suggestions)

---

### ❌ Non-Goal: Central Metrics Aggregation

**What we will NOT do**:
- Require clients to push metrics to central collector
- Build a global metrics dashboard showing all clients
- Create network-wide topology visualization

**Why**:
1. Topology leakage (adversary sees full network)
2. Single point of failure
3. Privacy violation (client locations revealed)

**Example of what to AVOID**:
```
❌ AVOID THIS:

All clients → Central Prometheus → Global dashboard
               (sees everything)
```

**What we WILL do instead**:
- Each client exports metrics locally
- Operators scrape their OWN clients only
- No global aggregation

---

### ❌ Non-Goal: Central Policy Distribution

**What we will NOT do**:
- Build a policy server that pushes updates to clients
- Require clients to poll for policy changes
- Implement dynamic policy updates from central source

**Why**: Admin updates are gossip-disseminated (Phase 8). No central dependency.

**Example of what to AVOID**:
```
❌ AVOID THIS:

Policy Server → REST API → Clients poll for updates
```

**What we WILL do instead**: Clients receive admin updates via Phase 8 gossip (already implemented)

---

## 3. No Autonomy or Learning Systems

### ❌ Non-Goal: Autonomous Enforcement Decisions

**What we will NOT do**:
- Allow clients to autonomously revoke certificates
- Build ML models that predict "suspicious" peers
- Implement client-side reputation scoring that affects admission

**Why**: Enforcement decisions MUST come from admin (human authority), not algorithms.

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
func (c *Client) AnalyzePeerBehavior(nodeID NodeID) {
    if c.mlModel.Predict(nodeID) == "malicious" {
        c.node.RevokePeer(nodeID)  // ❌ NO! Only admin can revoke
    }
}
```

**What we WILL do instead**: Clients OBSERVE metrics, ALERT operators, operators make decisions.

---

### ❌ Non-Goal: Adaptive Profiles

**What we will NOT do**:
- Build profiles that change behavior based on network conditions
- Implement "smart" profiles that adjust gossip rate dynamically
- Create profiles that learn from metrics

**Why**: Behavior must be deterministic and operator-controlled, not adaptive.

**Example of what to AVOID**:
```json
❌ AVOID THIS PROFILE:

{
  "gossip": {
    "fanout": "adaptive",  // ❌ NO! Must be fixed integer
    "interval_ms": {
      "learn_from_network": true  // ❌ NO! Must be static
    }
  }
}
```

**What we WILL do instead**: Profiles are static JSON, operator switches between `normal` and `crisis` manually.

---

### ❌ Non-Goal: Automated Remediation

**What we will NOT do**:
- Automatically restart clients on high denial rate
- Automatically revoke certificates on anomalous metrics
- Automatically switch profiles based on metrics

**Why**: Automation can be exploited (adversary triggers false positives → DoS).

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
if metrics.DenialRate() > threshold {
    client.Restart()  // ❌ NO! Adversary can trigger this
}
```

**What we WILL do instead**: Clients ALERT operators, operators take manual action.

---

## 4. No Blockchain or Consensus

### ❌ Non-Goal: Consensus on Admin Updates

**What we will NOT do**:
- Require clients to vote on admin updates
- Build Byzantine consensus for certificate issuance
- Implement PoW/PoS for update validation

**Why**: Admin is the authority. No democratic voting on security policy.

**Example of what to AVOID**:
```
❌ AVOID THIS:

Admin issues update → Clients vote (51% required) → Update applied
                     (Byzantine adversary can block)
```

**What we WILL do instead**: Admin signs update → Gossip disseminates → Clients verify signature → Applied immediately

---

### ❌ Non-Goal: Distributed Ledger

**What we will NOT do**:
- Store certificates in a blockchain
- Build a Merkle chain of admin updates (beyond Phase 8 SUH)
- Require clients to mine blocks

**Why**: SUH (Signed Update History) already provides tamper-evident history. Blockchain adds cost without benefit.

**What we WILL do instead**: Use Phase 8 SUH (lightweight Merkle root in admin batches)

---

## 5. No Complex Cryptography

### ❌ Non-Goal: Homomorphic Encryption

**What we will NOT do**:
- Implement homomorphic encryption for metrics
- Build zero-knowledge proofs for identity
- Use advanced crypto beyond Ed25519, AES-256-GCM, HKDF

**Why**: Complexity increases attack surface. Standard crypto is sufficient.

**What we WILL do instead**: Use battle-tested primitives (Ed25519, AES-256-GCM, PBKDF2)

---

### ❌ Non-Goal: Post-Quantum Cryptography (Phase 9)

**What we will NOT do**:
- Replace Ed25519 with post-quantum signatures (Dilithium, Sphincs+)
- Implement lattice-based encryption

**Why**: Post-quantum migration is a Phase 10+ concern. Phase 9 uses existing Phase 8 crypto.

**Note**: Post-quantum readiness is IMPORTANT, but not in Phase 9 scope.

---

## 6. No Web-Based Public Admin Panel

### ❌ Non-Goal: Admin Panel as a Web Service

**What we will NOT do**:
- Expose admin panel on `0.0.0.0:8080` (network-accessible)
- Build admin panel with OAuth/SSO login
- Create multi-operator web UI with role-based access

**Why**: Network-exposed admin panel is a huge attack surface.

**Example of what to AVOID**:
```yaml
❌ AVOID THIS CONFIG:

admin_panel:
  bind: "0.0.0.0:8080"  # ❌ NO! Exposed to network
  auth: "oauth"          # ❌ NO! Requires internet
```

**What we WILL do instead**: Admin panel runs on `localhost:8080` only, accessible via SSH tunnel if remote access needed.

---

### ❌ Non-Goal: Admin Panel Mobile App

**What we will NOT do**:
- Build iOS/Android admin panel app
- Create remote admin control via mobile

**Why**: Mobile devices are high-risk (loss, theft, malware).

**What we WILL do instead**: Admin panel is desktop-only, local-only.

---

## 7. No Real-Time Telemetry Streaming

### ❌ Non-Goal: Live Metrics Streaming to Admin Panel

**What we will NOT do**:
- Stream metrics from all clients to admin panel in real-time
- Build websocket connections for live updates
- Create "God view" dashboard showing all clients

**Why**:
1. Centralization (admin panel becomes single point of failure)
2. Topology leakage (admin sees full network topology)
3. Real-time dependency (clients cannot function if admin panel is down)

**Example of what to AVOID**:
```
❌ AVOID THIS:

Clients ──ws://──▶ Admin Panel (Live Dashboard)
                   "God View" of entire network
```

**What we WILL do instead**: Admin panel queries Prometheus (pull model), shows only local client metrics.

---

### ❌ Non-Goal: Log Aggregation Service

**What we will NOT do**:
- Require clients to push logs to central Elasticsearch/Loki
- Build centralized log analysis
- Create SIEM integration requiring all logs to central server

**Why**: Same as metrics—centralization and topology leakage.

**What we WILL do instead**: Clients log locally, operators collect their OWN client logs via standard tools (rsyslog, journald).

---

## 8. No Client-to-Client Admin Control

### ❌ Non-Goal: Peer-Initiated Revocation

**What we will NOT do**:
- Allow clients to request revocation of other clients
- Build peer reputation that affects other peers' admission
- Implement "report abuse" button in client

**Why**: Only admin has authority to revoke. Clients are untrusted.

**Example of what to AVOID**:
```go
// ❌ NEVER DO THIS
func (c *Client) ReportMaliciousPeer(nodeID NodeID) {
    c.SendRevocationRequest(nodeID)  // ❌ NO! Client cannot revoke
}
```

**What we WILL do instead**: Clients can log anomalies, operator reviews logs, operator revokes if needed.

---

### ❌ Non-Goal: Federated Admin

**What we will NOT do**:
- Allow multiple admins with overlapping authority
- Build admin hierarchies (super-admin, sub-admin)
- Create federated trust domains

**Why**: Single admin model is simpler and sufficient for Phase 9.

**Note**: Federation is a Phase 10+ consideration for large deployments.

---

## 9. No Performance Tuning of Phase 8

### ❌ Non-Goal: Optimize Phase 8 Core for Client Workloads

**What we will NOT do**:
- Profile Phase 8 core and refactor for client performance
- Change SessionGuard cache sizes to optimize for client patterns
- Modify recovery timing to match client preferences

**Why**: Phase 8 is FROZEN. Performance tuning is Phase 10+ (if needed).

**What we WILL do instead**: Clients adapt to Phase 8 performance characteristics as-is.

---

### ❌ Non-Goal: Client-Specific Code Paths in Phase 8

**What we will NOT do**:
- Add `if client.Type == "mobile" { ... }` conditionals in Phase 8
- Create Phase 8 functions that behave differently for different client types

**Why**: Phase 8 is client-agnostic. All enforcement is uniform.

---

## 10. No Feature Creep from User Requests

### ❌ Non-Goal: "Could You Add Just This One Thing?"

**What we will NOT do**:
- Add features beyond Phase 9 sprint plan
- Implement "quick wins" that bypass design process
- Accept PRs that modify Phase 8 core

**Why**: Discipline prevents scope creep and security regressions.

**Process for New Features**:
1. User requests feature
2. Evaluate against Phase 9 goals
3. If in scope: Add to sprint backlog
4. If out of scope: Defer to Phase 10+
5. If violates non-goals: **Reject**

**Example**:
```
User: "Can we add a config flag to skip certificate checks for testing?"
Answer: ❌ NO. This violates "No Modifications to Phase 8 Core" and "No client-requested exceptions to admission checks."
```

---

## 11. No Premature Optimization

### ❌ Non-Goal: Scale to 1 Million Clients (Phase 9)

**What we will NOT do**:
- Optimize for 1M+ clients in Phase 9
- Build sharded metrics storage
- Implement distributed admin panel

**Why**: Phase 9 targets 100-1000 clients. Scaling is Phase 10+ concern.

**What we WILL do instead**: Implement simple, correct solutions. Optimize in Phase 10 if needed.

---

### ❌ Non-Goal: Sub-Millisecond Metrics Latency

**What we will NOT do**:
- Optimize metrics emission to sub-1ms latency
- Build custom metrics format to reduce overhead

**Why**: Phase 8 benchmarks show ~440 ns/op overhead (<0.1%). Good enough.

**What we WILL do instead**: Use existing Phase 8 metrics as-is.

---

## 12. No External Dependencies Beyond Core Stack

### ❌ Non-Goal: Third-Party Identity Providers

**What we will NOT do**:
- Integrate with OAuth (Google, GitHub)
- Use LDAP for identity
- Support SAML authentication

**Why**: MESHX uses Ed25519 certificates (Phase 8). No external auth dependencies.

---

### ❌ Non-Goal: Third-Party Key Management Systems (Phase 9)

**What we will NOT do**:
- Integrate with AWS KMS, HashiCorp Vault, Azure Key Vault
- Require cloud services for key storage

**Why**: Phase 9 uses local AES-256-GCM key storage. Cloud KMS is Phase 10+ enhancement.

**Note**: Operator CAN use their own KMS if they want, but it's not required or integrated.

---

## 13. No Client Diversity Requirements

### ❌ Non-Goal: Multiple Client Implementations (Phase 9)

**What we will NOT do**:
- Build reference clients in Rust, Python, JavaScript
- Define client protocol specification for third-party implementations
- Support heterogeneous client ecosystem

**Why**: Phase 9 delivers ONE reference client (Go). Diversity is Phase 10+.

**What we WILL do instead**: Deliver stable, well-tested Go client.

---

### ❌ Non-Goal: Client Plugin System

**What we will NOT do**:
- Build plugin architecture for clients
- Allow third-party extensions
- Support dynamic module loading

**Why**: Plugins increase attack surface. Static binary is safer.

---

## 14. No Backward Compatibility (Phase 9)

### ❌ Non-Goal: Support Pre-Phase-9 Clients

**What we will NOT do**:
- Maintain compatibility with hypothetical pre-Phase-9 clients
- Support deprecated enrollment formats
- Build migration tooling for non-existent legacy clients

**Why**: Phase 9 is the FIRST client implementation. No legacy to support.

**Note**: Backward compatibility becomes relevant in Phase 10+ when updating Phase 9 clients.

---

## 15. No Scope Expansion Mid-Sprint

### ❌ Non-Goal: Change Sprint Goals After Sprint Start

**What we will NOT do**:
- Add new deliverables to active sprint
- Change acceptance criteria mid-sprint
- Merge "just one more feature" into current sprint

**Why**: Scope discipline ensures quality and predictability.

**Process**:
- New ideas → Backlog (not current sprint)
- Urgent bugs → Hotfix process (not sprint bloat)
- Feedback → Next sprint planning

---

## Summary of Non-Goals

| Category | Non-Goal | Why |
|----------|----------|-----|
| Phase 8 Core | Modify enforcement logic | Preserve zero-trust guarantees |
| Phase 8 Core | Expose internal state | Prevent bypass opportunities |
| Phase 8 Core | Make metrics configurable | Protect observability integrity |
| Centralization | Central coordination server | No single point of failure |
| Centralization | Central metrics aggregation | Prevent topology leakage |
| Centralization | Central policy distribution | Use Phase 8 gossip |
| Autonomy | Autonomous enforcement | Only admin makes decisions |
| Autonomy | Adaptive profiles | Deterministic behavior required |
| Autonomy | Automated remediation | Prevent exploit-triggered DoS |
| Consensus | Vote on admin updates | Admin is authority |
| Consensus | Blockchain/ledger | SUH is sufficient |
| Cryptography | Homomorphic encryption | Unnecessary complexity |
| Cryptography | Post-quantum (Phase 9) | Defer to Phase 10+ |
| Admin Panel | Network-exposed service | Huge attack surface |
| Admin Panel | Mobile app | High-risk devices |
| Telemetry | Real-time metrics streaming | Centralization + topology leakage |
| Telemetry | Log aggregation service | Same as metrics |
| Client Control | Peer-initiated revocation | Only admin can revoke |
| Client Control | Federated admin | Single admin model sufficient |
| Performance | Optimize Phase 8 for clients | Phase 8 is frozen |
| Performance | Client-specific code paths | Phase 8 is client-agnostic |
| Feature Creep | "Just one thing" additions | Discipline prevents regressions |
| Optimization | Scale to 1M clients (Phase 9) | Target 100-1000 clients |
| Optimization | Sub-ms metrics latency | Current overhead acceptable |
| Dependencies | Third-party identity (OAuth) | Ed25519 certificates only |
| Dependencies | Cloud KMS (Phase 9) | Local key storage sufficient |
| Diversity | Multiple client languages | Single Go client for Phase 9 |
| Diversity | Plugin system | Static binary safer |
| Compatibility | Support pre-Phase-9 clients | No legacy exists |
| Scope | Change sprint goals mid-sprint | Scope discipline |

---

## How to Use This Document

### For Developers:
- When implementing Phase 9 features, check this list FIRST
- If your PR touches Phase 8 core → **REJECT**
- If your PR adds autonomy/learning → **REJECT**
- If your PR centralizes architecture → **REJECT**

### For Operators:
- When requesting features, check this list
- If your request is a non-goal → Defer to Phase 10+ or reject
- If your request violates Phase 8 guarantees → **REJECT**

### For Reviewers:
- PRs that violate non-goals should be rejected in code review
- Non-goals are not negotiable (they protect Phase 8 guarantees)
- If a non-goal should be reconsidered → Formal design proposal required

---

## When Non-Goals Become Goals (Phase 10+)

Some non-goals are temporary (Phase 9 only) and MAY become goals in future phases:

**Potential Phase 10+ Goals**:
- Post-quantum cryptography migration
- HSM/TPM integration for key storage
- Multi-signature admin keys
- Device attestation (TPM-based)
- Federated admin (multi-organization deployments)
- Client diversity (Rust, Python implementations)

**Process for Reconsidering Non-Goals**:
1. Formal design proposal
2. Threat model update
3. Proof that Phase 8 guarantees remain intact
4. Approval from core team
5. Addition to Phase 10+ sprint plan

---

## Conclusion

Phase 9 non-goals exist to:

1. ✅ **Protect Phase 8 guarantees** (zero-trust, fail-closed, serverless)
2. ✅ **Prevent scope creep** (deliver focused, high-quality client systems)
3. ✅ **Avoid centralization** (no single point of failure)
4. ✅ **Maintain simplicity** (standard crypto, deterministic behavior)

**When in doubt**: If a feature is not in the Phase 9 sprint plan, it's a **non-goal**.

---

**Phase 9 Design Deliverables Status**:

1. ✅ Phase 9 Architecture Overview (`PHASE_9_ARCHITECTURE.md`)
2. ✅ Component Breakdown (included in Architecture)
3. ✅ Threat Model (Client-Focused) (`PHASE_9_THREAT_MODEL.md`)
4. ✅ Phase 9 Sprint Plan (`PHASE_9_SPRINT_PLAN.md`)
5. ✅ Explicit Non-Goals (`PHASE_9_NON_GOALS.md`) **← This Document**

**Status**: Phase 9 design is COMPLETE. Ready for implementation approval.

---

**Next Steps**:
1. Review Phase 9 design documents (Architecture, Threat Model, Sprint Plan, Non-Goals)
2. Approve Phase 9 for implementation
3. Begin Sprint 1: Client Bootstrap & Identity
