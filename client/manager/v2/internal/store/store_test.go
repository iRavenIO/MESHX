package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setupTestDB(t *testing.T) (*DB, func()) {
	t.Helper()

	// Create temp directory
	tmpDir, err := os.MkdirTemp("", "meshx-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	// Open database
	dbPath := filepath.Join(tmpDir, "test.db")
	db, err := Open(dbPath)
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

func TestDatabaseOpen(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	if db == nil {
		t.Fatal("expected non-nil database")
	}

	// Verify migrations were applied
	migrations, err := db.MigrationStatus()
	if err != nil {
		t.Fatalf("failed to get migration status: %v", err)
	}

	if len(migrations) == 0 {
		t.Fatal("expected at least one migration")
	}

	for _, m := range migrations {
		if !m.Applied {
			t.Errorf("migration %s was not applied", m.Version)
		}
	}
}

func TestNodeStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewNodeStore(db)

	// Create node
	node := &Node{
		Name:     "test-node-1",
		Role:     NodeRoleExit,
		Platform: "linux",
		Region:   "nyc1",
		Status:   NodeStatusNotEnrolled,
	}

	err := store.Create(node)
	if err != nil {
		t.Fatalf("failed to create node: %v", err)
	}

	if node.ID == "" {
		t.Error("expected node ID to be set")
	}

	// Get node by ID
	retrieved, err := store.Get(node.ID)
	if err != nil {
		t.Fatalf("failed to get node: %v", err)
	}

	if retrieved.Name != node.Name {
		t.Errorf("expected name %s, got %s", node.Name, retrieved.Name)
	}

	// Get node by name
	byName, err := store.GetByName("test-node-1")
	if err != nil {
		t.Fatalf("failed to get node by name: %v", err)
	}

	if byName.ID != node.ID {
		t.Errorf("expected ID %s, got %s", node.ID, byName.ID)
	}

	// List nodes
	nodes, err := store.List(NodeFilter{})
	if err != nil {
		t.Fatalf("failed to list nodes: %v", err)
	}

	if len(nodes) != 1 {
		t.Errorf("expected 1 node, got %d", len(nodes))
	}

	// Update status
	err = store.UpdateStatus(node.ID, NodeStatusActivated)
	if err != nil {
		t.Fatalf("failed to update status: %v", err)
	}

	updated, _ := store.Get(node.ID)
	if updated.Status != NodeStatusActivated {
		t.Errorf("expected status %s, got %s", NodeStatusActivated, updated.Status)
	}

	// Count nodes
	count, err := store.Count(NodeFilter{})
	if err != nil {
		t.Fatalf("failed to count nodes: %v", err)
	}

	if count != 1 {
		t.Errorf("expected count 1, got %d", count)
	}

	// Delete node
	err = store.Delete(node.ID)
	if err != nil {
		t.Fatalf("failed to delete node: %v", err)
	}

	deleted, _ := store.Get(node.ID)
	if deleted != nil {
		t.Error("expected node to be deleted")
	}
}

func TestGroupStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewGroupStore(db)

	// Create group
	group := &NodeGroup{
		Name:        "test-group",
		Description: "Test group description",
		Color:       "#ff0000",
	}

	err := store.Create(group)
	if err != nil {
		t.Fatalf("failed to create group: %v", err)
	}

	if group.ID == "" {
		t.Error("expected group ID to be set")
	}

	// Get group
	retrieved, err := store.Get(group.ID)
	if err != nil {
		t.Fatalf("failed to get group: %v", err)
	}

	if retrieved.Name != group.Name {
		t.Errorf("expected name %s, got %s", group.Name, retrieved.Name)
	}

	// List groups
	groups, err := store.List()
	if err != nil {
		t.Fatalf("failed to list groups: %v", err)
	}

	if len(groups) != 1 {
		t.Errorf("expected 1 group, got %d", len(groups))
	}

	// Delete group
	err = store.Delete(group.ID)
	if err != nil {
		t.Fatalf("failed to delete group: %v", err)
	}
}

func TestAuditStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAuditStore(db)

	// Log entry
	entry := &AuditEntry{
		Actor:        "test-operator",
		Action:       "test_action",
		ResourceType: "node",
		ResourceID:   "node-123",
		Detail:       "Test detail",
		Outcome:      AuditOutcomeSuccess,
	}

	err := store.Log(entry)
	if err != nil {
		t.Fatalf("failed to log entry: %v", err)
	}

	if entry.ID == 0 {
		t.Error("expected entry ID to be set")
	}

	// List entries
	entries, err := store.List(AuditFilter{})
	if err != nil {
		t.Fatalf("failed to list entries: %v", err)
	}

	if len(entries) != 1 {
		t.Errorf("expected 1 entry, got %d", len(entries))
	}

	// Filter by actor
	filtered, err := store.List(AuditFilter{Actor: "test-operator"})
	if err != nil {
		t.Fatalf("failed to filter entries: %v", err)
	}

	if len(filtered) != 1 {
		t.Errorf("expected 1 filtered entry, got %d", len(filtered))
	}
}

func TestSessionStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewSessionStore(db)
	store.SetDuration(5 * time.Minute)

	// Create session
	session, err := store.Create("test-operator", "127.0.0.1")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	if session.ID == "" {
		t.Error("expected session ID to be set")
	}

	// Validate session
	validated, err := store.Validate(session.ID, false)
	if err != nil {
		t.Fatalf("failed to validate session: %v", err)
	}

	if validated == nil {
		t.Error("expected session to be valid")
	}

	// Delete session
	err = store.Delete(session.ID)
	if err != nil {
		t.Fatalf("failed to delete session: %v", err)
	}

	// Validate deleted session
	invalid, _ := store.Validate(session.ID, false)
	if invalid != nil {
		t.Error("expected session to be invalid after deletion")
	}
}

func TestAPITokenStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewAPITokenStore(db)

	// Generate token
	plainToken, token, err := store.GenerateToken("test-token", "test-operator", []string{"read", "write"}, nil)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	if plainToken == "" {
		t.Error("expected plain token to be returned")
	}

	if token.ID == "" {
		t.Error("expected token ID to be set")
	}

	// Validate token
	validated, err := store.Validate(plainToken)
	if err != nil {
		t.Fatalf("failed to validate token: %v", err)
	}

	if validated == nil {
		t.Error("expected token to be valid")
	}

	if !validated.HasPermission("read") {
		t.Error("expected token to have 'read' permission")
	}

	// Validate invalid token
	invalid, _ := store.Validate("invalid-token")
	if invalid != nil {
		t.Error("expected invalid token to return nil")
	}

	// Delete token
	err = store.Delete(token.ID)
	if err != nil {
		t.Fatalf("failed to delete token: %v", err)
	}
}

func TestSettingsStore(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	store := NewSettingsStore(db)

	// Get default settings
	settings, err := store.GetAppSettings()
	if err != nil {
		t.Fatalf("failed to get app settings: %v", err)
	}

	if settings.Theme != "dark" {
		t.Errorf("expected default theme 'dark', got %s", settings.Theme)
	}

	// Set custom setting
	err = store.Set("custom_key", "custom_value")
	if err != nil {
		t.Fatalf("failed to set setting: %v", err)
	}

	// Get custom setting
	value, err := store.GetString("custom_key")
	if err != nil {
		t.Fatalf("failed to get setting: %v", err)
	}

	if value != "custom_value" {
		t.Errorf("expected 'custom_value', got %s", value)
	}
}
