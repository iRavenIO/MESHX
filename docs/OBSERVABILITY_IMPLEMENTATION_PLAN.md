# MESHX Observability Extension - Implementation Plan

**Version**: 1.0
**Date**: 2026-01-26
**Status**: PLANNING - Ready for Implementation
**Dependencies**: Module 1 (Runtime), Module 2 (Dataplane Hooks)
**Type**: Optional Extension (Non-Critical)

---

## EXECUTIVE SUMMARY

This plan implements **pull-based, admin-only observability** for MESHX as a clean extension to Modules 1 and 2.

**Key Principles**:
- **Optional**: System works identically with observability disabled
- **Pull-only**: Exits never push telemetry
- **Privacy-first**: No payloads, destinations, or per-flow logs
- **Signed & verifiable**: Exit identity signatures
- **Non-critical**: Network operation NEVER blocked by observability

**Implementation Strategy**: 4 PRs, 2-3 weeks, 1-2 developers

---

## PR BREAKDOWN

### PR-1: Protobuf Definitions & Core Types
**Duration**: 2 days
**Dependencies**: Module 1 (proto)

#### Files to Create
```
core/proto/observability.proto          (120 lines)
core/observability/types.go             (150 lines)
core/observability/types_test.go        (100 lines)
```

#### Protobuf Definition

**observability.proto**:
```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

// GetPresenceReportRequest polls Exit for presence data
message GetPresenceReportRequest {
  uint32 proto = 1;                    // Protocol version (0x0003)
  int64 window_seconds = 2;            // Requested window (default 600)
  int64 timestamp = 3;                 // Request timestamp (replay protection)
  bytes admin_nonce = 4;               // Random nonce (16 bytes)
  bytes admin_signature = 5;           // Admin signature (optional mTLS)
}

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

message PresenceEntry {
  bytes node_id = 1;                   // 32 bytes
  NodeRole role = 2;                   // Client, Relay, Exit
  int64 first_seen = 3;                // Unix timestamp (nanoseconds)
  int64 last_seen = 4;                 // Unix timestamp (nanoseconds)
  PresenceState state = 5;

  // Optional fields (privacy-aware)
  string observed_src_ip = 6;          // Coarse or hashed
  uint32 asn = 7;                      // Autonomous System Number
  string region = 8;                   // Coarse region tag
  int64 srtt_ms = 9;                   // Smoothed RTT (milliseconds)
}

enum PresenceState {
  PRESENCE_STATE_UNSPECIFIED = 0;
  PRESENCE_STATE_RECENTLY_SEEN = 1;    // Seen in window, not connected
  PRESENCE_STATE_CONNECTED = 2;        // Active session
}
```

#### Core Types (types.go)

```go
package observability

type PresenceStore struct {
    entries       map[NodeID]*PresenceEntry
    windowSize    time.Duration
    maxEntries    int
    config        *Config

    mu            sync.RWMutex
}

type PresenceEntry struct {
    NodeID        NodeID
    Role          proto.NodeRole
    FirstSeen     time.Time
    LastSeen      time.Time
    State         PresenceState

    // Optional fields
    ObservedSrcIP string
    ASN           uint32
    Region        string
    SRTT_ms       int64
}

type PresenceState int
const (
    PresenceStateRecentlySeen PresenceState = iota
    PresenceStateConnected
)

type Config struct {
    Enabled            bool          `yaml:"enabled"`
    WindowSize         time.Duration `yaml:"window_size"`
    MaxEntries         int           `yaml:"max_entries"`
    PruneInterval      time.Duration `yaml:"prune_interval"`
    IPPrivacyMode      string        `yaml:"ip_privacy_mode"`  // "disabled", "coarse", "hashed"
    CollectASN         bool          `yaml:"collect_asn"`
    CollectRegion      bool          `yaml:"collect_region"`
    CollectRTT         bool          `yaml:"collect_rtt"`
    MaxEntriesPerReport int          `yaml:"max_entries_per_report"`
}

func DefaultConfig() *Config {
    return &Config{
        Enabled:             false,  // Disabled by default
        WindowSize:          10 * time.Minute,
        MaxEntries:          10000,
        PruneInterval:       1 * time.Minute,
        IPPrivacyMode:       "coarse",
        CollectASN:          false,
        CollectRegion:       false,
        CollectRTT:          false,
        MaxEntriesPerReport: 5000,
    }
}
```

