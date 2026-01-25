# Phase 2: Multipath Data Plane - Complete Specification

## Overview

This document specifies the **multipath data plane** for the MESHX overlay network. The goal is to enable **true concurrent multipath transmission** (2-3 paths per flow) with fast failover, reliable delivery, and performance-first scheduling.

## Goals

1. **True Multipath**: 2-3 concurrent paths per flow, not sequential fallback
2. **Fast Failover**: <1s disruption on path failure
3. **Reliable Delivery**: Chunk sequencing, ACK/SACK, retransmission with RTO
4. **Performance-First Scheduling**: Delay-aware scheduling across heterogeneous paths
5. **Congestion Control**: BBR-like algorithm per path with coupled behavior
6. **Relay Queue Management**: RED/ECN with backpressure signaling
7. **Path Probing**: Active probing and caching for warm-start optimization

---

## A. Data Structures

### A.1 FlowState (Client/Exit)

```go
type FlowState struct {
    FlowID         [16]byte
    ExitNodeID     [32]byte
    Role           FlowRole  // CLIENT or EXIT

    // E2E crypto
    E2EMasterKey   [32]byte
    ChainKeyUp     [32]byte  // Client→Exit
    ChainKeyDown   [32]byte  // Exit→Client

    // Multipath state
    Paths          map[PathID]*PathState
    ActivePaths    []PathID  // 2-3 paths, sorted by score

    // Send state
    SendSeqNext    uint64
    SendWindow     uint64  // Chunks
    Unacked        map[uint64]*SentChunk

    // Receive state
    RecvSeqNext    uint64
    RecvWindow     uint64  // Chunks
    RecvBuffer     map[uint64]*ReceivedChunk

    // Retransmission
    RTO            time.Duration  // Current RTO
    SRTT           time.Duration  // Smoothed RTT
    RTTVAR         time.Duration  // RTT variance

    // Flow control
    PeerRecvWindow uint64

    // Metrics
    BytesSent      uint64
    BytesRecv      uint64
    ChunksRetrans  uint64

    mu sync.RWMutex
}
```

### A.2 PathState

```go
type PathState struct {
    PathID         uint8
    HopList        [][32]byte  // NodeIDs of hops (length 2-4)

    // Path-level crypto
    HopKeys        [][32]byte  // Per-hop AEAD keys

    // BBR congestion control
    BBR            *BBRState

    // Path metrics
    RTT            time.Duration
    RTTMin         time.Duration  // Min observed RTT (last 10s)
    Loss           float64        // Loss rate (0.0-1.0)
    Bandwidth      float64        // Estimated bandwidth (bytes/sec)

    // Probe state
    LastProbe      time.Time
    ProbeSeq       uint64
    ProbeRTT       time.Duration

    // Health tracking
    ConsecutiveLosses uint32
    State          PathState  // HEALTHY, DEGRADED, FAILED

    // Sending state
    InFlight       uint32  // Chunks in flight on this path
    SendTime       map[uint64]time.Time  // ChunkSeq → send time

    mu sync.RWMutex
}
```

### A.3 BBRState

```go
type BBRState struct {
    // Core BBR state
    State          BBRStateEnum  // STARTUP, DRAIN, PROBE_BW, PROBE_RTT

    // BtlBw estimation
    BtlBw          float64  // Bottleneck bandwidth (bytes/sec)
    BtlBwFilter    *WindowedMax  // Max filter over 10 RTT

    // RTprop estimation
    RTprop         time.Duration  // Min RTT
    RTpropStamp    time.Time  // When RTprop was last updated
    RTpropExpired  bool

    // Pacing
    PacingRate     float64  // bytes/sec
    PacingGain     float64  // Current pacing gain (0.75-2.89)

    // Cwnd
    Cwnd           float64  // Congestion window (bytes)
    CwndGain       float64  // Current cwnd gain (0.75-2.0)

    // Cycle state (PROBE_BW)
    CycleIndex     int
    CycleStamp     time.Time

    // ProbeRTT state
    ProbeRTTDone   time.Time
    ProbeRTTMinDelay time.Duration

    // Delivered tracking
    Delivered      uint64  // Total bytes delivered
    DeliveredTime  time.Time

    // Round counting
    RoundStart     bool
    RoundCount     uint64
}

const (
    BBR_STARTUP   BBRStateEnum = 0
    BBR_DRAIN     BBRStateEnum = 1
    BBR_PROBE_BW  BBRStateEnum = 2
    BBR_PROBE_RTT BBRStateEnum = 3
)
```

