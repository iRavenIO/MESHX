package manager

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/store"
)

// TestLoopbackOnly_ValidateAddress verifies that non-loopback addresses are rejected.
func TestLoopbackOnly_ValidateAddress(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		wantErr bool
	}{
		{"loopback_ipv4", "127.0.0.1:9090", false},
		{"loopback_high_port", "127.0.0.1:8443", false},
		{"all_interfaces", "0.0.0.0:9090", true},
		{"public_ip", "10.0.0.1:9090", true},
		{"external_ip", "192.168.1.1:9090", true},
		{"ipv6_all", "[::]:9090", true},
		{"invalid_format", "not-an-address", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLoopback(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateLoopback(%q) error = %v, wantErr %v", tt.addr, err, tt.wantErr)
			}
		})
	}
}

// TestLoopbackOnly_ServerCreation verifies the server refuses non-loopback bind.
func TestLoopbackOnly_ServerCreation(t *testing.T) {
	tmpDir := t.TempDir()

	// Should succeed with loopback.
	_, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer with loopback failed: %v", err)
	}

	// Should fail with 0.0.0.0.
	_, err = NewServer(Config{BindAddr: "0.0.0.0:9090", DataDir: tmpDir})
	if err == nil {
		t.Fatal("NewServer with 0.0.0.0 should fail")
	}
	if !strings.Contains(err.Error(), "not loopback") {
		t.Errorf("expected 'not loopback' error, got: %v", err)
	}
}

// TestNoMutation_HealthEndpoint verifies health endpoint does not modify state.
func TestNoMutation_HealthEndpoint(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	initialAuditCount := srv.logger.EntryCount()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("health status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "OK") {
		t.Errorf("health body = %q, want 'OK'", w.Body.String())
	}

	// Health check must not create audit entries (read-only).
	if srv.logger.EntryCount() != initialAuditCount {
		t.Error("health check should not produce audit entries")
	}

	// Registry must not be modified.
	if srv.registry.NodeCount() != 0 {
		t.Error("health check should not modify registry")
	}
}

// TestNoMutation_IndexPage verifies dashboard render does not modify state.
func TestNoMutation_IndexPage(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("index status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "MESHX Manager") {
		t.Error("index page should contain 'MESHX Manager'")
	}
	if !strings.Contains(w.Body.String(), "127.0.0.1") {
		t.Error("index page should mention loopback binding")
	}

	// No state mutation.
	if srv.registry.NodeCount() != 0 {
		t.Error("index should not modify registry")
	}
}

// TestNoMutation_NodesPage verifies node listing does not modify state.
func TestNoMutation_NodesPage(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Add a node first.
	srv.registry.AddNode(store.Node{
		Name:     "relay-01",
		Role:     store.RoleRelay,
		Platform: "linux",
	})

	countBefore := srv.registry.NodeCount()

	req := httptest.NewRequest(http.MethodGet, "/nodes", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("nodes status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "relay-01") {
		t.Error("nodes page should list registered node")
	}

	// Listing must not modify registry.
	if srv.registry.NodeCount() != countBefore {
		t.Error("listing nodes should not modify registry")
	}
}

// TestNoAutoActivation verifies the manager has no activation endpoints.
func TestNoAutoActivation(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// These endpoints must NOT exist.
	forbidden := []string{
		"/activate",
		"/auto-activate",
		"/propagate",
		"/push",
		"/deploy",
	}

	for _, path := range forbidden {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("POST %s returned %d, expected 404 (must not exist)", path, w.Code)
		}
	}
}

// TestHTTPTimeouts verifies that server has strict timeout configuration.
func TestHTTPTimeouts(t *testing.T) {
	// Verify timeout constants are within safe ranges.
	if ReadTimeout > 10*time.Second {
		t.Errorf("ReadTimeout = %v, should be <= 10s", ReadTimeout)
	}
	if WriteTimeout > 30*time.Second {
		t.Errorf("WriteTimeout = %v, should be <= 30s", WriteTimeout)
	}
	if IdleTimeout > 60*time.Second {
		t.Errorf("IdleTimeout = %v, should be <= 60s", IdleTimeout)
	}
}

// TestAuditLogPage verifies the audit log page renders correctly.
func TestAuditLogPage(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/audit", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("audit status = %d, want 200", w.Code)
	}
	body, _ := io.ReadAll(w.Body)
	if !strings.Contains(string(body), "Audit Log") {
		t.Error("audit page should contain title")
	}
}

