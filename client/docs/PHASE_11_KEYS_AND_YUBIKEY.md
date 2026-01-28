# Phase 11 — Keys & YubiKey Policy

## Key Hierarchy

Every cryptographic identity in the MESHX system is purpose-bound. No key material serves two functions. Separation is structural — enforced by type system and protocol, not by convention or documentation.

```
Admin Signing Key          (Ed25519, YubiKey PIV slot 9A — TOUCH-REQUIRED)
    │
    ├── signs ──► Enrollment artifacts
    ├── signs ──► Revocation artifacts
    ├── signs ──► Profile artifacts
    └── signs ──► Rotation bridge (old-key half)

Node Identity Key           (Ed25519, YubiKey PIV slot 9C or local keystore)
    │
    ├── proves identity at Phase 8 handshake
    └── binds NodeID = H(identityPub) — deterministic, immutable

Session Key                 (X25519 ephemeral DH, derived per-session)
    │
    ├── derived via QUIC exporter + session nonce
    └── never stored — exists only for session lifetime

E2E Encryption Key          (X25519 ephemeral DH, derived per-flow)
    │
    ├── negotiated in FlowSetup handshake (Client ↔ Exit)
    └── never leaves the two endpoints — relays never see it

Encryption-at-Rest Key      (device OS managed — iOS Keychain / Android StrongBox / LUKS)
    │
    └── protects identity key store on disk — not application-managed
```

### Key Separation Rules (enforced)

| Rule | Statement | Enforcement |
|------|-----------|-------------|
| 1 | Admin signing key ≠ node identity key | Different PIV slots; different key lifecycle; different trust model |
| 2 | Signing key ≠ encryption key | Ed25519 (signing) vs X25519 (encryption); algorithm mismatch prevents reuse |
| 3 | Session key ≠ flow E2E key | Session key is per-neighbor-pair; E2E key is per-flow; different derivation |
| 4 | Identity key ≠ session key | Identity key is long-lived; session key is ephemeral; separate derivation |
| 5 | No key is ever exported from YubiKey | PIV operations happen on-device; only signatures/proofs leave the hardware |

---

## YubiKey Slot Allocation

MESHX uses YubiKey5 PIV interface exclusively. Slots are statically assigned by role. Reassignment requires factory reset (physical security procedure).

| PIV Slot | Assigned To | Touch Policy | Rotation Lifecycle | Holds |
|----------|-------------|--------------|--------------------|----|
| 9A (Signature) | Admin signing key | **TOUCH-REQUIRED** on every sign operation | Rotate via dual-signature bridge; old key stays in grace slot 9B | Ed25519 private key |
| 9B (Key Management) | Rotation bridge slot — temporary holding for old admin key during grace period | No touch (internal query only) | Cleared by explicit operator action after grace expires | Ed25519 private key (retired) |
| 9C (Card Auth) | Node identity key | No touch (automated handshake) | Rotate only via re-enrollment (new artifact from admin) | Ed25519 private key |
| 9D (Reserved) | Unassigned | N/A | Reserved for future expansion (e.g., attestation key) | — |

### Slot Invariants

1. Slot 9A is the only slot used for artifact signing. All admin actions flow through 9A.
2. Slot 9B exists solely to hold the retiring key during dual-signature grace periods. It is never used for new signing.
3. Slot 9C is the node's identity. It is set once at enrollment and never changed without full re-enrollment.
4. Touch policy is per-slot, not per-action. Slot 9A always requires touch. Slot 9C never does. There is no runtime override.

---

## Touch Policy Matrix

Touch requirement is determined by the **slot**, not the artifact type. Since all artifact signing flows through slot 9A, all signing operations require touch.

Session-authenticated mode is a **per-session allowance** that replaces repeated touch within a bounded window. It does not change the slot's touch requirement — it gates access to the slot for the session duration.

### Session Authentication Rules

