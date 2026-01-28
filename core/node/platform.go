package node

import (
	"runtime"
	"strings"
)

// Platform represents the deployment platform type
type Platform int

const (
	PlatformUnknown Platform = iota
	PlatformMobile           // Android, iOS (CLIENT only, hard enforced)
	PlatformDesktop          // Windows, macOS, Linux (CLIENT default, optional RELAY/EXIT)
	PlatformServer           // Headless nodes (all roles allowed per admin policy)
)

func (p Platform) String() string {
	switch p {
	case PlatformMobile:
		return "mobile"
	case PlatformDesktop:
		return "desktop"
	case PlatformServer:
		return "server"
	default:
		return "unknown"
	}
}

// DetectPlatform determines the current platform based on runtime environment
func DetectPlatform() Platform {
	// Check for mobile first (via build tags or runtime detection)
	if isMobilePlatform() {
		return PlatformMobile
	}

	// Check for server environment (no display, headless)
	if isServerEnvironment() {
		return PlatformServer
	}

	// Default to desktop
	return PlatformDesktop
}

// isMobilePlatform checks if running on Android or iOS
func isMobilePlatform() bool {
	// This will be set via build tags in platform-specific builds
	// For now, check GOOS
	switch runtime.GOOS {
	case "android", "ios":
		return true
	default:
		return false
	}
}

// isServerEnvironment checks if running in headless/server mode
func isServerEnvironment() bool {
	// Heuristics for server detection:
	// - Linux without display
	// - Explicitly marked via env var
	// - Certain GOOS patterns

	// Check explicit marker first
	// (deployment can set MESHX_MODE=server)
	// This is not implemented here, just a placeholder for the concept

	// For now, we don't auto-detect server mode
	// Operators must explicitly configure server nodes
	return false
}

// PlatformFromString parses a platform string
func PlatformFromString(s string) Platform {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "mobile", "android", "ios":
		return PlatformMobile
	case "desktop", "windows", "macos", "linux":
		return PlatformDesktop
	case "server", "headless":
		return PlatformServer
	default:
		return PlatformUnknown
	}
}

// IsMobile returns true if platform is mobile
func (p Platform) IsMobile() bool {
	return p == PlatformMobile
}

// IsDesktop returns true if platform is desktop
func (p Platform) IsDesktop() bool {
	return p == PlatformDesktop
}

// IsServer returns true if platform is server
func (p Platform) IsServer() bool {
	return p == PlatformServer
}
