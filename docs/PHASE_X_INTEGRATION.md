# Phase X Integration Guide

**Purpose**: Integrate Phase X invariant checks, diagnostics, and chaos hooks into production MESHX node implementation.

---

## Overview

Phase X deliverables are currently standalone components. This guide shows how to integrate them into the actual MESHX node runtime for production operation.

**Integration Steps**:
1. Hook invariant engine into node lifecycle
2. Add diagnostic event emission
3. Wire chaos hooks for testing
4. Enable runtime invariant checking
5. Expose diagnostic CLI

---

## 1. Invariant Engine Integration

### Initialize Engine on Node Startup

**File**: `cmd/relay/main.go` (or `client`/`exit`)

```go
package main

import (
    "github.com/iRavenIO/MESHX/internal/crypto"
    "github.com/iRavenIO/MESHX/internal/invariants"
    "go.uber.org/zap"
)

func main() {
    // ... existing setup ...

    // Generate or load identity
    identityKey, err := crypto.LoadIdentityKey("data/identity.key")
    if err != nil {
        log.Fatal("failed to load identity", zap.Error(err))
    }
    nodeID := crypto.DeriveNodeID(identityKey.PublicKey)

    // Initialize invariant engine
    invEngine := invariants.NewEngine(nodeID, logger)

    // Register violation handler for production monitoring
    invEngine.RegisterHandler(func(v *invariants.Violation) {
        // Log critical violations
        logger.Error("INVARIANT VIOLATION",
            zap.String("type", v.Type.String()),
            zap.String("reason", v.Reason),
            zap.String("message", v.Message),
            zap.Any("context", v.Context),
        )

        // Emit metric
        metrics.InvariantViolations.WithLabelValues(
            v.Type.String(),
            v.Reason,
        ).Inc()

        // For CRITICAL violations, may want to trigger alerts
        if v.Type.IsCritical() {
            alerting.TriggerAlert("invariant_violation", v)
        }
    })

    // Pass to node components
    node := &Node{
        ID:              nodeID,
        InvariantEngine: invEngine,
        // ... other fields ...
    }

    // ... rest of main ...
}
```

### Hook Checks into Node Operations

**File**: `internal/membership/neighbor.go`

```go
type NeighborManager struct {
    invariants *invariants.Engine
    // ... existing fields ...
}

func (nm *NeighborManager) AddNeighbor(nodeID crypto.NodeID, session *Session) error {
    // Check auth boundary before accepting neighbor
    if !nm.invariants.CheckAuthBoundary(nodeID, nm.adminState) {
        return fmt.Errorf("auth boundary violation: node %s not authorized", nodeID)
    }

    // ... existing logic ...

    return nil
}

func (nm *NeighborManager) ProcessRevocation(revokeMsg *RevokeNode) {
    // Check self-revocation
    if !nm.invariants.CheckSelfRevocation(revokeMsg.TargetNodeID, "admin_update") {
        // CRITICAL: Someone trying to revoke us!
        nm.logger.Error("SELF REVOCATION ATTEMPT BLOCKED")
        return
    }

    // ... existing revocation logic ...
}
```

**File**: `internal/gossip/fanout.go`

```go
type GossipQueue struct {
    invariants *invariants.Engine
    p0Queue    []Message
    p1Queue    []Message
    p2Queue    []Message
    // ... existing fields ...
}

func (gq *GossipQueue) Enqueue(msg Message, priority Priority) error {
    var targetQueue *[]Message
    switch priority {
    case P0:
        targetQueue = &gq.p0Queue
    case P1:
        targetQueue = &gq.p1Queue
    case P2:
        targetQueue = &gq.p2Queue
    }

    // Check bounded resources before enqueueing
    if !gq.invariants.CheckGossipQueueSize(len(*targetQueue)) {
        // Queue at limit, apply backpressure
        return fmt.Errorf("gossip queue full: %d messages", len(*targetQueue))
    }

    *targetQueue = append(*targetQueue, msg)
    return nil
}

func (gq *GossipQueue) Send(neighbor *Neighbor) {
    // Always prioritize P0 (control plane)
    if len(gq.p0Queue) > 0 {
        msg := gq.p0Queue[0]
        gq.p0Queue = gq.p0Queue[1:]

        // Check that P0 is actually sent (not dropped by hooks)
        if err := neighbor.Send(msg); err != nil {
            // P0 message failed - check control plane priority invariant
            gq.invariants.CheckControlPlanePriority(
                true,  // wasDropped
                "P0",  // priority
                "send_failed: " + err.Error(),
            )
        }
        return
    }

    // ... P1, P2 handling ...
}
```

