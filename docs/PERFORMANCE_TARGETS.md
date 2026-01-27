# MESHX Performance Targets & Throughput Behavior

**Document Version:** Phase 5.7 Addendum
**Last Updated:** 2026-01-27
**Status:** Production Specification

## Overview

MESHX is designed as a **two-regime system**:

1. **Survivability Regime:** Stay alive under extreme censorship (1% connectivity is enough)
2. **Performance Regime:** Deliver high throughput when conditions allow (≥10 MB/s per client)

This document defines explicit throughput targets, ramp-up behavior, and safety constraints.

---

## Core Philosophy

### What MESHX IS

**A high-performance censorship-aware tunnel that:**
- Achieves ≥10 MB/s per client when network allows
- Ramps up gradually and safely (never instant DTN → max speed)
- Backs off immediately on censorship signals
- Preserves web-like traffic patterns (not VPN-like constant saturation)

### What MESHX IS NOT

**NOT a VPN with constant saturated tunnel:**
- No infinite long-lived flows at max capacity
- Traffic shaped to look like browsing behavior
- Object-based transfers with idle gaps
- Adaptive sizing (32 KB → 1 MB) based on conditions

---

## Throughput Targets by Adaptive Mode

### Mode A: Normal Tunnel

**When Active:** No censorship detected, network operates normally

**Performance Targets:**
- **Throughput:** 5–10 MB/s per client (or higher on capable links)
- **Latency:** <100ms interactive latency
- **Success rate:** >95%
- **Object size:** 256 KB – 1 MB (when safe)
- **Concurrency:** 4–8 parallel streams

**Behavior:**
- QUIC preferred (BBR congestion control, multipath failover)
- Browser-like pattern: short object transfers with idle gaps
- No constant saturation (避免 VPN signature)

**Ramp-Up:**
- Start at 100 KB/s (conservative)
- Increase by +20% per minute when healthy
- Cap at 10 MB/s or link capacity (whichever is lower)

**Traffic Pattern:**
```
Request → 512 KB object → idle 500ms → Request → 1 MB object → idle 1s → ...
```

**NOT:**
```
Constant 10 MB/s stream for 30 minutes (VPN-like, easy to fingerprint)
```

---

### Mode B: Shaped + Chunked

**When Active:** Partial censorship (SNI filtering, ASN blocking)

**Performance Targets:**
- **Throughput:** 1–5 MB/s per client
- **Latency:** +50–150ms overhead
- **Success rate:** 70–90%
- **Object size:** 64 KB – 256 KB
- **Concurrency:** 2–4 streams

**Behavior:**
- Stronger traffic shaping to avoid DPI triggers
- Timing randomization (padding delays)
- Exit rotation (prefer residential over datacenter)

**Ramp-Up:**
- Start at 50 KB/s
- Increase by +15% per minute when healthy
- Cap at 5 MB/s

---

### Mode C: Restricted (HTTPS-Only, Aggressive Chunking)

**When Active:** Severe censorship (16KB curtain, protocol whitelisting)

**Performance Targets:**
- **Throughput:** 300–800 KB/s per client
- **Latency:** +500ms–2s overhead
- **Success rate:** 30–60%
- **Object size:** 8 KB – 64 KB (well below 16KB curtain)
- **Concurrency:** 1–2 streams

**Behavior:**
- HTTPS-only traffic (port 443, TLS 1.3 disguise)
- **New connection per object** (avoid hitting curtain)
- Residential exits ONLY
- Long retry backoff (10s between attempts)

**Ramp-Up:**
- Start at 20 KB/s
- Increase by +10% per minute when healthy
- Cap at 800 KB/s

**Why So Slow:**
- Curtain detection requires staying under 16KB per connection
- Each object = new connection = handshake overhead
- 10x latency penalty is acceptable if data still flows

---

### Mode D: DTN / Store-and-Forward (Text-Only)

**When Active:** Full blackout (0–3% connectivity)

**Performance Targets:**
- **Throughput:** <100 KB/s (delay-tolerant)
- **Latency:** 1–10 minutes (or longer)
- **Success rate:** Eventually 100% (queued delivery)
- **Message size:** Max 10 KB (text-only)
- **Queue capacity:** 1000 messages (~10 MB total)

**Behavior:**
- Local message queue with exponential backoff
- Retry every 10–60 minutes
- Delivery when connectivity returns

**NOT performance-focused:**
- Goal is message delivery, not throughput
- Interactive traffic disabled

---

## Ramp-Up Controller Behavior

### Initial State (Warming)

**Start conservative:**
- 100 KB/s initial rate
- 32 KB object size
- 2 parallel streams

**Stay in warming for ≥5 minutes:**
- Gradual increase at half speed (+10% per minute)
- Avoids early burn or detection
- Transitions to healthy after sustained success

