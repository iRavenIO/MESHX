# MESHX — Project Completion & Release Readiness Report

**Date:** 2026-01-28
**Prepared by:** Phase 11 Implementation Review
**Scope:** Client ecosystem (Phases 8–11), all installers, CLIs, and operator tooling

---

## Part 1 — Complete Status Report

### 1.1 Repository Map (Truth Table)

| Phase | Sprint | Scope | Code Paths | Test Files | Docs | Commit | Status |
|-------|--------|-------|-----------|------------|------|--------|--------|
| 8 | — | Core Network (runtime, bootstrap, keystore) | `runtime/*.go`, `bootstrap/*.go`, `keystore/*.go` | `runtime/runtime_test.go`, `bootstrap/bundle_test.go`, `keystore/storage_test.go` | — | (pre-11) | Frozen |
| 9 | — | Client & Operator Surface (admin panel, action intents, signer) | `admin/*.go`, `cert/lifecycle.go`, `cmd/meshx-client/main.go` | `admin/action_test.go`, `admin/panel_test.go` | `PHASE_9_SPRINT_4_COMPLETION_REPORT.md` | (pre-11) | Frozen |
| 10 | — | Operational Readiness (activation pipeline, CLI, rotation) | `activation/*.go`, `cli/meshx-admin/*.go` | `activation/ingest_test.go`, `activation/rotation_test.go`, `activation/e2e_test.go`, `cli/meshx-admin/main_test.go` | `PHASE_10_COMPLETION_REPORT.md` | (pre-11) | Frozen |
| 11 | Design | Client ecosystem architecture, key hierarchy, artifact taxonomy | `docs/PHASE_11_*.md` (6 files) | — | `PHASE_11_CLIENT_ECOSYSTEM.md`, `PHASE_11_KEYS_AND_YUBIKEY.md`, `PHASE_11_ARTIFACT_TYPES.md`, `PHASE_11_IMPLEMENTATION_PLAN.md`, `PHASE_11_DESIGN_SUMMARY.md` | `08f52a9` | Frozen |
| 11 | 1 | Unified Installer Architecture | `installer/env.go`, `installer/layout.go`, `installer/state.go`, `installer/installer.go` | `installer/installer_test.go` | — | `0d624de` | Frozen |
| 11 | 2 | Admin Installer with YubiKey | `installer/admin/yubikey.go`, `installer/admin/keygen.go`, `installer/admin/backup.go`, `installer/admin/setup.go` | `installer/admin/admin_test.go` | — | `cda41ba` | Frozen |
| 11 | 3 | Node Installer & meshx-activate CLI | `installer/node/node.go`, `installer/node/service.go`, `cli/meshx-activate/main.go` | `installer/node/node_test.go`, `cli/meshx-activate/main_test.go` | — | `b23eb86` | Frozen |
| 11 | 4 | Mobile Onboarding & Integration | `installer/mobile/mobile.go`, `installer/e2e_test.go` | `installer/mobile/mobile_test.go`, `installer/e2e_test.go` | `PHASE_11_COMPLETION_REPORT.md` | `3206b78` | Frozen |

**Totals:** 51 Go source files | 15 test files | 232 tests | 9 documentation files | 1 external dependency (`golang.org/x/crypto v0.47.0`)

---

### 1.2 Client Ecosystem Binary Check

| Binary | Source Path | Build Status | Notes |
|--------|------------|--------------|-------|
| `meshx-client` | `cmd/meshx-client/main.go` | OK | Main client entry point |
| `meshx-admin` | `cli/meshx-admin/main.go` | OK | Admin operator CLI (note: lives under `cli/`, not `cmd/`) |
| `meshx-activate` | `cli/meshx-activate/main.go` | OK | Standalone activation CLI |

**Installer packages (library, not standalone binaries):**

| Package | Entry Point | Roles Served |
|---------|-------------|--------------|
| `installer` | `Install(cfg)` | All roles (client, relay, exit, observer, admin) |
| `installer/admin` | `SetupAdminOperator(cfg)` | Admin operator (YubiKey-backed) |
| `installer/node` | `InstallNode(cfg)` | Relay, exit, observer (fail-closed wiring for exit) |
| `installer/mobile` | `OnboardMobileClient(cfg)` | Mobile client only (Android, iOS) |

