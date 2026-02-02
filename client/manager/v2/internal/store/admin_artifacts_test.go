package store

import (
	"testing"
	"time"
)

// createTestKey creates an admin key for testing foreign key constraints.
func createTestKey(t *testing.T, db *DB, keyID string) {
	keyStore := NewAdminKeyStore(db)
	err := keyStore.Create(&AdminKey{
		KeyID:       keyID,
		PublicKey:   []byte("test-public-key"),
		Algorithm:   "Ed25519",
		Fingerprint: "test-fp-" + keyID,
	})
	if err != nil {
		t.Fatalf("failed to create test key: %v", err)
	}
}

// TestAdminArtifactStore_Create tests artifact creation and field population.
func TestAdminArtifactStore_Create(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Create admin key first (foreign key requirement)
	createTestKey(t, db, "test-key-123")

	store := NewAdminArtifactStore(db)

	nodeID := "abc123def456789012345678901234567890123456789012345678901234abcd"
	artifact := &AdminArtifact{
		ArtifactType: AdminArtifactAddNode,
		Epoch:        1,
		Timestamp:    time.Now(),
		Payload:      []byte(`{"test": "payload"}`),
		Signature:    []byte("test-signature"),
		SignerKeyID:  "test-key-123",
		NodeID:       &nodeID,
		Status:       "active",
	}

	err := store.Create(artifact)
	if err != nil {
		t.Fatalf("failed to create artifact: %v", err)
	}

	if artifact.ID == "" {
		t.Error("expected artifact ID to be set")
	}

	// Verify the artifact was stored correctly
	retrieved, err := store.Get(artifact.ID)
	if err != nil {
		t.Fatalf("failed to get artifact: %v", err)
	}

	if retrieved.ArtifactType != AdminArtifactAddNode {
		t.Errorf("expected type %s, got %s", AdminArtifactAddNode, retrieved.ArtifactType)
	}
	if retrieved.Epoch != 1 {
		t.Errorf("expected epoch 1, got %d", retrieved.Epoch)
	}
	if retrieved.Status != "active" {
		t.Errorf("expected status 'active', got %s", retrieved.Status)
	}
	if retrieved.NodeID == nil || *retrieved.NodeID != nodeID {
		t.Errorf("expected node ID %s, got %v", nodeID, retrieved.NodeID)
	}
}

// TestAdminArtifactStore_Get tests retrieval by ID.
func TestAdminArtifactStore_Get(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	createTestKey(t, db, "key-1")
	store := NewAdminArtifactStore(db)

	// Create artifact
	artifact := &AdminArtifact{
		ArtifactType: AdminArtifactRevokeNode,
		Epoch:        5,
		Timestamp:    time.Now(),
		Payload:      []byte(`{"reason": "test"}`),
		Signature:    []byte("sig"),
		SignerKeyID:  "key-1",
		Status:       "active",
	}
	_ = store.Create(artifact)

	// Get existing
	retrieved, err := store.Get(artifact.ID)
	if err != nil {
		t.Fatalf("failed to get artifact: %v", err)
	}
	if retrieved == nil {
		t.Fatal("expected non-nil artifact")
	}

	// Get non-existent
	notFound, err := store.Get("nonexistent-id")
	if err != nil {
		t.Fatalf("unexpected error for missing artifact: %v", err)
	}
	if notFound != nil {
		t.Error("expected nil for non-existent artifact")
	}
}

