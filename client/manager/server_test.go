package manager

import (
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/provider/do"
	"github.com/iRavenIO/MESHX/client/manager/setup"
	"github.com/iRavenIO/MESHX/client/manager/store"
	"github.com/iRavenIO/MESHX/client/manager/yubikey"
)

// --- session helpers ---

// authedReq creates an HTTP request and stamps it with a valid session cookie
// so that the request passes through the session gate.
func authedReq(t *testing.T, srv *Server, method, target string, body io.Reader) *http.Request {
	t.Helper()
	sess, err := srv.sessions.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	req := httptest.NewRequest(method, target, body)
	req.AddCookie(&http.Cookie{
		Name:  "meshx_session",
		Value: sess.Token,
	})
	return req
}

// markInitialized creates all setup marker files so the init gate passes.
// Safe to call on any data dir; calling it multiple times is idempotent.
func markInitialized(t *testing.T, dir string) {
	t.Helper()
	os.WriteFile(filepath.Join(dir, setup.AdminPubKeyFile), []byte("deadbeef00000000\n"), 0600)
	os.WriteFile(filepath.Join(dir, setup.SecureStoreFile), []byte("data"), 0600)
	os.WriteFile(filepath.Join(dir, setup.InstallVersionFile), []byte("1.0.0\n"), 0600)
	os.WriteFile(filepath.Join(dir, setup.StateFile), []byte(`{"initialized":true}`), 0600)
}

// --- helpers for Sprint 2 workflow tests ---

func newServerWithYubiKey(t *testing.T, approved bool) *Server {
	t.Helper()
	tmpDir := t.TempDir()

	pub, _, _ := ed25519.GenerateKey(nil)
	signer := &yubikey.StubTouchSigner{Approved: approved}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{
			Present:      true,
			SerialNumber: "TEST-WF-001",
			FirmwareVer:  "5.4.0",
			SigningKey:   yubikey.KeyStatePresent,
			PublicKey:    pub,
			Fingerprint:  "deadbeef",
			KeyAlgo:      "Ed25519",
			SlotName:     "9A",
		},
	}
	ykMgr := yubikey.NewManager(detector, signer)

	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer with YubiKey: %v", err)
	}
	markInitialized(t, tmpDir)
	return srv
}

