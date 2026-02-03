// Package ssh provides SSH client functionality for remote operations.
package ssh

import (
	"fmt"
	"time"
)

// BinaryUpdateConfig holds configuration for binary update.
type BinaryUpdateConfig struct {
	Role             string // "relay" or "exit"
	NewBinaryPath    string // Local path to new binary
	RemoteBinaryPath string // /usr/local/bin/meshx-{role}
	BackupPath       string // /usr/local/bin/meshx-{role}.bak
	SHA256           string // Expected checksum
}

// GetBinaryUpdateSteps returns SSH steps for updating a node binary.
func GetBinaryUpdateSteps(cfg BinaryUpdateConfig) []ExecStep {
	if cfg.RemoteBinaryPath == "" {
		cfg.RemoteBinaryPath = fmt.Sprintf("/usr/local/bin/meshx-%s", cfg.Role)
	}
	if cfg.BackupPath == "" {
		cfg.BackupPath = cfg.RemoteBinaryPath + ".bak"
	}

	return []ExecStep{
		{
			Name:    "backup_current",
			Command: fmt.Sprintf("cp %s %s 2>/dev/null || true", cfg.RemoteBinaryPath, cfg.BackupPath),
			Timeout: 30 * time.Second,
		},
		{
			Name:    "stop_service",
			Command: "systemctl stop meshx",
			Timeout: 60 * time.Second,
		},
		{
			Name:    "wait_for_stop",
			Command: "sleep 2 && ! pgrep -x meshx-" + cfg.Role,
			Timeout: 30 * time.Second,
		},
		{
			Name:    "create_artifact_dirs",
			Command: "mkdir -p /var/lib/meshx/artifacts/{pending,processed,failed}",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "set_artifact_permissions",
			Command: "chmod 755 /var/lib/meshx/artifacts /var/lib/meshx/artifacts/*",
			Timeout: 10 * time.Second,
		},
		// Binary upload happens between steps via WriteFile
		{
			Name:    "verify_upload",
			Command: "test -f /tmp/meshx-new && chmod 755 /tmp/meshx-new",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "verify_checksum",
			Command: fmt.Sprintf("echo '%s  /tmp/meshx-new' | sha256sum -c -", cfg.SHA256),
			Timeout: 30 * time.Second,
		},
		{
			Name:    "install_binary",
			Command: fmt.Sprintf("mv /tmp/meshx-new %s", cfg.RemoteBinaryPath),
			Timeout: 10 * time.Second,
		},
		{
			Name:    "start_service",
			Command: "systemctl start meshx",
			Timeout: 60 * time.Second,
		},
		{
			Name:    "health_check",
			Command: "sleep 5 && curl -sf http://127.0.0.1:9091/health || curl -sf http://127.0.0.1:8080/health",
			Timeout: 120 * time.Second,
		},
		{
			Name:    "cleanup_backup",
			Command: fmt.Sprintf("rm -f %s", cfg.BackupPath),
			Timeout: 10 * time.Second,
		},
	}
}

// GetRollbackSteps returns SSH steps for rolling back a failed update.
func GetRollbackSteps(cfg BinaryUpdateConfig) []ExecStep {
	if cfg.RemoteBinaryPath == "" {
		cfg.RemoteBinaryPath = fmt.Sprintf("/usr/local/bin/meshx-%s", cfg.Role)
	}
	if cfg.BackupPath == "" {
		cfg.BackupPath = cfg.RemoteBinaryPath + ".bak"
	}

	return []ExecStep{
		{
			Name:    "stop_service",
			Command: "systemctl stop meshx 2>/dev/null || true",
			Timeout: 30 * time.Second,
		},
		{
			Name:    "restore_backup",
			Command: fmt.Sprintf("mv %s %s", cfg.BackupPath, cfg.RemoteBinaryPath),
			Timeout: 10 * time.Second,
		},
		{
			Name:    "start_service",
			Command: "systemctl start meshx",
			Timeout: 60 * time.Second,
		},
	}
}

