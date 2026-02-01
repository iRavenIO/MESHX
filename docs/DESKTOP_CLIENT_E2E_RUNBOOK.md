# MESHX Desktop Client - E2E Validation Runbook

This document provides step-by-step procedures to validate the MESHX desktop client MVP.

## Prerequisites

1. **Enrollment Bundle**: Obtain a valid enrollment bundle (`meshx-bundle.json`) from an administrator
2. **Running Relay**: At least one entry relay and one exit node must be accessible
3. **Build Tools**: Go 1.21+ installed

## 1. Build the Desktop Client

```bash
cd /path/to/MESHX/client

# Build the desktop client
go build -o meshx-desktop ./cmd/meshx-desktop

# Verify build
./meshx-desktop --version
# Output: meshx-desktop 0.1.0
```

## 2. Import Enrollment Bundle

```bash
# Import enrollment bundle
# - bundle-pass: passphrase to decrypt the bundle (from admin)
# - local-pass: your local passphrase for the keystore (min 16 chars)

./meshx-desktop import \
    --bundle ~/Downloads/meshx-bundle.json \
    --bundle-pass "bundle-decryption-passphrase" \
    --local-pass "my-secure-local-passphrase-16chars"

# Expected output:
# Importing enrollment bundle...
#
# Import successful!
#   Node ID: <your-node-id>
#   Seeds: 1 entry relay(s)
#   Keystore: /Users/<you>/Library/Application Support/MESHX/identity.keystore
#
# You can now start the client with:
#   meshx-desktop start --passphrase <your-local-passphrase>
```

## 3. Start the SOCKS5 Proxy

```bash
# Start with default settings
./meshx-desktop start \
    --mode client \
    --socks 127.0.0.1:1080 \
    --passphrase "my-secure-local-passphrase-16chars"

# Or with German exit preference
./meshx-desktop start \
    --mode client \
    --socks 127.0.0.1:1080 \
    --prefer-exit DE \
    --passphrase "my-secure-local-passphrase-16chars"

# Or using environment variable
export MESHX_PASSPHRASE="my-secure-local-passphrase-16chars"
./meshx-desktop start --mode client --socks 127.0.0.1:1080 --prefer-exit DE

# Expected output:
# meshx-desktop: service started
#   IPC socket: /Users/<you>/Library/Application Support/MESHX/meshx.sock
#   Identity: unlocked
#   SOCKS5 proxy: 127.0.0.1:1080
#
# meshx-desktop: connected to MESHX network
#   Exit preference: DE (soft hint, fail-open)
#
# Configure your applications to use SOCKS5 proxy at 127.0.0.1:1080
```

## 4. Verify with curl

### 4.1 Basic Connectivity Test

```bash
# Test SOCKS5 proxy with curl
curl --socks5 127.0.0.1:1080 https://ipinfo.io

# Expected output (JSON):
# {
#   "ip": "X.X.X.X",        # Exit node's IP, NOT your real IP
#   "city": "Frankfurt",
#   "region": "Hesse",
#   "country": "DE",        # Should match --prefer-exit if available
#   "org": "AS12345 ...",
#   ...
# }
```

### 4.2 Verify Exit Country

```bash
# Get just the country code
curl --socks5 127.0.0.1:1080 https://ipinfo.io/country

# Expected output:
# DE
# (or another country code if DE was unavailable - fail-open)
```

### 4.3 Verify Different Destinations

```bash
# HTTP site
curl --socks5 127.0.0.1:1080 http://example.com

# HTTPS site
curl --socks5 127.0.0.1:1080 https://www.google.com

# With verbose output to see connection details
curl -v --socks5 127.0.0.1:1080 https://ipinfo.io
```

## 5. Check Status

```bash
# In another terminal
./meshx-desktop status

# Expected output (connected):
# meshx-desktop status: CONNECTED
#   Service: running
#   SOCKS5: 127.0.0.1:1080
#
# Exit Node:
#   Country: DE
#   IP: X.X.X.X
#
# Connection:
#   Latency: 45 ms
#   Uptime: 5m 30s
#   Traffic: ↑ 1.25 MB / ↓ 3.47 MB

# JSON output
./meshx-desktop status --json

# Verbose output
./meshx-desktop status -v
```

## 6. List Available Exits

```bash
./meshx-desktop exits

# Expected output:
# Available Exit Regions:
#
# CODE    REGION                EXITS
# ----    ------                -----
# DE      Germany               2 exit(s)
# NL      Netherlands           1 exit(s)
# CH      Switzerland           1 exit(s)
#
# To prefer an exit region:
#   meshx-desktop start --prefer-exit <CODE>
```

