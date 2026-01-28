# Rollback and Recovery Procedures

**Version**: 1.0.0-phase7
**Last Updated**: 2026-01-27
**Classification**: FAILURE HANDLING PLAYBOOK

---

## Purpose

This document provides detailed procedures for handling failures, rolling back problematic configurations, and recovering from operational errors. **Every crisis operator should read this before responding to their first incident.**

**Key Principle**: When in doubt, roll back. It's always safer to return to baseline and reassess.

---

## Rollback Decision Matrix

### When to Rollback IMMEDIATELY

Execute rollback **within 5 minutes** if ANY of these conditions occur:

#### 🚨 Critical Failures (P0 - Immediate Rollback)

1. **Node crashes or unresponsiveness**
   - Multiple nodes becoming unreachable after config applied
   - Node process crashes
   - Node health checks failing

2. **Resource exhaustion**
   - Memory usage >80% and climbing
   - CPU usage >90% sustained
   - Storage exhaustion
   - Battery drain rate >2x baseline (mobile)

3. **Queue/buffer overflow**
   - DTN queue depth >1000 messages
   - Message queue growth >500 messages/hour
   - Queue size >100 MB

4. **Metrics degradation**
   - Connection success rate **decreases** after config applied
   - RTT increases >3x baseline
   - Error rate increases >20%

5. **User safety concerns**
   - Evidence of traffic deanonymization
   - Evidence of user tracking
   - Potential harm to users

#### ⚠️ Warning Conditions (Monitor Closely, Prepare Rollback)

1. **Performance degradation**
   - RTT increases 2-3x baseline
   - Success rate improvement <10%
   - Queue growth 200-500 messages/hour

2. **Resource pressure**
   - Memory usage 60-80%
   - CPU usage 70-90%
   - Battery drain 1.5-2x baseline

3. **Partial application failures**
   - Config rejection rate >20%
   - Application rate <80%
   - Inconsistent behavior across nodes

### When to Let Config Expire Naturally

Execute **natural expiration** (no explicit rollback) if:

1. **Crisis resolved**
   - Blocking has ended
   - Metrics returned to baseline naturally
   - Config no longer needed

2. **Config effective but crisis temporary**
   - Success rate improved as expected
   - No resource issues
   - No rollback triggers met
   - Crisis duration < config duration

3. **Near expiration anyway**
   - Config expires within 1-2 hours
   - No active issues
   - Not worth overhead of explicit rollback

### When to Extend Config

Execute **config extension** (issue new config) if:

1. **Crisis persists**
   - Blocking still active near expiration
   - Config effective (success rate improved)
   - No resource issues
   - All rollback triggers avoided

2. **Config highly effective**
   - Success rate >70%
   - No performance degradation
   - Users benefiting
   - Blocking mechanism unchanged

---

## Rollback Types

### Type 1: Full Rollback (Preferred)

**What it does**: Issues new AppliedConfig with inverse actions

**When to use**:
- Config had unintended side effects
- Need to explicitly reverse config actions
- Want complete audit trail

**Advantages**:
- Explicit inverse actions
- Full audit trail
- Controlled rollback timeline
- Can specify rollback duration

**How to execute**:
```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME_AS_ORIGINAL] \
  --rationale "[WHY ROLLING BACK]" \
  --sign-key [KEY_PATH] \
  --duration 1h
```

**Timeline**: 15-30 minutes (distribution + application)

### Type 2: Immediate Revocation (Emergency)

**What it does**: Issues revoke directive to stop config application immediately

**When to use**:
- Emergency (node crashes, safety concerns)
- Need to stop config NOW
- Don't need to reverse actions, just stop further application

**Advantages**:
- Faster than Type 1 (5-10 minutes)
- Prevents additional applications
- Stops propagation to new nodes

**Disadvantages**:
- Does NOT reverse actions already applied
- Nodes keep current state
- Less complete than full rollback

**How to execute**:
```bash
meshx-admin rollback revoke \
  --config-id [CONFIG_ID] \
  --rationale "[EMERGENCY REASON]" \
  --sign-key [KEY_PATH]
```

