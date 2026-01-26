# MESHX Module 2 - Multipath Data Plane Implementation Plan

**Version**: 1.0
**Date**: 2026-01-26
**Status**: PLANNING - Ready for Implementation
**Prerequisites**: Module 1 Complete (Runtime, PathCache, Diagnostics, Gossip)

---

## EXECUTIVE SUMMARY

Module 2 implements the performance-critical multipath data plane for MESHX with:
- Full chunking + sequencing + reassembly for ordered byte streams
- ACK/SACK + retransmission (RTO + fast retransmit)
- True multipath (k=2-3 paths) with delay-aware scheduling
- BBR-like congestion control per path with safe coupling
- Relay queue management with RED/ECN
- Sub-second warm-start and fast failover

**Implementation Strategy**: 10 PRs, 6-8 weeks, incremental integration with tests

---

## HARD CONSTRAINTS

1. ✅ NO CP server, NO CP RPC endpoint
2. ✅ Admin-signed membership only (gossip/anti-entropy from Module 1)
3. ✅ Local observations only (no global topology)
4. ✅ Relays NEVER decrypt E2E payloads
5. ✅ Forward secrecy (per-chunk keys, prompt deletion)
6. ✅ Bounded resources (no retry storms, no oscillation)
7. ✅ Staleness compliance (TOO_STALE: no new flows, existing continue)

---

## MODULE 2 GOALS

### Performance Targets
- **Warm-start TTFB**: <100ms (cached paths)
- **Cold-start TTFB**: <500ms (parallel probing)
- **Failover time**: <1s (path failure to recovery)
- **Reordering bound**: <5% out-of-order delivery at receiver
- **Throughput**: Saturate available paths (within BBR fairness)

### Functional Requirements
- [A] OST (ordered byte stream) over unreliable multipath
- [B] ACK/SACK/retransmission working end-to-end
- [C] Multipath scheduling (2-3 paths, delay + throughput aware)
- [D] BBR-like congestion control + coupling
- [E] Relay RED/ECN integration
- [F] PathCache integration for fast startup

---

## IMPLEMENTATION PLAN - PR BREAKDOWN

### PR-1: Protobuf Wire Format Definitions
**Duration**: 2-3 days
**Dependencies**: Module 1 (admin.proto)

#### Files to Create
```
core/proto/dataplane.proto          (250 lines)
core/proto/congestion.proto         (80 lines)
```

#### Changes
**dataplane.proto**:
```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

// FlowSetup initiates a flow from Client to Exit
message FlowSetup {
  uint32 proto = 1;                    // Protocol version (0x0002 for Module 2)
  bytes flow_id = 2;                   // 16 bytes (random)
  bytes exit_node_id = 3;              // 32 bytes
  bytes dest_endpoint = 4;             // "host:port" or IP:port
  FlowMode mode = 5;                   // OST (ordered stream) vs ODG (datagram)
  bytes client_eph_pub = 6;            // X25519 ephemeral public key (32 bytes)
  bytes sig_client = 7;                // Ed25519 signature (64 bytes)
  int64 timestamp = 8;                 // Unix timestamp (replay protection)
}

message FlowSetupAck {
  uint32 proto = 1;
  bytes flow_id = 2;
  bytes exit_eph_pub = 3;              // X25519 ephemeral public key
  uint32 recv_window_chunks = 4;       // Receiver window size
  bytes sig_exit = 5;                  // Ed25519 signature
  int64 timestamp = 6;
}

enum FlowMode {
  FLOW_MODE_UNSPECIFIED = 0;
  FLOW_MODE_OST = 1;                   // Ordered Stream Transport
  FLOW_MODE_ODG = 2;                   // Ordered Datagram (future)
}

// Chunk carries E2E encrypted payload over multiple hops
message Chunk {
  // Hop header (relay-visible, AEAD per hop)
  bytes hop_header_ciphertext = 1;     // Encrypted HopHeader

  // E2E payload (client-exit only)
  bytes e2e_ciphertext = 2;            // Encrypted ChunkPayload
}

// HopHeader (plaintext after per-hop decryption)
message HopHeader {
  bytes local_flow_id = 1;             // 8 bytes (per-hop flow ID)
  uint32 path_id = 2;                  // Path identifier (for multi-path)
  uint64 chunk_seq = 3;                // Monotonic sequence number
  uint32 ttl = 4;                      // Hop limit (decrement per relay)
  uint32 flags = 5;                    // ECN (2 bits), ACK (1 bit), PROBE (1 bit)
  bytes next_hop_token = 6;            // 16 bytes (identifies next relay session)
  uint32 e2e_len = 7;                  // Length of e2e_ciphertext (for validation)
  bytes hop_auth_tag = 8;              // 16 bytes (AEAD tag, computed per hop)
}

// ChunkPayload (plaintext after E2E decryption)
message ChunkPayload {
  uint64 seq = 1;                      // E2E sequence number (for reassembly)
  uint64 offset = 2;                   // Byte offset in stream (OST mode)
  bytes payload = 3;                   // Application data
  uint32 flags = 4;                    // FIN (1 bit), reserved
}

// Ack acknowledges received chunks
message Ack {
  uint32 proto = 1;
  bytes flow_id = 2;
  uint64 cumulative_ack = 3;           // All chunks <= this seq received
  repeated SackRange sack_ranges = 4;  // Selective ACKs (max 4 ranges)
  uint32 recv_window_chunks = 5;       // Updated receiver window
  int64 timestamp = 6;                 // For RTT calculation
  bytes sig = 7;                       // Signature (optional, for control ACKs)
}

message SackRange {
  uint64 start = 1;                    // Inclusive
  uint64 end = 2;                      // Inclusive
}

// CongestionEvent signals severe congestion from relay to sender
message CongestionEvent {
  uint32 proto = 1;
  bytes flow_id = 2;
  uint32 path_id = 3;
  CongestionSignal signal = 4;
  uint32 queue_depth_pct = 5;          // 0-100
  int64 timestamp = 6;
}

enum CongestionSignal {
  CONGESTION_SIGNAL_UNSPECIFIED = 0;
  CONGESTION_SIGNAL_ECN_MARK = 1;
  CONGESTION_SIGNAL_QUEUE_BUILDUP = 2;
  CONGESTION_SIGNAL_DROP = 3;
}

// Probe checks path health
message Probe {
  uint32 proto = 1;
  bytes probe_id = 2;                  // 16 bytes (random)
  bytes path_hint = 3;                 // Optional: suggested path
  int64 timestamp = 4;
}

message ProbeAck {
  uint32 proto = 1;
  bytes probe_id = 2;
  int64 timestamp = 3;                 // Echo timestamp from Probe
  int64 reply_timestamp = 4;           // ProbeAck generation time
}
```

