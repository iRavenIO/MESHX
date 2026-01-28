# Phase 11 — Client Ecosystem Design

## Canonical Client Taxonomy

| # | Type | Platforms | Mesh Role | Signing Authority | Egress | Audit Level | YubiKey Required |
|---|------|-----------|-----------|-------------------|--------|-------------|-----------------|
| 1a | End User — Mobile | Android, iOS | Initiator only | None | None | Basic | No |
| 1b | End User — Desktop | Linux, macOS, Windows | Initiator only | None | None | Basic | No |
| 2 | Relay Node | Linux, macOS, Windows | Forwarder | None | None | Medium | Recommended |
| 3 | Exit Node | Linux, macOS, Windows | Forwarder + Egress | None | Yes | Full | **Mandatory** |
| 4 | Admin Operator | Linux, macOS, Windows | Offline only | Admin signing key | None | Full (artifact) | **Mandatory** |
| 5 | Observer / Auditor | Linux, macOS, Windows | Read-only consumer | None | None | Consumption | No |

### Role Enforcement Chain

```
Certificate declares role (client / relay / exit / observer)
    ↓
Phase 8 SessionGuard enforces role at compile time
    ↓
Activation pipeline verifies role matches certificate
    ↓
Runtime behavior bounded by role — no override possible
```

Role is not a runtime configuration. It is a certificate-level declaration enforced by Phase 8. A client-role certificate cannot relay. A relay-role certificate cannot exit. Enforcement is structural, not policy-based.

---

## Per-Client Architecture & Invariants

### 1. End User Client (Mobile + Desktop)

**Responsibilities:**
- Initiates data flows through the mesh
- Sends and receives application data via E2E encrypted sessions
- Participates in Phase 8 SessionGuard-governed sessions

**Must never:**
- Relay traffic for other peers
- Egress to the internet
- Discover network topology beyond what Phase 8 provides
- Modify policies or certificates
- Act as authority for any other client
- Operate without an activated enrollment certificate

**Mobile-specific constraints:**
- Role is permanently `client`. Certificate declares this at issuance.
- Identity key stored in device secure enclave where available (iOS Keychain, Android StrongBox)
- No YubiKey integration on mobile (hardware key not portable assumption)
- Encryption-at-rest via device OS encryption (full-disk)

**Desktop-specific:**
- Same role constraints as mobile
- YubiKey optional for identity key (local keystore acceptable)
- Passphrase-protected identity key if no YubiKey

**Failure states:**
- Certificate expired → sessions blocked at Phase 8 handshake
- Identity key lost → re-enrollment required (new artifact from admin)
- Activation store corrupted → startup fails explicitly, no silent fallback

---

### 2. Relay Node

**Responsibilities:**
- Forwards encrypted traffic between peers
- Performs hop-level AEAD decryption to extract next-hop routing token
- Decrements TTL and forwards or drops
- Maintains medium-depth audit log (hop events, not content)

**Must never:**
- Inspect E2E encrypted payload content
- Make routing decisions beyond hop header instructions
- Egress to the internet
- Cache or store application data
- Claim authority over peers

**Key design point:** Relay sees only hop-level metadata (next-hop token, TTL, chunk sequence). The E2E ciphertext is opaque. The relay cannot distinguish between traffic types, destinations, or content. This is structural — the relay does not have the E2E key.

**Failure states:**
- Certificate expired → stops forwarding; existing sessions drain; new ones rejected
- Peer sends malformed hop header → packet dropped; rejection logged
- Admin panel unreachable → relay continues forwarding (panel is observation only, not control)

---

### 3. Exit Node

**Responsibilities:**
- Egress point to the internet
- Decrypts E2E layer to obtain destination address (not application content for inspection)
- Establishes outbound connection to destination
- Maintains full tamper-evident audit log of all egress events
- Reports health status including audit integrity

**Must never:**
- Inspect application-layer content beyond what is necessary to establish the connection
- Cache user data or application payloads
- Make policy decisions about what traffic to allow (policy is in the admin-signed profile)
- Continue egress if audit system fails — **this is an absolute fail-closed rule**
- Operate without an activated exit certificate

**Fail-closed rule (enforced, not aspirational):**
```
IF audit_log.writable == false THEN
    egress.stop()          // Immediate
    sessions.drain()       // Graceful
    panel.status = CRITICAL
    // No fallback. No "best effort". No silent continuation.
```

