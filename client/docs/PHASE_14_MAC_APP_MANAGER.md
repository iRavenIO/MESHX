# Phase 14: Native macOS App — MESHX Manager

## Overview

A native macOS SwiftUI application that wraps the existing `meshx-manager` Go backend
as the primary operator interface. Replaces the web panel for day-to-day operations
while preserving all Phase 12–13 security invariants.

## Security Invariants (Non-Negotiable)

1. **LOCAL ONLY** — The app binds and connects exclusively to `127.0.0.1:9090`. The
   `LocalAPIClient` enforces this at construction; no URL is user-configurable.

2. **NO NEW AUTHORITY** — The app never signs, generates keys, or creates artifacts.
   All authority actions delegate to the backend via HTTP POST.

3. **EXPLICIT OPERATOR ACTION** — No background propagation, no auto-activation.
   Every state-changing operation requires an explicit button press.

4. **YUBIKEY REQUIRED** — Unlock (login) requires physical YubiKey touch. The app polls
   device state but never bypasses the backend's hardware gate.

5. **AUDITABLE + DETERMINISTIC** — Every action flows through the backend's audit log.
   The app is a thin display layer with no local state mutations.

6. **FAIL-CLOSED** — Network errors, decode failures, or backend crashes result in
   automatic lock (phase → `.locked`). The app never assumes authenticated state.

## Architecture

```
┌────────────────────────────────────────────┐
│  MESHXManager (SwiftUI macOS App)          │
│                                            │
│  ┌──────────┐  ┌────────────────────────┐  │
│  │AppState  │──│ LocalAPIClient         │  │
│  │(state    │  │ (URLSession → 127.0.0.1│  │
│  │ machine) │  │  :9090 only)           │  │
│  └──────┬───┘  └────────────┬───────────┘  │
│         │                   │ HTTP          │
│  ┌──────┴───┐               │              │
│  │Backend   │               ▼              │
│  │Process   │        ┌─────────────┐       │
│  │Manager   │───────▶│meshx-manager│       │
│  │(Process) │  spawn │  (Go binary)│       │
│  └──────────┘        └─────────────┘       │
└────────────────────────────────────────────┘
```

### Targets (Swift Package Manager)

| Target | Type | Dependencies | Description |
|--------|------|--------------|-------------|
| `Core` | Library | Foundation, Combine | Business logic, models, API client, process manager |
| `MESHXManagerApp` | Executable | Core + SwiftUI | All views and app entry point |
| `CoreTests` | Test | Core + XCTest | Unit tests for Core logic |

### Core Files

| File | Responsibility |
|------|---------------|
| `AppPhase.swift` | `AppPhase` enum (starting/setup/locked/unlocked/error), `SetupStep`, `DeviceState` |
| `DeviceInfoModel.swift` | Decodable models for all JSON API responses |
| `BackendProcessManager.swift` | Spawns/stops meshx-manager binary, captures logs |
| `LocalAPIClient.swift` | URLSession client with loopback enforcement, cookie-based auth |
| `AppState.swift` | Central ObservableObject state machine, session countdown, polling |

### App (View) Files

| File | View |
|------|------|
| `MESHXManagerApp.swift` | `@main` entry, binary path resolution, scene setup |
| `ContentView.swift` | Root phase router |
| `SetupWizardView.swift` | First-run setup wizard |
| `LockedView.swift` | Device-state lock screen with unlock button |
| `DashboardView.swift` | Tabbed dashboard with session countdown |
| `OverviewView.swift` | High-level cards (YubiKey, Health, Provider, Nodes) |
| `NodesView.swift` | Node registry list |
| `AuditView.swift` | Audit log entries (newest first) |
| `HealthView.swift` | Detailed health breakdown |
| `LogsView.swift` | Backend stdout/stderr log viewer with filter |

## Build & Run

### Prerequisites

- macOS 14 (Sonoma) or later
- Xcode 15+ with Swift 5.9+
- `meshx-manager` binary built: `go build -o meshx-manager ./cmd/meshx-manager/`

### Build

```bash
cd client/manager_app/macos
swift package resolve    # Download dependencies (none external currently)
swift build              # Build Core library + App executable
swift test               # Run unit tests
```

### Run (Development)

```bash
# From the repository root:
cd client/manager_app/macos
swift run MESHXManagerApp
```

The app resolves the binary path by looking for `meshx-manager` relative to the
working directory or inside the app bundle.

### Run (Production)

```bash
# Build both:
cd client
go build -o manager_app/macos/meshx-manager ./cmd/meshx-manager/
cd manager_app/macos
swift build --configuration release

# Launch:
.build/release/MESHXManagerApp
```

## UX Flow

```
Cold Start
    │
    ▼
┌──────────┐     Backend healthy?      ┌──────────┐
│ Starting │ ─── No ──────────────────▶│  Error   │
│  (spin)  │                            │  View    │
└────┬─────┘                            └──────────┘
     │ Yes
     ▼
┌──────────┐     Session valid?         ┌────────────┐
│  Locked  │ ─── Yes ─────────────────▶│ Dashboard  │
│   View   │                            │ (tabbed)   │
└────┬─────┘                            └─────┬──────┘
     │ Touch                                   │
     │ YubiKey                    15 min timeout│
     ▼                                         │
┌────────────┐                                 │
│ Dashboard  │◀────────────────────────────────┘
│  (tabbed)  │     (auto-lock)
└────────────┘
```

### Session Lifecycle

1. App starts → spawns backend (if not already running)
2. Health check confirms backend is ready
3. If no valid session → show Locked view
4. Operator clicks "Unlock with YubiKey" → POST /login (YubiKey touch required)
5. On 303 + Set-Cookie → session established, countdown starts (15 min)
6. Countdown reaches 0 → auto-lock (cookie cleared, phase → locked)
7. Operator can manually lock at any time via the lock button

### Device State Display

The app polls `/api/yubikey/status` every 5 seconds when authenticated.
Three states are displayed with distinct messaging:

| State | Icon | Message |
|-------|------|---------|
| Absent | Lock-slash | "No YubiKey detected — insert and try again." |
| Present, no key | Warning shield | "YubiKey (serial X) has no supported signing key." |
| Ready | YubiKey | "YubiKey detected (serial X, algo, slot) — touch to proceed." |

## Testing

### Unit Tests

```bash
cd client/manager_app/macos
swift test --verbosity full
```

Test targets:
- `BackendProcessManagerTests` — lifecycle, error paths, port config
- `LocalAPIClientTests` — initial state, auth state, URL construction
- `StateTransitionTests` — AppPhase equality, DeviceState, SetupStep ordering, JSON decoding

### Integration (Manual)

1. Build and start the backend: `go build && ./meshx-manager`
2. Launch the app: `swift run MESHXManagerApp`
3. Verify: Locked view shows device state correctly
4. Insert YubiKey, click Unlock, verify dashboard loads
5. Wait for auto-lock (or click lock button)
6. Remove YubiKey, verify device-absent messaging

## Backend API Additions (Phase 14)

Three new JSON-only endpoints added to `server.go`:

| Endpoint | Method | Auth | Gate | Description |
|----------|--------|------|------|-------------|
| `GET /api/nodes/list` | GET | Session | Init | Returns `[]nodeEntryJSON` |
| `GET /api/audit/entries` | GET | Session | Init | Returns `[]auditEntryJSON` |
| `GET /api/health/detail` | GET | Session | — | Returns `healthDetailJSON` struct |

The `/api/yubikey/status` response was extended with `key_algo` and `slot_name` fields.
