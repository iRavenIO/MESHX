# Decision Flow Walkthroughs: Real Crisis Scenarios

**Version**: 1.0.0-phase7
**Last Updated**: 2026-01-27
**Classification**: OPERATIONAL EXAMPLES

---

## Purpose

This document provides detailed walkthroughs of realistic crisis scenarios, showing complete CLI commands, decision points, and expected outcomes. Use these as templates for real incidents.

**Format**: Each scenario includes:
- Initial situation and symptoms
- Complete CLI command sequence
- Expected outputs at each step
- Decision points with rationale
- Success/failure indicators
- Rollback triggers

---

## Walkthrough 1: HTTPS Blocking with Curtain Deployment (Iran)

### Initial Situation

**Date/Time**: 2026-01-27 14:00 UTC
**Reporter**: User reports + monitoring alerts
**Region**: Iran (IR)
**Symptoms**:
- Connection success rate dropped from 95% to 18% over 30 minutes
- Multiple user reports of "connection timeout"
- Monitoring dashboard shows spike in HTTPS connection failures

### Phase 1: OBSERVE (Issue TestPlan)

#### Step 1.1: Assess Situation

```bash
# Check current node status
$ meshx-admin node list --region IR --role client

NODE ID              ROLE    REGION  LAST SEEN       CONFIGS  STATUS
-------------------- ------- ------- --------------- -------- ------
node-client-ir-001   client  IR      1m ago          0        online
node-client-ir-002   client  IR      2m ago          0        online
node-client-ir-003   client  IR      1m ago          0        online
...
(45 nodes total in IR region)
```

**Initial assessment**:
- Problem started 30 minutes ago
- Affects client nodes in IR region
- HTTPS connections specifically affected
- No active configs currently applied

#### Step 1.2: Issue TestPlan

```bash
$ meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT,TEST_PROTOCOL_ENUM \
  --duration 12h \
  --rationale "Connection success dropped from 95% to 18% over 30 minutes starting 2026-01-27 13:30 UTC. Multiple user reports of HTTPS timeouts. Monitoring shows spike in connection failures. Suspected curtain deployment based on timing (midday local time, typical deployment window). Testing HTTPS reachability, curtain signatures, and protocol enumeration to confirm blocking mechanism and scope." \
  --sign-key ~/.meshx/operator.key

Creating TestPlan...
  Selected tests: TEST_EXIT_PROBE_HTTPS, TEST_CURTAIN_DETECT, TEST_PROTOCOL_ENUM
  Operator key: bfa1efa592604421
✓ TestPlan created and signed
  Plan ID: plan-1737989340
  Valid until: 2026-01-28 02:00:00 UTC
  Targets: role:client,region:IR
  Tests: 3
  Rationale: Connection success dropped from 95% to 18%...
✓ TestPlan saved to: plan-1737989340.json
  Next step: Distribute this TestPlan to nodes via gossip or direct delivery
```

**Decision point**: Duration set to 12h (not 24h) because we expect to have evidence within 1-2 hours. If situation evolves, can issue new TestPlan.

#### Step 1.3: Distribute and Monitor

```bash
$ meshx-control-plane push-testplan plan-1737989340.json
✓ TestPlan distributed to control plane
✓ Gossip initiated to 45 target nodes

$ meshx-admin testplan status --plan-id plan-1737989340

Plan: plan-1737989340
Status: ACTIVE
Issued: 2026-01-27 14:05:00 UTC
Expires: 2026-01-28 02:00:00 UTC
Target nodes: 45 (role:client, region:IR)
Reports received: 0/45 (0%)
Elapsed: 2 minutes
```

**Wait 10-15 minutes for reports to arrive...**

```bash
# Check again after 15 minutes
$ meshx-admin testplan status --plan-id plan-1737989340

Plan: plan-1737989340
Status: ACTIVE
Reports received: 42/45 (93%)
Elapsed: 17 minutes

Report summary:
  Complete: 42
  In progress: 1
  Failed: 2 (nodes unreachable)
```