**Timeline**: 5-10 minutes (distribution only)

### Type 3: Natural Expiration (Non-Action)

**What it does**: Let config expire on its own

**When to use**:
- Crisis resolved, config no longer needed
- Near expiration anyway (<1h remaining)
- No active problems

**Advantages**:
- No overhead
- No risk of rollback issues
- Automatic

**Disadvantages**:
- No control over exact timing
- Nodes keep config until expiration

**How to execute**:
- Monitor until expiration
- Verify nodes return to baseline after expiration

**Timeline**: Wait for expiration timestamp

---

## Rollback Execution Procedures

### Procedure 1: Full Rollback Execution

#### Step 1: Confirm Rollback Decision

**Checklist before rollback**:
- [ ] Rollback trigger clearly identified
- [ ] Metrics confirm need for rollback
- [ ] Rationale documented
- [ ] Original config ID recorded

#### Step 2: Identify Inverse Actions

**For each action in original config, determine inverse**:

| Original Action | Inverse Action | Notes |
|-----------------|----------------|-------|
| `enable_dtn` | `disable_dtn` | Disables store-and-forward |
| `disable_dtn` | `enable_dtn` | Re-enables if was disabled |
| `adjust_chunk_size:X` | `adjust_chunk_size:Y` | Return to previous value (default: 16) |
| `set_behavior_profile:X` | `set_behavior_profile:baseline` | Return to baseline |
| `adjust_backoff_profile:X` | `adjust_backoff_profile:normal` | Return to normal |
| `adjust_exit_preference_weights` | `adjust_exit_preference_weights` | Return to previous weights |
| `adjust_probe_budget:X` | `adjust_probe_budget:Y` | Return to previous value (default: 10) |
| `adjust_bandwidth_cap:X` | `adjust_bandwidth_cap:Y` | Return to previous value (platform-default) |

**Example**:
```
Original config actions:
  1. enable_dtn
  2. adjust_chunk_size:8
  3. set_behavior_profile:stealth

Inverse actions for rollback:
  1. disable_dtn
  2. adjust_chunk_size:16  (default)
  3. set_behavior_profile:baseline
```

#### Step 3: Issue Rollback Config

```bash
meshx-admin rollback issue \
  --original-config config-XXXXXXXXXX \
  --targets role:client,region:IR \
  --rationale "Config causing [SPECIFIC PROBLEM]. Metrics: [SPECIFIC METRICS]. Rollback trigger: [SPECIFIC TRIGGER]. Returning to baseline to [DESIRED OUTCOME]." \
  --sign-key ~/.meshx/operator.key \
  --duration 1h
```

**Critical fields**:
- `--original-config`: Must match exactly
- `--targets`: Should match original (same scope)
- `--rationale`: Must explain WHY rolling back
- `--duration`: 1h typical (time for rollback to propagate)

#### Step 4: Distribute Rollback Config

```bash
# Priority distribution (faster than normal gossip)
meshx-control-plane push-config [ROLLBACK_CONFIG_ID].json --priority high

# Verify distribution started
meshx-admin config status --config-id [ROLLBACK_CONFIG_ID]
```

#### Step 5: Monitor Rollback Progress

```bash
# Check every 2 minutes
watch -n 120 meshx-admin rollback verify \
  --rollback-config [ROLLBACK_CONFIG_ID] \
  --original-config [ORIGINAL_CONFIG_ID]
```

**Expected timeline**:
- 2-5 min: First nodes apply rollback
- 10-15 min: 50% applied
- 20-30 min: 90% applied

**Monitor for**:
- Application rate climbing
- Original config being removed
- Metrics returning to baseline

#### Step 6: Verify Rollback Completion

```bash
meshx-admin rollback verify \
  --rollback-config [ROLLBACK_CONFIG_ID] \
  --original-config [ORIGINAL_CONFIG_ID]

# Expected output:
Rollback Status: COMPLETE
  Rollback applied: 40/42 (95%)
  Original config removed: 40/42 (95%)
  Nodes returned to baseline: 40/42 (95%)
```

**Success indicators**:
- ✅ Application rate >90%
- ✅ Original config removed
- ✅ Metrics returned to baseline
- ✅ No new issues introduced

