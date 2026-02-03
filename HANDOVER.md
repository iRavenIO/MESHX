# MESHX Project Handover Document

**Date:** 2026-02-02
**Author:** Claude Code Session

---

## Project Overview

MESHX is a mesh VPN network system consisting of:
- **Manager v2** - Go web application for node management, enrollment, and administration
- **Desktop Client (macOS)** - Swift/SwiftUI native application for end users
- **Desktop Manager (Wails)** - Cross-platform desktop app (in development, replacing Manager v2 web)
- **Exit/Relay Nodes** - Go-based network infrastructure nodes

---

## Current State

### Manager v2 (Web)
**Location:** `/client/manager/v2/`
**Status:** Functional
**Running on:** http://localhost:8889

Key features working:
- YubiKey PIV authentication
- Node management (CRUD operations)
- Cloud provider integration (DigitalOcean, AWS, Hetzner)
- Enrollment artifact generation with YubiKey signing
- Client bundle creation with seed nodes
- Admin key registration and artifact signing

### Database State
**Location:** `/client/manager/v2/data/meshx.db`

Current nodes:
| Name | Role | Status | IP | Auto-Seed |
|------|------|--------|-----|-----------|
| meshx-do-meshx-fra1-relay-1 | relay | activated | 104.248.44.83 | Yes |
| meshx-do-meshx-nyc1-exit-1 | exit | activated | 162.243.170.157 | Yes |
| meshx-ext-client-xx-1 | client | artifact_created | - | No |

### macOS Client (Swift)
**Location:** `/client/desktop/macos/`
**Status:** Functional, needs bundle import
**Build command:** `swift build`
**Run command:** `.build/debug/MESHXClient`

Features:
- Onboarding flow with bundle import
- Settings view with identity management
- Connection manager with seed-based discovery
- Multiple identity support
- Passphrase-free Version 2 keystore format

### Wails Desktop Manager
**Location:** `/client/manager-desktop/`
**Status:** In development (frontend migration in progress)

Completed:
- Project structure setup
- Go backend with Wails bindings
- Svelte frontend scaffolding
- Login, Dashboard, Nodes list/detail/new pages
- Settings, Admin Keys, Admin Artifacts pages
- Map view with node locations
- Animated MESHX logo component

---

## Issue Resolved This Session

### Empty Seeds in Client Enrollment Bundle

**Problem:** Swift client showed "seed endpoint are not exist" error because the enrollment bundle had `"seeds": []`.

**Root Cause:** The user had an old bundle file created before relay/exit nodes were added to the database.

**Solution:**
1. Verified database artifact DOES contain seeds (2 nodes)
2. Extracted correct bundle from database to `~/Desktop/meshx-client-bundle.json`
3. Bundle contains:
   - Exit: `9db479...@162.243.170.157:4433` (nyc1)
   - Relay: `581c06...@104.248.44.83:4433` (fra1)

**Action Required:** Import the bundle into Swift client via Settings > Import Bundle.

---

## Key Files Reference

### Manager v2
- `internal/enrollment/enrollment.go` - Bundle generation, `getActiveSeeds()` at line 442
- `internal/store/nodes.go` - Node model with `AutoSeed` flag
- `internal/server/server.go` - HTTP handlers, download endpoint at line 2695
- `internal/yubikey/piv.go` - YubiKey PIV authentication
- `web/templates/` - HTML templates with Alpine.js

### macOS Client
- `Sources/ConnectionManager.swift` - Core connection logic, bundle import at line 429
- `Sources/OnboardingView.swift` - First-run setup flow
- `Sources/SettingsView.swift` - Settings with import/export
- `Sources/MainView.swift` - Main app view with connection state

### Wails Desktop Manager
- `app.go` - Wails application bindings
- `frontend/src/routes/` - Svelte page components
- `frontend/src/components/` - Reusable components (Sidebar, MeshXLogo)
- `internal/` - Go backend packages (copied from Manager v2)

---

## How Seeds Work

1. **Node Creation:** When relay/exit nodes are created, `auto_seed` can be set to `true`
2. **Migration 006:** Automatically sets `auto_seed=true` for existing relay/exit nodes with IPs
3. **Bundle Generation:** `getActiveSeeds()` queries nodes where:
   - `AutoSeed == true`
   - `Role == "relay" || Role == "exit"`
   - `IPAddress != ""` and `PublicKey != ""`
   - `Status != "revoked"`
4. **Seed Format:** `nodeid@ip:port?region=X&role=Y`
5. **Client Import:** Seeds stored in `identity.keystore` and used for mesh discovery

---

## Commands Reference

### Manager v2
```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager/v2
go run . -port 8889
```

### macOS Client
```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/desktop/macos
swift build
.build/debug/MESHXClient
```

### Wails Desktop Manager
```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager-desktop
wails dev     # Development with hot reload
wails build   # Production build
```

### Database Queries
```bash
# List nodes with seed info
sqlite3 data/meshx.db "SELECT name, role, ip_address, auto_seed FROM nodes"

# Export client bundle from database
sqlite3 data/meshx.db "SELECT hex(payload) FROM artifacts WHERE node_id = 'NODE_ID'" | xxd -r -p > bundle.json
```

---

## Pending Work

### Wails Desktop Manager Migration
Per plan at `/Users/kousha/.claude/plans/replicated-yawning-otter.md`:
- [ ] Complete remaining frontend pages (Providers, Enrollment flows)
- [ ] Real-time event updates via Wails runtime events
- [ ] System tray integration
- [ ] Native file dialogs for imports/exports
- [ ] Build and sign for distribution (DMG, installer)

### macOS Client
- [ ] Actual mesh protocol connection (currently mock)
- [ ] Real exit node discovery from seeds
- [ ] Connection state persistence
- [ ] Menu bar quick-connect widget

### General
- [ ] Remove legacy code (`/client/manager/`, `/client/desktop-app/`)
- [ ] CI/CD pipeline for desktop apps
- [ ] Code signing and notarization setup

---

## Environment Notes

- **Working Directory:** `/Users/kousha/Sites/Local/Applications/Iran/MESHX`
- **Platform:** macOS Darwin 25.1.0
- **Go Version:** Check with `go version`
- **Swift Version:** Check with `swift --version`
- **Wails Version:** v2.x (install with `go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

### Known Permission Issues
If wailsjs files or MESHX data directories show permission errors:
```bash
sudo chown -R $(whoami) "/Users/kousha/Library/Application Support/MESHX"
sudo chown -R $(whoami) /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager-desktop/frontend/wailsjs
```

---

## Contact / Resources

- **Git Repository:** Main branch
- **Plan File:** `/Users/kousha/.claude/plans/replicated-yawning-otter.md`
- **Animated Logo SVG:** `/client/manager/v2/web/static/images/meshx-icon.svg`
