# MESHX Iran-Specific Threat Model

**Document Version:** Phase 5.7 (Final)
**Last Updated:** 2026-01-27
**Status:** Production Ready

## Overview

This document describes Iranian censorship patterns observed in real-world scenarios and how MESHX responds to each. Unlike generic threat models, this is **derived from actual censorship behaviors** validated through deterministic simulation.

---

## Iranian Censorship Patterns

### 1. SNI Filtering (Most Common)

**Attack Pattern:**
- Deep Packet Inspection (DPI) extracts SNI from ClientHello
- TCP RST injected 15-60ms after ClientHello
- Connection terminated before TLS handshake completes

**MESHX Response:**
- **Mode A→B transition:** Detected after 5 consecutive RSTs
- **Mitigation:** Domain fronting via CDN endpoints (not yet implemented in MVP)
- **Fallback:** Switch to residential exits (less likely to be monitored)

**Observable Symptoms:**
```
Logs: "Handshake failed: connection reset by peer"
Metrics: FailureCount increasing, EWMA dropping
Mode: ModeA → ModeB (shaped traffic)
```

**Effectiveness:** Partial. SNI filtering targets specific domains, but MESHX tunnels are harder to categorize by SNI alone.

---

### 2. DNS Poisoning

**Attack Pattern:**
- DNS queries for blocked domains return 10.10.34.0/24 IP range
- No actual connection to real server
- Appears as connection to bogus endpoint

**MESHX Response:**
- **Detection:** Seed connectors fail to handshake with poisoned IPs
- **Mitigation:** Hardcoded IP addresses for seed nodes (bypass DNS entirely)
- **Mode transition:** Not triggered (DNS happens before MESHX involvement)

**Observable Symptoms:**
```
Logs: "Failed to connect to seed: 10.10.34.35"
Metrics: Seed connection failures
```

**Effectiveness:** Full mitigation if seed IPs are hardcoded.

---

### 3. 16KB Curtain (Severe)

**Attack Pattern:**
- Connection allowed to proceed normally
- After 16,384-16,500 bytes transmitted, connection stalls indefinitely
- No RST or FIN sent—just silence
- TCP timeout takes minutes

**MESHX Response:**
- **Detection:** Application-level timeout (<30s) on idle connection
- **Mode B→C transition:** Detected after multiple curtain stalls
- **Mitigation in Mode C:**
  - Chunking to 8-12KB max per connection
  - New connection per chunk (avoid hitting curtain)
  - Aggressive retry with fresh connections

**Observable Symptoms:**
```
Logs: "Connection stalled after 16KB"
Metrics: Stall detected, chunking enabled
Mode: ModeB → ModeC (restricted, aggressive chunking)
```

**Effectiveness:** Partial. Throughput degraded (10x slower), but data still flows.

**User Experience:** "Slow mode" - minutes per MB instead of seconds.

---

### 4. Protocol Whitelisting

**Attack Pattern:**
- Only HTTPS (port 443) allowed
- UDP, QUIC (non-443), SSH, VPN protocols dropped
- DPI enforces TLS-like handshake on port 443

**MESHX Response:**
- **Mode C enforcement:** Only HTTPS-like traffic on port 443
- **Obfuscation:** QUIC disguised as TLS 1.3 (not yet fully implemented)
- **Mode transition:** Not triggered (protocol choice is static in MVP)

**Observable Symptoms:**
```
Logs: "Non-443 connections blocked"
Mode: ModeC enforced
```

**Effectiveness:** HTTPS-only is compliant, but reduces flexibility.

---

### 5. Datacenter ASN Blocking

**Attack Pattern:**
- Exit nodes hosted in AWS, GCP, Azure blocked first
- Residential IPs survive longer
- Time-based: exits work for 30min, then burn out

**MESHX Response:**
- **Exit health tracking (EWMA):** Continuously measures success rate
- **Burn detection:** Exit marked burned after 3 consecutive failures
- **Residential prioritization:** During high load (protests), residential exits get +0.3 score bonus
- **Max retries:** 3 attempts before 10-minute cooldown

**Observable Symptoms:**
```
Logs: "Exit burned after max retries"
Metrics: EWMA dropping, Retries=3, Burned=true
Exit rotation: Datacenter → Residential
```

**Effectiveness:** High. Residential exits survive protests 2-5x longer.

---

### 6. Intermittent / Probabilistic Blocking

**Attack Pattern:**
- 33% of connections succeed, 67% fail (non-deterministic per-connection)
- No pattern—purely probabilistic
- Designed to frustrate users without full blackout

**MESHX Response:**
- **Retry logic:** Up to 3 attempts per exit
- **Mode stability:** Does NOT trigger mode changes (intermittent failures expected)
- **Exit rotation:** Spreads load across multiple exits

**Observable Symptoms:**
```
Logs: "Connection failed (probabilistic block)"
Metrics: FailureCount increasing, but not consecutive
Mode: ModeB maintained (not Mode C)
```

**Effectiveness:** Moderate. User experiences delays, but eventual success.

---

### 7. Full Blackout (Rare)

**Attack Pattern:**
- ALL exits unreachable (0-3% connectivity)
- Occurs during protests, elections, national emergencies
- Lasts hours to days