### A.4 PathCache

```go
type PathCache struct {
    // Per-exit path rankings
    TopPaths  map[[32]byte][]*CachedPath  // ExitNodeID → top 3 paths

    // Global path store
    AllPaths  map[PathCacheKey]*CachedPath

    // Discovery state
    LastDiscovery map[[32]byte]time.Time

    mu sync.RWMutex
}

type CachedPath struct {
    PathID        uint8
    HopList       [][32]byte
    Score         float64  // Composite score for ranking

    // Metrics
    RTT           time.Duration
    Loss          float64
    Bandwidth     float64

    // Freshness
    LastUsed      time.Time
    LastProbed    time.Time

    // Health
    FailureCount  uint32
}

type PathCacheKey struct {
    ExitNode [32]byte
    PathID   uint8
}
```

---

## B. Message Types

### B.1 Ack Message

```protobuf
message Ack {
    uint32 proto = 1;  // 0x4d455348
    bytes flow_id = 2;  // 16 bytes
    uint64 cumulative_ack = 3;  // All chunks up to this seq are received
    repeated SackRange sack_ranges = 4;
    uint64 recv_window = 5;  // Current receive window size
    uint32 ecn_marks = 6;  // Count of ECN-marked chunks since last ACK
}

message SackRange {
    uint64 start = 1;  // Inclusive
    uint64 end = 2;    // Exclusive
}
```

### B.2 CongestionEvent Message

```protobuf
message CongestionEvent {
    uint32 proto = 1;
    bytes flow_id = 2;
    uint8 path_id = 3;
    EventType type = 4;  // ECN_MARK | TIMEOUT | FAST_RETRANS
    uint64 seq = 5;  // Triggering chunk sequence
    int64 timestamp = 6;
}

enum EventType {
    ECN_MARK = 0;
    TIMEOUT = 1;
    FAST_RETRANS = 2;
}
```

### B.3 Probe Message

```protobuf
message Probe {
    uint32 proto = 1;
    bytes flow_id = 2;
    uint8 path_id = 3;
    uint64 probe_seq = 4;
    int64 send_time = 5;  // Unix nanoseconds
}

message ProbeAck {
    uint32 proto = 1;
    bytes flow_id = 2;
    uint8 path_id = 3;
    uint64 probe_seq = 4;
    int64 recv_time = 5;  // Unix nanoseconds
}
```

---

## C. Algorithms

### C.1 Multipath Scheduler

**Goal**: Select path for next chunk to minimize reordering while maximizing throughput.

```go
func (fs *FlowState) SelectPath() (PathID, error) {
    fs.mu.RLock()
    defer fs.mu.RUnlock()

    if len(fs.ActivePaths) == 0 {
        return 0, ErrNoActivePaths
    }

    // 1. Filter out failed paths
    healthyPaths := []PathID{}
    for _, pid := range fs.ActivePaths {
        ps := fs.Paths[pid]
        if ps.State == PATH_HEALTHY || ps.State == PATH_DEGRADED {
            healthyPaths = append(healthyPaths, pid)
        }
    }

    if len(healthyPaths) == 0 {
        return 0, ErrNoHealthyPaths
    }

    // 2. Compute score for each healthy path
    scores := make(map[PathID]float64)
    for _, pid := range healthyPaths {
        ps := fs.Paths[pid]

        // Base score: throughput / RTT
        baseScore := ps.Bandwidth / float64(ps.RTT.Microseconds())

        // Penalty for loss
        lossMultiplier := 1.0 - ps.Loss

        // Penalty for in-flight (to balance load)
        inflightPenalty := 1.0 / (1.0 + float64(ps.InFlight)/10.0)

        // Reordering penalty: predict arrival time
        sendTime := time.Now()
        arrivalTime := sendTime.Add(ps.RTT)

        // Check last chunk sent on OTHER paths
        reorderPenalty := 1.0
        for _, otherPID := range healthyPaths {
            if otherPID == pid {
                continue
            }
            otherPS := fs.Paths[otherPID]
            if len(otherPS.SendTime) == 0 {
                continue
            }

            // Find most recent chunk sent on other path
            var lastSeq uint64
            var lastSend time.Time
            for seq, st := range otherPS.SendTime {
                if seq > lastSeq {
                    lastSeq = seq
                    lastSend = st
                }
            }

            expectedArrival := lastSend.Add(otherPS.RTT)

            // If our chunk would arrive >50ms after the other path's chunk,
            // apply penalty (likely to cause reordering)
            if arrivalTime.Sub(expectedArrival) > 50*time.Millisecond {
                reorderPenalty *= 0.5
            }
        }

        scores[pid] = baseScore * lossMultiplier * inflightPenalty * reorderPenalty
    }

    // 3. Select path with highest score
    var bestPath PathID
    var bestScore float64
    for pid, score := range scores {
        if score > bestScore {
            bestScore = score
            bestPath = pid
        }
    }

    return bestPath, nil
}
```