#### Tests
- Proto encoding/decoding roundtrip
- Config validation
- Type conversions (proto ↔ internal)

#### Acceptance Criteria
- [x] Protobuf compiles with protoc
- [x] Generated Go code has no lint errors
- [x] Config defaults match specification
- [x] Type conversions preserve all fields

---

### PR-2: Exit Presence Store
**Duration**: 4-5 days
**Dependencies**: PR-1

#### Files to Create
```
core/observability/presence_store.go    (350 lines)
core/observability/presence_store_test.go (280 lines)
core/observability/report.go            (200 lines)
core/observability/report_test.go       (150 lines)
```

#### Presence Store Implementation

**presence_store.go**:
```go
func NewPresenceStore(config *Config, exitNodeID NodeID, identityKey ed25519.PrivateKey) *PresenceStore {
    return &PresenceStore{
        entries:      make(map[NodeID]*PresenceEntry),
        windowSize:   config.WindowSize,
        maxEntries:   config.MaxEntries,
        config:       config,
        exitNodeID:   exitNodeID,
        identityKey:  identityKey,
    }
}

// Event handlers (called by Module 2 hooks)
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
        ps.evictIfNeeded()
    }

    entry.LastSeen = time.Now()
    entry.State = PresenceStateConnected

    // Privacy-aware IP collection
    if ps.config.IPPrivacyMode != "disabled" {
        entry.ObservedSrcIP = ps.coarseIP(srcIP)
    }

    // Optional fields
    if ps.config.CollectASN {
        entry.ASN = lookupASN(srcIP)
    }
    if ps.config.CollectRegion {
        entry.Region = lookupRegion(srcIP)
    }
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

    if !ps.config.CollectRTT {
        return
    }

    if entry, ok := ps.entries[nodeID]; ok {
        entry.SRTT_ms = srtt.Milliseconds()
    }
}

// TTL-based eviction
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

// Capacity-based eviction
func (ps *PresenceStore) evictIfNeeded() {
    if len(ps.entries) <= ps.maxEntries {
        return
    }

    // Evict oldest LastSeen entries (10% buffer)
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

    toRemove := len(ps.entries) - ps.maxEntries + (ps.maxEntries / 10)
    for i := 0; i < toRemove && i < len(sorted); i++ {
        delete(ps.entries, sorted[i].nodeID)
    }
}

// IP privacy
func (ps *PresenceStore) coarseIP(ip net.IP) string {
    switch ps.config.IPPrivacyMode {
    case "disabled":
        return ""
    case "coarse":
        if ipv4 := ip.To4(); ipv4 != nil {
            return fmt.Sprintf("%d.%d.%d.0/24", ipv4[0], ipv4[1], ipv4[2])
        }
        return ip.Mask(net.CIDRMask(48, 128)).String()
    case "hashed":
        hash := sha256.Sum256(ip)
        return hex.EncodeToString(hash[:8])
    default:
        return ""
    }
}

// Periodic pruner
func (ps *PresenceStore) RunPruner(ctx context.Context) {
    ticker := time.NewTicker(ps.config.PruneInterval)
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

**report.go**:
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

    // Sign report
    if err := ps.signReport(report); err != nil {
        return nil, err
    }

    return report, nil
}

func (ps *PresenceStore) signReport(report *proto.PresenceReport) error {
    canonicalBytes := canonicalizeReport(report)
    hash := sha256.Sum256(canonicalBytes)
    signature := ed25519.Sign(ps.identityKey, hash[:])
    report.Signature = signature
    return nil
}

func canonicalizeReport(report *proto.PresenceReport) []byte {
    reportCopy := proto.Clone(report).(*proto.PresenceReport)
    reportCopy.Signature = nil

    bytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(reportCopy)
    if err != nil {
        panic("canonical encoding failed")
    }

    return bytes
}
```

#### Tests
- `TestPresenceStore_TTLEviction`
- `TestPresenceStore_CapacityEviction`
- `TestPresenceStore_SessionUpDown`
- `TestPresenceStore_RTTUpdate`
- `TestPresenceStore_IPPrivacy_Disabled`
- `TestPresenceStore_IPPrivacy_Coarse`
- `TestPresenceStore_IPPrivacy_Hashed`
- `TestReport_Generation`
- `TestReport_Signature`
- `TestReport_MaxEntriesEnforced`

