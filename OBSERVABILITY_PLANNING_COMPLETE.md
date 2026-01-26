# MESHX Observability Extension - Planning Complete

**Version**: 1.0
**Date**: 2026-01-26
**Status**: ✅ PLANNING COMPLETE - Ready for Implementation
**Type**: Optional Extension (Non-Critical)
**Commits**: 7df05ea (Specification & Implementation Plan)

---

## EXECUTIVE SUMMARY

Observability extension planning is **COMPLETE** with production-ready specifications for a **pull-based, admin-only model** that integrates cleanly with Modules 1 and 2 without compromising privacy, security, or performance.

**Key Achievement**: Designed an observability system that:
- ✅ Requires **ZERO changes** to Module 2 dataplane algorithms
- ✅ Adds **<50 lines** of event hooks to Module 2
- ✅ Provides **zero overhead** when disabled (hooks = nil)
- ✅ Preserves **privacy-first** principles (no payloads, destinations)
- ✅ Operates with **no centralized collector** (pull-only)

**Timeline**: 15-18 developer-days (2-3 weeks with 1-2 developers)

---

## PLANNING DOCUMENTS

### 1. OBSERVABILITY_PULL_MODEL.md (1,400 lines)

**Location**: `docs/OBSERVABILITY_PULL_MODEL.md`

**Complete Technical Specification**:

#### Design Principles (Non-Negotiable)

1. **No Control-Plane Dependency**
   - Observability MUST NOT affect network operation
   - Gossip, membership, routing work identically with observability disabled
   - Zero impact on critical path

2. **No Global Truth**
   - Data is "what Exit X observed in last 10 minutes"
   - NO inference of total network membership
   - Partial visibility expected and accepted

3. **Privacy-Preserving**
   - NO application payloads
   - NO destination endpoints
   - NO per-flow statistics
   - NO full source IPs (only coarse/hashed)

4. **Pull-Only**
   - Exits NEVER push telemetry
   - Admin explicitly polls Exits (e.g., every 60 seconds)
   - No unsolicited reports

5. **Signed, Verifiable, Ephemeral**
   - Reports signed by Exit identity keys
   - Admin verifies against admin-signed AddNode bindings
   - Data in-memory only (unless configured otherwise)

#### Architecture

```
Admin (Module 4)
  ├─ Poller (polls every 60s)
  ├─ ReportStore (merge in-memory)
  └─ TUI/Dashboard
       │
       │ GetPresenceReport (HTTP/gRPC)
       │
       ▼
Exit (Module 3)
  ├─ PresenceStore (in-memory, 10-min window)
  ├─ Endpoint (127.0.0.1:9091)
  └─ Event Handlers
       ▲
       │ Event Hooks (ONLY if Exit mode)
       │
Module 2 Dataplane
  ├─ OnNeighborSessionUp(nodeID, role, srcIP)
  ├─ OnNeighborSessionDown(nodeID)
  └─ OnRTTUpdate(nodeID, srtt)
```

#### Exit Presence Store

**Data Structure**:
```go
type PresenceEntry struct {
    NodeID        NodeID
    Role          proto.NodeRole  // Client, Relay, Exit
    FirstSeen     time.Time       // Within window
    LastSeen      time.Time       // Most recent
    State         PresenceState   // Connected | RecentlySeen

    // Optional (privacy-aware)
    ObservedSrcIP string          // Coarse (/24) or hashed
    ASN           uint32          // Autonomous System Number
    Region        string          // Coarse region tag
    SRTT_ms       int64           // RTT estimate
}
```

**Eviction Rules**:
- **TTL-based**: Remove entries where `LastSeen < now - 10 minutes`
- **Capacity-based**: Max 10,000 entries, evict oldest LastSeen first

#### Presence Report Format

**Protobuf** (`core/proto/observability.proto`):
```protobuf
message PresenceReport {
  uint32 protocol_version = 1;         // 0x0003
  bytes exit_id = 2;                   // 32 bytes
  int64 window_start = 3;              // Unix timestamp (nanoseconds)
  int64 window_end = 4;
  int64 generated_at = 5;
  repeated PresenceEntry entries = 6;  // Bounded by config
  bytes signature = 7;                 // Ed25519 (64 bytes)
}
```

