# MESHX Installation via SSH

This document describes the SSH-based installation feature for MESHX Manager v2, which allows operators to install MESHX software on provisioned cloud VMs with a single click.

## Overview

The installation feature enables:
1. Operator provisions a VM through the manager
2. Operator clicks "Install MESHX" on the node detail page
3. Manager connects over SSH using the operator's key
4. Manager runs installation steps on the remote server
5. Node status transitions to INSTALLED with `waiting_for_activation=true`

**Important**: This is NOT auto-activation. The node remains in a waiting state until the operator explicitly creates and distributes an enrollment artifact, then activates the node.

## Safety Model

### SSH Key Management
- SSH private key remains on disk under operator control
- Manager stores only the **path** to the key, not the key itself
- Key path is stored in the settings table (non-secret)
- Key file must have secure permissions (0600 or 0400)

### Host Key Verification (TOFU)
- First connection requires explicit operator confirmation of the host fingerprint
- Host keys are stored in `{data_dir}/known_hosts/known_hosts`
- Subsequent connections verify against stored fingerprint
- **Host key mismatch causes immediate failure** - no bypass option

### Operator Acknowledgment
Every installation requires:
1. **Operator name** - Who is performing the installation
2. **Acknowledgment phrase** - Operator must type: `I acknowledge this will run remote commands on a VM`
3. **Host key confirmation** (first time) - Checkbox confirming fingerprint

### Audit Logging
All operations are logged:
- `INSTALL_REQUESTED` - Installation started
- `INSTALL_PREFLIGHT_OK/FAILED` - Preflight check result
- `INSTALL_STEP_*` - Each installation step
- `INSTALL_SUCCESS/FAILED` - Final result
- `INSTALL_HOST_KEY_CONFIRMED` - TOFU confirmation

## Prerequisites

A node is eligible for SSH installation if:
1. **Provider-managed**: Has `provider` and `provider_id` fields
2. **Has IP address**: `ip_address` is not empty
3. **Correct role**: Must be `relay` or `exit` (not client or admin)
4. **Correct status**: Must be `provisioned` or `not_enrolled`

## Installation Steps

The installation runs these bounded steps on the remote server:

| Step | Command | Timeout |
|------|---------|---------|
| create_directories | Create `/opt/meshx/bin`, `/opt/meshx/src`, `/etc/meshx` | 30s |
| set_permissions | Set ownership and permissions | 30s |
| install_dependencies | `apt-get install git ca-certificates curl build-essential` | 5m |
| install_go | Download and install Go 1.22.0 | 3m |
| verify_go | Verify Go installation | 30s |
| clone_repo | Clone MESHX repo with specified git ref | 5m |
| get_commit | Get current commit hash | 30s |
| build_node | Build meshx-node binary | 10m |
| create_config | Create `/etc/meshx/config.yaml` with `waiting_for_activation: true` | 30s |
| create_service | Create systemd service file (disabled) | 30s |
| reload_systemd | Reload systemd daemon | 30s |
| disable_service | Ensure service is disabled | 30s |
| verify_install | Verify binary exists | 30s |
| verify_config | Verify config contains waiting_for_activation | 30s |
| final_status | Print success message | 30s |

**Total maximum time**: ~25 minutes

## API Endpoints

### POST /api/install/preflight
Performs preflight checks without making changes.

**Request:**
```json
{
  "node_id": "uuid",
  "ssh_key_path": "~/.ssh/id_ed25519"
}
```

**Response:**
```json
{
  "success": true,
  "eligible": true,
  "node": {
    "id": "uuid",
    "name": "meshx-do-example-fra1-exit-1",
    "role": "exit",
    "provider": "digitalocean",
    "provider_id": "123456789",
    "ip_address": "1.2.3.4"
  },
  "host_key": {
    "Known": false,
    "Fingerprint": "SHA256:...",
    "KeyType": "ssh-ed25519",
    "Mismatch": false
  },
  "connection": {
    "Success": true,
    "SudoAvail": true,
    "DiskSpaceGB": 20,
    "GoVersion": "not installed"
  }
}
```

### POST /api/install/confirm-host
Confirms a host key for TOFU (Trust On First Use).

**Request:**
```json
{
  "node_id": "uuid",
  "fingerprint": "SHA256:...",
  "key_type": "ssh-ed25519"
}
```

