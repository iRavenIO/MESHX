# Node Health Verification

This document describes the node health verification system in MESHX Manager v2, which allows operators to verify that database records match actual running nodes.

## Overview

The node health verification system provides:
- **Identity Verification**: Check if a node's database ID matches the actual server
- **Connectivity Probing**: Test if a node is reachable via UDP/QUIC
- **Identity Sync**: Update database with the actual node's identity

## Problem Statement

Node identity mismatches can occur when:
1. A server regenerates its keys (reinstallation, key rotation)
2. Database records are manually entered incorrectly
3. A server is replaced but database not updated
4. Testing environments with reused IPs

## API Endpoints

### Verify Node Identity

Check if the database node ID matches the actual running node.

```
GET /api/nodes/{id}/verify
```

**Response:**
```json
{
  "status": "match|mismatch|reachable|unreachable|error",
  "database_id": "abc123...",
  "actual_id": "def456...",
  "ip_address": "1.2.3.4",
  "port": 4433,
  "latency": "45ms",
  "error": "optional error message"
}
```

**Status Values:**
| Status | Description |
|--------|-------------|
| `match` | Database ID matches actual server ID |
| `mismatch` | IDs don't match (needs sync or investigation) |
| `reachable` | Server responds but can't extract ID (custom protocol) |
| `unreachable` | Server not responding |
| `error` | Configuration error (e.g., no IP address) |

### Probe Node Connectivity

Simple connectivity check without identity verification.

```
GET /api/nodes/{id}/probe
```

**Response:**
```json
{
  "status": "reachable|unreachable",
  "address": "1.2.3.4:4433",
  "latency": "45ms",
  "error": "optional error message"
}
```

### Sync Node Identity

Update the database with the actual node's identity.

```
POST /api/nodes/{id}/sync-identity
```

**Response:**
```json
{
  "status": "synced|error",
  "old_id": "abc123...",
  "new_id": "def456...",
  "error": "optional error message"
}
```

**Note:** This is a destructive operation that changes the node's public key in the database. An audit log entry is created.

## How It Works

### Verification Flow

```
┌─────────────────┐
│  Manager v2     │
│  (Database)     │
└────────┬────────┘
         │
         │ 1. Get node from DB
         │    (IP, Port, PublicKey)
         ▼
┌─────────────────┐
│  Probe Function │
└────────┬────────┘
         │
         │ 2. UDP connectivity test
         │    Send "MESHX_PROBE" packet
         ▼
┌─────────────────┐
│  QUIC Handshake │
└────────┬────────┘
         │
         │ 3. TLS certificate extraction
         │    Extract node ID from cert CN
         ▼
┌─────────────────┐
│  Compare IDs    │
│  DB vs Actual   │
└─────────────────┘
```

### Identity Extraction Methods

The verification system attempts to extract the node ID through:

1. **Certificate Common Name**: `meshx-node-{64-char-hex-id}`
2. **Ed25519 Public Key**: Direct extraction from certificate
3. **Custom Protocol Response**: Falls back to "reachable" status

### Protocol Details

**UDP Probe:**
- Sends `MESHX_PROBE` packet to node's IP:port
- Timeout: 3 seconds
- Used for basic connectivity check

**QUIC Connection:**
- TLS with `InsecureSkipVerify: true` (self-signed certs)
- ALPN: `meshx`
- Handshake timeout: 5 seconds
- Extracts peer certificate for identity

## UI Integration

### Node Detail Page

The node detail page (`/nodes/{id}`) shows an "Identity Health" card for relay and exit nodes:

```
┌─────────────────────────────────────────────┐
│ Identity Health                    [Verify] │
├─────────────────────────────────────────────┤
│ Status: ● Match                             │
│                                             │
│ Database ID: abc123...                      │
│ Server ID:   abc123...                      │
│ Latency:     45ms                           │
│                                             │
│ Last checked: 2 minutes ago                 │
└─────────────────────────────────────────────┘
```

**Status Indicators:**
- 🟢 **Match**: IDs match, all good
- 🟡 **Reachable**: Server up, can't verify ID
- 🔴 **Mismatch**: IDs don't match
- ⚫ **Unreachable**: Server not responding
- ⚪ **Unknown**: Not yet verified

### Sync Button

When a mismatch is detected, a "Sync from Server" button appears:

```
┌─────────────────────────────────────────────┐
│ ⚠️ Identity Mismatch                        │
├─────────────────────────────────────────────┤
│ The server's actual identity differs from   │
│ what's recorded in the database.            │
│                                             │
│ Database: abc123...                         │
│ Actual:   def456...                         │
│                                             │
│ [Sync from Server]  [Dismiss]               │
└─────────────────────────────────────────────┘
```

