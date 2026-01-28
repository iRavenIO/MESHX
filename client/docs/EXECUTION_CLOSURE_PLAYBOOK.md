# MESHX Execution Closure Playbook

**Authority:** Execution & Closure Team
**Locked at:** `236e6ec` (execution closure commit)
**Purpose:** Step-by-step operator guide for Steps 2–7. Follow these
instructions in order. Each step has exact commands, expected outputs,
and pass/fail criteria. Do not proceed to the next step until the
current step's exit criteria are met.

**Ground truth reference:** `docs/EXECUTION_GROUND_TRUTH.md`
**Runbooks reference:** `docs/RUNBOOKS.md`

---

## Pre-Execution Checklist

Before beginning Step 2, confirm all of the following:

- [ ] Repository is at commit `236e6ec` or later (no uncommitted changes)
- [ ] All binaries built from this commit (see Step 1 in ground truth doc)
- [ ] Physical YubiKey available (PIV slot 9A accessible)
- [ ] macOS machine available for admin operations
- [ ] At least 2 VMs or Docker hosts available (relay + exit)
- [ ] Desktop machine available for client
- [ ] Network connectivity between machines (or simulated via host networking)
- [ ] Out-of-band file transfer mechanism ready (SCP, USB, manual copy)

---

## Step 2 — Admin Authority Validation

**Environment:** macOS machine with physical YubiKey

### 2.1 — Build and Launch Manager

```bash
cd /path/to/MESHX/client

# Build manager
go build -o meshx-manager ./cmd/meshx-manager

# Verify binary
sha256sum meshx-manager
# Record and compare against EXECUTION_GROUND_TRUTH.md checksums

# Launch with explicit data directory
sudo ./meshx-manager --data-dir /opt/meshx/manager
```

**Expected output:**
```
meshx-manager: listening on 127.0.0.1:9090 (data: /opt/meshx/manager)
```

### 2.2 — Verify Loopback Enforcement

```bash
# Attempt non-loopback bind (must fail)
./meshx-manager --bind 0.0.0.0:9090 2>&1
# Expected: error message containing "not loopback"

# Attempt external connection (must fail)
curl -s http://192.168.1.100:9090/health
# Expected: connection refused or timeout
```

**Pass criteria:** Manager refuses any non-loopback bind address.

### 2.3 — YubiKey Authentication

Open browser to `http://127.0.0.1:9090`

1. Panel should prompt for YubiKey authentication
2. Touch YubiKey when prompted
3. Session should be granted (15-minute window)

**Verification:**
```bash
# Check YubiKey status via API
curl -s -X POST http://127.0.0.1:9090/api/yubikey/status | python3 -m json.tool
```

**Expected:** `"detected": true`, `"key_state": "present"`

**Pass criteria:** No panel access without YubiKey touch. No cached sessions across restarts.

### 2.4 — Issue Enrollment Artifacts

Issue three artifacts (relay, exit, client). Each requires a fresh YubiKey touch.

**Via CLI (alternative path — uses hex key file):**
```bash
# Build admin CLI
go build -o meshx-admin ./cli/meshx-admin

# Issue relay enrollment
./meshx-admin issue --key admin.key \
  --node_id relay-01 --role relay \
  --platform linux --expires_at 2027-06-30 \
  --rationale "Initial relay deployment" \
  --operator operator-1 \
  --json > relay-01-enrollment.json

# Issue exit enrollment
./meshx-admin issue --key admin.key \
  --node_id exit-01 --role exit \
  --platform linux --expires_at 2027-06-30 \
  --rationale "Initial exit deployment" \
  --operator operator-1 \
  --json > exit-01-enrollment.json

# Issue client enrollment
./meshx-admin issue --key admin.key \
  --node_id client-01 --role client \
  --platform linux --expires_at 2027-06-30 \
  --rationale "Initial client deployment" \
  --operator operator-1 \
  --json > client-01-enrollment.json
```

**Verify each artifact:**
```bash
./meshx-admin verify relay-01-enrollment.json --trusted_key <admin_pub_hex>
# Expected: "valid": true

./meshx-admin verify exit-01-enrollment.json --trusted_key <admin_pub_hex>
# Expected: "valid": true

./meshx-admin verify client-01-enrollment.json --trusted_key <admin_pub_hex>
# Expected: "valid": true
```

### 2.5 — Audit Log Verification

```bash
# Check audit log exists and is ordered
cat /opt/meshx/manager/audit/audit.log
# Expected: NDJSON lines, each with monotonically increasing timestamps
# Each artifact issuance should appear as a separate entry
```

**Pass criteria:**
- [ ] All 3 artifacts produced with valid signatures
- [ ] Each artifact required operator identity
- [ ] Audit log is append-only, ordered, complete
- [ ] No network access occurred during any operation

---

## Step 3 — Relay Node Deployment

**Environment:** VM or Docker container (Linux)

### 3.1 — Provision Relay Host