**Decision point**: 93% report rate is excellent. Proceed to collection.

### Phase 2: EVIDENCE (Collect Reports)

```bash
$ meshx-admin reports collect --plan-id plan-1737989340

Collecting reports for TestPlan: plan-1737989340
✓ Retrieved 42 encrypted reports from control plane
✓ Decrypted 42/42 reports with operator key
✓ Saved to reports/plan-1737989340/

$ meshx-admin reports verify --plan-id plan-1737989340

Verifying report signatures for TestPlan: plan-1737989340
✓ Verified 42/42 node signatures
✓ All node identities valid
✓ No tampering detected
```

### Phase 3: ANALYZE (Interpret Results)

```bash
$ meshx-admin reports aggregate --plan-id plan-1737989340

Plan: plan-1737989340
Reports Received: 42/45 nodes
Collection Duration: 2026-01-27 14:05 - 14:22 UTC (17 minutes)

═══════════════════════════════════════════════════════════════

TEST RESULTS SUMMARY:

TEST_EXIT_PROBE_HTTPS:
  Success:    8/42  (19%)  ← CRITICAL: 81% failure rate
  Failure:   34/42  (81%)
  Avg RTT (successful): 2450ms
  Error pattern: "Connection timeout after 10s"

TEST_CURTAIN_DETECT:
  Detected:      38/42  (90%)  ← CRITICAL: Curtain signature confirmed
  Not Detected:   4/42  (10%)
  Signature confidence: HIGH
  Pattern: Middlebox RST injection on TLS ClientHello

TEST_PROTOCOL_ENUM:
  HTTPS (443):   Blocked   (81% failure)
  HTTP (80):     Degraded  (45% failure)
  DNS (53):      Working   (98% success)
  QUIC (443):    Blocked   (85% failure)

═══════════════════════════════════════════════════════════════

REGIONAL BREAKDOWN:

  Tehran:   12% success (24 nodes)  ← Most affected
  Isfahan:  28% success (12 nodes)
  Shiraz:   50% success (6 nodes)   ← Less affected (southern region)

═══════════════════════════════════════════════════════════════

SEVERITY ASSESSMENT: CRITICAL

Evidence:
  • 81% HTTPS connection failure rate
  • 90% curtain detection rate (HIGH confidence)
  • Affects 42/45 nodes (93% of target population)
  • Blocking sustained >30 minutes
  • Consistent error pattern (timeout after 10s)

Blocking Mechanism Identified:
  • Middlebox RST injection on TLS ClientHello
  • Curtain-style DPI deployment
  • HTTPS and QUIC both affected (TLS fingerprinting)
  • HTTP partially affected (possible SNI inspection)

═══════════════════════════════════════════════════════════════

RECOMMENDED ACTIONS:

Primary mitigations:
  1. enable_dtn              (store-and-forward for intermittent connectivity)
  2. adjust_chunk_size:8     (smaller chunks to avoid reassembly blocking)
  3. set_behavior_profile:stealth  (reduce TLS fingerprinting)

Alternative mitigations (if primary fails):
  4. adjust_backoff_profile:exponential  (better retry under blocking)
  5. adjust_exit_preference_weights      (prefer less-affected regions)

Expected improvement: 60-80% success rate within 30 minutes

═══════════════════════════════════════════════════════════════
```

**Analysis**:
1. **Severity**: CRITICAL (>80% failure, curtain confirmed, sustained blocking)
2. **Mechanism**: TLS-based blocking (curtain DPI)
3. **Scope**: Nearly all nodes in IR region affected
4. **Confidence**: HIGH (90% detection rate, consistent pattern)

**Decision**: Proceed to AppliedConfig issuance. This clearly meets HIGH severity threshold.

### Phase 4: DECIDE (Issue AppliedConfig)

