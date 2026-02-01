# MESHX Desktop Client - Passphrase-Free Mode Handover

**Date:** February 1, 2026
**Status:** Implementation Complete, Ready for Testing
**Author:** Claude Code Session

---

## Executive Summary

This document covers the recent changes to MESHX desktop client applications to remove the local passphrase requirement. Users can now import enrollment bundles and connect to the MESHX network without creating or remembering a local passphrase.

### Key Change

**Before:** Users had to create a 16+ character local passphrase when importing a bundle and enter it every time they started the client.

**After:** Users simply import their bundle and connect. Identity is stored in a Version 2 keystore format that doesn't require local encryption.

---

## Files Modified

### 1. Go Backend (`client/cmd/meshx-desktop/main.go`)

**No changes required** - Already supports passphrase-free mode.

Key functions:
- `ImportBundleSimple(bundlePath, bundlePassphrase)` - Version 2 import (no local passphrase)
- `Load()` - Load Version 2 keystore (auto-unlocks)
- `Unlock(passphrase)` - Legacy Version 1 unlock

**Import Command Logic:**
```go
if *localPass != "" {
    // Version 1: encrypted with local passphrase
    identityMgr.ImportBundle(*bundle, *bundlePass, *localPass)
} else {
    // Version 2: passphrase-free
    identityMgr.ImportBundleSimple(*bundle, *bundlePass)
}
```

**Start Command Logic:**
```go
// Try Version 2 first
if err := identityMgr.Load(); err != nil {
    // Fall back to Version 1 with passphrase
    if *passphrase != "" {
        identityMgr.Unlock(*passphrase)
    }
}
```

### 2. macOS SwiftUI Client (`client/desktop/macos/Sources/`)

#### ConnectionManager.swift

**Added:**

```swift
/// Import enrollment bundle (passphrase-free Version 2 format)
func importBundle(bundlePath: String, bundlePassphrase: String) async throws

/// Load passphrase-free identity (Version 2 keystore)
func load() async throws

/// Auto-load on startup for Version 2 keystores
private func tryAutoLoad()
```

**Modified:**

```swift
func checkIdentity() {
    // ... existing code ...
    if hasIdentity {
        // NEW: Auto-load Version 2 identities
        tryAutoLoad()
    }
}
```

**Kept for backward compatibility:**
```swift
/// Import with local passphrase (legacy Version 1)
func importBundle(bundlePath: String, bundlePassphrase: String, localPassphrase: String) async throws

/// Unlock with passphrase (Version 1)
func unlock(passphrase: String) async throws
```

#### OnboardingView.swift

**Removed:**
- `@State private var localPassphrase: String = ""`
- `@State private var confirmPassphrase: String = ""`
- Step `.enterPassphrases`

**Changed:**
- Step `.confirmImport` replaces `.enterPassphrases`
- `canImport` now only requires `bundlePath` (bundle passphrase optional)
- `importBundle()` calls the passphrase-free variant

**UI Flow:**
```
Welcome → Select Bundle → Confirm Import → Importing → Complete
```

### 3. Alternative macOS Client (`client/desktop-app/MESHX/VPNManager.swift`)

**Removed:**
```swift
// REMOVED: private let keystorePassphrase = "meshx-local-pass-2024"
```

**Modified importBundle():**
```swift
// Before:
process.arguments = [
    "import",
    "--bundle", path,
    "--local-pass", localPassphrase,  // REMOVED
    "--data-dir", self.dataDir
]

// After:
process.arguments = [
    "import",
    "--bundle", path,
    "--data-dir", self.dataDir
]
```

**Modified connect():**
```swift
// Before:
var args = [
    "start",
    "--mode", "client",
    "--socks", "\(self.socksHost):\(self.socksPort)",
    "--data-dir", self.dataDir,
    "--passphrase", self.keystorePassphrase  // REMOVED
]

// After:
var args = [
    "start",
    "--mode", "client",
    "--socks", "\(self.socksHost):\(self.socksPort)",
    "--data-dir", self.dataDir
]
```

---

## Keystore Format Versions

### Version 1 (Legacy - Encrypted)

```json
{
    "version": 1,
    "encrypted": true,
    "salt": "base64...",
    "nonce": "base64...",
    "ciphertext": "base64..."
}
```

- Requires passphrase to decrypt
- Uses AES-256-GCM encryption
- Minimum 16 character passphrase

### Version 2 (New - Plaintext)

