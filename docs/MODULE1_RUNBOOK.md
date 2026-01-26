# MESHX Module 1 Local Development Runbook

**Version**: 1.1 (Updated for Module 1 Fixes)
**Date**: 2026-01-26
**Status**: Ready for Phase Z

---

## OVERVIEW

This runbook provides step-by-step instructions for running MESHX Module 1 locally for development and testing.

**What You'll Do**:
1. Generate identity keys for all nodes
2. Create admin-signed AddNode updates
3. Create bootstrap bundle
4. Start 3-node local network (Exit, Relay, Client)
5. Verify connectivity using diagnostics
6. Test end-to-end flows
7. Run unit and integration tests

---

## PREREQUISITES

### Required Software

```bash
# Go 1.21+
go version

# Protobuf compiler
brew install protobuf  # macOS
apt install protobuf-compiler  # Linux

# Install Go protobuf plugin
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest

# Clone repo
git clone https://github.com/iRavenIO/MESHX
cd MESHX
```

### Build Core

```bash
# Generate protobuf code
make proto

# Build binaries
make build

# Verify build
ls -l bin/
# Expected: meshx-node, admin-tool, meshx-diag
```

---

## STEP 1: GENERATE IDENTITY KEYS

Each node needs an Ed25519 identity keypair.

```bash
# Create keys directory
mkdir -p /tmp/meshx-keys

# Generate admin key (OFFLINE, SECURE MACHINE IN PRODUCTION)
./bin/admin-tool keygen --output /tmp/meshx-keys/admin.key

# Generate node identities
./bin/admin-tool keygen --output /tmp/meshx-keys/exit_identity.key
./bin/admin-tool keygen --output /tmp/meshx-keys/relay_identity.key
./bin/admin-tool keygen --output /tmp/meshx-keys/client_identity.key
```

**Security Note**: In production, admin key MUST be stored offline (hardware security module, air-gapped machine). Never commit keys to git.

---

## STEP 2: CREATE ADMIN-SIGNED ADDNODE UPDATES

Each node requires an admin-signed AddNode update binding NodeID → identity public key.

```bash
# Create updates directory
mkdir -p /tmp/meshx-updates

# Extract public keys
./bin/admin-tool pubkey --key /tmp/meshx-keys/exit_identity.key > /tmp/meshx-keys/exit_identity.pub
./bin/admin-tool pubkey --key /tmp/meshx-keys/relay_identity.key > /tmp/meshx-keys/relay_identity.pub
./bin/admin-tool pubkey --key /tmp/meshx-keys/client_identity.key > /tmp/meshx-keys/client_identity.pub

# Sign AddNode for Exit
./bin/admin-tool add-node \
  --admin-key /tmp/meshx-keys/admin.key \
  --identity-pub $(cat /tmp/meshx-keys/exit_identity.pub) \
  --role exit \
  --epoch 1 \
  --output /tmp/meshx-updates/exit_addnode.pb

# Sign AddNode for Relay
./bin/admin-tool add-node \
  --admin-key /tmp/meshx-keys/admin.key \
  --identity-pub $(cat /tmp/meshx-keys/relay_identity.pub) \
  --role relay \
  --epoch 2 \
  --output /tmp/meshx-updates/relay_addnode.pb

# Sign AddNode for Client
./bin/admin-tool add-node \
  --admin-key /tmp/meshx-keys/admin.key \
  --identity-pub $(cat /tmp/meshx-keys/client_identity.pub) \
  --role client \
  --epoch 3 \
  --output /tmp/meshx-updates/client_addnode.pb
```

**Notes**:
- Epochs must be unique and monotonically increasing
- Updates are protobuf-encoded (`.pb` extension)
- Role must match node's configured role

---

## STEP 3: CREATE BOOTSTRAP BUNDLE

The bootstrap bundle contains admin public key, seed hints, and initial SUH (Single Update Hash).

```bash
# Create bootstrap bundle with seed hints
./bin/admin-tool create-bootstrap \
  --admin-key /tmp/meshx-keys/admin.key \
  --seeds "quic://127.0.0.1:10444" \
  --output /tmp/meshx-updates/bootstrap.pb
```

**Bootstrap Bundle Contents**:
- Admin public key (for signature verification)
- Seed relay endpoints (for initial connectivity)
- Diversity tags (region, ASN) for seed selection
- Latest SUH (if available)

**Note**: `--seeds` can be specified multiple times for multiple seed relays.

---

## STEP 4: CREATE CONFIGURATION FILES

Create YAML config files for each node.

### Exit Config (`/tmp/meshx-configs/exit.yaml`)

