# MESHX MODULE 1: Core Network Engine — Implementation Plan

**Version**: 1.0
**Date**: 2026-01-26
**Status**: Implementation-Ready Specification

---

## EXECUTIVE SUMMARY

Module 1 extracts and refactors the "truth" of MESHX networking into a unified `/core` package. This core runs in role modes (client/relay/exit), enforces all hard constraints, and provides a stable API for platform-specific wrappers.

**Key Decisions**:
- **Wire Format**: Protobuf (strong schema, versioning, frozen format enforcement)
- **Transport**: QUIC with Noise-style handshake inside control stream
- **State Machine**: INIT → BOOTSTRAP → DISCOVER → CONNECT → STEADY → STALE → DEGRADED
- **Concurrency Model**: Actor-style with bounded worker pools and explicit budgets

---

## HARD CONSTRAINTS (MUST FOLLOW)

1. **NO** online control-plane server/cluster. **NO** CP RPC endpoint. No directory service.
2. Only global authority is an **OFFLINE** admin signing key (with key rotation). Admin-signed updates propagate only via neighbor-only gossip/anti-entropy and may be delayed/partial/lost.
3. Nodes keep only local views; no node has global topology or full membership list.
4. Invite-only membership: a node is authorized only if it has an admin-signed AddNode binding NodeID → identity public key fingerprint.
5. Security: E2E payload confidentiality (Relays cannot decrypt), hop integrity/authentication, replay protection, forward secrecy (per-chunk preferred), strict identity binding.
6. Resilience: graceful degradation under stale control-plane state; **NEVER self-revoke** (REVOKED only on admin-signed revoke for self); bounded resources; no retry storms; no oscillation.
7. Performance-first: warm-start sub-second, cold-start fast via caching + parallel probing; multipath and full loss recovery will be completed in later modules.

---

## PHASE Z DEPLOYMENT CHOICES (FIXED)

- Relay + Exit nodes: Linux only (systemd services).
- Clients: iOS, Android, macOS, Windows, Linux.
- Admin: Web portal for request intake + macOS terminal TUI for review/signing using a hardware key (YubiKey).
- Core MUST NOT talk to the admin web portal at runtime. The portal is onboarding-only.

---

## REPO STRUCTURE DECISION (FIXED — MONOREPO)

This is a monorepo. Organize code as:

```
/core        -> Go-only core engine (NO UI, NO OS-specific code)
/apps        -> platform apps/wrappers (later modules; do not build now)
/cmd         -> thin binaries that start /core in role mode
/tools       -> chaos, packaging, release tooling
/docs        -> docs
```

Core must **NEVER** import from `/apps`. `/apps` may import `/core`.

---

## WIRE FORMAT RULE (FIXED)

**Choice**: Protobuf (Protocol Buffers)

**Rationale**:
1. **Strong schema enforcement**: Field numbers prevent accidental breaking changes
2. **Frozen format compatibility**: Phase Y design lock-in requires version stability
3. **Code generation**: Compile-time type safety catches errors early
4. **Industry standard**: Well-tested, mature ecosystem
5. **Performance**: Compact binary encoding, faster than JSON/CBOR for structured data
6. **Versioning**: Clear evolution path (add fields, deprecate fields) without breaking Gen 1

No ad-hoc JSON on the wire. JSON may be used ONLY for local debug output (DumpState).

**Protobuf Setup**:
```bash
# Install protoc-gen-go
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest

# Generate Go code
protoc --go_out=. --go_opt=paths=source_relative \
  core/proto/*.proto
```

---

## SESSION KEY DERIVATION RULE (FIXED FOR MODULE 1)

- Transport: QUIC (quic-go).
- Derive overlay session keys using an explicit Noise-style handshake INSIDE a QUIC control stream.
- Do NOT depend on quic-go TLS exporter APIs unless already proven in this repo.
- Post-handshake, bind the peer identity to admin-signed AddNode fingerprint.

---

## 1. /CORE ARCHITECTURE BLUEPRINT

### Package Layout

```
/core/
├── proto/
│   ├── admin.proto          # AdminUpdate, AdminBatch (SUH), update types
│   ├── session.proto        # Hello, Noise handshake messages
│   ├── gossip.proto         # CPDigest, CPGetRange, CPRangeResp, Claim
│   ├── dataplane.proto      # HopHeader, Chunk, FlowSetup, Ack/Sack
│   └── diagnostics.proto    # DumpState, TraceRoute messages
│
├── identity/
│   ├── identity.go          # Ed25519 key generation, NodeID derivation
│   ├── keystore.go          # Interface: KeyStore (file-based + OS keychain hook)
│   └── identity_test.go
│
├── crypto/
│   ├── noise.go             # Noise handshake (XXpsk0 pattern)
│   ├── session.go           # Session key derivation, AEAD wrapper
│   ├── hkdf.go              # HKDF key derivation helpers
│   └── crypto_test.go
│
├── controlplane/
│   ├── types.go             # AdminUpdate, AdminBatch, NodeEntry
│   ├── state.go             # AdminState: verification, storage, queries
│   ├── validator.go         # Signature verification, epoch monotonicity
│   ├── staleness.go         # Staleness computation (FRESH/STALE/TOO_STALE)
│   ├── antientropy.go       # CPDigest reconciliation
│   ├── store.go             # Persistent storage (bolt/badger)
│   └── controlplane_test.go
│
├── membership/
│   ├── neighbor.go          # Neighbor session state, health tracking
│   ├── manager.go           # NeighborManager: degree management, candidate selection
│   ├── candidates.go        # CandidateSource: bootstrap, hints, observations
│   ├── diversity.go         # Diversity scoring (region/asn/role)
│   ├── budgets.go           # Token buckets: dial, probe, gossip rates
│   └── membership_test.go
│
├── gossip/
│   ├── protocol.go          # Gossip message types (P0/P1/P2)
│   ├── fanout.go            # Fanout scheduler with priority queues
│   ├── queue.go             # Bounded priority queue (10k limit)
│   ├── claims.go            # Claim validation, TTL, corroboration
│   └── gossip_test.go
│
├── transport/
│   ├── quic.go              # QUIC connection wrapper (quic-go)
│   ├── session.go           # Overlay session: control + data streams
│   ├── handshake.go         # Identity proof + Noise handshake over control stream
│   ├── multiplex.go         # Stream multiplexing (control, data, diagnostics)
│   └── transport_test.go
│
├── dataplane/
│   ├── flow.go              # Flow state (Client/Exit), FlowSetup handshake
│   ├── chunk.go             # Chunk format, hop AEAD, E2E encryption
│   ├── keys.go              # E2E key derivation (DH + HKDF), ratcheting
│   ├── skeleton.go          # Minimal single-path send/recv (Module 1)
│   └── dataplane_test.go
│
├── pathcache/
│   ├── cache.go             # PathCache: top 3 paths per Exit
│   ├── probe.go             # Path probing loop with budgets
│   ├── scoring.go           # Path scoring: RTT/loss/BW + reputation
│   ├── store.go             # Persistent cache (bolt/badger)
│   └── pathcache_test.go
│
├── runtime/
│   ├── engine.go            # Main Engine: lifecycle FSM coordinator
│   ├── state_machine.go     # State transitions with hysteresis/cooldowns
│   ├── role.go              # Role-specific behavior (client/relay/exit)
│   ├── degradation.go       # Degradation policy under staleness
│   └── runtime_test.go
│
├── diagnostics/
│   ├── dump.go              # DumpState: JSON snapshot (no secrets)
│   ├── traceroute.go        # TraceRoute: TTL-based path diagnostic
│   ├── events.go            # Event stream (state changes, neighbor events, epoch updates)
│   └── diagnostics_test.go
│
├── storage/
│   ├── interface.go         # Storage interface (KV store abstraction)
│   ├── bolt.go              # Bolt implementation
│   ├── gc.go                # GC policies (epoch/time-based retention)
│   └── storage_test.go
│
├── config/
│   ├── config.go            # Config struct, YAML loading
│   ├── defaults.go          # Per-role defaults (client/relay/exit)
│   ├── validation.go        # Config validation
│   └── config_test.go
│
└── api/
    ├── engine.go            # Public API: Start, Stop, Connect, Disconnect
    ├── status.go            # Status snapshot (uptime, neighbors, staleness, flows)
    ├── events.go            # Event subscription interface
    └── api_test.go
```

