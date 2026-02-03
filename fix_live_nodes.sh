#!/bin/bash
# MESHX Live Node Remediation Script
# Fixes IP forwarding and NAT configuration on deployed nodes
#
# Usage: ./fix_live_nodes.sh

set -e

# Colors for output
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m' # No Color

echo "=========================================="
echo "MESHX Live Node Remediation"
echo "=========================================="
echo ""

# Node information
EXIT_NODE="46.101.72.136"
RELAY_NODE="167.172.87.193"

# ==========================================
# Fix Exit Node
# ==========================================
echo -e "${YELLOW}Fixing Exit Node: $EXIT_NODE${NC}"
echo ""

ssh -o StrictHostKeyChecking=no root@$EXIT_NODE << 'EOF'
set -e

echo "=========================================="
echo "Exit Node Configuration"
echo "=========================================="
echo ""

# 1. Enable IP forwarding
echo -e "\033[1;33m[1/6] Enabling IP forwarding...\033[0m"
cat > /etc/sysctl.d/99-meshx.conf << 'SYSCTL_EOF'
# MESHX Network Configuration
# Enable IPv4 forwarding (required for relay/exit nodes)
net.ipv4.ip_forward = 1

# Enable IPv6 forwarding
net.ipv6.conf.all.forwarding = 1

# Increase connection tracking table size for high throughput
net.netfilter.nf_conntrack_max = 262144

# TCP congestion control (BBR recommended)
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
SYSCTL_EOF

sysctl -p /etc/sysctl.d/99-meshx.conf
echo -e "\033[0;32m✓ IP forwarding enabled\033[0m"
echo ""

# 2. Detect primary interface
echo -e "\033[1;33m[2/6] Detecting primary network interface...\033[0m"
PRIMARY_IF=$(ip route | grep default | awk '{print $5}' | head -1)
echo "Primary interface: $PRIMARY_IF"
echo -e "\033[0;32m✓ Interface detected\033[0m"
echo ""

# 3. Check if NAT rule already exists
echo -e "\033[1;33m[3/6] Checking existing NAT rules...\033[0m"
EXISTING_RULE=$(iptables -t nat -L POSTROUTING -n | grep -c MASQUERADE || echo 0)
if [ "$EXISTING_RULE" -gt 0 ]; then
    echo "MASQUERADE rule already exists, skipping..."
else
    echo "Adding MASQUERADE rule..."
    iptables -t nat -A POSTROUTING -o $PRIMARY_IF -j MASQUERADE
    echo -e "\033[0;32m✓ NAT rule added\033[0m"
fi
echo ""

# 4. Install iptables-persistent
echo -e "\033[1;33m[4/6] Installing iptables-persistent...\033[0m"
if dpkg -l | grep -q iptables-persistent; then
    echo "iptables-persistent already installed"
else
    DEBIAN_FRONTEND=noninteractive apt-get install -y iptables-persistent
    echo -e "\033[0;32m✓ iptables-persistent installed\033[0m"
fi
echo ""

# 5. Save iptables rules
echo -e "\033[1;33m[5/6] Saving iptables rules...\033[0m"
netfilter-persistent save
echo -e "\033[0;32m✓ Rules saved\033[0m"
echo ""

# 6. Configure journald
echo -e "\033[1;33m[6/6] Configuring systemd-journald...\033[0m"
mkdir -p /var/log/journal
systemctl restart systemd-journald
echo -e "\033[0;32m✓ Journald configured\033[0m"
echo ""

# Verification
echo "=========================================="
echo "Verification"
echo "=========================================="
echo ""

echo -e "\033[1;33mIP Forwarding:\033[0m"
IP_FWD=$(cat /proc/sys/net/ipv4/ip_forward)
if [ "$IP_FWD" = "1" ]; then
    echo -e "\033[0;32m✓ Enabled (value: $IP_FWD)\033[0m"
else
    echo -e "\033[0;31m✗ Disabled (value: $IP_FWD)\033[0m"
fi
echo ""

echo -e "\033[1;33mNAT Rules:\033[0m"
iptables -t nat -L POSTROUTING -n -v | grep -q MASQUERADE && \
    echo -e "\033[0;32m✓ MASQUERADE rule present\033[0m" || \
    echo -e "\033[0;31m✗ MASQUERADE rule missing\033[0m"
echo ""

echo -e "\033[1;33mJournald:\033[0m"
if [ -d "/var/log/journal" ]; then
    echo -e "\033[0;32m✓ Journal directory exists\033[0m"
else
    echo -e "\033[0;31m✗ Journal directory missing\033[0m"
fi
echo ""

echo "NAT Rules Details:"
iptables -t nat -L POSTROUTING -n -v
echo ""

echo "=========================================="
echo "Exit Node Configuration Complete"
echo "=========================================="
EOF

