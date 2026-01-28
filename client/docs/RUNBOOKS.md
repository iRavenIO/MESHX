# MESHX Operator Runbooks

Formal operational procedures for MESHX system administration.
All operations are offline-controlled and operator-mediated.

---

## Prerequisites

- `meshx-admin` CLI binary (built from `cli/meshx-admin/`)
- `meshx-activate` CLI binary (built from `cli/meshx-activate/`)
- `meshx-manager` binary (built from `cmd/meshx-manager/`)
- Ed25519 private key file (hex-encoded, 64 bytes)
- YubiKey (required for manager panel signing operations)
- Understanding of the artifact lifecycle: produce → distribute → ingest → stage → activate

### Build All Binaries

```bash
go build -o meshx-client ./cmd/meshx-client
go build -o meshx-manager ./cmd/meshx-manager
go build -o meshx-activate ./cli/meshx-activate
go build -o meshx-admin ./cli/meshx-admin
```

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

5. Verify node is operational via manager panel (127.0.0.1:9090).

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

2. **Assess:** Check manager panel (127.0.0.1:9090) audit log for anomalies.

3. **Revoke:** If compromise confirmed, follow Runbook 3 (Node Replacement).

4. **Rotate:** If admin key suspected compromised, follow Runbook 2 (Key Rotation)
   with expedited grace period (e.g., 1 hour).

5. **Audit:** Review all ingestion logs on affected nodes:
   ```bash
   meshx-activate status --json
   ```

6. **Document:** Record incident details, timeline, and resolution.

---

## Runbook 5: Manager Panel — Cold Start

**When:** First time launching the operator panel on a machine with a YubiKey.

**Steps:**

1. Build and run the manager:
   ```bash
   go build -o meshx-manager ./cmd/meshx-manager
   sudo ./meshx-manager --data-dir /opt/meshx/manager
   ```

2. Open browser to `http://127.0.0.1:9090`

3. **Login gate — YubiKey unlock required:**
   - The panel starts in LOCKED state. No dashboard content is visible.
   - Click "Unlock Panel" on the login screen.
   - Insert your YubiKey and touch the sensor when prompted.
   - On success, a 15-minute session is created (HttpOnly, SameSite=Strict cookie).
   - Session auto-expires after 15 minutes. The panel re-locks automatically.
   - To lock immediately, use `POST /logout`.
   - Rate limit: 5 failed attempts per 5-minute window blocks further tries.

   **Login audit trail (append-only, no secrets logged):**

   | Event | Outcome | Detail |
   |-------|---------|--------|
   | `LOGIN_ATTEMPT` | pending | Attempt initiated |
   | `LOGIN_SUCCESS` | success | Panel unlocked via YubiKey |
   | `LOGIN_FAILED` | denied | Reason: NO_DEVICE / TOUCH_TIMEOUT / BAD_SIGNATURE / INTERNAL |
   | `LOGOUT` | success | Session invalidated by operator |
   | `SESSION_EXPIRED` | denied | Cookie present but session invalid |

   **Fail-closed invariants:**
   - No YubiKey → no login. No bypass parameters, hidden routes, or cookies.
   - Any error → stay locked.
   - `/health?format=json` is the only unauthenticated endpoint (liveness probes).

4. Register nodes via `/api/nodes/add` or the Nodes page.

5. Issue enrollment artifacts via the Workflow page:
   - Preview the workflow first (`POST /api/workflow/preview`)
   - Apply requires fresh YubiKey touch (`POST /api/workflow/apply`)
   - Note: login-gate touch and per-action signing touch are independent.
     Login grants UI access; signing grants artifact authority.

6. Download the signed artifact and distribute to the target node (out-of-band).

7. On the target node, use `meshx-activate ingest` + `meshx-activate activate`.

---

## Runbook 6: Cloud Provisioning (DigitalOcean)

**When:** Provisioning a new relay or exit node in a cloud provider.

**Steps:**

1. Launch the manager panel (see Runbook 5).

2. Configure provider credentials:
   - Navigate to the Provider page
   - Enter your DigitalOcean API token via `POST /api/provider/token/set`
   - Verify connectivity via `POST /api/provider/status`

3. Define a provision template (if not already present):
   - `POST /api/provision/templates/add` with role (relay/exit), region, size, image
   - Preview cloud-init output: `POST /api/provision/preview`

4. Execute provisioning (`POST /api/provision/apply`):
   - Provide: operator identity, "I acknowledge" phrase, template name, node_name
   - All 4 gates must pass before any cloud API call is made

5. The node boots into `waiting_for_activation` state. No auto-activation occurs.

6. Issue an enrollment artifact for the new node (Runbook 5, step 5).

7. SSH to the provisioned node and run:
   ```bash
   meshx-activate ingest enrollment.json --trusted_key <admin_pub_hex>
   meshx-activate activate <intent_hash> --operator <your_id>
   ```

8. Verify the node appears in the manager panel under Nodes.

---

## Runbook 7: Failure Drill — Relay Replacement

**When:** A relay node becomes unreachable or is suspected compromised.

**Steps:**

1. **Observe:** Check manager panel — node should show as unhealthy or missing.

2. **Isolate:** Network-level isolation of the suspect node (out of band).

3. **Revoke:** Issue revocation artifact (see Runbook 3):
   ```bash
   meshx-admin revoke --key admin.key \
     --fingerprint <node_fingerprint> \
     --rationale "Node failure — relay-03" \
     --operator alice \
     --ack "I acknowledge this revocation" \
     --json > revocation.json
   ```

4. **Provision replacement:** Use Runbook 6 (Cloud Provisioning) to create a new relay
   with the same template but a new node_name.

5. **Activate replacement:** Issue + ingest + activate enrollment on the new node.

6. **Deregister old:** Remove the old node from the manager registry:
   `POST /api/nodes/remove`

7. **Verify:** Confirm the replacement node is healthy and the old node is rejected.

---

## Safety Invariants

- **No artifact is ever applied implicitly.** Staging is the terminal state
  until an explicit `activate` command.
- **No network access during operations.** All CLI commands are offline.
- **No background processes.** Nothing happens without operator action.
- **All failures are deterministic.** Same input always produces same rejection.
- **Audit trail is append-only.** Every attempt (success or failure) is logged.
- **No auto-activation.** Cloud-provisioned nodes boot into `waiting_for_activation`.
- **Provider tokens never leave the machine.** Stored in OS-native secure storage.
- **Manager panel is loopback-only.** Binds exclusively to `127.0.0.1:9090`.
- **Every cloud action requires 4 gates.** Operator + acknowledgment + template + node_name.