**Build command corrections:**
- `meshx-admin` is at `cli/meshx-admin/`, not `cmd/meshx-admin/`
- Build all three: `go build -o meshx-client ./cmd/meshx-client/ && go build -o meshx-admin ./cli/meshx-admin/ && go build -o meshx-activate ./cli/meshx-activate/`

---

### 1.3 Admin Panel UI Review Checklist

The admin panel (`admin/panel.go`, `admin/render.go`) is a read-only, deterministic HTML interface bound to `127.0.0.1:8080`. Review candidates and checklist:

| # | Review Item | Candidate File(s) | Verification |
|---|------------|-------------------|--------------|
| 1 | Panel serves only on loopback | `admin/panel.go` | Confirm bind address is `127.0.0.1:8080`, not `0.0.0.0` |
| 2 | No JavaScript in rendered output | `admin/render.go` | Grep for `<script` in rendered HTML — must be zero matches |
| 3 | Read-only adapter (no mutation endpoints) | `admin/adapter.go` | Confirm no POST/PUT/DELETE handlers registered |
| 4 | Deterministic rendering (no timestamps in HTML) | `admin/render.go` | Same state input produces byte-identical output |
| 5 | Audit log display | `admin/panel.go` | Confirm staged/activated entries are rendered with IntentHash, ActionType, Operator |
| 6 | Status page shows node state | `admin/panel.go` | Confirm UNCONFIGURED/PENDING/READY/FAILED is rendered |
| 7 | No session state or cookies | `admin/panel.go` | Confirm handler is stateless — each request is independent |

---

### 1.4 Security & Trust Boundary Verification

Run these commands to verify security properties hold:

```bash
# 1. Confirm installer never generates authority artifacts
grep -r "Sign\|GenerateKey\|IssueArtifact" installer/
# Expected: zero matches in installer/*.go (only in installer/admin/ for YubiKey keygen)

# 2. Confirm no auto-activation path exists
grep -r "Activate\|autoActivat" installer/ cli/meshx-activate/
# Expected: only explicit activate command in meshx-activate main.go

# 3. Confirm exit fail-closed wiring
grep -A2 "fail_closed" installer/node/node.go
# Expected: mode: "fail_closed", fail_on_write: true

# 4. Confirm service stubs are manual-start only
grep -r "Restart\|KeepAlive\|AutoStart" installer/node/service.go
# Expected: Restart=no, KeepAlive=false, Start=manual

# 5. Confirm mobile is client-only enforcement
grep "relay\|exit\|observer" installer/mobile/mobile.go
# Expected: only rejection messages (role must be 'client')

# 6. Confirm YubiKey touch policy on slot 9A
grep "TouchRequired" installer/admin/yubikey.go
# Expected: SlotAdminSigning (0x9A) mapped to TouchRequired

# 7. Confirm activation store sentinel is JSON (not binary/executable)
grep "initialized_at" installer/installer.go
# Expected: JSON template with version, role, timestamp — no executable content

# 8. Confirm Phase 8-10 packages are unmodified
git diff 6b91f9c..HEAD -- runtime/ bootstrap/ keystore/ admin/ activation/ cli/meshx-admin/
# Expected: zero diff (these packages predate Phase 11 and are frozen)

# 9. Confirm admin panel bind address
grep "127.0.0.1\|ListenAndServe" admin/panel.go
# Expected: loopback-only binding

# 10. Confirm no network calls in installer or activation CLI
grep -r "http\.\|net\.\|Dial\|Connect" installer/ cli/meshx-activate/
# Expected: zero matches (all operations are offline)
```

---

### 1.5 Open Verification Items

| # | Item | Risk Level | Resolution Path |
|---|------|-----------|-----------------|
| 1 | `cert/lifecycle.go` has no test file | Low | Package is a type/lifecycle definition layer used by admin. Add unit tests before production hardening. |
| 2 | `cmd/meshx-client/main.go` has no test file | Medium | Entry point wiring. Integration test coverage via e2e tests in installer package. Recommend dedicated startup test. |
| 3 | Three compiled binaries (`meshx-client`, `meshx-admin`, `meshx-activate`) are untracked in working directory | Low | Add to `.gitignore`. These are build artifacts, not source. |
| 4 | Stray file `../core/node/applied_config_handler_test.go` outside client repo | Info | Belongs to a sibling repository. No action needed in client. |
| 5 | `meshx-admin` binary path (`cli/` not `cmd/`) is non-obvious | Low | Document in README or Makefile. Consider adding symlink or wrapper script. |
| 6 | No `.gitignore` exists for build artifacts | Low | Create with entries for compiled binaries and coverage files. |
| 7 | YubiKey stub implementations (StubYubiKeyDetector, StubKeyGenerator) are in production source files | Medium | Consider moving test stubs to `_test.go` files or a dedicated `testutil` package to keep production binaries lean. |