**Failure states:**
- Certificate expired → egress stops immediately
- Audit log unwritable → **ALL EGRESS STOPS. CRITICAL status.**
- Destination unreachable → error returned to flow initiator; attempt logged; no retry
- Profile policy violation → connection refused; event logged

---

### 4. Admin Operator Client

**Responsibilities:**
- Produces signed artifacts (enrollment, revocation, profiles, rotation bridges)
- The sole source of authority in the system
- Operates exclusively offline — no mesh participation
- Interfaces with YubiKey for signing operations

**Must never:**
- Connect to the mesh network
- Modify any runtime state on any node
- Deploy artifacts automatically
- Produce artifacts without operator-present confirmation (YubiKey touch or session auth)
- Reuse signing keys for encryption

**Operator workflow:**
```
Operator → meshx-admin CLI → Intent Construction
    → Validation (fail-fast)
    → YubiKey Touch (confirmation gate)
    → Signing (YubiKey PIV)
    → Artifact Output (JSON file)
    → Manual Distribution (operator responsibility)
```

**Failure states:**
- YubiKey not present → NO-GO. No artifacts produced. No fallback.
- YubiKey touch timeout → action aborted; no artifact; audit logged
- YubiKey locked (PIN failures) → NO-GO until PIN reset (requires physical security procedure)
- Signing key compromised → rotate via dual-signature bridge from air-gapped backup

---

### 5. Observer / Auditor Client

**Responsibilities:**
- Consumes metrics, audit logs, and health snapshots
- Provides read-only visibility into system state
- Supports compliance review and incident investigation

**Must never:**
- Sign anything
- Modify any system state
- Influence routing, policy, or session behavior
- Present stale data without explicit staleness indication

**Staleness guarantee:**
Every snapshot carries a `TakenAt` timestamp. If cached data exceeds a configurable staleness threshold (default: 5 minutes), the interface displays a prominent warning. Stale data is never presented as current. The threshold is operator-configurable but cannot be set to infinity.

**Failure states:**
- Connection to observed node lost → shows last-known snapshot with staleness timestamp
- Staleness exceeds threshold → explicit warning displayed; data marked as stale
- Observer certificate expired → read access revoked; re-enrollment required

---

## Trust Boundary Matrix

| Client Type | Trusts | Does NOT Trust | Compromise Blast Radius |
|-------------|--------|----------------|------------------------|
| End User | Admin-signed enrollment cert; Phase 8 SessionGuard; own identity key | Peer identity claims (verified via handshake); network topology; other clients' software | **Bounded.** Attacker gains one session. Cannot relay, exit, or sign. Cert revocation stops participation within one gossip cycle. |
| Relay | Admin-signed relay cert; Phase 8 SessionGuard; hop-level routing | Payload content (structurally opaque); peer identity beyond verified handshake; destination addresses | **Bounded.** Attacker can forward opaque blobs but cannot inspect content or egress. Cert revocation stops forwarding. |
| Exit | Admin-signed exit cert; Phase 8 SessionGuard; audit log integrity | Application content (not inspected); peer routing decisions; unauthenticated egress | **Bounded with audit.** Attacker gains egress but audit trail is tamper-evident. Cert revocation stops egress. Audit failure triggers immediate stop. |
| Admin Operator | YubiKey-resident signing key; offline artifact pipeline | Network (zero connection); runtime state; other clients' software | **CRITICAL.** Compromise grants artifact-signing authority. Mitigated by: touch-required YubiKey, air-gapped dual-custody backup, key rotation capability, session time budgets. |
| Observer | Admin-signed observer cert; read-only snapshots | Any write path; signing authority; live system state | **Minimal.** Read-only access to metrics and audit. Cannot influence behavior. |

### Cross-Client Trust Rules

1. No client trusts another client's identity claim without Phase 8 handshake verification.
2. No client trusts another client's software or configuration.
3. Trust flows exclusively through admin-signed artifacts, distributed offline, activated locally.
4. No client holds another client's key material. Keys never leave their origin.
5. No runtime authority exists between clients. Peers are equal participants bounded by Phase 8.

---

## Failure Mode Table

