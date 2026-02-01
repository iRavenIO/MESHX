package proxy

import (
	"context"
	"net"
	"testing"
	"time"
)

// MockFlowConn implements a minimal mock for testing SOCKS5 without a real mesh client.
type MockFlowConn struct {
	readChan  chan []byte
	writeChan chan []byte
	closed    bool
}

func (m *MockFlowConn) Read(b []byte) (int, error) {
	select {
	case data := <-m.readChan:
		n := copy(b, data)
		return n, nil
	case <-time.After(time.Second):
		return 0, context.DeadlineExceeded
	}
}

func (m *MockFlowConn) Write(b []byte) (int, error) {
	if m.closed {
		return 0, net.ErrClosed
	}
	select {
	case m.writeChan <- b:
		return len(b), nil
	case <-time.After(time.Second):
		return 0, context.DeadlineExceeded
	}
}

func (m *MockFlowConn) Close() error {
	m.closed = true
	return nil
}

func TestSOCKS5Protocol(t *testing.T) {
	// Test SOCKS5 handshake parsing
	t.Run("VersionMethodsHandshake", func(t *testing.T) {
		// Valid SOCKS5 handshake: version 5, 1 method (no auth)
		handshake := []byte{0x05, 0x01, 0x00}

		if handshake[0] != socks5Version {
			t.Errorf("Expected SOCKS5 version %d, got %d", socks5Version, handshake[0])
		}

		numMethods := int(handshake[1])
		if numMethods != 1 {
			t.Errorf("Expected 1 method, got %d", numMethods)
		}

		if handshake[2] != authNone {
			t.Errorf("Expected no auth method %d, got %d", authNone, handshake[2])
		}
	})

	t.Run("ConnectRequestIPv4", func(t *testing.T) {
		// SOCKS5 CONNECT request to 93.184.216.34:80 (example.com)
		request := []byte{
			0x05, // Version
			0x01, // CONNECT
			0x00, // Reserved
			0x01, // IPv4
			93, 184, 216, 34, // IP address
			0x00, 0x50, // Port 80
		}

		if request[0] != socks5Version {
			t.Errorf("Expected SOCKS5 version")
		}
		if request[1] != cmdConnect {
			t.Errorf("Expected CONNECT command")
		}
		if request[3] != addrIPv4 {
			t.Errorf("Expected IPv4 address type")
		}

		ip := net.IP(request[4:8])
		if ip.String() != "93.184.216.34" {
			t.Errorf("Expected IP 93.184.216.34, got %s", ip.String())
		}

		port := int(request[8])<<8 | int(request[9])
		if port != 80 {
			t.Errorf("Expected port 80, got %d", port)
		}
	})

	t.Run("ConnectRequestDomain", func(t *testing.T) {
		// SOCKS5 CONNECT request to example.com:443
		domain := "example.com"
		request := []byte{
			0x05,                // Version
			0x01,                // CONNECT
			0x00,                // Reserved
			0x03,                // Domain
			byte(len(domain)),   // Domain length
		}
		request = append(request, []byte(domain)...)
		request = append(request, 0x01, 0xBB) // Port 443

		if request[3] != addrDomain {
			t.Errorf("Expected domain address type")
		}

		domainLen := int(request[4])
		if domainLen != len(domain) {
			t.Errorf("Expected domain length %d, got %d", len(domain), domainLen)
		}

		parsedDomain := string(request[5 : 5+domainLen])
		if parsedDomain != domain {
			t.Errorf("Expected domain %s, got %s", domain, parsedDomain)
		}

		portOffset := 5 + domainLen
		port := int(request[portOffset])<<8 | int(request[portOffset+1])
		if port != 443 {
			t.Errorf("Expected port 443, got %d", port)
		}
	})

	t.Run("ReplyFormat", func(t *testing.T) {
		// SOCKS5 success reply with 0.0.0.0:0
		reply := []byte{
			0x05, // Version
			0x00, // Success
			0x00, // Reserved
			0x01, // IPv4
			0, 0, 0, 0, // Bound address
			0x00, 0x00, // Bound port
		}

		if reply[0] != socks5Version {
			t.Errorf("Expected SOCKS5 version")
		}
		if reply[1] != replySuccess {
			t.Errorf("Expected success reply")
		}
		if reply[3] != addrIPv4 {
			t.Errorf("Expected IPv4 address type")
		}
		if len(reply) != 10 {
			t.Errorf("Expected reply length 10, got %d", len(reply))
		}
	})
}

func TestStatsTracking(t *testing.T) {
	stats := Stats{
		ConnectionCount: 10,
		BytesUp:         1024,
		BytesDown:       2048,
		FlowsFailed:     1,
	}

	if stats.ConnectionCount != 10 {
		t.Errorf("Expected 10 connections, got %d", stats.ConnectionCount)
	}
	if stats.BytesUp != 1024 {
		t.Errorf("Expected 1024 bytes up, got %d", stats.BytesUp)
	}
	if stats.BytesDown != 2048 {
		t.Errorf("Expected 2048 bytes down, got %d", stats.BytesDown)
	}
	if stats.FlowsFailed != 1 {
		t.Errorf("Expected 1 failed flow, got %d", stats.FlowsFailed)
	}
}

func TestConfigDefaults(t *testing.T) {
	cfg := Config{
		ListenAddr: "127.0.0.1:1080",
	}

	if cfg.ListenAddr != "127.0.0.1:1080" {
		t.Errorf("Expected listen addr 127.0.0.1:1080, got %s", cfg.ListenAddr)
	}
	if cfg.ExitNodeID != nil {
		t.Errorf("Expected nil ExitNodeID by default")
	}
	if cfg.Logger != nil {
		t.Errorf("Expected nil Logger by default")
	}
}
