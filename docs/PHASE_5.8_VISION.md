# Phase 5.8: Adaptive Learning & Policy Evolution

**Document Version:** Vision Draft
**Status:** Planned (Post-MVP v1 Deployment)
**Last Updated:** 2026-01-27

---

## Purpose

Transform MESHX from an **adaptive system** (reactive, deterministic) into a **learning system** (proactive, evolutionary) while preserving all safety guarantees established in v1.

**Current Reality (v1):**
- Nodes react to censorship signals deterministically
- Decisions are local, bounded, and correct
- No cross-node optimization or experience sharing

**Target State (v2 with Phase 5.8):**
- Nodes explore behavior space within safe bounds
- Successful strategies propagate via experience gossip
- Network evolves toward optimal configurations
- Admin policy biases behavior without dictating it

---

## Why Deferred (Not in MVP v1)

### Reason 1: Requires Real-World Data

Learning systems optimize for observed outcomes. Synthetic tests (even deterministic Iran-mode validation) cannot capture:
- Actual censor behavior variability
- Exit node reliability patterns over time
- User traffic distribution and peak loads
- ISP-specific quirks and censorship implementations

**Decision:** Deploy v1, gather operational data for 3-6 months, **then** tune learning parameters.

---

### Reason 2: Learning Bugs Fail Slowly and Invisibly

Unlike crash bugs (which fail fast), learning bugs manifest as:
- Gradual performance degradation
- Subtle fingerprinting that accumulates over weeks
- Convergence to suboptimal equilibria
- Exploration/exploitation imbalance

**Decision:** v1 core must be rock-solid (proven in production) before adding probabilistic layer.

---

### Reason 3: Architectural Clarity

Mixing deterministic and probabilistic logic in a single release creates:
- Hard-to-test edge cases
- Unclear failure attribution
- Difficulty isolating bugs

**Decision:** Clean separation: v1 = deterministic foundation, v2 = probabilistic optimization.

---

## Core Principles (Non-Negotiable)

### 1. Safety First (Hard Boundaries)

**Invariants That CANNOT Be Violated:**
- Max retries per exit (3)
- Max concurrency per session (8 streams)
- Max queue depth (1000 messages, 10 KB each)
- Max continuous connection duration (no infinite flows)
- Min object size in Mode C (4 KB, to stay below 16 KB curtain)

**Enforcement:** Learning can **tune within bounds**, not redefine bounds.

**Example:**
- ✅ Allowed: Learn that 6 KB objects work better than 8 KB in Mode C
- ❌ Forbidden: Try 20 KB objects to "test if curtain still exists"

---

### 2. Explainability (No Black Boxes)

All learning decisions must be:
- **Logged**: What was tried, what was observed, why was policy updated
- **Reversible**: Operator can roll back to last known-good configuration
- **Bounded**: Exploration budget prevents runaway experiments

**No opaque neural nets or deep RL.** Use interpretable methods:
- Multi-armed bandits (Thompson sampling, UCB)
- Genetic algorithms with bounded mutation rates
- Rule-based heuristics with learned weights

---

### 3. Gradual Adoption (Canary Rollout)

New policies must prove themselves before network-wide deployment:

**Process:**
1. Node generates candidate policy (exploration)
2. **Local canary test**: Try on 1-3 flows, measure outcomes
3. If successful: Gossip experience to neighbors
4. Neighbors validate with their own canaries
5. Only after K corroborations: Adopt network-wide

**Failure mode:** If canary fails → immediate rollback, no network impact.

---

### 4. Admin Authority (Weighted Priors, Not Commands)

**Philosophy:**
- Admin does NOT issue rigid commands ("use policy X")
- Admin provides **recommended distributions** ("policy X: 60%, Y: 30%, Z: 10%")
- Nodes use this as Bayesian prior, then update based on local observations

**Benefit:** Network adapts faster than admin can react, but stays aligned with operator intent.

---

## What Phase 5.8 Adds

### Component 1: Policy Registry

**Definition:**
A policy is a complete behavior specification:
- Object sizing strategy (static, adaptive, randomized)
- Pacing rules (constant, bursty, pause-and-resume)
- Exit selection preferences (datacenter, residential, mixed)
- Silence profile (idle gaps between objects)

