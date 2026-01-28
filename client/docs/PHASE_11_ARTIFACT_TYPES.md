# Phase 11 — Artifact Types & Governance

## Artifact Taxonomy

Every operator action produces exactly one artifact. Artifacts are the sole mechanism by which the admin's authority reaches the mesh. They are signed, verifiable, and activate-only-when-explicit.

| # | Artifact Type | ActionType String | Signer | Touch Policy | Scope | Broadcast | Encrypted Payload |
|---|--------------|-------------------|--------|--------------|-------|-----------|-------------------|
| 1 | Certificate Issuance | `CERT_ISSUANCE` | Admin operator | Session-auth (batch ≤ 10) | Single node | No — targeted | No |
| 2 | Certificate Revocation | `CERT_REVOCATION` | Admin operator | **Touch-per-action** | Single node | **Yes — all nodes** | No |
| 3 | Profile Signing | `PROFILE_SIGNING` | Admin operator | Session-auth (batch ≤ 10) | Single node or group | No — targeted | No |
| 4 | Key Rotation Intent | `KEY_ROTATION` | Admin operator (old key) | **Touch-per-action** | All nodes | **Yes — all nodes** | No |
| 5 | Dual Signature Bridge | `DUAL_SIG_BRIDGE` | Admin operator (new key) | **Touch-per-action** | All nodes | **Yes — all nodes** | No |

### Broadcast vs Targeted

- **Targeted artifacts** (issuance, profile) are distributed to the intended recipient node only. The node's enrollment certificate binds the artifact to that node.
- **Broadcast artifacts** (revocation, rotation, bridge) must reach every node in the mesh. Distribution is operator-managed (out-of-band) but the artifact itself is not node-specific — any node can ingest and apply it.

---

## Per-Artifact Specification

### 1. CERT_ISSUANCE

**Purpose:** Authorize a new node to join the mesh with a specific role.

**Payload fields (inside SignedArtifact.Payload):**

```json
{
  "node_id": "node-001",
  "role": "relay",           // client | relay | exit | observer
  "platform": "linux",       // linux | macos | windows | ios | android
  "expires_at": "2027-01-01T00:00:00Z",
  "rationale": "Initial deployment of relay node 001",
  "operator_id": "alice",
  "requested_at": "2026-01-28T10:00:00Z"
}
```

**Verification rules (enforced by IngestionPipeline):**
1. `node_id` is non-empty.
2. `role` is one of: `client`, `relay`, `exit`, `observer`.
3. `platform` matches the target node's declared platform.
4. `expires_at` is in the future at time of activation.
5. Signature is valid Ed25519 over canonical payload.
6. Signer public key is in the node's TrustedSignerSet.

**Activation rules:**
- Creates a node entry in the local authorization store.
- Role is bound permanently — cannot be changed without revocation + re-issuance.
- If a node already has an active certificate, the new one is rejected (must revoke first).

**Audit requirements:**
- Logged at ingestion (stage) and activation.
- Activation record includes: artifact hash, operator, timestamp, role bound.

---

### 2. CERT_REVOCATION

**Purpose:** Remove a node's authorization to participate in the mesh.

**Payload fields:**

```json
{
  "cert_fingerprint": "abcdef0123456789",  // 16 hex chars — identifies the certificate
  "rationale": "Hardware failure — node-003",
  "operator_id": "charlie",
  "acknowledgment": "I acknowledge this revocation",
  "requested_at": "2026-01-28T11:00:00Z"
}
```

**Verification rules:**
1. `cert_fingerprint` is 16 hex characters.
2. `acknowledgment` is non-empty (operator explicitly confirms).
3. `rationale` is non-empty (audit trail requires reason).
4. Signature valid; signer trusted.

**Activation rules:**
- Adds the fingerprint to the local revocation set.
- Revocation is **permanent** — no un-revoke exists.
- Phase 8 SessionGuard checks revocation set on every handshake.
- Revoked node's sessions terminate within one gossip cycle.

**Broadcast requirement:**
- Revocation artifacts **must** reach all nodes to be effective.
- A node that has not received the revocation will continue to accept sessions from the revoked node.
- Distribution failure is an operator responsibility — the system does not retry or guarantee delivery.

**Audit requirements:**
- Full audit trail: who revoked, why, when, which certificate.
- Revocation events are append-only and never deletable.

---

### 3. PROFILE_SIGNING

**Purpose:** Establish or update policy for a node or group of nodes.

**Payload fields:**

```json
{
  "target": "node-001",          // single node_id, or "all" for global policy
  "policy_version": 3,
  "policy": {
    "allowed_destinations": ["example.com:443"],   // exit-node specific
    "max_bandwidth_kbps": 10000,                   // relay/exit throttle
    "session_timeout_s": 3600                      // session lifetime cap
  },
  "rationale": "Updated bandwidth cap for relay-001",
  "operator_id": "bob",
  "requested_at": "2026-01-28T12:00:00Z"
}
```

**Verification rules:**
1. `target` is a valid node_id or the literal `"all"`.
2. `policy_version` is a positive integer, greater than the node's current policy version (monotonic).
3. `policy` object is non-empty and contains only recognized policy keys.
4. Signature valid; signer trusted.

**Activation rules:**
- Replaces the node's current policy if `policy_version` is higher.
- Lower or equal `policy_version` is rejected (monotonic enforcement).
- Policy is enforced at runtime by the relevant subsystem (e.g., exit node egress filter).
- Policy changes take effect immediately upon activation — no grace period.

