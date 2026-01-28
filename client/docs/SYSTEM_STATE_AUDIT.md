# MESHX — System State Audit Report

**Date:** 2026-01-28
**Authority:** Direct source-code inspection of commit `3206b78` (HEAD on main)
**Purpose:** Authoritative snapshot of what exists, where it lives, how it is used, who uses it, and what is frozen vs. changeable. This is a prerequisite for any UX or packaging decisions.

---

## 1 — Client Inventory (Ground Truth)

Every row below is derived from reading actual source files. No inference.

| Client Type | Binary Name | Source Path | Platform(s) | Interface | Role | Required Artifacts to Operate | Installer Used | UX Maturity |
|---|---|---|---|---|---|---|---|---|
| End User Client (Linux) | `meshx-client` | `cmd/meshx-client/main.go` | linux | CLI (flag-based) | client | Enrollment bundle (JSON), keystore (encrypted), admin public key | `installer.Install` (base) + `installer/node.InstallNode` | Minimal — bootstrap only, no runtime loop |
| End User Client (macOS) | `meshx-client` | `cmd/meshx-client/main.go` | darwin | CLI (flag-based) | client | Same as Linux | Same as Linux | Minimal — same binary, no OS-specific UI |
| End User Client (Windows) | `meshx-client` | `cmd/meshx-client/main.go` | windows | CLI (flag-based) | client | Same as Linux | Same as Linux | Minimal — same binary, no Windows-specific UI |
| Mobile Client (Android) | N/A (library only) | `installer/mobile/mobile.go` | android | Library (SecureEnclaveProvider interface) | client | Enrollment bundle (JSON via operator) | `installer/mobile.OnboardMobileClient` | Minimal — state machine only, no app shell |
| Mobile Client (iOS) | N/A (library only) | `installer/mobile/mobile.go` | ios | Library (SecureEnclaveProvider interface) | client | Same as Android | Same as Android | Minimal — state machine only, no app shell |
| Relay Node | `meshx-client` | `cmd/meshx-client/main.go` | linux/darwin/windows | CLI (flag-based) | relay | Enrollment bundle + keystore + admin public key | `installer.Install` + `installer/node.InstallNode` | Minimal — same binary as client, role determined by certificate |
| Exit Node | `meshx-client` | `cmd/meshx-client/main.go` | linux/darwin/windows | CLI (flag-based) | exit | Enrollment bundle + keystore + admin public key | `installer.Install` + `installer/node.InstallNode` (wires fail-closed audit) | Minimal — same binary, exit-specific audit config |
| Admin Operator | `meshx-admin` | `cli/meshx-admin/main.go` | linux/darwin/windows | CLI (subcommands) | admin | Ed25519 private key file (hex, 64 bytes) | `installer.Install` + `installer/admin.SetupAdminOperator` (YubiKey) | Operational — full command set, structured output |
| Observer / Auditor | `meshx-client` | `cmd/meshx-client/main.go` | linux/darwin/windows | CLI + HTTP panel | observer | Enrollment bundle + keystore + admin public key | `installer.Install` + `installer/node.InstallNode` | Minimal — admin panel at 127.0.0.1:8080 for read-only view |

**Key observations:**
- There is ONE client binary (`meshx-client`) for all desktop roles. Role is determined by the certificate in the enrollment bundle, not by binary choice.
- Mobile has NO standalone binary. It is a library (`installer/mobile`) that must be embedded in a platform-specific app shell (Android APK / iOS IPA). That shell does not exist yet.
- The admin panel (`127.0.0.1:8080`) is served by the client binary itself via `admin/panel.go`, not a separate process.
- `meshx-activate` is a standalone activation tool, not a client type. It is an operator utility.

---

## 2 — Installer Matrix

