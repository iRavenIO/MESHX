# Phase 11 — Implementation Plan

## Phase Scope

Phase 11 transitions the MESHX client from design specification to deployable binaries. The design documents (CLIENT_ECOSYSTEM, KEYS_AND_YUBIKEY, ARTIFACT_TYPES) define the complete behavioral contract. This plan implements that contract across 4 sprints.

**Code boundaries (inherited from Phase 10):**
- Phase 8 (`runtime/`, `bootstrap/`, `keystore/`) — READ-ONLY
- Phase 9 (`admin/`, `cmd/meshx-client/`) — READ-ONLY
- Phase 10 (`activation/`, `cli/meshx-admin/`) — READ-ONLY (frozen)
- Phase 11 — NEW CODE in: `client/node/`, `client/cli/meshx-activate/`, `client/docs/`

---

## Sprint 1: Node Identity & Certificate Store

**Goal:** Each node type has a persistent, role-bound identity that survives restarts.

### Deliverables

| File | Description |
|------|-------------|
| `node/identity.go` | Identity key management (generate, load, YubiKey stub, local keystore) |
| `node/certificate.go` | Certificate store: active cert, role binding, expiry tracking |
| `node/identity_test.go` | Tests for identity lifecycle |
| `node/certificate_test.go` | Tests for certificate operations |

### Design Constraints

- `NodeID = SHA-256(identityPub)[:16]` — deterministic, 16-byte identifier
- Role is declared at certificate issuance and **never changes** without revocation + re-issuance
- Identity key generation: if YubiKey present → PIV slot 9C; otherwise → encrypted local keystore
- Certificate store persists to disk (JSON, integrity-checked on load)
- On startup: if certificate missing or expired → explicit error, no silent fallback

### Acceptance Criteria

- [ ] Identity key generated and persisted (both YubiKey and local paths)
- [ ] NodeID derivation is deterministic and stable across restarts
- [ ] Certificate loaded, validated, and role-bound on startup
- [ ] Expired certificate produces explicit startup error
- [ ] Missing certificate produces explicit startup error
- [ ] All tests pass with `-race`

---

## Sprint 2: Role-Enforced Runtime Skeleton

**Goal:** Each client type runs its role-bounded behavior. Cross-role actions fail at compile time or early runtime check.

### Deliverables

| File | Description |
|------|-------------|
| `node/client.go` | End User client — session initiator, no relay, no egress |
| `node/relay.go` | Relay node — hop-level forwarding, TTL management |
| `node/exit.go` | Exit node — egress with audit-gated fail-closed |
| `node/observer.go` | Observer — read-only snapshot consumer with staleness tracking |
| `node/role_test.go` | Tests for role enforcement boundaries |

### Design Constraints

- Each role file exports a single `Run(ctx, identity, cert)` entry point
- Role enforcement: relay cannot egress; client cannot relay; exit cannot skip audit
- Exit node: `audit_log.writable == false` → immediate stop, CRITICAL status, no fallback
- Observer: every snapshot tagged with `TakenAt`; staleness threshold configurable (default 5 min); threshold cannot be set to infinity
- No role file imports another role's package — structural isolation

### Acceptance Criteria

- [ ] Each role starts and runs its bounded behavior
- [ ] Client cannot invoke relay or egress code paths
- [ ] Relay cannot invoke egress code paths
- [ ] Exit stops immediately when audit becomes unwritable
- [ ] Observer displays staleness warning when threshold exceeded
- [ ] All tests pass with `-race`

---

## Sprint 3: Activation Integration & CLI

**Goal:** Nodes consume Phase 10 activation pipeline. `meshx-activate` CLI binary is functional and tested.

### Deliverables

| File | Description |
|------|-------------|
| `cli/meshx-activate/main.go` | Standalone CLI: ingest, activate, status, remove-old-key |
| `cli/meshx-activate/main_test.go` | Tests for all CLI commands |
| `node/activation_bridge.go` | Bridge: connects Phase 10 IngestionPipeline to node certificate store |

