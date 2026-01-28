# MESHX Crisis Operator Runbook

**Version**: 1.0.0-phase7
**Last Updated**: 2026-01-27
**Classification**: OPERATIONAL PROCEDURES

---

## Purpose

This runbook provides step-by-step procedures for MESHX operators responding to network censorship crises. It assumes you are working under time pressure with incomplete information.

**Key Principle**: Every action you take is explicit, signed, and reversible. When in doubt, observe longer before acting.

---

## Prerequisites

Before you can operate in crisis mode, ensure you have:

- [ ] `meshx-admin` CLI installed and tested
- [ ] Operator Ed25519 private key secured (HSM or encrypted storage)
- [ ] Access to control plane monitoring dashboards
- [ ] Secure communication channel with other operators
- [ ] Copy of "What To Do / What NOT To Do" guide
- [ ] Incident log template ready

---

## Crisis Decision Loop Overview

```
1. OBSERVE   → Issue TestPlans to gather evidence
2. EVIDENCE  → Collect and verify node reports
3. ANALYZE   → Aggregate results, identify patterns
4. DECIDE    → Generate AppliedConfig with rationale
5. ENFORCE   → Monitor application, prepare rollback
```

**Duration**: Typically 30 minutes to 2 hours for complete cycle
**Iterations**: May need multiple cycles as situation evolves

---

## Phase 1: OBSERVE (Issue TestPlans)

### When to Activate

Activate crisis observation when you have credible evidence of:
- Sudden drop in connection success rates (>20% decline)
- User reports of blocking (>10 reports in 1 hour)
- Known censorship events (government announcements, etc.)
- Partner organization alerts

**DO NOT activate for**:
- Individual user connection issues
- Normal network congestion
- Planned maintenance windows
- Rumors without evidence

### Step 1.1: Assess Situation

**Time budget**: 5-10 minutes

1. Check monitoring dashboards:
   ```bash
   # Review recent metrics
   meshx-admin node list --with-active-configs
   ```

2. Identify affected region(s) and role(s):
   - Which geographic region? (e.g., IR, CN, RU)
   - Which node roles? (client, relay, exit)
   - Which protocols? (HTTPS, DNS, etc.)

3. Document initial observations:
   ```
   Date/Time: _______________
   Reporter: _______________
   Initial Symptoms: _______________
   Affected Region(s): _______________
   Affected Role(s): _______________
   ```

### Step 1.2: Select Test Catalog

**Time budget**: 2-3 minutes

Choose tests based on symptoms:

**For HTTPS blocking symptoms**:
```bash
--tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT,TEST_PROTOCOL_ENUM
```

**For DNS interference symptoms**:
```bash
--tests TEST_DNS_PROBE,TEST_DNS_POISON_DETECT
```

**For exit reachability issues**:
```bash
--tests TEST_EXIT_PROBE_HTTPS,TEST_EXIT_PROBE_HTTP,TEST_LATENCY_SAMPLE
```

**For suspected DPI/traffic shaping**:
```bash
--tests TEST_CURTAIN_DETECT,TEST_THROTTLE_DETECT
```

**General diagnostic (when unsure)**:
```bash
--tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT,TEST_DNS_PROBE
```

### Step 1.3: Issue TestPlan

**Time budget**: 3-5 minutes

```bash
# Template
meshx-admin testplan issue \
  --targets role:[ROLE],region:[REGION] \
  --tests [TEST_IDS] \
  --duration [DURATION] \
  --rationale "[EXPLANATION]" \
  --sign-key /path/to/operator.key

# Example: Investigating reported HTTPS blocking in Iran
meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 12h \
  --rationale "Multiple user reports of HTTPS connection failures in IR region starting 2026-01-27 14:00 UTC. Success rate dropped from 95% to 22% over 30 minutes. Investigating potential curtain deployment." \
  --sign-key ~/.meshx/operator.key
```

**Critical checkpoints**:
- [ ] Targets are specific (not "all nodes")
- [ ] Duration is reasonable (12h typical, 24h maximum)
- [ ] Rationale explains WHO, WHAT, WHEN, WHY
- [ ] TestPlan file saved locally