**Audit requirements:**
- Policy change logged with old version, new version, diff summary.
- Policy enforcement decisions (allow/deny) are logged at the enforcing subsystem.

---

### 4. KEY_ROTATION (Intent — Old Key Half)

**Purpose:** Initiate an admin signing key rotation. This is the first half of the dual-signature bridge.

**Payload fields:**

```json
{
  "old_key_hex": "aabbcc...",    // hex-encoded Ed25519 public key (32 bytes = 64 hex chars)
  "new_key_hex": "ddeeff...",    // hex-encoded Ed25519 public key (32 bytes = 64 hex chars)
  "operator_id": "alice",
  "rationale": "Annual rotation — scheduled",
  "grace_period_ns": 604800000000000,  // 7 days in nanoseconds
  "requested_at": "2026-01-28T13:00:00Z"
}
```

**Verification rules:**
1. `old_key_hex` and `new_key_hex` are valid 64-char hex strings (32-byte Ed25519 public keys).
2. Old key ≠ new key.
3. `grace_period_ns` is positive.
4. Artifact is signed by the **old** key (the key being rotated out).
5. Signer public key matches `old_key_hex`.

**Activation rules:**
- Does NOT change the trusted signer set by itself.
- Creates a `RotationIntent` record in the local store.
- Awaits the corresponding `DUAL_SIG_BRIDGE` artifact before any trust transition occurs.
- Orphaned rotation intents (no bridge received within 2× grace period) are auto-expired and logged.

**Audit requirements:**
- Intent logged with both key identities (truncated for display).
- If bridge never arrives, expiration is logged as an anomaly.

---

### 5. DUAL_SIG_BRIDGE (New Key Half — Completes Rotation)

**Purpose:** Provide the new key's signature to complete a dual-signature rotation bridge. This is the second half.

**Payload fields:**

```json
{
  "rotation_intent_hash": "sha256hex...",  // IntentHash of the KEY_ROTATION artifact
  "new_key_signature": "base64...",        // Ed25519 signature of rotation_intent_hash by new key
  "new_key_hex": "ddeeff...",              // hex-encoded new public key (for verification)
  "operator_id": "alice",
  "requested_at": "2026-01-28T13:05:00Z"
}
```

**Verification rules:**
1. `rotation_intent_hash` matches a previously ingested KEY_ROTATION artifact.
2. `new_key_signature` is a valid Ed25519 signature of `rotation_intent_hash` by `new_key_hex`.
3. `new_key_hex` matches the `new_key_hex` in the referenced KEY_ROTATION artifact.
4. The bridge itself is signed by the new key (artifact-level signature).
5. The referenced KEY_ROTATION is still within its grace period.

**Activation rules:**
- Adds `new_key_hex` to the TrustedSignerSet.
- Old key remains trusted for the grace period specified in the KEY_ROTATION.
- Grace period starts from bridge activation time, not rotation intent time.
- Old key removal requires explicit `RemoveOldKey` operator action after grace expires.

**Audit requirements:**
- Bridge activation logged with: old key, new key, grace period, activation timestamp.
- Old key removal logged separately when it occurs.
- If grace expires without removal, a warning is emitted but old key is NOT auto-removed.

---

## Artifact Lifecycle (All Types)

```
PRODUCE                     DISTRIBUTE              INGEST                  ACTIVATE
───────                     ──────────              ──────                  ────────
meshx-admin <cmd>           Operator manual         meshx-activate          meshx-activate
    ↓                       (USB / secure           ingest <file>               activate
Validate intent             file transfer)              ↓                       <hash>
    ↓                           ↓                   6-stage pipeline            ↓
Sign (YubiKey PIV 9A)       Operator carries        STRUCTURE                  Explicit
    ↓                       artifact to node        HASH                       operator
Output JSON artifact            ↓                   SIGNATURE                  action
                            Node receives           TRUST                      ↓
                            file (no network        EXPIRY                     State change
                            transfer in             STAGING                    applied
                            pipeline)                   ↓                      locally
                                                    Staged (not applied)
```

**Invariants across all artifact types:**
1. No artifact is ever applied without explicit `activate` command.
2. Ingestion is idempotent on IntentHash — duplicate ingestion is rejected.
3. All rejection paths produce deterministic, auditable log entries.
4. Activation is a one-way state transition — no rollback.
5. Every artifact carries a `CreatedAt` timestamp. Artifacts with `CreatedAt` in the future are rejected.

---

## Artifact Verification Checklist (for operators)

Use `meshx-admin verify <artifact.json> [--trusted_key <hex>]` to verify any artifact offline before distribution.

| Check | What verify does |
|-------|-----------------|
| JSON structure | Parses artifact; reports malformed JSON |
| Payload hash | Recomputes SHA-256 of compact payload; compares to IntentHash |
| Signature | Verifies Ed25519 signature against SignerPub |
| Trusted key (optional) | If `--trusted_key` provided, confirms SignerPub matches |
| Output | Reports valid/invalid with artifact metadata |

**verify does NOT check:**
- Expiry (artifact may be valid but expired — check `created_at` manually)
- Trust set membership (verify is offline; it does not know the node's trust set)
- Semantic correctness of payload fields (structural verification only)

These checks are performed by the IngestionPipeline on the target node at ingest time.
