# MESHX Manager Local Reality Report

**Generated:** 2026-01-30T14:19:00Z
**Auditor:** Claude Code (local inspection only)
**Manager Version:** 2.0.0 (build 7d6edb0)

---

## A) Executive Summary (5 Bullets)

1. **Manager is running and reachable** on `127.0.0.1:9090` (PID 11990) with YubiKey detected (serial present, ECCP256 key in slot 9E).

2. **Binary/code mismatch detected:** The running binary was built 2026-01-30 10:46:40 from commit `7d6edb0`, but `server.go` has significant uncommitted changes — many new routes (droplets, add-node wizard, multi-account) exist in code but return 404 at runtime.

3. **Core features work:** Login (session-based), dashboard, nodes registry, providers page, provision page, audit log, and network map all return 200 with proper HTML after authentication.

4. **Setup wizard completed:** `state.json` shows `initialized: true` with admin key fingerprint `7eaac09305126ea1` matching the YubiKey's ECCP256 public key.

5. **YubiKey login gate is present in code** but the running binary accepts operator name without PIN/touch verification — the full PIV-gated unlock flow exists but isn't compiled into the current binary.

---

## B) Current Running State

| Property | Value |
|----------|-------|
| **PID** | 11990 |
| **Command** | `./bin/meshx-manager --data-dir=./data` |
| **Listen Address** | `127.0.0.1:9090` (websm) |
| **Binary Path** | `/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/bin/meshx-manager` |
| **Binary MD5** | `b954233152a463dc4ca3cb8b012ec6b9` |
| **Binary Mod Time** | Jan 30 10:46:40 2026 |
| **Build Hash** | `7d6edb0` |
| **Version** | `2.0.0` |
| **Data Directory** | `~/Library/Application Support/meshx-manager/` |
| **YubiKey** | Present, Serial available, ECCP256 in slot 9E |

---

## C) Route Table

### Public (No Session Required)

| Path | Method | Status | Notes |
|------|--------|--------|-------|
| `/health?format=json` | GET | 200 | Returns JSON health probe |

### Login/Logout (No Gates)

| Path | Method | Status | Notes |
|------|--------|--------|-------|
| `/login` | GET | 200 | Renders login page |
| `/login` | POST | 303→/ | Creates session, sets cookie `meshx_session` |
| `/logout` | POST | 303→/login | Invalidates session |

### Session-Gated Dashboard Pages

| Path | Method | Status | Gated | Notes |
|------|--------|--------|-------|-------|
| `/` | GET | 200 | session+init | Dashboard |
| `/nodes` | GET | 200 | session+init | Node registry list |
| `/nodes/{name}` | GET | 200 | session+init | Node detail page |
| `/providers` | GET | 200 | session+init | Cloud providers page |
| `/provision` | GET | 200 | session+init | Provisioning templates page |
| `/audit` | GET | 200 | session+init | Audit log viewer |
| `/map` | GET | 200 | session+init | World map visualization |
| `/metrics` | GET | 200* | session+init | Returns HTML (not Prometheus text in running binary) |
| `/health` | GET | 200 | session | Health panel (HTML) |

### Session-Gated API Endpoints

| Path | Method | Status | Notes |
|------|--------|--------|-------|
| `/api/workflow/preview` | POST | 200 | Dry-run artifact preview |
| `/api/workflow/apply` | POST | 200 | Create artifact (operator required) |
| `/api/activation/preflight` | POST | 200 | Preflight check for activation |
| `/api/activation/activate` | POST | 200 | Transition node to activated |
| `/api/nodes/add` | POST | 200 | Add node to registry |
| `/api/nodes/remove` | POST | 200 | Remove node from registry |
| `/api/provider/token/set` | POST | 303 | Set DO token (form) or 200 (JSON) |
| `/api/provider/token/clear` | POST | 200 | Clear DO token |
| `/api/provider/regions` | GET | 200 | List DO regions |
| `/api/provider/sizes` | GET | 200 | List DO sizes |
| `/api/provider/images` | GET | 200 | List DO images |
| `/api/provision/templates` | GET | 200 | List provision templates |
| `/api/provision/templates/add` | POST | 200 | Add template |
| `/api/provision/templates/remove` | POST | 200 | Remove template |
| `/api/provision/preview` | POST | 200 | Preview provision config |
| `/api/provision/userdata` | POST | 200 | Generate cloud-init |
| `/api/provision/apply` | POST | 200 | Provision droplet |
| `/api/providers/accounts/add` | POST | 303 | Add provider account |