**congestion.proto**:
```protobuf
syntax = "proto3";
package meshx.proto;
option go_package = "github.com/iRavenIO/MESHX/core/proto";

// BBRState captures BBR congestion control state
message BBRState {
  double btl_bw_bps = 1;               // Bottleneck bandwidth (bits/sec)
  int64 rtprop_us = 2;                 // Round-trip propagation delay (microseconds)
  double pacing_rate_bps = 3;          // Current pacing rate
  uint32 cwnd_chunks = 4;              // Congestion window (in chunks)
  BBRMode mode = 5;
  uint32 cycle_index = 6;              // Pacing gain cycle index
}

enum BBRMode {
  BBR_MODE_STARTUP = 0;
  BBR_MODE_DRAIN = 1;
  BBR_MODE_PROBE_BW = 2;
  BBR_MODE_PROBE_RTT = 3;
}

// PathMetrics captures measured path performance
message PathMetrics {
  int64 srtt_us = 1;                   // Smoothed RTT (microseconds)
  int64 rttvar_us = 2;                 // RTT variance
  int64 rto_us = 3;                    // Retransmission timeout
  double loss_rate = 4;                // 0.0 - 1.0
  double delivery_rate_bps = 5;        // Measured delivery rate
  uint32 ecn_marks = 6;                // Count of ECN marks
  int64 last_probe_time = 7;           // Unix timestamp (nanoseconds)
}
```

#### Tests
- Proto encoding/decoding roundtrip
- Field validation (required fields)
- Size limits enforcement

#### Acceptance Criteria
- [x] All message types compile with protoc
- [x] Generated Go code has no lint errors
- [x] Wire format size documented (Chunk < 1500 bytes typical)

---

### PR-2: Flow State Management (Sender)
**Duration**: 4-5 days
**Dependencies**: PR-1

#### Files to Create
```
core/dataplane/flow.go              (200 lines)
core/dataplane/sender.go            (300 lines)
core/dataplane/rto.go               (150 lines)
core/dataplane/flow_test.go         (180 lines)
core/dataplane/sender_test.go       (250 lines)
core/dataplane/rto_test.go          (120 lines)
```

#### Key Structures

**flow.go**:
```go
package dataplane

type FlowID [16]byte

type Flow struct {
    FlowID        FlowID
    ExitNodeID    NodeID
    Mode          proto.FlowMode
    State         FlowState

    // E2E crypto
    E2EMasterKey  [32]byte  // NEVER logged
    CK_up         [32]byte  // Chain key uplink
    CK_down       [32]byte  // Chain key downlink

    // Sender state
    Sender        *SenderState

    // Receiver state (if Exit)
    Receiver      *ReceiverState

    CreatedAt     time.Time
    LastActiveAt  time.Time
}

type FlowState int
const (
    FlowStateHandshake FlowState = iota
    FlowStateEstablished
    FlowStateClosing
    FlowStateClosed
)

type SenderState struct {
    NextSeq       uint64
    Inflight      map[uint64]*InflightChunk
    RTO           *RTOEstimator

    // Per-path tracking
    PathSet       *PathSet  // Active paths for this flow

    // Flow control
    SendWindow    uint32    // Receiver window (chunks)

    mu            sync.Mutex
}

type InflightChunk struct {
    Seq           uint64
    PathID        uint32
    SentAt        time.Time
    Bytes         int
    RetransmitCount int
    Retransmitted bool  // Mark to avoid double-counting in BW estimation
}
```

**sender.go**:
```go
// SendChunk enqueues a chunk for transmission
func (s *SenderState) SendChunk(payload []byte) error {
    s.mu.Lock()
    defer s.mu.Unlock()

    if uint32(len(s.Inflight)) >= s.SendWindow {
        return ErrSendWindowFull
    }

    seq := s.NextSeq
    s.NextSeq++

    // Select path using multipath scheduler
    pathID := s.PathSet.SelectPath(seq)

    // Enqueue for transmission
    chunk := &InflightChunk{
        Seq:    seq,
        PathID: pathID,
        SentAt: time.Now(),
        Bytes:  len(payload),
    }
    s.Inflight[seq] = chunk

    return nil
}

// ProcessAck handles incoming ACK
func (s *SenderState) ProcessAck(ack *proto.Ack) {
    s.mu.Lock()
    defer s.mu.Unlock()

    // Remove acked chunks from inflight
    for seq := range s.Inflight {
        if seq <= ack.CumulativeAck {
            delete(s.Inflight, seq)
        }
    }

    // Process SACK ranges
    for _, sackRange := range ack.SackRanges {
        for seq := sackRange.Start; seq <= sackRange.End; seq++ {
            delete(s.Inflight, seq)
        }
    }

    // Update RTO estimator
    rtt := time.Since(s.Inflight[ack.CumulativeAck].SentAt)
    s.RTO.Update(rtt)

    // Update send window
    s.SendWindow = ack.RecvWindowChunks
}

// CheckRetransmit identifies chunks needing retransmission
func (s *SenderState) CheckRetransmit(now time.Time) []uint64 {
    s.mu.Lock()
    defer s.mu.Unlock()

    var retransmit []uint64
    rto := s.RTO.Get()

    for seq, chunk := range s.Inflight {
        if now.Sub(chunk.SentAt) > rto {
            retransmit = append(retransmit, seq)
        }
    }

    return retransmit
}
```

**rto.go** (RFC 6298 implementation):
```go
type RTOEstimator struct {
    SRTT    time.Duration  // Smoothed RTT
    RTTVAR  time.Duration  // RTT variance
    RTO     time.Duration  // Retransmission timeout

    MinRTO  time.Duration  // 200ms default
    MaxRTO  time.Duration  // 3s default

    mu      sync.Mutex
}

func NewRTOEstimator() *RTOEstimator {
    return &RTOEstimator{
        SRTT:   0,
        RTTVAR: 0,
        RTO:    1 * time.Second,  // Initial RTO
        MinRTO: 200 * time.Millisecond,
        MaxRTO: 3 * time.Second,
    }
}

func (r *RTOEstimator) Update(rtt time.Duration) {
    r.mu.Lock()
    defer r.mu.Unlock()

    if r.SRTT == 0 {
        // First measurement
        r.SRTT = rtt
        r.RTTVAR = rtt / 2
    } else {
        // RFC 6298
        alpha := 0.125
        beta := 0.25

        rttDiff := abs(rtt - r.SRTT)
        r.RTTVAR = time.Duration((1-beta)*float64(r.RTTVAR) + beta*float64(rttDiff))
        r.SRTT = time.Duration((1-alpha)*float64(r.SRTT) + alpha*float64(rtt))
    }

    // RTO = SRTT + max(G, 4*RTTVAR)
    r.RTO = r.SRTT + 4*r.RTTVAR

    // Clamp
    if r.RTO < r.MinRTO {
        r.RTO = r.MinRTO
    }
    if r.RTO > r.MaxRTO {
        r.RTO = r.MaxRTO
    }
}

func (r *RTOEstimator) Get() time.Duration {
    r.mu.Lock()
    defer r.mu.Unlock()
    return r.RTO
}
```

