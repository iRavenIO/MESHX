package store

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRegistry_AddAndGet verifies basic node CRUD.
func TestRegistry_AddAndGet(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	node := LegacyNode{
		Name:     "relay-01",
		Role:     LegacyRoleRelay,
		Platform: "linux",
		Region:   "US",
	}

	if err := reg.AddNode(node); err != nil {
		t.Fatalf("AddNode: %v", err)
	}

	got, err := reg.GetNode("relay-01")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if got.Name != "relay-01" {
		t.Errorf("name = %q, want 'relay-01'", got.Name)
	}
	if got.Role != LegacyRoleRelay {
		t.Errorf("role = %q, want 'relay'", got.Role)
	}
	if got.EnrollmentStatus != StatusNotEnrolled {
		t.Errorf("status = %q, want 'not_enrolled'", got.EnrollmentStatus)
	}
	if got.CreatedAt.IsZero() {
		t.Error("CreatedAt should be set")
	}
}

// TestRegistry_DuplicateName verifies duplicate detection.
func TestRegistry_DuplicateName(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	node := LegacyNode{Name: "dup-node", Role: LegacyRoleClient, Platform: "linux"}
	reg.AddNode(node)

	err = reg.AddNode(node)
	if err != ErrNodeExists {
		t.Errorf("expected ErrNodeExists, got: %v", err)
	}
}

// TestRegistry_InvalidRole verifies role validation.
func TestRegistry_InvalidRole(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	node := LegacyNode{Name: "bad-role", Role: "supernode", Platform: "linux"}
	err = reg.AddNode(node)
	if err != ErrInvalidRole {
		t.Errorf("expected ErrInvalidRole, got: %v", err)
	}
}

// TestRegistry_EmptyName verifies name validation.
func TestRegistry_EmptyName(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	node := LegacyNode{Name: "", Role: LegacyRoleClient, Platform: "linux"}
	err = reg.AddNode(node)
	if err != ErrInvalidName {
		t.Errorf("expected ErrInvalidName, got: %v", err)
	}
}

// TestRegistry_MissingPlatform verifies platform is required.
func TestRegistry_MissingPlatform(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	node := LegacyNode{Name: "no-platform", Role: LegacyRoleClient, Platform: ""}
	err = reg.AddNode(node)
	if err == nil {
		t.Fatal("expected error for missing platform")
	}
}

// TestRegistry_Update verifies field updates.
func TestRegistry_Update(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	reg.AddNode(LegacyNode{Name: "update-me", Role: LegacyRoleClient, Platform: "linux"})

	notes := "updated notes"
	err = reg.UpdateNode("update-me", NodeUpdate{
		EnrollmentStatus: StatusIngested,
		Notes:            &notes,
	})
	if err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}

	got, _ := reg.GetNode("update-me")
	if got.EnrollmentStatus != StatusIngested {
		t.Errorf("status = %q, want 'ingested'", got.EnrollmentStatus)
	}
	if got.Notes != "updated notes" {
		t.Errorf("notes = %q, want 'updated notes'", got.Notes)
	}
}

// TestRegistry_UpdateNonexistent verifies update of missing node fails.
func TestRegistry_UpdateNonexistent(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	err = reg.UpdateNode("ghost", NodeUpdate{EnrollmentStatus: StatusActivated})
	if err != ErrNodeNotFound {
		t.Errorf("expected ErrNodeNotFound, got: %v", err)
	}
}

// TestRegistry_Remove verifies node deletion.
func TestRegistry_Remove(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	reg.AddNode(LegacyNode{Name: "removable", Role: LegacyRoleExit, Platform: "darwin"})
	if reg.NodeCount() != 1 {
		t.Fatalf("expected 1 node before remove")
	}

	if err := reg.RemoveNode("removable"); err != nil {
		t.Fatalf("RemoveNode: %v", err)
	}
	if reg.NodeCount() != 0 {
		t.Error("expected 0 nodes after remove")
	}

	_, err = reg.GetNode("removable")
	if err != ErrNodeNotFound {
		t.Errorf("expected ErrNodeNotFound after remove, got: %v", err)
	}
}

