# MESHX Deployment Readiness Checklist

**Version**: 1.0 (Gen 1)
**Date**: 2026-01-26
**Status**: Phase Y - Operator Readiness

---

## PURPOSE

This checklist defines the **mandatory verification steps** required before deploying MESHX to real-world operators in Phase Z. This is a **Go/No-Go gate** — deployment MUST NOT proceed unless ALL items are verified.

**Audience**: System maintainers, admin operators, deployment engineers

**Verification Principle**: Every item is binary (PASS/FAIL), verifiable, and has clear acceptance criteria.

---

## VERIFICATION STAGES

1. **Code Freeze Verification** - Design and implementation locked
2. **System Validation** - Behavioral guarantees proven
3. **Security Audit** - No critical vulnerabilities
4. **Operational Readiness** - Operators can deploy and maintain
5. **Legal & Policy Review** - Compliance and risk assessment
6. **Phase Z Prerequisites** - Infrastructure ready for real-world deployment

---

## STAGE 1: CODE FREEZE VERIFICATION

### 1.1 Design Lock-In Complete

**Acceptance Criteria**:
- [ ] `docs/DESIGN_LOCKIN.md` exists and is complete
- [ ] All wire formats marked FROZEN (AdminUpdate, Hello, Chunk, etc.)
- [ ] All state machines documented and frozen
- [ ] All cryptographic primitives locked (Ed25519, X25519, ChaCha20-Poly1305, HKDF-SHA256)
- [ ] Generation 1 boundary clearly defined (Protocol version 0x0001)
- [ ] Breaking changes require Gen 2 (0x0002) documented

**Verification Method**:
```bash
# Verify DESIGN_LOCKIN.md exists and contains required sections
grep -q "FROZEN WIRE FORMATS" docs/DESIGN_LOCKIN.md
grep -q "FROZEN STATE MACHINES" docs/DESIGN_LOCKIN.md
grep -q "GENERATION 1 BOUNDARY" docs/DESIGN_LOCKIN.md
```

**Owner**: System Architect
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 1.2 Protocol Version Enforcement

**Acceptance Criteria**:
- [ ] All messages include `Proto` field (uint16)
- [ ] Protocol version 0x0001 hardcoded in Gen 1 code
- [ ] Version mismatch detection implemented (reject unknown versions)
- [ ] Test coverage: version mismatch scenarios

**Verification Method**:
```bash
# Verify protocol version constants exist
grep -r "const ProtocolVersion.*0x0001" internal/

# Verify version check in handshake
grep -r "VerifyProtocolVersion" internal/membership/

# Run version mismatch test
go test -v -run TestHandshake_VersionMismatch ./internal/membership/
```

**Owner**: Protocol Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 1.3 No Unstable Features

**Acceptance Criteria**:
- [ ] No feature flags in production code
- [ ] No experimental protocols enabled
- [ ] No debug-only code paths in release builds
- [ ] All TODOs resolved or documented as future work (Gen 2)

**Verification Method**:
```bash
# Check for feature flags
! grep -r "EXPERIMENTAL" internal/ cmd/
! grep -r "feature.*flag" internal/ cmd/

# Check for unresolved critical TODOs
! grep -r "TODO.*CRITICAL" internal/ cmd/
```

**Owner**: Release Manager
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## STAGE 2: SYSTEM VALIDATION

### 2.1 Validation Package Complete

**Acceptance Criteria**:
- [ ] `docs/VALIDATION.md` exists and is complete
- [ ] System model documented (4 roles, trust boundaries)
- [ ] Threat model defined (in-scope vs. out-of-scope)
- [ ] 7 invariants documented with enforcement evidence
- [ ] Failure behavior matrix complete (S1-S5 scenarios)
- [ ] Phase X evidence included (100% pass rate)

**Verification Method**:
```bash
# Verify VALIDATION.md exists and contains required sections
grep -q "SYSTEM MODEL" docs/VALIDATION.md
grep -q "THREAT MODEL" docs/VALIDATION.md
grep -q "BEHAVIORAL GUARANTEES" docs/VALIDATION.md
grep -q "FAILURE BEHAVIOR MATRIX" docs/VALIDATION.md
```

**Owner**: Validation Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 2.2 Phase X Chaos Tests Pass