// TestAdminArtifactStore_GetByEpoch tests retrieval by type and epoch.
func TestAdminArtifactStore_GetByEpoch(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	createTestKey(t, db, "key-1")
	store := NewAdminArtifactStore(db)

	// Create artifacts of different types with same epoch
	artifact1 := &AdminArtifact{
		ArtifactType: AdminArtifactAddNode,
		Epoch:        1,
		Timestamp:    time.Now(),
		Payload:      []byte("payload1"),
		Signature:    []byte("sig1"),
		SignerKeyID:  "key-1",
		Status:       "active",
	}
	_ = store.Create(artifact1)

	artifact2 := &AdminArtifact{
		ArtifactType: AdminArtifactRevokeNode,
		Epoch:        1,
		Timestamp:    time.Now(),
		Payload:      []byte("payload2"),
		Signature:    []byte("sig2"),
		SignerKeyID:  "key-1",
		Status:       "active",
	}
	_ = store.Create(artifact2)

	// Get by type and epoch
	retrieved, err := store.GetByEpoch(AdminArtifactAddNode, 1)
	if err != nil {
		t.Fatalf("failed to get artifact by epoch: %v", err)
	}
	if retrieved == nil {
		t.Fatal("expected non-nil artifact")
	}
	if retrieved.ID != artifact1.ID {
		t.Errorf("expected ID %s, got %s", artifact1.ID, retrieved.ID)
	}

	// Get different type with same epoch
	retrieved2, _ := store.GetByEpoch(AdminArtifactRevokeNode, 1)
	if retrieved2.ID != artifact2.ID {
		t.Errorf("expected ID %s, got %s", artifact2.ID, retrieved2.ID)
	}

	// Non-existent epoch
	notFound, _ := store.GetByEpoch(AdminArtifactAddNode, 999)
	if notFound != nil {
		t.Error("expected nil for non-existent epoch")
	}
}

// TestAdminArtifactStore_List tests listing with various filters.
func TestAdminArtifactStore_List(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	createTestKey(t, db, "key-1")
	createTestKey(t, db, "key-2")
	store := NewAdminArtifactStore(db)

	nodeID1 := "node1111111111111111111111111111111111111111111111111111111111"
	nodeID2 := "node2222222222222222222222222222222222222222222222222222222222"

	// Create multiple artifacts
	artifacts := []*AdminArtifact{
		{ArtifactType: AdminArtifactAddNode, Epoch: 1, Timestamp: time.Now(), Payload: []byte("p1"), Signature: []byte("s1"), SignerKeyID: "key-1", NodeID: &nodeID1, Status: "active"},
		{ArtifactType: AdminArtifactAddNode, Epoch: 2, Timestamp: time.Now(), Payload: []byte("p2"), Signature: []byte("s2"), SignerKeyID: "key-1", NodeID: &nodeID2, Status: "active"},
		{ArtifactType: AdminArtifactRevokeNode, Epoch: 1, Timestamp: time.Now(), Payload: []byte("p3"), Signature: []byte("s3"), SignerKeyID: "key-2", Status: "superseded"},
	}

	for _, a := range artifacts {
		if err := store.Create(a); err != nil {
			t.Fatalf("failed to create artifact: %v", err)
		}
	}

	// List all
	all, err := store.List(AdminArtifactFilter{})
	if err != nil {
		t.Fatalf("failed to list all: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 artifacts, got %d", len(all))
	}

	// Filter by type
	addNodes, _ := store.List(AdminArtifactFilter{ArtifactType: AdminArtifactAddNode})
	if len(addNodes) != 2 {
		t.Errorf("expected 2 add_node artifacts, got %d", len(addNodes))
	}

	// Filter by status
	active, _ := store.List(AdminArtifactFilter{Status: "active"})
	if len(active) != 2 {
		t.Errorf("expected 2 active artifacts, got %d", len(active))
	}

	// Filter by node ID
	node1Artifacts, _ := store.List(AdminArtifactFilter{NodeID: nodeID1})
	if len(node1Artifacts) != 1 {
		t.Errorf("expected 1 artifact for node1, got %d", len(node1Artifacts))
	}

	// Filter by signer
	key1Artifacts, _ := store.List(AdminArtifactFilter{SignerKeyID: "key-1"})
	if len(key1Artifacts) != 2 {
		t.Errorf("expected 2 artifacts signed by key-1, got %d", len(key1Artifacts))
	}

	// Test pagination
	limited, _ := store.List(AdminArtifactFilter{Limit: 1})
	if len(limited) != 1 {
		t.Errorf("expected 1 artifact with limit, got %d", len(limited))
	}

	offset, _ := store.List(AdminArtifactFilter{Limit: 1, Offset: 1})
	if len(offset) != 1 {
		t.Errorf("expected 1 artifact with offset, got %d", len(offset))
	}
}

