# MESHX Module 2 - PR-9: Flow Lifecycle + Backpressure

**Date**: 2026-01-26
**Commit**: 541db16
**Status**: COMPLETE
**Lines Added**: ~1000 (implementation + integration + tests)
**Tests**: 263 total tests passing (+18 from PR-9)

---

## OVERVIEW

PR-9 implements flow lifecycle state management and sender-receiver backpressure control. Includes graceful shutdown, abort handling, receiver window enforcement, pressure-based pacing rate reduction, and relay queue congestion signaling with hysteresis.

---

## IMPLEMENTATION

### Core Components

**flow_lifecycle.go** (200 lines):
- `FlowLifecycleManager`: State machine with timeout tracking
- States: `ESTABLISHING → ACTIVE → DRAINING → CLOSED/ABORTED`
- Timeouts:
  - Establish: 5s (handshake completion)
  - Idle: 30s (no activity)
  - Drain: 2s (graceful shutdown)
- Terminal states: `CLOSED` (graceful), `ABORTED` (error/timeout)
- Callbacks: `onAbort(reason)`, `onClose()`
- Activity tracking: `Touch()` updates `lastActivity`

**backpressure.go** (250 lines):
- `BackpressureManager`: Sender-receiver flow control
  - Receiver-advertised window (chunks)
  - Buffer pressure tracking (0-100%)
  - Pressure backoff with hysteresis
  - Pacing rate reduction (50% at high pressure)
- `RelayQueueWatermark`: Relay congestion signaling
  - High watermark: 80% of capacity
  - Low watermark: 50% of capacity
  - Hysteresis prevents flapping
  - Queue utilization calculation

**flow_lifecycle_test.go** (350 lines):
- 25 comprehensive tests covering:
  - State transitions (valid and invalid)
  - Timeout detection (establish, idle, drain)
  - Abort from any state
  - Terminal state validation
  - Backpressure window clamping
  - Pressure-based pacing rate reduction
  - Relay queue watermark thresholds
  - Hysteresis behavior

### Integration Points

**flow.go** (modified):
- Added `Lifecycle *FlowLifecycleManager` to `Flow` struct
- Initialized in `NewFlow()`
- Added `Backpressure *BackpressureManager` to `SenderState` struct

**relay.go** (modified):
- Added `QueueWatermark *RelayQueueWatermark` to `RelayFlow` struct
- Added `QueueSize uint32` for current queue occupancy
- Methods:
  - `UpdateQueueSize(size uint32) bool` - returns true if congestion detected
  - `IsCongested() bool` - current congestion state
  - `GetQueueUtilization() float64` - 0-100% utilization

**integration_test.go** (modified):
- 6 new end-to-end tests:
  - `TestE2E_FlowLifecycleTransitions` - full lifecycle path
  - `TestE2E_FlowLifecycleAbort` - abort from any state
  - `TestE2E_BackpressureWindowClamping` - sender respects window
  - `TestE2E_BackpressurePacingRateReduction` - 50% rate reduction
  - `TestE2E_RelayQueueCongestion` - watermark detection
  - `TestE2E_RelayQueueUtilization` - utilization calculation

---

## KEY FEATURES

### Flow Lifecycle State Machine

```
ESTABLISHING --[Establish()]--> ACTIVE --[BeginDrain()]--> DRAINING --[Close()]--> CLOSED
     |                             |                           |
     +---[Abort(reason)]----------+---[Abort(reason)]---------+----------> ABORTED
```

**Timeouts**:
- `ESTABLISHING`: 5s timeout if handshake doesn't complete
- `ACTIVE`: 30s idle timeout if no activity (reset via `Touch()`)
- `DRAINING`: 2s timeout for graceful shutdown

**Terminal States**:
- `CLOSED`: Normal graceful shutdown (triggers `onClose()`)
- `ABORTED`: Fatal error or timeout (triggers `onAbort(reason)`)

### Backpressure Management

**Receiver Window**:
- Advertised in `FlowSetupAck` (initial) and `WindowUpdate` messages
- Sender calls `ClampInflight(desiredInflight)` to respect window
- Example: receiver advertises 100 chunks, sender limited to 100 inflight