#### Acceptance Criteria
- [x] TTL eviction works correctly
- [x] Capacity eviction removes oldest LastSeen
- [x] IP privacy modes work as specified
- [x] Report signature verifiable
- [x] Max entries per report enforced

---

### PR-3: Exit Endpoint (HTTP/gRPC)
**Duration**: 4-5 days
**Dependencies**: PR-2

#### Files to Create
```
core/observability/endpoint.go          (280 lines)
core/observability/endpoint_test.go     (220 lines)
core/observability/ratelimit.go         (100 lines)
core/observability/ratelimit_test.go    (80 lines)
```

#### Endpoint Implementation

**endpoint.go**:
```go
type ObservabilityEndpoint struct {
    presenceStore *PresenceStore
    config        *EndpointConfig
    rateLimiter   *RateLimiter
    nonceCache    *NonceCache

    mu            sync.Mutex
}

type EndpointConfig struct {
    ListenAddr         string            `yaml:"listen_addr"`
    TLSEnabled         bool              `yaml:"tls_enabled"`
    TLSCertFile        string            `yaml:"tls_cert_file"`
    TLSKeyFile         string            `yaml:"tls_key_file"`
    TLSClientCAFile    string            `yaml:"tls_client_ca_file"`
    AllowedAdminPubKeys []string         `yaml:"allowed_admin_pubkeys"`
    MaxRequestsPerMin  int               `yaml:"max_requests_per_minute"`
}

func (oe *ObservabilityEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    // Rate limit check
    if !oe.rateLimiter.Allow() {
        http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
        return
    }

    // Decode request
    var req proto.GetPresenceReportRequest
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        http.Error(w, "Invalid request", http.StatusBadRequest)
        return
    }

    // Verify nonce (replay protection)
    nonce := [16]byte{}
    copy(nonce[:], req.AdminNonce)
    if !oe.nonceCache.Check(nonce) {
        http.Error(w, "Duplicate nonce", http.StatusBadRequest)
        return
    }

    // Optional: Verify admin signature
    if len(req.AdminSignature) > 0 {
        if !oe.verifyAdminSignature(&req) {
            http.Error(w, "Unauthorized", http.StatusUnauthorized)
            return
        }
    }

    // Generate report
    report, err := oe.presenceStore.GenerateReport(req.WindowSeconds)
    if err != nil {
        http.Error(w, "Internal error", http.StatusInternalServerError)
        return
    }

    // Return response
    resp := &proto.GetPresenceReportResponse{
        Report: report,
    }

    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(resp)
}

func (oe *ObservabilityEndpoint) verifyAdminSignature(req *proto.GetPresenceReportRequest) bool {
    // Check if admin pubkey is in allowed list
    for _, pubkeyHex := range oe.config.AllowedAdminPubKeys {
        pubkey, err := hex.DecodeString(pubkeyHex)
        if err != nil {
            continue
        }

        // Verify signature
        canonicalReq := canonicalizeRequest(req)
        hash := sha256.Sum256(canonicalReq)
        if ed25519.Verify(pubkey, hash[:], req.AdminSignature) {
            return true
        }
    }

    return false
}

func (oe *ObservabilityEndpoint) Start(ctx context.Context) error {
    mux := http.NewServeMux()
    mux.HandleFunc("/presence_report", oe.ServeHTTP)

    server := &http.Server{
        Addr:    oe.config.ListenAddr,
        Handler: mux,
    }

    if oe.config.TLSEnabled {
        // Load TLS config
        tlsConfig, err := loadTLSConfig(oe.config)
        if err != nil {
            return err
        }
        server.TLSConfig = tlsConfig

        go server.ListenAndServeTLS("", "")
    } else {
        go server.ListenAndServe()
    }

    <-ctx.Done()
    return server.Shutdown(context.Background())
}
```

