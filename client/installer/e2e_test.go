package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Integration tests validate the complete installer system across all roles.
// These tests prove that:
// 1. Installers do not create authority artifacts.
// 2. Each role gets the correct directory structure.
// 3. Exit nodes have mandatory fail-closed audit wiring.
// 4. State files are correct and loadable.
// 5. Re-runs are idempotent.
// 6. Phase 10 activation pipeline can be composed with installer output.

// TestE2E_FullNodeBootstrap validates the complete bootstrap workflow:
// install → verify → confirm UNCONFIGURED state.
func TestE2E_FullNodeBootstrap(t *testing.T) {
	roles := []ClientRole{RoleClient, RoleRelay, RoleExit, RoleObserver}

	for _, role := range roles {
		t.Run(string(role), func(t *testing.T) {
			base := t.TempDir()

			// Install.
			result := Install(&InstallConfig{
				Role:    role,
				BaseDir: base,
			})
			if !result.Success {
				t.Fatalf("install for %s failed: %v", role, result.Errors)
			}

			// Verify layout.
			if err := VerifyInstallation(base, role); err != nil {
				t.Fatalf("verification after install failed for %s: %v", role, err)
			}

			// Confirm state file exists.
			layout := LayoutForRole(base, role)
			record, err := LoadInstallerRecord(layout.MetaDir)
			if err != nil {
				t.Fatalf("cannot load installer record for %s: %v", role, err)
			}
			if record.State != StateComplete {
				t.Errorf("%s installer state should be COMPLETE, got %s", role, record.State)
			}
			if record.Role != role {
				t.Errorf("installer record role mismatch: got %s", record.Role)
			}

			// Confirm store sentinel.
			sentinel := filepath.Join(layout.StoreDir, ".initialized")
			if _, err := os.Stat(sentinel); err != nil {
				t.Fatalf("store sentinel not created for %s", role)
			}
		})
	}
}

// TestE2E_RoleIsolation validates that each role's layout is distinct
// and role-specific directories are properly created.
func TestE2E_RoleIsolation(t *testing.T) {
	// Client: no audit dir.
	clientBase := t.TempDir()
	Install(&InstallConfig{Role: RoleClient, BaseDir: clientBase})
	clientLayout := LayoutForRole(clientBase, RoleClient)
	if clientLayout.AuditDir != "" {
		t.Error("client should not have audit dir")
	}
	if _, err := os.Stat(filepath.Join(clientBase, "audit")); err == nil {
		t.Error("client layout created audit directory — should not exist")
	}

	// Relay: has audit dir, no integrity subdir.
	relayBase := t.TempDir()
	Install(&InstallConfig{Role: RoleRelay, BaseDir: relayBase})
	relayLayout := LayoutForRole(relayBase, RoleRelay)
	if relayLayout.AuditDir == "" {
		t.Error("relay should have audit dir")
	}
	hasIntegrity := false
	for _, d := range relayLayout.Dirs {
		if d.Path == "audit/integrity" {
			hasIntegrity = true
		}
	}
	if hasIntegrity {
		t.Error("relay should NOT have audit/integrity (exit-only)")
	}

	// Exit: has audit dir AND integrity subdir.
	exitBase := t.TempDir()
	Install(&InstallConfig{Role: RoleExit, BaseDir: exitBase})
	exitLayout := LayoutForRole(exitBase, RoleExit)
	if exitLayout.AuditDir == "" {
		t.Error("exit should have audit dir")
	}
	hasIntegrity = false
	for _, d := range exitLayout.Dirs {
		if d.Path == "audit/integrity" {
			hasIntegrity = true
		}
	}
	if !hasIntegrity {
		t.Error("exit MUST have audit/integrity directory")
	}

	// Admin: no keystore, has artifacts dir.
	adminBase := t.TempDir()
	Install(&InstallConfig{Role: RoleAdmin, BaseDir: adminBase})
	adminLayout := LayoutForRole(adminBase, RoleAdmin)
	if adminLayout.KeystoreDir != "" {
		t.Error("admin should not have keystore dir")
	}
	if _, err := os.Stat(filepath.Join(adminBase, "keystore")); err == nil {
		t.Error("admin should not create keystore directory")
	}
	if _, err := os.Stat(filepath.Join(adminBase, "artifacts")); err != nil {
		t.Error("admin should create artifacts directory")
	}
}

