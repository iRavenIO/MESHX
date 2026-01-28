# MESHX Phase 7: AppliedConfig Schema

**Document Version:** Phase 7 Sprint 4 Complete
**Last Updated:** 2026-01-27
**Status:** Production Ready

---

## Purpose

This document defines the AppliedConfig structure, allowlisted actions, safety rules, and anti-patterns for MESHX crisis mode configuration enforcement.

**Philosophy:**
AppliedConfig represents an explicit operator decision derived from test evidence. It is the ONLY mechanism for crisis-mode behavior changes.

---

## AppliedConfig Structure

### Full Schema

```json
{
  "version": 1,
  "applied_config_id": "uuid",
  "issued_at": "2026-01-27T10:00:00Z",
  "expires_at": "2026-01-27T22:00:00Z",

  "derived_from": {
    "test_plan_id": "plan-uuid",
    "test_result_hashes": ["hash1", "hash2", ...]
  },

  "target_selector": {
    "node_ids": ["node-001", "node-002"],
    "roles": ["client", "relay"],
    "regions": ["IR", "CN"]
  },

  "config_actions": [
    {
      "action": "enable_dtn",
      "parameters": {"queue_size_mb": 20}
    }
  ],

  "safety_caps": {
    "max_bandwidth_mbps": 100,
    "max_concurrent_flows": 50,
    "max_test_activity_rate": 10
  },

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "Required explanation",
    "legal_reference": "Optional but recommended",
    "incident_reference": "Optional"
  },

  "signature": "Ed25519 signature bytes"
}
```

### Field Descriptions

#### Versioning and Identity

- **`version`** (int, required)
  - Schema version (current: 1)
  - Allows future schema evolution

- **`applied_config_id`** (string, required)
  - UUID for this config
  - Stable ID for audit trail

- **`issued_at`** (timestamp, required)
  - When operator issued this config
  - Used for time-bound enforcement

- **`expires_at`** (timestamp, required)
  - When config auto-expires
  - Nodes automatically ignore after expiration

#### Provenance

- **`derived_from`** (object, required)
  - **`test_plan_id`**: UUID of originating TestPlan
  - **`test_result_hashes`**: SHA256 hashes of TestPlanReports
  - Links decision to evidence
  - Required for audit trail

#### Targeting

- **`target_selector`** (object, optional)
  - **`node_ids`**: Explicit node list (primary)
  - **`roles`**: Role filter ("client", "relay", "exit")
  - **`regions`**: Region filter (ISO codes)
  - Empty selector = all authorized nodes
  - Multiple selectors are AND-ed

#### Actions

- **`config_actions`** (array, required)
  - List of configuration changes
  - Each action has:
    - **`action`**: Name from allowlist
    - **`parameters`**: Action-specific params
  - At least one action required
  - Partial application allowed

#### Safety Caps

- **`safety_caps`** (object, required)
  - **`max_bandwidth_mbps`**: Total bandwidth cap
  - **`max_concurrent_flows`**: Flow concurrency cap
  - **`max_test_activity_rate`**: Tests per hour cap
  - Cannot exceed platform hard limits
  - Mandatory for all configs

#### Operator Metadata

- **`operator_meta`** (object, required)
  - **`operator_id`**: Who made this decision
  - **`decision_rationale`**: WHY this decision (required)
  - **`legal_reference`**: Optional legal/incident reference
  - **`incident_reference`**: Optional incident ID
  - Used for audit and explainability

#### Signature

- **`signature`** (bytes, required)
  - Ed25519 signature over canonical encoding
  - Signed by operator private key
  - Verified before application

---

## Allowlisted Actions

### Behavior Profile

**Action:** `set_behavior_profile`

**Purpose:** Change traffic pattern to match specific profile

**Parameters:**
- `profile_id` (string, required): Profile ID from catalog

**Bounds:**
- Profile must exist in pre-shipped catalog
- No custom profiles allowed

**Example:**
```json
{
  "action": "set_behavior_profile",
  "parameters": {
    "profile_id": "PROFILE_WEB_OBJECT_HTTPS"
  }
}
```

**Use Case:**
Adapt traffic pattern to evade fingerprinting

---

### Chunk Size

**Action:** `adjust_chunk_size`