---

## Part 2 — In-House 3-Node Pilot Plan

### 2.1 Topology

```
┌─────────────┐     ┌─────────────┐     ┌─────────────┐
│  Admin WS   │────▶│   Relay-01  │────▶│   Exit-01   │
│ (YubiKey)   │     │  (node)     │     │  (node)     │
└─────────────┘     └─────────────┘     └─────────────┘
                                                  │
                                          ┌───────┴────────┐
                                          │   Client-01    │
                                          │  (end user)    │
                                          └────────────────┘
```

**Hardware requirements:**
- 1 admin workstation with YubiKey 5 (PIV capable) — generates signing key
- 1 machine for relay-01 (any OS)
- 1 machine for exit-01 (any OS)
- 1 machine for client-01 (desktop or mobile)

**Software prerequisites:**
- Go 1.25+ on all machines
- `golang.org/x/crypto` module cached (single dependency)
- All machines have the client repo checked out at the same commit (`3206b78`)

---

### 2.2 Step-by-Step Procedure

#### Phase A — Admin Setup (on Admin Workstation)

| Step | Command / Action | Expected Artifact | Pass Criteria |
|------|-----------------|-------------------|---------------|
| A1 | Insert YubiKey into admin workstation | YubiKey detected | PIV application accessible |
| A2 | Run admin installer: compose `SetupAdminOperator` with role=admin | `admin_metadata.json` at 0600 permissions | Metadata contains signing key pub hex, YubiKey serial |
| A3 | Touch YubiKey when prompted (slot 9A generation) | Signing key generated on hardware | `keygen_audit` trail shows 5 steps, all success |
| A4 | Verify: `cat admin_metadata.json` | Public key hex is 64 chars (32 bytes) | Valid hex string, version=1 |

#### Phase B — Relay Installation (on Relay-01)

| Step | Command / Action | Expected Artifact | Pass Criteria |
|------|-----------------|-------------------|---------------|
| B1 | Run installer: `Install(&InstallConfig{Role: RoleRelay, BaseDir: "/opt/meshx-relay"})` | Directory layout created | `store/`, `store/staged/`, `store/activated/`, `meta/`, `audit/` exist |
| B2 | Verify layout: `VerifyInstallation("/opt/meshx-relay", RoleRelay)` | nil error | All dirs present, permissions correct (0700) |
| B3 | Check store sentinel: `cat /opt/meshx-relay/store/.initialized` | Valid JSON | Contains `version`, `role`, `initialized_at` |
| B4 | Run node installer: `InstallNode` with role=relay | `node_state.json` created | State = UNCONFIGURED |
| B5 | Verify service stub: `cat /opt/meshx-relay/meta/service_config.json` | JSON with `_stub: true` | Restart=no, Start=manual |

#### Phase C — Exit Installation (on Exit-01)

| Step | Command / Action | Expected Artifact | Pass Criteria |
|------|-----------------|-------------------|---------------|
| C1 | Run installer: `Install(&InstallConfig{Role: RoleExit, BaseDir: "/opt/meshx-exit"})` | Directory layout with `audit/integrity/` | Exit-specific subdirectories present |
| C2 | Run node installer: `InstallNode` with role=exit | `audit_config.json` created | Contains `mode: "fail_closed"`, `fail_on_write: true` |
| C3 | Verify fail-closed wiring: `cat /opt/meshx-exit/audit/audit_config.json` | Fail-closed config | Both fields present and correct |
| C4 | Verify permissions: `stat /opt/meshx-exit/audit/` | 0700 | Owner-only access |

#### Phase D — Enrollment & Activation