#### Step 7: Post-Rollback Verification

```bash
# Check individual nodes
meshx-admin node inspect --node-id [NODE_ID] --show-active-configs

# Verify original config is NOT in active configs list
# Verify rollback actions applied

# Check metrics
meshx-admin node list --region [REGION] --role [ROLE]

# Verify metrics returned to baseline
```

**Verification checklist**:
- [ ] Original config removed from all nodes
- [ ] Inverse actions applied successfully
- [ ] Metrics returned to expected baseline
- [ ] No resource pressure
- [ ] No new errors introduced

#### Step 8: Document Rollback

Create incident log entry (see INCIDENT_POSTMORTEM_TEMPLATE.md):
- Why rollback was needed
- What rollback actions were taken
- Timeline of rollback execution
- Post-rollback metrics
- Lessons learned

---

### Procedure 2: Emergency Revocation

**Use only when**:
- Immediate action required (node crashes, safety concerns)
- No time for full rollback
- Need to stop config propagation NOW

#### Step 1: Confirm Emergency

**Checklist**:
- [ ] Emergency condition confirmed (crashes, safety, etc.)
- [ ] Full rollback too slow
- [ ] Understand revoke does NOT reverse actions

#### Step 2: Issue Revoke Directive

```bash
meshx-admin rollback revoke \
  --config-id config-XXXXXXXXXX \
  --rationale "EMERGENCY: [SPECIFIC PROBLEM]. Immediate revocation required to [PREVENT HARM]. Full rollback to follow if needed." \
  --sign-key ~/.meshx/operator.key
```

**Note**: Rationale should clearly state this is emergency revocation

#### Step 3: Verify Revocation

```bash
# Check immediately
meshx-admin config status --config-id config-XXXXXXXXXX

# Expected output:
Config: config-XXXXXXXXXX
Status: REVOKED
  Revoked at: YYYY-MM-DD HH:MM UTC
  Revocation reason: [RATIONALE]
  Further applications: BLOCKED
  Existing applications: REMAIN ACTIVE (not reversed)
```

#### Step 4: Decide on Follow-up

**After revocation, decide**:

**Option A**: Issue full rollback (if need to reverse actions)
```bash
# Follow with Type 1 rollback
meshx-admin rollback issue ...
```

**Option B**: Monitor and let expire (if revocation sufficient)
```bash
# Monitor nodes, let existing applications expire naturally
```

**Option C**: Extend revocation (if need more time to decide)
```bash
# Issue new revoke config with longer duration
```

---

## Common Rollback Scenarios

### Scenario A: DTN Queue Growth

**Symptoms**:
- DTN queue depth >1000 messages
- Queue growing continuously
- Memory usage climbing

**Diagnosis**:
- DTN effective but queue management issue
- Sustained blocking prevents queue drain
- Need to disable DTN to clear queue

**Rollback Action**:
```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME_AS_ORIGINAL] \
  --rationale "DTN queue depth reached 1245 messages with continued growth (+800 in 4h). Memory usage 78% and climbing. DTN effective for intermittent blocking but causing queue buildup under sustained blocking. Disabling DTN to clear queue, will investigate alternative mitigations for sustained blocking scenarios." \
  --sign-key operator.key
```

**Expected Outcome**:
- DTN disabled
- Queue cleared
- Memory usage drops
- Connection success returns to baseline (blocking still active)

**Next Steps**:
- Investigate alternative mitigations (chunk size only, different profile)
- Consider implementing DTN queue size cap in code
- Update runbook for sustained blocking scenarios

### Scenario B: Chunk Size Too Aggressive

**Symptoms**:
- Connection success decreased after config
- Increased fragmentation errors
- Performance worse than baseline

**Diagnosis**:
- Chunk size too small (e.g., 4KB)
- Overhead from fragmentation exceeds benefit
- Need to increase chunk size

**Rollback Action**:
```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME_AS_ORIGINAL] \
  --rationale "Chunk size of 4KB causing excessive fragmentation overhead. Connection success decreased from 45% to 32% after config applied. Fragmentation errors increased 3x. Rolling back to default 16KB chunk size, will test 8KB as alternative." \
  --sign-key operator.key
```