```bash
# Option A: Docker
docker run -it --name meshx-relay ubuntu:22.04
apt-get update && apt-get install -y golang-go

# Option B: VM
# Create VM with 2 vCPU, 4 GB RAM, Ubuntu 22.04
```

### 3.2 — Install Node (Relay Role)

```bash
# Build installer and activate CLI on relay host
go build -o meshx-activate ./cli/meshx-activate
go build -o meshx-client ./cmd/meshx-client

# Run base installer programmatically or copy pre-built binary
# The installer creates: bin/, meta/, store/staged/, store/activated/
```

### 3.3 — Ingest and Activate Enrollment

```bash
# Transfer relay-01-enrollment.json to relay host (out-of-band)
# Then on relay host:

./meshx-activate ingest relay-01-enrollment.json \
  --trusted_key <admin_pub_hex> \
  --json

# Expected output:
# {
#   "action_type": "cert_issuance",
#   "outcome": "STAGED",
#   "stage": "COMPLETE",
#   "intent_hash": "<hash>"
# }

# Activate (explicit operator action):
./meshx-activate activate <intent_hash> --operator operator-1 --json

# Expected output:
# {
#   "status": "ACTIVATED",
#   "intent_hash": "<hash>",
#   "operator": "operator-1"
# }
```

### 3.4 — Start Client (Relay Mode)

```bash
# Relay uses the same meshx-client binary; role comes from certificate
export MESHX_PASSPHRASE="<keystore-passphrase>"
./meshx-client --bundle relay-01-enrollment.json \
  --admin-pubkey <admin_pub_b64> \
  --keystore ~/.meshx/keystore.enc
```

### 3.5 — Verify Relay Behavior

- [ ] Identity handshake succeeds (visible in logs)
- [ ] Node self-reports as RELAY
- [ ] Relay forwards opaque traffic only (no egress capability)
- [ ] No policy authority on relay

**Pass criteria:** Relay joins the mesh, forwards traffic, cannot initiate egress.

---

## Step 4 — Exit Node Deployment

**Environment:** VM or Docker container (Linux)

### 4.1 — Provision Exit Host

Same as Step 3.1. Separate host from relay.

### 4.2 — Install Node (Exit Role)

```bash
# Exit installer wires fail-closed audit automatically
# The installer creates audit_config.json with:
#   { "fail_closed": true, "audit_dir": "/opt/meshx/exit/audit" }

mkdir -p /opt/meshx/exit/audit
chmod 750 /opt/meshx/exit/audit
```

### 4.3 — Activate Exit Enrollment

```bash
# Transfer exit-01-enrollment.json to exit host
./meshx-activate ingest exit-01-enrollment.json --trusted_key <admin_pub_hex> --json
./meshx-activate activate <intent_hash> --operator operator-1 --json
```

### 4.4 — Start Client (Exit Mode)

```bash
export MESHX_PASSPHRASE="<keystore-passphrase>"
./meshx-client --bundle exit-01-enrollment.json \
  --admin-pubkey <admin_pub_b64> \
  --keystore ~/.meshx/keystore.enc
```

### 4.5 — Audit Failure Drill

```bash
# While exit is running, make audit dir read-only:
chmod 555 /opt/meshx/exit/audit

# Attempt to send traffic through exit
# Expected: exit STOPS immediately, refuses all egress
# Check exit logs for fail-closed message

# Restore and verify recovery:
chmod 750 /opt/meshx/exit/audit
# Exit should resume normal operation
```

**Pass criteria:**
- [ ] Egress works when audit directory is writable
- [ ] Egress STOPS IMMEDIATELY when audit directory becomes read-only
- [ ] No silent fallback — failure is loud and observable
- [ ] Recovery is automatic once audit directory is restored

---

## Step 5 — Client End-to-End Flow

**Environment:** Desktop VM (Linux)

### 5.1 — Install and Activate Client

```bash
# Transfer client-01-enrollment.json to client machine
./meshx-activate ingest client-01-enrollment.json --trusted_key <admin_pub_hex> --json
./meshx-activate activate <intent_hash> --operator operator-1 --json
```

### 5.2 — Launch Client

```bash
export MESHX_PASSPHRASE="<keystore-passphrase>"
./meshx-client --bundle client-01-enrollment.json \
  --admin-pubkey <admin_pub_b64> \
  --keystore ~/.meshx/keystore.enc
```

### 5.3 — Generate Traffic

```bash
# Route traffic through the mesh
# Client connects to relay, relay forwards to exit, exit egresses

# Verify traffic path:
# - Client logs show: connected to relay-01
# - Relay logs show: forwarding from client-01
# - Exit logs show: egress for client-01
# - Internet destination receives the request
```

### 5.4 — Verify Isolation

```bash
# Attempt direct egress from client (must fail):
# Client should have NO egress capability — all traffic must go through relay → exit

# Attempt to use client as relay (must fail):
# Client should reject relay-mode forwarding requests
```

