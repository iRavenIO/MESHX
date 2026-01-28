package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// --- env_test ---

func TestDetectPlatform_ReturnsKnownPlatform(t *testing.T) {
	p := DetectPlatform()
	switch p {
	case PlatformLinux, PlatformMacOS, PlatformWindows:
		// expected in CI/local
	default:
		t.Logf("platform %q is not a standard desktop platform — test may run in unusual env", p)
	}
}

func TestValidatePlatform_ClientAllowsAll(t *testing.T) {
	platforms := []Platform{PlatformLinux, PlatformMacOS, PlatformWindows, PlatformAndroid, PlatformIOS}
	for _, p := range platforms {
		if err := ValidatePlatform(p, RoleClient); err != nil {
			t.Errorf("client should be allowed on %s, got error: %v", p, err)
		}
	}
}

func TestValidatePlatform_RelayRejectsMobile(t *testing.T) {
	for _, p := range []Platform{PlatformAndroid, PlatformIOS} {
		if err := ValidatePlatform(p, RoleRelay); err == nil {
			t.Errorf("relay on %s should be rejected", p)
		}
	}
}

func TestValidatePlatform_ExitRejectsMobile(t *testing.T) {
	for _, p := range []Platform{PlatformAndroid, PlatformIOS} {
		if err := ValidatePlatform(p, RoleExit); err == nil {
			t.Errorf("exit on %s should be rejected", p)
		}
	}
}

func TestValidatePlatform_AdminRequiresDesktop(t *testing.T) {
	for _, p := range []Platform{PlatformAndroid, PlatformIOS} {
		if err := ValidatePlatform(p, RoleAdmin); err == nil {
			t.Errorf("admin on %s should be rejected", p)
		}
	}
	// Desktop platforms should pass.
	for _, p := range []Platform{PlatformLinux, PlatformMacOS, PlatformWindows} {
		if err := ValidatePlatform(p, RoleAdmin); err != nil {
			t.Errorf("admin on %s should be allowed, got: %v", p, err)
		}
	}
}

func TestValidatePlatform_UnknownRoleRejected(t *testing.T) {
	if err := ValidatePlatform(PlatformLinux, ClientRole("unknown")); err == nil {
		t.Error("unknown role should be rejected")
	}
}

func TestIsMobilePlatform(t *testing.T) {
	if !IsMobilePlatform(PlatformAndroid) {
		t.Error("Android should be mobile")
	}
	if !IsMobilePlatform(PlatformIOS) {
		t.Error("iOS should be mobile")
	}
	if IsMobilePlatform(PlatformLinux) {
		t.Error("Linux should not be mobile")
	}
}

func TestIsDesktopPlatform(t *testing.T) {
	if !IsDesktopPlatform(PlatformLinux) {
		t.Error("Linux should be desktop")
	}
	if !IsDesktopPlatform(PlatformMacOS) {
		t.Error("macOS should be desktop")
	}
	if !IsDesktopPlatform(PlatformWindows) {
		t.Error("Windows should be desktop")
	}
	if IsDesktopPlatform(PlatformAndroid) {
		t.Error("Android should not be desktop")
	}
}

func TestValidateEnvironment_ReturnsResult(t *testing.T) {
	result := ValidateEnvironment(RoleClient)
	if result == nil {
		t.Fatal("ValidateEnvironment returned nil")
	}
	if result.Platform == "" {
		t.Error("platform should be detected")
	}
	if result.Arch == "" {
		t.Error("arch should be detected")
	}
	// Client on any desktop should be valid.
	if IsDesktopPlatform(result.Platform) && !result.IsValid {
		t.Errorf("client on desktop %s should be valid, errors: %v", result.Platform, result.Errors)
	}
}

// --- layout_test ---

func TestLayoutForRole_ClientLayout(t *testing.T) {
	layout := LayoutForRole("/tmp/test", RoleClient)
	if layout.Base != "/tmp/test" {
		t.Error("base dir mismatch")
	}
	if layout.KeystoreDir == "" {
		t.Error("client should have keystore dir")
	}
	if layout.AuditDir != "" {
		t.Error("client should not have audit dir")
	}
}