// TestRegistry_RemoveNonexistent verifies remove of missing node fails.
func TestRegistry_RemoveNonexistent(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	err = reg.RemoveNode("nobody")
	if err != ErrNodeNotFound {
		t.Errorf("expected ErrNodeNotFound, got: %v", err)
	}
}

// TestRegistry_ListSorted verifies list returns nodes in name order.
func TestRegistry_ListSorted(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	names := []string{"charlie", "alpha", "bravo"}
	for _, name := range names {
		reg.AddNode(LegacyNode{Name: name, Role: LegacyRoleClient, Platform: "linux"})
	}

	nodes, err := reg.ListNodes()
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(nodes))
	}
	if nodes[0].Name != "alpha" || nodes[1].Name != "bravo" || nodes[2].Name != "charlie" {
		t.Errorf("list not sorted: got [%s, %s, %s]", nodes[0].Name, nodes[1].Name, nodes[2].Name)
	}
}

// TestRegistry_Persistence verifies data survives process restart.
func TestRegistry_Persistence(t *testing.T) {
	dir := t.TempDir()

	// Create registry and add nodes.
	reg1, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	reg1.AddNode(LegacyNode{Name: "persist-01", Role: LegacyRoleRelay, Platform: "linux"})
	reg1.AddNode(LegacyNode{Name: "persist-02", Role: LegacyRoleExit, Platform: "darwin"})

	// "Restart" — create new registry from same dir.
	reg2, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry after restart: %v", err)
	}

	if reg2.NodeCount() != 2 {
		t.Errorf("after restart: expected 2 nodes, got %d", reg2.NodeCount())
	}

	node, err := reg2.GetNode("persist-01")
	if err != nil {
		t.Fatalf("GetNode after restart: %v", err)
	}
	if node.Role != LegacyRoleRelay {
		t.Errorf("role after restart = %q, want 'relay'", node.Role)
	}
}

// TestRegistry_AtomicWrite verifies the save uses atomic rename.
func TestRegistry_AtomicWrite(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	reg.AddNode(LegacyNode{Name: "atomic-test", Role: LegacyRoleClient, Platform: "linux"})

	// The .tmp file should NOT exist after a successful save.
	tmpPath := filepath.Join(dir, RegistryFileName+".tmp")
	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Error("temp file should not exist after successful atomic write")
	}

	// The registry file should exist.
	regPath := filepath.Join(dir, RegistryFileName)
	if _, err := os.Stat(regPath); err != nil {
		t.Errorf("registry file should exist: %v", err)
	}
}

// TestRegistry_FilePermissions verifies registry file has restricted permissions.
func TestRegistry_FilePermissions(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	reg.AddNode(LegacyNode{Name: "perms-test", Role: LegacyRoleClient, Platform: "linux"})

	info, err := os.Stat(filepath.Join(dir, RegistryFileName))
	if err != nil {
		t.Fatalf("stat registry: %v", err)
	}
	if info.Mode().Perm() != FilePermission {
		t.Errorf("registry perm = %o, want %o", info.Mode().Perm(), FilePermission)
	}
}

// TestRegistry_AllRoles verifies all valid roles are accepted.
func TestRegistry_AllRoles(t *testing.T) {
	dir := t.TempDir()
	reg, err := NewRegistry(dir)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	roles := []LegacyNodeRole{LegacyRoleClient, LegacyRoleRelay, LegacyRoleExit, LegacyRoleObserver, LegacyRoleAdmin}
	for i, role := range roles {
		name := "role-test-" + string(rune('A'+i))
		err := reg.AddNode(LegacyNode{Name: name, Role: role, Platform: "linux"})
		if err != nil {
			t.Errorf("AddNode with role %s failed: %v", role, err)
		}
	}

	if reg.NodeCount() != 5 {
		t.Errorf("expected 5 nodes (one per role), got %d", reg.NodeCount())
	}
}