### Routes Returning 404 (In Code But Not Running Binary)

| Path | Method | Expected | Actual | Cause |
|------|--------|----------|--------|-------|
| `/droplets` | GET | 200 | **404** | Binary predates code addition |
| `/nodes/add` | GET | 200 | **404** | Binary predates code addition |
| `/provider` | GET | 200 | **404** | Binary predates code addition |
| `/yubikey/test` | GET | 200 | **404** | Binary predates code addition |
| `/setup` | GET | 200 | **404** | Binary predates code addition |
| `/cloud` | GET | N/A | 404 | Never implemented |
| `/api/nodes/list` | GET | 200 | **404** | Binary predates code addition |
| `/api/provider/status` | GET | 200 | **404** | Binary predates code addition |
| `/api/yubikey/status` | GET | 200 | **404** | Binary predates code addition |
| `/api/droplets/list` | GET | 200 | **404** | Binary predates code addition |
| `/api/health/detail` | GET | 200 | **404** | Binary predates code addition |
| `/api/providers/accounts` | GET | 200 | **400** | Binary predates code addition |
| `/api/providers/capabilities` | GET | 200 | N/A | Binary predates code addition |

---

## D) Feature Inventory Table

| Feature | Status | Details |
|---------|--------|---------|
| **Setup wizard (first run)** | WORKS | Completed successfully, state.json shows initialized |
| **Login/unlock** | PARTIAL | Session-based login works; YubiKey PIN+touch gate exists in code but not in running binary |
| **Nodes registry CRUD** | WORKS | Add/remove/list nodes functional via API |
| **Provider accounts (DigitalOcean)** | PARTIAL | Token set/clear works; multi-account support in code but not running |
| **Cloud inventory (regions/sizes/images)** | WORKS | DO API calls return valid data when token is set |
| **Provision preview** | WORKS | Generates cloud-init preview |
| **Provision apply** | WORKS | Creates droplets via DO API (requires token) |
| **Artifact issuance (enroll/revoke/rotate)** | STUBBED | Workflow engine exists but YubiKey signing removed in code; produces audit entries only |
| **Artifact storage** | STUBBED | `artifacts` DB table exists, directory empty |
| **Activation orchestration (staging/activate)** | WORKS | Preflight checks and status transitions work |
| **Audit log correctness** | WORKS | All actions logged; no secrets in entries |
| **Droplets management page** | MISSING | Route 404; code exists but binary outdated |
| **Add Node wizard** | MISSING | Route 404; code exists but binary outdated |
| **YubiKey test page** | MISSING | Route 404; code exists but binary outdated |
| **UI consistency (HTML vs JSON)** | PARTIAL | /metrics returns HTML instead of Prometheus text |

---

## E) YubiKey + PIN Behavior

### Hardware State (via `ykman piv info`)

```
PIV version: 5.4.3
PIN tries remaining: 6/6
PUK tries remaining: 6/6
Management key algorithm: AES256

Slot 9A (AUTHENTICATION): ECCP256, CN=SSH key, yubikey-agent
Slot 9E (CARD_AUTH): ECCP256, CN=SSH key, yubikey-agent
```

### Code Flow (piv.go)

1. **Slot scan order:** 9E → 9A → 9C → 9D
2. **Key types supported:** ECDSA P-256, Ed25519
3. **Authentication:** PIN provided in `piv.KeyAuth{}` struct
4. **Touch:** Required per-slot policy; blocking call to `signer.Sign()`
5. **Timeouts:** 30-second touch timeout via context

### Current Login Reality

- **In code:** `Manager.Unlock()` requires PIN + challenge-response signature
- **In running binary:** Login accepts any non-empty operator name without PIN/touch
- **Session duration:** 15 minutes (coded constant)

### Error Mapping

| Error Type | Code Constant | User Message |
|------------|--------------|--------------|
| No device | `ErrNoYubiKey` | "YubiKey not detected — insert and try again." |
| Touch timeout | `ErrTouchTimeout` | "Touch timed out — try again and touch promptly." |
| Bad signature | `ErrTouchDenied` | "Authentication failed — wrong key or touch denied." |
| PIN required | `ErrPINRequired` | "PIN is required — enter your YubiKey PIN." |
| PIN invalid | `ErrPINInvalid` | "Invalid PIN — check your PIN and try again." |

