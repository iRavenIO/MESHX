# Phase 8 Sprint 7: Observability & Metrics - Validation

## Scope Validation

**Sprint Goal:** Make the existing system's behavior VISIBLE and AUDITABLE without changing ANY enforcement logic or decisions.

**What This Sprint IS:**
- Read-only observation of existing behavior
- Instrumentation of existing enforcement points
- Operator visibility into system health
- Debugging aids for troubleshooting

**What This Sprint IS NOT:**
- Changes to enforcement logic
- Adaptive behavior based on metrics
- Learning or policy decisions
- New control flows or automation

---

## Security Invariants (Must Preserve ALL)

### Invariant Checklist

1. ✅ **No certificate → no session**: Metrics do not bypass authentication
2. ✅ **No unauthenticated messages**: Metrics are read-only observations
3. ✅ **No bypass paths**: Metrics do not create new code paths
4. ✅ **No legacy fallback**: Metrics do not enable degraded modes
5. ✅ **No implicit trust**: Metrics do not assume peer honesty
6. ✅ **No autonomy**: Metrics are passive, not decision-making
7. ✅ **Bounded resources**: Metrics themselves are bounded
8. ✅ **Deterministic behavior**: Metrics do not introduce randomness
9. ✅ **Threat model unchanged**: Metrics do not create attack surfaces
10. ✅ **Fail-closed**: Metrics failures do not affect enforcement

### Validation Questions

**Q1: Can metrics leak network topology?**
- Risk: Peer counts, connection graphs could enable mapping
- Mitigation: Aggregate only, no per-peer identifiers, bounded windows

**Q2: Can metrics enable denial-of-service?**
- Risk: Unbounded metric storage, metric query amplification
- Mitigation: Bounded cardinality, rate-limited queries, sampling

**Q3: Can metrics affect enforcement decisions?**
- Risk: Adaptive behavior based on metrics (autonomy)
- Mitigation: Metrics are output-only, no feedback loops

**Q4: Can metrics fail and break the system?**
- Risk: Metric emission failures cause enforcement failures
- Mitigation: Metrics are fire-and-forget, errors logged but ignored

**Q5: Can metrics be used for timing attacks?**
- Risk: High-resolution timestamps enable side-channel attacks
- Mitigation: Coarse-grained timestamps, aggregated counters only

### Security Assessment

**Conclusion:** Observability is safe IF:
1. Metrics are output-only (no input to decisions)
2. Cardinality is bounded (no per-peer labels)
3. Failures are ignored (fire-and-forget)
4. Aggregation is used (no raw identifiers)
5. Rate limits applied (no query amplification)

**All constraints satisfied:** ✅ Proceed with implementation.

---

## Metrics Model Design

### Principle 1: Bounded Cardinality

**Rule:** No metric may have unbounded label cardinality.

**Examples:**
- ❌ BAD: `session_count{peer_id="0x1234..."}` (unbounded: one label per peer)
- ✅ GOOD: `session_count_total` (bounded: single counter)

**Justification:** Unbounded labels → memory exhaustion → DoS vector.

### Principle 2: Aggregation Over Detail

**Rule:** Prefer aggregated metrics over per-entity metrics.

**Examples:**
- ❌ BAD: Expose full peer list with IDs
- ✅ GOOD: Expose peer count (integer)

**Justification:** Detail enables mapping, aggregation preserves privacy.

### Principle 3: Fire-and-Forget

**Rule:** Metric emission failures MUST NOT affect enforcement.

**Implementation:**
```go
func EmitMetric(name string, value int64) {
    if err := metrics.Record(name, value); err != nil {
        // Log but DO NOT propagate error
        logger.Debug("metric emission failed", zap.Error(err))
    }
}
```

**Justification:** Observability failures are not enforcement failures.

### Principle 4: No High-Resolution Timestamps

**Rule:** Use coarse-grained time buckets, not nanosecond precision.

**Examples:**
- ❌ BAD: Event timestamp with nanosecond precision (timing attack vector)
- ✅ GOOD: Event count per 10-second bucket

**Justification:** High resolution enables side-channel attacks.

### Principle 5: Read-Only

**Rule:** Metrics MUST NOT influence system behavior.

