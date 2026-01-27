# MESHX Threat Model: Resource Exhaustion Defenses

**Document Version:** Phase 5.6 Sprint 4
**Last Updated:** 2026-01-27
**Status:** Production Hardening Complete

## Overview

MESHX is designed to operate in hostile network environments where adversaries may attempt to exhaust node resources through various attack vectors. This document describes the resource exhaustion attacks we defend against and the mitigation strategies implemented.

## Threat Categories

### 1. Goroutine Exhaustion

**Attack Vector:**
- Malicious peer spawns unbounded handler goroutines by sending rapid stream/chunk traffic
- Attacker opens many connections without proper cleanup
- Handler functions block indefinitely, accumulating goroutines

**Mitigations Implemented (Sprint 1):**

#### Bounded Worker Pools (dataplane_adapter.go)
- **Max workers per session:** 4-8 (configurable, default 4)
- **Handler queue:** Bounded to 256 jobs with tail-drop policy
- **Metrics:** `HandlerQueueLen`, `HandlerDropped` expose saturation
- **Lifecycle:** All workers tracked with `WaitGroup`, exit on context cancellation

#### WaitGroup Tracking (gossip.go)
- Every `handleStream` goroutine tracked: `wg.Add(1)` before spawn, `defer wg.Done()` in handler
- Shutdown waits for all goroutines before closing sessions
- Prevents goroutine leaks during node shutdown

#### Shutdown Sequencing (node.go)
- Proper order: signal stop → wait for goroutines → close adapters → close sessions
- Prevents race conditions where goroutines access closed sessions
- Test: `TestGracefulShutdown` verifies clean termination

**Attack Resistance:**
- ✅ Bounded goroutine count per session (4-8 workers + 1 send worker)
- ✅ Attacker cannot spawn unlimited goroutines
- ✅ Queue saturation drops new work instead of blocking/spawning

---

### 2. Flow Table Exhaustion

**Attack Vector:**
- Malicious client floods exit node with `FlowSetup` messages
- Each flow consumes memory (sender/receiver state, buffers)
- Uncapped flow table leads to OOM

**Mitigations Implemented (Sprint 2, Task 4):**

#### Bounded Flow Tables (exit_handler.go)
- **Global limit:** Max 1024 active flows per exit node
- **Per-client limit:** Max 16 flows per client NodeID
- **TTL:** 5-minute inactivity timeout with 60-second GC interval
- **Eviction:** LRU eviction when at capacity
- **Metrics:** `EvictedFlows`, `TotalFlowsSeen` track enforcement

**Attack Resistance:**
- ✅ Single malicious client capped at 16 flows
- ✅ Total memory footprint bounded: `1024 flows * ~8KB = ~8MB`
- ✅ Stale flows auto-evicted after 5 minutes
- ✅ LRU eviction ensures oldest flows dropped when full

---

### 3. Session Accumulation

**Attack Vector:**
- Attacker establishes connections but goes silent (no traffic)
- Sessions remain open indefinitely, consuming file descriptors and memory
- Node hits OS limits on open connections

**Mitigations Implemented (Sprint 2, Task 6):**

#### Session Liveness Detection (node.go)
- **Activity tracking:** Per-session `LastActivity` timestamp updated on each message
- **Reaper:** Runs every 30 seconds, closes sessions idle >2 minutes
- **Proper cleanup:** Closes adapter (stops workers) before session
- **WaitGroup tracking:** Reaper goroutine tracked, exits on shutdown

**Attack Resistance:**
- ✅ Silent connections closed after 2 minutes
- ✅ Bounded session count: limited by reaper enforcement
- ✅ File descriptor leaks prevented

---

### 4. Queue Saturation

**Attack Vector:**
- Fast sender overwhelms slow receiver, filling bounded queues
- Blocked send operations deadlock or accumulate backpressure
- Cascading failures across subsystems

**Mitigations Implemented (Sprint 1 & 3):**

#### Non-Blocking Queue Operations
- **Adapter send queue (dataplane_adapter.go):** Bounded 256, tail-drop on full
- **Handler queue (dataplane_adapter.go):** Bounded 256, tail-drop on full
- **Client event channel (client.go):** Bounded 16, non-blocking send with drop counter

**Metrics:**
- `ChunksDropped` - Send queue saturation
- `HandlerDropped` - Handler queue saturation
- `EventsDropped` - Client event channel saturation

**Attack Resistance:**
- ✅ No blocking sends that can deadlock
- ✅ Saturation detected via metrics
- ✅ Graceful degradation: drop excess load instead of crash

