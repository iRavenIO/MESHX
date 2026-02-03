# MESHX Network Fix - Deployment Checklist

**Issue**: Return traffic not arriving in E2E tests
**Root Cause**: Missing IP forwarding and NAT configuration
**Status**: ✅ Code fixed, ready for deployment

---

## Pre-Deployment Verification

### 1. Verify Current State (Before Fix)
```bash
# This should show failures
./verify_network_config.sh
```

**Expected failures**:
- ❌ Exit node: IP forwarding DISABLED
- ❌ Exit node: NAT MASQUERADE MISSING
- ❌ Relay node: IP forwarding DISABLED
- ❌ Exit node internet egress: FAILED

**If all checks pass**: The nodes may already be fixed. Skip to E2E testing.

---

## Deployment Steps

### 2. Apply Fixes to Live Nodes
```bash
# This will fix both exit and relay nodes
./fix_live_nodes.sh
```

**Expected output**:
```
========================================
Fixing Exit Node: 46.101.72.136
========================================
✓ IP forwarding enabled
✓ Interface detected
✓ NAT rule added
✓ iptables-persistent installed
✓ Rules saved
✓ Journald configured

========================================
Fixing Relay Node: 167.172.87.193
========================================
✓ IP forwarding enabled
✓ Journald configured

✓ Exit node service restarted
✓ Relay node service restarted
```

**Duration**: ~2-3 minutes

---

## Post-Deployment Verification

### 3. Verify Configuration Applied
```bash
./verify_network_config.sh
```

**Expected results**:
```
✓ ALL CHECKS PASSED

Exit Node (46.101.72.136):
  ✓ IP forwarding: ENABLED
  ✓ NAT MASQUERADE: CONFIGURED
  ✓ iptables-persistent: INSTALLED
  ✓ journald persistent logging: CONFIGURED
  ✓ meshx service: RUNNING
  ✓ QUIC port 4433: LISTENING
  ✓ Exit node internet egress: OK (46.101.72.136)

Relay Node (167.172.87.193):
  ✓ IP forwarding: ENABLED
  ✓ journald persistent logging: CONFIGURED
  ✓ meshx service: RUNNING
  ✓ QUIC port 4433: LISTENING
  ✓ Relay node internet egress: OK (167.172.87.193)
```

**If any checks fail**: Review `/NETWORK_FIX_SUMMARY.md` for troubleshooting

---

## End-to-End Testing

### 4. Test Direct Internet Access from Exit Node
```bash
ssh root@46.101.72.136 "curl -s https://api.ipify.org"
```

**Expected**: `46.101.72.136`

### 5. Test Direct Internet Access from Relay Node
```bash
ssh root@167.172.87.193 "curl -s https://api.ipify.org"
```

**Expected**: `167.172.87.193`

### 6. Test MESHX E2E Traffic Flow
```bash
# Assuming SOCKS5 proxy is running on localhost:1080
curl --socks5 127.0.0.1:1080 https://api.ipify.org
```

**Expected**: `46.101.72.136` (exit node IP)

**If timeout**: Check logs:
```bash
ssh root@46.101.72.136 "journalctl -u meshx -n 50"
ssh root@167.172.87.193 "journalctl -u meshx -n 50"
```

### 7. Test HTTP Request Through MESHX
```bash
curl --socks5 127.0.0.1:1080 https://www.google.com
```

**Expected**: Google homepage HTML

### 8. Test Large File Download
```bash
curl --socks5 127.0.0.1:1080 https://releases.ubuntu.com/22.04/ubuntu-22.04.3-desktop-amd64.iso \
  --output /tmp/test.iso \
  --max-time 60 \
  --max-filesize 10M
```

**Expected**: Partial download (10MB limit), no timeout

---

## Verification Commands

### Quick Health Check
```bash
# All-in-one health check
ssh root@46.101.72.136 "
  echo 'IP Forwarding:' && cat /proc/sys/net/ipv4/ip_forward &&
  echo 'NAT Rules:' && iptables -t nat -L POSTROUTING -n | grep MASQUERADE &&
  echo 'Service:' && systemctl is-active meshx &&
  echo 'Port:' && ss -lun | grep 4433
"
```

### Detailed Configuration Check
```bash
# Show full network configuration
ssh root@46.101.72.136 "
  echo '=== Sysctl ===' &&
  sysctl net.ipv4.ip_forward net.ipv4.tcp_congestion_control &&
  echo &&
  echo '=== NAT Rules ===' &&
  iptables -t nat -L -n -v &&
  echo &&
  echo '=== Connection Tracking ===' &&
  cat /proc/sys/net/netfilter/nf_conntrack_count &&
  cat /proc/sys/net/netfilter/nf_conntrack_max
"
```

### Log Monitoring
```bash
# Watch logs in real-time
ssh root@46.101.72.136 "journalctl -u meshx -f"

# Recent errors only
ssh root@46.101.72.136 "journalctl -u meshx -n 50 -p err"
```

---

## Rollback Plan (Emergency Only)

**If deployment causes issues**:

```bash
# 1. Disable IP forwarding
ssh root@46.101.72.136 "sysctl -w net.ipv4.ip_forward=0"
ssh root@167.172.87.193 "sysctl -w net.ipv4.ip_forward=0"

# 2. Remove NAT rules
ssh root@46.101.72.136 "iptables -t nat -F POSTROUTING"

# 3. Restart services
ssh root@46.101.72.136 "systemctl restart meshx"
ssh root@167.172.87.193 "systemctl restart meshx"

# 4. Verify rollback
./verify_network_config.sh
```