#### Tests
- `TestSenderState_SendChunk_WindowFull`
- `TestSenderState_ProcessAck_CumulativeAck`
- `TestSenderState_ProcessAck_SackRanges`
- `TestSenderState_CheckRetransmit_RTO`
- `TestRTOEstimator_Update_RFC6298`
- `TestRTOEstimator_Clamp_MinMax`

#### Acceptance Criteria
- [x] SendChunk respects send window
- [x] ProcessAck removes acked chunks
- [x] SACK ranges processed correctly
- [x] RTO follows RFC 6298 (SRTT, RTTVAR, clamp)
- [x] Retransmit detection based on RTO

---

### PR-3: Flow State Management (Receiver)
**Duration**: 4-5 days
**Dependencies**: PR-2

#### Files to Create
```
core/dataplane/receiver.go          (280 lines)
core/dataplane/reassembly.go        (200 lines)
core/dataplane/ack_gen.go           (150 lines)
core/dataplane/receiver_test.go     (220 lines)
core/dataplane/reassembly_test.go   (180 lines)
```

#### Key Structures

**receiver.go**:
```go
type ReceiverState struct {
    RecvBuffer    *ReassemblyBuffer
    AckGen        *AckGenerator
    RecvWindow    uint32  // Max chunks buffered

    // Replay protection
    ReplayWindow  *ReplayWindow

    mu            sync.Mutex
}

func (r *ReceiverState) ProcessChunk(chunk *proto.ChunkPayload) error {
    r.mu.Lock()
    defer r.mu.Unlock()

    // Check replay
    if r.ReplayWindow.IsDuplicate(chunk.Seq) {
        return ErrDuplicateChunk
    }
    r.ReplayWindow.Mark(chunk.Seq)

    // Add to reassembly buffer
    if err := r.RecvBuffer.Add(chunk.Seq, chunk.Payload); err != nil {
        return err
    }

    // Trigger ACK generation
    r.AckGen.OnChunkReceived(chunk.Seq)

    return nil
}

func (r *ReceiverState) Deliver() ([]byte, error) {
    r.mu.Lock()
    defer r.mu.Unlock()

    return r.RecvBuffer.DeliverContiguous()
}
```

**reassembly.go**:
```go
type ReassemblyBuffer struct {
    Chunks        map[uint64][]byte  // seq -> payload
    CumulativeAck uint64             // Next expected seq
    MaxBufferSize uint32             // Bounded

    mu            sync.Mutex
}

func (rb *ReassemblyBuffer) Add(seq uint64, payload []byte) error {
    rb.mu.Lock()
    defer rb.mu.Unlock()

    // Check capacity
    if uint32(len(rb.Chunks)) >= rb.MaxBufferSize {
        return ErrBufferFull
    }

    rb.Chunks[seq] = payload
    return nil
}

func (rb *ReassemblyBuffer) DeliverContiguous() ([]byte, error) {
    rb.mu.Lock()
    defer rb.mu.Unlock()

    var result []byte

    for {
        payload, ok := rb.Chunks[rb.CumulativeAck]
        if !ok {
            break
        }

        result = append(result, payload...)
        delete(rb.Chunks, rb.CumulativeAck)
        rb.CumulativeAck++
    }

    return result, nil
}

func (rb *ReassemblyBuffer) GetSackRanges() []*proto.SackRange {
    rb.mu.Lock()
    defer rb.mu.Unlock()

    // Compute up to 4 SACK ranges
    var ranges []*proto.SackRange

    // Find gaps in received sequences
    seqs := make([]uint64, 0, len(rb.Chunks))
    for seq := range rb.Chunks {
        if seq > rb.CumulativeAck {
            seqs = append(seqs, seq)
        }
    }
    sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })

    if len(seqs) == 0 {
        return ranges
    }

    start := seqs[0]
    end := seqs[0]

    for i := 1; i < len(seqs); i++ {
        if seqs[i] == end+1 {
            end = seqs[i]
        } else {
            ranges = append(ranges, &proto.SackRange{Start: start, End: end})
            if len(ranges) >= 4 {
                break
            }
            start = seqs[i]
            end = seqs[i]
        }
    }

    if len(ranges) < 4 {
        ranges = append(ranges, &proto.SackRange{Start: start, End: end})
    }

    return ranges
}
```

**ack_gen.go**:
```go
type AckGenerator struct {
    LastAckSeq     uint64
    LastAckTime    time.Time
    AckCadence     time.Duration  // 50ms default
    DelayedAckMax  int            // 2 chunks default

    PendingAcks    int

    mu             sync.Mutex
}

func (ag *AckGenerator) OnChunkReceived(seq uint64) bool {
    ag.mu.Lock()
    defer ag.mu.Unlock()

    ag.PendingAcks++

    // Immediate ACK if:
    // 1) PendingAcks >= DelayedAckMax
    // 2) Time since last ACK > AckCadence

    if ag.PendingAcks >= ag.DelayedAckMax {
        return true
    }

    if time.Since(ag.LastAckTime) > ag.AckCadence {
        return true
    }

    return false
}

func (ag *AckGenerator) MarkAckSent(seq uint64) {
    ag.mu.Lock()
    defer ag.mu.Unlock()

    ag.LastAckSeq = seq
    ag.LastAckTime = time.Now()
    ag.PendingAcks = 0
}
```

#### Tests
- `TestReceiverState_ProcessChunk_InOrder`
- `TestReceiverState_ProcessChunk_OutOfOrder`
- `TestReceiverState_ProcessChunk_Duplicate`
- `TestReassemblyBuffer_DeliverContiguous`
- `TestReassemblyBuffer_GetSackRanges_SingleRange`
- `TestReassemblyBuffer_GetSackRanges_MultipleRanges`
- `TestReassemblyBuffer_GetSackRanges_MaxFour`
- `TestAckGenerator_DelayedAck`
- `TestAckGenerator_ImmediateAck`

#### Acceptance Criteria
- [x] Reassembly handles out-of-order chunks
- [x] SACK ranges computed correctly (max 4)
- [x] Replay window prevents duplicates
- [x] Delayed ACK cadence configurable
- [x] Buffer bounded, rejects overflow

---

### PR-4: Multipath Path Management
**Duration**: 5-6 days
**Dependencies**: PR-2, Module 1 (PathCache)

#### Files to Create
```
core/dataplane/pathset.go           (250 lines)
core/dataplane/path_health.go       (180 lines)
core/dataplane/path_promo.go        (150 lines)
core/dataplane/pathset_test.go      (200 lines)
core/dataplane/path_health_test.go  (160 lines)
```