**File**: `internal/transport/session.go`

```go
type SessionManager struct {
    invariants *invariants.Engine
    sessions   map[crypto.NodeID]*Session
    // ... existing fields ...
}

func (sm *SessionManager) Dial(target crypto.NodeID) (*Session, error) {
    // Check dial rate limit
    recentDials := sm.getDialAttemptsLastMinute()
    if !sm.invariants.CheckDialRate(len(recentDials)) {
        return nil, fmt.Errorf("dial rate limit exceeded: %d/min", len(recentDials))
    }

    // ... existing dial logic ...

    return session, nil
}

func (sm *SessionManager) RecordStateChange(from, to string, reason string) {
    // Check oscillation
    recentChanges := sm.getRecentStateChanges()
    timestamps := make([]time.Time, len(recentChanges))
    for i, c := range recentChanges {
        timestamps[i] = c.Timestamp
    }

    if !sm.invariants.CheckStateChangeRate(timestamps) {
        sm.logger.Warn("oscillation detected",
            zap.Int("changes", len(timestamps)),
            zap.String("from", from),
            zap.String("to", to),
        )
    }

    // ... existing state change logic ...
}
```

---

## 2. Diagnostic Events Integration

### Initialize Event Timeline

**File**: `cmd/relay/main.go`

```go
import (
    "github.com/iRavenIO/MESHX/internal/diagnostics"
)

func main() {
    // ... existing setup ...

    // Initialize diagnostics
    eventTimeline := diagnostics.NewEventTimeline(10000) // 10k event capacity
    stateDumper := diagnostics.NewStateDumper()

    // Register state providers
    stateDumper.RegisterProvider("membership", neighborManager)
    stateDumper.RegisterProvider("gossip", gossipQueue)
    stateDumper.RegisterProvider("transport", sessionManager)
    stateDumper.RegisterProvider("dataplane", flowManager)

    node := &Node{
        EventTimeline: eventTimeline,
        StateDumper:   stateDumper,
        // ... other fields ...
    }

    // ... rest of main ...
}
```

### Emit Events from Components

**File**: `internal/membership/neighbor.go`

```go
func (nm *NeighborManager) AddNeighbor(nodeID crypto.NodeID, session *Session) error {
    // Emit event
    nm.events.Record(diagnostics.Event{
        Type:      diagnostics.EventMembershipChange,
        Component: "membership",
        FromState: "none",
        ToState:   "connected",
        Reason:    "handshake_complete",
        Context: map[string]interface{}{
            "node_id": nodeID.String(),
            "role":    session.Role,
        },
    })

    // ... existing logic ...
}

func (nm *NeighborManager) HandleFailure(nodeID crypto.NodeID, reason string) {
    nm.events.Record(diagnostics.Event{
        Type:      diagnostics.EventHealthChange,
        Component: "membership",
        FromState: "alive",
        ToState:   "suspected",
        Reason:    reason,
        Context: map[string]interface{}{
            "node_id": nodeID.String(),
        },
        SamplingLevel: diagnostics.SamplingHigh, // Sample 1/10
    })

    // ... existing failure handling ...
}
```

**File**: `internal/dataplane/flow.go`

```go
func (fm *FlowManager) SetupFlow(exitID crypto.NodeID, dest string) (*Flow, error) {
    // Emit event (sampled - not every flow needs logging)
    fm.events.Record(diagnostics.Event{
        Type:      diagnostics.EventFlowSetup,
        Component: "dataplane",
        FromState: "none",
        ToState:   "establishing",
        Reason:    "client_request",
        Context: map[string]interface{}{
            "exit_id": exitID.String(),
            "dest":    dest,
        },
        SamplingLevel: diagnostics.SamplingMedium, // Sample 1/100
    })

    // ... existing flow setup ...
}

func (fm *FlowManager) HandlePathDeath(pathID PathID, reason string) {
    // Always log path deaths (diagnostic value)
    fm.events.Record(diagnostics.Event{
        Type:      diagnostics.EventPathStateChange,
        Component: "multipath",
        FromState: "active",
        ToState:   "dead",
        Reason:    reason,
        Context: map[string]interface{}{
            "path_id": pathID.String(),
        },
        SamplingLevel: diagnostics.SamplingAlways,
    })

    // ... existing path death handling ...
}
```

