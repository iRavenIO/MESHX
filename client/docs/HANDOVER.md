# MESHX Manager — Handover Documentation

**Date:** 2026-01-28
**Status:** Phase A–D complete. App builds, runs, and displays as a native macOS GUI.
**Author:** Session continuation (Claude Code)

---

## 1. What This Project Is

MESHX Manager is a **native macOS operator control panel** that manages MESHX overlay-network nodes. It is built as a SwiftUI application that embeds the entire operator backend as a Go shared library (`libmanagercore.dylib`) loaded at runtime via `dlopen`. There is **zero HTTP networking** — all communication between the UI and the Go core is direct in-process function calls through a C ABI bridge.

---

## 2. Repository Layout (under `client/`)

```
client/
├── go.mod                          # Go module: github.com/iRavenIO/MESHX/client
├── go.sum                          # Dependency lock
│
├── managercore/                    # ★ Embedded Go library (Phase A)
│   ├── core.go                     #   Core struct + 29 public methods
│   └── core_test.go                #   22 unit tests
│
├── managerbridge/                  # ★ C ABI shared library (Phase B)
│   ├── bridge.go                   #   27 cgo-exported C functions
│   ├── libmanagercore.dylib        #   Compiled arm64 Mach-O (6.4 MB)
│   └── libmanagercore.h            #   Auto-generated C header
│
├── manager_app/                    # ★ SwiftUI macOS app (Phase C)
│   └── macos/
│       ├── Package.swift           #   Swift package manifest (3 targets)
│       ├── MESHXManager.app/       #   Runnable .app bundle
│       │   └── Contents/
│       │       ├── Info.plist      #   Bundle metadata
│       │       └── MacOS/
│       │           ├── MESHXManagerApp  # Binary symlink/copy
│       │           └── libmanagercore.dylib  # Dylib symlink
│       ├── Sources/
│       │   ├── Core/               #   Business logic (no UI)
│       │   │   ├── AppPhase.swift          # AppPhase, SetupStep, DeviceState enums
│       │   │   ├── AppState.swift          # @MainActor ObservableObject state machine
│       │   │   ├── CoreBridge.swift        # dlopen/dlsym wrapper + JSON decoding
│       │   │   └── DeviceInfoModel.swift   # All Decodable API response models
│       │   └── App/                #   SwiftUI views
│       │       ├── MESHXManagerApp.swift   # @main entry point
│       │       ├── ContentView.swift       # Phase router + shared components
│       │       ├── LockedView.swift        # Branded lock/login screen
│       │       ├── SetupWizardView.swift   # First-run wizard
│       │       ├── DashboardView.swift     # NavigationSplitView + sidebar
│       │       ├── OverviewView.swift      # 2×2 summary cards
│       │       ├── NodesView.swift         # Node registry table
│       │       ├── AuditView.swift         # Audit log with filter
│       │       └── HealthView.swift        # Health detail sections
│       └── Tests/
│           └── CoreTests/
│               └── StateTransitionTests.swift  # 20 Swift unit tests
│
├── scripts/
│   └── check_no_http.sh            # ★ CI guard: enforces zero HTTP (Phase D)
│
├── manager/                        # Original Go HTTP server (kept as subsystem library)
│   ├── server.go                   #   HTTP handler dispatch (1880 lines)
│   ├── audit/                      #   Audit logger
│   ├── store/                      #   Node registry
│   ├── yubikey/                    #   YubiKey/PIV integration
│   ├── session/                    #   Session token lifecycle
│   ├── setup/                      #   Setup wizard state machine
│   ├── workflows/                  #   Workflow engine
│   ├── activation/                 #   Activation orchestrator
│   └── provider/                   #   Cloud provider (DigitalOcean)
│       └── do/                     #   DO adapter + cross-platform keychain
│
├── docs/                           # Phase completion reports, architecture docs
└── (other packages: activation, admin, bootstrap, cert, cli, installer, keystore, runtime)
```

---

## 3. Architecture