| Installer | Entry Point | Target OS | What It Installs | What It Explicitly Does NOT Do | Required Operator Input | Failure Behavior |
|---|---|---|---|---|---|---|
| Base Installer | `installer.Install(cfg)` | All (linux/darwin/windows) | Directory layout (`bin/`, `meta/`, `store/staged/`, `store/activated/`), store sentinel (`.initialized` JSON), installer record (`installer_record.json`) | Does NOT generate keys, sign anything, create certificates, or activate any artifact | Role selection, base directory path | Fail-fast. Any stage failure stops pipeline. Returns `InstallResult` with error list. Idempotent on re-run. |
| Node Installer | `installer/node.InstallNode(cfg)` | All desktop | Exit audit config (`audit_config.json` with `fail_closed`), service stub (platform-specific JSON), node state record (`node_state.json` = UNCONFIGURED) | Does NOT start any service, does NOT auto-restart, does NOT activate anything | Role (relay/exit/client/observer), base directory path | Fail-fast. Exit audit wiring is mandatory for exit role. Service stubs are manual-start only. |
| Admin Installer | `installer/admin.SetupAdminOperator(cfg)` | Desktop only (linux/darwin/windows) | Admin metadata (`admin_metadata.json` at 0600), signing key on YubiKey PIV slot 9A | Does NOT create keystore directory (keys live on YubiKey), does NOT generate software fallback keys | YubiKey physical presence (touch on slot 9A), optional backup YubiKey | NO-GO if YubiKey absent. No software fallback exists. Occupied slot 9A blocks new generation. |
| Mobile Onboarding | `installer/mobile.OnboardMobileClient(cfg)` | Android, iOS only | Identity key placeholder in secure enclave, onboarding state (PENDING) | Does NOT install on desktop, does NOT allow relay/exit/observer roles, does NOT auto-activate | Platform (Android/iOS), enrollment bundle JSON, SecureEnclaveProvider implementation | Fail-fast per pipeline stage. Platform, bundle, role, and enclave checks are sequential. |

**Shared framework:** All installers compose with the base installer's `env.go` (platform detection, role validation) and `layout.go` (directory structure, permission enforcement).

---

## 3 — UX Surface Map

### 3.1 — `meshx-client` (CLI)

| Command / Flag | Intended User | Frequency | Security Sensitivity | UX Change Safe? |
|---|---|---|---|---|
| `--bundle <path>` | End user / operator | Once (bootstrap) | HIGH — path to enrollment bundle | SAFE (output format only) |
| `--keystore <path>` | End user | Once (bootstrap) | HIGH — path to encrypted keystore | SAFE (output format only) |
| `--passphrase <string>` | End user | Every start | CRITICAL — decrypts identity key | FORBIDDEN (passphrase handling) |
| `--admin-pubkey <hex>` | Operator | Once (config) | HIGH — trust anchor | SAFE (output format only) |
| `--version` | Anyone | Ad hoc | None | SAFE |
| Bootstrap output (stdout) | End user | Once | Medium — reveals NodeID and seed list | SAFE (formatting) |

### 3.2 — `meshx-admin` (CLI)

| Command | Intended User | Frequency | Security Sensitivity | UX Change Safe? |
|---|---|---|---|---|
| `issue` | Admin operator | Per enrollment | HIGH — produces signed artifact | SAFE (output format, flag names) |
| `revoke` | Admin operator | Incident response | CRITICAL — permanent action, requires acknowledgment phrase | FORBIDDEN (acknowledgment flow) |
| `rotate-key` | Admin operator | Scheduled / incident | CRITICAL — changes trust anchor | FORBIDDEN (dual-sig flow) |
| `verify` | Admin operator / auditor | Ad hoc | Medium — reads artifact, no mutation | SAFE |
| `status` | Admin operator | Ad hoc | Low — displays pipeline state | SAFE |
| `--json` / `--human` | Anyone | Every invocation | None | SAFE |
| `--key <path>` | Admin operator | Every signing command | CRITICAL — path to private key | FORBIDDEN (key handling) |

### 3.3 — `meshx-activate` (CLI)

| Command | Intended User | Frequency | Security Sensitivity | UX Change Safe? |
|---|---|---|---|---|
| `ingest <file>` | Operator | Per artifact | HIGH — runs 6-stage verification | SAFE (output format) |
| `activate <hash> --operator <id>` | Operator | Per artifact | HIGH — explicit activation | FORBIDDEN (operator identity binding) |
| `status` | Operator / auditor | Ad hoc | Low — read-only | SAFE |
| `remove-old-key <hex> --operator <id>` | Operator | Post-rotation | HIGH — removes trust key | FORBIDDEN (key removal flow) |
| `verify <file>` | Operator / auditor | Ad hoc | Medium — verification only | SAFE |
| `--trusted_key <hex>` | Operator | Per ingest/verify | HIGH — specifies trust anchor | SAFE (flag position only) |