### POST /api/install/run
Runs the installation.

**Request:**
```json
{
  "node_id": "uuid",
  "operator": "John Doe",
  "ack_phrase": "I acknowledge this will run remote commands on a VM",
  "ssh_key_path": "~/.ssh/id_ed25519",
  "git_ref": "main",
  "use_https": true
}
```

**Response:**
```json
{
  "success": true,
  "steps": [
    {"Step": "create_directories", "Success": true, "Elapsed": 500000000},
    ...
  ],
  "git_commit": "abc123...",
  "node_status": "installed"
}
```

### GET /api/settings/ssh
Returns current SSH settings.

### POST /api/settings/ssh
Updates SSH settings.

**Request:**
```json
{
  "key_path": "~/.ssh/id_ed25519",
  "default_user": "root",
  "git_ref": "main"
}
```

### POST /api/settings/ssh/validate-key
Validates an SSH key path.

## Failure Modes

| Failure | Behavior |
|---------|----------|
| SSH key not found | Preflight fails, error shown |
| SSH key permissions insecure | Preflight fails, error shown |
| Host key unknown | Preflight pauses, operator must confirm fingerprint |
| Host key mismatch | **Immediate failure**, no bypass |
| Connection timeout | Preflight/install fails after 30s |
| Auth failure | Preflight fails, check key permissions |
| Sudo not available | Preflight fails, need passwordless sudo |
| Step timeout | Step fails, installation aborted |
| Step command fails | Installation aborted, node status unchanged |

## UI Flow

1. Navigate to node detail page (`/nodes/{id}`)
2. If node is eligible, see "Install MESHX Software" in Next Actions
3. Click to go to install page (`/nodes/{id}/install`)
4. Click "Run Checks" to perform preflight
5. If host key unknown, confirm the fingerprint
6. Enter operator name and acknowledgment phrase
7. Click "Install MESHX"
8. Watch progress as steps complete
9. On success, click "Continue to Enrollment"

## Verification on VM

After installation, verify on the VM:

```bash
# Check service is disabled
systemctl is-enabled meshx.service
# Should output: disabled

# Check config has waiting_for_activation
cat /etc/meshx/config.yaml | grep waiting_for_activation
# Should output: waiting_for_activation: true

# Check binary exists
/opt/meshx/bin/meshx-node --version

# Check service is not running
systemctl status meshx.service
# Should show inactive/dead
```

## Known Hosts File Format

The known_hosts file is stored at `{data_dir}/known_hosts/known_hosts`:

```
# MESHX Manager Known Hosts
# Format: host keytype fingerprint added_at added_by

1.2.3.4 ssh-ed25519 SHA256:xxxx 2024-01-30T12:00:00Z operator@example.com
```

## Troubleshooting

### "SSH key validation failed"
- Check file exists at specified path
- Check permissions are 0600 or 0400
- Check file is a valid OpenSSH private key

### "Host key mismatch"
- The server's host key has changed since last connection
- This could indicate a MITM attack or server reinstall
- Manually verify the new key and delete the old entry from known_hosts

### "Sudo not available"
- Ensure the SSH user has passwordless sudo access
- For root user, this is typically not an issue
- For other users: `echo "username ALL=(ALL) NOPASSWD:ALL" >> /etc/sudoers.d/username`

### "Connection timeout"
- Check network connectivity to the VM
- Check firewall allows SSH (port 22)
- Check the VM is running

### Build fails
- Check disk space (need ~2GB free)
- Check Go version is compatible
- Check network access to github.com

## Files Created on VM

| Path | Description |
|------|-------------|
| `/opt/meshx/bin/meshx-node` | Main node binary |
| `/opt/meshx/src/MESHX/` | Source code |
| `/etc/meshx/config.yaml` | Node configuration |
| `/etc/systemd/system/meshx.service` | Systemd service file |

## Security Considerations

1. **No secrets in transit**: SSH key stays on operator's machine
2. **No plaintext storage**: Only key path stored, not key content
3. **TOFU with confirmation**: Host keys must be explicitly confirmed
4. **Audit trail**: All operations logged with operator name
5. **Explicit acknowledgment**: Operator must type acknowledgment phrase
6. **No auto-activation**: Node stays in waiting state
7. **Service disabled**: Systemd service is disabled by default