**Alternative**: Instead of full rollback, issue new config with adjusted chunk size:
```bash
meshx-admin config issue \
  --from-testplan [PLAN_ID] \
  --targets [SAME] \
  --actions adjust_chunk_size:8 \
  --duration 12h \
  --rationale "Adjusting chunk size from 4KB to 8KB after observing fragmentation overhead. Less aggressive than previous config, may balance reassembly evasion with fragmentation cost." \
  --sign-key operator.key
```

### Scenario C: Wrong Targets Selected

**Symptoms**:
- Config applied to wrong nodes
- Nodes not experiencing blocking got config
- Wasted resources on unaffected nodes

**Diagnosis**:
- Operator error (wrong region, wrong role)
- Need to revoke from wrong targets
- Re-issue to correct targets

**Rollback Action**:
```bash
# Step 1: Revoke from wrong targets
meshx-admin rollback revoke \
  --config-id [CONFIG_ID] \
  --rationale "Operational error: Config issued to region:US instead of intended region:IR. Revoking from incorrect targets." \
  --sign-key operator.key

# Step 2: Issue correct config
meshx-admin config issue \
  --from-testplan [SAME_PLAN] \
  --targets role:client,region:IR \
  --actions [SAME_ACTIONS] \
  --duration [SAME_DURATION] \
  --rationale "Re-issuing config with correct targets (region:IR) after operational error." \
  --sign-key operator.key
```

### Scenario D: Config Effective but Crisis Resolved

**Symptoms**:
- Config working well (success rate improved)
- But blocking has ended naturally
- Baseline performance restored without config

**Diagnosis**:
- Censorship event temporary
- Config no longer needed
- Can return to baseline

**Rollback Decision**:
- If config expires soon (<2h): Let expire naturally
- If config has many hours remaining: Issue rollback

**Rollback Action** (if needed):
```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME] \
  --rationale "Crisis resolved: Blocking ended at [TIME]. Baseline metrics restored. Config no longer needed. Returning nodes to baseline to reduce overhead." \
  --sign-key operator.key
```

### Scenario E: Platform Limit Violations

**Symptoms**:
- Multiple nodes rejecting config
- Rejection reason: "Platform limit exceeded"
- Config application rate <50%

**Diagnosis**:
- Config requests more than platform allows
- Mobile vs desktop platform limits
- Need to adjust config for platform constraints

**Rollback Action**:
```bash
# Step 1: Revoke problematic config
meshx-admin rollback revoke \
  --config-id [CONFIG_ID] \
  --rationale "High rejection rate (50%) due to platform limit violations. Config requested 10 Mbps on mobile platform (limit: 5 Mbps). Revoking and will re-issue with platform-aware limits." \
  --sign-key operator.key

# Step 2: Issue corrected config
meshx-admin config issue \
  --from-testplan [SAME_PLAN] \
  --targets role:client,region:IR \
  --actions adjust_bandwidth_cap:3 \  # Well within mobile limit
  --duration [SAME] \
  --rationale "Re-issuing with platform-aware bandwidth cap (3 Mbps, within mobile 5 Mbps limit)." \
  --sign-key operator.key
```

---

## Recovery Procedures

### Recovery from Operator Error

**Types of operator errors**:
1. Wrong targets selected
2. Wrong actions selected
3. Wrong duration specified
4. Typo in action parameters
5. Forgot to specify rationale

**General recovery procedure**:
1. Revoke erroneous config immediately
2. Document the error
3. Issue corrected config
4. Update runbook to prevent recurrence

**Example**:
```bash
# Revoke
meshx-admin rollback revoke \
  --config-id [CONFIG_ID] \
  --rationale "Operator error: [DESCRIBE ERROR]. Revoking immediately." \
  --sign-key operator.key

# Re-issue correctly
meshx-admin config issue \
  --from-testplan [PLAN_ID] \
  --targets [CORRECT_TARGETS] \
  --actions [CORRECT_ACTIONS] \
  --duration [CORRECT_DURATION] \
  --rationale "Corrected config after operator error. [CORRECT RATIONALE]." \
  --sign-key operator.key
```

