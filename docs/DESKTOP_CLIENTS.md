# MESHX Desktop Clients

This document describes the architecture and usage of the MESHX Desktop Client family.

## Overview

The MESHX Desktop Client is a VPN-like application that routes traffic through the MESHX mesh network. It provides two interfaces:

1. **CLI Client** (Linux/macOS/Windows): `meshx-desktop start --mode client --socks 127.0.0.1:1080`
2. **GUI Client** (macOS/Windows): Native SwiftUI/WinUI app that communicates with the service via IPC

Both share the same Go runtime (`meshx-desktop` binary) which integrates with `pkg/client` for all mesh operations.

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                        User Applications                              │
│  curl --proxy socks5h://127.0.0.1:1080 https://example.com          │
│  Firefox → Network Settings → SOCKS5 proxy                           │
└─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────┐
│                     meshx-desktop (Go Service)                        │
│  ┌─────────────────┐  ┌─────────────────┐  ┌─────────────────────┐  │
│  │ SOCKS5 Proxy    │  │ pkg/client      │  │ Exit Selector       │  │
│  │ 127.0.0.1:1080  │──│ OpenFlow()      │──│ prefer-exit: DE     │  │
│  │ TCP → Flow      │  │ Connect()       │  │ avoid-exit: US      │  │
│  └─────────────────┘  └─────────────────┘  └─────────────────────┘  │
│           │                    │                     │               │
│           └────────────────────┴─────────────────────┘               │
│                                │                                      │
│                    QUIC Connection + Encrypted Chunks                 │
└─────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────┐
│                         MESHX Mesh Network                            │
│                                                                       │
│   Client ─── QUIC ───▶ Entry Relay ─── Chunk ───▶ Exit Node         │
│                           (seed)         (multi-hop)    │            │
│                                                         │            │
│                                                         ▼            │
│                                                    Internet          │
└─────────────────────────────────────────────────────────────────────┘
```

## Data Flow

1. **Application** sends TCP connection to SOCKS5 proxy (127.0.0.1:1080)
2. **SOCKS5 Server** handles handshake, extracts destination (e.g., example.com:443)
3. **pkg/client.OpenFlow()** creates encrypted flow through mesh:
   - Sends FlowSetup to entry relay
   - Relay routes to exit node (based on exit selector)
   - Exit node establishes connection to destination
4. **Data relay**: bidirectional copy between SOCKS5 connection and FlowConn
5. **Exit node** forwards traffic to/from internet

## CLI Usage

### Import Enrollment Bundle
```bash
meshx-desktop import \
  --bundle /path/to/enrollment.json \
  --local-pass "your-16-char-passphrase"
```

### Start Client
```bash
# Basic start
meshx-desktop start --passphrase "your-passphrase"

# With German exit preference (soft hint, fail-open)
meshx-desktop start --prefer-exit DE --passphrase "your-passphrase"

# Avoid US/UK exits
meshx-desktop start --avoid-exit US,UK --passphrase "your-passphrase"

# Custom SOCKS5 address
meshx-desktop start --socks 127.0.0.1:9050 --passphrase "your-passphrase"

# Using environment variable for passphrase
export MESHX_PASSPHRASE="your-passphrase"
meshx-desktop start --prefer-exit DE
```

### Check Status
```bash
# Basic status
meshx-desktop status

# JSON output for scripts
meshx-desktop status --json

# Verbose with all details
meshx-desktop status -v
```

### List Available Exits
```bash
meshx-desktop exits
```

### Stop Client
```bash
meshx-desktop stop
```

## GUI Integration

The service also provides an IPC server (Unix socket on macOS/Linux, named pipe on Windows) for native GUI integration:

```bash
# Start in GUI mode (IPC server only, no auto-connect)
meshx-desktop --data-dir ~/.config/meshx
```

The GUI app communicates via JSON-RPC:

```json
// Request
{"id": 1, "method": "connect", "params": {"exitNodeID": "", "entryRelay": ""}}