```bash
$ meshx-admin config issue \
  --from-testplan plan-1737989340 \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8,set_behavior_profile:stealth \
  --duration 24h \
  --rationale "TestPlan plan-1737989340 confirms CRITICAL severity blocking. Evidence: 81% HTTPS failure rate (down from 95% baseline), 90% curtain detection rate with HIGH confidence, 93% of nodes affected (42/45). Blocking mechanism: Middlebox RST injection on TLS ClientHello (curtain-style DPI). Sustained >30 minutes with consistent error pattern. Severity justification: >80% failure rate, curtain signature confirmed, affects majority of population, blocking mechanism identified. Actions selected: (1) enable_dtn provides store-and-forward for intermittent connectivity during RST injection attacks, (2) adjust_chunk_size:8 reduces reassembly attack surface by limiting chunk size that DPI must reassemble, (3) set_behavior_profile:stealth reduces TLS fingerprinting to evade SNI-based inspection. Expected outcome: Connection success improvement to 60-80% within 30 minutes as DTN routes around blocking and smaller chunks evade reassembly. Rollback triggers: (a) Queue depth >800 messages sustained >30min indicates DTN queue unbounded growth, (b) Memory usage >75% indicates resource pressure, (c) No improvement in success rate after 60 minutes indicates mitigations ineffective, (d) Success rate degrades below baseline (18%) indicates config made situation worse. Config valid for 24h to cover sustained crisis period, will re-evaluate before expiration." \
  --sign-key ~/.meshx/operator.key

Creating AppliedConfig...
  Parse duration: 24h ✓
  Parse targets: role:client, region:IR ✓
  Parse actions: enable_dtn, adjust_chunk_size:8, set_behavior_profile:stealth ✓
  Validate actions: All in allowlist ✓
  Load operator key: ~/.meshx/operator.key ✓

✓ AppliedConfig created and signed
  Config ID: config-1737990120
  Valid until: 2026-01-28 14:35:00 UTC (24h)
  Derived from: plan-1737989340
  Targets: role:client, region:IR (42 nodes)
  Actions: 3
    1. enable_dtn
    2. adjust_chunk_size: 8 KB
    3. set_behavior_profile: stealth
  Safety caps:
    Max bandwidth: 5 Mbps (mobile), 100 Mbps (desktop)
    Max concurrent flows: 50
    Max test activity rate: 10/hour
  Rationale: [see above, 450 chars]

✓ AppliedConfig saved to: config-1737990120.json
  Next step: Distribute this AppliedConfig to nodes via gossip or direct delivery
```

**Decision rationale breakdown**:
- **Evidence cited**: Specific numbers from TestPlan results
- **Severity justified**: Explains why CRITICAL (>80% failure, confirmed mechanism)
- **Actions justified**: Explains why each action is appropriate
- **Expected outcome**: Measurable improvement (60-80% success)
- **Rollback triggers**: Specific, measurable conditions

### Phase 5: ENFORCE (Monitor Application)

#### Step 5.1: Distribute Config

```bash
$ meshx-control-plane push-config config-1737990120.json
✓ AppliedConfig distributed to control plane
✓ Gossip initiated to 42 target nodes
```

#### Step 5.2: Monitor Application Status

```bash
# Check immediately after distribution
$ meshx-admin config status --config-id config-1737990120

Config: config-1737990120
Status: DISTRIBUTING
Issued: 2026-01-27 14:35:00 UTC
Expires: 2026-01-28 14:35:00 UTC (in 23h 58m)
Derived from: plan-1737989340
Target nodes: 42 (role:client, region:IR)

Application status:
  Applied:  0/42  (0%)
  Rejected: 0/42  (0%)
  Pending: 42/42  (100%)

Elapsed: 2 minutes
```

**Wait 10-15 minutes for application...**

```bash
# Check after 15 minutes
$ meshx-admin config status --config-id config-1737990120

Config: config-1737990120
Status: ACTIVE
Application status:
  Applied:  40/42  (95%)  ← Excellent application rate
  Rejected: 0/42   (0%)
  Pending:  2/42   (5%)   (nodes may be temporarily unreachable)

Elapsed: 17 minutes

Application details:
  enable_dtn:                    40/40 applied (100%)
  adjust_chunk_size:8:           40/40 applied (100%)
  set_behavior_profile:stealth:  40/40 applied (100%)

Rejections: None
```

