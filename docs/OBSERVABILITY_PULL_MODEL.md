# MESHX Observability - Pull-based, Admin-only Model

**Version**: 1.0
**Date**: 2026-01-26
**Status**: SPECIFICATION - Implementation Ready
**Dependencies**: Module 1 (Runtime), Module 2 (Dataplane Hooks)

---

## TABLE OF CONTENTS

1. [Overview](#overview)
2. [Design Principles](#design-principles)
3. [Trust Model](#trust-model)
4. [Architecture](#architecture)
5. [Exit Presence Store](#exit-presence-store)
6. [Presence Report Format](#presence-report-format)
7. [Admin Poller](#admin-poller)
8. [Privacy Boundaries](#privacy-boundaries)
9. [Security Model](#security-model)
10. [Failure Modes](#failure-modes)
11. [Configuration](#configuration)
12. [Implementation Guide](#implementation-guide)
13. [Testing Strategy](#testing-strategy)
14. [Troubleshooting](#troubleshooting)

---

## OVERVIEW

### Why No Collector?

MESHX uses a **pull-based, admin-only observability model** instead of a centralized collector/indexer for several critical reasons:

1. **No Single Point of Failure**: Centralized collectors create availability dependencies
2. **No Control Plane Dependency**: Observability must not affect network operation
3. **Privacy-Preserving**: No payload data, destinations, or per-flow logs leave Exit nodes
4. **Ephemeral by Design**: Data exists only in-memory unless explicitly persisted
5. **Trust Minimization**: Admins verify Exit signatures against admin-signed AddNode bindings

### What This Is NOT

- ❌ NOT a metrics aggregator (no Prometheus-style scraping)
- ❌ NOT a log collector (no centralized logging)
- ❌ NOT a tracing system (no distributed traces)
- ❌ NOT a monitoring alerting system
- ❌ NOT a source of global network truth

### What This IS

- ✅ Exit-local presence tracking (who connected in last 10 minutes)
- ✅ Admin-initiated polling (pull-only, no push)
- ✅ Signed, verifiable reports (Exit identity signatures)
- ✅ Privacy-first (no payloads, no destinations)
- ✅ Optional feature (system works identically without it)

---

## DESIGN PRINCIPLES

### 1. No Control-Plane Dependency

**Requirement**: Observability MUST NOT affect network operation.

- Gossip, membership, and routing work identically with observability disabled
- If observability is broken, network continues normally
- No admin updates or CP messages related to observability

**Implementation**:
- Observability is a separate, optional subsystem
- Feature flag: `observability.enabled = false` (default)
- Zero overhead when disabled (no hooks executed)

### 2. No Global Truth

**Requirement**: Data is "what Exit X observed in the last 10 minutes", nothing more.

- Exits have incomplete visibility (only see neighbors + flows to them)
- Admin merge is "set union" across multiple Exits
- NO inference of total network membership
- NO guarantees of completeness

**Implementation**:
- Reports clearly labeled: "Observed by Exit X in [window_start, window_end]"
- Admin UI shows: "Seen by N Exits" (not "Total in network")
- No extrapolation or estimation

### 3. Privacy-Preserving

**Requirement**: No payloads, no destinations, no per-flow logs.

**Never Collected**:
- Application payload data
- Destination endpoints (e.g., `example.com:443`)
- Per-flow statistics (bytes sent/received per flow)
- Full source IPs (only coarse location or hashed)

**Collected (Presence Only)**:
- NodeID (public key hash)
- Role (Client/Relay/Exit)
- FirstSeen, LastSeen timestamps (within window)
- State (Connected vs RecentlySeen)
- Optional: Coarse location (ASN, region), RTT estimate

### 4. Pull-Only

**Requirement**: Exits NEVER push telemetry.

- Exits passively collect presence from neighbor sessions
- Admin explicitly polls Exits (e.g., every 60 seconds)
- No unsolicited reports, no automatic uploads

**Implementation**:
- Exit exposes local-only endpoint (e.g., `127.0.0.1:9091`)
- Admin initiates HTTP/gRPC request: `GetPresenceReport(window=10m)`
- No background workers, no scheduled pushes

### 5. Signed, Verifiable, Ephemeral

**Requirement**: Reports are signed by Exit identity keys.

- Exit signs report with Ed25519 identity key
- Admin verifies signature against admin-signed AddNode binding
- Reports are ephemeral (in-memory only, unless configured otherwise)

**Implementation**:
- Report includes: `signature = Ed25519(ExitIdentityPriv, H(canonical_report))`
- Admin checks: Exit identity key matches AddNode for this NodeID
- Data is kept in-memory, optionally written to disk if configured

---

## TRUST MODEL

### Exit Identity Binding

**Setup** (from Module 1):
1. Admin signs AddNode update for Exit with NodeID and identity public key
2. Gossip disseminates AddNode to all nodes
3. Admin stores Exit identity public key

**Verification**:
```
On receiving PresenceReport from Exit:
  1. Extract exit_id from report
  2. Lookup Exit identity public key from AddNode
  3. Verify: Ed25519.Verify(identity_pub, report_bytes, signature)
  4. Accept report if signature valid
```

### No Exit-to-Exit Trust

- Admin does NOT trust Exits to report accurate data about other Exits
- Merge logic uses "set union" (optimistic presence)
- Contradictions (e.g., Exit A says B connected, B says not) are NOT resolved

### Admin as Root of Trust

- Admin holds admin signing key (from Module 1)
- Admin signed AddNode bindings for all authorized Exits
- Admin explicitly configures which Exits to poll

---

## ARCHITECTURE

### System Components

```
┌──────────────────────────────────────────────────────┐
│                    Admin (Module 4)                  │
│  ┌──────────────────────────────────────────────┐   │
│  │  Poller (every 60s)                          │   │
│  │  - Polls Exit 1, Exit 2, ..., Exit N         │   │
│  │  - Verifies signatures                       │   │
│  │  - Merges reports (set union)                │   │
│  └──────────────────────────────────────────────┘   │
│  ┌──────────────────────────────────────────────┐   │
│  │  TUI / Dashboard                             │   │
│  │  - Display: Nodes seen by role               │   │
│  │  - Display: Exit health                      │   │
│  │  - Display: Region/ASN histograms            │   │
│  └──────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────┘
               ▲         ▲         ▲
               │         │         │
        GetPresenceReport (poll)
               │         │         │
               │         │         │
┌──────────────┴───┐  ┌──┴────────┴────┐  ┌────────────┐
│  Exit 1          │  │  Exit 2         │  │  Exit N    │
│  (Module 3)      │  │  (Module 3)     │  │            │
│ ┌──────────────┐ │  │ ┌─────────────┐ │  │            │
│ │PresenceStore │ │  │ │PresenceStore│ │  │            │
│ │ (in-memory)  │ │  │ │ (in-memory) │ │  │            │
│ └──────────────┘ │  │ └─────────────┘ │  │            │
│        ▲         │  │        ▲        │  │            │
│        │         │  │        │        │  │            │
│   Event Hooks    │  │   Event Hooks   │  │            │
│        │         │  │        │        │  │            │
│ ┌──────┴───────┐ │  │ ┌──────┴──────┐ │  │            │
│ │ Module 2     │ │  │ │ Module 2    │ │  │            │
│ │ (Dataplane)  │ │  │ │ (Dataplane) │ │  │            │
│ │ - OnSession  │ │  │ │ - OnSession │ │  │            │
│ │   Up/Down    │ │  │ │   Up/Down   │ │  │            │
│ └──────────────┘ │  │ └─────────────┘ │  │            │
└──────────────────┘  └─────────────────┘  └────────────┘
```

### Data Flow

1. **Event Collection** (Module 2 → Module 3):
   - Module 2 dataplane emits events when Exit mode
   - Module 3 PresenceStore consumes events
   - Store updates in-memory presence table

2. **Report Generation** (Module 3):
   - Admin polls Exit: `GetPresenceReport(window=10m)`
   - Exit queries PresenceStore for entries in window
   - Exit signs report with identity key
   - Exit returns signed report

3. **Report Verification** (Module 4):
   - Admin receives report
   - Admin verifies Exit signature
   - Admin merges report into global view

4. **Display** (Module 4):
   - Admin TUI shows merged presence data
   - Clearly labeled: "Observed by N Exits in last 10 minutes"

---

## EXIT PRESENCE STORE

### Data Structure

**In-Memory Store** (Module 3, Exit-only):

```go
type PresenceStore struct {
    entries       map[NodeID]*PresenceEntry
    windowSize    time.Duration  // 10 minutes default
    maxEntries    int            // 10,000 default
    mu            sync.RWMutex
}

type PresenceEntry struct {
    NodeID        NodeID
    Role          proto.NodeRole  // Client, Relay, Exit
    FirstSeen     time.Time       // Within current window
    LastSeen      time.Time       // Most recent observation
    State         PresenceState   // Connected | RecentlySeen

    // Optional fields (privacy-aware)
    ObservedSrcIP string          // Coarse (e.g., /24) or hashed
    ASN           uint32          // Autonomous System Number
    Region        string          // Coarse region tag
    SRTT_ms       int64           // Last observed RTT (milliseconds)
}

type PresenceState int
const (
    PresenceStateRecentlySeen PresenceState = iota  // Seen in window, not connected
    PresenceStateConnected                          // Active session
)
```

### Event Hooks (Module 2 Integration)

**Module 2 MUST emit these events when in Exit mode**:

```go
// Emitted when neighbor session established
OnNeighborSessionUp(nodeID NodeID, role proto.NodeRole, srcIP net.IP)

// Emitted when neighbor session closed
OnNeighborSessionDown(nodeID NodeID)

// Optional: Emitted when RTT updated (per-path health)
OnRTTUpdate(nodeID NodeID, srtt time.Duration)
```

**Module 3 consumes events**:

```go
func (ps *PresenceStore) OnNeighborSessionUp(nodeID NodeID, role proto.NodeRole, srcIP net.IP) {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    entry, ok := ps.entries[nodeID]
    if !ok {
        entry = &PresenceEntry{
            NodeID:    nodeID,
            Role:      role,
            FirstSeen: time.Now(),
            State:     PresenceStateConnected,
        }
        ps.entries[nodeID] = entry

        // Enforce max entries (evict oldest LastSeen)
        ps.evictIfNeeded()
    }

    entry.LastSeen = time.Now()
    entry.State = PresenceStateConnected
    entry.ObservedSrcIP = coarseIP(srcIP)  // /24 or hash
}

func (ps *PresenceStore) OnNeighborSessionDown(nodeID NodeID) {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    if entry, ok := ps.entries[nodeID]; ok {
        entry.LastSeen = time.Now()
        entry.State = PresenceStateRecentlySeen
    }
}

func (ps *PresenceStore) OnRTTUpdate(nodeID NodeID, srtt time.Duration) {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    if entry, ok := ps.entries[nodeID]; ok {
        entry.SRTT_ms = srtt.Milliseconds()
    }
}
```

### TTL-based Eviction

**Eviction Rules**:

1. **Time-based**: Remove entries where `LastSeen < now - windowSize`
2. **Capacity-based**: If entries exceed `maxEntries`, evict oldest `LastSeen` first

```go
func (ps *PresenceStore) Prune() {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    now := time.Now()
    cutoff := now.Add(-ps.windowSize)

    for nodeID, entry := range ps.entries {
        if entry.LastSeen.Before(cutoff) {
            delete(ps.entries, nodeID)
        }
    }
}

func (ps *PresenceStore) evictIfNeeded() {
    if len(ps.entries) <= ps.maxEntries {
        return
    }

    // Evict oldest LastSeen entries
    type kv struct {
        nodeID   NodeID
        lastSeen time.Time
    }
    var sorted []kv
    for nodeID, entry := range ps.entries {
        sorted = append(sorted, kv{nodeID, entry.LastSeen})
    }

    sort.Slice(sorted, func(i, j int) bool {
        return sorted[i].lastSeen.Before(sorted[j].lastSeen)
    })

    // Remove oldest 10% to avoid thrashing
    toRemove := len(ps.entries) - ps.maxEntries + (ps.maxEntries / 10)
    for i := 0; i < toRemove && i < len(sorted); i++ {
        delete(ps.entries, sorted[i].nodeID)
    }
}
```

### Periodic Pruning

```go
func (ps *PresenceStore) RunPruner(ctx context.Context) {
    ticker := time.NewTicker(1 * time.Minute)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            ps.Prune()
        case <-ctx.Done():
            return
        }
    }
}
```

---

## PRESENCE REPORT FORMAT

### Protobuf Definition

**File**: `core/proto/observability.proto`

```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

// GetPresenceReportRequest polls Exit for presence data
message GetPresenceReportRequest {
  uint32 proto = 1;                    // Protocol version (0x0003)
  int64 window_seconds = 2;            // Requested window (default 600 = 10min)
  int64 timestamp = 3;                 // Request timestamp (replay protection)
  bytes admin_nonce = 4;               // Random nonce (16 bytes)
  bytes admin_signature = 5;           // Admin signature (optional mTLS)
}

// GetPresenceReportResponse contains signed presence report
message GetPresenceReportResponse {
  PresenceReport report = 1;
}

// PresenceReport is signed by Exit identity key
message PresenceReport {
  uint32 protocol_version = 1;         // 0x0003
  bytes exit_id = 2;                   // 32 bytes (Exit NodeID)
  int64 window_start = 3;              // Unix timestamp (nanoseconds)
  int64 window_end = 4;                // Unix timestamp (nanoseconds)
  int64 generated_at = 5;              // Unix timestamp (nanoseconds)
  repeated PresenceEntry entries = 6;  // Bounded by config
  bytes signature = 7;                 // Ed25519 (64 bytes)
}

// PresenceEntry represents a single observed node
message PresenceEntry {
  bytes node_id = 1;                   // 32 bytes
  NodeRole role = 2;                   // Client, Relay, Exit
  int64 first_seen = 3;                // Unix timestamp (nanoseconds)
  int64 last_seen = 4;                 // Unix timestamp (nanoseconds)
  PresenceState state = 5;

  // Optional fields
  string observed_src_ip = 6;          // Coarse or hashed (e.g., "1.2.3.0/24")
  uint32 asn = 7;                      // Autonomous System Number
  string region = 8;                   // Coarse region tag (e.g., "us-west")
  int64 srtt_ms = 9;                   // Smoothed RTT (milliseconds)
}

enum PresenceState {
  PRESENCE_STATE_UNSPECIFIED = 0;
  PRESENCE_STATE_RECENTLY_SEEN = 1;    // Seen in window, not connected
  PRESENCE_STATE_CONNECTED = 2;        // Active session
}
```

### Canonical Encoding

**Requirement**: Deterministic serialization for signature verification.

**Implementation**:
```go
func (pr *PresenceReport) CanonicalBytes() []byte {
    // Zero out signature field
    reportCopy := proto.Clone(pr).(*PresenceReport)
    reportCopy.Signature = nil

    // Deterministic protobuf marshal
    bytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(reportCopy)
    if err != nil {
        panic("canonical encoding failed")
    }

    return bytes
}

func (pr *PresenceReport) Sign(identityKey ed25519.PrivateKey) error {
    canonicalBytes := pr.CanonicalBytes()
    hash := sha256.Sum256(canonicalBytes)
    signature := ed25519.Sign(identityKey, hash[:])
    pr.Signature = signature
    return nil
}

func (pr *PresenceReport) Verify(identityPubKey ed25519.PublicKey) bool {
    if len(pr.Signature) != 64 {
        return false
    }

    canonicalBytes := pr.CanonicalBytes()
    hash := sha256.Sum256(canonicalBytes)
    return ed25519.Verify(identityPubKey, hash[:], pr.Signature)
}
```

### Report Size Limits

**Configuration**:
```yaml
observability:
  exit:
    max_entries_per_report: 5000       # Hard cap
```

**Enforcement**:
```go
func (ps *PresenceStore) GenerateReport(windowSeconds int64) (*proto.PresenceReport, error) {
    ps.mu.RLock()
    defer ps.mu.RUnlock()

    now := time.Now()
    windowStart := now.Add(-time.Duration(windowSeconds) * time.Second)

    var entries []*proto.PresenceEntry
    for _, entry := range ps.entries {
        if entry.LastSeen.Before(windowStart) {
            continue
        }

        entries = append(entries, &proto.PresenceEntry{
            NodeId:         entry.NodeID[:],
            Role:           entry.Role,
            FirstSeen:      entry.FirstSeen.UnixNano(),
            LastSeen:       entry.LastSeen.UnixNano(),
            State:          convertState(entry.State),
            ObservedSrcIp:  entry.ObservedSrcIP,
            Asn:            entry.ASN,
            Region:         entry.Region,
            SrttMs:         entry.SRTT_ms,
        })

        // Enforce max entries
        if len(entries) >= ps.config.MaxEntriesPerReport {
            break
        }
    }

    report := &proto.PresenceReport{
        ProtocolVersion: 0x0003,
        ExitId:          ps.exitNodeID[:],
        WindowStart:     windowStart.UnixNano(),
        WindowEnd:       now.UnixNano(),
        GeneratedAt:     now.UnixNano(),
        Entries:         entries,
    }

    return report, nil
}
```

---

## ADMIN POLLER

### Poller Architecture (Module 4)

**Components**:

```go
type AdminPoller struct {
    config        *PollerConfig
    exitTargets   []ExitTarget
    reportStore   *ReportStore  // In-memory merged reports
    verifier      *ReportVerifier

    mu            sync.Mutex
}

type ExitTarget struct {
    ExitNodeID    NodeID
    Endpoint      string         // e.g., "https://exit1.example.com:9091"
    IdentityPubKey ed25519.PublicKey
}

type PollerConfig struct {
    PollInterval  time.Duration  // 60 seconds default
    RequestTimeout time.Duration // 10 seconds default
    WindowSeconds int64          // 600 seconds (10 minutes) default
}
```

### Polling Loop

```go
func (ap *AdminPoller) Run(ctx context.Context) {
    ticker := time.NewTicker(ap.config.PollInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            ap.pollAllExits(ctx)
        case <-ctx.Done():
            return
        }
    }
}

func (ap *AdminPoller) pollAllExits(ctx context.Context) {
    var wg sync.WaitGroup

    for _, target := range ap.exitTargets {
        wg.Add(1)
        go func(t ExitTarget) {
            defer wg.Done()
            ap.pollExit(ctx, t)
        }(target)
    }

    wg.Wait()
}

func (ap *AdminPoller) pollExit(ctx context.Context, target ExitTarget) {
    // Create request
    req := &proto.GetPresenceReportRequest{
        Proto:         0x0003,
        WindowSeconds: ap.config.WindowSeconds,
        Timestamp:     time.Now().UnixNano(),
        AdminNonce:    generateNonce(),
    }

    // Send HTTP/gRPC request
    resp, err := ap.sendRequest(ctx, target.Endpoint, req)
    if err != nil {
        log.Warn("Failed to poll exit", "exit_id", target.ExitNodeID, "error", err)
        return
    }

    // Verify signature
    report := resp.Report
    if !ap.verifier.Verify(report, target.IdentityPubKey) {
        log.Error("Invalid signature from exit", "exit_id", target.ExitNodeID)
        return
    }

    // Check freshness (report should be <2 minutes old)
    reportAge := time.Since(time.Unix(0, report.GeneratedAt))
    if reportAge > 2*time.Minute {
        log.Warn("Stale report from exit", "exit_id", target.ExitNodeID, "age", reportAge)
        return
    }

    // Merge into global view
    ap.reportStore.MergeReport(report)
}
```

### Report Verification

```go
type ReportVerifier struct {
    adminState *controlplane.AdminState  // From Module 1
}

func (rv *ReportVerifier) Verify(report *proto.PresenceReport, identityPubKey ed25519.PublicKey) bool {
    // 1. Verify signature
    canonicalBytes := canonicalize(report)
    hash := sha256.Sum256(canonicalBytes)
    if !ed25519.Verify(identityPubKey, hash[:], report.Signature) {
        return false
    }

    // 2. Verify Exit is authorized (admin-signed AddNode)
    exitNodeID := NodeID(report.ExitId)
    authState, err := rv.adminState.IsAuthorized(exitNodeID)
    if err != nil || authState != Authorized {
        return false
    }

    // 3. Verify identity key matches AddNode binding
    node, err := rv.adminState.GetNode(exitNodeID)
    if err != nil {
        return false
    }
    if !bytes.Equal(node.IdentityPubKey, identityPubKey) {
        return false
    }

    return true
}
```

### Merge Logic (Set Union)

```go
type ReportStore struct {
    merged        map[NodeID]*MergedPresence
    lastPoll      map[NodeID]time.Time  // ExitNodeID -> last poll time

    mu            sync.RWMutex
}

type MergedPresence struct {
    NodeID        NodeID
    Role          proto.NodeRole
    FirstSeen     time.Time       // Earliest across all reports
    LastSeen      time.Time       // Latest across all reports
    State         PresenceState
    SeenByExits   []NodeID        // Which Exits reported this node

    // Optional aggregated fields
    RegionSet     map[string]bool
    ASNSet        map[uint32]bool
}

func (rs *ReportStore) MergeReport(report *proto.PresenceReport) {
    rs.mu.Lock()
    defer rs.mu.Unlock()

    exitNodeID := NodeID(report.ExitId)
    rs.lastPoll[exitNodeID] = time.Now()

    for _, entry := range report.Entries {
        nodeID := NodeID(entry.NodeId)

        merged, ok := rs.merged[nodeID]
        if !ok {
            merged = &MergedPresence{
                NodeID:      nodeID,
                Role:        entry.Role,
                FirstSeen:   time.Unix(0, entry.FirstSeen),
                LastSeen:    time.Unix(0, entry.LastSeen),
                State:       convertState(entry.State),
                SeenByExits: []NodeID{exitNodeID},
                RegionSet:   make(map[string]bool),
                ASNSet:      make(map[uint32]bool),
            }
            rs.merged[nodeID] = merged
        } else {
            // Update with latest data
            if time.Unix(0, entry.FirstSeen).Before(merged.FirstSeen) {
                merged.FirstSeen = time.Unix(0, entry.FirstSeen)
            }
            if time.Unix(0, entry.LastSeen).After(merged.LastSeen) {
                merged.LastSeen = time.Unix(0, entry.LastSeen)
            }

            // Set union of exits
            found := false
            for _, eid := range merged.SeenByExits {
                if eid == exitNodeID {
                    found = true
                    break
                }
            }
            if !found {
                merged.SeenByExits = append(merged.SeenByExits, exitNodeID)
            }

            // If any exit reports Connected, state is Connected
            if entry.State == proto.PresenceState_PRESENCE_STATE_CONNECTED {
                merged.State = PresenceStateConnected
            }
        }

        // Aggregate optional fields
        if entry.Region != "" {
            merged.RegionSet[entry.Region] = true
        }
        if entry.Asn != 0 {
            merged.ASNSet[entry.Asn] = true
        }
    }
}

func (rs *ReportStore) GetSnapshot() *PresenceSnapshot {
    rs.mu.RLock()
    defer rs.mu.RUnlock()

    snapshot := &PresenceSnapshot{
        Timestamp:     time.Now(),
        TotalNodes:    len(rs.merged),
        ByRole:        make(map[proto.NodeRole]int),
        ByRegion:      make(map[string]int),
        ByASN:         make(map[uint32]int),
        ExitHealth:    make(map[NodeID]*ExitHealth),
    }

    for nodeID, merged := range rs.merged {
        snapshot.ByRole[merged.Role]++

        for region := range merged.RegionSet {
            snapshot.ByRegion[region]++
        }
        for asn := range merged.ASNSet {
            snapshot.ByASN[asn]++
        }
    }

    // Compute exit health
    for exitID, lastPoll := range rs.lastPoll {
        health := &ExitHealth{
            ExitNodeID:  exitID,
            LastPoll:    lastPoll,
            PollAge:     time.Since(lastPoll),
            Healthy:     time.Since(lastPoll) < 2*time.Minute,
        }
        snapshot.ExitHealth[exitID] = health
    }

    return snapshot
}
```

---

## PRIVACY BOUNDARIES

### What Is NEVER Collected

1. **Application Payloads**: No E2E ciphertext, no decrypted data
2. **Destination Endpoints**: No knowledge of `example.com:443` or IP addresses
3. **Per-Flow Statistics**: No bytes sent/received per flow
4. **Full Source IPs**: Only coarse location or hashed

### What MAY Be Collected (Optional)

1. **Coarse Source IP**: `/24` prefix or hash (e.g., `sha256(ip)[0:8]`)
2. **ASN**: Autonomous System Number (coarse location)
3. **Region**: Coarse region tag (e.g., `us-west`, `eu-central`)
4. **RTT Estimate**: Smoothed RTT in milliseconds (path health, not payload timing)

### IP Address Privacy

**Options** (configurable):

1. **Disabled**: `observed_src_ip` = `""` (no IP tracking)
2. **Coarse Prefix**: `observed_src_ip` = `"1.2.3.0/24"` (truncate to /24)
3. **Hashed**: `observed_src_ip` = `hex(sha256(ip)[0:8])` (deterministic hash)

```go
func coarseIP(ip net.IP) string {
    switch config.IPPrivacyMode {
    case "disabled":
        return ""
    case "coarse":
        if ipv4 := ip.To4(); ipv4 != nil {
            return fmt.Sprintf("%d.%d.%d.0/24", ipv4[0], ipv4[1], ipv4[2])
        }
        return ip.Mask(net.CIDRMask(48, 128)).String()  // IPv6 /48
    case "hashed":
        hash := sha256.Sum256(ip)
        return hex.EncodeToString(hash[:8])
    default:
        return ""
    }
}
```

---

## SECURITY MODEL

### Exit Endpoint Security

**Access Control**:

1. **Local-only by default**: `listen_addr: 127.0.0.1:9091`
2. **mTLS for remote access**: Client cert = admin public key
3. **Admin signature verification**: Optional signature on request

```yaml
observability:
  exit:
    listen_addr: "127.0.0.1:9091"      # Local-only
    tls_enabled: true                   # Enable mTLS
    allowed_admin_pubkeys:              # Admin public keys
      - "admin1_pubkey_hex"
      - "admin2_pubkey_hex"
```

### Rate Limiting

**Per-Exit Configuration**:

```yaml
observability:
  exit:
    max_requests_per_minute: 60        # 1 req/sec sustained
    max_burst: 10                      # Burst tolerance
```

**Implementation**:
```go
type RateLimiter struct {
    limiter *rate.Limiter
}

func (rl *RateLimiter) Allow() bool {
    return rl.limiter.Allow()
}

func HandleGetPresenceReport(w http.ResponseWriter, r *http.Request) {
    if !rateLimiter.Allow() {
        http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
        return
    }

    // Process request...
}
```

### Request Authentication

**Option 1: mTLS (Preferred)**:
- Admin presents client certificate
- Exit verifies: client cert public key in `allowed_admin_pubkeys`

**Option 2: Signature-based**:
```go
func verifyAdminRequest(req *proto.GetPresenceReportRequest, adminPubKey ed25519.PublicKey) bool {
    canonicalReq := canonicalize(req)
    hash := sha256.Sum256(canonicalReq)
    return ed25519.Verify(adminPubKey, hash[:], req.AdminSignature)
}
```

### Replay Protection

**Request Nonce**:
```go
type NonceCache struct {
    seen map[[16]byte]time.Time
    mu   sync.Mutex
}

func (nc *NonceCache) Check(nonce [16]byte) bool {
    nc.mu.Lock()
    defer nc.mu.Unlock()

    if _, ok := nc.seen[nonce]; ok {
        return false  // Duplicate
    }

    nc.seen[nonce] = time.Now()
    return true
}

// Periodic cleanup
func (nc *NonceCache) Prune() {
    nc.mu.Lock()
    defer nc.mu.Unlock()

    cutoff := time.Now().Add(-5 * time.Minute)
    for nonce, timestamp := range nc.seen {
        if timestamp.Before(cutoff) {
            delete(nc.seen, nonce)
        }
    }
}
```

---

## FAILURE MODES

### Partial Visibility

**Scenario**: Admin polls only 2 of 5 Exits.

**Behavior**:
- Reports show: "Seen by 2 Exits"
- UI clearly labels: "Partial visibility (2/5 Exits responding)"
- NO inference of total network membership

**Mitigation**:
- Poll all configured Exits
- Track poll success rate per Exit
- Alert if <80% Exits responding

### Exit Down

**Scenario**: Exit is offline or unreachable.

**Behavior**:
- Poll fails with timeout
- Exit marked as "unhealthy" in UI
- Merged view excludes data from this Exit
- NO impact on network operation (observability is optional)

**Mitigation**:
- Retry with exponential backoff
- Fall back to last known report (if <5 minutes old)
- Display warning in UI

### Stale Reports

**Scenario**: Exit returns report generated 10 minutes ago.

**Behavior**:
- Admin detects: `report.GeneratedAt < now - 2 minutes`
- Report rejected (logged as warning)
- Exit marked as "slow/unhealthy"

**Mitigation**:
- Exit MUST generate fresh reports on demand
- Admin configures freshness threshold

### Signature Verification Failure

**Scenario**: Report signature invalid or Exit identity key unknown.

**Behavior**:
- Report rejected immediately
- Logged as security error
- Exit marked as "unauthorized"

**Mitigation**:
- Verify Exit identity key against admin-signed AddNode
- Alert admin of potential compromise

### Conflicting Reports

**Scenario**: Exit A reports Node X as Connected, Exit B reports Node X as RecentlySeen.

**Behavior**:
- Merge logic uses "optimistic presence": If ANY Exit reports Connected, state = Connected
- NO conflict resolution (this is expected with partial visibility)

**Mitigation**:
- Accept that Exits have incomplete views
- Do NOT attempt global consistency

---

## CONFIGURATION

### Exit Configuration

**File**: `exit.yaml`

```yaml
observability:
  enabled: true                          # Feature flag (default: false)

  # Presence store config
  store:
    window_size: 10m                     # Sliding window
    max_entries: 10000                   # Hard cap
    prune_interval: 1m                   # Cleanup frequency

  # Privacy config
  ip_privacy_mode: "coarse"              # "disabled" | "coarse" | "hashed"
  collect_asn: true                      # Collect ASN (default: false)
  collect_region: true                   # Collect region (default: false)
  collect_rtt: true                      # Collect RTT (default: false)

  # Endpoint config
  listen_addr: "127.0.0.1:9091"          # Local-only by default
  tls_enabled: false                     # Enable mTLS (default: false)
  tls_cert_file: "/path/to/cert.pem"
  tls_key_file: "/path/to/key.pem"
  tls_client_ca_file: "/path/to/ca.pem"  # Verify admin certs

  # Security config
  allowed_admin_pubkeys:                 # Admin public keys (hex)
    - "deadbeef..."
  max_requests_per_minute: 60            # Rate limit
  max_entries_per_report: 5000           # Response size limit
```

### Admin Configuration

**File**: `admin.yaml`

```yaml
observability:
  enabled: true                          # Feature flag (default: false)

  # Poller config
  poll_interval: 60s                     # How often to poll Exits
  request_timeout: 10s                   # HTTP/gRPC timeout
  window_seconds: 600                    # 10 minutes

  # Exit targets
  exits:
    - exit_id: "exit1_node_id_hex"
      endpoint: "https://exit1.example.com:9091"
      identity_pubkey: "exit1_identity_pubkey_hex"

    - exit_id: "exit2_node_id_hex"
      endpoint: "https://exit2.example.com:9091"
      identity_pubkey: "exit2_identity_pubkey_hex"

  # TUI/Dashboard config
  display:
    refresh_interval: 5s                 # UI refresh rate
```

---

## IMPLEMENTATION GUIDE

### Module 3: Exit Observability Extension

**Files to Create**:

1. **`core/observability/presence_store.go`** (300 lines)
   - PresenceStore struct
   - Event handlers (OnSessionUp/Down/RTTUpdate)
   - TTL/capacity eviction
   - Report generation

2. **`core/observability/presence_store_test.go`** (200 lines)
   - TTL eviction tests
   - Capacity eviction tests
   - Report generation tests

3. **`core/observability/endpoint.go`** (200 lines)
   - HTTP/gRPC endpoint
   - Rate limiting
   - Authentication (mTLS or signature)
   - Nonce replay protection

4. **`core/observability/endpoint_test.go`** (150 lines)
   - Rate limit tests
   - Auth tests
   - Nonce replay tests

5. **`core/proto/observability.proto`** (100 lines)
   - PresenceReport, PresenceEntry messages
   - GetPresenceReportRequest/Response

### Module 2 Integration (Minimal Hooks)

**Files to Modify**:

1. **`core/dataplane/flow.go`** (+20 lines)
   ```go
   // Add event emitter interface
   type ObservabilityHooks interface {
       OnNeighborSessionUp(nodeID NodeID, role proto.NodeRole, srcIP net.IP)
       OnNeighborSessionDown(nodeID NodeID)
       OnRTTUpdate(nodeID NodeID, srtt time.Duration)
   }

   // Add optional hooks field to FlowManager
   type FlowManager struct {
       // ... existing fields
       obsHooks ObservabilityHooks  // nil if disabled
   }

   // Emit events
   if fm.obsHooks != nil {
       fm.obsHooks.OnNeighborSessionUp(nodeID, role, srcIP)
   }
   ```

2. **`core/dataplane/pathset.go`** (+10 lines)
   ```go
   // Emit RTT updates
   if ps.obsHooks != nil {
       ps.obsHooks.OnRTTUpdate(nodeID, health.RTT_EWMA)
   }
   ```

**Zero overhead when disabled** (hooks = nil).

### Module 4: Admin Observability

**Files to Create**:

1. **`cmd/admin-tool/observability/poller.go`** (300 lines)
   - AdminPoller struct
   - Poll loop
   - Report verification

2. **`cmd/admin-tool/observability/report_store.go`** (250 lines)
   - ReportStore (merge logic)
   - PresenceSnapshot
   - Aggregations (by role, region, ASN)

3. **`cmd/admin-tool/observability/tui.go`** (200 lines)
   - TUI display
   - Tables: nodes by role, exit health, region histogram

4. **`cmd/admin-tool/observability/poller_test.go`** (150 lines)
   - Merge correctness tests
   - Signature verification tests

---

## TESTING STRATEGY

### Unit Tests (Exit-side)

1. **PresenceStore TTL Eviction**:
   ```go
   func TestPresenceStore_TTLEviction(t *testing.T) {
       store := NewPresenceStore(1*time.Minute, 10000)

       // Add entry
       store.OnNeighborSessionUp(nodeID1, proto.NodeRole_NODE_ROLE_CLIENT, ip)

       // Fast-forward time
       time.Sleep(2 * time.Minute)
       store.Prune()

       // Verify evicted
       report := store.GenerateReport(600)
       assert.Len(t, report.Entries, 0)
   }
   ```

2. **PresenceStore Capacity Eviction**:
   ```go
   func TestPresenceStore_CapacityEviction(t *testing.T) {
       store := NewPresenceStore(10*time.Minute, 100)

       // Add 120 entries
       for i := 0; i < 120; i++ {
           nodeID := generateNodeID(i)
           store.OnNeighborSessionUp(nodeID, proto.NodeRole_NODE_ROLE_CLIENT, ip)
       }

       // Verify capped at 100 (plus 10% buffer = 110)
       assert.LessOrEqual(t, len(store.entries), 110)
   }
   ```

3. **Report Signature Verification**:
   ```go
   func TestPresenceReport_SignatureVerify(t *testing.T) {
       report := &proto.PresenceReport{...}

       // Sign
       report.Sign(identityPrivKey)

       // Verify
       assert.True(t, report.Verify(identityPubKey))

       // Tamper
       report.Entries[0].FirstSeen++
       assert.False(t, report.Verify(identityPubKey))
   }
   ```

### Unit Tests (Admin-side)

4. **Merge Correctness**:
   ```go
   func TestReportStore_Merge(t *testing.T) {
       store := NewReportStore()

       // Report 1: Node A seen by Exit 1
       report1 := &proto.PresenceReport{
           ExitId: exit1ID[:],
           Entries: []*proto.PresenceEntry{
               {NodeId: nodeA[:], FirstSeen: 100, LastSeen: 200},
           },
       }
       store.MergeReport(report1)

       // Report 2: Node A seen by Exit 2 (later)
       report2 := &proto.PresenceReport{
           ExitId: exit2ID[:],
           Entries: []*proto.PresenceEntry{
               {NodeId: nodeA[:], FirstSeen: 150, LastSeen: 300},
           },
       }
       store.MergeReport(report2)

       // Verify merged
       merged := store.merged[nodeA]
       assert.Equal(t, int64(100), merged.FirstSeen.UnixNano())  // Min
       assert.Equal(t, int64(300), merged.LastSeen.UnixNano())   // Max
       assert.Len(t, merged.SeenByExits, 2)
   }
   ```

5. **Forbidden Fields Detection**:
   ```go
   func TestPresenceEntry_NoForbiddenFields(t *testing.T) {
       entry := &proto.PresenceEntry{}

       // Reflection check
       val := reflect.ValueOf(entry).Elem()
       for i := 0; i < val.NumField(); i++ {
           fieldName := val.Type().Field(i).Name

           // Forbidden fields
           forbidden := []string{"Payload", "Destination", "BytesSent", "BytesReceived"}
           for _, f := range forbidden {
               assert.NotContains(t, fieldName, f)
           }
       }
   }
   ```

### Integration Tests

6. **End-to-End Poll**:
   ```go
   func TestObservability_E2E(t *testing.T) {
       // Start Exit with observability enabled
       exit := startExitWithObservability(t)

       // Simulate neighbor session
       exit.OnNeighborSessionUp(clientNodeID, proto.NodeRole_NODE_ROLE_CLIENT, ip)

       // Admin polls
       admin := NewAdminPoller(config)
       admin.pollExit(context.Background(), exitTarget)

       // Verify presence in merged store
       snapshot := admin.reportStore.GetSnapshot()
       assert.Equal(t, 1, snapshot.TotalNodes)
       assert.Equal(t, 1, snapshot.ByRole[proto.NodeRole_NODE_ROLE_CLIENT])
   }
   ```

### Security Tests

7. **Rate Limit Enforcement**:
   ```go
   func TestEndpoint_RateLimit(t *testing.T) {
       endpoint := NewObservabilityEndpoint(config)

       // Send 100 requests in 1 second
       success := 0
       for i := 0; i < 100; i++ {
           resp, err := endpoint.GetPresenceReport(req)
           if err == nil {
               success++
           }
       }

       // Verify rate limited (max 60/min = ~1/sec sustained)
       assert.LessOrEqual(t, success, 70)  // Allow burst
   }
   ```

8. **Unauthorized Request Rejected**:
   ```go
   func TestEndpoint_UnauthorizedAdmin(t *testing.T) {
       endpoint := NewObservabilityEndpoint(config)

       // Sign request with unknown admin key
       req := &proto.GetPresenceReportRequest{...}
       req.Sign(unknownAdminKey)

       // Verify rejected
       _, err := endpoint.GetPresenceReport(req)
       assert.Error(t, err)
       assert.Contains(t, err.Error(), "unauthorized")
   }
   ```

---

## TROUBLESHOOTING

### Issue: No Data in Admin Dashboard

**Symptoms**:
- Admin TUI shows 0 nodes
- Exit health shows "unhealthy"

**Diagnostics**:
```bash
# Check Exit observability endpoint
curl -k https://exit1.example.com:9091/presence_report

# Check admin poller logs
tail -f /var/log/meshx/admin-poller.log | grep "poll"

# Verify Exit config
grep -A10 "observability:" /etc/meshx/exit.yaml
```

**Solutions**:
- Verify `observability.enabled: true` in Exit config
- Check network connectivity (admin → exit)
- Verify TLS certificates if mTLS enabled
- Check rate limits (may be blocking requests)

### Issue: Signature Verification Failures

**Symptoms**:
- Admin logs: "Invalid signature from exit"

**Diagnostics**:
```bash
# Verify Exit identity key in AddNode
admin-tool query-node --node-id <exit_node_id>

# Check Exit config (identity key path)
grep "identity_key_file" /etc/meshx/exit.yaml
```

**Solutions**:
- Verify Exit identity key matches AddNode
- Regenerate report (Exit may have rotated keys)
- Check for clock skew (NTP sync)

### Issue: Stale Reports

**Symptoms**:
- Admin logs: "Stale report from exit, age: 10m"

**Diagnostics**:
```bash
# Check Exit uptime
uptime

# Check Exit logs for errors
tail -f /var/log/meshx/exit.log | grep "observability"
```

**Solutions**:
- Restart Exit (may be stuck)
- Check Exit CPU/memory (performance issue)
- Reduce `window_size` in Exit config

### Issue: High Memory Usage (Exit)

**Symptoms**:
- Exit RSS memory growing over time

**Diagnostics**:
```bash
# Check PresenceStore size
curl -k https://exit1.example.com:9091/diagnostics | jq '.observability.store_entries'
```

**Solutions**:
- Reduce `max_entries` (default 10,000)
- Reduce `window_size` (default 10 minutes)
- Increase `prune_interval` (more frequent cleanup)

---

## CONCLUSION

MESHX's pull-based, admin-only observability model provides **privacy-first, optional visibility** into network presence without compromising security, performance, or privacy.

**Key Benefits**:
- ✅ No centralized collector (no SPOF)
- ✅ No control-plane dependency (network works without it)
- ✅ Privacy-preserving (no payloads, destinations)
- ✅ Signed & verifiable (Exit identity signatures)
- ✅ Ephemeral (in-memory only, unless configured)

**Integration**:
- Module 2: Minimal event hooks (zero overhead when disabled)
- Module 3: Exit presence store + signed reports
- Module 4: Admin poller + TUI display

**Next Steps**:
1. Implement Module 3 (Exit observability extension)
2. Integrate Module 2 event hooks
3. Implement Module 4 (Admin poller)
4. Test end-to-end with signature verification
5. Deploy to production with observability disabled by default

---

**END OF OBSERVABILITY PULL MODEL SPECIFICATION**