echo -e "${GREEN}✓ Exit node configured successfully${NC}"
echo ""

# ==========================================
# Fix Relay Node
# ==========================================
echo -e "${YELLOW}Fixing Relay Node: $RELAY_NODE${NC}"
echo ""

ssh -o StrictHostKeyChecking=no root@$RELAY_NODE << 'EOF'
set -e

echo "=========================================="
echo "Relay Node Configuration"
echo "=========================================="
echo ""

# 1. Enable IP forwarding
echo -e "\033[1;33m[1/3] Enabling IP forwarding...\033[0m"
cat > /etc/sysctl.d/99-meshx.conf << 'SYSCTL_EOF'
# MESHX Network Configuration
# Enable IPv4 forwarding (required for relay/exit nodes)
net.ipv4.ip_forward = 1

# Enable IPv6 forwarding
net.ipv6.conf.all.forwarding = 1

# Increase connection tracking table size for high throughput
net.netfilter.nf_conntrack_max = 262144

# TCP congestion control (BBR recommended)
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
SYSCTL_EOF

sysctl -p /etc/sysctl.d/99-meshx.conf
echo -e "\033[0;32m✓ IP forwarding enabled\033[0m"
echo ""

# 2. Configure journald
echo -e "\033[1;33m[2/3] Configuring systemd-journald...\033[0m"
mkdir -p /var/log/journal
systemctl restart systemd-journald
echo -e "\033[0;32m✓ Journald configured\033[0m"
echo ""

# 3. Verify
echo -e "\033[1;33m[3/3] Verification...\033[0m"
IP_FWD=$(cat /proc/sys/net/ipv4/ip_forward)
if [ "$IP_FWD" = "1" ]; then
    echo -e "\033[0;32m✓ IP forwarding enabled (value: $IP_FWD)\033[0m"
else
    echo -e "\033[0;31m✗ IP forwarding disabled (value: $IP_FWD)\033[0m"
fi

if [ -d "/var/log/journal" ]; then
    echo -e "\033[0;32m✓ Journal directory exists\033[0m"
else
    echo -e "\033[0;31m✗ Journal directory missing\033[0m"
fi
echo ""

echo "=========================================="
echo "Relay Node Configuration Complete"
echo "=========================================="
EOF

echo -e "${GREEN}✓ Relay node configured successfully${NC}"
echo ""

# ==========================================
# Restart Services
# ==========================================
echo -e "${YELLOW}Restarting MESHX services...${NC}"
echo ""

echo "Restarting exit node service..."
ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "systemctl restart meshx && sleep 2 && systemctl status meshx --no-pager -l | head -20"
echo -e "${GREEN}✓ Exit node service restarted${NC}"
echo ""

echo "Restarting relay node service..."
ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "systemctl restart meshx && sleep 2 && systemctl status meshx --no-pager -l | head -20"
echo -e "${GREEN}✓ Relay node service restarted${NC}"
echo ""

# ==========================================
# Final Verification
# ==========================================
echo "=========================================="
echo "Final Verification"
echo "=========================================="
echo ""

echo -e "${YELLOW}Exit Node ($EXIT_NODE):${NC}"
ssh -o StrictHostKeyChecking=no root@$EXIT_NODE << 'EOF'
echo "  IP forwarding: $(cat /proc/sys/net/ipv4/ip_forward)"
echo "  NAT rules:"
iptables -t nat -L POSTROUTING -n | grep MASQUERADE | sed 's/^/    /'
echo "  Service status:"
systemctl is-active meshx | sed 's/^/    /' || echo "    inactive"
echo "  Recent logs:"
journalctl -u meshx -n 3 --no-pager | sed 's/^/    /'
EOF
echo ""

echo -e "${YELLOW}Relay Node ($RELAY_NODE):${NC}"
ssh -o StrictHostKeyChecking=no root@$RELAY_NODE << 'EOF'
echo "  IP forwarding: $(cat /proc/sys/net/ipv4/ip_forward)"
echo "  Service status:"
systemctl is-active meshx | sed 's/^/    /' || echo "    inactive"
echo "  Recent logs:"
journalctl -u meshx -n 3 --no-pager | sed 's/^/    /'
EOF
echo ""

# ==========================================
# Summary
# ==========================================
echo "=========================================="
echo "Remediation Complete"
echo "=========================================="
echo ""
echo -e "${GREEN}✓ All nodes configured successfully${NC}"
echo ""
echo "Next steps:"
echo "  1. Test internet egress from exit node:"
echo "     ssh root@$EXIT_NODE 'curl -s https://api.ipify.org'"
echo ""
echo "  2. Test E2E traffic flow:"
echo "     curl --socks5 127.0.0.1:1080 https://api.ipify.org"
echo ""
echo "  3. Monitor logs:"
echo "     ssh root@$EXIT_NODE 'journalctl -u meshx -f'"
echo ""