### 3.4 — Admin Panel (HTTP)

| Surface | Intended User | Frequency | Security Sensitivity | UX Change Safe? |
|---|---|---|---|---|
| `GET /` — main dashboard | Observer / operator | Continuous monitoring | Low — read-only view | SAFE (layout, styling) |
| Health bar display | Observer | Continuous | Low — aggregate status | SAFE |
| Certificate inspection | Operator | Ad hoc | Medium — shows fingerprint (truncated) | SAFE (display format) |
| Audit log table | Operator / auditor | Continuous | Medium — shows action outcomes | SAFE (sort, filter) |
| Profile parameter grid | Observer | Ad hoc | Low — read-only params | SAFE |
| Action forms (cert-issue, cert-revoke, profile-sign) | Admin operator | Per action | CRITICAL — triggers signing pipeline | FORBIDDEN (form fields, confirmation flow) |

### 3.5 — Installer Prompts

| Prompt / State | Intended User | Frequency | Security Sensitivity | UX Change Safe? |
|---|---|---|---|---|
| YubiKey touch prompt (admin installer) | Admin operator | Once per key gen | CRITICAL — physical presence proof | FORBIDDEN |
| Dry-run output (base installer) | Operator | Planning | Low — shows planned dirs | SAFE |
| Installer record (JSON) | Operator | Post-install verification | Low | SAFE |
| Node state display (UNCONFIGURED) | Operator | Post-install | Medium — reveals activation status | SAFE (format) |

### 3.6 — Mobile Screens (States Only)

| State | Meaning | Transition |
|---|---|---|
| PLATFORM_CHECK | Validating Android/iOS | Auto → BUNDLE_PARSE or FAILED |
| BUNDLE_PARSE | Reading enrollment JSON | Auto → ROLE_ENFORCE or FAILED |
| ROLE_ENFORCE | Confirming client-only | Auto → ENCLAVE_STORE or FAILED |
| ENCLAVE_STORE | Writing identity to secure enclave | Auto → RECORD or FAILED |
| PENDING | Onboarded, awaiting activation | Terminal (until explicit activate) |
| FAILED | Onboarding rejected | Terminal |

---

## 4 — Freeze & Mutability Map

