package provider

import (
	"strings"
	"testing"
)

func TestGenerateCloudInit_ContainsHeader(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "meshx-relay-01",
		Role:     RoleRelay,
		Region:   "fra1",
	}
	ud := GenerateCloudInit(cfg)
	if !strings.HasPrefix(ud, "#cloud-config\n") {
		t.Errorf("expected cloud-config header, got: %q", ud[:40])
	}
	if !strings.Contains(ud, "meshx-relay-01") {
		t.Error("expected node name in userdata")
	}
	if !strings.Contains(ud, "role: relay") {
		t.Error("expected role: relay in node config")
	}
}

func TestGenerateCloudInit_NoAutoActivation(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "meshx-exit-01",
		Role:     RoleExit,
		Region:   "nyc1",
	}
	ud := GenerateCloudInit(cfg)

	// Must NOT contain auto-activation commands.
	if strings.Contains(ud, "meshx-activate") && !strings.Contains(ud, "# Run:") {
		t.Error("userdata should not auto-run meshx-activate")
	}
	if strings.Contains(ud, "status: activated") {
		t.Error("initial status must not be activated")
	}
	if !strings.Contains(ud, "status: waiting_for_activation") {
		t.Error("expected waiting_for_activation status")
	}
}

func TestGenerateCloudInit_ServiceUnit(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test-node",
		Role:     RoleRelay,
		Region:   "lon1",
	}
	ud := GenerateCloudInit(cfg)

	if !strings.Contains(ud, "meshx-client.service") {
		t.Error("expected systemd service file")
	}
	if !strings.Contains(ud, "User=meshx") {
		t.Error("expected non-root service user")
	}
	if !strings.Contains(ud, "Restart=on-failure") {
		t.Error("expected restart policy")
	}
}

func TestGenerateCloudInit_NonRootUser(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "secure-node",
		Role:     RoleExit,
		Region:   "sgp1",
	}
	ud := GenerateCloudInit(cfg)

	if !strings.Contains(ud, "name: meshx") {
		t.Error("expected meshx user creation")
	}
	if !strings.Contains(ud, "lock_passwd: true") {
		t.Error("expected locked password for service user")
	}
}

func TestGenerateCloudInit_CustomVersion(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName:     "versioned-node",
		Role:         RoleRelay,
		Region:       "fra1",
		MeshxVersion: "v0.9.2",
	}
	ud := GenerateCloudInit(cfg)

	if !strings.Contains(ud, "/v0.9.2/") {
		t.Error("expected custom version in download URL")
	}
}

func TestGenerateCloudInit_DefaultVersion(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "default-ver-node",
		Role:     RoleRelay,
		Region:   "fra1",
	}
	ud := GenerateCloudInit(cfg)

	if !strings.Contains(ud, "/latest/") {
		t.Error("expected 'latest' as default version")
	}
}

func TestGenerateCloudInit_Deterministic(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "det-node",
		Role:     RoleExit,
		Region:   "nyc1",
	}
	ud1 := GenerateCloudInit(cfg)
	ud2 := GenerateCloudInit(cfg)
	if ud1 != ud2 {
		t.Error("GenerateCloudInit is not deterministic")
	}
}

func TestIndentLines(t *testing.T) {
	got := indentLines("line1\nline2\n", 4)
	want := "    line1\n    line2\n    \n"
	if got != want {
		t.Errorf("indentLines:\ngot:  %q\nwant: %q", got, want)
	}
}
