# Phase 14 Sprint 1 — Completion Report

## Scope

Build a native macOS SwiftUI application ("MESHX Manager") that wraps the existing
Go backend as the primary operator interface.

## Deliverables Completed

### 1. Backend API Extensions (`manager/server.go`)

- **`yubikeyStatusResponse`** extended with `key_algo` and `slot_name` fields.
- **`handleYubiKeyStatus`** populates the new fields from `DeviceInfo`.
- **`GET /api/nodes/list`** — Returns registered nodes as JSON array.
  Session + init gated. Response type: `[]nodeEntryJSON`.
- **`GET /api/audit/entries`** — Returns audit log as JSON array.
  Session + init gated. Response type: `[]auditEntryJSON`.
- **`GET /api/health/detail`** — Returns detailed health state as JSON object.
  Session gated (not init gated, so health is visible even pre-setup).

### 2. Swift Package Manager Project (`manager_app/macos/`)

```
Package.swift
Sources/
├── Core/                    (5 files — library target)
│   ├── AppPhase.swift
│   ├── DeviceInfoModel.swift
│   ├── BackendProcessManager.swift
│   ├── LocalAPIClient.swift
│   └── AppState.swift
└── App/                     (10 files — executable target)
    ├── MESHXManagerApp.swift
    ├── ContentView.swift
    ├── SetupWizardView.swift
    ├── LockedView.swift
    ├── DashboardView.swift
    ├── OverviewView.swift
    ├── NodesView.swift
    ├── AuditView.swift
    ├── HealthView.swift
    └── LogsView.swift
Tests/
└── CoreTests/               (3 files — test target)
    ├── BackendProcessManagerTests.swift
    ├── LocalAPIClientTests.swift
    └── StateTransitionTests.swift
```

### 3. Core Library Design

| Component | Pattern | Key Design Decision |
|-----------|---------|---------------------|
| `AppState` | Central ObservableObject state machine | Single source of truth; views never mutate state directly |
| `LocalAPIClient` | URLSession + NoRedirectDelegate | Captures 303 Set-Cookie for login; loopback URL enforced at construction |
| `BackendProcessManager` | Foundation.Process wrapper | Port-occupancy check via lsof prevents duplicate launches |
| `AppPhase` | Enum-driven navigation | Compile-time exhaustive switch ensures no missing views |
| `DeviceState` | Enum with associated values | Rich display data without separate lookup tables |

### 4. Security Architecture

- **Loopback enforcement**: `LocalAPIClient` constructs `http://127.0.0.1:PORT` in its
  initializer. No setter exists for the base URL.
- **No redirect following**: `NoRedirectSessionDelegate` blocks all 3xx redirects so the
  client captures the login cookie without leaking it to redirect targets.
- **In-memory session only**: The cookie is stored in a `private var` on the client.
  It is never written to disk, keychain, or any persistent store.
- **Auto-lock**: `AppState.sessionTimer` fires every second. At zero, the session is
  invalidated client-side and the phase transitions to `.locked`.
- **Fail-closed error handling**: Any network error, decode failure, or unexpected
  status code results in either `APIError.sessionExpired` (clears session) or an
  HTTP error that is surfaced to the UI without mutating app state.

### 5. Test Coverage

| Test File | Tests | What They Verify |
|-----------|-------|-----------------|
| `BackendProcessManagerTests` | 5 | Binary path validation, initial state, safe stop |
| `LocalAPIClientTests` | 6 | Auth state, connection failures, URL construction |
| `StateTransitionTests` | 15+ | Phase equality, DeviceState logic, SetupStep ordering, JSON decoding for all 4 response models |

### 6. Documentation

- `docs/PHASE_14_MAC_APP_MANAGER.md` — Full architecture, build instructions, UX flow,
  API reference.
- This file — Sprint completion report.

## Verification

### Backend

```bash
go build ./manager/...    # Compiles with no errors
go test ./manager/...     # All existing tests pass
```

### Swift Package

```bash
cd client/manager_app/macos
swift package resolve     # Package manifest valid
swift build               # Core + App compile (requires macOS 14 SDK)
swift test                # CoreTests pass
```

## Known Limitations

1. **Setup wizard flow**: The `SetupWizardView` shows step progression and device state
   but does not POST to `/setup` to advance steps. The real setup flow is still
   orchestrated via the web panel or CLI. Adding POST-based step advancement is
   deferred to Phase 14 Sprint 2.

2. **No `.app` bundle packaging**: The current build produces a command-line executable
   via `swift build`. Wrapping it into a proper `.app` bundle (with Info.plist,
   entitlements for Process spawning, and code signing) is deferred to Sprint 2.

3. **Log viewer is read-only**: The "clear" button in LogsView is a no-op placeholder.
   Actual log clearing would require restarting the backend process.

## What's Next (Sprint 2)

- Xcode project + entitlements for `.app` bundle packaging
- Setup wizard POST integration with `/setup` endpoint
- Provision template and workflow apply UIs (mirror web panel capabilities)
- Code signing and notarization for distribution
- Integration test harness (mock backend server in Swift)