**Purpose:** Change data chunk size for obfuscation

**Parameters:**
- `size_kb` (int, required): Chunk size in KB

**Bounds:**
- Minimum: 4 KB
- Maximum: 64 KB
- Default: 16 KB

**Example:**
```json
{
  "action": "adjust_chunk_size",
  "parameters": {
    "size_kb": 8
  }
}
```

**Use Case:**
Smaller chunks reduce packet inspection effectiveness

---

### Backoff Profile

**Action:** `adjust_backoff_profile`

**Purpose:** Change retry/backoff aggressiveness

**Parameters:**
- `profile` (string, required): "conservative" | "moderate" | "aggressive"

**Bounds:**
- Must be one of three predefined profiles
- No custom backoff functions

**Example:**
```json
{
  "action": "adjust_backoff_profile",
  "parameters": {
    "profile": "conservative"
  }
}
```

**Use Case:**
Conservative backoff during active censorship

---

### DTN Control

**Actions:** `enable_dtn`, `disable_dtn`

**Purpose:** Toggle store-and-forward capability

**Parameters:**
- `queue_size_mb` (int, optional): DTN queue size (default: 10)

**Bounds:**
- Platform must support DTN (mobile/desktop yes, server no)
- Queue size: 1-100 MB

**Example:**
```json
{
  "action": "enable_dtn",
  "parameters": {
    "queue_size_mb": 20
  }
}
```

**Use Case:**
Enable DTN during network blackouts

---

### Exit Preferences

**Action:** `adjust_exit_preference_weights`

**Purpose:** Adjust exit selection scoring

**Parameters:**
- `preferred_regions` (array of strings): ISO country codes
- `avoided_regions` (array of strings): ISO country codes
- `weight_bonus` (float, optional): Bonus for preferred (default: 0.5)
- `weight_penalty` (float, optional): Penalty for avoided (default: -0.3)

**Bounds:**
- Weights must be in range [-1.0, 1.0]
- Always fail-open (no hard blocking)

**Example:**
```json
{
  "action": "adjust_exit_preference_weights",
  "parameters": {
    "preferred_regions": ["DE", "NL", "SE"],
    "avoided_regions": ["RU", "CN"],
    "weight_bonus": 0.6,
    "weight_penalty": -0.4
  }
}
```

**Use Case:**
Prefer exits in jurisdictions with strong privacy laws

---

### Probe Budget

**Action:** `adjust_probe_budget`

**Purpose:** Control exit/path health probing rate

**Parameters:**
- `probes_per_hour` (int, required): Probes per hour

**Bounds:**
- Minimum: 1 probe/hour
- Maximum: 100 probes/hour
- Default: 10 probes/hour

**Example:**
```json
{
  "action": "adjust_probe_budget",
  "parameters": {
    "probes_per_hour": 5
  }
}
```

**Use Case:**
Reduce probing during active monitoring

---

### Bandwidth Cap

**Action:** `adjust_bandwidth_cap`

**Purpose:** Change node bandwidth limit

**Parameters:**
- `bandwidth_mbps` (int, required): Bandwidth cap in Mbps

**Bounds:**
- Cannot exceed platform hard limit
- Cannot exceed AppliedConfig.safety_caps.max_bandwidth_mbps
- Typically used to lower, not raise

**Example:**
```json
{
  "action": "adjust_bandwidth_cap",
  "parameters": {
    "bandwidth_mbps": 30
  }
}
```

**Use Case:**
Reduce bandwidth to blend with typical usage patterns

---

## Safety Rules

### Rule 1: Platform Hard Limits Are Absolute

```
IF action.bandwidth_mbps > platform.max_bandwidth_mbps:
    REJECT action
```

**Example:**
- Mobile platform: 5 Mbps cap
- AppliedConfig: 100 Mbps
- **Result:** REJECT (platform wins)

**Rationale:**
Platform limits reflect physical/architectural constraints that cannot be overridden.

---

### Rule 2: Safety Caps Cannot Be Exceeded

```
IF action.bandwidth_mbps > config.safety_caps.max_bandwidth_mbps:
    REJECT action
```

**Example:**
- Safety cap: 50 Mbps
- Action: 80 Mbps
- **Result:** REJECT (safety cap wins)