### Responsibilities

| Package | Responsibility |
|---------|---------------|
| **proto** | Wire format definitions (Protobuf), canonical encoding |
| **identity** | Ed25519 keys, NodeID derivation, keystore abstraction |
| **crypto** | Noise handshake, session keys, AEAD operations |
| **controlplane** | Admin update verification, epoch enforcement, staleness, anti-entropy |
| **membership** | Neighbor sessions, degree management, candidate selection, DoS budgets |
| **gossip** | Priority queues, fanout, claims validation |
| **transport** | QUIC sessions, handshake, stream multiplexing |
| **dataplane** | Flow setup, chunk encryption, E2E keys, skeleton forwarding |
| **pathcache** | Path storage, probing, scoring, TTL eviction |
| **runtime** | Main FSM, role-specific behavior, degradation policy |
| **diagnostics** | DumpState, TraceRoute, event stream |
| **storage** | Persistence abstraction, GC policies |
| **config** | YAML config, validation, per-role defaults |
| **api** | Public interface for wrappers (Start/Stop/Status/Events) |

### Concurrency Model

**Actor-Style Architecture**:
- Each subsystem runs as a goroutine with a mailbox (channel)
- Bounded worker pools for I/O-heavy tasks (dial, probe, gossip send)
- Explicit budgets enforced via token buckets (no storms)

**Main Goroutines**:
```
runtime.Engine (coordinator)
  ├── controlplane.Worker (admin updates, anti-entropy)
  ├── membership.Manager (neighbor lifecycle)
  ├── gossip.Scheduler (P0/P1/P2 fanout)
  ├── pathcache.ProbeLoop (path health checks)
  └── dataplane.ForwardLoop (chunk forwarding, Module 1 skeleton)

Worker Pools:
  ├── DialPool (max 10 concurrent dials)
  ├── ProbePool (max 20 concurrent probes)
  └── GossipSendPool (max 50 concurrent sends)
```

**Message Passing**:
```go
type Event interface {
    EventType() string
}

type Mailbox chan Event

// Example: Neighbor state change
type NeighborUpEvent struct {
    NodeID   NodeID
    Session  *Session
}

// Engine receives events from subsystems
engine.Events <- NeighborUpEvent{...}
```

**Shutdown**:
- Graceful shutdown: close mailboxes, wait for goroutines
- Timeout: 10s hard deadline
- Persist critical state before exit (AdminState, PathCache)

---

## 2. SUBSYSTEM INTERFACES (GO-STYLE)

### 2.1 Identity & NodeID

```go
package identity

import (
    "crypto/ed25519"
    "crypto/sha256"
)

// NodeID is SHA-256(Ed25519 PublicKey)
type NodeID [32]byte

// IdentityKey wraps Ed25519 keypair
type IdentityKey struct {
    Public  ed25519.PublicKey
    Private ed25519.PrivateKey
}

// DeriveNodeID computes NodeID from public key
func DeriveNodeID(pub ed25519.PublicKey) NodeID {
    return sha256.Sum256(pub)
}

// Generate creates a new identity keypair
func Generate() (*IdentityKey, error)

// KeyStore abstracts key storage
type KeyStore interface {
    // Store saves key (encrypted if keychain-backed)
    Store(key *IdentityKey) error

    // Load retrieves key
    Load() (*IdentityKey, error)

    // Exists checks if key is present
    Exists() bool

    // Delete removes key (for testing)
    Delete() error
}

// FileKeyStore is file-based implementation (Module 1)
type FileKeyStore struct {
    Path string
}

// OS-specific implementations (future):
// - KeychainStore (macOS)
// - CredentialManagerStore (Windows)
// - KeystoreStore (Android)
```

### 2.2 AdminState Store