---

### Healthy State

**Increase throughput when conditions good:**
- Success rate >90%
- TTFB p95 <2s
- Stall rate <5%
- RST rate <1%

**Ramp formula:**
```
new_rate = current_rate * 1.20  (per minute)
```

**Cap:**
- Mode A: 10 MB/s
- Mode B: 5 MB/s
- Mode C: 800 KB/s
- Mode D: 100 KB/s

**Object size scaling:**
- Logarithmic with rate
- Low rate (100 KB/s) → 32 KB objects
- High rate (10 MB/s) → 1 MB objects

**Concurrency scaling:**
- Linear with rate
- Low rate → 2 streams
- High rate → 8 streams

---

### Backoff State (Censorship Detected)

**Immediate backoff on signals:**
- Success rate <70%
- Stall rate >10%
- RST rate >5%

**Backoff formula:**
```
new_rate = current_rate * 0.50  (immediate -50%)
```

**Stay in backoff for ≥10 minutes:**
- No further rate changes
- Wait for conditions to stabilize
- Transitions to recovering after cooldown

---

### Recovering State

**Cautious ramp after censorship:**
- Very slow increase (+5% per minute, quarter speed)
- Extended validation period (≥15 minutes)
- Requires sustained health before upgrading to healthy

**Why slow:**
- Censorship may be intermittent
- Premature ramp-up risks re-triggering detection
- Gradual recovery avoids oscillation

---

## Safety Constraints (Hard Limits)

### Resource Bounds

**Per client/session:**
- Max rate: 10 MB/s (even in Mode A)
- Max object size: 1 MB
- Max concurrency: 8 streams
- Max queue depth: 1000 messages (DTN)

**Why:**
- Prevent resource exhaustion
- Avoid "mega-tunnel" signature
- Preserve multi-client fairness

---

### Traffic Shaping (Anti-Fingerprinting)

**Idle gaps between objects:**
- Mode A: 100ms – 2s
- Mode B: 200ms – 5s
- Mode C: 500ms – 10s

**Object size variation:**
- Not constant 1 MB every time
- Randomize within range (e.g., 256 KB – 1 MB)
- Mimics browser fetch behavior

**Connection reuse limits:**
- Mode A: Up to 8 objects per connection
- Mode B: Up to 4 objects per connection
- Mode C: 1 object per connection (disposable)

**Why:**
- Constant patterns are easy to fingerprint
- Variability mimics real web traffic
- DPI relies on stable statistical features

---

### No Instant Jumps

**Forbidden transitions:**
- Mode D (100 KB/s) → Mode A (10 MB/s) in <5 minutes
- Backoff → max rate without recovery period

**Required transitions:**
- D → C (slow ramp, 15 min)
- C → B (slow ramp, 15 min)
- B → A (slow ramp, 15 min)
- After backoff: stay in backoff ≥10 min, then recovering ≥15 min

**Why:**
- Sudden throughput spikes are detectable
- Gradual ramp blends into background traffic
- Mimics user behavior (startup, warmup, peak usage)

---

## Performance Test Scenarios

### S11: Good Network / High Throughput

**Setup:**
- No censorship
- Stable RTT (20–50ms)
- Low loss (<1%)
- Capable link (≥100 Mbps)

**Expected Behavior:**
- Mode A reached within 10 minutes
- ≥10 MB/s per client achieved
- No goroutine or memory leaks
- Object sizes scale to 512 KB – 1 MB
- Concurrency scales to 6–8 streams

**Success Metric:**
- Sustained 10 MB/s for ≥30 minutes
- Success rate >95%
- No crashes, no resource exhaustion

---

### S12: Recovery Ramp

**Setup:**
- Start in blackout (Mode D)
- Gradual recovery: 0% → 10% → 50% → 90% over ~2 hours
- Simulate real protest recovery timeline

**Expected Behavior:**
- **t=0–10 min:** Mode D, queue filling
- **t=10–30 min:** 10% connectivity, D → C transition
- **t=30–60 min:** 50% connectivity, C → B transition
- **t=60–120 min:** 90% connectivity, B → A transition

**Ramp Profile:**
```
t=0:    100 KB/s (DTN)
t=20:   200 KB/s (early C)
t=40:   500 KB/s (late C)
t=60:   1.5 MB/s (early B)
t=90:   4 MB/s (late B)
t=120:  8–10 MB/s (A)
```

**Success Metric:**
- Smooth ramp, no oscillation
- No sudden spikes (gradual +20% per step)
- No premature backoff

---

### S13: High Throughput + 16KB Curtain

**Setup:**
- Start in Mode A (10 MB/s)
- Curtain triggers on some exits under load
- Connections stall after ~16KB

