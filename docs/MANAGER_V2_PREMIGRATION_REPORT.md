# MESHX Manager v2 Pre-Migration Report

**Generated:** 2026-01-30T14:35:00Z
**Target:** Manager v2.0.0
**Status:** Ready for migration with caveats

---

## A) Binary Inventory

| Binary | Path | Version | Build | Size | Modified | Status |
|--------|------|---------|-------|------|----------|--------|
| **meshx-manager (v2)** | `client/manager/v2/bin/meshx-manager` | 2.0.0 | 7d6edb0 | 17.3 MB | 2026-01-30 14:48 | ✅ **CURRENT (v2 candidate)** |
| meshx-manager (v1) | `client/bin/meshx-manager` | 2.0.0 | 7d6edb0 | 13.3 MB | 2026-01-30 10:46 | ❌ LEGACY (running) |
| meshx-desktop | `client/bin/meshx-desktop` | - | - | 4.8 MB | 2026-01-30 13:38 | 🔶 Desktop client |
| meshx-desktop | `/tmp/meshx-desktop` | - | - | 15 MB | 2026-01-30 14:38 | ❌ TEMP (delete) |
| meshx-test-build | `/tmp/meshx-test-build` | - | - | 13 MB | 2026-01-30 15:18 | ❌ TEMP (delete) |
| MESHX.app | `client/desktop/macos/MESHX.app` | - | - | 2.0 MB | 2026-01-30 13:40 | 🔶 Desktop app |
| MESHX.app | `/tmp/MESHX.app` | - | - | 1.1 MB | 2026-01-30 11:21 | ❌ TEMP (delete) |

### Binary Checksums

```
v2 (TARGET):  MD5 = 0581b18dbfb053e44b85261c542b6878
v1 (LEGACY):  MD5 = b954233152a463dc4ca3cb8b012ec6b9
```

---

## B) Process & Port Check

### Running Processes

| PID | Command | Binary | Status |
|-----|---------|--------|--------|
| 11990 | `./bin/meshx-manager --data-dir=./data` | v1 (client/bin/) | ⚠️ LEGACY - must stop |
| 67442 | `MESHX.app/Contents/MacOS/MESHX` | Desktop client | 🔶 Separate component |

### Port Bindings

| Port | PID | Process | Status |
|------|-----|---------|--------|
| 127.0.0.1:9090 | 11990 | meshx-manager (v1) | ⚠️ Blocked for v2 |

### Zombie/Duplicate Check

```
✅ No zombie processes found
✅ No duplicate managers found
✅ Single listener on 9090
```

---

## C) Data Directories Inventory

| Directory | Owner | Perms | Size | Created By | v2 Reads | v2 Writes |
|-----------|-------|-------|------|------------|----------|-----------|
| `~/Library/Application Support/meshx-manager/` | kousha | drwx------ | 192 KB | v1 | ❌ No | ❌ No |
| `~/Library/Application Support/MESHX/` | root | drwx------ | unknown | Desktop | ❌ No | ❌ No |
| `client/manager/v2/data/` | kousha | drwxr-xr-x | 935 KB | **v2** | ✅ Yes | ✅ Yes |
| `client/manager/v2/.data/` | kousha | drwx------ | 139 KB | v2 (old) | ❌ No | ❌ No |
| `/tmp/meshx-manager/` | root | drwx------ | unknown | v1 (test) | ❌ No | ❌ No |
| `/tmp/meshx-test-empty/` | kousha | drwx------ | 0 | test | ❌ No | ❌ No |
| `~/.meshx/` | root | drwx------ | unknown | unknown | ❌ No | ❌ No |

### v1 Data Directory Contents

```
~/Library/Application Support/meshx-manager/
├── admin_pubkey.hex      (183 B)  - YubiKey admin public key
├── audit.log             (6.3 KB) - Audit entries (file-based)
├── core-unlock-debug.log (6.8 KB) - Debug log
├── install_version       (6 B)    - "1.0.0"
├── manager.db            (74 KB)  - SQLite DB
├── secure.db             (77 B)   - Encrypted secrets reference
├── state.json            (120 B)  - Setup state
└── artifacts/            (empty)  - No artifacts created
```

### v2 Data Directory Contents

```
client/manager/v2/data/
├── credentials/
│   └── dbaaed09-...enc  (111 B)  - Encrypted provider credential
├── meshx.db             (164 KB) - SQLite DB
├── meshx.db-shm         (33 KB)  - WAL shared memory
└── meshx.db-wal         (738 KB) - WAL journal
```

### Database Schema Comparison