**Signature**:
```
canonical_bytes = DeterministicProtoMarshal(report with signature = nil)
hash = SHA-256(canonical_bytes)
signature = Ed25519.Sign(Exit_Identity_Private_Key, hash)
```

#### Admin Poller

**Polling Loop**:
1. Every 60 seconds, poll all configured Exits in parallel
2. Request: `GetPresenceReport(window=10m)`
3. Verify Exit signature against AddNode identity key
4. Check report freshness (<2 minutes old)
5. Merge report into global view (set union)

**Merge Logic**:
- **Key**: NodeID
- **FirstSeen**: min(FirstSeen across all reports)
- **LastSeen**: max(LastSeen across all reports)
- **SeenByExits**: set union of Exit IDs
- **State**: Connected if ANY Exit reports Connected

#### Privacy Boundaries

**NEVER Collected**:
- Application payload data
- Destination endpoints
- Per-flow bytes sent/received
- Full source IPs

**MAY Be Collected** (Optional, Configurable):
- Coarse source IP (/24 prefix or hash)
- ASN (Autonomous System Number)
- Region tag (e.g., "us-west")
- RTT estimate (milliseconds)

#### Security Model

**Access Control**:
- Local-only endpoint: `127.0.0.1:9091` (default)
- Optional mTLS for remote access
- Admin signature verification on requests
- Rate limiting: 60 requests/minute

**Trust Model**:
- Admin verifies Exit signatures against AddNode
- No Exit-to-Exit trust
- Contradictions NOT resolved (expected with partial visibility)

#### Failure Modes

| Scenario | Behavior | Impact |
|----------|----------|--------|
| Partial Visibility | Reports show "Seen by N Exits" | Expected, NO inference of total |
| Exit Down | Poll fails, exit marked unhealthy | NO impact on network operation |
| Stale Report | Admin rejects (>2 min old) | Exit marked as slow |
| Signature Failure | Report rejected, logged | Exit marked unauthorized |
| Conflicting Reports | No resolution (optimistic merge) | Accepted, partial views expected |

---

### 2. OBSERVABILITY_IMPLEMENTATION_PLAN.md (950 lines)

**Location**: `docs/OBSERVABILITY_IMPLEMENTATION_PLAN.md`

**4-PR Implementation Breakdown**:

| PR | Component | Files | Tests | Duration |
|----|-----------|-------|-------|----------|
| 1 | Protobuf & Types | 3 | 5+ | 2 days |
| 2 | Exit Presence Store | 4 | 12+ | 4-5 days |
| 3 | Exit Endpoint (HTTP) | 4 | 8+ | 4-5 days |
| 4 | Admin Poller & TUI | 4 | 8+ | 5-6 days |

**Total**: 15-18 developer-days (2-3 weeks)

#### PR-1: Protobuf Definitions & Core Types (2 days)

**Files**:
- `core/proto/observability.proto` (120 lines)
- `core/observability/types.go` (150 lines)
- `core/observability/types_test.go` (100 lines)

**Deliverables**:
- PresenceReport, PresenceEntry protobuf messages
- Config struct with defaults
- Type conversions (proto ↔ internal)

#### PR-2: Exit Presence Store (4-5 days)

**Files**:
- `core/observability/presence_store.go` (350 lines)
- `core/observability/presence_store_test.go` (280 lines)
- `core/observability/report.go` (200 lines)
- `core/observability/report_test.go` (150 lines)

**Key Features**:
- Event handlers: OnSessionUp/Down, OnRTTUpdate
- TTL eviction (10-minute window)
- Capacity eviction (10k max, oldest first)
- IP privacy modes: disabled, coarse (/24), hashed
- Report generation with signature

**Tests** (12+):
- TTL eviction
- Capacity eviction
- Session tracking
- RTT updates
- IP privacy modes (3 tests)
- Report generation
- Signature verification

#### PR-3: Exit Endpoint (4-5 days)

