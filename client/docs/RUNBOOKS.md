# MESHX Operator Runbooks

Formal operational procedures for MESHX system administration.
All operations are offline-controlled and operator-mediated.

---

## Prerequisites

- `meshx-admin` CLI binary (built from `client/cli/meshx-admin/`)
- Ed25519 private key file (hex-encoded, 64 bytes)
- Understanding of the artifact lifecycle: produce → distribute → ingest → stage → activate

---

## Runbook 1: Cold Start

**When:** First deployment of a MESHX node.

**Steps:**

1. Generate admin signing key:
   ```bash
   # Generate 32-byte seed, derive Ed25519 keypair
   openssl rand -hex 32 > admin-seed.hex
   # Derive full 64-byte private key (seed || public)
   # Store securely — this is the trust anchor
   ```

2. Issue enrollment certificate:
   ```bash
   meshx-admin issue --key admin.key \
     --node_id node-001 --role relay \
     --platform linux --expires_at 2027-01-01 \
     --rationale "Initial deployment" --operator alice \
     --json > enrollment.json
   ```

3. Distribute enrollment artifact to target node (out-of-band).

4. On target node, ingest and activate:
   ```bash
   meshx-activate ingest enrollment.json
   meshx-activate activate <intent_hash> --operator alice
   ```

5. Verify node is operational via admin panel (127.0.0.1:8080).

---

## Runbook 2: Key Rotation

**When:** Scheduled rotation, suspected compromise, or policy requirement.

**Steps:**

1. Generate new admin signing key (see Cold Start step 1).

2. Produce rotation artifact:
   ```bash
   meshx-admin rotate-key --key old-admin.key \
     --old_key <old_pub_hex> --new_key <new_pub_hex> \
     --operator bob --rationale "Annual rotation" \
     --grace_days 7 --json > rotation.json
   ```

3. Sign rotation with new key (dual-signature bridge):
   ```bash
   # The rotate-key command produces the base artifact.
   # The new key holder must add their signature.
   # This is done programmatically or via a dedicated signing tool.
   ```

4. Distribute rotation artifact to all nodes.

5. On each node, ingest and activate:
   ```bash
   meshx-activate ingest rotation.json
   meshx-activate activate <intent_hash> --operator bob
   ```

6. Monitor grace period. After grace expires, remove old key:
   ```bash
   meshx-activate remove-old-key <old_key_hex> --operator bob
   ```

7. Verify all nodes accept new key via admin panel.

---

## Runbook 3: Node Replacement

**When:** Hardware failure, decommission, or security incident.

**Steps:**

1. Revoke the compromised node's certificate:
   ```bash
   meshx-admin revoke --key admin.key \
     --fingerprint <16_hex_chars> \
     --rationale "Hardware failure — node-003" \
     --operator charlie \
     --ack "I acknowledge this revocation" \
     --json > revocation.json
   ```

2. Distribute revocation artifact to all nodes.

3. On each node, ingest and activate the revocation.

4. Issue new certificate for replacement node (see Cold Start step 2).

5. Distribute enrollment artifact to replacement node.

6. Verify replacement node joins and original node is rejected.

---

## Runbook 4: Incident Response

**When:** Suspected compromise, unauthorized access, or anomalous behavior.

**Steps:**

1. **Immediate:** Isolate the suspect node (network-level, out of band).

2. **Assess:** Check admin panel (127.0.0.1:8080) for audit log anomalies.

3. **Revoke:** If compromise confirmed, follow Runbook 3 (Node Replacement).

4. **Rotate:** If admin key suspected compromised, follow Runbook 2 (Key Rotation)
   with expedited grace period (e.g., 1 hour).

5. **Audit:** Review all ingestion logs on affected nodes:
   ```bash
   meshx-activate status --json
   ```

6. **Document:** Record incident details, timeline, and resolution.

---

## Safety Invariants

- **No artifact is ever applied implicitly.** Staging is the terminal state
  until an explicit `activate` command.
- **No network access during operations.** All commands are offline.
- **No background processes.** Nothing happens without operator action.
- **All failures are deterministic.** Same input always produces same rejection.
- **Audit trail is append-only.** Every attempt (success or failure) is logged.