```
┌─────────────────────────────────────────────────────────┐
│  macOS Process (single binary)                          │
│                                                         │
│  ┌──────────────┐   ┌──────────────┐                   │
│  │  SwiftUI     │   │  CoreBridge  │                   │
│  │  Views       │──▶│  (dlopen)    │                   │
│  │              │   │              │                   │
│  │  AppState    │◀──│  JSON decode │                   │
│  │  (state mgr) │   └──────┬───────┘                   │
│  └──────────────┘          │ C ABI (void* handle)      │
│                            │                            │
│  ┌─────────────────────────▼──────────────┐            │
│  │  libmanagercore.dylib (Go shared lib)  │            │
│  │                                        │            │
│  │  bridge.go  ──▶  core.go  ──▶  manager/ subsystems  │
│  │  (C exports)     (Core struct)  audit, store,       │
│  │                                 yubikey, session,   │
│  │                                 workflows, provider  │
│  └────────────────────────────────────────┘            │
└─────────────────────────────────────────────────────────┘
```

### Data Flow (example: ListNodes)

1. User clicks "Nodes" in sidebar → `NodesView.onAppear` calls `appState.refreshNodes()`
2. `AppState.refreshNodes()` calls `bridge.listNodes(token: sessionToken)`
3. `CoreBridge.listNodes` converts token to C string, calls `_list_nodes(handle, cToken)`
4. Go's `core_list_nodes` (bridge.go) unmarshals token, calls `core.ListNodes(ctx, token)`
5. `Core.ListNodes` (core.go) checks auth, calls `c.registry.List()`
6. Result marshaled to JSON `{ok:true, data:[...]}`, returned as `malloc`'d C string
7. Swift frees the C string after decoding `[NodeListEntry]`
8. `appState.nodes` updated → SwiftUI re-renders

---

## 4. Build & Run Commands

### 4.1 Build the Go shared library

```bash
cd /path/to/client/managerbridge
go build -buildmode=c-shared -o libmanagercore.dylib .
```

This produces `libmanagercore.dylib` (arm64 Mach-O) and `libmanagercore.h`.

### 4.2 Build the Swift app

```bash
cd /path/to/client/manager_app/macos
swift build                          # Debug build
swift build -c release               # Release build
swift test                           # Run 20 unit tests
```

Output binary: `.build/debug/MESHXManagerApp` (or `release/`)

### 4.3 Run the Go tests

```bash
cd /path/to/client
go test ./managercore/...            # 22 tests
```

### 4.4 Run the CI guard

```bash
cd /path/to/client
bash scripts/check_no_http.sh        # Exit 0 = clean
```

### 4.5 Launch the app (REQUIRED: use the .app bundle)

```bash
open /path/to/client/manager_app/macos/MESHXManager.app
```

**Do NOT** run the raw binary directly — macOS requires a `.app` bundle with `Info.plist` for proper window activation, title bar, and dock entry.

---

## 5. Key Design Decisions & Why

| Decision | Rationale |
|----------|-----------|
| **Embedded Go lib (no HTTP)** | Single process, no port conflicts, no URLSession, works offline |
| **C ABI via cgo shared lib** | Only stable cross-language FFI on macOS; Go's `-buildmode=c-shared` |
| **Handle-map pattern** | cgo forbids returning Go pointers to C; integer keys stored in mutex-protected map |
| **`#filePath` for dylib resolution** | Bakes source-tree path at compile time; works from SPM debug, Xcode DerivedData, or .app bundle |
| **JSON envelope protocol** | Simple, self-describing; `{ok, data}` or `{ok:false, code, message}` |
| **NavigationSplitView** | Native macOS sidebar pattern; replaces flat segmented picker |
| **15-min session + auto-lock** | Matches Go session TTL; countdown displayed in sidebar footer |
| **StatusBannerView component** | Reusable colored pill for device-state messaging across LockedView and SetupWizardView |

---

## 6. File-by-File Reference

### 6.1 Go Layer

#### `managercore/core.go` (1073 lines)

The single entry point for all operator logic. Struct fields:

| Field | Type | Purpose |
|-------|------|---------|
| `audit` | `*audit.Logger` | Append-only audit trail |
| `registry` | `*store.Registry` | Node CRUD |
| `ykManager` | `*yubikey.Manager` | PIV smart-card access |
| `session` | `*session.Store` | Token lifecycle (create/validate/revoke) |
| `workflows` | `*workflows.Engine` | Dry-run + apply with YubiKey sign |
| `activator` | `*activation.Orchestrator` | Node activation flow |
| `doProvider` | `*do.Adapter` | DigitalOcean API client |
| `templateStore` | `*provider.TemplateStore` | Provision template CRUD |
| `setup` | `*setup.Wizard` | First-run setup state machine |