**Acceptance Criteria**:
- [ ] All 18 chaos scenarios (S1-S5 + variants) pass with ZERO critical violations
- [ ] S1 (Internet Flapping): 45-91s recovery, auto-recovery verified
- [ ] S2 (Long Partition): STALE detection, gossip resync <90s
- [ ] S3 (Gossip Attack): P0 priority maintained, queues bounded
- [ ] S4 (Seed Failure): Bootstrap succeeds with 2/5 seeds
- [ ] S5 (Soak Test): No leaks (≤2.5x memory, ≤2x goroutines)
- [ ] CI mode (10min) passes
- [ ] Extended mode (72h, optional) passes

**Verification Method**:
```bash
cd tools/chaos
export CHAOS_CI_MODE=1
./run_phase_x.sh > chaos_results.txt 2>&1

# Verify all tests passed
grep "PASS" chaos_results.txt | wc -l  # Should be 18
! grep "FAIL" chaos_results.txt        # Should be empty
! grep "CRITICAL VIOLATION" chaos_results.txt
```

**Owner**: QA Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 2.3 Invariants Enforced

**Acceptance Criteria**:
- [ ] Invariant engine integrated into node runtime
- [ ] All 7 invariants enabled in production builds
- [ ] Violation detection working (unit tests verify)
- [ ] Metrics exposed (`meshx_invariant_violations_total` exists)
- [ ] Alerting configured (violations > 0 triggers alert)

**Verification Method**:
```bash
# Verify invariant engine integration
grep -r "invariants.Check" internal/

# Run invariant unit tests
go test -v ./internal/invariants/... | grep -E "PASS|FAIL"

# Verify all tests pass
go test ./internal/invariants/... && echo "PASS" || echo "FAIL"
```

**Owner**: Reliability Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 2.4 Integration Tests Pass

**Acceptance Criteria**:
- [ ] 3-node chain (Client → Relay → Exit) test passes
- [ ] Multi-path test (2+ paths to Exit) passes
- [ ] Revocation propagation test passes
- [ ] Partition heal test passes
- [ ] Bootstrap from cold state test passes

**Verification Method**:
```bash
# Run integration tests
go test -v -timeout 30m ./test/integration/... > integration_results.txt 2>&1

# Verify all passed
! grep "FAIL" integration_results.txt
grep "PASS" integration_results.txt | wc -l  # Should be ≥5
```

**Owner**: Integration Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## STAGE 3: SECURITY AUDIT

### 3.1 Cryptographic Primitives Review

**Acceptance Criteria**:
- [ ] Ed25519 usage reviewed (identity, signatures)
- [ ] X25519 usage reviewed (E2E Diffie-Hellman)
- [ ] ChaCha20-Poly1305 usage reviewed (AEAD)
- [ ] HKDF-SHA256 usage reviewed (key derivation)
- [ ] No custom crypto (all standard library or vetted libraries)
- [ ] Key material never logged or exposed

**Verification Method**:
```bash
# Verify only approved crypto primitives used
grep -r "crypto/ed25519" internal/
grep -r "golang.org/x/crypto/chacha20poly1305" internal/
grep -r "golang.org/x/crypto/hkdf" internal/

# Verify no custom crypto
! grep -r "// custom.*crypt" internal/
! grep -r "homebrew.*encrypt" internal/
```

**Owner**: Security Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 3.2 Authentication Boundary Audit

**Acceptance Criteria**:
- [ ] No unauthenticated sessions accepted (Invariant 6 enforced)
- [ ] Identity binding verified (NodeID = SHA-256(PublicKey))
- [ ] Revocation enforced immediately (session closed on revoke)
- [ ] No signature bypass (all updates verified)
- [ ] Test coverage: unauthorized node rejection

**Verification Method**:
```bash
# Run auth boundary tests
go test -v -run TestAuth ./internal/membership/...

# Verify invariant 6 enforcement
grep -r "AUTH_BOUNDARY" internal/invariants/

# Check revocation handling
go test -v -run TestRevocation ./internal/controlplane/...
```

**Owner**: Security Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 3.3 Vulnerability Scan

**Acceptance Criteria**:
- [ ] No HIGH or CRITICAL severity vulnerabilities in dependencies
- [ ] `go list -m -json all | nancy sleuth` passes (or equivalent)
- [ ] Static analysis (`go vet`, `golangci-lint`) passes with zero errors
- [ ] No hardcoded secrets in codebase (keys, passwords)