### Implement State Providers

**File**: `internal/membership/neighbor.go`

```go
func (nm *NeighborManager) GetState(ctx context.Context) interface{} {
    nm.mu.RLock()
    defer nm.mu.RUnlock()

    neighbors := make([]map[string]interface{}, 0, len(nm.neighbors))
    for nodeID, neighbor := range nm.neighbors {
        neighbors = append(neighbors, map[string]interface{}{
            "node_id":      nodeID.String(),
            "role":         neighbor.Role,
            "state":        neighbor.State,
            "last_ping":    neighbor.LastPing,
            "reputation":   neighbor.Reputation,
        })
    }

    return map[string]interface{}{
        "neighbor_count": len(nm.neighbors),
        "target_degree":  nm.targetDegree,
        "max_degree":     nm.maxDegree,
        "neighbors":      neighbors,
    }
}
```

---

## 3. Chaos Hooks Integration

Chaos hooks are for TESTING only. Enable via build tag or environment variable.

**File**: `internal/gossip/fanout.go`

```go
type GossipQueue struct {
    // ... existing fields ...

    // Chaos testing hook (nil in production)
    chaosHook *ChaosGossipHook
}

func (gq *GossipQueue) Send(neighbor *Neighbor) {
    // Apply chaos hook if present (testing only)
    if gq.chaosHook != nil {
        if gq.chaosHook.ShouldDropP0() {
            // Drop P0 message (for S3 gossip attack testing)
            return
        }
        if gq.chaosHook.ShouldSpamClaims() {
            // Inject spam claims (for S3 testing)
            gq.injectSpamClaims(neighbor)
        }
    }

    // ... normal send logic ...
}
```

**File**: `internal/transport/session.go`

```go
func (sm *SessionManager) Dial(target crypto.NodeID) (*Session, error) {
    // Apply chaos hook if present
    if sm.chaosHook != nil {
        delay, jitter := sm.chaosHook.GetDelay()
        if delay > 0 {
            // Add artificial delay (for S1 latency testing)
            time.Sleep(delay + time.Duration(rand.Int63n(int64(jitter))))
        }
        if sm.chaosHook.ShouldDrop() {
            // Simulate packet loss
            return nil, fmt.Errorf("chaos: packet dropped")
        }
    }

    // ... normal dial logic ...
}
```

**Enable via build tag**:

```go
//go:build chaos
// +build chaos

package gossip

type ChaosGossipHook struct {
    // ... hook implementation ...
}
```

Build with chaos support:
```bash
go build -tags chaos cmd/relay/main.go
```

---

## 4. Runtime Configuration

**File**: `config/defaults.yaml`

```yaml
# Invariant engine configuration
invariants:
  enabled: true

  # Bounded resources
  gossip_queue_limit: 10000
  zombie_buffer_limit: 100
  retry_queue_limit: 1000
  session_table_limit: 1000
  path_cache_limit: 100

  # Rate limits (per minute)
  max_dials_per_minute: 60
  max_reconnects_per_minute: 30
  max_probes_per_minute: 120

  # Oscillation prevention
  max_state_changes_per_window: 5
  state_change_window_seconds: 60

  # Forward secrecy
  max_key_age_hours: 24

# Diagnostics configuration
diagnostics:
  enabled: true
  event_capacity: 10000
  default_sampling: medium  # always, high, medium, low

  # Component-specific sampling
  sampling_overrides:
    membership: high
    dataplane: medium
    gossip: low

# Chaos testing (disabled in production)
chaos:
  enabled: false
```

**File**: `internal/config/config.go`

