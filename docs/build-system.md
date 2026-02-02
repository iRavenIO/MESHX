# MESHX Build System

This document describes the MESHX build system for cross-compiling binaries, uploading to S3 storage, and integrating with CI/CD.

## Overview

The build system supports:
- Cross-compilation for multiple platforms (Linux, macOS, Windows)
- Multiple architectures (amd64, arm64)
- SHA256 checksum verification via manifest.json
- Supabase S3 storage for binary distribution
- GitHub Actions CI/CD automation
- Manager v2 integration for downloading binaries

## Quick Start

```bash
# Build for current platform
make build

# Cross-compile for all platforms
make build-all

# View all available commands
make help
```

## Directory Structure

```
MESHX/
├── Makefile                    # Root build configuration
├── scripts/
│   ├── generate-manifest.sh    # Generates manifest.json with checksums
│   └── upload-s3.sh            # Uploads to Supabase S3
├── .env.s3.example             # S3 credentials template
├── .github/
│   └── workflows/
│       └── build-binaries.yaml # CI/CD workflow
└── dist/                       # Build output (gitignored)
    ├── meshx-exit-linux-amd64
    ├── meshx-exit-linux-arm64
    ├── meshx-exit-darwin-amd64
    ├── meshx-exit-darwin-arm64
    ├── meshx-exit-windows-amd64.exe
    ├── meshx-relay-*
    ├── meshx-client-*
    └── manifest.json
```

## Makefile Targets

### Build Targets

| Target | Description |
|--------|-------------|
| `make build` | Build all binaries for current platform only |
| `make build-all` | Cross-compile all binaries for all platforms |
| `make build-exit` | Build meshx-exit for all platforms |
| `make build-relay` | Build meshx-relay for all platforms |
| `make build-client` | Build meshx-client for all platforms |

### Upload Targets

| Target | Description |
|--------|-------------|
| `make upload-dev` | Build all + upload to S3 `dev/` folder |
| `make upload-release` | Build all + upload to S3 `v{VERSION}/` folder |
| `make release` | Full release workflow (test, lint, build, upload) |

### Utility Targets

| Target | Description |
|--------|-------------|
| `make clean` | Remove all build artifacts |
| `make manifest` | Generate manifest.json with checksums |
| `make test` | Run Go tests |
| `make lint` | Run linters (golangci-lint, go vet) |
| `make version` | Print version info |
| `make help` | Show all available targets |

## Supported Platforms

| OS | Architecture | Binary Suffix |
|----|--------------|---------------|
| Linux | amd64 | `-linux-amd64` |
| Linux | arm64 | `-linux-arm64` |
| macOS | amd64 | `-darwin-amd64` |
| macOS | arm64 | `-darwin-arm64` |
| Windows | amd64 | `-windows-amd64.exe` |

## Version Information

Version is automatically extracted from git:
- Tagged releases: `v1.2.3`
- Untagged commits: `v1.2.3-5-gabcdef1`
- Dirty working directory: `v1.2.3-dirty`

Version info is embedded into binaries via ldflags:
```go
var (
    Version   string // e.g., "v1.2.3"
    Commit    string // e.g., "abcdef1"
    BuildTime string // e.g., "2024-01-15T10:30:00Z"
)
```

## Manifest File

The `manifest.json` file contains metadata and checksums for all binaries:

```json
{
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
```

## S3 Configuration

### Setup

1. Copy the example credentials file:
   ```bash
   cp .env.s3.example .env.s3
   ```

2. Edit `.env.s3` with your Supabase S3 credentials:
   ```bash
   S3_ENDPOINT=https://your-project.supabase.co/storage/v1/s3
   S3_ACCESS_KEY=your-access-key
   S3_SECRET_KEY=your-secret-key
   S3_BUCKET=meshx-binaries
   S3_REGION=auto
   S3_PUBLIC_URL=https://your-project.supabase.co/storage/v1/object/public
   ```

3. Create the S3 bucket in Supabase Dashboard:
   - Go to Storage → Create bucket
   - Name: `meshx-binaries`
   - Public: Yes (for public downloads)

### S3 Folder Structure

```
meshx-binaries/
└── binaries/
    ├── dev/                    # Development builds
    │   ├── manifest.json
    │   ├── meshx-exit-linux-amd64
    │   └── ...
    ├── latest/                 # Latest stable release
    │   ├── manifest.json
    │   └── ...
    └── v1.2.3/                 # Versioned releases
        ├── manifest.json
        └── ...
```

### Manual Upload

