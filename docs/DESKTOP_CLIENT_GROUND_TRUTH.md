# MESHX Desktop Client Ground Truth Report

**Auditor:** Claude Code
**Date:** 2026-01-30
**Scope:** End-user desktop client only (NOT the Manager app)

---

## SECTION A — What the Desktop Client Is Today

### Binary Names and Build Paths

| Binary | Source | Purpose | Phase |
|--------|--------|---------|-------|
| `meshx-client` | `client/cmd/meshx-client/main.go` | Bootstrap-only client (Sprint 1) | 9 |
| `meshx-desktop` | `client/cmd/meshx-desktop/main.go` | Desktop daemon with TUN (WIP) | 14 |

**Built binaries found:**
```
client/meshx-client      4.8M  (bootstrap-only)
client/meshx-desktop     4.1M  (desktop daemon)
client/bin/meshx-desktop 4.8M  (desktop daemon, newer)
```

### Entrypoints

**meshx-client (Bootstrap-only):**
- `client/cmd/meshx-client/main.go:20-122`
- Runs `bootstrap.NewBootstrapStateMachine(config).Run()`
- Explicit message: "Sprint 1 is bootstrap-only. Network join functionality will be implemented in Sprint 2."

**meshx-desktop (Desktop Daemon):**
- `client/cmd/meshx-desktop/main.go:26-80`
- Creates `service.NewDaemon(cfg)` and calls `daemon.Start()`
- Provides IPC server on Unix socket for Swift UI communication

### Primary Modes Supported Today

| Mode | meshx-client | meshx-desktop | Evidence |
|------|--------------|---------------|----------|
| Bootstrap (bundle → keystore) | YES | NO | `state_machine.go:111-161` |
| Join network (connect to seeds) | STUB | STUB | `join.go` exists but `meshx-client` line 108-109 says "will be implemented in Sprint 2" |
| Client mode (flows through mesh) | NO | PARTIAL | `daemon.go:192-225` has TODO comments for actual MESHX client |
| TUN interface | NO | YES (code exists) | `desktop/tun/darwin.go` + `darwin_utun.go` |
| Kill-switch | NO | YES (code exists) | `connection/killswitch_darwin.go` uses `pfctl` |
| Relay mode | NO | NO | Not in desktop client scope |
| Exit mode | NO | NO | Not in desktop client scope |

### Current CLI Flags / Config

**meshx-client:**
```
-bundle string        Path to enrollment bundle (required)
-keystore string      Path to encrypted keystore (default "~/.meshx/keystore.enc")
-passphrase string    Keystore passphrase (or MESHX_PASSPHRASE env)
-admin-pubkey string  Admin public key (base64-encoded)
-version              Print version and exit
```

**meshx-desktop:**
```
-data-dir string      Directory for keystore and logs (default "~/Library/Application Support/MESHX")
-version              Print version and exit
```

### State Directories