func newServerAbsentYubiKey(t *testing.T) *Server {
	t.Helper()
	tmpDir := t.TempDir()

	signer := &yubikey.StubTouchSigner{Approved: true}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{Present: false},
	}
	ykMgr := yubikey.NewManager(detector, signer)

	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer with absent YubiKey: %v", err)
	}
	markInitialized(t, tmpDir)
	return srv
}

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
	markInitialized(t, tmpDir)

	initialAuditCount := srv.logger.EntryCount()

	req := authedReq(t, srv, http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("health status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Health Check") {
		t.Errorf("health body should contain 'Health Check' title")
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
	markInitialized(t, tmpDir)

	req := authedReq(t, srv, http.MethodGet, "/", nil)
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
	markInitialized(t, tmpDir)

	// Add a node first.
	srv.registry.AddNode(store.LegacyNode{
		Name:     "relay-01",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})

	countBefore := srv.registry.NodeCount()

	req := authedReq(t, srv, http.MethodGet, "/nodes", nil)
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
	markInitialized(t, tmpDir)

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
	markInitialized(t, tmpDir)

	req := authedReq(t, srv, http.MethodGet, "/audit", nil)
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

// --- Sprint 2: Workflow API route tests ---

// TestWorkflowRoutes_AlwaysRegistered verifies workflow routes
// are registered even without YubiKey manager (YubiKey no longer required).
func TestWorkflowRoutes_AlwaysRegistered(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Workflow routes should be registered (not 404)
	routes := []string{
		"/api/workflow/preview",
		"/api/workflow/apply",
	}
	for _, path := range routes {
		req := authedReq(t, srv, http.MethodPost, path, strings.NewReader(`{"artifact_type":"enrollment","node_name":"test","operator":"op"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		// Should get a response (200 or 400/403), not 404
		if w.Code == http.StatusNotFound {
			t.Errorf("POST %s = 404, routes should be registered", path)
		}
	}
}

// TestYubiKeyStatus_Present verifies status endpoint when device is connected.
func TestYubiKeyStatus_Present(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := authedReq(t, srv, http.MethodGet, "/api/yubikey/status", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("yubikey status = %d, want 200", w.Code)
	}

	var resp yubikeyStatusResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.Present {
		t.Error("expected present=true")
	}
	if resp.SerialNumber != "TEST-WF-001" {
		t.Errorf("serial = %q, want %q", resp.SerialNumber, "TEST-WF-001")
	}
	if resp.SigningKey != "active" {
		t.Errorf("signing key = %q, want %q", resp.SigningKey, "active")
	}
}

// TestYubiKeyStatus_Absent verifies status endpoint when device is missing.
func TestYubiKeyStatus_Absent(t *testing.T) {
	srv := newServerAbsentYubiKey(t)

	req := authedReq(t, srv, http.MethodGet, "/api/yubikey/status", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("yubikey status = %d, want 200", w.Code)
	}

	var resp yubikeyStatusResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.Present {
		t.Error("expected present=false for absent device")
	}
}

// TestWorkflowPreview_Success verifies preview endpoint returns warnings.
func TestWorkflowPreview_Success(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{"artifact_type":"revoke","node_name":"exit-01","payload":"test data"}`
	req := authedReq(t, srv, http.MethodPost, "/api/workflow/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("preview status = %d, want 200", w.Code)
	}

	var resp workflowPreviewResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.ArtifactType != "revoke" {
		t.Errorf("artifact type = %q, want %q", resp.ArtifactType, "revoke")
	}
	if resp.ReadyToApply {
		t.Error("preview should not set ready_to_apply")
	}
	if len(resp.Warnings) == 0 {
		t.Error("revoke preview should include irreversibility warning")
	}
}

// TestWorkflowPreview_InvalidType verifies preview rejects unknown types.
func TestWorkflowPreview_InvalidType(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{"artifact_type":"unknown","node_name":"node-01","payload":"data"}`
	req := authedReq(t, srv, http.MethodPost, "/api/workflow/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("preview invalid type = %d, want 400", w.Code)
	}
}

// TestWorkflowApply_Success verifies full apply with all gates.
func TestWorkflowApply_Success(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "enrollment artifact data",
		"operator": "operator-test",
		"acknowledgement": "I acknowledge",
		"pin": "123456"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("apply status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	var resp workflowApplyResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.OK {
		t.Error("expected ok=true")
	}
	if resp.Operator != "operator-test" {
		t.Errorf("operator = %q, want %q", resp.Operator, "operator-test")
	}
	if resp.SignedAt == "" {
		t.Error("signed_at should be set")
	}
}

// TestWorkflowApply_MissingOperator verifies error when operator is empty.
func TestWorkflowApply_MissingOperator(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "data",
		"operator": "",
		"acknowledgement": "I acknowledge"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// 400 for validation error OR 403 for workflow gate failure - both acceptable
	if w.Code != http.StatusBadRequest && w.Code != http.StatusForbidden {
		t.Errorf("apply no operator = %d, want 400 or 403", w.Code)
	}
	if !strings.Contains(w.Body.String(), "operator") {
		t.Errorf("expected operator error message, got: %s", w.Body.String())
	}
}

// TestWorkflowApply_NoYubiKey verifies workflow works without YubiKey (no longer required).
func TestWorkflowApply_NoYubiKey(t *testing.T) {
	srv := newServerAbsentYubiKey(t)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "data",
		"operator": "operator-bob",
		"acknowledgement": "I acknowledge"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// YubiKey is no longer required - workflow should succeed
	if w.Code != http.StatusOK {
		t.Errorf("apply without yubikey = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

// TestWorkflowApply_MethodNotAllowed verifies GET is rejected on apply endpoint.
func TestWorkflowApply_MethodNotAllowed(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := authedReq(t, srv, http.MethodGet, "/api/workflow/apply", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET apply = %d, want 405", w.Code)
	}
}

// TestWorkflowApply_InvalidJSON verifies malformed JSON is rejected.
func TestWorkflowApply_InvalidJSON(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := authedReq(t, srv, http.MethodPost, "/api/workflow/apply", strings.NewReader("not json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("invalid JSON = %d, want 400", w.Code)
	}
}

// --- Sprint 3: Activation route tests ---

// TestActivationPreflight_Success verifies preflight endpoint for a valid node.
func TestActivationPreflight_Success(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Add a node in artifact_created status.
	srv.registry.AddNode(store.LegacyNode{
		Name:     "relay-pf-01",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-pf-01", store.StatusArtifactCreated)

	body := `{"node_name":"relay-pf-01"}`
	req := authedReq(t, srv, http.MethodPost, "/api/activation/preflight", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("preflight status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	var resp activationPreflightResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.AllPassed {
		t.Errorf("expected all_passed=true, got items: %+v", resp.Items)
	}
	if resp.Status != "artifact_created" {
		t.Errorf("status = %q, want %q", resp.Status, "artifact_created")
	}
}

// TestActivationPreflight_MissingNode verifies preflight flags missing node.
func TestActivationPreflight_MissingNode(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	body := `{"node_name":"ghost-node"}`
	req := authedReq(t, srv, http.MethodPost, "/api/activation/preflight", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("preflight missing node = %d, want 200 (informational)", w.Code)
	}

	var resp activationPreflightResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if resp.AllPassed {
		t.Error("expected all_passed=false for missing node")
	}
}

// TestActivationApply_Success verifies full activation with all gates.
func TestActivationApply_Success(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Set up node in artifact_created status.
	srv.registry.AddNode(store.LegacyNode{
		Name:     "relay-act-01",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-act-01", store.StatusArtifactCreated)

	body := `{
		"node_name": "relay-act-01",
		"artifact_sig": "valid-signature-data",
		"operator": "operator-test",
		"acknowledgement": "I acknowledge"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/activation/activate", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("activate status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	var resp activationApplyResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.OK {
		t.Error("expected ok=true")
	}
	if resp.NewStatus != "activated" {
		t.Errorf("new status = %q, want %q", resp.NewStatus, "activated")
	}
	if resp.CliInstruction == "" {
		t.Error("CLI instruction should be provided")
	}

	// Verify registry updated.
	node, _ := srv.registry.GetNode("relay-act-01")
	if node.EnrollmentStatus != store.StatusActivated {
		t.Errorf("registry status = %q, want %q", node.EnrollmentStatus, store.StatusActivated)
	}
}

// TestActivationApply_MissingOperator verifies 403 for missing operator.
func TestActivationApply_MissingOperator(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	srv.registry.AddNode(store.LegacyNode{
		Name:     "relay-act-02",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-act-02", store.StatusArtifactCreated)

	body := `{
		"node_name": "relay-act-02",
		"artifact_sig": "sig",
		"operator": "",
		"acknowledgement": "I acknowledge"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/activation/activate", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("activate no operator = %d, want 403", w.Code)
	}
}

// TestActivationApply_NodeNotFound verifies 403 for nonexistent node.
func TestActivationApply_NodeNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	body := `{
		"node_name": "nonexistent",
		"artifact_sig": "sig",
		"operator": "operator-alice",
		"acknowledgement": "I acknowledge"
	}`
	req := authedReq(t, srv, http.MethodPost, "/api/activation/activate", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("activate missing node = %d, want 403", w.Code)
	}
}

// TestActivationApply_MethodNotAllowed verifies GET is rejected.
func TestActivationApply_MethodNotAllowed(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	req := authedReq(t, srv, http.MethodGet, "/api/activation/activate", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET activate = %d, want 405", w.Code)
	}
}

// --- Sprint 4: Metrics + Node CRUD route tests ---

// TestMetrics_PrometheusFormat verifies /metrics returns Prometheus text format.
func TestMetrics_PrometheusFormat(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	req := authedReq(t, srv, http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("metrics status = %d, want 200", w.Code)
	}

	body := w.Body.String()
	if !strings.Contains(body, "meshx_manager_uptime_seconds") {
		t.Error("metrics should contain uptime")
	}
	if !strings.Contains(body, "meshx_manager_nodes_total 0") {
		t.Error("metrics should show 0 nodes initially")
	}
	if !strings.Contains(body, "# HELP") {
		t.Error("metrics should contain HELP comments")
	}
}

// TestMetrics_MethodNotAllowed verifies POST is rejected.
func TestMetrics_MethodNotAllowed(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	req := authedReq(t, srv, http.MethodPost, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST metrics = %d, want 405", w.Code)
	}
}

// TestNodeAdd_Success verifies adding a node via API.
func TestNodeAdd_Success(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	body := `{"name":"api-relay-01","role":"relay","platform":"linux","region":"us"}`
	req := authedReq(t, srv, http.MethodPost, "/api/nodes/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("node add = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	var resp nodeAddResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.OK {
		t.Error("expected ok=true")
	}
	if resp.NodeName != "api-relay-01" {
		t.Errorf("node = %q, want %q", resp.NodeName, "api-relay-01")
	}
	if resp.Status != "not_enrolled" {
		t.Errorf("status = %q, want %q", resp.Status, "not_enrolled")
	}

	// Verify in registry.
	if srv.registry.NodeCount() != 1 {
		t.Errorf("registry count = %d, want 1", srv.registry.NodeCount())
	}
}

// TestNodeAdd_Duplicate verifies duplicate node returns conflict.
func TestNodeAdd_Duplicate(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Add first.
	body := `{"name":"dup-node","role":"relay","platform":"linux"}`
	req := authedReq(t, srv, http.MethodPost, "/api/nodes/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("first add = %d", w.Code)
	}

	// Add duplicate.
	req = authedReq(t, srv, http.MethodPost, "/api/nodes/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("duplicate add = %d, want 409", w.Code)
	}
}

// TestNodeAdd_MissingName verifies empty name is rejected.
func TestNodeAdd_MissingName(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	body := `{"name":"","role":"relay","platform":"linux"}`
	req := authedReq(t, srv, http.MethodPost, "/api/nodes/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("missing name = %d, want 400", w.Code)
	}
}

// TestNodeRemove_Success verifies removing a node via API.
func TestNodeRemove_Success(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Add then remove.
	srv.registry.AddNode(store.LegacyNode{
		Name:     "remove-me",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})

	body := `{"name":"remove-me"}`
	req := authedReq(t, srv, http.MethodPost, "/api/nodes/remove", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("node remove = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	var resp nodeAddResponse
	json.NewDecoder(w.Body).Decode(&resp)

	if !resp.OK {
		t.Error("expected ok=true")
	}
	if srv.registry.NodeCount() != 0 {
		t.Errorf("registry count = %d after remove, want 0", srv.registry.NodeCount())
	}
}

// TestNodeRemove_NotFound verifies removing nonexistent node returns 404.
func TestNodeRemove_NotFound(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	body := `{"name":"ghost-node"}`
	req := authedReq(t, srv, http.MethodPost, "/api/nodes/remove", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("remove missing node = %d, want 404", w.Code)
	}
}

// --- Provider API tests (Phase 13 Sprint 2) ---

func newServerWithMockDO(t *testing.T, doHandler http.Handler) *Server {
	t.Helper()
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)
	// Replace native store with fresh in-memory store for test isolation.
	memStore := do.NewInMemoryStore()
	srv.providerStore = do.NewTokenProvider(memStore)
	srv.providerDO = do.NewAdapter(srv.providerStore.GetToken, nil)

	mock := httptest.NewServer(doHandler)
	t.Cleanup(mock.Close)
	srv.providerDO.WithBaseURL(mock.URL)
	return srv
}

func TestProviderPage_Renders(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	req := authedReq(t, srv, http.MethodGet, "/provider", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /provider = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Cloud Provider") && !strings.Contains(body, "Provider Accounts") {
		t.Errorf("expected 'Cloud Provider' or 'Provider Accounts' in body")
	}
	if !strings.Contains(body, "No provider accounts configured") && !strings.Contains(body, "Not configured") {
		t.Errorf("expected 'No provider accounts configured' or 'Not configured' when no token set")
	}
}

func TestProviderStatus_NoToken(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	req := authedReq(t, srv, http.MethodGet, "/api/provider/status", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/provider/status = %d", w.Code)
	}
	var resp providerStatusResponse
	json.NewDecoder(w.Result().Body).Decode(&resp)
	if resp.TokenConfigured {
		t.Error("expected token_configured=false when no token set")
	}
}

func TestProviderTokenSet_And_Status(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write([]byte(`{"regions":[],"sizes":[],"images":[]}`))
	})
	srv := newServerWithMockDO(t, handler)

	body := `{"token":"do_api_test_token_9876"}`
	req := authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provider/token/set = %d, body: %s", w.Code, w.Body.String())
	}

	var setResp map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&setResp)
	if setResp["ok"] != true {
		t.Errorf("expected ok=true, got %v", setResp)
	}
	if hint, ok := setResp["token_hint"].(string); !ok || hint != "****9876" {
		t.Errorf("expected token_hint=****9876, got %q", setResp["token_hint"])
	}

	req2 := authedReq(t, srv, http.MethodGet, "/api/provider/status", nil)
	w2 := httptest.NewRecorder()
	srv.mux.ServeHTTP(w2, req2)

	var statusResp providerStatusResponse
	json.NewDecoder(w2.Result().Body).Decode(&statusResp)
	if !statusResp.TokenConfigured {
		t.Error("expected token_configured=true after set")
	}
	if statusResp.TokenHint != "****9876" {
		t.Errorf("expected token_hint=****9876, got %q", statusResp.TokenHint)
	}
}

func TestProviderTokenClear(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	setBody := `{"token":"do_api_clear_test_abcd"}`
	req := authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(setBody))
	srv.mux.ServeHTTP(httptest.NewRecorder(), req)

	req2 := authedReq(t, srv, http.MethodPost, "/api/provider/token/clear", strings.NewReader("{}"))
	w2 := httptest.NewRecorder()
	srv.mux.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("POST /api/provider/token/clear = %d", w2.Code)
	}

	req3 := authedReq(t, srv, http.MethodGet, "/api/provider/status", nil)
	w3 := httptest.NewRecorder()
	srv.mux.ServeHTTP(w3, req3)

	var resp providerStatusResponse
	json.NewDecoder(w3.Result().Body).Decode(&resp)
	if resp.TokenConfigured {
		t.Error("expected token_configured=false after clear")
	}
}

func TestProviderRegions_NoToken(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	req := authedReq(t, srv, http.MethodGet, "/api/provider/regions", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusPreconditionFailed {
		t.Errorf("GET /api/provider/regions without token = %d, want 412", w.Code)
	}
}

func TestProviderRegions_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/regions" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"regions": []map[string]interface{}{
					{"slug": "fra1", "name": "Frankfurt 1", "available": true},
				},
			})
			return
		}
		http.NotFound(w, r)
	})
	srv := newServerWithMockDO(t, handler)

	setBody := `{"token":"do_api_regions_test_1234"}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(setBody)))

	req := authedReq(t, srv, http.MethodGet, "/api/provider/regions", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/provider/regions = %d, body: %s", w.Code, w.Body.String())
	}

	var regions []map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&regions)
	if len(regions) != 1 || regions[0]["slug"] != "fra1" {
		t.Errorf("unexpected regions: %v", regions)
	}
}

func TestProviderSizes_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sizes" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"sizes": []map[string]interface{}{
					{"slug": "s-2vcpu-4gb", "memory": float64(4096), "vcpus": 2, "disk": 50, "available": true, "price_monthly": 24.0},
				},
			})
			return
		}
		http.NotFound(w, r)
	})
	srv := newServerWithMockDO(t, handler)

	setBody := `{"token":"do_api_sizes_test_5678"}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(setBody)))

	req := authedReq(t, srv, http.MethodGet, "/api/provider/sizes", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/provider/sizes = %d, body: %s", w.Code, w.Body.String())
	}

	var sizes []map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&sizes)
	if len(sizes) != 1 {
		t.Errorf("expected 1 size, got %d", len(sizes))
	}
}

func TestProviderImages_Success(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/images" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"images": []map[string]interface{}{
					{"id": 100, "name": "Ubuntu 22.04", "distribution": "Ubuntu", "min_disk_gb": 20, "type": "distribution", "status": "available"},
				},
			})
			return
		}
		http.NotFound(w, r)
	})
	srv := newServerWithMockDO(t, handler)

	setBody := `{"token":"do_api_images_test_abcd"}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(setBody)))

	req := authedReq(t, srv, http.MethodGet, "/api/provider/images", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/provider/images = %d, body: %s", w.Code, w.Body.String())
	}

	var images []map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&images)
	if len(images) != 1 || images[0]["name"] != "Ubuntu 22.04" {
		t.Errorf("unexpected images: %v", images)
	}
}

