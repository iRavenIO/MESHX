# MESHX Desktop Client - Ground Truth State Document

**Date**: 2026-01-30
**Phase**: Desktop Client MVP (SOCKS5)
**Status**: Implementation Complete

## 1. Binaries

### meshx-desktop (ACTIVE - Primary Desktop Binary)
- **Path**: `client/cmd/meshx-desktop/main.go`
- **Purpose**: Full desktop client with SOCKS5 proxy and GUI integration
- **Modes**:
  - CLI mode: `meshx-desktop start --mode client --socks 127.0.0.1:1080`
  - GUI mode: `meshx-desktop` (starts IPC server for GUI apps)
- **Status**: Production-ready MVP

### meshx-client (DEPRECATED - Bootstrap Only)
- **Path**: `client/cmd/meshx-client/main.go`
- **Purpose**: Phase 9 Sprint 1 bootstrap utility
- **Function**: Identity initialization only - imports enrollment bundle, creates keystore
- **NOT used for**: Network connection, traffic routing, or desktop operation
- **Status**: Superseded by meshx-desktop for all operational use

## 2. Core Components

### pkg/client (MESHX Client Library)
- **Path**: `pkg/client/client.go`, `pkg/client/flow_conn.go`
- **Purpose**: Low-level mesh client for flow creation
- **Key API**:
  - `client.New(cfg)` - Create client with identity key
  - `client.Connect(ctx, entryRelay)` - Connect to entry relay via QUIC
  - `client.OpenFlow(ctx, exitNodeID, dest)` - Create encrypted flow to destination
- **Used by**: Desktop daemon via SOCKS5 proxy
- **Multi-hop**: YES - traffic routes Client → Entry Relay → Exit Node → Internet

### Desktop Service Layer
| Component | Path | Purpose |
|-----------|------|---------|
| Daemon | `client/desktop/service/daemon.go` | Orchestrates all components |
| IPC Server | `client/desktop/service/ipc.go` | Unix socket / named pipe for GUI |
| SOCKS5 Proxy | `client/desktop/proxy/socks5.go` | RFC 1928 SOCKS5 server |
| Identity Manager | `client/desktop/identity/manager.go` | Keystore management (AES-256-GCM) |
| Connection Manager | `client/desktop/connection/state_machine.go` | State machine and kill-switch |
| Exit Selector | `client/desktop/exit/selector.go` | Country/region-based exit selection |
| Exit Registry | `client/desktop/exit/registry.go` | Exit node discovery cache |

### TUN Layer (Implemented but NOT MVP)
| Component | Path | Status |
|-----------|------|--------|
| Adapter Interface | `client/desktop/tun/adapter.go` | Ready |
| macOS utun | `client/desktop/tun/darwin_utun.go` | Implemented |
| Windows TUN | `client/desktop/tun/windows.go` | Implemented |
| Linux TUN | - | NOT implemented |
| Router | `client/desktop/tun/router.go` | Ready |

**Note**: TUN mode requires elevated privileges. MVP uses SOCKS5 which requires no sudo.

## 3. Data Paths

### Platform-Specific Data Directories

| Platform | Default Path | Contents |
|----------|--------------|----------|
| macOS | `~/Library/Application Support/MESHX/` | identity.keystore, meshx.sock |
| Windows | `%LOCALAPPDATA%\MESHX\` | identity.keystore, named pipe |
| Linux | `~/.config/meshx/` or `$XDG_CONFIG_HOME/meshx/` | identity.keystore, meshx.sock |

### IPC Socket Paths

| Platform | Path |
|----------|------|
| macOS | `$DATA_DIR/meshx.sock` |
| Windows | `\\.\pipe\meshx-desktop` |
| Linux | `$XDG_RUNTIME_DIR/meshx.sock` or `$DATA_DIR/meshx.sock` |

## 4. SOCKS5 Flow

```
Application (Firefox, curl, etc.)
       │
       │ SOCKS5 CONNECT
       ▼
┌─────────────────────────┐
│  SOCKS5 Server          │  localhost:1080
│  (proxy/socks5.go)      │
└───────────┬─────────────┘
            │ OpenFlow()
            ▼
┌─────────────────────────┐
│  pkg/client.Client      │
│  - QUIC to entry relay  │
│  - FlowSetup message    │
│  - Encrypted chunks     │
└───────────┬─────────────┘
            │ QUIC Stream
            ▼
┌─────────────────────────┐
│  Entry Relay            │  (mesh network)
│  → Relay → Exit Node    │
└───────────┬─────────────┘
            │
            ▼
        Internet
```

## 5. What Is Ignored / Not Used

| Item | Reason |
|------|--------|
| meshx-client binary | Bootstrap-only, superseded by meshx-desktop |
| TUN mode (for MVP) | Requires sudo, SOCKS5 is MVP mode |
| Linux TUN | Not implemented, SOCKS5 works on all platforms |
| OS-level kill-switch | Out of scope for MVP (would need pfctl/iptables) |
| Real key exchange | Phase 5.6 work; MVP uses placeholder keys |

## 6. Security Properties

### No Sudo Required
- SOCKS5 mode binds to localhost:1080 (user port)
- Keystore stored in user-writable directory
- No TUN interface creation (which would need sudo)

### Fail-Closed
- When mesh is disconnected, SOCKS5 rejects all new connections
- Returns SOCKS5 "general failure" error
- NO direct internet fallback

### Encryption
- Hop encryption: AES-256-GCM (placeholder keys in MVP)
- E2E encryption: AES-256-GCM with flow-derived keys
- Keystore: AES-256-GCM with PBKDF2-derived key

## 7. CLI Commands

| Command | Description |
|---------|-------------|
| `meshx-desktop start` | Start SOCKS5 proxy and connect |
| `meshx-desktop import` | Import enrollment bundle |
| `meshx-desktop status` | Show connection status |
| `meshx-desktop stop` | Stop running service |
| `meshx-desktop exits` | List available exit regions |
| (no args) | GUI integration mode (IPC server) |

## 8. Version Information

```go
package service

var (
    Version   = "0.1.0-mvp"
    BuildDate = "unknown"
    GitCommit = "unknown"
)
```

## 9. Key Invariants

1. **meshx-desktop is the ONLY binary for desktop operation**
2. **SOCKS5 mode requires NO elevated privileges**
3. **Traffic ALWAYS goes through mesh (never direct)**
4. **Exit preference is SOFT (fail-open to any healthy exit)**
5. **Fail-closed: no traffic when mesh is down**