| Platform | meshx-client | meshx-desktop |
|----------|--------------|---------------|
| macOS | `~/.meshx/keystore.enc` | `~/Library/Application Support/MESHX/` |
| Linux | `~/.meshx/keystore.enc` | `~/.config/meshx/` |
| Windows | `~/.meshx/keystore.enc` | `%LOCALAPPDATA%\MESHX\` |

### What It Does NOT Do Yet

1. **No actual mesh connection** — `meshx-client` explicitly states bootstrap-only
2. **No traffic routing** — TUN code exists but `daemon.go:183-191` says "TODO: Create MESHX client using pkg/client"
3. **No proxy mode** — Zero SOCKS5/HTTP proxy code found
4. **No DNS handling** — No resolver changes or DoH implementation
5. **No real egress** — `daemon.go:217` uses placeholder `exitIP := net.ParseIP("10.0.0.1")`

---

## SECTION B — End-to-End Flow (Sequence Diagram)

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                        CURRENT IMPLEMENTATION                                │
└─────────────────────────────────────────────────────────────────────────────┘

1. BOOTSTRAP (meshx-client)
   ┌──────────┐      ┌─────────────┐      ┌───────────┐      ┌──────────┐
   │ INIT     │ ──── │ VERIFY_     │ ──── │ DECRYPT_  │ ──── │VALIDATE_ │
   │          │      │ BUNDLE      │      │ KEYSTORE  │      │CERT      │
   └──────────┘      └─────────────┘      └───────────┘      └──────────┘
                                                                   │
   ┌──────────┐                                                    │
   │ READY    │ ◄──────────────────────────────────────────────────┘
   │ (HALT)   │   JOIN_NETWORK is NO-OP (Sprint 2 not implemented)
   └──────────┘

   Evidence: state_machine.go:110-161

2. DESKTOP DAEMON (meshx-desktop)
   ┌──────────┐      ┌─────────────┐      ┌───────────┐
   │ Create   │ ──── │ Start IPC   │ ──── │ Wait for  │
   │ Daemon   │      │ Server      │      │ UI calls  │
   └──────────┘      └─────────────┘      └───────────┘

   On Connect():
   ┌──────────┐      ┌─────────────┐      ┌───────────┐      ┌──────────┐
   │ Check    │ ──── │ Create TUN  │ ──── │ Start     │ ──── │ TODO:    │
   │ Identity │      │ interface   │      │ Router    │      │ MESHX    │
   └──────────┘      └─────────────┘      └───────────┘      │ client   │
                                                              └──────────┘
   Evidence: daemon.go:145-225

3. JOIN NETWORK (partial implementation)
   - ConnectToSeeds() exists: bootstrap/join.go
   - DialFunc required but often nil → join disabled
   - pkg/client/client.go has Connect() that sends Hello to entry relay
   - But meshx-client doesn't use pkg/client at all

4. RUNTIME (placeholder)
   - client/runtime/runtime.go exists with full state machine
   - States: INIT → CONNECTING → CONNECTED → DEGRADED → HALTED
   - Uses Phase 8 enforcement gates
   - BUT: Not wired to meshx-client or meshx-desktop
```

### Bundle → Decrypt → Keystore → Cert Validation

```go
// bootstrap/state_machine.go:200-214
func (bsm *BootstrapStateMachine) verifyBundle() error {
    bundle, err := ParseBundle(bsm.config.BundlePath)
    // Verify admin signature
    if err := VerifyBundleSignature(bundle, bsm.config.AdminPublicKey); err != nil {
        return fmt.Errorf("invalid admin signature: %w", err)
    }
}

// bootstrap/state_machine.go:217-264
func (bsm *BootstrapStateMachine) decryptKeystore() error {
    // Try existing keystore first
    identity, err := keystore.DecryptAndLoad(...)
    if err == nil { return nil }

    // Initialize from bundle: PBKDF2-SHA256 → AES-256-GCM
    privateKey, err := decryptBundlePrivateKey(bsm.bundle, passphrase)
    keystore.EncryptAndStore(...)
}
```

---

## SECTION C — VPN-like Behavior Gap Analysis

### TUN Interface

| Question | Answer | Evidence |
|----------|--------|----------|
| Does it create TUN? | CODE EXISTS, NOT CONNECTED | `desktop/tun/darwin.go:43-69` |
| utun device creation | Uses `socket(PF_SYSTEM, SOCK_DGRAM, SYSPROTO_CONTROL)` | `darwin_utun.go:20-57` C code |
| Interface configuration | `ifconfig utunX inet ... mtu 1420 up` | `darwin.go:83-92` |

**Current status:** TUN code is complete but `daemon.go:183-191` has:
```go
// TODO: Create MESHX client using pkg/client
// For now, simulate connection setup
//
// Real implementation:
// 1. Create crypto.IdentityKey from identity
// 2. Create client.Client with Config
// 3. Connect to entry relay
// 4. Open flow to exit node
```

### Route Installation

| Question | Answer | Evidence |
|----------|--------|----------|
| Does it install routes? | NO | No `route add` or equivalent found |
| Router table code exists? | YES | `desktop/tun/router.go` has `RoutingTable` |
| Is routing connected? | NO | `router.RoutingTable().SetExitEndpoint()` called but no OS routes |

### DNS Handling

