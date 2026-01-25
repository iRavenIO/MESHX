# MESHX API Documentation

This document provides API documentation for all MESHX internal packages.

## Package: crypto

### Identity Management

#### GenerateIdentityKey

```go
func GenerateIdentityKey() (*IdentityKey, error)
```

Generates a new Ed25519 identity key pair.

**Returns**:
- `*IdentityKey`: New identity key pair
- `error`: Error if key generation fails

**Example**:
```go
identity, err := crypto.GenerateIdentityKey()
if err != nil {
    log.Fatal(err)
}

nodeID := identity.NodeID()
pub := identity.PublicKey
```

#### DeriveNodeID

```go
func DeriveNodeID(pub ed25519.PublicKey) NodeID
```

Derives a NodeID from an Ed25519 public key.

**Parameters**:
- `pub`: Ed25519 public key (32 bytes)

**Returns**:
- `NodeID`: SHA-256 hash of the public key

**Example**:
```go
nodeID := crypto.DeriveNodeID(identity.PublicKey)
fmt.Printf("NodeID: %x\n", nodeID)
```

### Signatures

#### SignUpdate

```go
func SignUpdate(privateKey ed25519.PrivateKey, update *AdminUpdate) error
```

Signs an admin update with an Ed25519 private key.

**Parameters**:
- `privateKey`: Ed25519 private key
- `update`: Admin update to sign (signature field will be populated)

**Returns**:
- `error`: Error if signing fails

#### VerifyUpdate

```go
func VerifyUpdate(update *AdminUpdate, publicKey ed25519.PublicKey) error
```

Verifies the signature on an admin update.

**Parameters**:
- `update`: Admin update with signature
- `publicKey`: Ed25519 public key to verify against

**Returns**:
- `error`: Error if verification fails

## Package: controlplane

### AdminState Management

#### NewAdminState

```go
func NewAdminState(adminPubKey []byte, retentionWindow uint64) (*AdminState, error)
```

Creates a new admin state manager.

**Parameters**:
- `adminPubKey`: Ed25519 public key of the admin (32 bytes)
- `retentionWindow`: Number of epochs to retain

**Returns**:
- `*AdminState`: New admin state manager
- `error`: Error if invalid parameters

**Example**:
```go
adminState, err := controlplane.NewAdminState(adminPubKey, 1000)
if err != nil {
    log.Fatal(err)
}
```

#### ApplyUpdate

```go
func (s *AdminState) ApplyUpdate(update *AdminUpdate) error
```

Applies an admin update to the state.

**Parameters**:
- `update`: Admin update to apply

**Returns**:
- `error`: Error if update is invalid or cannot be applied

**Errors**:
- `ErrEpochNotMonotonic`: Epoch is not greater than max seen
- `ErrDuplicateUpdate`: Update already applied
- `ErrInvalidSignature`: Signature verification failed
- `ErrUpdateExpired`: Current time > NotAfter
- `ErrUpdateNotYetValid`: Current time < NotBefore

#### IsAuthorized

```go
func (s *AdminState) IsAuthorized(nodeID crypto.NodeID) (AuthState, error)
```

Checks if a node is authorized.

**Parameters**:
- `nodeID`: Node ID to check

**Returns**:
- `AuthState`: Authorization state (Authorized, Unauthorized, Revoked)
- `error`: Error if nodeID not found

#### GetUpdateRange

```go
func (s *AdminState) GetUpdateRange(epochFrom, epochTo uint64) []*AdminUpdate
```

Retrieves updates in a specific epoch range.

**Parameters**:
- `epochFrom`: Start epoch (inclusive)
- `epochTo`: End epoch (inclusive)

**Returns**:
- `[]*AdminUpdate`: Updates in the range

### Update Types

#### AddNodePayload

```go
type AddNodePayload struct {
    NodeID      crypto.NodeID
    Role        string
    IdentityPub ed25519.PublicKey
    RegionTag   string
    ASNTag      string
    Metadata    map[string]string
}
```

Payload for adding a node to the network.

**Fields**:
- `NodeID`: SHA-256(IdentityPub)
- `Role`: "client", "relay", or "exit"
- `IdentityPub`: Ed25519 public key
- `RegionTag`: Geographic region (optional)
- `ASNTag`: Autonomous System Number (optional)
- `Metadata`: Additional key-value pairs (optional)

## Package: membership

### Neighbor Management