```bash
# Upload to dev folder
./scripts/upload-s3.sh --target dev

# Upload to specific version
./scripts/upload-s3.sh --target v1.2.3

# Dry run (show what would be uploaded)
./scripts/upload-s3.sh --target dev --dry-run
```

## CI/CD (GitHub Actions)

### Workflow Triggers

The `build-binaries.yaml` workflow triggers on:
- **Version tags**: `v*` (e.g., `v1.2.3`, `v1.2.3-beta.1`)
- **Manual dispatch**: With optional upload target selection

### Workflow Jobs

1. **build**: Cross-compile all binaries
   - Sets up Go environment
   - Runs `make build-all`
   - Generates manifest
   - Uploads artifacts

2. **upload-s3**: Upload to Supabase S3
   - Downloads build artifacts
   - Uploads to versioned folder
   - Also uploads to `latest/` for tagged releases

3. **release**: Create GitHub Release
   - Only runs on version tags
   - Creates release with auto-generated notes
   - Attaches all binaries and manifest

### Required Secrets

Configure these in GitHub repository settings:

| Secret | Description |
|--------|-------------|
| `S3_ENDPOINT` | Supabase S3 endpoint URL |
| `S3_ACCESS_KEY` | S3 access key ID |
| `S3_SECRET_KEY` | S3 secret access key |
| `S3_BUCKET` | S3 bucket name |

### Creating a Release

```bash
# Create and push a version tag
git tag v1.2.3
git push origin v1.2.3

# The workflow will automatically:
# 1. Build all binaries
# 2. Upload to S3 (v1.2.3/ and latest/)
# 3. Create GitHub release with artifacts
```

### Manual Workflow Dispatch

You can manually trigger builds from the GitHub Actions UI:
1. Go to Actions → Build Binaries
2. Click "Run workflow"
3. Select upload target: `dev`, `latest`, or empty (no upload)

## Troubleshooting

### Build Failures

**Missing Go:**
```bash
# Install Go 1.22+
brew install go  # macOS
apt install golang  # Ubuntu
```

**Cross-compilation errors:**
```bash
# Ensure CGO is disabled for cross-compilation
CGO_ENABLED=0 make build-all
```

### S3 Upload Failures

**AWS CLI not installed:**
```bash
brew install awscli  # macOS
pip install awscli   # Python
```

**Permission denied:**
- Check S3 credentials in `.env.s3`
- Verify bucket exists and is public
- Check bucket CORS settings in Supabase

**Wrong endpoint:**
- Supabase S3 endpoint format: `https://<project>.supabase.co/storage/v1/s3`

### Manifest Generation Failures

**shasum not found:**
```bash
# macOS has shasum, Linux may need sha256sum
# The script handles both automatically
```

## Integration with Manager v2

The Manager v2 web interface can browse and download binaries from S3.

### Configuration

Set the binary base URL in Manager v2:
```bash
export MESHX_BINARY_BASE_URL="https://your-project.supabase.co/storage/v1/object/public/meshx-binaries/binaries"
```

### API Endpoints

| Endpoint | Description |
|----------|-------------|
| `GET /api/binaries?version=latest` | List available binaries |
| `GET /api/binaries/manifest?version=latest` | Get manifest metadata |
| `POST /api/binaries/download` | Download binary to local cache |
| `GET /api/binaries/for-node?component=exit&os=linux&arch=amd64` | Get binary for specific platform |
| `GET /api/binaries/install-script?component=exit` | Generate installation script |

### Installation Scripts

Generate and run installation scripts:
```bash
# Exit node
curl -fsSL http://localhost:9090/api/binaries/install-script?component=exit | sudo bash

# Relay node
curl -fsSL http://localhost:9090/api/binaries/install-script?component=relay | sudo bash
```

The script will:
1. Detect OS and architecture
2. Download the appropriate binary
3. Verify SHA256 checksum
4. Install to `/usr/local/bin/`
5. Create systemd service
6. Create meshx user

## Best Practices

1. **Always run tests before release:**
   ```bash
   make test lint
   ```

2. **Use semantic versioning:**
   - `v1.0.0` - Major release
   - `v1.1.0` - Minor release (new features)
   - `v1.1.1` - Patch release (bug fixes)
   - `v1.2.0-beta.1` - Pre-release

3. **Keep dev builds separate:**
   - Use `make upload-dev` for testing
   - Use tagged releases for production

4. **Verify checksums:**
   - Always verify downloaded binaries against manifest
   - The install script does this automatically

5. **Clean before release:**
   ```bash
   make clean build-all
   ```