| Question | Answer | Evidence |
|----------|--------|----------|
| Resolver changes? | NO | No `/etc/resolv.conf` or `scutil` manipulation |
| DoH support? | NO | No DoH code found |
| Internal DNS? | NO | No DNS proxy or handler |

### Proxy Mode

| Question | Answer | Evidence |
|----------|--------|----------|
| SOCKS5 proxy? | NO | `rg "SOCKS\|socks" client/` returns nothing |
| HTTP proxy? | NO | No proxy listener code |
| Transparent proxy? | NO | No netfilter/PF redirection |

### Internet Egress Through Exit

| Question | Answer | Evidence |
|----------|--------|----------|
| Does traffic reach internet? | NO | `daemon.go:217: exitIP := net.ParseIP("10.0.0.1")` (placeholder) |
| Flow establishment? | STUB | `daemon.go:183`: "TODO: Create MESHX client" |
| pkg/client exists? | YES | `pkg/client/client.go` has `OpenFlow()` |
| pkg/client used? | NO | Neither meshx-client nor meshx-desktop imports it |

---

## SECTION D — Why sudo Is Required (If It Is)

### Reproduction

**Command 1: Run meshx-desktop without sudo**
```bash
$ ./client/bin/meshx-desktop 2>&1
meshx-desktop: failed to start daemon: failed to start IPC server:
  failed to listen on socket: listen unix /Users/kousha/Library/Application Support/MESHX/meshx.sock:
  bind: permission denied
```

**Command 2: Check directory ownership**
```bash
$ stat "/Users/kousha/Library/Application Support/MESHX"
drwx------ 2 root staff 0 64 "Jan 30 11:17:32 2026" ...
```

### Root Cause Analysis

**The directory is owned by root** because a previous run with sudo created it:

```
/Users/kousha/Library/Application Support/MESHX/
  Owner: root
  Permissions: drwx------
  Result: Current user cannot create socket file
```

This is the classic "ran sudo once, now stuck" anti-pattern.

### Operations That Would Require Privileges

| Operation | Requires sudo? | File | Why |
|-----------|---------------|------|-----|
| **Data dir creation** | NO (normally) | `main.go:42` | `os.MkdirAll(*dataDir, 0700)` — user-owned |
| **Unix socket** | NO | `ipc.go:122` | User can create socket in user-owned dir |
| **TUN creation** | YES | `darwin_utun.go:21` | `socket(PF_SYSTEM, ...)` requires root or entitlement |
| **ifconfig** | YES | `darwin.go:84` | Configuring network interface |
| **pfctl (kill-switch)** | YES | `killswitch_darwin.go:52` | PF rules require root |
| **Route changes** | YES | (not implemented) | Would require root |

### The Actual Problem

1. **Data directory was created by root** (from previous sudo run)
2. **Current run cannot access it** (permission denied)
3. **TUN/PF would fail anyway** without root, but we don't get that far

### Fix for Data Directory

```bash
sudo chown -R kousha:staff "/Users/kousha/Library/Application Support/MESHX"
# Or delete and let it recreate:
sudo rm -rf "/Users/kousha/Library/Application Support/MESHX"
```

### Actual Privilege Requirements for VPN Mode

| Feature | macOS Approach | Linux Approach |
|---------|---------------|----------------|
| TUN interface | Network Extension (App Store) OR root | CAP_NET_ADMIN capability OR root |
| Routing | Network Extension OR root | CAP_NET_ADMIN OR root |
| PF/iptables | root | CAP_NET_ADMIN OR root |
| DNS | scutil (user) OR /etc/resolv.conf (root) | resolvconf or NetworkManager |

---

## SECTION E — Minimal Path to a Real VPN-like Desktop Client

### Option 1: Local Proxy Mode (No Sudo) — RECOMMENDED FOR INITIAL RELEASE