**Decision point**: 95% application rate with no rejections is excellent. Proceed to effectiveness monitoring.

#### Step 5.3: Monitor Effectiveness

**Wait 30 minutes for behavior to stabilize...**

```bash
# Check node health after 30 minutes
$ meshx-admin node inspect --node-id node-client-ir-001 --show-active-configs

Node Identity:
  ID:       node-client-ir-001
  Role:     client
  Region:   IR-Tehran
  Platform: mobile
  Status:   online (last seen 1m ago)

Active AppliedConfigs:
  • config-1737990120 (expires in 23h 30m)
    Actions applied:
      - enable_dtn ✓
      - adjust_chunk_size:8 ✓
      - set_behavior_profile:stealth ✓
    Applied at: 2026-01-27 14:42:00 UTC (45 minutes ago)
    Status: HEALTHY

Current Enforcement State:
  DTN Enabled:        YES
  DTN Queue Depth:    12 messages  ← Healthy (< 100)
  DTN Queue Size:     450 KB       ← Healthy (< 10 MB)
  Chunk Size:         8 KB         (was 16 KB)
  Behavior Profile:   stealth      (was baseline)
  Bandwidth Cap:      5 Mbps       (platform limit: mobile)

Performance Metrics (last 30 min):
  Connection attempts:  45
  Successes:           31  (69%)  ← IMPROVED from 12% baseline!
  Failures:            14  (31%)
  Avg RTT:            520ms  ← IMPROVED from 2450ms
  DTN deliveries:       8  (messages successfully forwarded)

Resource Usage:
  Memory:  28%  ← Healthy (< 50%)
  CPU:     15%  ← Healthy
  Battery: Normal drain

Status: ✓ HEALTHY - Config effective, no issues detected
```

**Success indicators**:
- ✅ Connection success improved from 12% to 69%
- ✅ DTN queue stable (12 messages, not growing unbounded)
- ✅ Memory usage healthy (28%)
- ✅ RTT improved dramatically (520ms vs 2450ms)

**Check a few more nodes to confirm...**

```bash
$ meshx-admin node list --region IR --with-active-configs

NODE ID              SUCCESS RATE  DTN QUEUE  MEMORY  STATUS
-------------------- ------------- ---------- ------- --------
node-client-ir-001   69% (was 12%) 12 msgs    28%     healthy
node-client-ir-002   72% (was 8%)  18 msgs    31%     healthy
node-client-ir-003   65% (was 15%) 9 msgs     25%     healthy
node-client-ir-004   71% (was 10%) 15 msgs    29%     healthy
...

Aggregate:
  Avg success rate: 68% (was 12% before config)  ← 56 percentage point improvement!
  Avg DTN queue: 14 messages
  Avg memory: 29%
  Nodes with issues: 0/40
```

**Outcome**: **SUCCESS**
- Connection success improved from 12% to 68% (56 percentage point improvement)
- All performance metrics healthy
- No resource pressure
- No rollback needed

#### Step 5.4: Document Outcome