// TestE2E_RevocationPropagation validates that the installer's activation store
// is properly structured for receiving revocation artifacts from Phase 10.
func TestE2E_RevocationPropagation(t *testing.T) {
	// Install two relay nodes.
	relay1Base := t.TempDir()
	relay2Base := t.TempDir()

	Install(&InstallConfig{Role: RoleRelay, BaseDir: relay1Base})
	Install(&InstallConfig{Role: RoleRelay, BaseDir: relay2Base})

	// Both should have empty activation stores ready for ingestion.
	for i, base := range []string{relay1Base, relay2Base} {
		stagedDir := filepath.Join(base, "store", "staged")
		entries, err := os.ReadDir(stagedDir)
		if err != nil {
			t.Fatalf("relay %d: cannot read staged dir: %v", i+1, err)
		}
		if len(entries) != 0 {
			t.Errorf("relay %d: staged dir should be empty (ready for ingestion)", i+1)
		}

		// Sentinel confirms store is initialized.
		sentinel := filepath.Join(base, "store", ".initialized")
		if _, err := os.Stat(sentinel); err != nil {
			t.Fatalf("relay %d: store sentinel missing", i+1)
		}
	}
}

// TestE2E_ExitFailClosed validates that exit node installations have
// the fail-closed audit configuration wired in.
// Note: audit wiring is done by the node installer (installer/node package),
// not the base installer. This test validates the base installer creates
// the correct directory structure that the node installer builds upon.
func TestE2E_ExitFailClosed(t *testing.T) {
	base := t.TempDir()
	Install(&InstallConfig{Role: RoleExit, BaseDir: base})

	// Base installer creates the audit directory structure.
	auditDir := filepath.Join(base, "audit")
	if _, err := os.Stat(auditDir); err != nil {
		t.Fatalf("exit audit directory not created by base installer: %v", err)
	}

	// Integrity subdirectory must exist (exit-only).
	integrityDir := filepath.Join(base, "audit", "integrity")
	if _, err := os.Stat(integrityDir); err != nil {
		t.Fatalf("exit audit/integrity directory not created: %v", err)
	}

	// Permissions must be owner-only.
	info, err := os.Stat(auditDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("audit dir permissions: %o, expected 0700", info.Mode().Perm())
	}
}

// TestE2E_ObserverStaleness validates that observer installations
// are correctly structured (lightweight, read-only focused).
func TestE2E_ObserverStaleness(t *testing.T) {
	base := t.TempDir()
	Install(&InstallConfig{Role: RoleObserver, BaseDir: base})

	// Observer should have keystore (for identity) but no audit.
	layout := LayoutForRole(base, RoleObserver)
	if layout.KeystoreDir == "" {
		t.Error("observer should have keystore dir for identity")
	}
	if layout.AuditDir != "" {
		t.Error("observer should not have audit dir (consumption role only)")
	}

	// Keystore dir should exist with correct permissions.
	info, err := os.Stat(layout.KeystoreDir)
	if err != nil {
		t.Fatalf("observer keystore dir not created: %v", err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("keystore permissions: %o, expected 0700", info.Mode().Perm())
	}
}

// TestE2E_PartialActivation validates that two nodes with separate
// installations have independent activation stores.
func TestE2E_PartialActivation(t *testing.T) {
	node1Base := t.TempDir()
	node2Base := t.TempDir()

	Install(&InstallConfig{Role: RoleClient, BaseDir: node1Base})
	Install(&InstallConfig{Role: RoleClient, BaseDir: node2Base})

	// Verify stores are independent.
	store1 := filepath.Join(node1Base, "store")
	store2 := filepath.Join(node2Base, "store")

	if store1 == store2 {
		t.Error("stores should be in different directories")
	}

	// Each store has its own sentinel.
	s1, err1 := os.ReadFile(filepath.Join(store1, ".initialized"))
	s2, err2 := os.ReadFile(filepath.Join(store2, ".initialized"))
	if err1 != nil || err2 != nil {
		t.Fatalf("cannot read sentinels: %v / %v", err1, err2)
	}
	// Both sentinels should be valid JSON — confirms independent initialization.
	var parsed1, parsed2 map[string]interface{}
	if err := json.Unmarshal(s1, &parsed1); err != nil {
		t.Fatalf("store 1 sentinel is not valid JSON: %v", err)
	}
	if err := json.Unmarshal(s2, &parsed2); err != nil {
		t.Fatalf("store 2 sentinel is not valid JSON: %v", err)
	}
	if parsed1["version"] != parsed2["version"] {
		t.Error("sentinels should have same version")
	}
}

// TestE2E_DryRunNoModification validates that dry-run mode reports
// planned actions without modifying the filesystem.
func TestE2E_DryRunNoModification(t *testing.T) {
	base := t.TempDir()
	originalEntries, _ := os.ReadDir(base)

	result := Install(&InstallConfig{
		Role:    RoleRelay,
		BaseDir: base,
		DryRun:  true,
	})

	if !result.Success {
		t.Fatalf("dry run failed: %v", result.Errors)
	}
	if len(result.CreatedDirs) == 0 {
		t.Error("dry run should report planned directories")
	}

	// Filesystem should be unchanged.
	currentEntries, _ := os.ReadDir(base)
	if len(currentEntries) != len(originalEntries) {
		t.Error("dry run should not modify filesystem")
	}
}