#### Key Structures

**pathset.go**:
```go
type PathSet struct {
    FlowID        FlowID
    ExitID        NodeID
    ActivePaths   []*ActivePath  // 2-3 paths

    PathCache     *pathcache.PathCache  // From Module 1

    // Promotion/demotion
    PromotionHysteresis   time.Duration  // 5s default
    DemotionHysteresis    time.Duration  // 10s default

    mu            sync.Mutex
}

type ActivePath struct {
    PathID        uint32
    Path          *pathcache.Path
    Health        *PathHealth

    // Congestion control (BBR)
    BBR           *BBRState

    // Metrics
    BytesSent     uint64
    ChunksSent    uint64
    Retransmits   uint64

    LastUsed      time.Time
    PromotedAt    time.Time
}

func (ps *PathSet) Initialize(exitID NodeID, k int) error {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    // Get top k paths from PathCache
    paths := ps.PathCache.GetPaths(exitID, k)
    if len(paths) == 0 {
        return ErrNoPathsAvailable
    }

    for i, path := range paths {
        activePath := &ActivePath{
            PathID:     uint32(i),
            Path:       path,
            Health:     NewPathHealth(),
            BBR:        NewBBRState(),
            PromotedAt: time.Now(),
        }
        ps.ActivePaths = append(ps.ActivePaths, activePath)
    }

    return nil
}

func (ps *PathSet) SelectPath(chunkSeq uint64) uint32 {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    // Delay-aware scheduling (implemented in PR-5)
    return ps.selectPathDelayAware()
}

func (ps *PathSet) OnPathFailure(pathID uint32) error {
    ps.mu.Lock()
    defer ps.mu.Unlock()

    // Remove failed path
    for i, ap := range ps.ActivePaths {
        if ap.PathID == pathID {
            ps.ActivePaths = append(ps.ActivePaths[:i], ps.ActivePaths[i+1:]...)
            break
        }
    }

    // Trigger path replacement
    return ps.promoteCandidatePath()
}

func (ps *PathSet) promoteCandidatePath() error {
    // Get candidate paths from cache
    candidates := ps.PathCache.GetPaths(ps.ExitID, 5)

    // Filter out already-active paths
    var newCandidates []*pathcache.Path
    for _, cand := range candidates {
        isActive := false
        for _, ap := range ps.ActivePaths {
            if cand.PathID == ap.Path.PathID {
                isActive = true
                break
            }
        }
        if !isActive {
            newCandidates = append(newCandidates, cand)
        }
    }

    if len(newCandidates) == 0 {
        return ErrNoCandidatePaths
    }

    // Promote best candidate
    best := newCandidates[0]
    activePath := &ActivePath{
        PathID:     uint32(len(ps.ActivePaths)),
        Path:       best,
        Health:     NewPathHealth(),
        BBR:        NewBBRState(),
        PromotedAt: time.Now(),
    }
    ps.ActivePaths = append(ps.ActivePaths, activePath)

    return nil
}
```

**path_health.go**:
```go
type PathHealth struct {
    RTT_EWMA      time.Duration
    Loss_EWMA     float64  // 0.0 - 1.0
    DeliveryRate  float64  // bytes/sec

    ChurnCount    int      // Path changes (for stability)
    LastProbe     time.Time

    mu            sync.Mutex
}

func (ph *PathHealth) UpdateRTT(rtt time.Duration) {
    ph.mu.Lock()
    defer ph.mu.Unlock()

    alpha := 0.125
    if ph.RTT_EWMA == 0 {
        ph.RTT_EWMA = rtt
    } else {
        ph.RTT_EWMA = time.Duration((1-alpha)*float64(ph.RTT_EWMA) + alpha*float64(rtt))
    }
}

func (ph *PathHealth) UpdateLoss(lost, total int) {
    ph.mu.Lock()
    defer ph.mu.Unlock()

    alpha := 0.1
    currentLoss := float64(lost) / float64(total)
    ph.Loss_EWMA = (1-alpha)*ph.Loss_EWMA + alpha*currentLoss
}

func (ph *PathHealth) UpdateDeliveryRate(bytes int, duration time.Duration) {
    ph.mu.Lock()
    defer ph.mu.Unlock()

    rate := float64(bytes) / duration.Seconds()
    alpha := 0.2
    ph.DeliveryRate = (1-alpha)*ph.DeliveryRate + alpha*rate
}

func (ph *PathHealth) Score() float64 {
    ph.mu.Lock()
    defer ph.mu.Unlock()

    // Score = (DeliveryRate / RTT) * (1 - Loss)
    if ph.RTT_EWMA == 0 {
        return 0
    }

    rttSec := ph.RTT_EWMA.Seconds()
    score := (ph.DeliveryRate / rttSec) * (1 - ph.Loss_EWMA)

    return score
}
```

#### Tests
- `TestPathSet_Initialize`
- `TestPathSet_OnPathFailure_Promotion`
- `TestPathHealth_UpdateRTT_EWMA`
- `TestPathHealth_UpdateLoss_EWMA`
- `TestPathHealth_Score`

#### Acceptance Criteria
- [x] PathSet maintains 2-3 active paths
- [x] Path failure triggers promotion
- [x] Health scoring uses RTT, loss, delivery rate
- [x] Hysteresis prevents flapping

---

### PR-5: Multipath Scheduler (Delay-Aware)
**Duration**: 5-6 days
**Dependencies**: PR-4

#### Files to Create
```
core/dataplane/scheduler.go         (300 lines)
core/dataplane/scheduler_test.go    (250 lines)
```

#### Key Implementation

**scheduler.go**:
```go
type MultipathScheduler struct {
    PathSet       *PathSet

    // Scheduler config
    ReorderingBound  float64  // 0.05 = 5% acceptable reordering

    mu            sync.Mutex
}

func (ms *MultipathScheduler) SelectPath(chunkSeq uint64) uint32 {
    ms.mu.Lock()
    defer ms.mu.Unlock()

    now := time.Now()
    bestPathID := uint32(0)
    minETA := time.Duration(math.MaxInt64)

    for _, ap := range ms.PathSet.ActivePaths {
        // Skip if congestion window full
        if ap.BBR.Inflight >= ap.BBR.Cwnd {
            continue
        }

        // Compute ETA = now + SRTT + queue_delay_est
        srtt := ap.Health.RTT_EWMA
        queueDelay := ms.estimateQueueDelay(ap)
        eta := srtt + queueDelay

        if eta < minETA {
            minETA = eta
            bestPathID = ap.PathID
        } else if eta == minETA {
            // Tiebreaker: higher delivery rate
            if ap.Health.DeliveryRate > ms.PathSet.ActivePaths[bestPathID].Health.DeliveryRate {
                bestPathID = ap.PathID
            }
        }
    }

    return bestPathID
}

func (ms *MultipathScheduler) estimateQueueDelay(ap *ActivePath) time.Duration {
    // Queue delay ≈ inflight / delivery_rate
    if ap.Health.DeliveryRate == 0 {
        return 0
    }

    inflightBytes := float64(ap.BBR.Inflight * 1400)  // Assume 1400 bytes/chunk
    queueDelay := time.Duration(inflightBytes / ap.Health.DeliveryRate * 1e9)  // nanoseconds

    return queueDelay
}

func (ms *MultipathScheduler) RecomputeWeights() {
    ms.mu.Lock()
    defer ms.mu.Unlock()

    // Recompute every RTT or every 100 chunks
    for _, ap := range ms.PathSet.ActivePaths {
        // Weight = (BW / RTT) * (1 - loss)
        weight := ap.Health.Score()
        ap.Weight = weight
    }
}
```