```go
package controlplane

import (
    "time"
    "github.com/iRavenIO/MESHX/core/proto"
)

// AdminState is the local control-plane truth
type AdminState struct {
    store      Storage
    adminKeys  *AdminKeySet
    maxEpoch   uint64
    latestSUH  *proto.AdminBatch
    updates    map[uint64]*proto.AdminUpdate
    nodes      map[NodeID]*NodeEntry
    revocations map[NodeID]*proto.RevokeNode
}

type NodeEntry struct {
    NodeID          NodeID
    Role            proto.NodeRole
    IdentityPubKey  []byte
    AddedEpoch      uint64
    PolicyProfile   string
}

type AdminKeySet struct {
    Keys map[uint32]ed25519.PublicKey  // keyID -> pubkey
}

// Interface
type AdminStateStore interface {
    // ApplyUpdate validates and applies an admin update
    ApplyUpdate(update *proto.AdminUpdate) error

    // IsAuthorized checks if NodeID is authorized
    IsAuthorized(nodeID NodeID) (role proto.NodeRole, authorized bool)

    // IsRevoked checks if NodeID is revoked
    IsRevoked(nodeID NodeID) bool

    // CurrentSeedList returns admin-signed seed list
    CurrentSeedList() []Endpoint

    // CurrentGlobalPolicy returns current global policy
    CurrentGlobalPolicy() *proto.GlobalPolicy

    // ComputeStaleness returns current staleness state
    ComputeStaleness(now time.Time) StalenessState

    // MaxEpoch returns highest seen epoch
    MaxEpoch() uint64

    // LatestSUH returns latest SUH batch
    LatestSUH() *proto.AdminBatch

    // AntiEntropy reconciliation
    GenerateCPDigest() *proto.CPDigest
    HandleCPDigest(peer NodeID, digest *proto.CPDigest) (*proto.CPGetRange, error)
    HandleCPGetRange(req *proto.CPGetRange) (*proto.CPRangeResp, error)
    ApplyCPRangeResp(resp *proto.CPRangeResp) error
}

type StalenessState int
const (
    FRESH StalenessState = iota
    STALE
    TOO_STALE
)

// Staleness thresholds (configurable)
type StalenessConfig struct {
    FreshThreshold    time.Duration  // 2h
    StaleThreshold    time.Duration  // 24h
}
```

### 2.3 Neighbor Session Manager

```go
package membership

import (
    "time"
    "github.com/quic-go/quic-go"
    "github.com/iRavenIO/MESHX/core/transport"
)

// Neighbor represents an authenticated peer session
type Neighbor struct {
    NodeID        NodeID
    Role          proto.NodeRole
    Endpoint      Endpoint
    Session       *transport.Session

    // Health
    State         NeighborState
    SRTT          time.Duration
    LastSeen      time.Time
    FailureCount  int

    // Budgets
    GossipBucket  *TokenBucket
    DialBucket    *TokenBucket
}

type NeighborState int
const (
    NEIGHBOR_UP NeighborState = iota
    NEIGHBOR_SUSPECT
    NEIGHBOR_DOWN
)

type NeighborManager interface {
    // AddNeighbor establishes a new neighbor session
    // Returns error if already exists, not authorized, or revoked
    AddNeighbor(conn quic.Connection, initiator bool) (*Neighbor, error)

    // RemoveNeighbor closes session and removes neighbor
    RemoveNeighbor(nodeID NodeID) error

    // GetNeighbor retrieves neighbor by NodeID
    GetNeighbor(nodeID NodeID) (*Neighbor, bool)

    // ListNeighbors returns all neighbors
    ListNeighbors() []*Neighbor

    // NeighborCount returns current neighbor count
    NeighborCount() int

    // MaintainDegree ensures neighbor count within target range
    // Dials new candidates if below target, evicts if above max
    MaintainDegree() error

    // UpdateHealth updates neighbor health state (SWIM-style)
    UpdateHealth(nodeID NodeID, state NeighborState)

    // CheckBudget checks if action is allowed (gossip/dial/probe)
    CheckBudget(nodeID NodeID, action string) bool
}

// DegreeConfig defines neighbor count targets
type DegreeConfig struct {
    Target int  // Client: 20, Relay/Exit: 40
    Max    int  // Client: 40, Relay/Exit: 80
}
```

### 2.4 Membership Runtime (Candidate Selection)

```go
package membership

// CandidateSource provides candidate endpoints for dialing
type CandidateSource interface {
    // GetCandidates returns up to N candidates
    GetCandidates(n int) []Candidate

    // AddHint adds a ContactHint (from gossip claims)
    AddHint(hint *proto.ContactHint) error

    // RecordSuccess marks endpoint as good (observation)
    RecordSuccess(endpoint Endpoint, nodeID NodeID)

    // RecordFailure marks endpoint as bad
    RecordFailure(endpoint Endpoint)
}

type Candidate struct {
    Endpoint     Endpoint
    Source       CandidateSourceType
    DiversityTag DiversityTag
    Score        float64
    LastAttempt  time.Time
}

type CandidateSourceType int
const (
    SOURCE_BOOTSTRAP CandidateSourceType = iota
    SOURCE_HINT
    SOURCE_OBSERVATION
)

type DiversityTag struct {
    Region string
    ASN    uint32
    Role   proto.NodeRole
}

// DiversityScorer computes candidate scores with diversity weighting
type DiversityScorer interface {
    // Score computes score with diminishing returns for same region/ASN
    Score(candidate Candidate, currentNeighbors []*Neighbor) float64
}

// Diversity scoring formula:
// score = base_score * (1 - 0.2 * same_region_count) * (1 - 0.3 * same_asn_count)
```

### 2.5 Staleness & Degradation Controller

```go
package runtime

import "time"

// DegradationPolicy defines behavior under staleness
type DegradationPolicy interface {
    // ShouldAcceptNeighbor checks if new neighbor should be accepted
    ShouldAcceptNeighbor(staleness StalenessState, role proto.NodeRole) bool

    // ShouldAcceptFlow checks if new flow should be accepted
    ShouldAcceptFlow(staleness StalenessState, role proto.NodeRole) bool

    // GetDialBudget returns dial budget based on staleness
    GetDialBudget(staleness StalenessState) int

    // GetProbeBudget returns probe budget based on staleness
    GetProbeBudget(staleness StalenessState) int

    // GetGossipBudget returns gossip budget based on staleness
    GetGossipBudget(staleness StalenessState) int
}

// Default degradation policy:
// FRESH:     Accept all, full budgets
// STALE:     Accept all, reduce budgets by 50%
// TOO_STALE: Reject new neighbors/flows, reduce budgets by 80%

type DegradationPolicyImpl struct {
    Role proto.NodeRole
}

func (p *DegradationPolicyImpl) ShouldAcceptNeighbor(staleness StalenessState, role proto.NodeRole) bool {
    switch staleness {
    case FRESH, STALE:
        return true
    case TOO_STALE:
        return false  // Do NOT accept new neighbors when too stale
    }
    return false
}

func (p *DegradationPolicyImpl) ShouldAcceptFlow(staleness StalenessState, role proto.NodeRole) bool {
    switch staleness {
    case FRESH, STALE:
        return true
    case TOO_STALE:
        return false  // Do NOT accept new flows when too stale
    }
    return false
}

// Hysteresis: state transitions require MIN_DURATION in state before change
const (
    FRESH_TO_STALE_MIN_DURATION    = 5 * time.Minute
    STALE_TO_TOO_STALE_MIN_DURATION = 30 * time.Minute
)
```

