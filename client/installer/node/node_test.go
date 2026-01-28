package node

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/iRavenIO/MESHX/client/installer"
)

// --- node_test ---

func TestInstallNode_ClientSuccess(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleClient,
		BaseDir: base,
	})

	if !result.Success {
		t.Fatalf("client node install failed: %s", result.Error)
	}
	if result.CurrentState != StateUnconfigured {
		t.Errorf("expected UNCONFIGURED, got %s", result.CurrentState)
	}
	if result.NodeStatePath == "" {
		t.Error("node state path should be set")
	}
}

func TestInstallNode_RelaySuccess(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleRelay,
		BaseDir: base,
	})

	if !result.Success {
		t.Fatalf("relay node install failed: %s", result.Error)
	}
	if result.CurrentState != StateUnconfigured {
		t.Errorf("expected UNCONFIGURED, got %s", result.CurrentState)
	}

	// Relay should have audit directory.
	auditDir := filepath.Join(base, "audit")
	if _, err := os.Stat(auditDir); err != nil {
		t.Error("relay should have audit directory")
	}
}

func TestInstallNode_ExitAuditWiring(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleExit,
		BaseDir: base,
	})

	if !result.Success {
		t.Fatalf("exit node install failed: %s", result.Error)
	}

	// Exit must have audit config with fail-closed mode.
	auditConfigPath := filepath.Join(base, "audit", "audit_config.json")
	data, err := os.ReadFile(auditConfigPath)
	if err != nil {
		t.Fatalf("exit audit config not created: %v", err)
	}

	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("audit config is not valid JSON: %v", err)
	}

	if config["mode"] != "fail_closed" {
		t.Error("exit audit mode must be fail_closed")
	}
	if config["fail_on_write"] != true {
		t.Error("exit must fail on audit write failure")
	}
}

func TestInstallNode_ExitAuditIntegrityDir(t *testing.T) {
	base := t.TempDir()

	InstallNode(&NodeInstallConfig{
		Role:    installer.RoleExit,
		BaseDir: base,
	})

	integrityDir := filepath.Join(base, "audit", "integrity")
	info, err := os.Stat(integrityDir)
	if err != nil {
		t.Fatalf("exit audit/integrity dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("audit/integrity must be a directory")
	}
}

func TestInstallNode_ObserverSuccess(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleObserver,
		BaseDir: base,
	})

	if !result.Success {
		t.Fatalf("observer node install failed: %s", result.Error)
	}
	if result.CurrentState != StateUnconfigured {
		t.Errorf("expected UNCONFIGURED, got %s", result.CurrentState)
	}
}

func TestInstallNode_StateFileContent(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleRelay,
		BaseDir: base,
	})
	if !result.Success {
		t.Fatalf("install failed: %s", result.Error)
	}

	// Load and verify state file.
	state, err := LoadNodeState(filepath.Join(base, "meta"))
	if err != nil {
		t.Fatalf("cannot load node state: %v", err)
	}

	if state.State != StateUnconfigured {
		t.Errorf("state should be UNCONFIGURED, got %s", state.State)
	}
	if state.DeclaredRole != "relay" {
		t.Errorf("declared role should be relay, got %s", state.DeclaredRole)
	}
	if state.Note == "" {
		t.Error("note should explain UNCONFIGURED state")
	}
}

func TestInstallNode_NoArtifactsCreated(t *testing.T) {
	base := t.TempDir()

	InstallNode(&NodeInstallConfig{
		Role:    installer.RoleExit,
		BaseDir: base,
	})

	// Verify no artifacts in staged or activated directories.
	for _, subdir := range []string{"store/staged", "store/activated"} {
		dirPath := filepath.Join(base, subdir)
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			t.Fatalf("cannot read %s: %v", subdir, err)
		}
		if len(entries) != 0 {
			t.Errorf("node installer must not create artifacts in %s", subdir)
		}
	}
}