```yaml
role: exit

identity:
  keystore_type: file
  keystore_path: /tmp/meshx-keys/exit_identity.key

admin:
  keyset_path: /tmp/meshx-updates/admin_keyset.json
  bootstrap_bundle: /tmp/meshx-updates/bootstrap.pb
  my_addnode: /tmp/meshx-updates/exit_addnode.pb

network:
  listen_addrs:
    - quic://127.0.0.1:10443
  # advertise_addr: OPTIONAL - if missing, relies on observed endpoints from claims

staleness:
  fresh_threshold: 2h
  stale_threshold: 24h
  hysteresis:
    min_fresh_before_stale: 5m
    min_stale_before_too_stale: 30m
    min_too_stale_before_stale: 10m

membership:
  degree_target: 40
  degree_max: 80

budgets:
  dial_concurrency: 20
  dial_rate_per_sec: 10
  gossip_send_rate_bytes_per_sec_per_neighbor: 100000  # 100 KB/s
  gossip_send_rate_bytes_per_sec_global: 1000000       # 1 MB/s

dataplane:
  max_concurrent_flows: 1000

storage:
  backend: bolt
  path: /tmp/meshx-state/exit.db

logging:
  level: info
  format: json

diagnostics:
  enabled: true
  local_only: true  # Only loopback access
  listen_addr: 127.0.0.1:19443
```

### Relay Config (`/tmp/meshx-configs/relay.yaml`)

```yaml
role: relay

identity:
  keystore_type: file
  keystore_path: /tmp/meshx-keys/relay_identity.key

admin:
  keyset_path: /tmp/meshx-updates/admin_keyset.json
  bootstrap_bundle: /tmp/meshx-updates/bootstrap.pb
  my_addnode: /tmp/meshx-updates/relay_addnode.pb

network:
  listen_addrs:
    - quic://127.0.0.1:10444

staleness:
  fresh_threshold: 2h
  stale_threshold: 24h
  hysteresis:
    min_fresh_before_stale: 5m
    min_stale_before_too_stale: 30m
    min_too_stale_before_stale: 10m

membership:
  degree_target: 40
  degree_max: 80

budgets:
  dial_concurrency: 20
  dial_rate_per_sec: 10
  gossip_send_rate_bytes_per_sec_per_neighbor: 100000
  gossip_send_rate_bytes_per_sec_global: 1000000

dataplane:
  max_concurrent_flows: 0  # Relays don't initiate flows

storage:
  backend: bolt
  path: /tmp/meshx-state/relay.db

logging:
  level: info

diagnostics:
  enabled: true
  local_only: true
  listen_addr: 127.0.0.1:19444
```

### Client Config (`/tmp/meshx-configs/client.yaml`)

```yaml
role: client

identity:
  keystore_type: file
  keystore_path: /tmp/meshx-keys/client_identity.key

admin:
  keyset_path: /tmp/meshx-updates/admin_keyset.json
  bootstrap_bundle: /tmp/meshx-updates/bootstrap.pb
  my_addnode: /tmp/meshx-updates/client_addnode.pb

network:
  listen_addrs:
    - quic://127.0.0.1:10445

bootstrap:
  seed_hints:
    - quic://127.0.0.1:10444  # Relay

staleness:
  fresh_threshold: 2h
  stale_threshold: 24h
  hysteresis:
    min_fresh_before_stale: 5m
    min_stale_before_too_stale: 30m
    min_too_stale_before_stale: 10m

membership:
  degree_target: 20
  degree_max: 40

budgets:
  dial_concurrency: 10
  dial_rate_per_sec: 5
  gossip_send_rate_bytes_per_sec_per_neighbor: 100000
  gossip_send_rate_bytes_per_sec_global: 1000000

pathcache:
  top_paths_per_exit: 3
  probe_interval: 45s
  path_ttl: 5m
  scoring_weights:
    rtt: 0.3
    loss: 0.25
    bw: 0.2
    freshness: 0.15
    reputation: 0.1

dataplane:
  max_concurrent_flows: 100

storage:
  backend: bolt
  path: /tmp/meshx-state/client.db

logging:
  level: info

diagnostics:
  enabled: true
  local_only: true
  listen_addr: 127.0.0.1:19445
```

**Config Notes**:
- `advertise_addr`: Optional. If missing, node relies on observed endpoints from gossip claims.
- `diagnostics.local_only`: MUST be `true` (only loopback access, never expose to network).
- Per-role defaults applied for degree targets, budgets, flow limits.

---

## STEP 5: START NODES

Start nodes in separate terminals.

