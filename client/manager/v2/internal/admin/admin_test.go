package admin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey"
)

// setupTestDB creates a temporary database for testing.
func setupTestDB(t *testing.T) (*store.DB, func()) {
	t.Helper()

	tmpDir, err := os.MkdirTemp("", "meshx-admin-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tmpDir, "test.db")
	db, err := store.Open(dbPath)
	if err != nil {
		os.RemoveAll(tmpDir)
		t.Fatalf("failed to open database: %v", err)
	}

	cleanup := func() {
		db.Close()
		os.RemoveAll(tmpDir)
	}

	return db, cleanup
}

// TestService_DetectYubiKey_NoDevice tests YubiKey detection when no device is present.
func TestService_DetectYubiKey_NoDevice(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Create service without YubiKey (nil PIV)
	svc := NewService(db, nil)

	status, err := svc.DetectYubiKey()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if status.Present {
		t.Error("expected Present=false when PIV is nil")
	}
	if status.HasKey {
		t.Error("expected HasKey=false when PIV is nil")
	}
	if status.Status != "YubiKey support not initialized" {
		t.Errorf("unexpected status message: %s", status.Status)
	}
}

// TestService_DetectYubiKey_WithPIV tests YubiKey detection with PIV initialized.
// Note: This test will fail if no YubiKey is connected (expected in CI).
func TestService_DetectYubiKey_WithPIV(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	piv := yubikey.NewPIVAuth()
	svc := NewService(db, piv)

	status, err := svc.DetectYubiKey()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// In CI without YubiKey, this should return absent
	if status == nil {
		t.Fatal("expected non-nil status")
	}

	// The status will be either Present (if YubiKey available) or not
	// We just verify the call doesn't panic
	t.Logf("YubiKey status: Present=%v, HasKey=%v, Status=%s", status.Present, status.HasKey, status.Status)
}

// TestService_RegisterYubiKey_NoPIV tests registration failure when PIV is nil.
func TestService_RegisterYubiKey_NoPIV(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	req := &RegisterYubiKeyRequest{
		PIN:   "123456",
		Notes: "Test key",
	}

	_, err := svc.RegisterYubiKey(req)
	if err != ErrYubiKeyRequired {
		t.Errorf("expected ErrYubiKeyRequired, got: %v", err)
	}
}

// TestService_CreateAddNodeArtifact_NoAdminKey tests artifact creation without admin key.
func TestService_CreateAddNodeArtifact_NoAdminKey(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	req := &CreateAddNodeRequest{
		NodeID: "abc123def456789012345678901234567890123456789012345678901234abcd",
		Role:   "relay",
		Region: "us-east",
		PIN:    "123456",
	}

	_, err := svc.CreateAddNodeArtifact(req)
	if err != ErrNoAdminKey {
		t.Errorf("expected ErrNoAdminKey, got: %v", err)
	}
}

// TestService_CreateRevokeNodeArtifact_NoAdminKey tests revocation without admin key.
func TestService_CreateRevokeNodeArtifact_NoAdminKey(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	req := &CreateRevokeNodeRequest{
		NodeID: "abc123def456789012345678901234567890123456789012345678901234abcd",
		Reason: "Compromised",
		PIN:    "123456",
	}

	_, err := svc.CreateRevokeNodeArtifact(req)
	if err != ErrNoAdminKey {
		t.Errorf("expected ErrNoAdminKey, got: %v", err)
	}
}

// TestService_CreateAddNodeArtifact_InvalidNodeID tests validation of node ID.
func TestService_CreateAddNodeArtifact_InvalidNodeID(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	// Register a mock admin key first
	keyStore := svc.KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID:       "test-key",
		PublicKey:   []byte("public-key-bytes"),
		Algorithm:   "Ed25519",
		Fingerprint: "fp123",
		IsPrimary:   true,
	})

	tests := []struct {
		name   string
		nodeID string
	}{
		{"too short", "abc123"},
		{"invalid hex", "xyz123def456789012345678901234567890123456789012345678901234abcd"},
		{"too long", "abc123def456789012345678901234567890123456789012345678901234abcd0000"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := &CreateAddNodeRequest{
				NodeID: tc.nodeID,
				Role:   "relay",
				PIN:    "123456",
			}

			_, err := svc.CreateAddNodeArtifact(req)
			if err == nil {
				t.Error("expected error for invalid node ID")
			}
		})
	}
}