#### Tests
- `TestScheduler_SelectPath_MinETA`
- `TestScheduler_SelectPath_CwndFull`
- `TestScheduler_SelectPath_Tiebreaker`
- `TestScheduler_EstimateQueueDelay`
- `TestScheduler_ReorderingBound`

#### Acceptance Criteria
- [x] Selects path with minimum ETA
- [x] Respects congestion window
- [x] Tiebreaker uses delivery rate
- [x] Queue delay estimation implemented

---

### PR-6: BBR Congestion Control
**Duration**: 6-7 days
**Dependencies**: PR-4, PR-5

#### Files to Create
```
core/dataplane/bbr.go               (400 lines)
core/dataplane/bbr_test.go          (300 lines)
core/dataplane/coupling.go          (150 lines)
core/dataplane/coupling_test.go     (120 lines)
```

#### Key Implementation

**bbr.go**:
```go
type BBRState struct {
    // Filters
    BtlBw         *MaxFilter  // Max delivery rate over 10 RTTs
    RTprop        *MinFilter  // Min RTT over 10s

    // State
    Mode          BBRMode
    PacingRate    float64     // bytes/sec
    Cwnd          uint32      // chunks
    Inflight      uint32      // chunks

    // Pacing gain cycle
    PacingGainCycle []float64
    CycleIndex      int

    // ProbeRTT
    LastProbeRTT    time.Time
    ProbeRTTInterval time.Duration  // 10s

    mu              sync.Mutex
}

func NewBBRState() *BBRState {
    return &BBRState{
        BtlBw:           NewMaxFilter(10),  // 10 RTTs
        RTprop:          NewMinFilter(10 * time.Second),
        Mode:            BBRModeStartup,
        PacingGainCycle: []float64{1.25, 0.75, 1, 1, 1, 1, 1, 1},
        CycleIndex:      0,
        Cwnd:            10,  // Initial cwnd
        ProbeRTTInterval: 10 * time.Second,
        LastProbeRTT:     time.Now(),
    }
}

func (bbr *BBRState) OnAck(delivered int, rtt time.Duration) {
    bbr.mu.Lock()
    defer bbr.mu.Unlock()

    // Update filters
    deliveryRate := float64(delivered) / rtt.Seconds()
    bbr.BtlBw.Update(deliveryRate, time.Now())
    bbr.RTprop.Update(rtt, time.Now())

    // State machine
    switch bbr.Mode {
    case BBRModeStartup:
        bbr.handleStartup(deliveryRate)
    case BBRModeDrain:
        bbr.handleDrain()
    case BBRModeProbeBW:
        bbr.handleProbeBW()
    case BBRModeProbeRTT:
        bbr.handleProbeRTT()
    }

    // Update pacing rate and cwnd
    bbr.updatePacingRate()
    bbr.updateCwnd()

    // Check ProbeRTT trigger
    if time.Since(bbr.LastProbeRTT) > bbr.ProbeRTTInterval {
        bbr.enterProbeRTT()
    }
}

func (bbr *BBRState) handleStartup(deliveryRate float64) {
    // Exit startup if BtlBw not growing
    btlBw := bbr.BtlBw.Get()
    if deliveryRate < btlBw*1.25 {
        bbr.Mode = BBRModeDrain
    }
}

func (bbr *BBRState) handleDrain() {
    // Drain inflight to BDP
    bdp := bbr.computeBDP()
    if bbr.Inflight <= bdp {
        bbr.Mode = BBRModeProbeBW
        bbr.CycleIndex = 0
    }
}

func (bbr *BBRState) handleProbeBW() {
    // Cycle through pacing gains
    // (Cycle every RTT or fixed interval)
    bbr.CycleIndex = (bbr.CycleIndex + 1) % len(bbr.PacingGainCycle)
}

func (bbr *BBRState) handleProbeRTT() {
    // Stay in ProbeRTT for 200ms or 1 RTT
    if time.Since(bbr.LastProbeRTT) > 200*time.Millisecond {
        bbr.Mode = BBRModeProbeBW
    }
}

func (bbr *BBRState) enterProbeRTT() {
    bbr.Mode = BBRModeProbeRTT
    bbr.Cwnd = 4  // Reduce to 4 chunks
    bbr.LastProbeRTT = time.Now()
}

func (bbr *BBRState) updatePacingRate() {
    btlBw := bbr.BtlBw.Get()
    pacingGain := bbr.PacingGainCycle[bbr.CycleIndex]
    bbr.PacingRate = btlBw * pacingGain
}

func (bbr *BBRState) updateCwnd() {
    bdp := bbr.computeBDP()
    cwndGain := 2.0  // Typical

    if bbr.Mode == BBRModeProbeRTT {
        bbr.Cwnd = 4
    } else {
        bbr.Cwnd = uint32(float64(bdp) * cwndGain)
    }
}

func (bbr *BBRState) computeBDP() uint32 {
    btlBw := bbr.BtlBw.Get()
    rtprop := bbr.RTprop.Get()

    bdpBytes := btlBw * rtprop.Seconds()
    bdpChunks := uint32(bdpBytes / 1400)  // Assume 1400 bytes/chunk

    return bdpChunks
}

func (bbr *BBRState) OnECN() {
    bbr.mu.Lock()
    defer bbr.mu.Unlock()

    // Treat ECN as congestion signal
    bbr.Cwnd = uint32(float64(bbr.Cwnd) * 0.9)  // Reduce by 10%
}
```