func TestLayoutForRole_ExitLayout(t *testing.T) {
	layout := LayoutForRole("/tmp/test", RoleExit)
	if layout.AuditDir == "" {
		t.Error("exit should have audit dir")
	}
	// Exit must have audit integrity subdir.
	hasIntegrity := false
	for _, d := range layout.Dirs {
		if d.Path == "audit/integrity" {
			hasIntegrity = true
			break
		}
	}
	if !hasIntegrity {
		t.Error("exit layout must include audit/integrity directory")
	}
}

func TestLayoutForRole_AdminLayout(t *testing.T) {
	layout := LayoutForRole("/tmp/test", RoleAdmin)
	if layout.KeystoreDir != "" {
		t.Error("admin should not have keystore dir (keys on YubiKey)")
	}
	hasArtifacts := false
	for _, d := range layout.Dirs {
		if d.Path == "artifacts" {
			hasArtifacts = true
			break
		}
	}
	if !hasArtifacts {
		t.Error("admin layout must include artifacts directory")
	}
}

func TestCreateLayout_CreatesDirectories(t *testing.T) {
	base := t.TempDir()
	layout := LayoutForRole(base, RoleRelay)

	if err := CreateLayout(layout); err != nil {
		t.Fatalf("CreateLayout failed: %v", err)
	}

	// Verify all directories exist.
	for _, dir := range layout.Dirs {
		fullPath := filepath.Join(base, dir.Path)
		info, err := os.Stat(fullPath)
		if err != nil {
			t.Errorf("directory %s not created: %v", dir.Path, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s exists but is not a directory", dir.Path)
		}
		if info.Mode().Perm() != dir.Permissions {
			t.Errorf("%s has permissions %o, expected %o", dir.Path, info.Mode().Perm(), dir.Permissions)
		}
	}
}

func TestCreateLayout_IdempotentOnCorrectLayout(t *testing.T) {
	base := t.TempDir()
	layout := LayoutForRole(base, RoleClient)

	// First creation.
	if err := CreateLayout(layout); err != nil {
		t.Fatalf("first CreateLayout failed: %v", err)
	}

	// Second creation should succeed (idempotent).
	if err := CreateLayout(layout); err != nil {
		t.Fatalf("second CreateLayout failed (should be idempotent): %v", err)
	}
}

func TestCreateLayout_RejectsPermissionMismatch(t *testing.T) {
	base := t.TempDir()
	layout := LayoutForRole(base, RoleClient)

	// Create one directory with wrong permissions.
	wrongPath := filepath.Join(base, "bin")
	if err := os.MkdirAll(wrongPath, 0777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(wrongPath, 0777)

	// CreateLayout should fail due to permission mismatch.
	err := CreateLayout(layout)
	if err == nil {
		t.Error("CreateLayout should reject permission mismatch on existing directory")
	}
}

func TestVerifyLayout_SucceedsOnCorrectLayout(t *testing.T) {
	base := t.TempDir()
	layout := LayoutForRole(base, RoleRelay)

	CreateLayout(layout)

	if err := VerifyLayout(layout); err != nil {
		t.Errorf("VerifyLayout on correct layout failed: %v", err)
	}
}

func TestVerifyLayout_DetectsMissingDirectory(t *testing.T) {
	base := t.TempDir()
	layout := LayoutForRole(base, RoleRelay)

	// Don't create layout — verify should fail.
	if err := VerifyLayout(layout); err == nil {
		t.Error("VerifyLayout should detect missing directories")
	}
}

// --- state_test ---

func TestInstallerState_String(t *testing.T) {
	states := map[InstallerState]string{
		StateInit:      "INIT",
		StatePreflight: "PREFLIGHT",
		StateLayout:    "LAYOUT",
		StateStoreInit: "STORE_INIT",
		StateComplete:  "COMPLETE",
		StateFailed:    "FAILED",
	}
	for state, expected := range states {
		if state.String() != expected {
			t.Errorf("state %d should be %q, got %q", state, expected, state.String())
		}
	}
}

func TestInstallerRecord_TransitionForward(t *testing.T) {
	record := NewInstallerRecord(RoleClient, PlatformLinux, "/tmp/test")

	transitions := []InstallerState{StatePreflight, StateLayout, StateStoreInit, StateComplete}
	for _, next := range transitions {
		if err := record.TransitionTo(next); err != nil {
			t.Errorf("transition to %s failed: %v", next, err)
		}
	}

	if record.State != StateComplete {
		t.Errorf("expected COMPLETE, got %s", record.State)
	}
}

func TestInstallerRecord_TransitionToFailedFromAnyState(t *testing.T) {
	for _, startState := range []InstallerState{StateInit, StatePreflight, StateLayout, StateStoreInit} {
		record := &InstallerRecord{State: startState}
		if err := record.TransitionTo(StateFailed); err != nil {
			t.Errorf("transition from %s to FAILED should always succeed, got: %v", startState, err)
		}
		if record.State != StateFailed {
			t.Errorf("expected FAILED after transition, got %s", record.State)
		}
	}
}

func TestInstallerRecord_InvalidTransitionRejected(t *testing.T) {
	record := NewInstallerRecord(RoleClient, PlatformLinux, "/tmp/test")
	// Try to skip directly to COMPLETE from INIT.
	if err := record.TransitionTo(StateComplete); err == nil {
		t.Error("skipping stages should be rejected")
	}
}

func TestInstallerRecord_SaveAndLoad(t *testing.T) {
	metaDir := t.TempDir()
	record := NewInstallerRecord(RoleRelay, PlatformMacOS, "/tmp/relay")
	record.TransitionTo(StatePreflight)
	record.RecordStage(StatePreflight, time.Now(), time.Now(), true, "")
	record.MarkComplete()

	if err := record.Save(metaDir); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := LoadInstallerRecord(metaDir)
	if err != nil {
		t.Fatalf("LoadInstallerRecord failed: %v", err)
	}

	if loaded.Role != RoleRelay {
		t.Errorf("role mismatch: got %s", loaded.Role)
	}
	if loaded.State != StateComplete {
		t.Errorf("state mismatch: got %s", loaded.State)
	}
	if len(loaded.Stages) != 1 {
		t.Errorf("expected 1 stage record, got %d", len(loaded.Stages))
	}
}

func TestInstallerRecord_VersionMismatchRejected(t *testing.T) {
	metaDir := t.TempDir()

	// Write a record with wrong version.
	badRecord := map[string]interface{}{
		"version": 999,
		"state":   0,
		"role":    "client",
	}
	data, _ := json.Marshal(badRecord)
	os.WriteFile(filepath.Join(metaDir, "installer_state.json"), data, 0600)

	_, err := LoadInstallerRecord(metaDir)
	if err == nil {
		t.Error("version mismatch should be rejected")
	}
}

// --- installer_test ---

func TestInstall_ClientDryRun(t *testing.T) {
	base := t.TempDir()

	result := Install(&InstallConfig{
		Role:    RoleClient,
		BaseDir: base,
		DryRun:  true,
	})

	if !result.Success {
		t.Fatalf("dry run should succeed, errors: %v", result.Errors)
	}
	if len(result.CreatedDirs) == 0 {
		t.Error("dry run should report directories that would be created")
	}
	// Dry run should not create directories.
	for _, dir := range result.CreatedDirs {
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("dry run created %s — should not modify filesystem", dir)
		}
	}
}

func TestInstall_ClientRealInstall(t *testing.T) {
	base := t.TempDir()

	result := Install(&InstallConfig{
		Role:    RoleClient,
		BaseDir: base,
		DryRun:  false,
	})

	if !result.Success {
		t.Fatalf("install failed, errors: %v", result.Errors)
	}

	// Verify layout is intact.
	if err := VerifyInstallation(base, RoleClient); err != nil {
		t.Errorf("VerifyInstallation after install failed: %v", err)
	}

	// Verify installer record was persisted.
	layout := LayoutForRole(base, RoleClient)
	_, err := LoadInstallerRecord(layout.MetaDir)
	if err != nil {
		t.Errorf("installer record not persisted: %v", err)
	}

	// Verify store sentinel exists.
	sentinel := filepath.Join(layout.StoreDir, ".initialized")
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("store sentinel not created: %v", err)
	}
}

