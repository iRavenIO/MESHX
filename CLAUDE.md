# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

MESHX is a production-grade, decentralized overlay network in Go designed for extreme censorship environments. It implements gossip-based serverless architecture, multi-hop onion routing, multipath transport with BBR congestion control, and admin-signed policy updates.

**Three node types**: Client (end users), Relay (traffic forwarding), Exit (internet gateway)

**Key properties**: No central servers, invitation-only membership, two-layer encryption (per-hop + E2E), adaptive modes (A/B/C/D) for censorship resistance.

## Build & Development Commands

### Core Network Components
```bash
# Build all binaries
go build -o bin/relay ./cmd/relay
go build -o bin/exit ./cmd/exit
go build -o bin/client ./cmd/client
go build -o bin/meshx-relay ./cmd/meshx-relay
go build -o bin/meshx-exit ./cmd/meshx-exit
go build -o bin/meshx-admin ./cmd/meshx-admin
go build -o bin/admin-tool ./cmd/admin-tool

# Run tests
go test -v -race ./...
go test -v -race -coverprofile=coverage.out ./...

# Run specific package tests
go test -v -race ./internal/dataplane/...
go test -v -race ./core/membership/...
go test -v -race ./core/gossip/...

# Format and lint
go fmt ./...
go vet ./...
golangci-lint run ./...
```

### Chaos Testing
```bash
cd tools/chaos

# CI mode (fast, ~45 min)
CHAOS_CI_MODE=1 ./run_phase_x.sh

# Individual scenarios
go test -v -timeout 10m -run TestScenario_S1_InternetFlapping ./scenarios/...
go test -v -timeout 15m -run TestScenario_S2_LongPartition ./scenarios/...
go test -v -timeout 10m -run TestScenario_S3_GossipAttack ./scenarios/...
go test -v -timeout 5m -run TestScenario_S4_SeedFailure ./scenarios/...
go test -v -timeout 30m -run TestScenario_S5_SoakTest ./scenarios/...
```

### Client Applications
```bash
# Manager v2 (web-based node management)
cd client/manager/v2
go build -o meshx-manager ./cmd/main.go
./meshx-manager  # Runs on localhost:8889

# Desktop client
cd client/cmd/meshx-desktop
go build -o meshx-desktop .
```

### Admin Tool (Crisis Operations)
```bash
cd cmd/meshx-admin
go build -o meshx-admin .

# Issue test plan
./meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS \
  --duration 12h \
  --rationale "Testing" \
  --sign-key operator.key

# Collect reports
./meshx-admin reports collect --testplan-id <id>

# Issue config
./meshx-admin config issue \
  --actions set_behavior_profile:cautious \
  --targets role:client \
  --duration 24h \
  --rationale "Responding to blocking"
```

## Architecture

### Directory Structure
```
core/                    # v2 refactored network core
├── adminstate/         # Admin state, epochs, merkle trees
├── controlplane/       # Update validation, staleness tracking
├── dataplane/          # Flow setup, chunking, E2E encryption
├── membership/         # SWIM failure detection, handshakes
├── gossip/             # Gossip protocol, priority queues
├── pathcache/          # Path discovery, ranking, BBR
├── proto/              # Protocol buffer definitions
└── integration/        # Integration tests

internal/               # v1 legacy core (parallel to core/)
├── crypto/             # Ed25519, X25519, AES-GCM, HKDF
├── controlplane/       # v1 control plane
├── membership/         # v1 SWIM implementation
├── gossip/             # v1 gossip protocol
├── dataplane/          # v1 data plane
├── multipath/          # Multipath routing, BBR
└── transport/          # QUIC transport

cmd/                    # CLI entry points
├── relay/              # Basic relay node
├── exit/               # Basic exit node
├── client/             # Basic client node
├── meshx-relay/        # v2 relay node
├── meshx-exit/         # v2 exit node
├── meshx-admin/        # Crisis operations CLI
└── admin-tool/         # Key generation, node signing

client/                 # End-user applications
├── manager/v2/         # Manager v2 (YubiKey, enrollment, web UI)
├── meshx-client/       # Desktop client (Wails/Svelte)
├── desktop/            # Desktop components (macOS, exit selector)
└── bootstrap/          # Node bootstrap logic

tools/chaos/            # Chaos testing framework
├── lib/                # Harness, fault injection, hooks
├── scenarios/          # S1-S5 test scenarios
└── run_phase_x.sh      # Main test runner

docs/                   # 40+ documentation files
```

### Network Layers

1. **Crypto (Layer 1)**: Ed25519 identity keys, X25519 ephemeral DH, AES-256-GCM/ChaCha20-Poly1305, HKDF key derivation
2. **Transport (Layer 2)**: QUIC with TLS 1.3
3. **Control Plane (Layer 3)**: Admin-signed updates, gossip dissemination, anti-entropy (CPDigest), staleness detection
4. **Membership (Layer 4)**: SWIM failure detection, claims system, reputation scoring, bootstrap
5. **Data Plane (Layer 5)**: Flow setup (X25519 DH), per-chunk key ratcheting, two-layer encryption, reassembly with SACK
6. **Multipath (Layer 6)**: Random walk path discovery, PathCache ranking, BBR congestion control, delay-aware scheduling

### Key Protocols

**Gossip Priority Queues**:
- P0: Control plane (admin updates, critical state) - never dropped
- P1: Membership (SWIM, claims)
- P2: Data plane (replication)

