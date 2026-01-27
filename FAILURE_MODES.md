# MESHX Failure Modes & Degradation Behavior

**Document Version:** Phase 5.6 Sprint 4
**Last Updated:** 2026-01-27
**Status:** Production Hardening Complete

## Overview

This document describes the expected behavior of MESHX nodes when system resources become saturated or exhausted. All failure modes are designed to degrade gracefully rather than crash, with observable metrics for operators.

---

## Failure Mode 1: Handler Queue Saturation

### Trigger Conditions
- Incoming chunk rate exceeds handler worker processing capacity
- Handler worker pool (4-8 workers) cannot keep up with traffic
- Handler queue (256 slots) fills completely

### Degradation Behavior
**Phase:** Tail-drop packet loss
- New incoming chunks dropped immediately (non-blocking send fails)
- `HandlerDropped` counter increments (atomic uint64)
- Logged at DEBUG level: "Handler queue full, dropped chunk"
- Already-queued chunks processed normally

### Observable Symptoms
```
NodeStats.TotalHandlerDropped > 0    # Drops detected
SessionIOStats.HandlerQueueLen = 256 # Queue at capacity
Logs: "Handler queue full"
```

### User Impact
- ⚠️ **Latency increase:** Chunks that make it through experience normal latency
- ⚠️ **Packet loss:** Excess chunks discarded
- ✅ **No crash:** Node remains operational
- ✅ **Bounded memory:** Queue size fixed at 256 * ~2KB = ~512KB

### Recovery
- Automatic: When traffic subsides, queue drains and drops cease
- No operator intervention required
- Persistent high drops → investigate traffic patterns or increase worker count (future tuning)

---

## Failure Mode 2: Send Queue Saturation

### Trigger Conditions
- Outbound chunk send rate exceeds network/peer capacity
- TCP/QUIC flow control backpressure
- Send queue (256 slots) fills completely

### Degradation Behavior
**Phase:** Tail-drop on send
- `SendChunk()` returns `ErrQueueFull` immediately (non-blocking)
- `ChunksDropped` counter increments
- Logged at DEBUG level: "Failed to send chunk to next hop"
- No goroutine blocking or accumulation

### Observable Symptoms
```
NodeStats.TotalChunksDropped > 0    # Drops detected
SessionIOStats.QueueSize = 256      # Queue at capacity
SessionIOStats.ChunksSent stalled   # Send rate plateaus
```

### User Impact
- ⚠️ **Data loss:** Dropped chunks not retransmitted (application-layer must handle)
- ⚠️ **Flow disruption:** Applications may see incomplete data
- ✅ **No deadlock:** Sender continues operating
- ✅ **Bounded memory:** Queue size fixed at 256 * ~2KB = ~512KB

### Recovery
- Automatic: When receiver catches up or peer recovers, queue drains
- Persistent drops → investigate: slow peer, network congestion, or oversubscription

---

## Failure Mode 3: Flow Table Exhaustion (Exit Node)

### Trigger Conditions
- **Global limit:** 1024 active flows on exit node
- **Per-client limit:** 16 flows from single client NodeID
- New `FlowSetup` arrives when at capacity

### Degradation Behavior (Global Limit)
**Phase 1:** LRU eviction
- Oldest flow (by `LastSeen` timestamp) evicted
- `CloseFlow()` called: cancels context, deletes from maps, decrements counters
- `EvictedFlows` metric increments
- Logged at DEBUG: "Evicting oldest flow (at capacity)"

**Phase 2:** New flow admitted
- Evicted flow's slot reused for new flow
- `TotalFlowsSeen` increments
- New flow tracked normally

### Degradation Behavior (Per-Client Limit)
**Phase:** Reject with error
- `ProcessFlowSetup()` returns error: "client flow limit exceeded"
- No flow created, no state allocated
- Logged at WARN: "Client flow limit exceeded"
- Client NodeID's flow count remains at 16

### Observable Symptoms
```
ExitStats.ActiveFlows = 1024           # Global limit reached
ExitStats.EvictedFlows increasing      # Evictions occurring
Logs: "Evicting oldest flow"
```

### User Impact
- ⚠️ **Flow termination:** Oldest flows closed without notification
- ⚠️ **Connection disruption:** Applications using evicted flows experience failure
- ✅ **DoS prevention:** Single malicious client capped at 16 flows
- ✅ **Bounded memory:** Max 1024 flows * ~8KB = ~8MB

### Recovery
- Automatic: Flows with recent activity (`LastSeen` updated) protected from eviction
- Stale flows (>5min idle) garbage collected every 60s
- Persistent evictions → investigate: legitimate traffic spike or attack

---

## Failure Mode 4: Session Timeout (Idle Connections)

### Trigger Conditions
- No message received from peer for >2 minutes
- `LastActivity` timestamp exceeds idle timeout
- Session reaper loop (runs every 30s) detects staleness

### Degradation Behavior
**Phase 1:** Adapter closure
- `adapter.Close()` called: signals workers, waits for WaitGroup, closes queues
- All handler workers exit cleanly
- Send worker exits cleanly

**Phase 2:** Session closure
- `session.Close()` called: QUIC connection terminated
- Session removed from `sessions` map
- `sessionLastActivity` entry deleted

### Observable Symptoms
```
Logs: "Closing idle session" (DEBUG level)
Logs: "Reaped idle sessions, count=N" (INFO level)
NodeStats.TotalSessions decreases
```

### User Impact
- ⚠️ **Connection loss:** Idle peer disconnected without warning
- ✅ **Resource recovery:** File descriptors, memory, goroutines released
- ✅ **No crash:** Clean termination