// TestAdminArtifactStore_UpdateStatus tests status updates.
func TestAdminArtifactStore_UpdateStatus(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	createTestKey(t, db, "key-1")
	store := NewAdminArtifactStore(db)

	artifact := &AdminArtifact{
		ArtifactType: AdminArtifactAddNode,
		Epoch:        1,
		Timestamp:    time.Now(),
		Payload:      []byte("p"),
		Signature:    []byte("s"),
		SignerKeyID:  "key-1",
		Status:       "active",
	}
	_ = store.Create(artifact)

	// Update status
	err := store.UpdateStatus(artifact.ID, "superseded")
	if err != nil {
		t.Fatalf("failed to update status: %v", err)
	}

	// Verify update
	retrieved, _ := store.Get(artifact.ID)
	if retrieved.Status != "superseded" {
		t.Errorf("expected status 'superseded', got %s", retrieved.Status)
	}

	// Update non-existent
	err = store.UpdateStatus("nonexistent", "revoked")
	if err == nil {
		t.Error("expected error for non-existent artifact")
	}
}

// TestAdminArtifactStore_NextEpoch tests epoch increments.
func TestAdminArtifactStore_NextEpoch(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminArtifactStore(db)

	// Get first epoch
	epoch1, err := store.NextEpoch(AdminArtifactAddNode)
	if err != nil {
		t.Fatalf("failed to get next epoch: %v", err)
	}
	if epoch1 != 1 {
		t.Errorf("expected epoch 1, got %d", epoch1)
	}

	// Get second epoch
	epoch2, err := store.NextEpoch(AdminArtifactAddNode)
	if err != nil {
		t.Fatalf("failed to get next epoch: %v", err)
	}
	if epoch2 != 2 {
		t.Errorf("expected epoch 2, got %d", epoch2)
	}

	// Different type should have independent epoch
	revokeEpoch, err := store.NextEpoch(AdminArtifactRevokeNode)
	if err != nil {
		t.Fatalf("failed to get revoke epoch: %v", err)
	}
	if revokeEpoch != 1 {
		t.Errorf("expected revoke epoch 1, got %d", revokeEpoch)
	}
}

// TestAdminArtifactStore_CurrentEpoch tests reading current epoch.
func TestAdminArtifactStore_CurrentEpoch(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminArtifactStore(db)

	// Initial epoch should be 0
	current, err := store.CurrentEpoch(AdminArtifactAddNode)
	if err != nil {
		t.Fatalf("failed to get current epoch: %v", err)
	}
	if current != 0 {
		t.Errorf("expected current epoch 0, got %d", current)
	}

	// After NextEpoch, current should be 1
	_, _ = store.NextEpoch(AdminArtifactAddNode)
	current, _ = store.CurrentEpoch(AdminArtifactAddNode)
	if current != 1 {
		t.Errorf("expected current epoch 1, got %d", current)
	}
}

// TestAdminKeyStore_Create tests admin key creation.
func TestAdminKeyStore_Create(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	key := &AdminKey{
		KeyID:       "test-key-001",
		PublicKey:   []byte("public-key-bytes"),
		Algorithm:   "ECDSA-P256",
		Slot:        "9A",
		Fingerprint: "",  // Should be auto-calculated
		IsPrimary:   true,
		Notes:       "Test key",
	}

	err := store.Create(key)
	if err != nil {
		t.Fatalf("failed to create key: %v", err)
	}

	// Fingerprint should be auto-calculated
	if key.Fingerprint == "" {
		t.Error("expected fingerprint to be auto-calculated")
	}

	// Verify stored correctly
	retrieved, _ := store.Get("test-key-001")
	if retrieved == nil {
		t.Fatal("expected non-nil key")
	}
	if retrieved.Algorithm != "ECDSA-P256" {
		t.Errorf("expected algorithm ECDSA-P256, got %s", retrieved.Algorithm)
	}
	if !retrieved.IsPrimary {
		t.Error("expected key to be primary")
	}
}