| Parameter | Value | Rationale |
|-----------|-------|-----------|
| Session auth grant trigger | Single YubiKey touch on slot 9A | Operator physically confirms intent to begin a session |
| Session auth window | 5 minutes from grant | Prevents unattended use; operator must be present |
| Max artifacts per session | 10 | Prevents runaway batch production |
| Session auth revocable | Yes — by removing YubiKey | Physical removal ends session immediately |
| Session auth inheritable | No — not transferable to other processes or terminals | Bound to the authenticated process |

### Touch-Per-Action vs Session-Authenticated (Artifact Types)

| Artifact Type | Signing Mode | Rationale |
|---------------|--------------|-----------|
| CERT_ISSUANCE | Session-authenticated (batch ≤ 10) | Routine. Operator enrolls multiple nodes in one sitting. |
| CERT_REVOCATION | **TOUCH-PER-ACTION** | High-risk. Each revocation is individually consequential. |
| KEY_ROTATION | **TOUCH-PER-ACTION** | Trust-anchor change. Exactly one action; must be deliberate. |
| PROFILE_SIGNING | Session-authenticated (batch ≤ 10) | Policy updates are reviewed once; multiple profiles may be signed. |
| DUAL_SIG_BRIDGE (new key half) | **TOUCH-PER-ACTION** | Second half of rotation; must be independently confirmed. |

### Enforcement Mechanism

```
Operator invokes meshx-admin <command>
    ↓
CLI checks artifact type → determines required signing mode
    ↓
IF session-auth required:
    IF no active session:
        Request YubiKey touch (slot 9A) → start 5-min session
    ELSE IF session expired OR count >= 10:
        Request new touch → start new session
    ELSE:
        Use active session (no touch needed)
    ↓
IF touch-per-action required:
    Request YubiKey touch (slot 9A) → single-use authorization
    ↓
Sign artifact via PIV → output
```

**No bypass exists.** CLI flags cannot override touch policy. The signing mode is determined by artifact type, not operator preference.

---

## Admin Signing Key — Full Lifecycle

```
GENERATION                     DEPLOYMENT                      ROTATION
─────────────                  ──────────                      ────────
openssl rand -hex 32           Operator carries YubiKey        1. Generate new key (see GENERATION)
    ↓                          to target machine                    ↓
Derive Ed25519 seed            Provision via PIV write          2. Old key signs rotation intent (touch)
    ↓                          (authenticated PIV access)           ↓
Import into YubiKey 9A         Never export private key         3. New key signs bridge (touch)
    ↓                              ↓                                ↓
Backup seed to air-gapped      Node receives signed             4. Distribute bridge artifact
second YubiKey (dual custody)  artifact — never key material       ↓
                                                                5. Nodes ingest + activate bridge
                                                                    ↓
                                                                6. Grace period (configurable)
                                                                    ↓
                                                                7. Operator retires old key (explicit)
```

### Dual Custody Backup

- Two copies of the admin signing seed exist: primary YubiKey and air-gapped backup YubiKey.
- Backup is used **only** if primary is lost or destroyed.
- Backup activation requires steering-level authorization (not operator-level).
- Backup YubiKey is never connected to any network-accessible machine.

---

## Node Identity Key — Full Lifecycle

```
ENROLLMENT                     OPERATION                       REPLACEMENT
──────────                     ─────────                       ───────────
Admin issues enrollment cert   Node uses identity key for      1. Admin revokes node certificate
    ↓                          Phase 8 handshake                    ↓
Operator distributes artifact  Key never leaves YubiKey 9C     2. Distribute revocation to all nodes
    ↓                          (or local keystore)                  ↓
Node ingests + activates       NodeID = H(identityPub) —       3. Issue new cert for new node
    ↓                          deterministic, immutable            ↓
Identity key generated on      If key lost → re-enrollment     4. Distribute new enrollment
node's YubiKey 9C              required (no recovery path)         ↓
                                                                5. New node activates; old node dead
```

### Identity Key Loss — No Recovery

If a node's identity key is lost (YubiKey destroyed, keystore corrupted):

- The node **cannot** rejoin the mesh. Identity is irrecoverable.
- The admin must issue a **new** enrollment certificate for the replacement hardware.
- This is intentional: identity binding to hardware is a security property, not a convenience feature.

