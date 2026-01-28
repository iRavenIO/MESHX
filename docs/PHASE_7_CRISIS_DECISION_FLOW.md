# MESHX Phase 7: Crisis Decision Flow

**Document Version:** Phase 7 Sprint 4 Complete
**Last Updated:** 2026-01-27
**Status:** Production Ready

---

## Purpose

This document defines the complete decision loop for MESHX crisis mode: how operators observe, analyze, decide, and enforce configuration changes based on test evidence.

**Core Principle:**
**"Nodes observe and propose. Humans decide and authorize."**

There is NO autonomous escalation. Every crisis behavior requires explicit operator authorization.

---

## Decision Loop Overview

The crisis decision loop has 5 phases:

```
1. Observation  → TestPlan → Nodes execute bounded tests
2. Evidence     → TestPlanReport → Nodes return signed results
3. Analysis     → Operator reviews aggregated data
4. Decision     → AppliedConfig → Operator signs config changes
5. Enforcement  → Nodes apply changes, report status
```

### Actors

1. **Operator** (Human)
   - Issues TestPlans
   - Reviews aggregated results
   - Makes explicit decisions
   - Signs AppliedConfigs
   - Has final authority

2. **Control Plane** (Software)
   - Aggregates reports
   - Presents data to operator
   - Enforces signature requirements
   - Does NOT make decisions

3. **Node** (Software)
   - Executes bounded tests
   - Reports results (encrypted, signed)
   - Applies operator-signed configs
   - Explains "why" for audit

---

## Phase 1: Observation (TestPlan)

### Operator Issues TestPlan

The operator creates a TestPlan to understand network behavior:

```json
{
  "version": 1,
  "plan_id": "plan-2026-01-27-001",
  "issued_at": "2026-01-27T10:00:00Z",
  "expires_at": "2026-01-27T22:00:00Z",

  "target_selector": {
    "roles": ["client"],
    "regions": ["IR"]
  },

  "allowed_tests": [
    "TEST_EXIT_PROBE_HTTPS",
    "TEST_CURTAIN_DETECT",
    "TEST_PATH_HEALTH"
  ],

  "max_concurrent_tests": 1,
  "max_bandwidth_kbps": 500,
  "max_duration_seconds": 300,

  "report_encryption_key": "...",
  "signature": "..."
}
```

**Key Properties:**
- Time-bounded (12 hours in example)
- Targeted (CLIENT nodes in IR region)
- Bounded resources (500 KB/s, 300s duration)
- Signed by operator (Ed25519)

**CLI Command:**
```bash
meshx-admin issue testplan \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 12h \
  --sign-key operator.key
```

### Nodes Execute TestPlan

1. Node receives TestPlan (via gossip or direct)
2. Verifies signature (operator public key)
3. Checks targeting (am I a client in IR?)
4. Executes tests (within bounds)
5. Generates TestPlanReport

**Execution Guarantees:**
- Tests run within bounded resources
- Only pre-shipped tests executed
- Results contain NO user data
- Report signed with node identity key

---

## Phase 2: Evidence (TestPlanReport)

### Node Returns Signed Report

After executing tests, node generates encrypted report:

```json
{
  "plan_id": "plan-2026-01-27-001",
  "report_id": "report-node-001-1738035600",
  "node_id": "node-001",
  "role": "client",
  "region": "IR",

  "start_time": "2026-01-27T10:05:00Z",
  "end_time": "2026-01-27T10:15:00Z",

  "results": [
    {
      "test_id": "TEST_EXIT_PROBE_HTTPS",
      "success": false,
      "error": "TLS handshake failed",
      "avg_rtt_ms": 250,
      "packet_loss": 0.15
    },
    {
      "test_id": "TEST_CURTAIN_DETECT",
      "success": true,
      "metrics": {
        "curtain_detected": true,
        "sni_blocking": true
      }
    }
  ],

  "node_signature": "..."
}
```

**Report Properties:**
- Encrypted to operator public key
- Signed with node identity key
- Aggregate metrics only (no user data)
- Delivered via DTN if network degraded

**Report Path:**
```
Node → Encrypt(operator_pub) → DTN Queue → Control Plane → Operator
```

---

## Phase 3: Analysis (Operator Review)

### Control Plane Aggregates Results

Control plane receives reports from many nodes and presents:

1. **Success Rate by Test:**
   - TEST_EXIT_PROBE_HTTPS: 12% success (88% failed)
   - TEST_CURTAIN_DETECT: 95% success

2. **Regional Breakdown:**
   - IR region: 88% censorship detected
   - US region: 2% censorship detected

3. **Correlation:**
   - High correlation between TLS failures and SNI blocking

**CLI Command:**
```bash
meshx-admin review test-results --plan plan-2026-01-27-001

# Output:
Plan: plan-2026-01-27-001
Reports Received: 127/150 nodes
Duration: 2026-01-27 10:00 - 10:15

Test Results Summary:
- TEST_EXIT_PROBE_HTTPS: 12% success, 88% failed
- TEST_CURTAIN_DETECT: 95% detected curtain

Regional Breakdown:
- IR: 88% censorship, avg RTT 250ms
- US: 2% censorship, avg RTT 45ms

Recommendation: Enable DTN + adjust chunk size for IR region
```