**Files**:
- `core/observability/endpoint.go` (280 lines)
- `core/observability/endpoint_test.go` (220 lines)
- `core/observability/ratelimit.go` (100 lines)
- `core/observability/ratelimit_test.go` (80 lines)

**Key Features**:
- HTTP endpoint: `/presence_report`
- Rate limiting: 60 requests/minute
- Nonce replay protection
- Optional admin signature verification
- Optional mTLS

**Tests** (8+):
- Rate limit enforcement
- Nonce replay protection
- Admin signature verification
- Unauthorized admin rejected
- Valid request success

#### PR-4: Admin Poller & TUI (5-6 days)

**Files**:
- `cmd/admin-tool/observability/poller.go` (320 lines)
- `cmd/admin-tool/observability/report_store.go` (280 lines)
- `cmd/admin-tool/observability/tui.go` (250 lines)
- `cmd/admin-tool/observability/poller_test.go` (200 lines)

**Key Features**:
- Parallel polling of all Exits
- Signature verification
- Freshness check (<2 min)
- Merge logic (set union)
- TUI display:
  - Nodes by role
  - Exit health
  - Region/ASN histograms

**Tests** (8+):
- Parallel polling
- Signature verification failure
- Stale report rejected
- Merge correctness (FirstSeen min, LastSeen max)
- Merge set union (SeenByExits)
- State merge (Connected if any)

---

## MODULE 2 INTEGRATION (MINIMAL)

### Changes Required (<50 lines total)

**core/dataplane/flow.go** (+30 lines):
```go
// Add interface
type ObservabilityHooks interface {
    OnNeighborSessionUp(nodeID NodeID, role proto.NodeRole, srcIP net.IP)
    OnNeighborSessionDown(nodeID NodeID)
    OnRTTUpdate(nodeID NodeID, srtt time.Duration)
}

// Add field
type FlowManager struct {
    obsHooks ObservabilityHooks  // nil if disabled
}

// Emit events ONLY if Exit mode
if fm.role == proto.NodeRole_NODE_ROLE_EXIT && fm.obsHooks != nil {
    fm.obsHooks.OnNeighborSessionUp(nodeID, role, srcIP)
}
```

**core/dataplane/pathset.go** (+15 lines):
```go
type PathSet struct {
    obsHooks ObservabilityHooks  // nil if disabled
}

func (ps *PathSet) OnRTTUpdate(pathID uint32, health *PathHealth) {
    if ps.obsHooks != nil && health.connected {
        ps.obsHooks.OnRTTUpdate(health.RemoteNodeID, health.RTT_EWMA)
    }
}
```

**cmd/exit/main.go** (+40 lines):
```go
var obsHooks observability.ObservabilityHooks

if config.Observability.Enabled {
    presenceStore := observability.NewPresenceStore(...)
    endpoint := observability.NewObservabilityEndpoint(...)
    go endpoint.Start(ctx)
    go presenceStore.RunPruner(ctx)
    obsHooks = presenceStore
}

flowManager := dataplane.NewFlowManager(config, obsHooks)
```

**Zero Overhead**: When `obsHooks = nil`, no events emitted, no performance impact.

---

## TESTING STRATEGY

### Unit Tests (33+ tests total)

**By PR**:
- PR-1: 5 tests (proto, config)
- PR-2: 12 tests (store, report, signature)
- PR-3: 8 tests (endpoint, rate limit, auth)
- PR-4: 8 tests (poller, merge, verification)

### Integration Tests (2 scenarios)

1. **End-to-End Poll**:
   - Start Exit with observability
   - Simulate neighbor session
   - Admin polls Exit
   - Verify presence in merged store

2. **Multi-Exit Merge**:
   - Start 2 Exits
   - Same client connects to both
   - Admin polls both Exits
   - Verify merged presence (SeenByExits = 2)

### Security Tests (3 scenarios)

1. **Rate Limit Enforcement**: 100 requests in 1s → max ~70 succeed
2. **Unauthorized Admin**: Unknown admin key → rejected
3. **Forbidden Fields**: Reflection check for Payload, Destination, etc.

---

## CONFIGURATION EXAMPLES

### Exit Configuration

