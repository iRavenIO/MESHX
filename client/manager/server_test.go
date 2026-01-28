package manager

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/client/manager/store"
	"github.com/iRavenIO/MESHX/client/manager/yubikey"
)

// --- helpers for Sprint 2 workflow tests ---

func newServerWithYubiKey(t *testing.T, approved bool) *Server {
	t.Helper()
	tmpDir := t.TempDir()

	signer := &yubikey.StubTouchSigner{Approved: approved}
	detector := &yubikey.StubDeviceDetector{
		Info: &yubikey.DeviceInfo{
			Present:      true,
			SerialNumber: "TEST-WF-001",
			FirmwareVer:  "5.4.0",
			SigningKey:   yubikey.KeyStatePresent,
			PublicKey:    make([]byte, 32),
			Fingerprint:  "deadbeef",
		},
	}
	ykMgr := yubikey.NewManager(detector, signer)

	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir}, ykMgr)
	if err != nil {
		t.Fatalf("NewServer with YubiKey: %v", err)
	}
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

// --- Sprint 2: Workflow API route tests ---

// TestWorkflowRoutes_NotRegisteredWithoutYubiKey verifies workflow routes
// are absent when no YubiKey manager is provided.
func TestWorkflowRoutes_NotRegisteredWithoutYubiKey(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	routes := []string{
		"/api/workflow/preview",
		"/api/workflow/apply",
		"/api/yubikey/status",
	}
	for _, path := range routes {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		w := httptest.NewRecorder()
		srv.mux.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d without YubiKey manager, want 404", path, w.Code)
		}
	}
}

// TestYubiKeyStatus_Present verifies status endpoint when device is connected.
func TestYubiKeyStatus_Present(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := httptest.NewRequest(http.MethodGet, "/api/yubikey/status", nil)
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

	req := httptest.NewRequest(http.MethodGet, "/api/yubikey/status", nil)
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
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/preview", strings.NewReader(body))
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
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/preview", strings.NewReader(body))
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
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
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

// TestWorkflowApply_MissingOperator verifies 403 when operator is empty.
func TestWorkflowApply_MissingOperator(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "data",
		"operator": "",
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("apply no operator = %d, want 403", w.Code)
	}
	if !strings.Contains(w.Body.String(), "operator identity required") {
		t.Errorf("expected operator error message, got: %s", w.Body.String())
	}
}

// TestWorkflowApply_MissingAck verifies 403 when acknowledgement is missing.
func TestWorkflowApply_MissingAck(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "data",
		"operator": "operator-alice",
		"acknowledgement": ""
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("apply no ack = %d, want 403", w.Code)
	}
	if !strings.Contains(w.Body.String(), "I acknowledge") {
		t.Errorf("expected ack error message, got: %s", w.Body.String())
	}
}

// TestWorkflowApply_NoYubiKey verifies 403 when hardware is absent.
func TestWorkflowApply_NoYubiKey(t *testing.T) {
	srv := newServerAbsentYubiKey(t)

	body := `{
		"artifact_type": "enrollment",
		"node_name": "relay-01",
		"payload": "data",
		"operator": "operator-bob",
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/workflow/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("apply no yubikey = %d, want 403", w.Code)
	}
}

// TestWorkflowApply_MethodNotAllowed verifies GET is rejected on apply endpoint.
func TestWorkflowApply_MethodNotAllowed(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := httptest.NewRequest(http.MethodGet, "/api/workflow/apply", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET apply = %d, want 405", w.Code)
	}
}

// TestWorkflowApply_InvalidJSON verifies malformed JSON is rejected.
func TestWorkflowApply_InvalidJSON(t *testing.T) {
	srv := newServerWithYubiKey(t, true)

	req := httptest.NewRequest(http.MethodPost, "/api/workflow/apply", strings.NewReader("not json"))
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

	// Add a node in artifact_created status.
	srv.registry.AddNode(store.Node{
		Name:     "relay-pf-01",
		Role:     store.RoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-pf-01", store.StatusArtifactCreated)

	body := `{"node_name":"relay-pf-01"}`
	req := httptest.NewRequest(http.MethodPost, "/api/activation/preflight", strings.NewReader(body))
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

	body := `{"node_name":"ghost-node"}`
	req := httptest.NewRequest(http.MethodPost, "/api/activation/preflight", strings.NewReader(body))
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

	// Set up node in artifact_created status.
	srv.registry.AddNode(store.Node{
		Name:     "relay-act-01",
		Role:     store.RoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-act-01", store.StatusArtifactCreated)

	body := `{
		"node_name": "relay-act-01",
		"artifact_sig": "valid-signature-data",
		"operator": "operator-test",
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/activation/activate", strings.NewReader(body))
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

	srv.registry.AddNode(store.Node{
		Name:     "relay-act-02",
		Role:     store.RoleRelay,
		Platform: "linux",
	})
	srv.registry.UpdateStatus("relay-act-02", store.StatusArtifactCreated)

	body := `{
		"node_name": "relay-act-02",
		"artifact_sig": "sig",
		"operator": "",
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/activation/activate", strings.NewReader(body))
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

	body := `{
		"node_name": "nonexistent",
		"artifact_sig": "sig",
		"operator": "operator-alice",
		"acknowledgement": "I acknowledge"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/activation/activate", strings.NewReader(body))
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

	req := httptest.NewRequest(http.MethodGet, "/api/activation/activate", nil)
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

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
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

	req := httptest.NewRequest(http.MethodPost, "/metrics", nil)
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

	body := `{"name":"api-relay-01","role":"relay","platform":"linux","region":"us"}`
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/add", strings.NewReader(body))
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

	// Add first.
	body := `{"name":"dup-node","role":"relay","platform":"linux"}`
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/add", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("first add = %d", w.Code)
	}

	// Add duplicate.
	req = httptest.NewRequest(http.MethodPost, "/api/nodes/add", strings.NewReader(body))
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

	body := `{"name":"","role":"relay","platform":"linux"}`
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/add", strings.NewReader(body))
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

	// Add then remove.
	srv.registry.AddNode(store.Node{
		Name:     "remove-me",
		Role:     store.RoleRelay,
		Platform: "linux",
	})

	body := `{"name":"remove-me"}`
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/remove", strings.NewReader(body))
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

	body := `{"name":"ghost-node"}`
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/remove", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("remove missing node = %d, want 404", w.Code)
	}
}

// TestMetrics_ReflectsNodeCount verifies metrics update after node add.
func TestMetrics_ReflectsNodeCount(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(Config{BindAddr: "127.0.0.1:0", DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Add a node.
	srv.registry.AddNode(store.Node{
		Name:     "metric-node",
		Role:     store.RoleRelay,
		Platform: "linux",
	})

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if !strings.Contains(w.Body.String(), "meshx_manager_nodes_total 1") {
		t.Errorf("metrics should show 1 node, got: %s", w.Body.String())
	}
}

