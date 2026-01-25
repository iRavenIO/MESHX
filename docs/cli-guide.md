# MESHX CLI Guide

This guide covers the usage of all MESHX command-line tools.

## Table of Contents

1. [Admin Tool](#admin-tool)
2. [Client Node](#client-node)
3. [Relay Node](#relay-node)
4. [Exit Node](#exit-node)
5. [Quick Start Example](#quick-start-example)

---

## Admin Tool

The `admin-tool` is used to manage admin keys, create authorization updates, and sign batches.

### Commands

#### Generate Admin Keys

Generate a new Ed25519 keypair for admin operations:

```bash
./bin/admin-tool keygen --output admin.key
```

Output:
- `admin.key` - Private key (keep this secret!)
- `admin.key.pub` - Public key (hex-encoded, distribute to all nodes)

Example output:
```
Admin keypair generated successfully:
  Private key: admin.key (keep this secret!)
  Public key:  admin.key.pub
  Public key (hex): a1b2c3d4e5f6...
  Admin NodeID: f1e2d3c4b5a6...

Distribute the public key to all nodes for signature verification.
```

#### Add a Node

Create an authorization update to add a node to the network:

```bash
./bin/admin-tool add-node \
  --key admin.key \
  --node-id <node-id-hex> \
  --role relay \
  --epoch 1 \
  --out add-relay1.json
```

**Flags:**
- `--key`: Path to admin private key (default: `admin.key`)
- `--node-id`: Node ID in hex format (required, 64 hex characters)
- `--role`: Node role - `client`, `relay`, or `exit` (default: `relay`)
- `--epoch`: Epoch number (must be monotonically increasing, default: `1`)
- `--not-before`: Unix timestamp for when update becomes valid (default: now)
- `--not-after`: Unix timestamp for when update expires (default: +1 year)
- `--out` / `-o`: Output file (default: `add-node.json`)

**Example:**
```bash
# Generate a node identity first
./bin/relay --identity relay1.key &
# This will generate relay1.key and print the NodeID

# Then authorize that NodeID
./bin/admin-tool add-node \
  --key admin.key \
  --node-id a1b2c3d4e5f67890... \
  --role relay \
  --epoch 1 \
  --out updates/add-relay1.json
```

#### Revoke a Node

Create an update to revoke a node's authorization:

```bash
./bin/admin-tool revoke-node \
  --key admin.key \
  --node-id <node-id-hex> \
  --epoch 1001 \
  --out revoke-node.json
```

**Flags:**
- `--key`: Path to admin private key (default: `admin.key`)
- `--node-id`: Node ID to revoke (required, 64 hex characters)
- `--epoch`: Epoch number (must be > all previous epochs)
- `--not-before`: When revocation takes effect (default: now)
- `--out` / `-o`: Output file (default: `revoke-node.json`)

**Example:**
```bash
./bin/admin-tool revoke-node \
  --key admin.key \
  --node-id a1b2c3d4e5f67890... \
  --epoch 1001 \
  --out updates/revoke-compromised.json
```

#### Sign a Batch (SUH)

Sign a batch of updates to create a Signed Update History (SUH):

```bash
./bin/admin-tool sign-batch \
  --key admin.key \
  --updates updates/ \
  --out batch.json
```

**Flags:**
- `--key`: Path to admin private key (default: `admin.key`)
- `--updates`: Directory containing update JSON files (default: `updates/`)
- `--out` / `-o`: Output file (default: `batch.json`)

The tool will:
1. Load all `.json` files from the updates directory
2. Compute epoch range and Merkle root
3. Sign the batch with the admin key
4. Output the signed batch

**Example:**
```bash
# Create updates directory
mkdir -p updates

# Add several nodes
./bin/admin-tool add-node --key admin.key --node-id abc123... --role relay --epoch 1 --out updates/relay1.json
./bin/admin-tool add-node --key admin.key --node-id def456... --role exit --epoch 2 --out updates/exit1.json
./bin/admin-tool add-node --key admin.key --node-id 789ghi... --role client --epoch 3 --out updates/client1.json

# Sign the batch
./bin/admin-tool sign-batch --key admin.key --updates updates/ --out batch.json
```

---

## Client Node

The client node initiates flows through the overlay network.

### Usage

```bash
./bin/client [flags]
```

### Flags

- `-c, --config`: Config file path (default: searches for `client.yaml` in `.` and `/etc/meshx`)
- `--listen`: Listen address (default: `0.0.0.0:4433`)
- `--identity`: Identity private key file (default: `client.key`, auto-generated if missing)
- `--admin-pub`: Admin public key file for verifying updates (default: `admin.key.pub`)
- `--metrics`: Metrics HTTP endpoint address (default: `0.0.0.0:9090`)

### Example

```bash
# Run with default settings (will generate client.key if not present)
./bin/client

# Run with custom config
./bin/client --config /etc/meshx/client.yaml

# Run with custom identity and listen address
./bin/client --identity keys/client1.key --listen 0.0.0.0:5000
```

### Configuration File (client.yaml)

```yaml
listen_addr: "0.0.0.0:4433"
identity_key: "client.key"
admin_pub_key: "admin.key.pub"
metrics_addr: "0.0.0.0:9090"
```

---

## Relay Node

The relay node forwards traffic through the overlay network.

### Usage

```bash
./bin/relay [flags]
```

### Flags

- `-c, --config`: Config file path (default: searches for `relay.yaml`)
- `--listen`: Listen address (default: `0.0.0.0:4433`)
- `--identity`: Identity private key file (default: `relay.key`)
- `--admin-pub`: Admin public key file (default: `admin.key.pub`)
- `--metrics`: Metrics HTTP endpoint (default: `0.0.0.0:9090`)
- `--max-queues`: Maximum number of relay queues (default: `10000`)
- `--queue-size`: Size of each relay queue (default: `1000`)

### Example

```bash
# Run with defaults
./bin/relay

# Run with custom queue settings
./bin/relay --max-queues 20000 --queue-size 2000

# Run with config file
./bin/relay --config /etc/meshx/relay.yaml
```

### Configuration File (relay.yaml)

```yaml
listen_addr: "0.0.0.0:4433"
identity_key: "relay.key"
admin_pub_key: "admin.key.pub"
metrics_addr: "0.0.0.0:9090"
max_queues: 10000
queue_size: 1000
```

---

## Exit Node

The exit node handles egress traffic from the overlay network.

### Usage

```bash
./bin/exit [flags]
```

### Flags

- `-c, --config`: Config file path (default: searches for `exit.yaml`)
- `--listen`: Listen address (default: `0.0.0.0:4433`)
- `--identity`: Identity private key file (default: `exit.key`)
- `--admin-pub`: Admin public key file (default: `admin.key.pub`)
- `--metrics`: Metrics HTTP endpoint (default: `0.0.0.0:9090`)
- `--allowed-dests`: Allowed destination patterns (default: `["*"]` - allow all)
- `--max-flows`: Maximum concurrent flows (default: `10000`)

### Example

```bash
# Run with defaults (allows all destinations)
./bin/exit

# Run with restricted destinations
./bin/exit --allowed-dests example.com,*.example.org

# Run with config file
./bin/exit --config /etc/meshx/exit.yaml
```

### Configuration File (exit.yaml)

```yaml
listen_addr: "0.0.0.0:4433"
identity_key: "exit.key"
admin_pub_key: "admin.key.pub"
metrics_addr: "0.0.0.0:9090"
allowed_dests:
  - "*"  # Allow all (for testing)
  # - "example.com"
  # - "*.safe-domain.org"
max_flows: 10000
```

---

## Quick Start Example

This example demonstrates setting up a minimal MESHX network with 1 client, 1 relay, and 1 exit node.

### Step 1: Generate Admin Keys

```bash
./bin/admin-tool keygen --output admin.key
```

Save the public key hex from the output.

### Step 2: Start Nodes (generates identity keys)

In separate terminals:

```bash
# Terminal 1: Start relay
./bin/relay --admin-pub admin.key.pub

# Terminal 2: Start exit
./bin/exit --admin-pub admin.key.pub

# Terminal 3: Start client
./bin/client --admin-pub admin.key.pub
```

Each node will print its NodeID. Save these for authorization.

Example output:
```
{"level":"info","msg":"Node identity","node_id":"a1b2c3d4e5f67890..."}
```

### Step 3: Create Authorization Updates

```bash
# Create updates directory
mkdir -p updates

# Authorize the relay (use the NodeID from Terminal 1)
./bin/admin-tool add-node \
  --key admin.key \
  --node-id a1b2c3d4e5f67890... \
  --role relay \
  --epoch 1 \
  --out updates/relay.json

# Authorize the exit (use the NodeID from Terminal 2)
./bin/admin-tool add-node \
  --key admin.key \
  --node-id f1e2d3c4b5a69078... \
  --role exit \
  --epoch 2 \
  --out updates/exit.json

# Authorize the client (use the NodeID from Terminal 3)
./bin/admin-tool add-node \
  --key admin.key \
  --node-id 9876543210fedcba... \
  --role client \
  --epoch 3 \
  --out updates/client.json
```

### Step 4: Sign the Batch

```bash
./bin/admin-tool sign-batch \
  --key admin.key \
  --updates updates/ \
  --out bootstrap.json
```

### Step 5: Distribute Updates

Distribute `admin.key.pub` and `bootstrap.json` to all nodes. In production, nodes would load these files on startup to build their initial `AdminState`.

### Step 6: Monitor Metrics

Visit the metrics endpoints:
- Relay: http://localhost:9090/metrics
- Exit: http://localhost:9091/metrics (if using different port)
- Client: http://localhost:9092/metrics (if using different port)

Example Prometheus scrape config:
```yaml
scrape_configs:
  - job_name: 'meshx'
    static_configs:
      - targets:
        - 'localhost:9090'  # relay
        - 'localhost:9091'  # exit
        - 'localhost:9092'  # client
```

---

## Notes

### Current Implementation Status

**Phase 7 (Completed):**
- Admin tool with keygen, add-node, revoke-node, sign-batch commands ✅
- Client, Relay, Exit node CLI skeletons ✅
- Configuration file support (viper) ✅
- Logging (zap) ✅
- Metrics endpoint (Prometheus) ✅
- Identity key generation ✅

**Not Yet Implemented (Future Work):**
- Full network transport (QUIC sessions)
- Neighbor handshakes and management
- Gossip and anti-entropy protocols
- Flow setup and data forwarding
- Path discovery and multipath scheduling
- Congestion control and queue management

The current CLIs demonstrate the structure and configuration of the system. Full networking features will be integrated in future development phases.

### Security Notes

1. **Protect Admin Keys**: The `admin.key` file controls network authorization. Store it securely and never commit it to version control.

2. **NodeID Binding**: Each node's identity is cryptographically bound to its Ed25519 public key via `NodeID = SHA256(ed25519_public_key)`. This prevents impersonation.

3. **Epoch Monotonicity**: Epochs must increase monotonically. Nodes reject updates with epochs ≤ their current max epoch to prevent rollback attacks.

4. **Update Expiry**: AddNode updates have NotBefore/NotAfter timestamps. Nodes reject expired or not-yet-valid updates.

5. **Revocation**: RevokeNode updates are permanent and don't expire (NotAfter = zero time). Once revoked, a NodeID cannot be re-authorized.

### Troubleshooting

**Issue: "failed to load admin public key"**
- Ensure `admin.key.pub` exists and contains valid hex-encoded Ed25519 public key
- Verify file permissions (should be readable)

**Issue: "invalid key size"**
- Ed25519 private keys must be exactly 64 bytes
- Ed25519 public keys must be exactly 32 bytes
- Re-generate keys using `admin-tool keygen` or node startup

**Issue: "failed to read config"**
- Check YAML syntax in config file
- Ensure config file path is correct
- Config files are optional - CLI will work with flag-based config

**Issue: "metrics server failed"**
- Port may already be in use
- Change metrics port using `--metrics` flag
- Check firewall settings

---

## Next Steps

For full deployment:
1. Review [deployment.md](deployment.md) for production setup
2. Check [architecture.md](architecture.md) for system design
3. See [protocol.md](protocol.md) for wire format details
4. Read [api.md](api.md) for internal API documentation