**ratelimit.go**:
```go
type RateLimiter struct {
    limiter *rate.Limiter
}

func NewRateLimiter(requestsPerMin int) *RateLimiter {
    // Convert to per-second rate
    perSec := float64(requestsPerMin) / 60.0
    burst := requestsPerMin / 6  // 10-second burst

    return &RateLimiter{
        limiter: rate.NewLimiter(rate.Limit(perSec), burst),
    }
}

func (rl *RateLimiter) Allow() bool {
    return rl.limiter.Allow()
}
```

**NonceCache**:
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

#### Tests
- `TestEndpoint_RateLimitEnforced`
- `TestEndpoint_NonceReplayRejected`
- `TestEndpoint_AdminSignatureVerified`
- `TestEndpoint_UnauthorizedAdminRejected`
- `TestEndpoint_ValidRequest`

#### Acceptance Criteria
- [x] Rate limit enforced (max requests/min)
- [x] Nonce replay protection works
- [x] Admin signature verification (optional)
- [x] Returns signed report
- [x] Endpoint listens on configured address

---

### PR-4: Admin Poller & TUI
**Duration**: 5-6 days
**Dependencies**: PR-3, Module 1 (AdminState)

#### Files to Create
```
cmd/admin-tool/observability/poller.go       (320 lines)
cmd/admin-tool/observability/report_store.go (280 lines)
cmd/admin-tool/observability/tui.go          (250 lines)
cmd/admin-tool/observability/poller_test.go  (200 lines)
```

#### Admin Poller Implementation

**poller.go**:
```go
type AdminPoller struct {
    config        *PollerConfig
    exitTargets   []ExitTarget
    reportStore   *ReportStore
    verifier      *ReportVerifier
    httpClient    *http.Client

    mu            sync.Mutex
}

type ExitTarget struct {
    ExitNodeID     NodeID
    Endpoint       string
    IdentityPubKey ed25519.PublicKey
}

type PollerConfig struct {
    PollInterval   time.Duration
    RequestTimeout time.Duration
    WindowSeconds  int64
}

func (ap *AdminPoller) Run(ctx context.Context) {
    ticker := time.NewTicker(ap.config.PollInterval)
    defer ticker.Stop()

    // Initial poll
    ap.pollAllExits(ctx)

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
    req := &proto.GetPresenceReportRequest{
        Proto:         0x0003,
        WindowSeconds: ap.config.WindowSeconds,
        Timestamp:     time.Now().UnixNano(),
        AdminNonce:    generateNonce(),
    }

    // HTTP POST request
    reqBytes, _ := json.Marshal(req)
    httpReq, _ := http.NewRequestWithContext(ctx, "POST", target.Endpoint+"/presence_report", bytes.NewReader(reqBytes))
    httpReq.Header.Set("Content-Type", "application/json")

    resp, err := ap.httpClient.Do(httpReq)
    if err != nil {
        log.Warn("Failed to poll exit", "exit_id", target.ExitNodeID, "error", err)
        ap.reportStore.RecordPollFailure(target.ExitNodeID)
        return
    }
    defer resp.Body.Close()

    // Decode response
    var prResp proto.GetPresenceReportResponse
    if err := json.NewDecoder(resp.Body).Decode(&prResp); err != nil {
        log.Error("Failed to decode response", "error", err)
        return
    }

    // Verify signature
    report := prResp.Report
    if !ap.verifier.Verify(report, target.IdentityPubKey) {
        log.Error("Invalid signature from exit", "exit_id", target.ExitNodeID)
        return
    }

    // Check freshness
    reportAge := time.Since(time.Unix(0, report.GeneratedAt))
    if reportAge > 2*time.Minute {
        log.Warn("Stale report", "exit_id", target.ExitNodeID, "age", reportAge)
        return
    }

    // Merge report
    ap.reportStore.MergeReport(report)
    ap.reportStore.RecordPollSuccess(target.ExitNodeID)
}
```

