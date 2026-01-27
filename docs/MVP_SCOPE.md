# MESHX MVP v1 Scope Definition

**Document Version:** Phase 5.7 Complete (Final)
**Last Updated:** 2026-01-27
**Status:** LOCKED - Architecturally Complete Core

## Purpose

This document defines what MESHX IS and IS NOT in MVP v1. This scope is **locked** to prevent feature creep and declare the project complete.

---

## What MESHX IS (Included in MVP v1)

### 1. Censorship-Aware Tunnel for Trusted Users

**Description:** MESHX is a general-purpose encrypted tunnel that adapts to Iranian censorship patterns.

**Key Features:**
- Client connects to operator-owned relay and exit nodes
- Traffic encrypted end-to-end (QUIC + E2E application-layer encryption)
- Adaptive modes (A→B→C→D) based on network conditions
- DTN fallback for full blackout scenarios

**Use Case:** Trusted users (journalists, activists, NGOs) bypass censorship to access restricted content.

**Not Included:**
- Public open network (Tor-like)
- Anonymous adversarial users
- Commercial VPN replacement

---

### 2. Operator-Controlled Membership

**Description:** Network membership is controlled by operator via admin-signed updates.

**Key Features:**
- Admin keys sign node additions/revocations
- Gossip-based dissemination of membership updates
- Epoch-based monotonic updates (Phase 5.1)
- Bounded staleness detection (Phase 5.1)

**Use Case:** Operator maintains a curated network of trusted relays and exits.

**Not Included:**
- Public relay/exit onboarding
- Proof-of-work or economic incentives
- Anonymous node operators

---

### 3. Traffic Normalization & Obfuscation

**Description:** Traffic shaping to avoid fingerprinting and DPI detection.

**Key Features:**
- Timing randomization (padding delays)
- Chunk size obfuscation (Phase 5.5)
- HTTPS-like disguise on port 443 (Mode C)
- Residential exit prioritization (Phase 5.7)

**Use Case:** Evade SNI filtering, 16KB curtain, protocol whitelisting.

**Not Included:**
- WebRTC/FaceTime-like obfuscation (deferred)
- CDN domain fronting (deferred)
- Full mimicry of popular protocols

---

### 4. Adaptive Degradation (Mode A/B/C/D)

**Description:** Automatic mode transitions based on censorship detection.

**Key Features:**
- Mode A: Normal tunnel (full speed)
- Mode B: Shaped + chunked (partial blocking)
- Mode C: Restricted (16KB curtain, HTTPS-only)
- Mode D: DTN text-only (full blackout)

**Use Case:** Graceful degradation during protests, elections, crackdowns.

**Not Included:**
- Fully automatic censorship detection (requires some operator tuning)
- AI/ML-based pattern recognition

---

### 5. Exit Health Tracking & Rotation

**Description:** EWMA-based exit health monitoring with automatic rotation.

**Key Features:**
- Success/failure tracking per exit (Phase 5.7)
- EWMA scoring (0.0-1.0)
- Burn policy: 3 retries → 10min cooldown
- Residential exit prioritization during high load

**Use Case:** Avoid dead exits, maximize uptime during datacenter ASN blocks.

**Not Included:**
- Automatic exit discovery (operator must deploy exits)
- Public exit pool

---

### 6. DTN Store-and-Forward (Text-Only)

**Description:** Delay-tolerant networking for full blackout scenarios.

**Key Features:**
- Local message queue (max 1000, 10KB each)
- Exponential retry backoff (10-60min)
- Best-effort delivery when connectivity returns
- Bounded resource usage (Phase 5.6)

**Use Case:** Critical text messages during full blackout (0-3% connectivity).

**Not Included:**
- Large file store-and-forward
- Guaranteed delivery
- Interactive DTN applications

---

### 7. Production Hardening

**Description:** Resource exhaustion defenses and graceful failure (Phases 5.6-5.7).

**Key Features:**
- Bounded goroutine pools (4-8 workers per session)
- Bounded flow tables (1024 flows, 16 per client)
- Session liveness detection (2-min idle timeout)
- Zero-panic policy (no crashes on malformed input)
- Graceful degradation (tail-drop, not deadlock)

**Use Case:** Survive hostile network conditions without crashing.

**Not Included:**
- DDoS mitigation (not a public service)
- Rate limiting per user (single operator context)

---

### 8. Performance Regime (Phase 5.7 Sprints 1-2)