**Flow Setup**:
```
Client → Exit: FlowSetup(client_ephemeral_pubkey)
Exit → Client: FlowSetupAck(exit_ephemeral_pubkey)
Derive: E2E_master = HKDF(DH(client_eph, exit_pub), "meshx-e2e-master")
Split: CK_up, CK_down = HKDF(E2E_master, "chain-keys")
Per-chunk: new_ck = H(ck||0x01), mk = H(ck||0x02)
```

**Chunk Format**:
```
[hop_len:2][hop_ciphertext:N][e2e_len:2][e2e_ciphertext:M]
```
- Hop layer: AES-GCM encrypted routing header (flow ID, path ID, TTL, next hop token)
- E2E layer: AES-GCM + HMAC-SHA256 encrypted payload

**Admin Updates** (epoch-monotonic, Ed25519-signed):
- AddNode, RevokeNode, NodePolicy, GlobalPolicy, SeedList, AdminKeyRotation

**SWIM Messages**:
- Ping/Ack (direct), PingReq (indirect via intermediary)
- Alive/Suspect/Failed state propagation
- Incarnation numbers prevent zombie nodes

### Adaptive Modes (Iran Threat Model)

| Mode | Trigger | Chunk Size | Latency | Success Rate |
|------|---------|------------|---------|--------------|
| A (Normal) | Default | Full | <100ms | 95%+ |
| B (Shaped) | SNI blocking detected | 8-16KB | +50-100ms | 70-85% |
| C (Restricted) | 16KB curtain detected | 4-8KB | +200-500ms | 30-50% |
| D (DTN) | Full blackout | Store-forward | 1-10min+ | Eventual |

## Key Patterns

### Identity Binding
```go
NodeID = SHA256(ed25519_public_key)  // Prevents Sybil attacks
```

### Update Validation
```go
// All admin updates must have:
// 1. Valid Ed25519 signature from admin key
// 2. Monotonically increasing epoch
// 3. Valid time window (NotBefore <= now <= NotAfter)
```

### Resource Bounds
```go
// Hard limits prevent exhaustion attacks
MaxGossipQueue = 10000
MaxZombieEntries = 100
MaxRetryQueue = 1000
DialRateLimit = 60/min
ReconnectRateLimit = 30/min
```

### 7 Critical Invariants (Validated by Chaos Tests)
1. NO_SELF_REVOCATION: Only admin signatures trigger revocation
2. BOUNDED_RESOURCES: All queues hard-capped
3. NO_RETRY_STORM: Rate limits enforced
4. NO_OSCILLATION: Max 5 state changes per 60s
5. CONTROL_PLANE_PRIORITY: P0 messages never dropped
6. AUTH_BOUNDARY: No sessions without valid AddNode
7. FORWARD_SECRECY: Key rotation within 24h

## Testing

### Test Coverage
- crypto: 95%
- controlplane: 67.6%
- membership: 67.9%
- dataplane: 60.4%
- multipath: 78.8%

### Chaos Scenarios
- S1: Internet Flapping (latency, jitter, packet loss)
- S2: Long Partition (hours-long network splits)
- S3: Gossip Attack (malicious nodes drop P0, spam claims)
- S4: Seed Failure (majority seeds offline)
- S5: Soak Test (72h continuous operation, leak detection)

## CI/CD

**Triggers**:
- Version tags (v*.*.*): Full release build + Docker push
- Push to main/develop: Fast tests
- PRs: Chaos tests in CI mode
- Nightly: Full chaos suite

**Workflows** (`.github/workflows/`):
- `docker-build.yml`: Build and push containers
- `phase-x-chaos.yml`: Chaos test validation

## Documentation Map

| Document | Purpose |
|----------|---------|
| `docs/architecture.md` | System design deep-dive |
| `docs/api.md` | Package API reference |
| `docs/deployment.md` | Production deployment guide |
| `docs/cli-guide.md` | Admin tool usage |
| `docs/IRAN_THREAT_MODEL.md` | Censorship patterns and responses |
| `docs/MODE_BEHAVIOR.md` | Adaptive mode A/B/C/D details |
| `docs/CRISIS_OPERATOR_RUNBOOK.md` | Crisis response procedures |
| `docs/METRICS_CATALOG.md` | Prometheus metrics reference |
| `docs/CLIENT_ARCHITECTURE.md` | Desktop client design |
| `docs/IMPLEMENTATION_SUMMARY.md` | Phase completion status |

## Environment & Configuration

Nodes configured via YAML or environment variables (Viper):
- `MESHX_LISTEN_ADDR`: QUIC listen address
- `MESHX_ADMIN_PUBKEY`: Admin public key (hex)
- `MESHX_IDENTITY_KEY`: Node identity key path
- `MESHX_SEEDS`: Comma-separated seed endpoints
- `MESHX_METRICS_ADDR`: Prometheus metrics address

## Quick Reference

```bash
# Generate admin key pair
./admin-tool keygen --output admin.key

# Add a node to the network
./admin-tool add-node \
  --node-id <hex> \
  --role relay \
  --admin-key admin.key

# Start a relay node
./meshx-relay \
  --listen 0.0.0.0:8443 \
  --admin-pubkey <hex> \
  --identity-key node.key

# Run chaos tests
CHAOS_CI_MODE=1 ./tools/chaos/run_phase_x.sh
```