| Table | v1 | v2 | Migration Status |
|-------|----|----|------------------|
| schema_migrations | ✅ (INTEGER pk) | ✅ (TEXT pk) | ⚠️ Incompatible |
| nodes | ✅ | ✅ | 🔄 Schema differs |
| provider_accounts | ✅ | ✅ | 🔄 Schema differs |
| provision_templates | ✅ | ✅ | 🔄 Schema differs |
| artifacts | ✅ | ✅ | 🔄 Schema differs |
| node_groups | ❌ | ✅ | v2 only |
| sessions | ❌ | ✅ | v2 only |
| audit_log | ❌ (file) | ✅ (table) | v2 only |
| api_tokens | ❌ | ✅ | v2 only |
| settings | ❌ | ✅ | v2 only |

### Keychain Entries

| Service | Account | Used By |
|---------|---------|---------|
| meshx-manager | meshx:provider:do:token | v1 |
| meshx-manager | meshx:manager:secure-db-key | v1 |

---

## D) Compatibility Assessment

### Directory: `~/Library/Application Support/meshx-manager/`

| Verdict | **SAFE TO ARCHIVE** |
|---------|---------------------|
| Reason | v1 data with incompatible schema. v2 does NOT read this directory. Contains admin_pubkey.hex which may be re-imported if same YubiKey is used. |
| Action | Archive before deletion; admin_pubkey.hex can be regenerated from YubiKey. |

### Directory: `~/Library/Application Support/MESHX/`

| Verdict | **SAFE TO IGNORE** |
|---------|---------------------|
| Reason | Root-owned, likely created by Desktop client. v2 Manager does not use it. Desktop client is separate. |
| Action | Leave alone unless migrating Desktop too. |

### Directory: `client/manager/v2/data/`

| Verdict | **v2 ACTIVE DATA** |
|---------|---------------------|
| Reason | Created by v2, actively used. Contains 41 audit entries, settings, and 1 encrypted credential. |
| Action | Keep. This IS the v2 data directory. |

### Directory: `client/manager/v2/.data/`

| Verdict | **SAFE TO DELETE** |
|---------|---------------------|
| Reason | Old v2 development data. Empty credentials dir. Superceded by `data/`. |
| Action | Delete after confirming no unique data. |

### Directory: `/tmp/meshx-manager/`

| Verdict | **MUST BE DELETED** |
|---------|---------------------|
| Reason | Root-owned temp directory from v1 test runs. Could cause permission issues. |
| Action | `sudo rm -rf /tmp/meshx-manager/` |

### Directory: `/tmp/meshx-test-empty/`

| Verdict | **SAFE TO DELETE** |
|---------|---------------------|
| Reason | Empty test directory. |
| Action | `rm -rf /tmp/meshx-test-empty/` |

### Directory: `~/.meshx/`

| Verdict | **MUST BE DELETED** |
|---------|---------------------|
| Reason | Root-owned hidden dir. Source unknown. Could interfere with v2. |
| Action | `sudo rm -rf ~/.meshx/` |

### Keychain Entries

| Entry | Verdict | Reason |
|-------|---------|--------|
| meshx:provider:do:token | **SAFE TO DELETE** | v2 uses encrypted file storage, not keychain |
| meshx:manager:secure-db-key | **SAFE TO DELETE** | v1-specific encryption key |

---

## E) Cleanup Plan

### Step 1: Stop All Managers

```bash
# Stop v1 manager (PID 11990)
pkill -f "bin/meshx-manager"

# Verify stopped
sleep 2
lsof -i :9090
# Expected: no output (port free)
```

### Step 2: Backup v1 Data (Archive Only)

```bash
# Create backup directory
mkdir -p ~/meshx-v1-backup

# Archive v1 Application Support data
tar -czf ~/meshx-v1-backup/meshx-manager-appsupport.tar.gz \
  -C "$HOME/Library/Application Support" meshx-manager/

# Archive v1 audit log separately (for compliance)
cp "$HOME/Library/Application Support/meshx-manager/audit.log" \
   ~/meshx-v1-backup/v1-audit.log

# Archive keychain entries (export tokens if needed)
security find-generic-password -s "meshx-manager" -a "meshx:provider:do:token" -w \
  > ~/meshx-v1-backup/do-token.txt 2>/dev/null || echo "No token found"

# Record backup manifest
echo "Backup created: $(date)" > ~/meshx-v1-backup/MANIFEST.txt
ls -la ~/meshx-v1-backup/ >> ~/meshx-v1-backup/MANIFEST.txt
```

### Step 3: Remove Legacy Binaries and Data ⚠️