```go
type Config struct {
    Invariants InvariantsConfig `yaml:"invariants"`
    Diagnostics DiagnosticsConfig `yaml:"diagnostics"`
    Chaos ChaosConfig `yaml:"chaos"`
}

func (n *Node) ApplyConfig(cfg *Config) {
    // Configure invariant engine
    n.InvariantEngine.SetGossipQueueLimit(cfg.Invariants.GossipQueueLimit)
    n.InvariantEngine.SetMaxDialsPerMinute(cfg.Invariants.MaxDialsPerMinute)
    // ... other invariant limits ...

    // Configure diagnostics
    n.EventTimeline.SetDefaultSampling(cfg.Diagnostics.DefaultSampling)

    // Enable/disable chaos (testing only)
    if cfg.Chaos.Enabled {
        n.EnableChaosHooks()
    }
}
```

---

## 5. Diagnostic CLI Exposure

### Add RPC Endpoints

**File**: `internal/rpc/diagnostics.go`

```go
type DiagnosticsService struct {
    node *Node
}

func (ds *DiagnosticsService) DumpState(ctx context.Context, req *DumpStateRequest) (*DumpStateResponse, error) {
    state := ds.node.StateDumper.Dump(ctx)

    var output string
    if req.Format == "json" {
        jsonBytes, _ := json.MarshalIndent(state, "", "  ")
        output = string(jsonBytes)
    } else {
        output = ds.node.StateDumper.DumpText(ctx)
    }

    return &DumpStateResponse{Output: output}, nil
}

func (ds *DiagnosticsService) GetEvents(ctx context.Context, req *GetEventsRequest) (*GetEventsResponse, error) {
    query := diagnostics.EventQuery{
        Limit:     req.Limit,
        Component: req.Component,
        EventType: req.EventType,
    }

    events := ds.node.EventTimeline.Query(ctx, query)
    return &GetEventsResponse{Events: events}, nil
}

func (ds *DiagnosticsService) WhyDegraded(ctx context.Context, req *WhyDegradedRequest) (*WhyResponse, error) {
    reason := ds.node.EventTimeline.WhyDegraded(ctx)
    return &WhyResponse{Reason: reason}, nil
}
```

### Update meshx-diag CLI

**File**: `cmd/meshx-diag/main.go`

```go
func main() {
    // Connect to local node via Unix socket or HTTP
    client := rpc.NewDiagnosticsClient("unix:///var/run/meshx/diag.sock")

    rootCmd := &cobra.Command{Use: "meshx-diag"}

    rootCmd.AddCommand(&cobra.Command{
        Use:   "dump",
        Short: "Dump node state",
        Run: func(cmd *cobra.Command, args []string) {
            resp, err := client.DumpState(context.Background(), &DumpStateRequest{
                Format: "json",
            })
            if err != nil {
                log.Fatal(err)
            }
            fmt.Println(resp.Output)
        },
    })

    // ... other commands ...

    rootCmd.Execute()
}
```

---

## 6. Metrics Export

### Prometheus Metrics

**File**: `internal/metrics/invariants.go`

```go
var (
    InvariantViolations = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "meshx_invariant_violations_total",
            Help: "Total number of invariant violations by type and reason",
        },
        []string{"type", "reason"},
    )

    InvariantChecks = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "meshx_invariant_checks_total",
            Help: "Total number of invariant checks performed",
        },
        []string{"type", "result"},
    )

    QueueDepth = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "meshx_queue_depth",
            Help: "Current queue depth by queue type",
        },
        []string{"queue"},
    )
)

func init() {
    prometheus.MustRegister(InvariantViolations)
    prometheus.MustRegister(InvariantChecks)
    prometheus.MustRegister(QueueDepth)
}
```

### Update Invariant Engine

**File**: `internal/invariants/engine.go`

```go
func (e *Engine) CheckGossipQueueSize(currentSize int) bool {
    result := currentSize < e.gossipQueueLimit

    // Export metric
    metrics.InvariantChecks.WithLabelValues(
        "bounded_resources",
        boolToResult(result),
    ).Inc()

    if !result {
        e.recordViolation(/* ... */)
        metrics.InvariantViolations.WithLabelValues(
            "bounded_resources",
            "gossip_queue_full",
        ).Inc()
    }

    // Export current depth
    metrics.QueueDepth.WithLabelValues("gossip").Set(float64(currentSize))

    return result
}

func boolToResult(b bool) string {
    if b { return "pass" }
    return "fail"
}
```