### 2.6 Path Management

```go
package pathcache

import "time"

// PathCache stores top paths per Exit
type PathCache interface {
    // AddPath adds or updates a path
    AddPath(exitID NodeID, path *Path) error

    // GetPaths returns top N paths to exit
    GetPaths(exitID NodeID, n int) []*Path

    // UpdateMetrics updates path health metrics
    UpdateMetrics(pathID PathID, metrics *PathMetrics) error

    // Prune removes expired paths
    Prune() error
}

type Path struct {
    PathID    PathID
    ExitID    NodeID
    Hops      []NodeID  // [Relay1, Relay2, Exit]
    Metrics   *PathMetrics
    LastProbe time.Time
    TTL       time.Time
}

type PathMetrics struct {
    RTT       time.Duration
    Loss      float64   // 0.0 - 1.0
    BW        uint64    // bits/sec (estimated)
    Jitter    time.Duration
}

type PathID [16]byte  // Random ID per path

// ProbeLoop runs periodic path health checks
type ProbeLoop interface {
    // Start begins probing loop
    Start() error

    // Stop halts probing
    Stop()

    // ProbeNow triggers immediate probe (rate-limited)
    ProbeNow(exitID NodeID) error
}

// Probe budget: max 20 concurrent probes, max 10 probes/sec globally
```

### 2.7 Data-Plane Skeleton (Module 1)

```go
package dataplane

import "github.com/iRavenIO/MESHX/core/proto"

// Flow represents E2E encrypted flow (Client ↔ Exit)
type Flow struct {
    FlowID       FlowID
    LocalNodeID  NodeID
    RemoteNodeID NodeID  // Exit for Client, Client for Exit
    Role         FlowRole

    // E2E keys
    E2EMasterKey []byte
    CK_up        []byte  // Chain key upload
    CK_down      []byte  // Chain key download

    // State
    State        FlowState
    NextSeq      uint64
    RecvWindow   *ReassemblyWindow
}

type FlowRole int
const (
    FLOW_CLIENT FlowRole = iota
    FLOW_EXIT
)

type FlowState int
const (
    FLOW_ESTABLISHING FlowState = iota
    FLOW_ACTIVE
    FLOW_CLOSING
    FLOW_CLOSED
)

type FlowID [16]byte

// DataPlane interface (Module 1: minimal single-path)
type DataPlane interface {
    // CreateFlow initiates flow setup (Client → Exit)
    CreateFlow(exitID NodeID, dest Endpoint) (*Flow, error)

    // AcceptFlow handles incoming FlowSetup (Exit)
    AcceptFlow(setup *proto.FlowSetup) (*Flow, error)

    // SendChunk encrypts and sends chunk (E2E + hop AEAD)
    SendChunk(flowID FlowID, payload []byte) error

    // RecvChunk receives and decrypts chunk
    RecvChunk(chunk *proto.Chunk) (flowID FlowID, payload []byte, err error)

    // CloseFlow gracefully closes flow
    CloseFlow(flowID FlowID) error
}

// Module 1: single-path forwarding skeleton
// Module 2: multipath scheduling + full ACK/SACK + retransmission
```

### 2.8 Diagnostics API

```go
package diagnostics

import "encoding/json"

// Diagnostics provides debugging and introspection
type Diagnostics interface {
    // DumpState returns JSON snapshot (no secrets)
    DumpState() (json.RawMessage, error)

    // TraceRoute sends TTL-limited probes to exit (rate-limited)
    TraceRoute(exitID NodeID, maxHops int) (*TraceRouteResult, error)

    // EventStream subscribes to state change events
    EventStream() <-chan Event
}

type DumpStateSnapshot struct {
    NodeID       NodeID              `json:"node_id"`
    Role         string              `json:"role"`
    State        string              `json:"state"`
    Staleness    string              `json:"staleness"`
    Uptime       int64               `json:"uptime_seconds"`
    MaxEpoch     uint64              `json:"max_epoch"`
    LatestSUH    string              `json:"latest_suh_id"`
    Neighbors    []NeighborSnapshot  `json:"neighbors"`
    Paths        []PathSnapshot      `json:"paths"`
    ActiveFlows  int                 `json:"active_flows"`
}

type TraceRouteResult struct {
    Hops []TraceHop
}

type TraceHop struct {
    TTL      int
    NodeID   *NodeID
    RTT      time.Duration
    Timeout  bool
}

// Event types (published to EventStream)
type Event interface {
    EventType() string
    Timestamp() time.Time
}

type StateTransitionEvent struct {
    From      string
    To        string
    Timestamp time.Time
}

type NeighborUpEvent struct {
    NodeID    NodeID
    Endpoint  Endpoint
    Timestamp time.Time
}

type EpochAdvancedEvent struct {
    OldEpoch  uint64
    NewEpoch  uint64
    Timestamp time.Time
}
```

---

## 3. CONFIGURATION SPEC (YAML)

### Config Schema

```yaml
# /core/config/schema.yaml

# Role: client, relay, or exit
role: client

# Identity
identity:
  keystore_type: file  # file, keychain (macOS), credentialmanager (Windows)
  keystore_path: /etc/meshx/identity.key

# Admin
admin:
  keyset_path: /etc/meshx/admin_keyset.json
  bootstrap_bundle: /etc/meshx/bootstrap.cbor  # Admin-signed hints

# Network
network:
  listen_addrs:
    - quic://0.0.0.0:443
  advertise_addr: quic://192.0.2.1:443  # Public endpoint

# Bootstrap
bootstrap:
  seed_hints:
    - quic://seed1.example.com:443
    - quic://seed2.example.com:443
    - quic://seed3.example.com:443

# Staleness
staleness:
  fresh_threshold: 2h
  stale_threshold: 24h

# Membership
membership:
  degree_target: 20   # Client: 20, Relay/Exit: 40
  degree_max: 40      # Client: 40, Relay/Exit: 80
  dial_timeout: 10s
  dial_backoff_base: 5s
  dial_backoff_max: 5m
  dial_jitter: 0.3    # 30% jitter

# Budgets (rate limits)
budgets:
  dial_concurrency: 10
  dial_rate_per_sec: 5
  probe_concurrency: 20
  probe_rate_per_sec: 10
  gossip_send_rate_bytes_per_sec: 100000  # 100 KB/s per neighbor

# Gossip
gossip:
  fanout: 6
  p0_burst_duration: 30s
  queue_limit: 10000
  antientropy_interval: 60s

# Path Cache (Client only)
pathcache:
  top_paths_per_exit: 3
  probe_interval: 45s
  path_ttl: 5m

# Data Plane
dataplane:
  max_concurrent_flows: 100   # Client: 100, Relay: 0, Exit: 1000
  chunk_size: 1280            # bytes
  recv_buffer_size: 65536     # bytes

# Storage
storage:
  backend: bolt               # bolt or badger
  path: /var/lib/meshx/state.db
  gc_interval: 1h
  gc_retention_epochs: 1000   # Keep last 1000 epochs
  gc_retention_time: 168h     # 7 days

# Logging
logging:
  level: info                 # debug, info, warn, error
  format: json                # json or text
  output: /var/log/meshx.log

# Metrics
metrics:
  enabled: true
  listen_addr: :9090
  path: /metrics
```