| Client | Condition | Behavior | Visibility | Enforcement Point |
|--------|-----------|----------|------------|-------------------|
| End User | Cert expired | Sessions blocked at handshake | Panel: EXPIRED status | Phase 8 SessionGuard |
| End User | Identity key lost | Cannot prove identity; re-enroll required | CLI error on any action | Phase 8 handshake |
| End User | Activation store corrupted | Startup fails | Explicit startup error | Activation package init |
| Relay | Cert expired | Forwarding stops; sessions drain | Panel: EXPIRED | Phase 8 SessionGuard |
| Relay | Malformed hop header | Packet dropped; rejection logged | Audit log entry | Hop header parser |
| Relay | Peer disconnects mid-forward | Session terminates; in-flight drops logged | Audit log entry | Phase 8 session layer |
| Exit | Cert expired | Egress stops immediately | Panel: EXPIRED | Phase 8 SessionGuard |
| Exit | **Audit log unwritable** | **ALL EGRESS STOPS. CRITICAL.** | Panel: CRITICAL; operator alert | Exit audit enforcer |
| Exit | Destination unreachable | Error to initiator; attempt logged; no retry | Audit log + flow error | Egress handler |
| Exit | Profile policy violation | Connection refused; event logged | Audit log entry | Profile enforcer |
| Admin Op | YubiKey not present | NO-GO. No artifacts produced | CLI error | Signing gate |
| Admin Op | Touch timeout | Action aborted; no artifact; audit logged | Pipeline: CONFIRMATION_DENIED | Confirmation gate |
| Admin Op | YubiKey locked | NO-GO until physical reset | CLI error with lockout status | YubiKey driver |
| Admin Op | Signing key compromised | Rotate via dual-sig bridge from backup | All nodes must activate rotation | Rotation pipeline |
| Observer | Connection lost | Last-known snapshot shown with staleness | Staleness warning | Snapshot cache |
| Observer | Staleness > threshold | Explicit warning; data marked stale | Prominent UI warning | Staleness checker |
| Observer | Cert expired | Read access revoked | Panel: EXPIRED | Phase 8 SessionGuard |
| Any | Phase 8 SessionGuard violation | Session terminated immediately | Audit log | Compile-time enforced |

**Global rule:** All failures are explicit, observable, and logged. No client silently degrades. Every failure has a defined operator-visible state.

---

## Operator Interaction Summary

| Action | Tool | Confirmation | Frequency |
|--------|------|--------------|-----------|
| Enroll new node | `meshx-admin issue` | YubiKey touch (session-auth for batch ≤ 10) | Per node per lifecycle |
| Revoke node | `meshx-admin revoke` | YubiKey touch (per-action, mandatory) + ack phrase | Incident response |
| Sign profile | `meshx-admin sign-profile` | YubiKey touch (session-auth) | Policy changes |
| Rotate admin key | `meshx-admin rotate-key` | YubiKey touch (per-action) on both old and new keys | Scheduled / incident |
| Distribute artifact | Manual (USB / secure file transfer) | Physical operator action | Per artifact |
| Activate on node | `meshx-activate activate` | Operator identity declaration | Per node per artifact |
| Monitor | Admin panel (127.0.0.1:8080) | None (read-only) | Continuous |
| Verify artifact | `meshx-admin verify` | None (read-only) | Ad-hoc |
| Observe metrics | Observer client | None (read-only, cert required) | Continuous |
| Decommission node | Revoke + distribute to all | YubiKey touch + ack | End of lifecycle |

---

## Explicit Non-Goals (Client-Side)

1. **No topology discovery.** Clients do not map the mesh. Routing is Phase 8's domain.
2. **No policy decisions by clients.** Policy is in admin-signed profiles. Clients enforce, not decide.
3. **No learning or adaptation.** Behavior is deterministic, bounded by certificates and profiles.
4. **No client autonomy.** Every consequential action requires operator intent.
5. **No mobile relay or exit.** Mobile clients are participants only. Role is certificate-enforced.
6. **No peer-pushed updates.** Updates are operator-distributed artifacts only.
7. **No cached trust decisions.** Trust is re-verified on every session via Phase 8 handshake.
8. **No silent degradation.** Every failure is explicit, observable, and logged.
9. **No convenience features that weaken offline control.** Auto-renew, auto-activate, background sync are forbidden.
10. **No shared key material.** Each operator has a distinct key. No key sharing.
11. **No unaudited egress.** Exit nodes log all egress. Audit failure stops egress.
12. **No key reuse across purposes.** Signing key ≠ encryption key ≠ identity key. Separation is structural.