#### NewNeighborManager

```go
func NewNeighborManager(targetDegree, maxDegree int, logger *zap.Logger) *NeighborManager
```

Creates a new neighbor manager.

**Parameters**:
- `targetDegree`: Target number of neighbors
- `maxDegree`: Maximum number of neighbors
- `logger`: Zap logger

**Returns**:
- `*NeighborManager`: New neighbor manager

#### AddNeighbor

```go
func (nm *NeighborManager) AddNeighbor(neighbor *Neighbor) error
```

Adds a new neighbor.

**Parameters**:
- `neighbor`: Neighbor to add

**Returns**:
- `error`: Error if degree would exceed max or neighbor already exists

#### GetHealthyNeighbors

```go
func (nm *NeighborManager) GetHealthyNeighbors() []*Neighbor
```

Returns all healthy (non-failed) neighbors.

**Returns**:
- `[]*Neighbor`: List of healthy neighbors

### Bootstrap

#### Bootstrap

```go
func Bootstrap(config *BootstrapConfig) (*BootstrapResult, error)
```

Bootstraps a node from seed nodes.

**Parameters**:
- `config`: Bootstrap configuration

**Returns**:
- `*BootstrapResult`: Admin state and contact hints
- `error`: Error if bootstrap fails

**Example**:
```go
seeds := []*SeedEndpoint{
    {
        Address: "seed1.example.com:8080",
        RegionTag: "us-west",
        ASNTag: "AS13335",
        PublicKey: seedPubKey1,
    },
    // ... more seeds
}

config := &BootstrapConfig{
    Seeds: seeds,
    AdminPubKey: adminPubKey,
    MinDiversity: 3,
    Logger: logger,
}

result, err := membership.Bootstrap(config)
if err != nil {
    log.Fatal(err)
}

// Use result.AdminState and result.ContactHints
```

## Package: dataplane

### Flow Management

#### NewFlowManager

```go
func NewFlowManager(localNodeID crypto.NodeID, role FlowRole, maxFlows int) *FlowManager
```

Creates a new flow manager.

**Parameters**:
- `localNodeID`: This node's ID
- `role`: FlowRoleClient or FlowRoleExit
- `maxFlows`: Maximum number of concurrent flows

**Returns**:
- `*FlowManager`: New flow manager

#### CreateFlow

```go
func (fm *FlowManager) CreateFlow(exitNode crypto.NodeID, dest string, mode FlowMode) (*Flow, error)
```

Creates a new flow.

**Parameters**:
- `exitNode`: Exit node ID
- `dest`: Destination address (e.g., "example.com:80")
- `mode`: FlowModeStream or FlowModeDatagram

**Returns**:
- `*Flow`: New flow
- `error`: Error if max flows reached

#### GetFlow

```go
func (fm *FlowManager) GetFlow(flowID FlowID) (*Flow, error)
```

Retrieves a flow by ID.

**Parameters**:
- `flowID`: Flow identifier

**Returns**:
- `*Flow`: Flow object
- `error`: ErrFlowNotFound if not found

### Reassembly

#### NewReassembler

```go
func NewReassembler(flowID FlowID, maxBufferChunks int) *Reassembler
```

Creates a new reassembler for out-of-order chunks.

**Parameters**:
- `flowID`: Flow identifier
- `maxBufferChunks`: Maximum chunks to buffer

**Returns**:
- `*Reassembler`: New reassembler

#### ProcessChunk

```go
func (r *Reassembler) ProcessChunk(seq uint64, payload []byte) error
```

Processes an incoming chunk.

**Parameters**:
- `seq`: Chunk sequence number
- `payload`: Chunk payload

**Returns**:
- `error`: ErrDuplicateChunk or ErrBufferFull

#### GenerateAck

```go
func (r *Reassembler) GenerateAck() *Ack
```

Generates an ACK message.

**Returns**:
- `*Ack`: ACK with cumulative ack and SACK ranges

**Example**:
```go
reassembler := dataplane.NewReassembler(flowID, 256)

// Process chunks
for i := 0; i < 5; i++ {
    payload := []byte{byte(i)}
    err := reassembler.ProcessChunk(uint64(i), payload)
    if err != nil {
        log.Printf("Failed to process chunk %d: %v", i, err)
    }
}

// Generate ACK
ack := reassembler.GenerateAck()
fmt.Printf("Cumulative ACK: %d\n", ack.CumulativeAck)
fmt.Printf("SACK ranges: %v\n", ack.SACKRanges)
```