**Buffer Pressure**:
- Receiver calculates: `pressure = (bufferUsed / bufferCapacity) * 100`
- Sent in `Ack` or `WindowUpdate` messages
- Sender activates backoff if pressure >= 80%

**Pressure Backoff**:
- Reduces pacing rate by 50%
- Active for 1 second minimum
- Deactivates only if pressure < 50% (hysteresis)

**Integration**:
```go
// Sender loop pseudocode
basePacingRate := path.BBR.GetPacingRate()
actualPacingRate := sender.Backpressure.ComputePacingRateWithBackoff(basePacingRate)
pacer.SetRate(actualPacingRate)

desiredInflight := calculateDesiredInflight()
actualInflight := sender.Backpressure.ClampInflight(desiredInflight)
```

### Relay Queue Watermarks

**Watermark Thresholds**:
- Capacity: 1000 chunks (default)
- High watermark: 800 chunks (80%)
- Low watermark: 500 chunks (50%)

**Hysteresis**:
- Congestion detected when size crosses high watermark (rising)
- Congestion cleared when size crosses low watermark (falling)
- Prevents flapping at mid-range occupancy

**Relay Integration**:
```go
// Relay enqueue chunk
flow.UpdateQueueSize(currentQueueSize)
if flow.IsCongested() {
    // Signal congestion to upstream (ECN marking, rate limit, etc.)
}
```

---

## TESTS (25 new in flow_lifecycle_test.go + 6 in integration_test.go)

**Unit Tests** (flow_lifecycle_test.go):
- `TestNewFlowLifecycleManager` - initialization
- `TestFlowLifecycle_EstablishingToActive` - valid transition
- `TestFlowLifecycle_ActiveToDraining` - graceful shutdown start
- `TestFlowLifecycle_DrainingToClosed` - graceful completion
- `TestFlowLifecycle_AnyToAborted` - abort from all states
- `TestFlowLifecycle_InvalidTransitions` - reject invalid transitions
- `TestFlowLifecycle_EstablishTimeout` - handshake timeout
- `TestFlowLifecycle_IdleTimeout` - inactivity timeout
- `TestFlowLifecycle_TouchResetsIdle` - activity resets idle timer
- `TestFlowLifecycle_DrainTimeout` - drain timeout
- `TestFlowLifecycle_AbortCallback` - abort callback invoked
- `TestFlowLifecycle_CloseCallback` - close callback invoked
- `TestFlowLifecycleState_String` - string representation
- `TestTimeoutEvent_String` - timeout event strings
- `TestNewBackpressureManager` - initialization
- `TestBackpressure_UpdateAdvertisedWindow` - window updates
- `TestBackpressure_UpdateBufferPressure` - pressure tracking
- `TestBackpressure_ClampInflight` - window enforcement
- `TestBackpressure_ComputePacingRateWithBackoff` - rate reduction
- `TestBackpressure_BackoffExpiry` - backoff timer expiry
- `TestNewRelayQueueWatermark` - watermark initialization
- `TestRelayQueue_CongestionDetection` - threshold crossing
- `TestRelayQueue_Hysteresis` - mid-range stability
- `TestRelayQueue_GetUtilization` - utilization calculation
- `TestBackpressure_EndToEnd` - full backpressure flow

**Integration Tests** (integration_test.go):
- `TestE2E_FlowLifecycleTransitions` - full lifecycle path
- `TestE2E_FlowLifecycleAbort` - abort from any state
- `TestE2E_BackpressureWindowClamping` - window enforcement
- `TestE2E_BackpressurePacingRateReduction` - 50% rate reduction
- `TestE2E_RelayQueueCongestion` - watermark detection
- `TestE2E_RelayQueueUtilization` - utilization calculation

**All 263 tests passing, race detector clean**

---

## ACCEPTANCE CRITERIA

✅ Flow lifecycle state machine (ESTABLISHING → ACTIVE → DRAINING → CLOSED/ABORTED)
✅ Timeout detection (establish 5s, idle 30s, drain 2s)
✅ Graceful close and abort transitions
✅ Receiver window enforcement (sender clamps inflight)
✅ Buffer pressure tracking (0-100%)
✅ Pressure backoff (50% rate reduction at 80% pressure)
✅ Relay queue watermarks (80% high, 50% low)
✅ Hysteresis prevents flapping
✅ Thread-safe concurrent access
✅ Terminal state callbacks (onAbort, onClose)