func TestProviderTokenSet_MethodNotAllowed(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	req := authedReq(t, srv, http.MethodGet, "/api/provider/token/set", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/provider/token/set = %d, want 405", w.Code)
	}
}

// TestMetrics_ReflectsNodeCount verifies metrics update after node add.
func TestMetrics_ReflectsNodeCount(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	srv.registry.AddNode(store.LegacyNode{
		Name:     "metric-node",
		Role:     store.LegacyRoleRelay,
		Platform: "linux",
	})

	req := authedReq(t, srv, http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if !strings.Contains(w.Body.String(), "meshx_manager_nodes_total 1") {
		t.Errorf("metrics should show 1 node, got: %s", w.Body.String())
	}
}

// --- Provision template tests (Phase 13 Sprint 3) ---

func TestProvisionTemplates_List_Empty(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	req := authedReq(t, srv, http.MethodGet, "/api/provision/templates", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/provision/templates = %d", w.Code)
	}
}

func TestProvisionTemplateAdd_And_List(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	body := `{"name":"relay-fra","role":"relay","region":"fra1","size_slug":"s-2vcpu-4gb","image_id":100}`
	req := authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provision/templates/add = %d, body: %s", w.Code, w.Body.String())
	}

	var addResp map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&addResp)
	if addResp["ok"] != true {
		t.Errorf("expected ok=true, got %v", addResp)
	}

	// List should now contain the template.
	listReq := authedReq(t, srv, http.MethodGet, "/api/provision/templates", nil)
	listW := httptest.NewRecorder()
	srv.mux.ServeHTTP(listW, listReq)

	var templates []map[string]interface{}
	json.NewDecoder(listW.Result().Body).Decode(&templates)
	if len(templates) != 1 {
		t.Errorf("expected 1 template, got %d", len(templates))
	}
	if templates[0]["name"] != "relay-fra" {
		t.Errorf("unexpected template name: %v", templates[0]["name"])
	}
}