**Note**: Rollback will restore original (broken) state. Only use if deployment introduces new issues.

---

## Success Criteria

✅ **Deployment is successful if**:

1. `./verify_network_config.sh` returns exit code 0
2. Exit node: IP forwarding = 1
3. Exit node: NAT MASQUERADE rule exists
4. Relay node: IP forwarding = 1
5. `ssh root@46.101.72.136 "curl https://api.ipify.org"` returns `46.101.72.136`
6. `curl --socks5 127.0.0.1:1080 https://api.ipify.org` returns `46.101.72.136`
7. No timeout errors in logs
8. HTTP requests complete successfully through SOCKS5 proxy

---

## Post-Deployment Actions

### 1. Monitor for 24 Hours
```bash
# Check logs every 6 hours
ssh root@46.101.72.136 "journalctl -u meshx --since '6 hours ago' | grep -i error"
ssh root@167.172.87.193 "journalctl -u meshx --since '6 hours ago' | grep -i error"
```

### 2. Run Full E2E Test Suite
```bash
cd client/manager/v2
go test -v ./... -timeout 30m
```

### 3. Update Documentation
- [ ] Update deployment guide with network requirements
- [ ] Document IP forwarding requirement
- [ ] Document NAT configuration for exit nodes
- [ ] Add troubleshooting section for network issues

### 4. Commit Changes
```bash
git add client/manager/v2/internal/provider/cloudinit.go
git add fix_live_nodes.sh verify_network_config.sh
git add NETWORK_FIX_SUMMARY.md DEPLOYMENT_CHECKLIST.md
git commit -m "Fix: Add IP forwarding and NAT configuration to cloud-init

- Enable IP forwarding on relay and exit nodes
- Configure NAT MASQUERADE on exit nodes for internet egress
- Enable persistent journald logging
- Add BBR congestion control
- Increase connection tracking table size

Fixes return traffic issue in E2E tests where responses never arrived
due to missing NAT configuration on exit nodes.

Includes remediation scripts for existing deployed nodes:
- fix_live_nodes.sh: Apply fixes to live nodes
- verify_network_config.sh: Verify configuration"
```

---

## Known Issues & Workarounds

### Issue 1: iptables-persistent Prompts
**Symptom**: Debian installer prompts for confirmation (breaks automation)
**Fix**: Already handled with `DEBIAN_FRONTEND=noninteractive`

### Issue 2: Primary Interface Detection Fails
**Symptom**: `ip route` doesn't show default route
**Workaround**: Manually set `PRIMARY_IF`:
```bash
ssh root@46.101.72.136 "
  export PRIMARY_IF=eth0  # or ens3, etc.
  iptables -t nat -A POSTROUTING -o \$PRIMARY_IF -j MASQUERADE
  netfilter-persistent save
"
```

### Issue 3: BBR Not Available
**Symptom**: `sysctl` error for `tcp_congestion_control`
**Workaround**: BBR requires Linux kernel 4.9+. If unavailable, falls back to cubic (default)

---

## Metrics to Track

After deployment, monitor these metrics:

### System Level
```bash
# NAT connection tracking usage
watch -n 5 'cat /proc/sys/net/netfilter/nf_conntrack_count'

# Network throughput
iftop -i eth0

# CPU usage by iptables
top -b -n 1 | grep iptables
```

### Application Level
```bash
# MESHX flow count (if metrics enabled)
curl http://127.0.0.1:9090/metrics | grep meshx_flows_active

# MESHX throughput (if metrics enabled)
curl http://127.0.0.1:9090/metrics | grep meshx_bytes_total
```

---

## Timeline

| Step | Duration | Status |
|------|----------|--------|
| Pre-deployment verification | 1 min | ⏳ Pending |
| Apply fixes to live nodes | 2-3 min | ⏳ Pending |
| Post-deployment verification | 1 min | ⏳ Pending |
| E2E testing | 5 min | ⏳ Pending |
| Documentation updates | 10 min | ⏳ Pending |
| Git commit | 2 min | ⏳ Pending |
| **Total** | **~20 min** | |

---

## Contact & Support

**If issues occur during deployment**:

1. Check logs: `ssh root@<node> "journalctl -u meshx -n 100"`
2. Verify configuration: `./verify_network_config.sh`
3. Review summary: `NETWORK_FIX_SUMMARY.md`
4. Emergency rollback: See "Rollback Plan" section above

---

## Completion Checklist

- [ ] Pre-deployment verification completed
- [ ] Fixes applied to exit node (46.101.72.136)
- [ ] Fixes applied to relay node (167.172.87.193)
- [ ] Post-deployment verification passed
- [ ] Direct internet access tested (exit node)
- [ ] Direct internet access tested (relay node)
- [ ] E2E traffic flow tested (SOCKS5 proxy)
- [ ] HTTP requests working
- [ ] Logs show no errors
- [ ] Changes committed to git
- [ ] Documentation updated

**Sign-off**: _________________ Date: _________

---

**Next**: Once all checks pass, proceed to regular E2E testing and consider this P0 issue RESOLVED.