---

## Encryption Key Model

MESHX uses **ephemeral Diffie-Hellman** for all encryption. No persistent encryption keys exist at the application layer.

| Encryption Context | Key Material | Lifetime | Negotiation |
|--------------------|-------------|----------|-------------|
| Neighbor session | X25519 ephemeral pair | Per-session | QUIC TLS handshake + session exporter |
| E2E flow (Client↔Exit) | X25519 ephemeral pair | Per-flow | FlowSetup handshake |
| Hop AEAD (relay layer) | Derived from session key + hop index | Per-hop | Path setup (onion layers) |

**No node holds another node's encryption key.** Encryption is always ephemeral DH. This means:
- Compromising a node reveals only current sessions, not historical traffic.
- Forward secrecy is structural — past sessions cannot be decrypted with current keys.
- There is no "encryption public key" to distribute. DH is performed live during handshake.

---

## YubiKey Operational Constraints

### Throughput Budget

| Operation | Latency (typical) | Max Operations/Min | Implication |
|-----------|-------------------|--------------------|----|
| PIV Sign (Ed25519) | 8–15ms | ~200 | Sufficient for all artifact production workloads |
| PIV Sign + Touch | 8–15ms + human latency | Limited by human speed | Not a bottleneck — artifact production is infrequent |
| PIV Read (certificate query) | 2–5ms | ~600 | No practical limit |

### Batch Issuance Ergonomics

- Session-authenticated signing allows up to 10 artifacts per 5-minute window.
- If an operator needs to enroll more than 10 nodes, they must: complete the current session (10 artifacts), then initiate a new session (touch again).
- This is deliberate. Enrollment of more than 10 nodes in one session is rare. If it occurs, the additional touch is a minimal friction point that provides an audit boundary.
- **No batch size increase is available at runtime.** The limit of 10 is structural.

### Timeout Behavior

| Scenario | Behavior | Recovery |
|----------|----------|----------|
| Touch not received within 30s | Command aborts. No artifact produced. Audit logged. | Operator retries the command. |
| YubiKey removed mid-session | Session invalidated immediately. In-flight signing aborted. | Re-insert YubiKey, new touch required. |
| YubiKey PIN locked (3 failures) | All PIV operations fail. NO-GO state. | Physical security procedure: unlock via PUK or factory reset. |
| YubiKey firmware bug / hardware failure | NO-GO. No fallback to software signing. | Replace hardware. Restore from dual-custody backup YubiKey. |

### Fallback Policy

**There is no software fallback for YubiKey operations.**

If the YubiKey is unavailable, the admin operator is in NO-GO state. No artifacts can be produced. This is the design intent:

- YubiKey presence proves operator is physically present.
- Software-only signing removes this guarantee.
- The dual-custody backup YubiKey exists for hardware loss — not for convenience.

**Break-glass exception:** Steering-authorized emergency fallback may permit software-key signing for a single, time-bounded action (e.g., emergency revocation during active compromise). This requires:
1. Steering-level authorization (documented, auditable).
2. Single artifact only — session immediately invalidated after.
3. All participants notified.
4. Post-incident review mandatory.

Break-glass is not implemented in the CLI. It is a governance procedure, not a software feature.

---

## Threat Model — Key Material

| Threat | Mitigation | Detection |
|--------|------------|-----------|
| YubiKey stolen | Dual custody backup; revoke compromised node; re-enroll | Physical security audit |
| Software-side key extraction | PIV: private keys never leave hardware | N/A — structural |
| Replay of signed artifact | IngestionPipeline rejects duplicate IntentHash | Audit log: duplicate rejection |
| Downgrade to old admin key | Grace period bounded; old key removal is explicit | Rotation record shows both keys |
| Unauthorized session-auth use | Session bound to process + 5-min window + 10-artifact cap | CLI audit trail |
| Touch policy bypass attempt | CLI enforces by artifact type; no flag overrides | N/A — structural |
| Insider producing unauthorized artifacts | Every artifact has operator ID + timestamp + signature | Audit log: all artifacts traceable |