**coupling.go**:
```go
type CouplingController struct {
    GlobalCwnd    uint32
    ConfigCap     uint32  // Max total cwnd

    mu            sync.Mutex
}

func (cc *CouplingController) UpdateGlobalCwnd(paths []*ActivePath) {
    cc.mu.Lock()
    defer cc.mu.Unlock()

    sum := uint32(0)
    for _, ap := range paths {
        sum += ap.BBR.Cwnd
    }

    cc.GlobalCwnd = min(cc.ConfigCap, sum)
}

func (cc *CouplingController) OnCongestion(paths []*ActivePath) {
    cc.mu.Lock()
    defer cc.mu.Unlock()

    // Reduce global cwnd by 10%
    cc.GlobalCwnd = uint32(float64(cc.GlobalCwnd) * 0.9)

    // Redistribute to paths proportionally
    for _, ap := range paths {
        ap.BBR.Cwnd = cc.GlobalCwnd / uint32(len(paths))
    }
}
```

#### Tests
- `TestBBR_Startup_GrowthPhase`
- `TestBBR_Drain_ReduceInflight`
- `TestBBR_ProbeBW_Cycle`
- `TestBBR_ProbeRTT_Trigger`
- `TestBBR_ProbeRTT_CwndReduction`
- `TestBBR_OnECN_CwndReduction`
- `TestCoupling_GlobalCwnd`
- `TestCoupling_OnCongestion`

#### Acceptance Criteria
- [x] BBR state machine (Startup → Drain → ProbeBW → ProbeRTT)
- [x] BtlBw filter (max over 10 RTTs)
- [x] RTprop filter (min over 10s)
- [x] Pacing rate computed correctly
- [x] ProbeRTT every 10s, cwnd=4 for 200ms
- [x] ECN marks reduce cwnd
- [x] Global cwnd coupling implemented

---

### PR-7: Loss Recovery & Retransmission
**Duration**: 5 days
**Dependencies**: PR-2, PR-3, PR-5

#### Files to Create
```
core/dataplane/retransmit.go        (250 lines)
core/dataplane/fast_retransmit.go   (150 lines)
core/dataplane/retransmit_test.go   (200 lines)
```

#### Key Implementation

**retransmit.go**:
```go
type RetransmitEngine struct {
    Sender        *SenderState
    Scheduler     *MultipathScheduler

    DupAckThreshold  int  // 3 (fast retransmit)
    DupAckCount      map[uint64]int

    mu            sync.Mutex
}

func (re *RetransmitEngine) OnAck(ack *proto.Ack) {
    re.mu.Lock()
    defer re.mu.Unlock()

    // Check for duplicate ACK
    re.DupAckCount[ack.CumulativeAck]++

    if re.DupAckCount[ack.CumulativeAck] >= re.DupAckThreshold {
        // Fast retransmit
        re.fastRetransmit(ack.CumulativeAck + 1)
    }
}

func (re *RetransmitEngine) fastRetransmit(seq uint64) {
    chunk, ok := re.Sender.Inflight[seq]
    if !ok {
        return
    }

    // Select best path for retransmission
    pathID := re.Scheduler.SelectPath(seq)

    // Mark as retransmitted
    chunk.Retransmitted = true
    chunk.RetransmitCount++
    chunk.PathID = pathID
    chunk.SentAt = time.Now()

    // Enqueue for transmission
    // (actual transmission handled by send loop)
}

func (re *RetransmitEngine) CheckRTORetransmits() []uint64 {
    re.mu.Lock()
    defer re.mu.Unlock()

    now := time.Now()
    var retransmit []uint64

    for seq, chunk := range re.Sender.Inflight {
        if now.Sub(chunk.SentAt) > re.Sender.RTO.Get() {
            retransmit = append(retransmit, seq)

            // Select best path
            pathID := re.Scheduler.SelectPath(seq)
            chunk.PathID = pathID
            chunk.SentAt = now
            chunk.RetransmitCount++
            chunk.Retransmitted = true
        }
    }

    return retransmit
}
```

#### Tests
- `TestRetransmit_FastRetransmit_ThreeDupAcks`
- `TestRetransmit_RTO_Timeout`
- `TestRetransmit_PathSelection`
- `TestRetransmit_MarkRetransmitted`

#### Acceptance Criteria
- [x] Fast retransmit on 3 duplicate ACKs
- [x] RTO retransmit after timeout
- [x] Retransmits use best available path
- [x] Retransmit count tracked per chunk

---

### PR-8: Relay Queue Management (RED/ECN)
**Duration**: 5 days
**Dependencies**: PR-6

#### Files to Create
```
core/dataplane/relay_queue.go       (280 lines)
core/dataplane/red.go               (200 lines)
core/dataplane/relay_queue_test.go  (220 lines)
core/dataplane/red_test.go          (160 lines)
```

#### Key Implementation

**relay_queue.go**:
```go
type RelayQueue struct {
    NextHopToken  [16]byte
    Queue         []*Chunk
    Capacity      uint32  // 500 chunks default

    RED           *REDController

    mu            sync.Mutex
}

func (rq *RelayQueue) Enqueue(chunk *Chunk) error {
    rq.mu.Lock()
    defer rq.mu.Unlock()

    // Check capacity
    if uint32(len(rq.Queue)) >= rq.Capacity {
        return ErrQueueFull
    }

    // RED/ECN decision
    action := rq.RED.ShouldDrop(len(rq.Queue), int(rq.Capacity))

    switch action {
    case REDActionPass:
        rq.Queue = append(rq.Queue, chunk)
    case REDActionMark:
        chunk.MarkECN()
        rq.Queue = append(rq.Queue, chunk)
    case REDActionDrop:
        return ErrQueueDropped
    }

    return nil
}

func (rq *RelayQueue) Dequeue() *Chunk {
    rq.mu.Lock()
    defer rq.mu.Unlock()

    if len(rq.Queue) == 0 {
        return nil
    }

    chunk := rq.Queue[0]
    rq.Queue = rq.Queue[1:]
    return chunk
}

func (rq *RelayQueue) DepthPercent() uint32 {
    rq.mu.Lock()
    defer rq.mu.Unlock()

    return uint32(float64(len(rq.Queue)) / float64(rq.Capacity) * 100)
}
```

**red.go**:
```go
type REDController struct {
    MinThreshold  float64  // 0.2 (20%)
    MaxThreshold  float64  // 0.8 (80%)
    MaxP          float64  // 0.1 (10% max drop prob)

    ECNEnabled    bool
}

type REDAction int
const (
    REDActionPass REDAction = iota
    REDActionMark
    REDActionDrop
)

func (red *REDController) ShouldDrop(queueLen, capacity int) REDAction {
    utilization := float64(queueLen) / float64(capacity)

    if utilization < red.MinThreshold {
        return REDActionPass
    }

    if utilization > red.MaxThreshold {
        if red.ECNEnabled {
            return REDActionMark
        }
        return REDActionDrop
    }

    // Linear drop probability between min and max
    pb := red.MaxP * (utilization - red.MinThreshold) / (red.MaxThreshold - red.MinThreshold)

    if rand.Float64() < pb {
        if red.ECNEnabled {
            return REDActionMark
        }
        return REDActionDrop
    }

    return REDActionPass
}
```