### Per-Role Defaults

**Client** (`/core/config/defaults_client.go`):
```go
func DefaultClientConfig() *Config {
    return &Config{
        Role: RoleClient,
        Membership: MembershipConfig{
            DegreeTarget: 20,
            DegreeMax:    40,
        },
        Budgets: BudgetsConfig{
            DialConcurrency:  10,
            DialRatePerSec:   5,
            ProbeConcurrency: 20,
            ProbeRatePerSec:  10,
        },
        DataPlane: DataPlaneConfig{
            MaxConcurrentFlows: 100,
        },
    }
}
```

**Relay** (`/core/config/defaults_relay.go`):
```go
func DefaultRelayConfig() *Config {
    return &Config{
        Role: RoleRelay,
        Membership: MembershipConfig{
            DegreeTarget: 40,
            DegreeMax:    80,
        },
        Budgets: BudgetsConfig{
            DialConcurrency:  20,
            DialRatePerSec:   10,
            ProbeConcurrency: 40,
            ProbeRatePerSec:  20,
        },
        DataPlane: DataPlaneConfig{
            MaxConcurrentFlows: 0,  // Relays don't initiate flows
        },
    }
}
```

**Exit** (`/core/config/defaults_exit.go`):
```go
func DefaultExitConfig() *Config {
    return &Config{
        Role: RoleExit,
        Membership: MembershipConfig{
            DegreeTarget: 40,
            DegreeMax:    80,
        },
        Budgets: BudgetsConfig{
            DialConcurrency:  20,
            DialRatePerSec:   10,
            ProbeConcurrency: 40,
            ProbeRatePerSec:  20,
        },
        DataPlane: DataPlaneConfig{
            MaxConcurrentFlows: 1000,  // Exits accept many flows
        },
    }
}
```

---

## 4. PERSISTENCE + GC RULES

### What Gets Stored

| Data | Storage | Retention Policy | GC Strategy |
|------|---------|------------------|-------------|
| **Identity Private Key** | File or OS Keychain | Permanent | Never GC (user deletes manually) |
| **AdminState DB** | Bolt DB | Last 1000 epochs OR 7 days | Epoch-based GC (keep recent) |
| **Latest SUH** | Bolt DB | Always keep latest | Overwrite on new SUH |
| **NodeEntry Cache** | Bolt DB | While not revoked | Delete on revoke |
| **PathCache** | Bolt DB | 5 min TTL per path | TTL-based eviction |
| **Cached Seeds** | Bolt DB | LRU, max 100 | LRU eviction |
| **Replay Windows** | In-memory | Session lifetime + 1 min grace | Delete on session close |
| **Session State** | In-memory | Session lifetime | Delete on session close |

### Storage Interface

```go
package storage

// Storage is KV store abstraction
type Storage interface {
    // Get retrieves value by key
    Get(bucket, key []byte) ([]byte, error)

    // Set stores value by key
    Set(bucket, key, value []byte) error

    // Delete removes key
    Delete(bucket, key []byte) error

    // List returns all keys in bucket (for iteration)
    List(bucket []byte) ([][]byte, error)

    // Close closes storage
    Close() error
}

// BoltStorage implements Storage with Bolt DB
type BoltStorage struct {
    db *bolt.DB
}

// Buckets
const (
    BucketAdminUpdates  = "admin_updates"
    BucketNodes         = "nodes"
    BucketPathCache     = "path_cache"
    BucketSeeds         = "seeds"
)
```

### GC Implementation

```go
package storage

import "time"

// GC runs periodic garbage collection
type GC interface {
    // Start begins GC loop
    Start() error

    // Stop halts GC
    Stop()

    // RunNow triggers immediate GC
    RunNow() error
}

type GCImpl struct {
    storage  Storage
    interval time.Duration
    config   GCConfig
}

type GCConfig struct {
    RetentionEpochs int           // 1000
    RetentionTime   time.Duration // 168h (7 days)
}

func (gc *GCImpl) RunNow() error {
    // GC AdminUpdates: keep last RetentionEpochs
    maxEpoch := // read from state
    minEpoch := maxEpoch - gc.config.RetentionEpochs

    keys := gc.storage.List(BucketAdminUpdates)
    for _, key := range keys {
        epoch := parseEpochFromKey(key)
        if epoch < minEpoch {
            gc.storage.Delete(BucketAdminUpdates, key)
        }
    }

    // GC PathCache: TTL-based
    now := time.Now()
    keys = gc.storage.List(BucketPathCache)
    for _, key := range keys {
        var path Path
        // unmarshal path
        if path.TTL.Before(now) {
            gc.storage.Delete(BucketPathCache, key)
        }
    }

    return nil
}
```

---

## 5. LIFECYCLE STATE MACHINE

### States

```
INIT
  ↓
BOOTSTRAP (load identity, admin state, connect to seeds)
  ↓
DISCOVER (anti-entropy, gather hints, build candidate pool)
  ↓
CONNECT (dial candidates, establish neighbor sessions)
  ↓
STEADY (normal operation: gossip, probe, forward)
  ↓ (staleness detected)
STALE (reduce budgets, aggressive anti-entropy)
  ↓ (staleness worsens)
TOO_STALE (reject new neighbors/flows, keep existing)
  ↓ (graceful recovery via anti-entropy)
STEADY (resume normal operation)
  ↓ (admin revoke received)
REVOKED (close all sessions, stop accepting, wait for shutdown)
```

### State Transitions