---

### 5. Handshake Timeouts

**Attack Vector:**
- Attacker initiates handshake but never completes
- Connection slots consumed by half-open connections
- Slowloris-style resource exhaustion

**Mitigations Implemented (Sprint 2, Task 5):**

#### Bounded Handshake Time (handshake.go)
- **Timeout:** 10 seconds for `OpenStreamSync` and `AcceptStream`
- **Context propagation:** All handshake operations respect deadline
- **Early termination:** Failed handshakes release resources immediately

**Attack Resistance:**
- ✅ Half-open connections closed after 10 seconds
- ✅ Bounded memory/FD usage during handshake phase

---

### 6. Malformed Input / Panic Attacks

**Attack Vector:**
- Malicious peer sends malformed messages to trigger panics
- Unexpected input causes division by zero, array bounds, etc.
- Single panic crashes entire node

**Mitigations Implemented (Sprint 3, Task 10):**

#### Zero Panic Policy
- **Audit:** All `panic()` calls removed from production paths
- **Safe fallbacks:** Invalid inputs return errors or safe defaults
- **Example (normalizer/sizing.go):** `Int63n(n<=0)` returns 0 instead of panic

**Attack Resistance:**
- ✅ No single malformed message can crash node
- ✅ Errors logged and metrics incremented instead of crash

---

## Attack Scenarios & Effectiveness

### Scenario 1: Malicious Client FloodSetup Attack
**Attack:** Client sends 1000 `FlowSetup` messages in 1 second

**Defense Layers:**
1. Per-client limit (16 flows) blocks 17th request immediately
2. Handler queue (256) absorbs burst without blocking
3. Global limit (1024) protects against distributed attack (64 malicious clients)
4. Eviction metrics (`EvictedFlows`) alert operators

**Result:** ✅ Exit node stable, attacker capped at 16 flows, excess dropped

---

### Scenario 2: Silent Connection Accumulation
**Attack:** 100 attackers connect, send no traffic, hold connections open

**Defense Layers:**
1. Session reaper closes idle connections after 2 minutes
2. Max 100 sessions * 2 minutes = bounded resource usage
3. File descriptors released on timeout

**Result:** ✅ All attacker sessions reaped within 2 minutes

---

### Scenario 3: Rapid Chunk Flood
**Attack:** Client sends 10,000 chunks/second to overwhelm handler workers

**Defense Layers:**
1. Bounded handler queue (256) absorbs burst
2. Tail-drop discards excess (HandlerDropped metric increments)
3. Worker pool (4-8 workers) processes at sustainable rate
4. No goroutine spawn, no OOM

**Result:** ✅ Node remains stable, excess chunks dropped, metrics show saturation

---

## Monitoring & Detection

### Key Metrics for Operators

#### Node-Level (NodeStats)
```
TotalSessions       - Track connection count
TotalChunksDropped  - Send queue saturation indicator
TotalHandlerDropped - Handler saturation indicator
```

#### Exit Node (ExitStats)
```
ActiveFlows    - Current flow count
EvictedFlows   - Total evicted (LRU + TTL)
TotalFlowsSeen - Historical flow attempts
```

#### Client (Status)
```
EventsDropped - Event channel backpressure
```

### Alert Thresholds (Recommended)
- **TotalHandlerDropped > 100/min** → Handler saturation, possible attack
- **EvictedFlows rapidly increasing** → Flow flood attack
- **ActiveFlows = 1024** → Global limit reached
- **TotalSessions > expected + 50%** → Possible connection flood

---

## Residual Risks & Future Work

### Not Yet Defended
1. **Bandwidth exhaustion:** No per-client bandwidth limits (future work)
2. **CPU exhaustion via crypto ops:** No rate limiting on decryption (future work)
3. **Memory exhaustion via large messages:** No max message size enforced (future work)

### Recommended Enhancements
- Add per-client bandwidth rate limiting
- Implement adaptive backpressure (reduce accepted load under saturation)
- Add max message size validation (e.g., 64KB limit)
- Implement proof-of-work challenges for resource-intensive operations

---

## References

- Phase 5.6 Sprint 1: Goroutine leak fixes
- Phase 5.6 Sprint 2: Bounded growth, timeouts, liveness
- Phase 5.6 Sprint 3: Graceful degradation, backpressure
- Integration tests: `core/node/integration_test.go`

**Contact:** MESHX Security Team
**Last Review:** Phase 5.6 completion
