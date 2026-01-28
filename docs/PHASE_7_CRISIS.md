# Phase 7: Crisis Mode Design (Controlled Execution)

**Document Version:** Design Draft (Not Yet Implemented)
**Status:** DESIGN ONLY — Requires Explicit Approval
**Last Updated:** 2026-01-27

---

## ⚠️ CRITICAL STATUS NOTICE

**Phase 7 is DESIGN ONLY.**

This document describes a crisis-response capability that:
- Has NOT been implemented
- Does NOT exist in current codebase
- Requires explicit approval before activation
- Can ONLY be enabled via signed AdminPolicy

**Current Status:** Design for review and approval.

---

## Purpose

Phase 7 defines a **bounded, human-controlled crisis response system** that preserves communication under extreme censorship while maintaining:
- Operator accountability
- User safety
- Ethical boundaries
- Legal compliance

**Core Principle:**
> "The system may adapt locally, but authority remains centralized and accountable."

---

## Context

### What Came Before (Phase 6.0)

Phase 6.0 delivered:
- Platform-safe client architecture
- AdminPolicy system (signed, time-bounded)
- Configuration precedence (Platform > Admin > User)
- Soft preferences with hard safety
- Operator-controlled network growth

**Phase 6.0 Status:** COMPLETE and LOCKED

### Why Phase 7 Exists

**Scenario:** Full censorship blackout (0-3% connectivity)
- All known exits burned
- DTN queue filling
- Standard adaptive modes exhausted

**Need:** System must explore parameter space to find working configurations

**Challenge:** Do this WITHOUT:
- Requiring redeployment
- Autonomous escalation
- Endangering users
- Bypassing operator control

---

## Goal

Design a crisis-response capability that:

1. ✅ Preserves communication under extreme censorship
2. ✅ Keeps human operators in the decision loop
3. ✅ Uses ONLY configuration + signed AdminPolicy
4. ✅ Limits risk to users and volunteers
5. ✅ Avoids uncontrolled autonomous behavior
6. ✅ Can be activated selectively on specific nodes

**What Success Looks Like:**
Operator can activate crisis mode on operator-owned infrastructure nodes with a single signed policy, observe results, and decide next steps — all without touching client code.

---

## Hard Constraints (Non-Negotiable)

### Architectural Boundaries

1. ❌ **NO new network protocols**
   - Use existing QUIC/TLS transport
   - Use existing adaptive modes (A/B/C/D)
   - No protocol invention during crisis

2. ❌ **NO impersonation of protected infrastructure**
   - No mimicking government services
   - No financial institution impersonation
   - No satellite/broadcast exploitation
   - No emergency services resemblance

3. ❌ **NO global autonomous behavior**
   - No network-wide automatic escalation
   - No cross-node coordination without operator
   - No emergent behavior beyond local bounds

4. ❌ **NO role escalation without AdminPolicy**
   - Mobile stays CLIENT (always)
   - Desktop relay/exit requires admin authorization
   - No automatic promotion during crisis

5. ❌ **NO behavior outside declared policy scope**
   - All tests explicitly listed in policy
   - All bounds explicitly defined
   - No creative interpretation

6. ❌ **NO changes requiring binary redeployment**
   - Crisis capability built into v1 (dormant)
   - Activated via configuration only
   - Disabled by policy expiration

### Behavioral Boundaries

ALL crisis behavior MUST be:
- **Bounded:** Explicit limits on bandwidth, duration, scope
- **Explainable:** Every action has clear rationale
- **Reversible:** Can be immediately disabled
- **Time-Limited:** Automatic expiration

---

## Architecture

### Three Actors

1. **NODE** (Crisis-Capable, Bounded Autonomy)
   - Performs limited self-testing
   - Makes micro-adjustments within bounds
   - Reports results asynchronously

2. **CONTROL PLANE** (Aggregation + Analysis)
   - Collects reports from crisis-enabled nodes
   - Aggregates by region/exit type/time
   - Presents findings to human operator
   - **Does NOT auto-act**

3. **ADMIN** (Final Authority)
   - Activates/deactivates crisis mode
   - Selects participating nodes
   - Defines test scope and limits
   - Signs all policies

---

## Node Responsibilities (Crisis Mode)

### What Nodes MAY Do (When Enabled)

Nodes perform the following ONLY if `CrisisMode=true` in AdminPolicy:

#### A) Limited Self-Testing

**Allowed Tests:**
1. **Path Probes**
   - Test connectivity to known exits
   - Measure RTT, loss, stall rate
   - Identify burned paths