### RED Queue

#### NewREDQueue

```go
func NewREDQueue(maxSize int) *REDQueue
```

Creates a new RED queue for active queue management.

**Parameters**:
- `maxSize`: Maximum queue size in chunks

**Returns**:
- `*REDQueue`: New RED queue

#### Enqueue

```go
func (rq *REDQueue) Enqueue(chunk *Chunk) error
```

Enqueues a chunk with RED algorithm.

**Parameters**:
- `chunk`: Chunk to enqueue

**Returns**:
- `error`: ErrQueueFull if dropped

**Behavior**:
- If avg queue < min threshold: enqueue without marking
- If avg queue >= max threshold: drop
- Otherwise: probabilistic marking/dropping based on:
  - `pb = maxP × (avg - minTh) / (maxTh - minTh)`

#### SetParameters

```go
func (rq *REDQueue) SetParameters(minTh, maxTh int, maxP, wq float64)
```

Sets RED parameters.

**Parameters**:
- `minTh`: Minimum threshold (chunks)
- `maxTh`: Maximum threshold (chunks)
- `maxP`: Maximum drop probability (0.0-1.0)
- `wq`: Queue weight for EWMA (0.0-1.0)

## Package: multipath

### Path Discovery

#### NewPathDiscovery

```go
func NewPathDiscovery(neighborManager *membership.NeighborManager, logger *zap.Logger) *PathDiscovery
```

Creates a new path discovery instance.

**Parameters**:
- `neighborManager`: Neighbor manager
- `logger`: Zap logger

**Returns**:
- `*PathDiscovery`: New path discovery

#### DiscoverPaths

```go
func (pd *PathDiscovery) DiscoverPaths(exitID crypto.NodeID, k int) ([]*Path, error)
```

Discovers k paths to an exit node.

**Parameters**:
- `exitID`: Target exit node
- `k`: Number of paths to discover

**Returns**:
- `[]*Path`: Discovered paths
- `error`: ErrNoPathsFound if no paths found

**Algorithm**:
- Performs random walks (depth=4, fanout=8)
- Deduplicates paths
- Returns up to k unique paths

### Path Cache

#### NewPathCache

```go
func NewPathCache() *PathCache
```

Creates a new path cache.

**Returns**:
- `*PathCache`: New path cache

#### AddPath

```go
func (pc *PathCache) AddPath(path *Path)
```

Adds a path to the cache.

**Parameters**:
- `path`: Path to add

**Behavior**:
- Calculates score: (BW/RTT) × (1-loss) × health
- Maintains top-3 paths per exit (sorted by score)

#### UpdateMetrics

```go
func (pc *PathCache) UpdateMetrics(pathID PathID, metrics *PathMetrics)
```

Updates metrics for a path.

**Parameters**:
- `pathID`: Path identifier
- `metrics`: New metrics

**Behavior**:
- Recalculates score
- Re-sorts paths

#### GetBestPath

```go
func (pc *PathCache) GetBestPath(exitID crypto.NodeID) (*PathState, bool)
```

Returns the best path to an exit.

**Parameters**:
- `exitID`: Exit node ID

**Returns**:
- `*PathState`: Best path (highest score, healthy)
- `bool`: True if found

### BBR Congestion Control

#### NewBBRState

```go
func NewBBRState() *BBRState
```

Creates a new BBR state.

**Returns**:
- `*BBRState`: New BBR state (initialized in Startup mode)

#### OnAck

```go
func (bbr *BBRState) OnAck(delivered uint64, rtt time.Duration, now time.Time)
```

Processes an acknowledgment.

**Parameters**:
- `delivered`: Total chunks delivered so far
- `rtt`: Round-trip time for this ACK
- `now`: Current time

**Behavior**:
- Updates delivery rate (BtlBw)
- Updates RTprop (min RTT)
- Advances state machine
- Updates pacing rate and cwnd

#### GetPacingRate

```go
func (bbr *BBRState) GetPacingRate() float64
```

Returns the current pacing rate.

**Returns**:
- `float64`: Pacing rate in bytes/second

#### GetCwnd

```go
func (bbr *BBRState) GetCwnd() float64
```

Returns the current congestion window.

**Returns**:
- `float64`: Congestion window in chunks

### Multipath Scheduler

