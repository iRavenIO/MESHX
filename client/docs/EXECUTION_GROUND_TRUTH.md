# MESHX — Execution Ground Truth Lock-In

**Locked at commit:** `01ece5a` (Phase 13 Sprint 4 — End-to-End Provisioning Workflow)
**Date:** 2026-01-28
**Authority:** Direct source inspection + clean build verification
**Status:** FROZEN — Code is read-only. Only docs/ and CI/ may change.

---

## 1 — System Snapshot

### 1.1 — HEAD and Lineage

```
01ece5a Phase 13 Sprint 4 — End-to-End Provisioning Workflow
6863b84 Phase 13 Sprint 3 — Provision Templates + Cloud-Init Bootstrap
fdc4015 Phase 13 Sprint 2 — Secure Credential Storage + Provider UX
7e59dec Phase 13 Sprint 1 — DigitalOcean Provider Adapter
2cfea4e Phase 12 Sprint 4 — Observability, node CRUD, and completion report
5ec3964 Phase 12 Sprint 3 — Activation orchestration with per-node preflight checklists
91325fc Phase 12 Sprint 2 — YubiKey detection, unlock sessions, and confirmation-gated artifact signing
2aa5bf9 Phase 12 Sprint 1 — meshx-manager skeleton + safety infrastructure
52a37ae P0 pilot unblock: implement decryptBundlePrivateKey and ConnectToSeeds
a0f04f6 System State Audit: authoritative snapshot of current MESHX state
```

### 1.2 — Go Module

```
Module:  github.com/iRavenIO/MESHX/client
Go:      1.25.5
Deps:    golang.org/x/crypto v0.47.0
go.sum:  Present ✓
```

---

## 2 — Component Table (Authoritative)

| Component | Binary | Source Path | Role | Phase | Frozen | Panel / Interface |
|-----------|--------|-------------|------|-------|--------|-------------------|
| Client Node | `meshx-client` | `cmd/meshx-client/main.go` | Bootstrap + runtime (client/relay/exit) | 9 | YES | CLI (flags) |
| Admin CLI | `meshx-admin` | `cli/meshx-admin/main.go` | Artifact-only operator tool | 10 | YES | CLI (subcommands) |
| Activation CLI | `meshx-activate` | `cli/meshx-activate/main.go` | Offline ingest/activate | 11 | YES | CLI (subcommands) |
| Manager Panel | `meshx-manager` | `cmd/meshx-manager/main.go` | Local operator panel | 12–13 | YES | HTTP at 127.0.0.1:9090 |

### 2.1 — Binary Sizes (clean build from `01ece5a`)

| Binary | Size | SHA256 |
|--------|------|--------|
| meshx-client | 4.8 MB | `2686662267908185bf1f6f9e4da45013fa7a89ad86a45cf6fc98eda81fc1cd34` |
| meshx-admin | 5.4 MB | `5b46db2b1932aaf0920463d54fc4f0be1f88abdc06bce5df48fa75fb2886dad9` |
| meshx-activate | 5.4 MB | `23ccd5da4de2ed328a2e5b41818217a57b3dbd9b4edd0588f65b16961af6d798` |
| meshx-manager | 9.4 MB | `88712ce3c55dea8540ee13413e34e4393e6c0d550a12ca390e5a7163aaeefdf2` |

### 2.2 — Package Inventory

| Package | Source Dir | Phase | Role |
|---------|------------|-------|------|
| bootstrap | `bootstrap/` | 8–9 | Enrollment bundle parsing, identity derivation, seed connection |
| keystore | `keystore/` | 8 | AES-256-GCM + PBKDF2 encrypted key storage |
| cert | `cert/` | 8 | Certificate parsing, validation, expiry |
| runtime | `runtime/` | 8 | Session enforcement, gossip, profile, Phase 8 API |
| admin | `admin/` | 9 | ActionPipeline (6-stage), ConfirmationGate, ActionSigner, panel render |
| activation | `activation/` | 10 | 6-stage ingestion pipeline, staging store, dual-signature rotation |
| installer (base) | `installer/` | 11 | Directory layout, permissions, platform detection |
| installer/admin | `installer/admin/` | 11 | YubiKey keygen, admin metadata |
| installer/node | `installer/node/` | 11 | Node installer, fail-closed exit audit wiring |
| installer/mobile | `installer/mobile/` | 11 | Mobile onboarding state machine |
| manager | `manager/` | 12–13 | Server, routes, handler orchestration |
| manager/audit | `manager/audit/` | 12 | Append-only NDJSON audit log (0600) |
| manager/store | `manager/store/` | 12 | Local JSON node registry |
| manager/yubikey | `manager/yubikey/` | 12 | YubiKey detection, challenge-response unlock, per-action sign |
| manager/workflows | `manager/workflows/` | 12 | Workflow preview/apply engine |
| manager/activation | `manager/activation/` | 12 | Activation preflight checks |
| manager/observability | `manager/observability/` | 12 | Prometheus metrics endpoint |
| manager/ui | `manager/ui/` | 12–13 | Server-side HTML rendering (no JS) |
| manager/provider | `manager/provider/` | 13 | Provider-neutral types, cloud-init, template store |
| manager/provider/do | `manager/provider/do/` | 13 | DigitalOcean adapter, secure credential storage, provision orchestration |