**Examples:**
- ❌ BAD: `if (denied_count > threshold) { enter_recovery_mode() }`
- ✅ GOOD: `denied_count.Inc()` (observe only)

**Justification:** Feedback loops introduce autonomy (forbidden).

---

## Metrics Catalog

### Category 1: Session Enforcement Metrics

#### 1.1 Session Admission Decisions

**Metric:** `meshx_session_admission_total{decision="admit|deny_no_cert|deny_expired|deny_cache_miss|deny_replay"}`

**Type:** Counter

**Description:** Total session admission attempts, labeled by decision reason.

**Cardinality:** 5 labels (bounded)

**Instrumentation Point:** `SessionGuard.AdmitSession()` (session_guard.go)

**Interpretation:**
- `admit`: Successful session establishment
- `deny_no_cert`: Peer has no valid certificate
- `deny_expired`: Peer certificate expired
- `deny_cache_miss`: Peer not in identity cache
- `deny_replay`: Replay protection triggered

**Operator Action:**
- High `deny_no_cert`: Possible misconfiguration or unauthorized access attempts
- High `deny_expired`: Certificate rotation needed
- High `deny_cache_miss`: Cache size too small or high churn
- High `deny_replay`: Replay attack or clock skew

#### 1.2 Active Sessions

**Metric:** `meshx_active_sessions`

**Type:** Gauge

**Description:** Current number of active sessions.

**Cardinality:** 1 (no labels)

**Instrumentation Point:** `SessionGuard.ActiveSessionCount()` (session_guard.go)

**Interpretation:**
- Low count: Network connectivity issues or isolation
- Sudden drop: Partition or mass peer failure
- Zero: Recovery should activate (if seeds unreachable)

**Operator Action:**
- Monitor for unexpected drops
- Cross-reference with recovery metrics

#### 1.3 Session Terminations

**Metric:** `meshx_session_termination_total{reason="expired|evicted|closed|error"}`

**Type:** Counter

**Description:** Total session terminations, labeled by reason.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** `SessionGuard.TerminateSession()` (session_guard.go)

**Interpretation:**
- `expired`: Certificate expired during session
- `evicted`: Evicted from identity cache (TTL or LRU)
- `closed`: Clean peer disconnect
- `error`: Transport error or protocol violation

**Operator Action:**
- High `expired`: Certificate lifetimes too short
- High `evicted`: Cache size insufficient
- High `error`: Network instability or attacks

#### 1.4 Identity Cache Operations

**Metric:** `meshx_identity_cache_operations_total{operation="hit|miss|add|evict"}`

**Type:** Counter

**Description:** Identity cache operations.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** `PeerIdentityCache` methods (peer_identity_cache.go)

**Interpretation:**
- `hit`: Peer identity found in cache (fast path)
- `miss`: Peer identity not cached (requires full verification)
- `add`: New identity cached
- `evict`: Identity evicted (TTL or LRU)

**Operator Action:**
- Low hit rate: Cache size too small or high churn
- High eviction rate: Consider increasing cache size or TTL

---

### Category 2: Recovery Metrics

#### 2.1 Recovery Attempts

**Metric:** `meshx_recovery_attempts_total{result="success|failure|timeout"}`

**Type:** Counter

**Description:** Total recovery attempts, labeled by outcome.

**Cardinality:** 3 labels (bounded)

**Instrumentation Point:** `RecoveryManager.executeRecoveryCycle()` (recovery_manager.go)

**Interpretation:**
- `success`: Recovery succeeded (peer quorum restored)
- `failure`: Recovery failed (budget exhausted)
- `timeout`: Recovery timed out (backoff expired)

**Operator Action:**
- High `failure`: Network severely partitioned or misconfigured
- High `timeout`: Backoff settings too aggressive

#### 2.2 Recovery Cycles

**Metric:** `meshx_recovery_cycles_total{approach="cache|suggestion|hybrid"}`

**Type:** Counter

**Description:** Recovery cycles executed, labeled by approach.

**Cardinality:** 3 labels (bounded)

**Instrumentation Point:** `RecoveryManager.executeRecoveryCycle()` (recovery_manager.go)