func TestProvisionTemplateAdd_InvalidRole(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	body := `{"name":"bad","role":"worker","region":"fra1","size_slug":"s-1vcpu-1gb","image_id":1}`
	req := authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid role, got %d", w.Code)
	}
}

func TestProvisionTemplateRemove(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	// Add then remove.
	addBody := `{"name":"to-remove","role":"exit","region":"nyc1","size_slug":"s-1vcpu-1gb","image_id":50}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	removeBody := `{"name":"to-remove"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/templates/remove", strings.NewReader(removeBody)))

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provision/templates/remove = %d, body: %s", w.Code, w.Body.String())
	}
}

func TestProvisionTemplateRemove_Missing(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	body := `{"name":"ghost"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/templates/remove", strings.NewReader(body)))

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing template, got %d", w.Code)
	}
}

func TestProvisionPreview_Success(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	// Add template first.
	addBody := `{"name":"exit-fra","role":"exit","region":"fra1","size_slug":"s-4vcpu-8gb","image_id":200}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	// Preview.
	previewBody := `{"template_name":"exit-fra","node_name":"meshx-exit-01","operator":"alice"}`
	req := authedReq(t, srv, http.MethodPost, "/api/provision/preview", strings.NewReader(previewBody))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provision/preview = %d, body: %s", w.Code, w.Body.String())
	}

	var preview map[string]interface{}
	json.NewDecoder(w.Result().Body).Decode(&preview)
	if preview["template_name"] != "exit-fra" {
		t.Errorf("unexpected template_name: %v", preview["template_name"])
	}
	if preview["node_name"] != "meshx-exit-01" {
		t.Errorf("unexpected node_name: %v", preview["node_name"])
	}
	ud, ok := preview["user_data"].(string)
	if !ok || !strings.Contains(ud, "#cloud-config") {
		t.Errorf("expected cloud-init userdata in preview")
	}
	if preview["ready_to_apply"] != true {
		t.Errorf("expected ready_to_apply=true")
	}
}