2. **Exit Probes**
   - Test exit reachability
   - Verify exit is responsive
   - Detect ASN-level blocks

3. **Object Size Probes**
   - Test if larger/smaller objects succeed
   - Stay within mode-appropriate bounds
   - Detect object size curtains

4. **Timing Probes**
   - Test different pacing strategies
   - Measure stall probability
   - Identify timing-based detection

**Test Constraints:**
- Total test bandwidth ≤ `MaxTestBandwidthKBps` (e.g., 50 KB/s)
- Test duration ≤ `MaxTestDurationMinutes` (e.g., 10 minutes)
- No real user traffic in tests (synthetic payloads only)
- No payload data content (random bytes)
- Async execution allowed (results may arrive late)

**Why These Constraints:**
- Low bandwidth: Minimize fingerprinting risk
- Short duration: Limit exposure window
- Synthetic payloads: No user data in tests
- Async: DTN-friendly, survives blackout

#### B) Local Micro-Adaptation

**Allowed Adjustments:**
Nodes MAY make small parameter changes within policy-defined bounds:

- **Object Size:** ±1 step (e.g., 64 KB → 32 KB or 128 KB)
- **Concurrency:** ±1 flow (e.g., 4 flows → 3 or 5)
- **Idle Gap:** ±small jitter (e.g., 100ms ± 50ms)
- **Pacing Rate:** ±10% (within mode cap)

**Bounds:**
All adjustments MUST stay within `ExplorationBounds` defined in AdminPolicy.

**NOT Allowed:**
- Protocol changes (QUIC parameters, encryption)
- Mode override (adaptive mode manager still authoritative)
- Sustained high-throughput during blackout
- Exit selection outside admin-approved list

**Why Micro-Adaptation:**
- Find working configurations during blackout
- Stay within safe parameter space
- Avoid large, visible changes
- Remain reversible

#### C) Reporting

**Report Format:**
```json
{
  "node_id": "abc123...",
  "timestamp": "2026-01-27T10:00:00Z",
  "crisis_active": true,
  "tests_run": ["exit_probe", "path_probe", "object_size_probe"],
  "results": {
    "success_rate": 0.62,
    "rtt_p95_ms": 870,
    "stall_rate": 0.18,
    "mode": "C",
    "burned_exits": ["exit1", "exit2"],
    "working_exits": ["exit3"]
  },
  "local_adjustments": {
    "object_size_kb": 64,
    "concurrency": 2,
    "idle_gap_ms": 150
  },
  "policy_version": 1,
  "policy_expires_at": "2026-01-28T10:00:00Z"
}
```

**Report Constraints:**
- Aggregate results only (no per-user data)
- No identifiers of users or content
- No raw traffic logs
- No IP addresses of users
- Late arrival acceptable (DTN-tolerant)

**Why These Constraints:**
- Privacy: No user tracking
- Security: No sensitive data in reports
- DTN-friendly: Late reports expected during blackout
- Minimal: Only actionable data

---

## Control Plane Responsibilities

### What Control Plane DOES

1. **Collect Reports**
   - Accept reports from crisis-enabled nodes
   - Handle late arrivals (DTN delays expected)
   - Validate signatures and policy versions

2. **Aggregate Results**
   Aggregate by:
   - Geographic region
   - Exit type (datacenter vs residential)
   - Time window (hourly, daily)
   - Adaptive mode (A/B/C/D)

3. **Identify Patterns**
   Look for:
   - Consistent failure patterns
   - Early burn indicators
   - Stable configurations
   - Regional differences

4. **Present Findings to Human Operator**
   Display:
   - Success rates by configuration
   - Working vs burned exits
   - Recommended parameter adjustments
   - Risk assessment

### What Control Plane DOES NOT DO

❌ **Push new behavior automatically**
- Control plane NEVER sends commands to nodes
- All policy updates require admin signature

❌ **Override AdminPolicy constraints**
- Cannot expand test scope beyond policy
- Cannot extend policy expiration

❌ **Trigger crisis activation by itself**
- Only admin can activate crisis mode
- No automatic escalation

❌ **Make decisions without human review**
- All recommendations require operator approval
- No autonomous policy generation

**Rationale:**
Control plane is an **observation and presentation layer**, not an autonomous decision-maker.

---

## Admin Role (Critical Authority)

### Admin is the ONLY Authority That Can:

1. **Activate Crisis Mode**
   - Sign AdminPolicy with `EnableCrisisMode: true`
   - Select which nodes participate
   - Define test scope and exploration bounds