| Step | Command / Action | Expected Artifact | Pass Criteria |
|------|-----------------|-------------------|---------------|
| D1 | On admin WS: `meshx-admin issue --key admin.key --node_id relay-01 --role relay --operator alice --json > relay-enrollment.json` | Signed artifact JSON | Contains valid Ed25519 signature, ActionType=CERT_ISSUANCE |
| D2 | On admin WS: `meshx-admin issue --key admin.key --node_id exit-01 --role exit --operator alice --json > exit-enrollment.json` | Signed artifact JSON | Same as D1 for exit role |
| D3 | Transfer `relay-enrollment.json` to relay-01 (out-of-band: scp, USB, etc.) | File on relay | Byte-identical to source |
| D4 | On relay-01: `meshx-activate ingest relay-enrollment.json` | Artifact staged | `meshx-activate status` shows STAGED entry |
| D5 | On relay-01: `meshx-activate activate <intent_hash> --operator alice` | Artifact activated | `meshx-activate status` shows ACTIVATED entry, node_state=READY |
| D6 | Repeat D3–D5 for exit-01 with `exit-enrollment.json` | Exit activated | Same checks, node_state=READY |

#### Phase E — Client Onboarding

| Step | Command / Action | Expected Artifact | Pass Criteria |
|------|-----------------|-------------------|---------------|
| E1 | On admin WS: `meshx-admin issue --key admin.key --node_id client-01 --role client --operator alice --json > client-enrollment.json` | Client enrollment artifact | ActionType=CERT_ISSUANCE, role=client |
| E2 | Transfer to client-01 | File on client | Byte-identical |
| E3 | On client-01: `meshx-activate ingest client-enrollment.json && meshx-activate activate <hash> --operator alice` | Client activated | Status shows ACTIVATED |

#### Phase F — Failure Verification

| # | Scenario | Action | Expected Result |
|---|----------|--------|-----------------|
| F1 | Remove YubiKey during admin setup | Run `SetupAdminOperator` without YubiKey inserted | NO-GO state, no key generated, no software fallback |
| F2 | Tamper with enrollment artifact | Flip one byte in `relay-enrollment.json`, then ingest | Ingestion rejected at SIGNATURE stage |
| F3 | Replay old artifact | Re-ingest an already-activated artifact | Rejected at STRUCTURE stage (duplicate IntentHash) |
| F4 | Wrong role on mobile | Attempt mobile onboarding with role=relay | Rejected at ROLE_ENFORCE stage |
| F5 | Corrupt audit directory on exit | `chmod 000 /opt/meshx-exit/audit/` then attempt operation | Fail-closed — egress stops |

---

### 2.3 Pass/Fail Criteria Summary

| Criterion | Pass | Fail |
|-----------|------|------|
| All 3 nodes reach READY state | All enrollments activated successfully | Any node stuck in UNCONFIGURED or PENDING |
| No authority artifacts from installer | `grep` for Sign/Generate in installer/ returns zero | Any signing or key generation found in base installer |
| All failure scenarios correctly rejected | F1–F5 all produce expected rejection | Any scenario succeeds when it should fail |
| Admin panel shows correct state | 127.0.0.1:8080 renders READY for all 3 nodes | Missing nodes or incorrect state |
| Zero race conditions | `go test -race ./...` clean | Any race detected |

---

## Part 3 — GitHub Actions Packaging Plan

### 3.1 Workflow Structure

```yaml
# .github/workflows/release-build.yaml
name: MESHX Release Build

on:
  push:
    tags:
      - 'v[0-9]+.[0-9]+.[0-9]+'

jobs:
  build:
    strategy:
      matrix:
        os: [ubuntu-latest, macos-latest, windows-latest]
        arch: [amd64, arm64]
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.25'
      - name: Run tests with race detector
        run: go test -race ./...
      - name: Run vet
        run: go vet ./...
      - name: Build binaries
        env:
          GOOS: ${{ matrix.os == 'windows-latest' && 'windows' || (matrix.os == 'macos-latest' && 'darwin' || 'linux') }}
          GOARCH: ${{ matrix.arch }}
        run: |
          go build -o meshx-client-$GOOS-$GOARCH ./cmd/meshx-client/
          go build -o meshx-admin-$GOOS-$GOARCH ./cli/meshx-admin/
          go build -o meshx-activate-$GOOS-$GOARCH ./cli/meshx-activate/
      - name: Generate checksums (SHA-256)
        run: |
          shasum -a 256 meshx-*-$GOOS-$GOARCH > checksums-$GOOS-$GOARCH.txt
      - name: Generate SBOM (Software Bill of Materials)
        run: |
          go mod download -json > sbom-dependencies.json
          go version -m meshx-client-$GOOS-$GOARCH > sbom-meshx-client.txt
          go version -m meshx-admin-$GOOS-$GOARCH > sbom-meshx-admin.txt
          go version -m meshx-activate-$GOOS-$GOARCH > sbom-meshx-activate.txt
      - uses: actions/upload-artifact@v4
        with:
          name: meshx-${{ matrix.os }}-${{ matrix.arch }}
          files: |
            meshx-client-*
            meshx-admin-*
            meshx-activate-*
            checksums-*.txt
            sbom-*.json
            sbom-*.txt

  release:
    needs: build
    runs-on: ubuntu-latest
    steps:
      - uses: actions/download-artifact@v4
      - name: Create GitHub Release
        uses: softprops/action-gh-release@v2
        with:
          files: |
            meshx-client-*
            meshx-admin-*
            meshx-activate-*
            checksums-*.txt
            sbom-*.json
            sbom-*.txt
```