Auth helpers enforce preconditions:
- `checkAuth(token)` — validates session token
- `checkInit()` — ensures setup wizard completed
- `checkAuthAndInit(token)` — both

Sentinel errors map to JSON error codes: `UNAUTHENTICATED`, `SETUP_REQUIRED`, `RATE_LIMITED`, `NO_YUBIKEY`, `YUBIKEY_ABSENT`, `YUBIKEY_NO_KEY`, `INVALID_INPUT`, `WORKFLOW_NOT_READY`.

#### `managerbridge/bridge.go` (437 lines)

Wraps every `Core` method as a `//export`-tagged C function. Pattern:

```go
//export core_list_nodes
func core_list_nodes(handle unsafe.Pointer, token *C.char) *C.char {
    core := coreFromHandle(handle)
    tok := goString(token)
    result, err := core.ListNodes(context.Background(), tok)
    if err != nil { return marshalErr(err) }
    return marshalOK(result)
}
```

Handle registry (avoids cgo pointer violation):
```go
var (
    handleMu   sync.Mutex
    handleMap  = make(map[uintptr]*managercore.Core)
    handleNext uintptr = 1
)
```

### 6.2 Swift Layer

#### `Sources/Core/CoreBridge.swift`

- Loads `libmanagercore.dylib` via `dlopen`
- Resolves 29 function pointers via `dlsym`
- 6 typed C function pointer aliases: `Fn0`, `Fn1`, `Fn2`, `FnStep`, `FnCreate`, `FnDestroy`
- Generic `decodeEnvelope<T: Decodable>` for typed responses
- `callVoid` for responses with no data payload
- `BridgeEnvelope<T>` generic JSON decoder

#### `Sources/Core/AppState.swift`

- `@MainActor` `ObservableObject`
- Published state: `phase`, `deviceState`, `sessionSecondsRemaining`, `nodes`, `auditLog`, `healthDetail`, `providerStatus`
- Session token stored as private `String` (never exposed)
- 15-minute countdown timer with auto-lock on expiry
- 5-second device poll interval
- Lifecycle: `start()` → poll device → check setup → transition to locked or setup

#### `Sources/Core/AppPhase.swift`

- `AppPhase` enum: `.starting`, `.setup(SetupStep)`, `.locked`, `.unlocked`, `.error(String)`
- `SetupStep` enum (0–3): welcome → detectKey → confirmTouch → complete
- `DeviceState` enum: `.absent`, `.presentUnsupported(serial:)`, `.ready(serial:keyAlgo:slotName:)`

#### `Sources/Core/DeviceInfoModel.swift`

All `Decodable` response models with snake_case → camelCase `CodingKeys`:
- `DeviceInfoModel` — YubiKey detection response
- `NodeListEntry` — single node
- `AuditEntryModel` — single audit entry
- `HealthDetailModel` — health check response
- `SetupStatusModel` — wizard state
- `ProviderStatusModel` — cloud provider status

#### `Sources/App/MESHXManagerApp.swift`

Entry point. `#filePath` resolution (5 `deletingLastPathComponent()` calls):
```
MESHXManagerApp.swift → App/ → Sources/ → macos/ → manager_app/ → client/
```
Candidate list for dylib: source-tree path, Bundle resource, bare name.
WindowGroup with title `"MESHX Manager"` and `.defaultSize(width: 920, height: 640)`.

#### `Sources/App/ContentView.swift`

Phase router + shared components:
- `AccentButtonStyle` — primary/destructive button style
- `StatusBannerView` — colored pill info banner (icon + text + background tint)

#### `Sources/App/LockedView.swift`

Branded lock screen:
- 3px accent stripe at top
- Shield icon in 96×96 circle with shadow
- "MESHX Manager" (28pt semibold) + "OPERATOR CONTROL PANEL" (11pt, tracking 2.5)
- Device state banner (absent/unsupported/ready)
- AccentButton unlock (300pt wide, disabled when no YubiKey)
- Progress spinner during unlock attempt
- Error message display
- Quit footer

