package admin

import (
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/cert"
	"github.com/iRavenIO/MESHX/client/runtime"
)

// ============================================================
// Test 1: Admin panel startup on localhost only
// ============================================================

func TestAdminPanel_StartsOnLocalhostOnly(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)
	panel := NewAdminPanel(adapter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start in background
	errCh := make(chan error, 1)
	go func() {
		errCh <- panel.Start(ctx)
	}()

	// Wait for panel to become ready
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		time.Sleep(50 * time.Millisecond)
		resp, err = http.Get("http://127.0.0.1:8080/")
		if err == nil {
			break
		}
	}

	if err != nil {
		t.Fatalf("panel did not start on localhost: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Verify read-only headers
	if resp.Header.Get("X-Read-Only") != "true" {
		t.Fatal("missing X-Read-Only header")
	}
	if resp.Header.Get("X-Local-Only") != "true" {
		t.Fatal("missing X-Local-Only header")
	}

	panel.Stop()
}

// ============================================================
// Test 2: Refusal of non-loopback connections
// ============================================================

func TestAdminPanel_RefusesNonLoopbackConnections(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)
	panel := NewAdminPanel(adapter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go panel.Start(ctx)
	time.Sleep(200 * time.Millisecond)

	// Try to connect from a non-loopback address by dialing with a specific local address
	// We simulate this by verifying the listener only accepts from loopback
	dialer := &net.Dialer{
		LocalAddr: &net.TCPAddr{
			IP:   net.IPv4(0, 0, 0, 0), // Bind to any
			Port: 0,
		},
	}

	// This connection WILL succeed from loopback (same machine)
	conn, err := dialer.Dial("tcp", "127.0.0.1:8080")
	if err != nil {
		t.Fatalf("loopback connection should succeed: %v", err)
	}
	conn.Close()

	// Verify that the loopbackOnlyListener type exists and has the rejection logic
	// by testing it directly with a mock non-loopback address
	t.Run("loopback_listener_rejects_non_loopback", func(t *testing.T) {
		mockConn := &mockConn{remoteAddr: "192.168.1.1:12345"}
		mockListener := &mockListener{conns: []net.Conn{mockConn}}

		llListener := &loopbackOnlyListener{Listener: mockListener}

		// Accept should skip the non-loopback and then error (no more conns)
		_, err := llListener.Accept()
		if err == nil {
			t.Fatal("expected error when only non-loopback connections available")
		}

		// Verify the mock connection was closed (rejected)
		if !mockConn.closed {
			t.Fatal("non-loopback connection was not closed")
		}
	})

	panel.Stop()
}

// ============================================================
// Test 3: No mutation paths (compile-time + runtime)
// ============================================================

func TestAdminPanel_NoMutationPaths(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)
	panel := NewAdminPanel(adapter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go panel.Start(ctx)
	time.Sleep(200 * time.Millisecond)

	// Test POST is rejected
	t.Run("POST_rejected", func(t *testing.T) {
		resp, err := http.Post("http://127.0.0.1:8080/", "application/json", strings.NewReader(`{"action":"revoke"}`))
		if err != nil {
			t.Fatalf("POST request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("POST should be rejected with 405, got %d", resp.StatusCode)
		}
	})

	// Test PUT is rejected
	t.Run("PUT_rejected", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPut, "http://127.0.0.1:8080/", strings.NewReader(`{"profile":"crisis"}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("PUT should be rejected with 405, got %d", resp.StatusCode)
		}
	})

	// Test DELETE is rejected
	t.Run("DELETE_rejected", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodDelete, "http://127.0.0.1:8080/", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("DELETE request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("DELETE should be rejected with 405, got %d", resp.StatusCode)
		}
	})

	// Test PATCH is rejected
	t.Run("PATCH_rejected", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPatch, "http://127.0.0.1:8080/", strings.NewReader(`{"x":1}`))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PATCH request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("PATCH should be rejected with 405, got %d", resp.StatusCode)
		}
	})

	// Verify adapter has no mutation methods via interface check
	t.Run("adapter_read_only_interface", func(t *testing.T) {
		// ReadOnlyAdapter has no Write/Set/Send/Trigger/Close methods.
		// Only TakeSnapshot() and AddAuditEntry() exist.
		// This is verified at compile time by the type definition.
		// Runtime check: adapter methods only return data.
		snap := adapter.TakeSnapshot()
		if snap.TakenAt.IsZero() {
			t.Fatal("snapshot should have a timestamp")
		}
	})

	panel.Stop()
}

// ============================================================
// Test 4: Panel failure does not affect client/runtime
// ============================================================

func TestAdminPanel_FailureIsolatedFromRuntime(t *testing.T) {
	// Create a runtime with a valid config
	profile := runtime.CreateDefaultProfile()
	adapter := newTestAdapter(nil, nil, profile)

	// Panel starts and stops — runtime should be unaffected
	panel := NewAdminPanel(adapter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go panel.Start(ctx)
	time.Sleep(200 * time.Millisecond)

	// Stop panel
	panel.Stop()

	// Verify runtime state is unchanged (adapter still functional)
	snap := adapter.TakeSnapshot()
	if snap.Profile.ProfileID != "default_normal" {
		t.Fatalf("profile should be unchanged after panel stop, got: %s", snap.Profile.ProfileID)
	}

	// Verify panel can be restarted (no leaked state)
	// (Port may still be in TIME_WAIT, so we just verify IsRunning is false)
	if panel.IsRunning() {
		t.Fatal("panel should not be running after Stop()")
	}
}

// ============================================================
// Test 5: Certificate display correctness
// ============================================================

func TestAdminPanel_CertificateDisplayCorrectness(t *testing.T) {
	// Create a valid certificate
	now := time.Now()
	c := &cert.MembershipCertificate{
		NodeID:    "node-abc-123",
		PublicKey: ed25519.PublicKey(make([]byte, 32)),
		Role:     "client",
		Platform: "linux",
		NotBefore: now.Add(-24 * time.Hour),
		NotAfter:  now.Add(30 * 24 * time.Hour), // 30 days from now — valid
		AdminSig: []byte("test-signature-bytes-for-fingerprint"),
	}

	adapter := newTestAdapter(nil, c, nil)
	snap := adapter.TakeSnapshot()

	// Verify certificate snapshot
	if snap.Certificate.NodeID != "node-abc-123" {
		t.Fatalf("expected node-abc-123, got %s", snap.Certificate.NodeID)
	}
	if snap.Certificate.Role != "client" {
		t.Fatalf("expected client, got %s", snap.Certificate.Role)
	}
	if snap.Certificate.Platform != "linux" {
		t.Fatalf("expected linux, got %s", snap.Certificate.Platform)
	}
	if snap.Certificate.Status != "VALID" {
		t.Fatalf("expected VALID, got %s", snap.Certificate.Status)
	}
	if snap.Certificate.SigFingerprint == "" {
		t.Fatal("signature fingerprint should not be empty")
	}
	if len(snap.Certificate.SigFingerprint) != 16 {
		t.Fatalf("fingerprint should be 16 hex chars, got %d: %s", len(snap.Certificate.SigFingerprint), snap.Certificate.SigFingerprint)
	}

	// Test expired certificate highlighting
	t.Run("expired_cert_highlighted", func(t *testing.T) {
		expiredCert := &cert.MembershipCertificate{
			NodeID:    "node-expired",
			PublicKey: ed25519.PublicKey(make([]byte, 32)),
			Role:     "relay",
			Platform: "darwin",
			NotBefore: now.Add(-365 * 24 * time.Hour),
			NotAfter:  now.Add(-1 * 24 * time.Hour), // Expired yesterday
			AdminSig: []byte("expired-sig"),
		}

		expAdapter := newTestAdapter(nil, expiredCert, nil)
		expSnap := expAdapter.TakeSnapshot()

		if expSnap.Certificate.Status != "EXPIRED" {
			t.Fatalf("expected EXPIRED, got %s", expSnap.Certificate.Status)
		}
	})

	// Test expiring-soon highlighting
	t.Run("expiring_soon_highlighted", func(t *testing.T) {
		expiringSoonCert := &cert.MembershipCertificate{
			NodeID:    "node-expiring",
			PublicKey: ed25519.PublicKey(make([]byte, 32)),
			Role:     "exit",
			Platform: "windows",
			NotBefore: now.Add(-30 * 24 * time.Hour),
			NotAfter:  now.Add(3 * 24 * time.Hour), // 3 days — within 7-day warning
			AdminSig: []byte("expiring-sig"),
		}

		expAdapter := newTestAdapter(nil, expiringSoonCert, nil)
		expSnap := expAdapter.TakeSnapshot()

		if expSnap.Certificate.Status != "EXPIRING_SOON" {
			t.Fatalf("expected EXPIRING_SOON, got %s", expSnap.Certificate.Status)
		}
	})

	// Test unavailable certificate
	t.Run("no_cert_available", func(t *testing.T) {
		noAdapter := newTestAdapter(nil, nil, nil)
		noSnap := noAdapter.TakeSnapshot()

		if noSnap.Certificate.Available {
			t.Fatal("certificate should be unavailable when nil")
		}
	})
}

// ============================================================
// Test 6: Metrics display boundedness
// ============================================================

func TestAdminPanel_MetricsDisplayBounded(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)
	snap := adapter.TakeSnapshot()

	// Metrics snapshot must not contain per-peer identifiers
	if snap.Metrics.ActivePeerCount < 0 {
		t.Fatal("active peer count must be non-negative")
	}

	// Labels should be present (aggregate names only)
	if len(snap.Metrics.Labels) == 0 {
		t.Fatal("metrics labels should be present")
	}

	// Verify no topology-revealing labels
	for _, label := range snap.Metrics.Labels {
		if strings.Contains(label, "peer_id") || strings.Contains(label, "endpoint") || strings.Contains(label, "address") {
			t.Fatalf("metrics label reveals topology: %s", label)
		}
	}

	// Verify snapshot time is set
	if snap.Metrics.SnapshotTime.IsZero() {
		t.Fatal("metrics snapshot time must be set")
	}
}

// ============================================================
// Test 7: Audit log immutability
// ============================================================

func TestAdminPanel_AuditLogImmutable(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)

	// Add some entries
	adapter.AddAuditEntry("BOOTSTRAP", "client bootstrapped successfully")
	adapter.AddAuditEntry("SESSION", "session established")
	adapter.AddAuditEntry("GOSSIP", "gossip message sent")

	snap := adapter.TakeSnapshot()

	// Verify entries are present
	if snap.AuditLog.Total != 3 {
		t.Fatalf("expected 3 audit entries, got %d", snap.AuditLog.Total)
	}

	// Verify entries are in order
	if snap.AuditLog.Entries[0].Category != "BOOTSTRAP" {
		t.Fatalf("expected first entry BOOTSTRAP, got %s", snap.AuditLog.Entries[0].Category)
	}

	// Verify returned slice is a COPY (mutation doesn't affect internal state)
	snap.AuditLog.Entries[0].Message = "TAMPERED"

	snap2 := adapter.TakeSnapshot()
	if snap2.AuditLog.Entries[0].Message == "TAMPERED" {
		t.Fatal("audit log snapshot must be a copy — mutation leaked to internal state")
	}
	if snap2.AuditLog.Entries[0].Message != "client bootstrapped successfully" {
		t.Fatalf("original message corrupted: %s", snap2.AuditLog.Entries[0].Message)
	}

	// Verify no deletion path exists (append-only)
	// The adapter type has no DeleteAuditEntry, ClearAuditLog, or similar method.
	// This is enforced at compile time by the type definition.
	if snap2.AuditLog.Total < 3 {
		t.Fatal("audit log should never shrink")
	}
}

// ============================================================
// Test 8: Deterministic output for same input
// ============================================================

func TestAdminPanel_DeterministicOutput(t *testing.T) {
	now := time.Date(2026, 1, 28, 12, 0, 0, 0, time.UTC)

	snap := SystemSnapshot{
		TakenAt: now,
		Certificate: CertSnapshot{
			NodeID:         "node-deterministic",
			Role:           "client",
			Platform:       "linux",
			NotBefore:      now.Add(-24 * time.Hour),
			NotAfter:       now.Add(30 * 24 * time.Hour),
			Status:         "VALID",
			SigFingerprint: "abcdef0123456789",
			Available:      true,
		},
		Runtime: RuntimeSnapshot{
			State:            "CONNECTED",
			ActiveSessions:   1,
			EventCount:       5,
			LastEventMessage: "connected to seed",
			LastEventTime:    now.Add(-1 * time.Minute),
		},
		Metrics: MetricsSnapshot{
			ActivePeerCount: 1,
			SnapshotTime:    now,
			Labels:          []string{"active_sessions", "gossip_inflight", "runtime_state"},
		},
		AuditLog: AuditLogSnapshot{
			Entries: []AuditEntry{
				{Timestamp: now.Add(-5 * time.Minute), Category: "BOOTSTRAP", Message: "started"},
			},
			Total: 1,
		},
		Profile: ProfileSnapshot{
			ProfileID:   "default_normal",
			Version:     1,
			Description: "Default normal profile",
			Type:        "NORMAL",
			Gossip:      GossipParamDisplay{Fanout: 3, IntervalMS: 5000, MaxMessageSize: 512},
			Session:     SessionParamDisplay{MaxSessions: 3, CheckIntervalMS: 10000},
			Recovery:    RecoveryParamDisplay{MinPeers: 3, MaxAttempts: 10, BackoffBaseMS: 5000},
			IssuedAt:    now.Add(-1 * time.Hour),
			Available:   true,
		},
		Health: HealthSnapshot{
			SessionStatus:       "ACTIVE",
			RecoveryStatus:      "IDLE",
			CertificateStatus:   "VALID",
			MetricsServerStatus: "RUNNING",
			OverallHealth:       "HEALTHY",
		},
	}

	// Render twice with identical input
	html1 := Render(snap)
	html2 := Render(snap)

	// Output must be identical (deterministic)
	if html1 != html2 {
		t.Fatal("render output is not deterministic — same input produced different output")
	}

	// Verify key content is present
	if !strings.Contains(html1, "node-deterministic") {
		t.Fatal("rendered HTML missing node ID")
	}
	if !strings.Contains(html1, "CONNECTED") {
		t.Fatal("rendered HTML missing runtime state")
	}
	if !strings.Contains(html1, "default_normal") {
		t.Fatal("rendered HTML missing profile ID")
	}
	if !strings.Contains(html1, "Read Only") {
		t.Fatal("rendered HTML missing read-only badge")
	}
	if !strings.Contains(html1, "localhost only") {
		t.Fatal("rendered HTML missing local-only badge")
	}

	// Verify no JavaScript in output (offline-capable, no client-side attack surface)
	if strings.Contains(html1, "<script") {
		t.Fatal("rendered HTML contains JavaScript — violates offline-capable constraint")
	}
	if strings.Contains(html1, "WebSocket") {
		t.Fatal("rendered HTML references WebSocket — violates no real-time streaming constraint")
	}
}

// ============================================================
// Integration: Full panel render with live adapter
// ============================================================

func TestAdminPanel_FullRenderIntegration(t *testing.T) {
	now := time.Now()
	c := &cert.MembershipCertificate{
		NodeID:    "integration-node",
		PublicKey: ed25519.PublicKey(make([]byte, 32)),
		Role:     "client",
		Platform: "darwin",
		NotBefore: now.Add(-1 * time.Hour),
		NotAfter:  now.Add(14 * 24 * time.Hour),
		AdminSig: []byte("integration-test-sig"),
	}

	profile := runtime.CreateDefaultProfile()
	adapter := newTestAdapter(nil, c, profile)

	adapter.AddAuditEntry("ADMIN", "panel integration test started")

	snap := adapter.TakeSnapshot()
	html := Render(snap)

	// Verify structure
	if !strings.Contains(html, "<!DOCTYPE html>") {
		t.Fatal("missing HTML doctype")
	}
	if !strings.Contains(html, "integration-node") {
		t.Fatal("missing node ID in render")
	}
	if !strings.Contains(html, "panel integration test started") {
		t.Fatal("missing audit entry in render")
	}
	if !strings.Contains(html, "default_normal") {
		t.Fatal("missing profile ID in render")
	}

	// Verify XSS prevention (HTML escaping)
	maliciousSnap := snap
	maliciousSnap.Certificate.NodeID = `<script>alert('xss')</script>`
	maliciousHtml := Render(maliciousSnap)
	if strings.Contains(maliciousHtml, "<script>alert") {
		t.Fatal("XSS not prevented — script tag rendered unescaped")
	}
	if !strings.Contains(maliciousHtml, "&lt;script&gt;") {
		t.Fatal("script tag was not HTML-escaped")
	}
}

// ============================================================
// Test: Health snapshot derivation
// ============================================================

func TestAdminPanel_HealthSnapshotDerivation(t *testing.T) {
	now := time.Now()

	t.Run("healthy_system", func(t *testing.T) {
		validCert := &cert.MembershipCertificate{
			NodeID:    "healthy-node",
			PublicKey: ed25519.PublicKey(make([]byte, 32)),
			Role:     "client",
			Platform: "linux",
			NotBefore: now.Add(-1 * time.Hour),
			NotAfter:  now.Add(30 * 24 * time.Hour),
			AdminSig: []byte("sig"),
		}
		adapter := newTestAdapter(nil, validCert, nil)
		snap := adapter.TakeSnapshot()

		if snap.Health.CertificateStatus != "VALID" {
			t.Fatalf("expected VALID, got %s", snap.Health.CertificateStatus)
		}
		if snap.Health.OverallHealth != "HEALTHY" {
			t.Fatalf("expected HEALTHY, got %s", snap.Health.OverallHealth)
		}
	})

	t.Run("expired_cert_degrades_health", func(t *testing.T) {
		expCert := &cert.MembershipCertificate{
			NodeID:    "expired-node",
			PublicKey: ed25519.PublicKey(make([]byte, 32)),
			Role:     "client",
			Platform: "linux",
			NotBefore: now.Add(-365 * 24 * time.Hour),
			NotAfter:  now.Add(-1 * time.Hour),
			AdminSig: []byte("sig"),
		}
		adapter := newTestAdapter(nil, expCert, nil)
		snap := adapter.TakeSnapshot()

		if snap.Health.CertificateStatus != "EXPIRED" {
			t.Fatalf("expected EXPIRED, got %s", snap.Health.CertificateStatus)
		}
		if snap.Health.OverallHealth != "CRITICAL" {
			t.Fatalf("expected CRITICAL health for expired cert, got %s", snap.Health.OverallHealth)
		}
	})
}

// ============================================================
// Test: Panel refuses duplicate start
// ============================================================

func TestAdminPanel_RefusesDuplicateStart(t *testing.T) {
	adapter := newTestAdapter(nil, nil, nil)
	panel := NewAdminPanel(adapter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go panel.Start(ctx)
	time.Sleep(200 * time.Millisecond)

	// Try to start again
	err := panel.Start(ctx)
	if err == nil {
		t.Fatal("should reject duplicate start")
	}
	if err != ErrPanelAlreadyRunning {
		t.Fatalf("expected ErrPanelAlreadyRunning, got: %v", err)
	}

	panel.Stop()
}

// ============================================================
// Helper: Test adapter construction
// ============================================================

func newTestAdapter(
	rt *runtime.ClientRuntime,
	c *cert.MembershipCertificate,
	p *runtime.BehaviorProfile,
) *ReadOnlyAdapter {
	return NewReadOnlyAdapter(rt, c, p)
}

// ============================================================
// Mocks for loopback listener testing
// ============================================================

type mockConn struct {
	remoteAddr string
	closed     bool
}

func (m *mockConn) Read(b []byte) (n int, err error)         { return 0, io.EOF }
func (m *mockConn) Write(b []byte) (n int, err error)        { return len(b), nil }
func (m *mockConn) Close() error                             { m.closed = true; return nil }
func (m *mockConn) LocalAddr() net.Addr                      { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080} }
func (m *mockConn) RemoteAddr() net.Addr                     { return mockAddr(m.remoteAddr) }
func (m *mockConn) SetDeadline(t time.Time) error            { return nil }
func (m *mockConn) SetReadDeadline(t time.Time) error        { return nil }
func (m *mockConn) SetWriteDeadline(t time.Time) error       { return nil }

type mockAddr string

func (a mockAddr) Network() string { return "tcp" }
func (a mockAddr) String() string  { return string(a) }

type mockListener struct {
	conns   []net.Conn
	idx     int
	closeCh chan struct{}
}

func (m *mockListener) Accept() (net.Conn, error) {
	if m.idx >= len(m.conns) {
		// Block briefly then return error (simulates no more connections)
		time.Sleep(50 * time.Millisecond)
		return nil, &simpleError{"accept: no more connections"}
	}
	c := m.conns[m.idx]
	m.idx++
	return c, nil
}

func (m *mockListener) Close() error { return nil }
func (m *mockListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}
}

type simpleError struct{ msg string }

func (e *simpleError) Error() string { return e.msg }