## Usage Examples

### JavaScript (Frontend)

```javascript
// Verify a node
async function verifyNode(nodeId) {
    const resp = await fetch(`/api/nodes/${nodeId}/verify`);
    const data = await resp.json();

    if (data.status === 'match') {
        showSuccess('Node identity verified!');
    } else if (data.status === 'mismatch') {
        showWarning('Identity mismatch detected');
        offerSync(nodeId, data.database_id, data.actual_id);
    } else if (data.status === 'unreachable') {
        showError('Node is not reachable');
    }
}

// Sync identity
async function syncIdentity(nodeId) {
    const resp = await fetch(`/api/nodes/${nodeId}/sync-identity`, {
        method: 'POST'
    });
    const data = await resp.json();

    if (data.status === 'synced') {
        showSuccess(`Updated: ${data.old_id.slice(0,16)}... → ${data.new_id.slice(0,16)}...`);
    }
}
```

### cURL (API Testing)

```bash
# Verify node
curl -X GET http://localhost:9090/api/nodes/uuid-here/verify \
  -H "Authorization: Bearer $TOKEN"

# Probe connectivity
curl -X GET http://localhost:9090/api/nodes/uuid-here/probe \
  -H "Authorization: Bearer $TOKEN"

# Sync identity
curl -X POST http://localhost:9090/api/nodes/uuid-here/sync-identity \
  -H "Authorization: Bearer $TOKEN"
```

## Security Considerations

### Authentication Required

All health check endpoints require authentication:
- Session-based authentication for web UI
- API token for programmatic access

### Audit Logging

Identity sync operations are logged:
```
[AUDIT] NODE_IDENTITY_SYNCED | node: uuid |
  Synced node identity from server. Old: abc123..., New: def456...
```

### Network Security

- Verification requires network access to node's IP/port
- Manager should be on a trusted network
- Consider firewall rules for probe traffic

### TLS Verification

- TLS verification is disabled for QUIC probes (self-signed certs)
- Identity is verified through certificate content, not CA chain
- This is secure because we're extracting the public key, not trusting it

## Troubleshooting

### "Server Unreachable"

1. **Check network connectivity:**
   ```bash
   ping 1.2.3.4
   nc -vzu 1.2.3.4 4433
   ```

2. **Verify node is running:**
   ```bash
   ssh user@1.2.3.4 "systemctl status meshx-exit"
   ```

3. **Check firewall:**
   ```bash
   ssh user@1.2.3.4 "ufw status"
   ```

### "Reachable but Can't Verify"

This is expected behavior. The MESHX protocol uses a custom handshake that differs from standard QUIC/TLS. The node is running correctly; identity must be verified manually:

```bash
ssh user@1.2.3.4 "meshx-exit --show-id"
```

### "Identity Mismatch"

Common causes:
1. **Server reinstalled**: Keys were regenerated
2. **Wrong IP**: Database points to wrong server
3. **Key rotation**: Intentional key change

Resolution:
1. Verify manually which ID is correct
2. Use "Sync from Server" if server ID is authoritative
3. Or update server config if database ID is authoritative

## Implementation Details

### Source Files

| File | Description |
|------|-------------|
| `handlers_node_health.go` | API endpoint handlers |
| `node-detail.html` | UI template with Identity Health card |

### Key Functions

```go
// Probe a node's identity
func probeNodeIdentity(ctx context.Context, ip string, port int) (string, error)

// Verify endpoint handler
func (s *Server) handleAPINodeVerify(w http.ResponseWriter, r *http.Request)

// Sync endpoint handler
func (s *Server) handleAPINodeSyncIdentity(w http.ResponseWriter, r *http.Request)

// Simple connectivity check
func (s *Server) handleAPINodeProbe(w http.ResponseWriter, r *http.Request)
```

### Response Types

```go
type NodeVerifyResponse struct {
    Status      string `json:"status"`       // match, mismatch, reachable, unreachable, error
    DatabaseID  string `json:"database_id"`
    ActualID    string `json:"actual_id"`
    IPAddress   string `json:"ip_address"`
    Port        int    `json:"port"`
    Error       string `json:"error,omitempty"`
    Latency     string `json:"latency,omitempty"`
}

type NodeSyncResponse struct {
    Status    string `json:"status"`     // synced, error
    OldID     string `json:"old_id"`
    NewID     string `json:"new_id"`
    Error     string `json:"error,omitempty"`
}
```
