# MESHX Admin Guide

## Table of Contents

1. [Overview](#overview)
2. [Prerequisites](#prerequisites)
3. [YubiKey Setup](#yubikey-setup)
4. [Admin Key Management](#admin-key-management)
5. [Network Governance](#network-governance)
6. [Audit Trail](#audit-trail)
7. [API Reference](#api-reference)
8. [Troubleshooting](#troubleshooting)

---

## Overview

MESHX uses a cryptographic governance model where sensitive network operations require signatures from registered admin keys. This ensures that:

- Only authorized administrators can add or revoke network nodes
- All administrative actions are cryptographically signed and verifiable
- A tamper-evident audit trail records every operation
- Epoch-based versioning prevents replay attacks

### Key Concepts

- **Admin Key**: A YubiKey-backed cryptographic key registered with MESHX Manager
- **Artifact**: A signed governance action (e.g., AddNode, RevokeNode)
- **Epoch**: A monotonically increasing counter per artifact type
- **Audit Log**: A hash-chained log of all administrative actions

---

## Prerequisites

### Hardware Requirements

- **YubiKey 5 series** (recommended) or any YubiKey with PIV support
- USB-A or USB-C port depending on your YubiKey model

### Software Requirements

- **pcscd** service running (Linux)
- **YubiKey Manager** for initial key setup
- MESHX Manager v2

### Supported Key Types

- ECDSA P-256 (recommended for compatibility)
- Ed25519 (if supported by your YubiKey firmware)

---

## YubiKey Setup

### Installing YubiKey Manager

**macOS:**
```bash
brew install ykman
```

**Linux (Debian/Ubuntu):**
```bash
sudo apt install yubikey-manager
```

**Windows:**
Download from [Yubico's website](https://www.yubico.com/support/download/yubikey-manager/)

### Starting the PC/SC Service (Linux)

```bash
sudo systemctl enable pcscd
sudo systemctl start pcscd
```

### Generating a PIV Key

Generate a new key in slot 9A (Authentication):

```bash
# Generate key (choose algorithm based on your needs)
ykman piv keys generate 9a --algorithm ECCP256 public.pem

# Generate self-signed certificate
ykman piv certificates generate \
  --subject "CN=MESHX Admin,O=YourOrganization" \
  9a public.pem
```

### Verifying Key Setup

After setup, verify your key:

```bash
ykman piv info
```

You should see your certificate in slot 9a.

### Setting a Custom PIN

The default PIV PIN is `123456`. Change it for security:

```bash
ykman piv access change-pin
```

---

## Admin Key Management

### Accessing Admin Keys Page

1. Log into MESHX Manager
2. Navigate to **Admin** → **Admin Keys**

### YubiKey Detection

The YubiKey Status card shows:
- **Connected with Key**: YubiKey detected with valid signing key
- **No Key in Slot 9A/9C**: YubiKey detected but no PIV key configured
- **Not Connected**: No YubiKey detected

Auto-refresh polls every 5 seconds by default. Toggle it using the Auto checkbox.

### Registering a Key

1. Insert your YubiKey
2. Wait for status to show "Connected with Key"
3. Click **Register This Key**
4. Enter your PIV PIN
5. Optionally add notes (e.g., "Primary admin key")
6. Check "Set as primary key" if this should be the default signing key
7. Click **Register Key**

### Setting Primary Key

Only one key can be primary at a time. The primary key is used for all signing operations.

1. Find the key in the Registered Keys table
2. Click **Set Primary**

### Revoking a Key

Revocation is permanent. Revoked keys cannot sign new artifacts.

1. Find the key in the Registered Keys table
2. Click **Revoke**
3. Enter a reason for revocation (required for audit)
4. Click **Revoke Key**

To view revoked keys, check "Show Revoked" above the table.

---

## Network Governance

### Admin Artifacts Page

Navigate to **Admin** → **Artifacts** to view and create governance artifacts.

### Epoch System

Each artifact type has an independent epoch counter:
- `add_node`: Adding nodes to the network
- `revoke_node`: Removing nodes from the network
- `update_node_policy`: Per-node policy changes
- `update_global_policy`: Network-wide policy changes
- `seed_list`: Bootstrap node updates
- `admin_key_rotation`: Admin key management

Epochs only increase (monotonic), preventing replay attacks.

### Creating an AddNode Artifact

1. Click **Add Node**
2. Fill in the required fields:
   - **Node ID**: 64-character hex string (node's public key fingerprint)
   - **Role**: relay, exit, or client
   - **Region**: Geographic region tag (optional)
   - **Notes**: Description (optional)
3. Enter your YubiKey PIN
4. Click **Create Artifact**
5. Touch your YubiKey when prompted

### Creating a RevokeNode Artifact

1. Click **Revoke Node**
2. Select a node from the dropdown or enter the Node ID manually
3. Enter a reason for revocation
4. Enter your YubiKey PIN
5. Click **Create Artifact**
6. Touch your YubiKey when prompted

When a node is revoked:
- A RevokeNode artifact is created
- Any active AddNode artifacts for that node are marked as "superseded"

### Verifying Artifacts

1. Find the artifact in the table
2. Click **Verify**
3. The signature verification result will be displayed

### Filtering Artifacts

Use the filter controls to narrow down artifacts:
- **Type**: Filter by artifact type
- **Status**: active, superseded, or revoked
- **Node ID**: Filter by specific node

---

## Audit Trail

### Admin Audit Page

Navigate to **Admin** → **Admin Audit** to view the complete audit trail.

### Hash-Chained Log

Each audit entry contains:
- **Sequence number**: Monotonically increasing
- **Timestamp**: When the action occurred
- **Action**: What was done (create, revoke, add_key, etc.)
- **Artifact Type**: Which type of operation
- **Description**: Human-readable summary
- **Entry Hash**: SHA-256 hash of this entry
- **Previous Hash**: Hash of the previous entry (forming a chain)

### Verifying Chain Integrity

1. Click **Verify Chain**
2. If valid, you'll see "Valid" with the total entry count
3. If tampered, you'll see "Invalid" and which entry is broken

### Filtering Audit Entries

- **Artifact Type**: Filter by type of operation
- **Action**: Filter by action performed
- **Admin Key**: Filter by which key performed the action

### Exporting Audit Log

Click **Export Log** to download a human-readable text file of all audit entries. This is useful for:
- Compliance requirements
- External auditing
- Backup purposes

---

## API Reference

### Admin Keys

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/api/admin/keys/status` | GET | YubiKey detection status |
| `/api/admin/keys` | GET | List registered keys |
| `/api/admin/keys/{id}` | GET | Get specific key |
| `/api/admin/keys/register` | POST | Register new key |
| `/api/admin/keys/{id}/primary` | POST | Set key as primary |
| `/api/admin/keys/{id}/revoke` | POST | Revoke key |

### Admin Artifacts

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/api/admin/artifacts` | GET | List artifacts |
| `/api/admin/artifacts/{id}` | GET | Get specific artifact |
| `/api/admin/artifacts/add-node` | POST | Create AddNode |
| `/api/admin/artifacts/revoke-node` | POST | Create RevokeNode |
| `/api/admin/artifacts/{id}/verify` | POST | Verify signature |
| `/api/admin/epochs` | GET | Get current epochs |

### Admin Audit

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/api/admin/audit` | GET | List audit entries |
| `/api/admin/audit/verify` | GET | Verify chain integrity |
| `/api/admin/audit/export` | GET | Export as text file |

### Request Examples

**Register a Key:**
```bash
curl -X POST http://localhost:8080/api/admin/keys/register \
  -H "Content-Type: application/json" \
  -d '{"pin": "123456", "notes": "Primary key", "set_as_primary": true}'
```

**Create AddNode Artifact:**
```bash
curl -X POST http://localhost:8080/api/admin/artifacts/add-node \
  -H "Content-Type: application/json" \
  -d '{
    "node_id": "abc123...",
    "role": "relay",
    "region": "us-east",
    "pin": "123456"
  }'
```

---

## Troubleshooting

### YubiKey Not Detected

**Symptoms:** Status shows "Not Connected" even with YubiKey inserted

**Solutions:**
1. Check USB connection - try a different port
2. Verify pcscd is running:
   ```bash
   sudo systemctl status pcscd
   ```
3. Check YubiKey is recognized:
   ```bash
   ykman list
   ```
4. Restart pcscd service:
   ```bash
   sudo systemctl restart pcscd
   ```

### No Key in Slot 9A/9C

**Symptoms:** YubiKey detected but no signing key found

**Solutions:**
1. Generate a PIV key as described in [YubiKey Setup](#yubikey-setup)
2. Check current PIV status:
   ```bash
   ykman piv info
   ```

### PIN Incorrect / Locked

**Symptoms:** "Invalid PIN" error or "PIN is locked"

**Solutions:**
1. Verify PIN is correct (default is `123456`)
2. If locked, use PUK to unlock:
   ```bash
   ykman piv access unblock-pin
   ```
   Default PUK is `12345678`
3. If PUK is also locked, reset PIV:
   ```bash
   ykman piv reset
   ```
   **Warning:** This erases all PIV keys!

### Touch Timeout

**Symptoms:** "Touch timeout" error when signing

**Solutions:**
1. Keep finger on YubiKey touch sensor during operation
2. Increase touch timeout in YubiKey settings
3. Try again - operation needs to complete within 30 seconds

### Signature Verification Failed

**Symptoms:** Artifact verification shows "Invalid"

**Possible Causes:**
1. Signer key was rotated after artifact creation
2. Signer key has been revoked
3. Artifact data was corrupted

**Solutions:**
1. Check signer key status in Admin Keys
2. Compare artifact timestamp with key registration date
3. Verify database integrity

### Audit Chain Broken

**Symptoms:** Chain verification shows "Invalid" with broken sequence

**Possible Causes:**
1. Database corruption
2. Manual database modification
3. Interrupted transaction

**Solutions:**
1. Note the sequence number where chain broke
2. Examine entries around that sequence
3. Restore from backup if available
4. Contact support for recovery assistance

### Common Error Codes

| Code | Meaning |
|------|---------|
| `NO_DEVICE` | No YubiKey connected |
| `NO_KEY` | No PIV key in slot 9A or 9C |
| `PIN_INVALID` | Wrong PIN entered |
| `PIN_LOCKED` | Too many wrong PIN attempts |
| `TOUCH_TIMEOUT` | User didn't touch YubiKey in time |
| `SIGN_ERROR` | Signing operation failed |

### Error 6983: Authentication Method Blocked

**Symptoms:**
- Login fails immediately without YubiKey blinking
- Error: `signing failed: verify pin: smart card error 6983: authentication method blocked`
- YubiKey PIN shows full retry attempts available in ykman

**Root Cause:**
The PC/SC daemon (pcscd) has cached an outdated "blocked" state from when the PIN was previously locked. Even after unlocking the PIN using ykman, pcscd continues to return the stale cached error.

**Resolution:**

1. **Stop the Smart Card Service:**
   ```bash
   sudo pkill pcscd
   ```

2. **Disconnect and Reconnect the YubiKey:**
   - Physically unplug the YubiKey
   - Wait 5 seconds
   - Plug it back in

3. **Verify the YubiKey is Working:**
   ```bash
   ykman piv info
   ```
   Confirm PIN tries show full count (e.g., 6/6)

4. **Restart MESHX Manager:**
   Stop and restart the application to establish a fresh connection.

5. **Test Login:**
   - Enter operator name and PIN
   - YubiKey should now blink, waiting for touch
   - Touch to complete authentication

**Prevention:**
- Avoid incorrect PIN attempts (locks after ~3 wrong attempts)
- After using `ykman piv access unblock-pin`, always restart pcscd and reinsert YubiKey
- Verify PIN with ykman before using the Manager if unsure

---

## Security Best Practices

1. **Use unique PINs** - Don't use default PIN (123456)
2. **Require touch** - Configure YubiKey to require touch for signatures
3. **Multiple admins** - Register keys from multiple authorized personnel
4. **Regular audits** - Export and archive audit logs periodically
5. **Key rotation** - Revoke compromised keys immediately
6. **Physical security** - Store YubiKeys securely when not in use
7. **Backup strategy** - Have recovery procedures for lost keys