// GetPreUpdateSteps returns steps to run before uploading the binary.
// These prepare the node for the update.
func GetPreUpdateSteps(cfg BinaryUpdateConfig) []ExecStep {
	if cfg.RemoteBinaryPath == "" {
		cfg.RemoteBinaryPath = fmt.Sprintf("/usr/local/bin/meshx-%s", cfg.Role)
	}
	if cfg.BackupPath == "" {
		cfg.BackupPath = cfg.RemoteBinaryPath + ".bak"
	}

	return []ExecStep{
		{
			Name:    "backup_current",
			Command: fmt.Sprintf("cp %s %s 2>/dev/null || true", cfg.RemoteBinaryPath, cfg.BackupPath),
			Timeout: 30 * time.Second,
		},
		{
			Name:    "stop_service",
			Command: "systemctl stop meshx",
			Timeout: 60 * time.Second,
		},
		{
			Name:    "wait_for_stop",
			Command: "sleep 2 && ! pgrep -x meshx-" + cfg.Role + " || true",
			Timeout: 30 * time.Second,
		},
		{
			Name:    "create_artifact_dirs",
			Command: "mkdir -p /var/lib/meshx/artifacts/{pending,processed,failed}",
			Timeout: 10 * time.Second,
		},
		{
			Name:    "set_artifact_permissions",
			Command: "chmod 777 /var/lib/meshx/artifacts /var/lib/meshx/artifacts/* 2>/dev/null || true",
			Timeout: 10 * time.Second,
		},
	}
}

// GetPostUpdateSteps returns steps to run after uploading the binary.
// These install and start the new version.
func GetPostUpdateSteps(cfg BinaryUpdateConfig) []ExecStep {
	if cfg.RemoteBinaryPath == "" {
		cfg.RemoteBinaryPath = fmt.Sprintf("/usr/local/bin/meshx-%s", cfg.Role)
	}

	steps := []ExecStep{
		{
			Name:    "verify_upload",
			Command: "test -f /tmp/meshx-new && chmod 755 /tmp/meshx-new",
			Timeout: 10 * time.Second,
		},
	}

	// Only add checksum verification if SHA256 is provided
	if cfg.SHA256 != "" {
		steps = append(steps, ExecStep{
			Name:    "verify_checksum",
			Command: fmt.Sprintf("echo '%s  /tmp/meshx-new' | sha256sum -c -", cfg.SHA256),
			Timeout: 30 * time.Second,
		})
	}

	// Build initial health check command - just verify process is running and responds
	// Full health check with peer verification happens later in Go code after network sync
	processName := "meshx-" + cfg.Role
	healthCheckCmd := fmt.Sprintf(`sleep 5 && \
if ! pgrep -x %s >/dev/null 2>&1; then \
  echo "ERROR: Process %s not running"; exit 1; \
fi && \
for i in 1 2 3; do \
  resp=$(curl -s http://127.0.0.1:8080/health 2>/dev/null || curl -s http://127.0.0.1:9091/health 2>/dev/null); \
  if [ -n "$resp" ]; then \
    echo "Service responding: $resp"; \
    exit 0; \
  fi; \
  echo "Health check attempt $i - waiting for service..."; \
  sleep 2; \
done; \
echo "ERROR: Service not responding after startup"; exit 1`, processName, processName)

	steps = append(steps, []ExecStep{
		{
			Name:    "install_binary",
			Command: fmt.Sprintf("mv /tmp/meshx-new %s", cfg.RemoteBinaryPath),
			Timeout: 10 * time.Second,
		},
		{
			Name:    "start_service",
			Command: "systemctl start meshx",
			Timeout: 60 * time.Second,
		},
		{
			Name:    "health_check",
			Command: healthCheckCmd,
			Timeout: 60 * time.Second,
		},
	}...)

	return steps
}