```bash
# Create incident log entry (example format)
$ cat > incident-log-20260127-iran-blocking.md <<EOF
# Incident: HTTPS Blocking in Iran (2026-01-27)

## Summary
Critical HTTPS blocking detected and mitigated in Iran region using DTN enablement and traffic obfuscation.

## Timeline
- 13:30 UTC: Blocking began (connection success dropped 95% → 18%)
- 14:00 UTC: Monitoring alerts triggered
- 14:05 UTC: TestPlan issued (plan-1737989340)
- 14:22 UTC: Reports collected and analyzed
- 14:35 UTC: AppliedConfig issued (config-1737990120)
- 14:52 UTC: Config applied to 95% of nodes
- 15:05 UTC: Effectiveness confirmed (success rate 68%)

## Evidence
- TestPlan: plan-1737989340
- Reports: 42/45 nodes (93%)
- HTTPS failure rate: 81%
- Curtain detection: 90% (HIGH confidence)
- Blocking mechanism: Middlebox RST injection on TLS ClientHello

## Response
- AppliedConfig: config-1737990120
- Actions: enable_dtn, adjust_chunk_size:8, set_behavior_profile:stealth
- Targets: 42 client nodes in IR region
- Duration: 24h

## Outcome
- Success rate improved: 12% → 68% (56 percentage point improvement)
- Application rate: 95% (40/42 nodes)
- No rejections, no resource issues
- Config remains active (expires 2026-01-28 14:35 UTC)

## Lessons Learned
- Curtain deployment timing (midday local) matches known patterns
- DTN proved effective for RST injection attacks
- Smaller chunk size reduced reassembly blocking
- Stealth profile improved fingerprinting resistance

## Operator
- Operator ID: operator-001
- Decision time: 30 minutes (observation to enforcement)
- Peer review: N/A (single operator on duty, CRITICAL severity)
EOF
```

### Result: Mission Accomplished

**Config remains active for 24h. Plan to**:
1. Monitor for next 24h (check every 4-6 hours)
2. Re-evaluate before expiration (2026-01-28 14:35 UTC)
3. Extend if blocking persists, or let expire if blocking resolved
4. Update runbook with lessons learned

---

## Walkthrough 2: False Alarm - No Action Needed

### Initial Situation

**Date/Time**: 2026-01-28 09:00 UTC
**Reporter**: Single user report
**Region**: Germany (DE)
**Symptoms**:
- One user reports "slow connection"
- No monitoring alerts
- Dashboard shows normal metrics

### Phase 1: OBSERVE

```bash
# Check if this is a widespread issue
$ meshx-admin node list --region DE --role client

NODE ID              SUCCESS RATE  LAST SEEN  STATUS
-------------------- ------------- ---------- -------
node-client-de-001   94%           1m ago     online
node-client-de-002   96%           2m ago     online
node-client-de-003   93%           1m ago     online
...
(20 nodes total, all showing >90% success)
```

**Assessment**: Single user report, no widespread issue detected.

### Phase 2: Issue Diagnostic TestPlan (Conservative)

```bash
$ meshx-admin testplan issue \
  --targets role:client,region:DE \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_LATENCY_SAMPLE \
  --duration 6h \
  --rationale "Single user report of slow connection in DE region. Dashboard shows normal metrics (>90% success across all DE nodes). Issuing conservative diagnostic TestPlan to rule out emerging issue. Shorter duration (6h) and focused tests (HTTPS probe + latency) appropriate for LOW severity diagnostic." \
  --sign-key ~/.meshx/operator.key

✓ TestPlan created and signed
  Plan ID: plan-1738051200
```

**Wait for reports...**

### Phase 3: ANALYZE

```bash
$ meshx-admin reports aggregate --plan-id plan-1738051200

Plan: plan-1738051200
Reports Received: 19/20 nodes (95%)

TEST RESULTS SUMMARY:

TEST_EXIT_PROBE_HTTPS:
  Success:  19/19  (100%)  ← No blocking detected
  Avg RTT:  45ms           ← Normal latency

TEST_LATENCY_SAMPLE:
  Avg: 42ms
  P50: 40ms
  P95: 65ms
  P99: 85ms
  ← All within normal range

SEVERITY ASSESSMENT: NONE

No censorship detected. Connection metrics normal across all nodes.
Likely explanation: Individual user network issue (ISP, local congestion, etc.)

RECOMMENDED ACTIONS: None
  • Do not issue AppliedConfig
  • Respond to user with diagnostic info
  • Continue normal monitoring
```

### Phase 4: DECISION - No Action

**Rationale**: No evidence of censorship. Single user report not confirmed by aggregate data. Appropriate response is user support, not crisis operations.