func TestProvisionPreview_TemplateNotFound(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	body := `{"template_name":"nonexistent","node_name":"node1"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/preview", strings.NewReader(body)))

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing template, got %d", w.Code)
	}
}

func TestProvisionPreview_MissingNodeName(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	addBody := `{"name":"relay-test","role":"relay","region":"nyc1","size_slug":"s-1vcpu-1gb","image_id":10}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	body := `{"template_name":"relay-test"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/preview", strings.NewReader(body)))

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing node_name, got %d", w.Code)
	}
}

func TestProvisionUserdata_Success(t *testing.T) {
	srv := newServerWithMockDO(t, http.NotFoundHandler())

	addBody := `{"name":"relay-ud","role":"relay","region":"fra1","size_slug":"s-2vcpu-4gb","image_id":100}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	body := `{"template_name":"relay-ud","node_name":"ud-node-01"}`
	req := authedReq(t, srv, http.MethodPost, "/api/provision/userdata", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provision/userdata = %d, body: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "#cloud-config") {
		t.Error("expected cloud-config in userdata response")
	}
	if !strings.Contains(w.Body.String(), "ud-node-01") {
		t.Error("expected node name in userdata")
	}
	if !strings.Contains(w.Body.String(), "role: relay") {
		t.Error("expected role in userdata")
	}
	// Verify no auto-activation.
	if strings.Contains(w.Body.String(), "status: activated") {
		t.Error("userdata must not auto-activate")
	}
}

// --- Provision Apply tests (Phase 13 Sprint 4) ---

func newServerWithFullMockDO(t *testing.T) *Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/droplets" && r.Method == "POST":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"droplet": map[string]interface{}{
					"id":        123,
					"name":      "test-apply-node",
					"status":    "new",
					"region":    map[string]interface{}{"slug": "fra1", "name": "Frankfurt 1"},
					"size":      map[string]interface{}{"slug": "s-2vcpu-4gb"},
					"size_slug": "s-2vcpu-4gb",
					"image":     map[string]interface{}{"id": 100},
					"tags":      []string{"meshx-managed", "relay"},
					"networks": map[string]interface{}{
						"v4": []map[string]interface{}{
							{"ip_address": "164.90.5.5", "type": "public"},
						},
					},
				},
			})
		case r.URL.Path == "/firewalls" && r.Method == "POST":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"firewall": map[string]interface{}{
					"id":   "fw-apply-001",
					"name": "meshx-test-apply-node",
				},
			})
		case r.URL.Path == "/firewalls/fw-apply-001/droplets" && r.Method == "POST":
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	})
	srv := newServerWithMockDO(t, handler)
	// Pre-set a token so provision/apply can call the DO adapter.
	setBody := `{"token":"do_api_apply_test_1234"}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provider/token/set", strings.NewReader(setBody)))
	return srv
}

func TestProvisionApply_Success(t *testing.T) {
	srv := newServerWithFullMockDO(t)

	// Add template.
	addBody := `{"name":"relay-fra","role":"relay","region":"fra1","size_slug":"s-2vcpu-4gb","image_id":100}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	// Apply with all gates.
	applyBody := `{"template_name":"relay-fra","node_name":"test-apply-node","operator":"alice","acknowledgement":"I acknowledge"}`
	req := authedReq(t, srv, http.MethodPost, "/api/provision/apply", strings.NewReader(applyBody))
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/provision/apply = %d, body: %s", w.Code, w.Body.String())
	}

	var resp provisionApplyResponse
	json.NewDecoder(w.Result().Body).Decode(&resp)
	if !resp.OK {
		t.Error("expected ok=true")
	}
	if resp.DropletID != 123 {
		t.Errorf("got DropletID %d, want 123", resp.DropletID)
	}
	if resp.IPAddress != "164.90.5.5" {
		t.Errorf("got IP %q, want 164.90.5.5", resp.IPAddress)
	}
	if resp.FirewallID != "fw-apply-001" {
		t.Errorf("got FirewallID %q, want fw-apply-001", resp.FirewallID)
	}
}

func TestProvisionApply_NoOperator(t *testing.T) {
	srv := newServerWithFullMockDO(t)

	addBody := `{"name":"relay-test","role":"relay","region":"fra1","size_slug":"s-1vcpu-1gb","image_id":1}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	body := `{"template_name":"relay-test","node_name":"node-1","acknowledgement":"I acknowledge"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/apply", strings.NewReader(body)))

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 without operator, got %d", w.Code)
	}
}

