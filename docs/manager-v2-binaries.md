# Manager v2 Binary Artifacts

This document describes the binary artifacts feature in MESHX Manager v2, which provides a web interface for browsing, downloading, and deploying MESHX node binaries.

## Overview

The binary artifacts feature allows operators to:
- Browse available MESHX binaries by version
- View binary metadata (size, checksum, platform)
- Download binaries directly or via installation scripts
- Generate one-liner installation commands for nodes

## Accessing the Feature

Navigate to **Binaries** in the left sidebar, or go to `/binaries` directly.

## UI Features

### Version Selection

Select a binary version from the dropdown:
- **Latest**: Most recent stable release
- **Development**: Latest development builds

### Binary Grid

Binaries are grouped by component:
- **meshx-exit**: Exit node binary
- **meshx-relay**: Relay node binary
- **meshx-client**: CLI client binary

Each binary shows:
- Platform (OS/architecture)
- File size
- Download status (downloaded locally or not)
- Direct download link

### Manifest Information

The header displays:
- Version number
- Git commit hash
- Build timestamp

### Quick Installation

Generate installation commands for servers:

```bash
# Exit node
curl -fsSL http://localhost:9090/api/binaries/install-script?component=exit | sudo bash

# Relay node
curl -fsSL http://localhost:9090/api/binaries/install-script?component=relay | sudo bash
```

## API Reference

### List Binaries

```
GET /api/binaries?version=latest
```

**Query Parameters:**
- `version`: Version to list (default: `latest`)

**Response:**
```json
{
  "success": true,
  "data": {
    "version": "latest",
    "binaries": [
      {
        "name": "meshx-exit-linux-amd64",
        "component": "exit",
        "os": "linux",
        "arch": "amd64",
        "size": 15728640,
        "sha256": "abc123...",
        "url": "https://storage.example.com/binaries/latest/meshx-exit-linux-amd64",
        "available": false,
        "local_path": ""
      }
    ]
  }
}
```

### Get Manifest

```
GET /api/binaries/manifest?version=latest
```

**Response:**
```json
{
  "success": true,
  "data": {
    "version": "v1.2.3",
    "commit": "abcdef1",
    "build_time": "2024-01-15T10:30:00Z",
    "binaries": {
      "meshx-exit-linux-amd64": {
        "component": "exit",
        "os": "linux",
        "arch": "amd64",
        "size": 15728640,
        "sha256": "abc123..."
      }
    }
  }
}
```

### Download Binary

Download a binary to the Manager's local cache.

```
POST /api/binaries/download
Content-Type: application/json

{
  "version": "latest",
  "name": "meshx-exit-linux-amd64"
}
```

**Response:**
```json
{
  "success": true,
  "data": {
    "message": "Binary downloaded successfully",
    "local_path": "/var/lib/meshx/manager/binaries/latest/meshx-exit-linux-amd64"
  }
}
```

### Get Binary for Node

Find the appropriate binary for a specific platform.

```
GET /api/binaries/for-node?component=exit&os=linux&arch=amd64&version=latest
```

**Query Parameters:**
- `component`: Component type (`exit`, `relay`, `client`)
- `os`: Operating system (`linux`, `darwin`, `windows`)
- `arch`: Architecture (`amd64`, `arm64`)
- `version`: Version (default: `latest`)

**Response:**
```json
{
  "success": true,
  "data": {
    "name": "meshx-exit-linux-amd64",
    "component": "exit",
    "os": "linux",
    "arch": "amd64",
    "size": 15728640,
    "sha256": "abc123...",
    "url": "https://storage.example.com/binaries/latest/meshx-exit-linux-amd64",
    "available": true,
    "local_path": "/var/lib/meshx/manager/binaries/latest/meshx-exit-linux-amd64"
  }
}
```

### Generate Installation Script

Generate a bash script for installing a component on a server.

```
GET /api/binaries/install-script?component=exit&version=latest
```