## 7. Verify Fail-Closed Behavior

This test verifies that when the mesh is down, connections are rejected (not allowed through).

### 7.1 Stop the Service

```bash
# Stop the running service
./meshx-desktop stop

# Expected output:
# meshx-desktop: shutdown signal sent
```

### 7.2 Verify Connections Fail

```bash
# Try to connect through the proxy (should fail fast)
curl --socks5 127.0.0.1:1080 https://ipinfo.io

# Expected error:
# curl: (7) Failed to receive SOCKS5 connect request ack.
# or
# curl: (7) Unable to receive initial SOCKS5 response.
```

### 7.3 Verify with Service Running but Mesh Disconnected

If you have control over the relay:

```bash
# 1. Start the client
./meshx-desktop start --mode client --socks 127.0.0.1:1080

# 2. Verify it works
curl --socks5 127.0.0.1:1080 https://ipinfo.io
# (should succeed)

# 3. Stop the entry relay (on the relay server)
# ssh relay-server
# systemctl stop meshx-relay

# 4. Try again - should fail with SOCKS5 error
curl --socks5 127.0.0.1:1080 https://ipinfo.io
# Expected: SOCKS5 general failure (0x01)

# 5. Check status
./meshx-desktop status
# Should show: DISCONNECTED or ERROR
```

## 8. Browser Test Procedure

### 8.1 Firefox Configuration

1. Open Firefox
2. Go to `Settings` → `General` → scroll to `Network Settings` → `Settings...`
3. Select `Manual proxy configuration`
4. Set:
   - SOCKS Host: `127.0.0.1`
   - Port: `1080`
   - Select `SOCKS v5`
   - Check `Proxy DNS when using SOCKS v5`
5. Click `OK`
6. Navigate to `https://ipinfo.io` to verify

### 8.2 Chrome Configuration (macOS)

Chrome uses system proxy settings, or use command line:

```bash
# Start Chrome with SOCKS5 proxy
/Applications/Google\ Chrome.app/Contents/MacOS/Google\ Chrome \
    --proxy-server="socks5://127.0.0.1:1080"
```

### 8.3 Safari Configuration (macOS)

1. System Preferences → Network → Advanced → Proxies
2. Check `SOCKS Proxy`
3. Set server: `127.0.0.1:1080`
4. Click OK and Apply

### 8.4 Verify Browser Test

1. Navigate to `https://ipinfo.io`
2. Verify the displayed IP is NOT your real IP
3. Verify the country matches your exit preference (or any mesh exit)
4. Test normal browsing (Google, news sites, etc.)

## 9. Performance Test

```bash
# Download speed test (small file)
curl --socks5 127.0.0.1:1080 -o /dev/null -w "Speed: %{speed_download} bytes/sec\n" \
    https://speed.hetzner.de/100MB.bin

# Latency test
curl --socks5 127.0.0.1:1080 -o /dev/null -w "Time: %{time_total}s\n" \
    https://www.google.com
```

## 10. Cleanup

```bash
# Stop the service
./meshx-desktop stop

# (Optional) Remove identity
rm -rf ~/Library/Application\ Support/MESHX/
```

## Troubleshooting

### Connection Refused
```
curl: (7) Failed to connect to 127.0.0.1 port 1080
```
**Solution**: Ensure meshx-desktop is running with `start` command.

### SOCKS5 General Failure
```
curl: (7) Failed to receive SOCKS5 connect request ack
```
**Possible causes**:
1. Mesh is disconnected (fail-closed working correctly)
2. Entry relay is unreachable
3. Exit node is unavailable

**Solution**: Check `./meshx-desktop status` for errors.

### Permission Denied
```
meshx-desktop: Data directory is not writable
```
**Solution**: Follow the instructions in the error message to fix ownership.

### Wrong Exit Country
If you specified `--prefer-exit DE` but get a different country:
- This is expected behavior (SOFT preference, fail-open)
- Check logs for "preferred unavailable, fail-open" message
- Run `./meshx-desktop exits` to see available exits

## Expected Test Results Summary

| Test | Expected Result |
|------|-----------------|
| Import bundle | Success, shows Node ID |
| Start SOCKS5 | Listening on 127.0.0.1:1080 |
| curl ipinfo.io | Shows exit node IP (not your IP) |
| Exit preference | Shows preferred country OR fail-open to other |
| Status command | Shows CONNECTED state |
| Exits command | Lists available regions |
| Stop service | Clean shutdown |
| Fail-closed | curl fails with SOCKS5 error when mesh down |
| Browser test | ipinfo.io shows mesh exit IP |