**Interpretation:**
- `cache`: Approach B (cached peer probing)
- `suggestion`: Approach A (neighbor suggestions)
- `hybrid`: Both approaches used

**Operator Action:**
- High `cache`: Good (using local knowledge)
- High `suggestion`: Possible seed issues (relying on neighbors)
- High `hybrid`: Severe connectivity issues

#### 2.3 Recovery Connection Attempts

**Metric:** `meshx_recovery_connection_attempts_total{result="success|failed_timeout|failed_handshake|failed_cert"}`

**Type:** Counter

**Description:** Recovery connection attempts, labeled by outcome.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** `RecoveryManager.attemptConnection()` (recovery_manager.go)

**Interpretation:**
- `success`: Connection and handshake succeeded
- `failed_timeout`: Peer unreachable (network issue)
- `failed_handshake`: Handshake protocol error
- `failed_cert`: Peer certificate invalid

**Operator Action:**
- High `failed_timeout`: Network connectivity issues
- High `failed_handshake`: Protocol version mismatch
- High `failed_cert`: Unauthorized peers or revocations

#### 2.4 Recovery State

**Metric:** `meshx_recovery_active{state="inactive|active"}`

**Type:** Gauge

**Description:** Recovery state (0 = inactive, 1 = active).

**Cardinality:** 1 (no labels, binary value)

**Instrumentation Point:** `RecoveryManager.recoveryActive` (recovery_manager.go)

**Interpretation:**
- 0: Normal operation (sufficient peers)
- 1: Recovery in progress (peer count below threshold)

**Operator Action:**
- Prolonged active state: Investigate network health
- Frequent transitions: Network instability or churn

#### 2.5 Recovery Budget Consumption

**Metric:** `meshx_recovery_budget_consumed{type="attempts|cycles"}`

**Type:** Counter

**Description:** Recovery budget consumption.

**Cardinality:** 2 labels (bounded)

**Instrumentation Point:** `RecoveryManager` budget tracking (recovery_manager.go)

**Interpretation:**
- `attempts`: Connection attempts consumed
- `cycles`: Recovery cycles consumed

**Operator Action:**
- Budget exhaustion: Manual intervention required
- Frequent exhaustion: Consider increasing budgets or diagnosing network

---

### Category 3: Cache & Data Structure Metrics

#### 3.1 Peer Cache Operations

**Metric:** `meshx_peer_cache_operations_total{operation="hit|miss|add|evict|save|load"}`

**Type:** Counter

**Description:** Persistent peer cache operations.

**Cardinality:** 6 labels (bounded)

**Instrumentation Point:** `PeerCache` methods (peer_cache.go)

**Interpretation:**
- `hit`: Cached peer found (fast recovery)
- `miss`: Cached peer not found
- `add`: Peer added to cache
- `evict`: Peer evicted (TTL or LRU)
- `save`: Cache persisted to disk
- `load`: Cache loaded from disk

**Operator Action:**
- Low hit rate: Cache not persisting correctly or high churn
- Save/load errors: Disk issues or encryption key problems

#### 3.2 Suggestion Cache Operations

**Metric:** `meshx_suggestion_cache_operations_total{operation="add|reject_invalid|reject_rate_limit|reject_stale"}`

**Type:** Counter

**Description:** Suggestion cache operations.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** `SuggestionCache.Add()` (suggestion_cache.go)

**Interpretation:**
- `add`: Suggestion added to cache
- `reject_invalid`: Suggestion validation failed
- `reject_rate_limit`: Source rate limit exceeded
- `reject_stale`: Suggestion expired (TTL)

**Operator Action:**
- High `reject_invalid`: Malicious peers or bugs
- High `reject_rate_limit`: Potential spam attack
- High `reject_stale`: TTL too short or network delays

#### 3.3 Suggestion Quality

**Metric:** `meshx_suggestion_quality{source="self|neighbor",quality_bin="high|medium|low"}`

**Type:** Gauge (histogram buckets)

**Description:** Distribution of suggestion quality scores.

**Cardinality:** 6 labels (2 × 3 = bounded)

**Instrumentation Point:** `SuggestionQuality.Score()` (peer_suggestion.go)