### Operator Makes Decision

Operator reviews evidence and decides:

**Example Decision:**
> "Test results show 88% HTTPS blocking in IR region with SNI-based censorship.
> Enable DTN and reduce chunk size to 8 KB for CLIENT nodes in IR to improve
> survivability. Duration: 24 hours."

**Key Elements:**
1. **Evidence:** Test plan ID + result hashes
2. **Rationale:** Why this decision?
3. **Scope:** Which nodes? (role + region)
4. **Actions:** What to change?
5. **Duration:** How long? (time-bounded)

---

## Phase 4: Decision (AppliedConfig)

### Operator Issues AppliedConfig

Operator signs an AppliedConfig based on evidence:

```json
{
  "version": 1,
  "applied_config_id": "config-2026-01-27-001",
  "issued_at": "2026-01-27T11:00:00Z",
  "expires_at": "2026-01-28T11:00:00Z",

  "derived_from": {
    "test_plan_id": "plan-2026-01-27-001",
    "test_result_hashes": ["a1b2c3...", "d4e5f6..."]
  },

  "target_selector": {
    "roles": ["client"],
    "regions": ["IR"]
  },

  "config_actions": [
    {
      "action": "enable_dtn",
      "parameters": {
        "queue_size_mb": 20
      }
    },
    {
      "action": "adjust_chunk_size",
      "parameters": {
        "size_kb": 8
      }
    }
  ],

  "safety_caps": {
    "max_bandwidth_mbps": 50,
    "max_concurrent_flows": 25,
    "max_test_activity_rate": 10
  },

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "Test results show 88% HTTPS blocking in IR. DTN + small chunks improve survivability.",
    "legal_reference": "Incident-2026-001",
    "incident_reference": "INC-456"
  },

  "signature": "..."
}
```

**CLI Command:**
```bash
meshx-admin issue applied-config \
  --from-testplan plan-2026-01-27-001 \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8 \
  --duration 24h \
  --rationale "88% HTTPS blocking detected, enable DTN for survivability" \
  --sign-key operator.key
```

**AppliedConfig Properties:**
- **Provenance:** Links to TestPlan evidence
- **Time-bounded:** Expires in 24 hours
- **Targeted:** CLIENT nodes in IR only
- **Signed:** Ed25519 operator signature
- **Auditable:** Includes decision rationale

---

## Phase 5: Enforcement (Node Application)

### Node Applies Config

1. Node receives AppliedConfig (via gossip or direct)
2. Verifies signature (operator public key)
3. Checks time validity (not expired)
4. Checks targeting (am I a client in IR?)
5. Applies actions (within platform limits)
6. Reports application status

**Application Process:**

```
Node → Verify Signature → Check Time → Check Targeting
  ↓
Apply Actions (bounded, safe)
  ↓
Generate ConfigApplicationResult
  ↓
Sign with node key → Send to control plane
```

**Example Result:**

```json
{
  "config_id": "config-2026-01-27-001",
  "node_id": "node-001",
  "applied_at": "2026-01-27T11:05:00Z",

  "actions_applied": [
    {
      "action": "enable_dtn",
      "parameters": {"queue_size_mb": 20},
      "previous_value": false
    },
    {
      "action": "adjust_chunk_size",
      "parameters": {"size_kb": 8},
      "previous_value": 16
    }
  ],

  "actions_rejected": []
}
```

**Partial Application:**

If some actions fail (e.g., exceed platform limits), node applies what it can:

```json
{
  "actions_applied": [
    {"action": "enable_dtn", ...}
  ],

  "actions_rejected": [
    {
      "action": "adjust_bandwidth_cap",
      "reject_reason": "bandwidth 100 Mbps exceeds platform cap 5 Mbps"
    }
  ]
}
```

**No Silent Failures:**
Every rejection is logged and reported back to operator.

---

## Rollback

### Operator Revokes Config

If a config causes issues, operator can revoke:

```bash
meshx-admin rollback applied-config --id config-2026-01-27-001
```

This issues a new AppliedConfig that reverses previous actions:

```json
{
  "applied_config_id": "config-2026-01-27-002",
  "derived_from": {
    "test_plan_id": "plan-2026-01-27-001",
    "rollback_of": "config-2026-01-27-001"
  },

  "config_actions": [
    {"action": "disable_dtn"},
    {"action": "adjust_chunk_size", "parameters": {"size_kb": 16}}
  ],

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "Rolling back config-001: caused excessive DTN queue growth"
  }
}
```

**Rollback Guarantees:**
- Explicit operator decision (not automatic)
- Signed like any other config
- Auditable (references original config)

---

## Audit and Explainability

### Node Explains "Why"

Every node can answer:

**Query:** "Why is DTN enabled?"

**Response:**
```
Behavior Explanation:
- Why: Operator decision: Test results show 88% HTTPS blocking in IR. DTN + small chunks improve survivability.
- Who: Operator: operator@example.com
- Evidence: Derived from TestPlan: plan-2026-01-27-001
- Until: Expires: 2026-01-28T11:00:00Z
- Actions Applied: 2
- Actions Rejected: 0
```