### Recovery
- Automatic: Peer can reconnect and establish new session
- Persistent timeouts → investigate: network partition, peer crash, or legitimate inactivity

---

## Failure Mode 5: Client Event Channel Backpressure

### Trigger Conditions
- Application consumes events slower than client generates them
- Event channel (buffer 16) fills completely
- `FlowEstablished` or other event generated when channel full

### Degradation Behavior
**Phase:** Non-blocking drop
- Event send attempt fails (select/default)
- `eventsDropped` counter increments (atomic uint64)
- Logged at DEBUG: "Dropped FlowEstablished event (channel full)"
- Flow still operational (only notification dropped)

### Observable Symptoms
```
Status.EventsDropped > 0    # Events lost
Logs: "Dropped FlowEstablished event"
```

### User Impact
- ⚠️ **Notification loss:** Application may miss flow status updates
- ⚠️ **State desync:** Application and client state may diverge
- ✅ **No deadlock:** Client continues operating
- ✅ **Flow still works:** Underlying flow functional, only event lost

### Recovery
- Application must increase event consumption rate (use `select` with timeout)
- Or: Increase event channel buffer (requires code change)

---

## Failure Mode 6: Handshake Timeout

### Trigger Conditions
- Peer does not respond to handshake within 10 seconds
- Network latency or peer unresponsive
- Slowloris-style attack (deliberate slow handshake)

### Degradation Behavior
**Phase 1:** Context deadline exceeded
- `OpenStreamSync(ctx)` or `AcceptStream(ctx)` returns error
- Connection not established
- No session registered

**Phase 2:** Resource cleanup
- Stream closed immediately
- Connection object released
- No persistent state leaked

### Observable Symptoms
```
Logs: "Failed to open handshake stream: context deadline exceeded"
Logs: "Failed to accept stream: context deadline exceeded"
```

### User Impact
- ⚠️ **Connection failure:** Peer not reachable or malicious
- ✅ **Fast failure:** 10-second timeout (not indefinite hang)
- ✅ **No resource leak:** Connection slots released

### Recovery
- Retry connection (with backoff for seed connectors)
- Persistent timeouts → investigate: network issues, peer down, or attack

---

## Failure Mode 7: Graceful Shutdown Under Load

### Trigger Conditions
- `node.Stop()` called while traffic active
- Active sessions, flows, and goroutines running
- Chunks in-flight, handlers processing

### Degradation Behavior
**Phase 1:** Signal stop
- `ctx.cancel()` signals all goroutines to exit
- Accept loop stops (no new connections)
- Reaper loop exits
- Send/handler workers receive stop signal

**Phase 2:** Wait for goroutines
- `wg.Wait()` blocks until all tracked goroutines exit
- All loops check `ctx.Done()` and return
- No forced termination

**Phase 3:** Cleanup
- Close adapters (stops workers, closes queues)
- Close sessions (terminates QUIC connections)
- Release all resources

### Observable Symptoms
```
Logs: "Stopping MESHX node" (INFO)
Logs: "MESHX node stopped" (INFO)
```

### User Impact
- ⚠️ **Connection loss:** All peers disconnected
- ⚠️ **In-flight data lost:** Chunks in queues discarded
- ✅ **Clean shutdown:** No goroutine leaks
- ✅ **No panics:** Graceful termination under load

### Recovery
- Not applicable (shutdown intentional)
- Test: `TestGracefulShutdown` verifies clean termination

---

## Operator Checklist: Degraded Performance

### Symptoms → Diagnosis → Action

| Symptom | Likely Cause | Check Metric | Action |
|---------|--------------|--------------|--------|
| High latency | Handler saturation | `TotalHandlerDropped` | Increase worker count or investigate traffic |
| Packet loss | Send queue full | `TotalChunksDropped` | Check peer health, network congestion |
| Flow evictions | Table exhaustion | `EvictedFlows` | Investigate: attack or legitimate spike |
| Session churn | Idle timeouts | Logs: "Reaped idle sessions" | Check network stability or adjust timeout |
| Event loss | Slow consumer | `EventsDropped` | Optimize application event handling |
| Connection failures | Handshake timeout | Logs: "context deadline exceeded" | Network issues or peer down |

---

## Testing Failure Modes

### Manual Testing
```bash
# 1. Handler saturation
# Send 10,000 chunks rapidly, observe HandlerDropped

# 2. Flow eviction
# Open 1050 flows, observe EvictedFlows = 26 (1050 - 1024)

# 3. Session timeout
# Connect peer, send no traffic for 3 minutes, observe reaper log

# 4. Graceful shutdown
# Start node with active traffic, call Stop(), verify no goroutine leaks
```

### Automated Tests (Recommended)
- `stress_test.go` - Flow churn, malicious client, node churn (Sprint 4 Task 13)
- `TestGracefulShutdown` - Verifies clean shutdown
- Integration tests with artificial delays/drops

---

## Design Principles

1. **Fail gracefully:** Drop excess load, don't crash
2. **Observable failures:** Every failure mode has metrics + logs
3. **Bounded resources:** All queues, maps, goroutines have limits
4. **No panics:** Invalid input returns errors or safe defaults
5. **Predictable behavior:** Operators can reason about degradation

---

## References

- Phase 5.6 Sprint 1: Goroutine leak fixes
- Phase 5.6 Sprint 2: Bounded growth, timeouts, liveness
- Phase 5.6 Sprint 3: Graceful degradation, backpressure
- `THREAT_MODEL.md`: Resource exhaustion attack defenses

**Contact:** MESHX Operations Team
**Last Review:** Phase 5.6 completion