**Output**: `plan-XXXXXXXXXX.json`

### Step 1.4: Distribute TestPlan

**Time budget**: 2-5 minutes

```bash
# Via control plane (production)
meshx-control-plane push-testplan plan-XXXXXXXXXX.json

# Via gossip (if control plane unavailable)
meshx-control-plane gossip-testplan plan-XXXXXXXXXX.json

# Direct delivery (emergency, single node)
meshx-node deliver-testplan --node-id [NODE_ID] plan-XXXXXXXXXX.json
```

**Confirmation**:
```bash
meshx-admin testplan status --plan-id plan-XXXXXXXXXX
```

Expected output:
```
Plan: plan-XXXXXXXXXX
Status: ACTIVE
Expires: 2026-01-28 02:00:00 UTC
Target nodes: 45 (role:client, region:IR)
Reports received: 0/45
```

### Step 1.5: Monitor Collection

**Time budget**: 10-30 minutes (wait for reports)

Expected report arrival:
- First reports: 2-5 minutes
- 50% collected: 10-15 minutes
- 90% collected: 20-30 minutes

```bash
# Check status every 5 minutes
watch -n 300 meshx-admin testplan status --plan-id plan-XXXXXXXXXX
```

**If reports not arriving**:
1. Check control plane connectivity
2. Verify TestPlan signature (nodes reject invalid sigs)
3. Check TestPlan expiration (may have expired)
4. Verify target selector (may have matched 0 nodes)

**Proceed to Phase 2 when**:
- ≥30 reports collected, OR
- ≥70% of target nodes reported, OR
- 30 minutes elapsed (work with what you have)

---

## Phase 2: EVIDENCE (Collect and Verify Reports)

### Step 2.1: Collect Reports

**Time budget**: 3-5 minutes

```bash
meshx-admin reports collect --plan-id plan-XXXXXXXXXX
```

Expected output:
```
✓ Collected 42/45 reports
✓ Decrypted with operator key
✓ Saved to reports/plan-XXXXXXXXXX/
```

**If collection fails**:
- Check operator private key is correct decryption key
- Verify reports are encrypted to your public key
- Check control plane connectivity

### Step 2.2: Verify Signatures

**Time budget**: 2-3 minutes

```bash
meshx-admin reports verify --plan-id plan-XXXXXXXXXX
```

Expected output:
```
✓ Verified 42/42 signatures
✓ All node identities valid
✓ No tampering detected
```

**If signatures invalid**:
- Identify which node(s) have invalid signatures
- Check if node identity keys are revoked
- **DO NOT** use reports with invalid signatures in decision making
- Investigate potential compromise

### Step 2.3: Aggregate Results

**Time budget**: 5-10 minutes

```bash
meshx-admin reports aggregate --plan-id plan-XXXXXXXXXX
```

Expected output:
```
Plan: plan-XXXXXXXXXX
Reports Received: 42/45 nodes
Duration: 2026-01-27 14:00 - 14:25 UTC

Test Results Summary:
  TEST_EXIT_PROBE_HTTPS:
    Success: 9/42 (21%)
    Failure: 33/42 (79%)
    Avg RTT: 2450ms (successful)

  TEST_CURTAIN_DETECT:
    Detected: 38/42 (90%)
    Not Detected: 4/42 (10%)

Regional Breakdown:
  IR-Tehran:   8% success (24 nodes)
  IR-Isfahan:  25% success (12 nodes)
  IR-Shiraz:   50% success (6 nodes)

Recommendation:
  HTTPS blocking detected in 79% of nodes.
  Curtain signature detected in 90% of nodes.
  Severity: HIGH
  Suggested action: Enable DTN for affected regions
```

**Key metrics to analyze**:
1. **Success rate**: <50% indicates significant blocking
2. **Geographic pattern**: Blocking concentrated in specific cities?
3. **Detection consistency**: Do multiple tests agree?
4. **Outliers**: Any nodes behaving differently?

---

## Phase 3: ANALYZE (Interpret Results)

### Step 3.1: Determine Severity

**Time budget**: 5-10 minutes

**Severity Levels**:

**LOW** (Monitor, no action):
- Success rate: 70-90%
- Affects <20% of nodes
- Known temporary issue (maintenance, etc.)
- No curtain/DPI detected

**MEDIUM** (Prepare config, don't deploy yet):
- Success rate: 40-70%
- Affects 20-50% of nodes
- Intermittent blocking detected
- Consider enabling mitigations

**HIGH** (Deploy config):
- Success rate: <40%
- Affects >50% of nodes
- Sustained blocking (>30 min)
- Curtain/DPI detected

**CRITICAL** (Deploy config + notify partners):
- Success rate: <20%
- Affects >80% of nodes
- Complete blocking
- New censorship technique detected

### Step 3.2: Select Mitigations

**Time budget**: 5-10 minutes

Based on test results, select appropriate actions:

**For HTTPS blocking + curtain detection**:
```bash
--actions enable_dtn,adjust_chunk_size:8,set_behavior_profile:stealth
```

**For DNS interference**:
```bash
--actions adjust_exit_preference_weights,enable_dtn
```

**For traffic shaping/throttling**:
```bash
--actions adjust_bandwidth_cap:3,adjust_backoff_profile:aggressive
```

**For exit reachability issues**:
```bash
--actions adjust_exit_preference_weights,adjust_probe_budget:20
```

**General guidelines**:
- Start conservative (fewer actions)
- Can iterate with additional configs if needed
- Prefer reversible actions
- Document rationale for each action

### Step 3.3: Document Decision Rationale

**Time budget**: 5-10 minutes

**Required elements**:
1. **Evidence summary**: What did tests show?
2. **Severity assessment**: Why is this HIGH/MEDIUM/LOW?
3. **Action justification**: Why these specific actions?
4. **Expected outcome**: What should improve?
5. **Rollback trigger**: When would you rollback?

**Example rationale**:
```
"TEST_EXIT_PROBE_HTTPS shows 79% failure rate (down from 95% success).
TEST_CURTAIN_DETECT positive in 90% of nodes.
This matches known curtain deployment patterns.
Severity: HIGH (>50% nodes affected, sustained >30min).

Actions: enable_dtn, adjust_chunk_size:8, set_behavior_profile:stealth
Justification:
- DTN provides store-and-forward for intermittent connectivity
- Smaller chunks reduce reassembly blocking risk
- Stealth profile reduces traffic fingerprinting

Expected: Success rate improvement to 60-80% within 30 minutes.
Rollback if: Queue depth >1000 messages, memory >80%, or no improvement after 1 hour."
```

---

## Phase 4: DECIDE (Issue AppliedConfig)

### Step 4.1: Generate AppliedConfig

**Time budget**: 3-5 minutes

```bash
# Template
meshx-admin config issue \
  --from-testplan [PLAN_ID] \
  --targets [SAME_AS_TESTPLAN] \
  --actions [ACTION_LIST] \
  --duration [DURATION] \
  --rationale "[DECISION_RATIONALE]" \
  --sign-key /path/to/operator.key

# Example
meshx-admin config issue \
  --from-testplan plan-1234567890 \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8,set_behavior_profile:stealth \
  --duration 24h \
  --rationale "TEST_EXIT_PROBE_HTTPS shows 79% failure rate (down from 95% success). TEST_CURTAIN_DETECT positive in 90% of nodes. This matches known curtain deployment patterns. Severity: HIGH (>50% nodes affected, sustained >30min). Actions: enable_dtn provides store-and-forward, chunk_size:8 reduces reassembly risk, stealth profile reduces fingerprinting. Expected: 60-80% success within 30min. Rollback if: queue depth >1000, memory >80%, or no improvement after 1h." \
  --sign-key ~/.meshx/operator.key
```

**Critical checkpoints**:
- [ ] `--from-testplan` matches TestPlan ID
- [ ] `--targets` matches TestPlan targets (consistent scope)
- [ ] `--duration` is reasonable (24h typical, 48h maximum)
- [ ] `--rationale` includes evidence, severity, justification, expected outcome, rollback trigger
- [ ] Actions are from allowlist only
- [ ] AppliedConfig file saved locally

**Output**: `config-XXXXXXXXXX.json`

### Step 4.2: Peer Review (If Time Permits)

**Time budget**: 5-10 minutes (skip if CRITICAL severity)

If multiple operators available, have peer review:
1. Evidence interpretation
2. Severity assessment
3. Action selection
4. Rationale completeness
5. Rollback triggers

**Peer review checklist**:
- [ ] Evidence supports severity level
- [ ] Actions are appropriate for symptoms
- [ ] Rationale is complete and clear
- [ ] Rollback triggers are specific
- [ ] No allowlist violations

### Step 4.3: Distribute AppliedConfig

**Time budget**: 2-5 minutes

```bash
# Via control plane (production)
meshx-control-plane push-config config-XXXXXXXXXX.json

# Verify distribution
meshx-admin config status --config-id config-XXXXXXXXXX
```

Expected output:
```
Config: config-XXXXXXXXXX
Status: DISTRIBUTING
Issued: 2026-01-27 15:30:00 UTC
Expires: 2026-01-28 15:30:00 UTC
Derived from: plan-1234567890
Target nodes: 42 (role:client, region:IR)
Application status:
  Applied: 0/42
  Rejected: 0/42
  Pending: 42/42
```

---

## Phase 5: ENFORCE (Monitor and Manage)

### Step 5.1: Monitor Application

**Time budget**: 10-30 minutes (active monitoring)

```bash
# Check application status every 2 minutes
watch -n 120 meshx-admin config status --config-id config-XXXXXXXXXX
```

**Expected timeline**:
- First applications: 2-5 minutes
- 50% applied: 10-15 minutes
- 90% applied: 20-30 minutes

**Monitor for**:
1. **Application rate**: Are nodes applying the config?
2. **Rejection rate**: Are any nodes rejecting actions?
3. **Error patterns**: Are rejections consistent across nodes?

**Rejection reasons to investigate**:
- "Platform limit exceeded": Action requests more than platform allows (check mobile vs desktop)
- "Invalid signature": Signature verification failed (key mismatch?)
- "Config expired": Config expired before node received it (clock skew?)
- "Action not in allowlist": Unknown action (check action spelling)

### Step 5.2: Monitor Effectiveness

**Time budget**: 30-60 minutes (wait for improvement)

```bash
# Check node health
meshx-admin node list --region IR --with-active-configs

# Inspect specific nodes
meshx-admin node inspect --node-id [NODE_ID] --show-active-configs

# Check if behavior improved
meshx-admin node health --node-id [NODE_ID]
```

**Metrics to monitor**:
1. **Connection success rate**: Did it improve?
2. **Queue depth**: Is DTN queue growing unbounded?
3. **Memory usage**: Is behavior causing memory pressure?
4. **Latency**: Is RTT acceptable?

**Expected improvement timeline**:
- DTN enablement: 5-10 minutes for first improvements
- Chunk size adjustment: Immediate effect
- Profile changes: 5-10 minutes for behavior adaptation

### Step 5.3: Document Outcome

**Time budget**: 10-15 minutes (after 30-60 min observation)

Update incident log:
```
Applied Config: config-XXXXXXXXXX
Application Status: 42/42 applied (0 rejected)
Time to 90% applied: 25 minutes

Effectiveness:
  Success rate before: 21%
  Success rate after (30min): 68%
  Success rate after (60min): 72%

  Queue depth: avg 45 messages (max 120)
  Memory usage: avg 32% (max 45%)
  RTT: avg 380ms (within acceptable range)

Outcome: SUCCESS
  - Connection success improved from 21% to 72%
  - DTN queue stable (no unbounded growth)
  - No platform limit violations
  - No memory pressure

Next steps:
  - Continue monitoring for next 24h
  - Prepare rollback if queue grows >500 or success drops <50%
  - Re-evaluate before config expiration (2026-01-28 15:30 UTC)
```

---

## Rollback Procedures

### When to Rollback

Initiate rollback if:
- **Degraded performance**: Success rate decreases after config applied
- **Resource pressure**: Queue depth >1000, memory >80%, CPU >90%
- **Unexpected behavior**: Nodes behaving erratically
- **Operational error**: Wrong targets, wrong actions, etc.
- **Crisis resolved**: Blocking has ended, return to baseline

### Rollback Types

**Type 1: Issue Rollback Config** (Preferred)
- Creates new config with inverse actions
- Explicitly documents rollback rationale
- Maintains audit trail

**Type 2: Immediate Revocation** (Emergency)
- Revokes config immediately
- Does not reverse actions, just stops further application
- Use when Type 1 too slow

**Type 3: Wait for Expiration** (If no urgency)
- Let config expire naturally
- No explicit rollback needed
- Use when performance acceptable but crisis resolved

### Rollback Execution: Type 1

**Time budget**: 5-10 minutes

```bash
meshx-admin rollback issue \
  --original-config config-XXXXXXXXXX \
  --targets role:client,region:IR \
  --rationale "Queue depth exceeded 800 messages with no stabilization after 45 minutes. Memory usage at 72% and rising. Rolling back DTN enablement while investigating resource consumption." \
  --sign-key ~/.meshx/operator.key
```

**Monitor rollback**:
```bash
meshx-admin rollback verify \
  --rollback-config rollback-config-XXXXXXXXXX \
  --original-config config-XXXXXXXXXX
```

Expected output:
```
Rollback Status: IN_PROGRESS
Original config: config-XXXXXXXXXX (being reversed)
Rollback config: rollback-config-XXXXXXXXXX

Application status:
  Rollback applied: 38/42
  Original config removed: 38/42
  Pending: 4/42

Node state:
  Returned to baseline: 38/42
  Still transitioning: 4/42
```

### Rollback Execution: Type 2

**Time budget**: 3-5 minutes

```bash
meshx-admin rollback revoke \
  --config-id config-XXXXXXXXXX \
  --rationale "Memory exhaustion detected across multiple nodes (>90% usage). Immediate revocation to prevent node crashes." \
  --sign-key ~/.meshx/operator.key
```

**Difference from Type 1**:
- Does NOT reverse actions (nodes keep current state)
- Prevents config from being applied to new nodes
- Stops any pending applications
- Faster than full rollback

### Post-Rollback Actions

1. **Document rollback reason** in incident log
2. **Analyze what went wrong**:
   - Were actions inappropriate?
   - Were parameters too aggressive?
   - Was evidence misinterpreted?
3. **Update runbook** if new failure mode discovered
4. **Notify other operators** of lessons learned

---

## Common Scenarios

### Scenario A: HTTPS Blocking in Iran

**Symptoms**:
- Connection success drops from 95% to 20%
- TEST_EXIT_PROBE_HTTPS failing
- TEST_CURTAIN_DETECT positive

**Response**:
```bash
# 1. Issue TestPlan
meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 12h \
  --rationale "Investigating reported HTTPS blocking" \
  --sign-key operator.key

# 2. Collect and verify (wait 30 min)
meshx-admin reports collect --plan-id plan-XXX
meshx-admin reports verify --plan-id plan-XXX
meshx-admin reports aggregate --plan-id plan-XXX

# 3. Issue config if HIGH severity
meshx-admin config issue \
  --from-testplan plan-XXX \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8,set_behavior_profile:stealth \
  --duration 24h \
  --rationale "[EVIDENCE AND JUSTIFICATION]" \
  --sign-key operator.key

# 4. Monitor for 60 minutes
watch -n 120 meshx-admin config status --config-id config-XXX

# 5. Rollback if needed
meshx-admin rollback issue --original-config config-XXX ...
```

### Scenario B: DNS Interference in China

**Symptoms**:
- DNS queries timing out
- TEST_DNS_PROBE failing
- TEST_DNS_POISON_DETECT positive

**Response**:
```bash
# 1. Issue TestPlan
meshx-admin testplan issue \
  --targets role:client,region:CN \
  --tests TEST_DNS_PROBE,TEST_DNS_POISON_DETECT \
  --duration 12h \
  --rationale "Investigating DNS resolution failures" \
  --sign-key operator.key

# 2. Analyze results
# If DNS poisoning detected...

# 3. Issue config
meshx-admin config issue \
  --from-testplan plan-XXX \
  --targets role:client,region:CN \
  --actions adjust_exit_preference_weights,enable_dtn \
  --duration 24h \
  --rationale "DNS poisoning detected. Adjusting exit preferences to use DoH-capable exits. DTN for retry resilience." \
  --sign-key operator.key
```

### Scenario C: Exit Node Overload

**Symptoms**:
- High latency on specific exits
- Connection timeouts
- No censorship detected

**Response**:
```bash
# 1. Issue TestPlan
meshx-admin testplan issue \
  --targets role:client \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_LATENCY_SAMPLE \
  --duration 6h \
  --rationale "Investigating exit node performance" \
  --sign-key operator.key

# 2. Analyze results
# If specific exits overloaded...

# 3. Issue config
meshx-admin config issue \
  --from-testplan plan-XXX \
  --targets role:client \
  --actions adjust_exit_preference_weights,adjust_probe_budget:30 \
  --duration 12h \
  --rationale "Exits in US-East overloaded. Redistributing traffic to EU exits. Increased probe budget for faster failover." \
  --sign-key operator.key
```

---

## Emergency Contacts

**Before operating in crisis mode, establish**:
- Primary operator contact
- Secondary operator contact (backup)
- Legal advisor contact
- Partner organization contacts

**Communication checklist**:
- [ ] Encrypted communication channel ready
- [ ] Out-of-band contact method established
- [ ] Escalation procedure defined
- [ ] Incident notification templates prepared

---

## Post-Incident Checklist

After crisis resolved:

1. **Complete incident postmortem** (use template in INCIDENT_POSTMORTEM_TEMPLATE.md)
2. **Archive all artifacts**:
   - TestPlan JSON files
   - Report aggregations
   - AppliedConfig JSON files
   - Rollback configs (if any)
   - Operator logs
3. **Update runbook** if new patterns discovered
4. **Share lessons learned** with operator team
5. **Review legal compliance** (was everything within bounds?)

---

## Appendix A: CLI Quick Reference

```bash
# TestPlan operations
meshx-admin testplan issue --targets X --tests Y --duration Z --rationale "..." --sign-key K
meshx-admin testplan status --plan-id P

# Report operations
meshx-admin reports collect --plan-id P
meshx-admin reports verify --plan-id P
meshx-admin reports aggregate --plan-id P

# Config operations
meshx-admin config issue --from-testplan P --targets X --actions Y --duration Z --rationale "..." --sign-key K
meshx-admin config status --config-id C

# Rollback operations
meshx-admin rollback issue --original-config C --targets X --rationale "..." --sign-key K
meshx-admin rollback revoke --config-id C --rationale "..." --sign-key K

# Node operations
meshx-admin node list --region R --with-active-configs
meshx-admin node inspect --node-id N --show-active-configs
meshx-admin node explain --node-id N --behavior B
```

---

## Appendix B: Allowlisted Actions Reference

| Action | Parameters | Effect | Rollback Action |
|--------|------------|--------|-----------------|
| `enable_dtn` | None | Enables store-and-forward | `disable_dtn` |
| `disable_dtn` | None | Disables store-and-forward | `enable_dtn` |
| `adjust_chunk_size` | `size_kb: 4-64` | Changes chunk size | Set to previous value |
| `set_behavior_profile` | `profile: baseline/cautious/aggressive/stealth/crisis` | Changes behavior | `set_behavior_profile:baseline` |
| `adjust_backoff_profile` | `profile: normal/aggressive/exponential` | Changes retry behavior | Set to previous value |
| `adjust_exit_preference_weights` | `weights: {exit_id: weight}` | Rebalances exit traffic | Set to previous weights |
| `adjust_probe_budget` | `budget: 1-50` | Changes probe frequency | Set to previous value |
| `adjust_bandwidth_cap` | `cap_mbps: platform-limited` | Changes bandwidth limit | Set to previous value |

---

**END OF RUNBOOK**

For questions, consult:
- What To Do / What NOT To Do Guide
- Decision Flow Walkthroughs
- Rollback & Recovery Procedures