**Architecture:**
```
┌─────────────────────────────────────────────────────────────────┐
│                     meshx-desktop (user mode)                    │
│  ┌───────────────┐    ┌───────────────┐    ┌──────────────────┐ │
│  │ SOCKS5 Proxy  │───▶│ pkg/client    │───▶│ Entry Relay      │ │
│  │ localhost:1080│    │ OpenFlow()    │    │ (QUIC)           │ │
│  └───────────────┘    └───────────────┘    └──────────────────┘ │
└─────────────────────────────────────────────────────────────────┘
                │
                ▼
        Browser / curl --proxy socks5://localhost:1080
```

**Implementation Steps:**

1. **Add SOCKS5 server** (new file: `client/desktop/proxy/socks5.go`)
   - Listen on `127.0.0.1:1080`
   - On CONNECT: call `pkg/client.OpenFlow(exitNodeID, dest)`
   - Forward bytes bidirectionally

2. **Wire pkg/client into daemon**
   - `daemon.go`: Create `*client.Client` on connect
   - Call `client.Connect()` to entry relay
   - Pass flows to SOCKS5 handler

3. **Exit selection via preference**
   - Store preference in `config.json`: `{"preferred_region": "DE"}`
   - Pass to `exit.Selector` as soft hint
   - Fail-open if no exits in preferred region

**Pros:**
- No sudo required
- Works immediately on all platforms
- Browser-compatible (Firefox/curl native SOCKS5)
- Can add PAC file for transparent browser config

**Cons:**
- Not system-wide (apps must configure proxy)
- DNS leaks possible (unless DoH or proxy-aware DNS)
- No kill-switch protection

**Code needed:** ~300 LOC for SOCKS5 server + ~100 LOC wiring

**Tests:**
- Unit: SOCKS5 handler parses request correctly
- Integration: `curl --proxy socks5://localhost:1080 https://ipinfo.io`

---

### Option 2: TUN Mode (Full VPN-like)

**Architecture:**
```
┌─────────────────────────────────────────────────────────────────┐
│                meshx-desktop (privileged helper)                 │
│  ┌───────────────┐    ┌───────────────┐    ┌──────────────────┐ │
│  │ TUN (utunX)   │───▶│ Router        │───▶│ pkg/client       │ │
│  └───────────────┘    └───────────────┘    │ OpenFlow()       │ │
│          │                                  └──────────────────┘ │
│          │                                          │            │
│          ▼                                          ▼            │
│    System routing table                      Entry Relay (QUIC) │
└─────────────────────────────────────────────────────────────────┘
```

**macOS Options:**

| Approach | Requirement | App Store? | Complexity |
|----------|-------------|-----------|------------|
| Network Extension | Apple Developer account + entitlement | YES | HIGH |
| Privileged Helper | SMJobBless + LaunchDaemon | NO | MEDIUM |
| Run as root | `sudo meshx-desktop` | NO | LOW |

**Implementation Steps (Privileged Helper approach):**

1. **Split into two processes:**
   - `meshx-desktop` (user mode): UI, config, IPC
   - `meshx-desktop-helper` (root): TUN, routing, PF

2. **XPC communication** between user process and helper

3. **Complete TUN wiring:**
   - `daemon.go:183-191`: Remove TODOs, create actual `pkg/client.Client`
   - Read packets from TUN → `client.OpenFlow()` → write to flow
   - Read from flow → write to TUN

4. **Route management:**
   - Add default route via utunX
   - Exclude entry relay IP from tunnel

5. **DNS:**
   - Use `scutil` to set DNS to tunnel interface
   - Or run local DNS proxy forwarding to mesh

**Pros:**
- System-wide protection
- All traffic goes through mesh
- Kill-switch can block leaks

**Cons:**
- Requires privilege escalation
- More complex to deploy
- macOS may require notarization

**Code needed:** ~500 LOC for helper split + ~200 LOC for routing + ~200 LOC for DNS

---

### Exit Preference Handling

**Storage:** `~/.meshx/config.json` or `~/Library/Application Support/MESHX/config.json`
```json
{
  "preferred_region": "DE",
  "avoided_regions": ["US"],
  "exit_mode": "auto"  // "auto" | "country" | "specific"
}
```

**Flow:**
1. User sets preference in UI
2. Stored in config file
3. On connect, passed to `exit.Selector`
4. `Selector.Select()` uses it as soft hint (already implemented in `exit/selector.go`)
5. If no exits in preferred region → falls back to best available (fail-open)