func TestProvisionApply_TemplateNotFound(t *testing.T) {
	srv := newServerWithFullMockDO(t)

	body := `{"template_name":"ghost","node_name":"node-1","operator":"dave","acknowledgement":"I acknowledge"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/apply", strings.NewReader(body)))

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing template, got %d", w.Code)
	}
}

func TestProvisionApply_MissingNodeName(t *testing.T) {
	srv := newServerWithFullMockDO(t)

	addBody := `{"name":"relay-noname","role":"relay","region":"fra1","size_slug":"s-1vcpu-1gb","image_id":1}`
	srv.mux.ServeHTTP(httptest.NewRecorder(), authedReq(t, srv, http.MethodPost, "/api/provision/templates/add", strings.NewReader(addBody)))

	body := `{"template_name":"relay-noname","operator":"eve","acknowledgement":"I acknowledge"}`
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodPost, "/api/provision/apply", strings.NewReader(body)))

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing node_name, got %d", w.Code)
	}
}

func TestProvisionApply_MethodNotAllowed(t *testing.T) {
	srv := newServerWithFullMockDO(t)

	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, authedReq(t, srv, http.MethodGet, "/api/provision/apply", nil))

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 for GET, got %d", w.Code)
	}
}

// --- Login Gate tests (YubiKey session authentication) ---

// newServerForLogin creates a server with a controllable YubiKey stub for login tests.
func newServerForLogin(t *testing.T, ykPresent bool, ykApproved bool) *Server {
	t.Helper()
	tmpDir := t.TempDir()

	pub, _, _ := ed25519.GenerateKey(nil)
	signer := &yubikey.StubTouchSigner{Approved: ykApproved}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{
			Present:      ykPresent,
			SerialNumber: "TEST-LOGIN-001",
			FirmwareVer:  "5.4.0",
			SigningKey:   yubikey.KeyStatePresent,
			PublicKey:    pub,
			Fingerprint:  "deadbeef",
			KeyAlgo:      "Ed25519",
			SlotName:     "9A",
		},
	}
	ykMgr := yubikey.NewManager(detector, signer)

	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer for login: %v", err)
	}
	return srv
}

// TestLoginGate_UnauthenticatedDashboardBlocked verifies that unauthenticated
// requests to dashboard pages receive the login screen, not content.
func TestLoginGate_UnauthenticatedDashboardBlocked(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	paths := []string{"/", "/nodes", "/audit", "/provider"}
	for _, path := range paths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("GET %s without session = %d, want 200 (login page)", path, w.Code)
		}
		body := w.Body.String()
		// Fresh install shows setup-required; initialized shows YubiKey auth required.
		// Both contain "operator panel" as the common login-screen marker.
		if !strings.Contains(body, "operator panel") {
			t.Errorf("GET %s should show login/setup-required page, got: %.200s", path, body)
		}
		// Must NOT contain any dashboard content.
		if strings.Contains(body, "Quick Links") {
			t.Errorf("GET %s leaked dashboard content without auth", path)
		}
		if strings.Contains(body, "Node Registry") && path == "/" {
			t.Errorf("GET %s leaked node registry without auth", path)
		}
	}
}

// TestLoginGate_UnauthenticatedAPIBlocked verifies that unauthenticated
// API requests receive 401 JSON, not login HTML.
func TestLoginGate_UnauthenticatedAPIBlocked(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	paths := []string{
		"/api/nodes/add",
		"/api/provider/status",
		"/api/provision/templates",
	}
	for _, path := range paths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without session = %d, want 401", path, w.Code)
		}
		if !strings.Contains(w.Body.String(), "authentication required") {
			t.Errorf("GET %s should return auth error JSON, got: %s", path, w.Body.String())
		}
	}
}

// TestLoginGate_HealthJSONExempt verifies that /health?format=json is accessible
// without a session (used by liveness probes).
func TestLoginGate_HealthJSONExempt(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	req := httptest.NewRequest(http.MethodGet, "/health?format=json", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("GET /health?format=json without session = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Errorf("expected JSON health response, got: %s", w.Body.String())
	}
}

// TestLoginGate_HealthHTMLGated verifies that /health (HTML) requires session.
func TestLoginGate_HealthHTMLGated(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("GET /health without session = %d, want 200 (login page)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Secure authentication") {
		t.Errorf("GET /health should show login page without session")
	}
}

// TestLoginGate_SuccessfulUnlock verifies the full unlock flow:
// POST /login → session cookie → dashboard access.
func TestLoginGate_SuccessfulUnlock(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// POST /login with operator name creates session.
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("operator=testadmin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should redirect to /.
	if w.Code != http.StatusSeeOther {
		t.Fatalf("POST /login = %d, want 303; body: %s", w.Code, w.Body.String())
	}

	// Extract session cookie from response.
	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "meshx_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("POST /login did not set meshx_session cookie")
	}
	if sessionCookie.HttpOnly != true {
		t.Error("session cookie must be HttpOnly")
	}
	if sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Error("session cookie must be SameSite=Strict")
	}

	// Use the session cookie to access dashboard.
	dashReq := httptest.NewRequest(http.MethodGet, "/", nil)
	dashReq.AddCookie(sessionCookie)
	dashW := httptest.NewRecorder()
	srv.mux.ServeHTTP(dashW, dashReq)

	if dashW.Code != http.StatusOK {
		t.Errorf("GET / with valid session = %d, want 200", dashW.Code)
	}
	if !strings.Contains(dashW.Body.String(), "MESHX Manager") {
		t.Error("dashboard should be accessible with valid session")
	}

	// Verify audit log contains LOGIN_SUCCESS.
	entries := srv.logger.ReadAll()
	found := false
	for _, e := range entries {
		if e.Action == "LOGIN_SUCCESS" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected LOGIN_SUCCESS audit entry")
	}
}

// TestLoginGate_SessionExpiryRelocks verifies that an expired session
// causes the panel to re-lock.
func TestLoginGate_SessionExpiryRelocks(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// Create a session manually and set it to be already expired.
	sess, err := srv.sessions.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Invalidate it immediately (simulates expiry).
	srv.sessions.Invalidate(sess.Token)

	// Try to access dashboard with the invalidated token.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "meshx_session", Value: sess.Token})
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should show login page again.
	if !strings.Contains(w.Body.String(), "Secure authentication") {
		t.Error("expired session should re-lock panel")
	}

	// Verify SESSION_EXPIRED audit entry.
	entries := srv.logger.ReadAll()
	found := false
	for _, e := range entries {
		if e.Action == "SESSION_EXPIRED" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected SESSION_EXPIRED audit entry for invalidated token")
	}
}

// TestLoginGate_EmptyOperatorRejected verifies that empty operator name
// keeps the panel locked.
func TestLoginGate_EmptyOperatorRejected(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// POST with empty operator should fail.
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("operator="))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should NOT redirect — should show login page with error.
	if w.Code == http.StatusSeeOther {
		t.Error("empty operator should not grant session")
	}
	body := w.Body.String()
	if !strings.Contains(body, "Operator name is required") {
		t.Errorf("expected 'Operator name is required' message, got: %.200s", body)
	}

	// No session cookie should be set.
	for _, c := range w.Result().Cookies() {
		if c.Name == "meshx_session" && c.Value != "" {
			t.Error("session cookie must not be set on auth failure")
		}
	}
}

// TestLoginGate_OperatorLoginSuccess verifies that valid operator name
// grants session without any YubiKey.
func TestLoginGate_OperatorLoginSuccess(t *testing.T) {
	srv := newServerForLogin(t, false, true) // No YubiKey needed
	markInitialized(t, srv.config.DataDir)

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("operator=admin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should redirect on success.
	if w.Code != http.StatusSeeOther {
		t.Errorf("valid operator should grant session, got status %d", w.Code)
	}

	// Session cookie should be set.
	found := false
	for _, c := range w.Result().Cookies() {
		if c.Name == "meshx_session" && c.Value != "" {
			found = true
			break
		}
	}
	if !found {
		t.Error("session cookie should be set on successful login")
	}
}

// TestLoginGate_RateLimitEnforced verifies that excessive login attempts
// are rate-limited.
func TestLoginGate_RateLimitEnforced(t *testing.T) {
	srv := newServerForLogin(t, false, true) // YubiKey absent to force failures
	markInitialized(t, srv.config.DataDir)

	// Exhaust the rate limit (5 attempts).
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)
	}

	// Next attempt should be rate-limited.
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	body := w.Body.String()
	if !strings.Contains(body, "Too many attempts") {
		t.Errorf("expected rate limit message after 5 failures, got: %.200s", body)
	}

	// Verify no session cookie on rate-limited response.
	for _, c := range w.Result().Cookies() {
		if c.Name == "meshx_session" && c.Value != "" {
			t.Error("session cookie must not be set when rate-limited")
		}
	}
}

// TestLoginGate_LogoutClearsCookie verifies that POST /logout invalidates
// the session and clears the cookie.
func TestLoginGate_LogoutClearsCookie(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// First, unlock with operator name.
	loginReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("operator=testadmin"))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginW := httptest.NewRecorder()
	srv.mux.ServeHTTP(loginW, loginReq)

	var sessionCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == "meshx_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("expected session cookie after login")
	}

	// Now logout.
	logoutReq := httptest.NewRequest(http.MethodPost, "/logout", nil)
	logoutReq.AddCookie(sessionCookie)
	logoutW := httptest.NewRecorder()
	srv.mux.ServeHTTP(logoutW, logoutReq)

	if logoutW.Code != http.StatusSeeOther {
		t.Errorf("POST /logout = %d, want 303", logoutW.Code)
	}

	// Cookie should be cleared (MaxAge < 0).
	cleared := false
	for _, c := range logoutW.Result().Cookies() {
		if c.Name == "meshx_session" && c.MaxAge < 0 {
			cleared = true
			break
		}
	}
	if !cleared {
		t.Error("logout should clear session cookie")
	}

	// The old token should no longer work.
	dashReq := httptest.NewRequest(http.MethodGet, "/", nil)
	dashReq.AddCookie(sessionCookie)
	dashW := httptest.NewRecorder()
	srv.mux.ServeHTTP(dashW, dashReq)

	if strings.Contains(dashW.Body.String(), "MESHX Manager — Local Operator Panel") {
		t.Error("invalidated session should not grant access")
	}

	// Verify LOGOUT audit entry.
	entries := srv.logger.ReadAll()
	found := false
	for _, e := range entries {
		if e.Action == "LOGOUT" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected LOGOUT audit entry")
	}
}

// TestLoginGate_AuditNoSecrets verifies that audit entries for login events
// contain no raw nonce, signature bytes, or key material.
func TestLoginGate_AuditNoSecrets(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// Perform a successful login.
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	entries := srv.logger.ReadAll()
	for _, e := range entries {
		// No entry should contain hex-encoded byte sequences that look like
		// nonces or signatures (32+ hex chars in a row).
		if len(e.Detail) > 64 {
			// Rough heuristic: real detail messages are short descriptions.
			t.Errorf("audit detail suspiciously long (%d chars), may contain secrets: %.100s", len(e.Detail), e.Detail)
		}
		if e.Error != "" && len(e.Error) > 64 {
			t.Errorf("audit error suspiciously long (%d chars), may contain secrets: %.100s", len(e.Error), e.Error)
		}
	}
}

// TestLoginGate_GetLoginPageRendered verifies GET /login shows the lock screen.
func TestLoginGate_GetLoginPageRendered(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("GET /login = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Unlock Panel") {
		t.Error("GET /login should show Unlock Panel button")
	}
	if !strings.Contains(body, "MESHX Manager") {
		t.Error("GET /login should show panel title")
	}
}

// TestLoginGate_NoYubiKeyManager keeps panel locked when server has no YubiKey manager.
func TestLoginGate_NoYubiKeyManager(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}) // No YubiKey manager
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	markInitialized(t, tmpDir)

	// Should work with operator name, no YubiKey needed.
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("operator=admin"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should grant session.
	if w.Code != http.StatusSeeOther {
		t.Errorf("operator login should succeed without YubiKey, got status %d", w.Code)
	}
}

// --- Setup / Init Gate tests ---

// TestInitGate_FreshInstall_RedirectsToSetup verifies that an authenticated
// request to a dashboard route on a fresh install redirects to /setup.
func TestInitGate_FreshInstall_RedirectsToSetup(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	req := authedReq(t, srv, http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusSeeOther {
		t.Errorf("GET / on fresh install = %d, want 303 redirect to /setup", w.Code)
	}
	if w.Header().Get("Location") != "/setup" {
		t.Errorf("redirect location = %q, want /setup", w.Header().Get("Location"))
	}
}

// TestInitGate_FreshInstall_APIBlocked verifies that API routes return 403
// when setup has not completed.
func TestInitGate_FreshInstall_APIBlocked(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	apiPaths := []string{
		"/api/provider/status",
		"/api/nodes/add",
		"/api/activation/preflight",
	}
	for _, path := range apiPaths {
		req := authedReq(t, srv, http.MethodPost, path, nil)
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s on fresh install = %d, want 403", path, w.Code)
		}
		if !strings.Contains(w.Body.String(), "setup required") {
			t.Errorf("POST %s body should mention setup required, got: %.100s", path, w.Body.String())
		}
	}
}

// TestSetupPage_Renders verifies GET /setup shows the wizard page.
func TestSetupPage_Renders(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	req := authedReq(t, srv, http.MethodGet, "/setup", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /setup = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Initial Setup") {
		t.Error("setup page should contain 'Initial Setup'")
	}
	if !strings.Contains(body, "Step 1 of") {
		t.Errorf("setup page should show step progress (Step 1 of N), got: %.200s", body)
	}
}

// TestSetupPage_AlreadyInitialized shows completion state when already set up.
func TestSetupPage_AlreadyInitialized(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	req := authedReq(t, srv, http.MethodGet, "/setup", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /setup after init = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Setup Complete") {
		t.Error("setup page should show 'Setup Complete' when already initialized")
	}
}

// TestSetupFlow_StepMismatch rejects out-of-order step advances.
func TestSetupFlow_StepMismatch(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	req := authedReq(t, srv, http.MethodPost, "/setup", strings.NewReader("step=2"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("POST /setup step=2 (mismatch) = %d, want 409", w.Code)
	}
}

// TestSetupFlow_NoPubKeyRejectsStep1 rejects step 1→2 when YubiKey is absent.
func TestSetupFlow_NoPubKeyRejectsStep1(t *testing.T) {
	tmpDir := t.TempDir()
	signer := &yubikey.StubTouchSigner{Approved: true}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{Present: false},
	}
	ykMgr := yubikey.NewManager(detector, signer)
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	// Do NOT call markInitialized — we need uninitialized state.

	// Step 0 → 1.
	req := authedReq(t, srv, http.MethodPost, "/setup", strings.NewReader("step=0"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("step 0→1 = %d, want 303", w.Code)
	}

	// Step 1 → 2 (should fail — YubiKey not present).
	req = authedReq(t, srv, http.MethodPost, "/setup", strings.NewReader("step=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("step 1→2 without key = %d, want 503", w.Code)
	}
}

// TestSetupFlow_FullWizard completes all setup steps with a mock YubiKey.
func TestSetupFlow_FullWizard(t *testing.T) {
	tmpDir := t.TempDir()
	pub, _, _ := ed25519.GenerateKey(nil)
	signer := &yubikey.StubTouchSigner{Approved: true}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{
			Present:   true,
			PublicKey: pub,
			SigningKey: yubikey.KeyStatePresent,
			KeyAlgo:   "Ed25519",
			SlotName:  "9A",
		},
	}
	ykMgr := yubikey.NewManager(detector, signer)
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	// Do NOT call markInitialized — we're testing the setup flow itself.

	steps := []string{"0", "1", "2", "3"}
	for _, step := range steps {
		req := authedReq(t, srv, http.MethodPost, "/setup", strings.NewReader("step="+step))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("step %s: POST /setup = %d, want 303 redirect", step, w.Code)
		}
	}

	// After full setup, the detector should report initialized.
	if !srv.detector.AdminInitialized() {
		t.Error("detector should report initialized after full wizard")
	}

	// Now / should work (init gate passes).
	req := authedReq(t, srv, http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("GET / after setup = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "MESHX Manager") {
		t.Error("dashboard should render after setup")
	}
}

// TestInitGate_HealthExempt verifies /health?format=json works without auth or init.
func TestInitGate_HealthExempt(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	// No auth, no markInitialized — health JSON should still work.

	req := httptest.NewRequest(http.MethodGet, "/health?format=json", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("/health?format=json = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status"`) {
		t.Error("/health?format=json should return JSON with status field")
	}
}