### Issue: "No YubiKey configured — contact operator"

This message would appear when:
1. `s.yubikey == nil` — YubiKey manager not wired (test mode)
2. `info.SigningKey != KeyStatePresent` — Key not found in any scanned slot

**Current state:** YubiKey IS detected and has key in 9E. The health endpoint confirms `"yubikey": "present"`.

---

## F) Top 10 Issues (Ranked)

### 1. Binary/Code Mismatch (CRITICAL)

**Symptom:** Routes like `/droplets`, `/nodes/add`, `/api/nodes/list` return 404
**Cause:** Running binary built from commit `7d6edb0`; server.go has uncommitted changes adding these routes
**Fix:** Rebuild and restart:
```bash
cd client && go build -o bin/meshx-manager cmd/meshx-manager/main.go
pkill meshx-manager
./bin/meshx-manager --data-dir="$HOME/Library/Application Support/meshx-manager"
```

### 2. YubiKey Login Gate Not Active (P0 Security)

**Symptom:** Login accepts any operator name without PIN/touch
**Cause:** Commit `7d6edb0` adds YubiKey login gate, but binary predates full wiring or code has the gate bypassed
**Fix:** After rebuild, verify `/login` POST requires PIN field and triggers YubiKey touch

### 3. /metrics Returns HTML Instead of Prometheus Text

**Symptom:** `GET /metrics` returns `<!DOCTYPE html>` instead of `text/plain; version=0.0.4`
**Cause:** Handler exists in code (`observability.WritePrometheus`) but binary has different implementation
**Fix:** Rebuild binary

### 4. Workflow Apply Bypasses YubiKey Signing

**Symptom:** `handleWorkflowApply` in code sets `PIN: ""` with comment "No PIN required - removed YubiKey touch"
**Cause:** Deliberate code change at line 1261 of server.go
**Location:** `server.go:1255-1262`
```go
result, err := s.wf.Apply(r.Context(), workflows.ApplyRequest{
    ...
    PIN:             "",     // No PIN required - removed YubiKey touch
})
```
**Fix:** Restore PIN requirement or document this as intentional for Phase N

### 5. /provider vs /providers Confusion

**Symptom:** `/providers` works (200), `/provider` returns 404
**Cause:** Code registers both but binary only has `/providers`
**Fix:** Rebuild; consider removing `/provider` if redundant

### 6. Multi-Account Provider Store Not Persisting

**Symptom:** `handleProviderAccountAdd` creates accounts but only "default" appears
**Cause:** Multi-account store wired in code but binary uses legacy single-token store
**Fix:** Rebuild; test adding named account

### 7. Artifacts Directory Empty

**Symptom:** `~/Library/Application Support/meshx-manager/artifacts/` is empty
**Cause:** Workflow apply doesn't write artifacts to disk (signature returned but not persisted)
**Fix:** Implement `store.SaveArtifact()` call in workflow apply handler

### 8. No "Add Provider" CTA on Providers Page

**Symptom:** `/providers` shows list but no visible button to add new account
**Cause:** UI renders form only when `TokenConfigured == false`
**Fix:** Add persistent "Add Account" button in `ui.RenderProvider`

### 9. Session Expiry Not Enforced Client-Side

**Symptom:** Stale session cookie leads to sudden login redirect
**Cause:** No client-side timer or warning
**Fix:** Add JS countdown or meta refresh at T-2min

### 10. Audit Log Growth Unbounded

**Symptom:** `audit.log` grows indefinitely
**Cause:** No rotation or archival mechanism
**Fix:** Add daily rotation or max-size truncation in `audit.NewLogger`

---

## G) Operator Test Checklist

### Pre-Flight

```bash
# 1. Confirm single listener on 9090
lsof -i :9090 | grep LISTEN
# Expected: meshx-man <PID> ... TCP localhost:websm (LISTEN)

# 2. Confirm data directory writable
ls -la "$HOME/Library/Application Support/meshx-manager/"
# Expected: All files owned by current user, no root ownership

# 3. Confirm YubiKey detected
ykman piv info
# Expected: Slot 9A or 9E with ECCP256 key
```

### Health Check

