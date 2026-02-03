#!/bin/bash
# MESHX Network Configuration Verification Script
# Verifies that IP forwarding and NAT are properly configured

set -e

GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m'

EXIT_NODE="${1:-46.101.72.136}"
RELAY_NODE="${2:-167.172.87.193}"

echo "=========================================="
echo "MESHX Network Configuration Verification"
echo "=========================================="
echo ""

# ==========================================
# Verify Exit Node
# ==========================================
echo -e "${YELLOW}Checking Exit Node: $EXIT_NODE${NC}"
echo ""

EXIT_STATUS=0

# Check IP forwarding
echo -n "  IP forwarding... "
IP_FWD=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "cat /proc/sys/net/ipv4/ip_forward 2>/dev/null" || echo "ERROR")
if [ "$IP_FWD" = "1" ]; then
    echo -e "${GREEN}✓ ENABLED${NC}"
else
    echo -e "${RED}✗ DISABLED (value: $IP_FWD)${NC}"
    EXIT_STATUS=1
fi

# Check NAT rules
echo -n "  NAT MASQUERADE... "
NAT_COUNT=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "iptables -t nat -L POSTROUTING -n 2>/dev/null | grep -c MASQUERADE || echo 0")
if [ "$NAT_COUNT" -gt 0 ]; then
    echo -e "${GREEN}✓ CONFIGURED ($NAT_COUNT rule(s))${NC}"
else
    echo -e "${RED}✗ MISSING${NC}"
    EXIT_STATUS=1
fi

# Check iptables-persistent
echo -n "  iptables-persistent... "
IPTABLES_PKG=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "dpkg -l | grep -c iptables-persistent || echo 0")
if [ "$IPTABLES_PKG" -gt 0 ]; then
    echo -e "${GREEN}✓ INSTALLED${NC}"
else
    echo -e "${YELLOW}⚠ NOT INSTALLED (rules will be lost on reboot)${NC}"
fi

# Check journald
echo -n "  journald persistent logging... "
JOURNAL_DIR=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "[ -d /var/log/journal ] && echo 1 || echo 0")
if [ "$JOURNAL_DIR" = "1" ]; then
    echo -e "${GREEN}✓ CONFIGURED${NC}"
else
    echo -e "${YELLOW}⚠ NOT CONFIGURED${NC}"
fi

# Check MESHX service
echo -n "  meshx service... "
SERVICE_STATUS=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "systemctl is-active meshx 2>/dev/null || echo inactive")
if [ "$SERVICE_STATUS" = "active" ]; then
    echo -e "${GREEN}✓ RUNNING${NC}"
else
    echo -e "${RED}✗ NOT RUNNING (status: $SERVICE_STATUS)${NC}"
    EXIT_STATUS=1
fi

# Check QUIC port
echo -n "  QUIC port 4433... "
PORT_LISTEN=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "ss -lun | grep -c :4433 || echo 0")
if [ "$PORT_LISTEN" -gt 0 ]; then
    echo -e "${GREEN}✓ LISTENING${NC}"
else
    echo -e "${YELLOW}⚠ NOT LISTENING${NC}"
fi

echo ""

# ==========================================
# Verify Relay Node
# ==========================================
echo -e "${YELLOW}Checking Relay Node: $RELAY_NODE${NC}"
echo ""

RELAY_STATUS=0

# Check IP forwarding
echo -n "  IP forwarding... "
IP_FWD=$(ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "cat /proc/sys/net/ipv4/ip_forward 2>/dev/null" || echo "ERROR")
if [ "$IP_FWD" = "1" ]; then
    echo -e "${GREEN}✓ ENABLED${NC}"
else
    echo -e "${RED}✗ DISABLED (value: $IP_FWD)${NC}"
    RELAY_STATUS=1
fi

# Check journald
echo -n "  journald persistent logging... "
JOURNAL_DIR=$(ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "[ -d /var/log/journal ] && echo 1 || echo 0")
if [ "$JOURNAL_DIR" = "1" ]; then
    echo -e "${GREEN}✓ CONFIGURED${NC}"