func TestInstallNode_StateFilePermissions(t *testing.T) {
	base := t.TempDir()

	result := InstallNode(&NodeInstallConfig{
		Role:    installer.RoleClient,
		BaseDir: base,
	})
	if !result.Success {
		t.Fatalf("install failed: %s", result.Error)
	}

	info, err := os.Stat(result.NodeStatePath)
	if err != nil {
		t.Fatalf("cannot stat node state file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("node state file permissions: %o, expected 0600", info.Mode().Perm())
	}
}

func TestInstallNode_IdempotentRerun(t *testing.T) {
	base := t.TempDir()

	result1 := InstallNode(&NodeInstallConfig{Role: installer.RoleClient, BaseDir: base})
	if !result1.Success {
		t.Fatalf("first install failed: %s", result1.Error)
	}

	result2 := InstallNode(&NodeInstallConfig{Role: installer.RoleClient, BaseDir: base})
	if !result2.Success {
		t.Fatalf("re-run should succeed (idempotent): %s", result2.Error)
	}
}

// --- service_test ---

func TestRegisterServiceStub_Success(t *testing.T) {
	base := t.TempDir()

	// Create meta directory first.
	os.MkdirAll(filepath.Join(base, "meta"), 0700)

	result := RegisterServiceStub(installer.RoleRelay, base)
	if !result.Success {
		t.Fatalf("service stub registration failed: %s", result.Error)
	}

	if result.Registration == nil {
		t.Fatal("registration should be populated")
	}
	if result.Registration.ConfigPath == "" {
		t.Error("config path should be set")
	}
	if result.Registration.Note == "" {
		t.Error("note should contain manual activation instructions")
	}

	// Config file should exist and be valid JSON.
	data, err := os.ReadFile(result.Registration.ConfigPath)
	if err != nil {
		t.Fatalf("service config not created: %v", err)
	}
	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("service config is not valid JSON: %v", err)
	}

	// Must be marked as stub.
	if config["_stub"] != true {
		t.Error("service config must be marked as stub")
	}
}

func TestRegisterServiceStub_NoAutoStart(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "meta"), 0700)

	result := RegisterServiceStub(installer.RoleExit, base)
	if !result.Success {
		t.Fatalf("failed: %s", result.Error)
	}

	data, _ := os.ReadFile(result.Registration.ConfigPath)
	var config map[string]interface{}
	json.Unmarshal(data, &config)

	// Verify no auto-restart / auto-start depending on platform.
	svcType := DetectServiceType()
	switch svcType {
	case ServiceSystemd:
		svc := config["Service"].(map[string]interface{})
		if svc["Restart"] != "no" {
			t.Error("systemd service must have Restart=no (no auto-restart)")
		}
	case ServiceLaunchd:
		if config["KeepAlive"] != false {
			t.Error("launchd service must have KeepAlive=false")
		}
	case ServiceWindows:
		if config["Start"] != "manual" {
			t.Error("Windows service must have Start=manual")
		}
		if config["Recovery"] != "none" {
			t.Error("Windows service must have Recovery=none")
		}
	}
}

func TestDetectServiceType_ReturnsKnown(t *testing.T) {
	svc := DetectServiceType()
	switch svc {
	case ServiceSystemd, ServiceLaunchd, ServiceWindows:
		// Expected on CI/local.
	default:
		t.Logf("service type %q not recognized — unusual platform", svc)
	}
}

func TestLoadNodeState_VersionMismatch(t *testing.T) {
	metaDir := t.TempDir()

	bad := map[string]interface{}{
		"version": 999,
		"state":   "UNCONFIGURED",
	}
	data, _ := json.Marshal(bad)
	os.WriteFile(filepath.Join(metaDir, "node_state.json"), data, 0600)

	_, err := LoadNodeState(metaDir)
	if err == nil {
		t.Error("version mismatch should be rejected")
	}
}

func TestLoadNodeState_Missing(t *testing.T) {
	metaDir := t.TempDir()
	_, err := LoadNodeState(metaDir)
	if err == nil {
		t.Error("missing state file should produce error")
	}
}