#### `Sources/App/SetupWizardView.swift`

First-run wizard:
- Accent stripe
- Progress dots with active glow ring (stroke circle around current step)
- Step title (24pt semibold) + description
- Device hint banner
- Continue button (disabled if device not ready, except on welcome step)
- "Go to Dashboard" on complete step
- Cancel Setup terminates app

#### `Sources/App/DashboardView.swift`

`NavigationSplitView` with:
- **Sidebar** (`min: 180, ideal: 210, max: 240`):
  - `List(selection:)` with `SidebarItem` cases (overview/nodes/provision/audit/health/settings + SF icons)
  - Divider
  - Session countdown (`M:SS` format, red when < 60s)
  - Lock button
- **Detail**: switches on selection, passes `environmentObject`

#### `Sources/App/OverviewView.swift`

2×2 `LazyVGrid` of `OverviewCard` components:
- YubiKey card (serial, algo, slot, status)
- Health card (status, uptime, node count, audit count)
- Provider card (token configured, hint, reachable)
- Nodes card (registered count, activated count)

#### `Sources/App/NodesView.swift`

- Inline search bar + refresh button
- `List` of `NodeRow` (role icon, name, role/region, `StatusBadge`)
- `StatusBadge`: colored pill (green/red/blue/purple/orange by enrollment status)
- Empty state messaging

#### `Sources/App/AuditView.swift`

- Inline filter bar + refresh button (filters action, actor, detail)
- `List` of `AuditRow` (outcome icon + color, action, actor, node, detail, timestamp)
- Outcome icons: checkmark (success), exclamation (denied), xmark (error)
- Timestamp formatted: `MMM d HH:mm`

#### `Sources/App/HealthView.swift`

- Inline refresh button
- Sections with uppercase tracked headers: Status, Node Registry, Audit Log, Cloud Provider
- `HealthRow`: label (150pt fixed width) + value with color

#### `Sources/App/ProvisionView.swift`

- Template list with selection highlight and context-menu delete
- Deploy workflow: node picker → Preview button → confirmation card → Apply (destructive button)
- Acknowledgement gate: must type node name to confirm deployment
- Result card with droplet ID, IP, region on success
- AddTemplateSheet (modal Form): name, role picker, region, size, image ID fields

#### `Sources/App/SettingsView.swift`

- Provider status card (token configured/reachable)
- Secure token input field (SecureField)
- Save Token / Clear Token actions with loading spinner
- Error display on failure

### 6.3 CI & Scripts

#### `scripts/check_no_http.sh`

Scans `manager_app/macos/Sources/**/*.swift` for 10 forbidden patterns:
`URLSession`, `BackendProcessManager`, `LocalAPIClient`, `processManager`, `LogsView`, `127.0.0.1`, `localhost`, `:9090`, `loopbackAddress`, `binaryPath`

Exits 1 on any match. Designed to run in CI to prevent HTTP regression.

### 6.4 `.app` Bundle

```
MESHXManager.app/Contents/
├── Info.plist              # CFBundleIdentifier: io.iraven.meshx-manager
└── MacOS/
    ├── MESHXManagerApp     # Binary (copy or symlink from .build/debug/)
    └── libmanagercore.dylib # Symlink to managerbridge/
```

The `.app` bundle is mandatory for macOS to treat the process as a GUI application (window activation, dock entry, title bar).

---

## 7. Dependencies

### Go (`go.mod`)
```
module github.com/iRavenIO/MESHX/client

go 1.25.5

require golang.org/x/crypto v0.47.0    # Ed25519, HKDF, etc.
require github.com/go-piv/piv-go v1.11.0  # YubiKey PIV smart-card
```

### Swift (`Package.swift`)
```swift
// swift-tools-version: 5.9
// Platform: macOS 14+
// No external Swift dependencies — only system frameworks (SwiftUI, Foundation, Combine)
```

### System Requirements
- **macOS 14.0+** (Sonoma)
- **Go 1.25.5+** (for building the shared library)
- **Xcode 15+** / Swift 5.9+ (for building the SwiftUI app)
- **YubiKey** with PIV slot configured (for unlock/signing operations)

