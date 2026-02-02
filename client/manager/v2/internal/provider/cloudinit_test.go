package provider

import (
	"strings"
	"testing"
)

func TestGenerateCloudInit(t *testing.T) {
	tests := []struct {
		name    string
		cfg     CloudInitConfig
		wantIn  []string // strings that should be in output
		wantOut []string // strings that should NOT be in output
	}{
		{
			name: "exit node",
			cfg: CloudInitConfig{
				NodeName: "exit-nyc3-01",
				NodeRole: "exit",
				Region:   "nyc3",
			},
			wantIn: []string{
				"#cloud-config",
				"meshx-exit-linux-amd64",              // Native binary name
				"name: exit-nyc3-01",                   // Config node name
				"role: exit",                          // Config role
				"region: nyc3",                        // Config region
				"waiting_for_activation: true",        // Waiting for enrollment
				"enabled: false",                      // Disabled until activated
				"/usr/local/bin/meshx-exit",           // Binary install path
				"/etc/meshx/config.yaml",              // Config file
				"/etc/systemd/system/meshx.service",   // Systemd service
				"systemctl daemon-reload",             // Systemd reload
				"WantedBy=multi-user.target",          // Systemd install target
				"sha256sum",                           // Checksum verification
				"manifest.json",                       // Manifest download
				"supabase.co/storage",                 // S3 URL
				".cloud-init-complete",                // Completion marker
			},
			wantOut: []string{
				"meshx-relay-linux",                   // Should not have relay binary
				"docker",                              // No Docker
				"get.docker.com",                      // No Docker install
			},
		},
		{
			name: "relay node",
			cfg: CloudInitConfig{
				NodeName: "relay-ams3-02",
				NodeRole: "relay",
				Region:   "ams3",
			},
			wantIn: []string{
				"#cloud-config",
				"meshx-relay-linux-amd64",             // Native binary name
				"name: relay-ams3-02",                 // Config node name
				"role: relay",                         // Config role
				"region: ams3",                        // Config region
				"waiting_for_activation: true",        // Waiting for enrollment
				"enabled: false",                      // Disabled until activated
				"/usr/local/bin/meshx-relay",          // Binary install path
			},
			wantOut: []string{
				"meshx-exit-linux",                    // Should not have exit binary
				"docker",                              // No Docker
			},
		},
		{
			name: "custom version",
			cfg: CloudInitConfig{
				NodeName:      "relay-test-01",
				NodeRole:      "relay",
				Region:        "test",
				BinaryVersion: "v1.2.3",
			},
			wantIn: []string{
				"v1.2.3",                              // Custom version
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GenerateCloudInit(tt.cfg)

			// Check required strings are present
			for _, want := range tt.wantIn {
				if !strings.Contains(got, want) {
					t.Errorf("GenerateCloudInit() missing expected string %q", want)
				}
			}

			// Check unwanted strings are absent
			for _, notWant := range tt.wantOut {
				if strings.Contains(got, notWant) {
					t.Errorf("GenerateCloudInit() contains unwanted string %q", notWant)
				}
			}

			// Verify it starts with cloud-config header
			if !strings.HasPrefix(got, "#cloud-config") {
				t.Error("GenerateCloudInit() should start with #cloud-config")
			}
		})
	}
}

func TestGenerateCloudInitWithCustomScript(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test-node",
		NodeRole: "exit",
		Region:   "nyc1",
	}

	t.Run("empty custom script", func(t *testing.T) {
		got := GenerateCloudInitWithCustomScript(cfg, "")
		base := GenerateCloudInit(cfg)
		if got != base {
			t.Error("Empty custom script should return base cloud-init")
		}
	})

	t.Run("whitespace custom script", func(t *testing.T) {
		got := GenerateCloudInitWithCustomScript(cfg, "   \n\t  ")
		base := GenerateCloudInit(cfg)
		if got != base {
			t.Error("Whitespace-only custom script should return base cloud-init")
		}
	})

	t.Run("shell script custom", func(t *testing.T) {
		customScript := "echo 'hello world'\napt-get install -y htop"
		got := GenerateCloudInitWithCustomScript(cfg, customScript)

		if !strings.Contains(got, "#cloud-config") {
			t.Error("Should contain cloud-config header")
		}
		if !strings.Contains(got, "User custom script") {
			t.Error("Should contain user custom script marker")
		}
		if !strings.Contains(got, "hello world") {
			t.Error("Should contain custom script content")
		}
		if !strings.Contains(got, "htop") {
			t.Error("Should contain custom script content")
		}
	})

	t.Run("cloud-config custom is commented", func(t *testing.T) {
		customScript := "#cloud-config\npackages:\n  - nginx"
		got := GenerateCloudInitWithCustomScript(cfg, customScript)

		// The custom cloud-config should be commented out
		if !strings.Contains(got, "# #cloud-config") || !strings.Contains(got, "# packages:") {
			t.Error("Custom cloud-config should be commented out")
		}
	})
}