**Interpretation:**
- `high`: Score ≥ 0.7 (good suggestions)
- `medium`: Score ≥ 0.3 and < 0.7
- `low`: Score < 0.3 (poor suggestions, penalized)

**Operator Action:**
- Many low-quality sources: Possible malicious peers

#### 3.4 Cache Sizes

**Metric:** `meshx_cache_size{cache="identity|peer|suggestion"}`

**Type:** Gauge

**Description:** Current size of various caches.

**Cardinality:** 3 labels (bounded)

**Instrumentation Point:** Cache `.Size()` methods

**Interpretation:**
- Values approaching max: Consider increasing limits
- Sudden drops: Mass evictions (investigate cause)

**Operator Action:**
- Monitor for unexpected patterns
- Correlate with other metrics (evictions, churn)

---

### Category 4: Protocol & Message Metrics

#### 4.1 Message Processing

**Metric:** `meshx_messages_processed_total{type="gossip|control_plane|recovery|profile_hint",result="success|denied|error"}`

**Type:** Counter

**Description:** Message processing outcomes.

**Cardinality:** 12 labels (4 × 3 = bounded)

**Instrumentation Point:** Enforcement guards (gossip_enforcement.go, recovery_protocol.go)

**Interpretation:**
- `success`: Message processed successfully
- `denied`: Message rejected (session check failed)
- `error`: Message processing error

**Operator Action:**
- High `denied`: Possible attacks or misconfigurations
- High `error`: Protocol bugs or incompatibilities

#### 4.2 Encryption Operations

**Metric:** `meshx_encryption_operations_total{operation="encrypt|decrypt",result="success|error"}`

**Type:** Counter

**Description:** Message encryption/decryption operations.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** Session crypto functions (session_crypto.go)

**Interpretation:**
- `success`: Encryption/decryption succeeded
- `error`: Crypto failure (replay, auth tag, key issue)

**Operator Action:**
- High decrypt errors: Replay attacks or corrupted messages

---

### Category 5: Health & Diagnostics

#### 5.1 Node Health

**Metric:** `meshx_node_health{component="session_enforcement|recovery|gossip|dataplane"}`

**Type:** Gauge (0 = unhealthy, 1 = healthy)

**Description:** Per-component health status.

**Cardinality:** 4 labels (bounded)

**Instrumentation Point:** Component health checks

**Interpretation:**
- 1: Component operational
- 0: Component degraded or failed

**Operator Action:**
- Any 0 value: Investigate component-specific logs

#### 5.2 Enforcement Enabled

**Metric:** `meshx_enforcement_enabled{type="session|recovery"}`

**Type:** Gauge (0 = disabled, 1 = enabled)

**Description:** Enforcement subsystem status.

**Cardinality:** 2 labels (bounded)

**Instrumentation Point:** Node initialization

**Interpretation:**
- Should always be 1 in production
- 0 indicates misconfiguration

**Operator Action:**
- 0 value: CRITICAL - enforcement disabled, investigate immediately

#### 5.3 Configuration Validation

**Metric:** `meshx_config_valid{subsystem="session|recovery|cache"}`

**Type:** Gauge (0 = invalid, 1 = valid)

**Description:** Configuration validation status.

**Cardinality:** 3 labels (bounded)

**Instrumentation Point:** Node initialization

**Interpretation:**
- 1: Configuration valid
- 0: Configuration invalid (node may not start correctly)

**Operator Action:**
- 0 value: Review configuration, check logs for details

---

## Instrumentation Strategy

### Instrumentation Points

**Session Enforcement (session_guard.go):**
```go
func (sg *SessionGuard) AdmitSession(peerID NodeID, sessionKey [32]byte) (*GuardedSession, error) {
    // BEFORE admission logic
    metrics.Increment("meshx_session_admission_total", labels{"decision": "attempt"})

    // ... existing logic ...

    if decision != AdmitSession {
        // AFTER denial
        metrics.Increment("meshx_session_admission_total", labels{"decision": decisionLabel(decision)})
        return nil, err
    }

    // AFTER success
    metrics.Increment("meshx_session_admission_total", labels{"decision": "admit"})
    metrics.Set("meshx_active_sessions", sg.ActiveSessionCount())
    return session, nil
}
```