```bash
# ⚠️ IRREVERSIBLE: Remove v1 Application Support data
rm -rf "$HOME/Library/Application Support/meshx-manager/"

# ⚠️ IRREVERSIBLE: Remove v1 binary (keep v2)
rm -f /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/bin/meshx-manager

# Remove temp files
rm -f /tmp/meshx-desktop
rm -f /tmp/meshx-test-build
rm -rf /tmp/MESHX.app
rm -f /tmp/meshx-manager.log
rm -f /tmp/meshx-piv-debug.log
rm -f /tmp/meshx_*.txt
rm -f /tmp/meshx_*.md
rm -rf /tmp/meshx-test-empty

# ⚠️ REQUIRES SUDO: Remove root-owned directories
sudo rm -rf /tmp/meshx-manager/
sudo rm -rf ~/.meshx/

# Remove old v2 dev data
rm -rf /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager/v2/.data/

# Remove keychain entries
security delete-generic-password -s "meshx-manager" -a "meshx:provider:do:token" 2>/dev/null
security delete-generic-password -s "meshx-manager" -a "meshx:manager:secure-db-key" 2>/dev/null
```

### Step 4: Start Manager v2

```bash
# Option A: Run from v2 bin directory
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager/v2
./bin/meshx-manager --data-dir=./data

# Option B: Run with explicit paths
/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager/v2/bin/meshx-manager \
  --data-dir=/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager/v2/data

# Verify running
curl -s "http://127.0.0.1:9090/health?format=json" | jq .
# Expected: {"version":"2.0.0","build":"7d6edb0",...}
```

### Step 5: Verify Clean State

```bash
# Check no legacy data remains
ls -la "$HOME/Library/Application Support/" | grep -i meshx
# Expected: only MESHX/ (desktop, if kept)

# Check no legacy binaries
ls -la /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/bin/
# Expected: only meshx-desktop (if kept)

# Check no temp files
ls /tmp/meshx* 2>/dev/null
# Expected: no output

# Check keychain clean
security dump-keychain 2>/dev/null | grep -i "meshx-manager"
# Expected: no output (v1 entries removed)

# Check v2 is sole manager
ps aux | grep meshx-manager | grep -v grep
# Expected: single v2 process
```

---

## F) Risk Flags

### ⚠️ IRREVERSIBLE: v1 Data Deletion

**Risk:** Once `~/Library/Application Support/meshx-manager/` is deleted, the following are lost:
- admin_pubkey.hex (can be regenerated from YubiKey)
- audit.log (compliance concern if not backed up)
- Any configured provider tokens (can be re-added)

**Mitigation:** Step 2 creates backup. Verify backup integrity before Step 3.

### ⚠️ IRREVERSIBLE: Keychain Entry Deletion

**Risk:** DO token stored in keychain will be deleted.

**Mitigation:** Export token in Step 2 if you need to re-add it to v2.

### ⚠️ ROOT-OWNED DIRECTORIES

**Risk:** `/tmp/meshx-manager/` and `~/.meshx/` require `sudo` to remove. If these are needed by another component, removal may break it.

**Mitigation:** Check if any process is using these directories before deletion:
```bash
lsof +D /tmp/meshx-manager/ 2>/dev/null
lsof +D ~/.meshx/ 2>/dev/null
```

### ⚠️ SCHEMA INCOMPATIBILITY

**Risk:** v1 and v2 database schemas are incompatible. v2 CANNOT read v1 data directly.

**Mitigation:** v1 has 0 nodes and 0 artifacts. No data migration needed. Start fresh on v2.

### ⚠️ DESKTOP CLIENT DEPENDENCY

**Risk:** Desktop client (PID 67442) may depend on v1 manager.

**Mitigation:** Stop desktop client before migration if it uses manager APIs:
```bash
pkill -f "MESHX.app"
```

### ✅ NO DATA LOSS FOR v2

**Confirmation:** v2 data directory contains:
- 41 audit log entries
- Settings (theme, timeouts)
- 1 encrypted provider credential

These will be preserved.

---

## Summary

| Item | Current State | After Migration |
|------|---------------|-----------------|
| Active Manager | v1 (PID 11990) | v2 only |
| Port 9090 | v1 bound | v2 bound |
| v1 Data | 192 KB in App Support | Archived + Deleted |
| v2 Data | 935 KB in v2/data/ | Preserved |
| Legacy Binaries | 2 in client/bin/ | 1 (meshx-desktop only) |
| Temp Files | ~50 MB | 0 |
| Keychain Entries | 2 (v1) | 0 (v2 uses file storage) |

**After following this plan:**
> "We are now 100% on Manager v2, with no legacy state remaining."