// TestSetupGate_FreshInstallOpen verifies /setup is accessible without session
// on a fresh install, but requires session once initialized.
func TestSetupGate_FreshInstallOpen(t *testing.T) {
	srv := newServerForLogin(t, true, true)

	// On fresh install (not initialized), /setup is open without session.
	req := httptest.NewRequest(http.MethodGet, "/setup", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("GET /setup on fresh install without session = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Initial Setup") {
		t.Error("/setup on fresh install should show setup page without session")
	}

	// Once initialized, /setup requires session to view completion state.
	markInitialized(t, srv.config.DataDir)

	req = httptest.NewRequest(http.MethodGet, "/setup", nil)
	w = httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	// Should get login page (session gate), not setup completion page.
	if strings.Contains(w.Body.String(), "Setup Complete") {
		t.Error("/setup without session after init should not show completion page")
	}
}

// TestLoginGate_FreshInstall_SetupRequired verifies that login on a fresh install
// shows "Initial admin setup required" messaging, not the normal lock screen.
func TestLoginGate_FreshInstall_SetupRequired(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	// Do NOT markInitialized — fresh install state.

	// GET / without session on fresh install should show setup-required message.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	body := w.Body.String()
	if !strings.Contains(body, "Initial admin setup required") {
		t.Errorf("fresh install login page should mention 'Initial admin setup required', got: %.200s", body)
	}

	// POST /login on fresh install should reject with setup-required message.
	req = httptest.NewRequest(http.MethodPost, "/login", nil)
	w = httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	body = w.Body.String()
	if !strings.Contains(body, "Initial admin setup required") {
		t.Errorf("POST /login on fresh install should mention setup required, got: %.200s", body)
	}
}

// TestLoginGate_Initialized_ShowsSecureAuth verifies that the normal lock screen
// message appears once the system is initialized.
func TestLoginGate_Initialized_ShowsSecureAuth(t *testing.T) {
	srv := newServerForLogin(t, true, true)
	markInitialized(t, srv.config.DataDir)

	// GET / without session on initialized system should show secure auth message.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	body := w.Body.String()
	if !strings.Contains(body, "Secure authentication") {
		t.Errorf("initialized login page should mention 'Secure authentication', got: %.200s", body)
	}
	if strings.Contains(body, "Initial admin setup required") {
		t.Error("initialized login page should not mention setup required")
	}
}