#### Tests
- `TestRelayQueue_Enqueue_Capacity`
- `TestRelayQueue_RED_BelowMin`
- `TestRelayQueue_RED_AboveMax`
- `TestRelayQueue_RED_ECNMark`
- `TestRED_LinearDropProbability`

#### Acceptance Criteria
- [x] Queue capacity bounded (500 chunks)
- [x] RED thresholds configurable
- [x] ECN marking preferred over drop
- [x] Drop probability linear between min/max

---

### PR-9: Probing & PathCache Integration
**Duration**: 4-5 days
**Dependencies**: PR-4, Module 1 (PathCache)

#### Files to Create
```
core/dataplane/prober.go            (220 lines)
core/dataplane/prober_test.go       (180 lines)
```

#### Key Implementation

**prober.go**:
```go
type Prober struct {
    PathCache     *pathcache.PathCache

    ProbeInterval time.Duration  // 30-45s
    ProbeBudget   int            // Max 20 concurrent
    ProbeRate     int            // Max 10/sec

    ActiveProbes  map[ProbeID]*ActiveProbe

    mu            sync.Mutex
}

type ActiveProbe struct {
    ProbeID       ProbeID
    PathID        pathcache.PathID
    SentAt        time.Time
    ReplyTimeout  time.Duration  // 2s
}

func (p *Prober) ProbePathCold(exitID NodeID) ([]*pathcache.Path, error) {
    p.mu.Lock()
    defer p.mu.Unlock()

    // Get up to 5 candidate paths
    candidates := p.PathCache.GetPaths(exitID, 5)

    // Probe in parallel (respecting budget)
    var wg sync.WaitGroup
    results := make(chan *ProbeResult, len(candidates))

    for i, path := range candidates {
        if i >= p.ProbeBudget {
            break
        }

        wg.Add(1)
        go func(path *pathcache.Path) {
            defer wg.Done()
            result := p.probePathSync(path)
            results <- result
        }(path)
    }

    wg.Wait()
    close(results)

    // Collect results and select best 2-3
    var successful []*pathcache.Path
    for result := range results {
        if result.Success {
            successful = append(successful, result.Path)
        }
    }

    // Sort by RTT
    sort.Slice(successful, func(i, j int) bool {
        return successful[i].Metrics.RTT < successful[j].Metrics.RTT
    })

    // Return top 2-3
    k := 2
    if len(successful) >= 3 {
        k = 3
    }
    if len(successful) < k {
        k = len(successful)
    }

    return successful[:k], nil
}

func (p *Prober) probePathSync(path *pathcache.Path) *ProbeResult {
    probeID := generateProbeID()
    start := time.Now()

    probe := &proto.Probe{
        Proto:     0x0002,
        ProbeId:   probeID[:],
        Timestamp: start.UnixNano(),
    }

    // Send probe (transport layer handles actual sending)
    // ...

    // Wait for ProbeAck with timeout
    timeout := 2 * time.Second
    select {
    case ack := <-p.waitForProbeAck(probeID):
        rtt := time.Since(start)
        path.Metrics.RTT = rtt
        return &ProbeResult{Success: true, Path: path, RTT: rtt}
    case <-time.After(timeout):
        return &ProbeResult{Success: false, Path: path}
    }
}

func (p *Prober) ProbePathWarm() {
    // Periodic probing of active paths
    ticker := time.NewTicker(p.ProbeInterval)
    defer ticker.Stop()

    for range ticker.C {
        // Probe all cached paths to keep metrics fresh
        // (Rate-limited by ProbeBudget and ProbeRate)
    }
}
```

#### Tests
- `TestProber_ProbePathCold_ParallelProbes`
- `TestProber_ProbePathCold_SelectBest`
- `TestProber_ProbePathWarm_Interval`
- `TestProber_ProbeBudget_Limit`

#### Acceptance Criteria
- [x] Cold-start probes 5 candidates in parallel
- [x] Selects best 2-3 paths by RTT
- [x] Warm-start uses cached paths immediately
- [x] Probe budget enforced (max 20 concurrent)
- [x] Probe rate limited (max 10/sec)

---

### PR-10: Integration Tests & Documentation
**Duration**: 6-7 days
**Dependencies**: All previous PRs

#### Files to Create
```
test/integration/multipath_test.go          (400 lines)
test/integration/failover_test.go           (300 lines)
test/integration/staleness_test.go          (200 lines)
docs/MODULE2_DATAPLANE.md                   (800 lines)
```

#### Integration Tests

**multipath_test.go**:
```go
func TestMultipath_ThroughputDualPath(t *testing.T) {
    // Setup: 1 Exit, 2 Relays, 1 Client
    exit := startExit(t)
    relay1 := startRelay(t)
    relay2 := startRelay(t)
    client := startClient(t)

    // Send large payload (10MB)
    payload := make([]byte, 10*1024*1024)
    rand.Read(payload)

    err := client.SendFlow(exit.NodeID, payload)
    require.NoError(t, err)

    // Verify both paths used
    path1Chunks := relay1.GetChunkCount()
    path2Chunks := relay2.GetChunkCount()

    assert.Greater(t, path1Chunks, 0)
    assert.Greater(t, path2Chunks, 0)

    // Verify roughly balanced (within 30%)
    ratio := float64(path1Chunks) / float64(path2Chunks)
    assert.InDelta(t, 1.0, ratio, 0.3)
}

func TestMultipath_HeterogeneousRTT(t *testing.T) {
    // Setup: Add artificial delay to relay1
    exit := startExit(t)
    relay1 := startRelayWithDelay(t, 50*time.Millisecond)
    relay2 := startRelay(t)
    client := startClient(t)

    // Send payload
    payload := make([]byte, 1*1024*1024)
    err := client.SendFlow(exit.NodeID, payload)
    require.NoError(t, err)

    // Verify scheduler shifted load to relay2 (lower RTT)
    path1Chunks := relay1.GetChunkCount()
    path2Chunks := relay2.GetChunkCount()

    // Expect relay2 to carry more load
    assert.Greater(t, path2Chunks, path1Chunks)
}
```

**failover_test.go**:
```go
func TestFailover_FastRecovery(t *testing.T) {
    exit := startExit(t)
    relay1 := startRelay(t)
    relay2 := startRelay(t)
    client := startClient(t)

    // Start flow
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    go func() {
        payload := make([]byte, 10*1024*1024)
        client.SendFlowContinuous(ctx, exit.NodeID, payload)
    }()

    // Wait for flow to establish
    time.Sleep(500 * time.Millisecond)

    // Kill relay1
    relay1.Shutdown()

    // Measure disruption time
    startDisruption := time.Now()

    // Wait for recovery
    for {
        if client.IsFlowHealthy() {
            break
        }
        time.Sleep(10 * time.Millisecond)
    }

    disruptionTime := time.Since(startDisruption)

    // Verify failover < 1s
    assert.Less(t, disruptionTime, 1*time.Second)
}
```