| Component | Phase | Freeze Status | Rationale | Risk if Violated |
|---|---|---|---|---|
| `runtime/` (runtime.go, gossip.go, session.go, profile.go, phase8_api.go) | 8 | **FROZEN — MUST NOT CHANGE** | Core network enforcement gates. Phase 8 SessionGuard is the trust boundary. | Breaking session enforcement or gossip gates defeats zero-trust model |
| `bootstrap/` (bundle.go, state_machine.go, join.go) | 8 | **FROZEN — MUST NOT CHANGE** | Bootstrap identity flow. Bundle signature verification is the enrollment trust check. | Weakening bundle verification allows unauthorized enrollment |
| `keystore/` (storage.go) | 8 | **FROZEN — MUST NOT CHANGE** | AES-256-GCM + PBKDF2 key protection. Memory zeroing on decryption. | Key material exposure |
| `cert/` (lifecycle.go) | 8 | **FROZEN — MUST NOT CHANGE** | Certificate parsing, validation, expiry checking. | Invalid certificates accepted |
| `admin/` (action.go, intent.go, signer.go, confirmation.go, adapter.go, snapshot.go, panel.go, render.go) | 9 | **FROZEN — MUST NOT CHANGE** | ActionPipeline 6-stage flow, ConfirmationGate, read-only panel. | Bypassing confirmation or signing pipeline |
| `cmd/meshx-client/main.go` | 9 | **FROZEN — MUST NOT CHANGE** | Client entry point wiring. | Bootstrap flow broken |
| `activation/` (ingest.go, staging.go, rotation.go) | 10 | **FROZEN — MUST NOT CHANGE** | 6-stage ingestion pipeline, staging store, dual-signature rotation. | Artifact verification bypassed |
| `cli/meshx-admin/` (main.go) | 10 | **FROZEN — MUST NOT CHANGE** | Admin CLI intent → artifact pipeline. | Signing flow weakened |
| `installer/` (env.go, layout.go, state.go, installer.go) | 11 | **FROZEN — MUST NOT CHANGE** | Base installer framework. | Directory structure or permission enforcement broken |
| `installer/admin/` (yubikey.go, keygen.go, backup.go, setup.go) | 11 | **FROZEN — MUST NOT CHANGE** | YubiKey slot policy and admin key generation. | Hardware key boundary violated |
| `installer/node/` (node.go, service.go) | 11 | **FROZEN — MUST NOT CHANGE** | Node installer, fail-closed exit wiring, manual-start stubs. | Exit audit bypass or auto-start |
| `installer/mobile/` (mobile.go) | 11 | **FROZEN — MUST NOT CHANGE** | Mobile onboarding pipeline and role enforcement. | Mobile allowed as relay/exit |
| `cli/meshx-activate/` (main.go) | 11 | **FROZEN — MUST NOT CHANGE** | Standalone activation CLI. | Activation flow weakened |
| `docs/` (all *.md) | 11 | **CONDITIONALLY CHANGEABLE** | Documentation only. May be updated for accuracy. | None (documentation) |
| `.github/workflows/` (if created) | Future | **FULLY CHANGEABLE** | CI/CD pipeline. Does not exist yet. | N/A |
| `.gitignore` (if created) | Future | **FULLY CHANGEABLE** | Build artifact exclusions. Does not exist yet. | N/A |

---

## 5 — Open Verification Items (Updated)

Source: `docs/RELEASE_READINESS_REPORT.md` section 1.5, re-evaluated against current code.

| # | Item | Previous Status | Current Status | Evidence |
|---|---|---|---|---|
| 1 | `cert/lifecycle.go` has no test file | STILL OPEN | **STILL OPEN** | `find . -name "*_test.go"` confirms no `cert/*_test.go`. Package is used by `bootstrap/state_machine.go` (line 267: `cert.ParseCertificate`) but has zero unit coverage of its own. |
| 2 | `cmd/meshx-client/main.go` has no test file | STILL OPEN | **STILL OPEN** | No `cmd/meshx-client/*_test.go` exists. Entry point is integration-tested indirectly via bootstrap package tests. |
| 3 | Compiled binaries untracked in working directory | STILL OPEN | **STILL OPEN** | `git status` shows `meshx-client`, `meshx-admin`, `meshx-activate` as untracked. No `.gitignore` exists. |
| 4 | Stray file in `../core/node/` | DEFERRED | **DEFERRED** | Outside client repo boundary. Not this project's concern. |
| 5 | `meshx-admin` path non-obvious (`cli/` not `cmd/`) | STILL OPEN | **STILL OPEN** | No Makefile, no README in repo root documenting build paths. |
| 6 | No `.gitignore` | STILL OPEN | **STILL OPEN** | Confirmed absent. |
| 7 | YubiKey/enclave stubs in production source | STILL OPEN | **STILL OPEN** | `StubYubiKeyDetector` lives in `installer/admin/yubikey.go` (production file). `StubSecureEnclaveProvider` lives in `installer/mobile/mobile.go` (production file). `TestActionSigner` lives in `admin/signer.go`. These are compiled into release binaries. |

**New items discovered during this audit:**