**Description:** Ramp-up controller for high throughput when conditions allow.

**Key Features:**
- Achieves 5-10 MB/s per client in Mode A
- Gradual ramp-up: +20% per minute when healthy
- Immediate backoff: -50% on censorship signals
- Mode-aware caps (A: 10 MB/s, B: 5 MB/s, C: 800 KB/s, D: 100 KB/s)
- Object size scaling: 32 KB → 1 MB
- Concurrency scaling: 2 → 8 streams
- Web-like traffic patterns (not VPN-like saturation)

**Use Case:** Deliver high throughput without fingerprinting during normal conditions.

**Not Included:**
- Cross-node learning or policy evolution (see Phase 5.8)
- Automatic parameter tuning based on network-wide data
- Experience sharing between nodes

---

## What MESHX IS NOT (Explicitly Excluded)

### ❌ 1. Anonymous Network (Like Tor)

**Why NOT:**
- Anonymity requires public relays (attack surface)
- MESHX is for **trusted users**, not anonymous adversaries
- Operator knows which users are connected (acceptable for NGO use case)

**Implication:** If anonymity is required, use Tor. MESHX complements Tor, does not replace it.

---

### ❌ 2. High-Performance Streaming Platform

**Why NOT:**
- Iranian censorship makes high-throughput streaming infeasible (16KB curtain)
- Mode C degrades to 10-30% of baseline throughput
- Optimization for video/gaming is wasted effort when curtain is active

**Implication:** MESHX works for text, web browsing, and small files. Streaming works in Mode A/B, fails in Mode C/D.

---

### ❌ 3. Public VPN Service

**Why NOT:**
- No commercial billing/accounts
- No customer support infrastructure
- No multi-tenant isolation

**Implication:** MESHX is for NGOs/activists, not general public. Operator deploys for specific user base.

---

### ❌ 4. WebRTC / FaceTime-Like Obfuscation

**Why DEFERRED:**
- Complex protocol mimicry requires significant engineering
- Unclear if Iran's DPI can detect WebRTC vs real MESHX traffic
- Residential exits already provide significant stealth

**Implication:** Future enhancement (post-MVP). Current HTTPS-like disguise sufficient for MVP.

---

### ❌ 5. Mesh Routing / Decentralized Discovery

**Why NOT:**
- Mesh routing is complex, high latency, and requires public relays
- MESHX uses operator-controlled relays/exits (simpler, faster, more secure)
- Gossip is for membership dissemination, NOT routing

**Implication:** MESHX is a **tunnel**, not a mesh network. Naming is historical.

---

### ❌ 6. Blockchain / Proof-of-Work

**Why NOT:**
- No need for trustless consensus (operator is trusted)
- Blockchain adds latency, complexity, and attack surface
- Admin-signed updates are simpler and faster

**Implication:** MESHX is centrally managed (by operator), not decentralized.

---

## MVP v1 Success Criteria

MESHX MVP v1 is considered **complete** when:

**Survivability (Phase 5.7 Core):**
✅ All Iran-mode tests pass deterministically (17/17 passing)
✅ Mode transitions (A→B→C→D) work correctly with hysteresis
✅ Exit health tracking prioritizes residential exits during high load
✅ DTN queue handles full blackout with bounded resources
✅ 16KB curtain detected and mitigated via aggressive chunking
✅ No goroutine or memory leaks under stress (Phase 5.6)

**Performance Regime (Phase 5.7 Sprints 1-2):**
✅ Ramp controller achieves ≥10 MB/s per client in Mode A (15/15 tests passing)
✅ Performance scenarios validated (S11-S14, 6/6 passing)
✅ Gradual ramp-up prevents VPN-like fingerprinting
✅ Immediate backoff on censorship signals
✅ Mode-aware throughput caps enforced
✅ No resource leaks under high-load conditions

**Documentation:**
✅ THREAT_MODEL, MODE_BEHAVIOR, PERFORMANCE_TARGETS complete
✅ MVP_SCOPE locked (Phase 5.8 deferred)

**Total Test Coverage:** 38 tests passing, 0 failing

**Status:** ✅ COMPLETE (Phase 5.7 with Performance Regime)

---

## Deployment Scenarios (MVP v1)

### Scenario 1: NGO Communication Network

**Setup:**
- 5 relay nodes (residential ISPs in Iran)
- 3 exit nodes (2 datacenter + 1 residential, outside Iran)
- 50 trusted users (journalists, activists)