**Prevent recurrence**:
- Use peer review for HIGH/CRITICAL configs
- Double-check targets before issuing
- Use CLI tab completion
- Keep config templates

### Recovery from Signature Verification Failure

**Symptoms**:
- Nodes rejecting config
- Rejection reason: "Invalid signature"
- Application rate near 0%

**Diagnosis**:
- Wrong operator key used
- Key mismatch
- Signature verification failing

**Recovery procedure**:
```bash
# Step 1: Verify key is correct
ls -la ~/.meshx/operator.key
# Check key fingerprint

# Step 2: Re-issue with correct key
meshx-admin config issue \
  --from-testplan [PLAN_ID] \
  --targets [SAME] \
  --actions [SAME] \
  --duration [SAME] \
  --rationale "[SAME RATIONALE]" \
  --sign-key ~/.meshx/operator-CORRECT.key  # Correct key

# Step 3: Verify new config accepted
meshx-admin config status --config-id [NEW_CONFIG_ID]
# Should see application rate climbing
```

### Recovery from Control Plane Outage

**Symptoms**:
- Cannot distribute configs
- Cannot collect reports
- Control plane unreachable

**Recovery procedure**:

**Option 1**: Wait for control plane recovery (if brief outage expected)
```bash
# Monitor control plane
while ! curl -s https://control-plane.meshx.io/health; do
  echo "Control plane still down, waiting..."
  sleep 60
done

# When recovered, distribute configs
meshx-control-plane push-config [CONFIG_ID].json
```

**Option 2**: Direct node delivery (if prolonged outage)
```bash
# Identify critical nodes
critical_nodes=(node-1 node-2 node-3)

# Deliver config directly to each
for node in "${critical_nodes[@]}"; do
  meshx-node deliver-config --node-id $node [CONFIG_ID].json
done
```

**Option 3**: Use backup control plane (if available)
```bash
# Switch to backup
export MESHX_CONTROL_PLANE=https://backup-cp.meshx.io

# Distribute via backup
meshx-control-plane push-config [CONFIG_ID].json
```

---

## Rollback Failure Handling

### What if Rollback Fails?

**If rollback config fails to apply**:

#### Diagnosis Step 1: Check Application Status
```bash
meshx-admin config status --config-id [ROLLBACK_CONFIG_ID]
```

**Possible issues**:
- Low application rate (<50%)
- High rejection rate
- Nodes unreachable

#### Diagnosis Step 2: Check Rejections
```bash
meshx-admin config status --config-id [ROLLBACK_CONFIG_ID] --show-rejections
```