**Verification Method**:
```bash
# Dependency vulnerability scan
go list -m -json all | nancy sleuth

# Static analysis
go vet ./...
golangci-lint run ./...

# Secret scan
! grep -r "BEGIN.*PRIVATE KEY" .
! grep -r "password.*=" internal/ cmd/ | grep -v "_test.go"
```

**Owner**: Security Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 3.4 Fuzzing Coverage

**Acceptance Criteria**:
- [ ] Wire format parsers fuzzed (AdminUpdate, Hello, Chunk)
- [ ] Minimum 10,000 iterations per fuzzer
- [ ] No crashes, panics, or infinite loops detected
- [ ] Fuzzing artifacts reviewed (corpus saved)

**Verification Method**:
```bash
# Run fuzz tests (requires Go 1.18+)
go test -fuzz=FuzzAdminUpdate -fuzztime=30s ./internal/controlplane/
go test -fuzz=FuzzHello -fuzztime=30s ./internal/membership/
go test -fuzz=FuzzChunk -fuzztime=30s ./internal/dataplane/

# Verify no crashes
! grep "panic" testdata/fuzz/*/
```

**Owner**: Security Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## STAGE 4: OPERATIONAL READINESS

### 4.1 Operator Documentation Complete

**Acceptance Criteria**:
- [ ] `docs/ROLES_CLIENT.md` complete (hardware, network, config)
- [ ] `docs/ROLES_RELAY.md` complete (uptime expectations, legal)
- [ ] `docs/ROLES_EXIT.md` complete (abuse handling, privacy)
- [ ] `docs/OPERATOR_RUNBOOK.md` complete (troubleshooting, diagnostics)
- [ ] Quick start guide (`QUICKSTART_PHASE_X.md`) complete

**Verification Method**:
```bash
# Verify all operator docs exist and are non-empty
test -s docs/ROLES_CLIENT.md
test -s docs/ROLES_RELAY.md
test -s docs/ROLES_EXIT.md
test -s docs/OPERATOR_RUNBOOK.md
test -s QUICKSTART_PHASE_X.md
```

**Owner**: Technical Writer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 4.2 Diagnostic Tools Functional

**Acceptance Criteria**:
- [ ] `meshx-diag dump state` works (outputs JSON)
- [ ] `meshx-diag why degraded` works (explains staleness)
- [ ] `meshx-diag paths` works (shows path cache)
- [ ] `meshx-diag flows` works (shows active flows)
- [ ] `meshx-diag neighbors` works (shows neighbor list)
- [ ] All commands documented in `meshx-diag --help`

**Verification Method**:
```bash
# Build and test diagnostic CLI
go build -o meshx-diag ./cmd/meshx-diag/

# Test each command (requires running node or mock)
./meshx-diag --help | grep -E "dump|why|paths|flows|neighbors"
```

**Owner**: Diagnostics Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 4.3 Monitoring & Metrics

**Acceptance Criteria**:
- [ ] Prometheus metrics endpoint `/metrics` exposed
- [ ] Critical metrics exist:
  - `meshx_neighbor_count`
  - `meshx_staleness_state`
  - `meshx_active_flows`
  - `meshx_invariant_violations_total`
  - `meshx_queue_depth{queue="gossip|retry|zombie"}`
- [ ] Sample Grafana dashboard exists (`deployments/grafana/`)
- [ ] Alerting rules defined (`deployments/prometheus/alerts.yml`)

**Verification Method**:
```bash
# Build and run node, check metrics endpoint
go build -o meshx-relay ./cmd/relay/
# (Start node with test config)
curl http://localhost:9090/metrics | grep meshx_neighbor_count

# Verify dashboard exists
test -s deployments/grafana/meshx-dashboard.json

# Verify alert rules exist
test -s deployments/prometheus/alerts.yml
```

**Owner**: SRE Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 4.4 Deployment Automation

**Acceptance Criteria**:
- [ ] Docker images build successfully (client, relay, exit)
- [ ] Kubernetes Helm charts validate (`helm lint` passes)
- [ ] Systemd service files exist and are valid
- [ ] CI/CD pipeline configured (`.github/workflows/`)
- [ ] Deployment tested in staging environment