**Rationale:**
Operator sets explicit safety bounds in every config to prevent runaway resource consumption.

---

### Rule 3: Unknown Actions Fail Closed

```
IF action NOT IN allowlist:
    REJECT action (do not apply)
```

**Example:**
- Action: "execute_arbitrary_code"
- **Result:** REJECT (not in allowlist)

**Rationale:**
Only pre-shipped, audited actions can be executed. No dynamic extensions.

---

### Rule 4: All Configs Auto-Expire

```
IF time.now() > config.expires_at:
    IGNORE config (auto-removed)
```

**Example:**
- Config issued: 2026-01-27 10:00
- Expires: 2026-01-27 22:00
- Current time: 2026-01-27 23:00
- **Result:** Config ignored, behaviors reverted

**Rationale:**
No indefinite enforcement. Operator must explicitly renew.

---

### Rule 5: Signature Required

```
IF NOT verify_ed25519(config, operator_pubkey):
    REJECT config
```

**Rationale:**
Only operator-signed configs are applied. No unsigned or tampered configs.

---

### Rule 6: Partial Application Allowed

```
FOR each action IN config.actions:
    TRY apply(action)
    IF apply fails:
        LOG rejection reason
        CONTINUE (do not abort entire config)
```

**Example:**
- Action 1: Enable DTN (succeeds)
- Action 2: Set bandwidth 200 Mbps (fails, exceeds cap)
- Action 3: Adjust chunk size (succeeds)
- **Result:** 2 applied, 1 rejected (with reason logged)

**Rationale:**
Apply what is safe, reject what isn't, report status.

---

### Rule 7: No User Data in Actions

```
IF action contains user-identifying data:
    REJECT config
```

**Forbidden:**
- User IDs
- Session tokens
- Browsing history
- Personal information

**Rationale:**
AppliedConfigs modify protocol behavior, not user data.

---

## Anti-Patterns (What is Forbidden)

### ❌ Offensive Actions

**Forbidden:**
```json
{
  "action": "attack_infrastructure",
  "parameters": {"target": "example.com"}
}
```

**Why:**
MESHX is defensive. No offensive capabilities.

---

### ❌ Impersonation

**Forbidden:**
```json
{
  "action": "impersonate_service",
  "parameters": {"domain": "google.com"}
}
```

**Why:**
Impersonation is unethical and illegal.

---

### ❌ Data Exfiltration

**Forbidden:**
```json
{
  "action": "log_user_requests",
  "parameters": {"destination": "operator-server"}
}
```

**Why:**
User privacy is absolute. No data collection.

---

### ❌ Arbitrary Code Execution

**Forbidden:**
```json
{
  "action": "execute_script",
  "parameters": {"code": "rm -rf /"}
}
```

**Why:**
Only pre-shipped actions. No dynamic code.

---

### ❌ Unbounded Actions

**Forbidden:**
```json
{
  "action": "probe_all_exits",
  "parameters": {"rate": "unlimited"}
}
```

**Why:**
All actions must have explicit bounds.

---

### ❌ Indefinite Configs

**Forbidden:**
```json
{
  "expires_at": "9999-12-31T23:59:59Z"
}
```

**Why:**
All configs must have reasonable expiration (typically 24-48 hours).

---

### ❌ Unsigned Configs

**Forbidden:**
```json
{
  "signature": null
}
```

**Why:**
All configs must be cryptographically signed by operator.

---

## Example Configs

### Example 1: Enable DTN During Blackout

```json
{
  "version": 1,
  "applied_config_id": "config-blackout-001",
  "issued_at": "2026-01-27T10:00:00Z",
  "expires_at": "2026-01-28T10:00:00Z",

  "derived_from": {
    "test_plan_id": "plan-blackout-test-001",
    "test_result_hashes": ["abc123", "def456"]
  },

  "target_selector": {
    "regions": ["IR"]
  },

  "config_actions": [
    {
      "action": "enable_dtn",
      "parameters": {"queue_size_mb": 20}
    }
  ],

  "safety_caps": {
    "max_bandwidth_mbps": 50,
    "max_concurrent_flows": 25,
    "max_test_activity_rate": 10
  },

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "Test results show network blackout in IR. Enable DTN for store-and-forward.",
    "incident_reference": "INC-2026-001"
  },

  "signature": "..."
}
```