### Terminal 1: Exit

```bash
./bin/meshx-node --config /tmp/meshx-configs/exit.yaml
```

**Expected Output**:
```
INFO  Starting MESHX node role=exit node_id=<hex>
INFO  Loading identity key path=/tmp/meshx-keys/exit_identity.key
INFO  Loading admin keyset path=/tmp/meshx-updates/admin_keyset.json
INFO  Bootstrap bundle loaded seeds=1
INFO  State transition from=INIT to=BOOTSTRAP
INFO  Listening on QUIC addr=127.0.0.1:10443
INFO  State transition from=BOOTSTRAP to=DISCOVER
INFO  Diagnostics endpoint listening addr=127.0.0.1:19443 local_only=true
```

### Terminal 2: Relay

```bash
./bin/meshx-node --config /tmp/meshx-configs/relay.yaml
```

**Expected Output**:
```
INFO  Starting MESHX node role=relay node_id=<hex>
INFO  Loading identity key path=/tmp/meshx-keys/relay_identity.key
INFO  State transition from=INIT to=BOOTSTRAP
INFO  Listening on QUIC addr=127.0.0.1:10444
INFO  Dialing seed seed=quic://127.0.0.1:10443 (bootstrap reference)
INFO  Neighbor session established peer=<exit_node_id> endpoint=127.0.0.1:10443
INFO  State transition from=DISCOVER to=CONNECT
```

### Terminal 3: Client

```bash
./bin/meshx-node --config /tmp/meshx-configs/client.yaml
```

**Expected Output**:
```
INFO  Starting MESHX node role=client node_id=<hex>
INFO  Loading identity key path=/tmp/meshx-keys/client_identity.key
INFO  State transition from=INIT to=BOOTSTRAP
INFO  Dialing seed seed=quic://127.0.0.1:10444
INFO  Neighbor session established peer=<relay_node_id> endpoint=127.0.0.1:10444
INFO  Path discovered exit=<exit_node_id> hops=[<relay_node_id>] score=0.85
INFO  State transition from=CONNECT to=STEADY staleness=FRESH
```

---

## STEP 6: VERIFY CONNECTIVITY (DIAGNOSTICS)

Use the CLI tool to dump state (NO secrets exposed).

### Dump Client State

```bash
./bin/meshx-diag --addr 127.0.0.1:19445 dump-state | jq

# Or use direct HTTP (local-only, gated by config)
curl http://127.0.0.1:19445/diagnostics/dump | jq
```

**Expected Output**:
```json
{
  "node_id": "<client_hex>",
  "role": "client",
  "state": "STEADY",
  "staleness": "FRESH",
  "uptime_ms": 12345,
  "max_epoch": 3,
  "latest_suh_id": "<suh_hex>",
  "neighbors": [
    {
      "node_id": "<relay_hex>",
      "role": "relay",
      "endpoint": "quic://127.0.0.1:10444",
      "state": "UP",
      "srtt": "5ms",
      "last_seen_ago": "2s",
      "failure_count": 0
    }
  ],
  "paths": [
    {
      "path_id": "<path_hex>",
      "exit_id": "<exit_hex>",
      "hops": ["<relay_hex>"],
      "rtt": "10ms",
      "loss": 0.0,
      "bw_bps": 100000000,
      "score": 0.85,
      "last_probe_ago": "5s",
      "expires_in": "4m55s"
    }
  ],
  "active_flows": 0,
  "timestamp": "2026-01-26T12:00:00Z"
}
```

**Verification Checklist**:
- ✅ `state`: Should be `STEADY`
- ✅ `staleness`: Should be `FRESH`
- ✅ `neighbors`: Should show relay connection
- ✅ `paths`: Should show path to exit via relay
- ✅ **NO SECRETS**: Verify no `key`, `private`, `secret`, `E2EMasterKey`, `CK_up`, `CK_down` fields

### Dump Relay State

```bash
curl http://127.0.0.1:19444/diagnostics/dump | jq
```

### Dump Exit State

```bash
curl http://127.0.0.1:19443/diagnostics/dump | jq
```

---

## STEP 7: TEST END-TO-END FLOW

**(Module 1: Skeleton only - full multipath in Module 2)**

```bash
# Client creates flow to Exit
curl -X POST http://127.0.0.1:19445/api/flows \
  -H "Content-Type: application/json" \
  -d '{
    "exit_id": "<exit_node_id>",
    "destination": "example.com:80"
  }'

# Response: {"flow_id": "<flow_hex>", "status": "ESTABLISHING"}

# Send data through flow
curl -X POST http://127.0.0.1:19445/api/flows/<flow_id>/send \
  -H "Content-Type: text/plain" \
  -d "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"

# Response: {"bytes_sent": 45, "status": "ACTIVE"}
```