**Recovery Manager (recovery_manager.go):**
```go
func (rm *RecoveryManager) executeRecoveryCycle() bool {
    // BEFORE cycle
    metrics.Increment("meshx_recovery_cycles_total", labels{"approach": "starting"})

    // ... existing logic ...

    if success {
        // AFTER success
        metrics.Increment("meshx_recovery_attempts_total", labels{"result": "success"})
        return true
    }

    // AFTER failure
    metrics.Increment("meshx_recovery_attempts_total", labels{"result": "failure"})
    return false
}
```

**Enforcement Guards (gossip_enforcement.go):**
```go
func (g *GossipEnforcementGuard) CheckGossipMessage(peerID NodeID) error {
    // BEFORE check
    metrics.Increment("meshx_messages_processed_total", labels{"type": "gossip", "result": "attempt"})

    decision := g.sessionGuard.CheckSession(peerID)

    if decision != AdmitSession {
        // AFTER denial
        metrics.Increment("meshx_messages_processed_total", labels{"type": "gossip", "result": "denied"})
        return fmt.Errorf("session check failed")
    }

    // AFTER success
    metrics.Increment("meshx_messages_processed_total", labels{"type": "gossip", "result": "success"})
    return nil
}
```

### Metric Emission Pattern

**Standard Pattern:**
```go
func emitMetric(name string, value interface{}, labels map[string]string) {
    if err := metrics.Record(name, value, labels); err != nil {
        // Fire-and-forget: log but do NOT propagate
        logger.Debug("metric emission failed",
            zap.String("metric", name),
            zap.Error(err))
    }
}
```

**No exceptions.** Metric failures NEVER affect enforcement.

---

## Operator-Facing Diagnostics

### Health Check Endpoint

**Endpoint:** `/health`

**Response Format:**
```json
{
  "status": "healthy|degraded|unhealthy",
  "timestamp": "2026-01-27T20:00:00Z",
  "components": {
    "session_enforcement": {
      "status": "healthy",
      "active_sessions": 12,
      "enforcement_enabled": true
    },
    "recovery": {
      "status": "healthy",
      "active": false,
      "cached_peers": 45
    },
    "gossip": {
      "status": "healthy",
      "connected_peers": 8
    }
  }
}
```

**Security:**
- No peer IDs exposed
- No network topology information
- Aggregate counts only
- Rate limited (max 1 req/sec per IP)

### Metrics Endpoint

**Endpoint:** `/metrics` (Prometheus format)

**Response Format:**
```
# HELP meshx_session_admission_total Total session admission attempts
# TYPE meshx_session_admission_total counter
meshx_session_admission_total{decision="admit"} 1234
meshx_session_admission_total{decision="deny_no_cert"} 45
meshx_session_admission_total{decision="deny_expired"} 12

# HELP meshx_active_sessions Current number of active sessions
# TYPE meshx_active_sessions gauge
meshx_active_sessions 8

# ... (all other metrics)
```

**Security:**
- No high-cardinality labels
- No peer identifiers
- Rate limited (max 1 req/sec per IP)
- Optional authentication (bearer token)

### Debug Logs

**Log Levels:**
- **ERROR**: Enforcement failures, critical issues
- **WARN**: Denials, suspicious behavior
- **INFO**: State transitions, recovery events
- **DEBUG**: Detailed diagnostics (disabled in production)

**Example:**
```
INFO: Session admission denied (reason: expired certificate)
  peer_id: 0x1234...abcd (first 8 bytes only)
  cert_expiry: 2026-01-20T12:00:00Z
  current_time: 2026-01-27T20:00:00Z

WARN: Recovery failed (budget exhausted)
  attempts: 50/50
  cycles: 5/5
  last_error: "connection timeout"
  action: "manual intervention required"
```

**Security:**
- Truncated peer IDs (first 8 bytes only)
- No full network view
- Sensitive data redacted
- Debug logs disabled by default

---

## Documentation Requirements

### Operator Guide

**File:** `docs/OPERATOR_METRICS_GUIDE.md`

**Contents:**
1. Metric catalog (all metrics with descriptions)
2. Interpretation guidelines (what each metric means)
3. Alert recommendations (thresholds for warnings)
4. Troubleshooting workflows (metric → diagnosis → action)
5. What NOT to infer (limitations of metrics)