**Audit Trail:**
```
2026-01-27T10:00:00Z TestPlan plan-001 issued by operator@example.com
2026-01-27T10:05:00Z Node node-001 executed plan, report signed
2026-01-27T11:00:00Z AppliedConfig config-001 issued based on plan-001
2026-01-27T11:05:00Z Node node-001 applied config-001 (2 actions)
2026-01-28T11:00:00Z Config config-001 expired (auto-removed)
```

**CLI Command:**
```bash
meshx-admin status --node node-001

# Output:
Node: node-001
Role: client
Region: IR

Active Configs:
- config-2026-01-27-001 (expires in 12h)
  * enable_dtn (queue_size_mb: 20)
  * adjust_chunk_size (size_kb: 8)
  * Rationale: 88% HTTPS blocking detected
  * Authorized by: operator@example.com
  * Evidence: plan-2026-01-27-001
```

---

## Precedence Rules

Config application follows strict precedence:

```
Platform Capabilities (Hard Limits)
        ↓
CrisisDirective (Emergency Override)
        ↓
AppliedConfig (Operator Decision)
        ↓
AdminPolicy (Operator Constraints)
        ↓
ClientConfig (User Preferences)
```

**Examples:**

1. **Platform Override:**
   - AppliedConfig: "Set bandwidth to 100 Mbps"
   - Platform: Mobile (5 Mbps cap)
   - **Result:** 5 Mbps (platform wins)

2. **Safety Cap Enforcement:**
   - AppliedConfig: "Set bandwidth to 200 Mbps"
   - AppliedConfig.SafetyCaps: 50 Mbps
   - **Result:** 50 Mbps (safety cap wins)

3. **User Cannot Override:**
   - AppliedConfig: "Enable DTN"
   - UserConfig: "Disable DTN"
   - **Result:** DTN enabled (operator wins)

**Philosophy:**
Platform limits are absolute. Operator decisions override user preferences.

---

## Safety Guarantees

### Hard Constraints

1. **No Code Execution:**
   - Only pre-shipped actions allowed
   - No dynamic code/scripts
   - Fail-closed on unknown actions

2. **Resource Bounds:**
   - All actions have explicit bounds
   - Platform limits always enforced
   - Bandwidth/flow caps mandatory

3. **Time Bounds:**
   - All configs auto-expire
   - No indefinite enforcement
   - Operator must renew explicitly

4. **Signature Requirements:**
   - All TestPlans signed (operator)
   - All AppliedConfigs signed (operator)
   - All reports signed (node)
   - No unsigned actions accepted

5. **Targeting:**
   - Explicit node/role/region selection
   - No broadcast "all nodes"
   - Node must match targeting

### Ethical Constraints

**Allowed:**
- Adjust protocol parameters
- Enable/disable features
- Change exit preferences
- Adjust resource limits

**Forbidden:**
- Impersonate third parties
- Attack infrastructure
- Exfiltrate user data
- Disrupt services

---

## Example Scenario: Curtain Deployment

### Timeline

**Day 1, 09:00 - Operator observes reports of blocking**

```bash
meshx-admin issue testplan \
  --targets region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 2h
```

**Day 1, 11:00 - Results show 85% censorship**

```bash
meshx-admin review test-results --plan plan-001

# Findings: SNI-based blocking, 85% HTTPS failures
```

**Day 1, 11:30 - Operator decides to enable DTN**

```bash
meshx-admin issue applied-config \
  --from-testplan plan-001 \
  --targets region:IR \
  --actions enable_dtn,adjust_chunk_size:8 \
  --duration 24h \
  --rationale "85% HTTPS blocking, enable DTN for survivability"
```

**Day 1, 12:00 - Nodes apply config, survivability improves**

```bash
meshx-admin status --region IR

# Output: 127 nodes applied config, DTN delivery 95% success
```

**Day 2, 11:30 - Config auto-expires (24h elapsed)**

Nodes automatically revert to previous behavior.

**Day 2, 14:00 - If issue persists, operator renews**

```bash
meshx-admin issue applied-config \
  --from-testplan plan-001 \
  --targets region:IR \
  --actions enable_dtn,adjust_chunk_size:8 \
  --duration 48h \
  --rationale "Curtain still active, extend DTN for 48h"
```

---

## Summary

**Crisis Decision Flow:**
1. Operator observes (TestPlan)
2. Nodes report evidence (TestPlanReport)
3. Operator analyzes (Control Plane aggregation)
4. Operator decides (AppliedConfig)
5. Nodes enforce (Bounded application)

**Key Principles:**
- **Human authority:** Operator makes all decisions
- **Evidence-based:** Decisions linked to test results
- **Time-bounded:** All configs auto-expire
- **Auditable:** Full trail from evidence to enforcement
- **Safe:** Platform limits always enforced
- **Reversible:** Rollback is explicit operator action

**No Autonomous Escalation:**
Nodes observe, propose, execute. Humans decide.

---

## Contact

Questions? Issues? See main project documentation.

**Status:** Phase 7 Sprint 4 Complete