### Design Constraints

- `meshx-activate ingest <file>` — runs 6-stage pipeline, stages artifact
- `meshx-activate activate <hash> --operator <id>` — explicit activation with operator identity declaration
- `meshx-activate status [--json]` — shows staged and activated artifacts
- `meshx-activate remove-old-key <hex> --operator <id>` — explicit old key retirement after grace
- All commands are offline. No network access. No background processes.
- Activation bridge: when a CERT_ISSUANCE is activated, updates the local certificate store
- When a CERT_REVOCATION is activated, adds to local revocation set (persisted)

### Acceptance Criteria

- [ ] Ingest command runs full 6-stage pipeline and stages artifact
- [ ] Activate command applies staged artifact to node state
- [ ] Status command shows current staged/activated state
- [ ] Remove-old-key command retires key after grace validation
- [ ] Activation of CERT_ISSUANCE updates certificate store
- [ ] Activation of CERT_REVOCATION updates revocation set
- [ ] All commands produce JSON or human-readable output
- [ ] All tests pass with `-race`

---

## Sprint 4: Pilot Test Harness & Validation

**Goal:** End-to-end validation of the complete Phase 11 system under realistic operator workflows.

### Deliverables

| File | Description |
|------|-------------|
| `node/e2e_test.go` | Multi-role integration tests |
| `docs/PHASE_11_COMPLETION_REPORT.md` | Phase completion report |

### Test Scenarios

| Test | Scenario | Validates |
|------|----------|-----------|
| `FullNodeBootstrap` | Admin issues cert → node ingests → activates → starts role | Complete bootstrap workflow |
| `RoleIsolation` | Attempt cross-role operations (client relay, relay egress) | Structural enforcement |
| `RevocationPropagation` | Issue → operate → revoke → verify rejection | Revocation lifecycle |
| `RotationE2E` | Full rotation: old signs intent → new signs bridge → activate → old key retired | Key rotation correctness |
| `ExitFailClosed` | Exit node with simulated audit failure → verify egress stops | Fail-closed rule |
| `ObserverStaleness` | Observer with delayed snapshots → verify staleness warning | Staleness tracking |
| `PartialActivation` | Two nodes, same revocation artifact, different activation timing | Trust isolation |

### Acceptance Criteria

- [ ] All 7 integration scenarios pass
- [ ] Zero race conditions under `-race`
- [ ] Performance baseline documented (key operations, activation latency)
- [ ] Completion report written and committed

---

## Risk Register

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| YubiKey PIV library unavailable in Go | Medium | High | Abstract YubiKey behind interface; stub for tests; real driver added when library confirmed |
| Phase 8 SessionGuard interface mismatch | Low | High | Sprint 2 reads Phase 8 interfaces before coding; fail fast if incompatible |
| Persistent store format conflicts with future phases | Medium | Medium | Use versioned JSON with schema version field; migrations forward-only |
| Test flakiness from timing (staleness, grace period) | Medium | Low | All time-dependent tests use injectable clock |

---

## Go/No-Go Checklist (per sprint)

Before advancing to the next sprint, all of the following must be true:

- [ ] All tests in the sprint pass with `go test -race ./...`
- [ ] No new imports from Phase 8 or Phase 9 packages that modify state
- [ ] Code boundaries respected (Phase 8/9/10 remain read-only)
- [ ] Security properties from design docs are verified by tests (not just asserted)
- [ ] Commit message references sprint and phase
- [ ] No TODO comments left in production code

---

## Phase Completion Criteria

Phase 11 is complete when:

1. All 4 sprints delivered, tested, and verified
2. All integration tests pass with zero race conditions
3. Code boundaries verified (Phase 8/9/10 untouched)
4. Completion report written
5. All design document promises are implemented or explicitly deferred with rationale
6. Commits pushed to origin/main