**Response to user**:
```
"Thank you for the report. Our network diagnostics show normal performance
across all nodes in your region (>95% success rate, ~40ms latency). This
suggests the issue may be local to your network or ISP. Please check:
- Your internet connection
- ISP status page
- Local network congestion
If the issue persists, please provide more details for further investigation."
```

**No AppliedConfig issued.**

**Lesson**: Not every user report requires crisis response. Evidence-based decision making prevents over-reaction.

---

## Walkthrough 3: Config Had Unintended Side Effect - Rollback Required

### Initial Situation

**Date/Time**: 2026-01-29 16:00 UTC
**Context**: Following successful mitigation in Walkthrough 1, config has been active for 25 hours.

### Problem Detected

```bash
# Routine monitoring check
$ meshx-admin node inspect --node-id node-client-ir-005 --show-active-configs

Node Identity:
  ID: node-client-ir-005
  Platform: mobile

Active AppliedConfigs:
  • config-1737990120 (expires in 23h)

Current Enforcement State:
  DTN Queue Depth:  1,245 messages  ← ⚠️ WARNING: Excessive growth
  DTN Queue Size:   47 MB           ← ⚠️ WARNING: Approaching memory limit
  Memory usage:     78%              ← ⚠️ WARNING: High memory pressure

Performance Metrics (last 4 hours):
  Connection success: 45%  ← ⚠️ Degraded from earlier 68%
  DTN queue growth:   +800 messages in 4 hours
```

**RED FLAGS**:
- ❌ DTN queue depth >1000 (exceeded rollback trigger)
- ❌ Memory usage 78% (approaching platform limit)
- ❌ Queue still growing (+800 in 4 hours)
- ❌ Connection success degrading (68% → 45%)

**Decision**: Immediate rollback required. This matches our predefined rollback trigger from Walkthrough 1.

### Execute Rollback

```bash
$ meshx-admin rollback issue \
  --original-config config-1737990120 \
  --targets role:client,region:IR \
  --rationale "Config config-1737990120 causing unintended side effects after 25 hours. Multiple nodes report DTN queue depth >1000 messages with continued growth (+800 in 4 hours). Memory usage 78% and climbing. Connection success degraded from 68% to 45%, suggesting DTN queue buildup interfering with performance. This matches predefined rollback trigger from original config rationale (queue depth >800, memory >75%, success rate degradation). Issuing rollback to return nodes to baseline. Will investigate DTN queue growth issue and consider alternative mitigations." \
  --duration 1h \
  --sign-key ~/.meshx/operator.key

Creating rollback AppliedConfig...
  Loading original config: config-1737990120 ✓
  Computing inverse actions:
    enable_dtn → disable_dtn
    adjust_chunk_size:8 → adjust_chunk_size:16 (return to default)
    set_behavior_profile:stealth → set_behavior_profile:baseline
  ✓

✓ Rollback AppliedConfig created and signed
  Rollback Config ID: rollback-config-1737990120-1738170000
  Rolling back: config-1737990120
  Valid until: 2026-01-29 17:00:00 UTC (1h)
  Targets: role:client, region:IR (40 nodes)
  Inverse actions: 3
    1. disable_dtn
    2. adjust_chunk_size: 16 KB (default)
    3. set_behavior_profile: baseline
  Rationale: [see above]

✓ Rollback config saved to: rollback-config-1737990120-1738170000.json
  Next step: Distribute via gossip or direct delivery
```

### Monitor Rollback

```bash
$ meshx-control-plane push-config rollback-config-1737990120-1738170000.json

# Wait 10 minutes...

$ meshx-admin rollback verify \
  --rollback-config rollback-config-1737990120-1738170000 \
  --original-config config-1737990120

Rollback Status: COMPLETE

Original config: config-1737990120
  Status: REVOKED (rolled back)

Rollback config: rollback-config-1737990120-1738170000
  Status: APPLIED

Application status:
  Rollback applied: 39/40 (98%)
  Original config removed: 39/40 (98%)
  Pending: 1/40 (node temporarily unreachable)

Node state verification:
  Returned to baseline: 39/40
  DTN disabled: 39/40 ✓
  Chunk size reset: 39/40 ✓
  Profile reset: 39/40 ✓

Post-rollback health:
  Avg DTN queue: 0 messages (DTN disabled) ✓
  Avg memory: 32% (down from 78%) ✓
  Connection success: 22% (returned to pre-mitigation baseline)
    ← Note: Blocking still active, but resource pressure resolved
```