**Common rejection reasons**:
- "Config expired": Rollback took too long, config expired before application
- "Invalid signature": Signature verification failed
- "Unknown action": Inverse action not recognized (shouldn't happen)

#### Recovery Options:

**Option A**: Re-issue rollback with longer duration
```bash
meshx-admin rollback issue \
  --original-config [ORIGINAL_CONFIG_ID] \
  --targets [SAME] \
  --rationale "Re-issuing rollback after first attempt expired. [ORIGINAL RATIONALE]" \
  --sign-key operator.key \
  --duration 2h  # Longer duration
```

**Option B**: Issue revoke + new corrective config
```bash
# Revoke original
meshx-admin rollback revoke \
  --config-id [ORIGINAL_CONFIG_ID] \
  --rationale "Rollback failed, issuing revoke to stop propagation." \
  --sign-key operator.key

# Issue corrective config
meshx-admin config issue \
  --from-testplan [PLAN_ID] \
  --targets [SAME] \
  --actions [CORRECTIVE_ACTIONS] \
  --duration 12h \
  --rationale "Corrective config after rollback failure. [RATIONALE]" \
  --sign-key operator.key
```

**Option C**: Manual node intervention (last resort)
```bash
# SSH to individual nodes and manually revert
ssh node-admin@node-client-ir-001
sudo systemctl restart meshx-node  # Restart with default config
```

---

## Monitoring After Rollback

### Post-Rollback Monitoring Checklist

**Immediate (0-30 min after rollback)**:
- [ ] Rollback application rate >90%
- [ ] Original config removed from nodes
- [ ] Metrics returning to baseline
- [ ] No new errors introduced

**Short-term (30 min - 2 hours)**:
- [ ] Metrics stabilized at baseline
- [ ] Resource usage normal
- [ ] No queue buildup
- [ ] No unexpected behavior

**Medium-term (2-24 hours)**:
- [ ] Crisis situation assessment (is blocking still active?)
- [ ] Need for alternative mitigations
- [ ] Incident postmortem started
- [ ] Lessons learned documented

### Metrics to Monitor

```bash
# Every 15 minutes for first hour
watch -n 900 meshx-admin node list --region [REGION] --role [ROLE]

# Check:
# - Connection success rate (back to baseline?)
# - Memory usage (back to normal?)
# - Error patterns (new errors?)
# - Active configs (rollback config present, original removed?)
```

---

## Rollback Best Practices

### Do's

✅ **DO** define rollback triggers in original config rationale
✅ **DO** monitor closely after config applied
✅ **DO** execute rollback immediately when trigger met
✅ **DO** document rollback rationale thoroughly
✅ **DO** verify rollback completion
✅ **DO** conduct post-rollback postmortem

### Don'ts

❌ **DON'T** wait to "see if it stabilizes" when rollback trigger met
❌ **DON'T** skip rollback because "it's too much work"
❌ **DON'T** forget to verify rollback completion
❌ **DON'T** issue new config before rollback completes
❌ **DON'T** blame yourself - rollbacks are part of operations

---

## Rollback Templates

### Template 1: Resource Pressure Rollback

```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME] \
  --rationale "Resource pressure detected: [METRIC] reached [VALUE] (trigger: [THRESHOLD]). [SPECIFIC BEHAVIOR] causing [SPECIFIC PROBLEM]. Rolling back to baseline to prevent [HARM]. Will investigate alternative approach." \
  --sign-key operator.key
```

### Template 2: Ineffective Config Rollback

```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME] \
  --rationale "Config ineffective after [TIME] observation. Success rate [BEFORE]% → [AFTER]% (expected: +30%). Insufficient improvement to justify config overhead. Rolling back to baseline, will re-evaluate with different actions." \
  --sign-key operator.key
```

### Template 3: Crisis Resolved Rollback

```bash
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [SAME] \
  --rationale "Crisis resolved at [TIME]. Blocking ended, baseline metrics restored naturally. Config no longer needed. Returning to baseline to reduce unnecessary overhead." \
  --sign-key operator.key
```

---

## Emergency Contacts

**If rollback fails and you need help**:

1. **Escalate to senior operator**: [Contact]
2. **Technical lead**: [Contact]
3. **On-call engineer**: [Contact]
4. **Emergency hotline**: [Contact]

**Have ready**:
- Original config ID
- Rollback config ID (if issued)
- Current metrics (screenshots)
- Error messages
- Timeline of actions taken

---

## Appendix: Rollback Command Reference

```bash
# Full rollback (Type 1)
meshx-admin rollback issue \
  --original-config [CONFIG_ID] \
  --targets [TARGETS] \
  --rationale "[RATIONALE]" \
  --sign-key [KEY] \
  --duration [DURATION]

# Emergency revocation (Type 2)
meshx-admin rollback revoke \
  --config-id [CONFIG_ID] \
  --rationale "[RATIONALE]" \
  --sign-key [KEY]

# Verify rollback
meshx-admin rollback verify \
  --rollback-config [ROLLBACK_CONFIG_ID] \
  --original-config [ORIGINAL_CONFIG_ID]

# Check config status
meshx-admin config status --config-id [CONFIG_ID]

# Inspect node
meshx-admin node inspect --node-id [NODE_ID] --show-active-configs

# List nodes with active configs
meshx-admin node list --region [REGION] --with-active-configs
```

---

**END OF ROLLBACK PROCEDURES**

**Remember**: Rollback is not failure - it's responsible operation. When in doubt, roll back and reassess.