**Expected Behavior:**
- Stall detected <30s (application-level timeout)
- Mode A → Mode C transition
- Shift to small objects (8–12 KB)
- New connection per object
- Throughput degrades to 300–800 KB/s
- **But non-zero** (data still flows)

**Success Metric:**
- No infinite stall loops
- Throughput >300 KB/s maintained
- No hard outage

---

### S14: High Throughput + Exit Burn

**Setup:**
- Exit works at 10 MB/s for ~30 minutes
- Then success rate collapses (datacenter ASN blocked)

**Expected Behavior:**
- Early burn detection (EWMA drops, retries increase)
- Graceful drain of in-flight requests
- Seamless switch to backup exit (residential)
- Throughput may dip temporarily (5 MB/s → 2 MB/s)
- Then recovers to 8 MB/s on new exit

**Success Metric:**
- No hard outage (>10s of zero connectivity)
- Exit rotation <5s
- User-facing latency spike <2s

---

## User-Facing Performance Indicators

### Recommended UI/UX

| Mode | Throughput | Status Message |
|------|-----------|----------------|
| ModeA | 5–10 MB/s | ✅ "Connected - Full speed" |
| ModeB | 1–5 MB/s | ⚠️ "Restricted - Slower speeds expected" |
| ModeC | 300–800 KB/s | ⚠️ "Severe restrictions - Text and small files only" |
| ModeD | <100 KB/s | ❌ "Offline - Messages queued for delivery" |

### Real-Time Metrics

**Client dashboard should show:**
- Current throughput (MB/s)
- Current mode (A/B/C/D)
- Ramp state (warming/healthy/recovering/backoff)
- Object size in use
- Success rate (last 5 minutes)

**Example:**
```
Status: Mode B (Shaped)
Throughput: 3.2 MB/s
Ramp: Healthy
Object size: 128 KB
Success rate: 85%
```

---

## Operator Monitoring

### Key Metrics

```json
{
  "performance": {
    "current_mode": "ModeB",
    "ramp_state": "healthy",
    "allowed_rate_mbps": 3.5,
    "actual_throughput_mbps": 3.2,
    "target_object_size_kb": 128,
    "concurrency": 4
  },
  "health": {
    "success_rate_ewma": 0.87,
    "ttfb_p95_ms": 850,
    "stall_rate": 0.03,
    "rst_rate": 0.01
  }
}
```

### Alerts

**Warning Conditions:**
- Mode C for >1 hour → Investigate curtain or ASN blocking
- Ramp state stuck in backoff >30 min → Persistent censorship
- Throughput <1 MB/s in Mode A → Link capacity or exit health issue

**Critical Conditions:**
- Mode D entered → Full blackout
- Success rate <50% for >10 minutes → Severe censorship or network outage
- All exits burned → No connectivity path

---

## Comparison: MESHX vs Traditional VPN

| Metric | Traditional VPN | MESHX (Mode A) |
|--------|----------------|----------------|
| **Throughput** | 10–50 MB/s (constant) | 5–10 MB/s (adaptive) |
| **Traffic pattern** | Saturated tunnel | Object-based with idle gaps |
| **Censorship detection** | Banned immediately | Gradual degradation (A→B→C→D) |
| **Recovery** | Manual reconnect | Automatic ramp-up |
| **Fingerprint** | Obvious (long-lived, high-volume) | Stealthy (web-like) |
| **Survivability** | Fails at 0% connectivity | Works at 1% connectivity (DTN) |

---

## Frequently Asked Questions

### Q: Why not always run at max speed?

**A:** Constant high throughput is a VPN signature. Iranian DPI detects and blocks:
- Long-lived flows (>10 minutes at constant rate)
- High volume (>100 MB in 5 minutes)
- Uniform packet sizes

MESHX mimics browsing: fetch object, process, idle, fetch next. Harder to fingerprint.

---

### Q: Why gradual ramp instead of instant max?

**A:** Sudden jumps from 100 KB/s → 10 MB/s are detectable events. Gradual ramp (+20% per minute) blends into background traffic and reduces probability of triggering censorship.

---

### Q: Can I force max throughput?

**A:** No (by design). Operator can adjust max rate cap, but ramp-up controller enforces gradual increase. Forcing instant max defeats anti-fingerprinting and risks immediate burn.

---

### Q: What if link capacity is <10 MB/s?

**A:** Ramp controller respects BBR congestion control. If link is 2 MB/s, rate caps at ~2 MB/s (determined by packet loss and RTT). Target is "as fast as safe," not "always 10 MB/s."

---

## References

- MODE_BEHAVIOR.md: Adaptive mode descriptions
- IRAN_THREAT_MODEL.md: Censorship patterns
- core/node/ramp_controller.go: Implementation

**Contact:** MESHX Engineering Team
**Status:** Production Specification (MVP v1)