**Pass criteria:**
- [ ] Traffic flows: Client → Relay → Exit → Internet
- [ ] Client cannot egress directly
- [ ] Client cannot act as relay
- [ ] Manager panel at 127.0.0.1:9090 shows correct topology

---

## Step 6 — Failure & Replacement Drill

**Environment:** Full 3-node mesh from Steps 3–5

### 6.1 — Kill Relay

```bash
# On relay host:
kill $(pgrep meshx-client)
# Or: docker stop meshx-relay
```

### 6.2 — Observe Drain

- Client sessions should drain gracefully
- Exit remains operational (no crash)
- Manager panel should reflect relay as unhealthy/missing

### 6.3 — Provision Replacement Relay

From the manager panel (or via CLI):

```bash
# Issue new enrollment for replacement relay
./meshx-admin issue --key admin.key \
  --node_id relay-02 --role relay \
  --platform linux --expires_at 2027-06-30 \
  --rationale "Replacement for relay-01 (failure)" \
  --operator operator-1 \
  --json > relay-02-enrollment.json

# Verify:
./meshx-admin verify relay-02-enrollment.json --trusted_key <admin_pub_hex>
```

### 6.4 — Activate Replacement

```bash
# On new relay host:
./meshx-activate ingest relay-02-enrollment.json --trusted_key <admin_pub_hex> --json
./meshx-activate activate <intent_hash> --operator operator-1 --json

# Start:
export MESHX_PASSPHRASE="<keystore-passphrase>"
./meshx-client --bundle relay-02-enrollment.json \
  --admin-pubkey <admin_pub_b64> \
  --keystore ~/.meshx/keystore.enc
```

### 6.5 — Revoke Old Relay

```bash
./meshx-admin revoke --key admin.key \
  --fingerprint <relay-01-fingerprint> \
  --rationale "relay-01 decommissioned after failure" \
  --operator operator-1 \
  --ack "I acknowledge this revocation" \
  --json > relay-01-revocation.json

# Distribute revocation to all nodes and activate
```

### 6.6 — Deregister Old Node

```bash
curl -s -X POST http://127.0.0.1:9090/api/nodes/remove \
  -H "Content-Type: application/json" \
  -d '{"node_id": "relay-01"}'
```

**Pass criteria:**
- [ ] Replacement relay joins the mesh
- [ ] Traffic resumes flowing through replacement
- [ ] Old relay is formally revoked
- [ ] No activation occurred automatically at any point
- [ ] Operator was required for every step

---

## Step 7 — UX / Operator Review

**Environment:** Browser on admin machine, running meshx-manager

### 7.1 — Manager Panel Review

Open `http://127.0.0.1:9090` and verify:

| Surface | Check |
|---------|-------|
| Dashboard | Node count correct, health indicators accurate |
| Nodes page | All nodes listed with correct roles and status |
| Audit page | All actions logged in chronological order |
| Provider page | Token status visible (set/not set), no token displayed |
| Error messages | Clear, actionable, no raw stack traces |
| Status updates | Real-time or near-real-time reflection of node state |

### 7.2 — CLI Output Review

```bash
# Test human-readable output
./meshx-admin issue --key admin.key --node_id test --role relay \
  --platform linux --expires_at 2027-01-01 --rationale "UX test" \
  --operator reviewer --human

# Test JSON output
./meshx-admin issue --key admin.key --node_id test --role relay \
  --platform linux --expires_at 2027-01-01 --rationale "UX test" \
  --operator reviewer --json

# Test activate status
./meshx-activate status --human
./meshx-activate status --json

# Test error messages
./meshx-activate activate nonexistent-hash --operator reviewer
# Expected: clear error, not a stack trace
```

### 7.3 — Document Findings

Record any UX-only observations (formatting, wording, layout) in a
feedback document. **Do not propose any changes to:**
- Security flows
- Confirmation gates
- Signing pipelines
- Activation logic
- Network behavior

**Pass criteria:**
- [ ] UX feedback documented
- [ ] No forbidden changes proposed
- [ ] All observed behaviors match documented invariants

---

## Final Closure Declaration

All steps pass when the following are confirmed by a single operator
executing the playbook end-to-end:

```
MESHX EXECUTION CLOSURE — FINAL VERIFICATION

Operator: _______________
Date:     _______________
Machine:  _______________

Step 2 — Admin Authority:          [ ] PASS
Step 3 — Relay Node:               [ ] PASS
Step 4 — Exit Node + Audit Drill:  [ ] PASS
Step 5 — Client E2E Flow:          [ ] PASS
Step 6 — Failure & Replacement:    [ ] PASS
Step 7 — UX Review:                [ ] PASS

Confirmed:
  [ ] Real client sent traffic
  [ ] Real exit sent traffic out
  [ ] Admin observed everything
  [ ] Audit failure stopped unsafe behavior
  [ ] Node replacement succeeded
  [ ] Nothing activated automatically
  [ ] Operator intent was required for every action

DECLARATION: The MESHX system is OPERATIONALLY VERIFIED.
             Proceed to v1.0 tag and repository lock.

Signature: _______________
```