### Post-Rollback Actions

**1. Document the issue**:
```bash
$ cat > incident-log-20260129-rollback.md <<EOF
# Rollback Incident: DTN Queue Growth (2026-01-29)

## Summary
Rolled back config-1737990120 due to unexpected DTN queue growth causing memory pressure.

## Problem
- DTN queue depth exceeded 1000 messages (trigger: >800)
- Memory usage reached 78% (trigger: >75%)
- Queue growing +800 messages per 4 hours
- Connection success degraded from 68% to 45%

## Root Cause (Hypothesis)
DTN store-and-forward effective for intermittent blocking, but under sustained
blocking conditions (>24h), queue grows unbounded as messages cannot be delivered.
Need better DTN queue management or alternative mitigation for sustained blocking.

## Actions Taken
- Immediate rollback via rollback-config-1737990120-1738170000
- Inverse actions: disable_dtn, reset chunk size, reset profile
- Application: 98% (39/40 nodes)
- Post-rollback health: Memory 32%, queue cleared

## Outcome
- Resource pressure resolved (memory 78% → 32%)
- DTN queue cleared (1245 messages → 0)
- Connection success returned to baseline (45% → 22%)
  Note: Blocking still active, but resource issues resolved

## Lessons Learned
- DTN effective for intermittent blocking, not sustained multi-day blocking
- Need DTN queue size cap or TTL for messages
- Consider alternative mitigations for sustained blocking scenarios
- Rollback triggers worked as designed (caught issue before node crashes)

## Next Steps
- Investigate alternative mitigations (chunk size alone? Different profile?)
- Consider implementing DTN queue size cap in code
- Update runbook with "sustained blocking" scenario
EOF
```

**2. Investigate alternative mitigations**:
```bash
# Option 1: Try chunk size alone (without DTN)
$ meshx-admin config issue \
  --from-testplan plan-1737989340 \
  --targets role:client,region:IR \
  --actions adjust_chunk_size:4,set_behavior_profile:stealth \
  --duration 12h \
  --rationale "Alternative mitigation after DTN rollback due to queue growth. Trying smaller chunks (4KB instead of 8KB) with stealth profile, WITHOUT DTN to avoid queue issues under sustained blocking." \
  --sign-key ~/.meshx/operator.key

# Monitor to see if this improves success rate without DTN queue issues
```

**Lesson**: Even successful configs can have unintended long-term effects. Monitoring and predefined rollback triggers prevent serious problems.

---

## Summary: Key Patterns

### Pattern 1: Evidence-Based Decision Making
- Always issue TestPlan before AppliedConfig
- Wait for aggregate data (not single reports)
- Document evidence in rationale

### Pattern 2: Conservative Escalation
- Start with observation (TestPlan)
- Small scope if unsure (single region, short duration)
- Can always iterate with additional configs

### Pattern 3: Predefined Rollback Triggers
- Define rollback conditions in original rationale
- Monitor against those conditions
- Execute rollback when triggered (don't wait)

### Pattern 4: Document Everything
- Incident logs for every crisis
- Lessons learned for every rollback
- Update runbooks with new patterns

### Pattern 5: No Action Is an Action
- Sometimes the right response is "no AppliedConfig needed"
- Evidence-based non-action prevents over-reaction
- User support is often better than crisis operations

---

**END OF WALKTHROUGHS**

For more scenarios, see:
- Crisis Operator Runbook (procedures)
- What To Do / What NOT To Do (boundaries)
- Rollback & Recovery Procedures (failure handling)