---

## 7. Testing the Integration

### Unit Tests with Invariants

```go
func TestNeighborManager_AuthBoundary(t *testing.T) {
    logger := zap.NewNop()
    nodeID := crypto.GenerateTestNodeID()
    invEngine := invariants.NewEngine(nodeID, logger)

    nm := &NeighborManager{
        invariants: invEngine,
        adminState: newTestAdminState(),
    }

    // Try to add unauthorized neighbor
    unauthorizedID := crypto.GenerateTestNodeID()
    err := nm.AddNeighbor(unauthorizedID, testSession)

    // Should fail
    assert.Error(t, err)

    // Should have violation
    violations := invEngine.GetRecentViolations(10)
    assert.Len(t, violations, 1)
    assert.Equal(t, invariants.InvariantAuthBoundary, violations[0].Type)
}
```

### Integration Tests with Chaos

```go
//go:build chaos
// +build chaos

func TestNode_UnderNetworkPartition(t *testing.T) {
    // Start two nodes
    node1 := startTestNode(t, "node1")
    node2 := startTestNode(t, "node2")

    // Enable chaos hooks
    node1.EnableChaosHooks()
    node2.EnableChaosHooks()

    // Partition them
    node1.NetworkChaosHook.SetPartitioned(node2.ID, true)
    node2.NetworkChaosHook.SetPartitioned(node1.ID, true)

    // Wait for detection
    time.Sleep(30 * time.Second)

    // Check that both detected partition (no invariant violations)
    assert.Equal(t, 0, len(node1.InvariantEngine.GetRecentViolations(100)))
    assert.Equal(t, 0, len(node2.InvariantEngine.GetRecentViolations(100)))

    // Heal partition
    node1.NetworkChaosHook.SetPartitioned(node2.ID, false)
    node2.NetworkChaosHook.SetPartitioned(node1.ID, false)

    // Wait for recovery
    time.Sleep(60 * time.Second)

    // Should have reconnected
    assert.True(t, node1.HasNeighbor(node2.ID))
    assert.True(t, node2.HasNeighbor(node1.ID))
}
```

---

## 8. Deployment

### Docker with Diagnostics

```dockerfile
FROM golang:1.23-alpine AS builder

WORKDIR /app
COPY . .

# Build with invariants enabled
RUN go build -o meshx-relay cmd/relay/main.go
RUN go build -o meshx-diag cmd/meshx-diag/main.go

FROM alpine:latest

# Install diagnostic dependencies
RUN apk add --no-cache ca-certificates

COPY --from=builder /app/meshx-relay /usr/local/bin/
COPY --from=builder /app/meshx-diag /usr/local/bin/

# Expose diagnostic socket
VOLUME /var/run/meshx

CMD ["meshx-relay", "--config", "/etc/meshx/config.yaml"]
```

### Kubernetes with Monitoring

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: meshx-relay
  annotations:
    prometheus.io/scrape: "true"
    prometheus.io/port: "9090"
spec:
  containers:
  - name: relay
    image: meshx-relay:latest
    ports:
    - name: metrics
      containerPort: 9090
    volumeMounts:
    - name: diag-socket
      mountPath: /var/run/meshx
    livenessProbe:
      exec:
        command:
        - meshx-diag
        - dump
        - state
      initialDelaySeconds: 30
      periodSeconds: 60
  volumes:
  - name: diag-socket
    emptyDir: {}
```

---

## Summary

**Integration Checklist**:
- [ ] Initialize invariant engine on node startup
- [ ] Hook invariant checks into all critical operations
- [ ] Initialize event timeline and state dumper
- [ ] Emit diagnostic events from components
- [ ] Implement state providers for all components
- [ ] Add chaos hooks (testing builds only)
- [ ] Configure invariant limits via YAML
- [ ] Expose diagnostic RPC endpoints
- [ ] Update meshx-diag CLI to use RPC
- [ ] Export Prometheus metrics
- [ ] Add integration tests with invariants
- [ ] Update deployment with diagnostic support
- [ ] Document monitoring and alerting setup

**Result**: Production MESHX nodes with full Phase X protection - invariant enforcement, local diagnostics, and chaos testing capability.
