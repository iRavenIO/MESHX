# Phase 11 — Design Package Summary

Phase 11 defines the complete client ecosystem for MESHX: five distinct node types (End User, Relay, Exit, Admin Operator, Observer), each with role-enforced boundaries, purpose-bound key hierarchies, and explicit failure semantics. The design is IMPLEMENTATION-READY — all architectural questions are resolved, all key separation and touch policies are formalized, and the sprint plan maps directly to the design contracts.

---

## Document Index

| Document | Purpose | Key Sections |
|----------|---------|--------------|
| `PHASE_11_CLIENT_ECOSYSTEM.md` | Canonical taxonomy of all client types, per-client invariants, trust boundaries, failure modes | Taxonomy, Per-Client Architecture, Trust Boundary Matrix, Failure Mode Table, Non-Goals |
| `PHASE_11_KEYS_AND_YUBIKEY.md` | Complete key hierarchy, YubiKey slot allocation, touch policy matrix, operational constraints, threat model | Key Hierarchy, Slot Allocation, Touch Policy, Session Auth Rules, Fallback Policy |
| `PHASE_11_ARTIFACT_TYPES.md` | All 5 artifact types with payload schemas, verification rules, activation rules, lifecycle | Per-Artifact Specification, Broadcast vs Targeted, Lifecycle Diagram |
| `PHASE_11_IMPLEMENTATION_PLAN.md` | 4-sprint implementation roadmap with deliverables, acceptance criteria, risk register | Sprint Plans, Go/No-Go Checklist, Risk Register |

---

## Resolved Questions

| # | Question | Resolution |
|---|----------|------------|
| A | YubiKey touch policy — when is touch required? | Touch policy is per-slot (9A = always touch). Session-auth is a per-session allowance (5 min, ≤ 10 artifacts) for routine artifact types. Touch-per-action is mandatory for revocation, rotation, and bridge signing. No CLI bypass. |
| B | Admin signing key vs encryption key separation | Signing = Ed25519 (YubiKey PIV 9A). Encryption = ephemeral X25519 DH (no persistent key). Algorithm mismatch makes reuse structurally impossible. No persistent encryption public key exists — DH is performed live. |
| C | YubiKey operational limits | Throughput: ~200 sign/min (no practical limit for artifact production). Batch: ≤ 10 per session, structural limit. Timeout: 30s touch wait, then abort. Fallback: NO-GO unless steering-authorized break-glass (governance procedure, not software feature). |

---

## Frozen Decisions

1. **Role is certificate-bound, not configurable.** A client-role certificate cannot relay. Enforcement is structural (Phase 8 SessionGuard compile-time + activation pipeline verification).

2. **Five client types are exhaustive.** End User (Mobile/Desktop), Relay, Exit, Admin Operator, Observer. No hybrid roles. No runtime role switching.

3. **YubiKey PIV slot allocation is fixed.** 9A = admin signing (touch-required). 9B = rotation grace holding. 9C = node identity (no-touch). 9D = reserved. Reassignment requires factory reset.

4. **Session-authenticated signing: 5-minute window, ≤ 10 artifacts.** Applies to CERT_ISSUANCE and PROFILE_SIGNING only. Cannot be extended at runtime.

5. **Touch-per-action artifacts: CERT_REVOCATION, KEY_ROTATION, DUAL_SIG_BRIDGE.** Each requires individual YubiKey touch. No session-auth exception.

6. **Dual-custody backup YubiKey is the sole recovery path.** Software fallback for admin signing does not exist (break-glass is governance, not software).

7. **Exit node audit failure is fail-closed.** `audit_log.writable == false` → all egress stops immediately. No best-effort continuation. No operator override at runtime.

8. **Encryption is ephemeral DH only.** No persistent encryption keys at application layer. Forward secrecy is structural. No encryption public key distribution mechanism needed.

9. **Identity key loss is irrecoverable.** Lost YubiKey 9C or corrupted keystore → node cannot rejoin. Admin must issue new enrollment for new hardware.

10. **Revocation is permanent and broadcast-required.** No un-revoke. Distribution failure is operator responsibility — system does not guarantee delivery.

11. **Observer staleness threshold is configurable but bounded.** Default 5 minutes. Cannot be set to infinity. Stale data is never presented as current.

12. **Policy version is monotonic.** Lower or equal policy_version on PROFILE_SIGNING activation is rejected. No rollback path.

13. **Artifact ingestion is idempotent on IntentHash.** Duplicate IntentHash is rejected at the STRUCTURE stage. Not an error — a no-op with audit log entry.

14. **Phase 10 activation pipeline is frozen and reused.** Phase 11 composes with it (activation_bridge.go), does not modify it.

15. **meshx-activate is a standalone binary.** Not a subcommand of meshx-client or meshx-admin. Separate compilation unit, separate concerns.
