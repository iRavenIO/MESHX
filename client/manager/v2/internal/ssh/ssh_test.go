package ssh

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateKeyPath(t *testing.T) {
	// Test non-existent key
	err := ValidateKeyPath("/nonexistent/key")
	if err != ErrKeyNotFound {
		t.Errorf("expected ErrKeyNotFound, got %v", err)
	}

	// Create a temporary key with wrong permissions
	tmpDir := t.TempDir()
	badKey := filepath.Join(tmpDir, "bad_key")
	if err := os.WriteFile(badKey, []byte("not a real key"), 0644); err != nil {
		t.Fatal(err)
	}

	err = ValidateKeyPath(badKey)
	if err == nil {
		t.Error("expected error for insecure permissions")
	}
}

func TestExpandKeyPath(t *testing.T) {
	home, _ := os.UserHomeDir()

	tests := []struct {
		input    string
		expected string
	}{
		{"~/.ssh/id_rsa", filepath.Join(home, ".ssh/id_rsa")},
		{"/absolute/path", "/absolute/path"},
		{"relative/path", "relative/path"},
	}

	for _, tc := range tests {
		result := ExpandKeyPath(tc.input)
		if result != tc.expected {
			t.Errorf("ExpandKeyPath(%q) = %q, want %q", tc.input, result, tc.expected)
		}
	}
}

func TestKnownHosts(t *testing.T) {
	tmpDir := t.TempDir()
	khPath := filepath.Join(tmpDir, "known_hosts")

	kh, err := NewKnownHosts(khPath)
	if err != nil {
		t.Fatal(err)
	}

	// Test empty
	if kh.Exists("test.example.com") {
		t.Error("expected host not to exist")
	}

	// Add a host
	if err := kh.AddWithOperator("test.example.com", "SHA256:test123", "ssh-ed25519", "testoperator"); err != nil {
		t.Fatal(err)
	}

	// Verify it exists
	if !kh.Exists("test.example.com") {
		t.Error("expected host to exist")
	}

	// Verify fingerprint
	ok, err := kh.Verify("test.example.com", "SHA256:test123")
	if err != nil || !ok {
		t.Errorf("verify failed: ok=%v, err=%v", ok, err)
	}

	// Verify mismatch
	ok, err = kh.Verify("test.example.com", "SHA256:wrong")
	if err != ErrHostKeyMismatch {
		t.Errorf("expected mismatch error, got %v", err)
	}

	// Verify unknown host
	_, err = kh.Verify("unknown.example.com", "SHA256:test")
	if err != ErrHostKeyUnknown {
		t.Errorf("expected unknown error, got %v", err)
	}

	// Test persistence - reload
	kh2, err := NewKnownHosts(khPath)
	if err != nil {
		t.Fatal(err)
	}

	if !kh2.Exists("test.example.com") {
		t.Error("expected host to persist after reload")
	}

	entry := kh2.Get("test.example.com")
	if entry == nil {
		t.Fatal("expected entry")
	}
	if entry.AddedBy != "testoperator" {
		t.Errorf("expected operator 'testoperator', got %q", entry.AddedBy)
	}

	// Test remove
	if err := kh2.Remove("test.example.com"); err != nil {
		t.Fatal(err)
	}

	if kh2.Exists("test.example.com") {
		t.Error("expected host to be removed")
	}
}

func TestGetInstallSteps(t *testing.T) {
	cfg := InstallConfig{
		NodeName: "test-node",
		NodeRole: "relay",
		GitRef:   "v1.0.0",
		UseHTTPS: true,
	}

	steps := GetInstallSteps(cfg)

	// Verify we have all expected steps for Docker-based installation
	expectedSteps := []string{
		"create_directories",
		"set_permissions",
		"install_docker",
		"verify_docker",
		"pull_image",
		"get_image_digest",
		"stop_existing",
		"create_config",
		"create_service",
		"reload_systemd",
		"disable_service",
		"verify_config",
		"verify_image",
		"final_status",
	}

	if len(steps) != len(expectedSteps) {
		t.Errorf("expected %d steps, got %d", len(expectedSteps), len(steps))
	}

	for i, expected := range expectedSteps {
		if i < len(steps) && steps[i].Name != expected {
			t.Errorf("step %d: expected %q, got %q", i, expected, steps[i].Name)
		}
	}

	// Verify Docker image pull command
	for _, step := range steps {
		if step.Name == "pull_image" {
			if !contains(step.Command, "docker pull") {
				t.Error("expected docker pull command")
			}
			if !contains(step.Command, "meshx-relay") {
				t.Error("expected meshx-relay image for relay role")
			}
		}
	}

	// Verify config contains waiting_for_activation
	for _, step := range steps {
		if step.Name == "create_config" {
			if !contains(step.Command, "waiting_for_activation: true") {
				t.Error("expected waiting_for_activation in config")
			}
		}
	}

	// Verify service is disabled
	found := false
	for _, step := range steps {
		if step.Name == "disable_service" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected disable_service step")
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsHelper(s, substr))
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