---

## FILES CREATED/MODIFIED

**Created**:
- `core/dataplane/flow_lifecycle.go` (200 lines)
- `core/dataplane/backpressure.go` (250 lines)
- `core/dataplane/flow_lifecycle_test.go` (350 lines)

**Modified**:
- `core/dataplane/flow.go` (+3 lines) - Add Lifecycle and Backpressure fields
- `core/dataplane/relay.go` (+40 lines) - Add QueueWatermark and methods
- `core/dataplane/integration_test.go` (+180 lines) - Add 6 integration tests

---

## EXAMPLE USAGE

### Lifecycle Management

```go
// Create flow
flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)

// Handshake completes
if err := flow.Lifecycle.Establish(); err != nil {
    return err // Invalid transition
}

// Send data...
flow.Lifecycle.Touch() // Reset idle timer on activity

// Graceful shutdown
if err := flow.Lifecycle.BeginDrain(); err != nil {
    return err
}
// Drain pending chunks...
if err := flow.Lifecycle.Close(); err != nil {
    return err
}

// Or abort on error
flow.Lifecycle.Abort("connection lost")

// Check terminal state
if flow.Lifecycle.IsTerminal() {
    // Cleanup resources
}
```

### Backpressure Control

```go
// Sender initialization
sender := &SenderState{
    Backpressure: NewBackpressureManager(100), // Initial window: 100 chunks
}

// Receiver sends WindowUpdate
sender.Backpressure.UpdateAdvertisedWindow(200)

// Receiver sends buffer pressure in Ack
sender.Backpressure.UpdateBufferPressure(85.0) // 85% full

// Sender checks backoff
if sender.Backpressure.ShouldBackoff() {
    // Reduce pacing rate
    basePacingRate := path.BBR.GetPacingRate()
    actualRate := sender.Backpressure.ComputePacingRateWithBackoff(basePacingRate)
    pacer.SetRate(actualRate) // 50% of base rate
}

// Sender clamps inflight
desiredInflight := uint32(150)
actualInflight := sender.Backpressure.ClampInflight(desiredInflight)
// actualInflight = 100 (clamped to advertised window)
```

### Relay Queue Watermarks

```go
// Relay flow initialization
flow := &RelayFlow{
    QueueWatermark: NewRelayQueueWatermark(1000), // 1000 chunk capacity
    QueueSize:      0,
}

// Update queue size after enqueue/dequeue
congestionDetected := flow.UpdateQueueSize(850) // 85% full
if congestionDetected {
    // High watermark crossed (80%)
    // Signal congestion upstream
}

// Check congestion state
if flow.IsCongested() {
    // Apply backpressure (drop, ECN mark, etc.)
}

// Get utilization
util := flow.GetQueueUtilization() // 85.0%
```

---

## INVARIANTS

1. **Lifecycle**:
   - State transitions are monotonic except for `Abort()` (can transition from any state)
   - Terminal states (`CLOSED`, `ABORTED`) cannot transition to other states
   - `Touch()` only resets idle timer in `ACTIVE` state

2. **Backpressure**:
   - Inflight chunks never exceed advertised window
   - Pressure backoff remains active for minimum 1 second
   - Pressure backoff only deactivates if pressure < 50% (hysteresis)

3. **Relay Watermarks**:
   - Congestion detected only when size >= high watermark (80%)
   - Congestion cleared only when size <= low watermark (50%)
   - Hysteresis guarantees no flapping in mid-range (50%-80%)

---

## NEXT STEPS

**PR-10** (Final Hardening):
- Integration test suite (2-path bulk transfer, loss recovery, failover)
- CI-short soak test (90-120s, goroutine/heap plateau check)
- Invariant validation harness
- Final documentation (MODULE2_FINAL_SUMMARY.md, MODULE2_INVARIANTS.md)

---

Progress: 9/10 PRs complete (90%)
