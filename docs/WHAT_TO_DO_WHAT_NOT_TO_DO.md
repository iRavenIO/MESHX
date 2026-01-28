# What To Do / What NOT To Do: Crisis Operations

**Version**: 1.0.0-phase7
**Last Updated**: 2026-01-27
**Classification**: LEGAL AND ETHICAL BOUNDARIES

---

## Purpose

This document establishes clear red lines for MESHX crisis operations. It protects operators, users, and the project by defining what is **ALWAYS ALLOWED**, what is **NEVER ALLOWED**, and what requires special consideration.

**Read this document before your first crisis response.**

---

## Guiding Principles

### 1. Defense, Not Offense
MESHX is a **defensive** tool against censorship. It is **not** an offensive tool for attacking networks or systems.

### 2. Human Rights Focus
All crisis operations must serve the purpose of enabling access to information and communication for people under censorship.

### 3. Proportionality
Responses must be proportional to the censorship observed. Do not escalate beyond what is necessary.

### 4. Transparency
All actions are logged, signed, and auditable. There are no secret capabilities.

### 5. Reversibility
All configurations are time-bounded and reversible. We can always go back to baseline.

---

## ALWAYS ALLOWED

### ✅ Observation (TestPlans)

**YOU MAY**:
- Issue TestPlans to diagnose censorship
- Collect network quality metrics
- Test exit node reachability
- Detect censorship techniques (DPI, DNS poisoning, etc.)
- Measure latency and throughput
- Verify node health and status

**EXAMPLE**:
```bash
✅ meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 12h \
  --rationale "Investigating reported HTTPS blocking"
```

### ✅ Evidence Collection

**YOU MAY**:
- Collect encrypted reports from nodes
- Verify report signatures
- Aggregate results for analysis
- Store reports for documentation
- Share anonymized statistics with researchers

**EXAMPLE**:
```bash
✅ meshx-admin reports collect --plan-id plan-001
✅ meshx-admin reports verify --plan-id plan-001
✅ meshx-admin reports aggregate --plan-id plan-001
```

### ✅ Defensive Mitigations

**YOU MAY**:
- Enable DTN for survivability under intermittent blocking
- Adjust chunk sizes to avoid reassembly attacks
- Change behavior profiles to reduce fingerprinting
- Adjust exit preferences to route around overloaded nodes
- Modify backoff profiles for better retry behavior
- Adjust probe budgets for faster failover
- Adjust bandwidth caps (within platform limits)

**EXAMPLE**:
```bash
✅ meshx-admin config issue \
  --from-testplan plan-001 \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8 \
  --duration 24h \
  --rationale "88% HTTPS blocking detected, enabling DTN"
```

### ✅ Rollback and Revocation

**YOU MAY**:
- Roll back configurations that cause problems
- Revoke configurations when crisis ends
- Let configurations expire naturally
- Return nodes to baseline behavior

**EXAMPLE**:
```bash
✅ meshx-admin rollback issue \
  --original-config config-001 \
  --rationale "Queue depth exceeded safe limits"
```

### ✅ Documentation and Learning

**YOU MAY**:
- Document incidents for learning
- Share lessons with other operators
- Update runbooks based on experience
- Publish anonymized statistics
- Collaborate with research community

---

## NEVER ALLOWED

### ❌ Offensive Operations

**YOU MAY NOT**:
- Attack censorship infrastructure
- Launch denial-of-service attacks
- Exploit vulnerabilities in government systems
- Attempt to compromise censors' systems
- Interfere with non-censorship systems

**WHY**: Offensive operations are illegal, unethical, and counterproductive. They put operators, users, and the project at legal risk.

**EXAMPLE**:
```bash
❌ DO NOT create configs that attack censor infrastructure
❌ DO NOT use MESHX to amplify traffic for DoS
❌ DO NOT exploit vulnerabilities discovered during testing
```

### ❌ Unlimited or Unbounded Operations

**YOU MAY NOT**:
- Issue configs with no expiration time
- Create configs targeting "all nodes" without specific criteria
- Deploy configs without provenance (no `--from-testplan`)
- Skip rationale documentation
- Create unsigned configs

**WHY**: Unbounded operations bypass safety guarantees and make rollback impossible.