#### NewMultipathScheduler

```go
func NewMultipathScheduler(pathCache *PathCache, logger *zap.Logger) *MultipathScheduler
```

Creates a new multipath scheduler.

**Parameters**:
- `pathCache`: Path cache
- `logger`: Zap logger

**Returns**:
- `*MultipathScheduler`: New scheduler

#### SelectPath

```go
func (ms *MultipathScheduler) SelectPath(exitID crypto.NodeID, chunkSeq uint64) (PathID, error)
```

Selects the best path for a chunk.

**Parameters**:
- `exitID`: Exit node ID
- `chunkSeq`: Chunk sequence number

**Returns**:
- `PathID`: Selected path
- `error`: ErrNoHealthyPaths if no paths available

**Algorithm**:
1. Get top paths from cache
2. Calculate adjusted score:
   - `score = (BW/RTT) × (1-loss)`
   - `adjusted = score - (inflight × 0.1)`
   - Penalize if would cause reordering
3. Select path with highest adjusted score
4. Update path state (inflight++, last_selected, estimated_arrival)

#### OnChunkAck

```go
func (ms *MultipathScheduler) OnChunkAck(pathID PathID, rtt time.Duration)
```

Updates scheduler state on chunk acknowledgment.

**Parameters**:
- `pathID`: Path that was acked
- `rtt`: Measured round-trip time

**Behavior**:
- Updates RTT estimate (EWMA with α=0.125)
- Decrements inflight count

## Package: gossip

### Fanout Scheduler

#### NewFanoutScheduler

```go
func NewFanoutScheduler(neighborManager *membership.NeighborManager, logger *zap.Logger) *FanoutScheduler
```

Creates a new fanout scheduler.

**Parameters**:
- `neighborManager`: Neighbor manager
- `logger`: Zap logger

**Returns**:
- `*FanoutScheduler`: New fanout scheduler

#### BurstP0

```go
func (fs *FanoutScheduler) BurstP0(msg *GossipMessage, duration time.Duration)
```

Sends a message to all neighbors for a duration (P0 priority).

**Parameters**:
- `msg`: Message to send
- `duration`: How long to burst (e.g., 30s)

**Behavior**:
- Sends message to all neighbors immediately
- Continues sending periodically for duration
- Used for critical updates (AddNode, RevokeNode)

#### EnqueueP1

```go
func (fs *FanoutScheduler) EnqueueP1(msg *GossipMessage)
```

Enqueues a message at P1 priority.

**Parameters**:
- `msg`: Message to enqueue

**Behavior**:
- Normal priority for regular updates
- Processed after P0 messages

### Anti-Entropy

#### ReconcileWithNeighbor

```go
func ReconcileWithNeighbor(neighbor *membership.Neighbor, myState *controlplane.AdminState) error
```

Performs anti-entropy reconciliation with a neighbor.

**Parameters**:
- `neighbor`: Neighbor to reconcile with
- `myState`: Local admin state

**Returns**:
- `error`: Error if reconciliation fails

**Algorithm**:
1. Send CPDigest to neighbor
2. Receive neighbor's CPDigest
3. Compare max epochs
4. Request missing updates via CPGetRange
5. Apply received updates

## Package: transport

### QUIC Transport

#### NewQUICTransport

```go
func NewQUICTransport(listenAddr string, tlsConfig *tls.Config, logger *zap.Logger) (*QUICTransport, error)
```

Creates a new QUIC transport.

**Parameters**:
- `listenAddr`: Address to listen on (e.g., "0.0.0.0:8080")
- `tlsConfig`: TLS configuration
- `logger`: Zap logger

**Returns**:
- `*QUICTransport`: New QUIC transport
- `error`: Error if cannot listen

#### AcceptSession

```go
func (qt *QUICTransport) AcceptSession() (*Session, error)
```

Accepts an incoming session.

**Returns**:
- `*Session`: New session
- `error`: Error if accept fails

**Blocks until a new connection arrives.**

### Session

#### SendMessage

```go
func (s *Session) SendMessage(data []byte) error
```

Sends a message on the session.

**Parameters**:
- `data`: Message data

**Returns**:
- `error`: Error if send fails

#### ReceiveMessage

```go
func (s *Session) ReceiveMessage() ([]byte, error)
```

Receives a message from the session.

**Returns**:
- `[]byte`: Received message
- `error`: Error if receive fails or session closed