// TestAdminKeyStore_GetByFingerprint tests lookup by fingerprint.
func TestAdminKeyStore_GetByFingerprint(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	key := &AdminKey{
		KeyID:       "test-key-002",
		PublicKey:   []byte("unique-public-key"),
		Algorithm:   "Ed25519",
		Fingerprint: "abc12345",
	}
	_ = store.Create(key)

	// Lookup by fingerprint
	found, err := store.GetByFingerprint("abc12345")
	if err != nil {
		t.Fatalf("failed to get by fingerprint: %v", err)
	}
	if found == nil {
		t.Fatal("expected non-nil key")
	}
	if found.KeyID != "test-key-002" {
		t.Errorf("expected key ID test-key-002, got %s", found.KeyID)
	}

	// Non-existent fingerprint
	notFound, _ := store.GetByFingerprint("nonexistent")
	if notFound != nil {
		t.Error("expected nil for non-existent fingerprint")
	}
}

// TestAdminKeyStore_GetPrimary tests retrieving the primary key.
func TestAdminKeyStore_GetPrimary(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	// No primary key initially
	primary, err := store.GetPrimary()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if primary != nil {
		t.Error("expected nil when no primary key exists")
	}

	// Create non-primary key
	key1 := &AdminKey{KeyID: "key-1", PublicKey: []byte("pk1"), Algorithm: "Ed25519", Fingerprint: "fp1", IsPrimary: false}
	_ = store.Create(key1)

	// Still no primary
	primary, _ = store.GetPrimary()
	if primary != nil {
		t.Error("expected nil when no primary key exists")
	}

	// Create primary key
	key2 := &AdminKey{KeyID: "key-2", PublicKey: []byte("pk2"), Algorithm: "Ed25519", Fingerprint: "fp2", IsPrimary: true}
	_ = store.Create(key2)

	// Should find primary
	primary, _ = store.GetPrimary()
	if primary == nil {
		t.Fatal("expected non-nil primary key")
	}
	if primary.KeyID != "key-2" {
		t.Errorf("expected key-2, got %s", primary.KeyID)
	}
}

// TestAdminKeyStore_SetPrimary tests changing the primary key.
func TestAdminKeyStore_SetPrimary(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	// Create two keys
	key1 := &AdminKey{KeyID: "key-1", PublicKey: []byte("pk1"), Algorithm: "Ed25519", Fingerprint: "fp1", IsPrimary: true}
	key2 := &AdminKey{KeyID: "key-2", PublicKey: []byte("pk2"), Algorithm: "Ed25519", Fingerprint: "fp2", IsPrimary: false}
	_ = store.Create(key1)
	_ = store.Create(key2)

	// Verify initial state
	primary, _ := store.GetPrimary()
	if primary.KeyID != "key-1" {
		t.Errorf("expected key-1 as initial primary, got %s", primary.KeyID)
	}

	// Set key-2 as primary
	err := store.SetPrimary("key-2")
	if err != nil {
		t.Fatalf("failed to set primary: %v", err)
	}

	// Verify key-2 is now primary
	primary, _ = store.GetPrimary()
	if primary.KeyID != "key-2" {
		t.Errorf("expected key-2 as new primary, got %s", primary.KeyID)
	}

	// Verify key-1 is no longer primary
	key1Updated, _ := store.Get("key-1")
	if key1Updated.IsPrimary {
		t.Error("expected key-1 to no longer be primary")
	}

	// Try to set non-existent key as primary
	err = store.SetPrimary("nonexistent")
	if err == nil {
		t.Error("expected error for non-existent key")
	}
}

// TestAdminKeyStore_Revoke tests key revocation.
func TestAdminKeyStore_Revoke(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	key := &AdminKey{KeyID: "key-1", PublicKey: []byte("pk1"), Algorithm: "Ed25519", Fingerprint: "fp1", IsPrimary: true}
	_ = store.Create(key)

	// Revoke the key
	err := store.Revoke("key-1", "Compromised")
	if err != nil {
		t.Fatalf("failed to revoke key: %v", err)
	}

	// Verify revoked
	revoked, _ := store.Get("key-1")
	if revoked.RevokedAt == nil {
		t.Error("expected revoked_at to be set")
	}
	if revoked.RevokedReason != "Compromised" {
		t.Errorf("expected reason 'Compromised', got %s", revoked.RevokedReason)
	}
	if revoked.IsPrimary {
		t.Error("expected primary flag to be unset on revocation")
	}

	// Revoked key should not be returned as primary
	primary, _ := store.GetPrimary()
	if primary != nil {
		t.Error("expected nil primary after only key was revoked")
	}

	// Cannot revoke again
	err = store.Revoke("key-1", "Again")
	if err == nil {
		t.Error("expected error when revoking already revoked key")
	}
}