```go
package runtime

type State int
const (
    STATE_INIT State = iota
    STATE_BOOTSTRAP
    STATE_DISCOVER
    STATE_CONNECT
    STATE_STEADY
    STATE_STALE
    STATE_TOO_STALE
    STATE_DEGRADED  // Alias for TOO_STALE
    STATE_REVOKED
)

type StateMachine struct {
    current     State
    lastTransition time.Time
    cooldowns   map[State]time.Duration
}

func (sm *StateMachine) CanTransition(to State) bool {
    // Hysteresis: require minimum time in current state
    cooldown := sm.cooldowns[sm.current]
    if time.Since(sm.lastTransition) < cooldown {
        return false
    }

    // Validate transition
    switch sm.current {
    case STATE_INIT:
        return to == STATE_BOOTSTRAP
    case STATE_BOOTSTRAP:
        return to == STATE_DISCOVER || to == STATE_REVOKED
    case STATE_DISCOVER:
        return to == STATE_CONNECT || to == STATE_BOOTSTRAP || to == STATE_REVOKED
    case STATE_CONNECT:
        return to == STATE_STEADY || to == STATE_DISCOVER || to == STATE_REVOKED
    case STATE_STEADY:
        return to == STATE_STALE || to == STATE_REVOKED
    case STATE_STALE:
        return to == STATE_STEADY || to == STATE_TOO_STALE || to == STATE_REVOKED
    case STATE_TOO_STALE:
        return to == STATE_STALE || to == STATE_STEADY || to == STATE_REVOKED
    case STATE_REVOKED:
        return false  // Terminal state
    }
    return false
}

func (sm *StateMachine) Transition(to State) error {
    if !sm.CanTransition(to) {
        return fmt.Errorf("invalid transition %s -> %s", sm.current, to)
    }
    sm.current = to
    sm.lastTransition = time.Now()
    return nil
}

// Cooldowns (prevent flapping)
var DefaultCooldowns = map[State]time.Duration{
    STATE_STEADY:     5 * time.Minute,   // Must be STEADY for 5min before STALE
    STATE_STALE:      30 * time.Minute,  // Must be STALE for 30min before TOO_STALE
    STATE_TOO_STALE:  10 * time.Minute,  // Must recover for 10min before STALE
}
```

---

## 6. ACCEPTANCE TESTS

### Unit Tests

```go
// /core/controlplane/validator_test.go
func TestAdminUpdate_SignatureVerification(t *testing.T)
func TestAdminUpdate_EpochMonotonicity(t *testing.T)
func TestAdminUpdate_RejectUnknownAdmin(t *testing.T)

// /core/controlplane/staleness_test.go
func TestStaleness_FreshToStaleTransition(t *testing.T)
func TestStaleness_StaleToTooStaleTransition(t *testing.T)
func TestStaleness_Hysteresis(t *testing.T)

// /core/membership/budgets_test.go
func TestTokenBucket_RateLimiting(t *testing.T)
func TestDialBudget_NoConcurrencyStorm(t *testing.T)
func TestDialBudget_BackoffAndJitter(t *testing.T)

// /core/membership/diversity_test.go
func TestDiversityScoring_DiminishingReturns(t *testing.T)
func TestCandidateSelection_RegionBalance(t *testing.T)

// /core/transport/handshake_test.go
func TestHandshake_Success(t *testing.T)
func TestHandshake_RejectUnauthorized(t *testing.T)
func TestHandshake_RejectRevoked(t *testing.T)
```

### Integration Tests

```go
// /test/integration/single_path_test.go
func TestIntegration_ClientToExitViaRelay(t *testing.T) {
    // Start 1 Exit + 1 Relay + 1 Client on localhost
    exit := startNode(t, RoleExit, ":10443")
    relay := startNode(t, RoleRelay, ":10444")
    client := startNode(t, RoleClient, ":10445")

    // Client discovers Exit via Relay
    waitForNeighbors(t, client, 1)
    waitForPaths(t, client, exit.NodeID, 1)

    // Client creates flow to Exit
    flow := client.CreateFlow(exit.NodeID, "example.com:80")

    // Send chunk
    payload := []byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n")
    client.SendChunk(flow.FlowID, payload)

    // Exit receives and decrypts
    recvFlow, recvPayload := exit.RecvChunk()
    assert.Equal(t, payload, recvPayload)
}

// /test/integration/unknown_peer_test.go
func TestIntegration_RejectUnknownPeer(t *testing.T) {
    relay := startNode(t, RoleRelay, ":10443")

    // Unauthorized client (no admin AddNode)
    badClient := startNodeWithoutAuth(t, RoleClient, ":10444")

    // Attempt handshake
    err := badClient.Dial(relay.Endpoint)

    // Should be rejected
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "unauthorized")
}

// /test/integration/staleness_test.go
func TestIntegration_StalenessDegradation(t *testing.T) {
    client := startNode(t, RoleClient, ":10443")

    // Freeze admin updates (simulate SUH age)
    client.FreezeAdminUpdates()

    // Wait for staleness transition
    time.Sleep(3 * time.Hour)  // Exceeds STALE threshold

    // Verify state is STALE
    status := client.Status()
    assert.Equal(t, "STALE", status.Staleness)

    // Verify budgets reduced
    assert.Less(t, status.DialBudget, 10)  // Normal is 10, STALE is 5

    // Verify NO shutdown
    assert.Equal(t, "STALE", status.State)  // Not REVOKED, not shutdown

    // Verify existing neighbors still alive
    assert.Greater(t, status.NeighborCount, 0)
}

// /test/integration/restart_test.go
func TestIntegration_WarmStartFromCache(t *testing.T) {
    // Start node, let it connect
    node := startNode(t, RoleClient, ":10443")
    waitForNeighbors(t, node, 5)

    // Record neighbor endpoints
    beforeEndpoints := node.Status().Neighbors

    // Shutdown
    node.Stop()

    // Restart
    node = startNode(t, RoleClient, ":10443")

    // Should reconnect to cached seeds quickly
    start := time.Now()
    waitForNeighbors(t, node, 1)
    duration := time.Since(start)

    // Warm start should be fast (<5s)
    assert.Less(t, duration, 5*time.Second)

    // Should prefer cached seeds
    afterEndpoints := node.Status().Neighbors
    assert.Contains(t, afterEndpoints, beforeEndpoints[0])
}

// /test/integration/no_retry_storm_test.go
func TestIntegration_NoRetryStormUnderPartition(t *testing.T) {
    client := startNode(t, RoleClient, ":10443")

    // Force partition (block all outbound dials)
    client.BlockAllDials()

    // Monitor dial attempts
    dialCounter := client.DialAttemptCounter()

    // Wait 1 minute
    time.Sleep(1 * time.Minute)

    // Verify dials remain within budget (max 5/sec = 300/min)
    assert.LessOrEqual(t, dialCounter.Count(), 300)

    // Verify exponential backoff (should be fewer than 300)
    assert.LessOrEqual(t, dialCounter.Count(), 150)  // Backoff reduces frequency
}
```

