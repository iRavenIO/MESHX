# Incident Postmortem Template

**Copy this template for every crisis incident, even if "successful"**

---

## Incident Metadata

**Incident ID**: `INC-YYYYMMDD-NNN` (e.g., INC-20260127-001)
**Date/Time**: YYYY-MM-DD HH:MM UTC (when incident began)
**Duration**: X hours Y minutes (from detection to resolution)
**Severity**: [CRITICAL / HIGH / MEDIUM / LOW]
**Region(s) Affected**: [e.g., IR, CN, RU, etc.]
**Operator(s)**: [Operator IDs]
**Status**: [RESOLVED / ONGOING / MONITORING]

---

## Executive Summary

**In 2-3 sentences, describe what happened, what was done, and what the outcome was.**

Example:
> Critical HTTPS blocking detected in Iran region affecting 81% of client nodes. Curtain-style DPI deployment confirmed via TestPlan evidence. Mitigated via DTN enablement and traffic obfuscation, improving connection success from 12% to 68%. Config active for 24h with no adverse effects.

---

## Timeline

**Use UTC timestamps. Include all significant events.**

| Time (UTC) | Event | Action Taken | Result |
|------------|-------|--------------|--------|
| HH:MM | Initial symptoms observed | [What you observed] | [Metrics] |
| HH:MM | Monitoring alert triggered | [Alert details] | - |
| HH:MM | TestPlan issued | `plan-XXXXXXXX` | Distributed to N nodes |
| HH:MM | Reports collected | [N/M reports] | [Summary stats] |
| HH:MM | Analysis completed | [Severity determined] | [Decision rationale] |
| HH:MM | AppliedConfig issued | `config-XXXXXXXX` | Distributed to N nodes |
| HH:MM | Config applied | [N/M nodes applied] | [Application rate] |
| HH:MM | Effectiveness observed | [Metrics improved] | [Success indicators] |
| HH:MM | [Any issues occurred] | [Response] | [Outcome] |
| HH:MM | Incident resolved | [Final state] | [Final metrics] |

**Total incident duration**: X hours Y minutes

---

## Initial Symptoms

**What was observed that triggered the response?**

- [ ] Monitoring alerts
- [ ] User reports (how many?)
- [ ] Partner organization alerts
- [ ] Automated detection
- [ ] Other: _______________

**Metrics at incident start**:
- Connection success rate: ____%
- Affected nodes: ____/_____ (___%)
- Affected regions: _______________
- Error patterns: _______________

**How was the incident detected?**
- Time to detection: _____ minutes (from symptom start to operator awareness)
- Detection method: _______________

---

## Evidence Collection (Phase 1-2)

### TestPlan Details

**TestPlan ID**: `plan-XXXXXXXX`
**Issued**: YYYY-MM-DD HH:MM UTC
**Targets**: [role:X, region:Y]
**Tests**: [TEST_A, TEST_B, TEST_C]
**Duration**: Xh
**Rationale**: [Brief rationale]

### Report Collection

**Reports collected**: N/M (___%)
**Collection time**: ___ minutes
**Signature verification**: [All valid / N invalid]

### Test Results Summary

Copy key metrics from `meshx-admin reports aggregate`:

**TEST_[NAME]**:
- Success rate: ____%
- Failure rate: ____%
- Key findings: _______________

**Severity determination**:
- [ ] CRITICAL (>80% failure, confirmed censorship technique)
- [ ] HIGH (50-80% failure, likely censorship)
- [ ] MEDIUM (20-50% failure, possible censorship)
- [ ] LOW (<20% failure, monitoring only)

---

## Root Cause Analysis

### Blocking Mechanism Identified

- [ ] Curtain-style DPI
- [ ] DNS interference/poisoning
- [ ] IP-based blocking
- [ ] Protocol fingerprinting
- [ ] Traffic shaping/throttling
- [ ] Exit node issue (not censorship)
- [ ] Unknown/unclear
- [ ] Other: _______________

**Technical details**:
- Blocking method: _______________
- Affected protocols: _______________
- Affected regions: _______________
- Blocking consistency: [Consistent across all nodes / Intermittent / Regional variation]

### Confidence Level

**How confident are we in the root cause identification?**

- [ ] HIGH (90%+): Blocking mechanism confirmed by multiple test types
- [ ] MEDIUM (70-89%): Likely mechanism based on evidence
- [ ] LOW (<70%): Uncertain, need more investigation