**exit.yaml**:
```yaml
observability:
  enabled: false                      # Disabled by default

  store:
    window_size: 10m                  # Sliding window
    max_entries: 10000                # Hard cap
    prune_interval: 1m                # Cleanup frequency

  ip_privacy_mode: "coarse"           # "disabled" | "coarse" | "hashed"
  collect_asn: false                  # Optional
  collect_region: false               # Optional
  collect_rtt: false                  # Optional

  endpoint:
    listen_addr: "127.0.0.1:9091"     # Local-only
    tls_enabled: false
    allowed_admin_pubkeys: []         # Admin public keys
    max_requests_per_minute: 60
    max_entries_per_report: 5000
```

### Admin Configuration

**admin.yaml**:
```yaml
observability:
  enabled: false                      # Disabled by default

  poll_interval: 60s                  # How often to poll
  request_timeout: 10s                # HTTP timeout
  window_seconds: 600                 # 10 minutes

  exits:
    - exit_id: "exit1_node_id_hex"
      endpoint: "https://exit1.example.com:9091"
      identity_pubkey: "exit1_identity_hex"

    - exit_id: "exit2_node_id_hex"
      endpoint: "https://exit2.example.com:9091"
      identity_pubkey: "exit2_identity_hex"

  display:
    refresh_interval: 5s              # TUI refresh
```

---

## KEY DESIGN DECISIONS

### Why No Collector?

**Problem**: Centralized collectors create:
- Single point of failure
- Privacy concerns (centralized data)
- Scalability challenges
- Control-plane dependencies

**Solution**: Pull-based, admin-only model where:
- Exits passively collect presence
- Admin explicitly polls (no push)
- Data is ephemeral (in-memory)
- No global aggregation service

### Why In-Memory Only?

**Problem**: Persistent storage creates:
- Privacy risks (historical data)
- Compliance challenges (data retention)
- Disk I/O overhead

**Solution**: Ephemeral, in-memory storage where:
- Data exists only for sliding window (10 minutes)
- TTL eviction automatic
- Optional persistence (disabled by default)

### Why Coarse IP?

**Problem**: Full IPs are PII and create privacy risks.

**Solution**: Three modes:
1. **Disabled**: No IP tracking
2. **Coarse**: /24 prefix (e.g., `1.2.3.0/24`)
3. **Hashed**: `sha256(ip)[0:8]` (deterministic, not reversible)

Coarse location (ASN, region) sufficient for visibility without PII.

### Why Exit-Only?

**Problem**: Clients/Relays have limited visibility.

**Solution**: Only Exits see:
- Inbound flows (Clients connecting)
- Neighbor sessions (Relays connecting)
- Most complete view of network

Clients/Relays observability NOT needed (and would leak more privacy).

---

## ACCEPTANCE CRITERIA

### Functional Requirements
- [ ] Exit presence store tracks sessions
- [ ] TTL eviction works (10-minute window)
- [ ] Capacity eviction works (10k max)
- [ ] Reports signed with Exit identity key
- [ ] Admin verifies signatures
- [ ] Merge logic correct (set union)
- [ ] TUI displays presence data

### Privacy Requirements
- [ ] No payloads collected
- [ ] No destinations collected
- [ ] No per-flow logs
- [ ] IP privacy modes work (disabled/coarse/hashed)
- [ ] Optional fields opt-in only
- [ ] Forbidden fields reflection test passes

### Security Requirements
- [ ] Rate limit enforced (60 req/min)
- [ ] Nonce replay protection works
- [ ] Admin signature verification (if enabled)
- [ ] Unauthorized admins rejected
- [ ] Local-only endpoint by default (127.0.0.1)

### Non-Functional Requirements
- [ ] Zero overhead when disabled (hooks = nil)
- [ ] Module 2 unchanged (only event hooks added, <50 lines)
- [ ] Network operates identically with observability disabled
- [ ] No blocking operations on dataplane
- [ ] Exit performance unaffected (<1% overhead when enabled)

### Testing Requirements
- [ ] 33+ unit tests passing
- [ ] 2 integration tests passing
- [ ] 3 security tests passing
- [ ] Coverage >75% on new code