**report_store.go**:
```go
type ReportStore struct {
    merged        map[NodeID]*MergedPresence
    lastPoll      map[NodeID]time.Time
    pollFailures  map[NodeID]int

    mu            sync.RWMutex
}

type MergedPresence struct {
    NodeID        NodeID
    Role          proto.NodeRole
    FirstSeen     time.Time
    LastSeen      time.Time
    State         PresenceState
    SeenByExits   []NodeID

    RegionSet     map[string]bool
    ASNSet        map[uint32]bool
}

func (rs *ReportStore) MergeReport(report *proto.PresenceReport) {
    rs.mu.Lock()
    defer rs.mu.Unlock()

    exitNodeID := NodeID(report.ExitId)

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
            // Merge: min FirstSeen, max LastSeen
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

            // If any exit reports Connected, state = Connected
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
        Timestamp:  time.Now(),
        TotalNodes: len(rs.merged),
        ByRole:     make(map[proto.NodeRole]int),
        ByRegion:   make(map[string]int),
        ByASN:      make(map[uint32]int),
        ExitHealth: make(map[NodeID]*ExitHealth),
    }

    for _, merged := range rs.merged {
        snapshot.ByRole[merged.Role]++
        for region := range merged.RegionSet {
            snapshot.ByRegion[region]++
        }
        for asn := range merged.ASNSet {
            snapshot.ByASN[asn]++
        }
    }

    for exitID, lastPoll := range rs.lastPoll {
        health := &ExitHealth{
            ExitNodeID: exitID,
            LastPoll:   lastPoll,
            PollAge:    time.Since(lastPoll),
            Healthy:    time.Since(lastPoll) < 2*time.Minute,
            Failures:   rs.pollFailures[exitID],
        }
        snapshot.ExitHealth[exitID] = health
    }

    return snapshot
}
```

**tui.go**:
```go
func DisplayPresenceSnapshot(snapshot *PresenceSnapshot) {
    // Clear screen
    fmt.Print("\033[H\033[2J")

    fmt.Println("╔════════════════════════════════════════════════════════╗")
    fmt.Println("║  MESHX Observability - Presence Dashboard             ║")
    fmt.Println("╠════════════════════════════════════════════════════════╣")
    fmt.Printf("║  Timestamp: %-42s ║\n", snapshot.Timestamp.Format(time.RFC3339))
    fmt.Println("╚════════════════════════════════════════════════════════╝")

    // Nodes by role
    fmt.Println("\n┌─ Nodes Observed (Last 10 minutes) ─────────────────────┐")
    fmt.Printf("│ Total:   %5d                                          │\n", snapshot.TotalNodes)
    fmt.Printf("│ Clients: %5d                                          │\n", snapshot.ByRole[proto.NodeRole_NODE_ROLE_CLIENT])
    fmt.Printf("│ Relays:  %5d                                          │\n", snapshot.ByRole[proto.NodeRole_NODE_ROLE_RELAY])
    fmt.Printf("│ Exits:   %5d                                          │\n", snapshot.ByRole[proto.NodeRole_NODE_ROLE_EXIT])
    fmt.Println("└────────────────────────────────────────────────────────┘")

    // Exit health
    fmt.Println("\n┌─ Exit Health ──────────────────────────────────────────┐")
    for exitID, health := range snapshot.ExitHealth {
        status := "✓ Healthy"
        if !health.Healthy {
            status = "✗ Unhealthy"
        }
        fmt.Printf("│ %s %s (age: %s, failures: %d)\n",
            status, exitID.String()[:16], health.PollAge.Round(time.Second), health.Failures)
    }
    fmt.Println("└────────────────────────────────────────────────────────┘")

    // Region histogram
    if len(snapshot.ByRegion) > 0 {
        fmt.Println("\n┌─ Regions ──────────────────────────────────────────────┐")
        for region, count := range snapshot.ByRegion {
            fmt.Printf("│ %-15s: %5d                                 │\n", region, count)
        }
        fmt.Println("└────────────────────────────────────────────────────────┘")
    }

    fmt.Println("\n[Press Ctrl+C to exit]")
}

func RunTUI(ctx context.Context, poller *AdminPoller) {
    ticker := time.NewTicker(5 * time.Second)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            snapshot := poller.reportStore.GetSnapshot()
            DisplayPresenceSnapshot(snapshot)
        case <-ctx.Done():
            return
        }
    }
}
```

#### Tests
- `TestPoller_PollAllExits`
- `TestPoller_SignatureVerificationFailure`
- `TestPoller_StaleReportRejected`
- `TestReportStore_Merge_FirstSeenMin`
- `TestReportStore_Merge_LastSeenMax`
- `TestReportStore_Merge_SeenByExitsSetUnion`
- `TestReportStore_Merge_StateConnectedIfAny`