**EXAMPLE**:
```bash
❌ meshx-admin config issue --duration forever  # REJECTED
❌ meshx-admin config issue --targets all       # REJECTED
❌ meshx-admin config issue (no --rationale)    # REJECTED
```

### ❌ Privacy Violations

**YOU MAY NOT**:
- Log user content or traffic
- Collect personally identifiable information
- Share user data with third parties
- Deanonymize users
- Track individual user behavior

**WHY**: Privacy is a core principle. Users trust us not to surveil them.

**EXAMPLE**:
```bash
❌ DO NOT add tests that log user URLs
❌ DO NOT collect user destination addresses
❌ DO NOT correlate traffic across multiple users
```

### ❌ Override Platform Limits

**YOU MAY NOT**:
- Bypass platform hard limits (mobile 5 Mbps, desktop 100 Mbps)
- Request more resources than platform allows
- Disable safety caps
- Circumvent rate limits

**WHY**: Platform limits protect users from battery drain, data overage charges, and device damage.

**EXAMPLE**:
```bash
❌ adjust_bandwidth_cap:1000  # Exceeds mobile platform limit
❌ disable_safety_caps         # Not in allowlist
```

### ❌ Secret or Hidden Actions

**YOU MAY NOT**:
- Deploy configs without operator signature
- Use actions not in the allowlist
- Hide actions from audit logs
- Create backdoor capabilities
- Implement features that bypass explainability

**WHY**: Transparency and auditability are core guarantees. No secret powers.

**EXAMPLE**:
```bash
❌ --action secret_escalation  # Not in allowlist, REJECTED
❌ --action bypass_audit       # Not in allowlist, REJECTED
```

### ❌ Autonomous Escalation

**YOU MAY NOT**:
- Create configs that automatically issue new configs
- Implement self-amplifying behaviors
- Deploy AI/ML that makes operational decisions
- Enable nodes to issue configs autonomously
- Create feedback loops that bypass human control

**WHY**: Human authority is required for all crisis decisions. No automation.

**EXAMPLE**:
```bash
❌ DO NOT create a config that triggers more configs
❌ DO NOT implement auto-escalation based on metrics
❌ DO NOT deploy ML models that make config decisions
```

---

## REQUIRES CAREFUL CONSIDERATION

### ⚠️ Long-Duration Configs

**GUIDELINE**: Configs >24h require extra scrutiny

**CONSIDERATIONS**:
- Why is long duration necessary?
- What is the rollback plan if situation changes?
- Who will monitor throughout the duration?
- Is there a crisis that justifies multi-day enforcement?

**EXAMPLE**:
```bash
⚠️ meshx-admin config issue --duration 48h ...
# ✅ OK if: Sustained crisis, documented monitoring plan
# ❌ NOT OK if: "Just in case" or "easier than reissuing"
```

### ⚠️ Broad Targeting

**GUIDELINE**: Targeting >100 nodes requires extra scrutiny

**CONSIDERATIONS**:
- Is the crisis truly affecting this many nodes?
- Have you validated the problem is widespread?
- Is there a more targeted approach?
- What is the blast radius if something goes wrong?

**EXAMPLE**:
```bash
⚠️ meshx-admin config issue --targets role:client ...
# ✅ OK if: Evidence shows problem across all clients
# ❌ NOT OK if: Only tested 5 nodes, assuming rest affected
```

### ⚠️ Aggressive Profiles

**GUIDELINE**: `stealth` or `crisis` profiles have trade-offs

**CONSIDERATIONS**:
- What is the performance cost?
- What is the latency impact?
- Is the situation severe enough to justify?
- Can users tolerate the degraded experience?

**EXAMPLE**:
```bash
⚠️ --actions set_behavior_profile:crisis
# ✅ OK if: Complete blocking, all other options exhausted
# ❌ NOT OK if: Minor performance issues, preemptive deployment
```

### ⚠️ Multiple Simultaneous Configs

**GUIDELINE**: Overlapping configs can interact in unexpected ways

**CONSIDERATIONS**:
- Do the configs conflict?
- What is the combined effect?
- Can you achieve the same goal with one config?
- How will you debug if something goes wrong?

