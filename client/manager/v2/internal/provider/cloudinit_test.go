package provider

import (
	"strings"
	"testing"
)

func TestGenerateCloudInit(t *testing.T) {
	tests := []struct {
		name     string
		cfg      CloudInitConfig
		wantIn   []string // strings that should be in output
		wantOut  []string // strings that should NOT be in output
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
				"koushamad/meshx-exit:latest",
				"name: exit-nyc3-01",
				"role: exit",
				"region: nyc3",
				"waiting_for_activation: true",
				"enabled: false",
				"get.docker.com", // Docker install script
				"systemctl enable docker",
				"systemctl start docker",
				"docker pull",
				"/etc/meshx/config.yaml",
				"/etc/systemd/system/meshx.service",
				"systemctl daemon-reload",
				"WantedBy=multi-user.target",
			},
			wantOut: []string{
				"meshx-relay",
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
				"koushamad/meshx-relay:latest",
				"name: relay-ams3-02",
				"role: relay",
				"region: ams3",
				"waiting_for_activation: true",
				"enabled: false",
			},
			wantOut: []string{
				"meshx-exit",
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

func TestCloudInitDockerImage(t *testing.T) {
	tests := []struct {
		role      string
		wantImage string
	}{
		{"exit", "koushamad/meshx-exit:latest"},
		{"relay", "koushamad/meshx-relay:latest"},
	}

	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			cfg := CloudInitConfig{
				NodeName: "test-node",
				NodeRole: tt.role,
				Region:   "test",
			}
			got := GenerateCloudInit(cfg)

			if !strings.Contains(got, tt.wantImage) {
				t.Errorf("Expected image %q not found in cloud-init", tt.wantImage)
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

	// Check systemd service has required components
	requiredServiceParts := []string{
		"[Unit]",
		"[Service]",
		"[Install]",
		"After=network-online.target docker.service",
		"Requires=docker.service",
		"Type=simple",
		"Restart=always",
		"ExecStart=/usr/bin/docker run",
		"ExecStop=/usr/bin/docker stop",
		"--network host",
		"--cap-add NET_ADMIN",
		"-v /etc/meshx:/etc/meshx",
	}

	for _, part := range requiredServiceParts {
		if !strings.Contains(got, part) {
			t.Errorf("Service config missing required part: %q", part)
		}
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

	// Check required packages
	requiredPackages := []string{
		"apt-transport-https",
		"ca-certificates",
		"curl",
		"gnupg",
	}

	for _, pkg := range requiredPackages {
		if !strings.Contains(got, pkg) {
			t.Errorf("Cloud-init missing required package: %q", pkg)
		}
	}
}