#### Acceptance Criteria
- [x] Poller polls all exits in parallel
- [x] Signature verification works
- [x] Stale reports rejected
- [x] Merge logic correct (min FirstSeen, max LastSeen, set union)
- [x] TUI displays snapshot correctly
- [x] Exit health tracked

---

## MODULE 2 INTEGRATION (MINIMAL HOOKS)

### Files to Modify

**core/dataplane/flow.go** (+30 lines):
```go
// Add observability hooks interface
type ObservabilityHooks interface {
    OnNeighborSessionUp(nodeID NodeID, role proto.NodeRole, srcIP net.IP)
    OnNeighborSessionDown(nodeID NodeID)
    OnRTTUpdate(nodeID NodeID, srtt time.Duration)
}

// Add optional hooks field
type FlowManager struct {
    // ... existing fields
    obsHooks ObservabilityHooks  // nil if disabled
}

// Emit events (ONLY if Exit mode)
if fm.role == proto.NodeRole_NODE_ROLE_EXIT && fm.obsHooks != nil {
    fm.obsHooks.OnNeighborSessionUp(nodeID, role, srcIP)
}
```

**core/dataplane/pathset.go** (+15 lines):
```go
type PathSet struct {
    // ... existing fields
    obsHooks ObservabilityHooks  // nil if disabled
}

// Emit RTT updates
func (ps *PathSet) OnRTTUpdate(pathID uint32, health *PathHealth) {
    if ps.obsHooks != nil {
        // Only emit if connected (avoid noise)
        if health.connected {
            ps.obsHooks.OnRTTUpdate(health.RemoteNodeID, health.RTT_EWMA)
        }
    }
}
```

**cmd/exit/main.go** (+40 lines):
```go
func main() {
    // ... existing setup

    var obsHooks observability.ObservabilityHooks

    if config.Observability.Enabled {
        // Create presence store
        presenceStore := observability.NewPresenceStore(
            config.Observability,
            nodeID,
            identityKey,
        )

        // Start endpoint
        endpoint := observability.NewObservabilityEndpoint(presenceStore, config.Observability.Endpoint)
        go endpoint.Start(ctx)

        // Start pruner
        go presenceStore.RunPruner(ctx)

        obsHooks = presenceStore
    }

    // Pass hooks to dataplane
    flowManager := dataplane.NewFlowManager(config.Dataplane, obsHooks)
}
```

**Zero overhead when disabled** (obsHooks = nil, no event emission).

---

## TESTING STRATEGY

### Unit Tests (25+ tests)

**PR-1** (5 tests):
- Proto encoding/decoding
- Config validation

**PR-2** (12 tests):
- PresenceStore TTL eviction
- PresenceStore capacity eviction
- Session up/down tracking
- RTT update tracking
- IP privacy modes (disabled, coarse, hashed)
- Report generation
- Report signature
- Max entries enforced

**PR-3** (8 tests):
- Rate limit enforcement
- Nonce replay protection
- Admin signature verification
- Unauthorized admin rejected
- Valid request

**PR-4** (8 tests):
- Poller parallel polling
- Signature verification failure
- Stale report rejected
- Merge correctness (FirstSeen min, LastSeen max)
- Merge set union (SeenByExits)
- State merge (Connected if any)

### Integration Tests (2 scenarios)

**Scenario 1: End-to-End Poll**:
```go
func TestObservability_E2E(t *testing.T) {
    // Start Exit with observability enabled
    exit := startExitWithObservability(t)

    // Simulate neighbor session
    exit.OnNeighborSessionUp(clientNodeID, proto.NodeRole_NODE_ROLE_CLIENT, net.ParseIP("1.2.3.4"))

    // Admin polls
    admin := NewAdminPoller(config)
    admin.pollExit(context.Background(), exitTarget)

    // Verify presence
    snapshot := admin.reportStore.GetSnapshot()
    assert.Equal(t, 1, snapshot.TotalNodes)
    assert.Equal(t, 1, snapshot.ByRole[proto.NodeRole_NODE_ROLE_CLIENT])
}
```