| # | Item | Risk Level | Evidence |
|---|---|---|---|
| 8 | `bootstrap/state_machine.go` line 340: `decryptBundlePrivateKey` returns `"not yet implemented"` | HIGH | The bootstrap state machine will fail at `StateDecryptKeystore` if keystore does not already exist. This is the primary path for first-time bootstrap from an enrollment bundle. |
| 9 | `bootstrap/join.go` `ConnectToSeeds` returns `"not yet implemented"` | HIGH | The `StateJoinNetwork` step always fails. Bootstrap can reach `StateValidateCertificate` but never `StateReady`. |
| 10 | `admin/signer.go` `HardwareBackedSigner.Sign()` always returns `ErrSigningFailed` | HIGH | The production signer is a stub. Only `TestActionSigner` (in-memory) actually signs. The admin panel action forms (`POST /action/cert-issue` etc.) will fail in production until PIV library is integrated. |
| 11 | `admin/confirmation.go` `HardwareConfirmationGate.RequestConfirmation()` always times out | HIGH | Production confirmation gate blocks until context timeout and returns `ErrConfirmationTimeout`. Only `TestConfirmationGate` works. |
| 12 | `cert/lifecycle.go` uses placeholder OIDs (`1.3.6.1.4.1.99999.*`) | MEDIUM | Custom OIDs for role/platform/nodeID extraction from x509 certificates use private-use OIDs that must match whatever Phase 8 actually emits. |
| 13 | No `go.sum` file visible | LOW | Dependency integrity file not confirmed present. Single dependency (`golang.org/x/crypto`) but reproducibility requires `go.sum`. |

---

## 6 — Pilot Readiness Check

### Can a 3-node pilot be run TODAY with existing artifacts?

**No.** Three blocking issues prevent end-to-end operation:

| Blocker | Where | Severity | Detail |
|---|---|---|---|
| Bootstrap cannot complete | `bootstrap/state_machine.go:340` | CRITICAL | `decryptBundlePrivateKey` is unimplemented. First-time bootstrap from enrollment bundle fails. Workaround: pre-populate keystore manually. |
| Network join is a no-op | `bootstrap/join.go` | CRITICAL | `ConnectToSeeds` returns error unconditionally. No transport layer exists. Nodes cannot form sessions. |
| Admin signing is stubbed | `admin/signer.go:41` | CRITICAL | `HardwareBackedSigner.Sign()` always fails. No real signed artifacts can be produced via the panel or hardware path. Only `meshx-admin` CLI with a hex key file works (uses `TestActionSigner` path internally). |

### What CAN be run today:

| Activity | Works? | How |
|---|---|---|
| Install directory layout for any role | YES | `installer.Install()` — creates dirs, sentinel, record |
| Install node with fail-closed audit wiring | YES | `installer/node.InstallNode()` — creates audit config |
| Install admin operator (YubiKey detection path) | PARTIAL | `installer/admin.SetupAdminOperator()` — works with stubs; real YubiKey requires PIV library |
| Mobile onboarding state machine | YES | `installer/mobile.OnboardMobileClient()` — works with stub enclave |
| Issue enrollment artifact via CLI | YES | `meshx-admin issue --key admin.key ...` — uses hex key file, produces valid signed JSON |
| Ingest and verify artifacts | YES | `meshx-activate ingest` / `meshx-activate verify` — full 6-stage pipeline functional |
| Activate staged artifacts | YES | `meshx-activate activate` — transitions staged → activated |
| Key rotation (dual-signature) | YES | `meshx-admin rotate-key` + `meshx-activate ingest/activate` |
| View admin panel | PARTIAL | Panel renders but action forms fail (signer stub) |
| Run full test suite | YES | 232 tests, all pass with `-race` |

### What UX pain points will operators hit first:

1. **No README or Makefile.** Operator must know `meshx-admin` is at `cli/meshx-admin/`, not `cmd/`. Build commands are undocumented in the repo.
2. **Bootstrap fails on fresh machine.** The primary enrollment flow (`--bundle`) hits the unimplemented `decryptBundlePrivateKey`. Operator must pre-create a keystore file.
3. **Admin panel action forms silently fail.** The production signer returns `ErrSigningFailed`. No user-facing error message distinguishes "signer not configured" from other failures.
4. **YubiKey setup produces stubs, not real keys.** Without PIV library integration, `SetupAdminOperator` succeeds with `StubKeyGenerator` but the generated "key" is in-memory only and disappears on process exit.
5. **No output color or progress indicators.** All CLI output is plain text. Long operations (PBKDF2 at 100k iterations) produce no progress feedback.

---

*End of report. All findings are derived from direct source inspection at commit `3206b78`.*