### C.2 BBR Congestion Control

**States**:
1. **STARTUP**: Exponential growth to find bottleneck bandwidth
2. **DRAIN**: Drain inflight queue after startup
3. **PROBE_BW**: Cycle pacing gain to probe for more bandwidth
4. **PROBE_RTT**: Periodically reduce cwnd to refresh RTprop estimate

```go
func (bbr *BBRState) OnAck(ack *AckEvent) {
    // Update delivered bytes
    bbr.Delivered += ack.BytesAcked
    bbr.DeliveredTime = time.Now()

    // Update RTT
    rtt := time.Since(ack.SendTime)
    bbr.UpdateRTprop(rtt)

    // Update BtlBw
    deliveryRate := float64(ack.BytesAcked) / rtt.Seconds()
    bbr.UpdateBtlBw(deliveryRate)

    // State machine
    switch bbr.State {
    case BBR_STARTUP:
        bbr.HandleStartup()
    case BBR_DRAIN:
        bbr.HandleDrain()
    case BBR_PROBE_BW:
        bbr.HandleProbeBW()
    case BBR_PROBE_RTT:
        bbr.HandleProbeRTT()
    }

    // Update pacing rate and cwnd
    bbr.UpdatePacingRate()
    bbr.UpdateCwnd()
}

func (bbr *BBRState) UpdateBtlBw(rate float64) {
    // BtlBw = max delivery rate over last 10 RTTs
    bbr.BtlBwFilter.Update(rate, bbr.RoundCount)
    bbr.BtlBw = bbr.BtlBwFilter.Get()
}

func (bbr *BBRState) UpdateRTprop(rtt time.Duration) {
    // RTprop = min RTT over last 10 seconds
    if rtt < bbr.RTprop || time.Since(bbr.RTpropStamp) > 10*time.Second {
        bbr.RTprop = rtt
        bbr.RTpropStamp = time.Now()
        bbr.RTpropExpired = false
    }

    if time.Since(bbr.RTpropStamp) > 10*time.Second {
        bbr.RTpropExpired = true
    }
}

func (bbr *BBRState) HandleStartup() {
    // Exit STARTUP when BtlBw stops growing (< 125% of previous max)
    if bbr.BtlBw < bbr.BtlBwFilter.GetPrev()*1.25 {
        bbr.State = BBR_DRAIN
        bbr.PacingGain = 1.0 / 2.89  // Drain gain
    }
}

func (bbr *BBRState) HandleDrain() {
    // Exit DRAIN when inflight ≤ BDP
    bdp := bbr.BtlBw * bbr.RTprop.Seconds()
    if float64(bbr.GetInflight()) <= bdp {
        bbr.State = BBR_PROBE_BW
        bbr.CycleIndex = 0
        bbr.CycleStamp = time.Now()
    }
}

func (bbr *BBRState) HandleProbeBW() {
    // Cycle through pacing gains: [1.25, 0.75, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0]
    gains := []float64{1.25, 0.75, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0}

    // Advance cycle every RTprop
    if time.Since(bbr.CycleStamp) > bbr.RTprop {
        bbr.CycleIndex = (bbr.CycleIndex + 1) % len(gains)
        bbr.CycleStamp = time.Now()
    }

    bbr.PacingGain = gains[bbr.CycleIndex]

    // Enter PROBE_RTT if RTprop hasn't been updated in 10s
    if bbr.RTpropExpired {
        bbr.State = BBR_PROBE_RTT
        bbr.ProbeRTTDone = time.Now().Add(200 * time.Millisecond)
        bbr.ProbeRTTMinDelay = bbr.RTprop
    }
}

func (bbr *BBRState) HandleProbeRTT() {
    // Reduce cwnd to 4 chunks for 200ms to drain queues
    if time.Now().Before(bbr.ProbeRTTDone) {
        bbr.Cwnd = 4 * 1280.0  // 4 chunks × 1280 bytes
    } else {
        // Exit PROBE_RTT
        bbr.RTprop = bbr.ProbeRTTMinDelay
        bbr.RTpropStamp = time.Now()
        bbr.RTpropExpired = false
        bbr.State = BBR_PROBE_BW
        bbr.CycleIndex = 0
        bbr.CycleStamp = time.Now()
    }
}

func (bbr *BBRState) UpdatePacingRate() {
    bbr.PacingRate = bbr.PacingGain * bbr.BtlBw
}

func (bbr *BBRState) UpdateCwnd() {
    target := bbr.CwndGain * bbr.BtlBw * bbr.RTprop.Seconds()

    // Cwnd never decreases in STARTUP
    if bbr.State == BBR_STARTUP {
        bbr.Cwnd = math.Max(bbr.Cwnd, target)
    } else {
        bbr.Cwnd = target
    }

    // Minimum cwnd: 4 chunks
    bbr.Cwnd = math.Max(bbr.Cwnd, 4*1280.0)
}
```