**Supporting evidence**:
1. _______________
2. _______________
3. _______________

---

## Response Actions (Phase 3-5)

### AppliedConfig Details

**Config ID**: `config-XXXXXXXX`
**Issued**: YYYY-MM-DD HH:MM UTC
**Derived from**: `plan-XXXXXXXX` (provenance)
**Targets**: [role:X, region:Y]
**Duration**: Xh
**Actions**: [action_1, action_2, action_3]

**Rationale** (abbreviated, full rationale in config JSON):
_______________

### Application Success

**Application rate**: N/M (___%)
**Time to 90% applied**: ___ minutes
**Rejections**: N/M (___%)
**Rejection reasons**: _______________

### Effectiveness

**Metrics before config**:
- Connection success: ____%
- Avg RTT: ___ms
- Error rate: ____%

**Metrics after config** (30 min):
- Connection success: ____%
- Avg RTT: ___ms
- Error rate: ____%

**Improvement**:
- Success rate: +___% (from ___% to ___%)
- RTT: -___ms (from ___ms to ___ms)

**Assessment**:
- [ ] Highly effective (>50% improvement)
- [ ] Moderately effective (20-50% improvement)
- [ ] Minimally effective (10-20% improvement)
- [ ] Ineffective (<10% improvement)
- [ ] Counterproductive (metrics worsened)

---

## Issues Encountered