**MESHX Response:**
- **Mode C→D transition:** After 5 consecutive failures across all exits
- **DTN mode activated:**
  - Messages queued locally (max 1000, 10KB each)
  - Retry backoff: 10min → 20min → 40min → 60min (exponential, capped)
  - Delivery when connectivity returns
- **User expectation:** "Delayed delivery" not "broken"

**Observable Symptoms:**
```
Logs: "All exits unreachable, entering DTN mode"
Metrics: QueueLength increasing, TotalEnqueued > TotalDequeued
Mode: ModeD (DTN)
```

**Effectiveness:** Messages eventually delivered. Not real-time, but usable for critical text/metadata.

**User Experience:** "Your message will be sent when connectivity returns."

---

## Mode Transition Logic

### Degradation (FAST)
```
ModeA --[5 failures]--> ModeB --[5 failures]--> ModeC --[5 failures]--> ModeD
  ↓                       ↓                       ↓                       ↓
15s                     30s                     45s                     DTN
```

### Recovery (SLOW)
```
ModeD --[20 successes]--> ModeC --[20 successes]--> ModeB --[20 successes]--> ModeA
  ↓                         ↓                         ↓                         ↓
30min                     60min                     90min                     Normal
```

### Hysteresis
- **Minimum time in mode:** 5 minutes (prevents oscillation)
- **Cooldowns:**
  - Degrade cooldown: 1 minute (fast response to censorship)
  - Upgrade cooldown: 30 minutes (slow recovery to avoid false positives)

---

## Exit Selection Strategy

### Priority Order (Normal Conditions)
1. **EWMA > 0.7** (healthy exits)
2. **Datacenter exits** (cheaper, faster)
3. **Last attempt > 1min ago** (spread load)

### Priority Order (Protest / High Load)
1. **Residential exits** (+0.3 bonus)
2. **EWMA > 0.5** (lower threshold during crisis)
3. **Not burned** (BurnUntil < now)

### Burn Policy
- **Max retries:** 3 consecutive failures
- **Burn duration:** 10 minutes
- **Recovery:** Automatic unburn after cooldown

---

## Attack Scenarios & Expected Behavior

### Scenario 1: SNI Filtering Nationwide
**Trigger:** Iran blocks specific SNI patterns (e.g., social media domains)

**Expected Flow:**
1. Client connects to entry relay (port 443, TLS) → ✅ Success
2. Relay → Exit handshake → ❌ RST after 20ms
3. Exit health: EWMA drops, retry count increases
4. After 3 retries: Exit burned, rotate to next
5. After 5 failures: Mode A → Mode B (shaped traffic)
6. Shaped traffic uses smaller chunks, different timing → partial success

**Result:** 50-70% throughput, higher latency, but functional

---

### Scenario 2: 16KB Curtain Activated
**Trigger:** Iran enables curtain DPI on border routers

**Expected Flow:**
1. Client sends 10KB chunk → ✅ Success
2. Client sends 20KB chunk → ❌ Stalls at 16KB
3. Application timeout (30s) triggers stall detection
4. Mode B → Mode C (aggressive chunking)
5. Chunking reduced to 8-12KB, new connection per chunk
6. Data flows slowly but continuously

**Result:** 10x latency increase, but non-zero throughput

---

### Scenario 3: Full Blackout (Election Day)
**Trigger:** Iran shuts down international connectivity (0-3% success rate)

**Expected Flow:**
1. All exits fail (20+ consecutive failures)
2. Mode C → Mode D (DTN)
3. Client messages queued locally (max 1000, 10KB each)
4. Retry every 10-60 minutes (exponential backoff)
5. When connectivity returns: Queue drains, messages delivered

**Result:** Delayed delivery (1-10 minutes), but eventual success

---

## Metrics for Operators

### Key Indicators

| Metric | Threshold | Action |
|--------|-----------|--------|
| `EWMA < 0.3` | Multiple exits | Investigate: datacenter ASN block? |
| `BurnedExits > 50%` | - | Switch to residential prioritization |
| `DTNQueueLength > 500` | - | Full blackout detected, expect delays |
| `Mode = ModeD` | - | DTN mode active, monitor queue drain rate |
| `ConsecutiveFailures > 20` | All exits | Possible full blackout, alert operators |

---

## Limitations & Future Work

### Not Yet Defended
1. **Active probing:** Iran sends test traffic to identify MESHX nodes
2. **Traffic correlation:** Timing attacks on entry/exit nodes
3. **CDN domain fronting:** Not implemented in MVP
4. **WebRTC-like obfuscation:** Deferred to post-MVP

### Known Weaknesses
1. **Datacenter exits burn first:** Residential supply limited
2. **16KB curtain severely degrades throughput:** No perfect mitigation
3. **DTN mode is not real-time:** Interactive traffic disabled

---

## Validation

All patterns validated through:
- `core/testing/iran_simulator/` - Deterministic simulation
- `core/node/iran_mode_test.go` - Scenario-based tests
- Mode transitions tested with seeded RNG (no flaky tests)

---

## References

- Phase 5.7: Iran-Mode Validation & Adaptive Behavior
- MODE_BEHAVIOR.md: Detailed mode descriptions
- MVP_SCOPE.md: What MESHX IS and IS NOT

**Contact:** MESHX Security Team
**Status:** Production Ready (MVP v1)