**EXAMPLE**:
```bash
⚠️ config-001: enable_dtn
⚠️ config-002: adjust_chunk_size:4
# ✅ OK if: Configs are complementary and well-documented
# ❌ NOT OK if: Configs have overlapping effects, unclear interaction
```

### ⚠️ Emergency Mode

**GUIDELINE**: Emergency mode bypasses some checks (use sparingly)

**CONSIDERATIONS**:
- Is this truly an emergency? (users at risk of harm)
- Have you exhausted normal procedures?
- Is peer review impossible due to time constraints?
- Will you conduct post-incident review?

**EXAMPLE**:
```bash
⚠️ meshx-admin testplan issue --mode emergency ...
# ✅ OK if: Immediate threat to user safety, no time for review
# ❌ NOT OK if: Inconvenient to wait for peer review
```

---

## Legal Considerations

### Jurisdiction Matters

**KNOW**:
- What country are you operating from?
- What laws apply to crisis operations?
- Do you have legal counsel available?
- Are there export control restrictions?

**DO**:
- Consult legal advisor before first crisis operation
- Document all actions for legal compliance
- Understand local laws regarding circumvention tools
- Know when to escalate to legal team

**DO NOT**:
- Assume all crisis operations are legal everywhere
- Ignore export control laws
- Operate without understanding local legal context

### User Safety

**DO**:
- Prioritize user safety over technical goals
- Consider whether actions could put users at risk
- Document safety considerations in rationale
- Monitor for unintended consequences

**DO NOT**:
- Deploy configs that could endanger users
- Ignore safety concerns to "solve the technical problem"
- Assume users understand risks

---

## Ethical Considerations

### Proportionality

**ASK**:
- Is this response proportional to the threat?
- Am I doing the minimum necessary?
- What are the side effects?
- Who is affected?

### Consent

**REMEMBER**:
- Users opted in to MESHX
- Users trust us to act responsibly
- Users expect privacy protections
- Users can opt out at any time

### Transparency

**COMMIT TO**:
- Documenting all decisions
- Explaining actions to users (when possible)
- Publishing incident summaries (anonymized)
- Learning and improving from mistakes

---

## Decision Framework

When unsure, use this framework:

### Step 1: Is it defensive?
- ✅ YES → Continue to Step 2
- ❌ NO → DO NOT PROCEED

### Step 2: Is it proportional?
- ✅ YES → Continue to Step 3
- ❌ NO → Reduce scope or intensity

### Step 3: Is it reversible?
- ✅ YES → Continue to Step 4
- ❌ NO → DO NOT PROCEED

### Step 4: Is it documented?
- ✅ YES → Continue to Step 5
- ❌ NO → Document first

### Step 5: Is it within bounds?
- ✅ Allowlisted actions only
- ✅ Platform limits respected
- ✅ Time-bounded
- ✅ Signed and auditable
- ❌ Any NO → DO NOT PROCEED

### Step 6: Proceed with caution
- Issue config
- Monitor closely
- Prepare rollback
- Document outcome

---

## Red Flags: When to Stop and Escalate

**STOP IMMEDIATELY IF**:
- You're asked to bypass safety mechanisms
- You're asked to hide actions from audit logs
- You're asked to deploy unsigned configs
- You're asked to attack censor infrastructure
- You're asked to collect user data
- You feel legally or ethically uncomfortable

**ESCALATE TO**:
- Project leadership
- Legal advisor
- Ethics committee (if available)
- Peer operators for consultation

---

## Examples: Real Scenarios

### Scenario A: Pressure to Act Without Evidence

**Situation**: Partner organization asks you to "preemptively" enable DTN in Russia because they "heard rumors" of blocking.

**RED FLAGS**:
- No evidence from TestPlans
- Request is based on rumors, not data
- Preemptive action without observation

**CORRECT RESPONSE**:
1. Issue TestPlan to gather evidence
2. Wait for reports
3. Make decision based on data
4. Document rationale

```bash
✅ meshx-admin testplan issue --targets role:client,region:RU --tests TEST_EXIT_PROBE_HTTPS --duration 12h --rationale "Partner reports rumors of blocking, gathering evidence"

❌ DO NOT issue AppliedConfig without TestPlan evidence
```

### Scenario B: Request for "Maximum Stealth"

**Situation**: User reports they're "under surveillance" and asks for "maximum stealth mode for all users in their country."

