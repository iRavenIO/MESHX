# MESHX Adaptive Mode Behavior

**Document Version:** Phase 5.7 (Final)
**Last Updated:** 2026-01-27
**Status:** Production Ready

## Overview

MESHX operates in four adaptive modes (A→B→C→D) that automatically adjust behavior based on detected censorship intensity. This document describes what each mode does, when transitions occur, and what users should expect.

---

## Mode A: Normal Tunnel

**When Active:** No censorship detected, network operates normally

**Behavior:**
- Full-speed tunnel with minimal overhead
- Standard QUIC transport (encrypted, multiplexed)
- No traffic shaping or obfuscation
- Direct connection to exit nodes
- Interactive latency: <100ms

**User Experience:**
- ✅ Full-speed browsing
- ✅ Streaming video/audio
- ✅ Interactive applications (voice, gaming)
- ✅ Large file downloads

**Traffic Characteristics:**
- Chunk size: 16-64KB (standard MTU optimization)
- Connection reuse: Yes (persistent QUIC connections)
- Retry strategy: Fast (3 attempts, 1s backoff)

**Triggers to Degrade (A→B):**
- 5 consecutive connection failures
- SNI filtering detected
- Datacenter exit ASN blocked

**Performance:**
- Throughput: ~100% of baseline
- Latency: +5-20ms overhead
- Success rate: >95%

---

## Mode B: Shaped + Chunked

**When Active:** Partial censorship detected (SNI filtering, ASN blocking)

**Behavior:**
- Traffic shaping to avoid fingerprinting
- Chunk size reduced to 8-16KB
- Timing randomization (padding delays)
- Exit rotation (prefer residential over datacenter)
- Connection diversity (multiple paths)

**User Experience:**
- ⚠️ Slightly slower browsing (latency +50-100ms)
- ✅ Streaming still works (may buffer initially)
- ✅ Interactive applications still functional
- ⚠️ Large downloads slower (chunking overhead)

**Traffic Characteristics:**
- Chunk size: 8-16KB (avoid DPI triggers)
- Padding: Random 10-50ms delays between chunks
- Connection reuse: Limited (rotate every 5 chunks)
- Retry strategy: Medium (3 attempts, 5s backoff)

**Triggers to Degrade (B→C):**
- 5 consecutive failures in Mode B
- 16KB curtain detected (connection stalls)
- Widespread datacenter blocking

**Triggers to Upgrade (B→A):**
- 20 consecutive successes
- 30 minutes in Mode B
- Network conditions improve

**Performance:**
- Throughput: ~60-80% of baseline
- Latency: +50-150ms overhead
- Success rate: 70-90%

---

## Mode C: Restricted (HTTPS-Only, Aggressive Chunking)

**When Active:** Severe censorship (16KB curtain, protocol whitelisting)

**Behavior:**
- HTTPS-only traffic (port 443, TLS 1.3 disguise)
- Aggressive chunking: 4-12KB max per connection
- **New connection per chunk** (avoid hitting curtain)
- Residential exits ONLY (datacenter exits blocked)
- Long retry backoff (10s between attempts)

**User Experience:**
- ❌ Streaming disabled (too slow)
- ⚠️ Browsing very slow (10x latency)
- ⚠️ Interactive apps unusable (high jitter)
- ✅ Text, metadata, small files work

**Traffic Characteristics:**
- Chunk size: 4-12KB (well below 16KB curtain)
- Connection lifecycle: 1 chunk = 1 connection (disposable)
- Retry strategy: Slow (3 attempts, 10s backoff)
- Protocol: HTTPS-only (port 443, TLS handshake required)

**Triggers to Degrade (C→D):**
- 5 consecutive failures in Mode C
- All residential exits burned
- Full blackout detected (0-3% connectivity)

**Triggers to Upgrade (C→B):**
- 20 consecutive successes
- 30 minutes in Mode C
- 16KB curtain no longer detected

**Performance:**
- Throughput: ~10-30% of baseline
- Latency: +500ms-2s overhead
- Success rate: 30-60%

**User Warning:** "Network severely restricted. Streaming and interactive apps disabled. Text and small files only."

---

## Mode D: DTN / Store-and-Forward (Text-Only)

**When Active:** Full blackout or near-zero connectivity (0-3% success rate)

**Behavior:**
- **Local message queue** (max 1000 messages, 10KB each)
- **Text-only** (images, videos rejected at client)
- **Delay-tolerant networking:** Retry every 10-60 minutes
- **Exponential backoff:** 10min → 20min → 40min → 60min (capped)
- **Best-effort delivery:** Messages sent when ANY exit becomes reachable

**User Experience:**
- ❌ Real-time communication disabled
- ❌ Browsing disabled
- ❌ Streaming disabled
- ✅ Text messages queued and delivered later (1-10 minutes)
- ✅ Critical metadata delivered

**Traffic Characteristics:**
- Message size: Max 10KB (text-only constraint)
- Queue capacity: 1000 messages (~10MB total)
- Retry strategy: Very slow (10-60min exponential backoff)
- Delivery guarantee: Best-effort (not guaranteed)