---

## 7. LOCAL DEV RUNBOOK

### Prerequisites

```bash
# Install Go 1.21+
go version

# Install Protobuf compiler
brew install protobuf  # macOS
apt install protobuf-compiler  # Linux

# Install Go protobuf plugin
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest

# Clone repo
git clone github.com/iRavenIO/MESHX
cd MESHX
```

### Generate Identity Keys

```bash
# Generate admin key (offline, secure machine)
go run ./cmd/admin-tool keygen --output /tmp/admin.key

# Generate node identities
go run ./cmd/meshx-keygen --output /tmp/exit_identity.key
go run ./cmd/meshx-keygen --output /tmp/relay_identity.key
go run ./cmd/meshx-keygen --output /tmp/client_identity.key
```

### Create Admin-Signed AddNode Updates

```bash
# Sign AddNode for Exit
go run ./cmd/admin-tool add-node \
  --admin-key /tmp/admin.key \
  --identity-pub $(cat /tmp/exit_identity.key.pub) \
  --role exit \
  --output /tmp/exit_addnode.cbor

# Sign AddNode for Relay
go run ./cmd/admin-tool add-node \
  --admin-key /tmp/admin.key \
  --identity-pub $(cat /tmp/relay_identity.key.pub) \
  --role relay \
  --output /tmp/relay_addnode.cbor

# Sign AddNode for Client
go run ./cmd/admin-tool add-node \
  --admin-key /tmp/admin.key \
  --identity-pub $(cat /tmp/client_identity.key.pub) \
  --role client \
  --output /tmp/client_addnode.cbor
```

### Create Bootstrap Bundle

```bash
# Create bootstrap bundle with seed hints
go run ./cmd/admin-tool create-bootstrap \
  --admin-key /tmp/admin.key \
  --seeds "quic://127.0.0.1:10444" \
  --output /tmp/bootstrap.cbor
```

### Start Nodes

**Terminal 1: Exit**
```bash
go run ./cmd/meshx-node \
  --role exit \
  --identity /tmp/exit_identity.key \
  --addnode /tmp/exit_addnode.cbor \
  --bootstrap /tmp/bootstrap.cbor \
  --listen quic://127.0.0.1:10443 \
  --admin-keyset /tmp/admin_keyset.json
```

**Terminal 2: Relay**
```bash
go run ./cmd/meshx-node \
  --role relay \
  --identity /tmp/relay_identity.key \
  --addnode /tmp/relay_addnode.cbor \
  --bootstrap /tmp/bootstrap.cbor \
  --listen quic://127.0.0.1:10444 \
  --admin-keyset /tmp/admin_keyset.json
```

**Terminal 3: Client**
```bash
go run ./cmd/meshx-node \
  --role client \
  --identity /tmp/client_identity.key \
  --addnode /tmp/client_addnode.cbor \
  --bootstrap /tmp/bootstrap.cbor \
  --listen quic://127.0.0.1:10445 \
  --admin-keyset /tmp/admin_keyset.json
```

### Verify Connectivity

```bash
# Dump Client state
curl http://127.0.0.1:10445/diagnostics/dump | jq

# Expected output:
{
  "node_id": "...",
  "role": "client",
  "state": "STEADY",
  "staleness": "FRESH",
  "neighbors": [
    {
      "node_id": "...",  // Relay
      "endpoint": "quic://127.0.0.1:10444",
      "state": "UP"
    }
  ],
  "paths": [
    {
      "exit_id": "...",
      "hops": ["<relay_node_id>", "<exit_node_id>"],
      "rtt": "5ms"
    }
  ]
}
```

### Test Flow

```bash
# Client creates flow to Exit
curl -X POST http://127.0.0.1:10445/api/flows \
  -d '{
    "exit_id": "<exit_node_id>",
    "destination": "example.com:80"
  }'

# Send data
curl -X POST http://127.0.0.1:10445/api/flows/<flow_id>/send \
  -d "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"

# Check Exit logs
# Should see decrypted HTTP request
```

### Run Tests

```bash
# Unit tests
go test ./core/...

# Integration tests
go test -v ./test/integration/...

# Specific test
go test -v -run TestIntegration_ClientToExitViaRelay ./test/integration/
```

---

## 8. PROTOBUF DEFINITIONS (EXAMPLE)

### core/proto/admin.proto

```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

message AdminUpdate {
  uint32 proto = 1;         // 0x0001 for Gen 1
  uint32 type = 2;          // AddNode, RevokeNode, etc.
  uint64 epoch = 3;         // Monotonic counter
  int64 not_before = 4;     // Unix timestamp
  int64 not_after = 5;      // Unix timestamp
  bytes payload = 6;        // Type-specific data
  bytes signature = 7;      // Ed25519 signature
}

message AdminBatch {
  bytes batch_id = 1;       // Unique SUH ID
  uint64 epoch_min = 2;     // Min epoch in batch
  uint64 epoch_max = 3;     // Max epoch in batch
  bytes merkle_root = 4;    // Merkle root of updates
  int64 timestamp = 5;      // Unix timestamp
  bytes signature = 6;      // Admin signature
}

message AddNodePayload {
  bytes node_id = 1;              // 32 bytes
  bytes identity_pub_key = 2;     // Ed25519 public key
  NodeRole role = 3;
  string policy_profile = 4;
}

message RevokeNodePayload {
  bytes node_id = 1;
  string reason = 2;
}

enum NodeRole {
  NODE_ROLE_UNSPECIFIED = 0;
  NODE_ROLE_CLIENT = 1;
  NODE_ROLE_RELAY = 2;
  NODE_ROLE_EXIT = 3;
}
```

### core/proto/session.proto

```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

message Hello {
  uint32 proto = 1;
  bytes node_id = 2;              // 32 bytes
  bytes identity_pub_key = 3;     // Ed25519 public key
  NodeRole role = 4;
  repeated uint32 supported_versions = 5;
  bytes nonce = 6;                // 24 bytes
  bytes signature = 7;            // Ed25519 signature
}

message NoiseHandshake {
  bytes payload = 1;              // Noise message payload
}
```

### core/proto/gossip.proto