**Verification Method**:
```bash
# Build Docker images
docker build -f deployments/relay/Dockerfile -t meshx-relay:test .
docker build -f deployments/exit/Dockerfile -t meshx-exit:test .
docker build -f deployments/client/Dockerfile -t meshx-client:test .

# Validate Helm charts
helm lint deployments/relay/helm/
helm lint deployments/exit/helm/

# Verify systemd service files
systemd-analyze verify deployments/relay/meshx-relay.service
```

**Owner**: DevOps Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## STAGE 5: LEGAL & POLICY REVIEW

### 5.1 Privacy Policy Documented

**Acceptance Criteria**:
- [ ] Client privacy expectations documented (ROLES_CLIENT.md)
- [ ] Relay content-blindness documented (ROLES_RELAY.md)
- [ ] Exit logging policy documented (ROLES_EXIT.md)
- [ ] No PII storage (user identities never logged)
- [ ] Data retention policies defined (7-30 days max)

**Verification Method**:
```bash
# Verify privacy sections exist
grep -q "Privacy" docs/ROLES_CLIENT.md
grep -q "Content Visibility" docs/ROLES_RELAY.md
grep -q "Privacy Responsibilities" docs/ROLES_EXIT.md
grep -q "Data Retention" docs/ROLES_EXIT.md
```

**Owner**: Legal Counsel
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 5.2 Abuse Handling Procedures

**Acceptance Criteria**:
- [ ] Exit abuse contact email documented
- [ ] Abuse complaint flow documented (ROLES_EXIT.md)
- [ ] Template responses prepared (DMCA, spam, etc.)
- [ ] Rate limiting and port blocking implemented (SMTP 25)
- [ ] Operator training materials prepared

**Verification Method**:
```bash
# Verify abuse sections exist
grep -q "Abuse Handling" docs/ROLES_EXIT.md
grep -q "abuse_contact" deployments/exit/config.yaml

# Verify port blocking config
grep -q "blocked_ports.*25" deployments/exit/config.yaml
```

**Owner**: Abuse Response Team
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 5.3 Legal Jurisdiction Review

**Acceptance Criteria**:
- [ ] Safe Harbor / intermediary liability documented
- [ ] Recommended jurisdictions listed (US, EU, etc.)
- [ ] Prohibited jurisdictions identified (if any)
- [ ] Legal counsel consulted (jurisdiction-specific)
- [ ] Transparency report template prepared (optional)

**Verification Method**:
```bash
# Verify legal sections exist
grep -q "Legal.*Liability" docs/ROLES_EXIT.md
grep -q "Jurisdiction" docs/ROLES_EXIT.md
```

**Owner**: Legal Counsel
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## STAGE 6: PHASE Z PREREQUISITES

### 6.1 Admin Tooling Ready

**Acceptance Criteria**:
- [ ] `admin-tool keygen` works (generates Ed25519 key)
- [ ] `admin-tool add-node` works (signs AddNode updates)
- [ ] `admin-tool revoke-node` works (signs RevokeNode updates)
- [ ] `admin-tool sign-batch` works (signs SUH batches)
- [ ] `admin-tool rotate-key` works (signs AdminKeyRotation)
- [ ] All commands documented in `admin-tool --help`

**Verification Method**:
```bash
# Build admin tool
go build -o admin-tool ./cmd/admin-tool/

# Test keygen
./admin-tool keygen --output /tmp/test-admin.key
test -s /tmp/test-admin.key

# Test add-node
./admin-tool add-node --key /tmp/test-admin.key \
  --node-id 0000000000000000000000000000000000000000000000000000000000000001 \
  --role relay --out /tmp/add-node.json
test -s /tmp/add-node.json
```

**Owner**: Admin Tooling Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 6.2 Bootstrap Infrastructure

**Acceptance Criteria**:
- [ ] Minimum 3 seed Relays identified and configured
- [ ] Seed Relays geographically distributed (3+ regions)
- [ ] Seed Relays diversity tags assigned (ASN, region)
- [ ] Seed list published (in admin AddNode updates)
- [ ] Bootstrap snapshot endpoint tested

**Verification Method**:
```bash
# Verify seed list exists and has ≥3 entries
grep -c "seeds:" deployments/*/config.yaml  # Should be ≥3

# Test bootstrap snapshot
curl http://seed-relay-1.example.com:443/bootstrap/snapshot
```

