# MESHX Deployment Guide

This guide covers deploying and operating a MESHX overlay network.

## Table of Contents

1. [Prerequisites](#prerequisites)
2. [Admin Setup](#admin-setup)
3. [Node Deployment](#node-deployment)
4. [Network Bootstrap](#network-bootstrap)
5. [Monitoring](#monitoring)
6. [Operations](#operations)
7. [Troubleshooting](#troubleshooting)

## Prerequisites

### System Requirements

**Minimum** (per node):
- CPU: 2 cores
- RAM: 2 GB
- Disk: 10 GB
- Network: 10 Mbps

**Recommended** (relay/exit):
- CPU: 4+ cores
- RAM: 8 GB
- Disk: 50 GB SSD
- Network: 100+ Mbps

### Software Requirements

- Go 1.23 or later
- Linux kernel 5.4+ (for optimal QUIC performance)
- Optional: Docker for containerized deployment

### Network Requirements

- **Ports**:
  - 8080/UDP: QUIC transport (configurable)
  - 9090/TCP: Metrics (configurable)

- **Firewall Rules**:
  - Allow UDP 8080 inbound (public nodes)
  - Allow TCP 9090 inbound (metrics, internal only)

## Admin Setup

### 1. Generate Admin Keys

```bash
# Build admin tool
go build -o admin-tool cmd/admin-tool/main.go

# Generate admin key pair
./admin-tool keygen --output keys/admin.key

# Extract public key
./admin-tool pubkey --key keys/admin.key > keys/admin.pub
```

**Security**: Store `admin.key` securely (encrypted, access-controlled). The network's security depends on this key.

### 2. Create Initial Network Configuration

Create a directory structure:
```
network-config/
├── keys/
│   ├── admin.key        # Admin private key (SECURE!)
│   └── admin.pub        # Admin public key (distribute)
├── updates/
│   ├── seeds.json       # Seed list
│   ├── relays/          # Relay node updates
│   ├── exits/           # Exit node updates
│   └── clients/         # Client node updates
└── batches/
    └── initial.json     # Initial signed batch
```

### 3. Create Seed List Update

```bash
./admin-tool create-seed-list \
  --key keys/admin.key \
  --epoch 1 \
  --seeds "seed1.example.com:8080,us-west,AS13335" \
  --seeds "seed2.example.com:8080,eu-central,AS24940" \
  --seeds "seed3.example.com:8080,ap-south,AS16509" \
  --out updates/seeds.json
```

### 4. Authorize Nodes

For each node, create an AddNode update:

```bash
# Generate node identity (on the node itself)
go run cmd/generate-identity/main.go --output node-identity.key

# Extract node ID
go run cmd/extract-node-id/main.go --identity node-identity.key

# Admin creates AddNode update
./admin-tool add-node \
  --key keys/admin.key \
  --node-id <hex-node-id> \
  --role relay \
  --region us-west \
  --asn AS13335 \
  --epoch 2 \
  --out updates/relays/relay1.json
```

**Roles**:
- `client`: Initiates flows, typically end-user
- `relay`: Forwards traffic, middle hop
- `exit`: Terminates flows, connects to internet

### 5. Create Initial Batch

```bash
./admin-tool sign-batch \
  --key keys/admin.key \
  --updates updates/ \
  --out batches/initial.json
```

This creates a signed batch (SUH) containing all updates.

## Node Deployment

### Option 1: Binary Deployment

#### Build Binaries

```bash
# Build all node types
make build

# Or individually
go build -o bin/client cmd/client/main.go
go build -o bin/relay cmd/relay/main.go
go build -o bin/exit cmd/exit/main.go
```

#### Deploy Files

On each node:
```
/opt/meshx/
├── bin/
│   └── relay                    # Binary (relay, exit, or client)
├── config/
│   ├── node.yaml                # Node configuration
│   └── admin.pub                # Admin public key
├── data/
│   ├── identity.key             # Node identity
│   └── updates/
│       └── initial.json         # Initial batch
└── logs/
```

#### Create Configuration

`/opt/meshx/config/node.yaml`:
```yaml
# Node identity
identity_key: /opt/meshx/data/identity.key

# Admin configuration
admin_public_key_file: /opt/meshx/config/admin.pub
updates_file: /opt/meshx/data/updates/initial.json

# Network
listen_address: "0.0.0.0:8080"

# Bootstrap seeds (3+ required)
bootstrap_seeds:
  - address: "seed1.example.com:8080"
    region_tag: "us-west"
    asn_tag: "AS13335"
  - address: "seed2.example.com:8080"
    region_tag: "eu-central"
    asn_tag: "AS24940"
  - address: "seed3.example.com:8080"
    region_tag: "ap-south"
    asn_tag: "AS16509"

# Neighbors
target_degree: 5
max_degree: 10

# Paths (client/relay)
max_paths_per_exit: 3
path_discovery_interval: 60s
path_probe_interval: 30s

# Flows (client/exit)
max_flows: 100

# Queues (relay/exit)
max_queue_size: 1000
red_min_threshold: 10
red_max_threshold: 50

# Metrics
metrics_address: ":9090"
metrics_enabled: true

# Logging
log_level: info
log_format: json
log_output: /opt/meshx/logs/node.log
```

#### Start Node

```bash
# Using systemd
sudo systemctl start meshx-relay

# Or manually
/opt/meshx/bin/relay --config /opt/meshx/config/node.yaml
```

### Option 2: Docker Deployment

#### Build Docker Image

```Dockerfile
FROM golang:1.23-alpine AS builder

WORKDIR /build
COPY . .
RUN go build -o relay cmd/relay/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates

COPY --from=builder /build/relay /usr/local/bin/relay
COPY config/node.yaml /etc/meshx/node.yaml

EXPOSE 8080/udp 9090/tcp

ENTRYPOINT ["/usr/local/bin/relay"]
CMD ["--config", "/etc/meshx/node.yaml"]
```

#### Run Container

```bash
docker run -d \
  --name meshx-relay \
  -p 8080:8080/udp \
  -p 9090:9090/tcp \
  -v /opt/meshx/data:/data \
  -v /opt/meshx/config:/etc/meshx \
  meshx-relay:latest
```

### Option 3: Kubernetes Deployment

See `deployments/kubernetes/` for Helm charts and manifests.

## Network Bootstrap

### Phase 1: Seed Nodes (Days 1-3)

1. Deploy 3-5 seed nodes in diverse regions
2. Start seeds with bootstrap mode disabled (they're the network)
3. Verify seeds can communicate:

```bash
# On seed1
curl http://localhost:9090/metrics | grep neighbors_active
# Should show 2-4 neighbors after a few minutes
```

### Phase 2: Relay Nodes (Days 3-7)

1. Deploy 10-20 relay nodes
2. Configure relays to bootstrap from seeds
3. Monitor gossip propagation:

```bash
curl http://localhost:9090/metrics | grep updates_received_total
# Should increment as updates propagate
```

### Phase 3: Exit Nodes (Days 7-10)

1. Deploy exit nodes in desired locations
2. Configure exit policies (allowed destinations)
3. Test reachability from relays

### Phase 4: Client Onboarding (Day 10+)

1. Create AddNode updates for clients
2. Distribute client binaries and config
3. Monitor flow creation success rate

## Monitoring

### Prometheus Setup

#### Scrape Configuration

`prometheus.yaml`:
```yaml
global:
  scrape_interval: 15s

scrape_configs:
  - job_name: 'meshx-nodes'
    static_configs:
      - targets:
          - 'relay1:9090'
          - 'relay2:9090'
          - 'exit1:9090'
    relabel_configs:
      - source_labels: [__address__]
        target_label: instance
```

#### Key Metrics

**Flow Metrics**:
- `meshx_flows_active`: Current active flows
- `meshx_flows_total`: Total flows created
- `meshx_chunks_sent_total`: Chunks sent
- `meshx_bytes_sent_total`: Bytes sent

**Queue Metrics**:
- `meshx_queue_size`: Current queue depth
- `meshx_queue_drops_total`: Packets dropped by RED
- `meshx_queue_marks_total`: ECN marks

**Path Metrics**:
- `meshx_paths_active`: Active paths cached
- `meshx_path_probes_total`: Path probes sent

**Neighbor Metrics**:
- `meshx_neighbors_active`: Connected neighbors
- `meshx_neighbors_total`: Total neighbors seen

**Control Plane**:
- `meshx_updates_received_total`: Updates received
- `meshx_updates_applied_total`: Updates applied
- `meshx_gossip_messages_total`: Gossip messages sent

### Grafana Dashboards

Example dashboard panels:

1. **Flow Overview**:
   - Active flows (gauge)
   - Flow creation rate (graph)
   - Throughput (bytes/sec)

2. **Network Health**:
   - Neighbor count (graph)
   - Update propagation latency (histogram)
   - SWIM failure rate

3. **Performance**:
   - Queue utilization (heatmap)
   - RED drop rate (graph)
   - Path RTT distribution (histogram)

### Alerting Rules

`alerts.yaml`:
```yaml
groups:
  - name: meshx
    rules:
      # No neighbors
      - alert: MESHXNoNeighbors
        expr: meshx_neighbors_active == 0
        for: 5m
        annotations:
          summary: "Node {{ $labels.instance }} has no neighbors"

      # High queue drops
      - alert: MESHXHighDropRate
        expr: rate(meshx_queue_drops_total[5m]) > 100
        for: 5m
        annotations:
          summary: "High packet drop rate on {{ $labels.instance }}"

      # Stale updates
      - alert: MESHXStaleUpdates
        expr: time() - meshx_last_update_timestamp > 3600
        for: 10m
        annotations:
          summary: "No updates received in 1 hour on {{ $labels.instance }}"
```

## Operations

### Adding a New Node

1. Generate identity on new node:
```bash
./meshx-keygen --output identity.key
./meshx-extract-id --identity identity.key
```

2. Admin creates AddNode update:
```bash
./admin-tool add-node \
  --key admin.key \
  --node-id <id> \
  --role relay \
  --epoch <next-epoch> \
  --out add-relay-new.json
```

3. Sign and distribute:
```bash
./admin-tool sign-batch \
  --key admin.key \
  --updates add-relay-new.json \
  --out batch-new.json
```

4. Gossip propagates update automatically to all nodes
5. New node bootstraps using seeds

### Revoking a Node

1. Create RevokeNode update:
```bash
./admin-tool revoke-node \
  --key admin.key \
  --node-id <id-to-revoke> \
  --reason "Compromised key" \
  --epoch <next-epoch> \
  --out revoke.json
```

2. Sign and propagate:
```bash
./admin-tool sign-batch \
  --key admin.key \
  --updates revoke.json \
  --out batch-revoke.json
```

3. Update propagates via P0 burst (reaches all nodes in ~30s)
4. Nodes immediately drop connections to revoked node

### Rotating Admin Key

1. Generate new admin key:
```bash
./admin-tool keygen --output admin-new.key
```

2. Create AdminKeyRotation update (signed with OLD key):
```bash
./admin-tool rotate-admin-key \
  --old-key admin.key \
  --new-key admin-new.key \
  --epoch <next-epoch> \
  --out rotate.json
```

3. Propagate update
4. All nodes now accept updates signed by new key
5. Securely destroy old key

### Updating Configuration

Non-admin configuration (neighbor degree, queue params, etc.) can be updated via rolling restart:

1. Update config files on nodes
2. Restart nodes one at a time:
```bash
# On each node
systemctl restart meshx-relay
# Wait for node to rejoin (check metrics)
# Proceed to next node
```

### Backing Up Network State

Admin should maintain:
- All AdminUpdate files
- Signed batches (SUH)
- Admin key (encrypted backup)

```bash
# Backup script
tar czf meshx-backup-$(date +%Y%m%d).tar.gz \
  updates/ \
  batches/ \
  keys/admin.key

# Encrypt backup
gpg --symmetric --cipher-algo AES256 \
  meshx-backup-$(date +%Y%m%d).tar.gz
```

## Troubleshooting

### Node Won't Bootstrap

**Symptoms**: Node shows 0 neighbors, no updates received

**Diagnosis**:
```bash
# Check connectivity to seeds
nc -uzv seed1.example.com 8080

# Check logs
tail -f /opt/meshx/logs/node.log | grep bootstrap

# Check metrics
curl http://localhost:9090/metrics | grep bootstrap
```

**Solutions**:
1. Verify seeds are reachable (firewall, routing)
2. Check admin public key matches (compare SHA-256 hash)
3. Ensure node is authorized (AddNode update exists)
4. Verify seed list has 3+ diverse seeds

### High Latency

**Symptoms**: Flow RTT > 500ms, slow data transfer

**Diagnosis**:
```bash
# Check path metrics
curl http://localhost:9090/metrics | grep path

# Check queue depth
curl http://localhost:9090/metrics | grep queue_size

# Check BBR state
grep -i bbr /opt/meshx/logs/node.log
```

**Solutions**:
1. Increase path probe frequency (find faster paths)
2. Adjust RED thresholds (reduce queueing delay)
3. Enable more parallel paths (increase max_paths_per_exit)
4. Check network path (traceroute, MTR)

### Gossip Not Propagating

**Symptoms**: Nodes have different max_epoch values

**Diagnosis**:
```bash
# Check max epoch on multiple nodes
for node in relay{1..5}; do
  echo -n "$node: "
  curl -s http://$node:9090/metrics | grep max_epoch
done

# Check gossip queue depths
curl http://localhost:9090/metrics | grep gossip
```

**Solutions**:
1. Verify network connectivity between nodes
2. Check neighbor count (need 3+ for redundancy)
3. Force anti-entropy sync (trigger via API or restart)
4. Check for network partitions

### Frequent SWIM Failures

**Symptoms**: Neighbors marked as failed/suspect frequently

**Diagnosis**:
```bash
# Check SWIM stats
grep -i swim /opt/meshx/logs/node.log

# Check ping RTT
curl http://localhost:9090/metrics | grep ping
```

**Solutions**:
1. Increase SWIM timeout (if on high-latency network)
2. Check for packet loss (ping, mtr)
3. Reduce neighbor count (may be overloaded)
4. Check CPU utilization (may be processing-bound)

### Memory Leak

**Symptoms**: Memory usage grows unbounded

**Diagnosis**:
```bash
# Check process memory
ps aux | grep meshx

# Get heap profile
curl http://localhost:9090/debug/pprof/heap > heap.prof
go tool pprof heap.prof
```

**Solutions**:
1. Check for flow leaks (flows not cleaned up)
2. Verify retransmit queue is bounded
3. Ensure old updates are pruned (retention window)
4. Report bug with heap profile

## Performance Tuning

### Relay Optimization

For high-throughput relay:
```yaml
# Increase queue size
max_queue_size: 5000

# Aggressive RED
red_min_threshold: 50
red_max_threshold: 200

# More neighbors
target_degree: 8
max_degree: 15
```

### Exit Optimization

For many concurrent flows:
```yaml
# Increase flow limit
max_flows: 1000

# Larger reassembly buffers
max_reassembly_buffer: 512

# More CPU for crypto
# (deployment: allocate 8+ cores)
```

### Client Optimization

For maximum throughput:
```yaml
# More parallel paths
max_paths_per_exit: 5

# Aggressive path discovery
path_discovery_interval: 30s

# Larger send window
max_inflight_chunks: 200
```

## Security Hardening

### Node Isolation

Run each node in a separate container/VM:
```bash
# Docker with user namespaces
docker run --userns-remap=default ...

# Or systemd with sandboxing
[Service]
User=meshx
Group=meshx
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ReadWritePaths=/opt/meshx/data
```

### Key Management

- **Admin Key**: Store in HSM or encrypted vault
- **Node Keys**: Generate on node, never export private key
- **Rotation**: Rotate admin key annually

### Network Policies

Firewall rules:
```bash
# Only allow QUIC and metrics
iptables -A INPUT -p udp --dport 8080 -j ACCEPT
iptables -A INPUT -p tcp --dport 9090 -s 10.0.0.0/8 -j ACCEPT
iptables -A INPUT -j DROP
```

### Monitoring

- Alert on unauthorized access attempts
- Log all admin operations
- Monitor for anomalous traffic patterns

## Scaling

### Horizontal Scaling

Add more relays/exits as traffic grows:
- **< 100 flows**: 3 relays, 1 exit
- **100-1000 flows**: 10 relays, 3 exits
- **1000-10000 flows**: 50 relays, 10 exits
- **10000+ flows**: 100+ relays, 20+ exits

### Geographic Distribution

Deploy nodes in multiple regions:
- Reduces latency (clients connect to nearby nodes)
- Improves resilience (regional outages)
- Enables traffic routing preferences

### Load Balancing

Currently manual (client selects exit), future enhancements:
- DNS-based exit discovery
- Geographic exit selection
- Load-based exit selection

## References

- [Architecture Documentation](architecture.md)
- [Protocol Specification](protocol.md)
- [API Documentation](api.md)
- [Prometheus Best Practices](https://prometheus.io/docs/practices/)
- [QUIC Deployment Guide](https://www.rfc-editor.org/rfc/rfc9000.html)