**Query Parameters:**
- `component`: Component to install (`exit`, `relay`)
- `version`: Version to install (default: `latest`)

**Response:** Plain text bash script

**Note:** This endpoint does not require authentication to allow easy deployment via curl.

## Installation Script Features

The generated installation script:

1. **Detects platform**: Automatically detects OS and architecture
2. **Downloads binary**: Fetches from S3 storage
3. **Verifies checksum**: SHA256 verification against manifest
4. **Installs binary**: Places in `/usr/local/bin/`
5. **Creates systemd service**: Sets up auto-start
6. **Creates user**: Creates `meshx` system user

### Script Usage

```bash
# Download and run (review first!)
curl -fsSL http://manager:9090/api/binaries/install-script?component=exit > install.sh
cat install.sh  # Review the script
sudo bash install.sh

# Or pipe directly (if you trust the source)
curl -fsSL http://manager:9090/api/binaries/install-script?component=exit | sudo bash
```

### Post-Installation

After running the script:

1. Copy your configuration:
   ```bash
   sudo cp config.yaml /etc/meshx/config.yaml
   ```

2. Start the service:
   ```bash
   sudo systemctl enable meshx-exit
   sudo systemctl start meshx-exit
   ```

3. Check status:
   ```bash
   sudo systemctl status meshx-exit
   ```

## Configuration

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `MESHX_BINARY_BASE_URL` | S3 base URL for binaries | Supabase default |

### Setting Up S3 Storage

1. Create a Supabase project (or use existing)
2. Create a storage bucket named `meshx-binaries`
3. Make the bucket public for read access
4. Upload binaries using the build system:
   ```bash
   make upload-release
   ```

## Local Cache

Downloaded binaries are cached locally at:
```
{DATA_DIR}/binaries/{version}/{binary-name}
```

Default: `~/.meshx/manager/binaries/`

Benefits:
- Faster subsequent downloads
- Offline access to cached versions
- Checksum verified on download

## Security Considerations

### Authentication

- All API endpoints (except install-script) require authentication
- Install script is public to allow easy deployment
- Consider network restrictions for install-script endpoint

### Checksum Verification

- All downloads are verified against SHA256 checksums
- Checksums are stored in manifest.json
- Verification happens both in Manager and install script

### S3 Access

- Binaries are stored in public S3 bucket
- No credentials needed for downloads
- Upload requires S3 credentials (CI/CD only)

## Troubleshooting

### "Binary store not configured"

The S3 base URL is not set. Configure it:
```bash
export MESHX_BINARY_BASE_URL="https://your-project.supabase.co/storage/v1/object/public/meshx-binaries/binaries"
```

### "Failed to fetch manifest"

1. Check S3 URL is correct
2. Verify manifest.json exists in S3
3. Check network connectivity
4. Verify S3 bucket is public

### "Checksum mismatch"

The downloaded file doesn't match the expected checksum:
1. Try downloading again (network corruption)
2. Check if manifest is stale
3. Verify S3 content matches manifest

### Installation Script Failures

**"Unsupported architecture":**
- Only amd64 and arm64 are supported
- Check `uname -m` output

**"Could not find checksum":**
- Binary not in manifest
- Check version exists in S3

**"Checksum mismatch":**
- Corrupted download
- Try running script again

## Implementation Details

### Source Files

| File | Description |
|------|-------------|
| `handlers_binaries.go` | API handlers and BinaryStore |
| `binaries.html` | UI template |
| `config.go` | BinaryBaseURL configuration |
| `server.go` | Route registration |
| `nav.html` | Navigation link |

### BinaryStore

```go
type BinaryStore struct {
    baseURL     string        // S3 base URL
    downloadDir string        // Local cache directory
    cacheTTL    time.Duration // Manifest cache TTL (5 min)
}
```

Key methods:
- `FetchManifest()`: Get manifest from S3 (cached)
- `ListBinaries()`: List all binaries with status
- `DownloadBinary()`: Download and verify a binary
- `GetBinaryForNode()`: Find binary for platform