**Scenario 2: Multi-Exit Merge**:
```go
func TestObservability_MultiExitMerge(t *testing.T) {
    // Start 2 Exits
    exit1 := startExitWithObservability(t)
    exit2 := startExitWithObservability(t)

    // Same client connects to both
    exit1.OnNeighborSessionUp(clientNodeID, proto.NodeRole_NODE_ROLE_CLIENT, ip1)
    time.Sleep(1 * time.Second)
    exit2.OnNeighborSessionUp(clientNodeID, proto.NodeRole_NODE_ROLE_CLIENT, ip2)

    // Admin polls both
    admin := NewAdminPoller(config)
    admin.pollExit(ctx, exitTarget1)
    admin.pollExit(ctx, exitTarget2)

    // Verify merged
    snapshot := admin.reportStore.GetSnapshot()
    assert.Equal(t, 1, snapshot.TotalNodes)
    merged := admin.reportStore.merged[clientNodeID]
    assert.Len(t, merged.SeenByExits, 2)
}
```

### Security Tests (3 scenarios)

**Test 1: Rate Limit**:
```go
func TestEndpoint_RateLimit(t *testing.T) {
    endpoint := NewObservabilityEndpoint(presenceStore, config)

    // Send 100 requests in 1 second
    success := 0
    for i := 0; i < 100; i++ {
        _, err := endpoint.GetPresenceReport(req)
        if err == nil {
            success++
        }
    }

    // Verify rate limited (max 60/min)
    assert.LessOrEqual(t, success, 70)
}
```

**Test 2: Unauthorized Admin**:
```go
func TestEndpoint_UnauthorizedAdmin(t *testing.T) {
    endpoint := NewObservabilityEndpoint(presenceStore, config)

    // Unknown admin key
    req.AdminSignature = signWithUnknownKey(req)

    _, err := endpoint.GetPresenceReport(req)
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "unauthorized")
}
```

**Test 3: Forbidden Fields**:
```go
func TestPresenceEntry_NoForbiddenFields(t *testing.T) {
    entry := &proto.PresenceEntry{}

    // Reflection check
    val := reflect.ValueOf(entry).Elem()
    for i := 0; i < val.NumField(); i++ {
        fieldName := val.Type().Field(i).Name

        forbidden := []string{"Payload", "Destination", "BytesSent", "BytesReceived", "FullIP"}
        for _, f := range forbidden {
            assert.NotContains(t, fieldName, f)
        }
    }
}
```

---

## TIMELINE ESTIMATE

| PR | Duration | Team Size | Dependencies |
|----|----------|-----------|--------------|
| PR-1: Protobuf & Types | 2 days | 1 dev | None |
| PR-2: Presence Store | 4-5 days | 1 dev | PR-1 |
| PR-3: Exit Endpoint | 4-5 days | 1 dev | PR-2 |
| PR-4: Admin Poller | 5-6 days | 1-2 devs | PR-3, Module 1 |

**Total**: ~15-18 developer-days (2-3 weeks with 1-2 devs)

---

## FINAL ACCEPTANCE CHECKLIST

### Functional Requirements
- [ ] Exit presence store tracks sessions
- [ ] TTL eviction works (10-minute window)
- [ ] Capacity eviction works (10k max entries)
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

### Security Requirements
- [ ] Rate limit enforced (60 req/min)
- [ ] Nonce replay protection
- [ ] Admin signature verification (if enabled)
- [ ] Unauthorized admins rejected
- [ ] Local-only endpoint by default

### Non-Functional Requirements
- [ ] Zero overhead when disabled
- [ ] Module 2 unchanged (only event hooks added)
- [ ] Network operates identically with observability disabled
- [ ] No blocking operations on dataplane

### Testing Requirements
- [ ] 25+ unit tests passing
- [ ] 2 integration tests passing
- [ ] 3 security tests passing
- [ ] Forbidden field reflection test passing

---

## NEXT STEPS

1. **Review and Approve Plan**
2. **Begin PR-1**: Protobuf definitions (2 days)
3. **PR-2**: Presence store (4-5 days)
4. **PR-3**: Exit endpoint (4-5 days)
5. **PR-4**: Admin poller + TUI (5-6 days)
6. **Module 2 Integration**: Add event hooks (minimal, <50 lines)
7. **Documentation**: Update runbooks with observability section
8. **Deploy**: Disabled by default, opt-in for testing

---

**END OF OBSERVABILITY IMPLEMENTATION PLAN**
