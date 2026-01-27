# MESHX Node Deployment Guide

**Module 5 Phase 5.1 - Production Relay & Exit Node Deployment**

This guide covers deploying MESHX relay and exit nodes on Linux systems with systemd.

---

## Table of Contents

1. [Prerequisites](#prerequisites)
2. [System Preparation](#system-preparation)
3. [Installing MESHX Binaries](#installing-meshx-binaries)
4. [Relay Node Deployment](#relay-node-deployment)
5. [Exit Node Deployment](#exit-node-deployment)
6. [Monitoring & Health Checks](#monitoring--health-checks)
7. [Security Hardening](#security-hardening)
8. [Troubleshooting](#troubleshooting)
9. [Upgrading Nodes](#upgrading-nodes)

---

## Prerequisites

### System Requirements

**Minimum:**
- Linux (Ubuntu 20.04+, Debian 11+, RHEL 8+)
- 2 CPU cores
- 2 GB RAM
- 10 GB disk space
- systemd

**Recommended:**
- 4+ CPU cores
- 4+ GB RAM
- 20+ GB disk space (logs)
- Public IPv4 address

### Software Dependencies

```bash
# Install Go (if building from source)
wget https://go.dev/dl/go1.25.5.linux-amd64.tar.gz
sudo tar -C /usr/local -xzf go1.25.5.linux-amd64.tar.gz
export PATH=$PATH:/usr/local/go/bin
```

### Network Requirements

- **Relay Node**: UDP/TCP port 4433 must be publicly accessible
- **Exit Node**: UDP/TCP port 4433 + outbound internet access
- Low latency (< 100ms to seed nodes preferred)
- Stable internet connection

---

## System Preparation

### 1. Create meshx User

```bash
sudo useradd --system --no-create-home --shell /bin/false meshx
```

### 2. Create Directory Structure

```bash
sudo mkdir -p /etc/meshx
sudo mkdir -p /var/lib/meshx
sudo mkdir -p /var/log/meshx
sudo chown -R meshx:meshx /var/lib/meshx /var/log/meshx
sudo chmod 750 /etc/meshx /var/lib/meshx /var/log/meshx
```

### 3. Configure Firewall

**Relay Node:**
```bash
# UFW
sudo ufw allow 4433/tcp
sudo ufw allow 4433/udp

# firewalld
sudo firewall-cmd --permanent --add-port=4433/tcp
sudo firewall-cmd --permanent --add-port=4433/udp
sudo firewall-cmd --reload
```

**Exit Node:** (same as relay + outbound rules)

---

## Installing MESHX Binaries

### Option 1: Build from Source

```bash
cd /tmp
git clone https://github.com/iRavenIO/MESHX.git
cd MESHX
go build -o meshx-relay ./cmd/meshx-relay
go build -o meshx-exit ./cmd/meshx-exit
sudo install -m 755 meshx-relay /usr/local/bin/
sudo install -m 755 meshx-exit /usr/local/bin/
```

### Option 2: Download Pre-built Binaries

```bash
# Download latest release
RELEASE_URL="https://github.com/iRavenIO/MESHX/releases/latest"
wget $RELEASE_URL/meshx-relay-linux-amd64 -O meshx-relay
wget $RELEASE_URL/meshx-exit-linux-amd64 -O meshx-exit
sudo install -m 755 meshx-relay /usr/local/bin/
sudo install -m 755 meshx-exit /usr/local/bin/
```

### Verify Installation

```bash
meshx-relay --version
meshx-exit --version
```

---

## Relay Node Deployment

### 1. Generate Identity Key

```bash
# If you have meshx-admin tool:
meshx-admin keygen --output /etc/meshx/relay.key
sudo chown meshx:meshx /etc/meshx/relay.key
sudo chmod 600 /etc/meshx/relay.key

# Without meshx-admin (manual generation):
# The relay daemon will auto-generate on first run
```

### 2. Obtain Admin Public Key

Contact your network administrator to obtain `admin.pub`:

```bash
# Save admin public key
sudo install -m 644 -o meshx -g meshx admin.pub /etc/meshx/admin.pub
```

### 3. Configure Relay Node

Copy and customize the default config:

```bash
sudo cp configs/relay.yaml /etc/meshx/relay.yaml
sudo chown meshx:meshx /etc/meshx/relay.yaml
sudo chmod 640 /etc/meshx/relay.yaml
```

**Edit `/etc/meshx/relay.yaml`:**

```yaml
# Minimal production config
identity_key: /etc/meshx/relay.key
admin_pub_key: /etc/meshx/admin.pub
listen_addr: "0.0.0.0:4433"

seed_nodes:
  - "abc123...@seed1.meshx.network:4433?region=us-east&role=relay"
  - "def456...@seed2.meshx.network:4433?region=eu-west&role=relay"
  - "ghi789...@seed3.meshx.network:4433?region=ap-south&role=relay"

target_degree: 8
max_degree: 16
max_queues: 10000
queue_size: 1000

metrics_addr: "127.0.0.1:9090"
health_addr: "127.0.0.1:9091"
log_level: "info"
log_file: "/var/log/meshx/relay.log"
```

**Critical:** Add at least **3 seed nodes** from different geographic regions.

### 4. Install systemd Service

```bash
sudo cp deployments/systemd/meshx-relay.service /etc/systemd/system/
sudo systemctl daemon-reload
```

### 5. Start Relay Node

```bash
sudo systemctl enable meshx-relay
sudo systemctl start meshx-relay
sudo systemctl status meshx-relay
```

### 6. Verify Operation

```bash
# Check logs
sudo journalctl -u meshx-relay -f

# Check health endpoint
curl http://localhost:9091/health

# Check metrics
curl http://localhost:9090/metrics
```

---

## Exit Node Deployment

### 1. Generate Identity Key

```bash
meshx-admin keygen --output /etc/meshx/exit.key
sudo chown meshx:meshx /etc/meshx/exit.key
sudo chmod 600 /etc/meshx/exit.key
```

### 2. Obtain Admin Public Key

Same as relay node:

```bash
sudo install -m 644 -o meshx -g meshx admin.pub /etc/meshx/admin.pub
```

### 3. Configure Exit Node

```bash
sudo cp configs/exit.yaml /etc/meshx/exit.yaml
sudo chown meshx:meshx /etc/meshx/exit.yaml
sudo chmod 640 /etc/meshx/exit.yaml
```

**Edit `/etc/meshx/exit.yaml`:**

```yaml
identity_key: /etc/meshx/exit.key
admin_pub_key: /etc/meshx/admin.pub
listen_addr: "0.0.0.0:4433"

seed_nodes:
  - "abc123...@seed1.meshx.network:4433?region=us-east&role=relay"
  - "def456...@seed2.meshx.network:4433?region=eu-west&role=relay"
  - "ghi789...@seed3.meshx.network:4433?region=ap-south&role=relay"

target_degree: 8
max_degree: 16
max_flows: 10000
max_bandwidth_mbps: 1000

# IMPORTANT: Restrict destinations for production
allowed_dests:
  - "*.wikipedia.org"
  - "*.archive.org"
  - "!*.gov"
  - "!10.0.0.0/8"
  - "!172.16.0.0/12"
  - "!192.168.0.0/16"

metrics_addr: "127.0.0.1:9090"
health_addr: "127.0.0.1:9091"
log_level: "info"
log_file: "/var/log/meshx/exit.log"
```

**Exit Node Security:**
- ⚠️ **NEVER** use `allowed_dests: ["*"]` in production
- Review local laws regarding exit node operation
- Consider liability and abuse policies

### 4. Install systemd Service

```bash
sudo cp deployments/systemd/meshx-exit.service /etc/systemd/system/
sudo systemctl daemon-reload
```

### 5. Start Exit Node

```bash
sudo systemctl enable meshx-exit
sudo systemctl start meshx-exit
sudo systemctl status meshx-exit
```

### 6. Verify Operation

```bash
sudo journalctl -u meshx-exit -f
curl http://localhost:9091/health
```

---

## Monitoring & Health Checks

### Health Endpoints

**Available on `http://localhost:9091`:**

| Endpoint | Purpose | Response Codes |
|----------|---------|----------------|
| `/health` | Overall health status | 200 (healthy), 503 (unhealthy) |
| `/ready` | Readiness probe (K8s) | 200 (ready), 503 (not ready) |
| `/stats` | Runtime statistics | 200 (JSON stats) |

**Example Health Check:**

```bash
curl -s http://localhost:9091/health | jq
```

```json
{
  "status": "healthy",
  "healthy": true,
  "recovery_state": "HEALTHY",
  "peer_count": 10,
  "target_peers": 8
}
```

### Metrics (Prometheus)

**Available on `http://localhost:9090/metrics`:**

```bash
curl -s http://localhost:9090/metrics | grep meshx
```

**Key Metrics:**
- `meshx_peers_total` - Total neighbor count
- `meshx_peers_healthy` - Healthy neighbors
- `meshx_gossip_messages_total` - Gossip messages sent/received
- `meshx_admin_epoch` - Current admin epoch
- `meshx_recovery_triggers_total` - Network recovery events

### Prometheus Configuration

```yaml
scrape_configs:
  - job_name: 'meshx-relay'
    static_configs:
      - targets: ['relay1.example.com:9090']
        labels:
          role: 'relay'
          region: 'us-east'
```

### Log Monitoring

Logs are written to:
- **Journal**: `sudo journalctl -u meshx-relay -f`
- **File**: `/var/log/meshx/relay.log` (JSON format)

**Log Rotation:**
- Automatic via lumberjack (100 MB, 10 backups, 30 days)

---

## Security Hardening

### 1. systemd Security Features

Our service files include:
- `NoNewPrivileges=true` - Prevent privilege escalation
- `ProtectSystem=strict` - Read-only root filesystem
- `ProtectHome=true` - No access to home directories
- `PrivateTmp=true` - Private /tmp
- `RestrictAddressFamilies` - Only IPv4/IPv6
- `MemoryDenyWriteExecute` - Prevent code injection

### 2. File Permissions

```bash
# Verify permissions
ls -l /etc/meshx/
# Should show:
# -rw------- meshx meshx relay.key
# -rw-r--r-- meshx meshx admin.pub
# -rw-r----- meshx meshx relay.yaml
```

### 3. Network Security

**Monitoring Endpoints:**
- Bind to `127.0.0.1` only (never `0.0.0.0`)
- Use SSH tunnels for remote access:
  ```bash
  ssh -L 9090:localhost:9090 relay-server
  ```

**Firewall:**
- Block all ports except 4433
- Use fail2ban for brute-force protection

### 4. Key Management

**Identity Key:**
- Generate unique key per node
- Store in `/etc/meshx/` with 600 permissions
- Never commit to version control
- Rotate if compromised

**Admin Public Key:**
- Verify checksum before installation
- Update when admin key rotates

---

## Troubleshooting

### Node Won't Start

**Check logs:**
```bash
sudo journalctl -u meshx-relay -n 100 --no-pager
```

**Common Issues:**

1. **Port already in use:**
   ```
   Error: bind: address already in use
   ```
   **Fix:** Change `listen_addr` in config

2. **Identity key permission denied:**
   ```
   Error: failed to load identity key: permission denied
   ```
   **Fix:**
   ```bash
   sudo chown meshx:meshx /etc/meshx/relay.key
   sudo chmod 600 /etc/meshx/relay.key
   ```

3. **No seed nodes:**
   ```
   Warn: No seed nodes configured, waiting for admin updates
   ```
   **Fix:** Add seed nodes to config

### Node Shows "Degraded" Health

**Check peer count:**
```bash
curl -s http://localhost:9091/stats | jq '.total_peers'
```

**Possible causes:**
- Network partition
- Seed nodes unreachable
- Firewall blocking port 4433
- Not authorized by admin (check admin artifacts)

**Recovery:**
```bash
# Trigger manual recovery
sudo systemctl reload meshx-relay  # Sends SIGHUP
```

### High Memory Usage

**Check stats:**
```bash
ps aux | grep meshx-relay
```

**Tune config:**
```yaml
max_queues: 5000   # Reduce from 10000
queue_size: 500    # Reduce from 1000
```

### Config Changes Not Applied

**Reload config:**
```bash
sudo systemctl reload meshx-relay
```

Or restart:
```bash
sudo systemctl restart meshx-relay
```

---

## Upgrading Nodes

### Zero-Downtime Upgrade (TODO)

Currently requires restart:

```bash
# 1. Download new binary
sudo systemctl stop meshx-relay
sudo cp meshx-relay-new /usr/local/bin/meshx-relay

# 2. Restart
sudo systemctl start meshx-relay

# 3. Verify
curl http://localhost:9091/health
```

### Rolling Upgrade for Multiple Nodes

Upgrade one node at a time, wait for health checks:

```bash
for node in relay1 relay2 relay3; do
  ssh $node "sudo systemctl stop meshx-relay && \
             sudo cp /tmp/meshx-relay /usr/local/bin/ && \
             sudo systemctl start meshx-relay"
  sleep 60  # Wait for node to rejoin
  ssh $node "curl -s http://localhost:9091/health | jq"
done
```

---

## Advanced Configuration

### Running Multiple Nodes on One Host

Use different config files and ports:

```bash
# Node 1
/usr/local/bin/meshx-relay --config=/etc/meshx/relay1.yaml

# relay1.yaml:
listen_addr: "0.0.0.0:4433"
metrics_addr: "127.0.0.1:9090"
health_addr: "127.0.0.1:9091"

# Node 2
/usr/local/bin/meshx-relay --config=/etc/meshx/relay2.yaml

# relay2.yaml:
listen_addr: "0.0.0.0:4434"
metrics_addr: "127.0.0.1:9092"
health_addr: "127.0.0.1:9093"
```

### Environment-Specific Configs

```bash
# Development
cp configs/relay.yaml /etc/meshx/relay-dev.yaml
# Edit with lower resource limits

# Staging
cp configs/relay.yaml /etc/meshx/relay-staging.yaml

# Production
cp configs/relay.yaml /etc/meshx/relay-prod.yaml
# Edit with production seed nodes
```

---

## Operational Best Practices

### 1. Monitoring

- Monitor all health endpoints with Prometheus
- Set up alerts for:
  - Node health status != "healthy" for > 5 minutes
  - Peer count < target_degree for > 10 minutes
  - Recovery triggers > 5 per hour

### 2. Capacity Planning

**Relay Node:**
- Start with 8 target_degree, increase to 16 for high-traffic hubs
- Monitor queue depth via metrics

**Exit Node:**
- Set `max_bandwidth_mbps` to 80% of available bandwidth
- Monitor flow count vs `max_flows`

### 3. Geographic Diversity

- Deploy nodes in multiple regions (AWS regions, data centers)
- Use different ISPs/ASNs
- Update seed nodes list with diverse nodes

### 4. Backup & Recovery

**What to back up:**
- Identity key: `/etc/meshx/relay.key`
- Config file: `/etc/meshx/relay.yaml`

**Do NOT back up:**
- Logs (regenerated)
- Runtime state (ephemeral)

**Disaster recovery:**
```bash
# Restore key + config
sudo cp backup/relay.key /etc/meshx/
sudo cp backup/relay.yaml /etc/meshx/
sudo chown meshx:meshx /etc/meshx/*
sudo systemctl restart meshx-relay
```

---

## Support & Resources

- **GitHub Issues**: https://github.com/iRavenIO/MESHX/issues
- **Documentation**: https://github.com/iRavenIO/MESHX/docs
- **Module 4 (Admin)**: See `MODULE4_FINAL_SUMMARY.md`
- **Architecture**: See `ARCHITECTURE.md`

---

**END OF DEPLOYMENT GUIDE**