2. **Select Participating Nodes**
   - Crisis mode ONLY on operator-owned infrastructure
   - NEVER on volunteer or user devices
   - Explicit node ID list in policy

3. **Define Test Scope and Limits**
   - Which tests are allowed
   - Bandwidth and duration caps
   - Exploration bounds for micro-adaptation

4. **Issue New Policies Based on Observations**
   - Review control plane findings
   - Decide parameter adjustments
   - Sign and distribute updated policies

5. **Disable Crisis Mode**
   - Immediate revocation via new policy
   - Automatic expiration after policy TTL
   - Kill-switch semantics

### Admin Decision Process

**Activation:**
1. Observe severe censorship (Mode D, high burn rate)
2. Review control plane data (if available)
3. Decide crisis activation is warranted
4. Sign crisis policy with specific scope
5. Distribute policy to selected nodes
6. Monitor results

**Evaluation:**
1. Wait for reports (may be delayed due to DTN)
2. Review aggregated findings
3. Identify working configurations
4. Decide next action:
   - Expand crisis scope (more nodes)
   - Update exploration bounds
   - Disable crisis mode (if successful config found)
   - Revoke policy (if too risky)

**All Admin Actions:**
- Explicit (no defaults)
- Signed (Ed25519)
- Time-bounded (automatic expiration)
- Auditable (logged)

---

## AdminPolicy Extension (Crisis Mode)

### Conceptual Structure

```go
type AdminPolicy struct {
    // Existing Phase 6.0 fields
    Version      int
    IssuedAt     time.Time
    ExpiresAt    time.Time
    AllowedRoles []string
    // ... other existing fields

    // NEW: Crisis Mode Extension
    EnableCrisisMode bool
    CrisisScope      *CrisisScope
}

type CrisisScope struct {
    // Node targeting
    Nodes []string // NodeIDs that may enter crisis mode

    // Allowed tests
    AllowedTests []string // ["path_probe", "exit_probe", "object_size_probe"]

    // Test limits
    MaxTestBandwidthKBps   int // e.g., 50
    MaxTestDurationMinutes int // e.g., 10

    // Local exploration
    AllowLocalExploration bool
    ExplorationBounds     *ExplorationBounds
}

type ExplorationBounds struct {
    ObjectSizeSteps   []int // e.g., [-1, 0, +1] (one step down, same, one step up)
    ConcurrencySteps  []int // e.g., [-1, 0, +1]
    IdleGapJitterMs   int   // e.g., ±50ms
    PacingRatePercent int   // e.g., ±10%
}
```

### Example Crisis Policy

```json
{
  "version": 1,
  "issued_at": "2026-01-27T10:00:00Z",
  "expires_at": "2026-01-28T10:00:00Z",
  "allowed_roles": ["relay", "exit"],

  "enable_crisis_mode": true,
  "crisis_scope": {
    "nodes": ["node_relay1", "node_relay2", "node_exit1"],
    "allowed_tests": [
      "path_probe",
      "exit_probe",
      "object_size_probe"
    ],
    "max_test_bandwidth_kbps": 50,
    "max_test_duration_minutes": 10,
    "allow_local_exploration": true,
    "exploration_bounds": {
      "object_size_steps": [-1, 0, 1],
      "concurrency_steps": [-1, 0, 1],
      "idle_gap_jitter_ms": 50,
      "pacing_rate_percent": 10
    }
  },

  "signature": "..."
}
```

### Policy Expiration Behavior

**When Policy Expires:**
1. Node automatically disables crisis mode
2. Reverts to standard adaptive behavior
3. Stops all tests immediately
4. Stops sending crisis reports
5. Returns to Phase 6.0 baseline behavior

**No Operator Action Required:**
Policy expiration is automatic (time-bounded safety).

---

## Ethical and Legal Safeguards

### Who Can Participate in Crisis Mode

**ONLY Operator-Owned Infrastructure:**
- Dedicated relay servers
- Dedicated exit servers
- Operator VPS instances

**NEVER:**
- Volunteer devices
- User devices (mobile or desktop)
- Third-party infrastructure

**Rationale:**
Operator assumes all risk. Users and volunteers protected.

### What Crisis Mode DOES NOT Do

1. **No Exploitation of Protected Infrastructure**
   - No mimicking government services
   - No financial institution impersonation
   - No satellite/broadcast exploitation
   - No emergency services resemblance

2. **No User Data Involved**
   - All tests use synthetic payloads
   - No user traffic in probes
   - No content analysis
   - No user tracking