**Storage:**
- Each node maintains K candidate policies (e.g., K=10)
- Policies have IDs, versions, and lineage (parent policy + mutation)

---

### Component 2: Multi-Armed Bandit Engine

**Purpose:** Select policy per session using Thompson sampling or UCB.

**Context-Aware Selection:**
- **Context:** (adaptive mode, time of day, ISP bucket, exit type)
- **Reward:** Success rate + throughput - signals - resource pressure
- **Update:** After each session, update posterior for chosen policy

**Bounds:**
- Exploration budget: Max 10% of sessions can try non-dominant policies
- Minimum trials: Policy needs N=20 trials before propagation

---

### Component 3: Experience Gossip

**Message Format:**
```go
type ExperienceSummary struct {
    PolicyID      string
    Context       ContextBucket  // e.g., "ModeC+evening+ISP_A"
    OutcomeEWMA   float64       // Success rate
    Confidence    float64       // Based on sample size
    Timestamp     time.Time
    Signature     []byte        // Signed by issuer
}
```

**Propagation Rules:**
- Rate-limited: Max 10 experiences/minute
- Authorized only: Only gossip from known nodes
- Bounded storage: Max 100 experiences in local store (LRU eviction)

**Trust Model:**
- Corroboration required: Need 2+ independent witnesses before adoption
- Reputation decay: Nodes that gossip bad experiences get downweighted

---

### Component 4: Genetic Search (Offline)

**Purpose:** Generate new candidate policies via mutation/crossover.

**Process:**
1. Operator runs genetic search offline (simulation or test network)
2. Top-performing policies exported as candidates
3. Injected into network as "suggested trials"
4. Nodes validate via bandit + canary before adoption

**Why offline?** Online evolution is risky. Offline search in controlled environment produces candidates, network validates them.

---

### Component 5: Safety Guardrails (Watchdog)

**Continuous Monitoring:**
- Signal rate (RSTs, stalls, timeouts)
- Resource pressure (goroutines, memory, queue depth)
- Mode degradation rate (A→B→C→D transitions/hour)

**Automatic Intervention:**
- If signal rate > threshold: Force immediate backoff, disable exploration
- If mode degrades rapidly: Revert to baseline conservative policy
- If resource exhaustion: Kill all non-critical sessions

**Philosophy:** Learning layer can experiment, but watchdog has veto power.

---

## Detailed Design (Phase 5.8 Implementation Plan)

### Sprint 1: Policy Registry + Bandit Engine

**Files:**
- `core/node/policy_registry.go` - Policy storage and versioning
- `core/node/bandit_engine.go` - Thompson sampling / UCB1
- `core/node/bandit_engine_test.go` - Deterministic bandit tests

**Tests:**
- Policy selection converges to best-performing
- Context-aware selection works correctly
- Exploration budget enforced
- No runaway experiments

---

### Sprint 2: Experience Gossip + Bounded Storage

**Files:**
- `core/gossip/experience.go` - ExperienceSummary messages
- `core/node/experience_store.go` - LRU cache with bounded memory
- `core/node/experience_rollout.go` - Canary + corroboration logic

**Tests:**
- Gossip rate limits enforced
- Storage bounded (max 100 experiences)
- Signature validation
- Corroboration logic (requires K witnesses)

---

### Sprint 3: Canary Rollout + Watchdog

**Files:**
- `core/node/canary.go` - Small-scale policy validation
- `core/node/watchdog.go` - Safety monitor with veto power

**Tests:**
- Canary failures trigger rollback
- Watchdog detects runaway signal rates
- Exploration disabled during high censorship
- Resource exhaustion handled gracefully

---

### Sprint 4: Genetic Search (Offline Tool)

**Files:**
- `cmd/policy-search/main.go` - Offline genetic algorithm
- `core/node/policy_mutations.go` - Mutation operators

**Validation:**
- Generates diverse candidate policies
- Exports top-K performers for network injection
- Respects hard safety bounds during mutation

---

### Sprint 5: Integration + Long-Term Testing

**Goals:**
- All components integrated
- 30-day canary deployment in test network
- Metrics: convergence time, false positive rate, resource overhead

**Success Criteria:**
- Learning improves performance over baseline
- No safety violations
- Explainable decisions (all policy changes logged)