**Owner**: Infrastructure Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 6.3 Initial Node Set

**Acceptance Criteria**:
- [ ] Minimum 1 Admin identity generated
- [ ] Minimum 3 Relay nodes authorized (AddNode updates signed)
- [ ] Minimum 1 Exit node authorized
- [ ] Minimum 1 Client node authorized (for testing)
- [ ] All nodes configured with correct seed list
- [ ] All nodes verified in staging environment

**Verification Method**:
```bash
# Verify AddNode updates exist for initial nodes
ls -1 deployments/admin/initial-nodes/*.json | wc -l  # Should be ≥5

# Verify signatures valid
for f in deployments/admin/initial-nodes/*.json; do
  ./admin-tool verify --update $f --admin-key <pubkey> || echo "FAIL: $f"
done
```

**Owner**: Deployment Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 6.4 Monitoring Infrastructure

**Acceptance Criteria**:
- [ ] Prometheus server deployed (collects metrics from all nodes)
- [ ] Grafana dashboards deployed (MESHX overview, per-role)
- [ ] Alertmanager configured (sends alerts to operator team)
- [ ] Critical alerts defined:
  - Invariant violations > 0
  - Relay uptime < 99.5%
  - Gossip queue depth > 90%
  - Exit bandwidth > 90%
- [ ] Alert delivery tested (test alert received)

**Verification Method**:
```bash
# Verify Prometheus scraping nodes
curl http://prometheus:9090/api/v1/targets | jq '.data.activeTargets | length'

# Verify Grafana dashboards exist
curl http://grafana:3000/api/dashboards/db/meshx-overview

# Test alert
curl -X POST http://alertmanager:9093/api/v1/alerts -d '[{"labels":{"alertname":"TestAlert"}}]'
```

**Owner**: SRE Engineer
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

### 6.5 Incident Response Plan

**Acceptance Criteria**:
- [ ] On-call rotation defined (24/7 coverage)
- [ ] Incident playbooks prepared:
  - Invariant violation response
  - Partition heal procedure
  - Compromised node response
  - Admin key compromise procedure
- [ ] Contact tree published (escalation paths)
- [ ] Post-mortem template prepared

**Verification Method**:
```bash
# Verify incident docs exist
test -s docs/INCIDENT_RESPONSE.md
grep -q "Invariant Violation" docs/INCIDENT_RESPONSE.md
grep -q "Admin Key Compromise" docs/INCIDENT_RESPONSE.md
```

**Owner**: Incident Response Lead
**Status**: ⬜ Not Verified | ✅ PASS | ❌ FAIL

---

## GO/NO-GO DECISION

**Deployment to Phase Z is APPROVED if and only if**:

- ✅ **ALL** items in Stage 1 (Code Freeze) are PASS
- ✅ **ALL** items in Stage 2 (System Validation) are PASS
- ✅ **ALL** items in Stage 3 (Security Audit) are PASS
- ✅ **ALL** items in Stage 4 (Operational Readiness) are PASS
- ✅ **ALL** items in Stage 5 (Legal & Policy) are PASS
- ✅ **ALL** items in Stage 6 (Phase Z Prerequisites) are PASS

**If ANY item is FAIL**:
- ❌ Deployment is BLOCKED
- 🔧 Remediation plan required
- 🔁 Re-verification after fixes

---

## SIGN-OFF

| Role | Name | Date | Signature |
|------|------|------|-----------|
| **System Architect** | | | |
| **Security Engineer** | | | |
| **QA Lead** | | | |
| **Legal Counsel** | | | |
| **Release Manager** | | | |

**Final Approval**: ___________________________ (Admin Operator)

**Deployment Date**: ___________________________

---

## VERIFICATION LOG

Use this section to record verification results:

```
DATE       | ITEM  | RESULT | VERIFIER | NOTES
-----------|-------|--------|----------|------------------------
2026-01-26 | 1.1   | PASS   | Alice    | DESIGN_LOCKIN.md complete
2026-01-26 | 2.2   | PASS   | Bob      | All 18 chaos tests pass
...
```

---

**END OF DEPLOYMENT READINESS CHECKLIST**

This checklist is the final gate before Phase Z deployment. Do not bypass any item.
Deployment to real-world operators without full verification is unsafe and undermines
the integrity of the MESHX network.
