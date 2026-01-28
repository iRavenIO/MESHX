package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/iRavenIO/MESHX/client/installer"
)

// ServiceType represents the platform's service management system.
type ServiceType string

const (
	ServiceSystemd  ServiceType = "systemd"  // Linux
	ServiceLaunchd  ServiceType = "launchd"  // macOS
	ServiceWindows  ServiceType = "windows"  // Windows Services
)

// ServiceRegistration describes a service registration stub.
type ServiceRegistration struct {
	Type        ServiceType
	ServiceName string
	ConfigPath  string // Path to the generated service configuration file.
	Note        string // Human-readable instructions for manual activation.
}

// ServiceRegResult captures the outcome of service registration.
type ServiceRegResult struct {
	Success      bool
	Registration *ServiceRegistration
	Error        string
}

// RegisterServiceStub creates a service registration stub for the given role.
//
// This generates a configuration file that an operator can use to register
// the node as a system service. The service is NOT started automatically —
// manual operator action is required.
//
// This enforces the design invariant: no background activation.
func RegisterServiceStub(role installer.ClientRole, baseDir string) *ServiceRegResult {
	platform := installer.DetectPlatform()

	var svcType ServiceType
	switch platform {
	case installer.PlatformLinux:
		svcType = ServiceSystemd
	case installer.PlatformMacOS:
		svcType = ServiceLaunchd
	case installer.PlatformWindows:
		svcType = ServiceWindows
	default:
		return &ServiceRegResult{
			Success: false,
			Error:   fmt.Sprintf("service registration not supported on %s", platform),
		}
	}

	serviceName := fmt.Sprintf("meshx-%s", role)
	metaDir := filepath.Join(baseDir, "meta")
	configPath := filepath.Join(metaDir, fmt.Sprintf("service_%s.json", svcType))

	reg := &ServiceRegistration{
		Type:        svcType,
		ServiceName: serviceName,
		ConfigPath:  configPath,
	}

	// Generate platform-specific configuration stub.
	var config interface{}
	switch svcType {
	case ServiceSystemd:
		config = generateSystemdUnit(serviceName, baseDir, role)
		reg.Note = fmt.Sprintf("Copy %s to /etc/systemd/system/%s.service, then: systemctl enable %s && systemctl start %s",
			configPath, serviceName, serviceName, serviceName)
	case ServiceLaunchd:
		config = generateLaunchdPlist(serviceName, baseDir, role)
		reg.Note = fmt.Sprintf("Copy %s to ~/Library/LaunchAgents/%s.plist, then: launchctl load ~/Library/LaunchAgents/%s.plist",
			configPath, serviceName, serviceName)
	case ServiceWindows:
		config = generateWindowsServiceConfig(serviceName, baseDir, role)
		reg.Note = fmt.Sprintf("Use sc create %s binPath=\"%s\\bin\\meshx-%s.exe\" && sc start %s",
			serviceName, baseDir, role, serviceName)
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return &ServiceRegResult{
			Success: false,
			Error:   fmt.Sprintf("cannot marshal service config: %v", err),
		}
	}

	if err := os.WriteFile(configPath, data, 0600); err != nil {
		return &ServiceRegResult{
			Success: false,
			Error:   fmt.Sprintf("cannot write service config: %v", err),
		}
	}

	return &ServiceRegResult{
		Success:      true,
		Registration: reg,
	}
}

// DetectServiceType returns the service management system for the current platform.
func DetectServiceType() ServiceType {
	switch runtime.GOOS {
	case "linux":
		return ServiceSystemd
	case "darwin":
		return ServiceLaunchd
	case "windows":
		return ServiceWindows
	default:
		return ServiceType("unknown")
	}
}

func generateSystemdUnit(name, baseDir string, role installer.ClientRole) map[string]interface{} {
	return map[string]interface{}{
		"_stub":       true,
		"_note":       "This is a stub. Do not enable without operator review.",
		"Unit":        map[string]string{"Description": fmt.Sprintf("MESHX %s node", role)},
		"Service":     map[string]string{
			"Type":       "simple",
			"ExecStart":  fmt.Sprintf("%s/bin/meshx-%s", baseDir, role),
			"WorkingDir": baseDir,
			"Restart":    "no",  // No auto-restart. Operator must restart explicitly.
		},
		"Install": map[string]string{"WantedBy": "multi-user.target"},
	}
}

func generateLaunchdPlist(name, baseDir string, role installer.ClientRole) map[string]interface{} {
	return map[string]interface{}{
		"_stub":           true,
		"_note":           "This is a stub. Do not load without operator review.",
		"Label":           name,
		"ProgramArguments": []string{fmt.Sprintf("%s/bin/meshx-%s", baseDir, role)},
		"WorkingDirectory": baseDir,
		"KeepAlive":        false,  // No auto-restart.
	}
}

func generateWindowsServiceConfig(name, baseDir string, role installer.ClientRole) map[string]interface{} {
	return map[string]interface{}{
		"_stub":    true,
		"_note":    "This is a stub. Do not register without operator review.",
		"Name":     name,
		"BinPath":  fmt.Sprintf("%s\\bin\\meshx-%s.exe", baseDir, role),
		"Start":    "manual",  // Manual start only. No auto-start.
		"Recovery": "none",    // No recovery action. Operator must restart.
	}
}