### 3.2 Artifact Manifest

| Artifact | Pattern | Contents |
|----------|---------|----------|
| Client binary | `meshx-client-{os}-{arch}[.exe]` | Compiled client entry point |
| Admin CLI | `meshx-admin-{os}-{arch}[.exe]` | Operator signing tool |
| Activate CLI | `meshx-activate-{os}-{arch}[.exe]` | Standalone activation tool |
| Checksums | `checksums-{os}-{arch}.txt` | SHA-256 hashes of all binaries |
| Dependency SBOM | `sbom-dependencies.json` | `go mod download -json` output |
| Binary SBOM | `sbom-meshx-{name}.txt` | `go version -m` embedded module info |

### 3.3 Security Controls in Pipeline

| Control | Implementation |
|---------|---------------|
| Tests before build | `go test -race ./...` runs before any binary is produced |
| Static analysis | `go vet ./...` on every PR and tag |
| Reproducible builds | Single dependency (`golang.org/x/crypto`), pinned version in go.mod |
| Checksum verification | SHA-256 of every binary, published alongside release |
| SBOM transparency | Module graph and embedded version info for supply chain auditing |
| Tag-triggered only | Release workflow fires only on version tags, not on branch pushes |
| No secrets in binaries | No credentials, no keys, no tokens compiled into any binary |

### 3.4 Version Tagging Convention

```
v0.11.0    — Phase 11 initial release (all sprints complete)
v0.11.1    — Patch (bug fix, no new features)
v0.12.0    — Minor (new feature within existing phase boundaries)
```

---

## Part 4 — Operator Documentation Plan

### 4.1 Document Inventory

| # | Filename | Purpose | Owner Role | Prerequisite Docs |
|---|----------|---------|------------|-------------------|
| 1 | `docs/OPERATOR_QUICK_START.md` | 15-minute walkthrough: install → enroll → activate a single relay node | Operations Engineer | None |
| 2 | `docs/OPERATOR_YUBIKEY_SETUP.md` | YubiKey provisioning, slot allocation, touch policy, backup procedure | Security Engineer | Quick Start |
| 3 | `docs/OPERATOR_ENROLLMENT_FLOW.md` | End-to-end enrollment: issue → distribute → ingest → activate for all roles | Operations Engineer | Quick Start, YubiKey Setup |
| 4 | `docs/OPERATOR_FAILURE_PLAYBOOK.md` | Failure scenarios: tampered artifact, YubiKey loss, exit audit failure, revocation | Security Engineer | Enrollment Flow |
| 5 | `docs/OPERATOR_MOBILE_ONBOARDING.md` | Mobile client onboarding: platform check, bundle format, enclave storage | Mobile Engineer | Quick Start |
| 6 | `docs/OPERATOR_KEY_ROTATION.md` | Full key rotation lifecycle: generate → dual-sign → distribute → grace → cleanup | Security Engineer | YubiKey Setup, Enrollment Flow |
| 7 | `docs/OPERATOR_MONITORING.md` | Admin panel usage, status interpretation, staleness thresholds | Operations Engineer | Quick Start |
| 8 | `docs/OPERATOR_CI_CD.md` | GitHub Actions workflow, artifact verification, checksum validation | DevOps Engineer | None |

### 4.2 Document Outlines