```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

message CPDigest {
  uint64 max_epoch = 1;
  uint64 max_policy_epoch = 2;
  bytes latest_suh_hash = 3;
  repeated bytes merkle_frontier = 4;
}

message CPGetRange {
  uint64 epoch_from = 1;
  uint64 epoch_to = 2;
}

message CPRangeResp {
  repeated AdminUpdate updates = 1;
  repeated MerkleProof merkle_proofs = 2;
}

message MerkleProof {
  uint64 epoch = 1;
  repeated bytes hashes = 2;
}

message Claim {
  uint32 proto = 1;
  ClaimType type = 2;
  bytes issuer = 3;             // NodeID
  int64 timestamp = 4;
  int64 ttl = 5;
  bytes body = 6;               // Type-specific data
  bytes signature = 7;
}

enum ClaimType {
  CLAIM_TYPE_UNSPECIFIED = 0;
  CLAIM_TYPE_ENDPOINT = 1;
  CLAIM_TYPE_CAPACITY = 2;
  CLAIM_TYPE_NEIGHBOR_HINT = 3;
}
```

---

## 9. IMPLEMENTATION PRIORITY ORDER

### Phase 1: Foundation (Weeks 1-2)
- [ ] `/core/proto` definitions (all .proto files)
- [ ] `/core/identity` (Ed25519, NodeID, KeyStore interface + file impl)
- [ ] `/core/crypto` (Noise handshake, AEAD wrappers)
- [ ] `/core/config` (YAML loading, validation, defaults)
- [ ] `/core/storage` (Storage interface, BoltStorage impl)

### Phase 2: Control Plane (Weeks 3-4)
- [ ] `/core/controlplane/state.go` (AdminState storage)
- [ ] `/core/controlplane/validator.go` (signature verification, epoch)
- [ ] `/core/controlplane/staleness.go` (staleness computation)
- [ ] `/core/controlplane/antientropy.go` (CPDigest reconciliation)
- [ ] Unit tests for control plane

### Phase 3: Transport & Membership (Weeks 5-6)
- [ ] `/core/transport/quic.go` (QUIC wrapper)
- [ ] `/core/transport/handshake.go` (Noise handshake over control stream)
- [ ] `/core/membership/neighbor.go` (Neighbor state)
- [ ] `/core/membership/manager.go` (degree management)
- [ ] `/core/membership/budgets.go` (token buckets, DoS controls)
- [ ] Integration test: handshake success/rejection

### Phase 4: Gossip & Anti-Entropy (Week 7)
- [ ] `/core/gossip/protocol.go` (P0/P1/P2 queues)
- [ ] `/core/gossip/fanout.go` (fanout scheduler)
- [ ] `/core/gossip/claims.go` (claim validation)
- [ ] Integration test: anti-entropy reconciliation

### Phase 5: Data Plane Skeleton (Week 8)
- [ ] `/core/dataplane/flow.go` (Flow state, FlowSetup)
- [ ] `/core/dataplane/chunk.go` (chunk encryption, hop AEAD)
- [ ] `/core/dataplane/skeleton.go` (single-path send/recv)
- [ ] Integration test: Client → Exit via Relay

### Phase 6: Runtime & Lifecycle (Week 9)
- [ ] `/core/runtime/engine.go` (main FSM coordinator)
- [ ] `/core/runtime/state_machine.go` (state transitions)
- [ ] `/core/runtime/degradation.go` (staleness degradation policy)
- [ ] Integration test: staleness degradation (no shutdown)

### Phase 7: Diagnostics & API (Week 10)
- [ ] `/core/diagnostics/dump.go` (DumpState)
- [ ] `/core/diagnostics/events.go` (event stream)
- [ ] `/core/api/engine.go` (public API)
- [ ] Integration test: warm restart from cache

### Phase 8: Testing & Documentation (Week 11-12)
- [ ] All acceptance tests (unit + integration)
- [ ] CI/CD integration
- [ ] Local dev runbook finalization
- [ ] `/cmd/meshx-node` thin binary
- [ ] Performance profiling (warm-start <1s)

---

## 10. SUCCESS CRITERIA (MODULE 1)

**Module 1 is COMPLETE when**:

1. ✅ **Core compiles and runs** in all 3 role modes (client/relay/exit)
2. ✅ **All unit tests pass** (100+ tests, >80% coverage)
3. ✅ **Integration tests pass**:
   - Client → Exit via Relay (single-path flow)
   - Handshake rejects unauthorized/revoked peers
   - Staleness degradation (no shutdown, existing sessions alive)
   - Warm restart (<5s, uses cached seeds/paths)
   - No retry storm under partition (dial attempts within budget)
4. ✅ **Hard constraints enforced**:
   - Never self-revoke
   - Bounded resources (no unbounded queues/goroutines)
   - No CP endpoints (100% neighbor-only gossip)
   - Token buckets prevent storms
5. ✅ **API stable**:
   - Start/Stop
   - Status (uptime, neighbors, staleness, flows)
   - DumpState (JSON, no secrets)
   - EventStream (state transitions, neighbor events)
6. ✅ **Persistence working**:
   - Identity keys stored (file-based)
   - AdminState survives restart
   - PathCache survives restart
   - GC runs without leaks
7. ✅ **Local dev runbook validated**:
   - Generate keys, sign AddNode, start 3 nodes, verify connectivity
   - DumpState shows expected state
   - Flow succeeds Client → Exit

---

## 11. NEXT STEPS (AFTER MODULE 1)

**Module 2: Multipath & Retransmission**
- Full ACK/SACK implementation
- Multipath scheduler (delay-aware, reorder minimization)
- BBR-like congestion control
- Loss recovery (fast retransmit, RTO)

**Module 3: Platform Wrappers**
- iOS app (Swift UI, Network Extension)
- Android app (Kotlin, VPN Service)
- macOS app (SwiftUI, native keychain)
- Windows app (C#, Credential Manager)
- Linux systemd services (Relay/Exit)

**Module 4: Admin Portal**
- Web portal (request intake)
- macOS TUI (review/signing with YubiKey)
- AddNode request workflow
- Revocation workflow

**Module 5: Production Hardening**
- Prometheus metrics
- Grafana dashboards
- Alerting rules
- Operator runbook
- Phase Z deployment automation

---

**END OF MODULE 1 IMPLEMENTATION PLAN**

This specification is implementation-ready. All subsystems are defined with Go-style interfaces, concurrency model is explicit, persistence is bounded, and tests are concrete.

**Proceed with Phase 1 implementation (Foundation).**