**Blocks until a message arrives.**

## Package: common

### Metrics

#### NewMetrics

```go
func NewMetrics(logger *zap.Logger) *Metrics
```

Creates a new metrics exporter.

**Parameters**:
- `logger`: Zap logger

**Returns**:
- `*Metrics`: New metrics exporter

#### StartServer

```go
func (m *Metrics) StartServer(addr string) error
```

Starts the metrics HTTP server.

**Parameters**:
- `addr`: Address to listen on (e.g., ":9090")

**Returns**:
- `error`: Error if server fails to start

**Exposes `/metrics` endpoint for Prometheus.**

#### Recording Methods

```go
func (m *Metrics) RecordFlowCreated()
func (m *Metrics) RecordFlowClosed()
func (m *Metrics) RecordChunkSent(bytes uint64)
func (m *Metrics) RecordChunkReceived(bytes uint64)
func (m *Metrics) UpdateQueueSize(size int)
func (m *Metrics) RecordQueueDrop()
func (m *Metrics) RecordQueueMark()
func (m *Metrics) UpdatePathsActive(count int)
func (m *Metrics) RecordPathProbe()
func (m *Metrics) RecordNeighborAdded()
func (m *Metrics) RecordNeighborRemoved()
func (m *Metrics) RecordUpdateReceived()
func (m *Metrics) RecordUpdateApplied()
func (m *Metrics) RecordGossipMessage()
```

**Example**:
```go
metrics := common.NewMetrics(logger)

// Start metrics server
go metrics.StartServer(":9090")

// Record events
metrics.RecordFlowCreated()
metrics.RecordChunkSent(1500)
metrics.UpdateQueueSize(42)
```

### Configuration

#### LoadConfig

```go
func LoadConfig(path string) (*Config, error)
```

Loads configuration from a YAML file.

**Parameters**:
- `path`: Path to config file

**Returns**:
- `*Config`: Loaded configuration
- `error`: Error if load fails

**Example**:
```go
config, err := common.LoadConfig("config.yaml")
if err != nil {
    log.Fatal(err)
}

fmt.Printf("Listen address: %s\n", config.ListenAddress)
fmt.Printf("Target degree: %d\n", config.TargetDegree)
```

## Error Handling

All functions return standard Go errors. Common error types:

- `controlplane.ErrEpochNotMonotonic`
- `controlplane.ErrDuplicateUpdate`
- `controlplane.ErrInvalidSignature`
- `dataplane.ErrFlowNotFound`
- `dataplane.ErrBufferFull`
- `dataplane.ErrDuplicateChunk`
- `multipath.ErrNoPathsFound`
- `multipath.ErrNoHealthyPaths`
- `membership.ErrInsufficientSeeds`
- `membership.ErrBootstrapFailed`

**Example Error Handling**:
```go
err := adminState.ApplyUpdate(update)
if err != nil {
    switch {
    case errors.Is(err, controlplane.ErrEpochNotMonotonic):
        log.Warn("Received old update")
    case errors.Is(err, controlplane.ErrInvalidSignature):
        log.Error("Invalid signature!")
    default:
        log.Error("Unknown error", zap.Error(err))
    }
}
```

## Concurrency

All public APIs are thread-safe unless otherwise noted. Internal synchronization uses:
- `sync.RWMutex` for read-heavy structures
- `sync.Mutex` for write-heavy structures
- Channels for message passing

**Example Concurrent Usage**:
```go
// Multiple goroutines can safely call these concurrently
go func() {
    adminState.ApplyUpdate(update1)
}()

go func() {
    adminState.ApplyUpdate(update2)
}()

go func() {
    authorized, _ := adminState.IsAuthorized(nodeID)
}()
```

## Best Practices

1. **Resource Cleanup**: Always close sessions and flows when done
```go
defer session.Close()
defer flowManager.RemoveFlow(flowID)
```

2. **Error Handling**: Check all errors
```go
if err != nil {
    logger.Error("operation failed", zap.Error(err))
    return err
}
```

3. **Metrics**: Record events for observability
```go
metrics.RecordFlowCreated()
defer metrics.RecordFlowClosed()
```

4. **Logging**: Use structured logging
```go
logger.Info("flow created",
    zap.String("flow_id", flowID.String()),
    zap.String("exit_node", exitNode.String()),
)
```

5. **Context**: Use context for cancellation
```go
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
```