#### 1. Quick Start
- Prerequisites (Go, repo, single dependency)
- Build all three binaries (exact commands)
- Install a relay node (single Install call)
- Issue enrollment (meshx-admin issue)
- Activate on node (meshx-activate ingest + activate)
- Verify via admin panel

#### 2. YubiKey Setup
- Hardware requirements (YubiKey 5 series, PIV app)
- Slot allocation table (9A/9B/9C/9D)
- Touch policy explanation (session-auth vs touch-per-action)
- Key generation procedure (SetupAdminOperator)
- Dual-custody backup (air-gapped second YubiKey)
- Operational limits (throughput, timeout, fallback policy)

#### 3. Enrollment Flow
- Artifact types overview (5 types)
- Issue command syntax for each role
- Distribution methods (out-of-band transfer)
- Ingestion pipeline stages (STRUCTURE → HASH → SIGNATURE → TRUST → EXPIRY → STAGING)
- Activation command and operator identity requirement
- Status verification

#### 4. Failure Playbook
- Tampered artifact detection and response
- YubiKey loss procedure (dual-custody recovery)
- Exit audit failure (fail-closed behavior, operator actions)
- Revocation procedure (permanent, broadcast-required)
- Replay attack handling (idempotent IntentHash rejection)

#### 5. Mobile Onboarding
- Platform support (Android StrongBox, iOS Keychain)
- Enrollment bundle format (JSON: node_id, role, platform)
- Role enforcement (client-only, structural rejection)
- Secure enclave storage procedure
- PENDING → READY activation path

#### 6. Key Rotation
- When to rotate (scheduled, suspected compromise, policy)
- Rotation artifact production (dual-signature bridge)
- Grace period management
- Old key cleanup (remove-old-key command)
- Verification across all nodes

#### 7. Monitoring
- Admin panel access (127.0.0.1:8080 only)
- Node state interpretation (UNCONFIGURED/PENDING/READY/FAILED)
- Audit log reading
- Staleness awareness (observer threshold)
- Read-only guarantee (no mutations via panel)

#### 8. CI/CD
- GitHub Actions workflow structure
- Tag-triggered release builds
- Multi-OS, multi-arch matrix
- Checksum and SBOM verification
- Artifact download and integrity check

### 4.3 Ownership Model

| Role | Responsibility |
|------|---------------|
| Operations Engineer | Quick Start, Enrollment Flow, Monitoring |
| Security Engineer | YubiKey Setup, Failure Playbook, Key Rotation |
| Mobile Engineer | Mobile Onboarding |
| DevOps Engineer | CI/CD |

### 4.4 Review Process

1. Each document is drafted by the assigned owner
2. Cross-reviewed by one other owner (security engineer reviews all)
3. Pilot-tested: operator follows the document on a fresh machine and reports any gaps
4. Published to `docs/` in the repository
5. Version-tagged alongside release artifacts

---

## Appendix A — Verification Command Reference

```bash
# Full test suite with race detector
go test -race ./...

# Static analysis
go vet ./...

# Build all binaries
go build -o meshx-client ./cmd/meshx-client/
go build -o meshx-admin ./cli/meshx-admin/
go build -o meshx-activate ./cli/meshx-activate/

# Verify Phase 8-10 immutability
git diff 6b91f9c..HEAD -- runtime/ bootstrap/ keystore/ admin/ activation/ cli/meshx-admin/

# Confirm installer security invariants
grep -r "Sign\|GenerateKey\|IssueArtifact" installer/*.go
grep -r "autoActivat" installer/ cli/meshx-activate/
grep "fail_closed" installer/node/node.go
grep "Restart\|KeepAlive\|AutoStart" installer/node/service.go
grep "127.0.0.1" admin/panel.go

# Check module dependencies
go mod graph
cat go.mod
```

## Appendix B — Known Limitations (Pre-Production)

1. YubiKey integration uses stub interfaces in all packages. Production requires real PIV library binding (e.g., `github.com/jogcerff/go-piv` or similar).
2. Service registration stubs do not actually register with systemd/launchd/Windows SCM. Production requires platform-specific service managers.
3. Secure enclave provider is stubbed for mobile. Production requires native bindings to iOS Keychain and Android StrongBox.
4. Admin panel is HTTP (not HTTPS) on loopback. Acceptable for local-only access; consider mTLS if panel is ever exposed beyond localhost.
5. No network layer implemented yet. Phases 8–11 cover identity, authority, and installation. Transport and gossip are future phases.