---

## 3 — Manager Panel Routes (127.0.0.1:9090)

### Pages
| Route | Handler | Auth |
|-------|---------|------|
| `GET /` | Dashboard | YubiKey unlock session |
| `GET /nodes` | Node list | YubiKey unlock session |
| `GET /audit` | Audit log | YubiKey unlock session |
| `GET /provider` | Provider config | YubiKey unlock session |
| `GET /health` | Health check | None |

### API — Workflow (YubiKey-gated, POST only)
| Route | Purpose |
|-------|---------|
| `POST /api/workflow/preview` | Preview cert issuance workflow |
| `POST /api/workflow/apply` | Execute cert issuance (YubiKey touch required) |
| `POST /api/yubikey/status` | YubiKey device status |

### API — Activation
| Route | Purpose |
|-------|---------|
| `POST /api/activation/preflight` | Per-node activation readiness check |
| `POST /api/activation/activate` | Activate artifact on target node |

### API — Observability
| Route | Purpose |
|-------|---------|
| `GET /metrics` | Prometheus metrics |

### API — Node Registry
| Route | Purpose |
|-------|---------|
| `POST /api/nodes/add` | Register node in local registry |
| `POST /api/nodes/remove` | Deregister node |

### API — Provider (Phase 13)
| Route | Purpose |
|-------|---------|
| `POST /api/provider/status` | Check provider connectivity |
| `POST /api/provider/token/set` | Store provider token (in secure store) |
| `POST /api/provider/token/clear` | Remove stored token |
| `GET /api/provider/regions` | List available regions |
| `GET /api/provider/sizes` | List available sizes |
| `GET /api/provider/images` | List available images |

### API — Provision Templates (Phase 13)
| Route | Purpose |
|-------|---------|
| `GET /api/provision/templates` | List provision templates |
| `POST /api/provision/templates/add` | Add template |
| `POST /api/provision/templates/remove` | Remove template |
| `POST /api/provision/preview` | Preview provision plan |
| `GET /api/provision/userdata` | Get cloud-init userdata |

### API — Provisioning (Phase 13)
| Route | Purpose |
|-------|---------|
| `POST /api/provision/apply` | Execute provisioning (4-gate: operator + ack + template + node_name) |

---

## 4 — Security Invariants (Verified at Commit)

| Invariant | Enforcement Point | Status |
|-----------|-------------------|--------|
| No auto-activation | Cloud-init sets `waiting_for_activation`; `meshx-activate activate` requires explicit command | VERIFIED |
| No network exposure | Manager binds `127.0.0.1:9090` only; enforced at `server.go:1092` | VERIFIED |
| Operator + ACK gates | `provision/apply` requires operator identity + "I acknowledge" phrase | VERIFIED |
| Token redaction | All DO adapter error paths redact token; `*StatusError` type preserved through redaction | VERIFIED |
| Fail-closed audit | Exit node installer wires `fail_closed: true`; exit stops when audit dir is unwritable | VERIFIED |
| No topology leakage | Provision result exposes only operator-requested fields | VERIFIED |
| Append-only audit log | NDJSON with monotonic timestamps, 0600 permissions | VERIFIED |
| YubiKey per-action touch | Each sign operation requires fresh physical presence; no caching | VERIFIED |
| Artifact-only admin output | `meshx-admin` produces signed JSON only; no system mutation | VERIFIED |
| Offline activation CLI | `meshx-activate` has no network access; all operations deterministic | VERIFIED |

---

## 5 — Build & Test Verification (Step 1 Results)

**Build:** Clean cache (`go clean -cache`) → all 4 binaries built successfully.

**Tests:** `go test -race -count=1 ./...`

| Package | Result | Notes |
|---------|--------|-------|
| activation | PASS | |
| admin | PASS | |
| bootstrap | PASS | Includes pilot tests |
| cert | no tests | Package is simple parse/validate; covered indirectly by bootstrap |
| cli/meshx-activate | PASS | |
| cli/meshx-admin | PASS | |
| cmd/meshx-client | no tests | Entry point; covered by bootstrap integration |
| cmd/meshx-manager | no tests | Entry point; covered by manager tests |
| installer | PASS | |
| installer/admin | PASS | |
| installer/mobile | PASS | |
| installer/node | PASS | |
| keystore | PASS | |
| manager | PASS | |
| manager/activation | PASS | |
| manager/audit | PASS | |
| manager/observability | PASS | |
| manager/provider | PASS | |
| manager/provider/do | PASS | |
| manager/store | PASS | |
| manager/ui | no tests | HTML render; deterministic output |
| manager/workflows | PASS | |
| manager/yubikey | PASS | |
| runtime | PASS | |