```json
{
    "version": 2,
    "node_id": "meshx-abc12345",
    "created_at": "2026-02-01T12:00:00Z",
    "private_key": "base64-encoded-key",
    "seeds": ["relay1.example.com:4433", "relay2.example.com:4433"]
}
```

- No passphrase required
- Relies on OS-level security (file permissions, Keychain)
- Simpler user experience

---

## Build Instructions

### Go Backend

```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client

# Build
go build -o bin/meshx-desktop ./cmd/meshx-desktop

# Test
go test ./desktop/identity/...
go test ./...  # All tests
```

### macOS App (Primary - desktop/macos)

```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/desktop/macos

# Build
swift build

# Build release
swift build -c release

# Output: .build/arm64-apple-macosx/debug/MESHXClient
```

### macOS App (Alternative - desktop-app)

```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/desktop-app

# Build
swift build

# Output: .build/arm64-apple-macosx/debug/MESHX
```

---

## Usage

### CLI Usage

```bash
# Import bundle (passphrase-free - RECOMMENDED)
meshx-desktop import --bundle ~/Downloads/meshx-bundle.json

# Import encrypted bundle
meshx-desktop import --bundle ~/Downloads/meshx-bundle.json --bundle-pass "bundleSecret"

# Import with local encryption (legacy)
meshx-desktop import --bundle ~/Downloads/meshx-bundle.json --local-pass "minimum16chars!!"

# Start client (auto-detects keystore version)
meshx-desktop start --mode client --socks 127.0.0.1:1080

# Start with exit preference
meshx-desktop start --prefer-exit DE
```

### macOS App Usage

1. Launch the app
2. Click "Get Started" on welcome screen
3. Select your enrollment bundle file (.json)
4. (Optional) Enter bundle passphrase if the bundle is encrypted
5. Click "Import & Connect"
6. Wait for import to complete
7. Connect to the network via the main view

---

## Testing Checklist

### Build Verification

- [x] `go build ./cmd/meshx-desktop` - Compiles
- [x] `go test ./...` - All tests pass
- [x] `swift build` (desktop/macos) - Compiles
- [x] `swift build` (desktop-app) - Compiles

### Functional Testing

1. **Fresh Install (Version 2)**
   - [ ] Import bundle without local passphrase
   - [ ] Verify keystore created with version 2
   - [ ] Start client successfully
   - [ ] Verify auto-load on subsequent starts

2. **Encrypted Bundle**
   - [ ] Import encrypted bundle with bundle passphrase
   - [ ] Verify successful import
   - [ ] Start client successfully

3. **Legacy Upgrade Path**
   - [ ] Existing Version 1 keystore still works with passphrase
   - [ ] Can re-import to upgrade to Version 2

4. **macOS App UI**
   - [ ] Onboarding flow completes without passphrase prompts
   - [ ] Bundle passphrase field is optional
   - [ ] Import and connect successfully
   - [ ] App remembers identity on restart

---

## Migration Notes

### For Existing Users

Users with Version 1 (encrypted) keystores can either:

1. **Continue using passphrase** - The client still supports Version 1
2. **Re-import bundle** - Delete identity and re-import without local passphrase

To migrate:
```bash
# Delete existing identity
rm ~/.meshx/identity.keystore

# Re-import (passphrase-free)
meshx-desktop import --bundle ~/path/to/bundle.json
```

### Security Considerations

Version 2 keystores are not encrypted locally. Security depends on:

1. **File permissions** - Keystore is created with 0600 permissions
2. **OS security** - macOS Keychain integration possible (future enhancement)
3. **Full-disk encryption** - Recommended on user's machine

For high-security environments, Version 1 with local passphrase is still available.

---

## File Locations

| Platform | Keystore Path |
|----------|---------------|
| CLI (default) | `~/.meshx/identity.keystore` |
| macOS App | `~/Library/Application Support/MESHX/identity.keystore` |

---

## Known Limitations

1. **No Keychain integration yet** - Version 2 uses plaintext JSON, not macOS Keychain
2. **No migration UI** - Users must manually re-import to upgrade from Version 1
3. **Bundle passphrase still required** if bundle itself is encrypted (server-side encryption)

---

## Contact

For questions or issues, refer to:
- Repository: https://github.com/iRavenIO/MESHX
- Issues: https://github.com/iRavenIO/MESHX/issues

---

*Document generated by Claude Code session on February 1, 2026*