func TestInstall_RelayRealInstall(t *testing.T) {
	base := t.TempDir()

	result := Install(&InstallConfig{
		Role:    RoleRelay,
		BaseDir: base,
		DryRun:  false,
	})

	if !result.Success {
		t.Fatalf("relay install failed, errors: %v", result.Errors)
	}

	// Relay should have audit dir.
	layout := LayoutForRole(base, RoleRelay)
	if layout.AuditDir == "" {
		t.Error("relay layout missing audit dir")
	}
	info, err := os.Stat(layout.AuditDir)
	if err != nil {
		t.Errorf("relay audit dir not created: %v", err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("relay audit dir permissions: %o, expected 0700", info.Mode().Perm())
	}
}

func TestInstall_ExitHasMandatoryAuditIntegrity(t *testing.T) {
	base := t.TempDir()

	result := Install(&InstallConfig{
		Role:    RoleExit,
		BaseDir: base,
		DryRun:  false,
	})

	if !result.Success {
		t.Fatalf("exit install failed, errors: %v", result.Errors)
	}

	// Exit must have audit/integrity directory.
	integrityDir := filepath.Join(base, "audit", "integrity")
	info, err := os.Stat(integrityDir)
	if err != nil {
		t.Fatalf("exit audit/integrity dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("audit/integrity must be a directory")
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("audit/integrity permissions: %o, expected 0700", info.Mode().Perm())
	}
}

func TestInstall_AdminNoKeystore(t *testing.T) {
	base := t.TempDir()

	result := Install(&InstallConfig{
		Role:    RoleAdmin,
		BaseDir: base,
		DryRun:  false,
	})

	if !result.Success {
		t.Fatalf("admin install failed, errors: %v", result.Errors)
	}

	// Admin should NOT have keystore (keys live on YubiKey).
	layout := LayoutForRole(base, RoleAdmin)
	if layout.KeystoreDir != "" {
		t.Error("admin layout should not have keystore dir")
	}
	keystorePath := filepath.Join(base, "keystore")
	if _, err := os.Stat(keystorePath); err == nil {
		t.Error("admin install should not create keystore directory")
	}
}

func TestInstall_IdempotentOnRerun(t *testing.T) {
	base := t.TempDir()

	// First install.
	result1 := Install(&InstallConfig{Role: RoleClient, BaseDir: base})
	if !result1.Success {
		t.Fatalf("first install failed: %v", result1.Errors)
	}

	// Second install (same config) — should succeed without error.
	result2 := Install(&InstallConfig{Role: RoleClient, BaseDir: base})
	if !result2.Success {
		t.Fatalf("second install (re-run) failed: %v", result2.Errors)
	}
}

func TestInstall_NoAuthorityCreated(t *testing.T) {
	base := t.TempDir()

	Install(&InstallConfig{Role: RoleClient, BaseDir: base})

	// Verify: no artifact files exist in store.
	stagedDir := filepath.Join(base, "store", "staged")
	entries, err := os.ReadDir(stagedDir)
	if err != nil {
		t.Fatalf("cannot read staged dir: %v", err)
	}
	if len(entries) != 0 {
		t.Error("installer must not create any staged artifacts — authority flows only through admin-signed artifacts")
	}

	activatedDir := filepath.Join(base, "store", "activated")
	entries, err = os.ReadDir(activatedDir)
	if err != nil {
		t.Fatalf("cannot read activated dir: %v", err)
	}
	if len(entries) != 0 {
		t.Error("installer must not create any activated artifacts")
	}
}

func TestInstall_StoreSentinelContent(t *testing.T) {
	base := t.TempDir()

	Install(&InstallConfig{Role: RoleRelay, BaseDir: base})

	sentinel := filepath.Join(base, "store", ".initialized")
	data, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatalf("cannot read sentinel: %v", err)
	}

	// Sentinel should be valid JSON.
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("sentinel is not valid JSON: %v", err)
	}

	if parsed["version"].(float64) != 1 {
		t.Error("sentinel version should be 1")
	}
	if parsed["installer"] != "meshx-installer" {
		t.Error("sentinel should identify installer")
	}
}
