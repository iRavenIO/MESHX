package tun

import (
	"net"
	"testing"
)

func TestNewRoutingTable(t *testing.T) {
	rt := NewRoutingTable()

	if rt == nil {
		t.Fatal("NewRoutingTable returned nil")
	}
}

func TestRoutingDecideFullTunnel(t *testing.T) {
	rt := NewRoutingTable()

	// Create a valid IPv4 packet (minimal header)
	packet := make([]byte, 20)
	packet[0] = 0x45 // IPv4, header length 5 words
	// Destination IP: 8.8.8.8
	packet[16] = 8
	packet[17] = 8
	packet[18] = 8
	packet[19] = 8

	// Full tunnel mode: everything goes through
	decision := rt.Decide(packet)

	if decision != RouteTunnel {
		t.Errorf("Expected RouteTunnel for full tunnel mode, got %d", decision)
	}
}

func TestRoutingDecideExcluded(t *testing.T) {
	rt := NewRoutingTable()

	// Exclude 10.0.0.0/8
	_, excluded, _ := net.ParseCIDR("10.0.0.0/8")
	rt.SetExcludedRoutes([]*net.IPNet{excluded})

	// Create packet to 10.1.2.3
	packet := make([]byte, 20)
	packet[0] = 0x45
	packet[16] = 10
	packet[17] = 1
	packet[18] = 2
	packet[19] = 3

	decision := rt.Decide(packet)

	if decision != RouteBypass {
		t.Errorf("Expected RouteBypass for excluded network, got %d", decision)
	}

	// Create packet to 8.8.8.8 (not excluded)
	packet[16] = 8
	packet[17] = 8
	packet[18] = 8
	packet[19] = 8

	decision = rt.Decide(packet)

	if decision != RouteTunnel {
		t.Errorf("Expected RouteTunnel for non-excluded address, got %d", decision)
	}
}

func TestRoutingDecideIncluded(t *testing.T) {
	rt := NewRoutingTable()

	// Only include 192.168.0.0/16
	_, included, _ := net.ParseCIDR("192.168.0.0/16")
	rt.SetIncludedRoutes([]*net.IPNet{included})

	// Create packet to 192.168.1.1
	packet := make([]byte, 20)
	packet[0] = 0x45
	packet[16] = 192
	packet[17] = 168
	packet[18] = 1
	packet[19] = 1

	decision := rt.Decide(packet)

	if decision != RouteTunnel {
		t.Errorf("Expected RouteTunnel for included network, got %d", decision)
	}

	// Create packet to 8.8.8.8 (not included)
	packet[16] = 8
	packet[17] = 8
	packet[18] = 8
	packet[19] = 8

	decision = rt.Decide(packet)

	if decision != RouteBypass {
		t.Errorf("Expected RouteBypass for non-included address, got %d", decision)
	}
}

func TestRoutingDecideExitEndpoint(t *testing.T) {
	rt := NewRoutingTable()

	// Set exit endpoint (always bypass)
	rt.SetExitEndpoint(net.ParseIP("1.2.3.4"))

	// Create packet to exit endpoint
	packet := make([]byte, 20)
	packet[0] = 0x45
	packet[16] = 1
	packet[17] = 2
	packet[18] = 3
	packet[19] = 4

	decision := rt.Decide(packet)

	if decision != RouteBypass {
		t.Errorf("Expected RouteBypass for exit endpoint, got %d", decision)
	}
}

func TestRoutingDecideDropInvalid(t *testing.T) {
	rt := NewRoutingTable()

	// Empty packet
	decision := rt.Decide([]byte{})
	if decision != RouteDrop {
		t.Errorf("Expected RouteDrop for empty packet, got %d", decision)
	}

	// Short packet
	decision = rt.Decide([]byte{0x45, 0x00})
	if decision != RouteDrop {
		t.Errorf("Expected RouteDrop for short packet, got %d", decision)
	}

	// Unknown IP version
	packet := make([]byte, 20)
	packet[0] = 0x35 // Invalid version
	decision = rt.Decide(packet)
	if decision != RouteDrop {
		t.Errorf("Expected RouteDrop for invalid IP version, got %d", decision)
	}
}

func TestRoutingDecideIPv6(t *testing.T) {
	rt := NewRoutingTable()

	// IPv6 packet
	packet := make([]byte, 40)
	packet[0] = 0x60 // IPv6
	// Destination: 2001:db8::1
	packet[24] = 0x20
	packet[25] = 0x01
	packet[26] = 0x0d
	packet[27] = 0xb8
	// ... rest is zeros
	packet[38] = 0x00
	packet[39] = 0x01

	decision := rt.Decide(packet)

	if decision != RouteTunnel {
		t.Errorf("Expected RouteTunnel for IPv6 packet, got %d", decision)
	}
}

func TestParseIPHeader(t *testing.T) {
	// IPv4 packet
	packet := make([]byte, 20)
	packet[0] = 0x45        // IPv4, header length 5 words
	packet[2] = 0x00        // Total length high byte
	packet[3] = 0x28        // Total length: 40
	packet[9] = 6           // Protocol: TCP
	packet[12] = 192        // Source IP
	packet[13] = 168
	packet[14] = 1
	packet[15] = 1
	packet[16] = 8          // Dest IP
	packet[17] = 8
	packet[18] = 8
	packet[19] = 8

	header, err := ParseIPHeader(packet)
	if err != nil {
		t.Fatalf("ParseIPHeader failed: %v", err)
	}

	if header.Version != 4 {
		t.Errorf("Expected version 4, got %d", header.Version)
	}

	if header.Protocol != 6 {
		t.Errorf("Expected protocol 6 (TCP), got %d", header.Protocol)
	}

	if !header.SrcIP.Equal(net.ParseIP("192.168.1.1")) {
		t.Errorf("Expected src IP 192.168.1.1, got %s", header.SrcIP)
	}

	if !header.DstIP.Equal(net.ParseIP("8.8.8.8")) {
		t.Errorf("Expected dst IP 8.8.8.8, got %s", header.DstIP)
	}

	if header.Length != 40 {
		t.Errorf("Expected length 40, got %d", header.Length)
	}
}

func TestParseIPHeaderIPv6(t *testing.T) {
	packet := make([]byte, 40)
	packet[0] = 0x60      // IPv6
	packet[4] = 0x00      // Payload length high
	packet[5] = 0x14      // Payload length: 20
	packet[6] = 17        // Next header: UDP
	// Source: 2001:db8::1
	packet[8] = 0x20
	packet[9] = 0x01
	packet[10] = 0x0d
	packet[11] = 0xb8
	packet[22] = 0x00
	packet[23] = 0x01
	// Dest: 2001:db8::2
	packet[24] = 0x20
	packet[25] = 0x01
	packet[26] = 0x0d
	packet[27] = 0xb8
	packet[38] = 0x00
	packet[39] = 0x02

	header, err := ParseIPHeader(packet)
	if err != nil {
		t.Fatalf("ParseIPHeader failed: %v", err)
	}

	if header.Version != 6 {
		t.Errorf("Expected version 6, got %d", header.Version)
	}

	if header.Protocol != 17 {
		t.Errorf("Expected protocol 17 (UDP), got %d", header.Protocol)
	}

	// Total length = payload + 40 (header)
	if header.Length != 60 {
		t.Errorf("Expected length 60, got %d", header.Length)
	}
}