---

## Expected Outcomes (When Phase 5.8 is Complete)

### Quantitative:
- **5-10% throughput improvement** over static v1 baseline (when conditions allow)
- **Faster recovery** from censorship (10 min → 5 min to restore performance)
- **Lower burn rate** for exits (learning which exits survive longer)

### Qualitative:
- Network **adapts to new censorship patterns** without operator intervention
- Nodes **share knowledge** instead of relearning independently
- System **behaves like an organism**, not a collection of independent agents

---

## Risks and Mitigations

### Risk 1: Learning Converges to Suboptimal Equilibrium

**Scenario:** All nodes adopt policy X, but policy Y would be better. Exploration stops.

**Mitigation:**
- Forced exploration: Admin can inject "wild card" policies
- Diversity bonus: Reward nodes for trying underexplored policies
- Periodic resets: Every 30 days, increase exploration budget temporarily

---

### Risk 2: Malicious Experience Gossip

**Scenario:** Compromised node gossips fake "good experiences" to poison network.

**Mitigation:**
- Signature verification (only accept from authorized nodes)
- Corroboration requirement (need 2+ witnesses)
- Reputation decay (bad recommenders get ignored)

---

### Risk 3: Exploration Budget Exhausted Too Fast

**Scenario:** Network tries too many new policies, none long enough to evaluate.

**Mitigation:**
- Minimum trial count: Policy needs N=20 trials before re-evaluation
- Cooldown: After trying new policy, wait 10 minutes before next exploration
- Exploration cap: Max 10% of sessions ever in exploration mode

---

### Risk 4: Learning Creates New Fingerprints

**Scenario:** Optimal policy is fingerprintable (e.g., always uses 127 KB objects).

**Mitigation:**
- Randomization within policy: Even "optimal" policy has variance
- Fingerprint detector: Monitor for low-entropy patterns
- Admin review: All adopted policies logged for operator audit

---

## Success Metrics for Phase 5.8

**After 6 months of v2 deployment:**

1. **Performance:** Throughput ≥ 105% of v1 baseline (modest but measurable gain)
2. **Stability:** No additional crashes or resource leaks (v2 = v1 stability)
3. **Adaptability:** New censorship pattern mitigated in <1 week (vs >1 month manual tuning)
4. **Safety:** Zero hard constraint violations (learning never suicidal)
5. **Explainability:** Operator can trace all policy changes in logs

**If any metric fails:** Disable learning layer, revert to v1 deterministic core.

---

## Timeline (Provisional)

**Prerequisite:** v1 deployed and stable for ≥3 months

**Sprint 1-2:** Policy + Bandit + Gossip (6-8 weeks)
**Sprint 3-4:** Canary + Watchdog + Genetic Search (4-6 weeks)
**Sprint 5:** Integration + Testing (4 weeks)
**Validation:** 30-day canary in test network

**Total:** ~4-5 months from start of Phase 5.8 to production v2 release

---

## Open Questions (To Be Resolved in Phase 5.8)

1. **Reward function tuning:** What weight for success vs throughput vs signals?
2. **Context granularity:** How fine-grained should ContextBucket be?
3. **Exploration budget:** Is 10% too high? Too low?
4. **Corroboration threshold:** Require 2 witnesses or 3?
5. **Genetic search runtime:** Run offline once/week or continuous?

**Decision:** Defer these to Phase 5.8 implementation when real data available.

---

## Relationship to Other Future Phases

**Phase 5.8 (This Document):** Learning layer for existing core
**Phase 6 (Hypothetical):** Advanced obfuscation (WebRTC mimicry, etc.)
**Phase 7 (Hypothetical):** Public network (open onboarding, economics)
**Phase 8 (Hypothetical):** Anonymity layer (onion routing)

**Key Insight:** Phase 5.8 does NOT require Phases 6-8. It optimizes the **existing v1 core**, not a different architecture.

---

## References

- `docs/MVP_SCOPE.md` - What v1 includes and excludes
- `docs/PERFORMANCE_TARGETS.md` - Baseline metrics to improve upon
- `docs/MODE_BEHAVIOR.md` - Current adaptive logic to enhance

**Contact:** MESHX Engineering Team
**Status:** Vision document (implementation TBD after v1 deployment)