**Constants**:
```go
const (
    BBR_STARTUP_GAIN = 2.89
    BBR_DRAIN_GAIN   = 1.0 / 2.89
    BBR_CWND_GAIN    = 2.0
    BBR_MIN_CWND     = 4 * 1280  // 4 chunks
)
```

### C.3 Coupled Congestion Control

When using multiple paths, we need to balance load while avoiding over-aggressiveness.

```go
func (fs *FlowState) GetCoupledCwnd(pathID PathID) float64 {
    fs.mu.RLock()
    defer fs.mu.RUnlock()

    // Coupled cwnd (RFC 6356 - MPTCP)
    // cwnd_i = cwnd_i_bbr * min(cwnd_total / sum(cwnd_j), 1)

    ps := fs.Paths[pathID]
    bbrCwnd := ps.BBR.Cwnd

    // Sum all BBR cwnds
    totalBBRCwnd := 0.0
    for _, p := range fs.Paths {
        if p.State != PATH_FAILED {
            totalBBRCwnd += p.BBR.Cwnd
        }
    }

    // Target total cwnd (max of individual cwnds)
    maxCwnd := 0.0
    for _, p := range fs.Paths {
        if p.State != PATH_FAILED && p.BBR.Cwnd > maxCwnd {
            maxCwnd = p.BBR.Cwnd
        }
    }

    // Coupling factor
    alpha := math.Min(maxCwnd/totalBBRCwnd, 1.0)

    return bbrCwnd * alpha
}
```

### C.4 Retransmission Logic