// TestAdminKeyStore_ListWithRevoked tests include/exclude revoked keys.
func TestAdminKeyStore_ListWithRevoked(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminKeyStore(db)

	// Create keys
	key1 := &AdminKey{KeyID: "key-1", PublicKey: []byte("pk1"), Algorithm: "Ed25519", Fingerprint: "fp1"}
	key2 := &AdminKey{KeyID: "key-2", PublicKey: []byte("pk2"), Algorithm: "Ed25519", Fingerprint: "fp2"}
	key3 := &AdminKey{KeyID: "key-3", PublicKey: []byte("pk3"), Algorithm: "Ed25519", Fingerprint: "fp3"}
	_ = store.Create(key1)
	_ = store.Create(key2)
	_ = store.Create(key3)

	// Revoke one key
	_ = store.Revoke("key-2", "Test revoke")

	// List without revoked
	active, err := store.List(false)
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if len(active) != 2 {
		t.Errorf("expected 2 active keys, got %d", len(active))
	}

	// List with revoked
	all, err := store.List(true)
	if err != nil {
		t.Fatalf("failed to list with revoked: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 total keys, got %d", len(all))
	}
}

// TestAdminAuditStore_Append tests adding entries with hash chain.
func TestAdminAuditStore_Append(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	// First entry - should have genesis previous hash
	artifactID := "artifact-123"
	entry1 := &AdminAuditEntry{
		ArtifactID:   &artifactID,
		ArtifactType: "add_node",
		Action:       "create",
		AdminKeyID:   "key-1",
		Description:  "Created node ABC",
	}

	err := store.Append(entry1)
	if err != nil {
		t.Fatalf("failed to append entry: %v", err)
	}

	if entry1.Sequence != 1 {
		t.Errorf("expected sequence 1, got %d", entry1.Sequence)
	}
	if entry1.PreviousHash != "0000000000000000000000000000000000000000000000000000000000000000" {
		t.Errorf("expected genesis hash, got %s", entry1.PreviousHash)
	}
	if entry1.EntryHash == "" {
		t.Error("expected entry hash to be set")
	}

	// Second entry - should chain to first
	entry2 := &AdminAuditEntry{
		ArtifactType: "revoke_node",
		Action:       "revoke",
		AdminKeyID:   "key-1",
		Description:  "Revoked node ABC",
	}

	err = store.Append(entry2)
	if err != nil {
		t.Fatalf("failed to append second entry: %v", err)
	}

	if entry2.Sequence != 2 {
		t.Errorf("expected sequence 2, got %d", entry2.Sequence)
	}
	if entry2.PreviousHash != entry1.EntryHash {
		t.Errorf("expected previous hash to match first entry's hash")
	}
}

// TestAdminAuditStore_VerifyChain_Valid tests that a valid chain passes verification.
func TestAdminAuditStore_VerifyChain_Valid(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	// Add several entries
	for i := 0; i < 5; i++ {
		entry := &AdminAuditEntry{
			ArtifactType: "add_node",
			Action:       "create",
			AdminKeyID:   "key-1",
			Description:  "Entry",
		}
		if err := store.Append(entry); err != nil {
			t.Fatalf("failed to append entry %d: %v", i, err)
		}
	}

	// Verify chain
	result, err := store.VerifyChain()
	if err != nil {
		t.Fatalf("failed to verify chain: %v", err)
	}

	if !result.Valid {
		t.Errorf("expected chain to be valid, error: %s", result.Error)
	}
	if result.TotalEntries != 5 {
		t.Errorf("expected 5 entries, got %d", result.TotalEntries)
	}
	if result.LastSequence != 5 {
		t.Errorf("expected last sequence 5, got %d", result.LastSequence)
	}
}