**Rationale:** Network blackout detected, enable DTN for message delivery.

---

### Example 2: Reduce Chunk Size for Obfuscation

```json
{
  "version": 1,
  "applied_config_id": "config-obfuscate-001",
  "issued_at": "2026-01-27T12:00:00Z",
  "expires_at": "2026-01-28T12:00:00Z",

  "derived_from": {
    "test_plan_id": "plan-dpi-test-001",
    "test_result_hashes": ["xyz789"]
  },

  "target_selector": {
    "roles": ["client"],
    "regions": ["IR", "CN"]
  },

  "config_actions": [
    {
      "action": "adjust_chunk_size",
      "parameters": {"size_kb": 8}
    },
    {
      "action": "adjust_backoff_profile",
      "parameters": {"profile": "conservative"}
    }
  ],

  "safety_caps": {
    "max_bandwidth_mbps": 50,
    "max_concurrent_flows": 25,
    "max_test_activity_rate": 10
  },

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "DPI fingerprinting detected. Reduce chunk size and use conservative backoff.",
    "legal_reference": "Incident-2026-002"
  },

  "signature": "..."
}
```

**Rationale:** DPI fingerprinting detected, reduce chunk size to evade.

---

### Example 3: Adjust Exit Preferences

```json
{
  "version": 1,
  "applied_config_id": "config-exit-pref-001",
  "issued_at": "2026-01-27T14:00:00Z",
  "expires_at": "2026-01-28T14:00:00Z",

  "derived_from": {
    "test_plan_id": "plan-exit-health-001",
    "test_result_hashes": ["aaa111"]
  },

  "target_selector": {
    "roles": ["client"]
  },

  "config_actions": [
    {
      "action": "adjust_exit_preference_weights",
      "parameters": {
        "preferred_regions": ["DE", "NL", "SE"],
        "avoided_regions": ["RU"],
        "weight_bonus": 0.6,
        "weight_penalty": -0.5
      }
    }
  ],

  "safety_caps": {
    "max_bandwidth_mbps": 100,
    "max_concurrent_flows": 50,
    "max_test_activity_rate": 10
  },

  "operator_meta": {
    "operator_id": "operator@example.com",
    "decision_rationale": "Test results show RU exits have 40% higher failure rate. Prefer EU exits.",
    "legal_reference": "Policy-2026-001"
  },

  "signature": "..."
}
```

**Rationale:** Poor exit health in RU region, prefer EU exits.

---

## Validation Checklist

Before signing an AppliedConfig, operator must verify:

- [ ] **Provenance:** Derived from valid TestPlan ID
- [ ] **Rationale:** Decision rationale is clear and specific
- [ ] **Targeting:** Correct nodes/roles/regions targeted
- [ ] **Actions:** All actions are from allowlist
- [ ] **Bounds:** All parameters within safe bounds
- [ ] **Safety Caps:** Caps set appropriately
- [ ] **Duration:** Expiration is reasonable (typically 24-48h)
- [ ] **Signature:** Config is signed with operator key

---

## Precedence Reminder

AppliedConfig fits into the precedence hierarchy:

```
Platform Capabilities (Hard Limits)
        ↓
CrisisDirective (Emergency, rare)
        ↓
AppliedConfig (Operator Decision) ← THIS DOCUMENT
        ↓
AdminPolicy (Operator Constraints)
        ↓
ClientConfig (User Preferences)
```

**Key:** AppliedConfig overrides AdminPolicy and ClientConfig, but never Platform.

---

## Summary

**AppliedConfig:**
- Explicit operator decision
- Derived from test evidence
- Time-bounded enforcement
- Allowlisted actions only
- Signature required
- Partial application allowed
- Auditable and explainable

**Safety:**
- Platform hard limits absolute
- Unknown actions fail closed
- All configs auto-expire
- No user data exposure
- No offensive capabilities

**Philosophy:**
Human authority, machine execution, bounded experimentation, full auditability.

---

## Contact

Questions? Issues? See main project documentation.

**Status:** Phase 7 Sprint 4 Complete