```go
func (fs *FlowState) OnAck(ack *Ack) {
    fs.mu.Lock()
    defer fs.mu.Unlock()

    // 1. Remove acked chunks
    for seq := range fs.Unacked {
        if seq < ack.CumulativeAck {
            delete(fs.Unacked, seq)
        }
    }

    // Also remove SACK-ed chunks
    for _, sackRange := range ack.SackRanges {
        for seq := sackRange.Start; seq < sackRange.End; seq++ {
            delete(fs.Unacked, seq)
        }
    }

    // 2. Update RTO (RFC 6298)
    rtt := fs.ComputeRTT(ack)
    if fs.SRTT == 0 {
        // First RTT sample
        fs.SRTT = rtt
        fs.RTTVAR = rtt / 2
    } else {
        alpha := 1.0 / 8.0
        beta := 1.0 / 4.0
        fs.RTTVAR = (1-beta)*fs.RTTVAR + beta*time.Duration(math.Abs(float64(fs.SRTT-rtt)))
        fs.SRTT = (1-alpha)*fs.SRTT + alpha*rtt
    }

    fs.RTO = fs.SRTT + 4*fs.RTTVAR
    if fs.RTO < 200*time.Millisecond {
        fs.RTO = 200 * time.Millisecond
    }
    if fs.RTO > 60*time.Second {
        fs.RTO = 60 * time.Second
    }

    // 3. Detect losses (3 duplicate ACKs or timeout)
    fs.DetectLosses()
}

func (fs *FlowState) DetectLosses() {
    now := time.Now()

    for seq, chunk := range fs.Unacked {
        // Timeout-based loss detection
        if now.Sub(chunk.LastSentTime) > fs.RTO {
            fs.RetransmitChunk(seq, LOSS_TIMEOUT)
            continue
        }

        // Fast retransmit (3 SACKs above this seq)
        higherAcked := 0
        for otherSeq := range fs.Unacked {
            if otherSeq > seq && fs.IsAcked(otherSeq) {
                higherAcked++
            }
        }

        if higherAcked >= 3 {
            fs.RetransmitChunk(seq, LOSS_FAST_RETRANSMIT)
        }
    }
}

func (fs *FlowState) RetransmitChunk(seq uint64, lossType LossType) {
    chunk := fs.Unacked[seq]

    // Select path (prefer different path than original)
    pathID, err := fs.SelectPath()
    if err != nil {
        return
    }

    // Re-encrypt with new per-chunk key (key ratcheting)
    chunkKey := DeriveChunkKey(fs.ChainKeyUp, seq)
    encrypted := EncryptChunk(chunk.Payload, chunkKey)

    // Send
    fs.SendChunkOnPath(encrypted, pathID)

    // Update stats
    chunk.RetransCount++
    chunk.LastSentTime = time.Now()
    fs.ChunksRetrans++

    // Signal congestion event to BBR
    fs.Paths[pathID].BBR.OnLoss(lossType)
}
```

### C.5 Replay Protection

**Per-session replay windows** (not per-flow, since multiple flows share a session):

```go
type Session struct {
    RemoteNodeID   [32]byte
    QUICConn       quic.Connection

    // Replay protection (per direction)
    RecvWindow     *ReplayWindow

    mu sync.RWMutex
}

type ReplayWindow struct {
    MaxSeq  uint64
    Bitmap  []uint64  // 1024-chunk window
    mu      sync.Mutex
}

func (rw *ReplayWindow) CheckAndMark(seq uint64) bool {
    rw.mu.Lock()
    defer rw.mu.Unlock()

    // Too old
    if seq+1024 < rw.MaxSeq {
        return false
    }

    // Future seq
    if seq > rw.MaxSeq {
        // Shift window
        shift := seq - rw.MaxSeq
        rw.Bitmap = append(make([]uint64, shift/64), rw.Bitmap...)
        rw.MaxSeq = seq
    }

    // Check bitmap
    offset := rw.MaxSeq - seq
    idx := offset / 64
    bit := offset % 64

    if rw.Bitmap[idx]&(1<<bit) != 0 {
        return false  // Replay
    }

    // Mark as seen
    rw.Bitmap[idx] |= (1 << bit)
    return true
}
```

---

## D. Relay Queue Management (RED/ECN)

**Random Early Detection with Explicit Congestion Notification**