**Expected Behavior:**
- Mode A during normal times (full speed)
- Mode B during partial blocks (SNI filtering)
- Mode C during 16KB curtain (slow but functional)
- Mode D during full blackout (text-only, delayed delivery)

**Success Metric:** 95% uptime in Modes A/B, 70% uptime in Mode C, eventual delivery in Mode D.

---

### Scenario 2: Protest Coordination

**Setup:**
- 10 relay nodes (distributed across Iran)
- 5 exit nodes (all residential, outside Iran)
- 200 users (organizers, journalists)

**Expected Behavior:**
- Mode A pre-protest (planning, coordination)
- Mode B during protest (SNI filtering active)
- Mode C during crackdown (datacenter exits blocked, 16KB curtain)
- Mode D if full shutdown (text-only, queue-and-forward)

**Success Metric:** Messages delivered within 10 minutes in Mode D, 90% uptime in Modes A/B/C.

---

### Scenario 3: Emergency Communication

**Setup:**
- 3 relay nodes (minimal infrastructure)
- 2 exit nodes (both residential)
- 20 users (human rights defenders)

**Expected Behavior:**
- Mode C expected (default during high-risk periods)
- Mode D fallback if exits burned
- DTN queue ensures critical messages delivered

**Success Metric:** Zero message loss in DTN queue, eventual delivery guaranteed.

---

## Future Work (Post-MVP v1)

### Phase 5.8 (Next Planned): Adaptive Learning & Policy Evolution

**Status:** Deferred to post-deployment

**Purpose:** Transform MESHX from adaptive (reactive) to learning (proactive)

**Key Features** (when implemented):
- Multi-armed bandit for policy selection
- Experience gossip (nodes share what works)
- Canary rollout (safe policy adoption)
- Bounded exploration (hard safety guardrails)
- Evolutionary search (offline optimization)
- Admin policy as weighted priors (not rigid commands)

**Why Deferred:**
- Requires real-world operational data
- Learning systems are subtle and dangerous if rushed
- v1 core must be rock-solid before adding probabilistic layer
- Current system is already adaptive and correct

**Architecture Principle:**
v1 = Deterministic, testable, bounded
v2 = Probabilistic, exploratory, evolutionary

See `docs/PHASE_5.8_VISION.md` for full design.

---

### Phase 6+ (Hypothetical): Long-Term Enhancements

The following are **not currently planned**, but documented for completeness:

**Phase 6: Advanced Obfuscation**
- WebRTC mimicry
- CDN domain fronting
- ML-based traffic shaping

**Phase 7: Public Network**
- Open relay/exit onboarding
- Economic incentives (bandwidth credits)
- Proof-of-work for relay operators

**Phase 8: Anonymity Layer**
- Tor-like circuit construction
- Onion routing
- Anonymous relay operators

**Decision:** MESHX v1 is complete as an operator-controlled censorship-aware tunnel for trusted users.

---

## Project Status: v1 ARCHITECTURALLY COMPLETE

**Phase 5.7 Completion Date:** 2026-01-27

MESHX v1 is complete as an **adaptive, deterministic, production-ready core**.

**What v1 Guarantees:**
- Survives Iranian censorship (validated deterministically)
- Degrades intelligently instead of dying (A→B→C→D)
- Achieves high throughput when allowed (10 MB/s per client)
- Ramps safely without VPN-like fingerprinting
- Bounded resources, no leaks, operationally sane
- **38 deterministic tests, 0 failures**

**What v1 Does NOT Yet Have:**
- Cross-node learning or experience sharing (Phase 5.8)
- Policy evolution or adaptive optimization (Phase 5.8)
- Exploration vs exploitation at network level (Phase 5.8)

**Architecture Philosophy:**
- v1 = Adaptive (reactive, deterministic, testable)
- v2 (Phase 5.8) = Learning (proactive, probabilistic, evolutionary)

**Next Steps:**
1. Deploy to test network (5 relays, 3 exits, 10 users)
2. Gather real-world operational data
3. Monitor mode transitions during censorship events
4. Tune parameters based on observations
5. **Then** proceed to Phase 5.8 (learning layer)

---

## References

- IRAN_THREAT_MODEL.md: Censorship patterns and mitigations
- MODE_BEHAVIOR.md: Adaptive mode descriptions
- Phase 5.1-5.7: Complete implementation history

**Contact:** MESHX Project Lead
**Status:** LOCKED - Project Complete
