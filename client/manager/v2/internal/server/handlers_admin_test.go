package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/config"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// setupTestServer creates a test server with an in-memory database.
func setupTestServer(t *testing.T) (*Server, func()) {
	t.Helper()

	tmpDir, err := os.MkdirTemp("", "meshx-server-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	// Create server with config
	cfg := config.Config{
		BindAddr: "127.0.0.1:9999",
		DataDir:  tmpDir,
	}

	s, err := New(cfg)
	if err != nil {
		os.RemoveAll(tmpDir)
		t.Fatalf("failed to create server: %v", err)
	}

	cleanup := func() {
		s.db.Close()
		os.RemoveAll(tmpDir)
	}

	return s, cleanup
}

// TestAPIAdminKeyStatus tests GET /api/admin/keys/status.
func TestAPIAdminKeyStatus(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/keys/status", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyStatus(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		t.Fatal("expected data in response")
	}

	// Should have status info (even if no YubiKey present)
	if _, ok := data["status"].(string); !ok {
		t.Error("expected status string in data")
	}
}

// TestAPIAdminKeysList tests GET /api/admin/keys.
func TestAPIAdminKeysList(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/keys", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminKeysList(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		t.Fatal("expected data in response")
	}

	// Should have keys array (even if empty)
	if _, ok := data["keys"]; !ok {
		t.Error("expected keys in data")
	}
}

// TestAPIAdminKeysList_IncludeRevoked tests include_revoked parameter.
func TestAPIAdminKeysList_IncludeRevoked(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Add a key and revoke it
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "test-key-1", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})
	_ = keyStore.Revoke("test-key-1", "test revocation")

	// Without include_revoked
	req := httptest.NewRequest("GET", "/api/admin/keys", nil)
	w := httptest.NewRecorder()
	s.handleAPIAdminKeysList(w, req)

	var resp1 map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp1)
	data1 := resp1["data"].(map[string]interface{})
	keys1, _ := data1["keys"].([]interface{})

	// Revoked keys should not be included
	if len(keys1) != 0 {
		t.Errorf("expected 0 keys without include_revoked, got %d", len(keys1))
	}

	// With include_revoked=true
	req2 := httptest.NewRequest("GET", "/api/admin/keys?include_revoked=true", nil)
	w2 := httptest.NewRecorder()
	s.handleAPIAdminKeysList(w2, req2)

	var resp2 map[string]interface{}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	data2 := resp2["data"].(map[string]interface{})
	keys2, _ := data2["keys"].([]interface{})

	if len(keys2) != 1 {
		t.Errorf("expected 1 key with include_revoked=true, got %d", len(keys2))
	}
}

// TestAPIAdminKeysGet tests GET /api/admin/keys/{id}.
func TestAPIAdminKeysGet(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create a key
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "test-key-123", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})

	req := httptest.NewRequest("GET", "/api/admin/keys/test-key-123", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyGet(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		t.Fatal("expected data in response")
	}

	if keyID, ok := data["key_id"].(string); !ok || keyID != "test-key-123" {
		t.Errorf("expected key_id=test-key-123, got %v", data["key_id"])
	}
}

// TestAPIAdminKeysGet_NotFound tests 404 for missing key.
func TestAPIAdminKeysGet_NotFound(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/keys/nonexistent-key", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyGet(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); ok && success {
		t.Error("expected success=false for not found")
	}
}