**Result:** 0 failures, 0 race conditions, 24 packages (20 with tests + 4 no-test entry points/utilities).

**`go vet`:** Clean — no output (0 issues).

**Note:** `ld: warning` about malformed LC_DYSYMTAB is a benign macOS linker artifact from cgo (Security framework in keychain_darwin.go). Not an error. Does not affect binary correctness.

---

## 6 — Mutability Map

| Path | Status | Rationale |
|------|--------|-----------|
| `activation/` | **FROZEN** | 6-stage ingestion pipeline is a trust boundary |
| `admin/` | **FROZEN** | ActionPipeline, ConfirmationGate, ActionSigner are authority paths |
| `bootstrap/` | **FROZEN** | Enrollment bundle verification is the enrollment trust check |
| `cert/` | **FROZEN** | Certificate parsing and validation |
| `cli/meshx-activate/` | **FROZEN** | Activation CLI is an operator trust surface |
| `cli/meshx-admin/` | **FROZEN** | Admin CLI is an authority surface |
| `cmd/meshx-client/` | **FROZEN** | Client entry point |
| `cmd/meshx-manager/` | **FROZEN** | Manager entry point |
| `installer/` (all) | **FROZEN** | Directory layout, YubiKey policy, node wiring, mobile onboarding |
| `keystore/` | **FROZEN** | Key protection primitives |
| `manager/` (all) | **FROZEN** | Panel routes, handlers, provider adapter, provisioning orchestration |
| `runtime/` | **FROZEN** | Session enforcement, gossip, Phase 8 API |
| `docs/*.md` | **CHANGEABLE** | Documentation only; may be updated for accuracy or added |
| `.github/` | **CHANGEABLE** | CI/CD pipeline; does not exist yet; may be created |
| `.gitignore` | **CHANGEABLE** | Build artifact exclusions; may be created |

---

## 7 — Known Stubs (Documented, Not Blockers for CLI-Path Operations)

| Stub | Location | Impact | Workaround |
|------|----------|--------|------------|
| `HardwareBackedSigner.Sign()` | `admin/signer.go:41` | Returns `ErrSigningFailed` always | Manager panel uses `yubikey.Manager` + `TestActionSigner` path instead. CLI uses hex key file. |
| `HardwareConfirmationGate.RequestConfirmation()` | `admin/confirmation.go:47` | Always times out | Manager panel uses `TestConfirmationGate` with YubiKey session check. CLI assumes operator intent by invocation. |
| `StubYubiKeyDetector` | `installer/admin/yubikey.go` | Returns stub key info | Phase 12 `manager/yubikey` package provides real detection + challenge-response. |

These stubs exist in the `admin/` package (Phase 9, frozen) as placeholder implementations. The Phase 12 manager provides the real YubiKey integration layer that sits above them. The admin stubs are not exercised in production paths.

---

## 8 — Operational Readiness Summary

| Capability | Operational? | Path |
|------------|--------------|------|
| Issue enrollment artifact | YES | `meshx-admin issue --key admin.key ...` |
| Ingest + verify artifact | YES | `meshx-activate ingest` / `verify` |
| Activate artifact | YES | `meshx-activate activate <hash> --operator <id>` |
| Key rotation (dual-sig) | YES | `meshx-admin rotate-key` → distribute → ingest → activate |
| Revoke certificate | YES | `meshx-admin revoke --ack "I acknowledge..."` |
| Install node (any role) | YES | `installer.Install()` + `installer/node.InstallNode()` |
| Install admin operator | YES (with stub YubiKey) | `installer/admin.SetupAdminOperator()` |
| Manager panel (read) | YES | `meshx-manager` → browser → 127.0.0.1:9090 |
| Manager panel (sign) | YES (YubiKey session) | POST /api/workflow/apply with unlock session |
| Provision cloud node | YES (DO adapter) | POST /api/provision/apply with 4 gates |
| Client bootstrap | YES | `meshx-client --bundle ... --admin-pubkey ...` |
| Client network join | YES | `ConnectToSeeds` with dialer (implemented Phase 9 Sprint 4) |
| Exit fail-closed audit | YES | Installer wires `fail_closed: true` |
| Metrics export | YES | GET /metrics (Prometheus format) |
| Mobile onboarding | YES (library) | `installer/mobile.OnboardMobileClient()` with enclave provider |

---

*This document is the single authoritative reference for "what runs where" at the execution freeze point. Any discrepancy between this document and source code should be resolved by reading the source.*