3. **No Impersonation**
   - Traffic remains identifiable as MESHX
   - No protocol spoofing
   - No certificate impersonation
   - No domain fronting without explicit permission

4. **No Coercion**
   - Users never forced into crisis testing
   - Volunteer nodes never enrolled without consent
   - Operator-owned infrastructure only

### Audit Trail

**All Crisis Activity Must Be:**
- Logged with timestamps
- Signed by admin (policy)
- Reported to control plane
- Reviewable post-event

**Audit Data Includes:**
- Which nodes entered crisis mode
- When crisis mode was activated/deactivated
- What tests were run
- What adjustments were made
- Success/failure rates
- Admin decisions and policies

**Why:**
Accountability for post-event analysis and legal compliance.

### Legal Considerations

**Operator Responsibilities:**
- Comply with local laws on network testing
- Respect terms of service for infrastructure providers
- Avoid causing harm to third-party networks
- Document informed consent for all participants

**User Protection:**
- Users never involved in crisis testing
- User privacy maintained (no tracking)
- User devices never at elevated risk

**Ethical Principle:**
> "This system exists to preserve life and communication, not to escalate conflict or endanger users."

---

## Success Criteria

### Phase 7 Design is COMPLETE When:

1. ✅ **Crisis behavior fully describable via AdminPolicy**
   - All tests, bounds, and limits in policy
   - No hidden behavior
   - No hardcoded crisis logic beyond what policy can express

2. ✅ **No code changes required to activate**
   - Crisis capability dormant in v1 binary
   - Activated purely via signed policy
   - No redeployment needed

3. ✅ **All node actions bounded and reversible**
   - Test bandwidth capped
   - Test duration limited
   - Exploration bounds explicit
   - Automatic reversion on policy expiration

4. ✅ **Human operators remain in control**
   - Control plane does not auto-act
   - Admin signs all policies
   - No autonomous escalation

5. ✅ **Late/partial data does not break system**
   - DTN-tolerant reporting
   - Control plane handles delayed reports
   - No synchronous dependencies

6. ✅ **Ethical and legal risks explicitly addressed**
   - Operator-owned infrastructure only
   - No user involvement
   - No protected infrastructure exploitation
   - Full audit trail

---

## Implementation Status

### Current Status: DESIGN ONLY

**Phase 7 has:**
- ❌ NOT been implemented
- ❌ NOT been coded
- ❌ NOT been tested
- ❌ NOT been activated

**Phase 7 exists as:**
- ✅ Design document (this file)
- ✅ Conceptual architecture
- ✅ Policy structure specification

### Activation Requirements

**Before Phase 7 Can Be Implemented:**
1. Explicit approval of this design
2. Security review
3. Legal review
4. Ethical review
5. Operator decision to proceed

**Before Phase 7 Can Be Activated:**
1. Implementation complete
2. Testing complete
3. Admin signs activation policy
4. Operator-owned infrastructure ready

---

## What Phase 7 IS and IS NOT

### Phase 7 IS:

- ✅ A bounded exploration capability
- ✅ Human-controlled and operator-accountable
- ✅ Configuration-driven (no binary changes)
- ✅ Time-limited and reversible
- ✅ Designed for extreme censorship scenarios
- ✅ Protective of users and volunteers

### Phase 7 IS NOT:

- ❌ An autonomous crisis response system
- ❌ A global coordination mechanism
- ❌ A protocol invention layer
- ❌ A user-involving testing system
- ❌ An impersonation or exploitation tool
- ❌ A permanent operational mode

---

## Deployment Scenarios (Hypothetical)

### Scenario 1: Exit Burn During Protest

**Situation:**
- Major protest in Tehran
- All datacenter exits blocked within 2 hours
- DTN queue filling
- Standard adaptive modes exhausted

**Admin Action:**
1. Review control plane data (last reports before blackout)
2. Identify operator-owned relay/exit infrastructure
3. Sign crisis policy:
   - Enable crisis mode on 3 relay nodes
   - Allow exit probes, path probes
   - Exploration bounds: object size ±1 step
   - Duration: 24 hours
   - Bandwidth cap: 50 KB/s per node
4. Distribute policy via DTN (delayed arrival expected)

**Node Behavior:**
- Nodes receive policy (may be delayed hours)
- Activate crisis mode
- Run exit probes (identify if any exits working)
- Try object size adjustments (±1 step)
- Report findings asynchronously

**Control Plane:**
- Receives reports (may be delayed)
- Aggregates: "32 KB objects succeed at 60% rate"
- Presents to admin

**Admin Decision:**
- Issue new policy: "Use 32 KB objects"
- Distribute to all clients
- Monitor success rate