// TestAdminAuditStore_VerifyChain_Tampered tests that a tampered chain is detected.
func TestAdminAuditStore_VerifyChain_Tampered(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	// Add entries
	for i := 0; i < 3; i++ {
		entry := &AdminAuditEntry{
			ArtifactType: "add_node",
			Action:       "create",
			AdminKeyID:   "key-1",
			Description:  "Entry",
		}
		_ = store.Append(entry)
	}

	// Tamper with the second entry's hash
	_, err := db.Exec("UPDATE admin_audit_log SET entry_hash = 'tampered' WHERE sequence = 2")
	if err != nil {
		t.Fatalf("failed to tamper with entry: %v", err)
	}

	// Verify should fail
	result, err := store.VerifyChain()
	if err != nil {
		t.Fatalf("failed to verify chain: %v", err)
	}

	if result.Valid {
		t.Error("expected chain to be invalid after tampering")
	}
	if result.BrokenAt == nil || *result.BrokenAt != 2 {
		t.Errorf("expected chain to be broken at sequence 2, got %v", result.BrokenAt)
	}
}

// TestAdminAuditStore_VerifyChain_BrokenLink tests broken hash link detection.
func TestAdminAuditStore_VerifyChain_BrokenLink(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	// Add entries
	for i := 0; i < 3; i++ {
		entry := &AdminAuditEntry{
			ArtifactType: "add_node",
			Action:       "create",
			AdminKeyID:   "key-1",
			Description:  "Entry",
		}
		_ = store.Append(entry)
	}

	// Break the hash chain by modifying previous_hash
	_, err := db.Exec("UPDATE admin_audit_log SET previous_hash = 'wrong-hash' WHERE sequence = 3")
	if err != nil {
		t.Fatalf("failed to break chain: %v", err)
	}

	// Verify should fail
	result, err := store.VerifyChain()
	if err != nil {
		t.Fatalf("failed to verify chain: %v", err)
	}

	if result.Valid {
		t.Error("expected chain to be invalid after breaking link")
	}
	if result.BrokenAt == nil || *result.BrokenAt != 3 {
		t.Errorf("expected chain to be broken at sequence 3, got %v", result.BrokenAt)
	}
}

// TestAdminAuditStore_List tests filtering audit entries.
func TestAdminAuditStore_List(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	artifactID := "art-1"
	entries := []*AdminAuditEntry{
		{ArtifactID: &artifactID, ArtifactType: "add_node", Action: "create", AdminKeyID: "key-1", Description: "Entry 1"},
		{ArtifactType: "revoke_node", Action: "revoke", AdminKeyID: "key-1", Description: "Entry 2"},
		{ArtifactType: "add_node", Action: "create", AdminKeyID: "key-2", Description: "Entry 3"},
	}

	for _, e := range entries {
		_ = store.Append(e)
	}

	// List all
	all, err := store.List(AdminAuditFilter{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 entries, got %d", len(all))
	}

	// Filter by artifact type
	addNodes, _ := store.List(AdminAuditFilter{ArtifactType: "add_node"})
	if len(addNodes) != 2 {
		t.Errorf("expected 2 add_node entries, got %d", len(addNodes))
	}

	// Filter by action
	creates, _ := store.List(AdminAuditFilter{Action: "create"})
	if len(creates) != 2 {
		t.Errorf("expected 2 create actions, got %d", len(creates))
	}

	// Filter by admin key
	key1Entries, _ := store.List(AdminAuditFilter{AdminKeyID: "key-1"})
	if len(key1Entries) != 2 {
		t.Errorf("expected 2 entries by key-1, got %d", len(key1Entries))
	}

	// Test pagination
	limited, _ := store.List(AdminAuditFilter{Limit: 1})
	if len(limited) != 1 {
		t.Errorf("expected 1 entry with limit, got %d", len(limited))
	}
}

// TestAdminAuditStore_EmptyChain tests verification of empty chain.
func TestAdminAuditStore_EmptyChain(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAdminAuditStore(db)

	result, err := store.VerifyChain()
	if err != nil {
		t.Fatalf("failed to verify empty chain: %v", err)
	}

	if !result.Valid {
		t.Error("expected empty chain to be valid")
	}
	if result.TotalEntries != 0 {
		t.Errorf("expected 0 entries, got %d", result.TotalEntries)
	}
}