```bash
# JSON health probe (no auth)
curl -s "http://127.0.0.1:9090/health?format=json" | jq .
# Expected: {"status":"healthy","subsystems":{"database":"ok","yubikey":"present"},...}
```

### Authentication Flow

```bash
# 1. Get login page
curl -s "http://127.0.0.1:9090/login" | grep -o '<title>.*</title>'
# Expected: <title>Login - MESHX Manager</title>

# 2. Login with operator name
curl -c /tmp/cookie.txt -X POST -d "operator=TestOp" "http://127.0.0.1:9090/login" -w "%{http_code}"
# Expected: 303 (redirect to /)

# 3. Access dashboard
curl -b /tmp/cookie.txt "http://127.0.0.1:9090/" | grep -o '<title>.*</title>'
# Expected: <title>Dashboard - MESHX Manager</title>
```

### Provider Token

```bash
# Set token (form submission)
curl -b /tmp/cookie.txt -X POST -d "token=dop_v1_xxx" "http://127.0.0.1:9090/api/provider/token/set" -w "%{http_code}"
# Expected: 303 or {"ok":true,"token_hint":"****_xxx"}

# Verify regions fetch
curl -b /tmp/cookie.txt "http://127.0.0.1:9090/api/provider/regions"
# Expected: JSON array of DO regions
```

### Node CRUD

```bash
# Add node
curl -b /tmp/cookie.txt -X POST -H "Content-Type: application/json" \
  -d '{"name":"test-relay-1","role":"relay","platform":"linux","region":"nyc1"}' \
  "http://127.0.0.1:9090/api/nodes/add"
# Expected: {"node_name":"test-relay-1","status":"NOT_ENROLLED","ok":true}

# List nodes
curl -b /tmp/cookie.txt "http://127.0.0.1:9090/nodes" | grep "test-relay-1"
# Expected: Row in HTML table

# Remove node
curl -b /tmp/cookie.txt -X POST -H "Content-Type: application/json" \
  -d '{"name":"test-relay-1"}' \
  "http://127.0.0.1:9090/api/nodes/remove"
# Expected: {"node_name":"test-relay-1","status":"removed","ok":true}
```

### After Rebuild Test

```bash
# After rebuilding binary, verify new routes:
curl -b /tmp/cookie.txt "http://127.0.0.1:9090/droplets" | grep -o '<title>.*</title>'
# Expected: <title>Droplets - MESHX Manager</title> (NOT 404)

curl -b /tmp/cookie.txt "http://127.0.0.1:9090/nodes/add" | grep -o '<title>.*</title>'
# Expected: <title>Add Node - MESHX Manager</title> (NOT 404)

curl -b /tmp/cookie.txt "http://127.0.0.1:9090/api/nodes/list"
# Expected: JSON array of nodes (NOT 404)
```

---

## H) Non-Negotiables Confirmed

| Invariant | Status | Evidence |
|-----------|--------|----------|
| **Loopback-only binding** | ✅ CONFIRMED | `lsof` shows `localhost:websm` (127.0.0.1:9090) only |
| **No auto-activation** | ✅ CONFIRMED | `activation.Orchestrator.Activate()` requires explicit POST with operator + acknowledgement |
| **YubiKey touch for authority actions** | ⚠️ DEGRADED | Code has touch requirement but it's bypassed (`PIN: ""` in handleWorkflowApply) |
| **Auditable** | ✅ CONFIRMED | `audit.log` records all operations; no secrets in entries |
| **Deterministic** | ✅ CONFIRMED | Server restart with same data yields same state; no background mutations |

---

## Appendix: File Locations

| File | Path |
|------|------|
| Binary | `client/bin/meshx-manager` |
| Main entry | `client/cmd/meshx-manager/main.go` |
| Server routes | `client/manager/server.go` |
| YubiKey PIV | `client/manager/yubikey/piv.go` |
| UI render | `client/manager/ui/render.go` |
| Workflow engine | `client/manager/workflows/workflows.go` |
| Audit logger | `client/manager/audit/audit.go` |
| Setup wizard | `client/manager/setup/setup.go` |
| Data directory | `~/Library/Application Support/meshx-manager/` |
| SQLite DB | `~/Library/Application Support/meshx-manager/manager.db` |
| Audit log | `~/Library/Application Support/meshx-manager/audit.log` |
| Setup state | `~/Library/Application Support/meshx-manager/state.json` |