**Did anything go wrong during the response? (It's OK if yes!)**

### Issue 1: [Issue Name]

**What happened**: _______________

**When detected**: YYYY-MM-DD HH:MM UTC

**Impact**: _______________

**Response**: _______________

**Outcome**: _______________

**Lessons learned**: _______________

### Issue 2: [Issue Name]

[Repeat as needed]

---

## Rollback (if applicable)

**Was rollback required?**
- [ ] No rollback needed
- [ ] Rollback executed
- [ ] Config expired naturally

**If rollback executed**:

**Rollback Config ID**: `rollback-config-XXXXXXXX`
**Issued**: YYYY-MM-DD HH:MM UTC
**Reason**: _______________

**Rollback triggers met**:
- [ ] Queue depth >___ (actual: ___)
- [ ] Memory usage >___% (actual: ___%)
- [ ] No improvement after ___ minutes
- [ ] Metrics worsened (detail: _______________)
- [ ] Operational error
- [ ] Other: _______________

**Rollback effectiveness**:
- Application rate: N/M (___%)
- Time to complete: ___ minutes
- Post-rollback metrics: _______________

---

## Metrics and KPIs

### Response Time Metrics

| Metric | Target | Actual | Status |
|--------|--------|--------|--------|
| Time to detection | <10 min | ___ min | [✓ / ✗] |
| Time to TestPlan issue | <15 min | ___ min | [✓ / ✗] |
| Time to report collection | <30 min | ___ min | [✓ / ✗] |
| Time to AppliedConfig issue | <60 min | ___ min | [✓ / ✗] |
| Time to config applied (90%) | <30 min | ___ min | [✓ / ✗] |
| Time to effectiveness observed | <60 min | ___ min | [✓ / ✗] |
| **Total response time** | <2 hours | ___ hours | [✓ / ✗] |

### Effectiveness Metrics

| Metric | Before | After | Improvement | Target |
|--------|--------|-------|-------------|--------|
| Connection success | ___% | ___% | +___% | +30% |
| Avg RTT | ___ms | ___ms | -___ms | -50% |
| Affected nodes | N/M | N/M | -N | -50% |

### Operational Metrics

- TestPlan report collection rate: ___% (target: >80%)
- AppliedConfig application rate: ___% (target: >90%)
- Config rejection rate: ___% (target: <5%)
- Rollback required: [Yes / No] (target: <20% of incidents)

---

## What Went Well

**List 3-5 things that worked well during this incident.**

1. _______________
2. _______________
3. _______________
4. _______________
5. _______________

**Why did these work well?**
- _______________

---

## What Could Be Improved

**List 3-5 things that could have been better.**

1. _______________
2. _______________
3. _______________
4. _______________
5. _______________

**What prevented these from being better?**
- _______________

---

## Lessons Learned

### Technical Lessons

**About the blocking mechanism**:
- _______________

**About the mitigations**:
- _______________

**About the tools/CLI**:
- _______________

### Process Lessons

**About detection**:
- _______________

**About decision-making**:
- _______________

**About communication**:
- _______________

### Operational Lessons

**About monitoring**:
- _______________

**About documentation**:
- _______________

**About rollback**:
- _______________

---

## Action Items

**What specific actions will be taken as a result of this incident?**

| Action Item | Owner | Priority | Due Date | Status |
|-------------|-------|----------|----------|--------|
| [Specific action] | [Name] | [P0/P1/P2] | YYYY-MM-DD | [TODO/DONE] |
| [Specific action] | [Name] | [P0/P1/P2] | YYYY-MM-DD | [TODO/DONE] |
| [Specific action] | [Name] | [P0/P1/P2] | YYYY-MM-DD | [TODO/DONE] |

**Example action items**:
- Update runbook with new blocking pattern
- Implement DTN queue size cap
- Add new test to catalog for this blocking technique
- Improve monitoring alert for this symptom pattern
- Train additional operators on this scenario

---

## Recommendations

### Short-term (next 7 days)

1. _______________
2. _______________
3. _______________

### Medium-term (next 30 days)

1. _______________
2. _______________
3. _______________

### Long-term (next 90 days)

1. _______________
2. _______________
3. _______________

---

## Legal and Compliance Review

**Was legal review conducted?**
- [ ] Yes (reviewer: _______________)
- [ ] No (reason: _______________)
- [ ] Not required

**Legal considerations**:
- All actions within legal bounds: [Yes / No / Unclear]
- Export control compliance: [Yes / No / N/A]
- User privacy maintained: [Yes / No]
- Documentation adequate for legal purposes: [Yes / No]

**Compliance issues** (if any):
_______________

---

## User Impact

**How many users were affected?**
- Estimated affected users: _______________
- Duration of impact: ___ hours
- Severity of impact: [Blocked / Degraded / Inconvenienced]

**User communications** (if any):
- Status page updated: [Yes / No]
- Users notified: [Yes / No]
- Transparency report updated: [Yes / No]

---

## Cost and Resources

**Operator time**:
- Total operator hours: ___
- Number of operators involved: ___
- After-hours response: [Yes / No]

**Infrastructure costs**:
- DTN storage used: ___ MB
- Bandwidth consumed: ___ GB
- Computational overhead: ___

**Estimated user cost** (if applicable):
- Data usage: ___ MB per user
- Battery impact: [Minimal / Moderate / High]

---

## Follow-up Plan

**Monitoring plan**:
- Monitor for next ___ hours/days
- Check metrics every ___ hours
- Re-evaluate config before expiration: [Yes / No]

**Config disposition**:
- [ ] Let expire naturally (YYYY-MM-DD HH:MM UTC)
- [ ] Extend if blocking persists
- [ ] Roll back early if situation resolves
- [ ] Already rolled back

**Next review**: YYYY-MM-DD HH:MM UTC

---

## Artifacts

**List all artifacts from this incident (for audit purposes)**

- [ ] TestPlan JSON: `plan-XXXXXXXX.json`
- [ ] Report aggregation: `reports/plan-XXXXXXXX/aggregate.json`
- [ ] AppliedConfig JSON: `config-XXXXXXXX.json`
- [ ] Rollback config JSON (if applicable): `rollback-config-XXXXXXXX.json`
- [ ] Incident log: `incident-log-YYYYMMDD.md`
- [ ] Monitoring screenshots: `screenshots/YYYYMMDD/`
- [ ] Communication logs: `comms/YYYYMMDD/`

**Artifact location**: _______________

**Retention period**: [90 days / 1 year / Indefinite]

---

## Postmortem Review

**Postmortem meeting held**: YYYY-MM-DD
**Attendees**: _______________
**Key discussion points**: _______________

**Approval**:
- [ ] Reviewed by operator team
- [ ] Reviewed by technical lead
- [ ] Reviewed by legal (if required)
- [ ] Published (anonymized) for community learning

**Approver**: _______________ (Date: YYYY-MM-DD)

---

## Additional Notes

**Any additional context, observations, or information that doesn't fit elsewhere:**

_______________

---

**END OF POSTMORTEM**

**Archive this postmortem with all artifacts for future reference.**

**Remember**: The goal of postmortems is learning, not blame. Be honest about what went wrong so we can improve.