func TestCloudInitBinaryDownload(t *testing.T) {
	tests := []struct {
		role       string
		wantBinary string
	}{
		{"exit", "meshx-exit-linux-amd64"},
		{"relay", "meshx-relay-linux-amd64"},
	}

	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			cfg := CloudInitConfig{
				NodeName: "test-node",
				NodeRole: tt.role,
				Region:   "test",
			}
			got := GenerateCloudInit(cfg)

			if !strings.Contains(got, tt.wantBinary) {
				t.Errorf("Expected binary %q not found in cloud-init", tt.wantBinary)
			}
		})
	}
}

func TestCloudInitServiceConfig(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test-exit-01",
		NodeRole: "exit",
		Region:   "nyc3",
	}
	got := GenerateCloudInit(cfg)

	// Check systemd service has required components for native binary
	requiredServiceParts := []string{
		"[Unit]",
		"[Service]",
		"[Install]",
		"After=network-online.target",
		"Wants=network-online.target",
		"Type=simple",
		"Restart=always",
		"ExecStart=/usr/local/bin/meshx-exit",
		"--config /etc/meshx/config.yaml",
		"--health 127.0.0.1:8080",
		"--metrics 127.0.0.1:9090",
		"StandardOutput=journal",
		"SyslogIdentifier=meshx",
	}

	for _, part := range requiredServiceParts {
		if !strings.Contains(got, part) {
			t.Errorf("Service config missing required part: %q", part)
		}
	}

	// Ensure Docker is NOT used
	if strings.Contains(got, "docker.service") {
		t.Error("Service should not depend on docker.service")
	}
	if strings.Contains(got, "/usr/bin/docker") {
		t.Error("Service should not use docker command")
	}
}

func TestCloudInitConfigYAML(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "my-test-node",
		NodeRole: "relay",
		Region:   "lon1",
	}
	got := GenerateCloudInit(cfg)

	// Check config.yaml structure
	requiredConfigParts := []string{
		"node:",
		"name: my-test-node",
		"role: relay",
		"region: lon1",
		"waiting_for_activation: true",
		"enabled: false",
		"health:",
		"addr: 127.0.0.1:8080",
		"metrics:",
		"addr: 127.0.0.1:9090",
	}

	for _, part := range requiredConfigParts {
		if !strings.Contains(got, part) {
			t.Errorf("Config YAML missing required part: %q", part)
		}
	}
}

func TestCloudInitPackages(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test",
		NodeRole: "exit",
		Region:   "test",
	}
	got := GenerateCloudInit(cfg)

	// Check required packages for native binary deployment
	requiredPackages := []string{
		"curl",
		"jq",
		"ca-certificates",
	}

	for _, pkg := range requiredPackages {
		if !strings.Contains(got, pkg) {
			t.Errorf("Cloud-init missing required package: %q", pkg)
		}
	}

	// Docker-related packages should NOT be present
	unwantedPackages := []string{
		"apt-transport-https",  // Only needed for Docker repo
		"gnupg",                // Only needed for Docker GPG key
	}

	for _, pkg := range unwantedPackages {
		if strings.Contains(got, pkg) {
			t.Errorf("Cloud-init should not contain Docker-related package: %q", pkg)
		}
	}
}

func TestCloudInitChecksumVerification(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName:      "test",
		NodeRole:      "exit",
		Region:        "test",
		BinaryVersion: "latest",
	}
	got := GenerateCloudInit(cfg)

	// Check for SHA256 checksum verification
	checksumParts := []string{
		"manifest.json",
		"sha256sum",
		"EXPECTED_SHA",
		"ACTUAL_SHA",
		"SHA256 mismatch",
	}

	for _, part := range checksumParts {
		if !strings.Contains(got, part) {
			t.Errorf("Cloud-init missing checksum verification part: %q", part)
		}
	}
}

func TestCloudInitDefaults(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test",
		NodeRole: "exit",
		Region:   "test",
		// Leave other fields empty to test defaults
	}
	got := GenerateCloudInit(cfg)

	// Check default values are applied
	defaults := []string{
		"latest",                   // Default binary version
		"supabase.co/storage",      // Default S3 URL
		"127.0.0.1:8080",           // Default health addr
		"127.0.0.1:9090",           // Default metrics addr
	}

	for _, d := range defaults {
		if !strings.Contains(got, d) {
			t.Errorf("Cloud-init missing default value: %q", d)
		}
	}
}

func TestCloudInitCompletionMarker(t *testing.T) {
	cfg := CloudInitConfig{
		NodeName: "test",
		NodeRole: "exit",
		Region:   "test",
	}
	got := GenerateCloudInit(cfg)

	// Check for completion marker
	if !strings.Contains(got, ".cloud-init-complete") {
		t.Error("Cloud-init should create completion marker file")
	}
	if !strings.Contains(got, "/var/lib/meshx/.cloud-init-complete") {
		t.Error("Cloud-init should create marker in /var/lib/meshx/")
	}
}