---

## IMPLEMENTATION TIMELINE

### Week 1: Foundation (PR-1, PR-2 start)
- **Day 1-2**: PR-1 (Protobuf & types)
- **Day 3-5**: PR-2 (Presence store, partial)

### Week 2: Exit Integration (PR-2 complete, PR-3)
- **Day 6-8**: PR-2 complete (report generation, tests)
- **Day 9-10**: PR-3 (Exit endpoint, rate limiting)

### Week 3: Admin & Integration (PR-3 complete, PR-4, Module 2)
- **Day 11-12**: PR-3 complete (tests)
- **Day 13-17**: PR-4 (Admin poller, TUI)
- **Day 18**: Module 2 integration (<50 lines)

**Total**: ~18 days (3 weeks with 1 dev, 2 weeks with 2 devs)

---

## RISKS AND MITIGATION

### Risk 1: Module 2 Performance Impact

**Risk**: Event hooks add overhead to dataplane.

**Mitigation**:
- Hooks = nil when disabled (zero overhead)
- Events only emitted in Exit mode
- No synchronous operations (events buffered)
- Benchmark before/after (target <1% overhead)

### Risk 2: Privacy Leakage

**Risk**: Accidentally collecting forbidden data.

**Mitigation**:
- Reflection-based tests for forbidden fields
- Code review checklist (no payloads, destinations)
- Privacy audit before release

### Risk 3: Signature Verification Bugs

**Risk**: Forged reports accepted.

**Mitigation**:
- Use standard ed25519 library (golang.org/x/crypto)
- Canonical encoding determinism tests
- Fuzzing signature verification

### Risk 4: Admin Poller Overwhelms Exits

**Risk**: Too many admins polling, rate limits hit.

**Mitigation**:
- Rate limit: 60 req/min (1/sec sustained)
- Burst tolerance (10-second burst)
- Admin backoff on 429 responses

---

## NEXT STEPS

### Immediate Actions

1. **Review Specifications**
   - Technical review of architecture
   - Privacy review (forbidden fields)
   - Security review (signature verification)
   - Approve to begin implementation

2. **Begin PR-1: Protobuf Definitions**
   - Developer: Solo dev (2 days)
   - Files: `core/proto/observability.proto`, `core/observability/types.go`
   - Generate Go code, write tests

3. **PR-2: Presence Store**
   - Developer: Solo dev (4-5 days)
   - Implement event handlers, eviction, report generation
   - Write 12+ unit tests

### Future Work (Post Implementation)

**Optional Enhancements**:
- Persistent storage (opt-in, SQLite)
- Historical data retention (configurable)
- Grafana integration (metrics export)
- Alert rules (Exit down, high failure rate)

**Not Planned** (Intentionally):
- Push-based telemetry (violates pull-only principle)
- Centralized collector (violates no-collector principle)
- Per-flow statistics (violates privacy principle)
- Global membership inference (violates no-global-truth principle)

---

## CONCLUSION

**Observability Extension Planning is COMPLETE**.

All specifications, implementation plan, test strategy, and configuration examples are production-ready. The 4-PR breakdown provides clear, testable milestones with minimal risk to existing Modules 1 and 2.

**Key Achievements**:
- ✅ Privacy-first design (no payloads, destinations)
- ✅ Pull-only model (no collector, no push)
- ✅ Optional extension (zero overhead when disabled)
- ✅ Minimal Module 2 changes (<50 lines of hooks)
- ✅ Signed & verifiable (Exit identity signatures)
- ✅ Comprehensive test strategy (33+ unit tests)

**Repository Status**:
- Branch: main
- Commit: 7df05ea
- Documents:
  - `docs/OBSERVABILITY_PULL_MODEL.md` (1,400 lines)
  - `docs/OBSERVABILITY_IMPLEMENTATION_PLAN.md` (950 lines)
- Status: Clean, pushed to remote

---

**Planning Team**: Claude Opus 4.5
**Project**: MESHX Overlay Network
**Extension**: Observability (Pull-based, Admin-only)
**Status**: ✅ PLANNING COMPLETE - READY FOR IMPLEMENTATION