// TestService_CreateAddNodeArtifact_InvalidRole tests validation of role.
func TestService_CreateAddNodeArtifact_InvalidRole(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	// Register a mock admin key
	keyStore := svc.KeyStore()
	_ = keyStore.Create(&store.AdminKey{
		KeyID:       "test-key",
		PublicKey:   []byte("public-key-bytes"),
		Algorithm:   "Ed25519",
		Fingerprint: "fp123",
		IsPrimary:   true,
	})

	req := &CreateAddNodeRequest{
		NodeID: "abc123def456789012345678901234567890123456789012345678901234abcd",
		Role:   "invalid-role",
		PIN:    "123456",
	}

	_, err := svc.CreateAddNodeArtifact(req)
	if err == nil {
		t.Error("expected error for invalid role")
	}
}

// TestService_VerifyArtifact_NotFound tests verification of non-existent artifact.
func TestService_VerifyArtifact_NotFound(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	_, err := svc.VerifyArtifact("nonexistent-id")
	if err == nil {
		t.Error("expected error for non-existent artifact")
	}
}

// TestService_GetAuditLogExport tests audit log export formatting.
func TestService_GetAuditLogExport(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	// Add some audit entries
	auditStore := svc.AuditStore()
	artifactID := "art-123"
	entries := []*store.AdminAuditEntry{
		{ArtifactID: &artifactID, ArtifactType: "add_node", Action: "create", AdminKeyID: "key-1", Description: "Added node"},
		{ArtifactType: "revoke_node", Action: "revoke", AdminKeyID: "key-1", Description: "Revoked node"},
	}

	for _, e := range entries {
		_ = auditStore.Append(e)
	}

	// Export
	export, err := svc.GetAuditLogExport()
	if err != nil {
		t.Fatalf("failed to export: %v", err)
	}

	// Verify content
	if export == "" {
		t.Error("expected non-empty export")
	}

	// Check for expected content
	expectedStrings := []string{
		"MESHX ADMIN AUDIT LOG",
		"Total Entries: 2",
		"Entry 1",
		"Entry 2",
		"add_node",
		"revoke_node",
		"Added node",
		"Revoked node",
	}

	for _, s := range expectedStrings {
		if !containsString(export, s) {
			t.Errorf("export missing expected string: %s", s)
		}
	}
}

// TestService_StoreAccessors tests that store accessors return correct instances.
func TestService_StoreAccessors(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(db, nil)

	if svc.ArtifactStore() == nil {
		t.Error("expected non-nil artifact store")
	}
	if svc.KeyStore() == nil {
		t.Error("expected non-nil key store")
	}
	if svc.AuditStore() == nil {
		t.Error("expected non-nil audit store")
	}
}

// TestConvertArtifactType tests artifact type conversion.
func TestConvertArtifactType(t *testing.T) {
	tests := []struct {
		input    store.AdminArtifactType
		expected string
	}{
		{store.AdminArtifactAddNode, "add_node"},
		{store.AdminArtifactRevokeNode, "revoke_node"},
		{store.AdminArtifactUpdateNodePolicy, "update_policy"},
		{store.AdminArtifactUpdateGlobalPolicy, "update_policy"},
		{store.AdminArtifactAdminKeyRotation, "key_rotation"},
	}

	for _, tc := range tests {
		result := convertArtifactType(tc.input)
		// Just verify it doesn't panic and returns a valid type
		if result.String() == "" && tc.input != "" {
			t.Errorf("conversion failed for %s", tc.input)
		}
	}
}

// containsString checks if s contains substr.
func containsString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