// Response
{"id": 1, "result": {"success": true}}
```

Available methods:
- `status` - Get connection status
- `hasIdentity` - Check if identity is configured
- `importBundle` - Import enrollment bundle
- `unlock` - Unlock identity with passphrase
- `lock` - Lock identity
- `connect` - Connect to mesh
- `disconnect` - Disconnect from mesh
- `listExits` - List available exit nodes
- `setExitPreference` - Set exit preferences
- `version` - Get version info
- `shutdown` - Stop the service

## Exit Selection

Exit selection follows a **fail-open** pattern:

1. If `--prefer-exit DE` is set:
   - Try to find exits in Germany
   - If none available, fall back to automatic selection
   - Never block user from connecting

2. If `--avoid-exit US,UK` is set:
   - Exclude US and UK exits from candidates
   - Select from remaining exits

3. Automatic mode:
   - Score exits by: latency (50%), reliability (30%), load (20%)
   - Select highest-scoring available exit

## Security Model

- **Client-only mode**: Default role, can only consume the mesh (no signing authority)
- **Identity isolation**: Private key stored in encrypted keystore (PBKDF2 + AES-256-GCM)
- **Passphrase required**: Identity must be unlocked before connecting
- **No telemetry**: Zero data collection
- **Fail-closed on mesh disconnect**: When mesh is disconnected, SOCKS5 rejects ALL new connections with explicit error (no traffic leaks to direct internet)

## Fail-Closed Behavior

The MESHX client implements strict **fail-closed** semantics:

1. **When mesh is connected**: SOCKS5 proxy accepts connections and routes through mesh
2. **When mesh is disconnected**:
   - All NEW connections are rejected with SOCKS5 "general failure" (0x01)
   - Existing flows are terminated gracefully
   - NO fallback to direct internet connection
   - NO silent pass-through

This ensures traffic NEVER bypasses the mesh network, even during connection failures.

**Testing fail-closed**:
```bash
# Start client
./meshx-desktop start --socks 127.0.0.1:1080

# Works
curl --socks5 127.0.0.1:1080 https://ipinfo.io

# Stop client
./meshx-desktop stop

# Fails immediately (good - no leak)
curl --socks5 127.0.0.1:1080 https://ipinfo.io
# curl: (7) Failed to receive SOCKS5 connect request ack.
```

## File Locations

| Platform | Data Directory |
|----------|----------------|
| macOS | `~/Library/Application Support/MESHX/` |
| Linux | `~/.config/meshx/` (or `$XDG_CONFIG_HOME/meshx/`) |
| Windows | `%LOCALAPPDATA%\MESHX\` |

Files:
- `identity.keystore` - Encrypted identity (PBKDF2 + AES-256-GCM)
- `meshx.sock` - IPC socket (Unix) / `\\.\pipe\meshx-desktop` (Windows)

## Comparison: SOCKS5 vs TUN Mode

| Feature | SOCKS5 (MVP) | TUN (Advanced) |
|---------|--------------|----------------|
| Setup | No root needed | Requires elevated privileges |
| Coverage | Apps configured for proxy | All system traffic |
| DNS | Through proxy (socks5h://) | Through tunnel |
| Complexity | ~300 LOC | ~1500 LOC + platform-specific |
| Kill-switch | Application-level | System-level (PF/WFP) |

Current implementation uses **SOCKS5 mode** as the MVP transport.

## Development

### Build
```bash
cd client
go build -o bin/meshx-desktop ./cmd/meshx-desktop
```

### Test
```bash
cd client
go test ./desktop/proxy/... -v
go test ./desktop/service/... -v
go test ./desktop/exit/... -v
```

### Integration Test with Mesh
```bash
# Terminal 1: Start relay node
./bin/meshx-node --role relay --listen :4000

# Terminal 2: Start exit node
./bin/meshx-node --role exit --listen :4001 --seed 127.0.0.1:4000

# Terminal 3: Start client
./bin/meshx-desktop start --entry 127.0.0.1:4000 --passphrase test

# Terminal 4: Test connection
curl --proxy socks5h://127.0.0.1:1080 https://api.ipify.org
```

## Proving Multi-Hop Behavior

The specification requires proof that traffic actually routes through the mesh (not direct connection). Tests (T1-T6) verify:

1. **T1**: Traffic routes through entry relay (packet capture)
2. **T2**: FlowSetup messages reach exit node
3. **T3**: Exit IP differs from client IP
4. **T4**: Chunked encryption (not plain TCP)
5. **T5**: Connection survives relay restart (re-routing)
6. **T6**: Exit preference changes visible in routing