**Triggers to Upgrade (D→C):**
- 20 consecutive successful deliveries
- 30 minutes in Mode D
- Connectivity returns (even 10% success rate)

**Performance:**
- Throughput: N/A (delay-tolerant)
- Latency: 1-10 minutes (or longer)
- Success rate: Eventually 100% (if queue doesn't expire)

**User Warning:** "Full blackout detected. Messages will be sent when connectivity returns. Expected delivery: 1-10 minutes."

**Queue Management:**
- Max age: 24 hours (messages older than 24h are discarded)
- Eviction: Oldest low-priority messages dropped when queue full
- GC interval: 10 minutes

---

## Mode Transition Rules

### Degradation (FAST)

Degradation happens **quickly** (minutes) to adapt to sudden censorship:

```
ModeA --[5 failures, 1min]--> ModeB
ModeB --[5 failures, 1min]--> ModeC
ModeC --[5 failures, 1min]--> ModeD
```

**Rationale:** Censorship events are sudden. Users need immediate adaptation.

---

### Recovery (SLOW)

Recovery happens **slowly** (tens of minutes) to avoid false positives:

```
ModeD --[20 successes, 30min]--> ModeC
ModeC --[20 successes, 30min]--> ModeB
ModeB --[20 successes, 30min]--> ModeA
```

**Rationale:** Censorship may be intermittent. Premature upgrade risks re-degradation and oscillation.

---

### Hysteresis (NO OSCILLATION)

**Minimum time in mode:** 5 minutes before any transition

**Cooldowns:**
- Degrade cooldown: 1 minute (fast response)
- Upgrade cooldown: 30 minutes (slow recovery)

**Example:** If Mode B triggers 5 failures in 30 seconds, but hysteresis window hasn't passed (5 minutes), no transition occurs. Prevents rapid A→B→A→B oscillation.

---

## User-Facing Indicators

### Recommended UI/UX

| Mode | User Message | Icon | Color |
|------|--------------|------|-------|
| ModeA | "Connected" | ✅ Green | Green |
| ModeB | "Restricted (Slow)" | ⚠️ Yellow | Yellow |
| ModeC | "Severely Restricted (Text Only)" | ⚠️ Orange | Orange |
| ModeD | "Offline (Messages Queued)" | ❌ Red | Red |

### Status Bar Example
```
ModeA: ✅ Connected - Full speed
ModeB: ⚠️ Network restricted - Slower speeds expected
ModeC: ⚠️ Severe restrictions - Text and small files only
ModeD: ❌ Network unavailable - Messages will send when connected
```

---

## Operator Monitoring

### Key Metrics

```json
{
  "adaptive_mode": {
    "current_mode": "ModeB",
    "consecutive_failures": 2,
    "consecutive_successes": 0,
    "time_since_last_change": "4m30s"
  },
  "exit_health": {
    "datacenter_burned": 3,
    "residential_active": 2,
    "avg_ewma": 0.65
  },
  "dtn_queue": {
    "queue_length": 0,
    "total_enqueued": 0,
    "total_dropped": 0
  }
}
```

### Alerts

**Warning Conditions:**
- Mode C for >1 hour → Investigate 16KB curtain
- Mode D entered → Full blackout, expect delays
- DTNQueueLength > 500 → High message backlog

**Critical Conditions:**
- Mode D for >6 hours → Prolonged blackout
- DTNQueueDropped > 100 → Queue saturation, messages lost
- All exits burned → No connectivity path

---

## Testing Mode Behavior

### Simulated Scenarios

Use `core/testing/iran_simulator/` to test mode transitions:

```go
// Scenario: SNI filtering → Mode A to B
sim.SetMode(iran_simulator.ModeSNIFiltering)
// Record 5 failures
for i := 0; i < 5; i++ {
    amm.RecordFailure()
}
// Wait for hysteresis window
time.Sleep(6 * time.Minute)
// Verify Mode B
assert.Equal(t, ModeB, amm.GetMode())
```

---

## Frequently Asked Questions

### Q: Why is recovery so slow?

**A:** Iranian censorship is often intermittent (works 33% of the time). Fast recovery would cause rapid oscillation (A→B→A→B), which is worse for UX than staying in Mode B.

### Q: Can I force a mode?

**A:** Yes (for testing). In production, manual mode override is discouraged—automatic adaptation is more reliable.

### Q: What happens if DTN queue fills?

**A:** Oldest low-priority messages are evicted. High-priority messages (if tagged) are preserved longer.

### Q: How does MESHX know which exit is residential vs datacenter?

**A:** Operators tag exits during deployment. In MVP, this is manual configuration. Future: Automatic IP geolocation.

---

## References

- IRAN_THREAT_MODEL.md: Iranian censorship patterns
- MVP_SCOPE.md: What MESHX includes in v1
- Phase 5.7: Iran-Mode Validation

**Contact:** MESHX Engineering Team
**Status:** Production Ready (MVP v1)