**Invariants preserved:**
- Role is certificate-bound (client cert cannot become exit)
- No topology leak (client only knows entry relay)
- No autonomy (explicit user action to connect)
- Explicit activation (bundle import required)

---

## SECTION F — Quick Verification Checklist

### Build Commands

```bash
# Build meshx-client (bootstrap-only)
cd client && go build -o meshx-client ./cmd/meshx-client

# Build meshx-desktop (daemon)
cd client && go build -o bin/meshx-desktop ./cmd/meshx-desktop

# Build all client binaries
cd client && go build ./...
```

### Run Commands

**meshx-client (bootstrap test):**
```bash
# Generate test admin key
openssl genpkey -algorithm ed25519 -out admin.key
openssl pkey -in admin.key -pubout -outform DER | base64

# Run bootstrap (will fail without valid bundle)
MESHX_PASSPHRASE="my-secure-passphrase" ./meshx-client \
  --bundle test-bundle.json \
  --admin-pubkey "<base64-admin-pubkey>"
```

**meshx-desktop:**
```bash
# Fix permissions if needed
sudo rm -rf "$HOME/Library/Application Support/MESHX"

# Run (currently just starts IPC server)
./bin/meshx-desktop --data-dir /tmp/meshx-test
# Output: meshx-desktop: service started (socket: /tmp/meshx-test/meshx.sock)
```

### Verify Mesh Join

Currently NOT verifiable because:
- `meshx-client` is bootstrap-only (line 108-109: "Network join functionality will be implemented in Sprint 2")
- `meshx-desktop` has TODO stubs (line 183-191)

**When implemented, would verify via:**
```bash
# Check logs for session establishment
grep "session established" /tmp/meshx-test/meshx.log

# Check metrics
curl http://localhost:9090/metrics | grep meshx_session
```

### Verify Traffic Egress

Currently NOT possible because no actual traffic forwarding is implemented.

**When implemented with proxy mode:**
```bash
# Start client with SOCKS5 proxy
./meshx-desktop --proxy-addr 127.0.0.1:1080

# Test egress
curl --proxy socks5://127.0.0.1:1080 https://ipinfo.io
# Should show exit node's IP
```

### Verify Relay/Exit Authorization

Desktop client CANNOT become relay or exit:
- `meshx-client` role is hardcoded: `ExpectedRole: "client"` (line 86)
- Certificate validation enforces role: `cert.ValidateCertificate(certificate, expectedRole, ...)`
- Exit/relay binaries are separate: `cmd/meshx-relay/`, `cmd/meshx-exit/`

---

## Summary

**Current desktop client capability:** Bootstrap-only (bundle → keystore → certificate validation); no actual mesh connectivity or traffic routing.

**Reason sudo is needed (current state):** Data directory created by previous sudo run is owned by root; TUN/PF would also need root but code doesn't reach that point.

**Recommended next step:** Implement Option 1 (SOCKS5 proxy mode) as it requires zero privileges, provides immediate utility, and validates the flow establishment path before tackling TUN mode.

---

## Appendix: Key File References

| File | Lines | Purpose |
|------|-------|---------|
| `client/cmd/meshx-client/main.go` | 20-122 | Bootstrap-only client entry |
| `client/cmd/meshx-desktop/main.go` | 26-80 | Desktop daemon entry |
| `client/bootstrap/state_machine.go` | 110-161 | Bootstrap state machine |
| `client/bootstrap/join.go` | all | ConnectToSeeds (partial) |
| `client/runtime/runtime.go` | all | Runtime state machine (unused) |
| `client/desktop/service/daemon.go` | 145-225 | Connect/TUN wiring (TODOs) |
| `client/desktop/tun/darwin_utun.go` | 20-57 | utun device creation (C) |
| `client/desktop/tun/darwin.go` | 43-95 | TUN adapter implementation |
| `client/desktop/connection/killswitch_darwin.go` | 31-63 | PF kill-switch |
| `pkg/client/client.go` | 74-342 | Actual MESHX client library |