else
    echo -e "${YELLOW}⚠ NOT CONFIGURED${NC}"
fi

# Check MESHX service
echo -n "  meshx service... "
SERVICE_STATUS=$(ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "systemctl is-active meshx 2>/dev/null || echo inactive")
if [ "$SERVICE_STATUS" = "active" ]; then
    echo -e "${GREEN}✓ RUNNING${NC}"
else
    echo -e "${RED}✗ NOT RUNNING (status: $SERVICE_STATUS)${NC}"
    RELAY_STATUS=1
fi

# Check QUIC port
echo -n "  QUIC port 4433... "
PORT_LISTEN=$(ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "ss -lun | grep -c :4433 || echo 0")
if [ "$PORT_LISTEN" -gt 0 ]; then
    echo -e "${GREEN}✓ LISTENING${NC}"
else
    echo -e "${YELLOW}⚠ NOT LISTENING${NC}"
fi

echo ""

# ==========================================
# Network Tests
# ==========================================
echo -e "${YELLOW}Network Connectivity Tests${NC}"
echo ""

# Test exit node internet access
echo -n "  Exit node internet egress... "
EXIT_IP=$(ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "curl -s --max-time 5 https://api.ipify.org 2>/dev/null" || echo "ERROR")
if [ "$EXIT_IP" = "$EXIT_NODE" ]; then
    echo -e "${GREEN}✓ OK (public IP: $EXIT_IP)${NC}"
else
    echo -e "${RED}✗ FAILED (got: $EXIT_IP, expected: $EXIT_NODE)${NC}"
    EXIT_STATUS=1
fi

# Test relay node internet access
echo -n "  Relay node internet egress... "
RELAY_IP=$(ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "curl -s --max-time 5 https://api.ipify.org 2>/dev/null" || echo "ERROR")
if [ "$RELAY_IP" = "$RELAY_NODE" ]; then
    echo -e "${GREEN}✓ OK (public IP: $RELAY_IP)${NC}"
else
    echo -e "${RED}✗ FAILED (got: $RELAY_IP, expected: $RELAY_NODE)${NC}"
    RELAY_STATUS=1
fi

echo ""

# ==========================================
# Detailed Configuration
# ==========================================
echo "=========================================="
echo "Detailed Configuration"
echo "=========================================="
echo ""

echo -e "${YELLOW}Exit Node NAT Rules:${NC}"
ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "iptables -t nat -L POSTROUTING -n -v" | sed 's/^/  /'
echo ""

echo -e "${YELLOW}Exit Node sysctl (network):${NC}"
ssh -o StrictHostKeyChecking=no root@$EXIT_NODE "sysctl net.ipv4.ip_forward net.ipv4.tcp_congestion_control" | sed 's/^/  /'
echo ""

echo -e "${YELLOW}Relay Node sysctl (network):${NC}"
ssh -o StrictHostKeyChecking=no root@$RELAY_NODE "sysctl net.ipv4.ip_forward net.ipv4.tcp_congestion_control" | sed 's/^/  /'
echo ""

# ==========================================
# Summary
# ==========================================
echo "=========================================="
echo "Summary"
echo "=========================================="
echo ""

TOTAL_STATUS=$((EXIT_STATUS + RELAY_STATUS))

if [ $TOTAL_STATUS -eq 0 ]; then
    echo -e "${GREEN}✓ ALL CHECKS PASSED${NC}"
    echo ""
    echo "Network is properly configured for MESHX operation."
    echo ""
    exit 0
else
    echo -e "${RED}✗ SOME CHECKS FAILED${NC}"
    echo ""
    if [ $EXIT_STATUS -ne 0 ]; then
        echo -e "  ${RED}Exit node needs attention${NC}"
    fi
    if [ $RELAY_STATUS -ne 0 ]; then
        echo -e "  ${RED}Relay node needs attention${NC}"
    fi
    echo ""
    echo "Run ./fix_live_nodes.sh to apply fixes."
    echo ""
    exit 1
fi