**Outcome:**
Connectivity restored at reduced throughput (60% success, small objects).

### Scenario 2: False Alarm

**Situation:**
- Initial reports suggest severe blocking
- Admin activates crisis mode
- Turns out to be temporary routing issue (resolved in 1 hour)

**Crisis Mode:**
- Activated for 24 hours
- Nodes run tests
- Reports show: "Normal success rate, no blocking"

**Admin Action:**
- Issue revocation policy (immediate)
- OR wait for auto-expiration

**Outcome:**
Crisis mode cleanly disabled, no harm done.

### Scenario 3: Escalation Beyond Bounds

**Situation:**
- Crisis mode activated
- Reports suggest working configuration found
- But admin wants to test beyond exploration bounds

**Correct Response:**
- Issue NEW policy with expanded bounds
- Sign and distribute
- Monitor results

**Incorrect Response (Prevented by Design):**
- ❌ Node autonomously expands testing
- ❌ Control plane overrides policy
- ❌ Automatic escalation

**Why Correct:**
Human-in-loop required for bound expansion.

---

## Relationship to Other Phases

### Phase 5.7 (Survivability Regime)
- **Provides:** Adaptive modes (A/B/C/D), DTN, bounded resources
- **Used By:** Phase 7 (crisis mode operates within adaptive mode constraints)

### Phase 6.0 (Client Architecture)
- **Provides:** Platform safety, AdminPolicy system, config precedence
- **Used By:** Phase 7 (crisis mode uses AdminPolicy for activation)

### Phase 5.8 (Learning Layer) — Deferred
- **Not Required:** Phase 7 does NOT depend on learning layer
- **Different Scope:** Phase 5.8 is long-term optimization, Phase 7 is crisis response
- **Potential Future:** Phase 5.8 could inform Phase 7 exploration bounds (data-driven)

---

## Open Questions (For Review)

1. **Test Duration:**
   - Is 10 minutes sufficient for meaningful probes?
   - Should duration scale with severity?

2. **Bandwidth Cap:**
   - Is 50 KB/s per node appropriate?
   - Should cap vary by node capacity?

3. **Exploration Bounds:**
   - Are ±1 steps too conservative?
   - Should bounds expand after N hours in crisis?

4. **Reporting Delay:**
   - How long should control plane wait for reports?
   - How to handle nodes that never report?

5. **Policy Distribution:**
   - How to distribute crisis policy during blackout?
   - Fallback if DTN queue overflows?

6. **Revocation:**
   - Should emergency revocation use out-of-band channel?
   - What if nodes don't receive revocation?

**Resolution:** These questions require operational experience to answer. Defer to post-deployment observation.

---

## Next Steps (If Approved)

### Design Phase (Current):
- ✅ Document created
- ⏳ Awaiting review and approval

### Implementation Phase (If Approved):
1. Implement CrisisScope in AdminPolicy
2. Add crisis mode flag to node configuration
3. Implement test probes (path, exit, object size)
4. Implement exploration logic (bounded adjustments)
5. Add crisis reporting to control plane
6. Write tests for crisis behavior
7. Security audit
8. Legal review

### Activation Phase (Post-Implementation):
1. Deploy v1 with dormant crisis capability
2. Observe under normal conditions (90+ days)
3. Gather operational data
4. Admin decides if/when to activate
5. Sign first crisis policy (limited scope)
6. Monitor results
7. Iterate based on findings

---

## Conclusion

Phase 7 provides a **bounded, human-controlled crisis response capability** that:
- Preserves communication under extreme censorship
- Maintains operator accountability
- Protects users and volunteers
- Respects ethical and legal boundaries
- Can be activated without redeployment

**Status:** DESIGN COMPLETE, awaiting approval.

**Philosophy:**
> "The system knows how to survive. Operators decide when to explore. Authority remains human."

---

## Document Status

**Version:** 1.0 (Design Draft)
**Status:** PENDING REVIEW
**Approval Required From:**
- Technical lead
- Security team
- Legal counsel
- Ethics board (if applicable)

**Next Action:** Review and approve/reject this design before proceeding to implementation.

---

## References

- `docs/MVP_SCOPE.md` - Phase 5.7 core capabilities
- `docs/CLIENT_ARCHITECTURE.md` - Phase 6.0 client architecture
- `docs/PHASE_5.8_VISION.md` - Learning layer (deferred)
- `docs/IRAN_THREAT_MODEL.md` - Censorship context

**Contact:** MESHX Engineering Team
**Status:** Design for Review