### Developer Guide

**File:** `docs/DEVELOPER_METRICS_GUIDE.md`

**Contents:**
1. How to add new metrics (patterns, constraints)
2. Instrumentation points (where to emit)
3. Testing metrics (validation)
4. Security review checklist (avoiding leakage)

### Metric Dictionary

**File:** `docs/METRIC_DICTIONARY.md`

**Contents:**
- Complete list of all metrics
- Type, cardinality, interpretation
- Prometheus query examples
- Grafana dashboard templates

---

## Testing Requirements

### Unit Tests

**File:** `core/node/metrics_test.go`

**Test Cases:**
1. Metric emission does not affect enforcement
2. Metric failures are logged but not propagated
3. Cardinality bounds enforced
4. No unbounded label values

### Integration Tests

**File:** `core/node/metrics_integration_test.go`

**Test Cases:**
1. Metrics correctly reflect session admissions/denials
2. Recovery metrics accurately track cycles/attempts
3. Cache metrics reflect actual operations
4. Health check endpoint returns correct status

### E2E Tests

**File:** `core/node/metrics_e2e_test.go`

**Test Cases:**
1. Full workflow: admission → enforcement → metrics
2. Recovery workflow: trigger → cycles → completion → metrics
3. Attack scenarios: metric behavior under stress
4. No metric leakage: verify no topology exposure

---

## Implementation Checklist

### Phase 1: Metrics Infrastructure (2-3 hours)
- [ ] Create metrics package (Prometheus client wrapper)
- [ ] Implement fire-and-forget emission
- [ ] Add bounded label validation
- [ ] Write unit tests

### Phase 2: Session Enforcement Instrumentation (2-3 hours)
- [ ] Add metrics to SessionGuard.AdmitSession()
- [ ] Add metrics to SessionGuard.CheckSession()
- [ ] Add metrics to SessionGuard.TerminateSession()
- [ ] Add metrics to PeerIdentityCache
- [ ] Write integration tests

### Phase 3: Recovery Instrumentation (2-3 hours)
- [ ] Add metrics to RecoveryManager
- [ ] Add metrics to RecoveryProtocol
- [ ] Add metrics to PeerCache
- [ ] Add metrics to SuggestionCache
- [ ] Write integration tests

### Phase 4: Health & Diagnostics (2-3 hours)
- [ ] Implement /health endpoint
- [ ] Implement /metrics endpoint
- [ ] Add rate limiting
- [ ] Add optional authentication
- [ ] Write E2E tests

### Phase 5: Documentation (2-3 hours)
- [ ] Write Operator Metrics Guide
- [ ] Write Developer Metrics Guide
- [ ] Write Metric Dictionary
- [ ] Create Grafana dashboard templates
- [ ] Create alert rule examples

### Phase 6: Testing & Validation (2-3 hours)
- [ ] Run all tests
- [ ] Validate no security impact
- [ ] Verify no behavioral changes
- [ ] Performance testing (overhead measurement)
- [ ] Code review

---

## Acceptance Criteria

Sprint 7 is DONE when:

1. ✅ All metrics implemented per catalog
2. ✅ All instrumentation points added
3. ✅ Health/metrics endpoints operational
4. ✅ All tests passing (unit, integration, E2E)
5. ✅ Documentation complete (operator, developer, dictionary)
6. ✅ Security review passed (no invariant violations)
7. ✅ Performance validated (metric overhead < 1%)
8. ✅ No behavioral changes confirmed

---

## Summary

Phase 8 Sprint 7 adds comprehensive observability to the MESHX network without changing any enforcement logic or introducing new attack surfaces.

**Key Principles:**
- Read-only observation
- Bounded cardinality
- Fire-and-forget emission
- No topology leakage
- No feedback loops

**Deliverables:**
- 30+ metrics across 5 categories
- Health/metrics endpoints
- Complete documentation
- Comprehensive tests

**Impact:**
- Operators can diagnose issues
- Security team can audit behavior
- Developers can debug problems
- All without weakening zero-trust

**Estimated Effort:** 12-18 hours (2-3 developer-days)

Sprint 7 preserves all invariants while making the system transparent and debuggable.
