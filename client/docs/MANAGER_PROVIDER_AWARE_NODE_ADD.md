# Provider-Aware Add Node Flow

This document describes the provider-aware "Add Node" workflow implemented in the MESHX Manager.

## Overview

The Add Node flow allows operators to either:
1. **Provision new nodes** in cloud providers (currently DigitalOcean)
2. **Register existing nodes** that are manually installed

The flow enforces all security invariants including the 4-gate safety mechanism for cloud provisioning.

## Flow Steps

### Step 0: Choose Intent

The operator selects their intent:
- **Provision new node in cloud**: Creates a VM in the selected provider account
- **Register existing node**: Registers an already-installed node in the registry

### Step 1: Select Provider Account (Provisioning only)

For cloud provisioning, the operator selects which provider account to use:
- Displays all configured provider accounts
- Shows account type, name, and token hint (last 4 chars)
- Skipped for manual registration

### Step 2: Configure Node

For **provisioning**:
- Node name (required)
- Node role (relay, exit, client, observer)
- Region (populated from provider capabilities)
- Size (populated from provider capabilities, shows CPU/RAM/cost)
- Image (populated from provider capabilities)

For **manual registration**:
- Node name (required)
- Node role (required)
- Platform (Linux, macOS, Windows)
- Region (optional, freeform)

### Step 3: Preview (Provisioning only)

Shows a summary of what will be created:
- Node configuration
- Expected monthly cost
- Warning about billable resource

### Step 4: Apply (Provisioning only)

Requires 4-gate safety confirmation:
1. **Operator name** - Identity of the person executing the action
2. **Acknowledgement** - Must type exactly: "I acknowledge this will create a billable resource"
3. **PIN** - YubiKey PIN (if YubiKey is configured)
4. **Touch** - YubiKey touch required during execution

## API Endpoints

### Provider Accounts

```
GET /api/providers/accounts
```
Returns all configured provider accounts.

Response:
```json
[
  {
    "id": "default",
    "provider_type": "digitalocean",
    "name": "Default Account",
    "status": "ACTIVE",
    "token_hint": "****abcd",
    "created_at": "2025-01-29T10:00:00Z"
  }
]
```

```
POST /api/providers/accounts/add
```
Adds a new provider account.

Request:
```json
{
  "provider_type": "digitalocean",
  "name": "My Account",
  "token": "dop_v1_..."
}
```

```
POST /api/providers/accounts/remove
```
Removes a provider account.

Request:
```json
{
  "id": "account-id"
}
```

### Provider Capabilities

```
GET /api/providers/capabilities?account_id=default
```
Returns cached capabilities for a provider account.

Response:
```json
{
  "account_id": "default",
  "regions": [
    {"slug": "nyc1", "name": "New York 1", "available": true}
  ],
  "sizes": [
    {"slug": "s-1vcpu-1gb", "vcpus": 1, "memory_gb": 1, "disk_gb": 25, "cost_monthly": 6}
  ],
  "images": [
    {"id": 12345, "name": "Ubuntu 22.04 LTS", "distribution": "Ubuntu"}
  ],
  "fetched_at": "2025-01-29T10:00:00Z",
  "cached": true
}
```

```
POST /api/providers/capabilities/refresh
```
Forces a refresh of capabilities for an account.

Request:
```json
{
  "account_id": "default"
}
```

## Capabilities Caching

Provider capabilities are cached to improve performance:

- **TTL**: 5 minutes
- **Max entries**: 20 accounts
- **Eviction**: LRU when at capacity
- **Invalidation**: Automatic when provider account is removed

The cache is concurrency-safe and uses read-write locks for performance.

## Security Invariants

All invariants from the original MESHX Manager design are preserved:

1. **Loopback-only**: Manager binds to 127.0.0.1:9090 only
2. **No auto-authority**: Nodes always start in `waiting_for_activation` status
3. **YubiKey required**: PIN + touch required for provisioning
4. **Operator intent**: Explicit acknowledgement required for billable actions
5. **Token redaction**: Provider tokens are never logged or displayed

## Troubleshooting

### "No provider accounts configured"

**Cause**: No provider account has been set up.

**Solution**: Go to `/providers` and configure a provider account with a valid API token.

### "Loading capabilities..."

**Cause**: Provider capabilities are being fetched from the API.

**Solution**: Wait for fetch to complete. If stuck, check provider token validity.

### "Fetch regions failed"

**Cause**: Provider API returned an error.

**Solutions**:
- Verify token is valid and has read permissions
- Check provider status page for outages
- Try refreshing capabilities

### Provisioning fails with "unauthorized"

**Cause**: Provider token doesn't have write permissions.

**Solution**: Ensure the DigitalOcean token has both read and write scopes.

### Node shows "waiting_for_activation"

**Cause**: This is expected behavior. Nodes are never auto-activated.

**Solution**: Follow the next steps shown on the success page:
1. Copy enrollment artifact to the node
2. Run `meshx-activate ingest <artifact-path>`
3. Run `meshx-activate activate`

## Data Model

### Node Record (Extended)

Nodes provisioned through the cloud flow may include:
- `provider_account_id`: Reference to the provider account used
- `provider_type`: Cloud provider type (e.g., "digitalocean")
- `provider_resource_id`: Cloud resource ID (e.g., droplet ID)
- `provider_region`: Provider-specific region slug

### Provider Account Record

```sql
CREATE TABLE provider_accounts (
    id TEXT PRIMARY KEY,
    provider_type TEXT NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    last_verified_at TIMESTAMP
);
```

**Note**: Credentials are stored in the OS secure store (Keychain on macOS), never in the database.

## Future Extensions

The architecture supports:
- **AWS**: Add AWS adapter implementing the same provider interface
- **GCP**: Add GCP adapter implementing the same provider interface
- **Custom firewalls**: Allow operators to select or create firewall rules
- **SSH key management**: Configure SSH keys during provisioning