**Check Exit Logs**:
```
INFO  Flow established client=<client_node_id> destination=example.com:80
INFO  Chunk received flow=<flow_id> seq=0 bytes=45
INFO  Egress to destination destination=example.com:80 bytes=45
```

---

## STEP 8: RUN TESTS

### Unit Tests

```bash
# All core unit tests
go test ./core/...

# Specific subsystems
go test ./core/runtime/...              # Degradation policy + state machine
go test ./core/pathcache/...            # PathCache + scoring
go test ./core/diagnostics/...          # Dump safety + formatting
go test ./core/gossip/...               # Budget enforcement
```

**Expected Output**:
```
ok      github.com/iRavenIO/MESHX/core/runtime      0.123s
ok      github.com/iRavenIO/MESHX/core/pathcache    0.089s
ok      github.com/iRavenIO/MESHX/core/diagnostics  0.056s
ok      github.com/iRavenIO/MESHX/core/gossip       0.145s
```

### Integration Tests

```bash
# Full integration test suite
go test -v ./test/integration/...

# Specific tests
go test -v -run TestIntegration_ClientToExitViaRelay ./test/integration/
go test -v -run TestIntegration_RejectUnknownPeer ./test/integration/
go test -v -run TestIntegration_StalenessDegradation ./test/integration/
go test -v -run TestIntegration_WarmStartFromCache ./test/integration/
go test -v -run TestIntegration_NoRetryStorm ./test/integration/
```

---

## TROUBLESHOOTING

### Problem: Node won't start (identity key error)

**Symptom**:
```
ERROR Failed to load identity key error="open /tmp/meshx-keys/client_identity.key: no such file"
```

**Fix**:
```bash
# Verify key exists
ls -l /tmp/meshx-keys/client_identity.key

# Re-generate if missing
./bin/admin-tool keygen --output /tmp/meshx-keys/client_identity.key
```

### Problem: Neighbor session not established

**Symptom**:
```
WARN  Dial failed peer=<relay> error="unauthorized node"
```

**Fix**:
```bash
# Verify AddNode update exists and is valid
./bin/admin-tool verify --update /tmp/meshx-updates/relay_addnode.pb --admin-key /tmp/meshx-keys/admin.key

# Check epochs are correct (must be unique and increasing)
./bin/admin-tool inspect --update /tmp/meshx-updates/relay_addnode.pb
```

### Problem: DumpState returns empty paths

**Symptom**:
```json
{
  "paths": []
}
```

**Diagnosis**:
```bash
# Check path discovery logs
grep "Path discovered" /tmp/meshx-logs/client.log

# Check if exit is reachable
./bin/meshx-diag --addr 127.0.0.1:19445 trace-route --exit <exit_node_id>
```

**Fix**:
- Wait 30-60 seconds for path discovery to complete
- Verify relay is connected (`neighbors` should show relay)
- Check relay can reach exit

### Problem: Staleness state is STALE or TOO_STALE

**Symptom**:
```json
{
  "staleness": "TOO_STALE"
}
```

**Diagnosis**:
```bash
# Check MaxEpoch vs. latest admin updates
curl http://127.0.0.1:19445/diagnostics/dump | jq '.max_epoch'

# Check gossip anti-entropy logs
grep "CPDigest" /tmp/meshx-logs/client.log
```

**Fix**:
- Verify admin updates are propagating via gossip
- Check SUH is up to date in bootstrap bundle
- Restart node to re-sync via bootstrap

---

## CLEANUP

```bash
# Stop all nodes (Ctrl+C in each terminal)

# Remove temporary files
rm -rf /tmp/meshx-keys
rm -rf /tmp/meshx-updates
rm -rf /tmp/meshx-configs
rm -rf /tmp/meshx-state
```

---

## NEXT STEPS

- **Module 2**: Multipath scheduling, full ACK/SACK, BBR congestion control
- **Module 3**: Platform wrappers (iOS, Android, macOS, Windows, Linux)
- **Module 4**: Admin portal (web + macOS TUI with YubiKey)
- **Phase Z**: Real-world deployment (invite-only, controlled)

---

**END OF RUNBOOK**

For additional help, see:
- `docs/MODULE_1_CORE_ENGINE.md` - Architecture specification
- `docs/PHASE_X_INTEGRATION.md` - Chaos testing guide
- `docs/OPERATOR_RUNBOOK.md` - Production operations