```go
type RelayQueue struct {
    FlowID      [16]byte
    NextHop     [32]byte

    Queue       [][]byte  // Chunk buffers
    MaxSize     int       // Default: 1000 chunks

    // RED parameters
    MinThresh   int  // Default: 300 chunks (30%)
    MaxThresh   int  // Default: 700 chunks (70%)
    MaxP        float64  // Default: 0.1 (10% max drop prob)

    // ECN state
    AvgQueueSize float64
    Count       int  // Chunks since last mark/drop

    mu sync.Mutex
}

func (rq *RelayQueue) Enqueue(chunk []byte) error {
    rq.mu.Lock()
    defer rq.mu.Unlock()

    qlen := len(rq.Queue)

    // Update average queue size (EWMA with w_q = 0.002)
    rq.AvgQueueSize = 0.998*rq.AvgQueueSize + 0.002*float64(qlen)

    // RED algorithm
    if rq.AvgQueueSize < float64(rq.MinThresh) {
        // No congestion
        rq.Count = 0
        return rq.enqueue(chunk, false)

    } else if rq.AvgQueueSize < float64(rq.MaxThresh) {
        // Moderate congestion: probabilistic ECN marking
        rq.Count++
        pb := rq.MaxP * (rq.AvgQueueSize - float64(rq.MinThresh)) / float64(rq.MaxThresh-rq.MinThresh)
        pa := pb / (1 - rq.Count*pb)

        if rand.Float64() < pa {
            rq.Count = 0
            return rq.enqueue(chunk, true)  // Mark ECN
        } else {
            return rq.enqueue(chunk, false)
        }

    } else {
        // Heavy congestion: always mark ECN
        if qlen >= rq.MaxSize {
            // Queue full: drop
            MetricsRelayQueueDrops.Inc()
            return ErrQueueFull
        }

        rq.Count = 0
        return rq.enqueue(chunk, true)  // Mark ECN
    }
}

func (rq *RelayQueue) enqueue(chunk []byte, markECN bool) error {
    if markECN {
        // Set ECN bit in chunk header
        SetECNBit(chunk)
        MetricsRelayQueueMarks.Inc()
    }

    rq.Queue = append(rq.Queue, chunk)
    return nil
}

func (rq *RelayQueue) Dequeue() []byte {
    rq.mu.Lock()
    defer rq.mu.Unlock()

    if len(rq.Queue) == 0 {
        return nil
    }

    chunk := rq.Queue[0]
    rq.Queue = rq.Queue[1:]
    return chunk
}
```

**ECN Feedback**: Relays set ECN bit in chunk header. Exit counts ECN-marked chunks and reports in ACK message. Client/BBR reacts to ECN as a congestion signal (equivalent to 1 packet loss).

```go
func (bbr *BBRState) OnECN(count uint32) {
    // Treat ECN mark as loss (multiplicative decrease)
    bbr.Cwnd *= 0.8
    bbr.PacingRate *= 0.8
}
```

---

## E. Path Discovery & Caching

### E.1 Path Discovery

**Random Walk with Constraints**:

```go
func (pd *PathDiscovery) DiscoverPaths(exitID [32]byte, k int) ([]*Path, error) {
    // Goal: Find k diverse paths to exit node

    paths := []*Path{}
    attempts := 0
    maxAttempts := k * 10

    for len(paths) < k && attempts < maxAttempts {
        attempts++

        // Random walk: depth D=4, fanout W=8
        path := pd.RandomWalk(exitID, 4, 8)
        if path == nil {
            continue
        }

        // Validate path
        if !pd.IsValidPath(path) {
            continue
        }

        // Check diversity (node disjoint)
        if !pd.IsDisjoint(path, paths) {
            continue
        }

        paths = append(paths, path)
    }

    if len(paths) == 0 {
        return nil, ErrNoPathsFound
    }

    return paths, nil
}

func (pd *PathDiscovery) RandomWalk(exitID [32]byte, depth int, fanout int) *Path {
    // Start from random neighbor
    neighbors := pd.GetHealthyNeighbors()
    if len(neighbors) == 0 {
        return nil
    }

    current := neighbors[rand.Intn(len(neighbors))]
    hops := [][32]byte{current.NodeID}

    for len(hops) < depth {
        // Query current node for its neighbors
        candidates := pd.QueryNeighbors(current, fanout)
        if len(candidates) == 0 {
            return nil
        }

        // Filter out nodes already in path
        filtered := [][32]byte{}
        for _, cand := range candidates {
            if !contains(hops, cand) {
                filtered = append(filtered, cand)
            }
        }

        if len(filtered) == 0 {
            return nil
        }

        // Select random candidate
        next := filtered[rand.Intn(len(filtered))]
        hops = append(hops, next)
        current = &Neighbor{NodeID: next}
    }

    // Verify last hop can reach exit
    if !pd.CanReachExit(hops[len(hops)-1], exitID) {
        return nil
    }

    hops = append(hops, exitID)

    return &Path{HopList: hops}
}
```

### E.2 Path Probing

**Active Probing** every 30 seconds on cached paths:

```go
func (pc *PathCache) ProbeAllPaths() {
    pc.mu.Lock()
    defer pc.mu.Unlock()

    for exitID, paths := range pc.TopPaths {
        for _, path := range paths {
            if time.Since(path.LastProbed) < 30*time.Second {
                continue
            }

            // Send lightweight probe
            probe := &Probe{
                FlowID:   GenerateProbeFlowID(),
                PathID:   path.PathID,
                ProbeSeq: path.LastProbeSeq + 1,
                SendTime: time.Now(),
            }

            go pc.SendProbe(path, probe)
            path.LastProbed = time.Now()
            path.LastProbeSeq++
        }
    }
}

func (pc *PathCache) OnProbeAck(pathKey PathCacheKey, probeAck *ProbeAck) {
    pc.mu.Lock()
    defer pc.mu.Unlock()

    path := pc.AllPaths[pathKey]
    if path == nil {
        return
    }

    // Update RTT
    rtt := time.Since(time.Unix(0, probeAck.SendTime))
    path.RTT = rtt

    // Reset failure count on successful probe
    path.FailureCount = 0

    // Recompute score
    pc.RecomputeScore(path)

    // Re-rank paths for this exit
    pc.RankPaths(pathKey.ExitNode)
}
```

### E.3 Path Ranking

```go
func (pc *PathCache) RecomputeScore(path *CachedPath) {
    // Score = (BW / RTT) * (1 - loss) * freshness_factor * health_factor

    throughputScore := path.Bandwidth / float64(path.RTT.Microseconds())
    lossMultiplier := 1.0 - path.Loss

    // Freshness factor (decay over 5 minutes)
    freshnessFactor := math.Exp(-time.Since(path.LastUsed).Minutes() / 5.0)

    // Health factor (penalize failures)
    healthFactor := 1.0 / (1.0 + float64(path.FailureCount))

    path.Score = throughputScore * lossMultiplier * freshnessFactor * healthFactor
}

func (pc *PathCache) RankPaths(exitID [32]byte) {
    paths := pc.TopPaths[exitID]

    // Sort by score (descending)
    sort.Slice(paths, func(i, j int) bool {
        return paths[i].Score > paths[j].Score
    })

    // Keep top 3
    if len(paths) > 3 {
        pc.TopPaths[exitID] = paths[:3]
    }
}
```

---

## F. Fast Failover

**Goal**: Detect path failure and switch to backup path in <1s.

```go
func (fs *FlowState) MonitorPathHealth() {
    ticker := time.NewTicker(100 * time.Millisecond)
    defer ticker.Stop()

    for range ticker.C {
        fs.mu.Lock()

        for pathID, ps := range fs.Paths {
            // Check for consecutive losses
            if ps.ConsecutiveLosses >= 5 {
                // Mark path as FAILED
                ps.State = PATH_FAILED

                // Remove from active paths
                fs.RemoveActivePath(pathID)

                // Trigger failover
                fs.FailoverToBackupPath()
            }

            // Check for timeout (no ACK in 3×RTO)
            if time.Since(ps.LastAckTime) > 3*fs.RTO {
                ps.State = PATH_FAILED
                fs.RemoveActivePath(pathID)
                fs.FailoverToBackupPath()
            }
        }

        fs.mu.Unlock()
    }
}

func (fs *FlowState) FailoverToBackupPath() {
    // Select new path from cache
    newPaths := PathCacheGet(fs.ExitNodeID, 3)

    for _, path := range newPaths {
        if !fs.IsActivePath(path.PathID) {
            // Activate backup path
            ps := &PathState{
                PathID:  path.PathID,
                HopList: path.HopList,
                State:   PATH_HEALTHY,
                BBR:     NewBBRState(),
            }

            fs.Paths[path.PathID] = ps
            fs.ActivePaths = append(fs.ActivePaths, path.PathID)

            log.Info("Failover to backup path", "pathID", path.PathID)

            // Retransmit unacked chunks on new path
            fs.RetransmitUnackedChunks(path.PathID)

            break
        }
    }
}
```

**Failure Detection Mechanisms**:
1. **Consecutive Losses**: 5 consecutive chunks lost (via SACK gaps)
2. **Timeout**: No ACK received in 3×RTO
3. **RTT Spike**: RTT > 5× RTprop (indicates severe congestion or routing issue)

---

## G. Acceptance Tests

### G.1 Multipath Throughput Test

