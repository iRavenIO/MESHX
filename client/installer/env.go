// Package installer provides cross-platform installation logic for MESHX clients.
//
// The installer NEVER generates authority artifacts and NEVER auto-activates
// anything. Its sole purpose is to prepare the filesystem environment so that
// a node can later receive and process admin-signed artifacts through the
// Phase 10 activation pipeline.
//
// Security invariant: installation must not introduce authority.
// Authority continues to flow ONLY through admin-signed artifacts.
package installer

import (
	"fmt"
	"runtime"
	"strings"
)

// Platform represents a supported operating system.
type Platform string

const (
	PlatformLinux   Platform = "linux"
	PlatformMacOS   Platform = "macos"
	PlatformWindows Platform = "windows"
	PlatformAndroid Platform = "android"
	PlatformIOS     Platform = "ios"
)

// ClientRole represents the intended role for the node being installed.
// Role is declared here for installer layout purposes only — actual role
// enforcement is certificate-bound and happens at activation time.
type ClientRole string

const (
	RoleClient   ClientRole = "client"
	RoleRelay    ClientRole = "relay"
	RoleExit     ClientRole = "exit"
	RoleObserver ClientRole = "observer"
	RoleAdmin    ClientRole = "admin" // Admin operator — separate installer path
)

// EnvResult captures the outcome of environment validation.
type EnvResult struct {
	Platform    Platform
	Arch        string
	GoVersion   string
	Warnings    []string
	Errors      []string
	IsValid     bool
}

// DetectPlatform returns the current platform identifier.
func DetectPlatform() Platform {
	switch runtime.GOOS {
	case "linux":
		return PlatformLinux
	case "darwin":
		return PlatformMacOS
	case "windows":
		return PlatformWindows
	default:
		return Platform(runtime.GOOS)
	}
}

// ValidatePlatform checks whether the detected platform is supported for
// the requested role.
func ValidatePlatform(platform Platform, role ClientRole) error {
	switch role {
	case RoleAdmin:
		// Admin operator: macOS and Windows only (GUI installer path).
		// Linux CLI path is also supported.
		if platform != PlatformMacOS && platform != PlatformWindows && platform != PlatformLinux {
			return fmt.Errorf("admin installer requires macOS, Windows, or Linux (got %s)", platform)
		}
	case RoleClient:
		// End user clients: all platforms supported.
		return nil
	case RoleRelay, RoleExit, RoleObserver:
		// Node roles: desktop platforms only.
		if platform == PlatformAndroid || platform == PlatformIOS {
			return fmt.Errorf("role %s is not available on mobile platforms (got %s); mobile supports client-only", role, platform)
		}
	default:
		return fmt.Errorf("unknown role: %s", role)
	}
	return nil
}

// ValidateEnvironment performs preflight checks on the current environment.
// It does not modify any state — read-only assessment.
func ValidateEnvironment(role ClientRole) *EnvResult {
	result := &EnvResult{
		Platform:  DetectPlatform(),
		Arch:      runtime.GOARCH,
		GoVersion: runtime.Version(),
		IsValid:   true,
	}

	// Check platform compatibility with role.
	if err := ValidatePlatform(result.Platform, role); err != nil {
		result.Errors = append(result.Errors, err.Error())
		result.IsValid = false
	}

	// Warn if architecture is unusual.
	switch result.Arch {
	case "amd64", "arm64":
		// Standard — no warning.
	default:
		result.Warnings = append(result.Warnings, fmt.Sprintf("unusual architecture %q — not validated in CI", result.Arch))
	}

	// Warn if Go version is older than expected.
	if !strings.HasPrefix(result.GoVersion, "go1.2") {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Go version %s may not be tested; expected go1.2x", result.GoVersion))
	}

	return result
}

// IsMobilePlatform returns true if the platform is a mobile OS.
func IsMobilePlatform(p Platform) bool {
	return p == PlatformAndroid || p == PlatformIOS
}

// IsDesktopPlatform returns true if the platform is a desktop OS.
func IsDesktopPlatform(p Platform) bool {
	return p == PlatformLinux || p == PlatformMacOS || p == PlatformWindows
}