**staleness_test.go**:
```go
func TestStaleness_TOO_STALE_NoNewFlows(t *testing.T) {
    client := startClient(t)

    // Set client to TOO_STALE
    client.SetStaleness(runtime.TOO_STALE)

    // Attempt to create new flow
    err := client.SendFlow(exit.NodeID, []byte("test"))

    // Should fail (per degradation policy)
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "TOO_STALE")
}

func TestStaleness_TOO_STALE_ExistingFlowsContinue(t *testing.T) {
    client := startClient(t)

    // Establish flow while FRESH
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    go func() {
        payload := make([]byte, 1*1024*1024)
        client.SendFlowContinuous(ctx, exit.NodeID, payload)
    }()

    time.Sleep(500 * time.Millisecond)

    // Set to TOO_STALE
    client.SetStaleness(runtime.TOO_STALE)

    // Existing flow should continue
    time.Sleep(2 * time.Second)

    assert.True(t, client.IsFlowHealthy())
}
```

#### Documentation (MODULE2_DATAPLANE.md)

**Structure**:
1. Overview
2. Packet Formats (HopHeader, ChunkPayload, ACK/SACK)
3. Flow Lifecycle (Setup → Established → Closing → Closed)
4. Multipath Scheduling (Delay-aware algorithm)
5. Congestion Control (BBR state machine, coupling)
6. Loss Recovery (Fast retransmit, RTO)
7. Relay Queue Management (RED/ECN parameters)
8. Probing (Cold-start vs warm-start)
9. Failure Handling (Path failure, relay failure)
10. Configuration Reference
11. Performance Tuning Guide
12. Troubleshooting

#### Tests
- 6 integration test scenarios (multipath, failover, staleness, loss, reordering, ECN)
- Performance tests with metrics collection

#### Acceptance Criteria
- [x] All integration tests pass
- [x] Performance targets met (TTFB, failover time)
- [x] Documentation complete with examples
- [x] Configuration reference provided

---

## FINAL ACCEPTANCE CHECKLIST - MODULE 2

### Functional Requirements
- [ ] **[A] OST byte stream**: Chunking, sequencing, reassembly working
- [ ] **[B] ACK/SACK**: Cumulative ACK + up to 4 SACK ranges
- [ ] **[C] Multipath**: 2-3 active paths, delay-aware scheduling
- [ ] **[D] Congestion Control**: BBR state machine + coupling
- [ ] **[E] Relay Queue**: RED/ECN with configurable thresholds
- [ ] **[F] Probing**: Cold-start <500ms, warm-start <100ms

### Performance Targets
- [ ] Warm-start TTFB < 100ms
- [ ] Cold-start TTFB < 500ms
- [ ] Failover time < 1s (typical)
- [ ] Reordering bound < 5%
- [ ] CPU usage documented at target throughput

### Testing
- [ ] 60+ unit tests (all passing)
- [ ] 6 integration test scenarios (all passing)
- [ ] Performance tests with metrics
- [ ] Staleness compliance verified

### Code Quality
- [ ] No secrets in logs/diagnostics
- [ ] Bounded resources (buffers, queues, inflight maps)
- [ ] No panics in hot paths
- [ ] Profiling-ready (pprof integration)

### Documentation
- [ ] MODULE2_DATAPLANE.md complete (800 lines)
- [ ] Packet formats documented
- [ ] Configuration reference provided
- [ ] Troubleshooting guide included

### Hard Constraints
- [ ] NO CP server endpoint
- [ ] Relays never decrypt E2E payloads
- [ ] Forward secrecy (per-chunk keys)
- [ ] Staleness behavior preserved
- [ ] No retry storms, no oscillation

---

## PR TIMELINE ESTIMATE

| PR | Duration | Team Size | Parallelizable |
|----|----------|-----------|----------------|
| PR-1: Protobuf | 2-3 days | 1 dev | Solo |
| PR-2: Sender State | 4-5 days | 1 dev | Solo |
| PR-3: Receiver State | 4-5 days | 1 dev | Parallel with PR-2 |
| PR-4: Path Management | 5-6 days | 1 dev | After PR-2 |
| PR-5: Scheduler | 5-6 days | 1 dev | After PR-4 |
| PR-6: BBR + Coupling | 6-7 days | 2 devs | After PR-4, PR-5 |
| PR-7: Retransmission | 5 days | 1 dev | After PR-2, PR-3 |
| PR-8: Relay Queue | 5 days | 1 dev | After PR-6 |
| PR-9: Probing | 4-5 days | 1 dev | After PR-4 |
| PR-10: Integration | 6-7 days | 2 devs | After all PRs |

**Total**: ~50-60 developer-days (6-8 weeks with 2-3 devs in parallel)

---

## IMPLEMENTATION NOTES

### Parallelization Strategy
- PR-2 (Sender) and PR-3 (Receiver) can be developed in parallel
- PR-4, PR-5, PR-6 must be sequential (dependencies)
- PR-7, PR-8, PR-9 can be parallel after their dependencies met
- PR-10 requires all previous PRs complete

### Risk Mitigation
1. **BBR Complexity**: PR-6 has highest complexity, allocate senior dev
2. **Integration Testing**: Reserve extra time for PR-10 (unexpected issues common)
3. **Performance**: Early profiling in PR-5/PR-6 to catch allocation hotspots

### Testing Strategy
- Unit tests required for each PR (no merging without tests)
- Integration tests in PR-10 validate end-to-end behavior
- Performance tests establish baseline for future optimization

---

## DEPENDENCIES ON MODULE 1

Module 2 relies on these Module 1 components:
- `core/runtime/degradation_policy.go` - Staleness behavior
- `core/pathcache/*.go` - Path ranking and storage
- `core/proto/admin.proto` - Node roles and identity
- `core/gossip/budgets.go` - Probe budget enforcement

**No breaking changes to Module 1 expected.**

---

## NEXT STEPS AFTER MODULE 2

### Module 3: NAT Traversal
- STUN/TURN integration
- Hole punching for symmetric NAT
- Relay fallback for restrictive NAT

### Module 4: Production Hardening
- Graceful shutdown
- Configuration hot-reload
- Metrics exporters (Prometheus)
- Distributed tracing (optional)

### Module 5: Advanced Features
- Adaptive chunking (jumbo frames, path MTU discovery)
- Forward error correction (FEC)
- Application-layer multiplexing

---

**END OF MODULE 2 IMPLEMENTATION PLAN**