```
Setup:
- Client → Relay1 → Relay2 → Exit
- Client → Relay3 → Relay4 → Exit
- Path1: 10ms RTT, 100 Mbps
- Path2: 80ms RTT, 300 Mbps

Test:
1. Send 100 MB file
2. Measure aggregate throughput
3. Verify both paths used concurrently

Expected:
- Aggregate throughput ≥ 200 Mbps (80% of max possible)
- Path2 carries ~70% of traffic (higher BW×RTT product)
- Reordering rate <1%
```

### G.2 Fast Failover Test

```
Setup:
- 3 active paths
- Path1 primary (lowest RTT)

Test:
1. Start flow, send traffic on Path1
2. Kill Relay on Path1 at t=5s
3. Measure time until traffic resumes on Path2/Path3

Expected:
- Failover time <1s
- No more than 5 chunks lost (buffered chunks in relay queue)
- Flow continues without reconnection
```

### G.3 BBR STARTUP Test

```
Setup:
- Single path: 50ms RTT, 10 Mbps bottleneck
- Large buffer (100 chunks) at relay

Test:
1. Start flow, observe BBR state transitions
2. Measure time to reach full bandwidth utilization

Expected:
- BBR enters DRAIN after ~400ms (when BtlBw growth <25%)
- Achieves >95% link utilization within 1s
- Doesn't overshoot (queue stays <50 chunks)
```

### G.4 ECN Backpressure Test

```
Setup:
- Relay with RED queue: MinThresh=300, MaxThresh=700, MaxSize=1000
- Shared bottleneck: two flows competing

Test:
1. Start Flow1, ramp up to saturation
2. Start Flow2 at t=5s
3. Observe queue size and ECN marks

Expected:
- Average queue size stabilizes at ~500 chunks (between min/max)
- ECN marks sent to both flows
- BBR reacts to ECN (cwnd reduction)
- Fair bandwidth sharing (45%-55% each)
```

### G.5 Path Diversity Test

```
Setup:
- Network graph with 20 nodes
- Request k=3 paths to target exit

Test:
1. Run path discovery
2. Verify paths are node-disjoint

Expected:
- All 3 paths share no intermediate nodes (except exit)
- Path lengths 3-5 hops
- Discovery completes in <2s
```

---

## H. Performance Targets

| Metric | Target | Measurement |
|--------|--------|-------------|
| Aggregate throughput (3 paths) | >2× single path | Iperf-style bulk transfer |
| Failover time | <1s | Time from path failure to traffic resumption |
| Reordering rate | <1% | Out-of-order chunks / total chunks |
| BBR convergence | <2s | Time to reach 95% link utilization |
| Path discovery latency | <3s | Cold start (no cached paths) |
| Warm-start flow setup | <100ms | Using cached paths |

---

## I. Implementation Notes

1. **Chunk Size**: 1280 bytes (IPv6 MTU) to avoid fragmentation
2. **ACK Frequency**: Every 2 chunks or 50ms (whichever comes first)
3. **Probe Frequency**: Every 30s per cached path
4. **Path Cache TTL**: 5 minutes idle, unlimited if in use
5. **BBR Windowed Max**: 10 RTT window for BtlBw filter
6. **RED Weight**: w_q = 0.002 (EWMA smoothing)
7. **Coupled CC Alpha**: min(max_cwnd / sum_cwnd, 1.0)

---

## J. Open Questions

1. **Bufferbloat Detection**: Should we add explicit bufferbloat detection beyond BBR's ProbeRTT?
   - **Recommendation**: Monitor RTT growth. If RTT > 3× RTprop for >5s, trigger emergency cwnd reduction.

2. **Path MTU Discovery**: Should we implement PMTUD or stick with conservative 1280?
   - **Recommendation**: Start with 1280, add PMTUD as optimization (can increase to 1500 on some paths).

3. **ACK Compression**: Should we add ACK pacing to avoid ACK bursts?
   - **Recommendation**: Not initially. Monitor in production; add if ACK bursts cause issues.

---

## K. Summary

This specification provides a complete, production-ready multipath data plane with:
- ✅ True concurrent multipath (2-3 paths)
- ✅ BBR congestion control per path
- ✅ Delay-aware scheduling to minimize reordering
- ✅ Fast failover (<1s)
- ✅ RED/ECN queue management
- ✅ Path probing and caching for warm-start
- ✅ Coupled congestion control for fairness

All algorithms include concrete parameters and acceptance tests. Ready for implementation.