---

## 8. Test Coverage

### Go Tests (22 tests, `managercore/core_test.go`)
- Core initialization
- Auth gating (unauthenticated calls rejected)
- Setup wizard step progression
- Error classification (sentinel error codes)
- Session lifecycle

### Swift Tests (28 tests, `StateTransitionTests.swift`)
- `AppPhase` equality across all cases
- `DeviceState` properties (isReady, summary strings)
- `SetupStep` ordering and title/description population
- JSON decoding for all 6 model types:
  - DeviceInfoModel (absent / ready / unsupported)
  - AuditEntryModel
  - NodeListEntry
  - SetupStatusModel (all 4 step mappings)
  - HealthDetailModel
  - ProviderStatusModel

### CI Guard
- `check_no_http.sh` — zero HTTP references enforced

---

## 9. Known Quirks & Gotchas

1. **Must use `.app` bundle to launch** — `open MESHXManager.app`, not the raw binary. Otherwise macOS won't activate the window.

2. **`#filePath` resolution requires 5 parent traversals** — The compile-time path is `.../client/manager_app/macos/Sources/App/MESHXManagerApp.swift`. Five `deletingLastPathComponent()` calls reach `client/`.

3. **cgo pointer rule** — Go pointers cannot be returned to C. The bridge uses a `map[uintptr]*Core` with integer keys cast to `unsafe.Pointer`.

4. **Dylib must be rebuilt after any Go changes** — `go build -buildmode=c-shared` in `managerbridge/`.

5. **Session auto-lock after 15 minutes** — Timer runs on main run loop. If the app is backgrounded, the timer still fires.

6. **NSColor API** — macOS uses `NSColor.controlBackgroundColor` (not `.controlBackground`).

7. **Rate limiting uses "embedded" key** — No per-IP throttling since there are no network clients.

---

## 10. What's Complete vs. Remaining

### Complete (Phases A–D + UI expansion)
- [x] Go managercore library extracted from HTTP server
- [x] C ABI bridge (managerbridge) with handle-map pattern
- [x] SwiftUI app with full UI redesign (NavigationSplitView, branded screens)
- [x] All HTTP references removed from Swift code
- [x] CI guard script
- [x] .app bundle for proper macOS presentation
- [x] SettingsView — DO token save/clear with status display
- [x] ProvisionView — template CRUD + deploy workflow (preview → confirm → apply)
- [x] All bridge wrappers wired (DO regions/sizes/images, provision templates, workflows)
- [x] 28 Swift unit tests (20 original + 8 new model/encoding tests)
- [x] All builds clean, all tests pass

### Remaining / Future Work
- [ ] **Xcode project file** — Currently using SPM (`swift build`). An `.xcodeproj` or `.xcworkspace` would enable Xcode GUI debugging.
- [ ] **Code signing** — App Store distribution or notarized distribution requires signing.
- [ ] **Workflow UI** — `workflowPreview`/`workflowApply` bridge methods exist but no dedicated view yet.
- [ ] **Overlay network phases** — The broader MESHX plan (gossip, anti-entropy, multipath, onion routing) is documented in the plan file but not yet implemented.
- [ ] **NAT traversal** — Deferred; public-IP deployment assumed.

---

## 11. Quick Verification Checklist

After a fresh checkout or PC restart:

```bash
# 1. Rebuild the Go shared library
cd client/managerbridge
go build -buildmode=c-shared -o libmanagercore.dylib .

# 2. Build the Swift app
cd ../manager_app/macos
swift build

# 3. Run Go tests
cd ../..
go test ./managercore/...            # Expect: 22 pass

# 4. Run Swift tests
cd manager_app/macos
swift test                           # Expect: 20 pass

# 5. Run CI guard
cd ../..
bash scripts/check_no_http.sh        # Expect: OK

# 6. Update .app bundle binary (if not using symlinks)
cp manager_app/macos/.build/debug/MESHXManagerApp \
   manager_app/macos/MESHXManager.app/Contents/MacOS/

# 7. Launch
open manager_app/macos/MESHXManager.app
```

---

*This document covers everything needed to hand off and resume the MESHX Manager macOS app project.*