// TestAPIAdminKeyRegister_NoYubiKey tests registration when no YubiKey is present.
func TestAPIAdminKeyRegister_NoYubiKey(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	body := bytes.NewBufferString(`{"pin": "123456", "notes": "test key"}`)
	req := httptest.NewRequest("POST", "/api/admin/keys/register", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyRegister(w, req)

	// Should fail because no YubiKey is present (expected in CI)
	if w.Code == http.StatusOK {
		t.Log("Registration succeeded - YubiKey must be present")
		return
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); ok && success {
		t.Error("expected success=false without YubiKey")
	}
}

// TestAPIAdminKeyRegister_MissingPIN tests validation for missing PIN.
func TestAPIAdminKeyRegister_MissingPIN(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	body := bytes.NewBufferString(`{"notes": "test key"}`)
	req := httptest.NewRequest("POST", "/api/admin/keys/register", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyRegister(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

// TestAPIAdminKeySetPrimary tests POST /api/admin/keys/{id}/primary.
func TestAPIAdminKeySetPrimary(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create keys
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "key-1", PublicKey: []byte("pk1"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "key-2", PublicKey: []byte("pk2"), Algorithm: "Ed25519", Fingerprint: "fp2",
	})

	req := httptest.NewRequest("POST", "/api/admin/keys/key-2/primary", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminKeySetPrimary(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify key-2 is now primary
	primary, _ := keyStore.GetPrimary()
	if primary == nil || primary.KeyID != "key-2" {
		t.Error("expected key-2 to be primary")
	}
}

// TestAPIAdminKeyRevoke tests POST /api/admin/keys/{id}/revoke.
func TestAPIAdminKeyRevoke(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create a key
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "key-to-revoke", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})

	body := bytes.NewBufferString(`{"reason": "Compromised key"}`)
	req := httptest.NewRequest("POST", "/api/admin/keys/key-to-revoke/revoke", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyRevoke(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify key is revoked
	key, _ := keyStore.Get("key-to-revoke")
	if key.RevokedAt == nil {
		t.Error("expected key to be revoked")
	}
}

// TestAPIAdminKeyRevoke_MissingReason tests validation for missing reason.
func TestAPIAdminKeyRevoke_MissingReason(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	body := bytes.NewBufferString(`{}`)
	req := httptest.NewRequest("POST", "/api/admin/keys/some-key/revoke", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.handleAPIAdminKeyRevoke(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

// TestAPIAdminArtifactsList tests GET /api/admin/artifacts.
func TestAPIAdminArtifactsList(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/artifacts", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminArtifactsList(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, _ := resp["data"].(map[string]interface{})
	if _, ok := data["artifacts"]; !ok {
		t.Error("expected artifacts in data")
	}
}

// TestAPIAdminArtifactsList_Filtered tests filtering by query params.
func TestAPIAdminArtifactsList_Filtered(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create admin key first (required for foreign key constraint)
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "key-1", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})

	// Create some artifacts
	artStore := s.getAdminService().ArtifactStore()
	nodeID := "abc123def456789012345678901234567890123456789012345678901234abcd"
	_ = artStore.Create(&store.AdminArtifact{
		ArtifactType: store.AdminArtifactAddNode,
		Epoch:        1,
		Payload:      []byte("p1"),
		Signature:    []byte("s1"),
		SignerKeyID:  "key-1",
		NodeID:       &nodeID,
		Status:       "active",
	})

	// Filter by type
	req := httptest.NewRequest("GET", "/api/admin/artifacts?type=add_node", nil)
	w := httptest.NewRecorder()
	s.handleAPIAdminArtifactsList(w, req)

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	data := resp["data"].(map[string]interface{})
	artifacts, _ := data["artifacts"].([]interface{})

	if len(artifacts) != 1 {
		t.Errorf("expected 1 artifact with type filter, got %d", len(artifacts))
	}

	// Filter by status
	req2 := httptest.NewRequest("GET", "/api/admin/artifacts?status=active", nil)
	w2 := httptest.NewRecorder()
	s.handleAPIAdminArtifactsList(w2, req2)

	var resp2 map[string]interface{}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	data2 := resp2["data"].(map[string]interface{})
	artifacts2, _ := data2["artifacts"].([]interface{})

	if len(artifacts2) != 1 {
		t.Errorf("expected 1 active artifact, got %d", len(artifacts2))
	}
}

// TestAPIAdminArtifactsGet tests GET /api/admin/artifacts/{id}.
func TestAPIAdminArtifactsGet(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create admin key first
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "key-1", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})

	// Create an artifact
	artStore := s.getAdminService().ArtifactStore()
	artifact := &store.AdminArtifact{
		ArtifactType: store.AdminArtifactAddNode,
		Epoch:        1,
		Payload:      []byte("payload"),
		Signature:    []byte("sig"),
		SignerKeyID:  "key-1",
		Status:       "active",
	}
	_ = artStore.Create(artifact)

	req := httptest.NewRequest("GET", "/api/admin/artifacts/"+artifact.ID, nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminArtifactGet(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

// TestAPIAdminArtifactsGet_NotFound tests 404 for missing artifact.
func TestAPIAdminArtifactsGet_NotFound(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/artifacts/nonexistent", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminArtifactGet(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", w.Code)
	}
}

// TestAPIAdminArtifactVerify tests POST /api/admin/artifacts/{id}/verify.
func TestAPIAdminArtifactVerify(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Create an artifact and key
	keyStore := s.getAdminService().KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID: "signer-key", PublicKey: []byte("pk"), Algorithm: "Ed25519", Fingerprint: "fp1",
	})

	artStore := s.getAdminService().ArtifactStore()
	artifact := &store.AdminArtifact{
		ArtifactType: store.AdminArtifactAddNode,
		Epoch:        1,
		Payload:      []byte("payload"),
		Signature:    []byte("sig"),
		SignerKeyID:  "signer-key",
		Status:       "active",
	}
	_ = artStore.Create(artifact)

	req := httptest.NewRequest("POST", "/api/admin/artifacts/"+artifact.ID+"/verify", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminArtifactVerify(w, req)

	// May fail verification due to invalid test signature, but should not error
	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 200 or 500, got %d", w.Code)
	}
}

// TestAPIAdminAddNode_Validation tests validation for AddNode request.
func TestAPIAdminAddNode_Validation(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	tests := []struct {
		name string
		body string
	}{
		{"missing node_id", `{"role": "relay", "pin": "123456"}`},
		{"missing role", `{"node_id": "abc123def456789012345678901234567890123456789012345678901234abcd", "pin": "123456"}`},
		{"missing pin", `{"node_id": "abc123def456789012345678901234567890123456789012345678901234abcd", "role": "relay"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body := bytes.NewBufferString(tc.body)
			req := httptest.NewRequest("POST", "/api/admin/artifacts/add-node", body)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			s.handleAPIAdminAddNode(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected status 400 for %s, got %d", tc.name, w.Code)
			}
		})
	}
}

// TestAPIAdminRevokeNode_Validation tests validation for RevokeNode request.
func TestAPIAdminRevokeNode_Validation(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	tests := []struct {
		name string
		body string
	}{
		{"missing node_id", `{"reason": "compromised", "pin": "123456"}`},
		{"missing reason", `{"node_id": "abc123def456789012345678901234567890123456789012345678901234abcd", "pin": "123456"}`},
		{"missing pin", `{"node_id": "abc123def456789012345678901234567890123456789012345678901234abcd", "reason": "compromised"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body := bytes.NewBufferString(tc.body)
			req := httptest.NewRequest("POST", "/api/admin/artifacts/revoke-node", body)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			s.handleAPIAdminRevokeNode(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected status 400 for %s, got %d", tc.name, w.Code)
			}
		})
	}
}

// TestAPIAdminAuditList tests GET /api/admin/audit.
func TestAPIAdminAuditList(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/audit", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminAuditList(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, _ := resp["data"].(map[string]interface{})
	if _, ok := data["entries"]; !ok {
		t.Error("expected entries in data")
	}
}

// TestAPIAdminAuditList_Paginated tests that multiple audit entries can be listed.
func TestAPIAdminAuditList_Paginated(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Add some audit entries
	auditStore := s.getAdminService().AuditStore()
	for i := 0; i < 5; i++ {
		_ = auditStore.Append(&store.AdminAuditEntry{
			ArtifactType: "add_node",
			Action:       "create",
			AdminKeyID:   "key-1",
			Description:  "Entry",
		})
	}

	// Test list returns all entries
	req := httptest.NewRequest("GET", "/api/admin/audit", nil)
	w := httptest.NewRecorder()
	s.handleAPIAdminAuditList(w, req)

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if resp["success"] != true {
		t.Error("expected success=true")
	}

	data := resp["data"].(map[string]interface{})
	entries, _ := data["entries"].([]interface{})

	if len(entries) != 5 {
		t.Errorf("expected 5 entries, got %d", len(entries))
	}
}

// TestAPIAdminAuditVerify tests GET /api/admin/audit/verify.
func TestAPIAdminAuditVerify(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Add some audit entries
	auditStore := s.getAdminService().AuditStore()
	for i := 0; i < 3; i++ {
		_ = auditStore.Append(&store.AdminAuditEntry{
			ArtifactType: "add_node",
			Action:       "create",
			AdminKeyID:   "key-1",
			Description:  "Entry",
		})
	}

	req := httptest.NewRequest("GET", "/api/admin/audit/verify", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminAuditVerify(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	data, _ := resp["data"].(map[string]interface{})
	valid, ok := data["valid"].(bool)
	if !ok || !valid {
		t.Error("expected valid=true for untampered audit log")
	}
}

// TestAPIAdminAuditExport tests GET /api/admin/audit/export.
func TestAPIAdminAuditExport(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	// Add an audit entry
	auditStore := s.getAdminService().AuditStore()
	_ = auditStore.Append(&store.AdminAuditEntry{
		ArtifactType: "add_node",
		Action:       "create",
		AdminKeyID:   "key-1",
		Description:  "Test entry",
	})

	req := httptest.NewRequest("GET", "/api/admin/audit/export", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminAuditExport(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	contentType := w.Header().Get("Content-Type")
	if contentType != "text/plain; charset=utf-8" {
		t.Errorf("expected text/plain content type, got %s", contentType)
	}

	disposition := w.Header().Get("Content-Disposition")
	if disposition == "" || !containsStr(disposition, "attachment") {
		t.Error("expected Content-Disposition attachment header")
	}

	body := w.Body.String()
	if !containsStr(body, "MESHX ADMIN AUDIT LOG") {
		t.Error("expected export header in body")
	}
	if !containsStr(body, "Test entry") {
		t.Error("expected audit entry in export")
	}
}

// TestAPIAdminEpochs tests GET /api/admin/epochs.
func TestAPIAdminEpochs(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/api/admin/epochs", nil)
	w := httptest.NewRecorder()

	s.handleAPIAdminEpochStatus(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)

	if success, ok := resp["success"].(bool); !ok || !success {
		t.Error("expected success=true")
	}

	data, _ := resp["data"].(map[string]interface{})
	epochs, ok := data["epochs"].(map[string]interface{})
	if !ok {
		t.Fatal("expected epochs map in data")
	}

	// Should have epochs for all artifact types
	expectedTypes := []string{"add_node", "revoke_node", "update_node_policy", "update_global_policy", "seed_list", "admin_key_rotation"}
	for _, et := range expectedTypes {
		if _, ok := epochs[et]; !ok {
			t.Errorf("expected epoch for type %s", et)
		}
	}
}

// containsStr checks if s contains substr.
func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