**RED FLAGS**:
- Individual user request (not operator decision)
- Broad targeting based on one user
- "Maximum stealth" undefined
- No evidence of censorship

**CORRECT RESPONSE**:
1. Acknowledge user concern
2. Explain that crisis mode requires evidence
3. If concerned, issue targeted TestPlan
4. Make decision based on aggregate data, not individual request

```bash
✅ Respond to user: "We take concerns seriously. If blocking is detected across multiple users, we'll respond appropriately."

❌ DO NOT issue broad config based on one user request
```

### Scenario C: Government Contact

**Situation**: You receive contact claiming to be from a government agency requesting information about node locations.

**RED FLAGS**:
- Request for user/node information
- Potential social engineering
- Privacy violation

**CORRECT RESPONSE**:
1. Do not provide any information
2. Escalate to legal advisor immediately
3. Document the contact
4. Follow incident response procedure

```bash
❌ DO NOT provide node information
❌ DO NOT engage with the contact
✅ DO escalate to legal advisor immediately
```

### Scenario D: Config Had Unexpected Side Effect

**Situation**: Your config enabled DTN, but queue depth is growing unbounded and some nodes are crashing.

**RED FLAGS**:
- Unintended consequences
- Nodes in degraded state
- Potential harm to users

**CORRECT RESPONSE**:
1. Rollback immediately
2. Document what happened
3. Investigate root cause
4. Update runbook with lessons learned

```bash
✅ meshx-admin rollback revoke --config-id config-001 --rationale "Unintended queue growth causing node crashes, immediate revocation"

✅ DO NOT wait to see if it "stabilizes"
✅ DO rollback first, investigate later
```

---

## Operator Oath

Before your first crisis operation, consider this commitment:

**I commit to**:
- Operate defensively, never offensively
- Respect user privacy at all times
- Make proportional, evidence-based decisions
- Document all actions transparently
- Prioritize user safety over technical goals
- Admit mistakes and learn from them
- Escalate when unsure
- Never bypass safety mechanisms

**I will not**:
- Attack censorship infrastructure
- Collect user data without consent
- Deploy unsigned or hidden capabilities
- Enable autonomous escalation
- Act without evidence
- Ignore legal or ethical concerns

---

## Appendix: Allowlist Rationale

### Why Only 8 Actions?

**REASON**: Constraining the action space reduces attack surface and makes reasoning about system behavior tractable.

**BENEFIT**: Operators know exactly what is possible. Users know exactly what can happen to their nodes.

### Why No "Escape Hatch"?

**REASON**: Escape hatches become the preferred path and bypass accountability.

**ALTERNATIVE**: If a legitimate new action is needed, add it to the allowlist formally with full review.

### Why Platform Limits Are Absolute?

**REASON**: Violating platform limits can harm users (battery drain, data charges, device damage).

**CONSEQUENCE**: If an action requires exceeding platform limits, it's not an appropriate action.

---

## Appendix: Legal Resources

**Before Operating**:
- Consult with legal advisor
- Understand local laws
- Know export control restrictions
- Have incident response legal contact

**During Incident**:
- Document all decisions
- Preserve audit logs
- Be prepared to explain actions

**After Incident**:
- Complete legal compliance review
- Update procedures if legal issues arose

---

## Questions to Ask Yourself

Before issuing any AppliedConfig, ask:

1. **Do I have evidence?**
   - ✅ YES → Proceed
   - ❌ NO → Issue TestPlan first

2. **Is this defensive?**
   - ✅ YES → Proceed
   - ❌ NO → Stop

3. **Is this proportional?**
   - ✅ YES → Proceed
   - ❌ NO → Reduce scope

4. **Can I explain this to a judge?**
   - ✅ YES → Proceed
   - ❌ NO → Reconsider

5. **Can I explain this to a user?**
   - ✅ YES → Proceed
   - ❌ NO → Reconsider

6. **Would I want this done to my node?**
   - ✅ YES → Proceed
   - ❌ NO → Reconsider

7. **Am I acting in users' best interest?**
   - ✅ YES → Proceed
   - ❌ NO → Stop

---

**END OF GUIDE**

**Remember**: When in doubt, observe longer, act smaller, document more.

**If you're unsure, escalate. It's always OK to ask for help.**
